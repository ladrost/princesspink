// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"fmt"
	"log/slog"

	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

// OpaqueTokenKind identifies the security purpose of an opaque >= 256-bit
// crypto/rand token stored strictly as a 48-byte SHA-384 digest in
// user_admin.* (ADR-0007, ADR-0010, ADR-0024, ADR-0025).
type OpaqueTokenKind string

const (
	// TokenKindRefresh identifies rotating session refresh cookies stored in
	// user_admin.sessions.refresh_token_hash.
	TokenKindRefresh OpaqueTokenKind = "REFRESH"

	// TokenKindEmailVerification identifies single-use account verification
	// tokens stored in user_admin.email_verification_tokens.token_hash.
	//nolint:gosec // G101: Typed enum category label, not a hardcoded credential or secret.
	TokenKindEmailVerification OpaqueTokenKind = "EMAIL_VERIFICATION"

	// TokenKindEmailChange identifies single-use GDPR Art. 16 email
	// rectification tokens stored in user_admin.email_change_tokens.token_hash.
	TokenKindEmailChange OpaqueTokenKind = "EMAIL_CHANGE"

	// TokenKindPasswordReset identifies single-use password recovery tokens
	// stored in user_admin.password_reset_tokens.token_hash.
	TokenKindPasswordReset OpaqueTokenKind = "PASSWORD_RESET"

	// TokenKindGroupInvitation identifies GM-issued campaign invitation tokens
	// stored in user_admin.group_invitations.invite_token_hash.
	TokenKindGroupInvitation OpaqueTokenKind = "GROUP_INVITATION"

	// TokenKindMFAChallenge identifies short-lived pre-session MFA challenge
	// tokens issued between Login and VerifyMfa.
	TokenKindMFAChallenge OpaqueTokenKind = "MFA_CHALLENGE"
)

// IsValid reports whether k is one of the recognized opaque token categories.
func (k OpaqueTokenKind) IsValid() bool {
	switch k {
	case TokenKindRefresh,
		TokenKindEmailVerification,
		TokenKindEmailChange,
		TokenKindPasswordReset,
		TokenKindGroupInvitation,
		TokenKindMFAChallenge:
		return true
	default:
		return false
	}
}

// String returns the canonical uppercase identifier for k.
func (k OpaqueTokenKind) String() string {
	return string(k)
}

// OpaqueToken holds a freshly generated >= 256-bit crypto/rand security token
// alongside its 48-byte SHA-384 database digest (ADR-0007, ADR-0024).
//
// Never persist Plaintext in PostgreSQL or emit it to logs; persist strictly
// DigestBytes(). Formatting or logging OpaqueToken unconditionally redacts
// Plaintext and Digest.
type OpaqueToken struct {
	// Kind classifies the operational purpose of this security token.
	Kind OpaqueTokenKind

	// Plaintext is the unpadded base64url encoding of >= 32 crypto/rand bytes
	// delivered once to the caller/cookie/email channel.
	Plaintext string

	// Digest is the 48-byte SHA-384 digest stored in user_admin.* token_hash
	// BYTEA columns.
	Digest [sharedcrypto.TokenHashSize]byte
}

// DigestBytes returns a fresh 48-byte copy of t.Digest suitable for SQL BYTEA
// parameters.
func (t OpaqueToken) DigestBytes() []byte {
	out := make([]byte, sharedcrypto.TokenHashSize)
	copy(out, t.Digest[:])
	return out
}

// String implements [fmt.Stringer] and unconditionally redacts secret material.
func (t OpaqueToken) String() string {
	return fmt.Sprintf("OpaqueToken{kind=%s plaintext=%s digest=%s}", t.Kind, redactedPlaceholder, redactedPlaceholder)
}

// GoString implements [fmt.GoStringer] and unconditionally redacts secret material.
func (t OpaqueToken) GoString() string {
	return t.String()
}

// LogValue implements [slog.LogValuer] and emits only non-secret token category metadata.
func (t OpaqueToken) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("kind", t.Kind.String()),
		slog.String("plaintext", redactedPlaceholder),
		slog.String("digest", redactedPlaceholder),
	)
}

// GenerateOpaqueToken generates a cryptographically random 256-bit (32-byte)
// opaque token from crypto/rand (never UUIDv7) and returns its base64url
// encoding paired with its 48-byte SHA-384 digest (ADR-0007, ADR-0010, ADR-0024).
func GenerateOpaqueToken(kind OpaqueTokenKind) (OpaqueToken, error) {
	if !kind.IsValid() {
		return OpaqueToken{}, fmt.Errorf("%w: unsupported opaque token kind %q", domain.ErrInvalidArgument, kind)
	}
	raw, encoded, digest, err := sharedcrypto.GenerateOpaqueToken(sharedcrypto.MinOpaqueTokenBytes)
	if err != nil {
		return OpaqueToken{}, fmt.Errorf("generate %s opaque token: %w", kind, err)
	}
	sharedcrypto.ZeroBytes(raw)

	return OpaqueToken{
		Kind:      kind,
		Plaintext: encoded,
		Digest:    digest,
	}, nil
}

// HashOpaqueToken decodes an unpadded base64url opaque token produced by
// [GenerateOpaqueToken] and computes its 48-byte SHA-384 digest.
//
// Inputs shorter than 256 bits (32 decoded bytes), malformed base64url values,
// and UUIDv7 strings are rejected with [ErrInvalidToken].
func HashOpaqueToken(encoded string) ([sharedcrypto.TokenHashSize]byte, error) {
	digest, err := sharedcrypto.HashOpaqueTokenString(encoded)
	if err != nil {
		return [sharedcrypto.TokenHashSize]byte{}, fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}
	return digest, nil
}

// VerifyOpaqueToken hashes encoded with SHA-384 and compares it against
// expectedDigest (48 bytes) in constant time.
func VerifyOpaqueToken(encoded string, expectedDigest []byte) bool {
	return sharedcrypto.VerifyOpaqueTokenString(encoded, expectedDigest)
}
