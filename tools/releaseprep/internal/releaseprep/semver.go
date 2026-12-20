// SPDX-License-Identifier: BSD-3-Clause

package releaseprep

import (
	"fmt"
	"strconv"
	"strings"
)

// BumpLevel selects which component of a MAJOR.MINOR.PATCH semantic version is
// incremented when preparing a release.
type BumpLevel string

const (
	// BumpPatch increments the patch version (X.Y.Z -> X.Y.(Z+1)).
	BumpPatch BumpLevel = "patch"

	// BumpMinor increments the minor version and resets patch to 0 (X.Y.Z -> X.(Y+1).0).
	BumpMinor BumpLevel = "minor"

	// BumpMajor increments the major version and resets minor and patch to 0.
	BumpMajor BumpLevel = "major"
)

// ParseBumpLevel validates and normalizes a version bump selector ("patch",
// "minor", or "major").
func ParseBumpLevel(raw string) (BumpLevel, error) {
	switch BumpLevel(strings.ToLower(strings.TrimSpace(raw))) {
	case "", BumpPatch:
		return BumpPatch, nil
	case BumpMinor:
		return BumpMinor, nil
	case BumpMajor:
		return BumpMajor, nil
	default:
		return "", fmt.Errorf("invalid bump level %q (expected patch, minor, or major)", raw)
	}
}

// SemVer represents a strict MAJOR.MINOR.PATCH semantic version without pre-release
// or build metadata, matching PrincessPink VERSION files.
type SemVer struct {
	// Major is the non-negative major version component.
	Major int `json:"major"`

	// Minor is the non-negative minor version component.
	Minor int `json:"minor"`

	// Patch is the non-negative patch version component.
	Patch int `json:"patch"`
}

// ParseSemVer parses a strict MAJOR.MINOR.PATCH string (optional leading "v" is
// rejected unless stripped by callers; zero-padded numbers such as "01" are rejected).
func ParseSemVer(raw string) (SemVer, error) {
	trimmed := strings.TrimSpace(raw)
	parts := strings.Split(trimmed, ".")
	if len(parts) != 3 {
		return SemVer{}, fmt.Errorf("invalid semantic version %q (expected MAJOR.MINOR.PATCH)", raw)
	}

	nums := make([]int, 3)
	for i, part := range parts {
		if part == "" || (len(part) > 1 && part[0] == '0') {
			return SemVer{}, fmt.Errorf("invalid semantic version %q (expected canonical digits)", raw)
		}
		for j := range len(part) {
			if part[j] < '0' || part[j] > '9' {
				return SemVer{}, fmt.Errorf("invalid semantic version %q (non-digit component)", raw)
			}
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return SemVer{}, fmt.Errorf("invalid semantic version %q: %w", raw, err)
		}
		nums[i] = n
	}

	return SemVer{Major: nums[0], Minor: nums[1], Patch: nums[2]}, nil
}

// ParseGoVersion parses a Go toolchain baseline such as "1.27.5" or "1.28"
// (normalizing two-part minor versions to "1.28.0") and rejects unsupported
// major versions below 1.
func ParseGoVersion(raw string) (SemVer, error) {
	trimmed := strings.TrimPrefix(strings.TrimSpace(raw), "go")
	if strings.Count(trimmed, ".") == 1 {
		trimmed += ".0"
	}
	v, err := ParseSemVer(trimmed)
	if err != nil {
		return SemVer{}, fmt.Errorf("invalid Go version %q: %w", raw, err)
	}
	if v.Major < 1 {
		return SemVer{}, fmt.Errorf("invalid Go version %q (major version must be >= 1)", raw)
	}
	return v, nil
}

// String formats v in canonical MAJOR.MINOR.PATCH notation.
func (v SemVer) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// Tag formats v with a leading "v" prefix (for example, "v0.1.5").
func (v SemVer) Tag() string {
	return "v" + v.String()
}

// Bump returns the next [SemVer] incremented according to level.
func (v SemVer) Bump(level BumpLevel) SemVer {
	switch level {
	case BumpMajor:
		return SemVer{Major: v.Major + 1, Minor: 0, Patch: 0}
	case BumpMinor:
		return SemVer{Major: v.Major, Minor: v.Minor + 1, Patch: 0}
	case BumpPatch:
		return SemVer{Major: v.Major, Minor: v.Minor, Patch: v.Patch + 1}
	default:
		return SemVer{Major: v.Major, Minor: v.Minor, Patch: v.Patch + 1}
	}
}

// Compare compares v against other, returning -1 if v < other, 0 if equal, and
// +1 if v > other.
func (v SemVer) Compare(other SemVer) int {
	if v.Major != other.Major {
		if v.Major < other.Major {
			return -1
		}
		return 1
	}
	if v.Minor != other.Minor {
		if v.Minor < other.Minor {
			return -1
		}
		return 1
	}
	if v.Patch != other.Patch {
		if v.Patch < other.Patch {
			return -1
		}
		return 1
	}
	return 0
}
