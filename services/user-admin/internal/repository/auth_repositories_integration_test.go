// SPDX-License-Identifier: BSD-3-Clause

//go:build integration

package repository_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

type pg19IntegrationEnv struct {
	appPool        *pgxpool.Pool
	keyRing        *sharedcrypto.KeyRing
	auditStore     *repository.AuditRecorder
	outboxStore    *repository.OutboxStore
	userRepo       *repository.UserRepository
	erasureKeyRepo *repository.UserErasureKeyRepository
	sessionRepo    *repository.SessionRepository
	bidx           *uacrypto.BlindIndexer
	erasureKeyMgr  *uacrypto.UserErasureKeyManager
	pwHasher       *uacrypto.PasswordHasher
	argonCfg       svccfg.Argon2Config
}

func startPG19IntegrationEnv(ctx context.Context, t *testing.T) *pg19IntegrationEnv {
	t.Helper()

	superSecret := randomHexToken(t, 16)
	migratorSecret := randomHexToken(t, 16)
	appSecret := randomHexToken(t, 16)

	pgHost, pgPort, stopPG := startPostgres19(ctx, t, superSecret)
	t.Cleanup(stopPG)

	superPool := connectPoolForRole(ctx, t, pgHost, pgPort, "postgres", superSecret)
	t.Cleanup(superPool.Close)
	provisionLeastPrivilegeRoles(ctx, t, superPool, migratorSecret, appSecret)

	migratorPool := connectPoolForRole(ctx, t, pgHost, pgPort, "user_admin_migrator", migratorSecret)
	t.Cleanup(migratorPool.Close)

	encCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(integrationHexKEK),
		BlindIndexKey: sharedcfg.NewSecret(integrationHexBidxMaster),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	}
	if _, err := repository.Migrate(ctx, migratorPool, encCfg, nil); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	kek, err := repository.DeriveKEK(encCfg)
	if err != nil {
		t.Fatalf("DeriveKEK: %v", err)
	}

	appPool := connectPoolForRole(ctx, t, pgHost, pgPort, "user_admin_app", appSecret)
	t.Cleanup(appPool.Close)

	keyRing, err := repository.LoadKeyRing(ctx, appPool, kek)
	if err != nil {
		t.Fatalf("LoadKeyRing: %v", err)
	}
	t.Cleanup(keyRing.Zeroize)

	auditStore, err := repository.NewAuditRecorder(keyRing, "0.1.0-pg19-test")
	if err != nil {
		t.Fatalf("NewAuditRecorder: %v", err)
	}
	outboxStore, err := repository.NewOutboxStore(appPool, keyRing)
	if err != nil {
		t.Fatalf("NewOutboxStore: %v", err)
	}
	userRepo, err := repository.NewUserRepository(appPool)
	if err != nil {
		t.Fatalf("NewUserRepository: %v", err)
	}
	erasureKeyRepo, err := repository.NewUserErasureKeyRepository(appPool)
	if err != nil {
		t.Fatalf("NewUserErasureKeyRepository: %v", err)
	}
	sessionRepo, err := repository.NewSessionRepository(appPool)
	if err != nil {
		t.Fatalf("NewSessionRepository: %v", err)
	}
	bidx, err := uacrypto.NewBlindIndexerFromConfig(encCfg, 1)
	if err != nil {
		t.Fatalf("NewBlindIndexerFromConfig: %v", err)
	}
	t.Cleanup(bidx.Zeroize)

	erasureKeyMgr, err := uacrypto.NewUserErasureKeyManager(kek, sharedcrypto.AlgAES256GCM, erasureKeyRepo)
	if err != nil {
		t.Fatalf("NewUserErasureKeyManager: %v", err)
	}
	argonCfg := svccfg.Argon2Config{
		MemoryKiB:     65536,
		Time:          3,
		Parallelism:   2,
		SaltLength:    16,
		KeyLength:     32,
		MaxConcurrent: 4,
	}
	pwHasher, err := uacrypto.NewPasswordHasher(argonCfg, keyRing)
	if err != nil {
		t.Fatalf("NewPasswordHasher: %v", err)
	}

	return &pg19IntegrationEnv{
		appPool:        appPool,
		keyRing:        keyRing,
		auditStore:     auditStore,
		outboxStore:    outboxStore,
		userRepo:       userRepo,
		erasureKeyRepo: erasureKeyRepo,
		sessionRepo:    sessionRepo,
		bidx:           bidx,
		erasureKeyMgr:  erasureKeyMgr,
		pwHasher:       pwHasher,
		argonCfg:       argonCfg,
	}
}

func TestAuthAndUserRepositoriesPostgres19Integration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	env := startPG19IntegrationEnv(ctx, t)
	appPool := env.appPool
	keyRing := env.keyRing
	auditStore := env.auditStore
	outboxStore := env.outboxStore
	userRepo := env.userRepo
	erasureKeyRepo := env.erasureKeyRepo
	sessionRepo := env.sessionRepo
	bidx := env.bidx
	erasureKeyMgr := env.erasureKeyMgr
	argonCfg := env.argonCfg
	pwHasher := env.pwHasher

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
	signer, err := sharedcrypto.GenerateMLDSASigner(sharedcrypto.SigAlgMLDSA65, "pg19-test-kid")
	if err != nil {
		t.Fatalf("GenerateMLDSASigner: %v", err)
	}
	jwtMgr, err := uacrypto.NewJWTManager(signer, "princesspink.user-admin", "princesspink.edge", 10*time.Minute)
	if err != nil {
		t.Fatalf("NewJWTManager: %v", err)
	}
	defer jwtMgr.Zeroize()

	totpEngine, err := uacrypto.NewTOTPEngine("PrincessPink", keyRing)
	if err != nil {
		t.Fatalf("NewTOTPEngine: %v", err)
	}
	recoveryEngine, err := uacrypto.NewRecoveryCodeEngine(bidx.Ring(), pwHasher)
	if err != nil {
		t.Fatalf("NewRecoveryCodeEngine: %v", err)
	}

	cfg := svccfg.Config{
		Service: sharedcfg.ServiceInfo{Name: "user-admin", Environment: sharedcfg.EnvironmentLocal, Namespace: "user-admin"},
		JWT: svccfg.JWTConfig{
			Issuer:          "princesspink.user-admin",
			Audience:        "princesspink.edge",
			AccessTokenTTL:  10 * time.Minute,
			RefreshTokenTTL: 24 * time.Hour,
		},
		Argon2: argonCfg,
		AuthPolicy: svccfg.AuthPolicyConfig{
			RequireEmailVerification: false,
			RequireAdminMFA:          true,
			MaxFailedLoginAttempts:   3,
			LockoutDuration:          15 * time.Minute,
			MFAStepUpMaxAge:          5 * time.Minute,
			SessionPresenceGrace:     2 * time.Minute,
			GmPromotionTTL:           168 * time.Hour,
			EmailVerificationTTL:     24 * time.Hour,
			PasswordResetTTL:         time.Hour,
			MFAChallengeTTL:          5 * time.Minute,
			PrewarmTTL:               90 * time.Second,
			TOTPIssuer:               "PrincessPink",
			WebAuthnRPID:             "localhost",
			WebAuthnRPName:           "PrincessPink",
			WebAuthnAllowedOrigins:   []string{"http://localhost:8080"},
		},
		GDPR: svccfg.GDPRConfig{MinUserAgeYears: 16},
	}

	tx := repository.NewPoolTransactor(appPool)
	authSvc, err := service.NewAuthService(service.AuthServiceDeps{
		Config:            cfg,
		ServiceVersion:    "0.1.0-pg19-test",
		ReadDB:            appPool,
		Transactor:        tx,
		Users:             userRepo,
		ErasureKeys:       erasureKeyRepo,
		Consents:          consentRepo,
		Tokens:            tokenRepo,
		Sessions:          sessionRepo,
		MFA:               mfaRepo,
		Audit:             auditStore,
		Outbox:            outboxStore,
		Passwords:         pwHasher,
		BlindIndex:        bidx,
		ErasureKeyManager: erasureKeyMgr,
		JWT:               jwtMgr,
		TOTP:              totpEngine,
		RecoveryCodes:     recoveryEngine,
	})
	if err != nil {
		t.Fatalf("NewAuthService: %v", err)
	}
	userSvc, err := service.NewUserService(service.UserServiceDeps{
		Config:            cfg,
		ServiceVersion:    "0.1.0-pg19-test",
		ReadDB:            appPool,
		Transactor:        tx,
		Users:             userRepo,
		ErasureKeys:       erasureKeyRepo,
		Sessions:          sessionRepo,
		MFA:               mfaRepo,
		Audit:             auditStore,
		Outbox:            outboxStore,
		Passwords:         pwHasher,
		BlindIndex:        bidx,
		EmailChangeTokens: tokenRepo,
		ErasureKeyManager: erasureKeyMgr,
		JWT:               jwtMgr,
		TOTP:              totpEngine,
		RecoveryCodes:     recoveryEngine,
	})
	if err != nil {
		t.Fatalf("NewUserService: %v", err)
	}

	policyDigest := strings.Repeat("55", 48)

	// 1. Register PLAYER in real PostgreSQL 19+ and verify atomic user + user_erasure_keys + user_consents + audit + outbox.
	regOut, err := authSvc.Register(ctx, service.RegisterInput{
		Email:                      "pg19.player@example.org",
		Password:                   "Postgres19StrongPass!",
		DisplayName:                "PG19 Chronicler",
		Role:                       domain.RolePlayer,
		PrivacyPolicyVersion:       "2026.12-v1",
		PrivacyPolicyContentSHA384: policyDigest,
		AgeThresholdAttested:       true,
	})
	if err != nil {
		t.Fatalf("Register against PG19 failed: %v", err)
	}

	// Verify user_erasure_keys row and 4 immutable user_consents rows persisted in PostgreSQL 19.
	ek, err := erasureKeyRepo.Get(ctx, appPool, regOut.User.ID)
	if err != nil || ek.Status != domain.ErasureKeyStatusActive {
		t.Fatalf("erasureKeyRepo.Get: (%+v, %v)", ek, err)
	}
	consents, err := consentRepo.ListConsentsByUser(ctx, appPool, regOut.User.ID)
	if err != nil || len(consents) != 4 {
		t.Fatalf("consentRepo.ListConsentsByUser: len=%d err=%v", len(consents), err)
	}

	// 2. Login -> verify CountActivePresenceByRole == 1 -> UpdateProfile -> RefreshSession -> Token Reuse family revocation!
	loginOut, err := authSvc.Login(ctx, service.LoginInput{
		Email:         "pg19.player@example.org",
		Password:      "Postgres19StrongPass!",
		UserAgentHash: []byte("pg19-test-agent"),
		IPPrefix:      "203.0.113.55",
	})
	if err != nil || loginOut.Tokens == nil {
		t.Fatalf("Login against PG19 failed: (%+v, %v)", loginOut, err)
	}
	now := time.Now().UTC()
	activeCount, err := sessionRepo.CountActivePresenceByRole(ctx, appPool, domain.RolePlayer, now.Add(-12*time.Minute), now)
	if err != nil || activeCount != 1 {
		t.Fatalf("CountActivePresenceByRole(PLAYER) = (%d, %v), want 1", activeCount, err)
	}

	actor := service.Actor{UserID: regOut.User.ID, Role: domain.RolePlayer, SessionID: loginOut.Tokens.SessionID}
	updOut, err := userSvc.UpdateProfile(ctx, service.UpdateProfileInput{Actor: actor, DisplayName: "PG19 Rectified"})
	if err != nil || updOut.User.DisplayName != "PG19 Rectified" {
		t.Fatalf("UpdateProfile against PG19 failed: (%+v, %v)", updOut, err)
	}

	// Rotate refresh token, then replay old token to verify PostgreSQL family revocation.
	rotOut, err := authSvc.RefreshSession(ctx, service.RefreshSessionInput{RefreshToken: loginOut.Tokens.RefreshToken})
	if err != nil {
		t.Fatalf("RefreshSession against PG19 failed: %v", err)
	}
	if _, repErr := authSvc.RefreshSession(ctx, service.RefreshSessionInput{RefreshToken: loginOut.Tokens.RefreshToken}); !errors.Is(repErr, domain.ErrTokenReuseDetected) {
		t.Fatalf("replayed RefreshSession err = %v, want ErrTokenReuseDetected", repErr)
	}
	if _, childErr := authSvc.RefreshSession(ctx, service.RefreshSessionInput{RefreshToken: rotOut.Tokens.RefreshToken}); !errors.Is(childErr, domain.ErrTokenReuseDetected) {
		t.Fatalf("revoked child RefreshSession err = %v, want ErrTokenReuseDetected", childErr)
	}
	activeAfterReuse, err := sessionRepo.CountActivePresenceByRole(ctx, appPool, domain.RolePlayer, now.Add(-12*time.Minute), time.Now().UTC())
	if err != nil || activeAfterReuse != 0 {
		t.Fatalf("CountActivePresenceByRole after reuse = (%d, %v), want 0", activeAfterReuse, err)
	}

	// 3. Exercise MFARepository atomic operations against real PG19 constraints.
	credID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7: %v", err)
	}
	sc0 := uint32(1)
	verTS := time.Now().UTC()
	if createErr := mfaRepo.CreateMFACredential(ctx, appPool, repository.StoredMFACredential{
		ID:           credID,
		UserID:       regOut.User.ID,
		Method:       domain.MFAMethodWebAuthn,
		CredentialID: bytes.Repeat([]byte{0xab}, 32),
		PublicKeyEnc: bytes.Repeat([]byte{0xcd}, 48),
		SignCount:    &sc0,
		VerifiedAt:   &verTS,
		CreatedAt:    verTS,
	}); createErr != nil {
		t.Fatalf("CreateMFACredential(WEBAUTHN) failed: %v", createErr)
	}
	if ok, advErr := mfaRepo.AdvanceWebAuthnSignCount(ctx, appPool, credID, regOut.User.ID, 2); advErr != nil || !ok {
		t.Fatalf("AdvanceWebAuthnSignCount(1->2) = (%v, %v), want true", ok, advErr)
	}
	if ok, cloneErr := mfaRepo.AdvanceWebAuthnSignCount(ctx, appPool, credID, regOut.User.ID, 2); cloneErr != nil || ok {
		t.Fatalf("AdvanceWebAuthnSignCount(2->2 clone) = (%v, %v), want false", ok, cloneErr)
	}

	// 4. Verify erasure key shredding triggers irreversible SHREDDED state in PG19.
	if shredErr := erasureKeyRepo.Shred(ctx, appPool, regOut.User.ID, time.Now().UTC()); shredErr != nil {
		t.Fatalf("erasureKeyRepo.Shred: %v", shredErr)
	}
	if shred2Err := erasureKeyRepo.Shred(ctx, appPool, regOut.User.ID, time.Now().UTC()); !errors.Is(shred2Err, uacrypto.ErrUserKeyShredded) {
		t.Fatalf("second erasureKeyRepo.Shred err = %v, want ErrUserKeyShredded", shred2Err)
	}
}
