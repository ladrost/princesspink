// SPDX-License-Identifier: BSD-3-Clause

package config

import "errors"

var (
	// ErrInvalidTarget indicates that the generic type parameter passed to [Load]
	// or value passed to [ValidateCloudTLS] is not a supported struct type.
	ErrInvalidTarget = errors.New("invalid config target")

	// ErrMissingRequired indicates that a configuration field marked
	// required:"true" resolved to an empty value after checking paired *_FILE,
	// environment variable, and default bindings.
	ErrMissingRequired = errors.New("missing required config value")

	// ErrInvalidValue indicates that a configuration value failed type parsing,
	// enum validation, URL syntax validation, or numeric/duration range checks.
	ErrInvalidValue = errors.New("invalid config value")

	// ErrSecretFile indicates that a paired *_FILE secret path could not be
	// validated or read (for example, missing file, directory path, empty content
	// after trimming, NUL byte in path, or exceeding the configured size limit).
	ErrSecretFile = errors.New("invalid secret file")

	// ErrInsecureCloudConfig indicates that a configuration violates mandatory
	// cloud encryption, post-quantum TLS 1.3/mTLS, key-file mounting, origin,
	// or authentication guardrails in dev, staging, or prod (ADR-0006,
	// ADR-0012, ADR-0016, ADR-0022, ADR-0024).
	ErrInsecureCloudConfig = errors.New("insecure cloud configuration")

	// ErrUnsupportedPostgresIOMethod indicates that PostgreSQL io_uring was
	// configured, which is unsupported on Azure Database for PostgreSQL Flexible
	// Server (ADR-0001, ADR-0006).
	ErrUnsupportedPostgresIOMethod = errors.New("unsupported postgresql io_method")

	// ErrUnsupportedPostgresParameter indicates that a removed or unsupported
	// PostgreSQL runtime parameter (such as PostgreSQL 18's removed io_workers
	// parameter) was configured (ADR-0001, ADR-0006).
	ErrUnsupportedPostgresParameter = errors.New("unsupported postgresql parameter")

	// ErrTLSConfig indicates invalid, incomplete, or unreadable PEM certificate,
	// private key, CA bundle, post-quantum key exchange, or ML-DSA certificate
	// configuration (ADR-0012, ADR-0024).
	ErrTLSConfig = errors.New("invalid TLS configuration")
)
