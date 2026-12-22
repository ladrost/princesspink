// SPDX-License-Identifier: BSD-3-Clause

package grpcutil

import (
	"crypto/tls"
	"errors"
	"fmt"
	"slices"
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

	// RequirePQ enforces Post-Quantum Hybrid TLS 1.3 key exchange
	// (SecP384r1MLKEM1024, X25519MLKEM768, SecP256r1MLKEM768, optional
	// MLKEM1024). Nil defaults to true; setting false fails fast with
	// [ErrInsecureCloudConfig] in dev, staging, and prod (ADR-0024).
	RequirePQ *bool

	// Enabled activates TLS transport encryption (mandatory true in cloud).
	Enabled bool

	// MTLSEnabled requires mutual X.509 peer certificate authentication
	// (mandatory true in cloud).
	MTLSEnabled bool

	// InsecureSkipVerify disables TLS server certificate verification when true
	// (strictly forbidden in dev, staging, and prod).
	InsecureSkipVerify bool

	// AllowPureMLKEM1024 optionally appends pure FIPS 203 [tls.MLKEM1024] to
	// CurvePreferences for internal AKS mTLS links (ADR-0024).
	AllowPureMLKEM1024 bool
}

// TLSConfigFromFileOptions adapts an explicit TLS activation flag and
// [config.TLSFileOptions] (such as from [config.ServerConfig.TLSFileOptions] or
// [config.EncryptionConfig.ApplyTLSPolicy]) into a [TLSConfig] for [NewServer]
// or [NewClient].
func TLSConfigFromFileOptions(enabled bool, opts config.TLSFileOptions) TLSConfig {
	return TLSConfig{
		Enabled:            enabled,
		MTLSEnabled:        opts.MTLSEnabled,
		MinVersion:         opts.MinVersion,
		CertFile:           opts.CertFile,
		KeyFile:            opts.KeyFile,
		CAFile:             opts.CAFile,
		ServerName:         opts.ServerName,
		RequirePQ:          cloneBoolPtr(opts.RequirePQ),
		AllowPureMLKEM1024: opts.AllowPureMLKEM1024,
		InsecureSkipVerify: opts.InsecureSkipVerify,
	}
}

// TLSConfigFromServerConfig adapts TLS and mTLS fields (including post-quantum
// curve policy) from a shared [config.ServerConfig] into a [TLSConfig] for
// [NewServer] or [NewClient].
func TLSConfigFromServerConfig(cfg config.ServerConfig) TLSConfig {
	return TLSConfigFromFileOptions(cfg.TLSEnabled, cfg.TLSFileOptions())
}

// TLSConfigFromServerAndEncryption adapts TLS and mTLS defaults from server
// combined with [config.EncryptionConfig] post-quantum TLS policy into a
// [TLSConfig] for [NewServer] or [NewClient].
func TLSConfigFromServerAndEncryption(server config.ServerConfig, enc config.EncryptionConfig) TLSConfig {
	return TLSConfigFromFileOptions(server.TLSEnabled, enc.ApplyTLSPolicy(server.TLSFileOptions()))
}

func cloneBoolPtr(v *bool) *bool {
	if v == nil {
		return nil
	}
	cp := *v
	return &cp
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
	if c.RequirePQ != nil && !*c.RequirePQ {
		errs = append(errs, fmt.Errorf("%w: %w: gRPC TLS_PQ_REQUIRED must be true in cloud environment %q (ADR-0024)", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env))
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
// cfg, inheriting Go 1.27+ Post-Quantum Hybrid TLS 1.3 CurvePreferences
// ([tls.SecP384r1MLKEM1024], [tls.X25519MLKEM768], [tls.SecP256r1MLKEM768], and
// optional [tls.MLKEM1024]) and ML-DSA-65/ML-DSA-87 certificate support from
// [config.BuildServerTLSConfig]. When env is [config.EnvironmentLocal] and
// cfg.Enabled is false, it returns (nil, nil) to indicate plaintext local
// loopback mode.
//
// In cloud environments (dev, staging, prod), TLS 1.3, post-quantum key
// exchange, and [tls.RequireAndVerifyClientCert] mTLS are mandatory (ADR-0012,
// ADR-0024).
func NewServerTLSConfig(env config.Environment, cfg TLSConfig) (*tls.Config, error) {
	return buildGRPCTLSConfig(env, cfg, config.BuildServerTLSConfig)
}

// NewClientTLSConfig constructs a validated client [*tls.Config] from env and
// cfg, inheriting Go 1.27+ Post-Quantum Hybrid TLS 1.3 CurvePreferences
// ([tls.SecP384r1MLKEM1024], [tls.X25519MLKEM768], [tls.SecP256r1MLKEM768], and
// optional [tls.MLKEM1024]) and ML-DSA-65/ML-DSA-87 certificate support from
// [config.BuildClientTLSConfig]. When env is [config.EnvironmentLocal] and
// cfg.Enabled is false, it returns (nil, nil) to indicate plaintext local
// loopback mode.
//
// In cloud environments (dev, staging, prod), TLS 1.3, post-quantum key
// exchange, verified RootCAs, and a client mTLS certificate pair are mandatory
// (ADR-0012, ADR-0024).
func NewClientTLSConfig(env config.Environment, cfg TLSConfig) (*tls.Config, error) {
	return buildGRPCTLSConfig(env, cfg, config.BuildClientTLSConfig)
}

func buildGRPCTLSConfig(
	env config.Environment,
	cfg TLSConfig,
	build func(config.Environment, config.TLSFileOptions) (*tls.Config, error),
) (*tls.Config, error) {
	if err := cfg.ValidateForEnvironment(env); err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return nil, nil
	}
	tlsCfg, err := build(env, cfg.toFileOptions())
	if err != nil {
		return nil, wrapGRPCTLSError(err)
	}
	applyPostQuantumPolicy(env, tlsCfg, cfg.RequirePQ == nil || *cfg.RequirePQ, cfg.AllowPureMLKEM1024)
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
		RequirePQ:          cloneBoolPtr(c.RequirePQ),
		AllowPureMLKEM1024: c.AllowPureMLKEM1024,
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
	if err := validateCloudCurvePreferences(env, "server", tlsCfg.CurvePreferences); err != nil {
		errs = append(errs, err)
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
	if err := validateCloudCurvePreferences(env, "client", tlsCfg.CurvePreferences); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func isPostQuantumCurve(id tls.CurveID) bool {
	switch id {
	case tls.SecP384r1MLKEM1024, tls.X25519MLKEM768, tls.SecP256r1MLKEM768, tls.MLKEM1024:
		return true
	default:
		return false
	}
}

func defaultPQHybridCurves(includePureMLKEM1024 bool) []tls.CurveID {
	curves := []tls.CurveID{
		tls.SecP384r1MLKEM1024,
		tls.X25519MLKEM768,
		tls.SecP256r1MLKEM768,
	}
	if includePureMLKEM1024 {
		curves = append(curves, tls.MLKEM1024)
	}
	return curves
}

func validateCloudCurvePreferences(env config.Environment, peerRole string, curves []tls.CurveID) error {
	for _, curve := range curves {
		if !isPostQuantumCurve(curve) {
			return fmt.Errorf("%w: %w: non-post-quantum %s gRPC TLS key exchange %s is forbidden in cloud environment %q (ADR-0024)", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, peerRole, curve, env)
		}
	}
	return nil
}

func verifyPQConnection(cs tls.ConnectionState) error {
	if cs.Version < tls.VersionTLS13 {
		return fmt.Errorf("%w: negotiated gRPC TLS version 0x%04x is below required TLS 1.3", ErrTLSConfig, cs.Version)
	}
	if !isPostQuantumCurve(cs.CurveID) {
		return fmt.Errorf("%w: negotiated gRPC TLS key exchange %s is not a post-quantum hybrid or ML-KEM group (ADR-0024)", ErrTLSConfig, cs.CurveID)
	}
	return nil
}

// applyPostQuantumPolicy preserves CurvePreferences and VerifyConnection
// populated by libs/config while guaranteeing identical PQ Hybrid TLS 1.3
// enforcement even when compiled standalone with GOWORK=off.
func applyPostQuantumPolicy(env config.Environment, tlsCfg *tls.Config, requirePQ, allowPureMLKEM1024 bool) {
	if tlsCfg == nil {
		return
	}
	if !requirePQ && !env.IsCloud() {
		curves := defaultPQHybridCurves(allowPureMLKEM1024)
		curves = append(curves, tls.X25519, tls.CurveP384, tls.CurveP256)
		tlsCfg.CurvePreferences = curves
		tlsCfg.VerifyConnection = nil
		return
	}
	if len(tlsCfg.CurvePreferences) == 0 {
		tlsCfg.CurvePreferences = defaultPQHybridCurves(allowPureMLKEM1024)
	} else if allowPureMLKEM1024 && !slices.Contains(tlsCfg.CurvePreferences, tls.MLKEM1024) {
		tlsCfg.CurvePreferences = append(slices.Clone(tlsCfg.CurvePreferences), tls.MLKEM1024)
	}
	if tlsCfg.VerifyConnection == nil {
		tlsCfg.VerifyConnection = verifyPQConnection
	}
}

func hardenCustomCloudTLSConfig(env config.Environment, tlsCfg *tls.Config) {
	if !env.IsCloud() || tlsCfg == nil {
		return
	}
	if len(tlsCfg.CurvePreferences) == 0 {
		tlsCfg.CurvePreferences = defaultPQHybridCurves(false)
	}
	prevVerify := tlsCfg.VerifyConnection
	tlsCfg.VerifyConnection = func(cs tls.ConnectionState) error {
		if err := verifyPQConnection(cs); err != nil {
			return err
		}
		if prevVerify != nil {
			return prevVerify(cs)
		}
		return nil
	}
}
