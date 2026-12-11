// SPDX-License-Identifier: BSD-3-Clause

package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

func TestEcoModeProfileAndTierValidation(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		raw     string
		want    domain.EcoModeProfile
		wantErr bool
	}{
		{raw: "off", want: domain.EcoModeProfileOff},
		{raw: " BALANCED ", want: domain.EcoModeProfileBalanced},
		{raw: "DEEP_ECO", want: domain.EcoModeProfileDeepEco},
		{raw: "UNKNOWN", wantErr: true},
	} {
		got, err := domain.ParseEcoModeProfile(tc.raw)
		if tc.wantErr {
			if !errors.Is(err, domain.ErrInvalidArgument) {
				t.Fatalf("ParseEcoModeProfile(%q) err = %v, want ErrInvalidArgument", tc.raw, err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("ParseEcoModeProfile(%q) = (%q, %v), want (%q, nil)", tc.raw, got, err, tc.want)
		}
	}

	if domain.EcoTierCore.IsOnDemand() {
		t.Fatal("EcoTierCore must never be considered on-demand")
	}
	for _, tier := range []domain.EcoTier{
		domain.EcoTierStatistics,
		domain.EcoTierGameplaySheets,
		domain.EcoTierChat,
		domain.EcoTierSimulationControl,
		domain.EcoTierSimulationWorkers,
	} {
		if !tier.IsOnDemand() {
			t.Fatalf("tier %s should be on-demand", tier)
		}
	}
}

func TestValidateEcoPinExpiryBounds(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

	for _, tc := range []struct {
		name    string
		until   time.Time
		wantErr bool
	}{
		{name: "zero timestamp", until: time.Time{}, wantErr: true},
		{name: "past timestamp", until: now.Add(-time.Minute), wantErr: true},
		{name: "14m59s below minimum", until: now.Add(15*time.Minute - time.Second), wantErr: true},
		{name: "exact 15m minimum", until: now.Add(15 * time.Minute), wantErr: false},
		{name: "2h valid", until: now.Add(2 * time.Hour), wantErr: false},
		{name: "exact 24h maximum", until: now.Add(24 * time.Hour), wantErr: false},
		{name: "24h1s above maximum", until: now.Add(24*time.Hour + time.Second), wantErr: true},
	} {
		err := domain.ValidateEcoPinExpiry(tc.until, now)
		if tc.wantErr && !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("%s: err = %v, want ErrInvalidArgument", tc.name, err)
		}
		if !tc.wantErr && err != nil {
			t.Fatalf("%s: unexpected err = %v", tc.name, err)
		}
	}
}

func TestValidateEcoTierOverrides(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	validIdle := 10 * time.Minute
	validLogout := 2 * time.Minute
	validPin := now.Add(2 * time.Hour)
	tooShortIdle := 30 * time.Second
	tooLongLogout := 2 * time.Hour

	// Valid overrides returned in canonical tier order regardless of input order.
	cleaned, err := domain.ValidateEcoTierOverrides([]domain.EcoTierOverride{
		{Tier: domain.EcoTierChat, IdleCooldown: &validIdle, LogoutCooldown: &validLogout},
		{Tier: domain.EcoTierStatistics, PinAwakeUntil: &validPin, PinReason: "Cohort symposium workshop"},
	}, now)
	if err != nil {
		t.Fatalf("ValidateEcoTierOverrides valid unexpected error: %v", err)
	}
	if len(cleaned) != 2 || cleaned[0].Tier != domain.EcoTierStatistics || cleaned[1].Tier != domain.EcoTierChat {
		t.Fatalf("unexpected canonical ordering: %+v", cleaned)
	}

	// Negative guardrails.
	badCases := []struct {
		name      string
		overrides []domain.EcoTierOverride
	}{
		{
			name:      "Tier 0 CORE forbidden",
			overrides: []domain.EcoTierOverride{{Tier: domain.EcoTierCore, IdleCooldown: &validIdle}},
		},
		{
			name: "duplicate tier forbidden",
			overrides: []domain.EcoTierOverride{
				{Tier: domain.EcoTierChat, IdleCooldown: &validIdle},
				{Tier: domain.EcoTierChat, LogoutCooldown: &validLogout},
			},
		},
		{
			name:      "idle cooldown below 1m",
			overrides: []domain.EcoTierOverride{{Tier: domain.EcoTierChat, IdleCooldown: &tooShortIdle}},
		},
		{
			name:      "logout cooldown above 1h",
			overrides: []domain.EcoTierOverride{{Tier: domain.EcoTierChat, LogoutCooldown: &tooLongLogout}},
		},
		{
			name:      "pin without reason",
			overrides: []domain.EcoTierOverride{{Tier: domain.EcoTierStatistics, PinAwakeUntil: &validPin}},
		},
		{
			name:      "reason without pin",
			overrides: []domain.EcoTierOverride{{Tier: domain.EcoTierStatistics, IdleCooldown: &validIdle, PinReason: "Orphan reason"}},
		},
		{
			name:      "empty override",
			overrides: []domain.EcoTierOverride{{Tier: domain.EcoTierStatistics}},
		},
		{
			name:      "unsafe content in pin_reason",
			overrides: []domain.EcoTierOverride{{Tier: domain.EcoTierStatistics, PinAwakeUntil: &validPin, PinReason: "Explicit gore test"}},
		},
	}
	for _, tc := range badCases {
		if _, badErr := domain.ValidateEcoTierOverrides(tc.overrides, now); !errors.Is(badErr, domain.ErrInvalidArgument) {
			t.Fatalf("%s: err = %v, want ErrInvalidArgument", tc.name, badErr)
		}
	}
}

func TestValidateBootstrapPasswordAndRequiredSafeText(t *testing.T) {
	t.Parallel()

	// 14-char password allowed in local, rejected in cloud (requires >= 20 runes per ADR-0017).
	if err := domain.ValidateBootstrapPassword("LocalPass1234!", false); err != nil {
		t.Fatalf("local 14-char bootstrap password unexpected error: %v", err)
	}
	if err := domain.ValidateBootstrapPassword("LocalPass1234!", true); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("cloud 14-char bootstrap password err = %v, want ErrInvalidArgument", err)
	}
	if err := domain.ValidateBootstrapPassword("CloudHighEntropyBootstrap!2026", true); err != nil {
		t.Fatalf("cloud 30-char bootstrap password unexpected error: %v", err)
	}

	if _, err := domain.ValidateRequiredSafeText("rationale", "ok", 3, 500); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("short rationale err = %v, want ErrInvalidArgument", err)
	}
	got, err := domain.ValidateRequiredSafeText("rationale", "  INC-2026-042 approved  ", 3, 500)
	if err != nil || got != "INC-2026-042 approved" {
		t.Fatalf("ValidateRequiredSafeText valid = (%q, %v)", got, err)
	}
}
