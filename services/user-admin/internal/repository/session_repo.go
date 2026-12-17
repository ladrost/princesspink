// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

// StoredSession represents a persisted row in user_admin.sessions supporting
// refresh-token family rotation, reuse detection, Eco Modus two-state active
// presence, and GDPR PRIVACY_ONLY / BOOTSTRAP_ONBOARDING_ONLY scopes
// (ADR-0010, ADR-0017, ADR-0018, ADR-0024, ADR-0025).
type StoredSession struct {
	// ID is the immutable RFC 9562 UUIDv7 session identifier.
	ID uuid.UUID

	// UserID identifies the authenticated user.
	UserID uuid.UserID

	// TokenFamilyID groups rotated refresh tokens for reuse-detection revocation.
	TokenFamilyID uuid.UUID

	// RefreshTokenHash holds the 48-byte SHA-384 digest of the opaque refresh token.
	RefreshTokenHash []byte

	// Scope constrains session authorization (FULL, BOOTSTRAP_ONBOARDING_ONLY, PRIVACY_ONLY).
	Scope domain.SessionScope

	// MFAVerifiedAt records when MFA verification completed for this session (or step-up).
	MFAVerifiedAt *time.Time

	// UserAgentHash holds either 0 bytes or the 48-byte HMAC-SHA-384 digest of the client User-Agent.
	UserAgentHash []byte

	// IPPrefixEnc holds the optional per-user PII DEK ciphertext of the anonymized IP prefix.
	IPPrefixEnc []byte

	// LastPresenceAt tracks active two-state presence for Eco Modus (ADR-0018).
	LastPresenceAt time.Time

	// ExpiresAt is the UTC refresh-session expiration timestamp.
	ExpiresAt time.Time

	// RevokedAt records when the session was rotated or revoked, if any.
	RevokedAt *time.Time

	// RevokedReason records the bounded revocation reason (ROTATED, TOKEN_REUSE, EXPLICIT_LOGOUT, etc.).
	RevokedReason *string

	// CreatedAt is the UTC creation timestamp.
	CreatedAt time.Time
}

// RevokedSessionSummary captures the non-PII metadata of a session transitioned
// to revoked during logout, family reuse detection, or bulk revocation.
type RevokedSessionSummary struct {
	// ID is the revoked session UUIDv7.
	ID uuid.UUID

	// UserID is the owning user UUIDv7.
	UserID uuid.UserID

	// Scope is the session's authorization scope prior to revocation.
	Scope domain.SessionScope
}

// SessionRepository manages rotating refresh-token sessions and Eco Modus
// active-role presence queries against user_admin.sessions (ADR-0010, ADR-0018).
type SessionRepository struct {
	pool DBTX
}

// NewSessionRepository constructs a [SessionRepository] backed by pool.
func NewSessionRepository(pool *pgxpool.Pool) (*SessionRepository, error) {
	if pool == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return newSessionRepository(pool)
}

func newSessionRepository(db DBTX) (*SessionRepository, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return &SessionRepository{pool: db}, nil
}

// CreateSession inserts a new session row into user_admin.sessions inside db.
func (r *SessionRepository) CreateSession(ctx context.Context, db DBTX, sess StoredSession) error {
	if db == nil {
		db = r.pool
	}
	if sess.ID.IsNil() || sess.UserID.IsNil() || sess.TokenFamilyID.IsNil() || len(sess.RefreshTokenHash) != 48 || !sess.Scope.IsValid() {
		return fmt.Errorf("%w: invalid session record", domain.ErrInvalidArgument)
	}
	uaHash := sess.UserAgentHash
	if uaHash == nil {
		uaHash = []byte{}
	}
	if len(uaHash) != 0 && len(uaHash) != 48 {
		return fmt.Errorf("%w: user_agent_hash must be 0 or 48 bytes (got %d)", domain.ErrInvalidArgument, len(uaHash))
	}
	createdAt := sess.CreatedAt.UTC()
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	lastPresence := sess.LastPresenceAt.UTC()
	if lastPresence.IsZero() {
		lastPresence = createdAt
	}

	const insertSQL = `
		INSERT INTO user_admin.sessions (
			id,
			user_id,
			token_family_id,
			refresh_token_hash,
			session_scope,
			mfa_verified_at,
			user_agent_hash,
			ip_prefix_enc,
			last_presence_at,
			expires_at,
			revoked_at,
			revoked_reason,
			created_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
	`
	if _, err := db.Exec(
		ctx,
		insertSQL,
		sess.ID.String(),
		sess.UserID.String(),
		sess.TokenFamilyID.String(),
		sess.RefreshTokenHash,
		string(sess.Scope),
		sess.MFAVerifiedAt,
		uaHash,
		sess.IPPrefixEnc,
		lastPresence,
		sess.ExpiresAt.UTC(),
		sess.RevokedAt,
		sess.RevokedReason,
		createdAt,
	); err != nil {
		return fmt.Errorf("insert user_admin.sessions: %w", err)
	}
	return nil
}

// GetSessionByID fetches a session row by its UUIDv7 identifier.
func (r *SessionRepository) GetSessionByID(ctx context.Context, db DBTX, sessionID uuid.UUID) (StoredSession, error) {
	if db == nil {
		db = r.pool
	}
	if sessionID.IsNil() {
		return StoredSession{}, fmt.Errorf("%w: session_id must not be nil", domain.ErrInvalidArgument)
	}
	const query = `
		SELECT
			id, user_id, token_family_id, refresh_token_hash, session_scope,
			mfa_verified_at, user_agent_hash, ip_prefix_enc, last_presence_at,
			expires_at, revoked_at, revoked_reason, created_at
		FROM user_admin.sessions
		WHERE id = $1
	`
	return scanStoredSession(db.QueryRow(ctx, query, sessionID.String()))
}

// GetSessionByRefreshHash fetches a session row (including previously rotated
// or revoked rows so reuse detection works) by its 48-byte SHA-384 refresh
// token digest.
func (r *SessionRepository) GetSessionByRefreshHash(ctx context.Context, db DBTX, refreshHash []byte) (StoredSession, error) {
	if db == nil {
		db = r.pool
	}
	if len(refreshHash) != 48 {
		return StoredSession{}, fmt.Errorf("%w: refresh_token_hash must be 48 bytes", domain.ErrInvalidArgument)
	}
	const query = `
		SELECT
			id, user_id, token_family_id, refresh_token_hash, session_scope,
			mfa_verified_at, user_agent_hash, ip_prefix_enc, last_presence_at,
			expires_at, revoked_at, revoked_reason, created_at
		FROM user_admin.sessions
		WHERE refresh_token_hash = $1
	`
	return scanStoredSession(db.QueryRow(ctx, query, refreshHash))
}

// MarkSessionRotated atomically marks an unrevoked session as rotated. Returns
// (false, nil) when a concurrent call already rotated or revoked the session so
// the caller can trigger token-family reuse revocation.
func (r *SessionRepository) MarkSessionRotated(ctx context.Context, db DBTX, sessionID uuid.UUID, rotatedAt time.Time) (bool, error) {
	if db == nil {
		db = r.pool
	}
	if sessionID.IsNil() {
		return false, fmt.Errorf("%w: session_id must not be nil", domain.ErrInvalidArgument)
	}
	const updateSQL = `
		UPDATE user_admin.sessions
		SET revoked_at = $2,
		    revoked_reason = 'ROTATED'
		WHERE id = $1
		  AND revoked_at IS NULL
	`
	tag, err := db.Exec(ctx, updateSQL, sessionID.String(), rotatedAt.UTC())
	if err != nil {
		return false, fmt.Errorf("mark session rotated: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// RevokeSessionFamily revokes all unrevoked sessions sharing tokenFamilyID and
// returns summaries of the revoked sessions.
func (r *SessionRepository) RevokeSessionFamily(
	ctx context.Context,
	db DBTX,
	tokenFamilyID uuid.UUID,
	reason string,
	revokedAt time.Time,
) ([]RevokedSessionSummary, error) {
	if db == nil {
		db = r.pool
	}
	if tokenFamilyID.IsNil() {
		return nil, fmt.Errorf("%w: token_family_id must not be nil", domain.ErrInvalidArgument)
	}
	const updateSQL = `
		UPDATE user_admin.sessions
		SET revoked_at = $2,
		    revoked_reason = $3
		WHERE token_family_id = $1
		  AND revoked_at IS NULL
		RETURNING id, user_id, session_scope
	`
	return queryRevokedSessionSummaries(ctx, db, updateSQL, tokenFamilyID.String(), revokedAt.UTC(), reason)
}

// RevokeSessionByID revokes a single unrevoked session owned by userID.
func (r *SessionRepository) RevokeSessionByID(
	ctx context.Context,
	db DBTX,
	sessionID uuid.UUID,
	userID uuid.UserID,
	reason string,
	revokedAt time.Time,
) (RevokedSessionSummary, bool, error) {
	if db == nil {
		db = r.pool
	}
	if sessionID.IsNil() || userID.IsNil() {
		return RevokedSessionSummary{}, false, fmt.Errorf("%w: session_id and user_id are required", domain.ErrInvalidArgument)
	}
	const updateSQL = `
		UPDATE user_admin.sessions
		SET revoked_at = $3,
		    revoked_reason = $4
		WHERE id = $1
		  AND user_id = $2
		  AND revoked_at IS NULL
		RETURNING id, user_id, session_scope
	`
	var (
		rawID    string
		rawUID   string
		rawScope string
	)
	err := db.QueryRow(ctx, updateSQL, sessionID.String(), userID.String(), revokedAt.UTC(), reason).Scan(&rawID, &rawUID, &rawScope)
	if errors.Is(err, pgx.ErrNoRows) {
		return RevokedSessionSummary{}, false, nil
	}
	if err != nil {
		return RevokedSessionSummary{}, false, fmt.Errorf("revoke session by id: %w", err)
	}
	parsedID, err := uuid.ParseNonNil(rawID)
	if err != nil {
		return RevokedSessionSummary{}, false, fmt.Errorf("parse revoked session id: %w", err)
	}
	parsedUID, err := uuid.ParseUserID(rawUID)
	if err != nil {
		return RevokedSessionSummary{}, false, fmt.Errorf("parse revoked session user_id: %w", err)
	}
	return RevokedSessionSummary{
		ID:     parsedID,
		UserID: parsedUID,
		Scope:  domain.SessionScope(rawScope),
	}, true, nil
}

// RevokeAllUserSessions revokes every active session belonging to userID and
// returns summaries of all revoked sessions.
func (r *SessionRepository) RevokeAllUserSessions(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	reason string,
	revokedAt time.Time,
) ([]RevokedSessionSummary, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return nil, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	const updateSQL = `
		UPDATE user_admin.sessions
		SET revoked_at = $2,
		    revoked_reason = $3
		WHERE user_id = $1
		  AND revoked_at IS NULL
		RETURNING id, user_id, session_scope
	`
	return queryRevokedSessionSummaries(ctx, db, updateSQL, userID.String(), revokedAt.UTC(), reason)
}

// RevokeUserSessionsByScope revokes every active unrevoked session for userID
// matching scope (for example, downgrading FULL sessions when entering GDPR
// RESTRICTED or ERASURE_PENDING PRIVACY_ONLY scope; ADR-0025).
func (r *SessionRepository) RevokeUserSessionsByScope(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	scope domain.SessionScope,
	reason string,
	revokedAt time.Time,
) ([]RevokedSessionSummary, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() || !scope.IsValid() {
		return nil, fmt.Errorf("%w: valid user_id and session scope are required", domain.ErrInvalidArgument)
	}
	const updateSQL = `
		UPDATE user_admin.sessions
		SET revoked_at = $3,
		    revoked_reason = $4
		WHERE user_id = $1
		  AND session_scope = $2
		  AND revoked_at IS NULL
		RETURNING id, user_id, session_scope
	`
	return queryRevokedSessionSummaries(ctx, db, updateSQL, userID.String(), scope.String(), revokedAt.UTC(), reason)
}

// ScrubSessionsForErasure permanently zeroes ip_prefix_enc and user_agent_hash
// across all sessions belonging to userID during GDPR Art. 17 Phase B erasure
// (ADR-0025).
func (r *SessionRepository) ScrubSessionsForErasure(ctx context.Context, db DBTX, userID uuid.UserID) (int64, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return 0, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	const scrubSQL = `
		UPDATE user_admin.sessions
		SET ip_prefix_enc = NULL,
		    user_agent_hash = '\x'::bytea
		WHERE user_id = $1
		  AND (ip_prefix_enc IS NOT NULL OR octet_length(user_agent_hash) > 0)
	`
	tag, err := db.Exec(ctx, scrubSQL, userID.String())
	if err != nil {
		return 0, fmt.Errorf("scrub user_admin.sessions for erasure: %w", MapPGError(err))
	}
	return tag.RowsAffected(), nil
}

// PurgeExpiredSessions hard-deletes up to limit expired or revoked sessions
// older than cutoff using FOR UPDATE SKIP LOCKED for replica-safe gdpr-sweep
// execution (ADR-0025).
func (r *SessionRepository) PurgeExpiredSessions(ctx context.Context, db DBTX, cutoff time.Time, limit int) (int64, error) {
	if db == nil {
		db = r.pool
	}
	if limit <= 0 {
		return 0, fmt.Errorf("%w: limit must be > 0", domain.ErrInvalidArgument)
	}
	const purgeSQL = `
		WITH expired AS (
			SELECT id
			FROM user_admin.sessions
			WHERE (revoked_at IS NOT NULL AND revoked_at <= $1)
			   OR (revoked_at IS NULL AND expires_at <= $1)
			ORDER BY COALESCE(revoked_at, expires_at) ASC, id ASC
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		)
		DELETE FROM user_admin.sessions AS s
		USING expired
		WHERE s.id = expired.id
	`
	tag, err := db.Exec(ctx, purgeSQL, cutoff.UTC(), limit)
	if err != nil {
		return 0, fmt.Errorf("purge expired user_admin.sessions: %w", MapPGError(err))
	}
	return tag.RowsAffected(), nil
}

// UpgradeOnboardingSession promotes an active BOOTSTRAP_ONBOARDING_ONLY session
// to FULL once mandatory password rotation and MFA enrollment are both complete
// (ADR-0017).
func (r *SessionRepository) UpgradeOnboardingSession(
	ctx context.Context,
	db DBTX,
	sessionID uuid.UUID,
	userID uuid.UserID,
	mfaVerifiedAt *time.Time,
	now time.Time,
) (bool, error) {
	if db == nil {
		db = r.pool
	}
	if sessionID.IsNil() || userID.IsNil() {
		return false, fmt.Errorf("%w: session_id and user_id are required", domain.ErrInvalidArgument)
	}
	const updateSQL = `
		UPDATE user_admin.sessions
		SET session_scope = 'FULL',
		    mfa_verified_at = COALESCE($3, mfa_verified_at),
		    last_presence_at = $4
		WHERE id = $1
		  AND user_id = $2
		  AND revoked_at IS NULL
		  AND session_scope = 'BOOTSTRAP_ONBOARDING_ONLY'
	`
	tag, err := db.Exec(ctx, updateSQL, sessionID.String(), userID.String(), mfaVerifiedAt, now.UTC())
	if err != nil {
		return false, fmt.Errorf("upgrade onboarding session: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// StampSessionMFAVerified updates mfa_verified_at and last_presence_at on an
// active session (used during MFA confirmation or fresh Tier H step-up).
func (r *SessionRepository) StampSessionMFAVerified(
	ctx context.Context,
	db DBTX,
	sessionID uuid.UUID,
	userID uuid.UserID,
	mfaVerifiedAt time.Time,
) error {
	if db == nil {
		db = r.pool
	}
	if sessionID.IsNil() || userID.IsNil() {
		return fmt.Errorf("%w: session_id and user_id are required", domain.ErrInvalidArgument)
	}
	ts := mfaVerifiedAt.UTC()
	const updateSQL = `
		UPDATE user_admin.sessions
		SET mfa_verified_at = $3,
		    last_presence_at = $3
		WHERE id = $1
		  AND user_id = $2
		  AND revoked_at IS NULL
	`
	if _, err := db.Exec(ctx, updateSQL, sessionID.String(), userID.String(), ts); err != nil {
		return fmt.Errorf("stamp session mfa_verified_at: %w", err)
	}
	return nil
}

// CountActivePresenceByRole returns the number of currently active FULL
// sessions belonging to ACTIVE users of role whose last_presence_at falls
// within the Eco Modus two-state presence window (ADR-0018, ADR-0025).
func (r *SessionRepository) CountActivePresenceByRole(
	ctx context.Context,
	db DBTX,
	role domain.Role,
	presenceCutoff time.Time,
	now time.Time,
) (int64, error) {
	if db == nil {
		db = r.pool
	}
	if !role.IsValid() {
		return 0, fmt.Errorf("%w: invalid role %q", domain.ErrInvalidArgument, role)
	}
	const countSQL = `
		SELECT COUNT(*)
		FROM user_admin.sessions AS s
		INNER JOIN user_admin.users AS u ON u.id = s.user_id
		WHERE u.role = $1
		  AND u.status = 'ACTIVE'
		  AND s.session_scope = 'FULL'
		  AND s.revoked_at IS NULL
		  AND s.expires_at > $2
		  AND s.last_presence_at >= $3
	`
	var count int64
	if err := db.QueryRow(ctx, countSQL, string(role), now.UTC(), presenceCutoff.UTC()).Scan(&count); err != nil {
		return 0, fmt.Errorf("count active role presence: %w", err)
	}
	return count, nil
}

func queryRevokedSessionSummaries(ctx context.Context, db DBTX, sqlStmt string, args ...any) ([]RevokedSessionSummary, error) {
	rows, err := db.Query(ctx, sqlStmt, args...)
	if err != nil {
		return nil, fmt.Errorf("revoke sessions: %w", err)
	}
	defer rows.Close()

	var summaries []RevokedSessionSummary
	for rows.Next() {
		var (
			rawID    string
			rawUID   string
			rawScope string
		)
		if scanErr := rows.Scan(&rawID, &rawUID, &rawScope); scanErr != nil {
			return nil, fmt.Errorf("scan revoked session summary: %w", scanErr)
		}
		parsedID, err := uuid.ParseNonNil(rawID)
		if err != nil {
			return nil, fmt.Errorf("parse revoked session id: %w", err)
		}
		parsedUID, err := uuid.ParseUserID(rawUID)
		if err != nil {
			return nil, fmt.Errorf("parse revoked session user_id: %w", err)
		}
		summaries = append(summaries, RevokedSessionSummary{
			ID:     parsedID,
			UserID: parsedUID,
			Scope:  domain.SessionScope(rawScope),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate revoked session summaries: %w", err)
	}
	return summaries, nil
}

func scanStoredSession(row pgx.Row) (StoredSession, error) {
	var (
		rawID       string
		rawUserID   string
		rawFamilyID string
		rawScope    string
		sess        StoredSession
	)
	err := row.Scan(
		&rawID,
		&rawUserID,
		&rawFamilyID,
		&sess.RefreshTokenHash,
		&rawScope,
		&sess.MFAVerifiedAt,
		&sess.UserAgentHash,
		&sess.IPPrefixEnc,
		&sess.LastPresenceAt,
		&sess.ExpiresAt,
		&sess.RevokedAt,
		&sess.RevokedReason,
		&sess.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return StoredSession{}, domain.ErrNotFound
	}
	if err != nil {
		return StoredSession{}, fmt.Errorf("scan user_admin.sessions: %w", err)
	}
	parsedID, err := uuid.ParseNonNil(rawID)
	if err != nil {
		return StoredSession{}, fmt.Errorf("parse session id: %w", err)
	}
	parsedUID, err := uuid.ParseUserID(rawUserID)
	if err != nil {
		return StoredSession{}, fmt.Errorf("parse session user_id: %w", err)
	}
	parsedFamilyID, err := uuid.ParseNonNil(rawFamilyID)
	if err != nil {
		return StoredSession{}, fmt.Errorf("parse session token_family_id: %w", err)
	}
	sess.ID = parsedID
	sess.UserID = parsedUID
	sess.TokenFamilyID = parsedFamilyID
	sess.Scope = domain.SessionScope(rawScope)
	sess.LastPresenceAt = sess.LastPresenceAt.UTC()
	sess.ExpiresAt = sess.ExpiresAt.UTC()
	sess.CreatedAt = sess.CreatedAt.UTC()
	return sess, nil
}
