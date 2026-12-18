// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	minSlugRunes        = 1
	maxSlugRunes        = 80
	minDisplayNameRunes = 1
	maxDisplayNameRunes = 120
	minRationaleRunes   = 3
	maxRationaleRunes   = 500
	mediumBandPercent   = 40
	highBandPercent     = 75
)

var (
	slugPattern     = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	languagePattern = regexp.MustCompile(`^[a-z]{2,3}(?:-[a-z0-9]{2,8})*$`)
	regionPattern   = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

	// Enforce PrincessPink's non-negotiable zero-violence / zero-nudity policy
	// on operator-supplied server names and audit rationales.
	prohibitedTermPattern = regexp.MustCompile(`(?i)\b(nsfw|porn|pornography|nude|nudity|explicit_sex|gore|murder|torture|slaughter)\b`)
)

func normalizeSlug(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// ValidateSlug normalizes and validates a World Chat Server machine slug.
func ValidateSlug(raw string) (string, error) {
	slug := normalizeSlug(raw)
	n := utf8.RuneCountInString(slug)
	if n < minSlugRunes || n > maxSlugRunes || !slugPattern.MatchString(slug) {
		return "", fmt.Errorf("%w: invalid world server slug %q", ErrInvalidArgument, raw)
	}
	return slug, nil
}

// ValidateDisplayName normalizes and validates a visible World Chat Server name.
func ValidateDisplayName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(name)
	if n < minDisplayNameRunes || n > maxDisplayNameRunes || hasUnsafeControlRune(name) {
		return "", fmt.Errorf("%w: display_name must be %d..%d printable characters", ErrInvalidArgument, minDisplayNameRunes, maxDisplayNameRunes)
	}
	if prohibitedTermPattern.MatchString(name) {
		return "", fmt.Errorf("%w: display_name violates content safety policy", ErrPolicyViolation)
	}
	return name, nil
}

// NormalizeLanguage normalizes and validates an optional BCP-47 language tag.
// An empty input returns ("", nil) so callers can distinguish omitted filters.
func NormalizeLanguage(raw string) (string, error) {
	lang := strings.ToLower(strings.TrimSpace(raw))
	if lang == "" {
		return "", nil
	}
	if len(lang) < 2 || len(lang) > 16 || !languagePattern.MatchString(lang) {
		return "", fmt.Errorf("%w: invalid language tag %q", ErrInvalidArgument, raw)
	}
	return lang, nil
}

// NormalizeRegion normalizes and validates an optional realm region code.
// An empty input returns ("", nil) so callers can distinguish omitted filters.
func NormalizeRegion(raw string) (string, error) {
	region := strings.ToLower(strings.TrimSpace(raw))
	if region == "" {
		return "", nil
	}
	if len(region) > 64 || !regionPattern.MatchString(region) {
		return "", fmt.Errorf("%w: invalid region code %q", ErrInvalidArgument, raw)
	}
	return region, nil
}

// ValidateRationale validates the mandatory non-empty SYSTEM_ADMIN operational
// rationale on SetWorldServerStatus transitions (ADR-0016).
func ValidateRationale(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(trimmed)
	if n < minRationaleRunes || n > maxRationaleRunes || hasUnsafeControlRune(trimmed) {
		return "", fmt.Errorf("%w: rationale must be %d..%d printable characters", ErrInvalidArgument, minRationaleRunes, maxRationaleRunes)
	}
	if prohibitedTermPattern.MatchString(trimmed) {
		return "", fmt.Errorf("%w: rationale violates content safety policy", ErrPolicyViolation)
	}
	return trimmed, nil
}

// ComputePopulationBand maps activeOccupancy and maxCapacity deterministically
// to [PopulationBand] using exact integer cross-multiplication (matching
// princesspink.chat.v1.PopulationBand thresholds: <40% LOW, 40..74% MEDIUM,
// 75..99% HIGH, >=100% FULL).
func ComputePopulationBand(activeOccupancy, maxCapacity int32) PopulationBand {
	if maxCapacity <= 0 {
		return PopulationBandFull
	}
	occ := max(int64(activeOccupancy), 0)
	capVal := int64(maxCapacity)

	switch {
	case occ >= capVal:
		return PopulationBandFull
	case occ*100 >= capVal*highBandPercent:
		return PopulationBandHigh
	case occ*100 >= capVal*mediumBandPercent:
		return PopulationBandMedium
	default:
		return PopulationBandLow
	}
}

// DeriveOperationalStatus maps activeOccupancy and maxCapacity to the
// corresponding active [WorldServerStatus] (ONLINE, HIGH_LOAD, or FULL).
func DeriveOperationalStatus(activeOccupancy, maxCapacity int32) WorldServerStatus {
	switch ComputePopulationBand(activeOccupancy, maxCapacity) {
	case PopulationBandFull:
		return WorldServerStatusFull
	case PopulationBandHigh:
		return WorldServerStatusHighLoad
	default:
		return WorldServerStatusOnline
	}
}

// ComputeOccupancyTransition returns the next [WorldServerStatus] and
// [PopulationBand] after an occupancy change. Administrative MAINTENANCE and
// DRAINING states are preserved across occupancy heartbeats so maintenance
// windows are never inadvertently cleared by session count updates.
func ComputeOccupancyTransition(
	currentStatus WorldServerStatus,
	nextOccupancy int32,
	maxCapacity int32,
) (WorldServerStatus, PopulationBand) {
	band := ComputePopulationBand(nextOccupancy, maxCapacity)
	if currentStatus == WorldServerStatusMaintenance || currentStatus == WorldServerStatusDraining {
		return currentStatus, band
	}
	return DeriveOperationalStatus(nextOccupancy, maxCapacity), band
}

// ResolveNextOccupancy computes the clamped non-negative occupancy count from
// either a non-negative absoluteOccupancy override or a signed occupancyDelta.
func ResolveNextOccupancy(current int32, absoluteOccupancy *int32, occupancyDelta int32) int32 {
	if absoluteOccupancy != nil && *absoluteOccupancy >= 0 {
		return *absoluteOccupancy
	}
	sum := int64(current) + int64(occupancyDelta)
	if sum < 0 {
		return 0
	}
	if sum > math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(sum)
}

func hasUnsafeControlRune(s string) bool {
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			continue
		}
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}
