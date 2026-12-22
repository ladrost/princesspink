# PrincessPink — Semi-Annual & Security Go Toolchain Upgrade Checklist

- **Status:** Active Operational Standard *(Delivered for Phase 1 `P1-19` / [Issue `#75`](https://github.com/ladrost/princesspink/issues/75); applies across Phases 1–5)*
- **Last Updated:** 2026-12-13
- **Current Go Baseline:** Go **`1.27.5`** (`go 1.27.5` across all standalone `go.mod` manifests, `GO_VERSION: '1.27.5'`, `GOWORK=off` in CI)
- **Upgrade Cadence:** Semi-annual major/minor releases (**February** and **August**, within 2–4 weeks of upstream GA) plus reactive **out-of-band security point releases** (per the [Go Security Policy](https://go.dev/security/policy))
- **Authoritative References:** [`docs/DEVELOPER_GUIDE.md` §2.4](DEVELOPER_GUIDE.md#24-regular-go-toolchain-upgrade-policy-75), [`CONTRIBUTING.md`](../CONTRIBUTING.md), [`AGENTS.md`](../AGENTS.md), [`SECURITY.md`](../SECURITY.md), [`Makefile`](../Makefile), [`ADR-0008`](architecture/ADR-0008-multi-module-makefile-build-automation.md), [`ADR-0009`](architecture/ADR-0009-github-actions-ci-cd.md), [`ADR-0011`](architecture/ADR-0011-go-as-sole-programming-language.md), [`ADR-0014`](architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0023`](architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md), [`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)

---

## Table of Contents

- [1. Scope, Policy & Non-Negotiable Invariants](#1-scope-policy--non-negotiable-invariants)
- [2. Pre-Flight: Upstream Release Notes & Ecosystem Compatibility Review](#2-pre-flight-upstream-release-notes--ecosystem-compatibility-review)
- [3. Atomic Step-by-Step Upgrade Checklist](#3-atomic-step-by-step-upgrade-checklist)
  - [3.1 Install Target Linux Go SDK & Prepare Clean Standalone State](#31-install-target-linux-go-sdk--prepare-clean-standalone-state)
  - [3.2 Understand `go` vs. `toolchain` Directives in `go.mod`](#32-understand-go-vs-toolchain-directives-in-gomod)
  - [3.3 Upgrade Standalone `libs/*/go.mod` & `services/*/go.mod` (Topological SemVer Sequence)](#33-upgrade-standalone-libsgomod--servicesgomod-topological-semver-sequence)
  - [3.4 Upgrade Multi-Stage Linux Dockerfiles (`services/*/Dockerfile`) & Digest Checks](#34-upgrade-multi-stage-linux-dockerfiles-servicesdockerfile--digest-checks)
  - [3.5 Update Root `Makefile`, `.golangci.yml` & `qodana.yaml`](#35-update-root-makefile-golangciyml--qodanayaml)
  - [3.6 Update GitHub Actions Workflows (`.github/workflows/{ci,release-service,security}.yml`)](#36-update-github-actions-workflows-githubworkflowscirelease-servicesecurityyml)
  - [3.7 Synchronize Documentation & Issue/PR Templates](#37-synchronize-documentation--issuepr-templates)
  - [3.8 Regenerate Optional Local Gitignored `go.work`](#38-regenerate-optional-local-gitignored-gowork)
- [4. Post-Quantum Cryptography Regression Verification (`ADR-0024`)](#4-post-quantum-cryptography-regression-verification-adr-0024)
- [5. Mandatory Linux-Only Post-Upgrade Verification Gate (`ADR-0023`)](#5-mandatory-linux-only-post-upgrade-verification-gate-adr-0023)
- [6. Clean Rollback Procedure (Pre-Tag vs. Post-Tag Forward Fix)](#6-clean-rollback-procedure-pre-tag-vs-post-tag-forward-fix)
- [7. February & August Recurrence Schedule & GitHub Issue Template](#7-february--august-recurrence-schedule--github-issue-template)
- [8. Phase 1 Live Workspace Dry-Run Audit](#8-phase-1-live-workspace-dry-run-audit)

---

## 1. Scope, Policy & Non-Negotiable Invariants

The Go project issues two major releases every year (**February** and **August**) and maintains security fixes strictly for the **two most recent major releases** under the [Go Security Policy](https://go.dev/security/policy). Upgrading PrincessPink promptly on each major release (and immediately on security point releases affecting `stdlib`, TLS, cryptography, or `cmd/go`) prevents multi-year runtime debt and keeps our native post-quantum stack current.

Every Go toolchain upgrade across **Phases 1–5** must preserve these six PrincessPink invariants:

1. **Linux Binaries Exclusively (`ADR-0023`):** All local builds, tests, Qodana scans, CI runners (`ubuntu-latest`), and OCI container builds (`linux/amd64`, `linux/arm64`) use `GOOS=linux` with `CGO_ENABLED=0` for production artifacts (`CGO_ENABLED=1` strictly during `make test-race` / `test-sim` / `test-integration`). Never add Windows (`windows/*`) or macOS (`darwin/*`) build targets or runners.
2. **Standalone Multi-Module Resolution (`GOWORK=off`):** PrincessPink has **no root `go.mod`**, commits zero `replace` directives, commits zero internal `github.com/ladrost/princesspink/libs/*` commit pseudo-versions (`v0.0.0-...`), and keeps `go.work` / `go.work.sum` gitignored (`.gitignore`). CI enforces `GOWORK: off` on every check.
3. **Immutable Module & Service Tags (`P1-25`):** Published Go submodule tags (`libs/<name>/v<MAJOR.MINOR.PATCH>`) recorded in `sum.golang.org` and service release tags (`<service>/v<MAJOR.MINOR.PATCH>`) are **permanently immutable**—never delete or force-move a pushed tag.
4. **Go as Sole Language & Pure-Go Discipline (`ADR-0011`):** Preserve `CGO_ENABLED=0` static builds (pure-Go `modernc.org/sqlite` + `libs/crypto/sqlitevfs`, pure-Go `coder/websocket` in Phase 2+, zero CGo dependencies).
5. **Post-Quantum Cryptography & Deterministic Simulation (`ADR-0024`):** Verify stdlib `crypto/mlkem`, `crypto/mldsa`, `crypto/hpke`, `crypto/tls` hybrid key exchange, and `math/rand/v2` `ChaCha8.Uint64()` stream invariance on every upgrade.
6. **Compulsory Documentation & DoD Parity (`ADR-0014`, `#16`):** Every module modified under `libs/*` or `services/*` must keep `VERSION`, Keep-a-Changelog `CHANGELOG.md`, `README.md`, and `LICENSE` valid for `.github/workflows/ci.yml`'s module DoD check.

---

## 2. Pre-Flight: Upstream Release Notes & Ecosystem Compatibility Review

**Before editing any `go.mod`, `Dockerfile`, or workflow**, review the upstream Go release notes (`https://go.dev/doc/go1.XX` and `https://go.dev/doc/devel/release`) and confirm downstream tool compatibility:

### 2.1 Go Release Notes Review Checklist

- [ ] **`stdlib` Security & Behavioral Changes:** Inspect changes in `net/http`, `encoding/json` / `encoding/json/v2`, `mime`, `mime/multipart`, `crypto/x509`, `os.Root` (used by `libs/crypto/sqlitevfs`), and `database/sql`.
- [ ] **Post-Quantum Cryptography & `GODEBUG` Defaults (`ADR-0024`):** Review all release-note entries for `crypto/tls`, `crypto/mlkem`, `crypto/mldsa`, `crypto/hpke`, `crypto/hkdf`, `lib/fips140`, `cmd/go` ML-DSA SumDB verification, and any new or flipped `GODEBUG` settings (such as `tlskex`, `tlsauth`, or curve preference defaults).
- [ ] **Linux Race Detector (`-race`) & Runtime Requirements:** Confirm `-race` (ThreadSanitizer) and GC/runtime behavior match `ubuntu-latest` kernels and supported Linux hosts (`linux/amd64`, `linux/arm64`).
- [ ] **`go.mod` Semantics & `GOTOOLCHAIN`:** Check any changes to `go` / `toolchain` version resolution, `go mod tidy` defaults, or `cmd/go` module verification.
- [ ] **Deterministic PRNG (`math/rand/v2`):** Confirm raw `rand.ChaCha8.Uint64()` behavior remains identical so `make test-sim` cohort vectors remain reproducible across Go versions ([`docs/DEVELOPER_GUIDE.md` §7.4](DEVELOPER_GUIDE.md#74-deterministic-stochasticity-mathrandv2--scientific-traceability)).

### 2.2 Ecosystem & CI Tooling Compatibility Matrix

Verify that every pinned tool in [`Makefile`](../Makefile) and `.github/workflows/` supports the target Go **`1.XX.Y`** release **before** opening the upgrade PR:

| Tool / Image | Authoritative Pin Location | What to Verify Upstream |
| :--- | :--- | :--- |
| **Go GitHub Runner SDK** | `GO_VERSION` in [`.github/workflows/ci.yml`](../.github/workflows/ci.yml), [`release-service.yml`](../.github/workflows/release-service.yml), [`security.yml`](../.github/workflows/security.yml) | Target version `1.XX.Y` is published in `actions/go-versions` for Linux `ubuntu-latest`. |
| **`goimports`** | `GOIMPORTS_VERSION` in [`Makefile`](../Makefile) *(parsed dynamically by `ci.yml`)* | Upstream `golang.org/x/tools/cmd/goimports` release supports Go `1.XX` syntax & `-local github.com/ladrost/princesspink` grouping. |
| **`golangci-lint` v2** | `GOLANGCI_LINT_VERSION` in [`Makefile`](../Makefile) *(parsed dynamically by `ci.yml`)* | Upstream `golangci-lint` v2 release explicitly supports Go `1.XX` language syntax & `go/types` (check whether new `govet` or `staticcheck` rules require targeted code fixes). |
| **`gosec`** | `GOSEC_VERSION` in [`Makefile`](../Makefile) *(parsed dynamically by `ci.yml`)* | Upstream `github.com/securego/gosec/v2` release supports Go `1.XX` AST/SSA rules without false positives under `-exclude-generated -nosec-require-rules -nosec-require-justification`. |
| **`govulncheck`** | `GOVULNCHECK_VERSION` in [`Makefile`](../Makefile) *(parsed by `ci.yml`; `security.yml` uses `@latest`)* | Compatible with target Go `1.XX` `go/packages` and stdlib vulnerability database entries. |
| **`buf` & BSR Plugins** | `BUF_VERSION` in [`Makefile`](../Makefile); plugins in [`libs/proto/buf.gen.yaml`](../libs/proto/buf.gen.yaml) | `make proto-lint`, `make proto-breaking`, and `make proto-gen-check` produce clean diffs. |
| **JetBrains Qodana (`qodana-go`)** | `QODANA_VERSION` in [`Makefile`](../Makefile); `JetBrains/qodana-action` in [`.github/workflows/ci.yml`](../.github/workflows/ci.yml); [`qodana.yaml`](../qodana.yaml) | Native mode (`--within-docker=false` + `GOROOT` from `actions/setup-go`) parses Go `1.XX` syntax, `go.mod` directives, and `GoFix*` / `CheckDependencyLicenses` inspections cleanly. Also verify GoLand / Qodana release notes if updating `QODANA_VERSION` or cache key prefix (`qodana-2026.3-...`). |
| **GitHub CodeQL (Go)** | `github/codeql-action/{init,analyze}` in [`.github/workflows/security.yml`](../.github/workflows/security.yml) | Confirm `codeql-action` release notes support Go `1.XX` manual extraction (`build-mode: manual`). |
| **Linux Builder & Runtime Images** | `FROM --platform=$BUILDPLATFORM golang:1.XX.Y-trixie` and `gcr.io/distroless/static-debian13:nonroot` in `services/*/Dockerfile` | Confirm both `linux/amd64` and `linux/arm64` manifests exist on Docker Hub / GCR (`docker buildx imagetools inspect`) and pass Trivy `HIGH,CRITICAL` gates. |

---

## 3. Atomic Step-by-Step Upgrade Checklist

Create a dedicated branch from `main` (e.g., `chore/go-1.XX.Y-upgrade`), referencing the tracking GitHub Issue created from [`.github/ISSUE_TEMPLATE/go_upgrade.md`](../.github/ISSUE_TEMPLATE/go_upgrade.md).

### 3.1 Install Target Linux Go SDK & Prepare Clean Standalone State

1. Install the target **Linux** Go `1.XX.Y` distribution (`go1.XX.Y.linux-amd64.tar.gz` or `go1.XX.Y.linux-arm64.tar.gz`) in your Linux environment (native Linux, Linux Dev Container, Linux VM, or Windows WSL2):
   ```bash
   go version
   go env GOOS GOARCH GOROOT
   ```
   Confirm `go version` reports `go1.XX.Y linux/amd64` (or `linux/arm64`).
2. Remove any temporary local gitignored `go.work` / `go.work.sum` while performing standalone module edits and standalone Qodana verification:
   ```bash
   rm -f go.work go.work.sum
   ```
   *(You will regenerate `go.work` at [Step 3.8](#38-regenerate-optional-local-gitignored-gowork) once standalone verification passes.)*

### 3.2 Understand `go` vs. `toolchain` Directives in `go.mod`

Go 1.21+ separates two directives inside `go.mod`:

- **`go <MAJOR.MINOR.PATCH>`** *(mandatory — currently `go 1.27.5` in every `libs/*/go.mod` and `services/*/go.mod`)*: Sets both the **minimum Go version** required to build the module and the **Go language semantics** (loop-variable scoping, standard library APIs such as `crypto/mldsa` and `crypto/hpke`, etc.).
- **`toolchain go<MAJOR.MINOR.PATCH>`** *(optional — omitted when `go` already pins the exact target baseline)*: Instructs Go's toolchain switcher (`GOTOOLCHAIN=auto`) which minimum toolchain binary to use when compiling the module if higher than the `go` directive.

**PrincessPink Policy for `go` and `toolchain`:**

- Always raise the **`go` language directive** across all modules when adopting a scheduled February/August minor release or when a security fix requires that minimum patch version (for example, `go 1.27.5` in `#129`), keeping every `go.mod`'s `go` directive aligned with `GO_VERSION` in `.github/workflows/*.yml`.
- **Do not leave stale or mismatched `toolchain` lines** (which `go` may auto-insert if an older `go` directive is edited with a newer local compiler). Either:
  - **Standard Mode (Recommended — clean single-line alignment):** Pin `go 1.XX.Y` and clear any redundant `toolchain` line with `-toolchain=none` (`go mod edit -go=1.XX.Y -toolchain=none`), matching the current Phase 1 baseline where `go` and `GO_VERSION` are identical.
  - **Staged Minimum Language Floor Mode (Optional — when intentionally holding `go 1.XX.0` across a patch cycle while requiring builder `go1.XX.Y`):** Pin both `-go=1.XX.0 -toolchain=go1.XX.Y` consistently across **every** `go.mod` AND set `GO_VERSION: '1.XX.Y'` across `.github/workflows/{ci,release-service,security}.yml` and `services/*/Dockerfile` so `actions/setup-go` never triggers unexpected toolchain auto-downloads in CI.

### 3.3 Upgrade Standalone `libs/*/go.mod` & `services/*/go.mod` (Topological SemVer Sequence)

Discover every standalone module dynamically (matching root [`Makefile`](../Makefile) and [`.github/workflows/ci.yml`](../.github/workflows/ci.yml)):

> **Automation Shortcut:** Most mechanical edits in Sections 3.1–3.4 (`go.mod`, `VERSION`, `README.md`, `CHANGELOG.md`, `services/*/Dockerfile`, workflows, templates, `.golangci.yml`, and `qodana.yaml`) can be executed automatically via `make release-prep MODE=go-upgrade TARGET_GO=1.XX.Y` or GitHub Actions [`.github/workflows/prepare-release.yml`](../.github/workflows/prepare-release.yml) (see [`docs/RELEASE_AUTOMATION.md`](RELEASE_AUTOMATION.md)). Use the steps below to verify each wave and review flagged prose documentation (§3.7).

```bash
find libs -name go.mod | sort
find services -mindepth 2 -maxdepth 2 -name go.mod | sort
```

Respect PrincessPink's **strictly acyclic `libs/*` dependency topology** established in `P1-25` (never commit `replace` directives or `v0.0.0-` internal pseudo-versions):

```text
Layer 0 (zero internal libs/* deps):   libs/uuid, libs/config, libs/crypto
                                            │
                                            ▼
Layer 1 (depends on Layer 0):          libs/logging (config, uuid)
                                       libs/telemetry (config)
                                            │
                                            ▼
Layer 2 (depends on Layers 0–1):       libs/proto (config, logging, telemetry, uuid)
                                            │
                                            ▼
Layer 3 (Microservices):               services/user-admin (all 6 libs/*)
                                       + future Phase 2–4 services/*/go.mod
```

#### Choose Your Module Release Path

- **Path A — Full Topological `libs/*` SemVer Release Sequence *(Mandatory for February/August minor upgrades, new stdlib API adoption, or any `libs/*` code/dependency changes)*:**
  Because `.github/workflows/ci.yml` verifies every module independently with `GOWORK=off` and rejects `replace` directives and `v0.0.0-` pseudo-versions, publish `libs/*` upgrades strictly layer by layer (`Layer 0` → `Layer 1` → `Layer 2` → `services/*`) using the two-PR workflow ([`docs/DEVELOPER_GUIDE.md` §10.3](DEVELOPER_GUIDE.md#103-github-actions-cicd-parity--independent-semver-releases)):

  1. **Layer 0 (`libs/uuid`, `libs/config`, `libs/crypto`):**
     For each module in Layer 0:
     - Update `go` (and `toolchain`, if staged) directive:
       ```bash
       (cd libs/<name> && GOWORK=off go mod edit -go=1.XX.Y -toolchain=none && GOWORK=off go mod tidy)
       ```
       *(Or `-toolchain=go1.XX.Y` if keeping a lower `go` floor.)*
     - Update `libs/<name>/VERSION` (bump minor or patch SemVer, e.g. `0.1.2` → `0.1.3`), add a dated `## [<NEW_VER>] - YYYY-MM-DD` section + comparison links in `libs/<name>/CHANGELOG.md`, and update `Go Baseline` in `libs/<name>/README.md`.
     - Verify standalone: `GOWORK=off make check MODULE=libs/<name>` and `GOWORK=off make doc MODULE=libs/<name>`.
     - Merge Layer 0 PR(s) to `main`, then create and push immutable Go submodule tags (using `make tag-push` so tags push 1-by-1 and never hit GitHub's >3-tag push limit):
       ```bash
       make versions
       make tag MODULE=libs/uuid
       make tag MODULE=libs/config
       make tag MODULE=libs/crypto
       make tag-push
       ```
     - Confirm Go proxy / VCS visibility before upgrading Layer 1 (`GOPROXY=https://proxy.golang.org GOWORK=off go list -m github.com/ladrost/princesspink/libs/config@v<VER>`).

  2. **Layer 1 (`libs/logging`, `libs/telemetry`):**
     - Update Layer 0 pins and `go`/`toolchain` directives:
       ```bash
       (cd libs/logging && \
         GOWORK=off go mod edit -go=1.XX.Y -toolchain=none && \
         GOWORK=off go get github.com/ladrost/princesspink/libs/config@v<NEW> \
                           github.com/ladrost/princesspink/libs/uuid@v<NEW> && \
         GOWORK=off go mod tidy)
       (cd libs/telemetry && \
         GOWORK=off go mod edit -go=1.XX.Y -toolchain=none && \
         GOWORK=off go get github.com/ladrost/princesspink/libs/config@v<NEW> && \
         GOWORK=off go mod tidy)
       ```
     - Bump `VERSION`, `CHANGELOG.md`, and `README.md` for `libs/logging` and `libs/telemetry`; verify `GOWORK=off make check MODULE=libs/<name>` & `GOWORK=off make doc MODULE=libs/<name>`; merge to `main`; then tag and push:
       ```bash
       make tag MODULE=libs/logging
       make tag MODULE=libs/telemetry
       make tag-push
       ```

  3. **Layer 2 (`libs/proto`):**
     - Update Layer 0 + Layer 1 pins and `go`/`toolchain` directives:
       ```bash
       (cd libs/proto && \
         GOWORK=off go mod edit -go=1.XX.Y -toolchain=none && \
         GOWORK=off go get github.com/ladrost/princesspink/libs/config@v<NEW> \
                           github.com/ladrost/princesspink/libs/logging@v<NEW> \
                           github.com/ladrost/princesspink/libs/telemetry@v<NEW> \
                           github.com/ladrost/princesspink/libs/uuid@v<NEW> && \
         GOWORK=off go mod tidy)
       ```
     - If `.proto` files or `buf.gen.yaml` BSR plugin versions changed, run `make proto-lint && make proto-breaking && make proto-gen && make proto-gen-check`.
     - Bump `libs/proto/{VERSION,CHANGELOG.md,README.md}`, verify `GOWORK=off make check MODULE=libs/proto`, merge to `main`, then tag and push:
       ```bash
       make tag MODULE=libs/proto
       make tag-push MODULE=libs/proto
       ```

  4. **Layer 3 — All Microservices (`services/*/go.mod`, starting with `services/user-admin`):**
     - For every `services/<svc>/`:
       ```bash
       (cd services/<svc> && \
         GOWORK=off go mod edit -go=1.XX.Y -toolchain=none && \
         GOWORK=off go get github.com/ladrost/princesspink/libs/config@v<NEW> \
                           github.com/ladrost/princesspink/libs/crypto@v<NEW> \
                           github.com/ladrost/princesspink/libs/logging@v<NEW> \
                           github.com/ladrost/princesspink/libs/proto@v<NEW> \
                           github.com/ladrost/princesspink/libs/telemetry@v<NEW> \
                           github.com/ladrost/princesspink/libs/uuid@v<NEW> && \
         GOWORK=off go mod tidy)
       ```
     - Update `services/<svc>/CHANGELOG.md` (`[Unreleased]` or new release heading) and `services/<svc>/README.md` (`Go Baseline`). Remember: **never create `<service>/v<VERSION>` release Git tags inside feature PRs**—maintainers tag after merge via `make tag SERVICE=<svc>` and push safely 1-by-1 via `make tag-push` (never `git push --tags` across 4+ services, as GitHub drops tag workflow triggers when >3 tags are pushed at once).

- **Path B — Atomic Patch Toolchain Bump *(Allowed ONLY for same-minor security point releases with zero `libs/*` code/API edits, e.g., `1.27.4` → `1.27.5` in `#129`)*:**
  When only raising the patch baseline uniformly with no `libs/*` API changes, update `go` (and `toolchain` if staged) in every `libs/*/go.mod` and `services/*/go.mod` atomically and tidy standalone:
  ```bash
  for gomod in $(find libs -name go.mod | sort) $(find services -mindepth 2 -maxdepth 2 -name go.mod | sort); do
    mod="${gomod%/go.mod}"
    (cd "${mod}" && GOWORK=off go mod edit -go=1.XX.Y -toolchain=none)
  done
  GOWORK=off make tidy
  GOWORK=off make deps
  ```
  Even on Path B, verify zero internal `v0.0.0-` pseudo-versions or `replace` directives exist, and bump/re-tag affected `services/<svc>` releases via `release-service.yml` so production container images receive the patched Go runtime!

### 3.4 Upgrade Multi-Stage Linux Dockerfiles (`services/*/Dockerfile`) & Digest Checks

Discover every service `Dockerfile`:

```bash
find services -maxdepth 2 -name Dockerfile | sort
```

*(Phase 1 live file: [`services/user-admin/Dockerfile`](../services/user-admin/Dockerfile); expands automatically as Phases 2–4 add services.)*

For **each** `services/<svc>/Dockerfile`:

- [ ] **Update Builder Base Image:** Bump `FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS builder` → `FROM --platform=$BUILDPLATFORM golang:1.XX.Y-trixie AS builder` (or update the Debian codename together with `distroless/static` when moving Debian major releases).
- [ ] **Verify Multi-Arch Linux Availability:**
  ```bash
  docker buildx imagetools inspect golang:1.XX.Y-trixie
  docker buildx imagetools inspect gcr.io/distroless/static-debian13:nonroot
  ```
  Confirm both **`linux/amd64`** and **`linux/arm64`** manifests are present.
- [ ] **Check `distroless/static` & Digest/CVE Hygiene:** Verify runtime stage `FROM gcr.io/distroless/static-debian13:nonroot` (or digest-pinned equivalent managed via [`.github/dependabot.yml`](../.github/dependabot.yml) `docker` updates) has zero `HIGH`/`CRITICAL` Trivy CVEs via `make docker-build` + `make docker-scan`.
- [ ] **Confirm Build Invariants (`ADR-0023`):** Preserve `ENV GOWORK=off`, `CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}"`, `-trimpath`, `-ldflags`, `USER nonroot:nonroot`, and zero Windows/macOS images or `.exe` suffixes.

### 3.5 Update Root `Makefile`, `.golangci.yml` & `qodana.yaml`

- [ ] **Root [`Makefile`](../Makefile):**
  - Review and bump pinned developer tool versions (lines 27–30) compatible with Go `1.XX.Y`:
    - `GOLANGCI_LINT_VERSION` *(currently `v2.15.0`)*
    - `GOSEC_VERSION` *(currently `v2.30.0`)*
    - `GOVULNCHECK_VERSION` *(currently `v1.11.0`)*
    - `BUF_VERSION` *(currently `v1.75.0`)*
    - `QODANA_VERSION` *(currently `v2026.3.2`)*
  - Refresh local Linux binaries:
    ```bash
    make tools
    make tools-qodana   # Optional: SHA-256 verified pinned Linux Qodana CLI
    ```
  - Verify `make help`, `GOOS=linux` non-Linux rejection guards, and `make proto-lint`.
- [ ] **Root [`.golangci.yml`](../.golangci.yml):**
  - Update the header Go baseline comment (`Go 1.XX+`).
  - Run `GOWORK=off make lint` with the refreshed `golangci-lint` v2 binary. If new Go `1.XX` `govet` / `staticcheck` / `godoclint` / `gosec` diagnostics appear, fix them cleanly at the root cause—**never** disable compulsory `ADR-0014` doc checks or insert bare `//nolint` directives.
- [ ] **Root [`qodana.yaml`](../qodana.yaml):**
  - Update the header Go baseline comment (`Go 1.XX.Y+ toolchain`).
  - Verify `withinDocker: false`, `bootstrap: make deps`, `CheckDependencyLicenses` (`BSD-3-Clause` compatibility), and `GoFix*` / Go doc inspections pass cleanly with `failThreshold: 0`.

### 3.6 Update GitHub Actions Workflows (`.github/workflows/{ci,release-service,security}.yml`)

Audit and update all three Linux-only workflows (`ubuntu-latest`, `GOWORK: off`, `GOOS: linux`):

| Workflow File | Keys / Steps to Update & Verify |
| :--- | :--- |
| **[`.github/workflows/ci.yml`](../.github/workflows/ci.yml)** | 1. Update header comment (`explicit Go 1.XX.Y`) and top-level `env.GO_VERSION: '1.XX.Y'` (keeping `env.GOWORK: off` and `env.GOOS: linux`).<br>2. Confirm `changes` job extracts `GOIMPORTS_VERSION`, `GOLANGCI_LINT_VERSION`, `GOSEC_VERSION`, `GOVULNCHECK_VERSION`, and `BUF_VERSION` cleanly from [`Makefile`](../Makefile).<br>3. Verify `actions/setup-go` SHA pin in `go-check`, `proto`, `test-sim`, `test-integration`, and `qodana` jobs.<br>4. Verify `JetBrains/qodana-action` version (`args: --linter qodana-go --within-docker=false --fail-threshold 0 --print-problems`, `GOROOT: ${{ steps.go.outputs.GOROOT }}`) and update `primary-cache-key` / `additional-cache-key` prefix if bumping Qodana major (`qodana-2026.3-...`). |
| **[`.github/workflows/release-service.yml`](../.github/workflows/release-service.yml)** | 1. Update top-level `env.GO_VERSION: '1.XX.Y'` (keeping `env.GOWORK: off`, `CGO_ENABLED: '0'`, `GOOS: linux`).<br>2. Verify `actions/setup-go`, `make tools` (`Makefile` tool pins), and `aquasecurity/trivy-action` (`v0.36.0` / Trivy `v0.77.0`) against `linux/amd64` + `linux/arm64` OCI archives.<br>3. Dry-run verify via GitHub Actions `workflow_dispatch` (`service=user-admin` or `service=all`) after merge. |
| **[`.github/workflows/security.yml`](../.github/workflows/security.yml)** | 1. Update top-level `env.GO_VERSION: '1.XX.Y'` (keeping `env.GOWORK: off`, `CGO_ENABLED: '0'`, `GOOS: linux`).<br>2. Verify `govulncheck` job, `codeql` job (`github/codeql-action/init` & `analyze` with `languages: go`, `build-mode: manual`, executing `make deps` + `(cd "${mod}" && go build ./...)`), and `trivy-services` multi-arch build/scan.<br>3. Trigger `workflow_dispatch` on `main` after merge to confirm `govulncheck`, `codeql`, and `trivy-services` pass end-to-end. |
| **[`.github/dependabot.yml`](../.github/dependabot.yml)** | Confirm weekly `gomod` (`/libs/*`, `/services/*`), `docker` (`/services/*`), and `github-actions` (`/`) update groups remain healthy and unblocked. |

### 3.7 Synchronize Documentation & Issue/PR Templates

Run a repository-wide search for the previous version string before finalizing the PR (replace `1\.27` with the outgoing version pattern):

```bash
grep -rnE '1\.27(\.[0-9]+)?' \
  README.md AGENTS.md CONTRIBUTING.md SECURITY.md \
  .golangci.yml qodana.yaml .github/ docs/ libs/ services/
```

Update every active baseline reference atomically (preserving intentional historical Phase 0 / changelog / completed-PR notes such as `#129`):

- [ ] **[`docs/GO_UPGRADE_CHECKLIST.md`](GO_UPGRADE_CHECKLIST.md)** *(this file)* — Update `Last Updated` and `Current Go Baseline`.
- [ ] **[`docs/DEVELOPER_GUIDE.md`](DEVELOPER_GUIDE.md)** — Update header `Go Baseline`, [§1.2](DEVELOPER_GUIDE.md#12-non-negotiable-engineering--content-safety-principles), [§2.2 Prerequisites](DEVELOPER_GUIDE.md#22-toolchain-workspace-gowork--ide-setup), [§2.4](DEVELOPER_GUIDE.md#24-regular-go-toolchain-upgrade-policy-75), [§3.1](DEVELOPER_GUIDE.md#31-repository-layout--module-boundaries-libs-vs-services), §4 heading, [§10.3](DEVELOPER_GUIDE.md#103-github-actions-cicd-parity--independent-semver-releases), and [§10.4 DoD](DEVELOPER_GUIDE.md#104-pre-pr-developer-definition-of-done-checklist).
- [ ] **[`docs/SETUP.md`](SETUP.md)** — Update §3.1 and Stage 0 Go minimum prerequisites (`Go 1.XX.Y+`).
- [ ] **[`README.md`](../README.md)** — Update Go Version badge, Architecture at a Glance table, Repository Structure comment, and Documentation bullets.
- [ ] **[`CHANGELOG.md`](../CHANGELOG.md)** — Record the workspace Go toolchain baseline upgrade under `## [Unreleased]` (or the active milestone) while preserving historical Go versions inside earlier signed-off Phase/Wave sections.
- [ ] **[`AGENTS.md`](../AGENTS.md)** — Update §1 CI Go version note and §4 Multi-Module Workspace (`go 1.XX.Y`).
- [ ] **[`CONTRIBUTING.md`](../CONTRIBUTING.md)** — Update `Before You Start`, `Prerequisites`, `Scaffolding` (`go 1.XX.Y`), and §Pull Request Checklist.
- [ ] **[`SECURITY.md`](../SECURITY.md)** — Update `Supported Versions` table (`Go Toolchain (go.mod / CI)`) and `Security Architecture` notes.
- [ ] **[`.github/ISSUE_TEMPLATE/bug_report.md`](../.github/ISSUE_TEMPLATE/bug_report.md)**, **[`.github/PULL_REQUEST_TEMPLATE.md`](../.github/PULL_REQUEST_TEMPLATE.md)**, and **[`.github/ISSUE_TEMPLATE/go_upgrade.md`](../.github/ISSUE_TEMPLATE/go_upgrade.md)** — Update baseline Go version hints.
- [ ] **Templates & Module READMEs:** Update `Go Baseline` in [`docs/templates/lib-README.md`](templates/lib-README.md), [`docs/templates/service-README.md`](templates/service-README.md), every `libs/*/README.md`, and every `services/*/README.md`.
- [ ] **Architecture & Domain Specs *(when major/minor baseline bumps)*:** Reconcile active baseline mentions in [`docs/Concept.md`](Concept.md), [`docs/ROADMAP.md`](ROADMAP.md), [`docs/api/README.md`](api/README.md), [`docs/domain/data-models.md`](domain/data-models.md), and [`docs/architecture/`](architecture/) (`c4-model.md`, `system-context.md`, and relevant ADRs such as `ADR-0008`, `ADR-0009`, `ADR-0011`, `ADR-0024`).

### 3.8 Regenerate Optional Local Gitignored `go.work`

After standalone `GOWORK=off` checks pass, contributors who use GoLand or VS Code with a local `go.work` should regenerate it cleanly against the upgraded toolchain:

```bash
rm -f go.work go.work.sum
make work-use
```

> **Important Reminders:**
> - `go.work` and `go.work.sum` are gitignored in [`.gitignore`](../.gitignore)—**never commit them**.
> - **Use `make work-use` alone for local IDE indexing; be careful with `make work-sync`:** `go work sync` writes MVS transitive upgrades from downstream `services/*/go.mod` files back into `libs/*/go.mod` and `libs/*/go.sum` (requiring `libs/*` module bumps if committed). Only run `make work-sync` during intentional cross-module dependency syncs, and always inspect `git status` / `git diff -- libs/ services/` afterward.
> - Do **not** run `GOWORK=off make qodana` while `go.work` exists in the repository root (`Makefile` fails fast because Qodana/GoLand inspects `go.work` under `.` and breaks under `GOWORK=off`). Either remove `go.work` / `go.work.sum` for standalone CI-parity `make qodana`, or run `make qodana` without `GOWORK=off`.

---

## 4. Post-Quantum Cryptography Regression Verification (`ADR-0024`)

PrincessPink relies directly on Go standard library post-quantum cryptography (`crypto/mlkem`, `crypto/mldsa`, `crypto/hpke`, `crypto/tls`, `crypto/hkdf`) across transport, JWTs, schema DEK wrapping, GDPR per-user erasure keys, and SQLite manifest signatures. Execute these targeted regression checks under `GOWORK=off` after every Go upgrade:

```bash
# 1. libs/crypto — HPKE ML-KEM-1024+P-384 KEK wrap/unwrap, explicit crypto/mlkem components,
#    FIPS 204 ML-DSA-65/87 PEM/seed/JWS/SQLite manifest verification, HKDF-SHA-384 & AEAD
(cd libs/crypto && GOWORK=off CGO_ENABLED=1 go test -race -count=1 -v \
  -run 'Test(HPKEHybridKEKWrapUnwrapRoundTrip|KEKDeriveFromHexAndExplicitMLKEMComponents|MLDSASignVerifyPEMAndSeedRoundTrip|MLDSAJWSAndOverlappingKeyRotation|MLDSASQLiteDatasetManifestVerification)' ./...)

# 2. libs/config — PQ Hybrid TLS 1.3 CurvePreferences (SecP384r1MLKEM1024, X25519MLKEM768,
#    SecP256r1MLKEM768, optional MLKEM1024), classical rejection, ML-DSA X.509 cert loading & EncryptionConfig
(cd libs/config && GOWORK=off CGO_ENABLED=1 go test -race -count=1 -v \
  -run 'Test(BuildTLSConfig|EncryptionConfig)' ./...)

# 3. libs/proto/grpcutil — Mandatory cloud PQ Hybrid mTLS handshake & guardrail enforcement
(cd libs/proto && GOWORK=off CGO_ENABLED=1 go test -race -count=1 -v \
  -run 'TestCloudPQHybridTLSHandshakeMLDSAAndGuardrails' ./grpcutil)

# 4. libs/telemetry — Internal admin :9090 ML-DSA-65 mTLS & OTLP PQ Hybrid TLS 1.3 propagation
(cd libs/telemetry && GOWORK=off CGO_ENABLED=1 go test -race -count=1 -v \
  -run 'Test(AdminServerCloudMLDSA65AndPQOptOutRejection|OTLPExporterPropagatesPQHybridTLS13)' ./...)

# 5. services/user-admin — ML-DSA-65 JWT/JWKS rotation & per-user HPKE ML-KEM-1024+P-384 erasure keys
(cd services/user-admin && GOWORK=off CGO_ENABLED=1 go test -race -count=1 -v \
  -run 'Test(JWTManagerConfigLoadMLDSA65TransitionalEdDSAAndZeroPII|UserErasureKeyManagerAllSevenPIIColumnsTamperAndShredding)' ./internal/crypto)
```

Confirm in test output and Go release notes that:

- [ ] Default TLS 1.3 handshake still negotiates `X25519MLKEM768`, explicit `SecP384r1MLKEM1024` (CNSA 2.0 priority) and `MLKEM1024` succeed, and classical-only `X25519` peers remain rejected when `TLS_PQ_REQUIRED=true`.
- [ ] FIPS 204 `ML-DSA-65` and `ML-DSA-87` PKCS#8/PKIX PEM parsing, JWS signatures, and X.509 certificate handshakes continue passing with zero new `GODEBUG` regressions.
- [ ] `hpke.MLKEM1024P384()` key derivation, wrapping, unwrapping, and bit-flip tamper detection remain intact.

---

## 5. Mandatory Linux-Only Post-Upgrade Verification Gate (`ADR-0023`)

Execute the entire Linux-only verification suite under standalone module resolution (`GOWORK=off` except `make qodana` if a local `go.work` exists) before requesting review:

```bash
# 1. Verify all module VERSION files and reject internal libs/* pseudo-versions
make versions
grep -rnE 'github\.com/ladrost/princesspink/libs/[a-z0-9-]+[[:space:]]+v0\.0\.0-' libs/*/go.mod services/*/go.mod && exit 1 || true
grep -rn 'replace[[:space:]]' libs/*/go.mod services/*/go.mod && exit 1 || true

# 2. Download & cryptographically verify all standalone module dependencies
GOWORK=off make deps

# 3. Full CI quality gate (fmt-check -> goimports-check -> vet -> golangci-lint v2 -> gosec -> test-gate -> govulncheck)
GOWORK=off make check

# 4. Render Go package docs & verified Example* tests across every module
GOWORK=off make doc

# 5. JetBrains Qodana Go static analysis + BSD-3-Clause CheckDependencyLicenses
#    (Ensure go.work is removed for standalone CI parity; requires QODANA_TOKEN or .local/secrets/qodana-token)
make qodana

# 6. Protobuf contracts (Buf STANDARD + COMMENTS lint, breaking check against main, clean-diff codegen)
make proto-lint
make proto-breaking
make proto-gen-check

# 7. Deterministic fixed-seed simulation cohort tests (verifies math/rand/v2 ChaCha8 invariance)
GOWORK=off make test-sim

# 8. Linux Docker / Testcontainers integration tests (postgres:19-alpine + nats:2-alpine)
GOWORK=off make test-integration

# 9. Static Linux binary build & ELF linkage verification
GOWORK=off make build
file bin/*   # Expect statically linked Linux ELF binary

# 10. Multi-stage Linux container build & Trivy HIGH/CRITICAL CVE scan
make docker-build
make docker-scan
```

When runtime services, Dockerfiles, or local stack behavior changed, also run the end-to-end local Linux setup verification and CI workflow dry-runs:

```bash
# Local Linux Compose runtime verification (PostgreSQL 19+ + AES-256 NATS + user-admin)
make dev-up
make setup-local
make setup-verify
make dev-down
```

After merging to `main`:

- [ ] Confirm `.github/workflows/ci.yml` passes full-workspace fan-out (`changes`, `go-check`, `qodana`, `proto`, `refdata`, `test-sim`, `test-integration`, `ci`) — triggered automatically when `.github/workflows/ci.yml` / `Makefile` changes are merged into `main`, or explicitly via `workflow_dispatch` (`full_workspace=true`).
- [ ] Run `.github/workflows/security.yml` via `workflow_dispatch` to validate `govulncheck`, `codeql`, and multi-arch `trivy-services`.
- [ ] Run `.github/workflows/release-service.yml` via `workflow_dispatch` (e.g., `service=user-admin` or `service=all`) to validate Linux `amd64`/`arm64` multi-arch Buildx, Trivy gates, SPDX SBOMs, and Sigstore dry-run attestations.

---

## 6. Clean Rollback Procedure (Pre-Tag vs. Post-Tag Forward Fix)

Choose the rollback path strictly based on whether immutable Git tags have been pushed:

### Case A — Regression Discovered Before Merge or Before Pushing Git Tags

1. Revert or amend the upgrade branch commits (`git revert` / reset PR branch before merge).
2. Restore the prior `Makefile` tool pins and run `make tools` (and `make tools-qodana` if `QODANA_VERSION` changed).
3. Restore the prior local Linux Go SDK, clear build/test caches (`go clean -cache -testcache`), and re-verify `GOWORK=off make check`.

### Case B — Regression Discovered After Merging to `main` or Pushing `libs/*` / `<service>/v*` Tags

> **Non-Negotiable Tag Immutability Rule (`sum.golang.org`):** Once any `libs/<name>/v<VERSION>` tag is pushed and fetched by Go's module proxy or checksum database, its checksum is permanently immutable. **NEVER delete, re-tag, or force-push a published `libs/<name>/v*` or `<service>/v*` tag.** Always fix forward.

1. **Revert Code & Tooling on `main` via PR:** Open a revert PR restoring the previous `go` / `toolchain` directives, `services/*/Dockerfile` `golang:<PREV_VER>-trixie` builder images, [`Makefile`](../Makefile) tool versions, [`.github/workflows/`](../.github/workflows/ci.yml) `GO_VERSION`, and documentation.
2. **Forward-Tag Affected `libs/*` (Topological Order, Only If New `libs/*` Tags Were Already Pushed at the Regressing Go Version):**
   - If the already-pushed `libs/<name>/v<TAG>` pins a higher `go` directive incompatible with the rolled-back toolchain, bump `libs/<name>/VERSION` to the next patch version (e.g., `0.1.3` → `0.1.4`), document the forward rollback in `libs/<name>/CHANGELOG.md`, update dependent `libs/*` pins layer by layer (`Layer 0 → Layer 1 → Layer 2`), merge, and push fresh tags 1-by-1 via `make tag MODULE=libs/<name> && make tag-push MODULE=libs/<name>`.
3. **Forward-Release Affected Microservices:**
   - Update `services/<svc>/go.mod` to the clean `libs/*` pins and prior `go` directive, bump `services/<svc>/VERSION` + `CHANGELOG.md`, verify `GOWORK=off make check SERVICE=<svc>`, `make docker-build`, and `make docker-scan`, merge, and tag `make tag SERVICE=<svc> && make tag-push SERVICE=<svc>`.
4. **Incident / Advisory Follow-Up:** Document root cause in the tracking GitHub Issue (or publish a GitHub Security Advisory per [`SECURITY.md`](../SECURITY.md) if rollback was security-driven) before re-attempting the upgrade.

---

## 7. February & August Recurrence Schedule & GitHub Issue Template

| Release Window | Trigger Event | Target Completion SLA | Notes |
| :--- | :--- | :--- | :--- |
| **February (`go1.XX.0`)** | Upstream Go February GA release | Within **2–4 weeks** of GA *(once `golang:<VER>-trixie`, `golangci-lint` v2, Qodana, and CodeQL support land)* | Execute Path A (topological `libs/*` + `services/*` + full `ADR-0024` PQ & `test-sim` validation). |
| **August (`go1.YY.0`)** | Upstream Go August GA release | Within **2–4 weeks** of GA *(once `golang:<VER>-trixie`, `golangci-lint` v2, Qodana, and CodeQL support land)* | Execute Path A (topological `libs/*` + `services/*` + full `ADR-0024` PQ & `test-sim` validation). |
| **Out-of-Band Security (`go1.XX.Z`)** | Upstream Go security point release | Within **48–72 hours** for `crypto/tls`, `crypto/*`, `net/http`, or `cmd/go` CVEs | Evaluate Path B atomic patch bump + service image rebuild/release; accelerate to immediate release if reachable via `govulncheck`. |

**Creating the Recurring Tracking Issue:**

Use the dedicated GitHub Issue template **[`.github/ISSUE_TEMPLATE/go_upgrade.md`](../.github/ISSUE_TEMPLATE/go_upgrade.md)** (`Go Toolchain Upgrade`) on February 15, August 15, or immediately upon a security release announcement. Link the tracking issue in the upgrade PR and complete every verification box above before closing.

---

## 8. Phase 1 Live Workspace Dry-Run Audit

This checklist was dry-run audited on **2026-12-12** (and re-verified at **2026-12-13** Phase 1 Exit Audit [`#133`](https://github.com/ladrost/princesspink/issues/133)) against the live Phase 1 baseline at **Go `1.27.5`**:

- **Standalone Go Modules Verified (`7/7`, all carrying `go 1.27.5`, `VERSION`, `README.md`, `CHANGELOG.md`, `LICENSE`):**
  - Layer 0: `libs/uuid` (`v0.1.3`), `libs/config` (`v0.1.2`), `libs/crypto` (`v0.1.3`)
  - Layer 1: `libs/logging` (`v0.1.4`), `libs/telemetry` (`v0.1.4`)
  - Layer 2: `libs/proto` (`v0.1.4`)
  - Layer 3: `services/user-admin` (`v0.1.1`)
- **Dockerfiles Verified:** `services/user-admin/Dockerfile` (`golang:1.27.5-bookworm` builder + `gcr.io/distroless/static-debian12:nonroot` runtime, `ENV GOWORK=off`, `CGO_ENABLED=0`, `linux/amd64` + `linux/arm64`)
- **CI/CD & Tooling Files Verified:** `.github/workflows/ci.yml`, `.github/workflows/release-service.yml`, `.github/workflows/security.yml`, `.github/dependabot.yml`, `Makefile` (`GOLANGCI_LINT_VERSION=v2.15.0`, `GOVULNCHECK_VERSION=v1.10.0`, `BUF_VERSION=v1.75.0`, `QODANA_VERSION=v2026.3.2`), `.golangci.yml`, and `qodana.yaml`
- **Commands Dry-Run Verified on Linux (`GOOS=linux`, `GOWORK=off`):** `make versions`, pseudo-version/`replace` checks, `GOWORK=off make deps`, `GOWORK=off make check`, `GOWORK=off make doc`, `make proto-lint`, `make proto-breaking`, `make proto-gen-check`, `GOWORK=off make test-sim`, `GOWORK=off make test-integration` (Testcontainers `postgres:19-alpine` & `nats:2-alpine`), `GOWORK=off make build` (verified statically linked Linux ELF via `file bin/user-admin`), `docker buildx imagetools inspect` (`golang:1.27.5-bookworm` & `gcr.io/distroless/static-debian12:nonroot` `linux/amd64`/`linux/arm64` manifests), `make docker-build`, `make docker-scan` (`0` CVEs), `make qodana` (`0` problems detected), `make work-use` (verifying also that `make work-sync` must be avoided unless intentionally syncing `libs/*/go.mod` MVS pins), and all targeted `ADR-0024` post-quantum cryptography regression tests across `libs/crypto`, `libs/config`, `libs/proto/grpcutil`, `libs/telemetry`, and `services/user-admin/internal/crypto`.
