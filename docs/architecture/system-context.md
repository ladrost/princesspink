# PrincessPink — System Context & Infrastructure Strategy

- **Status:** Authoritative Specification *(Phase 0 Complete — Gate 2 / Issue `#49`, Reconciled via Phase 0 Exit Audit `#54`, Amended `2026-12-05` via `#128` / `P1-81` for PG 19+ & [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), Amended `2026-12-26` for Love Pound Economy `economy-service` / `economy.*` per [`ADR-0026`](ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md); Wave 1B Local Linux Compose Stack `P1-09` [`#109`], `libs/crypto` `P1-20` [`#131`] & PQ TLS/PG 19+ Guardrails `P1-21` [`#132`] Reconciled `2026-12-06`)*
- **Last Updated:** 2026-12-26
- **License:** [BSD-3-Clause](../../LICENSE)
- **Companion C4 Blueprint (Levels 1–4):** [`docs/architecture/c4-model.md`](c4-model.md)
- **Authoritative References:** [`docs/Concept.md`](../Concept.md), [`docs/domain/data-models.md`](../domain/data-models.md), [`docs/api/README.md`](../api/README.md), [`docs/SETUP.md`](../SETUP.md), [`docs/ROADMAP.md`](../ROADMAP.md), [`Makefile`](../../Makefile), [`AGENTS.md`](../../AGENTS.md), [`CONTRIBUTING.md`](../../CONTRIBUTING.md), [`SECURITY.md`](../../SECURITY.md), [`ADR-0001`](ADR-0001-minimum-postgresql-version.md)–[`ADR-0026`](ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md)

---

## Table of Contents

- [1. Executive Overview & Architectural Pillars](#1-executive-overview--architectural-pillars)
- [2. System Context (C4 Level 1 — The Big Picture)](#2-system-context-c4-level-1--the-big-picture)
  - [2.1 C4 Level 1 System Context Diagram](#21-c4-level-1-system-context-diagram)
  - [2.2 Human Actors & Role Boundaries](#22-human-actors--role-boundaries)
  - [2.3 External Software Systems & Managed Cloud Dependencies](#23-external-software-systems--managed-cloud-dependencies)
  - [2.4 Explicitly Excluded External Dependencies](#24-explicitly-excluded-external-dependencies)
- [3. System Boundaries, Security Perimeter & Trust Zones](#3-system-boundaries-security-perimeter--trust-zones)
  - [3.1 Public Edge vs. Default-Deny Login Wall (6-Page Allow-List)](#31-public-edge-vs-default-deny-login-wall-6-page-allow-list)
  - [3.2 Browser-First WebSocket Boundaries (`ADR-0022`)](#32-browser-first-websocket-boundaries-adr-0022)
  - [3.3 Private Operator Boundary (`snet-sysadmin`)](#33-private-operator-boundary-snet-sysadmin)
  - [3.4 Privacy, Redaction & Content-Safety Firewalls](#34-privacy-redaction--content-safety-firewalls)
- [4. Cloud Infrastructure Strategy (Microsoft Azure AKS)](#4-cloud-infrastructure-strategy-microsoft-azure-aks)
  - [4.1 Runtime Platform Rationale: Why AKS + KEDA Over Serverless or Monolith](#41-runtime-platform-rationale-why-aks--keda-over-serverless-or-monolith)
  - [4.2 14-Subnet Private Azure VNet Topology (1:1 Namespace-to-Subnet Isolation)](#42-14-subnet-private-azure-vnet-topology-11-namespace-to-subnet-isolation)
  - [4.3 End-to-End Encrypted Cloud Communication (`ADR-0012`)](#43-end-to-end-encrypted-cloud-communication-adr-0012)
  - [4.4 Eco Modus: On-Demand Scale-to-Zero Strategy (`ADR-0018`)](#44-eco-modus-on-demand-scale-to-zero-strategy-adr-0018)
  - [4.5 Zero-to-Production Setup & Idempotent First-Run Bootstrap (`ADR-0017`)](#45-zero-to-production-setup--idempotent-first-run-bootstrap-adr-0017)
  - [4.6 Linux-Only Container Packaging & CI/CD Promotion (`ADR-0009`, `ADR-0023`)](#46-linux-only-container-packaging--cicd-promotion-adr-0009-adr-0023)
- [5. Local Linux Development & Orchestration Strategy (`Makefile` + Docker Compose)](#5-local-linux-development--orchestration-strategy-makefile--docker-compose)
  - [5.1 Linux-Only Execution Requirement Across Dev, Test & Prod (`ADR-0023`)](#51-linux-only-execution-requirement-across-dev-test--prod-adr-0023)
  - [5.2 Why Docker Compose + Root `Makefile` (Over Tilt / Skaffold / Mandatory Local K8s)](#52-why-docker-compose--root-makefile-over-tilt--skaffold--mandatory-local-k8s)
  - [5.3 Local Development Stack Topology](#53-local-development-stack-topology)
  - [5.4 `Makefile` Orchestration & Incremental Compose Profiles](#54-makefile-orchestration--incremental-compose-profiles)
  - [5.5 Local vs. Cloud Environment Parity Matrix](#55-local-vs-cloud-environment-parity-matrix)
- [6. Cross-Cutting Architectural Quality Matrix](#6-cross-cutting-architectural-quality-matrix)

---

## 1. Executive Overview & Architectural Pillars

**PrincessPink** is an open-source, scientific, population-level simulation of human reproduction, genetics, clinical health, and multi-generational lineage presented through a pen-and-paper role-playing game (RPG) interface inspired by classic tabletop character sheets (such as AD&D). Built for Players, Game Masters, Biology Scientists, and System Administrators, the platform combines deterministic biological modeling with real-time tabletop RPG interaction and publication-grade statistical research.

This document establishes the **System Context (C4 Level 1)** and **Infrastructure Strategy** for PrincessPink—answering *who uses the system*, *where its boundaries lie*, *which external systems it depends on*, *where and how it runs in production*, and *how contributors orchestrate local development via the root `Makefile`*. For the full four-level drill-down into microservices, internal Go components, and source-code interfaces, see the companion **[C4 Architecture Model (`docs/architecture/c4-model.md`)](c4-model.md)**.

Six non-negotiable architectural pillars shape every boundary in this document:

1. **Pure-Go 1.27.5+ Multi-Module Repository (`ADR-0011`, `go 1.27.5`, `GOWORK=off` in CI):** Go is the sole programming language across all 6 shared libraries (`libs/{uuid,config,logging,telemetry,proto,crypto}`) and 35+ independently versioned microservices (`services/`), including server-rendered HTML/HTMX/inline-SVG web frontends (Go + Gin), biostatistics calculators, simulation engines, and setup/Eco Modus controllers—zero Node.js, Python, R, PHP, or JVM application runtimes (`go.work` is gitignored and optional locally via `make work-use`).
2. **Linux-Only Binaries Across Dev, Test & Prod (`ADR-0023`):** All PrincessPink executables and OCI container images target **Linux exclusively** (`GOOS=linux`, `CGO_ENABLED=0`, `linux/amd64` and `linux/arm64` on `distroless/static`). Windows and macOS binaries are neither built, tested, published, nor used; end-users enjoy the entire platform through any modern web browser on any OS ([`ADR-0022`](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md)).
3. **Strict 6-Page Public Allow-List & 4-Role RBAC (`ADR-0010`, `ADR-0013`, `ADR-0015`):** Exactly **six (6) webpages** are accessible without authentication (`/`, `/imprint`, `/privacy`, `/auth/sign-in`, `/auth/sign-up`, `/auth/password-reset`). Every other webpage sits behind a default-deny login wall with explicit RBAC enforcement across four mutually exclusive roles (`PLAYER`, `GAME_MASTER`, `SCIENTIST`, and setup-only exclusive `SYSTEM_ADMIN`).
4. **Non-Negotiable Zero-Violence, Zero-Nudity & Child-Safety Policy (`Concept §1.3`, `ADR-0020`, `ADR-0021`):** Zero combat, gore, weapons, nudity, or explicit content; strictly deterministic head-and-shoulders comic-art face portraits (`portrait-renderer` never receives clinical breast attributes); hard `PRE_PUBERTAL` locks on Desire Points (`0 / 0 DP`) and female breast profiles (`0 mL`).
5. **Zero-Trust 1:1 Namespace-to-Private-Subnet Isolation & Quantum-Safe Encryption (`ADR-0012`, `ADR-0016`, `ADR-0024`):** Every backend service and **PostgreSQL 19+** runs in private / non-public Azure VNet subnets isolated 1:1 per Kubernetes namespace (14 subnets total, including strictly private `snet-sysadmin`), with mandatory **Post-Quantum Hybrid TLS 1.3 / mTLS**, **Double CMK Disk Encryption at Rest**, and **`libs/crypto` Column-/Field-Level AEAD Encryption** across all PostgreSQL and SQLite schemas.
6. **Cost-Efficient Eco Modus & Idempotent First-Run Setup (`ADR-0017`, `ADR-0018`):** Only a minimal Always-On Core (`Tier 0`) stays continuously running; scientific, gameplay, chat, and simulation tiers scale cleanly to `0` replicas (and optional `0` VM nodes) when idle and wake on authenticated demand, while fresh environments initialize through a deterministic 9-stage zero-public-wizard bootstrap pipeline.

---

## 2. System Context (C4 Level 1 — The Big Picture)

At **C4 Level 1**, PrincessPink is represented as a **single logical software system** at the center of its ecosystem, showing the human actors who interact with it and the external software systems and cloud services it relies upon. This view is intentionally free of internal microservice topology so non-technical stakeholders, security reviewers, biology researchers, and new contributors can understand the complete perimeter at a glance.

### 2.1 C4 Level 1 System Context Diagram

```mermaid
flowchart TB
    subgraph PublicActors["Public & Authenticated Browser Actors (Any OS — Standard Web Browser)"]
        Visitor["[Person] Unauthenticated Visitor<br/>Browses Landing, Imprint, Privacy;<br/>Signs In, Signs Up (PLAYER/SCIENTIST),<br/>or Resets Password"]
        Player["[Person] Player (PLAYER)<br/>Manages character roster, sheets, lineage trees,<br/>async transfers, AD&D class progression,<br/>standalone sims & RPG chat"]
        GM["[Person] Game Master (GAME_MASTER)<br/>Peer-promoted; manages Groups, sim-clock,<br/>in-Group simulation starts, GM RP events,<br/>NPCs, Group transfers & GM progression"]
        Scientist["[Person] Biology Scientist (SCIENTIST)<br/>Read-only, non-PII statistical research;<br/>inspects k-anonymized (k >= 10) cohorts<br/>& exports aggregate CSV/JSON datasets"]
    end

    subgraph PrivActors["Private Operator & Engineering Actors"]
        SysAdmin["[Person] System Administrator (SYSTEM_ADMIN)<br/>Setup-only exclusive role (zero gameplay/science);<br/>edits Landing/Imprint/Privacy, governs users/bans,<br/>& operates AKS/Azure via private console"]
        Dev["[Person] Open-Source Contributor / Maintainer<br/>Linux Dev/Test workflow (Go 1.27+, Makefile,<br/>Docker Compose, buf, golangci-lint, Qodana)"]
    end

    subgraph PublicEdge["Public Edge & Access Gateways"]
        AFD["[External System] Microsoft Azure Front Door<br/>Global TLS 1.3 edge, WAF/DDoS, static cache<br/>for /, /imprint, /privacy; returns 404 on /admin/system/*"]
        PrivNet["[External System] Private Operator Network<br/>Azure VPN Gateway / ExpressRoute / Azure Bastion<br/>Exclusive route to Private ILB & Private AKS API"]
    end

    PP[["[Software System] PrincessPink Platform<br/>Pure-Go 1.27+ Microservices on Private Azure AKS<br/>Scientific Human Reproduction Simulation, Pen-and-Paper RPG,<br/>Real-Time Chat, Built-In Static Website, Biology Observatory<br/>& Private Technical System Administration"]]

    subgraph AzureData["External Managed Data, Secret & Cloud Infrastructure (Private Endpoints — TLS 1.3)"]
        PG["[External System] Azure Database for PostgreSQL 19+<br/>Flexible Server in delegated snet-postgresql<br/>9 encrypted schemas, CMK Double Encryption, sslmode=verify-full"]
        Blob["[External System] Azure Blob Storage<br/>Private Endpoint (HTTPS TLS 1.3, CMK + ppenc-stream1)<br/>Archive-retained Egg-Reserve & TTL Ejaculation SQLite artifacts"]
        KV["[External System] Azure Key Vault Premium<br/>Private Endpoint (FIPS 140-3 L3 HSM Keys & CSI *_FILE mounts)<br/>ML-DSA-65 JWT keys, isolated per-schema KEKs, HMAC-SHA-384 pepper"]
        ACR["[External System] Azure Container Registry (ACR)<br/>Private Endpoint (HTTPS TLS 1.3)<br/>Signed Linux-only (amd64/arm64) distroless/static images"]
        Monitor["[External System] Azure Monitor & Log Analytics<br/>AMPLS Private Endpoint (TLS 1.3)<br/>OTLP traces, Prometheus metrics & sanitized slog JSON logs"]
        ARM["[External System] Microsoft Entra ID & Azure ARM<br/>Workload Identity Federation, DB Entra auth &<br/>RG-scoped Technical SysAdmin control plane (ADR-0016)"]
    end

    subgraph ExtComms["External Delivery, Email & Engineering Tooling"]
        SMTP["[External System] Transactional SMTP / Email Relay<br/>TLS 1.3 delivery for account verification &<br/>password-reset tokens (zero PII in logs)"]
        GH["[External System] GitHub & GitHub Actions CI/CD<br/>ubuntu-latest Linux runners, Qodana, Trivy, CodeQL,<br/>scoped <service>/vX.Y.Z tags & keyless Azure OIDC"]
    end

    Visitor -->|"HTTPS TLS 1.3<br/>(Strict 6 public pages only)"| AFD
    Player -->|"HTTPS & USER_FACING wss://<br/>(Login wall + RBAC)"| AFD
    GM -->|"HTTPS & USER_FACING wss://<br/>(Login wall + GM RBAC + MFA)"| AFD
    Scientist -->|"HTTPS TLS 1.3<br/>(/science/* behind login wall)"| AFD
    SysAdmin -->|"HTTPS TLS 1.3 + Cloud MFA<br/>(/admin/website/* & /admin/users/*)"| AFD
    SysAdmin -->|"HTTPS TLS 1.3 + Cloud MFA + Step-Up<br/>(/admin/system/* Private Only)"| PrivNet

    AFD -->|"TLS 1.3 / mTLS<br/>(snet-ingress -> snet-frontend)"| PP
    PrivNet -->|"TLS 1.3 Private ILB<br/>(snet-sysadmin only)"| PP

    PP -->|"PostgreSQL TLS 1.3<br/>(sslmode=verify-full)"| PG
    PP -->|"HTTPS TLS 1.3<br/>(Private Endpoint)"| Blob
    PP -->|"HTTPS TLS 1.3<br/>(CSI *_FILE secrets)"| KV
    PP -->|"HTTPS TLS 1.3<br/>(Image pull via Private Endpoint)"| ACR
    PP -->|"OTLP / HTTPS TLS 1.3<br/>(AMPLS Private Endpoint)"| Monitor
    PP -->|"HTTPS TLS 1.3<br/>(Workload Identity & RG-scoped RBAC)"| ARM
    PP -->|"STARTTLS / TLS 1.3 SMTP"| SMTP

    Dev -->|"Git Push / PR / Scoped Tags"| GH
    GH -->|"Keyless Azure OIDC<br/>(Multi-arch Linux images)"| ACR
    GH -->|"Keyless Azure OIDC / GitOps<br/>(dev -> staging -> prod)"| ARM
```

### 2.2 Human Actors & Role Boundaries

PrincessPink defines **one unauthenticated visitor persona**, **four mutually exclusive authenticated RBAC roles** enforced by `user-admin` ([`ADR-0010`](ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0015`](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)), and **one engineering contributor persona**:

| Actor / Role | Provisioning & Authentication | Permitted Interaction Surfaces | Strictly Forbidden Capabilities |
| :--- | :--- | :--- | :--- |
| **Unauthenticated Visitor** | None (public browser session) | Strictly the **6 public webpages**: Landing Page (`/`), Imprint (`/imprint`), Privacy Policy (`/privacy`), Sign In (`/auth/sign-in`), SignUp (`/auth/sign-up`), and Password Reset (`/auth/password-reset`). | Zero access to any other microservice webpage (`303`/`401`), zero public WebSockets, zero `/setup` or `/admin/system/*` (`404`) exposure. |
| **Player (`PLAYER`)** | Self-registers publicly at `/auth/sign-up` (`RegistrationRole = PLAYER`); email verification in `staging`/`prod`; optional MFA. | Personal character roster & gender-filtered AD&D character sheets (`/sheets/*`, incl. Desire Points, clinical female breast attributes & Love Pound purse `ADR-0026`), deterministic head-and-shoulders portraits (`/portraits/*`), interactive family trees (`/sheets/lineage*` with 3-field redaction for non-owned relatives), asynchronous transfers (`/sheets/transfers*`), Love Pound Apothecary Shop, child-support ledger, daily earnings & P2P money transfers (`/sheets/:id/shop`, `/sheets/economy*`, Phase 3–4), AD&D Player Class Progression (`/sheets/progression*`), 1 era-alive PC per Group, off-group mutual-owner `PLAYER_STANDALONE` simulations outside all Group timelines, World/Group/DM Chat (`/chat/*`, `wss://`), `/portal/*`, and requesting peer GM promotion (`/account/gm-promotion`). | Cannot start simulations inside Groups, trigger GM Role-Play Elements, control `sim-clock`, mint GM currency grants, access `/science/*`, edit public static pages (`/admin/website/*`), govern/ban users (`/admin/users/*`), or access `/admin/system/*`. |
| **Game Master (`GAME_MASTER`)** | Peer-promoted from an active `PLAYER` strictly by an existing active `GAME_MASTER` (or nominated by `SYSTEM_ADMIN` at system start strictly when `active_gm_count == 0`). Cloud MFA configurable (`REQUIRE_GM_MFA`, enforced in `staging`/`prod`). | All `PLAYER` capabilities for own roster/participation in other GMs' Groups, **plus** `/gm/*`: create/manage Groups, configure `GROUP.simulation_config` (incl. economy presets/multipliers) & `discovery_mode`, operate `sim-clock` (`dd/MM/YYYY` at `0:00 h`, speed/stop/resume), **exclusive authority** to start in-Group reproduction simulations & GM Role-Play Elements (`sim-roleplay`), generate `GM_NPC`s or activate unowned NPCs, reverse `IN_GROUP` character transfers while Group exists, operate Group-isolated Campaign Economy grants/stipends/reversals (`/gm/groups/:id/economy*`, Phase 3 `ADR-0026`), exclusive `CAMPAIGN_ARCHITECT` class (`/gm/progression`, `/gm/presets`), and approve peer GM promotions (`/gm/promotions`). | Cannot activate Player-owned characters as NPCs, export uncapped GM-minted Love Pounds into another GM's Group, mutate sealed `REPLAY_IMMUTABLE` history outside allow-listed pregnancy reconciliation, override `0 DP` / biological laws, access `/science/*`, edit static pages, ban users, or access `/admin/system/*`. |
| **Biology Scientist (`SCIENTIST`)** | Self-registers publicly at `/auth/sign-up` (`RegistrationRole = SCIENTIST`); email verification & MFA enforced in `staging`/`prod`. Non-transferable role. | Exclusively read-only, non-PII statistical data, scientific methodology docs, and literature-cited change proposals: authenticated **Scientific Research Observatory** (`/science/*`: Demography, Genetics, Reproduction, Obstetrics, Physiology, audited k-anonymized `k >= 10` aggregate CSV/JSON exports, embedded Biology Scientist Guide `/science/guide`, and Research Change Requests `/science/change-requests*`), `/portal/statistics`, `/portal/status`, and methodology `/pages/:slug` pages listing `SCIENTIST`. | **Zero gameplay, zero chat, zero live parameter mutation, zero simulation starts.** Unconditionally denied `/sheets/*`, `/portraits/*`, `/gm/*`, `/chat/*`, `wss://`, `/portal/worlds`, `/portal/almanacs`, `/portal/codex`, Group membership, character ownership, GM promotion, `/admin/*`, and all simulation starts (`GROUP` or `PLAYER_STANDALONE`). |
| **System Administrator (`SYSTEM_ADMIN`)** | Provisioned **exclusively** during Stage 5 sealed system bootstrap (`user-admin bootstrap` locked in `user_admin.system_state`, [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md)); mandatory first-login password rotation & cloud MFA (`REQUIRE_ADMIN_MFA=true`). **Hard single-role exclusivity.** | Editorial management of Landing Page, Imprint, Privacy Policy & authenticated custom pages (`/admin/website/*`), user/role governance (`/admin/users/*`: initial GM nomination when `active_gm_count == 0`, GM revocation, user banning, `PAUSED_NO_GM` handoff), Eco Modus policies, and **Private Technical System Administration** (`/admin/system/*` strictly over private VPN/ExpressRoute/Bastion + fresh `<= 5 min` MFA step-up). | **May NEVER hold `PLAYER`, `GAME_MASTER`, or `SCIENTIST`.** Structurally barred from owning characters, joining/managing Groups, viewing character sheets/portraits, reading private chats, accessing `/science/*`, starting any simulation, or reading Key Vault secret values / Egg-Reserve Blob data. |
| **Open-Source Contributor / Maintainer** | GitHub contributor working inside a **Linux execution environment** (`linux/amd64` or `linux/arm64` — native Linux, Linux Dev Container, Linux VM, or Windows WSL2 Linux per [`ADR-0023`](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)). | Develops Go 1.27.5+ standalone modules (`go 1.27.5`, `GOWORK=off` in CI; optional local gitignored `go.work`), runs local Linux Docker Compose stacks via `Makefile`, executes `make check`/`doc`/`qodana`/`test-sim`/`test-integration`/`proto-lint`, and submits PRs / scoped `<service>/v<VERSION>` release tags. | Never builds/publishes Windows or macOS binaries; never commits `.local/secrets/`, `.env`, or `go.work`; never bypasses documentation or safety gates. |

### 2.3 External Software Systems & Managed Cloud Dependencies

| External System | Category | Responsibility in PrincessPink | Protocol & Security Boundary | Primary Governing ADR(s) |
| :--- | :--- | :--- | :--- | :--- |
| **Microsoft Azure Front Door (Premium + WAF)** | Public Edge / CDN / WAF | Sole public internet entry point (`HTTPS` & `wss://`), PQ Hybrid TLS 1.3 termination (`>= 16 KiB` header limit for `ML-DSA-65` JWTs), OWASP WAF/DDoS protection, optional edge caching strictly for `/`, `/imprint`, `/privacy`, and `/static/*` (`Cache-Control: private, no-store` respected on `/auth/*` and all authenticated routes), and hard `404` block on `/admin/system/*`. | External PQ Hybrid TLS 1.3 → re-encrypted PQ TLS 1.3/mTLS into `snet-ingress` | [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0016`](ADR-0016-technical-system-administration.md), [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) |
| **Azure Database for PostgreSQL Flexible Server (19+)** | Managed Relational Database | Central authoritative ACID persistence across **9 isolated column-/field-encrypted schemas** (`user_admin.*`, `website.*`, `chat.*`, `character_registry.*`, `economy.*`, `sim_clock.*`, `gamification.*`, `stats.*`, `sysadmin.*`), native `uuidv7()`, `RETURNING OLD, NEW`, `REPACK (CONCURRENTLY)`, `ON CONFLICT DO SELECT`, Double Encryption at Rest (Storage + **Azure Key Vault Premium** FIPS 140-3 L3 HSM-backed CMK), Built-in PgBouncer pooling, Premium SSD v2 (`Standard_D4ds_v5` prod launch baseline in `swedencentral` per [`PHASE5_AZURE_GITHUB_CHECKLIST.md` §6.3](../PHASE5_AZURE_GITHUB_CHECKLIST.md#63-azure-database-for-postgresql-19-flexible-server-instance-sizing--benchmarks)), optional Confidential VMs where supported, Zone-Redundant HA, automated backups, and PITR. `io_method = worker` (`io_min_workers`/`io_max_workers`; `io_uring` & removed `io_workers` explicitly forbidden). | Delegated private subnet `snet-postgresql`; public access disabled; mandatory TLS 1.3 (`sslmode=verify-full`) + Entra ID / `SCRAM-SHA-256` | [`ADR-0001`](ADR-0001-minimum-postgresql-version.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`ADR-0026`](ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md), [`data-models.md`](../domain/data-models.md) |
| **Azure Key Vault Premium (+ Secrets Store CSI Driver)** | Secrets & FIPS 140-3 L3 HSM KMS | Stores and rotates FIPS 140-3 Level 3 HSM-backed CMKs (`RSA-HSM`), `ML-DSA-65` (+ transitional `Ed25519`) JWT signing keys, 9 isolated per-schema hybrid ML-KEM-1024 Root KEKs (incl. `ECONOMY_KEK_FILE`) + `SQLITE_GAMETES_KEK_FILE`, ≥384-bit `STATS_HMAC_PEPPER`, NATS JetStream disk encryption key, per-schema DB credentials, NATS TLS/auth creds, SMTP credentials, and ephemeral Stage 5 bootstrap admin secret (purged after Stage 7). Soft-delete (`>= 90 days`) + purge protection mandatory; mounted strictly via `*_FILE` paths (`config.Secret`). | Private Endpoint in `snet-private-endpoints`; HTTPS TLS 1.3; Azure RBAC per-namespace AKS Workload Identity least privilege | [`ADR-0006`](ADR-0006-shared-configuration-library.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) |
| **Azure Blob Storage** | Private Encrypted Object / Artifact Store | Hosts two private Double-CMK + client-side `ppenc-stream1`-encrypted SQLite gamete artifact containers: **`egg-reserves`** (`egg_reserve_<character_uuid>.sqlite.enc` with Soft Delete, Cool/Archive tiering, and **zero auto-deletion** for `REPLAY_IMMUTABLE` female reappearance) and **`ejaculation-cohorts`** (`ejaculation_<event_uuid>.sqlite.enc` with post-evaluation TTL & instant DEK crypto-shredding). | Private Endpoint in `snet-private-endpoints`; `secureTransferRequired = true` (HTTPS TLS 1.3); per-UUID lease locking; zero `sysadmin` blob-data read | [`Concept §5.2`](../Concept.md#52-local-sqlite-in-simulation-microservices), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) |
| **Azure Container Registry (ACR)** | Private OCI Image Registry | Stores signed, Trivy-scanned, multi-arch **Linux-only** (`linux/amd64,linux/arm64`) `distroless/static` images tagged independently per microservice (`princesspink.azurecr.io/<service>:<VERSION>`). | Private Endpoint in `snet-private-endpoints`; HTTPS TLS 1.3; AKS Managed Identity pull; GitHub OIDC push | [`ADR-0008`](ADR-0008-multi-module-makefile-build-automation.md), [`ADR-0009`](ADR-0009-github-actions-ci-cd.md), [`ADR-0023`](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md) |
| **Azure Monitor, Log Analytics & Managed Prometheus (AMPLS)** | Managed Observability Backend | Long-term storage, dashboards, and alerting for OpenTelemetry traces, Prometheus metrics (strictly low-cardinality), and sanitized structured JSON `slog` container logs collected from `snet-observability`. | Azure Monitor Private Link Scope (`snet-private-endpoints`); HTTPS / OTLP TLS 1.3 | [`ADR-0003`](ADR-0003-shared-logging-library.md), [`ADR-0004`](ADR-0004-shared-opentelemetry-observability.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md) |
| **Microsoft Entra ID & Azure Resource Manager (`management.azure.com`)** | Cloud Identity & Control Plane | Federates AKS Workload Identities (`pod` → Azure PaaS), GitHub Actions keyless OIDC deployments, PostgreSQL Entra authentication, and the dedicated RG-scoped **`id-princesspink-sysadmin-<env>`** identity powering Technical System Administration (`azure-sdk-for-go` + sandboxed ephemeral `az` CLI Jobs). | HTTPS TLS 1.3; RG-scoped custom role (`PrincessPink Technical SysAdmin Operator`); explicit deny on IAM/VNet/NSG mutations and raw secret/blob reads | [`ADR-0009`](ADR-0009-github-actions-ci-cd.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0016`](ADR-0016-technical-system-administration.md) |
| **Private Operator Connectivity (Azure VPN / ExpressRoute / Bastion)** | Private Admin Access Plane | Exclusive network entry path for human `SYSTEM_ADMIN` operators reaching `admin.internal.princesspink.<env>` (`snet-sysadmin` Private ILB) and Private AKS API Server during setup or incident operations. | IPSec / ExpressRoute / Bastion TLS 1.3; zero public IP exposure on `snet-sysadmin` | [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0016`](ADR-0016-technical-system-administration.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md) |
| **Outbound Transactional SMTP / Email Relay** | External Messaging | Delivers single-use 256-bit `crypto/rand` email verification links (`REQUIRE_EMAIL_VERIFICATION`) and password-reset links initiated by `user-admin`. | Outbound STARTTLS / TLS 1.3 via controlled NAT Gateway / Azure Firewall; zero raw emails or tokens logged | [`ADR-0010`](ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md) |
| **GitHub & GitHub Actions (`ubuntu-latest`)** | Source Control & CI/CD | Hosts repository, issues/PR governance, and Linux-only CI/CD workflows (`ci.yml`, `release-service.yml`, `security.yml`) executing `Makefile` gates, JetBrains Qodana, `buf`, `govulncheck`, CodeQL, Trivy, multi-arch ACR pushes, and GitOps/Helm promotions via Azure OIDC. | HTTPS TLS 1.3; SHA-pinned third-party Actions; keyless OIDC Workload Identity Federation; zero `windows-latest`/`macos-latest` runners | [`ADR-0008`](ADR-0008-multi-module-makefile-build-automation.md), [`ADR-0009`](ADR-0009-github-actions-ci-cd.md), [`ADR-0014`](ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0023`](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md) |
| **Optional: Azure Service Bus** | Alternative Managed Event Broker | Optional cloud-managed replacement for in-cluster NATS JetStream (`snet-messaging`) if an operator prefers managed Azure messaging for domain events. | Private Endpoint in `snet-private-endpoints`; AMQP/HTTPS TLS 1.3 | [`Concept §3.4`](../Concept.md#34-inter-service-communication-patterns), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md) |

### 2.4 Explicitly Excluded External Dependencies

Open-source architecture clarity requires stating what the platform **deliberately excludes**:

- **Zero Third-Party Website Generators or CMS Stacks ([`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md)):** No Ghost, WordPress, Drupal, Strapi, or external static-site generator pipelines—`frontend-website` + `website-service` natively manage the 3 editable public pages, authenticated custom pages, and service-result portals in pure Go.
- **Zero Non-Go Application Runtimes ([`ADR-0011`](ADR-0011-go-as-sole-programming-language.md)):** No Python/R/SciPy analytics services, no Node.js/TypeScript SPA build chains, no JVM/Rust/C++ microservices. *(Upstream vendor CLI binaries such as `/usr/bin/az` in ephemeral sandboxed `sysadmin-azcli-runner` Jobs, `buf`, `trivy`, and `qodana` are external operational tools, never PrincessPink application code.)*
- **Zero Native Client Binaries or Windows/macOS Releases ([`ADR-0022`](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md), [`ADR-0023`](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)):** No desktop clients, mobile native apps, `.exe` installers, or macOS Mach-O binaries.
- **Zero Unauthenticated External CDNs / Tracking Beacons (`Concept §1.3`, `ADR-0013`):** All CSS, SVG assets, and lightweight progressive-enhancement scripts (HTMX) are self-hosted and versioned from same-origin `/static/*` under strict CSP (`default-src 'self'; script-src 'self'`, zero `unsafe-inline` scripts).

---

## 3. System Boundaries, Security Perimeter & Trust Zones

PrincessPink enforces **four explicit security and architectural boundaries** around its System Context.

### 3.1 Public Edge vs. Default-Deny Login Wall (6-Page Allow-List)

Every inbound HTTP request entering through Azure Front Door → `snet-ingress` → `frontend-gateway` crosses a **default-deny authentication boundary** ([`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md), [`docs/api/README.md` §3.1](../api/README.md#31-strict-6-page-public-allow-list-vs-default-deny-login-wall)):

- **Closed Public Surface (Exactly 6 Webpages):**
  1. **Landing Page** (`/`) — static `SYSTEM_ADMIN`-authored editorial page only (zero live or cached microservice widgets).
  2. **Imprint** (`/imprint`) — protected statutory operator identification (*Impressum*).
  3. **Privacy Policy** (`/privacy`) — protected GDPR/data-protection disclosure with revision and publication date.
  4. **Sign In** (`/auth/sign-in`) — email/password + TOTP/WebAuthn MFA authentication.
  5. **SignUp** (`/auth/sign-up`) — public self-registration strictly restricted to `RegistrationRole ∈ {PLAYER, SCIENTIST}` (structurally incapable of creating `GAME_MASTER` or `SYSTEM_ADMIN`).
  6. **Password Reset** (`/auth/password-reset`) — single-use 256-bit `crypto/rand` recovery flow with anti-enumeration responses.
- **Default-Deny Everywhere Else:** Any request outside those 6 routes (and their exact form `POST` / read-only `/static/*` theme assets) requires a verified Ed25519 JWT session, active non-banned status, and explicit RBAC permission—otherwise `frontend-gateway` redirects HTML browsers (`303`/`302` → `/auth/sign-in`) or rejects API/HTMX/WebSocket calls (`401 Unauthorized`) **without** touching backend services or waking Eco Modus tiers.
- **Zero Public Setup Surface ([`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md)):** `/setup` and `/install` never exist.

### 3.2 Browser-First WebSocket Boundaries (`ADR-0022`)

Every WebSocket in PrincessPink obeys the binary classification law codified in [`ADR-0022`](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md) and registered in [`docs/api/websockets/websocket-contracts-v1.md`](../api/websockets/websocket-contracts-v1.md):

1. **Class A — User-Facing WebSockets (`USER_FACING`):** Every browser-facing `wss://` endpoint (`wss://<host>/chat/ws` on `frontend-chat`, plus optional future `/sheets/ws`, `/gm/ws`, `/science/ws`, and private `/admin/system/ws`) **must pair 1:1 with a Go + Gin website/UI microservice counterpart (`frontend-*`)** delivering a complete, accessible browser UI/UX behind the login wall—using cookie-only auth (zero `?token=` query params), exact same-origin `Origin` anti-CSWSH checks, lightweight same-origin `/eco/status` HTTP preflight before dialing `new WebSocket(...)` (so `401`/`403` redirects and `503` Eco Modus wake banners render cleanly), and immediate closure (`1008`/`4401`) on `user.session.revoked`/`user.banned`. **Zero public WebSockets** are permitted on the 6 public webpages, and backend services (`chat-service`, `sim-*`, `stats-*`) never accept direct browser `wss://`.
2. **Class B — Non-User-Facing Internal Data-Transfer WebSockets (`INTERNAL_DATA_TRANSFER`):** Preferred internal transports remain **mTLS gRPC** (`libs/proto`) and **TLS 1.3 / mTLS NATS JetStream** (`snet-messaging`). Where a non-user-facing internal WebSocket is genuinely required between backend services, **no website counterpart or edge route is created**—the **asking (consuming) microservice** manages the WebSocket lifecycle directly inside private subnets over mandatory mTLS (`wss://` TLS 1.3).

### 3.3 Private Operator Boundary (`snet-sysadmin`)

Technical System Administration ([`ADR-0016`](ADR-0016-technical-system-administration.md)) sits behind an independent **strictly network-isolated perimeter** inside dedicated private subnet **`snet-sysadmin`** (#11 of the 14 workload subnets):

- Public Azure Front Door and `frontend-gateway` unconditionally return **`404 Not Found`** on `/admin/system` and `/admin/system/*` with zero route and zero Azure NSG / `NetworkPolicy` path into `snet-sysadmin`.
- Operators connect exclusively over private VPN Gateway, ExpressRoute, or Azure Bastion → Private Internal Load Balancer (`admin.internal.princesspink.<env>`) and must still authenticate as an MFA-verified `SYSTEM_ADMIN` with fresh `<= 5 min` MFA step-up + typed target confirmation for `HIGH_IMPACT_PROTECTED` actions.

### 3.4 Privacy, Redaction & Content-Safety Firewalls

- **Zero Direct DB Access in `snet-frontend`:** Frontend BFFs hold zero PostgreSQL roles and zero NSG/`NetworkPolicy` route to `snet-postgresql`.
- **De-Identified Statistics Firewall (`snet-statistics`, [`ADR-0015`](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)):** `stats-ingestor` strips all direct identifiers (emails, display names, character names, raw `character_uuid`s, genomes) into keyed `HMAC-SHA-384` hashes inside `stats.*`; table-scoped `stats_*_app` roles hold zero grants on any non-`stats.*` schema; `snet-statistics` has zero L3/L4 route back to `snet-simulation`, `snet-character-sheet`, or `snet-chat`; every query enforces **k-anonymity (`k >= 10`)** + complementary secondary suppression (placing `stats.*` biological aggregates outside GDPR Art. 4(1) personal data under Recital 26); and `/science/change-requests*` persists strictly de-identified, zero-PII literature-cited proposals without mutating live cohorts directly.
- **EU GDPR Data-Subject Rights, Crypto-Shredding & EU/EEA Residency (`snet-user-admin`, [`ADR-0025`](ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)):** `user-admin` (`GdprService`) enforces unbundled Art. 7 consent (`false` by default), Art. 8 boolean age-threshold attestation (never collecting real birthdates), per-user `hpke.MLKEM1024P384()`-wrapped `user_erasure_keys` crypto-shredding on Art. 17 erasure, zero-PII `audit_logs`, Art. 15/20 portable JSON exports (`72h` TTL, zero secrets/third-party PII), Art. 18 `SESSION_SCOPE_PRIVACY_ONLY` confinement on `/account/privacy*`, automated `gdpr-sweep` retention purging, and EU/EEA Azure region hosting targeting **`swedencentral`** (Sweden Central, paired backup `swedensouth`; fallback `germanywestcentral` / `westeurope` if needed).
- **Cross-Owner Lineage Redaction (`Concept §2.12`):** `character-registry.LineageService` projects non-owned relatives server-side via compile-time Protobuf `oneof` (`RedactedLineageNode`) strictly to **3 fields `(uuid, name, date_of_birth)`**—never fetching portraits or leaking owner identity, death dates, or clinical attributes.
- **Portrait Safety Firewall (`Concept §1.3`, [`ADR-0021`](ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md)):** `portrait-renderer` and `attr-portrait-traits` render strictly head-and-shoulders comic-art face portraits and structurally never receive `CHARACTER_BREAST_PROFILE` fields.
- **Strict 2-Character Adult Simulation & Consensual `0 DP` Gate (`Concept §2.10`, [`ADR-0020`](ADR-0020-character-desire-points-and-biological-recovery.md)):** Every reproduction simulation uses two scalar UUID fields (`male_character_id`, `female_character_id`, never an array), enforces adult age (`>= 18` simulated years for both characters), GM-only in-Group vs. mutual-owner off-group timeline-isolated `PLAYER_STANDALONE` authority, and unconditionally blocks initiation whenever either character has `0 DP` (`SATISFIED`) or male refractory lockout.

---

## 4. Cloud Infrastructure Strategy (Microsoft Azure AKS)

### 4.1 Runtime Platform Rationale: Why AKS + KEDA Over Serverless or Monolith

PrincessPink selects **Private Microsoft Azure Kubernetes Service (AKS)** combined with **AKS-managed KEDA** ([`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md)) over pure serverless (Azure Functions / Container Apps) or traditional VM deployments for five architectural reasons:

| Evaluation Criterion | Private Azure AKS + KEDA Eco Modus *(Selected)* | Pure Serverless (Azure Functions / Container Apps) | Bare VMs / Monolith |
| :--- | :--- | :--- | :--- |
| **1:1 Namespace-to-Private-Subnet Isolation (`ADR-0012`)** | Native Azure CNI per-namespace node pools/pod subnets + node taints + Azure NSGs + Cilium `NetworkPolicy` across all 14 subnets. | Limited fine-grained per-namespace subnet + pod-level mTLS/Cilium L7 policy enforcement across 35+ services. | High manual OS patching, drift, and weak per-service blast-radius isolation. |
| **Persistent Connections & Stateful Ticks** | Long-lived authenticated `wss://` chat connections (`frontend-chat`), steady `sim-clock` tick loops, and graceful `SIGTERM` drains work natively. | Function execution timeouts, awkward stateful WebSocket scaling, and brittle continuous-clock scheduling. | Works, but scales coarsely and wastes idle RAM/CPU across all subsystems. |
| **Embedded SQLite & Gamete Storage (`Concept §5.2`)** | Supports immutable read-only `.sqlite` mounts, `StatefulSet` + Azure Managed Disk PVCs (WAL), ephemeral NVMe/tmpfs ejaculation builds, and Blob lease hydration. | Ephemeral filesystems and restrictive disk/mount models conflict with WAL SQLite and large read-only reference datasets. | Harder reproducible image packaging and shard isolation. |
| **Idle Cost Efficiency (Serverless-Like Economics)** | **Eco Modus (`ADR-0018`)** scales Tiers `1–4B` to `0` replicas (and `minCount = 0` per-namespace node pools with Ephemeral OS Disks in `DEEP_ECO`), delivering **~65–80% idle compute savings** with `< 200 ms` pure-Go startup. | Native scale-to-zero, but suffers platform-imposed routing/networking constraints and higher per-request latency on 15+ parallel `attr-*` fan-outs. | Always-on 24/7 idle compute cost across all domains. |
| **Independent Per-Service Versioning (`Concept §3.5`)** | Each microservice deploys independently via SemVer ACR images (`<service>:<VERSION>`), Helm/GitOps, HPA, and PDBs. | Possible, but splits deployment, networking, and observability configuration across heterogeneous primitives. | Couples release cadences of 35+ biological and UI modules. |

### 4.2 14-Subnet Private Azure VNet Topology (1:1 Namespace-to-Subnet Isolation)

Per [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md) and [`ADR-0016`](ADR-0016-technical-system-administration.md), **services in the same Kubernetes namespace share the same private Azure VNet subnet, whereas services in different namespaces reside in different private subnets**, enforced simultaneously by Azure CNI dedicated node pools/pod subnets, node taints (`princesspink.io/namespace=<ns>:NoSchedule`), Kyverno/Gatekeeper admission policies, per-subnet Azure NSGs, and default-deny Kubernetes / Cilium `NetworkPolicy`.

```mermaid
flowchart TB
    Internet["Public Internet Browsers<br/>(HTTPS / wss TLS 1.3)"] --> AFD["Azure Front Door + WAF"]
    OpVPN["Private Operator VPN /<br/>ExpressRoute / Azure Bastion"] -->|"HTTPS TLS 1.3"| PrivILB["Private Internal LB<br/>(admin.internal.*)"]

    subgraph VNet["Azure Virtual Network (Private Cloud — 14 Isolated Subnets · Zero Plaintext Hops)"]
        S1["1. snet-ingress (NS: ingress)<br/>AKS Ingress / App Gateway for Containers"]
        S2["2. snet-frontend (NS: frontend · Private)<br/>frontend-gateway, frontend-website, frontend-science,<br/>frontend-sheets, frontend-gm, frontend-chat, portrait-renderer"]
        S3["3. snet-website (NS: website · Private)<br/>website-service"]
        S4["4. snet-user-admin (NS: user-admin · Private)<br/>user-admin"]
        S5["5. snet-chat (NS: chat · Private)<br/>chat-service, chat-world-registry"]
        S6["6. snet-character-sheet (NS: character-sheet · Private)<br/>character-registry, economy-service, sheet-aggregator, gamification-service, attr-*"]
        S7["7. snet-simulation (NS: simulation · Private)<br/>18 sim-* services + Read-Only/PVC SQLite"]
        S8["8. snet-statistics (NS: statistics · Private)<br/>stats-ingestor, stats-aggregator, 5 stats-* calculators"]
        S9["9. snet-messaging (NS: messaging · Private)<br/>NATS JetStream Cluster (9 Streams, R=3)"]
        S10["10. snet-observability (NS: observability · Private)<br/>OTel Collector, Prometheus, eco-orchestrator"]
        S11["11. snet-sysadmin (NS: sysadmin · Strictly Private)<br/>frontend-sysadmin, sysadmin-service, ephemeral sysadmin-azcli-runner Jobs"]
        S12["12. snet-aks-system (NS: kube-system · Private)<br/>CoreDNS, Cilium, cert-manager, CSI Driver, AKS KEDA"]
        S13["13. snet-postgresql (Delegated Private)<br/>Azure Database for PostgreSQL 19+ Flexible Server<br/>(9 encrypted schemas · CMK · sslmode=verify-full)"]
        S14["14. snet-private-endpoints (Private)<br/>Private Endpoints: Key Vault Premium, ACR, Blob Storage, AMPLS, opt. Service Bus"]
    end

    AFD -->|"TLS 1.3"| S1
    S1 -->|"TLS 1.3 / mTLS"| S2
    PrivILB -->|"TLS 1.3 / mTLS<br/>(Zero path from snet-ingress)"| S11

    S2 -->|"mTLS gRPC"| S3 & S4 & S5 & S6 & S7 & S8 & S10
    S3 -->|"mTLS gRPC"| S4 & S5 & S6 & S8
    S11 -->|"mTLS gRPC (Closed Ops)"| S3 & S4 & S5 & S7 & S8 & S10
    S3 & S4 & S5 & S6 & S7 & S8 & S11 -->|"PG TLS 1.3 verify-full"| S13
    S3 & S4 & S5 & S6 & S7 & S8 & S10 & S11 -->|"NATS TLS 1.3 / mTLS"| S9
    S12 -->|"mTLS ExternalPushScaler<br/>& NATS Scaler"| S10 & S9
    S1 & S2 & S3 & S4 & S5 & S6 & S7 & S8 & S9 & S10 & S11 -->|"HTTPS / OTLP TLS 1.3"| S14
```

| # | Private Subnet | K8s Namespace / Domain | Eco Modus Tier (`ADR-0018`) | Key Isolation Rules (`ADR-0012`, `ADR-0016`) |
| :-: | :--- | :--- | :--- | :--- |
| 1 | **`snet-ingress`** | `ingress` | Tier 0 (Always-On) | Sole bridge from Azure Front Door into `snet-frontend`; returns `404` on `/admin/system/*`; zero route to backend subnets or PostgreSQL. |
| 2 | **`snet-frontend`** | `frontend` | Tier 0 (`gateway`, `website`), Tier 1 (`science`), Tier 2 (`sheets`, `gm`, `portrait`), Tier 3 (`chat`) | Private/non-public; **zero route and zero credentials for `snet-postgresql` or `snet-sysadmin`**. |
| 3 | **`snet-website`** | `website` | Tier 0 (Always-On) | Owns `website.*` only; read-only summary gRPC fan-out into cached `service_result_snapshots`. |
| 4 | **`snet-user-admin`** | `user-admin` | Tier 0 (Always-On) | Owns `user_admin.*` only; authoritative Auth/RBAC/Group/Eco policy service; runs Stage 5 `user-admin bootstrap` Job. |
| 5 | **`snet-chat`** | `chat` | Tier 3 (`chat`, `minCount = 0` in `DEEP_ECO`) | Owns `chat.*` only; never accepts direct browser `wss://` (`ADR-0022`). |
| 6 | **`snet-character-sheet`** | `character-sheet` | Tier 2 (`gameplay-sheets`, `minCount = 0` in `DEEP_ECO`) | Sole DB writers `character-registry` (`character_registry.*`), `economy-service` (`economy.*`, Phase 3 `ADR-0026`), & `gamification-service` (`gamification.*`); `sheet-aggregator` & `attr-*` (incl. `attr-wallet-balance`) hold zero DB creds. |
| 7 | **`snet-simulation`** | `simulation` | Tier 4A / 4B-tick / 4B-burst (`minCount = 0` in `DEEP_ECO`) | `sim-clock` owns `sim_clock.*`; 17 `sim-*` services hold zero PG creds and access SQLite/Blob Private Endpoint + `character-registry` mTLS gRPC. |
| 8 | **`snet-statistics`** | `statistics` | Tier 1 (`statistics`, `minCount = 0` in `DEEP_ECO`) | Owns `stats.*` only (`stats_app`); **zero L3/L4 route to `snet-simulation`, `snet-character-sheet`, or `snet-chat`**. |
| 9 | **`snet-messaging`** | `messaging` | Tier 0 (Always-On) | In-cluster NATS JetStream (`R=3` in `staging`/`prod`); mandatory TLS 1.3 / mTLS on client, cluster, and leaf links. |
| 10 | **`snet-observability`** | `observability` | Tier 0 (Always-On) | OTel Collector, Prometheus, and pure-Go `eco-orchestrator` (zero PG creds, read-only K8s RBAC). |
| 11 | **`snet-sysadmin`** | `sysadmin` | Always-On tiny replica (`prod`); `0` idle `azcli` Jobs | **Strictly private** (Private ILB via VPN/ExpressRoute/Bastion); zero inbound from `snet-ingress`/`snet-frontend`; `sysadmin.*` schema only. |
| 12 | **`snet-aks-system`** | `kube-system` | Tier 0 (Always-On) | CoreDNS, Cilium, `cert-manager`, Secrets Store CSI Driver, AKS-managed KEDA operator. |
| 13 | **`snet-postgresql`** | Azure PaaS (Delegated) | Tier 0 (Always-On) | Azure Database for PostgreSQL 19+ Flexible Server (`Standard_D4ds_v5` prod launch baseline in `swedencentral` + Built-in PgBouncer + Premium SSD v2); public access disabled; **Azure Key Vault Premium** HSM-backed CMK Double Encryption; `sslmode=verify-full` + Entra ID. |
| 14 | **`snet-private-endpoints`** | Azure PaaS Private Endpoints | Tier 0 (Always-On) | Private Endpoints for Key Vault, ACR, Blob Storage (`egg-reserves`, `ejaculation-cohorts`), AMPLS, optional Azure Service Bus. |

*(Note: Alongside these **14 isolated PrincessPink workload subnets**, cloud VNet IaC provisions standard Azure platform subnets—such as `GatewaySubnet`, `AzureBastionSubnet`, and NAT/Azure Firewall egress—where operator VPN/Bastion and outbound SMTP/ARM egress are enabled.)*

### 4.3 End-to-End Encrypted Cloud Communication (`ADR-0012`)

Every network hop in `dev`, `staging`, and `prod` is encrypted; `libs/config` ([`ADR-0006`](ADR-0006-shared-configuration-library.md)) **fails fast at startup** if plaintext transport flags are supplied in any cloud environment:

| Traffic Hop | Protocol | Mandatory Cloud Encryption & Identity |
| :--- | :--- | :--- |
| Browser → Azure Front Door → `snet-ingress` → `snet-frontend` | HTTPS / `USER_FACING` `wss://` | TLS 1.3 externally + TLS 1.3 / mTLS re-encryption into `snet-frontend`; cookie-only auth + exact `Origin` check. |
| Private Operator VPN → Private ILB → `snet-sysadmin` | HTTPS / optional `wss://` | TLS 1.3 + `SYSTEM_ADMIN` MFA + fresh `<= 5 min` MFA step-up for Tier H actions. |
| Pod ↔ Pod (intra-subnet & cross-subnet) | gRPC/HTTP2 (or opt-in `INTERNAL_DATA_TRANSFER` `wss://`) | Mandatory **mTLS (TLS 1.3)** via `cert-manager` / Cilium SPIFFE certificates (`libs/proto/grpcutil`). |
| Microservices ↔ NATS JetStream (`snet-messaging`) | NATS JetStream | Mandatory **TLS 1.3 / mTLS** on client, cluster, and replication links + per-namespace NATS subject credentials (`*_FILE`). |
| Stateful Backend Pods / Jobs → PostgreSQL 19+ (`snet-postgresql`) | PostgreSQL Wire (`pgx/v5`) | Mandatory **TLS 1.3 (`sslmode=verify-full`)** + Entra ID or `SCRAM-SHA-256` per-schema least-privilege roles + `libs/crypto` column/field AEAD (`ADR-0024`). |
| Pods → OTel Collector / Prometheus (`snet-observability`) | OTLP/gRPC & internal `/metrics` | Mandatory **TLS 1.3 / mTLS** on internal management port `:9090` (never exposed on public ingress; zero `WithInsecure()`). |
| Pods → Azure PaaS (Key Vault, ACR, Blob, AMPLS, ARM) | HTTPS REST / CSI | **TLS 1.3** via Private Endpoints (`snet-private-endpoints`) and AKS Workload Identity Federation (controlled egress to `management.azure.com` for `snet-sysadmin`). |

### 4.4 Eco Modus: On-Demand Scale-to-Zero Strategy (`ADR-0018`)

To avoid paying 24/7 for 35+ microservices across idle research, chat, sheet, and simulation domains while preserving `0 ms` public latency and `ADR-0012` subnet isolation, AKS deploys **Eco Modus**:

- **Control Plane:** Pure-Go **`eco-orchestrator`** (`snet-observability`, zero DB credentials, read-only K8s RBAC) listens to `user-admin` active-role session presence events (`user.session.prewarming`, `user.session.started`, `user.session.ended`), `sim-clock` active-campaign signals (`running_group_clocks_count`), and `frontend-gateway` authenticated wake calls (`EnsureTierAwake`), pushing instant (`< 10 ms`) `StreamIsActive` updates to **AKS-managed KEDA** (`ExternalPushScaler` over mTLS) alongside KEDA's native encrypted **NATS JetStream scaler** for async workers.
- **Six Activation Tiers:**
  - **Tier 0 (`core`) — Always-On:** `ingress`, `frontend-gateway`, `frontend-website`, `website-service`, `user-admin`, NATS JetStream, observability + `eco-orchestrator`, AKS System + KEDA, PostgreSQL 19+, and tiny `sysadmin` pods in `prod` (`0` idle `azcli` Jobs).
  - **Tier 1 (`statistics`) — `0` Replicas When Idle:** `frontend-science` + 7 `stats-*` services wake on `SCIENTIST` sign-in (with pre-MFA pre-warming) or solo `stats-ingestor` high-water-mark backlog drain (`ECO_STATS_MAX_BACKLOG_LAG`).
  - **Tier 2 (`gameplay-sheets`) — `0` Replicas When Idle:** Sub-tier `2A` UI/all 54 `attr-*` (incl. `attr-wallet-balance`)/`sheet-aggregator`/`gamification-service` wakes on `PLAYER`/`GAME_MASTER` login; sub-tier `2B` `character-registry` and Phase 3 `economy-service` stay awake whenever `2A` or `simulation` runs.
  - **Tier 3 (`chat`) — `0` Replicas When Idle:** `frontend-chat`, `chat-service`, `chat-world-registry` wake on authenticated `/chat/*` or `wss://` demand and sleep 10 min after the last socket disconnects.
  - **Tier 4A (`simulation-control`) & 4B (`simulation-workers`) — `0` Replicas When Idle:** When `running_group_clocks_count == 0` and no `SIMULATION_RUN` is active, all 18 `sim-*` services sleep at `0`; while a campaign runs overnight, only `sim-clock`, 5 `4B-tick` services, and `character-registry` run while 10 `4B-burst` gamete services stay at `0` between encounters!
- **Three Operator Profiles (`ECO_MODE_PROFILE`, controlled via MFA-audited `SYSTEM_ADMIN` console):**
  - **`OFF`:** All tiers always on (`0 s` wake; load testing / peak events / `ENVIRONMENT=local` default).
  - **`BALANCED`:** Pod scale-to-zero (`<= 10 s` warm-node wake on anchor VMs, `<= 90 s` cold VM on selective `minCount = 0` pools; ~40–60% on-demand compute savings).
  - **`DEEP_ECO`:** `minCount = 0` on all four on-demand private-subnet node pools (`np-statistics`, `np-simulation`, `np-character-sheet`, `np-chat`) using Azure **Ephemeral OS Disks** (~65–80% idle compute savings on those on-demand workload tiers while Tier 0 stays on compact right-sized anchor nodes; `<= 90 s` p95 full cold-VM wake).
- **Safe Scale-Down Contract:** Every service implements fast `startupProbe` (`/readyz` `periodSeconds: 1`), low `pgxpool` `MinConns`, `terminationGracePeriodSeconds: 60` `SIGTERM` drain, `CloseGoingAway (1001)` for WebSockets, NATS consumer drain, and `PRAGMA wal_checkpoint(TRUNCATE)` + Azure Blob lease flushing for writable Egg-Reserve SQLite files.

### 4.5 Zero-to-Production Setup & Idempotent First-Run Bootstrap (`ADR-0017`)

Fresh AKS cloud environments initialize through the **9-stage (Stages 0–8) deterministic setup pipeline** documented in [`docs/SETUP.md`](../SETUP.md) and [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md):

1. **Zero Cross-Subnet "God-Mode" Pod:** Each stateful microservice ships pure-Go `<service> migrate` and `<service> bootstrap` subcommands inside its own `distroless/static` Linux image and runs them as short-lived Kubernetes `Job`s (Helm/GitOps hooks) strictly inside its own private subnet using separate `<schema>_migrator` (DDL Jobs only) and `<schema>_app` (DML pods only) PostgreSQL roles.
2. **Sealed One-Time `SYSTEM_ADMIN` Ceremony (Stages 5 & 7):** `user-admin bootstrap` inserts the initial exclusive `SYSTEM_ADMIN` and irreversibly seals `user_admin.system_state (id = 1)` inside a `SERIALIZABLE` transaction. First sign-in enforces `BOOTSTRAP_ONBOARDING_ONLY` password rotation + mandatory TOTP/WebAuthn MFA enrollment before unlocking `/admin/*`, followed by purging `BOOTSTRAP_ADMIN_PASSWORD` from Key Vault, publishing real legal Imprint/Privacy/Landing pages, and nominating the first `GAME_MASTER` (`active_gm_count == 0`).
3. **Pre-Cutover Automated Gate (Stage 8):** Azure Front Door stays in pre-launch hold until `setup-verify` confirms `/healthz`/`/readyz`, PostgreSQL 19+ `verify-full`, active `<schema>.encryption_keys`, PQ Hybrid TLS 1.3, sealed `system_state`, non-placeholder legal pages (`staging`/`prod`), the exact 6-page public allow-list, default-deny login wall, `404` on public `/admin/system/*`, and zero plaintext hops.

### 4.6 Linux-Only Container Packaging & CI/CD Promotion (`ADR-0009`, `ADR-0023`)

- **Static Linux Containers Only:** Multi-stage `Dockerfile` builds compile `CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} -trimpath -ldflags "-s -w ..."` binaries (`linux/amd64`, `linux/arm64`) into `gcr.io/distroless/static-debian13:nonroot` with read-only root filesystems and dropped Linux capabilities. Pure-Go SQLite (`modernc.org/sqlite`) preserves `CGO_ENABLED=0`.
- **Change-Aware Linux CI/CD (`.github/workflows/`):** All pipelines execute exclusively on `ubuntu-latest` invoking root `Makefile` targets (`make fmt-check`, `goimports-check`, `vet`, `lint`, `gosec`, `doc`, `test-race`, `test-cover`, `test-sim`, `test-integration`, `vuln`, `proto-lint`, `proto-breaking`, plus `JetBrains/qodana-action` and `Trivy`).
- **Independent Service Promotion:** Creating an annotated Git tag `<service>/v<MAJOR.MINOR.PATCH>` (`make tag SERVICE=<service>`) triggers `release-service.yml` → Trivy scan → keyless Azure OIDC push to ACR → GitOps/Helm promotion across `dev` → `staging` → `prod` with GitHub Environment approval gates.

---

## 5. Local Linux Development & Orchestration Strategy (`Makefile` + Docker Compose)

### 5.1 Linux-Only Execution Requirement Across Dev, Test & Prod (`ADR-0023`)

PrincessPink builds, tests, publishes, and runs **Linux binaries exclusively** (`GOOS=linux`, `CGO_ENABLED=0`, `linux/amd64` and `linux/arm64`) across Development, Testing, and Production:

- **Native Linux** is the primary contributor workstation environment.
- **Windows and macOS Contributors** must run builds, tests, and local stacks inside a **Linux execution environment**—a **Linux Dev Container** (Docker), a **Linux VM**, or **Windows WSL2** running Linux—guaranteeing 100% OS parity on `SIGTERM` graceful drain, `0600` `.local/secrets/` permissions, case-sensitive canonical SQLite paths, Testcontainers networking, and the Go race detector.
- **Mechanical Guardrails in Root [`Makefile`](../../Makefile):** `GOOS := linux` is pinned (parse-time error if overridden to `windows`/`darwin`), `PLATFORMS` rejects any non-`linux/*` platform, and `require-linux-host` fails fast if `make test*` or `make bench` is invoked on a non-Linux OS.

### 5.2 Why Docker Compose + Root `Makefile` (Over Tilt / Skaffold / Mandatory Local K8s)

| Local Orchestration Approach | Role in PrincessPink | Architectural Rationale |
| :--- | :--- | :--- |
| **Root GNU `Makefile` + Docker Compose (`compose.yaml`)** | **Primary Standard (Phases 1–5)** | Zero extra third-party orchestrators required beyond Go 1.27.5+, GNU `make`, Bash, and Docker Engine + Compose (`ADR-0008`). Starts PostgreSQL 19+ (`postgres:19-alpine`), disk-encrypted NATS JetStream, local SQLite volumes, and selected Go microservices in seconds with low RAM usage and exact local-to-CI command parity (`make dev-up`, `make setup-local`, `make setup-verify`, `make check`, `make test-integration`). |
| **Native `go run` / `make build SERVICE=<svc>` Against Compose Infra** | **Fast Inner Loop (Phases 1–4)** | Contributors run only PostgreSQL 19+ and NATS in Docker Compose while executing and debugging the single microservice under development directly on Linux (or in JetBrains GoLand with Delve/profiler), getting sub-second compile/test cycles without container rebuilds. |
| **Optional `kind` / `k3d` Local Kubernetes** | **Optional Cloud-Parity Validation (Phase 5)** | Used specifically when authoring or testing Helm/Kustomize charts, Cilium `NetworkPolicy`, `cert-manager` mTLS, KEDA `ScaledObject`s, or ephemeral `sysadmin-azcli-runner` Jobs—never mandated for everyday Go feature development. |
| **Tilt / Skaffold** | **Not Mandated (Optional Personal Choice)** | Requiring Tilt or Skaffold forces every open-source contributor to maintain extra cluster-sync config (`Tiltfile`/`skaffold.yaml`) and a heavy local K8s cluster even during Phase 1–3 Go service development. Keeping `Makefile` + `compose.yaml` canonical ensures zero-friction onboarding while not blocking contributors who optionally wrap Compose/Helm locally. |

### 5.3 Local Development Stack Topology

```mermaid
flowchart TB
    DevHost["Linux Workstation / Linux Dev Container / WSL2 Linux<br/>Go 1.27+ · GNU make · Docker Engine + Compose · GoLand / CLI"]

    subgraph CLI["Root Makefile Control Plane (ADR-0008, ADR-0023)"]
        M1["make dev-up / make dev-down<br/>(Docker Compose lifecycle)"]
        M2["make setup-local / make setup-verify /<br/>make setup-reset-local (ADR-0017)"]
        M3["make build / test-race / test-sim /<br/>test-integration / check / doc / qodana<br/>[MODULE=<path> | SERVICE=<name>]"]
        M4["make proto-lint / proto-breaking /<br/>proto-gen / proto-gen-check / docker-build / docker-scan"]
    end

    subgraph LocalFiles["Local Host Workspace & Untracked Dev State"]
        Work["Standalone libs/* + services/* Go modules<br/>(Optional gitignored local go.work; bin/)"]
        Secrets[".local/secrets/* (gitignored, 0600)<br/>Synthetic ML-DSA-65 JWT key, per-schema KEKs,<br/>HMAC-SHA-384 pepper, NATS key (*_FILE)"]
        RefDB["Versioned Read-Only Reference .sqlite<br/>(ML-DSA-65 + SHA-384 verified, mode=ro)"]
    end

    subgraph ComposeNet["Docker Compose Local Linux Network (compose.yaml — Incremental Profiles)"]
        PG19["postgres:19-alpine<br/>9 column-/field-encrypted schemas + migrator/app roles<br/>(uuidv7(), RETURNING OLD/NEW, REPACK CONCURRENTLY)"]
        NATS["nats:2-alpine (-js, AES-256 disk enc)<br/>9 JetStream streams + ECO_STATE KV"]
        GameteVol["Docker Named Volumes<br/>egg-reserves & ejaculation-cohorts<br/>(sqlitevfs + ppenc-stream1 local parity)"]
        Svcs["Selected PrincessPink Microservices<br/>(127.0.0.1 loopback binding;<br/>--profile core|gameplay|sim|stats|obs)"]
        Obs["Optional Observability Profile<br/>OTel Collector + Jaeger + Prometheus"]
    end

    DevHost --> M1 & M2 & M3 & M4
    M1 --> ComposeNet
    M2 --> Secrets & PG19 & NATS & Svcs
    M3 --> Work
    Work -->|"Optional direct GoLand/CLI run<br/>against Compose PG19 + NATS"| PG19 & NATS
    Secrets -->|"Mounted *_FILE"| Svcs
    RefDB -->|"Mounted :ro"| Svcs
    Svcs --> PG19 & NATS & GameteVol
    Svcs -.->|"Optional OTLP/metrics"| Obs
```

### 5.4 `Makefile` Orchestration & Incremental Compose Profiles

Because PrincessPink grows from 1 backend service in Phase 1 (`user-admin`) to 35+ microservices by Phase 4–5, launching every container simultaneously on a laptop would waste memory and slow onboarding. Root `Makefile` + `compose.yaml` solve this cleanly using **single-module `MODULE=<path>` / single-service `SERVICE=<name>` scoping** and **Docker Compose profiles**:

#### Standard Local Developer Lifecycle (`Makefile`)

| Workflow Stage | Command(s) | Available Phase | What It Orchestrates |
| :--- | :--- | :---: | :--- |
| **Discover & Install Tooling** | `make help`<br>`make tools` | **Phase 0+** | Displays self-documented targets; installs `goimports`, `golangci-lint` v2, `gosec`, `govulncheck`, and `buf`. |
| **Optional Local Workspace** | `make work-use`<br>`make work-sync` | **Phase 1+** | Optionally initializes/updates a local gitignored `go.work` across `libs/*/go.mod` and `services/*/go.mod` (CI runs `GOWORK=off`). |
| **Start Local Backing Stack** | `make dev-up`<br>*(or `COMPOSE_PROFILES=core,gameplay make dev-up`)* | **Phase 1+** | Starts `postgres:19-alpine`, disk-encrypted NATS JetStream, local gamete volumes, and active Compose profile services via `docker compose up -d`. |
| **Idempotent Local Bootstrap** | `make setup-local` | **Phase 1+** | Generates untracked `.local/secrets/*` (`0600`, incl. per-schema KEKs & `ML-DSA-65` JWT key), creates PostgreSQL 19+ schemas & `<schema>_migrator`/`_app` roles, initializes JetStream streams, and executes implemented `<svc> migrate` + `<svc> bootstrap` subcommands (safe to re-run repeatedly). |
| **Verify Setup & Security Gates** | `make setup-verify` | **Phase 1+** | Runs incremental Stage 8 assertions locally: Phase 1 verifies `/healthz`/`/readyz`, PG 19+ baseline, active `<schema>.encryption_keys`, sealed `user_admin.system_state`, `BootstrapSystemAdmin` replay rejection & `REGISTRATION_PRIVILEGE_REJECTED`; Phase 2+ adds the strict 6-page allow-list, login wall, and `404` on public `/admin/system/*`. |
| **Scoped Build & Fast Test Loop** | `make build SERVICE=<svc>`<br>`make test-race SERVICE=<svc>` | **Phase 1+** | Compiles static Linux binary (`GOOS=linux CGO_ENABLED=0`) into `bin/<svc>` with embedded `VERSION` `-ldflags`, and runs race-enabled Linux unit & `Example*` tests (`-race -count=1`). |
| **Full Quality & Contract Gate** | `GOWORK=off make check`<br>`make doc`<br>`make qodana`<br>`make proto-lint && make proto-breaking && make proto-gen-check` | **Phase 0–1+** | Runs `fmt-check`, `goimports-check`, `vet`, `lint` (`.golangci.yml` + `ADR-0014`), `gosec`, `test-gate`, `vuln`, `go doc -all -ex`, JetBrains Qodana (`qodana.yaml` with `bootstrap: make deps`), and `buf` Protobuf lint/breaking/clean-diff checks. |
| **Scientific & Integration Suites** | `make test-sim`<br>`make test-integration` | **Phase 1–3+** | Runs fixed-seed cohort tests (`-tags=simulation`) and Testcontainers integration tests (`-tags=integration` spinning isolated `postgres:19-alpine` & NATS containers). |
| **Container Build & CVE Scan** | `make docker-build SERVICE=<svc>`<br>`make docker-scan SERVICE=<svc>` | **Phase 1+** | Builds versioned Linux `distroless/static` OCI image and scans with Trivy (`HIGH,CRITICAL` fail gate). |
| **Clean Reset / Shutdown** | `make dev-down`<br>`make setup-reset-local` | **Phase 1+** | Stops Compose stack preserving volumes (`dev-down`), or wipes local Compose volumes & `.local/` strictly under `ENVIRONMENT=local` to test clean first-run bootstrap (`setup-reset-local`). |

#### Incremental Docker Compose Profiles (`compose.yaml`, Phases 1–5)

*(Root [`compose.yaml`](../../compose.yaml) and [`deploy/local/README.md`](../../deploy/local/README.md) are active as of Wave 1B `P1-09` / `#109` for the default base infrastructure stack and opt-in `observability` profile; higher-level service profiles activate incrementally across Wave 1C and Phases 2–5.)*

| Compose Profile | Status / Target Phase | Containers Started | Use Case |
| :--- | :---: | :--- | :--- |
| **`infra`** *(default base)* | **Active (Phase 1 `P1-09`)** | `postgres:19-alpine` (least-privilege `user_admin` roles), `nats` (JetStream AES-256 disk enc) + `nats-init` (`USERS_GOVERNANCE`) | Fastest GoLand/CLI inner loop: run infra in Docker (`make dev-up`), run target Go service natively on Linux. |
| **`observability`** *(opt-in)* | **Active (Phase 1 `P1-09`)** | OpenTelemetry Collector (`127.0.0.1:4317`/`4318`) & Prometheus (`127.0.0.1:9091`) *(optional Jaeger / `eco-orchestrator` in later phases)* | Local trace/metric inspection (`COMPOSE_PROFILES=observability make dev-up`) and Eco Modus event debugging. |
| **`core`** | Planned (Phase 1 Wave 1C–Phase 2) | `infra` + `user-admin`, `website-service`, `frontend-gateway`, `frontend-website` | Auth, 6-page allow-list, static website, and user governance testing. |
| **`gameplay`** | Planned (Phase 2) | `core` + `character-registry`, `sheet-aggregator`, core `attr-*`, `portrait-renderer`, `frontend-sheets`, `frontend-gm` *(plus `gamification-service` in Phase 4)* | Character sheet, lineage tree, transfer, and (Phase 4+) progression workflows. |
| **`chat`** | Planned (Phase 2) | `core` + `chat-world-registry`, `chat-service`, `frontend-chat` | World/Group/DM WebSocket (`wss://`) and server-selection workflows. |
| **`simulation`** | Planned (Phase 3–4) | `gameplay` + `sim-*` services + read-only reference `.sqlite` & gamete volumes | Full end-to-end biological reproduction, gestation, prenatal loss, and aging testing. |
| **`statistics`** | Planned (Phase 4) | `core` + `stats-ingestor`, `stats-aggregator`, 5 `stats-*`, `frontend-science` | Biology Scientist Observatory, CQRS de-identification, and `k >= 10` testing. |
| **`sysadmin`** | Planned (Phase 5) | `core` + `frontend-sysadmin` (`127.0.0.1` loopback), `sysadmin-service` (`SYSADMIN_AZURE_PROVIDER=local_mock`) | Private technical operations console testing without touching cloud Azure subscriptions. |

### 5.5 Local vs. Cloud Environment Parity Matrix

Aligned with [`docs/SETUP.md` §3.3](../SETUP.md#33-local-vs-cloud-environment-policy-comparison) and [`ADR-0006`](ADR-0006-shared-configuration-library.md):

| Dimension | Local Linux (`ENVIRONMENT=local`) | Cloud Dev (`ENVIRONMENT=dev`) | Cloud Staging & Prod (`staging` / `prod`) |
| :--- | :--- | :--- | :--- |
| **Binaries & Containers (`ADR-0023`)** | Linux ELF (`linux/amd64` / `linux/arm64`) | Linux `distroless/static` on Linux AKS | Linux `distroless/static` on Linux AKS |
| **Orchestration** | Root `Makefile` + Docker Compose (`compose.yaml`) | Private AKS + Terraform/Bicep + Helm/GitOps | Private AKS + Terraform/Bicep + Helm/GitOps |
| **Network Isolation** | Local Docker bridge / `127.0.0.1` loopback | 14 private Azure VNet subnets (`ADR-0012`) | 14 private Azure VNet subnets + Private ILB (`ADR-0012`, `ADR-0016`) |
| **Internal Transport Encryption** | Optional local dev-CA TLS + active `libs/crypto` column/field AEAD | Mandatory **PQ Hybrid TLS 1.3 / mTLS** (`TLS_PQ_REQUIRED=true` fail-fast) | Mandatory **PQ Hybrid TLS 1.3 / mTLS** (`TLS_PQ_REQUIRED=true`, `ML-DSA-65`/`87` PKI) |
| **PostgreSQL 19+ Security** | Local `postgres:19-alpine`, 9 encrypted schemas & dual roles | `sslmode=verify-full` + Private Subnet + Key Vault Premium CMK Double Encryption | `sslmode=verify-full` + Entra ID + **Azure Key Vault Premium** HSM-backed CMK + Built-in PgBouncer + Zone-Redundant HA + PITR (optional Confidential VMs where supported) |
| **Secret & KEK Delivery (`*_FILE`)** | Untracked `.local/secrets/*` (`0600`) | **Azure Key Vault Premium** + Secrets Store CSI | **Azure Key Vault Premium** (FIPS 140-3 L3 HSM keys, purge-protected) + Secrets Store CSI + auto-rotation |
| **SysAdmin Azure Provider (`ADR-0016`)** | `local_mock` (blocks cloud Azure calls) | Dedicated `id-princesspink-sysadmin-dev` | Dedicated `id-princesspink-sysadmin-{staging,prod}` + dual approval (`prod`) |
| **Eco Modus Profile (`ADR-0018`)** | `OFF` default (testable with mock/Compose) | `DEEP_ECO` (`minCount = 0` pools) | `BALANCED` or `DEEP_ECO` (operator-selectable) |
| **Cloud MFA & Legal Cutover Gates** | Configurable (`false` allowed for dev speed) | `REQUIRE_ADMIN_MFA=true`, password rotation mandatory | Mandatory MFA (`ADMIN`/`GM`/`SCIENTIST`), email verification, non-placeholder `/imprint` & `/privacy`, `STATS_MIN_COHORT_K >= 10` |

---

## 6. Cross-Cutting Architectural Quality Matrix

Every system boundary and infrastructure decision maps directly to enforceable engineering gates:

| Quality Attribute | Architectural Enforcement Mechanism | Primary Verification Gate(s) | Governing Spec / ADR |
| :--- | :--- | :--- | :--- |
| **Zero-Trust Quantum-Safe Security & Privacy** | 14 private VNet subnets, NSGs, default-deny `NetworkPolicy`, mandatory **PQ Hybrid TLS 1.3 / mTLS** (`libs/config` fail-fast), **Double CMK Disk Encryption at Rest**, **`libs/crypto` column-/field-level AEAD + `HMAC-SHA-384` blind indexes + `sqlitevfs`**, 6-page allow-list, Argon2id+AEAD, `ML-DSA-65` JWTs, immediate `user.session.revoked`, `k >= 10` stats isolation, 3-field lineage redaction. | Stage 8 `setup-verify`, `make test-integration`, `gosec`, `govulncheck`, Trivy, CodeQL | [`ADR-0010`](ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0015`](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0016`](ADR-0016-technical-system-administration.md), [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) |
| **Content & Child Safety** | Zero-violence/zero-nudity content filters, schema-driven clinical attributes, head-and-shoulders-only `portrait-renderer` isolation, hard `PRE_PUBERTAL` & adult-age (`>= 18`) locks (`0/0 DP`, `0 mL`, zero minor attraction math), zero unmoderated image uploads. | Unit/contract tests, HTML sanitizer (`bluemonday`) tests, PR review checklist | [`Concept §1.3`](../Concept.md#13-non-negotiable-content--safety-principles), [`ADR-0020`](ADR-0020-character-desire-points-and-biological-recovery.md), [`ADR-0021`](ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md) |
| **Scientific Reproducibility** | Explicit seeded PRNGs `(group_id, sim_tick, event_id)`, `ML-DSA-65` + `SHA-384`-verified read-only SQLite reference datasets, `service_version` stamping on outputs/events, immutable encrypted `CHARACTER_ATTRIBUTE_HISTORY`. | `make test-sim` (`//go:build simulation` fixed-seed cohorts), Stage 4 signature & checksum validation | [`Concept §4.4, §5.2`](../Concept.md#44-scientific-simulation-engine-microservices), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) |
| **Browser-First Accessibility** | Pure-Go Gin + HTML/HTMX + inline SVG UIs, WCAG 2.1 AA ARIA regions, strict CSP (`script-src 'self'`), 1:1 paired UI counterparts for all `USER_FACING` WebSockets. | OpenAPI/WebSocket registry review, `frontend-*` integration tests | [`ADR-0011`](ADR-0011-go-as-sole-programming-language.md), [`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0022`](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md) |
| **Independent Evolvability** | Per-service `go.mod`, `VERSION`, SemVer `<service>/v<VERSION>` tags, `internal/` isolation, 9 isolated PG schemas (zero cross-schema FKs), `buf breaking` contract checks. | `make proto-lint`, `make proto-breaking`, `make versions`, change-aware `ci.yml` | [`ADR-0005`](ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0008`](ADR-0008-multi-module-makefile-build-automation.md), [`ADR-0009`](ADR-0009-github-actions-ci-cd.md), [`data-models.md`](../domain/data-models.md) |
| **Cost & Energy Efficiency** | Pure-Go `< 200 ms` binaries + Eco Modus KEDA `ExternalPushScaler` + `minCount = 0` Ephemeral OS Disk node pools + durable NATS catch-up + `SIGTERM` SQLite WAL flush. | Cold-start SLO tests (`<= 10 s` warm / `<= 90 s` cold), drain & catch-up integration tests | [`ADR-0011`](ADR-0011-go-as-sole-programming-language.md), [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0023`](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md) |
| **Compulsory Documentation** | SPDX BSD-3-Clause headers, package `doc.go`, Go doc comments, runnable `Example*` tests, `.proto` `COMMENTS`, per-module `README.md` & `CHANGELOG.md`. | `make check`, `make doc`, `make qodana`, `make proto-lint` | [`ADR-0014`](ADR-0014-compulsory-go-and-open-source-source-code-documentation.md) |

---

> **Next Level:** To zoom inside the PrincessPink Software System box across **Containers (Level 2)**, **Components (Level 3)**, and **Code (Level 4)**, continue to **[`docs/architecture/c4-model.md`](c4-model.md)**.
