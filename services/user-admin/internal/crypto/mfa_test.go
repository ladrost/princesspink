// SPDX-License-Identifier: BSD-3-Clause

package crypto_test

import (
	"bytes"
	"context"
	stdcrypto "crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"strings"
	"testing"
	"time"

	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

func TestTOTPRFC6238VectorsEnrollmentWindowReplayAndRowSwap(t *testing.T) {
	t.Parallel()

	ring := newTestSchemaRing(t)

	// RFC 6238 Appendix B official test vectors (truncated to 6 digits, step=30s).
	rfcVectors := []struct {
		name   string
		alg    uacrypto.TOTPAlgorithm
		secret []byte
		unix   int64
		want6  string
	}{
		{
			name:   "sha1_t59",
			alg:    uacrypto.TOTPAlgSHA1,
			secret: []byte("12345678901234567890"),
			unix:   59,
			want6:  "287082",
		},
		{
			name:   "sha1_t1111111109",
			alg:    uacrypto.TOTPAlgSHA1,
			secret: []byte("12345678901234567890"),
			unix:   1111111109,
			want6:  "081804",
		},
		{
			name:   "sha256_t59",
			alg:    uacrypto.TOTPAlgSHA256,
			secret: []byte("12345678901234567890123456789012"),
			unix:   59,
			want6:  "119246",
		},
		{
			name:   "sha512_t59",
			alg:    uacrypto.TOTPAlgSHA512,
			secret: []byte("1234567890123456789012345678901234567890123456789012345678901234"),
			unix:   59,
			want6:  "693936",
		},
	}

	for _, tc := range rfcVectors {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			eng, err := uacrypto.NewTOTPEngine("PrincessPink", ring, uacrypto.WithTOTPAlgorithm(tc.alg))
			if err != nil {
				t.Fatalf("NewTOTPEngine(%s): %v", tc.alg, err)
			}
			got, step, err := eng.GenerateCode(tc.secret, time.Unix(tc.unix, 0).UTC())
			if err != nil {
				t.Fatalf("GenerateCode(): %v", err)
			}
			if got != tc.want6 || step != tc.unix/30 {
				t.Fatalf("GenerateCode(%s) = (%q, step=%d), want (%q, step=%d)", tc.name, got, step, tc.want6, tc.unix/30)
			}
		})
	}

	// Full enrollment, +/-1 skew window, replay rejection, and ppenc1 row-swap tamper detection.
	eng, err := uacrypto.NewTOTPEngine("PrincessPink", ring)
	if err != nil {
		t.Fatalf("NewTOTPEngine(): %v", err)
	}
	userA, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID(A): %v", err)
	}
	userB, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID(B): %v", err)
	}
	otherCredID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7(otherCred): %v", err)
	}

	enrolled, err := eng.Enroll(context.Background(), userA, uuid.Nil, "alice@princesspink.example")
	if err != nil {
		t.Fatalf("Enroll(): %v", err)
	}
	if _, envErr := sharedcrypto.InspectEnvelope(enrolled.EncryptedSecret); envErr != nil {
		t.Fatalf("encrypted_secret is not valid ppenc1: %v", envErr)
	}

	parsedURI, err := url.Parse(enrolled.OtpauthURI)
	if err != nil {
		t.Fatalf("url.Parse(otpauth): %v", err)
	}
	if parsedURI.Scheme != "otpauth" || parsedURI.Host != "totp" {
		t.Fatalf("unexpected otpauth URI: %q", enrolled.OtpauthURI)
	}
	secretB32 := parsedURI.Query().Get("secret")
	rawSecret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secretB32)
	if err != nil || len(rawSecret) != uacrypto.TOTPSecretBytes {
		t.Fatalf("decoded otpauth secret invalid: len=%d err=%v", len(rawSecret), err)
	}
	if bytes.Contains(enrolled.EncryptedSecret, rawSecret) {
		t.Fatal("raw TOTP secret leaked into encrypted_secret")
	}

	baseTime := time.Date(2026, 12, 9, 15, 0, 15, 0, time.UTC) // mid-step
	codeMinus2, _, err := eng.GenerateCode(rawSecret, baseTime.Add(-60*time.Second))
	if err != nil {
		t.Fatalf("GenerateCode(-2): %v", err)
	}
	codeMinus1, stepMinus1, err := eng.GenerateCode(rawSecret, baseTime.Add(-30*time.Second))
	if err != nil {
		t.Fatalf("GenerateCode(-1): %v", err)
	}
	codeCurr, stepCurr, err := eng.GenerateCode(rawSecret, baseTime)
	if err != nil {
		t.Fatalf("GenerateCode(0): %v", err)
	}
	codePlus1, stepPlus1, err := eng.GenerateCode(rawSecret, baseTime.Add(30*time.Second))
	if err != nil {
		t.Fatalf("GenerateCode(+1): %v", err)
	}
	codePlus2, _, err := eng.GenerateCode(rawSecret, baseTime.Add(60*time.Second))
	if err != nil {
		t.Fatalf("GenerateCode(+2): %v", err)
	}

	// Step -1 accepted on first use when lastUsedTimestep is nil.
	matchedStep, err := eng.VerifyCode(context.Background(), userA, enrolled.CredentialID, enrolled.EncryptedSecret, codeMinus1, nil, baseTime)
	if err != nil || matchedStep != stepMinus1 {
		t.Fatalf("VerifyCode(-1) = (%d, %v), want (%d, nil)", matchedStep, err, stepMinus1)
	}

	// Out-of-window codes (-2, +2) and malformed codes must be rejected with ErrInvalidTOTPCode.
	for name, badCode := range map[string]string{
		"step_minus_2": codeMinus2,
		"step_plus_2":  codePlus2,
		"too_short":    "12345",
		"non_digits":   "12ab56",
		"too_long":     "1234567",
	} {
		if _, badErr := eng.VerifyCode(context.Background(), userA, enrolled.CredentialID, enrolled.EncryptedSecret, badCode, nil, baseTime); !errors.Is(badErr, uacrypto.ErrInvalidTOTPCode) {
			t.Fatalf("VerifyCode(%s) error = %v, want ErrInvalidTOTPCode", name, badErr)
		}
	}

	// Step 0 succeeds and advances last_used_timestep to stepCurr.
	lastUsed := matchedStep
	matchedStep, err = eng.VerifyCode(context.Background(), userA, enrolled.CredentialID, enrolled.EncryptedSecret, codeCurr, &lastUsed, baseTime)
	if err != nil || matchedStep != stepCurr {
		t.Fatalf("VerifyCode(0) = (%d, %v), want (%d, nil)", matchedStep, err, stepCurr)
	}
	lastUsed = matchedStep

	// Replay rejection: re-submitting stepCurr (same step) OR stepMinus1 (older step) fails with ErrTOTPReplay.
	if _, repErr := eng.VerifyCode(context.Background(), userA, enrolled.CredentialID, enrolled.EncryptedSecret, codeCurr, &lastUsed, baseTime); !errors.Is(repErr, uacrypto.ErrTOTPReplay) {
		t.Fatalf("replay same step error = %v, want ErrTOTPReplay", repErr)
	}
	if _, repErr := eng.VerifyCode(context.Background(), userA, enrolled.CredentialID, enrolled.EncryptedSecret, codeMinus1, &lastUsed, baseTime); !errors.Is(repErr, uacrypto.ErrTOTPReplay) {
		t.Fatalf("replay older step error = %v, want ErrTOTPReplay", repErr)
	}
	// Even 30s later when codeCurr falls into the -1 skew slot, lastUsed == stepCurr must still block replay.
	if _, repErr := eng.VerifyCode(context.Background(), userA, enrolled.CredentialID, enrolled.EncryptedSecret, codeCurr, &lastUsed, baseTime.Add(30*time.Second)); !errors.Is(repErr, uacrypto.ErrTOTPReplay) {
		t.Fatalf("delayed replay in -1 slot error = %v, want ErrTOTPReplay", repErr)
	}

	// Advancing to step +1 succeeds cleanly.
	matchedStep, err = eng.VerifyCode(context.Background(), userA, enrolled.CredentialID, enrolled.EncryptedSecret, codePlus1, &lastUsed, baseTime)
	if err != nil || matchedStep != stepPlus1 {
		t.Fatalf("VerifyCode(+1) = (%d, %v), want (%d, nil)", matchedStep, err, stepPlus1)
	}

	// Row-swap and cross-user AAD tamper detection on encrypted_secret.
	if _, swapErr := eng.VerifyCode(context.Background(), userA, otherCredID, enrolled.EncryptedSecret, codeCurr, nil, baseTime); !errors.Is(swapErr, sharedcrypto.ErrCiphertextTampered) {
		t.Fatalf("row-swap VerifyCode(otherCredID) error = %v, want ErrCiphertextTampered", swapErr)
	}
	if _, swapErr := eng.VerifyCode(context.Background(), userB, enrolled.CredentialID, enrolled.EncryptedSecret, codeCurr, nil, baseTime); !errors.Is(swapErr, sharedcrypto.ErrCiphertextTampered) {
		t.Fatalf("user-swap VerifyCode(userB) error = %v, want ErrCiphertextTampered", swapErr)
	}
}

func buildCBORAttestationObject(t *testing.T, authData []byte) []byte {
	t.Helper()
	// Canonical CBOR map(3): {"fmt": "none", "attStmt": {}, "authData": bstr(authData)}
	appendHdr := func(dst []byte, major byte, n uint64) []byte {
		p := major << 5
		switch {
		case n < 24:
			return append(dst, p|byte(n))
		case n < 256:
			return append(dst, p|24, byte(n))
		case n <= math.MaxUint16:
			return binary.BigEndian.AppendUint16(append(dst, p|25), uint16(n))
		default:
			t.Fatalf("cbor test item length %d exceeds uint16", n)
			return dst
		}
	}
	appendText := func(dst []byte, s string) []byte {
		dst = appendHdr(dst, 3, uint64(len(s)))
		return append(dst, s...)
	}

	var out []byte
	out = appendHdr(out, 5, 3)
	out = appendText(out, "fmt")
	out = appendText(out, "none")
	out = appendText(out, "attStmt")
	out = appendHdr(out, 5, 0)
	out = appendText(out, "authData")
	out = appendHdr(out, 2, uint64(len(authData)))
	out = append(out, authData...)
	return out
}

func buildWebAuthnRegistrationPayload(
	t *testing.T,
	rpID, origin string,
	challenge, credID []byte,
	flags byte,
	signCount uint32,
	pubKey stdcrypto.PublicKey,
) []byte {
	t.Helper()

	cosePub, err := uacrypto.EncodeCOSEPublicKey(pubKey)
	if err != nil {
		t.Fatalf("EncodeCOSEPublicKey(): %v", err)
	}

	rpHash := sha256.Sum256([]byte(rpID))
	var authData []byte
	authData = append(authData, rpHash[:]...)
	authData = append(authData, flags)
	authData = binary.BigEndian.AppendUint32(authData, signCount)
	authData = append(authData, make([]byte, 16)...) // AAGUID
	credLen := len(credID)
	if credLen < 0 || credLen > math.MaxUint16 {
		t.Fatalf("credID length %d exceeds uint16", credLen)
		return nil
	}
	authData = binary.BigEndian.AppendUint16(authData, uint16(credLen))
	authData = append(authData, credID...)
	authData = append(authData, cosePub...)

	attObj := buildCBORAttestationObject(t, authData)
	clientData, err := json.Marshal(map[string]any{
		"type":        "webauthn.create",
		"challenge":   base64.RawURLEncoding.EncodeToString(challenge),
		"origin":      origin,
		"crossOrigin": false,
	})
	if err != nil {
		t.Fatalf("marshal clientData: %v", err)
	}

	payload, err := json.Marshal(map[string]any{
		"id":    base64.RawURLEncoding.EncodeToString(credID),
		"rawId": base64.RawURLEncoding.EncodeToString(credID),
		"type":  "public-key",
		"response": map[string]string{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"attestationObject": base64.RawURLEncoding.EncodeToString(attObj),
		},
	})
	if err != nil {
		t.Fatalf("marshal registration payload: %v", err)
	}
	return payload
}

func buildWebAuthnAssertionPayload(
	t *testing.T,
	rpID, origin string,
	crossOrigin bool,
	challenge, credID []byte,
	flags byte,
	signCount uint32,
	signFn func(payload []byte) ([]byte, error),
) []byte {
	t.Helper()

	rpHash := sha256.Sum256([]byte(rpID))
	var authData []byte
	authData = append(authData, rpHash[:]...)
	authData = append(authData, flags)
	authData = binary.BigEndian.AppendUint32(authData, signCount)

	clientData, err := json.Marshal(map[string]any{
		"type":        "webauthn.get",
		"challenge":   base64.RawURLEncoding.EncodeToString(challenge),
		"origin":      origin,
		"crossOrigin": crossOrigin,
	})
	if err != nil {
		t.Fatalf("marshal assertion clientData: %v", err)
	}

	clientHash := sha256.Sum256(clientData)
	signedInput := append(append([]byte(nil), authData...), clientHash[:]...)
	sig, err := signFn(signedInput)
	if err != nil {
		t.Fatalf("sign assertion: %v", err)
	}

	payload, err := json.Marshal(map[string]any{
		"id":    base64.RawURLEncoding.EncodeToString(credID),
		"rawId": base64.RawURLEncoding.EncodeToString(credID),
		"type":  "public-key",
		"response": map[string]string{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"authenticatorData": base64.RawURLEncoding.EncodeToString(authData),
			"signature":         base64.RawURLEncoding.EncodeToString(sig),
		},
	})
	if err != nil {
		t.Fatalf("marshal assertion payload: %v", err)
	}
	return payload
}

func TestWebAuthnAlgorithmsAADTamperCloneDetectionAndValidation(t *testing.T) {
	t.Parallel()

	ring := newTestSchemaRing(t)
	fixedNow := time.Date(2026, 12, 9, 15, 30, 0, 0, time.UTC)
	eng, err := uacrypto.NewWebAuthnEngine(
		uacrypto.WebAuthnConfig{
			RPID:                    "princesspink.example",
			RPName:                  "PrincessPink",
			AllowedOrigins:          []string{"https://princesspink.example"},
			RequireUserVerification: true,
		},
		ring,
		uacrypto.WithWebAuthnClock(func() time.Time { return fixedNow }),
	)
	if err != nil {
		t.Fatalf("NewWebAuthnEngine(): %v", err)
	}

	userA, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID(A): %v", err)
	}
	userB, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID(B): %v", err)
	}

	ecP256Key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("ecdsa.GenerateKey(P256): %v", err)
	}
	ecP384Key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatalf("ecdsa.GenerateKey(P384): %v", err)
	}
	edPub, edPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519.GenerateKey(): %v", err)
	}
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa.GenerateKey(2048): %v", err)
	}

	algCases := []struct {
		name      string
		pub       stdcrypto.PublicKey
		signFn    func([]byte) ([]byte, error)
		initCount uint32
		nextCount uint32
	}{
		{
			name: "ES256_P256_monotonic_counter",
			pub:  &ecP256Key.PublicKey,
			signFn: func(p []byte) ([]byte, error) {
				d := sha256.Sum256(p)
				return ecdsa.SignASN1(rand.Reader, ecP256Key, d[:])
			},
			initCount: 1,
			nextCount: 2,
		},
		{
			name: "ES384_P384_counterless_zero",
			pub:  &ecP384Key.PublicKey,
			signFn: func(p []byte) ([]byte, error) {
				d := sha512.Sum384(p)
				return ecdsa.SignASN1(rand.Reader, ecP384Key, d[:])
			},
			initCount: 0,
			nextCount: 0,
		},
		{
			name: "EdDSA_Ed25519",
			pub:  edPub,
			signFn: func(p []byte) ([]byte, error) {
				return ed25519.Sign(edPriv, p), nil
			},
			initCount: 5,
			nextCount: 6,
		},
		{
			name: "RS256_2048",
			pub:  &rsaKey.PublicKey,
			signFn: func(p []byte) ([]byte, error) {
				d := sha256.Sum256(p)
				return rsa.SignPKCS1v15(rand.Reader, rsaKey, stdcrypto.SHA256, d[:])
			},
			initCount: 10,
			nextCount: 11,
		},
	}

	var storedES256 uacrypto.StoredWebAuthnCredential
	for _, tc := range algCases {
		t.Run(tc.name, func(t *testing.T) {
			regCh, regErr := eng.BeginRegistration(userA, "alice@princesspink.example", "Alice", nil)
			if regErr != nil {
				t.Fatalf("BeginRegistration(): %v", regErr)
			}
			if len(regCh.Challenge) != uacrypto.WebAuthnChallengeBytes {
				t.Fatalf("challenge length = %d, want %d", len(regCh.Challenge), uacrypto.WebAuthnChallengeBytes)
			}

			credID := randomBytes(t, 32)
			regPayload := buildWebAuthnRegistrationPayload(
				t,
				"princesspink.example",
				"https://princesspink.example",
				regCh.Challenge,
				credID,
				0x45, // UP | UV | AT
				tc.initCount,
				tc.pub,
			)
			stored, finErr := eng.FinishRegistration(context.Background(), userA, uuid.Nil, regCh.Challenge, regPayload)
			if finErr != nil {
				t.Fatalf("FinishRegistration(%s): %v", tc.name, finErr)
			}
			if _, envErr := sharedcrypto.InspectEnvelope(stored.PublicKeyEnc); envErr != nil {
				t.Fatalf("public_key_enc is not valid ppenc1: %v", envErr)
			}
			if tc.name == "ES256_P256_monotonic_counter" {
				storedES256 = stored
			}

			assertCh, assErr := eng.BeginAssertion([][]byte{stored.CredentialID})
			if assErr != nil {
				t.Fatalf("BeginAssertion(): %v", assErr)
			}
			assertPayload := buildWebAuthnAssertionPayload(
				t,
				"princesspink.example",
				"https://princesspink.example",
				false,
				assertCh.Challenge,
				stored.CredentialID,
				0x05, // UP | UV
				tc.nextCount,
				tc.signFn,
			)
			gotCount, verErr := eng.VerifyAssertion(context.Background(), userA, stored, assertCh.Challenge, assertPayload)
			if verErr != nil {
				t.Fatalf("VerifyAssertion(%s): %v", tc.name, verErr)
			}
			if gotCount != tc.nextCount {
				t.Fatalf("VerifyAssertion(%s) sign_count = %d, want %d", tc.name, gotCount, tc.nextCount)
			}
		})
	}

	// Row-swap, user-swap, and credential-ID-swap AAD tamper detection on public_key_enc.
	otherRowID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7(otherRow): %v", err)
	}
	if _, swapErr := eng.OpenPublicKey(context.Background(), userA, otherRowID, storedES256.CredentialID, storedES256.PublicKeyEnc); !errors.Is(swapErr, sharedcrypto.ErrCiphertextTampered) {
		t.Fatalf("row-swap OpenPublicKey error = %v, want ErrCiphertextTampered", swapErr)
	}
	if _, swapErr := eng.OpenPublicKey(context.Background(), userB, storedES256.RowID, storedES256.CredentialID, storedES256.PublicKeyEnc); !errors.Is(swapErr, sharedcrypto.ErrCiphertextTampered) {
		t.Fatalf("user-swap OpenPublicKey error = %v, want ErrCiphertextTampered", swapErr)
	}
	if _, swapErr := eng.OpenPublicKey(context.Background(), userA, storedES256.RowID, randomBytes(t, 32), storedES256.PublicKeyEnc); !errors.Is(swapErr, sharedcrypto.ErrCiphertextTampered) {
		t.Fatalf("credentialID-swap OpenPublicKey error = %v, want ErrCiphertextTampered", swapErr)
	}

	// Clone detection & security failure matrix.
	storedAtCount5 := storedES256
	storedAtCount5.SignCount = 5
	signP256 := func(p []byte) ([]byte, error) {
		d := sha256.Sum256(p)
		return ecdsa.SignASN1(rand.Reader, ecP256Key, d[:])
	}
	ch, err := eng.BeginAssertion([][]byte{storedAtCount5.CredentialID})
	if err != nil {
		t.Fatalf("BeginAssertion(): %v", err)
	}

	negCases := []struct {
		name    string
		payload []byte
		wantErr error
	}{
		{
			name: "clone_same_sign_count",
			payload: buildWebAuthnAssertionPayload(
				t, "princesspink.example", "https://princesspink.example", false,
				ch.Challenge, storedAtCount5.CredentialID, 0x05, 5, signP256,
			),
			wantErr: uacrypto.ErrWebAuthnCloneDetected,
		},
		{
			name: "clone_regressed_sign_count",
			payload: buildWebAuthnAssertionPayload(
				t, "princesspink.example", "https://princesspink.example", false,
				ch.Challenge, storedAtCount5.CredentialID, 0x05, 3, signP256,
			),
			wantErr: uacrypto.ErrWebAuthnCloneDetected,
		},
		{
			name: "wrong_origin",
			payload: buildWebAuthnAssertionPayload(
				t, "princesspink.example", "https://evil.example", false,
				ch.Challenge, storedAtCount5.CredentialID, 0x05, 6, signP256,
			),
			wantErr: uacrypto.ErrInvalidWebAuthn,
		},
		{
			name: "cross_origin_true",
			payload: buildWebAuthnAssertionPayload(
				t, "princesspink.example", "https://princesspink.example", true,
				ch.Challenge, storedAtCount5.CredentialID, 0x05, 6, signP256,
			),
			wantErr: uacrypto.ErrInvalidWebAuthn,
		},
		{
			name: "wrong_rpid_hash",
			payload: buildWebAuthnAssertionPayload(
				t, "evil.example", "https://princesspink.example", false,
				ch.Challenge, storedAtCount5.CredentialID, 0x05, 6, signP256,
			),
			wantErr: uacrypto.ErrInvalidWebAuthn,
		},
		{
			name: "missing_uv_flag",
			payload: buildWebAuthnAssertionPayload(
				t, "princesspink.example", "https://princesspink.example", false,
				ch.Challenge, storedAtCount5.CredentialID, 0x01, 6, signP256, // UP only, no UV
			),
			wantErr: uacrypto.ErrInvalidWebAuthn,
		},
		{
			name: "wrong_challenge",
			payload: buildWebAuthnAssertionPayload(
				t, "princesspink.example", "https://princesspink.example", false,
				randomBytes(t, 32), storedAtCount5.CredentialID, 0x05, 6, signP256,
			),
			wantErr: uacrypto.ErrInvalidWebAuthn,
		},
		{
			name: "forged_signature",
			payload: buildWebAuthnAssertionPayload(
				t, "princesspink.example", "https://princesspink.example", false,
				ch.Challenge, storedAtCount5.CredentialID, 0x05, 6,
				func([]byte) ([]byte, error) { return randomBytes(t, 64), nil },
			),
			wantErr: uacrypto.ErrInvalidWebAuthn,
		},
	}

	for _, tc := range negCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, verErr := eng.VerifyAssertion(context.Background(), userA, storedAtCount5, ch.Challenge, tc.payload); !errors.Is(verErr, tc.wantErr) {
				t.Fatalf("VerifyAssertion(%s) error = %v, want %v", tc.name, verErr, tc.wantErr)
			}
		})
	}
}

func TestRecoveryCodesHMACAndArgon2idSingleUseBurnAndIsolation(t *testing.T) {
	t.Parallel()

	schemaRing := newTestSchemaRing(t)
	pwHasher, err := uacrypto.NewPasswordHasher(defaultTestArgon2Config(), schemaRing)
	if err != nil {
		t.Fatalf("NewPasswordHasher(): %v", err)
	}
	bidxRing, err := sharedcrypto.NewBlindIndexRing(sharedcrypto.BlindIndexKeyEntry{
		Version: 1,
		Status:  sharedcrypto.KeyStatusActive,
		Key:     randomBytes(t, sharedcrypto.BlindIndexKeySize),
	})
	if err != nil {
		t.Fatalf("NewBlindIndexRing(): %v", err)
	}
	defer bidxRing.Zeroize()

	fixedNow := time.Date(2026, 12, 9, 15, 45, 0, 0, time.UTC)
	hmacEng, err := uacrypto.NewRecoveryCodeEngine(
		bidxRing,
		pwHasher,
		uacrypto.WithRecoveryCodeMode(uacrypto.RecoveryCodeHashHMACSHA384),
		uacrypto.WithRecoveryCodeClock(func() time.Time { return fixedNow }),
	)
	if err != nil {
		t.Fatalf("NewRecoveryCodeEngine(HMAC): %v", err)
	}
	argonEng, err := uacrypto.NewRecoveryCodeEngine(
		bidxRing,
		pwHasher,
		uacrypto.WithRecoveryCodeMode(uacrypto.RecoveryCodeHashArgon2id),
		uacrypto.WithRecoveryCodeClock(func() time.Time { return fixedNow }),
	)
	if err != nil {
		t.Fatalf("NewRecoveryCodeEngine(Argon2id): %v", err)
	}

	userA, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID(A): %v", err)
	}
	userB, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID(B): %v", err)
	}

	// 1. HMAC-SHA-384 mode: generate default 10 codes, verify case/hyphen-insensitive match,
	// prove single-use burn, cross-user rejection, and key-version rotation compatibility.
	genHMAC, err := hmacEng.Generate(context.Background(), userA, 0)
	if err != nil {
		t.Fatalf("Generate(HMAC, default): %v", err)
	}
	if len(genHMAC.Codes) != uacrypto.DefaultRecoveryCodeCount || len(genHMAC.Records) != uacrypto.DefaultRecoveryCodeCount {
		t.Fatalf("expected %d recovery codes, got %d/%d", uacrypto.DefaultRecoveryCodeCount, len(genHMAC.Codes), len(genHMAC.Records))
	}

	// Rotate blind-index ring to v2; historical v1 HMAC recovery codes must still verify!
	if rotErr := bidxRing.Rotate(sharedcrypto.BlindIndexKeyEntry{
		Version: 2,
		Status:  sharedcrypto.KeyStatusActive,
		Key:     randomBytes(t, sharedcrypto.BlindIndexKeySize),
	}); rotErr != nil {
		t.Fatalf("bidxRing.Rotate(v2): %v", rotErr)
	}

	// Present code #3 in lowercase without hyphens and with spaces.
	looseCandidate := "  " + strings.ToLower(strings.ReplaceAll(genHMAC.Codes[3], "-", " ")) + "  "
	idx, recID, err := hmacEng.VerifyAndBurn(context.Background(), userA, looseCandidate, genHMAC.Records, fixedNow.Add(time.Minute))
	if err != nil {
		t.Fatalf("VerifyAndBurn(HMAC first use): %v", err)
	}
	if idx != 3 || recID != genHMAC.Records[3].ID || genHMAC.Records[3].UsedAt == nil {
		t.Fatalf("unexpected burn result: idx=%d id=%s used_at=%v", idx, recID, genHMAC.Records[3].UsedAt)
	}

	// Single-use burn: second attempt with same code fails with ErrRecoveryCodeAlreadyUsed.
	if _, _, burnErr := hmacEng.VerifyAndBurn(context.Background(), userA, genHMAC.Codes[3], genHMAC.Records, fixedNow.Add(2*time.Minute)); !errors.Is(burnErr, uacrypto.ErrRecoveryCodeAlreadyUsed) {
		t.Fatalf("second VerifyAndBurn(HMAC) error = %v, want ErrRecoveryCodeAlreadyUsed", burnErr)
	}

	// Cross-user isolation: userB cannot verify userA's recovery code even if rows are transplanted.
	if _, _, crossErr := hmacEng.VerifyAndBurn(context.Background(), userB, genHMAC.Codes[0], genHMAC.Records, fixedNow); !errors.Is(crossErr, uacrypto.ErrInvalidRecoveryCode) {
		t.Fatalf("cross-user VerifyAndBurn(userB) error = %v, want ErrInvalidRecoveryCode", crossErr)
	}
	forgedOwnerRecs := append([]uacrypto.RecoveryCodeRecord(nil), genHMAC.Records...)
	forgedOwnerRecs[0].UserID = userB
	if _, _, crossErr := hmacEng.VerifyAndBurn(context.Background(), userB, genHMAC.Codes[0], forgedOwnerRecs, fixedNow); !errors.Is(crossErr, uacrypto.ErrInvalidRecoveryCode) {
		t.Fatalf("re-attributed VerifyAndBurn(userB) error = %v, want ErrInvalidRecoveryCode", crossErr)
	}

	// 2. Argon2id mode: generate 2 codes, verify with hmacEng (mixed verification) and burn once.
	genArgon, err := argonEng.Generate(context.Background(), userA, 2)
	if err != nil {
		t.Fatalf("Generate(Argon2id): %v", err)
	}
	if !strings.HasPrefix(genArgon.Records[0].CodeHash, "$argon2id$v=19$") {
		t.Fatalf("expected Argon2id PHC hash prefix, got %q", genArgon.Records[0].CodeHash)
	}
	idxA, _, err := hmacEng.VerifyAndBurn(context.Background(), userA, genArgon.Codes[1], genArgon.Records, fixedNow)
	if err != nil || idxA != 1 || genArgon.Records[1].UsedAt == nil {
		t.Fatalf("VerifyAndBurn(Argon2id first use) = (%d, %v, used=%v)", idxA, err, genArgon.Records[1].UsedAt)
	}
	if _, _, burnErr := argonEng.VerifyAndBurn(context.Background(), userA, genArgon.Codes[1], genArgon.Records, fixedNow); !errors.Is(burnErr, uacrypto.ErrRecoveryCodeAlreadyUsed) {
		t.Fatalf("second VerifyAndBurn(Argon2id) error = %v, want ErrRecoveryCodeAlreadyUsed", burnErr)
	}

	// Malformed recovery code rejected cleanly.
	if _, normErr := uacrypto.NormalizeRecoveryCode("0000-1111-8888-9999"); !errors.Is(normErr, uacrypto.ErrInvalidRecoveryCode) {
		t.Fatalf("NormalizeRecoveryCode(non-base32) error = %v, want ErrInvalidRecoveryCode", normErr)
	}
}

func TestZeroPIILoggingAndSecretRedactionAcrossAllCryptoTypes(t *testing.T) {
	t.Parallel()

	schemaRing := newTestSchemaRing(t)
	pwHasher, err := uacrypto.NewPasswordHasher(defaultTestArgon2Config(), schemaRing)
	if err != nil {
		t.Fatalf("NewPasswordHasher(): %v", err)
	}
	kek, err := sharedcrypto.GenerateKEKPair()
	if err != nil {
		t.Fatalf("GenerateKEKPair(): %v", err)
	}
	store := newMemErasureKeyStore()
	erasureMgr, err := uacrypto.NewUserErasureKeyManager(kek, sharedcrypto.AlgAES256GCM, store)
	if err != nil {
		t.Fatalf("NewUserErasureKeyManager(): %v", err)
	}
	userID, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID(): %v", err)
	}
	sessionID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7(session): %v", err)
	}
	erasureRec, err := erasureMgr.ProvisionUserKey(context.Background(), userID)
	if err != nil {
		t.Fatalf("ProvisionUserKey(): %v", err)
	}

	signer, _ := generateTestMLDSAPEM(t, sharedcrypto.SigAlgMLDSA65, "mldsa65-redact")
	edPriv, _ := generateTestEd25519PEM(t)
	jwtMgr, err := uacrypto.NewJWTManager(
		signer,
		"princesspink-user-admin",
		"princesspink-platform",
		10*time.Minute,
		uacrypto.WithTransitionalEd25519("ed25519-redact", edPriv),
	)
	if err != nil {
		t.Fatalf("NewJWTManager(): %v", err)
	}
	defer jwtMgr.Zeroize()

	signedJWT, err := jwtMgr.SignAccessToken(uacrypto.AccessTokenInput{
		UserID:    userID,
		Role:      domain.RolePlayer,
		SessionID: sessionID,
		Scope:     domain.SessionScopeFull,
	})
	if err != nil {
		t.Fatalf("SignAccessToken(): %v", err)
	}

	opaqueTok, err := uacrypto.GenerateOpaqueToken(uacrypto.TokenKindRefresh)
	if err != nil {
		t.Fatalf("GenerateOpaqueToken(): %v", err)
	}

	bidxRing, err := sharedcrypto.NewBlindIndexRing(sharedcrypto.BlindIndexKeyEntry{
		Version: 1,
		Status:  sharedcrypto.KeyStatusActive,
		Key:     randomBytes(t, sharedcrypto.BlindIndexKeySize),
	})
	if err != nil {
		t.Fatalf("NewBlindIndexRing(): %v", err)
	}
	defer bidxRing.Zeroize()
	bidxIndexer, err := uacrypto.NewBlindIndexer(bidxRing)
	if err != nil {
		t.Fatalf("NewBlindIndexer(): %v", err)
	}

	totpEng, err := uacrypto.NewTOTPEngine("PrincessPink", schemaRing)
	if err != nil {
		t.Fatalf("NewTOTPEngine(): %v", err)
	}
	totpEnrolled, err := totpEng.Enroll(context.Background(), userID, uuid.Nil, "redact-test@princesspink.example")
	if err != nil {
		t.Fatalf("TOTPEngine.Enroll(): %v", err)
	}

	webAuthnEng, err := uacrypto.NewWebAuthnEngine(uacrypto.WebAuthnConfig{
		RPID:           "princesspink.example",
		RPName:         "PrincessPink",
		AllowedOrigins: []string{"https://princesspink.example"},
	}, schemaRing)
	if err != nil {
		t.Fatalf("NewWebAuthnEngine(): %v", err)
	}
	regCh, err := webAuthnEng.BeginRegistration(userID, "user-handle", "Display", nil)
	if err != nil {
		t.Fatalf("BeginRegistration(): %v", err)
	}
	assCh, err := webAuthnEng.BeginAssertion(nil)
	if err != nil {
		t.Fatalf("BeginAssertion(): %v", err)
	}

	recEng, err := uacrypto.NewRecoveryCodeEngine(bidxRing, pwHasher)
	if err != nil {
		t.Fatalf("NewRecoveryCodeEngine(): %v", err)
	}
	genCodes, err := recEng.Generate(context.Background(), userID, 3)
	if err != nil {
		t.Fatalf("RecoveryCodeEngine.Generate(): %v", err)
	}

	phcSample := uacrypto.PHCParams{
		MemoryKiB:   65536,
		Time:        3,
		Parallelism: 2,
		Salt:        []byte("SUPER_SECRET_SALT_BYTES"),
		Hash:        []byte("SUPER_SECRET_HASH_BYTES_12345678"),
	}

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	logger.InfoContext(
		context.Background(),
		"crypto components",
		slog.Any("phc", phcSample),
		slog.Any("pw_hasher", pwHasher),
		slog.Any("erasure_rec", erasureRec),
		slog.Any("erasure_mgr", erasureMgr),
		slog.Any("signed_jwt", signedJWT),
		slog.Any("jwt_mgr", jwtMgr),
		slog.Any("opaque_tok", opaqueTok),
		slog.Any("blind_indexer", bidxIndexer),
		slog.Any("totp_enrolled", totpEnrolled),
		slog.Any("totp_engine", totpEng),
		slog.Any("webauthn_reg", regCh),
		slog.Any("webauthn_ass", assCh),
		slog.Any("webauthn_engine", webAuthnEng),
		slog.Any("recovery_rec", genCodes.Records[0]),
		slog.Any("recovery_gen", genCodes),
		slog.Any("recovery_engine", recEng),
	)

	formatted := fmt.Sprintf(
		"%s %#v %s %#v %s %#v %s %#v %s %#v %s %#v %s %#v %s %#v %s %#v %s %#v %s %#v %s %#v %s %#v %s %#v %s %#v %s %#v %s",
		phcSample, phcSample,
		pwHasher, pwHasher,
		erasureRec, erasureRec,
		erasureMgr, erasureMgr,
		signedJWT, signedJWT,
		jwtMgr, jwtMgr,
		opaqueTok, opaqueTok,
		bidxIndexer, bidxIndexer,
		totpEnrolled, totpEnrolled,
		totpEng, totpEng,
		regCh, regCh,
		assCh, assCh,
		webAuthnEng, webAuthnEng,
		genCodes.Records[0], genCodes.Records[0],
		genCodes, genCodes,
		recEng, recEng,
		logBuf.String(),
	)

	if !strings.Contains(formatted, "[REDACTED]") {
		t.Fatal("expected [REDACTED] markers in formatted/logged output")
	}

	mustNotLeak := []string{
		"SUPER_SECRET_SALT_BYTES",
		"SUPER_SECRET_HASH_BYTES_12345678",
		signedJWT.Token,
		opaqueTok.Plaintext,
		totpEnrolled.OtpauthURI,
		"redact-test@princesspink.example",
		genCodes.Codes[0],
		genCodes.Records[0].CodeHash,
		base64.RawURLEncoding.EncodeToString(regCh.Challenge),
		base64.RawURLEncoding.EncodeToString(assCh.Challenge),
	}
	for _, secret := range mustNotLeak {
		if strings.Contains(formatted, secret) {
			t.Fatalf("sensitive value leaked into fmt/slog output: %q", secret)
		}
	}
}
