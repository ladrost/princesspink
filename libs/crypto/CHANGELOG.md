# Changelog — `libs/crypto`

All notable changes to **`libs/crypto`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this shared library adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and immutable annotated Go submodule tags (`libs/crypto/v<MAJOR.MINOR.PATCH>` created after merge via `make tag MODULE=libs/crypto` — never deleted or force-moved once published to `sum.golang.org`).

## [Unreleased]

### Changed
- Updated LICENSE
- Changed README.md due to adding gosec to quality gate

<!-- Move entries into a dated release section when bumping libs/crypto/VERSION. -->

## [0.1.5] - 2026-12-19
### Fixed

- bumped golang.org/x/crypto to  v0.62.0

## [0.1.4] - 2026-12-18
### Fixed

- goimports issues

### Security

- Size computation for allocation may overflow 

## [0.1.3] - 2026-12-13

### Changed

- bumped golang.org/x/crypto to  v0.61.0
- bumped golang.org/x/text to v0.45.0

## [0.1.2] - 2026-12-12

### Changed

- Added standardized README.md and CHANGELOG.md

## [0.1.1] - 2026-12-11

### Changed

- Hardened `aad.go`, `keyring.go`, `envelope_test.go`, and `sqlitevfs/vfs.go` for JetBrains Qodana Go static-analysis compliance (`#153`).

## [0.1.0] - 2026-12-09

### Added

- Initial Phase 1 release of `github.com/ladrost/princesspink/libs/crypto` (`libs/crypto/v0.1.0`; `P1-20`/`#131`, `P1-25`, `ADR-0024`).
- Pure-Go (`CGO_ENABLED=0`) `ppenc1` column and JSONB `_ppenc` field AEAD encryption (`AES-256-GCM` and `XChaCha20-Poly1305`) with `HKDF-SHA-384` subkeys, multi-version `KeyRing`, and mandatory canonical row/column/path `AAD` binding (`ColumnAAD`, `ScopedColumnAAD`, `JSONFieldAAD`, `SQLiteCellAAD`).
- Searchable 48-byte `HMAC-SHA-384` blind indexing (`BlindIndex`, `BlindIndexRing`, canonical email/text normalization), `crypto/rand` (`>= 256`-bit) `SHA-384` opaque tokens, RFC 9180 post-quantum hybrid `hpke.MLKEM1024P384()` DEK/key wrapping (`WrapDEK`/`UnwrapDEK`), FIPS 204 `ML-DSA-65`/`ML-DSA-87` JWS signing/verification and SQLite manifest verification (`SignManifest`/`VerifyManifestAndContent`), chunked `ppenc-stream1` authenticated streams, and pure-Go `libs/crypto/sqlitevfs` page+WAL AES-256-GCM encryption confined via `os.Root` (`modernc.org/sqlite`), plus compulsory `ADR-0014` docs and runnable `Example*` tests.

[Unreleased]: https://github.com/ladrost/princesspink/compare/libs/crypto/v0.1.5...HEAD
[0.1.5]: https://github.com/ladrost/princesspink/compare/libs/crypto/v0.1.4...libs/crypto/v0.1.5
[0.1.4]: https://github.com/ladrost/princesspink/compare/libs/crypto/v0.1.3...libs/crypto/v0.1.4
[0.1.3]: https://github.com/ladrost/princesspink/compare/libs/crypto/v0.1.2...libs/crypto/v0.1.3
[0.1.2]: https://github.com/ladrost/princesspink/compare/libs/crypto/v0.1.1...libs/crypto/v0.1.2
[0.1.1]: https://github.com/ladrost/princesspink/compare/libs/crypto/v0.1.0...libs/crypto/v0.1.1
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/libs/crypto/v0.1.0
