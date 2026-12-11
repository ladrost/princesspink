// SPDX-License-Identifier: BSD-3-Clause

package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
	"github.com/ladrost/princesspink/services/user-admin/internal/testkit"
)

func seedMFAVerifiedAdmin(t *testing.T, h *testkit.Harness, email string) (service.Actor, []byte) {
	t.Helper()
	ctx := context.Background()
	adminID := h.SeedDirectUser(t, email, "StrongAdminPass!2026", "Platform Admin", domain.RoleSystemAdmin, domain.AccountStatusActive, false)
	loginOut, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:         email,
		Password:      "StrongAdminPass!2026",
		UserAgentHash: []byte("admin-agent"),
		IPPrefix:      "10.0.0.1",
	})
	if err != nil || loginOut.Tokens == nil {
		t.Fatalf("admin Login failed: (%+v, %v)", loginOut, err)
	}
	onboardingActor := service.Actor{
		UserID:    adminID,
		Role:      domain.RoleSystemAdmin,
		SessionID: loginOut.Tokens.SessionID,
	}
	totpSecret, confirmOut := h.EnrollAndConfirmTOTP(ctx, t, onboardingActor)
	sessionID := loginOut.Tokens.SessionID
	if confirmOut.UpgradedTokens != nil {
		sessionID = confirmOut.UpgradedTokens.SessionID
	}
	return service.Actor{
		UserID:      adminID,
		Role:        domain.RoleSystemAdmin,
		SessionID:   sessionID,
		MFAVerified: true,
	}, totpSecret
}

func TestEcoPolicyServiceRBACUpdatesPinsAndOutbox(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := testkit.NewHarness(t, "kid-eco-policy", nil)
	adminActor, _ := seedMFAVerifiedAdmin(t, h, "eco-admin@example.org")
	playerID := h.SeedDirectUser(t, "eco-player@example.org", "StrongPlayerPass!2026", "Eco Player", domain.RolePlayer, domain.AccountStatusActive, false)
	gmID := h.SeedDirectUser(t, "eco-gm@example.org", "StrongGmPass!2026", "Eco GM", domain.RoleGameMaster, domain.AccountStatusActive, false)
	sciID := h.SeedDirectUser(t, "eco-sci@example.org", "StrongSciPass!2026", "Eco Scientist", domain.RoleScientist, domain.AccountStatusActive, false)
	unverifiedAdminID := h.SeedDirectUser(t, "eco-admin-nomfa@example.org", "StrongAdminPass!2026", "No MFA Admin", domain.RoleSystemAdmin, domain.AccountStatusActive, false)

	// 1. Internal nil-actor reconciliation succeeds and falls back to default BALANCED profile.
	initOut, err := h.EcoPolicyService.GetEcoModePolicy(ctx, service.GetEcoModePolicyInput{})
	if err != nil {
		t.Fatalf("GetEcoModePolicy(internal) error: %v", err)
	}
	if initOut.Policy.Profile != domain.EcoModeProfileBalanced {
		t.Fatalf("default profile = %s, want BALANCED", initOut.Policy.Profile)
	}

	// 2. Non-admin actors and non-MFA SYSTEM_ADMIN must be rejected.
	for _, tc := range []struct {
		name  string
		actor service.Actor
	}{
		{name: "PLAYER", actor: service.Actor{UserID: playerID, Role: domain.RolePlayer, MFAVerified: true}},
		{name: "GAME_MASTER", actor: service.Actor{UserID: gmID, Role: domain.RoleGameMaster, MFAVerified: true}},
		{name: "SCIENTIST", actor: service.Actor{UserID: sciID, Role: domain.RoleScientist, MFAVerified: true}},
		{name: "unverified SYSTEM_ADMIN", actor: service.Actor{UserID: unverifiedAdminID, Role: domain.RoleSystemAdmin, MFAVerified: false}},
	} {
		a := tc.actor
		if _, getErr := h.EcoPolicyService.GetEcoModePolicy(ctx, service.GetEcoModePolicyInput{Actor: &a}); !errors.Is(getErr, domain.ErrPermissionDenied) {
			t.Fatalf("GetEcoModePolicy(%s) err = %v, want ErrPermissionDenied", tc.name, getErr)
		}
		if _, updErr := h.EcoPolicyService.UpdateEcoModePolicy(ctx, service.UpdateEcoModePolicyInput{
			Actor:     a,
			Profile:   domain.EcoModeProfileDeepEco,
			Rationale: "Unauthorized profile toggle attempt",
		}); !errors.Is(updErr, domain.ErrPermissionDenied) {
			t.Fatalf("UpdateEcoModePolicy(%s) err = %v, want ErrPermissionDenied", tc.name, updErr)
		}
	}

	// 3. MFA-verified SYSTEM_ADMIN updates profile to DEEP_ECO with bounded cooldown overrides.
	idle10m := 10 * time.Minute
	logout2m := 2 * time.Minute
	updOut, err := h.EcoPolicyService.UpdateEcoModePolicy(ctx, service.UpdateEcoModePolicyInput{
		Actor:   adminActor,
		Profile: domain.EcoModeProfileDeepEco,
		TierOverrides: []domain.EcoTierOverride{
			{Tier: domain.EcoTierStatistics, IdleCooldown: &idle10m, LogoutCooldown: &logout2m},
		},
		Rationale: "Nighttime node-pool savings schedule",
	})
	if err != nil {
		t.Fatalf("UpdateEcoModePolicy error: %v", err)
	}
	if updOut.Policy.Profile != domain.EcoModeProfileDeepEco || len(updOut.Policy.TierOverrides) != 1 {
		t.Fatalf("unexpected updated policy: %+v", updOut.Policy)
	}
	if !h.Store.HasAuditAction("ECO_POLICY_UPDATED") {
		t.Fatal("expected ECO_POLICY_UPDATED audit record")
	}

	// 4. PinTierAwake enforces [15m, 24h] auto-expiry bounds and forbids Tier 0 CORE.
	now := h.Now()
	if _, coreErr := h.EcoPolicyService.PinTierAwake(ctx, service.PinTierAwakeInput{
		Actor:         adminActor,
		Tier:          domain.EcoTierCore,
		PinAwakeUntil: now.Add(2 * time.Hour),
		Reason:        "Invalid Tier 0 pin",
	}); !errors.Is(coreErr, domain.ErrInvalidArgument) {
		t.Fatalf("PinTierAwake(CORE) err = %v, want ErrInvalidArgument", coreErr)
	}
	if _, shortErr := h.EcoPolicyService.PinTierAwake(ctx, service.PinTierAwakeInput{
		Actor:         adminActor,
		Tier:          domain.EcoTierStatistics,
		PinAwakeUntil: now.Add(14 * time.Minute),
		Reason:        "Too short pin duration",
	}); !errors.Is(shortErr, domain.ErrInvalidArgument) {
		t.Fatalf("PinTierAwake(14m) err = %v, want ErrInvalidArgument", shortErr)
	}
	if _, longErr := h.EcoPolicyService.PinTierAwake(ctx, service.PinTierAwakeInput{
		Actor:         adminActor,
		Tier:          domain.EcoTierStatistics,
		PinAwakeUntil: now.Add(25 * time.Hour),
		Reason:        "Exceeds 24h cap",
	}); !errors.Is(longErr, domain.ErrInvalidArgument) {
		t.Fatalf("PinTierAwake(25h) err = %v, want ErrInvalidArgument", longErr)
	}

	// Valid pin on STATISTICS preserves previously configured idle/logout cooldowns!
	pinUntil := now.Add(3 * time.Hour)
	pinOut, err := h.EcoPolicyService.PinTierAwake(ctx, service.PinTierAwakeInput{
		Actor:         adminActor,
		Tier:          domain.EcoTierStatistics,
		PinAwakeUntil: pinUntil,
		Reason:        "University cohort conference demo",
	})
	if err != nil {
		t.Fatalf("PinTierAwake(3h) error: %v", err)
	}
	if len(pinOut.Policy.TierOverrides) != 1 || pinOut.Policy.TierOverrides[0].PinAwakeUntil == nil ||
		!pinOut.Policy.TierOverrides[0].PinAwakeUntil.Equal(pinUntil) ||
		pinOut.Policy.TierOverrides[0].IdleCooldown == nil || *pinOut.Policy.TierOverrides[0].IdleCooldown != idle10m {
		t.Fatalf("PinTierAwake did not preserve cooldowns alongside pin: %+v", pinOut.Policy.TierOverrides)
	}

	// Verify OLD -> NEW audit state transition was captured on ECO_TIER_PINNED.
	foundPinnedAudit := false
	for _, a := range h.Store.Audits() {
		if a.Action == "ECO_TIER_PINNED" {
			foundPinnedAudit = true
			if a.OldState == nil || a.NewState == nil || a.OldState["pinned_tier_count"] != 0 || a.NewState["pinned_tier_count"] != 1 {
				t.Fatalf("unexpected ECO_TIER_PINNED old/new states: old=%+v new=%+v", a.OldState, a.NewState)
			}
		}
	}
	if !foundPinnedAudit {
		t.Fatal("missing ECO_TIER_PINNED audit entry")
	}

	// 5. UnpinTier clears pin while keeping idle/logout cooldowns intact and emits eco.config.updated.
	unpinOut, err := h.EcoPolicyService.UnpinTier(ctx, service.UnpinTierInput{
		Actor:  adminActor,
		Tier:   domain.EcoTierStatistics,
		Reason: "Conference completed early",
	})
	if err != nil {
		t.Fatalf("UnpinTier error: %v", err)
	}
	if len(unpinOut.Policy.TierOverrides) != 1 || unpinOut.Policy.TierOverrides[0].PinAwakeUntil != nil ||
		unpinOut.Policy.TierOverrides[0].IdleCooldown == nil {
		t.Fatalf("UnpinTier failed to clear pin while preserving cooldowns: %+v", unpinOut.Policy.TierOverrides)
	}

	// Verify eco.config.updated outbox payload unmarshals cleanly with updated policy.
	var ecoEventCount int
	for _, ev := range h.Store.OutboxEvents() {
		if ev.Subject != service.SubjectEcoConfigUpdated {
			continue
		}
		ecoEventCount++
		var env commonv1.EventEnvelope
		if unmErr := proto.Unmarshal(ev.Payload, &env); unmErr != nil {
			t.Fatalf("unmarshal EventEnvelope: %v", unmErr)
		}
		var payload useradminv1.EcoConfigUpdatedEvent
		if unmErr := env.GetPayload().UnmarshalTo(&payload); unmErr != nil {
			t.Fatalf("unmarshal EcoConfigUpdatedEvent: %v", unmErr)
		}
		if payload.GetPolicy().GetProfile() != commonv1.EcoModeProfile_ECO_MODE_PROFILE_DEEP_ECO {
			t.Fatalf("eco.config.updated profile = %v, want DEEP_ECO", payload.GetPolicy().GetProfile())
		}
	}
	if ecoEventCount != 3 {
		t.Fatalf("eco.config.updated event count = %d, want 3 (update + pin + unpin)", ecoEventCount)
	}
}

func TestEcoPolicyGetActiveRolePresenceAndPrewarming(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := testkit.NewHarness(t, "kid-eco-presence", func(cfg *svccfg.Config) {
		cfg.AuthPolicy.RequireScientistMFA = true
	})

	// 1. Active PLAYER session.
	h.SeedDirectUser(t, "pres-player@example.org", "StrongPass!2026", "Presence Player", domain.RolePlayer, domain.AccountStatusActive, false)
	if _, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:         "pres-player@example.org",
		Password:      "StrongPass!2026",
		UserAgentHash: []byte("ua-p"),
		IPPrefix:      "198.51.100.1",
	}); err != nil {
		t.Fatalf("player login: %v", err)
	}

	// 2. Active GAME_MASTER session + 1 ACTIVE Group.
	gmID := h.SeedDirectUser(t, "pres-gm@example.org", "StrongPass!2026", "Presence GM", domain.RoleGameMaster, domain.AccountStatusActive, false)
	gmLogin, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:         "pres-gm@example.org",
		Password:      "StrongPass!2026",
		UserAgentHash: []byte("ua-gm"),
		IPPrefix:      "198.51.100.2",
	})
	if err != nil || gmLogin.Tokens == nil {
		t.Fatalf("gm login: (%+v, %v)", gmLogin, err)
	}
	gmActor := service.Actor{UserID: gmID, Role: domain.RoleGameMaster, SessionID: gmLogin.Tokens.SessionID}
	startDate := domain.SimDate{Year: 1930, Month: 6, Day: 1}
	createdGrp, err := h.GroupService.CreateGroup(ctx, service.CreateGroupInput{
		Actor:        gmActor,
		Name:         "Eco Active Campaign",
		SimStartDate: &startDate,
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	if _, startErr := h.GroupService.StartGroup(ctx, service.StartGroupInput{
		Actor:        gmActor,
		GroupID:      createdGrp.Group.ID,
		SimStartDate: &startDate,
	}); startErr != nil {
		t.Fatalf("StartGroup: %v", startErr)
	}

	// 3. SCIENTIST with confirmed TOTP enters Login -> pauses at pre-MFA challenge (prewarming == 1, active == 0).
	sciID := h.SeedDirectUser(t, "pres-sci@example.org", "StrongPass!2026", "Presence Scientist", domain.RoleScientist, domain.AccountStatusActive, false)
	sciFirstLogin, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:         "pres-sci@example.org",
		Password:      "StrongPass!2026",
		UserAgentHash: []byte("ua-sci"),
		IPPrefix:      "198.51.100.3",
	})
	if err != nil || sciFirstLogin.Tokens == nil {
		t.Fatalf("scientist onboarding login: (%+v, %v)", sciFirstLogin, err)
	}
	_, sciConfirm := h.EnrollAndConfirmTOTP(ctx, t, service.Actor{UserID: sciID, Role: domain.RoleScientist, SessionID: sciFirstLogin.Tokens.SessionID})
	sciSessionID := sciFirstLogin.Tokens.SessionID
	if sciConfirm.UpgradedTokens != nil {
		sciSessionID = sciConfirm.UpgradedTokens.SessionID
	}
	// Log out the upgraded FULL session so active SCIENTIST count is 0, then trigger fresh MFA login.
	if _, outErr := h.AuthService.Logout(ctx, service.LogoutInput{
		Actor: service.Actor{UserID: sciID, Role: domain.RoleScientist, SessionID: sciSessionID},
	}); outErr != nil {
		t.Fatalf("scientist logout: %v", outErr)
	}
	sciMFALogin, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:         "pres-sci@example.org",
		Password:      "StrongPass!2026",
		UserAgentHash: []byte("ua-sci-2"),
		IPPrefix:      "198.51.100.3",
	})
	if err != nil || !sciMFALogin.MFARequired {
		t.Fatalf("expected scientist MFA prewarming login, got (%+v, %v)", sciMFALogin, err)
	}

	// Query GetActiveRolePresence and verify exact non-PII counts.
	presOut, err := h.EcoPolicyService.GetActiveRolePresence(ctx, service.GetActiveRolePresenceInput{})
	if err != nil {
		t.Fatalf("GetActiveRolePresence error: %v", err)
	}
	if presOut.ActiveGroupCount != 1 {
		t.Fatalf("ActiveGroupCount = %d, want 1", presOut.ActiveGroupCount)
	}

	byRole := make(map[domain.Role]domain.RolePresenceCount, len(presOut.RoleCounts))
	for _, rc := range presOut.RoleCounts {
		byRole[rc.Role] = rc
	}
	if byRole[domain.RolePlayer].ActiveSessionCount != 1 {
		t.Fatalf("PLAYER active = %d, want 1", byRole[domain.RolePlayer].ActiveSessionCount)
	}
	if byRole[domain.RoleGameMaster].ActiveSessionCount != 1 {
		t.Fatalf("GAME_MASTER active = %d, want 1", byRole[domain.RoleGameMaster].ActiveSessionCount)
	}
	if byRole[domain.RoleScientist].ActiveSessionCount != 0 || byRole[domain.RoleScientist].PrewarmingSessionCount != 1 {
		t.Fatalf("SCIENTIST presence = %+v, want active=0 prewarming=1", byRole[domain.RoleScientist])
	}
}
