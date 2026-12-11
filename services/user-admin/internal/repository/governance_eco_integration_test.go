// SPDX-License-Identifier: BSD-3-Clause

//go:build integration

package repository_test

import (
	"bytes"
	"context"
	"encoding/base32"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

func TestGovernanceAndEcoPolicyPostgres19Integration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	env := startPG19IntegrationEnv(ctx, t)
	appPool := env.appPool
	txRunner := repository.NewPoolTransactor(appPool)

	govRepo, err := repository.NewGovernanceRepository(appPool, env.keyRing)
	if err != nil {
		t.Fatalf("NewGovernanceRepository: %v", err)
	}
	ecoRepo, err := repository.NewEcoPolicyRepository(appPool, env.keyRing)
	if err != nil {
		t.Fatalf("NewEcoPolicyRepository: %v", err)
	}
	groupRepo, err := repository.NewGroupRepository(appPool, env.keyRing)
	if err != nil {
		t.Fatalf("NewGroupRepository: %v", err)
	}
	mfaRepo, err := repository.NewMFARepository(appPool)
	if err != nil {
		t.Fatalf("NewMFARepository: %v", err)
	}
	tokenRepo, err := repository.NewAuthTokenRepository(appPool)
	if err != nil {
		t.Fatalf("NewAuthTokenRepository: %v", err)
	}
	consentRepo, err := repository.NewConsentRepository(appPool)
	if err != nil {
		t.Fatalf("NewConsentRepository: %v", err)
	}

	mldsaSigner, err := sharedcrypto.GenerateMLDSASigner(sharedcrypto.SigAlgMLDSA65, "pg19-gov-kid")
	if err != nil {
		t.Fatalf("GenerateMLDSASigner: %v", err)
	}
	jwtMgr, err := uacrypto.NewJWTManager(mldsaSigner, "princesspink-user-admin", "princesspink-edge", 10*time.Minute)
	if err != nil {
		t.Fatalf("NewJWTManager: %v", err)
	}
	t.Cleanup(jwtMgr.Zeroize)

	totpEngine, err := uacrypto.NewTOTPEngine("PrincessPinkPG19", env.keyRing)
	if err != nil {
		t.Fatalf("NewTOTPEngine: %v", err)
	}
	webAuthnEngine, err := uacrypto.NewWebAuthnEngine(uacrypto.WebAuthnConfig{
		RPID:           "localhost",
		RPName:         "PrincessPinkPG19",
		AllowedOrigins: []string{"https://localhost"},
		ChallengeTTL:   5 * time.Minute,
	}, env.keyRing)
	if err != nil {
		t.Fatalf("NewWebAuthnEngine: %v", err)
	}
	bidxRing, err := sharedcrypto.NewBlindIndexRing(sharedcrypto.BlindIndexKeyEntry{
		Version: 1,
		Status:  sharedcrypto.KeyStatusActive,
		Key:     bytes.Repeat([]byte{0x44}, 48),
	})
	if err != nil {
		t.Fatalf("NewBlindIndexRing: %v", err)
	}
	recoveryEngine, err := uacrypto.NewRecoveryCodeEngine(bidxRing, env.pwHasher)
	if err != nil {
		t.Fatalf("NewRecoveryCodeEngine: %v", err)
	}
	challenges := service.NewMemoryChallengeStore(1000)

	cfg := svccfg.Config{
		Service: sharedcfg.ServiceInfo{
			Name:        "user-admin",
			Namespace:   "user-admin",
			Environment: sharedcfg.EnvironmentLocal,
		},
		EcoMode: sharedcfg.EcoModeConfig{
			Profile: sharedcfg.EcoModeProfileBalanced,
		},
		JWT: svccfg.JWTConfig{
			Issuer:          "princesspink-user-admin",
			Audience:        "princesspink-edge",
			AccessTokenTTL:  10 * time.Minute,
			RefreshTokenTTL: 24 * time.Hour,
		},
		AuthPolicy: svccfg.AuthPolicyConfig{
			RequireAdminMFA:          true,
			RequireGMMFA:             false,
			RequireScientistMFA:      false,
			RequireEmailVerification: false,
			SessionPresenceGrace:     2 * time.Minute,
			PrewarmTTL:               90 * time.Second,
			MaxFailedLoginAttempts:   5,
			LockoutDuration:          15 * time.Minute,
			MFAChallengeTTL:          5 * time.Minute,
			MFAStepUpMaxAge:          5 * time.Minute,
			GmPromotionTTL:           168 * time.Hour,
			GroupInvitationTTL:       168 * time.Hour,
			EmailVerificationTTL:     24 * time.Hour,
			PasswordResetTTL:         time.Hour,
			TOTPIssuer:               "PrincessPinkPG19",
			WebAuthnRPID:             "localhost",
			WebAuthnRPName:           "PrincessPinkPG19",
			WebAuthnAllowedOrigins:   []string{"https://localhost"},
		},
		GDPR:   svccfg.GDPRConfig{MinUserAgeYears: 16},
		Argon2: env.argonCfg,
	}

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
		WebAuthn:          webAuthnEngine,
		RecoveryCodes:     recoveryEngine,
		Challenges:        challenges,
	})
	if err != nil {
		t.Fatalf("NewAuthService: %v", err)
	}
	userSvc, err := service.NewUserService(service.UserServiceDeps{
		Config:            cfg,
		ServiceVersion:    "0.1.0-pg19-test",
		ReadDB:            appPool,
		Transactor:        txRunner,
		Users:             env.userRepo,
		ErasureKeys:       env.erasureKeyRepo,
		Sessions:          env.sessionRepo,
		MFA:               mfaRepo,
		Audit:             env.auditStore,
		Outbox:            env.outboxStore,
		Passwords:         env.pwHasher,
		BlindIndex:        env.bidx,
		EmailChangeTokens: tokenRepo,
		ErasureKeyManager: env.erasureKeyMgr,
		JWT:               jwtMgr,
		TOTP:              totpEngine,
		WebAuthn:          webAuthnEngine,
		RecoveryCodes:     recoveryEngine,
		Challenges:        challenges,
	})
	if err != nil {
		t.Fatalf("NewUserService: %v", err)
	}
	groupSvc, err := service.NewGroupService(service.GroupServiceDeps{
		Config:         cfg,
		ServiceVersion: "0.1.0-pg19-test",
		ReadDB:         appPool,
		Transactor:     txRunner,
		Users:          env.userRepo,
		Sessions:       env.sessionRepo,
		Groups:         groupRepo,
		Audit:          env.auditStore,
		Outbox:         env.outboxStore,
	})
	if err != nil {
		t.Fatalf("NewGroupService: %v", err)
	}
	govSvc, err := service.NewRoleGovernanceService(service.RoleGovernanceServiceDeps{
		Config:            cfg,
		ServiceVersion:    "0.1.0-pg19-test",
		ReadDB:            appPool,
		Transactor:        txRunner,
		Users:             env.userRepo,
		ErasureKeys:       env.erasureKeyRepo,
		Governance:        govRepo,
		EcoPolicies:       ecoRepo,
		Groups:            groupRepo,
		Sessions:          env.sessionRepo,
		MFA:               mfaRepo,
		Tokens:            tokenRepo,
		Audit:             env.auditStore,
		Outbox:            env.outboxStore,
		Passwords:         env.pwHasher,
		BlindIndex:        env.bidx,
		ErasureKeyManager: env.erasureKeyMgr,
	})
	if err != nil {
		t.Fatalf("NewRoleGovernanceService: %v", err)
	}
	ecoSvc, err := service.NewEcoPolicyService(service.EcoPolicyServiceDeps{
		Config:         cfg,
		ServiceVersion: "0.1.0-pg19-test",
		ReadDB:         appPool,
		Transactor:     txRunner,
		Users:          env.userRepo,
		Sessions:       env.sessionRepo,
		Groups:         groupRepo,
		EcoPolicies:    ecoRepo,
		Prewarming:     challenges,
		Audit:          env.auditStore,
		Outbox:         env.outboxStore,
	})
	if err != nil {
		t.Fatalf("NewEcoPolicyService: %v", err)
	}
	breakGlassSvc, err := service.NewBreakGlassRecoveryService(service.BreakGlassRecoveryDeps{
		ServiceVersion: "0.1.0-pg19-test",
		PresenceTTL:    12 * time.Minute,
		ReadDB:         appPool,
		Transactor:     txRunner,
		Users:          env.userRepo,
		Sessions:       env.sessionRepo,
		MFA:            mfaRepo,
		Audit:          env.auditStore,
		Outbox:         env.outboxStore,
	})
	if err != nil {
		t.Fatalf("NewBreakGlassRecoveryService: %v", err)
	}

	// 1. Concurrent SERIALIZABLE BootstrapSystemAdmin against real PG 19+: strictly 1 seals!
	bootPass := "Pg19Boot!" + randomHexToken(t, 12)
	rotatedPass1 := "Pg19Rot1!" + randomHexToken(t, 12)
	rotatedPass2 := "Pg19Rot2!" + randomHexToken(t, 12)
	playerPass := "Pg19Play!" + randomHexToken(t, 10)
	const bootContenders = 4
	var (
		bootWG       sync.WaitGroup
		bootMu       sync.Mutex
		bootWinners  []service.BootstrapSystemAdminOutput
		bootRejected int
		adminEmail   string
	)
	for i := range bootContenders {
		bootWG.Add(1)
		go func(idx int) {
			defer bootWG.Done()
			em := fmt.Sprintf("pg19-boot-admin-%d@example.org", idx)
			out, bErr := govSvc.BootstrapSystemAdmin(ctx, service.BootstrapSystemAdminInput{
				Email:                 em,
				Password:              bootPass,
				DisplayName:           "PG19 Custodian",
				ForcePasswordRotation: true,
				Environment:           "local",
				IdempotentCLI:         false,
			})
			bootMu.Lock()
			defer bootMu.Unlock()
			switch {
			case bErr == nil:
				bootWinners = append(bootWinners, out)
				adminEmail = em
			case errors.Is(bErr, domain.ErrBootstrapAlreadySealed):
				bootRejected++
			default:
				t.Errorf("concurrent PG19 bootstrap %d unexpected err: %v", idx, bErr)
			}
		}(i)
	}
	bootWG.Wait()
	if len(bootWinners) != 1 || bootRejected != bootContenders-1 {
		t.Fatalf("PG19 concurrent bootstrap: winners=%d rejected=%d, want 1 and %d", len(bootWinners), bootRejected, bootContenders-1)
	}
	adminID := bootWinners[0].AdminUserID

	// CLI idempotent re-run returns AlreadySealed=true.
	cliRerun, err := govSvc.BootstrapSystemAdmin(ctx, service.BootstrapSystemAdminInput{
		Email:                 "ignored@example.org",
		Password:              bootPass,
		DisplayName:           "Ignored",
		ForcePasswordRotation: true,
		Environment:           "local",
		IdempotentCLI:         true,
	})
	if err != nil || !cliRerun.AlreadySealed || cliRerun.AdminUserID != adminID {
		t.Fatalf("PG19 CLI idempotent re-run = (%+v, %v)", cliRerun, err)
	}

	// Verify DB seal trigger & REVOKE DELETE on user_admin.system_state!
	if _, delErr := appPool.Exec(ctx, `DELETE FROM user_admin.system_state WHERE id = 1`); delErr == nil {
		t.Fatal("user_admin_app must NOT have DELETE privilege on user_admin.system_state")
	}
	if _, updErr := appPool.Exec(ctx, `UPDATE user_admin.system_state SET environment = 'prod' WHERE id = 1`); updErr == nil {
		t.Fatal("trg_system_state_seal_bootstrap must forbid mutating sealed environment")
	}
	if _, roleErr := appPool.Exec(ctx, `UPDATE user_admin.users SET role = 'PLAYER' WHERE id = $1`, adminID.String()); roleErr == nil {
		t.Fatal("trg_users_seal_system_admin_role must forbid transitioning SYSTEM_ADMIN to PLAYER")
	}

	// Helper to onboard admin (rotate password + confirm TOTP) and return MFA-verified Actor.
	onboardAdmin := func(curPass, newPass string) service.Actor {
		t.Helper()
		lOut, lErr := authSvc.Login(ctx, service.LoginInput{
			Email: adminEmail, Password: curPass, UserAgentHash: []byte("pg19-ua"), IPPrefix: "10.0.0.1",
		})
		if lErr != nil || lOut.Tokens == nil || lOut.Tokens.Scope != domain.SessionScopeBootstrapOnboardingOnly {
			t.Fatalf("admin onboarding Login = (%+v, %v), want BOOTSTRAP_ONBOARDING_ONLY", lOut, lErr)
		}
		a := service.Actor{UserID: adminID, Role: domain.RoleSystemAdmin, SessionID: lOut.Tokens.SessionID}
		if _, cpErr := authSvc.ChangePassword(ctx, service.ChangePasswordInput{
			Actor: a, CurrentPassword: curPass, NewPassword: newPass,
		}); cpErr != nil {
			t.Fatalf("admin ChangePassword: %v", cpErr)
		}
		enrollOut, eErr := userSvc.EnrollTOTP(ctx, service.EnrollTOTPInput{Actor: a})
		if eErr != nil {
			t.Fatalf("EnrollTOTP: %v", eErr)
		}
		parsedURI, uErr := url.Parse(enrollOut.OTPAuthURI)
		if uErr != nil {
			t.Fatalf("url.Parse(otpauth): %v", uErr)
		}
		secret, decErr := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(parsedURI.Query().Get("secret")))
		if decErr != nil {
			t.Fatalf("decode totp secret: %v", decErr)
		}
		code, _, cErr := totpEngine.GenerateCode(secret, time.Now().UTC())
		if cErr != nil {
			t.Fatalf("GenerateCode: %v", cErr)
		}
		confOut, cfErr := userSvc.ConfirmTOTP(ctx, service.ConfirmTOTPInput{
			Actor: a, CredentialID: enrollOut.CredentialID, TOTPCode: code,
		})
		if cfErr != nil || confOut.UpgradedTokens == nil || confOut.UpgradedTokens.Scope != domain.SessionScopeFull {
			t.Fatalf("ConfirmTOTP = (%+v, %v), want FULL upgrade", confOut, cfErr)
		}
		a.SessionID = confOut.UpgradedTokens.SessionID
		a.MFAVerified = true
		return a
	}

	adminActor := onboardAdmin(bootPass, rotatedPass1)

	// 2. Break-glass MFA recovery CLI service resets MFA & forces BOOTSTRAP_ONBOARDING_ONLY re-enrollment!
	bgOut, err := breakGlassSvc.RecoverAdminMFA(ctx, service.RecoverAdminMFAInput{
		AdminUserID: adminID,
		Reason:      "INC-2026-PG19 hardware token loss",
	})
	if err != nil || bgOut.RevokedSessionCount != 1 {
		t.Fatalf("PG19 RecoverAdminMFA = (%+v, %v)", bgOut, err)
	}
	// Re-onboard after break-glass recovery (proving login entered BOOTSTRAP_ONBOARDING_ONLY again!).
	adminActor = onboardAdmin(rotatedPass1, rotatedPass2)

	// Helper to seed active PLAYER accounts in PG 19.
	seedPlayer := func(email, name string) uuid.UserID {
		t.Helper()
		uid, uErr := uuid.NewUserID()
		if uErr != nil {
			t.Fatalf("NewUserID: %v", uErr)
		}
		norm, nErr := domain.NormalizeAndValidateEmail(email)
		if nErr != nil {
			t.Fatalf("NormalizeAndValidateEmail: %v", nErr)
		}
		bidxRes, bErr := env.bidx.ComputeUserEmail(norm)
		if bErr != nil {
			t.Fatalf("ComputeUserEmail: %v", bErr)
		}
		pwEnc, pErr := env.pwHasher.HashPassword(ctx, uid, playerPass)
		if pErr != nil {
			t.Fatalf("HashPassword: %v", pErr)
		}
		keyRec, kErr := env.erasureKeyMgr.GenerateWrappedUserKey(uid)
		if kErr != nil {
			t.Fatalf("GenerateWrappedUserKey: %v", kErr)
		}
		emailEnc, emErr := env.erasureKeyMgr.SealUserPIIWithRecord(ctx, keyRec, uacrypto.PIIColumnUserEmail, uid.UUID(), []byte(norm))
		if emErr != nil {
			t.Fatalf("SealUserPII email: %v", emErr)
		}
		dispEnc, dnErr := env.erasureKeyMgr.SealUserPIIWithRecord(ctx, keyRec, uacrypto.PIIColumnUserDisplayName, uid.UUID(), []byte(name))
		if dnErr != nil {
			t.Fatalf("SealUserPII display_name: %v", dnErr)
		}
		now := time.Now().UTC()
		if txErr := repository.WithTx(ctx, appPool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
			if cErr := env.userRepo.CreateUser(txCtx, tx, repository.StoredUser{
				ID: uid, EmailEnc: emailEnc, EmailBidx: bidxRes.Digest[:], BidxKeyVersion: 1,
				DisplayNameEnc: dispEnc, Role: domain.RolePlayer, Status: domain.AccountStatusActive,
				PasswordHashEnc: pwEnc, EmailVerifiedAt: &now, CreatedAt: now, UpdatedAt: now,
			}); cErr != nil {
				return cErr
			}
			return env.erasureKeyRepo.Create(txCtx, tx, keyRec)
		}); txErr != nil {
			t.Fatalf("seedPlayer: %v", txErr)
		}
		return uid
	}

	// 3. Real PostgreSQL 19 SELECT ... FOR UPDATE concurrent NominateInitialGameMaster race!
	const nomContenders = 5
	players := make([]uuid.UserID, nomContenders)
	for i := range nomContenders {
		players[i] = seedPlayer(fmt.Sprintf("pg19-nom-%d@example.org", i), fmt.Sprintf("PG19 Player %d", i))
	}
	var (
		nomWG      sync.WaitGroup
		nomMu      sync.Mutex
		nomWinners []uuid.UserID
		nomDenied  int
	)
	for _, pid := range players {
		nomWG.Add(1)
		go func(target uuid.UserID) {
			defer nomWG.Done()
			out, nErr := govSvc.NominateInitialGameMaster(ctx, service.NominateInitialGameMasterInput{
				Actor:              adminActor,
				TargetPlayerUserID: target,
				Rationale:          "PG19 concurrent initial GM nomination",
			})
			nomMu.Lock()
			defer nomMu.Unlock()
			switch {
			case nErr == nil:
				nomWinners = append(nomWinners, out.PromotedUser.ID)
			case errors.Is(nErr, domain.ErrFailedPrecondition):
				nomDenied++
			default:
				t.Errorf("PG19 NominateInitialGameMaster unexpected err: %v", nErr)
			}
		}(pid)
	}
	nomWG.Wait()
	if len(nomWinners) != 1 || nomDenied != nomContenders-1 {
		t.Fatalf("PG19 concurrent NominateInitialGameMaster: winners=%d denied=%d, want 1 and %d", len(nomWinners), nomDenied, nomContenders-1)
	}
	gm1ID := nomWinners[0]
	var gm2Candidate uuid.UserID
	for _, pid := range players {
		if pid != gm1ID {
			gm2Candidate = pid
			break
		}
	}

	// 4. Peer GM promotion on PG 19 + verify request_note_enc & decision_reason_enc ciphertext (zero plaintext in DB!).
	secretNote := "ConfidentialPG19PromotionMotivationNote"
	secretDecision := "ConfidentialPG19ApprovalDecisionRationale"
	promoOut, err := govSvc.RequestGmPromotion(ctx, service.RequestGmPromotionInput{
		Actor:          service.Actor{UserID: gm2Candidate, Role: domain.RolePlayer},
		TargetGMUserID: gm1ID,
		RequestNote:    secretNote,
	})
	if err != nil {
		t.Fatalf("PG19 RequestGmPromotion: %v", err)
	}
	appOut, err := govSvc.ApproveGmPromotionRequest(ctx, service.DecideGmPromotionRequestInput{
		Actor:          service.Actor{UserID: gm1ID, Role: domain.RoleGameMaster},
		RequestID:      promoOut.Request.ID,
		DecisionReason: secretDecision,
	})
	if err != nil || appOut.PromotedUser.Role != domain.RoleGameMaster {
		t.Fatalf("PG19 ApproveGmPromotionRequest = (%+v, %v)", appOut, err)
	}
	var rawNoteEnc, rawDecisionEnc []byte
	if qErr := appPool.QueryRow(ctx, `SELECT request_note_enc, decision_reason_enc FROM user_admin.gm_promotion_requests WHERE id = $1`, promoOut.Request.ID.String()).Scan(&rawNoteEnc, &rawDecisionEnc); qErr != nil {
		t.Fatalf("inspect gm_promotion_requests raw bytes: %v", qErr)
	}
	if bytes.Contains(rawNoteEnc, []byte(secretNote)) || bytes.Contains(rawDecisionEnc, []byte(secretDecision)) {
		t.Fatal("plaintext leaked into gm_promotion_requests encrypted columns")
	}

	// 5. Start Group under GM1 -> Revoke GM1 -> Reassign to GM2 -> Ban GM2 (verify user_bans ciphertext) -> ArchivePausedGroup -> Unban GM2!
	startDate := domain.SimDate{Year: 1920, Month: 3, Day: 15}
	grpOut, err := groupSvc.CreateGroup(ctx, service.CreateGroupInput{
		Actor: service.Actor{UserID: gm1ID, Role: domain.RoleGameMaster}, Name: "PG19 Governance Group", SimStartDate: &startDate,
	})
	if err != nil {
		t.Fatalf("PG19 CreateGroup: %v", err)
	}
	if _, startErr := groupSvc.StartGroup(ctx, service.StartGroupInput{
		Actor: service.Actor{UserID: gm1ID, Role: domain.RoleGameMaster}, GroupID: grpOut.Group.ID, SimStartDate: &startDate,
	}); startErr != nil {
		t.Fatalf("PG19 StartGroup: %v", startErr)
	}
	revOut, err := govSvc.RevokeGameMasterRole(ctx, service.RevokeGameMasterRoleInput{
		Actor: adminActor, TargetUserID: gm1ID, Rationale: "PG19 GM role revocation test",
	})
	if err != nil || len(revOut.PausedGroupIDs) != 1 {
		t.Fatalf("PG19 RevokeGameMasterRole = (%+v, %v)", revOut, err)
	}
	if _, reErr := govSvc.ReassignPausedGroupGM(ctx, service.ReassignPausedGroupGMInput{
		Actor: adminActor, GroupID: grpOut.Group.ID, NewGameMasterUserID: gm2Candidate, Rationale: "PG19 GM handoff",
	}); reErr != nil {
		t.Fatalf("PG19 ReassignPausedGroupGM: %v", reErr)
	}

	secretBanReason := "ConfidentialPG19BanReasonToken"
	secretLiftReason := "ConfidentialPG19LiftReasonToken"
	banOut, err := govSvc.BanUser(ctx, service.BanUserInput{
		Actor: adminActor, TargetUserID: gm2Candidate, Reason: secretBanReason,
	})
	if err != nil || len(banOut.PausedGroupIDs) != 1 {
		t.Fatalf("PG19 BanUser = (%+v, %v)", banOut, err)
	}
	if _, archErr := govSvc.ArchivePausedGroup(ctx, service.ArchivePausedGroupInput{
		Actor: adminActor, GroupID: grpOut.Group.ID, Rationale: "PG19 archive orphaned group",
	}); archErr != nil {
		t.Fatalf("PG19 ArchivePausedGroup: %v", archErr)
	}
	unbanOut, err := govSvc.UnbanUser(ctx, service.UnbanUserInput{
		Actor: adminActor, TargetUserID: gm2Candidate, LiftReason: secretLiftReason,
	})
	if err != nil || unbanOut.User.Role != domain.RolePlayer {
		t.Fatalf("PG19 UnbanUser = (%+v, %v)", unbanOut, err)
	}
	var rawBanEnc, rawLiftEnc []byte
	if qErr := appPool.QueryRow(ctx, `SELECT reason_enc, lift_reason_enc FROM user_admin.user_bans WHERE id = $1`, banOut.Ban.ID.String()).Scan(&rawBanEnc, &rawLiftEnc); qErr != nil {
		t.Fatalf("inspect user_bans raw bytes: %v", qErr)
	}
	if bytes.Contains(rawBanEnc, []byte(secretBanReason)) || bytes.Contains(rawLiftEnc, []byte(secretLiftReason)) {
		t.Fatal("plaintext leaked into user_bans encrypted columns")
	}

	// 6. EcoPolicyService on PG 19: Update -> Pin (verify Tier 3 _ppenc JSONB!) -> Unpin -> GetActiveRolePresence!
	secretPinReason := "ConfidentialPG19SymposiumPinReason"
	idle12m := 12 * time.Minute
	if _, updErr := ecoSvc.UpdateEcoModePolicy(ctx, service.UpdateEcoModePolicyInput{
		Actor:   adminActor,
		Profile: domain.EcoModeProfileDeepEco,
		TierOverrides: []domain.EcoTierOverride{
			{Tier: domain.EcoTierStatistics, IdleCooldown: &idle12m},
		},
		Rationale: "PG19 switch to DEEP_ECO",
	}); updErr != nil {
		t.Fatalf("PG19 UpdateEcoModePolicy: %v", updErr)
	}
	pinOut, err := ecoSvc.PinTierAwake(ctx, service.PinTierAwakeInput{
		Actor:         adminActor,
		Tier:          domain.EcoTierStatistics,
		PinAwakeUntil: time.Now().UTC().Add(2 * time.Hour),
		Reason:        secretPinReason,
	})
	if err != nil || len(pinOut.Policy.TierOverrides) != 1 || pinOut.Policy.TierOverrides[0].PinReason != secretPinReason {
		t.Fatalf("PG19 PinTierAwake = (%+v, %v)", pinOut, err)
	}

	// Verify Tier 3 _ppenc JSONB encryption in raw PostgreSQL column!
	var rawOverridesJSON string
	if qErr := appPool.QueryRow(ctx, `SELECT tier_overrides::text FROM user_admin.eco_mode_policies WHERE id = 1`).Scan(&rawOverridesJSON); qErr != nil {
		t.Fatalf("inspect eco_mode_policies.tier_overrides: %v", qErr)
	}
	if strings.Contains(rawOverridesJSON, secretPinReason) {
		t.Fatalf("plaintext pin_reason leaked into eco_mode_policies.tier_overrides: %s", rawOverridesJSON)
	}
	if !strings.Contains(rawOverridesJSON, `"_ppenc"`) {
		t.Fatalf("expected Tier 3 _ppenc envelope in eco_mode_policies.tier_overrides, got: %s", rawOverridesJSON)
	}

	unpinOut, err := ecoSvc.UnpinTier(ctx, service.UnpinTierInput{
		Actor: adminActor, Tier: domain.EcoTierStatistics, Reason: "PG19 symposium ended",
	})
	if err != nil || len(unpinOut.Policy.TierOverrides) != 1 || unpinOut.Policy.TierOverrides[0].PinAwakeUntil != nil {
		t.Fatalf("PG19 UnpinTier = (%+v, %v)", unpinOut, err)
	}

	presOut, err := ecoSvc.GetActiveRolePresence(ctx, service.GetActiveRolePresenceInput{})
	if err != nil || len(presOut.RoleCounts) != 4 || presOut.ActiveGroupCount != 0 {
		t.Fatalf("PG19 GetActiveRolePresence = (%+v, %v)", presOut, err)
	}
	var adminActive int32
	for _, rc := range presOut.RoleCounts {
		if rc.Role == domain.RoleSystemAdmin {
			adminActive = rc.ActiveSessionCount
		}
	}
	if adminActive != 1 {
		t.Fatalf("PG19 SYSTEM_ADMIN active session count = %d, want 1", adminActive)
	}
}
