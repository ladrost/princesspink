# PrincessPink Module & Microservice Documentation Templates

Canonical documentation templates aligned with [`ADR-0014`](../architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/), and [Semantic Versioning 2.0.0](https://semver.org/spec/v2.0.0.html).

Every Go module under `libs/<name>/` and `services/<service-name>/` **must** maintain `README.md`, `CHANGELOG.md`, `VERSION`, and `LICENSE` (enforced automatically by [`.github/workflows/ci.yml`](../../.github/workflows/ci.yml) and reviewed via [`.github/PULL_REQUEST_TEMPLATE.md`](../../.github/PULL_REQUEST_TEMPLATE.md)).

## Available Templates

| Target Module Layout | `README.md` Template | `CHANGELOG.md` Template | Release Tag Format |
| :--- | :--- | :--- | :--- |
| **`services/<service-name>/`** | [`service-README.md`](service-README.md) | [`service-CHANGELOG.md`](service-CHANGELOG.md) | `<service-name>/v<MAJOR.MINOR.PATCH>` |
| **`libs/<name>/`** | [`lib-README.md`](lib-README.md) | [`lib-CHANGELOG.md`](lib-CHANGELOG.md) | `libs/<name>/v<MAJOR.MINOR.PATCH>` |

## Usage

1. Copy the matching `README.md` and `CHANGELOG.md` templates into your new `services/<service-name>/` or `libs/<name>/` directory alongside `go.mod`, `LICENSE` (exact copy of root [`LICENSE`](../../LICENSE)), and single-line `VERSION` (`0.1.0`).
2. Replace every `<placeholder>` cleanly (leaving zero unreplaced `<...>` markers) and remove or explicitly mark `None` / `N/A` for sections that do not apply (such as PostgreSQL schemas on stateless services).
3. Keep `README.md` and `CHANGELOG.md` synchronized atomically with code, schema, contract, and configuration changes—see [`docs/DEVELOPER_GUIDE.md` §3.3 & §5.3](../DEVELOPER_GUIDE.md#53-runnable-example-tests-module-readmemd--changelogmd) and [`CONTRIBUTING.md`](../../CONTRIBUTING.md). Do **not** mirror routine module bumps into the repository root [`CHANGELOG.md`](../../CHANGELOG.md), which is maintained strictly for Phase/Wave milestones, accepted ADRs, Go toolchain upgrades, and cross-cutting root changes.
