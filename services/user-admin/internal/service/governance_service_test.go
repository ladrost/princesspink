// SPDX-License-Identifier: BSD-3-Clause

package service_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
	"github.com/ladrost/princesspink/services/user-admin/internal/testkit"
)

func bootstrapAndOnboardAdmin(t *testing.T, h *testkit.Harness, email, password string) service.Actor {
	t.Helper()
	ctx := context.Background()

	bootOut, err := h.RoleGovernanceService.BootstrapSystemAdmin(ctx, service.BootstrapSystemAdminInput{
		Email:                 email,
		Password:              password,
		DisplayName:           "Initial Custodian",
		ForcePasswordRotation: true,
		IdempotentCLI:         true,
	})
	if err != nil {
		t.Fatalf("BootstrapSystemAdmin: %v", err)
	}
	if bootOut.AlreadySealed {
		t.Fatal("expected initial BootstrapSystemAdmin to seal newly")
	}

	// First login enters BOOTSTRAP_ONBOARDING_ONLY (ADR-0017).
	loginOut, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:         email,
		Password:      password,
		UserAgentHash: []byte("admin-onboarding-ua"),
		IPPrefix:      "10.10.0.1",
	})
	if err != nil || loginOut.Tokens == nil {
		t.Fatalf("bootstrapped admin Login: (%+v, %v)", loginOut, err)
	}
	if loginOut.Tokens.Scope != domain.SessionScopeBootstrapOnboardingOnly {
		t.Fatalf("initial admin login scope = %s, want BOOTSTRAP_ONBOARDING_ONLY", loginOut.Tokens.Scope)
	}

	actor := service.Actor{
		UserID:    bootOut.AdminUserID,
		Role:      domain.RoleSystemAdmin,
		SessionID: loginOut.Tokens.SessionID,
	}

	// Rotate password and enroll TOTP to graduate session to FULL + MFA verified.
	rotatedPass := "RotatedCustodianStrongPass!2026"
	if _, err := h.AuthService.ChangePassword(ctx, service.ChangePasswordInput{
		Actor:           actor,
		CurrentPassword: password,
		NewPassword:     rotatedPass,
	}); err != nil {
		t.Fatalf("ChangePassword onboarding: %v", err)
	}
	_, confirmOut := h.EnrollAndConfirmTOTP(ctx, t, actor)
	if confirmOut.UpgradedTokens == nil || confirmOut.UpgradedTokens.Scope != domain.SessionScopeFull {
		t.Fatalf("expected FULL session upgrade after onboarding TOTP confirm, got %+v", confirmOut.UpgradedTokens)
	}
	actor.SessionID = confirmOut.UpgradedTokens.SessionID
	actor.MFAVerified = true
	return actor
}

func TestBootstrapSystemAdminSealsOnceRejectsReplaysAndRaces(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	// 1. Cloud guardrails require >=20-char password and force_password_rotation=true.
	cloudH := testkit.NewHarness(t, "kid-boot-cloud", func(cfg *svccfg.Config) {
		cfg.Service.Environment = sharedcfg.EnvironmentProd
		cfg.AuthPolicy.RequireGMMFA = true
		cfg.AuthPolicy.RequireScientistMFA = true
		cfg.AuthPolicy.RequireEmailVerification = true
	})
	if _, err := cloudH.RoleGovernanceService.BootstrapSystemAdmin(ctx, service.BootstrapSystemAdminInput{
		Email:                 "cloud-admin@princesspink.example",
		Password:              "ShortCloud123!",
		DisplayName:           "Cloud Admin",
		ForcePasswordRotation: true,
		Environment:           "prod",
	}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("cloud short password err = %v, want ErrInvalidArgument", err)
	}
	if _, err := cloudH.RoleGovernanceService.BootstrapSystemAdmin(ctx, service.BootstrapSystemAdminInput{
		Email:                 "cloud-admin@princesspink.example",
		Password:              "CloudHighEntropyBootstrap!2026",
		DisplayName:           "Cloud Admin",
		ForcePasswordRotation: false,
		Environment:           "prod",
	}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("cloud force_password_rotation=false err = %v, want ErrInvalidArgument", err)
	}

	// 2. Concurrent gRPC race: strictly 1 seals, all others fail with ErrBootstrapAlreadySealed + audit.
	const contenders = 6
	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		succeeded []service.BootstrapSystemAdminOutput
		sealedErr int
	)
	for i := range contenders {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			out, err := cloudH.RoleGovernanceService.BootstrapSystemAdmin(ctx, service.BootstrapSystemAdminInput{
				Email:                 fmt.Sprintf("cloud-admin-%d@princesspink.example", idx),
				Password:              "CloudHighEntropyBootstrap!2026",
				DisplayName:           "Cloud Admin",
				ForcePasswordRotation: true,
				Environment:           "prod",
				IdempotentCLI:         false,
			})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				succeeded = append(succeeded, out)
			case errors.Is(err, domain.ErrBootstrapAlreadySealed):
				sealedErr++
			default:
				t.Errorf("contender %d unexpected err: %v", idx, err)
			}
		}(i)
	}
	wg.Wait()

	if len(succeeded) != 1 || sealedErr != contenders-1 {
		t.Fatalf("concurrent bootstrap race: succeeded=%d sealedErr=%d, want 1 and %d", len(succeeded), sealedErr, contenders-1)
	}
	if cloudH.Store.UserCount() != 1 {
		t.Fatalf("stored user count = %d, want 1", cloudH.Store.UserCount())
	}
	if !cloudH.Store.HasAuditAction("SYSTEM_ADMIN_BOOTSTRAPPED") {
		t.Fatal("missing SYSTEM_ADMIN_BOOTSTRAPPED audit entry")
	}
	if !cloudH.Store.HasAuditAction("BOOTSTRAP_REPLAY_REJECTED") {
		t.Fatal("missing BOOTSTRAP_REPLAY_REJECTED audit entry")
	}

	// 3. CLI idempotent re-run returns AlreadySealed=true without modifying sealed admin.
	cliOut, err := cloudH.RoleGovernanceService.BootstrapSystemAdmin(ctx, service.BootstrapSystemAdminInput{
		Email:                 "ignored-rerun@princesspink.example",
		Password:              "DifferentCloudHighEntropy!2026",
		DisplayName:           "Ignored Re-Run",
		ForcePasswordRotation: true,
		Environment:           "prod",
		IdempotentCLI:         true,
	})
	if err != nil {
		t.Fatalf("CLI idempotent re-run error: %v", err)
	}
	if !cliOut.AlreadySealed || cliOut.AdminUserID != succeeded[0].AdminUserID {
		t.Fatalf("CLI idempotent re-run = %+v, want AlreadySealed=true admin=%s", cliOut, succeeded[0].AdminUserID)
	}

	// Verify system.bootstrap.completed outbox event emitted strictly once.
	var bootEvents int
	for _, ev := range cloudH.Store.OutboxEvents() {
		if ev.Subject == service.SubjectSystemBootstrapCompleted {
			bootEvents++
			var env commonv1.EventEnvelope
			if err := proto.Unmarshal(ev.Payload, &env); err != nil {
				t.Fatalf("unmarshal EventEnvelope: %v", err)
			}
			var payload useradminv1.SystemBootstrapCompletedEvent
			if err := env.GetPayload().UnmarshalTo(&payload); err != nil {
				t.Fatalf("unmarshal SystemBootstrapCompletedEvent: %v", err)
			}
			if payload.GetInitialSystemAdminId().GetValue() != succeeded[0].AdminUserID.String() {
				t.Fatalf("event admin id = %s, want %s", payload.GetInitialSystemAdminId().GetValue(), succeeded[0].AdminUserID)
			}
		}
	}
	if bootEvents != 1 {
		t.Fatalf("system.bootstrap.completed count = %d, want 1", bootEvents)
	}
}

func TestBreakGlassRecoverAdminMFAResetsAccountRevokesSessionsAndForcesOnboarding(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := testkit.NewHarness(t, "kid-break-glass", nil)
	adminActor := bootstrapAndOnboardAdmin(t, h, "bg-admin@example.org", "InitialAdminBoot!2026")
	playerID := h.SeedDirectUser(t, "bg-player@example.org", "PlayerStrongPass!2026", "Normal Player", domain.RolePlayer, domain.AccountStatusActive, false)

	// Non-SYSTEM_ADMIN target must be denied.
	if _, err := h.RoleGovernanceService.RecoverAdminMFA(ctx, service.RecoverAdminMFAInput{
		AdminUserID: playerID,
		Reason:      "INC-2026-404 unauthorized player reset attempt",
	}); !errors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("RecoverAdminMFA(PLAYER) err = %v, want ErrPermissionDenied", err)
	}

	// Run break-glass recovery against the MFA-enrolled SYSTEM_ADMIN.
	recOut, err := h.RoleGovernanceService.RecoverAdminMFA(ctx, service.RecoverAdminMFAInput{
		AdminUserID: adminActor.UserID,
		Reason:      "INC-2026-501 hardware key loss approved by two operators",
	})
	if err != nil {
		t.Fatalf("RecoverAdminMFA(SYSTEM_ADMIN) error: %v", err)
	}
	if recOut.RevokedSessionCount != 1 {
		t.Fatalf("RevokedSessionCount = %d, want 1", recOut.RevokedSessionCount)
	}
	if !h.Store.HasAuditAction("SYSTEM_ADMIN_BREAK_GLASS_MFA_RESET") {
		t.Fatal("missing SYSTEM_ADMIN_BREAK_GLASS_MFA_RESET audit entry")
	}

	// Verify user row flags, MFA credentials, recovery codes, and session revocation event.
	storedAdmin, err := h.Store.GetUserByID(ctx, nil, adminActor.UserID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if storedAdmin.MFAEnabled || !storedAdmin.MustChangePassword {
		t.Fatalf("post-recovery admin flags: mfa_enabled=%t must_change_password=%t, want false/true", storedAdmin.MFAEnabled, storedAdmin.MustChangePassword)
	}
	creds, credErr := h.Store.ListVerifiedMFACredentials(ctx, nil, adminActor.UserID)
	if credErr != nil {
		t.Fatalf("ListVerifiedMFACredentials: %v", credErr)
	}
	codes, codeErr := h.Store.ListRecoveryCodes(ctx, nil, adminActor.UserID)
	if codeErr != nil {
		t.Fatalf("ListRecoveryCodes: %v", codeErr)
	}
	if len(creds) != 0 || len(codes) != 0 {
		t.Fatalf("stale MFA artifacts remain: creds=%d codes=%d", len(creds), len(codes))
	}

	foundRevoked := false
	for _, ev := range h.Store.OutboxEvents() {
		if ev.Subject == service.SubjectUserSessionRevoked {
			foundRevoked = true
		}
	}
	if !foundRevoked {
		t.Fatal("expected user.session.revoked outbox event on break-glass recovery")
	}

	// Subsequent login with the rotated password must be forced back into BOOTSTRAP_ONBOARDING_ONLY!
	reLogin, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:         "bg-admin@example.org",
		Password:      "RotatedCustodianStrongPass!2026",
		UserAgentHash: []byte("re-enroll-ua"),
		IPPrefix:      "10.10.0.2",
	})
	if err != nil || reLogin.Tokens == nil {
		t.Fatalf("post-recovery Login failed: (%+v, %v)", reLogin, err)
	}
	if reLogin.Tokens.Scope != domain.SessionScopeBootstrapOnboardingOnly {
		t.Fatalf("post-recovery login scope = %s, want BOOTSTRAP_ONBOARDING_ONLY", reLogin.Tokens.Scope)
	}
}

func TestNominateInitialGameMasterStrictZeroGMAndConcurrentRace(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := testkit.NewHarness(t, "kid-init-gm-race", nil)
	adminActor := bootstrapAndOnboardAdmin(t, h, "nom-admin@example.org", "InitialAdminBoot!2026")
	sciID := h.SeedDirectUser(t, "nom-sci@example.org", "StrongPass!2026", "Nom Scientist", domain.RoleScientist, domain.AccountStatusActive, false)

	// Cannot nominate SYSTEM_ADMIN or SCIENTIST.
	if _, err := h.RoleGovernanceService.NominateInitialGameMaster(ctx, service.NominateInitialGameMasterInput{
		Actor:              adminActor,
		TargetPlayerUserID: adminActor.UserID,
		Rationale:          "Attempt self-nomination as GM",
	}); !errors.Is(err, domain.ErrSystemAdminRoleImmutable) {
		t.Fatalf("nominate SYSTEM_ADMIN err = %v, want ErrSystemAdminRoleImmutable", err)
	}
	if _, err := h.RoleGovernanceService.NominateInitialGameMaster(ctx, service.NominateInitialGameMasterInput{
		Actor:              adminActor,
		TargetPlayerUserID: sciID,
		Rationale:          "Attempt scientist GM nomination",
	}); !errors.Is(err, domain.ErrFailedPrecondition) {
		t.Fatalf("nominate SCIENTIST err = %v, want ErrFailedPrecondition", err)
	}

	// Seed 8 active PLAYER candidates and race concurrent NominateInitialGameMaster calls!
	const n = 8
	candidates := make([]uuid.UserID, n)
	for i := range n {
		candidates[i] = h.SeedDirectUser(
			t,
			fmt.Sprintf("nom-player-%d@example.org", i),
			"StrongPass!2026",
			fmt.Sprintf("Candidate %d", i),
			domain.RolePlayer,
			domain.AccountStatusActive,
			false,
		)
	}

	var (
		wg           sync.WaitGroup
		mu           sync.Mutex
		winners      []uuid.UserID
		precondFails int
	)
	for _, cid := range candidates {
		wg.Add(1)
		go func(targetID uuid.UserID) {
			defer wg.Done()
			out, err := h.RoleGovernanceService.NominateInitialGameMaster(ctx, service.NominateInitialGameMasterInput{
				Actor:              adminActor,
				TargetPlayerUserID: targetID,
				Rationale:          "Stage 7 go-live initial Game Master nomination",
			})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				winners = append(winners, out.PromotedUser.ID)
			case errors.Is(err, domain.ErrFailedPrecondition):
				precondFails++
			default:
				t.Errorf("concurrent NominateInitialGameMaster unexpected err: %v", err)
			}
		}(cid)
	}
	wg.Wait()

	if len(winners) != 1 || precondFails != n-1 {
		t.Fatalf("concurrent initial GM race: winners=%d precondFails=%d, want 1 and %d", len(winners), precondFails, n-1)
	}

	// Subsequent nomination at active_gm_count == 1 must fail with ErrFailedPrecondition.
	var loser uuid.UserID
	for _, cid := range candidates {
		if cid != winners[0] {
			loser = cid
			break
		}
	}
	if _, err := h.RoleGovernanceService.NominateInitialGameMaster(ctx, service.NominateInitialGameMasterInput{
		Actor:              adminActor,
		TargetPlayerUserID: loser,
		Rationale:          "Second nomination must fail while active GM exists",
	}); !errors.Is(err, domain.ErrFailedPrecondition) {
		t.Fatalf("second NominateInitialGameMaster err = %v, want ErrFailedPrecondition", err)
	}

	// Revoking the sole GM drops active_gm_count back to 0, re-enabling zero-GM recovery nomination!
	if _, err := h.RoleGovernanceService.RevokeGameMasterRole(ctx, service.RevokeGameMasterRoleInput{
		Actor:        adminActor,
		TargetUserID: winners[0],
		Rationale:    "Stepping down as sole community GM",
	}); err != nil {
		t.Fatalf("RevokeGameMasterRole(sole GM): %v", err)
	}
	recNom, err := h.RoleGovernanceService.NominateInitialGameMaster(ctx, service.NominateInitialGameMasterInput{
		Actor:              adminActor,
		TargetPlayerUserID: loser,
		Rationale:          "Zero-GM recovery nomination after sole GM revocation",
	})
	if err != nil || recNom.PromotedUser.Role != domain.RoleGameMaster {
		t.Fatalf("zero-GM recovery NominateInitialGameMaster = (%+v, %v)", recNom, err)
	}
}

func TestPeerGmPromotionLifecycleAndRBAC(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := testkit.NewHarness(t, "kid-peer-promo", func(cfg *svccfg.Config) {
		cfg.AuthPolicy.RequireGMMFA = true
		cfg.AuthPolicy.GmPromotionTTL = 24 * time.Hour
	})

	adminActor := bootstrapAndOnboardAdmin(t, h, "promo-admin@example.org", "InitialAdminBoot!2026")
	p1ID := h.SeedDirectUser(t, "promo-p1@example.org", "StrongPass!2026", "Player One", domain.RolePlayer, domain.AccountStatusActive, false)
	p2ID := h.SeedDirectUser(t, "promo-p2@example.org", "StrongPass!2026", "Player Two", domain.RolePlayer, domain.AccountStatusActive, false)
	gm1ID := h.SeedDirectUser(t, "promo-gm1@example.org", "StrongPass!2026", "GM One", domain.RoleGameMaster, domain.AccountStatusActive, false)
	gm2ID := h.SeedDirectUser(t, "promo-gm2@example.org", "StrongPass!2026", "GM Two", domain.RoleGameMaster, domain.AccountStatusActive, false)
	sciID := h.SeedDirectUser(t, "promo-sci@example.org", "StrongPass!2026", "Sci One", domain.RoleScientist, domain.AccountStatusActive, false)

	p1Actor := service.Actor{UserID: p1ID, Role: domain.RolePlayer}
	p2Actor := service.Actor{UserID: p2ID, Role: domain.RolePlayer}
	sciActor := service.Actor{UserID: sciID, Role: domain.RoleScientist}

	// Enroll TOTP for GM1 so REQUIRE_GM_MFA is satisfied.
	gm1Login, err := h.AuthService.Login(ctx, service.LoginInput{
		Email: "promo-gm1@example.org", Password: "StrongPass!2026", UserAgentHash: []byte("gm1"), IPPrefix: "10.0.1.1",
	})
	if err != nil || gm1Login.Tokens == nil {
		t.Fatalf("gm1 login: (%+v, %v)", gm1Login, err)
	}
	gm1Actor := service.Actor{UserID: gm1ID, Role: domain.RoleGameMaster, SessionID: gm1Login.Tokens.SessionID}
	_, gm1Confirm := h.EnrollAndConfirmTOTP(ctx, t, gm1Actor)
	if gm1Confirm.UpgradedTokens != nil {
		gm1Actor.SessionID = gm1Confirm.UpgradedTokens.SessionID
	}
	gm1Actor.MFAVerified = true

	// Enroll TOTP for GM2 as well.
	gm2Login, err := h.AuthService.Login(ctx, service.LoginInput{
		Email: "promo-gm2@example.org", Password: "StrongPass!2026", UserAgentHash: []byte("gm2"), IPPrefix: "10.0.1.2",
	})
	if err != nil || gm2Login.Tokens == nil {
		t.Fatalf("gm2 login: (%+v, %v)", gm2Login, err)
	}
	gm2Actor := service.Actor{UserID: gm2ID, Role: domain.RoleGameMaster, SessionID: gm2Login.Tokens.SessionID}
	_, gm2Confirm := h.EnrollAndConfirmTOTP(ctx, t, gm2Actor)
	if gm2Confirm.UpgradedTokens != nil {
		gm2Actor.SessionID = gm2Confirm.UpgradedTokens.SessionID
	}
	gm2Actor.MFAVerified = true

	// 1. SCIENTIST and SYSTEM_ADMIN are strictly denied peer promotion requests.
	for _, blocked := range []service.Actor{sciActor, adminActor} {
		if _, denyErr := h.RoleGovernanceService.RequestGmPromotion(ctx, service.RequestGmPromotionInput{
			Actor:          blocked,
			TargetGMUserID: gm1ID,
			RequestNote:    "Unauthorized promotion request",
		}); !errors.Is(denyErr, domain.ErrPermissionDenied) {
			t.Fatalf("RequestGmPromotion(%s) err = %v, want ErrPermissionDenied", blocked.Role, denyErr)
		}
	}

	// 2. Self-request and non-GM target are rejected.
	if _, selfErr := h.RoleGovernanceService.RequestGmPromotion(ctx, service.RequestGmPromotionInput{
		Actor:          p1Actor,
		TargetGMUserID: p1ID,
		RequestNote:    "Self promotion should fail",
	}); !errors.Is(selfErr, domain.ErrInvalidArgument) {
		t.Fatalf("self RequestGmPromotion err = %v, want ErrInvalidArgument", selfErr)
	}
	if _, nonGMErr := h.RoleGovernanceService.RequestGmPromotion(ctx, service.RequestGmPromotionInput{
		Actor:          p1Actor,
		TargetGMUserID: p2ID,
		RequestNote:    "Requesting another player should fail",
	}); !errors.Is(nonGMErr, domain.ErrFailedPrecondition) {
		t.Fatalf("non-GM target RequestGmPromotion err = %v, want ErrFailedPrecondition", nonGMErr)
	}

	// 3. P1 requests promotion from GM1; duplicate PENDING request returns ErrConflict.
	req1, err := h.RoleGovernanceService.RequestGmPromotion(ctx, service.RequestGmPromotionInput{
		Actor:          p1Actor,
		TargetGMUserID: gm1ID,
		RequestNote:    "Ready to host a 19th-century generational lineage campaign.",
	})
	if err != nil {
		t.Fatalf("RequestGmPromotion: %v", err)
	}
	if _, dupErr := h.RoleGovernanceService.RequestGmPromotion(ctx, service.RequestGmPromotionInput{
		Actor:          p1Actor,
		TargetGMUserID: gm2ID,
		RequestNote:    "Second open request must conflict",
	}); !errors.Is(dupErr, domain.ErrConflict) {
		t.Fatalf("duplicate PENDING RequestGmPromotion err = %v, want ErrConflict", dupErr)
	}

	// 4. Non-addressed GM2 cannot approve P1's request addressed to GM1.
	if _, wrongGMErr := h.RoleGovernanceService.ApproveGmPromotionRequest(ctx, service.DecideGmPromotionRequestInput{
		Actor:     gm2Actor,
		RequestID: req1.Request.ID,
	}); !errors.Is(wrongGMErr, domain.ErrPermissionDenied) {
		t.Fatalf("non-addressed GM approve err = %v, want ErrPermissionDenied", wrongGMErr)
	}

	// 5. GM without MFA verification is denied when REQUIRE_GM_MFA=true.
	if _, noMFAErr := h.RoleGovernanceService.ApproveGmPromotionRequest(ctx, service.DecideGmPromotionRequestInput{
		Actor:     service.Actor{UserID: gm1ID, Role: domain.RoleGameMaster, MFAVerified: false},
		RequestID: req1.Request.ID,
	}); !errors.Is(noMFAErr, domain.ErrPermissionDenied) {
		t.Fatalf("unverified GM approve err = %v, want ErrPermissionDenied", noMFAErr)
	}

	// 6. P1 cancels req1 -> opens fresh req2 -> expires past 24h -> lazy expiry unblocks req3 -> GM1 approves!
	cancelOut, err := h.RoleGovernanceService.CancelGmPromotionRequest(ctx, service.CancelGmPromotionRequestInput{
		Actor:     p1Actor,
		RequestID: req1.Request.ID,
	})
	if err != nil || cancelOut.Request.Status != domain.GmPromotionStatusCancelled {
		t.Fatalf("CancelGmPromotionRequest = (%+v, %v)", cancelOut, err)
	}

	req2, err := h.RoleGovernanceService.RequestGmPromotion(ctx, service.RequestGmPromotionInput{
		Actor:          p1Actor,
		TargetGMUserID: gm1ID,
		RequestNote:    "Re-opening after editing campaign draft.",
	})
	if err != nil {
		t.Fatalf("RequestGmPromotion(req2): %v", err)
	}
	h.Advance(25 * time.Hour)
	gm1Verified := service.Actor{UserID: gm1ID, Role: domain.RoleGameMaster, MFAVerified: true}
	if _, expErr := h.RoleGovernanceService.ApproveGmPromotionRequest(ctx, service.DecideGmPromotionRequestInput{
		Actor:     gm1Verified,
		RequestID: req2.Request.ID,
	}); !errors.Is(expErr, domain.ErrFailedPrecondition) {
		t.Fatalf("Approve expired request err = %v, want ErrFailedPrecondition", expErr)
	}

	req3, err := h.RoleGovernanceService.RequestGmPromotion(ctx, service.RequestGmPromotionInput{
		Actor:          p1Actor,
		TargetGMUserID: gm1ID,
		RequestNote:    "Fresh request after expiry.",
	})
	if err != nil {
		t.Fatalf("RequestGmPromotion(req3): %v", err)
	}

	// ListGmPromotionRequests for P1 returns all 3 outgoing requests ordered newest first.
	listOut, err := h.RoleGovernanceService.ListGmPromotionRequests(ctx, service.ListGmPromotionRequestsInput{
		Actor:    p1Actor,
		PageSize: 10,
	})
	if err != nil {
		t.Fatalf("ListGmPromotionRequests(P1) error: %v", err)
	}
	if len(listOut.Requests) != 3 {
		t.Fatalf("ListGmPromotionRequests(P1) len = %d, want 3", len(listOut.Requests))
	}

	// Approve req3 via MFA-verified GM1.
	appOut, err := h.RoleGovernanceService.ApproveGmPromotionRequest(ctx, service.DecideGmPromotionRequestInput{
		Actor:          gm1Verified,
		RequestID:      req3.Request.ID,
		DecisionReason: "Strong familiarity with scientific lineage rules.",
	})
	if err != nil {
		t.Fatalf("ApproveGmPromotionRequest(req3): %v", err)
	}
	if appOut.PromotedUser.Role != domain.RoleGameMaster || appOut.Request.Status != domain.GmPromotionStatusApproved {
		t.Fatalf("unexpected approval result: %+v", appOut)
	}

	// P2 opens request to GM1 -> GM1 rejects -> P2 remains PLAYER.
	p2Req, err := h.RoleGovernanceService.RequestGmPromotion(ctx, service.RequestGmPromotionInput{
		Actor:          p2Actor,
		TargetGMUserID: gm1ID,
		RequestNote:    "Would like to host a small group.",
	})
	if err != nil {
		t.Fatalf("RequestGmPromotion(P2): %v", err)
	}
	rejOut, err := h.RoleGovernanceService.RejectGmPromotionRequest(ctx, service.DecideGmPromotionRequestInput{
		Actor:          gm1Verified,
		RequestID:      p2Req.Request.ID,
		DecisionReason: "Complete one full campaign as Player first.",
	})
	if err != nil || rejOut.Request.Status != domain.GmPromotionStatusRejected {
		t.Fatalf("RejectGmPromotionRequest(P2) = (%+v, %v)", rejOut, err)
	}
	p2Stored, p2Err := h.Store.GetUserByID(ctx, nil, p2ID)
	if p2Err != nil {
		t.Fatalf("GetUserByID(p2): %v", p2Err)
	}
	if p2Stored.Role != domain.RolePlayer {
		t.Fatalf("rejected P2 role = %s, want PLAYER", p2Stored.Role)
	}
}

func TestRevokeGMBanUnbanAndPausedGroupRecovery(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := testkit.NewHarness(t, "kid-revoke-ban", nil)
	adminActor := bootstrapAndOnboardAdmin(t, h, "gov-admin@example.org", "InitialAdminBoot!2026")
	otherAdminID := h.SeedDirectUser(t, "gov-admin2@example.org", "StrongPass!2026", "Other Admin", domain.RoleSystemAdmin, domain.AccountStatusActive, false)

	gm1ID := h.SeedDirectUser(t, "gov-gm1@example.org", "StrongPass!2026", "GM One", domain.RoleGameMaster, domain.AccountStatusActive, false)
	gm2ID := h.SeedDirectUser(t, "gov-gm2@example.org", "StrongPass!2026", "GM Two", domain.RoleGameMaster, domain.AccountStatusActive, false)
	p1ID := h.SeedDirectUser(t, "gov-p1@example.org", "StrongPass!2026", "Player One", domain.RolePlayer, domain.AccountStatusActive, false)
	sciID := h.SeedDirectUser(t, "gov-sci@example.org", "StrongPass!2026", "Scientist One", domain.RoleScientist, domain.AccountStatusActive, false)

	// Log in GM1 and start an ACTIVE Group managed by GM1, plus open a pending promotion request addressed to GM1.
	gm1Login, err := h.AuthService.Login(ctx, service.LoginInput{
		Email: "gov-gm1@example.org", Password: "StrongPass!2026", UserAgentHash: []byte("gm1"), IPPrefix: "10.2.0.1",
	})
	if err != nil || gm1Login.Tokens == nil {
		t.Fatalf("gm1 login: (%+v, %v)", gm1Login, err)
	}
	gm1Actor := service.Actor{UserID: gm1ID, Role: domain.RoleGameMaster, SessionID: gm1Login.Tokens.SessionID}
	startDate := domain.SimDate{Year: 1900, Month: 1, Day: 1}
	grp1, err := h.GroupService.CreateGroup(ctx, service.CreateGroupInput{
		Actor: gm1Actor, Name: "Revoke Target Group", SimStartDate: &startDate,
	})
	if err != nil {
		t.Fatalf("CreateGroup(grp1): %v", err)
	}
	if _, startErr := h.GroupService.StartGroup(ctx, service.StartGroupInput{
		Actor: gm1Actor, GroupID: grp1.Group.ID, SimStartDate: &startDate,
	}); startErr != nil {
		t.Fatalf("StartGroup(grp1): %v", startErr)
	}
	if _, promErr := h.RoleGovernanceService.RequestGmPromotion(ctx, service.RequestGmPromotionInput{
		Actor: service.Actor{UserID: p1ID, Role: domain.RolePlayer}, TargetGMUserID: gm1ID, RequestNote: "Pending request to GM1",
	}); promErr != nil {
		t.Fatalf("RequestGmPromotion(p1->gm1): %v", promErr)
	}

	// 1. RevokeGameMasterRole(GM1) reverts GM1->PLAYER, cancels pending promotion, pauses grp1->PAUSED_NO_GM, revokes sessions!
	revOut, err := h.RoleGovernanceService.RevokeGameMasterRole(ctx, service.RevokeGameMasterRoleInput{
		Actor:        adminActor,
		TargetUserID: gm1ID,
		Rationale:    "GM stepped back from stewardship duties",
	})
	if err != nil {
		t.Fatalf("RevokeGameMasterRole(GM1): %v", err)
	}
	if revOut.User.Role != domain.RolePlayer || revOut.CanceledPromotionRequestCount != 1 || len(revOut.PausedGroupIDs) != 1 || revOut.PausedGroupIDs[0] != grp1.Group.ID {
		t.Fatalf("unexpected RevokeGameMasterRole output: %+v", revOut)
	}
	pausedGrp1, getGrpErr := h.Store.GetGroupByID(ctx, nil, grp1.Group.ID)
	if getGrpErr != nil {
		t.Fatalf("GetGroupByID(grp1): %v", getGrpErr)
	}
	if pausedGrp1.Status != domain.GroupStatusPausedNoGM {
		t.Fatalf("grp1 status = %s, want PAUSED_NO_GM", pausedGrp1.Status)
	}

	// Verify user.session.revoked and user.gm_role.revoked were enqueued.
	subjects := h.Store.OutboxSubjects()
	assertContainsSubject(t, subjects, service.SubjectUserSessionRevoked)
	assertContainsSubject(t, subjects, service.SubjectUserGmRoleRevoked)
	assertContainsSubject(t, subjects, service.SubjectGroupPausedNoGM)

	// 2. ReassignPausedGroupGM hands grp1 to GM2 (rejecting SYSTEM_ADMIN and PLAYER targets).
	if _, badAdminErr := h.RoleGovernanceService.ReassignPausedGroupGM(ctx, service.ReassignPausedGroupGMInput{
		Actor: adminActor, GroupID: grp1.Group.ID, NewGameMasterUserID: adminActor.UserID, Rationale: "Invalid admin GM handoff",
	}); !errors.Is(badAdminErr, domain.ErrSystemAdminRoleImmutable) {
		t.Fatalf("ReassignPausedGroupGM(SYSTEM_ADMIN) err = %v, want ErrSystemAdminRoleImmutable", badAdminErr)
	}
	if _, badPlayerErr := h.RoleGovernanceService.ReassignPausedGroupGM(ctx, service.ReassignPausedGroupGMInput{
		Actor: adminActor, GroupID: grp1.Group.ID, NewGameMasterUserID: p1ID, Rationale: "Invalid player GM handoff",
	}); !errors.Is(badPlayerErr, domain.ErrFailedPrecondition) {
		t.Fatalf("ReassignPausedGroupGM(PLAYER) err = %v, want ErrFailedPrecondition", badPlayerErr)
	}
	reOut, err := h.RoleGovernanceService.ReassignPausedGroupGM(ctx, service.ReassignPausedGroupGMInput{
		Actor:               adminActor,
		GroupID:             grp1.Group.ID,
		NewGameMasterUserID: gm2ID,
		Rationale:           "Transferring stewardship to active GM Two",
	})
	if err != nil {
		t.Fatalf("ReassignPausedGroupGM(GM2): %v", err)
	}
	if reOut.Group.Status != domain.GroupStatusActive || reOut.Group.GameMasterID != gm2ID {
		t.Fatalf("reassigned group = %+v", reOut.Group)
	}

	// 3. BanUser forbids banning self or any SYSTEM_ADMIN.
	if _, selfBanErr := h.RoleGovernanceService.BanUser(ctx, service.BanUserInput{
		Actor: adminActor, TargetUserID: adminActor.UserID, Reason: "Self ban forbidden",
	}); !errors.Is(selfBanErr, domain.ErrFailedPrecondition) {
		t.Fatalf("BanUser(self) err = %v, want ErrFailedPrecondition", selfBanErr)
	}
	if _, adminBanErr := h.RoleGovernanceService.BanUser(ctx, service.BanUserInput{
		Actor: adminActor, TargetUserID: otherAdminID, Reason: "Banning SYSTEM_ADMIN forbidden",
	}); !errors.Is(adminBanErr, domain.ErrSystemAdminRoleImmutable) {
		t.Fatalf("BanUser(other SYSTEM_ADMIN) err = %v, want ErrSystemAdminRoleImmutable", adminBanErr)
	}

	// 4. Log in GM2, then BanUser(GM2): strips GM->PLAYER, pauses grp1->PAUSED_NO_GM, revokes GM2's session, emits user.banned + user.session.revoked!
	gm2Login, err := h.AuthService.Login(ctx, service.LoginInput{
		Email: "gov-gm2@example.org", Password: "StrongPass!2026", UserAgentHash: []byte("gm2"), IPPrefix: "10.2.0.2",
	})
	if err != nil || gm2Login.Tokens == nil {
		t.Fatalf("gm2 login: (%+v, %v)", gm2Login, err)
	}
	banOut, err := h.RoleGovernanceService.BanUser(ctx, service.BanUserInput{
		Actor:        adminActor,
		TargetUserID: gm2ID,
		Reason:       "Repeated platform policy violations after warning",
	})
	if err != nil {
		t.Fatalf("BanUser(GM2): %v", err)
	}
	if banOut.Ban.PriorRole != domain.RoleGameMaster || banOut.RevokedSessionCount != 1 || len(banOut.PausedGroupIDs) != 1 || banOut.PausedGroupIDs[0] != grp1.Group.ID {
		t.Fatalf("unexpected BanUser(GM2) output: %+v", banOut)
	}
	assertContainsSubject(t, h.Store.OutboxSubjects(), service.SubjectUserBanned)

	// Banned GM2 cannot log in (AuthService returns generic ErrUnauthenticated to avoid status enumeration)
	// and cannot refresh their revoked session.
	if _, loginErr := h.AuthService.Login(ctx, service.LoginInput{
		Email: "gov-gm2@example.org", Password: "StrongPass!2026", UserAgentHash: []byte("gm2-banned"), IPPrefix: "10.2.0.2",
	}); !errors.Is(loginErr, domain.ErrUnauthenticated) {
		t.Fatalf("banned user Login err = %v, want ErrUnauthenticated", loginErr)
	}
	if _, refErr := h.AuthService.RefreshSession(ctx, service.RefreshSessionInput{
		RefreshToken:  gm2Login.Tokens.RefreshToken,
		UserAgentHash: []byte("gm2"),
		IPPrefix:      "10.2.0.2",
	}); !errors.Is(refErr, domain.ErrTokenReuseDetected) && !errors.Is(refErr, domain.ErrUnauthenticated) {
		t.Fatalf("banned user Refresh err = %v, want ErrTokenReuseDetected or ErrUnauthenticated", refErr)
	}

	// 5. ArchivePausedGroup archives grp1 and seals IN_GROUP transfers via CharacterVerifier!
	archOut, err := h.RoleGovernanceService.ArchivePausedGroup(ctx, service.ArchivePausedGroupInput{
		Actor:     adminActor,
		GroupID:   grp1.Group.ID,
		Rationale: "Closing orphaned campaign cleanly",
	})
	if err != nil || archOut.Group.Status != domain.GroupStatusArchived {
		t.Fatalf("ArchivePausedGroup = (%+v, %v)", archOut, err)
	}
	sealCalls := h.CharacterVerifier.SealCalls()
	if len(sealCalls) != 1 || sealCalls[0].GroupID != grp1.Group.ID {
		t.Fatalf("SealGroupTransfersIrreversible calls = %+v, want 1 call for %s", sealCalls, grp1.Group.ID)
	}

	// 6. UnbanUser(GM2) restores ACTIVE as PLAYER (never auto-restores GAME_MASTER!).
	unbanOut, err := h.RoleGovernanceService.UnbanUser(ctx, service.UnbanUserInput{
		Actor:        adminActor,
		TargetUserID: gm2ID,
		LiftReason:   "Appeal approved after cooling-off review",
	})
	if err != nil {
		t.Fatalf("UnbanUser(GM2): %v", err)
	}
	if unbanOut.User.Status != domain.AccountStatusActive || unbanOut.User.Role != domain.RolePlayer || unbanOut.Ban.LiftedAt == nil {
		t.Fatalf("unexpected UnbanUser output: %+v", unbanOut)
	}
	assertContainsSubject(t, h.Store.OutboxSubjects(), service.SubjectUserUnbanned)

	// 7. SCIENTIST ban & unban preserves SCIENTIST role cleanly.
	if _, banSciErr := h.RoleGovernanceService.BanUser(ctx, service.BanUserInput{
		Actor: adminActor, TargetUserID: sciID, Reason: "Automated scraping rate-limit abuse",
	}); banSciErr != nil {
		t.Fatalf("BanUser(SCIENTIST): %v", banSciErr)
	}
	unbanSci, err := h.RoleGovernanceService.UnbanUser(ctx, service.UnbanUserInput{
		Actor: adminActor, TargetUserID: sciID, LiftReason: "Verified institutional compliance",
	})
	if err != nil || unbanSci.User.Role != domain.RoleScientist {
		t.Fatalf("UnbanUser(SCIENTIST) = (%+v, %v)", unbanSci, err)
	}
}

func assertContainsSubject(t *testing.T, subjects []string, want string) {
	t.Helper()
	for _, s := range subjects {
		if s == want {
			return
		}
	}
	t.Fatalf("expected outbox subject %q in %v", want, subjects)
}
