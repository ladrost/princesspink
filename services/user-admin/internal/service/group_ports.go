// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

// GroupGovernanceStore defines the reusable transactional Group governance
// primitives shared with RoleGovernanceService (P1-14) and GdprService (P1-24)
// for pausing ACTIVE Groups when a GM loses privileges, reassigning a new GM,
// or archiving a PAUSED_NO_GM Group with PostgreSQL 19 RETURNING OLD, NEW
// audit capture (ADR-0010, ADR-0025).
type GroupGovernanceStore interface {
	PauseActiveGroupsForGM(ctx context.Context, db repository.DBTX, gmUserID uuid.UserID, now time.Time) ([]repository.GroupTransition, error)
	ReassignPausedGroupGM(ctx context.Context, db repository.DBTX, groupID uuid.GroupID, newGMUserID uuid.UserID, now time.Time) (repository.GroupTransition, error)
	ArchivePausedGroup(ctx context.Context, db repository.DBTX, groupID uuid.GroupID, now time.Time) (repository.GroupTransition, error)
	CountActiveGroups(ctx context.Context, db repository.DBTX) (int64, error)
}

// GroupStore defines the consumer-side persistence boundary required by
// [GroupService] across user_admin.groups, user_admin.group_memberships, and
// user_admin.group_invitations (ADR-0010).
type GroupStore interface {
	GroupGovernanceStore

	CreateGroup(ctx context.Context, db repository.DBTX, group domain.Group) (domain.Group, error)
	GetGroupByID(ctx context.Context, db repository.DBTX, groupID uuid.GroupID) (domain.Group, error)
	GetGroupByIDForUpdate(ctx context.Context, db repository.DBTX, groupID uuid.GroupID) (domain.Group, error)
	ListGroupsForUser(ctx context.Context, db repository.DBTX, userID uuid.UserID, statusFilter *domain.GroupStatus, cursor *uuid.GroupID, pageSize int) ([]domain.Group, *uuid.GroupID, bool, error)
	UpdateGroupConfig(ctx context.Context, db repository.DBTX, groupID uuid.GroupID, name string, simStartDate *domain.SimDate, cfg domain.SimulationConfig, now time.Time) (repository.GroupTransition, error)
	StartGroup(ctx context.Context, db repository.DBTX, groupID uuid.GroupID, simStartDate domain.SimDate, now time.Time) (repository.GroupTransition, error)
	ArchiveGroup(ctx context.Context, db repository.DBTX, groupID uuid.GroupID, now time.Time) (repository.GroupTransition, error)

	CreateMembership(ctx context.Context, db repository.DBTX, m domain.GroupMembership) (domain.GroupMembership, error)
	GetActiveMembership(ctx context.Context, db repository.DBTX, groupID uuid.GroupID, userID uuid.UserID) (domain.GroupMembership, error)
	GetActiveMembershipForUpdate(ctx context.Context, db repository.DBTX, groupID uuid.GroupID, userID uuid.UserID) (domain.GroupMembership, error)
	ListActiveMembers(ctx context.Context, db repository.DBTX, groupID uuid.GroupID, cursor *uuid.UUID, pageSize int) ([]domain.GroupMembership, *uuid.UUID, bool, error)
	ListAllActiveMembersForUpdate(ctx context.Context, db repository.DBTX, groupID uuid.GroupID) ([]domain.GroupMembership, error)
	SelectCharacter(ctx context.Context, db repository.DBTX, groupID uuid.GroupID, userID uuid.UserID, charID uuid.CharacterID, lockSelection bool, now time.Time) (repository.MembershipTransition, error)
	LockPlayerCharacterSelections(ctx context.Context, db repository.DBTX, groupID uuid.GroupID, lockedAt time.Time) (int64, error)
	RemoveMembership(ctx context.Context, db repository.DBTX, groupID uuid.GroupID, userID uuid.UserID, removedAt time.Time) (repository.MembershipTransition, error)
	TransferCharacterSeat(ctx context.Context, db repository.DBTX, groupID uuid.GroupID, charID uuid.CharacterID, fromUserID uuid.UserID, toUserID uuid.UserID, isActiveGroup bool, now time.Time) ([]repository.MembershipTransition, error)

	CreateInvitation(ctx context.Context, db repository.DBTX, inv domain.GroupInvitation, tokenHash []byte) (domain.GroupInvitation, error)
	ConsumeInvitationByTokenHash(ctx context.Context, db repository.DBTX, tokenHash []byte, acceptingUserID uuid.UserID, now time.Time) (domain.GroupInvitation, error)
	RevokePendingInvitationsForGroup(ctx context.Context, db repository.DBTX, groupID uuid.GroupID) (int64, error)
}

// Compile-time compliance assertions for [repository.GroupRepository].
var (
	_ GroupGovernanceStore = (*repository.GroupRepository)(nil)
	_ GroupStore           = (*repository.GroupRepository)(nil)
)
