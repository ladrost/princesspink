// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ladrost/princesspink/libs/uuid"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

// UserErasureKeyRepository persists per-user quantum-safe PII DEK records in
// user_admin.user_erasure_keys and implements [uacrypto.UserErasureKeyStore]
// alongside transactional DBTX methods (ADR-0024, ADR-0025).
type UserErasureKeyRepository struct {
	pool DBTX
}

var _ uacrypto.UserErasureKeyStore = (*UserErasureKeyRepository)(nil)

// NewUserErasureKeyRepository constructs a [UserErasureKeyRepository] backed by pool.
func NewUserErasureKeyRepository(pool *pgxpool.Pool) (*UserErasureKeyRepository, error) {
	if pool == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return newUserErasureKeyRepository(pool)
}

func newUserErasureKeyRepository(db DBTX) (*UserErasureKeyRepository, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return &UserErasureKeyRepository{pool: db}, nil
}

// CreateUserErasureKey implements [uacrypto.UserErasureKeyStore] using the
// repository's underlying pool.
func (r *UserErasureKeyRepository) CreateUserErasureKey(ctx context.Context, record uacrypto.UserErasureKeyRecord) error {
	return r.Create(ctx, r.pool, record)
}

// GetUserErasureKey implements [uacrypto.UserErasureKeyStore] using the
// repository's underlying pool.
func (r *UserErasureKeyRepository) GetUserErasureKey(ctx context.Context, userID uuid.UserID) (uacrypto.UserErasureKeyRecord, error) {
	return r.Get(ctx, r.pool, userID)
}

// ShredUserErasureKey implements [uacrypto.UserErasureKeyStore] using the
// repository's underlying pool.
func (r *UserErasureKeyRepository) ShredUserErasureKey(ctx context.Context, userID uuid.UserID, shreddedAt time.Time) error {
	return r.Shred(ctx, r.pool, userID, shreddedAt)
}

// Create inserts a new ACTIVE per-user erasure key record inside db.
func (r *UserErasureKeyRepository) Create(ctx context.Context, db DBTX, record uacrypto.UserErasureKeyRecord) error {
	if db == nil {
		db = r.pool
	}
	if record.UserID.IsNil() {
		return fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	if !record.Status.IsValid() {
		return fmt.Errorf("%w: invalid erasure key_status %q", domain.ErrInvalidArgument, record.Status)
	}
	createdAt := record.CreatedAt.UTC()
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	const insertSQL = `
		INSERT INTO user_admin.user_erasure_keys (
			user_id,
			wrapped_user_dek,
			wrap_alg,
			key_status,
			created_at,
			shredded_at
		)
		VALUES ($1, $2, $3, $4, $5, $6)
	`
	if _, err := db.Exec(
		ctx,
		insertSQL,
		record.UserID.String(),
		record.WrappedUserDEK,
		record.WrapAlg,
		string(record.Status),
		createdAt,
		record.ShreddedAt,
	); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return fmt.Errorf("%w: erasure key already exists for user", domain.ErrConflict)
		}
		return fmt.Errorf("insert user_admin.user_erasure_keys: %w", err)
	}
	return nil
}

// Get fetches the per-user erasure key record for userID inside db.
func (r *UserErasureKeyRepository) Get(ctx context.Context, db DBTX, userID uuid.UserID) (uacrypto.UserErasureKeyRecord, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return uacrypto.UserErasureKeyRecord{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}

	const selectSQL = `
		SELECT user_id, wrapped_user_dek, wrap_alg, key_status, created_at, shredded_at
		FROM user_admin.user_erasure_keys
		WHERE user_id = $1
	`
	var (
		rawUID     string
		wrappedDEK []byte
		wrapAlg    string
		rawStatus  string
		createdAt  time.Time
		shreddedAt *time.Time
	)
	err := db.QueryRow(ctx, selectSQL, userID.String()).Scan(
		&rawUID,
		&wrappedDEK,
		&wrapAlg,
		&rawStatus,
		&createdAt,
		&shreddedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return uacrypto.UserErasureKeyRecord{}, domain.ErrNotFound
	}
	if err != nil {
		return uacrypto.UserErasureKeyRecord{}, fmt.Errorf("select user_admin.user_erasure_keys: %w", err)
	}

	parsedUID, err := uuid.ParseUserID(rawUID)
	if err != nil {
		return uacrypto.UserErasureKeyRecord{}, fmt.Errorf("parse erasure key user_id: %w", err)
	}
	return uacrypto.UserErasureKeyRecord{
		UserID:         parsedUID,
		WrappedUserDEK: wrappedDEK,
		WrapAlg:        wrapAlg,
		Status:         domain.ErasureKeyStatus(rawStatus),
		CreatedAt:      createdAt.UTC(),
		ShreddedAt:     shreddedAt,
	}, nil
}

// Shred irreversibly destroys userID's wrapped per-user PII DEK inside db
// (sealed permanently by the PostgreSQL BEFORE UPDATE trigger; ADR-0025).
func (r *UserErasureKeyRepository) Shred(ctx context.Context, db DBTX, userID uuid.UserID, shreddedAt time.Time) error {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	ts := shreddedAt.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}

	const shredSQL = `
		UPDATE user_admin.user_erasure_keys
		SET wrapped_user_dek = NULL,
		    key_status = 'SHREDDED',
		    shredded_at = $2
		WHERE user_id = $1
		  AND key_status = 'ACTIVE'
	`
	tag, err := db.Exec(ctx, shredSQL, userID.String(), ts)
	if err != nil {
		return fmt.Errorf("shred user_admin.user_erasure_keys: %w", err)
	}
	if tag.RowsAffected() == 0 {
		// Distinguish already-shredded from missing row.
		existing, getErr := r.Get(ctx, db, userID)
		if getErr != nil {
			return getErr
		}
		if existing.Status == domain.ErasureKeyStatusShredded {
			return uacrypto.ErrUserKeyShredded
		}
		return domain.ErrNotFound
	}
	return nil
}
