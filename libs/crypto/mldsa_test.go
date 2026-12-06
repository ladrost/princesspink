// SPDX-License-Identifier: BSD-3-Clause

package crypto_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/ladrost/princesspink/libs/crypto"
)

func TestMLDSASignVerifyPEMAndSeedRoundTrip(t *testing.T) {
	t.Parallel()

	for _, alg := range []crypto.SignatureAlgorithm{crypto.SigAlgMLDSA65, crypto.SigAlgMLDSA87} {
		t.Run(alg.String(), func(t *testing.T) {
			signer, err := crypto.GenerateMLDSASigner(alg, "kid-"+strings.ToLower(alg.String()))
			if err != nil {
				t.Fatalf("GenerateMLDSASigner: %v", err)
			}

			msg := []byte("princesspink-fips-204-payload")
			sig, err := signer.Sign(msg, "ctx-test")
			if err != nil {
				t.Fatalf("Sign: %v", err)
			}
			if err = signer.Verifier().Verify(msg, sig, "ctx-test"); err != nil {
				t.Fatalf("Verify valid: %v", err)
			}

			// Deterministic signing reproduces identical signature.
			det1, err := signer.SignDeterministic(msg, "ctx-det")
			if err != nil {
				t.Fatalf("SignDeterministic(1): %v", err)
			}
			det2, err := signer.SignDeterministic(msg, "ctx-det")
			if err != nil {
				t.Fatalf("SignDeterministic(2): %v", err)
			}
			if !bytes.Equal(det1, det2) {
				t.Fatalf("SignDeterministic outputs differed")
			}
			if err = signer.Verifier().Verify(msg, det1, "ctx-det"); err != nil {
				t.Fatalf("Verify deterministic: %v", err)
			}

			// Seed round-trip.
			seed := signer.Seed()
			fromSeed, err := crypto.NewMLDSASignerFromSeed(alg, signer.KeyID(), seed)
			if err != nil {
				t.Fatalf("NewMLDSASignerFromSeed: %v", err)
			}
			if !bytes.Equal(fromSeed.Verifier().PublicKeyBytes(), signer.Verifier().PublicKeyBytes()) {
				t.Fatalf("public key mismatch after seed reconstruction")
			}

			// PKCS#8 and PKIX PEM round-trip.
			privPEM, err := signer.MarshalPEM()
			if err != nil {
				t.Fatalf("MarshalPEM(private): %v", err)
			}
			pubPEM, err := signer.Verifier().MarshalPEM()
			if err != nil {
				t.Fatalf("MarshalPEM(public): %v", err)
			}
			parsedSigner, err := crypto.ParseMLDSASignerPEM(privPEM, signer.KeyID())
			if err != nil {
				t.Fatalf("ParseMLDSASignerPEM: %v", err)
			}
			parsedVerifier, err := crypto.ParseMLDSAVerifierPEM(pubPEM, signer.KeyID())
			if err != nil {
				t.Fatalf("ParseMLDSAVerifierPEM: %v", err)
			}
			if parsedSigner.Algorithm() != alg || parsedVerifier.Algorithm() != alg {
				t.Fatalf("algorithm mismatch after PEM round-trip")
			}
			if err = parsedVerifier.Verify(msg, sig, "ctx-test"); err != nil {
				t.Fatalf("Verify with PEM verifier: %v", err)
			}

			// Negative cases: context mismatch, tampered message, tampered sig, wrong key.
			if err = parsedVerifier.Verify(msg, sig, "wrong-ctx"); !errors.Is(err, crypto.ErrInvalidSignature) {
				t.Errorf("wrong context: got %v, want ErrInvalidSignature", err)
			}
			if err = parsedVerifier.Verify([]byte("tampered"), sig, "ctx-test"); !errors.Is(err, crypto.ErrInvalidSignature) {
				t.Errorf("tampered msg: got %v, want ErrInvalidSignature", err)
			}
			badSig := bytes.Clone(sig)
			badSig[len(badSig)/2] ^= 0x80
			if err = parsedVerifier.Verify(msg, badSig, "ctx-test"); !errors.Is(err, crypto.ErrInvalidSignature) {
				t.Errorf("tampered sig: got %v, want ErrInvalidSignature", err)
			}

			otherSigner, err := crypto.GenerateMLDSASigner(alg, "other")
			if err != nil {
				t.Fatalf("GenerateMLDSASigner(other): %v", err)
			}
			if err = otherSigner.Verifier().Verify(msg, sig, "ctx-test"); !errors.Is(err, crypto.ErrInvalidSignature) {
				t.Errorf("wrong key: got %v, want ErrInvalidSignature", err)
			}

			// Redaction check.
			if !strings.Contains(signer.String(), "[REDACTED]") || !strings.Contains(fmt.Sprintf("%#v", signer), "[REDACTED]") {
				t.Fatalf("MLDSASigner did not redact: %s", signer.String())
			}
			var logBuf bytes.Buffer
			slog.New(slog.NewTextHandler(&logBuf, nil)).InfoContext(context.Background(), "mldsa", slog.Any("signer", signer))
			if !strings.Contains(logBuf.String(), "[REDACTED]") {
				t.Fatalf("MLDSASigner LogValue did not redact: %s", logBuf.String())
			}
		})
	}
}

func TestMLDSAJWSAndOverlappingKeyRotation(t *testing.T) {
	t.Parallel()

	s1, err := crypto.GenerateMLDSASigner(crypto.SigAlgMLDSA65, "jwt-2026-12-a")
	if err != nil {
		t.Fatalf("GenerateMLDSASigner s1: %v", err)
	}
	s2, err := crypto.GenerateMLDSASigner(crypto.SigAlgMLDSA87, "jwt-2026-12-b")
	if err != nil {
		t.Fatalf("GenerateMLDSASigner s2: %v", err)
	}

	set, err := crypto.NewMLDSAVerifierSet(s1.Verifier(), s2.Verifier())
	if err != nil {
		t.Fatalf("NewMLDSAVerifierSet: %v", err)
	}

	claims1 := []byte(`{"sub":"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b","role":"PLAYER"}`)
	tok1, err := s1.SignJWS(claims1)
	if err != nil {
		t.Fatalf("SignJWS s1: %v", err)
	}
	claims2 := []byte(`{"sub":"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c","role":"SCIENTIST"}`)
	tok2, err := s2.SignJWS(claims2)
	if err != nil {
		t.Fatalf("SignJWS s2: %v", err)
	}

	gotKid1, gotClaims1, err := set.VerifyJWS(tok1)
	if err != nil || gotKid1 != "jwt-2026-12-a" || !bytes.Equal(gotClaims1, claims1) {
		t.Fatalf("VerifyJWS(tok1): kid=%q claims=%q err=%v", gotKid1, gotClaims1, err)
	}
	gotKid2, gotClaims2, err := set.VerifyJWS(tok2)
	if err != nil || gotKid2 != "jwt-2026-12-b" || !bytes.Equal(gotClaims2, claims2) {
		t.Fatalf("VerifyJWS(tok2): kid=%q claims=%q err=%v", gotKid2, gotClaims2, err)
	}

	// Algorithm-confusion rejection: forge header claiming ML-DSA-87 with s1's kid.
	parts := strings.Split(tok1, ".")
	forgedHdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"ML-DSA-87","kid":"jwt-2026-12-a","typ":"JWT"}`))
	forgedTok := forgedHdr + "." + parts[1] + "." + parts[2]
	if _, _, err = set.VerifyJWS(forgedTok); !errors.Is(err, crypto.ErrInvalidSignature) {
		t.Errorf("alg confusion: got %v, want ErrInvalidSignature", err)
	}

	// Tampered payload rejected.
	forgedPayload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b","role":"SYSTEM_ADMIN"}`))
	if _, _, err = set.VerifyJWS(parts[0] + "." + forgedPayload + "." + parts[2]); !errors.Is(err, crypto.ErrInvalidSignature) {
		t.Errorf("tampered payload: got %v, want ErrInvalidSignature", err)
	}

	// Removing old kid rejects old tokens.
	set.Remove("jwt-2026-12-a")
	if _, _, err = set.VerifyJWS(tok1); !errors.Is(err, crypto.ErrInvalidSignature) {
		t.Errorf("removed kid: got %v, want ErrInvalidSignature", err)
	}
}

func TestMLDSASQLiteDatasetManifestVerification(t *testing.T) {
	t.Parallel()

	signer, err := crypto.GenerateMLDSASigner(crypto.SigAlgMLDSA65, "build-ref-2026")
	if err != nil {
		t.Fatalf("GenerateMLDSASigner: %v", err)
	}

	datasetBytes := []byte("simulated-reference-sqlite-curve-content-v1")
	manifest := crypto.SQLiteDatasetManifest{
		DatasetKey:        "desire_reference_curves",
		SemanticVersion:   "1.0.0",
		SchemaVersion:     "1",
		ContentSHA384:     crypto.SHA384Hex(datasetBytes),
		SigningKeyID:      "build-ref-2026",
		ScientificSources: "WHO-2025;Kinsey-2024",
		BuiltAt:           "2026-12-06T00:00:00Z",
	}

	sig, err := crypto.SignManifest(signer, manifest)
	if err != nil {
		t.Fatalf("SignManifest: %v", err)
	}
	if err = crypto.VerifyManifestAndContent(signer.Verifier(), manifest, sig, bytes.NewReader(datasetBytes)); err != nil {
		t.Fatalf("VerifyManifestAndContent valid: %v", err)
	}

	// Tampered content bytes fail SHA-384 digest verification.
	if err = crypto.VerifyManifestAndContent(signer.Verifier(), manifest, sig, bytes.NewReader([]byte("tampered-curves"))); !errors.Is(err, crypto.ErrInvalidSignature) {
		t.Errorf("tampered dataset content: got %v, want ErrInvalidSignature", err)
	}

	// Tampered manifest metadata fails ML-DSA verification.
	tamperedManifest := manifest
	tamperedManifest.SemanticVersion = "1.0.1"
	if err = crypto.VerifyManifest(signer.Verifier(), tamperedManifest, sig); !errors.Is(err, crypto.ErrInvalidSignature) {
		t.Errorf("tampered manifest metadata: got %v, want ErrInvalidSignature", err)
	}
}
