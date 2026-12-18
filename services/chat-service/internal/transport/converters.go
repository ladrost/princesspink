// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"fmt"

	"google.golang.org/protobuf/types/known/timestamppb"

	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
)

func actorFromProto(pb *commonv1.ActorContext) (domain.Actor, error) {
	if pb == nil {
		return domain.Actor{}, fmt.Errorf("%w: actor context is required", domain.ErrUnauthenticated)
	}
	userID, err := uuid.ParseUserID(pb.GetUserId().GetValue())
	if err != nil {
		return domain.Actor{}, fmt.Errorf("%w: invalid actor user_id: %w", domain.ErrUnauthenticated, err)
	}
	var sessID uuid.UUID
	if rawSess := pb.GetSessionId().GetValue(); rawSess != "" {
		parsedSess, sessErr := uuid.ParseNonNil(rawSess)
		if sessErr != nil {
			return domain.Actor{}, fmt.Errorf("%w: invalid actor session_id: %w", domain.ErrUnauthenticated, sessErr)
		}
		sessID = parsedSess
	}
	corrID, err := optionalCorrelationIDFromProto(pb.GetCorrelationId())
	if err != nil {
		return domain.Actor{}, err
	}
	return domain.Actor{
		UserID:        userID,
		SessionID:     sessID,
		CorrelationID: corrID,
		Role:          roleFromProto(pb.GetRole()),
		MFAVerified:   pb.GetMfaVerified(),
	}, nil
}

func roleFromProto(r commonv1.Role) domain.Role {
	switch r {
	case commonv1.Role_ROLE_PLAYER:
		return domain.RolePlayer
	case commonv1.Role_ROLE_GAME_MASTER:
		return domain.RoleGameMaster
	case commonv1.Role_ROLE_SYSTEM_ADMIN:
		return domain.RoleSystemAdmin
	case commonv1.Role_ROLE_SCIENTIST:
		return domain.RoleScientist
	default:
		return ""
	}
}

func parseRequiredUUID(idPB *commonv1.Uuid, field string) (uuid.UUID, error) {
	if idPB == nil || idPB.GetValue() == "" {
		return uuid.Nil, fmt.Errorf("%w: %s is required", domain.ErrInvalidArgument, field)
	}
	parsed, err := uuid.ParseNonNil(idPB.GetValue())
	if err != nil {
		return uuid.Nil, fmt.Errorf("%w: invalid %s: %w", domain.ErrInvalidArgument, field, err)
	}
	return parsed, nil
}

func parseRequiredUserID(idPB *commonv1.Uuid, field string) (uuid.UserID, error) {
	if idPB == nil || idPB.GetValue() == "" {
		return uuid.UserID{}, fmt.Errorf("%w: %s is required", domain.ErrInvalidArgument, field)
	}
	parsed, err := uuid.ParseUserID(idPB.GetValue())
	if err != nil {
		return uuid.UserID{}, fmt.Errorf("%w: invalid %s: %w", domain.ErrInvalidArgument, field, err)
	}
	return parsed, nil
}

func parseOptionalUUID(idPB *commonv1.Uuid, field string) (*uuid.UUID, error) {
	if idPB == nil || idPB.GetValue() == "" {
		return nil, nil
	}
	parsed, err := uuid.ParseNonNil(idPB.GetValue())
	if err != nil {
		return nil, fmt.Errorf("%w: invalid %s: %w", domain.ErrInvalidArgument, field, err)
	}
	return &parsed, nil
}

func parseOptionalUserID(idPB *commonv1.Uuid, field string) (*uuid.UserID, error) {
	if idPB == nil || idPB.GetValue() == "" {
		return nil, nil
	}
	parsed, err := uuid.ParseUserID(idPB.GetValue())
	if err != nil {
		return nil, fmt.Errorf("%w: invalid %s: %w", domain.ErrInvalidArgument, field, err)
	}
	return &parsed, nil
}

func parseOptionalGroupID(idPB *commonv1.Uuid, field string) (*uuid.GroupID, error) {
	if idPB == nil || idPB.GetValue() == "" {
		return nil, nil
	}
	parsed, err := uuid.ParseGroupID(idPB.GetValue())
	if err != nil {
		return nil, fmt.Errorf("%w: invalid %s: %w", domain.ErrInvalidArgument, field, err)
	}
	return &parsed, nil
}

func parseOptionalCursorUUID(raw string) (*uuid.UUID, error) {
	if raw == "" {
		return nil, nil
	}
	parsed, err := uuid.ParseNonNil(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid pagination cursor: %w", domain.ErrInvalidArgument, err)
	}
	return &parsed, nil
}

func optionalCorrelationIDFromProto(idPB *commonv1.Uuid) (uuid.CorrelationID, error) {
	if idPB == nil || idPB.GetValue() == "" {
		return uuid.CorrelationID{}, nil
	}
	corrID, err := uuid.ParseCorrelationID(idPB.GetValue())
	if err != nil {
		return uuid.CorrelationID{}, fmt.Errorf("%w: invalid correlation_id: %w", domain.ErrInvalidArgument, err)
	}
	return corrID, nil
}

func optionalChannelTypeFromProto(ct chatv1.ChannelType) (domain.ChannelType, error) {
	switch ct {
	case chatv1.ChannelType_CHANNEL_TYPE_UNSPECIFIED:
		return "", nil
	case chatv1.ChannelType_CHANNEL_TYPE_GLOBAL:
		return domain.ChannelTypeGlobal, nil
	case chatv1.ChannelType_CHANNEL_TYPE_GROUP:
		return domain.ChannelTypeGroup, nil
	case chatv1.ChannelType_CHANNEL_TYPE_DIRECT:
		return domain.ChannelTypeDirect, nil
	default:
		return "", fmt.Errorf("%w: unsupported channel_type %s", domain.ErrInvalidArgument, ct.String())
	}
}

func channelTypeToProto(ct domain.ChannelType) chatv1.ChannelType {
	switch ct {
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

func messageKindFromProto(mk chatv1.MessageKind) (domain.MessageKind, error) {
	switch mk {
	case chatv1.MessageKind_MESSAGE_KIND_USER_TEXT:
		return domain.MessageKindText, nil
	case chatv1.MessageKind_MESSAGE_KIND_TABLETOP_EVENT_CARD:
		return domain.MessageKindTabletopEvent, nil
	case chatv1.MessageKind_MESSAGE_KIND_SYSTEM_NOTICE:
		return domain.MessageKindSystemNotice, nil
	default:
		return "", fmt.Errorf("%w: unsupported message_kind %s", domain.ErrInvalidArgument, mk.String())
	}
}

func messageKindToProto(mk domain.MessageKind) chatv1.MessageKind {
	switch mk {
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

func blockScopeFromProto(bs chatv1.BlockScope) (domain.BlockScope, error) {
	switch bs {
	case chatv1.BlockScope_BLOCK_SCOPE_BLOCK:
		return domain.BlockScopeBlock, nil
	case chatv1.BlockScope_BLOCK_SCOPE_MUTE:
		return domain.BlockScopeMute, nil
	default:
		return "", fmt.Errorf("%w: unsupported block scope %s", domain.ErrInvalidArgument, bs.String())
	}
}

func blockScopeToProto(bs domain.BlockScope) chatv1.BlockScope {
	switch bs {
	case domain.BlockScopeBlock:
		return chatv1.BlockScope_BLOCK_SCOPE_BLOCK
	case domain.BlockScopeMute:
		return chatv1.BlockScope_BLOCK_SCOPE_MUTE
	default:
		return chatv1.BlockScope_BLOCK_SCOPE_UNSPECIFIED
	}
}

func moderationActionFromProto(a chatv1.ModerationAction) (domain.ModerationAction, error) {
	switch a {
	case chatv1.ModerationAction_MODERATION_ACTION_REDACT_MESSAGE:
		return domain.ModerationActionRedactMessage, nil
	case chatv1.ModerationAction_MODERATION_ACTION_MUTE_IN_GROUP:
		return domain.ModerationActionMuteInGroup, nil
	case chatv1.ModerationAction_MODERATION_ACTION_REPORT_CONTENT:
		return domain.ModerationActionReportContent, nil
	case chatv1.ModerationAction_MODERATION_ACTION_FILTER_REJECTED:
		return domain.ModerationActionFilterRejected, nil
	default:
		return "", fmt.Errorf("%w: unsupported moderation_action %s", domain.ErrInvalidArgument, a.String())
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

func tabletopCardFromProto(pb *chatv1.TabletopEventCard) (*domain.TabletopEventCard, error) {
	if pb == nil {
		return nil, nil
	}
	gid, err := parseOptionalGroupID(pb.GetGroupId(), "tabletop_card.group_id")
	if err != nil {
		return nil, err
	}
	var roll *int32
	if pb.D20Roll != nil {
		r := pb.GetD20Roll()
		roll = &r
	}
	return &domain.TabletopEventCard{
		EventCode:  pb.GetEventCode(),
		Summary:    pb.GetSummary(),
		GroupID:    gid,
		D20Roll:    roll,
		D20Outcome: pb.GetD20Outcome(),
	}, nil
}

func tabletopCardToProto(c *domain.TabletopEventCard) *chatv1.TabletopEventCard {
	if c == nil {
		return nil
	}
	out := &chatv1.TabletopEventCard{
		EventCode: c.EventCode,
		Summary:   c.Summary,
	}
	if c.GroupID != nil && !c.GroupID.IsNil() {
		out.GroupId = &commonv1.Uuid{Value: c.GroupID.String()}
	}
	if c.D20Roll != nil {
		r := *c.D20Roll
		out.D20Roll = &r
	}
	if c.D20Outcome != "" {
		o := c.D20Outcome
		out.D20Outcome = &o
	}
	return out
}

func worldServerToProto(s domain.WorldServer) *chatv1.WorldServer {
	pb := &chatv1.WorldServer{
		WorldServerId:   &commonv1.Uuid{Value: s.ID.String()},
		Slug:            s.Slug,
		DisplayName:     s.DisplayName,
		Region:          s.Region,
		Language:        s.Language,
		Category:        worldCategoryToProto(s.Category),
		Status:          worldStatusToProto(s.Status),
		MaxCapacity:     s.MaxCapacity,
		ActiveOccupancy: s.ActiveOccupancy,
		PopulationBand:  populationBandToProto(s.PopulationBand),
		CreatedAt:       timestamppb.New(s.CreatedAt.UTC()),
		UpdatedAt:       timestamppb.New(s.UpdatedAt.UTC()),
	}
	if s.GlobalChannelID != nil && !s.GlobalChannelID.IsNil() {
		pb.GlobalChannelId = &commonv1.Uuid{Value: s.GlobalChannelID.String()}
	}
	return pb
}

func worldCategoryToProto(c domain.WorldServerCategory) chatv1.WorldServerCategory {
	switch c {
	case domain.WorldServerCategoryGeneral:
		return chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_GENERAL
	case domain.WorldServerCategoryRoleplay:
		return chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_ROLEPLAY
	case domain.WorldServerCategoryScience:
		return chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_SCIENCE
	case domain.WorldServerCategoryNewcomer:
		return chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_NEWCOMER
	default:
		return chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_UNSPECIFIED
	}
}

func worldStatusToProto(s domain.WorldServerStatus) chatv1.WorldServerStatus {
	switch s {
	case domain.WorldServerStatusOnline:
		return chatv1.WorldServerStatus_WORLD_SERVER_STATUS_ONLINE
	case domain.WorldServerStatusHighLoad:
		return chatv1.WorldServerStatus_WORLD_SERVER_STATUS_HIGH_LOAD
	case domain.WorldServerStatusFull:
		return chatv1.WorldServerStatus_WORLD_SERVER_STATUS_FULL
	case domain.WorldServerStatusMaintenance:
		return chatv1.WorldServerStatus_WORLD_SERVER_STATUS_MAINTENANCE
	case domain.WorldServerStatusDraining:
		return chatv1.WorldServerStatus_WORLD_SERVER_STATUS_DRAINING
	default:
		return chatv1.WorldServerStatus_WORLD_SERVER_STATUS_UNSPECIFIED
	}
}

func populationBandToProto(b domain.PopulationBand) chatv1.PopulationBand {
	switch b {
	case domain.PopulationBandLow:
		return chatv1.PopulationBand_POPULATION_BAND_LOW
	case domain.PopulationBandMedium:
		return chatv1.PopulationBand_POPULATION_BAND_MEDIUM
	case domain.PopulationBandHigh:
		return chatv1.PopulationBand_POPULATION_BAND_HIGH
	case domain.PopulationBandFull:
		return chatv1.PopulationBand_POPULATION_BAND_FULL
	default:
		return chatv1.PopulationBand_POPULATION_BAND_UNSPECIFIED
	}
}

func channelToProto(ch domain.ChatChannel) *chatv1.ChatChannel {
	pb := &chatv1.ChatChannel{
		ChannelId:   &commonv1.Uuid{Value: ch.ID.String()},
		ChannelType: channelTypeToProto(ch.ChannelType),
		UnreadCount: ch.UnreadCount,
		CreatedAt:   timestamppb.New(ch.CreatedAt.UTC()),
	}
	if ch.WorldServerID != nil && !ch.WorldServerID.IsNil() {
		pb.WorldServerId = &commonv1.Uuid{Value: ch.WorldServerID.String()}
	}
	if ch.GroupID != nil && !ch.GroupID.IsNil() {
		pb.GroupId = &commonv1.Uuid{Value: ch.GroupID.String()}
	}
	if ch.DMUserLowID != nil && !ch.DMUserLowID.IsNil() {
		pb.DmUserLowId = &commonv1.Uuid{Value: ch.DMUserLowID.String()}
	}
	if ch.DMUserHighID != nil && !ch.DMUserHighID.IsNil() {
		pb.DmUserHighId = &commonv1.Uuid{Value: ch.DMUserHighID.String()}
	}
	if ch.CustomName != nil {
		n := *ch.CustomName
		pb.CustomName = &n
	}
	if ch.LastReadMessageID != nil && !ch.LastReadMessageID.IsNil() {
		pb.LastReadMessageId = &commonv1.Uuid{Value: ch.LastReadMessageID.String()}
	}
	return pb
}

func messageToProto(m domain.ChatMessage) *chatv1.ChatMessage {
	pb := &chatv1.ChatMessage{
		MessageId:    &commonv1.Uuid{Value: m.ID.String()},
		ChannelId:    &commonv1.Uuid{Value: m.ChannelID.String()},
		ChannelType:  channelTypeToProto(m.ChannelType),
		SenderUserId: &commonv1.Uuid{Value: m.SenderUserID.String()},
		MessageKind:  messageKindToProto(m.MessageKind),
		Body:         m.Body,
		TabletopCard: tabletopCardToProto(m.TabletopCard),
		BodyCharLen:  m.BodyCharLen,
		IsRedacted:   m.IsRedacted,
		SentAt:       timestamppb.New(m.SentAt.UTC()),
	}
	if m.WorldServerID != nil && !m.WorldServerID.IsNil() {
		pb.WorldServerId = &commonv1.Uuid{Value: m.WorldServerID.String()}
	}
	if m.GroupID != nil && !m.GroupID.IsNil() {
		pb.GroupId = &commonv1.Uuid{Value: m.GroupID.String()}
	}
	return pb
}

func userBlockToProto(b domain.UserBlockRecord) *chatv1.UserBlockRecord {
	return &chatv1.UserBlockRecord{
		BlockerUserId: &commonv1.Uuid{Value: b.BlockerUserID.String()},
		BlockedUserId: &commonv1.Uuid{Value: b.BlockedUserID.String()},
		Scope:         blockScopeToProto(b.Scope),
		CreatedAt:     timestamppb.New(b.CreatedAt.UTC()),
	}
}

func moderationLogToProto(l domain.ModerationLogRecord) *chatv1.ModerationLogRecord {
	pb := &chatv1.ModerationLogRecord{
		ModerationLogId: &commonv1.Uuid{Value: l.ID.String()},
		ChannelId:       &commonv1.Uuid{Value: l.ChannelID.String()},
		ActorUserId:     &commonv1.Uuid{Value: l.ActorUserID.String()},
		Action:          moderationActionToProto(l.Action),
		Reason:          l.Reason,
		ServiceVersion:  l.ServiceVersion,
		OccurredAt:      timestamppb.New(l.OccurredAt.UTC()),
	}
	if l.TargetMessageID != nil && !l.TargetMessageID.IsNil() {
		pb.MessageId = &commonv1.Uuid{Value: l.TargetMessageID.String()}
	}
	if l.TargetUserID != nil && !l.TargetUserID.IsNil() {
		pb.TargetUserId = &commonv1.Uuid{Value: l.TargetUserID.String()}
	}
	return pb
}
