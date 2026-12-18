// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"slices"
	"strings"
)

// RecommendationPreference expresses optional locale, region, and category
// biases supplied to RecommendWorldServer.
type RecommendationPreference struct {
	// Language optionally prefers realms matching this normalized BCP-47 tag.
	Language string

	// Region optionally prefers realms matching this normalized region code.
	Region string

	// Category optionally prefers realms matching this [WorldServerCategory].
	Category *WorldServerCategory
}

// SelectRecommendedWorldServer selects the least-loaded eligible [WorldServer]
// matching preference as closely as possible while strictly excluding
// MAINTENANCE, DRAINING, and FULL realms (and any realm with
// active_occupancy >= max_capacity).
func SelectRecommendedWorldServer(
	candidates []WorldServer,
	pref RecommendationPreference,
) (WorldServer, string, error) {
	eligible := make([]WorldServer, 0, len(candidates))
	for _, c := range candidates {
		if !c.Status.IsEligibleForRecommendation() {
			continue
		}
		if c.MaxCapacity <= 0 || c.ActiveOccupancy >= c.MaxCapacity {
			continue
		}
		eligible = append(eligible, c)
	}
	if len(eligible) == 0 {
		return WorldServer{}, "", ErrNoAvailableWorldServer
	}

	scored := make([]scoredServer, 0, len(eligible))
	for _, srv := range eligible {
		scored = append(scored, scoreServer(srv, pref))
	}

	slices.SortFunc(scored, compareScoredServers)
	best := scored[0]
	return best.server, buildSelectionReason(best, pref), nil
}

type scoredServer struct {
	server        WorldServer
	langMatched   bool
	catMatched    bool
	regionMatched bool
	score         int
}

func scoreServer(srv WorldServer, pref RecommendationPreference) scoredServer {
	s := scoredServer{server: srv}
	if pref.Language != "" && strings.EqualFold(srv.Language, pref.Language) {
		s.langMatched = true
		s.score += 4
	}
	if pref.Category != nil && srv.Category == *pref.Category {
		s.catMatched = true
		s.score += 2
	}
	if pref.Region != "" && strings.EqualFold(srv.Region, pref.Region) {
		s.regionMatched = true
		s.score++
	}
	return s
}

func compareScoredServers(a, b scoredServer) int {
	// 1. Prefer servers matching higher-priority caller preferences.
	if a.score != b.score {
		if a.score > b.score {
			return -1
		}
		return 1
	}

	// 2. Balance occupancy across equally matched realms by lowest utilization
	//    ratio (a.occ / a.cap < b.occ / b.cap via exact 64-bit cross-product).
	aOcc := max(int64(a.server.ActiveOccupancy), 0)
	bOcc := max(int64(b.server.ActiveOccupancy), 0)
	lhs := aOcc * int64(b.server.MaxCapacity)
	rhs := bOcc * int64(a.server.MaxCapacity)
	if lhs != rhs {
		if lhs < rhs {
			return -1
		}
		return 1
	}

	// 3. Prefer larger absolute spare capacity on equal utilization ratio.
	aSpare := int64(a.server.MaxCapacity) - aOcc
	bSpare := int64(b.server.MaxCapacity) - bOcc
	if aSpare != bSpare {
		if aSpare > bSpare {
			return -1
		}
		return 1
	}

	// 4. Deterministic lexicographical slug tie-breaker.
	return strings.Compare(a.server.Slug, b.server.Slug)
}

func buildSelectionReason(best scoredServer, pref RecommendationPreference) string {
	hasPref := pref.Language != "" || pref.Region != "" || pref.Category != nil
	if !hasPref {
		return "least_loaded_balanced"
	}

	var matched []string
	if best.langMatched {
		matched = append(matched, "language")
	}
	if best.catMatched {
		matched = append(matched, "category")
	}
	if best.regionMatched {
		matched = append(matched, "region")
	}
	if len(matched) == 0 {
		return "fallback_least_loaded"
	}
	return "preferred_" + strings.Join(matched, "_") + "_balanced"
}
