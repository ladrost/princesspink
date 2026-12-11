// SPDX-License-Identifier: BSD-3-Clause

package transport_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
	"github.com/ladrost/princesspink/services/user-admin/internal/testkit"
	"github.com/ladrost/princesspink/services/user-admin/internal/transport"
)

func TestGRPCGovernanceAndEcoPolicyHandlersEndToEnd(t *testing.T) {
	t.Parallel()

	h := testkit.NewHarness(t, "transport-gov-eco-kid", nil)
	govH, err := transport.NewGovernanceHandler(h.RoleGovernanceService)
	if err != nil {
		t.Fatalf("NewGovernanceHandler: %v", err)
	}
	ecoH, err := transport.NewEcoPolicyHandler(h.EcoPolicyService)
	if err != nil {
		t.Fatalf("NewEcoPolicyHandler: %v", err)
	}
	groupH, err := transport.NewGroupHandler(h.GroupService)
	if err != nil {
		t.Fatalf("NewGroupHandler: %v", err)
	}

	conn := startLoopbackTestGRPCConn(
		t,
		h,
		transport.WithRoleGovernanceService(govH),
		transport.WithEcoPolicyService(ecoH),
		transport.WithGroupService(groupH),
	)

	govClient := useradminv1.NewRoleGovernanceServiceClient(conn)
	ecoClient := useradminv1.NewEcoPolicyServiceClient(conn)
	groupClient := useradminv1.NewGroupServiceClient(conn)
	healthClient := healthpb.NewHealthClient(conn)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	// 1. Both RoleGovernanceService and EcoPolicyService report SERVING on grpc.health.v1.Health.
	for _, svcName := range []string{
		useradminv1.RoleGovernanceService_ServiceDesc.ServiceName,
		useradminv1.EcoPolicyService_ServiceDesc.ServiceName,
	} {
		hResp, hErr := healthClient.Check(ctx, &healthpb.HealthCheckRequest{Service: svcName})
		if hErr != nil {
			t.Fatalf("health check(%s) error: %v", svcName, hErr)
		}
		if hResp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
			t.Fatalf("health check(%s) status = %v, want SERVING", svcName, hResp.GetStatus())
		}
	}

	// 2. Sealed BootstrapSystemAdmin over gRPC seals once and rejects replay with codes.FailedPrecondition.
	bootResp, err := govClient.BootstrapSystemAdmin(ctx, &useradminv1.BootstrapSystemAdminRequest{
		Email:                 "wire-boot-admin@example.org",
		Password:              "WireAdminBootPass!2026",
		DisplayName:           "Wire Custodian",
		ForcePasswordRotation: true,
		Environment:           "local",
	})
	if err != nil {
		t.Fatalf("BootstrapSystemAdmin: %v", err)
	}
	if _, replayErr := govClient.BootstrapSystemAdmin(ctx, &useradminv1.BootstrapSystemAdminRequest{
		Email:                 "wire-boot-admin2@example.org",
		Password:              "WireAdminBootPass!2026",
		DisplayName:           "Replay Admin",
		ForcePasswordRotation: true,
		Environment:           "local",
	}); status.Code(replayErr) != codes.FailedPrecondition {
		t.Fatalf("BootstrapSystemAdmin replay code = %v, want FailedPrecondition", status.Code(replayErr))
	}

	// Onboard the bootstrapped SYSTEM_ADMIN (rotate password + enroll TOTP) for MFA-verified RPCs.
	loginOut, err := h.AuthService.Login(ctx, service.LoginInput{
		Email: "wire-boot-admin@example.org", Password: "WireAdminBootPass!2026", UserAgentHash: []byte("ua"), IPPrefix: "127.0.0.1",
	})
	if err != nil || loginOut.Tokens == nil {
		t.Fatalf("admin onboarding login: (%+v, %v)", loginOut, err)
	}
	adminID := bootResp.GetAdminUserId().GetValue()
	adminUUID := loginOut.User.ID
	onboardingActor := service.Actor{UserID: adminUUID, Role: domain.RoleSystemAdmin, SessionID: loginOut.Tokens.SessionID}
	if _, cpErr := h.AuthService.ChangePassword(ctx, service.ChangePasswordInput{
		Actor: onboardingActor, CurrentPassword: "WireAdminBootPass!2026", NewPassword: "RotatedWireAdminPass!2026",
	}); cpErr != nil {
		t.Fatalf("admin ChangePassword: %v", cpErr)
	}
	_, confirmOut := h.EnrollAndConfirmTOTP(ctx, t, onboardingActor)
	adminSessionID := loginOut.Tokens.SessionID
	if confirmOut.UpgradedTokens != nil {
		adminSessionID = confirmOut.UpgradedTokens.SessionID
	}

	adminActorPB := &commonv1.ActorContext{
		UserId:      &commonv1.Uuid{Value: adminID},
		Role:        commonv1.Role_ROLE_SYSTEM_ADMIN,
		SessionId:   &commonv1.Uuid{Value: adminSessionID.String()},
		MfaVerified: true,
	}

	p1ID := h.SeedDirectUser(t, "wire-gov-p1@example.org", "StrongWirePass!2026", "Wire Player 1", domain.RolePlayer, domain.AccountStatusActive, false)
	p2ID := h.SeedDirectUser(t, "wire-gov-p2@example.org", "StrongWirePass!2026", "Wire Player 2", domain.RolePlayer, domain.AccountStatusActive, false)
	p1ActorPB := &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: p1ID.String()}, Role: commonv1.Role_ROLE_PLAYER}
	p2ActorPB := &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: p2ID.String()}, Role: commonv1.Role_ROLE_PLAYER}

	// 3. NominateInitialGameMaster succeeds at active_gm_count == 0 and fails at == 1.
	nomResp, err := govClient.NominateInitialGameMaster(ctx, &useradminv1.NominateInitialGameMasterRequest{
		Actor:              adminActorPB,
		TargetPlayerUserId: &commonv1.Uuid{Value: p1ID.String()},
		Rationale:          "Initial community GM nomination over wire",
	})
	if err != nil || nomResp.GetNominatedUser().GetRole() != commonv1.Role_ROLE_GAME_MASTER {
		t.Fatalf("NominateInitialGameMaster = (%+v, %v)", nomResp, err)
	}
	if _, secondErr := govClient.NominateInitialGameMaster(ctx, &useradminv1.NominateInitialGameMasterRequest{
		Actor:              adminActorPB,
		TargetPlayerUserId: &commonv1.Uuid{Value: p2ID.String()},
		Rationale:          "Must fail while active GM exists",
	}); status.Code(secondErr) != codes.FailedPrecondition {
		t.Fatalf("second NominateInitialGameMaster code = %v, want FailedPrecondition", status.Code(secondErr))
	}

	// 4. Peer promotion P2 -> GM(P1): Request -> List -> Approve.
	gm1ActorPB := &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: p1ID.String()}, Role: commonv1.Role_ROLE_GAME_MASTER}
	reqResp, err := govClient.RequestGmPromotion(ctx, &useradminv1.RequestGmPromotionRequest{
		Actor:          p2ActorPB,
		TargetGmUserId: &commonv1.Uuid{Value: p1ID.String()},
		RequestNote:    "Ready to steward generational groups.",
	})
	if err != nil {
		t.Fatalf("RequestGmPromotion: %v", err)
	}
	listResp, err := govClient.ListGmPromotionRequests(ctx, &useradminv1.ListGmPromotionRequestsRequest{
		Actor: gm1ActorPB,
	})
	if err != nil {
		t.Fatalf("ListGmPromotionRequests error: %v", err)
	}
	if len(listResp.GetRequests()) != 1 {
		t.Fatalf("ListGmPromotionRequests len = %d, want 1", len(listResp.GetRequests()))
	}
	appResp, err := govClient.ApproveGmPromotionRequest(ctx, &useradminv1.ApproveGmPromotionRequestRequest{
		Actor:          gm1ActorPB,
		RequestId:      reqResp.GetRequest().GetRequestId(),
		DecisionReason: "Approved on wire test.",
	})
	if err != nil || appResp.GetPromotedUser().GetRole() != commonv1.Role_ROLE_GAME_MASTER {
		t.Fatalf("ApproveGmPromotionRequest = (%+v, %v)", appResp, err)
	}

	// 5. GM1 starts a Group -> RevokeGameMasterRole pauses it -> ReassignPausedGroupGm hands to GM2 -> BanUser(GM2) pauses it -> ArchivePausedGroup archives it!
	grpResp, err := groupClient.CreateGroup(ctx, &useradminv1.CreateGroupRequest{
		Actor:        gm1ActorPB,
		Name:         "Wire Governance Campaign",
		SimStartDate: &commonv1.SimDate{Year: 1940, Month: 4, Day: 10},
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	if _, startErr := groupClient.StartGroup(ctx, &useradminv1.StartGroupRequest{
		Actor:        gm1ActorPB,
		GroupId:      grpResp.GetGroup().GetGroupId(),
		SimStartDate: &commonv1.SimDate{Year: 1940, Month: 4, Day: 10},
	}); startErr != nil {
		t.Fatalf("StartGroup: %v", startErr)
	}

	revResp, err := govClient.RevokeGameMasterRole(ctx, &useradminv1.RevokeGameMasterRoleRequest{
		Actor:        adminActorPB,
		TargetUserId: &commonv1.Uuid{Value: p1ID.String()},
		Rationale:    "GM stewardship handover",
	})
	if err != nil || len(revResp.GetPausedGroupIds()) != 1 {
		t.Fatalf("RevokeGameMasterRole = (%+v, %v)", revResp, err)
	}

	if _, reErr := govClient.ReassignPausedGroupGm(ctx, &useradminv1.ReassignPausedGroupGmRequest{
		Actor:               adminActorPB,
		GroupId:             grpResp.GetGroup().GetGroupId(),
		NewGameMasterUserId: &commonv1.Uuid{Value: p2ID.String()},
		Rationale:           "Reassigning to GM2",
	}); reErr != nil {
		t.Fatalf("ReassignPausedGroupGm: %v", reErr)
	}

	banResp, err := govClient.BanUser(ctx, &useradminv1.BanUserRequest{
		Actor:        adminActorPB,
		TargetUserId: &commonv1.Uuid{Value: p2ID.String()},
		Reason:       "Policy breach on wire test",
	})
	if err != nil || len(banResp.GetPausedGroupIds()) != 1 {
		t.Fatalf("BanUser = (%+v, %v)", banResp, err)
	}

	if _, archErr := govClient.ArchivePausedGroup(ctx, &useradminv1.ArchivePausedGroupRequest{
		Actor:     adminActorPB,
		GroupId:   grpResp.GetGroup().GetGroupId(),
		Rationale: "Closing orphaned wire campaign",
	}); archErr != nil {
		t.Fatalf("ArchivePausedGroup: %v", archErr)
	}

	unbanResp, err := govClient.UnbanUser(ctx, &useradminv1.UnbanUserRequest{
		Actor:        adminActorPB,
		TargetUserId: &commonv1.Uuid{Value: p2ID.String()},
		LiftReason:   "Reinstated after review",
	})
	if err != nil || unbanResp.GetUser().GetRole() != commonv1.Role_ROLE_PLAYER {
		t.Fatalf("UnbanUser = (%+v, %v)", unbanResp, err)
	}

	// 6. EcoPolicyService over wire: Update -> Pin -> Unpin -> GetEcoModePolicy (internal + admin) -> GetActiveRolePresence.
	if _, denyErr := ecoClient.GetEcoModePolicy(ctx, &useradminv1.GetEcoModePolicyRequest{Actor: p1ActorPB}); status.Code(denyErr) != codes.PermissionDenied {
		t.Fatalf("GetEcoModePolicy(PLAYER) code = %v, want PermissionDenied", status.Code(denyErr))
	}

	if _, updErr := ecoClient.UpdateEcoModePolicy(ctx, &useradminv1.UpdateEcoModePolicyRequest{
		Actor:   adminActorPB,
		Profile: commonv1.EcoModeProfile_ECO_MODE_PROFILE_DEEP_ECO,
		TierOverrides: []*useradminv1.EcoTierOverride{
			{Tier: commonv1.EcoTier_ECO_TIER_CHAT, IdleCooldown: durationpb.New(8 * time.Minute)},
		},
		Rationale: "Enable DEEP_ECO over wire",
	}); updErr != nil {
		t.Fatalf("UpdateEcoModePolicy: %v", updErr)
	}

	// Out-of-bounds pin (10m < 15m) returns codes.InvalidArgument.
	if _, badPinErr := ecoClient.PinTierAwake(ctx, &useradminv1.PinTierAwakeRequest{
		Actor:         adminActorPB,
		Tier:          commonv1.EcoTier_ECO_TIER_STATISTICS,
		PinAwakeUntil: timestamppb.New(h.Now().Add(10 * time.Minute)),
		Reason:        "Too short pin",
	}); status.Code(badPinErr) != codes.InvalidArgument {
		t.Fatalf("PinTierAwake(10m) code = %v, want InvalidArgument", status.Code(badPinErr))
	}

	pinResp, err := ecoClient.PinTierAwake(ctx, &useradminv1.PinTierAwakeRequest{
		Actor:         adminActorPB,
		Tier:          commonv1.EcoTier_ECO_TIER_STATISTICS,
		PinAwakeUntil: timestamppb.New(h.Now().Add(2 * time.Hour)),
		Reason:        "Live biology seminar",
	})
	if err != nil || len(pinResp.GetPolicy().GetTierOverrides()) != 2 {
		t.Fatalf("PinTierAwake = (%+v, %v)", pinResp, err)
	}

	unpinResp, err := ecoClient.UnpinTier(ctx, &useradminv1.UnpinTierRequest{
		Actor:  adminActorPB,
		Tier:   commonv1.EcoTier_ECO_TIER_STATISTICS,
		Reason: "Seminar concluded",
	})
	if err != nil || len(unpinResp.GetPolicy().GetTierOverrides()) != 1 {
		t.Fatalf("UnpinTier = (%+v, %v)", unpinResp, err)
	}

	internalPolicy, err := ecoClient.GetEcoModePolicy(ctx, &useradminv1.GetEcoModePolicyRequest{})
	if err != nil || internalPolicy.GetPolicy().GetProfile() != commonv1.EcoModeProfile_ECO_MODE_PROFILE_DEEP_ECO {
		t.Fatalf("internal GetEcoModePolicy = (%+v, %v)", internalPolicy, err)
	}

	presResp, err := ecoClient.GetActiveRolePresence(ctx, &useradminv1.GetActiveRolePresenceRequest{})
	if err != nil || len(presResp.GetRoleCounts()) != 4 {
		t.Fatalf("GetActiveRolePresence = (%+v, %v)", presResp, err)
	}
}
