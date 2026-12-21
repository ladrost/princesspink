// SPDX-License-Identifier: BSD-3-Clause

package config

import (
	"crypto/mldsa"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// IsPostQuantumCurve reports whether id is a Go 1.27+ post-quantum hybrid or
// pure ML-KEM TLS 1.3 key exchange group approved by ADR-0024
// ([tls.SecP384r1MLKEM1024], [tls.X25519MLKEM768], [tls.SecP256r1MLKEM768], or
// [tls.MLKEM1024]).
func IsPostQuantumCurve(id tls.CurveID) bool {
	switch id {
	case tls.SecP384r1MLKEM1024, tls.X25519MLKEM768, tls.SecP256r1MLKEM768, tls.MLKEM1024:
		return true
	default:
		return false
	}
}

// PostQuantumHybridCurvePreferences returns a fresh slice containing
// PrincessPink's mandatory Post-Quantum Hybrid TLS 1.3 key exchange groups
// prioritized per ADR-0024 ([tls.SecP384r1MLKEM1024], [tls.X25519MLKEM768],
// [tls.SecP256r1MLKEM768]).
func PostQuantumHybridCurvePreferences() []tls.CurveID {
	return []tls.CurveID{
		tls.SecP384r1MLKEM1024,
		tls.X25519MLKEM768,
		tls.SecP256r1MLKEM768,
	}
}

// PostQuantumCurvePreferences returns a fresh slice of Go 1.27+ post-quantum
// TLS 1.3 key exchange groups prioritizing [tls.SecP384r1MLKEM1024],
// [tls.X25519MLKEM768], and [tls.SecP256r1MLKEM768], optionally appending pure
// FIPS 203 [tls.MLKEM1024] for internal AKS mTLS links when
// includePureMLKEM1024 is true (ADR-0024).
func PostQuantumCurvePreferences(includePureMLKEM1024 bool) []tls.CurveID {
	curves := PostQuantumHybridCurvePreferences()
	if includePureMLKEM1024 {
		curves = append(curves, tls.MLKEM1024)
	}
	return curves
}

func isSupportedTLSCurve(id tls.CurveID) bool {
	if IsPostQuantumCurve(id) {
		return true
	}
	switch id {
	case tls.X25519, tls.CurveP256, tls.CurveP384, tls.CurveP521:
		return true
	default:
		return false
	}
}

// TLSFileOptions holds PEM file paths and Post-Quantum Hybrid TLS 1.3 / mTLS
// transport knobs used by [BuildServerTLSConfig] and [BuildClientTLSConfig] to
// assemble hardened [*tls.Config] instances across PrincessPink libraries and
// microservices (ADR-0006, ADR-0012, ADR-0024).
type TLSFileOptions struct {
	// CurvePreferences optionally overrides the explicit TLS 1.3 key exchange
	// list. When empty, [PostQuantumCurvePreferences] is used (plus classical
	// fallback curves strictly when RequirePQ is explicitly false in local
	// mode). When PQ is required, every entry must satisfy [IsPostQuantumCurve].
	CurvePreferences []tls.CurveID

	// MinVersion sets the minimum TLS protocol version ("1.2", "1.3", or empty
	// which defaults to "1.3"; mandatory "1.3" in cloud environments and
	// whenever post-quantum key exchange is required).
	MinVersion string

	// CertFile is the path to the PEM-encoded X.509 certificate for this peer
	// (supporting both classical ECDSA/Ed25519 and FIPS 204 ML-DSA-65/ML-DSA-87
	// certificates per ADR-0024).
	CertFile string

	// KeyFile is the path to the PEM-encoded private key matching CertFile.
	KeyFile string

	// CAFile is the path to the PEM-encoded CA bundle verifying the remote peer.
	CAFile string

	// ServerName optionally overrides the expected TLS server name for SNI and
	// server certificate hostname verification on client connections.
	ServerName string

	// RequirePQ enforces Post-Quantum Hybrid TLS 1.3 key exchange
	// (TLS_PQ_REQUIRED). Nil defaults to true so all services automatically
	// inherit post-quantum transport security; setting false fails fast with
	// [ErrInsecureCloudConfig] in dev, staging, and prod and enables classical
	// fallback curves strictly in local mode (ADR-0024).
	RequirePQ *bool

	// MTLSEnabled requires mutual X.509 peer certificate authentication.
	MTLSEnabled bool

	// InsecureSkipVerify disables server certificate verification on client
	// connections (strictly forbidden in dev, staging, and prod).
	InsecureSkipVerify bool

	// AllowPureMLKEM1024 appends pure FIPS 203 [tls.MLKEM1024] after the hybrid
	// post-quantum key exchange groups for internal AKS mTLS links (ADR-0024).
	AllowPureMLKEM1024 bool
}

// ParseTLSMinVersion converts a configured minimum TLS protocol version string
// ("1.2", "1.3", or empty which defaults to "1.3") into the corresponding
// [crypto/tls] version constant. Unsupported values return an error wrapping
// [ErrInvalidValue].
func ParseTLSMinVersion(raw string) (uint16, error) {
	switch strings.TrimSpace(raw) {
	case "", tlsVersion13:
		return tls.VersionTLS13, nil
	case tlsVersion12:
		return tls.VersionTLS12, nil
	default:
		return 0, fmt.Errorf("%w: unsupported TLS minimum version %q (expected %q or %q)", ErrInvalidValue, raw, tlsVersion12, tlsVersion13)
	}
}

// LoadCertPool reads a PEM-encoded X.509 CA certificate bundle from caFile
// (supporting classical and FIPS 204 ML-DSA-65/ML-DSA-87 CA certificates) and
// parses it into an [*x509.CertPool]. Empty paths, unreadable files, and
// bundles containing no valid PEM certificates return an error wrapping
// [ErrTLSConfig].
func LoadCertPool(caFile string) (*x509.CertPool, error) {
	cleaned := filepath.Clean(strings.TrimSpace(caFile))
	if cleaned == "" || cleaned == "." {
		return nil, fmt.Errorf("%w: CA file path must not be empty", ErrTLSConfig)
	}
	// CA bundle paths come exclusively from validated service configuration
	// (mounted Key Vault CSI / cert-manager volumes or local test PKI paths).
	pemBytes, err := os.ReadFile(cleaned)
	if err != nil {
		return nil, fmt.Errorf("%w: read CA bundle %q: %w", ErrTLSConfig, cleaned, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemBytes) {
		return nil, fmt.Errorf("%w: parse CA bundle %q: no valid PEM certificates found", ErrTLSConfig, cleaned)
	}
	return pool, nil
}

// LoadKeyPair reads a PEM-encoded X.509 certificate and matching private key
// from certFile and keyFile, supporting both classical (ECDSA/Ed25519/RSA) and
// Go 1.27+ FIPS 204 ML-DSA-65/ML-DSA-87 PKCS#8 X.509 key pairs (ADR-0024).
// Missing paths, invalid key pairs, or ML-DSA-44 certificates below
// PrincessPink's NIST Category 3–5 baseline return an error wrapping
// [ErrTLSConfig].
func LoadKeyPair(certFile, keyFile string) (tls.Certificate, error) {
	cleanCert := filepath.Clean(strings.TrimSpace(certFile))
	cleanKey := filepath.Clean(strings.TrimSpace(keyFile))
	if cleanCert == "" || cleanCert == "." || cleanKey == "" || cleanKey == "." {
		return tls.Certificate{}, fmt.Errorf("%w: TLS cert and key file paths must both be set", ErrTLSConfig)
	}
	cert, err := tls.LoadX509KeyPair(cleanCert, cleanKey)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("%w: load X.509 key pair (%q, %q): %w", ErrTLSConfig, cleanCert, cleanKey, err)
	}
	if err := validateLoadedKeyPair(cert); err != nil {
		return tls.Certificate{}, err
	}
	return cert, nil
}

func validateLoadedKeyPair(cert tls.Certificate) error {
	if sk, ok := cert.PrivateKey.(*mldsa.PrivateKey); ok {
		params := sk.PublicKey().Parameters()
		if params != mldsa.MLDSA65() && params != mldsa.MLDSA87() {
			return fmt.Errorf("%w: unsupported ML-DSA certificate parameter set %s (ADR-0024 requires ML-DSA-65 or ML-DSA-87)", ErrTLSConfig, params.String())
		}
	}
	if cert.Leaf != nil && cert.Leaf.SignatureAlgorithm == x509.MLDSA44 {
		return fmt.Errorf("%w: X.509 certificate signed with ML-DSA-44 is below ADR-0024 minimum (use ML-DSA-65 or ML-DSA-87)", ErrTLSConfig)
	}
	return nil
}

func resolveTLSPolicy(env Environment, opts TLSFileOptions, peerRole string) (uint16, []tls.CurveID, bool, error) {
	if !env.IsValid() {
		return 0, nil, false, fmt.Errorf("%w: ENVIRONMENT %q must be one of local, dev, staging, prod", ErrInvalidValue, string(env))
	}
	minVersion, err := ParseTLSMinVersion(opts.MinVersion)
	if err != nil {
		return 0, nil, false, err
	}

	requirePQ := opts.RequirePQ == nil || *opts.RequirePQ
	if env.IsCloud() {
		if minVersion < tls.VersionTLS13 {
			return 0, nil, false, fmt.Errorf("%w: %s TLS minimum version must be 1.3 in cloud environment %q", ErrInsecureCloudConfig, peerRole, env)
		}
		if !requirePQ {
			return 0, nil, false, fmt.Errorf("%w: %s TLS_PQ_REQUIRED must be true in cloud environment %q (ADR-0024)", ErrInsecureCloudConfig, peerRole, env)
		}
	} else if requirePQ && minVersion < tls.VersionTLS13 {
		return 0, nil, false, fmt.Errorf("%w: %s TLS minimum version 1.3 is required when post-quantum key exchange is enabled", ErrTLSConfig, peerRole)
	}

	curves, err := resolveCurvePreferences(env, opts, requirePQ, peerRole)
	if err != nil {
		return 0, nil, false, err
	}
	return minVersion, curves, requirePQ, nil
}

func resolveCurvePreferences(env Environment, opts TLSFileOptions, requirePQ bool, peerRole string) ([]tls.CurveID, error) {
	if len(opts.CurvePreferences) == 0 {
		curves := PostQuantumCurvePreferences(opts.AllowPureMLKEM1024)
		if !requirePQ {
			// Classical fallback is permitted strictly in ENVIRONMENT=local when
			// RequirePQ is explicitly set to false.
			curves = append(curves, tls.X25519, tls.CurveP384, tls.CurveP256)
		}
		return curves, nil
	}

	out := make([]tls.CurveID, 0, len(opts.CurvePreferences))
	for _, curve := range opts.CurvePreferences {
		if !isSupportedTLSCurve(curve) {
			return nil, fmt.Errorf("%w: unsupported %s TLS key exchange curve %s", ErrTLSConfig, peerRole, curve)
		}
		if requirePQ && !IsPostQuantumCurve(curve) {
			if env.IsCloud() {
				return nil, fmt.Errorf("%w: non-post-quantum %s TLS key exchange %s is forbidden in cloud environment %q (ADR-0024)", ErrInsecureCloudConfig, peerRole, curve, env)
			}
			return nil, fmt.Errorf("%w: non-post-quantum %s TLS key exchange %s is forbidden while TLS_PQ_REQUIRED=true", ErrTLSConfig, peerRole, curve)
		}
		if !slices.Contains(out, curve) {
			out = append(out, curve)
		}
	}
	return out, nil
}

func verifyPostQuantumConnection(cs tls.ConnectionState) error {
	if cs.Version < tls.VersionTLS13 {
		return fmt.Errorf("%w: negotiated TLS version 0x%04x is below required TLS 1.3", ErrTLSConfig, cs.Version)
	}
	if !IsPostQuantumCurve(cs.CurveID) {
		return fmt.Errorf("%w: negotiated TLS key exchange %s is not a post-quantum hybrid or ML-KEM group (ADR-0024)", ErrTLSConfig, cs.CurveID)
	}
	return nil
}

// BuildServerTLSConfig constructs a validated server [*tls.Config] for env and
// opts, setting Go 1.27+ Post-Quantum Hybrid TLS 1.3 CurvePreferences
// ([tls.SecP384r1MLKEM1024], [tls.X25519MLKEM768], [tls.SecP256r1MLKEM768], and
// optional [tls.MLKEM1024]), supporting classical and FIPS 204
// ML-DSA-65/ML-DSA-87 X.509 certificates, enforcing TLS 1.3 and
// TLS_PQ_REQUIRED=true fail-fast in cloud environments (dev, staging, prod),
// and configuring [tls.RequireAndVerifyClientCert] when opts.MTLSEnabled is
// true (ADR-0012, ADR-0024).
func BuildServerTLSConfig(env Environment, opts TLSFileOptions) (*tls.Config, error) {
	minVersion, curves, requirePQ, err := resolveTLSPolicy(env, opts, "server")
	if err != nil {
		return nil, err
	}

	cert, err := LoadKeyPair(opts.CertFile, opts.KeyFile)
	if err != nil {
		return nil, err
	}

	tlsCfg := &tls.Config{
		MinVersion:       minVersion,
		CurvePreferences: curves,
		Certificates:     []tls.Certificate{cert},
	}
	if requirePQ {
		tlsCfg.VerifyConnection = verifyPostQuantumConnection
	}

	if opts.MTLSEnabled {
		pool, poolErr := LoadCertPool(opts.CAFile)
		if poolErr != nil {
			return nil, poolErr
		}
		tlsCfg.ClientCAs = pool
		tlsCfg.ClientAuth = tls.RequireAndVerifyClientCert
	}

	return tlsCfg, nil
}

// BuildClientTLSConfig constructs a validated client [*tls.Config] for env and
// opts, setting Go 1.27+ Post-Quantum Hybrid TLS 1.3 CurvePreferences
// ([tls.SecP384r1MLKEM1024], [tls.X25519MLKEM768], [tls.SecP256r1MLKEM768], and
// optional [tls.MLKEM1024]), supporting classical and FIPS 204
// ML-DSA-65/ML-DSA-87 X.509 certificates, enforcing TLS 1.3,
// TLS_PQ_REQUIRED=true, and prohibiting InsecureSkipVerify in cloud
// environments (dev, staging, prod) (ADR-0012, ADR-0024).
func BuildClientTLSConfig(env Environment, opts TLSFileOptions) (*tls.Config, error) {
	minVersion, curves, requirePQ, err := resolveTLSPolicy(env, opts, "client")
	if err != nil {
		return nil, err
	}

	tlsCfg := &tls.Config{
		MinVersion:       minVersion,
		CurvePreferences: curves,
		ServerName:       strings.TrimSpace(opts.ServerName),
	}
	if requirePQ {
		tlsCfg.VerifyConnection = verifyPostQuantumConnection
	}

	if opts.InsecureSkipVerify {
		if env.IsCloud() {
			return nil, fmt.Errorf("%w: client TLS InsecureSkipVerify is forbidden in cloud environment %q", ErrInsecureCloudConfig, env)
		}
		// Permitted strictly in ENVIRONMENT=local for self-signed local endpoints.
		// #nosec G402 -- Permitted strictly in ENVIRONMENT=local after explicit env.IsCloud() fail-fast guard.
		tlsCfg.InsecureSkipVerify = true
	}

	if strings.TrimSpace(opts.CAFile) != "" {
		pool, poolErr := LoadCertPool(opts.CAFile)
		if poolErr != nil {
			return nil, poolErr
		}
		tlsCfg.RootCAs = pool
	} else if opts.MTLSEnabled {
		return nil, fmt.Errorf("%w: client TLS CA file is required when mTLS is enabled", ErrTLSConfig)
	}

	certSet := strings.TrimSpace(opts.CertFile) != ""
	keySet := strings.TrimSpace(opts.KeyFile) != ""
	if certSet != keySet {
		return nil, fmt.Errorf("%w: client TLS cert and key files must both be set or both empty", ErrTLSConfig)
	}
	if opts.MTLSEnabled || certSet {
		cert, certErr := LoadKeyPair(opts.CertFile, opts.KeyFile)
		if certErr != nil {
			return nil, certErr
		}
		tlsCfg.Certificates = []tls.Certificate{cert}
	}

	return tlsCfg, nil
}
