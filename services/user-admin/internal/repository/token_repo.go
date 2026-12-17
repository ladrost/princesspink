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

// AuthTokenRecord represents a single-use SHA-384-hashed email verification or
// password reset token persisted in user_admin.* (ADR-0007, ADR-0010).
type AuthTokenRecord struct {
	// ID is the RFC 9562 UUIDv7 row identifier.
	ID uuid.UUID

	// UserID is the owning user UUIDv7.
	UserID uuid.UserID

	// TokenHash holds the 48-byte SHA-384 digest of the >= 256-bit crypto/rand token.
	TokenHash []byte

	// ExpiresAt is the UTC expiration timestamp.
	ExpiresAt time.Time

	// UsedAt records when the single-use token was consumed, if used.
	UsedAt *time.Time

	// CreatedAt is the UTC creation timestamp.
	CreatedAt time.Time
}

// EmailChangeTokenRecord represents a persisted single-use GDPR Art. 16 email
// change verification token in user_admin.email_change_tokens (ADR-0024,
// ADR-0025).
type EmailChangeTokenRecord struct {
	// ID is the RFC 9562 UUIDv7 row identifier bound into new_email_enc AAD.
	ID uuid.UUID

	// UserID is the owning user UUIDv7.
	UserID uuid.UserID

	// NewEmailEnc holds the ppenc1 AEAD ciphertext sealed via per-user user_pii_dek.
	NewEmailEnc []byte

	// NewEmailBidx holds the 48-byte HMAC-SHA-384 blind index of the candidate new email.
	NewEmailBidx []byte

	// BidxKeyVersion records the HMAC key version used for NewEmailBidx.
	BidxKeyVersion uint16

	// TokenHash holds the 48-byte SHA-384 digest of the >= 256-bit crypto/rand token.
	TokenHash []byte

	// ExpiresAt is the UTC expiration timestamp (default 24h TTL).
	ExpiresAt time.Time

	// UsedAt records when the single-use token was confirmed, if used.
	UsedAt *time.Time

	// CreatedAt is the UTC creation timestamp.
	CreatedAt time.Time
}

// AuthTokenRepository persists and atomically consumes single-use hashed email
// verification and password reset tokens (ADR-0010).
type AuthTokenRepository struct {
	pool DBTX
}

// NewAuthTokenRepository constructs an [AuthTokenRepository] backed by pool.
func NewAuthTokenRepository(pool *pgxpool.Pool) (*AuthTokenRepository, error) {
	if pool == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return newAuthTokenRepository(pool)
}

func newAuthTokenRepository(db DBTX) (*AuthTokenRepository, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return &AuthTokenRepository{pool: db}, nil
}

// CreateEmailVerificationToken inserts a single-use SHA-384-hashed verification
// token into user_admin.email_verification_tokens.
func (r *AuthTokenRepository) CreateEmailVerificationToken(ctx context.Context, db DBTX, rec AuthTokenRecord) error {
	return r.insertToken(ctx, db, "user_admin.email_verification_tokens", rec)
}

// ConsumeEmailVerificationToken atomically marks an unused, unexpired email
// verification token consumed by its 48-byte SHA-384 hash and returns the
// consumed record.
func (r *AuthTokenRepository) ConsumeEmailVerificationToken(
	ctx context.Context,
	db DBTX,
	tokenHash []byte,
	now time.Time,
) (AuthTokenRecord, error) {
	if db == nil {
		db = r.pool
	}
	if len(tokenHash) != 48 {
		return AuthTokenRecord{}, fmt.Errorf("%w: token hash must be 48 bytes", domain.ErrInvalidArgument)
	}

	const consumeSQL = `
		UPDATE user_admin.email_verification_tokens
		SET used_at = $2
		WHERE token_hash = $1
		  AND used_at IS NULL
		  AND expires_at > $2
		RETURNING id, user_id, token_hash, expires_at, used_at, created_at
	`
	return scanAuthToken(db.QueryRow(ctx, consumeSQL, tokenHash, now.UTC()))
}

// CreatePasswordResetToken inserts a single-use SHA-384-hashed password reset
// token into user_admin.password_reset_tokens.
func (r *AuthTokenRepository) CreatePasswordResetToken(ctx context.Context, db DBTX, rec AuthTokenRecord) error {
	return r.insertToken(ctx, db, "user_admin.password_reset_tokens", rec)
}

// InvalidateUnusedPasswordResetTokens marks any previously issued unused
// password reset tokens for userID consumed so only the freshest link remains
// valid.
func (r *AuthTokenRepository) InvalidateUnusedPasswordResetTokens(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	now time.Time,
) error {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	const sqlStmt = `
		UPDATE user_admin.password_reset_tokens
		SET used_at = $2
		WHERE user_id = $1
		  AND used_at IS NULL
	`
	if _, err := db.Exec(ctx, sqlStmt, userID.String(), now.UTC()); err != nil {
		return fmt.Errorf("invalidate prior password_reset_tokens: %w", err)
	}
	return nil
}

// GetValidPasswordResetToken fetches an unused, unexpired password reset token
// by its 48-byte SHA-384 digest (used read-only before Argon2id hashing so
// password derivation never holds a PostgreSQL row lock).
func (r *AuthTokenRepository) GetValidPasswordResetToken(
	ctx context.Context,
	db DBTX,
	tokenHash []byte,
	now time.Time,
) (AuthTokenRecord, error) {
	if db == nil {
		db = r.pool
	}
	if len(tokenHash) != 48 {
		return AuthTokenRecord{}, fmt.Errorf("%w: token hash must be 48 bytes", domain.ErrInvalidArgument)
	}
	const selectSQL = `
		SELECT id, user_id, token_hash, expires_at, used_at, created_at
		FROM user_admin.password_reset_tokens
		WHERE token_hash = $1
		  AND used_at IS NULL
		  AND expires_at > $2
	`
	return scanAuthToken(db.QueryRow(ctx, selectSQL, tokenHash, now.UTC()))
}

// ConsumePasswordResetToken atomically marks tokenID consumed if it is still
// unused and unexpired, returning [domain.ErrNotFound] on concurrent replay.
func (r *AuthTokenRepository) ConsumePasswordResetToken(
	ctx context.Context,
	db DBTX,
	tokenID uuid.UUID,
	now time.Time,
) error {
	if db == nil {
		db = r.pool
	}
	if tokenID.IsNil() {
		return fmt.Errorf("%w: token_id must not be nil", domain.ErrInvalidArgument)
	}
	const consumeSQL = `
		UPDATE user_admin.password_reset_tokens
		SET used_at = $2
		WHERE id = $1
		  AND used_at IS NULL
		  AND expires_at > $2
	`
	tag, err := db.Exec(ctx, consumeSQL, tokenID.String(), now.UTC())
	if err != nil {
		return fmt.Errorf("consume password_reset_tokens: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// CreateEmailChangeToken inserts a single-use SHA-384-hashed GDPR Art. 16
// email change verification token with new_email_enc sealed under the user's
// per-user PII DEK (ADR-0024, ADR-0025).
func (r *AuthTokenRepository) CreateEmailChangeToken(ctx context.Context, db DBTX, rec EmailChangeTokenRecord) error {
	if db == nil {
		db = r.pool
	}
	if rec.UserID.IsNil() || len(rec.NewEmailEnc) == 0 || len(rec.NewEmailBidx) != 48 ||
		rec.BidxKeyVersion == 0 || len(rec.TokenHash) != 48 || rec.ExpiresAt.IsZero() {
		return fmt.Errorf("%w: invalid email change token record", domain.ErrInvalidArgument)
	}
	id := rec.ID
	if id.IsNil() {
		genID, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("generate email_change_tokens UUIDv7: %w", err)
		}
		id = genID
	}
	createdAt := rec.CreatedAt.UTC()
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	const insertSQL = `
		INSERT INTO user_admin.email_change_tokens (
			id,
			user_id,
			new_email_enc,
			new_email_bidx,
			bidx_key_version,
			token_hash,
			expires_at,
			created_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`
	if _, err := db.Exec(
		ctx,
		insertSQL,
		id.String(),
		rec.UserID.String(),
		rec.NewEmailEnc,
		rec.NewEmailBidx,
		rec.BidxKeyVersion,
		rec.TokenHash,
		rec.ExpiresAt.UTC(),
		createdAt,
	); err != nil {
		return fmt.Errorf("insert user_admin.email_change_tokens: %w", MapPGError(err))
	}
	return nil
}

// InvalidateUnusedEmailChangeTokens marks previously issued unused email change
// tokens for userID consumed so only the latest confirmation link remains
// valid.
func (r *AuthTokenRepository) InvalidateUnusedEmailChangeTokens(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	now time.Time,
) error {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	const updateSQL = `
		UPDATE user_admin.email_change_tokens
		SET used_at = $2
		WHERE user_id = $1
		  AND used_at IS NULL
	`
	if _, err := db.Exec(ctx, updateSQL, userID.String(), now.UTC()); err != nil {
		return fmt.Errorf("invalidate prior email_change_tokens: %w", err)
	}
	return nil
}

// ConsumeEmailChangeTokenForUser atomically marks an unused, unexpired email
// change token strictly owned by userID as consumed and returns the row.
// Scoping the update to user_id prevents cross-account token redemption
// (ADR-0025).
func (r *AuthTokenRepository) ConsumeEmailChangeTokenForUser(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	tokenHash []byte,
	now time.Time,
) (EmailChangeTokenRecord, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() || len(tokenHash) != 48 {
		return EmailChangeTokenRecord{}, fmt.Errorf("%w: user_id and 48-byte token hash are required", domain.ErrInvalidArgument)
	}

	const consumeSQL = `
		UPDATE user_admin.email_change_tokens
		SET used_at = $3
		WHERE token_hash = $1
		  AND user_id = $2
		  AND used_at IS NULL
		  AND expires_at > $3
		RETURNING
			id, user_id, new_email_enc, new_email_bidx, bidx_key_version,
			token_hash, expires_at, used_at, created_at
	`
	return scanEmailChangeToken(db.QueryRow(ctx, consumeSQL, tokenHash, userID.String(), now.UTC()))
}

// DeleteAllAuthTokensForUser hard-deletes all email verification, password
// reset, and email change tokens belonging to userID during GDPR Art. 17
// Phase B erasure (ADR-0025).
func (r *AuthTokenRepository) DeleteAllAuthTokensForUser(ctx context.Context, db DBTX, userID uuid.UserID) (int64, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return 0, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	var total int64
	for _, delSQL := range []string{
		`DELETE FROM user_admin.email_verification_tokens WHERE user_id = $1`,
		`DELETE FROM user_admin.password_reset_tokens WHERE user_id = $1`,
		`DELETE FROM user_admin.email_change_tokens WHERE user_id = $1`,
	} {
		tag, err := db.Exec(ctx, delSQL, userID.String())
		if err != nil {
			return total, fmt.Errorf("delete user auth tokens: %w", MapPGError(err))
		}
		total += tag.RowsAffected()
	}
	return total, nil
}

// PurgeExpiredTokens hard-deletes up to limit expired authentication tokens
// per token table older than cutoff using FOR UPDATE SKIP LOCKED (ADR-0025).
func (r *AuthTokenRepository) PurgeExpiredTokens(ctx context.Context, db DBTX, cutoff time.Time, limit int) (int64, error) {
	if db == nil {
		db = r.pool
	}
	if limit <= 0 {
		return 0, fmt.Errorf("%w: limit must be > 0", domain.ErrInvalidArgument)
	}
	ts := cutoff.UTC()
	var total int64
	queries := []string{
		`
		WITH stale AS (
			SELECT id
			FROM user_admin.email_verification_tokens
			WHERE expires_at <= $1
			ORDER BY expires_at ASC, id ASC
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		)
		DELETE FROM user_admin.email_verification_tokens AS t
		USING stale
		WHERE t.id = stale.id
		`,
		`
		WITH stale AS (
			SELECT id
			FROM user_admin.password_reset_tokens
			WHERE expires_at <= $1
			ORDER BY expires_at ASC, id ASC
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		)
		DELETE FROM user_admin.password_reset_tokens AS t
		USING stale
		WHERE t.id = stale.id
		`,
		`
		WITH stale AS (
			SELECT id
			FROM user_admin.email_change_tokens
			WHERE expires_at <= $1
			ORDER BY expires_at ASC, id ASC
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		)
		DELETE FROM user_admin.email_change_tokens AS t
		USING stale
		WHERE t.id = stale.id
		`,
	}
	for _, q := range queries {
		tag, err := db.Exec(ctx, q, ts, limit)
		if err != nil {
			return total, fmt.Errorf("purge expired auth tokens: %w", MapPGError(err))
		}
		total += tag.RowsAffected()
	}
	return total, nil
}

func (r *AuthTokenRepository) insertToken(ctx context.Context, db DBTX, table string, rec AuthTokenRecord) error {
	if db == nil {
		db = r.pool
	}
	if rec.UserID.IsNil() || len(rec.TokenHash) != 48 || rec.ExpiresAt.IsZero() {
		return fmt.Errorf("%w: invalid auth token record", domain.ErrInvalidArgument)
	}
	id := rec.ID
	if id.IsNil() {
		genID, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("generate auth token UUIDv7: %w", err)
		}
		id = genID
	}
	createdAt := rec.CreatedAt.UTC()
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	var insertSQL string
	switch table {
	case "user_admin.email_verification_tokens":
		insertSQL = `
			INSERT INTO user_admin.email_verification_tokens (id, user_id, token_hash, expires_at, created_at)
			VALUES ($1, $2, $3, $4, $5)
		`
	case "user_admin.password_reset_tokens":
		insertSQL = `
			INSERT INTO user_admin.password_reset_tokens (id, user_id, token_hash, expires_at, created_at)
			VALUES ($1, $2, $3, $4, $5)
		`
	default:
		return fmt.Errorf("%w: unsupported token table %q", domain.ErrInvalidArgument, table)
	}

	if _, err := db.Exec(ctx, insertSQL, id.String(), rec.UserID.String(), rec.TokenHash, rec.ExpiresAt.UTC(), createdAt); err != nil {
		return fmt.Errorf("insert %s: %w", table, err)
	}
	return nil
}

func scanAuthToken(row pgx.Row) (AuthTokenRecord, error) {
	var (
		rawID     string
		rawUserID string
		rec       AuthTokenRecord
	)
	err := row.Scan(
		&rawID,
		&rawUserID,
		&rec.TokenHash,
		&rec.ExpiresAt,
		&rec.UsedAt,
		&rec.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return AuthTokenRecord{}, domain.ErrNotFound
	}
	if err != nil {
		return AuthTokenRecord{}, fmt.Errorf("scan auth token: %w", err)
	}
	parsedID, err := uuid.ParseNonNil(rawID)
	if err != nil {
		return AuthTokenRecord{}, fmt.Errorf("parse auth token id: %w", err)
	}
	parsedUID, err := uuid.ParseUserID(rawUserID)
	if err != nil {
		return AuthTokenRecord{}, fmt.Errorf("parse auth token user_id: %w", err)
	}
	rec.ID = parsedID
	rec.UserID = parsedUID
	rec.ExpiresAt = rec.ExpiresAt.UTC()
	rec.CreatedAt = rec.CreatedAt.UTC()
	return rec, nil
}

func scanEmailChangeToken(row pgx.Row) (EmailChangeTokenRecord, error) {
	var (
		rawID     string
		rawUserID string
		rawKeyVer int16
		rec       EmailChangeTokenRecord
	)
	err := row.Scan(
		&rawID,
		&rawUserID,
		&rec.NewEmailEnc,
		&rec.NewEmailBidx,
		&rawKeyVer,
		&rec.TokenHash,
		&rec.ExpiresAt,
		&rec.UsedAt,
		&rec.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return EmailChangeTokenRecord{}, domain.ErrNotFound
	}
	if err != nil {
		return EmailChangeTokenRecord{}, fmt.Errorf("scan email_change_tokens: %w", MapPGError(err))
	}
	if rawKeyVer < 1 {
		return EmailChangeTokenRecord{}, fmt.Errorf("invalid email_change_tokens bidx_key_version %d", rawKeyVer)
	}
	parsedID, err := uuid.ParseNonNil(rawID)
	if err != nil {
		return EmailChangeTokenRecord{}, fmt.Errorf("parse email_change_tokens id: %w", err)
	}
	parsedUID, err := uuid.ParseUserID(rawUserID)
	if err != nil {
		return EmailChangeTokenRecord{}, fmt.Errorf("parse email_change_tokens user_id: %w", err)
	}
	rec.ID = parsedID
	rec.UserID = parsedUID
	rec.BidxKeyVersion = uint16(rawKeyVer)
	rec.ExpiresAt = rec.ExpiresAt.UTC()
	rec.CreatedAt = rec.CreatedAt.UTC()
	return rec, nil
}
