// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"crypto/mldsa"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"math"
	"strings"
	"sync"
)

const (
	// MLDSASeedSize is the FIPS 204 private key seed length in bytes (32 bytes).
	MLDSASeedSize = mldsa.PrivateKeySize

	// MLDSAMaxContextLen is the FIPS 204 upper bound (255 bytes) on signature
	// domain-separation context strings.
	MLDSAMaxContextLen = 255

	// MLDSAContextSQLiteManifest is the domain-separation context string used
	// when signing and verifying read-only scientific SQLite dataset manifests
	// (ADR-0024 §5.4).
	MLDSAContextSQLiteManifest = "princesspink:v1:sqlite-manifest"

	pemTypePrivateKey = "PRIVATE KEY"
	pemTypePublicKey  = "PUBLIC KEY"
)

// SignatureAlgorithm identifies a NIST FIPS 204 ML-DSA parameter set permitted
// by PrincessPink (ADR-0024 §1).
type SignatureAlgorithm string

const (
	// SigAlgMLDSA65 selects FIPS 204 ML-DSA-65 (NIST Category 3), PrincessPink's
	// default signature scheme for access JWTs, internal mTLS workload
	// certificates, and read-only scientific SQLite reference manifests.
	SigAlgMLDSA65 SignatureAlgorithm = "ML-DSA-65"

	// SigAlgMLDSA87 selects FIPS 204 ML-DSA-87 (NIST Category 5) for internal
	// root/intermediate CAs and high-assurance signing.
	SigAlgMLDSA87 SignatureAlgorithm = "ML-DSA-87"
)

// Valid reports whether a is a PrincessPink-permitted ML-DSA parameter set.
func (a SignatureAlgorithm) Valid() bool {
	return a == SigAlgMLDSA65 || a == SigAlgMLDSA87
}

// String returns the canonical algorithm identifier ("ML-DSA-65" or
// "ML-DSA-87").
func (a SignatureAlgorithm) String() string {
	return string(a)
}

// Parameters returns the Go stdlib [mldsa.Parameters] corresponding to a.
func (a SignatureAlgorithm) Parameters() (mldsa.Parameters, error) {
	switch a {
	case SigAlgMLDSA65:
		return mldsa.MLDSA65(), nil
	case SigAlgMLDSA87:
		return mldsa.MLDSA87(), nil
	default:
		return mldsa.Parameters{}, fmt.Errorf("unsupported mldsa algorithm %q: %w", a, ErrInvalidAlgorithm)
	}
}

// ParseSignatureAlgorithm parses a canonical ML-DSA algorithm string
// ("ML-DSA-65" or "ML-DSA-87", case-insensitive, accepting underscore aliases).
func ParseSignatureAlgorithm(raw string) (SignatureAlgorithm, error) {
	normalized := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(raw), "_", "-"))
	switch SignatureAlgorithm(normalized) {
	case SigAlgMLDSA65:
		return SigAlgMLDSA65, nil
	case SigAlgMLDSA87:
		return SigAlgMLDSA87, nil
	default:
		return "", fmt.Errorf("unknown mldsa algorithm %q: %w", raw, ErrInvalidAlgorithm)
	}
}

func sigAlgFromParams(p mldsa.Parameters) (SignatureAlgorithm, error) {
	switch p {
	case mldsa.MLDSA65():
		return SigAlgMLDSA65, nil
	case mldsa.MLDSA87():
		return SigAlgMLDSA87, nil
	default:
		return "", fmt.Errorf("unsupported mldsa parameter set %s: %w", p.String(), ErrInvalidAlgorithm)
	}
}

// MLDSASigner signs messages, compact JWS access tokens, X.509 certificates,
// and scientific SQLite manifests using Go 1.27 stdlib FIPS 204 [crypto/mldsa]
// (ADR-0024 §1).
//
// An MLDSASigner is safe for concurrent use by multiple goroutines. Formatting
// or logging an MLDSASigner unconditionally redacts private key material.
type MLDSASigner struct {
	key   *mldsa.PrivateKey
	alg   SignatureAlgorithm
	keyID string
}

// MLDSAVerifier verifies FIPS 204 ML-DSA-65 or ML-DSA-87 signatures, JWS
// tokens, and scientific SQLite manifests.
//
// An MLDSAVerifier is safe for concurrent use by multiple goroutines.
type MLDSAVerifier struct {
	key   *mldsa.PublicKey
	alg   SignatureAlgorithm
	keyID string
}

// GenerateMLDSASigner generates a fresh FIPS 204 ML-DSA signing key pair for
// alg ([SigAlgMLDSA65] or [SigAlgMLDSA87]) labeled with keyID.
func GenerateMLDSASigner(alg SignatureAlgorithm, keyID string) (*MLDSASigner, error) {
	params, err := alg.Parameters()
	if err != nil {
		return nil, err
	}
	sk, err := mldsa.GenerateKey(params)
	if err != nil {
		return nil, fmt.Errorf("generate %s key: %w", alg, err)
	}
	return &MLDSASigner{
		key:   sk,
		alg:   alg,
		keyID: strings.TrimSpace(keyID),
	}, nil
}

// NewMLDSASignerFromSeed reconstructs a FIPS 204 ML-DSA signer from a 32-byte
// ([MLDSASeedSize]) seed.
func NewMLDSASignerFromSeed(alg SignatureAlgorithm, keyID string, seed []byte) (*MLDSASigner, error) {
	params, err := alg.Parameters()
	if err != nil {
		return nil, err
	}
	if len(seed) != MLDSASeedSize {
		return nil, fmt.Errorf("mldsa seed length %d must equal %d: %w", len(seed), MLDSASeedSize, ErrInvalidKey)
	}
	sk, err := mldsa.NewPrivateKey(params, seed)
	if err != nil {
		return nil, fmt.Errorf("parse %s private key seed: %w", alg, ErrInvalidKey)
	}
	return &MLDSASigner{
		key:   sk,
		alg:   alg,
		keyID: strings.TrimSpace(keyID),
	}, nil
}

// ParseMLDSASignerPEM parses a PKCS#8 PEM-encoded FIPS 204 ML-DSA-65 or
// ML-DSA-87 private key produced by [MLDSASigner.MarshalPEM] or standard RFC
// 9881 tooling.
func ParseMLDSASignerPEM(pemBytes []byte, keyID string) (*MLDSASigner, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil || block.Type != pemTypePrivateKey {
		return nil, fmt.Errorf("expected PEM block %q: %w", pemTypePrivateKey, ErrInvalidKey)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse pkcs8 mldsa private key: %w", ErrInvalidKey)
	}
	sk, ok := parsed.(*mldsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("pkcs8 key is %T, expected *mldsa.PrivateKey: %w", parsed, ErrInvalidKey)
	}
	alg, err := sigAlgFromParams(sk.PublicKey().Parameters())
	if err != nil {
		return nil, err
	}
	return &MLDSASigner{
		key:   sk,
		alg:   alg,
		keyID: strings.TrimSpace(keyID),
	}, nil
}

// NewMLDSAVerifier constructs an [MLDSAVerifier] from raw FIPS 204 public key
// bytes.
func NewMLDSAVerifier(alg SignatureAlgorithm, keyID string, publicKeyBytes []byte) (*MLDSAVerifier, error) {
	params, err := alg.Parameters()
	if err != nil {
		return nil, err
	}
	pk, err := mldsa.NewPublicKey(params, publicKeyBytes)
	if err != nil {
		return nil, fmt.Errorf("parse %s public key: %w", alg, ErrInvalidKey)
	}
	return &MLDSAVerifier{
		key:   pk,
		alg:   alg,
		keyID: strings.TrimSpace(keyID),
	}, nil
}

// ParseMLDSAVerifierPEM parses a PKIX SubjectPublicKeyInfo PEM-encoded FIPS 204
// ML-DSA-65 or ML-DSA-87 public key produced by [MLDSAVerifier.MarshalPEM].
func ParseMLDSAVerifierPEM(pemBytes []byte, keyID string) (*MLDSAVerifier, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil || block.Type != pemTypePublicKey {
		return nil, fmt.Errorf("expected PEM block %q: %w", pemTypePublicKey, ErrInvalidKey)
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse pkix mldsa public key: %w", ErrInvalidKey)
	}
	pk, ok := parsed.(*mldsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("pkix key is %T, expected *mldsa.PublicKey: %w", parsed, ErrInvalidKey)
	}
	alg, err := sigAlgFromParams(pk.Parameters())
	if err != nil {
		return nil, err
	}
	return &MLDSAVerifier{
		key:   pk,
		alg:   alg,
		keyID: strings.TrimSpace(keyID),
	}, nil
}

// KeyID returns the key identifier (kid) associated with s.
func (s *MLDSASigner) KeyID() string {
	if s == nil {
		return ""
	}
	return s.keyID
}

// Algorithm returns the FIPS 204 algorithm ([SigAlgMLDSA65] or [SigAlgMLDSA87])
// used by s.
func (s *MLDSASigner) Algorithm() SignatureAlgorithm {
	if s == nil {
		return ""
	}
	return s.alg
}

// PrivateKey exposes the underlying stdlib [*mldsa.PrivateKey] for direct use
// with crypto/x509 certificate issuance (internal AKS mTLS PKI, ADR-0024).
func (s *MLDSASigner) PrivateKey() *mldsa.PrivateKey {
	if s == nil {
		return nil
	}
	return s.key
}

// Seed returns a fresh copy of the 32-byte FIPS 204 private key seed. Wipe the
// returned slice with [ZeroBytes] after persistence.
func (s *MLDSASigner) Seed() []byte {
	if s == nil || s.key == nil {
		return nil
	}
	raw := s.key.Bytes()
	out := make([]byte, len(raw))
	copy(out, raw)
	return out
}

// Verifier returns the public [MLDSAVerifier] paired with s.
func (s *MLDSASigner) Verifier() *MLDSAVerifier {
	if s == nil || s.key == nil {
		return nil
	}
	return &MLDSAVerifier{
		key:   s.key.PublicKey(),
		alg:   s.alg,
		keyID: s.keyID,
	}
}

// MarshalPEM encodes s as a PKCS#8 "PRIVATE KEY" PEM block using Go 1.27
// crypto/x509 RFC 9881 support.
func (s *MLDSASigner) MarshalPEM() ([]byte, error) {
	if s == nil || s.key == nil {
		return nil, fmt.Errorf("mldsa signer is nil: %w", ErrInvalidKey)
	}
	der, err := x509.MarshalPKCS8PrivateKey(s.key)
	if err != nil {
		return nil, fmt.Errorf("marshal mldsa pkcs8 private key: %w", err)
	}
	defer ZeroBytes(der)
	return pem.EncodeToMemory(&pem.Block{
		Type:  pemTypePrivateKey,
		Bytes: der,
	}), nil
}

// Sign signs message using hedged FIPS 204 ML-DSA with optional domain
// separation context (at most [MLDSAMaxContextLen] = 255 bytes).
func (s *MLDSASigner) Sign(message []byte, context string) ([]byte, error) {
	if s == nil || s.key == nil {
		return nil, fmt.Errorf("mldsa signer is nil: %w", ErrInvalidKey)
	}
	if len(context) > MLDSAMaxContextLen {
		return nil, fmt.Errorf("mldsa context length %d exceeds max %d: %w", len(context), MLDSAMaxContextLen, ErrInvalidSignature)
	}
	sig, err := s.key.Sign(rand.Reader, message, &mldsa.Options{Context: context})
	if err != nil {
		return nil, fmt.Errorf("mldsa sign: %w", err)
	}
	return sig, nil
}

// SignDeterministic signs message using deterministic FIPS 204 ML-DSA
// (reproducible output for identical key, message, and context).
func (s *MLDSASigner) SignDeterministic(message []byte, context string) ([]byte, error) {
	if s == nil || s.key == nil {
		return nil, fmt.Errorf("mldsa signer is nil: %w", ErrInvalidKey)
	}
	if len(context) > MLDSAMaxContextLen {
		return nil, fmt.Errorf("mldsa context length %d exceeds max %d: %w", len(context), MLDSAMaxContextLen, ErrInvalidSignature)
	}
	sig, err := s.key.SignDeterministic(message, &mldsa.Options{Context: context})
	if err != nil {
		return nil, fmt.Errorf("mldsa deterministic sign: %w", err)
	}
	return sig, nil
}

type jwsProtectedHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	Typ string `json:"typ"`
}

// SignJWS produces a compact JWS string ("<header>.<payload>.<signature>")
// signed with FIPS 204 ML-DSA (empty context per JOSE ML-DSA convention) and
// protected header {"alg": s.Algorithm(), "kid": s.KeyID(), "typ": "JWT"}.
//
// The signer must carry a non-empty KeyID so verifiers can perform crypto-agile
// kid lookup during key rotation (ADR-0024 §6.3).
func (s *MLDSASigner) SignJWS(payload []byte) (string, error) {
	if s == nil || s.key == nil {
		return "", fmt.Errorf("mldsa signer is nil: %w", ErrInvalidKey)
	}
	if s.keyID == "" {
		return "", fmt.Errorf("jws signing requires non-empty key id: %w", ErrInvalidKey)
	}

	hdrBytes, err := json.Marshal(jwsProtectedHeader{
		Alg: string(s.alg),
		Kid: s.keyID,
		Typ: "JWT",
	})
	if err != nil {
		return "", fmt.Errorf("marshal jws protected header: %w", err)
	}

	signingInput := base64.RawURLEncoding.EncodeToString(hdrBytes) + "." + base64.RawURLEncoding.EncodeToString(payload)
	sig, err := s.Sign([]byte(signingInput), "")
	if err != nil {
		return "", err
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// String implements [fmt.Stringer] and unconditionally redacts private bytes.
func (s *MLDSASigner) String() string {
	if s == nil {
		return "MLDSASigner{<nil>}"
	}
	return fmt.Sprintf("MLDSASigner{alg=%s kid=%q key=[REDACTED]}", s.alg, s.keyID)
}

// GoString implements [fmt.GoStringer] and unconditionally redacts private
// bytes.
func (s *MLDSASigner) GoString() string {
	return s.String()
}

// LogValue implements [slog.LogValuer] and emits only non-secret key metadata.
func (s *MLDSASigner) LogValue() slog.Value {
	if s == nil {
		return slog.StringValue("MLDSASigner{<nil>}")
	}
	return slog.GroupValue(
		slog.String("algorithm", string(s.alg)),
		slog.String("kid", s.keyID),
		slog.String("key", "[REDACTED]"),
	)
}

// KeyID returns the key identifier (kid) associated with v.
func (v *MLDSAVerifier) KeyID() string {
	if v == nil {
		return ""
	}
	return v.keyID
}

// Algorithm returns the FIPS 204 algorithm ([SigAlgMLDSA65] or [SigAlgMLDSA87])
// verified by v.
func (v *MLDSAVerifier) Algorithm() SignatureAlgorithm {
	if v == nil {
		return ""
	}
	return v.alg
}

// PublicKey exposes the underlying stdlib [*mldsa.PublicKey].
func (v *MLDSAVerifier) PublicKey() *mldsa.PublicKey {
	if v == nil {
		return nil
	}
	return v.key
}

// PublicKeyBytes returns a fresh copy of the raw FIPS 204 public key bytes.
func (v *MLDSAVerifier) PublicKeyBytes() []byte {
	if v == nil || v.key == nil {
		return nil
	}
	raw := v.key.Bytes()
	out := make([]byte, len(raw))
	copy(out, raw)
	return out
}

// MarshalPEM encodes v as a PKIX "PUBLIC KEY" PEM block using Go 1.27
// crypto/x509 RFC 9881 support.
func (v *MLDSAVerifier) MarshalPEM() ([]byte, error) {
	if v == nil || v.key == nil {
		return nil, fmt.Errorf("mldsa verifier is nil: %w", ErrInvalidKey)
	}
	der, err := x509.MarshalPKIXPublicKey(v.key)
	if err != nil {
		return nil, fmt.Errorf("marshal mldsa pkix public key: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{
		Type:  pemTypePublicKey,
		Bytes: der,
	}), nil
}

// Verify checks a FIPS 204 ML-DSA signature over message and context, returning
// [ErrInvalidSignature] on any mismatch or malformed input.
func (v *MLDSAVerifier) Verify(message, signature []byte, context string) error {
	if v == nil || v.key == nil {
		return fmt.Errorf("mldsa verifier is nil: %w", ErrInvalidKey)
	}
	if len(context) > MLDSAMaxContextLen {
		return fmt.Errorf("mldsa context length %d exceeds max %d: %w", len(context), MLDSAMaxContextLen, ErrInvalidSignature)
	}
	if err := mldsa.Verify(v.key, message, signature, &mldsa.Options{Context: context}); err != nil {
		return fmt.Errorf("verify %s signature: %w", v.alg, ErrInvalidSignature)
	}
	return nil
}

// VerifyJWS parses and verifies a compact JWS string signed by this verifier's
// key, rejecting algorithm mismatches, key-ID mismatches, malformed Base64URL,
// and invalid signatures with [ErrInvalidSignature].
func (v *MLDSAVerifier) VerifyJWS(token string) ([]byte, error) {
	if v == nil || v.key == nil {
		return nil, fmt.Errorf("mldsa verifier is nil: %w", ErrInvalidKey)
	}
	hdr, signingInput, payload, sig, err := parseCompactJWS(token)
	if err != nil {
		return nil, err
	}
	if hdr.Alg != string(v.alg) {
		return nil, fmt.Errorf("jws alg %q does not match verifier alg %q: %w", hdr.Alg, v.alg, ErrInvalidSignature)
	}
	if v.keyID != "" && hdr.Kid != v.keyID {
		return nil, fmt.Errorf("jws kid %q does not match verifier kid %q: %w", hdr.Kid, v.keyID, ErrInvalidSignature)
	}
	if err = v.Verify([]byte(signingInput), sig, ""); err != nil {
		return nil, err
	}
	return payload, nil
}

// MLDSAVerifierSet manages overlapping [MLDSAVerifier] entries keyed by KeyID
// (kid) for zero-downtime JWT and dataset signing key rotation (ADR-0024 §6.3).
//
// All methods on MLDSAVerifierSet are safe for concurrent use.
type MLDSAVerifierSet struct {
	mu        sync.RWMutex
	verifiers map[string]*MLDSAVerifier
}

// NewMLDSAVerifierSet constructs an [MLDSAVerifierSet] from one or more
// verifiers, each of which must have a unique non-empty KeyID.
func NewMLDSAVerifierSet(verifiers ...*MLDSAVerifier) (*MLDSAVerifierSet, error) {
	set := &MLDSAVerifierSet{
		verifiers: make(map[string]*MLDSAVerifier, len(verifiers)),
	}
	for _, v := range verifiers {
		if err := set.Add(v); err != nil {
			return nil, err
		}
	}
	return set, nil
}

// Add registers verifier in the set under verifier.KeyID(), rejecting nil
// verifiers, empty key IDs, or duplicate key IDs.
func (s *MLDSAVerifierSet) Add(verifier *MLDSAVerifier) error {
	if verifier == nil || verifier.key == nil {
		return fmt.Errorf("mldsa verifier is nil: %w", ErrInvalidKey)
	}
	if verifier.keyID == "" {
		return fmt.Errorf("mldsa verifier requires non-empty key id: %w", ErrInvalidKey)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.verifiers[verifier.keyID]; exists {
		return fmt.Errorf("duplicate verifier key id %q: %w", verifier.keyID, ErrInvalidKeyRing)
	}
	s.verifiers[verifier.keyID] = verifier
	return nil
}

// Remove deletes keyID from the verifier set once its rotation overlap window
// has elapsed.
func (s *MLDSAVerifierSet) Remove(keyID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.verifiers, keyID)
}

// Lookup retrieves the verifier registered under keyID.
func (s *MLDSAVerifierSet) Lookup(keyID string) (*MLDSAVerifier, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.verifiers[keyID]
	return v, ok
}

// VerifyJWS resolves the verifier matching the token's protected kid header,
// enforces exact alg matching against that verifier, and verifies the ML-DSA
// signature.
func (s *MLDSAVerifierSet) VerifyJWS(token string) (keyID string, payload []byte, err error) {
	hdr, signingInput, payloadBytes, sig, err := parseCompactJWS(token)
	if err != nil {
		return "", nil, err
	}
	if hdr.Kid == "" {
		return "", nil, fmt.Errorf("jws protected header missing kid: %w", ErrInvalidSignature)
	}

	verifier, ok := s.Lookup(hdr.Kid)
	if !ok {
		return "", nil, fmt.Errorf("unknown jws kid %q: %w", hdr.Kid, ErrInvalidSignature)
	}
	if hdr.Alg != string(verifier.alg) {
		return "", nil, fmt.Errorf("jws alg %q does not match key %q alg %q: %w", hdr.Alg, hdr.Kid, verifier.alg, ErrInvalidSignature)
	}
	if err = verifier.Verify([]byte(signingInput), sig, ""); err != nil {
		return "", nil, err
	}
	return hdr.Kid, payloadBytes, nil
}

func parseCompactJWS(token string) (jwsProtectedHeader, string, []byte, []byte, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return jwsProtectedHeader{}, "", nil, nil, fmt.Errorf("malformed compact jws: %w", ErrInvalidSignature)
	}

	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return jwsProtectedHeader{}, "", nil, nil, fmt.Errorf("decode jws header: %w", ErrInvalidSignature)
	}
	var hdr jwsProtectedHeader
	if err = json.Unmarshal(hdrBytes, &hdr); err != nil {
		return jwsProtectedHeader{}, "", nil, nil, fmt.Errorf("unmarshal jws header: %w", ErrInvalidSignature)
	}
	if _, err = ParseSignatureAlgorithm(hdr.Alg); err != nil {
		return jwsProtectedHeader{}, "", nil, nil, fmt.Errorf("unsupported jws alg %q: %w", hdr.Alg, ErrInvalidSignature)
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return jwsProtectedHeader{}, "", nil, nil, fmt.Errorf("decode jws payload: %w", ErrInvalidSignature)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return jwsProtectedHeader{}, "", nil, nil, fmt.Errorf("decode jws signature: %w", ErrInvalidSignature)
	}

	signingInput := parts[0] + "." + parts[1]
	return hdr, signingInput, payload, sig, nil
}

// SQLiteDatasetManifest represents the canonical signed metadata stored in
// dataset_metadata inside PrincessPink's read-only scientific reference SQLite
// datasets (docs/domain/data-models.md §6.3, ADR-0024 §5.4).
type SQLiteDatasetManifest struct {
	// DatasetKey uniquely identifies the reference dataset (for example
	// "desire_reference_curves").
	DatasetKey string

	// SemanticVersion is the dataset's SemVer version (for example "1.0.0").
	SemanticVersion string

	// SchemaVersion is the table schema version inside the SQLite file.
	SchemaVersion string

	// ContentSHA384 is the lowercase 96-character hex SHA-384 digest of the
	// canonical dataset payload.
	ContentSHA384 string

	// SigningKeyID identifies the trusted build-time ML-DSA key that signed the
	// manifest.
	SigningKeyID string

	// ScientificSources cites the peer-reviewed sources for the dataset.
	ScientificSources string

	// BuiltAt is the RFC 3339 UTC timestamp when the artifact was produced.
	BuiltAt string
}

// Validate checks that every required manifest field is populated and that
// ContentSHA384 is a valid 96-character lowercase hexadecimal SHA-384 digest.
func (m SQLiteDatasetManifest) Validate() error {
	switch {
	case strings.TrimSpace(m.DatasetKey) == "":
		return fmt.Errorf("manifest dataset_key is empty: %w", ErrInvalidSignature)
	case strings.TrimSpace(m.SemanticVersion) == "":
		return fmt.Errorf("manifest semantic_version is empty: %w", ErrInvalidSignature)
	case strings.TrimSpace(m.SchemaVersion) == "":
		return fmt.Errorf("manifest schema_version is empty: %w", ErrInvalidSignature)
	case strings.TrimSpace(m.SigningKeyID) == "":
		return fmt.Errorf("manifest signing_key_id is empty: %w", ErrInvalidSignature)
	case strings.TrimSpace(m.ScientificSources) == "":
		return fmt.Errorf("manifest scientific_sources is empty: %w", ErrInvalidSignature)
	case strings.TrimSpace(m.BuiltAt) == "":
		return fmt.Errorf("manifest built_at is empty: %w", ErrInvalidSignature)
	}
	if len(m.ContentSHA384) != TokenHashSize*2 || m.ContentSHA384 != strings.ToLower(m.ContentSHA384) {
		return fmt.Errorf("manifest content_sha384 must be %d lowercase hex characters: %w", TokenHashSize*2, ErrInvalidSignature)
	}
	if _, err := hex.DecodeString(m.ContentSHA384); err != nil {
		return fmt.Errorf("manifest content_sha384 is not valid hex: %w", ErrInvalidSignature)
	}
	return nil
}

// CanonicalBytes produces an unambiguous length-prefixed byte encoding of m so
// no field boundary ambiguity or concatenation collision is possible when
// signing or verifying dataset_metadata records.
func (m SQLiteDatasetManifest) CanonicalBytes() ([]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	fields := []string{
		"princesspink:sqlite-manifest:v1",
		m.DatasetKey,
		m.SemanticVersion,
		m.SchemaVersion,
		m.ContentSHA384,
		m.SigningKeyID,
		m.ScientificSources,
		m.BuiltAt,
	}

	var out []byte
	for _, f := range fields {
		n := len(f)
		if n > math.MaxUint32 {
			return nil, fmt.Errorf("manifest field exceeds max length: %w", ErrInvalidSignature)
		}
		out = append(out, byte((n>>24)&0xff), byte((n>>16)&0xff), byte((n>>8)&0xff), byte(n&0xff))
		out = append(out, f...)
	}
	return out, nil
}

// SignManifest signs manifest using signer and the dedicated
// [MLDSAContextSQLiteManifest] domain-separation context (ADR-0024 §5.4).
//
// If signer carries a non-empty KeyID, it must match manifest.SigningKeyID.
func SignManifest(signer *MLDSASigner, manifest SQLiteDatasetManifest) ([]byte, error) {
	if signer == nil || signer.key == nil {
		return nil, fmt.Errorf("mldsa signer is nil: %w", ErrInvalidKey)
	}
	if signer.keyID != "" && manifest.SigningKeyID != signer.keyID {
		return nil, fmt.Errorf("manifest signing_key_id %q does not match signer kid %q: %w", manifest.SigningKeyID, signer.keyID, ErrInvalidKey)
	}
	canonical, err := manifest.CanonicalBytes()
	if err != nil {
		return nil, err
	}
	return signer.Sign(canonical, MLDSAContextSQLiteManifest)
}

// VerifyManifest verifies a FIPS 204 ML-DSA signature over manifest using the
// [MLDSAContextSQLiteManifest] domain-separation context.
func VerifyManifest(verifier *MLDSAVerifier, manifest SQLiteDatasetManifest, signature []byte) error {
	if verifier == nil || verifier.key == nil {
		return fmt.Errorf("mldsa verifier is nil: %w", ErrInvalidKey)
	}
	canonical, err := manifest.CanonicalBytes()
	if err != nil {
		return err
	}
	if verifier.keyID != "" && manifest.SigningKeyID != verifier.keyID {
		return fmt.Errorf("manifest signing_key_id %q does not match verifier kid %q: %w", manifest.SigningKeyID, verifier.keyID, ErrInvalidSignature)
	}
	return verifier.Verify(canonical, signature, MLDSAContextSQLiteManifest)
}

// VerifyManifestAndContent verifies both the ML-DSA signature over manifest and
// the streaming SHA-384 digest of content against manifest.ContentSHA384 in
// constant time (ADR-0024 §5.4, Stage 4 setup-verify).
func VerifyManifestAndContent(verifier *MLDSAVerifier, manifest SQLiteDatasetManifest, signature []byte, content io.Reader) error {
	if err := VerifyManifest(verifier, manifest, signature); err != nil {
		return err
	}
	if content == nil {
		return fmt.Errorf("manifest content reader is nil: %w", ErrInvalidSignature)
	}
	actualHex, err := SHA384ReaderHex(content)
	if err != nil {
		return err
	}
	if !EqualDigest([]byte(actualHex), []byte(manifest.ContentSHA384)) {
		return fmt.Errorf("content sha-384 digest mismatch: %w", ErrInvalidSignature)
	}
	return nil
}
