// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha512"
	"crypto/subtle"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const (
	// BlindIndexSize is the fixed output byte length (48 bytes / 384 bits) of
	// HMAC-SHA-384 blind indexes and keyed subject digests (ADR-0024 §1 & §3.2).
	BlindIndexSize = sha512.Size384

	// BlindIndexKeySize is the minimum master key length in bytes (48 bytes /
	// 384 bits) required for blind-index master keys and HMAC-SHA-384 peppers
	// (ADR-0024 §1).
	BlindIndexKeySize = 48
)

// NormalizeMode selects canonical input normalization performed before
// computing a deterministic [BlindIndex].
type NormalizeMode uint8

const (
	// NormalizeNone hashes the exact UTF-8 byte sequence without transformation.
	NormalizeNone NormalizeMode = iota

	// NormalizeEmail applies Unicode NFC normalization, trims surrounding
	// whitespace, and converts to lowercase for canonical exact-match email
	// blind indexes (user_admin.users.email_bidx).
	NormalizeEmail

	// NormalizeText applies Unicode NFC normalization, trims surrounding
	// whitespace, collapses internal Unicode whitespace runs to a single ASCII
	// space, and converts to lowercase for canonical unique names
	// (gamification.gm_campaign_presets.name_bidx).
	NormalizeText
)

// String returns a human-readable identifier for m.
func (m NormalizeMode) String() string {
	switch m {
	case NormalizeNone:
		return "NONE"
	case NormalizeEmail:
		return "EMAIL"
	case NormalizeText:
		return "TEXT"
	default:
		return fmt.Sprintf("UNKNOWN_NORMALIZE_MODE(%d)", uint8(m))
	}
}

// Valid reports whether m is a supported normalization mode.
func (m NormalizeMode) Valid() bool {
	return m == NormalizeNone || m == NormalizeEmail || m == NormalizeText
}

// NormalizeValue transforms plaintext into its canonical representation
// according to mode prior to blind-index computation.
func NormalizeValue(plaintext string, mode NormalizeMode) string {
	switch mode {
	case NormalizeNone:
		return plaintext
	case NormalizeEmail:
		return strings.ToLower(strings.TrimSpace(norm.NFC.String(plaintext)))
	case NormalizeText:
		nfc := strings.TrimSpace(norm.NFC.String(plaintext))
		if nfc == "" {
			return ""
		}
		var b strings.Builder
		b.Grow(len(nfc))
		inSpace := false
		for _, r := range nfc {
			if unicode.IsSpace(r) {
				if !inSpace {
					b.WriteByte(' ')
					inSpace = true
				}
				continue
			}
			inSpace = false
			b.WriteRune(r)
		}
		return strings.ToLower(b.String())
	default:
		return plaintext
	}
}

// BlindIndexScope identifies the PostgreSQL schema, table, and column whose
// HKDF-SHA-384 blind-index subkey is derived for exact-match indexing
// (ADR-0024 §3.1).
type BlindIndexScope struct {
	// Schema is the owning PostgreSQL schema name (for example "user_admin").
	Schema string

	// Table is the table name (for example "users").
	Table string

	// Column is the logical or blind-index column name (for example "email").
	Column string
}

// Validate checks that Schema, Table, and Column are valid non-empty
// identifiers free of delimiter characters.
func (s BlindIndexScope) Validate() error {
	if err := validateSchemaIdent(s.Schema); err != nil {
		return fmt.Errorf("invalid blind-index schema: %w", err)
	}
	if err := validateSimpleIdent("table", s.Table); err != nil {
		return err
	}
	if err := validateSimpleIdent("column", s.Column); err != nil {
		return err
	}
	return nil
}

// BlindIndexResult pairs a 48-byte HMAC-SHA-384 blind-index digest with the
// bidx_key_version that produced it.
type BlindIndexResult struct {
	// Digest is the deterministic 48-byte HMAC-SHA-384 blind index.
	Digest [BlindIndexSize]byte

	// KeyVersion is the 1-based bidx_key_version persisted alongside the digest.
	KeyVersion uint16
}

// Bytes returns a fresh byte-slice copy of r.Digest suitable for SQL BYTEA
// parameters.
func (r BlindIndexResult) Bytes() []byte {
	out := make([]byte, BlindIndexSize)
	copy(out, r.Digest[:])
	return out
}

// GenerateBlindIndexKey generates a cryptographically random 384-bit
// ([BlindIndexKeySize] = 48 bytes) master key for blind indexing or keyed
// HMAC-SHA-384 subject de-identification.
func GenerateBlindIndexKey() ([]byte, error) {
	key := make([]byte, BlindIndexKeySize)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate 384-bit blind-index key: %w", err)
	}
	return key, nil
}

// BlindIndex computes a deterministic 48-byte HMAC-SHA-384 blind index over
// plaintext normalized with mode using an HKDF-SHA-384 column subkey derived
// from masterKey and keyVersion (ADR-0024 §3.1 & §3.2).
//
// The masterKey must contain at least [BlindIndexKeySize] (48) bytes and must
// be cryptographically independent from the schema's AEAD encryption DEK.
func BlindIndex(masterKey []byte, keyVersion uint16, scope BlindIndexScope, plaintext string, mode NormalizeMode) ([BlindIndexSize]byte, error) {
	var zero [BlindIndexSize]byte
	if !mode.Valid() {
		return zero, fmt.Errorf("unsupported normalize mode %d: %w", uint8(mode), ErrInvalidAAD)
	}
	subkey, err := DeriveBlindIndexSubkey(masterKey, keyVersion, scope)
	if err != nil {
		return zero, err
	}
	defer ZeroBytes(subkey)

	canonical := NormalizeValue(plaintext, mode)
	return HMACSHA384(subkey, []byte(canonical))
}

// HMACSHA384 computes a 48-byte keyed HMAC-SHA-384 digest over data.
//
// The key must be non-empty; for long-lived peppers and blind-index keys prefer
// at least [BlindIndexKeySize] (48) bytes.
func HMACSHA384(key, data []byte) ([BlindIndexSize]byte, error) {
	var out [BlindIndexSize]byte
	if len(key) == 0 {
		return out, fmt.Errorf("hmac-sha384 key must not be empty: %w", ErrInvalidKey)
	}
	mac := hmac.New(sha512.New384, key)
	if _, err := mac.Write(data); err != nil {
		return out, fmt.Errorf("write hmac-sha384: %w", err)
	}
	sum := mac.Sum(nil)
	copy(out[:], sum)
	return out, nil
}

// EqualDigest reports whether a and b have identical lengths and identical
// content in constant time.
func EqualDigest(a, b []byte) bool {
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare(a, b) == 1
}

// BlindIndexKeyEntry describes a single versioned blind-index master key in a
// [BlindIndexRing].
//
// Formatting or logging a [BlindIndexKeyEntry] unconditionally redacts the key
// material.
type BlindIndexKeyEntry struct {
	// Version is the 1-based monotonic bidx_key_version.
	Version uint16

	// Status is the lifecycle state ([KeyStatusActive], [KeyStatusDecryptOnly]
	// for lookup-only during rotation, or [KeyStatusRetired]).
	Status KeyStatus

	// Key is the raw blind-index master key (>= 48 bytes for non-retired keys).
	Key []byte
}

// String implements [fmt.Stringer] and redacts Key bytes.
func (e BlindIndexKeyEntry) String() string {
	return fmt.Sprintf("BlindIndexKeyEntry{version=%d status=%s key=[REDACTED]}", e.Version, e.Status)
}

// GoString implements [fmt.GoStringer] and redacts Key bytes.
func (e BlindIndexKeyEntry) GoString() string {
	return e.String()
}

// LogValue implements [slog.LogValuer] and emits only non-secret key metadata.
func (e BlindIndexKeyEntry) LogValue() slog.Value {
	return slog.GroupValue(
		slog.Uint64("version", uint64(e.Version)),
		slog.String("status", string(e.Status)),
		slog.String("key", "[REDACTED]"),
	)
}

type bidxRingEntry struct {
	version uint16
	status  KeyStatus
	key     []byte
}

// BlindIndexRing manages versioned blind-index master keys supporting
// zero-downtime bidx_key_version rotation across active and legacy lookup keys
// (ADR-0024 §3.2).
//
// All methods on BlindIndexRing are safe for concurrent use by multiple
// goroutines.
type BlindIndexRing struct {
	mu            sync.RWMutex
	entries       map[uint16]*bidxRingEntry
	activeVersion uint16
	hasActive     bool
}

// NewBlindIndexRing constructs and validates a [BlindIndexRing] from one or
// more [BlindIndexKeyEntry] items.
func NewBlindIndexRing(entries ...BlindIndexKeyEntry) (*BlindIndexRing, error) {
	if len(entries) == 0 {
		return nil, fmt.Errorf("blind-index ring requires at least one entry: %w", ErrInvalidKeyRing)
	}

	ring := &BlindIndexRing{
		entries: make(map[uint16]*bidxRingEntry, len(entries)),
	}

	for _, entry := range entries {
		if err := validateBlindIndexEntry(entry); err != nil {
			ring.Zeroize()
			return nil, err
		}
		if _, dup := ring.entries[entry.Version]; dup {
			ring.Zeroize()
			return nil, fmt.Errorf("duplicate blind-index key version %d: %w", entry.Version, ErrInvalidKeyRing)
		}
		if entry.Status == KeyStatusActive {
			if ring.hasActive {
				ring.Zeroize()
				return nil, fmt.Errorf("multiple active blind-index keys (%d and %d): %w", ring.activeVersion, entry.Version, ErrInvalidKeyRing)
			}
			ring.activeVersion = entry.Version
			ring.hasActive = true
		}

		var keyCopy []byte
		if entry.Status != KeyStatusRetired {
			keyCopy = make([]byte, len(entry.Key))
			copy(keyCopy, entry.Key)
		}
		ring.entries[entry.Version] = &bidxRingEntry{
			version: entry.Version,
			status:  entry.Status,
			key:     keyCopy,
		}
	}

	return ring, nil
}

func validateBlindIndexEntry(entry BlindIndexKeyEntry) error {
	if entry.Version == 0 {
		return fmt.Errorf("blind-index key version must be >= 1: %w", ErrInvalidKeyRing)
	}
	if !entry.Status.Valid() {
		return fmt.Errorf("blind-index key version %d has invalid status %q: %w", entry.Version, entry.Status, ErrInvalidKeyRing)
	}
	if entry.Status != KeyStatusRetired && len(entry.Key) < BlindIndexKeySize {
		return fmt.Errorf("blind-index key version %d length %d below minimum %d: %w", entry.Version, len(entry.Key), BlindIndexKeySize, ErrInvalidKey)
	}
	return nil
}

// Compute computes the 48-byte HMAC-SHA-384 blind index for plaintext using the
// ring's current [KeyStatusActive] blind-index key.
func (r *BlindIndexRing) Compute(scope BlindIndexScope, plaintext string, mode NormalizeMode) (BlindIndexResult, error) {
	r.mu.RLock()
	if !r.hasActive {
		r.mu.RUnlock()
		return BlindIndexResult{}, ErrNoActiveKey
	}
	entry := r.entries[r.activeVersion]
	if entry == nil || entry.status != KeyStatusActive {
		r.mu.RUnlock()
		return BlindIndexResult{}, ErrNoActiveKey
	}
	version := entry.version
	keyCopy := make([]byte, len(entry.key))
	copy(keyCopy, entry.key)
	r.mu.RUnlock()
	defer ZeroBytes(keyCopy)

	digest, err := BlindIndex(keyCopy, version, scope, plaintext, mode)
	if err != nil {
		return BlindIndexResult{}, err
	}
	return BlindIndexResult{Digest: digest, KeyVersion: version}, nil
}

// ComputeWithVersion computes the 48-byte HMAC-SHA-384 blind index using the
// explicitly requested non-retired key version.
func (r *BlindIndexRing) ComputeWithVersion(version uint16, scope BlindIndexScope, plaintext string, mode NormalizeMode) (BlindIndexResult, error) {
	r.mu.RLock()
	entry, ok := r.entries[version]
	if !ok {
		r.mu.RUnlock()
		return BlindIndexResult{}, fmt.Errorf("blind-index key version %d: %w", version, ErrKeyNotFound)
	}
	if entry.status == KeyStatusRetired {
		r.mu.RUnlock()
		return BlindIndexResult{}, fmt.Errorf("blind-index key version %d: %w", version, ErrKeyRetired)
	}
	keyCopy := make([]byte, len(entry.key))
	copy(keyCopy, entry.key)
	r.mu.RUnlock()
	defer ZeroBytes(keyCopy)

	digest, err := BlindIndex(keyCopy, version, scope, plaintext, mode)
	if err != nil {
		return BlindIndexResult{}, err
	}
	return BlindIndexResult{Digest: digest, KeyVersion: version}, nil
}

// ComputeAllActiveAndLegacy computes candidate blind-index digests across the
// active key and every [KeyStatusDecryptOnly] key in descending version order
// (active version first) so SQL lookups seamlessly match rows both before and
// after a bidx_key_version rotation.
func (r *BlindIndexRing) ComputeAllActiveAndLegacy(scope BlindIndexScope, plaintext string, mode NormalizeMode) ([]BlindIndexResult, error) {
	type snapshot struct {
		version uint16
		active  bool
		key     []byte
	}

	r.mu.RLock()
	snaps := make([]snapshot, 0, len(r.entries))
	for _, entry := range r.entries {
		if entry.status == KeyStatusRetired {
			continue
		}
		keyCopy := make([]byte, len(entry.key))
		copy(keyCopy, entry.key)
		snaps = append(snaps, snapshot{
			version: entry.version,
			active:  entry.status == KeyStatusActive,
			key:     keyCopy,
		})
	}
	r.mu.RUnlock()

	defer func() {
		for i := range snaps {
			ZeroBytes(snaps[i].key)
		}
	}()

	if len(snaps) == 0 {
		return nil, ErrNoActiveKey
	}

	sort.Slice(snaps, func(i, j int) bool {
		if snaps[i].active != snaps[j].active {
			return snaps[i].active
		}
		return snaps[i].version > snaps[j].version
	})

	results := make([]BlindIndexResult, 0, len(snaps))
	for _, snap := range snaps {
		digest, err := BlindIndex(snap.key, snap.version, scope, plaintext, mode)
		if err != nil {
			return nil, err
		}
		results = append(results, BlindIndexResult{
			Digest:     digest,
			KeyVersion: snap.version,
		})
	}
	return results, nil
}

// Rotate atomically activates newActive and demotes the previous active key to
// [KeyStatusDecryptOnly] for zero-downtime blind-index rotation.
func (r *BlindIndexRing) Rotate(newActive BlindIndexKeyEntry) error {
	if newActive.Status != KeyStatusActive {
		return fmt.Errorf("rotate requires status %s, got %q: %w", KeyStatusActive, newActive.Status, ErrInvalidKeyRing)
	}
	if err := validateBlindIndexEntry(newActive); err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.entries[newActive.Version]; exists {
		return fmt.Errorf("blind-index key version %d already exists: %w", newActive.Version, ErrInvalidKeyRing)
	}
	if r.hasActive {
		if prev := r.entries[r.activeVersion]; prev != nil {
			prev.status = KeyStatusDecryptOnly
		}
	}

	keyCopy := make([]byte, len(newActive.Key))
	copy(keyCopy, newActive.Key)
	r.entries[newActive.Version] = &bidxRingEntry{
		version: newActive.Version,
		status:  KeyStatusActive,
		key:     keyCopy,
	}
	r.activeVersion = newActive.Version
	r.hasActive = true
	return nil
}

// Retire transitions a [KeyStatusDecryptOnly] blind-index key version to
// [KeyStatusRetired] and zeroes its in-memory key bytes.
func (r *BlindIndexRing) Retire(version uint16) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, ok := r.entries[version]
	if !ok {
		return fmt.Errorf("blind-index key version %d: %w", version, ErrKeyNotFound)
	}
	if entry.status == KeyStatusActive {
		return fmt.Errorf("cannot retire active blind-index key version %d without rotating first: %w", version, ErrInvalidKeyRing)
	}
	ZeroBytes(entry.key)
	entry.key = nil
	entry.status = KeyStatusRetired
	return nil
}

// ActiveVersion reports the currently active bidx_key_version and whether an
// active key exists.
func (r *BlindIndexRing) ActiveVersion() (uint16, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.activeVersion, r.hasActive
}

// Zeroize wipes every in-memory blind-index key in the ring and marks all
// entries retired.
func (r *BlindIndexRing) Zeroize() {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, entry := range r.entries {
		ZeroBytes(entry.key)
		entry.key = nil
		entry.status = KeyStatusRetired
	}
	r.activeVersion = 0
	r.hasActive = false
}
