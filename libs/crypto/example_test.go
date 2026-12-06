// SPDX-License-Identifier: BSD-3-Clause

package crypto_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/ladrost/princesspink/libs/crypto"
)

func ExampleNewKeyRing() {
	ctx := context.Background()
	dek, err := crypto.GenerateDEK()
	if err != nil {
		panic(err)
	}

	ring, err := crypto.NewKeyRing(crypto.KeyEntry{
		Version:   1,
		Algorithm: crypto.AlgAES256GCM,
		Status:    crypto.KeyStatusActive,
		DEK:       dek,
	})
	if err != nil {
		panic(err)
	}
	defer ring.Zeroize()

	aad := crypto.ColumnAAD("user_admin", "users", "email_enc", "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")
	ciphertext, err := ring.Seal(ctx, aad, []byte("alice@example.org"))
	if err != nil {
		panic(err)
	}

	plaintext, err := ring.Open(ctx, aad, ciphertext)
	if err != nil {
		panic(err)
	}

	wrongRow := crypto.ColumnAAD("user_admin", "users", "email_enc", "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c")
	_, swapErr := ring.Open(ctx, wrongRow, ciphertext)

	fmt.Println(string(plaintext))
	fmt.Println(errors.Is(swapErr, crypto.ErrCiphertextTampered))
	// Output:
	// alice@example.org
	// true
}

func ExampleSealJSONField() {
	ctx := context.Background()
	dek, err := crypto.GenerateDEK()
	if err != nil {
		panic(err)
	}
	ring, err := crypto.NewKeyRing(crypto.KeyEntry{
		Version:   1,
		Algorithm: crypto.AlgXChaCha20Poly1305,
		Status:    crypto.KeyStatusActive,
		DEK:       dek,
	})
	if err != nil {
		panic(err)
	}
	defer ring.Zeroize()

	baseAAD := crypto.ColumnAAD("user_admin", "groups", "simulation_config", "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")
	wrapped, err := crypto.SealJSONField(ctx, ring, baseAAD, "/gm_private_notes", "Campaign secret")
	if err != nil {
		panic(err)
	}

	var note string
	if err = crypto.OpenJSONField(ctx, ring, baseAAD, "/gm_private_notes", wrapped, &note); err != nil {
		panic(err)
	}

	swapErr := crypto.OpenJSONField(ctx, ring, baseAAD, "/other_field", wrapped, &note)
	fmt.Println(crypto.IsSealedJSONField(wrapped), note, errors.Is(swapErr, crypto.ErrCiphertextTampered))
	// Output:
	// true Campaign secret true
}

func ExampleBlindIndex() {
	masterKey, err := crypto.GenerateBlindIndexKey()
	if err != nil {
		panic(err)
	}
	scope := crypto.BlindIndexScope{Schema: "user_admin", Table: "users", Column: "email"}

	a, err := crypto.BlindIndex(masterKey, 1, scope, "  Alice@Example.ORG ", crypto.NormalizeEmail)
	if err != nil {
		panic(err)
	}
	b, err := crypto.BlindIndex(masterKey, 1, scope, "alice@example.org", crypto.NormalizeEmail)
	if err != nil {
		panic(err)
	}

	fmt.Println(len(a), crypto.EqualDigest(a[:], b[:]))
	// Output:
	// 48 true
}

func ExampleGenerateOpaqueToken() {
	raw, encoded, digest, err := crypto.GenerateOpaqueToken(crypto.MinOpaqueTokenBytes)
	if err != nil {
		panic(err)
	}

	fmt.Println(len(raw), len(digest), crypto.VerifyOpaqueTokenString(encoded, digest[:]))
	// Output:
	// 32 48 true
}

func ExampleWrapDEK() {
	kek, err := crypto.GenerateKEKPair()
	if err != nil {
		panic(err)
	}
	dek, err := crypto.GenerateDEK()
	if err != nil {
		panic(err)
	}

	ctxInfo := []byte("user_admin|kv:1")
	wrapped, err := crypto.WrapDEK(kek.PublicKey(), dek, ctxInfo)
	if err != nil {
		panic(err)
	}
	unwrapped, err := crypto.UnwrapDEK(kek, wrapped, ctxInfo)
	if err != nil {
		panic(err)
	}

	fmt.Println(bytes.Equal(dek, unwrapped))
	// Output:
	// true
}

func ExampleGenerateMLDSASigner() {
	signer, err := crypto.GenerateMLDSASigner(crypto.SigAlgMLDSA65, "jwt-2026-12")
	if err != nil {
		panic(err)
	}

	token, err := signer.SignJWS([]byte(`{"sub":"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b","role":"PLAYER"}`))
	if err != nil {
		panic(err)
	}
	payload, err := signer.Verifier().VerifyJWS(token)
	if err != nil {
		panic(err)
	}

	fmt.Println(signer.Algorithm(), string(payload))
	// Output:
	// ML-DSA-65 {"sub":"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b","role":"PLAYER"}
}

func ExampleSealStreamBytes() {
	ctx := context.Background()
	dek, err := crypto.GenerateDEK()
	if err != nil {
		panic(err)
	}

	aad := []byte("egg_reserve|0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")
	sealed, err := crypto.SealStreamBytes(ctx, dek, aad, []byte("encrypted-sqlite-blob-artifact"))
	if err != nil {
		panic(err)
	}
	opened, err := crypto.OpenStreamBytes(ctx, dek, aad, sealed)
	if err != nil {
		panic(err)
	}

	fmt.Println(string(opened))
	// Output:
	// encrypted-sqlite-blob-artifact
}
