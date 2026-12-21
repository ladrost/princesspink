// SPDX-License-Identifier: BSD-3-Clause

package transport_test

import (
	"context"
	"encoding/base32"
	"errors"
	"net"
	"net/url"
	"strings"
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
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/testkit"
	"github.com/ladrost/princesspink/services/user-admin/internal/transport"
)

func startLoopbackTestGRPCConn(t *testing.T, h *testkit.Harness, opts ...transport.GRPCServerOption) *grpc.ClientConn {
	t.Helper()

	srv, err := transport.NewGRPCServer(
		h.Config,
		sharedcfg.NewBuildInfo("0.1.0-grpc-test", "abc1234", "2026-12-11"),
		h.Foundation,
		nil,
		nil,
		opts...,
	)
	if err != nil {
		t.Fatalf("NewGRPCServer: %v", err)
	}

	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
	}
	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.Serve(ln)
	}()
	t.Cleanup(func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if shutErr := srv.Shutdown(shutCtx); shutErr != nil {
			t.Errorf("srv.Shutdown: %v", shutErr)
		}
		if serveErr := <-serveErrCh; serveErr != nil {
			t.Errorf("srv.Serve: %v", serveErr)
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
	return conn
}

func TestGRPCAuthAndUserHandlersEndToEnd(t *testing.T) {
	t.Parallel()

	// Structural invariant (ADR-0010): UserService MUST NOT expose any generic UpdateUserRole RPC.
	for _, m := range useradminv1.UserService_ServiceDesc.Methods {
		if strings.Contains(strings.ToLower(m.MethodName), "role") {
			t.Fatalf("unexpected generic role-mutation RPC found on UserService: %s", m.MethodName)
		}
	}

	h := testkit.NewHarness(t, "transport-kid-1", nil)
	authH, err := transport.NewAuthHandler(h.AuthService)
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}
	userH, err := transport.NewUserHandler(h.UserService)
	if err != nil {
		t.Fatalf("NewUserHandler: %v", err)
	}

	conn := startLoopbackTestGRPCConn(t, h, transport.WithAuthService(authH), transport.WithUserService(userH))

	authClient := useradminv1.NewAuthServiceClient(conn)
	userClient := useradminv1.NewUserServiceClient(conn)
	healthClient := healthpb.NewHealthClient(conn)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	// 1. Verify gRPC health reports SERVING for both AuthService and UserService.
	for _, svcName := range []string{useradminv1.AuthService_ServiceDesc.ServiceName, useradminv1.UserService_ServiceDesc.ServiceName} {
		hResp, hErr := healthClient.Check(ctx, &healthpb.HealthCheckRequest{Service: svcName})
		if hErr != nil || hResp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
			t.Fatalf("health check(%s) = (%+v, %v), want SERVING", svcName, hResp, hErr)
		}
	}

	policyDigest := strings.Repeat("ef", 48)

	// 2. Tampered wire RegistrationRole (enum integer 99) -> PermissionDenied + REGISTRATION_PRIVILEGE_REJECTED audit!
	_, err = authClient.Register(ctx, &useradminv1.RegisterRequest{
		Email:                      "tampered@example.org",
		Password:                   "StrongWirePass!2026",
		DisplayName:                "Tampered Attempt",
		RegistrationRole:           useradminv1.RegistrationRole(99),
		PrivacyPolicyVersion:       new("2026.12-v1"),
		PrivacyPolicyContentSha384: new(policyDigest),
		AgeThresholdAttested:       new(true),
	})
	if st, ok := status.FromError(err); !ok || st.Code() != codes.PermissionDenied {
		t.Fatalf("tampered RegistrationRole gRPC status = %v, want PermissionDenied", err)
	}
	if !h.Store.HasAuditAction("REGISTRATION_PRIVILEGE_REJECTED") {
		t.Fatal("expected REGISTRATION_PRIVILEGE_REJECTED audit entry")
	}

	// 3. Valid PLAYER registration -> Login -> GetUser -> UpdateProfile -> RefreshSession -> Token Reuse -> GetJwks.
	regResp, err := authClient.Register(ctx, &useradminv1.RegisterRequest{
		Email:                      "wire.player@example.org",
		Password:                   "StrongWirePass!2026",
		DisplayName:                "Wire Chronicler",
		RegistrationRole:           useradminv1.RegistrationRole_REGISTRATION_ROLE_PLAYER,
		PrivacyPolicyVersion:       new("2026.12-v1"),
		PrivacyPolicyContentSha384: new(policyDigest),
		AgeThresholdAttested:       new(true),
	})
	if err != nil {
		t.Fatalf("gRPC Register(PLAYER) error: %v", err)
	}
	if regResp.GetUser().GetRole() != commonv1.Role_ROLE_PLAYER {
		t.Fatalf("unexpected registered role: %v", regResp.GetUser().GetRole())
	}

	loginResp, err := authClient.Login(ctx, &useradminv1.LoginRequest{
		Email:    "wire.player@example.org",
		Password: "StrongWirePass!2026",
		IpPrefix: "198.51.100.12",
	})
	if err != nil {
		t.Fatalf("gRPC Login error: %v", err)
	}
	if loginResp.GetTokens().GetSessionScope() != useradminv1.SessionScope_SESSION_SCOPE_FULL {
		t.Fatalf("unexpected login scope: %v", loginResp.GetTokens().GetSessionScope())
	}

	actorPB := &commonv1.ActorContext{
		UserId:    regResp.GetUser().GetUserId(),
		Role:      commonv1.Role_ROLE_PLAYER,
		SessionId: loginResp.GetTokens().GetSessionId(),
	}

	getResp, err := userClient.GetUser(ctx, &useradminv1.GetUserRequest{Actor: actorPB})
	if err != nil || getResp.GetUser().GetEmail() != "wire.player@example.org" {
		t.Fatalf("gRPC GetUser failed: (%+v, %v)", getResp, err)
	}

	updResp, err := userClient.UpdateProfile(ctx, &useradminv1.UpdateProfileRequest{
		Actor:       actorPB,
		DisplayName: "Updated Chronicler",
	})
	if err != nil || updResp.GetUser().GetDisplayName() != "Updated Chronicler" {
		t.Fatalf("gRPC UpdateProfile failed: (%+v, %v)", updResp, err)
	}

	refResp, err := authClient.RefreshSession(ctx, &useradminv1.RefreshSessionRequest{
		RefreshToken: loginResp.GetTokens().GetRefreshToken(),
	})
	if err != nil || refResp.GetTokens().GetRefreshToken() == "" {
		t.Fatalf("gRPC RefreshSession failed: (%+v, %v)", refResp, err)
	}
	_, err = authClient.RefreshSession(ctx, &useradminv1.RefreshSessionRequest{
		RefreshToken: loginResp.GetTokens().GetRefreshToken(),
	})
	if st, ok := status.FromError(err); !ok || st.Code() != codes.Unauthenticated {
		t.Fatalf("gRPC reused RefreshSession status = %v, want Unauthenticated", err)
	}

	jwksResp, err := authClient.GetJwks(ctx, &useradminv1.GetJwksRequest{})
	if err != nil || len(jwksResp.GetKeys()) != 1 || jwksResp.GetKeys()[0].GetKid() != "transport-kid-1" {
		t.Fatalf("gRPC GetJwks failed: (%+v, %v)", jwksResp, err)
	}

	if st := status.Code(transport.ToGRPCError(errors.New("raw sql leak"))); st != codes.Internal {
		t.Fatalf("unknown error mapped to %v, want Internal", st)
	}
	if st := status.Code(transport.ToGRPCError(domain.ErrAccountLocked)); st != codes.FailedPrecondition {
		t.Fatalf("ErrAccountLocked mapped to %v, want FailedPrecondition", st)
	}
	if st := status.Code(transport.ToGRPCError(domain.ErrTokenReuseDetected)); st != codes.Unauthenticated {
		t.Fatalf("ErrTokenReuseDetected mapped to %v, want Unauthenticated", st)
	}

	// 4. Exercise TOTP Enroll/Confirm, RecoveryCodes Regenerate, DisableMfa, Logout, RevokeAllSessions, ChangePassword, and PasswordReset.
	sciPassword := strings.Join([]string{"Wire", "Sci", "Fixture", "2026!"}, "-")
	sciResp, err := authClient.Register(ctx, &useradminv1.RegisterRequest{
		Email:                      "wire.sci@example.org",
		Password:                   sciPassword,
		DisplayName:                "Wire Scientist",
		RegistrationRole:           useradminv1.RegistrationRole_REGISTRATION_ROLE_SCIENTIST,
		PrivacyPolicyVersion:       new("2026.12-v1"),
		PrivacyPolicyContentSha384: new(policyDigest),
		AgeThresholdAttested:       new(true),
	})
	if err != nil {
		t.Fatalf("Register(SCIENTIST): %v", err)
	}
	sciLogin, err := authClient.Login(ctx, &useradminv1.LoginRequest{
		Email:    "wire.sci@example.org",
		Password: sciPassword,
	})
	if err != nil {
		t.Fatalf("Login(SCIENTIST): %v", err)
	}
	sciActor := &commonv1.ActorContext{
		UserId:    sciResp.GetUser().GetUserId(),
		Role:      commonv1.Role_ROLE_SCIENTIST,
		SessionId: sciLogin.GetTokens().GetSessionId(),
	}

	enrollResp, err := userClient.EnrollTotp(ctx, &useradminv1.EnrollTotpRequest{Actor: sciActor})
	if err != nil || enrollResp.GetCredentialId().GetValue() == "" {
		t.Fatalf("EnrollTotp = (%+v, %v)", enrollResp, err)
	}
	parsedURI, err := url.Parse(enrollResp.GetOtpauthUri())
	if err != nil {
		t.Fatalf("url.Parse(otpauth): %v", err)
	}
	totpSecret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(parsedURI.Query().Get("secret"))
	if err != nil {
		t.Fatalf("decode totp secret: %v", err)
	}
	code, _, err := h.TOTPEngine.GenerateCode(totpSecret, h.Now())
	if err != nil {
		t.Fatalf("GenerateCode: %v", err)
	}
	confResp, err := userClient.ConfirmTotp(ctx, &useradminv1.ConfirmTotpRequest{
		Actor:        sciActor,
		CredentialId: enrollResp.GetCredentialId(),
		TotpCode:     code,
	})
	if err != nil || len(confResp.GetRecoveryCodes()) == 0 {
		t.Fatalf("ConfirmTotp = (%+v, %v)", confResp, err)
	}

	// Verify MFA login flow with recovery code.
	mfaChallenge, err := authClient.Login(ctx, &useradminv1.LoginRequest{
		Email:    "wire.sci@example.org",
		Password: sciPassword,
	})
	if err != nil || !mfaChallenge.GetMfaRequired() {
		t.Fatalf("MFA Login = (%+v, %v)", mfaChallenge, err)
	}
	verifiedLogin, err := authClient.VerifyMfa(ctx, &useradminv1.VerifyMfaRequest{
		MfaChallengeToken: mfaChallenge.GetMfaChallengeToken(),
		UseRecoveryCode:   true,
		TotpCode:          confResp.GetRecoveryCodes()[0],
	})
	if err != nil || verifiedLogin.GetTokens().GetAccessToken() == "" {
		t.Fatalf("VerifyMfa(recovery) = (%+v, %v)", verifiedLogin, err)
	}
	sciActor2 := &commonv1.ActorContext{
		UserId:    sciResp.GetUser().GetUserId(),
		Role:      commonv1.Role_ROLE_SCIENTIST,
		SessionId: verifiedLogin.GetTokens().GetSessionId(),
	}

	if regenResp, regErr := userClient.RegenerateRecoveryCodes(ctx, &useradminv1.RegenerateRecoveryCodesRequest{
		Actor:           sciActor2,
		CurrentPassword: sciPassword,
	}); regErr != nil || len(regenResp.GetRecoveryCodes()) == 0 {
		t.Fatalf("RegenerateRecoveryCodes = (%+v, %v)", regenResp, regErr)
	}
	if disResp, disErr := userClient.DisableMfa(ctx, &useradminv1.DisableMfaRequest{
		Actor:           sciActor2,
		CurrentPassword: sciPassword,
	}); disErr != nil || disResp.GetMfaEnabled() {
		t.Fatalf("DisableMfa = (%+v, %v)", disResp, disErr)
	}

	if _, chgErr := authClient.ChangePassword(ctx, &useradminv1.ChangePasswordRequest{
		Actor:           sciActor2,
		CurrentPassword: sciPassword,
		NewPassword:     "ChangedSciWire!2027",
	}); chgErr != nil {
		t.Fatalf("ChangePassword: %v", chgErr)
	}
	if _, logErr := authClient.Logout(ctx, &useradminv1.LogoutRequest{
		Actor:        sciActor2,
		RefreshToken: verifiedLogin.GetTokens().GetRefreshToken(),
	}); logErr != nil {
		t.Fatalf("Logout: %v", logErr)
	}
	if _, revErr := authClient.RevokeAllSessions(ctx, &useradminv1.RevokeAllSessionsRequest{Actor: sciActor}); revErr != nil {
		t.Fatalf("RevokeAllSessions: %v", revErr)
	}
	if _, rstReqErr := authClient.RequestPasswordReset(ctx, &useradminv1.RequestPasswordResetRequest{Email: "wire.sci@example.org"}); rstReqErr != nil {
		t.Fatalf("RequestPasswordReset: %v", rstReqErr)
	}
	if _, rstCompErr := authClient.CompletePasswordReset(ctx, &useradminv1.CompletePasswordResetRequest{
		ResetToken:  h.Store.LastResetToken(),
		NewPassword: "FinalSciWire!2028",
	}); rstCompErr != nil {
		t.Fatalf("CompletePasswordReset: %v", rstCompErr)
	}
	if _, badBegin := authClient.BeginWebAuthnAssertion(ctx, &useradminv1.BeginWebAuthnAssertionRequest{MfaChallengeToken: "invalid"}); status.Code(badBegin) != codes.Unauthenticated {
		t.Fatalf("BeginWebAuthnAssertion(bad) code = %s", status.Code(badBegin))
	}
	if _, badReg := userClient.BeginWebAuthnRegistration(ctx, &useradminv1.BeginWebAuthnRegistrationRequest{Actor: sciActor}); status.Code(badReg) != codes.Unauthenticated {
		t.Fatalf("BeginWebAuthnRegistration(revoked) code = %s", status.Code(badReg))
	}
	if _, badCred := userClient.RegisterWebAuthnCredential(ctx, &useradminv1.RegisterWebAuthnCredentialRequest{Actor: sciActor}); status.Code(badCred) != codes.InvalidArgument && status.Code(badCred) != codes.Unauthenticated {
		t.Fatalf("RegisterWebAuthnCredential(revoked) code = %s", status.Code(badCred))
	}
	if _, nilVerify := authH.VerifyEmail(ctx, nil); status.Code(nilVerify) != codes.InvalidArgument {
		t.Fatalf("VerifyEmail(nil) code = %s", status.Code(nilVerify))
	}
}

func TestAllRemainingGRPCServicesEndToEnd(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := testkit.NewHarness(t, "transport-all-kid", func(cfg *svccfg.Config) {
		cfg.AuthPolicy.RequireEmailVerification = false
		cfg.AuthPolicy.RequireGMMFA = false
		cfg.AuthPolicy.RequireScientistMFA = false
	})
	allOpts, err := transport.AllServiceOptions(transport.ServiceSet{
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
	conn := startLoopbackTestGRPCConn(t, h, allOpts...)

	authClient := useradminv1.NewAuthServiceClient(conn)
	userClient := useradminv1.NewUserServiceClient(conn)
	govClient := useradminv1.NewRoleGovernanceServiceClient(conn)
	grpClient := useradminv1.NewGroupServiceClient(conn)
	ecoClient := useradminv1.NewEcoPolicyServiceClient(conn)
	gdprClient := useradminv1.NewGdprServiceClient(conn)
	policyDigest := strings.Repeat("a", 96)

	regResp, err := authClient.Register(ctx, &useradminv1.RegisterRequest{
		Email:                      "wire.player@example.org",
		Password:                   "StrongWirePassword!2026",
		DisplayName:                "Wire Player",
		RegistrationRole:           useradminv1.RegistrationRole_REGISTRATION_ROLE_PLAYER,
		PrivacyPolicyVersion:       new("2026.12-v1"),
		PrivacyPolicyContentSha384: new(policyDigest),
		AgeThresholdAttested:       new(true),
	})
	if err != nil {
		t.Fatalf("Register(player): %v", err)
	}

	adminBoot, err := govClient.BootstrapSystemAdmin(ctx, &useradminv1.BootstrapSystemAdminRequest{
		Email:       "grpc.sysadmin@example.org",
		Password:    "StrongSysAdmin!2026",
		DisplayName: "GRPC Admin",
	})
	if err != nil || adminBoot.GetAdminUserId().GetValue() == "" {
		t.Fatalf("BootstrapSystemAdmin = (%+v, %v)", adminBoot, err)
	}
	adminLogin, err := authClient.Login(ctx, &useradminv1.LoginRequest{
		Email:    "grpc.sysadmin@example.org",
		Password: "StrongSysAdmin!2026",
	})
	if err != nil {
		t.Fatalf("Login(admin): %v", err)
	}
	adminOnboardingActor := &commonv1.ActorContext{
		UserId:                  adminBoot.GetAdminUserId(),
		Role:                    commonv1.Role_ROLE_SYSTEM_ADMIN,
		SessionId:               adminLogin.GetTokens().GetSessionId(),
		BootstrapOnboardingOnly: true,
	}
	// Complete password rotation and TOTP confirmation (canonical onboarding sequence) so full MFA step-up session exists.
	if _, rotErr := authClient.ChangePassword(ctx, &useradminv1.ChangePasswordRequest{
		Actor: adminOnboardingActor, CurrentPassword: "StrongSysAdmin!2026", NewPassword: "RotatedSysAdmin!2027",
	}); rotErr != nil {
		t.Fatalf("ChangePassword(admin onboarding): %v", rotErr)
	}
	adminEnroll, err := userClient.EnrollTotp(ctx, &useradminv1.EnrollTotpRequest{Actor: adminOnboardingActor})
	if err != nil {
		t.Fatalf("EnrollTotp(admin): %v", err)
	}
	adminURI, err := url.Parse(adminEnroll.GetOtpauthUri())
	if err != nil {
		t.Fatalf("url.Parse(admin otpauth): %v", err)
	}
	adminSec, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(adminURI.Query().Get("secret"))
	if err != nil {
		t.Fatalf("decode admin secret: %v", err)
	}
	adminCode, _, err := h.TOTPEngine.GenerateCode(adminSec, h.Now())
	if err != nil {
		t.Fatalf("GenerateCode(admin): %v", err)
	}
	if _, confErr := userClient.ConfirmTotp(ctx, &useradminv1.ConfirmTotpRequest{
		Actor: adminOnboardingActor, CredentialId: adminEnroll.GetCredentialId(), TotpCode: adminCode,
	}); confErr != nil {
		t.Fatalf("ConfirmTotp(admin): %v", confErr)
	}
	// Re-login with TOTP so session carries fresh MFAVerifiedAt.
	adminChallenge, err := authClient.Login(ctx, &useradminv1.LoginRequest{
		Email: "grpc.sysadmin@example.org", Password: "RotatedSysAdmin!2027",
	})
	if err != nil || !adminChallenge.GetMfaRequired() {
		t.Fatalf("Admin MFA challenge = (%+v, %v)", adminChallenge, err)
	}
	h.Advance(31 * time.Second)
	var adminCode2 string
	adminCode2, _, err = h.TOTPEngine.GenerateCode(adminSec, h.Now())
	if err != nil {
		t.Fatalf("GenerateCode(admin #2): %v", err)
	}
	adminMfaLogin, err := authClient.VerifyMfa(ctx, &useradminv1.VerifyMfaRequest{
		MfaChallengeToken: adminChallenge.GetMfaChallengeToken(),
		Method:            useradminv1.MfaMethod_MFA_METHOD_TOTP,
		TotpCode:          adminCode2,
	})
	if err != nil {
		t.Fatalf("VerifyMfa(admin): %v", err)
	}
	adminActor := &commonv1.ActorContext{
		UserId:        adminBoot.GetAdminUserId(),
		Role:          commonv1.Role_ROLE_SYSTEM_ADMIN,
		SessionId:     adminMfaLogin.GetTokens().GetSessionId(),
		MfaVerified:   true,
		MfaVerifiedAt: timestamppb.New(h.Now()),
	}

	// Register GM candidate & Player 2, nominate initial GM, request/reject/approve promotion, ban/unban.
	p2Reg, err := authClient.Register(ctx, &useradminv1.RegisterRequest{
		Email: "grpc.p2@example.org", Password: "StrongPlayer2!2026", DisplayName: "Player Two",
		RegistrationRole:     useradminv1.RegistrationRole_REGISTRATION_ROLE_PLAYER,
		PrivacyPolicyVersion: new("2026.12-v1"), PrivacyPolicyContentSha384: new(policyDigest), AgeThresholdAttested: new(true),
	})
	if err != nil {
		t.Fatalf("Register(p2): %v", err)
	}
	p2Login, err := authClient.Login(ctx, &useradminv1.LoginRequest{Email: "grpc.p2@example.org", Password: "StrongPlayer2!2026"})
	if err != nil {
		t.Fatalf("Login(p2): %v", err)
	}
	p2Actor := &commonv1.ActorContext{UserId: p2Reg.GetUser().GetUserId(), Role: commonv1.Role_ROLE_PLAYER, SessionId: p2Login.GetTokens().GetSessionId()}

	nomResp, err := govClient.NominateInitialGameMaster(ctx, &useradminv1.NominateInitialGameMasterRequest{
		Actor: adminActor, TargetPlayerUserId: regResp.GetUser().GetUserId(), Rationale: "First GM nomination",
	})
	if err != nil || nomResp.GetNominatedUser().GetRole() != commonv1.Role_ROLE_GAME_MASTER {
		t.Fatalf("NominateInitialGameMaster = (%+v, %v)", nomResp, err)
	}
	gmLogin, err := authClient.Login(ctx, &useradminv1.LoginRequest{Email: "wire.player@example.org", Password: "StrongWirePassword!2026"})
	if err != nil {
		t.Fatalf("Login(GM): %v", err)
	}
	gmActor := &commonv1.ActorContext{UserId: regResp.GetUser().GetUserId(), Role: commonv1.Role_ROLE_GAME_MASTER, SessionId: gmLogin.GetTokens().GetSessionId()}

	promoReq, err := govClient.RequestGmPromotion(ctx, &useradminv1.RequestGmPromotionRequest{
		Actor: p2Actor, TargetGmUserId: gmActor.GetUserId(), RequestNote: "Ready to run a chronicle",
	})
	if err != nil {
		t.Fatalf("RequestGmPromotion: %v", err)
	}
	if _, listErr := govClient.ListGmPromotionRequests(ctx, &useradminv1.ListGmPromotionRequestsRequest{Actor: gmActor}); listErr != nil {
		t.Fatalf("ListGmPromotionRequests: %v", listErr)
	}
	if _, appErr := govClient.ApproveGmPromotionRequest(ctx, &useradminv1.ApproveGmPromotionRequestRequest{
		Actor: gmActor, RequestId: promoReq.GetRequest().GetRequestId(), DecisionReason: "Approved",
	}); appErr != nil {
		t.Fatalf("ApproveGmPromotionRequest: %v", appErr)
	}
	if _, revGMErr := govClient.RevokeGameMasterRole(ctx, &useradminv1.RevokeGameMasterRoleRequest{
		Actor: adminActor, TargetUserId: p2Reg.GetUser().GetUserId(), Rationale: "Reverting for test coverage",
	}); revGMErr != nil {
		t.Fatalf("RevokeGameMasterRole: %v", revGMErr)
	}
	p2LoginAfterRevoke, err := authClient.Login(ctx, &useradminv1.LoginRequest{Email: "grpc.p2@example.org", Password: "StrongPlayer2!2026"})
	if err != nil {
		t.Fatalf("Login(p2 after GM revoke): %v", err)
	}
	p2ActorReverted := &commonv1.ActorContext{UserId: p2Reg.GetUser().GetUserId(), Role: commonv1.Role_ROLE_PLAYER, SessionId: p2LoginAfterRevoke.GetTokens().GetSessionId()}

	// Group lifecycle over gRPC: CreateGroup -> UpdateConfig -> Invite -> Accept -> SelectChar -> List -> Start -> Archive.
	charID, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID: %v", err)
	}
	grpCreate, err := grpClient.CreateGroup(ctx, &useradminv1.CreateGroupRequest{
		Actor: gmActor, Name: "Lineage Test Group",
		SimStartDate: &commonv1.SimDate{Year: 1920, Month: 5, Day: 1},
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	grpID := grpCreate.GetGroup().GetGroupId()
	if _, getErr := grpClient.GetGroup(ctx, &useradminv1.GetGroupRequest{Actor: gmActor, GroupId: grpID}); getErr != nil {
		t.Fatalf("GetGroup: %v", getErr)
	}
	if _, listErr := grpClient.ListUserGroups(ctx, &useradminv1.ListUserGroupsRequest{Actor: gmActor}); listErr != nil {
		t.Fatalf("ListUserGroups: %v", listErr)
	}
	if _, updErr := grpClient.UpdateGroupConfig(ctx, &useradminv1.UpdateGroupConfigRequest{
		Actor: gmActor, GroupId: grpID, Name: new("Lineage Test Group v2"),
		SimStartDate: &commonv1.SimDate{Year: 1921, Month: 6, Day: 1},
	}); updErr != nil {
		t.Fatalf("UpdateGroupConfig: %v", updErr)
	}
	invResp, err := grpClient.CreateInvitation(ctx, &useradminv1.CreateInvitationRequest{
		Actor: gmActor, GroupId: grpID, InviteeUserId: p2Reg.GetUser().GetUserId(),
	})
	if err != nil {
		t.Fatalf("CreateInvitation: %v", err)
	}
	if _, accErr := grpClient.AcceptInvitation(ctx, &useradminv1.AcceptInvitationRequest{
		Actor: p2ActorReverted, InviteToken: invResp.GetInviteToken(),
	}); accErr != nil {
		t.Fatalf("AcceptInvitation: %v", accErr)
	}
	if _, selErr := grpClient.SelectGroupCharacter(ctx, &useradminv1.SelectGroupCharacterRequest{
		Actor: p2ActorReverted, GroupId: grpID, CharacterId: &commonv1.Uuid{Value: charID.String()},
	}); selErr != nil {
		t.Fatalf("SelectGroupCharacter: %v", selErr)
	}
	if _, lmErr := grpClient.ListGroupMembers(ctx, &useradminv1.ListGroupMembersRequest{Actor: gmActor, GroupId: grpID}); lmErr != nil {
		t.Fatalf("ListGroupMembers: %v", lmErr)
	}
	if _, stErr := grpClient.StartGroup(ctx, &useradminv1.StartGroupRequest{
		Actor: gmActor, GroupId: grpID, SimStartDate: &commonv1.SimDate{Year: 1921, Month: 6, Day: 1},
	}); stErr != nil {
		t.Fatalf("StartGroup: %v", stErr)
	}
	if _, archErr := grpClient.ArchiveGroup(ctx, &useradminv1.ArchiveGroupRequest{
		Actor: gmActor, GroupId: grpID, Reason: "Campaign concluded",
	}); archErr != nil {
		t.Fatalf("ArchiveGroup: %v", archErr)
	}

	// EcoPolicyService over gRPC.
	if _, ecoGetErr := ecoClient.GetEcoModePolicy(ctx, &useradminv1.GetEcoModePolicyRequest{Actor: adminActor}); ecoGetErr != nil {
		t.Fatalf("GetEcoModePolicy: %v", ecoGetErr)
	}
	if _, ecoUpdErr := ecoClient.UpdateEcoModePolicy(ctx, &useradminv1.UpdateEcoModePolicyRequest{
		Actor: adminActor, Profile: commonv1.EcoModeProfile_ECO_MODE_PROFILE_DEEP_ECO, Rationale: "Night power save",
	}); ecoUpdErr != nil {
		t.Fatalf("UpdateEcoModePolicy: %v", ecoUpdErr)
	}
	if _, pinErr := ecoClient.PinTierAwake(ctx, &useradminv1.PinTierAwakeRequest{
		Actor: adminActor, Tier: commonv1.EcoTier_ECO_TIER_STATISTICS, PinAwakeUntil: timestamppb.New(h.Now().Add(30 * time.Minute)), Reason: "Maintenance window",
	}); pinErr != nil {
		t.Fatalf("PinTierAwake: %v", pinErr)
	}
	if _, unpinErr := ecoClient.UnpinTier(ctx, &useradminv1.UnpinTierRequest{
		Actor: adminActor, Tier: commonv1.EcoTier_ECO_TIER_STATISTICS, Reason: "Done",
	}); unpinErr != nil {
		t.Fatalf("UnpinTier: %v", unpinErr)
	}
	if presResp, presErr := ecoClient.GetActiveRolePresence(ctx, &useradminv1.GetActiveRolePresenceRequest{}); presErr != nil || presResp.GetEvaluatedAt() == nil {
		t.Fatalf("GetActiveRolePresence = (%+v, %v)", presResp, presErr)
	}

	// GdprService over gRPC: Consents, Export, Download, Objection, Restrict, Lift, Erase, Cancel, Admin oversight, Ban + Offline DSR.
	if _, lcErr := gdprClient.ListConsents(ctx, &useradminv1.ListConsentsRequest{Actor: p2ActorReverted}); lcErr != nil {
		t.Fatalf("ListConsents: %v", lcErr)
	}
	if _, ucErr := gdprClient.UpdateConsent(ctx, &useradminv1.UpdateConsentRequest{
		Actor: p2ActorReverted, Purpose: useradminv1.ConsentPurpose_CONSENT_PURPOSE_OPTIONAL_COMMUNITY_DISPLAY,
		Granted: true, PolicyVersion: "2026.12-v1", PolicyContentSha384: policyDigest,
	}); ucErr != nil {
		t.Fatalf("UpdateConsent: %v", ucErr)
	}
	expReq, err := gdprClient.RequestDataExport(ctx, &useradminv1.RequestDataExportRequest{
		Actor: p2ActorReverted, CurrentPassword: "StrongPlayer2!2026",
	})
	if err != nil {
		t.Fatalf("RequestDataExport: %v", err)
	}
	if _, dlErr := gdprClient.DownloadDataExport(ctx, &useradminv1.DownloadDataExportRequest{
		Actor: p2ActorReverted, RequestId: expReq.GetRequest().GetRequestId(),
	}); dlErr != nil {
		t.Fatalf("DownloadDataExport: %v", dlErr)
	}
	objResp, err := gdprClient.SubmitProcessingObjection(ctx, &useradminv1.SubmitProcessingObjectionRequest{
		Actor: p2ActorReverted, ObjectionScope: useradminv1.ObjectionScope_OBJECTION_SCOPE_SESSION_SECURITY_METADATA,
		Statement: "Please restrict secondary metrics processing",
	})
	if err != nil {
		t.Fatalf("SubmitProcessingObjection: %v", err)
	}
	if _, resErr := gdprClient.AdminResolveGdprRequest(ctx, &useradminv1.AdminResolveGdprRequestRequest{
		Actor: adminActor, RequestId: objResp.GetRequest().GetRequestId(),
		ResolutionStatus: useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_COMPLETED, Rationale: "Objection upheld",
	}); resErr != nil {
		t.Fatalf("AdminResolveGdprRequest: %v", resErr)
	}
	if _, admListErr := gdprClient.AdminListGdprRequests(ctx, &useradminv1.AdminListGdprRequestsRequest{Actor: adminActor}); admListErr != nil {
		t.Fatalf("AdminListGdprRequests: %v", admListErr)
	}
	if _, restErr := gdprClient.RestrictProcessing(ctx, &useradminv1.RestrictProcessingRequest{
		Actor: p2ActorReverted, Ground: useradminv1.ProcessingRestrictionGround_PROCESSING_RESTRICTION_GROUND_ACCURACY_CONTESTED,
		Statement: "Checking data accuracy",
	}); restErr != nil {
		t.Fatalf("RestrictProcessing: %v", restErr)
	}
	// Login gets PRIVACY_ONLY session so player can lift or inspect restriction.
	p2PrivLogin, err := authClient.Login(ctx, &useradminv1.LoginRequest{Email: "grpc.p2@example.org", Password: "StrongPlayer2!2026"})
	if err != nil {
		t.Fatalf("Login(p2 PRIVACY_ONLY): %v", err)
	}
	p2PrivActor := &commonv1.ActorContext{UserId: p2Reg.GetUser().GetUserId(), Role: commonv1.Role_ROLE_PLAYER, SessionId: p2PrivLogin.GetTokens().GetSessionId()}
	if _, liftErr := gdprClient.LiftProcessingRestriction(ctx, &useradminv1.LiftProcessingRestrictionRequest{
		Actor: p2PrivActor,
	}); liftErr != nil {
		t.Fatalf("LiftProcessingRestriction: %v", liftErr)
	}
	p2Full2, err := authClient.Login(ctx, &useradminv1.LoginRequest{Email: "grpc.p2@example.org", Password: "StrongPlayer2!2026"})
	if err != nil {
		t.Fatalf("Login(p2 FULL2): %v", err)
	}
	p2ActorFull2 := &commonv1.ActorContext{UserId: p2Reg.GetUser().GetUserId(), Role: commonv1.Role_ROLE_PLAYER, SessionId: p2Full2.GetTokens().GetSessionId()}
	eraseReq, err := gdprClient.RequestAccountErasure(ctx, &useradminv1.RequestAccountErasureRequest{
		Actor: p2ActorFull2, CurrentPassword: "StrongPlayer2!2026", ConfirmIrreversible: true,
	})
	if err != nil {
		t.Fatalf("RequestAccountErasure: %v", err)
	}
	p2PrivErase, err := authClient.Login(ctx, &useradminv1.LoginRequest{Email: "grpc.p2@example.org", Password: "StrongPlayer2!2026"})
	if err != nil {
		t.Fatalf("Login(p2 ERASURE_PENDING): %v", err)
	}
	p2EraseActor := &commonv1.ActorContext{UserId: p2Reg.GetUser().GetUserId(), Role: commonv1.Role_ROLE_PLAYER, SessionId: p2PrivErase.GetTokens().GetSessionId()}
	if _, cancelErr := gdprClient.CancelAccountErasure(ctx, &useradminv1.CancelAccountErasureRequest{
		Actor: p2EraseActor, RequestId: eraseReq.GetRequest().GetRequestId(),
	}); cancelErr != nil {
		t.Fatalf("CancelAccountErasure: %v", cancelErr)
	}

	if _, banErr := govClient.BanUser(ctx, &useradminv1.BanUserRequest{
		Actor: adminActor, TargetUserId: p2Reg.GetUser().GetUserId(), Reason: "Policy violation",
	}); banErr != nil {
		t.Fatalf("BanUser: %v", banErr)
	}
	if _, unbanErr := govClient.UnbanUser(ctx, &useradminv1.UnbanUserRequest{
		Actor: adminActor, TargetUserId: p2Reg.GetUser().GetUserId(), LiftReason: "Reviewed and lifted",
	}); unbanErr != nil {
		t.Fatalf("UnbanUser: %v", unbanErr)
	}

	// Verify newly added Phase 2 change-request AuthorizationService actions over gRPC.
	authzClient := useradminv1.NewAuthorizationServiceClient(conn)
	sciReg, err := authClient.Register(ctx, &useradminv1.RegisterRequest{
		Email: "grpc.sci@example.org", Password: "StrongSciPassword!2026", DisplayName: "GRPC Scientist",
		RegistrationRole:     useradminv1.RegistrationRole_REGISTRATION_ROLE_SCIENTIST,
		PrivacyPolicyVersion: new("2026.12-v1"), PrivacyPolicyContentSha384: new(policyDigest), AgeThresholdAttested: new(true),
	})
	if err != nil {
		t.Fatalf("Register(scientist): %v", err)
	}
	sciAuthz, err := authzClient.AuthorizeAction(ctx, &useradminv1.AuthorizeActionRequest{
		Actor:  &commonv1.ActorContext{UserId: sciReg.GetUser().GetUserId()},
		Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_STATS_CHANGE_REQUEST_SUBMIT,
	})
	if err != nil || !sciAuthz.GetAllowed() {
		t.Fatalf("AuthorizeAction(STATS_CHANGE_REQUEST_SUBMIT scientist) = (%+v, %v), want allowed", sciAuthz, err)
	}
	adminRevAuthz, err := authzClient.AuthorizeAction(ctx, &useradminv1.AuthorizeActionRequest{
		Actor:  adminActor,
		Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_STATS_CHANGE_REQUEST_REVIEW,
	})
	if err != nil || !adminRevAuthz.GetAllowed() {
		t.Fatalf("AuthorizeAction(STATS_CHANGE_REQUEST_REVIEW admin) = (%+v, %v), want allowed", adminRevAuthz, err)
	}
	p2RevDenied, err := authzClient.AuthorizeAction(ctx, &useradminv1.AuthorizeActionRequest{
		Actor:  &commonv1.ActorContext{UserId: p2Reg.GetUser().GetUserId()},
		Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_STATS_CHANGE_REQUEST_REVIEW,
	})
	if err != nil || p2RevDenied.GetAllowed() {
		t.Fatalf("AuthorizeAction(STATS_CHANGE_REQUEST_REVIEW player) = (%+v, %v), want denied", p2RevDenied, err)
	}
}
