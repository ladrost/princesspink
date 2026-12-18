// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"fmt"
	"strings"
)

// Role enumerates the four mutually exclusive platform RBAC roles enforced
// across PrincessPink (ADR-0010, ADR-0015, ADR-0016).
type Role string

const (
	// RolePlayer represents a standard RPG Player account.
	RolePlayer Role = "PLAYER"

	// RoleGameMaster represents a campaign Game Master account.
	RoleGameMaster Role = "GAME_MASTER"

	// RoleSystemAdmin represents an exclusive platform administrator account.
	RoleSystemAdmin Role = "SYSTEM_ADMIN"

	// RoleScientist represents a strictly read-only Biology Scientist account.
	RoleScientist Role = "SCIENTIST"
)

// IsValid reports whether r is one of the four defined RBAC roles.
func (r Role) IsValid() bool {
	switch r {
	case RolePlayer, RoleGameMaster, RoleSystemAdmin, RoleScientist:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase database/wire code for r.
func (r Role) String() string {
	return string(r)
}

// WorldServerCategory classifies starter and regional World Chat Servers
// (ADR-0002, data-models.md §5.3).
type WorldServerCategory string

const (
	// WorldServerCategoryGeneral identifies a general RPG community lobby realm.
	WorldServerCategoryGeneral WorldServerCategory = "GENERAL"

	// WorldServerCategoryRoleplay identifies an in-character tabletop storytelling realm.
	WorldServerCategoryRoleplay WorldServerCategory = "ROLEPLAY"

	// WorldServerCategoryScience identifies a biological mechanics discussion realm.
	WorldServerCategoryScience WorldServerCategory = "SCIENCE"

	// WorldServerCategoryNewcomer identifies a newcomer-friendly onboarding realm.
	WorldServerCategoryNewcomer WorldServerCategory = "NEWCOMER"
)

// IsValid reports whether c is one of the four supported categories.
func (c WorldServerCategory) IsValid() bool {
	switch c {
	case WorldServerCategoryGeneral, WorldServerCategoryRoleplay, WorldServerCategoryScience, WorldServerCategoryNewcomer:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase category identifier.
func (c WorldServerCategory) String() string {
	return string(c)
}

// ParseWorldServerCategory parses a canonical uppercase category string.
func ParseWorldServerCategory(raw string) (WorldServerCategory, error) {
	c := WorldServerCategory(strings.ToUpper(strings.TrimSpace(raw)))
	if !c.IsValid() {
		return "", fmt.Errorf("%w: invalid world server category %q", ErrInvalidArgument, raw)
	}
	return c, nil
}

// WorldServerStatus represents the authoritative operational availability of a
// World Chat Server in chat.world_servers (ADR-0002).
type WorldServerStatus string

const (
	// WorldServerStatusOnline indicates an open server below high-load thresholds.
	WorldServerStatusOnline WorldServerStatus = "ONLINE"

	// WorldServerStatusHighLoad indicates an active server at >= 75% and < 100% capacity.
	WorldServerStatusHighLoad WorldServerStatus = "HIGH_LOAD"

	// WorldServerStatusFull indicates a server at or above max_capacity.
	WorldServerStatusFull WorldServerStatus = "FULL"

	// WorldServerStatusMaintenance indicates an offline server under SYSTEM_ADMIN maintenance.
	WorldServerStatusMaintenance WorldServerStatus = "MAINTENANCE"

	// WorldServerStatusDraining indicates a server winding down sessions prior to maintenance.
	WorldServerStatusDraining WorldServerStatus = "DRAINING"
)

// IsValid reports whether s is a valid [WorldServerStatus].
func (s WorldServerStatus) IsValid() bool {
	switch s {
	case WorldServerStatusOnline, WorldServerStatusHighLoad, WorldServerStatusFull, WorldServerStatusMaintenance, WorldServerStatusDraining:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase status identifier.
func (s WorldServerStatus) String() string {
	return string(s)
}

// IsOperatorSettable reports whether s may be requested directly via
// SetWorldServerStatus (ONLINE, DRAINING, or MAINTENANCE).
func (s WorldServerStatus) IsOperatorSettable() bool {
	return s == WorldServerStatusOnline || s == WorldServerStatusDraining || s == WorldServerStatusMaintenance
}

// IsEligibleForRecommendation reports whether s permits automatic selection by
// RecommendWorldServer (excludes MAINTENANCE, DRAINING, and FULL).
func (s WorldServerStatus) IsEligibleForRecommendation() bool {
	return s == WorldServerStatusOnline || s == WorldServerStatusHighLoad
}

// ParseWorldServerStatus parses a canonical uppercase status string.
func ParseWorldServerStatus(raw string) (WorldServerStatus, error) {
	s := WorldServerStatus(strings.ToUpper(strings.TrimSpace(raw)))
	if !s.IsValid() {
		return "", fmt.Errorf("%w: invalid world server status %q", ErrInvalidArgument, raw)
	}
	return s, nil
}

// PopulationBand exposes low-cardinality occupancy buckets for UI and
// /portal/worlds presentation without leaking raw internal metrics (ADR-0002).
type PopulationBand string

const (
	// PopulationBandLow indicates < 40% occupancy.
	PopulationBandLow PopulationBand = "LOW"

	// PopulationBandMedium indicates 40% to < 75% occupancy.
	PopulationBandMedium PopulationBand = "MEDIUM"

	// PopulationBandHigh indicates 75% to < 100% occupancy.
	PopulationBandHigh PopulationBand = "HIGH"

	// PopulationBandFull indicates >= 100% occupancy (active_occupancy >= max_capacity).
	PopulationBandFull PopulationBand = "FULL"
)

// IsValid reports whether b is a valid [PopulationBand].
func (b PopulationBand) IsValid() bool {
	switch b {
	case PopulationBandLow, PopulationBandMedium, PopulationBandHigh, PopulationBandFull:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase band identifier.
func (b PopulationBand) String() string {
	return string(b)
}

// ParsePopulationBand parses a canonical uppercase population band string.
func ParsePopulationBand(raw string) (PopulationBand, error) {
	b := PopulationBand(strings.ToUpper(strings.TrimSpace(raw)))
	if !b.IsValid() {
		return "", fmt.Errorf("%w: invalid population band %q", ErrInvalidArgument, raw)
	}
	return b, nil
}
