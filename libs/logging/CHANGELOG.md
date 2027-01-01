# Changelog — `libs/logging`

All notable changes to **`libs/logging`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this shared library adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and immutable annotated Go submodule tags (`libs/logging/v<MAJOR.MINOR.PATCH>` created after merge via `make tag MODULE=libs/logging` — never deleted or force-moved once published to `sum.golang.org`).

## [Unreleased]

<!-- Move entries into a dated release section when bumping libs/logging/VERSION. -->

### Changed
- Updated LICENSE

## [0.1.8] - 2026-12-31

### Security

- Upgraded `github.com/gin-gonic/gin` from `v1.12.0` to `v1.13.0` to remediate `CVE-2026-160081` flagged by Qodana for Go.
- Upgraded indirect dependency `github.com/jackc/pgx/v5` from `v5.13.0` to `v5.14.1` to remediate `CVE-2026-160082` flagged by Qodana for Go.

## [0.1.7] - 2026-12-22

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

- Updated `go.opentelemetry.io/otel` and `go.opentelemetry.io/otel/trace` dependencies to `v1.48.0` and refreshed `go.mod` / `go.sum` pins (`#155`).

## [0.1.1] - 2026-12-11

### Changed

- Updated internal module dependencies (`libs/config` and `libs/uuid`) to tagged `v0.1.1`.

## [0.1.0] - 2026-12-09

### Added

- Initial Phase 1 release of `github.com/ladrost/princesspink/libs/logging` (`libs/logging/v0.1.0`; `P1-04`/`#105`, `P1-25`, `ADR-0003`).
- Stdlib `log/slog` JSON stdout logger (`New`, `*slog.LevelVar`) with cloud text-format rejection (`ErrCloudTextFormatForbidden`), `ContextHandler` attaching `trace_id`/`span_id` and typed `libs/uuid` domain identifiers (`correlation_id`, `user_uuid`, `group_id`, `character_uuid`, `world_server_id`), unconditional `ReplaceAttr` PII/secret redaction (`[REDACTED]`), race-safe `NewTestLogger`, focused transport subpackages (`ginlog`, `grpclog`, `natslog`), and compulsory `ADR-0014` docs with runnable `Example*` tests.

[Unreleased]: https://github.com/ladrost/princesspink/compare/libs/logging/v0.1.8...HEAD
[0.1.8]: https://github.com/ladrost/princesspink/compare/libs/logging/v0.1.7...libs/logging/v0.1.8
[0.1.7]: https://github.com/ladrost/princesspink/compare/libs/logging/v0.1.6...libs/logging/v0.1.7
[0.1.6]: https://github.com/ladrost/princesspink/compare/libs/logging/v0.1.5...libs/logging/v0.1.6
[0.1.5]: https://github.com/ladrost/princesspink/compare/libs/logging/v0.1.4...libs/logging/v0.1.5
[0.1.4]: https://github.com/ladrost/princesspink/compare/libs/logging/v0.1.3...libs/logging/v0.1.4
[0.1.3]: https://github.com/ladrost/princesspink/compare/libs/logging/v0.1.2...libs/logging/v0.1.3
[0.1.2]: https://github.com/ladrost/princesspink/compare/libs/logging/v0.1.1...libs/logging/v0.1.2
[0.1.1]: https://github.com/ladrost/princesspink/compare/libs/logging/v0.1.0...libs/logging/v0.1.1
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/libs/logging/v0.1.0
