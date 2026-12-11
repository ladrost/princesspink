// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

const (
	userDEKKeyVersion uint16 = 1
)

// UserPIIColumn identifies one of the seven direct user PII columns in
// user_admin.* protected by per-user crypto-shredding keys under ADR-0025 §3.1.
type UserPIIColumn struct {
	// Table is the PostgreSQL table name inside schema user_admin.
	Table string

	// Column is the encrypted BYTEA column name.
	Column string
}

var (
	// PIIColumnUserEmail targets user_admin.users.email_enc.
	PIIColumnUserEmail = UserPIIColumn{Table: "users", Column: "email_enc"}

	// PIIColumnUserDisplayName targets user_admin.users.display_name_enc.
	PIIColumnUserDisplayName = UserPIIColumn{Table: "users", Column: "display_name_enc"}

	// PIIColumnSessionIPPrefix targets user_admin.sessions.ip_prefix_enc.
	PIIColumnSessionIPPrefix = UserPIIColumn{Table: "sessions", Column: "ip_prefix_enc"}

	// PIIColumnGmPromotionRequestNote targets user_admin.gm_promotion_requests.request_note_enc.
	PIIColumnGmPromotionRequestNote = UserPIIColumn{Table: "gm_promotion_requests", Column: "request_note_enc"}

	// PIIColumnEmailChangeNewEmail targets user_admin.email_change_tokens.new_email_enc.
	PIIColumnEmailChangeNewEmail = UserPIIColumn{Table: "email_change_tokens", Column: "new_email_enc"}

	// PIIColumnGdprRequestUserStatement targets user_admin.gdpr_requests.user_statement_enc.
	PIIColumnGdprRequestUserStatement = UserPIIColumn{Table: "gdpr_requests", Column: "user_statement_enc"}

	// PIIColumnGdprExportPayload targets user_admin.gdpr_export_artifacts.payload_enc.
	PIIColumnGdprExportPayload = UserPIIColumn{Table: "gdpr_export_artifacts", Column: "payload_enc"}
)

// isAllowed reports whether c belongs to the closed set of seven direct user
// PII columns governed by per-user crypto-shredding keys (ADR-0025 §3.1).
func (c UserPIIColumn) isAllowed() bool {
	switch c {
	case PIIColumnUserEmail,
		PIIColumnUserDisplayName,
		PIIColumnSessionIPPrefix,
		PIIColumnGmPromotionRequestNote,
		PIIColumnEmailChangeNewEmail,
		PIIColumnGdprRequestUserStatement,
		PIIColumnGdprExportPayload:
		return true
	default:
		return false
	}
}

// String returns the canonical "<schema>.<table>.<column>" label for c.
func (c UserPIIColumn) String() string {
	return schemaName + "." + c.Table + "." + c.Column
}

// UserErasureKeyRecord represents a persisted row in
// user_admin.user_erasure_keys storing a user's HPKE-wrapped 256-bit
// user_pii_dek or its irreversibly shredded tombstone state (ADR-0025).
//
// Formatting or logging UserErasureKeyRecord unconditionally redacts
// WrappedUserDEK bytes.
type UserErasureKeyRecord struct {
	// UserID references user_admin.users(id).
	UserID uuid.UserID

	// WrappedUserDEK holds the HPKE ML-KEM-1024 + P-384 wrapped 256-bit
	// user_pii_dek when Status == ACTIVE, and nil when Status == SHREDDED.
	WrappedUserDEK []byte

	// WrapAlg records the key-wrapping algorithm identifier
	// (HPKE_MLKEM1024_P384_AES256GCM).
	WrapAlg string

	// Status indicates whether the per-user DEK is ACTIVE or SHREDDED.
	Status domain.ErasureKeyStatus

	// CreatedAt is the UTC timestamp when the key was provisioned.
	CreatedAt time.Time

	// ShreddedAt records when the key was irreversibly destroyed, if SHREDDED.
	ShreddedAt *time.Time
}

// String implements [fmt.Stringer] and unconditionally redacts WrappedUserDEK.
func (r UserErasureKeyRecord) String() string {
	return fmt.Sprintf(
		"UserErasureKeyRecord{user_id=%s status=%s wrap_alg=%s wrapped_user_dek=%s}",
		r.UserID,
		r.Status,
		r.WrapAlg,
		redactedPlaceholder,
	)
}

// GoString implements [fmt.GoStringer] and redacts WrappedUserDEK.
func (r UserErasureKeyRecord) GoString() string {
	return r.String()
}

// LogValue implements [slog.LogValuer] and emits only non-PII key metadata.
func (r UserErasureKeyRecord) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("user_id", r.UserID.String()),
		slog.String("key_status", r.Status.String()),
		slog.String("wrap_alg", r.WrapAlg),
		slog.String("wrapped_user_dek", redactedPlaceholder),
	)
}

// UserErasureKeyStore defines the narrow persistence contract consumed by
// [UserErasureKeyManager] for reading, provisioning, and irreversibly
// shredding rows in user_admin.user_erasure_keys (ADR-0025).
type UserErasureKeyStore interface {
	CreateUserErasureKey(ctx context.Context, record UserErasureKeyRecord) error
	GetUserErasureKey(ctx context.Context, userID uuid.UserID) (UserErasureKeyRecord, error)
	ShredUserErasureKey(ctx context.Context, userID uuid.UserID, shreddedAt time.Time) error
}

// UserErasureKeyOption configures optional dependencies on
// [UserErasureKeyManager].
type UserErasureKeyOption func(*UserErasureKeyManager)

// WithErasureKeyClock overrides the UTC clock used when stamping CreatedAt and
// ShreddedAt metadata.
func WithErasureKeyClock(fn func() time.Time) UserErasureKeyOption {
	return func(m *UserErasureKeyManager) {
		if fn != nil {
			m.nowFn = fn
		}
	}
}

// UserErasureKeyManager manages per-user 256-bit PII DEKs wrapped under
// USER_ADMIN_KEK_FILE via hpke.MLKEM1024P384(), derives per-column HKDF-SHA-384
// subkeys, and seals/opens direct user PII columns bound to
// (schema, table, column, row_id, user_id) AAD (ADR-0024, ADR-0025).
//
// All methods on UserErasureKeyManager are safe for concurrent use by multiple
// goroutines when backed by a concurrency-safe [UserErasureKeyStore].
type UserErasureKeyManager struct {
	kek     *sharedcrypto.KEKPrivateKey
	aeadAlg sharedcrypto.Algorithm
	store   UserErasureKeyStore
	nowFn   func() time.Time
}

// NewUserErasureKeyManager constructs a validated [UserErasureKeyManager]
// backed by USER_ADMIN_KEK_FILE's derived hybrid HPKE key pair, configured
// ppenc1 AEAD cipher, and persistence store.
func NewUserErasureKeyManager(
	kek *sharedcrypto.KEKPrivateKey,
	aeadAlg sharedcrypto.Algorithm,
	store UserErasureKeyStore,
	opts ...UserErasureKeyOption,
) (*UserErasureKeyManager, error) {
	if kek == nil {
		return nil, fmt.Errorf("%w: root KEK must not be nil", domain.ErrInvalidArgument)
	}
	if !aeadAlg.Valid() {
		return nil, fmt.Errorf("%w: unsupported AEAD algorithm %s", sharedcrypto.ErrInvalidAlgorithm, aeadAlg)
	}
	if store == nil {
		return nil, fmt.Errorf("%w: user erasure key store must not be nil", domain.ErrInvalidArgument)
	}
	mgr := &UserErasureKeyManager{
		kek:     kek,
		aeadAlg: aeadAlg,
		store:   store,
		nowFn:   time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(mgr)
		}
	}
	return mgr, nil
}

// userPIIAAD builds the canonical structured AAD binding a per-user encrypted
// PII column permanently to (schema, table, column, row_id, user_id) and
// deriving a distinct per-column HKDF-SHA-384 subkey via libs/crypto
// (ADR-0024 §3.2, ADR-0025 §3.1).
func userPIIAAD(col UserPIIColumn, rowID uuid.UUID, userID uuid.UserID) (sharedcrypto.AAD, error) {
	if !col.isAllowed() {
		return sharedcrypto.AAD{}, fmt.Errorf("%w: %s", ErrDisallowedPIIColumn, col)
	}
	if rowID.IsNil() {
		return sharedcrypto.AAD{}, fmt.Errorf("%w: row_id must not be nil", domain.ErrInvalidArgument)
	}
	if userID.IsNil() {
		return sharedcrypto.AAD{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	return sharedcrypto.ScopedColumnAAD(schemaName, col.Table, col.Column, rowID.String(), userID.String()), nil
}

// GenerateWrappedUserKey generates a fresh cryptographically random 256-bit
// user_pii_dek for userID and wraps it under USER_ADMIN_KEK_FILE using hybrid
// hpke.MLKEM1024P384() bound to userID's canonical wrap context without yet
// writing to storage.
func (m *UserErasureKeyManager) GenerateWrappedUserKey(userID uuid.UserID) (UserErasureKeyRecord, error) {
	if m == nil || m.kek == nil {
		return UserErasureKeyRecord{}, fmt.Errorf("%w: user erasure key manager is not initialized", domain.ErrFailedPrecondition)
	}
	if userID.IsNil() {
		return UserErasureKeyRecord{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}

	userDEK, err := sharedcrypto.GenerateDEK()
	if err != nil {
		return UserErasureKeyRecord{}, fmt.Errorf("generate per-user pii dek: %w", err)
	}
	defer sharedcrypto.ZeroBytes(userDEK)

	wrapped, err := sharedcrypto.WrapDEK(m.kek.PublicKey(), userDEK, userDEKWrapContext(userID))
	if err != nil {
		return UserErasureKeyRecord{}, fmt.Errorf("wrap per-user pii dek: %w", err)
	}

	return UserErasureKeyRecord{
		UserID:         userID,
		WrappedUserDEK: wrapped,
		WrapAlg:        sharedcrypto.WrapAlgHPKEMLKEM1024P384AES256GCM,
		Status:         domain.ErasureKeyStatusActive,
		CreatedAt:      m.nowFn().UTC(),
	}, nil
}

// ProvisionUserKey generates a unique 256-bit user_pii_dek wrapped under
// USER_ADMIN_KEK_FILE via hpke.MLKEM1024P384() and persists it through the
// configured [UserErasureKeyStore].
func (m *UserErasureKeyManager) ProvisionUserKey(ctx context.Context, userID uuid.UserID) (UserErasureKeyRecord, error) {
	if err := m.ensureReady(ctx); err != nil {
		return UserErasureKeyRecord{}, err
	}
	record, err := m.GenerateWrappedUserKey(userID)
	if err != nil {
		return UserErasureKeyRecord{}, err
	}
	if err := m.store.CreateUserErasureKey(ctx, record); err != nil {
		return UserErasureKeyRecord{}, fmt.Errorf("persist user erasure key: %w", err)
	}
	return record, nil
}

// ShredUserKey irreversibly destroys userID's wrapped per-user PII DEK in the
// configured [UserErasureKeyStore] (setting key_status = 'SHREDDED' and
// wrapped_user_dek = NULL per GDPR Art. 17 / ADR-0025).
func (m *UserErasureKeyManager) ShredUserKey(ctx context.Context, userID uuid.UserID) error {
	if err := m.ensureReady(ctx); err != nil {
		return err
	}
	if userID.IsNil() {
		return fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	if err := m.store.ShredUserErasureKey(ctx, userID, m.nowFn().UTC()); err != nil {
		return fmt.Errorf("shred user erasure key: %w", err)
	}
	return nil
}

// SealUserPII loads userID's active per-user PII DEK from the store, derives a
// per-column HKDF-SHA-384 subkey, and encrypts plaintext into a ppenc1 AEAD
// ciphertext bound to (schema, table, column, row_id, user_id) AAD.
//
// If userID's key has been crypto-shredded (key_status == 'SHREDDED'),
// SealUserPII fails immediately with [ErrUserKeyShredded].
func (m *UserErasureKeyManager) SealUserPII(
	ctx context.Context,
	userID uuid.UserID,
	col UserPIIColumn,
	rowID uuid.UUID,
	plaintext []byte,
) ([]byte, error) {
	record, err := m.loadKeyRecord(ctx, userID, col, rowID)
	if err != nil {
		return nil, err
	}
	return m.SealUserPIIWithRecord(ctx, record, col, rowID, plaintext)
}

// OpenUserPII loads userID's active per-user PII DEK from the store, derives
// the matching per-column HKDF-SHA-384 subkey, and authenticates/decrypts
// ciphertext against (schema, table, column, row_id, user_id) AAD.
//
// If userID's key has been crypto-shredded (key_status == 'SHREDDED'),
// OpenUserPII returns [ErrUserKeyShredded] immediately. Any row, column,
// table, or user transplant fails with [sharedcrypto.ErrCiphertextTampered].
func (m *UserErasureKeyManager) OpenUserPII(
	ctx context.Context,
	userID uuid.UserID,
	col UserPIIColumn,
	rowID uuid.UUID,
	ciphertext []byte,
) ([]byte, error) {
	record, err := m.loadKeyRecord(ctx, userID, col, rowID)
	if err != nil {
		return nil, err
	}
	return m.OpenUserPIIWithRecord(ctx, record, col, rowID, ciphertext)
}

// SealUserPIIWithRecord seals plaintext using a caller-supplied
// [UserErasureKeyRecord] (for example, inside an existing PostgreSQL
// transaction) while enforcing all SHREDDED, allow-list, and AAD invariants.
func (m *UserErasureKeyManager) SealUserPIIWithRecord(
	ctx context.Context,
	record UserErasureKeyRecord,
	col UserPIIColumn,
	rowID uuid.UUID,
	plaintext []byte,
) ([]byte, error) {
	return m.withTransientUserRing(record, col, rowID, func(ring *sharedcrypto.KeyRing, aad sharedcrypto.AAD) ([]byte, error) {
		sealed, err := ring.Seal(ctx, aad, plaintext)
		if err != nil {
			return nil, fmt.Errorf("seal %s: %w", col, err)
		}
		return sealed, nil
	})
}

// OpenUserPIIWithRecord verifies and decrypts ciphertext using a
// caller-supplied [UserErasureKeyRecord], returning [ErrUserKeyShredded] when
// record.Status == SHREDDED and [sharedcrypto.ErrCiphertextTampered] on any
// AAD or authentication mismatch.
func (m *UserErasureKeyManager) OpenUserPIIWithRecord(
	ctx context.Context,
	record UserErasureKeyRecord,
	col UserPIIColumn,
	rowID uuid.UUID,
	ciphertext []byte,
) ([]byte, error) {
	return m.withTransientUserRing(record, col, rowID, func(ring *sharedcrypto.KeyRing, aad sharedcrypto.AAD) ([]byte, error) {
		plain, err := ring.Open(ctx, aad, ciphertext)
		if err != nil {
			return nil, fmt.Errorf("open %s: %w", col, err)
		}
		return plain, nil
	})
}

func (m *UserErasureKeyManager) loadKeyRecord(
	ctx context.Context,
	userID uuid.UserID,
	col UserPIIColumn,
	rowID uuid.UUID,
) (UserErasureKeyRecord, error) {
	if err := m.ensureReady(ctx); err != nil {
		return UserErasureKeyRecord{}, err
	}
	if _, err := userPIIAAD(col, rowID, userID); err != nil {
		return UserErasureKeyRecord{}, err
	}
	record, err := m.store.GetUserErasureKey(ctx, userID)
	if err != nil {
		return UserErasureKeyRecord{}, fmt.Errorf("load user erasure key: %w", err)
	}
	return record, nil
}

func (m *UserErasureKeyManager) withTransientUserRing(
	record UserErasureKeyRecord,
	col UserPIIColumn,
	rowID uuid.UUID,
	fn func(ring *sharedcrypto.KeyRing, aad sharedcrypto.AAD) ([]byte, error),
) ([]byte, error) {
	if m == nil || m.kek == nil {
		return nil, fmt.Errorf("%w: user erasure key manager is not initialized", domain.ErrFailedPrecondition)
	}
	aad, err := userPIIAAD(col, rowID, record.UserID)
	if err != nil {
		return nil, err
	}
	ring, err := m.openTransientUserRing(record)
	if err != nil {
		return nil, err
	}
	defer ring.Zeroize()
	return fn(ring, aad)
}

// String implements [fmt.Stringer] and unconditionally redacts Root KEK bytes.
func (m *UserErasureKeyManager) String() string {
	if m == nil {
		return "UserErasureKeyManager{<nil>}"
	}
	return fmt.Sprintf("UserErasureKeyManager{aead_alg=%s kek=%s}", m.aeadAlg, redactedPlaceholder)
}

// GoString implements [fmt.GoStringer] and redacts Root KEK bytes.
func (m *UserErasureKeyManager) GoString() string {
	return m.String()
}

// LogValue implements [slog.LogValuer] and emits only non-secret manager metadata.
func (m *UserErasureKeyManager) LogValue() slog.Value {
	if m == nil {
		return slog.StringValue("UserErasureKeyManager{<nil>}")
	}
	return slog.GroupValue(
		slog.String("aead_alg", m.aeadAlg.String()),
		slog.String("kek", redactedPlaceholder),
	)
}

func (m *UserErasureKeyManager) ensureReady(ctx context.Context) error {
	if m == nil || m.kek == nil || m.store == nil {
		return fmt.Errorf("%w: user erasure key manager is not initialized", domain.ErrFailedPrecondition)
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("user erasure key operation canceled: %w", err)
		}
	}
	return nil
}

func (m *UserErasureKeyManager) openTransientUserRing(record UserErasureKeyRecord) (*sharedcrypto.KeyRing, error) {
	if record.Status == domain.ErasureKeyStatusShredded {
		return nil, fmt.Errorf("%w: user %s", ErrUserKeyShredded, record.UserID)
	}
	if record.Status != domain.ErasureKeyStatusActive {
		return nil, fmt.Errorf("%w: invalid user erasure key status %q", domain.ErrInvalidArgument, record.Status)
	}
	if len(record.WrappedUserDEK) == 0 {
		return nil, fmt.Errorf("%w: missing wrapped_user_dek for user %s", ErrUserKeyShredded, record.UserID)
	}
	if record.WrapAlg != sharedcrypto.WrapAlgHPKEMLKEM1024P384AES256GCM {
		return nil, fmt.Errorf("%w: unsupported user DEK wrap algorithm %q", sharedcrypto.ErrInvalidAlgorithm, record.WrapAlg)
	}

	userDEK, err := sharedcrypto.UnwrapDEK(m.kek, record.WrappedUserDEK, userDEKWrapContext(record.UserID))
	if err != nil {
		return nil, fmt.Errorf("unwrap per-user pii dek: %w", err)
	}
	defer sharedcrypto.ZeroBytes(userDEK)

	ring, err := sharedcrypto.NewKeyRing(sharedcrypto.KeyEntry{
		Version:   userDEKKeyVersion,
		Algorithm: m.aeadAlg,
		Status:    sharedcrypto.KeyStatusActive,
		DEK:       userDEK,
	})
	if err != nil {
		return nil, fmt.Errorf("construct transient user pii ring: %w", err)
	}
	return ring, nil
}

func userDEKWrapContext(userID uuid.UserID) []byte {
	return fmt.Appendf(nil, "princesspink:v1:%s.user_erasure_keys:%s", schemaName, userID.String())
}
