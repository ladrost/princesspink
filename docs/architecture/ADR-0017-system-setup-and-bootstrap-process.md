# ADR-0017: System Setup & Idempotent First-Run Bootstrap Process

- **Status:** Accepted
- **Date:** 2026-12-01
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/SETUP.md`](../SETUP.md), [`docs/Concept.md`](../Concept.md), [`docs/ROADMAP.md`](../ROADMAP.md), [`README.md`](../../README.md), [`AGENTS.md`](../../AGENTS.md), [`SECURITY.md`](../../SECURITY.md), [`CONTRIBUTING.md`](../../CONTRIBUTING.md), [`Makefile`](../../Makefile), [`ADR-0001`](ADR-0001-minimum-postgresql-version.md), [`ADR-0002`](ADR-0002-world-chat-microservices-and-server-selection.md), [`ADR-0003`](ADR-0003-shared-logging-library.md), [`ADR-0004`](ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0006`](ADR-0006-shared-configuration-library.md), [`ADR-0007`](ADR-0007-shared-uuid-utilities.md), [`ADR-0008`](ADR-0008-multi-module-makefile-build-automation.md), [`ADR-0009`](ADR-0009-github-actions-ci-cd.md), [`ADR-0010`](ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0011`](ADR-0011-go-as-sole-programming-language.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0014`](ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0015`](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0016`](ADR-0016-technical-system-administration.md), [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0022`](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md), [`ADR-0023`](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)

---

## Context

Launching a brand-new **PrincessPink** installation—whether on a contributor's **local Linux development/test machine** (`local`) or across **Microsoft Azure Kubernetes Service (AKS)** cloud environments (`dev`, `staging`, `prod`)—requires coordinating 30+ independently versioned Go microservices across isolated private subnets, PostgreSQL 19+ schemas, NATS JetStream streams, read-only scientific SQLite reference datasets, encrypted durable gamete storage, quantum-safe cryptographic keys, and governance state.

Five hard architectural constraints from accepted PrincessPink ADRs rule out ad-hoc manual setup scripts and conventional web-based first-run installers:

1. **Strict 6-Page Public Webpage Allow-List (`#77`, [ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)):** Only **Landing Page (`/`)**, **Imprint (`/imprint`)**, **Privacy Policy (`/privacy`)**, **Sign In (`/auth/sign-in`)**, **SignUp (`/auth/sign-up`)**, and **Password Reset (`/auth/password-reset`)** may be accessible without authentication. PrincessPink must **never** expose an unauthenticated browser setup wizard (such as `/setup` or `/install`), which would violate the 6-page allow-list and introduce first-mover administrative takeover risk.
2. **Setup-Only Provisioning & Hard Single-Role Exclusivity for `SYSTEM_ADMIN` (`#81`, [ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md)):** Public `/auth/sign-up` accepts strictly `PLAYER` or `SCIENTIST`. The initial **`SYSTEM_ADMIN`** account must be provisioned **exclusively during initial system setup** via sealed internal bootstrap, locked irreversibly in singleton `user_admin.system_state` once completed, protected by mandatory cloud MFA (`REQUIRE_ADMIN_MFA=true`), barred from holding any other role, and used to nominate the **first `GAME_MASTER`** at system start strictly when `active_gm_count == 0`.
3. **1:1 Namespace-to-Private-Subnet Isolation & End-to-End Quantum-Safe Cloud Encryption ([ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)):** All backend services and PostgreSQL 19+ reside in private / non-public VNet subnets (`snet-user-admin`, `snet-website`, `snet-chat`, `snet-character-sheet`, `snet-simulation`, `snet-statistics`, `snet-messaging`, `snet-observability`, `snet-postgresql`) with least-privilege per-schema database credentials, isolated per-schema Root KEKs, and zero plaintext cloud hops. A single "god-mode" setup container holding PostgreSQL superuser credentials and cross-subnet network reach would undermine `ADR-0012` defense in depth.
4. **Go as the Sole Programming Language & Strict Linux-Binaries-Only Runtime ([ADR-0011](ADR-0011-go-as-sole-programming-language.md), [ADR-0008](ADR-0008-multi-module-makefile-build-automation.md), [ADR-0023](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)):** All service migrations, bootstrap logic, seed validation, and verification tooling must be pure-Go **Linux binaries only** (`GOOS=linux`, `CGO_ENABLED=0`, `distroless/static` Linux containers) across Dev, Test, and Prod—never building, testing, publishing, or using Windows or macOS binaries, and without introducing Python/Node.js setup scripts or shell-heavy container images.
5. **Deterministic Scientific & Statistical Initialization ([ADR-0001](ADR-0001-minimum-postgresql-version.md), [ADR-0002](ADR-0002-world-chat-microservices-and-server-selection.md), [ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)):** Fresh installations must safely initialize protected public static pages (`landing`, `imprint`, `privacy`), default World Chat Servers (`chat.world_servers`), `ML-DSA-65` + `SHA-384`-verified scientific reference SQLite databases, Double-CMK + `ppenc-stream1`-encrypted Egg-Reserve/Ejaculation artifact storage, optional seeded founder cohorts (`SYSTEM_SEED`), and `stats.*` de-identification keys (`STATS_HMAC_PEPPER_FILE` ≥ 384 bits, `STATS_MIN_COHORT_K >= 10`)—idempotently and incrementally across Phases 1–5.

We therefore define an authoritative, end-to-end **System Setup & Idempotent First-Run Bootstrap Architecture** governing both local Linux development/testing and production Azure AKS deployments, paired with the operational walkthrough in [`docs/SETUP.md`](../SETUP.md).

---

## Decision

PrincessPink implements a **staged, idempotent, zero-public-wizard Setup & Bootstrap Process (Stages 0–8)** built on **service-owned pure-Go `migrate` and `bootstrap` subcommands** executed strictly inside each microservice's own Kubernetes namespace and private subnet (or local Linux Docker Compose stack), coordinated with an **irreversible singleton `SYSTEM_ADMIN` setup lock** (`user_admin.system_state`), a **mandatory first-login MFA + password-rotation ceremony**, and an **automated Stage 8 verification gate** prior to opening public traffic.

### 1. Core Architectural Principles

1. **Zero Public Setup Surface (Preserving the 6-Page Public Allow-List):** No HTTP route for system initialization (`/setup`, `/install`, `/bootstrap`, or public admin creation) ever exists on `frontend-gateway`, `frontend-website`, or public ingress. The closed 6-page public allow-list ([ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)) is active from the very first packet `frontend-gateway` serves.
2. **Service-Owned, Namespace-Scoped Pure-Go Setup Subcommands (Zero God-Mode Pod):** Rather than deploying a single privileged cross-subnet setup container, every stateful microservice binary (`services/<name>/`) embeds idempotent pure-Go subcommands built into the same `CGO_ENABLED=0` `distroless/static` image:
   - **`<service> migrate`** — Runs forward-only, versioned SQL migrations strictly against that service's own PostgreSQL 19+ schema (or validates `ML-DSA-65`-signed read-only SQLite reference datasets), recording applied versions in `<schema>.schema_migrations` and initializing `<schema>.encryption_keys`.
   - **`<service> bootstrap`** — Executes that service's idempotent first-run baseline initialization (e.g., sealed `SYSTEM_ADMIN` creation in `user-admin`, protected system static pages in `website-service`, default World Chat Servers in `chat-world-registry`, optional `SYSTEM_SEED` cohort in `sim-character-generator`, or `stats.*` key/consumer verification in `stats-ingestor`).
   - On AKS, each subcommand runs as a short-lived Kubernetes `Job` (Helm `pre-install`/`post-install` or GitOps `PreSync`/`PostSync` hook) scheduled **exclusively** onto that service's own namespace node pool and private subnet (`snet-user-admin`, `snet-website`, `snet-chat`, `snet-character-sheet`, `snet-simulation`, `snet-statistics`), using **only** that service's least-privilege DB credentials and Key Vault CSI secret files (`*_FILE`).
3. **Strict Idempotency & Safe Re-Execution:** Every setup stage and subcommand must be safe to re-run repeatedly (after network transients, CI retries, or GitOps reconciliations) with zero duplicate rows, zero overwritten editorial content, zero credential resets, and deterministic exit codes (`0` when already cleanly initialized; non-zero on integrity/security violation).
4. **Fail-Fast Security & Encryption Guardrails ([ADR-0006](ADR-0006-shared-configuration-library.md), [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)):** Every setup Job uses `libs/config` (`*_FILE` secret/KEK indirection, `config.Secret` redaction) and fails fast in all cloud environments (`dev`, `staging`, `prod`) if PostgreSQL `sslmode != verify-full`, PostgreSQL major version `< 19`, `io_uring` or removed PG 18 `io_workers` is configured on Azure Flexible Server, NATS/gRPC/OTLP PQ Hybrid TLS 1.3/mTLS (`TLS_PQ_REQUIRED=true`) is disabled, required KEK files are missing, `REQUIRE_ADMIN_MFA != true`, or `STATS_MIN_COHORT_K < 10` (`staging`/`prod`).
5. **Zero-Violence, Zero-Nudity Seed Compliance:** All bootstrap fixtures—default Landing/Imprint/Privacy placeholders, starter World Chat Server names/descriptions, and optional `SYSTEM_SEED` founder names/profiles—must strictly obey PrincessPink's non-negotiable Content & Safety Policy.

---

### 2. Nine-Stage Setup Pipeline (Stages 0–8)

Every PrincessPink installation—local Linux or Azure AKS—progresses through the exact same dependency-ordered stages, scoped incrementally to the services implemented in the current roadmap phase:

```mermaid
flowchart TB
    S0["Stage 0: Prerequisites & Tooling Validation\nGo 1.27.5+, Linux/WSL2, make, Docker / Azure CLI + IaC"] --> S1["Stage 1: Infrastructure, Private Subnets & PQ TLS/PKI\nLocal Compose bridge OR AKS 1:1 Private Subnets + PG 19+ CMK + Key Vault Premium + NATS"]
    S1 --> S2["Stage 2: Quantum-Safe Keys, Secrets & Least-Privilege PG 19+ Roles\nML-DSA-65 JWT, per-schema KEKs, HMAC-SHA-384 pepper, ephemeral admin secret, migrator vs *_app roles"]
    S2 --> S3["Stage 3: Per-Service Schema Migrations & Encrypted NATS JetStream Streams\nService-owned pure-Go migrate Jobs + declarative disk-encrypted JetStream streams"]
    S3 --> S4["Stage 4: Reference SQLite Datasets & Encrypted Gamete Storage Init\nML-DSA-65/SHA-384 verified SQLite refs + CMK/ppenc-stream1 egg-reserves & ejaculation-cohorts"]
    S4 --> S5["Stage 5: Sealed One-Time SYSTEM_ADMIN Bootstrap\nuser-admin bootstrap Job -> insert SYSTEM_ADMIN + irreversibly seal user_admin.system_state"]
    S5 --> S6["Stage 6: Idempotent Domain Baseline Seeding\nwebsite-service pages, chat-world-registry realms, optional SYSTEM_SEED, stats-ingestor check"]
    S6 --> S7["Stage 7: Operator First-Login Ceremony & Initial GM Nomination\nRotate admin password + enroll MFA -> purge bootstrap secret -> publish legal pages -> NominateInitialGameMaster"]
    S7 --> S8["Stage 8: Automated Verification & Go-Live Gate\nsetup-verify: healthz/readyz, 6-page allow-list, login wall, sealed lock, TLS/mTLS -> open edge"]
```

| Stage | Primary Owner(s) | Local Linux (`ENVIRONMENT=local`) | Cloud Azure AKS (`dev` / `staging` / `prod`) | Idempotency Mechanism |
| :--- | :--- | :--- | :--- | :--- |
| **Stage 0: Prerequisites** | Developer / Operator | Linux environment (native Linux, Linux Dev Container/VM, or WSL2 Linux — **Linux binaries only per [ADR-0023](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)**), Go 1.27.5+ (`go 1.27.5`), GNU `make`, Bash, Docker + Compose, `make tools` | Private Linux operator bastion/VPN or Linux CI runner, Terraform/Bicep, `kubectl`, `helm`, Entra ID / OIDC auth | Tool & version pre-flight checks |
| **Stage 1: Infrastructure & PKI** | IaC / Compose | `compose.yaml` (`make dev-up`) launching `postgres:19-alpine`, disk-encrypted NATS JetStream, optional dev CA, and local services | Terraform/Bicep deploying private AKS (CMK Disk Encryption Sets), 14 isolated private subnets (`ADR-0012`, incl. `snet-sysadmin` per [ADR-0016](ADR-0016-technical-system-administration.md)), NSGs, Kyverno placement, `NetworkPolicy`, PG 19+ (`snet-postgresql`, **Azure Key Vault Premium** FIPS 140-3 L3 HSM-backed CMK Double Encryption), **Azure Key Vault Premium**, ACR, Blob, AMPLS, `cert-manager`/PQ mTLS, Azure Front Door (pre-launch hold) | Declarative IaC / Compose state |
| **Stage 2: Secrets & DB Roles** | Azure Key Vault Premium / Compose Init | `make setup-local` generates untracked `.local/secrets/*` (`0600`, incl. per-schema KEKs) + per-schema PostgreSQL 19+ roles | **Azure Key Vault Premium** secret/KEK versions & FIPS 140-3 L3 `RSA-HSM` CMKs + Secrets Store CSI bindings + Entra ID / `SCRAM-SHA-256` per-schema `<svc>_migrator` & `<svc>_app` roles (`REVOKE UPDATE, DELETE` on append-only tables; `REVOKE DELETE` on `encryption_keys`) | Create-if-missing secret versions & idempotent SQL `DO` role/schema blocks |
| **Stage 3: Migrations & NATS** | Stateful Services | `<svc> migrate` + declarative JetStream stream init in Compose | Per-namespace `<svc> migrate` Kubernetes Jobs (using `<svc>_migrator`) + declarative disk-encrypted JetStream stream config Job in `snet-messaging` | `<schema>.schema_migrations` ledger & NATS `CreateOrUpdateStream` |
| **Stage 4: Reference SQLite & Storage** | Simulation Services | Local mounted read-only `.sqlite` refs verified by `ML-DSA-65` + `SHA-384` manifest + local Docker volumes for encrypted gamete SQLite artifacts | Immutable `.sqlite` refs baked/mounted `mode=ro&immutable=1` + private CMK + `ppenc-stream1` Azure Blob containers `egg-reserves` (archive-retained, zero auto-delete) & `ejaculation-cohorts` (TTL cleanup + crypto-shredding) | `ML-DSA-65` signature + `SHA-384` manifest verification & idempotent container creation |
| **Stage 5: Sealed `SYSTEM_ADMIN` Bootstrap** | `user-admin` (`snet-user-admin`) | `user-admin bootstrap` reads `.local/secrets/bootstrap_admin_*` via `libs/config` | `user-admin bootstrap` Job in `snet-user-admin` reading Key Vault CSI `BOOTSTRAP_ADMIN_*_FILE` secrets | Singleton `user_admin.system_state (id = 1)` lock + `REVOKE DELETE` |
| **Stage 6: Domain Baseline Seeding** | `website-service`, `chat-world-registry`, `sim-character-generator`, `stats-ingestor` | Idempotent local seeds (3 public static pages, starter World Chat Servers, optional small `SYSTEM_SEED` dev cohort, `stats.*` check) | Per-namespace `<svc> bootstrap` Jobs seeding protected system pages, starter World Chat Servers, opt-in `SYSTEM_SEED` manifest, and `stats-ingestor` HMAC/k-anonymity check | Natural unique keys (`ON CONFLICT DO NOTHING`, `seed_manifest_key`) |
| **Stage 7: First-Login Ceremony & Initial GM** | `SYSTEM_ADMIN` + First `PLAYER` | Optional password rotation / MFA test (`REQUIRE_ADMIN_MFA=false` allowed in `local`), test legal page publish, nominate initial GM via `/admin/users/*` | **Mandatory** password rotation + TOTP/WebAuthn MFA enrollment (`BOOTSTRAP_ONBOARDING_ONLY` gate) → purge Key Vault bootstrap secret → publish real Imprint/Privacy/Landing → nominate first active `PLAYER` as `GAME_MASTER` (`active_gm_count == 0`) | `must_change_password = false`, `mfa_enabled = true`, `initial_gm_user_id` persisted |
| **Stage 8: Verification & Go-Live** | `setup-verify` (`make setup-verify`) | Automated local smoke suite checking health, PG 19+, active `encryption_keys`, DB lock, 6-page allow-list, and login wall | Pre-cutover verification Job/run checking all probes, PG 19+, CMK Double Encryption & active `encryption_keys`, `system_state` seal, non-placeholder legal pages (`staging`/`prod`), 6-page allow-list, default-deny login wall, and PQ Hybrid TLS 1.3 / zero plaintext hops → release Azure Front Door public route | Read-only non-destructive assertion suite |

---

### 3. Sealed One-Time `SYSTEM_ADMIN` Provisioning & First-Login Ceremony (`#81` Alignment)

To guarantee that `SYSTEM_ADMIN` is created **exclusively when the whole system is started and set up** ([ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md)), never via `/auth/sign-up`, never via an unauthenticated setup page, and never holding any other role:

1. **Secret Input via `libs/config` `*_FILE` Only ([ADR-0006](ADR-0006-shared-configuration-library.md)):**
   - `user-admin bootstrap` reads `BOOTSTRAP_ADMIN_EMAIL_FILE`, `BOOTSTRAP_ADMIN_PASSWORD_FILE`, `BOOTSTRAP_ADMIN_DISPLAY_NAME`, and `BOOTSTRAP_FORCE_PASSWORD_ROTATION` (enforced `true` in `dev`/`staging`/`prod`).
   - Passing passwords via CLI flags or plaintext Kubernetes `env` values is forbidden; secrets are wrapped in `config.Secret` so structured logs (`libs/logging`) emit `[REDACTED]`.
   - Cloud bootstrap passwords must meet a minimum high-entropy length (≥ 20 characters, generated via CSPRNG into Azure Key Vault strictly for initial setup).
2. **Serializable Transaction & Irreversible Singleton Seal (`user_admin.system_state`):**
   - `user-admin bootstrap` (and internal mTLS `RoleGovernanceService.BootstrapSystemAdmin`) executes a `SERIALIZABLE` transaction against `user_admin.system_state`:
     - **Fresh system (zero rows in `user_admin.system_state`):** Hashes the password with `Argon2id` (≥ 64 MiB, `t >= 3`, `p >= 2`), inserts `user_admin.users` with `id = uuidv7()`, `role = 'SYSTEM_ADMIN'`, `status = 'ACTIVE'`, `email_verified_at = NOW()`, `must_change_password = true` (in cloud), `mfa_enabled = false`; inserts `user_admin.system_state (id = 1, bootstrap_completed_at = NOW(), initial_system_admin_id = <admin_id>, bootstrap_service_version = <VERSION>, environment = <ENVIRONMENT>)`; appends `SYSTEM_ADMIN_BOOTSTRAPPED` to `user_admin.audit_logs` (`RETURNING OLD, NEW`, non-PII `user_uuid` only); and enqueues `system.bootstrap.completed` in `user_admin.outbox_events`.
     - **Already bootstrapped (`id = 1` exists):** `user-admin bootstrap` Job treats the state as **idempotently satisfied** (exit code `0`, zero mutation to `users` or `system_state`, logs `SYSTEM_ADMIN_BOOTSTRAP_ALREADY_SEALED`). Any runtime gRPC invocation of `BootstrapSystemAdmin` after sealing fails immediately with `codes.FailedPrecondition` and logs a high-severity `BOOTSTRAP_REPLAY_REJECTED` audit event.
   - **Database-Level Seal Protection:** PostgreSQL grants `REVOKE DELETE ON user_admin.system_state FROM user_admin_app` and attaches a `BEFORE UPDATE` trigger forbidding modification of `id`, `bootstrap_completed_at`, `initial_system_admin_id`, `bootstrap_service_version`, and `environment`. Only `(initial_gm_nominated_at, initial_gm_user_id)` may be updated by `NominateInitialGameMaster` when `active_gm_count == 0`.
3. **Restricted First-Login Onboarding Scope (`BOOTSTRAP_ONBOARDING_ONLY`):**
   - When the newly bootstrapped `SYSTEM_ADMIN` signs in at `/auth/sign-in` while `must_change_password == true` or (`REQUIRE_ADMIN_MFA == true` and `mfa_enabled == false`), `user-admin` issues a tightly scoped short-lived onboarding session (`BOOTSTRAP_ONBOARDING_ONLY`) permitting **exclusively** `ChangePassword` and MFA enrollment (`EnrollTOTP` + `ConfirmTOTP` or `RegisterWebAuthnCredential`, issuing hashed `mfa_recovery_codes`).
   - All `/admin/website/*` and `/admin/users/*` routes reject `BOOTSTRAP_ONBOARDING_ONLY` sessions until both password rotation and MFA confirmation complete, after which `user-admin` rotates the session into a full MFA-verified `SYSTEM_ADMIN` session and emits `SYSTEM_ADMIN_ONBOARDING_COMPLETED`.
   - Immediately upon completion, the operator destroys/purges the temporary `BOOTSTRAP_ADMIN_PASSWORD` secret version in Azure Key Vault (and removes any bootstrap-only CSI secret binding from runtime pods).

```mermaid
sequenceDiagram
    participant Op as Operator / GitOps Pipeline
    participant KV as Azure Key Vault (CSI *_FILE)
    participant Job as user-admin bootstrap Job (snet-user-admin)
    participant PG as PostgreSQL 19+ (user_admin.*)
    participant GW as frontend-gateway (snet-frontend)
    participant UA as user-admin (snet-user-admin)
    participant Admin as Initial SYSTEM_ADMIN Browser
    participant P1 as First Community Player

    Note over Op,PG: Stage 5 — Sealed One-Time SYSTEM_ADMIN Provisioning (Zero Public Wizard)
    Op->>KV: Provision ephemeral BOOTSTRAP_ADMIN_EMAIL & BOOTSTRAP_ADMIN_PASSWORD
    Op->>Job: Run user-admin bootstrap Job inside snet-user-admin
    Job->>KV: Read *_FILE secrets via libs/config (config.Secret)
    Job->>PG: SERIALIZABLE TX - check user_admin.system_state (id=1)
    alt Fresh System (system_state empty)
        Job->>PG: Hash Argon2id -> Insert SYSTEM_ADMIN (must_change_password=true) + Insert system_state (id=1) + audit_log + outbox
        Job-->>Op: Exit 0 (SYSTEM_ADMIN_BOOTSTRAPPED)
    else Already Bootstrapped (id=1 exists)
        Job-->>Op: Exit 0 (Idempotent no-op - credentials never modified)
    end

    Note over Admin,KV: Stage 7A — Mandatory First-Login Password Rotation & MFA Enrollment
    Admin->>GW: POST /auth/sign-in (bootstrap email & temporary password)
    GW->>UA: AuthService.Login
    UA-->>Admin: Restricted BOOTSTRAP_ONBOARDING_ONLY session (admin portals blocked)
    Admin->>GW: ChangePassword + EnrollTOTP / ConfirmTOTP (or WebAuthn)
    GW->>UA: Rotate password + verify MFA + issue recovery codes + upgrade session
    Op->>KV: Purge temporary BOOTSTRAP_ADMIN_PASSWORD secret version

    Note over Admin,P1: Stage 7B — Legal Page Publishing & First GAME_MASTER Nomination
    Admin->>GW: Publish real Imprint (/imprint), Privacy Policy (/privacy) & Landing Page (/) via /admin/website/*
    P1->>GW: POST /auth/sign-up (RegistrationRole = PLAYER) + verify email
    Admin->>GW: POST /admin/users/nominate-initial-gm (target=P1, rationale) [MFA verified]
    GW->>UA: RoleGovernanceService.NominateInitialGameMaster
    UA->>PG: Lock system_state -> Verify active_gm_count equals 0 & P1 is ACTIVE PLAYER -> UPDATE RETURNING OLD, NEW
    UA-->>Admin: P1 promoted to GAME_MASTER (zero-GM window closed - future GMs via peer approval only)
```

---

### 4. Per-Subsystem Idempotent Seeding Contracts (Stages 3–6)

Each domain subsystem owns its own bounded-context bootstrap logic without reading or writing another service's PostgreSQL schema:

1. **PostgreSQL 19+ Schema & Role Separation ([ADR-0001](ADR-0001-minimum-postgresql-version.md), [ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)):**
   - Stage 2 creates eight isolated schemas (`user_admin`, `website`, `chat`, `character_registry`, `sim_clock`, `gamification`, `stats`, `sysadmin`) and pairs each with two distinct least-privilege identities: `<schema>_migrator` (used exclusively by ephemeral `<service> migrate` Jobs with DDL permissions inside its own schema) and `<schema>_app` (used by runtime pods with DML-only permissions and explicit `REVOKE UPDATE, DELETE` on immutable tables: `user_admin.audit_logs`, `user_admin.system_state` [`DELETE`], `character_registry.character_attribute_history`, `website.page_revisions` [published rows via trigger], `stats.export_audits`, `sysadmin.action_executions` [`DELETE` + terminal-state immutability trigger], and `<schema>.encryption_keys` [`DELETE`]).
   - `stats_app` is granted **zero** privileges on `user_admin.*`, `website.*`, `chat.*`, `character_registry.*`, `sim_clock.*`, `gamification.*`, or `sysadmin.*` ([ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)), and `sysadmin_app` is granted **zero** privileges on gameplay, chat, or PII schemas ([ADR-0016](ADR-0016-technical-system-administration.md)).
   - Stage 2 verifies `current_setting('server_version_num')::int >= 190000`, `SELECT uuidv7() IS NOT NULL`, `data_checksums = on`, `ssl = on`, and `io_method = 'worker'` (zero `io_uring`, zero removed PG 18 `io_workers`) on Azure Flexible Server.
2. **NATS JetStream Declarative Streams (`snet-messaging`):**
   - A lightweight pure-Go stream-init Job in `snet-messaging` (connecting over TLS 1.3 / mTLS) idempotently reconciles JetStream streams (`USERS_GOVERNANCE`, `WEBSITE_EVENTS`, `CHAT_WORLD`, `CHAT_GROUP`, `CHAT_DM`, `SIMULATION_LIFECYCLE`, `STATISTICS_EVENTS`, `SYSADMIN_EVENTS`) using `CreateOrUpdateStream` with explicit retention limits, deduplication windows, and `R=3` clustering in `staging`/`prod` (`R=1` in `local`).
3. **Static Website Protected Pages (`website-service bootstrap`, [ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)):**
   - Idempotently inserts the three protected public system pages (`landing` → `/`, `imprint` → `/imprint`, `privacy` → `/privacy`; `is_system_page = true`, `access_scope = 'PUBLIC'`, `showcase_config = '{}'`) using `ON CONFLICT (slug, locale) DO NOTHING`.
   - Revision `1` contains clean, zero-violence/zero-nudity placeholder Markdown compiled through the exact same pure-Go Markdown + allow-list HTML sanitizer pipeline, flagged with `requires_operator_review = true`.
   - Re-running `website-service bootstrap` never overwrites an existing page or revision. Until the `SYSTEM_ADMIN` publishes revision `>= 2` for `imprint` and `privacy`, `/admin/website` displays a prominent legal-customization banner and Stage 8 `setup-verify` blocks public cutover in `staging`/`prod`.
4. **Default World Chat Servers (`chat-world-registry bootstrap`, [ADR-0002](ADR-0002-world-chat-microservices-and-server-selection.md)):**
   - Reads a declarative, versioned World Chat Server seed manifest (e.g., `global-en-general-1`, `global-en-roleplay-1`, `global-en-science-1`, `global-en-newcomer-1`, `eu-de-general-1`) and idempotently upserts `chat.world_servers` + matching `chat.channels` (`channel_type = 'GLOBAL'`) keyed by unique `slug` (`ON CONFLICT (slug) DO NOTHING`), guaranteeing `RecommendWorldServer` always returns an eligible `ONLINE` realm on first launch.
5. **Scientific Reference SQLite Datasets & Encrypted Gamete Storage (`sim-*`, `Concept §5.2`, [ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)):**
   - Every read-only scientific reference `.sqlite` dataset (Hardy-Weinberg allele frequencies, prenatal-loss hazards, fertility/menarche/climacterium curves, waking-HR/health curves, actuarial mortality tables, `sim-roleplay` modifier tables) ships with a versioned **`ML-DSA-65` + `SHA-384`** manifest verified at pod startup and during Stage 4 before opening with `mode=ro&immutable=1`.
   - Durable gamete storage initializes two separate Double-CMK + client-side `ppenc-stream1`-encrypted containers/volumes: `egg-reserves` (per-female `egg_reserve_<uuid>.sqlite.enc` with archive tiering and **zero automatic deletion lifecycle policy** so `REPLAY_IMMUTABLE` females can always hydrate unfertilized oocytes) and `ejaculation-cohorts` (per-ejaculation `ejaculation_<uuid>.sqlite.enc` with bounded retention/TTL cleanup and instant DEK crypto-shredding).
   - Optional **`SYSTEM_SEED` Starter Founder Population (`sim-character-generator bootstrap`):** Driven by an explicit, deterministic seed manifest (`seed_manifest_key`, `bootstrap_seed`, `reference_sim_date`, cohort size/age distribution; `creation_source = SYSTEM_SEED`, `owner_user_id = NULL`, `origin_group_id = NULL`). Enabled by default in `local`/`dev` for immediate testing and **opt-in** in `staging`/`prod`; idempotency is guaranteed via a unique `seed_manifest_key` check in `character_registry.character_generation_records`.
6. **Biology Statistics Read-Model Readiness (`stats-ingestor bootstrap`, [ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)):**
   - Validates that `STATS_HMAC_PEPPER_FILE` is mounted, non-empty (≥ 384 bits for `HMAC-SHA-384`), and matches any previously recorded pepper key version in `stats.bootstrap_metadata` (preventing accidental cohort hash breakage across restarts).
   - Enforces `STATS_MIN_COHORT_K >= 10` fail-fast in `staging`/`prod`.
   - Registers durable NATS JetStream consumers on `SIMULATION_LIFECYCLE` (`DeliverAll` / explicit ack) so even if `stats-*` starts later (or wakes from `0` replicas under Eco Modus per [ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)), zero historical biological events are missed.

---

### 5. Local Linux Dev/Test Parity & Planned `Makefile` Targets ([ADR-0008](ADR-0008-multi-module-makefile-build-automation.md), [ADR-0023](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))

To ensure contributors experience fast, reproducible local setup using **Linux binaries only** (native Linux, Linux Dev Containers / Docker Linux containers, Linux VMs, or Windows WSL2 running Linux — never native Windows or macOS binaries per [ADR-0023](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)) while preserving full parity with AKS cloud deployments:

| Planned `Makefile` Target (Phase 1+) | Scope | Behavior |
| :--- | :--- | :--- |
| **`make dev-up`** *(already scaffolded)* | `ENVIRONMENT=local` | Starts local Linux Docker Compose stack (`postgres:19-alpine`, disk-encrypted NATS JetStream, local observability, and active phase microservices). |
| **`make setup-local`** *(Phase 1+)* | `ENVIRONMENT=local` | Generates untracked synthetic dev secrets/KEKs in `.local/secrets/` (`0600`, gitignored) if absent, initializes PostgreSQL 19+ schemas/roles, runs `<svc> migrate` and `<svc> bootstrap` idempotently across deployed services, and prints local dev instructions (never prints production secrets). |
| **`make setup-verify`** *(Phase 1+)* | `local` or target private env | Runs the pure-Go Stage 8 verification suite checking `/healthz`, `/readyz`, PG 19+, active `<schema>.encryption_keys`, `user_admin.system_state` seal, 6-page public allow-list, default-deny login wall, privilege-escalation rejection, and `Cache-Control: private, no-store`. |
| **`make setup-reset-local`** *(Phase 1+)* | Strictly `ENVIRONMENT=local` only | Tears down local Compose volumes and `.local/secrets/` for clean fresh-setup testing; structurally refuses execution if `ENVIRONMENT != local`. |
| **`make dev-down`** *(already scaffolded)* | `ENVIRONMENT=local` | Stops local Docker Compose services without destroying persistent dev volumes. |

---

### 6. Recovery, Zero-GM Continuity & Forward Compatibility

- **Zero-GM Recovery (`active_gm_count == 0`):** If the initial `GAME_MASTER` (or last remaining active `GAME_MASTER`) is later revoked or banned, `SYSTEM_ADMIN` can re-invoke `NominateInitialGameMaster` via `/admin/users/*` because the transactional lock on `user_admin.system_state` strictly checks live `active_gm_count == 0` ([ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md)).
- **`SYSTEM_ADMIN` MFA Loss Break-Glass:** Primary recovery uses single-use offline `mfa_recovery_codes` stored during Stage 7. If all MFA factors and recovery codes are permanently lost, operators must execute a two-person-approved, private-cluster break-glass Kubernetes Job inside `snet-user-admin` (`user-admin admin-recover-mfa --admin-uuid=<uuid> --reason="<ticket>"`), which forces `mfa_enabled = false` + `must_change_password = true`, revokes all active sessions (`user.session.revoked`), requires immediate re-enrollment through `BOOTSTRAP_ONBOARDING_ONLY`, and appends an immutable `SYSTEM_ADMIN_BREAK_GLASS_MFA_RESET` entry to `user_admin.audit_logs`. It never unlocks `BootstrapSystemAdmin` or opens a public HTTP route.
- **Alignment with Accepted [`ADR-0016`](ADR-0016-technical-system-administration.md) (`#13`) & Accepted [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md) (`#83`):**
  - *Private Technical System Administration (`#13` / [`ADR-0016`](ADR-0016-technical-system-administration.md)):* Setup provisions the sole exclusive `SYSTEM_ADMIN` identity, isolated private subnet `snet-sysadmin`, `sysadmin.*` schema (`sysadmin_migrator` / `sysadmin_app`), and dedicated RG-scoped `id-princesspink-sysadmin-<env>` Azure Workload Identity cleanly—without embedding Azure credentials into game-workload pods—and exposes Stage 8 `setup-verify` and dual-approved break-glass MFA recovery as predefined audited actions inside `/admin/system/platform`.
  - *Eco Modus Scale-to-Zero (`#83` / [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md)):* Setup Jobs run to completion independently of scale-to-zero policies, Stage 3 provisions the `ECO_STATE` JetStream KV bucket alongside durable streams, and Stage 6 registers durable NATS JetStream consumers (such as `stats-ingestor`) so on-demand tiers can safely idle at `0` replicas immediately after setup with zero event loss upon wake-up.

---

## Options Considered

| Option | Description | Evaluation |
| :--- | :--- | :--- |
| **1. Staged, Idempotent Service-Owned Pure-Go `migrate`/`bootstrap` Jobs + Sealed `system_state` Lock + Mandatory First-Login MFA Ceremony** | Each stateful microservice runs its own pure-Go `migrate`/`bootstrap` subcommand inside its own private subnet/namespace using least-privilege credentials and `*_FILE` secrets; `user-admin` seals `SYSTEM_ADMIN` irreversibly in `user_admin.system_state` with zero public setup routes, followed by first-login MFA/password rotation, legal publishing, initial GM nomination, and automated Stage 8 verification. | **Selected.** Fully preserves the strict 6-page public allow-list (`ADR-0013`), `SYSTEM_ADMIN` exclusivity & setup-only provisioning (`ADR-0010`), 1:1 private-subnet & least-privilege DB isolation (`ADR-0012`), Go-only static containers (`ADR-0011`), independent microservice versioning (`Concept §3.5`), and clean local-to-AKS parity. |
| **2. Unauthenticated Web Setup Wizard (`/setup` or `/install`)** | Present a browser-based first-run form on `frontend-gateway` allowing the first visitor to create the `SYSTEM_ADMIN` account, configure pages, and initialize services. | **Rejected.** Directly violates the strict 6-page public webpage allow-list (`#77`, `ADR-0013`), exposes a critical first-mover admin takeover race window on public internet endpoints, and contradicts sealed startup provisioning (`#81`, `ADR-0010`). |
| **3. Single Privileged Cross-Subnet Setup Container ("God-Mode Bootstrapper")** | Run one centralized admin container holding PostgreSQL superuser credentials, Key Vault read-all access, and NSG/NetworkPolicy routes into every private subnet to migrate and seed all services at once. | **Rejected.** Violates `ADR-0012` least-privilege subnet isolation and per-schema DB boundaries, creates a high-value blast-radius target, and couples all 30+ independently versioned services' migration and seed logic into one monolithic image. |
| **4. Manual SQL / `psql` & Bash Scripts Run Directly by Operators** | Have operators SSH/exec into PostgreSQL and run ad-hoc `.sql` and Bash seeding scripts manually on each environment. | **Rejected.** Error-prone, non-reproducible across `local`/`dev`/`staging`/`prod`, bypasses Go domain validation (`Argon2id` PHC hashing, Markdown allow-list HTML sanitization, zero-violence/zero-nudity content validation, `uuidv7()` artifact naming), breaks `distroless/static` (no shell/`psql`), and weakens immutable audit logging. |
| **5. Auto-Run All Migrations & Seeds Inside Every Runtime Pod Startup (`main()`)** | Have horizontally scaled runtime pods (`Deployment` replicas) execute DDL migrations and seed inserts directly during `main()` startup. | **Rejected.** Violates least privilege by granting runtime pods (`*_app`) DDL rights (`CREATE`/`ALTER`/`DROP`), causes lock contention and race conditions across concurrent HPA replicas during rollouts, and risks keeping bootstrap secrets mounted on long-lived runtime pods after setup completes. |

---

## Rationale & Alignment with PrincessPink Requirements

1. **Zero Weakening of the 6-Page Public Allow-List & RBAC Governance ([ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md), [ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)):**
   Keeping `BootstrapSystemAdmin` strictly internal, irreversibly sealed in `user_admin.system_state`, and paired with `BOOTSTRAP_ONBOARDING_ONLY` first-login password rotation + mandatory cloud MFA ensures no unauthenticated setup route ever exists and no public visitor can hijack an initializing instance.
2. **Defense in Depth Across Private Subnets & Schemas ([ADR-0001](ADR-0001-minimum-postgresql-version.md), [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)):**
   Separating `<svc>_migrator` Jobs from `<svc>_app` runtime pods inside each namespace's dedicated private subnet guarantees that `frontend` never reaches `snet-postgresql`, `stats_app` never reads PII schemas, and ephemeral `BOOTSTRAP_ADMIN_PASSWORD` secrets never remain mounted on serving workloads.
3. **Pure-Go, Version-Coupled & Phased Maintainability ([ADR-0008](ADR-0008-multi-module-makefile-build-automation.md), [ADR-0009](ADR-0009-github-actions-ci-cd.md), [ADR-0011](ADR-0011-go-as-sole-programming-language.md)):**
   Packaging `migrate` and `bootstrap` as pure-Go subcommands inside each service's `distroless/static` binary eliminates external migration tools and polyglot scripts while ensuring migrations and seeds stay synchronized with each service's independent semantic `VERSION`.
4. **Scientific Integrity & Content Safety from Tick Zero (`Concept §1.3 & §5.2`):**
   Verifying `ML-DSA-65` + `SHA-384` reference SQLite signatures, protecting encrypted `egg-reserves` from accidental auto-deletion, validating `STATS_HMAC_PEPPER_FILE` and `k >= 10`, and routing default static-page placeholders through the zero-violence/zero-nudity sanitizer ensure every new deployment starts scientifically sound and policy-compliant.

---

## Consequences

### Positive
- Provides one clear, repeatable, idempotent setup architecture across local Linux development (`make dev-up` + `make setup-local`) and Azure AKS clouds (`dev` → `staging` → `prod`).
- Eliminates unauthenticated web setup wizards and first-mover `SYSTEM_ADMIN` takeover risks while maintaining the strict 6-page public allow-list from launch second zero.
- Preserves strict 1:1 namespace-to-private-subnet isolation, separate DDL migrator vs. DML runtime DB credentials, and `CGO_ENABLED=0` `distroless/static` containers.
- Enables automated Stage 8 verification (`make setup-verify`) to catch misconfigured TLS, missing legal pages, broken setup locks, or leaked routes before opening public traffic.

### Trade-offs & Operational Notes
- **Explicit Two-Step Human Hand-Off (Stage 7):** Because `SYSTEM_ADMIN` cannot hold `GAME_MASTER` and public legal pages (Imprint / Privacy Policy) require real operator disclosures, cloud deployments cannot go fully public zero-touch without an operator completing the brief Stage 7 ceremony (first-login password rotation + MFA enrollment, publishing Imprint/Privacy/Landing, and nominating the initial `GAME_MASTER`). This intentional friction is a deliberate security and legal safeguard.
- **Per-Service Subcommand Discipline:** Every stateful microservice added in Phases 1–4 must implement idempotent `migrate` and `bootstrap` subcommands (alongside standard `serve`), plus corresponding Kubernetes Job manifests and Testcontainers idempotency tests (running `migrate` and `bootstrap` twice consecutively must succeed with identical state).
- **Ephemeral Bootstrap Secret Hygiene:** Operators and CI/GitOps pipelines must purge `BOOTSTRAP_ADMIN_PASSWORD` from Azure Key Vault immediately after Stage 7 completes so no stale bootstrap credential lingers in secret storage.
- **Phased Rollout:** Phase 0 delivers `ADR-0017` and [`docs/SETUP.md`](../SETUP.md); Phase 1 implements local Linux Compose + `make setup-local` / `make setup-verify` + `user-admin migrate`/`bootstrap`; Phase 2 adds `website-service`, `chat-*`, and `character-registry` bootstrap Jobs; Phase 3 adds reference SQLite checksum verification + `sim-clock` + optional `SYSTEM_SEED`; Phase 4 adds `gamification-service` and `stats-ingestor` bootstrap validation; Phase 5 delivers full Terraform/Bicep + Helm/GitOps zero-to-production AKS automation and `docs/runbooks/` break-glass guides.
