// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

const (
	groupsTableName           = "groups"
	groupsNameCol             = "name_enc"
	groupsConfigCol           = "simulation_config"
	gmPrivateNotesJSONPointer = "/gm_private_notes"
)

// GroupAuditState captures the strictly non-PII structural snapshot of a
// user_admin.groups row returned by PostgreSQL 19 RETURNING OLD, NEW clauses
// (ADR-0001, ADR-0010, ADR-0025). It intentionally excludes campaign names and
// GM private notes so audit_logs never stores free-form text or PII.
type GroupAuditState struct {
	// GroupID is the campaign Group UUIDv7.
	GroupID uuid.GroupID

	// GameMasterID is the managing GAME_MASTER user UUIDv7.
	GameMasterID uuid.UserID

	// Status is the Group lifecycle state (LOBBY, ACTIVE, PAUSED_NO_GM, ARCHIVED).
	Status domain.GroupStatus

	// SimStartDate is the optional simulated start date (YYYY-MM-DD in audit maps).
	SimStartDate *domain.SimDate
}

// ToAuditMap renders s into a zero-PII structural map accepted by [SanitizeAuditMap].
func (s GroupAuditState) ToAuditMap() map[string]any {
	m := map[string]any{
		"group_id":       s.GroupID.String(),
		"game_master_id": s.GameMasterID.String(),
		"status":         s.Status,
	}
	if s.SimStartDate != nil {
		m["sim_start_date"] = s.SimStartDate.FormatISO()
	}
	return m
}

// GroupTransition pairs the updated decrypted [domain.Group] with its atomic
// PostgreSQL 19 RETURNING OLD, NEW structural audit snapshots.
type GroupTransition struct {
	// Group is the post-mutation decrypted campaign Group record.
	Group domain.Group

	// Old is the pre-mutation structural audit snapshot.
	Old GroupAuditState

	// New is the post-mutation structural audit snapshot.
	New GroupAuditState
}

// MembershipAuditState captures the strictly non-PII structural snapshot of a
// user_admin.group_memberships row returned by PostgreSQL 19 RETURNING OLD, NEW.
type MembershipAuditState struct {
	// MembershipID is the group_memberships UUIDv7 primary key.
	MembershipID uuid.UUID

	// GroupID is the campaign Group UUIDv7.
	GroupID uuid.GroupID

	// UserID is the member user UUIDv7.
	UserID uuid.UserID

	// MemberRole is PLAYER or GAME_MASTER.
	MemberRole domain.GroupMemberRole

	// SelectedCharacterID is the member's single selected Character UUIDv7, if set.
	SelectedCharacterID *uuid.CharacterID

	// SelectionLockedAt records when the character selection locked, if set.
	SelectionLockedAt *time.Time

	// RemovedAt records when the membership ended, if removed.
	RemovedAt *time.Time
}

// ToAuditMap renders s into a zero-PII structural map accepted by [SanitizeAuditMap].
func (s MembershipAuditState) ToAuditMap() map[string]any {
	m := map[string]any{
		"membership_id": s.MembershipID.String(),
		"group_id":      s.GroupID.String(),
		"user_id":       s.UserID.String(),
		"member_role":   s.MemberRole,
	}
	if s.SelectedCharacterID != nil {
		m["selected_character_id"] = s.SelectedCharacterID.String()
	}
	if s.SelectionLockedAt != nil {
		m["selection_locked_at"] = s.SelectionLockedAt.UTC()
	}
	if s.RemovedAt != nil {
		m["removed_at"] = s.RemovedAt.UTC()
	}
	return m
}

// MembershipTransition pairs an updated [domain.GroupMembership] with its
// atomic PostgreSQL 19 RETURNING OLD, NEW structural audit snapshots.
type MembershipTransition struct {
	// Membership is the post-mutation membership row.
	Membership domain.GroupMembership

	// Old is the pre-mutation structural audit snapshot.
	Old MembershipAuditState

	// New is the post-mutation structural audit snapshot.
	New MembershipAuditState
}

// GroupRepository manages campaign Groups, Group memberships, single-use
// invitation tokens, and reusable Group governance transitions against
// user_admin.groups, user_admin.group_memberships, and
// user_admin.group_invitations (ADR-0001, ADR-0010, ADR-0024).
type GroupRepository struct {
	pool    DBTX
	keyRing *crypto.KeyRing
}

// NewGroupRepository constructs a [GroupRepository] backed by pool and the
// user_admin schema [crypto.KeyRing] used for Tier 2 name_enc and Tier 3
// simulation_config JSONB field encryption.
func NewGroupRepository(pool *pgxpool.Pool, keyRing *crypto.KeyRing) (*GroupRepository, error) {
	if pool == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return newGroupRepository(pool, keyRing)
}

func newGroupRepository(db DBTX, keyRing *crypto.KeyRing) (*GroupRepository, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	if keyRing == nil {
		return nil, fmt.Errorf("%w: schema key ring is nil", domain.ErrInvalidArgument)
	}
	return &GroupRepository{
		pool:    db,
		keyRing: keyRing,
	}, nil
}

// CreateGroup encrypts group.Name (Tier 2 ppenc1) and sensitive nested fields
// inside group.SimulationConfig (Tier 3 _ppenc JSONB) and inserts the row into
// user_admin.groups.
func (r *GroupRepository) CreateGroup(ctx context.Context, db DBTX, group domain.Group) (domain.Group, error) {
	if db == nil {
		db = r.pool
	}
	if group.ID.IsNil() || group.GameMasterID.IsNil() || !group.Status.IsValid() {
		return domain.Group{}, fmt.Errorf("%w: invalid group record", domain.ErrInvalidArgument)
	}
	nameEnc, err := r.sealGroupName(ctx, group.ID, group.Name)
	if err != nil {
		return domain.Group{}, err
	}
	cfgJSON, err := r.sealSimulationConfig(ctx, group.ID, group.SimulationConfig)
	if err != nil {
		return domain.Group{}, err
	}

	createdAt := group.CreatedAt.UTC()
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	updatedAt := group.UpdatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = createdAt
	}

	const insertSQL = `
		INSERT INTO user_admin.groups (
			id, name_enc, game_master_id, status, sim_start_date, simulation_config, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, name_enc, game_master_id, status, sim_start_date, simulation_config, created_at, updated_at
	`
	row := db.QueryRow(
		ctx,
		insertSQL,
		group.ID,
		nameEnc,
		group.GameMasterID,
		string(group.Status),
		simDateToPG(group.SimStartDate),
		cfgJSON,
		createdAt,
		updatedAt,
	)
	return r.scanGroup(ctx, row)
}

// GetGroupByID retrieves and decrypts a Group by its UUIDv7 primary key.
func (r *GroupRepository) GetGroupByID(ctx context.Context, db DBTX, groupID uuid.GroupID) (domain.Group, error) {
	return r.getGroup(ctx, db, groupID, false)
}

// GetGroupByIDForUpdate retrieves and row-locks (FOR UPDATE) a Group by its
// UUIDv7 primary key inside an active transaction.
func (r *GroupRepository) GetGroupByIDForUpdate(ctx context.Context, db DBTX, groupID uuid.GroupID) (domain.Group, error) {
	return r.getGroup(ctx, db, groupID, true)
}

func (r *GroupRepository) getGroup(ctx context.Context, db DBTX, groupID uuid.GroupID, forUpdate bool) (domain.Group, error) {
	if db == nil {
		db = r.pool
	}
	if groupID.IsNil() {
		return domain.Group{}, fmt.Errorf("%w: group_id must not be nil", domain.ErrInvalidArgument)
	}
	query := `
		SELECT id, name_enc, game_master_id, status, sim_start_date, simulation_config, created_at, updated_at
		FROM user_admin.groups
		WHERE id = $1
	`
	if forUpdate {
		query += " FOR UPDATE"
	}
	return r.scanGroup(ctx, db.QueryRow(ctx, query, groupID))
}

// ListGroupsForUser returns cursor-paginated Groups where userID is either the
// managing GAME_MASTER or holds an active membership (removed_at IS NULL),
// optionally filtered by statusFilter and ordered newest UUIDv7 first.
func (r *GroupRepository) ListGroupsForUser(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	statusFilter *domain.GroupStatus,
	cursor *uuid.GroupID,
	pageSize int,
) ([]domain.Group, *uuid.GroupID, bool, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return nil, nil, false, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	if pageSize < 1 {
		pageSize = 25
	}
	if pageSize > 100 {
		pageSize = 100
	}

	var statusParam *string
	if statusFilter != nil {
		if !statusFilter.IsValid() {
			return nil, nil, false, fmt.Errorf("%w: invalid group status filter", domain.ErrInvalidArgument)
		}
		s := string(*statusFilter)
		statusParam = &s
	}

	var cursorParam pgtype.UUID
	if cursor != nil {
		cursorParam = cursor.PgUUID()
	}

	const listSQL = `
		SELECT g.id, g.name_enc, g.game_master_id, g.status, g.sim_start_date, g.simulation_config, g.created_at, g.updated_at
		FROM user_admin.groups g
		WHERE (
			g.game_master_id = $1
			OR EXISTS (
				SELECT 1
				FROM user_admin.group_memberships m
				WHERE m.group_id = g.id
				  AND m.user_id = $1
				  AND m.removed_at IS NULL
			)
		)
		  AND ($2::text IS NULL OR g.status = $2)
		  AND ($3::uuid IS NULL OR g.id < $3)
		ORDER BY g.id DESC
		LIMIT $4
	`
	rows, err := db.Query(ctx, listSQL, userID, statusParam, cursorParam, pageSize+1)
	if err != nil {
		return nil, nil, false, fmt.Errorf("list groups for user: %w", MapPGError(err))
	}
	defer rows.Close()

	groups := make([]domain.Group, 0, pageSize)
	for rows.Next() {
		g, scanErr := r.scanGroup(ctx, rows)
		if scanErr != nil {
			return nil, nil, false, scanErr
		}
		groups = append(groups, g)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, false, fmt.Errorf("iterate groups for user: %w", MapPGError(err))
	}

	hasMore := len(groups) > pageSize
	if hasMore {
		groups = groups[:pageSize]
	}
	var nextCursor *uuid.GroupID
	if hasMore && len(groups) > 0 {
		lastID := groups[len(groups)-1].ID
		nextCursor = &lastID
	}
	return groups, nextCursor, hasMore, nil
}

// UpdateGroupConfig updates a non-ARCHIVED Group's encrypted name, optional
// preview sim_start_date, and validated simulation_config JSONB, capturing
// PostgreSQL 19 RETURNING OLD, NEW audit snapshots atomically.
func (r *GroupRepository) UpdateGroupConfig(
	ctx context.Context,
	db DBTX,
	groupID uuid.GroupID,
	name string,
	simStartDate *domain.SimDate,
	cfg domain.SimulationConfig,
	now time.Time,
) (GroupTransition, error) {
	if db == nil {
		db = r.pool
	}
	if groupID.IsNil() {
		return GroupTransition{}, fmt.Errorf("%w: group_id must not be nil", domain.ErrInvalidArgument)
	}
	nameEnc, err := r.sealGroupName(ctx, groupID, name)
	if err != nil {
		return GroupTransition{}, err
	}
	cfgJSON, err := r.sealSimulationConfig(ctx, groupID, cfg)
	if err != nil {
		return GroupTransition{}, err
	}

	const updateSQL = `
		UPDATE user_admin.groups
		SET name_enc = $2,
		    sim_start_date = $3,
		    simulation_config = $4,
		    updated_at = $5
		WHERE id = $1
		  AND status IN ('LOBBY', 'ACTIVE')
		RETURNING
			OLD.game_master_id, OLD.status, OLD.sim_start_date,
			NEW.id, NEW.name_enc, NEW.game_master_id, NEW.status,
			NEW.sim_start_date, NEW.simulation_config, NEW.created_at, NEW.updated_at
	`
	tr, err := r.scanGroupTransition(ctx, db.QueryRow(ctx, updateSQL, groupID, nameEnc, simDateToPG(simStartDate), cfgJSON, now.UTC()))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return GroupTransition{}, r.classifyGroupTransitionFailure(ctx, db, groupID, "update_group_config")
		}
		return GroupTransition{}, err
	}
	return tr, nil
}

// StartGroup atomically transitions a LOBBY Group to ACTIVE with the mandatory
// simulated calendar start date, capturing PostgreSQL 19 RETURNING OLD, NEW.
func (r *GroupRepository) StartGroup(
	ctx context.Context,
	db DBTX,
	groupID uuid.GroupID,
	simStartDate domain.SimDate,
	now time.Time,
) (GroupTransition, error) {
	if db == nil {
		db = r.pool
	}
	if groupID.IsNil() {
		return GroupTransition{}, fmt.Errorf("%w: group_id must not be nil", domain.ErrInvalidArgument)
	}
	if err := simStartDate.Validate(); err != nil {
		return GroupTransition{}, err
	}

	const startSQL = `
		UPDATE user_admin.groups
		SET status = 'ACTIVE',
		    sim_start_date = $2,
		    updated_at = $3
		WHERE id = $1
		  AND status = 'LOBBY'
		RETURNING
			OLD.game_master_id, OLD.status, OLD.sim_start_date,
			NEW.id, NEW.name_enc, NEW.game_master_id, NEW.status,
			NEW.sim_start_date, NEW.simulation_config, NEW.created_at, NEW.updated_at
	`
	tr, err := r.scanGroupTransition(ctx, db.QueryRow(ctx, startSQL, groupID, simDateToPG(&simStartDate), now.UTC()))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return GroupTransition{}, r.classifyGroupTransitionFailure(ctx, db, groupID, "start_group")
		}
		return GroupTransition{}, err
	}
	return tr, nil
}

// ArchiveGroup atomically transitions a LOBBY or ACTIVE Group into terminal
// ARCHIVED status using PostgreSQL 19 RETURNING OLD, NEW.
//
// When archiving an unstarted LOBBY Group whose preview sim_start_date was
// still NULL, COALESCE populates the UTC archival date to satisfy PostgreSQL's
// chk_groups_start_date_required_after_lobby CHECK constraint while preserving
// any configured start date verbatim.
func (r *GroupRepository) ArchiveGroup(
	ctx context.Context,
	db DBTX,
	groupID uuid.GroupID,
	now time.Time,
) (GroupTransition, error) {
	if db == nil {
		db = r.pool
	}
	if groupID.IsNil() {
		return GroupTransition{}, fmt.Errorf("%w: group_id must not be nil", domain.ErrInvalidArgument)
	}
	fallbackDate := domain.SimDateFromTime(now.UTC())

	const archiveSQL = `
		UPDATE user_admin.groups
		SET status = 'ARCHIVED',
		    sim_start_date = COALESCE(sim_start_date, $2),
		    updated_at = $3
		WHERE id = $1
		  AND status IN ('LOBBY', 'ACTIVE')
		RETURNING
			OLD.game_master_id, OLD.status, OLD.sim_start_date,
			NEW.id, NEW.name_enc, NEW.game_master_id, NEW.status,
			NEW.sim_start_date, NEW.simulation_config, NEW.created_at, NEW.updated_at
	`
	tr, err := r.scanGroupTransition(ctx, db.QueryRow(ctx, archiveSQL, groupID, simDateToPG(&fallbackDate), now.UTC()))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return GroupTransition{}, r.classifyGroupTransitionFailure(ctx, db, groupID, "archive_group")
		}
		return GroupTransition{}, err
	}
	return tr, nil
}

// PauseActiveGroupsForGM atomically transitions every ACTIVE Group managed by
// gmUserID into PAUSED_NO_GM inside the caller's transaction, returning
// PostgreSQL 19 RETURNING OLD, NEW snapshots for each paused Group.
//
// This reusable governance primitive is invoked by RoleGovernanceService
// (RevokeGameMasterRole, BanUser) and GdprService (RestrictProcessing,
// RequestAccountErasure) in P1-14 and P1-24 (ADR-0010, ADR-0025).
func (r *GroupRepository) PauseActiveGroupsForGM(
	ctx context.Context,
	db DBTX,
	gmUserID uuid.UserID,
	now time.Time,
) ([]GroupTransition, error) {
	if db == nil {
		db = r.pool
	}
	if gmUserID.IsNil() {
		return nil, fmt.Errorf("%w: game_master_id must not be nil", domain.ErrInvalidArgument)
	}

	const pauseSQL = `
		UPDATE user_admin.groups
		SET status = 'PAUSED_NO_GM',
		    updated_at = $2
		WHERE game_master_id = $1
		  AND status = 'ACTIVE'
		RETURNING
			OLD.game_master_id, OLD.status, OLD.sim_start_date,
			NEW.id, NEW.name_enc, NEW.game_master_id, NEW.status,
			NEW.sim_start_date, NEW.simulation_config, NEW.created_at, NEW.updated_at
	`
	rows, err := db.Query(ctx, pauseSQL, gmUserID, now.UTC())
	if err != nil {
		return nil, fmt.Errorf("pause active groups for gm: %w", MapPGError(err))
	}
	defer rows.Close()

	transitions := make([]GroupTransition, 0)
	for rows.Next() {
		tr, scanErr := r.scanGroupTransition(ctx, rows)
		if scanErr != nil {
			return nil, scanErr
		}
		transitions = append(transitions, tr)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate paused groups for gm: %w", MapPGError(err))
	}
	return transitions, nil
}

// ReassignPausedGroupGM atomically reassigns a PAUSED_NO_GM Group to
// newGMUserID, restores status to ACTIVE, synchronizes the GAME_MASTER seat in
// user_admin.group_memberships, and returns PostgreSQL 19 RETURNING OLD, NEW
// snapshots ready for audit recording by RoleGovernanceService (P1-14).
func (r *GroupRepository) ReassignPausedGroupGM(
	ctx context.Context,
	db DBTX,
	groupID uuid.GroupID,
	newGMUserID uuid.UserID,
	now time.Time,
) (GroupTransition, error) {
	if db == nil {
		db = r.pool
	}
	if groupID.IsNil() || newGMUserID.IsNil() {
		return GroupTransition{}, fmt.Errorf("%w: group_id and new_gm_user_id must not be nil", domain.ErrInvalidArgument)
	}
	ts := now.UTC()

	const reassignSQL = `
		UPDATE user_admin.groups
		SET game_master_id = $2,
		    status = 'ACTIVE',
		    updated_at = $3
		WHERE id = $1
		  AND status = 'PAUSED_NO_GM'
		RETURNING
			OLD.game_master_id, OLD.status, OLD.sim_start_date,
			NEW.id, NEW.name_enc, NEW.game_master_id, NEW.status,
			NEW.sim_start_date, NEW.simulation_config, NEW.created_at, NEW.updated_at
	`
	tr, err := r.scanGroupTransition(ctx, db.QueryRow(ctx, reassignSQL, groupID, newGMUserID, ts))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return GroupTransition{}, r.classifyGroupTransitionFailure(ctx, db, groupID, "reassign_paused_group_gm")
		}
		return GroupTransition{}, err
	}

	if err := r.syncReassignedGMMembership(ctx, db, groupID, tr.Old.GameMasterID, newGMUserID, ts); err != nil {
		return GroupTransition{}, err
	}
	return tr, nil
}

func (r *GroupRepository) syncReassignedGMMembership(
	ctx context.Context,
	db DBTX,
	groupID uuid.GroupID,
	oldGMUserID uuid.UserID,
	newGMUserID uuid.UserID,
	now time.Time,
) error {
	if oldGMUserID != newGMUserID {
		const removeOldGMSQL = `
			UPDATE user_admin.group_memberships
			SET removed_at = $3
			WHERE group_id = $1
			  AND user_id = $2
			  AND member_role = 'GAME_MASTER'
			  AND removed_at IS NULL
		`
		if _, err := db.Exec(ctx, removeOldGMSQL, groupID, oldGMUserID, now); err != nil {
			return fmt.Errorf("remove former gm membership: %w", MapPGError(err))
		}
	}

	const promoteExistingSQL = `
		UPDATE user_admin.group_memberships
		SET member_role = 'GAME_MASTER',
		    selected_character_id = NULL,
		    selection_locked_at = NULL
		WHERE group_id = $1
		  AND user_id = $2
		  AND removed_at IS NULL
	`
	tag, err := db.Exec(ctx, promoteExistingSQL, groupID, newGMUserID)
	if err != nil {
		return fmt.Errorf("promote existing membership to gm: %w", MapPGError(err))
	}
	if tag.RowsAffected() > 0 {
		return nil
	}

	memID, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("generate reassigned gm membership id: %w", err)
	}
	_, err = r.CreateMembership(ctx, db, domain.GroupMembership{
		ID:         memID,
		GroupID:    groupID,
		UserID:     newGMUserID,
		MemberRole: domain.GroupMemberRoleGameMaster,
		JoinedAt:   now,
	})
	return err
}

// ArchivePausedGroup atomically transitions a PAUSED_NO_GM Group into terminal
// ARCHIVED status, revokes pending invitations, and returns PostgreSQL 19
// RETURNING OLD, NEW snapshots ready for audit recording by
// RoleGovernanceService (P1-14).
func (r *GroupRepository) ArchivePausedGroup(
	ctx context.Context,
	db DBTX,
	groupID uuid.GroupID,
	now time.Time,
) (GroupTransition, error) {
	if db == nil {
		db = r.pool
	}
	if groupID.IsNil() {
		return GroupTransition{}, fmt.Errorf("%w: group_id must not be nil", domain.ErrInvalidArgument)
	}

	const archivePausedSQL = `
		UPDATE user_admin.groups
		SET status = 'ARCHIVED',
		    updated_at = $2
		WHERE id = $1
		  AND status = 'PAUSED_NO_GM'
		RETURNING
			OLD.game_master_id, OLD.status, OLD.sim_start_date,
			NEW.id, NEW.name_enc, NEW.game_master_id, NEW.status,
			NEW.sim_start_date, NEW.simulation_config, NEW.created_at, NEW.updated_at
	`
	tr, err := r.scanGroupTransition(ctx, db.QueryRow(ctx, archivePausedSQL, groupID, now.UTC()))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return GroupTransition{}, r.classifyGroupTransitionFailure(ctx, db, groupID, "archive_paused_group")
		}
		return GroupTransition{}, err
	}
	if _, err := r.RevokePendingInvitationsForGroup(ctx, db, groupID); err != nil {
		return GroupTransition{}, err
	}
	return tr, nil
}

// CountActiveGroups returns the count of Groups currently in ACTIVE status for
// Eco Modus presence reconciliation (ADR-0018).
func (r *GroupRepository) CountActiveGroups(ctx context.Context, db DBTX) (int64, error) {
	if db == nil {
		db = r.pool
	}
	var count int64
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM user_admin.groups WHERE status = 'ACTIVE'`).Scan(&count); err != nil {
		return 0, fmt.Errorf("count active groups: %w", MapPGError(err))
	}
	return count, nil
}

// CreateMembership inserts an active Group membership row into
// user_admin.group_memberships. PostgreSQL enforces UNIQUE (group_id, user_id)
// WHERE removed_at IS NULL and rejects SYSTEM_ADMIN and SCIENTIST via trigger.
func (r *GroupRepository) CreateMembership(ctx context.Context, db DBTX, m domain.GroupMembership) (domain.GroupMembership, error) {
	if db == nil {
		db = r.pool
	}
	if m.ID.IsNil() || m.GroupID.IsNil() || m.UserID.IsNil() || !m.MemberRole.IsValid() {
		return domain.GroupMembership{}, fmt.Errorf("%w: invalid group membership record", domain.ErrInvalidArgument)
	}
	joinedAt := m.JoinedAt.UTC()
	if joinedAt.IsZero() {
		joinedAt = time.Now().UTC()
	}

	var charParam pgtype.UUID
	if m.SelectedCharacterID != nil {
		charParam = m.SelectedCharacterID.PgUUID()
	}

	const insertSQL = `
		INSERT INTO user_admin.group_memberships (
			id, group_id, user_id, member_role, selected_character_id, selection_locked_at, joined_at, removed_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, group_id, user_id, member_role, selected_character_id, selection_locked_at, joined_at, removed_at
	`
	row := db.QueryRow(ctx, insertSQL, m.ID, m.GroupID, m.UserID, string(m.MemberRole), charParam, m.SelectionLockedAt, joinedAt, m.RemovedAt)
	return scanGroupMembership(row)
}

// GetActiveMembership returns the active (removed_at IS NULL) membership for
// (groupID, userID), or [domain.ErrNotFound] if absent.
func (r *GroupRepository) GetActiveMembership(ctx context.Context, db DBTX, groupID uuid.GroupID, userID uuid.UserID) (domain.GroupMembership, error) {
	return r.getActiveMembership(ctx, db, groupID, userID, false)
}

// GetActiveMembershipForUpdate returns and row-locks (FOR UPDATE) the active
// membership for (groupID, userID) inside an active transaction.
func (r *GroupRepository) GetActiveMembershipForUpdate(ctx context.Context, db DBTX, groupID uuid.GroupID, userID uuid.UserID) (domain.GroupMembership, error) {
	return r.getActiveMembership(ctx, db, groupID, userID, true)
}

func (r *GroupRepository) getActiveMembership(
	ctx context.Context,
	db DBTX,
	groupID uuid.GroupID,
	userID uuid.UserID,
	forUpdate bool,
) (domain.GroupMembership, error) {
	if db == nil {
		db = r.pool
	}
	if groupID.IsNil() || userID.IsNil() {
		return domain.GroupMembership{}, fmt.Errorf("%w: group_id and user_id must not be nil", domain.ErrInvalidArgument)
	}
	query := `
		SELECT id, group_id, user_id, member_role, selected_character_id, selection_locked_at, joined_at, removed_at
		FROM user_admin.group_memberships
		WHERE group_id = $1
		  AND user_id = $2
		  AND removed_at IS NULL
	`
	if forUpdate {
		query += " FOR UPDATE"
	}
	return scanGroupMembership(db.QueryRow(ctx, query, groupID, userID))
}

// ListActiveMembers returns cursor-paginated active memberships for groupID
// ordered deterministically by membership UUIDv7 ascending.
func (r *GroupRepository) ListActiveMembers(
	ctx context.Context,
	db DBTX,
	groupID uuid.GroupID,
	cursor *uuid.UUID,
	pageSize int,
) ([]domain.GroupMembership, *uuid.UUID, bool, error) {
	if db == nil {
		db = r.pool
	}
	if groupID.IsNil() {
		return nil, nil, false, fmt.Errorf("%w: group_id must not be nil", domain.ErrInvalidArgument)
	}
	if pageSize < 1 {
		pageSize = 50
	}
	if pageSize > 100 {
		pageSize = 100
	}

	var cursorParam pgtype.UUID
	if cursor != nil {
		cursorParam = cursor.PgUUID()
	}

	const listSQL = `
		SELECT id, group_id, user_id, member_role, selected_character_id, selection_locked_at, joined_at, removed_at
		FROM user_admin.group_memberships
		WHERE group_id = $1
		  AND removed_at IS NULL
		  AND ($2::uuid IS NULL OR id > $2)
		ORDER BY id ASC
		LIMIT $3
	`
	rows, err := db.Query(ctx, listSQL, groupID, cursorParam, pageSize+1)
	if err != nil {
		return nil, nil, false, fmt.Errorf("list active group members: %w", MapPGError(err))
	}
	defer rows.Close()

	members := make([]domain.GroupMembership, 0, pageSize)
	for rows.Next() {
		m, scanErr := scanGroupMembership(rows)
		if scanErr != nil {
			return nil, nil, false, scanErr
		}
		members = append(members, m)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, false, fmt.Errorf("iterate active group members: %w", MapPGError(err))
	}

	hasMore := len(members) > pageSize
	if hasMore {
		members = members[:pageSize]
	}
	var nextCursor *uuid.UUID
	if hasMore && len(members) > 0 {
		lastID := members[len(members)-1].ID
		nextCursor = &lastID
	}
	return members, nextCursor, hasMore, nil
}

// ListAllActiveMembersForUpdate locks and returns all active memberships in
// groupID ordered deterministically by membership ID to prevent deadlocks
// during StartGroup validation and selection locking.
func (r *GroupRepository) ListAllActiveMembersForUpdate(
	ctx context.Context,
	db DBTX,
	groupID uuid.GroupID,
) ([]domain.GroupMembership, error) {
	if db == nil {
		db = r.pool
	}
	if groupID.IsNil() {
		return nil, fmt.Errorf("%w: group_id must not be nil", domain.ErrInvalidArgument)
	}

	const query = `
		SELECT id, group_id, user_id, member_role, selected_character_id, selection_locked_at, joined_at, removed_at
		FROM user_admin.group_memberships
		WHERE group_id = $1
		  AND removed_at IS NULL
		ORDER BY id ASC
		FOR UPDATE
	`
	rows, err := db.Query(ctx, query, groupID)
	if err != nil {
		return nil, fmt.Errorf("lock active group members: %w", MapPGError(err))
	}
	defer rows.Close()

	members := make([]domain.GroupMembership, 0)
	for rows.Next() {
		m, scanErr := scanGroupMembership(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		members = append(members, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate locked active group members: %w", MapPGError(err))
	}
	return members, nil
}

// SelectCharacter assigns charID as userID's single active Player Character in
// groupID using PostgreSQL 19 RETURNING OLD, NEW.
//
// PostgreSQL enforces UNIQUE (group_id, user_id) and UNIQUE (group_id,
// selected_character_id) for active rows atomically, returning [domain.ErrConflict]
// whenever two Players race to claim the same character.
func (r *GroupRepository) SelectCharacter(
	ctx context.Context,
	db DBTX,
	groupID uuid.GroupID,
	userID uuid.UserID,
	charID uuid.CharacterID,
	lockSelection bool,
	now time.Time,
) (MembershipTransition, error) {
	if db == nil {
		db = r.pool
	}
	if groupID.IsNil() || userID.IsNil() || charID.IsNil() {
		return MembershipTransition{}, fmt.Errorf("%w: group_id, user_id, and character_id must not be nil", domain.ErrInvalidArgument)
	}

	var lockedAt *time.Time
	if lockSelection {
		ts := now.UTC()
		lockedAt = &ts
	}

	const updateSQL = `
		UPDATE user_admin.group_memberships
		SET selected_character_id = $3,
		    selection_locked_at = $4
		WHERE group_id = $1
		  AND user_id = $2
		  AND member_role = 'PLAYER'
		  AND removed_at IS NULL
		  AND selection_locked_at IS NULL
		RETURNING
			OLD.id, OLD.group_id, OLD.user_id, OLD.member_role,
			OLD.selected_character_id, OLD.selection_locked_at, OLD.removed_at,
			NEW.id, NEW.group_id, NEW.user_id, NEW.member_role,
			NEW.selected_character_id, NEW.selection_locked_at, NEW.joined_at, NEW.removed_at
	`
	tr, err := scanMembershipTransition(db.QueryRow(ctx, updateSQL, groupID, userID, charID, lockedAt))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return MembershipTransition{}, r.classifySelectCharacterFailure(ctx, db, groupID, userID)
		}
		return MembershipTransition{}, err
	}
	return tr, nil
}

func (r *GroupRepository) classifySelectCharacterFailure(
	ctx context.Context,
	db DBTX,
	groupID uuid.GroupID,
	userID uuid.UserID,
) error {
	m, err := r.GetActiveMembership(ctx, db, groupID, userID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return fmt.Errorf("%w: caller is not an active member of group", domain.ErrPermissionDenied)
		}
		return err
	}
	if m.MemberRole != domain.GroupMemberRolePlayer {
		return fmt.Errorf("%w: only PLAYER members may select a group character seat", domain.ErrPermissionDenied)
	}
	if m.SelectionLockedAt != nil {
		return fmt.Errorf("%w: character selection is already locked for this group", domain.ErrFailedPrecondition)
	}
	return fmt.Errorf("%w: character selection precondition failed", domain.ErrFailedPrecondition)
}

// LockPlayerCharacterSelections locks all selected active PLAYER character
// seats in groupID at lockedAt when StartGroup transitions LOBBY -> ACTIVE.
func (r *GroupRepository) LockPlayerCharacterSelections(
	ctx context.Context,
	db DBTX,
	groupID uuid.GroupID,
	lockedAt time.Time,
) (int64, error) {
	if db == nil {
		db = r.pool
	}
	if groupID.IsNil() {
		return 0, fmt.Errorf("%w: group_id must not be nil", domain.ErrInvalidArgument)
	}
	const lockSQL = `
		UPDATE user_admin.group_memberships
		SET selection_locked_at = COALESCE(selection_locked_at, $2)
		WHERE group_id = $1
		  AND member_role = 'PLAYER'
		  AND removed_at IS NULL
		  AND selected_character_id IS NOT NULL
	`
	tag, err := db.Exec(ctx, lockSQL, groupID, lockedAt.UTC())
	if err != nil {
		return 0, fmt.Errorf("lock player character selections: %w", MapPGError(err))
	}
	return tag.RowsAffected(), nil
}

// RemoveMembership marks an active membership removed_at = removedAt using
// PostgreSQL 19 RETURNING OLD, NEW, freeing the partial unique user and
// character indexes while returning the released character UUID for eventing.
func (r *GroupRepository) RemoveMembership(
	ctx context.Context,
	db DBTX,
	groupID uuid.GroupID,
	userID uuid.UserID,
	removedAt time.Time,
) (MembershipTransition, error) {
	if db == nil {
		db = r.pool
	}
	if groupID.IsNil() || userID.IsNil() {
		return MembershipTransition{}, fmt.Errorf("%w: group_id and user_id must not be nil", domain.ErrInvalidArgument)
	}

	const removeSQL = `
		UPDATE user_admin.group_memberships
		SET removed_at = $3
		WHERE group_id = $1
		  AND user_id = $2
		  AND removed_at IS NULL
		RETURNING
			OLD.id, OLD.group_id, OLD.user_id, OLD.member_role,
			OLD.selected_character_id, OLD.selection_locked_at, OLD.removed_at,
			NEW.id, NEW.group_id, NEW.user_id, NEW.member_role,
			NEW.selected_character_id, NEW.selection_locked_at, NEW.joined_at, NEW.removed_at
	`
	return scanMembershipTransition(db.QueryRow(ctx, removeSQL, groupID, userID, removedAt.UTC()))
}

// TransferCharacterSeat atomically hands off an active PC seat for charID from
// fromUserID to toUserID inside groupID during IN_GROUP CHARACTER_TRANSFER
// acceptance or GM reversal (Concept §2.11.3).
//
// Row locks are acquired in canonical user_id ascending order to prevent
// deadlocks. When fromUserID holds charID:
//   - In an ACTIVE Group, toUserID must be an active PLAYER member with an open
//     seat (selected_character_id IS NULL); otherwise the hand-off fails
//     atomically without partial updates.
//   - In a LOBBY Group, fromUserID's seat clears and toUserID receives charID
//     (unlocked) if toUserID is an active PLAYER member with an open seat.
//   - If neither user holds charID (for example, an owned NPC child living in
//     origin_group_id) and no other member holds charID, an empty slice is
//     returned idempotently.
func (r *GroupRepository) TransferCharacterSeat(
	ctx context.Context,
	db DBTX,
	groupID uuid.GroupID,
	charID uuid.CharacterID,
	fromUserID uuid.UserID,
	toUserID uuid.UserID,
	isActiveGroup bool,
	now time.Time,
) ([]MembershipTransition, error) {
	if db == nil {
		db = r.pool
	}
	if groupID.IsNil() || charID.IsNil() || fromUserID.IsNil() || toUserID.IsNil() {
		return nil, fmt.Errorf("%w: group_id, character_id, from_user_id, and to_user_id must not be nil", domain.ErrInvalidArgument)
	}
	if fromUserID == toUserID {
		return nil, fmt.Errorf("%w: from_user_id and to_user_id must be distinct", domain.ErrInvalidArgument)
	}

	// Lock both candidate memberships in deterministic user_id ascending order.
	const lockPairSQL = `
		SELECT id, group_id, user_id, member_role, selected_character_id, selection_locked_at, joined_at, removed_at
		FROM user_admin.group_memberships
		WHERE group_id = $1
		  AND user_id IN ($2, $3)
		  AND removed_at IS NULL
		ORDER BY user_id ASC
		FOR UPDATE
	`
	rows, err := db.Query(ctx, lockPairSQL, groupID, fromUserID, toUserID)
	if err != nil {
		return nil, fmt.Errorf("lock transfer memberships: %w", MapPGError(err))
	}
	var fromMember, toMember *domain.GroupMembership
	for rows.Next() {
		m, scanErr := scanGroupMembership(rows)
		if scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		mCopy := m
		switch m.UserID {
		case fromUserID:
			fromMember = &mCopy
		case toUserID:
			toMember = &mCopy
		}
	}
	if iterErr := rows.Err(); iterErr != nil {
		rows.Close()
		return nil, fmt.Errorf("iterate locked transfer memberships: %w", MapPGError(iterErr))
	}
	rows.Close()

	// Verify no unrelated member currently holds charID in groupID.
	var holderUserID uuid.UserID
	const holderSQL = `
		SELECT user_id
		FROM user_admin.group_memberships
		WHERE group_id = $1
		  AND selected_character_id = $2
		  AND removed_at IS NULL
		FOR UPDATE
	`
	err = db.QueryRow(ctx, holderSQL, groupID, charID).Scan(&holderUserID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("check current character seat holder: %w", MapPGError(err))
	}
	if err == nil && holderUserID != fromUserID {
		return nil, fmt.Errorf("%w: character seat is held by a different group member", domain.ErrConflict)
	}

	// If fromUserID does not currently occupy a PC seat with charID (e.g. owned
	// child living as NPC in origin_group_id), no group_memberships seat change
	// is required.
	if fromMember == nil || fromMember.SelectedCharacterID == nil || *fromMember.SelectedCharacterID != charID {
		return nil, nil
	}

	// Enforce 1-PC-per-Player seat eligibility for ACTIVE Groups before mutating.
	if isActiveGroup {
		if toMember == nil || toMember.MemberRole != domain.GroupMemberRolePlayer {
			return nil, fmt.Errorf("%w: incoming owner must be an active PLAYER member of this group", domain.ErrFailedPrecondition)
		}
		if toMember.SelectedCharacterID != nil {
			return nil, fmt.Errorf("%w: incoming owner already occupies a character seat in this group", domain.ErrConflict)
		}
	}

	// Clear fromUserID's seat first to release UNIQUE (group_id, selected_character_id).
	const clearSeatSQL = `
		UPDATE user_admin.group_memberships
		SET selected_character_id = NULL,
		    selection_locked_at = NULL
		WHERE id = $1
		  AND removed_at IS NULL
		RETURNING
			OLD.id, OLD.group_id, OLD.user_id, OLD.member_role,
			OLD.selected_character_id, OLD.selection_locked_at, OLD.removed_at,
			NEW.id, NEW.group_id, NEW.user_id, NEW.member_role,
			NEW.selected_character_id, NEW.selection_locked_at, NEW.joined_at, NEW.removed_at
	`
	fromTr, err := scanMembershipTransition(db.QueryRow(ctx, clearSeatSQL, fromMember.ID))
	if err != nil {
		return nil, fmt.Errorf("clear outgoing character seat: %w", err)
	}
	transitions := []MembershipTransition{fromTr}

	// Assign charID to toUserID when they are an eligible PLAYER with an open seat.
	if toMember != nil && toMember.MemberRole == domain.GroupMemberRolePlayer && toMember.SelectedCharacterID == nil {
		var lockedAt *time.Time
		if isActiveGroup {
			ts := now.UTC()
			lockedAt = &ts
		}
		const assignSeatSQL = `
			UPDATE user_admin.group_memberships
			SET selected_character_id = $2,
			    selection_locked_at = $3
			WHERE id = $1
			  AND removed_at IS NULL
			RETURNING
				OLD.id, OLD.group_id, OLD.user_id, OLD.member_role,
				OLD.selected_character_id, OLD.selection_locked_at, OLD.removed_at,
				NEW.id, NEW.group_id, NEW.user_id, NEW.member_role,
				NEW.selected_character_id, NEW.selection_locked_at, NEW.joined_at, NEW.removed_at
		`
		toTr, assignErr := scanMembershipTransition(db.QueryRow(ctx, assignSeatSQL, toMember.ID, charID, lockedAt))
		if assignErr != nil {
			return nil, fmt.Errorf("assign incoming character seat: %w", assignErr)
		}
		transitions = append(transitions, toTr)
	}

	return transitions, nil
}

// CreateInvitation inserts a single-use SHA-384-hashed Group invitation token
// into user_admin.group_invitations.
func (r *GroupRepository) CreateInvitation(
	ctx context.Context,
	db DBTX,
	inv domain.GroupInvitation,
	tokenHash []byte,
) (domain.GroupInvitation, error) {
	if db == nil {
		db = r.pool
	}
	if inv.ID.IsNil() || inv.GroupID.IsNil() || inv.InvitedByUserID.IsNil() || !inv.Status.IsValid() {
		return domain.GroupInvitation{}, fmt.Errorf("%w: invalid group invitation record", domain.ErrInvalidArgument)
	}
	if len(tokenHash) != 48 {
		return domain.GroupInvitation{}, fmt.Errorf("%w: invite_token_hash must be 48 bytes (SHA-384)", domain.ErrInvalidArgument)
	}
	createdAt := inv.CreatedAt.UTC()
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	var inviteeParam pgtype.UUID
	if inv.InviteeUserID != nil {
		inviteeParam = inv.InviteeUserID.PgUUID()
	}

	const insertSQL = `
		INSERT INTO user_admin.group_invitations (
			id, group_id, invited_by_user_id, invitee_user_id, invite_token_hash, status, expires_at, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, group_id, invited_by_user_id, invitee_user_id, status, expires_at, created_at
	`
	row := db.QueryRow(
		ctx,
		insertSQL,
		inv.ID,
		inv.GroupID,
		inv.InvitedByUserID,
		inviteeParam,
		tokenHash,
		string(inv.Status),
		inv.ExpiresAt.UTC(),
		createdAt,
	)
	return scanGroupInvitation(row)
}

// ConsumeInvitationByTokenHash locks and atomically consumes a PENDING,
// unexpired invitation matching tokenHash for acceptingUserID.
func (r *GroupRepository) ConsumeInvitationByTokenHash(
	ctx context.Context,
	db DBTX,
	tokenHash []byte,
	acceptingUserID uuid.UserID,
	now time.Time,
) (domain.GroupInvitation, error) {
	if db == nil {
		db = r.pool
	}
	if len(tokenHash) != 48 || acceptingUserID.IsNil() {
		return domain.GroupInvitation{}, fmt.Errorf("%w: invalid invitation lookup arguments", domain.ErrInvalidArgument)
	}

	const lookupSQL = `
		SELECT id, group_id, invited_by_user_id, invitee_user_id, status, expires_at, created_at
		FROM user_admin.group_invitations
		WHERE invite_token_hash = $1
		FOR UPDATE
	`
	inv, err := scanGroupInvitation(db.QueryRow(ctx, lookupSQL, tokenHash))
	if err != nil {
		return domain.GroupInvitation{}, err
	}
	if inv.Status != domain.InvitationStatusPending {
		return domain.GroupInvitation{}, fmt.Errorf("%w: invitation is no longer pending (%s)", domain.ErrFailedPrecondition, inv.Status)
	}
	if !inv.ExpiresAt.After(now.UTC()) {
		return domain.GroupInvitation{}, fmt.Errorf("%w: invitation has expired", domain.ErrFailedPrecondition)
	}
	if inv.InviteeUserID != nil && *inv.InviteeUserID != acceptingUserID {
		return domain.GroupInvitation{}, fmt.Errorf("%w: invitation is targeted to a different user", domain.ErrPermissionDenied)
	}

	const acceptSQL = `
		UPDATE user_admin.group_invitations
		SET status = 'ACCEPTED',
		    invitee_user_id = COALESCE(invitee_user_id, $2)
		WHERE id = $1
		  AND status = 'PENDING'
		  AND expires_at > $3
		RETURNING id, group_id, invited_by_user_id, invitee_user_id, status, expires_at, created_at
	`
	return scanGroupInvitation(db.QueryRow(ctx, acceptSQL, inv.ID, acceptingUserID, now.UTC()))
}

// RevokePendingInvitationsForGroup marks every PENDING invitation for groupID
// as REVOKED (invoked upon Group archival).
func (r *GroupRepository) RevokePendingInvitationsForGroup(ctx context.Context, db DBTX, groupID uuid.GroupID) (int64, error) {
	if db == nil {
		db = r.pool
	}
	if groupID.IsNil() {
		return 0, fmt.Errorf("%w: group_id must not be nil", domain.ErrInvalidArgument)
	}
	const revokeSQL = `
		UPDATE user_admin.group_invitations
		SET status = 'REVOKED'
		WHERE group_id = $1
		  AND status = 'PENDING'
	`
	tag, err := db.Exec(ctx, revokeSQL, groupID)
	if err != nil {
		return 0, fmt.Errorf("revoke pending invitations for group: %w", MapPGError(err))
	}
	return tag.RowsAffected(), nil
}

// CancelPendingInvitationsForUser revokes every PENDING invitation sent by or
// targeted specifically to userID (invoked during GDPR Art. 17 erasure; ADR-0025).
func (r *GroupRepository) CancelPendingInvitationsForUser(ctx context.Context, db DBTX, userID uuid.UserID) (int64, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return 0, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	const revokeSQL = `
		UPDATE user_admin.group_invitations
		SET status = 'REVOKED'
		WHERE status = 'PENDING'
		  AND (invited_by_user_id = $1 OR invitee_user_id = $1)
	`
	tag, err := db.Exec(ctx, revokeSQL, userID)
	if err != nil {
		return 0, fmt.Errorf("cancel pending invitations for user: %w", MapPGError(err))
	}
	return tag.RowsAffected(), nil
}

// ExpireStalePendingInvitations transitions up to limit PENDING invitations
// whose expires_at <= now to EXPIRED using FOR UPDATE SKIP LOCKED (ADR-0025).
func (r *GroupRepository) ExpireStalePendingInvitations(ctx context.Context, db DBTX, now time.Time, limit int) (int64, error) {
	if db == nil {
		db = r.pool
	}
	if limit <= 0 {
		return 0, fmt.Errorf("%w: limit must be > 0", domain.ErrInvalidArgument)
	}
	const expireSQL = `
		WITH stale AS (
			SELECT id
			FROM user_admin.group_invitations
			WHERE status = 'PENDING'
			  AND expires_at <= $1
			ORDER BY expires_at ASC, id ASC
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		)
		UPDATE user_admin.group_invitations AS gi
		SET status = 'EXPIRED'
		FROM stale
		WHERE gi.id = stale.id
	`
	tag, err := db.Exec(ctx, expireSQL, now.UTC(), limit)
	if err != nil {
		return 0, fmt.Errorf("expire stale group invitations: %w", MapPGError(err))
	}
	return tag.RowsAffected(), nil
}

func (r *GroupRepository) classifyGroupTransitionFailure(ctx context.Context, db DBTX, groupID uuid.GroupID, op string) error {
	var currentStatus string
	err := db.QueryRow(ctx, `SELECT status FROM user_admin.groups WHERE id = $1`, groupID).Scan(&currentStatus)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: group not found", domain.ErrNotFound)
		}
		return fmt.Errorf("inspect group status during %s: %w", op, MapPGError(err))
	}
	return fmt.Errorf("%w: %s not permitted when group status is %s", domain.ErrInvalidTransition, op, currentStatus)
}

func (r *GroupRepository) sealGroupName(ctx context.Context, groupID uuid.GroupID, name string) ([]byte, error) {
	aad := crypto.ColumnAAD(schemaName, groupsTableName, groupsNameCol, groupID.String())
	sealed, err := r.keyRing.Seal(ctx, aad, []byte(name))
	if err != nil {
		return nil, fmt.Errorf("seal groups.name_enc: %w", err)
	}
	return sealed, nil
}

func (r *GroupRepository) openGroupName(ctx context.Context, groupID uuid.GroupID, nameEnc []byte) (string, error) {
	aad := crypto.ColumnAAD(schemaName, groupsTableName, groupsNameCol, groupID.String())
	plain, err := r.keyRing.Open(ctx, aad, nameEnc)
	if err != nil {
		return "", fmt.Errorf("open groups.name_enc: %w", err)
	}
	return string(plain), nil
}

func (r *GroupRepository) sealSimulationConfig(ctx context.Context, groupID uuid.GroupID, cfg domain.SimulationConfig) ([]byte, error) {
	plainBytes, err := json.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("marshal simulation_config: %w", err)
	}
	if cfg.GMPrivateNotes == "" {
		return plainBytes, nil
	}
	baseAAD := crypto.ColumnAAD(schemaName, groupsTableName, groupsConfigCol, groupID.String())
	sealed, err := crypto.SealJSONDocument(ctx, r.keyRing, baseAAD, plainBytes, gmPrivateNotesJSONPointer)
	if err != nil {
		return nil, fmt.Errorf("seal simulation_config tier-3 fields: %w", err)
	}
	return sealed, nil
}

func (r *GroupRepository) openSimulationConfig(ctx context.Context, groupID uuid.GroupID, raw []byte) (domain.SimulationConfig, error) {
	cfg := domain.DefaultSimulationConfig()
	if len(raw) == 0 {
		return cfg, nil
	}

	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return domain.SimulationConfig{}, fmt.Errorf("decode simulation_config jsonb: %w", err)
	}
	if len(probe) == 0 {
		return cfg, nil
	}

	docBytes := raw
	if rawNotes, hasNotes := probe["gm_private_notes"]; hasNotes && crypto.IsSealedJSONField(rawNotes) {
		baseAAD := crypto.ColumnAAD(schemaName, groupsTableName, groupsConfigCol, groupID.String())
		opened, err := crypto.OpenJSONDocument(ctx, r.keyRing, baseAAD, raw, gmPrivateNotesJSONPointer)
		if err != nil {
			return domain.SimulationConfig{}, fmt.Errorf("open simulation_config tier-3 fields: %w", err)
		}
		docBytes = opened
	}

	if err := json.Unmarshal(docBytes, &cfg); err != nil {
		return domain.SimulationConfig{}, fmt.Errorf("unmarshal simulation_config: %w", err)
	}
	return cfg, nil
}

func (r *GroupRepository) scanGroup(ctx context.Context, row pgx.Row) (domain.Group, error) {
	var (
		groupID     uuid.GroupID
		nameEnc     []byte
		gmID        uuid.UserID
		statusStr   string
		simDatePG   pgtype.Date
		rawCfgBytes []byte
		createdAt   time.Time
		updatedAt   time.Time
	)
	if err := row.Scan(
		&groupID,
		&nameEnc,
		&gmID,
		&statusStr,
		&simDatePG,
		&rawCfgBytes,
		&createdAt,
		&updatedAt,
	); err != nil {
		return domain.Group{}, MapPGError(err)
	}

	name, err := r.openGroupName(ctx, groupID, nameEnc)
	if err != nil {
		return domain.Group{}, err
	}
	cfg, err := r.openSimulationConfig(ctx, groupID, rawCfgBytes)
	if err != nil {
		return domain.Group{}, err
	}
	status, err := domain.ParseGroupStatus(statusStr)
	if err != nil {
		return domain.Group{}, err
	}

	return domain.Group{
		ID:               groupID,
		Name:             name,
		GameMasterID:     gmID,
		Status:           status,
		SimStartDate:     simDateFromPG(simDatePG),
		SimulationConfig: cfg,
		CreatedAt:        createdAt.UTC(),
		UpdatedAt:        updatedAt.UTC(),
	}, nil
}

func (r *GroupRepository) scanGroupTransition(ctx context.Context, row pgx.Row) (GroupTransition, error) {
	var (
		oldGMID      uuid.UserID
		oldStatusStr string
		oldSimDatePG pgtype.Date

		groupID      uuid.GroupID
		nameEnc      []byte
		newGMID      uuid.UserID
		newStatusStr string
		newSimDatePG pgtype.Date
		rawCfgBytes  []byte
		createdAt    time.Time
		updatedAt    time.Time
	)
	if err := row.Scan(
		&oldGMID,
		&oldStatusStr,
		&oldSimDatePG,
		&groupID,
		&nameEnc,
		&newGMID,
		&newStatusStr,
		&newSimDatePG,
		&rawCfgBytes,
		&createdAt,
		&updatedAt,
	); err != nil {
		return GroupTransition{}, MapPGError(err)
	}

	oldStatus, err := domain.ParseGroupStatus(oldStatusStr)
	if err != nil {
		return GroupTransition{}, err
	}
	newStatus, err := domain.ParseGroupStatus(newStatusStr)
	if err != nil {
		return GroupTransition{}, err
	}
	name, err := r.openGroupName(ctx, groupID, nameEnc)
	if err != nil {
		return GroupTransition{}, err
	}
	cfg, err := r.openSimulationConfig(ctx, groupID, rawCfgBytes)
	if err != nil {
		return GroupTransition{}, err
	}

	newSimDate := simDateFromPG(newSimDatePG)
	g := domain.Group{
		ID:               groupID,
		Name:             name,
		GameMasterID:     newGMID,
		Status:           newStatus,
		SimStartDate:     newSimDate,
		SimulationConfig: cfg,
		CreatedAt:        createdAt.UTC(),
		UpdatedAt:        updatedAt.UTC(),
	}

	return GroupTransition{
		Group: g,
		Old: GroupAuditState{
			GroupID:      groupID,
			GameMasterID: oldGMID,
			Status:       oldStatus,
			SimStartDate: simDateFromPG(oldSimDatePG),
		},
		New: GroupAuditState{
			GroupID:      groupID,
			GameMasterID: newGMID,
			Status:       newStatus,
			SimStartDate: newSimDate,
		},
	}, nil
}

func scanGroupMembership(row pgx.Row) (domain.GroupMembership, error) {
	var (
		id         uuid.UUID
		groupID    uuid.GroupID
		userID     uuid.UserID
		roleStr    string
		charUUIDPG pgtype.UUID
		lockedAt   *time.Time
		joinedAt   time.Time
		removedAt  *time.Time
	)
	if err := row.Scan(
		&id,
		&groupID,
		&userID,
		&roleStr,
		&charUUIDPG,
		&lockedAt,
		&joinedAt,
		&removedAt,
	); err != nil {
		return domain.GroupMembership{}, MapPGError(err)
	}

	charID, err := charIDPtrFromPG(charUUIDPG)
	if err != nil {
		return domain.GroupMembership{}, err
	}
	memberRole := domain.GroupMemberRole(roleStr)
	if !memberRole.IsValid() {
		return domain.GroupMembership{}, fmt.Errorf("%w: invalid group member_role %q", domain.ErrInvalidArgument, roleStr)
	}

	return domain.GroupMembership{
		ID:                  id,
		GroupID:             groupID,
		UserID:              userID,
		MemberRole:          memberRole,
		SelectedCharacterID: charID,
		SelectionLockedAt:   utcTimePtr(lockedAt),
		JoinedAt:            joinedAt.UTC(),
		RemovedAt:           utcTimePtr(removedAt),
	}, nil
}

func scanMembershipTransition(row pgx.Row) (MembershipTransition, error) {
	var (
		oldID        uuid.UUID
		oldGroupID   uuid.GroupID
		oldUserID    uuid.UserID
		oldRoleStr   string
		oldCharPG    pgtype.UUID
		oldLockedAt  *time.Time
		oldRemovedAt *time.Time

		newID        uuid.UUID
		newGroupID   uuid.GroupID
		newUserID    uuid.UserID
		newRoleStr   string
		newCharPG    pgtype.UUID
		newLockedAt  *time.Time
		newJoinedAt  time.Time
		newRemovedAt *time.Time
	)
	if err := row.Scan(
		&oldID,
		&oldGroupID,
		&oldUserID,
		&oldRoleStr,
		&oldCharPG,
		&oldLockedAt,
		&oldRemovedAt,
		&newID,
		&newGroupID,
		&newUserID,
		&newRoleStr,
		&newCharPG,
		&newLockedAt,
		&newJoinedAt,
		&newRemovedAt,
	); err != nil {
		return MembershipTransition{}, MapPGError(err)
	}

	oldChar, err := charIDPtrFromPG(oldCharPG)
	if err != nil {
		return MembershipTransition{}, err
	}
	newChar, err := charIDPtrFromPG(newCharPG)
	if err != nil {
		return MembershipTransition{}, err
	}
	oldRole := domain.GroupMemberRole(oldRoleStr)
	if !oldRole.IsValid() {
		return MembershipTransition{}, fmt.Errorf("%w: invalid old group member_role %q", domain.ErrInvalidArgument, oldRoleStr)
	}
	newRole := domain.GroupMemberRole(newRoleStr)
	if !newRole.IsValid() {
		return MembershipTransition{}, fmt.Errorf("%w: invalid new group member_role %q", domain.ErrInvalidArgument, newRoleStr)
	}

	newLockedUTC := utcTimePtr(newLockedAt)
	newRemovedUTC := utcTimePtr(newRemovedAt)

	return MembershipTransition{
		Membership: domain.GroupMembership{
			ID:                  newID,
			GroupID:             newGroupID,
			UserID:              newUserID,
			MemberRole:          newRole,
			SelectedCharacterID: newChar,
			SelectionLockedAt:   newLockedUTC,
			JoinedAt:            newJoinedAt.UTC(),
			RemovedAt:           newRemovedUTC,
		},
		Old: MembershipAuditState{
			MembershipID:        oldID,
			GroupID:             oldGroupID,
			UserID:              oldUserID,
			MemberRole:          oldRole,
			SelectedCharacterID: oldChar,
			SelectionLockedAt:   utcTimePtr(oldLockedAt),
			RemovedAt:           utcTimePtr(oldRemovedAt),
		},
		New: MembershipAuditState{
			MembershipID:        newID,
			GroupID:             newGroupID,
			UserID:              newUserID,
			MemberRole:          newRole,
			SelectedCharacterID: newChar,
			SelectionLockedAt:   newLockedUTC,
			RemovedAt:           newRemovedUTC,
		},
	}, nil
}

func scanGroupInvitation(row pgx.Row) (domain.GroupInvitation, error) {
	var (
		id              uuid.UUID
		groupID         uuid.GroupID
		invitedByUserID uuid.UserID
		inviteePG       pgtype.UUID
		statusStr       string
		expiresAt       time.Time
		createdAt       time.Time
	)
	if err := row.Scan(
		&id,
		&groupID,
		&invitedByUserID,
		&inviteePG,
		&statusStr,
		&expiresAt,
		&createdAt,
	); err != nil {
		return domain.GroupInvitation{}, MapPGError(err)
	}

	var inviteePtr *uuid.UserID
	if inviteePG.Valid {
		uid, err := uuid.UserIDFromPgUUID(inviteePG)
		if err != nil {
			return domain.GroupInvitation{}, fmt.Errorf("parse invitee_user_id: %w", err)
		}
		inviteePtr = &uid
	}
	status := domain.InvitationStatus(statusStr)
	if !status.IsValid() {
		return domain.GroupInvitation{}, fmt.Errorf("%w: invalid invitation status %q", domain.ErrInvalidArgument, statusStr)
	}

	return domain.GroupInvitation{
		ID:              id,
		GroupID:         groupID,
		InvitedByUserID: invitedByUserID,
		InviteeUserID:   inviteePtr,
		Status:          status,
		ExpiresAt:       expiresAt.UTC(),
		CreatedAt:       createdAt.UTC(),
	}, nil
}

func simDateToPG(d *domain.SimDate) pgtype.Date {
	if d == nil {
		return pgtype.Date{Valid: false}
	}
	return pgtype.Date{Time: d.TimeUTC(), Valid: true}
}

func simDateFromPG(v pgtype.Date) *domain.SimDate {
	if !v.Valid {
		return nil
	}
	d := domain.SimDateFromTime(v.Time)
	return &d
}

func charIDPtrFromPG(v pgtype.UUID) (*uuid.CharacterID, error) {
	if !v.Valid {
		return nil, nil
	}
	cid, err := uuid.CharacterIDFromPgUUID(v)
	if err != nil {
		return nil, fmt.Errorf("parse selected_character_id: %w", err)
	}
	return &cid, nil
}

func utcTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
