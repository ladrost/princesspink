# PrincessPink — C4 Architecture Model (Levels 1–4)

- **Status:** Authoritative Specification *(Phase 0 Complete — Gate 2 / Issue `#49`, Reconciled via Phase 0 Exit Audit `#54`, Amended `2026-12-05` via `#128` / `P1-81` for PG 19+ & [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), Amended `2026-12-26` for the Love Pound In-Game Economy `economy-service` / `economy.*` / `attr-wallet-balance` per [`ADR-0026`](ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md), Amended `2027-01-02` for fractioned character life segments, fixed-`T_sim` non-aging standalone runs & irreversible post-death gap decisions per [`ADR-0027`](ADR-0027-fractioned-character-life-segments-and-standalone-timeline-semantics.md); Wave 1B `P1-09` [`#109`], `libs/crypto` `P1-20` [`#131`] & PQ TLS/PG 19+ Hardening `P1-21` [`#132`] Reconciled `2026-12-06`)*
- **Last Updated:** 2027-01-02
- **License:** [BSD-3-Clause](../../LICENSE)
- **Companion System Context & Infrastructure Strategy:** [`docs/architecture/system-context.md`](system-context.md)
- **Authoritative References:** [`docs/Concept.md`](../Concept.md), [`docs/domain/data-models.md`](../domain/data-models.md), [`docs/api/README.md`](../api/README.md), [`docs/api/websockets/websocket-contracts-v1.md`](../api/websockets/websocket-contracts-v1.md), [`docs/SETUP.md`](../SETUP.md), [`docs/ROADMAP.md`](../ROADMAP.md), [`AGENTS.md`](../../AGENTS.md), [`ADR-0001`](ADR-0001-minimum-postgresql-version.md)–[`ADR-0027`](ADR-0027-fractioned-character-life-segments-and-standalone-timeline-semantics.md)

---

## Table of Contents

- [1. How PrincessPink Uses the C4 Model](#1-how-princesspink-uses-the-c4-model)
- [2. Level 1 — System Context](#2-level-1--system-context)
- [3. Level 2 — Containers (Microservices, Web Applications & Data Stores)](#3-level-2--containers-microservices-web-applications--data-stores)
  - [3.1 Master C4 Level 2 Container Diagram](#31-master-c4-level-2-container-diagram)
  - [3.2 Complete Container Catalog by Domain](#32-complete-container-catalog-by-domain)
  - [3.3 Inter-Container Communication & Transactional Event Streams](#33-inter-container-communication--transactional-event-streams)
  - [3.4 WebSocket Classification Boundaries (`ADR-0022`)](#34-websocket-classification-boundaries-adr-0022)
  - [3.5 Dynamic Level 2 Flows: Eco Modus Activation & First-Run Setup (`ADR-0017`, `ADR-0018`)](#35-dynamic-level-2-flows-eco-modus-activation--first-run-setup-adr-0017-adr-0018)
- [4. Level 3 — Components (Internal Structure of Representative Containers)](#4-level-3--components-internal-structure-of-representative-containers)
  - [4.1 Canonical Go 1.27+ Microservice Anatomy](#41-canonical-go-127-microservice-anatomy)
  - [4.2 Component Diagram: `frontend-gateway` (6-Page Edge, Login Wall & Eco Wake Gate)](#42-component-diagram-frontend-gateway-6-page-edge-login-wall--eco-wake-gate)
  - [4.3 Component Diagram: `user-admin` (Identity, 4-Role Governance, Groups & Sealed Setup)](#43-component-diagram-user-admin-identity-4-role-governance-groups--sealed-setup)
  - [4.4 Component Diagram: `character-registry` & `sheet-aggregator` (Temporal Ledger, Lineage ACL & Attribute Fan-Out)](#44-component-diagram-character-registry--sheet-aggregator-temporal-ledger-lineage-acl--attribute-fan-out)
  - [4.5 Component Diagram: Simulation Pipeline & Gamete SQLite Engine (`sim-*`)](#45-component-diagram-simulation-pipeline--gamete-sqlite-engine-sim-)
  - [4.6 Component Diagram: Biology Statistics CQRS (`stats-*`) & Private Technical SysAdmin (`sysadmin-service`)](#46-component-diagram-biology-statistics-cqrs-stats---private-technical-sysadmin-sysadmin-service)
- [5. Level 4 — Code (Go Workspace, Interfaces, Contracts & Physical Schemas)](#5-level-4--code-go-workspace-interfaces-contracts--physical-schemas)
  - [5.1 Open-Source C4 Level 4 Principle (Live Contracts Over Stale Diagrams)](#51-open-source-c4-level-4-principle-live-contracts-over-stale-diagrams)
  - [5.2 Multi-Module Go 1.27.5+ Repository Layout (Optional Local `go.work`)](#52-multi-module-go-1275-repository-layout-optional-local-gowork)
  - [5.3 Representative Code-Level Contracts & Interfaces (`libs/*` & Core Services)](#53-representative-code-level-contracts--interfaces-libs--core-services)
  - [5.4 Direct Mapping to Authoritative Code, API & Schema Artifacts](#54-direct-mapping-to-authoritative-code-api--schema-artifacts)
- [6. Architecture Documentation Maintenance & Evolution Rules](#6-architecture-documentation-maintenance--evolution-rules)

---

## 1. How PrincessPink Uses the C4 Model

The **C4 model** (created by Simon Brown) organizes software architecture into **four hierarchical zoom levels**—like zooming into a map—so every reader can view the exact level of abstraction they need without drowning in detail:

| C4 Level | Abstraction | Primary Audience | What It Answers in PrincessPink |
| :---: | :--- | :--- | :--- |
| **Level 1** | **System Context** | Stakeholders, biology researchers, security reviewers, newcomers | Who uses PrincessPink, what sits inside vs. outside the system boundary, and which external cloud/delivery systems it relies on. *(Expanded in [`system-context.md`](system-context.md).)* |
| **Level 2** | **Containers** | Software architects, backend/frontend Go engineers, SRE/AKS operators | Which separately runnable Go microservices, web frontends, message brokers, PostgreSQL 19+ schemas, and encrypted SQLite stores exist, how they communicate (PQ Hybrid HTTPS, `wss://`, mTLS gRPC, NATS JetStream), and which private subnet and Eco Modus tier each inhabits. |
| **Level 3** | **Components** | Microservice developers, code reviewers, AI coding agents | How representative PrincessPink microservices decompose internally into Go packages, domain services, anti-corruption layers, locks, outboxes, and adapters. |
| **Level 4** | **Code** | Contributors implementing Phase 1–5 Go modules and schemas | How components map directly to standalone `libs/*` / `services/*` Go modules (`GOWORK=off` in CI; optional local `go.work`), `libs/*` shared interfaces (incl. `libs/crypto`), Protobuf contracts (`libs/proto`), ≥3NF acyclic encrypted PostgreSQL 19+/SQLite schemas (`docs/domain/data-models.md`), and IDE-generated views (GoLand / `go doc`). |

**Notation Convention:** In C4 terminology, a **Container** is any separately runnable application, microservice, web app, broker, or data store (not solely a Docker/OCI container—though every PrincessPink Go service is also packaged as a static Linux `distroless/static` OCI container per [`ADR-0023`](ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)). Every diagram below uses standard Mermaid syntax for universal GitHub, GoLand, and Markdown rendering with explicit C4 stereotypes (`[Person]`, `[Software System]`, `[External System]`, `[Container]`, `[Component]`).

---

## 2. Level 1 — System Context

At **Level 1**, PrincessPink appears as a single system box surrounded by its five human user/operator personas and external cloud/engineering dependencies. For the full actor capability matrix, external dependency SLAs, trust perimeter rules, Azure AKS strategy, and local `Makefile`/Docker Compose orchestration, see **[`docs/architecture/system-context.md`](system-context.md)**.

```mermaid
flowchart LR
    subgraph Users["Actors (Standard Web Browser — Any OS)"]
        V["[Person] Visitor<br/>(6 Public Pages Only)"]
        P["[Person] Player<br/>(Sheets, Lineage, Transfers,<br/>XP, Chat, Standalone Sims)"]
        G["[Person] Game Master<br/>(Groups, sim-clock, GM RP,<br/>In-Group Sims, NPCs)"]
        S["[Person] Biology Scientist<br/>(Read-Only k >= 10 Stats<br/>at /science/* Only)"]
        A["[Person] System Admin<br/>(Exclusive Setup-Only Role;<br/>Website, Bans, Private Ops)"]
    end

    PP[["[Software System]<br/>PrincessPink<br/>(Go 1.27+ Microservices<br/>on Private Azure AKS)"]]

    subgraph External["External Systems & Managed Services"]
        AFD["[External System] Azure Front Door<br/>(Public TLS 1.3 Edge & WAF)"]
        VPN["[External System] Private VPN /<br/>ExpressRoute / Bastion"]
        PG["[External System] Azure PostgreSQL 19+<br/>(9 Encrypted Schemas, CMK, verify-full)"]
        PaaS["[External System] Azure Key Vault,<br/>Blob Storage, ACR, Monitor & Entra/ARM"]
        SMTP["[External System] Transactional SMTP<br/>(Verify Email & Password Reset)"]
        GH["[External System] GitHub Actions CI/CD<br/>(Linux ubuntu-latest + Azure OIDC)"]
    end

    V & P & G & S -->|"HTTPS / USER_FACING wss://"| AFD
    A -->|"HTTPS + Cloud MFA<br/>(/admin/website, /admin/users)"| AFD
    A -->|"HTTPS + MFA + Step-Up<br/>(/admin/system/* Private Only)"| VPN

    AFD -->|"TLS 1.3 / mTLS"| PP
    VPN -->|"TLS 1.3 Private ILB"| PP

    PP -->|"TLS 1.3 verify-full"| PG
    PP -->|"TLS 1.3 Private Endpoints"| PaaS
    PP -->|"TLS 1.3 STARTTLS"| SMTP
    GH -->|"Linux OCI Push & GitOps"| PaaS
```

---

## 3. Level 2 — Containers (Microservices, Web Applications & Data Stores)

Zooming inside the **PrincessPink Software System** box reveals all separately runnable Go 1.27.5+ microservices, message brokers, and data stores—strictly partitioned along **1:1 Kubernetes Namespace-to-Private-Subnet boundaries** ([`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)), **10 DDD Bounded Contexts** (9 isolated column-/field-encrypted PostgreSQL 19+ schemas + 1 encrypted SQLite simulation-artifact context; [`docs/domain/data-models.md`](../domain/data-models.md), [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`ADR-0026`](ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md)), and **Eco Modus activation tiers** ([`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md)).

### 3.1 Master C4 Level 2 Container Diagram

```mermaid
flowchart TB
    Browser["[Person] Browser Clients<br/>(Visitor, Player, GM, Scientist, SysAdmin)"]
    PrivOp["[Person] System Admin Operator<br/>(VPN / ExpressRoute / Bastion)"]

    subgraph Edge["snet-ingress (NS: ingress · Tier 0)"]
        ING["[Container: Edge Ingress]<br/>AKS Ingress / App Gateway<br/>TLS 1.3 Termination & Re-Encryption"]
    end

    subgraph FE["snet-frontend (NS: frontend · Private · Go 1.27+ / Gin · Zero DB Access)"]
        GW["[Container: frontend-gateway · Tier 0]<br/>6-Page Public Allow-List, Login Wall,<br/>Auth UI, JWKS/Revocation & Eco Wake UX"]
        FW["[Container: frontend-website · Tier 0]<br/>/, /imprint, /privacy, /pages/*,<br/>/portal/*, /admin/website/*, /admin/users/*"]
        FSci["[Container: frontend-science · Tier 1]<br/>SCIENTIST-Only Research Observatory<br/>(/science/*, Pure-Go SVG Charts & Exports)"]
        FS["[Container: frontend-sheets · Tier 2]<br/>Character Sheets, Desire Points, Breast Card,<br/>Lineage SVG, Transfers, AD&D Progression"]
        FG["[Container: frontend-gm · Tier 2]<br/>GM Portal, Group Clock/RP, Group Lineage,<br/>Transfer Reversal, GM Progression & Promotions"]
        PR["[Container: portrait-renderer · Tier 2]<br/>Head-and-Shoulders Comic Portraits ONLY<br/>(Zero Breast Profile Access)"]
        FC["[Container: frontend-chat · Tier 3]<br/>USER_FACING wss:// /chat/ws Counterpart<br/>& Complete Browser Chat UI (/chat/*)"]
    end

    subgraph WebNS["snet-website (NS: website · Tier 0)"]
        WS["[Container: website-service]<br/>Static CMS, PUBLIC Lock, Markdown/Sanitizer<br/>& Cached Portal Snapshot Aggregator"]
    end

    subgraph AuthNS["snet-user-admin (NS: user-admin · Tier 0)"]
        UA["[Container: user-admin]<br/>Argon2id Auth, MFA, ML-DSA-65 JWKS, 4-Role RBAC,<br/>EU GDPR Rights & Crypto-Shred, GM Promo, Bans, Groups & Setup Seal"]
    end

    subgraph ChatNS["snet-chat (NS: chat · Tier 3)"]
        CWR["[Container: chat-world-registry]<br/>World Chat Server Catalog & Occupancy Bands"]
        CS["[Container: chat-service]<br/>World / Group / DM Engine, Content Filter & Mod"]
    end

    subgraph SheetNS["snet-character-sheet (NS: character-sheet · Tier 2)"]
        CR["[Container: character-registry · Tier 2B]<br/>Canonical Character Ledger, REPLAY_IMMUTABLE,<br/>6-Gate Window Locks, 3-Field Lineage ACL & Transfers"]
        ECOSVC["[Container: economy-service · Tier 2B · Phase 3]<br/>Love Pound (1 LP = 100 lp) Double-Entry Ledger,<br/>Shop, Child Support, P2P & GM Grants (economy.*)"]
        SA["[Container: sheet-aggregator · Tier 2A]<br/>Bounded errgroup Fan-Out, REALISTIC_FOG,<br/>Viewer-Partitioned Cache & Graceful Degradation"]
        ATTR["[Containers: attr-* Microservices · Tier 2A]<br/>Uniform AttributeCalculator gRPC Family<br/>(Age, Blood, Body, Health, Desire, Breast, Wallet, Lineage...)"]
        GAM["[Container: gamification-service · Tier 2A]<br/>Player AD&D Classes/XP (Lvl 1-20), Codex,<br/>Milestones, Challenges & Almanacs (Zero Bio Writes)"]
    end

    subgraph SimNS["snet-simulation (NS: simulation · Tiers 4A / 4B)"]
        SCLK["[Container: sim-clock · Tier 4A]<br/>Independent Per-Group Clocks (dd/MM/YYYY 0:00 h)"]
        SCTL["[Containers: sim-roleplay & sim-character-generator · Tier 4A]<br/>GM RP Elements, 2-Char Pair & 0 DP Gate, Founders"]
        STCK["[Containers: 5 Tick Workers · Tier 4B-tick]<br/>sim-lifecycle, sim-health, sim-menstruation,<br/>sim-gestation, sim-prenatal-loss"]
        SBRS["[Containers: 10 Burst Workers · Tier 4B-burst]<br/>sim-egg-reserve, sim-egg-selection, sim-menarche,<br/>sim-ejaculation, sim-sperm-race, sim-gamete-surface,<br/>sim-conception, sim-dna, sim-birth-date, sim-mortality"]
        SQL["[Containers: Local & Artifact SQLite Stores]<br/>RO Reference .sqlite · Writable PVC WAL<br/>Per-Female egg_reserve · Per-Ejaculation cohorts"]
    end

    subgraph StatNS["snet-statistics (NS: statistics · Tier 1 · Zero PII · Zero OLTP Route)"]
        SING["[Container: stats-ingestor]<br/>De-Identifying NATS ACL (HMAC-SHA-256)"]
        SAGG["[Container: stats-aggregator]<br/>SCIENTIST RBAC, errgroup Fan-Out, k >= 10 SDC & Exports"]
        SCALC["[Containers: 5 Biostatistics Calculators]<br/>stats-demographics, stats-genetics, stats-reproduction,<br/>stats-obstetrics, stats-physiology"]
    end

    subgraph MsgNS["snet-messaging (NS: messaging · Tier 0)"]
        NATS[("[Container: NATS JetStream Cluster]<br/>9 Durable Streams + ECO_STATE KV<br/>TLS 1.3 / mTLS")]
    end

    subgraph ObsNS["snet-observability & snet-aks-system (Tier 0)"]
        ECO["[Container: eco-orchestrator]<br/>Pure-Go KEDA ExternalPushScaler<br/>(Zero DB Creds · Read-Only K8s RBAC)"]
        KEDA["[Container: AKS KEDA + Cluster Autoscaler]<br/>0 <-> N Pod & Node-Pool Scaling"]
        OTEL["[Containers: OTel Collector & Prometheus]<br/>Encrypted OTLP & Internal :9090 Scrapes"]
    end

    subgraph SysNS["snet-sysadmin (NS: sysadmin · Strictly Private ILB · 404 on Public Edge)"]
        FSYS["[Container: frontend-sysadmin]<br/>Private SYSTEM_ADMIN Operations Console UI"]
        SSYS["[Container: sysadmin-service]<br/>Closed ActionRegistry, Locks, azure-sdk-for-go & client-go"]
        AZJOB["[Container: sysadmin-azcli-runner Job · 0 Idle]<br/>Zero-Shell Sandboxed Go Wrapper -> /usr/bin/az"]
    end

    subgraph DataNS["snet-postgresql & snet-private-endpoints (Tier 0)"]
        PG[("[Container: PostgreSQL 19+ Flexible Server]<br/>9 Encrypted Schemas (user_admin, website, chat, character_registry,<br/>economy, sim_clock, gamification, stats, sysadmin)<br/>Key Vault Premium HSM CMK Double Encryption + Column/Field AEAD")]
        BLOB[("[Container: Azure Blob Storage · CMK + ppenc-stream1]<br/>egg-reserves (Archive) & ejaculation-cohorts (TTL Crypto-Shred)")]
    end

    Browser -->|"HTTPS & USER_FACING wss:// (TLS 1.3)"| ING
    ING -->|"TLS 1.3 / mTLS"| GW
    PrivOp -->|"HTTPS TLS 1.3 Private ILB"| FSYS

    GW --> FW & FSci & FS & FG & PR & FC
    GW -->|"mTLS gRPC (Auth & Wake)"| UA & ECO
    FW -->|"mTLS gRPC"| WS & UA
    FSci -->|"mTLS gRPC"| SAGG & UA
    FS & FG -->|"mTLS gRPC"| SA & CR & ECOSVC & GAM & UA
    FS -->|"mTLS gRPC (PLAYER_STANDALONE)"| SCTL
    FG -->|"mTLS gRPC"| SCLK & SCTL
    PR -.->|"Facial traits ONLY (no breast profile)"| SA
    FC -->|"mTLS gRPC"| CS & CWR & UA & GAM

    WS -->|"mTLS gRPC (Read-Only Snapshots)"| UA & CWR & GAM & SAGG
    SA -->|"mTLS gRPC"| CR & ECOSVC & ATTR & GAM
    UA <-->|"mTLS gRPC (Ownership/Auth)"| CR
    ECOSVC -->|"mTLS gRPC"| UA & CS
    CR -->|"mTLS gRPC (LIVE_PRIMARY Drug Purchase)"| ECOSVC
    CS -->|"mTLS gRPC"| CWR & UA
    SCTL & STCK & SBRS -->|"mTLS gRPC (Window Locks, Writes & Shop/Founder Grants)"| CR & ECOSVC & UA
    SCTL & STCK & SBRS <--> SQL
    SQL <-->|"HTTPS TLS 1.3 (Blob Lease)"| BLOB
    SAGG -->|"mTLS gRPC"| UA & SCALC

    UA & WS & CS & CWR & CR & ECOSVC & GAM & SCLK & SCTL & STCK & SBRS & SSYS <-->|"Transactional Outbox /<br/>Durable Consumers (TLS 1.3)"| NATS
    NATS -->|"De-Identifying Async ACL"| SING
    NATS -->|"Presence / Clock / Eco Events"| ECO
    ECO -->|"mTLS ExternalPushScaler"| KEDA

    UA & WS & CS & CWR & CR & ECOSVC & GAM & SCLK & SING & SAGG & SCALC & SSYS -->|"PG TLS 1.3 verify-full<br/>(Strict Own-Schema Role Only)"| PG
    FSYS -->|"mTLS gRPC"| SSYS & UA
    SSYS -.->|"Ephemeral Job Dispatch"| AZJOB
    SSYS -->|"mTLS gRPC (Closed Ops Only)"| UA & ECO & WS & CWR & SCLK & SAGG
    GW & UA & CR & SCTL & SAGG & SSYS -.->|"OTLP TLS 1.3 / mTLS"| OTEL
```

### 3.2 Complete Container Catalog by Domain

Every separately runnable PrincessPink container is listed below with its exact runtime technology, bounded-context data ownership, private subnet, Eco Modus tier, and delivery phase:

#### A. Edge & Browser Presentation Containers (`snet-frontend` & Private `snet-sysadmin`)

| Container | Runtime & Protocol | Subnet (NS) | Eco Tier | Phase | Responsibilities & Strict Boundaries |
| :--- | :--- | :--- | :---: | :---: | :--- |
| **`frontend-gateway`** | Go 1.27.5+ / Gin · PQ HTTPS + `wss://` proxy | `snet-frontend` (`frontend`) | Tier 0 | Phase 2 | Enforces strict **6-page public allow-list** (`/`, `/imprint`, `/privacy`, `/auth/sign-in`, `/auth/sign-up`, `/auth/password-reset`), default-deny login wall (`303`/`401`), `ML-DSA-65` (+ transitional `Ed25519`) JWKS + real-time revocation cache, CSRF, rate limiting, login-wall-before-wake Eco Modus `/eco/status` UX, and hard `404` on `/admin/system/*`. Zero DB creds. |
| **`frontend-website`** | Go 1.27+ / Gin · HTTPS HTML/HTMX | `snet-frontend` (`frontend`) | Tier 0 | Phase 2 | Renders the 3 public static pages (`/`, `/imprint`, `/privacy` with strong `ETag`/CSP), authenticated custom `/pages/:slug`, `/portal/*` cached service-result views, and MFA-gated `SYSTEM_ADMIN` `/admin/website/*` & `/admin/users/*` portals. Zero DB creds. |
| **`frontend-science`** | Go 1.27+ / Gin · HTTPS HTML/HTMX + inline SVG *(opt. `/science/ws`)* | `snet-frontend` (`frontend`) | Tier 1 | Phase 4 | **`SCIENTIST`-only** Research Observatory (`/science/*`): 5 scientific domain dashboards, embedded **Biology Scientist Guide (`/science/guide`)**, literature-cited **Research Change-Request portal (`/science/change-requests*`)**, HTMX cohort filters, colorblind-safe inline SVG charts + accessible HTML tables, provenance cards, and aggregate CSV/JSON downloads. Zero RPG chrome, zero direct DB creds, zero runtime parameter mutation. |
| **`frontend-sheets`** | Go 1.27+ / Gin · HTTPS HTML/HTMX + inline SVG *(opt. `/sheets/ws`)* | `snet-frontend` (`frontend`) | Tier 2A | Phase 2–3 | AD&D-style gender-filtered Character Sheets (`/sheets/*`, incl. prominent Desire Points box `ADR-0020`, clinical female breast card `ADR-0021`, and Purse & Living Ledger `L£` `ADR-0026`), multi-character roster, Interactive Family Tree Explorer (`/sheets/lineage*`), Character Transfer Center (`/sheets/transfers*`), Love Pound Apothecary Shop & P2P Transfer Center (`/sheets/:id/shop`, `/sheets/economy*`, Phase 3), AD&D Progression Hall (`/sheets/progression*`), `/account/gm-promotion`, and `PLAYER_STANDALONE` initiation UI. |
| **`frontend-gm`** | Go 1.27+ / Gin · HTTPS HTML/HTMX *(opt. `/gm/ws`)* | `snet-frontend` (`frontend`) | Tier 2A | Phase 2–3 | **`GAME_MASTER`-only** console (`/gm/*`): Group config & `sim-clock` controls, GM-only simulation & `sim-roleplay` triggers (`FEMALE_ORGASM`, `BROKEN_CONDOM`, etc.), NPC generation/activation, Group supervisory lineage (`/gm/groups/:id/lineage`), Group transfer reversal (`/gm/groups/:id/transfers*`), Campaign Economy Console (`/gm/groups/:id/economy*`: presets, audited Love Pound grants/stipends & active-Group reversals, Phase 3 `ADR-0026`), `CAMPAIGN_ARCHITECT` progression (`/gm/progression`, `/gm/presets`), and peer GM promotion approval (`/gm/promotions`). |
| **`portrait-renderer`** | Go 1.27+ / Gin · HTTPS SVG/PNG/WebP | `snet-frontend` (`frontend`) | Tier 2A | Phase 2 | Deterministic head-and-shoulders comic-art face portraits generated strictly from `attr-portrait-traits` (eye/hair/skin color, facial geometry, age stage). **Never receives `attr-breast-size` or below-shoulder data** (`Concept §1.3`, `ADR-0021`); served strictly behind the login wall. |
| **`frontend-chat`** | Go 1.27+ / Gin · HTTPS + **`USER_FACING` `wss://` (`/chat/ws`)** | `snet-frontend` (`frontend`) | Tier 3 | Phase 2 | Mandatory Go + Gin website/UI counterpart (`ADR-0022`) for real-time RPG Chat (`/chat/*`): World Chat Server selector, Group Chat with structured tabletop roll cards, 1-to-1 DMs, moderation controls, ARIA live regions, cookie-only auth, exact `Origin` check, and immediate revocation close (`1008`). |
| **`frontend-sysadmin`** | Go 1.27+ / Gin · Private HTTPS *(opt. `/admin/system/ws`)* | `snet-sysadmin` (`sysadmin`) | Always-On (`prod`) | Phase 5 | Strictly private `SYSTEM_ADMIN` Operations Console (`admin.internal.princesspink.<env>` via Private ILB; `404` on public edge) hosting `/admin/system/*` with environment banner, risk badges, fresh `<= 5 min` MFA step-up prompts, and unified operator navigation links to `frontend-website`'s `/admin/website/*` and `/admin/users/*` portals (`ADR-0016`). |

#### B. Identity, Website & Real-Time Chat Backend Containers

| Container | Runtime & Owned Store | Subnet (NS) | Eco Tier | Phase | Responsibilities |
| :--- | :--- | :--- | :---: | :---: | :--- |
| **`user-admin`** | Go 1.27.5+ · PQ mTLS gRPC · PostgreSQL 19+ `user_admin.*` | `snet-user-admin` (`user-admin`) | Tier 0 | **Phase 1** | Authoritative Identity, Argon2id+AEAD auth, TOTP/WebAuthn MFA, `ML-DSA-65` (+ transitional `Ed25519`) JWT/JWKS, `HMAC-SHA-384` blind-indexed emails, `SHA-384` tokens, 4-role RBAC (`PLAYER`/`GAME_MASTER`/`SYSTEM_ADMIN`/`SCIENTIST`), `PLAYER`/`SCIENTIST`-only public signup, peer GM promotion, setup-only sealed `SYSTEM_ADMIN` (`system_state`), initial GM nomination, GM revocation, user banning, Groups, 2-char `AuthorizeSimulationStart`, Eco presence & policies, immutable encrypted `audit_logs`, and `migrate`/`bootstrap`/`admin-recover-mfa` subcommands. |
| **`website-service`** | Go 1.27+ · mTLS gRPC · PostgreSQL `website.*` | `snet-website` (`website`) | Tier 0 | Phase 2 | Owns protected public pages (`landing`, `imprint`, `privacy` locked `PUBLIC` by DB `CHECK`), authenticated `/pages/:slug`, pure-Go `goldmark` + `bluemonday` Markdown compilation & safety filtering, immutable `page_revisions` + `page_publications`, cached non-PII `service_result_snapshots` for `/portal/*`, and `migrate`/`bootstrap`. |
| **`chat-world-registry`** | Go 1.27+ · mTLS gRPC · PostgreSQL `chat.world_servers` & `GLOBAL` `channels` (`chat_world_registry_app`) | `snet-chat` (`chat`) | Tier 3 | Phase 2 | World Chat Server catalog (`slug`, `region`, `language`, `category`, `status`), live occupancy heartbeats → population bands (`LOW`..`FULL`), `RecommendWorldServer`, lifecycle draining, and Stage 6 starter world seeding (`ADR-0002`). |
| **`chat-service`** | Go 1.27+ · mTLS gRPC + NATS · PostgreSQL `chat.*` (`chat_service_app`, non-overlapping table grants) | `snet-chat` (`chat`) | Tier 3 | Phase 2 | Real-time message ingestion, `user-admin` authorization, zero-violence/zero-nudity content filter, rate limiting, global `user_blocks`, `uuidv7()` cursor history, live zero-disconnect `SwitchWorldServer`, and subject-sharded NATS fan-out (`chat.world.<id>`, `chat.group.<id>`, `chat.dm.<low>.<high>`). |

#### C. Character Sheet, Lineage, Economy, Gamification & Attribute Containers (`snet-character-sheet`)

| Container | Runtime & Owned Store | Eco Tier | Phase | Responsibilities |
| :--- | :--- | :---: | :---: | :--- |
| **`character-registry`** | Go 1.27.5+ · PQ mTLS gRPC · PostgreSQL 19+ `character_registry.*` *(sole writer, `CHARACTER_REGISTRY_KEK_FILE`)* | Tier 2B | Phase 2 | Canonical Character & Genome registry with `libs/crypto` column/field AEAD (`name_enc`, `diploid_dna_enc`, `genetic_risk_markers_enc`, `breast_cancer_genetic_risk_enc`, `visual_preferences_enc`, `prng_seed_enc`, `character_attribute_history.{previous,new}_value_enc`, ML-KEM-1024-wrapped `artifact_dek_wrapped`); `GetCharacterStateAtSimTick` temporal replay & §2.8.3 reappearance-pregnancy allow-list reconciliation; canonical-UUID-locked `ValidateSimulationPairAndTimelines` & 6-gate `ValidateFemaleBiologicalWindow`; `LineageService` (bounded PG 19+ `WITH RECURSIVE ... CYCLE` / SQL-PGQ DAG + compile-time `oneof` 3-field `RedactedLineageNode`); asynchronous `CharacterTransferService`; `NPC_OWNERSHIP_CLAIM`; and `GROUP_DESIRE_CHECKPOINT` (`ADR-0020`, `ADR-0024`). |
| **`economy-service`** | Go 1.27.5+ · PQ mTLS gRPC + NATS · PostgreSQL 19+ `economy.*` *(sole writer, `ECONOMY_KEK_FILE`)* + RO `economy_reference_curves.sqlite` | Tier 2B | Phase 3–4 | 100% virtual double-entry **Love Pound (`1 LP = 100 lp`, exact integer `BIGINT` minor units)** economy (`ADR-0026`): 4-scope wallets (`CHARACTER_GROUP`, `CHARACTER_PERSONAL`, `PLAYER_HOUSEHOLD`, `SYSTEM_TREASURY`), append-only zero-sum `ledger_transactions`/`ledger_postings`, age-calibrated founder starting endowments (`FOUNDER_GRANT` + anti-farming holds), contraceptive/drug/condom/diagnostic/clinical shop & subscriptions, lazy monthly career income & daily off-group household earnings, P2P `SEND` & 7-day async `REQUEST_PAYMENT` transfers, managing-GM grants/stipends/active-Group reversals, Phase 4 live-birth age-stepped `CHILD_SUPPORT_OBLIGATION` settlement & estate inheritance, isolated `ECONOMY_EVENTS` outbox, and EU GDPR Art. 15–20/17 hooks (`ADR-0025`). |
| **`sheet-aggregator`** | Go 1.27+ · mTLS gRPC · Stateless *(viewer-partitioned cache)* | Tier 2A | Phase 2 | Concurrent `errgroup` fan-out across `character-registry`, `economy-service` (Phase 3+), `gamification-service`, and all applicable universal/gender-filtered `attr-*` calculators; enforces `REALISTIC_FOG` filtering, `is_immutable_replay` signaling, graceful degradation, and event-driven cache invalidation (including reappearance-pregnancy window invalidation). Zero DB creds. |
| **`gamification-service`** | Go 1.27+ · mTLS gRPC + NATS · PostgreSQL `gamification.*` + RO `gamification_progression_curves.sqlite` | Tier 2A | Phase 4 | Purely non-distorting tabletop progression & chronicles: **Player-level AD&D Class Level System** (`ADR-0019`: 4 Player classes + GM `CAMPAIGN_ARCHITECT`, Levels `1–20`, Name Level `9`, `+10%` Prime Focus, append-only `xp_ledger`, Fog-safe anti-farming), `CHARACTER_MILESTONE`, `GENETIC_CODEX_ENTRY`, `GROUP_CHALLENGE`, and Dynasty Almanacs. Zero writes to biological tables. |
| **`attr-*` Microservice Family** *(all 54 calculators in Phase 2, incl. `attr-wallet-balance`)* | Go 1.27+ · Uniform `AttributeCalculator.Calculate` mTLS gRPC · Stateless *(selected services mount RO reference `.sqlite`)* | Tier 2A | Phase 2 *(live enrichments Phase 3–4)* | Independently versioned calculators grouped across 7 domains (`Concept §4.3`):<br>• **Identity & Blood (2):** `attr-biological-age`, `attr-blood-type`<br>• **Anthropometrics & Body Comp (12):** `attr-height`, `attr-weight`, `attr-bmi`, `attr-body-fat-index`, `attr-lean-body-mass`, `attr-muscle-mass`, `attr-body-water`, `attr-bone-mass`, `attr-visceral-fat`, `attr-bmr`, `attr-body-surface-area`, `attr-ideal-weight`<br>• **Clinical Health & Fitness (10):** `attr-heart-health`, `attr-waking-heart-rate`, `attr-muscle-condition`, `attr-blood-pressure`, `attr-respiratory-health`, `attr-metabolic-health`, `attr-immune-health`, `attr-sleep-recovery`, `attr-stress-level`, `attr-health-vitality`<br>• **Visible Appearance & Portrait (5):** `attr-eye-color`, `attr-hair-color`, `attr-skin-color`, `attr-breast-size` (RO `mammary_reference_curves.sqlite`, `ADR-0021`), `attr-portrait-traits` *(head-and-shoulders only)*<br>• **6 AD&D Reproduction Scores (6):** `attr-repro-fertility`, `attr-repro-constitution`, `attr-repro-vitality`, `attr-repro-hormonal-balance`, `attr-repro-receptivity`, `attr-repro-compatibility`<br>• **Reproduction, Desire & Drugs (15):** `attr-menstruation-history`, `attr-pregnancy-status`, `attr-spermatogenesis-profile`, `attr-fertility-index`, `attr-desire-points` (RO `desire_reference_curves.sqlite`, `ADR-0020`), `attr-erection-quality`, `attr-ejaculation-quality`, `attr-vaginismus`, `attr-libido`, `attr-lubrication-quality`, `attr-refractory-period`, `attr-intercourse-stamina`, `attr-medical-drugs`, `attr-hormonal-profile`, `attr-genetic-traits`<br>• **Lineage, Social, Milestones & Economy (4):** `attr-lineage-depth`, `attr-partner-bond`, `attr-milestones`, `attr-wallet-balance` *(Phase 2 `P2-72` with graceful fallback; live-wired to Phase 3 `economy-service`, `ADR-0026`)* |

#### D. Scientific Simulation Engine Containers (`snet-simulation`, 18 `sim-*` Services)

| Sub-Tier | Containers | Storage & Persistence | Phase | Responsibilities |
| :--- | :--- | :--- | :---: | :--- |
| **Tier 4A — Coordinators & Time (3)** | `sim-clock`, `sim-character-generator`, `sim-roleplay` | `sim-clock`: PostgreSQL `sim_clock.*`<br>`sim-character-generator` & `sim-roleplay`: RO reference `.sqlite` (`desire_reference_curves.sqlite`, `mammary_reference_curves.sqlite`, RP/founder curves); canonical writes via `character-registry` mTLS gRPC | Phase 3 | Independent per-Group clocks (`dd/MM/YYYY` `0:00 h`, default 1 sim yr = 24h real time) + Eco `running_group_clocks_count` signals; parentless founder generation (`SYSTEM_SEED`, `GM_NPC`, `PLAYER_NEW_FAMILY`, `PLAYER_GROUP_JOIN`); strict 2-char (`1 MALE + 1 FEMALE`) & `0 DP` / refractory consensual simulation starts + GM-only Role-Play Elements (`ACCIDENTAL_PREMATURE_EJACULATION`, `BROKEN_CONDOM`, `FORGOTTEN_CONTRACEPTION_PILL`, `TIMED_FERTILE_WINDOW_ENCOUNTER`, GM-only `FEMALE_ORGASM` [`CLITORAL`\|`VAGINAL`], extended biological RP events & AD&D `d20` checks). |
| **Tier 4B-tick — Continuous Lifecycle Workers (5)** | `sim-lifecycle`, `sim-health`, `sim-menstruation`, `sim-gestation`, `sim-prenatal-loss` | RO reference `.sqlite` (+ optional writable `StatefulSet` PVC WAL); canonical state persisted via `character-registry` & NATS | Phase 3–4 | Continuous tick-driven aging, pigmentation maturation, death sealing & `REPLAY_IMMUTABLE` completion; lifecycle & role-play clinical health (`waking_heart_rate_bpm`, `heart_health`, `muscle_condition`, BP, `VO2 max`, metabolic/immune/sleep/stress, mastalgia); menstrual cycles & contraception modulation; gestation trimesters, mammary expansion, Rh sensitization & reappearance-pregnancy reconciliation; natural non-graphic prenatal loss evaluation (`PRE_IMPLANTATION_LOSS`..`STILLBIRTH`). |
| **Tier 4B-burst — Gamete, Fertilization & Mortality Workers (10)** | `sim-egg-reserve`, `sim-egg-selection`, `sim-menarche`, `sim-ejaculation`, `sim-sperm-race`, `sim-gamete-surface`, `sim-conception`, `sim-dna`, `sim-birth-date`, `sim-mortality` | RO reference `.sqlite` + **Per-Female `egg_reserve_<uuid>.sqlite`** (Azure Blob `egg-reserves`, archive-retained, zero auto-delete) + **Per-Ejaculation `ejaculation_<uuid>.sqlite`** (Azure Blob `ejaculation-cohorts`, TTL) | Phase 3–4 | Oocyte meiosis & lifetime Egg-Reserve SQLite creation/hydration; monthly follicle selection; menarche onset; spermatogenesis, short-interval decay & per-ejaculation SQLite generation; sperm transport race; receptor–ligand surface-compatibility matching (fastest sperm does not auto-win); 6-gate conception orchestration; meiosis/diploid 23-pair DNA & Mendelian ABO/RhD blood type synthesis; LMP/conception birth date calculation; and natural competing-risk mortality (incl. breast-cancer hazard `BREAST_NEOPLASM_NATURAL`, `ADR-0021`). |

#### E. Scientific Biology Statistics CQRS Containers (`snet-statistics`, 7 `stats-*` Services — Tier 1, Phase 4)

| Container | Runtime & Store Access | Responsibilities (`ADR-0015`) |
| :--- | :--- | :--- |
| **`stats-ingestor`** | Go 1.27.5+ · Durable NATS JetStream consumer · PostgreSQL 19+ `stats.*` *(sole fact writer, `stats_ingestor_app`)* | Consumes `SIMULATION_LIFECYCLE` & `USERS_GOVERNANCE` asynchronously; strips all PII & raw UUIDs into keyed 48-byte `HMAC-SHA-384` (`STATS_HMAC_PEPPER_FILE`, ≥384-bit); writes de-identified analytical facts; supports solo high-water-mark wake drain under Eco Modus. |
| **`stats-aggregator`** | Go 1.27+ · mTLS gRPC · PostgreSQL `stats.*` *(snapshots, `export_audits` & `research_change_*`, `stats_aggregator_app`)* | Synchronously verifies `SCIENTIST` RBAC (or MFA-verified `SYSTEM_ADMIN` for Research Change-Request triage) via `user-admin`; orchestrates parallel `errgroup` fan-out across 5 calculators; enforces **k-anonymity (`k >= 10`) + complementary secondary suppression**; serves audited aggregate-only CSV/JSON exports & restricted overview RPC for `website-service`; and coordinates `ResearchChangeRequestService` (`stats.research_change_*` + `STATISTICS_EVENTS` outbox — zero live runtime parameter mutation). |
| **`stats-demographics`**, **`stats-genetics`**, **`stats-reproduction`**, **`stats-obstetrics`**, **`stats-physiology`** | Go 1.27+ · mTLS gRPC · PostgreSQL `stats.*` *(strictly read-only `stats_reader_app`)* | Independently versioned biostatistics calculators computing Kaplan-Meier survival & abridged life tables, Hardy-Weinberg $\chi^2$/$p$-values & $F_{IS}$, fertility/Desire Point quantiles & Wilson 95% CIs, stage-specific prenatal loss & mastalgia epidemiology, and LMS anthropometric/cardiovascular correlation matrices. |

#### F. Private Technical SysAdmin, Eco Modus, Messaging & Data Store Containers

| Container | Runtime & Location | Eco Tier | Phase | Responsibilities |
| :--- | :--- | :---: | :---: | :--- |
| **`sysadmin-service`** & ephemeral **`sysadmin-azcli-runner`** | Go 1.27+ · `snet-sysadmin` · PostgreSQL `sysadmin.*` · Dedicated `id-princesspink-sysadmin-<env>` | Always-On (`prod`) / `0` idle Jobs | Phase 5 | Closed risk-tiered `ActionRegistry`, `sysadmin.action_locks`, synchronous `SYSTEM_ADMIN` + fresh MFA step-up verification, pure-Go `azure-sdk-for-go` / `client-go` / mTLS gRPC first + zero-shell sandboxed ephemeral `az` CLI Jobs (`ADR-0016`). |
| **`eco-orchestrator`** | Go 1.27+ · `snet-observability` · NATS `ECO_STATE` KV *(zero DB creds, read-only K8s RBAC)* | Tier 0 | Phase 5 | Tracks active-role presence, active `sim-clock` campaigns, and tier readiness (`SLEEPING`→`READY`→`DRAINING`); pushes instant `ExternalPushScaler` signals to AKS KEDA (`ADR-0018`). |
| **NATS JetStream Cluster** | Go-native broker · `snet-messaging` · PQ Hybrid TLS 1.3 / mTLS + AES-256 disk enc (`R=3` cloud) | Tier 0 | Phase 1+ | Durable at-least-once event backbone hosting 9 streams (incl. Phase 3 `ECONOMY_EVENTS`) + `ECO_STATE` KV bucket; buffers events doubly encrypted on disk while Eco Modus tiers sleep. |
| **PostgreSQL 19+ Flexible Server** | Managed PaaS · `snet-postgresql` · `sslmode=verify-full` + **Azure Key Vault Premium** HSM-backed CMK Double Encryption | Tier 0 | Phase 1+ | Single managed cluster (`Standard_D4ds_v5` prod launch baseline in `swedencentral` + Built-in PgBouncer + Premium SSD v2 per [`PHASE5_AZURE_GITHUB_CHECKLIST.md` §6.3](../PHASE5_AZURE_GITHUB_CHECKLIST.md#63-azure-database-for-postgresql-19-flexible-server-instance-sizing--benchmarks)) logically isolated into **9 ≥3NF acyclic column-/field-encrypted schemas** with 21 least-privilege roles (9 `<schema>_migrator` + 12 runtime `<schema>_app` roles across `chat_*`/`stats_*`), isolated Root KEKs, `REPACK (CONCURRENTLY)`, and zero cross-schema foreign keys ([`data-models.md`](../domain/data-models.md), [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`ADR-0026`](ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md)). |
| **SQLite Persistence Stores (4 Patterns)** | Pure-Go `modernc.org/sqlite` + `libs/crypto/sqlitevfs` + `ppenc-stream1` · `snet-simulation` / `snet-character-sheet` + CMK Azure Blob | Co-located with owners | Phase 3–4 | (1) Immutable `ML-DSA-65` & `SHA-384`-verified Read-Only Reference DBs (`mode=ro&immutable=1`), (2) `sqlitevfs`-encrypted Writable CMK `StatefulSet` PVC WAL DBs, (3) Archive-retained per-female `egg_reserve_<uuid>.sqlite.enc` (ML-KEM-1024-wrapped DEK), (4) Ephemeral TTL per-ejaculation `ejaculation_<uuid>.sqlite.enc` (instant crypto-shredding). |

### 3.3 Inter-Container Communication & Transactional Event Streams

1. **Synchronous Internal RPC (`mTLS gRPC / Protobuf`, [`ADR-0005`](ADR-0005-shared-grpc-protobuf-contracts.md)):** Used for request/response queries, synchronous RBAC verification (`user-admin.AuthorizationService`), parallel character-sheet fan-out (`sheet-aggregator` → `attr-*`), biostatistics fan-out (`stats-aggregator` → `stats-*`), temporal reconstruction (`character-registry.GetCharacterStateAtSimTick`), and atomic pair/window locking.
2. **Asynchronous Event Backbone (`NATS JetStream` + Transactional Outbox, [`docs/SETUP.md` §3](../SETUP.md#stage-3--per-service-schema-migrations--nats-jetstream-streams)):** Every PostgreSQL state mutation writes an `EventEnvelope` (`libs/proto/princesspink/common/v1`) into its schema's `outbox_events` table in the same ACID transaction; an outbox relay publishes durably to one of **9 encrypted JetStream streams**:

| JetStream Stream | Subjects | Primary Producers | Primary Durable Consumers |
| :--- | :--- | :--- | :--- |
| **`USERS_GOVERNANCE`** | `user.>`, `group.>`, `eco.>`, `system.bootstrap.>` | `user-admin` | `frontend-gateway`, `frontend-chat` *(plus any `frontend-*` terminating `wss://` per `ADR-0022`)*, `eco-orchestrator`, `sim-clock`, `character-registry`, `economy-service`, `gamification-service`, `stats-ingestor` |
| **`WEBSITE_EVENTS`** | `website.>` | `website-service` | `frontend-website` (in-memory HTML/ETag invalidation) |
| **`CHAT_WORLD`** | `chat.world.*` | `chat-service`, `chat-world-registry` | `chat-service`, `website-service` |
| **`CHAT_GROUP`** | `chat.group.*` | `chat-service` | `chat-service` |
| **`CHAT_DM`** | `chat.dm.*` | `chat-service` | `chat-service` |
| **`SIMULATION_LIFECYCLE`** | `sim.>`, `character.>`, `roleplay.>`, `gamification.>` | `sim-*`, `character-registry`, `gamification-service` | `sheet-aggregator`, `economy-service`, `sim-*` workers, `gamification-service`, `stats-ingestor`, `website-service` |
| **`ECONOMY_EVENTS`** *(Phase 3)* | `economy.>` | `economy-service` | `sheet-aggregator`, `frontend-sheets`, `frontend-gm` *(strictly NOT consumed by `stats-ingestor`)* |
| **`STATISTICS_EVENTS`** | `stats.>` | `stats-ingestor`, `stats-aggregator` | `frontend-science`, `website-service` |
| **`SYSADMIN_EVENTS`** | `sysadmin.>` | `sysadmin-service` | `frontend-sysadmin`, `observability` |

### 3.4 WebSocket Classification Boundaries (`ADR-0022`)

Every WebSocket container interaction obeys [`ADR-0022`](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md) and [`docs/api/websockets/websocket-contracts-v1.md`](../api/websockets/websocket-contracts-v1.md):

```mermaid
flowchart LR
    subgraph ClassA["Class A: USER_FACING WebSockets (Mandatory 1:1 Website/UI Counterpart)"]
        B["Authenticated Browser<br/>(Cookie Auth + Exact Origin)"] -->|"TLS 1.3 wss://<br/>/chat/ws (Phase 2)<br/>opt. /sheets/ws, /gm/ws, /science/ws, private /admin/system/ws"| FUI["Paired Go + Gin Website/UI Service<br/>(frontend-chat / frontend-*)<br/>Renders Complete Browser UI/UX"]
        FUI -->|"Internal mTLS gRPC<br/>(Backend NEVER accepts direct browser wss://)"| BE["Backend Domain Service<br/>(chat-service / sheet-aggregator / ...)"]
    end

    subgraph ClassB["Class B: INTERNAL_DATA_TRANSFER WebSockets (Exempt — No Website Counterpart)"]
        ASK["Asking (Consuming) Microservice<br/>(Private Subnet snet-*)<br/>Directly Owns Client Lifecycle & Drain"] -->|"Private-Subnet mTLS wss:// (TLS 1.3)<br/>SPIFFE SAN + Protobuf Frames<br/>(Use ONLY if mTLS gRPC / NATS insufficient)"| SRV["Serving Backend Microservice<br/>(Private Subnet Listener Only —<br/>Zero Ingress / Zero frontend-* Wrapper)"]
    end
```

- **Zero Public WebSockets:** The 6 public webpages (`/`, `/imprint`, `/privacy`, `/auth/sign-in`, `/auth/sign-up`, `/auth/password-reset`) never open WebSockets.
- **Current Class B Count (Phase 0–2):** Zero internal data-transfer WebSockets are required in Phases 1–2 because mTLS gRPC streaming (`libs/proto`) and encrypted NATS JetStream cover all current internal flows; any future Class B stream must register in [`websocket-contracts-v1.md`](../api/websockets/websocket-contracts-v1.md) and update this diagram.

### 3.5 Dynamic Level 2 Flows: Eco Modus Activation & First-Run Setup (`ADR-0017`, `ADR-0018`)

```mermaid
sequenceDiagram
    participant Sci as Biology Scientist Browser
    participant GW as frontend-gateway (Tier 0)
    participant UA as user-admin (Tier 0)
    participant NATS as NATS JetStream (Tier 0)
    participant Eco as eco-orchestrator (Tier 0)
    participant KEDA as AKS KEDA (Tier 0)
    participant T1 as Tier 1: frontend-science + 7 stats-*
    participant PG as PostgreSQL 19+ (stats.*)

    Note over T1: Sleeping at 0 replicas (optional 0 VMs in DEEP_ECO)
    Sci->>GW: POST /auth/sign-in -> AuthService.Login + VerifyMFA
    GW->>UA: Authenticate (PQ mTLS gRPC)
    UA->>NATS: Publish user.session.prewarming / user.session.started (role=SCIENTIST)
    NATS-->>Eco: Active SCIENTIST session detected
    Eco->>KEDA: ExternalPushScaler StreamIsActive(tier=statistics, active=true) (< 10ms)
    KEDA->>T1: Scale frontend-science & 7 stats-* from 0 -> 1 in parallel
    Sci->>GW: GET /science (verified ML-DSA-65 JWT, role=SCIENTIST)
    GW->>Eco: EnsureTierAwake("statistics") (Login-Wall-Before-Wake enforced)
    alt Tier 1 Warming
        GW-->>Sci: 200/503 Eco Readiness Screen (HTMX polls /eco/status every 2s + meta-refresh)
    end
    T1->>NATS: stats-ingestor resumes durable consumer (DeliverAll) -> zero event loss
    T1->>PG: Idempotent upsert into de-identified stats.* & refresh snapshots
    GW->>T1: Forward GET /science -> frontend-science -> stats-aggregator (k >= 10)
    T1-->>Sci: Render Scientific Research Observatory UI
```

**First-Run Bootstrap Separation (`ADR-0017`):** During initial deployment (Stages 3–6), no serving pod runs migrations or cross-subnet setup. Instead, each stateful container image executes short-lived `<service> migrate` and `<service> bootstrap` Kubernetes `Job`s strictly inside its own private subnet (`user-admin` → `snet-user-admin`, `website-service` → `snet-website`, `chat-world-registry`/`chat-service` → `snet-chat`, `character-registry`/`economy-service`/`gamification-service` → `snet-character-sheet`, `sim-clock`/`sim-character-generator` → `snet-simulation`, `stats-ingestor` → `snet-statistics`, `sysadmin-service` → `snet-sysadmin`), followed by Stage 7 `SYSTEM_ADMIN` onboarding (`BOOTSTRAP_ONBOARDING_ONLY`) and Stage 8 `setup-verify`.

---

## 4. Level 3 — Components (Internal Structure of Representative Containers)

Zooming inside individual containers shows the **Go packages and internal structural building blocks** that enforce PrincessPink's domain, security, and performance invariants. Because all 35+ microservices follow a uniform Go architecture, §4.1 establishes the canonical microservice template followed by five deep-dive component diagrams for PrincessPink's most architecturally significant containers.

### 4.1 Canonical Go 1.27+ Microservice Anatomy

Every service under `services/<service-name>/` follows the same clean hexagonal/layered internal structure so contributors can navigate any service immediately:

```mermaid
flowchart TB
    subgraph Svc["[Container: services/<service-name>/] (Static Linux CGO_ENABLED=0 Binary)"]
        CMD["[Component: cmd/<service-name>/main.go]<br/>Subcommands: serve | migrate | bootstrap<br/>-ldflags Version/Commit/BuildDate · SIGTERM Coordinator"]
        CFG["[Component: internal/config]<br/>Wraps libs/config Load[T], *_FILE Secrets & Cloud TLS Fail-Fast"]
        TR["[Component: internal/transport]<br/>Gin HTTP/HTMX · USER_FACING wss:// ·<br/>mTLS gRPC Servers/Clients · NATS Consumers · :9090 Probes/Metrics"]
        DOM["[Component: internal/domain & internal/service]<br/>Pure Domain Types, Invariants, Seeded PRNGs,<br/>Use Cases & Consumer-Side Interfaces (Zero Framework Imports)"]
        REPO["[Component: internal/repository]<br/>pgx/v5 Parameterized Queries · modernc.org/sqlite RO/WAL ·<br/>Blob Lease Adapters · Transactional Outbox Writer"]
        OUT["[Component: internal/outbox]<br/>Background Outbox Relay -> Encrypted NATS JetStream"]
    end

    LIBS["[Shared Modules: libs/]<br/>libs/logging · libs/telemetry · libs/proto · libs/config · libs/uuid"]

    CMD --> CFG & TR & DOM & REPO & OUT
    TR --> DOM
    DOM --> REPO
    REPO --> OUT
    CMD & TR & DOM & REPO & OUT -.-> LIBS
```

### 4.2 Component Diagram: `frontend-gateway` (6-Page Edge, Login Wall & Eco Wake Gate)

`frontend-gateway` (`snet-frontend`, Tier 0) is the sole public HTTP/WebSocket traffic gatekeeper enforcing [`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0010`](ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md), and [`ADR-0022`](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md):

```mermaid
flowchart TB
    Req["HTTPS / wss:// from snet-ingress"]

    subgraph GW["[Container: frontend-gateway] (Go 1.27+ / Gin · snet-frontend · Tier 0)"]
        SecMW["[Component: SecurityHeadersMiddleware]<br/>Strict CSP (zero unsafe-inline), HSTS,<br/>Cache-Control: private, no-store on /auth & auth routes,<br/>Hard 404 Block on /admin/system/* & /setup"]
        AllowRouter["[Component: SixPageAllowListRouter]<br/>Closed Public Allow-List ONLY:<br/>/, /imprint, /privacy, /auth/sign-in,<br/>/auth/sign-up, /auth/password-reset + /static/*"]
        AuthMW["[Component: SessionAndJwksMiddleware]<br/>Verifies Ed25519 Access JWT via Cached JWKS,<br/>HttpOnly/Secure/SameSite=Strict Cookies,<br/>CSRF Synchronizer Token & RBAC Role Matrix"]
        RevCache["[Component: RevocationCacheSubscriber]<br/>NATS Consumer (user.session.revoked,<br/>user.banned, user.gm_role.revoked)<br/>Bounded TTL Deny-List"]
        AuthHandlers["[Component: PublicAuthHandlers]<br/>Renders & Processes /auth/sign-in,<br/>/auth/sign-up (PLAYER|SCIENTIST only),<br/>/auth/password-reset & MFA Challenges"]
        WSGate["[Component: WebSocketUpgradeGuard]<br/>Cookie-Only Auth (Zero ?token=),<br/>Exact Same-Origin Origin Check (Anti-CSWSH)"]
        EcoGate["[Component: EcoReadinessCoordinator]<br/>Login-Wall-Before-Wake Gate:<br/>Queries eco-orchestrator EnsureTierAwake,<br/>Renders /eco/status HTMX Readiness Screen"]
        Proxy["[Component: RoleScopedReverseProxy]<br/>mTLS Forwarding to frontend-website,<br/>frontend-science, frontend-sheets, frontend-gm,<br/>frontend-chat & portrait-renderer"]
    end

    UA["[Container: user-admin] (mTLS gRPC)"]
    ECO["[Container: eco-orchestrator] (mTLS gRPC)"]
    NATS["[Container: NATS JetStream]"]
    Upstreams["[Containers: Downstream frontend-*] (mTLS)"]

    Req --> SecMW --> AllowRouter
    AllowRouter -->|"Auth Routes (3/6)"| AuthHandlers --> UA
    AllowRouter -->|"Public Static (3/6)"| Proxy
    AllowRouter -->|"All Other Routes (Default-Deny)"| AuthMW
    NATS --> RevCache --> AuthMW
    AuthMW -->|"Verify / Refresh / JWKS"| UA
    AuthMW -->|"Upgrade: websocket"| WSGate --> EcoGate
    AuthMW -->|"Authenticated HTTP/HTMX"| EcoGate
    EcoGate -->|"Authorized Role Only"| ECO
    EcoGate -->|"Tier READY"| Proxy --> Upstreams
```

### 4.3 Component Diagram: `user-admin` (Identity, EU GDPR Rights, 4-Role Governance, Groups & Sealed Setup)

`user-admin` (`snet-user-admin`, Tier 0, Phase 1) is the first stateful microservice implemented in PrincessPink ([`ADR-0010`](ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`ADR-0025`](ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)):

```mermaid
flowchart TB
    GRPC["Inbound PQ mTLS gRPC (libs/proto/useradmin/v1)<br/>+ CLI Subcommands (migrate | bootstrap | admin-recover-mfa | gdpr-sweep)"]

    subgraph UA["[Container: user-admin] (Go 1.27.5+ · snet-user-admin · Tier 0)"]
        AuthSvc["[Component: AuthServiceHandler]<br/>Register (PLAYER|SCIENTIST + Art. 7/8 Consents),<br/>Login (incl. PRIVACY_ONLY), VerifyMFA, RefreshSession,<br/>Logout, PasswordReset, GetJWKS & Two-State Presence"]
        Crypto["[Component: CredentialAndMfaEngine]<br/>Bounded-Semaphore Argon2id+AEAD + Dummy Hash,<br/>Per-User user_erasure_keys (ML-KEM-1024 Crypto-Shred),<br/>ML-DSA-65 (+ Ed25519) JWT Signer & HMAC-SHA-384 Blind Index"]
        GdprSvc["[Component: GdprService & RetentionSweeper]<br/>Art. 7 Consent Ledger, Art. 15/20 Portable JSON Export,<br/>Art. 16 Email Rectification, Art. 17 Erasure & Crypto-Shred,<br/>Art. 18 Restriction, Art. 19 Acks, Art. 21 Objections & gdpr-sweep"]
        GovSvc["[Component: RoleGovernanceService]<br/>Sealed BootstrapSystemAdmin (SERIALIZABLE),<br/>Peer GM Promotion, Zero-GM Initial Nomination,<br/>RevokeGameMasterRole & BanUser/UnbanUser"]
        GrpSvc["[Component: GroupService]<br/>Lobby/Active/PAUSED_NO_GM/Archived Lifecycle,<br/>1-PC-Per-Player Enforcement, NPC Activation<br/>& TransferGroupCharacterSeat"]
        AuthzSvc["[Component: AuthorizationService]<br/>Synchronous 4-Role RBAC, Hard SYSTEM_ADMIN Exclusivity,<br/>PRIVACY_ONLY & GDPR_* Scoping, Fresh MFA Step-Up<br/>& Strict 2-Char Scalar AuthorizeSimulationStart"]
        EcoPol["[Component: EcoPolicyService]<br/>MFA-Audited eco_mode_policies &<br/>Active Role-Session Reconciliation"]
        Audit["[Component: ZeroPiiAuditAndOutboxStore]<br/>pgx/v5 Repository (user_admin.* 23 tables),<br/>PG 19 RETURNING OLD, NEW -> zero-PII encrypted audit_logs,<br/>Transactional outbox_events -> OutboxRelay"]
    end

    PG[("[PostgreSQL 19+: user_admin.* · CMK + AEAD + Per-User DEKs]")]
    CR["[Container: character-registry]<br/>(CharacterOwnershipVerifier & ExportCollector mTLS)"]
    NATS[("[NATS JetStream: USERS_GOVERNANCE]")]
    SMTP["[External: Transactional SMTP]"]

    GRPC --> AuthSvc & GdprSvc & GovSvc & GrpSvc & AuthzSvc & EcoPol
    AuthSvc & GdprSvc --> Crypto & Audit
    AuthSvc & GdprSvc -->|"Verify / Email Change / Reset Mail"| SMTP
    GovSvc --> Crypto & Audit
    GrpSvc & GdprSvc -->|"Ownership / Federated Export"| CR
    GrpSvc & AuthzSvc & EcoPol --> Audit
    Audit -->|"TLS 1.3 verify-full"| PG
    Audit -->|"Outbox Relay (PQ TLS 1.3)"| NATS
```

### 4.4 Component Diagram: `character-registry` & `sheet-aggregator` (Temporal Ledger, Lineage ACL & Attribute Fan-Out)

The `character-sheet` namespace (`snet-character-sheet`, Tier 2) separates authoritative temporal writes (`character-registry`) from stateless high-fan-out reads (`sheet-aggregator` + `attr-*`), structurally protecting `REPLAY_IMMUTABLE` history, 3-field non-owned lineage redaction, and head-and-shoulders portrait safety:

```mermaid
flowchart TB
    Callers["frontend-sheets / frontend-gm / portrait-renderer / sim-* (mTLS gRPC)"]

    subgraph SA["[Container: sheet-aggregator] (Tier 2A · Zero DB Creds)"]
        Cache["[Component: ViewerPartitionedCache]<br/>Keyed by (character_uuid, sim_tick, viewer_user_id);<br/>Segment-Scoped Immutable Cache + Segment/Pregnancy Invalidation"]
        FanOut["[Component: ErrgroupFanoutOrchestrator]<br/>Bounded Parallel gRPC Calls with Per-Call Deadlines<br/>& Graceful Degradation Markers"]
        Fog["[Component: DiscoveryModeFilter]<br/>Applies REALISTIC_FOG (incl. Earlier-Era Death Masking)<br/>& Signals is_immutable_replay / is_projected_unsimulated"]
    end

    subgraph CR["[Container: character-registry] (Tier 2B · Sole Writer of character_registry.*)"]
        Ledger["[Component: TemporalLedgerEngine]<br/>Disjoint character_simulated_segments (GiST),<br/>3-Regime GetCharacterStateAtSimTick (Pure Gap Projection),<br/>Irreversible post_death_gap_decision & §2.8.3 Pregnancy Allow-List"]
        WinVal["[Component: BiologicalWindowValidator]<br/>Canonical-UUID FOR UPDATE Locks:<br/>Fixed-T_sim Non-Aging ValidateSimulationPairAndTimelines<br/>& 6-Gate Full-Lifespan ValidateFemaleBiologicalWindow"]
        LinACL["[Component: LineageProjectionEngine (ACL)]<br/>Bounded PG 19 WITH RECURSIVE ... CYCLE / SQL-PGQ DAG;<br/>Compile-Time oneof OwnedLineageNode vs.<br/>3-Field RedactedLineageNode(uuid, name, dob)"]
        Xfer["[Component: TransferCoordinator]<br/>GIFT/REQUEST, Dual Acceptance CHECK,<br/>Lazy 7d UTC Expiry + 3x Prolongation,<br/>GM Reversal (IN_GROUP Active Only) & Archive Sealing"]
        DesireOv["[Component: GroupDesireCheckpointStore]<br/>Isolates REPLAY_IMMUTABLE Encounter DP Depletion<br/>Without Mutating Canonical History (ADR-0020)"]
    end

    ATTR_GEN["[Containers: Universal & Gender-Filtered attr-*]<br/>(incl. attr-desire-points & attr-breast-size)"]
    ATTR_POR["[Container: attr-portrait-traits]<br/>Facial Phenotype ONLY — Zero Breast Access"]
    PG[("[PostgreSQL 19+: character_registry.* · CMK + AEAD]")]
    NATS[("[NATS JetStream: SIMULATION_LIFECYCLE]")]

    Callers --> Cache & Ledger & WinVal & LinACL & Xfer
    Cache --> FanOut
    FanOut --> Ledger & LinACL & DesireOv
    FanOut -->|"Parallel mTLS gRPC"| ATTR_GEN
    FanOut -->|"Facial Traits Only"| ATTR_POR
    FanOut --> Fog
    Ledger & WinVal & LinACL & Xfer & DesireOv -->|"TLS 1.3 verify-full"| PG
    Ledger & Xfer -->|"Transactional Outbox"| NATS
    NATS -->|"Invalidation Events"| Cache
```

### 4.5 Component Diagram: Simulation Pipeline & Gamete SQLite Engine (`sim-*`)

The `simulation` namespace (`snet-simulation`, Tiers 4A / 4B) guarantees deterministic reproducibility, biological-law fidelity, consensual `0 DP` gating, and Eco Modus-safe SQLite lifecycle management across all 18 `sim-*` microservices:

```mermaid
flowchart TB
    Trigger["GM Action / Player Standalone / sim-clock Tick (mTLS gRPC & NATS)"]

    subgraph Control["Tier 4A Coordinators (sim-roleplay & sim-character-generator)"]
        Seed["[Component: DeterministicPrngSeeder]<br/>math/rand/v2 Seeded Strictly From<br/>(group_id, sim_tick, event_id) or (standalone, run_id, sim_tick)"]
        PairGate["[Component: ConsensualAndBiologicalGate]<br/>Enforces 1 MALE + 1 FEMALE Scalar Pair,<br/>0 DP / Male Refractory Zero-Erection Lock (ADR-0020),<br/>Mastalgia comfort_factor & Age-Modulated Male Visual Affinity (ADR-0021)"]
        RPCheck["[Component: TabletopCheckAndEventEngine]<br/>AD&D d20 Checks, GM-Only RP Elements<br/>(incl. FEMALE_ORGASM CLITORAL vs. VAGINAL)"]
    end

    subgraph Workers["Tier 4B Gamete & Lifecycle Workers (sim-egg-*, sim-ejaculation, sim-sperm-race, sim-gamete-surface, sim-conception, sim-dna, sim-mortality...)"]
        RefLoader["[Component: VerifiedSqliteReferenceLoader]<br/>Verifies ML-DSA-65 + SHA-384 Manifest on Startup;<br/>Opens mode=ro&immutable=1 (Zero Hardcoded Magic Numbers)"]
        EggHydr["[Component: EggReserveHydratorAndFlusher]<br/>Validates Canonical UUID Filename via libs/uuid;<br/>sqlitevfs + ppenc-stream1 Blob Hydration & Lease Lock;<br/>SIGTERM PRAGMA wal_checkpoint(TRUNCATE) + Seal Flush"]
        EjacBld["[Component: EjaculationCohortBuilder]<br/>Single-Batch tmpfs/sqlitevfs Build -> ppenc-stream1 -> Blob"]
        BioEval["[Component: GameteAndMortalityEvaluators]<br/>Meiosis, Surface-Fit Selection (Fastest != Auto-Win),<br/>ABO/RhD Diploid Synthesis, Prenatal Loss &<br/>Competing-Risk Breast-Cancer Natural Mortality"]
    end

    CR["[Container: character-registry] (mTLS gRPC)"]
    UA["[Container: user-admin] (AuthorizeSimulationStart)"]
    NATS[("[NATS JetStream: SIMULATION_LIFECYCLE]")]
    BLOB[("[Azure Blob Storage: egg-reserves & ejaculation-cohorts]")]

    Trigger --> PairGate & RPCheck
    PairGate -->|"Authorize & Lock Pair"| UA & CR
    PairGate & RPCheck --> Seed --> BioEval
    RefLoader --> PairGate & BioEval
    EggHydr <-->|"HTTPS TLS 1.3 Lease"| BLOB
    EjacBld -->|"HTTPS TLS 1.3 Seal"| BLOB
    EggHydr & EjacBld --> BioEval
    BioEval -->|"Canonical Writes & History"| CR
    BioEval -->|"Versioned Domain Events"| NATS
```

### 4.6 Component Diagram: Biology Statistics CQRS (`stats-*`) & Private Technical SysAdmin (`sysadmin-service`)

Two security-critical isolation domains showcase PrincessPink's **Anti-Corruption Layer (CQRS)** (`ADR-0015`) and **Separate Ways Control Plane** (`ADR-0016`) patterns:

```mermaid
flowchart TB
    subgraph StatDomain["snet-statistics (Tier 1 · Zero PII · Zero OLTP Route)"]
        NATS_IN["NATS SIMULATION_LIFECYCLE<br/>(Durable Pull Consumer)"] --> DeID["[Component: stats-ingestor / DeIdentificationACL]<br/>Strips Names, Emails & Raw UUIDs;<br/>Computes Keyed HMAC-SHA-384 (STATS_HMAC_PEPPER_FILE)"]
        DeID --> StatsDB[("[PostgreSQL 19+: stats.*<br/>stats_app Role ONLY · CMK + AEAD]")]
        SciReq["frontend-science (mTLS gRPC)"] --> SciAuth["[Component: stats-aggregator / ScientistRbacGuard]<br/>Synchronous user-admin AuthorizeAction (SCIENTIST / Admin Review)"]
        SciAuth --> SciFan["[Component: stats-aggregator / CalculatorFanout]<br/>errgroup Across 5 Pure-Go stats-* Calculators"]
        SciFan --> SDC["[Component: stats-aggregator / DisclosureControlEngine]<br/>Enforces k-Anonymity (k >= 10),<br/>Complementary Secondary Suppression & Quantile Binning"]
        SDC --> ExpAud["[Component: stats-aggregator / AggregateExportAuditor]<br/>CSV/JSON Aggregate Only -> stats.export_audits & user_admin.audit_logs"]
        SciAuth --> ChangeReq["[Component: stats-aggregator / ResearchChangeRequestSvc]<br/>Literature-Cited Proposals (DOI/PMID) -> stats.research_change_*<br/>(Zero Live Runtime Mutation · Verified Release Cycle)"]
        SciFan & ChangeReq --> StatsDB
    end

    subgraph SysDomain["snet-sysadmin (Strictly Private ILB · 404 on Public Edge)"]
        OpReq["frontend-sysadmin (mTLS gRPC)"] --> StepUp["[Component: sysadmin-service / StepUpAuthGuard]<br/>Synchronous SYSTEM_ADMIN + MFA +<br/>Fresh <= 5m Step-Up & Optional Dual Approval"]
        StepUp --> Reg["[Component: sysadmin-service / ClosedActionRegistry]<br/>Compile-Time Typed Actions (READ_ONLY / MUTATION / HIGH_IMPACT)<br/>Zero Arbitrary Shell / SQL / kubectl exec"]
        Reg --> Lock["[Component: sysadmin-service / ActionLockAndAuditStore]<br/>Distributed sysadmin.action_locks &<br/>Immutable sysadmin.action_executions"]
        Lock --> GoExec["[Component: Pure-Go SDK & gRPC Executor (~90%)]<br/>azure-sdk-for-go (id-princesspink-sysadmin-<env>),<br/>k8s client-go & Internal mTLS gRPC Ops"]
        Lock --> JobDisp["[Component: Ephemeral AzCliJobDispatcher (~10%)]<br/>Spawns sysadmin-azcli-runner Job:<br/>Go Wrapper -> exec.CommandContext(/usr/bin/az, fixedArgv)"]
        Lock --> SysDB[("[PostgreSQL 19+: sysadmin.*<br/>SYSADMIN_KEK_FILE · Zero Grants on Gameplay/PII]")]
    end
```

---

## 5. Level 4 — Code (Go Multi-Module Layout, Interfaces, Contracts & Physical Schemas)

### 5.1 Open-Source C4 Level 4 Principle (Live Contracts Over Stale Diagrams)

Following Simon Brown's C4 best practices, **Level 4 (Code) diagrams are intentionally kept lightweight and never manually duplicated for every struct or function**. Modern IDEs (such as **JetBrains GoLand** type hierarchy, call-graph, and UML diagram generators) and Go's built-in tooling (`make doc` / `go doc -all -ex`) derive exact code-level views directly from source code on demand.

Instead of brittle, rapidly outdated box-and-arrow diagrams of every Go struct, Level 4 in PrincessPink anchors the architecture directly to **four living, compiler- and CI-enforced source artifacts**:

1. The **Go 1.27.5+ Multi-Module Repository (`go 1.27.5`, `GOWORK=off` in CI; optional local gitignored `go.work`)** and `internal/` encapsulation boundary.
2. The **6 Shared Platform Libraries (`libs/*`, incl. `libs/crypto`)** and **consumer-side Go interfaces**.
3. The **Contract-First Protobuf, OpenAPI 3.1.0, and WebSocket Specifications (`docs/api/` & `libs/proto/`)** enforced by `buf lint`, `buf breaking`, and `make proto-gen-check`.
4. The **≥3NF Strictly Acyclic Column-/Field-Encrypted PostgreSQL 19+ and SQLite Physical DDL (`docs/domain/data-models.md`)**.

### 5.2 Multi-Module Go 1.27.5+ Repository Layout (Optional Local `go.work`)

```text
princesspink/                                  # Multi-module Go 1.27.5+ repository (no root go.mod; go.work gitignored)
├── Makefile                                   # Linux-only (GOOS=linux, CGO_ENABLED=0) build/test/lint/Compose CLI
├── compose.yaml                               # Local Linux stack: postgres:19-alpine, AES-256 NATS, optional observability
├── deploy/local/                              # Local Linux init SQL, NATS stream defs, secrets generator & observability configs
├── .golangci.yml                              # golangci-lint v2 (ADR-0014 docs, gosec, sloglint, spancheck, protogetter)
├── qodana.yaml                                # JetBrains Qodana Go static analysis & doc gate (bootstrap: make deps)
├── libs/                                      # All 6 mandatory shared platform modules (zero service business logic)
│   ├── logging/                               # ADR-0003: log/slog JSON ContextHandler, PII ReplaceAttr, Gin/gRPC/NATS hooks
│   ├── telemetry/                             # ADR-0004: OTel Init/Shutdown, W3C NATSHeaderCarrier, :9090 probes & metrics
│   ├── proto/                                 # ADR-0005: buf-governed .proto contracts, committed gen/go/, PQ mTLS grpcutil
│   ├── config/                                # ADR-0006: generic Load[T], *_FILE secrets/KEKs, config.Secret, PQ TLS fail-fast
│   ├── uuid/                                  # ADR-0007: RFC 9562 UUIDv7 NewV7/ParseNonNil & EggReserveFilename/EjaculationFilename
│   └── crypto/                                # ADR-0024: ppenc1 AEAD, HMAC-SHA-384 blind idx, ML-KEM-1024 HPKE, ML-DSA, sqlitevfs
└── services/                                  # 35+ independently versioned Go microservices (strict internal/ boundary)
    └── <service-name>/
        ├── go.mod                             # Standalone module (zero cross-service internal/ imports possible)
        ├── VERSION                            # Independent SemVer (e.g. 0.1.0 -> tag <service-name>/v0.1.0)
        ├── README.md                          # ADR-0014 compulsory service contract, env vars, schema & ADR links
        ├── CHANGELOG.md                       # Keep a Changelog per-service history (#16)
        ├── Dockerfile                         # Multi-stage Linux CGO_ENABLED=0 -> distroless/static:nonroot
        ├── cmd/<service-name>/main.go         # Entrypoint: serve | migrate | bootstrap + -ldflags Version/Commit/BuildDate
        └── internal/                          # Compiler-enforced private packages (each multi-file pkg has doc.go)
            ├── config/                        # Service Config struct embedding libs/config shared blocks
            ├── domain/                        # Domain types, invariants, sentinel errors (zero I/O)
            ├── service/                       # Use cases + small consumer-side interfaces
            ├── transport/                     # gRPC handlers / Gin HTTP / HTMX / USER_FACING wss:// / NATS consumers
            ├── repository/                    # pgx/v5 queries, migrations/, modernc.org/sqlite & Blob adapters
            └── outbox/                        # Transactional outbox relay -> NATS JetStream
```

### 5.3 Representative Code-Level Contracts & Interfaces (`libs/*` & Core Services)

The class diagram below illustrates how PrincessPink's key architectural invariants are **structurally encoded directly into Go types and Protobuf contracts** (preventing bugs at compile time rather than relying on runtime conventions):

```mermaid
classDiagram
    class ConfigLoader {
        <<libs/config>>
        +Load~T~(ctx context.Context) (T, error)
        +ValidateCloudTLS(env Environment) error
    }
    class Secret {
        <<libs/config>>
        -raw string
        +String() string
        +MarshalJSON() ([]byte, error)
        +LogValue() slog.Value
        +Expose() string
    }
    class ContextLogger {
        <<libs/logging>>
        +New(cfg LogConfig, info BuildInfo) *slog.Logger
        +ReplaceSensitiveAttr(groups []string, a slog.Attr) slog.Attr
        +WithDomainContext(ctx, corrID, userID, groupID, charID) context.Context
    }
    class TelemetryRuntime {
        <<libs/telemetry>>
        +Init(ctx context.Context, cfg TelemetryConfig) (*Runtime, error)
        +Shutdown(ctx context.Context) error
        +RegisterReadinessCheck(name string, fn CheckFunc)
    }
    class UuidUtil {
        <<libs/uuid>>
        +NewV7() (UUID, error)
        +ParseNonNil(raw string) (UUID, error)
        +EggReserveFilename(characterID UUID) (string, error)
        +EjaculationFilename(eventID UUID) (string, error)
    }
    class CryptoPrimitives {
        <<libs/crypto>>
        +Seal(aad, plaintext) ([]byte, error)
        +Open(aad, ciphertext) ([]byte, error)
        +BlindIndex(normalized string) ([]byte, error)
        +WrapDEK(recipient, dek) ([]byte, error)
        +SignJWS(claims) (string, error)
    }

    class RegistrationRole {
        <<proto enum: useradmin.v1>>
        REGISTRATION_ROLE_PLAYER
        REGISTRATION_ROLE_SCIENTIST
    }
    class AuthorizeSimulationStartRequest {
        <<proto message: useradmin.v1>>
        +SimulationScope scope
        +Uuid actor_user_id
        +Uuid group_id
        +Uuid male_character_id
        +Uuid female_character_id
        +SimTick simulated_at_sim
    }
    class CharacterOwnershipVerifier {
        <<Go consumer interface: user-admin/internal/service>>
        +VerifyEraAliveOwnedCharacter(ctx, userID, charID, groupID, simTick) error
        +VerifyUnownedNpcEligible(ctx, charID, groupID, simTick) error
    }
    class AttributeCalculator {
        <<proto service: attribute.v1>>
        +Calculate(ctx, CalculateRequest) (CalculateResponse, error)
    }
    class LineageNode {
        <<proto oneof ACL: character.v1>>
        +OwnedLineageNode owned_view
        +RedactedLineageNode redacted_view
    }
    class RedactedLineageNode {
        <<strict 3-field projection>>
        +Uuid character_uuid
        +string name
        +SimDate date_of_birth
    }

    ConfigLoader --> Secret : loads *_FILE into
    LineageNode *-- RedactedLineageNode : non-owned branch
    AuthorizeSimulationStartRequest ..> UuidUtil : strictly 2 scalar UUIDs (never array)
    CharacterOwnershipVerifier ..> UuidUtil : validates canonical IDs
    ContextLogger ..> TelemetryRuntime : reads trace_id & span_id
```

Key compile-time guarantees highlighted above:
- **`RegistrationRole` Enum ([`auth.proto`](../../libs/proto/princesspink/useradmin/v1/auth.proto)):** Physically omits `GAME_MASTER` and `SYSTEM_ADMIN` so public `/auth/sign-up` can never register privileged roles.
- **`AuthorizeSimulationStartRequest` ([`group.proto`](../../libs/proto/princesspink/useradmin/v1/group.proto)):** Uses two scalar `Uuid` fields (`male_character_id` and `female_character_id`, never a repeated list), structurally enforcing PrincessPink's strict **2-character (`1 MALE + 1 FEMALE`, never >2)** rule (`Concept §2.10`).
- **`LineageNode` `oneof` (`OwnedLineageNode` | `RedactedLineageNode`):** Structurally prevents non-owned character fields (owner, portrait, death date, clinical stats) from ever being serialized across the `character-registry` boundary (`Concept §2.12`).
- **`config.Secret` & `EncryptionConfig` (`ADR-0006`, `ADR-0024`):** Structurally guarantee secrets and KEKs loaded via `*_FILE` always serialize and log as `"[REDACTED]"`, while enforcing Post-Quantum Hybrid TLS 1.3 (`TLS_PQ_REQUIRED=true`) and PostgreSQL 19+ guardrails (`io_min_workers`/`io_max_workers`, rejecting `io_workers` and `io_uring`) fail-fast at startup.
- **`libs/crypto` (`ADR-0024`):** Centralizes pure-Go `ppenc1` AEAD with mandatory structured AAD, 48-byte `HMAC-SHA-384` blind indexes, `hpke.MLKEM1024P384()` DEK wrapping, FIPS 204 `ML-DSA-65`/`87` signing, `ppenc-stream1` Blob AEAD, and pure-Go `sqlitevfs` encrypted page+WAL storage across all stateful services (`CGO_ENABLED=0`).
- **Consumer-Side Interfaces (Effective Go / `AGENTS.md §5.1`):** Services define small interfaces at the consumer side (such as `CharacterOwnershipVerifier` inside `user-admin/internal/service`), enabling clean Phase 1 unit tests before `character-registry` exists in Phase 2.

### 5.4 Direct Mapping to Authoritative Code, API & Schema Artifacts

| Level 4 Dimension | Authoritative Source Location | Automated Enforcement Gate |
| :--- | :--- | :--- |
| **Protobuf gRPC & NATS Event Contracts** | **[`libs/proto/`](../../libs/proto/buf.yaml)** (`common/v1`, `useradmin/v1`; promoted from Phase 0 `docs/api/proto/` per [`docs/api/README.md` §1.1](../api/README.md#11-phase-0--phase-1-single-source-of-truth-promotion-rule)) | `make proto-lint` (`STANDARD` + `COMMENTS`), `make proto-breaking` (`--against '.git#branch=main,subdir=libs/proto'`), `make proto-gen-check` |
| **External HTTP / OpenAPI 3.1.0 Specs** | [`docs/api/openapi/edge-auth-groups-v1.yaml`](../api/openapi/edge-auth-groups-v1.yaml) (and Phase 2–5 domain specs indexed in [`docs/api/README.md`](../api/README.md)) | OpenAPI schema validation, RFC 9457 Problem Details compliance, Stage 8 `setup-verify` 6-page allow-list test |
| **WebSocket Classification & Frame Contracts** | [`docs/api/websockets/websocket-contracts-v1.md`](../api/websockets/websocket-contracts-v1.md) (`USER_FACING` vs. `INTERNAL_DATA_TRANSFER`) | PR review against [`ADR-0022`](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md), `ws_class` metric checks, integration handshake/revocation tests |
| **PostgreSQL 19+ Physical DDL (9 Encrypted Schemas)** | [`docs/domain/data-models.md` §4–§5](../domain/data-models.md#5-authoritative-postgresql-19-schemas-by-bounded-context) (≥3NF, zero cycles, `uuidv7()`, `RETURNING OLD, NEW`, `REPACK (CONCURRENTLY)`, `encryption_keys`, Tier 1–3 AEAD & blind indexes, incl. Phase 3 `economy.*`) | Per-service `<service> migrate` Jobs, `make test-integration` (`postgres:19-alpine` Testcontainers), Stage 8 schema role-isolation & encryption probe |
| **SQLite Physical DDL (4 Encrypted Persistence Patterns)** | [`docs/domain/data-models.md` §6](../domain/data-models.md#6-local--artifact-sqlite-data-models-simulation--reference-context) (`sqlitevfs` + `ppenc-stream1` `egg_reserve`/`ejaculation`, `ML-DSA-65`-signed reference curves, encrypted writable WAL) | Stage 4 `ML-DSA-65` & `SHA-384` manifest verification, `make test-sim` (`//go:build simulation`), `CGO_ENABLED=0` `modernc.org/sqlite` build check |
| **Go Code Quality, Safety & Compulsory Docs** | Root [`.golangci.yml`](../../.golangci.yml), [`qodana.yaml`](../../qodana.yaml), [`Makefile`](../../Makefile), [`AGENTS.md`](../../AGENTS.md) | `make check`, `make gosec`, `make doc`, `make qodana`, `make vuln`, `make docker-scan`, Linux-only `GOOS := linux` & `require-linux-host` guards (`ADR-0023`) |

---

## 6. Architecture Documentation Maintenance & Evolution Rules

To keep PrincessPink's C4 architecture living and trustworthy across Phases 1–5 (avoiding the classic open-source drift between architecture docs and code), pull requests **must** update [`system-context.md`](system-context.md) and [`c4-model.md`](c4-model.md) atomically whenever any of the following occur:

1. **Adding or Retiring a Microservice or Data Store:** Update the Level 2 Container Diagram (§3.1), Domain Container Catalog (§3.2), and corresponding Bounded Context / Subnet table (`ADR-0012`, `docs/domain/data-models.md`).
2. **Adding or Modifying a WebSocket (`ADR-0022`):** Register the endpoint in [`docs/api/websockets/websocket-contracts-v1.md`](../api/websockets/websocket-contracts-v1.md) and reflect its `USER_FACING` UI counterpart or `INTERNAL_DATA_TRANSFER` asking-service link in §3.4.
3. **Introducing an External Cloud Service or Changing Subnets / Eco Tiers:** Update [`system-context.md`](system-context.md) §2.3, §4.2, and §4.4 alongside the relevant ADR (`ADR-0012`, `ADR-0016`, `ADR-0018`).
4. **Evolving Protobuf & OpenAPI Contracts:** Keep §5.3–§5.4 synchronized whenever new Protobuf packages are added under `libs/proto/` (promoted from retired Phase 0 `docs/api/proto/` in `P1-06` / `#107`) or new OpenAPI/WebSocket specs are added under `docs/api/`.
5. **Adding Local Compose Profiles or `Makefile` Targets:** Keep [`system-context.md`](system-context.md) §5.4 aligned with root [`Makefile`](../../Makefile) and `compose.yaml`.
