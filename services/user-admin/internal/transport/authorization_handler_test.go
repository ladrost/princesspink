// SPDX-License-Identifier: BSD-3-Clause

package transport_test

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
	"github.com/ladrost/princesspink/services/user-admin/internal/testkit"
	"github.com/ladrost/princesspink/services/user-admin/internal/transport"
)

func seedHarnessUserWithMFA(t *testing.T, h *testkit.Harness, email string, role domain.Role, status domain.AccountStatus, mfa bool) uuid.UserID {
	t.Helper()
	uid, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}
	now := h.Now()
	bidx := make([]byte, 48)
	copy(bidx, uid.String())
	if err := h.Store.CreateUser(context.Background(), nil, repository.StoredUser{
		ID:              uid,
		EmailEnc:        []byte("enc:" + email),
		EmailBidx:       bidx,
		BidxKeyVersion:  1,
		DisplayNameEnc:  []byte("enc:Wire User"),
		Role:            role,
		Status:          status,
		PasswordHashEnc: []byte("ppenc1:test-hash"),
		MFAEnabled:      mfa,
		EmailVerifiedAt: &now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	return uid
}

func seedHarnessGroup(t *testing.T, h *testkit.Harness, gmID, playerID uuid.UserID, st domain.GroupStatus) uuid.GroupID {
	t.Helper()
	ctx := context.Background()
	gid, err := uuid.NewGroupID()
	if err != nil {
		t.Fatalf("NewGroupID: %v", err)
	}
	now := h.Now()
	sd := domain.SimDate{Year: 1930, Month: 5, Day: 1}
	if _, createErr := h.Store.CreateGroup(ctx, nil, domain.Group{
		ID:               gid,
		Name:             "Wire Group",
		GameMasterID:     gmID,
		Status:           st,
		SimStartDate:     &sd,
		SimulationConfig: domain.DefaultSimulationConfig(),
		CreatedAt:        now,
		UpdatedAt:        now,
	}); createErr != nil {
		t.Fatalf("CreateGroup: %v", createErr)
	}
	gmMemID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7 gm membership: %v", err)
	}
	if _, gmMemErr := h.Store.CreateMembership(ctx, nil, domain.GroupMembership{
		ID:         gmMemID,
		GroupID:    gid,
		UserID:     gmID,
		MemberRole: domain.GroupMemberRoleGameMaster,
		JoinedAt:   now,
	}); gmMemErr != nil {
		t.Fatalf("CreateMembership(GM): %v", gmMemErr)
	}
	pMemID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7 player membership: %v", err)
	}
	if _, pMemErr := h.Store.CreateMembership(ctx, nil, domain.GroupMembership{
		ID:         pMemID,
		GroupID:    gid,
		UserID:     playerID,
		MemberRole: domain.GroupMemberRolePlayer,
		JoinedAt:   now,
	}); pMemErr != nil {
		t.Fatalf("CreateMembership(PLAYER): %v", pMemErr)
	}
	return gid
}

func TestAllSevenServicesRegisteredAndAuthorizationWireRoundTrips(t *testing.T) {
	t.Parallel()

	h := testkit.NewHarness(t, "", nil)
	ctx := context.Background()

	svcOpts, err := transport.AllServiceOptions(transport.ServiceSet{
		Auth:           h.AuthService,
		User:           h.UserService,
		Group:          h.GroupService,
		RoleGovernance: h.RoleGovernanceService,
		EcoPolicy:      h.EcoPolicyService,
		Gdpr:           h.GdprService,
		Authorization:  h.AuthorizationService,
	})
	if err != nil {
		t.Fatalf("AllServiceOptions: %v", err)
	}

	srv, err := transport.NewGRPCServer(
		h.Config,
		sharedcfg.NewBuildInfo("0.1.0-wire", "abc", "2026-12-12T00:00:00Z"),
		h.Foundation,
		nil,
		nil,
		svcOpts...,
	)
	if err != nil {
		t.Fatalf("NewGRPCServer: %v", err)
	}

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.Serve(ln)
	}()
	t.Cleanup(func() {
		if shutErr := srv.Shutdown(context.Background()); shutErr != nil {
			t.Errorf("srv.Shutdown: %v", shutErr)
		}
		if sErr := <-serveErrCh; sErr != nil {
			t.Errorf("srv.Serve: %v", sErr)
		}
	})

	conn, err := grpc.NewClient(ln.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("grpc.NewClient: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("conn.Close: %v", closeErr)
		}
	})

	// 1. Verify grpc.health.v1.Health SERVING for overall "" and all 7 services.
	healthClient := healthpb.NewHealthClient(conn)
	serviceNames := []string{
		"",
		useradminv1.AuthService_ServiceDesc.ServiceName,
		useradminv1.UserService_ServiceDesc.ServiceName,
		useradminv1.GroupService_ServiceDesc.ServiceName,
		useradminv1.RoleGovernanceService_ServiceDesc.ServiceName,
		useradminv1.EcoPolicyService_ServiceDesc.ServiceName,
		useradminv1.GdprService_ServiceDesc.ServiceName,
		useradminv1.AuthorizationService_ServiceDesc.ServiceName,
	}
	for _, svcName := range serviceNames {
		res, checkErr := healthClient.Check(ctx, &healthpb.HealthCheckRequest{Service: svcName})
		if checkErr != nil {
			t.Fatalf("Health.Check(%q): %v", svcName, checkErr)
		}
		if res.GetStatus() != healthpb.HealthCheckResponse_SERVING {
			t.Fatalf("Health.Check(%q) = %s, want SERVING", svcName, res.GetStatus())
		}
	}

	// 2. Seed fixtures and verify AuthorizeAction & AuthorizeSimulationStart over gRPC.
	authzClient := useradminv1.NewAuthorizationServiceClient(conn)
	now := h.Now()
	mfaAt := now.Add(-60 * time.Second)

	playerID := seedHarnessUserWithMFA(t, h, "wire-player@example.org", domain.RolePlayer, domain.AccountStatusActive, false)
	gmID := seedHarnessUserWithMFA(t, h, "wire-gm@example.org", domain.RoleGameMaster, domain.AccountStatusActive, true)
	sysAdminID := seedHarnessUserWithMFA(t, h, "wire-admin@example.org", domain.RoleSystemAdmin, domain.AccountStatusActive, true)
	scientistID := seedHarnessUserWithMFA(t, h, "wire-sci@example.org", domain.RoleScientist, domain.AccountStatusActive, false)
	restrictedID := seedHarnessUserWithMFA(t, h, "wire-restricted@example.org", domain.RolePlayer, domain.AccountStatusRestricted, false)

	restrictedSessID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7 session: %v", err)
	}
	familyID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7 family: %v", err)
	}
	hash := make([]byte, 48)
	copy(hash, restrictedSessID.String())
	if sessErr := h.Store.CreateSession(ctx, nil, repository.StoredSession{
		ID:               restrictedSessID,
		UserID:           restrictedID,
		TokenFamilyID:    familyID,
		RefreshTokenHash: hash,
		Scope:            domain.SessionScopePrivacyOnly,
		LastPresenceAt:   now,
		ExpiresAt:        now.Add(time.Hour),
		CreatedAt:        now,
	}); sessErr != nil {
		t.Fatalf("CreateSession: %v", sessErr)
	}

	activeGroupID := seedHarnessGroup(t, h, gmID, playerID, domain.GroupStatusActive)
	archivedGroupID := seedHarnessGroup(t, h, gmID, playerID, domain.GroupStatusArchived)

	// Verify all 25 proto AuthorizationAction enum values translate cleanly without Unrecognized errors.
	for i := int32(1); i <= 25; i++ {
		act := useradminv1.AuthorizationAction(i)
		_, rpcErr := authzClient.AuthorizeAction(ctx, &useradminv1.AuthorizeActionRequest{
			Actor:  &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: playerID.String()}},
			Action: act,
		})
		if rpcErr != nil {
			t.Fatalf("AuthorizeAction(%s) RPC error: %v", act, rpcErr)
		}
	}

	// Verify GM transfer reversal returns resolved_group_status = ARCHIVED when Group ended.
	revResp, err := authzClient.AuthorizeAction(ctx, &useradminv1.AuthorizeActionRequest{
		Actor:   &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: gmID.String()}, MfaVerified: true},
		Action:  useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHARACTER_TRANSFER_REVERT,
		GroupId: &commonv1.Uuid{Value: archivedGroupID.String()},
	})
	if err != nil {
		t.Fatalf("AuthorizeAction(CHARACTER_TRANSFER_REVERT) error: %v", err)
	}
	if revResp.GetAllowed() || revResp.GetResolvedGroupStatus() != useradminv1.GroupStatus_GROUP_STATUS_ARCHIVED {
		t.Fatalf("unexpected archived revert response: %+v", revResp)
	}

	// Verify RESTRICTED + PRIVACY_ONLY permits GDPR_SELF_SERVICE and denies PORTAL_VIEW_STATUS.
	gdprAllow, err := authzClient.AuthorizeAction(ctx, &useradminv1.AuthorizeActionRequest{
		Actor: &commonv1.ActorContext{
			UserId:    &commonv1.Uuid{Value: restrictedID.String()},
			SessionId: &commonv1.Uuid{Value: restrictedSessID.String()},
		},
		Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_GDPR_SELF_SERVICE,
	})
	if err != nil || !gdprAllow.GetAllowed() {
		t.Fatalf("RESTRICTED GDPR_SELF_SERVICE = (%+v, %v), want allowed", gdprAllow, err)
	}
	portalDeny, err := authzClient.AuthorizeAction(ctx, &useradminv1.AuthorizeActionRequest{
		Actor: &commonv1.ActorContext{
			UserId:    &commonv1.Uuid{Value: restrictedID.String()},
			SessionId: &commonv1.Uuid{Value: restrictedSessID.String()},
		},
		Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_PORTAL_VIEW_STATUS,
	})
	if err != nil || portalDeny.GetAllowed() {
		t.Fatalf("RESTRICTED PORTAL_VIEW_STATUS = (%+v, %v), want denied", portalDeny, err)
	}

	// Verify SYSTEM_ADMIN Tier H fresh step-up and BOOTSTRAP_ONBOARDING_ONLY wire blocking.
	tierHResp, err := authzClient.AuthorizeAction(ctx, &useradminv1.AuthorizeActionRequest{
		Actor: &commonv1.ActorContext{
			UserId:        &commonv1.Uuid{Value: sysAdminID.String()},
			MfaVerified:   true,
			MfaVerifiedAt: timestamppb.New(mfaAt),
		},
		Action:                       useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SYSADMIN_EXECUTE_HIGH_IMPACT,
		RequireMfa:                   true,
		RequireFreshMfaStepUpSeconds: 300,
	})
	if err != nil || !tierHResp.GetAllowed() || tierHResp.GetServiceVersion() != "0.1.0-test" {
		t.Fatalf("Tier H response = (%+v, %v), want allowed", tierHResp, err)
	}

	onboardDeny, err := authzClient.AuthorizeAction(ctx, &useradminv1.AuthorizeActionRequest{
		Actor: &commonv1.ActorContext{
			UserId:                  &commonv1.Uuid{Value: playerID.String()},
			BootstrapOnboardingOnly: true,
		},
		Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_PORTAL_VIEW_STATUS,
	})
	if err != nil || onboardDeny.GetAllowed() || onboardDeny.GetDenialCode() != "ONBOARDING_REQUIRED" {
		t.Fatalf("onboarding deny = (%+v, %v), want ONBOARDING_REQUIRED", onboardDeny, err)
	}

	// Verify wire validation errors for AuthorizeAction.
	for _, tc := range []struct {
		name     string
		req      *useradminv1.AuthorizeActionRequest
		wantCode codes.Code
	}{
		{name: "missing actor", req: &useradminv1.AuthorizeActionRequest{Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_PORTAL_VIEW_STATUS}, wantCode: codes.Unauthenticated},
		{name: "unspecified action", req: &useradminv1.AuthorizeActionRequest{Actor: &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: playerID.String()}}}, wantCode: codes.InvalidArgument},
		{name: "negative step-up seconds", req: &useradminv1.AuthorizeActionRequest{Actor: &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: playerID.String()}}, Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_PORTAL_VIEW_STATUS, RequireFreshMfaStepUpSeconds: -1}, wantCode: codes.InvalidArgument},
		{name: "invalid group_id", req: &useradminv1.AuthorizeActionRequest{Actor: &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: playerID.String()}}, Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SHEET_READ_CHARACTER, GroupId: &commonv1.Uuid{Value: "bad"}}, wantCode: codes.InvalidArgument},
	} {
		_, rpcErr := authzClient.AuthorizeAction(ctx, tc.req)
		if status.Code(rpcErr) != tc.wantCode {
			t.Fatalf("%s: status = %s, want %s", tc.name, status.Code(rpcErr), tc.wantCode)
		}
	}

	// 3. Verify AuthorizeSimulationStart structural rejections & Concept §2.10 round-trips.
	maleID, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID(male): %v", err)
	}
	femaleID, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID(female): %v", err)
	}

	for _, tc := range []struct {
		name     string
		req      *useradminv1.AuthorizeSimulationStartRequest
		wantCode codes.Code
	}{
		{
			name: "missing male_character_id",
			req: &useradminv1.AuthorizeSimulationStartRequest{
				Actor:             &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: playerID.String()}},
				Scope:             commonv1.SimulationScope_SIMULATION_SCOPE_PLAYER_STANDALONE,
				FemaleCharacterId: &commonv1.Uuid{Value: femaleID.String()},
			},
			wantCode: codes.InvalidArgument,
		},
		{
			name: "nil female_character_id",
			req: &useradminv1.AuthorizeSimulationStartRequest{
				Actor:             &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: playerID.String()}},
				Scope:             commonv1.SimulationScope_SIMULATION_SCOPE_PLAYER_STANDALONE,
				MaleCharacterId:   &commonv1.Uuid{Value: maleID.String()},
				FemaleCharacterId: &commonv1.Uuid{Value: "00000000-0000-0000-0000-000000000000"},
			},
			wantCode: codes.InvalidArgument,
		},
		{
			name: "identical male and female character UUIDs",
			req: &useradminv1.AuthorizeSimulationStartRequest{
				Actor:             &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: playerID.String()}},
				Scope:             commonv1.SimulationScope_SIMULATION_SCOPE_PLAYER_STANDALONE,
				MaleCharacterId:   &commonv1.Uuid{Value: maleID.String()},
				FemaleCharacterId: &commonv1.Uuid{Value: maleID.String()},
			},
			wantCode: codes.InvalidArgument,
		},
		{
			name: "GROUP scope without group_id",
			req: &useradminv1.AuthorizeSimulationStartRequest{
				Actor:             &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: gmID.String()}},
				Scope:             commonv1.SimulationScope_SIMULATION_SCOPE_GROUP,
				MaleCharacterId:   &commonv1.Uuid{Value: maleID.String()},
				FemaleCharacterId: &commonv1.Uuid{Value: femaleID.String()},
			},
			wantCode: codes.InvalidArgument,
		},
		{
			name: "PLAYER_STANDALONE with group_id forbidden",
			req: &useradminv1.AuthorizeSimulationStartRequest{
				Actor:             &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: playerID.String()}},
				Scope:             commonv1.SimulationScope_SIMULATION_SCOPE_PLAYER_STANDALONE,
				GroupId:           &commonv1.Uuid{Value: activeGroupID.String()},
				MaleCharacterId:   &commonv1.Uuid{Value: maleID.String()},
				FemaleCharacterId: &commonv1.Uuid{Value: femaleID.String()},
			},
			wantCode: codes.InvalidArgument,
		},
	} {
		_, rpcErr := authzClient.AuthorizeSimulationStart(ctx, tc.req)
		if status.Code(rpcErr) != tc.wantCode {
			t.Fatalf("AuthorizeSimulationStart(%s) status = %s, want %s (%v)", tc.name, status.Code(rpcErr), tc.wantCode, rpcErr)
		}
	}

	simGMResp, err := authzClient.AuthorizeSimulationStart(ctx, &useradminv1.AuthorizeSimulationStartRequest{
		Actor:             &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: gmID.String()}},
		Scope:             commonv1.SimulationScope_SIMULATION_SCOPE_GROUP,
		GroupId:           &commonv1.Uuid{Value: activeGroupID.String()},
		MaleCharacterId:   &commonv1.Uuid{Value: maleID.String()},
		FemaleCharacterId: &commonv1.Uuid{Value: femaleID.String()},
	})
	if err != nil || !simGMResp.GetAllowed() {
		t.Fatalf("AuthorizeSimulationStart(GROUP GM) = (%+v, %v), want allowed", simGMResp, err)
	}

	simSciResp, err := authzClient.AuthorizeSimulationStart(ctx, &useradminv1.AuthorizeSimulationStartRequest{
		Actor:             &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: scientistID.String()}},
		Scope:             commonv1.SimulationScope_SIMULATION_SCOPE_PLAYER_STANDALONE,
		MaleCharacterId:   &commonv1.Uuid{Value: maleID.String()},
		FemaleCharacterId: &commonv1.Uuid{Value: femaleID.String()},
	})
	if err != nil || simSciResp.GetAllowed() || simSciResp.GetDenialCode() != "SCIENTIST_SIMULATION_FORBIDDEN" {
		t.Fatalf("AuthorizeSimulationStart(SCIENTIST) = (%+v, %v), want denied", simSciResp, err)
	}
}

func TestNewAuthorizationHandlerValidationAndStandaloneRegistration(t *testing.T) {
	t.Parallel()

	if _, err := transport.NewAuthorizationHandler(nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewAuthorizationHandler(nil) err = %v, want ErrInvalidArgument", err)
	}

	h := testkit.NewHarness(t, "", nil)
	authzH, err := transport.NewAuthorizationHandler(h.AuthorizationService)
	if err != nil {
		t.Fatalf("NewAuthorizationHandler: %v", err)
	}
	conn := startLoopbackTestGRPCConn(t, h, transport.WithAuthorizationService(authzH))
	hc, err := healthpb.NewHealthClient(conn).Check(context.Background(), &healthpb.HealthCheckRequest{
		Service: useradminv1.AuthorizationService_ServiceDesc.ServiceName,
	})
	if err != nil || hc.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		t.Fatalf("standalone Health.Check = (%v, %v), want SERVING", hc, err)
	}
}
