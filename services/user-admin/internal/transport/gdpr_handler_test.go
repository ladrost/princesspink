// SPDX-License-Identifier: BSD-3-Clause

package transport_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/testkit"
	"github.com/ladrost/princesspink/services/user-admin/internal/transport"
)

func TestGRPCGdprAndEmailChangeEndToEnd(t *testing.T) {
	t.Parallel()

	h := testkit.NewHarness(t, "transport-gdpr-kid-1", func(cfg *svccfg.Config) {
		// Keep refresh token alive past the 72h export artifact TTL boundary.
		cfg.JWT.RefreshTokenTTL = 7 * 24 * time.Hour
	})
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

	conn := startLoopbackTestGRPCConn(
		t,
		h,
		transport.WithAuthService(authH),
		transport.WithUserService(userH),
		transport.WithGdprService(gdprH),
	)

	authClient := useradminv1.NewAuthServiceClient(conn)
	userClient := useradminv1.NewUserServiceClient(conn)
	gdprClient := useradminv1.NewGdprServiceClient(conn)
	healthClient := healthpb.NewHealthClient(conn)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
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
}
