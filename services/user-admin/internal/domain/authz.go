// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"fmt"
	"strings"
)

// AuthorizationAction identifies a discrete platform capability evaluated
// synchronously by AuthorizationService.AuthorizeAction across edge
// gateways, frontend services, and backend domain microservices (ADR-0010,
// ADR-0013, ADR-0015, ADR-0016, ADR-0018, ADR-0019, ADR-0025).
type AuthorizationAction string

const (
	// AuthActionWebsiteReadCustomPage authorizes authenticated access to /pages/:slug.
	AuthActionWebsiteReadCustomPage AuthorizationAction = "WEBSITE_READ_CUSTOM_PAGE"

	// AuthActionWebsiteAdminMutate authorizes SYSTEM_ADMIN edits on /admin/website/*.
	AuthActionWebsiteAdminMutate AuthorizationAction = "WEBSITE_ADMIN_MUTATE"

	// AuthActionPortalViewWorlds authorizes authenticated PLAYER/GAME_MASTER access to /portal/worlds.
	AuthActionPortalViewWorlds AuthorizationAction = "PORTAL_VIEW_WORLDS"

	// AuthActionPortalViewStatistics authorizes PLAYER/GAME_MASTER/SCIENTIST access to /portal/statistics.
	AuthActionPortalViewStatistics AuthorizationAction = "PORTAL_VIEW_STATISTICS"

	// AuthActionPortalViewAlmanacs authorizes PLAYER/GAME_MASTER access to /portal/almanacs and /portal/codex.
	AuthActionPortalViewAlmanacs AuthorizationAction = "PORTAL_VIEW_ALMANACS"

	// AuthActionPortalViewStatus authorizes authenticated ACTIVE access to /portal/status.
	AuthActionPortalViewStatus AuthorizationAction = "PORTAL_VIEW_STATUS"

	// AuthActionStatsReadObservatory authorizes SCIENTIST-only access to /science/* and stats-* queries.
	AuthActionStatsReadObservatory AuthorizationAction = "STATS_READ_OBSERVATORY"

	// AuthActionStatsExportAggregate authorizes SCIENTIST-only aggregate dataset exports on /science/exports/*.
	AuthActionStatsExportAggregate AuthorizationAction = "STATS_EXPORT_AGGREGATE"

	// AuthActionSheetReadCharacter authorizes reading a character sheet (owner or Group member/managing GM).
	AuthActionSheetReadCharacter AuthorizationAction = "SHEET_READ_CHARACTER"

	// AuthActionLineageReadOwned authorizes Player lineage and family-tree reads (/sheets/lineage*, /sheets/:id/children).
	AuthActionLineageReadOwned AuthorizationAction = "LINEAGE_READ_OWNED"

	// AuthActionLineageReadGroup authorizes managing-GM supervisory lineage reads scoped to Group G (/gm/groups/:id/lineage).
	AuthActionLineageReadGroup AuthorizationAction = "LINEAGE_READ_GROUP"

	// AuthActionCharacterTransferMutate authorizes Player-to-Player transfer initiate/prolong/accept/decline/cancel (/sheets/transfers*).
	AuthActionCharacterTransferMutate AuthorizationAction = "CHARACTER_TRANSFER_MUTATE"

	// AuthActionCharacterTransferRevert authorizes managing-GM transfer reversal strictly while Group G is not ARCHIVED.
	AuthActionCharacterTransferRevert AuthorizationAction = "CHARACTER_TRANSFER_REVERT"

	// AuthActionProgressionAccess authorizes PLAYER/GAME_MASTER access to AD&D class progression (/sheets/progression*, /gm/progression).
	AuthActionProgressionAccess AuthorizationAction = "PROGRESSION_ACCESS"

	// AuthActionGMCampaignManage authorizes managing-GM Group controls, NPC generation/activation, and RP triggers.
	AuthActionGMCampaignManage AuthorizationAction = "GM_CAMPAIGN_MANAGE"

	// AuthActionChatParticipate authorizes PLAYER/GAME_MASTER access to World, Group, and DM chat (/chat/*, wss://).
	AuthActionChatParticipate AuthorizationAction = "CHAT_PARTICIPATE"

	// AuthActionChatModerateGroup authorizes managing-GM moderation inside their own Group Chat.
	AuthActionChatModerateGroup AuthorizationAction = "CHAT_MODERATE_GROUP"

	// AuthActionSysAdminExecuteAction authorizes MFA-verified SYSTEM_ADMIN predefined operations (ADR-0016 READ_ONLY/OPERATIONAL_MUTATION).
	AuthActionSysAdminExecuteAction AuthorizationAction = "SYSADMIN_EXECUTE_ACTION"

	// AuthActionSysAdminExecuteHighImpact authorizes Tier H SysAdmin actions requiring fresh <= 300s MFA step-up (ADR-0016).
	AuthActionSysAdminExecuteHighImpact AuthorizationAction = "SYSADMIN_EXECUTE_HIGH_IMPACT"

	// AuthActionSheetMutate authorizes owning-Player lifestyle/medication toggles or managing-GM weight/health edits.
	AuthActionSheetMutate AuthorizationAction = "SHEET_MUTATE"

	// AuthActionEcoStatusView authorizes authenticated Eco Modus readiness polling on /eco/status (ADR-0018).
	AuthActionEcoStatusView AuthorizationAction = "ECO_STATUS_VIEW"

	// AuthActionGMPromotionManage authorizes PLAYER requests on /account/gm-promotion or GAME_MASTER reviews on /gm/promotions.
	AuthActionGMPromotionManage AuthorizationAction = "GM_PROMOTION_MANAGE"

	// AuthActionAdminUsersManage authorizes MFA-verified SYSTEM_ADMIN governance on /admin/users/*.
	AuthActionAdminUsersManage AuthorizationAction = "ADMIN_USERS_MANAGE"

	// AuthActionGdprSelfService authorizes authenticated EU GDPR self-service on /account/privacy* (incl. PRIVACY_ONLY scope).
	AuthActionGdprSelfService AuthorizationAction = "GDPR_SELF_SERVICE"

	// AuthActionGdprAdminManage authorizes MFA-verified SYSTEM_ADMIN GDPR DSR oversight requiring fresh <= 300s MFA step-up (ADR-0025).
	AuthActionGdprAdminManage AuthorizationAction = "GDPR_ADMIN_MANAGE"

	// AuthActionStatsChangeRequestSubmit authorizes SCIENTIST-only literature-cited Research Change-Request submissions on /science/change-requests* (ADR-0015).
	AuthActionStatsChangeRequestSubmit AuthorizationAction = "STATS_CHANGE_REQUEST_SUBMIT"

	// AuthActionStatsChangeRequestReview authorizes MFA-verified SYSTEM_ADMIN triage and release status updates on /admin/science-requests* requiring fresh <= 300s MFA step-up (ADR-0015).
	AuthActionStatsChangeRequestReview AuthorizationAction = "STATS_CHANGE_REQUEST_REVIEW"
)

// AllAuthorizationActions returns every defined [AuthorizationAction] in
// canonical order for exhaustive validation and matrix tests.
func AllAuthorizationActions() []AuthorizationAction {
	return []AuthorizationAction{
		AuthActionWebsiteReadCustomPage,
		AuthActionWebsiteAdminMutate,
		AuthActionPortalViewWorlds,
		AuthActionPortalViewStatistics,
		AuthActionPortalViewAlmanacs,
		AuthActionPortalViewStatus,
		AuthActionStatsReadObservatory,
		AuthActionStatsExportAggregate,
		AuthActionSheetReadCharacter,
		AuthActionLineageReadOwned,
		AuthActionLineageReadGroup,
		AuthActionCharacterTransferMutate,
		AuthActionCharacterTransferRevert,
		AuthActionProgressionAccess,
		AuthActionGMCampaignManage,
		AuthActionChatParticipate,
		AuthActionChatModerateGroup,
		AuthActionSysAdminExecuteAction,
		AuthActionSysAdminExecuteHighImpact,
		AuthActionSheetMutate,
		AuthActionEcoStatusView,
		AuthActionGMPromotionManage,
		AuthActionAdminUsersManage,
		AuthActionGdprSelfService,
		AuthActionGdprAdminManage,
		AuthActionStatsChangeRequestSubmit,
		AuthActionStatsChangeRequestReview,
	}
}

// IsValid reports whether a is a defined [AuthorizationAction].
func (a AuthorizationAction) IsValid() bool {
	switch a {
	case AuthActionWebsiteReadCustomPage,
		AuthActionWebsiteAdminMutate,
		AuthActionPortalViewWorlds,
		AuthActionPortalViewStatistics,
		AuthActionPortalViewAlmanacs,
		AuthActionPortalViewStatus,
		AuthActionStatsReadObservatory,
		AuthActionStatsExportAggregate,
		AuthActionSheetReadCharacter,
		AuthActionLineageReadOwned,
		AuthActionLineageReadGroup,
		AuthActionCharacterTransferMutate,
		AuthActionCharacterTransferRevert,
		AuthActionProgressionAccess,
		AuthActionGMCampaignManage,
		AuthActionChatParticipate,
		AuthActionChatModerateGroup,
		AuthActionSysAdminExecuteAction,
		AuthActionSysAdminExecuteHighImpact,
		AuthActionSheetMutate,
		AuthActionEcoStatusView,
		AuthActionGMPromotionManage,
		AuthActionAdminUsersManage,
		AuthActionGdprSelfService,
		AuthActionGdprAdminManage,
		AuthActionStatsChangeRequestSubmit,
		AuthActionStatsChangeRequestReview:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase identifier for a.
func (a AuthorizationAction) String() string {
	return string(a)
}

// ParseAuthorizationAction parses and normalizes a raw [AuthorizationAction] string.
func ParseAuthorizationAction(raw string) (AuthorizationAction, error) {
	a := AuthorizationAction(strings.ToUpper(strings.TrimSpace(raw)))
	if !a.IsValid() {
		return "", fmt.Errorf("%w: invalid authorization action %q", ErrInvalidArgument, raw)
	}
	return a, nil
}

// PermitsPrivacyOnlyScope reports whether a is permitted for GDPR Art. 18
// RESTRICTED and Art. 17 ERASURE_PENDING accounts confined to PRIVACY_ONLY
// sessions (strictly AUTHORIZATION_ACTION_GDPR_SELF_SERVICE; ADR-0025).
func (a AuthorizationAction) PermitsPrivacyOnlyScope() bool {
	return a == AuthActionGdprSelfService
}

// RequiresFreshMFAStepUp reports whether a intrinsically mandates a fresh
// <= 300s MFA step-up verification (ADR-0016 Tier H SysAdmin, ADR-0025
// administrative GDPR oversight, and ADR-0015 research change-request review).
func (a AuthorizationAction) RequiresFreshMFAStepUp() bool {
	return a == AuthActionSysAdminExecuteHighImpact ||
		a == AuthActionGdprAdminManage ||
		a == AuthActionStatsChangeRequestReview
}

// RequiresAdminMFA reports whether a is a privileged SYSTEM_ADMIN action
// governed by REQUIRE_ADMIN_MFA.
func (a AuthorizationAction) RequiresAdminMFA() bool {
	switch a {
	case AuthActionWebsiteAdminMutate,
		AuthActionSysAdminExecuteAction,
		AuthActionSysAdminExecuteHighImpact,
		AuthActionAdminUsersManage,
		AuthActionGdprAdminManage,
		AuthActionStatsChangeRequestReview:
		return true
	default:
		return false
	}
}

// RequiresGMMFA reports whether a is a privileged GAME_MASTER campaign or
// governance action governed by REQUIRE_GM_MFA.
func (a AuthorizationAction) RequiresGMMFA() bool {
	switch a {
	case AuthActionLineageReadGroup,
		AuthActionCharacterTransferRevert,
		AuthActionGMCampaignManage,
		AuthActionChatModerateGroup,
		AuthActionGMPromotionManage:
		return true
	default:
		return false
	}
}

// RequiresScientistMFA reports whether a is a SCIENTIST research observatory,
// dataset export, or change-request submission action governed by
// REQUIRE_SCIENTIST_MFA (ADR-0015).
func (a AuthorizationAction) RequiresScientistMFA() bool {
	return a == AuthActionStatsReadObservatory ||
		a == AuthActionStatsExportAggregate ||
		a == AuthActionStatsChangeRequestSubmit
}

// RequiresGroupID reports whether a is inherently scoped to a specific campaign
// Group G and therefore requires a non-nil group_id.
func (a AuthorizationAction) RequiresGroupID() bool {
	switch a {
	case AuthActionLineageReadGroup,
		AuthActionCharacterTransferRevert,
		AuthActionChatModerateGroup:
		return true
	default:
		return false
	}
}

// SimulationScope distinguishes in-Group GM-initiated simulations from
// off-Group mutual-parent Player standalone simulations (Concept §2.10).
type SimulationScope string

const (
	// SimulationScopeGroup represents a GM-only simulation inside an ACTIVE Group.
	SimulationScopeGroup SimulationScope = "GROUP"

	// SimulationScopePlayerStandalone represents an off-Group simulation between two characters owned by the same Player.
	SimulationScopePlayerStandalone SimulationScope = "PLAYER_STANDALONE"
)

// AllSimulationScopes returns all valid [SimulationScope] values.
func AllSimulationScopes() []SimulationScope {
	return []SimulationScope{
		SimulationScopeGroup,
		SimulationScopePlayerStandalone,
	}
}

// IsValid reports whether s is a defined [SimulationScope].
func (s SimulationScope) IsValid() bool {
	return s == SimulationScopeGroup || s == SimulationScopePlayerStandalone
}

// String returns the canonical uppercase identifier for s.
func (s SimulationScope) String() string {
	return string(s)
}

// ParseSimulationScope parses and normalizes a raw [SimulationScope] string.
func ParseSimulationScope(raw string) (SimulationScope, error) {
	s := SimulationScope(strings.ToUpper(strings.TrimSpace(raw)))
	if !s.IsValid() {
		return "", fmt.Errorf("%w: invalid simulation scope %q", ErrInvalidArgument, raw)
	}
	return s, nil
}
