// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
)

func actorFromProto(ctxActor *commonv1.ActorContext) (domain.Actor, error) {
	uid, err := parseActorUserID(ctxActor)
	if err != nil {
		return domain.Actor{}, err
	}
	sessID, err := parseActorSessionID(ctxActor.GetSessionId())
	if err != nil {
		return domain.Actor{}, err
	}
	role, err := parseActorRole(ctxActor.GetRole())
	if err != nil {
		return domain.Actor{}, err
	}
	corrID, err := optionalCorrelationIDFromProto(ctxActor.GetCorrelationId())
	if err != nil {
		return domain.Actor{}, err
	}

	return domain.Actor{
		BootstrapOnboardingOnly: ctxActor.GetBootstrapOnboardingOnly(),
		CorrelationID:           corrID,
		MFAVerified:             ctxActor.GetMfaVerified(),
		MFAVerifiedAt:           optionalTimestampUTC(ctxActor.GetMfaVerifiedAt()),
		Role:                    role,
		SessionID:               sessID,
		UserID:                  uid,
	}, nil
}

func parseActorUserID(ctxActor *commonv1.ActorContext) (uuid.UserID, error) {
	if ctxActor == nil || ctxActor.GetUserId() == nil {
		return uuid.UserID{}, fmt.Errorf("%w: actor context with user_id is required", domain.ErrUnauthenticated)
	}
	uid, err := uuid.ParseUserID(ctxActor.GetUserId().GetValue())
	if err != nil {
		return uuid.UserID{}, fmt.Errorf("%w: invalid actor.user_id: %w", domain.ErrUnauthenticated, err)
	}
	return uid, nil
}

func parseActorSessionID(pb *commonv1.Uuid) (uuid.UUID, error) {
	if pb == nil || pb.GetValue() == "" {
		return uuid.Nil, nil
	}
	sessID, err := uuid.ParseNonNil(pb.GetValue())
	if err != nil {
		return uuid.Nil, fmt.Errorf("%w: invalid actor.session_id: %w", domain.ErrUnauthenticated, err)
	}
	return sessID, nil
}

func parseActorRole(r commonv1.Role) (domain.Role, error) {
	if r == commonv1.Role_ROLE_UNSPECIFIED {
		return "", nil
	}
	return roleFromProto(r)
}

func optionalTimestampUTC(ts *timestamppb.Timestamp) *time.Time {
	if ts == nil {
		return nil
	}
	t := ts.AsTime().UTC()
	return &t
}

func roleFromProto(r commonv1.Role) (domain.Role, error) {
	switch r {
	case commonv1.Role_ROLE_PLAYER:
		return domain.RolePlayer, nil
	case commonv1.Role_ROLE_GAME_MASTER:
		return domain.RoleGameMaster, nil
	case commonv1.Role_ROLE_SYSTEM_ADMIN:
		return domain.RoleSystemAdmin, nil
	case commonv1.Role_ROLE_SCIENTIST:
		return domain.RoleScientist, nil
	default:
		return "", fmt.Errorf("%w: invalid role %s", domain.ErrInvalidArgument, r.String())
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

func categoryFilterFromProto(c chatv1.WorldServerCategory) (*domain.WorldServerCategory, error) {
	if c == chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_UNSPECIFIED {
		return nil, nil
	}
	var out domain.WorldServerCategory
	switch c {
	case chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_GENERAL:
		out = domain.WorldServerCategoryGeneral
	case chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_ROLEPLAY:
		out = domain.WorldServerCategoryRoleplay
	case chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_SCIENCE:
		out = domain.WorldServerCategoryScience
	case chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_NEWCOMER:
		out = domain.WorldServerCategoryNewcomer
	default:
		return nil, fmt.Errorf("%w: unsupported world_server_category %s", domain.ErrInvalidArgument, c.String())
	}
	return &out, nil
}

func categoryToProto(c domain.WorldServerCategory) chatv1.WorldServerCategory {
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

func worldServerStatusFromProto(s chatv1.WorldServerStatus) (domain.WorldServerStatus, error) {
	switch s {
	case chatv1.WorldServerStatus_WORLD_SERVER_STATUS_ONLINE:
		return domain.WorldServerStatusOnline, nil
	case chatv1.WorldServerStatus_WORLD_SERVER_STATUS_HIGH_LOAD:
		return domain.WorldServerStatusHighLoad, nil
	case chatv1.WorldServerStatus_WORLD_SERVER_STATUS_FULL:
		return domain.WorldServerStatusFull, nil
	case chatv1.WorldServerStatus_WORLD_SERVER_STATUS_MAINTENANCE:
		return domain.WorldServerStatusMaintenance, nil
	case chatv1.WorldServerStatus_WORLD_SERVER_STATUS_DRAINING:
		return domain.WorldServerStatusDraining, nil
	default:
		return "", fmt.Errorf("%w: unsupported world_server_status %s", domain.ErrInvalidArgument, s.String())
	}
}

func worldServerStatusToProto(s domain.WorldServerStatus) chatv1.WorldServerStatus {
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

func worldServerToProto(s domain.WorldServer) *chatv1.WorldServer {
	pb := &chatv1.WorldServer{
		WorldServerId:   &commonv1.Uuid{Value: s.ID.String()},
		Slug:            s.Slug,
		DisplayName:     s.DisplayName,
		Region:          s.Region,
		Language:        s.Language,
		Category:        categoryToProto(s.Category),
		Status:          worldServerStatusToProto(s.Status),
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

func occupancyToProto(o domain.WorldServerOccupancy) *chatv1.WorldServerOccupancy {
	return &chatv1.WorldServerOccupancy{
		WorldServerId:   &commonv1.Uuid{Value: o.WorldServerID.String()},
		Slug:            o.Slug,
		Status:          worldServerStatusToProto(o.Status),
		ActiveOccupancy: o.ActiveOccupancy,
		MaxCapacity:     o.MaxCapacity,
		PopulationBand:  populationBandToProto(o.PopulationBand),
		UpdatedAt:       timestamppb.New(o.UpdatedAt.UTC()),
	}
}
