// SPDX-License-Identifier: BSD-3-Clause

package crypto_test

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"testing"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("crypto/rand.Read(%d): %v", n, err)
	}
	return buf
}

func TestOpaqueTokensSHA384AndUUIDv7Rejection(t *testing.T) {
	t.Parallel()

	kinds := []uacrypto.OpaqueTokenKind{
		uacrypto.TokenKindRefresh,
		uacrypto.TokenKindEmailVerification,
		uacrypto.TokenKindEmailChange,
		uacrypto.TokenKindPasswordReset,
		uacrypto.TokenKindGroupInvitation,
		uacrypto.TokenKindMFAChallenge,
	}

	seen := make(map[string]struct{}, len(kinds))
	for _, kind := range kinds {
		t.Run(kind.String(), func(t *testing.T) {
			if !kind.IsValid() {
				t.Fatalf("expected kind %s to be valid", kind)
			}
			tok, err := uacrypto.GenerateOpaqueToken(kind)
			if err != nil {
				t.Fatalf("GenerateOpaqueToken(%s): %v", kind, err)
			}
			if _, dup := seen[tok.Plaintext]; dup {
				t.Fatalf("duplicate opaque token generated for %s", kind)
			}
			seen[tok.Plaintext] = struct{}{}

			rawBytes, decErr := base64.RawURLEncoding.DecodeString(tok.Plaintext)
			if decErr != nil {
				t.Fatalf("token is not valid base64url: %v", decErr)
			}
			if len(rawBytes) < sharedcrypto.MinOpaqueTokenBytes {
				t.Fatalf("decoded token entropy = %d bytes, want >= %d", len(rawBytes), sharedcrypto.MinOpaqueTokenBytes)
			}

			digestBytes := tok.DigestBytes()
			if len(digestBytes) != sharedcrypto.TokenHashSize {
				t.Fatalf("SHA-384 digest length = %d, want %d", len(digestBytes), sharedcrypto.TokenHashSize)
			}

			rehashed, hashErr := uacrypto.HashOpaqueToken(tok.Plaintext)
			if hashErr != nil {
				t.Fatalf("HashOpaqueToken(%s): %v", kind, hashErr)
			}
			if rehashed != tok.Digest {
				t.Fatalf("HashOpaqueToken digest mismatch for %s", kind)
			}

			if !uacrypto.VerifyOpaqueToken(tok.Plaintext, digestBytes) {
				t.Fatalf("VerifyOpaqueToken(%s) returned false for valid token", kind)
			}
			// Flip one bit in digest and confirm rejection.
			tampered := append([]byte(nil), digestBytes...)
			tampered[0] ^= 0x01
			if uacrypto.VerifyOpaqueToken(tok.Plaintext, tampered) {
				t.Fatalf("VerifyOpaqueToken(%s) accepted tampered digest", kind)
			}
			if uacrypto.VerifyOpaqueToken(tok.Plaintext, digestBytes[:32]) {
				t.Fatalf("VerifyOpaqueToken(%s) accepted truncated 32-byte digest", kind)
			}
		})
	}

	// Reject unsupported token kind.
	if _, err := uacrypto.GenerateOpaqueToken("UNKNOWN"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("GenerateOpaqueToken(UNKNOWN) error = %v, want ErrInvalidArgument", err)
	}

	// Reject UUIDv7 strings, short tokens (< 256 bits), and malformed base64url inputs.
	uidV7, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7(): %v", err)
	}
	short16 := base64.RawURLEncoding.EncodeToString(randomBytes(t, 16))
	for name, bad := range map[string]string{
		"empty":          "",
		"uuidv7_string":  uidV7.String(),
		"short_128_bits": short16,
		"invalid_b64":    "***not-base64url***",
	} {
		if _, hashErr := uacrypto.HashOpaqueToken(bad); !errors.Is(hashErr, uacrypto.ErrInvalidToken) {
			t.Fatalf("HashOpaqueToken(%s) error = %v, want ErrInvalidToken", name, hashErr)
		}
		if uacrypto.VerifyOpaqueToken(bad, make([]byte, sharedcrypto.TokenHashSize)) {
			t.Fatalf("VerifyOpaqueToken(%s) unexpectedly matched", name)
		}
	}
}

func TestBlindIndexerEmailScopesRotationAndArt17Replacement(t *testing.T) {
	t.Parallel()

	kekHex := hex.EncodeToString(randomBytes(t, 64))
	bidxMasterV1 := randomBytes(t, sharedcrypto.BlindIndexKeySize)
	bidxMasterV2 := randomBytes(t, sharedcrypto.BlindIndexKeySize)

	encCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(kekHex),
		BlindIndexKey: sharedcfg.NewSecret(hex.EncodeToString(bidxMasterV1)),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	}

	indexer, err := uacrypto.NewBlindIndexerFromConfig(encCfg, 1)
	if err != nil {
		t.Fatalf("NewBlindIndexerFromConfig(): %v", err)
	}
	defer indexer.Zeroize()

	ver, ok := indexer.ActiveVersion()
	if !ok || ver != 1 {
		t.Fatalf("ActiveVersion() = (%d, %v), want (1, true)", ver, ok)
	}

	// Email normalization: case-insensitive + whitespace-trimmed produce identical 48-byte HMAC-SHA-384.
	idx1, err := indexer.ComputeUserEmail("  Alice.Mendel@PrincessPink.EXAMPLE  ")
	if err != nil {
		t.Fatalf("ComputeUserEmail(1): %v", err)
	}
	idx2, err := indexer.ComputeUserEmail("alice.mendel@princesspink.example")
	if err != nil {
		t.Fatalf("ComputeUserEmail(2): %v", err)
	}
	if len(idx1.Bytes()) != sharedcrypto.BlindIndexSize {
		t.Fatalf("email_bidx length = %d, want %d", len(idx1.Bytes()), sharedcrypto.BlindIndexSize)
	}
	if !bytes.Equal(idx1.Bytes(), idx2.Bytes()) {
		t.Fatal("normalized email variants must produce identical email_bidx digests")
	}

	// Column isolation: users.email_bidx vs email_change_tokens.new_email_bidx derive distinct subkeys.
	changeIdx, err := indexer.ComputeEmailChange("alice.mendel@princesspink.example")
	if err != nil {
		t.Fatalf("ComputeEmailChange(): %v", err)
	}
	if bytes.Equal(idx1.Bytes(), changeIdx.Bytes()) {
		t.Fatal("users.email_bidx and email_change_tokens.new_email_bidx must be domain-separated")
	}

	// Session user_agent_hash is deterministic and 48 bytes.
	ua1, err := indexer.HashUserAgent("  Mozilla/5.0 (X11; Linux x86_64)  ")
	if err != nil {
		t.Fatalf("HashUserAgent(1): %v", err)
	}
	ua2, err := indexer.HashUserAgent("Mozilla/5.0 (X11; Linux x86_64)")
	if err != nil {
		t.Fatalf("HashUserAgent(2): %v", err)
	}
	if ua1 != ua2 {
		t.Fatal("HashUserAgent() must be deterministic after whitespace trim")
	}

	// Zero-downtime rotation: rotate v1 -> v2 and verify Lookup*Candidates returns both v2 and v1.
	if rotErr := indexer.Rotate(sharedcrypto.BlindIndexKeyEntry{
		Version: 2,
		Status:  sharedcrypto.KeyStatusActive,
		Key:     bidxMasterV2,
	}); rotErr != nil {
		t.Fatalf("indexer.Rotate(v2): %v", rotErr)
	}
	userCandidates, err := indexer.LookupUserEmailCandidates("alice.mendel@princesspink.example")
	if err != nil {
		t.Fatalf("LookupUserEmailCandidates(): %v", err)
	}
	if len(userCandidates) != 2 || userCandidates[0].KeyVersion != 2 || userCandidates[1].KeyVersion != 1 {
		t.Fatalf("unexpected user candidates after rotation: %+v", userCandidates)
	}
	if !bytes.Equal(userCandidates[1].Bytes(), idx1.Bytes()) {
		t.Fatal("legacy v1 candidate did not match pre-rotation email_bidx")
	}

	changeCandidates, err := indexer.LookupEmailChangeCandidates("alice.mendel@princesspink.example")
	if err != nil {
		t.Fatalf("LookupEmailChangeCandidates(): %v", err)
	}
	if len(changeCandidates) != 2 || !bytes.Equal(changeCandidates[1].Bytes(), changeIdx.Bytes()) {
		t.Fatalf("unexpected email-change candidates after rotation: %+v", changeCandidates)
	}

	// Empty email rejected.
	if _, emptyErr := indexer.ComputeUserEmail("   "); !errors.Is(emptyErr, domain.ErrInvalidArgument) {
		t.Fatalf("ComputeUserEmail(empty) error = %v, want ErrInvalidArgument", emptyErr)
	}

	// Config constructor rejects KEK == BIDX_KEY (ADR-0024 independence rule).
	sameKeyCfg := sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(kekHex),
		BlindIndexKey: sharedcfg.NewSecret(kekHex),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
		TLSRequirePQ:  true,
	}
	if _, sameErr := uacrypto.NewBlindIndexerFromConfig(sameKeyCfg, 1); !errors.Is(sameErr, sharedcfg.ErrInvalidValue) {
		t.Fatalf("NewBlindIndexerFromConfig(KEK==BIDX) error = %v, want ErrInvalidValue", sameErr)
	}

	// Direct constructor validates non-nil ring.
	ring, err := sharedcrypto.NewBlindIndexRing(sharedcrypto.BlindIndexKeyEntry{
		Version: 1,
		Status:  sharedcrypto.KeyStatusActive,
		Key:     bidxMasterV1,
	})
	if err != nil {
		t.Fatalf("NewBlindIndexRing(): %v", err)
	}
	defer ring.Zeroize()
	directIndexer, err := uacrypto.NewBlindIndexer(ring)
	if err != nil {
		t.Fatalf("NewBlindIndexer(): %v", err)
	}
	if _, directErr := directIndexer.ComputeUserEmail("bob@princesspink.example"); directErr != nil {
		t.Fatalf("directIndexer.ComputeUserEmail(): %v", directErr)
	}

	// GDPR Art. 17 48-byte CSPRNG email_bidx replacement produces distinct unmatchable digests.
	erased1, err := uacrypto.GenerateErasedEmailBlindIndex()
	if err != nil {
		t.Fatalf("GenerateErasedEmailBlindIndex(1): %v", err)
	}
	erased2, err := uacrypto.GenerateErasedEmailBlindIndex()
	if err != nil {
		t.Fatalf("GenerateErasedEmailBlindIndex(2): %v", err)
	}
	var zeroBidx [sharedcrypto.BlindIndexSize]byte
	if erased1 == zeroBidx || erased2 == zeroBidx || erased1 == erased2 || bytes.Equal(erased1[:], idx1.Bytes()) {
		t.Fatal("Art. 17 CSPRNG email_bidx replacements must be non-zero, unique, and never match real email digests")
	}
}
