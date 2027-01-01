# Changelog — `libs/telemetry`

All notable changes to **`libs/telemetry`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this shared library adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and immutable annotated Go submodule tags (`libs/telemetry/v<MAJOR.MINOR.PATCH>` created after merge via `make tag MODULE=libs/telemetry` — never deleted or force-moved once published to `sum.golang.org`).

## [Unreleased]

<!-- Move entries into a dated release section when bumping libs/telemetry/VERSION. -->

### Changed
- Updated LICENSE

## [0.1.8] - 2026-12-31

### Security

- Upgraded `github.com/gin-gonic/gin` from `v1.12.0` to `v1.13.0` to remediate `CVE-2026-160081` flagged by Qodana for Go.

## [0.1.7] - 2026-12-21

### Changed

- Bumped lib/config to 0.1.4

## [0.1.6] - 2026-12-21

### Changed

- Bumped lib/config to 0.1.3
- Added gosec to README.md

## [0.1.5] - 2026-12-17

### Changed

- Bumped `google.golang.org/grpc` from `v1.85.1` to `v1.86.0` (`#242`).

## [0.1.4] - 2026-12-13

### Changed

- bumped google.golang.org/grpc to v1.85.1

## [0.1.3] - 2026-12-12

### Changed

- Added standardized README.md and CHANGELOG.md

## [0.1.2] - 2026-12-12

### Changed

- Updated OpenTelemetry core/OTLP packages to `v1.48.0`, instrumentation contrib packages (`otelgin`, `otelgrpc`, `runtime`) to `v0.73.0`, and `exporters/prometheus` to `v0.70.0` (`#155`).

## [0.1.1] - 2026-12-11

### Changed

- Applied JetBrains Qodana Go static-analysis hardening (struct alignment and error handling) across `admin.go`, `telemetry.go`, `tls.go`, and `carrier_test.go` (`#153`) and updated `libs/config` pin to `v0.1.1`.

## [0.1.0] - 2026-12-09

### Added

- Initial Phase 1 release of `github.com/ladrost/princesspink/libs/telemetry` (`libs/telemetry/v0.1.0`; `P1-05`/`#106`, `P1-21`/`#132`, `P1-25`, `ADR-0004`, `ADR-0018`).
- Unified `Init`/`Shutdown` OpenTelemetry bootstrap, W3C Trace Context + Baggage propagation, Post-Quantum Hybrid TLS 1.3 / mTLS OTLP/gRPC exporter (with clean local no-op fallback), internal `:9090` `AdminServer` (`/healthz`, fast `/readyz` + `MarkNotReady()`, Prometheus `/metrics`), low-cardinality `MetricBuilder` (`ErrHighCardinalityLabel` guard, `RolePresenceMetrics`, `EcoMetrics`, `WebSocketMetrics`, `FanOutMetrics`), sibling `gintel`/`grpctel`/`natstel` adapters, and compulsory `ADR-0014` docs with runnable `Example*` tests.

[Unreleased]: https://github.com/ladrost/princesspink/compare/libs/telemetry/v0.1.8...HEAD
[0.1.8]: https://github.com/ladrost/princesspink/compare/libs/telemetry/v0.1.7...libs/telemetry/v0.1.8
[0.1.7]: https://github.com/ladrost/princesspink/compare/libs/telemetry/v0.1.6...libs/telemetry/v0.1.7
[0.1.6]: https://github.com/ladrost/princesspink/compare/libs/telemetry/v0.1.5...libs/telemetry/v0.1.6
[0.1.5]: https://github.com/ladrost/princesspink/compare/libs/telemetry/v0.1.4...libs/telemetry/v0.1.5
[0.1.4]: https://github.com/ladrost/princesspink/compare/libs/telemetry/v0.1.3...libs/telemetry/v0.1.4
[0.1.3]: https://github.com/ladrost/princesspink/compare/libs/telemetry/v0.1.2...libs/telemetry/v0.1.3
[0.1.2]: https://github.com/ladrost/princesspink/compare/libs/telemetry/v0.1.1...libs/telemetry/v0.1.2
[0.1.1]: https://github.com/ladrost/princesspink/compare/libs/telemetry/v0.1.0...libs/telemetry/v0.1.1
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/libs/telemetry/v0.1.0
