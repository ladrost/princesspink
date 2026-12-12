// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"fmt"
	"strings"

	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

// AuthorizationUseCases defines the narrow consumer-side authorization service
// interface wired into the authorization gRPC handler.
type AuthorizationUseCases interface {
	AuthorizeAction(ctx context.Context, in service.AuthorizeActionInput) (service.AuthorizeActionOutput, error)
	AuthorizeSimulationStart(ctx context.Context, in service.AuthorizeSimulationStartInput) (service.AuthorizeSimulationStartOutput, error)
}

type authorizationHandler struct {
	useradminv1.UnimplementedAuthorizationServiceServer
	svc AuthorizationUseCases
}

// NewAuthorizationHandler validates svc and constructs a
// [useradminv1.AuthorizationServiceServer] for synchronous defense-in-depth
// RBAC, live account/session verification, MFA / fresh step-up checks, Group
// scope checks, and Concept §2.10 simulation-start authorization (ADR-0005,
// ADR-0010, ADR-0013, ADR-0015, ADR-0016, ADR-0025).
func NewAuthorizationHandler(svc AuthorizationUseCases) (useradminv1.AuthorizationServiceServer, error) {
	if svc == nil {
		return nil, fmt.Errorf("%w: authorization service must not be nil", domain.ErrInvalidArgument)
	}
	return &authorizationHandler{svc: svc}, nil
}

// AuthorizeAction translates and validates a [useradminv1.AuthorizeActionRequest]
// into [AuthorizationUseCases.AuthorizeAction].
func (h *authorizationHandler) AuthorizeAction(
	ctx context.Context,
	req *useradminv1.AuthorizeActionRequest,
) (*useradminv1.AuthorizeActionResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	action, err := authorizationActionFromProto(req.GetAction())
	if err != nil {
		return nil, ToGRPCError(err)
	}

	var groupID *uuid.GroupID
	if pbGroup := req.GetGroupId(); pbGroup != nil {
		parsedGroup, groupErr := uuid.ParseGroupID(strings.TrimSpace(pbGroup.GetValue()))
		if groupErr != nil {
			return nil, ToGRPCError(fmt.Errorf("%w: invalid group_id", domain.ErrInvalidArgument))
		}
		groupID = &parsedGroup
	}

	var targetID *uuid.UUID
	if pbTarget := req.GetTargetResourceId(); pbTarget != nil {
		parsedTarget, targetErr := uuid.ParseNonNil(strings.TrimSpace(pbTarget.GetValue()))
		if targetErr != nil {
			return nil, ToGRPCError(fmt.Errorf("%w: invalid target_resource_id", domain.ErrInvalidArgument))
		}
		targetID = &parsedTarget
	}

	if req.GetRequireFreshMfaStepUpSeconds() < 0 {
		return nil, ToGRPCError(fmt.Errorf("%w: require_fresh_mfa_step_up_seconds must be >= 0", domain.ErrInvalidArgument))
	}

	out, err := h.svc.AuthorizeAction(ctx, service.AuthorizeActionInput{
		Actor:                        actor,
		Action:                       action,
		GroupID:                      groupID,
		TargetResourceID:             targetID,
		RequireMFA:                   req.GetRequireMfa(),
		RequireFreshMFAStepUpSeconds: req.GetRequireFreshMfaStepUpSeconds(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.AuthorizeActionResponse{
		Allowed:             out.Allowed,
		DenialCode:          out.DenialCode,
		ResolvedRole:        RoleToProto(out.ResolvedRole),
		ResolvedGroupStatus: optionalGroupStatusToProto(out.ResolvedGroupStatus),
		ServiceVersion:      out.ServiceVersion,
	}, nil
}

// AuthorizeSimulationStart translates and validates a
// [useradminv1.AuthorizeSimulationStartRequest] into
// [AuthorizationUseCases.AuthorizeSimulationStart], rejecting nil or identical
// male/female character UUIDs structurally with InvalidArgument (Concept §2.10).
func (h *authorizationHandler) AuthorizeSimulationStart(
	ctx context.Context,
	req *useradminv1.AuthorizeSimulationStartRequest,
) (*useradminv1.AuthorizeSimulationStartResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	scope, err := simulationScopeFromProto(req.GetScope())
	if err != nil {
		return nil, ToGRPCError(err)
	}

	maleID, err := uuid.ParseCharacterID(strings.TrimSpace(req.GetMaleCharacterId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid male_character_id", domain.ErrInvalidArgument))
	}
	femaleID, err := uuid.ParseCharacterID(strings.TrimSpace(req.GetFemaleCharacterId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid female_character_id", domain.ErrInvalidArgument))
	}
	if maleID == femaleID {
		return nil, ToGRPCError(fmt.Errorf("%w: male_character_id and female_character_id must be distinct characters", domain.ErrInvalidArgument))
	}

	var groupID *uuid.GroupID
	if scope == domain.SimulationScopeGroup {
		pbGroup := req.GetGroupId()
		if pbGroup == nil {
			return nil, ToGRPCError(fmt.Errorf("%w: group_id is mandatory for SIMULATION_SCOPE_GROUP", domain.ErrInvalidArgument))
		}
		parsedGroup, groupErr := uuid.ParseGroupID(strings.TrimSpace(pbGroup.GetValue()))
		if groupErr != nil {
			return nil, ToGRPCError(fmt.Errorf("%w: invalid group_id", domain.ErrInvalidArgument))
		}
		groupID = &parsedGroup
	} else if req.GetGroupId() != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: group_id must be omitted for SIMULATION_SCOPE_PLAYER_STANDALONE", domain.ErrInvalidArgument))
	}

	out, err := h.svc.AuthorizeSimulationStart(ctx, service.AuthorizeSimulationStartInput{
		Actor:             actor,
		Scope:             scope,
		GroupID:           groupID,
		MaleCharacterID:   maleID,
		FemaleCharacterID: femaleID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.AuthorizeSimulationStartResponse{
		Allowed:        out.Allowed,
		DenialCode:     out.DenialCode,
		ServiceVersion: out.ServiceVersion,
	}, nil
}
