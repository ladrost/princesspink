# Changelog — `libs/proto`

All notable changes to **`libs/proto`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this shared library adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and immutable annotated Go submodule tags (`libs/proto/v<MAJOR.MINOR.PATCH>` created after merge via `make tag MODULE=libs/proto` — never deleted or force-moved once published to `sum.golang.org`).

## [Unreleased]

<!-- Move entries into a dated release section when bumping libs/proto/VERSION. -->
## [0.1.4] - 2026-12-13

### Changed

- bumped google.golang.org/grpc to v1.85.1

## [0.1.3] - 2026-12-12

### Changed

- Added standardized README.md and CHANGELOG.md

## [0.1.2] - 2026-12-12

### Changed

- Updated internal `libs/logging` and `libs/telemetry` dependencies to `v0.1.2` and OpenTelemetry dependencies to `v1.48.0` / `v0.73.0`.

## [0.1.1] - 2026-12-11

### Changed

- Hardened `grpcutil/client.go`, `grpcutil/server.go`, `grpcutil/tls.go`, and `grpcutil_test.go` for JetBrains Qodana Go static-analysis compliance (`#153`) and updated internal `libs/*` pins to `v0.1.1`.

## [0.1.0] - 2026-12-09

### Added

- Initial Phase 1 release of `github.com/ladrost/princesspink/libs/proto` (`libs/proto/v0.1.0`; `P1-06`/`#107`, `P1-21`/`#132`, `P1-22`/`#144`, `P1-25`, `ADR-0005`).
- Promoted `buf`-governed Protobuf schemas (`princesspink.common.v1` and `princesspink.useradmin.v1` including `AuthService`, `UserService`, `GdprService`, `RoleGovernanceService`, `EcoPolicyService`, `GroupService`, `AuthorizationService`, and strictly non-PII `USERS_GOVERNANCE` events) with committed Go stubs under `gen/go/`.
- Shared `grpcutil` server/client factories enforcing cloud Post-Quantum Hybrid mTLS (`TLS 1.3`, rejecting `insecure.NewCredentials()` and classical-only curve overrides), `otelgrpc` / `grpclog` interceptors, correlation/version metadata propagation, panic recovery, default client call deadlines, `grpc.health.v1.Health` drain hooks, `local`/`dev`-only reflection, and compulsory `ADR-0014` docs with runnable `Example*` tests.

[Unreleased]: https://github.com/ladrost/princesspink/compare/libs/proto/v0.1.4...HEAD
[0.1.4]: https://github.com/ladrost/princesspink/compare/libs/proto/v0.1.3...libs/proto/v0.1.4
[0.1.3]: https://github.com/ladrost/princesspink/compare/libs/proto/v0.1.2...libs/proto/v0.1.3
[0.1.2]: https://github.com/ladrost/princesspink/compare/libs/proto/v0.1.1...libs/proto/v0.1.2
[0.1.1]: https://github.com/ladrost/princesspink/compare/libs/proto/v0.1.0...libs/proto/v0.1.1
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/libs/proto/v0.1.0
