// SPDX-License-Identifier: BSD-3-Clause

package config

import (
	"cmp"
	"errors"
	"fmt"
	"strings"
)

// GRPCClientTLSConfig configures optional outbound gRPC client TLS and mTLS
// overrides (GRPC_CLIENT_TLS_* and GRPC_CLIENT_MTLS_ENABLED) layered atop a
// microservice's [ServerConfig] mTLS paths and [EncryptionConfig]
// post-quantum policy (ADR-0005, ADR-0006, ADR-0012, ADR-0024).
//
// Microservices embed or nest GRPCClientTLSConfig inside their upstream-client
// configuration block so outbound TLS overrides share uniform validation across
// all services without duplicating env tags or cloud guardrails.
type GRPCClientTLSConfig struct {
	// TLSMinVersion optionally overrides the minimum TLS protocol version
	// ("1.2" or "1.3"; empty inherits ServerConfig.TLSMinVersion; mandatory
	// "1.3" in cloud).
	TLSMinVersion string `env:"GRPC_CLIENT_TLS_MIN_VERSION"`

	// TLSCertFile optionally overrides the PEM client certificate path for
	// outbound gRPC mTLS.
	TLSCertFile string `env:"GRPC_CLIENT_TLS_CERT_FILE"`

	// TLSKeyFile optionally overrides the PEM client private key path matching
	// TLSCertFile.
	TLSKeyFile string `env:"GRPC_CLIENT_TLS_KEY_FILE"`

	// TLSCAFile optionally overrides the PEM CA bundle verifying upstream gRPC
	// servers.
	TLSCAFile string `env:"GRPC_CLIENT_TLS_CA_FILE"`

	// TLSServerName optionally overrides expected TLS SNI hostname
	// verification on upstream connections.
	TLSServerName string `env:"GRPC_CLIENT_TLS_SERVER_NAME"`

	// TLSEnabled optionally overrides TLS enablement on outbound gRPC dials
	// (nil inherits ServerConfig.TLSEnabled; mandatory true in cloud).
	TLSEnabled *bool `env:"GRPC_CLIENT_TLS_ENABLED"`

	// MTLSEnabled optionally overrides mutual TLS client certificate
	// authentication on outbound gRPC dials (nil inherits
	// ServerConfig.MTLSEnabled; mandatory true in cloud).
	MTLSEnabled *bool `env:"GRPC_CLIENT_MTLS_ENABLED"`
}

// Validate checks string hygiene (rejecting NUL bytes), optional minimum TLS
// version syntax ("1.2" or "1.3"), client certificate/key pairing, and
// TLS/mTLS flag consistency.
func (c GRPCClientTLSConfig) Validate() error {
	var errs []error
	for _, field := range []struct {
		name string
		val  string
	}{
		{name: "GRPC_CLIENT_TLS_MIN_VERSION", val: c.TLSMinVersion},
		{name: "GRPC_CLIENT_TLS_CERT_FILE", val: c.TLSCertFile},
		{name: "GRPC_CLIENT_TLS_KEY_FILE", val: c.TLSKeyFile},
		{name: "GRPC_CLIENT_TLS_CA_FILE", val: c.TLSCAFile},
		{name: "GRPC_CLIENT_TLS_SERVER_NAME", val: c.TLSServerName},
	} {
		if strings.ContainsRune(field.val, 0) {
			errs = append(errs, fmt.Errorf("%w: %s must not contain NUL bytes", ErrInvalidValue, field.name))
		}
	}
	if strings.TrimSpace(c.TLSMinVersion) != "" {
		if err := validateTLSVersionSyntax("GRPC_CLIENT_TLS_MIN_VERSION", c.TLSMinVersion); err != nil {
			errs = append(errs, err)
		}
	}
	certSet := strings.TrimSpace(c.TLSCertFile) != ""
	keySet := strings.TrimSpace(c.TLSKeyFile) != ""
	if certSet != keySet {
		errs = append(errs, fmt.Errorf("%w: GRPC_CLIENT_TLS_CERT_FILE and GRPC_CLIENT_TLS_KEY_FILE must both be set when enabling mTLS client certs", ErrInvalidValue))
	}
	if c.TLSEnabled != nil && !*c.TLSEnabled && c.MTLSEnabled != nil && *c.MTLSEnabled {
		errs = append(errs, fmt.Errorf("%w: GRPC_CLIENT_TLS_ENABLED must be true when GRPC_CLIENT_MTLS_ENABLED=true", ErrInvalidValue))
	}
	return errors.Join(errs...)
}

// ValidateForEnvironment enforces mandatory cloud TLS 1.3 and mTLS
// requirements on outbound gRPC client overrides across dev, staging, and prod
// (ADR-0012, ADR-0024).
func (c GRPCClientTLSConfig) ValidateForEnvironment(env Environment) error {
	if !env.IsCloud() {
		return nil
	}
	var errs []error
	if c.TLSEnabled != nil && !*c.TLSEnabled {
		errs = append(errs, fmt.Errorf("%w: GRPC_CLIENT_TLS_ENABLED cannot be false in cloud environment %q (ADR-0012)", ErrInsecureCloudConfig, env))
	}
	if c.MTLSEnabled != nil && !*c.MTLSEnabled {
		errs = append(errs, fmt.Errorf("%w: GRPC_CLIENT_MTLS_ENABLED cannot be false in cloud environment %q (ADR-0012)", ErrInsecureCloudConfig, env))
	}
	if minVer := strings.TrimSpace(c.TLSMinVersion); minVer != "" && minVer != tlsVersion13 {
		errs = append(errs, fmt.Errorf("%w: GRPC_CLIENT_TLS_MIN_VERSION must be %q in cloud environment %q (got %q)", ErrInsecureCloudConfig, tlsVersion13, env, c.TLSMinVersion))
	}
	return errors.Join(errs...)
}

// ApplyTo layers explicit outbound overrides from c onto baseEnabled and
// base, returning the effective TLS activation flag and [TLSFileOptions].
// Empty or whitespace-only string overrides preserve the corresponding values
// in base.
func (c GRPCClientTLSConfig) ApplyTo(baseEnabled bool, base TLSFileOptions) (bool, TLSFileOptions) {
	effective := base
	if base.RequirePQ != nil {
		req := *base.RequirePQ
		effective.RequirePQ = &req
	}

	enabled := baseEnabled
	if c.TLSEnabled != nil {
		enabled = *c.TLSEnabled
	}
	if c.MTLSEnabled != nil {
		effective.MTLSEnabled = *c.MTLSEnabled
	}
	effective.MinVersion = cmp.Or(strings.TrimSpace(c.TLSMinVersion), effective.MinVersion)
	effective.CertFile = cmp.Or(strings.TrimSpace(c.TLSCertFile), effective.CertFile)
	effective.KeyFile = cmp.Or(strings.TrimSpace(c.TLSKeyFile), effective.KeyFile)
	effective.CAFile = cmp.Or(strings.TrimSpace(c.TLSCAFile), effective.CAFile)
	effective.ServerName = cmp.Or(strings.TrimSpace(c.TLSServerName), effective.ServerName)
	return enabled, effective
}

// ResolveForServer layers any explicit client overrides from c atop server's
// TLS and mTLS defaults, suitable for stateless services without
// [EncryptionConfig].
func (c GRPCClientTLSConfig) ResolveForServer(server ServerConfig) (bool, TLSFileOptions) {
	return c.ApplyTo(server.TLSEnabled, server.TLSFileOptions())
}

// ResolveWithEncryption layers enc's post-quantum TLS policy and any explicit
// client overrides from c atop server's TLS and mTLS defaults, suitable for
// stateful services embedding [EncryptionConfig].
func (c GRPCClientTLSConfig) ResolveWithEncryption(server ServerConfig, enc EncryptionConfig) (bool, TLSFileOptions) {
	return c.ApplyTo(server.TLSEnabled, enc.ApplyTLSPolicy(server.TLSFileOptions()))
}
