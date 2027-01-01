# Changelog — `tools/releaseprep`

All notable changes to **`tools/releaseprep`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this module adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and annotated Git tags (`tools/releaseprep/v<MAJOR.MINOR.PATCH>`).

## [Unreleased]

<!-- Move entries into a dated release section when bumping tools/releaseprep/VERSION. -->

## [0.1.1] - 2027-01-01

### Changed
- Updated LICENSE
- Emit non-nil empty `changes`/`entries` JSON slices (`[]`) and add an explicit `RunLibBump` advisory warning when `--all-libs` is combined with `--scope` including `libs`.

## [0.1.0] - 2026-12-20

### Added

- Initial pure-Go stdlib implementation of `github.com/ladrost/princesspink/tools/releaseprep` with `os.Root` workspace confinement and `GOWORK=off` multi-module parity (`ADR-0008`, `ADR-0009`, `ADR-0011`, `ADR-0014`, `ADR-0023`).
- Topological DAG discovery (`plan`, `tag-plan`), shared library propagation (`lib-bump`), automated Go toolchain upgrade preparation (`go-upgrade`), post-tag Git-diff dependency sync (`sync-changed`), explicit module bumping (`bump`), and release metadata consistency verification (`verify`).
- Paired `Makefile` automation (`release-plan`, `release-prep`, `release-verify`, `tag-missing`), GitHub Actions workflow `.github/workflows/prepare-release.yml`, and operator guide [`docs/RELEASE_AUTOMATION.md`](../../docs/RELEASE_AUTOMATION.md).

[Unreleased]: https://github.com/ladrost/princesspink/compare/tools/releaseprep/v0.1.1...HEAD
[0.1.1]: https://github.com/ladrost/princesspink/releases/tag/tools/releaseprep/v0.1.1
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/tools/releaseprep/v0.1.0
