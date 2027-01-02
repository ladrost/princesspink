# Contributing to PrincessPink

Thank you for your interest in contributing to **PrincessPink**! PrincessPink is an open-source, scientific, population-level simulation of human reproduction and generational lineage presented through a pen-and-paper RPG interface, written exclusively in **Go**.

Whether you are proposing a scientific model refinement, writing a shared library or microservice, improving documentation, or reporting a bug, this guide explains how to propose changes, set up your local Go environment, run tests and linters, and adhere to our code review standards.

---

## Table of Contents

- [Code of Conduct & Content Safety Policy](#code-of-conduct--content-safety-policy)
- [Before You Start](#before-you-start)
- [How to Propose Changes](#how-to-propose-changes)
  - [Reporting Bugs](#reporting-bugs)
  - [Reporting Security Vulnerabilities](#reporting-security-vulnerabilities)
  - [Proposing Features & Scientific Models](#proposing-features--scientific-models)
  - [Proposing Architectural Changes (ADRs)](#proposing-architectural-changes-adrs)
- [Setting Up Your Local Development Environment](#setting-up-your-local-development-environment)
  - [Prerequisites](#prerequisites)
  - [Clone & Fork Workflow](#clone--fork-workflow)
  - [Installing Developer Tooling](#installing-developer-tooling)
  - [Working with the Go Multi-Module Repository (Optional Local `go.work`)](#working-with-the-go-multi-module-repository-optional-local-gowork)
  - [Scaffolding a New Microservice](#scaffolding-a-new-microservice)
  - [Local Configuration & Secrets](#local-configuration--secrets)
- [Running Tests, Linters & Quality Gates](#running-tests-linters--quality-gates)
  - [Quick Reference (`Makefile`)](#quick-reference-makefile)
  - [Layered Testing Strategy](#layered-testing-strategy)
  - [Protobuf Contracts (`libs/proto`)](#protobuf-contracts-libsproto)
  - [Static Analysis & Security Scans](#static-analysis--security-scans)
- [Go Coding Standards & Architectural Guidelines](#go-coding-standards--architectural-guidelines)
  - [Idiomatic Go & Pure-Go Discipline](#idiomatic-go--pure-go-discipline)
  - [Source Code Documentation (Compulsory — ADR-0014)](#source-code-documentation-compulsory--adr-0014)
  - [Context, Concurrency & Error Handling](#context-concurrency--error-handling)
  - [Mandatory Shared Platform Libraries (`libs/`)](#mandatory-shared-platform-libraries-libs)
  - [Domain & Scientific Modeling Invariants](#domain--scientific-modeling-invariants)
  - [AI-Assisted Contributions](#ai-assisted-contributions)
- [Pull Request & Code Review Standards](#pull-request--code-review-standards)
  - [Commit & Branch Guidelines](#commit--branch-guidelines)
  - [Pull Request Checklist](#pull-request-checklist)
  - [What Reviewers Look For](#what-reviewers-look-for)
  - [Review Etiquette](#review-etiquette)
- [Independent Microservice Versioning & Releases](#independent-microservice-versioning--releases)
- [License](#license)

---

## Code of Conduct & Content Safety Policy

1. **Code of Conduct:** All contributors and participants must uphold our [Contributor Covenant Code of Conduct (v2.0)](CODE_OF_CONDUCT.md) in all project spaces.
2. **Non-Negotiable Content & Safety Policy:** Every contribution—code, templates, API schemas, seed data, tests, and documentation—must strictly enforce PrincessPink's **zero-violence, zero-nudity** principles (see [`docs/Concept.md`](docs/Concept.md#13-non-negotiable-content--safety-principles)):
   - **Zero violence & zero gore:** No combat mechanics, weapons, injury graphics, or violent narratives. Characters live and pass away strictly through natural biological lifecycles.
   - **Zero nudity & zero explicit content:** Human reproduction is modeled purely through abstract scientific data, clinical parameters, biological state transitions, and tabletop-style stats/events—never explicit text, imagery, or adult themes.
   - **Safe-by-design visuals:** Character visuals are strictly limited to deterministic, stylized comic-art face portraits (head and shoulders). Do not introduce unmoderated free-form image uploads; keep text and attributes schema-driven.

---

## Before You Start

PrincessPink has completed **Phase 1 (Platform Foundation)** *(all 26 board tasks & Exit Audit [`#133`](https://github.com/ladrost/princesspink/issues/133) signed off)* and **Phase 2 Waves 2A & 2B** *(9 of 73 board tasks complete — `P2-01`–`P2-09` signed off `2026-12-22`: `libs/proto v0.2.5`, `tools/refdata v0.1.1` + signed Phase 2 SQLite curves, 4-schema/10-role/6-stream local PG 19+ Compose setup, `website-service v0.1.5`, `chat-world-registry v0.1.3`, `chat-service v0.1.4`, `character-registry v0.1.2`, and `user-admin v0.2.0`)* and is now continuing **Phase 2 (Character Sheet, Chat, Static Website & Frontend MVP)** *(starting Wave `2C` on **`P2-10` [`#174`](https://github.com/ladrost/princesspink/issues/174)**; see the active Phase 2 Kanban/Scrum Task Board in [`docs/ROADMAP.md` §7](docs/ROADMAP.md#7-phase-2--character-sheet-chat-static-website--frontend-mvp-kanban--scrum-task-board), completed Phase 1 in [`docs/ROADMAP.md` §6](docs/ROADMAP.md#6-phase-1--platform-foundation-kanban--scrum-task-board), and [`docs/Concept.md`](docs/Concept.md#9-phased-implementation-roadmap))*. Before opening a pull request, familiarize yourself with the project's authoritative documentation:

- **[`README.md`](README.md)** — Project overview, architecture summary, and roadmap.
- **[`docs/DEVELOPER_GUIDE.md`](docs/DEVELOPER_GUIDE.md)** — Hands-on Go 1.27.5+ software engineering playbook (Linux-only local setup, standalone modules with `GOWORK=off` & optional local `go.work`, canonical microservice anatomy, `libs/*` usage incl. `libs/crypto`, compulsory documentation per [ADR-0014](docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), PostgreSQL 19+ / encrypted SQLite persistence, security/WebSockets, testing, profiling, and release workflows).
- **[`docs/GO_UPGRADE_CHECKLIST.md`](docs/GO_UPGRADE_CHECKLIST.md)** — Canonical semi-annual (February/August) and security Go toolchain upgrade checklist across all `libs/*/go.mod`, `services/*/go.mod`, `Dockerfile`s, `Makefile`, Qodana/golangci-lint configs, PQ stdlib regression tests, and CI workflows.
- **[`docs/ROADMAP.md`](docs/ROADMAP.md)** — High-level project roadmap, Phase 1 & Phase 2 Kanban/Scrum Task Boards, and GitHub issue triage.
- **[`docs/SETUP.md`](docs/SETUP.md)** — End-to-end 9-stage Setup & Bootstrap guide for local Linux dev/test and Azure AKS clouds ([ADR-0017](docs/architecture/ADR-0017-system-setup-and-bootstrap-process.md)).
- **[`docs/Concept.md`](docs/Concept.md)** — Domain model, character lifecycle, genetics/simulation rules, microservice catalog, persistence strategy, and AKS deployment design.
- **[`docs/BIOLOGY_SCIENTIST_GUIDE.md`](docs/BIOLOGY_SCIENTIST_GUIDE.md)** — Authoritative biologist-language scientific guide covering biological grounds, deterministic stochastic execution, biostatistical estimators, statistical value/confounders, and in-app Research Change Requests (`/science/change-requests*`) phased across Phases 1–5.
- **[`docs/architecture/`](docs/architecture/)** — Architecture Decision Records ([ADR-0001](docs/architecture/ADR-0001-minimum-postgresql-version.md) through [ADR-0027](docs/architecture/ADR-0027-fractioned-character-life-segments-and-standalone-timeline-semantics.md), including [ADR-0022](docs/architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md) WebSocket Classification, [ADR-0023](docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md) Linux-Only Binaries Policy, [ADR-0024](docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) Quantum-Safe Cryptography, Encryption at Rest & Column-/Field-Level Encryption Across All PostgreSQL 19+ & SQLite Schemas, [ADR-0025](docs/architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md) European GDPR Compliance & User Data-Subject Rights Architecture, [ADR-0026](docs/architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md) In-Game Currency "Love Pound" & "Love pennies", Reproductive Pricing, Child Support & Role-Play Economy, and [ADR-0027](docs/architecture/ADR-0027-fractioned-character-life-segments-and-standalone-timeline-semantics.md) Fractioned Character Life Segments, Fixed-`T_sim` Non-Aging Standalone Runs & Irreversible Post-Death Gap Decisions).
- **[`AGENTS.md`](AGENTS.md)** — Coding standards, domain invariants, linter policies, and shared library rules (applies to both human contributors and AI coding agents).

---

## How to Propose Changes

Before starting substantial work, search existing [GitHub Issues](https://github.com/ladrost/princesspink/issues) and [Pull Requests](https://github.com/ladrost/princesspink/pulls) to avoid duplicate effort and align on design early.

### Reporting Bugs

Open a GitHub issue with:

- A clear, concise title and description of the problem.
- Minimal steps to reproduce, including expected vs. actual behavior.
- Affected module/service name and its `VERSION` (or Git commit SHA).
- Environment details (`go version`, Linux distribution/runtime & architecture [`linux/amd64` or `linux/arm64` — native Linux, Linux container, or Windows WSL2; native Windows and macOS binaries are unsupported per [ADR-0023](docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)], Docker/PostgreSQL versions if applicable).
- Relevant logs, stack traces, or failing test output—**redacted of any secrets, tokens, or PII**.

### Reporting Security Vulnerabilities

**Do not open a public issue or pull request for security vulnerabilities.** Follow the private reporting process in [`SECURITY.md`](SECURITY.md) using GitHub Private Vulnerability Reporting.

### Proposing Features & Scientific Models

Open a GitHub issue before submitting large pull requests. Please describe:

- The motivation and how the proposal aligns with [`docs/Concept.md`](docs/Concept.md) and the phased roadmap.
- Confirmation of compliance with the **zero-violence, zero-nudity** policy.
- For biological or statistical models: scientific rationale (citing peer-reviewed DOIs/PMIDs aligned with [`docs/BIOLOGY_SCIENTIST_GUIDE.md`](docs/BIOLOGY_SCIENTIST_GUIDE.md); `SCIENTIST` users can also propose literature-backed model updates directly inside the authenticated `/science/change-requests*` Scientist Area once Phase 4 launches), expected statistical invariants (to be verified with fixed-seed `//go:build simulation` tests), and how parameters are stored in `ML-DSA-65`-signed versioned read-only SQLite reference datasets or `GROUP.simulation_config` JSONB rather than hardcoded magic numbers.
- Impact on internal gRPC/Protobuf contracts (`libs/proto`) or database schemas.

### Proposing Architectural Changes (ADRs)

Significant architectural decisions—such as introducing a new shared library, changing infrastructure baselines, altering inter-service communication patterns, or proposing an exception to an existing decision (including the Go-only policy in [ADR-0011](docs/architecture/ADR-0011-go-as-sole-programming-language.md))—must be discussed in an issue and documented as an **Architecture Decision Record (ADR)** under `docs/architecture/`:

1. Follow the existing sequential naming convention: `docs/architecture/ADR-XXXX-<short-kebab-title>.md`.
2. Mirror the structure of existing ADRs (`Status`, `Date`, `Deciders`, `Related Documents`, `Context`, `Decision`, `Options Considered`, `Rationale & Alignment with PrincessPink Requirements`, `Consequences`).
3. Update cross-references in [`README.md`](README.md), [`docs/Concept.md`](docs/Concept.md), and [`AGENTS.md`](AGENTS.md) in the same pull request, and record newly accepted ADRs under `## [Unreleased]` in root [`CHANGELOG.md`](CHANGELOG.md).

---

## Setting Up Your Local Development Environment

### Prerequisites

#### Required

- **Linux Execution Environment (`linux/amd64` or `linux/arm64`) — [ADR-0023](docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md):** PrincessPink builds, tests, publishes, and uses **Linux binaries only** across Development (`Dev`), Testing (`Test`), and Production (`Prod`). **Windows and macOS binaries are neither published, tested, nor used.** Native Linux is the primary contributor environment; contributors on Windows or macOS workstations **must** run builds, tests, and local stacks inside a Linux environment (a **Linux Dev Container / Docker Linux container**, a **Linux VM**, or Windows **WSL2** running Linux).
- **[Go](https://go.dev/) 1.27.5+** — All standalone `go.mod` files enforce `go 1.27.5` and CI enforces `GO_VERSION: '1.27.5'` with `GOWORK=off` (`go.work` is gitignored and optional for local development via `make work-use`). Per [ADR-0011](docs/architecture/ADR-0011-go-as-sole-programming-language.md), Go is the **sole programming language** for PrincessPink. Follow [`docs/GO_UPGRADE_CHECKLIST.md`](docs/GO_UPGRADE_CHECKLIST.md) (and [`.github/ISSUE_TEMPLATE/go_upgrade.md`](.github/ISSUE_TEMPLATE/go_upgrade.md)) for scheduled February/August or security toolchain upgrades.
- **[Git](https://git-scm.com/)**
- **GNU `make` & Bash** — The root [`Makefile`](Makefile) uses `bash` (`-euo pipefail`), pins `GOOS := linux`, rejects non-Linux `GOOS` and container `PLATFORMS` overrides, and requires a Linux host for tests/benchmarks ([ADR-0008](docs/architecture/ADR-0008-multi-module-makefile-build-automation.md), [ADR-0023](docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)).

#### Optional (Needed for Phase 1+ Integration, Containers & Extended Static Analysis)

- **[Docker](https://www.docker.com/) (with Docker Compose)** — Required for Testcontainers integration tests (`make test-integration`), container image builds (`make docker-build`), and local stacks (`make dev-up` / `make dev-down`).
- **[PostgreSQL](https://www.postgresql.org/) 19+** — Minimum supported major version ([ADR-0001](docs/architecture/ADR-0001-minimum-postgresql-version.md)), required for native `uuidv7()`, `RETURNING OLD, NEW`, `REPACK (CONCURRENTLY)`, and `ON CONFLICT DO SELECT`. Using Docker (`postgres:19-alpine`) is recommended for local/CI parity. Use PG 19 auto-scaling `io_method = worker` (`io_min_workers`/`io_max_workers`); do not supply removed PG 18 `io_workers` or enable `io_uring` (unsupported on Azure Database for PostgreSQL Flexible Server).
- **[JetBrains Qodana CLI](https://www.jetbrains.com/help/qodana/quick-start.html#quickstart-prerequisites-qodana-cli)** (installed via `make tools-qodana`, or JetBrains GoLand `Tools | Qodana`) — Runs `qodana-go` in native mode using root [`qodana.yaml`](qodana.yaml) via `make qodana` (**do not** install with `go install github.com/JetBrains/qodana-cli@latest`, which installs obsolete `v1.1.1` `qodana-cli` without native mode or `--only-directory`).
- **[Trivy](https://trivy.dev/)** — Container vulnerability scanning (`make docker-scan`).
- **`kubectl` / `kind` / `k3d`** — Local Kubernetes cluster validation for AKS manifests.

### Clone & Fork Workflow

1. Fork [`ladrost/princesspink`](https://github.com/ladrost/princesspink) on GitHub.
2. Clone your fork and configure the `upstream` remote:

   ```bash
   git clone https://github.com/<your-username>/princesspink.git
   cd princesspink
   git remote add upstream https://github.com/ladrost/princesspink.git
   ```

3. Keep your local `main` branch synchronized before creating a feature branch:

   ```bash
   git fetch upstream
   git checkout main
   git merge --ff-only upstream/main
   git checkout -b <issue-number>-<short-description>
   ```

### Installing Developer Tooling

Inspect all available build, test, lint, and release targets:

```bash
make help
```

Install the core Go developer tools (`goimports`, `govulncheck`, `golangci-lint` v2, `gosec`, and `buf`), and optionally install the pinned, SHA-256-verified Linux Qodana CLI (`v2026.3.2`):

```bash
make tools
make tools-qodana   # Optional: installs pinned Linux `qodana` (do not use `go install ...qodana-cli@latest`)
```

Ensure `$(go env GOPATH)/bin` is on your `PATH` so `goimports`, `golangci-lint`, `gosec`, `govulncheck`, `buf`, and `qodana` are discoverable directly in your shell (`Makefile` also appends `$(go env GOBIN)` / `$(go env GOPATH)/bin` and `~/.local/bin` automatically).

### Working with the Go Multi-Module Repository (Optional Local `go.work`)

PrincessPink uses a **Go multi-module layout** with **no root `go.mod`**, and **`go.work` / `go.work.sum` are gitignored** ([`.gitignore`](.gitignore)) so CI validates every module independently with `GOWORK=off`:

- `libs/<module>/` — Shared platform libraries (`logging`, `telemetry`, `proto`, `config`, `uuid`, and quantum-safe `crypto`). Keep them small, well-tested, and free of service-specific business logic.
- `services/<service-name>/` — Independently buildable, deployable, and semantically versioned Go microservices.

Whenever you add a new module or change dependencies across modules:

```bash
# Optional: initialize or update your local gitignored go.work for cross-module IDE editing
make work-use
make work-sync

# Download and verify standalone module checksums (also invoked by Qodana bootstrap)
make deps

# Tidy go.mod and go.sum across all modules (or one service)
make tidy
make tidy SERVICE=user-admin

# Verify CI-parity standalone module resolution (no go.work reliance)
GOWORK=off make check
```

> **Tip (`MODULE=<path>` / `SERVICE=<name>` scoping):** Most `Makefile` targets run across all workspace modules by default and accept `MODULE=<libs/name|services/name>` (e.g., `make check MODULE=libs/uuid`) or shorthand `SERVICE=<service-name>` (e.g., `make test-race SERVICE=user-admin`, `make build SERVICE=sim-gamete-surface`) to scope execution to a single module for fast inner-loop development.

### Scaffolding a New Microservice or Shared Library

Every new microservice under `services/<service-name>/` (and shared platform library under `libs/<name>/`) must follow the canonical workspace layout and documentation templates under [`docs/templates/`](docs/templates/README.md) so it automatically integrates with the root [`Makefile`](Makefile) and CI workflows ([ADR-0008](docs/architecture/ADR-0008-multi-module-makefile-build-automation.md), [ADR-0009](docs/architecture/ADR-0009-github-actions-ci-cd.md), [ADR-0014](docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)):

```text
services/<service-name>/
├── go.mod                      # Standalone Go module (go 1.27.5)
├── go.sum
├── LICENSE                     # Exact copy of root BSD-3-Clause LICENSE (for Qodana License Audit)
├── VERSION                     # Independent SemVer file (e.g., 0.1.0)
├── README.md                   # From docs/templates/service-README.md (ADR-0014)
├── CHANGELOG.md                # From docs/templates/service-CHANGELOG.md (Keep a Changelog + SemVer)
├── Dockerfile                  # Multi-stage CGO_ENABLED=0 build -> non-root distroless/static
├── cmd/<service-name>/main.go  # Entry point (or cmd/server/main.go) with SPDX header, command doc & Version/Commit/BuildDate
└── internal/                   # Service-private domain, handler, storage, and adapter packages (each with doc.go for multi-file packages)
```

For new shared libraries under `libs/<name>/`, instantiate `README.md` and `CHANGELOG.md` from [`docs/templates/lib-README.md`](docs/templates/lib-README.md) and [`docs/templates/lib-CHANGELOG.md`](docs/templates/lib-CHANGELOG.md) alongside `go.mod`, `LICENSE`, `VERSION`, `doc.go`, and runnable `Example*` tests. After creating the module, optionally run `make work-use && make work-sync` for your local gitignored `go.work`, and verify standalone resolution with `GOWORK=off make check SERVICE=<service-name>` (or `MODULE=libs/<name>`).

### Local Configuration & Secrets

- Microservices load operational settings through `libs/config` (`config.Load[T](ctx)`) with fail-fast validation and `*_FILE` secret indirection ([ADR-0006](docs/architecture/ADR-0006-shared-configuration-library.md)).
- Never commit `.env` files or local setup secret directories (`.local/`, both ignored in [`.gitignore`](.gitignore)), private keys, certificates, or real credentials.
- For the complete local Linux runtime stack (`make dev-up`, `make setup-local`, `make setup-verify`, `make setup-reset-local`) and Azure AKS cloud bootstrap stages, see [`docs/SETUP.md`](docs/SETUP.md) and [ADR-0017](docs/architecture/ADR-0017-system-setup-and-bootstrap-process.md).
- Use synthetic test credentials and dummy data in unit and integration tests.

---

## Running Tests, Linters & Quality Gates

Always use the root [`Makefile`](Makefile) targets so your local validation matches GitHub Actions CI ([ADR-0008](docs/architecture/ADR-0008-multi-module-makefile-build-automation.md), [ADR-0009](docs/architecture/ADR-0009-github-actions-ci-cd.md)).

### Quick Reference (`Makefile`)

| Command | Description |
| :--- | :--- |
| `make check` | Full CI quality gate: `fmt-check`, `goimports-check`, `vet`, `lint`, `gosec`, `test-gate` (`test-cover` 70%–90% on `services/*`, `test-race` on `libs/*` & `tools/*`), and `vuln`. |
| `make check MODULE=<path>` | Run the full CI quality gate scoped to a single shared library or microservice (e.g., `MODULE=libs/uuid`). |
| `make check SERVICE=<name>` | Run the full CI quality gate scoped to a single microservice (shorthand for `MODULE=services/<name>`). |
| `make fmt` / `make fmt-check` | Format Go files with `gofmt -s -w` / verify formatting without modifying files. |
| `make goimports` / `make goimports-check` | Organize Go imports (`-local github.com/ladrost/princesspink`) & format non-generated files / verify imports without modifying files. |
| `make vet` | Run `go vet ./...` across target modules. |
| `make lint` | Run `golangci-lint` (v2) with root [`.golangci.yml`](.golangci.yml) across target modules (enforces compulsory documentation per [ADR-0014](docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)). |
| `make gosec` | Run standalone `gosec` Go security static analysis across target modules (`-exclude-generated -nosec-require-rules -nosec-require-justification`). |
| `make doc` | Render Go package documentation and executable examples via `go doc -all -ex`. |
| `make qodana` | Run JetBrains Qodana Go static analysis ([`qodana.yaml`](qodana.yaml), `--fail-threshold 0`, including Go doc inspections). |
| `make vuln` | Run `govulncheck ./...` to detect reachable known Go vulnerabilities. |
| `make test` | Run standard Go unit tests (`go test ./...`). |
| `make test-race` | Run tests with the race detector and caching disabled (`go test -race -count=1 ./...`). |
| `make test-cover` | Generate atomic coverage profiles and HTML reports in `.coverage/`. |
| `make test-sim` | Run deterministic fixed-seed simulation cohort tests (`-race -count=1 -tags=simulation`). |
| `make test-integration` | Run containerized Testcontainers integration tests (`-race -count=1 -tags=integration`). |
| `make bench` | Run Go benchmarks with allocation metrics (`-bench=. -benchmem`). |
| `make build` / `make build-linux` | Build static **Linux** binaries into `bin/` (`GOOS := linux`, `CGO_ENABLED=0`, `-trimpath`, embedded `-ldflags` version metadata; rejects Windows/macOS `GOOS` per [ADR-0023](docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)). |
| `make proto-lint` / `make proto-breaking` / `make proto-gen` / `make proto-gen-check` | Validate, generate, and verify zero uncommitted diffs for gRPC/Protobuf code under `libs/proto/` using `buf`. |
| `make versions` | List all discovered `libs/*` and `services/*` modules, validate single-line SemVer `VERSION` files, and print expected Git tag prefixes. |
| `make tag MODULE=libs/<name>` / `make tag SERVICE=<name>` | Create an annotated SemVer-validated Git tag (`libs/<name>/v<VERSION>` for shared libraries, or `<service>/v<VERSION>` for microservices). |
| `make docker-build` / `make docker-scan` | Build versioned service images and scan for `HIGH`/`CRITICAL` CVEs with Trivy. |
| `make clean` | Remove build binaries (`bin/`) and coverage artifacts (`.coverage/`). |

*(All six shared platform libraries under `libs/`—`config`, `crypto`, `logging`, `proto`, `telemetry`, and `uuid`—and `services/user-admin` are validated independently with `GOWORK=off` by `make check`, `make doc`, `make versions`, and `.github/workflows/ci.yml`, and the local Linux backing stack runs via `make dev-up` / `make dev-down` [`deploy/local/README.md`](deploy/local/README.md).)*

### Layered Testing Strategy

PrincessPink uses a layered testing model ([`docs/Concept.md`](docs/Concept.md#72-testing-strategy)) executing **strictly Linux binaries** on Linux developer environments and Linux-only GitHub Actions runners (`ubuntu-latest`; Windows and macOS binaries are never built or tested per [ADR-0023](docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)):

1. **Unit Tests (`make test`, `make test-race`):**
   - Write idiomatic, table-driven Go tests (`t.Run`) covering core logic, biological formulas, validation, RBAC authorization, and negative/edge cases.
   - Always run with the race detector (`make test-race`) before opening a PR.
   - Use `t.Parallel()` where tests are independent, and avoid sleeping on wall-clock timers (inject clocks/tickers where needed).
2. **Deterministic Simulation Tests (`make test-sim`):**
   - Guard statistical and cohort tests with `//go:build simulation`.
   - Use explicit fixed PRNG seeds (`math/rand/v2`) derived deterministically so Mendelian inheritance ratios (ABO/RhD, ~50/50 sex ratio), fertility bounds, health trajectories, and medication modifiers are 100% reproducible in CI.
3. **Integration Tests (`make test-integration`):**
   - Guard database and broker tests with `//go:build integration`.
   - Use Testcontainers with **`postgres:19-alpine`** ([ADR-0001](docs/architecture/ADR-0001-minimum-postgresql-version.md)) and **NATS JetStream** to verify migrations, `uuidv7()`, `RETURNING OLD, NEW` encrypted audit trails, `ADR-0024` column-/field-level AEAD, RBAC boundaries, and transactional outbox event flows.
4. **Benchmarks (`make bench`):**
   - Add benchmarks for allocation-sensitive paths such as gamete generation (`sim-egg-reserve`, `sim-ejaculation`), sperm-race scoring (`sim-sperm-race`), and high-fan-out sheet aggregation (`sheet-aggregator`).

**Test Integrity Policy:** Never disable, skip, or weaken assertions on failing tests, and never introduce fake stubs to bypass failures. Investigate and fix the root cause.

### Protobuf Contracts (`libs/proto`)

All internal synchronous gRPC RPCs and NATS JetStream event schemas live under `libs/proto/` and are governed by `buf` ([ADR-0005](docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md)):

- Evolve `v1` contracts **additively only**. Never renumber, retype, or remove existing fields without reserving names/numbers; introduce `v2` for breaking changes.
- Provide leading comments on every service, RPC, message, field, enum, enum value, and oneof—enforced by Buf's `COMMENTS` lint category ([ADR-0005](docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md), [ADR-0014](docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)).
- Whenever you modify `.proto` files, run:

  ```bash
  make proto-lint
  make proto-breaking
  make proto-gen
  make proto-gen-check
  ```

- Commit the regenerated Go files under `libs/proto/gen/go/`. CI rejects pull requests with uncommitted or stale generated bindings.

### Static Analysis & Security Scans

Before requesting review, run:

```bash
make check
```

JetBrains Qodana (`qodana.yaml`, `failThreshold: 0`) runs automatically on Linux CI in `.github/workflows/ci.yml`. To run it locally (including from AI assistants such as JetBrains Junie), install the pinned Linux CLI via `make tools-qodana`, save your Qodana Cloud project token to gitignored `.local/secrets/qodana-token` (`chmod 600`, or export `QODANA_TOKEN` in your shell; see [`docs/DEVELOPER_GUIDE.md` §9.3](docs/DEVELOPER_GUIDE.md#93-static-analysis-linting--security-gates-golangciyml-qodanayaml)), and run:

```bash
make qodana
```

Fix warnings reported by `golangci-lint` (configured in root [`.golangci.yml`](.golangci.yml)), `gosec` (`make gosec`), `go vet`, and Qodana ([`qodana.yaml`](qodana.yaml)) at their root cause—including all compulsory Go doc comment, SPDX header, and testable-example checks ([ADR-0014](docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)). Bare `//nolint`, `//revive:disable`, `// #nosec`, or `//noinspection` directives are forbidden (`nolintlint`, `revive`, and `make gosec` `-nosec-require-rules`/`-nosec-require-justification` require a specific linter/rule name and a clear justification for any unavoidable false positive).

---

## Go Coding Standards & Architectural Guidelines

### Idiomatic Go & Pure-Go Discipline

- Follow [Effective Go](https://go.dev/doc/effective_go) and [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments).
- Format all Go source files with `gofmt -s` (`make fmt`) and organize imports with `goimports -local github.com/ladrost/princesspink` (`make goimports`). Group imports cleanly: standard library, third-party packages, and workspace/internal packages.
- Follow all compulsory Go and Open-Source source code documentation rules in [Source Code Documentation (Compulsory — ADR-0014)](#source-code-documentation-compulsory--adr-0014).
- Prefer simple, readable control flow with early returns over deep nesting; avoid premature abstraction and unnecessary reflection.
- Define small, focused interfaces **at the consumer side** rather than preemptively in implementation packages.
- Avoid package-level mutable globals; inject dependencies explicitly through `New...` constructors.
- Keep `internal/` packages private to their owning module.
- **Pure-Go & Linux-Only Builds (`GOOS=linux`, `CGO_ENABLED=0`):** Per [ADR-0011](docs/architecture/ADR-0011-go-as-sole-programming-language.md) and [ADR-0023](docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md), avoid dependencies that require CGo (for SQLite, prefer pure-Go `modernc.org/sqlite`) and target **Linux binaries exclusively** (`linux/amd64` and `linux/arm64`) for `distroless/static` containers across Dev, Test, and Prod—never add Windows/macOS build targets, CI runners, release archives, or `*_windows.go`/`*_darwin.go` OS-compatibility code.

### Source Code Documentation (Compulsory — ADR-0014)

Source code documentation following [Go Doc Comments](https://go.dev/doc/comment) and open-source best practices is **compulsory** for both human contributors and AI coding assistants ([ADR-0014](docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)) and is enforced automatically by root [`.golangci.yml`](.golangci.yml), [`qodana.yaml`](qodana.yaml), `gofmt -s`, `go test`, and `buf lint`:

- **SPDX License Header:** Start every authored, non-generated Go source file on line 1 with `// SPDX-License-Identifier: BSD-3-Clause` (matching [`LICENSE`](LICENSE)), separated by a blank line from any `//go:build` constraint and from the `// Package <name>` comment so license headers never appear in `go doc` / `pkg.go.dev`.
- **Package Comments (`doc.go`):** Every Go package (`libs/*`, exported packages, and `internal/*` packages) must have a single canonical package comment starting with `// Package <name> ...` (in a dedicated `doc.go` for multi-file packages). Every `cmd/<service>/main.go` entry point must carry a concise command overview comment.
- **Exported Declarations:** Document every exported `type`, `func`, method, `const` (or grouped `const`/`var` block), and `var` with a complete-sentence Go doc comment directly above the declaration starting with the **exact symbol name** and ending with a **period (`.`)**. Document units (`_cm`, `_kg`, `_bpm`, `_minutes`), valid ranges, concurrency safety, zero-value behavior, and sentinel/typed errors (`errors.Is`/`errors.As`) on exported structs, fields, and interfaces.
- **Go 1.19+ Doc Comment Syntax & Deprecations:** Use `go/doc/comment` syntax (`# Headings`, lists, indented code blocks, `[Symbol]` / `[pkg.Symbol]` doc links, and `[Label]: URL` definitions with zero unused links) formatted by `gofmt -s`; do not use raw HTML or Markdown-only formatting (`**bold**`, triple backticks) inside Go doc comments. Use `Deprecated: Use [Replacement] instead.` for deprecated APIs.
- **Runnable `Example` Functions (`*_test.go`):** Shared library packages under `libs/` (and reusable exported APIs) must provide runnable `Example*` functions with `// Output:` assertions so `go test` validates examples continuously and `make doc` renders them cleanly.
- **Per-Module & Per-Service `README.md` & `CHANGELOG.md`:** Every `libs/<module>/` and `services/<service>/` must include `README.md`, `CHANGELOG.md`, and `VERSION` instantiated from [`docs/templates/`](docs/templates/README.md) ([`service-README.md`](docs/templates/service-README.md) / [`service-CHANGELOG.md`](docs/templates/service-CHANGELOG.md) for microservices; [`lib-README.md`](docs/templates/lib-README.md) / [`lib-CHANGELOG.md`](docs/templates/lib-CHANGELOG.md) for shared libraries) summarizing purpose, owned schemas/SQLite stores, gRPC/HTTP/WebSocket/NATS contracts, Eco Modus tier, `libs/config` keys, local commands (`make check SERVICE=<name>`, `make doc SERVICE=<name>`), relevant ADRs, and Keep-a-Changelog release history (enforced automatically by `.github/workflows/ci.yml`).
- **Root Repository `CHANGELOG.md` (Milestone & Root-Scope Only):** Root [`CHANGELOG.md`](CHANGELOG.md) carries **no monolithic platform SemVer** until at least **Phase 4** in [`docs/ROADMAP.md`](docs/ROADMAP.md) is finished and signed off, and is updated **only** for Phase/Wave sign-offs, accepted ADRs, workspace Go toolchain baseline upgrades, cross-cutting root changes (`Makefile`, `.github/workflows/*`, `.golangci.yml`, `qodana.yaml`, `compose.yaml`, `deploy/local/`, `data/refdata/`), or refreshing its per-module changelog index when modules are added. Contributors **must not** edit root `CHANGELOG.md` in single-module feature/fix PRs, library releases, or Dependabot PRs—record component changes strictly in the affected module's own `CHANGELOG.md`.
- **High-Signal "Why" Comments & No Source-Code `TODO`s (No Bloat or Dead Code):** Use inline and unexported comments to explain *why*—scientific formulas and SQLite reference citations, PRNG seed derivations, `FOR UPDATE` / concurrency ownership, `REPLAY_IMMUTABLE` guards, and RBAC/mTLS boundaries. Never narrate obvious syntax, never commit commented-out code, and never add `TODO` / `FIXME` comments in source code—edit the relevant future task in [`docs/ROADMAP.md`](docs/ROADMAP.md) instead.
- **Non-Go Contracts & Schemas:** Document all `.proto` declarations with leading comments (`buf` `COMMENTS` category), OpenAPI specs (`docs/api/`), SQL migrations and PostgreSQL `COMMENT ON TABLE`/`COLUMN` metadata, `Makefile` `##` descriptions, Dockerfiles, and IaC/Helm configs.
- **Atomic Updates & Safety Hygiene:** Update doc comments, `Example*` tests, and `README.md` in the same PR as behavior or contract changes. Comments and examples must strictly follow the **zero-violence, zero-nudity** policy and contain zero secrets or PII.

```go
// SPDX-License-Identifier: BSD-3-Clause

// Package fertility computes age- and health-adjusted reproductive fertility scores.
//
// All biological curve constants are loaded from versioned read-only SQLite
// reference datasets rather than hardcoded magic numbers (see [docs/Concept.md]).
//
// [docs/Concept.md]: https://github.com/ladrost/princesspink/blob/main/docs/Concept.md
package fertility
```

### Context, Concurrency & Error Handling

- Pass `context.Context` as the first parameter of every function performing I/O, RPC, database access, messaging, or logging. Never store `context.Context` in structs.
- Enforce explicit timeouts/deadlines on all outbound HTTP, gRPC, database, and NATS calls.
- Use `golang.org/x/sync/errgroup` (`errgroup.WithContext`) for bounded parallel fan-out (such as `sheet-aggregator`), with graceful degradation for non-critical attributes.
- Bound CPU/memory-intensive operations (e.g., `Argon2id` password hashing) with explicit semaphores or worker pools.
- Ensure every goroutine has a deterministic cancellation path and close channels from the sender side only.
- Always close resources (`rows.Close()`, `resp.Body.Close()`, SQLite handles, files) and check close errors on write paths—implementing fast `/readyz` startup probes, low `pgxpool` `MinConns`, clean `SIGTERM` graceful drain (`http`/`gRPC`/NATS), and `PRAGMA wal_checkpoint(TRUNCATE)` + Blob lease flush for writable SQLite stores so services participate safely in **Eco Modus** scale-to-zero ([ADR-0018](docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)).
- Never silently discard errors (`_ = ...` is disallowed unless justified with a comment for benign cleanup).
- Wrap errors with operation context via `fmt.Errorf("operation: %w", err)` so callers can inspect chains with `errors.Is` and `errors.As`.
- Map domain errors cleanly to gRPC status codes or HTTP status codes at service boundaries without exposing internal SQL details, DSNs, secrets, or stack traces.

### Mandatory Shared Platform Libraries (`libs/`)

Use the shared platform libraries defined in our ADRs rather than introducing competing third-party frameworks:

| Library | ADR | Key Requirements |
| :--- | :--- | :--- |
| **`libs/logging`** | [ADR-0003](docs/architecture/ADR-0003-shared-logging-library.md) | Stdlib `log/slog` JSON logging only (no Zap/Zerolog). Always call `*Context` methods (`InfoContext`, `WarnContext`, `ErrorContext`). Never log PII, emails, credentials, tokens, DSNs, or raw chat bodies—log non-PII `user_uuid`. |
| **`libs/telemetry`** | [ADR-0004](docs/architecture/ADR-0004-shared-opentelemetry-observability.md) | Initialize once in `main()` via `telemetry.Init(ctx, cfg)` with bounded `Shutdown(ctx)`. Propagate W3C Trace Context across Gin, gRPC, and NATS. Name metrics `princesspink_<domain>_<metric>_<unit>` and **never** use unbounded IDs (`character_uuid`, `user_uuid`, `group_id`, `ejaculation_id`) as Prometheus labels. Expose `/healthz`, `/readyz`, and internal-only `/metrics`; use TLS 1.3 / mTLS for OTLP and `/metrics` in all cloud environments ([ADR-0012](docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)). |
| **`libs/proto`** | [ADR-0005](docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md) | `buf`-governed contracts, committed generated Go code, `grpcutil` factories with mandatory mTLS (TLS 1.3) in all cloud environments ([ADR-0012](docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)), and `grpc.health.v1.Health` on every gRPC server. |
| **`libs/config`** | [ADR-0006](docs/architecture/ADR-0006-shared-configuration-library.md) | Typed `config.Load[T](ctx)` with 11 reusable blocks (incl. `EncryptionConfig`), fail-fast cloud validation (PQ Hybrid TLS 1.3 `TLS_PQ_REQUIRED=true`, PG 19+ `io_min_workers`/`io_max_workers` rejecting `io_workers` & `io_uring`, rejecting plaintext/insecure transports per [ADR-0001](docs/architecture/ADR-0001-minimum-postgresql-version.md), [ADR-0012](docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md) & [ADR-0024](docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)), `*_FILE` secret/KEK indirection, and `config.Secret` redaction (no Viper or scattered `os.Getenv`). Never store scientific constants in env vars. |
| **`libs/uuid`** | [ADR-0007](docs/architecture/ADR-0007-shared-uuid-utilities.md) | RFC 9562 **UUIDv7** for all domain, event, outbox, and correlation IDs. Reject nil/malformed UUIDs at boundaries; build SQLite filenames strictly from validated canonical UUIDs. **Never** use UUIDs as security secrets—use `crypto/rand` (≥ 256 bits) hashed with `SHA-384`. |
| **`libs/crypto`** | [ADR-0024](docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) | Pure-Go 1.27.5 quantum-safe encryption: `ppenc1` AEAD (`AES-256-GCM`/`XChaCha20-Poly1305`) with mandatory row/column/JSON-pointer AAD, `HKDF-SHA-384` subkeys, 48-byte `HMAC-SHA-384` blind indexes, `SHA-384` opaque-token hashing, `hpke.MLKEM1024P384()` DEK wrapping, FIPS 204 `ML-DSA-65`/`87` JWS & SQLite manifest signatures, `ppenc-stream1` chunked Blob AEAD, and pure-Go `libs/crypto/sqlitevfs` encrypted pages & WAL (`CGO_ENABLED=0`). |

### Domain & Scientific Modeling Invariants

- **Immutable Identity, Fractioned Life Segments & Irreversible Post-Death Gap Decision ([ADR-0027](docs/architecture/ADR-0027-fractioned-character-life-segments-and-standalone-timeline-semantics.md)):** Characters receive an immutable `UUIDv7` at conception (`CONCEIVED` → `GESTATING` → `ALIVE` → `DECEASED`, including natural prenatal loss `CONCEIVED`/`GESTATING` → `DECEASED` via `sim-prenatal-loss`, with `date_of_birth` remaining null and `date_of_death` recorded) or at parentless character generation (`sim-character-generator` entering directly in `ALIVE` with `mother_uuid = null`, `father_uuid = null`, immutable `creation_source`, age-consistent biological bootstrapping, and conditional mortality `date_of_death > T_sim`). Diploid genome, biological `gender`, Mendelian ABO + RhD `blood_type`, and parent links are immutable. All dynamic attribute changes across a character's life are stored in append-only `CHARACTER_ATTRIBUTE_HISTORY` (`REVOKE UPDATE, DELETE`) alongside disjoint Group-driven simulated intervals in `CHARACTER_SIMULATED_SEGMENT` ($S(C)$, GiST non-overlap; `PLAYER_STANDALONE` runs execute strictly at fixed `T_sim` without aging either parent or writing segments) so characters can live across non-contiguous eras and reappear in new Groups running during `[date_of_birth, date_of_death)`. When a character hits natural `date_of_death` while earlier unsimulated gaps remain ($U(C) \neq \emptyset$), `date_of_death` locks permanently and `post_death_gap_decision` enters `PENDING` (deferred choice; gap starts held) until the owning Player enters the permanently irreversible decision (`LOCK_LIFE_FINAL` vs. `ALLOW_GAP_SIMULATION`) through an accessible **Attention Confirmation Dialog** sealed by a PostgreSQL `BEFORE UPDATE` trigger. Inside every simulated segment ($T_{\text{sim}} \in S(C)$) and across the entire lifespan once `life_simulation_status == COMPLETED`, manual Player/GM edits, non-pregnancy attributes, male attributes, and `date_of_death` can never change—already-simulated (`REPLAY_IMMUTABLE`) characters may only participate in new simulations and have additional children, with females strictly gated by biological-window validation (living & projected birth `< date_of_death`, post-ovulation / pre-climacterium, non-overlapping with recorded pregnancies & recovery periods including forward lookahead, canonical cycle/contraception state, and an unfertilized oocyte in her retained Egg-Reserve DB). When an already-simulated female conceives during reuse (`PREGNANCY.is_reappearance_pregnancy == true`)—or a standalone conception (`STANDALONE_GESTATION`/`STANDALONE_PRENATAL_LOSS`) or gap-initiated gestation crosses into a future non-pregnant segment—immutability does not apply to allow-listed pregnancy-driven maternal values across `[started_at_sim, recovery_end_sim]` (plus persistent `rh_sensitized` conversion if triggered), which simulation services write append-only with `pregnancy_id` precedence into her simulated life to keep it consistent.
- **Deterministic Stochasticity:** Seed every probabilistic biological step explicitly from `(group_id, sim_tick, event_id)` for `GROUP` simulations, `("standalone", simulation_run_id, simulated_at_sim)` for `PLAYER_STANDALONE` simulations, or explicit bootstrap seeds for `SYSTEM_SEED` using `math/rand/v2`, store scientific parameters in `ML-DSA-65` & `SHA-384`-signed read-only SQLite reference datasets or versioned `GROUP.simulation_config` JSONB, and stamp `service_version` on outputs and events.
- **Database & Event Atomicity:** Use parameterized queries exclusively with `pgx/v5` (zero SQL string concatenation), versioned SQL migrations, PostgreSQL 19 `RETURNING OLD, NEW` for atomic encrypted audit logs, `ON CONFLICT DO SELECT` for atomic upserts, `REPACK (CONCURRENTLY)` after online re-encryption, race-free `NPC_OWNERSHIP_CLAIM` transfers, and asynchronous `CHARACTER_TRANSFER` acceptance/GM-reversal transitions (guarded by `UNIQUE (character_id) WHERE status = 'PENDING'`, dual-acceptance & `OUTSIDE_GROUP` irreversibility `CHECK` constraints, `BEFORE UPDATE` immutability triggers, lazy `expires_at > NOW()` gates, and `FOR UPDATE` row locking), canonical-UUID-ordered `FOR UPDATE` pair locking (`ValidateSimulationPairAndTimelines` and `economy-service` double-entry wallet transfers), exact integer **Love pennies** (`1 Love Pound = 100 Love pennies`, zero floats, deferred zero-sum `economy.ledger_postings` triggers, signed `economy_reference_curves.sqlite`, Group-isolated GM grants, and non-violent child-support settlement per [ADR-0026](docs/architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md)), per-mother locking / temporal non-overlap checks for reappearance pregnancies, and a transactional encrypted outbox paired with idempotent NATS JetStream consumers.
- **Authorization, Sign-Up & Role Governance, Simulation Initiation Rules, Character Transfers, Lineage Redaction, Activation Authority, GM Role-Play Elements, 6-Page Public Surface, Static Website, Scientific Access & Gamification:** Enforce 4-role RBAC (`PLAYER` / `GAME_MASTER` / `SYSTEM_ADMIN` / `SCIENTIST`) and resource/group ownership checks at both gateway and backend services ([ADR-0010](docs/architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md), [ADR-0015](docs/architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)). Enforce **new-user sign-up and role-governance invariants**: public `/auth/sign-up` (`AuthService.Register`) accepts strictly **`PLAYER` or `SCIENTIST`** (typed `RegistrationRole`—never `GAME_MASTER` or `SYSTEM_ADMIN`), `PLAYER` → `GAME_MASTER` promotion occurs exclusively by requesting promotion from an existing active `GAME_MASTER` (except initial GM nomination by `SYSTEM_ADMIN` strictly when `active_gm_count == 0`), `SYSTEM_ADMIN` is provisioned strictly during initial system startup/setup (sealed in `user_admin.system_state`) with **hard single-role exclusivity** (may NOT hold `PLAYER`, `GAME_MASTER`, or `SCIENTIST`), and MFA-verified `SYSTEM_ADMIN` may revoke the `GAME_MASTER` role from a Player or ban users from the system with immediate `user.session.revoked` JWT/`wss://` termination. Enforce the **strict 6-page public webpage allow-list** (**Landing Page `/`, Imprint `/imprint`, Privacy Policy `/privacy`, Sign In `/auth/sign-in`, SignUp `/auth/sign-up`, Password Reset `/auth/password-reset`**) and default-deny login wall + explicit role permissions for every other microservice webpage including `/science/*`, `/sheets/lineage*`, `/sheets/transfers*`, `/account/gm-promotion`, `/gm/promotions`, and `/admin/*` ([ADR-0013](docs/architecture/ADR-0013-static-website-service-and-public-results-presentation.md)). Enforce strict read-only statistical confinement for **`SCIENTIST`** accounts (access strictly to k-anonymized `k >= 10` biological statistics computed by pure-Go `stats-*` services in `snet-statistics` over de-identified `stats.*` read models and rendered behind the login wall by `frontend-science`, with zero role-play, zero chat, zero character sheets, zero admin access, zero GM promotion, zero simulation starts, and aggregate-only audited exports per [ADR-0015](docs/architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)). Enforce all four simulation rules ([`docs/Concept.md` §2.10](docs/Concept.md#210-simulation-initiation-group-timeline-isolation--two-character-pair-rules)): (1) simulations within a Group may **only** be started by the managing Game Master; (2) Players may **only** start standalone simulations (`PLAYER_STANDALONE`) when owning BOTH the male and female characters, BOTH are not currently part of any Group, and the simulation's date and time lies strictly outside ALL `[entry_sim_date, exit_sim_date]` Group membership timelines of both characters; (3) both characters must be simultaneously alive and biologically fertile during the same time period (`T_sim`); and (4) every simulation strictly requires **1 `MALE` + 1 `FEMALE` (`participant_count == 2`, never >2 characters)** enforced structurally across DB schemas, Protobuf contracts, and UI. Only an MFA-verified `SYSTEM_ADMIN` may manage the built-in pure-Go Static Website Service (`frontend-website` + `website-service`: public Landing Page, Imprint, and Privacy Policy locked via DB `CHECK` constraint, plus authenticated role-gated custom static pages and native authenticated service-result portal views with allow-list HTML sanitization, CSP, `Cache-Control: private, no-store` on auth/authenticated routes, opt-in `community_visibility`, and zero third-party CMS like Ghost/WordPress/Drupal per [ADR-0013](docs/architecture/ADR-0013-static-website-service-and-public-results-presentation.md)) and user/role governance (`/admin/users/*`). Only the owning Player decides whether an owned character becomes active again; GMs may activate only unowned characters (`owner_user_id IS NULL`) as NPCs; Players may only enter a Group with a character alive during the Group's simulated period (`date_of_birth <= T_sim < date_of_death`), and when lacking one must either generate a new character (`PLAYER_GROUP_JOIN`) or claim ownership of an eligible unowned NPC (`NPC_OWNERSHIP_CLAIM`). Asynchronous Player-to-Player character transfers (`CHARACTER_TRANSFER`, [`docs/Concept.md` §2.11](docs/Concept.md#211-player-to-player-character-transfers-requestgift-async-expiration-reversibility--uiux)) require `REQUEST` or `GIFT` initiation, explicit dual Player acceptance strictly via logged-in UI/UX (`/sheets/transfers*`, zero unauthenticated magic links; `SYSTEM_ADMIN` and `SCIENTIST` denied), 1-week real-world UTC expiration prolongable up to 3× strictly by the initiating Player, managing-GM-only reversal strictly while the Group exists (`G.status != ARCHIVED`), and permanent non-reversibility once the Group ends or immediately upon dual acceptance outside Groups. Player character lineage and family-tree queries (`LineageService`, [`docs/Concept.md` §2.12](docs/Concept.md#212-player-character-lineage-interactive-family-tree-cross-owner-redaction--uiux)) require a logged-in `PLAYER` or `GAME_MASTER` viewing owned characters behind the login wall (`/sheets/lineage`, `/sheets/:id/lineage`, `/sheets/:id/children`; `SYSTEM_ADMIN` and `SCIENTIST` denied), render owned relatives as clickable navigation cards (`OwnedLineageNode`), strictly redact every non-owned relative server-side inside `character-registry` via compile-time Protobuf `oneof` (`RedactedLineageNode`) to ONLY `(uuid, name, date_of_birth)` with zero portrait fetches or hidden attributes, enforce per-`viewer_user_id` cache isolation with immediate ownership-change invalidation, honor `REALISTIC_FOG`, and bound PostgreSQL 19+ `WITH RECURSIVE ... CYCLE` traversals. GM-only Role-Play Elements (`sim-roleplay`: `ACCIDENTAL_PREMATURE_EJACULATION`, `BROKEN_CONDOM`, `FORGOTTEN_CONTRACEPTION_PILL`, `TIMED_FERTILE_WINDOW_ENCOUNTER`, GM-only `FEMALE_ORGASM` with mandatory `CLITORAL` vs. `VAGINAL` selection, plus extended biological RP events) must be strictly restricted to the Group's managing GM, audit-logged, bounded by read-only SQLite scientific curves, and must never contradict biological laws or mutate `REPLAY_IMMUTABLE` histories. Tabletop checks and `gamification-service` features (Lineage Chronicle, Genetic Discovery Codex, Milestones, Group Challenges) must never distort biological probabilities or character stats. Bound and audit-log all `LIVE_PRIMARY` GM adjustments and strictly reject mutations on `REPLAY_IMMUTABLE` characters.

### AI-Assisted Contributions

Contributors who use AI coding assistants (such as Junie, GitHub Copilot, or similar tools) are welcome, provided they:

1. Direct the assistant to follow [`AGENTS.md`](AGENTS.md) and the project's ADRs—including compulsory Go and Open-Source source code documentation ([ADR-0014](docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)).
2. Thoroughly review, understand, and verify every line of generated code, source comments/docstrings (ensuring accurate Go doc comments, SPDX headers, and high-signal "why" comments without redundant AI syntax narration or bare `//nolint` bypasses), documentation, and tests before opening a PR.
3. Run all relevant quality gates (`make check`, `make doc`, `make test-sim`, `make proto-lint`, etc.) locally and take full responsibility for the accuracy, security, and licensing compliance of the submitted changes.

---

## Pull Request & Code Review Standards

### Commit & Branch Guidelines

- Use clear, descriptive branch names (e.g., `42-add-user-admin-auth`, `feat/libs-logging`, `fix/sim-clock-pause`, `docs/adr-0012`).
- Write concise, meaningful commit messages in the imperative mood explaining *what* changed and *why*. Reference related issues (e.g., `Closes #42` or `Refs #42`).
- Keep pull requests focused on a single logical change; split unrelated refactors into separate PRs.

### Pull Request Checklist

Before marking a PR ready for review, confirm that:

- [ ] The PR links to the relevant GitHub issue(s) or ADR(s) and clearly explains the motivation, approach, and verification performed.
- [ ] All changes strictly uphold the **zero-violence, zero-nudity** Content & Safety Policy.
- [ ] `make check` passes cleanly on Linux (formatting, `goimports-check`, `go vet`, `golangci-lint` with root `.golangci.yml`, `gosec`, Linux `-race` unit tests including `Example*` tests & `70%–90%` service coverage, and `govulncheck`) and no Windows/macOS binary builds, runners, or OS-specific shims were introduced ([ADR-0023](docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)).
- [ ] Compulsory Go & Open-Source source code documentation ([ADR-0014](docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)) is complete and accurate (SPDX `BSD-3-Clause` headers, `doc.go` / package comments, Go doc comments on exported symbols, runnable `Example*` tests for `libs/`, module/service `README.md` & `CHANGELOG.md` matching [`docs/templates/`](docs/templates/README.md), `.proto` `COMMENTS`, high-signal "why" comments, and zero commented-out code or source-code `TODO`/`FIXME` comments—future work recorded in [`docs/ROADMAP.md`](docs/ROADMAP.md)).
- [ ] Additional applicable checks pass (`make doc`, `make test-sim`, `make test-integration`, `make proto-lint`, `make proto-breaking`, `make qodana`, `make docker-scan`).
- [ ] Regenerated files under `libs/proto/gen/go/` are committed if `.proto` definitions changed.
- [ ] Unit, edge-case, deterministic simulation, or integration tests are added/updated proportionally to the change.
- [ ] Documentation (`docs/Concept.md`, relevant ADRs in `docs/architecture/`, or `README.md`) is updated if architecture, contracts, or developer workflows changed; root [`CHANGELOG.md`](CHANGELOG.md) is left untouched for single-module PRs and updated only for accepted ADRs, Go baseline upgrades, Wave/Phase sign-offs, or cross-cutting root tooling/Compose/refdata changes.
- [ ] No secrets, `.env` files, build binaries (`bin/`), or coverage reports (`.coverage/`) are committed.

### What Reviewers Look For

Pull requests are reviewed against the following criteria:

1. **Domain & Policy Alignment:** Adherence to [`docs/Concept.md`](docs/Concept.md), ADRs, biological/RPG domain invariants, and the Content & Safety Policy.
2. **Go Quality & Maintainability:** Idiomatic Go style, clean API boundaries, proper error wrapping, race-free concurrency, context propagation, and bounded resource usage.
3. **Compulsory Source Code Documentation ([ADR-0014](docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)):** Valid SPDX `BSD-3-Clause` file headers, canonical `doc.go` / package docs, complete-sentence Go doc comments on all exported declarations (and non-obvious units/bounds/errors), runnable `Example*` tests for `libs/`, up-to-date module/service `README.md` & `CHANGELOG.md` (aligned with [`docs/templates/`](docs/templates/README.md)), `.proto` `COMMENTS` / SQL / OpenAPI descriptions, high-signal "why" comments (free of stale text, commented-out code, source-code `TODO`/`FIXME` comments, or noisy syntax narration), and zero unjustified `//nolint` / `//noinspection` bypasses.
4. **Security, Quantum-Safe Encryption, Cloud Networking, WebSocket Classification & Privacy:** Parameterized SQL, defense-in-depth RBAC/group ownership enforcement, safe UUID validation (especially for SQLite artifact paths), zero PII/secret leakage in logs/errors/metrics, private per-namespace subnet placement with zero public backend exposure, mandatory end-to-end **Post-Quantum Hybrid TLS 1.3 / mTLS** & **Disk + Column-/Field-Level AEAD Encryption (`libs/crypto`)** across all PostgreSQL 19+ and SQLite schemas ([ADR-0012](docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [ADR-0024](docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)), strict WebSocket classification ([ADR-0022](docs/architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md)), and pure-Go Linux-only static container compatibility ([ADR-0023](docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)).
5. **Contract & Observability Hygiene:** Backward-compatible Protobuf evolution, structured `slog` context logging, OpenTelemetry trace propagation, and low-cardinality Prometheus metric labels.
6. **Testing & Reproducibility:** Meaningful table-driven tests covering negative/edge cases, deterministic fixed-seed simulation tests where applicable, and zero flaky tests.

### Review Etiquette

- **For Authors:** Keep PRs reviewable in size, provide context for non-obvious design choices, respond constructively to every review comment, and push follow-up commits clearly during review.
- **For Reviewers:** Critique the code, not the author. Explain *why* a change is requested, distinguish blocking issues (correctness, security, policy, breaking contracts) from optional suggestions (`nit:`), and acknowledge good work.

---

## Independent Microservice Versioning & Releases

Every shared library under `libs/<name>/` and every microservice under `services/<service-name>/` maintains its own Semantic Version (`MAJOR.MINOR.PATCH`) in a single-line `VERSION` file rather than sharing a single platform version ([`docs/Concept.md`](docs/Concept.md#35-independent-microservice-versioning), [ADR-0008](docs/architecture/ADR-0008-multi-module-makefile-build-automation.md), [ADR-0009](docs/architecture/ADR-0009-github-actions-ci-cd.md), [`docs/DEVELOPER_GUIDE.md` §10.3](docs/DEVELOPER_GUIDE.md#103-github-actions-cicd-parity--independent-semver-releases)):

- **Shared libraries (`libs/<name>/VERSION`):** Released via annotated Go submodule-prefixed tags (`libs/<name>/v<VERSION>`, e.g., `libs/uuid/v0.1.0`) created by maintainers after merge via `make tag MODULE=libs/<name>` and pushed safely via `make tag-push MODULE=libs/<name>`, with release notes tracked in `libs/<name>/CHANGELOG.md`. Cross-module changes follow a two-PR workflow under `GOWORK=off` (land & tag the library PR first, then update consuming `go.mod` files to the tagged SemVer — never commit `replace` directives or `v0.0.0-` internal pseudo-versions). Published Go module tags recorded in `sum.golang.org` are permanently immutable — never delete or force-move a published tag; always bump `VERSION` to fix forward.
- **Microservices (`services/<service-name>/VERSION`):** Maintain release notes in `services/<service-name>/CHANGELOG.md` and do not create release Git tags (`<service>/v<VERSION>`) in feature PRs—maintainers create annotated scoped tags via `make tag SERVICE=<service-name>` after merge and push them one-by-one via `make tag-push` (never `git push --tags` or >3 tags in one push, as GitHub drops workflow triggers when >3 tags are pushed at once), triggering `.github/workflows/release-service.yml` to build, Trivy-scan, and publish Linux multi-arch container images to ACR (with `workflow_dispatch` `service=tagged` / `all` available for recovery).
- Inspect and validate all `libs/*`, `tools/*`, and `services/*` `VERSION` files anytime with `make versions`.
- **Root [`CHANGELOG.md`](CHANGELOG.md) Maintenance Cadence:** Because PrincessPink publishes no platform-wide SemVer prior to Phase 4+ sign-off ([`docs/Concept.md`](docs/Concept.md#35-independent-microservice-versioning)), maintainers record root-scoped changes (accepted ADRs, Go toolchain upgrades, CI/`Makefile`/Compose/`refdata` baseline updates) under `## [Unreleased]` in root `CHANGELOG.md`, promote them into a dated `## [Phase N — ...]` milestone heading at Wave/Phase sign-off, refresh its `Per-Module & Per-Service Changelogs` index as new modules land, and omit routine single-module bumps and `prepare-release.yml` cascades (tracked solely in each module's own `CHANGELOG.md`).

---

## License

By contributing to PrincessPink, you agree that your contributions will be licensed under the project's **[BSD 3-Clause License](LICENSE)**.
