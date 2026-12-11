// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
)

const (
	// MinEcoIdleCooldown is the shortest permitted per-tier idle cooldown override
	// before scaling an unused on-demand tier to zero (ADR-0018).
	MinEcoIdleCooldown = time.Minute

	// MaxEcoIdleCooldown is the longest permitted per-tier idle cooldown override.
	MaxEcoIdleCooldown = 24 * time.Hour

	// MinEcoLogoutCooldown is the shortest permitted post-logout hysteresis window.
	MinEcoLogoutCooldown = 30 * time.Second

	// MaxEcoLogoutCooldown is the longest permitted post-logout hysteresis window.
	MaxEcoLogoutCooldown = time.Hour

	// MinEcoPinDuration is the shortest permitted manual wake-pin TTL (ADR-0018).
	MinEcoPinDuration = 15 * time.Minute

	// MaxEcoPinDuration is the longest permitted manual wake-pin auto-expiry TTL
	// so pinned tiers always return to Eco Modus automatically (ADR-0018).
	MaxEcoPinDuration = 24 * time.Hour
)

// EcoModeProfile enumerates the operational Eco Modus scaling profiles persisted
// in user_admin.eco_mode_policies (ADR-0018).
type EcoModeProfile string

const (
	// EcoModeProfileOff disables scale-to-zero and keeps all tiers running.
	EcoModeProfileOff EcoModeProfile = "OFF"

	// EcoModeProfileBalanced enables pod scale-to-zero with fast-wake anchor nodes.
	EcoModeProfileBalanced EcoModeProfile = "BALANCED"

	// EcoModeProfileDeepEco enables both pod and per-namespace node-pool scale-to-zero.
	EcoModeProfileDeepEco EcoModeProfile = "DEEP_ECO"
)

// IsValid reports whether p is a defined [EcoModeProfile].
func (p EcoModeProfile) IsValid() bool {
	switch p {
	case EcoModeProfileOff, EcoModeProfileBalanced, EcoModeProfileDeepEco:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase SQL/audit identifier for p.
func (p EcoModeProfile) String() string {
	return string(p)
}

// ParseEcoModeProfile parses and normalizes a raw Eco Modus profile string.
func ParseEcoModeProfile(raw string) (EcoModeProfile, error) {
	p := EcoModeProfile(strings.ToUpper(strings.TrimSpace(raw)))
	if !p.IsValid() {
		return "", fmt.Errorf("%w: invalid eco mode profile %q", ErrInvalidArgument, raw)
	}
	return p, nil
}

// EcoTier identifies an Eco Modus activation tier mapped to private AKS subnets
// (ADR-0018). Tier 0 (CORE) stays always on and cannot be scaled to zero or pinned.
type EcoTier string

const (
	// EcoTierCore identifies Tier 0 Always-On Core services.
	EcoTierCore EcoTier = "CORE"

	// EcoTierStatistics identifies Tier 1 Scientific Observatory and stats-* services.
	EcoTierStatistics EcoTier = "STATISTICS"

	// EcoTierGameplaySheets identifies Tier 2 sheets, GM portal, registry, and attr-* services.
	EcoTierGameplaySheets EcoTier = "GAMEPLAY_SHEETS"

	// EcoTierChat identifies Tier 3 real-time RPG chat services.
	EcoTierChat EcoTier = "CHAT"

	// EcoTierSimulationControl identifies Tier 4A sim-clock, sim-roleplay, and generator.
	EcoTierSimulationControl EcoTier = "SIMULATION_CONTROL"

	// EcoTierSimulationWorkers identifies Tier 4B continuous-tick and burst sim-* workers.
	EcoTierSimulationWorkers EcoTier = "SIMULATION_WORKERS"
)

// IsValid reports whether t is a defined [EcoTier].
func (t EcoTier) IsValid() bool {
	switch t {
	case EcoTierCore,
		EcoTierStatistics,
		EcoTierGameplaySheets,
		EcoTierChat,
		EcoTierSimulationControl,
		EcoTierSimulationWorkers:
		return true
	default:
		return false
	}
}

// IsOnDemand reports whether t is a demand-activated tier eligible for cooldown
// overrides and manual wake pins (strictly excluding Always-On Tier 0 CORE).
func (t EcoTier) IsOnDemand() bool {
	return t.IsValid() && t != EcoTierCore
}

// String returns the canonical uppercase identifier for t.
func (t EcoTier) String() string {
	return string(t)
}

// Order returns a deterministic sort rank for canonical tier ordering.
func (t EcoTier) Order() int {
	switch t {
	case EcoTierCore:
		return 0
	case EcoTierStatistics:
		return 1
	case EcoTierGameplaySheets:
		return 2
	case EcoTierChat:
		return 3
	case EcoTierSimulationControl:
		return 4
	case EcoTierSimulationWorkers:
		return 5
	default:
		return 99
	}
}

// ParseEcoTier parses and normalizes a raw Eco Modus tier string.
func ParseEcoTier(raw string) (EcoTier, error) {
	t := EcoTier(strings.ToUpper(strings.TrimSpace(raw)))
	if !t.IsValid() {
		return "", fmt.Errorf("%w: invalid eco tier %q", ErrInvalidArgument, raw)
	}
	return t, nil
}

// EcoTierOverride specifies bounded operator cooldown overrides and optional
// auto-expiring wake pins for a single on-demand Eco Modus tier (ADR-0018).
type EcoTierOverride struct {
	// Tier identifies the on-demand Eco Modus tier (never CORE).
	Tier EcoTier

	// IdleCooldown optionally overrides the inactivity timeout before scale-to-zero.
	IdleCooldown *time.Duration

	// LogoutCooldown optionally overrides the post-logout hysteresis window.
	LogoutCooldown *time.Duration

	// PinAwakeUntil keeps the tier pinned awake until this bounded UTC deadline.
	PinAwakeUntil *time.Time

	// PinReason records the operational justification for an active wake pin
	// (sealed at rest via Tier 3 _ppenc JSONB field encryption per ADR-0024).
	PinReason string
}

// Clone returns a deep copy of o so callers cannot alias pointer fields.
func (o EcoTierOverride) Clone() EcoTierOverride {
	cp := o
	if o.IdleCooldown != nil {
		d := *o.IdleCooldown
		cp.IdleCooldown = &d
	}
	if o.LogoutCooldown != nil {
		d := *o.LogoutCooldown
		cp.LogoutCooldown = &d
	}
	if o.PinAwakeUntil != nil {
		ts := o.PinAwakeUntil.UTC()
		cp.PinAwakeUntil = &ts
	}
	return cp
}

// HasActiveOverride reports whether o specifies at least one cooldown or pin.
func (o EcoTierOverride) HasActiveOverride() bool {
	return o.IdleCooldown != nil || o.LogoutCooldown != nil || o.PinAwakeUntil != nil
}

// EcoModePolicy represents the authoritative singleton row stored in
// user_admin.eco_mode_policies (ADR-0018, ADR-0024).
type EcoModePolicy struct {
	// Profile selects OFF, BALANCED, or DEEP_ECO.
	Profile EcoModeProfile

	// TierOverrides holds canonical per-tier cooldown overrides and wake pins.
	TierOverrides []EcoTierOverride

	// UpdatedByAdminID identifies the MFA-verified SYSTEM_ADMIN who last saved the policy.
	UpdatedByAdminID uuid.UserID

	// UpdatedAt is the UTC timestamp of the last policy update.
	UpdatedAt time.Time
}

// Clone returns a deep copy of p.
func (p EcoModePolicy) Clone() EcoModePolicy {
	cp := p
	if p.TierOverrides != nil {
		cp.TierOverrides = make([]EcoTierOverride, len(p.TierOverrides))
		for i, ov := range p.TierOverrides {
			cp.TierOverrides[i] = ov.Clone()
		}
	}
	return cp
}

// RolePresenceCount reports strictly non-PII active and prewarming session
// counts for a single platform role (ADR-0018).
type RolePresenceCount struct {
	// Role is the bounded platform RBAC role.
	Role Role

	// ActiveSessionCount counts non-revoked FULL sessions within session_presence_ttl.
	ActiveSessionCount int32

	// PrewarmingSessionCount counts unexpired post-password pre-MFA challenges.
	PrewarmingSessionCount int32
}

// ValidateEcoPinExpiry enforces ADR-0018's mandatory auto-expiry TTL bounds
// ([15m, 24h] from now) on manual tier wake pins.
func ValidateEcoPinExpiry(pinUntil, now time.Time) error {
	if pinUntil.IsZero() {
		return fmt.Errorf("%w: pin_awake_until is required", ErrInvalidArgument)
	}
	dur := pinUntil.UTC().Sub(now.UTC())
	if dur < MinEcoPinDuration || dur > MaxEcoPinDuration {
		return fmt.Errorf(
			"%w: pin_awake_until must be between %s and %s from now (got %s)",
			ErrInvalidArgument,
			MinEcoPinDuration,
			MaxEcoPinDuration,
			dur.Round(time.Second),
		)
	}
	return nil
}

// ValidateEcoTierOverrides validates, normalizes, and canonically sorts a slice
// of [EcoTierOverride] values, rejecting Tier 0 CORE, duplicate tiers, out-of-range
// cooldowns or wake pins, and unsafe pin reasons.
func ValidateEcoTierOverrides(overrides []EcoTierOverride, now time.Time) ([]EcoTierOverride, error) {
	if len(overrides) == 0 {
		return nil, nil
	}
	seen := make(map[EcoTier]struct{}, len(overrides))
	cleaned := make([]EcoTierOverride, 0, len(overrides))
	for _, raw := range overrides {
		if !raw.Tier.IsOnDemand() {
			return nil, fmt.Errorf("%w: eco tier override %q must target an on-demand tier (Tier 0 CORE cannot scale to zero)", ErrInvalidArgument, raw.Tier)
		}
		if _, dup := seen[raw.Tier]; dup {
			return nil, fmt.Errorf("%w: duplicate eco tier override for %s", ErrInvalidArgument, raw.Tier)
		}
		seen[raw.Tier] = struct{}{}

		ov := raw.Clone()
		if ov.IdleCooldown != nil {
			if *ov.IdleCooldown < MinEcoIdleCooldown || *ov.IdleCooldown > MaxEcoIdleCooldown {
				return nil, fmt.Errorf("%w: idle_cooldown for %s must be in [%s, %s] (got %s)", ErrInvalidArgument, ov.Tier, MinEcoIdleCooldown, MaxEcoIdleCooldown, *ov.IdleCooldown)
			}
		}
		if ov.LogoutCooldown != nil {
			if *ov.LogoutCooldown < MinEcoLogoutCooldown || *ov.LogoutCooldown > MaxEcoLogoutCooldown {
				return nil, fmt.Errorf("%w: logout_cooldown for %s must be in [%s, %s] (got %s)", ErrInvalidArgument, ov.Tier, MinEcoLogoutCooldown, MaxEcoLogoutCooldown, *ov.LogoutCooldown)
			}
		}
		if ov.PinAwakeUntil != nil {
			if err := ValidateEcoPinExpiry(*ov.PinAwakeUntil, now); err != nil {
				return nil, err
			}
			safeReason, err := ValidateRequiredSafeText("pin_reason", ov.PinReason, MinGovernanceRationaleLength, MaxGovernanceRationaleLength)
			if err != nil {
				return nil, err
			}
			ov.PinReason = safeReason
		} else if strings.TrimSpace(ov.PinReason) != "" {
			return nil, fmt.Errorf("%w: pin_reason for %s requires pin_awake_until", ErrInvalidArgument, ov.Tier)
		}
		if !ov.HasActiveOverride() {
			return nil, fmt.Errorf("%w: eco tier override for %s must specify at least one cooldown or wake pin", ErrInvalidArgument, ov.Tier)
		}
		cleaned = append(cleaned, ov)
	}
	sort.Slice(cleaned, func(i, j int) bool {
		return cleaned[i].Tier.Order() < cleaned[j].Tier.Order()
	})
	return cleaned, nil
}
