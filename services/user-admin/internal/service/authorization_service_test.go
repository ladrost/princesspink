// SPDX-License-Identifier: BSD-3-Clause

package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
	"github.com/ladrost/princesspink/services/user-admin/internal/testkit"
)

func seedRoleActorWithMFA(
	t *testing.T,
	h *testkit.Harness,
	email string,
	role domain.Role,
	status domain.AccountStatus,
	mfaEnabled bool,
) uuid.UserID {
	t.Helper()
	ctx := context.Background()
	uid, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}
	now := h.Now()
	bidx := make([]byte, 48)
	copy(bidx, uid.String())
	if err := h.Store.CreateUser(ctx, nil, repository.StoredUser{
		ID:                 uid,
		EmailEnc:           []byte("enc:" + email),
		EmailBidx:          bidx,
		BidxKeyVersion:     1,
		DisplayNameEnc:     []byte("enc:Test User"),
		Role:               role,
		Status:             status,
		PasswordHashEnc:    []byte("ppenc1:test-hash"),
		MFAEnabled:         mfaEnabled,
		MustChangePassword: false,
		EmailVerifiedAt:    &now,
		CreatedAt:          now,
		UpdatedAt:          now,
	}); err != nil {
		t.Fatalf("CreateUser(%s): %v", email, err)
	}
	return uid
}

func seedMustChangeUser(
	t *testing.T,
	h *testkit.Harness,
	email string,
	role domain.Role,
) uuid.UserID {
	t.Helper()
	ctx := context.Background()
	uid, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}
	now := h.Now()
	bidx := make([]byte, 48)
	copy(bidx, uid.String())
	if err := h.Store.CreateUser(ctx, nil, repository.StoredUser{
		ID:                 uid,
		EmailEnc:           []byte("enc:" + email),
		EmailBidx:          bidx,
		BidxKeyVersion:     1,
		DisplayNameEnc:     []byte("enc:New Admin"),
		Role:               role,
		Status:             domain.AccountStatusActive,
		PasswordHashEnc:    []byte("ppenc1:test-hash"),
		MustChangePassword: true,
		EmailVerifiedAt:    &now,
		CreatedAt:          now,
		UpdatedAt:          now,
	}); err != nil {
		t.Fatalf("CreateUser(%s): %v", email, err)
	}
	return uid
}

func seedSessionForActor(
	t *testing.T,
	h *testkit.Harness,
	userID uuid.UserID,
	scope domain.SessionScope,
	mfaVerifiedAt *time.Time,
	expiresAt time.Time,
	revokedAt *time.Time,
) uuid.UUID {
	t.Helper()
	sessID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7 session: %v", err)
	}
	familyID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7 family: %v", err)
	}
	now := h.Now()
	hash := make([]byte, 48)
	copy(hash, sessID.String())
	if err := h.Store.CreateSession(context.Background(), nil, repository.StoredSession{
		ID:               sessID,
		UserID:           userID,
		TokenFamilyID:    familyID,
		RefreshTokenHash: hash,
		Scope:            scope,
		MFAVerifiedAt:    mfaVerifiedAt,
		LastPresenceAt:   now,
		ExpiresAt:        expiresAt,
		RevokedAt:        revokedAt,
		CreatedAt:        now,
	}); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	return sessID
}

func createSeededGroup(
	t *testing.T,
	h *testkit.Harness,
	gmUserID uuid.UserID,
	playerMemberID *uuid.UserID,
	status domain.GroupStatus,
) uuid.GroupID {
	t.Helper()
	ctx := context.Background()
	gid, err := uuid.NewGroupID()
	if err != nil {
		t.Fatalf("NewGroupID: %v", err)
	}
	now := h.Now()
	simStart := domain.SimDate{Year: 1920, Month: 1, Day: 1}
	if _, createErr := h.Store.CreateGroup(ctx, nil, domain.Group{
		ID:               gid,
		Name:             "Matrix Campaign",
		GameMasterID:     gmUserID,
		Status:           status,
		SimStartDate:     &simStart,
		SimulationConfig: domain.DefaultSimulationConfig(),
		CreatedAt:        now,
		UpdatedAt:        now,
	}); createErr != nil {
		t.Fatalf("CreateGroup: %v", createErr)
	}
	gmMemID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7 gm membership: %v", err)
	}
	if _, err := h.Store.CreateMembership(ctx, nil, domain.GroupMembership{
		ID:         gmMemID,
		GroupID:    gid,
		UserID:     gmUserID,
		MemberRole: domain.GroupMemberRoleGameMaster,
		JoinedAt:   now,
	}); err != nil {
		t.Fatalf("CreateMembership(GM): %v", err)
	}
	if playerMemberID != nil {
		pMemID, err := uuid.NewV7()
		if err != nil {
			t.Fatalf("NewV7 player membership: %v", err)
		}
		if _, err := h.Store.CreateMembership(ctx, nil, domain.GroupMembership{
			ID:         pMemID,
			GroupID:    gid,
			UserID:     *playerMemberID,
			MemberRole: domain.GroupMemberRolePlayer,
			JoinedAt:   now,
		}); err != nil {
			t.Fatalf("CreateMembership(PLAYER): %v", err)
		}
	}
	return gid
}

func mustNewCharacterID(t *testing.T) uuid.CharacterID {
	t.Helper()
	id, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID: %v", err)
	}
	return id
}

func TestAuthorizationServiceRoleByActionMatrix(t *testing.T) {
	t.Parallel()

	h := testkit.NewHarness(t, "", nil)
	ctx := context.Background()
	now := h.Now()

	playerID := seedRoleActorWithMFA(t, h, "player@example.org", domain.RolePlayer, domain.AccountStatusActive, true)
	gmID := seedRoleActorWithMFA(t, h, "gm@example.org", domain.RoleGameMaster, domain.AccountStatusActive, true)
	sysAdminID := seedRoleActorWithMFA(t, h, "sysadmin@example.org", domain.RoleSystemAdmin, domain.AccountStatusActive, true)
	scientistID := seedRoleActorWithMFA(t, h, "scientist@example.org", domain.RoleScientist, domain.AccountStatusActive, true)

	activeGroupID := createSeededGroup(t, h, gmID, &playerID, domain.GroupStatusActive)

	roleUsers := map[domain.Role]uuid.UserID{
		domain.RolePlayer:      playerID,
		domain.RoleGameMaster:  gmID,
		domain.RoleSystemAdmin: sysAdminID,
		domain.RoleScientist:   scientistID,
	}

	expectedAllowed := map[domain.AuthorizationAction]map[domain.Role]bool{
		domain.AuthActionWebsiteReadCustomPage: {
			domain.RolePlayer: true, domain.RoleGameMaster: true, domain.RoleSystemAdmin: true, domain.RoleScientist: true,
		},
		domain.AuthActionWebsiteAdminMutate: {
			domain.RolePlayer: false, domain.RoleGameMaster: false, domain.RoleSystemAdmin: true, domain.RoleScientist: false,
		},
		domain.AuthActionPortalViewWorlds: {
			domain.RolePlayer: true, domain.RoleGameMaster: true, domain.RoleSystemAdmin: false, domain.RoleScientist: false,
		},
		domain.AuthActionPortalViewStatistics: {
			domain.RolePlayer: true, domain.RoleGameMaster: true, domain.RoleSystemAdmin: false, domain.RoleScientist: true,
		},
		domain.AuthActionPortalViewAlmanacs: {
			domain.RolePlayer: true, domain.RoleGameMaster: true, domain.RoleSystemAdmin: false, domain.RoleScientist: false,
		},
		domain.AuthActionPortalViewStatus: {
			domain.RolePlayer: true, domain.RoleGameMaster: true, domain.RoleSystemAdmin: true, domain.RoleScientist: true,
		},
		domain.AuthActionStatsReadObservatory: {
			domain.RolePlayer: false, domain.RoleGameMaster: false, domain.RoleSystemAdmin: false, domain.RoleScientist: true,
		},
		domain.AuthActionStatsExportAggregate: {
			domain.RolePlayer: false, domain.RoleGameMaster: false, domain.RoleSystemAdmin: false, domain.RoleScientist: true,
		},
		domain.AuthActionSheetReadCharacter: {
			domain.RolePlayer: true, domain.RoleGameMaster: true, domain.RoleSystemAdmin: false, domain.RoleScientist: false,
		},
		domain.AuthActionLineageReadOwned: {
			domain.RolePlayer: true, domain.RoleGameMaster: true, domain.RoleSystemAdmin: false, domain.RoleScientist: false,
		},
		domain.AuthActionLineageReadGroup: {
			domain.RolePlayer: false, domain.RoleGameMaster: true, domain.RoleSystemAdmin: false, domain.RoleScientist: false,
		},
		domain.AuthActionCharacterTransferMutate: {
			domain.RolePlayer: true, domain.RoleGameMaster: true, domain.RoleSystemAdmin: false, domain.RoleScientist: false,
		},
		domain.AuthActionCharacterTransferRevert: {
			domain.RolePlayer: false, domain.RoleGameMaster: true, domain.RoleSystemAdmin: false, domain.RoleScientist: false,
		},
		domain.AuthActionProgressionAccess: {
			domain.RolePlayer: true, domain.RoleGameMaster: true, domain.RoleSystemAdmin: false, domain.RoleScientist: false,
		},
		domain.AuthActionGMCampaignManage: {
			domain.RolePlayer: false, domain.RoleGameMaster: true, domain.RoleSystemAdmin: false, domain.RoleScientist: false,
		},
		domain.AuthActionChatParticipate: {
			domain.RolePlayer: true, domain.RoleGameMaster: true, domain.RoleSystemAdmin: false, domain.RoleScientist: false,
		},
		domain.AuthActionChatModerateGroup: {
			domain.RolePlayer: false, domain.RoleGameMaster: true, domain.RoleSystemAdmin: false, domain.RoleScientist: false,
		},
		domain.AuthActionSysAdminExecuteAction: {
			domain.RolePlayer: false, domain.RoleGameMaster: false, domain.RoleSystemAdmin: true, domain.RoleScientist: false,
		},
		domain.AuthActionSysAdminExecuteHighImpact: {
			domain.RolePlayer: false, domain.RoleGameMaster: false, domain.RoleSystemAdmin: true, domain.RoleScientist: false,
		},
		domain.AuthActionSheetMutate: {
			domain.RolePlayer: true, domain.RoleGameMaster: true, domain.RoleSystemAdmin: false, domain.RoleScientist: false,
		},
		domain.AuthActionEcoStatusView: {
			domain.RolePlayer: true, domain.RoleGameMaster: true, domain.RoleSystemAdmin: true, domain.RoleScientist: true,
		},
		domain.AuthActionGMPromotionManage: {
			domain.RolePlayer: true, domain.RoleGameMaster: true, domain.RoleSystemAdmin: false, domain.RoleScientist: false,
		},
		domain.AuthActionAdminUsersManage: {
			domain.RolePlayer: false, domain.RoleGameMaster: false, domain.RoleSystemAdmin: true, domain.RoleScientist: false,
		},
		domain.AuthActionGdprSelfService: {
			domain.RolePlayer: true, domain.RoleGameMaster: true, domain.RoleSystemAdmin: true, domain.RoleScientist: true,
		},
		domain.AuthActionGdprAdminManage: {
			domain.RolePlayer: false, domain.RoleGameMaster: false, domain.RoleSystemAdmin: true, domain.RoleScientist: false,
		},
		domain.AuthActionStatsChangeRequestSubmit: {
			domain.RolePlayer: false, domain.RoleGameMaster: false, domain.RoleSystemAdmin: false, domain.RoleScientist: true,
		},
		domain.AuthActionStatsChangeRequestReview: {
			domain.RolePlayer: false, domain.RoleGameMaster: false, domain.RoleSystemAdmin: true, domain.RoleScientist: false,
		},
	}

	actions := domain.AllAuthorizationActions()
	if len(expectedAllowed) != len(actions) {
		t.Fatalf("matrix covers %d actions, want %d", len(expectedAllowed), len(actions))
	}

	roles := []domain.Role{
		domain.RolePlayer,
		domain.RoleGameMaster,
		domain.RoleSystemAdmin,
		domain.RoleScientist,
	}

	for _, action := range actions {
		for _, role := range roles {
			uid := roleUsers[role]
			want := expectedAllowed[action][role]
			t.Run(string(role)+"/"+string(action), func(t *testing.T) {
				var gid *uuid.GroupID
				if action.RequiresGroupID() {
					gid = &activeGroupID
				}
				mfaAt := now.Add(-30 * time.Second)
				out, err := h.AuthorizationService.AuthorizeAction(ctx, service.AuthorizeActionInput{
					Actor: service.Actor{
						UserID:        uid,
						MFAVerified:   true,
						MFAVerifiedAt: &mfaAt,
					},
					Action:  action,
					GroupID: gid,
				})
				if err != nil {
					t.Fatalf("AuthorizeAction(%s, %s) unexpected error: %v", role, action, err)
				}
				if out.Allowed != want {
					t.Fatalf("AuthorizeAction(%s, %s).Allowed = %t (denial=%q), want %t", role, action, out.Allowed, out.DenialCode, want)
				}
				if out.ResolvedRole != role {
					t.Fatalf("ResolvedRole = %s, want %s", out.ResolvedRole, role)
				}
				if !want && out.DenialCode == "" {
					t.Fatal("denied action must populate non-empty DenialCode")
				}
				if want && out.DenialCode != "" {
					t.Fatalf("allowed action must have empty DenialCode, got %q", out.DenialCode)
				}
			})
		}
	}
}

func TestAuthorizationServiceAccountStatusesAndSessionScopes(t *testing.T) {
	t.Parallel()

	h := testkit.NewHarness(t, "", nil)
	ctx := context.Background()
	now := h.Now()
	mfaAt := now.Add(-15 * time.Second)

	activeID := seedRoleActorWithMFA(t, h, "active@example.org", domain.RolePlayer, domain.AccountStatusActive, true)
	bannedID := seedRoleActorWithMFA(t, h, "banned@example.org", domain.RolePlayer, domain.AccountStatusBanned, false)
	deletedID := seedRoleActorWithMFA(t, h, "deleted@example.org", domain.RolePlayer, domain.AccountStatusDeleted, false)
	restrictedID := seedRoleActorWithMFA(t, h, "restricted@example.org", domain.RolePlayer, domain.AccountStatusRestricted, false)
	erasureID := seedRoleActorWithMFA(t, h, "erasure@example.org", domain.RolePlayer, domain.AccountStatusErasurePending, false)
	suspendedID := seedRoleActorWithMFA(t, h, "suspended@example.org", domain.RolePlayer, domain.AccountStatusSuspended, false)
	lockedID := seedRoleActorWithMFA(t, h, "locked@example.org", domain.RolePlayer, domain.AccountStatusLocked, false)
	pendingID := seedRoleActorWithMFA(t, h, "pending@example.org", domain.RolePlayer, domain.AccountStatusPendingVerification, false)
	mustChangeID := seedMustChangeUser(t, h, "onboard@example.org", domain.RoleSystemAdmin)
	unknownID, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}

	activeFullSess := seedSessionForActor(t, h, activeID, domain.SessionScopeFull, &mfaAt, now.Add(time.Hour), nil)
	activeOnboardingSess := seedSessionForActor(t, h, activeID, domain.SessionScopeBootstrapOnboardingOnly, nil, now.Add(time.Hour), nil)
	activePrivacySess := seedSessionForActor(t, h, activeID, domain.SessionScopePrivacyOnly, nil, now.Add(time.Hour), nil)
	revokedAt := now.Add(-time.Minute)
	revokedSess := seedSessionForActor(t, h, activeID, domain.SessionScopeFull, &mfaAt, now.Add(time.Hour), &revokedAt)
	expiredSess := seedSessionForActor(t, h, activeID, domain.SessionScopeFull, &mfaAt, now.Add(-time.Second), nil)

	restrictedPrivacySess := seedSessionForActor(t, h, restrictedID, domain.SessionScopePrivacyOnly, nil, now.Add(time.Hour), nil)
	restrictedFullSess := seedSessionForActor(t, h, restrictedID, domain.SessionScopeFull, nil, now.Add(time.Hour), nil)
	erasurePrivacySess := seedSessionForActor(t, h, erasureID, domain.SessionScopePrivacyOnly, nil, now.Add(time.Hour), nil)
	erasureFullSess := seedSessionForActor(t, h, erasureID, domain.SessionScopeFull, nil, now.Add(time.Hour), nil)

	gmID := seedRoleActorWithMFA(t, h, "sim-gm@example.org", domain.RoleGameMaster, domain.AccountStatusActive, true)
	activeGroupID := createSeededGroup(t, h, gmID, &activeID, domain.GroupStatusActive)
	maleID := mustNewCharacterID(t)
	femaleID := mustNewCharacterID(t)

	// 1. Account statuses x all 25 actions:
	// - BANNED, DELETED, SUSPENDED, LOCKED, PENDING_VERIFICATION, unknown user, onboarding, revoked, expired deny ALL 25 actions.
	// - RESTRICTED and ERASURE_PENDING (with PRIVACY_ONLY session) allow strictly GDPR_SELF_SERVICE and deny the other 24 actions.
	// - RESTRICTED and ERASURE_PENDING with FULL session deny even GDPR_SELF_SERVICE.
	statusCases := []struct {
		name             string
		actor            service.Actor
		onlySelfGDPR     bool
		wantDenialSubstr string
	}{
		{name: "BANNED", actor: service.Actor{UserID: bannedID}, wantDenialSubstr: "ACCOUNT_BANNED"},
		{name: "DELETED", actor: service.Actor{UserID: deletedID}, wantDenialSubstr: "ACCOUNT_DELETED"},
		{name: "SUSPENDED", actor: service.Actor{UserID: suspendedID}, wantDenialSubstr: "ACCOUNT_SUSPENDED"},
		{name: "LOCKED", actor: service.Actor{UserID: lockedID}, wantDenialSubstr: "ACCOUNT_LOCKED"},
		{name: "PENDING_VERIFICATION", actor: service.Actor{UserID: pendingID}, wantDenialSubstr: "ACCOUNT_PENDING_VERIFICATION"},
		{name: "UNKNOWN_USER", actor: service.Actor{UserID: unknownID}, wantDenialSubstr: "USER_NOT_FOUND"},
		{name: "MUST_CHANGE_PASSWORD", actor: service.Actor{UserID: mustChangeID}, wantDenialSubstr: "ONBOARDING_REQUIRED"},
		{name: "SESSION_BOOTSTRAP_ONBOARDING_ONLY", actor: service.Actor{UserID: activeID, SessionID: activeOnboardingSess}, wantDenialSubstr: "ONBOARDING_REQUIRED"},
		{name: "ACTOR_BOOTSTRAP_ONBOARDING_CLAIM", actor: service.Actor{UserID: activeID, SessionID: activeFullSess, BootstrapOnboardingOnly: true}, wantDenialSubstr: "ONBOARDING_REQUIRED"},
		{name: "SESSION_REVOKED", actor: service.Actor{UserID: activeID, SessionID: revokedSess}, wantDenialSubstr: "SESSION_REVOKED"},
		{name: "SESSION_EXPIRED", actor: service.Actor{UserID: activeID, SessionID: expiredSess}, wantDenialSubstr: "SESSION_EXPIRED"},
		{name: "SESSION_USER_MISMATCH", actor: service.Actor{UserID: gmID, SessionID: activeFullSess}, wantDenialSubstr: "SESSION_USER_MISMATCH"},
		{name: "RESTRICTED_WITH_FULL_SESSION", actor: service.Actor{UserID: restrictedID, SessionID: restrictedFullSess}, wantDenialSubstr: "PRIVACY_ONLY_SCOPE_REQUIRED"},
		{name: "ERASURE_PENDING_WITH_FULL_SESSION", actor: service.Actor{UserID: erasureID, SessionID: erasureFullSess}, wantDenialSubstr: "PRIVACY_ONLY_SCOPE_REQUIRED"},
		{name: "RESTRICTED_WITH_PRIVACY_ONLY", actor: service.Actor{UserID: restrictedID, SessionID: restrictedPrivacySess}, onlySelfGDPR: true, wantDenialSubstr: "ACCOUNT_RESTRICTED"},
		{name: "ERASURE_PENDING_WITH_PRIVACY_ONLY", actor: service.Actor{UserID: erasureID, SessionID: erasurePrivacySess}, onlySelfGDPR: true, wantDenialSubstr: "ACCOUNT_ERASURE_PENDING"},
		{name: "ACTIVE_WITH_PRIVACY_ONLY", actor: service.Actor{UserID: activeID, SessionID: activePrivacySess}, onlySelfGDPR: true, wantDenialSubstr: "PRIVACY_ONLY_SCOPE_CONFINED"},
	}

	for _, tc := range statusCases {
		for _, action := range domain.AllAuthorizationActions() {
			t.Run(tc.name+"/"+string(action), func(t *testing.T) {
				out, err := h.AuthorizationService.AuthorizeAction(ctx, service.AuthorizeActionInput{
					Actor:  tc.actor,
					Action: action,
				})
				if err != nil {
					t.Fatalf("AuthorizeAction unexpected error: %v", err)
				}
				wantAllow := tc.onlySelfGDPR && action == domain.AuthActionGdprSelfService
				if out.Allowed != wantAllow {
					t.Fatalf("Allowed = %t (denial=%q), want %t", out.Allowed, out.DenialCode, wantAllow)
				}
				if !wantAllow && out.DenialCode != tc.wantDenialSubstr {
					t.Fatalf("DenialCode = %q, want %q", out.DenialCode, tc.wantDenialSubstr)
				}
			})
		}

		// Also confirm every non-ACTIVE/restricted/onboarding state is denied for BOTH simulation scopes.
		for _, scope := range domain.AllSimulationScopes() {
			t.Run(tc.name+"/SIM/"+string(scope), func(t *testing.T) {
				var gid *uuid.GroupID
				if scope == domain.SimulationScopeGroup {
					gid = &activeGroupID
				}
				simOut, err := h.AuthorizationService.AuthorizeSimulationStart(ctx, service.AuthorizeSimulationStartInput{
					Actor:             tc.actor,
					Scope:             scope,
					GroupID:           gid,
					MaleCharacterID:   maleID,
					FemaleCharacterID: femaleID,
				})
				if err != nil {
					t.Fatalf("AuthorizeSimulationStart unexpected error: %v", err)
				}
				if simOut.Allowed {
					t.Fatalf("expected non-active/scoped state %s to be denied for simulation scope %s", tc.name, scope)
				}
			})
		}
	}
}

func TestAuthorizationServiceMFAAndStepUpEnforcement(t *testing.T) {
	t.Parallel()

	h := testkit.NewHarness(t, "", func(cfg *svccfg.Config) {
		cfg.AuthPolicy.RequireAdminMFA = true
		cfg.AuthPolicy.RequireGMMFA = true
		cfg.AuthPolicy.RequireScientistMFA = true
		cfg.AuthPolicy.MFAStepUpMaxAge = 5 * time.Minute
	})
	ctx := context.Background()
	now := h.Now()

	adminWithMFA := seedRoleActorWithMFA(t, h, "adm-mfa@example.org", domain.RoleSystemAdmin, domain.AccountStatusActive, true)
	adminNoMFA := seedRoleActorWithMFA(t, h, "adm-nomfa@example.org", domain.RoleSystemAdmin, domain.AccountStatusActive, false)
	gmNoMFA := seedRoleActorWithMFA(t, h, "gm-nomfa@example.org", domain.RoleGameMaster, domain.AccountStatusActive, false)
	sciNoMFA := seedRoleActorWithMFA(t, h, "sci-nomfa@example.org", domain.RoleScientist, domain.AccountStatusActive, false)
	playerMFA := seedRoleActorWithMFA(t, h, "pl-mfa@example.org", domain.RolePlayer, domain.AccountStatusActive, true)

	freshAt := now.Add(-120 * time.Second)
	boundaryAt := now.Add(-300 * time.Second)
	staleAt := now.Add(-301 * time.Second)
	futureAt := now.Add(30 * time.Second)

	sessNoMFA := seedSessionForActor(t, h, adminWithMFA, domain.SessionScopeFull, nil, now.Add(time.Hour), nil)
	sessFresh := seedSessionForActor(t, h, adminWithMFA, domain.SessionScopeFull, &freshAt, now.Add(time.Hour), nil)
	sessBoundary := seedSessionForActor(t, h, adminWithMFA, domain.SessionScopeFull, &boundaryAt, now.Add(time.Hour), nil)
	sessStale := seedSessionForActor(t, h, adminWithMFA, domain.SessionScopeFull, &staleAt, now.Add(time.Hour), nil)
	sessFuture := seedSessionForActor(t, h, adminWithMFA, domain.SessionScopeFull, &futureAt, now.Add(time.Hour), nil)

	groupID := createSeededGroup(t, h, gmNoMFA, &playerMFA, domain.GroupStatusActive)

	cases := []struct {
		name      string
		in        service.AuthorizeActionInput
		wantAllow bool
		wantCode  string
	}{
		{
			name:      "admin without MFA enrolled denied on SYSADMIN_EXECUTE_ACTION",
			in:        service.AuthorizeActionInput{Actor: service.Actor{UserID: adminNoMFA, MFAVerified: true}, Action: domain.AuthActionSysAdminExecuteAction},
			wantAllow: false,
			wantCode:  "MFA_ENROLLMENT_REQUIRED",
		},
		{
			name:      "admin session without MFA timestamp denied even if actor claim spoofed",
			in:        service.AuthorizeActionInput{Actor: service.Actor{UserID: adminWithMFA, SessionID: sessNoMFA, MFAVerified: true, MFAVerifiedAt: &freshAt}, Action: domain.AuthActionAdminUsersManage},
			wantAllow: false,
			wantCode:  "MFA_VERIFICATION_REQUIRED",
		},
		{
			name:      "admin Tier H allowed at 120s fresh step-up",
			in:        service.AuthorizeActionInput{Actor: service.Actor{UserID: adminWithMFA, SessionID: sessFresh}, Action: domain.AuthActionSysAdminExecuteHighImpact},
			wantAllow: true,
		},
		{
			name:      "admin Tier H allowed at exact 300s boundary",
			in:        service.AuthorizeActionInput{Actor: service.Actor{UserID: adminWithMFA, SessionID: sessBoundary}, Action: domain.AuthActionSysAdminExecuteHighImpact},
			wantAllow: true,
		},
		{
			name:      "admin Tier H denied at 301s even if caller passes 600s",
			in:        service.AuthorizeActionInput{Actor: service.Actor{UserID: adminWithMFA, SessionID: sessStale}, Action: domain.AuthActionSysAdminExecuteHighImpact, RequireFreshMFAStepUpSeconds: 600},
			wantAllow: false,
			wantCode:  "MFA_STEP_UP_REQUIRED",
		},
		{
			name:      "GDPR_ADMIN_MANAGE allowed at 120s step-up",
			in:        service.AuthorizeActionInput{Actor: service.Actor{UserID: adminWithMFA, SessionID: sessFresh}, Action: domain.AuthActionGdprAdminManage},
			wantAllow: true,
		},
		{
			name:      "GDPR_ADMIN_MANAGE denied at 301s stale step-up",
			in:        service.AuthorizeActionInput{Actor: service.Actor{UserID: adminWithMFA, SessionID: sessStale}, Action: domain.AuthActionGdprAdminManage},
			wantAllow: false,
			wantCode:  "MFA_STEP_UP_REQUIRED",
		},
		{
			name:      "future MFA timestamp rejected",
			in:        service.AuthorizeActionInput{Actor: service.Actor{UserID: adminWithMFA, SessionID: sessFuture}, Action: domain.AuthActionGdprAdminManage},
			wantAllow: false,
			wantCode:  "MFA_STEP_UP_REQUIRED",
		},
		{
			name:      "caller tighter 60s step-up rejects 120s session",
			in:        service.AuthorizeActionInput{Actor: service.Actor{UserID: adminWithMFA, SessionID: sessFresh}, Action: domain.AuthActionSysAdminExecuteHighImpact, RequireFreshMFAStepUpSeconds: 60},
			wantAllow: false,
			wantCode:  "MFA_STEP_UP_REQUIRED",
		},
		{
			name:      "explicit RequireMFA on PLAYER action enforces verification",
			in:        service.AuthorizeActionInput{Actor: service.Actor{UserID: playerMFA, MFAVerified: false}, Action: domain.AuthActionSheetMutate, RequireMFA: true},
			wantAllow: false,
			wantCode:  "MFA_VERIFICATION_REQUIRED",
		},
		{
			name:      "RequireGMMFA denies GM without MFA",
			in:        service.AuthorizeActionInput{Actor: service.Actor{UserID: gmNoMFA}, Action: domain.AuthActionGMCampaignManage, GroupID: &groupID},
			wantAllow: false,
			wantCode:  "MFA_ENROLLMENT_REQUIRED",
		},
		{
			name:      "RequireScientistMFA denies SCIENTIST without MFA",
			in:        service.AuthorizeActionInput{Actor: service.Actor{UserID: sciNoMFA}, Action: domain.AuthActionStatsReadObservatory},
			wantAllow: false,
			wantCode:  "MFA_ENROLLMENT_REQUIRED",
		},
		{
			name:      "STATS_CHANGE_REQUEST_SUBMIT denies SCIENTIST without MFA when RequireScientistMFA=true",
			in:        service.AuthorizeActionInput{Actor: service.Actor{UserID: sciNoMFA}, Action: domain.AuthActionStatsChangeRequestSubmit},
			wantAllow: false,
			wantCode:  "MFA_ENROLLMENT_REQUIRED",
		},
		{
			name:      "STATS_CHANGE_REQUEST_REVIEW allowed at 120s fresh step-up",
			in:        service.AuthorizeActionInput{Actor: service.Actor{UserID: adminWithMFA, SessionID: sessFresh}, Action: domain.AuthActionStatsChangeRequestReview},
			wantAllow: true,
		},
		{
			name:      "STATS_CHANGE_REQUEST_REVIEW denied at 301s stale step-up",
			in:        service.AuthorizeActionInput{Actor: service.Actor{UserID: adminWithMFA, SessionID: sessStale}, Action: domain.AuthActionStatsChangeRequestReview},
			wantAllow: false,
			wantCode:  "MFA_STEP_UP_REQUIRED",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := h.AuthorizationService.AuthorizeAction(ctx, tc.in)
			if err != nil {
				t.Fatalf("AuthorizeAction unexpected error: %v", err)
			}
			if out.Allowed != tc.wantAllow || out.DenialCode != tc.wantCode {
				t.Fatalf("got (allowed=%t, code=%q), want (allowed=%t, code=%q)", out.Allowed, out.DenialCode, tc.wantAllow, tc.wantCode)
			}
		})
	}
}

func TestAuthorizationServiceGroupScopesAndResolvedGroupStatus(t *testing.T) {
	t.Parallel()

	h := testkit.NewHarness(t, "", nil)
	ctx := context.Background()

	gmOwnerID := seedRoleActorWithMFA(t, h, "gm-owner@example.org", domain.RoleGameMaster, domain.AccountStatusActive, true)
	otherGMID := seedRoleActorWithMFA(t, h, "gm-other@example.org", domain.RoleGameMaster, domain.AccountStatusActive, true)
	memberPlayerID := seedRoleActorWithMFA(t, h, "member@example.org", domain.RolePlayer, domain.AccountStatusActive, false)
	outsiderPlayerID := seedRoleActorWithMFA(t, h, "outsider@example.org", domain.RolePlayer, domain.AccountStatusActive, false)
	revokedFormerGMID := seedRoleActorWithMFA(t, h, "revoked-gm@example.org", domain.RolePlayer, domain.AccountStatusActive, false)
	scientistID := seedRoleActorWithMFA(t, h, "sci@example.org", domain.RoleScientist, domain.AccountStatusActive, false)

	lobbyGroupID := createSeededGroup(t, h, gmOwnerID, &memberPlayerID, domain.GroupStatusLobby)
	activeGroupID := createSeededGroup(t, h, gmOwnerID, &memberPlayerID, domain.GroupStatusActive)
	pausedGroupID := createSeededGroup(t, h, gmOwnerID, &memberPlayerID, domain.GroupStatusPausedNoGM)
	archivedGroupID := createSeededGroup(t, h, gmOwnerID, &memberPlayerID, domain.GroupStatusArchived)
	revokedLobbyGroupID := createSeededGroup(t, h, revokedFormerGMID, &memberPlayerID, domain.GroupStatusLobby)
	missingGroupID, err := uuid.NewGroupID()
	if err != nil {
		t.Fatalf("NewGroupID: %v", err)
	}

	cases := []struct {
		name            string
		userID          uuid.UserID
		action          domain.AuthorizationAction
		groupID         *uuid.GroupID
		wantAllow       bool
		wantCode        string
		wantGroupStatus domain.GroupStatus
	}{
		{
			name:      "CHARACTER_TRANSFER_REVERT missing group_id",
			userID:    gmOwnerID,
			action:    domain.AuthActionCharacterTransferRevert,
			wantAllow: false,
			wantCode:  "GROUP_ID_REQUIRED",
		},
		{
			name:            "CHARACTER_TRANSFER_REVERT allowed in LOBBY",
			userID:          gmOwnerID,
			action:          domain.AuthActionCharacterTransferRevert,
			groupID:         &lobbyGroupID,
			wantAllow:       true,
			wantGroupStatus: domain.GroupStatusLobby,
		},
		{
			name:            "CHARACTER_TRANSFER_REVERT allowed in ACTIVE",
			userID:          gmOwnerID,
			action:          domain.AuthActionCharacterTransferRevert,
			groupID:         &activeGroupID,
			wantAllow:       true,
			wantGroupStatus: domain.GroupStatusActive,
		},
		{
			name:            "CHARACTER_TRANSFER_REVERT denied in ARCHIVED with GROUP_STATUS_ARCHIVED",
			userID:          gmOwnerID,
			action:          domain.AuthActionCharacterTransferRevert,
			groupID:         &archivedGroupID,
			wantAllow:       false,
			wantCode:        "GROUP_ARCHIVED",
			wantGroupStatus: domain.GroupStatusArchived,
		},
		{
			name:            "CHARACTER_TRANSFER_REVERT denied in PAUSED_NO_GM",
			userID:          gmOwnerID,
			action:          domain.AuthActionCharacterTransferRevert,
			groupID:         &pausedGroupID,
			wantAllow:       false,
			wantCode:        "GROUP_PAUSED_NO_GM",
			wantGroupStatus: domain.GroupStatusPausedNoGM,
		},
		{
			name:            "CHARACTER_TRANSFER_REVERT denied for non-managing GM",
			userID:          otherGMID,
			action:          domain.AuthActionCharacterTransferRevert,
			groupID:         &activeGroupID,
			wantAllow:       false,
			wantCode:        "NOT_MANAGING_GM",
			wantGroupStatus: domain.GroupStatusActive,
		},
		{
			name:            "LINEAGE_READ_GROUP allowed in ARCHIVED for managing GM",
			userID:          gmOwnerID,
			action:          domain.AuthActionLineageReadGroup,
			groupID:         &archivedGroupID,
			wantAllow:       true,
			wantGroupStatus: domain.GroupStatusArchived,
		},
		{
			name:      "CHAT_MODERATE_GROUP requires group_id",
			userID:    gmOwnerID,
			action:    domain.AuthActionChatModerateGroup,
			wantAllow: false,
			wantCode:  "GROUP_ID_REQUIRED",
		},
		{
			name:            "CHAT_MODERATE_GROUP denied in ARCHIVED",
			userID:          gmOwnerID,
			action:          domain.AuthActionChatModerateGroup,
			groupID:         &archivedGroupID,
			wantAllow:       false,
			wantCode:        "GROUP_ARCHIVED",
			wantGroupStatus: domain.GroupStatusArchived,
		},
		{
			name:      "GM_CAMPAIGN_MANAGE allowed without group_id for dashboard",
			userID:    gmOwnerID,
			action:    domain.AuthActionGMCampaignManage,
			wantAllow: true,
		},
		{
			name:            "CHARACTER_TRANSFER_MUTATE allows non-member in ACTIVE IN_GROUP",
			userID:          outsiderPlayerID,
			action:          domain.AuthActionCharacterTransferMutate,
			groupID:         &activeGroupID,
			wantAllow:       true,
			wantGroupStatus: domain.GroupStatusActive,
		},
		{
			name:            "CHARACTER_TRANSFER_MUTATE denies ARCHIVED IN_GROUP",
			userID:          memberPlayerID,
			action:          domain.AuthActionCharacterTransferMutate,
			groupID:         &archivedGroupID,
			wantAllow:       false,
			wantCode:        "GROUP_ARCHIVED",
			wantGroupStatus: domain.GroupStatusArchived,
		},
		{
			name:            "SHEET_READ_CHARACTER allows member in ARCHIVED",
			userID:          memberPlayerID,
			action:          domain.AuthActionSheetReadCharacter,
			groupID:         &archivedGroupID,
			wantAllow:       true,
			wantGroupStatus: domain.GroupStatusArchived,
		},
		{
			name:            "SHEET_READ_CHARACTER denies non-member",
			userID:          outsiderPlayerID,
			action:          domain.AuthActionSheetReadCharacter,
			groupID:         &activeGroupID,
			wantAllow:       false,
			wantCode:        "NOT_GROUP_MEMBER",
			wantGroupStatus: domain.GroupStatusActive,
		},
		{
			name:            "SHEET_READ_CHARACTER denies revoked former GM in LOBBY",
			userID:          revokedFormerGMID,
			action:          domain.AuthActionSheetReadCharacter,
			groupID:         &revokedLobbyGroupID,
			wantAllow:       false,
			wantCode:        "NOT_GROUP_MEMBER",
			wantGroupStatus: domain.GroupStatusLobby,
		},
		{
			name:            "SHEET_MUTATE denies ARCHIVED even for member",
			userID:          memberPlayerID,
			action:          domain.AuthActionSheetMutate,
			groupID:         &archivedGroupID,
			wantAllow:       false,
			wantCode:        "GROUP_ARCHIVED",
			wantGroupStatus: domain.GroupStatusArchived,
		},
		{
			name:      "SCIENTIST cannot probe group status via PORTAL_VIEW_STATUS",
			userID:    scientistID,
			action:    domain.AuthActionPortalViewStatus,
			groupID:   &activeGroupID,
			wantAllow: false,
			wantCode:  "NON_GAMEPLAY_ROLE_GROUP_FORBIDDEN",
		},
		{
			name:      "missing Group returns GROUP_NOT_FOUND",
			userID:    gmOwnerID,
			action:    domain.AuthActionGMCampaignManage,
			groupID:   &missingGroupID,
			wantAllow: false,
			wantCode:  "GROUP_NOT_FOUND",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := h.AuthorizationService.AuthorizeAction(ctx, service.AuthorizeActionInput{
				Actor:   service.Actor{UserID: tc.userID, MFAVerified: true},
				Action:  tc.action,
				GroupID: tc.groupID,
			})
			if err != nil {
				t.Fatalf("AuthorizeAction error: %v", err)
			}
			if out.Allowed != tc.wantAllow || out.DenialCode != tc.wantCode || out.ResolvedGroupStatus != tc.wantGroupStatus {
				t.Fatalf("got (allowed=%t, code=%q, grpStatus=%q), want (allowed=%t, code=%q, grpStatus=%q)",
					out.Allowed, out.DenialCode, out.ResolvedGroupStatus, tc.wantAllow, tc.wantCode, tc.wantGroupStatus)
			}
		})
	}
}

func TestAuthorizationServiceAuthorizeSimulationStartMatrix(t *testing.T) {
	t.Parallel()

	h := testkit.NewHarness(t, "", nil)
	ctx := context.Background()

	playerID := seedRoleActorWithMFA(t, h, "sim-player@example.org", domain.RolePlayer, domain.AccountStatusActive, false)
	gmID := seedRoleActorWithMFA(t, h, "sim-gm@example.org", domain.RoleGameMaster, domain.AccountStatusActive, true)
	otherGMID := seedRoleActorWithMFA(t, h, "sim-other-gm@example.org", domain.RoleGameMaster, domain.AccountStatusActive, true)
	sysAdminID := seedRoleActorWithMFA(t, h, "sim-admin@example.org", domain.RoleSystemAdmin, domain.AccountStatusActive, true)
	scientistID := seedRoleActorWithMFA(t, h, "sim-sci@example.org", domain.RoleScientist, domain.AccountStatusActive, false)

	lobbyGroupID := createSeededGroup(t, h, gmID, &playerID, domain.GroupStatusLobby)
	activeGroupID := createSeededGroup(t, h, gmID, &playerID, domain.GroupStatusActive)
	pausedGroupID := createSeededGroup(t, h, gmID, &playerID, domain.GroupStatusPausedNoGM)
	archivedGroupID := createSeededGroup(t, h, gmID, &playerID, domain.GroupStatusArchived)

	maleID := mustNewCharacterID(t)
	femaleID := mustNewCharacterID(t)

	// Structural validation errors (mapped to InvalidArgument / Unauthenticated).
	structuralCases := []struct {
		name    string
		in      service.AuthorizeSimulationStartInput
		wantErr error
	}{
		{
			name: "missing actor user_id",
			in: service.AuthorizeSimulationStartInput{
				Scope: domain.SimulationScopePlayerStandalone, MaleCharacterID: maleID, FemaleCharacterID: femaleID,
			},
			wantErr: domain.ErrUnauthenticated,
		},
		{
			name: "invalid scope",
			in: service.AuthorizeSimulationStartInput{
				Actor: service.Actor{UserID: playerID}, Scope: "BAD", MaleCharacterID: maleID, FemaleCharacterID: femaleID,
			},
			wantErr: domain.ErrInvalidArgument,
		},
		{
			name: "nil male character id",
			in: service.AuthorizeSimulationStartInput{
				Actor: service.Actor{UserID: playerID}, Scope: domain.SimulationScopePlayerStandalone, FemaleCharacterID: femaleID,
			},
			wantErr: domain.ErrInvalidArgument,
		},
		{
			name: "nil female character id",
			in: service.AuthorizeSimulationStartInput{
				Actor: service.Actor{UserID: playerID}, Scope: domain.SimulationScopePlayerStandalone, MaleCharacterID: maleID,
			},
			wantErr: domain.ErrInvalidArgument,
		},
		{
			name: "identical male and female character ids rejected",
			in: service.AuthorizeSimulationStartInput{
				Actor: service.Actor{UserID: playerID}, Scope: domain.SimulationScopePlayerStandalone, MaleCharacterID: maleID, FemaleCharacterID: maleID,
			},
			wantErr: domain.ErrInvalidArgument,
		},
		{
			name: "GROUP scope missing group_id",
			in: service.AuthorizeSimulationStartInput{
				Actor: service.Actor{UserID: gmID}, Scope: domain.SimulationScopeGroup, MaleCharacterID: maleID, FemaleCharacterID: femaleID,
			},
			wantErr: domain.ErrInvalidArgument,
		},
		{
			name: "PLAYER_STANDALONE forbids group_id",
			in: service.AuthorizeSimulationStartInput{
				Actor: service.Actor{UserID: playerID}, Scope: domain.SimulationScopePlayerStandalone, GroupID: &activeGroupID, MaleCharacterID: maleID, FemaleCharacterID: femaleID,
			},
			wantErr: domain.ErrInvalidArgument,
		},
	}

	for _, tc := range structuralCases {
		t.Run("structural/"+tc.name, func(t *testing.T) {
			if _, err := h.AuthorizationService.AuthorizeSimulationStart(ctx, tc.in); !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}

	// Authorization matrix across roles and Group states.
	matrixCases := []struct {
		name      string
		in        service.AuthorizeSimulationStartInput
		wantAllow bool
		wantCode  string
	}{
		{
			name: "GROUP allowed for managing GM in ACTIVE Group",
			in: service.AuthorizeSimulationStartInput{
				Actor: service.Actor{UserID: gmID}, Scope: domain.SimulationScopeGroup, GroupID: &activeGroupID, MaleCharacterID: maleID, FemaleCharacterID: femaleID,
			},
			wantAllow: true,
		},
		{
			name: "GROUP denied for PLAYER",
			in: service.AuthorizeSimulationStartInput{
				Actor: service.Actor{UserID: playerID}, Scope: domain.SimulationScopeGroup, GroupID: &activeGroupID, MaleCharacterID: maleID, FemaleCharacterID: femaleID,
			},
			wantAllow: false, wantCode: "PLAYER_GROUP_SIMULATION_FORBIDDEN",
		},
		{
			name: "GROUP denied for other GM",
			in: service.AuthorizeSimulationStartInput{
				Actor: service.Actor{UserID: otherGMID}, Scope: domain.SimulationScopeGroup, GroupID: &activeGroupID, MaleCharacterID: maleID, FemaleCharacterID: femaleID,
			},
			wantAllow: false, wantCode: "NOT_MANAGING_GM",
		},
		{
			name: "GROUP denied in LOBBY",
			in: service.AuthorizeSimulationStartInput{
				Actor: service.Actor{UserID: gmID}, Scope: domain.SimulationScopeGroup, GroupID: &lobbyGroupID, MaleCharacterID: maleID, FemaleCharacterID: femaleID,
			},
			wantAllow: false, wantCode: "GROUP_NOT_STARTED",
		},
		{
			name: "GROUP denied in PAUSED_NO_GM",
			in: service.AuthorizeSimulationStartInput{
				Actor: service.Actor{UserID: gmID}, Scope: domain.SimulationScopeGroup, GroupID: &pausedGroupID, MaleCharacterID: maleID, FemaleCharacterID: femaleID,
			},
			wantAllow: false, wantCode: "GROUP_PAUSED_NO_GM",
		},
		{
			name: "GROUP denied in ARCHIVED",
			in: service.AuthorizeSimulationStartInput{
				Actor: service.Actor{UserID: gmID}, Scope: domain.SimulationScopeGroup, GroupID: &archivedGroupID, MaleCharacterID: maleID, FemaleCharacterID: femaleID,
			},
			wantAllow: false, wantCode: "GROUP_ARCHIVED",
		},
		{
			name: "GROUP denied for SCIENTIST",
			in: service.AuthorizeSimulationStartInput{
				Actor: service.Actor{UserID: scientistID}, Scope: domain.SimulationScopeGroup, GroupID: &activeGroupID, MaleCharacterID: maleID, FemaleCharacterID: femaleID,
			},
			wantAllow: false, wantCode: "SCIENTIST_SIMULATION_FORBIDDEN",
		},
		{
			name: "GROUP denied for SYSTEM_ADMIN",
			in: service.AuthorizeSimulationStartInput{
				Actor: service.Actor{UserID: sysAdminID}, Scope: domain.SimulationScopeGroup, GroupID: &activeGroupID, MaleCharacterID: maleID, FemaleCharacterID: femaleID,
			},
			wantAllow: false, wantCode: "SYSTEM_ADMIN_EXCLUSIVE_NO_GAMEPLAY",
		},
		{
			name: "PLAYER_STANDALONE allowed for PLAYER",
			in: service.AuthorizeSimulationStartInput{
				Actor: service.Actor{UserID: playerID}, Scope: domain.SimulationScopePlayerStandalone, MaleCharacterID: maleID, FemaleCharacterID: femaleID,
			},
			wantAllow: true,
		},
		{
			name: "PLAYER_STANDALONE allowed for GAME_MASTER personal roster",
			in: service.AuthorizeSimulationStartInput{
				Actor: service.Actor{UserID: gmID}, Scope: domain.SimulationScopePlayerStandalone, MaleCharacterID: maleID, FemaleCharacterID: femaleID,
			},
			wantAllow: true,
		},
		{
			name: "PLAYER_STANDALONE denied for SCIENTIST",
			in: service.AuthorizeSimulationStartInput{
				Actor: service.Actor{UserID: scientistID}, Scope: domain.SimulationScopePlayerStandalone, MaleCharacterID: maleID, FemaleCharacterID: femaleID,
			},
			wantAllow: false, wantCode: "SCIENTIST_SIMULATION_FORBIDDEN",
		},
		{
			name: "PLAYER_STANDALONE denied for SYSTEM_ADMIN",
			in: service.AuthorizeSimulationStartInput{
				Actor: service.Actor{UserID: sysAdminID}, Scope: domain.SimulationScopePlayerStandalone, MaleCharacterID: maleID, FemaleCharacterID: femaleID,
			},
			wantAllow: false, wantCode: "SYSTEM_ADMIN_EXCLUSIVE_NO_GAMEPLAY",
		},
	}

	for _, tc := range matrixCases {
		t.Run("matrix/"+tc.name, func(t *testing.T) {
			out, err := h.AuthorizationService.AuthorizeSimulationStart(ctx, tc.in)
			if err != nil {
				t.Fatalf("AuthorizeSimulationStart error: %v", err)
			}
			if out.Allowed != tc.wantAllow || out.DenialCode != tc.wantCode {
				t.Fatalf("got (allowed=%t, code=%q), want (allowed=%t, code=%q)", out.Allowed, out.DenialCode, tc.wantAllow, tc.wantCode)
			}
		})
	}
}
