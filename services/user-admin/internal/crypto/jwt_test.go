// SPDX-License-Identifier: BSD-3-Clause

package crypto_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

func generateTestEd25519PEM(t *testing.T) (ed25519.PrivateKey, string) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519.GenerateKey(): %v", err)
	}
	pemBytes, err := uacrypto.MarshalEd25519PrivateKeyPEM(priv)
	if err != nil {
		t.Fatalf("MarshalEd25519PrivateKeyPEM(): %v", err)
	}
	return priv, string(pemBytes)
}

func generateTestMLDSAPEM(t *testing.T, alg sharedcrypto.SignatureAlgorithm, kid string) (*sharedcrypto.MLDSASigner, string) {
	t.Helper()
	signer, err := sharedcrypto.GenerateMLDSASigner(alg, kid)
	if err != nil {
		t.Fatalf("GenerateMLDSASigner(%s): %v", alg, err)
	}
	pemBytes, err := signer.MarshalPEM()
	if err != nil {
		t.Fatalf("MLDSASigner.MarshalPEM(): %v", err)
	}
	return signer, string(pemBytes)
}

func TestJWTManagerConfigLoadMLDSA65TransitionalEdDSAAndZeroPII(t *testing.T) {
	t.Parallel()

	_, mldsaPEM := generateTestMLDSAPEM(t, sharedcrypto.SigAlgMLDSA65, "unused-on-pem")
	_, edPEM := generateTestEd25519PEM(t)

	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	jwtCfg := svccfg.JWTConfig{
		Issuer:                 "princesspink-user-admin",
		Audience:               "princesspink-platform",
		SigningAlgorithm:       "ML-DSA-65",
		AccessTokenTTL:         12 * time.Minute,
		RefreshTokenTTL:        7 * 24 * time.Hour,
		SigningKey:             sharedcfg.NewSecret(mldsaPEM),
		TransitionalEd25519Key: sharedcfg.NewSecret(edPEM),
	}

	mgr1, err := uacrypto.NewJWTManagerFromConfig(jwtCfg, uacrypto.WithJWTClock(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("NewJWTManagerFromConfig(1): %v", err)
	}
	t.Cleanup(mgr1.Zeroize)

	// Loading the same PEM on another replica derives the exact same deterministic kid.
	mgr2, err := uacrypto.NewJWTManagerFromConfig(jwtCfg, uacrypto.WithJWTClock(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("NewJWTManagerFromConfig(2): %v", err)
	}
	t.Cleanup(mgr2.Zeroize)
	if mgr1.PrimaryKeyID() == "" || mgr1.PrimaryKeyID() != mgr2.PrimaryKeyID() {
		t.Fatalf("expected identical deterministic kid across replicas, got %q vs %q", mgr1.PrimaryKeyID(), mgr2.PrimaryKeyID())
	}

	// Mismatched algorithm vs PEM key must fail fast.
	badAlgCfg := jwtCfg
	badAlgCfg.SigningAlgorithm = "ML-DSA-87"
	if _, badErr := uacrypto.NewJWTManagerFromConfig(badAlgCfg); !errors.Is(badErr, uacrypto.ErrAlgorithmMismatch) {
		t.Fatalf("expected ErrAlgorithmMismatch for ML-DSA-65 key under ML-DSA-87 config, got %v", badErr)
	}

	// Table-driven signing/verification across all 4 roles and all 3 scopes (including PRIVACY_ONLY).
	mfaFreshTime := now.Add(-2 * time.Minute)
	mfaStaleTime := now.Add(-10 * time.Minute)
	cases := []struct {
		name           string
		role           domain.Role
		scope          domain.SessionScope
		mfa            bool
		mfaAt          *time.Time
		useEdDSA       bool
		wantFreshStep5 bool
	}{
		{
			name:           "player_full_mldsa65",
			role:           domain.RolePlayer,
			scope:          domain.SessionScopeFull,
			mfa:            false,
			wantFreshStep5: false,
		},
		{
			name:           "sysadmin_onboarding_fresh_mfa",
			role:           domain.RoleSystemAdmin,
			scope:          domain.SessionScopeBootstrapOnboardingOnly,
			mfa:            true,
			mfaAt:          &mfaFreshTime,
			wantFreshStep5: true,
		},
		{
			name:           "scientist_privacy_only_stale_mfa",
			role:           domain.RoleScientist,
			scope:          domain.SessionScopePrivacyOnly,
			mfa:            true,
			mfaAt:          &mfaStaleTime,
			wantFreshStep5: false,
		},
		{
			name:           "gm_full_transitional_eddsa",
			role:           domain.RoleGameMaster,
			scope:          domain.SessionScopeFull,
			mfa:            true,
			mfaAt:          &mfaFreshTime,
			useEdDSA:       true,
			wantFreshStep5: true,
		},
	}

	allowedClaimKeys := map[string]bool{
		"sub": true, "role": true, "sid": true, "mfa": true, "mfa_at": true,
		"scope": true, "jti": true, "iss": true, "aud": true, "iat": true, "exp": true,
	}

	protoJWKS := mgr1.GetProtoJWKS()
	if len(protoJWKS) != 2 {
		t.Fatalf("expected 2 JWKS entries (ML-DSA-65 + transitional EdDSA), got %d", len(protoJWKS))
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			userID, idErr := uuid.NewUserID()
			if idErr != nil {
				t.Fatalf("NewUserID(): %v", idErr)
			}
			sessionID, idErr := uuid.NewV7()
			if idErr != nil {
				t.Fatalf("NewV7(session): %v", idErr)
			}
			input := uacrypto.AccessTokenInput{
				UserID:    userID,
				Role:      tc.role,
				SessionID: sessionID,
				Scope:     tc.scope,
				MFA:       tc.mfa,
				MFAAt:     tc.mfaAt,
			}

			var (
				signed  uacrypto.SignedAccessToken
				signErr error
			)
			if tc.useEdDSA {
				signed, signErr = mgr1.SignTransitionalEdDSAToken(input)
			} else {
				signed, signErr = mgr1.SignAccessToken(input)
			}
			if signErr != nil {
				t.Fatalf("sign token error: %v", signErr)
			}

			// Verify strictly zero PII and closed claim-key allow-list inside raw JWT payload JSON.
			parts := strings.Split(signed.Token, ".")
			if len(parts) != 3 {
				t.Fatalf("expected 3 JWT segments, got %d", len(parts))
			}
			rawPayload, decErr := base64.RawURLEncoding.DecodeString(parts[1])
			if decErr != nil {
				t.Fatalf("decode payload: %v", decErr)
			}
			var rawMap map[string]any
			if unmErr := json.Unmarshal(rawPayload, &rawMap); unmErr != nil {
				t.Fatalf("unmarshal payload map: %v", unmErr)
			}
			for key := range rawMap {
				if !allowedClaimKeys[key] {
					t.Fatalf("unexpected/disallowed claim %q in JWT payload: %s", key, string(rawPayload))
				}
			}
			for _, forbiddenPII := range []string{"email", "display_name", "name", "ip_prefix", "phone"} {
				if _, exists := rawMap[forbiddenPII]; exists {
					t.Fatalf("PII key %q must never exist in JWT payload", forbiddenPII)
				}
			}

			// Verify via local JWTManager and via exported GetJwks Protobuf keys.
			claims, verErr := mgr1.VerifyAccessToken(signed.Token)
			if verErr != nil {
				t.Fatalf("VerifyAccessToken(): %v", verErr)
			}
			edgeClaims, edgeErr := uacrypto.VerifyAccessTokenWithProtoJWKS(
				signed.Token,
				protoJWKS,
				jwtCfg.Issuer,
				jwtCfg.Audience,
				now,
			)
			if edgeErr != nil {
				t.Fatalf("VerifyAccessTokenWithProtoJWKS(): %v", edgeErr)
			}

			if claims.Subject != userID.String() || edgeClaims.Subject != userID.String() {
				t.Fatalf("sub mismatch: got %q / %q, want %q", claims.Subject, edgeClaims.Subject, userID)
			}
			if claims.Role != tc.role || claims.Scope != tc.scope || claims.MFA != tc.mfa {
				t.Fatalf("unexpected claims: %+v", claims)
			}
			if claims.HasFreshMFAStepUp(now, 5*time.Minute) != tc.wantFreshStep5 {
				t.Fatalf("HasFreshMFAStepUp() = %v, want %v", claims.HasFreshMFAStepUp(now, 5*time.Minute), tc.wantFreshStep5)
			}
			if gotUID, uidErr := claims.UserID(); uidErr != nil || gotUID != userID {
				t.Fatalf("claims.UserID() = (%v, %v), want %v", gotUID, uidErr, userID)
			}
			if gotSID, sidErr := claims.SessionUUID(); sidErr != nil || gotSID != sessionID {
				t.Fatalf("claims.SessionUUID() = (%v, %v), want %v", gotSID, sidErr, sessionID)
			}
			if gotJTI, jtiErr := claims.TokenUUID(); jtiErr != nil || !gotJTI.IsV7() {
				t.Fatalf("claims.TokenUUID() = (%v, %v), want UUIDv7", gotJTI, jtiErr)
			}
		})
	}
}

func TestJWTManagerOverlappingKidRotationExpiryAndTamperMatrix(t *testing.T) {
	t.Parallel()

	signer1, _ := generateTestMLDSAPEM(t, sharedcrypto.SigAlgMLDSA65, "mldsa65-rot-1")
	signer2, _ := generateTestMLDSAPEM(t, sharedcrypto.SigAlgMLDSA65, "mldsa65-rot-2")
	signer3, _ := generateTestMLDSAPEM(t, sharedcrypto.SigAlgMLDSA87, "mldsa87-extra")
	edPriv, _ := generateTestEd25519PEM(t)

	var clockMu sync.RWMutex
	curTime := time.Date(2026, 12, 9, 14, 0, 0, 0, time.UTC)
	clockFn := func() time.Time {
		clockMu.RLock()
		defer clockMu.RUnlock()
		return curTime
	}
	advanceClock := func(d time.Duration) {
		clockMu.Lock()
		curTime = curTime.Add(d)
		clockMu.Unlock()
	}

	mgr, err := uacrypto.NewJWTManager(
		signer1,
		"princesspink-user-admin",
		"princesspink-platform",
		10*time.Minute,
		uacrypto.WithJWTClock(clockFn),
		uacrypto.WithJWTClockSkew(15*time.Second),
		uacrypto.WithTransitionalEd25519("ed25519-legacy-1", edPriv),
		uacrypto.WithPrimaryKeyID("mldsa65-rot-1"),
	)
	if err != nil {
		t.Fatalf("NewJWTManager(): %v", err)
	}
	defer mgr.Zeroize()

	userID, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID(): %v", err)
	}
	sessionID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7(): %v", err)
	}
	input := uacrypto.AccessTokenInput{
		UserID:    userID,
		Role:      domain.RolePlayer,
		SessionID: sessionID,
		Scope:     domain.SessionScopeFull,
	}

	// Sign token under kid-1 before rotation.
	tok1, err := mgr.SignAccessToken(input)
	if err != nil {
		t.Fatalf("SignAccessToken(kid-1): %v", err)
	}
	if tok1.Claims.KeyID != "mldsa65-rot-1" || tok1.Claims.Algorithm != "ML-DSA-65" {
		t.Fatalf("unexpected tok1 header metadata: %+v", tok1.Claims)
	}

	// Rotate to kid-2 with a 25-minute overlap (> 2x AccessTokenTTL).
	if rotErr := mgr.RotatePrimaryMLDSA(signer2, 25*time.Minute); rotErr != nil {
		t.Fatalf("RotatePrimaryMLDSA(kid-2): %v", rotErr)
	}
	tok2, err := mgr.SignAccessToken(input)
	if err != nil {
		t.Fatalf("SignAccessToken(kid-2): %v", err)
	}
	if tok2.Claims.KeyID != "mldsa65-rot-2" {
		t.Fatalf("tok2 kid = %q, want mldsa65-rot-2", tok2.Claims.KeyID)
	}

	// Register an additional external ML-DSA-87 verification key via AddVerificationKey.
	extraExp := clockFn().Add(20 * time.Minute)
	if addErr := mgr.AddVerificationKey(uacrypto.JWK{
		Kid:       signer3.KeyID(),
		Kty:       uacrypto.JWKKeyTypeAKP,
		Alg:       string(sharedcrypto.SigAlgMLDSA87),
		Use:       uacrypto.JWKUseSig,
		Pub:       base64.RawURLEncoding.EncodeToString(signer3.Verifier().PublicKeyBytes()),
		ExpiresAt: &extraExp,
	}); addErr != nil {
		t.Fatalf("AddVerificationKey(signer3): %v", addErr)
	}

	// Both kid-1 and kid-2 validate during the overlap window and appear in GetJWKS().
	jwks := mgr.GetJWKS()
	if len(jwks) != 4 {
		t.Fatalf("expected 4 active/overlapping JWKS entries, got %d", len(jwks))
	}
	if _, verErr := mgr.VerifyAccessToken(tok1.Token); verErr != nil {
		t.Fatalf("tok1 should verify during overlap window: %v", verErr)
	}
	if _, verErr := mgr.VerifyAccessToken(tok2.Token); verErr != nil {
		t.Fatalf("tok2 should verify under new primary kid: %v", verErr)
	}

	// Negative tamper & security cases (table-driven).
	jtiV7, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7(jti): %v", err)
	}
	forgeSignedMLDSA := func(t *testing.T, s *sharedcrypto.MLDSASigner, payload any) string {
		t.Helper()
		raw, mErr := json.Marshal(payload)
		if mErr != nil {
			t.Fatalf("marshal forged payload: %v", mErr)
		}
		tok, sErr := s.SignJWS(raw)
		if sErr != nil {
			t.Fatalf("SignJWS(forged): %v", sErr)
		}
		return tok
	}

	// Forged token carrying PII ("email") signed by the genuine primary private key must fail closed!
	piiInjectedToken := forgeSignedMLDSA(t, signer2, map[string]any{
		"sub":   userID.String(),
		"role":  "PLAYER",
		"sid":   sessionID.String(),
		"mfa":   false,
		"scope": "FULL",
		"jti":   jtiV7.String(),
		"iss":   "princesspink-user-admin",
		"aud":   "princesspink-platform",
		"iat":   clockFn().Unix(),
		"exp":   clockFn().Add(10 * time.Minute).Unix(),
		"email": "leak@princesspink.example",
	})

	// Forged token with lifetime exceeding 15 minutes (30m) must fail closed.
	overLongLifetimeToken := forgeSignedMLDSA(t, signer2, map[string]any{
		"sub":   userID.String(),
		"role":  "PLAYER",
		"sid":   sessionID.String(),
		"mfa":   false,
		"scope": "FULL",
		"jti":   jtiV7.String(),
		"iss":   "princesspink-user-admin",
		"aud":   "princesspink-platform",
		"iat":   clockFn().Unix(),
		"exp":   clockFn().Add(30 * time.Minute).Unix(),
	})

	// Forged token with future iat beyond clock skew must fail with ErrTokenNotYetValid.
	futureIATToken := forgeSignedMLDSA(t, signer2, map[string]any{
		"sub":   userID.String(),
		"role":  "PLAYER",
		"sid":   sessionID.String(),
		"mfa":   false,
		"scope": "FULL",
		"jti":   jtiV7.String(),
		"iss":   "princesspink-user-admin",
		"aud":   "princesspink-platform",
		"iat":   clockFn().Add(5 * time.Minute).Unix(),
		"exp":   clockFn().Add(15 * time.Minute).Unix(),
	})

	// Forged token with alg=none header.
	algNoneHeader := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","kid":"mldsa65-rot-2","typ":"JWT"}`))
	tok2Parts := strings.Split(tok2.Token, ".")
	algNoneToken := algNoneHeader + "." + tok2Parts[1] + "." + tok2Parts[2]

	// Forged algorithm confusion: claim EdDSA in header while pointing at ML-DSA kid.
	algConfusedHeader := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"EdDSA","kid":"mldsa65-rot-2","typ":"JWT"}`))
	algConfusedToken := algConfusedHeader + "." + tok2Parts[1] + "." + tok2Parts[2]

	// Unknown kid header.
	unknownKidHeader := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"ML-DSA-65","kid":"does-not-exist","typ":"JWT"}`))
	unknownKidToken := unknownKidHeader + "." + tok2Parts[1] + "." + tok2Parts[2]

	// Tampered signature byte.
	tamperedSig := tok2Parts[2]
	if tamperedSig[0] == 'A' {
		tamperedSig = "B" + tamperedSig[1:]
	} else {
		tamperedSig = "A" + tamperedSig[1:]
	}
	tamperedSigToken := tok2Parts[0] + "." + tok2Parts[1] + "." + tamperedSig

	negativeCases := []struct {
		name       string
		compactJWS string
		wantErr    error
	}{
		{name: "malformed_segments", compactJWS: "not.a.valid.jwt", wantErr: uacrypto.ErrInvalidToken},
		{name: "pii_claim_injected", compactJWS: piiInjectedToken, wantErr: uacrypto.ErrInvalidToken},
		{name: "excessive_ttl_30m", compactJWS: overLongLifetimeToken, wantErr: uacrypto.ErrInvalidToken},
		{name: "future_iat", compactJWS: futureIATToken, wantErr: uacrypto.ErrTokenNotYetValid},
		{name: "alg_none_rejected", compactJWS: algNoneToken, wantErr: uacrypto.ErrAlgorithmMismatch},
		{name: "alg_confusion_rejected", compactJWS: algConfusedToken, wantErr: uacrypto.ErrAlgorithmMismatch},
		{name: "unknown_kid_rejected", compactJWS: unknownKidToken, wantErr: uacrypto.ErrUnknownKeyID},
		{name: "tampered_signature", compactJWS: tamperedSigToken, wantErr: uacrypto.ErrInvalidToken},
	}

	for _, tc := range negativeCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, verErr := mgr.VerifyAccessToken(tc.compactJWS); !errors.Is(verErr, tc.wantErr) {
				t.Fatalf("VerifyAccessToken(%s) error = %v, want %v", tc.name, verErr, tc.wantErr)
			}
		})
	}

	// Advance clock 11m: tok2 (10m TTL + 15s skew) expires while kid-1 overlap (25m) is still active.
	advanceClock(11 * time.Minute)
	if _, expErr := mgr.VerifyAccessToken(tok2.Token); !errors.Is(expErr, uacrypto.ErrTokenExpired) {
		t.Fatalf("expired tok2 error = %v, want ErrTokenExpired", expErr)
	}

	// Advance clock another 20m (total 31m): kid-1 and signer3 overlap windows expire.
	advanceClock(20 * time.Minute)
	if _, retiredErr := mgr.VerifyAccessToken(tok1.Token); !errors.Is(retiredErr, uacrypto.ErrUnknownKeyID) {
		t.Fatalf("retired kid-1 error = %v, want ErrUnknownKeyID", retiredErr)
	}
	if activeJWKS := mgr.GetJWKS(); len(activeJWKS) != 2 {
		t.Fatalf("expected 2 non-expired JWKS keys after overlap expiry, got %d", len(activeJWKS))
	}
	if pruned := mgr.PruneExpiredKeys(); pruned != 2 {
		t.Fatalf("PruneExpiredKeys() = %d, want 2", pruned)
	}

	// Fresh token under active primary kid-2 still signs and verifies cleanly.
	tok3, err := mgr.SignAccessToken(input)
	if err != nil {
		t.Fatalf("SignAccessToken(post-prune): %v", err)
	}
	if _, verErr := mgr.VerifyAccessToken(tok3.Token); verErr != nil {
		t.Fatalf("VerifyAccessToken(post-prune): %v", verErr)
	}
}
