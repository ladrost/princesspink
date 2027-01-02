# PrincessPink — Developer Guide

- **Status:** Authoritative Engineering Guide *(Phase 2 — Character Sheet, Chat, Static Website & Frontend MVP In Progress [`9/73` Done · Waves `2A` & `2B` Signed Off `2026-12-22` · Wave `2C` Next Up on `P2-10` `#174`]: Phase 1 Complete & Signed Off [`26/26` + `#133`] — `Makefile`, all 6 `libs/*` at SemVer `v0.1.3`–`v0.2.5`, `tools/refdata v0.1.1` + signed Phase 2 SQLite curves, `website-service v0.1.5`, `chat-world-registry v0.1.3`, `chat-service v0.1.4`, `character-registry v0.1.2`, `user-admin v0.2.0`, Linux CI/release/security workflows + Qodana, templates `#16`, Go upgrade checklist `#75`, and local 4-schema PG 19+ Compose foundation complete; active playbook across Phases 2–5)*
- **Last Updated:** 2027-01-02
- **License:** [BSD-3-Clause](../LICENSE)
- **Go Baseline:** Go **1.27.5+** (`go 1.27.5` in every standalone `go.mod`, `GO_VERSION: '1.27.5'`, `GOWORK=off` in CI; optional local gitignored `go.work` via `make work-use`, [`ADR-0011`](architecture/ADR-0011-go-as-sole-programming-language.md))
- **Target OS & Binaries:** **Linux binaries exclusively** (`GOOS=linux`, `CGO_ENABLED=0`, `linux/amd64` & `linux/arm64` across Dev, Test & Prod; [`ADR-0023`](architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **Authoritative References:** [`docs/Concept.md`](Concept.md), [`docs/domain/data-models.md`](domain/data-models.md), [`docs/api/README.md`](api/README.md), [`docs/architecture/system-context.md`](architecture/system-context.md), [`docs/architecture/c4-model.md`](architecture/c4-model.md), [`docs/SETUP.md`](SETUP.md), [`docs/ROADMAP.md`](ROADMAP.md), [`CONTRIBUTING.md`](../CONTRIBUTING.md), [`AGENTS.md`](../AGENTS.md), [`SECURITY.md`](../SECURITY.md), [`ADR-0001`](architecture/ADR-0001-minimum-postgresql-version.md)–[`ADR-0027`](architecture/ADR-0027-fractioned-character-life-segments-and-standalone-timeline-semantics.md)

---

## Table of Contents

- [1. Purpose, Audience & Documentation Map](#1-purpose-audience--documentation-map)
  - [1.1 How This Guide Complements Existing Docs](#11-how-this-guide-complements-existing-docs)
  - [1.2 Non-Negotiable Engineering & Content Safety Principles](#12-non-negotiable-engineering--content-safety-principles)
- [2. Engineering Environment & Local Linux Workflow](#2-engineering-environment--local-linux-workflow)
  - [2.1 Linux-Only Binaries Policy (`ADR-0023`) & Workstation Setup](#21-linux-only-binaries-policy-adr-0023--workstation-setup)
  - [2.2 Toolchain, Workspace (`go.work`) & IDE Setup](#22-toolchain-workspace-gowork--ide-setup)
  - [2.3 Local Stack & Idempotent Setup (`Makefile` + Docker Compose)](#23-local-stack--idempotent-setup-makefile--docker-compose)
  - [2.4 Regular Go Toolchain Upgrade Policy (`#75`)](#24-regular-go-toolchain-upgrade-policy-75)
- [3. Architecture & Multi-Module Workspace Anatomy](#3-architecture--multi-module-workspace-anatomy)
  - [3.1 Repository Layout & Module Boundaries (`libs/` vs. `services/`)](#31-repository-layout--module-boundaries-libs-vs-services)
  - [3.2 Monorepo Anti-Coupling Laws](#32-monorepo-anti-coupling-laws)
  - [3.3 Canonical Microservice Layout & Scaffolding Walkthrough](#33-canonical-microservice-layout--scaffolding-walkthrough)
  - [3.4 Canonical Entry Point (`main.go`) & Eco Modus Graceful Lifecycle (`SIGTERM`)](#34-canonical-entry-point-maingo--eco-modus-graceful-lifecycle-sigterm)
  - [3.5 Static Linux Container Packaging (`Dockerfile` & `distroless/static`)](#35-static-linux-container-packaging-dockerfile--distrolessstatic)
- [4. Idiomatic Go 1.27+ Software Engineering Standards](#4-idiomatic-go-127-software-engineering-standards)
  - [4.1 Pure-Go Discipline & Package Design](#41-pure-go-discipline--package-design)
  - [4.2 Consumer-Side Interfaces & Explicit Dependency Injection](#42-consumer-side-interfaces--explicit-dependency-injection)
  - [4.3 Error Handling, Sentinel/Typed Errors & Boundary Status Mapping](#43-error-handling-sentineltyped-errors--boundary-status-mapping)
  - [4.4 Context, Concurrency, Bounded Fan-Out (`errgroup`) & Resource Safety](#44-context-concurrency-bounded-fan-out-errgroup--resource-safety)
  - [4.5 Memory, Allocation & GC Discipline in Gamete/Simulation Loops](#45-memory-allocation--gc-discipline-in-gametesimulation-loops)
  - [4.6 Dependency & Open-Source Supply-Chain Governance](#46-dependency--open-source-supply-chain-governance)
- [5. Compulsory Source Code Documentation (`ADR-0014`)](#5-compulsory-source-code-documentation-adr-0014)
  - [5.1 SPDX License Headers, `doc.go` & Go 1.19+ Doc Comment Syntax](#51-spdx-license-headers-docgo--go-119-doc-comment-syntax)
  - [5.2 Documenting Exported APIs, Units, Concurrency, Errors & Deprecations](#52-documenting-exported-apis-units-concurrency-errors--deprecations)
  - [5.3 Runnable `Example*` Tests, Module `README.md` & `CHANGELOG.md`](#53-runnable-example-tests-module-readmemd--changelogmd)
  - [5.4 High-Signal "Why" Comments, No Source-Code `TODO`s & Non-Go Contracts](#54-high-signal-why-comments-no-source-code-todos--non-go-contracts)
- [6. Mandatory Shared Platform Libraries (`libs/*`)](#6-mandatory-shared-platform-libraries-libs)
  - [6.1 Structured Non-PII Logging (`libs/logging`, `ADR-0003`)](#61-structured-non-pii-logging-libslogging-adr-0003)
  - [6.2 OpenTelemetry Tracing, Metrics & Probes (`libs/telemetry`, `ADR-0004`)](#62-opentelemetry-tracing-metrics--probes-libstelemetry-adr-0004)
  - [6.3 gRPC, Protocol Buffers & `buf` Workflow (`libs/proto`, `ADR-0005`)](#63-grpc-protocol-buffers--buf-workflow-libsproto-adr-0005)
  - [6.4 Typed 12-Factor Configuration & Secrets (`libs/config`, `ADR-0006`)](#64-typed-12-factor-configuration--secrets-libsconfig-adr-0006)
  - [6.5 RFC 9562 UUIDv7 & Safe SQLite Filenames (`libs/uuid`, `ADR-0007`)](#65-rfc-9562-uuidv7--safe-sqlite-filenames-libsuuid-adr-0007)
  - [6.6 Quantum-Safe Cryptography, Encryption at Rest & Column/Field AEAD (`libs/crypto`, `ADR-0024`)](#66-quantum-safe-cryptography-encryption-at-rest--columnfield-aead-libscrypto-adr-0024)
- [7. Persistence, Events & Scientific Simulation Engineering](#7-persistence-events--scientific-simulation-engineering)
  - [7.1 PostgreSQL 19+ Engineering (`pgx/v5`, ≥3NF Acyclic Schemas, `RETURNING OLD, NEW`, `REPACK`)](#71-postgresql-19-engineering-pgxv5-3nf-acyclic-schemas-returning-old-new-repack)
  - [7.2 Transactional Outbox & Idempotent NATS JetStream Consumers](#72-transactional-outbox--idempotent-nats-jetstream-consumers)
  - [7.3 Pure-Go SQLite (`modernc.org/sqlite`): Encrypted Reference Curves & Gamete Artifacts](#73-pure-go-sqlite-moderncorgsqlite-encrypted-reference-curves--gamete-artifacts)
  - [7.4 Deterministic Stochasticity (`math/rand/v2`) & Scientific Traceability](#74-deterministic-stochasticity-mathrandv2--scientific-traceability)
  - [7.5 Critical Domain Invariants Every Developer Must Preserve](#75-critical-domain-invariants-every-developer-must-preserve)
- [8. Edge Web, Authentication, Security & WebSocket Engineering](#8-edge-web-authentication-security--websocket-engineering)
  - [8.1 Strict 6-Page Public Allow-List, Default-Deny Login Wall & RFC 9457 Errors](#81-strict-6-page-public-allow-list-default-deny-login-wall--rfc-9457-errors)
  - [8.2 Authentication, 4-Role RBAC & Defense-in-Depth Authorization](#82-authentication-4-role-rbac--defense-in-depth-authorization)
  - [8.3 WebSocket Engineering & Binary Classification (`ADR-0022`)](#83-websocket-engineering--binary-classification-adr-0022)
  - [8.4 Private Subnets, Quantum-Safe Cloud Encryption & Private SysAdmin Rules](#84-private-subnets-quantum-safe-cloud-encryption--private-sysadmin-rules)
- [9. Testing Pyramid, Static Analysis, Debugging & Profiling](#9-testing-pyramid-static-analysis-debugging--profiling)
  - [9.1 Layered Testing Strategy & Build Tags](#91-layered-testing-strategy--build-tags)
  - [9.2 Writing Clean, Race-Free, Reproducible Go Tests](#92-writing-clean-race-free-reproducible-go-tests)
  - [9.3 Static Analysis, Linting & Security Gates (`.golangci.yml`, `qodana.yaml`)](#93-static-analysis-linting--security-gates-golangciyml-qodanayaml)
  - [9.4 Debugging & Performance Profiling (`pprof`, `trace`, Delve, `benchstat`)](#94-debugging--performance-profiling-pprof-trace-delve-benchstat)
- [10. Open-Source Collaboration, CI/CD & Independent Releases](#10-open-source-collaboration-cicd--independent-releases)
  - [10.1 Contract-First Development & Pull Request Workflow](#101-contract-first-development--pull-request-workflow)
  - [10.2 Working Effectively With AI Coding Assistants](#102-working-effectively-with-ai-coding-assistants)
  - [10.3 GitHub Actions CI/CD Parity & Independent SemVer Releases](#103-github-actions-cicd-parity--independent-semver-releases)
  - [10.4 Pre-PR Developer Definition of Done Checklist](#104-pre-pr-developer-definition-of-done-checklist)

---

## 1. Purpose, Audience & Documentation Map

This Developer Guide is the **hands-on Go software engineering playbook** for human contributors and maintainers building **PrincessPink**—an open-source, scientific, population-level simulation of human reproduction and generational lineage presented through a pen-and-paper RPG interface, engineered exclusively in **Go 1.27+** ([`ADR-0011`](architecture/ADR-0011-go-as-sole-programming-language.md)).

It bridges high-level architectural specifications and everyday engineering execution by synthesizing:

1. **Modern Software Engineering Principles:** Domain-Driven Design (DDD) bounded contexts, clean/hexagonal microservice layering, contract-first API evolution, defense-in-depth security, fail-fast configuration, deterministic reproducibility, and observability-by-default.
2. **Go & Open-Source Community Best Practices:** [Effective Go](https://go.dev/doc/effective_go), [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments), [Go Doc Comments](https://go.dev/doc/comment), [Go Proverbs](https://go-proverbs.github.io/), REUSE/SPDX license hygiene, Semantic Versioning, Keep a Changelog, and transparent peer review.
3. **PrincessPink's Authoritative Architectural Rules:** Every constraint established in [`docs/Concept.md`](Concept.md), [`docs/domain/data-models.md`](domain/data-models.md), [`docs/api/README.md`](api/README.md), [`docs/architecture/c4-model.md`](architecture/c4-model.md), [`docs/SETUP.md`](SETUP.md), and [`ADR-0001`](architecture/ADR-0001-minimum-postgresql-version.md)–[`ADR-0027`](architecture/ADR-0027-fractioned-character-life-segments-and-standalone-timeline-semantics.md).

### 1.1 How This Guide Complements Existing Docs

PrincessPink avoids documentation drift by assigning every document a distinct responsibility. Consult the authoritative source for each topic rather than duplicating rules across files:

| Document | Primary Role | Read When You Need To… |
| :--- | :--- | :--- |
| **`docs/DEVELOPER_GUIDE.md`** *(this guide)* | **How to engineer Go code in PrincessPink** | Write, structure, document, test, profile, debug, and package Go `libs/*` and `services/*` idiomatically. |
| [`CONTRIBUTING.md`](../CONTRIBUTING.md) | **Open-source contribution & review process** | Report bugs, propose features/ADRs, fork/branch, follow review etiquette, and complete PR checklists. |
| [`docs/GO_UPGRADE_CHECKLIST.md`](GO_UPGRADE_CHECKLIST.md) | **Semi-annual & security Go upgrade playbook** | Execute February/August or security Go upgrades across standalone `go.mod`, `Dockerfile`s, tooling, PQ tests & CI. |
| [`AGENTS.md`](../AGENTS.md) | **Concise rulebook for AI coding agents & devs** | Direct AI assistants (Junie, Copilot, etc.) on hard architectural invariants and linter gates. |
| [`docs/Concept.md`](Concept.md) | **Domain & scientific specification** | Understand biological models, lifecycles, RPG rules, service catalog, and glossary terms. |
| [`docs/BIOLOGY_SCIENTIST_GUIDE.md`](BIOLOGY_SCIENTIST_GUIDE.md) | **Biologist-language guide & research change requests** | Review biological grounds, stochastic simulation & estimator math, statistical value/confounders, and `/science/change-requests*` across Phases 1–5. |
| [`docs/domain/data-models.md`](domain/data-models.md) | **Physical ≥3NF schemas & DDD boundaries** | Author SQL migrations, verify acyclic foreign-key trees, or inspect bounded-context ownership. |
| [`docs/api/README.md`](api/README.md) | **Contract-first OpenAPI, WebSocket & Protobuf specs** | Design HTTP routes, WebSocket frames (`ADR-0022`), gRPC services (`libs/proto`), or NATS events. |
| [`docs/architecture/system-context.md`](architecture/system-context.md) & [`c4-model.md`](architecture/c4-model.md) | **C4 Levels 1–4 architecture & infra blueprint** | Understand system boundaries, 14 private subnets, Eco Modus flows, and internal component diagrams. |
| [`docs/SETUP.md`](SETUP.md) | **9-stage setup & first-run bootstrap** | Bootstrap local Linux dev stacks (`make setup-local`) or provision Azure AKS environments (`ADR-0017`). |
| [`docs/ROADMAP.md`](ROADMAP.md) | **Phased milestones (Phases 0–5) & DoD** | See which modules belong to the current phase and check cross-phase exit gates. |
| [`CHANGELOG.md`](../CHANGELOG.md) | **Root milestone & root-tooling changelog** | Review Phase/Wave sign-offs, accepted ADRs, root CI/Compose/`refdata` changes, and links to per-module `CHANGELOG.md` files (no platform SemVer pre-Phase 4+). |
| [`SECURITY.md`](../SECURITY.md) & [`CODE_OF_CONDUCT.md`](../CODE_OF_CONDUCT.md) | **Security disclosure & community standards** | Report vulnerabilities privately or review Contributor Covenant v2.0 expectations. |

### 1.2 Non-Negotiable Engineering & Content Safety Principles

Every line of code, HTML/HTMX template, SVG graphic, SQL migration, `.proto` comment, seed dataset, and test fixture **must** uphold seven foundational laws:

1. **Zero Violence, Zero Gore & Zero Nudity ([`Concept.md` §1.3](Concept.md#13-non-negotiable-content--safety-principles)):** No combat mechanics, weapons, injury graphics, violent prose, nudity, or explicit adult content. Human biology and reproduction are modeled strictly through neutral clinical data, scientific curves, and tabletop attributes. Character artwork is limited exclusively to deterministic **head-and-shoulders comic-art face portraits** (`portrait-renderer` must **never** receive breast-size attributes per [`ADR-0021`](architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md)), with zero unmoderated image uploads.
2. **Go 1.27+ as Sole Programming Language ([`ADR-0011`](architecture/ADR-0011-go-as-sole-programming-language.md)):** Write all libraries, microservices, CLIs, frontend servers, scientific models, biostatistics calculators, and tests purely in Go (`CGO_ENABLED=0`). Never introduce Python, Rust, C++, Node.js/TypeScript SPA toolchains, or third-party CMS stacks (Ghost, WordPress, Drupal). Standard declarative formats (SQL, `.proto`, OpenAPI YAML, HTML/CSS/SVG/HTMX, Makefile, Dockerfiles, Helm/Terraform) remain normal.
3. **Linux Binaries Only Across Dev, Test & Prod ([`ADR-0023`](architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)):** Compile, test, package, and run strictly `GOOS=linux` (`linux/amd64` and `linux/arm64`). Never build, test, or release Windows or macOS binaries, and never commit `*_windows.go` or `*_darwin.go` shims. End-users enjoy PrincessPink purely in any modern browser on any OS ([`ADR-0022`](architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md)).
4. **Contract-First & Strictly Bounded Microservices:** Design OpenAPI/WebSocket/Protobuf contracts before writing handlers ([`docs/api/README.md`](api/README.md)), enforce single-writer per PostgreSQL schema with zero cross-schema foreign keys ([`docs/domain/data-models.md`](domain/data-models.md)), and keep every service independently versioned (`services/<svc>/VERSION`).
5. **Compulsory Documentation & Quality Gates ([`ADR-0014`](architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)):** Documentation is code. Every authored Go file carries `SPDX-License-Identifier: BSD-3-Clause`, every package has a `doc.go`, every exported symbol has a complete Go doc comment, every `libs/` package has runnable `Example*` tests, and bare `//nolint` / `//revive:disable` / `//noinspection` bypasses are forbidden.
6. **Zero-Trust Quantum-Safe Security & EU GDPR Privacy by Default ([`ADR-0010`](architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0012`](architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](architecture/ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`ADR-0025`](architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)):** Enforce the strict 6-page public allow-list, default-deny login wall, 4-role RBAC with `SYSTEM_ADMIN` single-role exclusivity, private 1:1 namespace-to-subnet isolation, end-to-end **Post-Quantum Hybrid TLS 1.3 / mTLS** (`SecP384r1MLKEM1024`/`X25519MLKEM768`, `ML-DSA-65`/`87` PKI & JWTs), **Double CMK Disk Encryption at Rest**, **Column-/Field-Level AEAD (`libs/crypto`)** + per-user `user_erasure_keys` GDPR crypto-shredding, unbundled Art. 7 consents (default `false`), Art. 8 boolean age attestation (never storing real birthdates), zero PII in logs/JWTs/events/metrics/`audit_logs`, automated Art. 5(1)(e) retention sweeping (`gdpr-sweep`), and k-anonymity (`k >= 10`) on biology statistics.
7. **Scientific Reproducibility & Eco Modus Readiness ([`ADR-0018`](architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)):** Use explicit deterministic PRNG seeds (`math/rand/v2`), store biological parameters exclusively in `ML-DSA-65` & `SHA-384`-verified read-only SQLite reference curves or versioned `GROUP.simulation_config` JSONB (never hardcoded magic constants or env vars), and design every service for `< 200 ms` cold start and clean `SIGTERM` graceful drain.

---

## 2. Engineering Environment & Local Linux Workflow

### 2.1 Linux-Only Binaries Policy (`ADR-0023`) & Workstation Setup

PrincessPink compiles and executes **Linux ELF binaries exclusively** in Development, Testing, and Production so local developer behavior matches GitHub Actions (`ubuntu-latest`) and Azure AKS production pods with zero OS-level drift (POSIX `SIGTERM` drain, `0600` secret file modes, case-sensitive canonical SQLite paths, SQLite WAL locking, Testcontainers networking, and `-race` execution).

Root [`Makefile`](../Makefile) enforces this mechanically:
- `GOOS := linux` is pinned; invoking `make build GOOS=windows` or `GOOS=darwin` fails immediately at parse time.
- `PLATFORMS ?= linux/amd64,linux/arm64` rejects any non-`linux/*` entry.
- `require-linux-host` guards `make test`, `make test-race`, `make test-cover`, `make test-sim`, `make test-integration`, and `make bench` so tests never execute as native Windows/macOS binaries.

| Contributor Host OS | Supported Local Development Environment |
| :--- | :--- |
| **Linux (`amd64` / `arm64`)** | Native Linux host directly (primary environment). |
| **Windows 11 / 10** | **WSL2** running a Linux distribution (e.g., Ubuntu) with Docker Desktop WSL2 integration, **or** a Linux Dev Container / Linux VM. |
| **macOS (Apple Silicon / Intel)** | A **Linux Dev Container** (Docker / OrbStack / Lima / Colima running `linux/arm64` natively at full speed without emulation) **or** a Linux VM. |

### 2.2 Toolchain, Workspace (`go.work`) & IDE Setup

#### Prerequisites (Inside Your Linux Environment)

| Tool | Required Version | Purpose |
| :--- | :--- | :--- |
| **Go** | **1.27.5+** (`go 1.27.5`, `GO_VERSION: '1.27.5'`, `GOWORK=off` in CI) | Compiler, native PQ stdlib (`crypto/mlkem`, `crypto/mldsa`, `crypto/hpke`, `crypto/hkdf`), `gofmt`, `go vet`, `go test`, `go doc`, `pprof` |
| **Git** | 2.38+ | Version control, branch workflow, scoped release tags |
| **GNU `make` & Bash** | GNU Make 4+, Bash 5+ | Canonical multi-module automation ([`Makefile`](../Makefile)) |
| **Go CLI tools (`make tools`)** | `goimports`, `golangci-lint` v2, `gosec`, `govulncheck`, `buf` | Three-group import formatting (`-local github.com/ladrost/princesspink`), linting (`.golangci.yml`), standalone security static analysis, CVE reachability, Protobuf lint/breaking/codegen |
| **Docker Engine + Compose** | Current stable *(Phase 1+)* | Local `postgres:19-alpine`, disk-encrypted NATS JetStream, Testcontainers, Linux OCI builds |
| **JetBrains Qodana CLI** | Optional *(recommended; pinned `v2026.3.2` via `make tools-qodana`)* | Cross-file GoLand static analysis & doc checks ([`qodana.yaml`](../qodana.yaml)) — **do not** use `go install github.com/JetBrains/qodana-cli@latest` (see [§9.3](#93-static-analysis-linting--security-gates-golangciyml-qodanayaml)) |
| **Trivy** | Optional *(Phase 1+)* | Container image vulnerability scanning (`HIGH`, `CRITICAL`) |
| **`kubectl` / `kind` / `k3d`** | Optional *(Phase 5)* | Local Kubernetes manifest, `NetworkPolicy`, and KEDA validation |

#### First-Time Bootstrap

```bash
# 1. Clone your fork and wire upstream (see CONTRIBUTING.md for fork details)
git clone https://github.com/<your-username>/princesspink.git
cd princesspink
git remote add upstream https://github.com/ladrost/princesspink.git

# 2. Discover all self-documented Makefile targets
make help

# 3. Install pinned Go developer tools (goimports, govulncheck, golangci-lint v2, gosec, buf)
make tools
export PATH="$(go env GOPATH)/bin:$PATH"

# 3b. Optional (recommended): install pinned Linux Qodana CLI (SHA-256 verified)
make tools-qodana

# 4. Run the full baseline quality gate
make check
make doc
```

> **Current Phase Note:** PrincessPink has completed **Phase 1 — Platform Foundation** ([`docs/ROADMAP.md` §6](ROADMAP.md#6-phase-1--platform-foundation-kanban--scrum-task-board), **26 of 26 board tasks & Exit Audit `#133` complete**) plus **Phase 2 Waves 2A & 2B** ([`docs/ROADMAP.md` §7.2–§7.4](ROADMAP.md#72-ordered-execution-sequence-dependency-graph--anti-rework-rationale), **`P2-01`–`P2-09` complete & signed off** — `9 of 73` Phase 2 tasks done, starting Wave `2C` on **`P2-10` [`#174`](https://github.com/ladrost/princesspink/issues/174)**). All six shared platform modules `libs/{uuid v0.1.3, config v0.1.3, crypto v0.1.5, logging v0.1.6, telemetry v0.1.6, proto v0.2.5}` with zero internal pseudo-versions (`#148`), [`tools/refdata` (`v0.1.1`)](../tools/refdata/README.md) + `ML-DSA-65`-signed `data/refdata/{desire,mammary}_reference_curves.sqlite`, hardened `Makefile`, Linux-only `.github/workflows/{ci,prepare-release,release-service,security}.yml` with JetBrains Qodana & Dependabot (`Go 1.27.5`, `GOWORK=off`), standardized module/service templates ([`docs/templates/`](templates/README.md), `#16`), [`docs/GO_UPGRADE_CHECKLIST.md`](GO_UPGRADE_CHECKLIST.md) (`#75`), local 4-schema/10-role/6-stream PG 19+ / AES-256 NATS `compose.yaml` + `make setup-local` / `make setup-verify`, and five independently versioned microservices (`user-admin v0.2.0`, `website-service v0.1.5`, `chat-world-registry v0.1.3`, `chat-service v0.1.4`, `character-registry v0.1.2` with 0-CVE `distroless/static` Linux images) are live on `main`.

#### Multi-Module Repository & Optional Local `go.work` Rules

PrincessPink has **no root `go.mod`**, and **`go.work` / `go.work.sum` are gitignored** ([`.gitignore`](../.gitignore)). Every shared library (`libs/<name>/go.mod`) and every microservice (`services/<name>/go.mod`) is an independently buildable Go module verified in CI with **`GOWORK=off`**:

```bash
# Optional: create/refresh a local gitignored go.work for cross-module IDE editing:
make work-use       # Initializes (if missing) or updates local go.work across libs/* and services/*
make work-sync      # Synchronizes minimal version selection (MVS) when local go.work is present
make tidy           # Tidies go.mod / go.sum across all modules (or MODULE=<path> / SERVICE=<name>)
make deps           # Downloads and verifies standalone module checksums (`go mod verify`)
```

**Important Multi-Module Pitfall:** A local gitignored `go.work` lets you prototype changes across `libs/` and `services/` conveniently without temporary `replace` directives—**never** commit local filesystem `replace` directives inside any `go.mod`, **never** pin internal `github.com/ladrost/princesspink/libs/*` dependencies to raw commit pseudo-versions (`v0.0.0-...`), and **never** rely on `go.work` for CI builds. Always follow the two-PR cross-module release workflow in [§10.3](#103-github-actions-cicd-parity--independent-semver-releases) and run `GOWORK=off make check` before pushing to prove every standalone `go.mod` resolves cleanly against tagged `libs/<name>/v<VERSION>` releases!

#### Recommended IDE Configuration

- **JetBrains GoLand (Primary Recommended IDE):**
  - Run `make work-use` once after cloning if you want GoLand to index all `libs/` and `services/` together via a local gitignored `go.work`, or open individual module directories.
  - Enable **Actions on Save**: `Reformat code` + `Optimize imports` / `goimports -local github.com/ladrost/princesspink` + `gofmt -s` (`Tools | Actions on Save`).
  - Point **Qodana** (`Tools | Qodana`) to root [`qodana.yaml`](../qodana.yaml) (which runs `bootstrap: make deps` without needing `go.work`) to catch cross-file dataflow, nil-dereference, concurrency, and `ADR-0014` Go doc issues before pushing. For CLI and JetBrains Junie runs, install the pinned Linux binary via `make tools-qodana` and store your Qodana Cloud project token in gitignored `.local/secrets/qodana-token` (see [§9.3](#93-static-analysis-linting--security-gates-golangciyml-qodanayaml)).
  - On Windows/macOS hosts, use GoLand's **WSL2** or **Dev Containers / Docker** Go SDK & Run Target so builds and tests execute strictly inside Linux (`ADR-0023`).
- **VS Code (`gopls`):**
  - Use the **Dev Containers** or **Remote - WSL** extension on macOS/Windows.
  - Configure `gopls` with `"go.lintTool": "golangci-lint-v2"`, `"go.lintFlags": ["--config=${workspaceFolder}/.golangci.yml"]`, `"go.formatTool": "gofmt"`, and `"go.formatFlags": ["-s"]`.

### 2.3 Local Stack & Idempotent Setup (`Makefile` + Docker Compose)

PrincessPink uses **Root `Makefile` + Docker Compose (`compose.yaml`)** as its primary local orchestration standard ([`docs/architecture/system-context.md` §5](architecture/system-context.md#5-local-linux-development--orchestration-strategy-makefile--docker-compose), [`docs/SETUP.md` §3](SETUP.md#3-quick-start-local-linux-developer-setup)) rather than mandating heavy local Kubernetes clusters for everyday Go coding:

```bash
# Fast inner-loop workflow (Phase 1+):
make dev-up                                # Start postgres:19-alpine, encrypted NATS JetStream & core profile
make setup-local                           # Generate untracked .local/secrets/ KEKs (0600) + run migrate & bootstrap
make setup-verify                          # Run Stage 8 health, PG 19+, encryption_keys, 6-page allow-list & login-wall assertions

# Run & test only the microservice you are actively working on:
make build SERVICE=user-admin              # Static Linux binary -> bin/user-admin (with VERSION -ldflags)
make test-cover SERVICE=user-admin         # Linux -race -count=1 tests + 70%–90% service coverage gate
make test-race SERVICE=user-admin          # Linux race-detector unit & Example* tests (without coverage report)
GOWORK=off make check SERVICE=user-admin   # CI-parity standalone fmt-check, goimports-check, vet, lint, gosec, test-cover (70%–90%), vuln

# Reset local state cleanly (ENVIRONMENT=local only) or stop containers:
make setup-reset-local                     # Wipe volumes to verify clean greenfield bootstrap
make dev-down                              # Stop containers while preserving volumes
```

**Fast Inner-Loop Debugging Tip:** Start only infrastructure (`postgres:19-alpine` and disk-encrypted NATS JetStream) via Docker Compose, and execute the single microservice you are modifying directly on Linux (`go run ./cmd/<svc> serve` or GoLand debugger with Delve) pointing at Compose loopback ports and `.local/secrets/*` via `*_FILE`. Never commit `.local/` or `.env` (both are gitignored in [`.gitignore`](../.gitignore)).

### 2.4 Regular Go Toolchain Upgrade Policy (`#75`)

Go releases two major versions per year (February and August) and supports the two most recent releases under the [Go Security Policy](https://go.dev/security/policy). PrincessPink stays current with Go 1.27.5+ rather than accumulating multi-year runtime debt.

Follow the canonical, dry-run-verified **[Semi-Annual & Security Go Toolchain Upgrade Checklist (`docs/GO_UPGRADE_CHECKLIST.md`)](GO_UPGRADE_CHECKLIST.md)** (and create a tracking issue using [`.github/ISSUE_TEMPLATE/go_upgrade.md`](../.github/ISSUE_TEMPLATE/go_upgrade.md)) for every scheduled February/August or security Go upgrade—covering atomic `go`/`toolchain` directive updates across all standalone `libs/*/go.mod` & `services/*/go.mod` files (`GOWORK=off make tidy`), topological `libs/*` SemVer tagging (`Layer 0: uuid/config/crypto` → `Layer 1: logging/telemetry` → `Layer 2: proto` → `services/*`), optional local `go.work` regeneration (`make work-use`), multi-stage Linux `services/*/Dockerfile` builder images (`golang:1.XX.Y-bookworm` + `distroless/static` digest checks), `.github/workflows/{ci,release-service,security}.yml`, [`Makefile`](../Makefile), [`.golangci.yml`](../.golangci.yml), [`qodana.yaml`](../qodana.yaml), [`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) post-quantum stdlib regression verification, Linux-only quality gates, documentation synchronization, and clean pre-tag vs. post-tag forward-fix rollback procedures.

---

## 3. Architecture & Multi-Module Workspace Anatomy

### 3.1 Repository Layout & Module Boundaries (`libs/` vs. `services/`)

```text
princesspink/                                  # Multi-module Go 1.27.5+ repository (NO root go.mod; go.work gitignored)
├── Makefile                                   # Linux-only (GOOS=linux, CGO_ENABLED=0) build/test/lint/Compose CLI
├── compose.yaml                               # Local Linux stack: postgres:19-alpine, AES-256 NATS, optional observability
├── .golangci.yml                              # golangci-lint v2 (ADR-0014 docs, gosec, sloglint, spancheck, protogetter)
├── qodana.yaml                                # JetBrains Qodana Go static analysis & doc profile (bootstrap: make deps)
├── .github/                                   # Linux-only CI/CD (ci.yml + Qodana, release-service.yml, security.yml), dependabot.yml & templates
├── deploy/local/                              # Local Linux Compose init SQL, NATS stream manifests, secrets & observability configs
├── docs/                                      # Authoritative architecture, domain, API, setup, roadmap & dev docs
├── libs/                                      # All 6 mandatory shared platform modules (ZERO service business logic)
│   ├── logging/                               # ADR-0003: log/slog JSON ContextHandler, PII ReplaceAttr, middleware
│   ├── telemetry/                             # ADR-0004: OTel Init/Shutdown, W3C NATS carrier, :9090 probes/metrics
│   ├── proto/                                 # ADR-0005: buf-governed .proto contracts, gen/go/, PQ mTLS grpcutil
│   ├── config/                                # ADR-0006: generic Load[T], *_FILE secrets/KEKs, Secret redaction, PQ TLS fail-fast
│   ├── uuid/                                  # ADR-0007: RFC 9562 UUIDv7 NewV7/ParseNonNil & safe SQLite filenames
│   └── crypto/                                # ADR-0024: ppenc1 AEAD, HMAC-SHA-384 blind idx, ML-KEM-1024 HPKE, ML-DSA, sqlitevfs
└── services/                                  # 35+ independently versioned microservices (strict internal/ boundary)
    └── <service-name>/
```

**The Golden Rule of `libs/`:** Shared libraries exist strictly for **horizontal platform plumbing** (logging, telemetry, transport contracts, config, UUIDs, quantum-safe cryptography). Never place domain entities (`Character`, `Group`, `Pregnancy`), SQL queries, biological formulas, or service-specific business logic inside `libs/`. Remember the Go proverb: *"A little copying is better than a little dependency."*

### 3.2 Monorepo Anti-Coupling Laws

Using a single multi-module Git repository must **never** turn PrincessPink into a distributed monolith. Enforce these five hard boundaries (detailed in [`docs/domain/data-models.md` §2.3](domain/data-models.md#23-monorepo-anti-coupling-rules)):

1. **Compiler-Enforced `internal/` Encapsulation:** Put all service domain models, repositories, handlers, and migrations under `services/<service-name>/internal/`. The Go compiler physically prevents any other module from importing another service's `internal/` packages.
2. **Zero Cross-Schema Foreign Keys or SQL Joins:** Each of the **9 PostgreSQL 19+ schemas** (`user_admin.*`, `website.*`, `chat.*`, `character_registry.*`, `economy.*`, `sim_clock.*`, `gamification.*`, `stats.*`, `sysadmin.*`) belongs to a single Bounded Context with its own isolated Root KEK (`ADR-0024`, `ADR-0026`). Cross-context IDs (`owner_user_id`, `group_id`, `character_id`) are opaque `UUID` values validated over PQ mTLS gRPC (`libs/proto`) or reconciled via NATS JetStream events.
3. **Single-Writer Principle per Schema:** Exactly one microservice mutates each schema (for example, only `character-registry` writes `character_registry.*`; `sheet-aggregator` and `attr-*` hold **zero** PostgreSQL credentials; `frontend-*` pods hold **zero** PostgreSQL credentials and have zero network route to `snet-postgresql`).
4. **Least-Privilege Migrator vs. App Roles (`ADR-0017`):** Runtime serving pods connect as `<schema>_app` (DML only; `REVOKE UPDATE, DELETE` on append-only ledgers). Schema migrations execute strictly in ephemeral `<service> migrate` Jobs connecting as `<schema>_migrator` (DDL only).
5. **Independent Module & Service Semantic Versioning:** Every shared library (`libs/<name>/VERSION`, Go submodule tag `libs/<name>/v<MAJOR.MINOR.PATCH>`) and every microservice (`services/<service-name>/VERSION`, deployment tag `<service-name>/v<MAJOR.MINOR.PATCH>`) evolves on its own independent SemVer cadence. Services must remain wire-compatible across staggered releases via `buf breaking` (`ADR-0005`).

### 3.3 Canonical Microservice Layout & Scaffolding Walkthrough

Every microservice under `services/<service-name>/` follows a uniform hexagonal/layered layout ([`docs/architecture/c4-model.md` §4.1](architecture/c4-model.md#41-canonical-go-127-microservice-anatomy)) so any contributor can jump between `user-admin`, `frontend-sheets`, `attr-desire-points`, `sim-gamete-surface`, and `stats-demographics` immediately:

```text
services/<service-name>/
├── go.mod                          # Standalone Go 1.27.5 module: github.com/ladrost/princesspink/services/<service-name>
├── go.sum
├── LICENSE                         # Exact copy of root BSD-3-Clause LICENSE (required for deterministic Qodana License Audit)
├── VERSION                         # Independent SemVer (e.g., 0.1.0) read automatically by root Makefile
├── README.md                       # Compulsory ADR-0014 service doc (from docs/templates/service-README.md)
├── CHANGELOG.md                    # Keep a Changelog per-service history (from docs/templates/service-CHANGELOG.md)
├── Dockerfile                      # Multi-stage Linux CGO_ENABLED=0 -> gcr.io/distroless/static-debian13:nonroot
├── cmd/
│   └── <service-name>/
│       └── main.go                 # Thin wiring entrypoint: serve | migrate | bootstrap + -ldflags Version/Commit/BuildDate
└── internal/                       # Service-private packages (multi-file packages MUST include doc.go)
    ├── config/                     # Service Config struct embedding libs/config shared blocks + validation
    ├── domain/                     # Pure domain types, biological/RPG invariants, sentinel errors (ZERO I/O or frameworks)
    ├── service/                    # Use-case orchestration + small consumer-side repository/client interfaces
    ├── transport/                  # Thin adapters: gRPC handlers / Gin HTTP+HTMX / USER_FACING wss:// / NATS consumers
    ├── repository/                 # pgx/v5 parameterized SQL, embed.FS migrations/, modernc.org/sqlite & Blob adapters
    └── outbox/                     # Transactional outbox relay -> TLS 1.3 / mTLS NATS JetStream (for stateful writers)
```

**Dependency Direction Rule (Hexagonal / Clean Layering):**
- `transport/` → `service/` → `domain/`
- `repository/` → `domain/` (implements small interfaces declared in `service/`)
- `cmd/<service-name>/main.go` composes concrete implementations and wires them together.
- `domain/` **never** imports `pgx`, `gin`, `grpc`, `nats`, or `repository/`. Keep pure domain logic fast to test in milliseconds with zero mocks or containers.

#### Scaffolding Checklist for a New Microservice

1. Create `services/<service-name>/` following the layout above (`go mod init github.com/ladrost/princesspink/services/<service-name>`).
2. Add `LICENSE` (exact copy of root [`LICENSE`](../LICENSE) so Qodana License Audit recognizes the standalone module cleanly), `VERSION` (`0.1.0`), `README.md` (instantiated from [`docs/templates/service-README.md`](templates/service-README.md) per [`ADR-0014`](architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)), `CHANGELOG.md` (instantiated from [`docs/templates/service-CHANGELOG.md`](templates/service-CHANGELOG.md)), and Linux-only `Dockerfile` (`ADR-0023`). *(For shared libraries under `libs/<name>/`, use [`docs/templates/lib-README.md`](templates/lib-README.md) and [`docs/templates/lib-CHANGELOG.md`](templates/lib-CHANGELOG.md).)*
3. Optionally register the module in your local gitignored `go.work` (`make work-use && make work-sync`) and confirm standalone resolution with `GOWORK=off make check SERVICE=<service-name>`.
4. Confirm discovery automatically: `make versions` lists `<service-name> 0.1.0`, and `GOWORK=off make check SERVICE=<service-name>` passes cleanly.

### 3.4 Canonical Entry Point (`main.go`) & Eco Modus Graceful Lifecycle (`SIGTERM`)

Every microservice binary must embed build metadata populated by `Makefile` `-ldflags`, support clean operational subcommands (`serve`, plus idempotent `migrate` and `bootstrap` for stateful services per [`ADR-0017`](architecture/ADR-0017-system-setup-and-bootstrap-process.md)), initialize `libs/config`, `libs/logging`, and `libs/telemetry` once at startup, and obey the **Eco Modus Scale-to-Zero Contract** ([`ADR-0018`](architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)):

- **Fast Cold Start (`< 200 ms` binary init):** Never run heavy schema migrations, bulk seeding, or synchronous cross-service scraping during `serve` startup. Expose `/readyz` on internal admin port `:9090` for `startupProbe` (`periodSeconds: 1`).
- **Low Baseline DB Footprint:** Configure low `pgxpool` `MinConns` (e.g., `0` or `1`) paired with PgBouncer so simultaneous Eco Modus `0 → N` wake-ups never exhaust PostgreSQL connection slots.
- **Deterministic `SIGTERM` Graceful Drain (`terminationGracePeriodSeconds: 60`):** On `SIGTERM`/`SIGINT`:
  1. Immediately mark `/readyz` as `503 Service Unavailable` and gRPC `Health` as `NOT_SERVING` so kube-proxy stops sending new requests.
  2. Drain active HTTP/Gin requests, graceful-stop the gRPC server, send RFC 6455 `CloseGoingAway (1001)` on open WebSockets (`ADR-0022`), and drain NATS JetStream pull consumers (`Drain()`).
  3. For writable SQLite stores (e.g., per-female Egg-Reserve DBs), finish in-flight transactions, execute `PRAGMA wal_checkpoint(TRUNCATE);`, close handles checking close errors, upload to Blob Storage, and release leases.
  4. Flush OpenTelemetry spans/metrics via bounded `telemetry.Shutdown(shutdownCtx)` and close `pgxpool`.

```go
// SPDX-License-Identifier: BSD-3-Clause

// Command example-service demonstrates the canonical PrincessPink microservice
// entry point, wiring libs/config, libs/logging, libs/telemetry, build-time
// version metadata, and Eco Modus SIGTERM graceful drain (ADR-0003, ADR-0004,
// ADR-0006, ADR-0008, ADR-0017, ADR-0018).
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// Build metadata injected at link time by root Makefile via -ldflags.
var (
	// Version is the semantic version read from services/<svc>/VERSION.
	Version = "0.0.0-dev"
	// Commit is the short Git commit SHA of the build.
	Commit = "unknown"
	// BuildDate is the UTC RFC 3339 timestamp of the build.
	BuildDate = "unknown"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		// Fall back to stderr only if structured logging failed to initialize.
		fmt.Fprintf(os.Stderr, "example-service: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	subcommand := "serve"
	if len(args) > 0 {
		subcommand = args[0]
	}

	switch subcommand {
	case "serve":
		return runServe(ctx)
	case "migrate":
		return runMigrate(ctx)
	case "bootstrap":
		return runBootstrap(ctx)
	default:
		return fmt.Errorf("unknown subcommand %q (expected serve, migrate, or bootstrap)", subcommand)
	}
}

// Drainable represents a server, consumer, or SQLite store that flushes
// in-flight work cleanly during SIGTERM shutdown (ADR-0018).
type Drainable interface {
	Shutdown(ctx context.Context) error
}

func runServe(ctx context.Context) error {
	// 1. Load and fail-fast validate typed config (libs/config), rejecting
	//    plaintext transports in dev/staging/prod (ADR-0006, ADR-0012).
	// 2. Construct structured JSON logger (libs/logging) with Version/Commit.
	// 3. Initialize OpenTelemetry and :9090 /healthz, /readyz, /metrics (libs/telemetry).
	// 4. Construct repository, domain service, gRPC/HTTP servers, and outbox relay.
	var components []Drainable

	// Wait until SIGTERM or SIGINT arrives, then flip /readyz to 503 and drain.
	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
	defer cancel()

	var errs []error
	for _, c := range components {
		if err := c.Shutdown(shutdownCtx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func runMigrate(ctx context.Context) error {
	// Stateful services embed versioned SQL migrations and execute idempotently
	// as a short-lived Job using <schema>_migrator credentials (ADR-0017).
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("migrate cancelled: %w", err)
	}
	return nil
}

func runBootstrap(ctx context.Context) error {
	// Idempotent first-run domain seeding / sealed bootstrap (ADR-0017).
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("bootstrap cancelled: %w", err)
	}
	return errors.New("not implemented in template")
}
```

> **Note:** Never call `os.Exit` inside helper functions—calling `os.Exit` skips deferred cleanup (`telemetry.Shutdown`, `pool.Close`, SQLite WAL checkpoints). Always return `error` up to a minimal `main()` wrapper.

### 3.5 Static Linux Container Packaging (`Dockerfile` & `distroless/static`)

Every microservice ships a reproducible, multi-stage **Linux-only** `Dockerfile` targeting `gcr.io/distroless/static-debian13:nonroot` (`linux/amd64` and `linux/arm64` per [`ADR-0023`](architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)). Root `Makefile` (`make docker-build` / `make docker-buildx`) invokes `docker build` from the **repository root** so `go.work` and `libs/*` are available in the build context:

```dockerfile
# SPDX-License-Identifier: BSD-3-Clause
# Multi-stage static Linux container build (ADR-0008, ADR-0011, ADR-0023).
# Invoked from the repository root via `make docker-build SERVICE=<name>`.

FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS builder

ARG TARGETARCH
ARG SERVICE_NAME
ARG SERVICE_VERSION=0.0.0-dev
ARG GIT_COMMIT=unknown
ARG BUILD_DATE=unknown

WORKDIR /src

# Copy shared platform libraries and target service manifests, then construct a
# scoped builder go.work (avoiding missing sibling service paths from root go.work).
COPY libs/ ./libs/
COPY services/${SERVICE_NAME}/go.mod services/${SERVICE_NAME}/go.sum ./services/${SERVICE_NAME}/
RUN go work init && go work use ./libs/* "./services/${SERVICE_NAME}" && \
    cd "services/${SERVICE_NAME}" && go mod download

# Copy full service source and compile a stripped, reproducible static Linux ELF binary.
COPY services/${SERVICE_NAME}/ ./services/${SERVICE_NAME}/
RUN cd "services/${SERVICE_NAME}" && \
    CGO_ENABLED=0 GOOS=linux GOARCH="${TARGETARCH}" \
    go build -trimpath \
      -ldflags="-s -w -X 'main.Version=${SERVICE_VERSION}' -X 'main.Commit=${GIT_COMMIT}' -X 'main.BuildDate=${BUILD_DATE}'" \
      -o /out/service "./cmd/${SERVICE_NAME}"

# Minimal non-root runtime image with zero shell, zero package manager, and CA roots.
FROM gcr.io/distroless/static-debian13:nonroot

LABEL org.opencontainers.image.source="https://github.com/ladrost/princesspink" \
      org.opencontainers.image.licenses="BSD-3-Clause"

COPY --from=builder /out/service /usr/local/bin/service

USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/service"]
CMD ["serve"]
```

Pair every container with Kubernetes security hardening: `runAsNonRoot: true`, `readOnlyRootFilesystem: true`, `allowPrivilegeEscalation: false`, `capabilities: { drop: ["ALL"] }`, and `seccompProfile: { type: RuntimeDefault }`.

---

## 4. Idiomatic Go 1.27+ Software Engineering Standards

### 4.1 Pure-Go Discipline & Package Design

Follow [Effective Go](https://go.dev/doc/effective_go) and [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments):

- **Formatting (`gofmt -s` & `goimports`):** Run `make fmt` and `make goimports` before every commit. `make goimports` runs `goimports -local github.com/ladrost/princesspink` to group imports cleanly into three blocks separated by blank lines: (1) standard library, (2) third-party packages, (3) `github.com/ladrost/princesspink/...` workspace packages.
- **Cohesive, Clear Packages:** Name packages after what they *provide*, never generic junk drawers (`util`, `helpers`, `common`, `models`, `misc`). Keep package names short, singular, lowercase nouns (`fertility`, `lineage`, `transfer`, `clock`). Avoid stutter: write `lineage.Tree`, not `lineage.LineageTree`.
- **Flat, Readable Control Flow:** Return early on errors and guard clauses; keep the happy path aligned to the left margin. Prefer clarity over cleverness or unnecessary generics/reflection.
- **Zero Mutable Package Globals:** Never rely on package-level mutable state (`var globalDB`, `slog.Default()`). Inject every dependency explicitly through constructors (`NewService(...)`) so tests run cleanly with `t.Parallel()`.
- **Make the Zero Value Useful:** Design pure value structs (`SimDate`, `DesireState`, `ModifierBreakdown`) so zero values are safe or fail explicitly during validation.
- **Use Modern Go Standard Library First:** Prefer `log/slog`, `math/rand/v2`, `slices`, `maps`, `errors.Join`, `context.WithTimeoutCause`, `net/http` method+path patterns, and `crypto/subtle` over third-party replacements.

### 4.2 Consumer-Side Interfaces & Explicit Dependency Injection

Follow Go's classic rule: **"Accept interfaces, return structs."**

- Define small (1–3 method) interfaces **in the consuming package** (`internal/service`), never preemptively alongside the concrete implementation (`internal/repository`).
- Return concrete struct pointers (`*PostgresStore`, `*Service`) from constructors (`NewPostgresStore`, `NewService`).
- Validate required constructor dependencies up front and return an error (or panic only in unrecoverable wiring helpers documented clearly).

```go
// SPDX-License-Identifier: BSD-3-Clause

package transfer

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// CharacterOwnershipStore persists atomic character ownership transitions.
// Defined at the consumer (service) boundary rather than in repository/.
type CharacterOwnershipStore interface {
	AcceptTransfer(ctx context.Context, transferID, actorID string, now time.Time) error
}

// Clock supplies deterministic UTC wall-clock timestamps for expiration checks.
type Clock interface {
	NowUTC() time.Time
}

// Service coordinates asynchronous Player-to-Player character transfers.
type Service struct {
	store  CharacterOwnershipStore
	clock  Clock
	logger *slog.Logger
}

// NewService constructs a transfer [Service] with validated dependencies.
func NewService(store CharacterOwnershipStore, clock Clock, logger *slog.Logger) (*Service, error) {
	if store == nil {
		return nil, errors.New("new transfer service: store is required")
	}
	if clock == nil {
		return nil, errors.New("new transfer service: clock is required")
	}
	if logger == nil {
		return nil, errors.New("new transfer service: logger is required")
	}
	return &Service{store: store, clock: clock, logger: logger}, nil
}
```

### 4.3 Error Handling, Sentinel/Typed Errors & Boundary Status Mapping

PrincessPink enforces `errcheck`, `errname`, and `errorlint` in root [`.golangci.yml`](../.golangci.yml):

1. **Never Discard Errors:** `_ = fn()` is rejected by `errcheck` (`check-blank: true`, `check-type-assertions: true`). Always handle or propagate errors, including `Close()` errors on write paths (SQLite WAL flush, file writes, HTTP response writes).
2. **Naming Conventions (`errname`):**
   - Prefix sentinel error variables with **`Err`**: `ErrDesirePointsSatisfied`, `ErrReplayImmutable`, `ErrBiologicalWindowClosed`, `ErrForbiddenRole`.
   - Suffix custom error struct types with **`Error`**: `ValidationError`, `RateLimitError`.
3. **Wrap With `%w` & Inspect With `errors.Is`/`errors.As` (`errorlint`):**
   - Wrap errors with concise operation context: `fmt.Errorf("validate female biological window: %w", err)`. Never use `==` or bare type assertions on potentially wrapped errors.
   - **Log OR Return—Never Both at Every Layer:** Return wrapped errors from `domain/` and `repository/`; log once with full context at the transport boundary (`transport/`) where the error maps to a gRPC status code or RFC 9457 HTTP Problem Detail.
4. **Never Leak Internals Externally:** Translate PostgreSQL/SQLite/driver errors into domain sentinel errors inside `repository/` so raw SQL, DSNs, stack traces, or other users' UUIDs never cross gRPC or HTTP responses.

```go
// SPDX-License-Identifier: BSD-3-Clause

package domain

import "errors"

// Domain sentinel errors mapped cleanly to gRPC status codes and RFC 9457
// Problem Details at service transport boundaries.
var (
	// ErrDesirePointsSatisfied is returned when either participant currently has
	// 0 Desire Points and is unwilling to start intercourse (ADR-0020).
	ErrDesirePointsSatisfied = errors.New("character is satisfied with 0 desire points")

	// ErrMaleRefractoryLockout is returned when a male character is inside his
	// post-ejaculation physiological refractory period (ADR-0020).
	ErrMaleRefractoryLockout = errors.New("male character is in refractory lockout")

	// ErrReplayImmutable is returned when a caller attempts to mutate canonical
	// history or non-pregnancy attributes of an already-simulated character.
	ErrReplayImmutable = errors.New("character history is replay immutable")
)
```

### 4.4 Context, Concurrency, Bounded Fan-Out (`errgroup`) & Resource Safety

Root [`.golangci.yml`](../.golangci.yml) enforces `containedctx`, `noctx`, `bodyclose`, `rowserrcheck`, and `sqlclosecheck`:

- **Context First, Never in Structs:** Pass `ctx context.Context` as the first parameter of every function performing I/O, RPC, DB access, messaging, or logging. Never store `context.Context` inside a struct (`containedctx`).
- **Explicit Deadlines Everywhere:** Attach bounded timeouts to all outbound gRPC, HTTP, DB, and NATS calls (for example, `200 ms–2 s` for sheet/auth reads; `5 s–15 s` for heavy simulation/export RPCs).
- **Bounded Concurrency & Graceful Degradation (`errgroup`):**
  - High-fan-out aggregators (`sheet-aggregator` calling 15+ `attr-*` services; `stats-aggregator` calling 5 `stats-*` calculators; `website-service` refreshing snapshots) must use `golang.org/x/sync/errgroup` with `SetLimit(n)` and explicit per-call timeouts.
  - Distinguish **critical** calls (e.g., `character-registry` identity/ownership — error aborts the request) from **non-critical** attribute fan-out calls (catch the error, increment degraded metric, return a graceful degradation marker rather than aborting the whole sheet!).
- **CPU/Memory Semaphores:** Bound expensive operations—especially `Argon2id` password verification (≥64 MiB per hash, `ADR-0010`) and batch gamete generation—using an explicit weighted semaphore (`golang.org/x/sync/semaphore`) or buffered channel so traffic spikes cannot trigger Kubernetes OOMKills.
- **Goroutine & Channel Discipline:** Never start a goroutine without knowing exactly when and how it stops (`ctx.Done()` + `sync.WaitGroup` or `errgroup.Wait()`). Close channels strictly from the sender side.
- **Resource Closure Discipline:** Always `defer rows.Close()` and inspect `rows.Err()` (`rowserrcheck`); always close `resp.Body` (`bodyclose`); always close SQLite statements and connections cleanly.

```go
// SPDX-License-Identifier: BSD-3-Clause

package aggregator

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"golang.org/x/sync/errgroup"
)

// AttributeSpec describes a single attribute service to query during sheet fan-out.
type AttributeSpec struct {
	// Key identifies the attribute microservice (for example, "desire-points").
	Key string
	// Required aborts the fan-out when true; optional attributes degrade gracefully.
	Required bool
}

// AttributeResult holds either a calculated sheet attribute payload or a
// graceful-degradation flag when an optional attr-* service timed out.
type AttributeResult struct {
	// Key identifies the attribute microservice that produced this entry.
	Key string
	// Value holds the formatted clinical attribute payload when Degraded is false.
	Value string
	// Degraded reports that an optional attribute call failed and was omitted gracefully.
	Degraded bool
}

// AttributeClient invokes a single stateless attr-* microservice over mTLS gRPC.
type AttributeClient interface {
	// Calculate computes and returns the formatted attribute value for key and characterID.
	Calculate(ctx context.Context, key, characterID string) (string, error)
}

// FanOutAttributes queries attribute microservices concurrently with bounded
// parallelism and per-call deadlines, aborting on required failures while
// degrading optional failures cleanly.
func FanOutAttributes(
	ctx context.Context,
	client AttributeClient,
	logger *slog.Logger,
	characterID string,
	specs []AttributeSpec,
	perCallTimeout time.Duration,
) ([]AttributeResult, error) {
	results := make([]AttributeResult, len(specs))

	g, gCtx := errgroup.WithContext(ctx)
	g.SetLimit(8)

	for i, spec := range specs {
		g.Go(func() error {
			callCtx, cancel := context.WithTimeout(gCtx, perCallTimeout)
			defer cancel()

			// Writing to disjoint index i is race-free without locking.
			val, err := client.Calculate(callCtx, spec.Key, characterID)
			if err != nil {
				if spec.Required {
					return fmt.Errorf("calculate required attribute %s: %w", spec.Key, err)
				}
				logger.WarnContext(callCtx, "attribute calculation degraded",
					slog.String("attribute_key", spec.Key),
					slog.String("error", err.Error()),
				)
				results[i] = AttributeResult{Key: spec.Key, Degraded: true}
				return nil
			}
			results[i] = AttributeResult{Key: spec.Key, Value: val}
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return nil, err
	}
	return results, nil
}
```

### 4.5 Memory, Allocation & GC Discipline in Gamete/Simulation Loops

Because Go is garbage-collected ([`ADR-0011`](architecture/ADR-0011-go-as-sole-programming-language.md) Trade-offs), high-volume scientific loops (`sim-egg-reserve`, `sim-ejaculation`, `sim-sperm-race`, `sim-gamete-surface`, `sim-dna`, `stats-*`) must treat heap allocations deliberately:

- **Pre-allocate slices and maps** when cohort size is known: `make([]SpermCell, 0, cohortSize)`.
- **Compact binary representations:** Store haploid chromosomes and receptor/ligand surface profiles as compact fixed-width byte slices or bit-packed structs (`BLOB` in SQLite) rather than nested maps of strings.
- **Batched SQLite writes:** Insert gamete cohorts inside a **single SQLite transaction** with a prepared `sql.Stmt` (`defer stmt.Close()`), avoiding one fsync per cell.
- **Lazy analytic evaluation over tick polling:** Follow [`ADR-0020`](architecture/ADR-0020-character-desire-points-and-biological-recovery.md)'s pattern—compute continuous physiological curves (such as Desire Point recovery) lazily from `(last_updated_sim, T_sim)` rather than writing thousands of per-tick rows.
- **Measure before optimizing:** Write `Benchmark*` functions (`make bench SERVICE=<svc>`) and inspect profiles with `pprof` and `benchstat` before introducing pooling (`sync.Pool`) or micro-optimizations.

### 4.6 Dependency & Open-Source Supply-Chain Governance

Every third-party Go dependency increases compile time, binary size, and CVE exposure across 35+ microservices:

1. **Prefer the Go Standard Library First:** Do not add dependencies for trivial helpers (string utilities, logging frameworks like Zap/Zerolog, config frameworks like Viper, assertion DSLs that hide failures).
2. **Approved Core Ecosystem Stack:**
   - Edge HTTP/HTMX: `github.com/gin-gonic/gin`
   - WebSockets: `github.com/coder/websocket` (pure-Go, `context.Context`-native, `CGO_ENABLED=0`)
   - Internal RPC & Protobuf: `google.golang.org/grpc`, `google.golang.org/protobuf`
   - PostgreSQL 19+: `github.com/jackc/pgx/v5`
   - SQLite (pure-Go): `modernc.org/sqlite` (preserves `CGO_ENABLED=0`, paired with `libs/crypto/sqlitevfs`)
   - Messaging: `github.com/nats-io/nats.go`
   - Observability: `go.opentelemetry.io/otel` (`otelgin`, `otelgrpc`, Prometheus exporter)
   - Cryptography & Sync: `golang.org/x/crypto/argon2`, `golang.org/x/sync/errgroup`, `golang.org/x/sync/semaphore`
   - UUID backing library: `github.com/google/uuid` *(wrapped strictly inside `libs/uuid`; never imported directly by services)*
   - Integration Tests: `github.com/testcontainers/testcontainers-go` *(guarded by `//go:build integration`)*
3. **New Dependency Gate:** Before adding any new dependency to a `go.mod`:
   - Confirm license compatibility with PrincessPink's **BSD-3-Clause** [`LICENSE`](../LICENSE) (reject GPL/AGPL/non-OSI licenses).
   - Confirm pure-Go **`CGO_ENABLED=0`** Linux compatibility (`ADR-0011`, `ADR-0023`).
   - Verify active maintenance and zero reachable vulnerabilities via `make vuln` (`govulncheck ./...`).
   - Run `make tidy && make deps` (plus `make work-sync` if using an optional local `go.work`).

---

## 5. Compulsory Source Code Documentation (`ADR-0014`)

Source code documentation is **mandatory** for every human contributor and AI coding assistant under [`ADR-0014`](architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md) and is machine-enforced on every `make check`, `make doc`, `make qodana`, and `make proto-lint`.

### 5.1 SPDX License Headers, `doc.go` & Go 1.19+ Doc Comment Syntax

1. **SPDX Header on Line 1 (Enforced by `goheader`):** Every hand-authored Go file starts on line 1 with `// SPDX-License-Identifier: BSD-3-Clause`, separated by a **blank line** from any `//go:build` tag and from the `// Package <name>` comment so license headers never appear in `go doc` / `pkg.go.dev`.
2. **Generated File Marker:** Generated files (such as `libs/proto/gen/go/**`) must carry Go's canonical `^// Code generated .* DO NOT EDIT\.$` header. Never hand-edit generated files.
3. **Package Documentation (`doc.go`, Enforced by `godoclint`, `revive`, `staticcheck` `ST1000`):** Every Go package (`libs/*` and `services/*/internal/*`) must have **exactly one** package doc comment starting with `// Package <name> ...`. Place it in a dedicated `doc.go` for every multi-file package. Every `cmd/<service>/main.go` carries a concise `// Command <service> ...` overview comment.
4. **Go 1.19+ `go/doc/comment` Formatting (`gofmt -s`, `godoclint`):** Use `# Headings`, indented code blocks, bullet lists, doc links (`[Type]`, `[pkg.Symbol]`, `[Type.Method]`), and reference URL links (`[Label]: https://...`) with zero unused links. Never put raw HTML or Markdown fences (` ``` `) or `**bold**` inside Go doc comments.

```go
// SPDX-License-Identifier: BSD-3-Clause

// Package desire evaluates character Desire Points (DP) pools and lazy
// piecewise-analytic recovery across simulated time (ADR-0020).
//
// # Scientific Data Provenance
//
// All recovery rates, refractory floors, and biological modifiers are loaded
// from versioned read-only SQLite reference datasets rather than hardcoded
// magic numbers (see [ADR-0020]).
//
// [ADR-0020]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0020-character-desire-points-and-biological-recovery.md
package desire
```

### 5.2 Documenting Exported APIs, Units, Concurrency, Errors & Deprecations

Every exported `type`, `func`, method, `const`, and `var` must have a complete-sentence doc comment placed directly above it (no blank line between comment and declaration), **starting with the exact exported identifier** and **ending with a period (`.`)** (enforced by `godoclint`, `godot`, `revive`, `staticcheck` `ST1020`–`ST1022`, and Qodana `GoExportedElementShouldHaveComment`/`GoCommentStart`/`GoCommentLeadingSpace`):

- Document physical/clinical **units and bounds** (`height_cm`, `weight_kg`, `waking_heart_rate_bpm`, `breast_volume_ml`, `refractory_period_minutes`, `[0, 60]` DP).
- Document **concurrency safety** (safe for concurrent use vs. caller-synchronized), **nil/zero-value behavior**, and **sentinel/typed errors** callers can match with `errors.Is` / `errors.As`.
- Mark deprecated APIs with a dedicated paragraph: `// Deprecated: Use [ParseNonNil] instead.`

```go
// SPDX-License-Identifier: BSD-3-Clause

package desire

import "time"

// Pool represents an adult character's AD&D-style Desire Points state.
// Characters under 18 simulated years always have Max == 0 and Current == 0 (ADR-0020).
type Pool struct {
	// Current is the remaining Desire Points in the inclusive range [0, Max].
	// A value of 0 indicates SATISFIED and unconditionally blocks intercourse starts.
	Current int

	// Max is the biological ceiling in [0, 60] (0 for pre-adult characters).
	Max int

	// UpdatedAtSim is the simulated timestamp of the last checkpoint mutation.
	UpdatedAtSim time.Time
}

// HasDesire reports whether the pool is active (adult) and holds at least 1
// Desire Point (full encounter readiness additionally checks adult age >= 18,
// male refractory lockout, and partner visual affinity in character-registry).
// It never mutates the receiver and is safe for concurrent reads.
func (p Pool) HasDesire() bool {
	return p.Max > 0 && p.Current > 0 && p.Current <= p.Max
}
```

### 5.3 Runnable `Example*` Tests, Module `README.md` & `CHANGELOG.md`

- **Runnable `Example*` Functions (Enforced by `testableexamples` & `make test-race`):** Every shared package under `libs/` (and any reusable exported Go API) **must** include runnable `Example*` functions in `example_test.go` with verified `// Output:` (or `// Unordered output:`) comments so documentation is continuously compiled, executed, and rendered via `make doc` (`go doc -all -ex`):

```go
// SPDX-License-Identifier: BSD-3-Clause

package desire_test // Lives inside services/character-registry/internal/domain/desire/

import (
	"fmt"

	"github.com/ladrost/princesspink/services/character-registry/internal/domain/desire"
)

func ExamplePool_HasDesire() {
	satisfied := desire.Pool{Current: 0, Max: 36}
	ready := desire.Pool{Current: 18, Max: 36}

	fmt.Println(satisfied.HasDesire())
	fmt.Println(ready.HasDesire())
	// Output:
	// false
	// true
}
```
- **Per-Module & Per-Service `README.md`:** Every `libs/<module>/` and `services/<service>/` must include a complete, up-to-date `README.md` instantiated from [`docs/templates/lib-README.md`](templates/lib-README.md) or [`docs/templates/service-README.md`](templates/service-README.md) ([`docs/templates/README.md`](templates/README.md)) covering:
  1. Bounded responsibility, allowed/denied RBAC roles, and links to [`docs/Concept.md`](Concept.md) and governing ADRs.
  2. Owned PostgreSQL 19+ schema/tables (with `ADR-0024` Tier 0–3 encryption annotations) or encrypted SQLite reference/gamete artifacts.
  3. Exposed gRPC/Protobuf, HTTP, WebSocket (explicitly stating `USER_FACING` paired routes vs. `INTERNAL_DATA_TRANSFER` direct ownership per `ADR-0022`), and NATS JetStream subjects, plus Eco Modus tier (`ADR-0018`) and CLI subcommands.
  4. Operational `libs/config` environment variables & `*_FILE` secret paths.
  5. Local commands (`make check SERVICE=<name>`, `make doc SERVICE=<name>`, `make test-integration SERVICE=<name>`).
- **Per-Module & Per-Service `CHANGELOG.md` ([`#16`](https://github.com/ladrost/princesspink/issues/16)):** Every `libs/<name>/` and `services/<service>/` must maintain a [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) `CHANGELOG.md` instantiated from [`docs/templates/lib-CHANGELOG.md`](templates/lib-CHANGELOG.md) or [`docs/templates/service-CHANGELOG.md`](templates/service-CHANGELOG.md) alongside its `VERSION` file documenting user-visible, scientific, contract, and security changes per independent SemVer release. `.github/workflows/ci.yml` fails any PR missing `README.md`, `CHANGELOG.md`, or `VERSION` on any `libs/*` or `services/*` module.
- **Root Repository `CHANGELOG.md` (Milestone & Root-Scope Only):** Root [`CHANGELOG.md`](../CHANGELOG.md) carries **no monolithic platform SemVer** until at least **Phase 4** in [`docs/ROADMAP.md`](ROADMAP.md) is finished and signed off ([`docs/Concept.md` §3.5](Concept.md#35-independent-microservice-versioning)). Maintain root `CHANGELOG.md` (`## [Unreleased]` during active waves; promoted to a dated `## [Phase N — ...]` milestone heading plus an updated `Per-Module & Per-Service Changelogs` index at Wave/Phase sign-off) **strictly** for Phase/Wave sign-offs, accepted ADRs, workspace Go toolchain baseline upgrades, and cross-cutting root changes (`Makefile`, `.github/workflows/*`, `.golangci.yml`, `qodana.yaml`, `compose.yaml`, `deploy/local/`, `data/refdata/`). **Do not** update root `CHANGELOG.md` in single-module PRs, Dependabot PRs, or `prepare-release.yml` cascades—those belong solely in the affected module's own `CHANGELOG.md`.

### 5.4 High-Signal "Why" Comments, No Source-Code `TODO`s & Non-Go Contracts

- **Explain *Why*, Never *What*:** Use inline comments on non-trivial code to record scientific equation provenance and SQLite table keys, PRNG seed derivation formulas, `SELECT ... FOR UPDATE` canonical UUID locking order (deadlock prevention), `REPLAY_IMMUTABLE` guards, and security/RBAC invariants.
- **Zero Comment Bloat & Zero Dead Code:** Never write syntax-narrating noise (`// loop over users`, `// increment i`), and never commit commented-out code (Git history preserves removed code).
- **No Source-Code `TODO` / `FIXME` Comments (`docs/ROADMAP.md` Instead):** Never write `TODO` or `FIXME` comments in source code. Instead, edit the corresponding future task (or phase deliverable/continuity section if its task board has not yet been authored) in [`docs/ROADMAP.md`](ROADMAP.md) to document deferred work or future integration hooks, and never defer security, privacy, or zero-violence/zero-nudity enforcement.
- **Non-Go Contracts:**
  - `.proto` files: leading comments on every service, RPC, message, field, enum, enum value, and oneof (`buf` `COMMENTS` category, `ADR-0005`).
  - OpenAPI YAML (`docs/api/openapi/`): `# SPDX-License-Identifier: BSD-3-Clause`, `operationId`, `summary`, `description`, roles, headers, RFC 9457 error responses.
  - SQL migrations: file header comment + PostgreSQL `COMMENT ON TABLE` / `COMMENT ON COLUMN` on domain tables and append-only invariants.
  - `Makefile`: `##` target descriptions so `make help` stays accurate.
- **Zero-Bypass Policy (`nolintlint` + `revive`):** Bare `//nolint`, `//revive:disable`, or `//noinspection` directives fail CI. Only suppress a documented, unavoidable false positive by naming the exact linter and rationale: `//nolint:gosec // G115: value is clamped to [0, 60] above.`

---

## 6. Mandatory Shared Platform Libraries (`libs/*`)

Every microservice must use PrincessPink's six shared libraries under `libs/` rather than introducing competing third-party frameworks.

| Shared Module | Governing ADR | Replaces / Forbids | Mandatory Responsibility |
| :--- | :--- | :--- | :--- |
| **`libs/logging`** | [`ADR-0003`](architecture/ADR-0003-shared-logging-library.md) | Zap, Zerolog, `fmt.Println`, global `slog.*` | Stdlib `log/slog` JSON stdout logger, `ContextHandler`, PII/secret `ReplaceAttr`, `NewTestLogger(t)`, Gin/gRPC/NATS hooks. |
| **`libs/telemetry`** | [`ADR-0004`](architecture/ADR-0004-shared-opentelemetry-observability.md) | Ad-hoc Jaeger/Prom setup, `WithInsecure()` in cloud | OTel `Init`/`Shutdown`, W3C Trace Context + `NATSHeaderCarrier`, Prometheus `/metrics`, `/healthz`, `/readyz`. |
| **`libs/proto`** | [`ADR-0005`](architecture/ADR-0005-shared-grpc-protobuf-contracts.md) | Raw `protoc` scripts, `insecure.NewCredentials()` in cloud | `buf`-governed `.proto` schemas, committed `gen/go/`, `grpcutil` PQ mTLS factories, interceptors & `grpc.health.v1`. |
| **`libs/config`** | [`ADR-0006`](architecture/ADR-0006-shared-configuration-library.md) | Viper, scattered `os.Getenv`, implicit `.env`, magic bio constants | Typed `config.Load[T](ctx)`, `*_FILE` secret/KEK indirection, `config.Secret` redaction, PQ Hybrid TLS 1.3 & PG 19+ fail-fast. |
| **`libs/uuid`** | [`ADR-0007`](architecture/ADR-0007-shared-uuid-utilities.md) | Direct `google/uuid` imports, UUIDv4 for entities, UUID as secrets | RFC 9562 UUIDv7 `NewV7`/`ParseNonNil`, typed IDs, safe canonical SQLite artifact filename builders. |
| **`libs/crypto`** | [`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) | Hand-rolled AES/HMAC, CGo SQLCipher, classical-only KEK/JWT wrappers | `ppenc1` AEAD (`AES-256-GCM`/`XChaCha20-Poly1305`) with row/column/path AAD, `HKDF-SHA-384`, `HMAC-SHA-384` blind indexes, `_ppenc` JSONB fields, `hpke.MLKEM1024P384()` DEK wrap, FIPS 204 `ML-DSA-65`/`87`, `ppenc-stream1` Blob AEAD, pure-Go `sqlitevfs`. |

### 6.1 Structured Non-PII Logging (`libs/logging`, `ADR-0003`)

- Always inject `*slog.Logger` constructed by `libs/logging` (with immutable `service_name`, `service_version`, `git_commit`, `environment`) and call **context-aware methods** (`InfoContext`, `WarnContext`, `ErrorContext`)—enforced by `sloglint` (`no-global: all`, `context: all`).
- `ContextHandler` automatically attaches `trace_id`, `span_id`, `correlation_id`, `user_uuid`, `group_id`, `character_uuid`, and `world_server_id` when present on `ctx`.
- **Zero PII & Zero Secrets:** Never log emails, passwords, MFA secrets, raw JWTs, session cookies, DSNs, or raw chat message bodies. Log non-PII `user_uuid` only; `ReplaceAttr` provides defense-in-depth redaction (`[REDACTED]`).
- Use `logging.NewTestLogger(t)` in unit and simulation tests so assertions inspect structured records cleanly without polluting test stdout.

### 6.2 OpenTelemetry Tracing, Metrics & Probes (`libs/telemetry`, `ADR-0004`)

- Initialize telemetry **once** in `main()` via `telemetry.Init(ctx, cfg)` and invoke bounded `Shutdown(shutdownCtx)` on `SIGTERM`/`SIGINT`.
- Always end created spans (`defer span.End()`) and record errors on span failure (enforced by `spancheck`).
- Propagate W3C Trace Context (`traceparent`, `tracestate`) and Baggage across Gin (`otelgin`), gRPC (`otelgrpc`), NATS (`NATSHeaderCarrier`), and WebSocket handshakes.
- **Prometheus Naming & Strict Cardinality Rule (`promlinter`):**
  - Name metrics `princesspink_<domain>_<metric>_<unit>` (for example, `princesspink_sheet_fanout_duration_seconds`, `princesspink_chat_ws_active_connections`).
  - **NEVER** use unbounded identifiers (`character_uuid`, `user_uuid`, `group_id`, `ejaculation_id`, `connection_id`, raw URL paths) as Prometheus labels—attach those strictly to OpenTelemetry span attributes and `slog` records.
- Serve `/healthz`, `/readyz`, and `/metrics` on internal admin port `:9090` (**never** exposed on public ingress); use TLS 1.3 / mTLS for OTLP export and `/metrics` in `dev`, `staging`, and `prod` (never `otlptracegrpc.WithInsecure()` in cloud).

### 6.3 gRPC, Protocol Buffers & `buf` Workflow (`libs/proto`, `ADR-0005`)

- **Single Source of Truth ([`docs/api/README.md` §1.1](api/README.md#11-phase-0--phase-1-single-source-of-truth-promotion-rule)):** Completed in Phase 1 (`P1-06` / `#107`)—all authoritative `.proto` files, `buf.yaml`, `buf.gen.yaml`, committed Go bindings (`gen/go/`), and `grpcutil` live exclusively under [`libs/proto/`](../libs/proto/) (retired Phase 0 `docs/api/proto/` blueprints were deleted).
- **Contract Evolution Rules:**
  - Package `princesspink.<domain>.v1` evolves **additively only**—never renumber, retype, or remove fields; reserve retired numbers and names (`reserved 7; reserved "old_field";`); create `v2` for breaking changes.
  - Every RPC `Foo` takes dedicated `FooRequest` and returns `FooResponse` (never `google.protobuf.Empty`).
  - Prefix enum values with the enum name and start with `<ENUM>_UNSPECIFIED = 0`.
  - Use proto3 `optional` for nullable scalars/fields and always read fields via generated getters (`req.GetGroupId()`, enforced by `protogetter`).
- **Required Commands After Editing Any `.proto` File:**

```bash
make proto-lint      # Enforces buf STANDARD + COMMENTS (ADR-0014)
make proto-breaking  # Verifies wire & Go compatibility against main
make proto-gen       # Regenerates libs/proto/gen/go/ (MUST be committed!)
make proto-gen-check # Verifies zero uncommitted diffs under libs/proto/gen/go/
```

- Always build gRPC servers and clients through `libs/proto/grpcutil` (`NewServer`, `NewClient`, `DialClient`, `TLSConfigFromFileOptions`, `TLSConfigFromServerConfig`, `TLSConfigFromServerAndEncryption`) so mandatory cloud **mTLS (TLS 1.3)**, `otelgrpc`, `slog` interceptors, panic recovery, default deadlines, and `grpc.health.v1.Health` apply uniformly. *(New client-TLS/dial helpers `DialClient`, `TLSConfigFromFileOptions`, and `TLSConfigFromServerAndEncryption` are staged under `libs/proto/CHANGELOG.md` `[Unreleased]` for Wave `2B`–`2E` adoption.)*

### 6.4 Typed 12-Factor Configuration & Secrets (`libs/config`, `ADR-0006`)

- Define a service-local `internal/config.Config` struct embedding shared `libs/config` blocks (`ServiceInfo`, `ServerConfig`, `GRPCClientTLSConfig` *(staged under `libs/config/CHANGELOG.md` `[Unreleased]` for outbound `GRPC_CLIENT_TLS_*` overrides)*, `WebSocketConfig`, `PostgresConfig`, `EncryptionConfig`, `NATSConfig`, `TelemetryConfig`, `LogConfig`, `SQLiteConfig`, `EcoModeConfig`, `SysAdminAzureConfig`) and load it once at startup with `config.Load[Config](ctx)`.
- **Secret Handling:** Wrap every secret in `config.Secret` (whose `String()`, `MarshalJSON()`, and `LogValue()` always emit `"[REDACTED]"`) and read secrets via `*_FILE` indirection (Azure Key Vault Secrets Store CSI in AKS; `.local/secrets/*` mode `0600` locally).
- **Cloud Encryption, PQ TLS & PG 19+ Fail-Fast (`ADR-0001`, `ADR-0012`, `ADR-0024`):** In `dev`, `staging`, and `prod`, `config.Load` fails immediately before opening any listener if TLS 1.3 / mTLS or Post-Quantum Hybrid TLS (`TLS_PQ_REQUIRED=true`) is disabled, if `EncryptionConfig` keys are missing/weak/reused, if PostgreSQL `sslmode != verify-full` or removed PG 18 `io_workers` / forbidden `io_uring` is set, if plaintext `ws://` or wildcard `*` `AllowedOrigins` is passed, or if `local_mock` SysAdmin auth is selected.
- **No Scientific Magic Constants in Env Vars:** Operational config (`libs/config`) controls ports, timeouts, pool sizes, and endpoints only—never biological rates, probabilities, or progression curves.

### 6.5 RFC 9562 UUIDv7 & Safe SQLite Filenames (`libs/uuid`, `ADR-0007`)

- Generate all entity, event, outbox, and correlation IDs as time-ordered **RFC 9562 UUIDv7** via `libs/uuid` (`NewV7()`), matching PostgreSQL 19+ native `uuidv7()`. Do not import `github.com/google/uuid` directly or generate UUIDv4 for domain entities.
- Validate all incoming IDs at HTTP/gRPC/NATS boundaries with `uuid.ParseNonNil(...)`, rejecting nil (`00000000-0000-0000-0000-000000000000`) and malformed UUIDs with `400 Bad Request` / `codes.InvalidArgument`.
- **SQLite Path-Traversal Prevention:** Construct per-female and per-ejaculation SQLite artifact filenames **strictly** through `libs/uuid` canonical lowercase helpers (`egg_reserve_<uuid>.sqlite.enc`, `ejaculation_<uuid>.sqlite.enc`), never concatenating untrusted raw strings into filesystem or Azure Blob paths.
- **Cryptographic Secret Boundary:** Because UUIDv7 embeds a millisecond timestamp, **never** use UUIDs for session IDs, refresh tokens, CSRF tokens, password-reset codes, email-verification tokens, or invite secrets. Generate security tokens strictly with `crypto/rand` (≥ 256 bits) and store only their **SHA-384** hashes in PostgreSQL ([`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)).

### 6.6 Quantum-Safe Cryptography, Encryption at Rest & Column/Field AEAD (`libs/crypto`, `ADR-0024`)

Every stateful microservice storing PII, credentials, private messages, character names, genomes, hereditary cancer risks, PRNG seeds, rationales, audit states, outbox payloads, or SQLite gamete artifacts **must** use **`libs/crypto`** (pure Go 1.27.5, `CGO_ENABLED=0`, implemented in Phase 1 `P1-20` / `#131` — see [`libs/crypto/README.md`](../libs/crypto/README.md)):

- **Per-Schema Isolated KEK & DEK Ring:** Load strictly the owning schema's Root KEK via `EncryptionConfig` (`<SCHEMA>_KEK_FILE`) and unwrap DEKs from `<schema>.encryption_keys` (`hpke.MLKEM1024P384() + HKDF-SHA-384 + AES-256-GCM`). Never share KEKs across bounded contexts.
- **Mandatory Row/Column/Path AAD:** Every `Seal` / `Open` call must pass canonical structured AAD (`<schema>.<table>.<column>|<pk_uuid>|<key_version>`, plus `<json_pointer_path>` for Tier 3 `{"_ppenc": "..."}` JSONB fields) so transplanting ciphertexts across rows or columns fails AEAD authentication immediately.
- **Blind Indexing (`HMAC-SHA-384`):** For encrypted columns requiring `UNIQUE` or exact-match queries (`users.email_bidx`, `gm_campaign_presets.name_bidx`), normalize canonically, compute `libs/crypto.BlindIndex` with an independent HKDF-derived blind-index subkey, and never log or pass plaintext in unparameterized SQL.
- **Post-Quantum Signatures & Transport:** Sign access JWTs and read-only scientific SQLite manifests with Go 1.27.5 native **`crypto/mldsa` (`ML-DSA-65`)** and rely on `libs/config` (`TLS_PQ_REQUIRED=true`) for mandatory **Post-Quantum Hybrid TLS 1.3** (`SecP384r1MLKEM1024`, `X25519MLKEM768`, `SecP256r1MLKEM768`, `MLKEM1024`) across all cloud hops.

---

## 7. Persistence, Events & Scientific Simulation Engineering

### 7.1 PostgreSQL 19+ Engineering (`pgx/v5`, ≥3NF Acyclic Schemas, `RETURNING OLD, NEW`, `REPACK`)

PrincessPink mandates **PostgreSQL 19+** ([`ADR-0001`](architecture/ADR-0001-minimum-postgresql-version.md)) accessed exclusively via **`pgx/v5`** with parameterized queries (zero SQL string concatenation):

1. **Authoritative Schema & Encryption Reference:** Implement migrations strictly matching the ≥3NF, **zero-cycle**, Tier 0–3 column-/field-encrypted DDL in [`docs/domain/data-models.md`](domain/data-models.md) (including Level-0 `<schema>.encryption_keys` DEK rings, zero mutual FK cycles, and zero self-referential FK loops).
2. **Leverage PostgreSQL 19 Native Features:**
   - Use native `DEFAULT uuidv7()` on primary keys and `data_checksums = on`.
   - Use **`RETURNING OLD, NEW`** inside `UPDATE` statements for single-round-trip atomic encrypted audit capture (`user_admin.audit_logs`), race-free `NPC_OWNERSHIP_CLAIM`, and atomic `CHARACTER_TRANSFER` acceptance/reversal.
   - Use **`ON CONFLICT DO SELECT`** for atomic single-round-trip get-or-create upserts (e.g., DM channels, daily XP cap buckets, idempotent bootstrap seeds).
   - Use lock-free **`REPACK (CONCURRENTLY)`** after online column re-encryption rotations and for bloat reclamation on append-heavy tables.
   - Use bounded **`WITH RECURSIVE ... CYCLE`** (optionally paired with PostgreSQL 19 **SQL/PGQ**, `max_depth = 10`, `max_nodes = 250`) for pedigree-collapse-safe lineage DAG traversal (`LineageService`).
   - **AIO Guardrail:** Use PostgreSQL 19 auto-scaling `io_method = worker` (`io_min_workers`/`io_max_workers`); **never** supply removed PG 18 `io_workers` or forbidden `io_uring` on Azure Database for PostgreSQL Flexible Server.
3. **Locking & Concurrency Safety:**
   - Prevent deadlocks on multi-character operations (`ValidateSimulationPairAndTimelines` for 2-character simulation pairs) by locking character rows via `SELECT ... FOR UPDATE` in **canonical ascending UUID order** (`min(id1, id2)` then `max(id1, id2)`).
   - Respect PostgreSQL `EXCLUDE USING gist` temporal non-overlap constraints on `character_registry.pregnancies` and partial unique indexes (`UNIQUE (character_id) WHERE status = 'PENDING'` on `character_transfers`, single active `LIVE_PRIMARY` Group per character).
4. **Migration Discipline:**
   - Embed numbered, idempotent SQL migrations inside `services/<svc>/internal/repository/migrations/` via `//go:embed`.
   - Execute migrations exclusively through `<service> migrate` Jobs using `<schema>_migrator` credentials—never inside `serve` startup.
   - Include `COMMENT ON TABLE` / `COMMENT ON COLUMN` (recording `ADR-0024` Tier 0–3 encryption classification) and explicit `REVOKE UPDATE, DELETE` on append-only ledgers (`user_admin.audit_logs`, `user_admin.user_consents`, `character_registry.character_attribute_history`, `economy.ledger_transactions`, `economy.ledger_postings`, `gamification.xp_ledger`, `stats.export_audits`, `chat.moderation_logs`) plus `REVOKE DELETE` on `<schema>.encryption_keys`, `user_admin.user_erasure_keys`, and `user_admin.gdpr_requests`. Never copy raw user PII into `user_admin.audit_logs` ([`ADR-0025`](architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)).

### 7.2 Transactional Outbox & Idempotent NATS JetStream Consumers

Never call NATS `Publish` inside a business handler after `tx.Commit()` without a durable outbox—a crash between DB commit and NATS publish causes silent state divergence across microservices.

```mermaid
sequenceDiagram
    participant Svc as Stateful Service (e.g., user-admin)
    participant PG as PostgreSQL 19+ (<schema>.*)
    participant Relay as Outbox Relay Goroutine
    participant NATS as NATS JetStream (PQ TLS 1.3 / mTLS)
    participant Cons as Idempotent Consumer (e.g., stats-ingestor)

    Svc->>PG: BEGIN TX
    Svc->>PG: Domain DML (RETURNING OLD, NEW -> encrypted audit_logs)
    Svc->>PG: INSERT INTO <schema>.outbox_events (id=uuidv7(), payload_enc=ppenc1(EventEnvelope))
    Svc->>PG: COMMIT TX (atomic!)
    Relay->>PG: Poll unpublished outbox_events (FOR UPDATE SKIP LOCKED)
    Relay->>NATS: Publish Protobuf EventEnvelope + W3C traceparent + Nats-Msg-Id=event_id
    Relay->>PG: Mark outbox_events.published_at = now()
    NATS-->>Cons: Durable Pull Consumer (DeliverAll, AckExplicit)
    Cons->>Cons: Deduplicate on event_id (UNIQUE constraint / ingested_events) -> Ack()
```

**Mandatory Event Rules:**
- Wrap every domain event in `princesspink.common.v1.EventEnvelope` carrying `event_id` (UUIDv7), `correlation_id`, `service_version`, and zero PII.
- Set `Nats-Msg-Id` to `event_id` for JetStream deduplication AND enforce consumer-side DB idempotency (`ON CONFLICT (event_id) DO NOTHING`) because delivery is **at-least-once**.
- Pre-register durable pull consumers (`DeliverAll`, `AckExplicit`, stream `MaxAge >= 14 days`) during Stage 6 Setup so Eco Modus sleeping tiers (`statistics`, `gameplay-sheets`, `simulation`) resume with zero lost facts ([`ADR-0018`](architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)).

### 7.3 Pure-Go SQLite (`modernc.org/sqlite`): Encrypted Reference Curves & Gamete Artifacts

Use pure-Go **`modernc.org/sqlite`** paired with **`libs/crypto/sqlitevfs`** & **`ppenc-stream1`** ([`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)) exclusively to preserve `CGO_ENABLED=0` static Linux builds across all four SQLite persistence patterns ([`docs/domain/data-models.md` §6](domain/data-models.md#6-local--artifact-sqlite-data-models-simulation--reference-context)):

| SQLite Pattern | Open Flags / Encryption & Concurrency Mode | Mandatory Engineering Rules |
| :--- | :--- | :--- |
| **Read-Only Scientific Reference DBs** (`desire_reference_curves.sqlite`, `mammary_reference_curves.sqlite`, `genetics_reference.sqlite`, etc.) | `?mode=ro&immutable=1` + `ML-DSA-65` & `SHA-384` manifest verification | Verify `dataset_metadata.{content_sha384,signature_mldsa65}` against trusted build key at startup and keep `dataset_metadata.scientific_sources` aligned with [`docs/BIOLOGY_SCIENTIST_GUIDE.md`](BIOLOGY_SCIENTIST_GUIDE.md); unlimited horizontal `Deployment` scaling; **zero hardcoded biological constants in Go code**. |
| **Per-Female Egg-Reserve DB** (`egg_reserve_<character_uuid>.sqlite.enc`) | `libs/crypto/sqlitevfs` (`PRAGMA reserve_bytes=28`) + per-UUID Blob lease + `ppenc-stream1` | Validate filename strictly via `libs/uuid`; wrap unique per-female 256-bit DEK via `hpke.MLKEM1024P384()` in `artifact_dek_wrapped`; encrypt `haploid_dna_enc`/`surface_profile_enc`/`prng_seed_enc`; retain permanently in CMK Azure Blob `egg-reserves`; flush `PRAGMA wal_checkpoint(TRUNCATE)` + stream-seal + release lease on `SIGTERM`. |
| **Per-Ejaculation Sperm-Cohort DB** (`ejaculation_<event_uuid>.sqlite.enc`) | RAM `tmpfs` (`emptyDir: Memory`) / `sqlitevfs` → sealed `ppenc-stream1` | Validate filename via `libs/uuid`; unique per-event ML-KEM-1024-wrapped DEK enabling **instant crypto-shredding** upon TTL expiry; encrypt `haploid_dna_enc`/`surface_profile_enc`/`prng_seed_enc`; upload to CMK Blob `ejaculation-cohorts`. |
| **Optional Ephemeral Calculation Cache** | Single-writer CMK `StatefulSet` PVC + `libs/crypto/sqlitevfs` + WAL | Zero plaintext disk/WAL pages; column-level `*_enc` on cached biological data; must remain 100% rebuildable from PostgreSQL 19+ (`character_registry.*`). |

### 7.4 Deterministic Stochasticity (`math/rand/v2`) & Scientific Traceability

Every probabilistic biological, genetic, founder-generation, or AD&D tabletop roll in PrincessPink **must** be 100% reproducible given identical inputs:

- **Never use global `math/rand` or unseeded randomness** in simulation code. (Use `crypto/rand` strictly for security secrets, passwords, salts, keys, and tokens—never for simulation PRNGs!)
- **Canonical Seed Derivation (`math/rand/v2`):** Derive a 32-byte ChaCha8 seed via SHA-256 over canonical domain keys (extending the conceptual `(group_id, sim_tick, event_id)` tuple with a domain-separating `subsystem_tag` so concurrent simulation workers at the same tick draw independent streams):
  - `GROUP` runs: `(group_id, sim_tick, event_id, subsystem_tag)`
  - `PLAYER_STANDALONE` runs: `("standalone", simulation_run_id, simulated_at_sim, subsystem_tag)`
  - `SYSTEM_SEED` bootstrap: `("system_seed", manifest_version, cohort_index, subsystem_tag)`
- **Cross-Go-Release Stream Stability:** Because Go's semi-annual upgrades (`#75`) guarantee byte-level stability for raw `rand.ChaCha8.Uint64()` streams while derived helpers may evolve, critical longitudinal cohort draws derive uniforms directly from `ChaCha8.Uint64()` and are guarded by golden-vector tests in `make test-sim`.
- **Always stamp `service_version`** (from `-ldflags` / `VERSION`) and the reference dataset `semantic_version` onto persisted outcomes and emitted events so historical cohorts remain scientifically auditable across upgrades.

```go
// SPDX-License-Identifier: BSD-3-Clause

package prng

import (
	"crypto/sha256"
	"encoding/binary"
	"math/rand/v2"
)

// NewDeterministic constructs a reproducible [rand.Rand] backed by ChaCha8
// seeded strictly from canonical simulation coordinates (Concept §4.4).
//
// Pass non-empty components such as (groupID, simTick, eventID, subsystem) for
// GROUP runs or ("standalone", runID, simTick, subsystem) for PLAYER_STANDALONE
// runs. Do NOT use this generator for cryptographic tokens or secrets.
func NewDeterministic(parts ...string) *rand.Rand {
	var buf []byte
	for _, p := range parts {
		// Length-prefix framing prevents ambiguous concatenation such as ("ab","c") vs ("a","bc").
		buf = binary.AppendUvarint(buf, uint64(len(p)))
		buf = append(buf, p...)
	}
	seed := sha256.Sum256(buf)
	return rand.New(rand.NewChaCha8(seed))
}
```

### 7.5 Critical Domain Invariants Every Developer Must Preserve

Before modifying any character, lineage, transfer, simulation, gamification, or statistics service, verify these non-negotiable domain invariants:

| Domain Area | Hard Engineering Invariant | Authoritative Spec |
| :--- | :--- | :--- |
| **Immutable Life History & Fractioned Life Segments (`REPLAY_IMMUTABLE`, `ADR-0027`)** | Append-only `character_attribute_history` (`REVOKE UPDATE, DELETE`) paired with disjoint `character_simulated_segments` (`EXCLUDE USING gist`, `REVOKE DELETE`, seal trigger; `simulated_until_sim` retained strictly as `MAX(end_sim)` compatibility mirror). Auto-clamp `LIVE_PRIMARY` → `REPLAY_IMMUTABLE` at next-segment boundary $G_{\text{end}}$; evaluate unsimulated gap reads purely via zero-write deterministic projection (`is_projected_unsimulated = true`). Once inside $S(C)$ or `life_simulation_status == COMPLETED`, reject all manual/Player/GM edits, male edits, non-pregnancy edits, and `date_of_death` edits; only validated reappearance pregnancies (`ValidateFemaleBiologicalWindow`, 6 gates) or standalone conceptions (`STANDALONE_GESTATION`/`STANDALONE_PRENATAL_LOSS`) may append allow-listed pregnancy-mutable maternal keys across `[started_at_sim, recovery_end_sim]` (+ persistent `rh_sensitized`). | [`ADR-0027`](architecture/ADR-0027-fractioned-character-life-segments-and-standalone-timeline-semantics.md), [`Concept.md` §2.8](Concept.md), [`data-models.md` §5.4](domain/data-models.md) |
| **Irreversible Player Post-Death Gap Decision & Attention Dialog (`ADR-0027`)** | When a character hits `date_of_death` while unsimulated earlier gaps remain ($U(C) \neq \emptyset$), lock `date_of_death` permanently and set `post_death_gap_decision = PENDING` (holding new gap starts without forcing immediate choice; `REPLAY_IMMUTABLE` stays allowed). Only the owning Player (`owner_user_id == actor_user_id`) may enter the permanently irreversible choice (`LOCK_LIFE_FINAL` -> `COMPLETED` vs. `ALLOW_GAP_SIMULATION` -> gaps unlocked without recalculating `date_of_death`) via an accessible pure-Go HTML/HTMX **Attention Confirmation Dialog** (`role="alertdialog"`, `acknowledged_irreversible = true` server-validated) sealed by a PostgreSQL `BEFORE UPDATE` immutability trigger. | [`ADR-0027`](architecture/ADR-0027-fractioned-character-life-segments-and-standalone-timeline-semantics.md), [`Concept.md` §2.8.6](Concept.md#286-fractioned-character-life-segments-unsimulated-gaps--irreversible-player-post-death-gap-decision-adr-0027) |
| **Strict 2-Character Simulation Initiation & Fixed-`T_sim` Non-Aging Standalone** | **Always strictly 1 `MALE` + 1 `FEMALE`** via two scalar UUID fields (never an array; never 1 or >2). Both characters must be **adults (`>= 18` simulated years)**, simultaneously alive, biologically fertile (`fertility_score > 0`), and willing (`DP > 0`). Inside Groups: managing `GAME_MASTER` only. `PLAYER_STANDALONE`: mutual owner of BOTH characters, BOTH outside all non-`ARCHIVED` Groups, neither `post_death_gap_decision == PENDING` nor `life_simulation_status == COMPLETED`, `T_sim` & projected `[T_sim, recovery_end_sim]` strictly outside ALL Group timelines, simulated segments, prior pregnancies & locked `date_of_death` — **strictly fixed-`T_sim` non-aging** (zero `character_simulated_segments`, zero `simulated_until_sim` advance; pregnancy-only maternal overlay strictly on conception). | [`Concept.md` §2.10](Concept.md#210-simulation-initiation-group-timeline-isolation--two-character-pair-rules), [`ADR-0027`](architecture/ADR-0027-fractioned-character-life-segments-and-standalone-timeline-semantics.md), [`group.proto`](../libs/proto/princesspink/useradmin/v1/group.proto) |
| **Desire Points (`DP`) & Zero-Erection Lock** | Adult (`>= 18` yrs) post-pubertal pool `Current / Max DP` (`0 / 0` `PRE_PUBERTAL` child/minor lock), evaluated authoritatively inside `character-registry`. At `0 DP` (`SATISFIED`), unconditionally block ALL intercourse/simulation starts (`codes.FailedPrecondition`). At `0 DP` or male refractory lockout, `effective_erection_quality = 0` (`erection_achievable = false`), **never bypassed even by `VIAGRA`**. Isolate `REPLAY_IMMUTABLE` depletion in `group_desire_checkpoints`. | [`ADR-0020`](architecture/ADR-0020-character-desire-points-and-biological-recovery.md) |
| **Clinical Female Breast Size & Portrait Isolation** | Neutral clinical text/metrics only; hard `PRE_PUBERTAL` (`0 mL`) & under-18 attraction child-safety lock. **`portrait-renderer` and `attr-portrait-traits` must NEVER receive breast fields.** Gestational mastalgia feeds `ADR-0020` `comfort_factor`; male visual affinity never bypasses `0 DP` / refractory lockout; `breast_cancer_genetic_risk` hidden in `REALISTIC_FOG`. | [`ADR-0021`](architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md) |
| **Lineage Cross-Owner Redaction** | Project every lineage node server-side inside `character-registry` via compile-time Protobuf `oneof`: clickable `OwnedLineageNode` vs. non-clickable **`RedactedLineageNode` containing ONLY `(uuid, name, date_of_birth)`**—zero portraits, death date, gender, blood type, owner ID, or stats. Partition caches strictly by `viewer_user_id`. | [`Concept.md` §2.12](Concept.md#212-player-character-lineage-interactive-family-tree-cross-owner-redaction--uiux) |
| **Async Character Transfers** | Both `GIFT` and `REQUEST` require explicit dual Player acceptance (`CHECK`), 1-week UTC lazy expiry (`expires_at > NOW()`), max 3× prolongation strictly by `initiator_user_id`. `IN_GROUP` reversible **only** by managing GM while `G.status != ARCHIVED`; `OUTSIDE_GROUP` permanently irreversible immediately upon dual acceptance. | [`Concept.md` §2.11](Concept.md#211-player-to-player-character-transfers-requestgift-async-expiration-reversibility--uiux) |
| **Zero-Distortion Player AD&D Progression** | XP & Levels `1–20` live strictly in `gamification.*` keyed by `user_id`—**never** mutating `character_registry.*`, biological probabilities, `d20` rolls, Desire Points, or RBAC roles. Enforce `UNIQUE (idempotency_key)`, `xp_daily_caps`, zero-XP anti-farming firewall, `REALISTIC_FOG` deferral, and `SCIENTIST`/`SYSTEM_ADMIN` exclusion. | [`ADR-0019`](architecture/ADR-0019-player-experience-and-add-class-level-system.md) |
| **Scientific Disclosure Control & Research Proposals (`stats-*`)** | De-identified `stats.*` CQRS schema only (keyed HMAC subject hashes, zero PII), mandatory **k-anonymity (`k >= 10`)** + complementary secondary suppression, strictly aggregate-only audited exports, non-mutating literature-cited `stats.research_change_*` proposals (`/science/change-requests*`), and zero network route back to OLTP subnets. | [`ADR-0015`](architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`BIOLOGY_SCIENTIST_GUIDE.md`](BIOLOGY_SCIENTIST_GUIDE.md) |
| **Love Pound In-Game Currency & Double-Entry Economy (`economy-service`)** | Exact integer minor units exclusively (**`1 Love Pound = 100 Love pennies`**, `BIGINT` `amount_pennies` / Go `int64` / Protobuf `int64` — **zero floats**); deferred zero-sum double-entry `economy.ledger_postings` (`REVOKE UPDATE, DELETE`) with canonical UUID-ordered `SELECT ... FOR UPDATE`; all prices, founder endowments, incomes, and age-stepped child support sourced from `ML-DSA-65`-signed `economy_reference_curves.sqlite` (zero hardcoded magic numbers); Group-isolated `CHARACTER_GROUP` purses with cross-Group GM anti-inflation firewall & `starter_locked_pennies` founder-farming holds; `REPLAY_IMMUTABLE` historical drug checkboxes never mutated by wallet state; zero child-support obligation on `PRENATAL_LOSS` & humane `50%` arrears garnishment (zero violence/child harm); 100% virtual (zero real money, zero biological stat buffs or XP purchases); `SCIENTIST` & `SYSTEM_ADMIN` strictly denied (`403`). | [`ADR-0026`](architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md), [`Concept.md` §2.16](Concept.md#216-in-game-currency-love-pound--love-pennies-reproductive-pricing-child-support--role-play-economy) |

---

## 8. Edge Web, Authentication, Security & WebSocket Engineering

### 8.1 Strict 6-Page Public Allow-List, Default-Deny Login Wall & RFC 9457 Errors

Per [`ADR-0013`](architecture/ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0016`](architecture/ADR-0016-technical-system-administration.md), and [`ADR-0017`](architecture/ADR-0017-system-setup-and-bootstrap-process.md):

- **Exactly Six (6) Public Webpages Only:** `/` (Landing Page), `/imprint`, `/privacy`, `/auth/sign-in`, `/auth/sign-up`, and `/auth/password-reset` (plus their auth submission handlers and immutable `/static/*` theme assets). Never add a 7th public webpage, never expose `/setup`/`/install`/`/public/*`/`/metrics`, and unconditionally return **`404 Not Found`** on public-edge requests to `/admin/system/*`.
- **Default-Deny Login Wall Everywhere Else:** Every other route (`/pages/:slug`, `/portal/*`, `/sheets/*`, `/gm/*`, `/chat/*`, `/science/*`, `/portraits/*`, `/admin/website/*`, `/admin/users/*`, `wss://`) requires an authenticated session and explicit RBAC authorization (`303 See Other` → `/auth/sign-in?next=<validated-same-origin-path>` for HTML; `401 Unauthorized` for API/HTMX/WebSockets; `403 Forbidden` for wrong role—**before** querying Eco Modus).
- **Mandatory Edge Security Headers:**
  - `Cache-Control: private, no-store` and `Vary: Cookie, Authorization` on `/auth/*` and **all** authenticated responses.
  - Strict `Content-Security-Policy` with **zero `unsafe-inline` scripts** and zero external third-party CDNs.
  - Pure-Go HTML escaping (`html/template` / `templ`) and server-side allow-list HTML sanitization for Markdown-authored static pages.
  - CSRF synchronizer token (`X-CSRF-Token`) on all state-changing cookie-authenticated requests.
- **Standardized JSON Errors:** Return **RFC 9457 Problem Details** (`application/problem+json`) carrying `type`, `title`, `status`, `code`, `detail`, `correlation_id`, and `service_version` ([`docs/api/README.md` §3.3](api/README.md#33-standardized-error-responses-rfc-9457-problem-details)).

### 8.2 Authentication, 4-Role RBAC & Defense-in-Depth Authorization

Enforce authorization **twice**—at `frontend-gateway` (coarse route + role + revocation cache) **and** synchronously in backend services via `user-admin.AuthorizationService` (`ADR-0010`):

- **Cryptography ([`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)):** Hash passwords with `golang.org/x/crypto/argon2` (Argon2id: ≥ 64 MiB memory, time 3, parallelism ≥ 2, 16-byte `crypto/rand` salt, 32-byte key) wrapped in `libs/crypto` `ppenc1` AEAD (`password_hash_enc`), guarded by a bounded concurrency semaphore and constant-time dummy hashing on unknown `email_bidx` lookups. Issue short-lived (`10–15 min`) non-PII **FIPS 204 `ML-DSA-65`** (+ transitional `Ed25519` JWKS) access JWTs paired with rotating `HttpOnly; Secure; SameSite=Strict` refresh cookies stored as **SHA-384** digests with reuse detection (configure edge header buffers `>= 16 KiB` for `ML-DSA-65` JWTs).
- **4-Role Governance Invariants:**
  - Public SignUp (`/auth/sign-up`) accepts strictly typed `RegistrationRole` (`PLAYER` | `SCIENTIST` only). Never permit registering `GAME_MASTER` or `SYSTEM_ADMIN`.
  - `PLAYER` → `GAME_MASTER` occurs strictly via peer `GM_PROMOTION_REQUEST` (`requester != target_gm`), except the very first GM nominated by MFA-verified `SYSTEM_ADMIN` when `active_gm_count == 0`.
  - `SYSTEM_ADMIN` is provisioned **strictly via sealed setup bootstrap** (`user_admin.system_state`) and obeys **hard single-role exclusivity** (cannot hold `PLAYER`, `GAME_MASTER`, or `SCIENTIST`, own characters, join Groups, chat, view `/science/*`, or start simulations).
  - `SCIENTIST` is strictly read-only, non-PII, non-gameplay (`/science/*` + permitted `/portal/*` summaries only; denied sheets, Groups, chat, GM promotion, and simulation starts).
  - Omit generic `UpdateUserRole` RPCs; route all role mutations and bans through `RoleGovernanceService` and propagate `user.session.revoked` / `user.banned` / `user.gm_role.revoked` immediately over NATS JetStream.

### 8.3 WebSocket Engineering & Binary Classification (`ADR-0022`)

Before implementing **any** WebSocket endpoint, classify it explicitly under [`ADR-0022`](architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md) and register it in [`docs/api/websockets/websocket-contracts-v1.md`](api/websockets/websocket-contracts-v1.md):

| Rule | Class A: `USER_FACING` | Class B: `INTERNAL_DATA_TRANSFER` |
| :--- | :--- | :--- |
| **Paired Website / UI Service** | **Mandatory 1:1 Go + Gin `frontend-*` counterpart** (e.g., `frontend-chat` for `/chat/ws`) rendering full accessible browser HTML/HTMX UI/UX (`ARIA` live regions, reconnect banners). Zero headless user-facing sockets. | **Explicitly Exempt (Forbidden to add dummy UI).** Prefer mTLS gRPC streaming or NATS JetStream first; if a WS is needed, **the asking microservice handles the client lifecycle directly**. |
| **Network & Auth** | Behind default-deny login wall (`zero public WebSockets on the 6 public pages`), `HttpOnly; Secure; SameSite=Strict` cookie auth (**never `?token=` in URL**), exact `Origin` allow-list (anti-CSWSH), immediate revocation close (`1008`/`4401`). | Strictly private VNet subnets (`snet-*`) via NSG + default-deny `NetworkPolicy`; zero route from `snet-ingress` or `frontend-gateway`; mandatory **mTLS `wss://` (TLS 1.3)** + SPIFFE peer SAN check (`libs/config` fails fast on `ws://` in cloud). |
| **Pure-Go Library & Resilience** | Pure-Go `github.com/coder/websocket` (`CGO_ENABLED=0`), `SetReadLimit`, bounded queues, ping/pong keepalives, content-policy & `REALISTIC_FOG` filtering, same-origin `/eco/status` HTTP preflight before `new WebSocket(...)` + `1001` reconnect UX, low-cardinality metrics (`ws_class="user_facing"`). | Pure-Go `github.com/coder/websocket` (`CGO_ENABLED=0`), explicit `context.Context` deadlines, `SetReadLimit`, bounded buffers/backpressure, ping/pong, jittered backoff reconnect, UUIDv7 idempotency, `CloseGoingAway (1001)` on `SIGTERM`, metrics (`ws_class="internal_data_transfer"`). |

### 8.4 Private Subnets, Quantum-Safe Cloud Encryption & Private SysAdmin Rules

- **1:1 Namespace-to-Private-Subnet Isolation (`ADR-0012`):** Every backend service and PostgreSQL 19+ runs in a private, non-public Azure VNet subnet (`14` subnets total; same namespace = same subnet; different namespaces = different subnets). Never expose backend services or `/metrics` on public load balancers.
- **Zero Plaintext Cloud Hops & Post-Quantum Hybrid TLS 1.3 (`ADR-0012`, `ADR-0024`):** In `dev`, `staging`, and `prod`, every hop—Azure Front Door → `snet-ingress` → `snet-frontend`, intra- and cross-subnet gRPC, NATS JetStream, PostgreSQL 19+ (`sslmode=verify-full`), OTLP/Prometheus, and Azure Private Endpoints—must use **Post-Quantum Hybrid TLS 1.3 / mTLS** (`SecP384r1MLKEM1024`, `X25519MLKEM768`, `ML-DSA-65`/`87` PKI, `TLS_PQ_REQUIRED=true` fail-fast in `libs/config`), paired with CMK Double Encryption at Rest and `libs/crypto` column-/field-level AEAD across every schema and SQLite store.
- **Private Technical System Administration (`ADR-0016`):** Any operational action added to `sysadmin-service` (`snet-sysadmin`, Private ILB only) must be a compile-time `PredefinedActionId` in `ActionRegistry`, prefer pure-Go `azure-sdk-for-go` / `client-go` / mTLS gRPC, use the dedicated RG-scoped Azure identity (`id-princesspink-sysadmin-<env>`), require fresh `<= 5 min` MFA step-up on `HIGH_IMPACT_PROTECTED` actions, and **never** invoke `/bin/sh` (ephemeral `sysadmin-azcli-runner` Jobs execute `/usr/bin/az` solely through `exec.CommandContext` with fixed `[]string` argv).

---

## 9. Testing Pyramid, Static Analysis, Debugging & Profiling

### 9.1 Layered Testing Strategy & Build Tags

All test and benchmark suites execute **strictly as Linux binaries** (`require-linux-host` in `Makefile`, `ubuntu-latest` in CI per [`ADR-0023`](architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)):

| Layer | Build Tag | `Makefile` Target | Scope & Purpose |
| :--- | :--- | :--- | :--- |
| **1. Unit & Example Tests** | *(none)* | `make test`, `make test-race`, `make test-cover` | Fast, deterministic, race-checked (`-race -count=1`) tests for `domain/`, `service/`, `transport/`, RBAC, validation, negative edge cases, and runnable `Example*` doc tests (`libs/`). |
| **2. Deterministic Simulation Tests** | `//go:build simulation` | `make test-sim` | Fixed-seed (`math/rand/v2`) population cohort tests verifying Mendelian ABO/RhD & ~50/50 sex ratios, gamete surface-fit selection, fertility bounds, `0 DP` / refractory locks, mastalgia/breast-cancer hazards, prenatal-loss curves, `FEMALE_ORGASM` (`VAGINAL` vs. `CLITORAL`), `REPLAY_IMMUTABLE` consistency, Love Pound double-entry zero-sum conservation & child-support/pricing ratios (`ADR-0026`), and `k >= 10` disclosure control. |
| **3. Contract Tests** | *(buf / YAML)* | `make proto-lint`, `make proto-breaking`, `make proto-gen-check` | Verifies `.proto` `STANDARD` + `COMMENTS` hygiene, wire/source backward compatibility against `main`, clean committed `libs/proto/gen/go/`, and valid OpenAPI 3.1.0 specs. |
| **4. Integration Tests** | `//go:build integration` | `make test-integration` | Containerized Testcontainers suites using **`postgres:19-alpine`** and **NATS JetStream** verifying SQL migrations, `uuidv7()`, `RETURNING OLD, NEW`, `ON CONFLICT DO SELECT`, zero-plaintext column/field AEAD (`ADR-0024`), transactional outbox, double-run setup idempotency (`ADR-0017`), RBAC/cross-owner isolation, and encrypted `sqlitevfs` WAL flush. |
| **5. Fuzzing & Benchmarks** | *(std `Fuzz*` / `Benchmark*`)* | `go test -fuzz=...`, `make bench` | Fuzz parsers (UUIDv7, `dd/MM/YYYY` `SimDate`, Markdown sanitizer, WebSocket frames); benchmark allocation-heavy gamete loops and `sheet-aggregator` fan-out (`-benchmem`). |

**Test Integrity Law:** Never skip, delete, comment out, or weaken assertions on a failing test, and never introduce fake stubs to mask broken behavior. Fix the root cause.

### 9.2 Writing Clean, Race-Free, Reproducible Go Tests

Follow Go community testing idioms enforced by `thelper` and `usetesting` in [`.golangci.yml`](../.golangci.yml):

- **Table-Driven Subtests (`t.Run`):** Cover happy paths, boundary limits, and negative/authorization/error cases cleanly using named test cases.
- **Parallel & Deterministic:** Call `t.Parallel()` on independent tests; inject deterministic clocks and `prng.NewDeterministic(...)` rather than calling `time.Sleep` or unseeded `rand`.
- **Standard Testing Helpers:** Mark helpers with `t.Helper()` (`thelper`), use `t.TempDir()` for temporary SQLite files, `t.Setenv()` for env-var tests, and `t.Cleanup()` for deterministic teardown (`usetesting`).
- **Prefer Black-Box Tests (`package foo_test`)** for exported library APIs under `libs/` so tests verify the exact public contract callers experience.

```go
// SPDX-License-Identifier: BSD-3-Clause

package desire_test // Lives inside services/character-registry/internal/domain/desire/

import (
	"testing"
	"time"

	"github.com/ladrost/princesspink/services/character-registry/internal/domain/desire"
)

func TestPoolHasDesire(t *testing.T) {
	t.Parallel()

	now := time.Date(1925, 6, 15, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name string
		pool desire.Pool
		want bool
	}{
		{
			name: "pre-adult child lock always blocks",
			pool: desire.Pool{Current: 0, Max: 0, UpdatedAtSim: now},
			want: false,
		},
		{
			name: "adult satisfied at zero DP blocks unconditionally",
			pool: desire.Pool{Current: 0, Max: 36, UpdatedAtSim: now},
			want: false,
		},
		{
			name: "adult positive DP passes pool check",
			pool: desire.Pool{Current: 12, Max: 36, UpdatedAtSim: now},
			want: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := tc.pool.HasDesire()
			if got != tc.want {
				t.Fatalf("HasDesire() = %v, want %v (pool=%+v)", got, tc.want, tc.pool)
			}
		})
	}
}
```

For deterministic simulation cohort tests, place the file behind `//go:build simulation` (with a blank line after the SPDX header):

```go
// SPDX-License-Identifier: BSD-3-Clause

//go:build simulation

package genetics_test

import "testing"

func TestMendelianABOCohortDistribution(t *testing.T) {
	t.Parallel()
	// Run N >= 10_000 births with an explicit fixed seed and assert chi-square
	// bounds deterministically so `make test-sim` never flakes in CI.
}
```

### 9.3 Static Analysis, Linting & Security Gates (`.golangci.yml`, `qodana.yaml`)

Run the complete local CI gate before every pull request:

```bash
make check                 # fmt-check -> goimports-check -> vet -> lint -> gosec -> test-gate (services: test-cover 70%–90%; libs/tools: test-race) -> vuln
make goimports             # Organize imports (-local github.com/ladrost/princesspink) & format non-generated Go files
make goimports-check       # Verify import organization & formatting without modifying files
make gosec                 # Run standalone gosec Go security static analysis across modules (or MODULE= / SERVICE=)
make check MODULE=libs/uuid # Fast scoped gate for a single shared library
make check SERVICE=<name>  # Fast scoped gate for a single microservice (enforces 70%–90% coverage)
make test-cover SERVICE=<name> # Standalone -race -count=1 + HTML report & 70%–90% service coverage check
make doc                   # Verify rendered `go doc -all -ex` across modules
make qodana                # JetBrains Qodana Go static analysis (failThreshold: 0)
make docker-scan           # Trivy scan on built Linux images (HIGH, CRITICAL)
```

#### What Root [`.golangci.yml`](../.golangci.yml) Enforces

| Category | Enabled Linters | What It Catches |
| :--- | :--- | :--- |
| **Compulsory Docs (`ADR-0014`)** | `godoclint`, `godot`, `goheader`, `testableexamples`, `revive`, `staticcheck` (`ST1000`, `ST1020`–`ST1022`), `misspell`, `dupword`, `nolintlint` | Missing SPDX headers, missing `doc.go`/exported comments, broken Go 1.19+ doc links, unverified `Example*` tests, typos, and bare `//nolint` directives. |
| **Correctness & Idioms** | `errcheck`, `errname`, `errorlint`, `govet` (`enable-all` minus `fieldalignment`), `ineffassign`, `staticcheck` (`all`), `unused` | Discarded errors, improper `%w`/`errors.Is` usage, shadowed variables, lock copying, dead code. |
| **Concurrency & Resources** | `bodyclose`, `containedctx`, `noctx`, `rowserrcheck`, `sqlclosecheck` | Leaked HTTP bodies, `context.Context` stored in structs, context-less HTTP calls, unclosed SQL rows/statements. |
| **Security & Shared Libs** | `gosec`, `sloglint` (`no-global`, `context`), `spancheck`, `promlinter`, `protogetter` | Security anti-patterns, non-context/global `slog`, unended OTel spans, bad Prometheus metric names, unsafe direct Protobuf field reads. |
| **Testing Hygiene** | `thelper`, `usetesting` | Missing `t.Helper()`, hand-rolled temp dirs/env overrides instead of `t.TempDir()` / `t.Setenv()`. |

#### Standalone `gosec` Security Static Analysis (`make gosec`)

`make gosec` (also included in `make check` and `.github/workflows/ci.yml`'s `go-check` job) runs pinned `github.com/securego/gosec/v2` directly across each standalone module with `-exclude-generated -nosec-require-rules -nosec-require-justification`—catching security issues (`G101` hardcoded credentials, `G115` integer overflow conversions, `G204` subprocess execution, `G302`/`G304` permissions/path traversal, `G402` TLS `InsecureSkipVerify`, `G505` weak crypto imports) with full Go SSA/AST checks beyond what runs inside `golangci-lint`. Fix reported issues at the root cause first (e.g., `int32(min(max(...), math.MaxInt32))` clamping or explicit bounds checks); any unavoidable false positive or intentional architectural guard must carry `// #nosec <RULE> -- <justification>` directly on the flagged line or declaration (never bare `// #nosec`).

#### JetBrains Qodana ([`qodana.yaml`](../qodana.yaml))

Qodana (`qodana-go` in native mode [`withinDocker: false`], `qodana.recommended`, `failThreshold: 0`) runs automatically on Linux GitHub Actions CI (`.github/workflows/ci.yml` `qodana` job with SARIF upload) and locally via `make qodana` / GoLand, complementing `golangci-lint` with deep cross-file IDE dataflow, nil-dereference, unused-symbol, concurrency, explicit Go doc inspections (`GoExportedElementShouldHaveComment`, `GoCommentStart`, `GoCommentLeadingSpace`), and **third-party License Audit** (`CheckDependencyLicenses`, `raiseLicenseProblems: true`, and `failureConditions.dependencyLicenses: {failOnProhibited: true, failOnUnknown: true}` under the `BSD-3-Clause` project license), excluding `libs/proto/gen`, `bin`, `.coverage`, and `.local`. Fix reported warnings at the root cause—never silence them with bare `//noinspection`.

##### Duplicate-Code Detection Scope (`DuplicatedCode` = `SAME_FILE`)

- **Why Cross-Module Duplicate Detection Conflicts With Standalone `GOWORK=off` Modules:** Qodana indexes the entire PrincessPink workspace as a single IntelliJ module (`princesspink`), so both `EVERYWHERE` (Qodana's default) and `SAME_MODULE` compare `internal/` code across independently versioned `services/*` microservices. Because services intentionally forbid sharing `internal/` packages (see [§3.2](#32-monorepo-anti-coupling-laws)) and 50+ `attr-*` / `sim-*` services naturally share structural hexagonal scaffolding (`internal/repository`, `internal/outbox`, `internal/transport`), cross-module `DuplicatedCode` flags fail `failThreshold: 0` even on compliant independent services.
- **How `SAME_FILE` Is Configured ([`.idea/inspectionProfiles/Project_Default.xml`](../.idea/inspectionProfiles/Project_Default.xml)):** Rather than disabling `DuplicatedCode` completely, [`.idea/inspectionProfiles/Project_Default.xml`](../.idea/inspectionProfiles/Project_Default.xml) (selectively tracked via [`.gitignore`](../.gitignore) and included in `.github/workflows/ci.yml`'s Qodana triggers/cache key) configures `<GlobalSettings restrictedDuplicateScope="SAME_FILE" />` on the `Project Default` base profile inherited by `qodana.yaml`'s `qodana.recommended` profile. Setting this in `Project_Default.xml` is required because `qodana.yaml`'s `options:` map only serializes flat `<option name="..." value="..."/>` elements, whereas `DuplicatedCode` reads `restrictedDuplicateScope` from `<GlobalSettings .../>`. Intra-file copy-paste detection stays active inside every Go file.
- **Plumbing vs. Service Boilerplate Rule (Alert `#123` Lesson):** **Never** artificially rephrase duplicated Go code (`if`-chains vs. `for`-loops vs. `cmp.Or`) merely to evade `DuplicatedCode`. Instead, keep service-specific `internal/` code cleanly decoupled per module, and whenever genuine **horizontal platform plumbing** starts drifting across services (as happened with outbound `GRPC_CLIENT_TLS_*` overrides and `BuildClientTLSConfig` across Wave `2B` services), extract it into `libs/` (`config.GRPCClientTLSConfig` and `grpcutil.TLSConfigFromFileOptions` / `DialClient`) using the two-PR release flow in [§10.3](#103-github-actions-cicd-parity--independent-semver-releases).

##### Third-Party License Audit Policy (`CheckDependencyLicenses`)

- **Strict `BSD-3-Clause` Compatibility Gate:** [`qodana.yaml`](../qodana.yaml) enables `CheckDependencyLicenses`, sets `raiseLicenseProblems: true` so findings appear in CLI output and SARIF reports, and enforces `failureConditions.dependencyLicenses` (`failOnProhibited: true` and `failOnUnknown: true`).
- **Per-Module `LICENSE` Files:** Every standalone Go module (`libs/<mod>/` and `services/<svc>/`) includes a copy of root [`LICENSE`](../LICENSE) (`BSD-3-Clause`) so Qodana resolves first-party modules deterministically without relying on remote `pkg.go.dev` lookups.
- **Narrow Exceptions Only:** Only `BSD-3-CLAUSE-NO-TRADEMARK` (standard permissive Go/BSD-3-Clause text used by `github.com/klauspost/compress`) is added under `licenseRules.allowed` for `BSD-3-Clause`. `github.com/hashicorp/golang-lru/v2` (`MPL-2.0`) is narrowly listed in `dependencyIgnores` strictly because it appears only in upstream `modernc.org/libc.test`'s unlinked test graph (`go list -deps` and `go list -test -deps` confirm zero linkage into PrincessPink binaries or tests on `linux/amd64` and `linux/arm64`), keeping `MPL-2.0` and all other copyleft licenses prohibited globally. Never globally allow copyleft licenses in `licenseRules`.

##### Installing Qodana CLI on Linux (`make tools-qodana`)

> **Important Pitfall — Do NOT Use `go install github.com/JetBrains/qodana-cli@latest`:** Although JetBrains' Quick Start page lists `go install github.com/JetBrains/qodana-cli@latest`, the upstream `github.com/JetBrains/qodana-cli` module never added a v2+ Go module suffix and moved its entrypoint to `./cli`. As a result, `go install ...@latest` silently installs the obsolete May 2022 **`v1.1.1`** build named **`qodana-cli`** (`qodana version dev`), which lacks native mode (`--within-docker`), `--only-directory`, and modern `qodana-go` support required by [`qodana.yaml`](../qodana.yaml) and [`Makefile`](../Makefile). If you previously ran that command, remove the unused legacy binary (`rm -f "$(go env GOPATH)/bin/qodana-cli"`).

Install the pinned Linux Qodana CLI (`QODANA_VERSION`, matching `.github/workflows/ci.yml`'s `v2026.3.2`) directly from JetBrains' official GitHub Release tarball with SHA-256 verification:

```bash
# Recommended: downloads & SHA-256-verifies Linux qodana (x86_64 or arm64) into $(go env GOBIN) or $(go env GOPATH)/bin
make tools-qodana

# Alternative: JetBrains official Linux installer (installs to ~/.local/bin/qodana by default)
curl -fsSL https://jb.gg/qodana-cli/install | bash -s -- v2026.3.2
```

Root [`Makefile`](../Makefile) automatically appends both `$(go env GOBIN)` / `$(go env GOPATH)/bin` and `~/.local/bin` to `PATH`, so `make qodana` locates `qodana` reliably in interactive terminals, CI, and non-login shells used by IDE agents such as **JetBrains Junie**.

##### Where to Store `QODANA_TOKEN`

Because `qodana-go` requires a Qodana Cloud project token (open-source projects receive a free Qodana Cloud license), store `QODANA_TOKEN` according to your execution context:

| Context | Recommended Location | Notes |
| :--- | :--- | :--- |
| **Local Linux `make qodana` & JetBrains Junie *(Recommended)*** | **`.local/secrets/qodana-token`** *(mode `0600`, single-line raw token)* | Gitignored via `.local/` in [`.gitignore`](../.gitignore), excluded from Qodana scans in [`qodana.yaml`](../qodana.yaml), untouched by `deploy/local/init-secrets.sh`, and loaded automatically by `make qodana` via `QODANA_TOKEN_FILE` without echoing the secret or requiring shell profile exports in non-login agent subshells. |
| **Interactive Shell / Direct `qodana scan`** | `export QODANA_TOKEN="<token>"` *(or `QODANA_LICENSE_ONLY_TOKEN`)* | Environment variables take precedence over `QODANA_TOKEN_FILE` in `make qodana`. Prefer interactive/history-safe entry over hardcoding tokens in shell history. |
| **JetBrains GoLand IDE** | `Tools \| Qodana` / Qodana Cloud sign-in | Managed directly by GoLand's built-in Qodana plugin. |
| **GitHub Actions CI (`.github/workflows/ci.yml`)** | Repository Actions secret **`QODANA_TOKEN`** | Configured under `Settings → Secrets and variables → Actions → Repository secrets`; fork PRs skip Qodana safely when unavailable. |

To create `.local/secrets/qodana-token` locally without leaking the token into shell history:

```bash
mkdir -p .local/secrets && chmod 700 .local/secrets
read -rs -p 'QODANA_TOKEN: ' tok && printf '%s\n' "$tok" > .local/secrets/qodana-token && unset tok && echo
chmod 600 .local/secrets/qodana-token
```

Then run full-workspace or single-module scans:

```bash
make qodana                          # Full workspace scan (loads .local/secrets/qodana-token automatically)
make qodana MODULE=libs/uuid         # Fast scoped scan for one shared library
make qodana SERVICE=user-admin       # Fast scoped scan for one microservice
```

> **Note on `GOWORK=off` and `make qodana`:** Do **not** run `GOWORK=off make qodana` while a local gitignored `go.work` file exists in the repository root—GoLand/Qodana detects `go.work` and runs `go list` from `.`, which fails under `GOWORK=off` and silently skips dependency & license audit (`Makefile` fails fast if both are present). In CI (where `go.work` does not exist), `GOWORK=off` scans every standalone `libs/*` and `services/*` module cleanly; locally, either run `make qodana` normally or remove gitignored `go.work` / `go.work.sum` before testing standalone mode.

**Security Rule:** Never commit `.local/secrets/qodana-token` or `.env`, never place tokens in `qodana.yaml`, `Makefile`, or `.junie/`, and never pass `--token` on the command line (CLI arguments are visible in process listings).

##### Running Qodana via JetBrains Junie

Always let Junie invoke Qodana through **`make qodana`** (or `make qodana MODULE=<path>` / `SERVICE=<name>`) rather than calling `qodana` directly:

- `Makefile` resolves `qodana` from `$(go env GOBIN)` / `$(go env GOPATH)/bin` and `~/.local/bin` even when Junie runs in a minimal non-login shell.
- `Makefile` loads `QODANA_TOKEN` from `.local/secrets/qodana-token` inside the subshell environment so Junie never needs to read or print the token file itself—and it works even under Junie's `--sandbox` mode because `.local/secrets/qodana-token` lives inside the repository root.
- If you run Junie CLI without Brave mode and want to avoid repeated approval prompts for Qodana commands, you may optionally add a prefix rule for `make qodana` in your user-level `~/.junie/allowlist.json` (`rules.executables`).

### 9.4 Debugging & Performance Profiling (`pprof`, `trace`, Delve, `benchstat`)

Go's built-in diagnostic tools eliminate guesswork during performance tuning and bug investigation:

1. **Interactive Debugging (`Delve` / GoLand):** Run your target microservice directly on Linux against Docker Compose PostgreSQL 19+ and disk-encrypted NATS with GoLand's debugger or `dlv debug ./cmd/<svc> -- serve`.
2. **CPU, Heap, Goroutine & Mutex Profiling (`pprof`):**
   - Benchmark-driven profiling (preferred during development):
     ```bash
     cd services/sim-sperm-race
     go test -bench=BenchmarkEvaluateCohort -benchmem \
       -cpuprofile=/tmp/cpu.prof -memprofile=/tmp/mem.prof ./...
     go tool pprof -http=:6061 /tmp/cpu.prof
     go tool pprof -alloc_space -http=:6062 /tmp/mem.prof
     ```
   - Compare before/after optimizations statistically with `benchstat` (install a pinned version tag such as `go install golang.org/x/perf/cmd/benchstat@v0.0.0-20250610150000-...` or the latest tagged release) using `-count=10`.
   - **Security Rule:** If `net/http/pprof` is wired for diagnostics, bind it strictly to internal admin port `:9090` (disabled by default in `prod` via `libs/config`, **never** exposed through public ingress).
3. **Concurrency & Scheduler Tracing (`go tool trace`):**
   ```bash
   go test -trace=/tmp/trace.out -run=TestFanOutConcurrency ./internal/aggregator/...
   go tool trace /tmp/trace.out
   ```
   Use `go tool trace` to spot lock contention, goroutine scheduling delays, or GC pauses in `sheet-aggregator` fan-out and gamete batch builders.
4. **Race & Deadlock Investigation:** Run `make test-race SERVICE=<svc>` (or `go test -race -count=10 ./...` to catch rare timing bugs). Never ignore a race detector warning—even a "benign" data race is undefined behavior in Go's memory model.

---

## 10. Open-Source Collaboration, CI/CD & Independent Releases

### 10.1 Contract-First Development & Pull Request Workflow

Every non-trivial feature or bug fix follows a predictable open-source lifecycle (detailed in [`CONTRIBUTING.md`](../CONTRIBUTING.md)):

1. **Discuss Early:** Search open issues/PRs first. Open a GitHub Issue for new features, biological model changes, or breaking proposals; author an ADR under `docs/architecture/ADR-XXXX-<kebab-title>.md` for significant architectural changes.
2. **Design Contracts & Schemas First:** Update OpenAPI (`docs/api/openapi/`), WebSocket registry (`docs/api/websockets/`), Protobuf (`libs/proto/`), or SQL schema specs (`docs/domain/data-models.md`) before writing handlers.
3. **Implement Minimal, Focused Commits:** Create a focused branch (`<issue-number>-<short-description>`), write clean Go code + compulsory docs (`ADR-0014`) + proportional tests (reproducer first for bugs; fixed-seed `//go:build simulation` for biological models; Testcontainers for DB/NATS), and keep unrelated refactors in separate PRs.
4. **Validate Locally With CI Parity:** Run `make check`, `make doc`, plus applicable `make test-sim`, `make test-integration`, `make proto-lint`, `make proto-breaking`, `make qodana`, and `make docker-scan`.
5. **Review Constructively:** Follow [`CODE_OF_CONDUCT.md`](../CODE_OF_CONDUCT.md) (Contributor Covenant v2.0). Critique the code, explain *why*, distinguish blocking correctness/security/policy findings from optional `nit:` suggestions, and update docs atomically with code.

### 10.2 Working Effectively With AI Coding Assistants

AI coding tools (such as JetBrains Junie or GitHub Copilot) are welcome open-source productivity multipliers when used responsibly ([`CONTRIBUTING.md`](../CONTRIBUTING.md#ai-assisted-contributions), [`AGENTS.md`](../AGENTS.md)):

- Always point the assistant to [`AGENTS.md`](../AGENTS.md), this Developer Guide, and the specific ADRs governing the task.
- Review **every single line** of generated code, SQL, tests, and comments yourself—watch carefully for subtle violations such as hardcoded biological magic numbers, bare `//nolint` directives, syntax-narrating comment bloat, missing `REPLAY_IMMUTABLE` or `0 DP` guards, direct `google/uuid` usage, or cross-schema coupling.
- Execute the real `Makefile` verification commands (`make check`, `make doc`, `make qodana`, plus applicable `make test-sim` and `make test-integration`) locally on Linux before opening a PR; the human author remains fully accountable for code quality, security, and BSD-3-Clause license compliance. For Qodana in Junie sessions, ensure `make tools-qodana` has installed `qodana` and place your project token in gitignored `.local/secrets/qodana-token` (`chmod 600`; see [§9.3](#93-static-analysis-linting--security-gates-golangciyml-qodanayaml))—never read, print, or commit secret files.

### 10.3 GitHub Actions CI/CD Parity & Independent SemVer Releases

GitHub Actions workflows under `.github/workflows/` ([`ADR-0009`](architecture/ADR-0009-github-actions-ci-cd.md), [`ADR-0023`](architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)) run **strictly on Linux (`ubuntu-latest`)** and invoke the exact same root `Makefile` targets you run locally:

- **`ci.yml` (PR, `push` to `main` & rare `workflow_dispatch` — *Active on `main` via `P1-07`/`#108`, `P1-08`/`#17`, `P1-81`/`#128`, `P1-25`, & `#16`, alongside Go `.github/dependabot.yml`*):** Runs with explicit `GO_VERSION: '1.27.5'` and `GOWORK: off` (zero reliance on gitignored `go.work`); validates all `libs/*`, `tools/*`, and `services/*` `VERSION` files (`make versions`), rejects internal `github.com/ladrost/princesspink/libs/*` commit pseudo-versions in `go.mod` files, and enforces `README.md`, `CHANGELOG.md`, and `VERSION` presence on every module; runs the **exact same change-aware module matrix on both `pull_request` and linear `push` to `main`** (`MODULE=<path>` / `SERVICE=<svc>` strictly for affected `libs/<lib>/**`, `tools/<tool>/**`, or `services/<svc>/**` modules; `qodana.yaml` / root `LICENSE` scoped to `Qodana Go` only; `.golangci.yml` scoped to workspace-wide `Go Check`; `data/refdata/**` / `tools/refdata/**` running `make refdata-verify`; reserving full-workspace fan-out strictly for rare cases: `Makefile`, `.github/workflows/ci.yml`, non-linear/forced/initial Git push edge cases, or explicit `workflow_dispatch` with `full_workspace=true`), executing `make check`, `make doc`, JetBrains Qodana (`qodana.yaml` with `bootstrap: make deps`, `failThreshold: 0`), `make test-sim`, `make test-integration` (`postgres:19-alpine` + NATS), and `make proto-lint` / `make proto-breaking` (against `main` on PRs and `${{ github.event.before }}` on linear `main` pushes) / `make proto-gen-check`.
- **`security.yml` (Weekly & On-Demand — *Active via `P1-18`/`#117`*):** Runs weekly on Sunday (`03:30 UTC`) and via `workflow_dispatch` on `ubuntu-latest`: discovers all standalone Go modules under `libs/*` and `services/*` and all containerized services under `services/*/Dockerfile`, executes full-workspace `make vuln` (`govulncheck`), CodeQL Go static analysis (`build-mode: manual` compiling every module cleanly under `GOWORK=off`), multi-arch (`linux/amd64,linux/arm64`) Trivy OCI image scans (`HIGH,CRITICAL` gate + SARIF uploads), and optional Phase 5 live ACR image re-scans via keyless Azure OIDC once `vars.AZURE_ACR_LOGIN_SERVER` and OIDC secrets are configured.
- **Independent Shared Library Versioning (`libs/<name>/v<MAJOR.MINOR.PATCH>`, Go Multi-Module VCS Specification):**
  - Every shared library (`libs/{uuid,config,logging,telemetry,proto,crypto}`) maintains its own single-line SemVer file `libs/<name>/VERSION` (initialized at `0.1.0`) and is released via annotated **Go submodule-prefixed Git tags** (`libs/<name>/v<VERSION>`, e.g., `libs/uuid/v0.1.0`), distinct from microservice deployment tags (`<service>/v<VERSION>`, which trigger `release-service.yml`).
  - **Pre-`1.0` (`v0.x.y`) vs. `v2+` Major-Suffix Rules:** All six `libs/*` modules stay on pre-`1.0` semantic versions (`v0.1.0`, `v0.x.y`) through Phases 1–4 so each library evolves on its own independent minor/patch cadence while keeping clean Go import paths (`github.com/ladrost/princesspink/libs/<name>`) without `/v2` module-path suffixes. Once a library stabilizes at `v1.0.0`, any breaking API change must obey Go Semantic Import Versioning (incrementing the module path to `.../v2` and tagging `libs/<name>/v2.0.0`).
  - **Two-PR Cross-Module Release Workflow Under `GOWORK=off`:**
    1. *Optional Local Prototyping:* When developing a library change alongside a consuming library or microservice, initialize a local gitignored `go.work` (`make work-use && make work-sync`) so both modules compile together without adding `replace` directives. Remember to remove or disable `go.work` (`GOWORK=off`) before final verification (and note `make qodana` forbids `GOWORK=off` while `go.work` exists).
    2. *PR 1 — Library Release:* Land the library change and bump `libs/<name>/VERSION` (plus `libs/<name>/CHANGELOG.md` and `README.md` version metadata) in its own PR, verify `GOWORK=off make check MODULE=libs/<name>`, and merge to `main`. Maintainers then cut and push the immutable Go submodule tag (in topological order when stacked libraries change: leaf `uuid`/`config`/`crypto` → `logging`/`telemetry` → `proto`):
       ```bash
       make versions                           # Verify all libs/* & services/* SemVer files and tags
       make tag MODULE=libs/config             # Creates annotated tag `libs/config/v0.1.1`
       make tag-push MODULE=libs/config        # Pushes immutable Go submodule tag (or `git push origin libs/config/v0.1.1`)
       ```
    3. *PR 2 — Consumer Adoption:* In each consuming `libs/*` or `services/*` module, update to the tagged release with zero `replace` directives and zero `v0.0.0-` internal pseudo-versions:
       ```bash
       cd services/user-admin
       GOWORK=off go get github.com/ladrost/princesspink/libs/config@v0.1.1
       GOWORK=off go mod tidy
       cd ../..
       GOWORK=off make check SERVICE=user-admin
       ```
  - **`sum.golang.org` Tag Immutability (Non-Negotiable):** Once a `libs/<name>/v<VERSION>` tag is pushed and fetched by Go's module proxy (`proxy.golang.org`) and checksum database (`sum.golang.org`), its checksum is permanently immutable. **Never** delete, re-tag, or force-move a published Go module tag—always fix forward by bumping `libs/<name>/VERSION` to the next patch or minor version (e.g., `0.1.1` → `0.1.2`).
  - **Dependabot Alignment (`.github/dependabot.yml`):** Scans `gomod` across `/libs/*` and `/services/*` (`minor-and-patch` grouping), `docker` base Linux images across `/services/*`, and SHA-pinned `github-actions` across `/` weekly on `main`, so publishing real SemVer tags (`libs/<name>/v0.x.y`), base image updates, and GitHub Actions updates are proposed cleanly via PRs.
  - **Automated Multi-Module Release Preparation (`tools/releaseprep` & `prepare-release.yml`):** When propagating `libs/*` releases or Go toolchain upgrades across many Phase 2–4 microservices, use [`docs/RELEASE_AUTOMATION.md`](RELEASE_AUTOMATION.md) (`make release-plan`, `make release-prep MODE=lib-bump|go-upgrade|sync-changed`, `make release-verify`, `make tag-missing`, and [`.github/workflows/prepare-release.yml`](../.github/workflows/prepare-release.yml)) instead of manually editing `VERSION`, `README.md`, `CHANGELOG.md`, `go.mod`, and `Dockerfile` files per service. Both `tools/releaseprep` and `prepare-release.yml` operate strictly on per-module `(libs|tools|services)/*/CHANGELOG.md` files and intentionally leave root [`CHANGELOG.md`](../CHANGELOG.md) untouched (record workspace Go baseline jumps in root `CHANGELOG.md` manually per [`docs/GO_UPGRADE_CHECKLIST.md` §3.7](GO_UPGRADE_CHECKLIST.md#37-synchronize-documentation--issuepr-templates)).
- **`release-service.yml` (Scoped Git Tag `<service>/v<MAJOR.MINOR.PATCH>` — *Active via `P1-18`/`#117`*):**
  - Each microservice maintains its own SemVer in `services/<service>/VERSION` and release notes in `services/<service>/CHANGELOG.md`.
  - **Do NOT create Git tags in feature PRs.** After merge to `main`, maintainers bump `VERSION` / `CHANGELOG.md` and run:
    ```bash
    make versions                        # Inspect all libs/* & services/* versions and tags
    make tag SERVICE=user-admin          # Creates annotated tag `user-admin/v0.1.0`
    make tag-push SERVICE=user-admin     # Pushes 1 tag per `git push` (triggers release-service.yml)
    # Or push all unpushed local release tags safely 1-by-1:
    make tag-push
    ```
  - **GitHub 3-Tag-Per-Push Limit & Recovery:** GitHub silently drops `push`/`create` workflow trigger events whenever **more than 3 tags are pushed in a single `git push`** (such as `git push --tags` across 4+ services). Always use `make tag-push` (never `git push --tags`). If 4+ tags were already pushed together, **never** delete or force-move the published tags—instead run `.github/workflows/release-service.yml` via `workflow_dispatch` with `service=tagged` (or `service=all` / comma-separated services, plus `publish_tagged=true` on `main` once Phase 5 ACR is active).
  - `release-service.yml` triggers strictly on service-scoped tags `<service>/v*.*.*` (explicitly excluding `libs/**`, `libs/*/v*`, `tools/**`, and `tools/*/v*` Go submodule tags) or manual `workflow_dispatch` (`user-admin`, comma-separated list, `tagged`, or `all`; dry-run by default unless `publish_tagged=true` on `main` with `<service>/v<VERSION>` reachable from `HEAD` and an unchanged service tree): runs `prepare` → `verify` → `build-and-scan` → `publish`, verifies tag/`VERSION` and dated `CHANGELOG.md` section, rejects internal `libs/*` pseudo-versions, enforces Linux-only `distroless/static` packaging (`ADR-0023`), runs `make doc SERVICE=<svc>`, `make check SERVICE=<svc>`, and `make build SERVICE=<svc>`, builds a multi-arch (`linux/amd64,linux/arm64`) OCI image archive, gates both architectures on **Trivy** (`--severity HIGH,CRITICAL --exit-code 1` + SARIF uploads), generates SPDX JSON SBOMs, creates Sigstore SLSA build provenance & SBOM attestations (`actions/attest`), and pushes to private ACR via **keyless Azure OIDC** (`id-token: write` scoped strictly to the `publish` job; gracefully skipped in dry-run mode until Phase 5 provisions ACR and Azure OIDC secrets/vars). Zero Windows or macOS binaries are ever published.

### 10.4 Pre-PR Developer Definition of Done Checklist

Before marking any pull request ready for review, verify every applicable item:

- [ ] **Content & Safety Policy:** Strictly zero violence, zero gore, zero nudity, zero explicit prose, head-and-shoulders-only portraits (zero breast attributes in `portrait-renderer`), and child-safety `PRE_PUBERTAL` locks intact.
- [ ] **Go 1.27.5+ & Linux-Only Binaries (`ADR-0011`, `ADR-0023`):** Pure-Go `CGO_ENABLED=0` targeting `GOOS=linux` (`linux/amd64`, `linux/arm64`) only; zero Windows/macOS builds, CI runners, or `*_windows.go`/`*_darwin.go` shims; standalone `go.mod` (`go 1.27.5`) passes `GOWORK=off make check` (do not commit gitignored `go.work`).
- [ ] **Compulsory Documentation (`ADR-0014`):** `SPDX-License-Identifier: BSD-3-Clause` header on every authored Go file, `doc.go` for packages, complete-sentence Go doc comments on all exported symbols, runnable `Example*` tests for `libs/`, updated module/service `README.md` and `CHANGELOG.md` (following [`docs/templates/`](templates/README.md); leave root [`CHANGELOG.md`](../CHANGELOG.md) untouched for single-module PRs), `COMMENTS`-linted `.proto` / OpenAPI / SQL docs (including `ADR-0024` Tier 0–3 encryption comments), high-signal "why" comments only, zero commented-out code or source-code `TODO`/`FIXME` comments (future work recorded in [`docs/ROADMAP.md`](ROADMAP.md)).
- [ ] **Shared Libraries, Quantum-Safe Encryption & Bounded Contexts (`ADR-0024`):** Uses `libs/logging`, `libs/telemetry`, `libs/proto`, `libs/config`, `libs/uuid`, and `libs/crypto` exclusively; PostgreSQL 19+ & SQLite column-/field-level AEAD + AAD enforced; zero cross-schema FKs/JOINs or cross-service `internal/` imports; zero PII/secrets in logs, JWTs, metrics, or errors; low-cardinality Prometheus labels only.
- [ ] **Security, Networking, WebSockets & Eco Modus:** Preserves strict 6-page public allow-list and login wall (`ADR-0013`), 4-role RBAC & `SYSTEM_ADMIN` exclusivity (`ADR-0010`), cloud Post-Quantum Hybrid TLS 1.3 / mTLS fail-fast (`ADR-0012`, `ADR-0024`), `ADR-0022` WebSocket classification (`USER_FACING` paired UI vs. `INTERNAL_DATA_TRANSFER` direct asking-service ownership), and fast `/readyz` + clean `SIGTERM` graceful drain (`ADR-0018`).
- [ ] **Quality & Verification Gates:** `make check` (or `make check MODULE=<path>` / `make check SERVICE=<name>`) and `make doc` pass on Linux; applicable `make test-sim`, `make test-integration`, `make proto-lint`, `make proto-breaking`, `make proto-gen`, `make proto-gen-check` (committed `libs/proto/gen/go/`), `make qodana`, and `make docker-scan` pass cleanly; zero skipped/weakened tests and zero bare `//nolint`/`//revive:disable`/`//noinspection` directives; no `.local/`, `.env`, `bin/`, or `.coverage/` artifacts committed.
