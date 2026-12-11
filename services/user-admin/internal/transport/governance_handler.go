// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/protobuf/types/known/timestamppb"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

// governanceHandler adapts [*service.RoleGovernanceService] to the generated
// [useradminv1.RoleGovernanceServiceServer] gRPC interface (ADR-0005, ADR-0010,
// ADR-0017).
type governanceHandler struct {
	useradminv1.UnimplementedRoleGovernanceServiceServer
	svc *service.RoleGovernanceService
}

var _ useradminv1.RoleGovernanceServiceServer = (*governanceHandler)(nil)

// NewGovernanceHandler constructs a [useradminv1.RoleGovernanceServiceServer] delegating to svc.
func NewGovernanceHandler(svc *service.RoleGovernanceService) (useradminv1.RoleGovernanceServiceServer, error) {
	if svc == nil {
		return nil, fmt.Errorf("%w: RoleGovernanceService must not be nil", domain.ErrInvalidArgument)
	}
	return &governanceHandler{svc: svc}, nil
}

// BootstrapSystemAdmin implements [useradminv1.RoleGovernanceServiceServer].
// Direct gRPC replays after sealing always return codes.FailedPrecondition and
// append a BOOTSTRAP_REPLAY_REJECTED audit log (ADR-0017).
func (h *governanceHandler) BootstrapSystemAdmin(ctx context.Context, req *useradminv1.BootstrapSystemAdminRequest) (*useradminv1.BootstrapSystemAdminResponse, error) {
	corrID, err := requireCorrelationFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.BootstrapSystemAdmin(ctx, service.BootstrapSystemAdminInput{
		Email:                 req.GetEmail(),
		Password:              req.GetPassword(),
		DisplayName:           req.GetDisplayName(),
		ForcePasswordRotation: req.GetForcePasswordRotation(),
		Environment:           req.GetEnvironment(),
		CorrelationID:         corrID,
		IdempotentCLI:         false,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	return &useradminv1.BootstrapSystemAdminResponse{
		AdminUserId:          &commonv1.Uuid{Value: out.AdminUserID.String()},
		BootstrapCompletedAt: timestamppb.New(out.BootstrapCompletedAt.UTC()),
		ServiceVersion:       out.ServiceVersion,
	}, nil
}

// RequestGmPromotion implements [useradminv1.RoleGovernanceServiceServer].
func (h *governanceHandler) RequestGmPromotion(ctx context.Context, req *useradminv1.RequestGmPromotionRequest) (*useradminv1.RequestGmPromotionResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	targetGMID, err := uuid.ParseUserID(strings.TrimSpace(req.GetTargetGmUserId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid target_gm_user_id", domain.ErrInvalidArgument))
	}

	out, err := h.svc.RequestGmPromotion(ctx, service.RequestGmPromotionInput{
		Actor:          actor,
		TargetGMUserID: targetGMID,
		RequestNote:    req.GetRequestNote(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.RequestGmPromotionResponse{
		Request:        gmPromotionRequestToProto(out.Request),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// CancelGmPromotionRequest implements [useradminv1.RoleGovernanceServiceServer].
func (h *governanceHandler) CancelGmPromotionRequest(ctx context.Context, req *useradminv1.CancelGmPromotionRequestRequest) (*useradminv1.CancelGmPromotionRequestResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	reqID, err := uuid.ParseNonNil(strings.TrimSpace(req.GetRequestId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid request_id", domain.ErrInvalidArgument))
	}

	out, err := h.svc.CancelGmPromotionRequest(ctx, service.CancelGmPromotionRequestInput{
		Actor:     actor,
		RequestID: reqID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.CancelGmPromotionRequestResponse{
		Request:        gmPromotionRequestToProto(out.Request),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// ListGmPromotionRequests implements [useradminv1.RoleGovernanceServiceServer].
func (h *governanceHandler) ListGmPromotionRequests(ctx context.Context, req *useradminv1.ListGmPromotionRequestsRequest) (*useradminv1.ListGmPromotionRequestsResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	statusFilter, err := parseOptionalGmPromotionStatus(req.GetStatusFilter())
	if err != nil {
		return nil, ToGRPCError(err)
	}
	pageSize, cursor := parsePageRequest(req.GetPage())

	out, err := h.svc.ListGmPromotionRequests(ctx, service.ListGmPromotionRequestsInput{
		Actor:        actor,
		StatusFilter: statusFilter,
		PageSize:     pageSize,
		Cursor:       cursor,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	pbItems := make([]*useradminv1.GmPromotionRequestRecord, 0, len(out.Requests))
	for _, r := range out.Requests {
		pbItems = append(pbItems, gmPromotionRequestToProto(r))
	}
	return &useradminv1.ListGmPromotionRequestsResponse{
		Requests: pbItems,
		PageInfo: &commonv1.PageInfo{
			NextCursor: out.NextCursor,
			HasMore:    out.HasMore,
		},
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// ApproveGmPromotionRequest implements [useradminv1.RoleGovernanceServiceServer].
func (h *governanceHandler) ApproveGmPromotionRequest(ctx context.Context, req *useradminv1.ApproveGmPromotionRequestRequest) (*useradminv1.ApproveGmPromotionRequestResponse, error) {
	in, err := parseDecideGmPromotionInput(ctx, req)
	if err != nil {
		return nil, err
	}
	out, err := h.svc.ApproveGmPromotionRequest(ctx, in)
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.ApproveGmPromotionRequestResponse{
		Request:        gmPromotionRequestToProto(out.Request),
		PromotedUser:   userProfileToProto(out.PromotedUser),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// RejectGmPromotionRequest implements [useradminv1.RoleGovernanceServiceServer].
func (h *governanceHandler) RejectGmPromotionRequest(ctx context.Context, req *useradminv1.RejectGmPromotionRequestRequest) (*useradminv1.RejectGmPromotionRequestResponse, error) {
	in, err := parseDecideGmPromotionInput(ctx, req)
	if err != nil {
		return nil, err
	}
	out, err := h.svc.RejectGmPromotionRequest(ctx, in)
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.RejectGmPromotionRequestResponse{
		Request:        gmPromotionRequestToProto(out.Request),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// NominateInitialGameMaster implements [useradminv1.RoleGovernanceServiceServer].
func (h *governanceHandler) NominateInitialGameMaster(ctx context.Context, req *useradminv1.NominateInitialGameMasterRequest) (*useradminv1.NominateInitialGameMasterResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	targetID, err := parseRequiredUserID(req.GetTargetPlayerUserId(), "target_player_user_id")
	if err != nil {
		return nil, err
	}

	out, err := h.svc.NominateInitialGameMaster(ctx, service.NominateInitialGameMasterInput{
		Actor:              actor,
		TargetPlayerUserID: targetID,
		Rationale:          req.GetRationale(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.NominateInitialGameMasterResponse{
		NominatedUser:  userProfileToProto(out.PromotedUser),
		NominatedAt:    timestamppb.New(out.NominatedAt.UTC()),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// RevokeGameMasterRole implements [useradminv1.RoleGovernanceServiceServer].
func (h *governanceHandler) RevokeGameMasterRole(ctx context.Context, req *useradminv1.RevokeGameMasterRoleRequest) (*useradminv1.RevokeGameMasterRoleResponse, error) {
	return runTargetUserGovernanceRPC(
		ctx,
		req,
		func(callCtx context.Context, actor service.Actor, targetID uuid.UserID) (service.RevokeGameMasterRoleOutput, error) {
			return h.svc.RevokeGameMasterRole(callCtx, service.RevokeGameMasterRoleInput{
				Actor:        actor,
				TargetUserID: targetID,
				Rationale:    req.GetRationale(),
			})
		},
		func(out service.RevokeGameMasterRoleOutput) *useradminv1.RevokeGameMasterRoleResponse {
			return &useradminv1.RevokeGameMasterRoleResponse{
				User:                           userProfileToProto(out.User),
				PausedGroupIds:                 groupIDsToProto(out.PausedGroupIDs),
				CancelledPromotionRequestCount: out.CanceledPromotionRequestCount,
				ServiceVersion:                 out.ServiceVersion,
			}
		},
	)
}

// BanUser implements [useradminv1.RoleGovernanceServiceServer].
func (h *governanceHandler) BanUser(ctx context.Context, req *useradminv1.BanUserRequest) (*useradminv1.BanUserResponse, error) {
	return runTargetUserGovernanceRPC(
		ctx,
		req,
		func(callCtx context.Context, actor service.Actor, targetID uuid.UserID) (service.BanUserOutput, error) {
			return h.svc.BanUser(callCtx, service.BanUserInput{
				Actor:        actor,
				TargetUserID: targetID,
				Reason:       req.GetReason(),
			})
		},
		func(out service.BanUserOutput) *useradminv1.BanUserResponse {
			return &useradminv1.BanUserResponse{
				Ban:                 userBanToProto(out.Ban),
				PausedGroupIds:      groupIDsToProto(out.PausedGroupIDs),
				RevokedSessionCount: out.RevokedSessionCount,
				ServiceVersion:      out.ServiceVersion,
			}
		},
	)
}

// UnbanUser implements [useradminv1.RoleGovernanceServiceServer].
func (h *governanceHandler) UnbanUser(ctx context.Context, req *useradminv1.UnbanUserRequest) (*useradminv1.UnbanUserResponse, error) {
	return runTargetUserGovernanceRPC(
		ctx,
		req,
		func(callCtx context.Context, actor service.Actor, targetID uuid.UserID) (service.UnbanUserOutput, error) {
			return h.svc.UnbanUser(callCtx, service.UnbanUserInput{
				Actor:        actor,
				TargetUserID: targetID,
				LiftReason:   req.GetLiftReason(),
			})
		},
		func(out service.UnbanUserOutput) *useradminv1.UnbanUserResponse {
			return &useradminv1.UnbanUserResponse{
				Ban:            userBanToProto(out.Ban),
				User:           userProfileToProto(out.User),
				ServiceVersion: out.ServiceVersion,
			}
		},
	)
}

// ReassignPausedGroupGm implements [useradminv1.RoleGovernanceServiceServer].
func (h *governanceHandler) ReassignPausedGroupGm(ctx context.Context, req *useradminv1.ReassignPausedGroupGmRequest) (*useradminv1.ReassignPausedGroupGmResponse, error) {
	actor, groupID, err := requireActorAndGroupID(ctx, req)
	if err != nil {
		return nil, err
	}
	newGMID, err := parseRequiredUserID(req.GetNewGameMasterUserId(), "new_game_master_user_id")
	if err != nil {
		return nil, err
	}

	out, err := h.svc.ReassignPausedGroupGM(ctx, service.ReassignPausedGroupGMInput{
		Actor:               actor,
		GroupID:             groupID,
		NewGameMasterUserID: newGMID,
		Rationale:           req.GetRationale(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.ReassignPausedGroupGmResponse{
		GroupId:             &commonv1.Uuid{Value: out.Group.ID.String()},
		NewGameMasterUserId: &commonv1.Uuid{Value: out.Group.GameMasterID.String()},
		ServiceVersion:      out.ServiceVersion,
	}, nil
}

// ArchivePausedGroup implements [useradminv1.RoleGovernanceServiceServer].
func (h *governanceHandler) ArchivePausedGroup(ctx context.Context, req *useradminv1.ArchivePausedGroupRequest) (*useradminv1.ArchivePausedGroupResponse, error) {
	actor, groupID, err := requireActorAndGroupID(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.ArchivePausedGroup(ctx, service.ArchivePausedGroupInput{
		Actor:     actor,
		GroupID:   groupID,
		Rationale: req.GetRationale(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.ArchivePausedGroupResponse{
		GroupId:        &commonv1.Uuid{Value: out.Group.ID.String()},
		ArchivedAt:     timestamppb.New(out.Group.UpdatedAt.UTC()),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

type decideGmPromotionRequest interface {
	comparable
	actorRequest
	GetRequestId() *commonv1.Uuid
	GetDecisionReason() string
}

type targetUserBearingRequest interface {
	comparable
	actorRequest
	GetTargetUserId() *commonv1.Uuid
}

func parseDecideGmPromotionInput[T decideGmPromotionRequest](ctx context.Context, req T) (service.DecideGmPromotionRequestInput, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return service.DecideGmPromotionRequestInput{}, err
	}
	reqID, err := uuid.ParseNonNil(strings.TrimSpace(req.GetRequestId().GetValue()))
	if err != nil {
		return service.DecideGmPromotionRequestInput{}, ToGRPCError(fmt.Errorf("%w: invalid request_id", domain.ErrInvalidArgument))
	}
	return service.DecideGmPromotionRequestInput{
		Actor:          actor,
		RequestID:      reqID,
		DecisionReason: req.GetDecisionReason(),
	}, nil
}

func runTargetUserGovernanceRPC[Req targetUserBearingRequest, Out any, Resp any](
	ctx context.Context,
	req Req,
	invoke func(context.Context, service.Actor, uuid.UserID) (Out, error),
	encode func(Out) Resp,
) (Resp, error) {
	var zero Resp
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return zero, err
	}
	targetID, err := parseRequiredUserID(req.GetTargetUserId(), "target_user_id")
	if err != nil {
		return zero, err
	}
	out, err := invoke(ctx, actor, targetID)
	if err != nil {
		return zero, ToGRPCError(err)
	}
	return encode(out), nil
}

func parseRequiredUserID(pb *commonv1.Uuid, field string) (uuid.UserID, error) {
	id, err := uuid.ParseUserID(strings.TrimSpace(pb.GetValue()))
	if err != nil {
		return uuid.UserID{}, ToGRPCError(fmt.Errorf("%w: invalid %s", domain.ErrInvalidArgument, field))
	}
	return id, nil
}

func parseOptionalGmPromotionStatus(raw useradminv1.GmPromotionStatus) (*domain.GmPromotionStatus, error) {
	if raw == useradminv1.GmPromotionStatus_GM_PROMOTION_STATUS_UNSPECIFIED {
		return nil, nil
	}
	parsed, err := gmPromotionStatusFromProto(raw)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func parsePageRequest(page *commonv1.PageRequest) (int, string) {
	if page == nil {
		return 0, ""
	}
	return int(page.GetPageSize()), page.GetCursor()
}

func groupIDsToProto(ids []uuid.GroupID) []*commonv1.Uuid {
	out := make([]*commonv1.Uuid, 0, len(ids))
	for _, gid := range ids {
		out = append(out, &commonv1.Uuid{Value: gid.String()})
	}
	return out
}
