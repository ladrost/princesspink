// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"fmt"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
)

const eventProducerService = "chat-service"

// BuildMessageCreatedOutboxEvent builds a strictly non-PII [domain.OutboxEvent]
// carrying [chatv1.ChatMessageCreatedEvent] routed to CHAT_WORLD, CHAT_GROUP,
// or CHAT_DM depending on channel.ChannelType.
func BuildMessageCreatedOutboxEvent(
	channel domain.ChatChannel,
	msg domain.ChatMessage,
	serviceVersion string,
	corrID uuid.CorrelationID,
) (domain.OutboxEvent, error) {
	subject, err := messageNotificationSubject(channel)
	if err != nil {
		return domain.OutboxEvent{}, err
	}

	ev := &chatv1.ChatMessageCreatedEvent{
		MessageId:    toProtoUUID(msg.ID),
		ChannelId:    toProtoUUID(channel.ID),
		ChannelType:  channelTypeToProto(channel.ChannelType),
		SenderUserId: toProtoUUID(msg.SenderUserID.UUID()),
		MessageKind:  messageKindToProto(msg.MessageKind),
		BodyCharLen:  msg.BodyCharLen,
		IsRedacted:   msg.IsRedacted,
		SentAt:       timestamppb.New(msg.SentAt.UTC()),
	}
	if channel.WorldServerID != nil && !channel.WorldServerID.IsNil() {
		ev.WorldServerId = toProtoUUID(*channel.WorldServerID)
	}
	if channel.GroupID != nil && !channel.GroupID.IsNil() {
		ev.GroupId = toProtoUUID(channel.GroupID.UUID())
	}
	if channel.DMUserLowID != nil && !channel.DMUserLowID.IsNil() {
		ev.DmUserLowId = toProtoUUID(channel.DMUserLowID.UUID())
	}
	if channel.DMUserHighID != nil && !channel.DMUserHighID.IsNil() {
		ev.DmUserHighId = toProtoUUID(channel.DMUserHighID.UUID())
	}

	return wrapEnvelope(subject, "chat.message.created", msg.ID, msg.SentAt, serviceVersion, corrID, ev)
}

// BuildWorldSwitchedOutboxEvent builds a non-PII [chatv1.ChatWorldSwitchedEvent]
// routed to CHAT_WORLD ("chat.world.switched").
func BuildWorldSwitchedOutboxEvent(
	userID uuid.UserID,
	prevWorldID *uuid.UUID,
	targetWorldID uuid.UUID,
	switchedAt time.Time,
	serviceVersion string,
	corrID uuid.CorrelationID,
) (domain.OutboxEvent, error) {
	ev := &chatv1.ChatWorldSwitchedEvent{
		UserId:              toProtoUUID(userID.UUID()),
		TargetWorldServerId: toProtoUUID(targetWorldID),
		SwitchedAt:          timestamppb.New(switchedAt.UTC()),
	}
	if prevWorldID != nil && !prevWorldID.IsNil() {
		ev.PreviousWorldServerId = toProtoUUID(*prevWorldID)
	}
	return wrapEnvelope("chat.world.switched", "chat.world.switched", userID.UUID(), switchedAt, serviceVersion, corrID, ev)
}

// BuildUserBlockedOutboxEvent builds a non-PII [chatv1.ChatUserBlockedEvent]
// routed to CHAT_WORLD ("chat.user.blocked").
func BuildUserBlockedOutboxEvent(
	blockerID, blockedID uuid.UserID,
	scope domain.BlockScope,
	blocked bool,
	occurredAt time.Time,
	serviceVersion string,
	corrID uuid.CorrelationID,
) (domain.OutboxEvent, error) {
	ev := &chatv1.ChatUserBlockedEvent{
		BlockerUserId: toProtoUUID(blockerID.UUID()),
		BlockedUserId: toProtoUUID(blockedID.UUID()),
		Scope:         blockScopeToProto(scope),
		Blocked:       blocked,
		OccurredAt:    timestamppb.New(occurredAt.UTC()),
	}
	return wrapEnvelope("chat.user.blocked", "chat.user.blocked", blockerID.UUID(), occurredAt, serviceVersion, corrID, ev)
}

// BuildMessageModeratedOutboxEvent builds a non-PII [chatv1.ChatMessageModeratedEvent]
// routed to CHAT_WORLD ("chat.message.moderated").
func BuildMessageModeratedOutboxEvent(
	log domain.ModerationLogRecord,
	serviceVersion string,
	corrID uuid.CorrelationID,
) (domain.OutboxEvent, error) {
	ev := &chatv1.ChatMessageModeratedEvent{
		ModerationLogId: toProtoUUID(log.ID),
		ChannelId:       toProtoUUID(log.ChannelID),
		ActorUserId:     toProtoUUID(log.ActorUserID.UUID()),
		Action:          moderationActionToProto(log.Action),
		OccurredAt:      timestamppb.New(log.OccurredAt.UTC()),
	}
	if log.TargetMessageID != nil && !log.TargetMessageID.IsNil() {
		ev.MessageId = toProtoUUID(*log.TargetMessageID)
	}
	if log.TargetUserID != nil && !log.TargetUserID.IsNil() {
		ev.TargetUserId = toProtoUUID(log.TargetUserID.UUID())
	}
	return wrapEnvelope("chat.message.moderated", "chat.message.moderated", log.ID, log.OccurredAt, serviceVersion, corrID, ev)
}

// BuildUserErasureRedactedOutboxEvent builds a non-PII [chatv1.ChatUserErasureRedactedEvent]
// routed to CHAT_WORLD ("chat.user.erasure_redacted") once GDPR Art. 17 cleanup commits.
func BuildUserErasureRedactedOutboxEvent(
	gdprRequestID uuid.UUID,
	erasedUserID uuid.UserID,
	res domain.ErasureResult,
	redactedAt time.Time,
	serviceVersion string,
	corrID uuid.CorrelationID,
) (domain.OutboxEvent, error) {
	ev := &chatv1.ChatUserErasureRedactedEvent{
		GdprRequestId:          toProtoUUID(gdprRequestID),
		ErasedUserId:           toProtoUUID(erasedUserID.UUID()),
		RedactedMessageCount:   res.RedactedMessageCount,
		DeletedPreferenceCount: res.DeletedPreferenceCount,
		DeletedBlockCount:      res.DeletedBlockCount,
		DeletedReadMarkerCount: res.DeletedReadMarkerCount,
		RedactedAt:             timestamppb.New(redactedAt.UTC()),
	}
	return wrapEnvelope("chat.user.erasure_redacted", "chat.user.erasure_redacted", erasedUserID.UUID(), redactedAt, serviceVersion, corrID, ev)
}

func messageNotificationSubject(ch domain.ChatChannel) (string, error) {
	switch ch.ChannelType {
	case domain.ChannelTypeGlobal:
		if ch.WorldServerID == nil || ch.WorldServerID.IsNil() {
			return "", fmt.Errorf("%w: GLOBAL channel missing world_server_id", domain.ErrFailedPrecondition)
		}
		return "chat.world." + ch.WorldServerID.String(), nil
	case domain.ChannelTypeGroup:
		if ch.GroupID == nil || ch.GroupID.IsNil() {
			return "", fmt.Errorf("%w: GROUP channel missing group_id", domain.ErrFailedPrecondition)
		}
		return "chat.group." + ch.GroupID.String(), nil
	case domain.ChannelTypeDirect:
		if ch.DMUserLowID == nil || ch.DMUserHighID == nil || ch.DMUserLowID.IsNil() || ch.DMUserHighID.IsNil() {
			return "", fmt.Errorf("%w: DIRECT channel missing canonical participant IDs", domain.ErrFailedPrecondition)
		}
		return "chat.dm." + ch.DMUserLowID.String() + "." + ch.DMUserHighID.String(), nil
	default:
		return "", fmt.Errorf("%w: unsupported channel type %q", domain.ErrFailedPrecondition, ch.ChannelType)
	}
}

func wrapEnvelope(
	subject string,
	eventType string,
	aggregateID uuid.UUID,
	occurredAt time.Time,
	serviceVersion string,
	corrID uuid.CorrelationID,
	payload proto.Message,
) (domain.OutboxEvent, error) {
	eventID, err := uuid.NewV7()
	if err != nil {
		return domain.OutboxEvent{}, fmt.Errorf("generate outbox event uuidv7: %w", err)
	}
	if corrID.IsNil() {
		freshCorr, corrErr := uuid.NewCorrelationID()
		if corrErr != nil {
			return domain.OutboxEvent{}, fmt.Errorf("generate fallback correlation_id: %w", corrErr)
		}
		corrID = freshCorr
	}
	ver := serviceVersion
	if ver == "" {
		ver = "0.1.0"
	}
	anyPayload, err := anypb.New(payload)
	if err != nil {
		return domain.OutboxEvent{}, fmt.Errorf("marshal %s anypb payload: %w", eventType, err)
	}
	env := &commonv1.EventEnvelope{
		EventId:         toProtoUUID(eventID),
		Subject:         subject,
		ProducerService: eventProducerService,
		ServiceVersion:  ver,
		SchemaVersion:   "v1",
		CorrelationId:   toProtoUUID(corrID.UUID()),
		OccurredAt:      timestamppb.New(occurredAt.UTC()),
		Payload:         anyPayload,
	}
	bytes, err := proto.Marshal(env)
	if err != nil {
		return domain.OutboxEvent{}, fmt.Errorf("marshal %s EventEnvelope: %w", eventType, err)
	}
	return domain.OutboxEvent{
		ID:          eventID,
		AggregateID: aggregateID,
		EventType:   eventType,
		Subject:     subject,
		Payload:     bytes,
		Headers: map[string]string{
			"x-correlation-id":  corrID.String(),
			"x-event-type":      eventType,
			"x-service-version": ver,
			"x-producer":        eventProducerService,
		},
		CreatedAt: occurredAt.UTC(),
	}, nil
}

func toProtoUUID(id uuid.UUID) *commonv1.Uuid {
	if id.IsNil() {
		return nil
	}
	return &commonv1.Uuid{Value: id.String()}
}

func channelTypeToProto(t domain.ChannelType) chatv1.ChannelType {
	switch t {
	case domain.ChannelTypeGlobal:
		return chatv1.ChannelType_CHANNEL_TYPE_GLOBAL
	case domain.ChannelTypeGroup:
		return chatv1.ChannelType_CHANNEL_TYPE_GROUP
	case domain.ChannelTypeDirect:
		return chatv1.ChannelType_CHANNEL_TYPE_DIRECT
	default:
		return chatv1.ChannelType_CHANNEL_TYPE_UNSPECIFIED
	}
}

func messageKindToProto(k domain.MessageKind) chatv1.MessageKind {
	switch k {
	case domain.MessageKindText:
		return chatv1.MessageKind_MESSAGE_KIND_USER_TEXT
	case domain.MessageKindTabletopEvent:
		return chatv1.MessageKind_MESSAGE_KIND_TABLETOP_EVENT_CARD
	case domain.MessageKindSystemNotice:
		return chatv1.MessageKind_MESSAGE_KIND_SYSTEM_NOTICE
	default:
		return chatv1.MessageKind_MESSAGE_KIND_UNSPECIFIED
	}
}

func blockScopeToProto(s domain.BlockScope) chatv1.BlockScope {
	switch s {
	case domain.BlockScopeBlock:
		return chatv1.BlockScope_BLOCK_SCOPE_BLOCK
	case domain.BlockScopeMute:
		return chatv1.BlockScope_BLOCK_SCOPE_MUTE
	default:
		return chatv1.BlockScope_BLOCK_SCOPE_UNSPECIFIED
	}
}

func moderationActionToProto(a domain.ModerationAction) chatv1.ModerationAction {
	switch a {
	case domain.ModerationActionRedactMessage:
		return chatv1.ModerationAction_MODERATION_ACTION_REDACT_MESSAGE
	case domain.ModerationActionMuteInGroup:
		return chatv1.ModerationAction_MODERATION_ACTION_MUTE_IN_GROUP
	case domain.ModerationActionReportContent:
		return chatv1.ModerationAction_MODERATION_ACTION_REPORT_CONTENT
	case domain.ModerationActionFilterRejected:
		return chatv1.ModerationAction_MODERATION_ACTION_FILTER_REJECTED
	default:
		return chatv1.ModerationAction_MODERATION_ACTION_UNSPECIFIED
	}
}
