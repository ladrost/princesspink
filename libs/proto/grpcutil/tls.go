// SPDX-License-Identifier: BSD-3-Clause

package grpcutil

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/ladrost/princesspink/libs/config"
)

const (
	tlsVersion12 = "1.2"
	tlsVersion13 = "1.3"
)

// TLSConfig configures TLS 1.3 and mutual TLS (mTLS) transport credentials for
// PrincessPink gRPC servers and clients (ADR-0005, ADR-0012).
//
// In cloud deployment environments ([config.EnvironmentDev],
// [config.EnvironmentStaging], and [config.EnvironmentProd]), Enabled and
// MTLSEnabled must both be true, MinVersion must be "1.3" (or empty, which
// defaults to "1.3"), InsecureSkipVerify must be false, and CertFile, KeyFile,
// and CAFile must all reference valid PEM files. Plaintext mode (Enabled ==
// false) is permitted strictly in [config.EnvironmentLocal].
type TLSConfig struct {
	// Enabled activates TLS transport encryption (mandatory true in cloud).
	Enabled bool

	// MTLSEnabled requires mutual X.509 peer certificate authentication
	// (mandatory true in cloud).
	MTLSEnabled bool

	// MinVersion sets the minimum TLS protocol version ("1.2" or "1.3"; empty
	// defaults to "1.3"; mandatory "1.3" in cloud).
	MinVersion string

	// CertFile is the path to the PEM-encoded X.509 certificate for this peer.
	CertFile string

	// KeyFile is the path to the PEM-encoded private key matching CertFile.
	KeyFile string

	// CAFile is the path to the PEM-encoded CA bundle used to verify the remote
	// peer certificate.
	CAFile string

	// ServerName optionally overrides the expected TLS server name on client
	// connections for SNI and certificate hostname verification.
	ServerName string

	// InsecureSkipVerify disables TLS server certificate verification when true
	// (strictly forbidden in dev, staging, and prod).
	InsecureSkipVerify bool
}

// TLSConfigFromServerConfig adapts TLS and mTLS fields from a shared
// [config.ServerConfig] into a [TLSConfig] for [NewServer] or [NewClient].
func TLSConfigFromServerConfig(cfg config.ServerConfig) TLSConfig {
	return TLSConfig{
		Enabled:            cfg.TLSEnabled,
		MTLSEnabled:        cfg.MTLSEnabled,
		MinVersion:         cfg.TLSMinVersion,
		CertFile:           cfg.TLSCertFile,
		KeyFile:            cfg.TLSKeyFile,
		CAFile:             cfg.TLSCAFile,
		InsecureSkipVerify: cfg.TLSInsecureSkipVerify,
	}
}

// Validate checks environment-independent [TLSConfig] syntax and option
// consistency.
func (c TLSConfig) Validate() error {
	var errs []error
	if _, err := parseTLSMinVersion(c.MinVersion); err != nil {
		errs = append(errs, err)
	}
	certSet := strings.TrimSpace(c.CertFile) != ""
	keySet := strings.TrimSpace(c.KeyFile) != ""
	if certSet != keySet {
		errs = append(errs, fmt.Errorf("%w: TLS CertFile and KeyFile must both be set or both empty", ErrInvalidConfig))
	}
	if c.MTLSEnabled {
		if !c.Enabled {
			errs = append(errs, fmt.Errorf("%w: TLS Enabled must be true when MTLSEnabled is true", ErrInvalidConfig))
		}
		if !certSet || !keySet || strings.TrimSpace(c.CAFile) == "" {
			errs = append(errs, fmt.Errorf("%w: TLS CertFile, KeyFile, and CAFile are required when MTLSEnabled is true", ErrInvalidConfig))
		}
	}
	return errors.Join(errs...)
}

// ValidateForEnvironment enforces ADR-0012 mandatory cloud TLS 1.3 and mTLS
// invariants for env. It rejects unknown environments with [ErrInvalidConfig]
// and insecure cloud settings with [ErrInsecureCloudConfig] (wrapping
// [config.ErrInsecureCloudConfig]).
func (c TLSConfig) ValidateForEnvironment(env config.Environment) error {
	if !env.IsValid() {
		return fmt.Errorf("%w: ENVIRONMENT %q must be one of local, dev, staging, prod", ErrInvalidConfig, string(env))
	}

	var errs []error
	if err := c.Validate(); err != nil {
		errs = append(errs, err)
	}
	if !env.IsCloud() {
		return errors.Join(errs...)
	}

	if !c.Enabled {
		errs = append(errs, fmt.Errorf("%w: %w: gRPC TLS must be enabled in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env))
	}
	if !c.MTLSEnabled {
		errs = append(errs, fmt.Errorf("%w: %w: gRPC mTLS must be enabled in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env))
	}
	if trimmed := strings.TrimSpace(c.MinVersion); trimmed != "" && trimmed != tlsVersion13 {
		errs = append(errs, fmt.Errorf("%w: %w: gRPC TLS minimum version must be 1.3 in cloud environment %q (got %q)", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env, c.MinVersion))
	}
	if c.InsecureSkipVerify {
		errs = append(errs, fmt.Errorf("%w: %w: gRPC TLS InsecureSkipVerify is forbidden in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.CertFile) == "" {
		errs = append(errs, fmt.Errorf("%w: %w: gRPC TLS CertFile is required in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.KeyFile) == "" {
		errs = append(errs, fmt.Errorf("%w: %w: gRPC TLS KeyFile is required in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.CAFile) == "" {
		errs = append(errs, fmt.Errorf("%w: %w: gRPC TLS CAFile is required in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env))
	}

	return errors.Join(errs...)
}

// ValidateTransportCredentials verifies that creds satisfies the transport
// encryption requirements for env (ADR-0005, ADR-0012).
//
// In cloud environments (dev, staging, prod), nil credentials,
// insecure.NewCredentials(), and any credential whose [credentials.ProtocolInfo]
// SecurityProtocol is not "tls" are rejected fail-fast with
// [ErrInsecureCloudConfig] (wrapping [config.ErrInsecureCloudConfig]).
func ValidateTransportCredentials(env config.Environment, creds credentials.TransportCredentials) error {
	if !env.IsValid() {
		return fmt.Errorf("%w: ENVIRONMENT %q must be one of local, dev, staging, prod", ErrInvalidConfig, string(env))
	}
	if creds == nil {
		if env.IsCloud() {
			return fmt.Errorf("%w: %w: transport credentials are required in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env)
		}
		return fmt.Errorf("%w: transport credentials must not be nil", ErrInvalidConfig)
	}
	if !env.IsCloud() {
		return nil
	}

	proto := strings.TrimSpace(creds.Info().SecurityProtocol)
	if !strings.EqualFold(proto, "tls") {
		return fmt.Errorf(
			"%w: %w: transport credentials security protocol %q is forbidden in cloud environment %q (TLS 1.3 mTLS required)",
			ErrInsecureCloudConfig,
			config.ErrInsecureCloudConfig,
			proto,
			env,
		)
	}
	return nil
}

// NewServerTLSConfig constructs a validated server [*tls.Config] from env and
// cfg. When env is [config.EnvironmentLocal] and cfg.Enabled is false, it
// returns (nil, nil) to indicate plaintext local loopback mode.
//
// In cloud environments (dev, staging, prod), TLS 1.3 and
// [tls.RequireAndVerifyClientCert] mTLS are mandatory.
func NewServerTLSConfig(env config.Environment, cfg TLSConfig) (*tls.Config, error) {
	if err := cfg.ValidateForEnvironment(env); err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return nil, nil
	}

	minVersion, err := parseTLSMinVersion(cfg.MinVersion)
	if err != nil {
		return nil, err
	}
	if env.IsCloud() && minVersion < tls.VersionTLS13 {
		return nil, fmt.Errorf("%w: %w: gRPC server TLS minimum version must be 1.3 in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env)
	}

	cert, err := loadKeyPair(cfg.CertFile, cfg.KeyFile)
	if err != nil {
		return nil, err
	}

	tlsCfg := &tls.Config{
		MinVersion:   minVersion,
		Certificates: []tls.Certificate{cert},
	}

	if cfg.MTLSEnabled {
		pool, poolErr := loadCertPool(cfg.CAFile)
		if poolErr != nil {
			return nil, poolErr
		}
		tlsCfg.ClientCAs = pool
		tlsCfg.ClientAuth = tls.RequireAndVerifyClientCert
	}

	return tlsCfg, nil
}

// NewClientTLSConfig constructs a validated client [*tls.Config] from env and
// cfg. When env is [config.EnvironmentLocal] and cfg.Enabled is false, it
// returns (nil, nil) to indicate plaintext local loopback mode.
//
// In cloud environments (dev, staging, prod), TLS 1.3, verified RootCAs, and a
// client mTLS certificate pair are mandatory.
func NewClientTLSConfig(env config.Environment, cfg TLSConfig) (*tls.Config, error) {
	if err := cfg.ValidateForEnvironment(env); err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return nil, nil
	}

	minVersion, err := parseTLSMinVersion(cfg.MinVersion)
	if err != nil {
		return nil, err
	}
	if env.IsCloud() && minVersion < tls.VersionTLS13 {
		return nil, fmt.Errorf("%w: %w: gRPC client TLS minimum version must be 1.3 in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env)
	}

	tlsCfg := &tls.Config{
		MinVersion: minVersion,
		ServerName: strings.TrimSpace(cfg.ServerName),
	}

	if cfg.InsecureSkipVerify {
		if env.IsCloud() {
			return nil, fmt.Errorf("%w: %w: gRPC client TLS InsecureSkipVerify is forbidden in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env)
		}
		// Permitted strictly in ENVIRONMENT=local for self-signed local dev endpoints.
		tlsCfg.InsecureSkipVerify = true
	}

	if strings.TrimSpace(cfg.CAFile) != "" {
		pool, poolErr := loadCertPool(cfg.CAFile)
		if poolErr != nil {
			return nil, poolErr
		}
		tlsCfg.RootCAs = pool
	} else if cfg.MTLSEnabled {
		return nil, fmt.Errorf("%w: gRPC client TLS CAFile is required when MTLSEnabled is true", ErrTLSConfig)
	}

	if cfg.MTLSEnabled || strings.TrimSpace(cfg.CertFile) != "" {
		cert, certErr := loadKeyPair(cfg.CertFile, cfg.KeyFile)
		if certErr != nil {
			return nil, certErr
		}
		tlsCfg.Certificates = []tls.Certificate{cert}
	}

	return tlsCfg, nil
}

// NewServerCredentials builds validated gRPC server
// [credentials.TransportCredentials] for env and cfg. In
// [config.EnvironmentLocal] with cfg.Enabled == false, it returns
// insecure.NewCredentials(); in cloud environments, TLS 1.3 mTLS credentials
// are mandatory.
func NewServerCredentials(env config.Environment, cfg TLSConfig) (credentials.TransportCredentials, error) {
	tlsCfg, err := NewServerTLSConfig(env, cfg)
	if err != nil {
		return nil, err
	}
	if tlsCfg == nil {
		return insecure.NewCredentials(), nil
	}
	return credentials.NewTLS(tlsCfg), nil
}

// NewClientCredentials builds validated gRPC client
// [credentials.TransportCredentials] for env and cfg. In
// [config.EnvironmentLocal] with cfg.Enabled == false, it returns
// insecure.NewCredentials(); in cloud environments, TLS 1.3 mTLS credentials
// are mandatory.
func NewClientCredentials(env config.Environment, cfg TLSConfig) (credentials.TransportCredentials, error) {
	tlsCfg, err := NewClientTLSConfig(env, cfg)
	if err != nil {
		return nil, err
	}
	if tlsCfg == nil {
		return insecure.NewCredentials(), nil
	}
	return credentials.NewTLS(tlsCfg), nil
}

func validateCustomServerTLSConfig(env config.Environment, tlsCfg *tls.Config) error {
	if tlsCfg == nil {
		return fmt.Errorf("%w: custom server TLS config must not be nil", ErrInvalidConfig)
	}
	if !env.IsCloud() {
		return nil
	}
	var errs []error
	if tlsCfg.MinVersion < tls.VersionTLS13 {
		errs = append(errs, fmt.Errorf("%w: %w: custom gRPC server TLS MinVersion must be TLS 1.3 in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env))
	}
	if tlsCfg.ClientAuth != tls.RequireAndVerifyClientCert {
		errs = append(errs, fmt.Errorf("%w: %w: custom gRPC server TLS ClientAuth must be RequireAndVerifyClientCert in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env))
	}
	if tlsCfg.ClientCAs == nil {
		errs = append(errs, fmt.Errorf("%w: %w: custom gRPC server TLS ClientCAs must not be nil in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env))
	}
	if len(tlsCfg.Certificates) == 0 && tlsCfg.GetCertificate == nil && tlsCfg.GetConfigForClient == nil {
		errs = append(errs, fmt.Errorf("%w: %w: custom gRPC server TLS must configure server certificates in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env))
	}
	if tlsCfg.InsecureSkipVerify {
		errs = append(errs, fmt.Errorf("%w: %w: custom gRPC server TLS InsecureSkipVerify is forbidden in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env))
	}
	return errors.Join(errs...)
}

func validateCustomClientTLSConfig(env config.Environment, tlsCfg *tls.Config) error {
	if tlsCfg == nil {
		return fmt.Errorf("%w: custom client TLS config must not be nil", ErrInvalidConfig)
	}
	if !env.IsCloud() {
		return nil
	}
	var errs []error
	if tlsCfg.MinVersion < tls.VersionTLS13 {
		errs = append(errs, fmt.Errorf("%w: %w: custom gRPC client TLS MinVersion must be TLS 1.3 in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env))
	}
	if tlsCfg.InsecureSkipVerify {
		errs = append(errs, fmt.Errorf("%w: %w: custom gRPC client TLS InsecureSkipVerify is forbidden in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env))
	}
	if tlsCfg.RootCAs == nil {
		errs = append(errs, fmt.Errorf("%w: %w: custom gRPC client TLS RootCAs must not be nil in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env))
	}
	if len(tlsCfg.Certificates) == 0 && tlsCfg.GetClientCertificate == nil {
		errs = append(errs, fmt.Errorf("%w: %w: custom gRPC client TLS must configure mTLS client certificates in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env))
	}
	return errors.Join(errs...)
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
