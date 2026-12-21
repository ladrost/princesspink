// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"fmt"

	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/service"
)

// registryHandler implements [characterv1.CharacterRegistryServiceServer].
type registryHandler struct {
	characterv1.UnimplementedCharacterRegistryServiceServer
	svc *service.RegistryService
}

func newRegistryHandler(svc *service.RegistryService) (*registryHandler, error) {
	if svc == nil {
		return nil, fmt.Errorf("%w: registry service is nil", domain.ErrInvalidArgument)
	}
	return &registryHandler{svc: svc}, nil
}

// GetCharacterStateAtSimTick validates incoming UUIDv7 and timestamp fields and
// delegates canonical point-in-time reconstruction to [service.RegistryService].
func (h *registryHandler) GetCharacterStateAtSimTick(
	ctx context.Context,
	req *characterv1.GetCharacterStateAtSimTickRequest,
) (*characterv1.GetCharacterStateAtSimTickResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	actor, err := parseActor(req.GetActor())
	if err != nil {
		return nil, mapDomainError(err)
	}
	charID, err := parseRequiredUUID("character_id", req.GetCharacterId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	if req.GetAtSim() == nil || !req.GetAtSim().IsValid() {
		return nil, mapDomainError(fmt.Errorf("%w: at_sim timestamp is required", domain.ErrInvalidArgument))
	}
	groupID, err := parseOptionalUUID("group_id", req.GetGroupId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	corrUUID, err := parseOptionalUUID("correlation_id", req.GetCorrelationId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	var corrID uuid.CorrelationID
	if corrUUID != nil {
		parsedCID, cidErr := uuid.CorrelationIDFromUUID(*corrUUID)
		if cidErr != nil {
			return nil, mapDomainError(fmt.Errorf("%w: invalid correlation_id: %w", domain.ErrInvalidArgument, cidErr))
		}
		corrID = parsedCID
	}

	snap, err := h.svc.GetCharacterStateAtSimTick(ctx, service.GetCharacterStateParams{
		Actor:               actor,
		CharacterID:         charID,
		AtSim:               req.GetAtSim().AsTime(),
		GroupID:             groupID,
		DiscoveryMode:       fromProtoDiscoveryMode(req.GetDiscoveryMode()),
		IncludeGenomeDigest: req.GetIncludeGenomeDigest(),
		CorrelationID:       corrID,
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	return &characterv1.GetCharacterStateAtSimTickResponse{
		Snapshot:                      toProtoSnapshot(snap),
		ActiveReappearancePregnancyId: toProtoUUIDPtr(snap.ActiveReappearancePregnancyID),
		SimulationMode:                toProtoSimulationMode(snap.SimulationMode),
		IsImmutableReplay:             snap.IsImmutableReplay,
		ServiceVersion:                h.svc.ServiceVersion(),
	}, nil
}
