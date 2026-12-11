// SPDX-License-Identifier: BSD-3-Clause

package domain_test

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

func TestSimDateValidationAndParsing(t *testing.T) {
	t.Parallel()

	validCases := []struct {
		raw      string
		wantYear int
		wantMon  int
		wantDay  int
		wantISO  string
	}{
		{raw: "01/01/1920", wantYear: 1920, wantMon: 1, wantDay: 1, wantISO: "1920-01-01"},
		{raw: "29/02/2024", wantYear: 2024, wantMon: 2, wantDay: 29, wantISO: "2024-02-29"},
		{raw: "31/12/9999", wantYear: 9999, wantMon: 12, wantDay: 31, wantISO: "9999-12-31"},
		{raw: "01/01/0001", wantYear: 1, wantMon: 1, wantDay: 1, wantISO: "0001-01-01"},
	}
	for _, tc := range validCases {
		got, err := domain.ParseSimDateDDMMYYYY(tc.raw)
		if err != nil {
			t.Fatalf("ParseSimDateDDMMYYYY(%q) unexpected error: %v", tc.raw, err)
		}
		if got.Year != tc.wantYear || got.Month != tc.wantMon || got.Day != tc.wantDay {
			t.Fatalf("ParseSimDateDDMMYYYY(%q) = %+v, want %d-%d-%d", tc.raw, got, tc.wantYear, tc.wantMon, tc.wantDay)
		}
		if got.FormatDDMMYYYY() != tc.raw {
			t.Fatalf("FormatDDMMYYYY() = %q, want %q", got.FormatDDMMYYYY(), tc.raw)
		}
		if got.FormatISO() != tc.wantISO {
			t.Fatalf("FormatISO() = %q, want %q", got.FormatISO(), tc.wantISO)
		}
		roundTrip := domain.SimDateFromTime(got.TimeUTC())
		if roundTrip != got {
			t.Fatalf("SimDateFromTime(TimeUTC()) = %+v, want %+v", roundTrip, got)
		}
	}

	invalidRaw := []string{
		"",
		"1920-01-01",
		"1/1/1920",
		"29/02/1921", // non-leap year
		"31/04/1920", // April has 30 days
		"32/01/1920",
		"00/01/1920",
		"01/13/1920",
		"01/00/1920",
		"01/01/0000",
		"aa/01/1920",
	}
	for _, raw := range invalidRaw {
		if _, err := domain.ParseSimDateDDMMYYYY(raw); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("ParseSimDateDDMMYYYY(%q) err = %v, want ErrInvalidArgument", raw, err)
		}
	}

	invalidStructs := []domain.SimDate{
		{Year: 0, Month: 1, Day: 1},
		{Year: 10000, Month: 1, Day: 1},
		{Year: 1920, Month: 2, Day: 30},
		{Year: 1920, Month: 0, Day: 10},
	}
	for _, d := range invalidStructs {
		if err := d.Validate(); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("SimDate(%+v).Validate() err = %v, want ErrInvalidArgument", d, err)
		}
	}
}

func TestValidateGroupName(t *testing.T) {
	t.Parallel()

	got, err := domain.ValidateGroupName("  Emerald Valley Chronicle  ")
	if err != nil {
		t.Fatalf("ValidateGroupName valid error: %v", err)
	}
	if got != "Emerald Valley Chronicle" {
		t.Fatalf("ValidateGroupName trimmed = %q", got)
	}

	invalidNames := []string{
		"",
		"ab",
		strings.Repeat("a", domain.MaxGroupNameLength+1),
		"Bad\nNewline",
		"House <script>alert</script>",
		"Gore Arena",
		"Nude Dynasty",
		string([]byte{0xff, 0xfe, 0xfd}),
	}
	for _, raw := range invalidNames {
		if _, err := domain.ValidateGroupName(raw); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("ValidateGroupName(%q) err = %v, want ErrInvalidArgument", raw, err)
		}
	}
}

func TestSimulationConfigDefaultsAndOverrides(t *testing.T) {
	t.Parallel()

	def := domain.DefaultSimulationConfig()
	if err := def.Validate(); err != nil {
		t.Fatalf("DefaultSimulationConfig().Validate() error: %v", err)
	}
	if def.TickRateSimYearsPer24h != 1.0 {
		t.Fatalf("default tick rate = %v, want 1.0", def.TickRateSimYearsPer24h)
	}
	if !def.PrenatalLoss.Enabled {
		t.Fatal("default prenatal_loss.enabled must be true")
	}
	if def.DiscoveryMode != domain.DiscoveryModeRealisticFog {
		t.Fatalf("default discovery_mode = %q, want REALISTIC_FOG", def.DiscoveryMode)
	}
	if def.CommunityVisibility {
		t.Fatal("default community_visibility must be false (privacy by default)")
	}

	merged, err := domain.MergeAndValidateSimulationConfig(def, map[string]any{
		"tick_rate_sim_years_per_24h": 2.5,
		"discovery_mode":              "clinical_transparent",
		"community_visibility":        true,
		"prenatal_loss": map[string]any{
			"enabled":            false,
			"prenatal_care_tier": "advanced",
			"risk_multiplier":    1.25,
		},
		"gm_private_notes": "Focus on three founding alpine families.",
	})
	if err != nil {
		t.Fatalf("MergeAndValidateSimulationConfig valid override error: %v", err)
	}
	if merged.TickRateSimYearsPer24h != 2.5 ||
		merged.DiscoveryMode != domain.DiscoveryModeClinicalTransparent ||
		!merged.CommunityVisibility ||
		merged.PrenatalLoss.Enabled ||
		merged.PrenatalLoss.PrenatalCareTier != domain.PrenatalCareTierAdvanced ||
		merged.PrenatalLoss.RiskMultiplier != 1.25 ||
		merged.GMPrivateNotes != "Focus on three founding alpine families." {
		t.Fatalf("merged config mismatch: %+v", merged)
	}

	badOverrides := []struct {
		name      string
		overrides map[string]any
	}{
		{name: "unknown top-level key", overrides: map[string]any{"unknown_field": true}},
		{name: "unknown nested key", overrides: map[string]any{"prenatal_loss": map[string]any{"magic": 1}}},
		{name: "tick rate too low", overrides: map[string]any{"tick_rate_sim_years_per_24h": 0.001}},
		{name: "tick rate too high", overrides: map[string]any{"tick_rate_sim_years_per_24h": 500.0}},
		{name: "invalid discovery mode", overrides: map[string]any{"discovery_mode": "SPOILER_MODE"}},
		{name: "invalid prenatal care tier", overrides: map[string]any{"prenatal_loss": map[string]any{"prenatal_care_tier": "FUTURISTIC"}}},
		{name: "risk multiplier out of bounds", overrides: map[string]any{"prenatal_loss": map[string]any{"risk_multiplier": 5.0}}},
		{name: "weight bmi inverted", overrides: map[string]any{"weight_adjustment": map[string]any{"min_bmi": 22.0, "max_bmi": 20.0}}},
		{name: "health tier shift > 2", overrides: map[string]any{"health_adjustment": map[string]any{"max_tier_shift_per_adjustment": 3}}},
		{name: "player min starting age < 18", overrides: map[string]any{"character_generation": map[string]any{"player_min_starting_age_years": 16}}},
		{name: "batch exceeds max_gm_npcs", overrides: map[string]any{"character_generation": map[string]any{"max_gm_npcs": 5, "max_batch_size": 10}}},
		{name: "npc claim empty creation sources", overrides: map[string]any{"npc_ownership_claim": map[string]any{"allowed_creation_sources": []string{}}}},
		{name: "npc claim invalid source", overrides: map[string]any{"npc_ownership_claim": map[string]any{"allowed_creation_sources": []string{"PLAYER_NEW_FAMILY"}}}},
		{name: "roleplay cooldown > 720", overrides: map[string]any{"roleplay_events": map[string]any{"cooldown_sim_hours": 1000}}},
		{name: "unsafe gm_private_notes", overrides: map[string]any{"gm_private_notes": "gore plot"}},
	}
	for _, tc := range badOverrides {
		if _, err := domain.MergeAndValidateSimulationConfig(def, tc.overrides); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("%s: err = %v, want ErrInvalidArgument", tc.name, err)
		}
	}

	// NaN tick rate rejected directly by Validate.
	nanCfg := def.Clone()
	nanCfg.TickRateSimYearsPer24h = math.NaN()
	if err := nanCfg.Validate(); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NaN tick rate err = %v, want ErrInvalidArgument", err)
	}
}
