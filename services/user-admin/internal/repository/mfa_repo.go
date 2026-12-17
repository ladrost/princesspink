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
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

// StoredMFACredential represents a persisted TOTP or WebAuthn row in
// user_admin.mfa_credentials (ADR-0010, ADR-0024).
type StoredMFACredential struct {
	// ID is the RFC 9562 UUIDv7 credential row identifier.
	ID uuid.UUID

	// UserID identifies the owning user.
	UserID uuid.UserID

	// Method identifies the MFA factor type (TOTP or WEBAUTHN).
	Method domain.MFAMethod

	// EncryptedSecret holds the ppenc1 AEAD ciphertext of the TOTP secret (TOTP only).
	EncryptedSecret []byte

	// LastUsedTimestep records the last accepted 30-second TOTP counter for replay prevention.
	LastUsedTimestep *int64

	// CredentialID holds the WebAuthn authenticator credential identifier bytes (WEBAUTHN only).
	CredentialID []byte

	// PublicKeyEnc holds the ppenc1 AEAD ciphertext of the COSE public key (WEBAUTHN only).
	PublicKeyEnc []byte

	// SignCount holds the monotonic WebAuthn authenticator signature counter (WEBAUTHN only).
	SignCount *uint32

	// VerifiedAt records when enrollment confirmation succeeded (nil while pending).
	VerifiedAt *time.Time

	// CreatedAt is the UTC creation timestamp.
	CreatedAt time.Time
}

// MFARepository manages encrypted TOTP/WebAuthn credentials and single-use
// hashed recovery codes in user_admin.mfa_credentials and
// user_admin.mfa_recovery_codes (ADR-0010, ADR-0024).
type MFARepository struct {
	pool DBTX
}

// NewMFARepository constructs an [MFARepository] backed by pool.
func NewMFARepository(pool *pgxpool.Pool) (*MFARepository, error) {
	if pool == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return newMFARepository(pool)
}

func newMFARepository(db DBTX) (*MFARepository, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: postgres pool is nil", domain.ErrInvalidArgument)
	}
	return &MFARepository{pool: db}, nil
}

// DeletePendingTOTPCredentials removes unconfirmed TOTP enrollment rows for
// userID before starting a fresh enrollment.
func (r *MFARepository) DeletePendingTOTPCredentials(ctx context.Context, db DBTX, userID uuid.UserID) error {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	const delSQL = `
		DELETE FROM user_admin.mfa_credentials
		WHERE user_id = $1
		  AND method = 'TOTP'
		  AND verified_at IS NULL
	`
	if _, err := db.Exec(ctx, delSQL, userID.String()); err != nil {
		return fmt.Errorf("delete pending TOTP credentials: %w", err)
	}
	return nil
}

// CreateMFACredential inserts a TOTP or WebAuthn credential row into
// user_admin.mfa_credentials.
func (r *MFARepository) CreateMFACredential(ctx context.Context, db DBTX, cred StoredMFACredential) error {
	if db == nil {
		db = r.pool
	}
	if cred.ID.IsNil() || cred.UserID.IsNil() || !cred.Method.IsValid() {
		return fmt.Errorf("%w: invalid MFA credential record", domain.ErrInvalidArgument)
	}
	createdAt := cred.CreatedAt.UTC()
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	var signCountArg *int64
	if cred.SignCount != nil {
		v := int64(*cred.SignCount)
		signCountArg = &v
	}

	const insertSQL = `
		INSERT INTO user_admin.mfa_credentials (
			id,
			user_id,
			method,
			encrypted_secret,
			last_used_timestep,
			credential_id,
			public_key_enc,
			sign_count,
			verified_at,
			created_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`
	if _, err := db.Exec(
		ctx,
		insertSQL,
		cred.ID.String(),
		cred.UserID.String(),
		string(cred.Method),
		cred.EncryptedSecret,
		cred.LastUsedTimestep,
		cred.CredentialID,
		cred.PublicKeyEnc,
		signCountArg,
		cred.VerifiedAt,
		createdAt,
	); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return fmt.Errorf("%w: WebAuthn credential already registered", domain.ErrConflict)
		}
		return fmt.Errorf("insert user_admin.mfa_credentials: %w", err)
	}
	return nil
}

// GetMFACredentialByID fetches a credential owned by userID.
func (r *MFARepository) GetMFACredentialByID(
	ctx context.Context,
	db DBTX,
	credID uuid.UUID,
	userID uuid.UserID,
) (StoredMFACredential, error) {
	if db == nil {
		db = r.pool
	}
	if credID.IsNil() || userID.IsNil() {
		return StoredMFACredential{}, fmt.Errorf("%w: credential_id and user_id are required", domain.ErrInvalidArgument)
	}
	const query = `
		SELECT
			id, user_id, method, encrypted_secret, last_used_timestep,
			credential_id, public_key_enc, sign_count, verified_at, created_at
		FROM user_admin.mfa_credentials
		WHERE id = $1
		  AND user_id = $2
	`
	return scanStoredMFACredential(db.QueryRow(ctx, query, credID.String(), userID.String()))
}

// ListVerifiedMFACredentials returns all confirmed (verified_at IS NOT NULL)
// MFA credentials for userID ordered by creation time.
func (r *MFARepository) ListVerifiedMFACredentials(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
) ([]StoredMFACredential, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return nil, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	const query = `
		SELECT
			id, user_id, method, encrypted_secret, last_used_timestep,
			credential_id, public_key_enc, sign_count, verified_at, created_at
		FROM user_admin.mfa_credentials
		WHERE user_id = $1
		  AND verified_at IS NOT NULL
		ORDER BY created_at ASC, id ASC
	`
	rows, err := db.Query(ctx, query, userID.String())
	if err != nil {
		return nil, fmt.Errorf("list verified mfa_credentials: %w", err)
	}
	defer rows.Close()

	var creds []StoredMFACredential
	for rows.Next() {
		c, scanErr := scanStoredMFACredential(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		creds = append(creds, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate verified mfa_credentials: %w", err)
	}
	return creds, nil
}

// ConfirmTOTPCredential atomically verifies a pending TOTP credential and
// records the initial accepted timestep so the confirming code cannot be replayed.
func (r *MFARepository) ConfirmTOTPCredential(
	ctx context.Context,
	db DBTX,
	credID uuid.UUID,
	userID uuid.UserID,
	timestep int64,
	verifiedAt time.Time,
) (bool, error) {
	if db == nil {
		db = r.pool
	}
	if credID.IsNil() || userID.IsNil() {
		return false, fmt.Errorf("%w: credential_id and user_id are required", domain.ErrInvalidArgument)
	}
	const updateSQL = `
		UPDATE user_admin.mfa_credentials
		SET verified_at = $3,
		    last_used_timestep = $4
		WHERE id = $1
		  AND user_id = $2
		  AND method = 'TOTP'
		  AND verified_at IS NULL
	`
	tag, err := db.Exec(ctx, updateSQL, credID.String(), userID.String(), verifiedAt.UTC(), timestep)
	if err != nil {
		return false, fmt.Errorf("confirm TOTP credential: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// AdvanceTOTPTimestep atomically advances last_used_timestep on a verified TOTP
// credential only when timestep strictly exceeds any previously accepted step,
// preventing concurrent RFC 6238 replay attacks.
func (r *MFARepository) AdvanceTOTPTimestep(
	ctx context.Context,
	db DBTX,
	credID uuid.UUID,
	userID uuid.UserID,
	timestep int64,
) (bool, error) {
	if db == nil {
		db = r.pool
	}
	if credID.IsNil() || userID.IsNil() {
		return false, fmt.Errorf("%w: credential_id and user_id are required", domain.ErrInvalidArgument)
	}
	const updateSQL = `
		UPDATE user_admin.mfa_credentials
		SET last_used_timestep = $3
		WHERE id = $1
		  AND user_id = $2
		  AND method = 'TOTP'
		  AND verified_at IS NOT NULL
		  AND (last_used_timestep IS NULL OR last_used_timestep < $3)
	`
	tag, err := db.Exec(ctx, updateSQL, credID.String(), userID.String(), timestep)
	if err != nil {
		return false, fmt.Errorf("advance TOTP timestep: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// AdvanceWebAuthnSignCount updates the WebAuthn signature counter atomically,
// preserving monotonic counter protection (allowing 0 -> 0 for stateless passkeys).
func (r *MFARepository) AdvanceWebAuthnSignCount(
	ctx context.Context,
	db DBTX,
	credID uuid.UUID,
	userID uuid.UserID,
	newSignCount uint32,
) (bool, error) {
	if db == nil {
		db = r.pool
	}
	if credID.IsNil() || userID.IsNil() {
		return false, fmt.Errorf("%w: credential_id and user_id are required", domain.ErrInvalidArgument)
	}
	const updateSQL = `
		UPDATE user_admin.mfa_credentials
		SET sign_count = $3
		WHERE id = $1
		  AND user_id = $2
		  AND method = 'WEBAUTHN'
		  AND verified_at IS NOT NULL
		  AND (sign_count IS NULL OR (sign_count = 0 AND $3 = 0) OR sign_count < $3)
	`
	tag, err := db.Exec(ctx, updateSQL, credID.String(), userID.String(), int64(newSignCount))
	if err != nil {
		return false, fmt.Errorf("advance WebAuthn sign_count: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// DeleteAllMFACredentials removes every MFA factor belonging to userID.
func (r *MFARepository) DeleteAllMFACredentials(ctx context.Context, db DBTX, userID uuid.UserID) error {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	if _, err := db.Exec(ctx, `DELETE FROM user_admin.mfa_credentials WHERE user_id = $1`, userID.String()); err != nil {
		return fmt.Errorf("delete all mfa_credentials: %w", err)
	}
	return nil
}

// ReplaceRecoveryCodes deletes any existing recovery codes for userID and
// inserts the supplied replacement batch inside db.
func (r *MFARepository) ReplaceRecoveryCodes(
	ctx context.Context,
	db DBTX,
	userID uuid.UserID,
	records []uacrypto.RecoveryCodeRecord,
) error {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	if err := r.DeleteAllRecoveryCodes(ctx, db, userID); err != nil {
		return err
	}

	const insertSQL = `
		INSERT INTO user_admin.mfa_recovery_codes (id, user_id, code_hash, used_at, created_at)
		VALUES ($1, $2, $3, $4, $5)
	`
	for i := range records {
		rec := records[i]
		id := rec.ID
		if id.IsNil() {
			genID, err := uuid.NewV7()
			if err != nil {
				return fmt.Errorf("generate recovery code UUIDv7: %w", err)
			}
			id = genID
		}
		createdAt := rec.CreatedAt.UTC()
		if createdAt.IsZero() {
			createdAt = time.Now().UTC()
		}
		if _, err := db.Exec(ctx, insertSQL, id.String(), userID.String(), rec.CodeHash, rec.UsedAt, createdAt); err != nil {
			return fmt.Errorf("insert mfa_recovery_codes[%d]: %w", i, err)
		}
	}
	return nil
}

// ListRecoveryCodes returns all recovery code records belonging to userID.
func (r *MFARepository) ListRecoveryCodes(ctx context.Context, db DBTX, userID uuid.UserID) ([]uacrypto.RecoveryCodeRecord, error) {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return nil, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	const query = `
		SELECT id, user_id, code_hash, used_at, created_at
		FROM user_admin.mfa_recovery_codes
		WHERE user_id = $1
		ORDER BY created_at ASC, id ASC
	`
	rows, err := db.Query(ctx, query, userID.String())
	if err != nil {
		return nil, fmt.Errorf("list mfa_recovery_codes: %w", err)
	}
	defer rows.Close()

	var records []uacrypto.RecoveryCodeRecord
	for rows.Next() {
		var (
			rawID  string
			rawUID string
			rec    uacrypto.RecoveryCodeRecord
		)
		if scanErr := rows.Scan(&rawID, &rawUID, &rec.CodeHash, &rec.UsedAt, &rec.CreatedAt); scanErr != nil {
			return nil, fmt.Errorf("scan mfa_recovery_codes: %w", scanErr)
		}
		parsedID, err := uuid.ParseNonNil(rawID)
		if err != nil {
			return nil, fmt.Errorf("parse recovery code id: %w", err)
		}
		parsedUID, err := uuid.ParseUserID(rawUID)
		if err != nil {
			return nil, fmt.Errorf("parse recovery code user_id: %w", err)
		}
		rec.ID = parsedID
		rec.UserID = parsedUID
		rec.CreatedAt = rec.CreatedAt.UTC()
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate mfa_recovery_codes: %w", err)
	}
	return records, nil
}

// BurnRecoveryCode atomically marks a single recovery code used so concurrent
// presentations cannot reuse the same backup code.
func (r *MFARepository) BurnRecoveryCode(
	ctx context.Context,
	db DBTX,
	codeID uuid.UUID,
	userID uuid.UserID,
	usedAt time.Time,
) (bool, error) {
	if db == nil {
		db = r.pool
	}
	if codeID.IsNil() || userID.IsNil() {
		return false, fmt.Errorf("%w: code_id and user_id are required", domain.ErrInvalidArgument)
	}
	const updateSQL = `
		UPDATE user_admin.mfa_recovery_codes
		SET used_at = $3
		WHERE id = $1
		  AND user_id = $2
		  AND used_at IS NULL
	`
	tag, err := db.Exec(ctx, updateSQL, codeID.String(), userID.String(), usedAt.UTC())
	if err != nil {
		return false, fmt.Errorf("burn mfa_recovery_code: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// DeleteAllRecoveryCodes deletes every MFA recovery code belonging to userID.
func (r *MFARepository) DeleteAllRecoveryCodes(ctx context.Context, db DBTX, userID uuid.UserID) error {
	if db == nil {
		db = r.pool
	}
	if userID.IsNil() {
		return fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	if _, err := db.Exec(ctx, `DELETE FROM user_admin.mfa_recovery_codes WHERE user_id = $1`, userID.String()); err != nil {
		return fmt.Errorf("delete all mfa_recovery_codes: %w", err)
	}
	return nil
}

func scanStoredMFACredential(row pgx.Row) (StoredMFACredential, error) {
	var (
		rawID        string
		rawUID       string
		rawMethod    string
		rawSignCount *int64
		cred         StoredMFACredential
	)
	err := row.Scan(
		&rawID,
		&rawUID,
		&rawMethod,
		&cred.EncryptedSecret,
		&cred.LastUsedTimestep,
		&cred.CredentialID,
		&cred.PublicKeyEnc,
		&rawSignCount,
		&cred.VerifiedAt,
		&cred.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return StoredMFACredential{}, domain.ErrNotFound
	}
	if err != nil {
		return StoredMFACredential{}, fmt.Errorf("scan user_admin.mfa_credentials: %w", err)
	}
	parsedID, err := uuid.ParseNonNil(rawID)
	if err != nil {
		return StoredMFACredential{}, fmt.Errorf("parse mfa credential id: %w", err)
	}
	parsedUID, err := uuid.ParseUserID(rawUID)
	if err != nil {
		return StoredMFACredential{}, fmt.Errorf("parse mfa credential user_id: %w", err)
	}
	if rawSignCount != nil {
		if *rawSignCount < 0 || *rawSignCount > math.MaxUint32 {
			return StoredMFACredential{}, fmt.Errorf("invalid webauthn sign_count %d", *rawSignCount)
		}
		v := uint32(*rawSignCount)
		cred.SignCount = &v
	}
	cred.ID = parsedID
	cred.UserID = parsedUID
	cred.Method = domain.MFAMethod(rawMethod)
	cred.CreatedAt = cred.CreatedAt.UTC()
	return cred, nil
}
