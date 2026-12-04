// SPDX-License-Identifier: BSD-3-Clause

package config

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// TLSFileOptions holds PEM file paths and TLS/mTLS transport knobs used by
// [BuildServerTLSConfig] and [BuildClientTLSConfig] to assemble hardened
// [*tls.Config] instances across PrincessPink libraries and microservices
// (ADR-0006, ADR-0012).
type TLSFileOptions struct {
	// MTLSEnabled requires mutual X.509 peer certificate authentication.
	MTLSEnabled bool

	// MinVersion sets the minimum TLS protocol version ("1.2", "1.3", or empty
	// which defaults to "1.3"; mandatory "1.3" in cloud environments).
	MinVersion string

	// CertFile is the path to the PEM-encoded X.509 certificate for this peer.
	CertFile string

	// KeyFile is the path to the PEM-encoded private key matching CertFile.
	KeyFile string

	// CAFile is the path to the PEM-encoded CA bundle verifying the remote peer.
	CAFile string

	// ServerName optionally overrides the expected TLS server name for SNI and
	// server certificate hostname verification on client connections.
	ServerName string

	// InsecureSkipVerify disables server certificate verification on client
	// connections (strictly forbidden in dev, staging, and prod).
	InsecureSkipVerify bool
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

// LoadCertPool reads a PEM-encoded X.509 CA certificate bundle from caFile and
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
// from certFile and keyFile. Missing paths or invalid key pairs return an error
// wrapping [ErrTLSConfig].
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
	return cert, nil
}

// BuildServerTLSConfig constructs a validated server [*tls.Config] for env and
// opts, enforcing TLS 1.3 minimum protocol version in cloud environments
// (dev, staging, prod) and configuring [tls.RequireAndVerifyClientCert] when
// opts.MTLSEnabled is true (ADR-0012).
func BuildServerTLSConfig(env Environment, opts TLSFileOptions) (*tls.Config, error) {
	minVersion, err := ParseTLSMinVersion(opts.MinVersion)
	if err != nil {
		return nil, err
	}
	if env.IsCloud() && minVersion < tls.VersionTLS13 {
		return nil, fmt.Errorf("%w: server TLS minimum version must be 1.3 in cloud environment %q", ErrInsecureCloudConfig, env)
	}

	cert, err := LoadKeyPair(opts.CertFile, opts.KeyFile)
	if err != nil {
		return nil, err
	}

	tlsCfg := &tls.Config{
		MinVersion:   minVersion,
		Certificates: []tls.Certificate{cert},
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
// opts, enforcing TLS 1.3 and prohibiting InsecureSkipVerify in cloud
// environments (dev, staging, prod) (ADR-0012).
func BuildClientTLSConfig(env Environment, opts TLSFileOptions) (*tls.Config, error) {
	minVersion, err := ParseTLSMinVersion(opts.MinVersion)
	if err != nil {
		return nil, err
	}
	if env.IsCloud() && minVersion < tls.VersionTLS13 {
		return nil, fmt.Errorf("%w: client TLS minimum version must be 1.3 in cloud environment %q", ErrInsecureCloudConfig, env)
	}

	tlsCfg := &tls.Config{
		MinVersion: minVersion,
		ServerName: strings.TrimSpace(opts.ServerName),
	}

	if opts.InsecureSkipVerify {
		if env.IsCloud() {
			return nil, fmt.Errorf("%w: client TLS InsecureSkipVerify is forbidden in cloud environment %q", ErrInsecureCloudConfig, env)
		}
		// Permitted strictly in ENVIRONMENT=local for self-signed local endpoints.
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
