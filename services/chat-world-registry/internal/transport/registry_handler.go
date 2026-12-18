// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/service"
)

// RegistryHandler adapts [service.RegistryService] to the
// princesspink.chat.v1.ChatWorldRegistryService gRPC contract.
type RegistryHandler struct {
	chatv1.UnimplementedChatWorldRegistryServiceServer
	svc *service.RegistryService
}

// NewRegistryHandler constructs a [RegistryHandler].
func NewRegistryHandler(svc *service.RegistryService) (*RegistryHandler, error) {
	if svc == nil {
		return nil, fmt.Errorf("%w: RegistryService is nil", domain.ErrInvalidArgument)
	}
	return &RegistryHandler{svc: svc}, nil
}

// ListWorldServers returns paginated, filtered World Chat Servers and their
// current occupancy bands.
func (h *RegistryHandler) ListWorldServers(
	ctx context.Context,
	req *chatv1.ListWorldServersRequest,
) (*chatv1.ListWorldServersResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}

	var actor *domain.Actor
	if req.GetActor() != nil {
		parsedActor, err := actorFromProto(req.GetActor())
		if err != nil {
			return nil, toGRPCError(err)
		}
		actor = &parsedActor
	}

	catFilter, err := categoryFilterFromProto(req.GetCategoryFilter())
	if err != nil {
		return nil, toGRPCError(err)
	}

	pageReq := req.GetPage()
	res, err := h.svc.ListWorldServers(ctx, service.ListWorldServersInput{
		Actor:              actor,
		LanguageFilter:     req.GetLanguageFilter(),
		RegionFilter:       req.GetRegionFilter(),
		CategoryFilter:     catFilter,
		ExcludeUnavailable: req.GetExcludeUnavailable(),
		PageSize:           pageReq.GetPageSize(),
		Cursor:             pageReq.GetCursor(),
	})
	if err != nil {
		return nil, toGRPCError(err)
	}

	pbServers := make([]*chatv1.WorldServer, 0, len(res.Servers))
	for _, srv := range res.Servers {
		pbServers = append(pbServers, worldServerToProto(srv))
	}
	return &chatv1.ListWorldServersResponse{
		Servers: pbServers,
		PageInfo: &commonv1.PageInfo{
			NextCursor: res.NextCursor,
			HasMore:    res.HasMore,
		},
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// GetWorldServer looks up a single World Chat Server by UUIDv7 or machine slug.
func (h *RegistryHandler) GetWorldServer(
	ctx context.Context,
	req *chatv1.GetWorldServerRequest,
) (*chatv1.GetWorldServerResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	if _, err := optionalCorrelationIDFromProto(req.GetCorrelationId()); err != nil {
		return nil, toGRPCError(err)
	}

	var worldID *uuid.UUID
	if req.GetWorldServerId() != nil {
		parsed, err := parseRequiredUUID(req.GetWorldServerId(), "world_server_id")
		if err != nil {
			return nil, toGRPCError(err)
		}
		worldID = &parsed
	}

	srv, err := h.svc.GetWorldServer(ctx, service.GetWorldServerInput{
		WorldServerID: worldID,
		Slug:          req.GetSlug(),
	})
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &chatv1.GetWorldServerResponse{
		Server:         worldServerToProto(srv),
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// RecommendWorldServer selects an eligible open World Chat Server while
// excluding MAINTENANCE, DRAINING, and FULL realms.
func (h *RegistryHandler) RecommendWorldServer(
	ctx context.Context,
	req *chatv1.RecommendWorldServerRequest,
) (*chatv1.RecommendWorldServerResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	if _, err := optionalCorrelationIDFromProto(req.GetCorrelationId()); err != nil {
		return nil, toGRPCError(err)
	}
	rawUID, err := parseRequiredUUID(req.GetUserId(), "user_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	uid, err := uuid.ParseUserID(rawUID.String())
	if err != nil {
		return nil, toGRPCError(fmt.Errorf("%w: invalid user_id: %w", domain.ErrInvalidArgument, err))
	}

	catPref, err := categoryFilterFromProto(req.GetPreferredCategory())
	if err != nil {
		return nil, toGRPCError(err)
	}

	out, err := h.svc.RecommendWorldServer(ctx, service.RecommendWorldServerInput{
		UserID:            uid,
		PreferredLanguage: req.GetPreferredLanguage(),
		PreferredRegion:   req.GetPreferredRegion(),
		PreferredCategory: catPref,
	})
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &chatv1.RecommendWorldServerResponse{
		Server:          worldServerToProto(out.Server),
		SelectionReason: out.SelectionReason,
		ServiceVersion:  h.svc.ServiceVersion(),
	}, nil
}

// GetWorldServerOccupancy returns real-time occupancy and population band for
// one World Chat Server.
func (h *RegistryHandler) GetWorldServerOccupancy(
	ctx context.Context,
	req *chatv1.GetWorldServerOccupancyRequest,
) (*chatv1.GetWorldServerOccupancyResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	if _, err := optionalCorrelationIDFromProto(req.GetCorrelationId()); err != nil {
		return nil, toGRPCError(err)
	}
	worldID, err := parseRequiredUUID(req.GetWorldServerId(), "world_server_id")
	if err != nil {
		return nil, toGRPCError(err)
	}

	occ, err := h.svc.GetWorldServerOccupancy(ctx, worldID)
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &chatv1.GetWorldServerOccupancyResponse{
		Occupancy:      occupancyToProto(occ),
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// UpdateWorldServerOccupancy applies an absolute occupancy override or signed
// delta and emits chat.world_server.status_changed when band or status shifts.
func (h *RegistryHandler) UpdateWorldServerOccupancy(
	ctx context.Context,
	req *chatv1.UpdateWorldServerOccupancyRequest,
) (*chatv1.UpdateWorldServerOccupancyResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	worldID, err := parseRequiredUUID(req.GetWorldServerId(), "world_server_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	corrID, err := optionalCorrelationIDFromProto(req.GetCorrelationId())
	if err != nil {
		return nil, toGRPCError(err)
	}

	var absOcc *int32
	if req.AbsoluteOccupancy != nil {
		val := req.GetAbsoluteOccupancy()
		absOcc = &val
	}

	res, err := h.svc.UpdateWorldServerOccupancy(ctx, service.UpdateOccupancyInput{
		WorldServerID:     worldID,
		AbsoluteOccupancy: absOcc,
		OccupancyDelta:    req.GetOccupancyDelta(),
		CorrelationID:     corrID,
	})
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &chatv1.UpdateWorldServerOccupancyResponse{
		Occupancy:      occupancyToProto(res.Server.Occupancy()),
		StatusChanged:  res.StatusChanged,
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// SetWorldServerStatus enforces MFA-verified SYSTEM_ADMIN authorization and
// transitions a World Chat Server between ONLINE, DRAINING, and MAINTENANCE.
func (h *RegistryHandler) SetWorldServerStatus(
	ctx context.Context,
	req *chatv1.SetWorldServerStatusRequest,
) (*chatv1.SetWorldServerStatusResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, err := actorFromProto(req.GetActor())
	if err != nil {
		return nil, toGRPCError(err)
	}
	worldID, err := parseRequiredUUID(req.GetWorldServerId(), "world_server_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	targetStatus, err := worldServerStatusFromProto(req.GetTargetStatus())
	if err != nil {
		return nil, toGRPCError(err)
	}

	updated, err := h.svc.SetWorldServerStatus(ctx, service.SetWorldServerStatusInput{
		Actor:         actor,
		WorldServerID: worldID,
		TargetStatus:  targetStatus,
		Rationale:     req.GetRationale(),
	})
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &chatv1.SetWorldServerStatusResponse{
		Server:         worldServerToProto(updated),
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}
