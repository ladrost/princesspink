// SPDX-License-Identifier: BSD-3-Clause

package telemetry

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ladrost/princesspink/libs/config"
)

const (
	tlsVersion12 = "1.2"
	tlsVersion13 = "1.3"
)

type tlsSettings struct {
	enabled            bool
	mtlsEnabled        bool
	minVersion         string
	certFile           string
	keyFile            string
	caFile             string
	insecureSkipVerify bool
}

func parseTLSMinVersion(raw string) (uint16, error) {
	switch strings.TrimSpace(raw) {
	case "", tlsVersion13:
		return tls.VersionTLS13, nil
	case tlsVersion12:
		return tls.VersionTLS12, nil
	default:
		return 0, fmt.Errorf("%w: unsupported TLS minimum version %q (expected %q or %q)", ErrInvalidConfig, raw, tlsVersion12, tlsVersion13)
	}
}

func loadCertPool(caFile string) (*x509.CertPool, error) {
	cleaned := filepath.Clean(strings.TrimSpace(caFile))
	if cleaned == "" || cleaned == "." {
		return nil, fmt.Errorf("%w: CA file path must not be empty", ErrTLSConfig)
	}
	// CA bundle paths come exclusively from validated service configuration
	// (mounted Key Vault CSI / cert-manager volumes or local dev paths).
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

func loadKeyPair(certFile, keyFile string) (tls.Certificate, error) {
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

func buildClientTLSConfig(env config.Environment, s tlsSettings) (*tls.Config, error) {
	minVersion, err := parseTLSMinVersion(s.minVersion)
	if err != nil {
		return nil, err
	}
	if env.IsCloud() && minVersion < tls.VersionTLS13 {
		return nil, fmt.Errorf("%w: %w: OTLP TLS minimum version must be 1.3 in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env)
	}

	tlsCfg := &tls.Config{
		MinVersion: minVersion,
	}

	if s.insecureSkipVerify {
		if env.IsCloud() {
			return nil, fmt.Errorf("%w: %w: OTLP TLS certificate verification cannot be skipped in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env)
		}
		// Only permitted in ENVIRONMENT=local for self-signed local collectors.
		tlsCfg.InsecureSkipVerify = true
	}

	if strings.TrimSpace(s.caFile) != "" {
		pool, poolErr := loadCertPool(s.caFile)
		if poolErr != nil {
			return nil, poolErr
		}
		tlsCfg.RootCAs = pool
	} else if s.mtlsEnabled {
		return nil, fmt.Errorf("%w: OTLP TLS CA file is required when mTLS is enabled", ErrTLSConfig)
	}

	certSet := strings.TrimSpace(s.certFile) != ""
	keySet := strings.TrimSpace(s.keyFile) != ""
	if certSet != keySet {
		return nil, fmt.Errorf("%w: OTLP TLS cert and key files must both be set or both empty", ErrTLSConfig)
	}
	if s.mtlsEnabled || certSet {
		cert, certErr := loadKeyPair(s.certFile, s.keyFile)
		if certErr != nil {
			return nil, certErr
		}
		tlsCfg.Certificates = []tls.Certificate{cert}
	}

	return tlsCfg, nil
}

func buildServerTLSConfig(env config.Environment, s tlsSettings) (*tls.Config, error) {
	minVersion, err := parseTLSMinVersion(s.minVersion)
	if err != nil {
		return nil, err
	}
	if env.IsCloud() && minVersion < tls.VersionTLS13 {
		return nil, fmt.Errorf("%w: %w: admin server TLS minimum version must be 1.3 in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env)
	}

	cert, err := loadKeyPair(s.certFile, s.keyFile)
	if err != nil {
		return nil, err
	}

	tlsCfg := &tls.Config{
		MinVersion:   minVersion,
		Certificates: []tls.Certificate{cert},
	}

	if s.mtlsEnabled {
		pool, poolErr := loadCertPool(s.caFile)
		if poolErr != nil {
			return nil, poolErr
		}
		tlsCfg.ClientCAs = pool
		tlsCfg.ClientAuth = tls.RequireAndVerifyClientCert
	}

	return tlsCfg, nil
}
