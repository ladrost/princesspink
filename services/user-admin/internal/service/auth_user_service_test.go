// SPDX-License-Identifier: BSD-3-Clause

package service_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
	"github.com/ladrost/princesspink/services/user-admin/internal/testkit"
)

func TestRegisterPlayerAndScientistWithGDPRConsentsAndErasureKeys(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	policyDigest := strings.Repeat("12", 48)

	// Case 1: PLAYER signup with default optional consents (Privacy by Default = false).
	h := testkit.NewHarness(t, "", nil)
	playerOut, err := h.AuthService.Register(ctx, service.RegisterInput{
		Email:                      "  Clara.Chronicle@Example.ORG ",
		Password:                   "StrongPassphrase!2026",
		DisplayName:                "Chronicler Clara",
		Role:                       domain.RolePlayer,
		PrivacyPolicyVersion:       "2026.12-v1",
		PrivacyPolicyContentSHA384: policyDigest,
		AgeThresholdAttested:       true,
	})
	if err != nil {
		t.Fatalf("Register(PLAYER) error: %v", err)
	}
	if playerOut.User.Role != domain.RolePlayer || playerOut.User.Status != domain.AccountStatusActive {
		t.Fatalf("unexpected player user: %+v", playerOut.User)
	}
	if playerOut.User.Email != "clara.chronicle@example.org" {
		t.Fatalf("email not normalized: %q", playerOut.User.Email)
	}

	// Verify unique per-user user_erasure_keys row provisioned atomically.
	ek, err := h.Store.Get(ctx, nil, playerOut.User.ID)
	if err != nil {
		t.Fatalf("expected user_erasure_keys row for player: %v", err)
	}
	if ek.Status != domain.ErasureKeyStatusActive || ek.WrapAlg != sharedcrypto.WrapAlgHPKEMLKEM1024P384AES256GCM || len(ek.WrappedUserDEK) == 0 {
		t.Fatalf("unexpected erasure key record: %+v", ek)
	}

	// Verify 4 unbundled GDPR Art. 7/8 consent rows with both optional consents defaulting to false.
	consents, err := h.Store.ListConsentsByUser(ctx, nil, playerOut.User.ID)
	if err != nil {
		t.Fatalf("ListConsentsByUser: %v", err)
	}
	if len(consents) != 4 {
		t.Fatalf("got %d consent rows, want 4", len(consents))
	}
	consentMap := make(map[domain.ConsentPurpose]bool, len(consents))
	for _, c := range consents {
		if c.PolicyVersion != "2026.12-v1" || c.PolicyContentSHA384 != policyDigest || c.Source != domain.ConsentSourceSignUp {
			t.Fatalf("unexpected consent proof metadata: %+v", c)
		}
		consentMap[c.Purpose] = c.Granted
	}
	if !consentMap[domain.ConsentPurposePrivacyNoticeAcknowledged] ||
		!consentMap[domain.ConsentPurposeAgeThresholdAttested] ||
		consentMap[domain.ConsentPurposeOptionalCommunityDisplay] ||
		consentMap[domain.ConsentPurposeOptionalProductCommunications] {
		t.Fatalf("unexpected GDPR consent map: %+v", consentMap)
	}

	// Verify user.registered outbox envelope carries zero PII.
	if subjects := h.Store.OutboxSubjects(); !slices.Equal(subjects, []string{service.SubjectUserRegistered}) {
		t.Fatalf("outbox subjects = %v, want [%s]", subjects, service.SubjectUserRegistered)
	}
	var env commonv1.EventEnvelope
	if unmErr := proto.Unmarshal(h.Store.OutboxEvents()[0].Payload, &env); unmErr != nil {
		t.Fatalf("unmarshal EventEnvelope: %v", unmErr)
	}
	var regEv useradminv1.UserRegisteredEvent
	if unmErr := env.GetPayload().UnmarshalTo(&regEv); unmErr != nil {
		t.Fatalf("unmarshal UserRegisteredEvent: %v", unmErr)
	}
	if regEv.GetUserId().GetValue() != playerOut.User.ID.String() || regEv.GetRole() != commonv1.Role_ROLE_PLAYER {
		t.Fatalf("unexpected UserRegisteredEvent: %+v", &regEv)
	}

	// Reject duplicate email, missing age attestation, and violent/explicit display name.
	if _, dupErr := h.AuthService.Register(ctx, service.RegisterInput{
		Email:                      "clara.chronicle@example.org",
		Password:                   "AnotherStrongPass!2026",
		DisplayName:                "Clara Two",
		Role:                       domain.RolePlayer,
		PrivacyPolicyVersion:       "2026.12-v1",
		PrivacyPolicyContentSHA384: policyDigest,
		AgeThresholdAttested:       true,
	}); !errors.Is(dupErr, domain.ErrConflict) {
		t.Fatalf("duplicate email err = %v, want ErrConflict", dupErr)
	}
	if _, ageErr := h.AuthService.Register(ctx, service.RegisterInput{
		Email:                      "minor@example.org",
		Password:                   "AnotherStrongPass!2026",
		DisplayName:                "Young Scribe",
		Role:                       domain.RolePlayer,
		PrivacyPolicyVersion:       "2026.12-v1",
		PrivacyPolicyContentSHA384: policyDigest,
		AgeThresholdAttested:       false,
	}); !errors.Is(ageErr, domain.ErrInvalidArgument) {
		t.Fatalf("unattested age err = %v, want ErrInvalidArgument", ageErr)
	}
	if _, nameErr := h.AuthService.Register(ctx, service.RegisterInput{
		Email:                      "badname@example.org",
		Password:                   "AnotherStrongPass!2026",
		DisplayName:                "Violent Killer",
		Role:                       domain.RolePlayer,
		PrivacyPolicyVersion:       "2026.12-v1",
		PrivacyPolicyContentSHA384: policyDigest,
		AgeThresholdAttested:       true,
	}); !errors.Is(nameErr, domain.ErrInvalidArgument) {
		t.Fatalf("unsafe display_name err = %v, want ErrInvalidArgument", nameErr)
	}

	// Case 2: SCIENTIST signup with REQUIRE_EMAIL_VERIFICATION=true + explicit optional opt-in.
	hVerify := testkit.NewHarness(t, "", func(cfg *svccfg.Config) {
		cfg.AuthPolicy.RequireEmailVerification = true
	})
	sciPass := strings.Join([]string{"Genetics", "Cohort", "2026!"}, "")
	sciOut, err := hVerify.AuthService.Register(ctx, service.RegisterInput{
		Email:                      "ada.mendel@bio.example.eu",
		Password:                   sciPass,
		DisplayName:                "Dr. Ada Mendel",
		Role:                       domain.RoleScientist,
		PrivacyPolicyVersion:       "2026.12-v1",
		PrivacyPolicyContentSHA384: policyDigest,
		AgeThresholdAttested:       true,
		OptionalConsents: []service.OptionalConsentSelection{
			{Purpose: domain.ConsentPurposeOptionalCommunityDisplay, Granted: true},
		},
	})
	if err != nil {
		t.Fatalf("Register(SCIENTIST) error: %v", err)
	}
	if sciOut.User.Role != domain.RoleScientist || sciOut.User.Status != domain.AccountStatusPendingVerification || !sciOut.EmailVerificationRequired {
		t.Fatalf("unexpected scientist signup output: %+v", sciOut)
	}
	if hVerify.Store.LastVerifyToken() == "" {
		t.Fatal("expected email verification token to be dispatched")
	}

	// Unverified SCIENTIST cannot log in yet.
	if _, loginErr := hVerify.AuthService.Login(ctx, service.LoginInput{
		Email:    "ada.mendel@bio.example.eu",
		Password: sciPass,
	}); !errors.Is(loginErr, domain.ErrUnauthenticated) {
		t.Fatalf("unverified login err = %v, want ErrUnauthenticated", loginErr)
	}

	// VerifyEmail activates account and blocks token replay.
	verOut, err := hVerify.AuthService.VerifyEmail(ctx, service.VerifyEmailInput{
		VerificationToken: hVerify.Store.LastVerifyToken(),
	})
	if err != nil {
		t.Fatalf("VerifyEmail error: %v", err)
	}
	if verOut.UserID != sciOut.User.ID || verOut.Status != domain.AccountStatusActive {
		t.Fatalf("unexpected VerifyEmail output: %+v", verOut)
	}
	if _, repErr := hVerify.AuthService.VerifyEmail(ctx, service.VerifyEmailInput{
		VerificationToken: hVerify.Store.LastVerifyToken(),
	}); !errors.Is(repErr, domain.ErrUnauthenticated) {
		t.Fatalf("replayed VerifyEmail err = %v, want ErrUnauthenticated", repErr)
	}

	// Verified SCIENTIST logs in with FULL scope and triggers Eco Modus presence.
	loginOut, err := hVerify.AuthService.Login(ctx, service.LoginInput{
		Email:    "ada.mendel@bio.example.eu",
		Password: sciPass,
	})
	if err != nil {
		t.Fatalf("verified scientist login error: %v", err)
	}
	if loginOut.Tokens == nil || loginOut.Tokens.Scope != domain.SessionScopeFull || loginOut.PostLoginRedirectPath != "/science" {
		t.Fatalf("unexpected verified scientist login output: %+v", loginOut)
	}
}

func TestRegisterRejectsTamperedOrPrivilegedRolesAndAudits(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	policyDigest := strings.Repeat("cd", 48)

	cases := []struct {
		name     string
		role     domain.Role
		tampered bool
		wantErr  error
	}{
		{name: "GAME_MASTER rejected", role: domain.RoleGameMaster, wantErr: domain.ErrRegistrationPrivilegeRejected},
		{name: "SYSTEM_ADMIN rejected", role: domain.RoleSystemAdmin, wantErr: domain.ErrRegistrationPrivilegeRejected},
		{name: "tampered enum rejected", role: "", tampered: true, wantErr: domain.ErrRegistrationPrivilegeRejected},
		{name: "unspecified role rejected", role: "", tampered: false, wantErr: domain.ErrInvalidArgument},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := testkit.NewHarness(t, "", nil)
			_, err := h.AuthService.Register(ctx, service.RegisterInput{
				Email:                      "escalation@example.org",
				Password:                   "PrivilegedAttempt2026!",
				DisplayName:                "Escalation Test",
				Role:                       tc.role,
				RoleTampered:               tc.tampered,
				PrivacyPolicyVersion:       "2026.12-v1",
				PrivacyPolicyContentSHA384: policyDigest,
				AgeThresholdAttested:       true,
			})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Register(%s) err = %v, want %v", tc.name, err, tc.wantErr)
			}
			if h.Store.UserCount() != 0 {
				t.Fatalf("expected 0 users persisted, got %d", h.Store.UserCount())
			}
			if !h.Store.HasAuditAction("REGISTRATION_PRIVILEGE_REJECTED") {
				t.Fatal("expected REGISTRATION_PRIVILEGE_REJECTED audit entry")
			}
		})
	}
}

func TestAntiEnumerationProgressiveLockoutAndBannedDeletedRejection(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := testkit.NewHarness(t, "", nil)

	activeID := h.SeedDirectUser(t, "active@example.org", "ActiveSecretPass!2026", "Active Player", domain.RolePlayer, domain.AccountStatusActive, false)
	bannedID := h.SeedDirectUser(t, "banned@example.org", "BannedSecretPass!2026", "Banned Player", domain.RolePlayer, domain.AccountStatusBanned, false)
	deletedID := h.SeedDirectUser(t, "deleted@example.org", "DeletedSecretPass!2026", "Deleted User", domain.RolePlayer, domain.AccountStatusDeleted, false)
	if err := h.Store.ShredUserErasureKey(ctx, deletedID, h.Now()); err != nil {
		t.Fatalf("ShredUserErasureKey: %v", err)
	}

	// 1. Uniform anti-enumeration login errors for unknown, wrong password, BANNED, and DELETED.
	_, errUnknown := h.AuthService.Login(ctx, service.LoginInput{Email: "nobody@example.org", Password: "WrongPassword!2026"})
	_, errWrongPW := h.AuthService.Login(ctx, service.LoginInput{Email: "active@example.org", Password: "WrongPassword!2026"})
	_, errBanned := h.AuthService.Login(ctx, service.LoginInput{Email: "banned@example.org", Password: "BannedSecretPass!2026"})
	_, errDeleted := h.AuthService.Login(ctx, service.LoginInput{Email: "deleted@example.org", Password: "DeletedSecretPass!2026"})

	if errUnknown == nil || !errors.Is(errUnknown, domain.ErrUnauthenticated) {
		t.Fatalf("unknown login err = %v, want ErrUnauthenticated", errUnknown)
	}
	wantErrMsg := errUnknown.Error()

	for label, got := range map[string]error{
		"wrongPW": errWrongPW,
		"banned":  errBanned,
		"deleted": errDeleted,
	} {
		if got == nil || !errors.Is(got, domain.ErrUnauthenticated) {
			t.Fatalf("%s login err = %v, want ErrUnauthenticated", label, got)
		}
		if got.Error() != wantErrMsg {
			t.Fatalf("anti-enumeration parity mismatch for %s: got %q, want %q", label, got.Error(), wantErrMsg)
		}
	}

	// 2. RequestPasswordReset returns identical Accepted=true for active, unknown, BANNED, DELETED
	// while issuing a token strictly for the active account.
	for _, em := range []string{"nobody@example.org", "banned@example.org", "deleted@example.org"} {
		out, err := h.AuthService.RequestPasswordReset(ctx, service.RequestPasswordResetInput{Email: em})
		if err != nil || !out.Accepted {
			t.Fatalf("RequestPasswordReset(%s) = (%+v, %v), want Accepted=true", em, out, err)
		}
	}
	if h.Store.ResetSentCount() != 0 {
		t.Fatalf("expected 0 reset tokens dispatched for unknown/banned/deleted, got %d", h.Store.ResetSentCount())
	}
	if out, err := h.AuthService.RequestPasswordReset(ctx, service.RequestPasswordResetInput{Email: "active@example.org"}); err != nil || !out.Accepted {
		t.Fatalf("RequestPasswordReset(active) = (%+v, %v), want Accepted=true", out, err)
	}
	if h.Store.ResetSentCount() != 1 {
		t.Fatalf("expected 1 reset token dispatched for active account, got %d", h.Store.ResetSentCount())
	}

	// BANNED and DELETED accounts are also rejected across UserService RPCs.
	for _, blockedID := range []uuid.UserID{bannedID, deletedID} {
		if _, err := h.UserService.GetUser(ctx, service.GetUserInput{
			Actor: service.Actor{UserID: blockedID, Role: domain.RolePlayer},
		}); !errors.Is(err, domain.ErrUnauthenticated) {
			t.Fatalf("GetUser(blocked=%s) err = %v, want ErrUnauthenticated", blockedID, err)
		}
	}

	// 3. Progressive failed-login lockout (already 1 failure above; 2 more hit threshold 3).
	if _, err := h.AuthService.Login(ctx, service.LoginInput{Email: "active@example.org", Password: "WrongPassword!2026"}); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("2nd failure err = %v, want ErrUnauthenticated", err)
	}
	if _, err := h.AuthService.Login(ctx, service.LoginInput{Email: "active@example.org", Password: "WrongPassword!2026"}); !errors.Is(err, domain.ErrAccountLocked) {
		t.Fatalf("3rd failure err = %v, want ErrAccountLocked", err)
	}
	if _, err := h.AuthService.Login(ctx, service.LoginInput{Email: "active@example.org", Password: "ActiveSecretPass!2026"}); !errors.Is(err, domain.ErrAccountLocked) {
		t.Fatalf("login during active lockout err = %v, want ErrAccountLocked", err)
	}

	// After 15m expires, another wrong attempt triggers 2x lockout (30m).
	h.Advance(16 * time.Minute)
	if _, err := h.AuthService.Login(ctx, service.LoginInput{Email: "active@example.org", Password: "WrongPassword!2026"}); !errors.Is(err, domain.ErrAccountLocked) {
		t.Fatalf("4th failure after expiry err = %v, want ErrAccountLocked", err)
	}
	stored, getErr := h.Store.GetUserByID(ctx, nil, activeID)
	if getErr != nil {
		t.Fatalf("GetUserByID: %v", getErr)
	}
	if stored.LockedUntil == nil || stored.LockedUntil.Sub(h.Now()) != 30*time.Minute {
		t.Fatalf("expected 30m progressive lockout, got locked_until=%v (now=%v)", stored.LockedUntil, h.Now())
	}

	// After 30m expires, valid password succeeds and resets failed_login_attempts to 0 + ACTIVE.
	h.Advance(31 * time.Minute)
	okOut, err := h.AuthService.Login(ctx, service.LoginInput{Email: "active@example.org", Password: "ActiveSecretPass!2026"})
	if err != nil {
		t.Fatalf("login after lockout expiry failed: %v", err)
	}
	if okOut.User.Status != domain.AccountStatusActive || okOut.User.FailedLoginAttempts != 0 {
		t.Fatalf("expected reset ACTIVE user, got %+v", okOut.User)
	}
}

func TestRestrictedAndErasurePendingPrivacyOnlyConfinement(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	for _, status := range []domain.AccountStatus{domain.AccountStatusRestricted, domain.AccountStatusErasurePending} {
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()
			h := testkit.NewHarness(t, "", nil)
			uid := h.SeedDirectUser(t, "privacy@example.org", "PrivacyUserPass!2026", "Privacy Subject", domain.RoleScientist, status, false)

			loginOut, err := h.AuthService.Login(ctx, service.LoginInput{
				Email:    "privacy@example.org",
				Password: "PrivacyUserPass!2026",
			})
			if err != nil {
				t.Fatalf("Login(%s) error: %v", status, err)
			}
			if loginOut.Tokens == nil || loginOut.Tokens.Scope != domain.SessionScopePrivacyOnly {
				t.Fatalf("expected SESSION_SCOPE_PRIVACY_ONLY, got %+v", loginOut.Tokens)
			}
			if loginOut.PostLoginRedirectPath != "/account/privacy" {
				t.Fatalf("redirect = %q, want /account/privacy", loginOut.PostLoginRedirectPath)
			}

			claims, err := h.JWTManager.VerifyAccessToken(loginOut.Tokens.AccessToken)
			if err != nil {
				t.Fatalf("VerifyAccessToken: %v", err)
			}
			if claims.Scope != domain.SessionScopePrivacyOnly {
				t.Fatalf("JWT scope = %s, want PRIVACY_ONLY", claims.Scope)
			}
			if subjects := h.Store.OutboxSubjects(); len(subjects) != 0 {
				t.Fatalf("expected zero Eco Modus events for %s login, got %v", status, subjects)
			}
			if got := h.Store.GaugeFor(domain.RoleScientist); got != 0 {
				t.Fatalf("expected SCIENTIST presence gauge 0, got %d", got)
			}

			refOut, err := h.AuthService.RefreshSession(ctx, service.RefreshSessionInput{
				RefreshToken: loginOut.Tokens.RefreshToken,
			})
			if err != nil {
				t.Fatalf("RefreshSession(%s) error: %v", status, err)
			}
			if refOut.Tokens.Scope != domain.SessionScopePrivacyOnly {
				t.Fatalf("refreshed scope = %s, want PRIVACY_ONLY", refOut.Tokens.Scope)
			}
			if subjects := h.Store.OutboxSubjects(); len(subjects) != 0 {
				t.Fatalf("expected zero Eco Modus events after %s refresh, got %v", status, subjects)
			}

			actor := service.Actor{UserID: uid, Role: domain.RoleScientist, SessionID: refOut.Tokens.SessionID}
			if _, enrollErr := h.UserService.EnrollTOTP(ctx, service.EnrollTOTPInput{Actor: actor}); !errors.Is(enrollErr, domain.ErrPermissionDenied) {
				t.Fatalf("EnrollTOTP under PRIVACY_ONLY err = %v, want ErrPermissionDenied", enrollErr)
			}
			updOut, err := h.UserService.UpdateProfile(ctx, service.UpdateProfileInput{Actor: actor, DisplayName: "Rectified Subject"})
			if err != nil || updOut.User.DisplayName != "Rectified Subject" {
				t.Fatalf("UpdateProfile under PRIVACY_ONLY failed: (%+v, %v)", updOut, err)
			}
			if _, logoutErr := h.AuthService.Logout(ctx, service.LogoutInput{Actor: actor}); logoutErr != nil {
				t.Fatalf("Logout(%s) error: %v", status, logoutErr)
			}
			for _, subj := range h.Store.OutboxSubjects() {
				if subj == service.SubjectUserSessionStarted || subj == service.SubjectUserSessionEnded || subj == service.SubjectUserSessionPrewarming {
					t.Fatalf("unexpected Eco Modus event %q emitted for PRIVACY_ONLY user", subj)
				}
			}
		})
	}
}

func TestRefreshTokenRotationReuseRevocationAndConcurrentRace(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := testkit.NewHarness(t, "", nil)
	h.SeedDirectUser(t, "rotator@example.org", "RotationSecret!2026", "Rotating Player", domain.RolePlayer, domain.AccountStatusActive, false)

	loginOut, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:         "rotator@example.org",
		Password:      "RotationSecret!2026",
		UserAgentHash: []byte("browser-ua-fingerprint"),
		IPPrefix:      "198.51.100.77",
	})
	if err != nil {
		t.Fatalf("Login error: %v", err)
	}
	if h.Store.GaugeFor(domain.RolePlayer) != 1 {
		t.Fatalf("expected PLAYER presence gauge 1, got %d", h.Store.GaugeFor(domain.RolePlayer))
	}

	rot1, err := h.AuthService.RefreshSession(ctx, service.RefreshSessionInput{
		RefreshToken: loginOut.Tokens.RefreshToken,
	})
	if err != nil {
		t.Fatalf("RefreshSession #1 error: %v", err)
	}
	if rot1.Tokens.RefreshToken == loginOut.Tokens.RefreshToken || rot1.Tokens.SessionID == loginOut.Tokens.SessionID {
		t.Fatal("expected rotated refresh token and new session ID")
	}

	_, err = h.AuthService.RefreshSession(ctx, service.RefreshSessionInput{
		RefreshToken: loginOut.Tokens.RefreshToken,
	})
	if !errors.Is(err, domain.ErrTokenReuseDetected) {
		t.Fatalf("reused refresh token err = %v, want ErrTokenReuseDetected", err)
	}
	if !h.Store.HasAuditAction("AUTH_TOKEN_REUSE_DETECTED") {
		t.Fatal("expected AUTH_TOKEN_REUSE_DETECTED audit log")
	}
	subjects := h.Store.OutboxSubjects()
	if !slices.Contains(subjects, service.SubjectUserSessionRevoked) || !slices.Contains(subjects, service.SubjectUserSessionEnded) {
		t.Fatalf("expected user.session.revoked and user.session.ended events, got %v", subjects)
	}
	if h.Store.GaugeFor(domain.RolePlayer) != 0 {
		t.Fatalf("expected PLAYER presence gauge 0 after family revocation, got %d", h.Store.GaugeFor(domain.RolePlayer))
	}

	if _, childErr := h.AuthService.RefreshSession(ctx, service.RefreshSessionInput{
		RefreshToken: rot1.Tokens.RefreshToken,
	}); !errors.Is(childErr, domain.ErrTokenReuseDetected) {
		t.Fatalf("child token after family revocation err = %v, want ErrTokenReuseDetected", childErr)
	}

	login2, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:    "rotator@example.org",
		Password: "RotationSecret!2026",
	})
	if err != nil {
		t.Fatalf("Login #2 error: %v", err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = h.AuthService.RefreshSession(ctx, service.RefreshSessionInput{
				RefreshToken: login2.Tokens.RefreshToken,
			})
		}(i)
	}
	wg.Wait()
	successes, reuses := 0, 0
	for _, e := range errs {
		if e == nil {
			successes++
		} else if errors.Is(e, domain.ErrTokenReuseDetected) {
			reuses++
		} else {
			t.Fatalf("unexpected concurrent refresh error: %v", e)
		}
	}
	if successes > 1 || reuses < 1 {
		t.Fatalf("concurrent race expected <=1 success and >=1 reuse detection, got successes=%d reuses=%d", successes, reuses)
	}
}

func TestBootstrapSystemAdminOnboardingLockUnlockAndCloudDisableMFARejection(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := testkit.NewHarness(t, "", func(cfg *svccfg.Config) {
		cfg.Service.Environment = sharedcfg.EnvironmentProd
		cfg.AuthPolicy.RequireAdminMFA = true
	})

	initialAdminSecret := strings.Join([]string{"Initial", "Bootstrap", "Pass!2026"}, "")
	rotatedAdminSecret := strings.Join([]string{"Rotated", "SysAdmin", "Pass!2026"}, "")
	adminID := h.SeedDirectUser(t, "sysadmin@princesspink.example", initialAdminSecret, "Initial SysAdmin", domain.RoleSystemAdmin, domain.AccountStatusActive, true)
	playerID := h.SeedDirectUser(t, "player@princesspink.example", "PlayerPassphrase!2026", "Normal Player", domain.RolePlayer, domain.AccountStatusActive, false)

	// 1. Freshly bootstrapped SYSTEM_ADMIN logs in -> locked in BOOTSTRAP_ONBOARDING_ONLY.
	loginOut, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:    "sysadmin@princesspink.example",
		Password: initialAdminSecret,
	})
	if err != nil {
		t.Fatalf("bootstrap admin Login error: %v", err)
	}
	if loginOut.Tokens == nil || loginOut.Tokens.Scope != domain.SessionScopeBootstrapOnboardingOnly {
		t.Fatalf("expected BOOTSTRAP_ONBOARDING_ONLY scope, got %+v", loginOut.Tokens)
	}
	if loginOut.PostLoginRedirectPath != "/account/onboarding" {
		t.Fatalf("redirect = %q, want /account/onboarding", loginOut.PostLoginRedirectPath)
	}
	claims, err := h.JWTManager.VerifyAccessToken(loginOut.Tokens.AccessToken)
	if err != nil || claims.Scope != domain.SessionScopeBootstrapOnboardingOnly {
		t.Fatalf("expected BOOTSTRAP_ONBOARDING_ONLY JWT claim, got (%+v, %v)", claims, err)
	}
	if len(h.Store.OutboxSubjects()) != 0 {
		t.Fatalf("expected zero user.session.started while in onboarding scope, got %v", h.Store.OutboxSubjects())
	}

	onboardingActor := service.Actor{
		UserID:    adminID,
		Role:      domain.RoleSystemAdmin,
		SessionID: loginOut.Tokens.SessionID,
	}

	if _, getErr := h.UserService.GetUser(ctx, service.GetUserInput{Actor: onboardingActor, TargetUserID: &playerID}); !errors.Is(getErr, domain.ErrPermissionDenied) {
		t.Fatalf("cross-user GetUser during onboarding err = %v, want ErrPermissionDenied", getErr)
	}
	if _, updErr := h.UserService.UpdateProfile(ctx, service.UpdateProfileInput{Actor: onboardingActor, DisplayName: "Blocked Edit"}); !errors.Is(updErr, domain.ErrPermissionDenied) {
		t.Fatalf("UpdateProfile during onboarding err = %v, want ErrPermissionDenied", updErr)
	}

	// 2. Rotate password -> must_change_password cleared, MFA still required -> session remains BOOTSTRAP_ONBOARDING_ONLY.
	cpOut, err := h.AuthService.ChangePassword(ctx, service.ChangePasswordInput{
		Actor:           onboardingActor,
		CurrentPassword: initialAdminSecret,
		NewPassword:     rotatedAdminSecret,
	})
	if err != nil {
		t.Fatalf("ChangePassword error: %v", err)
	}
	if cpOut.MustChangePassword || !cpOut.MFAEnrollmentRequired {
		t.Fatalf("unexpected ChangePassword output: %+v", cpOut)
	}
	sessAfterPW, sessErr := h.Store.GetSessionByID(ctx, nil, loginOut.Tokens.SessionID)
	if sessErr != nil {
		t.Fatalf("GetSessionByID: %v", sessErr)
	}
	if sessAfterPW.Scope != domain.SessionScopeBootstrapOnboardingOnly {
		t.Fatalf("expected session to remain BOOTSTRAP_ONBOARDING_ONLY before MFA, got %s", sessAfterPW.Scope)
	}

	// 3. Enroll + confirm TOTP -> session graduates atomically to FULL with fresh MFA tokens!
	_, confirmOut := h.EnrollAndConfirmTOTP(ctx, t, onboardingActor)
	if len(confirmOut.RecoveryCodes) != uacrypto.DefaultRecoveryCodeCount {
		t.Fatalf("expected %d recovery codes, got %d", uacrypto.DefaultRecoveryCodeCount, len(confirmOut.RecoveryCodes))
	}
	if confirmOut.UpgradedTokens == nil || confirmOut.UpgradedTokens.Scope != domain.SessionScopeFull {
		t.Fatalf("expected upgraded FULL tokens upon onboarding completion, got %+v", confirmOut.UpgradedTokens)
	}
	fullClaims, err := h.JWTManager.VerifyAccessToken(confirmOut.UpgradedTokens.AccessToken)
	if err != nil || fullClaims.Scope != domain.SessionScopeFull || !fullClaims.MFA || fullClaims.MFAAt == nil {
		t.Fatalf("expected FULL MFA-verified JWT claims, got (%+v, %v)", fullClaims, err)
	}
	if !h.Store.HasAuditAction("SYSTEM_ADMIN_ONBOARDING_COMPLETED") {
		t.Fatal("expected SYSTEM_ADMIN_ONBOARDING_COMPLETED audit entry")
	}

	fullActor := service.Actor{
		UserID:      adminID,
		Role:        domain.RoleSystemAdmin,
		SessionID:   confirmOut.UpgradedTokens.SessionID,
		MFAVerified: true,
	}
	lookedUp, err := h.UserService.GetUser(ctx, service.GetUserInput{Actor: fullActor, TargetUserID: &playerID})
	if err != nil || lookedUp.User.ID != playerID {
		t.Fatalf("cross-user GetUser after onboarding failed: (%+v, %v)", lookedUp, err)
	}

	// 4. DisableMFA is unconditionally rejected for SYSTEM_ADMIN in cloud!
	if _, disErr := h.UserService.DisableMFA(ctx, service.DisableMFAInput{
		Actor:           fullActor,
		CurrentPassword: rotatedAdminSecret,
	}); !errors.Is(disErr, domain.ErrPermissionDenied) {
		t.Fatalf("DisableMFA for SYSTEM_ADMIN in cloud err = %v, want ErrPermissionDenied", disErr)
	}
	if !h.Store.HasAuditAction("MFA_DISABLE_REJECTED") {
		t.Fatal("expected MFA_DISABLE_REJECTED audit entry")
	}
}

func TestEcoModusPresencePrewarmMFAStepUpWebAuthnAndLogout(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := testkit.NewHarness(t, "", nil)
	sciID := h.SeedDirectUser(t, "researcher@bio.example.eu", "ResearchSecret!2026", "Dr. Researcher", domain.RoleScientist, domain.AccountStatusActive, false)

	// 1. Initial login + TOTP + WebAuthn enrollment.
	initLogin, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:    "researcher@bio.example.eu",
		Password: "ResearchSecret!2026",
	})
	if err != nil {
		t.Fatalf("initial login error: %v", err)
	}
	sciActor := service.Actor{UserID: sciID, Role: domain.RoleScientist, SessionID: initLogin.Tokens.SessionID}

	totpSecret, confOut := h.EnrollAndConfirmTOTP(ctx, t, sciActor)

	regOpts, err := h.UserService.BeginWebAuthnRegistration(ctx, service.BeginWebAuthnRegistrationInput{Actor: sciActor})
	if err != nil {
		t.Fatalf("BeginWebAuthnRegistration error: %v", err)
	}
	authKey, credID, attJSON := buildSyntheticWebAuthnAttestation(t, regOpts.OptionsJSON, "localhost", "https://princesspink.example", 1)
	regRes, err := h.UserService.RegisterWebAuthnCredential(ctx, service.RegisterWebAuthnCredentialInput{
		Actor:           sciActor,
		AttestationJSON: attJSON,
	})
	if err != nil || regRes.CredentialID.IsNil() {
		t.Fatalf("RegisterWebAuthnCredential failed: (%+v, %v)", regRes, err)
	}

	if _, logoutErr := h.AuthService.Logout(ctx, service.LogoutInput{Actor: sciActor}); logoutErr != nil {
		t.Fatalf("Logout error: %v", logoutErr)
	}
	if h.Store.GaugeFor(domain.RoleScientist) != 0 {
		t.Fatalf("expected SCIENTIST gauge 0 after logout, got %d", h.Store.GaugeFor(domain.RoleScientist))
	}

	// 2. Second login enters interactive MFA -> emits user.session.prewarming (ADR-0018)!
	h.Advance(60 * time.Second)
	mfaLogin, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:    "researcher@bio.example.eu",
		Password: "ResearchSecret!2026",
	})
	if err != nil {
		t.Fatalf("MFA login error: %v", err)
	}
	if !mfaLogin.MFARequired || mfaLogin.MFAChallengeToken == "" || len(mfaLogin.AvailableMFAMethods) != 2 {
		t.Fatalf("expected MFARequired with TOTP + WEBAUTHN, got %+v", mfaLogin)
	}
	if !slices.Contains(h.Store.OutboxSubjects(), service.SubjectUserSessionPrewarming) {
		t.Fatalf("expected %s outbox event, got %v", service.SubjectUserSessionPrewarming, h.Store.OutboxSubjects())
	}
	if h.Store.GaugeFor(domain.RoleScientist) != 0 {
		t.Fatalf("prewarming must not increment active presence gauge yet, got %d", h.Store.GaugeFor(domain.RoleScientist))
	}

	// 3. Complete interactive MFA with TOTP -> stamps mfa_verified_at, emits user.session.started, sets gauge to 1.
	step2Code, _, err := h.TOTPEngine.GenerateCode(totpSecret, h.Now())
	if err != nil {
		t.Fatalf("GenerateCode #2: %v", err)
	}
	verifyOut, err := h.AuthService.VerifyMFA(ctx, service.VerifyMFAInput{
		MFAChallengeToken: mfaLogin.MFAChallengeToken,
		Method:            domain.MFAMethodTOTP,
		TOTPCode:          step2Code,
	})
	if err != nil {
		t.Fatalf("VerifyMFA(TOTP) error: %v", err)
	}
	if verifyOut.MFAVerifiedAt.IsZero() || verifyOut.Tokens.Scope != domain.SessionScopeFull {
		t.Fatalf("unexpected VerifyMFA output: %+v", verifyOut)
	}
	if h.Store.GaugeFor(domain.RoleScientist) != 1 {
		t.Fatalf("expected SCIENTIST gauge 1 after VerifyMFA, got %d", h.Store.GaugeFor(domain.RoleScientist))
	}

	// 4. Perform in-session Tier H MFA step-up via WebAuthn assertion (monotonic sign_count 1 -> 2).
	h.Advance(2 * time.Minute)
	stepUpActor := service.Actor{UserID: sciID, Role: domain.RoleScientist, SessionID: verifyOut.Tokens.SessionID}
	assertOpts, err := h.AuthService.BeginWebAuthnAssertion(ctx, service.BeginWebAuthnAssertionInput{Actor: &stepUpActor})
	if err != nil {
		t.Fatalf("BeginWebAuthnAssertion error: %v", err)
	}
	assertJSON := buildSyntheticWebAuthnAssertion(t, assertOpts.OptionsJSON, authKey, credID, "localhost", "https://princesspink.example", 2)
	stepUpOut, err := h.AuthService.VerifyMFA(ctx, service.VerifyMFAInput{
		Actor:                 &stepUpActor,
		Method:                domain.MFAMethodWebAuthn,
		WebAuthnAssertionJSON: assertJSON,
	})
	if err != nil {
		t.Fatalf("VerifyMFA(WebAuthn step-up) error: %v", err)
	}
	if !stepUpOut.MFAVerifiedAt.After(verifyOut.MFAVerifiedAt) {
		t.Fatalf("expected fresher mfa_verified_at after step-up: old=%v new=%v", verifyOut.MFAVerifiedAt, stepUpOut.MFAVerifiedAt)
	}

	// 5. Recovery code works once and rejects replay; RegenerateRecoveryCodes + DisableMFA + RevokeAllSessions + PasswordReset + GetJWKS.
	h.Advance(60 * time.Second)
	mfaLogin2, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:    "researcher@bio.example.eu",
		Password: "ResearchSecret!2026",
	})
	if err != nil || !mfaLogin2.MFARequired {
		t.Fatalf("MFA login #2 failed: (%+v, %v)", mfaLogin2, err)
	}
	if _, recErr := h.AuthService.VerifyMFA(ctx, service.VerifyMFAInput{
		MFAChallengeToken: mfaLogin2.MFAChallengeToken,
		UseRecoveryCode:   true,
		TOTPCode:          confOut.RecoveryCodes[0],
	}); recErr != nil {
		t.Fatalf("VerifyMFA(recovery code) error: %v", recErr)
	}
	mfaLogin3, login3Err := h.AuthService.Login(ctx, service.LoginInput{Email: "researcher@bio.example.eu", Password: "ResearchSecret!2026"})
	if login3Err != nil {
		t.Fatalf("Login #3 error: %v", login3Err)
	}
	if _, repErr := h.AuthService.VerifyMFA(ctx, service.VerifyMFAInput{
		MFAChallengeToken: mfaLogin3.MFAChallengeToken,
		UseRecoveryCode:   true,
		TOTPCode:          confOut.RecoveryCodes[0],
	}); !errors.Is(repErr, domain.ErrUnauthenticated) {
		t.Fatalf("burned recovery code replay err = %v, want ErrUnauthenticated", repErr)
	}

	stepUpActor2 := service.Actor{UserID: sciID, Role: domain.RoleScientist, SessionID: stepUpOut.Tokens.SessionID}
	regenOut, err := h.UserService.RegenerateRecoveryCodes(ctx, service.RegenerateRecoveryCodesInput{
		Actor:           stepUpActor2,
		CurrentPassword: "ResearchSecret!2026",
	})
	if err != nil || len(regenOut.RecoveryCodes) != uacrypto.DefaultRecoveryCodeCount {
		t.Fatalf("RegenerateRecoveryCodes failed: (%+v, %v)", regenOut, err)
	}

	disOut, err := h.UserService.DisableMFA(ctx, service.DisableMFAInput{
		Actor:           stepUpActor2,
		CurrentPassword: "ResearchSecret!2026",
	})
	if err != nil || disOut.MFAEnabled {
		t.Fatalf("DisableMFA for optional-MFA SCIENTIST failed: (%+v, %v)", disOut, err)
	}

	revOut, err := h.AuthService.RevokeAllSessions(ctx, service.RevokeAllSessionsInput{Actor: stepUpActor2})
	if err != nil || revOut.RevokedSessionCount < 1 {
		t.Fatalf("RevokeAllSessions failed: (%+v, %v)", revOut, err)
	}
	if h.Store.GaugeFor(domain.RoleScientist) != 0 {
		t.Fatalf("expected SCIENTIST gauge 0 after RevokeAllSessions, got %d", h.Store.GaugeFor(domain.RoleScientist))
	}

	if _, reqErr := h.AuthService.RequestPasswordReset(ctx, service.RequestPasswordResetInput{Email: "researcher@bio.example.eu"}); reqErr != nil {
		t.Fatalf("RequestPasswordReset error: %v", reqErr)
	}
	if _, compErr := h.AuthService.CompletePasswordReset(ctx, service.CompletePasswordResetInput{
		ResetToken:  h.Store.LastResetToken(),
		NewPassword: "RecoveredSecret!2027",
	}); compErr != nil {
		t.Fatalf("CompletePasswordReset error: %v", compErr)
	}
	if _, repErr := h.AuthService.CompletePasswordReset(ctx, service.CompletePasswordResetInput{
		ResetToken:  h.Store.LastResetToken(),
		NewPassword: "ReplayPassword!2027",
	}); !errors.Is(repErr, domain.ErrUnauthenticated) {
		t.Fatalf("replayed CompletePasswordReset err = %v, want ErrUnauthenticated", repErr)
	}
	if _, loginErr := h.AuthService.Login(ctx, service.LoginInput{Email: "researcher@bio.example.eu", Password: "RecoveredSecret!2027"}); loginErr != nil {
		t.Fatalf("login with reset password failed: %v", loginErr)
	}

	jwksOut, err := h.AuthService.GetJWKS(ctx)
	if err != nil || len(jwksOut.Keys) == 0 || jwksOut.Keys[0].GetAlg() != "ML-DSA-65" {
		t.Fatalf("GetJWKS unexpected output: (%+v, %v)", jwksOut, err)
	}
}

func buildSyntheticWebAuthnAttestation(t *testing.T, optionsJSON []byte, rpID, origin string, signCount uint32) (*ecdsa.PrivateKey, []byte, []byte) {
	t.Helper()
	var opts struct {
		Challenge string `json:"challenge"`
	}
	if err := json.Unmarshal(optionsJSON, &opts); err != nil {
		t.Fatalf("unmarshal registration options: %v", err)
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("ecdsa.GenerateKey: %v", err)
	}
	const credIDLen uint16 = 32
	credID := make([]byte, credIDLen)
	if _, readErr := rand.Read(credID); readErr != nil {
		t.Fatalf("rand.Read credID: %v", readErr)
	}

	clientData, err := json.Marshal(map[string]any{
		"type":        "webauthn.create",
		"challenge":   opts.Challenge,
		"origin":      origin,
		"crossOrigin": false,
	})
	if err != nil {
		t.Fatalf("marshal clientDataJSON: %v", err)
	}

	coseKey := encodeES256COSEKey(t, &priv.PublicKey)
	rpHash := sha256.Sum256([]byte(rpID))
	var authData bytes.Buffer
	authData.Write(rpHash[:])
	authData.WriteByte(0x41) // UP (0x01) | AT (0x40)
	if wErr := binary.Write(&authData, binary.BigEndian, signCount); wErr != nil {
		t.Fatalf("binary.Write signCount: %v", wErr)
	}
	authData.Write(make([]byte, 16))
	if wErr := binary.Write(&authData, binary.BigEndian, credIDLen); wErr != nil {
		t.Fatalf("binary.Write credID len: %v", wErr)
	}
	authData.Write(credID)
	authData.Write(coseKey)

	attObj := encodeNoneAttestationObject(t, authData.Bytes())
	payload, err := json.Marshal(map[string]any{
		"id":    base64.RawURLEncoding.EncodeToString(credID),
		"rawId": base64.RawURLEncoding.EncodeToString(credID),
		"type":  "public-key",
		"response": map[string]string{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"attestationObject": base64.RawURLEncoding.EncodeToString(attObj),
		},
	})
	if err != nil {
		t.Fatalf("marshal attestation JSON: %v", err)
	}
	return priv, credID, payload
}

func buildSyntheticWebAuthnAssertion(t *testing.T, optionsJSON []byte, priv *ecdsa.PrivateKey, credID []byte, rpID, origin string, signCount uint32) []byte {
	t.Helper()
	var opts struct {
		Challenge string `json:"challenge"`
	}
	if err := json.Unmarshal(optionsJSON, &opts); err != nil {
		t.Fatalf("unmarshal assertion options: %v", err)
	}

	clientData, err := json.Marshal(map[string]any{
		"type":        "webauthn.get",
		"challenge":   opts.Challenge,
		"origin":      origin,
		"crossOrigin": false,
	})
	if err != nil {
		t.Fatalf("marshal clientDataJSON: %v", err)
	}

	rpHash := sha256.Sum256([]byte(rpID))
	var authData bytes.Buffer
	authData.Write(rpHash[:])
	authData.WriteByte(0x01) // UP
	if wErr := binary.Write(&authData, binary.BigEndian, signCount); wErr != nil {
		t.Fatalf("binary.Write signCount: %v", wErr)
	}

	cdHash := sha256.Sum256(clientData)
	signed := append(append([]byte(nil), authData.Bytes()...), cdHash[:]...)
	digest := sha256.Sum256(signed)
	sig, err := ecdsa.SignASN1(rand.Reader, priv, digest[:])
	if err != nil {
		t.Fatalf("ecdsa.SignASN1: %v", err)
	}

	payload, err := json.Marshal(map[string]any{
		"id":    base64.RawURLEncoding.EncodeToString(credID),
		"rawId": base64.RawURLEncoding.EncodeToString(credID),
		"type":  "public-key",
		"response": map[string]string{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"authenticatorData": base64.RawURLEncoding.EncodeToString(authData.Bytes()),
			"signature":         base64.RawURLEncoding.EncodeToString(sig),
		},
	})
	if err != nil {
		t.Fatalf("marshal assertion JSON: %v", err)
	}
	return payload
}

func encodeES256COSEKey(t *testing.T, pub *ecdsa.PublicKey) []byte {
	t.Helper()
	uncompressed, err := pub.Bytes()
	if err != nil || len(uncompressed) != 65 || uncompressed[0] != 0x04 {
		t.Fatalf("ecdsa.PublicKey.Bytes(): len=%d err=%v", len(uncompressed), err)
	}
	xBytes := uncompressed[1:33]
	yBytes := uncompressed[33:65]

	var b bytes.Buffer
	b.WriteByte(0xa5)
	b.Write([]byte{0x01, 0x02})
	b.Write([]byte{0x03, 0x26})
	b.Write([]byte{0x20, 0x01})
	b.Write([]byte{0x21, 0x58, 0x20})
	b.Write(xBytes)
	b.Write([]byte{0x22, 0x58, 0x20})
	b.Write(yBytes)
	return b.Bytes()
}

func encodeNoneAttestationObject(t *testing.T, authData []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	b.WriteByte(0xa3)
	b.WriteByte(0x63)
	b.WriteString("fmt")
	b.WriteByte(0x64)
	b.WriteString("none")
	b.WriteByte(0x67)
	b.WriteString("attStmt")
	b.WriteByte(0xa0)
	b.WriteByte(0x68)
	b.WriteString("authData")
	n := len(authData)
	switch {
	case n < 24:
		b.WriteByte(0x40 | byte(n&0x1f))
	case n < 256:
		b.Write([]byte{0x58, byte(n & 0xff)})
	case n <= 65535:
		b.WriteByte(0x59)
		if err := binary.Write(&b, binary.BigEndian, uint16(n)); err != nil {
			t.Fatalf("binary.Write authData len: %v", err)
		}
	default:
		t.Fatalf("authData too large: %d", n)
	}
	b.Write(authData)
	return b.Bytes()
}
