// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"time"

	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
	"github.com/ladrost/princesspink/services/chat-service/internal/repository"
)

// ChatStore defines consumer-side persistence operations implemented by
// [*repository.ChatRepository] for chat-service domain use cases.
type ChatStore interface {
	GetChannelByID(ctx context.Context, channelID uuid.UUID) (domain.ChatChannel, error)
	GetChannelByWorldServerID(ctx context.Context, worldServerID uuid.UUID) (domain.ChatChannel, error)
	GetChannelByGroupID(ctx context.Context, groupID uuid.GroupID) (domain.ChatChannel, error)
	GetChannelByDMPair(ctx context.Context, lowID, highID uuid.UserID) (domain.ChatChannel, error)
	SendMessage(ctx context.Context, p repository.SendMessageParams, buildOutbox repository.OutboxEventBuilder) (repository.SendMessageResult, error)
	FetchChannelHistory(ctx context.Context, ch domain.ChatChannel, viewerUserID uuid.UserID, beforeMsgID, afterMsgID *uuid.UUID, limit int) ([]domain.ChatMessage, bool, error)
	ListUserChannels(ctx context.Context, viewerUserID uuid.UserID, filter *domain.ChannelType, allowedGroupIDs []uuid.GroupID, cursor *uuid.UUID, pageSize int) ([]domain.ChatChannel, *uuid.UUID, bool, error)
	MarkChannelRead(ctx context.Context, userID uuid.UserID, channelID uuid.UUID, lastReadMessageID uuid.UUID, now time.Time) (uuid.UUID, time.Time, error)
	GetUserWorldPreference(ctx context.Context, userID uuid.UserID) (domain.UserWorldPreference, bool, error)
	InitOrRepairWorldPreference(ctx context.Context, userID uuid.UserID, worldServerID uuid.UUID, initialSwitchedAt, now time.Time) (domain.UserWorldPreference, bool, error)
	SwitchWorldPreference(ctx context.Context, userID uuid.UserID, targetWorldID uuid.UUID, cooldown time.Duration, now time.Time, buildOutbox func(prevWorldID *uuid.UUID, switchedAt time.Time) (domain.OutboxEvent, error)) (repository.SwitchWorldResult, error)
	UpsertUserBlock(ctx context.Context, blockerID, blockedID uuid.UserID, scope domain.BlockScope, now time.Time, buildOutbox func(rec domain.UserBlockRecord) (domain.OutboxEvent, error)) (domain.UserBlockRecord, error)
	DeleteUserBlock(ctx context.Context, blockerID, blockedID uuid.UserID, buildOutbox func() (domain.OutboxEvent, error)) (bool, error)
	ListBlockedUsers(ctx context.Context, blockerID uuid.UserID, cursorBlockedID *uuid.UUID, pageSize int) ([]domain.UserBlockRecord, *uuid.UUID, bool, error)
	CheckUsersBlocked(ctx context.Context, userA, userB uuid.UserID) (aBlockedB, bBlockedA bool, err error)
	RedactMessageAndLog(ctx context.Context, p repository.RedactMessageParams, buildOutbox func(log domain.ModerationLogRecord) (domain.OutboxEvent, error)) (domain.ModerationLogRecord, error)
	RecordModerationLog(ctx context.Context, p repository.RecordModerationParams, buildOutbox func(log domain.ModerationLogRecord) (domain.OutboxEvent, error)) (domain.ModerationLogRecord, error)
	CollectUserDataExport(ctx context.Context, userID uuid.UserID, now time.Time) (domain.UserDataExport, error)
	ApplyUserErasure(ctx context.Context, userID uuid.UserID, buildOutbox func(res domain.ErasureResult) (domain.OutboxEvent, error)) (domain.ErasureResult, error)
}

// AuthorizationDecision carries synchronous RBAC and optional Group status
// verified against user-admin.
type AuthorizationDecision struct {
	Role        domain.Role
	GroupStatus *domain.GroupStatus
}

// Authorizer synchronously verifies actor status, RBAC permissions, and optional
// Group membership or managing-GM rights against user-admin.
type Authorizer interface {
	AuthorizeAction(
		ctx context.Context,
		actor domain.Actor,
		action useradminv1.AuthorizationAction,
		groupID *uuid.GroupID,
		targetResourceID *uuid.UUID,
		requireMFA bool,
	) (AuthorizationDecision, error)
}

// GroupMembershipReader queries active campaign Group IDs accessible to actor
// via user-admin so ListUserChannels enforces strict Group isolation.
type GroupMembershipReader interface {
	ListAccessibleGroupIDs(ctx context.Context, actor domain.Actor) ([]uuid.GroupID, error)
}

// WorldDirectoryClient queries authoritative World Chat Server metadata,
// capacity recommendations, and occupancy adjustments from chat-world-registry.
type WorldDirectoryClient interface {
	GetWorldServer(ctx context.Context, worldServerID uuid.UUID, corrID uuid.CorrelationID) (domain.WorldServer, error)
	RecommendWorldServer(ctx context.Context, userID uuid.UserID, corrID uuid.CorrelationID) (domain.WorldServer, error)
	AdjustOccupancy(ctx context.Context, worldServerID uuid.UUID, delta int32, corrID uuid.CorrelationID) error
}

// GdprAckClient reports GDPR Art. 19 downstream erasure acknowledgments to
// user-admin.GdprService (ADR-0025).
type GdprAckClient interface {
	RecordErasureAck(ctx context.Context, requestID, userID uuid.UUID, serviceVersion string, correlationID uuid.CorrelationID) error
}

// MessageLimiter enforces per-user sliding-window send rate limits.
type MessageLimiter interface {
	Allow(userID uuid.UserID, now time.Time) bool
}

// OutboxNotifier wakes the transactional outbox relay immediately after commit.
type OutboxNotifier interface {
	Notify()
}

// Clock provides UTC timestamps for deterministic service testing.
type Clock interface {
	Now() time.Time
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now().UTC() }
