// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"context"
	stdcrypto "crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"math/big"
	"slices"
	"strings"
	"time"

	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

const (
	webAuthnPublicKeyColumnName = "public_key_enc"

	// WebAuthnChallengeBytes is the CSPRNG challenge length (32 bytes / 256 bits)
	// exceeding W3C WebAuthn's 16-byte minimum.
	WebAuthnChallengeBytes = 32

	// DefaultWebAuthnChallengeTTL bounds server-issued registration and
	// assertion challenges when unspecified.
	DefaultWebAuthnChallengeTTL = 5 * time.Minute

	// COSE signature algorithm identifiers (RFC 9053 / IANA COSE Algorithms).
	coseAlgES256 int64 = -7
	coseAlgEdDSA int64 = -8
	coseAlgES384 int64 = -35
	coseAlgES512 int64 = -36
	coseAlgRS256 int64 = -257

	// COSE key types and curve identifiers (RFC 9052 / RFC 9053).
	coseKtyOKP int64 = 1
	coseKtyEC2 int64 = 2
	coseKtyRSA int64 = 3

	coseCrvP256    int64 = 1
	coseCrvP384    int64 = 2
	coseCrvP521    int64 = 3
	coseCrvEd25519 int64 = 6

	// W3C WebAuthn authenticatorData flag masks and structural limits.
	webAuthnFlagUP byte = 0x01
	webAuthnFlagUV byte = 0x04
	webAuthnFlagAT byte = 0x40

	webAuthnMinAuthDataLen     = 37 // rpIdHash (32) + flags (1) + signCount (4)
	webAuthnAAGUIDLen          = 16
	webAuthnMaxCredentialIDLen = 1023
	webAuthnMinChallengeLen    = 16
	webAuthnMinRSAModulusBytes = 256 // 2048-bit RSA minimum

	cborMaxDepth       = 16
	cborMaxItems       = 256
	cborMaxPayloadSize = 64 * 1024
)

// WebAuthnConfig configures Relying Party identity, allowed browser origins,
// user-verification policy, and challenge lifetime for [WebAuthnEngine].
type WebAuthnConfig struct {
	// RPID is the Relying Party domain identifier (for example "princesspink.example").
	RPID string

	// RPName is the human-readable Relying Party display name.
	RPName string

	// AllowedOrigins enumerates exact permitted browser origins (for example
	// "https://princesspink.example").
	AllowedOrigins []string

	// RequireUserVerification requires the authenticator UV flag on
	// registrations and assertions when true.
	RequireUserVerification bool

	// ChallengeTTL bounds registration and assertion challenge validity
	// (defaults to [DefaultWebAuthnChallengeTTL] = 5m).
	ChallengeTTL time.Duration
}

// Validate checks required WebAuthn Relying Party configuration fields.
func (c WebAuthnConfig) Validate() error {
	if strings.TrimSpace(c.RPID) == "" {
		return fmt.Errorf("%w: webauthn RPID must not be empty", domain.ErrInvalidArgument)
	}
	if strings.TrimSpace(c.RPName) == "" {
		return fmt.Errorf("%w: webauthn RPName must not be empty", domain.ErrInvalidArgument)
	}
	if len(c.AllowedOrigins) == 0 {
		return fmt.Errorf("%w: webauthn requires at least one allowed origin", domain.ErrInvalidArgument)
	}
	for _, origin := range c.AllowedOrigins {
		if strings.TrimSpace(origin) == "" {
			return fmt.Errorf("%w: webauthn allowed origin must not be empty", domain.ErrInvalidArgument)
		}
	}
	if c.ChallengeTTL < 0 {
		return fmt.Errorf("%w: webauthn challenge TTL must be >= 0", domain.ErrInvalidArgument)
	}
	return nil
}

// WebAuthnOption configures optional settings on [WebAuthnEngine].
type WebAuthnOption func(*WebAuthnEngine)

// WithWebAuthnClock overrides the UTC clock used when stamping challenge
// expiration timestamps.
func WithWebAuthnClock(fn func() time.Time) WebAuthnOption {
	return func(e *WebAuthnEngine) {
		if fn != nil {
			e.nowFn = fn
		}
	}
}

// WebAuthnRegistrationChallenge holds a newly minted server registration
// challenge and serialized W3C PublicKeyCredentialCreationOptions JSON.
//
// Formatting or logging WebAuthnRegistrationChallenge redacts Challenge bytes.
type WebAuthnRegistrationChallenge struct {
	// Challenge is the 32-byte CSPRNG server challenge stored transiently in KV.
	Challenge []byte

	// OptionsJSON is the serialized PublicKeyCredentialCreationOptions payload
	// returned to the browser.
	OptionsJSON []byte

	// ExpiresAt is the UTC expiration timestamp of Challenge.
	ExpiresAt time.Time
}

// String implements [fmt.Stringer] and redacts Challenge bytes.
func (c WebAuthnRegistrationChallenge) String() string {
	return fmt.Sprintf("WebAuthnRegistrationChallenge{expires_at=%s challenge=%s}", c.ExpiresAt.Format(time.RFC3339), redactedPlaceholder)
}

// GoString implements [fmt.GoStringer] and redacts Challenge bytes.
func (c WebAuthnRegistrationChallenge) GoString() string {
	return c.String()
}

// LogValue implements [slog.LogValuer] and emits only non-secret expiration metadata.
func (c WebAuthnRegistrationChallenge) LogValue() slog.Value {
	return slog.GroupValue(
		slog.Time("expires_at", c.ExpiresAt),
		slog.String("challenge", redactedPlaceholder),
	)
}

// WebAuthnAssertionChallenge holds a newly minted server assertion challenge
// and serialized W3C PublicKeyCredentialRequestOptions JSON.
//
// Formatting or logging WebAuthnAssertionChallenge redacts Challenge bytes.
type WebAuthnAssertionChallenge struct {
	// Challenge is the 32-byte CSPRNG server challenge stored transiently in KV.
	Challenge []byte

	// OptionsJSON is the serialized PublicKeyCredentialRequestOptions payload
	// returned to the browser.
	OptionsJSON []byte

	// ExpiresAt is the UTC expiration timestamp of Challenge.
	ExpiresAt time.Time
}

// String implements [fmt.Stringer] and redacts Challenge bytes.
func (c WebAuthnAssertionChallenge) String() string {
	return fmt.Sprintf("WebAuthnAssertionChallenge{expires_at=%s challenge=%s}", c.ExpiresAt.Format(time.RFC3339), redactedPlaceholder)
}

// GoString implements [fmt.GoStringer] and redacts Challenge bytes.
func (c WebAuthnAssertionChallenge) GoString() string {
	return c.String()
}

// LogValue implements [slog.LogValuer] and emits only non-secret expiration metadata.
func (c WebAuthnAssertionChallenge) LogValue() slog.Value {
	return slog.GroupValue(
		slog.Time("expires_at", c.ExpiresAt),
		slog.String("challenge", redactedPlaceholder),
	)
}

// StoredWebAuthnCredential represents the encrypted WebAuthn / Passkey
// credential fields persisted in user_admin.mfa_credentials.
type StoredWebAuthnCredential struct {
	// RowID is the RFC 9562 UUIDv7 primary key of user_admin.mfa_credentials.
	RowID uuid.UUID

	// CredentialID is the raw WebAuthn authenticator credential identifier.
	CredentialID []byte

	// PublicKeyEnc is the row-bound ppenc1 AEAD ciphertext of the COSE_Key CBOR
	// public key stored in user_admin.mfa_credentials.public_key_enc.
	PublicKeyEnc []byte

	// SignCount is the last accepted monotonic authenticator signature counter.
	SignCount uint32

	// COSEAlgorithm records the verified COSE signature algorithm identifier.
	COSEAlgorithm int64
}

// WebAuthnEngine implements pure-Go W3C WebAuthn / Passkey registration and
// assertion verification (ES256, ES384, ES512, EdDSA, RS256) with row-, user-,
// and credential-bound ppenc1 AEAD encryption of public_key_enc using
// user-admin's schema DEK ring and monotonic sign_count clone detection
// (ADR-0010, ADR-0011, ADR-0024).
//
// All methods on WebAuthnEngine are safe for concurrent use by multiple
// goroutines.
type WebAuthnEngine struct {
	cfg        WebAuthnConfig
	rpIDHash   [sha256.Size]byte
	origins    []string
	schemaRing *sharedcrypto.KeyRing
	nowFn      func() time.Time
}

// NewWebAuthnEngine constructs a validated [WebAuthnEngine] backed by
// user-admin's schema [sharedcrypto.KeyRing].
func NewWebAuthnEngine(
	cfg WebAuthnConfig,
	schemaRing *sharedcrypto.KeyRing,
	opts ...WebAuthnOption,
) (*WebAuthnEngine, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if schemaRing == nil {
		return nil, fmt.Errorf("%w: schema key ring must not be nil", domain.ErrInvalidArgument)
	}

	cleanedCfg := cfg
	cleanedCfg.RPID = strings.TrimSpace(cfg.RPID)
	cleanedCfg.RPName = strings.TrimSpace(cfg.RPName)
	if cleanedCfg.ChallengeTTL == 0 {
		cleanedCfg.ChallengeTTL = DefaultWebAuthnChallengeTTL
	}

	origins := make([]string, 0, len(cfg.AllowedOrigins))
	for _, o := range cfg.AllowedOrigins {
		origins = append(origins, strings.TrimSpace(o))
	}
	cleanedCfg.AllowedOrigins = origins

	eng := &WebAuthnEngine{
		cfg:        cleanedCfg,
		rpIDHash:   sha256.Sum256([]byte(cleanedCfg.RPID)),
		origins:    origins,
		schemaRing: schemaRing,
		nowFn:      time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(eng)
		}
	}
	return eng, nil
}

// WebAuthnPublicKeyAAD builds the canonical ppenc1 AAD binding
// user_admin.mfa_credentials.public_key_enc permanently to credentialRowID,
// userID, and rawCredentialID (ADR-0024).
func WebAuthnPublicKeyAAD(userID uuid.UserID, credentialRowID uuid.UUID, rawCredentialID []byte) (sharedcrypto.AAD, error) {
	if userID.IsNil() {
		return sharedcrypto.AAD{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	if credentialRowID.IsNil() {
		return sharedcrypto.AAD{}, fmt.Errorf("%w: credential row_id must not be nil", domain.ErrInvalidArgument)
	}
	if len(rawCredentialID) == 0 || len(rawCredentialID) > webAuthnMaxCredentialIDLen {
		return sharedcrypto.AAD{}, fmt.Errorf("%w: webauthn credential_id length %d out of range [1,%d]", domain.ErrInvalidArgument, len(rawCredentialID), webAuthnMaxCredentialIDLen)
	}
	encodedCredID := base64.RawURLEncoding.EncodeToString(rawCredentialID)
	return sharedcrypto.ScopedColumnAAD(
		SchemaName,
		mfaCredentialsTableName,
		webAuthnPublicKeyColumnName,
		credentialRowID.String(),
		userID.String(),
		encodedCredID,
	), nil
}

// BeginRegistration generates a 256-bit crypto/rand challenge and W3C
// PublicKeyCredentialCreationOptions JSON using userID's opaque non-PII UUIDv7
// bytes as the WebAuthn user handle.
func (e *WebAuthnEngine) BeginRegistration(
	userID uuid.UserID,
	userHandleLabel, userDisplayName string,
	excludeCredentialIDs [][]byte,
) (WebAuthnRegistrationChallenge, error) {
	if e == nil || e.schemaRing == nil {
		return WebAuthnRegistrationChallenge{}, fmt.Errorf("%w: webauthn engine is not initialized", domain.ErrFailedPrecondition)
	}
	if userID.IsNil() {
		return WebAuthnRegistrationChallenge{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	userHandleLabel = strings.TrimSpace(userHandleLabel)
	userDisplayName = strings.TrimSpace(userDisplayName)
	if userHandleLabel == "" || userDisplayName == "" {
		return WebAuthnRegistrationChallenge{}, fmt.Errorf("%w: webauthn user label and display name are required", domain.ErrInvalidArgument)
	}

	challenge := make([]byte, WebAuthnChallengeBytes)
	if _, err := rand.Read(challenge); err != nil {
		return WebAuthnRegistrationChallenge{}, fmt.Errorf("generate webauthn registration challenge: %w", err)
	}

	uv := "preferred"
	if e.cfg.RequireUserVerification {
		uv = "required"
	}

	type credDescriptor struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	}
	excluded := make([]credDescriptor, 0, len(excludeCredentialIDs))
	for _, cid := range excludeCredentialIDs {
		if len(cid) > 0 {
			excluded = append(excluded, credDescriptor{
				Type: "public-key",
				ID:   base64.RawURLEncoding.EncodeToString(cid),
			})
		}
	}

	uidBytes := userID.UUID().Bytes()
	options := map[string]any{
		"challenge": base64.RawURLEncoding.EncodeToString(challenge),
		"rp": map[string]string{
			"id":   e.cfg.RPID,
			"name": e.cfg.RPName,
		},
		"user": map[string]string{
			"id":          base64.RawURLEncoding.EncodeToString(uidBytes[:]),
			"name":        userHandleLabel,
			"displayName": userDisplayName,
		},
		"pubKeyCredParams": []map[string]any{
			{"type": "public-key", "alg": coseAlgES256},
			{"type": "public-key", "alg": coseAlgEdDSA},
			{"type": "public-key", "alg": coseAlgES384},
			{"type": "public-key", "alg": coseAlgRS256},
		},
		"timeout":     e.cfg.ChallengeTTL.Milliseconds(),
		"attestation": "none",
		"authenticatorSelection": map[string]any{
			"residentKey":      "preferred",
			"userVerification": uv,
		},
		"excludeCredentials": excluded,
	}

	optsJSON, err := json.Marshal(options)
	if err != nil {
		sharedcrypto.ZeroBytes(challenge)
		return WebAuthnRegistrationChallenge{}, fmt.Errorf("marshal webauthn registration options: %w", err)
	}

	return WebAuthnRegistrationChallenge{
		Challenge:   challenge,
		OptionsJSON: optsJSON,
		ExpiresAt:   e.nowFn().UTC().Add(e.cfg.ChallengeTTL),
	}, nil
}

// FinishRegistration verifies a browser WebAuthn registration attestation
// payload against expectedChallenge, validates clientDataJSON, RP ID hash,
// authenticator flags, and the embedded COSE public key, and seals the raw
// COSE_Key CBOR into public_key_enc using row-, user-, and credential-bound
// ppenc1 AEAD.
//
// If credentialRowID is nil, a fresh RFC 9562 UUIDv7 is allocated.
func (e *WebAuthnEngine) FinishRegistration(
	ctx context.Context,
	userID uuid.UserID,
	credentialRowID uuid.UUID,
	expectedChallenge []byte,
	attestationJSON []byte,
) (StoredWebAuthnCredential, error) {
	if err := e.ensureReady(ctx); err != nil {
		return StoredWebAuthnCredential{}, err
	}
	if userID.IsNil() {
		return StoredWebAuthnCredential{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}
	if len(expectedChallenge) < webAuthnMinChallengeLen {
		return StoredWebAuthnCredential{}, fmt.Errorf("%w: expected challenge length %d below %d bytes", ErrInvalidWebAuthn, len(expectedChallenge), webAuthnMinChallengeLen)
	}
	if len(attestationJSON) == 0 || len(attestationJSON) > cborMaxPayloadSize {
		return StoredWebAuthnCredential{}, fmt.Errorf("%w: attestation payload size invalid", ErrInvalidWebAuthn)
	}

	if credentialRowID.IsNil() {
		var err error
		credentialRowID, err = uuid.NewV7()
		if err != nil {
			return StoredWebAuthnCredential{}, fmt.Errorf("generate webauthn credential uuidv7: %w", err)
		}
	}

	var payload struct {
		ID       string `json:"id"`
		RawID    string `json:"rawId"`
		Type     string `json:"type"`
		Response struct {
			ClientDataJSON    string `json:"clientDataJSON"`
			AttestationObject string `json:"attestationObject"`
		} `json:"response"`
	}
	if err := json.Unmarshal(attestationJSON, &payload); err != nil {
		return StoredWebAuthnCredential{}, fmt.Errorf("%w: decode attestation json: %w", ErrInvalidWebAuthn, err)
	}
	if payload.Type != "public-key" {
		return StoredWebAuthnCredential{}, fmt.Errorf("%w: unsupported credential type %q", ErrInvalidWebAuthn, payload.Type)
	}

	rawClientData, err := decodeWebAuthnBase64URL(payload.Response.ClientDataJSON)
	if err != nil {
		return StoredWebAuthnCredential{}, fmt.Errorf("%w: decode clientDataJSON: %w", ErrInvalidWebAuthn, err)
	}
	if cdErr := e.verifyClientData(rawClientData, "webauthn.create", expectedChallenge); cdErr != nil {
		return StoredWebAuthnCredential{}, cdErr
	}

	rawAttObj, err := decodeWebAuthnBase64URL(payload.Response.AttestationObject)
	if err != nil {
		return StoredWebAuthnCredential{}, fmt.Errorf("%w: decode attestationObject: %w", ErrInvalidWebAuthn, err)
	}
	authData, err := extractAuthDataFromAttestationObject(rawAttObj)
	if err != nil {
		return StoredWebAuthnCredential{}, err
	}

	parsedAuth, err := e.parseAndValidateAuthData(authData, true)
	if err != nil {
		return StoredWebAuthnCredential{}, err
	}

	if payload.RawID != "" {
		rawID, decErr := decodeWebAuthnBase64URL(payload.RawID)
		if decErr != nil || subtle.ConstantTimeCompare(rawID, parsedAuth.credentialID) != 1 {
			return StoredWebAuthnCredential{}, fmt.Errorf("%w: rawId does not match attested credential ID", ErrInvalidWebAuthn)
		}
	}

	parsedKey, err := parseCOSEPublicKey(parsedAuth.cosePublicKeyBytes)
	if err != nil {
		return StoredWebAuthnCredential{}, err
	}

	sealedPubKey, err := e.SealPublicKey(ctx, userID, credentialRowID, parsedAuth.credentialID, parsedAuth.cosePublicKeyBytes)
	if err != nil {
		return StoredWebAuthnCredential{}, err
	}

	return StoredWebAuthnCredential{
		RowID:         credentialRowID,
		CredentialID:  parsedAuth.credentialID,
		PublicKeyEnc:  sealedPubKey,
		SignCount:     parsedAuth.signCount,
		COSEAlgorithm: parsedKey.alg,
	}, nil
}

// BeginAssertion generates a 256-bit crypto/rand assertion challenge and W3C
// PublicKeyCredentialRequestOptions JSON for MFA login or Tier H step-up.
func (e *WebAuthnEngine) BeginAssertion(allowCredentialIDs [][]byte) (WebAuthnAssertionChallenge, error) {
	if e == nil || e.schemaRing == nil {
		return WebAuthnAssertionChallenge{}, fmt.Errorf("%w: webauthn engine is not initialized", domain.ErrFailedPrecondition)
	}

	challenge := make([]byte, WebAuthnChallengeBytes)
	if _, err := rand.Read(challenge); err != nil {
		return WebAuthnAssertionChallenge{}, fmt.Errorf("generate webauthn assertion challenge: %w", err)
	}

	uv := "preferred"
	if e.cfg.RequireUserVerification {
		uv = "required"
	}

	type credDescriptor struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	}
	allowed := make([]credDescriptor, 0, len(allowCredentialIDs))
	for _, cid := range allowCredentialIDs {
		if len(cid) > 0 {
			allowed = append(allowed, credDescriptor{
				Type: "public-key",
				ID:   base64.RawURLEncoding.EncodeToString(cid),
			})
		}
	}

	options := map[string]any{
		"challenge":        base64.RawURLEncoding.EncodeToString(challenge),
		"rpId":             e.cfg.RPID,
		"timeout":          e.cfg.ChallengeTTL.Milliseconds(),
		"userVerification": uv,
		"allowCredentials": allowed,
	}
	optsJSON, err := json.Marshal(options)
	if err != nil {
		sharedcrypto.ZeroBytes(challenge)
		return WebAuthnAssertionChallenge{}, fmt.Errorf("marshal webauthn assertion options: %w", err)
	}

	return WebAuthnAssertionChallenge{
		Challenge:   challenge,
		OptionsJSON: optsJSON,
		ExpiresAt:   e.nowFn().UTC().Add(e.cfg.ChallengeTTL),
	}, nil
}

// VerifyAssertion verifies a WebAuthn assertion payload against
// expectedChallenge and cred, decrypting cred.PublicKeyEnc under row-, user-,
// and credential-bound ppenc1 AAD, verifying the cryptographic signature over
// authenticatorData || SHA-256(clientDataJSON), and enforcing W3C monotonic
// sign_count clone detection ([ErrWebAuthnCloneDetected]).
//
// On success, VerifyAssertion returns the authenticator's new sign_count to be
// persisted in user_admin.mfa_credentials.sign_count.
func (e *WebAuthnEngine) VerifyAssertion(
	ctx context.Context,
	userID uuid.UserID,
	cred StoredWebAuthnCredential,
	expectedChallenge []byte,
	assertionJSON []byte,
) (uint32, error) {
	if err := e.ensureReady(ctx); err != nil {
		return 0, err
	}
	if len(expectedChallenge) < webAuthnMinChallengeLen {
		return 0, fmt.Errorf("%w: expected challenge length %d below %d bytes", ErrInvalidWebAuthn, len(expectedChallenge), webAuthnMinChallengeLen)
	}
	if len(assertionJSON) == 0 || len(assertionJSON) > cborMaxPayloadSize {
		return 0, fmt.Errorf("%w: assertion payload size invalid", ErrInvalidWebAuthn)
	}

	var payload struct {
		ID       string `json:"id"`
		RawID    string `json:"rawId"`
		Type     string `json:"type"`
		Response struct {
			ClientDataJSON    string `json:"clientDataJSON"`
			AuthenticatorData string `json:"authenticatorData"`
			Signature         string `json:"signature"`
		} `json:"response"`
	}
	if err := json.Unmarshal(assertionJSON, &payload); err != nil {
		return 0, fmt.Errorf("%w: decode assertion json: %w", ErrInvalidWebAuthn, err)
	}
	if payload.Type != "public-key" {
		return 0, fmt.Errorf("%w: unsupported credential type %q", ErrInvalidWebAuthn, payload.Type)
	}

	rawIDStr := payload.RawID
	if rawIDStr == "" {
		rawIDStr = payload.ID
	}
	rawID, err := decodeWebAuthnBase64URL(rawIDStr)
	if err != nil || subtle.ConstantTimeCompare(rawID, cred.CredentialID) != 1 {
		return 0, fmt.Errorf("%w: assertion credential ID mismatch", ErrInvalidWebAuthn)
	}

	rawClientData, err := decodeWebAuthnBase64URL(payload.Response.ClientDataJSON)
	if err != nil {
		return 0, fmt.Errorf("%w: decode clientDataJSON: %w", ErrInvalidWebAuthn, err)
	}
	if cdErr := e.verifyClientData(rawClientData, "webauthn.get", expectedChallenge); cdErr != nil {
		return 0, cdErr
	}

	authData, err := decodeWebAuthnBase64URL(payload.Response.AuthenticatorData)
	if err != nil {
		return 0, fmt.Errorf("%w: decode authenticatorData: %w", ErrInvalidWebAuthn, err)
	}
	parsedAuth, err := e.parseAndValidateAuthData(authData, false)
	if err != nil {
		return 0, err
	}

	signature, err := decodeWebAuthnBase64URL(payload.Response.Signature)
	if err != nil || len(signature) == 0 {
		return 0, fmt.Errorf("%w: invalid assertion signature encoding", ErrInvalidWebAuthn)
	}

	cosePubKeyBytes, err := e.OpenPublicKey(ctx, userID, cred.RowID, cred.CredentialID, cred.PublicKeyEnc)
	if err != nil {
		return 0, err
	}
	parsedKey, err := parseCOSEPublicKey(cosePubKeyBytes)
	if err != nil {
		return 0, err
	}

	clientDataHash := sha256.Sum256(rawClientData)
	signedPayload := make([]byte, len(authData)+len(clientDataHash))
	copy(signedPayload, authData)
	copy(signedPayload[len(authData):], clientDataHash[:])

	if err := verifyCOSESignature(parsedKey, signedPayload, signature); err != nil {
		return 0, err
	}

	// W3C WebAuthn §7.2 step 21 monotonic counter clone detection: authenticators
	// without counters report 0 on both registration and assertion; once either
	// stored or reported counter is non-zero, reported MUST strictly advance.
	if (parsedAuth.signCount > 0 || cred.SignCount > 0) && parsedAuth.signCount <= cred.SignCount {
		return 0, fmt.Errorf("%w: reported %d <= stored %d", ErrWebAuthnCloneDetected, parsedAuth.signCount, cred.SignCount)
	}

	return parsedAuth.signCount, nil
}

// SealPublicKey validates rawCOSEPublicKey and encrypts it into a row-, user-,
// and credential-bound ppenc1 AEAD ciphertext for
// user_admin.mfa_credentials.public_key_enc.
func (e *WebAuthnEngine) SealPublicKey(
	ctx context.Context,
	userID uuid.UserID,
	credentialRowID uuid.UUID,
	rawCredentialID []byte,
	rawCOSEPublicKey []byte,
) ([]byte, error) {
	if err := e.ensureReady(ctx); err != nil {
		return nil, err
	}
	if _, err := parseCOSEPublicKey(rawCOSEPublicKey); err != nil {
		return nil, err
	}
	aad, err := WebAuthnPublicKeyAAD(userID, credentialRowID, rawCredentialID)
	if err != nil {
		return nil, err
	}
	sealed, err := e.schemaRing.Seal(ctx, aad, rawCOSEPublicKey)
	if err != nil {
		return nil, fmt.Errorf("seal mfa_credentials.public_key_enc: %w", err)
	}
	return sealed, nil
}

// OpenPublicKey decrypts and authenticates publicKeyEnc against row-, user-,
// and credential-bound ppenc1 AAD, failing with [sharedcrypto.ErrCiphertextTampered]
// on any row, user, or credential_id swap.
func (e *WebAuthnEngine) OpenPublicKey(
	ctx context.Context,
	userID uuid.UserID,
	credentialRowID uuid.UUID,
	rawCredentialID []byte,
	publicKeyEnc []byte,
) ([]byte, error) {
	if err := e.ensureReady(ctx); err != nil {
		return nil, err
	}
	if len(publicKeyEnc) == 0 {
		return nil, fmt.Errorf("%w: encrypted WebAuthn public key is empty", domain.ErrInvalidArgument)
	}
	aad, err := WebAuthnPublicKeyAAD(userID, credentialRowID, rawCredentialID)
	if err != nil {
		return nil, err
	}
	plain, err := e.schemaRing.Open(ctx, aad, publicKeyEnc)
	if err != nil {
		return nil, fmt.Errorf("open mfa_credentials.public_key_enc: %w", err)
	}
	return plain, nil
}

// String implements [fmt.Stringer] and emits only non-secret Relying Party
// configuration.
func (e *WebAuthnEngine) String() string {
	if e == nil {
		return "WebAuthnEngine{<nil>}"
	}
	return fmt.Sprintf(
		"WebAuthnEngine{rp_id=%q origins=%d require_uv=%v ttl=%s}",
		e.cfg.RPID,
		len(e.origins),
		e.cfg.RequireUserVerification,
		e.cfg.ChallengeTTL,
	)
}

// GoString implements [fmt.GoStringer] and emits only non-secret Relying Party
// configuration.
func (e *WebAuthnEngine) GoString() string {
	return e.String()
}

// LogValue implements [slog.LogValuer] and emits only non-secret Relying Party
// metadata.
func (e *WebAuthnEngine) LogValue() slog.Value {
	if e == nil {
		return slog.StringValue("WebAuthnEngine{<nil>}")
	}
	return slog.GroupValue(
		slog.String("rp_id", e.cfg.RPID),
		slog.Int("allowed_origin_count", len(e.origins)),
		slog.Bool("require_user_verification", e.cfg.RequireUserVerification),
		slog.Duration("challenge_ttl", e.cfg.ChallengeTTL),
	)
}

// EncodeCOSEPublicKey encodes a standard Go cryptographic public key
// (*ecdsa.PublicKey on P-256/P-384/P-521, ed25519.PublicKey, or
// *rsa.PublicKey >= 2048 bits) into canonical RFC 9052 COSE_Key CBOR bytes.
func EncodeCOSEPublicKey(pub stdcrypto.PublicKey) ([]byte, error) {
	switch k := pub.(type) {
	case *ecdsa.PublicKey:
		if k == nil || k.Curve == nil {
			return nil, fmt.Errorf("%w: nil ecdsa public key", ErrInvalidWebAuthn)
		}
		var (
			alg      int64
			crv      int64
			coordLen int
		)
		switch k.Curve {
		case elliptic.P256():
			alg, crv, coordLen = coseAlgES256, coseCrvP256, 32
		case elliptic.P384():
			alg, crv, coordLen = coseAlgES384, coseCrvP384, 48
		case elliptic.P521():
			alg, crv, coordLen = coseAlgES512, coseCrvP521, 66
		default:
			return nil, fmt.Errorf("%w: unsupported ecdsa curve", ErrInvalidWebAuthn)
		}
		uncompressed, err := k.Bytes()
		if err != nil {
			return nil, fmt.Errorf("%w: encode ecdsa public key: %w", ErrInvalidWebAuthn, err)
		}
		if len(uncompressed) != 1+2*coordLen || uncompressed[0] != 0x04 {
			return nil, fmt.Errorf("%w: unexpected uncompressed ecdsa point encoding", ErrInvalidWebAuthn)
		}
		xBytes := uncompressed[1 : 1+coordLen]
		yBytes := uncompressed[1+coordLen:]

		var out []byte
		out = appendCBORHeader(out, 5, 5)
		out = appendCBORInt(out, 1)
		out = appendCBORInt(out, coseKtyEC2)
		out = appendCBORInt(out, 3)
		out = appendCBORInt(out, alg)
		out = appendCBORInt(out, -1)
		out = appendCBORInt(out, crv)
		out = appendCBORInt(out, -2)
		out = appendCBORBytes(out, xBytes)
		out = appendCBORInt(out, -3)
		out = appendCBORBytes(out, yBytes)
		return out, nil

	case ed25519.PublicKey:
		if len(k) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("%w: invalid ed25519 public key length %d", ErrInvalidWebAuthn, len(k))
		}
		var out []byte
		out = appendCBORHeader(out, 5, 4)
		out = appendCBORInt(out, 1)
		out = appendCBORInt(out, coseKtyOKP)
		out = appendCBORInt(out, 3)
		out = appendCBORInt(out, coseAlgEdDSA)
		out = appendCBORInt(out, -1)
		out = appendCBORInt(out, coseCrvEd25519)
		out = appendCBORInt(out, -2)
		out = appendCBORBytes(out, k)
		return out, nil

	case *rsa.PublicKey:
		if k == nil || k.N == nil || k.E < 3 {
			return nil, fmt.Errorf("%w: invalid rsa public key", ErrInvalidWebAuthn)
		}
		nBytes := k.N.Bytes()
		if len(nBytes) < webAuthnMinRSAModulusBytes {
			return nil, fmt.Errorf("%w: rsa modulus %d bytes below 2048-bit minimum", ErrInvalidWebAuthn, len(nBytes))
		}
		eBytes := big.NewInt(int64(k.E)).Bytes()
		var out []byte
		out = appendCBORHeader(out, 5, 4)
		out = appendCBORInt(out, 1)
		out = appendCBORInt(out, coseKtyRSA)
		out = appendCBORInt(out, 3)
		out = appendCBORInt(out, coseAlgRS256)
		out = appendCBORInt(out, -1)
		out = appendCBORBytes(out, nBytes)
		out = appendCBORInt(out, -2)
		out = appendCBORBytes(out, eBytes)
		return out, nil

	default:
		return nil, fmt.Errorf("%w: unsupported public key type %T", ErrInvalidWebAuthn, pub)
	}
}

func (e *WebAuthnEngine) ensureReady(ctx context.Context) error {
	if e == nil || e.schemaRing == nil {
		return fmt.Errorf("%w: webauthn engine is not initialized", domain.ErrFailedPrecondition)
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("webauthn operation canceled: %w", err)
		}
	}
	return nil
}

func (e *WebAuthnEngine) verifyClientData(rawClientData []byte, expectedType string, expectedChallenge []byte) error {
	var cd struct {
		Type        string `json:"type"`
		Challenge   string `json:"challenge"`
		Origin      string `json:"origin"`
		CrossOrigin bool   `json:"crossOrigin"`
	}
	if err := json.Unmarshal(rawClientData, &cd); err != nil {
		return fmt.Errorf("%w: unmarshal clientDataJSON: %w", ErrInvalidWebAuthn, err)
	}
	if cd.Type != expectedType {
		return fmt.Errorf("%w: clientData type %q does not match %q", ErrInvalidWebAuthn, cd.Type, expectedType)
	}
	gotChallenge, err := decodeWebAuthnBase64URL(cd.Challenge)
	if err != nil || subtle.ConstantTimeCompare(gotChallenge, expectedChallenge) != 1 {
		return fmt.Errorf("%w: clientData challenge mismatch", ErrInvalidWebAuthn)
	}
	if !slices.Contains(e.origins, cd.Origin) {
		return fmt.Errorf("%w: clientData origin %q not allowed", ErrInvalidWebAuthn, cd.Origin)
	}
	if cd.CrossOrigin {
		return fmt.Errorf("%w: cross-origin WebAuthn ceremonies are forbidden", ErrInvalidWebAuthn)
	}
	return nil
}

type parsedAuthData struct {
	flags              byte
	signCount          uint32
	credentialID       []byte
	cosePublicKeyBytes []byte
}

func (e *WebAuthnEngine) parseAndValidateAuthData(authData []byte, expectAttestedCred bool) (parsedAuthData, error) {
	if len(authData) < webAuthnMinAuthDataLen {
		return parsedAuthData{}, fmt.Errorf("%w: authenticatorData length %d shorter than %d", ErrInvalidWebAuthn, len(authData), webAuthnMinAuthDataLen)
	}
	if subtle.ConstantTimeCompare(authData[:sha256.Size], e.rpIDHash[:]) != 1 {
		return parsedAuthData{}, fmt.Errorf("%w: authenticatorData rpIdHash mismatch", ErrInvalidWebAuthn)
	}

	flags := authData[32]
	if flags&webAuthnFlagUP == 0 {
		return parsedAuthData{}, fmt.Errorf("%w: authenticatorData User Present (UP) flag not set", ErrInvalidWebAuthn)
	}
	if e.cfg.RequireUserVerification && flags&webAuthnFlagUV == 0 {
		return parsedAuthData{}, fmt.Errorf("%w: authenticatorData User Verified (UV) flag required", ErrInvalidWebAuthn)
	}

	signCount := binary.BigEndian.Uint32(authData[33:37])
	out := parsedAuthData{
		flags:     flags,
		signCount: signCount,
	}

	if !expectAttestedCred {
		return out, nil
	}
	if flags&webAuthnFlagAT == 0 {
		return parsedAuthData{}, fmt.Errorf("%w: registration authenticatorData missing Attested Credential Data (AT) flag", ErrInvalidWebAuthn)
	}

	offset := webAuthnMinAuthDataLen + webAuthnAAGUIDLen
	if len(authData) < offset+2 {
		return parsedAuthData{}, fmt.Errorf("%w: truncated attested credential data header", ErrInvalidWebAuthn)
	}
	credIDLen := int(binary.BigEndian.Uint16(authData[offset : offset+2]))
	offset += 2
	if credIDLen == 0 || credIDLen > webAuthnMaxCredentialIDLen || len(authData) <= offset+credIDLen {
		return parsedAuthData{}, fmt.Errorf("%w: invalid attested credential ID length %d", ErrInvalidWebAuthn, credIDLen)
	}

	credID := make([]byte, credIDLen)
	copy(credID, authData[offset:offset+credIDLen])
	offset += credIDLen

	// Decode the COSE_Key CBOR map prefix cleanly even if optional extensions follow.
	keySlice := authData[offset:]
	dec := &cborDecoder{data: keySlice}
	if _, err := dec.decodeItem(0); err != nil {
		return parsedAuthData{}, fmt.Errorf("%w: decode attested COSE public key CBOR: %w", ErrInvalidWebAuthn, err)
	}
	rawCOSE := make([]byte, dec.pos)
	copy(rawCOSE, keySlice[:dec.pos])

	out.credentialID = credID
	out.cosePublicKeyBytes = rawCOSE
	return out, nil
}

type parsedCOSEKey struct {
	alg int64
	pub stdcrypto.PublicKey
}

func parseCOSEPublicKey(raw []byte) (parsedCOSEKey, error) {
	if len(raw) == 0 || len(raw) > cborMaxPayloadSize {
		return parsedCOSEKey{}, fmt.Errorf("%w: invalid COSE public key length %d", ErrInvalidWebAuthn, len(raw))
	}
	dec := &cborDecoder{data: raw}
	val, err := dec.decodeItem(0)
	if err != nil {
		return parsedCOSEKey{}, fmt.Errorf("%w: decode COSE key CBOR: %w", ErrInvalidWebAuthn, err)
	}
	if dec.pos != len(raw) {
		return parsedCOSEKey{}, fmt.Errorf("%w: trailing bytes after COSE key CBOR", ErrInvalidWebAuthn)
	}
	m, ok := val.(map[any]any)
	if !ok {
		return parsedCOSEKey{}, fmt.Errorf("%w: COSE key must be a CBOR map", ErrInvalidWebAuthn)
	}

	kty, ok := cborMapInt(m, 1)
	if !ok {
		return parsedCOSEKey{}, fmt.Errorf("%w: COSE key missing kty (1)", ErrInvalidWebAuthn)
	}
	alg, ok := cborMapInt(m, 3)
	if !ok {
		return parsedCOSEKey{}, fmt.Errorf("%w: COSE key missing alg (3)", ErrInvalidWebAuthn)
	}

	switch kty {
	case coseKtyEC2:
		crv, hasCrv := cborMapInt(m, -1)
		xBytes, hasX := cborMapBytes(m, -2)
		yBytes, hasY := cborMapBytes(m, -3)
		if !hasCrv || !hasX || !hasY {
			return parsedCOSEKey{}, fmt.Errorf("%w: incomplete EC2 COSE key", ErrInvalidWebAuthn)
		}
		var (
			curve    elliptic.Curve
			coordLen int
		)
		switch {
		case alg == coseAlgES256 && crv == coseCrvP256:
			curve, coordLen = elliptic.P256(), 32
		case alg == coseAlgES384 && crv == coseCrvP384:
			curve, coordLen = elliptic.P384(), 48
		case alg == coseAlgES512 && crv == coseCrvP521:
			curve, coordLen = elliptic.P521(), 66
		default:
			return parsedCOSEKey{}, fmt.Errorf("%w: unsupported EC2 alg=%d crv=%d", ErrInvalidWebAuthn, alg, crv)
		}
		if len(xBytes) != coordLen || len(yBytes) != coordLen {
			return parsedCOSEKey{}, fmt.Errorf("%w: EC2 coordinate length mismatch (want %d)", ErrInvalidWebAuthn, coordLen)
		}
		uncompressed := make([]byte, 1+2*coordLen)
		uncompressed[0] = 0x04
		copy(uncompressed[1:1+coordLen], xBytes)
		copy(uncompressed[1+coordLen:], yBytes)
		pub, curveErr := ecdsa.ParseUncompressedPublicKey(curve, uncompressed)
		if curveErr != nil {
			return parsedCOSEKey{}, fmt.Errorf("%w: EC2 point not on curve: %w", ErrInvalidWebAuthn, curveErr)
		}
		return parsedCOSEKey{alg: alg, pub: pub}, nil

	case coseKtyOKP:
		crv, hasCrv := cborMapInt(m, -1)
		xBytes, hasX := cborMapBytes(m, -2)
		if !hasCrv || !hasX || alg != coseAlgEdDSA || crv != coseCrvEd25519 {
			return parsedCOSEKey{}, fmt.Errorf("%w: unsupported OKP alg=%d crv=%d", ErrInvalidWebAuthn, alg, crv)
		}
		if len(xBytes) != ed25519.PublicKeySize {
			return parsedCOSEKey{}, fmt.Errorf("%w: Ed25519 public key length %d invalid", ErrInvalidWebAuthn, len(xBytes))
		}
		pub := make(ed25519.PublicKey, ed25519.PublicKeySize)
		copy(pub, xBytes)
		return parsedCOSEKey{alg: alg, pub: pub}, nil

	case coseKtyRSA:
		nBytes, hasN := cborMapBytes(m, -1)
		eBytes, hasE := cborMapBytes(m, -2)
		if !hasN || !hasE || alg != coseAlgRS256 {
			return parsedCOSEKey{}, fmt.Errorf("%w: unsupported RSA alg=%d", ErrInvalidWebAuthn, alg)
		}
		if len(nBytes) < webAuthnMinRSAModulusBytes || len(eBytes) == 0 || len(eBytes) > 8 {
			return parsedCOSEKey{}, fmt.Errorf("%w: RSA modulus or exponent out of bounds", ErrInvalidWebAuthn)
		}
		eBig := new(big.Int).SetBytes(eBytes)
		if !eBig.IsInt64() || eBig.Int64() < 3 || eBig.Int64() > math.MaxInt32 {
			return parsedCOSEKey{}, fmt.Errorf("%w: RSA exponent out of range", ErrInvalidWebAuthn)
		}
		pub := &rsa.PublicKey{
			N: new(big.Int).SetBytes(nBytes),
			E: int(eBig.Int64()),
		}
		return parsedCOSEKey{alg: alg, pub: pub}, nil

	default:
		return parsedCOSEKey{}, fmt.Errorf("%w: unsupported COSE kty %d", ErrInvalidWebAuthn, kty)
	}
}

func verifyCOSESignature(key parsedCOSEKey, payload, signature []byte) error {
	switch key.alg {
	case coseAlgES256:
		pub, ok := key.pub.(*ecdsa.PublicKey)
		if !ok {
			return fmt.Errorf("%w: ES256 key type mismatch", ErrInvalidWebAuthn)
		}
		digest := sha256.Sum256(payload)
		if !ecdsa.VerifyASN1(pub, digest[:], signature) {
			return fmt.Errorf("%w: ES256 signature verification failed", ErrInvalidWebAuthn)
		}
		return nil

	case coseAlgES384:
		pub, ok := key.pub.(*ecdsa.PublicKey)
		if !ok {
			return fmt.Errorf("%w: ES384 key type mismatch", ErrInvalidWebAuthn)
		}
		digest := sha512.Sum384(payload)
		if !ecdsa.VerifyASN1(pub, digest[:], signature) {
			return fmt.Errorf("%w: ES384 signature verification failed", ErrInvalidWebAuthn)
		}
		return nil

	case coseAlgES512:
		pub, ok := key.pub.(*ecdsa.PublicKey)
		if !ok {
			return fmt.Errorf("%w: ES512 key type mismatch", ErrInvalidWebAuthn)
		}
		digest := sha512.Sum512(payload)
		if !ecdsa.VerifyASN1(pub, digest[:], signature) {
			return fmt.Errorf("%w: ES512 signature verification failed", ErrInvalidWebAuthn)
		}
		return nil

	case coseAlgEdDSA:
		pub, ok := key.pub.(ed25519.PublicKey)
		if !ok {
			return fmt.Errorf("%w: EdDSA key type mismatch", ErrInvalidWebAuthn)
		}
		if len(signature) != ed25519.SignatureSize || !ed25519.Verify(pub, payload, signature) {
			return fmt.Errorf("%w: EdDSA signature verification failed", ErrInvalidWebAuthn)
		}
		return nil

	case coseAlgRS256:
		pub, ok := key.pub.(*rsa.PublicKey)
		if !ok {
			return fmt.Errorf("%w: RS256 key type mismatch", ErrInvalidWebAuthn)
		}
		digest := sha256.Sum256(payload)
		if err := rsa.VerifyPKCS1v15(pub, stdcrypto.SHA256, digest[:], signature); err != nil {
			return fmt.Errorf("%w: RS256 signature verification failed", ErrInvalidWebAuthn)
		}
		return nil

	default:
		return fmt.Errorf("%w: unsupported COSE algorithm %d", ErrInvalidWebAuthn, key.alg)
	}
}

func extractAuthDataFromAttestationObject(raw []byte) ([]byte, error) {
	if len(raw) == 0 || len(raw) > cborMaxPayloadSize {
		return nil, fmt.Errorf("%w: attestationObject length %d invalid", ErrInvalidWebAuthn, len(raw))
	}
	dec := &cborDecoder{data: raw}
	val, err := dec.decodeItem(0)
	if err != nil {
		return nil, fmt.Errorf("%w: decode attestationObject CBOR: %w", ErrInvalidWebAuthn, err)
	}
	if dec.pos != len(raw) {
		return nil, fmt.Errorf("%w: trailing bytes in attestationObject CBOR", ErrInvalidWebAuthn)
	}
	m, ok := val.(map[any]any)
	if !ok {
		return nil, fmt.Errorf("%w: attestationObject must be a CBOR map", ErrInvalidWebAuthn)
	}
	rawAuth, exists := m["authData"]
	if !exists {
		return nil, fmt.Errorf("%w: attestationObject missing authData", ErrInvalidWebAuthn)
	}
	authBytes, ok := rawAuth.([]byte)
	if !ok || len(authBytes) < webAuthnMinAuthDataLen {
		return nil, fmt.Errorf("%w: invalid authData in attestationObject", ErrInvalidWebAuthn)
	}
	return authBytes, nil
}

func decodeWebAuthnBase64URL(s string) ([]byte, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(s), "=")
	if trimmed == "" {
		return nil, fmt.Errorf("empty base64url field")
	}
	return base64.RawURLEncoding.DecodeString(trimmed)
}

func cborMapInt(m map[any]any, key int64) (int64, bool) {
	v, ok := m[key]
	if !ok {
		return 0, false
	}
	i, ok := v.(int64)
	return i, ok
}

func cborMapBytes(m map[any]any, key int64) ([]byte, bool) {
	v, ok := m[key]
	if !ok {
		return nil, false
	}
	b, ok := v.([]byte)
	return b, ok
}

// Minimal strict RFC 8949 CBOR decoder sufficient for WebAuthn attestationObject
// and RFC 9052 COSE_Key maps with strict recursion and allocation bounds.
type cborDecoder struct {
	data []byte
	pos  int
}

func (d *cborDecoder) decodeItem(depth int) (any, error) {
	if depth > cborMaxDepth {
		return nil, fmt.Errorf("cbor nesting depth exceeded")
	}
	if d.pos >= len(d.data) {
		return nil, fmt.Errorf("unexpected EOF")
	}
	initial := d.data[d.pos]
	d.pos++
	major := initial >> 5
	ai := initial & 0x1f

	switch major {
	case 0: // unsigned integer
		u, err := d.readUint(ai)
		if err != nil {
			return nil, err
		}
		if u > math.MaxInt64 {
			return nil, fmt.Errorf("cbor uint64 exceeds int64")
		}
		return int64(u), nil

	case 1: // negative integer (-1 - u)
		u, err := d.readUint(ai)
		if err != nil {
			return nil, err
		}
		if u > math.MaxInt64 {
			return nil, fmt.Errorf("cbor negative integer underflow")
		}
		return -1 - int64(u), nil

	case 2: // byte string
		n, err := d.readLength(ai)
		if err != nil {
			return nil, err
		}
		if len(d.data)-d.pos < n {
			return nil, fmt.Errorf("truncated cbor byte string")
		}
		out := make([]byte, n)
		copy(out, d.data[d.pos:d.pos+n])
		d.pos += n
		return out, nil

	case 3: // UTF-8 text string
		n, err := d.readLength(ai)
		if err != nil {
			return nil, err
		}
		if len(d.data)-d.pos < n {
			return nil, fmt.Errorf("truncated cbor text string")
		}
		out := string(d.data[d.pos : d.pos+n])
		d.pos += n
		return out, nil

	case 4: // array
		n, err := d.readLength(ai)
		if err != nil {
			return nil, err
		}
		if n > cborMaxItems {
			return nil, fmt.Errorf("cbor array length %d exceeds limit", n)
		}
		arr := make([]any, n)
		for i := range n {
			item, itemErr := d.decodeItem(depth + 1)
			if itemErr != nil {
				return nil, itemErr
			}
			arr[i] = item
		}
		return arr, nil

	case 5: // map
		n, err := d.readLength(ai)
		if err != nil {
			return nil, err
		}
		if n > cborMaxItems {
			return nil, fmt.Errorf("cbor map length %d exceeds limit", n)
		}
		m := make(map[any]any, n)
		for range n {
			k, kErr := d.decodeItem(depth + 1)
			if kErr != nil {
				return nil, kErr
			}
			switch k.(type) {
			case int64, string:
			default:
				return nil, fmt.Errorf("unsupported cbor map key type %T", k)
			}
			v, vErr := d.decodeItem(depth + 1)
			if vErr != nil {
				return nil, vErr
			}
			m[k] = v
		}
		return m, nil

	case 7: // simple values (false, true, null)
		switch ai {
		case 20:
			return false, nil
		case 21:
			return true, nil
		case 22, 23:
			return nil, nil
		default:
			return nil, fmt.Errorf("unsupported cbor simple value %d", ai)
		}

	default:
		return nil, fmt.Errorf("unsupported cbor major type %d", major)
	}
}

func (d *cborDecoder) readUint(ai byte) (uint64, error) {
	switch {
	case ai < 24:
		return uint64(ai), nil
	case ai == 24:
		if len(d.data)-d.pos < 1 {
			return 0, fmt.Errorf("truncated cbor uint8")
		}
		v := uint64(d.data[d.pos])
		d.pos++
		return v, nil
	case ai == 25:
		if len(d.data)-d.pos < 2 {
			return 0, fmt.Errorf("truncated cbor uint16")
		}
		v := uint64(binary.BigEndian.Uint16(d.data[d.pos : d.pos+2]))
		d.pos += 2
		return v, nil
	case ai == 26:
		if len(d.data)-d.pos < 4 {
			return 0, fmt.Errorf("truncated cbor uint32")
		}
		v := uint64(binary.BigEndian.Uint32(d.data[d.pos : d.pos+4]))
		d.pos += 4
		return v, nil
	case ai == 27:
		if len(d.data)-d.pos < 8 {
			return 0, fmt.Errorf("truncated cbor uint64")
		}
		v := binary.BigEndian.Uint64(d.data[d.pos : d.pos+8])
		d.pos += 8
		return v, nil
	default:
		return 0, fmt.Errorf("unsupported cbor additional info %d", ai)
	}
}

func (d *cborDecoder) readLength(ai byte) (int, error) {
	u, err := d.readUint(ai)
	if err != nil {
		return 0, err
	}
	if u > cborMaxPayloadSize {
		return 0, fmt.Errorf("cbor length %d exceeds limit %d", u, cborMaxPayloadSize)
	}
	return int(u), nil
}

func appendCBORHeader(dst []byte, major byte, val uint64) []byte {
	prefix := major << 5
	switch {
	case val < 24:
		return append(dst, prefix|byte(val))
	case val <= math.MaxUint8:
		return append(dst, prefix|24, byte(val))
	case val <= math.MaxUint16:
		return binary.BigEndian.AppendUint16(append(dst, prefix|25), uint16(val))
	case val <= math.MaxUint32:
		return binary.BigEndian.AppendUint32(append(dst, prefix|26), uint32(val))
	default:
		return binary.BigEndian.AppendUint64(append(dst, prefix|27), val)
	}
}

func appendCBORInt(dst []byte, v int64) []byte {
	if v >= 0 {
		return appendCBORHeader(dst, 0, uint64(v))
	}
	return appendCBORHeader(dst, 1, uint64(-1-v))
}

func appendCBORBytes(dst, b []byte) []byte {
	dst = appendCBORHeader(dst, 2, uint64(len(b)))
	return append(dst, b...)
}
