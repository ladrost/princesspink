# ADR-0023: Linux-Only Binaries Policy for Development, Testing, and Production

- **Status:** Accepted
- **Date:** 2026-12-01
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/Concept.md`](../Concept.md), [`docs/ROADMAP.md`](../ROADMAP.md), [`docs/SETUP.md`](../SETUP.md), [`README.md`](../../README.md), [`AGENTS.md`](../../AGENTS.md), [`CONTRIBUTING.md`](../../CONTRIBUTING.md), [`SECURITY.md`](../../SECURITY.md), [`Makefile`](../../Makefile), [`.github/ISSUE_TEMPLATE/bug_report.md`](../../.github/ISSUE_TEMPLATE/bug_report.md), [`.github/PULL_REQUEST_TEMPLATE.md`](../../.github/PULL_REQUEST_TEMPLATE.md), [`ADR-0001`](ADR-0001-minimum-postgresql-version.md), [`ADR-0008`](ADR-0008-multi-module-makefile-build-automation.md), [`ADR-0009`](ADR-0009-github-actions-ci-cd.md), [`ADR-0011`](ADR-0011-go-as-sole-programming-language.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0014`](ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0016`](ADR-0016-technical-system-administration.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0022`](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md)

---

## Context

PrincessPink is a cloud-native distributed platform composed of **35+ independently versioned Go 1.27+ microservices** ([ADR-0011](ADR-0011-go-as-sole-programming-language.md)) deployed as static `CGO_ENABLED=0` `distroless/static` containers on **Linux-based Microsoft Azure Kubernetes Service (AKS)** node pools ([ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)). All end-user interactions (Players, Game Masters, Biology Scientists, and System Administrators) occur strictly through **standard web browsers** over HTTPS and paired browser WebSockets (`wss://`), with **zero desktop or native client binaries** ([ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md), [ADR-0022](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md)).

Because Go supports compiling for many operating systems (`GOOS=windows`, `GOOS=darwin`, `GOOS=linux`, etc.), leaving the target operating system implicit creates real ambiguity and engineering drag across **Development (`Dev`)**, **Testing (`Test`)**, and **Production (`Prod`)** (GitHub Issue [`#76`](https://github.com/ladrost/princesspink/issues/76)):

1. **Silent Host-OS Drift in Local Builds & Tests:** Auto-detecting `GOOS` from a contributor's workstation silently builds and tests Mach-O (`darwin/*`) or PE (`windows/*`) binaries whose behavior diverges from Linux on POSIX signals (`SIGTERM`/`SIGINT` graceful drain for Eco Modus [ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)), file permissions (`0600` `.local/secrets/` [ADR-0017](ADR-0017-system-setup-and-bootstrap-process.md)), case-sensitive paths, SQLite WAL file locking (`modernc.org/sqlite`), and Docker/Testcontainers bind mounts.
2. **Unnecessary Cross-OS CI Matrix & Release Overhead:** Supporting Windows (`windows-latest`) and macOS (`macos-latest`) CI runners, cross-OS bug triage, OS-specific build tags (`*_windows.go`, `*_darwin.go`), or non-Linux release archives consumes significant GitHub Actions minutes and maintainer effort for targets PrincessPink **never deploys or uses**.
3. **Inconsistent Phase 0 Artifacts:** Early Phase 0 scaffolding contained subtle ambiguities—such as host-OS `GOOS` auto-detection in root [`Makefile`](../../Makefile), a `darwin/arm64` example in [`.github/ISSUE_TEMPLATE/bug_report.md`](../../.github/ISSUE_TEMPLATE/bug_report.md), and a macOS mention in [ADR-0008](ADR-0008-multi-module-makefile-build-automation.md)—that must be resolved explicitly before Phase 1 introduces shared `libs/*`, `.github/workflows/`, and the first microservices.

We therefore formalize **ADR-0023** establishing a strict, unambiguous **Linux-binaries-only policy** across **Dev**, **Test**, and **Prod**.

---

## Decision

PrincessPink **exclusively builds, tests, publishes, and runs Linux binaries (`GOOS=linux`, `linux/amd64` and `linux/arm64`) across Development (`Dev`), Testing (`Test`), and Production (`Prod`)**.

**Binaries for Windows (`windows/*`, `.exe`) and macOS (`darwin/*`, Mach-O / `.dmg`) are neither published, nor tested, nor used** in any PrincessPink environment.

---

### 1. Environment-by-Environment Policy Matrix (`Dev`, `Test`, `Prod`)

| Environment | Binary & Target OS Policy | Supported Architectures & Artifact Format | Windows & macOS Binaries Policy | Developer / Operator Execution Requirement |
| :--- | :--- | :--- | :--- | :--- |
| **Development (`Dev`)** | **Linux binaries only (`GOOS=linux`, `CGO_ENABLED=0`).** Local compilation (`make build`, `make build-linux`), local runtime stacks (`make dev-up`, `make setup-local`, `compose.yaml`, `kind`/`k3d`), and local `migrate`/`bootstrap` subcommands compile and execute Linux ELF binaries exclusively. | `linux/amd64` and `linux/arm64` static ELF binaries (`bin/<service>`) and Linux OCI containers (`distroless/static`). | **Not built, not used, not supported.** Root `Makefile` pins `GOOS := linux` and rejects `GOOS=windows` / `GOOS=darwin`. Zero `*_windows.go` or `*_darwin.go` build code. | **Native Linux** is the primary development environment. Contributors using Windows or macOS workstations **must** run builds, services, and local stacks inside a **Linux execution environment** (Linux Dev Container / Docker Linux container, Linux VM, or Windows WSL2 running Linux). |
| **Testing (`Test`)** | **Linux binaries only (`GOOS=linux`).** All automated and local test suites—unit tests (`make test`), race-detector tests (`make test-race`), coverage (`make test-cover`), deterministic simulation cohorts (`make test-sim`), Testcontainers integration tests (`make test-integration`), benchmarks (`make bench`), static analysis (`make check`, `make qodana`), vulnerability scans (`make vuln`, `make docker-scan`), and Stage 8 `setup-verify`—compile and execute Linux binaries exclusively. | `linux/amd64` (primary CI runner `ubuntu-latest`) and `linux/arm64` (supported on ARM64 Linux hosts/containers). | **Never compiled or tested.** Zero `windows-latest` or `macos-latest` GitHub Actions runners; zero Windows or macOS test matrices; `Makefile` test/benchmark targets fail fast on non-Linux hosts (`require-linux-host`). | All CI jobs in `.github/workflows/` run strictly on **Linux runners (`ubuntu-latest`)**. Local test runs must execute inside Linux (native Linux, Linux Dev Container / Docker Linux container, Linux VM, or WSL2 Linux). |
| **Production (`Prod`, incl. Cloud `dev`, `staging`, `prod`)** | **Linux binaries only (`GOOS=linux`, `CGO_ENABLED=0`, `-trimpath`, `-s -w`).** Every deployed microservice, setup/migration Job (`ADR-0017`), `eco-orchestrator` (`ADR-0018`), and private `frontend-sysadmin`/`sysadmin-service`/`sysadmin-azcli-runner` workload (`ADR-0016`) runs exclusively as Linux binaries inside hardened non-root Linux containers on Linux AKS node pools. | Multi-arch Linux OCI container images (`linux/amd64,linux/arm64`) on `distroless/static` published to private Azure Container Registry (ACR). | **Never built, signed, published, or deployed.** Zero Windows (`.exe`, Windows Server containers) or macOS (`darwin/*`, `.dmg`, Homebrew binaries) artifacts are ever pushed to ACR, GitHub Releases, or package registries. | Deployed strictly to Linux-based **Azure Kubernetes Service (AKS)** node pools inside private per-namespace subnets (`ADR-0012`). Cloud setup/verification Jobs execute strictly inside Linux AKS pods or Linux operator/CI environments. |

---

### 2. Distinction Between Platform Binaries and End-User Web Browsers

This policy governs **PrincessPink executable binaries and server/developer runtime environments**—it does **not** restrict end-users' operating systems:

- **End-Users (Any OS via Web Browser):** Players, Game Masters, Biology Scientists, and System Administrators access PrincessPink strictly through standard web browsers over HTTPS and paired authenticated WebSockets (`wss://`) ([ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md), [ADR-0022](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md)). End-users on **Windows, macOS, Linux, iOS, or Android** enjoy the full platform in their browser with zero client-side binary installation.
- **Developers, Testers & Operators (Linux Binaries Only):** Anyone compiling, testing, packaging, or running PrincessPink microservices, shared libraries, CLI setup subcommands, or containers does so strictly with **Linux binaries** (`linux/amd64` or `linux/arm64`).

---

### 3. Explicit Prohibitions & Codebase Hygiene

To keep the repository clean, deterministic, and free of unmaintained cross-OS complexity:

1. **No Windows or macOS Build/Release Targets:**
   - Never add `GOOS=windows` or `GOOS=darwin` targets to `Makefile`, Dockerfiles, or scripts.
   - Never configure GoReleaser, GitHub Releases, or `.github/workflows/release-service.yml` to build, archive, sign, or upload `.exe`, `windows/*`, or `darwin/*` binaries.
   - Never add non-Linux platforms (such as `windows/amd64` or `darwin/arm64`) to `PLATFORMS` or `docker buildx build --platform`.
2. **No Windows or macOS CI Runners:**
   - Every workflow under `.github/workflows/` (`ci.yml`, `release-service.yml`, `security.yml`) must specify Linux runners only (e.g., `runs-on: ubuntu-latest`). Never add `windows-latest` or `macos-latest` matrix jobs ([ADR-0009](ADR-0009-github-actions-ci-cd.md)).
3. **No Non-Linux OS Compatibility Shims in Go Source Code:**
   - Do not add `*_windows.go`, `*_darwin.go`, `//go:build windows`, or `//go:build darwin` source files, Windows drive-letter path workarounds, or Windows service-manager wrappers.
   - Application and test code may rely cleanly on standard Linux/POSIX semantics: `SIGTERM`/`SIGINT` graceful shutdown signals (`ADR-0018`), POSIX file modes (`0600`/`0700` for secret files and `AZURE_CONFIG_DIR` per `ADR-0016`/`ADR-0017`), forward-slash canonical paths, and Linux SQLite WAL locking behavior (`modernc.org/sqlite`).
4. **Scoped Issue & Security Support:**
   - Bug reports ([`.github/ISSUE_TEMPLATE/bug_report.md`](../../.github/ISSUE_TEMPLATE/bug_report.md)) and security advisories ([`SECURITY.md`](../../SECURITY.md)) cover supported Linux environments (`linux/amd64`, `linux/arm64`—native Linux, Linux containers/Dev Containers, WSL2 Linux, or AKS Linux). Issues reproducing exclusively on native Windows or native macOS binaries are explicitly out of scope.

---

### 4. Automated Enforcement Gates

The Linux-binaries-only invariant is enforced mechanically across build automation, containers, CI/CD, and code review:

| Enforcement Layer | Mechanism | Rule Enforced |
| :--- | :--- | :--- |
| **Root [`Makefile`](../../Makefile) ([ADR-0008](ADR-0008-multi-module-makefile-build-automation.md))** | `GOOS := linux`, parse-time `ifneq ($(GOOS),linux)` & `PLATFORMS` guards, and `require-linux-host` prerequisite on test/benchmark targets. | Defaults all service builds to static Linux ELF (`GOOS=linux`, `CGO_ENABLED=0`); fails fast if a caller overrides `GOOS` to `windows`/`darwin` or supplies non-`linux/*` container platforms; blocks `make test*`/`make bench` on non-Linux hosts with actionable guidance. |
| **Service `Dockerfile`s** | Multi-stage Linux `golang:1.27-*` builder → `gcr.io/distroless/static-debian12:nonroot`. | Sets `CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH}` explicitly; never targets Windows base images or non-Linux OS targets. |
| **GitHub Actions CI/CD ([ADR-0009](ADR-0009-github-actions-ci-cd.md))** | `runs-on: ubuntu-latest`, `platforms: linux/amd64,linux/arm64`. | Executes every PR, simulation, integration, Qodana, `govulncheck`, CodeQL, and Trivy job strictly on Linux; publishes Linux OCI images to ACR only. |
| **Contributor & Agent Guidelines** | [`AGENTS.md`](../../AGENTS.md), [`CONTRIBUTING.md`](../../CONTRIBUTING.md), [`.github/PULL_REQUEST_TEMPLATE.md`](../../.github/PULL_REQUEST_TEMPLATE.md), [`docs/SETUP.md`](../SETUP.md). | Rejects PRs adding Windows/macOS runners, release artifacts, `GOOS` overrides, or non-Linux OS build-tag code during review. |

---

### 5. Governance for Any Future Exception

Publishing, testing, or supporting Windows or macOS binaries is **disallowed by default**. Any future proposal to introduce non-Linux binary targets (for example, a dedicated standalone desktop or CLI tool) must be submitted as a **superseding ADR** detailing CI runner budget, automated test coverage, code-signing/notarization supply-chain security, and ongoing maintainer ownership.

---

## Options Considered

| Option | Description | Evaluation |
| :--- | :--- | :--- |
| **1. Strict Linux-Binaries-Only Policy Across Dev, Test, and Prod (`linux/amd64`, `linux/arm64`)** | Standardize every build, test, container, CI runner, and release artifact exclusively on Linux binaries (`GOOS=linux`, `CGO_ENABLED=0`); Windows/macOS contributors use Linux Dev Containers, Linux VMs, or WSL2. | **Selected.** Guarantees 100% Dev/Test/Prod OS parity (signals, permissions, SQLite WAL, Testcontainers, race detector), keeps CI fast and inexpensive (`ubuntu-latest` only), eliminates unmaintained OS shims, and matches PrincessPink's Linux AKS and browser-first architecture. |
| **2. Linux-Only Prod, Best-Effort Native Windows/macOS Local Dev & Test** | Deploy Linux containers in Prod, while allowing `Makefile` to auto-detect host `GOOS` so contributors build and run native Windows/macOS binaries locally. | **Rejected.** Creates subtle "works on my Mac/Windows, breaks on Linux CI/AKS" bugs around POSIX signals, `0600` secret file permissions, case-insensitive filesystems, SQLite locking, and GNU `make`/Bash tooling, while inviting support burden for untested host binaries. |
| **3. Full Cross-Platform Binaries (Linux + Windows + macOS Builds, Tests & Releases)** | Run `ubuntu-latest`, `windows-latest`, and `macos-latest` CI matrices and publish `.exe` and macOS binaries alongside ACR containers. | **Rejected.** Multiplies CI runtime cost (macOS runners cost ~10× Linux runners), requires code-signing/notarization and cross-OS security support, and produces desktop/server binaries that PrincessPink neither deploys nor needs because users interact purely via web browsers (`ADR-0022`). |
| **4. Linux `amd64` Only (Excluding `linux/arm64`)** | Restrict builds and containers solely to `linux/amd64`. | **Rejected.** Supporting both `linux/amd64` and `linux/arm64` via pure-Go `CGO_ENABLED=0` static compilation and Docker Buildx is near-zero extra effort, enables cost-efficient ARM64 AKS node pools (Azure Cobalt/Ampere), and lets Apple Silicon (`arm64`) and ARM Linux contributors run native-speed `linux/arm64` containers/VMs without QEMU emulation. |

---

## Rationale & Alignment with PrincessPink Requirements

1. **Exact Dev / Test / Prod Parity (`Concept §6.3, §7.2 & §7.3`):**
   Every microservice runs in production as a static Linux ELF binary on AKS. Enforcing Linux binaries in Dev and Test eliminates OS-level discrepancies in `SIGTERM` graceful drain ([ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)), `0600` secret file handling ([ADR-0006](ADR-0006-shared-configuration-library.md), [ADR-0017](ADR-0017-system-setup-and-bootstrap-process.md)), canonical case-sensitive SQLite artifact paths (`egg_reserve_<uuid>.sqlite.enc`, `ejaculation_<uuid>.sqlite.enc` per [ADR-0007](ADR-0007-shared-uuid-utilities.md) & [ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)), and Testcontainers networking (`postgres:19-alpine` & NATS JetStream).
2. **Alignment with Pure-Go Static Containers ([ADR-0011](ADR-0011-go-as-sole-programming-language.md), [ADR-0008](ADR-0008-multi-module-makefile-build-automation.md)):**
   `CGO_ENABLED=0 GOOS=linux` static binaries targeting `distroless/static` (`linux/amd64`, `linux/arm64`) deliver `< 200 ms` startup times essential for Eco Modus scale-to-zero ([ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)) and minimize CVE surface area (`govulncheck` + Trivy).
3. **Browser-First End-User Experience ([ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md), [ADR-0022](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md)):**
   Because every user-facing feature—including real-time chat and live portals—is served as pure-Go HTML/HTMX/SVG and paired browser WebSockets, no Player, Game Master, Scientist, or System Admin ever needs a Windows or macOS PrincessPink binary.
4. **Lean, Fast, Predictable CI/CD ([ADR-0009](ADR-0009-github-actions-ci-cd.md)):**
   Running strictly on `ubuntu-latest` keeps pull-request feedback fast across 35+ microservices without spending open-source CI quotas on unused Windows/macOS matrices.

---

## Consequences

### Positive
- **Zero OS-Parity Surprises:** Binaries compiled and tested locally in Dev/Test match the exact Linux ELF target deployed to AKS in Prod.
- **Minimal CI & Maintenance Burden:** Single target operating system (`linux`) across `Makefile`, Dockerfiles, GitHub Actions, Qodana, `govulncheck`, and Trivy.
- **Smaller Attack & Support Surface:** Zero Windows/macOS release binaries to sign, scan, patch, or triage in `SECURITY.md` or GitHub Issues.
- **First-Class ARM64 & x86_64 Linux Support:** Including both `linux/amd64` and `linux/arm64` supports both x86_64 and ARM64 AKS clusters as well as fast native Linux containers/VMs on ARM64 developer hardware.

### Trade-offs & Operational Notes
- **Requirement for Windows & macOS Contributors:** Contributors whose primary workstation runs Windows or macOS cannot build or execute native Windows/macOS PrincessPink binaries; they must use a **Linux execution environment**—such as a Linux Dev Container (Docker), a Linux VM, or Windows **WSL2** (running a Linux distribution)—which executes standard Linux binaries (`linux/amd64` or `linux/arm64`) seamlessly.
- **No Native Desktop / Local CLI Downloads:** Operators and contributors who want to run `setup-verify` or service subcommands from a non-Linux laptop must run the published Linux container image (via Docker/Podman) or execute inside a Linux container/VM/Bastion host rather than downloading a Windows `.exe` or macOS binary.
- **Explicit Fail-Fast Diagnostics:** The `Makefile` fail-fast guards (`GOOS := linux`, `PLATFORMS` validation, and `require-linux-host`) intentionally error early with clear instructions pointing to this ADR rather than silently compiling unsupported host binaries.
