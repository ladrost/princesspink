// SPDX-License-Identifier: BSD-3-Clause

// Package config implements PrincessPink's 12-Factor, environment-variable-first,
// strongly typed operational configuration loader with native file-mounted
// secret indirection, secret redaction, build metadata, reusable infrastructure
// config blocks, and fail-fast cloud encryption guardrails (ADR-0006, ADR-0012).
//
// # Typed Loading and Paired *_FILE Secret Indirection
//
// Each microservice defines a configuration struct embedding the shared blocks
// it requires and calls [Load] once during startup before opening network
// listeners:
//
//	type AppConfig struct {
//		Service   config.ServiceInfo
//		Server    config.ServerConfig
//		Postgres  config.PostgresConfig
//		Log       config.LogConfig
//		JWTSecret config.Secret `env:"JWT_SIGNING_KEY" required:"true"`
//	}
//
//	cfg, err := config.Load[AppConfig](ctx)
//
// Struct fields declare bindings through explicit struct tags:
//
//   - env:"VAR_NAME" binds a field to an environment variable (use env:"-" to skip).
//   - default:"VALUE" supplies a fallback value when neither VAR_NAME_FILE nor VAR_NAME is set.
//   - required:"true" fails fast with [ErrMissingRequired] when no non-empty value is resolved.
//   - envPrefix:"PREFIX_" prepends a prefix to all nested env tags within a struct field.
//   - envSeparator:"," overrides the element delimiter for []string fields (defaults to ",").
//
// For any field whose env tag does not already end in _FILE, [Load] checks the
// paired <VAR_NAME>_FILE variable first. When set, it reads and trims the
// referenced file—supporting Azure Key Vault Secrets Store CSI volumes on AKS
// and untracked .local/secrets/ files in local Linux development—so credentials
// never have to be passed as plaintext Kubernetes environment variables or CLI
// arguments.
//
// This package never uses Viper, never holds mutable global configuration state,
// and never implicitly loads workspace .env files.
//
// # Secret Redaction and Build Metadata
//
// Wrap sensitive operational values (database passwords, DSNs, JWT signing keys,
// NATS tokens, HMAC peppers, bootstrap passwords, and client certificates) in
// [Secret]. Its [Secret.String], [Secret.GoString], [Secret.MarshalJSON],
// [Secret.MarshalText], and [Secret.LogValue] methods unconditionally emit
// [RedactedValue] ("[REDACTED]"), preventing accidental secret leakage in
// structured logs, JSON dumps, or panic output. Callers retrieve the raw value
// strictly at the point of use via [Secret.Expose].
//
// [BuildInfo] standardizes the link-time Version, Commit, and BuildDate
// metadata injected by root Makefile -ldflags (ADR-0008) for uniform propagation
// into libs/logging, libs/telemetry, /healthz probes, and gRPC service_version
// metadata.
//
// [ParseTLSMinVersion], [LoadCertPool], [LoadKeyPair],
// [IsPostQuantumCurve], [PostQuantumHybridCurvePreferences],
// [PostQuantumCurvePreferences], [BuildServerTLSConfig], and
// [BuildClientTLSConfig] provide shared PEM certificate-bundle, classical and
// FIPS 204 ML-DSA-65/ML-DSA-87 key-pair, and Post-Quantum Hybrid TLS 1.3
// [*crypto/tls.Config] builders (prioritizing SecP384r1MLKEM1024,
// X25519MLKEM768, SecP256r1MLKEM768, and optional MLKEM1024) reused across
// libs/telemetry, libs/proto/grpcutil, and microservices; ephemeral classical
// and ML-DSA mTLS test fixtures live in sibling package configtest.
//
// # Reusable Shared Blocks and Cloud Fail-Fast Guardrails
//
// This package exports twelve reusable operational configuration blocks:
// [ServiceInfo], [ServerConfig], [GRPCClientTLSConfig], [WebSocketConfig],
// [PostgresConfig], [EncryptionConfig], [NATSConfig], [TelemetryConfig],
// [LogConfig], [SQLiteConfig], [EcoModeConfig], and [SysAdminAzureConfig].
//
// In all cloud environments ([EnvironmentDev], [EnvironmentStaging], and
// [EnvironmentProd]), [Load] and [ValidateCloudTLS] enforce fail-fast startup
// validation (ADR-0001, ADR-0012, ADR-0016, ADR-0022, ADR-0024), rejecting:
//
//   - disabled TLS 1.3, disabled mTLS, TLS_PQ_REQUIRED=false, classical-only
//     key exchange, or TLSInsecureSkipVerify=true on HTTP/gRPC/NATS/OTLP/WebSockets
//     (including outbound [GRPCClientTLSConfig] overrides);
//   - missing, weak, or non-file-mounted per-context encryption keys or
//     invalid AEAD ciphers on [EncryptionConfig];
//   - plaintext ws:// endpoints, plaintext http:// origins, or wildcard * AllowedOrigins on [WebSocketConfig];
//   - PostgreSQL sslmode != verify-full (in DB_SSLMODE or inside DB_DSN),
//     removed PostgreSQL 18 io_workers, or forbidden io_uring I/O mode (ADR-0001);
//   - insecure OTLP export (OTEL_EXPORTER_OTLP_INSECURE=true or http:// / grpc:// endpoints) or unencrypted /metrics;
//   - local_mock / local_docker providers, plaintext static client secrets, or disabled REQUIRE_ADMIN_MFA on [SysAdminAzureConfig];
//   - non-JSON log format in cloud environments (ADR-0003).
//
// # Operational vs. Scientific Parameter Boundary
//
// Package config is strictly reserved for operational and deployment settings
// (ports, timeouts, pool bounds, endpoints, and secret mounts). Biological,
// genetic, actuarial, and clinical simulation constants must never be stored in
// environment variables; they live in versioned read-only SQLite reference
// datasets or versioned GROUP.simulation_config JSONB payloads so simulation
// runs remain scientifically reproducible and auditable (docs/Concept.md §4.4).
//
// See [ADR-0001], [ADR-0006], [ADR-0012], [ADR-0014], [ADR-0016], [ADR-0018],
// [ADR-0022], and [ADR-0024] for full specifications.
//
// [ADR-0001]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0001-minimum-postgresql-version.md
// [ADR-0006]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0006-shared-configuration-library.md
// [ADR-0012]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md
// [ADR-0014]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md
// [ADR-0016]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0016-technical-system-administration.md
// [ADR-0018]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md
// [ADR-0022]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md
// [ADR-0024]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md
package config
