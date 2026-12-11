// SPDX-License-Identifier: BSD-3-Clause

package transport_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/testkit"
	"github.com/ladrost/princesspink/services/user-admin/internal/transport"
)

func TestGRPCGroupHandlerEndToEnd(t *testing.T) {
	t.Parallel()

	h := testkit.NewHarness(t, "transport-group-kid-1", nil)
	groupH, err := transport.NewGroupHandler(h.GroupService)
	if err != nil {
		t.Fatalf("NewGroupHandler: %v", err)
	}

	conn := startLoopbackTestGRPCConn(t, h, transport.WithGroupService(groupH))

	client := useradminv1.NewGroupServiceClient(conn)
	healthClient := healthpb.NewHealthClient(conn)

	// Seed GM, 2 Players, SYSTEM_ADMIN, and SCIENTIST before starting the RPC timeout.
	gmID := h.SeedDirectUser(t, "wire-gm@example.org", "StrongWirePass!2026", "Wire GM", domain.RoleGameMaster, domain.AccountStatusActive, false)
	p1ID := h.SeedDirectUser(t, "wire-p1@example.org", "StrongWirePass!2026", "Wire Player One", domain.RolePlayer, domain.AccountStatusActive, false)
	p2ID := h.SeedDirectUser(t, "wire-p2@example.org", "StrongWirePass!2026", "Wire Player Two", domain.RolePlayer, domain.AccountStatusActive, false)
	adminID := h.SeedDirectUser(t, "wire-admin@example.org", "StrongWirePass!2026", "Wire Admin", domain.RoleSystemAdmin, domain.AccountStatusActive, false)
	sciID := h.SeedDirectUser(t, "wire-sci@example.org", "StrongWirePass!2026", "Wire Scientist", domain.RoleScientist, domain.AccountStatusActive, false)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// 1. Verify gRPC health reports SERVING for GroupService.
	hResp, err := healthClient.Check(ctx, &healthpb.HealthCheckRequest{Service: useradminv1.GroupService_ServiceDesc.ServiceName})
	if err != nil {
		t.Fatalf("health check(GroupService) error: %v", err)
	}
	if hResp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		t.Fatalf("health check(GroupService) status = %v, want SERVING", hResp.GetStatus())
	}

	gmActor := &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: gmID.String()}, Role: commonv1.Role_ROLE_GAME_MASTER}
	p1Actor := &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: p1ID.String()}, Role: commonv1.Role_ROLE_PLAYER}
	p2Actor := &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: p2ID.String()}, Role: commonv1.Role_ROLE_PLAYER}
	adminActor := &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: adminID.String()}, Role: commonv1.Role_ROLE_SYSTEM_ADMIN}
	sciActor := &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: sciID.String()}, Role: commonv1.Role_ROLE_SCIENTIST}

	// 2. Non-GM CreateGroup -> PermissionDenied.
	if _, denyErr := client.CreateGroup(ctx, &useradminv1.CreateGroupRequest{
		Actor: p1Actor,
		Name:  "Player Denied Group",
	}); status.Code(denyErr) != codes.PermissionDenied {
		t.Fatalf("CreateGroup by PLAYER code = %v, want PermissionDenied", status.Code(denyErr))
	}

	// 3. GM creates LOBBY Group with custom config overrides.
	cfgStruct, err := structpb.NewStruct(map[string]any{
		"tick_rate_sim_years_per_24h": 1.5,
		"gm_private_notes":            "GM wire-private planning note",
	})
	if err != nil {
		t.Fatalf("NewStruct: %v", err)
	}
	createResp, err := client.CreateGroup(ctx, &useradminv1.CreateGroupRequest{
		Actor:            gmActor,
		Name:             "Wire Meadow Chronicle",
		SimStartDate:     &commonv1.SimDate{Year: 1925, Month: 3, Day: 15},
		SimulationConfig: cfgStruct,
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	groupIDPB := createResp.GetGroup().GetGroupId()
	if createResp.GetGroup().GetStatus() != useradminv1.GroupStatus_GROUP_STATUS_LOBBY {
		t.Fatalf("status = %v, want LOBBY", createResp.GetGroup().GetStatus())
	}

	// 4. CreateInvitation & AcceptInvitation reject SYSTEM_ADMIN/SCIENTIST and admit p1 & p2.
	inv1Resp, err := client.CreateInvitation(ctx, &useradminv1.CreateInvitationRequest{
		Actor:   gmActor,
		GroupId: groupIDPB,
	})
	if err != nil {
		t.Fatalf("CreateInvitation 1: %v", err)
	}
	for _, blocked := range []*commonv1.ActorContext{adminActor, sciActor} {
		if _, accErr := client.AcceptInvitation(ctx, &useradminv1.AcceptInvitationRequest{
			Actor:       blocked,
			InviteToken: inv1Resp.GetInviteToken(),
		}); status.Code(accErr) != codes.PermissionDenied {
			t.Fatalf("AcceptInvitation by %v code = %v, want PermissionDenied", blocked.GetRole(), status.Code(accErr))
		}
	}
	if _, accErr := client.AcceptInvitation(ctx, &useradminv1.AcceptInvitationRequest{
		Actor:       p1Actor,
		InviteToken: inv1Resp.GetInviteToken(),
	}); accErr != nil {
		t.Fatalf("AcceptInvitation p1: %v", accErr)
	}

	inv2Resp, err := client.CreateInvitation(ctx, &useradminv1.CreateInvitationRequest{
		Actor:         gmActor,
		GroupId:       groupIDPB,
		InviteeUserId: &commonv1.Uuid{Value: p2ID.String()},
	})
	if err != nil {
		t.Fatalf("CreateInvitation 2: %v", err)
	}
	if _, accErr := client.AcceptInvitation(ctx, &useradminv1.AcceptInvitationRequest{
		Actor:       p2Actor,
		InviteToken: inv2Resp.GetInviteToken(),
	}); accErr != nil {
		t.Fatalf("AcceptInvitation p2: %v", accErr)
	}

	// 5. GetGroup strips gm_private_notes for Players; ListUserGroups & ListGroupMembers paginate cleanly.
	p1Group, err := client.GetGroup(ctx, &useradminv1.GetGroupRequest{
		Actor:   p1Actor,
		GroupId: groupIDPB,
	})
	if err != nil {
		t.Fatalf("GetGroup p1: %v", err)
	}
	if _, leaked := p1Group.GetGroup().GetSimulationConfig().AsMap()["gm_private_notes"]; leaked {
		t.Fatal("gm_private_notes must not leak over gRPC to non-GM players")
	}

	listResp, err := client.ListUserGroups(ctx, &useradminv1.ListUserGroupsRequest{
		Actor:        p1Actor,
		StatusFilter: useradminv1.GroupStatus_GROUP_STATUS_LOBBY,
		Page:         &commonv1.PageRequest{PageSize: 10},
	})
	if err != nil {
		t.Fatalf("ListUserGroups error: %v", err)
	}
	if len(listResp.GetGroups()) != 1 {
		t.Fatalf("ListUserGroups count = %d, want 1", len(listResp.GetGroups()))
	}

	membersResp, err := client.ListGroupMembers(ctx, &useradminv1.ListGroupMembersRequest{
		Actor:   gmActor,
		GroupId: groupIDPB,
		Page:    &commonv1.PageRequest{PageSize: 10},
	})
	if err != nil {
		t.Fatalf("ListGroupMembers error: %v", err)
	}
	if len(membersResp.GetMembers()) != 3 {
		t.Fatalf("ListGroupMembers count = %d, want 3 (GM + 2 Players)", len(membersResp.GetMembers()))
	}

	// 6. SelectGroupCharacter enforces unique character seat across Players (AlreadyExists).
	char1, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID 1: %v", err)
	}
	char2, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID 2: %v", err)
	}
	if _, selErr := client.SelectGroupCharacter(ctx, &useradminv1.SelectGroupCharacterRequest{
		Actor:       p1Actor,
		GroupId:     groupIDPB,
		CharacterId: &commonv1.Uuid{Value: char1.String()},
	}); selErr != nil {
		t.Fatalf("SelectGroupCharacter p1: %v", selErr)
	}
	if _, dupErr := client.SelectGroupCharacter(ctx, &useradminv1.SelectGroupCharacterRequest{
		Actor:       p2Actor,
		GroupId:     groupIDPB,
		CharacterId: &commonv1.Uuid{Value: char1.String()},
	}); status.Code(dupErr) != codes.AlreadyExists {
		t.Fatalf("duplicate SelectGroupCharacter code = %v, want AlreadyExists", status.Code(dupErr))
	}
	if _, selErr := client.SelectGroupCharacter(ctx, &useradminv1.SelectGroupCharacterRequest{
		Actor:       p2Actor,
		GroupId:     groupIDPB,
		CharacterId: &commonv1.Uuid{Value: char2.String()},
	}); selErr != nil {
		t.Fatalf("SelectGroupCharacter p2: %v", selErr)
	}

	// 7. UpdateGroupConfig, StartGroup (rejecting invalid SimDate first), ActivateGroupNpc, RemoveMember, ApproveNpcOwnershipClaim, TransferGroupCharacterSeat, ArchiveGroup.
	renamed := "Wire Meadow Chronicle II"
	if _, updErr := client.UpdateGroupConfig(ctx, &useradminv1.UpdateGroupConfigRequest{
		Actor:   gmActor,
		GroupId: groupIDPB,
		Name:    &renamed,
	}); updErr != nil {
		t.Fatalf("UpdateGroupConfig: %v", updErr)
	}

	if _, badStErr := client.StartGroup(ctx, &useradminv1.StartGroupRequest{
		Actor:        gmActor,
		GroupId:      groupIDPB,
		SimStartDate: &commonv1.SimDate{Year: 1925, Month: 2, Day: 30},
	}); status.Code(badStErr) != codes.InvalidArgument {
		t.Fatalf("StartGroup invalid SimDate code = %v, want InvalidArgument", status.Code(badStErr))
	}

	startResp, err := client.StartGroup(ctx, &useradminv1.StartGroupRequest{
		Actor:        gmActor,
		GroupId:      groupIDPB,
		SimStartDate: &commonv1.SimDate{Year: 1925, Month: 4, Day: 1},
	})
	if err != nil {
		t.Fatalf("StartGroup valid error: %v", err)
	}
	if startResp.GetGroup().GetStatus() != useradminv1.GroupStatus_GROUP_STATUS_ACTIVE {
		t.Fatalf("StartGroup valid status = %v, want ACTIVE", startResp.GetGroup().GetStatus())
	}

	npcChar, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID npc: %v", err)
	}
	if _, actErr := client.ActivateGroupNpc(ctx, &useradminv1.ActivateGroupNpcRequest{
		Actor:          gmActor,
		GroupId:        groupIDPB,
		NpcCharacterId: &commonv1.Uuid{Value: npcChar.String()},
	}); actErr != nil {
		t.Fatalf("ActivateGroupNpc: %v", actErr)
	}

	// Remove p2, re-invite p2 with an open slot, test ApproveNpcOwnershipClaim & TransferGroupCharacterSeat.
	if _, remErr := client.RemoveMember(ctx, &useradminv1.RemoveMemberRequest{
		Actor:        p2Actor,
		GroupId:      groupIDPB,
		TargetUserId: &commonv1.Uuid{Value: p2ID.String()},
		Reason:       "Switching character",
	}); remErr != nil {
		t.Fatalf("RemoveMember self-leave: %v", remErr)
	}
	inv3Resp, err := client.CreateInvitation(ctx, &useradminv1.CreateInvitationRequest{
		Actor:         gmActor,
		GroupId:       groupIDPB,
		InviteeUserId: &commonv1.Uuid{Value: p2ID.String()},
	})
	if err != nil {
		t.Fatalf("CreateInvitation rejoin: %v", err)
	}
	if _, accErr := client.AcceptInvitation(ctx, &useradminv1.AcceptInvitationRequest{
		Actor:       p2Actor,
		InviteToken: inv3Resp.GetInviteToken(),
	}); accErr != nil {
		t.Fatalf("AcceptInvitation rejoin: %v", accErr)
	}

	claimID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7 claim: %v", err)
	}
	if _, appErr := client.ApproveNpcOwnershipClaim(ctx, &useradminv1.ApproveNpcOwnershipClaimRequest{
		Actor:          gmActor,
		GroupId:        groupIDPB,
		ClaimId:        &commonv1.Uuid{Value: claimID.String()},
		ClaimantUserId: &commonv1.Uuid{Value: p2ID.String()},
		NpcCharacterId: &commonv1.Uuid{Value: npcChar.String()},
	}); appErr != nil {
		t.Fatalf("ApproveNpcOwnershipClaim: %v", appErr)
	}

	transferID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7 transfer: %v", err)
	}
	txResp, err := client.TransferGroupCharacterSeat(ctx, &useradminv1.TransferGroupCharacterSeatRequest{
		GroupId:     groupIDPB,
		CharacterId: &commonv1.Uuid{Value: char1.String()},
		FromUserId:  &commonv1.Uuid{Value: p1ID.String()},
		ToUserId:    &commonv1.Uuid{Value: p2ID.String()},
		TransferId:  &commonv1.Uuid{Value: transferID.String()},
		IsReversal:  false,
	})
	if err != nil {
		t.Fatalf("TransferGroupCharacterSeat error: %v", err)
	}
	if len(txResp.GetUpdatedMemberships()) != 2 {
		t.Fatalf("TransferGroupCharacterSeat count = %d, want 2", len(txResp.GetUpdatedMemberships()))
	}

	archResp, err := client.ArchiveGroup(ctx, &useradminv1.ArchiveGroupRequest{
		Actor:   gmActor,
		GroupId: groupIDPB,
		Reason:  "Finished wire test",
	})
	if err != nil {
		t.Fatalf("ArchiveGroup error: %v", err)
	}
	if archResp.GetGroup().GetStatus() != useradminv1.GroupStatus_GROUP_STATUS_ARCHIVED {
		t.Fatalf("ArchiveGroup status = %v, want ARCHIVED", archResp.GetGroup().GetStatus())
	}
}
