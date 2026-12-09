// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // G505: RFC 6238 / RFC 4226 TOTP mandates HMAC-SHA-1 by default for standard authenticator app compatibility; HMAC-SHA-1 does not rely on SHA-1 collision resistance (ADR-0010).
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"hash"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"

	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

const (
	mfaCredentialsTableName = "mfa_credentials"
	totpSecretColumnName    = "encrypted_secret"

	// TOTPDigits is the RFC 6238 digit length enforced by user-admin (6 digits; ADR-0010).
	TOTPDigits = 6

	// TOTPPeriodSeconds is the RFC 6238 time-step period in seconds (30s; ADR-0010).
	TOTPPeriodSeconds int64 = 30

	// TOTPSkewSteps is the permitted +/-1 time-step verification window (ADR-0010).
	TOTPSkewSteps int64 = 1

	// TOTPSecretBytes is the CSPRNG TOTP shared-secret length (160 bits per RFC 4226 §4).
	TOTPSecretBytes = 20

	minTOTPSecretBytes = 16
	totpModulus        = 1_000_000
)

// TOTPAlgorithm selects the HMAC hash function used by RFC 6238 TOTP
// generation and verification.
type TOTPAlgorithm string

const (
	// TOTPAlgSHA1 selects HMAC-SHA-1 (RFC 6238 default for universal
	// authenticator app compatibility).
	TOTPAlgSHA1 TOTPAlgorithm = "SHA1"

	// TOTPAlgSHA256 selects HMAC-SHA-256 per RFC 6238 §1.2.
	TOTPAlgSHA256 TOTPAlgorithm = "SHA256"

	// TOTPAlgSHA512 selects HMAC-SHA-512 per RFC 6238 §1.2.
	TOTPAlgSHA512 TOTPAlgorithm = "SHA512"
)

// IsValid reports whether a is a supported RFC 6238 TOTP hash algorithm.
func (a TOTPAlgorithm) IsValid() bool {
	return a == TOTPAlgSHA1 || a == TOTPAlgSHA256 || a == TOTPAlgSHA512
}

// String returns the canonical otpauth:// algorithm label for a.
func (a TOTPAlgorithm) String() string {
	return string(a)
}

// TOTPOption configures optional settings on [TOTPEngine].
type TOTPOption func(*TOTPEngine)

// WithTOTPAlgorithm overrides the RFC 6238 HMAC hash function (default SHA1).
func WithTOTPAlgorithm(alg TOTPAlgorithm) TOTPOption {
	return func(e *TOTPEngine) {
		e.alg = alg
	}
}

// TOTPEnrollment carries a newly generated, column-encrypted TOTP credential
// alongside its one-time RFC 6238 otpauth:// provisioning URI.
//
// Formatting or logging TOTPEnrollment unconditionally redacts OtpauthURI and
// EncryptedSecret so shared secrets never enter logs (ADR-0003).
type TOTPEnrollment struct {
	// CredentialID is the RFC 9562 UUIDv7 primary key for user_admin.mfa_credentials.
	CredentialID uuid.UUID

	// EncryptedSecret is the row-bound ppenc1 AEAD ciphertext stored in
	// user_admin.mfa_credentials.encrypted_secret.
	EncryptedSecret []byte

	// OtpauthURI is the one-time RFC 6238 provisioning URI displayed during enrollment.
	OtpauthURI string

	// Algorithm records the RFC 6238 HMAC algorithm encoded into OtpauthURI.
	Algorithm TOTPAlgorithm

	// PeriodSeconds records the TOTP step interval (30 seconds).
	PeriodSeconds int64

	// Digits records the TOTP code digit count (6 digits).
	Digits int
}

// String implements [fmt.Stringer] and unconditionally redacts secret material.
func (e TOTPEnrollment) String() string {
	return fmt.Sprintf(
		"TOTPEnrollment{credential_id=%s alg=%s period=%ds digits=%d otpauth_uri=%s encrypted_secret=%s}",
		e.CredentialID,
		e.Algorithm,
		e.PeriodSeconds,
		e.Digits,
		redactedPlaceholder,
		redactedPlaceholder,
	)
}

// GoString implements [fmt.GoStringer] and unconditionally redacts secret material.
func (e TOTPEnrollment) GoString() string {
	return e.String()
}

// LogValue implements [slog.LogValuer] and emits only non-secret enrollment metadata.
func (e TOTPEnrollment) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("credential_id", e.CredentialID.String()),
		slog.String("algorithm", e.Algorithm.String()),
		slog.Int64("period_seconds", e.PeriodSeconds),
		slog.Int("digits", e.Digits),
		slog.String("otpauth_uri", redactedPlaceholder),
		slog.String("encrypted_secret", redactedPlaceholder),
	)
}

// TOTPEngine implements RFC 6238 6-digit, 30-second TOTP enrollment,
// row-bound ppenc1 AEAD secret encryption using user-admin's schema DEK ring,
// constant-time +/-1 window verification, and strict last_used_timestep replay
// prevention (ADR-0010, ADR-0024).
//
// All methods on TOTPEngine are safe for concurrent use by multiple goroutines.
type TOTPEngine struct {
	issuer     string
	schemaRing *sharedcrypto.KeyRing
	alg        TOTPAlgorithm
}

// NewTOTPEngine constructs a validated [TOTPEngine] backed by user-admin's
// schema [sharedcrypto.KeyRing].
func NewTOTPEngine(issuer string, schemaRing *sharedcrypto.KeyRing, opts ...TOTPOption) (*TOTPEngine, error) {
	issuer = strings.TrimSpace(issuer)
	if issuer == "" || strings.ContainsAny(issuer, ":\r\n") {
		return nil, fmt.Errorf("%w: totp issuer must be non-empty without ':' or newlines", domain.ErrInvalidArgument)
	}
	if schemaRing == nil {
		return nil, fmt.Errorf("%w: schema key ring must not be nil", domain.ErrInvalidArgument)
	}

	eng := &TOTPEngine{
		issuer:     issuer,
		schemaRing: schemaRing,
		alg:        TOTPAlgSHA1,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(eng)
		}
	}
	if !eng.alg.IsValid() {
		return nil, fmt.Errorf("%w: unsupported totp algorithm %q", domain.ErrInvalidArgument, eng.alg)
	}
	return eng, nil
}

// TOTPSecretAAD builds the canonical ppenc1 AAD binding
// user_admin.mfa_credentials.encrypted_secret permanently to both credentialID
// (row PK) and userID (owner), preventing both same-user and cross-user row
// swapping (ADR-0024).
func TOTPSecretAAD(userID uuid.UserID, credentialID uuid.UUID) (sharedcrypto.AAD, error) {
	if userID.IsNil() {
		return sharedcrypto.AAD{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	if credentialID.IsNil() {
		return sharedcrypto.AAD{}, fmt.Errorf("%w: credential_id must not be nil", domain.ErrInvalidArgument)
	}
	return sharedcrypto.ScopedColumnAAD(SchemaName, mfaCredentialsTableName, totpSecretColumnName, credentialID.String(), userID.String()), nil
}

// Enroll generates a fresh 160-bit CSPRNG TOTP secret, seals it into a
// row-bound ppenc1 AEAD ciphertext for user_admin.mfa_credentials, and returns
// the encrypted secret alongside the one-time otpauth:// provisioning URI.
//
// If credentialID is nil, Enroll allocates a fresh RFC 9562 UUIDv7.
func (e *TOTPEngine) Enroll(
	ctx context.Context,
	userID uuid.UserID,
	credentialID uuid.UUID,
	accountLabel string,
) (TOTPEnrollment, error) {
	if err := e.ensureReady(ctx); err != nil {
		return TOTPEnrollment{}, err
	}
	if userID.IsNil() {
		return TOTPEnrollment{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	accountLabel = strings.TrimSpace(accountLabel)
	if accountLabel == "" || strings.ContainsAny(accountLabel, "\r\n") {
		return TOTPEnrollment{}, fmt.Errorf("%w: totp account label must not be empty or multiline", domain.ErrInvalidArgument)
	}

	if credentialID.IsNil() {
		var err error
		credentialID, err = uuid.NewV7()
		if err != nil {
			return TOTPEnrollment{}, fmt.Errorf("generate mfa_credentials uuidv7: %w", err)
		}
	}

	secret := make([]byte, TOTPSecretBytes)
	if _, err := rand.Read(secret); err != nil {
		return TOTPEnrollment{}, fmt.Errorf("generate totp secret: %w", err)
	}
	defer sharedcrypto.ZeroBytes(secret)

	sealed, err := e.SealSecret(ctx, userID, credentialID, secret)
	if err != nil {
		return TOTPEnrollment{}, err
	}

	encodedSecret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret)
	uri := formatOTPAuthURI(e.issuer, accountLabel, encodedSecret, e.alg)

	return TOTPEnrollment{
		CredentialID:    credentialID,
		EncryptedSecret: sealed,
		OtpauthURI:      uri,
		Algorithm:       e.alg,
		PeriodSeconds:   TOTPPeriodSeconds,
		Digits:          TOTPDigits,
	}, nil
}

// SealSecret encrypts a raw TOTP shared secret (>= 16 bytes) into a row-bound
// ppenc1 AEAD ciphertext for user_admin.mfa_credentials.encrypted_secret.
func (e *TOTPEngine) SealSecret(
	ctx context.Context,
	userID uuid.UserID,
	credentialID uuid.UUID,
	rawSecret []byte,
) ([]byte, error) {
	if err := e.ensureReady(ctx); err != nil {
		return nil, err
	}
	if len(rawSecret) < minTOTPSecretBytes {
		return nil, fmt.Errorf("%w: totp secret length %d below minimum %d bytes", sharedcrypto.ErrInvalidKey, len(rawSecret), minTOTPSecretBytes)
	}
	aad, err := TOTPSecretAAD(userID, credentialID)
	if err != nil {
		return nil, err
	}
	sealed, err := e.schemaRing.Seal(ctx, aad, rawSecret)
	if err != nil {
		return nil, fmt.Errorf("seal mfa_credentials.encrypted_secret: %w", err)
	}
	return sealed, nil
}

// VerifyCode decrypts encryptedSecret under row- and user-bound ppenc1 AAD,
// validates candidateCode across the RFC 6238 +/-1 30-second window in
// constant time, and rejects replays at or before lastUsedTimestep with
// [ErrTOTPReplay].
//
// On success, VerifyCode returns the accepted time step, which the caller must
// atomically persist into user_admin.mfa_credentials.last_used_timestep.
func (e *TOTPEngine) VerifyCode(
	ctx context.Context,
	userID uuid.UserID,
	credentialID uuid.UUID,
	encryptedSecret []byte,
	candidateCode string,
	lastUsedTimestep *int64,
	now time.Time,
) (int64, error) {
	if err := e.ensureReady(ctx); err != nil {
		return 0, err
	}
	if !isSixDigitASCII(candidateCode) {
		return 0, fmt.Errorf("%w: expected %d ASCII digits", ErrInvalidTOTPCode, TOTPDigits)
	}
	unixSec := now.UTC().Unix()
	if unixSec < 0 {
		return 0, fmt.Errorf("%w: verification timestamp precedes Unix epoch", domain.ErrInvalidArgument)
	}
	if len(encryptedSecret) == 0 {
		return 0, fmt.Errorf("%w: encrypted TOTP secret is empty", domain.ErrInvalidArgument)
	}

	aad, err := TOTPSecretAAD(userID, credentialID)
	if err != nil {
		return 0, err
	}
	secret, err := e.schemaRing.Open(ctx, aad, encryptedSecret)
	if err != nil {
		return 0, fmt.Errorf("open mfa_credentials.encrypted_secret: %w", err)
	}
	defer sharedcrypto.ZeroBytes(secret)

	if len(secret) < minTOTPSecretBytes {
		return 0, fmt.Errorf("%w: decrypted totp secret length %d invalid", sharedcrypto.ErrInvalidKey, len(secret))
	}

	currentStep := unixSec / TOTPPeriodSeconds
	var (
		matchedAny     bool
		hasFreshMatch  bool
		freshMatchStep int64
	)

	// Evaluate every step in [currentStep-1, currentStep+1] without early
	// return so verification latency does not leak which clock skew step matched.
	for offset := -TOTPSkewSteps; offset <= TOTPSkewSteps; offset++ {
		step := currentStep + offset
		if step < 0 {
			continue
		}
		expected := computeTOTPCode(e.alg, secret, uint64(step))
		if subtle.ConstantTimeCompare([]byte(candidateCode), []byte(expected)) == 1 {
			matchedAny = true
			if lastUsedTimestep == nil || step > *lastUsedTimestep {
				hasFreshMatch = true
				freshMatchStep = step
			}
		}
	}

	if !matchedAny {
		return 0, ErrInvalidTOTPCode
	}
	if !hasFreshMatch {
		if lastUsedTimestep != nil {
			return 0, fmt.Errorf("%w: step <= %d", ErrTOTPReplay, *lastUsedTimestep)
		}
		return 0, ErrTOTPReplay
	}
	return freshMatchStep, nil
}

// GenerateCode computes the 6-digit RFC 6238 TOTP code and corresponding
// 30-second time step for secret at time at.
func (e *TOTPEngine) GenerateCode(secret []byte, at time.Time) (code string, timestep int64, err error) {
	if e == nil {
		return "", 0, fmt.Errorf("%w: totp engine is nil", domain.ErrFailedPrecondition)
	}
	if len(secret) < minTOTPSecretBytes {
		return "", 0, fmt.Errorf("%w: totp secret length %d below minimum %d bytes", sharedcrypto.ErrInvalidKey, len(secret), minTOTPSecretBytes)
	}
	unixSec := at.UTC().Unix()
	if unixSec < 0 {
		return "", 0, fmt.Errorf("%w: timestamp precedes Unix epoch", domain.ErrInvalidArgument)
	}
	step := unixSec / TOTPPeriodSeconds
	return computeTOTPCode(e.alg, secret, uint64(step)), step, nil
}

// String implements [fmt.Stringer] and emits only non-secret TOTP configuration.
func (e *TOTPEngine) String() string {
	if e == nil {
		return "TOTPEngine{<nil>}"
	}
	return fmt.Sprintf("TOTPEngine{issuer=%q alg=%s period=%ds digits=%d}", e.issuer, e.alg, TOTPPeriodSeconds, TOTPDigits)
}

// GoString implements [fmt.GoStringer] and emits only non-secret configuration.
func (e *TOTPEngine) GoString() string {
	return e.String()
}

// LogValue implements [slog.LogValuer] and emits only non-secret TOTP metadata.
func (e *TOTPEngine) LogValue() slog.Value {
	if e == nil {
		return slog.StringValue("TOTPEngine{<nil>}")
	}
	return slog.GroupValue(
		slog.String("issuer", e.issuer),
		slog.String("algorithm", e.alg.String()),
		slog.Int64("period_seconds", TOTPPeriodSeconds),
		slog.Int("digits", TOTPDigits),
	)
}

func (e *TOTPEngine) ensureReady(ctx context.Context) error {
	if e == nil || e.schemaRing == nil {
		return fmt.Errorf("%w: totp engine is not initialized", domain.ErrFailedPrecondition)
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("totp operation canceled: %w", err)
		}
	}
	return nil
}

func computeTOTPCode(alg TOTPAlgorithm, secret []byte, counter uint64) string {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], counter)

	var hashFn func() hash.Hash
	switch alg {
	case TOTPAlgSHA256:
		hashFn = sha256.New
	case TOTPAlgSHA512:
		hashFn = sha512.New
	default:
		hashFn = sha1.New
	}

	mac := hmac.New(hashFn, secret)
	_, _ = mac.Write(buf[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	binCode := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])

	otp := binCode % totpModulus
	return fmt.Sprintf("%06d", otp)
}

func isSixDigitASCII(s string) bool {
	if len(s) != TOTPDigits {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func formatOTPAuthURI(issuer, accountLabel, base32Secret string, alg TOTPAlgorithm) string {
	label := url.PathEscape(issuer) + ":" + url.PathEscape(accountLabel)
	q := url.Values{}
	q.Set("secret", base32Secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", alg.String())
	q.Set("digits", strconv.Itoa(TOTPDigits))
	q.Set("period", strconv.FormatInt(TOTPPeriodSeconds, 10))
	return "otpauth://totp/" + label + "?" + q.Encode()
}
