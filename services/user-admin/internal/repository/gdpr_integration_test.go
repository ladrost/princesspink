// SPDX-License-Identifier: BSD-3-Clause

//go:build integration

package repository_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

type pg19Notifier struct {
	mu    sync.Mutex
	token string
}

func (n *pg19Notifier) DispatchEmailChangeVerification(_ context.Context, _ uuid.UserID, _, token string, _ time.Time) error {
	n.mu.Lock()
	n.token = token
	n.mu.Unlock()
	return nil
}

func (n *pg19Notifier) DispatchEmailChangeSecurityNotice(_ context.Context, _ uuid.UserID, _ string, _ time.Time) error {
	return nil
}

func (n *pg19Notifier) lastToken() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.token
}

func TestPG19GDPRConsentsEmailRectificationAndDataExport(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	env := startPG19IntegrationEnv(ctx, t)
	appPool := env.appPool
	txRunner := repository.NewPoolTransactor(appPool)
	consentRepo, err := repository.NewConsentRepository(appPool)
	if err != nil {
		t.Fatalf("NewConsentRepository: %v", err)
	}
	tokenRepo, err := repository.NewAuthTokenRepository(appPool)
	if err != nil {
		t.Fatalf("NewAuthTokenRepository: %v", err)
	}
	mfaRepo, err := repository.NewMFARepository(appPool)
	if err != nil {
		t.Fatalf("NewMFARepository: %v", err)
	}
	groupRepo, err := repository.NewGroupRepository(appPool, env.keyRing)
	if err != nil {
		t.Fatalf("NewGroupRepository: %v", err)
	}
	govRepo, err := repository.NewGovernanceRepository(appPool, env.keyRing)
	if err != nil {
		t.Fatalf("NewGovernanceRepository: %v", err)
	}
	gdprRepo, err := repository.NewGdprRepository(appPool, env.keyRing)
	if err != nil {
		t.Fatalf("NewGdprRepository: %v", err)
	}

	nowMu := sync.Mutex{}
	curNow := time.Now().UTC().Truncate(time.Microsecond)
	nowFn := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return curNow
	}
	advance := func(d time.Duration) {
		nowMu.Lock()
		curNow = curNow.Add(d)
		nowMu.Unlock()
	}

	cfg := svccfg.Config{
		JWT: svccfg.JWTConfig{
			Issuer:          "princesspink.user-admin",
			Audience:        "princesspink.edge",
			AccessTokenTTL:  10 * time.Minute,
			RefreshTokenTTL: 24 * time.Hour,
		},
		AuthPolicy: svccfg.AuthPolicyConfig{
			LockoutDuration:        15 * time.Minute,
			MFAStepUpMaxAge:        5 * time.Minute,
			SessionPresenceGrace:   2 * time.Minute,
			EmailVerificationTTL:   24 * time.Hour,
			PasswordResetTTL:       time.Hour,
			MFAChallengeTTL:        5 * time.Minute,
			PrewarmTTL:             90 * time.Second,
			MaxFailedLoginAttempts: 5,
			TOTPIssuer:             "PrincessPink",
			WebAuthnRPID:           "localhost",
			WebAuthnRPName:         "PrincessPink",
			WebAuthnAllowedOrigins: []string{"https://localhost"},
		},
		GDPR: svccfg.GDPRConfig{
			MinUserAgeYears:      16,
			ErasureGracePeriod:   168 * time.Hour,
			ExportTTL:            72 * time.Hour,
			ExportCooldown:       24 * time.Hour,
			SessionRetentionDays: 30,
			AuditRetentionDays:   730,
			BanHoldRetentionDays: 365,
		},
		Argon2: env.argonCfg,
	}

	signer, err := crypto.GenerateMLDSASigner(crypto.SigAlgMLDSA65, "pg19-gdpr-kid")
	if err != nil {
		t.Fatalf("GenerateMLDSASigner: %v", err)
	}
	jwtMgr, err := uacrypto.NewJWTManager(signer, cfg.JWT.Issuer, cfg.JWT.Audience, cfg.JWT.AccessTokenTTL, uacrypto.WithJWTClock(nowFn))
	if err != nil {
		t.Fatalf("NewJWTManager: %v", err)
	}
	t.Cleanup(jwtMgr.Zeroize)
	totpEngine, err := uacrypto.NewTOTPEngine(cfg.AuthPolicy.TOTPIssuer, env.keyRing)
	if err != nil {
		t.Fatalf("NewTOTPEngine: %v", err)
	}
	recoveryEngine, err := uacrypto.NewRecoveryCodeEngine(env.bidx.Ring(), env.pwHasher)
	if err != nil {
		t.Fatalf("NewRecoveryCodeEngine: %v", err)
	}

	notifier := &pg19Notifier{}

	authSvc, err := service.NewAuthService(service.AuthServiceDeps{
		Config:            cfg,
		ServiceVersion:    "0.1.0-pg19-test",
		ReadDB:            appPool,
		Transactor:        txRunner,
		Users:             env.userRepo,
		ErasureKeys:       env.erasureKeyRepo,
		Consents:          consentRepo,
		Tokens:            tokenRepo,
		Sessions:          env.sessionRepo,
		MFA:               mfaRepo,
		Audit:             env.auditStore,
		Outbox:            env.outboxStore,
		Passwords:         env.pwHasher,
		BlindIndex:        env.bidx,
		ErasureKeyManager: env.erasureKeyMgr,
		JWT:               jwtMgr,
		TOTP:              totpEngine,
		RecoveryCodes:     recoveryEngine,
		Now:               nowFn,
	})
	if err != nil {
		t.Fatalf("NewAuthService: %v", err)
	}
	userSvc, err := service.NewUserService(service.UserServiceDeps{
		Config:              cfg,
		ServiceVersion:      "0.1.0-pg19-test",
		ReadDB:              appPool,
		Transactor:          txRunner,
		Users:               env.userRepo,
		ErasureKeys:         env.erasureKeyRepo,
		Sessions:            env.sessionRepo,
		MFA:                 mfaRepo,
		Audit:               env.auditStore,
		Outbox:              env.outboxStore,
		Passwords:           env.pwHasher,
		BlindIndex:          env.bidx,
		EmailChangeTokens:   tokenRepo,
		EmailChangeNotifier: notifier,
		ErasureKeyManager:   env.erasureKeyMgr,
		JWT:                 jwtMgr,
		TOTP:                totpEngine,
		RecoveryCodes:       recoveryEngine,
		Now:                 nowFn,
	})
	if err != nil {
		t.Fatalf("NewUserService: %v", err)
	}
	gdprSvc, err := service.NewGdprService(service.GdprServiceDeps{
		Config:            cfg,
		ServiceVersion:    "0.1.0-pg19-test",
		ReadDB:            appPool,
		Transactor:        txRunner,
		Users:             env.userRepo,
		ErasureKeys:       env.erasureKeyRepo,
		Consents:          consentRepo,
		Sessions:          env.sessionRepo,
		MFA:               mfaRepo,
		Tokens:            tokenRepo,
		Groups:            groupRepo,
		Governance:        govRepo,
		Gdpr:              gdprRepo,
		Audit:             env.auditStore,
		Outbox:            env.outboxStore,
		Passwords:         env.pwHasher,
		TOTP:              totpEngine,
		ErasureKeyManager: env.erasureKeyMgr,
		Now:               nowFn,
	})
	if err != nil {
		t.Fatalf("NewGdprService: %v", err)
	}

	policyDigest := strings.Repeat("55", 48)
	regOut, err := authSvc.Register(ctx, service.RegisterInput{
		Email:                      "pg19.gdpr@example.org",
		Password:                   "Postgres19GdprPass!",
		DisplayName:                "PG19 GDPR Player",
		Role:                       domain.RolePlayer,
		PrivacyPolicyVersion:       "2026.12-v1",
		PrivacyPolicyContentSHA384: policyDigest,
		AgeThresholdAttested:       true,
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	loginOut, err := authSvc.Login(ctx, service.LoginInput{
		Email:    "pg19.gdpr@example.org",
		Password: "Postgres19GdprPass!",
		IPPrefix: "198.51.100.0/24",
	})
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	actor := service.Actor{UserID: regOut.User.ID, Role: domain.RolePlayer, SessionID: loginOut.Tokens.SessionID}

	// 1. Append consent updates & policy re-acknowledgment into PG19 user_admin.user_consents.
	advance(time.Second)
	if _, err := gdprSvc.UpdateConsent(ctx, service.UpdateConsentInput{
		Actor:   actor,
		Purpose: domain.ConsentPurposeOptionalCommunityDisplay,
		Granted: true,
	}); err != nil {
		t.Fatalf("UpdateConsent(grant): %v", err)
	}
	advance(time.Second)
	if _, err := gdprSvc.UpdateConsent(ctx, service.UpdateConsentInput{
		Actor:   actor,
		Purpose: domain.ConsentPurposeOptionalCommunityDisplay,
		Granted: false,
	}); err != nil {
		t.Fatalf("UpdateConsent(withdraw): %v", err)
	}
	consList, err := gdprSvc.ListConsents(ctx, service.ListConsentsInput{Actor: actor})
	if err != nil || len(consList.History) != 6 {
		t.Fatalf("ListConsents = (%+v, %v)", consList, err)
	}

	// 2. Art. 16 email change round-trip against PG19 email_change_tokens & users RETURNING OLD, NEW.
	if _, err := userSvc.RequestEmailChange(ctx, service.RequestEmailChangeInput{
		Actor:           actor,
		NewEmail:        "pg19.rectified@example.org",
		CurrentPassword: "Postgres19GdprPass!",
	}); err != nil {
		t.Fatalf("RequestEmailChange: %v", err)
	}
	confOut, err := userSvc.ConfirmEmailChange(ctx, service.ConfirmEmailChangeInput{
		Actor:       actor,
		ChangeToken: notifier.lastToken(),
	})
	if err != nil || confOut.User.Email != "pg19.rectified@example.org" {
		t.Fatalf("ConfirmEmailChange = (%+v, %v)", confOut, err)
	}
	if _, err := userSvc.ConfirmEmailChange(ctx, service.ConfirmEmailChangeInput{
		Actor:       actor,
		ChangeToken: notifier.lastToken(),
	}); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("replay ConfirmEmailChange err = %v, want ErrUnauthenticated", err)
	}

	// 3. Art. 15/20 data export against PG19 gdpr_requests & gdpr_export_artifacts.
	goodPass := "Postgres19GdprPass!"
	expOut, err := gdprSvc.RequestDataExport(ctx, service.RequestDataExportInput{
		Actor:           actor,
		CurrentPassword: &goodPass,
	})
	if err != nil {
		t.Fatalf("RequestDataExport: %v", err)
	}
	dlOut, err := gdprSvc.DownloadDataExport(ctx, service.DownloadDataExportInput{
		Actor:     actor,
		RequestID: expOut.Request.ID,
	})
	if err != nil || !json.Valid(dlOut.PayloadJSON) {
		t.Fatalf("DownloadDataExport = (%v, valid=%v)", err, json.Valid(dlOut.PayloadJSON))
	}
	if !strings.Contains(string(dlOut.PayloadJSON), "pg19.rectified@example.org") {
		t.Fatalf("expected rectified email inside PG19 export bundle")
	}
	if _, err := gdprSvc.RequestDataExport(ctx, service.RequestDataExportInput{
		Actor:           actor,
		CurrentPassword: &goodPass,
	}); !errors.Is(err, domain.ErrRateLimited) {
		t.Fatalf("expected cooldown ErrRateLimited, got %v", err)
	}

	// 4. Art. 18 processing restriction + self-lift against real PG19.
	restrOut, err := gdprSvc.RestrictProcessing(ctx, service.RestrictProcessingInput{
		Actor:     actor,
		Ground:    domain.ProcessingRestrictionGroundLegalClaimsRetention,
		Statement: "PG19 restriction statement",
	})
	if err != nil || restrOut.AccountStatus != domain.AccountStatusRestricted {
		t.Fatalf("RestrictProcessing = (%+v, %v)", restrOut, err)
	}
	privLogin, err := authSvc.Login(ctx, service.LoginInput{
		Email:    "pg19.rectified@example.org",
		Password: "Postgres19GdprPass!",
	})
	if err != nil || privLogin.Tokens.Scope != domain.SessionScopePrivacyOnly {
		t.Fatalf("Login(RESTRICTED) = (%+v, %v), want PRIVACY_ONLY", privLogin, err)
	}
	privActor := service.Actor{UserID: regOut.User.ID, Role: domain.RolePlayer, SessionID: privLogin.Tokens.SessionID}
	if _, err := gdprSvc.LiftProcessingRestriction(ctx, service.LiftProcessingRestrictionInput{
		Actor: privActor,
	}); err != nil {
		t.Fatalf("LiftProcessingRestriction(self): %v", err)
	}

	// 5. Art. 21 objection + Art. 17 grace-period cancellation -> re-request -> concurrent PG19 GdprSweeper race.
	if _, err := gdprSvc.SubmitProcessingObjection(ctx, service.SubmitProcessingObjectionInput{
		Actor:     privActor,
		Scope:     domain.ObjectionScopeSessionSecurityMetadata,
		Statement: "PG19 Art. 21 objection",
	}); err != nil {
		t.Fatalf("SubmitProcessingObjection: %v", err)
	}

	erase1, err := gdprSvc.RequestAccountErasure(ctx, service.RequestAccountErasureInput{
		Actor:               privActor,
		CurrentPassword:     "Postgres19GdprPass!",
		ConfirmIrreversible: true,
	})
	if err != nil || erase1.AccountStatus != domain.AccountStatusErasurePending {
		t.Fatalf("RequestAccountErasure(1) = (%+v, %v)", erase1, err)
	}
	if _, err := gdprSvc.CancelAccountErasure(ctx, service.CancelAccountErasureInput{
		Actor:     privActor,
		RequestID: &erase1.Request.ID,
	}); err != nil {
		t.Fatalf("CancelAccountErasure: %v", err)
	}

	loginActive2, err := authSvc.Login(ctx, service.LoginInput{
		Email:    "pg19.rectified@example.org",
		Password: "Postgres19GdprPass!",
	})
	if err != nil {
		t.Fatalf("Login(active2): %v", err)
	}
	erase2, err := gdprSvc.RequestAccountErasure(ctx, service.RequestAccountErasureInput{
		Actor:               service.Actor{UserID: regOut.User.ID, Role: domain.RolePlayer, SessionID: loginActive2.Tokens.SessionID},
		CurrentPassword:     "Postgres19GdprPass!",
		ConfirmIrreversible: true,
	})
	if err != nil {
		t.Fatalf("RequestAccountErasure(2): %v", err)
	}

	// Save encrypted export artifact bytes before erasure so we verify post-shred undecryptability in PG19.
	artBefore, err := gdprRepo.GetExportArtifactByRequestID(ctx, appPool, expOut.Request.ID)
	if err != nil {
		t.Fatalf("GetExportArtifactByRequestID(before): %v", err)
	}
	savedPayloadEnc := append([]byte(nil), artBefore.PayloadEnc...)

	sweeper, err := service.NewGdprSweeper(service.GdprSweeperDeps{
		Config:      cfg.GDPR,
		ReadDB:      appPool,
		Transactor:  txRunner,
		GdprService: gdprSvc,
		Gdpr:        gdprRepo,
		Sessions:    env.sessionRepo,
		Tokens:      tokenRepo,
		Groups:      groupRepo,
		Governance:  govRepo,
		Now:         nowFn,
	})
	if err != nil {
		t.Fatalf("NewGdprSweeper: %v", err)
	}

	// Advance past 7d grace period + race 3 concurrent GdprSweeper workers against PG19 advisory lock + SKIP LOCKED.
	advance(8 * 24 * time.Hour)
	var (
		wg          sync.WaitGroup
		mu          sync.Mutex
		totalExec   int64
		totalPurged int64
	)
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rep, runErr := sweeper.RunOnce(ctx)
			if runErr != nil {
				t.Errorf("concurrent GdprSweeper.RunOnce error: %v", runErr)
				return
			}
			mu.Lock()
			totalExec += rep.ExecutedErasures
			totalPurged += rep.PurgedExportArtifacts
			mu.Unlock()
		}()
	}
	wg.Wait()
	if totalExec != 1 {
		t.Fatalf("concurrent GdprSweeper ExecutedErasures sum = %d, want 1", totalExec)
	}
	_ = totalPurged

	// Verify PG19 user_erasure_keys SHREDDED, users DELETED, ciphertext undecryptable, and email reusable.
	keyAfter, err := env.erasureKeyRepo.Get(ctx, appPool, regOut.User.ID)
	if err != nil || keyAfter.Status != domain.ErasureKeyStatusShredded || len(keyAfter.WrappedUserDEK) != 0 {
		t.Fatalf("PG19 user_erasure_keys = (%+v, %v), want SHREDDED", keyAfter, err)
	}
	if _, decErr := env.erasureKeyMgr.OpenUserPII(ctx, regOut.User.ID, uacrypto.PIIColumnGdprExportPayload, artBefore.ID, savedPayloadEnc); !errors.Is(decErr, uacrypto.ErrUserKeyShredded) {
		t.Fatalf("OpenUserPII after PG19 shred err = %v, want ErrUserKeyShredded", decErr)
	}
	deletedRow, err := env.userRepo.GetUserByID(ctx, appPool, regOut.User.ID)
	if err != nil || deletedRow.Status != domain.AccountStatusDeleted || deletedRow.ErasedAt == nil {
		t.Fatalf("PG19 deleted user = (%+v, %v), want DELETED", deletedRow, err)
	}

	// Verify Art. 19 recipient acknowledgment update in PG19.
	ackOut, err := gdprSvc.RecordRecipientErasureAck(ctx, service.RecordRecipientErasureAckInput{
		RequestID:               erase2.Request.ID,
		UserID:                  regOut.User.ID,
		RecipientService:        "website-service",
		Status:                  domain.GdprRecipientAckStatusAcknowledged,
		RecipientServiceVersion: "0.2.0",
	})
	if err != nil || ackOut.Acknowledgment.Status != domain.GdprRecipientAckStatusAcknowledged {
		t.Fatalf("PG19 RecordRecipientErasureAck = (%+v, %v)", ackOut, err)
	}

	// Freed email_bidx permits clean re-registration in PG19.
	reReg, err := authSvc.Register(ctx, service.RegisterInput{
		Email:                      "pg19.rectified@example.org",
		Password:                   "Postgres19RebornPass!",
		DisplayName:                "PG19 Reborn Player",
		Role:                       domain.RolePlayer,
		PrivacyPolicyVersion:       "2026.12-v1",
		PrivacyPolicyContentSHA384: policyDigest,
		AgeThresholdAttested:       true,
	})
	if err != nil || reReg.User.ID == regOut.User.ID {
		t.Fatalf("PG19 re-registration = (%+v, %v)", reReg, err)
	}
}
