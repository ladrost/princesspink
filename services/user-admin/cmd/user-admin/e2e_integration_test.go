// SPDX-License-Identifier: BSD-3-Clause

//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/outbox"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

type e2eTokenCapture struct {
	mu               sync.Mutex
	verifyTokens     map[string]string
	resetTokens      map[string]string
	emailChangeToken string
}

func newE2ETokenCapture() *e2eTokenCapture {
	return &e2eTokenCapture{
		verifyTokens: make(map[string]string),
		resetTokens:  make(map[string]string),
	}
}

func (c *e2eTokenCapture) DispatchEmailVerification(_ context.Context, _ uuid.UserID, email, token string, _ time.Time) error {
	c.mu.Lock()
	c.verifyTokens[strings.ToLower(strings.TrimSpace(email))] = token
	c.mu.Unlock()
	return nil
}

func (c *e2eTokenCapture) DispatchPasswordReset(_ context.Context, _ uuid.UserID, email, token string, _ time.Time) error {
	c.mu.Lock()
	c.resetTokens[strings.ToLower(strings.TrimSpace(email))] = token
	c.mu.Unlock()
	return nil
}

func (c *e2eTokenCapture) DispatchEmailChangeVerification(_ context.Context, _ uuid.UserID, _, token string, _ time.Time) error {
	c.mu.Lock()
	c.emailChangeToken = token
	c.mu.Unlock()
	return nil
}

func (c *e2eTokenCapture) DispatchEmailChangeSecurityNotice(_ context.Context, _ uuid.UserID, _ string, _ time.Time) error {
	return nil
}

func (c *e2eTokenCapture) lastEmailChangeToken() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.emailChangeToken
}

func TestUserAdminEndToEndContainers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	// 1. Start PostgreSQL 19+ and NATS JetStream containers.
	pgSuperSecret := e2eRandomHex(t, 24)
	pgMigratorSecret := e2eRandomHex(t, 24)
	pgAppSecret := e2eRandomHex(t, 24)

	pgHost, pgPort, pgCleanup := e2eStartPostgres19(ctx, t, pgSuperSecret)
	defer pgCleanup()

	natsURL, natsCleanup := e2eStartNATSJetStream(ctx, t)
	defer natsCleanup()

	superPool := e2eConnectPool(ctx, t, pgHost, pgPort, "postgres", pgSuperSecret)
	e2eProvisionRoles(ctx, t, superPool, pgMigratorSecret, pgAppSecret)
	superPool.Close()

	// 2. Write synthetic local secret files (0600) into t.TempDir().
	secDir := t.TempDir()
	kekPath := e2eWriteSecretFile(t, secDir, "kek-user-admin", e2eRandomHex(t, 32))
	bidxPath := e2eWriteSecretFile(t, secDir, "user-admin-bidx-key", e2eRandomHex(t, 64))
	migratorPWPath := e2eWriteSecretFile(t, secDir, "migrator-pw", pgMigratorSecret)
	appPWPath := e2eWriteSecretFile(t, secDir, "app-pw", pgAppSecret)

	jwtSigner, err := sharedcrypto.GenerateMLDSASigner(sharedcrypto.SigAlgMLDSA65, "e2e-mldsa65-v1")
	if err != nil {
		t.Fatalf("GenerateMLDSASigner: %v", err)
	}
	jwtPEM, err := jwtSigner.MarshalPEM()
	if err != nil {
		t.Fatalf("MarshalPEM: %v", err)
	}
	jwtKeyPath := e2eWriteSecretFile(t, secDir, "jwt-signing-key", string(jwtPEM))

	adminEmail := "custodian.e2e@example.org"
	adminBootPass := "E2ECustodian!" + e2eRandomHex(t, 8)
	adminRotatedPass := "E2ECustodian!" + e2eRandomHex(t, 8)
	adminRecoverPass := "E2ECustodian!" + e2eRandomHex(t, 8)
	adminEmailPath := e2eWriteSecretFile(t, secDir, "bootstrap-email", adminEmail)
	adminPassPath := e2eWriteSecretFile(t, secDir, "bootstrap-password", adminBootPass)

	// 3. Configure environment for CLI subcommands and serving runtime.
	grpcPort := e2eReservePort(t)
	adminPort := e2eReservePort(t)

	t.Setenv("SERVICE_NAME", "user-admin")
	t.Setenv("SERVICE_NAMESPACE", "user-admin")
	t.Setenv("ENVIRONMENT", "local")
	t.Setenv("DB_HOST", pgHost)
	t.Setenv("DB_PORT", strconv.Itoa(pgPort))
	t.Setenv("DB_NAME", "princesspink")
	t.Setenv("DB_SSLMODE", "disable")
	t.Setenv("USER_ADMIN_KEK_FILE", kekPath)
	t.Setenv("USER_ADMIN_BIDX_KEY_FILE", bidxPath)
	t.Setenv("LOG_FORMAT", "json")
	t.Setenv("LOG_LEVEL", "warn")

	// 4. Execute `user-admin migrate` twice as user_admin_migrator to prove idempotency.
	t.Setenv("DB_USER", "user_admin_migrator")
	t.Setenv("DB_PASSWORD_FILE", migratorPWPath)
	var cliOut bytes.Buffer
	if runErr := run(ctx, []string{"migrate"}, &cliOut); runErr != nil {
		t.Fatalf("first run(migrate): %v", runErr)
	}
	if runErr := run(ctx, []string{"migrate"}, &cliOut); runErr != nil {
		t.Fatalf("second idempotent run(migrate): %v", runErr)
	}

	// 5. Execute `user-admin bootstrap` twice as user_admin_app to prove idempotency & system_state sealing.
	t.Setenv("DB_USER", "user_admin_app")
	t.Setenv("DB_PASSWORD_FILE", appPWPath)
	t.Setenv("BOOTSTRAP_ADMIN_EMAIL_FILE", adminEmailPath)
	t.Setenv("BOOTSTRAP_ADMIN_PASSWORD_FILE", adminPassPath)
	t.Setenv("BOOTSTRAP_ADMIN_DISPLAY_NAME", "E2E Custodian")
	t.Setenv("BOOTSTRAP_FORCE_PASSWORD_ROTATION", "true")

	cliOut.Reset()
	if runErr := run(ctx, []string{"bootstrap"}, &cliOut); runErr != nil {
		t.Fatalf("first run(bootstrap): %v", runErr)
	}
	if !strings.Contains(cliOut.String(), "already_sealed=false") {
		t.Fatalf("first bootstrap output = %q, want already_sealed=false", cliOut.String())
	}

	cliOut.Reset()
	if runErr := run(ctx, []string{"bootstrap"}, &cliOut); runErr != nil {
		t.Fatalf("second idempotent run(bootstrap): %v", runErr)
	}
	if !strings.Contains(cliOut.String(), "already_sealed=true") {
		t.Fatalf("second bootstrap output = %q, want already_sealed=true", cliOut.String())
	}

	// Prepare durable JetStream consumer on USERS_GOVERNANCE so all events emitted
	// across the lifecycle are retained and verified.
	jsConn, jsClient, err := outbox.ConnectNATS(
		sharedcfg.EnvironmentLocal,
		sharedcfg.NATSConfig{
			URL:            natsURL,
			ConnectTimeout: 5 * time.Second,
			ReconnectWait:  time.Second,
			DrainTimeout:   10 * time.Second,
			MaxReconnects:  5,
			TLSMinVersion:  "1.3",
		},
		sharedcfg.EncryptionConfig{AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM, TLSRequirePQ: true},
		nil,
	)
	if err != nil {
		t.Fatalf("ConnectNATS(e2e): %v", err)
	}
	defer jsConn.Close()

	stream, err := outbox.EnsureGovernanceStream(ctx, jsClient, outbox.DefaultGovernanceStreamName, 1)
	if err != nil {
		t.Fatalf("EnsureGovernanceStream(e2e): %v", err)
	}
	govConsumer, err := stream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{
		Durable:       "e2e-governance-auditor",
		AckPolicy:     jetstream.AckExplicitPolicy,
		DeliverPolicy: jetstream.DeliverAllPolicy,
	})
	if err != nil {
		t.Fatalf("CreateOrUpdateConsumer(e2e): %v", err)
	}

	// 6. Start the full user-admin runtime (`serve`) with a controllable UTC clock.
	t.Setenv("SERVER_HOST", "127.0.0.1")
	t.Setenv("SERVER_GRPC_PORT", strconv.Itoa(grpcPort))
	t.Setenv("SERVER_ADMIN_PORT", strconv.Itoa(adminPort))
	t.Setenv("TELEMETRY_ADMIN_PORT", strconv.Itoa(adminPort))
	t.Setenv("SERVER_SHUTDOWN_TIMEOUT", "5s")
	t.Setenv("NATS_URL", natsURL)
	t.Setenv("JWT_SIGNING_KEY_FILE", jwtKeyPath)
	t.Setenv("JWT_ACCESS_TOKEN_TTL", "10m")
	t.Setenv("JWT_REFRESH_TOKEN_TTL", "720h")
	t.Setenv("REQUIRE_ADMIN_MFA", "true")
	t.Setenv("REQUIRE_GM_MFA", "false")
	t.Setenv("REQUIRE_SCIENTIST_MFA", "false")
	t.Setenv("REQUIRE_EMAIL_VERIFICATION", "false")
	t.Setenv("AUTH_MAX_FAILED_LOGIN_ATTEMPTS", "3")
	t.Setenv("AUTH_LOCKOUT_DURATION", "15m")
	t.Setenv("GDPR_ERASURE_GRACE_PERIOD", "168h")
	t.Setenv("GDPR_EXPORT_TTL", "72h")
	t.Setenv("GDPR_EXPORT_COOLDOWN", "24h")
	t.Setenv("GDPR_SESSION_RETENTION_DAYS", "30")
	t.Setenv("GDPR_BAN_HOLD_RETENTION_DAYS", "365")
	t.Setenv("GDPR_EXPIRED_TOKEN_RETENTION_DAYS", "7")
	t.Setenv("GDPR_TERMINAL_NOTE_RETENTION_DAYS", "90")
	t.Setenv("GDPR_SWEEP_INTERVAL", "1h")
	t.Setenv("OUTBOX_POLL_INTERVAL", "50ms")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")

	var clockMu sync.Mutex
	curNow := time.Now().UTC().Truncate(time.Microsecond)
	clockFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return curNow
	}
	advanceClock := func(d time.Duration) {
		clockMu.Lock()
		curNow = curNow.Add(d)
		clockMu.Unlock()
	}

	captures := newE2ETokenCapture()
	sigCtx, stopSig := signal.NotifyContext(ctx, syscall.SIGTERM)
	defer stopSig()

	type readyAddrs struct {
		admin string
		grpc  string
	}
	readyCh := make(chan readyAddrs, 1)
	serveErrCh := make(chan error, 1)
	buildInfo := sharedcfg.NewBuildInfo("0.1.0-e2e", "e2ec0de", "2026-12-12T00:00:00Z")

	go func() {
		serveErrCh <- runServeWithHooks(sigCtx, buildInfo, serveHooks{
			Clock:               clockFn,
			Notifications:       captures,
			EmailChangeNotifier: captures,
			OnReady: func(adminAddr, grpcAddr string) {
				readyCh <- readyAddrs{admin: adminAddr, grpc: grpcAddr}
			},
		})
	}()

	var bound readyAddrs
	select {
	case bound = <-readyCh:
	case serveErr := <-serveErrCh:
		t.Fatalf("user-admin serve exited early: %v", serveErr)
	case <-time.After(30 * time.Second):
		t.Fatal("timed out waiting for user-admin serve readiness")
	}

	// Verify HTTP /healthz, /readyz, and /metrics while running.
	httpClient := &http.Client{Timeout: 5 * time.Second}
	defer httpClient.CloseIdleConnections()
	e2eAssertHTTP200(ctx, t, httpClient, "http://"+bound.admin+"/healthz")
	e2eAssertHTTP200(ctx, t, httpClient, "http://"+bound.admin+"/readyz")
	e2eAssertHTTP200(ctx, t, httpClient, "http://"+bound.admin+"/metrics")

	// Connect gRPC client and assert all 7 services report SERVING.
	grpcConn, err := grpc.NewClient(bound.grpc, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("grpc.NewClient: %v", err)
	}
	defer func() {
		if closeErr := grpcConn.Close(); closeErr != nil {
			t.Errorf("grpcConn.Close: %v", closeErr)
		}
	}()

	healthClient := healthpb.NewHealthClient(grpcConn)
	authClient := useradminv1.NewAuthServiceClient(grpcConn)
	userClient := useradminv1.NewUserServiceClient(grpcConn)
	groupClient := useradminv1.NewGroupServiceClient(grpcConn)
	govClient := useradminv1.NewRoleGovernanceServiceClient(grpcConn)
	ecoClient := useradminv1.NewEcoPolicyServiceClient(grpcConn)
	gdprClient := useradminv1.NewGdprServiceClient(grpcConn)
	authzClient := useradminv1.NewAuthorizationServiceClient(grpcConn)

	for _, svcName := range []string{
		"",
		useradminv1.AuthService_ServiceDesc.ServiceName,
		useradminv1.UserService_ServiceDesc.ServiceName,
		useradminv1.GroupService_ServiceDesc.ServiceName,
		useradminv1.RoleGovernanceService_ServiceDesc.ServiceName,
		useradminv1.EcoPolicyService_ServiceDesc.ServiceName,
		useradminv1.GdprService_ServiceDesc.ServiceName,
		useradminv1.AuthorizationService_ServiceDesc.ServiceName,
	} {
		hc, hcErr := healthClient.Check(ctx, &healthpb.HealthCheckRequest{Service: svcName})
		if hcErr != nil || hc.GetStatus() != healthpb.HealthCheckResponse_SERVING {
			t.Fatalf("Health.Check(%q) = (%+v, %v), want SERVING", svcName, hc, hcErr)
		}
	}

	// Open direct PG19 app pool & crypto helpers for persistence, key-shredding & audit verification.
	appPool := e2eConnectPool(ctx, t, pgHost, pgPort, "user_admin_app", pgAppSecret)
	defer appPool.Close()

	kekBytes, err := repository.DeriveKEK(sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(e2eReadFile(t, kekPath)),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	})
	if err != nil {
		t.Fatalf("DeriveKEK: %v", err)
	}
	schemaRing, err := repository.LoadKeyRing(ctx, appPool, kekBytes)
	if err != nil {
		t.Fatalf("LoadKeyRing: %v", err)
	}
	defer schemaRing.Zeroize()

	auditRecorder, err := repository.NewAuditRecorder(schemaRing, buildInfo.Version)
	if err != nil {
		t.Fatalf("NewAuditRecorder: %v", err)
	}
	erasureKeyRepo, err := repository.NewUserErasureKeyRepository(appPool)
	if err != nil {
		t.Fatalf("NewUserErasureKeyRepository: %v", err)
	}
	erasureKeyMgr, err := uacrypto.NewUserErasureKeyManager(kekBytes, sharedcrypto.AlgAES256GCM, erasureKeyRepo)
	if err != nil {
		t.Fatalf("NewUserErasureKeyManager: %v", err)
	}
	totpHelper, err := uacrypto.NewTOTPEngine("PrincessPink", schemaRing)
	if err != nil {
		t.Fatalf("NewTOTPEngine(helper): %v", err)
	}

	// 7. Bootstrap replay rejection + BOOTSTRAP_ONBOARDING_ONLY + ML-DSA-65 JWKS + TOTP replay + admin-recover-mfa.
	if _, replayErr := govClient.BootstrapSystemAdmin(ctx, &useradminv1.BootstrapSystemAdminRequest{
		Email:                 "replay@example.org",
		Password:              adminBootPass,
		DisplayName:           "Replay Custodian",
		ForcePasswordRotation: true,
		Environment:           "local",
	}); status.Code(replayErr) != codes.FailedPrecondition {
		t.Fatalf("BootstrapSystemAdmin replay status = %v, want FailedPrecondition", replayErr)
	}

	adminLogin1, err := authClient.Login(ctx, &useradminv1.LoginRequest{
		Email:    adminEmail,
		Password: adminBootPass,
		IpPrefix: "198.51.100.44",
	})
	if err != nil || adminLogin1.GetTokens() == nil {
		t.Fatalf("Login(bootstrap admin) = (%+v, %v)", adminLogin1, err)
	}
	if adminLogin1.GetTokens().GetSessionScope() != useradminv1.SessionScope_SESSION_SCOPE_BOOTSTRAP_ONBOARDING_ONLY {
		t.Fatalf("bootstrap admin scope = %v, want BOOTSTRAP_ONBOARDING_ONLY", adminLogin1.GetTokens().GetSessionScope())
	}

	// Validate ML-DSA-65 JWT via GetJwks and verify zero PII in JWT claims.
	jwksResp, err := authClient.GetJwks(ctx, &useradminv1.GetJwksRequest{})
	if err != nil || len(jwksResp.GetKeys()) == 0 {
		t.Fatalf("GetJwks = (%+v, %v)", jwksResp, err)
	}
	claims, err := uacrypto.VerifyAccessTokenWithProtoJWKS(
		adminLogin1.GetTokens().GetAccessToken(),
		jwksResp.GetKeys(),
		"princesspink-user-admin",
		"princesspink-platform",
		clockFn(),
	)
	if err != nil || claims.Scope != domain.SessionScopeBootstrapOnboardingOnly {
		t.Fatalf("VerifyAccessTokenWithProtoJWKS = (%+v, %v)", claims, err)
	}
	e2eAssertJWTZeroPII(t, adminLogin1.GetTokens().GetAccessToken(), adminEmail, "E2E Custodian")

	adminIDStr := adminLogin1.GetUser().GetUserId().GetValue()
	adminOnboardActor := &commonv1.ActorContext{
		UserId:                  adminLogin1.GetUser().GetUserId(),
		Role:                    commonv1.Role_ROLE_SYSTEM_ADMIN,
		SessionId:               adminLogin1.GetTokens().GetSessionId(),
		BootstrapOnboardingOnly: true,
	}

	// Blocked while BOOTSTRAP_ONBOARDING_ONLY.
	onboardBlock, err := authzClient.AuthorizeAction(ctx, &useradminv1.AuthorizeActionRequest{
		Actor:  adminOnboardActor,
		Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_ADMIN_USERS_MANAGE,
	})
	if err != nil || onboardBlock.GetAllowed() {
		t.Fatalf("onboarding AuthorizeAction = (%+v, %v), want denied", onboardBlock, err)
	}

	// Rotate password + EnrollTotp + ConfirmTotp + verify TOTP replay fails.
	if _, cpErr := authClient.ChangePassword(ctx, &useradminv1.ChangePasswordRequest{
		Actor:           adminOnboardActor,
		CurrentPassword: adminBootPass,
		NewPassword:     adminRotatedPass,
	}); cpErr != nil {
		t.Fatalf("ChangePassword(admin): %v", cpErr)
	}
	enrollResp, err := userClient.EnrollTotp(ctx, &useradminv1.EnrollTotpRequest{Actor: adminOnboardActor})
	if err != nil {
		t.Fatalf("EnrollTotp(admin): %v", err)
	}
	adminTOTPSecret := e2eExtractTOTPSecret(t, enrollResp.GetOtpauthUri())
	totpCode1, _, err := totpHelper.GenerateCode(adminTOTPSecret, clockFn())
	if err != nil {
		t.Fatalf("GenerateCode(admin): %v", err)
	}
	confirmResp, err := userClient.ConfirmTotp(ctx, &useradminv1.ConfirmTotpRequest{
		Actor:        adminOnboardActor,
		CredentialId: enrollResp.GetCredentialId(),
		TotpCode:     totpCode1,
	})
	if err != nil || confirmResp.GetUpgradedTokens() == nil ||
		confirmResp.GetUpgradedTokens().GetSessionScope() != useradminv1.SessionScope_SESSION_SCOPE_FULL {
		t.Fatalf("ConfirmTotp(admin) = (%+v, %v)", confirmResp, err)
	}

	// Verify exact same TOTP code cannot be replayed during VerifyMfa step-up.
	adminFullActor := &commonv1.ActorContext{
		UserId:    adminLogin1.GetUser().GetUserId(),
		Role:      commonv1.Role_ROLE_SYSTEM_ADMIN,
		SessionId: confirmResp.GetUpgradedTokens().GetSessionId(),
	}
	if _, replayTotpErr := authClient.VerifyMfa(ctx, &useradminv1.VerifyMfaRequest{
		Actor:    adminFullActor,
		Method:   useradminv1.MfaMethod_MFA_METHOD_TOTP,
		TotpCode: totpCode1,
	}); status.Code(replayTotpErr) != codes.Unauthenticated {
		t.Fatalf("TOTP replay status = %v, want Unauthenticated", replayTotpErr)
	}

	// Break-glass CLI `admin-recover-mfa` resets MFA, forces onboarding, and emits user.session.revoked.
	cliOut.Reset()
	if recErr := run(ctx, []string{
		"admin-recover-mfa",
		"--admin-uuid=" + adminIDStr,
		"--reason=INC-E2E-2026 lost security token",
	}, &cliOut); recErr != nil {
		t.Fatalf("run(admin-recover-mfa): %v", recErr)
	}
	if !strings.Contains(cliOut.String(), "revoked_sessions=1") {
		t.Fatalf("admin-recover-mfa output = %q, want revoked_sessions=1", cliOut.String())
	}

	// Re-onboard admin cleanly after break-glass reset.
	advanceClock(time.Minute)
	adminRelogin, err := authClient.Login(ctx, &useradminv1.LoginRequest{
		Email:    adminEmail,
		Password: adminRotatedPass,
	})
	if err != nil || adminRelogin.GetTokens().GetSessionScope() != useradminv1.SessionScope_SESSION_SCOPE_BOOTSTRAP_ONBOARDING_ONLY {
		t.Fatalf("re-login after admin-recover-mfa = (%+v, %v)", adminRelogin, err)
	}
	reOnboardActor := &commonv1.ActorContext{
		UserId:                  adminRelogin.GetUser().GetUserId(),
		Role:                    commonv1.Role_ROLE_SYSTEM_ADMIN,
		SessionId:               adminRelogin.GetTokens().GetSessionId(),
		BootstrapOnboardingOnly: true,
	}
	if _, cpErr := authClient.ChangePassword(ctx, &useradminv1.ChangePasswordRequest{
		Actor:           reOnboardActor,
		CurrentPassword: adminRotatedPass,
		NewPassword:     adminRecoverPass,
	}); cpErr != nil {
		t.Fatalf("ChangePassword(re-onboard): %v", cpErr)
	}
	enroll2, err := userClient.EnrollTotp(ctx, &useradminv1.EnrollTotpRequest{Actor: reOnboardActor})
	if err != nil {
		t.Fatalf("EnrollTotp(re-onboard): %v", err)
	}
	adminTOTPSecret = e2eExtractTOTPSecret(t, enroll2.GetOtpauthUri())
	totpCode2, _, err := totpHelper.GenerateCode(adminTOTPSecret, clockFn())
	if err != nil {
		t.Fatalf("GenerateCode(re-onboard): %v", err)
	}
	confirm2, err := userClient.ConfirmTotp(ctx, &useradminv1.ConfirmTotpRequest{
		Actor:        reOnboardActor,
		CredentialId: enroll2.GetCredentialId(),
		TotpCode:     totpCode2,
	})
	if err != nil || confirm2.GetUpgradedTokens() == nil {
		t.Fatalf("ConfirmTotp(re-onboard) = (%+v, %v)", confirm2, err)
	}
	adminSessID := confirm2.GetUpgradedTokens().GetSessionId()
	stepUpAdmin := func() *commonv1.ActorContext {
		t.Helper()
		advanceClock(time.Minute)
		code, _, genErr := totpHelper.GenerateCode(adminTOTPSecret, clockFn())
		if genErr != nil {
			t.Fatalf("GenerateCode(step-up): %v", genErr)
		}
		stepOut, stepErr := authClient.VerifyMfa(ctx, &useradminv1.VerifyMfaRequest{
			Actor: &commonv1.ActorContext{
				UserId:    adminRelogin.GetUser().GetUserId(),
				Role:      commonv1.Role_ROLE_SYSTEM_ADMIN,
				SessionId: adminSessID,
			},
			Method:   useradminv1.MfaMethod_MFA_METHOD_TOTP,
			TotpCode: code,
		})
		if stepErr != nil {
			t.Fatalf("VerifyMfa(step-up): %v", stepErr)
		}
		adminSessID = stepOut.GetTokens().GetSessionId()
		return &commonv1.ActorContext{
			UserId:        adminRelogin.GetUser().GetUserId(),
			Role:          commonv1.Role_ROLE_SYSTEM_ADMIN,
			SessionId:     adminSessID,
			MfaVerified:   true,
			MfaVerifiedAt: stepOut.GetMfaVerifiedAt(),
		}
	}

	// 8. Sign-Up (PLAYER & SCIENTIST with Art. 7/8 consent & age attestation) + REGISTRATION_PRIVILEGE_REJECTED.
	policyDigest := strings.Repeat("aa", 48)
	if _, privErr := authClient.Register(ctx, &useradminv1.RegisterRequest{
		Email:                      "tamper.role@example.org",
		Password:                   "TamperPass!2026",
		DisplayName:                "TamperAttempt",
		RegistrationRole:           useradminv1.RegistrationRole(3),
		PrivacyPolicyVersion:       new("2026.12-v1"),
		PrivacyPolicyContentSha384: new(policyDigest),
		AgeThresholdAttested:       new(true),
	}); status.Code(privErr) != codes.PermissionDenied {
		t.Fatalf("tampered Register status = %v, want PermissionDenied", privErr)
	}

	p1Pass := "PlayerOnePass!2026"
	p2Pass := "PlayerTwoPass!2026"
	p3Pass := "PlayerThree!2026"
	sciPass := "ScientistPass!2026"

	p1Email := "e2e.player1@example.org"
	p2Email := "e2e.player2@example.org"
	p3Email := "e2e.player3@example.org"
	sciEmail := "e2e.scientist@example.org"

	p1Reg := e2eRegisterUser(ctx, t, authClient, p1Email, p1Pass, "Chronicler One", useradminv1.RegistrationRole_REGISTRATION_ROLE_PLAYER, policyDigest)
	p2Reg := e2eRegisterUser(ctx, t, authClient, p2Email, p2Pass, "Chronicler Two", useradminv1.RegistrationRole_REGISTRATION_ROLE_PLAYER, policyDigest)
	p3Reg := e2eRegisterUser(ctx, t, authClient, p3Email, p3Pass, "Chronicler Three", useradminv1.RegistrationRole_REGISTRATION_ROLE_PLAYER, policyDigest)
	sciReg := e2eRegisterUser(ctx, t, authClient, sciEmail, sciPass, "Dr Ada Mendel", useradminv1.RegistrationRole_REGISTRATION_ROLE_SCIENTIST, policyDigest)

	// 9. Lockout on repeated failed login + cooldown recovery + RefreshSession family reuse revocation.
	for attempt := 0; attempt < 3; attempt++ {
		_, badLogin := authClient.Login(ctx, &useradminv1.LoginRequest{
			Email:    p1Email,
			Password: "WrongPassword!999",
		})
		wantCode := codes.Unauthenticated
		if attempt == 2 {
			wantCode = codes.FailedPrecondition
		}
		if status.Code(badLogin) != wantCode {
			t.Fatalf("bad login %d status = %v, want %v", attempt, badLogin, wantCode)
		}
	}
	if _, lockedErr := authClient.Login(ctx, &useradminv1.LoginRequest{
		Email:    p1Email,
		Password: p1Pass,
	}); status.Code(lockedErr) != codes.FailedPrecondition {
		t.Fatalf("locked login status = %v, want FailedPrecondition", lockedErr)
	}
	advanceClock(16 * time.Minute)
	p1Login1, err := authClient.Login(ctx, &useradminv1.LoginRequest{
		Email:    p1Email,
		Password: p1Pass,
		IpPrefix: "203.0.113.10",
	})
	if err != nil {
		t.Fatalf("Login(p1 after lockout): %v", err)
	}
	p1Ref1, err := authClient.RefreshSession(ctx, &useradminv1.RefreshSessionRequest{
		RefreshToken: p1Login1.GetTokens().GetRefreshToken(),
	})
	if err != nil || p1Ref1.GetTokens().GetRefreshToken() == "" {
		t.Fatalf("RefreshSession(p1): %v", err)
	}
	// Replay old refresh token -> Unauthenticated + entire family revoked!
	if _, reuseErr := authClient.RefreshSession(ctx, &useradminv1.RefreshSessionRequest{
		RefreshToken: p1Login1.GetTokens().GetRefreshToken(),
	}); status.Code(reuseErr) != codes.Unauthenticated {
		t.Fatalf("RefreshSession reuse status = %v, want Unauthenticated", reuseErr)
	}
	if _, childErr := authClient.RefreshSession(ctx, &useradminv1.RefreshSessionRequest{
		RefreshToken: p1Ref1.GetTokens().GetRefreshToken(),
	}); status.Code(childErr) != codes.Unauthenticated {
		t.Fatalf("child refresh after family revocation = %v, want Unauthenticated", childErr)
	}

	p1Login2 := e2eLogin(ctx, t, authClient, p1Email, p1Pass)
	p2Login := e2eLogin(ctx, t, authClient, p2Email, p2Pass)
	p3Login := e2eLogin(ctx, t, authClient, p3Email, p3Pass)
	sciLogin := e2eLogin(ctx, t, authClient, sciEmail, sciPass)

	// 10. NominateInitialGameMaster (at active_gm_count == 0) + peer GM promotion + Group lifecycle + 1-PC-per-Player + Revoke + Ban.
	adminActor := stepUpAdmin()
	nomResp, err := govClient.NominateInitialGameMaster(ctx, &useradminv1.NominateInitialGameMasterRequest{
		Actor:              adminActor,
		TargetPlayerUserId: p1Reg.GetUser().GetUserId(),
		Rationale:          "Initial community GM nomination",
	})
	if err != nil || nomResp.GetNominatedUser().GetRole() != commonv1.Role_ROLE_GAME_MASTER {
		t.Fatalf("NominateInitialGameMaster = (%+v, %v)", nomResp, err)
	}
	if _, secondNomErr := govClient.NominateInitialGameMaster(ctx, &useradminv1.NominateInitialGameMasterRequest{
		Actor:              adminActor,
		TargetPlayerUserId: p2Reg.GetUser().GetUserId(),
		Rationale:          "Must fail while active GM exists",
	}); status.Code(secondNomErr) != codes.FailedPrecondition {
		t.Fatalf("second NominateInitialGameMaster status = %v, want FailedPrecondition", secondNomErr)
	}

	p2Actor := &commonv1.ActorContext{
		UserId:    p2Reg.GetUser().GetUserId(),
		Role:      commonv1.Role_ROLE_PLAYER,
		SessionId: p2Login.GetTokens().GetSessionId(),
	}
	p3Actor := &commonv1.ActorContext{
		UserId:    p3Reg.GetUser().GetUserId(),
		Role:      commonv1.Role_ROLE_PLAYER,
		SessionId: p3Login.GetTokens().GetSessionId(),
	}
	sciActor := &commonv1.ActorContext{
		UserId:    sciReg.GetUser().GetUserId(),
		Role:      commonv1.Role_ROLE_SCIENTIST,
		SessionId: sciLogin.GetTokens().GetSessionId(),
	}
	gm1Actor := &commonv1.ActorContext{
		UserId:    p1Reg.GetUser().GetUserId(),
		Role:      commonv1.Role_ROLE_GAME_MASTER,
		SessionId: p1Login2.GetTokens().GetSessionId(),
	}

	if _, sciPromErr := govClient.RequestGmPromotion(ctx, &useradminv1.RequestGmPromotionRequest{
		Actor:          sciActor,
		TargetGmUserId: p1Reg.GetUser().GetUserId(),
		RequestNote:    "Scientist cannot become GM",
	}); status.Code(sciPromErr) != codes.PermissionDenied {
		t.Fatalf("SCIENTIST RequestGmPromotion status = %v, want PermissionDenied", sciPromErr)
	}

	promReq, err := govClient.RequestGmPromotion(ctx, &useradminv1.RequestGmPromotionRequest{
		Actor:          p2Actor,
		TargetGmUserId: p1Reg.GetUser().GetUserId(),
		RequestNote:    "Ready to co-steward generational lineage campaigns.",
	})
	if err != nil {
		t.Fatalf("RequestGmPromotion(p2): %v", err)
	}
	promApprove, err := govClient.ApproveGmPromotionRequest(ctx, &useradminv1.ApproveGmPromotionRequestRequest{
		Actor:          gm1Actor,
		RequestId:      promReq.GetRequest().GetRequestId(),
		DecisionReason: "Approved peer GM promotion.",
	})
	if err != nil || promApprove.GetPromotedUser().GetRole() != commonv1.Role_ROLE_GAME_MASTER {
		t.Fatalf("ApproveGmPromotionRequest = (%+v, %v)", promApprove, err)
	}
	gm2Actor := &commonv1.ActorContext{
		UserId:    p2Reg.GetUser().GetUserId(),
		Role:      commonv1.Role_ROLE_GAME_MASTER,
		SessionId: p2Login.GetTokens().GetSessionId(),
	}

	// Group creation, invitations, SCIENTIST/SYSTEM_ADMIN blocking, 1-PC-per-Player constraint, StartGroup.
	cfgStruct, err := structpb.NewStruct(map[string]any{
		"gm_private_notes": "Confidential GM notes encrypted with _ppenc",
	})
	if err != nil {
		t.Fatalf("NewStruct: %v", err)
	}
	grpResp, err := groupClient.CreateGroup(ctx, &useradminv1.CreateGroupRequest{
		Actor:            gm1Actor,
		Name:             "E2E Meadow Dynasty",
		SimStartDate:     &commonv1.SimDate{Year: 1922, Month: 6, Day: 1},
		SimulationConfig: cfgStruct,
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	groupIDPB := grpResp.GetGroup().GetGroupId()

	p4Pass := "PlayerFour!2026"
	p4Email := "e2e.player4@example.org"
	p4Reg := e2eRegisterUser(ctx, t, authClient, p4Email, p4Pass, "Chronicler Four", useradminv1.RegistrationRole_REGISTRATION_ROLE_PLAYER, policyDigest)
	p4Login := e2eLogin(ctx, t, authClient, p4Email, p4Pass)
	p4Actor := &commonv1.ActorContext{
		UserId:    p4Reg.GetUser().GetUserId(),
		Role:      commonv1.Role_ROLE_PLAYER,
		SessionId: p4Login.GetTokens().GetSessionId(),
	}

	invResp, err := groupClient.CreateInvitation(ctx, &useradminv1.CreateInvitationRequest{
		Actor:         gm1Actor,
		GroupId:       groupIDPB,
		InviteeUserId: p3Reg.GetUser().GetUserId(),
	})
	if err != nil {
		t.Fatalf("CreateInvitation(p3): %v", err)
	}
	if _, sciAccErr := groupClient.AcceptInvitation(ctx, &useradminv1.AcceptInvitationRequest{
		Actor:       sciActor,
		InviteToken: invResp.GetInviteToken(),
	}); status.Code(sciAccErr) != codes.PermissionDenied {
		t.Fatalf("SCIENTIST AcceptInvitation status = %v, want PermissionDenied", sciAccErr)
	}
	if _, accErr := groupClient.AcceptInvitation(ctx, &useradminv1.AcceptInvitationRequest{
		Actor:       p3Actor,
		InviteToken: invResp.GetInviteToken(),
	}); accErr != nil {
		t.Fatalf("AcceptInvitation(p3): %v", accErr)
	}
	invResp2, err := groupClient.CreateInvitation(ctx, &useradminv1.CreateInvitationRequest{
		Actor:         gm1Actor,
		GroupId:       groupIDPB,
		InviteeUserId: p4Reg.GetUser().GetUserId(),
	})
	if err != nil {
		t.Fatalf("CreateInvitation(p4): %v", err)
	}
	if _, accErr2 := groupClient.AcceptInvitation(ctx, &useradminv1.AcceptInvitationRequest{
		Actor:       p4Actor,
		InviteToken: invResp2.GetInviteToken(),
	}); accErr2 != nil {
		t.Fatalf("AcceptInvitation(p4): %v", accErr2)
	}

	char1, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID(1): %v", err)
	}
	char2, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID(2): %v", err)
	}
	if _, selErr := groupClient.SelectGroupCharacter(ctx, &useradminv1.SelectGroupCharacterRequest{
		Actor:       p3Actor,
		GroupId:     groupIDPB,
		CharacterId: &commonv1.Uuid{Value: char1.String()},
	}); selErr != nil {
		t.Fatalf("SelectGroupCharacter(p3): %v", selErr)
	}
	// Duplicate character selection by p4 inside the same Group fails unique constraint (AlreadyExists).
	if _, dupErr := groupClient.SelectGroupCharacter(ctx, &useradminv1.SelectGroupCharacterRequest{
		Actor:       p4Actor,
		GroupId:     groupIDPB,
		CharacterId: &commonv1.Uuid{Value: char1.String()},
	}); status.Code(dupErr) != codes.AlreadyExists {
		t.Fatalf("duplicate character seat status = %v, want AlreadyExists", dupErr)
	}
	if _, selErr2 := groupClient.SelectGroupCharacter(ctx, &useradminv1.SelectGroupCharacterRequest{
		Actor:       p4Actor,
		GroupId:     groupIDPB,
		CharacterId: &commonv1.Uuid{Value: char2.String()},
	}); selErr2 != nil {
		t.Fatalf("SelectGroupCharacter(p4): %v", selErr2)
	}

	if _, startErr := groupClient.StartGroup(ctx, &useradminv1.StartGroupRequest{
		Actor:        gm1Actor,
		GroupId:      groupIDPB,
		SimStartDate: &commonv1.SimDate{Year: 1922, Month: 6, Day: 1},
	}); startErr != nil {
		t.Fatalf("StartGroup: %v", startErr)
	}

	// 11. AuthorizeAction & Concept §2.10 two-character AuthorizeSimulationStart.
	authzAllowSci, err := authzClient.AuthorizeAction(ctx, &useradminv1.AuthorizeActionRequest{
		Actor:  sciActor,
		Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_STATS_READ_OBSERVATORY,
	})
	if err != nil || !authzAllowSci.GetAllowed() {
		t.Fatalf("AuthorizeAction(SCIENTIST stats) = (%+v, %v)", authzAllowSci, err)
	}
	authzDenySci, err := authzClient.AuthorizeAction(ctx, &useradminv1.AuthorizeActionRequest{
		Actor:  sciActor,
		Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SHEET_READ_CHARACTER,
	})
	if err != nil || authzDenySci.GetAllowed() {
		t.Fatalf("AuthorizeAction(SCIENTIST sheets) = (%+v, %v), want denied", authzDenySci, err)
	}

	simGroupAllow, err := authzClient.AuthorizeSimulationStart(ctx, &useradminv1.AuthorizeSimulationStartRequest{
		Actor:             gm1Actor,
		Scope:             commonv1.SimulationScope_SIMULATION_SCOPE_GROUP,
		GroupId:           groupIDPB,
		MaleCharacterId:   &commonv1.Uuid{Value: char1.String()},
		FemaleCharacterId: &commonv1.Uuid{Value: char2.String()},
	})
	if err != nil || !simGroupAllow.GetAllowed() {
		t.Fatalf("AuthorizeSimulationStart(GROUP GM) = (%+v, %v)", simGroupAllow, err)
	}
	if _, sameCharErr := authzClient.AuthorizeSimulationStart(ctx, &useradminv1.AuthorizeSimulationStartRequest{
		Actor:             p3Actor,
		Scope:             commonv1.SimulationScope_SIMULATION_SCOPE_PLAYER_STANDALONE,
		MaleCharacterId:   &commonv1.Uuid{Value: char1.String()},
		FemaleCharacterId: &commonv1.Uuid{Value: char1.String()},
	}); status.Code(sameCharErr) != codes.InvalidArgument {
		t.Fatalf("AuthorizeSimulationStart(identical chars) status = %v, want InvalidArgument", sameCharErr)
	}
	simStandaloneAllow, err := authzClient.AuthorizeSimulationStart(ctx, &useradminv1.AuthorizeSimulationStartRequest{
		Actor:             p3Actor,
		Scope:             commonv1.SimulationScope_SIMULATION_SCOPE_PLAYER_STANDALONE,
		MaleCharacterId:   &commonv1.Uuid{Value: char1.String()},
		FemaleCharacterId: &commonv1.Uuid{Value: char2.String()},
	})
	if err != nil || !simStandaloneAllow.GetAllowed() {
		t.Fatalf("AuthorizeSimulationStart(PLAYER_STANDALONE) = (%+v, %v)", simStandaloneAllow, err)
	}

	// 12. EcoPolicyService & active presence counts.
	adminActor = stepUpAdmin()
	if _, ecoUpdErr := ecoClient.UpdateEcoModePolicy(ctx, &useradminv1.UpdateEcoModePolicyRequest{
		Actor:   adminActor,
		Profile: commonv1.EcoModeProfile_ECO_MODE_PROFILE_BALANCED,
		TierOverrides: []*useradminv1.EcoTierOverride{
			{Tier: commonv1.EcoTier_ECO_TIER_CHAT, IdleCooldown: durationpb.New(10 * time.Minute)},
		},
		Rationale: "E2E balanced Eco Modus policy",
	}); ecoUpdErr != nil {
		t.Fatalf("UpdateEcoModePolicy: %v", ecoUpdErr)
	}
	if _, pinErr := ecoClient.PinTierAwake(ctx, &useradminv1.PinTierAwakeRequest{
		Actor:         adminActor,
		Tier:          commonv1.EcoTier_ECO_TIER_STATISTICS,
		PinAwakeUntil: timestamppb.New(clockFn().Add(2 * time.Hour)),
		Reason:        "E2E cohort analysis window",
	}); pinErr != nil {
		t.Fatalf("PinTierAwake: %v", pinErr)
	}
	presResp, err := ecoClient.GetActiveRolePresence(ctx, &useradminv1.GetActiveRolePresenceRequest{})
	if err != nil || len(presResp.GetRoleCounts()) != 4 || presResp.GetActiveGroupCount() != 1 {
		t.Fatalf("GetActiveRolePresence = (%+v, %v), want 4 roles & 1 active group", presResp, err)
	}

	// 13. RevokeGameMasterRole (pauses Group) -> ReassignPausedGroupGm -> BanUser(GM2) -> pauses Group & emits user.session.revoked.
	revGMResp, err := govClient.RevokeGameMasterRole(ctx, &useradminv1.RevokeGameMasterRoleRequest{
		Actor:        adminActor,
		TargetUserId: p1Reg.GetUser().GetUserId(),
		Rationale:    "GM1 stepping down",
	})
	if err != nil || len(revGMResp.GetPausedGroupIds()) != 1 {
		t.Fatalf("RevokeGameMasterRole = (%+v, %v)", revGMResp, err)
	}
	if _, reassErr := govClient.ReassignPausedGroupGm(ctx, &useradminv1.ReassignPausedGroupGmRequest{
		Actor:               adminActor,
		GroupId:             groupIDPB,
		NewGameMasterUserId: gm2Actor.GetUserId(),
		Rationale:           "Handing campaign to GM2",
	}); reassErr != nil {
		t.Fatalf("ReassignPausedGroupGm: %v", reassErr)
	}
	banResp, err := govClient.BanUser(ctx, &useradminv1.BanUserRequest{
		Actor:        adminActor,
		TargetUserId: gm2Actor.GetUserId(),
		Reason:       "E2E policy violation",
	})
	if err != nil || len(banResp.GetPausedGroupIds()) != 1 {
		t.Fatalf("BanUser(GM2) = (%+v, %v)", banResp, err)
	}
	if _, bannedLoginErr := authClient.Login(ctx, &useradminv1.LoginRequest{
		Email:    p2Email,
		Password: p2Pass,
	}); status.Code(bannedLoginErr) != codes.Unauthenticated {
		t.Fatalf("banned login status = %v, want Unauthenticated", bannedLoginErr)
	}
	if bannedAuthz, authzErr := authzClient.AuthorizeAction(ctx, &useradminv1.AuthorizeActionRequest{
		Actor:  gm2Actor,
		Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SHEET_READ_CHARACTER,
	}); authzErr != nil || bannedAuthz.GetAllowed() {
		t.Fatalf("banned AuthorizeAction = (%+v, %v), want denied", bannedAuthz, authzErr)
	}

	// 14. Full EU GDPR Lifecycle over real gRPC, PG19, NATS, and `user-admin gdpr-sweep`:
	//     consents, Art. 16 email rectification, Art. 15/20 encrypted export (zero secrets/3rd-party PII),
	//     Art. 18 restriction + PRIVACY_ONLY, Art. 21 objection + resolution,
	//     Art. 17 cancellation -> scheduled erasure -> crypto-shredding -> email_bidx release,
	//     banned-user Art. 17(3)(e) partial retention + expiry purge.
	if _, cErr := gdprClient.UpdateConsent(ctx, &useradminv1.UpdateConsentRequest{
		Actor:   p3Actor,
		Purpose: useradminv1.ConsentPurpose_CONSENT_PURPOSE_OPTIONAL_COMMUNITY_DISPLAY,
		Granted: true,
		Source:  useradminv1.ConsentSource_CONSENT_SOURCE_ACCOUNT_PRIVACY_UI,
	}); cErr != nil {
		t.Fatalf("UpdateConsent(grant): %v", cErr)
	}
	advanceClock(time.Second)
	if _, cErr := gdprClient.UpdateConsent(ctx, &useradminv1.UpdateConsentRequest{
		Actor:   p3Actor,
		Purpose: useradminv1.ConsentPurpose_CONSENT_PURPOSE_OPTIONAL_COMMUNITY_DISPLAY,
		Granted: false,
		Source:  useradminv1.ConsentSource_CONSENT_SOURCE_ACCOUNT_PRIVACY_UI,
	}); cErr != nil {
		t.Fatalf("UpdateConsent(withdraw): %v", cErr)
	}

	// Art. 16 email rectification.
	p3RectEmail := "e2e.player3.rectified@example.org"
	if _, reqEmailErr := userClient.RequestEmailChange(ctx, &useradminv1.RequestEmailChangeRequest{
		Actor:           p3Actor,
		NewEmail:        p3RectEmail,
		CurrentPassword: p3Pass,
	}); reqEmailErr != nil {
		t.Fatalf("RequestEmailChange: %v", reqEmailErr)
	}
	confEmailResp, err := userClient.ConfirmEmailChange(ctx, &useradminv1.ConfirmEmailChangeRequest{
		Actor:       p3Actor,
		ChangeToken: captures.lastEmailChangeToken(),
	})
	if err != nil || confEmailResp.GetUser().GetEmail() != p3RectEmail {
		t.Fatalf("ConfirmEmailChange = (%+v, %v)", confEmailResp, err)
	}

	// Art. 15/20 export bundle + zero secrets/third-party PII verification.
	expResp, err := gdprClient.RequestDataExport(ctx, &useradminv1.RequestDataExportRequest{
		Actor:           p3Actor,
		CurrentPassword: p3Pass,
	})
	if err != nil {
		t.Fatalf("RequestDataExport: %v", err)
	}
	dlResp, err := gdprClient.DownloadDataExport(ctx, &useradminv1.DownloadDataExportRequest{
		Actor:     p3Actor,
		RequestId: expResp.GetRequest().GetRequestId(),
	})
	if err != nil || !json.Valid(dlResp.GetPayloadJson()) {
		t.Fatalf("DownloadDataExport = (%v, valid=%v)", err, json.Valid(dlResp.GetPayloadJson()))
	}
	exportJSON := string(dlResp.GetPayloadJson())
	if !strings.Contains(exportJSON, p3RectEmail) ||
		strings.Contains(exportJSON, p3Pass) ||
		strings.Contains(exportJSON, p1Email) ||
		strings.Contains(exportJSON, adminEmail) ||
		strings.Contains(exportJSON, "password_hash") {
		t.Fatalf("GDPR export bundle failed PII/secret isolation check")
	}

	// Save encrypted email_enc & export payload_enc ciphertexts before erasure to prove post-shred undecryptability.
	p3UUID, err := uuid.ParseUserID(p3Reg.GetUser().GetUserId().GetValue())
	if err != nil {
		t.Fatalf("ParseUserID(p3): %v", err)
	}
	var savedEmailEnc, savedExportEnc []byte
	var exportArtID uuid.UUID
	if qErr := appPool.QueryRow(ctx, `SELECT email_enc FROM user_admin.users WHERE id = $1`, p3UUID).Scan(&savedEmailEnc); qErr != nil {
		t.Fatalf("select p3 email_enc before erasure: %v", qErr)
	}
	if qErr := appPool.QueryRow(ctx, `SELECT id, payload_enc FROM user_admin.gdpr_export_artifacts WHERE request_id = $1`, expResp.GetRequest().GetRequestId().GetValue()).Scan(&exportArtID, &savedExportEnc); qErr != nil {
		t.Fatalf("select p3 export artifact before erasure: %v", qErr)
	}

	// Art. 18 processing restriction -> login returns PRIVACY_ONLY -> lift restriction.
	if _, restErr := gdprClient.RestrictProcessing(ctx, &useradminv1.RestrictProcessingRequest{
		Actor:     p3Actor,
		Ground:    useradminv1.ProcessingRestrictionGround_PROCESSING_RESTRICTION_GROUND_ACCURACY_CONTESTED,
		Statement: "Reviewing campaign metadata accuracy",
	}); restErr != nil {
		t.Fatalf("RestrictProcessing: %v", restErr)
	}
	p3PrivLogin := e2eLogin(ctx, t, authClient, p3RectEmail, p3Pass)
	if p3PrivLogin.GetTokens().GetSessionScope() != useradminv1.SessionScope_SESSION_SCOPE_PRIVACY_ONLY {
		t.Fatalf("RESTRICTED login scope = %v, want PRIVACY_ONLY", p3PrivLogin.GetTokens().GetSessionScope())
	}
	p3PrivActor := &commonv1.ActorContext{
		UserId:    p3Reg.GetUser().GetUserId(),
		Role:      commonv1.Role_ROLE_PLAYER,
		SessionId: p3PrivLogin.GetTokens().GetSessionId(),
	}
	privAllow, err := authzClient.AuthorizeAction(ctx, &useradminv1.AuthorizeActionRequest{
		Actor:  p3PrivActor,
		Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_GDPR_SELF_SERVICE,
	})
	if err != nil || !privAllow.GetAllowed() {
		t.Fatalf("PRIVACY_ONLY GDPR_SELF_SERVICE = (%+v, %v)", privAllow, err)
	}
	privDeny, err := authzClient.AuthorizeAction(ctx, &useradminv1.AuthorizeActionRequest{
		Actor:  p3PrivActor,
		Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SHEET_READ_CHARACTER,
	})
	if err != nil || privDeny.GetAllowed() {
		t.Fatalf("PRIVACY_ONLY SHEETS_VIEW = (%+v, %v), want denied", privDeny, err)
	}
	if _, liftErr := gdprClient.LiftProcessingRestriction(ctx, &useradminv1.LiftProcessingRestrictionRequest{
		Actor: p3PrivActor,
	}); liftErr != nil {
		t.Fatalf("LiftProcessingRestriction: %v", liftErr)
	}

	// Art. 21 objection + admin resolution.
	objResp, err := gdprClient.SubmitProcessingObjection(ctx, &useradminv1.SubmitProcessingObjectionRequest{
		Actor:          p3PrivActor,
		ObjectionScope: useradminv1.ObjectionScope_OBJECTION_SCOPE_COMMUNITY_ALMANAC_ATTRIBUTION,
		Statement:      "Objecting to almanac attribution",
	})
	if err != nil {
		t.Fatalf("SubmitProcessingObjection: %v", err)
	}
	adminActor = stepUpAdmin()
	if _, resErr := gdprClient.AdminResolveGdprRequest(ctx, &useradminv1.AdminResolveGdprRequestRequest{
		Actor:            adminActor,
		RequestId:        objResp.GetRequest().GetRequestId(),
		ResolutionStatus: useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_COMPLETED,
		Rationale:        "Objection honored",
	}); resErr != nil {
		t.Fatalf("AdminResolveGdprRequest: %v", resErr)
	}

	// Art. 17 grace-period cancellation -> re-request -> gdpr-sweep --dry-run -> gdpr-sweep --once crypto-shredding.
	eraseCancelResp, err := gdprClient.RequestAccountErasure(ctx, &useradminv1.RequestAccountErasureRequest{
		Actor:               p3PrivActor,
		CurrentPassword:     p3Pass,
		ConfirmIrreversible: true,
	})
	if err != nil {
		t.Fatalf("RequestAccountErasure(1): %v", err)
	}
	if _, cancErr := gdprClient.CancelAccountErasure(ctx, &useradminv1.CancelAccountErasureRequest{
		Actor:     p3PrivActor,
		RequestId: eraseCancelResp.GetRequest().GetRequestId(),
	}); cancErr != nil {
		t.Fatalf("CancelAccountErasure: %v", cancErr)
	}
	p3Relogin := e2eLogin(ctx, t, authClient, p3RectEmail, p3Pass)
	p3EraseActor := &commonv1.ActorContext{
		UserId:    p3Reg.GetUser().GetUserId(),
		Role:      commonv1.Role_ROLE_PLAYER,
		SessionId: p3Relogin.GetTokens().GetSessionId(),
	}
	erase2Resp, err := gdprClient.RequestAccountErasure(ctx, &useradminv1.RequestAccountErasureRequest{
		Actor:               p3EraseActor,
		CurrentPassword:     p3Pass,
		ConfirmIrreversible: true,
	})
	if err != nil {
		t.Fatalf("RequestAccountErasure(2): %v", err)
	}

	// Banned-user Art. 17(3)(e) partial retention via AdminFulfillBannedUserDsr.
	adminActor = stepUpAdmin()
	bannedDsr, err := gdprClient.AdminFulfillBannedUserDsr(ctx, &useradminv1.AdminFulfillBannedUserDsrRequest{
		Actor:                 adminActor,
		TargetUserId:          gm2Actor.GetUserId(),
		RequestType:           useradminv1.GdprRequestType_GDPR_REQUEST_TYPE_ERASURE,
		VerificationReference: "E2E-DPO-2026-88",
		LegalHoldBasis:        useradminv1.LegalHoldBasis_LEGAL_HOLD_BASIS_ART_17_3_E_ABUSE_PREVENTION,
		Rationale:             "Verified offline Art. 17 erasure with 365d ban hold",
	})
	if err != nil || bannedDsr.GetRequest().GetStatus() != useradminv1.GdprRequestStatus_GDPR_REQUEST_STATUS_PARTIALLY_RETAINED_LEGAL_HOLD {
		t.Fatalf("AdminFulfillBannedUserDsr = (%+v, %v)", bannedDsr, err)
	}

	// Advance +73h (before 7d erasure grace period) -> verify `--dry-run` reports 1 expired export
	// without mutating DB, then real `gdpr-sweep --once` purges >72h export artifact & blocks re-download.
	advanceClock(73 * time.Hour)
	cliOut.Reset()
	if dryExpErr := runGdprSweepWithClock(ctx, []string{"--once", "--dry-run"}, &cliOut, buildInfo, clockFn); dryExpErr != nil {
		t.Fatalf("runGdprSweepWithClock(+73h --dry-run): %v", dryExpErr)
	}
	if !strings.Contains(cliOut.String(), "dry_run=true") ||
		!strings.Contains(cliOut.String(), "executed_erasures=0") ||
		!strings.Contains(cliOut.String(), "purged_exports=1") {
		t.Fatalf("+73h dry-run gdpr-sweep output = %q", cliOut.String())
	}
	cliOut.Reset()
	if sweepExpErr := runGdprSweepWithClock(ctx, []string{"--once"}, &cliOut, buildInfo, clockFn); sweepExpErr != nil {
		t.Fatalf("runGdprSweepWithClock(+73h --once): %v", sweepExpErr)
	}
	if !strings.Contains(cliOut.String(), "dry_run=false") ||
		!strings.Contains(cliOut.String(), "executed_erasures=0") ||
		!strings.Contains(cliOut.String(), "purged_exports=1") {
		t.Fatalf("+73h real gdpr-sweep output = %q", cliOut.String())
	}
	if _, dlExpiredErr := gdprClient.DownloadDataExport(ctx, &useradminv1.DownloadDataExportRequest{
		Actor:     p3EraseActor,
		RequestId: expResp.GetRequest().GetRequestId(),
	}); dlExpiredErr == nil {
		t.Fatalf("DownloadDataExport after >72h purge unexpectedly succeeded")
	}

	// Advance +5d more (+8d total) -> verify `gdpr-sweep --once --dry-run` counts 1 due erasure without
	// mutating DB, then real `gdpr-sweep --once` executes Phase B crypto-shredding.
	advanceClock(5 * 24 * time.Hour)
	cliOut.Reset()
	if dryErr := runGdprSweepWithClock(ctx, []string{"--once", "--dry-run"}, &cliOut, buildInfo, clockFn); dryErr != nil {
		t.Fatalf("runGdprSweepWithClock(--dry-run): %v", dryErr)
	}
	if !strings.Contains(cliOut.String(), "dry_run=true") ||
		!strings.Contains(cliOut.String(), "executed_erasures=1") {
		t.Fatalf("dry-run gdpr-sweep output = %q", cliOut.String())
	}

	// Real `gdpr-sweep --once` executes Phase B crypto-shredding.
	cliOut.Reset()
	if sweepErr := runGdprSweepWithClock(ctx, []string{"--once"}, &cliOut, buildInfo, clockFn); sweepErr != nil {
		t.Fatalf("runGdprSweepWithClock(--once): %v", sweepErr)
	}
	if !strings.Contains(cliOut.String(), "dry_run=false") ||
		!strings.Contains(cliOut.String(), "executed_erasures=1") {
		t.Fatalf("real gdpr-sweep output = %q", cliOut.String())
	}

	// Confirm user_erasure_keys SHREDDED, saved ciphertexts permanently undecryptable, and email_bidx released!
	keyAfter, err := erasureKeyRepo.Get(ctx, appPool, p3UUID)
	if err != nil || keyAfter.Status != domain.ErasureKeyStatusShredded || len(keyAfter.WrappedUserDEK) != 0 {
		t.Fatalf("p3 user_erasure_keys = (%+v, %v), want SHREDDED", keyAfter, err)
	}
	if _, decEmailErr := erasureKeyMgr.OpenUserPII(ctx, p3UUID, uacrypto.PIIColumnUserEmail, p3UUID.UUID(), savedEmailEnc); !errors.Is(decEmailErr, uacrypto.ErrUserKeyShredded) {
		t.Fatalf("OpenUserPII(email_enc) after shred err = %v, want ErrUserKeyShredded", decEmailErr)
	}
	if _, decExpErr := erasureKeyMgr.OpenUserPII(ctx, p3UUID, uacrypto.PIIColumnGdprExportPayload, exportArtID, savedExportEnc); !errors.Is(decExpErr, uacrypto.ErrUserKeyShredded) {
		t.Fatalf("OpenUserPII(payload_enc) after shred err = %v, want ErrUserKeyShredded", decExpErr)
	}
	if _, reRegErr := authClient.Register(ctx, &useradminv1.RegisterRequest{
		Email:                      p3RectEmail,
		Password:                   "RebornP3Pass!2026",
		DisplayName:                "Reborn Chronicler",
		RegistrationRole:           useradminv1.RegistrationRole_REGISTRATION_ROLE_PLAYER,
		PrivacyPolicyVersion:       new("2026.12-v1"),
		PrivacyPolicyContentSha384: new(policyDigest),
		AgeThresholdAttested:       new(true),
	}); reRegErr != nil {
		t.Fatalf("re-registration with freed email_bidx failed: %v", reRegErr)
	}
	_ = erase2Resp

	// Advance past 365d ban hold -> gdpr-sweep clears expired user_bans hold and stale sessions.
	advanceClock(360 * 24 * time.Hour)
	cliOut.Reset()
	if sweepErr2 := runGdprSweepWithClock(ctx, []string{"--once"}, &cliOut, buildInfo, clockFn); sweepErr2 != nil {
		t.Fatalf("runGdprSweepWithClock(366d): %v", sweepErr2)
	}
	if !strings.Contains(cliOut.String(), "cleared_ban_holds=1") {
		t.Fatalf("366d gdpr-sweep output = %q, want cleared_ban_holds=1", cliOut.String())
	}

	// 15. Verify NATS JetStream USERS_GOVERNANCE received all critical domain events.
	e2eAssertJetStreamSubjects(t, govConsumer, []string{
		service.SubjectSystemBootstrapCompleted,
		service.SubjectUserRegistered,
		service.SubjectUserSessionStarted,
		service.SubjectUserSessionRevoked,
		service.SubjectUserGmRoleRevoked,
		service.SubjectUserBanned,
		service.SubjectGroupStarted,
		service.SubjectEcoConfigUpdated,
		service.SubjectUserConsentUpdated,
		service.SubjectUserProfileRectified,
		service.SubjectUserGdprObjectionSubmitted,
		service.SubjectUserGdprRequestResolved,
		service.SubjectUserGdprErasureRequested,
		service.SubjectUserGdprErasureCancelled,
		service.SubjectUserGdprErasureCompleted,
	})

	// 16. Verify zero plaintext persistence across all encrypted columns and zero-PII audit_logs.
	sensitiveNeedles := []string{
		adminEmail,
		p1Email,
		p2Email,
		p3Email,
		p3RectEmail,
		p4Email,
		sciEmail,
		adminBootPass,
		adminRotatedPass,
		adminRecoverPass,
		p1Pass,
		p2Pass,
		p3Pass,
		p4Pass,
		sciPass,
		"Chronicler One",
		"Chronicler Four",
		"Dr Ada Mendel",
		"198.51.100",
		"203.0.113",
		"Confidential GM notes",
	}
	e2eVerifyZeroPlaintextAndZeroPIIAudits(ctx, t, appPool, auditRecorder, sensitiveNeedles)

	// 17. Trigger SIGTERM graceful drain and verify clean shutdown.
	if killErr := syscall.Kill(os.Getpid(), syscall.SIGTERM); killErr != nil {
		t.Fatalf("syscall.Kill(SIGTERM): %v", killErr)
	}
	select {
	case serveErr := <-serveErrCh:
		if serveErr != nil {
			t.Fatalf("user-admin serve returned error on SIGTERM: %v", serveErr)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting for SIGTERM graceful drain")
	}
}

func e2eRegisterUser(
	ctx context.Context,
	t *testing.T,
	authClient useradminv1.AuthServiceClient,
	email, password, displayName string,
	role useradminv1.RegistrationRole,
	policyDigest string,
) *useradminv1.RegisterResponse {
	t.Helper()
	resp, err := authClient.Register(ctx, &useradminv1.RegisterRequest{
		Email:                      email,
		Password:                   password,
		DisplayName:                displayName,
		RegistrationRole:           role,
		PrivacyPolicyVersion:       new("2026.12-v1"),
		PrivacyPolicyContentSha384: new(policyDigest),
		AgeThresholdAttested:       new(true),
	})
	if err != nil {
		t.Fatalf("Register(%s): %v", email, err)
	}
	return resp
}

func e2eLogin(
	ctx context.Context,
	t *testing.T,
	authClient useradminv1.AuthServiceClient,
	email, password string,
) *useradminv1.LoginResponse {
	t.Helper()
	resp, err := authClient.Login(ctx, &useradminv1.LoginRequest{
		Email:    email,
		Password: password,
	})
	if err != nil || resp.GetTokens() == nil {
		t.Fatalf("Login(%s) = (%+v, %v)", email, resp, err)
	}
	return resp
}

func e2eAssertHTTP200(ctx context.Context, t *testing.T, client *http.Client, targetURL string) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, http.NoBody)
	if err != nil {
		t.Fatalf("NewRequest(%s): %v", targetURL, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", targetURL, err)
	}
	_, readErr := io.Copy(io.Discard, resp.Body)
	closeErr := resp.Body.Close()
	if readErr != nil || closeErr != nil {
		t.Fatalf("close body(%s): read=%v close=%v", targetURL, readErr, closeErr)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s status = %d, want 200", targetURL, resp.StatusCode)
	}
}

func e2eAssertJWTZeroPII(t *testing.T, tokenStr string, forbidden ...string) {
	t.Helper()
	parts := strings.Split(tokenStr, ".")
	if len(parts) != 3 {
		t.Fatalf("invalid compact JWT format")
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode JWT payload: %v", err)
	}
	payloadLower := strings.ToLower(string(payloadBytes))
	for _, needle := range forbidden {
		if strings.Contains(payloadLower, strings.ToLower(needle)) {
			t.Fatalf("JWT claims leaked forbidden value %q", needle)
		}
	}
}

func e2eExtractTOTPSecret(t *testing.T, otpauthURI string) []byte {
	t.Helper()
	parsed, err := url.Parse(otpauthURI)
	if err != nil {
		t.Fatalf("url.Parse(%q): %v", otpauthURI, err)
	}
	raw := strings.ToUpper(strings.TrimRight(parsed.Query().Get("secret"), "="))
	if raw == "" {
		t.Fatalf("missing secret parameter in %q", otpauthURI)
	}
	out, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(raw)
	if err != nil {
		t.Fatalf("decode base32 TOTP secret: %v", err)
	}
	return out
}

func e2eAssertJetStreamSubjects(
	t *testing.T,
	consumer jetstream.Consumer,
	required []string,
) {
	t.Helper()
	remaining := make(map[string]struct{}, len(required))
	for _, subj := range required {
		remaining[subj] = struct{}{}
	}
	deadline := time.Now().Add(20 * time.Second)
	for len(remaining) > 0 && time.Now().Before(deadline) {
		msg, err := consumer.Next(jetstream.FetchMaxWait(time.Second))
		if err != nil {
			continue
		}
		if ackErr := msg.Ack(); ackErr != nil {
			t.Fatalf("msg.Ack(): %v", ackErr)
		}
		var env commonv1.EventEnvelope
		if unmarshalErr := proto.Unmarshal(msg.Data(), &env); unmarshalErr != nil {
			t.Fatalf("proto.Unmarshal(EventEnvelope): %v", unmarshalErr)
		}
		delete(remaining, env.GetSubject())
	}
	if len(remaining) > 0 {
		missing := make([]string, 0, len(remaining))
		for s := range remaining {
			missing = append(missing, s)
		}
		t.Fatalf("did not observe expected NATS USERS_GOVERNANCE subjects before deadline: %v", missing)
	}
}

func e2eVerifyZeroPlaintextAndZeroPIIAudits(
	ctx context.Context,
	t *testing.T,
	pool *pgxpool.Pool,
	auditRecorder *repository.AuditRecorder,
	needles []string,
) {
	t.Helper()

	checkBlob := func(contextLabel string, raw []byte) {
		if len(raw) == 0 {
			return
		}
		lower := strings.ToLower(string(raw))
		for _, needle := range needles {
			if strings.Contains(lower, strings.ToLower(needle)) {
				t.Fatalf("plaintext leak of %q detected in %s", needle, contextLabel)
			}
		}
	}

	// Verify encrypted BYTEA columns across users & user_bans & outbox_events & gdpr_requests.
	rows, err := pool.Query(ctx, `SELECT status, email_enc, display_name_enc, password_hash_enc FROM user_admin.users`)
	if err != nil {
		t.Fatalf("query users ciphertexts: %v", err)
	}
	for rows.Next() {
		var (
			rowStatus                string
			emailEnc, dispEnc, pwEnc []byte
		)
		if scanErr := rows.Scan(&rowStatus, &emailEnc, &dispEnc, &pwEnc); scanErr != nil {
			rows.Close()
			t.Fatalf("scan users ciphertexts: %v", scanErr)
		}
		checkBlob("users.email_enc", emailEnc)
		checkBlob("users.display_name_enc", dispEnc)
		checkBlob("users.password_hash_enc", pwEnc)
		if rowStatus != string(domain.AccountStatusDeleted) {
			for _, blob := range [][]byte{emailEnc, dispEnc, pwEnc} {
				if _, envErr := sharedcrypto.InspectEnvelope(blob); envErr != nil {
					rows.Close()
					t.Fatalf("users(%s) ciphertext not valid ppenc1 envelope: %v", rowStatus, envErr)
				}
			}
		}
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		rows.Close()
		t.Fatalf("iterate users ciphertexts: %v", rowsErr)
	}
	rows.Close()

	// Verify Tier 3 _ppenc JSONB masking in groups.simulation_config.
	grpRows, err := pool.Query(ctx, `SELECT simulation_config FROM user_admin.groups`)
	if err != nil {
		t.Fatalf("query groups.simulation_config: %v", err)
	}
	for grpRows.Next() {
		var cfgBytes []byte
		if scanErr := grpRows.Scan(&cfgBytes); scanErr != nil {
			grpRows.Close()
			t.Fatalf("scan groups.simulation_config: %v", scanErr)
		}
		checkBlob("groups.simulation_config", cfgBytes)
	}
	grpRows.Close()

	// Decrypt every audit_logs row and verify strictly zero PII and presence of governance events.
	auditRows, err := pool.Query(ctx, `
		SELECT id, action, old_state_enc, new_state_enc, metadata_enc
		FROM user_admin.audit_logs
	`)
	if err != nil {
		t.Fatalf("query user_admin.audit_logs: %v", err)
	}
	defer auditRows.Close()

	actions := make(map[string]struct{})
	for auditRows.Next() {
		var (
			rawID                  string
			action                 string
			oldEnc, newEnc, metEnc []byte
		)
		if scanErr := auditRows.Scan(&rawID, &action, &oldEnc, &newEnc, &metEnc); scanErr != nil {
			t.Fatalf("scan audit_logs: %v", scanErr)
		}
		actions[action] = struct{}{}
		checkBlob("audit_logs.old_state_enc("+action+")", oldEnc)
		checkBlob("audit_logs.new_state_enc("+action+")", newEnc)
		checkBlob("audit_logs.metadata_enc("+action+")", metEnc)

		aid, parseErr := uuid.ParseNonNil(rawID)
		if parseErr != nil {
			t.Fatalf("parse audit_logs.id: %v", parseErr)
		}
		opened, openErr := auditRecorder.OpenStates(ctx, aid, oldEnc, newEnc, metEnc)
		if openErr != nil {
			t.Fatalf("OpenStates(%s): %v", action, openErr)
		}
		openedBytes, marshalErr := json.Marshal(opened)
		if marshalErr != nil {
			t.Fatalf("marshal decrypted audit %s: %v", action, marshalErr)
		}
		checkBlob("decrypted audit_logs("+action+")", openedBytes)
	}
	if rowsErr := auditRows.Err(); rowsErr != nil {
		t.Fatalf("iterate audit_logs: %v", rowsErr)
	}

	for _, wantAction := range []string{
		"BOOTSTRAP_REPLAY_REJECTED",
		"REGISTRATION_PRIVILEGE_REJECTED",
		"SYSTEM_ADMIN_BOOTSTRAPPED",
		"SYSTEM_ADMIN_BREAK_GLASS_MFA_RESET",
		"AUTH_TOKEN_REUSE_DETECTED",
	} {
		if _, ok := actions[wantAction]; !ok {
			t.Fatalf("missing expected audit action %q in user_admin.audit_logs", wantAction)
		}
	}
}

func e2eStartPostgres19(ctx context.Context, t *testing.T, superSecret string) (host string, port int, cleanup func()) {
	t.Helper()
	return e2eStartExposedContainer(
		ctx,
		t,
		"postgres:19-alpine",
		"5432/tcp",
		testcontainers.WithEnv(map[string]string{
			"POSTGRES_DB":          "princesspink",
			"POSTGRES_USER":        "postgres",
			"POSTGRES_PASSWORD":    superSecret,
			"POSTGRES_INITDB_ARGS": "--data-checksums --encoding=UTF8 --locale=C.UTF-8",
		}),
		testcontainers.WithCmd(
			"postgres",
			"-c", "io_method=worker",
			"-c", "io_min_workers=2",
			"-c", "io_max_workers=4",
		),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(90*time.Second),
		),
	)
}

func e2eStartNATSJetStream(ctx context.Context, t *testing.T) (natsURL string, cleanup func()) {
	t.Helper()
	h, port, done := e2eStartExposedContainer(
		ctx,
		t,
		"nats:2-alpine",
		"4222/tcp",
		testcontainers.WithCmd("-js", "-sd", "/tmp/jetstream"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("Server is ready").WithStartupTimeout(60*time.Second),
		),
	)
	return fmt.Sprintf("nats://%s:%d", h, port), done
}

func e2eStartExposedContainer(
	ctx context.Context,
	t *testing.T,
	image string,
	tcpPort string,
	opts ...testcontainers.ContainerCustomizer,
) (host string, port int, cleanup func()) {
	t.Helper()
	allOpts := make([]testcontainers.ContainerCustomizer, 0, len(opts)+1)
	allOpts = append(allOpts, testcontainers.WithExposedPorts(tcpPort))
	allOpts = append(allOpts, opts...)
	ctr, err := testcontainers.Run(ctx, image, allOpts...)
	if err != nil {
		t.Fatalf("start %s container: %v", image, err)
	}
	host, err = ctr.Host(ctx)
	if err != nil {
		e2eTerminateContainer(t, ctr)
		t.Fatalf("%s host: %v", image, err)
	}
	mappedPort, err := ctr.MappedPort(ctx, tcpPort)
	if err != nil {
		e2eTerminateContainer(t, ctr)
		t.Fatalf("%s mapped port(%s): %v", image, tcpPort, err)
	}
	port, err = strconv.Atoi(mappedPort.Port())
	if err != nil {
		e2eTerminateContainer(t, ctr)
		t.Fatalf("%s parse port(%s): %v", image, mappedPort.Port(), err)
	}
	return host, port, func() {
		e2eTerminateContainer(t, ctr)
	}
}

func e2eTerminateContainer(t *testing.T, ctr testcontainers.Container) {
	t.Helper()
	if termErr := testcontainers.TerminateContainer(ctr); termErr != nil {
		t.Logf("terminate container: %v", termErr)
	}
}

func e2eConnectPool(ctx context.Context, t *testing.T, host string, port int, user, pass string) *pgxpool.Pool {
	t.Helper()
	pool, err := repository.NewPool(
		ctx,
		sharedcfg.PostgresConfig{
			Host:              host,
			Port:              port,
			Database:          "princesspink",
			User:              user,
			Password:          sharedcfg.NewSecret(pass),
			SSLMode:           "disable",
			AuthMode:          "password",
			IOMethod:          "worker",
			IOMinWorkers:      2,
			IOMaxWorkers:      4,
			MinConns:          0,
			MaxConns:          6,
			MaxConnLifetime:   5 * time.Minute,
			MaxConnIdleTime:   time.Minute,
			HealthCheckPeriod: 30 * time.Second,
			ConnectTimeout:    10 * time.Second,
			TLSMinVersion:     "1.3",
		},
		sharedcfg.EnvironmentLocal,
		sharedcfg.EncryptionConfig{AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM, TLSRequirePQ: true},
	)
	if err != nil {
		t.Fatalf("NewPool(%s): %v", user, err)
	}
	return pool
}

func e2eProvisionRoles(ctx context.Context, t *testing.T, superPool *pgxpool.Pool, migratorSecret, appSecret string) {
	t.Helper()
	initSQL := fmt.Sprintf(`
		CREATE ROLE user_admin_migrator LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '%s';
		CREATE ROLE user_admin_app      LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '%s';

		REVOKE ALL ON DATABASE princesspink FROM PUBLIC;
		GRANT CONNECT ON DATABASE princesspink TO user_admin_migrator, user_admin_app;

		CREATE SCHEMA IF NOT EXISTS user_admin AUTHORIZATION user_admin_migrator;
		REVOKE ALL ON SCHEMA user_admin FROM PUBLIC;
		GRANT USAGE, CREATE ON SCHEMA user_admin TO user_admin_migrator;
		GRANT USAGE ON SCHEMA user_admin TO user_admin_app;

		ALTER ROLE user_admin_migrator IN DATABASE princesspink SET search_path = user_admin;
		ALTER ROLE user_admin_app      IN DATABASE princesspink SET search_path = user_admin;

		ALTER DEFAULT PRIVILEGES FOR ROLE user_admin_migrator IN SCHEMA user_admin
			GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO user_admin_app;
		ALTER DEFAULT PRIVILEGES FOR ROLE user_admin_migrator IN SCHEMA user_admin
			GRANT USAGE, SELECT ON SEQUENCES TO user_admin_app;
	`, migratorSecret, appSecret)
	if _, err := superPool.Exec(ctx, initSQL); err != nil {
		t.Fatalf("provision least-privilege roles: %v", err)
	}
}

func e2eRandomHex(t *testing.T, numBytes int) string {
	t.Helper()
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	return hex.EncodeToString(buf)
}

func e2eWriteSecretFile(t *testing.T, dir, name, contents string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(contents), 0o600); err != nil {
		t.Fatalf("write secret %s: %v", p, err)
	}
	return p
}

func e2eReadFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file %s: %v", path, err)
	}
	return string(b)
}

func e2eReservePort(t *testing.T) int {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve loopback port: %v", err)
	}
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		_ = ln.Close() //nolint:errcheck // best-effort close on unexpected listener type
		t.Fatalf("unexpected listener address type %T", ln.Addr())
	}
	port := tcpAddr.Port
	if closeErr := ln.Close(); closeErr != nil {
		t.Fatalf("close reserved port listener: %v", closeErr)
	}
	return port
}
