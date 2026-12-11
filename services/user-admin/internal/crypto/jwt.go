// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"bytes"
	"crypto/ed25519"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

const (
	// JWTAlgEdDSA is the JOSE algorithm identifier for transitional Ed25519
	// signing keys co-published alongside primary FIPS 204 ML-DSA-65 keys
	// (ADR-0010, ADR-0024).
	JWTAlgEdDSA = "EdDSA"

	// JWKKeyTypeAKP is the IETF JOSE Algorithm Key Pair key type for FIPS 204
	// ML-DSA-65 / ML-DSA-87 public keys.
	JWKKeyTypeAKP = "AKP"

	// JWKKeyTypeOKP is the RFC 8037 Octet Key Pair key type for Ed25519 public
	// keys.
	JWKKeyTypeOKP = "OKP"

	// JWKCurveEd25519 is the RFC 8037 curve name for Ed25519 OKP keys.
	JWKCurveEd25519 = "Ed25519"

	// JWKUseSig is the RFC 7517 public key use identifier for signature keys.
	JWKUseSig = "sig"

	jwtTypeHeader      = "JWT"
	defaultJWTSkew     = 30 * time.Second
	maxJWTSkew         = 2 * time.Minute
	kidThumbprintBytes = 16
)

// AccessTokenInput supplies the strictly non-PII identity, session, role,
// scope, and MFA step-up inputs required to mint a short-lived access JWT
// (ADR-0010, ADR-0016, ADR-0024, ADR-0025).
type AccessTokenInput struct {
	// UserID is the permanent RFC 9562 UUIDv7 encoded into the "sub" claim.
	UserID uuid.UserID

	// Role is the user's single mutually exclusive platform role ("role").
	Role domain.Role

	// SessionID is the UUIDv7 of user_admin.sessions(id) encoded into "sid".
	SessionID uuid.UUID

	// Scope constrains the session to FULL, BOOTSTRAP_ONBOARDING_ONLY, or PRIVACY_ONLY.
	Scope domain.SessionScope

	// MFA reports whether MFA was verified in this session ("mfa").
	MFA bool

	// MFAAt optionally records the latest MFA verification timestamp ("mfa_at")
	// for fresh <= 5 min Tier H step-up checks (ADR-0016, ADR-0025). Must be
	// nil when MFA is false.
	MFAAt *time.Time
}

// AccessTokenClaims represents the strictly non-PII JWT claim set signed and
// verified by [JWTManager] (ADR-0010, ADR-0016, ADR-0024, ADR-0025).
//
// No email, display_name, IP prefix, or arbitrary custom map is ever permitted
// in JWT payloads; decoding enforces DisallowUnknownFields so injected PII
// claims fail closed.
type AccessTokenClaims struct {
	// KeyID is the JOSE protected header "kid" that signed this token.
	KeyID string `json:"-"`

	// Algorithm is the JOSE protected header "alg" ("ML-DSA-65", "ML-DSA-87", or "EdDSA").
	Algorithm string `json:"-"`

	// Subject is the canonical lowercase RFC 9562 UUIDv7 user identifier ("sub").
	Subject string `json:"sub"`

	// Role is the user's single mutually exclusive platform RBAC role ("role").
	Role domain.Role `json:"role"`

	// SessionID is the canonical lowercase RFC 9562 UUIDv7 session identifier ("sid").
	SessionID string `json:"sid"`

	// MFA indicates whether MFA authentication succeeded for this session ("mfa").
	MFA bool `json:"mfa"`

	// MFAAt optionally holds the Unix seconds timestamp of the latest MFA verification ("mfa_at").
	MFAAt *int64 `json:"mfa_at,omitempty"`

	// Scope holds the session access scope ("FULL", "BOOTSTRAP_ONBOARDING_ONLY", or "PRIVACY_ONLY").
	Scope domain.SessionScope `json:"scope"`

	// TokenID is the unique RFC 9562 UUIDv7 identifier of this JWT ("jti").
	TokenID string `json:"jti"`

	// Issuer identifies the token issuer ("iss").
	Issuer string `json:"iss"`

	// Audience identifies the intended token verifier audience ("aud").
	Audience string `json:"aud"`

	// IssuedAt is the UTC Unix seconds timestamp when the token was minted ("iat").
	IssuedAt int64 `json:"iat"`

	// ExpiresAt is the UTC Unix seconds timestamp when the token expires ("exp").
	ExpiresAt int64 `json:"exp"`
}

// UserID parses and returns the Subject claim as a typed [uuid.UserID].
func (c AccessTokenClaims) UserID() (uuid.UserID, error) {
	return uuid.ParseUserID(c.Subject)
}

// SessionUUID parses and returns the SessionID claim as a non-nil [uuid.UUID].
func (c AccessTokenClaims) SessionUUID() (uuid.UUID, error) {
	return uuid.ParseNonNil(c.SessionID)
}

// TokenUUID parses and returns the TokenID ("jti") claim as a non-nil [uuid.UUID].
func (c AccessTokenClaims) TokenUUID() (uuid.UUID, error) {
	return uuid.ParseNonNil(c.TokenID)
}

// HasFreshMFAStepUp reports whether c carries a verified MFA claim whose
// mfa_at timestamp lies within maxAge of now (used for <= 5 min Tier H
// SysAdmin and GDPR DSR step-up checks per ADR-0016 and ADR-0025).
func (c AccessTokenClaims) HasFreshMFAStepUp(now time.Time, maxAge time.Duration) bool {
	if !c.MFA || c.MFAAt == nil || maxAge <= 0 {
		return false
	}
	mfaAt := time.Unix(*c.MFAAt, 0).UTC()
	nowUTC := now.UTC()
	if mfaAt.After(nowUTC.Add(defaultJWTSkew)) {
		return false
	}
	return nowUTC.Sub(mfaAt) <= maxAge
}

// SignedAccessToken bundles a freshly signed compact access JWT string with
// its parsed metadata and UTC expiration timestamp.
//
// Formatting or logging SignedAccessToken unconditionally redacts Token so
// bearer JWTs never enter structured logs (ADR-0003).
type SignedAccessToken struct {
	// Token is the compact JWS string ("<header>.<payload>.<signature>").
	Token string

	// Claims holds the verified non-PII claims embedded in Token.
	Claims AccessTokenClaims

	// ExpiresAt is the UTC expiration timestamp matching Claims.ExpiresAt.
	ExpiresAt time.Time
}

// String implements [fmt.Stringer] and redacts the raw bearer JWT string.
func (t SignedAccessToken) String() string {
	return fmt.Sprintf(
		"SignedAccessToken{kid=%q alg=%s jti=%s sub=%s scope=%s token=%s}",
		t.Claims.KeyID,
		t.Claims.Algorithm,
		t.Claims.TokenID,
		t.Claims.Subject,
		t.Claims.Scope,
		redactedPlaceholder,
	)
}

// GoString implements [fmt.GoStringer] and redacts the raw bearer JWT string.
func (t SignedAccessToken) GoString() string {
	return t.String()
}

// LogValue implements [slog.LogValuer] and emits only non-PII token metadata.
func (t SignedAccessToken) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("kid", t.Claims.KeyID),
		slog.String("alg", t.Claims.Algorithm),
		slog.String("jti", t.Claims.TokenID),
		slog.String("sub", t.Claims.Subject),
		slog.String("role", t.Claims.Role.String()),
		slog.String("scope", t.Claims.Scope.String()),
		slog.String("token", redactedPlaceholder),
	)
}

// JWK represents an active or overlapping public verification key published
// via AuthService.GetJwks for FIPS 204 ML-DSA-65/87 (kty="AKP") and optional
// transitional Ed25519 (kty="OKP", crv="Ed25519", alg="EdDSA") keys (ADR-0010,
// ADR-0024).
type JWK struct {
	// Kid is the unique key identifier embedded in JWT protected headers.
	Kid string `json:"kid"`

	// Kty is the JWK key type ("AKP" for ML-DSA or "OKP" for Ed25519).
	Kty string `json:"kty"`

	// Crv is the elliptic curve identifier ("Ed25519" for OKP; empty for AKP).
	Crv string `json:"crv,omitempty"`

	// Alg is the JOSE signature algorithm ("ML-DSA-65", "ML-DSA-87", or "EdDSA").
	Alg string `json:"alg"`

	// Use is the JWK key usage ("sig").
	Use string `json:"use"`

	// Pub holds the unpadded base64url-encoded public key bytes for AKP (ML-DSA) keys.
	Pub string `json:"pub,omitempty"`

	// X holds the unpadded base64url-encoded public key bytes for OKP (Ed25519) keys.
	X string `json:"x,omitempty"`

	// ExpiresAt optionally marks the rotation retirement deadline of an overlapping key.
	ExpiresAt *time.Time `json:"-"`
}

// PublicKeyBytes decodes and returns the raw public key bytes from Pub (AKP)
// or X (OKP).
func (k JWK) PublicKeyBytes() ([]byte, error) {
	encoded := k.X
	if k.Kty == JWKKeyTypeAKP && k.Pub != "" {
		encoded = k.Pub
	}
	if encoded == "" {
		return nil, fmt.Errorf("%w: jwk %q has empty public key material", sharedcrypto.ErrInvalidKey, k.Kid)
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("%w: decode jwk %q public key: %w", sharedcrypto.ErrInvalidKey, k.Kid, err)
	}
	return raw, nil
}

// ToProto converts k to its authoritative Protobuf
// [useradminv1.JsonWebKey] wire representation returned by GetJwks.
//
// Because [useradminv1.JsonWebKey] carries public key bytes in field X for both
// classical and post-quantum keys without breaking v1 wire compatibility, AKP
// keys populate X from Pub.
func (k JWK) ToProto() *useradminv1.JsonWebKey {
	xField := k.X
	if k.Kty == JWKKeyTypeAKP && k.Pub != "" {
		xField = k.Pub
	}
	pb := &useradminv1.JsonWebKey{
		Kid: k.Kid,
		Kty: k.Kty,
		Crv: k.Crv,
		Alg: k.Alg,
		Use: k.Use,
		X:   xField,
	}
	if k.ExpiresAt != nil {
		pb.ExpiresAt = timestamppb.New(k.ExpiresAt.UTC())
	}
	return pb
}

// JWKFromProto reconstructs a domain [JWK] from a Protobuf
// [useradminv1.JsonWebKey] message returned by AuthService.GetJwks.
func JWKFromProto(pb *useradminv1.JsonWebKey) (JWK, error) {
	if pb == nil {
		return JWK{}, fmt.Errorf("%w: proto json web key is nil", domain.ErrInvalidArgument)
	}
	out := JWK{
		Kid: strings.TrimSpace(pb.GetKid()),
		Kty: strings.TrimSpace(pb.GetKty()),
		Crv: strings.TrimSpace(pb.GetCrv()),
		Alg: strings.TrimSpace(pb.GetAlg()),
		Use: strings.TrimSpace(pb.GetUse()),
	}
	if out.Kty == JWKKeyTypeAKP {
		out.Pub = strings.TrimSpace(pb.GetX())
	} else {
		out.X = strings.TrimSpace(pb.GetX())
	}
	if ts := pb.GetExpiresAt(); ts != nil {
		exp := ts.AsTime().UTC()
		out.ExpiresAt = &exp
	}
	return out, nil
}

// JWTOption configures optional behavior on [JWTManager].
type JWTOption func(*jwtManagerOptions)

type jwtManagerOptions struct {
	transitionalKid  string
	transitionalPriv ed25519.PrivateKey
	primaryKid       string
	clock            func() time.Time
	clockSkew        time.Duration
}

// WithPrimaryKeyID overrides the derived key identifier (kid) when loading a
// primary ML-DSA signing key via [NewJWTManagerFromConfig].
func WithPrimaryKeyID(kid string) JWTOption {
	return func(o *jwtManagerOptions) {
		o.primaryKid = strings.TrimSpace(kid)
	}
}

// WithTransitionalEd25519 configures an optional transitional Ed25519 signing
// and verification key co-published in GetJwks alongside the primary ML-DSA
// signing key (ADR-0024).
func WithTransitionalEd25519(kid string, priv ed25519.PrivateKey) JWTOption {
	trimmedKid := strings.TrimSpace(kid)
	var copiedPriv ed25519.PrivateKey
	if len(priv) > 0 {
		copiedPriv = make(ed25519.PrivateKey, len(priv))
		copy(copiedPriv, priv)
	}
	return func(o *jwtManagerOptions) {
		o.transitionalKid = trimmedKid
		if len(copiedPriv) > 0 {
			cp := make(ed25519.PrivateKey, len(copiedPriv))
			copy(cp, copiedPriv)
			o.transitionalPriv = cp
		}
	}
}

// WithJWTClock overrides the UTC clock used for token issuance, expiration,
// and overlapping key retirement checks.
func WithJWTClock(fn func() time.Time) JWTOption {
	return func(o *jwtManagerOptions) {
		if fn != nil {
			o.clock = fn
		}
	}
}

// WithJWTClockSkew configures the clock-skew tolerance applied to exp, iat,
// and mfa_at verification (must be in [0, 2m]; default 30s).
func WithJWTClockSkew(skew time.Duration) JWTOption {
	return func(o *jwtManagerOptions) {
		o.clockSkew = skew
	}
}

type jwtVerificationEntry struct {
	kid           string
	alg           string
	kty           string
	crv           string
	mldsaVerifier *sharedcrypto.MLDSAVerifier
	ed25519Pub    ed25519.PublicKey
	expiresAt     *time.Time
}

func (e *jwtVerificationEntry) toJWK() JWK {
	jwk := JWK{
		Kid: e.kid,
		Kty: e.kty,
		Crv: e.crv,
		Alg: e.alg,
		Use: JWKUseSig,
	}
	if e.mldsaVerifier != nil {
		jwk.Pub = base64.RawURLEncoding.EncodeToString(e.mldsaVerifier.PublicKeyBytes())
	} else if len(e.ed25519Pub) == ed25519.PublicKeySize {
		jwk.X = base64.RawURLEncoding.EncodeToString(e.ed25519Pub)
	}
	if e.expiresAt != nil {
		expCopy := e.expiresAt.UTC()
		jwk.ExpiresAt = &expCopy
	}
	return jwk
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	Typ string `json:"typ"`
}

// JWTManager signs and verifies short-lived (1m..15m) FIPS 204 ML-DSA-65 /
// ML-DSA-87 access JWTs with optional transitional Ed25519 (EdDSA) coexistence,
// overlapping kid rotation, and GetJwks publication (ADR-0010, ADR-0024).
//
// All methods on JWTManager are safe for concurrent use by multiple goroutines.
// Formatting or logging JWTManager never reveals private signing key material.
type JWTManager struct {
	mu                  sync.RWMutex
	primary             *sharedcrypto.MLDSASigner
	transitionalEd25519 ed25519.PrivateKey
	transitionalEdKid   string
	verifiers           map[string]*jwtVerificationEntry
	issuer              string
	audience            string
	accessTokenTTL      time.Duration
	clock               func() time.Time
	clockSkew           time.Duration
}

// NewJWTManagerFromConfig constructs a [JWTManager] from user-admin's typed
// [svccfg.JWTConfig], parsing the primary FIPS 204 ML-DSA private key PEM
// mounted from JWT_SIGNING_KEY_FILE and any optional transitional Ed25519 key
// mounted from JWT_TRANSITIONAL_ED25519_KEY_FILE (ADR-0006, ADR-0010, ADR-0024).
func NewJWTManagerFromConfig(cfg svccfg.JWTConfig, opts ...JWTOption) (*JWTManager, error) {
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate jwt config: %w", err)
	}
	expectedAlg, err := sharedcrypto.ParseSignatureAlgorithm(cfg.SigningAlgorithm)
	if err != nil {
		return nil, fmt.Errorf("parse jwt signing algorithm: %w", err)
	}
	rawPEM := strings.TrimSpace(cfg.SigningKey.Expose())
	if rawPEM == "" {
		return nil, fmt.Errorf("%w: JWT_SIGNING_KEY_FILE material is empty", domain.ErrFailedPrecondition)
	}

	var parsedOpts jwtManagerOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&parsedOpts)
		}
	}

	prelimSigner, err := sharedcrypto.ParseMLDSASignerPEM([]byte(rawPEM), "tmp")
	if err != nil {
		return nil, fmt.Errorf("parse primary mldsa jwt signing key PEM: %w", err)
	}
	if prelimSigner.Algorithm() != expectedAlg {
		return nil, fmt.Errorf(
			"%w: JWT_SIGNING_KEY_FILE key algorithm %s does not match JWT_SIGNING_ALG %s",
			ErrAlgorithmMismatch,
			prelimSigner.Algorithm(),
			expectedAlg,
		)
	}

	kid := parsedOpts.primaryKid
	if kid == "" {
		kid = deriveKeyID(string(prelimSigner.Algorithm()), prelimSigner.Verifier().PublicKeyBytes())
	}
	primary, err := sharedcrypto.ParseMLDSASignerPEM([]byte(rawPEM), kid)
	if err != nil {
		return nil, fmt.Errorf("initialize primary mldsa signer: %w", err)
	}

	allOpts := make([]JWTOption, 0, len(opts)+1)
	allOpts = append(allOpts, opts...)
	if rawEdPEM := strings.TrimSpace(cfg.TransitionalEd25519Key.Expose()); rawEdPEM != "" && len(parsedOpts.transitionalPriv) == 0 {
		edPriv, edErr := ParseEd25519PrivateKeyPEM([]byte(rawEdPEM))
		if edErr != nil {
			return nil, fmt.Errorf("parse transitional ed25519 key PEM: %w", edErr)
		}
		defer sharedcrypto.ZeroBytes(edPriv)
		edPub, ok := edPriv.Public().(ed25519.PublicKey)
		if !ok {
			return nil, fmt.Errorf("%w: invalid ed25519 public key derivation", sharedcrypto.ErrInvalidKey)
		}
		edKid := parsedOpts.transitionalKid
		if edKid == "" {
			edKid = deriveKeyID(JWTAlgEdDSA, edPub)
		}
		allOpts = append(allOpts, WithTransitionalEd25519(edKid, edPriv))
	}

	return NewJWTManager(primary, cfg.Issuer, cfg.Audience, cfg.AccessTokenTTL, allOpts...)
}

// NewJWTManager constructs a [JWTManager] directly from an initialized FIPS 204
// [sharedcrypto.MLDSASigner], issuer, audience, and bounded access-token TTL
// ([svccfg.MinAccessTokenTTL]..[svccfg.MaxAccessTokenTTL]).
func NewJWTManager(
	primary *sharedcrypto.MLDSASigner,
	issuer, audience string,
	accessTokenTTL time.Duration,
	opts ...JWTOption,
) (*JWTManager, error) {
	if primary == nil || primary.KeyID() == "" || !primary.Algorithm().Valid() {
		return nil, fmt.Errorf("%w: primary ML-DSA signer must be non-nil with a non-empty kid", domain.ErrInvalidArgument)
	}
	issuer = strings.TrimSpace(issuer)
	audience = strings.TrimSpace(audience)
	if issuer == "" {
		return nil, fmt.Errorf("%w: jwt issuer must not be empty", domain.ErrInvalidArgument)
	}
	if audience == "" {
		return nil, fmt.Errorf("%w: jwt audience must not be empty", domain.ErrInvalidArgument)
	}
	if accessTokenTTL < svccfg.MinAccessTokenTTL || accessTokenTTL > svccfg.MaxAccessTokenTTL {
		return nil, fmt.Errorf(
			"%w: access token TTL %s must be in [%s, %s]",
			domain.ErrInvalidArgument,
			accessTokenTTL,
			svccfg.MinAccessTokenTTL,
			svccfg.MaxAccessTokenTTL,
		)
	}

	cfgOpts := jwtManagerOptions{
		clock:     time.Now,
		clockSkew: defaultJWTSkew,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfgOpts)
		}
	}
	if cfgOpts.clockSkew < 0 || cfgOpts.clockSkew > maxJWTSkew {
		return nil, fmt.Errorf("%w: jwt clock skew %s must be in [0, %s]", domain.ErrInvalidArgument, cfgOpts.clockSkew, maxJWTSkew)
	}

	mgr := &JWTManager{
		primary:        primary,
		verifiers:      make(map[string]*jwtVerificationEntry, 2),
		issuer:         issuer,
		audience:       audience,
		accessTokenTTL: accessTokenTTL,
		clock:          cfgOpts.clock,
		clockSkew:      cfgOpts.clockSkew,
	}

	mgr.verifiers[primary.KeyID()] = &jwtVerificationEntry{
		kid:           primary.KeyID(),
		alg:           string(primary.Algorithm()),
		kty:           JWKKeyTypeAKP,
		mldsaVerifier: primary.Verifier(),
	}

	if len(cfgOpts.transitionalPriv) > 0 {
		if len(cfgOpts.transitionalPriv) != ed25519.PrivateKeySize {
			sharedcrypto.ZeroBytes(cfgOpts.transitionalPriv)
			return nil, fmt.Errorf("%w: transitional ed25519 private key length %d invalid", sharedcrypto.ErrInvalidKey, len(cfgOpts.transitionalPriv))
		}
		edPub, ok := cfgOpts.transitionalPriv.Public().(ed25519.PublicKey)
		if !ok {
			sharedcrypto.ZeroBytes(cfgOpts.transitionalPriv)
			return nil, fmt.Errorf("%w: unable to derive ed25519 public key", sharedcrypto.ErrInvalidKey)
		}
		edKid := cfgOpts.transitionalKid
		if edKid == "" {
			edKid = deriveKeyID(JWTAlgEdDSA, edPub)
		}
		if _, dup := mgr.verifiers[edKid]; dup {
			sharedcrypto.ZeroBytes(cfgOpts.transitionalPriv)
			return nil, fmt.Errorf("%w: duplicate transitional key id %q", domain.ErrConflict, edKid)
		}
		mgr.transitionalEd25519 = cfgOpts.transitionalPriv
		mgr.transitionalEdKid = edKid
		pubCopy := make(ed25519.PublicKey, len(edPub))
		copy(pubCopy, edPub)
		mgr.verifiers[edKid] = &jwtVerificationEntry{
			kid:        edKid,
			alg:        JWTAlgEdDSA,
			kty:        JWKKeyTypeOKP,
			crv:        JWKCurveEd25519,
			ed25519Pub: pubCopy,
		}
	}

	return mgr, nil
}

// SignAccessToken mints a short-lived FIPS 204 ML-DSA-65 / ML-DSA-87 compact
// access JWT carrying strictly non-PII claims (sub, role, sid, mfa, mfa_at,
// scope, jti, iss, aud, iat, exp) and JOSE header kid (ADR-0010, ADR-0024).
func (m *JWTManager) SignAccessToken(input AccessTokenInput) (SignedAccessToken, error) {
	if m == nil {
		return SignedAccessToken{}, fmt.Errorf("%w: jwt manager is nil", domain.ErrFailedPrecondition)
	}
	m.mu.RLock()
	signer := m.primary
	issuer := m.issuer
	audience := m.audience
	ttl := m.accessTokenTTL
	now := m.clock().UTC()
	m.mu.RUnlock()

	if signer == nil {
		return SignedAccessToken{}, fmt.Errorf("%w: primary ML-DSA signer is not initialized", domain.ErrFailedPrecondition)
	}

	claims, payloadBytes, expTime, err := buildAccessTokenClaims(input, issuer, audience, now, ttl, signer.KeyID(), string(signer.Algorithm()))
	if err != nil {
		return SignedAccessToken{}, err
	}

	tokenStr, err := signer.SignJWS(payloadBytes)
	if err != nil {
		return SignedAccessToken{}, fmt.Errorf("sign ML-DSA access jwt: %w", err)
	}
	return SignedAccessToken{
		Token:     tokenStr,
		Claims:    claims,
		ExpiresAt: expTime,
	}, nil
}

// SignTransitionalEdDSAToken mints an access JWT signed with the configured
// transitional Ed25519 (EdDSA) key for dual-algorithm migration coexistence
// (ADR-0024). Fails with [domain.ErrFailedPrecondition] when no transitional
// Ed25519 key is configured.
func (m *JWTManager) SignTransitionalEdDSAToken(input AccessTokenInput) (SignedAccessToken, error) {
	if m == nil {
		return SignedAccessToken{}, fmt.Errorf("%w: jwt manager is nil", domain.ErrFailedPrecondition)
	}
	m.mu.RLock()
	if len(m.transitionalEd25519) != ed25519.PrivateKeySize || m.transitionalEdKid == "" {
		m.mu.RUnlock()
		return SignedAccessToken{}, fmt.Errorf("%w: transitional Ed25519 signing key is not configured", domain.ErrFailedPrecondition)
	}
	privCopy := make(ed25519.PrivateKey, len(m.transitionalEd25519))
	copy(privCopy, m.transitionalEd25519)
	kid := m.transitionalEdKid
	issuer := m.issuer
	audience := m.audience
	ttl := m.accessTokenTTL
	now := m.clock().UTC()
	m.mu.RUnlock()
	defer sharedcrypto.ZeroBytes(privCopy)

	claims, payloadBytes, expTime, err := buildAccessTokenClaims(input, issuer, audience, now, ttl, kid, JWTAlgEdDSA)
	if err != nil {
		return SignedAccessToken{}, err
	}

	hdrBytes, err := json.Marshal(jwtHeader{
		Alg: JWTAlgEdDSA,
		Kid: kid,
		Typ: jwtTypeHeader,
	})
	if err != nil {
		return SignedAccessToken{}, fmt.Errorf("marshal eddsa jwt header: %w", err)
	}
	signingInput := base64.RawURLEncoding.EncodeToString(hdrBytes) + "." + base64.RawURLEncoding.EncodeToString(payloadBytes)
	sig := ed25519.Sign(privCopy, []byte(signingInput))
	tokenStr := signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)

	return SignedAccessToken{
		Token:     tokenStr,
		Claims:    claims,
		ExpiresAt: expTime,
	}, nil
}

// VerifyAccessToken validates compact JWS syntax, JOSE protected header
// algorithm/kid binding, cryptographic signature (ML-DSA-65/87 or transitional
// EdDSA), zero-PII strict payload schema, issuer/audience, UUIDv7 claim format,
// lifetime bounds, and expiration.
func (m *JWTManager) VerifyAccessToken(token string) (AccessTokenClaims, error) {
	if m == nil {
		return AccessTokenClaims{}, fmt.Errorf("%w: jwt manager is nil", domain.ErrFailedPrecondition)
	}

	m.mu.RLock()
	now := m.clock().UTC()
	issuer := m.issuer
	audience := m.audience
	skew := m.clockSkew
	m.mu.RUnlock()

	lookup := func(kid string) (*jwtVerificationEntry, bool) {
		m.mu.RLock()
		defer m.mu.RUnlock()
		entry, ok := m.verifiers[kid]
		if !ok {
			return nil, false
		}
		// Copy entry metadata under lock so concurrent rotations cannot race.
		cp := *entry
		if entry.expiresAt != nil {
			t := entry.expiresAt.UTC()
			cp.expiresAt = &t
		}
		return &cp, true
	}
	return verifyCompactAccessJWT(token, now, issuer, audience, skew, lookup)
}

// RotatePrimaryMLDSA atomically promotes newPrimary as the active ML-DSA
// signing key and retains the previous primary key as a read-only overlapping
// verification key for overlapDuration (recommended >= 2 * AccessTokenTTL per
// ADR-0010 and ADR-0024).
func (m *JWTManager) RotatePrimaryMLDSA(newPrimary *sharedcrypto.MLDSASigner, overlapDuration time.Duration) error {
	if m == nil {
		return fmt.Errorf("%w: jwt manager is nil", domain.ErrFailedPrecondition)
	}
	if newPrimary == nil || newPrimary.KeyID() == "" || !newPrimary.Algorithm().Valid() {
		return fmt.Errorf("%w: new primary ML-DSA signer must be non-nil with non-empty kid", domain.ErrInvalidArgument)
	}
	if overlapDuration <= 0 {
		return fmt.Errorf("%w: key rotation overlap duration must be > 0 (got %s)", domain.ErrInvalidArgument, overlapDuration)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.verifiers[newPrimary.KeyID()]; exists {
		return fmt.Errorf("%w: signing key id %q already exists", domain.ErrConflict, newPrimary.KeyID())
	}

	now := m.clock().UTC()
	if m.primary != nil {
		if prevEntry, ok := m.verifiers[m.primary.KeyID()]; ok {
			exp := now.Add(overlapDuration)
			prevEntry.expiresAt = &exp
		}
	}

	m.primary = newPrimary
	m.verifiers[newPrimary.KeyID()] = &jwtVerificationEntry{
		kid:           newPrimary.KeyID(),
		alg:           string(newPrimary.Algorithm()),
		kty:           JWKKeyTypeAKP,
		mldsaVerifier: newPrimary.Verifier(),
	}
	return nil
}

// AddVerificationKey registers an additional overlapping ML-DSA or EdDSA
// public verification key (for example from a prior deployment revision) in
// the verification set and GetJwks publication list.
func (m *JWTManager) AddVerificationKey(jwk JWK) error {
	if m == nil {
		return fmt.Errorf("%w: jwt manager is nil", domain.ErrFailedPrecondition)
	}
	entry, err := parseVerificationEntryFromJWK(jwk)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, dup := m.verifiers[entry.kid]; dup {
		return fmt.Errorf("%w: verification key id %q already exists", domain.ErrConflict, entry.kid)
	}
	m.verifiers[entry.kid] = entry
	return nil
}

// PruneExpiredKeys removes retired overlapping verification keys whose
// ExpiresAt timestamp has elapsed and returns the number of pruned entries.
// The active primary signing key is never pruned.
func (m *JWTManager) PruneExpiredKeys() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.clock().UTC()
	primaryKid := ""
	if m.primary != nil {
		primaryKid = m.primary.KeyID()
	}
	pruned := 0
	for kid, entry := range m.verifiers {
		if kid == primaryKid {
			continue
		}
		if entry.expiresAt != nil && now.After(*entry.expiresAt) {
			delete(m.verifiers, kid)
			pruned++
		}
	}
	return pruned
}

// GetJWKS returns all active and non-expired overlapping public keys in
// deterministic kid-sorted order for local verification at frontend-gateway
// and frontend-sysadmin (ADR-0010, ADR-0024).
func (m *JWTManager) GetJWKS() []JWK {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	now := m.clock().UTC()
	out := make([]JWK, 0, len(m.verifiers))
	for _, entry := range m.verifiers {
		if entry.expiresAt != nil && now.After(*entry.expiresAt) {
			continue
		}
		out = append(out, entry.toJWK())
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Kid < out[j].Kid
	})
	return out
}

// GetProtoJWKS returns all active and non-expired overlapping public keys as
// Protobuf [useradminv1.JsonWebKey] messages for AuthService.GetJwks.
func (m *JWTManager) GetProtoJWKS() []*useradminv1.JsonWebKey {
	keys := m.GetJWKS()
	out := make([]*useradminv1.JsonWebKey, 0, len(keys))
	for _, k := range keys {
		out = append(out, k.ToProto())
	}
	return out
}

// PrimaryKeyID returns the currently active primary ML-DSA signing kid.
func (m *JWTManager) PrimaryKeyID() string {
	if m == nil {
		return ""
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.primary == nil {
		return ""
	}
	return m.primary.KeyID()
}

// Zeroize clears any in-memory transitional Ed25519 private key bytes during
// graceful shutdown.
func (m *JWTManager) Zeroize() {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	sharedcrypto.ZeroBytes(m.transitionalEd25519)
	m.transitionalEd25519 = nil
	m.transitionalEdKid = ""
}

// String implements [fmt.Stringer] and unconditionally redacts private signing
// key material.
func (m *JWTManager) String() string {
	if m == nil {
		return "JWTManager{<nil>}"
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	var primaryKid, primaryAlg string
	if m.primary != nil {
		primaryKid = m.primary.KeyID()
		primaryAlg = string(m.primary.Algorithm())
	}
	return fmt.Sprintf(
		"JWTManager{primary_kid=%q primary_alg=%s issuer=%q audience=%q ttl=%s keys=%d private_keys=%s}",
		primaryKid,
		primaryAlg,
		m.issuer,
		m.audience,
		m.accessTokenTTL,
		len(m.verifiers),
		redactedPlaceholder,
	)
}

// GoString implements [fmt.GoStringer] and redacts private signing key material.
func (m *JWTManager) GoString() string {
	return m.String()
}

// LogValue implements [slog.LogValuer] and emits only non-secret JWT metadata.
func (m *JWTManager) LogValue() slog.Value {
	if m == nil {
		return slog.StringValue("JWTManager{<nil>}")
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	var primaryKid, primaryAlg string
	if m.primary != nil {
		primaryKid = m.primary.KeyID()
		primaryAlg = string(m.primary.Algorithm())
	}
	return slog.GroupValue(
		slog.String("primary_kid", primaryKid),
		slog.String("primary_alg", primaryAlg),
		slog.String("issuer", m.issuer),
		slog.String("audience", m.audience),
		slog.Duration("access_token_ttl", m.accessTokenTTL),
		slog.Int("verifier_key_count", len(m.verifiers)),
		slog.String("private_keys", redactedPlaceholder),
	)
}

// VerifyAccessTokenWithProtoJWKS verifies a compact access JWT strictly against
// the public keys returned by AuthService.GetJwks (mirroring local edge JWT
// verification in frontend-gateway and frontend-sysadmin; ADR-0010, ADR-0024).
func VerifyAccessTokenWithProtoJWKS(
	token string,
	jwks []*useradminv1.JsonWebKey,
	issuer, audience string,
	now time.Time,
) (AccessTokenClaims, error) {
	entries := make(map[string]*jwtVerificationEntry, len(jwks))
	for _, pb := range jwks {
		jwk, err := JWKFromProto(pb)
		if err != nil {
			return AccessTokenClaims{}, err
		}
		entry, err := parseVerificationEntryFromJWK(jwk)
		if err != nil {
			return AccessTokenClaims{}, err
		}
		entries[entry.kid] = entry
	}
	return verifyCompactAccessJWT(token, now.UTC(), strings.TrimSpace(issuer), strings.TrimSpace(audience), defaultJWTSkew, func(kid string) (*jwtVerificationEntry, bool) {
		e, ok := entries[kid]
		return e, ok
	})
}

// ParseEd25519PrivateKeyPEM parses a PKCS#8 "PRIVATE KEY" PEM block containing
// a transitional Ed25519 private signing key.
func ParseEd25519PrivateKeyPEM(pemBytes []byte) (ed25519.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, fmt.Errorf("%w: expected PKCS#8 PRIVATE KEY PEM block", sharedcrypto.ErrInvalidKey)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%w: parse pkcs8 ed25519 private key: %w", sharedcrypto.ErrInvalidKey, err)
	}
	priv, ok := parsed.(ed25519.PrivateKey)
	if !ok || len(priv) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("%w: pkcs8 key is %T, expected ed25519.PrivateKey", sharedcrypto.ErrInvalidKey, parsed)
	}
	return priv, nil
}

// MarshalEd25519PrivateKeyPEM encodes an Ed25519 private signing key as a
// PKCS#8 "PRIVATE KEY" PEM block.
func MarshalEd25519PrivateKeyPEM(priv ed25519.PrivateKey) ([]byte, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("%w: invalid ed25519 private key length %d", sharedcrypto.ErrInvalidKey, len(priv))
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, fmt.Errorf("marshal ed25519 pkcs8 private key: %w", err)
	}
	defer sharedcrypto.ZeroBytes(der)
	return pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: der,
	}), nil
}

func buildAccessTokenClaims(
	input AccessTokenInput,
	issuer, audience string,
	now time.Time,
	ttl time.Duration,
	kid, alg string,
) (AccessTokenClaims, []byte, time.Time, error) {
	if input.UserID.IsNil() || !input.UserID.UUID().IsV7() {
		return AccessTokenClaims{}, nil, time.Time{}, fmt.Errorf("%w: user_id must be a non-nil UUIDv7", domain.ErrInvalidArgument)
	}
	if !input.Role.IsValid() {
		return AccessTokenClaims{}, nil, time.Time{}, fmt.Errorf("%w: invalid role %q", domain.ErrInvalidArgument, input.Role)
	}
	if input.SessionID.IsNil() || !input.SessionID.IsV7() {
		return AccessTokenClaims{}, nil, time.Time{}, fmt.Errorf("%w: session_id must be a non-nil UUIDv7", domain.ErrInvalidArgument)
	}
	if !input.Scope.IsValid() {
		return AccessTokenClaims{}, nil, time.Time{}, fmt.Errorf("%w: invalid session scope %q", domain.ErrInvalidArgument, input.Scope)
	}
	if !input.MFA && input.MFAAt != nil {
		return AccessTokenClaims{}, nil, time.Time{}, fmt.Errorf("%w: mfa_at cannot be set when mfa is false", domain.ErrInvalidArgument)
	}

	jti, err := uuid.NewV7()
	if err != nil {
		return AccessTokenClaims{}, nil, time.Time{}, fmt.Errorf("generate jwt jti uuidv7: %w", err)
	}

	iat := now.Truncate(time.Second)
	exp := iat.Add(ttl)

	var mfaAtUnix *int64
	if input.MFAAt != nil {
		v := input.MFAAt.UTC().Unix()
		if v <= 0 {
			return AccessTokenClaims{}, nil, time.Time{}, fmt.Errorf("%w: mfa_at timestamp must be positive", domain.ErrInvalidArgument)
		}
		mfaAtUnix = &v
	}

	claims := AccessTokenClaims{
		KeyID:     kid,
		Algorithm: alg,
		Subject:   input.UserID.String(),
		Role:      input.Role,
		SessionID: input.SessionID.String(),
		MFA:       input.MFA,
		MFAAt:     mfaAtUnix,
		Scope:     input.Scope,
		TokenID:   jti.String(),
		Issuer:    issuer,
		Audience:  audience,
		IssuedAt:  iat.Unix(),
		ExpiresAt: exp.Unix(),
	}

	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		return AccessTokenClaims{}, nil, time.Time{}, fmt.Errorf("marshal jwt claims: %w", err)
	}
	return claims, payloadBytes, exp, nil
}

func verifyCompactAccessJWT(
	token string,
	now time.Time,
	expectedIssuer, expectedAudience string,
	skew time.Duration,
	lookup func(kid string) (*jwtVerificationEntry, bool),
) (AccessTokenClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return AccessTokenClaims{}, fmt.Errorf("%w: malformed compact jwt", ErrInvalidToken)
	}

	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return AccessTokenClaims{}, fmt.Errorf("%w: decode jwt header: %w", ErrInvalidToken, err)
	}
	var hdr jwtHeader
	if decErr := strictUnmarshalJSON(hdrBytes, &hdr); decErr != nil {
		return AccessTokenClaims{}, fmt.Errorf("%w: invalid jwt header: %w", ErrInvalidToken, decErr)
	}
	if hdr.Typ != jwtTypeHeader {
		return AccessTokenClaims{}, fmt.Errorf("%w: unexpected jwt typ %q", ErrInvalidToken, hdr.Typ)
	}
	if !isSupportedJWTAlg(hdr.Alg) {
		return AccessTokenClaims{}, fmt.Errorf("%w: unsupported jwt alg %q", ErrAlgorithmMismatch, hdr.Alg)
	}
	if strings.TrimSpace(hdr.Kid) == "" {
		return AccessTokenClaims{}, fmt.Errorf("%w: missing jwt kid", ErrUnknownKeyID)
	}

	entry, ok := lookup(hdr.Kid)
	if !ok || entry == nil {
		return AccessTokenClaims{}, fmt.Errorf("%w: kid %q not found", ErrUnknownKeyID, hdr.Kid)
	}
	if entry.expiresAt != nil && now.After(*entry.expiresAt) {
		return AccessTokenClaims{}, fmt.Errorf("%w: kid %q retired at %s", ErrUnknownKeyID, hdr.Kid, entry.expiresAt.Format(time.RFC3339))
	}
	if hdr.Alg != entry.alg {
		return AccessTokenClaims{}, fmt.Errorf("%w: header alg %q does not match key %q alg %q", ErrAlgorithmMismatch, hdr.Alg, hdr.Kid, entry.alg)
	}

	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return AccessTokenClaims{}, fmt.Errorf("%w: decode jwt signature: %w", ErrInvalidToken, err)
	}
	signingInput := []byte(parts[0] + "." + parts[1])
	switch entry.alg {
	case string(sharedcrypto.SigAlgMLDSA65), string(sharedcrypto.SigAlgMLDSA87):
		if verifyErr := entry.mldsaVerifier.Verify(signingInput, sigBytes, ""); verifyErr != nil {
			return AccessTokenClaims{}, fmt.Errorf("%w: %w", ErrInvalidToken, verifyErr)
		}
	case JWTAlgEdDSA:
		if len(sigBytes) != ed25519.SignatureSize || !ed25519.Verify(entry.ed25519Pub, signingInput, sigBytes) {
			return AccessTokenClaims{}, fmt.Errorf("%w: %w", ErrInvalidToken, sharedcrypto.ErrInvalidSignature)
		}
	default:
		return AccessTokenClaims{}, fmt.Errorf("%w: unsupported verifier alg %q", ErrAlgorithmMismatch, entry.alg)
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return AccessTokenClaims{}, fmt.Errorf("%w: decode jwt payload: %w", ErrInvalidToken, err)
	}
	var claims AccessTokenClaims
	if decErr := strictUnmarshalJSON(payloadBytes, &claims); decErr != nil {
		return AccessTokenClaims{}, fmt.Errorf("%w: disallowed or malformed jwt claims: %w", ErrInvalidToken, decErr)
	}

	if err := validateVerifiedClaims(&claims, expectedIssuer, expectedAudience, now, skew); err != nil {
		return AccessTokenClaims{}, err
	}
	claims.KeyID = hdr.Kid
	claims.Algorithm = hdr.Alg
	return claims, nil
}

func validateVerifiedClaims(
	claims *AccessTokenClaims,
	expectedIssuer, expectedAudience string,
	now time.Time,
	skew time.Duration,
) error {
	if subUUID, err := uuid.ParseNonNil(claims.Subject); err != nil || !subUUID.IsV7() {
		return fmt.Errorf("%w: sub must be a non-nil UUIDv7", ErrInvalidToken)
	}
	if sidUUID, err := uuid.ParseNonNil(claims.SessionID); err != nil || !sidUUID.IsV7() {
		return fmt.Errorf("%w: sid must be a non-nil UUIDv7", ErrInvalidToken)
	}
	if jtiUUID, err := uuid.ParseNonNil(claims.TokenID); err != nil || !jtiUUID.IsV7() {
		return fmt.Errorf("%w: jti must be a non-nil UUIDv7", ErrInvalidToken)
	}
	if !claims.Role.IsValid() {
		return fmt.Errorf("%w: invalid role claim %q", ErrInvalidToken, claims.Role)
	}
	if !claims.Scope.IsValid() {
		return fmt.Errorf("%w: invalid scope claim %q", ErrInvalidToken, claims.Scope)
	}
	if subtle.ConstantTimeCompare([]byte(claims.Issuer), []byte(expectedIssuer)) != 1 {
		return fmt.Errorf("%w: issuer mismatch", ErrInvalidToken)
	}
	if subtle.ConstantTimeCompare([]byte(claims.Audience), []byte(expectedAudience)) != 1 {
		return fmt.Errorf("%w: audience mismatch", ErrInvalidToken)
	}
	if claims.IssuedAt <= 0 || claims.ExpiresAt <= claims.IssuedAt {
		return fmt.Errorf("%w: invalid iat/exp bounds", ErrInvalidToken)
	}

	lifetime := time.Duration(claims.ExpiresAt-claims.IssuedAt) * time.Second
	if lifetime > svccfg.MaxAccessTokenTTL {
		return fmt.Errorf("%w: token lifetime %s exceeds maximum %s", ErrInvalidToken, lifetime, svccfg.MaxAccessTokenTTL)
	}

	expTime := time.Unix(claims.ExpiresAt, 0).UTC()
	if now.After(expTime.Add(skew)) {
		return fmt.Errorf("%w: expired at %s", ErrTokenExpired, expTime.Format(time.RFC3339))
	}
	iatTime := time.Unix(claims.IssuedAt, 0).UTC()
	if iatTime.After(now.Add(skew)) {
		return fmt.Errorf("%w: iat %s is in the future", ErrTokenNotYetValid, iatTime.Format(time.RFC3339))
	}

	if claims.MFAAt != nil {
		if !claims.MFA {
			return fmt.Errorf("%w: mfa_at present while mfa is false", ErrInvalidToken)
		}
		if *claims.MFAAt <= 0 {
			return fmt.Errorf("%w: mfa_at must be positive", ErrInvalidToken)
		}
		mfaAtTime := time.Unix(*claims.MFAAt, 0).UTC()
		if mfaAtTime.After(now.Add(skew)) {
			return fmt.Errorf("%w: mfa_at %s is in the future", ErrTokenNotYetValid, mfaAtTime.Format(time.RFC3339))
		}
	}
	return nil
}

func parseVerificationEntryFromJWK(jwk JWK) (*jwtVerificationEntry, error) {
	kid := strings.TrimSpace(jwk.Kid)
	if kid == "" {
		return nil, fmt.Errorf("%w: jwk kid must not be empty", domain.ErrInvalidArgument)
	}
	if jwk.Use != "" && jwk.Use != JWKUseSig {
		return nil, fmt.Errorf("%w: unsupported jwk use %q", domain.ErrInvalidArgument, jwk.Use)
	}
	pubBytes, err := jwk.PublicKeyBytes()
	if err != nil {
		return nil, err
	}

	var expCopy *time.Time
	if jwk.ExpiresAt != nil {
		t := jwk.ExpiresAt.UTC()
		expCopy = &t
	}

	switch jwk.Alg {
	case string(sharedcrypto.SigAlgMLDSA65), string(sharedcrypto.SigAlgMLDSA87):
		if jwk.Kty != JWKKeyTypeAKP {
			return nil, fmt.Errorf("%w: ML-DSA jwk requires kty %q, got %q", ErrAlgorithmMismatch, JWKKeyTypeAKP, jwk.Kty)
		}
		sigAlg, err := sharedcrypto.ParseSignatureAlgorithm(jwk.Alg)
		if err != nil {
			return nil, err
		}
		verifier, err := sharedcrypto.NewMLDSAVerifier(sigAlg, kid, pubBytes)
		if err != nil {
			return nil, fmt.Errorf("parse ML-DSA jwk %q: %w", kid, err)
		}
		return &jwtVerificationEntry{
			kid:           kid,
			alg:           string(sigAlg),
			kty:           JWKKeyTypeAKP,
			mldsaVerifier: verifier,
			expiresAt:     expCopy,
		}, nil
	case JWTAlgEdDSA:
		if jwk.Kty != JWKKeyTypeOKP || jwk.Crv != JWKCurveEd25519 {
			return nil, fmt.Errorf("%w: EdDSA jwk requires kty=%q crv=%q", ErrAlgorithmMismatch, JWKKeyTypeOKP, JWKCurveEd25519)
		}
		if len(pubBytes) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("%w: ed25519 public key length %d invalid", sharedcrypto.ErrInvalidKey, len(pubBytes))
		}
		pubCopy := make(ed25519.PublicKey, ed25519.PublicKeySize)
		copy(pubCopy, pubBytes)
		return &jwtVerificationEntry{
			kid:        kid,
			alg:        JWTAlgEdDSA,
			kty:        JWKKeyTypeOKP,
			crv:        JWKCurveEd25519,
			ed25519Pub: pubCopy,
			expiresAt:  expCopy,
		}, nil
	default:
		return nil, fmt.Errorf("%w: unsupported jwk alg %q", ErrAlgorithmMismatch, jwk.Alg)
	}
}

func isSupportedJWTAlg(alg string) bool {
	return alg == string(sharedcrypto.SigAlgMLDSA65) ||
		alg == string(sharedcrypto.SigAlgMLDSA87) ||
		alg == JWTAlgEdDSA
}

func deriveKeyID(alg string, pubKeyBytes []byte) string {
	prefix := strings.ToLower(strings.ReplaceAll(alg, "-", ""))
	buf := make([]byte, 0, len(prefix)+1+len(pubKeyBytes))
	buf = append(buf, prefix...)
	buf = append(buf, ':')
	buf = append(buf, pubKeyBytes...)
	sum := sharedcrypto.SHA384Digest(buf)
	return prefix + "-" + base64.RawURLEncoding.EncodeToString(sum[:kidThumbprintBytes])
}

func strictUnmarshalJSON(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("unexpected trailing JSON content")
	}
	return nil
}
