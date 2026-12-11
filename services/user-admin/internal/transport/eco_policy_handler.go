// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"fmt"

	"google.golang.org/protobuf/types/known/timestamppb"

	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

// ecoPolicyHandler adapts [*service.EcoPolicyService] to the generated
// [useradminv1.EcoPolicyServiceServer] gRPC interface (ADR-0005, ADR-0018).
type ecoPolicyHandler struct {
	useradminv1.UnimplementedEcoPolicyServiceServer
	svc *service.EcoPolicyService
}

var _ useradminv1.EcoPolicyServiceServer = (*ecoPolicyHandler)(nil)

// NewEcoPolicyHandler constructs a [useradminv1.EcoPolicyServiceServer] delegating to svc.
func NewEcoPolicyHandler(svc *service.EcoPolicyService) (useradminv1.EcoPolicyServiceServer, error) {
	if svc == nil {
		return nil, fmt.Errorf("%w: EcoPolicyService must not be nil", domain.ErrInvalidArgument)
	}
	return &ecoPolicyHandler{svc: svc}, nil
}

// GetEcoModePolicy implements [useradminv1.EcoPolicyServiceServer].
func (h *ecoPolicyHandler) GetEcoModePolicy(ctx context.Context, req *useradminv1.GetEcoModePolicyRequest) (*useradminv1.GetEcoModePolicyResponse, error) {
	if req == nil {
		return nil, ToGRPCError(fmt.Errorf("%w: request must not be nil", domain.ErrInvalidArgument))
	}

	var actorPtr *service.Actor
	if pbActor := req.GetActor(); pbActor != nil {
		parsed, err := actorFromProto(ctx, pbActor)
		if err != nil {
			return nil, ToGRPCError(err)
		}
		actorPtr = &parsed
	}
	corrID, err := optionalCorrelationIDFromProto(ctx, nil)
	if err != nil {
		return nil, ToGRPCError(err)
	}

	out, err := h.svc.GetEcoModePolicy(ctx, service.GetEcoModePolicyInput{
		Actor:         actorPtr,
		CorrelationID: corrID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.GetEcoModePolicyResponse{
		Policy:         ecoModePolicyToProto(out.Policy),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// UpdateEcoModePolicy implements [useradminv1.EcoPolicyServiceServer].
func (h *ecoPolicyHandler) UpdateEcoModePolicy(ctx context.Context, req *useradminv1.UpdateEcoModePolicyRequest) (*useradminv1.UpdateEcoModePolicyResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	profile, err := ecoModeProfileFromProto(req.GetProfile())
	if err != nil {
		return nil, ToGRPCError(err)
	}

	rawOverrides := req.GetTierOverrides()
	overrides := make([]domain.EcoTierOverride, 0, len(rawOverrides))
	for _, pbOv := range rawOverrides {
		ov, convErr := ecoTierOverrideFromProto(pbOv)
		if convErr != nil {
			return nil, ToGRPCError(convErr)
		}
		overrides = append(overrides, ov)
	}

	out, err := h.svc.UpdateEcoModePolicy(ctx, service.UpdateEcoModePolicyInput{
		Actor:         actor,
		Profile:       profile,
		TierOverrides: overrides,
		Rationale:     req.GetRationale(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.UpdateEcoModePolicyResponse{
		Policy:         ecoModePolicyToProto(out.Policy),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// PinTierAwake implements [useradminv1.EcoPolicyServiceServer].
func (h *ecoPolicyHandler) PinTierAwake(ctx context.Context, req *useradminv1.PinTierAwakeRequest) (*useradminv1.PinTierAwakeResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	tier, err := ecoTierFromProto(req.GetTier())
	if err != nil {
		return nil, ToGRPCError(err)
	}
	ts := req.GetPinAwakeUntil()
	if ts == nil {
		return nil, ToGRPCError(fmt.Errorf("%w: pin_awake_until is required", domain.ErrInvalidArgument))
	}
	if validErr := ts.CheckValid(); validErr != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid pin_awake_until", domain.ErrInvalidArgument))
	}

	out, err := h.svc.PinTierAwake(ctx, service.PinTierAwakeInput{
		Actor:         actor,
		Tier:          tier,
		PinAwakeUntil: ts.AsTime().UTC(),
		Reason:        req.GetReason(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.PinTierAwakeResponse{
		Policy:         ecoModePolicyToProto(out.Policy),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// UnpinTier implements [useradminv1.EcoPolicyServiceServer].
func (h *ecoPolicyHandler) UnpinTier(ctx context.Context, req *useradminv1.UnpinTierRequest) (*useradminv1.UnpinTierResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	tier, err := ecoTierFromProto(req.GetTier())
	if err != nil {
		return nil, ToGRPCError(err)
	}

	out, err := h.svc.UnpinTier(ctx, service.UnpinTierInput{
		Actor:  actor,
		Tier:   tier,
		Reason: req.GetReason(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.UnpinTierResponse{
		Policy:         ecoModePolicyToProto(out.Policy),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// GetActiveRolePresence implements [useradminv1.EcoPolicyServiceServer].
func (h *ecoPolicyHandler) GetActiveRolePresence(ctx context.Context, req *useradminv1.GetActiveRolePresenceRequest) (*useradminv1.GetActiveRolePresenceResponse, error) {
	corrID, err := requireCorrelationFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.GetActiveRolePresence(ctx, service.GetActiveRolePresenceInput{
		CorrelationID: corrID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	pbCounts := make([]*useradminv1.RolePresenceCount, 0, len(out.RoleCounts))
	for _, rc := range out.RoleCounts {
		pbCounts = append(pbCounts, rolePresenceCountToProto(rc))
	}
	return &useradminv1.GetActiveRolePresenceResponse{
		RoleCounts:       pbCounts,
		ActiveGroupCount: out.ActiveGroupCount,
		EvaluatedAt:      timestamppb.New(out.EvaluatedAt.UTC()),
		ServiceVersion:   out.ServiceVersion,
	}, nil
}
