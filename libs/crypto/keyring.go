// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
)

// KeyStatus represents the lifecycle state of a versioned key in a [KeyRing] or
// [BlindIndexRing], matching PostgreSQL <schema>.encryption_keys.status
// (ADR-0024 §6).
type KeyStatus string

const (
	// KeyStatusActive marks the single key version used for all new encryption
	// or blind-index writes as well as decryption/lookup reads.
	KeyStatusActive KeyStatus = "ACTIVE"

	// KeyStatusDecryptOnly marks a superseded key version retained strictly for
	// decrypting existing ciphertexts or matching legacy blind indexes during
	// zero-downtime key rotation and immutable ledger reads.
	KeyStatusDecryptOnly KeyStatus = "DECRYPT_ONLY"

	// KeyStatusRetired marks a decommissioned key version that may no longer be
	// used for encryption, decryption, or blind-index computation.
	KeyStatusRetired KeyStatus = "RETIRED"
)

// Valid reports whether s is a recognized key lifecycle status.
func (s KeyStatus) Valid() bool {
	return s == KeyStatusActive || s == KeyStatusDecryptOnly || s == KeyStatusRetired
}

// ParseKeyStatus parses a canonical key lifecycle status ("ACTIVE",
// "DECRYPT_ONLY", or "RETIRED", case-insensitive).
func ParseKeyStatus(raw string) (KeyStatus, error) {
	status := KeyStatus(strings.ToUpper(strings.TrimSpace(raw)))
	if !status.Valid() {
		return "", fmt.Errorf("unknown key status %q: %w", raw, ErrInvalidKeyRing)
	}
	return status, nil
}

// GenerateDEK generates a cryptographically random 256-bit ([DEKSize] bytes)
// symmetric Data Encryption Key using crypto/rand.
func GenerateDEK() ([]byte, error) {
	dek := make([]byte, DEKSize)
	if _, err := rand.Read(dek); err != nil {
		return nil, fmt.Errorf("generate 256-bit dek: %w", err)
	}
	return dek, nil
}

// KeyEntry describes a single versioned DEK entry stored in a [KeyRing].
//
// Formatting or logging a [KeyEntry] unconditionally redacts the raw DEK bytes
// so secret material is never leaked to stdout, errors, or structured logs.
type KeyEntry struct {
	// Version is the 1-based monotonic key version matching
	// <schema>.encryption_keys.key_version.
	Version uint16

	// Algorithm is the AEAD algorithm bound to this key version.
	Algorithm Algorithm

	// Status is the lifecycle state of this key version.
	Status KeyStatus

	// DEK is the raw 32-byte (256-bit) symmetric key. It is required for
	// [KeyStatusActive] and [KeyStatusDecryptOnly] entries and may be empty for
	// [KeyStatusRetired] entries.
	DEK []byte
}

// String implements [fmt.Stringer] and redacts DEK bytes.
func (e KeyEntry) String() string {
	return fmt.Sprintf("KeyEntry{version=%d alg=%s status=%s dek=[REDACTED]}", e.Version, e.Algorithm, e.Status)
}

// GoString implements [fmt.GoStringer] and redacts DEK bytes.
func (e KeyEntry) GoString() string {
	return e.String()
}

// LogValue implements [slog.LogValuer] and emits only non-secret key metadata.
func (e KeyEntry) LogValue() slog.Value {
	return slog.GroupValue(
		slog.Uint64("version", uint64(e.Version)),
		slog.String("algorithm", e.Algorithm.String()),
		slog.String("status", string(e.Status)),
		slog.String("dek", "[REDACTED]"),
	)
}

type ringEntry struct {
	version uint16
	alg     Algorithm
	status  KeyStatus
	dek     []byte
}

// KeyRing manages a schema's multi-version DEK ring ([KeyStatusActive],
// [KeyStatusDecryptOnly], [KeyStatusRetired]) and provides concurrency-safe
// ppenc1 AEAD [KeyRing.Seal] and [KeyRing.Open] operations with zero-downtime
// key rotation (ADR-0024 §3 & §6).
//
// Construct a KeyRing with [NewKeyRing]. All methods on KeyRing are safe for
// concurrent use by multiple goroutines.
type KeyRing struct {
	mu            sync.RWMutex
	entries       map[uint16]*ringEntry
	activeVersion uint16
	hasActive     bool
}

// NewKeyRing constructs and validates a [KeyRing] from one or more [KeyEntry]
// definitions.
//
// Validation enforces:
//   - at least one entry is provided,
//   - every entry has Version >= 1, a valid [Algorithm], and a valid [KeyStatus],
//   - key versions are unique,
//   - at most one entry has [KeyStatusActive] (matching PostgreSQL partial
//     UNIQUE (status) WHERE status = 'ACTIVE'), and
//   - every [KeyStatusActive] and [KeyStatusDecryptOnly] entry carries an exact
//     32-byte ([DEKSize]) DEK.
//
// Key bytes are copied defensively so mutating caller slices cannot alter ring
// state.
func NewKeyRing(entries ...KeyEntry) (*KeyRing, error) {
	if len(entries) == 0 {
		return nil, fmt.Errorf("key ring requires at least one entry: %w", ErrInvalidKeyRing)
	}

	ring := &KeyRing{
		entries: make(map[uint16]*ringEntry, len(entries)),
	}

	for _, entry := range entries {
		if err := validateKeyEntry(entry); err != nil {
			ring.Zeroize()
			return nil, err
		}
		if _, dup := ring.entries[entry.Version]; dup {
			ring.Zeroize()
			return nil, fmt.Errorf("duplicate key version %d: %w", entry.Version, ErrInvalidKeyRing)
		}
		if entry.Status == KeyStatusActive {
			if ring.hasActive {
				ring.Zeroize()
				return nil, fmt.Errorf("multiple active keys (%d and %d): %w", ring.activeVersion, entry.Version, ErrInvalidKeyRing)
			}
			ring.activeVersion = entry.Version
			ring.hasActive = true
		}

		var dekCopy []byte
		if entry.Status != KeyStatusRetired {
			dekCopy = make([]byte, DEKSize)
			copy(dekCopy, entry.DEK)
		}
		ring.entries[entry.Version] = &ringEntry{
			version: entry.Version,
			alg:     entry.Algorithm,
			status:  entry.Status,
			dek:     dekCopy,
		}
	}

	return ring, nil
}

func validateKeyEntry(entry KeyEntry) error {
	if entry.Version == 0 {
		return fmt.Errorf("key version must be >= 1: %w", ErrInvalidKeyRing)
	}
	if !entry.Algorithm.Valid() {
		return fmt.Errorf("key version %d has unsupported algorithm 0x%02x: %w", entry.Version, uint8(entry.Algorithm), ErrInvalidAlgorithm)
	}
	if !entry.Status.Valid() {
		return fmt.Errorf("key version %d has invalid status %q: %w", entry.Version, entry.Status, ErrInvalidKeyRing)
	}
	if entry.Status != KeyStatusRetired && len(entry.DEK) != DEKSize {
		return fmt.Errorf("key version %d dek length %d must equal %d: %w", entry.Version, len(entry.DEK), DEKSize, ErrInvalidKey)
	}
	return nil
}

// Seal encrypts plaintext into a self-describing ppenc1 binary ciphertext
// envelope using the ring's current [KeyStatusActive] DEK, a purpose-separated
// HKDF-SHA-384 subkey, a fresh CSPRNG nonce, and canonical structured [AAD]
// binding (ADR-0024 §3.2).
//
// Seal returns [ErrNoActiveKey] if no key in the ring is currently active, or
// [ErrInvalidAAD] if aad fails validation.
func (r *KeyRing) Seal(ctx context.Context, aad AAD, plaintext []byte) ([]byte, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("seal canceled: %w", err)
		}
	}
	if err := aad.Validate(); err != nil {
		return nil, err
	}

	r.mu.RLock()
	if !r.hasActive {
		r.mu.RUnlock()
		return nil, ErrNoActiveKey
	}
	entry := r.entries[r.activeVersion]
	if entry == nil || entry.status != KeyStatusActive {
		r.mu.RUnlock()
		return nil, ErrNoActiveKey
	}
	version := entry.version
	alg := entry.alg
	dek := make([]byte, len(entry.dek))
	copy(dek, entry.dek)
	r.mu.RUnlock()
	defer ZeroBytes(dek)

	canonicalAAD, err := aad.Format(version)
	if err != nil {
		return nil, err
	}

	subkey, err := DeriveEncryptionSubkey(dek, version, aad)
	if err != nil {
		return nil, err
	}
	defer ZeroBytes(subkey)

	return sealEnvelope(alg, version, subkey, canonicalAAD, plaintext)
}

// Open verifies and decrypts a ppenc1 binary ciphertext envelope against aad.
//
// Open reads the embedded key_version from the ppenc1 header and accepts both
// [KeyStatusActive] and [KeyStatusDecryptOnly] keys to support zero-downtime
// key rotation and immutable ledger reads. It returns:
//   - [ErrInvalidEnvelope] when ciphertext is malformed or truncated,
//   - [ErrKeyNotFound] when key_version is absent from the ring,
//   - [ErrKeyRetired] when key_version has status [KeyStatusRetired], and
//   - [ErrCiphertextTampered] when authentication fails or aad does not match
//     the row, column, table, schema, sub-scope, or JSON pointer bound during
//     sealing.
func (r *KeyRing) Open(ctx context.Context, aad AAD, ciphertext []byte) ([]byte, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("open canceled: %w", err)
		}
	}
	if err := aad.Validate(); err != nil {
		return nil, err
	}

	hdr, err := InspectEnvelope(ciphertext)
	if err != nil {
		return nil, err
	}

	r.mu.RLock()
	entry, ok := r.entries[hdr.KeyVersion]
	if !ok {
		r.mu.RUnlock()
		return nil, fmt.Errorf("key version %d: %w", hdr.KeyVersion, ErrKeyNotFound)
	}
	if entry.status == KeyStatusRetired {
		r.mu.RUnlock()
		return nil, fmt.Errorf("key version %d: %w", hdr.KeyVersion, ErrKeyRetired)
	}
	expectedAlg := entry.alg
	dek := make([]byte, len(entry.dek))
	copy(dek, entry.dek)
	r.mu.RUnlock()
	defer ZeroBytes(dek)

	if hdr.Algorithm != expectedAlg {
		return nil, fmt.Errorf("envelope algorithm %s does not match key version %d (%s): %w", hdr.Algorithm, hdr.KeyVersion, expectedAlg, ErrCiphertextTampered)
	}

	canonicalAAD, err := aad.Format(hdr.KeyVersion)
	if err != nil {
		return nil, err
	}

	subkey, err := DeriveEncryptionSubkey(dek, hdr.KeyVersion, aad)
	if err != nil {
		return nil, err
	}
	defer ZeroBytes(subkey)

	return openEnvelope(hdr, subkey, canonicalAAD, ciphertext)
}

// Rotate atomically activates newActive and demotes the previously active key
// (if any) to [KeyStatusDecryptOnly] so existing ciphertexts remain readable
// while all subsequent writes use the new key version (ADR-0024 §6).
//
// The newActive entry must have Status == [KeyStatusActive] and a Version that
// does not already exist in the ring.
func (r *KeyRing) Rotate(newActive KeyEntry) error {
	if newActive.Status != KeyStatusActive {
		return fmt.Errorf("rotate requires status %s, got %q: %w", KeyStatusActive, newActive.Status, ErrInvalidKeyRing)
	}
	if err := validateKeyEntry(newActive); err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.entries[newActive.Version]; exists {
		return fmt.Errorf("key version %d already exists: %w", newActive.Version, ErrInvalidKeyRing)
	}
	if r.hasActive {
		if prev := r.entries[r.activeVersion]; prev != nil {
			prev.status = KeyStatusDecryptOnly
		}
	}

	dekCopy := make([]byte, DEKSize)
	copy(dekCopy, newActive.DEK)
	r.entries[newActive.Version] = &ringEntry{
		version: newActive.Version,
		alg:     newActive.Algorithm,
		status:  KeyStatusActive,
		dek:     dekCopy,
	}
	r.activeVersion = newActive.Version
	r.hasActive = true
	return nil
}

// Retire transitions a [KeyStatusDecryptOnly] key version to [KeyStatusRetired]
// and immediately zeroes its in-memory DEK bytes.
//
// Retiring the currently active key is rejected with [ErrInvalidKeyRing]; call
// [KeyRing.Rotate] first.
func (r *KeyRing) Retire(version uint16) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, ok := r.entries[version]
	if !ok {
		return fmt.Errorf("key version %d: %w", version, ErrKeyNotFound)
	}
	if entry.status == KeyStatusActive {
		return fmt.Errorf("cannot retire active key version %d without rotating first: %w", version, ErrInvalidKeyRing)
	}
	ZeroBytes(entry.dek)
	entry.dek = nil
	entry.status = KeyStatusRetired
	return nil
}

// ActiveVersion reports the currently active key version and whether an active
// key exists in the ring.
func (r *KeyRing) ActiveVersion() (uint16, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.activeVersion, r.hasActive
}

// Versions returns all registered key versions in ascending numerical order.
func (r *KeyRing) Versions() []uint16 {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]uint16, 0, len(r.entries))
	for v := range r.entries {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// NeedsReencryption inspects the ppenc1 header of ciphertext and reports
// whether it was encrypted under a key version other than the ring's current
// [KeyStatusActive] key.
func (r *KeyRing) NeedsReencryption(ciphertext []byte) (bool, error) {
	hdr, err := InspectEnvelope(ciphertext)
	if err != nil {
		return false, err
	}

	r.mu.RLock()
	activeVer := r.activeVersion
	hasActive := r.hasActive
	r.mu.RUnlock()

	if !hasActive {
		return false, ErrNoActiveKey
	}
	return hdr.KeyVersion != activeVer, nil
}

// Zeroize wipes every in-memory DEK in the ring and marks all entries retired.
// Call Zeroize during graceful shutdown once no further cryptographic work is
// in flight.
func (r *KeyRing) Zeroize() {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, entry := range r.entries {
		ZeroBytes(entry.dek)
		entry.dek = nil
		entry.status = KeyStatusRetired
	}
	r.activeVersion = 0
	r.hasActive = false
}
