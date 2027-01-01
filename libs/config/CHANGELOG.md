# Changelog — `libs/config`

All notable changes to **`libs/config`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this shared library adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and immutable annotated Go submodule tags (`libs/config/v<MAJOR.MINOR.PATCH>` created after merge via `make tag MODULE=libs/config` — never deleted or force-moved once published to `sum.golang.org`).

## [Unreleased]

<!-- Move entries into a dated release section when bumping libs/config/VERSION. -->

### Changed
- Updated LICENSE
- Adjusted version in README.md 

## [0.1.4] - 2026-12-22

### Added

- Added shared `GRPCClientTLSConfig` (`GRPC_CLIENT_TLS_ENABLED`, `GRPC_CLIENT_MTLS_ENABLED`, `GRPC_CLIENT_TLS_MIN_VERSION`, `GRPC_CLIENT_TLS_CERT_FILE`, `GRPC_CLIENT_TLS_KEY_FILE`, `GRPC_CLIENT_TLS_CA_FILE`, `GRPC_CLIENT_TLS_SERVER_NAME`) with uniform NUL-byte, TLS minimum-version syntax, cert/key pairing, and cloud TLS 1.3/mTLS fail-fast validation (`Validate`, `ValidateForEnvironment`) plus `ApplyTo`, `ResolveForServer`, and `ResolveWithEncryption` helpers and runnable `ExampleGRPCClientTLSConfig` (`ADR-0005`, `ADR-0006`, `ADR-0012`, `ADR-0024`), eliminating outbound gRPC client TLS validation drift across microservices.

## [0.1.3] - 2026-12-21

### Fixed
- Fixed an gosec issue in tls.go

## [0.1.2] - 2026-12-12

### Changed

- Added standardized README.md and CHANGELOG.md

## [0.1.1] - 2026-12-11

### Changed

- Optimized Go struct field alignment across `blocks.go`, `tls.go`, and `transport.go` to satisfy JetBrains Qodana `GoStructLayout` static-analysis checks with zero behavioral changes (`#153`).

## [0.1.0] - 2026-12-09

### Added

- Initial Phase 1 release of `github.com/ladrost/princesspink/libs/config` (`libs/config/v0.1.0`; `P1-03`/`#104`, `P1-21`/`#132`, `P1-25`).
- Zero-dependency 12-Factor typed loader (`Load[T]`, `LoadWithOptions[T]`) with paired `*_FILE` secret/KEK indirection, `Secret` redaction (`[REDACTED]`), link-time `BuildInfo`, and eleven shared operational blocks (`ServiceInfo`, `ServerConfig`, `WebSocketConfig`, `PostgresConfig`, `EncryptionConfig`, `NATSConfig`, `TelemetryConfig`, `LogConfig`, `SQLiteConfig`, `EcoModeConfig`, `SysAdminAzureConfig`).
- Fail-fast cloud environment guardrails (`dev`, `staging`, `prod`) enforcing Post-Quantum Hybrid TLS 1.3 / mTLS (`TLS_PQ_REQUIRED=true`, `BuildServerTLSConfig`, `BuildClientTLSConfig`), per-context `EncryptionConfig` key hygiene (`ADR-0024`), PostgreSQL 19+ `verify-full` and `io_method=worker` rejecting removed `io_workers` and forbidden `io_uring` (`ADR-0001`), `ADR-0022` `WebSocketConfig` origin/scheme rules, and `SysAdminAzureConfig` identity rules (`ADR-0016`), plus sibling `configtest` classical and FIPS 204 `ML-DSA` mTLS PKI test fixtures and compulsory `ADR-0014` documentation with runnable `Example*` tests.

[Unreleased]: https://github.com/ladrost/princesspink/compare/libs/config/v0.1.4...HEAD
[0.1.4]: https://github.com/ladrost/princesspink/compare/libs/config/v0.1.3...libs/config/v0.1.4
[0.1.3]: https://github.com/ladrost/princesspink/compare/libs/config/v0.1.2...libs/config/v0.1.3
[0.1.2]: https://github.com/ladrost/princesspink/compare/libs/config/v0.1.1...libs/config/v0.1.2
[0.1.1]: https://github.com/ladrost/princesspink/compare/libs/config/v0.1.0...libs/config/v0.1.1
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/libs/config/v0.1.0
