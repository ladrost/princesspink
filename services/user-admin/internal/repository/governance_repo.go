// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

const (
	gmPromotionsTableName         = "gm_promotion_requests"
	gmPromotionsDecisionReasonCol = "decision_reason_enc"
	userBansTableName             = "user_bans"
	userBansReasonCol             = "reason_enc"
	userBansLiftReasonCol         = "lift_reason_enc"

	defaultGovernancePageSize = 25
	maxGovernancePageSize     = 100
)

// SystemStateAuditState captures the strictly non-PII structural fields of
// user_admin.system_state for zero-PII audit recording (ADR-0017, ADR-0025).
type SystemStateAuditState struct {
	// Environment is the sealed deployment tier ("local", "dev", "staging", or "prod").
	Environment string

	// InitialSystemAdminID is the sealed setup-provisioned SYSTEM_ADMIN UUIDv7.
	InitialSystemAdminID uuid.UserID

	// BootstrapCompletedAt is the sealed bootstrap UTC timestamp.
	BootstrapCompletedAt time.Time

	// InitialGMUserID is the initially nominated GAME_MASTER UUIDv7, if set.
	InitialGMUserID *uuid.UserID

	// InitialGMNominatedAt records when the initial GAME_MASTER was nominated, if set.
	InitialGMNominatedAt *time.Time
}

// ToAuditMap renders s into a strictly zero-PII structural map accepted by
// [SanitizeAuditMap].
func (s SystemStateAuditState) ToAuditMap() map[string]any {
	m := map[string]any{
		"environment":             s.Environment,
		"initial_system_admin_id": s.InitialSystemAdminID.String(),
		"bootstrap_completed_at":  s.BootstrapCompletedAt.UTC().Format(time.RFC3339Nano),
	}
	if s.InitialGMUserID != nil {
		m["initial_gm_user_id"] = s.InitialGMUserID.String()
	}
	if s.InitialGMNominatedAt != nil {
		m["initial_gm_nominated_at"] = s.InitialGMNominatedAt.UTC().Format(time.RFC3339Nano)
	}
	return m
}

// SystemStateTransition pairs the updated [domain.SystemState] with its atomic
// PostgreSQL 19 RETURNING OLD, NEW audit snapshots.
type SystemStateTransition struct {
	// State is the post-mutation singleton system_state record.
	State domain.SystemState

	// Old is the pre-mutation structural snapshot.
	Old SystemStateAuditState

	// New is the post-mutation structural snapshot.
	New SystemStateAuditState
}

// StoredGmPromotionRequest represents a persisted row in
// user_admin.gm_promotion_requests. RequestNoteEnc stays encrypted under the
// requester's per-user PII DEK (ADR-0025), while DecisionReason is sealed and
// opened using the user_admin schema DEK (ADR-0024).
type StoredGmPromotionRequest struct {
	// ID is the UUIDv7 primary key of the promotion request.
	ID uuid.UUID

	// RequesterUserID is the requesting active PLAYER UUIDv7.
	RequesterUserID uuid.UserID

	// TargetGMUserID is the addressed active GAME_MASTER UUIDv7.
	TargetGMUserID uuid.UserID

	// Status is the current promotion workflow status.
	Status domain.GmPromotionStatus

	// RequestNoteEnc holds the ppenc1 AEAD ciphertext sealed under requester's user_pii_dek.
	RequestNoteEnc []byte

	// DecisionReason is the decrypted optional reviewing GM decision rationale.
	DecisionReason string

	// DecidedAt records when the request reached a terminal state, if decided.
	DecidedAt *time.Time

	// ExpiresAt is the UTC review deadline.
	ExpiresAt time.Time

	// CreatedAt is the UTC creation timestamp.
	CreatedAt time.Time
}

// GmPromotionAuditState captures strictly non-PII structural metadata for a
// user_admin.gm_promotion_requests row returned by PostgreSQL 19 RETURNING OLD, NEW.
type GmPromotionAuditState struct {
	// RequestID is the promotion request UUIDv7.
	RequestID uuid.UUID

	// RequesterUserID is the requesting PLAYER UUIDv7.
	RequesterUserID uuid.UserID

	// TargetGMUserID is the addressed GAME_MASTER UUIDv7.
	TargetGMUserID uuid.UserID

	// Status is the lifecycle state of the request.
	Status domain.GmPromotionStatus

	// DecidedAt records when the request was resolved, if decided.
	DecidedAt *time.Time

	// ExpiresAt is the UTC expiration deadline.
	ExpiresAt time.Time
}

// ToAuditMap renders s into a zero-PII structural map accepted by [SanitizeAuditMap].
func (s GmPromotionAuditState) ToAuditMap() map[string]any {
	m := map[string]any{
		"request_id":        s.RequestID.String(),
		"requester_user_id": s.RequesterUserID.String(),
		"target_gm_user_id": s.TargetGMUserID.String(),
		"status":            s.Status,
		"expires_at":        s.ExpiresAt.UTC().Format(time.RFC3339Nano),
	}
	if s.DecidedAt != nil {
		m["decided_at"] = s.DecidedAt.UTC().Format(time.RFC3339Nano)
	}
	return m
}

// GmPromotionTransition pairs a mutated [StoredGmPromotionRequest] with its
// atomic PostgreSQL 19 RETURNING OLD, NEW audit snapshots.
type GmPromotionTransition struct {
	// Request is the post-mutation promotion request row.
	Request StoredGmPromotionRequest

	// Old is the pre-mutation structural audit snapshot.
	Old GmPromotionAuditState

	// New is the post-mutation structural audit snapshot.
	New GmPromotionAuditState
}

// GmPromotionListFilter specifies role-aware visibility, optional status
// filtering, and UUIDv7 cursor pagination for listing peer GM promotion requests.
type GmPromotionListFilter struct {
	// ActorUserID is the authenticated caller's UUIDv7.
	ActorUserID uuid.UserID

	// IncludeIncoming includes requests where target_gm_user_id == ActorUserID
	// (enabled for GAME_MASTER callers; false for PLAYER callers).
	IncludeIncoming bool

	// StatusFilter optionally restricts results to a single [domain.GmPromotionStatus].
	StatusFilter *domain.GmPromotionStatus

	// Cursor optionally specifies the last-seen promotion request UUIDv7 for descending pagination.
	Cursor *uuid.UUID

	// PageSize bounds items returned per page (clamped to [1, 100]).
	PageSize int
}

// UserBanAuditState captures strictly non-PII structural fields for a
// user_admin.user_bans row returned by PostgreSQL 19 RETURNING OLD, NEW.
type UserBanAuditState struct {
	// BanID is the ban record UUIDv7.
	BanID uuid.UUID

	// UserID is the banned user UUIDv7.
	UserID uuid.UserID

	// BannedByAdminID is the enacting SYSTEM_ADMIN UUIDv7.
	BannedByAdminID uuid.UserID

	// PriorRole is the banned user's role immediately prior to banning.
	PriorRole domain.Role

	// BannedAt is the UTC timestamp when the ban took effect.
	BannedAt time.Time

	// LiftedAt is the UTC timestamp when the ban was lifted, if unbanned.
	LiftedAt *time.Time

	// LiftedByAdminID is the SYSTEM_ADMIN who lifted the ban, if unbanned.
	LiftedByAdminID *uuid.UserID
}

// ToAuditMap renders s into a zero-PII structural map accepted by [SanitizeAuditMap].
func (s UserBanAuditState) ToAuditMap() map[string]any {
	m := map[string]any{
		"ban_id":             s.BanID.String(),
		"user_id":            s.UserID.String(),
		"banned_by_admin_id": s.BannedByAdminID.String(),
		"prior_role":         s.PriorRole,
		"banned_at":          s.BannedAt.UTC().Format(time.RFC3339Nano),
	}
	if s.LiftedAt != nil {
		m["lifted_at"] = s.LiftedAt.UTC().Format(time.RFC3339Nano)
	}
	if s.LiftedByAdminID != nil {
		m["lifted_by_admin_id"] = s.LiftedByAdminID.String()
	}
	return m
}

// UserBanTransition pairs the updated [domain.UserBan] with its atomic
// PostgreSQL 19 RETURNING OLD, NEW audit snapshots.
type UserBanTransition struct {
	// Ban is the post-mutation decrypted ban record.
	Ban domain.UserBan

	// Old is the pre-mutation structural audit snapshot.
	Old UserBanAuditState

	// New is the post-mutation structural audit snapshot.
	New UserBanAuditState
}

// GovernanceRepository persists and queries sealed setup state
// (user_admin.system_state), peer GM promotion requests
// (user_admin.gm_promotion_requests), and immutable ban records
// (user_admin.user_bans) with libs/crypto AEAD encryption and PostgreSQL 19
// RETURNING OLD, NEW snapshots (ADR-0001, ADR-0010, ADR-0017, ADR-0024).
type GovernanceRepository struct {
	pool    DBTX
	keyRing *crypto.KeyRing
}

// NewGovernanceRepository constructs a [GovernanceRepository] backed by pool
// and user-admin's schema [crypto.KeyRing].
func NewGovernanceRepository(pool *pgxpool.Pool, keyRing *crypto.KeyRing) (*GovernanceRepository, error) {
	if pool == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return newGovernanceRepository(pool, keyRing)
}

func newGovernanceRepository(db DBTX, keyRing *crypto.KeyRing) (*GovernanceRepository, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	if keyRing == nil {
		return nil, fmt.Errorf("%w: key ring is nil", domain.ErrInvalidArgument)
	}
	return &GovernanceRepository{
		pool:    db,
		keyRing: keyRing,
	}, nil
}

// GetSystemState reads the sealed singleton user_admin.system_state (id = 1) row.
// Returns [domain.ErrNotFound] when initial setup has not yet been sealed.
func (r *GovernanceRepository) GetSystemState(ctx context.Context, db DBTX) (domain.SystemState, error) {
	return r.getSystemState(ctx, db, false)
}

// GetSystemStateForUpdate reads and row-locks user_admin.system_state (id = 1)
// inside a transaction to serialize initial GAME_MASTER nominations strictly
// under active_gm_count == 0 (ADR-0010, ADR-0017).
func (r *GovernanceRepository) GetSystemStateForUpdate(ctx context.Context, db DBTX) (domain.SystemState, error) {
	return r.getSystemState(ctx, db, true)
}

func (r *GovernanceRepository) getSystemState(ctx context.Context, db DBTX, forUpdate bool) (domain.SystemState, error) {
	if db == nil {
		db = r.pool
	}
	query := `
		SELECT
			bootstrap_completed_at,
			initial_system_admin_id,
			bootstrap_service_version,
			environment,
			initial_gm_nominated_at,
			initial_gm_user_id
		FROM user_admin.system_state
		WHERE id = 1
	`
	if forUpdate {
		query += " FOR UPDATE"
	}
	return scanSystemState(db.QueryRow(ctx, query))
}

// CreateSystemState inserts and permanently seals the singleton
// user_admin.system_state (id = 1) row inside a SERIALIZABLE bootstrap
// transaction (ADR-0017).
func (r *GovernanceRepository) CreateSystemState(ctx context.Context, db DBTX, state domain.SystemState) (domain.SystemState, error) {
	if db == nil {
		db = r.pool
	}
	if state.InitialSystemAdminID.IsNil() || state.BootstrapServiceVersion == "" || state.Environment == "" {
		return domain.SystemState{}, fmt.Errorf("%w: invalid system_state bootstrap fields", domain.ErrInvalidArgument)
	}
	completedAt := state.BootstrapCompletedAt.UTC()
	if completedAt.IsZero() {
		completedAt = time.Now().UTC()
	}

	const insertSQL = `
		INSERT INTO user_admin.system_state (
			id,
			bootstrap_completed_at,
			initial_system_admin_id,
			bootstrap_service_version,
			environment
		)
		VALUES (1, $1, $2, $3, $4)
		RETURNING
			bootstrap_completed_at,
			initial_system_admin_id,
			bootstrap_service_version,
			environment,
			initial_gm_nominated_at,
			initial_gm_user_id
	`
	created, err := scanSystemState(db.QueryRow(ctx, insertSQL, completedAt, state.InitialSystemAdminID.String(), state.BootstrapServiceVersion, state.Environment))
	if err != nil {
		if errors.Is(err, domain.ErrConflict) {
			return domain.SystemState{}, fmt.Errorf("%w: system_state already sealed", domain.ErrBootstrapAlreadySealed)
		}
		return domain.SystemState{}, err
	}
	return created, nil
}

// RecordInitialGMNomination updates strictly initial_gm_nominated_at and
// initial_gm_user_id on singleton user_admin.system_state (preserving all
// immutable bootstrap seal columns protected by trg_system_state_seal_bootstrap)
// and returns PostgreSQL 19 RETURNING OLD, NEW snapshots (ADR-0010, ADR-0017).
func (r *GovernanceRepository) RecordInitialGMNomination(
	ctx context.Context,
	db DBTX,
	gmUserID uuid.UserID,
	nominatedAt time.Time,
) (SystemStateTransition, error) {
	if db == nil {
		db = r.pool
	}
	if gmUserID.IsNil() {
		return SystemStateTransition{}, fmt.Errorf("%w: initial_gm_user_id must not be nil", domain.ErrInvalidArgument)
	}
	ts := nominatedAt.UTC()

	const updateSQL = `
		UPDATE user_admin.system_state
		SET initial_gm_nominated_at = $1,
		    initial_gm_user_id = $2
		WHERE id = 1
		RETURNING
			OLD.bootstrap_completed_at, OLD.initial_system_admin_id, OLD.environment,
			OLD.initial_gm_nominated_at, OLD.initial_gm_user_id,
			NEW.bootstrap_completed_at, NEW.initial_system_admin_id, NEW.bootstrap_service_version,
			NEW.environment, NEW.initial_gm_nominated_at, NEW.initial_gm_user_id
	`
	var (
		oldCompletedAt   time.Time
		oldAdminRaw      string
		oldEnv           string
		oldGMNominatedAt *time.Time
		oldGMUserRaw     *string

		newCompletedAt   time.Time
		newAdminRaw      string
		newServiceVer    string
		newEnv           string
		newGMNominatedAt *time.Time
		newGMUserRaw     *string
	)
	if err := db.QueryRow(ctx, updateSQL, ts, gmUserID.String()).Scan(
		&oldCompletedAt, &oldAdminRaw, &oldEnv, &oldGMNominatedAt, &oldGMUserRaw,
		&newCompletedAt, &newAdminRaw, &newServiceVer, &newEnv, &newGMNominatedAt, &newGMUserRaw,
	); err != nil {
		return SystemStateTransition{}, fmt.Errorf("record initial gm nomination on system_state: %w", MapPGError(err))
	}

	oldAdminID, err := uuid.ParseUserID(oldAdminRaw)
	if err != nil {
		return SystemStateTransition{}, fmt.Errorf("parse old system_state admin id: %w", err)
	}
	newAdminID, err := uuid.ParseUserID(newAdminRaw)
	if err != nil {
		return SystemStateTransition{}, fmt.Errorf("parse new system_state admin id: %w", err)
	}
	oldGMID, err := parseOptionalUserID(oldGMUserRaw)
	if err != nil {
		return SystemStateTransition{}, fmt.Errorf("parse old initial_gm_user_id: %w", err)
	}
	newGMID, err := parseOptionalUserID(newGMUserRaw)
	if err != nil {
		return SystemStateTransition{}, fmt.Errorf("parse new initial_gm_user_id: %w", err)
	}

	state := domain.SystemState{
		BootstrapCompletedAt:    newCompletedAt.UTC(),
		InitialSystemAdminID:    newAdminID,
		BootstrapServiceVersion: newServiceVer,
		Environment:             newEnv,
		InitialGMNominatedAt:    utcPtr(newGMNominatedAt),
		InitialGMUserID:         newGMID,
	}
	return SystemStateTransition{
		State: state,
		Old: SystemStateAuditState{
			Environment:          oldEnv,
			InitialSystemAdminID: oldAdminID,
			BootstrapCompletedAt: oldCompletedAt.UTC(),
			InitialGMUserID:      oldGMID,
			InitialGMNominatedAt: utcPtr(oldGMNominatedAt),
		},
		New: SystemStateAuditState{
			Environment:          newEnv,
			InitialSystemAdminID: newAdminID,
			BootstrapCompletedAt: newCompletedAt.UTC(),
			InitialGMUserID:      newGMID,
			InitialGMNominatedAt: utcPtr(newGMNominatedAt),
		},
	}, nil
}

// CreateGmPromotionRequest inserts a new PENDING peer GM promotion request
// into user_admin.gm_promotion_requests (ADR-0010). Partial unique index
// idx_gm_promotion_requests_one_pending_per_requester maps duplicate open
// requests cleanly to [domain.ErrConflict].
func (r *GovernanceRepository) CreateGmPromotionRequest(
	ctx context.Context,
	db DBTX,
	req StoredGmPromotionRequest,
) (StoredGmPromotionRequest, error) {
	if db == nil {
		db = r.pool
	}
	if req.ID.IsNil() || req.RequesterUserID.IsNil() || req.TargetGMUserID.IsNil() || !req.Status.IsValid() || req.ExpiresAt.IsZero() {
		return StoredGmPromotionRequest{}, fmt.Errorf("%w: invalid gm promotion request record", domain.ErrInvalidArgument)
	}
	createdAt := req.CreatedAt.UTC()
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	var decisionEnc []byte
	if req.DecisionReason != "" {
		var err error
		decisionEnc, err = r.sealColumnText(ctx, gmPromotionsTableName, gmPromotionsDecisionReasonCol, req.ID.String(), req.DecisionReason)
		if err != nil {
			return StoredGmPromotionRequest{}, err
		}
	}

	const insertSQL = `
		INSERT INTO user_admin.gm_promotion_requests (
			id,
			requester_user_id,
			target_gm_user_id,
			status,
			request_note_enc,
			decision_reason_enc,
			decided_at,
			expires_at,
			created_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING
			id, requester_user_id, target_gm_user_id, status,
			request_note_enc, decision_reason_enc, decided_at, expires_at, created_at
	`
	return r.scanStoredGmPromotion(ctx, db.QueryRow(
		ctx,
		insertSQL,
		req.ID.String(),
		req.RequesterUserID.String(),
		req.TargetGMUserID.String(),
		string(req.Status),
		req.RequestNoteEnc,
		decisionEnc,
		req.DecidedAt,
		req.ExpiresAt.UTC(),
		createdAt,
	))
}

// GetGmPromotionRequestByIDForUpdate fetches and row-locks a promotion request
// inside a transaction.
func (r *GovernanceRepository) GetGmPromotionRequestByIDForUpdate(
	ctx context.Context,
	db DBTX,
	reqID uuid.UUID,
) (StoredGmPromotionRequest, error) {
	if db == nil {
		db = r.pool
	}
	if reqID.IsNil() {
		return StoredGmPromotionRequest{}, fmt.Errorf("%w: request_id must not be nil", domain.ErrInvalidArgument)
	}
	const query = `
		SELECT
			id, requester_user_id, target_gm_user_id, status,
			request_note_enc, decision_reason_enc, decided_at, expires_at, created_at
		FROM user_admin.gm_promotion_requests
		WHERE id = $1
		FOR UPDATE
	`
	return r.scanStoredGmPromotion(ctx, db.QueryRow(ctx, query, reqID.String()))
}

// ListGmPromotionRequests returns cursor-paginated peer GM promotion requests
// visible to filter.ActorUserID ordered newest UUIDv7 first.
func (r *GovernanceRepository) ListGmPromotionRequests(
	ctx context.Context,
	db DBTX,
	filter GmPromotionListFilter,
) ([]StoredGmPromotionRequest, *uuid.UUID, bool, error) {
	if db == nil {
		db = r.pool
	}
	if filter.ActorUserID.IsNil() {
		return nil, nil, false, fmt.Errorf("%w: actor_user_id must not be nil", domain.ErrInvalidArgument)
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = defaultGovernancePageSize
	}
	if pageSize > maxGovernancePageSize {
		pageSize = maxGovernancePageSize
	}

	var statusArg *string
	if filter.StatusFilter != nil {
		s := string(*filter.StatusFilter)
		statusArg = &s
	}
	var cursorArg *string
	if filter.Cursor != nil && !filter.Cursor.IsNil() {
		c := filter.Cursor.String()
		cursorArg = &c
	}

	const query = `
		SELECT
			id, requester_user_id, target_gm_user_id, status,
			request_note_enc, decision_reason_enc, decided_at, expires_at, created_at
		FROM user_admin.gm_promotion_requests
		WHERE (
			requester_user_id = $1
			OR ($2::boolean AND target_gm_user_id = $1)
		)
		  AND ($3::text IS NULL OR status = $3)
		  AND ($4::uuid IS NULL OR id < $4)
		ORDER BY id DESC
		LIMIT $5
	`
	rows, err := db.Query(ctx, query, filter.ActorUserID.String(), filter.IncludeIncoming, statusArg, cursorArg, pageSize+1)
	if err != nil {
		return nil, nil, false, fmt.Errorf("list gm_promotion_requests: %w", MapPGError(err))
	}
	defer rows.Close()

	items := make([]StoredGmPromotionRequest, 0, pageSize)
	for rows.Next() {
		rec, scanErr := r.scanStoredGmPromotion(ctx, rows)
		if scanErr != nil {
			return nil, nil, false, scanErr
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, false, fmt.Errorf("iterate gm_promotion_requests: %w", MapPGError(err))
	}

	hasMore := len(items) > pageSize
	if hasMore {
		items = items[:pageSize]
	}
	var nextCursor *uuid.UUID
	if hasMore && len(items) > 0 {
		last := items[len(items)-1].ID
		nextCursor = &last
	}
	return items, nextCursor, hasMore, nil
}

// ResolveGmPromotionRequest atomically transitions a promotion request from
// expectedStatus to newStatus, seals optional decisionReason under the schema
// DEK, and captures PostgreSQL 19 RETURNING OLD, NEW snapshots.
func (r *GovernanceRepository) ResolveGmPromotionRequest(
	ctx context.Context,
	db DBTX,
	reqID uuid.UUID,
	expectedStatus domain.GmPromotionStatus,
	newStatus domain.GmPromotionStatus,
	decisionReason string,
	decidedAt time.Time,
) (GmPromotionTransition, error) {
	if db == nil {
		db = r.pool
	}
	if reqID.IsNil() || !expectedStatus.IsValid() || !newStatus.IsValid() {
		return GmPromotionTransition{}, fmt.Errorf("%w: invalid gm promotion transition arguments", domain.ErrInvalidArgument)
	}

	var decisionEnc []byte
	if decisionReason != "" {
		var err error
		decisionEnc, err = r.sealColumnText(ctx, gmPromotionsTableName, gmPromotionsDecisionReasonCol, reqID.String(), decisionReason)
		if err != nil {
			return GmPromotionTransition{}, err
		}
	}

	const updateSQL = `
		UPDATE user_admin.gm_promotion_requests
		SET status = $3,
		    decision_reason_enc = COALESCE($4, decision_reason_enc),
		    decided_at = $5
		WHERE id = $1
		  AND status = $2
		RETURNING
			OLD.status, OLD.decided_at,
			NEW.id, NEW.requester_user_id, NEW.target_gm_user_id, NEW.status,
			NEW.request_note_enc, NEW.decision_reason_enc, NEW.decided_at, NEW.expires_at, NEW.created_at
	`
	return r.scanGmPromotionTransition(ctx, db.QueryRow(ctx, updateSQL, reqID.String(), string(expectedStatus), string(newStatus), decisionEnc, decidedAt.UTC()))
}

// ExpireStalePendingPromotionsForRequester marks any PENDING promotion request
// opened by requesterID whose expires_at <= now as EXPIRED and returns
// PostgreSQL 19 RETURNING OLD, NEW snapshots.
func (r *GovernanceRepository) ExpireStalePendingPromotionsForRequester(
	ctx context.Context,
	db DBTX,
	requesterID uuid.UserID,
	now time.Time,
) ([]GmPromotionTransition, error) {
	if db == nil {
		db = r.pool
	}
	if requesterID.IsNil() {
		return nil, fmt.Errorf("%w: requester_user_id must not be nil", domain.ErrInvalidArgument)
	}
	const updateSQL = `
		UPDATE user_admin.gm_promotion_requests
		SET status = 'EXPIRED',
		    decided_at = $2
		WHERE requester_user_id = $1
		  AND status = 'PENDING'
		  AND expires_at <= $2
		RETURNING
			OLD.status, OLD.decided_at,
			NEW.id, NEW.requester_user_id, NEW.target_gm_user_id, NEW.status,
			NEW.request_note_enc, NEW.decision_reason_enc, NEW.decided_at, NEW.expires_at, NEW.created_at
	`
	return r.queryGmPromotionTransitions(ctx, db, updateSQL, requesterID.String(), now.UTC())
}

// CancelPendingPromotionsForTargetGM atomically cancels every PENDING peer GM
// promotion request addressed to targetGMID (invoked on RevokeGameMasterRole
// and BanUser) and returns PostgreSQL 19 RETURNING OLD, NEW snapshots.
func (r *GovernanceRepository) CancelPendingPromotionsForTargetGM(
	ctx context.Context,
	db DBTX,
	targetGMID uuid.UserID,
	decidedAt time.Time,
) ([]GmPromotionTransition, error) {
	if db == nil {
		db = r.pool
	}
	if targetGMID.IsNil() {
		return nil, fmt.Errorf("%w: target_gm_user_id must not be nil", domain.ErrInvalidArgument)
	}
	const updateSQL = `
		UPDATE user_admin.gm_promotion_requests
		SET status = 'CANCELLED',
		    decided_at = $2
		WHERE target_gm_user_id = $1
		  AND status = 'PENDING'
		RETURNING
			OLD.status, OLD.decided_at,
			NEW.id, NEW.requester_user_id, NEW.target_gm_user_id, NEW.status,
			NEW.request_note_enc, NEW.decision_reason_enc, NEW.decided_at, NEW.expires_at, NEW.created_at
	`
	return r.queryGmPromotionTransitions(ctx, db, updateSQL, targetGMID.String(), decidedAt.UTC())
}

// CancelPendingPromotionsForRequester atomically cancels any PENDING promotion
// request opened by requesterID (invoked on BanUser or initial GM nomination)
// and returns PostgreSQL 19 RETURNING OLD, NEW snapshots.
func (r *GovernanceRepository) CancelPendingPromotionsForRequester(
	ctx context.Context,
	db DBTX,
	requesterID uuid.UserID,
	decidedAt time.Time,
) ([]GmPromotionTransition, error) {
	if db == nil {
		db = r.pool
	}
	if requesterID.IsNil() {
		return nil, fmt.Errorf("%w: requester_user_id must not be nil", domain.ErrInvalidArgument)
	}
	const updateSQL = `
		UPDATE user_admin.gm_promotion_requests
		SET status = 'CANCELLED',
		    decided_at = $2
		WHERE requester_user_id = $1
		  AND status = 'PENDING'
		RETURNING
			OLD.status, OLD.decided_at,
			NEW.id, NEW.requester_user_id, NEW.target_gm_user_id, NEW.status,
			NEW.request_note_enc, NEW.decision_reason_enc, NEW.decided_at, NEW.expires_at, NEW.created_at
	`
	return r.queryGmPromotionTransitions(ctx, db, updateSQL, requesterID.String(), decidedAt.UTC())
}

// CreateUserBan inserts an immutable governance ban record into
// user_admin.user_bans with reason_enc AEAD-sealed via the schema DEK bound to
// ban.ID (ADR-0010, ADR-0024).
func (r *GovernanceRepository) CreateUserBan(ctx context.Context, db DBTX, ban domain.UserBan) (domain.UserBan, error) {
	if db == nil {
		db = r.pool
	}
	if ban.ID.IsNil() || ban.UserID.IsNil() || ban.BannedByAdminID.IsNil() || !ban.PriorRole.IsValid() || ban.Reason == "" {
		return domain.UserBan{}, fmt.Errorf("%w: invalid user_bans record", domain.ErrInvalidArgument)
	}
	bannedAt := ban.BannedAt.UTC()
	if bannedAt.IsZero() {
		bannedAt = time.Now().UTC()
	}

	reasonEnc, err := r.sealColumnText(ctx, userBansTableName, userBansReasonCol, ban.ID.String(), ban.Reason)
	if err != nil {
		return domain.UserBan{}, err
	}

	const insertSQL = `
		INSERT INTO user_admin.user_bans (
			id,
			user_id,
			banned_by_admin_id,
			prior_role,
			reason_enc,
			banned_at,
			retention_expires_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING
			id, user_id, banned_by_admin_id, prior_role, reason_enc,
			banned_at, retention_expires_at, lifted_at, lifted_by_admin_id, lift_reason_enc
	`
	return r.scanUserBan(ctx, db.QueryRow(
		ctx,
		insertSQL,
		ban.ID.String(),
		ban.UserID.String(),
		ban.BannedByAdminID.String(),
		string(ban.PriorRole),
		reasonEnc,
		bannedAt,
		ban.RetentionExpiresAt,
	))
}

// LiftActiveUserBan atomically lifts the active (lifted_at IS NULL) ban for
// userID, sealing liftReason with row-bound AAD tied to the ban's UUIDv7 and
// returning PostgreSQL 19 RETURNING OLD, NEW snapshots (ADR-0010, ADR-0024).
func (r *GovernanceRepository) LiftActiveUserBan(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	liftedByAdminID uuid.UserID,
	liftReason string,
	liftedAt time.Time,
) (UserBanTransition, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() || liftedByAdminID.IsNil() || liftReason == "" {
		return UserBanTransition{}, fmt.Errorf("%w: user_id, lifted_by_admin_id, and lift_reason are required", domain.ErrInvalidArgument)
	}

	var rawBanID string
	const lockSQL = `
		SELECT id
		FROM user_admin.user_bans
		WHERE user_id = $1
		  AND lifted_at IS NULL
		FOR UPDATE
	`
	if err := db.QueryRow(ctx, lockSQL, userID.String()).Scan(&rawBanID); err != nil {
		return UserBanTransition{}, MapPGError(err)
	}
	banID, err := uuid.ParseNonNil(rawBanID)
	if err != nil {
		return UserBanTransition{}, fmt.Errorf("parse active ban id: %w", err)
	}

	liftReasonEnc, err := r.sealColumnText(ctx, userBansTableName, userBansLiftReasonCol, banID.String(), liftReason)
	if err != nil {
		return UserBanTransition{}, err
	}

	const updateSQL = `
		UPDATE user_admin.user_bans
		SET lifted_at = $2,
		    lifted_by_admin_id = $3,
		    lift_reason_enc = $4
		WHERE id = $1
		  AND lifted_at IS NULL
		RETURNING
			OLD.lifted_at, OLD.lifted_by_admin_id,
			NEW.id, NEW.user_id, NEW.banned_by_admin_id, NEW.prior_role, NEW.reason_enc,
			NEW.banned_at, NEW.retention_expires_at, NEW.lifted_at, NEW.lifted_by_admin_id, NEW.lift_reason_enc
	`
	var (
		oldLiftedAt    *time.Time
		oldLiftedByRaw *string

		newIDRaw       string
		newUserRaw     string
		newAdminRaw    string
		newPriorRole   string
		newReasonEnc   []byte
		newBannedAt    time.Time
		newRetentionAt *time.Time
		newLiftedAt    *time.Time
		newLiftedByRaw *string
		newLiftEnc     []byte
	)
	if scanErr := db.QueryRow(ctx, updateSQL, banID.String(), liftedAt.UTC(), liftedByAdminID.String(), liftReasonEnc).Scan(
		&oldLiftedAt, &oldLiftedByRaw,
		&newIDRaw, &newUserRaw, &newAdminRaw, &newPriorRole, &newReasonEnc,
		&newBannedAt, &newRetentionAt, &newLiftedAt, &newLiftedByRaw, &newLiftEnc,
	); scanErr != nil {
		return UserBanTransition{}, fmt.Errorf("lift active user_admin.user_bans: %w", MapPGError(scanErr))
	}

	ban, err := r.buildUserBan(ctx, newIDRaw, newUserRaw, newAdminRaw, newPriorRole, newReasonEnc, newBannedAt, newRetentionAt, newLiftedAt, newLiftedByRaw, newLiftEnc)
	if err != nil {
		return UserBanTransition{}, err
	}
	oldLiftedBy, err := parseOptionalUserID(oldLiftedByRaw)
	if err != nil {
		return UserBanTransition{}, fmt.Errorf("parse old lifted_by_admin_id: %w", err)
	}

	return UserBanTransition{
		Ban: ban,
		Old: UserBanAuditState{
			BanID:           ban.ID,
			UserID:          ban.UserID,
			BannedByAdminID: ban.BannedByAdminID,
			PriorRole:       ban.PriorRole,
			BannedAt:        ban.BannedAt,
			LiftedAt:        utcPtr(oldLiftedAt),
			LiftedByAdminID: oldLiftedBy,
		},
		New: UserBanAuditState{
			BanID:           ban.ID,
			UserID:          ban.UserID,
			BannedByAdminID: ban.BannedByAdminID,
			PriorRole:       ban.PriorRole,
			BannedAt:        ban.BannedAt,
			LiftedAt:        ban.LiftedAt,
			LiftedByAdminID: ban.LiftedByAdminID,
		},
	}, nil
}

// ScrubPromotionNotesForUser clears encrypted request_note_enc on all
// gm_promotion_requests authored by userID during GDPR Art. 17 erasure (ADR-0025).
func (r *GovernanceRepository) ScrubPromotionNotesForUser(ctx context.Context, db DBTX, userID uuid.UserID) (int64, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return 0, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	const scrubSQL = `
		UPDATE user_admin.gm_promotion_requests
		SET request_note_enc = NULL
		WHERE requester_user_id = $1
		  AND request_note_enc IS NOT NULL
	`
	tag, err := db.Exec(ctx, scrubSQL, userID.String())
	if err != nil {
		return 0, fmt.Errorf("scrub gm_promotion_requests notes for user: %w", MapPGError(err))
	}
	return tag.RowsAffected(), nil
}

// ScrubExpiredTerminalPromotionNotes clears request_note_enc and
// decision_reason_enc on up to limit terminal gm_promotion_requests older than
// cutoff (> 90d) using FOR UPDATE SKIP LOCKED (ADR-0025).
func (r *GovernanceRepository) ScrubExpiredTerminalPromotionNotes(ctx context.Context, db DBTX, cutoff time.Time, limit int) (int64, error) {
	if db == nil {
		db = r.pool
	}
	if limit <= 0 {
		return 0, fmt.Errorf("%w: limit must be > 0", domain.ErrInvalidArgument)
	}
	const scrubSQL = `
		WITH stale AS (
			SELECT id
			FROM user_admin.gm_promotion_requests
			WHERE status IN ('APPROVED', 'REJECTED', 'CANCELLED', 'EXPIRED')
			  AND COALESCE(decided_at, expires_at) <= $1
			  AND (request_note_enc IS NOT NULL OR decision_reason_enc IS NOT NULL)
			ORDER BY COALESCE(decided_at, expires_at) ASC, id ASC
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		)
		UPDATE user_admin.gm_promotion_requests AS g
		SET request_note_enc = NULL,
		    decision_reason_enc = NULL
		FROM stale
		WHERE g.id = stale.id
	`
	tag, err := db.Exec(ctx, scrubSQL, cutoff.UTC(), limit)
	if err != nil {
		return 0, fmt.Errorf("scrub expired terminal gm_promotion_requests notes: %w", MapPGError(err))
	}
	return tag.RowsAffected(), nil
}

// HasActiveBanForUserForUpdate locks and reports whether userID currently has an
// un-lifted user_admin.user_bans record.
func (r *GovernanceRepository) HasActiveBanForUserForUpdate(ctx context.Context, db DBTX, userID uuid.UserID) (bool, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return false, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	const querySQL = `
		SELECT id
		FROM user_admin.user_bans
		WHERE user_id = $1
		  AND lifted_at IS NULL
		FOR UPDATE
	`
	var rawID string
	err := db.QueryRow(ctx, querySQL, userID.String()).Scan(&rawID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("lock active ban for user: %w", MapPGError(err))
	}
	return true, nil
}

// SetActiveBanRetentionExpiry records a bounded Art. 17(3)(e) legal-hold
// retention_expires_at timestamp on userID's active un-lifted user_bans row
// (ADR-0025).
func (r *GovernanceRepository) SetActiveBanRetentionExpiry(ctx context.Context, db DBTX, userID uuid.UserID, retentionExpiresAt time.Time) (bool, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() || retentionExpiresAt.IsZero() {
		return false, fmt.Errorf("%w: user_id and retention_expires_at are required", domain.ErrInvalidArgument)
	}
	const updateSQL = `
		UPDATE user_admin.user_bans
		SET retention_expires_at = $2
		WHERE user_id = $1
		  AND lifted_at IS NULL
	`
	tag, err := db.Exec(ctx, updateSQL, userID.String(), retentionExpiresAt.UTC())
	if err != nil {
		return false, fmt.Errorf("set user_bans retention_expires_at: %w", MapPGError(err))
	}
	return tag.RowsAffected() > 0, nil
}

// ScrubExpiredBanHolds clears up to limit bounded Art. 17(3)(e) ban-evasion
// holds whose retention_expires_at <= now (overwriting reason_enc with a
// zero-PII schema-sealed tombstone and clearing lift_reason_enc and
// retention_expires_at in compliance with REVOKE DELETE; ADR-0025).
func (r *GovernanceRepository) ScrubExpiredBanHolds(ctx context.Context, db DBTX, now time.Time, limit int) (int64, error) {
	if db == nil {
		db = r.pool
	}
	if limit <= 0 {
		return 0, fmt.Errorf("%w: limit must be > 0", domain.ErrInvalidArgument)
	}
	const selectSQL = `
		SELECT id
		FROM user_admin.user_bans
		WHERE retention_expires_at IS NOT NULL
		  AND retention_expires_at <= $1
		ORDER BY retention_expires_at ASC, id ASC
		LIMIT $2
		FOR UPDATE SKIP LOCKED
	`
	rows, err := db.Query(ctx, selectSQL, now.UTC(), limit)
	if err != nil {
		return 0, fmt.Errorf("select expired user_bans holds: %w", MapPGError(err))
	}
	var ids []uuid.UUID
	for rows.Next() {
		var rawID string
		if scanErr := rows.Scan(&rawID); scanErr != nil {
			rows.Close()
			return 0, fmt.Errorf("scan expired user_bans id: %w", scanErr)
		}
		parsedID, parseErr := uuid.ParseNonNil(rawID)
		if parseErr != nil {
			rows.Close()
			return 0, fmt.Errorf("parse expired user_bans id: %w", parseErr)
		}
		ids = append(ids, parsedID)
	}
	if iterErr := rows.Err(); iterErr != nil {
		rows.Close()
		return 0, fmt.Errorf("iterate expired user_bans holds: %w", iterErr)
	}
	rows.Close()

	var updated int64
	for _, id := range ids {
		tombstoneEnc, sealErr := r.sealColumnText(ctx, userBansTableName, userBansReasonCol, id.String(), "ART_17_3_E_HOLD_EXPIRED")
		if sealErr != nil {
			return updated, sealErr
		}
		const clearSQL = `
			UPDATE user_admin.user_bans
			SET reason_enc = $2,
			    lift_reason_enc = NULL,
			    retention_expires_at = NULL
			WHERE id = $1
			  AND retention_expires_at IS NOT NULL
		`
		tag, updErr := db.Exec(ctx, clearSQL, id.String(), tombstoneEnc)
		if updErr != nil {
			return updated, fmt.Errorf("clear expired user_bans hold: %w", MapPGError(updErr))
		}
		updated += tag.RowsAffected()
	}
	return updated, nil
}

func (r *GovernanceRepository) sealColumnText(ctx context.Context, table, column, rowID, plaintext string) ([]byte, error) {
	aad := crypto.ColumnAAD(schemaName, table, column, rowID)
	sealed, err := r.keyRing.Seal(ctx, aad, []byte(plaintext))
	if err != nil {
		return nil, fmt.Errorf("seal %s.%s: %w", table, column, err)
	}
	return sealed, nil
}

func (r *GovernanceRepository) openColumnText(ctx context.Context, table, column, rowID string, ciphertext []byte) (string, error) {
	if len(ciphertext) == 0 {
		return "", nil
	}
	aad := crypto.ColumnAAD(schemaName, table, column, rowID)
	plain, err := r.keyRing.Open(ctx, aad, ciphertext)
	if err != nil {
		return "", fmt.Errorf("open %s.%s: %w", table, column, err)
	}
	return string(plain), nil
}

func (r *GovernanceRepository) queryGmPromotionTransitions(
	ctx context.Context,
	db DBTX,
	query string,
	args ...any,
) ([]GmPromotionTransition, error) {
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("update gm_promotion_requests: %w", MapPGError(err))
	}
	defer rows.Close()

	out := make([]GmPromotionTransition, 0)
	for rows.Next() {
		tr, scanErr := r.scanGmPromotionTransition(ctx, rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, tr)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate gm_promotion_requests transitions: %w", MapPGError(err))
	}
	return out, nil
}

type rawGmPromotionRow struct {
	id          string
	requesterID string
	targetGMID  string
	status      string
	reqNoteEnc  []byte
	decisionEnc []byte
	decidedAt   *time.Time
	expiresAt   time.Time
	createdAt   time.Time
}

func (w *rawGmPromotionRow) scanTargets(prefix ...any) []any {
	return append(prefix,
		&w.id, &w.requesterID, &w.targetGMID, &w.status,
		&w.reqNoteEnc, &w.decisionEnc, &w.decidedAt, &w.expiresAt, &w.createdAt,
	)
}

func (r *GovernanceRepository) scanStoredGmPromotion(ctx context.Context, row pgx.Row) (StoredGmPromotionRequest, error) {
	var raw rawGmPromotionRow
	if err := row.Scan(raw.scanTargets()...); err != nil {
		return StoredGmPromotionRequest{}, MapPGError(err)
	}
	return r.buildStoredGmPromotion(ctx, raw)
}

func (r *GovernanceRepository) scanGmPromotionTransition(ctx context.Context, row pgx.Row) (GmPromotionTransition, error) {
	var (
		oldStatusRaw string
		oldDecidedAt *time.Time
		raw          rawGmPromotionRow
	)
	if err := row.Scan(raw.scanTargets(&oldStatusRaw, &oldDecidedAt)...); err != nil {
		return GmPromotionTransition{}, MapPGError(err)
	}
	oldStatus, err := domain.ParseGmPromotionStatus(oldStatusRaw)
	if err != nil {
		return GmPromotionTransition{}, err
	}
	rec, err := r.buildStoredGmPromotion(ctx, raw)
	if err != nil {
		return GmPromotionTransition{}, err
	}
	return GmPromotionTransition{
		Request: rec,
		Old: GmPromotionAuditState{
			RequestID:       rec.ID,
			RequesterUserID: rec.RequesterUserID,
			TargetGMUserID:  rec.TargetGMUserID,
			Status:          oldStatus,
			DecidedAt:       utcPtr(oldDecidedAt),
			ExpiresAt:       rec.ExpiresAt,
		},
		New: GmPromotionAuditState{
			RequestID:       rec.ID,
			RequesterUserID: rec.RequesterUserID,
			TargetGMUserID:  rec.TargetGMUserID,
			Status:          rec.Status,
			DecidedAt:       rec.DecidedAt,
			ExpiresAt:       rec.ExpiresAt,
		},
	}, nil
}

func (r *GovernanceRepository) buildStoredGmPromotion(ctx context.Context, raw rawGmPromotionRow) (StoredGmPromotionRequest, error) {
	id, err := uuid.ParseNonNil(raw.id)
	if err != nil {
		return StoredGmPromotionRequest{}, fmt.Errorf("parse gm_promotion_requests.id: %w", err)
	}
	requesterID, err := uuid.ParseUserID(raw.requesterID)
	if err != nil {
		return StoredGmPromotionRequest{}, fmt.Errorf("parse gm_promotion_requests.requester_user_id: %w", err)
	}
	targetGMID, err := uuid.ParseUserID(raw.targetGMID)
	if err != nil {
		return StoredGmPromotionRequest{}, fmt.Errorf("parse gm_promotion_requests.target_gm_user_id: %w", err)
	}
	status, err := domain.ParseGmPromotionStatus(raw.status)
	if err != nil {
		return StoredGmPromotionRequest{}, err
	}
	decisionReason, err := r.openColumnText(ctx, gmPromotionsTableName, gmPromotionsDecisionReasonCol, id.String(), raw.decisionEnc)
	if err != nil {
		return StoredGmPromotionRequest{}, err
	}
	return StoredGmPromotionRequest{
		ID:              id,
		RequesterUserID: requesterID,
		TargetGMUserID:  targetGMID,
		Status:          status,
		RequestNoteEnc:  raw.reqNoteEnc,
		DecisionReason:  decisionReason,
		DecidedAt:       utcPtr(raw.decidedAt),
		ExpiresAt:       raw.expiresAt.UTC(),
		CreatedAt:       raw.createdAt.UTC(),
	}, nil
}

func (r *GovernanceRepository) scanUserBan(ctx context.Context, row pgx.Row) (domain.UserBan, error) {
	var (
		rawID         string
		rawUserID     string
		rawAdminID    string
		rawPriorRole  string
		reasonEnc     []byte
		bannedAt      time.Time
		retentionAt   *time.Time
		liftedAt      *time.Time
		liftedByRaw   *string
		liftReasonEnc []byte
	)
	if err := row.Scan(
		&rawID, &rawUserID, &rawAdminID, &rawPriorRole, &reasonEnc,
		&bannedAt, &retentionAt, &liftedAt, &liftedByRaw, &liftReasonEnc,
	); err != nil {
		return domain.UserBan{}, MapPGError(err)
	}
	return r.buildUserBan(ctx, rawID, rawUserID, rawAdminID, rawPriorRole, reasonEnc, bannedAt, retentionAt, liftedAt, liftedByRaw, liftReasonEnc)
}

func (r *GovernanceRepository) buildUserBan(
	ctx context.Context,
	rawID, rawUserID, rawAdminID, rawPriorRole string,
	reasonEnc []byte,
	bannedAt time.Time,
	retentionAt, liftedAt *time.Time,
	liftedByRaw *string,
	liftReasonEnc []byte,
) (domain.UserBan, error) {
	id, err := uuid.ParseNonNil(rawID)
	if err != nil {
		return domain.UserBan{}, fmt.Errorf("parse user_bans.id: %w", err)
	}
	userID, err := uuid.ParseUserID(rawUserID)
	if err != nil {
		return domain.UserBan{}, fmt.Errorf("parse user_bans.user_id: %w", err)
	}
	adminID, err := uuid.ParseUserID(rawAdminID)
	if err != nil {
		return domain.UserBan{}, fmt.Errorf("parse user_bans.banned_by_admin_id: %w", err)
	}
	priorRole, err := domain.ParseRole(rawPriorRole)
	if err != nil {
		return domain.UserBan{}, err
	}
	liftedBy, err := parseOptionalUserID(liftedByRaw)
	if err != nil {
		return domain.UserBan{}, fmt.Errorf("parse user_bans.lifted_by_admin_id: %w", err)
	}
	reason, err := r.openColumnText(ctx, userBansTableName, userBansReasonCol, id.String(), reasonEnc)
	if err != nil {
		return domain.UserBan{}, err
	}
	liftReason, err := r.openColumnText(ctx, userBansTableName, userBansLiftReasonCol, id.String(), liftReasonEnc)
	if err != nil {
		return domain.UserBan{}, err
	}
	return domain.UserBan{
		ID:                 id,
		UserID:             userID,
		BannedByAdminID:    adminID,
		PriorRole:          priorRole,
		Reason:             reason,
		BannedAt:           bannedAt.UTC(),
		RetentionExpiresAt: utcPtr(retentionAt),
		LiftedAt:           utcPtr(liftedAt),
		LiftedByAdminID:    liftedBy,
		LiftReason:         liftReason,
	}, nil
}

func scanSystemState(row pgx.Row) (domain.SystemState, error) {
	var (
		completedAt   time.Time
		rawAdminID    string
		serviceVer    string
		environment   string
		gmNominatedAt *time.Time
		rawGMUserID   *string
	)
	if err := row.Scan(&completedAt, &rawAdminID, &serviceVer, &environment, &gmNominatedAt, &rawGMUserID); err != nil {
		return domain.SystemState{}, MapPGError(err)
	}
	adminID, err := uuid.ParseUserID(rawAdminID)
	if err != nil {
		return domain.SystemState{}, fmt.Errorf("parse system_state.initial_system_admin_id: %w", err)
	}
	gmID, err := parseOptionalUserID(rawGMUserID)
	if err != nil {
		return domain.SystemState{}, fmt.Errorf("parse system_state.initial_gm_user_id: %w", err)
	}
	return domain.SystemState{
		BootstrapCompletedAt:    completedAt.UTC(),
		InitialSystemAdminID:    adminID,
		BootstrapServiceVersion: serviceVer,
		Environment:             environment,
		InitialGMNominatedAt:    utcPtr(gmNominatedAt),
		InitialGMUserID:         gmID,
	}, nil
}

func parseOptionalUserID(raw *string) (*uuid.UserID, error) {
	if raw == nil || *raw == "" {
		return nil, nil
	}
	parsed, err := uuid.ParseUserID(*raw)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
