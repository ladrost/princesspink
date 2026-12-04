// SPDX-License-Identifier: BSD-3-Clause

package grpcutil

import (
	"crypto/tls"
	"errors"
	"fmt"
	"strings"

	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/ladrost/princesspink/libs/config"
)

const tlsVersion13 = "1.3"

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
	if _, err := config.ParseTLSMinVersion(c.MinVersion); err != nil {
		errs = append(errs, fmt.Errorf("%w: %w", ErrInvalidConfig, err))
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
	tlsCfg, err := config.BuildServerTLSConfig(env, cfg.toFileOptions())
	if err != nil {
		return nil, wrapGRPCTLSError(err)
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
	tlsCfg, err := config.BuildClientTLSConfig(env, cfg.toFileOptions())
	if err != nil {
		return nil, wrapGRPCTLSError(err)
	}
	return tlsCfg, nil
}

func (c TLSConfig) toFileOptions() config.TLSFileOptions {
	return config.TLSFileOptions{
		MTLSEnabled:        c.MTLSEnabled,
		MinVersion:         c.MinVersion,
		CertFile:           c.CertFile,
		KeyFile:            c.KeyFile,
		CAFile:             c.CAFile,
		ServerName:         c.ServerName,
		InsecureSkipVerify: c.InsecureSkipVerify,
	}
}

func wrapGRPCTLSError(err error) error {
	if errors.Is(err, config.ErrInsecureCloudConfig) {
		return fmt.Errorf("%w: %w", ErrInsecureCloudConfig, err)
	}
	if errors.Is(err, config.ErrInvalidValue) {
		return fmt.Errorf("%w: %w", ErrInvalidConfig, err)
	}
	return fmt.Errorf("%w: %w", ErrTLSConfig, err)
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
