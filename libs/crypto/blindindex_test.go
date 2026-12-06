// SPDX-License-Identifier: BSD-3-Clause

package crypto_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/ladrost/princesspink/libs/crypto"
)

func mustGenerateBidxKey(t *testing.T) []byte {
	t.Helper()
	key, err := crypto.GenerateBlindIndexKey()
	if err != nil {
		t.Fatalf("GenerateBlindIndexKey: %v", err)
	}
	return key
}

func TestBlindIndexDeterminismNormalizationAndScopeIsolation(t *testing.T) {
	t.Parallel()

	masterKey := mustGenerateBidxKey(t)
	emailScope := crypto.BlindIndexScope{Schema: "user_admin", Table: "users", Column: "email"}
	presetScope := crypto.BlindIndexScope{Schema: "gamification", Table: "gm_campaign_presets", Column: "name"}

	cases := []struct {
		name      string
		scope     crypto.BlindIndexScope
		mode      crypto.NormalizeMode
		a         string
		b         string
		wantEqual bool
	}{
		{
			name:      "email-case-and-whitespace",
			scope:     emailScope,
			mode:      crypto.NormalizeEmail,
			a:         "  Alice.Smith@Example.ORG \t",
			b:         "alice.smith@example.org",
			wantEqual: true,
		},
		{
			name:      "email-unicode-nfc-vs-nfd",
			scope:     emailScope,
			mode:      crypto.NormalizeEmail,
			a:         "caf\u00e9@example.org",
			b:         "CAFE\u0301@EXAMPLE.ORG",
			wantEqual: true,
		},
		{
			name:      "email-distinct",
			scope:     emailScope,
			mode:      crypto.NormalizeEmail,
			a:         "alice@example.org",
			b:         "bob@example.org",
			wantEqual: false,
		},
		{
			name:      "text-collapse-whitespace-and-nfc",
			scope:     presetScope,
			mode:      crypto.NormalizeText,
			a:         "  House   of\t\nVale\u0301n  ",
			b:         "house of val\u00e9n",
			wantEqual: true,
		},
		{
			name:      "none-exact-case-sensitive",
			scope:     emailScope,
			mode:      crypto.NormalizeNone,
			a:         "Alice",
			b:         "alice",
			wantEqual: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			da, err := crypto.BlindIndex(masterKey, 1, tc.scope, tc.a, tc.mode)
			if err != nil {
				t.Fatalf("BlindIndex(a): %v", err)
			}
			db, err := crypto.BlindIndex(masterKey, 1, tc.scope, tc.b, tc.mode)
			if err != nil {
				t.Fatalf("BlindIndex(b): %v", err)
			}
			var zeroDigest [crypto.BlindIndexSize]byte
			if da == zeroDigest || db == zeroDigest {
				t.Fatalf("expected non-zero 48-byte HMAC-SHA-384 blind indexes")
			}
			gotEqual := crypto.EqualDigest(da[:], db[:])
			if gotEqual != tc.wantEqual {
				t.Fatalf("EqualDigest(%q, %q) = %v, want %v", tc.a, tc.b, gotEqual, tc.wantEqual)
			}
		})
	}

	// Identical normalized input across different column scopes produces distinct blind indexes.
	d1, err := crypto.BlindIndex(masterKey, 1, emailScope, "shared-value", crypto.NormalizeText)
	if err != nil {
		t.Fatalf("BlindIndex scope 1: %v", err)
	}
	d2, err := crypto.BlindIndex(masterKey, 1, presetScope, "shared-value", crypto.NormalizeText)
	if err != nil {
		t.Fatalf("BlindIndex scope 2: %v", err)
	}
	if crypto.EqualDigest(d1[:], d2[:]) {
		t.Fatalf("expected distinct blind indexes across different scopes")
	}

	// Short master key (<48 bytes) rejected.
	if _, err = crypto.BlindIndex(bytes.Repeat([]byte{0x01}, 32), 1, emailScope, "a@b.org", crypto.NormalizeEmail); !errors.Is(err, crypto.ErrInvalidKey) {
		t.Fatalf("short blind-index key: got %v, want ErrInvalidKey", err)
	}
}

func TestBlindIndexRingRotationAndRedaction(t *testing.T) {
	t.Parallel()

	k1 := mustGenerateBidxKey(t)
	k2 := mustGenerateBidxKey(t)
	scope := crypto.BlindIndexScope{Schema: "user_admin", Table: "users", Column: "email"}

	entry1 := crypto.BlindIndexKeyEntry{Version: 1, Status: crypto.KeyStatusActive, Key: k1}
	if !strings.Contains(entry1.String(), "[REDACTED]") || !strings.Contains(fmt.Sprintf("%#v", entry1), "[REDACTED]") {
		t.Fatalf("expected redacted BlindIndexKeyEntry: %s", entry1.String())
	}
	var logBuf bytes.Buffer
	slog.New(slog.NewTextHandler(&logBuf, nil)).InfoContext(context.Background(), "bidx", slog.Any("entry", entry1))
	if !strings.Contains(logBuf.String(), "[REDACTED]") {
		t.Fatalf("expected [REDACTED] in log: %s", logBuf.String())
	}

	ring, err := crypto.NewBlindIndexRing(entry1)
	if err != nil {
		t.Fatalf("NewBlindIndexRing: %v", err)
	}

	resV1, err := ring.Compute(scope, "Player@Example.org", crypto.NormalizeEmail)
	if err != nil || resV1.KeyVersion != 1 || len(resV1.Bytes()) != crypto.BlindIndexSize {
		t.Fatalf("Compute v1: res=%+v err=%v", resV1, err)
	}

	if err = ring.Rotate(crypto.BlindIndexKeyEntry{Version: 2, Status: crypto.KeyStatusActive, Key: k2}); err != nil {
		t.Fatalf("Rotate to v2: %v", err)
	}
	activeVer, ok := ring.ActiveVersion()
	if !ok || activeVer != 2 {
		t.Fatalf("ActiveVersion: got (%d,%v), want (2,true)", activeVer, ok)
	}

	candidates, err := ring.ComputeAllActiveAndLegacy(scope, "  player@example.org ", crypto.NormalizeEmail)
	if err != nil {
		t.Fatalf("ComputeAllActiveAndLegacy: %v", err)
	}
	if len(candidates) != 2 || candidates[0].KeyVersion != 2 || candidates[1].KeyVersion != 1 {
		t.Fatalf("unexpected candidates ordering: %+v", candidates)
	}
	if !crypto.EqualDigest(candidates[1].Bytes(), resV1.Bytes()) {
		t.Fatalf("legacy v1 candidate did not match pre-rotation blind index")
	}

	// Retire v1 and confirm it is no longer returned or callable.
	if err = ring.Retire(1); err != nil {
		t.Fatalf("Retire v1: %v", err)
	}
	if _, err = ring.ComputeWithVersion(1, scope, "player@example.org", crypto.NormalizeEmail); !errors.Is(err, crypto.ErrKeyRetired) {
		t.Fatalf("ComputeWithVersion(retired): got %v, want ErrKeyRetired", err)
	}
	afterRetire, err := ring.ComputeAllActiveAndLegacy(scope, "player@example.org", crypto.NormalizeEmail)
	if err != nil || len(afterRetire) != 1 || afterRetire[0].KeyVersion != 2 {
		t.Fatalf("candidates after retire: got=%+v err=%v", afterRetire, err)
	}

	ring.Zeroize()
	if _, err = ring.Compute(scope, "player@example.org", crypto.NormalizeEmail); !errors.Is(err, crypto.ErrNoActiveKey) {
		t.Fatalf("Compute after Zeroize: got %v, want ErrNoActiveKey", err)
	}
}

func TestOpaqueTokensAndSHA384Helpers(t *testing.T) {
	t.Parallel()

	raw, encoded, digest, err := crypto.GenerateOpaqueToken(crypto.MinOpaqueTokenBytes)
	if err != nil {
		t.Fatalf("GenerateOpaqueToken: %v", err)
	}
	if len(raw) != crypto.MinOpaqueTokenBytes {
		t.Fatalf("unexpected token size: got %d, want %d", len(raw), crypto.MinOpaqueTokenBytes)
	}
	var zeroDigest [crypto.TokenHashSize]byte
	if digest == zeroDigest {
		t.Fatalf("expected non-zero SHA-384 token digest")
	}
	if !crypto.VerifyOpaqueToken(raw, digest[:]) {
		t.Fatalf("VerifyOpaqueToken failed on valid token")
	}
	if !crypto.VerifyOpaqueTokenString(encoded, digest[:]) {
		t.Fatalf("VerifyOpaqueTokenString failed on valid encoded token")
	}

	mutated := bytes.Clone(raw)
	mutated[0] ^= 0xFF
	if crypto.VerifyOpaqueToken(mutated, digest[:]) {
		t.Fatalf("VerifyOpaqueToken succeeded on mutated token")
	}
	if crypto.VerifyOpaqueToken(raw, digest[:32]) {
		t.Fatalf("VerifyOpaqueToken succeeded on truncated digest")
	}

	// Reject < 256-bit tokens.
	if _, _, _, err = crypto.GenerateOpaqueToken(16); !errors.Is(err, crypto.ErrInvalidKey) {
		t.Fatalf("short GenerateOpaqueToken: got %v, want ErrInvalidKey", err)
	}
	if _, err = crypto.HashOpaqueToken([]byte("too-short")); !errors.Is(err, crypto.ErrInvalidKey) {
		t.Fatalf("short HashOpaqueToken: got %v, want ErrInvalidKey", err)
	}

	// SHA-384 helpers parity.
	data := []byte("princesspink-scientific-dataset")
	hex1 := crypto.SHA384Hex(data)
	hex2, err := crypto.SHA384ReaderHex(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("SHA384ReaderHex: %v", err)
	}
	if len(hex1) != 96 || hex1 != hex2 {
		t.Fatalf("SHA-384 hex mismatch: %q vs %q", hex1, hex2)
	}
}
