// SPDX-License-Identifier: BSD-3-Clause

package crypto_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

func newTestSchemaRing(t *testing.T) *sharedcrypto.KeyRing {
	t.Helper()
	dek, err := sharedcrypto.GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK(): %v", err)
	}
	defer sharedcrypto.ZeroBytes(dek)

	ring, err := sharedcrypto.NewKeyRing(sharedcrypto.KeyEntry{
		Version:   1,
		Algorithm: sharedcrypto.AlgAES256GCM,
		Status:    sharedcrypto.KeyStatusActive,
		DEK:       dek,
	})
	if err != nil {
		t.Fatalf("NewKeyRing(): %v", err)
	}
	t.Cleanup(ring.Zeroize)
	return ring
}

func defaultTestArgon2Config() svccfg.Argon2Config {
	return svccfg.Argon2Config{
		MemoryKiB:     svccfg.MinArgon2MemoryKiB,
		Time:          svccfg.MinArgon2Time,
		Parallelism:   svccfg.MinArgon2Parallelism,
		SaltLength:    svccfg.MinArgon2SaltLength,
		KeyLength:     svccfg.MinArgon2KeyLength,
		MaxConcurrent: 4,
	}
}

func TestNewPasswordHasherEnforcesOWASPBounds(t *testing.T) {
	t.Parallel()

	ring := newTestSchemaRing(t)
	base := defaultTestArgon2Config()

	cases := []struct {
		name    string
		mutate  func(*svccfg.Argon2Config)
		ring    *sharedcrypto.KeyRing
		wantErr error
	}{
		{
			name:    "memory_below_64_mib",
			mutate:  func(c *svccfg.Argon2Config) { c.MemoryKiB = 65535 },
			ring:    ring,
			wantErr: uacrypto.ErrWeakPasswordParams,
		},
		{
			name:    "time_below_3",
			mutate:  func(c *svccfg.Argon2Config) { c.Time = 2 },
			ring:    ring,
			wantErr: uacrypto.ErrWeakPasswordParams,
		},
		{
			name:    "parallelism_below_2",
			mutate:  func(c *svccfg.Argon2Config) { c.Parallelism = 1 },
			ring:    ring,
			wantErr: uacrypto.ErrWeakPasswordParams,
		},
		{
			name:    "salt_below_16",
			mutate:  func(c *svccfg.Argon2Config) { c.SaltLength = 15 },
			ring:    ring,
			wantErr: uacrypto.ErrWeakPasswordParams,
		},
		{
			name:    "key_below_32",
			mutate:  func(c *svccfg.Argon2Config) { c.KeyLength = 31 },
			ring:    ring,
			wantErr: uacrypto.ErrWeakPasswordParams,
		},
		{
			name:    "max_concurrent_zero",
			mutate:  func(c *svccfg.Argon2Config) { c.MaxConcurrent = 0 },
			ring:    ring,
			wantErr: uacrypto.ErrWeakPasswordParams,
		},
		{
			name:    "nil_schema_ring",
			mutate:  func(*svccfg.Argon2Config) {},
			ring:    nil,
			wantErr: domain.ErrInvalidArgument,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := base
			tc.mutate(&cfg)
			if _, err := uacrypto.NewPasswordHasher(cfg, tc.ring); !errors.Is(err, tc.wantErr) {
				t.Fatalf("NewPasswordHasher(%s) error = %v, want %v", tc.name, err, tc.wantErr)
			}
		})
	}
}

func TestPasswordHasherSealVerifyRehashTamperAndDummy(t *testing.T) {
	t.Parallel()

	ring := newTestSchemaRing(t)
	hasher, err := uacrypto.NewPasswordHasher(defaultTestArgon2Config(), ring)
	if err != nil {
		t.Fatalf("NewPasswordHasher(): %v", err)
	}

	userA, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID(A): %v", err)
	}
	userB, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID(B): %v", err)
	}

	// Passwords longer than bcrypt's 72-byte limit must not truncate.
	longPassword := strings.Repeat("lineage-passphrase-", 5) + "tail-A"
	longPasswordDifferentTail := strings.Repeat("lineage-passphrase-", 5) + "tail-B"

	sealed, err := hasher.HashPassword(context.Background(), userA, longPassword)
	if err != nil {
		t.Fatalf("HashPassword(): %v", err)
	}
	if _, envErr := sharedcrypto.InspectEnvelope(sealed); envErr != nil {
		t.Fatalf("sealed password hash is not valid ppenc1: %v", envErr)
	}
	if bytes.Contains(sealed, []byte("argon2id")) || bytes.Contains(sealed, []byte(longPassword)) {
		t.Fatal("plaintext argon2id PHC string or password leaked into password_hash_enc")
	}

	// Correct password verifies with NeedsRehash == false.
	res, err := hasher.VerifyPassword(context.Background(), userA, longPassword, sealed)
	if err != nil {
		t.Fatalf("VerifyPassword(correct): %v", err)
	}
	if !res.Matched || res.NeedsRehash {
		t.Fatalf("VerifyPassword(correct) = %+v, want {Matched:true NeedsRehash:false}", res)
	}

	// Constant-time mismatch cases (including >72 byte tail difference).
	for name, wrongPW := range map[string]string{
		"different_password": "completely-wrong-password",
		"single_char_diff":   longPassword[:len(longPassword)-1] + "X",
		"beyond_72_bytes":    longPasswordDifferentTail,
	} {
		mismatchRes, mismatchErr := hasher.VerifyPassword(context.Background(), userA, wrongPW, sealed)
		if mismatchErr != nil {
			t.Fatalf("VerifyPassword(%s) unexpected error: %v", name, mismatchErr)
		}
		if mismatchRes.Matched || mismatchRes.NeedsRehash {
			t.Fatalf("VerifyPassword(%s) = %+v, want false/false", name, mismatchRes)
		}
	}

	// Row-swap AAD tamper detection: ciphertext sealed for userA must fail under userB.
	if _, swapErr := hasher.VerifyPassword(context.Background(), userB, longPassword, sealed); !errors.Is(swapErr, sharedcrypto.ErrCiphertextTampered) {
		t.Fatalf("row-swap VerifyPassword(userB) error = %v, want ErrCiphertextTampered", swapErr)
	}

	// Parameter upgrade triggers transparent NeedsRehash == true.
	upgradedCfg := defaultTestArgon2Config()
	upgradedCfg.Time = svccfg.MinArgon2Time + 1
	upgradedHasher, err := uacrypto.NewPasswordHasher(upgradedCfg, ring)
	if err != nil {
		t.Fatalf("NewPasswordHasher(upgraded): %v", err)
	}
	rehashRes, err := upgradedHasher.VerifyPassword(context.Background(), userA, longPassword, sealed)
	if err != nil {
		t.Fatalf("upgraded VerifyPassword(): %v", err)
	}
	if !rehashRes.Matched || !rehashRes.NeedsRehash {
		t.Fatalf("upgraded VerifyPassword() = %+v, want {Matched:true NeedsRehash:true}", rehashRes)
	}

	// Schema DEK rotation also triggers NeedsRehash == true on v1-sealed password_hash_enc.
	dekV2, err := sharedcrypto.GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK(v2): %v", err)
	}
	defer sharedcrypto.ZeroBytes(dekV2)
	if rotErr := ring.Rotate(sharedcrypto.KeyEntry{
		Version:   2,
		Algorithm: sharedcrypto.AlgAES256GCM,
		Status:    sharedcrypto.KeyStatusActive,
		DEK:       dekV2,
	}); rotErr != nil {
		t.Fatalf("ring.Rotate(v2): %v", rotErr)
	}
	dekRehashRes, err := hasher.VerifyPassword(context.Background(), userA, longPassword, sealed)
	if err != nil {
		t.Fatalf("post-DEK-rotation VerifyPassword(): %v", err)
	}
	if !dekRehashRes.Matched || !dekRehashRes.NeedsRehash {
		t.Fatalf("post-DEK-rotation VerifyPassword() = %+v, want {Matched:true NeedsRehash:true}", dekRehashRes)
	}

	// Unknown email_bidx dummy-hash execution path succeeds on normal, empty, and oversized candidates.
	for _, candidate := range []string{"unknown-account-password", "", strings.Repeat("x", uacrypto.MaxPasswordBytes+128)} {
		if dummyErr := hasher.VerifyDummy(context.Background(), candidate); dummyErr != nil {
			t.Fatalf("VerifyDummy() unexpected error: %v", dummyErr)
		}
	}

	// GDPR Art. 17 tombstone password cannot verify against any candidate and rejects row swaps.
	tombstone, err := hasher.SealTombstonePassword(context.Background(), userA)
	if err != nil {
		t.Fatalf("SealTombstonePassword(): %v", err)
	}
	if _, tombErr := hasher.VerifyPassword(context.Background(), userA, longPassword, tombstone); !errors.Is(tombErr, uacrypto.ErrInvalidPasswordHash) {
		t.Fatalf("VerifyPassword(tombstone) error = %v, want ErrInvalidPasswordHash", tombErr)
	}
	if _, tombSwapErr := hasher.VerifyPassword(context.Background(), userB, longPassword, tombstone); !errors.Is(tombSwapErr, sharedcrypto.ErrCiphertextTampered) {
		t.Fatalf("VerifyPassword(tombstone, userB) error = %v, want ErrCiphertextTampered", tombSwapErr)
	}

	// Reject empty and oversized passwords cleanly.
	if _, emptyErr := hasher.HashPassword(context.Background(), userA, ""); !errors.Is(emptyErr, domain.ErrInvalidArgument) {
		t.Fatalf("HashPassword(empty) error = %v, want ErrInvalidArgument", emptyErr)
	}
	if _, bigErr := hasher.HashPassword(context.Background(), userA, strings.Repeat("a", uacrypto.MaxPasswordBytes+1)); !errors.Is(bigErr, domain.ErrInvalidArgument) {
		t.Fatalf("HashPassword(oversized) error = %v, want ErrInvalidArgument", bigErr)
	}
}

func TestPHCEncodeParseValidation(t *testing.T) {
	t.Parallel()

	ring := newTestSchemaRing(t)
	hasher, err := uacrypto.NewPasswordHasher(defaultTestArgon2Config(), ring)
	if err != nil {
		t.Fatalf("NewPasswordHasher(): %v", err)
	}

	phc, err := hasher.HashPHC(context.Background(), "My-Valid-Passphrase-2026!")
	if err != nil {
		t.Fatalf("HashPHC(): %v", err)
	}
	if !strings.HasPrefix(phc, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Fatalf("unexpected PHC prefix: %q", phc)
	}
	parsed, err := uacrypto.ParsePHC(phc)
	if err != nil {
		t.Fatalf("ParsePHC(): %v", err)
	}
	defer parsed.Zeroize()

	reencoded, err := uacrypto.EncodePHC(parsed)
	if err != nil {
		t.Fatalf("EncodePHC(): %v", err)
	}
	if reencoded != phc {
		t.Fatalf("EncodePHC round-trip mismatch:\ngot  %q\nwant %q", reencoded, phc)
	}

	malformedCases := []struct {
		name string
		raw  string
	}{
		{name: "empty", raw: ""},
		{name: "no_leading_dollar", raw: "argon2id$v=19$m=65536,t=3,p=2$aaaa$bbbb"},
		{name: "wrong_variant", raw: "$argon2i$v=19$m=65536,t=3,p=2$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		{name: "wrong_version", raw: "$argon2id$v=18$m=65536,t=3,p=2$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		{name: "dos_memory_param", raw: "$argon2id$v=19$m=99999999,t=3,p=2$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		{name: "invalid_base64_salt", raw: "$argon2id$v=19$m=65536,t=3,p=2$***invalid***$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		{name: "short_salt", raw: "$argon2id$v=19$m=65536,t=3,p=2$AAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		{name: "short_hash", raw: "$argon2id$v=19$m=65536,t=3,p=2$AAAAAAAAAAAAAAAAAAAAAA$AAAA"},
		{name: "missing_segments", raw: "$argon2id$v=19$m=65536,t=3,p=2"},
	}

	for _, tc := range malformedCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, parseErr := uacrypto.ParsePHC(tc.raw); !errors.Is(parseErr, uacrypto.ErrInvalidPasswordHash) {
				t.Fatalf("ParsePHC(%s) error = %v, want ErrInvalidPasswordHash", tc.name, parseErr)
			}
		})
	}
}

func TestPasswordHasherConcurrentRaceSafety(t *testing.T) {
	t.Parallel()

	ring := newTestSchemaRing(t)
	cfg := defaultTestArgon2Config()
	cfg.MaxConcurrent = 2
	hasher, err := uacrypto.NewPasswordHasher(cfg, ring)
	if err != nil {
		t.Fatalf("NewPasswordHasher(): %v", err)
	}

	userID, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID(): %v", err)
	}
	sealed, err := hasher.HashPassword(context.Background(), userID, "concurrent-pw")
	if err != nil {
		t.Fatalf("HashPassword(): %v", err)
	}

	const workers = 4
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if idx%2 == 0 {
				res, verErr := hasher.VerifyPassword(context.Background(), userID, "concurrent-pw", sealed)
				if verErr != nil || !res.Matched {
					errCh <- errors.New("concurrent VerifyPassword failed")
				}
			} else {
				if dummyErr := hasher.VerifyDummy(context.Background(), "unknown-pw"); dummyErr != nil {
					errCh <- dummyErr
				}
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for workerErr := range errCh {
		t.Fatalf("concurrent worker failed: %v", workerErr)
	}
}
