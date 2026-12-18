// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/ladrost/princesspink/libs/logging"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/chat-service/internal/config"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
	"github.com/ladrost/princesspink/services/chat-service/internal/repository"
)

// ChatServiceDeps bundles explicit dependencies required to construct [ChatService].
type ChatServiceDeps struct {
	Store          ChatStore
	Authorizer     Authorizer
	GroupReader    GroupMembershipReader
	WorldDir       WorldDirectoryClient
	RateLimiter    MessageLimiter
	Outbox         OutboxNotifier
	Clock          Clock
	Logger         *slog.Logger
	Telemetry      *telemetry.Runtime
	ServiceVersion string
	Config         svccfg.Config
}

// ChatService orchestrates PrincessPink's World, Group, and Direct Message
// chat operations, zero-disconnect World Server switching, global blocks,
// Group-GM moderation, and GDPR Art. 15/20 exports.
type ChatService struct {
	store            ChatStore
	authorizer       Authorizer
	groupReader      GroupMembershipReader
	worldDir         WorldDirectoryClient
	rateLimiter      MessageLimiter
	outbox           OutboxNotifier
	clock            Clock
	logger           *slog.Logger
	messagesSent     metric.Int64Counter
	worldSwitches    metric.Int64Counter
	safetyRejections metric.Int64Counter
	serviceVersion   string
	worldCooldown    time.Duration
	requireGMMFA     bool
	callTimeout      time.Duration
}

// NewChatService validates dependencies and constructs a [ChatService].
func NewChatService(deps ChatServiceDeps) (*ChatService, error) {
	if deps.Store == nil {
		return nil, fmt.Errorf("%w: chat store is nil", domain.ErrInvalidArgument)
	}
	if deps.Authorizer == nil {
		return nil, fmt.Errorf("%w: authorizer is nil", domain.ErrInvalidArgument)
	}
	if deps.GroupReader == nil {
		return nil, fmt.Errorf("%w: group membership reader is nil", domain.ErrInvalidArgument)
	}
	if deps.WorldDir == nil {
		return nil, fmt.Errorf("%w: world directory client is nil", domain.ErrInvalidArgument)
	}

	clk := deps.Clock
	if clk == nil {
		clk = systemClock{}
	}
	logger := deps.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	ver := strings.TrimSpace(deps.ServiceVersion)
	if ver == "" {
		ver = "0.1.0"
	}
	limiter := deps.RateLimiter
	if limiter == nil {
		limit := deps.Config.ChatPolicy.MessageRateLimit
		window := deps.Config.ChatPolicy.MessageRateWindow
		if limit < 1 {
			limit = 20
		}
		if window <= 0 {
			window = 10 * time.Second
		}
		limiter = NewSlidingWindowRateLimiter(limit, window)
	}
	cooldown := deps.Config.ChatPolicy.WorldSwitchCooldown
	if cooldown < 0 {
		cooldown = 30 * time.Second
	}
	callTimeout := deps.Config.Upstreams.CallTimeout
	if callTimeout <= 0 {
		callTimeout = 5 * time.Second
	}

	svc := &ChatService{
		store:          deps.Store,
		authorizer:     deps.Authorizer,
		groupReader:    deps.GroupReader,
		worldDir:       deps.WorldDir,
		rateLimiter:    limiter,
		outbox:         deps.Outbox,
		clock:          clk,
		logger:         logger,
		serviceVersion: ver,
		worldCooldown:  cooldown,
		requireGMMFA:   deps.Config.Upstreams.GMMFARequired(),
		callTimeout:    callTimeout,
	}
	if err := svc.initMetrics(deps.Telemetry); err != nil {
		return nil, err
	}
	return svc, nil
}

func (s *ChatService) initMetrics(rt *telemetry.Runtime) error {
	if rt == nil {
		return nil
	}
	meter := rt.MeterProvider().Meter("github.com/ladrost/princesspink/services/chat-service/internal/service")

	msgCounter, err := meter.Int64Counter(
		"princesspink_chat_service_messages_sent",
		metric.WithDescription("Total encrypted chat messages persisted by channel type and deduplication state."),
	)
	if err != nil {
		return fmt.Errorf("create messages_sent counter: %w", err)
	}
	switchCounter, err := meter.Int64Counter(
		"princesspink_chat_service_world_switches",
		metric.WithDescription("Total World Chat Server switch attempts processed."),
	)
	if err != nil {
		return fmt.Errorf("create world_switches counter: %w", err)
	}
	rejCounter, err := meter.Int64Counter(
		"princesspink_chat_service_safety_rejections",
		metric.WithDescription("Total chat requests rejected by content safety or rate limiting."),
	)
	if err != nil {
		return fmt.Errorf("create safety_rejections counter: %w", err)
	}

	s.messagesSent = msgCounter
	s.worldSwitches = switchCounter
	s.safetyRejections = rejCounter
	return nil
}

// SendMessageInput carries parameters for [ChatService.SendMessage].
type SendMessageInput struct {
	ClientMsgID     *uuid.UUID
	ChannelID       *uuid.UUID
	WorldServerID   *uuid.UUID
	GroupID         *uuid.GroupID
	RecipientUserID *uuid.UserID
	TabletopCard    *domain.TabletopEventCard
	Actor           domain.Actor
	ChannelType     domain.ChannelType
	MessageKind     domain.MessageKind
	Body            string
}

// SendMessageOutput returns the persisted message, resolved channel, and service version.
type SendMessageOutput struct {
	ServiceVersion string
	Message        domain.ChatMessage
	Channel        domain.ChatChannel
	Deduplicated   bool
}

// SendMessage authorizes the caller (and DM recipient), enforces Group
// membership and bidirectional DM blocks, validates zero-violence/zero-nudity
// safety and per-user rate limits, seals encrypted message data under a
// per-channel HKDF-SHA-384 subkey, and enqueues non-PII outbox notifications.
func (s *ChatService) SendMessage(ctx context.Context, in SendMessageInput) (SendMessageOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	in.Actor.CorrelationID = corrID

	if err := requireAuthenticatedActor(in.Actor); err != nil {
		return SendMessageOutput{}, err
	}
	if !in.MessageKind.IsValid() {
		return SendMessageOutput{}, fmt.Errorf("%w: valid message_kind is required", domain.ErrInvalidArgument)
	}
	if in.MessageKind == domain.MessageKindTabletopEvent && in.TabletopCard == nil {
		return SendMessageOutput{}, fmt.Errorf("%w: tabletop_card is required for TABLETOP_EVENT_CARD", domain.ErrInvalidArgument)
	}

	target, err := s.resolveAndAuthorizeSendTarget(ctx, in)
	if err != nil {
		return SendMessageOutput{}, err
	}

	if in.TabletopCard != nil && in.TabletopCard.GroupID != nil && target.groupID != nil && *in.TabletopCard.GroupID != *target.groupID {
		return SendMessageOutput{}, fmt.Errorf("%w: tabletop_card.group_id must match target Group channel", domain.ErrInvalidArgument)
	}

	now := s.clock.Now().UTC()
	if !s.rateLimiter.Allow(in.Actor.UserID, now) {
		s.recordSafetyRejection(ctx, "rate_limit")
		return SendMessageOutput{}, fmt.Errorf("%w: per-user chat message rate limit exceeded", domain.ErrRateLimited)
	}

	cleanBody, charLen, bodyErr := domain.ValidateMessageBody(in.Body)
	if bodyErr != nil {
		if errors.Is(bodyErr, domain.ErrPolicyViolation) {
			s.recordSafetyRejection(ctx, "policy_body")
			s.auditFilterRejection(ctx, target.existingChannelID, in.Actor.UserID, now, corrID)
		}
		return SendMessageOutput{}, bodyErr
	}

	if in.TabletopCard != nil {
		if cardErr := domain.ValidateTabletopCard(in.TabletopCard); cardErr != nil {
			if errors.Is(cardErr, domain.ErrPolicyViolation) {
				s.recordSafetyRejection(ctx, "policy_card")
				s.auditFilterRejection(ctx, target.existingChannelID, in.Actor.UserID, now, corrID)
			}
			return SendMessageOutput{}, cardErr
		}
	}

	res, err := s.store.SendMessage(ctx, repository.SendMessageParams{
		TargetChannelID: target.existingChannelID,
		ChannelType:     target.channelType,
		WorldServerID:   target.worldServerID,
		GroupID:         target.groupID,
		RecipientUserID: target.peerUserID,
		SenderUserID:    in.Actor.UserID,
		ClientMsgID:     in.ClientMsgID,
		MessageKind:     in.MessageKind,
		Body:            cleanBody,
		BodyCharLen:     charLen,
		TabletopCard:    in.TabletopCard,
		SentAt:          now,
		BypassGroupMute: target.actorRole == domain.RoleGameMaster,
	}, func(ch domain.ChatChannel, msg domain.ChatMessage) (domain.OutboxEvent, error) {
		return BuildMessageCreatedOutboxEvent(ch, msg, s.serviceVersion, corrID)
	})
	if err != nil {
		return SendMessageOutput{}, err
	}

	if !res.Deduplicated {
		s.notifyOutbox()
	}
	if s.messagesSent != nil {
		s.messagesSent.Add(ctx, 1, metric.WithAttributes(
			attribute.String("channel_type", string(res.Channel.ChannelType)),
			attribute.Bool("deduplicated", res.Deduplicated),
		))
	}

	s.logger.InfoContext(ctx, "persisted encrypted chat message",
		slog.String("user_uuid", in.Actor.UserID.String()),
		slog.String("channel_id", res.Channel.ID.String()),
		slog.String("channel_type", string(res.Channel.ChannelType)),
		slog.Bool("deduplicated", res.Deduplicated),
	)
	return SendMessageOutput{
		Message:        res.Message,
		Channel:        res.Channel,
		Deduplicated:   res.Deduplicated,
		ServiceVersion: s.serviceVersion,
	}, nil
}

type sendTarget struct {
	existingChannelID *uuid.UUID
	worldServerID     *uuid.UUID
	groupID           *uuid.GroupID
	peerUserID        *uuid.UserID
	channelType       domain.ChannelType
	actorRole         domain.Role
}

func (s *ChatService) resolveAndAuthorizeSendTarget(ctx context.Context, in SendMessageInput) (sendTarget, error) {
	if in.ChannelID != nil && !in.ChannelID.IsNil() {
		ch, err := s.store.GetChannelByID(ctx, *in.ChannelID)
		if err != nil {
			return sendTarget{}, err
		}
		if in.ChannelType != "" && ch.ChannelType != in.ChannelType {
			return sendTarget{}, fmt.Errorf("%w: channel_type does not match target channel_id", domain.ErrInvalidArgument)
		}
		return s.authorizeResolvedSendChannel(ctx, in.Actor, ch)
	}

	switch in.ChannelType {
	case domain.ChannelTypeGlobal:
		if in.WorldServerID == nil || in.WorldServerID.IsNil() {
			return sendTarget{}, fmt.Errorf("%w: world_server_id or channel_id is required for GLOBAL chat", domain.ErrInvalidArgument)
		}
		decision, err := s.authorizer.AuthorizeAction(ctx, in.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, in.WorldServerID, false)
		if err != nil {
			return sendTarget{}, err
		}
		srv, err := s.worldDir.GetWorldServer(ctx, *in.WorldServerID, in.Actor.CorrelationID)
		if err != nil {
			return sendTarget{}, err
		}
		if !srv.Status.IsEligibleForSwitch() {
			return sendTarget{}, fmt.Errorf("%w: world server %s is %s and not accepting messages", domain.ErrFailedPrecondition, srv.Slug, srv.Status)
		}
		ch, err := s.store.GetChannelByWorldServerID(ctx, *in.WorldServerID)
		if err != nil {
			return sendTarget{}, err
		}
		return sendTarget{
			existingChannelID: &ch.ID,
			channelType:       domain.ChannelTypeGlobal,
			worldServerID:     in.WorldServerID,
			actorRole:         decision.Role,
		}, nil

	case domain.ChannelTypeGroup:
		if in.GroupID == nil || in.GroupID.IsNil() {
			return sendTarget{}, fmt.Errorf("%w: group_id or channel_id is required for GROUP chat", domain.ErrInvalidArgument)
		}
		decision, err := s.authorizer.AuthorizeAction(ctx, in.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, in.GroupID, nil, false)
		if err != nil {
			return sendTarget{}, err
		}
		if decision.GroupStatus != nil && *decision.GroupStatus == domain.GroupStatusArchived {
			return sendTarget{}, fmt.Errorf("%w: cannot send messages to an archived Group", domain.ErrFailedPrecondition)
		}
		var existingID *uuid.UUID
		if ch, chErr := s.store.GetChannelByGroupID(ctx, *in.GroupID); chErr == nil {
			existingID = &ch.ID
		} else if !errors.Is(chErr, domain.ErrNotFound) {
			return sendTarget{}, chErr
		}
		return sendTarget{
			existingChannelID: existingID,
			channelType:       domain.ChannelTypeGroup,
			groupID:           in.GroupID,
			actorRole:         decision.Role,
		}, nil

	case domain.ChannelTypeDirect:
		if in.RecipientUserID == nil || in.RecipientUserID.IsNil() {
			return sendTarget{}, fmt.Errorf("%w: recipient_user_id or channel_id is required for DIRECT chat", domain.ErrInvalidArgument)
		}
		low, high, pairErr := domain.CanonicalDMPair(in.Actor.UserID, *in.RecipientUserID)
		if pairErr != nil {
			return sendTarget{}, pairErr
		}
		decision, err := s.authorizer.AuthorizeAction(ctx, in.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, new(in.RecipientUserID.UUID()), false)
		if err != nil {
			return sendTarget{}, err
		}
		if _, peerErr := s.authorizer.AuthorizeAction(ctx, domain.Actor{UserID: *in.RecipientUserID, CorrelationID: in.Actor.CorrelationID}, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, nil, false); peerErr != nil {
			return sendTarget{}, fmt.Errorf("%w: direct message recipient is not eligible for chat", domain.ErrPermissionDenied)
		}
		aBlockedB, bBlockedA, blkErr := s.store.CheckUsersBlocked(ctx, in.Actor.UserID, *in.RecipientUserID)
		if blkErr != nil {
			return sendTarget{}, blkErr
		}
		if aBlockedB || bBlockedA {
			return sendTarget{}, fmt.Errorf("%w: direct messaging is blocked between these users", domain.ErrPermissionDenied)
		}
		var existingID *uuid.UUID
		if ch, chErr := s.store.GetChannelByDMPair(ctx, low, high); chErr == nil {
			existingID = &ch.ID
		} else if !errors.Is(chErr, domain.ErrNotFound) {
			return sendTarget{}, chErr
		}
		return sendTarget{
			existingChannelID: existingID,
			channelType:       domain.ChannelTypeDirect,
			peerUserID:        in.RecipientUserID,
			actorRole:         decision.Role,
		}, nil

	default:
		return sendTarget{}, fmt.Errorf("%w: channel_type or channel_id is required", domain.ErrInvalidArgument)
	}
}

func (s *ChatService) authorizeResolvedSendChannel(ctx context.Context, actor domain.Actor, ch domain.ChatChannel) (sendTarget, error) {
	switch ch.ChannelType {
	case domain.ChannelTypeGlobal:
		decision, err := s.authorizer.AuthorizeAction(ctx, actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, &ch.ID, false)
		if err != nil {
			return sendTarget{}, err
		}
		if ch.WorldServerID != nil {
			srv, srvErr := s.worldDir.GetWorldServer(ctx, *ch.WorldServerID, actor.CorrelationID)
			if srvErr != nil {
				return sendTarget{}, srvErr
			}
			if !srv.Status.IsEligibleForSwitch() {
				return sendTarget{}, fmt.Errorf("%w: world server %s is %s and not accepting messages", domain.ErrFailedPrecondition, srv.Slug, srv.Status)
			}
		}
		return sendTarget{
			existingChannelID: &ch.ID,
			channelType:       domain.ChannelTypeGlobal,
			worldServerID:     ch.WorldServerID,
			actorRole:         decision.Role,
		}, nil

	case domain.ChannelTypeGroup:
		decision, err := s.authorizer.AuthorizeAction(ctx, actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, ch.GroupID, &ch.ID, false)
		if err != nil {
			return sendTarget{}, err
		}
		if decision.GroupStatus != nil && *decision.GroupStatus == domain.GroupStatusArchived {
			return sendTarget{}, fmt.Errorf("%w: cannot send messages to an archived Group", domain.ErrFailedPrecondition)
		}
		return sendTarget{
			existingChannelID: &ch.ID,
			channelType:       domain.ChannelTypeGroup,
			groupID:           ch.GroupID,
			actorRole:         decision.Role,
		}, nil

	case domain.ChannelTypeDirect:
		if ch.DMUserLowID == nil || ch.DMUserHighID == nil {
			return sendTarget{}, fmt.Errorf("%w: direct channel missing participants", domain.ErrFailedPrecondition)
		}
		if actor.UserID != *ch.DMUserLowID && actor.UserID != *ch.DMUserHighID {
			return sendTarget{}, fmt.Errorf("%w: caller is not a participant in this direct channel", domain.ErrPermissionDenied)
		}
		peer := *ch.DMUserHighID
		if actor.UserID == *ch.DMUserHighID {
			peer = *ch.DMUserLowID
		}
		decision, err := s.authorizer.AuthorizeAction(ctx, actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, &ch.ID, false)
		if err != nil {
			return sendTarget{}, err
		}
		if _, peerErr := s.authorizer.AuthorizeAction(ctx, domain.Actor{UserID: peer, CorrelationID: actor.CorrelationID}, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, nil, false); peerErr != nil {
			return sendTarget{}, fmt.Errorf("%w: direct message recipient is not eligible for chat", domain.ErrPermissionDenied)
		}
		aBlockedB, bBlockedA, blkErr := s.store.CheckUsersBlocked(ctx, actor.UserID, peer)
		if blkErr != nil {
			return sendTarget{}, blkErr
		}
		if aBlockedB || bBlockedA {
			return sendTarget{}, fmt.Errorf("%w: direct messaging is blocked between these users", domain.ErrPermissionDenied)
		}
		return sendTarget{
			existingChannelID: &ch.ID,
			channelType:       domain.ChannelTypeDirect,
			peerUserID:        &peer,
			actorRole:         decision.Role,
		}, nil

	default:
		return sendTarget{}, fmt.Errorf("%w: unsupported channel type %q", domain.ErrFailedPrecondition, ch.ChannelType)
	}
}

// SwitchWorldServerInput carries parameters for [ChatService.SwitchWorldServer].
type SwitchWorldServerInput struct {
	Actor               domain.Actor
	TargetWorldServerID uuid.UUID
	HistoryLimit        int32
}

// SwitchWorldServerOutput confirms a live zero-disconnect World Server switch.
type SwitchWorldServerOutput struct {
	ServiceVersion  string
	RecentMessages  []domain.ChatMessage
	WorldServer     domain.WorldServer
	GlobalChannel   domain.ChatChannel
	CooldownSeconds int32
}

// SwitchWorldServer atomically switches the authenticated user's preferred
// World Chat Server while enforcing anti-hopping cooldowns, server capacity,
// and user-blocks filtering without interrupting Group or DM channels (ADR-0002).
func (s *ChatService) SwitchWorldServer(ctx context.Context, in SwitchWorldServerInput) (SwitchWorldServerOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	in.Actor.CorrelationID = corrID

	if err := requireAuthenticatedActor(in.Actor); err != nil {
		return SwitchWorldServerOutput{}, err
	}
	if in.TargetWorldServerID.IsNil() {
		return SwitchWorldServerOutput{}, fmt.Errorf("%w: target_world_server_id is required", domain.ErrInvalidArgument)
	}
	if in.HistoryLimit < 0 {
		return SwitchWorldServerOutput{}, fmt.Errorf("%w: history_limit must be >= 0", domain.ErrInvalidArgument)
	}
	historyLimit := min(int(in.HistoryLimit), domain.MaxHistoryLimit)

	if _, err := s.authorizer.AuthorizeAction(ctx, in.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, &in.TargetWorldServerID, false); err != nil {
		return SwitchWorldServerOutput{}, err
	}

	targetSrv, err := s.worldDir.GetWorldServer(ctx, in.TargetWorldServerID, corrID)
	if err != nil {
		return SwitchWorldServerOutput{}, err
	}
	if !targetSrv.Status.IsEligibleForSwitch() || targetSrv.ActiveOccupancy >= targetSrv.MaxCapacity {
		return SwitchWorldServerOutput{}, fmt.Errorf("%w: target world server %s is unavailable for switching (%s)", domain.ErrFailedPrecondition, targetSrv.Slug, targetSrv.Status)
	}

	now := s.clock.Now().UTC()
	res, err := s.store.SwitchWorldPreference(ctx, in.Actor.UserID, targetSrv.ID, s.worldCooldown, now, func(prevID *uuid.UUID, switchedAt time.Time) (domain.OutboxEvent, error) {
		return BuildWorldSwitchedOutboxEvent(in.Actor.UserID, prevID, targetSrv.ID, switchedAt, s.serviceVersion, corrID)
	})
	if err != nil {
		if errors.Is(err, domain.ErrRateLimited) {
			s.recordSafetyRejection(ctx, "world_switch_cooldown")
		}
		return SwitchWorldServerOutput{}, err
	}

	if res.Changed {
		s.notifyOutbox()
		s.adjustSwitchOccupancyBestEffort(ctx, res.PreviousWorldServerID, targetSrv.ID, corrID)
	}
	if s.worldSwitches != nil {
		s.worldSwitches.Add(ctx, 1, metric.WithAttributes(attribute.Bool("changed", res.Changed)))
	}

	globalCh, err := s.resolveGlobalChannel(ctx, targetSrv)
	if err != nil {
		return SwitchWorldServerOutput{}, err
	}

	var recent []domain.ChatMessage
	if historyLimit > 0 {
		msgs, _, histErr := s.store.FetchChannelHistory(ctx, globalCh, in.Actor.UserID, nil, nil, historyLimit)
		if histErr != nil {
			return SwitchWorldServerOutput{}, histErr
		}
		recent = msgs
	}

	cooldownSecs := min(max(int64(s.worldCooldown/time.Second), 0), 86400)
	return SwitchWorldServerOutput{
		WorldServer:     targetSrv,
		GlobalChannel:   globalCh,
		RecentMessages:  recent,
		CooldownSeconds: int32(cooldownSecs),
		ServiceVersion:  s.serviceVersion,
	}, nil
}

// GetActiveWorldServerOutput returns the caller's active or newly recommended
// World Chat Server and its GLOBAL channel.
type GetActiveWorldServerOutput struct {
	ServiceVersion string
	WorldServer    domain.WorldServer
	GlobalChannel  domain.ChatChannel
}

// GetActiveWorldServer retrieves the caller's preferred World Chat Server or
// assigns an eligible server via chat-world-registry when none exists or the
// previously selected server entered MAINTENANCE/DRAINING/FULL.
func (s *ChatService) GetActiveWorldServer(ctx context.Context, actor domain.Actor) (GetActiveWorldServerOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, actor.CorrelationID)
	actor.CorrelationID = corrID

	if err := requireAuthenticatedActor(actor); err != nil {
		return GetActiveWorldServerOutput{}, err
	}
	if _, err := s.authorizer.AuthorizeAction(ctx, actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, nil, false); err != nil {
		return GetActiveWorldServerOutput{}, err
	}

	pref, found, err := s.store.GetUserWorldPreference(ctx, actor.UserID)
	if err != nil {
		return GetActiveWorldServerOutput{}, err
	}
	if found {
		srv, srvErr := s.worldDir.GetWorldServer(ctx, pref.WorldServerID, corrID)
		if srvErr == nil && srv.Status.IsEligibleForSwitch() {
			ch, chErr := s.resolveGlobalChannel(ctx, srv)
			if chErr != nil {
				return GetActiveWorldServerOutput{}, chErr
			}
			return GetActiveWorldServerOutput{
				WorldServer:    srv,
				GlobalChannel:  ch,
				ServiceVersion: s.serviceVersion,
			}, nil
		} else if srvErr != nil && !errors.Is(srvErr, domain.ErrNotFound) {
			return GetActiveWorldServerOutput{}, srvErr
		}
	}

	recSrv, err := s.worldDir.RecommendWorldServer(ctx, actor.UserID, corrID)
	if err != nil {
		return GetActiveWorldServerOutput{}, err
	}
	now := s.clock.Now().UTC()
	initialSwitchedAt := now.Add(-s.worldCooldown)
	_, changed, err := s.store.InitOrRepairWorldPreference(ctx, actor.UserID, recSrv.ID, initialSwitchedAt, now)
	if err != nil {
		return GetActiveWorldServerOutput{}, err
	}
	if changed {
		s.adjustOccupancyBestEffort(ctx, recSrv.ID, 1, corrID)
	}

	ch, err := s.resolveGlobalChannel(ctx, recSrv)
	if err != nil {
		return GetActiveWorldServerOutput{}, err
	}
	return GetActiveWorldServerOutput{
		WorldServer:    recSrv,
		GlobalChannel:  ch,
		ServiceVersion: s.serviceVersion,
	}, nil
}

// FetchChannelHistoryInput carries parameters for [ChatService.FetchChannelHistory].
type FetchChannelHistoryInput struct {
	ChannelID       *uuid.UUID
	WorldServerID   *uuid.UUID
	GroupID         *uuid.GroupID
	PeerUserID      *uuid.UserID
	BeforeMessageID *uuid.UUID
	AfterMessageID  *uuid.UUID
	Actor           domain.Actor
	ChannelType     domain.ChannelType
	Limit           int32
}

// FetchChannelHistoryOutput returns decrypted keyset-paginated channel history.
type FetchChannelHistoryOutput struct {
	ServiceVersion string
	Messages       []domain.ChatMessage
	Channel        domain.ChatChannel
	HasMore        bool
}

// FetchChannelHistory authorizes channel read access (including strict Group
// membership and DM participant checks), filters messages from blocked/muted
// users, and returns up to limit (<= 50) chronological messages.
func (s *ChatService) FetchChannelHistory(ctx context.Context, in FetchChannelHistoryInput) (FetchChannelHistoryOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	in.Actor.CorrelationID = corrID

	if err := requireAuthenticatedActor(in.Actor); err != nil {
		return FetchChannelHistoryOutput{}, err
	}
	limit, err := domain.ClampHistoryLimit(in.Limit)
	if err != nil {
		return FetchChannelHistoryOutput{}, err
	}
	if in.BeforeMessageID != nil && !in.BeforeMessageID.IsNil() && in.AfterMessageID != nil && !in.AfterMessageID.IsNil() {
		return FetchChannelHistoryOutput{}, fmt.Errorf("%w: before_message_id and after_message_id are mutually exclusive", domain.ErrInvalidArgument)
	}

	ch, err := s.resolveExistingChannel(ctx, in.Actor.UserID, in.ChannelID, in.ChannelType, in.WorldServerID, in.GroupID, in.PeerUserID)
	if err != nil {
		return FetchChannelHistoryOutput{}, err
	}
	if authErr := s.authorizeChannelRead(ctx, in.Actor, ch); authErr != nil {
		return FetchChannelHistoryOutput{}, authErr
	}

	msgs, hasMore, err := s.store.FetchChannelHistory(ctx, ch, in.Actor.UserID, in.BeforeMessageID, in.AfterMessageID, limit)
	if err != nil {
		return FetchChannelHistoryOutput{}, err
	}
	return FetchChannelHistoryOutput{
		Channel:        ch,
		Messages:       msgs,
		HasMore:        hasMore,
		ServiceVersion: s.serviceVersion,
	}, nil
}

// ListUserChannelsInput carries parameters for [ChatService.ListUserChannels].
type ListUserChannelsInput struct {
	ChannelTypeFilter *domain.ChannelType
	Cursor            *uuid.UUID
	Actor             domain.Actor
	PageSize          int32
}

// ListUserChannelsOutput returns paginated accessible channels with unread counts.
type ListUserChannelsOutput struct {
	NextCursor     string
	ServiceVersion string
	Channels       []domain.ChatChannel
	HasMore        bool
}

// ListUserChannels authorizes the caller and returns paginated GLOBAL,
// member-scoped GROUP, and participant-scoped DIRECT channels.
func (s *ChatService) ListUserChannels(ctx context.Context, in ListUserChannelsInput) (ListUserChannelsOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	in.Actor.CorrelationID = corrID

	if err := requireAuthenticatedActor(in.Actor); err != nil {
		return ListUserChannelsOutput{}, err
	}
	if in.ChannelTypeFilter != nil && !in.ChannelTypeFilter.IsValid() {
		return ListUserChannelsOutput{}, fmt.Errorf("%w: invalid channel_type_filter %q", domain.ErrInvalidArgument, *in.ChannelTypeFilter)
	}
	pageSize, err := domain.ClampPageSize(in.PageSize)
	if err != nil {
		return ListUserChannelsOutput{}, err
	}

	if _, authErr := s.authorizer.AuthorizeAction(ctx, in.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, nil, false); authErr != nil {
		return ListUserChannelsOutput{}, authErr
	}

	var allowedGroupIDs []uuid.GroupID
	if in.ChannelTypeFilter == nil || *in.ChannelTypeFilter == domain.ChannelTypeGroup {
		gids, grpErr := s.groupReader.ListAccessibleGroupIDs(ctx, in.Actor)
		if grpErr != nil {
			return ListUserChannelsOutput{}, grpErr
		}
		allowedGroupIDs = gids
	}

	channels, nextCursor, hasMore, err := s.store.ListUserChannels(ctx, in.Actor.UserID, in.ChannelTypeFilter, allowedGroupIDs, in.Cursor, pageSize)
	if err != nil {
		return ListUserChannelsOutput{}, err
	}
	nextCursorStr := ""
	if nextCursor != nil {
		nextCursorStr = nextCursor.String()
	}
	return ListUserChannelsOutput{
		Channels:       channels,
		NextCursor:     nextCursorStr,
		HasMore:        hasMore,
		ServiceVersion: s.serviceVersion,
	}, nil
}

// MarkChannelReadInput carries parameters for [ChatService.MarkChannelRead].
type MarkChannelReadInput struct {
	Actor             domain.Actor
	ChannelID         uuid.UUID
	LastReadMessageID uuid.UUID
}

// MarkChannelReadOutput confirms the persisted monotonic read cursor.
type MarkChannelReadOutput struct {
	UpdatedAt         time.Time
	ServiceVersion    string
	ChannelID         uuid.UUID
	LastReadMessageID uuid.UUID
}

// MarkChannelRead authorizes channel read access and advances the caller's read marker.
func (s *ChatService) MarkChannelRead(ctx context.Context, in MarkChannelReadInput) (MarkChannelReadOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	in.Actor.CorrelationID = corrID

	if err := requireAuthenticatedActor(in.Actor); err != nil {
		return MarkChannelReadOutput{}, err
	}
	if in.ChannelID.IsNil() || in.LastReadMessageID.IsNil() {
		return MarkChannelReadOutput{}, fmt.Errorf("%w: channel_id and last_read_message_id are required", domain.ErrInvalidArgument)
	}

	ch, err := s.store.GetChannelByID(ctx, in.ChannelID)
	if err != nil {
		return MarkChannelReadOutput{}, err
	}
	if authErr := s.authorizeChannelRead(ctx, in.Actor, ch); authErr != nil {
		return MarkChannelReadOutput{}, authErr
	}

	msgID, updatedAt, err := s.store.MarkChannelRead(ctx, in.Actor.UserID, in.ChannelID, in.LastReadMessageID, s.clock.Now().UTC())
	if err != nil {
		return MarkChannelReadOutput{}, err
	}
	return MarkChannelReadOutput{
		ChannelID:         in.ChannelID,
		LastReadMessageID: msgID,
		UpdatedAt:         updatedAt,
		ServiceVersion:    s.serviceVersion,
	}, nil
}

// BlockUserInput carries parameters for [ChatService.BlockUser].
type BlockUserInput struct {
	Actor         domain.Actor
	Scope         domain.BlockScope
	BlockedUserID uuid.UserID
}

// BlockUserOutput returns the persisted UserBlockRecord.
type BlockUserOutput struct {
	ServiceVersion string
	Block          domain.UserBlockRecord
}

// BlockUser creates or updates a global BLOCK or MUTE rule across World Servers.
func (s *ChatService) BlockUser(ctx context.Context, in BlockUserInput) (BlockUserOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	in.Actor.CorrelationID = corrID

	if err := requireAuthenticatedActor(in.Actor); err != nil {
		return BlockUserOutput{}, err
	}
	if in.BlockedUserID.IsNil() || in.BlockedUserID == in.Actor.UserID {
		return BlockUserOutput{}, fmt.Errorf("%w: blocked_user_id must be a distinct non-nil user", domain.ErrInvalidArgument)
	}
	if !in.Scope.IsValid() {
		return BlockUserOutput{}, fmt.Errorf("%w: valid block scope (BLOCK or MUTE) is required", domain.ErrInvalidArgument)
	}
	if _, err := s.authorizer.AuthorizeAction(ctx, in.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, new(in.BlockedUserID.UUID()), false); err != nil {
		return BlockUserOutput{}, err
	}

	now := s.clock.Now().UTC()
	rec, err := s.store.UpsertUserBlock(ctx, in.Actor.UserID, in.BlockedUserID, in.Scope, now, func(blk domain.UserBlockRecord) (domain.OutboxEvent, error) {
		return BuildUserBlockedOutboxEvent(blk.BlockerUserID, blk.BlockedUserID, blk.Scope, true, blk.CreatedAt, s.serviceVersion, corrID)
	})
	if err != nil {
		return BlockUserOutput{}, err
	}
	s.notifyOutbox()
	return BlockUserOutput{
		Block:          rec,
		ServiceVersion: s.serviceVersion,
	}, nil
}

// UnblockUserInput carries parameters for [ChatService.UnblockUser].
type UnblockUserInput struct {
	Actor         domain.Actor
	BlockedUserID uuid.UserID
}

// UnblockUserOutput reports whether an active block or mute was removed.
type UnblockUserOutput struct {
	ServiceVersion string
	Removed        bool
}

// UnblockUser removes an existing global block or mute from chat.user_blocks.
func (s *ChatService) UnblockUser(ctx context.Context, in UnblockUserInput) (UnblockUserOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	in.Actor.CorrelationID = corrID

	if err := requireAuthenticatedActor(in.Actor); err != nil {
		return UnblockUserOutput{}, err
	}
	if in.BlockedUserID.IsNil() || in.BlockedUserID == in.Actor.UserID {
		return UnblockUserOutput{}, fmt.Errorf("%w: blocked_user_id must be a distinct non-nil user", domain.ErrInvalidArgument)
	}
	if _, err := s.authorizer.AuthorizeAction(ctx, in.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, new(in.BlockedUserID.UUID()), false); err != nil {
		return UnblockUserOutput{}, err
	}

	now := s.clock.Now().UTC()
	removed, err := s.store.DeleteUserBlock(ctx, in.Actor.UserID, in.BlockedUserID, func() (domain.OutboxEvent, error) {
		return BuildUserBlockedOutboxEvent(in.Actor.UserID, in.BlockedUserID, domain.BlockScopeBlock, false, now, s.serviceVersion, corrID)
	})
	if err != nil {
		return UnblockUserOutput{}, err
	}
	if removed {
		s.notifyOutbox()
	}
	return UnblockUserOutput{
		Removed:        removed,
		ServiceVersion: s.serviceVersion,
	}, nil
}

// ListBlockedUsersInput carries parameters for [ChatService.ListBlockedUsers].
type ListBlockedUsersInput struct {
	Cursor   *uuid.UUID
	Actor    domain.Actor
	PageSize int32
}

// ListBlockedUsersOutput returns paginated global blocks and mutes for actor.
type ListBlockedUsersOutput struct {
	NextCursor     string
	ServiceVersion string
	Blocks         []domain.UserBlockRecord
	HasMore        bool
}

// ListBlockedUsers lists active global blocks and mutes created by actor.
func (s *ChatService) ListBlockedUsers(ctx context.Context, in ListBlockedUsersInput) (ListBlockedUsersOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	in.Actor.CorrelationID = corrID

	if err := requireAuthenticatedActor(in.Actor); err != nil {
		return ListBlockedUsersOutput{}, err
	}
	pageSize, err := domain.ClampPageSize(in.PageSize)
	if err != nil {
		return ListBlockedUsersOutput{}, err
	}
	if _, authErr := s.authorizer.AuthorizeAction(ctx, in.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, nil, false); authErr != nil {
		return ListBlockedUsersOutput{}, authErr
	}

	blocks, nextCursor, hasMore, err := s.store.ListBlockedUsers(ctx, in.Actor.UserID, in.Cursor, pageSize)
	if err != nil {
		return ListBlockedUsersOutput{}, err
	}
	nextCursorStr := ""
	if nextCursor != nil {
		nextCursorStr = nextCursor.String()
	}
	return ListBlockedUsersOutput{
		Blocks:         blocks,
		NextCursor:     nextCursorStr,
		HasMore:        hasMore,
		ServiceVersion: s.serviceVersion,
	}, nil
}

// CheckUsersBlockedOutput reports directional and symmetric BLOCK state.
type CheckUsersBlockedOutput struct {
	ServiceVersion string
	Blocked        bool
	ABlockedB      bool
	BBlockedA      bool
}

// CheckUsersBlocked checks bidirectional BLOCK entries between userA and userB
// for internal callers such as character-registry during CHARACTER_TRANSFER.
func (s *ChatService) CheckUsersBlocked(ctx context.Context, userA, userB uuid.UserID, corrID uuid.CorrelationID) (CheckUsersBlockedOutput, error) {
	ctx, _ = resolveCorrelationID(ctx, corrID)
	if userA.IsNil() || userB.IsNil() {
		return CheckUsersBlockedOutput{}, fmt.Errorf("%w: user_a_id and user_b_id are required", domain.ErrInvalidArgument)
	}
	aBlockedB, bBlockedA, err := s.store.CheckUsersBlocked(ctx, userA, userB)
	if err != nil {
		return CheckUsersBlockedOutput{}, err
	}
	return CheckUsersBlockedOutput{
		Blocked:        aBlockedB || bBlockedA,
		ABlockedB:      aBlockedB,
		BBlockedA:      bBlockedA,
		ServiceVersion: s.serviceVersion,
	}, nil
}

// ModerateMessageInput carries parameters for [ChatService.ModerateMessage].
type ModerateMessageInput struct {
	MessageID    *uuid.UUID
	TargetUserID *uuid.UserID
	Actor        domain.Actor
	Action       domain.ModerationAction
	Reason       string
	ChannelID    uuid.UUID
}

// ModerateMessageOutput returns the persisted immutable ModerationLogRecord.
type ModerateMessageOutput struct {
	ServiceVersion  string
	Log             domain.ModerationLogRecord
	MessageRedacted bool
}

// ModerateMessage executes managing-GM Group redaction or muting or Player/GM
// safety reporting into immutable chat.moderation_logs after PII scrubbing.
func (s *ChatService) ModerateMessage(ctx context.Context, in ModerateMessageInput) (ModerateMessageOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	in.Actor.CorrelationID = corrID

	if err := requireAuthenticatedActor(in.Actor); err != nil {
		return ModerateMessageOutput{}, err
	}
	if in.ChannelID.IsNil() {
		return ModerateMessageOutput{}, fmt.Errorf("%w: channel_id is required", domain.ErrInvalidArgument)
	}
	cleanReason, reasonErr := domain.SanitizeAndValidateModerationReason(in.Reason)
	if reasonErr != nil {
		return ModerateMessageOutput{}, reasonErr
	}

	ch, err := s.store.GetChannelByID(ctx, in.ChannelID)
	if err != nil {
		return ModerateMessageOutput{}, err
	}
	now := s.clock.Now().UTC()

	switch in.Action {
	case domain.ModerationActionRedactMessage:
		if ch.ChannelType != domain.ChannelTypeGroup || ch.GroupID == nil {
			return ModerateMessageOutput{}, fmt.Errorf("%w: REDACT_MESSAGE is restricted to GROUP channels", domain.ErrPermissionDenied)
		}
		if in.MessageID == nil || in.MessageID.IsNil() {
			return ModerateMessageOutput{}, fmt.Errorf("%w: message_id is required for REDACT_MESSAGE", domain.ErrInvalidArgument)
		}
		if _, authErr := s.authorizer.AuthorizeAction(ctx, in.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_MODERATE_GROUP, ch.GroupID, in.MessageID, s.requireGMMFA); authErr != nil {
			return ModerateMessageOutput{}, authErr
		}
		rec, modErr := s.store.RedactMessageAndLog(ctx, repository.RedactMessageParams{
			ChannelID:      ch.ID,
			MessageID:      *in.MessageID,
			ActorUserID:    in.Actor.UserID,
			Reason:         cleanReason,
			ServiceVersion: s.serviceVersion,
			Now:            now,
		}, func(log domain.ModerationLogRecord) (domain.OutboxEvent, error) {
			return BuildMessageModeratedOutboxEvent(log, s.serviceVersion, corrID)
		})
		if modErr != nil {
			return ModerateMessageOutput{}, modErr
		}
		s.notifyOutbox()
		return ModerateMessageOutput{
			Log:             rec,
			MessageRedacted: true,
			ServiceVersion:  s.serviceVersion,
		}, nil

	case domain.ModerationActionMuteInGroup:
		if ch.ChannelType != domain.ChannelTypeGroup || ch.GroupID == nil {
			return ModerateMessageOutput{}, fmt.Errorf("%w: MUTE_IN_GROUP is restricted to GROUP channels", domain.ErrPermissionDenied)
		}
		if in.TargetUserID == nil || in.TargetUserID.IsNil() || *in.TargetUserID == in.Actor.UserID {
			return ModerateMessageOutput{}, fmt.Errorf("%w: distinct target_user_id is required for MUTE_IN_GROUP", domain.ErrInvalidArgument)
		}
		if _, authErr := s.authorizer.AuthorizeAction(ctx, in.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_MODERATE_GROUP, ch.GroupID, new(in.TargetUserID.UUID()), s.requireGMMFA); authErr != nil {
			return ModerateMessageOutput{}, authErr
		}
		rec, modErr := s.store.RecordModerationLog(ctx, repository.RecordModerationParams{
			ChannelID:      ch.ID,
			ActorUserID:    in.Actor.UserID,
			TargetUserID:   in.TargetUserID,
			Action:         domain.ModerationActionMuteInGroup,
			Reason:         cleanReason,
			ServiceVersion: s.serviceVersion,
			Now:            now,
		}, func(log domain.ModerationLogRecord) (domain.OutboxEvent, error) {
			return BuildMessageModeratedOutboxEvent(log, s.serviceVersion, corrID)
		})
		if modErr != nil {
			return ModerateMessageOutput{}, modErr
		}
		s.notifyOutbox()
		return ModerateMessageOutput{
			Log:             rec,
			MessageRedacted: false,
			ServiceVersion:  s.serviceVersion,
		}, nil

	case domain.ModerationActionReportContent:
		if (in.MessageID == nil || in.MessageID.IsNil()) && (in.TargetUserID == nil || in.TargetUserID.IsNil()) {
			return ModerateMessageOutput{}, fmt.Errorf("%w: message_id or target_user_id is required for REPORT_CONTENT", domain.ErrInvalidArgument)
		}
		if authErr := s.authorizeChannelRead(ctx, in.Actor, ch); authErr != nil {
			return ModerateMessageOutput{}, authErr
		}
		rec, modErr := s.store.RecordModerationLog(ctx, repository.RecordModerationParams{
			ChannelID:      ch.ID,
			MessageID:      in.MessageID,
			ActorUserID:    in.Actor.UserID,
			TargetUserID:   in.TargetUserID,
			Action:         domain.ModerationActionReportContent,
			Reason:         cleanReason,
			ServiceVersion: s.serviceVersion,
			Now:            now,
		}, func(log domain.ModerationLogRecord) (domain.OutboxEvent, error) {
			return BuildMessageModeratedOutboxEvent(log, s.serviceVersion, corrID)
		})
		if modErr != nil {
			return ModerateMessageOutput{}, modErr
		}
		s.notifyOutbox()
		return ModerateMessageOutput{
			Log:             rec,
			MessageRedacted: false,
			ServiceVersion:  s.serviceVersion,
		}, nil

	default:
		return ModerateMessageOutput{}, fmt.Errorf("%w: unsupported external moderation action %q", domain.ErrInvalidArgument, in.Action)
	}
}

// CollectUserDataExportOutput wraps the GDPR Art. 15/20 JSON export payload.
type CollectUserDataExportOutput struct {
	ContextName    string
	ServiceVersion string
	PayloadJSON    []byte
	HasData        bool
}

// CollectUserDataExport implements UserDataExportCollector for GDPR Art. 15/20
// exports, returning strictly the data subject's own sent messages, world
// preferences, outgoing blocks, and read markers while excluding other users'
// private messages and moderation reports (ADR-0025).
func (s *ChatService) CollectUserDataExport(ctx context.Context, userID uuid.UserID, corrID uuid.CorrelationID) (CollectUserDataExportOutput, error) {
	ctx, _ = resolveCorrelationID(ctx, corrID)
	if userID.IsNil() {
		return CollectUserDataExportOutput{}, fmt.Errorf("%w: user_id is required", domain.ErrInvalidArgument)
	}

	exportData, err := s.store.CollectUserDataExport(ctx, userID, s.clock.Now().UTC())
	if err != nil {
		return CollectUserDataExportOutput{}, err
	}
	if !exportData.HasAnyData() {
		return CollectUserDataExportOutput{
			ContextName:    eventProducerService,
			HasData:        false,
			ServiceVersion: s.serviceVersion,
		}, nil
	}

	rawJSON, err := json.Marshal(exportData)
	if err != nil {
		return CollectUserDataExportOutput{}, fmt.Errorf("marshal chat-service gdpr export json: %w", err)
	}
	return CollectUserDataExportOutput{
		ContextName:    eventProducerService,
		PayloadJSON:    rawJSON,
		HasData:        true,
		ServiceVersion: s.serviceVersion,
	}, nil
}

func (s *ChatService) resolveExistingChannel(
	ctx context.Context,
	callerID uuid.UserID,
	channelID *uuid.UUID,
	chType domain.ChannelType,
	worldServerID *uuid.UUID,
	groupID *uuid.GroupID,
	peerUserID *uuid.UserID,
) (domain.ChatChannel, error) {
	if channelID != nil && !channelID.IsNil() {
		ch, err := s.store.GetChannelByID(ctx, *channelID)
		if err != nil {
			return domain.ChatChannel{}, err
		}
		if chType != "" && ch.ChannelType != chType {
			return domain.ChatChannel{}, fmt.Errorf("%w: channel_type does not match target channel_id", domain.ErrInvalidArgument)
		}
		return ch, nil
	}

	switch chType {
	case domain.ChannelTypeGlobal:
		if worldServerID == nil || worldServerID.IsNil() {
			return domain.ChatChannel{}, fmt.Errorf("%w: world_server_id or channel_id is required", domain.ErrInvalidArgument)
		}
		return s.store.GetChannelByWorldServerID(ctx, *worldServerID)
	case domain.ChannelTypeGroup:
		if groupID == nil || groupID.IsNil() {
			return domain.ChatChannel{}, fmt.Errorf("%w: group_id or channel_id is required", domain.ErrInvalidArgument)
		}
		return s.store.GetChannelByGroupID(ctx, *groupID)
	case domain.ChannelTypeDirect:
		if peerUserID == nil || peerUserID.IsNil() {
			return domain.ChatChannel{}, fmt.Errorf("%w: peer_user_id or channel_id is required", domain.ErrInvalidArgument)
		}
		low, high, err := domain.CanonicalDMPair(callerID, *peerUserID)
		if err != nil {
			return domain.ChatChannel{}, err
		}
		return s.store.GetChannelByDMPair(ctx, low, high)
	default:
		return domain.ChatChannel{}, fmt.Errorf("%w: channel_id or channel_type target is required", domain.ErrInvalidArgument)
	}
}

func (s *ChatService) authorizeChannelRead(ctx context.Context, actor domain.Actor, ch domain.ChatChannel) error {
	switch ch.ChannelType {
	case domain.ChannelTypeGlobal:
		_, err := s.authorizer.AuthorizeAction(ctx, actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, &ch.ID, false)
		return err
	case domain.ChannelTypeGroup:
		_, err := s.authorizer.AuthorizeAction(ctx, actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, ch.GroupID, &ch.ID, false)
		return err
	case domain.ChannelTypeDirect:
		if _, err := s.authorizer.AuthorizeAction(ctx, actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, &ch.ID, false); err != nil {
			return err
		}
		if ch.DMUserLowID == nil || ch.DMUserHighID == nil || (actor.UserID != *ch.DMUserLowID && actor.UserID != *ch.DMUserHighID) {
			return fmt.Errorf("%w: caller is not a participant in this direct channel", domain.ErrPermissionDenied)
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported channel type %q", domain.ErrFailedPrecondition, ch.ChannelType)
	}
}

func (s *ChatService) resolveGlobalChannel(ctx context.Context, srv domain.WorldServer) (domain.ChatChannel, error) {
	if srv.GlobalChannelID != nil && !srv.GlobalChannelID.IsNil() {
		ch, err := s.store.GetChannelByID(ctx, *srv.GlobalChannelID)
		if err == nil {
			return ch, nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return domain.ChatChannel{}, err
		}
	}
	return s.store.GetChannelByWorldServerID(ctx, srv.ID)
}

func (s *ChatService) adjustSwitchOccupancyBestEffort(ctx context.Context, prevID *uuid.UUID, targetID uuid.UUID, corrID uuid.CorrelationID) {
	if prevID != nil && !prevID.IsNil() && *prevID != targetID {
		s.adjustOccupancyBestEffort(ctx, *prevID, -1, corrID)
	}
	s.adjustOccupancyBestEffort(ctx, targetID, 1, corrID)
}

func (s *ChatService) adjustOccupancyBestEffort(ctx context.Context, worldID uuid.UUID, delta int32, corrID uuid.CorrelationID) {
	adjCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.callTimeout)
	defer cancel()
	if err := s.worldDir.AdjustOccupancy(adjCtx, worldID, delta, corrID); err != nil {
		s.logger.WarnContext(ctx, "best-effort world server occupancy adjustment failed",
			slog.String("world_server_id", worldID.String()),
			slog.Int("delta", int(delta)),
			slog.String("error", err.Error()),
		)
	}
}

func (s *ChatService) auditFilterRejection(ctx context.Context, channelID *uuid.UUID, actorID uuid.UserID, now time.Time, corrID uuid.CorrelationID) {
	if channelID == nil || channelID.IsNil() {
		return
	}
	_, err := s.store.RecordModerationLog(ctx, repository.RecordModerationParams{
		ChannelID:      *channelID,
		ActorUserID:    actorID,
		TargetUserID:   &actorID,
		Action:         domain.ModerationActionFilterRejected,
		Reason:         domain.AutomatedFilterReason,
		ServiceVersion: s.serviceVersion,
		Now:            now,
	}, func(log domain.ModerationLogRecord) (domain.OutboxEvent, error) {
		return BuildMessageModeratedOutboxEvent(log, s.serviceVersion, corrID)
	})
	if err != nil {
		s.logger.WarnContext(ctx, "failed to record automated safety filter moderation log",
			slog.String("channel_id", channelID.String()),
			slog.String("error", err.Error()),
		)
		return
	}
	s.notifyOutbox()
}

func (s *ChatService) notifyOutbox() {
	if s.outbox != nil {
		s.outbox.Notify()
	}
}

func (s *ChatService) recordSafetyRejection(ctx context.Context, kind string) {
	if s.safetyRejections != nil {
		s.safetyRejections.Add(ctx, 1, metric.WithAttributes(attribute.String("kind", kind)))
	}
}

func requireAuthenticatedActor(actor domain.Actor) error {
	if actor.UserID.IsNil() {
		return fmt.Errorf("%w: actor.user_id is required", domain.ErrUnauthenticated)
	}
	return nil
}

func resolveCorrelationID(ctx context.Context, provided uuid.CorrelationID) (context.Context, uuid.CorrelationID) {
	corr := provided
	if corr.IsNil() {
		if existing, ok := logging.CorrelationIDFromContext(ctx); ok && !existing.IsNil() {
			corr = existing
		} else {
			gen, err := uuid.NewCorrelationID()
			if err == nil {
				corr = gen
			}
		}
	}
	if !corr.IsNil() {
		ctx = logging.WithCorrelationID(ctx, corr)
	}
	return ctx, corr
}
