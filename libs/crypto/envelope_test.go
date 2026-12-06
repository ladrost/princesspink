// SPDX-License-Identifier: BSD-3-Clause

package crypto_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/ladrost/princesspink/libs/crypto"
)

func mustGenerateDEK(t *testing.T) []byte {
	t.Helper()
	dek, err := crypto.GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}
	return dek
}

func TestKeyRingSealOpenRoundTrip(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	algorithms := []crypto.Algorithm{crypto.AlgAES256GCM, crypto.AlgXChaCha20Poly1305}
	payloads := []struct {
		name string
		data []byte
	}{
		{name: "empty", data: []byte{}},
		{name: "single-byte", data: []byte{0x42}},
		{name: "utf8-email", data: []byte("alice.smith@example.org")},
		{name: "large-128kib", data: bytes.Repeat([]byte("ATCG-DIPLOID-SEQ"), 8192)},
	}

	for _, alg := range algorithms {
		ring, err := crypto.NewKeyRing(crypto.KeyEntry{
			Version:   1,
			Algorithm: alg,
			Status:    crypto.KeyStatusActive,
			DEK:       mustGenerateDEK(t),
		})
		if err != nil {
			t.Fatalf("NewKeyRing(%s): %v", alg, err)
		}

		aad := crypto.ColumnAAD("user_admin", "users", "email_enc", "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")

		for _, tc := range payloads {
			t.Run(alg.String()+"/"+tc.name, func(t *testing.T) {
				ct1, sealErr := ring.Seal(ctx, aad, tc.data)
				if sealErr != nil {
					t.Fatalf("Seal: %v", sealErr)
				}
				ct2, sealErr := ring.Seal(ctx, aad, tc.data)
				if sealErr != nil {
					t.Fatalf("Seal second: %v", sealErr)
				}
				if bytes.Equal(ct1, ct2) {
					t.Fatalf("expected randomized ciphertexts with distinct nonces")
				}

				hdr, inspectErr := crypto.InspectEnvelope(ct1)
				if inspectErr != nil {
					t.Fatalf("InspectEnvelope: %v", inspectErr)
				}
				if hdr.Version != crypto.EnvelopeVersion || hdr.Algorithm != alg || hdr.KeyVersion != 1 || hdr.NonceSize != alg.NonceSize() {
					t.Fatalf("unexpected header: %+v", hdr)
				}

				got, openErr := ring.Open(ctx, aad, ct1)
				if openErr != nil {
					t.Fatalf("Open: %v", openErr)
				}
				if !bytes.Equal(got, tc.data) {
					t.Fatalf("plaintext mismatch: got %d bytes, want %d bytes", len(got), len(tc.data))
				}
			})
		}
	}
}

func TestKeyRingAADSwapAndTamperRejection(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	for _, alg := range []crypto.Algorithm{crypto.AlgAES256GCM, crypto.AlgXChaCha20Poly1305} {
		t.Run(alg.String(), func(t *testing.T) {
			ring, err := crypto.NewKeyRing(
				crypto.KeyEntry{Version: 1, Algorithm: alg, Status: crypto.KeyStatusActive, DEK: mustGenerateDEK(t)},
				crypto.KeyEntry{Version: 2, Algorithm: alg, Status: crypto.KeyStatusDecryptOnly, DEK: mustGenerateDEK(t)},
			)
			if err != nil {
				t.Fatalf("NewKeyRing: %v", err)
			}

			origAAD := crypto.ScopedColumnAAD(
				"chat", "messages", "body_enc",
				"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b",
				"0193a8b2-0000-7000-8000-000000000001",
				"0193a8b2-0000-7000-8000-0000000000aa",
			)
			ct, err := ring.Seal(ctx, origAAD, []byte("hello guild"))
			if err != nil {
				t.Fatalf("Seal: %v", err)
			}

			swapCases := []struct {
				name string
				aad  crypto.AAD
			}{
				{
					name: "row-pk-swap",
					aad: crypto.ScopedColumnAAD(
						"chat", "messages", "body_enc",
						"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c",
						"0193a8b2-0000-7000-8000-000000000001",
						"0193a8b2-0000-7000-8000-0000000000aa",
					),
				},
				{
					name: "column-swap",
					aad: crypto.ScopedColumnAAD(
						"chat", "messages", "reason_enc",
						"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b",
						"0193a8b2-0000-7000-8000-000000000001",
						"0193a8b2-0000-7000-8000-0000000000aa",
					),
				},
				{
					name: "table-swap",
					aad: crypto.ScopedColumnAAD(
						"chat", "moderation_logs", "body_enc",
						"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b",
						"0193a8b2-0000-7000-8000-000000000001",
						"0193a8b2-0000-7000-8000-0000000000aa",
					),
				},
				{
					name: "schema-swap",
					aad: crypto.ScopedColumnAAD(
						"user_admin", "messages", "body_enc",
						"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b",
						"0193a8b2-0000-7000-8000-000000000001",
						"0193a8b2-0000-7000-8000-0000000000aa",
					),
				},
				{
					name: "channel-subscope-swap",
					aad: crypto.ScopedColumnAAD(
						"chat", "messages", "body_enc",
						"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b",
						"0193a8b2-0000-7000-8000-000000000002",
						"0193a8b2-0000-7000-8000-0000000000aa",
					),
				},
				{
					name: "extra-sender-swap",
					aad: crypto.ScopedColumnAAD(
						"chat", "messages", "body_enc",
						"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b",
						"0193a8b2-0000-7000-8000-000000000001",
						"0193a8b2-0000-7000-8000-0000000000bb",
					),
				},
				{
					name: "unscoped-mismatch",
					aad:  crypto.ColumnAAD("chat", "messages", "body_enc", "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b"),
				},
			}

			for _, sc := range swapCases {
				if _, openErr := ring.Open(ctx, sc.aad, ct); !errors.Is(openErr, crypto.ErrCiphertextTampered) {
					t.Errorf("%s: got err=%v, want ErrCiphertextTampered", sc.name, openErr)
				}
			}

			// Mutating key_version header byte to another valid key version (2) fails auth.
			swappedKV := bytes.Clone(ct)
			swappedKV[5] = 2
			if _, openErr := ring.Open(ctx, origAAD, swappedKV); !errors.Is(openErr, crypto.ErrCiphertextTampered) {
				t.Errorf("key_version tamper: got err=%v, want ErrCiphertextTampered", openErr)
			}

			// Mutating alg byte fails auth with ErrCiphertextTampered.
			swappedAlg := bytes.Clone(ct)
			if alg == crypto.AlgAES256GCM {
				swappedAlg[3] = uint8(crypto.AlgXChaCha20Poly1305)
			} else {
				swappedAlg[3] = uint8(crypto.AlgAES256GCM)
			}
			// Ensure ciphertext is long enough for both nonce sizes to test alg mismatch vs truncation.
			longCT, err := ring.Seal(ctx, origAAD, bytes.Repeat([]byte("A"), 64))
			if err != nil {
				t.Fatalf("Seal long: %v", err)
			}
			longCT[3] = swappedAlg[3]
			if _, openErr := ring.Open(ctx, origAAD, longCT); !errors.Is(openErr, crypto.ErrCiphertextTampered) {
				t.Errorf("alg tamper: got err=%v, want ErrCiphertextTampered", openErr)
			}

			// Flipping a bit in nonce, ciphertext body, and auth tag all fail auth.
			for _, pos := range []int{crypto.EnvelopeHeaderSize, crypto.EnvelopeHeaderSize + alg.NonceSize(), len(ct) - 1} {
				mutated := bytes.Clone(ct)
				mutated[pos] ^= 0x01
				if _, openErr := ring.Open(ctx, origAAD, mutated); !errors.Is(openErr, crypto.ErrCiphertextTampered) {
					t.Errorf("bit flip at %d: got err=%v, want ErrCiphertextTampered", pos, openErr)
				}
			}
		})
	}
}

func TestKeyRingSQLiteCellAADSwapRejection(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	ring, err := crypto.NewKeyRing(crypto.KeyEntry{
		Version:   1,
		Algorithm: crypto.AlgAES256GCM,
		Status:    crypto.KeyStatusActive,
		DEK:       mustGenerateDEK(t),
	})
	if err != nil {
		t.Fatalf("NewKeyRing: %v", err)
	}

	cell1 := crypto.SQLiteCellAAD("egg_reserve", "egg_cells", "haploid_dna_enc", "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b", "1")
	cell2 := crypto.SQLiteCellAAD("egg_reserve", "egg_cells", "haploid_dna_enc", "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b", "2")
	otherFemale := crypto.SQLiteCellAAD("egg_reserve", "egg_cells", "haploid_dna_enc", "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c", "1")

	ct, err := ring.Seal(ctx, cell1, []byte("HAPLOID-23-X"))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	got, err := ring.Open(ctx, cell1, ct)
	if err != nil || string(got) != "HAPLOID-23-X" {
		t.Fatalf("Open cell1: got=%q err=%v", got, err)
	}
	if _, err = ring.Open(ctx, cell2, ct); !errors.Is(err, crypto.ErrCiphertextTampered) {
		t.Errorf("cell swap: got %v, want ErrCiphertextTampered", err)
	}
	if _, err = ring.Open(ctx, otherFemale, ct); !errors.Is(err, crypto.ErrCiphertextTampered) {
		t.Errorf("entity swap: got %v, want ErrCiphertextTampered", err)
	}
}

func TestKeyRingZeroDowntimeRotationAndRetirement(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	ring, err := crypto.NewKeyRing(crypto.KeyEntry{
		Version:   1,
		Algorithm: crypto.AlgAES256GCM,
		Status:    crypto.KeyStatusActive,
		DEK:       mustGenerateDEK(t),
	})
	if err != nil {
		t.Fatalf("NewKeyRing: %v", err)
	}

	aad := crypto.ColumnAAD("user_admin", "users", "display_name_enc", "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")
	ctV1, err := ring.Seal(ctx, aad, []byte("Lady Elara"))
	if err != nil {
		t.Fatalf("Seal v1: %v", err)
	}

	needsReenc, err := ring.NeedsReencryption(ctV1)
	if err != nil || needsReenc {
		t.Fatalf("NeedsReencryption(ctV1) before rotation: got=%v err=%v, want false", needsReenc, err)
	}

	// Rotate to v2 using XChaCha20-Poly1305 to also prove algorithm agility.
	if err = ring.Rotate(crypto.KeyEntry{
		Version:   2,
		Algorithm: crypto.AlgXChaCha20Poly1305,
		Status:    crypto.KeyStatusActive,
		DEK:       mustGenerateDEK(t),
	}); err != nil {
		t.Fatalf("Rotate to v2: %v", err)
	}

	activeVer, ok := ring.ActiveVersion()
	if !ok || activeVer != 2 {
		t.Fatalf("ActiveVersion: got (%d, %v), want (2, true)", activeVer, ok)
	}

	// v1 remains readable as DECRYPT_ONLY while new writes use v2.
	plainV1, err := ring.Open(ctx, aad, ctV1)
	if err != nil || string(plainV1) != "Lady Elara" {
		t.Fatalf("Open v1 after rotation: got=%q err=%v", plainV1, err)
	}
	needsReenc, err = ring.NeedsReencryption(ctV1)
	if err != nil || !needsReenc {
		t.Fatalf("NeedsReencryption(ctV1) after rotation: got=%v err=%v, want true", needsReenc, err)
	}

	ctV2, err := ring.Seal(ctx, aad, []byte("Lady Elara II"))
	if err != nil {
		t.Fatalf("Seal v2: %v", err)
	}
	hdrV2, err := crypto.InspectEnvelope(ctV2)
	if err != nil || hdrV2.KeyVersion != 2 || hdrV2.Algorithm != crypto.AlgXChaCha20Poly1305 {
		t.Fatalf("InspectEnvelope(ctV2): got=%+v err=%v", hdrV2, err)
	}
	needsReenc, err = ring.NeedsReencryption(ctV2)
	if err != nil || needsReenc {
		t.Fatalf("NeedsReencryption(ctV2): got=%v err=%v, want false", needsReenc, err)
	}

	// Active key cannot be retired directly.
	if err = ring.Retire(2); !errors.Is(err, crypto.ErrInvalidKeyRing) {
		t.Fatalf("Retire active key: got %v, want ErrInvalidKeyRing", err)
	}

	// Retire v1; v1 ciphertext is rejected with ErrKeyRetired while v2 stays valid.
	if err = ring.Retire(1); err != nil {
		t.Fatalf("Retire v1: %v", err)
	}
	if _, err = ring.Open(ctx, aad, ctV1); !errors.Is(err, crypto.ErrKeyRetired) {
		t.Fatalf("Open retired v1: got %v, want ErrKeyRetired", err)
	}
	plainV2, err := ring.Open(ctx, aad, ctV2)
	if err != nil || string(plainV2) != "Lady Elara II" {
		t.Fatalf("Open v2 after v1 retirement: got=%q err=%v", plainV2, err)
	}

	// Zeroize invalidates all keys.
	ring.Zeroize()
	if _, err = ring.Seal(ctx, aad, []byte("after zeroize")); !errors.Is(err, crypto.ErrNoActiveKey) {
		t.Fatalf("Seal after Zeroize: got %v, want ErrNoActiveKey", err)
	}
	if _, err = ring.Open(ctx, aad, ctV2); !errors.Is(err, crypto.ErrKeyRetired) {
		t.Fatalf("Open after Zeroize: got %v, want ErrKeyRetired", err)
	}
}

func TestKeyRingConcurrentRace(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	ring, err := crypto.NewKeyRing(crypto.KeyEntry{
		Version:   1,
		Algorithm: crypto.AlgAES256GCM,
		Status:    crypto.KeyStatusActive,
		DEK:       mustGenerateDEK(t),
	})
	if err != nil {
		t.Fatalf("NewKeyRing: %v", err)
	}

	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			aad := crypto.ColumnAAD("character_registry", "characters", "name_enc", fmt.Sprintf("0193a8b2-0000-7000-8000-%012d", worker))
			for i := range 25 {
				msg := []byte(fmt.Sprintf("worker-%d-iter-%d", worker, i))
				ct, sealErr := ring.Seal(ctx, aad, msg)
				if sealErr != nil {
					t.Errorf("Seal: %v", sealErr)
					return
				}
				got, openErr := ring.Open(ctx, aad, ct)
				if openErr != nil {
					t.Errorf("Open: %v", openErr)
					return
				}
				if !bytes.Equal(got, msg) {
					t.Errorf("mismatch: got %q, want %q", got, msg)
					return
				}
			}
		}(g)
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		for v := uint16(2); v <= 5; v++ {
			if rotErr := ring.Rotate(crypto.KeyEntry{
				Version:   v,
				Algorithm: crypto.AlgAES256GCM,
				Status:    crypto.KeyStatusActive,
				DEK:       mustGenerateDEK(t),
			}); rotErr != nil {
				t.Errorf("Rotate(%d): %v", v, rotErr)
				return
			}
		}
	}()

	wg.Wait()
}

func TestKeyEntryRedactionAndValidation(t *testing.T) {
	t.Parallel()

	secretDEK := bytes.Repeat([]byte{0xAB}, crypto.DEKSize)
	entry := crypto.KeyEntry{
		Version:   1,
		Algorithm: crypto.AlgAES256GCM,
		Status:    crypto.KeyStatusActive,
		DEK:       secretDEK,
	}

	if strings.Contains(entry.String(), "ab") || !strings.Contains(entry.String(), "[REDACTED]") {
		t.Fatalf("unexpected String redaction: %s", entry.String())
	}
	if !strings.Contains(fmt.Sprintf("%#v", entry), "[REDACTED]") {
		t.Fatalf("unexpected GoString redaction: %#v", entry)
	}

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))
	logger.InfoContext(context.Background(), "ring", slog.Any("entry", entry))
	if !strings.Contains(logBuf.String(), "[REDACTED]") {
		t.Fatalf("expected [REDACTED] in log output: %s", logBuf.String())
	}

	// Validation error cases.
	if _, err := crypto.NewKeyRing(); !errors.Is(err, crypto.ErrInvalidKeyRing) {
		t.Errorf("empty ring: got %v, want ErrInvalidKeyRing", err)
	}
	if _, err := crypto.NewKeyRing(
		crypto.KeyEntry{Version: 1, Algorithm: crypto.AlgAES256GCM, Status: crypto.KeyStatusActive, DEK: mustGenerateDEK(t)},
		crypto.KeyEntry{Version: 2, Algorithm: crypto.AlgAES256GCM, Status: crypto.KeyStatusActive, DEK: mustGenerateDEK(t)},
	); !errors.Is(err, crypto.ErrInvalidKeyRing) {
		t.Errorf("multiple active: got %v, want ErrInvalidKeyRing", err)
	}
	if _, err := crypto.NewKeyRing(
		crypto.KeyEntry{Version: 1, Algorithm: crypto.AlgAES256GCM, Status: crypto.KeyStatusActive, DEK: []byte("short")},
	); !errors.Is(err, crypto.ErrInvalidKey) {
		t.Errorf("short dek: got %v, want ErrInvalidKey", err)
	}
	if _, err := crypto.ParseAlgorithm("AES_256_GCM"); err != nil {
		t.Errorf("ParseAlgorithm valid: %v", err)
	}
	if _, err := crypto.ParseAlgorithm("aes-128-cbc"); !errors.Is(err, crypto.ErrInvalidAlgorithm) {
		t.Errorf("ParseAlgorithm invalid: got %v, want ErrInvalidAlgorithm", err)
	}
	if _, err := crypto.ParseKeyStatus("decrypt_only"); err != nil {
		t.Errorf("ParseKeyStatus valid: %v", err)
	}
	if _, err := crypto.ParseKeyStatus("BOGUS"); !errors.Is(err, crypto.ErrInvalidKeyRing) {
		t.Errorf("ParseKeyStatus invalid: got %v, want ErrInvalidKeyRing", err)
	}

	// Invalid AAD injection tests.
	badAADs := []crypto.AAD{
		crypto.ColumnAAD("", "users", "email_enc", "pk"),
		crypto.ColumnAAD("user_admin", "users|bad", "email_enc", "pk"),
		crypto.ColumnAAD("user_admin", "users", "email_enc", "pk|injected"),
		crypto.ColumnAAD("user_admin", "users", "email_enc", "pk\x00nul"),
	}
	for _, bad := range badAADs {
		if err := bad.Validate(); !errors.Is(err, crypto.ErrInvalidAAD) {
			t.Errorf("expected ErrInvalidAAD for %+v, got %v", bad, err)
		}
	}

	// Canceled context fails cleanly.
	ring, err := crypto.NewKeyRing(entry)
	if err != nil {
		t.Fatalf("NewKeyRing: %v", err)
	}
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	aad := crypto.ColumnAAD("user_admin", "users", "email_enc", "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")
	if _, err = ring.Seal(canceledCtx, aad, []byte("x")); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled Seal: got %v, want context.Canceled", err)
	}
	if _, err = ring.Open(canceledCtx, aad, []byte("x")); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled Open: got %v, want context.Canceled", err)
	}
}
