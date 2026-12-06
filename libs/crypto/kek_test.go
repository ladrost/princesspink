// SPDX-License-Identifier: BSD-3-Clause

package crypto_test

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/mlkem"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/ladrost/princesspink/libs/crypto"
)

func TestHPKEHybridKEKWrapUnwrapRoundTrip(t *testing.T) {
	t.Parallel()

	kekPriv, err := crypto.GenerateKEKPair()
	if err != nil {
		t.Fatalf("GenerateKEKPair: %v", err)
	}
	dek := mustGenerateDEK(t)
	ctxInfo := []byte("user_admin|kv:1")

	wrapped, err := crypto.WrapDEK(kekPriv.PublicKey(), dek, ctxInfo)
	if err != nil {
		t.Fatalf("WrapDEK: %v", err)
	}
	unwrapped, err := crypto.UnwrapDEK(kekPriv, wrapped, ctxInfo)
	if err != nil {
		t.Fatalf("UnwrapDEK: %v", err)
	}
	if !bytes.Equal(unwrapped, dek) {
		t.Fatalf("unwrapped DEK mismatch")
	}

	// Wrap/unwrap 48-byte blind-index master key via WrapKey/UnwrapKey.
	bidxKey := mustGenerateBidxKey(t)
	wrappedBidx, err := crypto.WrapKey(kekPriv.PublicKey(), bidxKey, []byte("user_admin|bidx:1"))
	if err != nil {
		t.Fatalf("WrapKey(48B): %v", err)
	}
	unwrappedBidx, err := crypto.UnwrapKey(kekPriv, wrappedBidx, []byte("user_admin|bidx:1"))
	if err != nil || !bytes.Equal(unwrappedBidx, bidxKey) {
		t.Fatalf("UnwrapKey(48B): err=%v equal=%v", err, bytes.Equal(unwrappedBidx, bidxKey))
	}

	// Serialization round-trip for both public and private HPKE KEK keys.
	privBytes, err := kekPriv.Bytes()
	if err != nil {
		t.Fatalf("KEKPrivateKey.Bytes: %v", err)
	}
	pubBytes := kekPriv.PublicKey().Bytes()

	parsedPriv, err := crypto.ParseKEKPrivateKey(privBytes)
	if err != nil {
		t.Fatalf("ParseKEKPrivateKey: %v", err)
	}
	parsedPub, err := crypto.ParseKEKPublicKey(pubBytes)
	if err != nil {
		t.Fatalf("ParseKEKPublicKey: %v", err)
	}

	wrapped2, err := crypto.WrapDEK(parsedPub, dek, ctxInfo)
	if err != nil {
		t.Fatalf("WrapDEK(parsedPub): %v", err)
	}
	unwrapped2, err := crypto.UnwrapDEK(parsedPriv, wrapped2, ctxInfo)
	if err != nil || !bytes.Equal(unwrapped2, dek) {
		t.Fatalf("UnwrapDEK(parsedPriv): err=%v equal=%v", err, bytes.Equal(unwrapped2, dek))
	}
}

func TestKEKDeriveFromHexAndExplicitMLKEMComponents(t *testing.T) {
	t.Parallel()

	// Match deploy/local/init-secrets.sh 64-byte CSPRNG hex KEK format.
	seedBytes := make([]byte, 64)
	if _, err := rand.Read(seedBytes); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	hexSeed := "  " + hex.EncodeToString(seedBytes) + "\n"

	k1, err := crypto.DeriveKEKFromHex(hexSeed)
	if err != nil {
		t.Fatalf("DeriveKEKFromHex(1): %v", err)
	}
	k2, err := crypto.DeriveKEKPair(seedBytes)
	if err != nil {
		t.Fatalf("DeriveKEKPair(2): %v", err)
	}
	if !bytes.Equal(k1.PublicKey().Bytes(), k2.PublicKey().Bytes()) {
		t.Fatalf("derived hybrid KEK public keys should be deterministic")
	}

	// Assemble explicitly from stdlib crypto/mlkem + crypto/ecdh P-384.
	pqDK, err := mlkem.GenerateKey1024()
	if err != nil {
		t.Fatalf("mlkem.GenerateKey1024: %v", err)
	}
	p384Priv, err := ecdh.P384().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ecdh.P384.GenerateKey: %v", err)
	}

	hybridPriv, err := crypto.NewKEKPrivateKeyFromComponents(pqDK, p384Priv)
	if err != nil {
		t.Fatalf("NewKEKPrivateKeyFromComponents: %v", err)
	}
	hybridPub, err := crypto.NewKEKPublicKeyFromComponents(pqDK.EncapsulationKey(), p384Priv.PublicKey())
	if err != nil {
		t.Fatalf("NewKEKPublicKeyFromComponents: %v", err)
	}

	dek := mustGenerateDEK(t)
	ctxInfo := []byte("sqlite:egg_reserve|0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")
	wrapped, err := crypto.WrapDEK(hybridPub, dek, ctxInfo)
	if err != nil {
		t.Fatalf("WrapDEK(hybrid): %v", err)
	}
	unwrapped, err := crypto.UnwrapDEK(hybridPriv, wrapped, ctxInfo)
	if err != nil || !bytes.Equal(unwrapped, dek) {
		t.Fatalf("UnwrapDEK(hybrid): err=%v equal=%v", err, bytes.Equal(unwrapped, dek))
	}

	// Reject non-P384 curves (for example P-256).
	p256Priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ecdh.P256.GenerateKey: %v", err)
	}
	if _, err = crypto.NewKEKPrivateKeyFromComponents(pqDK, p256Priv); !errors.Is(err, crypto.ErrInvalidKey) {
		t.Fatalf("expected ErrInvalidKey for P-256 curve, got %v", err)
	}
}

func TestKEKTamperContextSwapWrongKeyAndRedaction(t *testing.T) {
	t.Parallel()

	kekA, err := crypto.GenerateKEKPair()
	if err != nil {
		t.Fatalf("GenerateKEKPair A: %v", err)
	}
	kekB, err := crypto.GenerateKEKPair()
	if err != nil {
		t.Fatalf("GenerateKEKPair B: %v", err)
	}

	dek := mustGenerateDEK(t)
	wrapped, err := crypto.WrapDEK(kekA.PublicKey(), dek, []byte("user_admin|kv:1"))
	if err != nil {
		t.Fatalf("WrapDEK: %v", err)
	}

	// Wrong KEK fails with ErrCiphertextTampered.
	if _, err = crypto.UnwrapDEK(kekB, wrapped, []byte("user_admin|kv:1")); !errors.Is(err, crypto.ErrCiphertextTampered) {
		t.Errorf("wrong KEK: got %v, want ErrCiphertextTampered", err)
	}

	// Swapped contextInfo (schema/key_version binding) fails with ErrCiphertextTampered.
	if _, err = crypto.UnwrapDEK(kekA, wrapped, []byte("chat|kv:1")); !errors.Is(err, crypto.ErrCiphertextTampered) {
		t.Errorf("context swap: got %v, want ErrCiphertextTampered", err)
	}

	// Bit flip in encapsulated key and ciphertext fail with ErrCiphertextTampered.
	for _, pos := range []int{12, len(wrapped) - 1} {
		mut := bytes.Clone(wrapped)
		mut[pos] ^= 0x01
		if _, err = crypto.UnwrapDEK(kekA, mut, []byte("user_admin|kv:1")); !errors.Is(err, crypto.ErrCiphertextTampered) {
			t.Errorf("bit flip at %d: got %v, want ErrCiphertextTampered", pos, err)
		}
	}

	// Redaction check.
	if !strings.Contains(kekA.String(), "[REDACTED]") || !strings.Contains(fmt.Sprintf("%#v", kekA), "[REDACTED]") {
		t.Fatalf("KEKPrivateKey did not redact: %s", kekA.String())
	}
	var logBuf bytes.Buffer
	slog.New(slog.NewTextHandler(&logBuf, nil)).InfoContext(context.Background(), "kek", slog.Any("kek", kekA))
	if !strings.Contains(logBuf.String(), "[REDACTED]") {
		t.Fatalf("KEKPrivateKey LogValue did not redact: %s", logBuf.String())
	}
}
