// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

// StoredUser represents a persisted row in user_admin.users pairing non-PII
// structural attributes with encrypted PII and credential columns (ADR-0010,
// ADR-0024, ADR-0025).
type StoredUser struct {
	// CreatedAt is the UTC creation timestamp.
	CreatedAt time.Time

	// UpdatedAt is the UTC last-modification timestamp.
	UpdatedAt time.Time

	// EmailEnc holds the ppenc1 AEAD ciphertext of the normalized email sealed
	// under the user's per-user PII DEK.
	EmailEnc []byte

	// EmailBidx holds the 48-byte HMAC-SHA-384 blind index of the normalized
	// email (or 48 random bytes after GDPR Art. 17 erasure).
	EmailBidx []byte

	// DisplayNameEnc holds the ppenc1 AEAD ciphertext of the display name sealed
	// under the user's per-user PII DEK.
	DisplayNameEnc []byte

	// PasswordHashEnc holds the ppenc1 AEAD ciphertext (schema DEK) of the
	// PHC-encoded Argon2id password hash.
	PasswordHashEnc []byte

	// Role is the user's mutually exclusive RBAC role.
	Role domain.Role

	// Status is the user's account lifecycle status.
	Status domain.AccountStatus

	// ErasedAt records when GDPR Art. 17 cryptographic erasure completed.
	ErasedAt *time.Time

	// EmailVerifiedAt records when the user verified ownership of their email address.
	EmailVerifiedAt *time.Time

	// LockedUntil records the UTC expiry of an active progressive lockout.
	LockedUntil *time.Time

	// ID is the immutable RFC 9562 UUIDv7 user identifier.
	ID uuid.UserID

	// BidxKeyVersion identifies the blind-index master key version used for EmailBidx.
	BidxKeyVersion int16

	// FailedLoginAttempts tracks consecutive failed login attempts for progressive lockout.
	FailedLoginAttempts int16

	// MustChangePassword requires first-login password rotation before full access.
	MustChangePassword bool

	// MFAEnabled reports whether at least one verified MFA factor is active.
	MFAEnabled bool
}

// UserAuthState captures strictly non-PII authentication state fields returned
// atomically by PostgreSQL 19 RETURNING OLD, NEW mutations for zero-PII audit
// recording (ADR-0001, ADR-0025).
type UserAuthState struct {
	// Role is the user's RBAC role.
	Role domain.Role

	// Status is the user's account lifecycle status.
	Status domain.AccountStatus

	// EmailVerifiedAt records when email verification completed, if any.
	EmailVerifiedAt *time.Time

	// LockedUntil records the active lockout expiry timestamp, if any.
	LockedUntil *time.Time

	// FailedLoginAttempts records consecutive failed login attempts.
	FailedLoginAttempts int16

	// MustChangePassword indicates whether first-login password rotation is required.
	MustChangePassword bool

	// MFAEnabled reports whether verified MFA is enabled.
	MFAEnabled bool
}

// ToAuditMap serializes s into a strictly zero-PII structural map suitable for
// [AuditStore.Record] (ADR-0025).
func (s UserAuthState) ToAuditMap() map[string]any {
	m := map[string]any{
		"role":                  string(s.Role),
		"status":                string(s.Status),
		"must_change_password":  s.MustChangePassword,
		"mfa_enabled":           s.MFAEnabled,
		"failed_login_attempts": int(s.FailedLoginAttempts),
	}
	if s.EmailVerifiedAt != nil {
		m["email_verified_at"] = s.EmailVerifiedAt.UTC().Format(time.RFC3339Nano)
	}
	if s.LockedUntil != nil {
		m["locked_until"] = s.LockedUntil.UTC().Format(time.RFC3339Nano)
	}
	return m
}

// UserAuthTransition holds the PostgreSQL 19 RETURNING OLD, NEW snapshot pair
// produced by an atomic mutation on user_admin.users.
type UserAuthTransition struct {
	// Old captures the structural state prior to the UPDATE.
	Old UserAuthState

	// New captures the structural state immediately after the UPDATE.
	New UserAuthState
}

// UserRepository persists and queries encrypted user rows in user_admin.users
// (ADR-0001, ADR-0010, ADR-0024, ADR-0025).
type UserRepository struct {
	pool DBTX
}

// NewUserRepository constructs a [UserRepository] backed by pool.
func NewUserRepository(pool *pgxpool.Pool) (*UserRepository, error) {
	if pool == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return newUserRepository(pool)
}

func newUserRepository(db DBTX) (*UserRepository, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return &UserRepository{pool: db}, nil
}

// CreateUser inserts a new encrypted user record into user_admin.users inside db.
func (r *UserRepository) CreateUser(ctx context.Context, db DBTX, user StoredUser) error {
	if db == nil {
		db = r.pool
	}
	if user.ID.IsNil() {
		return fmt.Errorf("%w: user id must not be nil", domain.ErrInvalidArgument)
	}
	if !user.Role.IsValid() || !user.Status.IsValid() {
		return fmt.Errorf("%w: invalid user role or status", domain.ErrInvalidArgument)
	}
	now := user.CreatedAt.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	updatedAt := user.UpdatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = now
	}

	const insertSQL = `
		INSERT INTO user_admin.users (
			id,
			email_enc,
			email_bidx,
			bidx_key_version,
			display_name_enc,
			role,
			status,
			erased_at,
			password_hash_enc,
			must_change_password,
			mfa_enabled,
			email_verified_at,
			failed_login_attempts,
			locked_until,
			created_at,
			updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
	`
	if _, err := db.Exec(
		ctx,
		insertSQL,
		user.ID.String(),
		user.EmailEnc,
		user.EmailBidx,
		user.BidxKeyVersion,
		user.DisplayNameEnc,
		string(user.Role),
		string(user.Status),
		user.ErasedAt,
		user.PasswordHashEnc,
		user.MustChangePassword,
		user.MFAEnabled,
		user.EmailVerifiedAt,
		user.FailedLoginAttempts,
		user.LockedUntil,
		now,
		updatedAt,
	); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return fmt.Errorf("%w: account already exists", domain.ErrConflict)
		}
		return fmt.Errorf("insert user_admin.users: %w", MapPGError(err))
	}
	return nil
}

// GetUserByID fetches a user row by UUIDv7 identifier.
func (r *UserRepository) GetUserByID(ctx context.Context, db DBTX, userID uuid.UserID) (StoredUser, error) {
	return r.getUserByID(ctx, db, userID, false)
}

// GetUserByIDForUpdate fetches and row-locks a user row inside a transaction.
func (r *UserRepository) GetUserByIDForUpdate(ctx context.Context, db DBTX, userID uuid.UserID) (StoredUser, error) {
	return r.getUserByID(ctx, db, userID, true)
}

func (r *UserRepository) getUserByID(ctx context.Context, db DBTX, userID uuid.UserID, forUpdate bool) (StoredUser, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return StoredUser{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}

	query := `
		SELECT
			id,
			email_enc,
			email_bidx,
			bidx_key_version,
			display_name_enc,
			role,
			status,
			erased_at,
			password_hash_enc,
			must_change_password,
			mfa_enabled,
			email_verified_at,
			failed_login_attempts,
			locked_until,
			created_at,
			updated_at
		FROM user_admin.users
		WHERE id = $1
	`
	if forUpdate {
		query += " FOR UPDATE"
	}
	return scanStoredUser(db.QueryRow(ctx, query, userID.String()))
}

// GetUserByEmailBlindIndexes looks up a user matching any of the supplied
// 48-byte HMAC-SHA-384 email blind-index digests (supporting seamless
// blind-index key rotation).
func (r *UserRepository) GetUserByEmailBlindIndexes(ctx context.Context, db DBTX, digests [][]byte) (StoredUser, error) {
	if db == nil {
		db = r.pool
	}
	if len(digests) == 0 {
		return StoredUser{}, fmt.Errorf("%w: email blind index list must not be empty", domain.ErrInvalidArgument)
	}

	const query = `
		SELECT
			id,
			email_enc,
			email_bidx,
			bidx_key_version,
			display_name_enc,
			role,
			status,
			erased_at,
			password_hash_enc,
			must_change_password,
			mfa_enabled,
			email_verified_at,
			failed_login_attempts,
			locked_until,
			created_at,
			updated_at
		FROM user_admin.users
		WHERE email_bidx = ANY($1)
		LIMIT 1
	`
	return scanStoredUser(db.QueryRow(ctx, query, digests))
}

// RecordFailedLogin updates failed_login_attempts, locked_until, and optional
// LOCKED status atomically using PostgreSQL 19 RETURNING OLD, NEW.
func (r *UserRepository) RecordFailedLogin(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	nextAttempts int16,
	lockedUntil *time.Time,
	nextStatus domain.AccountStatus,
	now time.Time,
) (UserAuthTransition, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() || !nextStatus.IsValid() {
		return UserAuthTransition{}, fmt.Errorf("%w: invalid failed-login update parameters", domain.ErrInvalidArgument)
	}

	const updateSQL = `
		UPDATE user_admin.users
		SET failed_login_attempts = $2,
		    locked_until = $3,
		    status = $4,
		    updated_at = $5
		WHERE id = $1
		  AND status <> 'DELETED'
		RETURNING
			OLD.role, OLD.status, OLD.must_change_password, OLD.mfa_enabled,
			OLD.email_verified_at, OLD.failed_login_attempts, OLD.locked_until,
			NEW.role, NEW.status, NEW.must_change_password, NEW.mfa_enabled,
			NEW.email_verified_at, NEW.failed_login_attempts, NEW.locked_until
	`
	return scanUserAuthTransition(db.QueryRow(ctx, updateSQL, userID.String(), nextAttempts, lockedUntil, string(nextStatus), now.UTC()))
}

// ResetLoginFailuresAndRehash clears failed login counters, restores an expired
// LOCKED status to ACTIVE (preserving RESTRICTED/ERASURE_PENDING), and
// optionally replaces password_hash_enc during transparent Argon2id rehash.
func (r *UserRepository) ResetLoginFailuresAndRehash(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	newPasswordHashEnc []byte,
	restoreActive bool,
	now time.Time,
) error {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}

	const updateSQL = `
		UPDATE user_admin.users
		SET failed_login_attempts = 0,
		    locked_until = NULL,
		    status = CASE WHEN $3::boolean AND status = 'LOCKED' THEN 'ACTIVE' ELSE status END,
		    password_hash_enc = COALESCE($2, password_hash_enc),
		    updated_at = $4
		WHERE id = $1
		  AND status <> 'DELETED'
	`
	tag, err := db.Exec(ctx, updateSQL, userID.String(), newPasswordHashEnc, restoreActive, now.UTC())
	if err != nil {
		return fmt.Errorf("reset login failures on user_admin.users: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// UpdateUserEmail atomically replaces email_enc, email_bidx, bidx_key_version,
// and email_verified_at on an eligible user account and captures PostgreSQL 19
// RETURNING OLD, NEW structural snapshots for zero-PII auditing (ADR-0001,
// ADR-0025).
func (r *UserRepository) UpdateUserEmail(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	emailEnc []byte,
	emailBidx []byte,
	bidxKeyVersion uint16,
	verifiedAt time.Time,
	now time.Time,
) (UserAuthTransition, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() || len(emailEnc) == 0 || len(emailBidx) != 48 || bidxKeyVersion == 0 || bidxKeyVersion > math.MaxInt16 {
		return UserAuthTransition{}, fmt.Errorf("%w: invalid email update parameters", domain.ErrInvalidArgument)
	}

	const updateSQL = `
		UPDATE user_admin.users
		SET email_enc = $2,
		    email_bidx = $3,
		    bidx_key_version = $4,
		    email_verified_at = $5,
		    updated_at = $6
		WHERE id = $1
		  AND status NOT IN ('BANNED', 'DELETED', 'SUSPENDED', 'PENDING_VERIFICATION')
		RETURNING
			OLD.role, OLD.status, OLD.must_change_password, OLD.mfa_enabled,
			OLD.email_verified_at, OLD.failed_login_attempts, OLD.locked_until,
			NEW.role, NEW.status, NEW.must_change_password, NEW.mfa_enabled,
			NEW.email_verified_at, NEW.failed_login_attempts, NEW.locked_until
	`
	return scanUserAuthTransition(db.QueryRow(
		ctx,
		updateSQL,
		userID.String(),
		emailEnc,
		emailBidx,
		bidxKeyVersion,
		verifiedAt.UTC(),
		now.UTC(),
	))
}

// ActivateVerifiedUser transitions a PENDING_VERIFICATION user to ACTIVE and
// stamps email_verified_at using PostgreSQL 19 RETURNING OLD, NEW.
func (r *UserRepository) ActivateVerifiedUser(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	verifiedAt time.Time,
) (UserAuthTransition, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return UserAuthTransition{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}

	const updateSQL = `
		UPDATE user_admin.users
		SET status = CASE WHEN status = 'PENDING_VERIFICATION' THEN 'ACTIVE' ELSE status END,
		    email_verified_at = COALESCE(email_verified_at, $2),
		    updated_at = $2
		WHERE id = $1
		  AND status IN ('PENDING_VERIFICATION', 'ACTIVE')
		RETURNING
			OLD.role, OLD.status, OLD.must_change_password, OLD.mfa_enabled,
			OLD.email_verified_at, OLD.failed_login_attempts, OLD.locked_until,
			NEW.role, NEW.status, NEW.must_change_password, NEW.mfa_enabled,
			NEW.email_verified_at, NEW.failed_login_attempts, NEW.locked_until
	`
	return scanUserAuthTransition(db.QueryRow(ctx, updateSQL, userID.String(), verifiedAt.UTC()))
}

// UpdatePassword replaces password_hash_enc, clears must_change_password, and
// optionally clears failed-login lockout state atomically via PostgreSQL 19
// RETURNING OLD, NEW.
func (r *UserRepository) UpdatePassword(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	newPasswordHashEnc []byte,
	clearLockout bool,
	now time.Time,
) (UserAuthTransition, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() || len(newPasswordHashEnc) == 0 {
		return UserAuthTransition{}, fmt.Errorf("%w: user_id and new password ciphertext are required", domain.ErrInvalidArgument)
	}

	const updateSQL = `
		UPDATE user_admin.users
		SET password_hash_enc = $2,
		    must_change_password = FALSE,
		    failed_login_attempts = CASE WHEN $3::boolean THEN 0 ELSE failed_login_attempts END,
		    locked_until = CASE WHEN $3::boolean THEN NULL ELSE locked_until END,
		    status = CASE WHEN $3::boolean AND status = 'LOCKED' THEN 'ACTIVE' ELSE status END,
		    updated_at = $4
		WHERE id = $1
		  AND status NOT IN ('BANNED', 'DELETED', 'SUSPENDED', 'PENDING_VERIFICATION')
		RETURNING
			OLD.role, OLD.status, OLD.must_change_password, OLD.mfa_enabled,
			OLD.email_verified_at, OLD.failed_login_attempts, OLD.locked_until,
			NEW.role, NEW.status, NEW.must_change_password, NEW.mfa_enabled,
			NEW.email_verified_at, NEW.failed_login_attempts, NEW.locked_until
	`
	return scanUserAuthTransition(db.QueryRow(ctx, updateSQL, userID.String(), newPasswordHashEnc, clearLockout, now.UTC()))
}

// UpdateDisplayName replaces display_name_enc on a non-deleted user and returns
// the updated timestamp.
func (r *UserRepository) UpdateDisplayName(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	displayNameEnc []byte,
	now time.Time,
) (time.Time, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() || len(displayNameEnc) == 0 {
		return time.Time{}, fmt.Errorf("%w: user_id and display_name ciphertext are required", domain.ErrInvalidArgument)
	}

	const updateSQL = `
		UPDATE user_admin.users
		SET display_name_enc = $2,
		    updated_at = $3
		WHERE id = $1
		  AND status NOT IN ('BANNED', 'DELETED', 'SUSPENDED', 'PENDING_VERIFICATION')
		RETURNING updated_at
	`
	var updatedAt time.Time
	err := db.QueryRow(ctx, updateSQL, userID.String(), displayNameEnc, now.UTC()).Scan(&updatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, domain.ErrNotFound
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("update display_name_enc on user_admin.users: %w", err)
	}
	return updatedAt.UTC(), nil
}

// SetMFAEnabled toggles mfa_enabled on user_admin.users using PostgreSQL 19
// RETURNING OLD, NEW.
func (r *UserRepository) SetMFAEnabled(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	enabled bool,
	now time.Time,
) (UserAuthTransition, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return UserAuthTransition{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}

	const updateSQL = `
		UPDATE user_admin.users
		SET mfa_enabled = $2,
		    updated_at = $3
		WHERE id = $1
		  AND status NOT IN ('BANNED', 'DELETED', 'SUSPENDED', 'PENDING_VERIFICATION')
		RETURNING
			OLD.role, OLD.status, OLD.must_change_password, OLD.mfa_enabled,
			OLD.email_verified_at, OLD.failed_login_attempts, OLD.locked_until,
			NEW.role, NEW.status, NEW.must_change_password, NEW.mfa_enabled,
			NEW.email_verified_at, NEW.failed_login_attempts, NEW.locked_until
	`
	return scanUserAuthTransition(db.QueryRow(ctx, updateSQL, userID.String(), enabled, now.UTC()))
}

// CountActiveUsersByRole returns the live count of ACTIVE accounts holding role
// in user_admin.users (using idx_users_active_game_masters for active_gm_count == 0
// enforcement in NominateInitialGameMaster; ADR-0010).
func (r *UserRepository) CountActiveUsersByRole(ctx context.Context, db DBTX, role domain.Role) (int64, error) {
	if db == nil {
		db = r.pool
	}
	if !role.IsValid() {
		return 0, fmt.Errorf("%w: invalid role %q", domain.ErrInvalidArgument, role)
	}
	const countSQL = `
		SELECT COUNT(*)
		FROM user_admin.users
		WHERE role = $1
		  AND status = 'ACTIVE'
	`
	var count int64
	if err := db.QueryRow(ctx, countSQL, string(role)).Scan(&count); err != nil {
		return 0, fmt.Errorf("count active users by role %s: %w", role, MapPGError(err))
	}
	return count, nil
}

// UpdateUserRole atomically transitions an ACTIVE user from expectedRole to
// newRole using PostgreSQL 19 RETURNING OLD, NEW. Transitions into or out of
// SYSTEM_ADMIN are blocked by both domain validation and PostgreSQL trigger
// trg_users_seal_system_admin_role (ADR-0010).
func (r *UserRepository) UpdateUserRole(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	expectedRole domain.Role,
	newRole domain.Role,
	now time.Time,
) (UserAuthTransition, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() || !expectedRole.IsValid() || !newRole.IsValid() {
		return UserAuthTransition{}, fmt.Errorf("%w: invalid user role transition parameters", domain.ErrInvalidArgument)
	}
	if err := domain.ValidateRoleTransition(expectedRole, newRole); err != nil {
		return UserAuthTransition{}, err
	}

	const updateSQL = `
		UPDATE user_admin.users
		SET role = $3,
		    updated_at = $4
		WHERE id = $1
		  AND role = $2
		  AND status = 'ACTIVE'
		RETURNING
			OLD.role, OLD.status, OLD.must_change_password, OLD.mfa_enabled,
			OLD.email_verified_at, OLD.failed_login_attempts, OLD.locked_until,
			NEW.role, NEW.status, NEW.must_change_password, NEW.mfa_enabled,
			NEW.email_verified_at, NEW.failed_login_attempts, NEW.locked_until
	`
	return scanUserAuthTransition(db.QueryRow(ctx, updateSQL, userID.String(), string(expectedRole), string(newRole), now.UTC()))
}

// BanUserAccount atomically transitions a non-SYSTEM_ADMIN, non-DELETED,
// non-BANNED account to BANNED (stripping GAME_MASTER -> PLAYER when stripGMRole
// is true) and captures PostgreSQL 19 RETURNING OLD, NEW snapshots (ADR-0010).
func (r *UserRepository) BanUserAccount(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	stripGMRole bool,
	now time.Time,
) (UserAuthTransition, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return UserAuthTransition{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}

	const updateSQL = `
		UPDATE user_admin.users
		SET status = 'BANNED',
		    role = CASE WHEN $2::boolean AND role = 'GAME_MASTER' THEN 'PLAYER' ELSE role END,
		    updated_at = $3
		WHERE id = $1
		  AND role <> 'SYSTEM_ADMIN'
		  AND status NOT IN ('BANNED', 'DELETED')
		RETURNING
			OLD.role, OLD.status, OLD.must_change_password, OLD.mfa_enabled,
			OLD.email_verified_at, OLD.failed_login_attempts, OLD.locked_until,
			NEW.role, NEW.status, NEW.must_change_password, NEW.mfa_enabled,
			NEW.email_verified_at, NEW.failed_login_attempts, NEW.locked_until
	`
	return scanUserAuthTransition(db.QueryRow(ctx, updateSQL, userID.String(), stripGMRole, now.UTC()))
}

// UnbanUserAccount atomically reinstates a BANNED account to ACTIVE (clearing
// failed-login counters without automatically restoring any previously stripped
// GAME_MASTER role) and captures PostgreSQL 19 RETURNING OLD, NEW snapshots
// (ADR-0010).
func (r *UserRepository) UnbanUserAccount(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	now time.Time,
) (UserAuthTransition, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return UserAuthTransition{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}

	const updateSQL = `
		UPDATE user_admin.users
		SET status = 'ACTIVE',
		    failed_login_attempts = 0,
		    locked_until = NULL,
		    updated_at = $2
		WHERE id = $1
		  AND status = 'BANNED'
		RETURNING
			OLD.role, OLD.status, OLD.must_change_password, OLD.mfa_enabled,
			OLD.email_verified_at, OLD.failed_login_attempts, OLD.locked_until,
			NEW.role, NEW.status, NEW.must_change_password, NEW.mfa_enabled,
			NEW.email_verified_at, NEW.failed_login_attempts, NEW.locked_until
	`
	return scanUserAuthTransition(db.QueryRow(ctx, updateSQL, userID.String(), now.UTC()))
}

// ResetAdminMFAForBreakGlass atomically resets mfa_enabled = false, sets
// must_change_password = true, and clears any temporary lockout on a
// SYSTEM_ADMIN account during audited break-glass recovery (ADR-0017,
// docs/SETUP.md §5.3).
func (r *UserRepository) ResetAdminMFAForBreakGlass(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	now time.Time,
) (UserAuthTransition, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return UserAuthTransition{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}

	const updateSQL = `
		UPDATE user_admin.users
		SET mfa_enabled = FALSE,
		    must_change_password = TRUE,
		    failed_login_attempts = 0,
		    locked_until = NULL,
		    status = CASE WHEN status = 'LOCKED' THEN 'ACTIVE' ELSE status END,
		    updated_at = $2
		WHERE id = $1
		  AND role = 'SYSTEM_ADMIN'
		  AND status NOT IN ('BANNED', 'DELETED')
		RETURNING
			OLD.role, OLD.status, OLD.must_change_password, OLD.mfa_enabled,
			OLD.email_verified_at, OLD.failed_login_attempts, OLD.locked_until,
			NEW.role, NEW.status, NEW.must_change_password, NEW.mfa_enabled,
			NEW.email_verified_at, NEW.failed_login_attempts, NEW.locked_until
	`
	return scanUserAuthTransition(db.QueryRow(ctx, updateSQL, userID.String(), now.UTC()))
}

// LockActiveUsersByRole locks and returns UUIDv7 identifiers of all ACTIVE
// accounts holding role ordered deterministically by ID (used to enforce the
// GDPR Art. 17(3)(b) sole-SYSTEM_ADMIN non-erasure invariant under concurrency).
func (r *UserRepository) LockActiveUsersByRole(
	ctx context.Context,
	db DBTX,
	role domain.Role,
) ([]uuid.UserID, error) {
	if db == nil {
		db = r.pool
	}
	if !role.IsValid() {
		return nil, fmt.Errorf("%w: invalid role %q", domain.ErrInvalidArgument, role)
	}
	const lockSQL = `
		SELECT id
		FROM user_admin.users
		WHERE role = $1
		  AND status = 'ACTIVE'
		ORDER BY id ASC
		FOR UPDATE
	`
	rows, err := db.Query(ctx, lockSQL, string(role))
	if err != nil {
		return nil, fmt.Errorf("lock active users by role: %w", MapPGError(err))
	}
	defer rows.Close()

	ids := make([]uuid.UserID, 0)
	for rows.Next() {
		var rawID string
		if scanErr := rows.Scan(&rawID); scanErr != nil {
			return nil, fmt.Errorf("scan locked active user id: %w", scanErr)
		}
		parsedID, parseErr := uuid.ParseUserID(rawID)
		if parseErr != nil {
			return nil, fmt.Errorf("parse locked active user id: %w", parseErr)
		}
		ids = append(ids, parsedID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate locked active users: %w", err)
	}
	return ids, nil
}

// SetAccountGDPRStatus atomically transitions userID.status from one of
// allowedFrom to targetStatus (never mutating DELETED accounts) and returns
// PostgreSQL 19 RETURNING OLD, NEW snapshots (ADR-0025).
func (r *UserRepository) SetAccountGDPRStatus(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	allowedFrom []domain.AccountStatus,
	targetStatus domain.AccountStatus,
	now time.Time,
) (UserAuthTransition, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() || len(allowedFrom) == 0 || !targetStatus.IsValid() || targetStatus == domain.AccountStatusDeleted {
		return UserAuthTransition{}, fmt.Errorf("%w: invalid account GDPR status transition arguments", domain.ErrInvalidArgument)
	}
	allowedStrings := make([]string, len(allowedFrom))
	for i, st := range allowedFrom {
		if !st.IsValid() {
			return UserAuthTransition{}, fmt.Errorf("%w: invalid source account status %q", domain.ErrInvalidArgument, st)
		}
		allowedStrings[i] = st.String()
	}

	const updateSQL = `
		UPDATE user_admin.users
		SET status = $3,
		    failed_login_attempts = CASE WHEN $3 = 'ACTIVE' THEN 0 ELSE failed_login_attempts END,
		    locked_until = CASE WHEN $3 = 'ACTIVE' THEN NULL ELSE locked_until END,
		    updated_at = $4
		WHERE id = $1
		  AND status = ANY($2::text[])
		  AND status <> 'DELETED'
		RETURNING
			OLD.role, OLD.status, OLD.must_change_password, OLD.mfa_enabled,
			OLD.email_verified_at, OLD.failed_login_attempts, OLD.locked_until,
			NEW.role, NEW.status, NEW.must_change_password, NEW.mfa_enabled,
			NEW.email_verified_at, NEW.failed_login_attempts, NEW.locked_until
	`
	return scanUserAuthTransition(db.QueryRow(ctx, updateSQL, userID.String(), allowedStrings, targetStatus.String(), now.UTC()))
}

// SealDeletedUserTombstone atomically overwrites userID with irreversible GDPR
// Art. 17 tombstone fields (status = 'DELETED', non-nil erased_at, random
// 48-byte email_bidx freeing the original email address, tombstone email/display
// bytes, unmatchable password_hash_enc, and cleared MFA/lockout flags) using
// PostgreSQL 19 RETURNING OLD, NEW (ADR-0025).
func (r *UserRepository) SealDeletedUserTombstone(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	tombstoneEmailEnc []byte,
	randomEmailBidx []byte,
	tombstoneDisplayNameEnc []byte,
	tombstonePasswordHashEnc []byte,
	erasedAt time.Time,
) (UserAuthTransition, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() || len(tombstoneEmailEnc) == 0 || len(randomEmailBidx) != 48 ||
		len(tombstoneDisplayNameEnc) == 0 || len(tombstonePasswordHashEnc) == 0 {
		return UserAuthTransition{}, fmt.Errorf("%w: invalid deleted tombstone arguments", domain.ErrInvalidArgument)
	}
	ts := erasedAt.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}

	const updateSQL = `
		UPDATE user_admin.users
		SET email_enc = $2,
		    email_bidx = $3,
		    display_name_enc = $4,
		    password_hash_enc = $5,
		    must_change_password = FALSE,
		    mfa_enabled = FALSE,
		    email_verified_at = NULL,
		    failed_login_attempts = 0,
		    locked_until = NULL,
		    status = 'DELETED',
		    erased_at = $6,
		    updated_at = $6
		WHERE id = $1
		  AND status <> 'DELETED'
		RETURNING
			OLD.role, OLD.status, OLD.must_change_password, OLD.mfa_enabled,
			OLD.email_verified_at, OLD.failed_login_attempts, OLD.locked_until,
			NEW.role, NEW.status, NEW.must_change_password, NEW.mfa_enabled,
			NEW.email_verified_at, NEW.failed_login_attempts, NEW.locked_until
	`
	return scanUserAuthTransition(db.QueryRow(
		ctx,
		updateSQL,
		userID.String(),
		tombstoneEmailEnc,
		randomEmailBidx,
		tombstoneDisplayNameEnc,
		tombstonePasswordHashEnc,
		ts,
	))
}

func scanStoredUser(row pgx.Row) (StoredUser, error) {
	var (
		rawID     string
		rawRole   string
		rawStatus string
		stored    StoredUser
	)
	err := row.Scan(
		&rawID,
		&stored.EmailEnc,
		&stored.EmailBidx,
		&stored.BidxKeyVersion,
		&stored.DisplayNameEnc,
		&rawRole,
		&rawStatus,
		&stored.ErasedAt,
		&stored.PasswordHashEnc,
		&stored.MustChangePassword,
		&stored.MFAEnabled,
		&stored.EmailVerifiedAt,
		&stored.FailedLoginAttempts,
		&stored.LockedUntil,
		&stored.CreatedAt,
		&stored.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return StoredUser{}, domain.ErrNotFound
	}
	if err != nil {
		return StoredUser{}, fmt.Errorf("scan user_admin.users: %w", err)
	}

	parsedID, err := uuid.ParseUserID(rawID)
	if err != nil {
		return StoredUser{}, fmt.Errorf("parse user_admin.users.id: %w", err)
	}
	stored.ID = parsedID
	stored.Role = domain.Role(rawRole)
	stored.Status = domain.AccountStatus(rawStatus)
	stored.CreatedAt = stored.CreatedAt.UTC()
	stored.UpdatedAt = stored.UpdatedAt.UTC()
	return stored, nil
}

func scanUserAuthTransition(row pgx.Row) (UserAuthTransition, error) {
	var (
		oldRole, oldStatus string
		newRole, newStatus string
		tr                 UserAuthTransition
	)
	err := row.Scan(
		&oldRole,
		&oldStatus,
		&tr.Old.MustChangePassword,
		&tr.Old.MFAEnabled,
		&tr.Old.EmailVerifiedAt,
		&tr.Old.FailedLoginAttempts,
		&tr.Old.LockedUntil,
		&newRole,
		&newStatus,
		&tr.New.MustChangePassword,
		&tr.New.MFAEnabled,
		&tr.New.EmailVerifiedAt,
		&tr.New.FailedLoginAttempts,
		&tr.New.LockedUntil,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return UserAuthTransition{}, domain.ErrNotFound
	}
	if err != nil {
		return UserAuthTransition{}, fmt.Errorf("scan user_admin.users transition: %w", MapPGError(err))
	}
	tr.Old.Role = domain.Role(oldRole)
	tr.Old.Status = domain.AccountStatus(oldStatus)
	tr.New.Role = domain.Role(newRole)
	tr.New.Status = domain.AccountStatus(newStatus)
	return tr, nil
}
