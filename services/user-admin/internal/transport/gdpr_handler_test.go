// SPDX-License-Identifier: BSD-3-Clause

package transport_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
	"github.com/ladrost/princesspink/services/user-admin/internal/testkit"
	"github.com/ladrost/princesspink/services/user-admin/internal/transport"
)

func TestGRPCGdprAndEmailChangeEndToEnd(t *testing.T) {
	t.Parallel()

	h := testkit.NewHarness(t, "transport-gdpr-kid-1", func(cfg *svccfg.Config) {
		// Keep refresh token alive past the 72h export artifact TTL boundary.
		cfg.JWT.RefreshTokenTTL = 7 * 24 * time.Hour
	})
	conn, authClient, userClient, gdprClient, _ := dialLoopbackGdprClients(t, h)
	healthClient := healthpb.NewHealthClient(conn)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	// 1. Health check reports SERVING for GdprService.
	hResp, err := healthClient.Check(ctx, &healthpb.HealthCheckRequest{Service: useradminv1.GdprService_ServiceDesc.ServiceName})
	if err != nil || hResp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		t.Fatalf("health check(GdprService) = (%+v, %v), want SERVING", hResp, err)
	}

	// 2. Register and log in as PLAYER.
	policyDigest := strings.Repeat("77", 48)
	testSecret := strings.Join([]string{"GrpcGdpr", "StrongPass!2026"}, "")
	regResp, err := authClient.Register(ctx, &useradminv1.RegisterRequest{
		Email:                      "grpc.gdpr@example.org",
		Password:                   testSecret,
		DisplayName:                "gRPC GDPR Player",
		RegistrationRole:           useradminv1.RegistrationRole_REGISTRATION_ROLE_PLAYER,
		PrivacyPolicyVersion:       new("2026.12-v1"),
		PrivacyPolicyContentSha384: new(policyDigest),
		AgeThresholdAttested:       new(true),
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	loginResp, err := authClient.Login(ctx, &useradminv1.LoginRequest{
		Email:    "grpc.gdpr@example.org",
		Password: testSecret,
	})
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	actor := &commonv1.ActorContext{
		UserId:    regResp.GetUser().GetUserId(),
		Role:      commonv1.Role_ROLE_PLAYER,
		SessionId: loginResp.GetTokens().GetSessionId(),
	}

	// 3. Art. 7 UpdateConsent (grant then withdraw) + AcknowledgePrivacyPolicy + ListConsents.
	if _, updErr := gdprClient.UpdateConsent(ctx, &useradminv1.UpdateConsentRequest{
		Actor:   actor,
		Purpose: useradminv1.ConsentPurpose_CONSENT_PURPOSE_OPTIONAL_COMMUNITY_DISPLAY,
		Granted: true,
		Source:  useradminv1.ConsentSource_CONSENT_SOURCE_ACCOUNT_PRIVACY_UI,
	}); updErr != nil {
		t.Fatalf("UpdateConsent(grant): %v", updErr)
	}
	h.Advance(time.Minute)
	if _, updErr := gdprClient.UpdateConsent(ctx, &useradminv1.UpdateConsentRequest{
		Actor:   actor,
		Purpose: useradminv1.ConsentPurpose_CONSENT_PURPOSE_OPTIONAL_COMMUNITY_DISPLAY,
		Granted: false,
		Source:  useradminv1.ConsentSource_CONSENT_SOURCE_ACCOUNT_PRIVACY_UI,
	}); updErr != nil {
		t.Fatalf("UpdateConsent(withdraw): %v", updErr)
	}
	h.Advance(time.Minute)
	v2Digest := strings.Repeat("88", 48)
	if _, ackErr := gdprClient.AcknowledgePrivacyPolicy(ctx, &useradminv1.AcknowledgePrivacyPolicyRequest{
		Actor:               actor,
		PolicyVersion:       "2026.12-v2",
		PolicyContentSha384: v2Digest,
		Source:              useradminv1.ConsentSource_CONSENT_SOURCE_ACCOUNT_PRIVACY_UI,
	}); ackErr != nil {
		t.Fatalf("AcknowledgePrivacyPolicy: %v", ackErr)
	}

	listResp, err := gdprClient.ListConsents(ctx, &useradminv1.ListConsentsRequest{Actor: actor})
	if err != nil {
		t.Fatalf("ListConsents: %v", err)
	}
	if len(listResp.GetEffectiveConsents()) != 4 || len(listResp.GetHistory()) != 7 {
		t.Fatalf("ListConsents lengths = (%d, %d), want (4, 7)", len(listResp.GetEffectiveConsents()), len(listResp.GetHistory()))
	}

	// 4. Art. 16 RequestEmailChange & ConfirmEmailChange over gRPC.
	reqEmailResp, err := userClient.RequestEmailChange(ctx, &useradminv1.RequestEmailChangeRequest{
		Actor:           actor,
		NewEmail:        "grpc.rectified@example.org",
		CurrentPassword: testSecret,
	})
	if err != nil || !reqEmailResp.GetAccepted() {
		t.Fatalf("RequestEmailChange = (%+v, %v)", reqEmailResp, err)
	}
	confEmailResp, err := userClient.ConfirmEmailChange(ctx, &useradminv1.ConfirmEmailChangeRequest{
		Actor:       actor,
		ChangeToken: h.Store.LastEmailChangeToken(),
	})
	if err != nil || confEmailResp.GetUser().GetEmail() != "grpc.rectified@example.org" {
		t.Fatalf("ConfirmEmailChange = (%+v, %v)", confEmailResp, err)
	}

	// 5. Art. 15/20 RequestDataExport, GetDataExportStatus, DownloadDataExport, and cooldown ResourceExhausted.
	expResp, err := gdprClient.RequestDataExport(ctx, &useradminv1.RequestDataExportRequest{
		Actor:           actor,
		CurrentPassword: testSecret,
	})
	if err != nil || expResp.GetRequest().GetStatus() != useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_COMPLETED {
		t.Fatalf("RequestDataExport = (%+v, %v)", expResp, err)
	}

	_, cooldownErr := gdprClient.RequestDataExport(ctx, &useradminv1.RequestDataExportRequest{
		Actor:           actor,
		CurrentPassword: testSecret,
	})
	if status.Code(cooldownErr) != codes.ResourceExhausted {
		t.Fatalf("RequestDataExport(cooldown) status = %v, want ResourceExhausted", cooldownErr)
	}

	statusResp, err := gdprClient.GetDataExportStatus(ctx, &useradminv1.GetDataExportStatusRequest{
		Actor:     actor,
		RequestId: expResp.GetRequest().GetRequestId(),
	})
	if err != nil || !statusResp.GetExportStatus().GetDownloadAvailable() {
		t.Fatalf("GetDataExportStatus = (%+v, %v)", statusResp, err)
	}
	getExpReqResp, err := gdprClient.GetGdprRequest(ctx, &useradminv1.GetGdprRequestRequest{
		Actor:     actor,
		RequestId: expResp.GetRequest().GetRequestId(),
	})
	if err != nil || !getExpReqResp.GetExportStatus().GetDownloadAvailable() {
		t.Fatalf("GetGdprRequest(ACCESS_EXPORT) = (%+v, %v)", getExpReqResp, err)
	}

	dlResp, err := gdprClient.DownloadDataExport(ctx, &useradminv1.DownloadDataExportRequest{
		Actor:     actor,
		RequestId: expResp.GetRequest().GetRequestId(),
	})
	if err != nil {
		t.Fatalf("DownloadDataExport: %v", err)
	}
	if dlResp.GetContentType() != "application/json; charset=utf-8" ||
		!strings.HasSuffix(dlResp.GetSuggestedFilename(), ".json") ||
		!json.Valid(dlResp.GetPayloadJson()) {
		t.Fatalf("unexpected download response metadata: content_type=%q filename=%q", dlResp.GetContentType(), dlResp.GetSuggestedFilename())
	}
	if !strings.Contains(string(dlResp.GetPayloadJson()), "grpc.rectified@example.org") {
		t.Fatalf("expected rectified email inside downloaded JSON bundle")
	}

	// Advance past 72h TTL -> DownloadDataExport returns FailedPrecondition.
	h.Advance(73 * time.Hour)
	refResp, err := authClient.RefreshSession(ctx, &useradminv1.RefreshSessionRequest{
		RefreshToken: loginResp.GetTokens().GetRefreshToken(),
	})
	if err != nil {
		t.Fatalf("RefreshSession: %v", err)
	}
	actor.SessionId = refResp.GetTokens().GetSessionId()
	_, expErr := gdprClient.DownloadDataExport(ctx, &useradminv1.DownloadDataExportRequest{
		Actor:     actor,
		RequestId: expResp.GetRequest().GetRequestId(),
	})
	if status.Code(expErr) != codes.FailedPrecondition {
		t.Fatalf("DownloadDataExport(after 72h TTL) status = %v, want FailedPrecondition", expErr)
	}
	expiredStatusResp, err := gdprClient.GetDataExportStatus(ctx, &useradminv1.GetDataExportStatusRequest{
		Actor:     actor,
		RequestId: expResp.GetRequest().GetRequestId(),
	})
	if err != nil || expiredStatusResp.GetExportStatus().GetDownloadAvailable() {
		t.Fatalf("GetDataExportStatus(after 72h TTL) = (%+v, %v), want DownloadAvailable=false", expiredStatusResp, err)
	}
	expiredReqResp, err := gdprClient.GetGdprRequest(ctx, &useradminv1.GetGdprRequestRequest{
		Actor:     actor,
		RequestId: expResp.GetRequest().GetRequestId(),
	})
	if err != nil || expiredReqResp.GetExportStatus().GetDownloadAvailable() {
		t.Fatalf("GetGdprRequest(ACCESS_EXPORT after 72h TTL) = (%+v, %v), want DownloadAvailable=false", expiredReqResp, err)
	}
}

func TestGRPCGdprErasureRestrictionObjectionAndAdminOversight(t *testing.T) {
	t.Parallel()

	h := testkit.NewHarness(t, "transport-gdpr-p124-kid-1", func(cfg *svccfg.Config) {
		cfg.JWT.RefreshTokenTTL = 30 * 24 * time.Hour
	})
	_, authClient, _, gdprClient, govClient := dialLoopbackGdprClients(t, h)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	// Bootstrap & onboard SYSTEM_ADMIN with TOTP step-up capability.
	bootSecretInput := strings.Join([]string{"AdminGrpc", "Pass!123"}, "")
	rotatedSecretInput := strings.Join([]string{"AdminGrpc", "Rotated!2026"}, "")
	bootResp, err := govClient.BootstrapSystemAdmin(ctx, &useradminv1.BootstrapSystemAdminRequest{
		Email:                 "grpc.admin@example.org",
		Password:              bootSecretInput,
		DisplayName:           "gRPC Admin",
		ForcePasswordRotation: true,
		Environment:           "local",
	})
	if err != nil {
		t.Fatalf("BootstrapSystemAdmin: %v", err)
	}
	adminID, err := uuid.ParseUserID(bootResp.GetAdminUserId().GetValue())
	if err != nil {
		t.Fatalf("ParseUserID(admin): %v", err)
	}
	adminLogin, err := authClient.Login(ctx, &useradminv1.LoginRequest{
		Email:    "grpc.admin@example.org",
		Password: bootSecretInput,
	})
	if err != nil || adminLogin.GetTokens() == nil {
		t.Fatalf("Admin Login: (%+v, %v)", adminLogin, err)
	}
	adminSessID, err := uuid.ParseNonNil(adminLogin.GetTokens().GetSessionId().GetValue())
	if err != nil {
		t.Fatalf("ParseNonNil(admin session id): %v", err)
	}
	onboardActor := service.Actor{
		UserID:    adminID,
		Role:      domain.RoleSystemAdmin,
		SessionID: adminSessID,
	}
	if _, cpErr := h.AuthService.ChangePassword(ctx, service.ChangePasswordInput{
		Actor:           onboardActor,
		CurrentPassword: bootSecretInput,
		NewPassword:     rotatedSecretInput,
	}); cpErr != nil {
		t.Fatalf("ChangePassword(admin): %v", cpErr)
	}
	adminSecret, confirmOut := h.EnrollAndConfirmTOTP(ctx, t, onboardActor)
	currentAdminSessIDPB := adminLogin.GetTokens().GetSessionId()
	if confirmOut.UpgradedTokens != nil {
		currentAdminSessIDPB = &commonv1.Uuid{Value: confirmOut.UpgradedTokens.SessionID.String()}
	}
	stepUpAdmin := func() *commonv1.ActorContext {
		h.Advance(time.Minute)
		code, _, genErr := h.TOTPEngine.GenerateCode(adminSecret, h.Now())
		if genErr != nil {
			t.Fatalf("GenerateCode(admin): %v", genErr)
		}
		stepOut, stepErr := authClient.VerifyMfa(ctx, &useradminv1.VerifyMfaRequest{
			Actor: &commonv1.ActorContext{
				UserId:    &commonv1.Uuid{Value: adminID.String()},
				Role:      commonv1.Role_ROLE_SYSTEM_ADMIN,
				SessionId: currentAdminSessIDPB,
			},
			Method:   useradminv1.MfaMethod_MFA_METHOD_TOTP,
			TotpCode: code,
		})
		if stepErr != nil {
			t.Fatalf("VerifyMfa(step-up): %v", stepErr)
		}
		currentAdminSessIDPB = stepOut.GetTokens().GetSessionId()
		return &commonv1.ActorContext{
			UserId:        &commonv1.Uuid{Value: adminID.String()},
			Role:          commonv1.Role_ROLE_SYSTEM_ADMIN,
			SessionId:     currentAdminSessIDPB,
			MfaVerified:   true,
			MfaVerifiedAt: stepOut.GetMfaVerifiedAt(),
		}
	}

	// Register and log in as PLAYER.
	policyDigest := strings.Repeat("99", 48)
	playerPass := strings.Join([]string{"GrpcP124", "Player!99"}, "")
	regResp, err := authClient.Register(ctx, &useradminv1.RegisterRequest{
		Email:                      "grpc.p124@example.org",
		Password:                   playerPass,
		DisplayName:                "gRPC P124 Player",
		RegistrationRole:           useradminv1.RegistrationRole_REGISTRATION_ROLE_PLAYER,
		PrivacyPolicyVersion:       new("2026.12-v1"),
		PrivacyPolicyContentSha384: new(policyDigest),
		AgeThresholdAttested:       new(true),
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	loginResp, err := authClient.Login(ctx, &useradminv1.LoginRequest{
		Email:    "grpc.p124@example.org",
		Password: playerPass,
	})
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	actor := &commonv1.ActorContext{
		UserId:    regResp.GetUser().GetUserId(),
		Role:      commonv1.Role_ROLE_PLAYER,
		SessionId: loginResp.GetTokens().GetSessionId(),
	}

	// 1. Art. 18 RestrictProcessing + self LiftProcessingRestriction over gRPC.
	restrResp, err := gdprClient.RestrictProcessing(ctx, &useradminv1.RestrictProcessingRequest{
		Actor:     actor,
		Ground:    useradminv1.ProcessingRestrictionGround_PROCESSING_RESTRICTION_GROUND_UNLAWFUL_PROCESSING_OPPOSED_ERASURE,
		Statement: "Restrict processing during review",
	})
	if err != nil || restrResp.GetAccountStatus() != commonv1.AccountStatus_ACCOUNT_STATUS_RESTRICTED {
		t.Fatalf("RestrictProcessing = (%+v, %v)", restrResp, err)
	}
	privLogin, err := authClient.Login(ctx, &useradminv1.LoginRequest{
		Email:    "grpc.p124@example.org",
		Password: playerPass,
	})
	if err != nil || privLogin.GetTokens().GetSessionScope() != useradminv1.SessionScope_SESSION_SCOPE_PRIVACY_ONLY {
		t.Fatalf("PRIVACY_ONLY login = (%+v, %v)", privLogin, err)
	}
	privActor := &commonv1.ActorContext{
		UserId:    regResp.GetUser().GetUserId(),
		Role:      commonv1.Role_ROLE_PLAYER,
		SessionId: privLogin.GetTokens().GetSessionId(),
	}
	if _, liftErr := gdprClient.LiftProcessingRestriction(ctx, &useradminv1.LiftProcessingRestrictionRequest{
		Actor: privActor,
	}); liftErr != nil {
		t.Fatalf("LiftProcessingRestriction(self): %v", liftErr)
	}

	// 2. Art. 21 SubmitProcessingObjection, Art. 16 RequestRectificationReview, List/Get, AdminList/Extend/Resolve.
	objResp, err := gdprClient.SubmitProcessingObjection(ctx, &useradminv1.SubmitProcessingObjectionRequest{
		Actor:          privActor,
		ObjectionScope: useradminv1.ObjectionScope_OBJECTION_SCOPE_COMMUNITY_ALMANAC_ATTRIBUTION,
		Statement:      "Do not display community attribution.",
	})
	if err != nil {
		t.Fatalf("SubmitProcessingObjection: %v", err)
	}
	rectResp, err := gdprClient.RequestRectificationReview(ctx, &useradminv1.RequestRectificationReviewRequest{
		Actor:          privActor,
		ContestedField: "user_bans",
		Statement:      "Request review of account governance record.",
	})
	if err != nil {
		t.Fatalf("RequestRectificationReview: %v", err)
	}
	listResp, err := gdprClient.ListGdprRequests(ctx, &useradminv1.ListGdprRequestsRequest{
		Actor: privActor,
		Page:  &commonv1.PageRequest{PageSize: 10},
	})
	if err != nil || len(listResp.GetRequests()) < 3 {
		t.Fatalf("ListGdprRequests = (%+v, %v)", listResp, err)
	}
	getResp, err := gdprClient.GetGdprRequest(ctx, &useradminv1.GetGdprRequestRequest{
		Actor:     privActor,
		RequestId: rectResp.GetRequest().GetRequestId(),
	})
	if err != nil || getResp.GetRequest().GetGroundsCode() != "user_bans" {
		t.Fatalf("GetGdprRequest = (%+v, %v)", getResp, err)
	}

	h.Advance(time.Minute)
	adminActor := stepUpAdmin()
	adminList, err := gdprClient.AdminListGdprRequests(ctx, &useradminv1.AdminListGdprRequestsRequest{
		Actor:        adminActor,
		TargetUserId: regResp.GetUser().GetUserId(),
	})
	if err != nil || len(adminList.GetRequests()) < 3 {
		t.Fatalf("AdminListGdprRequests = (%+v, %v)", adminList, err)
	}
	if _, resErr := gdprClient.AdminResolveGdprRequest(ctx, &useradminv1.AdminResolveGdprRequestRequest{
		Actor:            adminActor,
		RequestId:        objResp.GetRequest().GetRequestId(),
		ResolutionStatus: useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_COMPLETED,
		Rationale:        "Honored Art. 21 attribution objection",
	}); resErr != nil {
		t.Fatalf("AdminResolveGdprRequest: %v", resErr)
	}

	// 3. Art. 17 RequestAccountErasure -> CancelAccountErasure -> re-request -> ExecuteScheduledErasure + RecordRecipientErasureAck.
	eraseResp, err := gdprClient.RequestAccountErasure(ctx, &useradminv1.RequestAccountErasureRequest{
		Actor:               privActor,
		CurrentPassword:     playerPass,
		ConfirmIrreversible: true,
	})
	if err != nil || eraseResp.GetAccountStatus() != commonv1.AccountStatus_ACCOUNT_STATUS_ERASURE_PENDING {
		t.Fatalf("RequestAccountErasure = (%+v, %v)", eraseResp, err)
	}
	if _, cancelErr := gdprClient.CancelAccountErasure(ctx, &useradminv1.CancelAccountErasureRequest{
		Actor:     privActor,
		RequestId: eraseResp.GetRequest().GetRequestId(),
	}); cancelErr != nil {
		t.Fatalf("CancelAccountErasure: %v", cancelErr)
	}
	eraseResp2, err := gdprClient.RequestAccountErasure(ctx, &useradminv1.RequestAccountErasureRequest{
		Actor:               privActor,
		CurrentPassword:     playerPass,
		ConfirmIrreversible: true,
	})
	if err != nil {
		t.Fatalf("RequestAccountErasure(2): %v", err)
	}
	h.Advance(8 * 24 * time.Hour)
	adminActor = stepUpAdmin()
	execResp, err := gdprClient.ExecuteScheduledErasure(ctx, &useradminv1.ExecuteScheduledErasureRequest{
		Actor:     adminActor,
		RequestId: eraseResp2.GetRequest().GetRequestId(),
	})
	if err != nil || execResp.GetAccountStatus() != commonv1.AccountStatus_ACCOUNT_STATUS_DELETED {
		t.Fatalf("ExecuteScheduledErasure = (%+v, %v)", execResp, err)
	}
	ackResp, err := gdprClient.RecordRecipientErasureAck(ctx, &useradminv1.RecordRecipientErasureAckRequest{
		RequestId:               execResp.GetRequest().GetRequestId(),
		UserId:                  regResp.GetUser().GetUserId(),
		RecipientService:        "gamification-service",
		Status:                  useradminv1.GdprRecipientAckStatus_GDPR_RECIPIENT_ACK_STATUS_ACKNOWLEDGED,
		RecipientServiceVersion: "0.3.0",
	})
	if err != nil || ackResp.GetAcknowledgment().GetStatus() != useradminv1.GdprRecipientAckStatus_GDPR_RECIPIENT_ACK_STATUS_ACKNOWLEDGED {
		t.Fatalf("RecordRecipientErasureAck = (%+v, %v)", ackResp, err)
	}

	// 4. BANNED user offline Art. 17 erasure fulfillment over gRPC.
	bannedID := h.SeedDirectUser(t, "grpc.banned@example.org", "BannedGrpcPass!9", "gRPC Banned", domain.RolePlayer, domain.AccountStatusActive, false)
	h.Advance(time.Minute)
	adminActor = stepUpAdmin()
	if _, banErr := govClient.BanUser(ctx, &useradminv1.BanUserRequest{
		Actor:        adminActor,
		TargetUserId: &commonv1.Uuid{Value: bannedID.String()},
		Reason:       "Policy abuse ban",
	}); banErr != nil {
		t.Fatalf("BanUser: %v", banErr)
	}
	bannedExpResp, err := gdprClient.AdminFulfillBannedUserDsr(ctx, &useradminv1.AdminFulfillBannedUserDsrRequest{
		Actor:                 adminActor,
		TargetUserId:          &commonv1.Uuid{Value: bannedID.String()},
		RequestType:           useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_ACCESS_EXPORT,
		VerificationReference: "OFFLINE-DPO-2026-43",
		Rationale:             "Verified offline DPO export",
	})
	if err != nil ||
		bannedExpResp.GetAccountStatus() != commonv1.AccountStatus_ACCOUNT_STATUS_BANNED ||
		!bannedExpResp.GetExportStatus().GetDownloadAvailable() {
		t.Fatalf("AdminFulfillBannedUserDsr(ACCESS_EXPORT) = (%+v, %v)", bannedExpResp, err)
	}
	h.Advance(time.Minute)
	adminActor = stepUpAdmin()
	bannedResp, err := gdprClient.AdminFulfillBannedUserDsr(ctx, &useradminv1.AdminFulfillBannedUserDsrRequest{
		Actor:                 adminActor,
		TargetUserId:          &commonv1.Uuid{Value: bannedID.String()},
		RequestType:           useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_ERASURE,
		VerificationReference: "OFFLINE-DPO-2026-44",
		LegalHoldBasis:        useradminv1.LegalHoldBasis_LEGAL_HOLD_BASIS_ART_17_3_E_ABUSE_PREVENTION,
		Rationale:             "Verified offline DPO erasure with 365d ban hold",
	})
	if err != nil ||
		bannedResp.GetAccountStatus() != commonv1.AccountStatus_ACCOUNT_STATUS_DELETED ||
		bannedResp.GetRequest().GetStatus() != useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_PARTIALLY_RETAINED_LEGAL_HOLD {
		t.Fatalf("AdminFulfillBannedUserDsr(ERASURE) = (%+v, %v)", bannedResp, err)
	}
}

func dialLoopbackGdprClients(
	t *testing.T,
	h *testkit.Harness,
) (
	*grpc.ClientConn,
	useradminv1.AuthServiceClient,
	useradminv1.UserServiceClient,
	useradminv1.GdprServiceClient,
	useradminv1.RoleGovernanceServiceClient,
) {
	t.Helper()
	authH, err := transport.NewAuthHandler(h.AuthService)
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}
	userH, err := transport.NewUserHandler(h.UserService)
	if err != nil {
		t.Fatalf("NewUserHandler: %v", err)
	}
	gdprH, err := transport.NewGdprHandler(h.GdprService)
	if err != nil {
		t.Fatalf("NewGdprHandler: %v", err)
	}
	govH, err := transport.NewGovernanceHandler(h.RoleGovernanceService)
	if err != nil {
		t.Fatalf("NewGovernanceHandler: %v", err)
	}

	conn := startLoopbackTestGRPCConn(
		t,
		h,
		transport.WithAuthService(authH),
		transport.WithUserService(userH),
		transport.WithRoleGovernanceService(govH),
		transport.WithGdprService(gdprH),
	)
	return conn,
		useradminv1.NewAuthServiceClient(conn),
		useradminv1.NewUserServiceClient(conn),
		useradminv1.NewGdprServiceClient(conn),
		useradminv1.NewRoleGovernanceServiceClient(conn)
}
