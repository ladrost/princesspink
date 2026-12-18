// SPDX-License-Identifier: BSD-3-Clause

package domain_test

import (
	"errors"
	"math"
	"testing"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
)

func TestValidationAndEnumParsing(t *testing.T) {
	t.Parallel()

	if slug, err := domain.ValidateSlug(" World-Global-1 "); err != nil || slug != "world-global-1" {
		t.Fatalf("ValidateSlug failed: (%q, %v)", slug, err)
	}
	if _, err := domain.ValidateSlug("bad_slug!"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for bad slug, got %v", err)
	}

	if name, err := domain.ValidateDisplayName("  World Global 1 "); err != nil || name != "World Global 1" {
		t.Fatalf("ValidateDisplayName failed: (%q, %v)", name, err)
	}
	if _, err := domain.ValidateDisplayName("bad \x07 realm"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for control char, got %v", err)
	}
	if _, err := domain.ValidateDisplayName("Gore Realm"); !errors.Is(err, domain.ErrPolicyViolation) {
		t.Fatalf("expected ErrPolicyViolation, got %v", err)
	}

	if lang, err := domain.NormalizeLanguage(" DE-AT "); err != nil || lang != "de-at" {
		t.Fatalf("NormalizeLanguage failed: (%q, %v)", lang, err)
	}
	if _, err := domain.NormalizeLanguage("1"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for bad language, got %v", err)
	}

	if reg, err := domain.NormalizeRegion(" EU-Central "); err != nil || reg != "eu-central" {
		t.Fatalf("NormalizeRegion failed: (%q, %v)", reg, err)
	}
	if _, err := domain.NormalizeRegion("invalid region!"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for bad region, got %v", err)
	}

	if rat, err := domain.ValidateRationale("  Rolling kernel security patch "); err != nil || rat == "" {
		t.Fatalf("ValidateRationale failed: %v", err)
	}
	if _, err := domain.ValidateRationale("ok"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for short rationale, got %v", err)
	}
	if _, err := domain.ValidateRationale("nsfw reason"); !errors.Is(err, domain.ErrPolicyViolation) {
		t.Fatalf("expected ErrPolicyViolation for rationale, got %v", err)
	}

	if _, err := domain.ParseWorldServerCategory("general"); err != nil {
		t.Fatalf("ParseWorldServerCategory failed: %v", err)
	}
	if _, err := domain.ParseWorldServerCategory("combat"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for unknown category, got %v", err)
	}
	if _, err := domain.ParseWorldServerStatus("draining"); err != nil {
		t.Fatalf("ParseWorldServerStatus failed: %v", err)
	}
	if _, err := domain.ParsePopulationBand("high"); err != nil {
		t.Fatalf("ParsePopulationBand failed: %v", err)
	}
}

func TestPopulationBandAndOccupancyTransitions(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		occ  int32
		cap  int32
		want domain.PopulationBand
	}{
		{occ: -5, cap: 100, want: domain.PopulationBandLow},
		{occ: 39, cap: 100, want: domain.PopulationBandLow},
		{occ: 40, cap: 100, want: domain.PopulationBandMedium},
		{occ: 74, cap: 100, want: domain.PopulationBandMedium},
		{occ: 75, cap: 100, want: domain.PopulationBandHigh},
		{occ: 99, cap: 100, want: domain.PopulationBandHigh},
		{occ: 100, cap: 100, want: domain.PopulationBandFull},
		{occ: 150, cap: 100, want: domain.PopulationBandFull},
		{occ: 0, cap: 0, want: domain.PopulationBandFull},
	} {
		if got := domain.ComputePopulationBand(tc.occ, tc.cap); got != tc.want {
			t.Fatalf("ComputePopulationBand(%d, %d) = %s, want %s", tc.occ, tc.cap, got, tc.want)
		}
	}

	// Operator DRAINING/MAINTENANCE states must survive occupancy changes.
	st, band := domain.ComputeOccupancyTransition(domain.WorldServerStatusDraining, 10, 100)
	if st != domain.WorldServerStatusDraining || band != domain.PopulationBandLow {
		t.Fatalf("draining transition = (%s, %s), want (DRAINING, LOW)", st, band)
	}
	st, band = domain.ComputeOccupancyTransition(domain.WorldServerStatusMaintenance, 100, 100)
	if st != domain.WorldServerStatusMaintenance || band != domain.PopulationBandFull {
		t.Fatalf("maintenance transition = (%s, %s), want (MAINTENANCE, FULL)", st, band)
	}

	st, band = domain.ComputeOccupancyTransition(domain.WorldServerStatusOnline, 80, 100)
	if st != domain.WorldServerStatusHighLoad || band != domain.PopulationBandHigh {
		t.Fatalf("online->high transition = (%s, %s), want (HIGH_LOAD, HIGH)", st, band)
	}

	negOverride := int32(-1)
	if got := domain.ResolveNextOccupancy(10, &negOverride, -25); got != 0 {
		t.Fatalf("ResolveNextOccupancy negative clamp = %d, want 0", got)
	}
	absVal := int32(42)
	if got := domain.ResolveNextOccupancy(10, &absVal, 5); got != 42 {
		t.Fatalf("ResolveNextOccupancy absolute override = %d, want 42", got)
	}
	if got := domain.ResolveNextOccupancy(math.MaxInt32-1, nil, 10); got != math.MaxInt32 {
		t.Fatalf("ResolveNextOccupancy overflow clamp = %d, want MaxInt32", got)
	}
}

func TestSelectRecommendedWorldServer(t *testing.T) {
	t.Parallel()

	gen := domain.WorldServerCategoryGeneral
	rp := domain.WorldServerCategoryRoleplay

	candidates := []domain.WorldServer{
		{
			ID: uuid.MustNew(), Slug: "world-maint", Region: "global", Language: "en",
			Category: domain.WorldServerCategoryGeneral, Status: domain.WorldServerStatusMaintenance,
			MaxCapacity: 500, ActiveOccupancy: 0,
		},
		{
			ID: uuid.MustNew(), Slug: "world-drain", Region: "global", Language: "en",
			Category: domain.WorldServerCategoryGeneral, Status: domain.WorldServerStatusDraining,
			MaxCapacity: 500, ActiveOccupancy: 10,
		},
		{
			ID: uuid.MustNew(), Slug: "world-full", Region: "global", Language: "en",
			Category: domain.WorldServerCategoryGeneral, Status: domain.WorldServerStatusFull,
			MaxCapacity: 500, ActiveOccupancy: 500,
		},
		{
			ID: uuid.MustNew(), Slug: "world-global-1", Region: "global", Language: "en",
			Category: domain.WorldServerCategoryGeneral, Status: domain.WorldServerStatusHighLoad,
			MaxCapacity: 500, ActiveOccupancy: 400,
		},
		{
			ID: uuid.MustNew(), Slug: "world-global-2", Region: "global", Language: "en",
			Category: domain.WorldServerCategoryGeneral, Status: domain.WorldServerStatusOnline,
			MaxCapacity: 500, ActiveOccupancy: 50,
		},
		{
			ID: uuid.MustNew(), Slug: "world-rp-3", Region: "eu-central", Language: "de",
			Category: domain.WorldServerCategoryRoleplay, Status: domain.WorldServerStatusOnline,
			MaxCapacity: 400, ActiveOccupancy: 100,
		},
	}

	// Balanced pick among matching preference excludes MAINTENANCE/DRAINING/FULL and picks lower occupancy (world-global-2).
	chosen, reason, err := domain.SelectRecommendedWorldServer(candidates, domain.RecommendationPreference{
		Language: "en",
		Category: &gen,
	})
	if err != nil {
		t.Fatalf("SelectRecommendedWorldServer unexpected error: %v", err)
	}
	if chosen.Slug != "world-global-2" || reason != "preferred_language_category_balanced" {
		t.Fatalf("chosen = (%s, %s), want (world-global-2, preferred_language_category_balanced)", chosen.Slug, reason)
	}

	// Language match picks world-rp-3 for German roleplay.
	chosen, reason, err = domain.SelectRecommendedWorldServer(candidates, domain.RecommendationPreference{
		Language: "de",
		Category: &rp,
	})
	if err != nil {
		t.Fatalf("de rp recommendation failed: %v", err)
	}
	if chosen.Slug != "world-rp-3" || reason != "preferred_language_category_balanced" {
		t.Fatalf("de rp chosen = (%s, %s)", chosen.Slug, reason)
	}

	// Unmatched language falls back cleanly to least loaded server across all eligible realms.
	chosen, reason, err = domain.SelectRecommendedWorldServer(candidates, domain.RecommendationPreference{
		Language: "fr",
	})
	if err != nil {
		t.Fatalf("fallback recommendation failed: %v", err)
	}
	if chosen.Slug != "world-global-2" || reason != "fallback_least_loaded" {
		t.Fatalf("fallback chosen = (%s, %s)", chosen.Slug, reason)
	}

	// All servers ineligible returns ErrNoAvailableWorldServer.
	if _, _, noAvailErr := domain.SelectRecommendedWorldServer(candidates[:3], domain.RecommendationPreference{}); !errors.Is(noAvailErr, domain.ErrNoAvailableWorldServer) {
		t.Fatalf("expected ErrNoAvailableWorldServer when all unavailable, got %v", noAvailErr)
	}

	// Tie-break equal utilization ratio by larger spare capacity, then slug.
	tieCandidates := []domain.WorldServer{
		{Slug: "world-b", Region: "global", Language: "en", Category: domain.WorldServerCategoryGeneral, Status: domain.WorldServerStatusOnline, MaxCapacity: 100, ActiveOccupancy: 20},
		{Slug: "world-a", Region: "global", Language: "en", Category: domain.WorldServerCategoryGeneral, Status: domain.WorldServerStatusOnline, MaxCapacity: 500, ActiveOccupancy: 100},
		{Slug: "world-c", Region: "global", Language: "en", Category: domain.WorldServerCategoryGeneral, Status: domain.WorldServerStatusOnline, MaxCapacity: 500, ActiveOccupancy: 100},
	}
	chosen, reason, err = domain.SelectRecommendedWorldServer(tieCandidates, domain.RecommendationPreference{})
	if err != nil {
		t.Fatalf("tie-breaker recommendation failed: %v", err)
	}
	if chosen.Slug != "world-a" || reason != "least_loaded_balanced" {
		t.Fatalf("tie-breaker chosen = (%s, %s), want (world-a, least_loaded_balanced)", chosen.Slug, reason)
	}
}

func TestRoleAndOutboxEventValidation(t *testing.T) {
	t.Parallel()

	for _, r := range []domain.Role{domain.RolePlayer, domain.RoleGameMaster, domain.RoleSystemAdmin, domain.RoleScientist} {
		if !r.IsValid() || r.String() == "" {
			t.Fatalf("expected valid role %q", r)
		}
	}
	if domain.Role("UNKNOWN").IsValid() {
		t.Fatal("expected UNKNOWN role to be invalid")
	}

	validID := uuid.MustNew()
	if err := (domain.OutboxEvent{ID: validID, Subject: "chat.world_server.status_changed", Payload: []byte("x")}).Validate(); err != nil {
		t.Fatalf("valid OutboxEvent.Validate failed: %v", err)
	}
	for _, ev := range []domain.OutboxEvent{
		{Subject: "s", Payload: []byte("x")},
		{ID: validID, Subject: " ", Payload: []byte("x")},
		{ID: validID, Subject: "s"},
	} {
		if err := ev.Validate(); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("OutboxEvent(%+v).Validate() = %v, want ErrInvalidArgument", ev, err)
		}
	}
}
