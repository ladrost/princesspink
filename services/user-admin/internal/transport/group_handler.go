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

// groupHandler adapts [*service.GroupService] to the generated
// [useradminv1.GroupServiceServer] gRPC interface (ADR-0005, ADR-0010).
type groupHandler struct {
	useradminv1.UnimplementedGroupServiceServer
	svc *service.GroupService
}

var _ useradminv1.GroupServiceServer = (*groupHandler)(nil)

// NewGroupHandler constructs a [useradminv1.GroupServiceServer] delegating to svc.
func NewGroupHandler(svc *service.GroupService) (useradminv1.GroupServiceServer, error) {
	if svc == nil {
		return nil, fmt.Errorf("%w: GroupService must not be nil", domain.ErrInvalidArgument)
	}
	return &groupHandler{svc: svc}, nil
}

// CreateGroup implements [useradminv1.GroupServiceServer].
func (h *groupHandler) CreateGroup(ctx context.Context, req *useradminv1.CreateGroupRequest) (*useradminv1.CreateGroupResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	simStart, err := simDateFromProto(req.GetSimStartDate())
	if err != nil {
		return nil, ToGRPCError(err)
	}
	var overrides map[string]any
	if cfgStruct := req.GetSimulationConfig(); cfgStruct != nil {
		overrides = cfgStruct.AsMap()
	}

	out, err := h.svc.CreateGroup(ctx, service.CreateGroupInput{
		Actor:                     actor,
		Name:                      req.GetName(),
		SimStartDate:              simStart,
		SimulationConfigOverrides: overrides,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	pbGroup, err := groupToProto(out.Group)
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.CreateGroupResponse{
		Group:          pbGroup,
		ServiceVersion: out.ServiceVersion,
	}, nil
}

type groupActorRequest interface {
	actorRequest
	GetGroupId() *commonv1.Uuid
}

func requireActorAndGroupID[T interface {
	comparable
	groupActorRequest
}](ctx context.Context, req T) (service.Actor, uuid.GroupID, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return service.Actor{}, uuid.GroupID{}, err
	}
	groupID, err := uuid.ParseGroupID(strings.TrimSpace(req.GetGroupId().GetValue()))
	if err != nil {
		return service.Actor{}, uuid.GroupID{}, ToGRPCError(fmt.Errorf("%w: invalid group_id", domain.ErrInvalidArgument))
	}
	return actor, groupID, nil
}

// GetGroup implements [useradminv1.GroupServiceServer].
func (h *groupHandler) GetGroup(ctx context.Context, req *useradminv1.GetGroupRequest) (*useradminv1.GetGroupResponse, error) {
	actor, groupID, err := requireActorAndGroupID(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.GetGroup(ctx, service.GetGroupInput{
		Actor:   actor,
		GroupID: groupID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	pbGroup, err := groupToProto(out.Group)
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.GetGroupResponse{
		Group:          pbGroup,
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// ListUserGroups implements [useradminv1.GroupServiceServer].
func (h *groupHandler) ListUserGroups(ctx context.Context, req *useradminv1.ListUserGroupsRequest) (*useradminv1.ListUserGroupsResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	var statusFilter *domain.GroupStatus
	if rawStatus := req.GetStatusFilter(); rawStatus != useradminv1.GroupStatus_GROUP_STATUS_UNSPECIFIED {
		parsed, statusErr := groupStatusFromProto(rawStatus)
		if statusErr != nil {
			return nil, ToGRPCError(statusErr)
		}
		statusFilter = &parsed
	}

	var pageSize int
	var cursor string
	if page := req.GetPage(); page != nil {
		pageSize = int(page.GetPageSize())
		cursor = page.GetCursor()
	}

	out, err := h.svc.ListUserGroups(ctx, service.ListUserGroupsInput{
		Actor:        actor,
		StatusFilter: statusFilter,
		PageSize:     pageSize,
		Cursor:       cursor,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	pbGroups := make([]*useradminv1.Group, 0, len(out.Groups))
	for _, g := range out.Groups {
		pbGroup, convErr := groupToProto(g)
		if convErr != nil {
			return nil, ToGRPCError(convErr)
		}
		pbGroups = append(pbGroups, pbGroup)
	}
	return &useradminv1.ListUserGroupsResponse{
		Groups: pbGroups,
		PageInfo: &commonv1.PageInfo{
			NextCursor: out.NextCursor,
			HasMore:    out.HasMore,
		},
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// UpdateGroupConfig implements [useradminv1.GroupServiceServer].
func (h *groupHandler) UpdateGroupConfig(ctx context.Context, req *useradminv1.UpdateGroupConfigRequest) (*useradminv1.UpdateGroupConfigResponse, error) {
	actor, groupID, err := requireActorAndGroupID(ctx, req)
	if err != nil {
		return nil, err
	}

	var namePtr *string
	if req.Name != nil {
		v := req.GetName()
		namePtr = &v
	}
	simStart, err := simDateFromProto(req.GetSimStartDate())
	if err != nil {
		return nil, ToGRPCError(err)
	}
	var overrides map[string]any
	if cfgStruct := req.GetSimulationConfig(); cfgStruct != nil {
		overrides = cfgStruct.AsMap()
	}

	out, err := h.svc.UpdateGroupConfig(ctx, service.UpdateGroupConfigInput{
		Actor:                     actor,
		GroupID:                   groupID,
		Name:                      namePtr,
		SimStartDate:              simStart,
		SimulationConfigOverrides: overrides,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	pbGroup, err := groupToProto(out.Group)
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.UpdateGroupConfigResponse{
		Group:          pbGroup,
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// StartGroup implements [useradminv1.GroupServiceServer].
func (h *groupHandler) StartGroup(ctx context.Context, req *useradminv1.StartGroupRequest) (*useradminv1.StartGroupResponse, error) {
	actor, groupID, err := requireActorAndGroupID(ctx, req)
	if err != nil {
		return nil, err
	}
	simStart, err := simDateFromProto(req.GetSimStartDate())
	if err != nil {
		return nil, ToGRPCError(err)
	}

	out, err := h.svc.StartGroup(ctx, service.StartGroupInput{
		Actor:        actor,
		GroupID:      groupID,
		SimStartDate: simStart,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	pbGroup, err := groupToProto(out.Group)
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.StartGroupResponse{
		Group:          pbGroup,
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// ArchiveGroup implements [useradminv1.GroupServiceServer].
func (h *groupHandler) ArchiveGroup(ctx context.Context, req *useradminv1.ArchiveGroupRequest) (*useradminv1.ArchiveGroupResponse, error) {
	actor, groupID, err := requireActorAndGroupID(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.ArchiveGroup(ctx, service.ArchiveGroupInput{
		Actor:   actor,
		GroupID: groupID,
		Reason:  req.GetReason(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	pbGroup, err := groupToProto(out.Group)
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.ArchiveGroupResponse{
		Group:          pbGroup,
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// CreateInvitation implements [useradminv1.GroupServiceServer].
func (h *groupHandler) CreateInvitation(ctx context.Context, req *useradminv1.CreateInvitationRequest) (*useradminv1.CreateInvitationResponse, error) {
	actor, groupID, err := requireActorAndGroupID(ctx, req)
	if err != nil {
		return nil, err
	}

	var inviteeID *uuid.UserID
	if rawInvitee := strings.TrimSpace(req.GetInviteeUserId().GetValue()); rawInvitee != "" {
		parsed, parseErr := uuid.ParseUserID(rawInvitee)
		if parseErr != nil {
			return nil, ToGRPCError(fmt.Errorf("%w: invalid invitee_user_id", domain.ErrInvalidArgument))
		}
		inviteeID = &parsed
	}

	out, err := h.svc.CreateInvitation(ctx, service.CreateInvitationInput{
		Actor:         actor,
		GroupID:       groupID,
		InviteeUserID: inviteeID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.CreateInvitationResponse{
		Invitation:     groupInvitationToProto(out.Invitation),
		InviteToken:    out.InviteToken,
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// AcceptInvitation implements [useradminv1.GroupServiceServer].
func (h *groupHandler) AcceptInvitation(ctx context.Context, req *useradminv1.AcceptInvitationRequest) (*useradminv1.AcceptInvitationResponse, error) {
	actor, err := requireActorFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	out, err := h.svc.AcceptInvitation(ctx, service.AcceptInvitationInput{
		Actor:       actor,
		InviteToken: req.GetInviteToken(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.AcceptInvitationResponse{
		Membership:     groupMemberToProto(out.Membership),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// RemoveMember implements [useradminv1.GroupServiceServer].
func (h *groupHandler) RemoveMember(ctx context.Context, req *useradminv1.RemoveMemberRequest) (*useradminv1.RemoveMemberResponse, error) {
	actor, groupID, err := requireActorAndGroupID(ctx, req)
	if err != nil {
		return nil, err
	}
	targetUserID, err := uuid.ParseUserID(strings.TrimSpace(req.GetTargetUserId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid target_user_id", domain.ErrInvalidArgument))
	}

	out, err := h.svc.RemoveMember(ctx, service.RemoveMemberInput{
		Actor:        actor,
		GroupID:      groupID,
		TargetUserID: targetUserID,
		Reason:       req.GetReason(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.RemoveMemberResponse{
		Membership:     groupMemberToProto(out.Membership),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// SelectGroupCharacter implements [useradminv1.GroupServiceServer].
func (h *groupHandler) SelectGroupCharacter(ctx context.Context, req *useradminv1.SelectGroupCharacterRequest) (*useradminv1.SelectGroupCharacterResponse, error) {
	actor, groupID, err := requireActorAndGroupID(ctx, req)
	if err != nil {
		return nil, err
	}
	charID, err := uuid.ParseCharacterID(strings.TrimSpace(req.GetCharacterId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid character_id", domain.ErrInvalidArgument))
	}

	out, err := h.svc.SelectGroupCharacter(ctx, service.SelectGroupCharacterInput{
		Actor:       actor,
		GroupID:     groupID,
		CharacterID: charID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.SelectGroupCharacterResponse{
		Membership:     groupMemberToProto(out.Membership),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// TransferGroupCharacterSeat implements [useradminv1.GroupServiceServer].
func (h *groupHandler) TransferGroupCharacterSeat(ctx context.Context, req *useradminv1.TransferGroupCharacterSeatRequest) (*useradminv1.TransferGroupCharacterSeatResponse, error) {
	if req == nil {
		return nil, ToGRPCError(fmt.Errorf("%w: request must not be nil", domain.ErrInvalidArgument))
	}

	var actorPtr *service.Actor
	if pbActor := req.GetActor(); pbActor != nil {
		parsedActor, err := actorFromProto(ctx, pbActor)
		if err != nil {
			return nil, ToGRPCError(err)
		}
		actorPtr = &parsedActor
	}
	groupID, err := uuid.ParseGroupID(strings.TrimSpace(req.GetGroupId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid group_id", domain.ErrInvalidArgument))
	}
	charID, err := uuid.ParseCharacterID(strings.TrimSpace(req.GetCharacterId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid character_id", domain.ErrInvalidArgument))
	}
	fromUserID, err := uuid.ParseUserID(strings.TrimSpace(req.GetFromUserId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid from_user_id", domain.ErrInvalidArgument))
	}
	toUserID, err := uuid.ParseUserID(strings.TrimSpace(req.GetToUserId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid to_user_id", domain.ErrInvalidArgument))
	}
	transferID, err := uuid.ParseNonNil(strings.TrimSpace(req.GetTransferId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid transfer_id", domain.ErrInvalidArgument))
	}

	out, err := h.svc.TransferGroupCharacterSeat(ctx, service.TransferGroupCharacterSeatInput{
		Actor:       actorPtr,
		GroupID:     groupID,
		CharacterID: charID,
		FromUserID:  fromUserID,
		ToUserID:    toUserID,
		TransferID:  transferID,
		IsReversal:  req.GetIsReversal(),
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	pbMembers := make([]*useradminv1.GroupMember, 0, len(out.UpdatedMemberships))
	for _, m := range out.UpdatedMemberships {
		pbMembers = append(pbMembers, groupMemberToProto(m))
	}
	return &useradminv1.TransferGroupCharacterSeatResponse{
		UpdatedMemberships: pbMembers,
		ServiceVersion:     out.ServiceVersion,
	}, nil
}

// ActivateGroupNpc implements [useradminv1.GroupServiceServer].
func (h *groupHandler) ActivateGroupNpc(ctx context.Context, req *useradminv1.ActivateGroupNpcRequest) (*useradminv1.ActivateGroupNpcResponse, error) {
	actor, groupID, err := requireActorAndGroupID(ctx, req)
	if err != nil {
		return nil, err
	}
	npcCharID, err := uuid.ParseCharacterID(strings.TrimSpace(req.GetNpcCharacterId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid npc_character_id", domain.ErrInvalidArgument))
	}

	out, err := h.svc.ActivateGroupNPC(ctx, service.ActivateGroupNPCInput{
		Actor:          actor,
		GroupID:        groupID,
		NPCCharacterID: npcCharID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.ActivateGroupNpcResponse{
		GroupId:        &commonv1.Uuid{Value: out.GroupID.String()},
		NpcCharacterId: &commonv1.Uuid{Value: out.NPCCharacterID.String()},
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// ApproveNpcOwnershipClaim implements [useradminv1.GroupServiceServer].
func (h *groupHandler) ApproveNpcOwnershipClaim(ctx context.Context, req *useradminv1.ApproveNpcOwnershipClaimRequest) (*useradminv1.ApproveNpcOwnershipClaimResponse, error) {
	actor, groupID, err := requireActorAndGroupID(ctx, req)
	if err != nil {
		return nil, err
	}
	claimID, err := uuid.ParseNonNil(strings.TrimSpace(req.GetClaimId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid claim_id", domain.ErrInvalidArgument))
	}
	claimantID, err := uuid.ParseUserID(strings.TrimSpace(req.GetClaimantUserId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid claimant_user_id", domain.ErrInvalidArgument))
	}
	npcCharID, err := uuid.ParseCharacterID(strings.TrimSpace(req.GetNpcCharacterId().GetValue()))
	if err != nil {
		return nil, ToGRPCError(fmt.Errorf("%w: invalid npc_character_id", domain.ErrInvalidArgument))
	}

	out, err := h.svc.ApproveNPCOwnershipClaim(ctx, service.ApproveNPCOwnershipClaimInput{
		Actor:          actor,
		GroupID:        groupID,
		ClaimID:        claimID,
		ClaimantUserID: claimantID,
		NPCCharacterID: npcCharID,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}
	return &useradminv1.ApproveNpcOwnershipClaimResponse{
		ApprovedAt:     timestamppb.New(out.ApprovedAt.UTC()),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// ListGroupMembers implements [useradminv1.GroupServiceServer].
func (h *groupHandler) ListGroupMembers(ctx context.Context, req *useradminv1.ListGroupMembersRequest) (*useradminv1.ListGroupMembersResponse, error) {
	actor, groupID, err := requireActorAndGroupID(ctx, req)
	if err != nil {
		return nil, err
	}

	var pageSize int
	var cursor string
	if page := req.GetPage(); page != nil {
		pageSize = int(page.GetPageSize())
		cursor = page.GetCursor()
	}

	out, err := h.svc.ListGroupMembers(ctx, service.ListGroupMembersInput{
		Actor:    actor,
		GroupID:  groupID,
		PageSize: pageSize,
		Cursor:   cursor,
	})
	if err != nil {
		return nil, ToGRPCError(err)
	}

	pbMembers := make([]*useradminv1.GroupMember, 0, len(out.Members))
	for _, m := range out.Members {
		pbMembers = append(pbMembers, groupMemberToProto(m))
	}
	return &useradminv1.ListGroupMembersResponse{
		Members: pbMembers,
		PageInfo: &commonv1.PageInfo{
			NextCursor: out.NextCursor,
			HasMore:    out.HasMore,
		},
		ServiceVersion: out.ServiceVersion,
	}, nil
}
