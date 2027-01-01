# Changelog — `tools/refdata`

All notable changes to **`tools/refdata`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this module adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and scoped release Git tags (`tools/refdata/v<MAJOR.MINOR.PATCH>` created after merge via `make tag MODULE=tools/refdata`).

## [Unreleased]

### Changed
- Updated LICENSE

## [0.1.2] - 2026-12-26

### Changed

- Bumped `libs/crypto` `v0.1.5`

## [0.1.1] - 2026-12-21

### Changed

- Fixed gosec issues in builder.go and canonical.go

## [0.1.0] - 2026-12-17

### Added

- Initial Phase 2 (`P2-02` / `#166`) reproducible pure-Go (`CGO_ENABLED=0`, `modernc.org/sqlite`) builders, FIPS 204 `ML-DSA-65` + `SHA-384` signing manifest generator, and `?mode=ro&immutable=1` verifier + bit-flip tamper self-test for `desire_reference_curves.sqlite` (`ADR-0020`) and `mammary_reference_curves.sqlite` (`ADR-0021`).
- Populated `dataset_metadata.scientific_sources` with verified peer-reviewed citations and DOIs/PMIDs aligned with `docs/BIOLOGY_SCIENTIST_GUIDE.md`.

### Security

- Dual-layer `ML-DSA-65` + `SHA-384` verification (`libs/crypto` `v0.1.3`) binding both whole-file digests in `data/refdata/manifest.json` and canonical SQLite table contents inside embedded `dataset_metadata`, with private signing keys stored strictly outside Git (`.local/secrets/refdata-signing-key`, mode `0600`).

[Unreleased]: https://github.com/ladrost/princesspink/compare/tools/refdata/v0.1.2...HEAD
[0.1.2]: https://github.com/ladrost/princesspink/releases/tag/tools/refdata/v0.1.2
[0.1.1]: https://github.com/ladrost/princesspink/releases/tag/tools/refdata/v0.1.1
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/tools/refdata/v0.1.0
