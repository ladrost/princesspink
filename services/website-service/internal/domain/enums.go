// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"fmt"
	"slices"
	"strings"
)

// Role enumerates the four mutually exclusive platform RBAC roles enforced
// across PrincessPink (ADR-0010, ADR-0013, ADR-0015).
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

// ParseRole parses a canonical uppercase RBAC role string.
func ParseRole(raw string) (Role, error) {
	r := Role(strings.ToUpper(strings.TrimSpace(raw)))
	if !r.IsValid() {
		return "", fmt.Errorf("%w: invalid role %q", ErrInvalidArgument, raw)
	}
	return r, nil
}

// PageType classifies rows in website.pages (ADR-0013, data-models.md §5.2).
type PageType string

const (
	// PageTypeLandingPage identifies the protected public Landing Page (/).
	PageTypeLandingPage PageType = "LANDING_PAGE"

	// PageTypeImprint identifies the protected public Imprint (/imprint).
	PageTypeImprint PageType = "IMPRINT"

	// PageTypePrivacyPolicy identifies the protected public Privacy Policy (/privacy).
	PageTypePrivacyPolicy PageType = "PRIVACY_POLICY"

	// PageTypeCustomStatic identifies an authenticated RBAC-gated page (/pages/:slug).
	PageTypeCustomStatic PageType = "CUSTOM_STATIC"
)

// IsValid reports whether t is a valid [PageType].
func (t PageType) IsValid() bool {
	switch t {
	case PageTypeLandingPage, PageTypeImprint, PageTypePrivacyPolicy, PageTypeCustomStatic:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase identifier for t.
func (t PageType) String() string {
	return string(t)
}

// IsSystemPage reports whether t is one of the three protected public system
// page types that can never be deleted or unpublished (ADR-0013).
func (t PageType) IsSystemPage() bool {
	return t == PageTypeLandingPage || t == PageTypeImprint || t == PageTypePrivacyPolicy
}

// AccessScope returns the deterministic [PageAccessScope] derived from t,
// matching the PostgreSQL GENERATED ALWAYS expression on website.pages.
func (t PageType) AccessScope() PageAccessScope {
	if t.IsSystemPage() {
		return PageAccessScopePublic
	}
	return PageAccessScopeAuthenticatedRBAC
}

// SystemSlug returns the locked canonical slug for protected system page types,
// or ("", false) for CUSTOM_STATIC pages.
func (t PageType) SystemSlug() (string, bool) {
	switch t {
	case PageTypeLandingPage:
		return "landing", true
	case PageTypeImprint:
		return "imprint", true
	case PageTypePrivacyPolicy:
		return "privacy", true
	default:
		return "", false
	}
}

// ParsePageType parses a canonical uppercase [PageType] string.
func ParsePageType(raw string) (PageType, error) {
	t := PageType(strings.ToUpper(strings.TrimSpace(raw)))
	if !t.IsValid() {
		return "", fmt.Errorf("%w: invalid page type %q", ErrInvalidArgument, raw)
	}
	return t, nil
}

// PublicSystemPageType restricts unauthenticated public static-page retrieval
// strictly to the three protected public webpages allowed by ADR-0013.
type PublicSystemPageType string

const (
	// PublicSystemPageLandingPage selects the Landing Page (/).
	PublicSystemPageLandingPage PublicSystemPageType = "LANDING_PAGE"

	// PublicSystemPageImprint selects the Imprint (/imprint).
	PublicSystemPageImprint PublicSystemPageType = "IMPRINT"

	// PublicSystemPagePrivacyPolicy selects the Privacy Policy (/privacy).
	PublicSystemPagePrivacyPolicy PublicSystemPageType = "PRIVACY_POLICY"
)

// IsValid reports whether t is one of the three protected public system page selectors.
func (t PublicSystemPageType) IsValid() bool {
	switch t {
	case PublicSystemPageLandingPage, PublicSystemPageImprint, PublicSystemPagePrivacyPolicy:
		return true
	default:
		return false
	}
}

// ToPageType converts t to its corresponding [PageType].
func (t PublicSystemPageType) ToPageType() PageType {
	return PageType(t)
}

// PageAccessScope classifies whether a page is publicly visible (strictly the
// 3 system pages) or gated behind login + RBAC (all custom pages).
type PageAccessScope string

const (
	// PageAccessScopePublic indicates one of /, /imprint, or /privacy.
	PageAccessScopePublic PageAccessScope = "PUBLIC"

	// PageAccessScopeAuthenticatedRBAC indicates an authenticated /pages/:slug page.
	PageAccessScopeAuthenticatedRBAC PageAccessScope = "AUTHENTICATED_RBAC"
)

// IsValid reports whether s is a valid [PageAccessScope].
func (s PageAccessScope) IsValid() bool {
	return s == PageAccessScopePublic || s == PageAccessScopeAuthenticatedRBAC
}

// String returns the canonical uppercase identifier for s.
func (s PageAccessScope) String() string {
	return string(s)
}

// ParsePageAccessScope parses a canonical uppercase [PageAccessScope] string.
func ParsePageAccessScope(raw string) (PageAccessScope, error) {
	s := PageAccessScope(strings.ToUpper(strings.TrimSpace(raw)))
	if !s.IsValid() {
		return "", fmt.Errorf("%w: invalid page access scope %q", ErrInvalidArgument, raw)
	}
	return s, nil
}

// PageRevisionStatus enumerates the lifecycle states of a website.page_revisions row.
type PageRevisionStatus string

const (
	// PageRevisionStatusDraft identifies an editable unpublished editorial draft.
	PageRevisionStatusDraft PageRevisionStatus = "DRAFT"

	// PageRevisionStatusPublished identifies a permanently sealed immutable revision.
	PageRevisionStatusPublished PageRevisionStatus = "PUBLISHED"
)

// IsValid reports whether s is a valid [PageRevisionStatus].
func (s PageRevisionStatus) IsValid() bool {
	return s == PageRevisionStatusDraft || s == PageRevisionStatusPublished
}

// String returns the canonical uppercase identifier for s.
func (s PageRevisionStatus) String() string {
	return string(s)
}

// ParsePageRevisionStatus parses a canonical uppercase [PageRevisionStatus] string.
func ParsePageRevisionStatus(raw string) (PageRevisionStatus, error) {
	s := PageRevisionStatus(strings.ToUpper(strings.TrimSpace(raw)))
	if !s.IsValid() {
		return "", fmt.Errorf("%w: invalid page revision status %q", ErrInvalidArgument, raw)
	}
	return s, nil
}

// PortalWidgetKey enumerates the closed allow-list of buffered /portal/*
// service-result snapshot keys stored in website.service_result_snapshots.
type PortalWidgetKey string

const (
	// PortalWidgetWorldChatDirectory represents /portal/worlds (PLAYER | GAME_MASTER).
	PortalWidgetWorldChatDirectory PortalWidgetKey = "world_chat_directory"

	// PortalWidgetPopulationStats represents /portal/statistics (PLAYER | GAME_MASTER | SCIENTIST).
	PortalWidgetPopulationStats PortalWidgetKey = "population_stats"

	// PortalWidgetCommunityAlmanacs represents /portal/almanacs (PLAYER | GAME_MASTER).
	PortalWidgetCommunityAlmanacs PortalWidgetKey = "community_almanacs"

	// PortalWidgetCodexStats represents /portal/codex (PLAYER | GAME_MASTER).
	PortalWidgetCodexStats PortalWidgetKey = "codex_stats"

	// PortalWidgetPlatformStatus represents /portal/status (any authenticated ACTIVE role).
	PortalWidgetPlatformStatus PortalWidgetKey = "platform_status"
)

// IsValid reports whether k is a defined [PortalWidgetKey].
func (k PortalWidgetKey) IsValid() bool {
	switch k {
	case PortalWidgetWorldChatDirectory,
		PortalWidgetPopulationStats,
		PortalWidgetCommunityAlmanacs,
		PortalWidgetCodexStats,
		PortalWidgetPlatformStatus:
		return true
	default:
		return false
	}
}

// String returns the canonical lowercase widget key stored in PostgreSQL.
func (k PortalWidgetKey) String() string {
	return string(k)
}

// ParsePortalWidgetKey parses a canonical lowercase [PortalWidgetKey].
func ParsePortalWidgetKey(raw string) (PortalWidgetKey, error) {
	k := PortalWidgetKey(strings.ToLower(strings.TrimSpace(raw)))
	if !k.IsValid() {
		return "", fmt.Errorf("%w: invalid portal widget key %q", ErrInvalidArgument, raw)
	}
	return k, nil
}

// AllowedRolePolicy returns the canonical set of RBAC roles permitted to view k
// under ADR-0013 §1 and ADR-0015 (enforcing SYSTEM_ADMIN single-role exclusivity
// and SCIENTIST non-gameplay isolation).
func (k PortalWidgetKey) AllowedRolePolicy() []Role {
	switch k {
	case PortalWidgetWorldChatDirectory, PortalWidgetCommunityAlmanacs, PortalWidgetCodexStats:
		return []Role{RolePlayer, RoleGameMaster}
	case PortalWidgetPopulationStats:
		return []Role{RolePlayer, RoleGameMaster, RoleScientist}
	case PortalWidgetPlatformStatus:
		return []Role{RolePlayer, RoleGameMaster, RoleSystemAdmin, RoleScientist}
	default:
		return nil
	}
}

// IsRoleAllowed reports whether role may view k according to [PortalWidgetKey.AllowedRolePolicy].
func (k PortalWidgetKey) IsRoleAllowed(role Role) bool {
	return slices.Contains(k.AllowedRolePolicy(), role)
}
