// SPDX-License-Identifier: BSD-3-Clause

package domain_test

import (
	"errors"
	"testing"

	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

func TestAuthorizationActionCatalogAndClassifiers(t *testing.T) {
	t.Parallel()

	actions := domain.AllAuthorizationActions()
	if len(actions) != 27 {
		t.Fatalf("AllAuthorizationActions() len = %d, want 27", len(actions))
	}

	seen := make(map[domain.AuthorizationAction]struct{}, len(actions))
	for _, a := range actions {
		if !a.IsValid() {
			t.Fatalf("action %q reported invalid", a)
		}
		if _, dup := seen[a]; dup {
			t.Fatalf("duplicate action %q in AllAuthorizationActions()", a)
		}
		seen[a] = struct{}{}

		parsed, err := domain.ParseAuthorizationAction("  " + a.String() + " ")
		if err != nil || parsed != a {
			t.Fatalf("ParseAuthorizationAction(%q) = (%q, %v), want %q", a, parsed, err, a)
		}
		if a.PermitsPrivacyOnlyScope() != (a == domain.AuthActionGdprSelfService) {
			t.Fatalf("PermitsPrivacyOnlyScope(%q) mismatch", a)
		}
		wantFresh := a == domain.AuthActionSysAdminExecuteHighImpact ||
			a == domain.AuthActionGdprAdminManage ||
			a == domain.AuthActionStatsChangeRequestReview
		if a.RequiresFreshMFAStepUp() != wantFresh {
			t.Fatalf("RequiresFreshMFAStepUp(%q) = %t, want %t", a, a.RequiresFreshMFAStepUp(), wantFresh)
		}
	}

	if !domain.AuthActionStatsChangeRequestSubmit.RequiresScientistMFA() {
		t.Fatal("STATS_CHANGE_REQUEST_SUBMIT must require SCIENTIST MFA when REQUIRE_SCIENTIST_MFA is enabled")
	}
	if !domain.AuthActionStatsChangeRequestReview.RequiresAdminMFA() {
		t.Fatal("STATS_CHANGE_REQUEST_REVIEW must require SYSTEM_ADMIN MFA")
	}

	if domain.AuthorizationAction("UNKNOWN").IsValid() {
		t.Fatal("expected UNKNOWN AuthorizationAction to be invalid")
	}
	if _, err := domain.ParseAuthorizationAction("UNKNOWN"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("ParseAuthorizationAction(UNKNOWN) err = %v, want ErrInvalidArgument", err)
	}
}

func TestSimulationScopeParsingAndValidation(t *testing.T) {
	t.Parallel()

	scopes := domain.AllSimulationScopes()
	if len(scopes) != 2 {
		t.Fatalf("AllSimulationScopes() len = %d, want 2", len(scopes))
	}
	for _, s := range scopes {
		if !s.IsValid() {
			t.Fatalf("scope %q reported invalid", s)
		}
		parsed, err := domain.ParseSimulationScope(" " + s.String() + " ")
		if err != nil || parsed != s {
			t.Fatalf("ParseSimulationScope(%q) = (%q, %v), want %q", s, parsed, err, s)
		}
	}

	if domain.SimulationScope("INVALID").IsValid() {
		t.Fatal("expected INVALID SimulationScope to be invalid")
	}
	if _, err := domain.ParseSimulationScope("INVALID"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("ParseSimulationScope(INVALID) err = %v, want ErrInvalidArgument", err)
	}
}
