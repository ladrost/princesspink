# ADR-0009: GitHub Actions CI/CD Architecture (`.github/workflows/`)

- **Status:** Accepted *(Amended 2026-12-08 — Explicit Go `1.27.5` & `GOWORK=off` Standalone Module CI Without Gitignored `go.work`, `qodana.yaml` `make deps` Bootstrap & PostgreSQL 19+ Integration Parity [#128](https://github.com/ladrost/princesspink/issues/128), [#129](https://github.com/ladrost/princesspink/issues/129); Amended 2026-12-09 — Independent Shared-Library SemVer Validation & Internal `libs/*` Pseudo-Version CI Guard; Amended 2026-12-17 — Mandatory 70%–90% Microservice Statement Coverage Gate via `make test-cover` for All Existing & Future `services/*` Modules; Amended 2026-12-18 — Added Pinned `goimports-check` Gate to `ci.yml` & `make tools`; Amended 2026-12-19 — Multi-Service `workflow_dispatch` (`service=all|tagged|<csv>`, optional `publish_tagged`) & Safe 1-by-1 `make tag-push` for GitHub's 3-Tag-Per-Push Event Limit; Amended 2026-12-20 — Added `prepare-release.yml` Workflow for Automated Bulk `libs/*` Propagation & Go Toolchain Upgrade PRs; Amended 2026-12-21 — Added Pinned `gosec` Security Gate to `ci.yml` & `make tools`; Amended 2026-12-22 — Unified `pull_request` & `push` to `main` Change-Aware Matrix Parity Reserving Full-Workspace Fan-Out on `main` Strictly for Rare Triggers, Added `workflow_dispatch` & Restricted Qodana `DuplicatedCode` to `SAME_FILE` via `.idea/inspectionProfiles/Project_Default.xml`)*
- **Date:** 2026-11-22
- **Amended:** 2026-12-22
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/Concept.md`](../Concept.md), [`README.md`](../../README.md), [`Makefile`](../../Makefile), [`.golangci.yml`](../../.golangci.yml), [`qodana.yaml`](../../qodana.yaml), [`ADR-0001`](ADR-0001-minimum-postgresql-version.md), [`ADR-0005`](ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0008`](ADR-0008-multi-module-makefile-build-automation.md), [`ADR-0014`](ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0023`](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md), [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)

---

## Context

PrincessPink is hosted on GitHub (`ladrost/princesspink`), structured as a Go 1.27.5+ multi-module repository (6 independently versioned shared libraries under `libs/` and 25+ independently versioned microservices under `services/`; `go.work` / `go.work.sum` are gitignored optional local developer convenience files) targeting **Azure Container Registry (ACR)** and **Azure Kubernetes Service (AKS)** (Concept §3.5, §6.2 & §7.3).

A naive monorepo CI pipeline that rebuilds, retests, and redeploys every microservice on every commit does not scale to 25+ services and contradicts PrincessPink's independent semantic versioning (`libs/<name>/v<MAJOR.MINOR.PATCH>` for Go library submodules and `<service>/v<MAJOR.MINOR.PATCH>` for microservice deployments). Conversely, overly fragmented pipelines risk skipping cross-cutting checks when shared `libs/` libraries or Protobuf contracts change.

We need a clear, secure, and maintainable **GitHub Actions CI/CD architecture** under `.github/workflows/` that:

1. Enforces PrincessPink's full quality and security gates (`fmt-check`, `goimports-check`, `vet`, `golangci-lint`, `gosec`, `-race` tests, fixed-seed simulation tests, `buf` contract checks, `govulncheck`, PostgreSQL 19+ integration tests, and Trivy image scans) with explicit `GO_VERSION: '1.27.5'` and `GOWORK=off` (zero reliance on gitignored `go.work`).
2. Runs fast, change-aware pipelines on pull requests while validating the entire workspace whenever shared `libs/` contracts or workspace tooling change.
3. Runs exclusively on **Linux GitHub Actions runners (`ubuntu-latest`)** and publishes **Linux-only** independently versioned multi-arch (`linux/amd64,linux/arm64`) `distroless/static` container images to ACR using keyless OIDC authentication—never building, testing, or publishing Windows or macOS binaries ([ADR-0023](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))—and drives GitOps/Helm promotion to Linux AKS (`dev` → `staging` → `prod`).

---

## Decision

PrincessPink implements a modular **GitHub Actions** pipeline suite under `.github/workflows/` built on **`Makefile` target parity** ([ADR-0008](ADR-0008-multi-module-makefile-build-automation.md)), **change-aware module matrix execution**, **scoped Git-tag per-service releases**, and **keyless Azure OIDC authentication**.

### 1. Workflow Suite Overview

| Workflow File | Trigger | Responsibilities |
| :--- | :--- | :--- |
| **`ci.yml`** | `pull_request`, `push` to `main`, `workflow_dispatch` *(rare manual full-workspace run)* | Runs strictly on **Linux (`ubuntu-latest`)** ([ADR-0023](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)) with explicit `GO_VERSION: '1.27.5'` and `GOWORK=off` (never relying on gitignored `go.work`): validates all `libs/*`, `tools/*`, and `services/*` `VERSION` files (`make versions`) and rejects internal `github.com/ladrost/princesspink/libs/*` commit pseudo-versions in `go.mod` files, runs identical change-aware limited tests on both `pull_request` and normal `push` to `main` (reserving full-workspace fan-out strictly for rare shared-build/history edge cases or manual `workflow_dispatch`), Go quality gate (`fmt-check`, `goimports-check`, `vet`, `doc`, `lint`, `gosec`, `test-race` on `libs/*`/`tools/*` and `test-cover` enforcing `70%–90%` statement coverage on all `services/*`, `vuln`), JetBrains Qodana (`qodana.yaml` with `bootstrap: make deps`), reference dataset signature verification (`make refdata-verify`), deterministic simulation tests (`test-sim`), Protobuf `buf lint` + `buf breaking` + clean-diff verification, and Testcontainers integration tests (`test-integration` with **PostgreSQL 19+** `postgres:19-alpine` & NATS). Zero `windows-latest` or `macos-latest` jobs. |
| **`release-service.yml`** | Scoped Git tags `<service>/v*.*.*` *(excludes `libs/**`, `libs/*/v*`, `tools/**`, `tools/*/v*`)* + `workflow_dispatch` (`service` single / comma-list / `tagged` / `all`, optional `publish_tagged`) | Runs strictly on **Linux (`ubuntu-latest`)** (`prepare` → `verify` → `build-and-scan` → `publish` matrix): validates that each target's `VERSION`, dated `CHANGELOG.md`, `go.mod` pins, and Linux-only `distroless/static` packaging pass (matching tag version on `push`, or verifying `refs/tags/<service>/v<VERSION>` is an ancestor of `HEAD` with an unchanged `services/<service>/` tree for `tagged`/`publish_tagged`), runs `make doc`/`make check`/`make build SERVICE=<service>`, builds a **Linux-only** multi-arch (`linux/amd64,linux/arm64`) `distroless/static` image, gates both architectures with **Trivy** (`--severity HIGH,CRITICAL --exit-code 1`), generates SPDX SBOMs and Sigstore build provenance/SBOM attestations (`attestations: write`), and pushes to ACR (`princesspink.azurecr.io/<service>:<version>` — **zero Windows or macOS binaries or GitHub Release archives published**, per [ADR-0023](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)) via keyless Azure OIDC (`id-token: write` scoped strictly to the `publish` job; `workflow_dispatch` runs dry-run by default unless `publish_tagged=true` on the default branch with `<service>/v<VERSION>` reachable from `HEAD` and an unchanged service tree, and gracefully runs dry-run until Phase 5 provisions ACR/AKS), ready for GitOps/Helm promotion (`dev` → `staging` → `prod`). |
| **`prepare-release.yml`** | `workflow_dispatch` (`mode`: `lib-bump` / `go-upgrade` / `sync-changed`, `dry_run`: `true`/`false`, `output_mode`: `pull-request` / `branch-push`) | Runs strictly on **Linux (`ubuntu-latest`)** executing pure-Go [`tools/releaseprep`](../../tools/releaseprep/README.md) ([`docs/RELEASE_AUTOMATION.md`](../RELEASE_AUTOMATION.md)) across all discovered `libs/*`, `tools/*`, and `services/*` modules: previews or applies `VERSION`, `README.md`, `CHANGELOG.md`, `go.mod`/`go.sum`, `Dockerfile`, and repo-wide Go baseline updates, runs `make release-verify` plus `make check` / `make doc` on every modified module, commits changes on a preparation branch, and opens a reviewable PR ready for `make tag-missing && make tag-push` after merge. |
| **`security.yml`** | Weekly schedule (`cron`) + `workflow_dispatch` | Runs strictly on **Linux (`ubuntu-latest`)**: discovers all standalone Go modules (`libs/*`, `services/*`) and containerized `services/*`, runs full-workspace `govulncheck` (`make vuln`), CodeQL static analysis for Go (`build-mode: manual` compiling every standalone module cleanly under `GOWORK=off`), multi-arch (`linux/amd64,linux/arm64`) Trivy OCI image scans across all `services/*`, and optional Phase 5 live ACR image re-scans via keyless Azure OIDC so newly disclosed CVEs are caught even between code changes. |

### 2. Change-Aware Matrix Execution in `ci.yml`

To keep both pull-request feedback and post-merge `main` validation fast as the independently versioned library and service catalog grows:

- **Identical Change-Aware Runs on `pull_request` and `push` to `main`:** Under standalone `GOWORK=off` resolution, untouched modules pin immutable tagged semantic versions (`libs/<name>/v<VERSION>`) and are unaffected by sibling `libs/*` edits until they bump their `go.mod` in a follow-up PR. Consequently, both `pull_request` (diffing `HEAD^1..HEAD` / PR base) and normal linear `push` to `main` (diffing `${{ github.event.before }}..HEAD`) compute the exact same changed-file scope: `ci.yml` runs the Go test/lint/vuln, simulation, and integration matrices strictly for the affected `libs/*`, `tools/*`, or `services/*` module(s) (plus any module declaring a local `go.mod` `replace` targeting a changed module) via `make ... MODULE=<path>` or `make ... SERVICE=<svc>`, alongside `Qodana Go`.
- **Module Versioning & Internal Pseudo-Version Guard:** On every `pull_request`, `push` to `main`, and `workflow_dispatch`, the `changes` job runs `make versions` (verifying valid single-line `MAJOR.MINOR.PATCH` `VERSION` files across all `libs/*`, `tools/*`, and `services/*` modules) and rejects any `go.mod` entry referencing `github.com/ladrost/princesspink/libs/*` via a commit pseudo-version (`v0.0.0-...` or untagged timestamp-hash pseudo-version), ensuring every internal library dependency resolves to an immutable tagged release (`libs/<name>/v<VERSION>`).
- **Tooling-Scoped & Rare Full-Workspace Fan-Out:**
  - `qodana.yaml`, `.idea/inspectionProfiles/*`, or root `LICENSE` → triggers `Qodana Go` only without fanning out `Go Check`, `Protobuf Contracts`, `Reference Datasets`, simulation, or integration jobs to untouched `libs/`, `tools/`, or `services/` modules. (`.idea/inspectionProfiles/Project_Default.xml` restricts `DuplicatedCode` strictly to `SAME_FILE` instead of disabling it globally, preventing cross-module `services/*` `internal/` boilerplate false positives because Qodana registers all `GOWORK=off` modules under a single IntelliJ module.)
  - `.golangci.yml` → expands `Go Check` (`fmt-check`, `goimports-check`, `vet`, `doc`, `lint`, `gosec`, `test-race` / `test-cover`, `build`, `vuln`) across all modules without triggering `Protobuf Contracts`, `Reference Datasets`, simulation, integration, or Qodana jobs for untouched modules.
  - `data/refdata/**` or `tools/refdata/**` → runs `Reference Datasets` (`make refdata-verify`) alongside `tools/refdata` module checks when modified.
  - **Rare Full-Workspace Cases Only (`full_workspace=true`):** Full-workspace parallel fan-out across all `libs/`, `tools/`, and `services/` modules, `Protobuf Contracts`, `Reference Datasets`, and `Qodana Go`—including compulsory Go and Protobuf source code documentation checks ([ADR-0014](ADR-0014-compulsory-go-and-open-source-source-code-documentation.md))—runs **only** when shared build/workflow definitions change (`Makefile`, `.github/workflows/ci.yml`), when Git push history cannot establish a clean linear diff (`forced` push, initial zero-SHA push, unavailable/non-ancestor `before` SHA, or unknown PR base), or on an explicit `workflow_dispatch` run (`full_workspace=true`).
- **Protobuf Contract Gate:** Whenever `libs/proto/**` changes (or in one of the rare `full_workspace=true` runs), CI runs `make proto-lint`, `make proto-breaking` (comparing PRs against `main`, and linear `push` to `main` commits against `.git#ref=${{ github.event.before }},subdir=libs/proto`), and `make proto-gen-check` (confirming zero uncommitted diffs under `libs/proto/gen/go/`).
- **PostgreSQL 19+ Integration Parity ([ADR-0001](ADR-0001-minimum-postgresql-version.md)):** Integration test jobs run against **PostgreSQL 19** (`postgres:19-alpine` via Testcontainers or GitHub Actions service containers) and NATS JetStream, validating RBAC boundaries, `uuidv7()` schemas, `ADR-0024` column-/field-level encryption, and outbox/event flows.

### 3. Per-Service Release Flow & Cloud Security

```mermaid
flowchart LR
    Tag["Git Tag: <service>/vX.Y.Z"] --> Verify["Verify VERSION file & make check"]
    Verify --> Build["Docker Buildx (linux/amd64, linux/arm64)\ndistroless/static"]
    Build --> Scan["Trivy Scan (HIGH, CRITICAL)"]
    Scan --> OIDC["Azure OIDC Login\n(Workload Identity Federation)"]
    OIDC --> Push["Push to ACR\nprincesspink.azurecr.io/<service>:X.Y.Z"]
    Push --> Deploy["GitOps / Helm Promotion\ndev -> staging -> prod (AKS)"]
```

- **Strict Linux-Only Runners & Release Artifacts ([ADR-0023](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)):** Every workflow job executes strictly on `ubuntu-latest` (Linux) with `GOOS=linux`; `windows-latest` and `macos-latest` runners, Windows/macOS test matrices, and Windows/macOS binary release downloads are strictly omitted across Test and Prod.
- **Keyless Azure Authentication (OIDC):** Release and deployment workflows authenticate to Microsoft Azure (ACR & AKS) exclusively via **GitHub OIDC + Azure Workload Identity Federation**—zero long-lived Azure service principal secrets stored in GitHub Secrets.
- **Least-Privilege Permissions & Supply-Chain Hardening:**
  - Every workflow declares explicit top-level `permissions: contents: read` and elevates permissions (`id-token: write`, `attestations: write`, `security-events: write`, `actions: read`) strictly on the specific job that needs them.
  - Third-party GitHub Actions are pinned to immutable full commit SHAs (with version comments) and kept current via `.github/dependabot.yml` (`gomod` across `/libs/*` and `/services/*`, `docker` across `/services/*`, and `github-actions` across `/`).
  - Concurrency groups (`concurrency: { group: ${{ github.workflow }}-${{ github.ref }}, cancel-in-progress: true }`) prevent redundant PR runs while never canceling in-flight `main` or release-tag pipelines.
- **Environment Protection Rules:** AKS promotions to `staging` and `prod` use GitHub Environments with required approvals and branch/tag protection policies.

---

## Options Considered

| Option | Description | Evaluation |
| :--- | :--- | :--- |
| **1. GitHub Actions with Change-Aware Matrix, `Makefile` Parity & Azure OIDC** | Native `.github/workflows/` pipelines invoking `Makefile` targets, scoped `<service>/v*` release tags, and keyless OIDC to ACR/AKS. | **Selected.** Zero external CI server maintenance, native PR checks and GitHub Security/SARIF integration, clean fit for independent per-service tags, and directly aligned with Concept §7.3. |
| **2. Azure Pipelines (Azure DevOps)** | Host CI/CD outside GitHub in Azure DevOps. | **Rejected.** Splits repository governance, PR checks, and security advisories across two platforms when GitHub Actions already supports native Azure OIDC to ACR and AKS. |
| **3. Self-Hosted Jenkins / Custom Runner Fleet** | Operate dedicated CI servers inside AKS or VMs. | **Rejected.** High operational and security patching overhead for an open-source project; GitHub-hosted runners provide clean, ephemeral build environments out of the box. |
| **4. Single Monolithic Pipeline Rebuilding All Services on Every Commit** | Run full build, test, and Docker push for every service on every merge to `main`. | **Rejected.** Violates independent per-service versioning (Concept §3.5), wastes CI minutes, and creates noisy unnecessary container releases for untouched services. |

---

## Rationale & Alignment with PrincessPink Requirements

1. **Independent Module & Microservice Versioning (Concept §3.5):**
   Every shared library under `libs/<name>/` publishes immutable Go submodule-prefixed Git tags (`libs/<name>/v<MAJOR.MINOR.PATCH>` created via `make tag MODULE=libs/<name>`) consumed by standalone `GOWORK=off` `go.mod` files without triggering container builds, while triggering `release-service.yml` on service-scoped Git tags (`<service>/v<MAJOR.MINOR.PATCH>` created via `make tag SERVICE=<svc>`) ensures every microservice releases on its own cadence with traceable binary, Git, and ACR image versions.
2. **Defense-in-Depth Quality & Security Gates (Concept §7.2 & §7.3):**
   Combining `golangci-lint`, `gosec`, `-race` tests, deterministic fixed-seed simulation tests (`test-sim`), `buf breaking`, `govulncheck`, CodeQL, and Trivy container scans catches bugs, race conditions, contract regressions, and CVEs before any image reaches AKS.
3. **Local-to-CI Consistency ([ADR-0008](ADR-0008-multi-module-makefile-build-automation.md)):**
   Delegating build/test commands to `Makefile` targets prevents CI drift and lets contributors reproduce failures locally with a single command.

---

## Consequences

### Positive
- Fast, parallelized PR feedback that scales cleanly from Phase 1 (`libs/` + `user-admin`) to 25+ microservices in Phase 4–5.
- Zero long-lived cloud credentials in GitHub Secrets thanks to Azure OIDC Workload Identity Federation.
- Automated weekly vulnerability monitoring (`govulncheck` + Trivy + CodeQL) protects both Go dependencies and `distroless/static` container images.

### Trade-offs & Operational Notes
- **Scoped Tag Discipline, GitHub's 3-Tag-Per-Push Limit & Go Module Tag Immutability:** Releasing a shared library requires bumping `libs/<name>/VERSION` and pushing the annotated Go submodule tag `libs/<name>/v<VERSION>` (`make tag MODULE=libs/<name>`). Published Go module tags recorded in `sum.golang.org` and published service release tags are permanently immutable (never delete or force-move them—always bump `VERSION` forward). Releasing a microservice requires updating `services/<service>/VERSION` and pushing the matching `<service>/v<VERSION>` tag (`make tag SERVICE=<svc>`); CI fails fast if the tag and `VERSION` file diverge. **Important GitHub Actions limit:** GitHub silently drops `push` and `create` tag events whenever **more than 3 tags are pushed in a single `git push`** (such as `git push --tags` across 4+ microservices). Always push tags via **`make tag-push`** (which pushes unpushed tags 1-by-1 in `libs/*` → `tools/*` → `services/*` order) or keep manual `git push` calls to ≤3 tags; if >3 tags were already pushed together, recover cleanly on the default branch via `workflow_dispatch` (`service=tagged`, plus `publish_tagged=true` once Phase 5 ACR/OIDC is configured) without deleting or re-pushing immutable tags.
- **GitHub Actions Minute & Cache Management:** Caching the Go build/module cache (`actions/setup-go` using workflow-level `GO_VERSION: '1.27.5'` and `cache-dependency-path` matching `**/go.mod` and `**/go.sum` without relying on gitignored `go.work`) and `golangci-lint` cache per module keeps both change-aware `pull_request`/`main` runs and rare full-workspace runs (such as `Makefile`/CI edits or `workflow_dispatch` `full_workspace=true`) fast. Similarly, `qodana.yaml` runs `bootstrap: make deps` so Qodana downloads dependencies across every standalone module without requiring a root `go.work` or `go.mod`.
- **Phased Activation:** During Phase 0 (before `libs/` and `services/` modules exist), `Makefile` targets exit cleanly when no Go modules are present, allowing `ci.yml` to be enabled incrementally in Phase 1 as the first `libs/` modules and `user-admin` are committed.
