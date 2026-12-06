// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"crypto/rand"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
)

const (
	// MinOpaqueTokenBytes is the minimum CSPRNG byte length (32 bytes / 256
	// bits) mandated for opaque session, refresh, CSRF, email-verification,
	// password-reset, and invitation tokens (ADR-0007, ADR-0010, ADR-0024).
	MinOpaqueTokenBytes = 32

	// TokenHashSize is the fixed SHA-384 digest length in bytes (48 bytes)
	// stored in PostgreSQL BYTEA token_hash columns (ADR-0024 §1 & §4).
	TokenHashSize = sha512.Size384
)

// GenerateOpaqueToken generates a cryptographically random opaque security
// token of byteLen bytes (minimum [MinOpaqueTokenBytes] = 32 bytes / 256 bits)
// using crypto/rand, returning the raw token bytes, its unpadded base64url
// encoding suitable for cookies/URLs, and its 48-byte SHA-384 hash for database
// storage (ADR-0007, ADR-0010, ADR-0024).
//
// Never persist raw or encoded token values in PostgreSQL or logs; persist only
// the returned 48-byte SHA-384 digest.
func GenerateOpaqueToken(byteLen int) (raw []byte, encoded string, digest [TokenHashSize]byte, err error) {
	if byteLen < MinOpaqueTokenBytes {
		return nil, "", digest, fmt.Errorf("opaque token length %d below minimum %d bytes: %w", byteLen, MinOpaqueTokenBytes, ErrInvalidKey)
	}
	raw = make([]byte, byteLen)
	if _, err = rand.Read(raw); err != nil {
		return nil, "", digest, fmt.Errorf("generate opaque token: %w", err)
	}
	encoded = base64.RawURLEncoding.EncodeToString(raw)
	digest = sha512.Sum384(raw)
	return raw, encoded, digest, nil
}

// HashOpaqueToken computes the 48-byte SHA-384 digest of a raw opaque token.
//
// Tokens shorter than [MinOpaqueTokenBytes] are rejected with [ErrInvalidKey]
// so low-entropy secrets cannot accidentally enter token_hash columns.
func HashOpaqueToken(rawToken []byte) ([TokenHashSize]byte, error) {
	if len(rawToken) < MinOpaqueTokenBytes {
		return [TokenHashSize]byte{}, fmt.Errorf("opaque token length %d below minimum %d bytes: %w", len(rawToken), MinOpaqueTokenBytes, ErrInvalidKey)
	}
	return sha512.Sum384(rawToken), nil
}

// HashOpaqueTokenString decodes an unpadded base64url opaque token produced by
// [GenerateOpaqueToken] and returns its 48-byte SHA-384 digest.
func HashOpaqueTokenString(encodedToken string) ([TokenHashSize]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(encodedToken)
	if err != nil {
		return [TokenHashSize]byte{}, fmt.Errorf("decode base64url opaque token: %w", ErrInvalidKey)
	}
	defer ZeroBytes(raw)
	return HashOpaqueToken(raw)
}

// VerifyOpaqueToken hashes rawToken with SHA-384 and compares it against
// expectedDigest in constant time.
func VerifyOpaqueToken(rawToken, expectedDigest []byte) bool {
	if len(expectedDigest) != TokenHashSize {
		return false
	}
	got, err := HashOpaqueToken(rawToken)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got[:], expectedDigest) == 1
}

// VerifyOpaqueTokenString decodes an unpadded base64url opaque token and
// verifies its SHA-384 digest against expectedDigest in constant time.
func VerifyOpaqueTokenString(encodedToken string, expectedDigest []byte) bool {
	if len(expectedDigest) != TokenHashSize {
		return false
	}
	got, err := HashOpaqueTokenString(encodedToken)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got[:], expectedDigest) == 1
}

// SHA384Digest returns the 48-byte SHA-384 digest of data.
func SHA384Digest(data []byte) [TokenHashSize]byte {
	return sha512.Sum384(data)
}

// SHA384Hex returns the lowercase 96-character hexadecimal SHA-384 digest of
// data (used for content_sha384 columns and scientific SQLite manifests).
func SHA384Hex(data []byte) string {
	sum := sha512.Sum384(data)
	return hex.EncodeToString(sum[:])
}

// SHA384ReaderHex streams r through SHA-384 and returns the lowercase
// 96-character hexadecimal digest without buffering the entire stream in
// memory.
func SHA384ReaderHex(r io.Reader) (string, error) {
	h := sha512.New384()
	if _, err := io.Copy(h, r); err != nil {
		return "", fmt.Errorf("hash reader with sha-384: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
