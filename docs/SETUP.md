# PrincessPink — System Setup & Bootstrap Guide

- **Status:** Authoritative Design & Operational Blueprint *(Phase 1 Complete & Signed Off [`26/26` board tasks + `#133`]; Phase 2 Waves `2A` & `2B` [`P2-01`–`P2-09`] Complete & Signed Off `2026-12-22`: `libs/*` at `v0.1.3`–`v0.2.5`, `tools/refdata v0.1.1`, `website-service v0.1.5`, `chat-world-registry v0.1.3`, `chat-service v0.1.4`, `character-registry v0.1.2`, `user-admin v0.2.0`, 4-schema/10-role/6-stream PG 19+ & NATS `compose.yaml` + `make setup-local`/`make setup-verify` live; Wave `2C` next up on `P2-10` [`#174`]; governs setup across Phases 1–5)*
- **Last Updated:** 2027-01-01
- **Architectural Specification:** [`ADR-0017: System Setup & Idempotent First-Run Bootstrap Process`](architecture/ADR-0017-system-setup-and-bootstrap-process.md)
- **Related References:** [`docs/Concept.md`](Concept.md), [`docs/ROADMAP.md`](ROADMAP.md), [`AGENTS.md`](../AGENTS.md), [`CONTRIBUTING.md`](../CONTRIBUTING.md), [`SECURITY.md`](../SECURITY.md), [`ADR-0001`](architecture/ADR-0001-minimum-postgresql-version.md), [`ADR-0002`](architecture/ADR-0002-world-chat-microservices-and-server-selection.md), [`ADR-0006`](architecture/ADR-0006-shared-configuration-library.md), [`ADR-0008`](architecture/ADR-0008-multi-module-makefile-build-automation.md), [`ADR-0010`](architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0012`](architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](architecture/ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0015`](architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0016`](architecture/ADR-0016-technical-system-administration.md), [`ADR-0018`](architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0022`](architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md), [`ADR-0023`](architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md), [`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`ADR-0025`](architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)

---

## Table of Contents

- [1. Overview & Non-Negotiable Setup Invariants](#1-overview--non-negotiable-setup-invariants)
- [2. Phased Setup Availability Matrix (Phases 0–5)](#2-phased-setup-availability-matrix-phases-05)
- [3. Quick Start: Local Linux Developer Setup](#3-quick-start-local-linux-developer-setup)
  - [3.1 Workspace Setup (Available Today)](#31-workspace-setup-available-today)
  - [3.2 Phase 1+ Local Linux Runtime Setup (`make dev-up` & `make setup-local`)](#32-phase-1-local-linux-runtime-setup-make-dev-up--make-setup-local)
  - [3.3 Local vs. Cloud Environment Policy Comparison](#33-local-vs-cloud-environment-policy-comparison)
- [4. End-to-End Cloud Setup Process on Microsoft Azure AKS (Stages 0–8)](#4-end-to-end-cloud-setup-process-on-microsoft-azure-aks-stages-08)
  - [Stage 0 — Prerequisites & Operator Access](#stage-0--prerequisites--operator-access)
  - [Stage 1 — Cloud Infrastructure, Private Subnets & TLS/PKI](#stage-1--cloud-infrastructure-private-subnets--tlspki)
  - [Stage 2 — Quantum-Safe Cryptographic Keys, Secrets Inventory & PostgreSQL 19+ Roles](#stage-2--quantum-safe-cryptographic-keys-secrets-inventory--postgresql-19-roles)
  - [Stage 3 — Per-Service Schema Migrations & NATS JetStream Streams](#stage-3--per-service-schema-migrations--nats-jetstream-streams)
  - [Stage 4 — Scientific Reference SQLite Datasets & Gamete Artifact Storage](#stage-4--scientific-reference-sqlite-datasets--gamete-artifact-storage)
  - [Stage 5 — Sealed One-Time `SYSTEM_ADMIN` Bootstrap (`user-admin`)](#stage-5--sealed-one-time-system_admin-bootstrap-user-admin)
  - [Stage 6 — Idempotent Domain Baseline Seeding](#stage-6--idempotent-domain-baseline-seeding)
  - [Stage 7 — Operator First-Login Ceremony, Legal Publishing & First `GAME_MASTER` Nomination](#stage-7--operator-first-login-ceremony-legal-publishing--first-game_master-nomination)
  - [Stage 8 — Automated Verification & Public Go-Live Gate](#stage-8--automated-verification--public-go-live-gate)
- [5. Idempotency, Recovery & Break-Glass Procedures](#5-idempotency-recovery--break-glass-procedures)
  - [5.1 Re-Running Setup Safely](#51-re-running-setup-safely)
  - [5.2 Zero-GM Continuity (`active_gm_count == 0`)](#52-zero-gm-continuity-active_gm_count--0)
  - [5.3 `SYSTEM_ADMIN` MFA Loss Break-Glass Recovery](#53-system_admin-mfa-loss-break-glass-recovery)
  - [5.4 Greenfield Setup vs. Disaster Recovery (PITR)](#54-greenfield-setup-vs-disaster-recovery-pitr)
- [6. Setup Security & Verification Checklist](#6-setup-security--verification-checklist)

---

## 1. Overview & Non-Negotiable Setup Invariants

PrincessPink's Setup process brings a fresh environment from zero state to a verified, security-hardened, biologically ready deployment using **nine deterministic, idempotent stages (Stages 0–8)** defined in [`ADR-0017`](architecture/ADR-0017-system-setup-and-bootstrap-process.md).

Every local and cloud installation strictly enforces six invariants:

1. **Zero Unauthenticated Public Setup Wizard ([`ADR-0013`](architecture/ADR-0013-static-website-service-and-public-results-presentation.md)):** Never expose `/setup`, `/install`, or any public admin-creation form. Only **six (6) webpages** are ever public without login: **Landing Page (`/`)**, **Imprint (`/imprint`)**, **Privacy Policy (`/privacy`)**, **Sign In (`/auth/sign-in`)**, **SignUp (`/auth/sign-up`)**, and **Password Reset (`/auth/password-reset`)**.
2. **Setup-Only Provisioning & Hard Single-Role Exclusivity for `SYSTEM_ADMIN` ([`ADR-0010`](architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md)):** The initial **`SYSTEM_ADMIN`** account is created strictly via internal sealed bootstrap (`user-admin bootstrap` → `user_admin.system_state`), cannot be registered via `/auth/sign-up` (which accepts strictly `PLAYER` or `SCIENTIST`), requires mandatory password rotation and MFA enrollment on first cloud login, and **can never hold `PLAYER`, `GAME_MASTER`, or `SCIENTIST`**.
3. **Service-Owned Pure-Go Linux Subcommands in Private Subnets ([`ADR-0011`](architecture/ADR-0011-go-as-sole-programming-language.md), [`ADR-0012`](architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0023`](architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)):** Each stateful Go microservice ships idempotent `migrate` and `bootstrap` subcommands in its own static **Linux-only** (`GOOS=linux`, `CGO_ENABLED=0`, `linux/amd64` / `linux/arm64`) `distroless/static` container image and executes them as short-lived Jobs strictly inside its own Kubernetes namespace and private VNet subnet (`snet-user-admin`, `snet-website`, `snet-chat`, `snet-character-sheet`, `snet-simulation`, `snet-statistics`, `snet-sysadmin`). Windows and macOS binaries are never built, tested, published, or used, and there is no cross-subnet "god-mode" setup pod.
4. **Quantum-Safe Transport, Disk/Column/Field Encryption & File-Mounted Secrets ([`ADR-0006`](architecture/ADR-0006-shared-configuration-library.md), [`ADR-0012`](architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`ADR-0026`](architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md)):** All cloud connections use **Post-Quantum Hybrid TLS 1.3 / mTLS** (`SecP384r1MLKEM1024`, `X25519MLKEM768`, `ML-DSA-65`/`87` PKI, `sslmode=verify-full` for PostgreSQL 19+). All disks/PVCs/NATS JetStream/Blob/PostgreSQL enforce **CMK Double Encryption at Rest**, and all 9 PostgreSQL schemas + 4 SQLite patterns enforce **column-/field-level AEAD encryption (`libs/crypto`)** using isolated per-context Root KEKs delivered strictly through `*_FILE` paths (**Azure Key Vault Premium** CSI in cloud; untracked `.local/secrets/` locally) wrapped in `config.Secret`.
5. **PostgreSQL 19+ Baseline Without `io_uring` or Removed `io_workers` ([`ADR-0001`](architecture/ADR-0001-minimum-postgresql-version.md)):** Setup fails fast if PostgreSQL is older than major version `19` (`server_version_num < 190000`), if native `uuidv7()` or `data_checksums` is unavailable, or if deprecated PG 18 `io_workers` or forbidden `io_uring` is configured on Azure Database for PostgreSQL Flexible Server (use PG 19 `io_method = worker` with `io_min_workers`/`io_max_workers`).
6. **Zero-Violence, Zero-Nudity Seed Compliance (`Concept §1.3`):** Every bootstrap placeholder page, starter World Chat Server, and optional `SYSTEM_SEED` founder profile complies strictly with PrincessPink's Content & Safety Policy.

---

## 2. Phased Setup Availability Matrix (Phases 0–5)

Because PrincessPink is developed incrementally across six milestones ([`docs/ROADMAP.md`](ROADMAP.md)), each phase activates its corresponding setup stages without requiring later-phase services to exist:

| Project Phase | Active Setup Stages & Deliverables |
| :--- | :--- |
| **Phase 0 *(Complete)*** | Architecture & design complete (`ADR-0017`, `docs/SETUP.md`, Phase 0 exit audit `#54` signed off). |
| **Phase 1 — Platform Foundation *(Complete — 26/26 Done · `#133` Signed Off 2026-12-13)*** | **Complete:** Hardened Linux-only `Makefile`, all six `libs/{uuid,config,logging,telemetry,proto,crypto}` at independent SemVer `v0.1.2`–`v0.1.4` (`#102`–`#107`, `#131`, `#132`, `#141`, `#148`), Linux-only `.github/workflows/{ci,release-service,security}.yml` (`GO_VERSION: '1.27.5'`, `GOWORK: off`) + Qodana (`#17`, `#117`), Dependabot (`go`, `docker`, `github-actions`), Quantum-Safe / PG 19+ Baseline (`P1-81` / `#128`, `ADR-0024`), `docs/templates/*` (`#16`), `docs/GO_UPGRADE_CHECKLIST.md` (`#75`), Local Linux `compose.yaml` + `deploy/local/` (`P1-09` / `#109`), and complete `services/user-admin v0.1.1` (23-table encrypted PG 19+ schema, Argon2id+AEAD auth, `ML-DSA-65` JWTs, `user_erasure_keys` crypto-shredding, `GdprService` + `user-admin gdpr-sweep` per [`ADR-0025`](architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md), 4-role RBAC, sealed `bootstrap` + `admin-recover-mfa`, Testcontainers integration suite, static Linux `distroless/static` image, and idempotent `make setup-local` / `make setup-verify` / `make setup-reset-local` per `#110`–`#116`, `#142`–`#143`). |
| **Phase 2 — Character Sheet, Chat, Static Website & Frontend MVP *(In Progress — `9/73` Done · Waves `2A`–`2B` Signed Off 2026-12-22 · Next: `P2-10` [`#174`])*** | **Waves `2A` & `2B` Complete (`P2-01`–`P2-09`):** `libs/proto v0.2.5`, 4-schema/10-role local PG 19+ & 6-stream/KV NATS Compose extension + signed `desire_reference_curves.sqlite` & `mammary_reference_curves.sqlite` (`tools/refdata v0.1.1` with peer-reviewed `dataset_metadata.scientific_sources` matching [`docs/BIOLOGY_SCIENTIST_GUIDE.md`](BIOLOGY_SCIENTIST_GUIDE.md)), `website-service v0.1.5` (`migrate`/`bootstrap` for `/`, `/imprint`, `/privacy`, `/pages/methodology`), `chat-world-registry v0.1.3` (`migrate`/`bootstrap` 10-table `chat.*` & 5 starter worlds), `chat-service v0.1.4` (`HKDF-SHA-384` AEAD & GDPR handlers), `character-registry v0.1.2` (30-table encrypted `character_registry.*` baseline -> 31-table `000002_character_simulated_segments.sql` & irreversible `post_death_gap_decision` in `P2-73` [`ADR-0027`](architecture/ADR-0027-fractioned-character-life-segments-and-standalone-timeline-semantics.md), biological windows, lazy DP/breast evaluator, `LineageService`, `CharacterTransferService`, GDPR detach), and `user-admin v0.2.0` (`CharacterOwnershipVerifier`, `UserDataExportCollector`, `STATS_CHANGE_REQUEST_{SUBMIT,REVIEW}`). **Remaining (`2C`–`2E`, `P2-10`–`P2-73`):** all 54 `attr-*` services (incl. `P2-72` `attr-wallet-balance`), `P2-73` fractioned timeline upgrade, `sheet-aggregator`, `portrait-renderer`, `frontend-*` UIs, and Stage 8 6-page allow-list & login-wall edge verification (`P2-71`). |
| **Phase 3 — Core Reproduction Simulation Pipeline & Love Pound Core Economy** | Adds Stage 4 read-only scientific reference SQLite **`ML-DSA-65` + `SHA-384`** manifest & `dataset_metadata.scientific_sources` verification (`genetics_reference.sqlite`, `reproduction_cycle_curves.sqlite`, `roleplay_modifier_curves.sqlite`, and **`economy_reference_curves.sqlite`** matching [`docs/BIOLOGY_SCIENTIST_GUIDE.md`](BIOLOGY_SCIENTIST_GUIDE.md) & [`ADR-0026`](architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md)), CMK + `ppenc-stream1`-encrypted `egg-reserves` & `ejaculation-cohorts` artifact storage initialization, `sim-clock migrate`, **`economy-service migrate` / `bootstrap`** (`economy.*` 9th schema, `ECONOMY_KEK_FILE`, `ECONOMY_EVENTS` stream, `economy.item_catalog` & `SYSTEM_TREASURY`), and opt-in `sim-character-generator bootstrap` (`SYSTEM_SEED` deterministic founder cohorts with starting Love Pounds). |
| **Phase 4 — Full Lifecycle, Gamification & Biology Statistics** | Adds `gamification-service migrate` (encrypted `gamification.*`) and `stats-ingestor migrate`/`bootstrap` (`stats.*` schema incl. `stats.research_change_requests`, `stats.research_change_citations`, and append-only `stats.research_change_status_history`, ≥384-bit `STATS_HMAC_PEPPER_FILE` for `HMAC-SHA-384`, `STATS_KEK_FILE`, `STATS_MIN_COHORT_K >= 10` fail-fast guard, durable NATS JetStream consumer registration, and `/science/guide` + `/science/change-requests*` activation). |
| **Phase 4.5 *(Extraordinary Phase — Pre-Flight)*** | Executed strictly after Phase 4 and before Phase 5 ([`docs/ROADMAP.md`](ROADMAP.md#phase-45-extraordinary-phase--azure--github-pre-flight-preparation) & [`docs/PHASE5_AZURE_GITHUB_CHECKLIST.md`](PHASE5_AZURE_GITHUB_CHECKLIST.md)): post-Phase-4 checklist freshness review, ordered `P4.5-*` Kanban/Scrum task board execution covering Stage 0 operator/domain/EU-SMTP/legal/human prerequisites, Azure subscription + billing alerts + **`swedencentral`** PG 19+ & Flexible Server sizing check + 12 Providers + vCPU quotas + 14-subnet CIDR/Key Vault Premium/Front Door plans, Shared Private Premium ACR + keyless GitHub OIDC identity, GitHub Secrets/Environments/Rulesets, and live OIDC + ACR smoke test. |
| **Phase 5 — Production Hardening on Azure AKS** | Delivers full Terraform/Bicep IaC + Helm/GitOps zero-to-production cloud setup automation in **`swedencentral`** across all 14 private subnets (`ADR-0012`), **Azure Key Vault Premium** (FIPS 140-3 Level 3 HSM-backed keys) CMK Double Encryption + PostgreSQL 19+ (`Standard_D4ds_v5` prod launch baseline + Built-in PgBouncer + Premium SSD v2; optional Confidential VMs where supported; `ADR-0024`), Private Technical System Administration (`snet-sysadmin`, `sysadmin-service migrate`, `id-princesspink-sysadmin-<env>` per [`ADR-0016`](architecture/ADR-0016-technical-system-administration.md)), Eco Modus scale-to-zero compatibility ([`ADR-0018`](architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)), `STATS_KEK_FILE` rotation & `ML-DSA-65` dataset/`scientific_sources` verification for `/science/guide` & `/science/change-requests*`, SysAdmin Guide (`#38`), and `docs/runbooks/` key-rotation/break-glass/PITR/scientific-change-release runbooks. |

---

## 3. Quick Start: Local Linux Developer Setup

PrincessPink strictly enforces a **Linux-binaries-only policy across Development (`Dev`), Testing (`Test`), and Production (`Prod`)** ([`ADR-0023`](architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md), [`ADR-0008`](architecture/ADR-0008-multi-module-makefile-build-automation.md)). **Windows and macOS binaries are neither published, nor tested, nor used.** Contributors on Windows or macOS workstations must run builds, tests, and local stacks inside a **Linux execution environment** (native Linux, a Linux Dev Container / Docker Linux container, a Linux VM, or Windows **WSL2** running Linux; see [`CONTRIBUTING.md`](../CONTRIBUTING.md)).

### 3.1 Workspace Setup (Available Today)

Use these exact commands today to prepare a local Linux contributor workstation:

1. **Install Required Prerequisites:**
   - **Linux Execution Environment (`linux/amd64` or `linux/arm64`)** — Native Linux, Linux Dev Container / Docker Linux container, Linux VM, or Windows WSL2 running Linux ([`ADR-0023`](architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
   - **Go 1.27.5+** (every standalone `go.mod` enforces `go 1.27.5` and CI enforces `GO_VERSION: '1.27.5'` with `GOWORK=off`; `go.work` is gitignored and optional for local development via `make work-use`)
   - **Git**
   - **GNU `make` & Bash**
   - *(Optional for Phase 1+ containers, integration tests, and extended analysis)* **Docker Engine + Docker Compose** (preferably on LUKS2 / encrypted Linux filesystem), **PostgreSQL 19+** (`postgres:19-alpine` via Docker recommended), **JetBrains Qodana CLI** (`qodana`, installed via `make tools-qodana` — do not use `go install github.com/JetBrains/qodana-cli@latest`), and **Trivy** (`trivy`).
2. **Clone the Repository & Verify Tooling:**

   ```bash
   git clone https://github.com/ladrost/princesspink.git
   cd princesspink

   # Inspect all available Makefile targets
   make help

   # Install core Go developer tools (goimports, govulncheck, golangci-lint v2, gosec, buf)
   make tools

   # Optional: install pinned Linux Qodana CLI (SHA-256 verified)
   make tools-qodana
   ```

   Ensure `$(go env GOPATH)/bin` is on your `PATH` (`Makefile` also appends `$(go env GOBIN)` / `$(go env GOPATH)/bin` and `~/.local/bin` automatically for `make` targets).
3. **Run Baseline Quality Gates:**

   ```bash
   # Full CI quality gate (fmt-check, goimports-check, vet, lint, gosec, test-gate, vuln)
   make check

   # Render Go package docs and executable examples
   make doc

   # Optional: Run JetBrains Qodana static analysis
   # (requires `make tools-qodana` and QODANA_TOKEN in env or gitignored .local/secrets/qodana-token [chmod 600])
   make qodana
   ```

   *(All six shared platform modules under `libs/`—`config`, `crypto`, `logging`, `proto`, `telemetry`, and `uuid`—are validated independently by `GOWORK=off make check`, `make doc`, `make proto-lint`, and `make proto-gen-check`, scoped optionally via `MODULE=libs/<name>`. Run `make work-use` if you want an optional local gitignored `go.work` for cross-module IDE navigation.)*

### 3.2 Phase 1+ Local Linux Runtime Setup (`make dev-up` & `make setup-local`)

Root [`compose.yaml`](../compose.yaml), [`deploy/local/`](../deploy/local/README.md), `services/user-admin` (`v0.2.0`, including EU GDPR `GdprService` & `gdpr-sweep` per [`ADR-0025`](architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md) and Phase 2 cross-service wiring), `make dev-up` / `make dev-down`, and `make setup-local` / `make setup-verify` / `make setup-reset-local` are **live and verified** (`P1-09`, `P1-16`, & `P2-02` [`#166`], bringing up `postgres:19-alpine` with all 4 Phase 1–2 isolated schemas `user_admin`, `website`, `chat`, `character_registry` and 10 login roles, AES-256 disk-encrypted NATS JetStream + all 6 streams and `ECO_STATE` KV, optional `observability` profile, idempotent `.local/secrets/` synthetic secrets & 9 per-context KEKs, `tools/refdata` signed biological SQLite curves, and hardened `user-admin` runtime). Contributors spin up the complete local Phase 1–2 backing stack (and upcoming `compose.yaml` service profiles in `P2-71`) in four idempotent commands:

```bash
# 1. Start local PostgreSQL 19+, disk-encrypted NATS JetStream, and available microservices
make dev-up

# 2. Generate untracked synthetic dev secrets & per-context KEKs (.local/secrets/, mode 0600),
#    initialize per-service PG 19+ schemas/roles, run <svc> migrate & <svc> bootstrap
make setup-local

# 3. Verify health probes, PG 19+, active encryption_keys, sealed user_admin.system_state,
#    6-page allow-list & login wall
make setup-verify

# 4. Run layered tests (unit, race, deterministic simulation, Testcontainers integration)
make check
make test-sim
make test-integration
```

**Local Secret & Data Hygiene Rules:**
- `make setup-local` stores synthetic local-only keys and bootstrap credentials strictly under `.local/secrets/` (gitignored in root [`.gitignore`](../.gitignore), permissions `0600`). **Never commit `.local/` or `.env` files to Git.**
- To verify fresh-install idempotency locally, run `make setup-local` twice consecutively—the second run must exit `0` with zero duplicate records and zero credential changes.
- To wipe local Compose volumes and test a clean first-run bootstrap from scratch, run `make setup-reset-local` (strictly guarded to `ENVIRONMENT=local`).
- To stop containers while keeping local data volumes, run `make dev-down`.

### 3.3 Local vs. Cloud Environment Policy Comparison

| Setting / Security Control | Local Linux (`ENVIRONMENT=local`) | Cloud Dev (`ENVIRONMENT=dev`) | Cloud Staging & Prod (`staging` / `prod`) |
| :--- | :--- | :--- | :--- |
| **Target Binaries & OS ([`ADR-0023`](architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))** | **Linux binaries only** (`GOOS=linux`, `CGO_ENABLED=0`, `linux/amd64` or `linux/arm64`; zero Windows/macOS binaries built, tested, or used) | **Linux binaries only** (`linux/amd64`, `linux/arm64` `distroless/static` on Linux AKS; zero Windows/macOS binaries) | **Linux binaries only** (`linux/amd64`, `linux/arm64` `distroless/static` on Linux AKS; zero Windows/macOS binaries published or used) |
| **PostgreSQL 19+ TLS & Encryption** | Optional local TLS + active `libs/crypto` column/field AEAD (`.local/secrets/` KEKs) | Mandatory `sslmode=verify-full` (TLS 1.3) + **Azure Key Vault Premium** CMK Double Encryption + column/field AEAD | Mandatory `sslmode=verify-full` (TLS 1.3) + Entra ID + **Azure Key Vault Premium** FIPS 140-3 L3 HSM-backed CMK Double Encryption + Built-in PgBouncer + column/field AEAD |
| **gRPC / NATS / OTLP Transport** | Local loopback/bridge + JetStream AES-256 disk encryption | Mandatory **PQ Hybrid TLS 1.3 / mTLS** (`TLS_PQ_REQUIRED=true` fail-fast) + JetStream disk encryption | Mandatory **PQ Hybrid TLS 1.3 / mTLS** (`TLS_PQ_REQUIRED=true` fail-fast) + `ML-DSA-65`/`87` PKI + JetStream disk encryption |
| **Secret & KEK Delivery** | Untracked `.local/secrets/*` via `*_FILE` | **Azure Key Vault Premium** + Secrets Store CSI (`*_FILE`) | **Azure Key Vault Premium** (FIPS 140-3 L3 HSM keys, soft-delete `>= 90d` + purge protection) + Secrets Store CSI (`*_FILE`) |
| **`BOOTSTRAP_FORCE_PASSWORD_ROTATION`** | Optional (`false` allowed for dev convenience) | **Mandatory (`true`)** | **Mandatory (`true`)** |
| **`REQUIRE_ADMIN_MFA`** | Optional (`false` allowed; `true` testable) | **Mandatory (`true`)** | **Mandatory (`true`)** |
| **`REQUIRE_GM_MFA` / `REQUIRE_SCIENTIST_MFA`** | `false` default | Configurable (recommended `true`) | **Mandatory (`true`)** |
| **`REQUIRE_EMAIL_VERIFICATION`** | `false` default | Configurable | **Mandatory (`true`)** |
| **Legal Page Placeholder Cutover Gate** | Warning only | Warning only | **Blocking in Stage 8 `setup-verify`** (`imprint` & `privacy` must be customized) |
| **`SYSTEM_SEED` Starter Founders** | Enabled (small deterministic dev cohort) | Enabled (deterministic test cohort) | **Opt-in** via explicit operator manifest |
| **`STATS_MIN_COHORT_K`** | Configurable (default `10`, testable lower in unit tests) | `>= 10` recommended | **Fail-fast `>= 10` enforced** |

---

## 4. End-to-End Cloud Setup Process on Microsoft Azure AKS (Stages 0–8)

All cloud deployments (`dev`, `staging`, `prod`) follow **Stages 0–8** strictly in order. Public internet access through Azure Front Door remains held in a pre-launch / maintenance state until **Stage 8** passes completely.

### Stage 0 — Prerequisites & Operator Access

Before provisioning or bootstrapping a cloud environment, confirm:

1. **Private Operator Access:** Operators connect to the Private AKS API server and Key Vault strictly via **Azure Bastion**, private VPN, or an approved GitHub Actions OIDC runner inside the private VNet—never via a public Kubernetes API endpoint ([`ADR-0012`](architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)).
2. **Required Tooling (Linux Only — [`ADR-0023`](architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)):** Terraform or Bicep CLI, `kubectl`, `helm`, Azure CLI (for Entra ID/OIDC auth), `git`, and Go 1.27+ on a Linux operator host, Linux container, or Linux Bastion/CI runner (if running `make setup-verify` from source; no Windows or macOS PrincessPink binaries are published or used).
3. **Environment Inputs Ready:** Target DNS domain, TLS edge certificate configuration, non-overlapping VNet CIDR allocation for all 14 subnets (including private `snet-sysadmin`), legal operator details for **Imprint (`/imprint`)** and **Privacy Policy (`/privacy`)**, and designated initial `SYSTEM_ADMIN` email plus first trusted community member for initial `GAME_MASTER` nomination.

### Stage 1 — Cloud Infrastructure, Private Subnets & TLS/PKI

Deploy declarative Infrastructure-as-Code (Terraform / Bicep, Phase 5) to provision the zero-trust network topology defined in [`ADR-0012`](architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md):

1. **Azure Virtual Network & 14 Isolated Subnets (1:1 Namespace-to-Subnet Mapping):**
   - Edge: `snet-ingress` (`ingress` namespace)
   - Private workload subnets (zero public IPs): `snet-frontend` (`frontend`), `snet-website` (`website`), `snet-user-admin` (`user-admin`), `snet-chat` (`chat`), `snet-character-sheet` (`character-sheet`), `snet-simulation` (`simulation`), `snet-statistics` (`statistics`), `snet-messaging` (`messaging`), `snet-observability` (`observability`), `snet-sysadmin` (`sysadmin` — strictly private operator VPN/ExpressRoute/Bastion access via Private Internal Load Balancer, zero inbound from public edge per [`ADR-0016`](architecture/ADR-0016-technical-system-administration.md)), `snet-aks-system` (`kube-system`)
   - Private data & PaaS subnets: `snet-postgresql` (delegated private subnet for **Azure Database for PostgreSQL 19+ Flexible Server** in target region **`swedencentral`** — right-sized per [`docs/PHASE5_AZURE_GITHUB_CHECKLIST.md` §6.3](PHASE5_AZURE_GITHUB_CHECKLIST.md#63-azure-database-for-postgresql-19-flexible-server-instance-sizing--benchmarks), public access disabled, Double Encryption at Rest with **Azure Key Vault Premium** FIPS 140-3 Level 3 HSM-backed CMK, Built-in PgBouncer, optional Confidential VMs where supported) and `snet-private-endpoints` (Private Endpoints for **Azure Key Vault Premium**, ACR [CMK], Azure Blob Storage [Double Encryption + CMK], AMPLS, and optional Azure Service Bus).
2. **Private AKS Cluster & Placement Enforcement:**
   - Provision dedicated Azure CNI node pools mapped 1:1 to each workload subnet with namespace taints (`princesspink.io/namespace=<ns>:NoSchedule`), **Encryption at Host**, and **CMK Disk Encryption Sets** for all OS, Ephemeral, and Managed Disks ([`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)).
   - Apply per-subnet **Azure Network Security Groups (NSGs)**, Kubernetes admission controls (Kyverno / OPA Gatekeeper / `PodNodeSelector`), and default-deny Kubernetes / Cilium `NetworkPolicy` per namespace—explicitly blocking `snet-frontend` → `snet-postgresql` and `snet-statistics` → `snet-simulation` / `snet-character-sheet` / `snet-chat`.
3. **In-Cluster Post-Quantum PKI, CSI Secrets & Ingress Hold:**
   - Install `cert-manager` (or Cilium/service-mesh SPIFFE CA) issuing automated short-lived **Post-Quantum Hybrid TLS 1.3 / mTLS** certificates (`ML-DSA-65`/`ML-DSA-87` internal PKI, `SecP384r1MLKEM1024` / `X25519MLKEM768`) for all gRPC, ingress-to-frontend, NATS JetStream, and observability links.
   - Install the **Azure Key Vault Secrets Store CSI Driver** with AKS Workload Identity per namespace.
   - Configure **Azure Front Door** (header buffer `>= 16 KiB` for `ML-DSA-65` JWTs) in pre-launch hold (operator-only IP allow-list or `503` maintenance response) until Stage 8 verification succeeds.

### Stage 2 — Quantum-Safe Cryptographic Keys, Secrets Inventory & PostgreSQL 19+ Roles

#### 2A. Required Cryptographic Material & Secrets (Azure Key Vault Premium → `*_FILE`)

Provision all secrets, HSM-backed CMKs (`RSA-HSM`), and isolated per-bounded-context Root KEKs into **Azure Key Vault Premium** (`--sku premium`, FIPS 140-3 Level 3 HSM-backed keys, Azure RBAC, Private Endpoint only, soft-delete `>= 90 days`, purge protection enabled, `az keyvault key backup` / BYOK for CMKs + offline encrypted escrow backups of application-level `ML-KEM-1024` Root KEKs, and least-privilege RBAC scoped per namespace Managed Identity so no service can ever read another service's KEKs or secrets per [`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)):

| Secret / Key | Key Vault Scope (Namespace) | `libs/config` Variable (`*_FILE`) | Lifecycle & Rotation Notes |
| :--- | :--- | :--- | :--- |
| **Quantum-Safe `ML-DSA-65` (+ Transitional `Ed25519`) JWT Signing Keypair** | `user-admin` | `JWT_SIGNING_KEY_FILE` | Go 1.27 native FIPS 204 `ML-DSA-65` private key (+ optional transitional `Ed25519`) + `kid`; rotate with `>= 2x` access-JWT TTL JWKS overlap ([`ADR-0010`](architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)). |
| **Per-Schema Isolated Root KEKs (9 PostgreSQL Contexts)** | Strictly 1 per owning namespace (`user-admin`, `website`, `chat`, `character-sheet` [split `character-registry`, `economy`, & `gamification`], `simulation`, `statistics`, `sysadmin`) | `<SCHEMA>_KEK_FILE` (e.g., `USER_ADMIN_KEK_FILE`, `CHAT_KEK_FILE`, `CHARACTER_REGISTRY_KEK_FILE`, `ECONOMY_KEK_FILE`, `SYSADMIN_KEK_FILE`) | Hybrid `hpke.MLKEM1024P384()` / Key Vault Premium HSM Root KEK wrapping each schema's `<schema>.encryption_keys` DEK ring (covering Tier 1–3 columns, JSONB `_ppenc` fields, MFA secrets, and outbox payloads); zero sharing across namespaces ([`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`ADR-0026`](architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md)). |
| **SQLite Gamete Artifact Root KEK** | `simulation` & `character-registry` | `SQLITE_GAMETES_KEK_FILE` | Hybrid `hpke.MLKEM1024P384()` Root KEK wrapping unique per-female `egg_reserve_<uuid>` and per-event `ejaculation_<uuid>` 256-bit SQLite DEKs (`artifact_dek_wrapped`) for `sqlitevfs` + `ppenc-stream1`. |
| **NATS JetStream Disk Encryption Key** | `messaging` (`snet-messaging`) | `NATS_JETSTREAM_KEY_FILE` | 256-bit key for NATS JetStream native AES-256 stream file encryption at rest on CMK-encrypted disks. |
| **Ephemeral Initial `SYSTEM_ADMIN` Email** | `user-admin` *(bootstrap Job only)* | `BOOTSTRAP_ADMIN_EMAIL_FILE` | Mounted strictly on the Stage 5 bootstrap Job (never on runtime serving pods). |
| **Ephemeral Initial `SYSTEM_ADMIN` Password** | `user-admin` *(bootstrap Job only)* | `BOOTSTRAP_ADMIN_PASSWORD_FILE` | CSPRNG ≥ 20-char one-time temporary password; **must be purged from Key Vault immediately after Stage 7**. |
| **`stats.*` De-Identification HMAC Pepper** | `statistics` (`stats-ingestor`) | `STATS_HMAC_PEPPER_FILE` | **≥ 384-bit (48-byte)** CSPRNG secret for quantum-resistant non-reversible `HMAC-SHA-384` subject deduplication hashes; isolated from gameplay services ([`ADR-0015`](architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)). |
| **Per-Service DB Credentials / Entra Identity** | Each stateful namespace | `DB_PASSWORD_FILE` (or Entra ID token) | Distinct `<schema>_migrator` (Jobs only) and `<schema>_app` (runtime pods only) identities. |
| **NATS JetStream TLS & Auth Credentials** | `messaging` + client namespaces | `NATS_CREDS_FILE`, `NATS_TLS_*_FILE` | Per-namespace subject-scoped NATS credentials over PQ Hybrid TLS 1.3 / mTLS. |
| **SMTP / Email Verification Credentials** | `user-admin` | `SMTP_PASSWORD_FILE` | Used for `REQUIRE_EMAIL_VERIFICATION` & Password Reset tokens in `staging`/`prod`. |
| **Dedicated Technical SysAdmin Azure Identity** | `sysadmin` (`snet-sysadmin`, Phase 5) | AKS Workload Identity `id-princesspink-sysadmin-<env>` (or optional `SYSADMIN_AZURE_CLIENT_CERT_FILE`) | Strictly RG-scoped (`PrincessPink Technical SysAdmin Operator` custom Azure RBAC role per [`ADR-0016`](architecture/ADR-0016-technical-system-administration.md)); zero access to Key Vault secret/KEK values or Blob gamete data. |

#### 2B. PostgreSQL 19+ Pre-Flight, Schemas & Least-Privilege Role Matrix

Execute an idempotent PostgreSQL bootstrap step over TLS 1.3 (`sslmode=verify-full`) that:

1. **Verifies Baseline Requirements ([`ADR-0001`](architecture/ADR-0001-minimum-postgresql-version.md), [`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)):**
   - Confirms `current_setting('server_version_num')::int >= 190000` (PostgreSQL 19+).
   - Confirms `SELECT uuidv7()` succeeds natively without extensions and `data_checksums = on`.
   - Confirms `ssl = on`, `io_method = 'worker'` (auto-scaling `io_min_workers`/`io_max_workers`; zero `io_uring` and zero removed PG 18 `io_workers`), and Double CMK Encryption at Rest enabled in cloud.
2. **Creates Isolated Per-Domain Schemas & Dual Roles (Migrator vs. Runtime App):**

| PostgreSQL Schema | Migrator Role (DDL Jobs Only) | Runtime App Role (DML Pods Only) | Mandatory Hardening Grants |
| :--- | :--- | :--- | :--- |
| **`user_admin.*`** | `user_admin_migrator` | `user_admin_app` | `REVOKE UPDATE, DELETE` on `user_admin.audit_logs`; `REVOKE DELETE` on `user_admin.system_state`, `user_admin.user_bans`, `user_admin.encryption_keys` (+ immutability trigger on bootstrap seal columns). |
| **`website.*`** | `website_migrator` | `website_service_app` | Trigger/grant preventing `UPDATE`/`DELETE` on published `website.page_revisions`; `CHECK` locking `access_scope = 'PUBLIC'` strictly to `landing`, `imprint`, `privacy`; `REVOKE DELETE` on `website.encryption_keys`. |
| **`chat.*`** | `chat_migrator` | `chat_app` | Scoped strictly to `chat.*`; `REVOKE DELETE` on `chat.encryption_keys`; zero privileges on `user_admin.*` or `character_registry.*`. |
| **`character_registry.*`** | `character_registry_migrator` | `character_registry_app` | `REVOKE UPDATE, DELETE` on `character_registry.character_attribute_history` & immutable tables; `REVOKE DELETE` on `character_registry.encryption_keys`. |
| **`economy.*`** *(Phase 3)* | `economy_migrator` | `economy_app` | `REVOKE UPDATE, DELETE` on `economy.ledger_transactions`, `economy.ledger_postings` (+ deferred zero-sum posting trigger); `REVOKE DELETE` on `economy.wallet_accounts`, `economy.child_support_obligations`, `economy.encryption_keys`; zero privileges on any non-`economy.*` schema ([`ADR-0026`](architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md)). |
| **`sim_clock.*`** | `sim_clock_migrator` | `sim_clock_app` | Scoped strictly to `sim_clock.*`; `REVOKE DELETE` on `sim_clock.encryption_keys`. |
| **`gamification.*`** | `gamification_migrator` | `gamification_app` | Scoped strictly to `gamification.*`; `REVOKE DELETE` on `gamification.encryption_keys`; zero write access to `character_registry.*`. |
| **`stats.*`** | `stats_migrator` | `stats_app` | `REVOKE UPDATE, DELETE` on `stats.export_audits`, `stats.research_change_citations`, `stats.research_change_status_history`; `REVOKE DELETE` on `stats.research_change_requests` (+ terminal-state trigger) & `stats.encryption_keys`; **strictly ZERO privileges on any non-`stats.*` schema** ([`ADR-0015`](architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)). |
| **`sysadmin.*`** | `sysadmin_migrator` | `sysadmin_app` | `REVOKE DELETE` on `sysadmin.action_executions` & `sysadmin.encryption_keys` (+ terminal-state immutability trigger); **strictly ZERO privileges on any gameplay, chat, or PII schema** ([`ADR-0016`](architecture/ADR-0016-technical-system-administration.md)). |

*(Notice that `frontend` pods in `snet-frontend` receive **zero** PostgreSQL roles and zero network route to `snet-postgresql`.)*

### Stage 3 — Per-Service Schema Migrations & NATS JetStream Streams

1. **Per-Namespace Schema Migration Jobs:** Run each implemented stateful microservice's pure-Go `<service> migrate` Job inside its own namespace using its `<schema>_migrator` role:
   - Phase 1: `user-admin migrate` (`user-admin` / `snet-user-admin`)
   - Phase 2: `website-service migrate` (`website` / `snet-website`), `chat-world-registry migrate` & `chat-service migrate` (`chat` / `snet-chat`), `character-registry migrate` (`character-sheet` / `snet-character-sheet`)
   - Phase 3: `sim-clock migrate` (`simulation` / `snet-simulation`), `economy-service migrate` (`character-sheet` / `snet-character-sheet`, [`ADR-0026`](architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md))
   - Phase 4: `gamification-service migrate` (`character-sheet` / `snet-character-sheet`), `stats-ingestor migrate` (`statistics` / `snet-statistics`)
   - Phase 5: `sysadmin-service migrate` (`sysadmin` / `snet-sysadmin`, [`ADR-0016`](architecture/ADR-0016-technical-system-administration.md))
2. **NATS JetStream Stream Provisioning (`snet-messaging`):** Run the declarative JetStream initialization Job over TLS 1.3 / mTLS (`R=3` in `staging`/`prod`, `R=1` in `local`) to create or update:

| JetStream Stream | Subjects | Primary Producers / Consumers |
| :--- | :--- | :--- |
| **`USERS_GOVERNANCE`** | `user.>`, `group.>`, `eco.>`, `system.bootstrap.>` | `user-admin` → `frontend-gateway`, `frontend-chat`, `eco-orchestrator`, `sim-clock`, `character-registry`, `stats-ingestor` |
| **`WEBSITE_EVENTS`** | `website.>` | `website-service` → `frontend-website` (cache/ETag invalidation) |
| **`CHAT_WORLD`** | `chat.world.*` | `chat-service`, `chat-world-registry` → `chat-service`, `website-service` |
| **`CHAT_GROUP`** | `chat.group.*` | `chat-service` |
| **`CHAT_DM`** | `chat.dm.*` | `chat-service` |
| **`SIMULATION_LIFECYCLE`** | `sim.>`, `character.>`, `roleplay.>`, `gamification.>` | `sim-*`, `character-registry`, `gamification-service` → `sheet-aggregator`, `economy-service`, `stats-ingestor` (durable consumer), `website-service` |
| **`ECONOMY_EVENTS`** *(Phase 3)* | `economy.>` | `economy-service` → `sheet-aggregator`, `frontend-sheets`, `frontend-gm` *(strictly isolated from `stats-ingestor`; [`ADR-0026`](architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md))* |
| **`STATISTICS_EVENTS`** | `stats.>` | `stats-ingestor`, `stats-aggregator` |
| **`SYSADMIN_EVENTS`** | `sysadmin.>` | `sysadmin-service` → `observability`, `frontend-sysadmin` ([`ADR-0016`](architecture/ADR-0016-technical-system-administration.md)) |

### Stage 4 — Scientific Reference SQLite Datasets & Gamete Artifact Storage

*(Active from Phase 3 onward)*

1. **Read-Only Scientific Reference SQLite Verification (`ML-DSA-65` + `SHA-384`):**
   - Every simulation, economy, and curve-backed attribute container (`sim-dna`, `sim-egg-reserve`, `sim-menarche`, `sim-menstruation`, `sim-ejaculation`, `sim-sperm-race`, `sim-gamete-surface`, `sim-conception`, `sim-prenatal-loss`, `sim-birth-date`, `sim-gestation`, `sim-health`, `sim-mortality`, `sim-lifecycle`, `sim-roleplay`, `sim-character-generator`, `economy-service`, `attr-desire-points`, `attr-breast-size`) verifies the **SHA-384 checksum**, **FIPS 204 `ML-DSA-65` digital signature**, and semantic dataset version of its bundled/mounted `.sqlite` reference database (including `desire_reference_curves.sqlite` per [`ADR-0020`](architecture/ADR-0020-character-desire-points-and-biological-recovery.md), `mammary_reference_curves.sqlite` per [`ADR-0021`](architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md), and Phase 3 `economy_reference_curves.sqlite` per [`ADR-0026`](architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md)) against a signed manifest before opening it with `mode=ro&immutable=1` ([`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)).
   - Any checksum or `ML-DSA-65` signature mismatch fails pod startup immediately (never falling back to hardcoded constants).
2. **Private Encrypted Gamete Artifact Containers (Azure Blob Storage / Local Volumes):**
   - **`egg-reserves`** (`egg_reserve_<character_uuid>.sqlite.enc`): Created with **Double Infrastructure Encryption + Azure Key Vault Premium HSM-backed CMK**, `secureTransferRequired = true` (HTTPS TLS 1.3 via Private Endpoint), Soft Delete enabled, Cool/Archive lifecycle tiering after inactivity, client-side chunked AEAD (`ppenc-stream1`) + pure-Go `libs/crypto/sqlitevfs` page encryption, and **explicitly ZERO automatic deletion rule**—because already-simulated females may reappear in future Groups and must hydrate unfertilized oocytes on demand (`Concept §2.8.3 & §5.2`, `ADR-0024`).
   - **`ejaculation-cohorts`** (`ejaculation_<event_uuid>.sqlite.enc`): Created with **Double Infrastructure Encryption + Azure Key Vault Premium HSM-backed CMK**, `secureTransferRequired = true`, client-side `ppenc-stream1` AEAD, and a configurable post-evaluation TTL cleanup lifecycle policy paired with instant DEK crypto-shredding.

### Stage 5 — Sealed One-Time `SYSTEM_ADMIN` Bootstrap (`user-admin`)

Execute the one-time `user-admin bootstrap` Kubernetes Job inside the **`user-admin` namespace (`snet-user-admin`)**:

1. Mounts `BOOTSTRAP_ADMIN_EMAIL_FILE` and `BOOTSTRAP_ADMIN_PASSWORD_FILE` strictly on the short-lived Job pod via Key Vault CSI (never on serving `user-admin` `Deployment` pods).
2. Runs a `SERIALIZABLE` transaction checking singleton `user_admin.system_state (id = 1)`:
   - **If empty:** Hashes the temporary password with `Argon2id` (≥ 64 MiB, `t >= 3`, `p >= 2`), inserts the initial `SYSTEM_ADMIN` user (`role = 'SYSTEM_ADMIN'`, `status = 'ACTIVE'`, `must_change_password = true`), inserts `user_admin.system_state (id = 1, bootstrap_completed_at, initial_system_admin_id, bootstrap_service_version, environment)`, records `SYSTEM_ADMIN_BOOTSTRAPPED` in `user_admin.audit_logs`, and writes `system.bootstrap.completed` to `user_admin.outbox_events`.
   - **If already populated (`id = 1` exists):** Logs `SYSTEM_ADMIN_BOOTSTRAP_ALREADY_SEALED` and exits `0` without modifying any user or credential.
3. Deploy and verify `user-admin` serving `Deployment` pods (`/healthz` and `/readyz` green over internal mTLS).

### Stage 6 — Idempotent Domain Baseline Seeding

Run each implemented domain service's `bootstrap` Job inside its own namespace/private subnet:

1. **Protected Public Static Pages (`website-service bootstrap` in `snet-website`, Phase 2+):**
   - Idempotently seeds `landing` (`/`), `imprint` (`/imprint`), and `privacy` (`/privacy`) (`is_system_page = true`, `access_scope = 'PUBLIC'`, `showcase_config = '{}'`, `ON CONFLICT (slug, locale) DO NOTHING`).
   - Revision `1` contains safe, zero-violence/zero-nudity placeholder copy compiled through `goldmark` + `bluemonday` and marked `requires_operator_review = true`.
   - Never overwrites revisions authored by a `SYSTEM_ADMIN`.
2. **Default World Chat Servers (`chat-world-registry bootstrap` in `snet-chat`, Phase 2+):**
   - Idempotently seeds starter logical World Chat Servers (`chat.world_servers` + corresponding `GLOBAL` `chat.channels`, `ON CONFLICT (slug) DO NOTHING`) from the deployment's versioned realm manifest—for example:
     - `global-en-general-1` (`GENERAL`, `en`, `GLOBAL`)
     - `global-en-roleplay-1` (`ROLEPLAY`, `en`, `GLOBAL`)
     - `global-en-science-1` (`SCIENCE`, `en`, `GLOBAL`)
     - `global-en-newcomer-1` (`NEWCOMER`, `en`, `GLOBAL`)
     - `eu-de-general-1` (`GENERAL`, `de`, `EU`)
3. **Love Pound Economy Catalog & System Treasury Accounts (`economy-service bootstrap` in `snet-character-sheet`, Phase 3+, [`ADR-0026`](architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md)):**
   - Verifies `ML-DSA-65` + `SHA-384` signatures on `economy_reference_curves.sqlite` and active `economy.encryption_keys` from `ECONOMY_KEK_FILE`.
   - Idempotently seeds `economy.item_catalog` (condoms, contraception pills, Viagra, emergency contraception, `REALISTIC_FOG` diagnostic kits, and clinical care items) and global `SYSTEM_TREASURY` counterparty accounts (`FOUNDER_MINT`, `INCOME_MINT`, `PHARMACY_SHOP_SINK`, `CLINICAL_CARE_SINK`, `CHILD_UPKEEP_SINK`, `BOUNTY_MINT`), and pre-registers durable JetStream consumers on `USERS_GOVERNANCE` and `SIMULATION_LIFECYCLE`.
4. **Optional `SYSTEM_SEED` Starter Founders (`sim-character-generator bootstrap` in `snet-simulation`, Phase 3+):**
   - Opt-in in `staging`/`prod` (enabled with a small deterministic cohort in `local`/`dev`).
   - Reads a versioned seed manifest specifying `seed_manifest_key`, explicit `bootstrap_seed`, `reference_sim_date`, cohort size, and age/sex bands; checks `character_registry.character_generation_records` for `seed_manifest_key` before generating unowned (`owner_user_id = NULL`, `origin_group_id = NULL`, `creation_source = SYSTEM_SEED`) generation-`0` founders with full diploid DNA, ABO/RhD blood types, age-consistent Egg-Reserve SQLite DBs, conditional mortality, and age-calibrated founder starting Love Pound endowments (`economy-service`).
5. **Biology Statistics Read-Model Readiness (`stats-ingestor bootstrap` in `snet-statistics`, Phase 4+):**
   - Verifies `STATS_HMAC_PEPPER_FILE` presence (**≥ 384 bits** for `HMAC-SHA-384`) and consistency with `stats.bootstrap_metadata` plus active `stats.encryption_keys` from `STATS_KEK_FILE` (including `stats.research_change_*` tables for `/science/change-requests*`).
   - Verifies `STATS_MIN_COHORT_K >= 10` in `staging`/`prod`.
   - Registers durable NATS JetStream consumers on `SIMULATION_LIFECYCLE` (`DeliverAll` / explicit ack) so historical simulation events are ingested cleanly with zero loss even when `stats-*` starts later or wakes from `0` replicas under Eco Modus ([`ADR-0018`](architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)).

### Stage 7 — Operator First-Login Ceremony, Legal Publishing & First `GAME_MASTER` Nomination

Deploy `frontend-gateway` and available `frontend-*` services behind the pre-launch operator allow-list (still closed to the public internet in `staging`/`prod`) and complete these four mandatory operator steps:

1. **Initial `SYSTEM_ADMIN` Sign-In, Password Rotation & Mandatory MFA Enrollment:**
   - Sign in at `/auth/sign-in` using the bootstrapped `SYSTEM_ADMIN` email and temporary password.
   - `user-admin` places the session in restricted **`BOOTSTRAP_ONBOARDING_ONLY`** mode (blocking `/admin/website/*` and `/admin/users/*` until onboarding finishes).
   - Set a permanent, high-entropy password (`ChangePassword`).
   - Enroll **TOTP (RFC 6238)** or **WebAuthn/Passkey** MFA (`EnrollTOTP` + `ConfirmTOTP` or `RegisterWebAuthnCredential`) and store the generated single-use `mfa_recovery_codes` in an offline break-glass vault.
   - **Immediately purge/destroy the temporary `BOOTSTRAP_ADMIN_PASSWORD` secret version in Azure Key Vault** (and remove the bootstrap Job manifest/CSI binding).
2. **Customize & Publish Legal Pages (`/admin/website/*` — EU GDPR Art. 13/14 Readiness, [`ADR-0025`](architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)):**
   - In `/admin/website`, replace the bootstrap placeholder revisions for **Imprint (`/imprint`)**, **Privacy Policy (`/privacy`)**, and **Landing Page (`/`)** with your deployment's legally required operator/Data Controller & DPO contact disclosures, Art. 6 lawful bases, retention periods (`GDPR_*`), strictly-necessary cookies list, EU/EEA Azure region & SMTP sub-processor disclosures, Art. 15–21 data-subject rights instructions, supervisory-authority complaint notice, and editorial welcome content.
   - Preview and publish revision `2` for each page (confirming the placeholder warning banner clears and `website.page.published` updates live `ETag`s and `content_sha384` pinned by `user_admin.user_consents`).
3. **Register the First Trusted Community Member as `PLAYER`:**
   - Have the designated initial community Game Master register publicly at `/auth/sign-up` selecting **`PLAYER`** (the only gameplay sign-up role; complete email verification and MFA enrollment in `staging`/`prod`).
4. **Nominate the First `GAME_MASTER` (`/admin/users/*`):**
   - As the MFA-verified `SYSTEM_ADMIN`, open `/admin/users/*` and invoke **`NominateInitialGameMaster`** targeting that active `PLAYER` with an explicit audit rationale.
   - `user-admin` locks `user_admin.system_state`, verifies `active_gm_count == 0`, promotes the Player atomically to `GAME_MASTER` (`RETURNING OLD, NEW`), records `initial_gm_nominated_at` & `initial_gm_user_id`, and immediately closes the zero-GM bootstrap window.
   - From this point onward, all additional Game Masters are promoted exclusively via peer `GM_PROMOTION_REQUEST` → `ApproveGmPromotionRequest` approved by an existing active `GAME_MASTER` ([`ADR-0010`](architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md)).

### Stage 8 — Automated Verification & Public Go-Live Gate

Run the non-destructive Stage 8 verification suite (`make setup-verify` or the `setup-verify` verification Job against the private ingress endpoint) and confirm **every check passes green** before releasing Azure Front Door to public traffic:

1. **Service Health & Versioning:** All deployed services return `200 OK` on internal `/healthz` and `/readyz` and report expected SemVer `VERSION`.
2. **PostgreSQL 19+, Encryption at Rest & Schema Guards:** `server_version_num >= 190000`, `data_checksums = on`, `io_method <> 'io_uring'` (and no removed `io_workers`), `sslmode=verify-full` active, active `ACTIVE` DEK rows in `<schema>.encryption_keys`, zero plaintext in Tier 1–2 encrypted columns (`email_enc`, `password_hash_enc`, `audit_logs.*_enc`), `user_admin.system_state (id = 1)` sealed (`initial_system_admin_id` & `initial_gm_user_id` populated), `website.pages` `PUBLIC` `CHECK` lock intact, and `stats_app` receives `permission denied` if probed against `user_admin.*` / `character_registry.*`.
3. **Strict 6-Page Public Allow-List (`#77`):**
   - Unauthenticated `GET` returns `200 OK` on **strictly**: `/`, `/imprint`, `/privacy`, `/auth/sign-in`, `/auth/sign-up`, `/auth/password-reset`.
   - Unauthenticated `GET` returns `303`/`302` redirect to `/auth/sign-in` (HTML) or `401 Unauthorized` (API/HTMX/WebSocket) on `/pages/test`, `/portal/worlds`, `/portal/statistics`, `/portal/almanacs`, `/portal/codex`, `/portal/status`, `/science`, `/sheets`, `/account/privacy`, `/account/gm-promotion`, `/gm`, `/gm/promotions`, `/chat`, `/portraits/test`, `/admin/website`, `/admin/users`, `/admin/users/gdpr`, `/setup`, `/install`, and `/metrics`—and public Azure Front Door / `frontend-gateway` unconditionally returns `404 Not Found` on `/admin/system` and `/admin/system/*` ([`ADR-0016`](architecture/ADR-0016-technical-system-administration.md)).
   - `/auth/*` and all authenticated endpoints emit `Cache-Control: private, no-store` and `Vary: Cookie, Authorization`; `/`, `/imprint`, and `/privacy` emit strict CSP (zero `unsafe-inline` scripts) and contain zero live microservice widgets.
4. **Sealed Setup & Role-Governance Security (`#81`, `#82`):**
   - `POST /auth/sign-up` attempting `GAME_MASTER` or `SYSTEM_ADMIN` fails with `400`/`403` and logs `REGISTRATION_PRIVILEGE_REJECTED`.
   - Direct internal gRPC call to `RoleGovernanceService.BootstrapSystemAdmin` fails with `codes.FailedPrecondition` and logs `BOOTSTRAP_REPLAY_REJECTED`.
   - `NominateInitialGameMaster` fails with `codes.FailedPrecondition` once `active_gm_count >= 1`.
   - In `staging`/`prod`: `imprint` and `privacy` are no longer on placeholder revision `1`, `BOOTSTRAP_ADMIN_PASSWORD` is absent from Key Vault, and the initial `SYSTEM_ADMIN` has `mfa_enabled == true` and `must_change_password == false`.
5. **Cloud Network, Quantum-Safe Encryption & WebSocket Compliance (`ADR-0012`, `ADR-0022`, `ADR-0024`):** Zero public IPs on AKS backend node pools/subnets; zero plaintext internal endpoints (including zero plaintext `ws://` internal data-transfer WebSockets); **Post-Quantum Hybrid TLS 1.3** (`SecP384r1MLKEM1024` / `X25519MLKEM768`) & `ML-DSA-65` JWKS active; **Azure Key Vault Premium** HSM-backed CMK Double Encryption verified on PostgreSQL 19+, AKS disks, NATS JetStream, and Blob Storage; `/metrics` unreachable from public ingress; unauthenticated `Upgrade: websocket` requests rejected with `401` (zero public WebSockets on the 6 public pages), every user-facing WebSocket paired with its authenticated `frontend-*` UI route, and zero internal data-transfer WebSockets exposed on `snet-ingress` or public Azure Front Door.

Once Stage 8 passes with zero failures, remove the Azure Front Door pre-launch hold to open PrincessPink to users!

---

## 5. Idempotency, Recovery & Break-Glass Procedures

### 5.1 Re-Running Setup Safely

All technical setup stages (Stages 1–6) are safe to re-run at any time:
- `<service> migrate` skips already-applied migrations recorded in `<schema>.schema_migrations`.
- `user-admin bootstrap` exits `0` without modifying credentials once `user_admin.system_state (id = 1)` exists.
- `website-service bootstrap` and `chat-world-registry bootstrap` use `ON CONFLICT ... DO NOTHING` so operator edits and realm settings are never overwritten.
- `sim-character-generator bootstrap` skips any `seed_manifest_key` already recorded in `character_registry.character_generation_records`.
- `stats-ingestor bootstrap` validates key-fingerprint parity and idempotently reconciles durable JetStream consumers.

### 5.2 Zero-GM Continuity (`active_gm_count == 0`)

If the initial `GAME_MASTER` (or the sole remaining active `GAME_MASTER`) is later revoked (`RevokeGameMasterRole`) or banned (`BanUser`), managed Groups safely pause into `PAUSED_NO_GM`. Because `NominateInitialGameMaster` enforces a live transactional check (`active_gm_count == 0`) under the `user_admin.system_state` lock, the MFA-verified `SYSTEM_ADMIN` can nominate another active `PLAYER` as `GAME_MASTER` and then reassign or archive any `PAUSED_NO_GM` Groups via `/admin/users/*` without ever assuming GM gameplay powers.

### 5.3 `SYSTEM_ADMIN` MFA Loss Break-Glass Recovery

1. **Primary Recovery:** Sign in using one of the offline single-use `mfa_recovery_codes` stored during Stage 7, immediately enroll a replacement TOTP/WebAuthn device, and regenerate recovery codes.
2. **Total MFA + Recovery-Code Loss (Two-Person Break-Glass):** Never unlock `BootstrapSystemAdmin` or expose an HTTP recovery backdoor. With documented two-person operator approval and private AKS cluster RBAC, run a one-shot Job inside `snet-user-admin`:

   ```text
   user-admin admin-recover-mfa --admin-uuid=<system_admin_uuid> --reason="<incident-ticket-id>"
   ```

   This command sets `mfa_enabled = false` and `must_change_password = true`, revokes all active sessions (`user.session.revoked`), forces the administrator back through the `BOOTSTRAP_ONBOARDING_ONLY` first-login rotation + MFA enrollment flow, and records an immutable `SYSTEM_ADMIN_BREAK_GLASS_MFA_RESET` audit event in `user_admin.audit_logs`.

### 5.4 Greenfield Setup vs. Disaster Recovery (PITR)

This guide covers **greenfield first-run setup** of a new PrincessPink environment. Restoring an existing production deployment from PostgreSQL 19+ Point-in-Time Recovery (PITR) backups, **Azure Key Vault Premium** CMK backups & offline encrypted Root KEK escrow backups, and encrypted Azure Blob Storage `egg-reserves` archives follows the dedicated Phase 5 operational runbooks under [`docs/runbooks/`](runbooks/).

---

## 6. Setup Security & Verification Checklist

Use this sign-off checklist before opening any `staging` or `prod` environment:

- [ ] **Zero Public Setup Routes:** Confirmed `/setup`, `/install`, and `/bootstrap` return login redirect / `404` / `401` and only the **6 public webpages** (`/`, `/imprint`, `/privacy`, `/auth/sign-in`, `/auth/sign-up`, `/auth/password-reset`) load unauthenticated.
- [ ] **Private Subnets & Quantum-Safe Encryption Verified (`ADR-0012`, `ADR-0024`):** All backend namespaces run in dedicated 1:1 private VNet subnets with zero public IPs; **Post-Quantum Hybrid TLS 1.3 / mTLS** active across ingress-to-frontend, gRPC, NATS JetStream, PostgreSQL 19+ (`sslmode=verify-full`), OTLP, and Private Endpoints; CMK Double Encryption at Rest verified on PostgreSQL 19+, AKS disks, NATS JetStream, and Blob Storage; isolated per-schema Root KEKs mounted strictly in owning namespaces.
- [ ] **PostgreSQL 19+ & Least-Privilege Roles (`ADR-0001`, `ADR-0015`, `ADR-0024`):** Confirmed PG `>= 19` (`>= 190000`), `data_checksums = on`, native `uuidv7()`, `io_method = worker` (`io_min_workers`/`io_max_workers`, zero `io_uring`/removed `io_workers`), active `<schema>.encryption_keys`, separate `<schema>_migrator` vs. `<schema>_app` roles, `REVOKE UPDATE, DELETE` on immutable tables, and zero non-`stats.*` privileges on `stats_app`.
- [ ] **Sealed `SYSTEM_ADMIN` Onboarding Complete (`#81`, `#82`):** `user_admin.system_state (id = 1)` sealed; `SYSTEM_ADMIN` rotated temporary password, enrolled TOTP/WebAuthn MFA, and stored recovery codes offline; `BOOTSTRAP_ADMIN_PASSWORD` purged from Azure Key Vault; replay of `BootstrapSystemAdmin` rejected (`FailedPrecondition`).
- [ ] **Legal Pages & EU GDPR Readiness Verified (`ADR-0013`, `ADR-0025`):** Real operator **Imprint** (`/imprint`), **Privacy Policy** (`/privacy` covering Art. 13/14 controller/DPO, lawful bases, retention schedule, strictly-necessary cookies, EU/EEA Azure residency targeting **`swedencentral`** [fallback `germanywestcentral`/`westeurope`]), and **Landing Page** (`/`) published (`revision >= 2`); `user_admin.{user_erasure_keys,user_consents,gdpr_requests}` triggers & `REVOKE` grants active; `user-admin gdpr-sweep --dry-run` passes cleanly.
- [ ] **Initial `GAME_MASTER` Nominated (`#81`):** First active `PLAYER` promoted via `NominateInitialGameMaster` (`active_gm_count >= 1`), closing the initial nomination window so future GM promotions require peer GM approval.
- [ ] **Scientific & Storage Readiness (Phase 3–4+):** Reference SQLite `ML-DSA-65` + `SHA-384` manifests verified; `egg-reserves` container confirmed encrypted (`ppenc-stream1` + CMK) and free of auto-delete rules; ≥384-bit `STATS_HMAC_PEPPER_FILE` mounted and `STATS_MIN_COHORT_K >= 10` enforced.
- [ ] **Stage 8 `setup-verify` Green:** All automated health, quantum-safe encryption, caching (`Cache-Control: private, no-store`), and RBAC assertions passed with zero errors.
