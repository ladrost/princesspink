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
}
