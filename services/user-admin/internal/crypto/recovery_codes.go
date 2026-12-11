// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/base64"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

const (
	// DefaultRecoveryCodeCount is the number of single-use backup recovery codes
	// issued upon MFA enrollment or regeneration (ADR-0010).
	DefaultRecoveryCodeCount = 10

	// MaxRecoveryCodeCount bounds recovery code batch generation.
	MaxRecoveryCodeCount = 20

	recoveryCodeRandomBytes    = 10 // 80 bits -> 16 Base32 characters ("XXXX-XXXX-XXXX-XXXX")
	recoveryCodeCanonicalChars = 16
	recoveryHMACPrefix         = "$hmac-sha384$v=1$"
)

var (
	// ScopeMFARecoveryCode scopes user-bound keyed HMAC-SHA-384 backup recovery
	// code digests stored in user_admin.mfa_recovery_codes.code_hash (ADR-0010, ADR-0024).
	ScopeMFARecoveryCode = sharedcrypto.BlindIndexScope{
		Schema: SchemaName,
		Table:  "mfa_recovery_codes",
		Column: "code_hash",
	}
)

// RecoveryCodeHashMode selects the digest algorithm used when generating new
// backup recovery code hashes for user_admin.mfa_recovery_codes.code_hash.
type RecoveryCodeHashMode string

const (
	// RecoveryCodeHashHMACSHA384 hashes 80-bit CSPRNG recovery codes using
	// user-bound keyed HMAC-SHA-384 via HKDF-SHA-384 subkeys derived from
	// [sharedcrypto.BlindIndexRing] (fast, constant-time scan, zero OOM burst).
	RecoveryCodeHashHMACSHA384 RecoveryCodeHashMode = "HMAC_SHA384"

	// RecoveryCodeHashArgon2id hashes recovery codes using OWASP Argon2id PHC
	// strings via [PasswordHasher] under its bounded concurrency semaphore.
	RecoveryCodeHashArgon2id RecoveryCodeHashMode = "ARGON2ID"
)

// IsValid reports whether m is a supported recovery-code hashing mode.
func (m RecoveryCodeHashMode) IsValid() bool {
	return m == RecoveryCodeHashHMACSHA384 || m == RecoveryCodeHashArgon2id
}

// String returns the canonical uppercase identifier for m.
func (m RecoveryCodeHashMode) String() string {
	return string(m)
}

// RecoveryCodeRecord mirrors a persisted row in user_admin.mfa_recovery_codes.
//
// Formatting or logging RecoveryCodeRecord redacts CodeHash.
type RecoveryCodeRecord struct {
	// ID is the RFC 9562 UUIDv7 primary key of user_admin.mfa_recovery_codes.
	ID uuid.UUID

	// UserID is the owning user UUIDv7.
	UserID uuid.UserID

	// CodeHash holds the self-describing HMAC-SHA-384 or Argon2id PHC digest.
	CodeHash string

	// UsedAt records when this single-use code was burned (nil while unused).
	UsedAt *time.Time

	// CreatedAt records when this code was generated.
	CreatedAt time.Time
}

// String implements [fmt.Stringer] and redacts CodeHash.
func (r RecoveryCodeRecord) String() string {
	return fmt.Sprintf(
		"RecoveryCodeRecord{id=%s user_id=%s used=%v code_hash=%s}",
		r.ID,
		r.UserID,
		r.UsedAt != nil,
		redactedPlaceholder,
	)
}

// GoString implements [fmt.GoStringer] and redacts CodeHash.
func (r RecoveryCodeRecord) GoString() string {
	return r.String()
}

// LogValue implements [slog.LogValuer] and emits only non-secret recovery-code metadata.
func (r RecoveryCodeRecord) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("id", r.ID.String()),
		slog.String("user_id", r.UserID.String()),
		slog.Bool("used", r.UsedAt != nil),
		slog.String("code_hash", redactedPlaceholder),
	)
}

// GeneratedRecoveryCodes pairs one-time plaintext recovery codes displayed once
// to the user with their hashed [RecoveryCodeRecord] entries for persistence.
//
// Formatting or logging GeneratedRecoveryCodes unconditionally redacts all
// plaintext codes and hashes.
type GeneratedRecoveryCodes struct {
	// Codes lists the formatted one-time recovery codes ("XXXX-XXXX-XXXX-XXXX").
	Codes []string

	// Records lists the corresponding hashed database records ready for INSERT.
	Records []RecoveryCodeRecord
}

// String implements [fmt.Stringer] and unconditionally redacts plaintext codes.
func (g GeneratedRecoveryCodes) String() string {
	return fmt.Sprintf("GeneratedRecoveryCodes{count=%d codes=%s}", len(g.Codes), redactedPlaceholder)
}

// GoString implements [fmt.GoStringer] and unconditionally redacts plaintext codes.
func (g GeneratedRecoveryCodes) GoString() string {
	return g.String()
}

// LogValue implements [slog.LogValuer] and emits only the generated code count.
func (g GeneratedRecoveryCodes) LogValue() slog.Value {
	return slog.GroupValue(
		slog.Int("count", len(g.Codes)),
		slog.String("codes", redactedPlaceholder),
	)
}

// RecoveryCodeOption configures optional dependencies on [RecoveryCodeEngine].
type RecoveryCodeOption func(*RecoveryCodeEngine)

// WithRecoveryCodeMode selects [RecoveryCodeHashHMACSHA384] (default) or
// [RecoveryCodeHashArgon2id] for newly generated recovery codes.
func WithRecoveryCodeMode(mode RecoveryCodeHashMode) RecoveryCodeOption {
	return func(e *RecoveryCodeEngine) {
		e.mode = mode
	}
}

// WithRecoveryCodeClock overrides the UTC clock used when stamping CreatedAt.
func WithRecoveryCodeClock(fn func() time.Time) RecoveryCodeOption {
	return func(e *RecoveryCodeEngine) {
		if fn != nil {
			e.nowFn = fn
		}
	}
}

// RecoveryCodeEngine generates, hashes, verifies, and burns single-use MFA
// backup recovery codes supporting both keyed HMAC-SHA-384 and OWASP Argon2id
// digests bound to the owning user_id (ADR-0010, ADR-0024).
//
// All methods on RecoveryCodeEngine are safe for concurrent use by multiple
// goroutines.
type RecoveryCodeEngine struct {
	mode           RecoveryCodeHashMode
	bidxRing       *sharedcrypto.BlindIndexRing
	passwordHasher *PasswordHasher
	nowFn          func() time.Time
}

// NewRecoveryCodeEngine constructs a validated [RecoveryCodeEngine].
//
// At least the backing primitive required by the active mode must be non-nil:
// [sharedcrypto.BlindIndexRing] for [RecoveryCodeHashHMACSHA384] and
// [PasswordHasher] for [RecoveryCodeHashArgon2id]. Providing both enables
// seamless verification across both hash formats during algorithm migration.
func NewRecoveryCodeEngine(
	bidxRing *sharedcrypto.BlindIndexRing,
	passwordHasher *PasswordHasher,
	opts ...RecoveryCodeOption,
) (*RecoveryCodeEngine, error) {
	eng := &RecoveryCodeEngine{
		mode:           RecoveryCodeHashHMACSHA384,
		bidxRing:       bidxRing,
		passwordHasher: passwordHasher,
		nowFn:          time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(eng)
		}
	}
	if !eng.mode.IsValid() {
		return nil, fmt.Errorf("%w: unsupported recovery code hash mode %q", domain.ErrInvalidArgument, eng.mode)
	}
	switch eng.mode {
	case RecoveryCodeHashHMACSHA384:
		if eng.bidxRing == nil {
			return nil, fmt.Errorf("%w: blind index ring is required for HMAC-SHA-384 recovery codes", domain.ErrInvalidArgument)
		}
		if _, ok := eng.bidxRing.ActiveVersion(); !ok {
			return nil, fmt.Errorf("%w: blind index ring has no active key", sharedcrypto.ErrNoActiveKey)
		}
	case RecoveryCodeHashArgon2id:
		if eng.passwordHasher == nil {
			return nil, fmt.Errorf("%w: password hasher is required for Argon2id recovery codes", domain.ErrInvalidArgument)
		}
	}
	return eng, nil
}

// Generate creates count unique 80-bit CSPRNG backup recovery codes formatted
// as "XXXX-XXXX-XXXX-XXXX" and hashes each bound to userID. When count is 0,
// [DefaultRecoveryCodeCount] (10) codes are generated.
func (e *RecoveryCodeEngine) Generate(ctx context.Context, userID uuid.UserID, count int) (GeneratedRecoveryCodes, error) {
	if e == nil {
		return GeneratedRecoveryCodes{}, fmt.Errorf("%w: recovery code engine is nil", domain.ErrFailedPrecondition)
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return GeneratedRecoveryCodes{}, fmt.Errorf("generate recovery codes canceled: %w", err)
		}
	}
	if userID.IsNil() {
		return GeneratedRecoveryCodes{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	if count == 0 {
		count = DefaultRecoveryCodeCount
	}
	if count < 1 || count > MaxRecoveryCodeCount {
		return GeneratedRecoveryCodes{}, fmt.Errorf("%w: recovery code count %d must be in [1, %d]", domain.ErrInvalidArgument, count, MaxRecoveryCodeCount)
	}

	now := e.nowFn().UTC()
	codes := make([]string, 0, count)
	records := make([]RecoveryCodeRecord, 0, count)
	seen := make(map[string]struct{}, count)

	for len(codes) < count {
		raw := make([]byte, recoveryCodeRandomBytes)
		if _, err := rand.Read(raw); err != nil {
			return GeneratedRecoveryCodes{}, fmt.Errorf("generate recovery code entropy: %w", err)
		}
		canonical := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)
		sharedcrypto.ZeroBytes(raw)
		if _, dup := seen[canonical]; dup {
			continue
		}
		seen[canonical] = struct{}{}

		formatted := formatRecoveryCode(canonical)
		hashStr, err := e.hashCanonical(ctx, userID, canonical)
		if err != nil {
			return GeneratedRecoveryCodes{}, err
		}
		recID, err := uuid.NewV7()
		if err != nil {
			return GeneratedRecoveryCodes{}, fmt.Errorf("generate recovery code uuidv7: %w", err)
		}

		codes = append(codes, formatted)
		records = append(records, RecoveryCodeRecord{
			ID:        recID,
			UserID:    userID,
			CodeHash:  hashStr,
			CreatedAt: now,
		})
	}

	return GeneratedRecoveryCodes{
		Codes:   codes,
		Records: records,
	}, nil
}

// VerifyAndBurn normalizes candidate, verifies it against records belonging to
// userID, rejects already-burned codes with [ErrRecoveryCodeAlreadyUsed], and
// atomically stamps records[matchedIdx].UsedAt = &nowUTC on first valid match.
//
// Callers persisting recovery codes in PostgreSQL should pair this check with
// an atomic conditional UPDATE on user_admin.mfa_recovery_codes (WHERE id = $2
// AND user_id = $3 AND used_at IS NULL) so concurrent requests cannot
// double-burn the same backup code.
func (e *RecoveryCodeEngine) VerifyAndBurn(
	ctx context.Context,
	userID uuid.UserID,
	candidate string,
	records []RecoveryCodeRecord,
	now time.Time,
) (matchedIndex int, matchedID uuid.UUID, err error) {
	if e == nil {
		return -1, uuid.Nil, fmt.Errorf("%w: recovery code engine is nil", domain.ErrFailedPrecondition)
	}
	if ctx != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return -1, uuid.Nil, fmt.Errorf("verify recovery code canceled: %w", ctxErr)
		}
	}
	if userID.IsNil() {
		return -1, uuid.Nil, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}

	canonical, err := NormalizeRecoveryCode(candidate)
	if err != nil {
		return -1, uuid.Nil, err
	}

	foundIdx := -1
	foundUsed := false
	for i := range records {
		rec := records[i]
		// Reject cross-user records so transplanted rows can never verify.
		if rec.UserID != userID {
			continue
		}
		matched, matchErr := e.verifyCanonicalAgainstHash(ctx, userID, canonical, rec.CodeHash)
		if matchErr != nil {
			return -1, uuid.Nil, matchErr
		}
		if matched {
			if rec.UsedAt != nil {
				foundUsed = true
			} else if foundIdx == -1 {
				foundIdx = i
			}
		}
	}

	if foundIdx >= 0 {
		usedAt := now.UTC()
		records[foundIdx].UsedAt = &usedAt
		return foundIdx, records[foundIdx].ID, nil
	}
	if foundUsed {
		return -1, uuid.Nil, ErrRecoveryCodeAlreadyUsed
	}
	return -1, uuid.Nil, ErrInvalidRecoveryCode
}

// NormalizeRecoveryCode strips whitespace and hyphens, converts to uppercase
// ASCII, and validates canonical 16-character RFC 4648 Base32 structure.
func NormalizeRecoveryCode(raw string) (string, error) {
	var b strings.Builder
	b.Grow(recoveryCodeCanonicalChars)
	for _, r := range strings.ToUpper(strings.TrimSpace(raw)) {
		if r == '-' || r == ' ' || r == '\t' {
			continue
		}
		isValidBase32 := (r >= 'A' && r <= 'Z') || (r >= '2' && r <= '7')
		if !isValidBase32 {
			return "", fmt.Errorf("%w: recovery code contains invalid character", ErrInvalidRecoveryCode)
		}
		b.WriteRune(r)
	}
	canonical := b.String()
	if len(canonical) != recoveryCodeCanonicalChars {
		return "", fmt.Errorf("%w: recovery code length %d does not equal %d", ErrInvalidRecoveryCode, len(canonical), recoveryCodeCanonicalChars)
	}
	return canonical, nil
}

// String implements [fmt.Stringer] and emits only non-secret hashing mode metadata.
func (e *RecoveryCodeEngine) String() string {
	if e == nil {
		return "RecoveryCodeEngine{<nil>}"
	}
	return fmt.Sprintf("RecoveryCodeEngine{mode=%s}", e.mode)
}

// GoString implements [fmt.GoStringer] and emits only non-secret hashing mode metadata.
func (e *RecoveryCodeEngine) GoString() string {
	return e.String()
}

// LogValue implements [slog.LogValuer] and emits only non-secret hashing mode metadata.
func (e *RecoveryCodeEngine) LogValue() slog.Value {
	if e == nil {
		return slog.StringValue("RecoveryCodeEngine{<nil>}")
	}
	return slog.GroupValue(slog.String("mode", e.mode.String()))
}

func (e *RecoveryCodeEngine) hashCanonical(ctx context.Context, userID uuid.UserID, canonical string) (string, error) {
	scopedInput := userID.String() + ":" + canonical
	switch e.mode {
	case RecoveryCodeHashHMACSHA384:
		res, err := e.bidxRing.Compute(ScopeMFARecoveryCode, scopedInput, sharedcrypto.NormalizeNone)
		if err != nil {
			return "", fmt.Errorf("compute hmac-sha384 recovery code hash: %w", err)
		}
		return fmt.Sprintf("%skv=%d$%s", recoveryHMACPrefix, res.KeyVersion, base64.RawURLEncoding.EncodeToString(res.Digest[:])), nil

	case RecoveryCodeHashArgon2id:
		phc, err := e.passwordHasher.HashPHC(ctx, scopedInput)
		if err != nil {
			return "", fmt.Errorf("compute argon2id recovery code hash: %w", err)
		}
		return phc, nil

	default:
		return "", fmt.Errorf("%w: unsupported recovery code hash mode %q", domain.ErrInvalidArgument, e.mode)
	}
}

func (e *RecoveryCodeEngine) verifyCanonicalAgainstHash(
	ctx context.Context,
	userID uuid.UserID,
	canonical, storedHash string,
) (bool, error) {
	scopedInput := userID.String() + ":" + canonical
	if strings.HasPrefix(storedHash, recoveryHMACPrefix) {
		if e.bidxRing == nil {
			return false, fmt.Errorf("%w: blind index ring unavailable to verify HMAC-SHA-384 recovery code", domain.ErrFailedPrecondition)
		}
		kv, expectedDigest, err := parseRecoveryHMACHash(storedHash)
		if err != nil {
			return false, err
		}
		got, err := e.bidxRing.ComputeWithVersion(kv, ScopeMFARecoveryCode, scopedInput, sharedcrypto.NormalizeNone)
		if err != nil {
			return false, fmt.Errorf("verify hmac-sha384 recovery code: %w", err)
		}
		return sharedcrypto.EqualDigest(got.Digest[:], expectedDigest), nil
	}

	if strings.HasPrefix(storedHash, "$"+phcArgon2idIdentifier+"$") {
		if e.passwordHasher == nil {
			return false, fmt.Errorf("%w: password hasher unavailable to verify Argon2id recovery code", domain.ErrFailedPrecondition)
		}
		matched, _, err := e.passwordHasher.VerifyPHC(ctx, scopedInput, storedHash)
		if err != nil {
			return false, fmt.Errorf("verify argon2id recovery code: %w", err)
		}
		return matched, nil
	}

	return false, fmt.Errorf("%w: unrecognized recovery code hash format", ErrInvalidRecoveryCode)
}

func parseRecoveryHMACHash(encoded string) (uint16, []byte, error) {
	rest, ok := strings.CutPrefix(encoded, recoveryHMACPrefix)
	if !ok {
		return 0, nil, fmt.Errorf("%w: invalid hmac recovery code prefix", ErrInvalidRecoveryCode)
	}
	kvPart, macB64, ok := strings.Cut(rest, "$")
	if !ok {
		return 0, nil, fmt.Errorf("%w: malformed hmac recovery code segments", ErrInvalidRecoveryCode)
	}
	kvStr, ok := strings.CutPrefix(kvPart, "kv=")
	if !ok {
		return 0, nil, fmt.Errorf("%w: missing kv= segment in hmac recovery code", ErrInvalidRecoveryCode)
	}
	kvVal, err := strconv.ParseUint(kvStr, 10, 16)
	if err != nil || kvVal < 1 || kvVal > math.MaxUint16 {
		return 0, nil, fmt.Errorf("%w: invalid kv=%q in hmac recovery code", ErrInvalidRecoveryCode, kvStr)
	}
	digest, err := base64.RawURLEncoding.DecodeString(macB64)
	if err != nil || len(digest) != sharedcrypto.BlindIndexSize {
		return 0, nil, fmt.Errorf("%w: invalid hmac recovery code digest", ErrInvalidRecoveryCode)
	}
	return uint16(kvVal), digest, nil
}

func formatRecoveryCode(canonical string) string {
	return canonical[0:4] + "-" + canonical[4:8] + "-" + canonical[8:12] + "-" + canonical[12:16]
}
