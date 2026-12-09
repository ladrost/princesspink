// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"errors"

	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

const (
	// SchemaName is the isolated PostgreSQL 19+ schema owned by user-admin and
	// bound into every column AAD and blind-index scope (ADR-0024).
	SchemaName = "user_admin"

	// Placeholder emitted by fmt.Stringer, fmt.GoStringer, and slog.LogValuer
	// implementations whenever secret fields are formatted.
	redactedPlaceholder = "[REDACTED]"
)

var (
	// ErrUserKeyShredded indicates that a user's per-user PII DEK in
	// user_admin.user_erasure_keys has been permanently crypto-shredded under
	// GDPR Art. 17 (ADR-0025). It aliases [domain.ErrUserKeyShredded] so
	// transport and service layers match either sentinel identically.
	ErrUserKeyShredded = domain.ErrUserKeyShredded

	// ErrWeakPasswordParams indicates that Argon2id configuration parameters
	// fall below OWASP security minimums or valid concurrency limits (ADR-0010).
	ErrWeakPasswordParams = errors.New("user-admin crypto: argon2id parameters below OWASP minimum")

	// ErrInvalidPasswordHash indicates that a stored PHC Argon2id password hash
	// string is malformed, uses an unsupported variant or version, or violates
	// safety bounds.
	ErrInvalidPasswordHash = errors.New("user-admin crypto: invalid argon2id password hash")

	// ErrDisallowedPIIColumn indicates an attempt to encrypt or decrypt a
	// (table, column) coordinate outside the closed ADR-0025 per-user direct
	// PII column allow-list.
	ErrDisallowedPIIColumn = errors.New("user-admin crypto: column is not in the per-user PII allow-list")

	// ErrInvalidToken indicates that an access JWT or opaque security token is
	// structurally malformed, carries invalid or disallowed claims, or fails
	// cryptographic verification.
	ErrInvalidToken = errors.New("user-admin crypto: invalid security token")

	// ErrTokenExpired indicates that an access JWT has passed its exp claim.
	ErrTokenExpired = errors.New("user-admin crypto: access token expired")

	// ErrTokenNotYetValid indicates that an access JWT's iat or mfa_at claim
	// lies in the future beyond permitted clock skew.
	ErrTokenNotYetValid = errors.New("user-admin crypto: access token not yet valid")

	// ErrUnknownKeyID indicates that a JWT protected header references a kid
	// absent from active and non-expired overlapping verification keys.
	ErrUnknownKeyID = errors.New("user-admin crypto: unknown or expired signing key id")

	// ErrAlgorithmMismatch indicates that a JWT's alg header is unsupported or
	// does not match the algorithm bound to the referenced kid.
	ErrAlgorithmMismatch = errors.New("user-admin crypto: jwt algorithm mismatch")

	// ErrInvalidTOTPCode indicates that a candidate RFC 6238 TOTP code is
	// malformed or does not match within the permitted +/-1 time-step window.
	ErrInvalidTOTPCode = errors.New("user-admin crypto: invalid totp verification code")

	// ErrTOTPReplay indicates that a valid RFC 6238 TOTP code corresponds to a
	// time step at or before last_used_timestep and was rejected to prevent
	// replay attacks (ADR-0010).
	ErrTOTPReplay = errors.New("user-admin crypto: totp code already used for this or an earlier timestep")

	// ErrInvalidWebAuthn indicates that a WebAuthn registration attestation,
	// assertion response, COSE public key, challenge, origin, RP ID, or
	// authenticator flag check failed validation.
	ErrInvalidWebAuthn = errors.New("user-admin crypto: invalid webauthn credential or assertion")

	// ErrWebAuthnCloneDetected indicates that a WebAuthn authenticator's
	// reported sign_count failed to advance monotonically past the stored
	// non-zero counter, signaling a potentially cloned authenticator.
	ErrWebAuthnCloneDetected = errors.New("user-admin crypto: webauthn sign_count did not advance monotonically")

	// ErrInvalidRecoveryCode indicates that a candidate MFA backup recovery
	// code is malformed or does not match any stored recovery code for the user.
	ErrInvalidRecoveryCode = errors.New("user-admin crypto: invalid mfa recovery code")

	// ErrRecoveryCodeAlreadyUsed indicates that a matching MFA backup recovery
	// code has already been burned (used_at is non-nil).
	ErrRecoveryCodeAlreadyUsed = errors.New("user-admin crypto: mfa recovery code already used")
)
