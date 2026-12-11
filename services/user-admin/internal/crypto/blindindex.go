// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strings"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

var (
	// ScopeUserEmail scopes HMAC-SHA-384 exact-match email blind indexes in
	// user_admin.users.email_bidx (ADR-0024).
	ScopeUserEmail = sharedcrypto.BlindIndexScope{
		Schema: SchemaName,
		Table:  "users",
		Column: "email_bidx",
	}

	// ScopeEmailChangeNewEmail scopes HMAC-SHA-384 pending email blind indexes
	// in user_admin.email_change_tokens.new_email_bidx (ADR-0024, ADR-0025).
	ScopeEmailChangeNewEmail = sharedcrypto.BlindIndexScope{
		Schema: SchemaName,
		Table:  "email_change_tokens",
		Column: "new_email_bidx",
	}

	// ScopeSessionUserAgent scopes HMAC-SHA-384 client User-Agent fingerprints
	// stored in user_admin.sessions.user_agent_hash (ADR-0024).
	ScopeSessionUserAgent = sharedcrypto.BlindIndexScope{
		Schema: SchemaName,
		Table:  "sessions",
		Column: "user_agent_hash",
	}
)

// BlindIndexer computes deterministic, domain-separated 48-byte HMAC-SHA-384
// blind indexes for user_admin.users.email_bidx,
// user_admin.email_change_tokens.new_email_bidx, and
// user_admin.sessions.user_agent_hash using an independent >= 384-bit blind
// index master key ring (ADR-0024, ADR-0025).
//
// All methods on BlindIndexer are safe for concurrent use by multiple
// goroutines. Formatting or logging BlindIndexer unconditionally redacts key
// material.
type BlindIndexer struct {
	ring *sharedcrypto.BlindIndexRing
}

// NewBlindIndexer constructs a [BlindIndexer] from a validated
// [sharedcrypto.BlindIndexRing].
func NewBlindIndexer(ring *sharedcrypto.BlindIndexRing) (*BlindIndexer, error) {
	if ring == nil {
		return nil, fmt.Errorf("%w: blind index ring must not be nil", domain.ErrInvalidArgument)
	}
	if _, ok := ring.ActiveVersion(); !ok {
		return nil, fmt.Errorf("%w: blind index ring has no active key", sharedcrypto.ErrNoActiveKey)
	}
	return &BlindIndexer{ring: ring}, nil
}

// NewBlindIndexerFromConfig constructs a [BlindIndexer] from user-admin's
// typed [sharedcfg.EncryptionConfig] (USER_ADMIN_BIDX_KEY_FILE) for the
// specified 1-based bidx_key_version, enforcing cryptographic independence from
// USER_ADMIN_KEK_FILE (ADR-0024).
func NewBlindIndexerFromConfig(encCfg sharedcfg.EncryptionConfig, keyVersion uint16) (*BlindIndexer, error) {
	if err := encCfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate encryption config: %w", err)
	}
	if keyVersion == 0 {
		return nil, fmt.Errorf("%w: blind index key version must be >= 1", domain.ErrInvalidArgument)
	}
	raw := strings.TrimSpace(encCfg.BlindIndexKey.Expose())
	if raw == "" {
		return nil, fmt.Errorf("%w: USER_ADMIN_BIDX_KEY_FILE material is empty", domain.ErrFailedPrecondition)
	}

	masterKey, hexErr := hex.DecodeString(raw)
	if hexErr != nil {
		sharedcrypto.ZeroBytes(masterKey)
		masterKey = []byte(raw)
	}
	defer sharedcrypto.ZeroBytes(masterKey)

	ring, err := sharedcrypto.NewBlindIndexRing(sharedcrypto.BlindIndexKeyEntry{
		Version: keyVersion,
		Status:  sharedcrypto.KeyStatusActive,
		Key:     masterKey,
	})
	if err != nil {
		return nil, fmt.Errorf("construct blind index ring: %w", err)
	}
	return &BlindIndexer{ring: ring}, nil
}

// ComputeUserEmail computes the active 48-byte HMAC-SHA-384 blind index for
// user_admin.users.email_bidx after canonical Unicode NFC trimming and
// lowercasing ([sharedcrypto.NormalizeEmail]).
func (b *BlindIndexer) ComputeUserEmail(email string) (sharedcrypto.BlindIndexResult, error) {
	if err := b.ensureReady(); err != nil {
		return sharedcrypto.BlindIndexResult{}, err
	}
	if sharedcrypto.NormalizeValue(email, sharedcrypto.NormalizeEmail) == "" {
		return sharedcrypto.BlindIndexResult{}, fmt.Errorf("%w: email must not be empty", domain.ErrInvalidArgument)
	}
	return b.ring.Compute(ScopeUserEmail, email, sharedcrypto.NormalizeEmail)
}

// LookupUserEmailCandidates returns candidate 48-byte HMAC-SHA-384 blind
// indexes across the active and all DECRYPT_ONLY key versions for
// user_admin.users.email_bidx lookups during zero-downtime key rotation.
func (b *BlindIndexer) LookupUserEmailCandidates(email string) ([]sharedcrypto.BlindIndexResult, error) {
	if err := b.ensureReady(); err != nil {
		return nil, err
	}
	if sharedcrypto.NormalizeValue(email, sharedcrypto.NormalizeEmail) == "" {
		return nil, fmt.Errorf("%w: email must not be empty", domain.ErrInvalidArgument)
	}
	return b.ring.ComputeAllActiveAndLegacy(ScopeUserEmail, email, sharedcrypto.NormalizeEmail)
}

// ComputeEmailChange computes the active 48-byte HMAC-SHA-384 blind index for
// user_admin.email_change_tokens.new_email_bidx using its own column-isolated
// HKDF-SHA-384 subkey (ADR-0024, ADR-0025).
func (b *BlindIndexer) ComputeEmailChange(newEmail string) (sharedcrypto.BlindIndexResult, error) {
	if err := b.ensureReady(); err != nil {
		return sharedcrypto.BlindIndexResult{}, err
	}
	if sharedcrypto.NormalizeValue(newEmail, sharedcrypto.NormalizeEmail) == "" {
		return sharedcrypto.BlindIndexResult{}, fmt.Errorf("%w: new email must not be empty", domain.ErrInvalidArgument)
	}
	return b.ring.Compute(ScopeEmailChangeNewEmail, newEmail, sharedcrypto.NormalizeEmail)
}

// LookupEmailChangeCandidates returns candidate 48-byte HMAC-SHA-384 blind
// indexes across active and legacy key versions for
// user_admin.email_change_tokens.new_email_bidx.
func (b *BlindIndexer) LookupEmailChangeCandidates(newEmail string) ([]sharedcrypto.BlindIndexResult, error) {
	if err := b.ensureReady(); err != nil {
		return nil, err
	}
	if sharedcrypto.NormalizeValue(newEmail, sharedcrypto.NormalizeEmail) == "" {
		return nil, fmt.Errorf("%w: new email must not be empty", domain.ErrInvalidArgument)
	}
	return b.ring.ComputeAllActiveAndLegacy(ScopeEmailChangeNewEmail, newEmail, sharedcrypto.NormalizeEmail)
}

// HashUserAgent computes a keyed 48-byte HMAC-SHA-384 fingerprint of a client
// User-Agent header for storage in user_admin.sessions.user_agent_hash
// (ADR-0024).
func (b *BlindIndexer) HashUserAgent(userAgent string) ([sharedcrypto.BlindIndexSize]byte, error) {
	var zero [sharedcrypto.BlindIndexSize]byte
	if err := b.ensureReady(); err != nil {
		return zero, err
	}
	res, err := b.ring.Compute(ScopeSessionUserAgent, strings.TrimSpace(userAgent), sharedcrypto.NormalizeNone)
	if err != nil {
		return zero, fmt.Errorf("compute session user_agent_hash: %w", err)
	}
	return res.Digest, nil
}

// Rotate activates a new blind-index master key version and demotes the prior
// active key to DECRYPT_ONLY for zero-downtime bidx_key_version rotation.
func (b *BlindIndexer) Rotate(newActive sharedcrypto.BlindIndexKeyEntry) error {
	if err := b.ensureReady(); err != nil {
		return err
	}
	return b.ring.Rotate(newActive)
}

// ActiveVersion reports the currently active bidx_key_version.
func (b *BlindIndexer) ActiveVersion() (uint16, bool) {
	if b == nil || b.ring == nil {
		return 0, false
	}
	return b.ring.ActiveVersion()
}

// Ring returns the underlying [sharedcrypto.BlindIndexRing] for sibling
// engines such as [RecoveryCodeEngine] that share user-admin's blind-index key
// ring with distinct domain separation scopes.
func (b *BlindIndexer) Ring() *sharedcrypto.BlindIndexRing {
	if b == nil {
		return nil
	}
	return b.ring
}

// Zeroize wipes every in-memory blind-index master key during graceful shutdown.
func (b *BlindIndexer) Zeroize() {
	if b == nil || b.ring == nil {
		return
	}
	b.ring.Zeroize()
}

// String implements [fmt.Stringer] and unconditionally redacts master keys.
func (b *BlindIndexer) String() string {
	if b == nil || b.ring == nil {
		return "BlindIndexer{<nil>}"
	}
	ver, hasActive := b.ring.ActiveVersion()
	return fmt.Sprintf("BlindIndexer{active_version=%d has_active=%v keys=%s}", ver, hasActive, redactedPlaceholder)
}

// GoString implements [fmt.GoStringer] and unconditionally redacts master keys.
func (b *BlindIndexer) GoString() string {
	return b.String()
}

// LogValue implements [slog.LogValuer] and emits only non-secret key version metadata.
func (b *BlindIndexer) LogValue() slog.Value {
	if b == nil || b.ring == nil {
		return slog.StringValue("BlindIndexer{<nil>}")
	}
	ver, hasActive := b.ring.ActiveVersion()
	return slog.GroupValue(
		slog.Uint64("active_version", uint64(ver)),
		slog.Bool("has_active", hasActive),
		slog.String("keys", redactedPlaceholder),
	)
}

func (b *BlindIndexer) ensureReady() error {
	if b == nil || b.ring == nil {
		return fmt.Errorf("%w: blind indexer is not initialized", domain.ErrFailedPrecondition)
	}
	return nil
}

// GenerateErasedEmailBlindIndex generates 48 cryptographically random bytes
// from crypto/rand to replace user_admin.users.email_bidx during irreversible
// GDPR Art. 17 account erasure, immediately releasing the erased email address
// while preserving UNIQUE and octet_length(email_bidx) = 48 constraints
// (ADR-0025 §3.1).
func GenerateErasedEmailBlindIndex() ([sharedcrypto.BlindIndexSize]byte, error) {
	var out [sharedcrypto.BlindIndexSize]byte
	if _, err := rand.Read(out[:]); err != nil {
		return out, fmt.Errorf("generate 48-byte erased email_bidx replacement: %w", err)
	}
	return out, nil
}
