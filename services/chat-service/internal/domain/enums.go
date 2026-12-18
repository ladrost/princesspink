// SPDX-License-Identifier: BSD-3-Clause

package domain

// Role enumerates PrincessPink platform authorization roles (ADR-0010, ADR-0015).
type Role string

const (
	// RolePlayer identifies standard campaign players.
	RolePlayer Role = "PLAYER"

	// RoleGameMaster identifies campaign Game Masters.
	RoleGameMaster Role = "GAME_MASTER"

	// RoleSystemAdmin identifies exclusive Technical System Administrators.
	RoleSystemAdmin Role = "SYSTEM_ADMIN"

	// RoleScientist identifies read-only Biology Scientist observatory accounts.
	RoleScientist Role = "SCIENTIST"
)

// IsValid reports whether r is a recognized platform RBAC role.
func (r Role) IsValid() bool {
	switch r {
	case RolePlayer, RoleGameMaster, RoleSystemAdmin, RoleScientist:
		return true
	default:
		return false
	}
}

// ChannelType classifies chat channels in chat.channels (ADR-0002).
type ChannelType string

const (
	// ChannelTypeGlobal identifies a World Chat Server's public GLOBAL channel.
	ChannelTypeGlobal ChannelType = "GLOBAL"

	// ChannelTypeGroup identifies a private Group Chat channel.
	ChannelTypeGroup ChannelType = "GROUP"

	// ChannelTypeDirect identifies a private 1-to-1 Direct Message channel.
	ChannelTypeDirect ChannelType = "DIRECT"
)

// IsValid reports whether c is a supported channel type.
func (c ChannelType) IsValid() bool {
	switch c {
	case ChannelTypeGlobal, ChannelTypeGroup, ChannelTypeDirect:
		return true
	default:
		return false
	}
}

// MessageKind classifies chat message semantics in chat.messages.
type MessageKind string

const (
	// MessageKindText identifies standard Player/GM chat prose.
	MessageKindText MessageKind = "USER_TEXT"

	// MessageKindSystemNotice identifies non-explicit system clock or campaign notices.
	MessageKindSystemNotice MessageKind = "SYSTEM_NOTICE"

	// MessageKindTabletopEvent identifies non-explicit AD&D d20 / RPG event cards.
	MessageKindTabletopEvent MessageKind = "TABLETOP_EVENT_CARD"
)

// IsValid reports whether k is a supported message kind.
func (k MessageKind) IsValid() bool {
	switch k {
	case MessageKindText, MessageKindSystemNotice, MessageKindTabletopEvent:
		return true
	default:
		return false
	}
}

// BlockScope defines whether a user_blocks entry suppresses DMs or locally mutes messages.
type BlockScope string

const (
	// BlockScopeBlock suppresses DMs bidirectionally and hides incoming messages globally.
	BlockScopeBlock BlockScope = "BLOCK"

	// BlockScopeMute hides incoming messages locally across World Chat Servers.
	BlockScopeMute BlockScope = "MUTE"
)

// IsValid reports whether s is a supported block scope.
func (s BlockScope) IsValid() bool {
	switch s {
	case BlockScopeBlock, BlockScopeMute:
		return true
	default:
		return false
	}
}

// ModerationAction classifies immutable audit actions in chat.moderation_logs.
type ModerationAction string

const (
	// ModerationActionRedactMessage marks a Group-GM message redaction.
	ModerationActionRedactMessage ModerationAction = "REDACT_MESSAGE"

	// ModerationActionMuteInGroup marks a Group-GM user mute action.
	ModerationActionMuteInGroup ModerationAction = "MUTE_IN_GROUP"

	// ModerationActionReportContent marks a Player or GM safety report.
	ModerationActionReportContent ModerationAction = "REPORT_CONTENT"

	// ModerationActionFilterRejected marks an automated content-safety rejection.
	ModerationActionFilterRejected ModerationAction = "FILTER_REJECTED"
)

// IsValid reports whether a is a supported moderation action.
func (a ModerationAction) IsValid() bool {
	switch a {
	case ModerationActionRedactMessage,
		ModerationActionMuteInGroup,
		ModerationActionReportContent,
		ModerationActionFilterRejected:
		return true
	default:
		return false
	}
}

// WorldServerCategory classifies World Chat Server topical affinity (ADR-0002).
type WorldServerCategory string

const (
	// WorldServerCategoryGeneral identifies general community discussion realms.
	WorldServerCategoryGeneral WorldServerCategory = "GENERAL"

	// WorldServerCategoryRoleplay identifies tabletop RPG coordination realms.
	WorldServerCategoryRoleplay WorldServerCategory = "ROLEPLAY"

	// WorldServerCategoryScience identifies genetics and lineage science realms.
	WorldServerCategoryScience WorldServerCategory = "SCIENCE"

	// WorldServerCategoryNewcomer identifies beginner-friendly realms.
	WorldServerCategoryNewcomer WorldServerCategory = "NEWCOMER"
)

// WorldServerStatus represents operational availability of a World Chat Server.
type WorldServerStatus string

const (
	// WorldServerStatusOnline indicates normal availability below high-load thresholds.
	WorldServerStatusOnline WorldServerStatus = "ONLINE"

	// WorldServerStatusHighLoad indicates elevated occupancy while still joinable.
	WorldServerStatusHighLoad WorldServerStatus = "HIGH_LOAD"

	// WorldServerStatusFull indicates active occupancy reached max_capacity.
	WorldServerStatusFull WorldServerStatus = "FULL"

	// WorldServerStatusMaintenance indicates temporary operator maintenance lockout.
	WorldServerStatusMaintenance WorldServerStatus = "MAINTENANCE"

	// WorldServerStatusDraining indicates graceful shutdown draining before maintenance.
	WorldServerStatusDraining WorldServerStatus = "DRAINING"
)

// IsEligibleForSwitch reports whether players may enter or switch onto a server
// in status s provided active_occupancy < max_capacity.
func (s WorldServerStatus) IsEligibleForSwitch() bool {
	return s == WorldServerStatusOnline || s == WorldServerStatusHighLoad
}

// PopulationBand abstracts server occupancy without exposing exact per-user counts.
type PopulationBand string

const (
	// PopulationBandLow represents < 25% capacity utilization.
	PopulationBandLow PopulationBand = "LOW"

	// PopulationBandMedium represents 25%–70% capacity utilization.
	PopulationBandMedium PopulationBand = "MEDIUM"

	// PopulationBandHigh represents > 70% capacity utilization below capacity.
	PopulationBandHigh PopulationBand = "HIGH"

	// PopulationBandFull represents >= 100% capacity utilization.
	PopulationBandFull PopulationBand = "FULL"
)

// GroupStatus mirrors user-admin campaign Group lifecycle statuses.
type GroupStatus string

const (
	// GroupStatusLobby indicates a Group before simulation clock start.
	GroupStatusLobby GroupStatus = "LOBBY"

	// GroupStatusActive indicates an active running or pause-able campaign Group.
	GroupStatusActive GroupStatus = "ACTIVE"

	// GroupStatusPausedNoGM indicates a Group awaiting replacement Game Master assignment.
	GroupStatusPausedNoGM GroupStatus = "PAUSED_NO_GM"

	// GroupStatusArchived indicates an ended read-only campaign Group.
	GroupStatusArchived GroupStatus = "ARCHIVED"
)
