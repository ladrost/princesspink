# ADR-0008: Multi-Module Developer Workflow & Build Automation (`Makefile`)

- **Status:** Accepted *(Amended 2026-12-05 — Optional Local Gitignored `go.work` Workflow & Standalone CI Parity [#128](https://github.com/ladrost/princesspink/issues/128); Amended 2026-12-09 — Independent Shared-Library SemVer `libs/*/VERSION` & `libs/<name>/v<VERSION>` Tagging Support in `versions` and `tag`; Amended 2026-12-17 — `nproc`-scaled `RACE_PARALLEL` and 70%–90% `services/*` Statement Coverage Enforcement in `test-cover`, `test-gate`, and `check`; Amended 2026-12-18 — Added `goimports` / `goimports-check` Targets & `GOIMPORTS_VERSION` Tool Pinning in `check`; Amended 2026-12-19 — Added `tag-push` Target for Safe 1-by-1 SemVer Tag Pushing Beyond GitHub's 3-Tag Push Limit; Amended 2026-12-20 — Added `release-plan`, `release-prep`, `release-verify`, and `tag-missing` Targets Backed by `tools/releaseprep`; Amended 2026-12-21 — Added `gosec` Target & `GOSEC_VERSION` Tool Pinning in `check`)*
- **Date:** 2026-11-22
- **Amended:** 2026-12-21
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/Concept.md`](../Concept.md), [`docs/SETUP.md`](../SETUP.md), [`README.md`](../../README.md), [`Makefile`](../../Makefile), [`.gitignore`](../../.gitignore), [`.golangci.yml`](../../.golangci.yml), [`qodana.yaml`](../../qodana.yaml), [`ADR-0005`](ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0006`](ADR-0006-shared-configuration-library.md), [`ADR-0009`](ADR-0009-github-actions-ci-cd.md), [`ADR-0014`](ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0023`](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md), [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)

---

## Context

PrincessPink is organized as a **Go 1.27.5+ multi-module repository** containing shared libraries under `libs/` and 25+ independently versioned microservices under `services/` (Concept §3.3 & §3.5). Root `go.work` and `go.work.sum` are **gitignored** ([`.gitignore`](../../.gitignore)) for optional local multi-module IDE/developer convenience (initialized via `make work-use`), while CI runs with `GOWORK=off` to validate every standalone `go.mod` independently. Developers and CI pipelines need a single, discoverable, reproducible interface to:

1. Optionally initialize/synchronize a local gitignored `go.work` (`make work-use`, `make work-sync`) and manage standalone module dependencies (`make deps`, `make tidy`) across `libs/` and `services/`.
2. Build static Linux binaries (`CGO_ENABLED=0`) with per-service semantic versions read from `services/<service>/VERSION` and injected via `-ldflags`.
3. Run layered test suites: unit tests, race-detector tests, coverage reports, deterministic fixed-seed simulation tests (`-tags=simulation`), containerized integration tests (`-tags=integration`), and benchmarks.
4. Enforce code quality, Protobuf contract checks (`buf`), and vulnerability/security scanning (`golangci-lint`, `gosec`, `govulncheck`, Trivy).
5. Support both **workspace-wide execution** and **fast single-module / single-service scoping** (`MODULE=<libs/name|services/name>` and `SERVICE=<service-name>`) without forcing contributors to install bespoke build frameworks.

---

## Decision

PrincessPink adopts a single root **GNU `Makefile`** as the canonical developer and CI build-automation entry point for the entire Go multi-module workspace.

### 1. Workspace Discovery & Single-Module / Single-Service Scoping

- **Automatic Module Discovery:** The `Makefile` dynamically discovers all Go modules under `libs/*/go.mod` (`LIBS_MODULES`) and `services/*/go.mod` (`SERVICE_MODULES`), gracefully handling the pre-module state when no modules exist yet.
- **Optional Scoping via `MODULE=<path>` or `SERVICE=<name>`:** Module targets (`deps`, `tidy`, `fmt`, `fmt-check`, `goimports`, `goimports-check`, `vet`, `lint`, `gosec`, `doc`, `qodana`, `vuln`, `test`, `test-race`, `test-cover`, `test-sim`, `test-integration`, `bench`, `generate`, `versions`, and `check`) run across the full workspace by default, or narrow deterministically to a single shared library or microservice via `MODULE=<path>` (e.g., `make check MODULE=libs/uuid`, `make doc MODULE=libs/config`, `make check MODULE=services/user-admin`) or shorthand `SERVICE=<service-name>` (e.g., `make test-race SERVICE=user-admin`, `make build SERVICE=sim-gamete-surface`). Versioning tag creation (`tag`) accepts either `MODULE=libs/<name>` (creating Go submodule-prefixed tags `libs/<name>/v<VERSION>`) or `SERVICE=<name>` / `MODULE=services/<name>` (creating service deployment tags `<service>/v<VERSION>`). Service-only binary/container targets (`build`, `docker-*`) accept `SERVICE=<name>` or `MODULE=services/<name>` and reject library paths.
- **Strict Linux-Binaries-Only Enforcement ([ADR-0023](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)):** Pins `GOOS := linux` (never auto-detecting Windows or macOS from the host) with parse-time guards failing fast if `GOOS != linux` or if `PLATFORMS` includes any non-`linux/*` entry, and enforces a `require-linux-host` check (`uname -s == Linux`) on all test and benchmark targets so Windows and macOS binaries are never built, tested, published, or used in Dev, Test, or Prod.
- **Strict Shell Execution:** Uses `SHELL := /usr/bin/env bash` with `.SHELLFLAGS := -euo pipefail -c` so subshell errors and unset variables fail immediately rather than silently continuing.
- **Self-Documenting CLI:** Defaults to `make help`, parsing `##@` section headers and `##` target descriptions to display usage and concrete examples.

### 2. Standardized Target Categories

| Category | Targets | Purpose |
| :--- | :--- | :--- |
| **Workspace & Dependencies** | `work-use`, `work-sync`, `deps`, `tidy` | Optionally initialize/synchronize local gitignored `go.work`, download/verify standalone module checksums (also used by `qodana.yaml` `bootstrap: make deps`), and tidy `go.mod` files. |
| **Build** | `build`, `build-linux` | Compile static **Linux** binaries (`GOOS := linux`, `CGO_ENABLED=0`, `-trimpath`, rejecting non-Linux `GOOS` per [ADR-0023](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)) into `bin/` with `-ldflags` embedding `Version` (from `services/<svc>/VERSION`), `Commit`, and `BuildDate`. |
| **Testing** | `test`, `test-race`, `test-cover`, `test-gate`, `test-sim`, `test-integration`, `bench` | Execute **Linux** unit tests, `nproc`-parallel race detection (`-race -count=1`), atomic coverage HTML reports enforcing `70.0%–90.0%` statement coverage (`SERVICE_COVER_MIN`/`SERVICE_COVER_MAX`) across all existing & future `services/*` modules, fixed-seed simulation cohorts (`-tags=simulation`), Testcontainers integration suites (`-tags=integration`), and benchmarks (guarded by `require-linux-host` per [ADR-0023](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)). |
| **Code Quality & Security** | `fmt`, `fmt-check`, `goimports`, `goimports-check`, `vet`, `lint`, `gosec`, `doc`, `qodana`, `vuln`, `check` | Format with `gofmt -s`, organize three-group imports with `goimports -local github.com/ladrost/princesspink` (per module, pruning `libs/proto/gen/go`), run `go vet`, `golangci-lint` (using root [`.golangci.yml`](../../.golangci.yml) enforcing [ADR-0014](ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)), run standalone `gosec` (`-exclude-generated -nosec-require-rules -nosec-require-justification`), render `go doc -all -ex`, run JetBrains Qodana ([`qodana.yaml`](../../qodana.yaml), loading `QODANA_TOKEN` from environment or gitignored `QODANA_TOKEN_FILE` `.local/secrets/qodana-token`), run `govulncheck`, and aggregate core gates (`fmt-check`, `goimports-check`, `vet`, `lint`, `gosec`, `test-gate`, `vuln`) into `make check`. |
| **Contracts & Generation** | `generate`, `proto-lint`, `proto-breaking`, `proto-gen`, `proto-gen-check` | Run `go generate` and `buf` Protobuf lint, breaking-change detection against `.git#branch=main,subdir=libs/proto`, Go code generation under `libs/proto/`, and clean-diff verification under `libs/proto/gen/go/` ([ADR-0005](ADR-0005-shared-grpc-protobuf-contracts.md)). |
| **Independent Versioning** | `versions`, `release-plan`, `release-prep`, `release-verify`, `tag`, `tag-missing`, `tag-push` | Display all `libs/*`, `tools/*`, and `services/*` modules with their `VERSION` files and expected tag prefixes (flagging missing or malformed SemVer `X.Y.Z` files); inspect workspace dependency waves (`release-plan`), bulk-prepare `VERSION`/`README.md`/`CHANGELOG.md`/`go.mod`/`Dockerfile` updates across affected modules for `libs/*` bumps, Go toolchain upgrades, or post-tag changes (`release-prep` backed by pure-Go [`tools/releaseprep`](../../tools/releaseprep/README.md) & [`docs/RELEASE_AUTOMATION.md`](../RELEASE_AUTOMATION.md)), verify release metadata consistency (`release-verify`), create single or batch missing annotated tags (`tag`, `tag-missing`), and push unpushed local tags 1-by-1 (`libs/*` → `tools/*` → `services/*`) to `REMOTE` via `tag-push` so pushing 4+ release tags never triggers GitHub's >3-tag-per-push event drop. |
| **Containers & Local Stack** | `docker-build`, `docker-buildx`, `docker-push`, `docker-scan`, `dev-up`, `dev-down` *(Phase 1+ setup targets: `setup-local`, `setup-verify`, `setup-reset-local` per [ADR-0017](ADR-0017-system-setup-and-bootstrap-process.md))* | Build version-tagged images for ACR (`princesspink.azurecr.io`), multi-arch `linux/amd64,linux/arm64` builds, Trivy `HIGH,CRITICAL` scans, and local Linux Docker Compose + idempotent first-run setup & verification workflows. |
| **Tooling & Cleanup** | `tools`, `tools-qodana`, `clean` | Install pinned reproducible Linux versions of `goimports`, `govulncheck`, `golangci-lint` (v2), `gosec`, and `buf` (`tools`) plus SHA-256-verified official Linux Qodana CLI (`tools-qodana`); clean `bin/` and `.coverage/`. |

### 3. Local-to-CI Parity

GitHub Actions workflows ([ADR-0009](ADR-0009-github-actions-ci-cd.md)) invoke the exact same `Makefile` targets (`make fmt-check`, `make goimports-check`, `make vet`, `make lint`, `make gosec`, `make doc`, `make test-race`, `make test-sim`, `make test-integration`, `make vuln`, `make proto-lint`, `make proto-breaking`, `make proto-gen-check`, `make docker-scan`) with `MODULE=<path>` or `SERVICE=<name>` matrix scoping rather than duplicating shell logic in YAML. This guarantees that a contributor running `make check` locally reproduces CI behavior faithfully.

---

## Options Considered

| Option | Description | Evaluation |
| :--- | :--- | :--- |
| **1. Root GNU `Makefile`** | Standard, pre-installed POSIX/GNU `make` coordinating all `libs/` and `services/` modules with `SERVICE=` scoping. | **Selected.** Ubiquitous on Linux workstations, Linux Dev Containers / WSL2, and Linux GitHub Actions runners (`ubuntu-latest`) with zero extra bootstrap tool required; simple, transparent, and already established in the repository. |
| **2. `Taskfile` (`go-task`) or `just`** | Modern YAML or custom-DSL task runners. | **Rejected.** Requires every contributor and CI image to install an additional non-standard task runner before running basic repository commands. |
| **3. Bazel / Buck2** | Hermetic polyglot build system with remote caching. | **Rejected.** Heavy configuration overhead (`BUILD.bazel` maintenance) disproportionate for a pure-Go workspace where `go.work` and Go's built-in build cache are already fast. |
| **4. Per-Service Independent Makefiles / Shell Scripts** | Maintain separate scripts inside each `services/<svc>/` directory. | **Rejected.** Leads to drift across 25+ microservices whenever compiler flags (`-trimpath`, `-ldflags`), linters, or security scans are updated. |

---

## Rationale & Alignment with PrincessPink Requirements

1. **Zero-Friction Contributor Onboarding (Concept §7.3 & README):**
   Contributors only need Go 1.27.5+, Git, and GNU `make` to discover every workflow command via `make help` and validate changes with `make check`.
2. **Independent Module & Microservice Versioning Enforcement (Concept §3.5):**
   Reading `libs/<name>/VERSION` and `services/<svc>/VERSION` centrally in `versions`, `tag`, `build`, `docker-build`, `docker-buildx`, `docker-push`, and `docker-scan` validates strict single-line `MAJOR.MINOR.PATCH` SemVer, enforces Go's multi-module submodule tag prefix (`libs/<name>/v<VERSION>`) for `GOWORK=off` dependency resolution without `replace` directives, warns against mutating published `sum.golang.org` tags, and guarantees consistent service version propagation from binary `-ldflags` to Git tags and ACR container tags.
3. **Hardened Static Container Builds (Concept §6.3):**
   Defaulting to `CGO_ENABLED=0`, `-trimpath`, and `-s -w` produces reproducible static binaries ready for non-root `distroless/static` AKS containers.

---

## Consequences

### Positive
- Single source of truth for build, test, lint, Protobuf, versioning, and container commands across local machines and GitHub Actions CI.
- Adding a new shared library under `libs/<name>/` or microservice under `services/<new-service>/` with a `go.mod` and `VERSION` file automatically integrates it into `Makefile` discovery, `make versions`, `make tag`, and quality gates with zero edits to the `Makefile`.
- Fast inner-loop development via `MODULE=<path>` and `SERVICE=<name>` scoping.

### Trade-offs & Operational Notes
- **Linux Execution Environment, GNU `make` & Bash Requirement ([ADR-0023](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)):** Targets enforce Linux binaries only (`GOOS := linux`, `require-linux-host`) and rely on Bash (`-euo pipefail`) and standard GNU utilities; Windows and macOS binaries are neither built, tested, published, nor used. Contributors on Windows or macOS workstations must work inside a Linux environment (Linux Dev Container / Docker Linux container, Linux VM, or Windows WSL2 running Linux).
- **Sequential Loop Performance at Scale:** Iterating sequentially over `ALL_MODULES` is simple and clear for Phase 1–3; if workspace size grows significantly, GitHub Actions CI ([ADR-0009](ADR-0009-github-actions-ci-cd.md)) parallelizes per-module jobs using `MODULE=<path>` / `SERVICE=<name>` while local `Makefile` remains simple and predictable.
- **SQLite Pure-Go Driver & Encryption Alignment ([ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)):** Because `build-linux` enforces `CGO_ENABLED=0` for `distroless/static` images, simulation microservices using SQLite must use pure-Go **`modernc.org/sqlite`** paired with PrincessPink's pure-Go encrypting VFS (`libs/crypto/sqlitevfs`) and chunked AEAD Blob streams (`ppenc-stream1`) rather than CGo/SQLCipher (`CGO_ENABLED=1`).
