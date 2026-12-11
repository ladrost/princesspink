// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"

	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

const (
	usersTableName          = "users"
	passwordHashColumnName  = "password_hash_enc"
	phcArgon2idIdentifier   = "argon2id"
	tombstonePasswordPrefix = "DELETED_TOMBSTONE:"
	tombstoneRandomBytes    = 32

	// Upper safety bounds enforced when parsing untrusted stored PHC hashes to
	// prevent memory-exhaustion DoS from corrupted rows.
	maxParsedArgon2MemoryKiB   uint32 = 1024 * 1024 // 1 GiB
	maxParsedArgon2Time        uint32 = 64
	maxParsedArgon2Parallelism uint8  = 64
	minParsedArgon2MemoryKiB   uint32 = 8
	minParsedArgon2SaltBytes          = 8
	maxParsedArgon2SaltBytes          = 64
	minParsedArgon2KeyBytes           = 16
	maxParsedArgon2KeyBytes           = 128

	// MaxPasswordBytes bounds candidate password byte length to prevent
	// multi-megabyte allocation DoS while still supporting long passphrases
	// well beyond bcrypt's 72-byte truncation limit (ADR-0010).
	MaxPasswordBytes = 4096
)

// PHCParams represents the decoded parameters, salt, and derived key extracted
// from an encoded Argon2id PHC string
// ($argon2id$v=19$m=<kib>,t=<iter>,p=<threads>$<salt>$<hash>).
//
// Formatting or logging PHCParams unconditionally redacts Salt and Hash.
type PHCParams struct {
	// MemoryKiB is the Argon2id memory parameter in KiB.
	MemoryKiB uint32

	// Time is the Argon2id iteration count.
	Time uint32

	// Parallelism is the Argon2id degree of parallelism.
	Parallelism uint8

	// Salt is the raw CSPRNG salt bytes.
	Salt []byte

	// Hash is the raw derived key bytes.
	Hash []byte
}

// String implements [fmt.Stringer] and redacts Salt and Hash bytes.
func (p PHCParams) String() string {
	return fmt.Sprintf("PHCParams{m=%d t=%d p=%d salt=%s hash=%s}", p.MemoryKiB, p.Time, p.Parallelism, redactedPlaceholder, redactedPlaceholder)
}

// GoString implements [fmt.GoStringer] and redacts Salt and Hash bytes.
func (p PHCParams) GoString() string {
	return p.String()
}

// LogValue implements [slog.LogValuer] and emits only non-secret Argon2id cost metadata.
func (p PHCParams) LogValue() slog.Value {
	return slog.GroupValue(
		slog.Uint64("memory_kib", uint64(p.MemoryKiB)),
		slog.Uint64("time", uint64(p.Time)),
		slog.Uint64("parallelism", uint64(p.Parallelism)),
		slog.String("salt", redactedPlaceholder),
		slog.String("hash", redactedPlaceholder),
	)
}

// Zeroize overwrites transient Salt and Hash backing arrays in memory.
func (p PHCParams) Zeroize() {
	sharedcrypto.ZeroBytes(p.Salt)
	sharedcrypto.ZeroBytes(p.Hash)
}

// PasswordVerifyResult reports the outcome of verifying a candidate password
// against a sealed password_hash_enc column.
type PasswordVerifyResult struct {
	// Matched reports whether the candidate password matched in constant time.
	Matched bool

	// NeedsRehash reports whether a matched credential should be transparently
	// rehashed and re-sealed because either its Argon2id cost parameters differ
	// from the active OWASP configuration or its ppenc1 envelope was sealed
	// under a rotated schema DEK version (ADR-0010, ADR-0024).
	NeedsRehash bool
}

// PasswordHasher performs OWASP-compliant Argon2id password hashing wrapped in
// user-admin's schema DEK ppenc1 AEAD with user_id AAD binding, dummy-hash
// timing equalization, and a bounded in-process concurrency semaphore to
// prevent OOM under credential-stuffing bursts (ADR-0010, ADR-0024).
//
// All methods on PasswordHasher are safe for concurrent use by multiple
// goroutines. Formatting or logging PasswordHasher never exposes secret keys
// or dummy hash material.
type PasswordHasher struct {
	cfg        svccfg.Argon2Config
	schemaRing *sharedcrypto.KeyRing
	sem        chan struct{}
	dummySalt  []byte
	dummyKey   []byte
}

// NewPasswordHasher validates OWASP Argon2id minimums on cfg, allocates the
// bounded concurrency semaphore (capacity cfg.MaxConcurrent), and initializes
// random dummy-hash operands for constant-latency unknown-email login checks.
func NewPasswordHasher(cfg svccfg.Argon2Config, schemaRing *sharedcrypto.KeyRing) (*PasswordHasher, error) {
	if err := validateArgon2Config(cfg); err != nil {
		return nil, err
	}
	if schemaRing == nil {
		return nil, fmt.Errorf("%w: schema key ring must not be nil", domain.ErrInvalidArgument)
	}

	dummySalt := make([]byte, cfg.SaltLength)
	if _, err := rand.Read(dummySalt); err != nil {
		return nil, fmt.Errorf("generate dummy argon2id salt: %w", err)
	}
	dummyKey := make([]byte, cfg.KeyLength)
	if _, err := rand.Read(dummyKey); err != nil {
		sharedcrypto.ZeroBytes(dummySalt)
		return nil, fmt.Errorf("generate dummy argon2id key: %w", err)
	}

	return &PasswordHasher{
		cfg:        cfg,
		schemaRing: schemaRing,
		sem:        make(chan struct{}, cfg.MaxConcurrent),
		dummySalt:  dummySalt,
		dummyKey:   dummyKey,
	}, nil
}

// PasswordHashAAD returns the canonical ppenc1 ColumnAAD binding
// user_admin.users.password_hash_enc permanently to userID (ADR-0024).
func PasswordHashAAD(userID uuid.UserID) sharedcrypto.AAD {
	return sharedcrypto.ColumnAAD(SchemaName, usersTableName, passwordHashColumnName, userID.String())
}

// HashPassword derives an OWASP Argon2id PHC string for password under the
// concurrency semaphore and seals it into a ppenc1 AEAD ciphertext bound to
// userID for storage in user_admin.users.password_hash_enc (ADR-0010, ADR-0024).
func (h *PasswordHasher) HashPassword(ctx context.Context, userID uuid.UserID, password string) ([]byte, error) {
	if err := h.ensureReady(ctx); err != nil {
		return nil, err
	}
	if userID.IsNil() {
		return nil, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}

	phc, err := h.HashPHC(ctx, password)
	if err != nil {
		return nil, err
	}
	phcBytes := []byte(phc)
	defer sharedcrypto.ZeroBytes(phcBytes)

	sealed, err := h.schemaRing.Seal(ctx, PasswordHashAAD(userID), phcBytes)
	if err != nil {
		return nil, fmt.Errorf("seal password_hash_enc: %w", err)
	}
	return sealed, nil
}

// VerifyPassword opens sealedHash using userID's row-bound AAD, parses the
// embedded PHC Argon2id string, executes constant-time Argon2id verification
// under the bounded concurrency semaphore, and reports whether the password
// matched and whether transparent rehashing or DEK re-encryption is required.
//
// Transplanting a ciphertext from another user row fails immediately with
// [sharedcrypto.ErrCiphertextTampered].
func (h *PasswordHasher) VerifyPassword(
	ctx context.Context,
	userID uuid.UserID,
	password string,
	sealedHash []byte,
) (PasswordVerifyResult, error) {
	if err := h.ensureReady(ctx); err != nil {
		return PasswordVerifyResult{}, err
	}
	if userID.IsNil() {
		return PasswordVerifyResult{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	if err := validateCandidatePassword(password); err != nil {
		return PasswordVerifyResult{}, err
	}
	if len(sealedHash) == 0 {
		return PasswordVerifyResult{}, fmt.Errorf("%w: sealed password hash is empty", ErrInvalidPasswordHash)
	}

	plainPHC, err := h.schemaRing.Open(ctx, PasswordHashAAD(userID), sealedHash)
	if err != nil {
		return PasswordVerifyResult{}, fmt.Errorf("open password_hash_enc: %w", err)
	}
	defer sharedcrypto.ZeroBytes(plainPHC)

	matched, needsParamRehash, err := h.verifyPHCBytes(ctx, password, plainPHC)
	if err != nil {
		return PasswordVerifyResult{}, err
	}
	if !matched {
		return PasswordVerifyResult{Matched: false, NeedsRehash: false}, nil
	}

	needsDEKReencrypt, err := h.schemaRing.NeedsReencryption(sealedHash)
	if err != nil {
		return PasswordVerifyResult{}, fmt.Errorf("inspect password_hash_enc key version: %w", err)
	}
	return PasswordVerifyResult{
		Matched:     true,
		NeedsRehash: needsParamRehash || needsDEKReencrypt,
	}, nil
}

// VerifyDummy executes a full-cost Argon2id derivation under the bounded
// concurrency semaphore and compares the derived key against random dummy bytes
// in constant time so unknown email_bidx login lookups exhibit equivalent
// latency to existing accounts (anti-enumeration; ADR-0010).
func (h *PasswordHasher) VerifyDummy(ctx context.Context, candidatePassword string) error {
	if err := h.ensureReady(ctx); err != nil {
		return err
	}
	// Bound excessively large candidate inputs identically to real verification
	// without leaking errors on empty candidates during timing equalization.
	pw := candidatePassword
	if len(pw) > MaxPasswordBytes {
		pw = pw[:MaxPasswordBytes]
	}

	release, err := h.acquireSlot(ctx)
	if err != nil {
		return err
	}
	defer release()

	derived := argon2.IDKey([]byte(pw), h.dummySalt, h.cfg.Time, h.cfg.MemoryKiB, h.cfg.Parallelism, h.cfg.KeyLength)
	defer sharedcrypto.ZeroBytes(derived)

	_ = subtle.ConstantTimeCompare(derived, h.dummyKey)
	return nil
}

// SealTombstonePassword produces an unmatchable CSPRNG password_hash_enc
// ciphertext bound to userID for irreversible GDPR Art. 17 DELETED user
// tombstones (ADR-0025). Attempting to verify any password against a tombstone
// always fails with [ErrInvalidPasswordHash].
func (h *PasswordHasher) SealTombstonePassword(ctx context.Context, userID uuid.UserID) ([]byte, error) {
	if err := h.ensureReady(ctx); err != nil {
		return nil, err
	}
	if userID.IsNil() {
		return nil, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}

	raw := make([]byte, len(tombstonePasswordPrefix)+tombstoneRandomBytes)
	copy(raw, tombstonePasswordPrefix)
	if _, err := rand.Read(raw[len(tombstonePasswordPrefix):]); err != nil {
		sharedcrypto.ZeroBytes(raw)
		return nil, fmt.Errorf("generate password tombstone bytes: %w", err)
	}
	defer sharedcrypto.ZeroBytes(raw)

	sealed, err := h.schemaRing.Seal(ctx, PasswordHashAAD(userID), raw)
	if err != nil {
		return nil, fmt.Errorf("seal password tombstone: %w", err)
	}
	return sealed, nil
}

// HashPHC derives an Argon2id PHC string using the active OWASP configuration
// under the bounded concurrency semaphore.
func (h *PasswordHasher) HashPHC(ctx context.Context, secret string) (string, error) {
	if err := h.ensureReady(ctx); err != nil {
		return "", err
	}
	if err := validateCandidatePassword(secret); err != nil {
		return "", err
	}

	salt := make([]byte, h.cfg.SaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate argon2id salt: %w", err)
	}
	defer sharedcrypto.ZeroBytes(salt)

	release, err := h.acquireSlot(ctx)
	if err != nil {
		return "", err
	}
	defer release()

	derived := argon2.IDKey([]byte(secret), salt, h.cfg.Time, h.cfg.MemoryKiB, h.cfg.Parallelism, h.cfg.KeyLength)
	defer sharedcrypto.ZeroBytes(derived)

	return EncodePHC(PHCParams{
		MemoryKiB:   h.cfg.MemoryKiB,
		Time:        h.cfg.Time,
		Parallelism: h.cfg.Parallelism,
		Salt:        salt,
		Hash:        derived,
	})
}

// VerifyPHC verifies secret against an unsealed Argon2id PHC string under the
// bounded concurrency semaphore using constant-time comparison, returning
// (matched, needsRehash, err).
func (h *PasswordHasher) VerifyPHC(ctx context.Context, secret, phc string) (bool, bool, error) {
	if err := h.ensureReady(ctx); err != nil {
		return false, false, err
	}
	if err := validateCandidatePassword(secret); err != nil {
		return false, false, err
	}
	return h.verifyPHCBytes(ctx, secret, []byte(phc))
}

// MaxConcurrent returns the configured upper bound on simultaneous Argon2id
// derivations allowed in this process.
func (h *PasswordHasher) MaxConcurrent() int {
	if h == nil {
		return 0
	}
	return h.cfg.MaxConcurrent
}

// String implements [fmt.Stringer] and emits only non-secret Argon2id policy
// metadata.
func (h *PasswordHasher) String() string {
	if h == nil {
		return "PasswordHasher{<nil>}"
	}
	return fmt.Sprintf(
		"PasswordHasher{m=%d t=%d p=%d salt_len=%d key_len=%d max_concurrent=%d dummy=%s}",
		h.cfg.MemoryKiB,
		h.cfg.Time,
		h.cfg.Parallelism,
		h.cfg.SaltLength,
		h.cfg.KeyLength,
		h.cfg.MaxConcurrent,
		redactedPlaceholder,
	)
}

// GoString implements [fmt.GoStringer] and redacts internal secret material.
func (h *PasswordHasher) GoString() string {
	return h.String()
}

// LogValue implements [slog.LogValuer] and emits only non-secret Argon2id
// policy attributes.
func (h *PasswordHasher) LogValue() slog.Value {
	if h == nil {
		return slog.StringValue("PasswordHasher{<nil>}")
	}
	return slog.GroupValue(
		slog.Uint64("memory_kib", uint64(h.cfg.MemoryKiB)),
		slog.Uint64("time", uint64(h.cfg.Time)),
		slog.Uint64("parallelism", uint64(h.cfg.Parallelism)),
		slog.Uint64("salt_length", uint64(h.cfg.SaltLength)),
		slog.Uint64("key_length", uint64(h.cfg.KeyLength)),
		slog.Int("max_concurrent", h.cfg.MaxConcurrent),
		slog.String("dummy", redactedPlaceholder),
	)
}

// EncodePHC serializes params into standard Argon2id PHC format:
// $argon2id$v=19$m=<kib>,t=<iter>,p=<threads>$<raw-b64-salt>$<raw-b64-hash>.
func EncodePHC(params PHCParams) (string, error) {
	if params.MemoryKiB < minParsedArgon2MemoryKiB || params.MemoryKiB > maxParsedArgon2MemoryKiB {
		return "", fmt.Errorf("%w: memory %d KiB out of range", ErrInvalidPasswordHash, params.MemoryKiB)
	}
	if params.Time < 1 || params.Time > maxParsedArgon2Time {
		return "", fmt.Errorf("%w: time %d out of range", ErrInvalidPasswordHash, params.Time)
	}
	if params.Parallelism < 1 || params.Parallelism > maxParsedArgon2Parallelism {
		return "", fmt.Errorf("%w: parallelism %d out of range", ErrInvalidPasswordHash, params.Parallelism)
	}
	if len(params.Salt) < minParsedArgon2SaltBytes || len(params.Salt) > maxParsedArgon2SaltBytes {
		return "", fmt.Errorf("%w: salt length %d out of range", ErrInvalidPasswordHash, len(params.Salt))
	}
	if len(params.Hash) < minParsedArgon2KeyBytes || len(params.Hash) > maxParsedArgon2KeyBytes {
		return "", fmt.Errorf("%w: hash length %d out of range", ErrInvalidPasswordHash, len(params.Hash))
	}

	b64Salt := base64.RawStdEncoding.EncodeToString(params.Salt)
	b64Hash := base64.RawStdEncoding.EncodeToString(params.Hash)
	return fmt.Sprintf(
		"$%s$v=%d$m=%d,t=%d,p=%d$%s$%s",
		phcArgon2idIdentifier,
		argon2.Version,
		params.MemoryKiB,
		params.Time,
		params.Parallelism,
		b64Salt,
		b64Hash,
	), nil
}

// ParsePHC strictly parses and validates an Argon2id PHC string, rejecting
// non-argon2id variants, incompatible Argon2 versions, malformed base64, and
// out-of-range cost parameters.
func ParsePHC(encoded string) (PHCParams, error) {
	if !strings.HasPrefix(encoded, "$") {
		return PHCParams{}, fmt.Errorf("%w: missing leading delimiter", ErrInvalidPasswordHash)
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" {
		return PHCParams{}, fmt.Errorf("%w: expected 5 PHC segments", ErrInvalidPasswordHash)
	}
	if parts[1] != phcArgon2idIdentifier {
		return PHCParams{}, fmt.Errorf("%w: unsupported algorithm %q", ErrInvalidPasswordHash, parts[1])
	}

	versionStr, ok := strings.CutPrefix(parts[2], "v=")
	if !ok {
		return PHCParams{}, fmt.Errorf("%w: missing version prefix", ErrInvalidPasswordHash)
	}
	ver, err := strconv.Atoi(versionStr)
	if err != nil || ver != argon2.Version {
		return PHCParams{}, fmt.Errorf("%w: unsupported argon2 version %q", ErrInvalidPasswordHash, parts[2])
	}

	mem, iter, par, err := parsePHCCostSegment(parts[3])
	if err != nil {
		return PHCParams{}, err
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return PHCParams{}, fmt.Errorf("%w: decode salt: %w", ErrInvalidPasswordHash, err)
	}
	if len(salt) < minParsedArgon2SaltBytes || len(salt) > maxParsedArgon2SaltBytes {
		sharedcrypto.ZeroBytes(salt)
		return PHCParams{}, fmt.Errorf("%w: salt length %d out of range", ErrInvalidPasswordHash, len(salt))
	}

	hash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		sharedcrypto.ZeroBytes(salt)
		return PHCParams{}, fmt.Errorf("%w: decode hash: %w", ErrInvalidPasswordHash, err)
	}
	if len(hash) < minParsedArgon2KeyBytes || len(hash) > maxParsedArgon2KeyBytes {
		sharedcrypto.ZeroBytes(salt)
		sharedcrypto.ZeroBytes(hash)
		return PHCParams{}, fmt.Errorf("%w: hash length %d out of range", ErrInvalidPasswordHash, len(hash))
	}

	return PHCParams{
		MemoryKiB:   mem,
		Time:        iter,
		Parallelism: par,
		Salt:        salt,
		Hash:        hash,
	}, nil
}

func (h *PasswordHasher) verifyPHCBytes(ctx context.Context, secret string, rawPHC []byte) (bool, bool, error) {
	parsed, err := ParsePHC(string(rawPHC))
	if err != nil {
		return false, false, err
	}
	defer parsed.Zeroize()

	keyLen := len(parsed.Hash)
	if keyLen < minParsedArgon2KeyBytes || keyLen > maxParsedArgon2KeyBytes {
		return false, false, fmt.Errorf("%w: hash length %d out of range", ErrInvalidPasswordHash, keyLen)
	}

	release, err := h.acquireSlot(ctx)
	if err != nil {
		return false, false, err
	}
	defer release()

	derived := argon2.IDKey([]byte(secret), parsed.Salt, parsed.Time, parsed.MemoryKiB, parsed.Parallelism, uint32(keyLen))
	defer sharedcrypto.ZeroBytes(derived)

	if subtle.ConstantTimeCompare(derived, parsed.Hash) != 1 {
		return false, false, nil
	}

	needsRehash := parsed.MemoryKiB != h.cfg.MemoryKiB ||
		parsed.Time != h.cfg.Time ||
		parsed.Parallelism != h.cfg.Parallelism ||
		len(parsed.Salt) != int(h.cfg.SaltLength) ||
		len(parsed.Hash) != int(h.cfg.KeyLength)
	return true, needsRehash, nil
}

func (h *PasswordHasher) ensureReady(ctx context.Context) error {
	if h == nil || h.schemaRing == nil || h.sem == nil {
		return fmt.Errorf("%w: password hasher is not initialized", domain.ErrFailedPrecondition)
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("password operation canceled: %w", err)
		}
	}
	return nil
}

func (h *PasswordHasher) acquireSlot(ctx context.Context) (func(), error) {
	if ctx == nil {
		h.sem <- struct{}{}
		return func() { <-h.sem }, nil
	}
	select {
	case h.sem <- struct{}{}:
		return func() { <-h.sem }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("acquire argon2id concurrency slot: %w", ctx.Err())
	}
}

func validateArgon2Config(cfg svccfg.Argon2Config) error {
	if cfg.MemoryKiB < svccfg.MinArgon2MemoryKiB || cfg.MemoryKiB > maxParsedArgon2MemoryKiB {
		return fmt.Errorf("%w: memory %d KiB must be in [%d, %d]", ErrWeakPasswordParams, cfg.MemoryKiB, svccfg.MinArgon2MemoryKiB, maxParsedArgon2MemoryKiB)
	}
	if cfg.Time < svccfg.MinArgon2Time || cfg.Time > maxParsedArgon2Time {
		return fmt.Errorf("%w: time %d must be in [%d, %d]", ErrWeakPasswordParams, cfg.Time, svccfg.MinArgon2Time, maxParsedArgon2Time)
	}
	if cfg.Parallelism < svccfg.MinArgon2Parallelism || cfg.Parallelism > maxParsedArgon2Parallelism {
		return fmt.Errorf("%w: parallelism %d must be in [%d, %d]", ErrWeakPasswordParams, cfg.Parallelism, svccfg.MinArgon2Parallelism, maxParsedArgon2Parallelism)
	}
	if cfg.SaltLength < svccfg.MinArgon2SaltLength || cfg.SaltLength > maxParsedArgon2SaltBytes {
		return fmt.Errorf("%w: salt length %d must be in [%d, %d]", ErrWeakPasswordParams, cfg.SaltLength, svccfg.MinArgon2SaltLength, maxParsedArgon2SaltBytes)
	}
	if cfg.KeyLength < svccfg.MinArgon2KeyLength || cfg.KeyLength > maxParsedArgon2KeyBytes {
		return fmt.Errorf("%w: key length %d must be in [%d, %d]", ErrWeakPasswordParams, cfg.KeyLength, svccfg.MinArgon2KeyLength, maxParsedArgon2KeyBytes)
	}
	if cfg.MaxConcurrent < 1 {
		return fmt.Errorf("%w: max_concurrent must be >= 1 (got %d)", ErrWeakPasswordParams, cfg.MaxConcurrent)
	}
	return nil
}

func validateCandidatePassword(password string) error {
	if password == "" {
		return fmt.Errorf("%w: password must not be empty", domain.ErrInvalidArgument)
	}
	if len(password) > MaxPasswordBytes {
		return fmt.Errorf("%w: password length exceeds %d bytes", domain.ErrInvalidArgument, MaxPasswordBytes)
	}
	return nil
}

func parsePHCCostSegment(segment string) (memoryKiB, iterations uint32, parallelism uint8, err error) {
	items := strings.Split(segment, ",")
	if len(items) != 3 {
		return 0, 0, 0, fmt.Errorf("%w: expected m,t,p parameter list", ErrInvalidPasswordHash)
	}

	mRaw, ok := strings.CutPrefix(items[0], "m=")
	if !ok {
		return 0, 0, 0, fmt.Errorf("%w: missing m= parameter", ErrInvalidPasswordHash)
	}
	tRaw, ok := strings.CutPrefix(items[1], "t=")
	if !ok {
		return 0, 0, 0, fmt.Errorf("%w: missing t= parameter", ErrInvalidPasswordHash)
	}
	pRaw, ok := strings.CutPrefix(items[2], "p=")
	if !ok {
		return 0, 0, 0, fmt.Errorf("%w: missing p= parameter", ErrInvalidPasswordHash)
	}

	mVal, err := strconv.ParseUint(mRaw, 10, 32)
	if err != nil || mVal < uint64(minParsedArgon2MemoryKiB) || mVal > uint64(maxParsedArgon2MemoryKiB) {
		return 0, 0, 0, fmt.Errorf("%w: invalid memory parameter %q", ErrInvalidPasswordHash, mRaw)
	}
	tVal, err := strconv.ParseUint(tRaw, 10, 32)
	if err != nil || tVal < 1 || tVal > uint64(maxParsedArgon2Time) {
		return 0, 0, 0, fmt.Errorf("%w: invalid time parameter %q", ErrInvalidPasswordHash, tRaw)
	}
	pVal, err := strconv.ParseUint(pRaw, 10, 8)
	if err != nil || pVal < 1 || pVal > uint64(maxParsedArgon2Parallelism) || pVal > math.MaxUint8 {
		return 0, 0, 0, fmt.Errorf("%w: invalid parallelism parameter %q", ErrInvalidPasswordHash, pRaw)
	}

	return uint32(mVal), uint32(tVal), uint8(pVal), nil
}
