# PrincessPink — Domain Data Models & Bounded Contexts

- **Status:** Authoritative Specification *(Phase 0 Complete — Gate 3 / Issue `#51`, Reconciled via Phase 0 Exit Audit `#54`, Amended `2026-12-05` via `#128` / `P1-81`: Upgraded to PostgreSQL 19+ and Added Encryption at Rest + Column-Level & Field-Level Encryption Across All PostgreSQL & SQLite Schemas per [`ADR-0001`](../architecture/ADR-0001-minimum-postgresql-version.md) & [`ADR-0024`](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md); governs migrations across Phases 1–5)*
- **Last Updated:** 2026-12-05
- **Authoritative References:** [`docs/Concept.md`](../Concept.md), [`docs/ROADMAP.md`](../ROADMAP.md), [`docs/SETUP.md`](../SETUP.md), [`AGENTS.md`](../../AGENTS.md), [`ADR-0001`](../architecture/ADR-0001-minimum-postgresql-version.md)–[`ADR-0024`](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)

---

## Table of Contents

- [1. Overview, Normalization Principles & Anti-Coupling Governance](#1-overview-normalization-principles--anti-coupling-governance)
- [2. Bounded Contexts & Microservice Ownership](#2-bounded-contexts--microservice-ownership)
  - [2.1 Context Map & DDD Integration Patterns](#21-context-map--ddd-integration-patterns)
  - [2.2 Complete Microservice-to-Bounded-Context Ownership Matrix](#22-complete-microservice-to-bounded-context-ownership-matrix)
  - [2.3 Monorepo Anti-Coupling Rules](#23-monorepo-anti-coupling-rules)
- [3. Normalization Audit (≥3NF) & Anti-Over-Normalization Ledger](#3-normalization-audit-3nf--anti-over-normalization-ledger)
  - [3.1 Concrete 1NF / 2NF / 3NF Normalizations Applied](#31-concrete-1nf--2nf--3nf-normalizations-applied)
  - [3.2 Pragmatic Anti-Over-Normalization & Deliberate Denormalizations](#32-pragmatic-anti-over-normalization--deliberate-denormalizations)
- [4. Acyclic Table Dependency Guarantee (Cycle Resolution into Trees & DAGs)](#4-acyclic-table-dependency-guarantee-cycle-resolution-into-trees--dags)
  - [4.1 Resolved Cycle #1: `website.pages` ⇄ `website.page_revisions` → Strict 3-Level Tree](#41-resolved-cycle-1-websitepages--websitepage_revisions--strict-3-level-tree)
  - [4.2 Resolved Cycle #2: `character_registry.characters` Self-FK → Separate Acyclic Edge Table](#42-resolved-cycle-2-character_registrycharacters-self-fk--separate-acyclic-edge-table)
  - [4.3 Resolved Cycle #3: Cross-Schema `user_admin` ⇄ `character_registry` Coupling](#43-resolved-cycle-3-cross-schema-user_admin--character_registry-coupling)
  - [4.4 Prevented Self-Cycle #4: `user_admin.sessions` Token Rotation Chain](#44-prevented-self-cycle-4-user_adminsessions-token-rotation-chain)
  - [4.5 Master Topological Dependency Level Matrix (All 8 Schemas)](#45-master-topological-dependency-level-matrix-all-8-schemas)
- [5. Authoritative PostgreSQL 19+ Schemas by Bounded Context](#5-authoritative-postgresql-19-schemas-by-bounded-context)
  - [5.1 Bounded Context 1 — Identity, Auth, RBAC & Group Governance (`user_admin.*`)](#51-bounded-context-1--identity-auth-rbac--group-governance-user_admin)
  - [5.2 Bounded Context 2 — Built-In Static Website & Authenticated Portal (`website.*`)](#52-bounded-context-2--built-in-static-website--authenticated-portal-website)
  - [5.3 Bounded Context 3 — Real-Time World, Group & Direct Chat (`chat.*`)](#53-bounded-context-3--real-time-world-group--direct-chat-chat)
  - [5.4 Bounded Context 4 — Character Registry, Biology, Lineage & Transfers (`character_registry.*`)](#54-bounded-context-4--character-registry-biology-lineage--transfers-character_registry)
  - [5.5 Bounded Context 5 — Per-Group Simulation Time Engine (`sim_clock.*`)](#55-bounded-context-5--per-group-simulation-time-engine-sim_clock)
  - [5.6 Bounded Context 6 — Scientific Gamification & AD&D Player Progression (`gamification.*`)](#56-bounded-context-6--scientific-gamification--add-player-progression-gamification)
  - [5.7 Bounded Context 7 — De-Identified Biology Statistics CQRS Read Models (`stats.*`)](#57-bounded-context-7--de-identified-biology-statistics-cqrs-read-models-stats)
  - [5.8 Bounded Context 8 — Private Technical System Administration (`sysadmin.*`)](#58-bounded-context-8--private-technical-system-administration-sysadmin)
- [6. Local & Artifact SQLite Data Models (Simulation & Reference Context)](#6-local--artifact-sqlite-data-models-simulation--reference-context)
  - [6.1 Per-Female Egg-Reserve SQLite (`egg_reserve_<character_uuid>.sqlite`)](#61-per-female-egg-reserve-sqlite-egg_reserve_character_uuidsqlite)
  - [6.2 Per-Ejaculation Sperm-Cohort SQLite (`ejaculation_<event_uuid>.sqlite`)](#62-per-ejaculation-sperm-cohort-sqlite-ejaculation_event_uuidsqlite)
  - [6.3 Versioned Read-Only Scientific Reference SQLite Datasets](#63-versioned-read-only-scientific-reference-sqlite-datasets)
  - [6.4 Optional Writable Ephemeral Simulation SQLite (`StatefulSet`)](#64-optional-writable-ephemeral-simulation-sqlite-statefulset)
- [7. Cross-Cutting Data Governance, Encryption at Rest, Partitioning & Migration Order](#7-cross-cutting-data-governance-encryption-at-rest-partitioning--migration-order)

---

## 1. Overview, Normalization Principles & Anti-Coupling Governance

This document is the authoritative **physical data model and Domain-Driven Design (DDD) Bounded Context specification** for **PrincessPink**. While [`docs/Concept.md`](../Concept.md) defines the high-level domain entities and biological/gameplay rules, this specification translates every domain entity across [`ADR-0001`](../architecture/ADR-0001-minimum-postgresql-version.md)–[`ADR-0024`](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) into **≥3NF, strictly acyclic, quantum-safe encrypted, production-ready PostgreSQL 19+ schemas and local SQLite structures** with unambiguous microservice ownership.

Every schema in PrincessPink is governed by six non-negotiable engineering laws:

1. **Normalized to at Least Third Normal Form (≥3NF):**
   - **1NF:** All relational columns are atomic; repeating sets (e.g., page RBAC roles, menstrual cycles, biological parent edges) are modeled as dedicated child tables rather than comma-separated strings or unconstrained arrays.
   - **2NF:** Every non-key attribute on composite-key tables depends on the **entire** primary key (no partial-key dependencies).
   - **3NF:** Every non-key attribute depends strictly on the primary key—not transitively on another non-key column (eliminating update anomalies such as `drug_code → eligible_gender`, `page_type → access_scope`, `simulation_run_id → roleplay_event_id`, or mutable rollup columns drifting from child rows).
2. **Pragmatic Anti-Over-Normalization (Performance-Aware Modeling):**
   - Normalization stops where further splitting harms OLTP/OLAP latency, forces excessive multi-way JOINs on hot paths, or corrupts immutable historical audit records. Every deliberate denormalization (frontier profile caches, closed `CHECK` enums, validated `JSONB` configs, CQRS analytical facts, and immutable audit snapshots) is explicitly justified and guarded in [§3.2](#32-pragmatic-anti-over-normalization--deliberate-denormalizations).
3. **Zero Cyclic Table Dependencies (Strict Tree / DAG Resolution):**
   - Within every PostgreSQL schema and SQLite database, the directed foreign-key graph $G = (V, E)$ (where an edge $A \to B$ means table $A$ holds a `FOREIGN KEY` referencing table $B$) **must contain zero directed cycles**—including **zero 2-table mutual FK loops** and **zero 1-table self-referential FK loops**. Every schema resolves cleanly into a topological tree or DAG ([§4](#4-acyclic-table-dependency-guarantee-cycle-resolution-into-trees--dags)).
4. **Hard Bounded-Context Isolation (Monorepo Anti-Coupling):**
   - Because PrincessPink is organized as a multi-module Go repository (`libs/*` + `services/*`, with optional local gitignored `go.work`), preventing accidental cross-service coupling is mandatory. Each of the **8 PostgreSQL 19+ schemas** is owned by a single bounded context, accessed strictly through dedicated `<schema>_migrator` (DDL Jobs only) and `<schema>_app` (DML pods only) database roles and its **own isolated Root KEK** ([ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)), with **zero cross-schema PostgreSQL foreign keys**, **zero cross-schema SQL grants**, **zero direct DB access from `frontend-*` or stateless calculators**, and **zero cross-service `internal/` Go imports**.
5. **PostgreSQL 19+, Quantum-Safe Encryption at Rest & Column-/Field-Level Encryption ([ADR-0001](../architecture/ADR-0001-minimum-postgresql-version.md), [ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)):**
   - All entity primary keys use native RFC 9562 **`uuidv7()`** ([ADR-0001](../architecture/ADR-0001-minimum-postgresql-version.md), [ADR-0007](../architecture/ADR-0007-shared-uuid-utilities.md)); security secrets/tokens use `crypto/rand` (≥256-bit) stored strictly as **SHA-384** / **HMAC-SHA-384** digests (48 bytes).
   - **Data on Disk (Layer 1):** Azure Database for PostgreSQL 19+ Flexible Server enforces Double Encryption at Rest (Storage Infrastructure Encryption + Managed HSM CMK) & optional Confidential VMs; AKS disks/PVCs and NATS JetStream enable CMK + native AES-256 disk encryption; Azure Blob Storage enforces Double Encryption + CMK + client-side chunked AEAD (`ppenc-stream1`); active SQLite databases encrypt every disk/WAL page via pure-Go `libs/crypto/sqlitevfs` (`CGO_ENABLED=0`).
   - **Column-Level & Field-Level Encryption (Layers 2–4):** Every schema includes a Level-0 `<schema>.encryption_keys` DEK ring (KEK-wrapped via Go 1.27.4 `hpke.MLKEM1024P384() + HKDF-SHA-384 + AES-256-GCM`) and classifies every column/JSONB field into **Tier 0** (`TIER_0_PUBLIC_STRUCTURAL`), **Tier 1** (`TIER_1_BLIND_INDEXED`: `*_enc BYTEA` + 48-byte `HMAC-SHA-384` `*_bidx`), **Tier 2** (`TIER_2_COLUMN_ENCRYPTED`: `*_enc BYTEA`/`BLOB` using `ppenc1` AEAD with mandatory row+column AAD), or **Tier 3** (`TIER_3_FIELD_ENCRYPTED_JSONB`: sensitive JSONB fields sealed via `{"_ppenc": "<base64url(ppenc1)>"}` with JSON-pointer AAD).
6. **Content Safety, Transport & Privacy Invariants:**
   - All cloud connections enforce **Post-Quantum Hybrid TLS 1.3** (`sslmode=verify-full` for PostgreSQL 19+ inside private `snet-postgresql`; [ADR-0012](../architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)).
   - All schemas uphold PrincessPink's **zero-violence, zero-nudity** policy, `REALISTIC_FOG` clinical concealment, compile-time 3-field non-owned lineage redaction (`uuid`, `name`, `date_of_birth`), `portrait-renderer` isolation from female clinical breast attributes ([ADR-0021](../architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md)), and `k >= 10` statistical disclosure control ([ADR-0015](../architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)).

---

## 2. Bounded Contexts & Microservice Ownership

### 2.1 Context Map & DDD Integration Patterns

PrincessPink partitions its domain into **nine (9) explicit Bounded Contexts** (8 PostgreSQL 19+ transactional/analytical contexts + 1 Simulation Gamete & Reference SQLite Context) fronted by stateless Edge Presentation BFFs (`frontend-*`) and a stateless Eco Modus Orchestration context (`eco-orchestrator`).

```mermaid
flowchart TB
    subgraph Edge["Presentation & Edge BFFs (Stateless — Zero Direct DB Access)"]
        GW["frontend-gateway\n(6-Page Public Allow-List\n& Default-Deny Login Wall)"]
        FW["frontend-website"]
        FS["frontend-sheets"]
        FG["frontend-gm"]
        FC["frontend-chat\n(USER_FACING wss://)"]
        FSci["frontend-science"]
        PR["portrait-renderer\n(Head & Shoulders Only)"]
        FSys["frontend-sysadmin\n(Private snet-sysadmin Only)"]
    end

    subgraph BC1["BC-1: Identity, RBAC & Groups\nSchema: user_admin.*"]
        UA["user-admin\n(OHS / Published Language)"]
    end

    subgraph BC2["BC-2: Static Website & Portal\nSchema: website.*"]
        WS["website-service"]
    end

    subgraph BC3["BC-3: Real-Time RPG Chat\nSchema: chat.*"]
        CS["chat-service &\nchat-world-registry"]
    end

    subgraph BC4["BC-4: Character & Lineage Core\nSchema: character_registry.*"]
        CR["character-registry\n(ACL Redaction + Temporal Ledger)"]
        SA["sheet-aggregator & attr-*\n(Stateless Read Fan-Out)"]
    end

    subgraph BC5["BC-5: Simulation Time\nSchema: sim_clock.*"]
        SC["sim-clock"]
    end

    subgraph BC6["BC-6: Gamification & AD&D XP\nSchema: gamification.*"]
        GM["gamification-service\n(Async Consumer — Zero Bio Writes)"]
    end

    subgraph BC9["BC-9: Simulation Engine & Gamete SQLite\nStores: Egg/Ejaculation/Ref SQLite"]
        SIM["sim-* Engine (17 non-clock services; 18 total incl. sim-clock)\n(Stateless + Scoped SQLite Artifacts)"]
    end

    subgraph BC7["BC-7: Biology Statistics CQRS\nSchema: stats.* (Zero PII)"]
        ST["stats-ingestor (ACL)\nstats-aggregator & 5 stats-*"]
    end

    subgraph BC8["BC-8: Technical SysAdmin\nSchema: sysadmin.* (Separate Ways)"]
        SYS["sysadmin-service &\nsysadmin-azcli-runner Jobs"]
    end

    NATS[("NATS JetStream\n(Published Language / Async Events\nTLS 1.3 / mTLS)")]

    GW --> UA
    GW --> FW & FS & FG & FC & FSci & PR
    FW --> WS
    FS & FG --> SA & CR & GM
    PR -. "Facial traits ONLY\n(No breast profile)" .-> SA
    FC --> CS
    FSci --> ST
    FSys --> SYS

    UA <-->|"mTLS gRPC\n(CharacterOwnershipVerifier /\nAuthorizationService)"| CR
    WS -->|"mTLS gRPC\n(Read-Only Snapshots)"| CS & ST & GM
    WS & CS & CR & GM & ST & SYS -->|"mTLS gRPC\nAuthorizeAction"| UA
    SA -->|"mTLS gRPC"| CR
    SIM -->|"mTLS gRPC\n(Mutations & Window Locks)"| CR

    UA & WS & CS & CR & SC & GM & SIM & ST & SYS <-->|"Transactional Outbox\n& Durable Consumers"| NATS
    NATS -->|"De-identifying ACL\n(HMAC-SHA-384, Zero PII)"| ST
```

**DDD Context-Mapping Patterns Enforced:**

| Relationship | DDD Pattern | Transport & Enforcement Mechanism |
| :--- | :--- | :--- |
| **`user-admin` → All Domain Services** | **Open Host Service (OHS) + Published Language** | `libs/proto/princesspink/useradmin/v1` (`AuthorizeAction`, `AuthorizeSimulationStart`, `GetGroupState`) over mTLS gRPC + `USERS_GOVERNANCE` NATS stream (`user.session.revoked`, `user.banned`, `group.archived`). |
| **`character-registry` → `sheet-aggregator` / `attr-*` / `frontend-*`** | **Open Host Service + Anti-Corruption Layer (ACL)** | `libs/proto/princesspink/character/v1` (`GetCharacterStateAtSimTick`, `LineageService` compile-time `oneof OwnedLineageNode \| RedactedLineageNode`, `REALISTIC_FOG` projection). |
| **`character-registry` / `sim-*` → `stats-ingestor`** | **Anti-Corruption Layer (ACL) + CQRS Read Model** | Consumes `SIMULATION_LIFECYCLE` NATS JetStream events asynchronously; strips all PII & raw UUIDs; applies keyed **`HMAC-SHA-384`** (`STATS_HMAC_PEPPER_FILE`, ≥384-bit); zero L3/L4 route back to OLTP subnets. |
| **`character-registry` / `sim-*` / `user-admin` → `gamification-service`** | **Conformist Async Consumer (Strict Read-Only to Biology)** | Consumes `SIMULATION_LIFECYCLE` & `USERS_GOVERNANCE` events; writes exclusively to `gamification.*`; zero write RPCs to `character_registry.*` or `sim-*`. |
| **`chat` / `stats` / `gamification` → `website-service`** | **Cached Snapshot Aggregator (Traffic Shield)** | Bounded `errgroup` read-only summary RPCs materialized into `website.service_result_snapshots` so `/portal/*` never wakes sleeping Eco Modus tiers or amplifies OLTP load. |
| **`sysadmin-service` ↔ Gameplay / Chat / Statistics** | **Separate Ways + Closed Control Plane** | Zero DB grants outside `sysadmin.*`; zero gameplay/message/character reads; interacts only via closed `ActionRegistry` operational APIs (`ADR-0016`). |

### 2.2 Complete Microservice-to-Bounded-Context Ownership Matrix

| Bounded Context | Owning Microservice(s) | K8s Namespace → Private Subnet ([ADR-0012](../architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)) | Eco Modus Tier ([ADR-0018](../architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)) | Authoritative Data Store | PostgreSQL Roles (`Migrator` / `App`) | Strictly Forbidden Data Access |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **BC-1: Identity, RBAC & Groups** | `user-admin` | `user-admin` → `snet-user-admin` | **Tier 0** (Always-On) | PostgreSQL `user_admin.*` | `user_admin_migrator` / `user_admin_app` | Zero access to gameplay biology, chat bodies, website HTML, or `stats.*` / `sysadmin.*`. |
| **BC-2: Static Website & Portal** | `website-service` | `website` → `snet-website` | **Tier 0** (Always-On) | PostgreSQL `website.*` | `website_migrator` / `website_app` | Zero access to `user_admin.*` credentials/PII, character sheets, or raw chat messages. |
| **BC-3: Real-Time RPG Chat** | `chat-world-registry`, `chat-service` | `chat` → `snet-chat` | **Tier 3** (`chat`) | PostgreSQL `chat.*` | `chat_migrator` / `chat_world_registry_app`, `chat_service_app` *(non-overlapping table grants)* | Zero access to `user_admin.*` or `character_registry.*`; `chat-service` never accepts direct browser `wss://` ([ADR-0022](../architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md)). |
| **BC-4: Character Registry & Lineage** | `character-registry` *(sole writer)*; `sheet-aggregator`, `attr-*` *(stateless readers)* | `character-sheet` → `snet-character-sheet` | **Tier 2** (`gameplay-sheets`) | PostgreSQL `character_registry.*` *(only `character-registry` holds DB creds)* | `character_registry_migrator` / `character_registry_app` | `sheet-aggregator` & `attr-*` have **zero** PostgreSQL creds; `attr-portrait-traits` never reads `character_breast_profiles`. |
| **BC-5: Simulation Time** | `sim-clock` | `simulation` → `snet-simulation` | **Tier 4A** (`simulation-control`) | PostgreSQL `sim_clock.*` | `sim_clock_migrator` / `sim_clock_app` | Zero direct writes to `user_admin.groups` or `character_registry.*`. |
| **BC-6: Gamification & AD&D XP** | `gamification-service` | `character-sheet` → `snet-character-sheet` | **Tier 2** (`gameplay-sheets`) | PostgreSQL `gamification.*` + read-only `gamification_progression_curves.sqlite` | `gamification_migrator` / `gamification_app` | **Zero** write grants on `character_registry.*`, `sim_clock.*`, or `user_admin.*`; zero distortion of biological simulation. |
| **BC-7: Biology Statistics (CQRS)** | `stats-ingestor` *(sole fact writer)*; `stats-aggregator` *(snapshot/export writer)*; `stats-demographics`, `stats-genetics`, `stats-reproduction`, `stats-obstetrics`, `stats-physiology` *(read-only)* | `statistics` → `snet-statistics` | **Tier 1** (`statistics`) | PostgreSQL `stats.*` | `stats_migrator` / `stats_ingestor_app`, `stats_aggregator_app`, `stats_reader_app` *(table-scoped least privilege)* | **Zero** privileges on any non-`stats.*` schema; **zero** NSG/`NetworkPolicy` route to `snet-simulation`, `snet-character-sheet`, or `snet-chat`; zero PII stored. |
| **BC-8: Technical SysAdmin** | `sysadmin-service`, ephemeral `sysadmin-azcli-runner` Jobs | `sysadmin` → `snet-sysadmin` *(Private ILB only)* | Always-On (`prod`) / `0` idle Jobs | PostgreSQL `sysadmin.*` | `sysadmin_migrator` / `sysadmin_app` | **Zero** privileges on gameplay/chat/PII schemas; **zero** inbound route from public `snet-ingress`/`snet-frontend`; denied Key Vault secret-value & Egg-Reserve Blob data reads ([ADR-0016](../architecture/ADR-0016-technical-system-administration.md)). |
| **BC-9: Simulation Engine & SQLite** | 17 non-clock `sim-*` services (18 total incl. `sim-clock` in BC-5: `sim-character-generator`, `sim-roleplay`, `sim-egg-reserve`, `sim-egg-selection`, `sim-menarche`, `sim-menstruation`, `sim-ejaculation`, `sim-sperm-race`, `sim-gamete-surface`, `sim-conception`, `sim-dna`, `sim-prenatal-loss`, `sim-birth-date`, `sim-gestation`, `sim-health`, `sim-mortality`, `sim-lifecycle`) | `simulation` → `snet-simulation` | **Tier 4A** (`sim-roleplay`, `sim-character-generator`), **Tier 4B-tick** (5), **Tier 4B-burst** (10) | Read-only reference `.sqlite` (`mode=ro&immutable=1`) + per-female `egg_reserve_<uuid>.sqlite` + per-ejaculation `ejaculation_<uuid>.sqlite` (Azure Blob Private Endpoint) | **None** *(zero direct PostgreSQL credentials; persist canonical state via `character-registry` mTLS gRPC / NATS)* | Never open direct PostgreSQL connections to `character_registry.*` or `user_admin.*`; never hardcode magic biological constants. |
| **Edge Presentation BFFs** | `frontend-gateway`, `frontend-website`, `frontend-science`, `frontend-sheets`, `frontend-gm`, `frontend-chat`, `portrait-renderer`; private `frontend-sysadmin` | `frontend` → `snet-frontend`; `sysadmin` → `snet-sysadmin` | Tier 0 (`gateway`, `website`), Tier 1 (`science`), Tier 2 (`sheets`, `gm`, `portrait`), Tier 3 (`chat`), Always-On (`sysadmin` in `prod`) | **Stateless** *(in-memory revocation/ETag caches only)* | **None** *(zero DB roles; zero route from `snet-frontend` to `snet-postgresql`)* | Zero direct DB connections; `portrait-renderer` strictly receives head-and-shoulders facial traits only ([ADR-0021](../architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md)). |
| **Messaging & Eco Control Plane** | NATS JetStream (`snet-messaging`), `eco-orchestrator` (`snet-observability`), AKS KEDA (`snet-aks-system`) | `messaging`, `observability`, `kube-system` | **Tier 0** (Always-On) | NATS JetStream streams + `ECO_STATE` KV bucket | **None** *(`eco-orchestrator` holds zero PostgreSQL credentials and read-only K8s RBAC)* | Never query application PostgreSQL schemas or mutate domain state. |

### 2.3 Monorepo Anti-Coupling Rules

To prevent the classic monorepo failure mode where microservices share database tables or internal Go structs:

1. **Zero Cross-Schema Foreign Keys & Zero Cross-Schema SQL Joins:** Every `REFERENCES` clause must target a table inside the **same** PostgreSQL schema. Cross-context identifiers (such as `owner_user_id`, `group_id`, `author_user_id`, `source_character_id`) are stored as opaque `UUID` values and validated exclusively via mTLS gRPC (`libs/proto`) or reconciled via durable NATS JetStream events.
2. **Strict Go `internal/` Compilation Boundary:** All domain models, SQL queries, repository implementations, and migrations reside strictly under `services/<service-name>/internal/`. The Go toolchain structurally rejects imports of another module's `internal/` packages. Shared modules under `libs/` (`logging`, `telemetry`, `proto`, `config`, `uuid`, `crypto`) must never contain service-specific table models or repository code.
3. **Single-Writer Principle per Table / Schema:** Even when multiple microservices read a bounded context's data (e.g., `stats-demographics`..`stats-physiology` reading `stats.*`, or `sheet-aggregator` / `attr-*` reading character state), **exactly one service owns mutations per table** (`character-registry` for `character_registry.*`, `user-admin` for `user_admin.*`, `website-service` for `website.*`, `sim-clock` for `sim_clock.*`, `gamification-service` for `gamification.*`, `sysadmin-service` for `sysadmin.*`). *(Within `chat.*`, `chat_world_registry_app` grants `chat-world-registry` exclusive writes on `world_servers` and `GLOBAL` `channels`, while `chat_service_app` grants `chat-service` exclusive writes on `user_world_preferences`, `GROUP`/`DIRECT` `channels`, `messages`, `channel_read_markers`, `user_blocks`, and `moderation_logs`. Within `stats.*`, `stats_ingestor_app` exclusively writes analytical fact/idempotency tables, `stats_aggregator_app` exclusively writes `computed_snapshots` and `export_audits`, and `stats_reader_app` holds strictly read-only `SELECT` grants for the 5 calculator microservices.)*
4. **Separate `<schema>_migrator` vs. `<schema>_app` Database Roles ([ADR-0017](../architecture/ADR-0017-system-setup-and-bootstrap-process.md)):** Runtime serving pods cannot run `CREATE`, `ALTER`, or `DROP` DDL, and cannot `UPDATE`/`DELETE` append-only ledgers (`REVOKE UPDATE, DELETE`).
5. **Contract-First Event & RPC Boundaries ([ADR-0005](../architecture/ADR-0005-shared-grpc-protobuf-contracts.md)):** Schema refactorings inside a service's private PostgreSQL schema must never break another service as long as `libs/proto` gRPC messages and NATS event payloads evolve additively.

---

## 3. Normalization Audit (≥3NF) & Anti-Over-Normalization Ledger

### 3.1 Concrete 1NF / 2NF / 3NF Normalizations Applied

Auditing the conceptual ER entities in [`docs/Concept.md`](../Concept.md) §2.1 and accepted ADRs identified **ten (10) concrete 1NF/2NF/3NF normalization improvements** applied in this authoritative specification:

| # | Schema / Entity | Normal Form Issue Identified | Normalized Resolution (≥3NF) | Integrity Benefit |
| :--- | :--- | :--- | :--- | :--- |
| **1** | `website.pages.allowed_roles` & `website.service_result_snapshots.required_roles` | **1NF violation:** Multi-valued `TEXT[]` role arrays blocked relational foreign-key/check validation and clean indexed role lookup. | Extracted normalized 2NF/3NF junction tables **`website.page_allowed_roles (page_id, role_code)`** and **`website.snapshot_required_roles (snapshot_id, role_code)`** with closed `CHECK (role_code IN (...))`. | Enforces valid RBAC roles atomically per row, eliminates invalid array elements, and cleanly enforces `0` rows on `PUBLIC` pages vs. `>= 1` row on `AUTHENTICATED_RBAC` pages. |
| **2** | `website.pages` (`slug`, `page_type`, `is_system_page`, `access_scope`) | **3NF transitive dependency:** `is_system_page` and `access_scope` are functionally determined by `page_type` / `slug`, risking drift if stored as independent mutable booleans/strings. | Canonicalized `page_type` + strict `slug` ↔ `page_type` `CHECK`, converting **`is_system_page`** and **`access_scope`** into PostgreSQL 19 **`GENERATED ALWAYS AS (...) STORED`** columns. | Structurally impossible for `is_system_page` or `access_scope` to contradict `page_type` or expose a 4th `PUBLIC` page. |
| **3** | `character_registry.characters` & `character_intercourse_profiles` | **Sparse subtype mixing (3NF / subtype smell):** `characters` carried 2 stray female-only columns (`rh_sensitized`, `date_of_first_menstruation`), while `character_intercourse_profiles` mixed 14 sex-exclusive nullable columns (NULL for 50% of all rows). | Applied clean **Class-Table Inheritance** keyed directly by `character_id PK, FK`: **`character_intercourse_profiles`** (universal DP/fertility/libido/stamina), **`character_female_reproductive_profiles`** (all female reproductive/cycle/RhD/vaginismus/lubrication fields), **`character_male_reproductive_profiles`** (all male erection/ejaculation/refractory/visual-preference fields), and **`character_breast_profiles`** (female-only clinical breast appearance). | Eliminates 16 sparse NULL columns, groups cohesive female/male biology with `NOT NULL` invariants + gender-guard triggers, and keeps `character_id` as direct PK (zero extra index bloat). |
| **4** | `character_registry.character_medical_drugs` | **3NF transitive dependency:** `id → drug_code → eligible_gender` duplicated drug eligibility metadata on every character prescription row. | Extracted **`character_registry.medical_drug_catalog (drug_code PK, display_name, eligible_gender, is_active)`** referenced by `character_medical_drugs.drug_code`. | Single source of truth for drug gender eligibility (`VIAGRA` → `MALE`, `CONTRACEPTION_PILL` → `FEMALE`) enforced by FK + trigger. |
| **5** | `character_registry.characters.menstruation_dates` | **1NF violation (conceptual prose):** Multi-valued repeating list of dates on a character record. | Modeled strictly as child table **`character_registry.menstruation_cycles`** (1 row per simulated cycle with `start_date`, `end_date`, `ovulation_date`, `ovulated_egg_cell_id`). | Atomic date ranges supporting logical supersession during reappearance pregnancies without mutating rows. |
| **6** | `character_registry.ejaculation_records` & `pregnancies` | **3NF transitive dependency:** Both carried `roleplay_event_id` (`triggered_by_roleplay_event_id`) even though every row references `simulation_run_id`, which already uniquely determines `roleplay_event_id`. | Removed redundant `roleplay_event_id` / `triggered_by_roleplay_event_id` from `ejaculation_records` and `pregnancies`; authoritative link lives once on **`simulation_runs.roleplay_event_id`**. | Eliminates conflicting provenance pointers and simplifies the FK graph into a cleaner DAG. |
| **7** | `gamification.player_class_profiles` & `xp_ledger` | **3NF derived aggregates & weak FK:** `highest_class_level`, `name_level_class_count`, and `total_xp` duplicated aggregates over `<= 5` rows in `player_class_progress`; `xp_ledger` lacked a composite FK to `player_class_progress`. | Removed the 3 mutable rollup columns from `player_class_profiles` (replaced with read-only **`VIEW gamification.v_player_class_summary`** over `<= 5` indexed rows); added composite FK **`(user_id, class_code) → player_class_progress(user_id, class_code)`** on `xp_ledger`. | Eliminates rollup drift completely (`< 0.05 ms` over ≤5 rows) and guarantees every XP ledger entry belongs to an initialized class track. |
| **8** | `user_admin.users.banned_at` | **3NF duplication:** Duplicated `user_bans.banned_at` of the active ban row (`lifted_at IS NULL`). | Removed `banned_at` from `user_admin.users`; **`user_admin.user_bans`** is the sole canonical record of ban/unban timestamps and reasons (retaining `users.status = 'BANNED'` for O(1) login/JWT rejection). | Single authoritative ban timeline with zero drift on ban/unban cycles. |
| **9** | `user_admin.groups.sim_clock_state` | **Cross-context duplication:** Live `STOPPED`/`RUNNING` clock state belongs to `sim-clock` (`sim_clock.group_clocks`), not `user-admin`. | Removed `sim_clock_state` from `user_admin.groups` (retaining `sim_start_date` strictly as the Lobby/Group creation configuration passed to `sim-clock` on `group.started`). | Eliminates dual-writer race conditions between `user-admin` and `sim-clock`. |
| **10** | `chat.channels` & `chat.messages` | **3NF transitive dependency & missing subtype guards:** `chat.channels.name` duplicated `world_servers.display_name` for `GLOBAL` channels; `chat.messages.recipient_user_id` repeated the DM partner on every message even though a `DIRECT` channel already identifies the exact user pair. | Added canonical **`(dm_user_low_id, dm_user_high_id)`** (`dm_user_low_id < dm_user_high_id`) + strict 3-way subtype `CHECK` on `chat.channels`; forced `custom_name IS NULL` on `GLOBAL` channels; removed redundant `recipient_user_id` from `chat.messages`; explicitly formalized `channel_read_markers`, `user_blocks`, `moderation_logs`, and `outbox_events`. | Guarantees unique 1:1 `GLOBAL`/`GROUP`/`DIRECT` channel mapping, removes per-message DM recipient bloat, and eliminates world-server display-name drift. |

### 3.2 Pragmatic Anti-Over-Normalization & Deliberate Denormalizations

Strict academic decomposition beyond 3NF (e.g., splitting every attribute into 6NF tables or normalizing immutable audit snapshots) would introduce severe JOIN amplification, lock contention, or retroactive audit corruption. The following **seven (7) deliberate anti-over-normalization decisions** are retained and explicitly governed:

| # | Schema / Location | Deliberate Design Choice | Performance / Integrity Rationale | Consistency Guardrail |
| :--- | :--- | :--- | :--- | :--- |
| **1** | **Cohesive 1:1 Clinical Profiles** (`character_health_profiles`, `character_breast_profiles`, `user_admin.mfa_credentials`) | Keep all 9 health indicators together in `character_health_profiles`; keep the 4 extracted immutable mammary genetic loci co-located on `character_breast_profiles`; keep `TOTP`/`WEBAUTHN` fields in one `mfa_credentials` table with method-conditional `CHECK`. | `sim-health`, `attr-breast-size`, `sim-mortality`, and `sheet-aggregator` always read/write these fields as a single atomic unit. Splitting into 9+ micro-tables would add 8 JOINs per tick and force binary `GENOME` BLOB deserialization on every breast/mortality read. | `character_id PK` 1:1 alignment; strict `CHECK` constraints for `TOTP` vs. `WEBAUTHN`; immutable trigger on the 4 mammary loci columns. |
| **2** | **Closed Domain Enums via `TEXT` + `CHECK`** (all schemas) | Use `TEXT` + explicit `CHECK (col IN (...))` for small, compile-time closed enumerations (`role`, `status`, `gender`, `blood_type`, `risk_tier`, `breast_size_band`, `natural_cause_category`) instead of 40+ tiny 3-row lookup tables. | Zero unnecessary lookup JOINs on hot paths, human-readable query plans/audit JSON, and lock-free additive evolution across Phases 1–5 (unlike PostgreSQL `CREATE TYPE ... ENUM`). *(Large versioned scientific lookup tables reside in read-only SQLite datasets per [§6.3](#63-versioned-read-only-scientific-reference-sqlite-datasets).)* | Compile-time Protobuf enums (`libs/proto`) + PostgreSQL `CHECK` constraints synchronized in migrations. |
| **3** | **Hot-Path Frontier Caches Backed by Append-Only Ledgers** (`characters.height_cm`/`weight_kg`, profile frontier tables, `users.mfa_enabled`, `users.status = 'BANNED'`) | Maintain current frontier values on the entity/profile row alongside canonical append-only history (`character_attribute_history`, `mfa_credentials`, `user_bans`). | Replaying hundreds/thousands of history rows on every `LIVE_PRIMARY` tick or joining `mfa_credentials`/`user_bans` on every JWT/login request would devastate p99 latency. | Updated atomically in the **same PostgreSQL transaction** as the append-only ledger/child table write (`RETURNING OLD, NEW`). |
| **4** | **Immutable Point-in-Time Audit & Ledger Snapshots** (`user_admin.audit_logs`, `user_bans.prior_role`, `character_attribute_history`, `gamification.xp_ledger`, `sysadmin.action_executions`) | Retain `actor_role`, `prior_role`, `total_awarded_xp` (`CHECK = base_xp + prime_focus_bonus_xp`), `level_before`/`level_after`, `risk_tier`, `executor_backend`, and `old_state`/`new_state` `JSONB` at write time. | Historical facts **must not** change retroactively when a user's role changes, a progression table updates, or an action's risk tier is revised in a later release. | `REVOKE UPDATE, DELETE` (or terminal-state `BEFORE UPDATE` sealing trigger) + `service_version` stamping. |
| **5** | **Validated Semi-Structured `JSONB` Configs & Encrypted Payloads** (`groups.simulation_config`, `eco_mode_policies.tier_overrides`, `roleplay_events.event_params_enc`/`roll_outcome_enc`, `pregnancies.contributing_factors_enc`, `dynasty_house_crest_enc`, `gm_campaign_presets.simulation_config_enc`) | Store nested polymorphic campaign/event/clinical parameter trees as schema-validated `JSONB` (with Tier 3 `{"_ppenc": "..."}` field-level encryption on sensitive sub-fields) or Tier 2 column-encrypted `*_enc BYTEA` payloads rather than generic EAV tables. | Avoids 50+ sparse EAV rows per Group/event, enables single-row atomic optimistic locking, leverages PostgreSQL 19 native SQL/JSON functions (`JSON_VALUE`, `JSON_QUERY`) on non-sensitive structural config keys, and encrypts every sensitive payload at rest (`ADR-0024`). | Strict Go struct deserialization + physiological guardrail validation prior to write; versioned schema key inside payload. |
| **6** | **Integrity & Query-Path Keys on `character_registry.pregnancies`** (`mother_id`, `group_id`) | Retain `mother_id` and `group_id` directly on `pregnancies` alongside `simulation_run_id`. | `mother_id` is **mandatory** for PostgreSQL's GiST temporal exclusion constraint (`EXCLUDE USING gist (mother_id WITH =, (COALESCE(gestation_cohort_id, id)) WITH <>, tstzrange(started_at_sim, recovery_end_sim, '[)') WITH &&)`) enforcing biological non-overlap across distinct conception episodes while cleanly permitting twin rows sharing a `gestation_cohort_id`; `group_id` enables O(1) indexed lookup during `ArchiveGroup` early pregnancy completion and reappearance-write authorization without joining `simulation_runs`. | `BEFORE INSERT` trigger asserts `pregnancies.mother_id = simulation_runs.female_character_id` and `pregnancies.group_id IS NOT DISTINCT FROM simulation_runs.group_id`. |
| **7** | **CQRS Analytical Read Models (`stats.*`) & Materialized Caches (`website.service_result_snapshots`, `stats.computed_snapshots`)** | Pre-compute/store `bmi`, `gender`, and age bands directly on `stats.physiology_observations` / `reproduction_events` / `pregnancy_outcomes`, and store AEAD-encrypted `payload_enc BYTEA` portal/stat snapshots with `expires_at` TTLs. | Single-table OLAP scans for Kaplan-Meier/LMS quantiles without OLTP impact; serves authenticated `/portal/*` from Always-On `website-service` with **zero Eco Modus wake-ups** ([ADR-0018](../architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)); age banding & omitting `subject_hash` on obstetric/reproduction facts enforce statistical disclosure control (`k >= 10`). | Populated strictly asynchronously by `stats-ingestor` / `website-service` with `content_sha384` digests, `ppenc1` AEAD authentication, and `k_threshold >= 10` `CHECK`. |

---

## 4. Acyclic Table Dependency Guarantee (Cycle Resolution into Trees & DAGs)

Every relational schema in PrincessPink is mathematically verified to have **zero directed cycles** in its foreign-key dependency graph $G = (V, E)$. Where earlier conceptual sketches contained cyclic or self-referential dependencies, they are resolved cleanly into strict trees/DAGs below.

### 4.1 Resolved Cycle #1: `website.pages` ⇄ `website.page_revisions` → Strict 3-Level Tree

- **Cycle Detected (Pre-Normalization `ADR-0013` §6 & `Concept.md` §2.1):**
  `website.pages.current_published_revision_id` referenced `website.page_revisions(id)`, while `website.page_revisions.page_id` referenced `website.pages(id)`. This formed a **2-table mutual foreign-key cycle**, forced nullable bootstrap updates, failed to guarantee that a page pointed to its *own* revision, and conflicted with immutable sealing of published revisions.
- **Tree Resolution:**
  Remove `current_published_revision_id` from `website.pages` and introduce **`website.page_publications`** as a leaf table referencing `website.page_revisions` via a **composite foreign key `(page_id, published_revision_id)`**.

```mermaid
flowchart LR
    subgraph Before["BEFORE — Mutual FK Cycle (Prohibited)"]
        direction LR
        P1["website.pages\n(current_published_revision_id FK)"] -->|"FK cycle"| R1["website.page_revisions\n(page_id FK)"]
        R1 -->|"FK cycle"| P1
    end

    subgraph After["AFTER — Strict 3-Level Acyclic Tree"]
        direction TB
        P2["Level 0: website.pages\n(id PK)"]
        AR["Level 1: website.page_allowed_roles\n(page_id FK, role_code) PK"]
        R2["Level 1: website.page_revisions\n(id PK, page_id FK, UNIQUE (page_id, id))"]
        PUB["Level 2: website.page_publications\n(page_id PK, composite FK (page_id, published_revision_id))"]
        AR --> P2
        R2 --> P2
        PUB -->|"Same-page composite FK"| R2
    end
```

**Engineering Wins:**
1. **Zero FK cycles:** Strictly topologically ordered (`pages` → `page_revisions` → `page_publications`) with zero `DEFERRABLE` constraints.
2. **Same-page referential safety:** Composite FK `(page_id, published_revision_id) REFERENCES website.page_revisions(page_id, id)` makes cross-page revision hijacking impossible at the database layer.
3. **True revision immutability & O(1) rollback:** Publishing or rolling back updates strictly the single row in `website.page_publications` (`PK: page_id`); published `website.page_revisions` rows remain 100% immutable forever (`REVOKE UPDATE, DELETE` via trigger) and resolve in O(1) via PK join.

### 4.2 Resolved Cycle #2: `character_registry.characters` Self-FK → Separate Acyclic Edge Table

- **Cycle Detected (Pre-Normalization `ADR-0001` & `Concept.md` §2.1):**
  Holding `mother_uuid` and `father_uuid` directly on `character_registry.characters` created a **1-table self-referential cycle** (`characters → characters`), left sparse NULL columns on every parentless founder (`SYSTEM_SEED`, `GM_NPC`, `PLAYER_NEW_FAMILY`, `PLAYER_GROUP_JOIN`), duplicated `Concept.md`'s `CHARACTER_PARENT` entity, and forced `OR` scans (`WHERE mother_uuid = $1 OR father_uuid = $1`) during downward descendant tree queries.
- **Tree Resolution:**
  Remove `mother_uuid` and `father_uuid` from `character_registry.characters` and make **`character_registry.character_parents`** the single authoritative biological parentage edge table (`PK: (child_character_id, parent_role)`, `UNIQUE (child_character_id, parent_character_id)`, `CHECK (child_character_id <> parent_character_id)`).

```mermaid
flowchart LR
    subgraph Before["BEFORE — Table Self-Cycle + Duplicate Entity"]
        C1["character_registry.characters\n(mother_uuid FK, father_uuid FK)"] -->|"Self-FK loop"| C1
    end

    subgraph After["AFTER — Strict 2-Level Acyclic Tree"]
        direction TB
        C2["Level 0: character_registry.characters\n(id PK — Zero Self-FKs)"]
        CP["Level 1: character_registry.character_parents\n(child_character_id FK, parent_role) PK\nparent_character_id FK\nCHECK (child <> parent)"]
        CP -->|"child & parent FKs"| C2
    end
```

**Engineering Wins:**
1. **Zero table-level cycles:** `character_parents → characters` is strictly Level 1 → Level 0.
2. **Instance-level biological DAG guarantee:** A `BEFORE INSERT` trigger verifies `parent.gender` matches `parent_role` (`MOTHER`=`FEMALE`, `FATHER`=`MALE`) and strict chronological ordering (`parent.date_of_birth < child.conceived_at_sim`), making biological ancestry cycles impossible at insertion time; `LineageService` additionally executes bounded PostgreSQL 19+ `WITH RECURSIVE ... CYCLE child_character_id SET is_cycle USING path` (optionally complemented by PostgreSQL 19 SQL/PGQ property graph queries, `max_depth = 10`, `max_nodes = 250`) as defense in depth.
3. **Faster Lineage Queries:** A single index on `(parent_character_id, child_character_id)` serves all children of any mother or father in one B-tree range scan without bitmap-OR, while parentless founders store zero sparse rows. *(gRPC/Protobuf responses still project `optional mother_uuid`, `optional father_uuid`, and `edges[]` seamlessly.)*

### 4.3 Resolved Cycle #3: Cross-Schema `user_admin` ⇄ `character_registry` Coupling

- **Cycle Hazard:** In a naive monolithic schema, `user_admin.group_memberships.selected_character_id → character_registry.characters.id` combined with `character_registry.characters.owner_user_id → user_admin.users.id` and `origin_group_id → user_admin.groups.id` creates cross-domain bidirectional coupling.
- **Resolution:** Strictly forbidden cross-schema FKs ([§2.3](#23-monorepo-anti-coupling-rules)). Cross-context UUID references are logical soft keys synchronized via mTLS gRPC (`user-admin.CharacterOwnershipVerifier` / `AuthorizationService`) and `USERS_GOVERNANCE` / `SIMULATION_LIFECYCLE` NATS JetStream events.

### 4.4 Prevented Self-Cycle #4: `user_admin.sessions` Token Rotation Chain

- **Cycle Hazard:** Modeling refresh-token rotation via a self-referential `replaced_by_session_id FK → sessions(id)` introduces a table self-loop.
- **Resolution:** `user_admin.sessions` groups every rotated token in a refresh chain using a flat, non-FK **`token_family_id UUID NOT NULL`** indexed on `(token_family_id)`—providing O(1) bulk family revocation on reuse detection (`AUTH_TOKEN_REUSE_DETECTED`) with zero self-referential FK.

### 4.5 Master Topological Dependency Level Matrix (All 8 Schemas)

Every FK edge across the entire platform flows strictly from a higher topological level to a lower level ($L_i \to L_j$ where $i > j$), proving **0 cycles** and defining exact safe DDL migration / data-load order:

| Schema | Level 0 (Independent Roots) | Level 1 (Depends on L0) | Level 2 (Depends on L0–L1) | Level 3 (Depends on L0–L2) | Level 4 (Depends on L0–L3) |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **`user_admin`** | `users`, `audit_logs`, `encryption_keys`, `outbox_events`, `schema_migrations` | `system_state`, `email_verification_tokens`, `password_reset_tokens`, `mfa_credentials`, `mfa_recovery_codes`, `sessions`, `gm_promotion_requests`, `user_bans`, `eco_mode_policies`, `groups` | `group_memberships`, `group_invitations` | — | — |
| **`website`** | `pages`, `service_result_snapshots`, `encryption_keys`, `outbox_events`, `schema_migrations` | `page_allowed_roles`, `page_revisions`, `snapshot_required_roles` | `page_publications` | — | — |
| **`chat`** | `world_servers`, `user_blocks`, `encryption_keys`, `outbox_events`, `schema_migrations` | `user_world_preferences`, `channels` | `messages` | `channel_read_markers`, `moderation_logs` | — |
| **`character_registry`** | `characters`, `medical_drug_catalog`, `encryption_keys`, `outbox_events`, `schema_migrations` | `character_parents`, `character_genomes`, `character_health_profiles`, `character_intercourse_profiles`, `character_female_reproductive_profiles`, `character_male_reproductive_profiles`, `character_breast_profiles`, `character_egg_reserves`, `character_generation_records`, `character_medical_drugs`, `menstruation_cycles`, `lifecycle_events`, `group_character_participations`, `group_desire_checkpoints`, `ownership_agreements`, `npc_ownership_claims`, `character_transfers`, `weight_adjustments`, `health_adjustments`, `partner_bonds`, `roleplay_events` | `simulation_runs` | `ejaculation_records`, `pregnancies` | `character_attribute_history` |
| **`sim_clock`** | `group_clocks`, `encryption_keys`, `outbox_events`, `schema_migrations` | `clock_state_transitions` | — | — | — |
| **`gamification`** | `player_class_profiles`, `character_milestones`, `genetic_codex_entries`, `group_challenges`, `dynasty_almanacs`, `encryption_keys`, `outbox_events`, `schema_migrations` | `player_class_progress`, `player_reward_unlocks`, `xp_daily_caps`, `gm_campaign_presets` | `xp_ledger` | — | — |
| **`stats`** | `bootstrap_metadata`, `ingested_events`, `cohort_subjects`, `reproduction_events`, `pregnancy_outcomes`, `computed_snapshots`, `export_audits`, `encryption_keys`, `outbox_events`, `schema_migrations` | `physiology_observations` | — | — | — |
| **`sysadmin`** | `action_executions`, `encryption_keys`, `outbox_events`, `schema_migrations` | `action_locks` | — | — | — |

*(Note: Every schema additionally contains three standard Level-0 infrastructure tables with zero FKs: (1) **`<schema>.schema_migrations`** `(version BIGINT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())` managed exclusively by `<schema>_migrator`; (2) **`<schema>.encryption_keys`** `(key_version SMALLINT PRIMARY KEY CHECK (key_version >= 1), dek_id UUID NOT NULL UNIQUE DEFAULT uuidv7(), wrap_alg TEXT NOT NULL CHECK (wrap_alg IN ('HPKE_MLKEM1024_P384_AES256GCM','AZURE_HSM_CMK')), wrapped_dek BYTEA NOT NULL, aead_alg TEXT NOT NULL CHECK (aead_alg IN ('AES_256_GCM','XCHACHA20_POLY1305')), status TEXT NOT NULL CHECK (status IN ('ACTIVE','DECRYPT_ONLY','RETIRED')), created_at TIMESTAMPTZ NOT NULL DEFAULT now(), rotated_at TIMESTAMPTZ)` with `REVOKE DELETE` and partial `UNIQUE (status) WHERE status = 'ACTIVE'` storing strictly KEK-wrapped schema DEKs per [ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md); and (3) **`<schema>.outbox_events`** `(id UUID PRIMARY KEY DEFAULT uuidv7(), subject TEXT NOT NULL, payload_enc BYTEA NOT NULL, headers JSONB NOT NULL DEFAULT '{}', created_at TIMESTAMPTZ NOT NULL DEFAULT now(), published_at TIMESTAMPTZ)` indexed on `(created_at) WHERE published_at IS NULL`, storing AEAD-sealed Protobuf `EventEnvelope` payloads.)*

---

## 5. Authoritative PostgreSQL 19+ Schemas by Bounded Context

> **Universal Encryption Law ([ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)):** Every PostgreSQL 19+ table below sits on **Layer 1 Double CMK Disk Encryption at Rest** (`snet-postgresql`). Every `*_enc BYTEA` column stores a self-describing `ppenc1` AEAD ciphertext (`AES-256-GCM` or `XChaCha20-Poly1305`) sealed via `libs/crypto` with HKDF-SHA-384 column-scoped subkeys and mandatory row+column AAD (`<schema>.<table>.<column>|<pk_uuid>|<key_version>`). Every `*_bidx BYTEA` column stores a 48-byte `HMAC-SHA-384` blind index derived from an independent blind-index subkey. Every retained `JSONB` config column (`groups.simulation_config`, `eco_mode_policies.tier_overrides`, `page_revisions.showcase_config`) seals sensitive nested fields via Tier 3 field-level `{"_ppenc": "<base64url(ppenc1)>"}` envelopes bound to their JSON pointer path.

### 5.1 Bounded Context 1 — Identity, Auth, RBAC & Group Governance (`user_admin.*`)

- **Owning Microservice:** `services/user-admin/` (`user-admin` namespace → `snet-user-admin`, Eco Modus **Tier 0 Always-On**)
- **Database Roles & Root KEK:** `user_admin_migrator` (DDL Jobs) / `user_admin_app` (DML pods); isolated Root KEK **`USER_ADMIN_KEK_FILE`** (`user_admin.encryption_keys`)
- **Governing ADRs:** [ADR-0001](../architecture/ADR-0001-minimum-postgresql-version.md), [ADR-0010](../architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md), [ADR-0015](../architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [ADR-0017](../architecture/ADR-0017-system-setup-and-bootstrap-process.md), [ADR-0018](../architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)
- **Hardening Grants:** `REVOKE UPDATE, DELETE ON user_admin.audit_logs FROM user_admin_app; REVOKE DELETE ON user_admin.system_state, user_admin.user_bans, user_admin.encryption_keys FROM user_admin_app;`

```mermaid
flowchart BT
    subgraph L2["Level 2"]
        GM["group_memberships"]
        GI["group_invitations"]
    end
    subgraph L1["Level 1"]
        SS["system_state (singleton id=1)"]
        EVT["email_verification_tokens"]
        PRT["password_reset_tokens"]
        MFA["mfa_credentials"]
        MRC["mfa_recovery_codes"]
        SES["sessions"]
        GPR["gm_promotion_requests"]
        UB["user_bans"]
        ECO["eco_mode_policies (singleton id=1)"]
        GRP["groups"]
    end
    subgraph L0["Level 0 (Roots)"]
        U["users"]
        AUD["audit_logs (immutable, 0 FKs)"]
        OUT["outbox_events"]
    end

    GM --> GRP & U
    GI --> GRP & U
    SS & EVT & PRT & MFA & MRC & SES & GPR & UB & ECO & GRP --> U
```

| Table | Level | Columns, Types & Constraints (≥3NF) | Key Indexes & Immutability / Triggers |
| :--- | :---: | :--- | :--- |
| **`user_admin.users`** | L0 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `email_enc BYTEA NOT NULL` *(Tier 1 `ppenc1`)*, `email_bidx BYTEA NOT NULL UNIQUE` *(48-byte `HMAC-SHA-384` of canonical lowercase email)*, `bidx_key_version SMALLINT NOT NULL DEFAULT 1`, `display_name_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `role TEXT NOT NULL CHECK (role IN ('PLAYER','GAME_MASTER','SYSTEM_ADMIN','SCIENTIST'))`, `status TEXT NOT NULL CHECK (status IN ('ACTIVE','PENDING_VERIFICATION','SUSPENDED','LOCKED','BANNED','DELETED'))`, `password_hash_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`-wrapped PHC Argon2id)*, `must_change_password BOOLEAN NOT NULL DEFAULT false`, `mfa_enabled BOOLEAN NOT NULL DEFAULT false`, `email_verified_at TIMESTAMPTZ`, `failed_login_attempts SMALLINT NOT NULL DEFAULT 0 CHECK (failed_login_attempts >= 0)`, `locked_until TIMESTAMPTZ`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `UNIQUE (email_bidx)` (zero plaintext email in DB/WAL/logs); partial index `(role) WHERE role = 'GAME_MASTER' AND status = 'ACTIVE'` (fast `active_gm_count == 0` check); **`BEFORE UPDATE` trigger** forbidding any transition into or out of `role = 'SYSTEM_ADMIN'` (hard single-role exclusivity, `#81`). |
| **`user_admin.system_state`** | L1 | `id SMALLINT PRIMARY KEY CHECK (id = 1)`, `bootstrap_completed_at TIMESTAMPTZ NOT NULL`, `initial_system_admin_id UUID NOT NULL REFERENCES user_admin.users(id)`, `bootstrap_service_version TEXT NOT NULL`, `environment TEXT NOT NULL CHECK (environment IN ('local','dev','staging','prod'))`, `initial_gm_nominated_at TIMESTAMPTZ`, `initial_gm_user_id UUID REFERENCES user_admin.users(id)` | `REVOKE DELETE`; **`BEFORE UPDATE` trigger** freezing `(id, bootstrap_completed_at, initial_system_admin_id, bootstrap_service_version, environment)` permanently (`#82`); lock row (`SELECT ... FOR UPDATE`) for `NominateInitialGameMaster`. |
| **`user_admin.email_verification_tokens`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `user_id UUID NOT NULL REFERENCES user_admin.users(id)`, `token_hash BYTEA NOT NULL UNIQUE` (48-byte `SHA-384` of ≥256-bit `crypto/rand`), `expires_at TIMESTAMPTZ NOT NULL`, `used_at TIMESTAMPTZ`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `(user_id, created_at DESC)`; partial `(expires_at) WHERE used_at IS NULL`. |
| **`user_admin.password_reset_tokens`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `user_id UUID NOT NULL REFERENCES user_admin.users(id)`, `token_hash BYTEA NOT NULL UNIQUE` (48-byte `SHA-384`), `expires_at TIMESTAMPTZ NOT NULL`, `used_at TIMESTAMPTZ`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `(user_id, created_at DESC)`; partial `(expires_at) WHERE used_at IS NULL`. |
| **`user_admin.mfa_credentials`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `user_id UUID NOT NULL REFERENCES user_admin.users(id)`, `method TEXT NOT NULL CHECK (method IN ('TOTP','WEBAUTHN'))`, `encrypted_secret BYTEA` *(Tier 2 `ppenc1`)*, `last_used_timestep BIGINT`, `credential_id BYTEA UNIQUE`, `public_key_enc BYTEA` *(Tier 2 `ppenc1`)*, `sign_count BIGINT CHECK (sign_count IS NULL OR sign_count >= 0)`, `verified_at TIMESTAMPTZ`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `CHECK ((method = 'TOTP' AND encrypted_secret IS NOT NULL AND credential_id IS NULL) OR (method = 'WEBAUTHN' AND credential_id IS NOT NULL AND public_key_enc IS NOT NULL AND encrypted_secret IS NULL))` | `(user_id, method)`. Column-level `ppenc1` AEAD via `USER_ADMIN_KEK_FILE` + `user_admin.encryption_keys` with row-bound AAD (`ADR-0024`). |
| **`user_admin.mfa_recovery_codes`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `user_id UUID NOT NULL REFERENCES user_admin.users(id)`, `code_hash TEXT NOT NULL` *(Argon2id / `HMAC-SHA-384`)*, `used_at TIMESTAMPTZ`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `(user_id) WHERE used_at IS NULL`. |
| **`user_admin.sessions`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `user_id UUID NOT NULL REFERENCES user_admin.users(id)`, `token_family_id UUID NOT NULL`, `refresh_token_hash BYTEA NOT NULL UNIQUE` *(48-byte `SHA-384`)*, `session_scope TEXT NOT NULL DEFAULT 'FULL' CHECK (session_scope IN ('FULL','BOOTSTRAP_ONBOARDING_ONLY'))`, `mfa_verified_at TIMESTAMPTZ`, `user_agent_hash BYTEA NOT NULL` *(`HMAC-SHA-384`)*, `ip_prefix_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `last_presence_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `expires_at TIMESTAMPTZ NOT NULL`, `revoked_at TIMESTAMPTZ`, `revoked_reason TEXT`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `(user_id) WHERE revoked_at IS NULL`; `(token_family_id)`; `(last_presence_at DESC) WHERE revoked_at IS NULL` (Eco Modus two-state presence query, [ADR-0018](../architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)). Persists `session_scope` and `mfa_verified_at` across refresh rotation (`#82`, `ADR-0016`). *(Ephemeral MFA/WebAuthn challenges live in encrypted TTL-bounded NATS JetStream KV; `ML-DSA-65` + transitional `Ed25519` JWKS signing keys mount via Azure Key Vault Managed HSM CSI / `*_FILE` per `ADR-0006` & `ADR-0024`.)* |
| **`user_admin.gm_promotion_requests`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `requester_user_id UUID NOT NULL REFERENCES user_admin.users(id)`, `target_gm_user_id UUID NOT NULL REFERENCES user_admin.users(id)`, `status TEXT NOT NULL CHECK (status IN ('PENDING','APPROVED','REJECTED','CANCELLED','EXPIRED'))`, `request_note_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `decision_reason_enc BYTEA` *(Tier 2 `ppenc1`)*, `decided_at TIMESTAMPTZ`, `expires_at TIMESTAMPTZ NOT NULL`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `CHECK (requester_user_id <> target_gm_user_id)` | `UNIQUE (requester_user_id) WHERE status = 'PENDING'`; `(target_gm_user_id, status, expires_at)`. Enforces peer `PLAYER` → `GAME_MASTER` promotion (`#81`). |
| **`user_admin.user_bans`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `user_id UUID NOT NULL REFERENCES user_admin.users(id)`, `banned_by_admin_id UUID NOT NULL REFERENCES user_admin.users(id)`, `prior_role TEXT NOT NULL CHECK (prior_role IN ('PLAYER','GAME_MASTER','SCIENTIST'))`, `reason_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `banned_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `lifted_at TIMESTAMPTZ`, `lifted_by_admin_id UUID REFERENCES user_admin.users(id)`, `lift_reason_enc BYTEA` *(Tier 2 `ppenc1`)*, `CHECK (user_id <> banned_by_admin_id)`, `CHECK ((lifted_at IS NULL AND lifted_by_admin_id IS NULL) OR (lifted_at IS NOT NULL AND lifted_by_admin_id IS NOT NULL))` | `UNIQUE (user_id) WHERE lifted_at IS NULL`; `(user_id, banned_at DESC)`. `REVOKE DELETE`. |
| **`user_admin.eco_mode_policies`** | L1 | `id SMALLINT PRIMARY KEY CHECK (id = 1)`, `profile TEXT NOT NULL CHECK (profile IN ('OFF','BALANCED','DEEP_ECO'))`, `tier_overrides JSONB NOT NULL DEFAULT '{}'` *(Tier 3 field-encrypted sensitive sub-fields via `_ppenc`)*, `updated_by_admin_id UUID NOT NULL REFERENCES user_admin.users(id)`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()` | Singleton policy table broadcast via `eco.config.updated` ([ADR-0018](../architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)). |
| **`user_admin.groups`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `name_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `game_master_id UUID NOT NULL REFERENCES user_admin.users(id)`, `status TEXT NOT NULL CHECK (status IN ('LOBBY','ACTIVE','PAUSED_NO_GM','ARCHIVED'))`, `sim_start_date DATE`, `simulation_config JSONB NOT NULL DEFAULT '{}'` *(Tier 3 field-encrypted sensitive sub-fields via `_ppenc`)*, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `CHECK (status = 'LOBBY' OR sim_start_date IS NOT NULL)` | `(game_master_id, status)`; `(status, updated_at DESC)`. *(Live clock state lives in `sim_clock.group_clocks`, not here.)* |
| **`user_admin.group_memberships`** | L2 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `group_id UUID NOT NULL REFERENCES user_admin.groups(id)`, `user_id UUID NOT NULL REFERENCES user_admin.users(id)`, `member_role TEXT NOT NULL CHECK (member_role IN ('PLAYER','GAME_MASTER'))`, `selected_character_id UUID` *(logical ref → `character_registry.characters`)*, `selection_locked_at TIMESTAMPTZ`, `joined_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `removed_at TIMESTAMPTZ` | `UNIQUE (group_id, user_id) WHERE removed_at IS NULL`; `UNIQUE (group_id, selected_character_id) WHERE selected_character_id IS NOT NULL AND removed_at IS NULL`; `(selected_character_id) WHERE removed_at IS NULL`. `BEFORE INSERT` trigger rejects `SYSTEM_ADMIN`/`SCIENTIST` users. |
| **`user_admin.group_invitations`** | L2 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `group_id UUID NOT NULL REFERENCES user_admin.groups(id)`, `invited_by_user_id UUID NOT NULL REFERENCES user_admin.users(id)`, `invitee_user_id UUID REFERENCES user_admin.users(id)`, `invite_token_hash BYTEA NOT NULL UNIQUE` *(48-byte `SHA-384`)*, `status TEXT NOT NULL CHECK (status IN ('PENDING','ACCEPTED','DECLINED','EXPIRED','REVOKED'))`, `expires_at TIMESTAMPTZ NOT NULL`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `(group_id, status)`; `(invitee_user_id, status) WHERE invitee_user_id IS NOT NULL`. |
| **`user_admin.audit_logs`** | L0 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `occurred_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `actor_user_id UUID`, `actor_role TEXT`, `action TEXT NOT NULL`, `target_type TEXT NOT NULL`, `target_id UUID`, `group_id UUID`, `correlation_id UUID NOT NULL`, `service_version TEXT NOT NULL`, `old_state_enc BYTEA` *(Tier 2 `ppenc1`)*, `new_state_enc BYTEA` *(Tier 2 `ppenc1`)*, `metadata_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)* | `REVOKE UPDATE, DELETE`; `(occurred_at DESC)`, `(actor_user_id, occurred_at DESC)`, `(correlation_id)`. Range-partitioned by `occurred_at` in Phase 5; zero FKs so immutable encrypted audit records survive user deletion. |

**Outbox Stream (`USERS_GOVERNANCE`):** `system.bootstrap.completed`, `user.registered`, `user.session.prewarming`, `user.session.started`, `user.session.ended`, `user.session.revoked`, `user.role.updated`, `user.gm_promotion.requested`, `user.gm_promotion.approved`, `user.gm_promotion.rejected`, `user.gm_promotion.cancelled`, `user.gm_promotion.expired`, `user.gm.initial_nominated`, `user.gm_role.revoked`, `user.banned`, `user.unbanned`, `eco.config.updated`, `group.created`, `group.started`, `group.paused_no_gm`, `group.gm_reassigned`, `group.archived`, `group.config.updated`, `group.member.joined`, `group.member.removed`, `group.character.selected`, `group.npc.activated`.

---

### 5.2 Bounded Context 2 — Built-In Static Website & Authenticated Portal (`website.*`)

- **Owning Microservice:** `services/website-service/` (`website` namespace → `snet-website`, Eco Modus **Tier 0 Always-On**)
- **Database Roles & Root KEK:** `website_migrator` (DDL Jobs) / `website_app` (DML pods); isolated Root KEK **`WEBSITE_KEK_FILE`** (`website.encryption_keys`)
- **Governing ADRs:** [ADR-0013](../architecture/ADR-0013-static-website-service-and-public-results-presentation.md), [ADR-0017](../architecture/ADR-0017-system-setup-and-bootstrap-process.md), [ADR-0018](../architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)
- **Hardening Grants:** `BEFORE UPDATE/DELETE` trigger sealing `PUBLISHED` rows in `website.page_revisions`; `BEFORE DELETE` trigger protecting `is_system_page = true` rows in `website.pages` and `website.page_publications`; `REVOKE DELETE ON website.encryption_keys FROM website_app;`

```mermaid
flowchart BT
    subgraph L2["Level 2"]
        PUB["page_publications\n(PK: page_id; composite FK\n(page_id, published_revision_id))"]
    end
    subgraph L1["Level 1"]
        PAR["page_allowed_roles\n(1NF normalized RBAC roles)"]
        PRV["page_revisions\n(UNIQUE (page_id, id))"]
        SRR["snapshot_required_roles\n(1NF normalized RBAC roles)"]
    end
    subgraph L0["Level 0 (Roots)"]
        PG["pages\n(GENERATED is_system_page & access_scope)"]
        SRS["service_result_snapshots"]
        OUT["outbox_events"]
    end

    PUB --> PRV
    PAR --> PG
    PRV --> PG
    SRR --> SRS
```

| Table | Level | Columns, Types & Constraints (≥3NF) | Key Indexes & Immutability / Triggers |
| :--- | :---: | :--- | :--- |
| **`website.pages`** | L0 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `slug TEXT NOT NULL`, `page_type TEXT NOT NULL CHECK (page_type IN ('LANDING_PAGE','IMPRINT','PRIVACY_POLICY','CUSTOM_STATIC'))`, `locale TEXT NOT NULL DEFAULT 'en'`, `is_system_page BOOLEAN GENERATED ALWAYS AS (page_type IN ('LANDING_PAGE','IMPRINT','PRIVACY_POLICY')) STORED`, `access_scope TEXT GENERATED ALWAYS AS (CASE WHEN page_type IN ('LANDING_PAGE','IMPRINT','PRIVACY_POLICY') THEN 'PUBLIC' ELSE 'AUTHENTICATED_RBAC' END) STORED`, `version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1)`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `UNIQUE (slug, locale)`, `CHECK ((page_type = 'LANDING_PAGE' AND slug = 'landing') OR (page_type = 'IMPRINT' AND slug = 'imprint') OR (page_type = 'PRIVACY_POLICY' AND slug = 'privacy') OR (page_type = 'CUSTOM_STATIC' AND slug NOT IN ('landing','imprint','privacy')))` | `(access_scope, slug, locale)`. **`BEFORE DELETE` trigger** blocks deleting rows where `is_system_page = true`. Structurally impossible to create a 4th `PUBLIC` static page (`#77`). |
| **`website.page_allowed_roles`** | L1 | `page_id UUID NOT NULL REFERENCES website.pages(id) ON DELETE CASCADE`, `role_code TEXT NOT NULL CHECK (role_code IN ('PLAYER','GAME_MASTER','SYSTEM_ADMIN','SCIENTIST'))`, `PRIMARY KEY (page_id, role_code)` | **`BEFORE INSERT` trigger** rejects inserting roles for `is_system_page = true` (`PUBLIC`) pages; deferrable constraint trigger verifies every published `CUSTOM_STATIC` page has `>= 1` allowed role. |
| **`website.page_revisions`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `page_id UUID NOT NULL REFERENCES website.pages(id) ON DELETE RESTRICT`, `revision_number INT NOT NULL CHECK (revision_number >= 1)`, `title TEXT NOT NULL`, `meta_description TEXT NOT NULL DEFAULT ''`, `content_markdown_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `rendered_html_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `content_sha384 TEXT NOT NULL`, `showcase_config JSONB NOT NULL DEFAULT '{}'` *(Tier 3 field-encrypted sensitive sub-fields via `_ppenc`)*, `status TEXT NOT NULL CHECK (status IN ('DRAFT','PUBLISHED'))`, `requires_operator_review BOOLEAN NOT NULL DEFAULT false`, `change_summary_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `author_user_id UUID NOT NULL` *(logical ref → `user_admin.users`)*, `service_version TEXT NOT NULL`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `UNIQUE (page_id, revision_number)`, `UNIQUE (page_id, id)` *(supports same-page composite FK)* | **`BEFORE INSERT/UPDATE` trigger** rejects non-empty `showcase_config` (`<> '{}'::jsonb`) whenever parent `pages.access_scope = 'PUBLIC'`, and **forbids any `UPDATE` or `DELETE` once `status = 'PUBLISHED'`** (allowing strictly a single `DRAFT → PUBLISHED` seal transition). |
| **`website.page_publications`** | L2 | `page_id UUID PRIMARY KEY REFERENCES website.pages(id) ON DELETE RESTRICT`, `published_revision_id UUID NOT NULL`, `published_by_user_id UUID NOT NULL` *(logical ref → `user_admin.users`)*, `published_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `FOREIGN KEY (page_id, published_revision_id) REFERENCES website.page_revisions(page_id, id) ON DELETE RESTRICT` | Resolves the `pages ⇄ page_revisions` cycle cleanly into a 3-level tree ([§4.1](#41-resolved-cycle-1-websitepages--websitepage_revisions--strict-3-level-tree)); `BEFORE DELETE` trigger blocks unpublishing `is_system_page = true` pages; `BEFORE INSERT/UPDATE` verifies referenced revision has `status = 'PUBLISHED'`. |
| **`website.service_result_snapshots`** | L0 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `widget_key TEXT NOT NULL UNIQUE CHECK (widget_key IN ('world_chat_directory','population_stats','community_almanacs','codex_stats','platform_status'))`, `source_service TEXT NOT NULL`, `payload_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `content_sha384 TEXT NOT NULL`, `refreshed_at TIMESTAMPTZ NOT NULL`, `expires_at TIMESTAMPTZ NOT NULL`, `service_version TEXT NOT NULL` | `(expires_at)`. Serves authenticated `/portal/*` without waking sleeping Eco Modus tiers ([ADR-0018](../architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)). |
| **`website.snapshot_required_roles`** | L1 | `snapshot_id UUID NOT NULL REFERENCES website.service_result_snapshots(id) ON DELETE CASCADE`, `role_code TEXT NOT NULL CHECK (role_code IN ('PLAYER','GAME_MASTER','SYSTEM_ADMIN','SCIENTIST'))`, `PRIMARY KEY (snapshot_id, role_code)` | 1NF normalized role gate replacing `required_roles TEXT[]`. |

**Outbox Stream (`WEBSITE_EVENTS`):** `website.page.published`, `website.page.rolled_back`, `website.service_results.refreshed`.

---

### 5.3 Bounded Context 3 — Real-Time World, Group & Direct Chat (`chat.*`)

- **Owning Microservices:** `services/chat-world-registry/` (writes `world_servers` & seeds `GLOBAL` `channels`) and `services/chat-service/` (writes all remaining tables) (`chat` namespace → `snet-chat`, Eco Modus **Tier 3 `chat`**)
- **Database Roles & Root KEK:** `chat_migrator` (DDL Jobs) / `chat_world_registry_app` & `chat_service_app` (table-scoped DML pods); isolated Root KEK **`CHAT_KEK_FILE`** (`chat.encryption_keys`)
- **Governing ADRs:** [ADR-0001](../architecture/ADR-0001-minimum-postgresql-version.md), [ADR-0002](../architecture/ADR-0002-world-chat-microservices-and-server-selection.md), [ADR-0017](../architecture/ADR-0017-system-setup-and-bootstrap-process.md), [ADR-0022](../architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md), [ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)
- **Hardening Grants:** `REVOKE UPDATE, DELETE ON chat.moderation_logs FROM chat_service_app; REVOKE DELETE ON chat.encryption_keys FROM chat_service_app;` and non-overlapping write grants between `chat_world_registry_app` (`world_servers`, `GLOBAL` `channels`) and `chat_service_app`.

```mermaid
flowchart BT
    subgraph L3["Level 3"]
        CRM["channel_read_markers"]
        MOD["moderation_logs (immutable)"]
    end
    subgraph L2["Level 2"]
        MSG["messages"]
    end
    subgraph L1["Level 1"]
        UWP["user_world_preferences"]
        CH["channels\n(GLOBAL | GROUP | DIRECT subtype CHECK)"]
    end
    subgraph L0["Level 0 (Roots)"]
        WS["world_servers"]
        BLK["user_blocks (global scope)"]
        OUT["outbox_events"]
    end

    CRM --> CH & MSG
    MOD --> CH & MSG
    MSG --> CH
    UWP --> WS
    CH --> WS
```

| Table | Level | Columns, Types & Constraints (≥3NF) | Key Indexes & Immutability / Triggers |
| :--- | :---: | :--- | :--- |
| **`chat.world_servers`** | L0 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `slug TEXT NOT NULL UNIQUE`, `display_name TEXT NOT NULL`, `region TEXT NOT NULL`, `language TEXT NOT NULL`, `category TEXT NOT NULL CHECK (category IN ('GENERAL','ROLEPLAY','SCIENCE','NEWCOMER'))`, `status TEXT NOT NULL CHECK (status IN ('ONLINE','HIGH_LOAD','FULL','MAINTENANCE','DRAINING'))`, `max_capacity INT NOT NULL CHECK (max_capacity > 0)`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `(status, language, region, category)`. Idempotent Stage 6 bootstrap via `ON CONFLICT (slug) DO NOTHING`. |
| **`chat.user_world_preferences`** | L1 | `user_id UUID PRIMARY KEY` *(logical ref → `user_admin.users`)*, `world_server_id UUID NOT NULL REFERENCES chat.world_servers(id)`, `switched_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `(world_server_id)`. Restores chosen realm seamlessly after pod restart or Eco Modus wake. |
| **`chat.channels`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `channel_type TEXT NOT NULL CHECK (channel_type IN ('GLOBAL','GROUP','DIRECT'))`, `world_server_id UUID REFERENCES chat.world_servers(id)`, `group_id UUID` *(logical ref → `user_admin.groups`)*, `dm_user_low_id UUID` *(logical ref → `user_admin.users`)*, `dm_user_high_id UUID` *(logical ref → `user_admin.users`)*, `custom_name_enc BYTEA` *(Tier 2 `ppenc1`)*, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `CHECK ((channel_type = 'GLOBAL' AND world_server_id IS NOT NULL AND group_id IS NULL AND dm_user_low_id IS NULL AND dm_user_high_id IS NULL AND custom_name_enc IS NULL) OR (channel_type = 'GROUP' AND group_id IS NOT NULL AND world_server_id IS NULL AND dm_user_low_id IS NULL AND dm_user_high_id IS NULL) OR (channel_type = 'DIRECT' AND dm_user_low_id IS NOT NULL AND dm_user_high_id IS NOT NULL AND dm_user_low_id < dm_user_high_id AND world_server_id IS NULL AND group_id IS NULL AND custom_name_enc IS NULL))` | `UNIQUE (world_server_id) WHERE channel_type = 'GLOBAL'`; `UNIQUE (group_id) WHERE channel_type = 'GROUP'`; `UNIQUE (dm_user_low_id, dm_user_high_id) WHERE channel_type = 'DIRECT'`; `(dm_user_high_id) WHERE channel_type = 'DIRECT'`. |
| **`chat.messages`** | L2 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `channel_id UUID NOT NULL REFERENCES chat.channels(id)`, `sender_user_id UUID NOT NULL` *(logical ref → `user_admin.users`)*, `body_enc BYTEA NOT NULL` *(Tier 2 `ppenc1` with per-channel HKDF-SHA-384 subkey & `(channel_id, id, sender_user_id)` AAD)*, `body_char_len SMALLINT NOT NULL CHECK (body_char_len BETWEEN 1 AND 2000)`, `is_redacted BOOLEAN NOT NULL DEFAULT false`, `sent_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `(channel_id, id DESC)` (PostgreSQL 19 `uuidv7()` cursor pagination); `(sender_user_id, sent_at DESC)`. Range-partitioned by `sent_at` in Phase 5; zero plaintext chat bodies on disk/WAL/backups and zero redundant `recipient_user_id` (DM pair lives on `chat.channels`). |
| **`chat.channel_read_markers`** | L3 | `user_id UUID NOT NULL` *(logical ref → `user_admin.users`)*, `channel_id UUID NOT NULL REFERENCES chat.channels(id)`, `last_read_message_id UUID NOT NULL REFERENCES chat.messages(id)`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `PRIMARY KEY (user_id, channel_id)` | Enables unread badges across World, Group, and DM channels. |
| **`chat.user_blocks`** | L0 | `blocker_user_id UUID NOT NULL` *(logical ref → `user_admin.users`)*, `blocked_user_id UUID NOT NULL` *(logical ref → `user_admin.users`)*, `scope TEXT NOT NULL CHECK (scope IN ('BLOCK','MUTE'))`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `PRIMARY KEY (blocker_user_id, blocked_user_id)`, `CHECK (blocker_user_id <> blocked_user_id)` | `(blocked_user_id)`. Global across all World Chat Servers ([ADR-0002](../architecture/ADR-0002-world-chat-microservices-and-server-selection.md)); also queried via gRPC by `character-registry` for `CHARACTER_TRANSFER` `REQUEST` anti-harassment. |
| **`chat.moderation_logs`** | L3 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `channel_id UUID NOT NULL REFERENCES chat.channels(id)`, `message_id UUID REFERENCES chat.messages(id)`, `actor_user_id UUID NOT NULL`, `target_user_id UUID`, `action TEXT NOT NULL CHECK (action IN ('REDACT_MESSAGE','MUTE_IN_GROUP','REPORT_CONTENT','FILTER_REJECTED'))`, `reason_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `service_version TEXT NOT NULL`, `occurred_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `REVOKE UPDATE, DELETE`; `(channel_id, occurred_at DESC)`, `(target_user_id, occurred_at DESC)`. |

**Outbox / NATS Streams (`CHAT_WORLD`, `CHAT_GROUP`, `CHAT_DM`):** `chat.world.<world_server_id>`, `chat.group.<group_id>`, `chat.dm.<dm_user_low_id>.<dm_user_high_id>`, `chat.world_server.status_changed`.

---

### 5.4 Bounded Context 4 — Character Registry, Biology, Lineage & Transfers (`character_registry.*`)

- **Owning Microservice:** `services/character-registry/` *(sole PostgreSQL writer/reader)*; `sheet-aggregator`, `attr-*`, and `sim-*` interact strictly via mTLS gRPC (`libs/proto/princesspink/character/v1`) and NATS JetStream (`character-sheet` namespace → `snet-character-sheet`, Eco Modus **Tier 2 `gameplay-sheets`** — pinned awake while `running_group_clocks_count > 0`)
- **Database Roles & Root KEK:** `character_registry_migrator` (DDL Jobs) / `character_registry_app` (DML pods); isolated Root KEK **`CHARACTER_REGISTRY_KEK_FILE`** (`character_registry.encryption_keys`) plus `SQLITE_GAMETES_KEK_FILE` for wrapping per-artifact gamete SQLite DEKs (`ADR-0024`)
- **Governing ADRs:** [ADR-0001](../architecture/ADR-0001-minimum-postgresql-version.md), [ADR-0007](../architecture/ADR-0007-shared-uuid-utilities.md), [ADR-0020](../architecture/ADR-0020-character-desire-points-and-biological-recovery.md), [ADR-0021](../architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md), [ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), plus [`docs/Concept.md`](../Concept.md) §2.1–§2.15 (`#28`, `#31`, `#36`, `#65`, `#68`, `#78`)
- **Hardening Grants:** `REVOKE UPDATE, DELETE` on `character_attribute_history`, `character_parents`, `character_genomes`, `character_generation_records`, `lifecycle_events`, `weight_adjustments`, `health_adjustments`, `roleplay_events`; `REVOKE DELETE` on `characters`, `character_egg_reserves`, `character_transfers`, `pregnancies`, `simulation_runs`, `ejaculation_records`, `menstruation_cycles`, `encryption_keys`.

```mermaid
flowchart BT
    subgraph L4["Level 4"]
        CAH["character_attribute_history\n(Append-Only Temporal Ledger)"]
    end
    subgraph L3["Level 3"]
        PRG["pregnancies\n(GiST Non-Overlap Exclusion)"]
        EJ["ejaculation_records"]
    end
    subgraph L2["Level 2"]
        SR["simulation_runs\n(Strict 1 MALE + 1 FEMALE)"]
    end
    subgraph L1["Level 1 (Direct Children of characters / catalog)"]
        CP["character_parents\n(Acyclic Lineage Edges)"]
        GEN["character_genomes (1:1)"]
        HP["character_health_profiles (1:1)"]
        IP["character_intercourse_profiles (1:1)"]
        FP["character_female_reproductive_profiles (1:0..1)"]
        MP["character_male_reproductive_profiles (1:0..1)"]
        BP["character_breast_profiles (1:0..1 Female Only)"]
        ER["character_egg_reserves (1:0..1 Female Only)"]
        GR["character_generation_records (1:0..1)"]
        CMD["character_medical_drugs"]
        MC["menstruation_cycles"]
        LE["lifecycle_events"]
        GCP["group_character_participations"]
        GDC["group_desire_checkpoints"]
        OA["ownership_agreements"]
        NOC["npc_ownership_claims"]
        CT["character_transfers"]
        WA["weight_adjustments"]
        HA["health_adjustments"]
        PB["partner_bonds"]
        RPE["roleplay_events"]
    end
    subgraph L0["Level 0 (Independent Roots)"]
        C["characters\n(Zero Self-FKs)"]
        MDC["medical_drug_catalog"]
        OUT["outbox_events"]
    end

    CAH --> C & PRG
    PRG --> C & SR
    EJ --> C & SR
    SR --> C & RPE
    CMD --> C & MDC
    CP & GEN & HP & IP & FP & MP & BP & ER & GR & MC & LE & GCP & GDC & OA & NOC & CT & WA & HA & PB & RPE --> C
```

#### Core Identity, Parentage, Genome & Generation Tables (Levels 0–1)

| Table | Level | Columns, Types & Constraints (≥3NF) | Key Indexes & Immutability / Triggers |
| :--- | :---: | :--- | :--- |
| **`character_registry.characters`** | L0 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `owner_user_id UUID` *(logical ref → `user_admin.users`; NULL while unowned NPC)*, `origin_group_id UUID` *(logical ref → `user_admin.groups`; NULL for Player founders / standalone offspring)*, `creation_source TEXT NOT NULL CHECK (creation_source IN ('CONCEPTION','SYSTEM_SEED','GM_NPC','PLAYER_NEW_FAMILY','PLAYER_GROUP_JOIN'))`, `name_enc BYTEA` *(Tier 2 `ppenc1` AEAD; AAD bound to `id`; `RedactedLineageNode` decrypts strictly `name_enc` alongside `id` and `date_of_birth`)*, `gender TEXT NOT NULL CHECK (gender IN ('FEMALE','MALE'))`, `blood_type TEXT NOT NULL CHECK (blood_type IN ('A+','A-','B+','B-','AB+','AB-','O+','O-'))`, `lifecycle_state TEXT NOT NULL CHECK (lifecycle_state IN ('CONCEIVED','GESTATING','ALIVE','DECEASED'))`, `life_simulation_status TEXT NOT NULL DEFAULT 'LIVE_SIMULATING' CHECK (life_simulation_status IN ('LIVE_SIMULATING','COMPLETED'))`, `simulated_until_sim TIMESTAMPTZ`, `conceived_at_sim TIMESTAMPTZ`, `date_of_birth DATE`, `date_of_death DATE`, `natural_cause_category TEXT CHECK (natural_cause_category IS NULL OR natural_cause_category IN ('BREAST_NEOPLASM_NATURAL','CARDIOVASCULAR_NATURAL','SENESCENCE_NATURAL','METABOLIC_NATURAL','RESPIRATORY_NATURAL','INFECTIOUS_NATURAL','OTHER_NATURAL','PRENATAL_LOSS'))`, `height_cm REAL CHECK (height_cm IS NULL OR height_cm > 0)`, `weight_kg REAL CHECK (weight_kg IS NULL OR weight_kg > 0)`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `CHECK (date_of_birth IS NULL OR date_of_death IS NULL OR date_of_death >= date_of_birth)`, `CHECK (lifecycle_state = 'DECEASED' OR natural_cause_category IS NULL)` | Partial `(owner_user_id) WHERE owner_user_id IS NOT NULL`; `(origin_group_id) WHERE origin_group_id IS NOT NULL`; `(date_of_birth, date_of_death) WHERE owner_user_id IS NULL AND date_of_birth IS NOT NULL` (NPC claim & GM era-alive lookup). `REVOKE DELETE`; **`BEFORE UPDATE` trigger** seals `creation_source`, `gender`, `blood_type`, `origin_group_id`, `conceived_at_sim`, `date_of_birth` (once set), and—once `life_simulation_status = 'COMPLETED'`—seals `life_simulation_status`, `date_of_death`, `natural_cause_category`, `height_cm` permanently (`#65`, `#78`). |
| **`character_registry.character_parents`** | L1 | `child_character_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `parent_role TEXT NOT NULL CHECK (parent_role IN ('MOTHER','FATHER'))`, `parent_character_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `PRIMARY KEY (child_character_id, parent_role)`, `UNIQUE (child_character_id, parent_character_id)`, `CHECK (child_character_id <> parent_character_id)` | `(parent_character_id, child_character_id)` (single B-tree scan for all children of any parent). `REVOKE UPDATE, DELETE`; **`BEFORE INSERT` trigger** enforces `MOTHER → FEMALE`, `FATHER → MALE`, `child.creation_source = 'CONCEPTION'`, and `parent.date_of_birth < child.conceived_at_sim` (strict biological DAG acyclicity; [§4.2](#42-resolved-cycle-2-character_registrycharacters-self-fk--separate-acyclic-edge-table)). |
| **`character_registry.character_genomes`** | L1 | `character_id UUID PRIMARY KEY REFERENCES character_registry.characters(id)`, `diploid_dna_enc BYTEA NOT NULL` *(Tier 2 `ppenc1` AEAD over compact 23-pair binary encoding, AAD bound to `character_id` + `genome_schema_version`)*, `genetic_risk_markers_enc BYTEA NOT NULL` *(Tier 2 `ppenc1` AEAD sealing hereditary risk markers)*, `abo_alleles TEXT NOT NULL CHECK (abo_alleles IN ('AA','AO','BB','BO','AB','OO'))`, `rhd_alleles TEXT NOT NULL CHECK (rhd_alleles IN ('DD','Dd','dd'))`, `chromosomal_viability_score REAL NOT NULL CHECK (chromosomal_viability_score BETWEEN 0 AND 1)`, `lethal_recessive_load REAL NOT NULL CHECK (lethal_recessive_load >= 0)`, `genome_schema_version TEXT NOT NULL`, `service_version TEXT NOT NULL`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `REVOKE UPDATE, DELETE` (100% immutable once conceived or generated; raw 23-pair DNA never stored plaintext on disk per `ADR-0024`). |
| **`character_registry.character_generation_records`** | L1 | `character_id UUID PRIMARY KEY REFERENCES character_registry.characters(id)`, `creation_source TEXT NOT NULL CHECK (creation_source IN ('SYSTEM_SEED','GM_NPC','PLAYER_NEW_FAMILY','PLAYER_GROUP_JOIN'))`, `seed_manifest_key TEXT` *(nullable; non-null for `SYSTEM_SEED` Stage 6 idempotency)*, `generated_by_user_id UUID` *(logical ref; NULL for `SYSTEM_SEED`)*, `target_group_id UUID` *(logical ref)*, `reference_sim_date DATE NOT NULL`, `initial_age_years REAL NOT NULL CHECK (initial_age_years >= 0)`, `generation_params_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `prng_seed_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `service_version TEXT NOT NULL`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `REVOKE UPDATE, DELETE`; `(seed_manifest_key) WHERE seed_manifest_key IS NOT NULL`; `(generated_by_user_id, created_at DESC)`. |

#### Cohesive 1:1 / 1:0..1 Biological Profile Subtypes & Medication Catalog (Levels 0–1)

| Table | Level | Columns, Types & Constraints (≥3NF) | Key Indexes & Immutability / Triggers |
| :--- | :---: | :--- | :--- |
| **`character_registry.character_health_profiles`** | L1 | `character_id UUID PRIMARY KEY REFERENCES character_registry.characters(id)`, `heart_health TEXT NOT NULL CHECK (heart_health IN ('ILL','HEALTHY_NOT_SPORTY','HEALTHY_NORMAL','HEALTHY_SPORTY'))`, `waking_heart_rate_bpm REAL NOT NULL CHECK (waking_heart_rate_bpm BETWEEN 30 AND 220)`, `muscle_condition TEXT NOT NULL CHECK (muscle_condition IN ('WEAK','NORMAL','SPORTY','BODY_BUILDER'))`, `blood_pressure_systolic_mmhg SMALLINT NOT NULL CHECK (blood_pressure_systolic_mmhg BETWEEN 50 AND 260)`, `blood_pressure_diastolic_mmhg SMALLINT NOT NULL CHECK (blood_pressure_diastolic_mmhg BETWEEN 30 AND 160)`, `respiratory_health TEXT NOT NULL CHECK (respiratory_health IN ('IMPAIRED','BELOW_AVERAGE','NORMAL','ATHLETIC'))`, `vo2_max_ml_kg_min REAL NOT NULL CHECK (vo2_max_ml_kg_min BETWEEN 10 AND 95)`, `metabolic_health TEXT NOT NULL CHECK (metabolic_health IN ('IMPAIRED','BORDERLINE','NORMAL','OPTIMAL'))`, `immune_health TEXT NOT NULL CHECK (immune_health IN ('COMPROMISED','BELOW_AVERAGE','NORMAL','ROBUST'))`, `sleep_recovery_quality TEXT NOT NULL CHECK (sleep_recovery_quality IN ('POOR','FAIR','GOOD','OPTIMAL'))`, `stress_level TEXT NOT NULL CHECK (stress_level IN ('LOW','MODERATE','ELEVATED','HIGH'))`, `rp_lifestyle_profile_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `updated_at_sim TIMESTAMPTZ NOT NULL` | Direct PK lookup on `character_id`; frontier cache synchronized atomically with `character_attribute_history`. |
| **`character_registry.character_intercourse_profiles`** | L1 | `character_id UUID PRIMARY KEY REFERENCES character_registry.characters(id)`, `fertility_score REAL NOT NULL CHECK (fertility_score BETWEEN 0 AND 100)`, `libido_score REAL NOT NULL CHECK (libido_score BETWEEN 0 AND 100)`, `intercourse_stamina REAL NOT NULL CHECK (intercourse_stamina BETWEEN 0 AND 100)`, `desire_points_max SMALLINT NOT NULL CHECK (desire_points_max = 0 OR desire_points_max BETWEEN 6 AND 60)`, `desire_points_current SMALLINT NOT NULL CHECK (desire_points_current >= 0 AND desire_points_current <= desire_points_max)`, `desire_genetic_temperament REAL NOT NULL CHECK (desire_genetic_temperament BETWEEN 0.80 AND 1.20)`, `last_desire_updated_at_sim TIMESTAMPTZ NOT NULL`, `desire_curve_version TEXT NOT NULL`, `updated_at_sim TIMESTAMPTZ NOT NULL` | Universal intercourse & Desire Points state ([ADR-0020](../architecture/ADR-0020-character-desire-points-and-biological-recovery.md); locked at `0/0` for characters `< 18` simulated years); **`BEFORE UPDATE` trigger** seals immutable `desire_genetic_temperament`. |
| **`character_registry.character_female_reproductive_profiles`** | L1 | `character_id UUID PRIMARY KEY REFERENCES character_registry.characters(id)`, `rh_sensitized BOOLEAN NOT NULL DEFAULT false`, `date_of_first_menstruation DATE`, `date_of_first_ovulation DATE`, `climacterium_state TEXT NOT NULL CHECK (climacterium_state IN ('PRE_MENARCHE','REPRODUCTIVE','PERIMENOPAUSAL','CLIMACTERIC'))`, `climacterium_date DATE`, `vaginismus BOOLEAN NOT NULL DEFAULT false`, `lubrication_quality REAL NOT NULL CHECK (lubrication_quality BETWEEN 0 AND 100)`, `updated_at_sim TIMESTAMPTZ NOT NULL` | **`BEFORE INSERT` trigger** enforces `characters.gender = 'FEMALE'`; **`BEFORE UPDATE` trigger** enforces monotonic `rh_sensitized` (once `true`, never reverts to `false`) and seals `date_of_first_menstruation`, `date_of_first_ovulation`, `climacterium_date` once recorded. |
| **`character_registry.character_male_reproductive_profiles`** | L1 | `character_id UUID PRIMARY KEY REFERENCES character_registry.characters(id)`, `date_of_first_fertility DATE`, `erection_quality REAL NOT NULL CHECK (erection_quality BETWEEN 0 AND 100)`, `ejaculation_quality REAL NOT NULL CHECK (ejaculation_quality BETWEEN 0 AND 100)`, `refractory_period_minutes INT NOT NULL CHECK (refractory_period_minutes >= 0)`, `desire_refractory_until_sim TIMESTAMPTZ`, `visual_preferences_enc BYTEA` *(Tier 2 `ppenc1` AEAD sealing immutable post-pubertal `preferred_breast_size_band`, `breast_preference_tolerance` [1.0–3.0], and `breast_visual_salience` [0.20–1.00] per [ADR-0021](../architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md) & [ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md))*, `updated_at_sim TIMESTAMPTZ NOT NULL` | **`BEFORE INSERT` trigger** enforces `characters.gender = 'MALE'`; **`BEFORE UPDATE` trigger** seals `visual_preferences_enc` permanently once non-null (immutable post-pubertal male visual preference traits). |
| **`character_registry.character_breast_profiles`** | L1 | `character_id UUID PRIMARY KEY REFERENCES character_registry.characters(id)`, `breast_genetic_baseline REAL NOT NULL CHECK (breast_genetic_baseline BETWEEN 0.00 AND 1.00)`, `breast_tissue_elasticity_gene REAL NOT NULL CHECK (breast_tissue_elasticity_gene BETWEEN 0.75 AND 1.25)`, `fibroglandular_density_gene REAL NOT NULL CHECK (fibroglandular_density_gene BETWEEN 0.00 AND 1.00)`, `breast_cancer_genetic_risk_enc BYTEA NOT NULL` *(Tier 2 `ppenc1` AEAD sealing hidden hereditary risk index `[0.50..10.00]`, reinforcing `REALISTIC_FOG` genetic privacy at rest)*, `breast_volume_ml REAL NOT NULL CHECK (breast_volume_ml = 0 OR breast_volume_ml BETWEEN 20 AND 2600)`, `breast_size_band TEXT NOT NULL CHECK (breast_size_band IN ('PRE_PUBERTAL','DEVELOPING','VERY_SMALL','SMALL','SMALL_MEDIUM','MEDIUM','MEDIUM_LARGE','LARGE','VERY_LARGE'))`, `breast_age_appearance_stage TEXT NOT NULL CHECK (breast_age_appearance_stage IN ('PRE_PUBERTAL','ADOLESCENT_MATURING','YOUTHFUL_FIRM','MATURE_BALANCED','PERIMENOPAUSAL_INVOLUTING','POSTMENOPAUSAL_ATROPHIC'))`, `breast_firmness_index SMALLINT NOT NULL CHECK (breast_firmness_index = 0 OR breast_firmness_index BETWEEN 10 AND 98)`, `pregnancy_volume_delta_ml REAL NOT NULL DEFAULT 0 CHECK (pregnancy_volume_delta_ml >= 0)`, `breast_ache_severity TEXT NOT NULL DEFAULT 'NONE' CHECK (breast_ache_severity IN ('NONE','MILD','MODERATE','SEVERE','ACUTE_ENGORGEMENT'))`, `breast_ache_score SMALLINT NOT NULL DEFAULT 0 CHECK (breast_ache_score BETWEEN 0 AND 100)`, `mammary_curve_version TEXT NOT NULL`, `updated_at_sim TIMESTAMPTZ NOT NULL`, `CHECK ((breast_size_band = 'PRE_PUBERTAL' AND breast_volume_ml = 0 AND breast_firmness_index = 0 AND breast_age_appearance_stage = 'PRE_PUBERTAL' AND pregnancy_volume_delta_ml = 0 AND breast_ache_score = 0 AND breast_ache_severity = 'NONE') OR (breast_size_band <> 'PRE_PUBERTAL' AND breast_volume_ml >= 20 AND breast_firmness_index >= 10 AND breast_age_appearance_stage <> 'PRE_PUBERTAL'))`, `CHECK ((breast_ache_severity = 'NONE' AND breast_ache_score <= 9) OR (breast_ache_severity <> 'NONE' AND breast_ache_score >= 10))` | **`BEFORE INSERT` trigger** enforces `characters.gender = 'FEMALE'`; **`BEFORE UPDATE` trigger** seals the 4 immutable genetic columns (`breast_genetic_baseline`, `breast_tissue_elasticity_gene`, `fibroglandular_density_gene`, `breast_cancer_genetic_risk_enc`) permanently; **strictly isolated from `portrait-renderer` and `RedactedLineageNode`** ([ADR-0021](../architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md)). |
| **`character_registry.character_egg_reserves`** | L1 | `character_id UUID PRIMARY KEY REFERENCES character_registry.characters(id)`, `initial_egg_count INT NOT NULL CHECK (initial_egg_count >= 0)`, `remaining_egg_count INT NOT NULL CHECK (remaining_egg_count >= 0 AND remaining_egg_count <= initial_egg_count)`, `sqlite_artifact_uri TEXT NOT NULL UNIQUE`, `artifact_dek_wrapped BYTEA NOT NULL` *(per-female unique 256-bit SQLite DEK wrapped with `SQLITE_GAMETES_KEK_FILE` via `hpke.MLKEM1024P384()` + `HKDF-SHA-384` + `AES-256-GCM`; [ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md))*, `archive_tier TEXT NOT NULL DEFAULT 'HOT' CHECK (archive_tier IN ('HOT','COOL','ARCHIVE'))`, `created_at_sim TIMESTAMPTZ NOT NULL`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `BEFORE INSERT` trigger enforces `characters.gender = 'FEMALE'`; `REVOKE DELETE` (never permanently deleted upon menopause/death so `REPLAY_IMMUTABLE` females can hydrate oocytes). |
| **`character_registry.medical_drug_catalog`** | L0 | `drug_code TEXT PRIMARY KEY`, `display_name TEXT NOT NULL`, `eligible_gender TEXT NOT NULL CHECK (eligible_gender IN ('MALE','FEMALE','ALL'))`, `is_active BOOLEAN NOT NULL DEFAULT true` | Seeded idempotently (`VIAGRA` → `MALE`, `CONTRACEPTION_PILL` → `FEMALE`); eliminates 3NF transitive dependency on `character_medical_drugs`. |
| **`character_registry.character_medical_drugs`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `character_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `drug_code TEXT NOT NULL REFERENCES character_registry.medical_drug_catalog(drug_code)`, `is_active BOOLEAN NOT NULL`, `started_at_sim TIMESTAMPTZ NOT NULL`, `stopped_at_sim TIMESTAMPTZ`, `updated_by_user_id UUID NOT NULL` *(logical ref → `user_admin.users`)*, `updated_at_sim TIMESTAMPTZ NOT NULL`, `CHECK ((is_active = true AND stopped_at_sim IS NULL) OR (is_active = false AND stopped_at_sim IS NOT NULL AND stopped_at_sim >= started_at_sim))` | `UNIQUE (character_id, drug_code) WHERE is_active = true`; `(character_id, started_at_sim DESC)`. `BEFORE INSERT` trigger verifies `characters.gender` matches `medical_drug_catalog.eligible_gender`. |
| **`character_registry.menstruation_cycles`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `character_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `start_date DATE NOT NULL`, `end_date DATE NOT NULL CHECK (end_date >= start_date)`, `ovulation_date DATE`, `ovulated_egg_cell_id BIGINT` *(logical cell PK inside `egg_reserve_<uuid>.sqlite`)*, `cycle_source TEXT NOT NULL DEFAULT 'NATURAL' CHECK (cycle_source IN ('NATURAL','PILL_WITHDRAWAL','PILL_BREAKTHROUGH'))`, `service_version TEXT NOT NULL`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `(character_id, start_date DESC)`; `REVOKE DELETE` (overlapping baseline cycles are logically superseded by reappearance pregnancies rather than deleted; `Concept §2.8.1`). |

#### Group Participation, Desire Overlays, Ownership, Transfers & Role-Play Tables (Levels 1–4)

| Table | Level | Columns, Types & Constraints (≥3NF) | Key Indexes & Immutability / Triggers |
| :--- | :---: | :--- | :--- |
| **`character_registry.group_character_participations`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `group_id UUID NOT NULL` *(logical ref → `user_admin.groups`)*, `character_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `participation_role TEXT NOT NULL CHECK (participation_role IN ('PLAYER_CHARACTER','NPC'))`, `simulation_mode TEXT NOT NULL CHECK (simulation_mode IN ('LIVE_PRIMARY','REPLAY_IMMUTABLE'))`, `activated_by_user_id UUID` *(logical ref; NULL for birth/seed)*, `entry_sim_date TIMESTAMPTZ NOT NULL`, `exit_sim_date TIMESTAMPTZ`, `status TEXT NOT NULL CHECK (status IN ('ACTIVE','DEPARTED','ENDED'))`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `CHECK ((status = 'ACTIVE' AND exit_sim_date IS NULL) OR (status <> 'ACTIVE' AND exit_sim_date IS NOT NULL AND exit_sim_date >= entry_sim_date))` | **`UNIQUE (character_id) WHERE simulation_mode = 'LIVE_PRIMARY' AND status = 'ACTIVE'`** (single primary writer — zero timeline forks); `(character_id, entry_sim_date, exit_sim_date)` (§2.10 `PLAYER_STANDALONE` timeline-isolation check); `(group_id, status)`. |
| **`character_registry.group_desire_checkpoints`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `group_id UUID NOT NULL` *(logical ref → `user_admin.groups`)*, `character_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `desire_points_current SMALLINT NOT NULL CHECK (desire_points_current BETWEEN 0 AND 60)`, `desire_refractory_until_sim TIMESTAMPTZ`, `last_desire_event_at_sim TIMESTAMPTZ NOT NULL`, `consecutive_encounter_count SMALLINT NOT NULL DEFAULT 0 CHECK (consecutive_encounter_count >= 0)`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `UNIQUE (group_id, character_id)` | Isolates `REPLAY_IMMUTABLE` Group-local encounter DP depletion without mutating canonical history ([ADR-0020](../architecture/ADR-0020-character-desire-points-and-biological-recovery.md)). |
| **`character_registry.ownership_agreements`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `character_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `mother_player_id UUID` *(logical ref; NULL if unowned NPC)*, `father_player_id UUID` *(logical ref; NULL if unowned NPC)*, `proposed_owner_user_id UUID NOT NULL`, `mother_accepted_at TIMESTAMPTZ`, `father_accepted_at TIMESTAMPTZ`, `gm_approved_by_user_id UUID`, `status TEXT NOT NULL CHECK (status IN ('PENDING','AGREED','REJECTED','CLOSED_PRENATAL_LOSS'))`, `agreed_at TIMESTAMPTZ`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `CHECK (proposed_owner_user_id = mother_player_id OR proposed_owner_user_id = father_player_id)` | `UNIQUE (character_id) WHERE status = 'PENDING'`; `(proposed_owner_user_id, status)`. |
| **`character_registry.npc_ownership_claims`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `character_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `claiming_user_id UUID NOT NULL`, `target_group_id UUID NOT NULL`, `reference_sim_date DATE NOT NULL`, `previous_creation_source TEXT NOT NULL CHECK (previous_creation_source IN ('SYSTEM_SEED','GM_NPC','CONCEPTION'))`, `approved_by_gm_id UUID`, `status TEXT NOT NULL CHECK (status IN ('CLAIMED','PENDING_GM_APPROVAL','REJECTED'))`, `claimed_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `(character_id, claimed_at DESC)`; `(claiming_user_id, target_group_id)`. |
| **`character_registry.character_transfers`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `character_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `transfer_type TEXT NOT NULL CHECK (transfer_type IN ('REQUEST','GIFT'))`, `transfer_scope TEXT NOT NULL CHECK (transfer_scope IN ('IN_GROUP','OUTSIDE_GROUP'))`, `group_id UUID`, `from_user_id UUID NOT NULL`, `to_user_id UUID NOT NULL`, `initiator_user_id UUID NOT NULL`, `status TEXT NOT NULL CHECK (status IN ('PENDING','COMPLETED','REVERTED','DECLINED','CANCELLED','EXPIRED'))`, `cancellation_reason TEXT CHECK (cancellation_reason IS NULL OR cancellation_reason IN ('INITIATOR_WITHDRAWN','GROUP_ENDED','CONTEXT_CHANGED','USER_INACTIVE','GM_REVERSAL_SUPERSEDED'))`, `from_user_accepted_at TIMESTAMPTZ`, `to_user_accepted_at TIMESTAMPTZ`, `prolongation_count SMALLINT NOT NULL DEFAULT 0 CHECK (prolongation_count BETWEEN 0 AND 3)`, `last_prolonged_at TIMESTAMPTZ`, `expires_at TIMESTAMPTZ NOT NULL`, `completed_at TIMESTAMPTZ`, `is_reversible BOOLEAN NOT NULL DEFAULT false`, `irreversible_at TIMESTAMPTZ`, `reverted_by_gm_id UUID`, `reverted_at TIMESTAMPTZ`, `reversion_reason_enc BYTEA` *(Tier 2 `ppenc1`)*, `note_enc BYTEA` *(Tier 2 `ppenc1`)*, `prior_group_seat_snapshot_enc BYTEA` *(Tier 2 `ppenc1`)*, `service_version TEXT NOT NULL`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `CHECK (from_user_id <> to_user_id)`, `CHECK ((transfer_type = 'GIFT' AND initiator_user_id = from_user_id) OR (transfer_type = 'REQUEST' AND initiator_user_id = to_user_id))`, `CHECK ((transfer_scope = 'IN_GROUP' AND group_id IS NOT NULL) OR (transfer_scope = 'OUTSIDE_GROUP' AND group_id IS NULL AND is_reversible = false))`, `CHECK (expires_at > created_at AND expires_at <= created_at + (INTERVAL '7 days' * (1 + prolongation_count)))`, `CHECK ((prolongation_count = 0 AND last_prolonged_at IS NULL) OR (prolongation_count > 0 AND last_prolonged_at IS NOT NULL))`, `CHECK ((status = 'CANCELLED') = (cancellation_reason IS NOT NULL))`, `CHECK (status NOT IN ('COMPLETED','REVERTED') OR (from_user_accepted_at IS NOT NULL AND to_user_accepted_at IS NOT NULL AND completed_at IS NOT NULL))`, `CHECK (NOT (status = 'COMPLETED' AND is_reversible = false) OR irreversible_at IS NOT NULL)`, `CHECK (status <> 'REVERTED' OR (reverted_by_gm_id IS NOT NULL AND reverted_at IS NOT NULL AND reversion_reason_enc IS NOT NULL))` | **`UNIQUE (character_id) WHERE status = 'PENDING'`**; `(to_user_id, status, expires_at)`; `(from_user_id, status, expires_at)`; `(group_id, status, completed_at DESC) WHERE group_id IS NOT NULL`. `REVOKE DELETE`; on `PENDING → COMPLETED`, `is_reversible` is set to `true` strictly for `IN_GROUP` (or sealed `false` + `irreversible_at = completed_at` for `OUTSIDE_GROUP`); **`BEFORE UPDATE` immutability trigger** permanently forbids flipping `is_reversible` from `false` → `true` once `OLD.status IN ('COMPLETED','REVERTED')` or `OLD.irreversible_at IS NOT NULL`, and forbids mutating any sealed/terminal transfer (`#31`). |
| **`character_registry.weight_adjustments`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `character_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `group_id UUID NOT NULL`, `adjusted_by_gm_id UUID NOT NULL`, `previous_weight_kg REAL NOT NULL CHECK (previous_weight_kg > 0)`, `new_weight_kg REAL NOT NULL CHECK (new_weight_kg > 0)`, `reason_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `adjusted_at_sim TIMESTAMPTZ NOT NULL`, `recorded_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `REVOKE UPDATE, DELETE`; `(character_id, adjusted_at_sim DESC)`. |
| **`character_registry.health_adjustments`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `character_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `group_id UUID NOT NULL`, `adjusted_by_user_id UUID NOT NULL`, `actor_role TEXT NOT NULL CHECK (actor_role IN ('PLAYER','GAME_MASTER'))`, `indicator_code TEXT NOT NULL`, `previous_value_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `new_value_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `reason_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `adjusted_at_sim TIMESTAMPTZ NOT NULL`, `recorded_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `REVOKE UPDATE, DELETE`; `(character_id, adjusted_at_sim DESC)`. |
| **`character_registry.partner_bonds`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `group_id UUID NOT NULL`, `character_a_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `character_b_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `bond_type TEXT NOT NULL CHECK (bond_type IN ('ACQUAINTANCE','PARTNER','SPOUSE','CO_PARENT'))`, `synchrony_score REAL NOT NULL CHECK (synchrony_score BETWEEN 0 AND 100)`, `established_at_sim TIMESTAMPTZ NOT NULL`, `updated_at_sim TIMESTAMPTZ NOT NULL`, `CHECK (character_a_id < character_b_id)`, `UNIQUE (group_id, character_a_id, character_b_id)` | `(group_id, character_b_id)`. Canonical `character_a_id < character_b_id` ordering prevents duplicate symmetric rows. |
| **`character_registry.lifecycle_events`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `character_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `group_id UUID`, `event_type TEXT NOT NULL`, `occurred_at_sim TIMESTAMPTZ NOT NULL`, `payload_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `service_version TEXT NOT NULL`, `recorded_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `REVOKE UPDATE, DELETE`; `(character_id, occurred_at_sim DESC)`. |
| **`character_registry.roleplay_events`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `group_id UUID NOT NULL`, `initiated_by_user_id UUID NOT NULL`, `actor_role TEXT NOT NULL CHECK (actor_role IN ('GAME_MASTER','PLAYER'))`, `event_type TEXT NOT NULL CHECK (event_type IN ('ACCIDENTAL_PREMATURE_EJACULATION','BROKEN_CONDOM','FORGOTTEN_CONTRACEPTION_PILL','FEMALE_ORGASM','EMERGENCY_CONTRACEPTION','OVULATION_SHIFT','HYPEROVULATION_EVENT','POST_COITAL_REST_MODIFIER','TIMED_FERTILE_WINDOW_ENCOUNTER','ACUTE_LIFE_EVENT','CLINICAL_SUPPORT_EVENT','ENVIRONMENTAL_SEASON_EVENT'))`, `primary_character_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `partner_character_id UUID REFERENCES character_registry.characters(id)`, `orgasm_type TEXT CHECK (orgasm_type IS NULL OR orgasm_type IN ('CLITORAL','VAGINAL'))`, `simulation_triggered BOOLEAN NOT NULL DEFAULT false`, `encounter_protection TEXT NOT NULL DEFAULT 'NONE' CHECK (encounter_protection IN ('NONE','CONDOM','WITHDRAWAL','CONTRACEPTION_PILL','DUAL_METHOD'))`, `event_params_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `roll_outcome_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `visibility TEXT NOT NULL CHECK (visibility IN ('GROUP_PUBLIC','PARTICIPANTS_ONLY','GM_SECRET'))`, `reason_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `occurred_at_sim TIMESTAMPTZ NOT NULL`, `prng_seed_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `service_version TEXT NOT NULL`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `CHECK (partner_character_id IS NULL OR partner_character_id <> primary_character_id)`, `CHECK ((event_type = 'FEMALE_ORGASM' AND actor_role = 'GAME_MASTER' AND orgasm_type IS NOT NULL) OR (event_type <> 'FEMALE_ORGASM' AND orgasm_type IS NULL))`, `CHECK (NOT simulation_triggered OR (actor_role = 'GAME_MASTER' AND partner_character_id IS NOT NULL))` | `REVOKE UPDATE, DELETE`; `(group_id, occurred_at_sim DESC)`; `(primary_character_id, occurred_at_sim DESC)`. Seals `GM_SECRET` params, roll outcomes, rationales, and PRNG seeds cryptographically at rest (`ADR-0024`). |
| **`character_registry.simulation_runs`** | L2 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `scope TEXT NOT NULL CHECK (scope IN ('GROUP','PLAYER_STANDALONE'))`, `group_id UUID`, `initiated_by_user_id UUID NOT NULL`, `actor_role TEXT NOT NULL CHECK (actor_role IN ('GAME_MASTER','PLAYER'))`, `male_character_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `female_character_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `simulated_at_sim TIMESTAMPTZ NOT NULL`, `roleplay_event_id UUID REFERENCES character_registry.roleplay_events(id)`, `outcome TEXT NOT NULL CHECK (outcome IN ('NO_CONCEPTION','CONCEIVED','REJECTED_PRECONDITION'))`, `prng_seed_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `service_version TEXT NOT NULL`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `CHECK (male_character_id <> female_character_id)`, `CHECK ((scope = 'GROUP' AND group_id IS NOT NULL AND actor_role = 'GAME_MASTER') OR (scope = 'PLAYER_STANDALONE' AND group_id IS NULL AND actor_role = 'PLAYER' AND roleplay_event_id IS NULL))` | `(male_character_id, simulated_at_sim DESC)`; `(female_character_id, simulated_at_sim DESC)`; `(group_id, simulated_at_sim DESC) WHERE group_id IS NOT NULL`. `REVOKE DELETE`; structural 2-scalar-UUID enforcement of the strict `1 MALE + 1 FEMALE` rule (`#36`). |
| **`character_registry.ejaculation_records`** | L3 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `father_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `simulation_run_id UUID NOT NULL REFERENCES character_registry.simulation_runs(id)`, `trigger_context TEXT NOT NULL CHECK (trigger_context IN ('STANDARD','PLAYER_STANDALONE','ACCIDENTAL_PREMATURE','BROKEN_CONDOM','FORGOTTEN_PILL','TIMED_ENCOUNTER'))`, `occurred_at_sim TIMESTAMPTZ NOT NULL`, `sperm_count INT NOT NULL CHECK (sperm_count >= 0)`, `erection_quality REAL NOT NULL CHECK (erection_quality BETWEEN 0 AND 100)`, `ejaculation_quality REAL NOT NULL CHECK (ejaculation_quality BETWEEN 0 AND 100)`, `quality_factor REAL NOT NULL CHECK (quality_factor BETWEEN 0 AND 1)`, `desire_points_before SMALLINT NOT NULL CHECK (desire_points_before > 0)`, `desire_points_after SMALLINT NOT NULL CHECK (desire_points_after >= 0)`, `sqlite_artifact_uri TEXT NOT NULL UNIQUE`, `artifact_dek_wrapped BYTEA` *(per-event unique 256-bit SQLite DEK wrapped via `hpke.MLKEM1024P384()`; set to `NULL` on TTL expiry for instant crypto-shredding per [ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md))*, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `(father_id, occurred_at_sim DESC)` (short-interval decay lookup); `(simulation_run_id)`. `REVOKE DELETE`; zero redundant `roleplay_event_id` (3NF via `simulation_runs`). |
| **`character_registry.pregnancies`** | L3 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `child_character_id UUID NOT NULL UNIQUE REFERENCES character_registry.characters(id)`, `mother_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `group_id UUID` *(NULL iff `PLAYER_STANDALONE`)*, `simulation_run_id UUID NOT NULL REFERENCES character_registry.simulation_runs(id)`, `gestation_cohort_id UUID` *(shared UUIDv7 linking twins)*, `outcome TEXT NOT NULL CHECK (outcome IN ('ONGOING','LIVE_BIRTH','PRENATAL_LOSS'))`, `loss_stage TEXT CHECK (loss_stage IS NULL OR loss_stage IN ('PRE_IMPLANTATION_LOSS','EARLY_MISCARRIAGE','LATE_MISCARRIAGE','STILLBIRTH'))`, `gestational_age_days SMALLINT NOT NULL DEFAULT 0 CHECK (gestational_age_days >= 0)`, `is_clinically_recognized BOOLEAN NOT NULL DEFAULT false`, `risk_band TEXT NOT NULL CHECK (risk_band IN ('LOW','MODERATE','ELEVATED','HIGH'))`, `primary_cause_category TEXT`, `contributing_factors_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `started_at_sim TIMESTAMPTZ NOT NULL`, `resolved_at_sim TIMESTAMPTZ`, `recovery_end_sim TIMESTAMPTZ NOT NULL`, `is_reappearance_pregnancy BOOLEAN NOT NULL DEFAULT false`, `service_version TEXT NOT NULL`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `CHECK (recovery_end_sim > started_at_sim)`, `CHECK ((outcome = 'PRENATAL_LOSS' AND loss_stage IS NOT NULL AND resolved_at_sim IS NOT NULL) OR (outcome = 'LIVE_BIRTH' AND loss_stage IS NULL AND resolved_at_sim IS NOT NULL) OR (outcome = 'ONGOING' AND loss_stage IS NULL AND resolved_at_sim IS NULL))`, `EXCLUDE USING gist (mother_id WITH =, (COALESCE(gestation_cohort_id, id)) WITH <>, tstzrange(started_at_sim, recovery_end_sim, '[)') WITH &&)` *(requires `btree_gist` — structurally prevents overlapping maternal pregnancies/recovery windows across distinct conception episodes while cleanly allowing twins sharing `gestation_cohort_id`!)* | `(mother_id, started_at_sim, recovery_end_sim)`; `(group_id, outcome) WHERE group_id IS NOT NULL`; `(gestation_cohort_id) WHERE gestation_cohort_id IS NOT NULL`. `REVOKE DELETE`; `BEFORE INSERT` trigger verifies `mother_id = simulation_runs.female_character_id` and `group_id IS NOT DISTINCT FROM simulation_runs.group_id`. |
| **`character_registry.character_attribute_history`** | L4 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `character_id UUID NOT NULL REFERENCES character_registry.characters(id)`, `source_group_id UUID`, `pregnancy_id UUID REFERENCES character_registry.pregnancies(id)`, `effective_at_sim TIMESTAMPTZ NOT NULL`, `attribute_domain TEXT NOT NULL CHECK (attribute_domain IN ('APPEARANCE','ANTHROPOMETRIC','HEALTH','INTERCOURSE','MEDICATION','REPRODUCTION','LIFECYCLE'))` *(female breast-profile attributes map to `APPEARANCE`/`HEALTH`; Desire Points checkpoints map to `INTERCOURSE`)*, `attribute_key TEXT NOT NULL`, `previous_value_enc BYTEA` *(Tier 2 `ppenc1` with `(character_id, id, attribute_key, effective_at_sim)` AAD)*, `new_value_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `change_source TEXT NOT NULL CHECK (change_source IN ('SIM_TICK','SIM_GENERATION','RP_LIFESTYLE','RP_MEDICATION','RP_EVENT','GM_ADJUSTMENT','GESTATION','PRENATAL_LOSS','REAPPEARANCE_GESTATION','REAPPEARANCE_PRENATAL_LOSS','LIFECYCLE'))`, `is_reappearance_pregnancy_write BOOLEAN NOT NULL DEFAULT false`, `service_version TEXT NOT NULL`, `recorded_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `CHECK (NOT is_reappearance_pregnancy_write OR (pregnancy_id IS NOT NULL AND change_source IN ('REAPPEARANCE_GESTATION','REAPPEARANCE_PRENATAL_LOSS')))` | **`REVOKE UPDATE, DELETE`**; `(character_id, attribute_key, effective_at_sim DESC)` (PG 19 B-tree skip scan for point-in-time `GetCharacterStateAtSimTick`); `(character_id, pregnancy_id, effective_at_sim DESC) WHERE pregnancy_id IS NOT NULL`. Range-partitioned by `effective_at_sim` in Phase 5; prior `DECRYPT_ONLY` keys retained in `character_registry.encryption_keys` so immutable rows never need in-place `UPDATE`. |

**Outbox Stream (`SIMULATION_LIFECYCLE`):** `character.history.appended`, `character.life.completed`, `character.weight.updated`, `character.health.updated`, `character.breast.updated`, `character.intercourse.updated`, `character.desire.updated`, `character.medication.updated`, `character.reappearance.activated`, `character.ownership.agreed`, `character.ownership.claimed`, `character.transfer.completed`, `character.transfer.reverted`, `character.transfer.sealed_irreversible`, `sim.character.generated`, `sim.conception.occurred`, `sim.dna.calculated`, `sim.egg_reserve.created`, `sim.menarche.calculated`, `sim.climacterium.reached`, `sim.gamete_surface.matched`, `sim.prenatal_loss.evaluated`, `sim.prenatal_loss.occurred`, `sim.birthdate.calculated`, `sim.character.born`, `sim.deathdate.calculated`, `sim.character.deceased`, `sim.desire.depleted`, `sim.run.completed`, `roleplay.event.triggered`, `roleplay.orgasm.recorded`, `roleplay.check.resolved`, `roleplay.contraception.lapsed`.

---

### 5.5 Bounded Context 5 — Per-Group Simulation Time Engine (`sim_clock.*`)

- **Owning Microservice:** `services/sim-clock/` (`simulation` namespace → `snet-simulation`, Eco Modus **Tier 4A `simulation-control`** — never scaled down while `running_group_clocks_count > 0`)
- **Database Roles & Root KEK:** `sim_clock_migrator` (DDL Jobs) / `sim_clock_app` (DML pods); isolated Root KEK **`SIM_CLOCK_KEK_FILE`** (`sim_clock.encryption_keys`)
- **Governing ADRs:** [ADR-0001](../architecture/ADR-0001-minimum-postgresql-version.md), [ADR-0017](../architecture/ADR-0017-system-setup-and-bootstrap-process.md), [ADR-0018](../architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`docs/Concept.md`](../Concept.md) §4.4
- **Hardening Grants:** `REVOKE UPDATE, DELETE ON sim_clock.clock_state_transitions FROM sim_clock_app; REVOKE DELETE ON sim_clock.encryption_keys FROM sim_clock_app;`

```mermaid
flowchart BT
    subgraph L1["Level 1"]
        CST["clock_state_transitions\n(Append-Only Audit Trail)"]
    end
    subgraph L0["Level 0 (Roots)"]
        GC["group_clocks\n(PK: group_id)"]
        OUT["outbox_events"]
    end

    CST --> GC
```

| Table | Level | Columns, Types & Constraints (≥3NF) | Key Indexes & Immutability / Triggers |
| :--- | :---: | :--- | :--- |
| **`sim_clock.group_clocks`** | L0 | `group_id UUID PRIMARY KEY` *(logical ref → `user_admin.groups`)*, `sim_start_date DATE NOT NULL`, `current_sim_time TIMESTAMPTZ NOT NULL` *(initialized strictly to `sim_start_date` at `00:00:00Z`)*, `clock_state TEXT NOT NULL CHECK (clock_state IN ('STOPPED','RUNNING','ARCHIVED'))`, `sim_seconds_per_real_second DOUBLE PRECISION NOT NULL DEFAULT 365.2425 CHECK (sim_seconds_per_real_second > 0)` *(default: 1 simulated year = 24 real hours)*, `last_real_tick_at TIMESTAMPTZ`, `eco_auto_pause_after_idle_hours INT NOT NULL DEFAULT 0 CHECK (eco_auto_pause_after_idle_hours >= 0)`, `last_member_activity_at TIMESTAMPTZ`, `version BIGINT NOT NULL DEFAULT 1`, `service_version TEXT NOT NULL`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()` | Partial `(clock_state) WHERE clock_state = 'RUNNING'` (instant `running_group_clocks_count` metric for Eco Modus, [ADR-0018](../architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)). |
| **`sim_clock.clock_state_transitions`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `group_id UUID NOT NULL REFERENCES sim_clock.group_clocks(group_id)`, `action TEXT NOT NULL CHECK (action IN ('STARTED','STOPPED','RESUMED','RATE_ADJUSTED','PAUSED_NO_GM','ECO_AUTO_PAUSED','MAINTENANCE_FROZEN','ARCHIVED'))`, `actor_user_id UUID` *(logical ref; NULL for auto-pause)*, `previous_rate DOUBLE PRECISION`, `new_rate DOUBLE PRECISION`, `sim_time_at_transition TIMESTAMPTZ NOT NULL`, `reason_enc BYTEA` *(Tier 2 `ppenc1`)*, `service_version TEXT NOT NULL`, `occurred_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `REVOKE UPDATE, DELETE`; `(group_id, occurred_at DESC)`. |

**Outbox Stream (`SIMULATION_LIFECYCLE`):** `sim.clock.started`, `sim.clock.stopped`, `sim.clock.resumed`, `sim.clock.config.updated`, `sim.clock.activity_changed`, `sim.tick.advanced`.

---

### 5.6 Bounded Context 6 — Scientific Gamification & AD&D Player Progression (`gamification.*`)

- **Owning Microservice:** `services/gamification-service/` (`character-sheet` namespace → `snet-character-sheet`, Eco Modus **Tier 2 `gameplay-sheets`**)
- **Database Roles & Root KEK:** `gamification_migrator` (DDL Jobs) / `gamification_app` (DML pods); isolated Root KEK **`GAMIFICATION_KEK_FILE`** (`gamification.encryption_keys`)
- **Governing ADRs:** [ADR-0019](../architecture/ADR-0019-player-experience-and-add-class-level-system.md), [ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`docs/Concept.md`](../Concept.md) §2.9 & §2.13
- **Hardening Grants:** `REVOKE UPDATE, DELETE ON gamification.xp_ledger FROM gamification_app; REVOKE DELETE ON gamification.player_reward_unlocks, gamification.character_milestones, gamification.genetic_codex_entries, gamification.encryption_keys FROM gamification_app;` — strictly **zero** write grants on `character_registry.*`.

```mermaid
flowchart BT
    subgraph L2["Level 2"]
        XPL["xp_ledger\n(Append-Only; Composite FK\n(user_id, class_code))"]
    end
    subgraph L1["Level 1"]
        PCP["player_class_progress\n(<= 5 tracks per user)"]
        PRU["player_reward_unlocks"]
        XDC["xp_daily_caps"]
        GCP["gm_campaign_presets"]
    end
    subgraph L0["Level 0 (Roots)"]
        PRF["player_class_profiles\n(PK: user_id; View computes rollups)"]
        CM["character_milestones"]
        GCE["genetic_codex_entries"]
        GCH["group_challenges"]
        DAL["dynasty_almanacs"]
        OUT["outbox_events"]
    end

    XPL --> PCP
    PCP & PRU & XDC & GCP --> PRF
```

| Table / View | Level | Columns, Types & Constraints (≥3NF) | Key Indexes & Immutability / Triggers |
| :--- | :---: | :--- | :--- |
| **`gamification.player_class_profiles`** | L0 | `user_id UUID PRIMARY KEY` *(logical ref → active `PLAYER` or `GAME_MASTER` only; `SCIENTIST`/`SYSTEM_ADMIN` strictly barred)*, `primary_class_code TEXT NOT NULL CHECK (primary_class_code IN ('TABLETOP_CHRONICLER','VITALITY_STEWARD','DYNASTY_KEEPER','SAGE_GENETICIST','CAMPAIGN_ARCHITECT'))` *(active `+10%` Prime Focus class; rolling 168h switch cooldown via `primary_class_changed_at`; auto-reverts to highest active Player class if `CAMPAIGN_ARCHITECT` freezes on GM revocation)*, `primary_class_changed_at TIMESTAMPTZ`, `selected_title_code TEXT NOT NULL DEFAULT 'TITLE_NOVICE'`, `selected_sheet_theme TEXT NOT NULL DEFAULT 'THEME_CLASSIC_PARCHMENT'`, `selected_portrait_frame TEXT NOT NULL DEFAULT 'FRAME_NONE'`, `selected_tree_style TEXT NOT NULL DEFAULT 'TREE_CLASSIC'`, `selected_dice_theme TEXT NOT NULL DEFAULT 'DICE_CLASSIC'`, `show_title_in_chat BOOLEAN NOT NULL DEFAULT true`, `dynasty_house_crest_enc BYTEA` *(Tier 2 `ppenc1`)*, `dynasty_house_motto_enc BYTEA` *(Tier 2 `ppenc1`)*, `motto_char_len SMALLINT CHECK (motto_char_len IS NULL OR motto_char_len <= 120)`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()` | Zero mutable rollup columns (`highest_class_level`, `name_level_class_count`, `total_xp` removed for 3NF purity; served via `v_player_class_summary` over `<= 5` rows). |
| **`gamification.player_class_progress`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `user_id UUID NOT NULL REFERENCES gamification.player_class_profiles(user_id)`, `class_code TEXT NOT NULL CHECK (class_code IN ('TABLETOP_CHRONICLER','VITALITY_STEWARD','DYNASTY_KEEPER','SAGE_GENETICIST','CAMPAIGN_ARCHITECT'))`, `current_xp BIGINT NOT NULL DEFAULT 0 CHECK (current_xp >= 0)`, `current_level SMALLINT NOT NULL DEFAULT 1 CHECK (current_level BETWEEN 1 AND 20)`, `is_frozen BOOLEAN NOT NULL DEFAULT false` *(true strictly for `CAMPAIGN_ARCHITECT` when GM role is revoked)*, `name_level_reached_at TIMESTAMPTZ`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `UNIQUE (user_id, class_code)` | `(user_id, class_code)` covers the ≤5 tracks per user; composite target for `xp_ledger` FK. |
| **`gamification.v_player_class_summary`** *(Read-Only View)* | View | `SELECT user_id, MAX(current_level) AS highest_class_level, COUNT(*) FILTER (WHERE current_level >= 9) AS name_level_class_count, COALESCE(SUM(current_xp), 0) AS total_xp FROM gamification.player_class_progress GROUP BY user_id` | Eliminates 3NF derived-aggregate drift with `< 0.05 ms` execution over ≤5 indexed rows per user. |
| **`gamification.xp_ledger`** | L2 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `idempotency_key TEXT NOT NULL UNIQUE`, `user_id UUID NOT NULL`, `class_code TEXT NOT NULL CHECK (class_code IN ('TABLETOP_CHRONICLER','VITALITY_STEWARD','DYNASTY_KEEPER','SAGE_GENETICIST','CAMPAIGN_ARCHITECT'))`, `source_event_type TEXT NOT NULL`, `source_event_id UUID NOT NULL`, `source_group_id UUID`, `source_character_id UUID`, `base_xp INT NOT NULL CHECK (base_xp > 0)`, `prime_focus_bonus_xp INT NOT NULL DEFAULT 0 CHECK (prime_focus_bonus_xp >= 0)`, `total_awarded_xp INT NOT NULL CHECK (total_awarded_xp = base_xp + prime_focus_bonus_xp)`, `level_before SMALLINT NOT NULL CHECK (level_before BETWEEN 1 AND 20)`, `level_after SMALLINT NOT NULL CHECK (level_after BETWEEN level_before AND 20)`, `progression_table_version TEXT NOT NULL`, `service_version TEXT NOT NULL`, `occurred_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `FOREIGN KEY (user_id, class_code) REFERENCES gamification.player_class_progress(user_id, class_code)` | **`REVOKE UPDATE, DELETE`**; `(user_id, occurred_at DESC)`; partial `(user_id, source_character_id, occurred_at DESC) WHERE source_character_id IS NOT NULL` (read-only Character XP Contribution on `/sheets/:id`). |
| **`gamification.player_reward_unlocks`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `user_id UUID NOT NULL REFERENCES gamification.player_class_profiles(user_id)`, `reward_code TEXT NOT NULL`, `reward_category TEXT NOT NULL CHECK (reward_category IN ('TITLE','SHEET_THEME','PORTRAIT_FRAME','TREE_STYLE','DICE_THEME','UTILITY_PERK','CAPACITY_TIER','NAME_LEVEL_LEGACY'))`, `unlocked_by_class_code TEXT NOT NULL CHECK (unlocked_by_class_code IN ('TABLETOP_CHRONICLER','VITALITY_STEWARD','DYNASTY_KEEPER','SAGE_GENETICIST','CAMPAIGN_ARCHITECT'))`, `unlocked_at_level SMALLINT NOT NULL CHECK (unlocked_at_level BETWEEN 1 AND 20)`, `unlocked_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `UNIQUE (user_id, reward_code)` | `REVOKE DELETE`; `(user_id, reward_category)`. |
| **`gamification.xp_daily_caps`** | L1 | `user_id UUID NOT NULL REFERENCES gamification.player_class_profiles(user_id)`, `utc_day DATE NOT NULL`, `cap_bucket TEXT NOT NULL`, `awarded_count INT NOT NULL DEFAULT 0 CHECK (awarded_count >= 0)`, `awarded_xp INT NOT NULL DEFAULT 0 CHECK (awarded_xp >= 0)`, `PRIMARY KEY (user_id, utc_day, cap_bucket)` | Survives pod restarts and Eco Modus `0 ↔ N` scale-to-zero cleanly. |
| **`gamification.gm_campaign_presets`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `owner_gm_user_id UUID NOT NULL REFERENCES gamification.player_class_profiles(user_id)`, `name_enc BYTEA NOT NULL` *(Tier 1 `ppenc1`)*, `name_bidx BYTEA NOT NULL` *(48-byte `HMAC-SHA-384` of canonical lowercase name)*, `bidx_key_version SMALLINT NOT NULL DEFAULT 1`, `description_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `simulation_config_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `UNIQUE (owner_gm_user_id, name_bidx)` | Unlocked at `CAMPAIGN_ARCHITECT` Name Level 9; hard per-GM cap enforced in `BEFORE INSERT` trigger & service (`<= 10` presets per GM). |
| **`gamification.character_milestones`** | L0 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `character_id UUID NOT NULL` *(logical ref → `character_registry.characters`)*, `group_id UUID`, `milestone_code TEXT NOT NULL`, `category TEXT NOT NULL CHECK (category IN ('HEALTH_STEWARDSHIP','LINEAGE_DYNASTY','GENETIC_DISCOVERY','ROLEPLAY_ARC','LONGEVITY'))`, `unlocked_at_sim TIMESTAMPTZ NOT NULL`, `service_version TEXT NOT NULL`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `UNIQUE (character_id, milestone_code)` | `REVOKE DELETE`; `(character_id, unlocked_at_sim DESC)`. |
| **`gamification.genetic_codex_entries`** | L0 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `user_id UUID NOT NULL` *(logical ref → `user_admin.users`)*, `group_id UUID`, `discovery_code TEXT NOT NULL`, `trigger_character_id UUID NOT NULL`, `metadata_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `discovered_at_sim TIMESTAMPTZ NOT NULL`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `UNIQUE (user_id, discovery_code)` | `REVOKE DELETE`; `(discovery_code)` (powers aggregate `/portal/codex` unlock percentages). |
| **`gamification.group_challenges`** | L0 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `group_id UUID NOT NULL` *(logical ref → `user_admin.groups`)*, `challenge_code TEXT NOT NULL`, `target_config_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `progress_state_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `status TEXT NOT NULL CHECK (status IN ('ACTIVE','COMPLETED','EXPIRED'))`, `created_at_sim TIMESTAMPTZ NOT NULL`, `completed_at_sim TIMESTAMPTZ`, `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `UNIQUE (group_id, challenge_code)` | `(group_id, status)`. |
| **`gamification.dynasty_almanacs`** | L0 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `group_id UUID NOT NULL UNIQUE` *(logical ref → archived `user_admin.groups`)*, `community_visibility BOOLEAN NOT NULL DEFAULT false` *(strict opt-in per `GROUP.simulation_config`)*, `title_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `almanac_payload_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`; character-only non-PII summary; external non-Group relatives strictly redacted to `(uuid, name, date_of_birth)`)*, `service_version TEXT NOT NULL`, `published_at TIMESTAMPTZ NOT NULL DEFAULT now()` | Partial `(published_at DESC) WHERE community_visibility = true` (powers authenticated `/portal/almanacs`). |

**Outbox Stream (`SIMULATION_LIFECYCLE`):** `gamification.xp.awarded`, `gamification.level.up`, `gamification.reward.unlocked`, `gamification.codex.discovered`, `gamification.almanac.published`.

---

### 5.7 Bounded Context 7 — De-Identified Biology Statistics CQRS Read Models (`stats.*`)

- **Owning Microservices:** `services/stats-ingestor/` *(sole fact/idempotency writer)*; `services/stats-aggregator/` *(sole writer for `computed_snapshots` & `export_audits`)*; 5 domain calculators (`stats-demographics`, `stats-genetics`, `stats-reproduction`, `stats-obstetrics`, `stats-physiology`) *(strictly read-only)* (`statistics` namespace → `snet-statistics`, Eco Modus **Tier 1 `statistics`**)
- **Database Roles & Root KEK:** `stats_migrator` (DDL Jobs) / `stats_ingestor_app`, `stats_aggregator_app`, `stats_reader_app` (table-scoped DML/read-only pods; **strictly ZERO privileges on any non-`stats.*` schema**); isolated Root KEK **`STATS_KEK_FILE`** (`stats.encryption_keys`) + ≥384-bit **`STATS_HMAC_PEPPER_FILE`**
- **Governing ADRs:** [ADR-0015](../architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [ADR-0017](../architecture/ADR-0017-system-setup-and-bootstrap-process.md), [ADR-0018](../architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [ADR-0020](../architecture/ADR-0020-character-desire-points-and-biological-recovery.md), [ADR-0021](../architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md), [ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)
- **Hardening Grants:** `REVOKE UPDATE, DELETE ON stats.export_audits FROM stats_aggregator_app; REVOKE DELETE ON stats.bootstrap_metadata, stats.encryption_keys FROM stats_ingestor_app;` *(All fact rows in `cohort_subjects`, `physiology_observations`, `reproduction_events`, and `pregnancy_outcomes` are strictly internal CQRS projections on Layer 1 CMK-encrypted disks—never exposed raw on any API or export; `stats-aggregator` enforces mandatory `k >= 10` primary/complementary suppression and binned/quantile reporting on every query and export.)*

```mermaid
flowchart BT
    subgraph L1["Level 1"]
        PO["physiology_observations\n(FK: subject_hash)"]
    end
    subgraph L0["Level 0 (Independent Analytical Dimensions, Facts & Ledgers)"]
        CS["cohort_subjects\n(PK: HMAC-SHA-384 subject_hash — Zero PII)"]
        RE["reproduction_events\n(Banded De-Identified Fact — No Subject Key)"]
        PR["pregnancy_outcomes\n(Banded De-Identified Fact — No Subject Key)"]
        IE["ingested_events (Idempotency)"]
        SN["computed_snapshots (k >= 10, AEAD)"]
        EA["export_audits (Append-Only)"]
        BM["bootstrap_metadata (singleton id=1)"]
        OUT["outbox_events"]
    end

    PO --> CS
```

| Table | Level | Columns, Types & Constraints (CQRS / Analytical Model) | Key Indexes & Privacy / Disclosure Controls |
| :--- | :---: | :--- | :--- |
| **`stats.bootstrap_metadata`** | L0 | `id SMALLINT PRIMARY KEY CHECK (id = 1)`, `hmac_pepper_key_version TEXT NOT NULL`, `min_cohort_k INT NOT NULL CHECK (min_cohort_k >= 10)`, `service_version TEXT NOT NULL`, `bootstrapped_at TIMESTAMPTZ NOT NULL DEFAULT now()` | `REVOKE DELETE`; verified during Stage 6 `stats-ingestor bootstrap` ([ADR-0017](../architecture/ADR-0017-system-setup-and-bootstrap-process.md)). |
| **`stats.ingested_events`** | L0 | `event_id UUID PRIMARY KEY`, `event_subject TEXT NOT NULL`, `source_service_version TEXT NOT NULL`, `ingested_at TIMESTAMPTZ NOT NULL DEFAULT now()` | Guarantees idempotent at-least-once NATS JetStream ingestion across Eco Modus wake-ups. |
| **`stats.cohort_subjects`** | L0 | `subject_hash BYTEA PRIMARY KEY` *(keyed non-reversible 48-byte `HMAC-SHA-384` using `STATS_HMAC_PEPPER_FILE` — zero raw `character_uuid`, zero PII)*, `gender TEXT NOT NULL CHECK (gender IN ('FEMALE','MALE'))`, `creation_source TEXT NOT NULL`, `generation_depth SMALLINT NOT NULL CHECK (generation_depth >= 0)`, `blood_type TEXT NOT NULL CHECK (blood_type IN ('A+','A-','B+','B-','AB+','AB-','O+','O-'))`, `birth_era_year INT`, `death_era_year INT`, `lifespan_days INT CHECK (lifespan_days IS NULL OR lifespan_days >= 0)`, `natural_cause_category TEXT`, `is_prenatal_loss BOOLEAN NOT NULL DEFAULT false`, `menarche_age_days INT`, `climacterium_age_days INT`, `is_twin BOOLEAN NOT NULL DEFAULT false`, `parity_live_births SMALLINT NOT NULL DEFAULT 0 CHECK (parity_live_births >= 0)`, `prenatal_care_tier TEXT`, `source_versions JSONB NOT NULL DEFAULT '{}'` | `(birth_era_year, gender)`, `(blood_type, generation_depth)`, `(natural_cause_category) WHERE natural_cause_category IS NOT NULL`. Feeds `stats-demographics` (Kaplan-Meier, breast-cancer competing risk `ADR-0021`) & `stats-genetics` (HWE). |
| **`stats.physiology_observations`** | L1 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `subject_hash BYTEA NOT NULL REFERENCES stats.cohort_subjects(subject_hash)`, `observation_era_year INT NOT NULL`, `age_band TEXT NOT NULL`, `gender TEXT NOT NULL CHECK (gender IN ('FEMALE','MALE'))`, `is_pregnant BOOLEAN NOT NULL DEFAULT false`, `height_cm REAL`, `weight_kg REAL`, `bmi REAL`, `body_fat_pct REAL`, `lean_body_mass_kg REAL`, `bmr_kcal REAL`, `heart_health TEXT`, `waking_heart_rate_bpm REAL`, `muscle_condition TEXT`, `bp_systolic SMALLINT`, `bp_diastolic SMALLINT`, `vo2_max REAL`, `metabolic_health TEXT`, `immune_health TEXT`, `sleep_quality TEXT`, `stress_level TEXT`, `fertility_score REAL`, `desire_points_max SMALLINT`, `breast_volume_ml REAL`, `breast_size_band TEXT`, `breast_firmness_index SMALLINT`, `source_service_version TEXT NOT NULL` | `(gender, age_band, observation_era_year)`; `(subject_hash, observation_era_year)`. Deliberate OLAP denormalization (`bmi`, `gender`) documented in [§3.2](#32-pragmatic-anti-over-normalization--deliberate-denormalizations); range-partitioned in Phase 5. |
| **`stats.reproduction_events`** | L0 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `event_era_year INT NOT NULL`, `simulation_scope TEXT NOT NULL`, `simulation_mode TEXT NOT NULL`, `maternal_age_band TEXT NOT NULL`, `paternal_age_band TEXT NOT NULL`, `maternal_fertility_band TEXT NOT NULL`, `paternal_fertility_band TEXT NOT NULL`, `contraception_state TEXT NOT NULL`, `roleplay_modifier_class TEXT NOT NULL`, `orgasm_type TEXT`, `ejaculation_quality_factor REAL`, `desire_points_max_female SMALLINT`, `desire_points_max_male SMALLINT`, `desire_recovery_minutes_male INT`, `partner_visual_affinity_band TEXT`, `surface_fit_non_fastest_win BOOLEAN`, `conceived BOOLEAN NOT NULL`, `source_service_version TEXT NOT NULL` | `(event_era_year, simulation_scope, conceived)`; `(orgasm_type, conceived) WHERE orgasm_type IS NOT NULL`. Intentionally omits `subject_hash` to block longitudinal re-identification; range-partitioned in Phase 5. |
| **`stats.pregnancy_outcomes`** | L0 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `conception_era_year INT NOT NULL`, `simulation_mode TEXT NOT NULL`, `is_reappearance_pregnancy BOOLEAN NOT NULL`, `maternal_age_band TEXT NOT NULL`, `paternal_age_band TEXT NOT NULL`, `maternal_blood_type TEXT NOT NULL`, `rh_sensitized_prior BOOLEAN NOT NULL`, `rh_sensitized_post BOOLEAN NOT NULL`, `prenatal_care_tier TEXT NOT NULL`, `gestation_days SMALLINT NOT NULL CHECK (gestation_days >= 0)`, `is_multiple_gestation BOOLEAN NOT NULL DEFAULT false`, `outcome TEXT NOT NULL CHECK (outcome IN ('LIVE_BIRTH','PRE_IMPLANTATION_LOSS','EARLY_MISCARRIAGE','LATE_MISCARRIAGE','STILLBIRTH'))`, `primary_cause_category TEXT`, `recovery_days SMALLINT`, `peak_gestational_breast_delta_ml REAL`, `peak_breast_ache_score SMALLINT`, `source_service_version TEXT NOT NULL` | `(conception_era_year, prenatal_care_tier, outcome)`; `(maternal_age_band, outcome)`. Intentionally omits `subject_hash` for statistical disclosure control. |
| **`stats.computed_snapshots`** | L0 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `dataset_key TEXT NOT NULL CHECK (dataset_key IN ('overview','demographics','genetics','reproduction','obstetrics','physiology'))`, `filter_fingerprint TEXT NOT NULL` *(`SHA-384` hex)*, `k_threshold INT NOT NULL CHECK (k_threshold >= 10)`, `sample_size_n INT NOT NULL CHECK (sample_size_n >= 0)`, `payload_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `content_sha384 TEXT NOT NULL`, `refreshed_at TIMESTAMPTZ NOT NULL`, `expires_at TIMESTAMPTZ NOT NULL`, `service_version TEXT NOT NULL`, `UNIQUE (dataset_key, filter_fingerprint)` | `(expires_at)`. Enforces `k_threshold >= 10` at DB level (`ADR-0015`) and AEAD-authenticates cached snapshots at rest (`ADR-0024`). |
| **`stats.export_audits`** | L0 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `occurred_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `scientist_user_id UUID NOT NULL` *(logical ref → `user_admin.users`)*, `dataset_key TEXT NOT NULL`, `filter_fingerprint TEXT NOT NULL` *(`SHA-384` hex)*, `filter_details_enc BYTEA` *(Tier 2 `ppenc1`)*, `export_format TEXT NOT NULL CHECK (export_format IN ('CSV','JSON'))`, `k_threshold INT NOT NULL CHECK (k_threshold >= 10)`, `suppressed_cell_count INT NOT NULL CHECK (suppressed_cell_count >= 0)`, `correlation_id UUID NOT NULL`, `service_version TEXT NOT NULL` | **`REVOKE UPDATE, DELETE`**; `(scientist_user_id, occurred_at DESC)`. Aggregate exports only—never row-level microdata. |

**Outbox Stream (`STATISTICS_EVENTS`):** `stats.snapshot.refreshed`, `stats.export.completed`.

---

### 5.8 Bounded Context 8 — Private Technical System Administration (`sysadmin.*`)

- **Owning Microservice:** `services/sysadmin-service/` (`sysadmin` namespace → strictly private `snet-sysadmin`, zero public Azure Front Door exposure, [ADR-0016](../architecture/ADR-0016-technical-system-administration.md))
- **Database Roles & Root KEK:** `sysadmin_migrator` (DDL Jobs) / `sysadmin_app` (DML pods; **strictly ZERO privileges on any gameplay, chat, website, statistics, or PII schema**); isolated Root KEK **`SYSADMIN_KEK_FILE`** (`sysadmin.encryption_keys`)
- **Governing ADRs:** [ADR-0016](../architecture/ADR-0016-technical-system-administration.md), [ADR-0017](../architecture/ADR-0017-system-setup-and-bootstrap-process.md), [ADR-0018](../architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)
- **Hardening Grants:** `REVOKE DELETE ON sysadmin.action_executions, sysadmin.encryption_keys FROM sysadmin_app;` + `BEFORE UPDATE` trigger sealing terminal execution states.

```mermaid
flowchart BT
    subgraph L1["Level 1"]
        AL["action_locks\n(PK: lock_key; FK: execution_id)"]
    end
    subgraph L0["Level 0 (Roots)"]
        AE["action_executions\n(Sealed on Terminal State)"]
        OUT["outbox_events"]
    end

    AL --> AE
```

| Table | Level | Columns, Types & Constraints (≥3NF) | Key Indexes & Immutability / Triggers |
| :--- | :---: | :--- | :--- |
| **`sysadmin.action_executions`** | L0 | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `action_id TEXT NOT NULL`, `risk_tier TEXT NOT NULL CHECK (risk_tier IN ('READ_ONLY','OPERATIONAL_MUTATION','HIGH_IMPACT_PROTECTED'))`, `executor_backend TEXT NOT NULL CHECK (executor_backend IN ('GO_AZURE_SDK','K8S_CLIENT_GO','INTERNAL_GRPC','SANDBOXED_AZ_CLI_JOB'))`, `target_namespace TEXT`, `target_resource TEXT NOT NULL`, `parameters_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `rationale_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `requested_by_admin_id UUID NOT NULL` *(logical ref → `user_admin.users`)*, `approved_by_admin_id UUID` *(logical ref; optional dual approval)*, `mfa_step_up_verified_at TIMESTAMPTZ`, `azure_correlation_id UUID NOT NULL` *(stamps `x-ms-client-request-id`)*, `status TEXT NOT NULL CHECK (status IN ('QUEUED','AWAITING_APPROVAL','RUNNING','SUCCEEDED','FAILED','CANCELLED','TIMED_OUT'))`, `result_summary_enc BYTEA NOT NULL` *(Tier 2 `ppenc1`)*, `error_code TEXT`, `service_version TEXT NOT NULL`, `started_at TIMESTAMPTZ`, `finished_at TIMESTAMPTZ`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `CHECK (approved_by_admin_id IS NULL OR approved_by_admin_id <> requested_by_admin_id)`, `CHECK (risk_tier <> 'HIGH_IMPACT_PROTECTED' OR (mfa_step_up_verified_at IS NOT NULL AND mfa_step_up_verified_at >= created_at - INTERVAL '300 seconds'))` | `REVOKE DELETE`; **`BEFORE UPDATE` trigger** rejects any mutation once `OLD.status IN ('SUCCEEDED','FAILED','CANCELLED','TIMED_OUT')`; `(created_at DESC)`, `(action_id, status)`, `(azure_correlation_id)`. Protects operational parameters, rationales, and results with `SYSADMIN_KEK_FILE` AEAD (`ADR-0024`). |
| **`sysadmin.action_locks`** | L1 | `lock_key TEXT PRIMARY KEY`, `execution_id UUID NOT NULL REFERENCES sysadmin.action_executions(id)`, `acquired_by_admin_id UUID NOT NULL`, `acquired_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `expires_at TIMESTAMPTZ NOT NULL` | `(expires_at)`. Distributed single-flight concurrency lock preventing overlapping destructive/mutating operations (e.g., concurrent PITR clone or key rotation). |

**Outbox Stream (`SYSADMIN_EVENTS`):** `sysadmin.action.requested`, `sysadmin.action.completed`, `sysadmin.action.failed`, `sysadmin.maintenance.toggled`.

---

## 6. Local & Artifact SQLite Data Models (Simulation & Reference Context)

All SQLite databases in PrincessPink use pure-Go **`modernc.org/sqlite`** (preserving `CGO_ENABLED=0` static Linux-only binaries per [ADR-0011](../architecture/ADR-0011-go-as-sole-programming-language.md) and [ADR-0023](../architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)), build artifact paths strictly from validated lowercase RFC 9562 UUIDv7s via `libs/uuid` ([ADR-0007](../architecture/ADR-0007-shared-uuid-utilities.md)), and enforce **pure-Go Encryption at Rest (`libs/crypto/sqlitevfs` page-level AES-256-GCM VFS + `ppenc-stream1` chunked Blob AEAD) AND Column-Level AEAD (`ppenc1`)** per [ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md). Every SQLite schema is normalized to **≥3NF** and **100% acyclic**.

### 6.1 Per-Female Egg-Reserve SQLite (`egg_reserve_<character_uuid>.sqlite.enc`)

- **Owning Services:** Created once at birth or parentless female generation by **`sim-egg-reserve`**; queried/updated on ovulation and conception by **`sim-egg-selection`** under per-`character_uuid` Azure Blob lease locking.
- **Encryption at Rest & Eco Modus Lifecycle ([ADR-0018](../architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)):**
  - Protected by a **unique per-female 256-bit `artifact_dek`** wrapped via `hpke.MLKEM1024P384() + HKDF-SHA-384 + AES-256-GCM` in `character_registry.character_egg_reserves.artifact_dek_wrapped`.
  - **On Azure Blob Storage (`egg-reserves`):** Stored as an authenticated chunked AEAD stream (`ppenc-stream1`, 64 KiB chunks) on top of Azure Blob Storage CMK Double Encryption (`secureTransferRequired = true`, Soft Delete, Cool/Archive tiering, **strictly ZERO auto-delete lifecycle** so `REPLAY_IMMUTABLE` females can always hydrate unfertilized oocytes).
  - **On Local Disk / PVC:** Hydrated exclusively through pure-Go **`libs/crypto/sqlitevfs`** (`modernc.org/sqlite/vfs.Register`, `PRAGMA reserve_bytes = 28`, AES-256-GCM per-page + WAL encryption—zero plaintext SQLite pages on disk). On pod `SIGTERM`, services finish in-flight transactions, run `PRAGMA wal_checkpoint(TRUNCATE);`, close handles with error checks, stream-seal (`ppenc-stream1`) back to Blob, and release leases.

| SQLite Table | Columns, Types & Constraints (3NF, Acyclic) | Indexes & Encryption Notes |
| :--- | :--- | :--- |
| **`egg_reserve_meta`** | `character_uuid TEXT PRIMARY KEY`, `group_id TEXT`, `born_at_sim TEXT NOT NULL`, `prng_seed_enc BLOB NOT NULL` *(Tier 2 `ppenc1`)*, `initial_egg_count INTEGER NOT NULL CHECK (initial_egg_count >= 0)`, `remaining_egg_count INTEGER NOT NULL CHECK (remaining_egg_count >= 0 AND remaining_egg_count <= initial_egg_count)`, `encryption_key_version INTEGER NOT NULL DEFAULT 1`, `service_version TEXT NOT NULL`, `created_at TEXT NOT NULL` | Singleton metadata row (`1` row per SQLite file). |
| **`egg_cells`** | `cell_id INTEGER PRIMARY KEY`, `haploid_dna_enc BLOB NOT NULL` *(Tier 2 `ppenc1` AEAD over 22 autosomes + `X`, `(character_uuid, cell_id)` AAD)*, `surface_profile_enc BLOB NOT NULL` *(Tier 2 `ppenc1` AEAD over zona pellucida & oolemma receptor signature)*, `quality_score REAL NOT NULL CHECK (quality_score BETWEEN 0.0 AND 1.0)`, `atresia_risk REAL NOT NULL CHECK (atresia_risk BETWEEN 0.0 AND 1.0)`, `status TEXT NOT NULL CHECK (status IN ('DORMANT','SELECTED','VIABLE','FERTILIZED','EXPIRED','ATRESIA'))`, `selected_cycle_id TEXT`, `ovulated_at_sim TEXT` | `CREATE INDEX idx_egg_cells_status ON egg_cells(status, quality_score DESC);` Atomic `UPDATE egg_cells SET status = 'FERTILIZED' WHERE cell_id = ? AND status IN ('VIABLE','EXPIRED')` guarantees an oocyte is never fertilized twice across reappearances. |

### 6.2 Per-Ejaculation Sperm-Cohort SQLite (`ejaculation_<event_uuid>.sqlite.enc`)

- **Owning Services:** Built in a single batched transaction on RAM-backed `tmpfs` (`emptyDir: { medium: Memory }`, swap disabled) or `libs/crypto/sqlitevfs` by **`sim-ejaculation`**, sealed with a **unique per-event 256-bit `artifact_dek`** (wrapped via `hpke.MLKEM1024P384()` in `character_registry.ejaculation_records.artifact_dek_wrapped`) into an authenticated chunked AEAD stream (`ppenc-stream1`), uploaded to private Azure Blob Storage container `ejaculation-cohorts` (CMK Double Encryption + configurable post-evaluation TTL with **instant crypto-shredding** on DEK purge), and read by **`sim-sperm-race`**, **`sim-gamete-surface`**, and **`sim-conception`**.

| SQLite Table | Columns, Types & Constraints (3NF, Acyclic) | Indexes & Encryption Notes |
| :--- | :--- | :--- |
| **`ejaculation_meta`** | `ejaculation_id TEXT PRIMARY KEY`, `father_uuid TEXT NOT NULL`, `simulation_run_id TEXT NOT NULL`, `group_id TEXT`, `trigger_context TEXT NOT NULL`, `sim_tick TEXT NOT NULL`, `prng_seed_enc BLOB NOT NULL` *(Tier 2 `ppenc1`)*, `cell_count INTEGER NOT NULL CHECK (cell_count >= 0)`, `erection_quality REAL NOT NULL`, `ejaculation_quality REAL NOT NULL`, `quality_factor REAL NOT NULL`, `desire_points_before INTEGER NOT NULL CHECK (desire_points_before > 0)`, `desire_points_after INTEGER NOT NULL CHECK (desire_points_after >= 0)`, `recent_ejaculation_count INTEGER NOT NULL CHECK (recent_ejaculation_count >= 0)`, `encryption_key_version INTEGER NOT NULL DEFAULT 1`, `service_version TEXT NOT NULL`, `created_at TEXT NOT NULL` | Singleton metadata row matching `character_registry.ejaculation_records`. |
| **`sperm_cells`** | `cell_id INTEGER PRIMARY KEY`, `sex_chromosome TEXT NOT NULL CHECK (sex_chromosome IN ('X','Y'))`, `haploid_dna_enc BLOB NOT NULL` *(Tier 2 `ppenc1` AEAD over 22 autosomes + `X`/`Y`, `(ejaculation_id, cell_id)` AAD)*, `surface_profile_enc BLOB NOT NULL` *(Tier 2 `ppenc1` AEAD over acrosome & membrane ligands)*, `motility_score REAL NOT NULL CHECK (motility_score BETWEEN 0.0 AND 1.0)`, `morphology_score REAL NOT NULL CHECK (morphology_score BETWEEN 0.0 AND 1.0)`, `viability_score REAL NOT NULL CHECK (viability_score BETWEEN 0.0 AND 1.0)`, `status TEXT NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE','ARRIVED','REJECTED_SURFACE','FERTILIZED','NON_VIABLE'))` | `CREATE INDEX idx_sperm_cells_motility ON sperm_cells(motility_score DESC, viability_score DESC);` Enables fast arrival-order ranking for `sim-sperm-race` → `sim-gamete-surface` while keeping gamete DNA & ligands encrypted at column + file level. |

### 6.3 Versioned Read-Only Scientific Reference SQLite Datasets

All scientific parameters, biological curves, modifier odds ratios, and AD&D progression tables reside in immutable, **SHA-384 & FIPS 204 `ML-DSA-65`-signed** `.sqlite` artifacts (zero PII; Layer 1 CMK-encrypted on OS/ACR disks with optional `ppenc-stream1` confidentiality bundle for custom operator calibrations) opened strictly with **`?mode=ro&immutable=1`** (allowing unlimited horizontal `Deployment` scaling with zero lock contention and zero hardcoded magic numbers; cryptographically verified at pod startup and Stage 4 of [`docs/SETUP.md`](../SETUP.md)).

Every reference `.sqlite` file includes the identical root metadata table:

```sql
-- Common metadata table embedded in every read-only reference SQLite artifact (Level 0)
dataset_metadata (
    dataset_key        TEXT PRIMARY KEY,
    semantic_version   TEXT NOT NULL,
    schema_version     TEXT NOT NULL,
    content_sha384     TEXT NOT NULL,   -- Quantum-resistant SHA-384 digest (CNSA 2.0)
    signature_mldsa65  BLOB NOT NULL,   -- FIPS 204 ML-DSA-65 signature (Go 1.27 crypto/mldsa)
    signing_key_id     TEXT NOT NULL,   -- Trusted build-time signing key identifier
    scientific_sources TEXT NOT NULL,
    built_at           TEXT NOT NULL
)
```

#### Canonical Reference Dataset Schemas & Catalog

| Reference Artifact (`.sqlite`) | Consuming Service(s) | Normalized 3NF Reference Tables (All Acyclic) |
| :--- | :--- | :--- |
| **`desire_reference_curves.sqlite`** ([ADR-0020](../architecture/ADR-0020-character-desire-points-and-biological-recovery.md)) | **`character-registry`** *(single authoritative lazy evaluator; `attr-desire-points` & `sim-roleplay` invoke `EvaluateDesireState` over mTLS gRPC)*, `sim-ejaculation`, `sim-lifecycle` | `base_dp_curves (gender, age_band_start_yr PK, base_dp_max, circadian_amp)`, `base_recovery_curves (gender, age_band_start_yr PK, dp_per_sim_hour, base_refractory_min)`, `encounter_dp_costs (gender, encounter_outcome_code PK, dp_cost, post_orgasm_pause_min)`, `biological_recovery_modifiers (factor_domain, condition_code, gender PK, dp_max_multiplier, recovery_rate_multiplier, fog_visible)`, `desire_bounds_config (config_key PK, numeric_value)` *(stores `dp_min_adult=6`, `dp_max_cap=60`, `min_multiplier=0.05`, `max_multiplier=3.00` — zero hardcoded constants)*. |
| **`mammary_reference_curves.sqlite`** ([ADR-0021](../architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md)) | `character-registry` *(authoritative pair-affinity & comfort evaluator)*, `attr-breast-size`, `sim-lifecycle`, `sim-gestation`, `sim-health`, `sim-mortality`, `sim-character-generator`, `sim-roleplay` | `mammary_volume_curves (age_stage, bmi_band PK, base_volume_ml, adiposity_slope, involution_factor)`, `mammary_size_band_thresholds (chest_frame_band, size_band PK, min_volume_ml, max_volume_ml)`, `mammary_firmness_curves (age_band_start_yr, parity_band PK, base_firmness, weight_swing_penalty)`, `gestational_mammogenesis_curves (gestation_phase PK, volume_delta_pct_min, volume_delta_pct_max, ache_score_base, comfort_factor_min)`, `male_visual_preference_priors (preferred_band PK, population_weight, default_tolerance)`, `male_age_visual_reactivity_curves (male_age_band_start_yr PK, reactivity_multiplier, bond_buffer_weight)`, `breast_cancer_hazard_curves (age_band_start_yr, care_tier PK, annual_hazard_rate)`, `breast_cancer_hazard_ratios (risk_factor_code, stratum_code PK, hazard_ratio)`. |
| **`gamification_progression_curves.sqlite`** ([ADR-0019](../architecture/ADR-0019-player-experience-and-add-class-level-system.md)) | `gamification-service` | `class_catalog (class_code PK, display_name, gm_only, linear_step_after_9)`, `class_level_thresholds (class_code FK → class_catalog, level PK [1..20], required_xp, level_title)`, `xp_award_catalog (event_type_code, class_code FK → class_catalog PK, base_xp, fog_deferred, diminishing_factor)`, `daily_xp_cap_rules (cap_bucket PK, max_daily_count, max_daily_xp)`, `reward_unlock_catalog (reward_code PK, class_code FK → class_catalog, unlock_level, reward_category, capacity_ceiling)`. *(Strict 2-level tree rooted at `class_catalog`.)* |
| **`genetics_reference.sqlite`** | `sim-dna`, `sim-character-generator`, `sim-egg-reserve`, `sim-gamete-surface` | `gene_loci (locus_code PK, chromosome_num, inheritance_mode)`, `population_allele_frequencies (preset_code, locus_code FK, allele_code PK, frequency)`, `receptor_ligand_compatibility (egg_receptor_class, sperm_ligand_class PK, binding_affinity)`, `founder_demographic_priors (preset_code, gender, age_band PK, weight)`. |
| **`reproduction_cycle_curves.sqlite`** | `sim-menarche`, `sim-menstruation`, `sim-egg-selection`, `sim-ejaculation`, `sim-sperm-race`, `sim-conception` | `menarche_age_distributions`, `ovarian_atresia_curves`, `cycle_hormone_curves`, `male_fertility_age_curves`, `short_interval_decay_curves`, `sperm_transport_attrition_curves`, `contraception_efficacy_curves`. |
| **`obstetrics_prenatal_curves.sqlite`** | `sim-birth-date`, `sim-gestation`, `sim-prenatal-loss` | `gestational_duration_curves`, `prenatal_loss_baseline_hazards (loss_stage, maternal_age_band PK)`, `prenatal_loss_odds_ratios (factor_code, stratum_code, care_tier PK, odds_ratio)`, `rhd_sensitization_probabilities (care_tier, loss_stage PK)`. |
| **`health_mortality_curves.sqlite`** | `sim-health`, `sim-mortality`, `sim-lifecycle` | `anthropometric_growth_lms (gender, age_months PK, l_param, m_param, s_param)`, `waking_hr_reference_curves (gender, age_band, heart_health PK)`, `actuarial_life_tables (gender, age_year, care_tier PK, qx_annual)`, `health_mortality_hazard_ratios (indicator_code, tier_code PK, hazard_ratio)`. |
| **`roleplay_modifier_curves.sqlite`** | `sim-roleplay` | `rp_event_curves (event_type, variant_code PK, modifier_value, cooldown_sim_hours)`, `orgasm_physiology_curves (orgasm_type, timing_offset_band PK, transport_multiplier, conception_synergy, stress_relief)`, `add_check_dc_tables (check_code, difficulty_tier PK, base_dc)`. |

### 6.4 Optional Writable Ephemeral Simulation SQLite (`StatefulSet`)

Where any simulation microservice temporarily stores intermediate calculation caches in a local writable SQLite file:
- Must deploy as a single-writer Kubernetes `StatefulSet` backed by a **CMK-encrypted Azure Managed Disk PVC** (`Encryption at Host` + Disk Encryption Set) AND open exclusively through **`libs/crypto/sqlitevfs`** (`PRAGMA reserve_bytes = 28; PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;` — encrypting every SQLite page and WAL frame on disk in pure Go `CGO_ENABLED=0` per [ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)).
- Any cached character/genome/PRNG payloads inside the local SQLite table must also apply column-level `*_enc BLOB` (`ppenc1`).
- Must execute `PRAGMA wal_checkpoint(TRUNCATE);` cleanly on `SIGTERM`.
- **Rebuildability Rule:** Canonical biological outcomes (Character UUIDs, encrypted DNA, `date_of_birth`, `date_of_death`, `menstruation_cycles`, `pregnancies`, encrypted `character_attribute_history`) **must always** be persisted durably in PostgreSQL 19+ (`character_registry.*`) via PQ-mTLS gRPC / NATS JetStream so local ephemeral SQLite state can be discarded and reconstructed cleanly at any time.

---

## 7. Cross-Cutting Data Governance, Encryption at Rest, Partitioning & Migration Order

### 7.1 PostgreSQL 19+ Baseline & Connection Hygiene ([ADR-0001](../architecture/ADR-0001-minimum-postgresql-version.md), [ADR-0018](../architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md))

- **Mandatory Pre-Flight Assertions:** `current_setting('server_version_num')::int >= 190000`, native `uuidv7()` functional without extensions, `ssl = on` (`sslmode=verify-full` with TLS 1.3 in cloud), `data_checksums = on`, `io_method <> 'io_uring'` on Azure Database for PostgreSQL Flexible Server, and **zero usage of removed PG 18 `io_workers`** (use PostgreSQL 19 auto-scaling `io_min_workers` / `io_max_workers` with `io_method = worker`).
- **Required Standard Extension:** `btree_gist` enabled solely for the `character_registry.pregnancies` temporal exclusion constraint (`EXCLUDE USING gist`).
- **PostgreSQL 19 Native Operations:** Leverage lock-free **`REPACK (CONCURRENTLY)`** after online column re-encryption rotations and on append-heavy bloat, **`ON CONFLICT DO SELECT`** for atomic get-or-create upserts, and optional **SQL/PGQ** alongside bounded `WITH RECURSIVE ... CYCLE` lineage queries.
- **Eco Modus Pool Sizing:** Every stateful service configures low `pgxpool` `MinConns` (e.g., `0–1`) backed by PostgreSQL PgBouncer so simultaneous Eco Modus `0 → N` tier wake-ups never exhaust server connection limits.

### 7.2 Immutability, Encryption at Rest & Data-Safety Summary Matrix

| Schema | Isolated KEK (`*_FILE`) & DEK Ring | Append-Only (`REVOKE UPDATE, DELETE`) | Delete-Protected + Seal Trigger (`REVOKE DELETE`) | Column-/Field-Level Encryption & Privacy / Safety Guard ([ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)) |
| :--- | :--- | :--- | :--- | :--- |
| **`user_admin`** | `USER_ADMIN_KEK_FILE` + `user_admin.encryption_keys` | `audit_logs` | `system_state` (bootstrap seal), `user_bans`, `encryption_keys` | Layer 1 CMK Disk + Tier 1 `email_enc`/`email_bidx` (`HMAC-SHA-384`), Tier 2 `display_name_enc`/`password_hash_enc`/`encrypted_secret`/`ip_prefix_enc`/`reason_enc`/`name_enc`/`audit_logs.*_enc`/`outbox_events.payload_enc`, Tier 3 `_ppenc` JSONB, `SHA-384` token hashes, `ML-DSA-65` JWTs; zero PII in JWTs or logs. |
| **`website`** | `WEBSITE_KEK_FILE` + `website.encryption_keys` | `page_revisions` (once `status = 'PUBLISHED'`) | `pages` (`is_system_page`), `page_publications` (`is_system_page`), `encryption_keys` | Layer 1 CMK Disk + Tier 2 `content_markdown_enc`/`rendered_html_enc`/`change_summary_enc`/`service_result_snapshots.payload_enc`, Tier 3 `_ppenc` JSONB, `content_sha384`; `GENERATED ALWAYS` `access_scope` locks `PUBLIC` strictly to `landing`, `imprint`, `privacy`. |
| **`chat`** | `CHAT_KEK_FILE` + `chat.encryption_keys` | `moderation_logs` | `encryption_keys` | Layer 1 CMK Disk + Tier 2 per-channel HKDF-SHA-384 `messages.body_enc`, `channels.custom_name_enc`, `moderation_logs.reason_enc`; zero-violence/zero-nudity filter; global `user_blocks`. |
| **`character_registry`** | `CHARACTER_REGISTRY_KEK_FILE` + `SQLITE_GAMETES_KEK_FILE` + `character_registry.encryption_keys` | `character_attribute_history`, `character_parents`, `character_genomes`, `character_generation_records`, `lifecycle_events`, `weight_adjustments`, `health_adjustments`, `roleplay_events` | `characters`, `character_egg_reserves`, `character_transfers`, `simulation_runs`, `ejaculation_records`, `pregnancies`, `menstruation_cycles`, `encryption_keys` | Layer 1 CMK Disk + Tier 2 `name_enc`, `diploid_dna_enc`, `genetic_risk_markers_enc`, `breast_cancer_genetic_risk_enc`, `visual_preferences_enc`, `prng_seed_enc`, `event_params_enc`/`roll_outcome_enc`, `character_attribute_history.{previous,new}_value_enc`, ML-KEM-1024-wrapped `artifact_dek_wrapped`; 3-field `RedactedLineageNode`; `PRE_PUBERTAL` safety locks; `portrait-renderer` breast isolation. |
| **`sim_clock`** | `SIM_CLOCK_KEK_FILE` + `sim_clock.encryption_keys` | `clock_state_transitions` | `encryption_keys` | Layer 1 CMK Disk + Tier 2 `reason_enc` & `outbox_events.payload_enc`; active `RUNNING` clock count guards Eco Modus scale-down. |
| **`gamification`** | `GAMIFICATION_KEK_FILE` + `gamification.encryption_keys` | `xp_ledger` | `player_reward_unlocks`, `character_milestones`, `genetic_codex_entries`, `encryption_keys` | Layer 1 CMK Disk + Tier 1 `gm_campaign_presets.name_enc`/`name_bidx`, Tier 2 `dynasty_house_crest_enc`/`motto_enc`/`almanac_payload_enc`/`metadata_enc`; strictly Player-level; zero biological writes; `SCIENTIST` & `SYSTEM_ADMIN` excluded. |
| **`stats`** | `STATS_KEK_FILE` + `STATS_HMAC_PEPPER_FILE` + `stats.encryption_keys` | `export_audits` | `bootstrap_metadata`, `encryption_keys` | Layer 1 CMK Disk + keyed 48-byte `HMAC-SHA-384` `subject_hash` + Tier 2 `computed_snapshots.payload_enc` & `export_audits.filter_details_enc`; `k_threshold >= 10` DB `CHECK`; zero PII & zero grants outside `stats.*`. |
| **`sysadmin`** | `SYSADMIN_KEK_FILE` + `sysadmin.encryption_keys` | — | `action_executions` (terminal-state trigger), `encryption_keys` | Layer 1 CMK Disk + Tier 2 `parameters_enc`/`rationale_enc`/`result_summary_enc`; strictly private `snet-sysadmin`; zero grants on gameplay/chat/PII schemas; fresh MFA step-up `CHECK`. |
| **SQLite (4 Patterns)** | `SQLITE_GAMETES_KEK_FILE` + per-artifact 256-bit DEKs (ML-KEM-1024 HPKE wrapped) | Read-only scientific reference DBs (`?mode=ro&immutable=1`) | `egg-reserves` Blob (zero auto-delete) | Pure-Go `libs/crypto/sqlitevfs` page+WAL AES-256-GCM + `ppenc-stream1` chunked Blob AEAD + Azure Blob CMK Double Encryption + Tier 2 `haploid_dna_enc`/`surface_profile_enc`/`prng_seed_enc` + `ML-DSA-65`/`SHA-384` signed reference datasets; instant crypto-shredding for expired ejaculation cohorts. |

### 7.3 Phase 5 Range Partitioning Strategy

High-growth append-only tables are designed from Day 1 with partition-friendly time columns and time-ordered `uuidv7()` keys so Phase 5 can migrate them cleanly onto declarative PostgreSQL 19 monthly/yearly range partitioning (paired with lock-free `REPACK (CONCURRENTLY)` for online maintenance). Because PostgreSQL partitioned tables require the partition key inside every `PRIMARY KEY` / `UNIQUE` constraint and restrict cross-table foreign keys targeting non-partitioned-key subsets, the Phase 5 partitioning migration promotes each partitioned table's PK to a composite `(id, <partition_key>)` key and converts `chat.channel_read_markers.last_read_message_id` / `chat.moderation_logs.message_id` to indexed logical references (keeping application read/write queries stable by always carrying the time/era predicate):

- `user_admin.audit_logs` → partitioned by `occurred_at` (`PK: (id, occurred_at)`)
- `character_registry.character_attribute_history` → partitioned by `effective_at_sim` or `recorded_at` (`PK: (id, effective_at_sim)`)
- `chat.messages` → partitioned by `sent_at` (`PK: (id, sent_at)`)
- `stats.physiology_observations` & `stats.reproduction_events` → partitioned by `observation_era_year` / `event_era_year` (`PK: (id, <era_year>)`)

### 7.4 Phased Migration Implementation Order (Aligned with [`docs/ROADMAP.md`](../ROADMAP.md))

Each stateful service runs its own `<service> migrate` and `<service> bootstrap` Kubernetes Job strictly inside its own private namespace/subnet ([ADR-0017](../architecture/ADR-0017-system-setup-and-bootstrap-process.md)), initializing its `<schema>.encryption_keys` DEK ring from its isolated Root KEK before inserting any application rows ([ADR-0024](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)):

1. **Phase 1 — Platform Foundation:** `libs/crypto` (`P1-20` / `#131`, Done), `libs/config`/`grpcutil`/`telemetry` PQ Hybrid TLS 1.3 & PG 19+ hardening (`P1-21` / `#132`, Done), and local PG 19+ / AES-256 NATS `compose.yaml` (`P1-09` / `#109`, Done), followed by `user_admin.*` (`user-admin migrate` + sealed `user-admin bootstrap` on PostgreSQL 19+ in Wave 1C).
2. **Phase 2 — Core Web, Chat & Character Sheets MVP:** `website.*` (`website-service migrate/bootstrap`), `chat.*` (`chat-world-registry` / `chat-service migrate/bootstrap`), `character_registry.*` (`character-registry migrate`)—all with full column-/field-level encryption from day one.
3. **Phase 3 — Reproduction Simulation Engine:** `sim_clock.*` (`sim-clock migrate`), Stage 4 `ML-DSA-65`-signed read-only reference SQLite manifests, encrypted `egg-reserves` & `ejaculation-cohorts` Blob containers (`ppenc-stream1` + `sqlitevfs`), optional `SYSTEM_SEED` bootstrap.
4. **Phase 4 — Gamification & Biology Statistics:** `gamification.*` (`gamification-service migrate` + `ML-DSA-65`-signed `gamification_progression_curves.sqlite`), `stats.*` (`stats-ingestor migrate/bootstrap` with 48-byte `HMAC-SHA-384`).
5. **Phase 5 — Production Hardening & Private SysAdmin:** `sysadmin.*` (`sysadmin-service migrate` in `snet-sysadmin`), Azure Managed HSM CMK Double Encryption & Confidential VM enforcement, declarative range partitioning + `REPACK (CONCURRENTLY)` key-rotation runbooks, and automated PITR/Eco Modus verification.
