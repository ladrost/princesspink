# Changelog — `libs/uuid`

All notable changes to **`libs/uuid`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this shared library adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and immutable annotated Go submodule tags (`libs/uuid/v<MAJOR.MINOR.PATCH>` created after merge via `make tag MODULE=libs/uuid` — never deleted or force-moved once published to `sum.golang.org`).

## [Unreleased]

<!-- Move entries into a dated release section when bumping libs/uuid/VERSION. -->

### Changed
- Updated LICENSE

## [0.1.4] - 2026-12-31

### Changed

- Updated `README.md` to include `gosec` in the documented quality gate.

### Security

- Upgraded `github.com/jackc/pgx/v5` from `v5.13.0` to `v5.14.1` to remediate `CVE-2026-160082` flagged by Qodana for Go.

## [0.1.3] - 2026-12-13

### Fixed

- Bumped golang.org/x/text to v0.45.0

## [0.1.2] - 2026-12-12

### Fixed

- Added standardized README.md and CHANGELOG.md

## [0.1.1] - 2026-12-11

### Fixed

- Addressed JetBrains Qodana Go static-analysis inspections in `uuid_test.go` while maintaining full `-race` test and runnable example coverage (`#153`).

## [0.1.0] - 2026-12-09

### Added

- Initial Phase 1 release of `github.com/ladrost/princesspink/libs/uuid` (`libs/uuid/v0.1.0`; `P1-02`/`#103`, `P1-25`).
- Monotonic RFC 9562 UUIDv7 generation (`New`, `NewV7`, `MustNew`), strict canonical 36-character boundary parsing (`Parse`, `ParseNonNil`, `MustParse`, `MustParseNonNil`) rejecting nil UUIDs with `ErrNilUUID`, typed 16-byte domain IDs (`CharacterID`, `UserID`, `GroupID`, `WorldServerID`, `CorrelationID`), `database/sql` / `pgx/v5` / JSON / text / binary / `log/slog.LogValuer` adapters, path-traversal-safe SQLite artifact filename builders (`EggReserveFilename`, `EjaculationFilename`, `ParseEggReserveFilename`, `ParseEjaculationFilename`), deterministic simulation test generators (`Deterministic`, `NewDeterministicGenerator`), and compulsory `ADR-0014` documentation with runnable `Example*` tests.

[Unreleased]: https://github.com/ladrost/princesspink/compare/libs/uuid/v0.1.4...HEAD
[0.1.4]: https://github.com/ladrost/princesspink/compare/libs/uuid/v0.1.3...libs/uuid/v0.1.4
[0.1.3]: https://github.com/ladrost/princesspink/compare/libs/uuid/v0.1.2...libs/uuid/v0.1.3
[0.1.2]: https://github.com/ladrost/princesspink/compare/libs/uuid/v0.1.1...libs/uuid/v0.1.2
[0.1.1]: https://github.com/ladrost/princesspink/compare/libs/uuid/v0.1.0...libs/uuid/v0.1.1
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/libs/uuid/v0.1.0
