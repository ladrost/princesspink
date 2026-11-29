# PrincessPink — Project Roadmap

- **Current Stage:** Phase 0 — Concept & Architecture *(transitioning to Phase 1 — Platform Foundation)*
- **Last Updated:** 2026-11-29
- **Repository & Issue Tracker:** [`ladrost/princesspink`](https://github.com/ladrost/princesspink/issues)
- **Authoritative References:** [`docs/Concept.md`](Concept.md), [`docs/architecture/`](architecture/), [`README.md`](../README.md), [`AGENTS.md`](../AGENTS.md), [`CONTRIBUTING.md`](../CONTRIBUTING.md)

---

## Table of Contents

- [1. Overview & Guiding Principles](#1-overview--guiding-principles)
- [2. Roadmap at a Glance](#2-roadmap-at-a-glance)
- [3. Phase 0 → Phase 1 Transition Criteria](#3-phase-0--phase-1-transition-criteria)
  - [3.1 Completed Phase 0 Foundations](#31-completed-phase-0-foundations)
  - [3.2 Mandatory Exit Gates Before Entering Phase 1](#32-mandatory-exit-gates-before-entering-phase-1)
- [4. GitHub Issues Triage (Phase 0 Blockers vs. Later Phases)](#4-github-issues-triage-phase-0-blockers-vs-later-phases)
  - [4.1 Issues That MUST Be Solved Before Ending Phase 0](#41-issues-that-must-be-solved-before-ending-phase-0)
  - [4.2 Issues That MUST Be Moved / Assigned to Another Phase](#42-issues-that-must-be-moved--assigned-to-another-phase)
  - [4.3 Recommended Execution Order to Close Phase 0](#43-recommended-execution-order-to-close-phase-0)
- [5. Phased Implementation Plan (Phases 0–5)](#5-phased-implementation-plan-phases-05)
  - [Phase 0 — Concept & Architecture](#phase-0--concept--architecture)
  - [Phase 1 — Platform Foundation](#phase-1--platform-foundation)
  - [Phase 2 — Character Sheet, Chat, Static Website & Frontend MVP](#phase-2--character-sheet-chat-static-website--frontend-mvp)
  - [Phase 3 — Core Reproduction Simulation Pipeline & GM Role-Play Events](#phase-3--core-reproduction-simulation-pipeline--gm-role-play-events)
  - [Phase 4 — Full Lifecycle, Gamification & Population Features](#phase-4--full-lifecycle-gamification--population-features)
  - [Phase 5 — Production Hardening on Azure AKS](#phase-5--production-hardening-on-azure-aks)
- [6. Cross-Phase Governance & Definition of Done](#6-cross-phase-governance--definition-of-done)

---

## 1. Overview & Guiding Principles

**PrincessPink** is an open-source, scientific, population-level simulation of human reproduction and generational lineage presented through a pen-and-paper RPG interface, engineered exclusively in **Go 1.27+** ([ADR-0011](architecture/ADR-0011-go-as-sole-programming-language.md)) as a multi-module workspace of shared libraries (`libs/`) and independently versioned microservices (`services/`) targeting **Microsoft Azure Kubernetes Service (AKS)**.

This roadmap provides the authoritative, high-level progression from architectural design (**Phase 0**) to production deployment (**Phase 5**), aligned with [`docs/Concept.md` §9](Concept.md#9-phased-implementation-roadmap) and the six GitHub Milestones (`Phase0` through `Phase5`). Every phase is governed by four non-negotiable cross-cutting invariants:

1. **Zero-Violence, Zero-Nudity Content & Safety Policy:** No combat, weapons, gore, explicit prose, or nudity; character visuals are strictly deterministic comic-style face portraits (head and shoulders) with zero arbitrary image uploads ([`docs/Concept.md` §1.3](Concept.md#13-non-negotiable-content--safety-principles)).
2. **Contract-First & Independently Versioned Microservices:** Internal RPCs and NATS events are defined in `libs/proto` with `buf` backward-compatibility checks ([ADR-0005](architecture/ADR-0005-shared-grpc-protobuf-contracts.md)), and every microservice maintains its own Semantic Version (`services/<name>/VERSION`, scoped tags `<name>/v<VERSION>`).
3. **Zero-Trust Private Networking & End-to-End Encryption:** All backend services and PostgreSQL 18+ reside in private / non-public per-namespace VNet subnets (`1:1` namespace-to-subnet isolation) with mandatory **TLS 1.3 / mTLS** on every external and cloud-internal hop ([ADR-0012](architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)).
4. **Compulsory Go & Open-Source Quality & Documentation:** Every module enforces `gofmt -s`, `go vet`, `golangci-lint` v2 (`.golangci.yml`), JetBrains Qodana (`qodana.yaml`), `govulncheck`, race-enabled unit/example tests, deterministic fixed-seed simulation tests, and compulsory Go/Protobuf/SQL/README documentation ([ADR-0014](architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)).

---

## 2. Roadmap at a Glance

```mermaid
flowchart LR
    P0["Phase 0\nConcept & Architecture\n(In Progress)"] --> G0{{"Phase 0 Exit Gate\nADRs, Domain Models,\nAPI Contracts & #54"}}
    G0 --> P1["Phase 1\nPlatform Foundation\n(libs/*, CI/CD, user-admin)"]
    P1 --> P2["Phase 2\nCharacter Sheet, Chat,\nStatic Website & Frontend MVP"]
    P2 --> P3["Phase 3\nCore Reproduction Pipeline\n& GM Role-Play Events"]
    P3 --> P4["Phase 4\nFull Lifecycle, Gamification\n& Population Features"]
    P4 --> P5["Phase 5\nProduction Hardening\non Azure AKS"]
```

| Phase | GitHub Milestone | Status | Primary Focus | Key Outputs |
| :--- | :--- | :--- | :--- | :--- |
| **Phase 0** | `Phase0 - Concept and Architecture` | **In Progress** | Domain model, ADRs, C4/API/data specs, governance & Phase 1 planning | `docs/Concept.md`, `ADR-0001`–`ADR-0015+`, `docs/ROADMAP.md`, `docs/domain/data-models.md`, `docs/api/`, C4 diagrams, `docs/DEVELOPER_GUIDE.md`, Phase 1 backlog |
| **Phase 1** | `Phase1 - Platform Foundation` | Planned | Shared Go platform libraries, CI/CD pipelines & identity/group service | `libs/logging`, `libs/telemetry`, `libs/proto`, `libs/config`, `libs/uuid`, `.github/workflows/` (incl. Qodana), `services/user-admin` (PostgreSQL 18+) |
| **Phase 2** | `Phase2 - Character Sheet, Chat, Static Website & Frontend MVP` | Planned | Web frontends, built-in static website, real-time chat & character sheets | `frontend-gateway`, `frontend-website`, `website-service`, `frontend-sheets`, `frontend-gm`, `frontend-chat`, `portrait-renderer`, `chat-*`, `character-registry`, `sheet-aggregator`, core `attr-*` |
| **Phase 3** | `Phase3 - Core Reproduction Simulation Pipeline & GM Role-Play Events` | Planned | Deterministic simulation clock, founders, gametes, fertilization & GM RP events | `sim-clock`, `sim-character-generator`, `sim-roleplay`, `sim-egg-reserve`, `sim-egg-selection`, `sim-menarche`, `sim-menstruation`, `sim-ejaculation`, `sim-sperm-race`, `sim-gamete-surface`, `sim-conception`, `sim-dna` + fixed-seed cohort tests |
| **Phase 4** | `Phase4 - Full Lifecycle, Gamification & Population Features` | Planned | Gestation, prenatal loss, health, aging, mortality, gamification & handbooks | `sim-prenatal-loss`, `sim-birth-date`, `sim-gestation`, `sim-health`, `sim-mortality`, `sim-lifecycle`, `gamification-service`, `attr-milestones`, `attr-partner-bond`, family trees, Player & GM Handbooks |
| **Phase 5** | `Phase5 - Production Hardening on Azure AKS` | Planned | Private AKS cluster, IaC, Helm/GitOps, technical sysadmin portal & runbooks | Terraform/Bicep IaC, 1:1 private subnets/NSGs/`NetworkPolicy`, Azure PostgreSQL 18+, Private Endpoints, mTLS, HPA, dashboards, technical System Admin UI, SysAdmin Guide & `docs/runbooks/` |

---

## 3. Phase 0 → Phase 1 Transition Criteria

Phase 0 is strictly the **Concept & Architectural Foundation** phase (no application Go modules committed under `libs/` or `services/` yet). Because Phase 1 immediately writes shared platform libraries, `.proto` contracts, PostgreSQL 18+ schemas, and `user-admin` RBAC rules, exiting Phase 0 prematurely risks costly contract churn and schema rewrites.

### 3.1 Completed Phase 0 Foundations

As of **2026-11-29**, the following Phase 0 baseline artifacts are complete and committed (26 closed Phase 0 issues):

- [x] **Technical Concept & Domain Baseline:** [`docs/Concept.md`](Concept.md) covering biological lifecycles, genetics, Mendelian blood types, anthropometrics/body composition, health & intercourse values, prenatal loss, parentless founder generation, immutable attribute history, GM role-play elements, scientific gamification, chat, and built-in static website architecture.
- [x] **Core ADRs Accepted (`ADR-0001`–`ADR-0014`):** PostgreSQL 18+, World Chat servers, `libs/logging`, `libs/telemetry`, `libs/proto`, `libs/config`, `libs/uuid`, multi-module `Makefile`, GitHub Actions CI/CD, `user-admin`, Go 1.27+ sole language, private per-namespace subnets & end-to-end cloud encryption, built-in Static Website Service, and compulsory Go/Open-Source source code documentation.
- [x] **Workspace, Quality & Governance Scaffolding:** Root [`go.work`](../go.work) (`go 1.27`, `toolchain go1.27.4`), [`Makefile`](../Makefile), [`.golangci.yml`](../.golangci.yml), [`qodana.yaml`](../qodana.yaml), [`AGENTS.md`](../AGENTS.md), [`CONTRIBUTING.md`](../CONTRIBUTING.md), [`SECURITY.md`](../SECURITY.md), [`CODE_OF_CONDUCT.md`](../CODE_OF_CONDUCT.md), BSD-3-Clause [`LICENSE`](../LICENSE), and `.github/` issue/PR templates.
- [x] **Project Roadmap (`#48`):** This document (`docs/ROADMAP.md`).
- [x] **Pregnancy During Resimulation Reconciliation (`#65`):** Scoped pregnancy-driven maternal history reconciliation (`CHARACTER_ATTRIBUTE_HISTORY` `pregnancy_id` precedence, allow-list, menstrual-cycle supersession, persistent `rh_sensitized` carry-over, archive-completion guarantee, and `sheet-aggregator` window cache invalidation) codified across [`docs/Concept.md`](Concept.md), [`AGENTS.md`](../AGENTS.md), [`README.md`](../README.md), [`CONTRIBUTING.md`](../CONTRIBUTING.md), [`SECURITY.md`](../SECURITY.md), and [`ADR-0001`](architecture/ADR-0001-minimum-postgresql-version.md)/[`ADR-0005`](architecture/ADR-0005-shared-grpc-protobuf-contracts.md)/[`ADR-0010`](architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md).
- [x] **Simulation Initiation, Group-Timeline Isolation & Two-Character Pair Rules (`#36`):** Codified `SIMULATION_RUN`, `GROUP_CHARACTER_PARTICIPATION.exit_sim_date`, GM-only simulation starts inside Groups, off-group mutual-owner `PLAYER_STANDALONE` simulations strictly outside all `[entry_sim_date, exit_sim_date]` Group membership timelines of both characters, simultaneous alive-and-fertile eligibility, and structural 2-character (`1 MALE + 1 FEMALE`, never >2) enforcement across [`docs/Concept.md`](Concept.md#210-simulation-initiation-group-timeline-isolation--two-character-pair-rules), [`AGENTS.md`](../AGENTS.md), [`README.md`](../README.md), [`CONTRIBUTING.md`](../CONTRIBUTING.md), [`SECURITY.md`](../SECURITY.md), and [`ADR-0001`](architecture/ADR-0001-minimum-postgresql-version.md)/[`ADR-0005`](architecture/ADR-0005-shared-grpc-protobuf-contracts.md)/[`ADR-0010`](architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md).

### 3.2 Mandatory Exit Gates Before Entering Phase 1

**Phase 0 is complete—and Phase 1 implementation may formally begin—only once all six exit gates below are satisfied and verified:**

1. **Gate 1 — Domain Invariants & Game Mechanics Complete and Conflict-Free**
   - Every open Phase 0 domain and game-mechanic design issue is resolved and reconciled in [`docs/Concept.md`](Concept.md), [`README.md`](../README.md), and [`AGENTS.md`](../AGENTS.md) with **zero contradictions**:
     - *(Done)* Pregnancy-driven attribute mutations during resimulation reconciled with `REPLAY_IMMUTABLE` history semantics ([`#65`](https://github.com/ladrost/princesspink/issues/65)).
     - *(Done)* Simulation initiation authorization (GM-only in-group; Player standalone start strictly when owning both characters, neither currently in a Group, and simulation date/time outside all Group membership timelines of both characters), simultaneous alive-and-fertile eligibility, and strict 2-character (`1 MALE + 1 FEMALE`, never >2) rules codified ([`#36`](https://github.com/ladrost/princesspink/issues/36)).
     - Player-to-Player character transfer workflow (request/gift, dual acceptance, GM reversal scoped to active Group lifespan, irreversible outside Group or after Group end) specified ([`#31`](https://github.com/ladrost/princesspink/issues/31)).
     - Lineage / family tree visibility and cross-owner redaction rules (`uuid`, `name`, `date_of_birth` only for non-owned characters) codified ([`#28`](https://github.com/ladrost/princesspink/issues/28)).
     - Experience/level system evaluated (Player vs. Character) and designed without violating biological realism ([`#67`](https://github.com/ladrost/princesspink/issues/67)).
     - AD&D-style character Desire Points and scientifically grounded gender/age/condition recovery curves designed ([`#68`](https://github.com/ladrost/princesspink/issues/68)).
2. **Gate 2 — Architecture Decisions (ADRs) & C4 Blueprint Approved**
   - All existing ADRs ([`ADR-0001`](architecture/ADR-0001-minimum-postgresql-version.md)–[`ADR-0014`](architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)) remain `Accepted` and updated for any RBAC/domain revisions from Gate 1 (especially [`ADR-0010`](architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md)).
   - A new ADR (`ADR-0015`) is accepted for **Technical System Administration** ([`#13`](https://github.com/ladrost/princesspink/issues/13)), resolving delegated SysAdmin Azure credentials/RBAC, pure-Go Azure SDK vs. Azure CLI compliance with [`ADR-0011`](architecture/ADR-0011-go-as-sole-programming-language.md), strict private-only admin network access ([`ADR-0012`](architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)), predefined operational actions, and auditability.
   - [`docs/architecture/system-context.md`](architecture/) and [`docs/architecture/c4-model.md`](architecture/) ([`#49`](https://github.com/ladrost/princesspink/issues/49)) are written and reviewed, documenting C4 Context/Container/Component boundaries, external dependencies, AKS infrastructure strategy, and local `Makefile`/Docker Compose orchestration.
3. **Gate 3 — Normalized Domain Data Models & Bounded Contexts Reviewed**
   - `docs/domain/data-models.md` ([`#51`](https://github.com/ladrost/princesspink/issues/51)) is written and reviewed:
     - All relational schemas normalized to at least **3NF** (with justified, documented denormalization only where read performance requires it).
     - **Zero cyclic table dependencies** (every foreign-key graph resolves cleanly into a DAG/tree).
     - Explicit bounded-context ownership per microservice (`user_admin.*`, `character_registry.*`, `website.*`, `chat.*`, `sim_clock.*`, `gamification.*`, and local SQLite schemas) preventing cross-schema coupling.
4. **Gate 4 — API Contracts Documented & Reviewed (Contract-First Readiness)**
   - [`docs/api/README.md`](api/) ([`#50`](https://github.com/ladrost/princesspink/issues/50)) is written and reviewed, defining OpenAPI and Protobuf contract conventions, versioning, and `buf` `STANDARD` + `COMMENTS` governance ([`ADR-0005`](architecture/ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0014`](architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)).
   - Initial Phase 1 contract specifications (`princesspink.common.v1`, `princesspink.useradmin.v1`, and edge Auth/Group OpenAPI specs) are drafted and peer-reviewed prior to writing Phase 1 Go implementations.
5. **Gate 5 — Developer Playbook & Phase 1 Backlog Ready**
   - Go **Developer Guide** ([`#39`](https://github.com/ladrost/princesspink/issues/39), e.g., `docs/DEVELOPER_GUIDE.md`) is completed and aligned with [`CONTRIBUTING.md`](../CONTRIBUTING.md), [`AGENTS.md`](../AGENTS.md), [`ADR-0008`](architecture/ADR-0008-multi-module-makefile-build-automation.md), [`ADR-0011`](architecture/ADR-0011-go-as-sole-programming-language.md), and [`ADR-0014`](architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md).
   - Concrete, granular implementation issues for **Phase 1 — Platform Foundation** (`libs/*`, `.github/workflows/` CI/CD including Qodana, `user-admin`, local PostgreSQL 18+/NATS Compose stack) are created under GitHub Milestone `Phase1 - Platform Foundation` ([`#18`](https://github.com/ladrost/princesspink/issues/18)).
6. **Gate 6 — Final Phase 0 Architecture, Security, Biology & Game-Mechanics Audit Signed Off**
   - [`#54` (Checks before ending Phase0)](https://github.com/ladrost/princesspink/issues/54) is executed **last** and closed with explicit sign-off across all three audit dimensions:
     1. **Tech & Architecture Security Check** (zero-trust private subnets, end-to-end TLS 1.3/mTLS, Argon2id/MFA/RBAC, separation of duties, SysAdmin Azure auth, zero PII leakage, content safety).
     2. **Biological & Scientific Accuracy Check** (genetics/ABO-RhD, gamete surface fit, hormonal cycles, prenatal loss, waking HR/health curves, desire-point physiology, resimulation pregnancy consistency).
     3. **Game Mechanics Completeness Check** (6 AD&D attributes, d20 checks, discovery fog-of-war, GM role-play triggers, level system, desire points, character transfers, lineage & family trees, gamification non-distortion).

---

## 4. GitHub Issues Triage (Phase 0 Blockers vs. Later Phases)

Snapshot audited on **2026-11-29** from [`https://github.com/ladrost/princesspink/issues`](https://github.com/ladrost/princesspink/issues): **20 open issues** total (**17** currently assigned to Milestone `Phase0 - Concept and Architecture`, **3** with no milestone).

> **How Phase 0 Issues Work in PrincessPink:** Consistent with all 26 closed Phase 0 issues (such as `#9`–`#12`, `#29`, `#30`, `#53`, `#55`, `#56`), Phase 0 closes **design, domain specification, and ADR documentation** issues so contracts and schemas freeze cleanly. The resulting **code implementation** work is tracked as concrete tasks in Phases 1–5.

### 4.1 Issues That MUST Be Solved Before Ending Phase 0

**14 open issues** belong in Phase 0 (**`#48`**, **`#65`**, and **`#36`** are resolved in this branch, leaving **11 remaining blockers** before Phase 0 can close):

| Issue | Title | Current Milestone | Required Phase 0 Deliverable | Downstream Implementation Phase | Why It Must Be Solved Before Ending Phase 0 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **[#48](https://github.com/ladrost/princesspink/issues/48)** | Write a `ROADMAP.md` | `Phase0` | Author `docs/ROADMAP.md` with Phase 0→1 exit gates and issue triage *(addressed here)*. | Ongoing governance | Establishes official Phase 0 exit criteria and milestone boundaries for Phases 1–5. |
| **[#65](https://github.com/ladrost/princesspink/issues/65)** | Pregnancy during resimulation | `Phase0` | Revise `docs/Concept.md` (§2.1–§2.3, §2.6, §2.8, §2.9, §4.1–§4.4, §5, §7–§10), `AGENTS.md`, `README.md`, `CONTRIBUTING.md`, `SECURITY.md` & ADRs to define scoped pregnancy-driven maternal history writes during reappearance *(addressed in repo)*. | Phase 2 (`character-registry`, `sheet-aggregator`) & Phase 4 (`sim-gestation`, `sim-health`, `sim-menstruation`, `sim-lifecycle`) | **Critical architectural conflict (now resolved):** Previously `Concept.md` forbade *all* maternal attribute mutations in `REPLAY_IMMUTABLE` mode, contradicting `#65`. Reconciled before `#51` (data models), `#50` (API contracts), and Phase 1 `user-admin` mutation-authorization rules freeze. |
| **[#36](https://github.com/ladrost/princesspink/issues/36)** | Simulation rules and requirements | `Phase0` | Codified in `docs/Concept.md` (§2.1, §2.2, §2.9, new §2.10, §3.4, §4.1–§4.4, §5, §7–§10), `AGENTS.md`, `README.md`, `CONTRIBUTING.md`, `SECURITY.md` & `ADR-0001`/`ADR-0005`/`ADR-0010`: GM-only simulation start inside Groups; off-group `PLAYER_STANDALONE` start strictly when owning both characters, neither currently in any Group, and simulation date/time outside all `[entry_sim_date, exit_sim_date]` Group timelines of both characters; simultaneous alive & fertile check; mandatory 2-character (`1 MALE + 1 FEMALE`, never >2) pair rule *(addressed in repo)*. | Phase 1 (`user-admin` RBAC), Phase 2 (`character-registry`, `frontend-*`) & Phase 3 (`sim-*`) | Introduces `SIMULATION_RUN`, `GROUP_CHARACTER_PARTICIPATION.exit_sim_date`, off-group Player authorization, and strict 2-character scalar contracts needed before Phase 1 `user-admin` and `#51`/`#50` freeze *(now resolved)*. |
| **[#31](https://github.com/ladrost/princesspink/issues/31)** | Character transfer | `Phase0` | Specify Player-to-Player transfer request/gift, dual acceptance, Group-scoped GM reversal (before Group ends), and irreversibility rules in `docs/Concept.md` & `ADR-0010`. | Phase 2 (`character-registry`, `frontend-sheets`, `frontend-gm`) | Adds a new ownership-transition entity (`CHARACTER_TRANSFER`), audit trail rules, and GM reversal RBAC needed before freezing `#51` (`data-models.md`) and `ADR-0010` (`user-admin`). |
| **[#28](https://github.com/ladrost/princesspink/issues/28)** | Lineage; Family tree | `Phase0` | Document lineage/family tree visibility & privacy rules in `docs/Concept.md`: owned characters clickable/navigable; non-owned characters strictly redacted to `(uuid, name, date_of_birth)`. | Phase 2 (sheet lineage view) & Phase 4 (full family tree & chronicle) | Establishes a cross-owner privacy and API-projection invariant that impacts `character-registry`, `gamification-service`, `user-admin` authorization, and `character/v1` contracts (`#50`). |
| **[#13](https://github.com/ladrost/princesspink/issues/13)** | Add a system administration | `Phase0` | Write `ADR-0015` + update `docs/Concept.md` & `ADR-0010` for private technical System Administration (predefined ops actions, delegated SysAdmin Azure credentials, pure-Go Azure SDK vs. Azure CLI per `ADR-0011`, private network boundary per `ADR-0012`). | Phase 1–2 (`user-admin` MFA/Entra hooks) & Phase 5 (private technical admin UI/backend on AKS) | `ADR-0013` only covers `SYSTEM_ADMIN` for the Static Website Service. Technical Azure administration raises major security, `ADR-0011` (Go-only vs. `az` CLI), `ADR-0012` (private subnet/ingress), and RBAC questions that must be decided architecturally in Phase 0. |
| **[#67](https://github.com/ladrost/princesspink/issues/67)** | Design a level system | `Phase0` | Evaluate Player vs. Character XP/level progression, record decision and non-distorting AD&D-inspired reward rules in `docs/Concept.md`. | Phase 4 (`gamification-service`; or Phase 2 if surfaced on MVP sheets) | Deciding *Player vs. Character* scope directly determines whether level data belongs in `user_admin.*`/`gamification.*` or `character_registry.*`, unblocking `#51` (data models), `#14` (character sheet template), and `#54` (game-mechanics completeness). |
| **[#68](https://github.com/ladrost/princesspink/issues/68)** | Design desire points for characters | `Phase0` | Design AD&D-style character Desire Points (`0` = satisfied / declines intercourse), character-sheet display contract, and science-based recovery by gender, age, and biological/psychological factors in `docs/Concept.md`. | Phase 2 (`character-registry`, `attr-desire-points`, `frontend-sheets`) & Phase 3 (`sim-lifecycle`, `sim-roleplay`, `sim-ejaculation`) | Directly affects character domain entities (`CHARACTER_INTERCOURSE_PROFILE`), `CHARACTER_ATTRIBUTE_HISTORY`, the character sheet layout (`#14`), and `#54` (biology & game-mechanics checks). |
| **[#51](https://github.com/ladrost/princesspink/issues/51)** | Write a `data-models.md` for `docs/domain` | `Phase0` | Create `docs/domain/data-models.md`: ≥3NF schemas, acyclic table dependency trees/DAGs, and clear bounded contexts per microservice. | Guides Phases 1–4 migrations (`user_admin.*` first in Phase 1) | Required before Phase 1 writes its first PostgreSQL 18+ schema migrations (`user_admin.*`) and prevents cross-service coupling across the monorepo. |
| **[#50](https://github.com/ladrost/princesspink/issues/50)** | Write a `README.md` for `docs/api` | `Phase0` | Create `docs/api/README.md` and initial contract-first OpenAPI / Protobuf (`common/v1`, `useradmin/v1`) contract specifications & governance guide. | Guides Phase 1 (`libs/proto`) through Phase 4 | Explicitly required for contract-first development in Phase 1 and directly fulfills the API contract review transition criterion. |
| **[#49](https://github.com/ladrost/princesspink/issues/49)** | Write a `system-context.md` and `c4-model.md` | `Phase0` | Create `docs/architecture/system-context.md` and `docs/architecture/c4-model.md` (C4 Levels 1–4 overview, microservice boundaries, AKS infrastructure strategy, and local `Makefile`/Docker Compose orchestration). | Updated incrementally in Phases 1–5 | Completes the architectural blueprint and defines how local dev environments will be orchestrated via `Makefile` before Phase 1 services are built. |
| **[#39](https://github.com/ladrost/princesspink/issues/39)** | Write a Developer Guide | `Phase0` | Create `docs/DEVELOPER_GUIDE.md` aligned with Go 1.27+ community best practices, `go.work`, `libs/*`, `Makefile`, `golangci-lint`/`qodana`, `buf`, testing pyramid, and `ADR-0014` (complementing `CONTRIBUTING.md` & `AGENTS.md`). | Maintained across Phases 1–5 | Establishes a unified Go engineering guide before Phase 1 contributors and AI agents write the first shared libraries and microservices. |
| **[#18](https://github.com/ladrost/princesspink/issues/18)** | Write Tasks for Phase1 "Platform Foundation" | `Phase0` | Populate GitHub Milestone `Phase1 - Platform Foundation` with concrete, ordered issues for `libs/*` (note rename `pkg/` → `libs/`), GitHub Actions CI/CD, Qodana CI job, local dev stack, and `user-admin` (`PLAYER`/`GAME_MASTER`/`SYSTEM_ADMIN`). | Executed in Phase 1 | Milestone `Phase1` currently has **0 issues**; Phase 1 cannot start cleanly without an executable, well-scoped task backlog. |
| **[#54](https://github.com/ladrost/princesspink/issues/54)** | Checks before ending Phase0 | `Phase0` | Execute final cross-cutting audit: (1) tech & architecture security check, (2) biological accuracy review, (3) game-mechanics completeness check. | Final sign-off gate | Final Phase 0 exit checklist; must run **last** after all 11 remaining issues above are merged. |

### 4.2 Issues That MUST Be Moved / Assigned to Another Phase

**6 open issues** should **not** block Phase 0 exit and should be moved/assigned to later milestones:

| Issue | Title | Current Milestone | Recommended Target Phase | Current Repository Status | Rationale for Moving Out of Phase 0 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **[#17](https://github.com/ladrost/princesspink/issues/17)** | Include Qodana as additional Linter | `Phase0` | **Move to Phase 1** (`Phase1 - Platform Foundation`) | **Partially complete in Phase 0:** Root `qodana.yaml`, `make qodana` in `Makefile`, and docs in `AGENTS.md` / `CONTRIBUTING.md` / `ADR-0008` / `ADR-0009` / `ADR-0014` are already committed. | Everything feasible in Phase 0 is already done. The remaining task—wiring `JetBrains/qodana-action` into `.github/workflows/ci.yml` and verifying a clean scan against real Go modules (`libs/*` and `user-admin`)—cannot execute until Phase 1 introduces GitHub Actions workflows and Go code. |
| **[#16](https://github.com/ladrost/princesspink/issues/16)** | Write a `README.MD` and `CHANGELOG.MD` for each microservice | `Phase0` | **Move to Phase 1** *(templates + `user-admin`)* & enforce as **DoD across Phases 1–4** | `services/` contains only `.gitkeep` (zero microservices exist yet). `ADR-0014` & `CONTRIBUTING.md` already mandate per-service `README.md`. | Cannot write meaningful `README.md` or `CHANGELOG.md` files for 25+ microservices before those directories exist. Move to Phase 1 to add standard templates (including Keep a Changelog `CHANGELOG.md`) and deliver them for `user-admin`, then require both files on every new service PR across Phases 1–4. |
| **[#14](https://github.com/ladrost/princesspink/issues/14)** | Create a template for a character sheet | `Phase0` | **Move to Phase 2** (`Phase2 - Character Sheet, Chat, Static Website & Frontend MVP`) | No frontend services or Go templates exist yet; field list depends on `#67` and `#68`. | Designing and implementing the gender-filtered AD&D / *Das Schwarze Auge*-style HTML/HTMX character sheet UI/UX template belongs in Phase 2 alongside `frontend-sheets`, `frontend-website` (shared theme/CSS), and `sheet-aggregator`—not blocking Phase 1 (`libs/` + `user-admin`). *(Architectural note: private character sheets are served by `frontend-sheets` reusing `frontend-website`'s shared design system per `ADR-0013`.)* |
| **[#37](https://github.com/ladrost/princesspink/issues/37)** | Write a Player Handbook / User Guide | *(None)* | **Assign to Phase 4** (`Phase4 - Full Lifecycle, Gamification & Population Features`) | Not started. | A combined AD&D-style Player Handbook and Software User Guide requires live UI screens (`frontend-sheets`, `frontend-chat`), finalized character sheets, reproduction mechanics, lineage trees, and gamification features. Draft initial UI chapters in Phases 2–3 if desired, and finalize in Phase 4. |
| **[#40](https://github.com/ladrost/princesspink/issues/40)** | Write a Game Master Handbook | *(None)* | **Assign to Phase 4** (`Phase4 - Full Lifecycle, Gamification & Population Features`) | Not started. | A combined AD&D-style GM Handbook and Software User Guide documents real `frontend-gm` workflows, `sim-clock` controls, `sim-roleplay` events, NPC generation/activation, prenatal-loss config, campaign challenges, and population analytics. Draft iteratively in Phases 2–3 and finalize in Phase 4. |
| **[#38](https://github.com/ladrost/princesspink/issues/38)** | Write a SysAdmin Guide | *(None)* | **Assign to Phase 5** (`Phase5 - Production Hardening on Azure AKS`) | Not started. | Documents operating the built-in Static Website portal (`ADR-0013`), MFA/bootstrap procedures (`ADR-0010`), private AKS operations (`ADR-0012`), and the technical System Administration portal (`#13`). Draft the `/admin/website/*` chapter in Phase 2 and finalize the complete SysAdmin Guide alongside `docs/runbooks/` in Phase 5. |

### 4.3 Recommended Execution Order to Close Phase 0

To avoid circular rework among the **11 remaining Phase 0 issues**, execute them in four dependency waves:

```mermaid
flowchart TB
    W1["Wave 1 — Domain, Game Mechanics & SysAdmin Architecture\n#31 Transfers · #28 Lineage Privacy · #67 Level System\n#68 Desire Points · #13 SysAdmin ADR\n(#65 Resimulation Pregnancy & #36 Sim Rules Done)"]
    W2["Wave 2 — Data Models, Contracts & C4 Architecture\n#51 docs/domain/data-models.md · #50 docs/api/README.md\n#49 system-context.md & c4-model.md"]
    W3["Wave 3 — Developer Enablement & Phase 1 Backlog\n#39 Developer Guide · #18 Phase 1 Tasks"]
    W4["Wave 4 — Final Exit Audit\n#54 Checks Before Ending Phase 0"]

    W1 --> W2 --> W3 --> W4
```

1. **Wave 1 (Domain & Architecture Decisions):** With [`#65`](https://github.com/ladrost/princesspink/issues/65) and [`#36`](https://github.com/ladrost/princesspink/issues/36) resolved, resolve [`#31`](https://github.com/ladrost/princesspink/issues/31), [`#28`](https://github.com/ladrost/princesspink/issues/28), [`#67`](https://github.com/ladrost/princesspink/issues/67), [`#68`](https://github.com/ladrost/princesspink/issues/68), and [`#13`](https://github.com/ladrost/princesspink/issues/13) first so `docs/Concept.md` and ADRs reflect the complete domain and security model.
2. **Wave 2 (Schemas, Contracts & C4 Blueprint):** Produce [`#51`](https://github.com/ladrost/princesspink/issues/51) (`docs/domain/data-models.md`), [`#50`](https://github.com/ladrost/princesspink/issues/50) (`docs/api/README.md` + initial Phase 1 contract specs), and [`#49`](https://github.com/ladrost/princesspink/issues/49) (`system-context.md` & `c4-model.md`) directly from Wave 1 outputs.
3. **Wave 3 (Developer Playbook & Phase 1 Backlog):** Complete [`#39`](https://github.com/ladrost/princesspink/issues/39) (Developer Guide) and [`#18`](https://github.com/ladrost/princesspink/issues/18) (Phase 1 Tasks in Milestone `#2`), while re-milestoning `#17`, `#16`, `#14`, `#37`, `#40`, and `#38` per [§4.2](#42-issues-that-must-be-moved--assigned-to-another-phase).
4. **Wave 4 (Formal Sign-Off):** Execute [`#54`](https://github.com/ladrost/princesspink/issues/54) (security, biology, and game-mechanics review) and close Milestone `Phase0 - Concept and Architecture`.

---

## 5. Phased Implementation Plan (Phases 0–5)

### Phase 0 — Concept & Architecture
- **GitHub Milestone:** `Phase0 - Concept and Architecture` *(Current)*
- **Objective:** Establish an unambiguous, scientifically sound, security-hardened architectural foundation so implementation starts contract-first with zero foundational debt.
- **Core Deliverables:** [`docs/Concept.md`](Concept.md), [`ADR-0001`](architecture/ADR-0001-minimum-postgresql-version.md)–[`ADR-0014`](architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md) plus `ADR-0015` (System Administration), `docs/ROADMAP.md`, `docs/architecture/system-context.md` & `c4-model.md`, `docs/domain/data-models.md`, `docs/api/README.md` + Phase 1 API contracts, `docs/DEVELOPER_GUIDE.md`, quality/governance configs (`.golangci.yml`, `qodana.yaml`, `Makefile`, `go.work`, `AGENTS.md`, `CONTRIBUTING.md`, `SECURITY.md`), and Phase 1 task backlog.
- **Exit Criteria:** All six gates in [§3.2](#32-mandatory-exit-gates-before-entering-phase-1) verified and [`#54`](https://github.com/ladrost/princesspink/issues/54) closed.

### Phase 1 — Platform Foundation
- **GitHub Milestone:** `Phase1 - Platform Foundation`
- **Objective:** Build the shared Go 1.27+ platform libraries, automated CI/CD & security pipelines, local dev stack, and the first production-grade stateful microservice (`user-admin`).
- **Core Deliverables:**
  - **Shared Go Libraries (`libs/`):**
    - `libs/logging` ([ADR-0003](architecture/ADR-0003-shared-logging-library.md)) — context-aware `log/slog` JSON logging with non-PII `user_uuid` / correlation enrichment.
    - `libs/telemetry` ([ADR-0004](architecture/ADR-0004-shared-opentelemetry-observability.md)) — OpenTelemetry tracing, low-cardinality Prometheus metrics, `/healthz`, `/readyz`, internal TLS `/metrics`.
    - `libs/proto` ([ADR-0005](architecture/ADR-0005-shared-grpc-protobuf-contracts.md)) — `buf.yaml`/`buf.gen.yaml` (`STANDARD` + `COMMENTS`), initial `common/v1` and `useradmin/v1` contracts, committed `gen/go/`, and `grpcutil` with mandatory cloud mTLS (TLS 1.3) ([ADR-0012](architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)).
    - `libs/config` ([ADR-0006](architecture/ADR-0006-shared-configuration-library.md)) — typed `config.Load[T]`, `*_FILE` secret indirection, `config.Secret` redaction, fail-fast rejection of plaintext cloud transports.
    - `libs/uuid` ([ADR-0007](architecture/ADR-0007-shared-uuid-utilities.md)) — RFC 9562 UUIDv7 generation, boundary validation, and safe SQLite filename helpers.
  - **CI/CD, Quality Gates & Local Stack:**
    - `.github/workflows/ci.yml`, `release-service.yml`, and `security.yml` ([ADR-0009](architecture/ADR-0009-github-actions-ci-cd.md)) invoking `Makefile` targets ([ADR-0008](architecture/ADR-0008-multi-module-makefile-build-automation.md)).
    - **Qodana CI integration ([`#17`](https://github.com/ladrost/princesspink/issues/17)):** SHA-pinned `JetBrains/qodana-action` job enforcing `qodana.yaml` (`failThreshold: 0`).
    - Standard microservice `README.md` & `CHANGELOG.md` templates ([`#16`](https://github.com/ladrost/princesspink/issues/16)) aligned with [ADR-0014](architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md).
    - Local Docker Compose stack (`make dev-up` / `make dev-down`) with PostgreSQL 18+ (`postgres:18-alpine`) and NATS JetStream.
  - **User Administration Microservice (`services/user-admin/`, [ADR-0010](architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md)):**
    - `user_admin.*` PostgreSQL 18+ schema (`uuidv7()`, `RETURNING OLD, NEW` immutable `audit_logs`, `outbox_events`), `pgx/v5` migrations, `Argon2id` hashing with concurrency semaphore, Ed25519 JWTs + rotating refresh tokens, TOTP/WebAuthn MFA (mandatory for `SYSTEM_ADMIN`), RBAC (`PLAYER` / `GAME_MASTER` / `SYSTEM_ADMIN`), Group lifecycle & `CharacterOwnershipVerifier` interface, plus authorization rules from `#36` and `#31`.
- **Exit Criteria (Phase 1 → Phase 2):**
  - All five `libs/*` modules and `services/user-admin` registered in `go.work`, with `README.md`, `CHANGELOG.md`, `doc.go`, runnable `Example*` tests (for `libs/*`), and `VERSION`.
  - `make check`, `make doc`, `make qodana`, `make proto-lint`, `make proto-breaking`, and `make test-integration` (Testcontainers with `postgres:18-alpine` & NATS JetStream) pass green in GitHub Actions CI.
  - `services/user-admin` builds a static `CGO_ENABLED=0` non-root `distroless/static` image passing `make docker-scan` (zero `HIGH`/`CRITICAL` Trivy CVEs).

### Phase 2 — Character Sheet, Chat, Static Website & Frontend MVP
- **GitHub Milestone:** `Phase2 - Character Sheet, Chat, Static Website & Frontend MVP`
- **Objective:** Deliver the first end-to-end playable web experience: public static website, authenticated pen-and-paper character sheets, deterministic face portraits, GM portal, and real-time RPG chat.
- **Core Deliverables:**
  - **Built-In Static Website Service ([ADR-0013](architecture/ADR-0013-static-website-service-and-public-results-presentation.md)):** `services/frontend-website` (`snet-frontend`) and `services/website-service` (`snet-website`, `website.*` schema) with MFA-verified `SYSTEM_ADMIN` `/admin/website/*` editorial portal (Landing Page, Imprint, Privacy Policy, custom pages, Markdown sanitization, immutable revisions, one-click rollback) and native cached public service result widgets (World Chat directory & public status initially; observatory/almanacs wired as later phases land).
  - **Edge & Interactive Frontends (Go + Gin + HTMX):**
    - `services/frontend-gateway` (edge routing, Ed25519 JWT/session/CSRF validation, rate limiting).
    - `services/frontend-sheets` implementing the gender-filtered AD&D / *Das Schwarze Auge*-style **Character Sheet UI/UX template ([`#14`](https://github.com/ladrost/princesspink/issues/14))**, personal multi-character roster, era-eligibility & `REPLAY_IMMUTABLE` indicators, two-path `PLAYER_GROUP_JOIN`/`NPC_OWNERSHIP_CLAIM` UI, character transfer UI (`#31`), Desire Points bar (`#68`), and lineage summary (`#28`).
    - `services/frontend-gm` (Group creation/invitations, clock setup preview, character/NPC inspection, GM transfer-reversal controls).
    - `services/portrait-renderer` (deterministic comic-style head-and-shoulders SVG/PNG portraits from phenotype & age stage).
  - **Real-Time RPG Chat ([ADR-0002](architecture/ADR-0002-world-chat-microservices-and-server-selection.md)):** `services/frontend-chat`, `services/chat-service`, and `services/chat-world-registry` (`chat.*` schema) supporting player-selectable World Chat Servers, private Group Chat, 1-to-1 Direct Messages, zero-violence/zero-nudity filtering, rate limiting, and GM moderation.
  - **Character Registry, Aggregator & Core Attribute Services:**
    - `services/character-registry` (`character_registry.*` schema, `CHARACTER_ATTRIBUTE_HISTORY`, `GROUP_CHARACTER_PARTICIPATION`, `NPC_OWNERSHIP_CLAIM`, `CHARACTER_TRANSFER` [`#31`], lineage redaction queries [`#28`], `GetCharacterStateAtSimTick`, `ValidateFemaleBiologicalWindow`, real gRPC `CharacterOwnershipVerifier` wired to `user-admin`).
    - `services/sheet-aggregator` (bounded `errgroup` fan-out, `discovery_mode` filtering, tick-based & immutable caching, graceful degradation).
    - Initial core `services/attr-*` microservices implementing `princesspink.attribute.v1.AttributeCalculator` (identity/age, blood type, appearance, height/weight/body composition, 6 AD&D reproduction stats, intercourse & desire points, medical drugs, portrait traits).
- **Exit Criteria (Phase 2 → Phase 3):**
  - End-to-end local stack (`make dev-up`) supports: public `/`, `/imprint`, `/privacy`, `/public/worlds`; `SYSTEM_ADMIN` publish/rollback; Player login, Group join, gender-filtered character sheet rendering with deterministic portraits, character transfer, and live WebSocket World/Group/DM chat.
  - Integration tests verify strict authorization isolation (zero cross-player sheet leaks, non-owned lineage redaction, `SYSTEM_ADMIN` separation of duties, zero `frontend` direct DB access) and graceful degradation when an `attr-*` or public summary service is unavailable.
  - Full `make check`, `make qodana`, `make proto-breaking`, `make test-integration`, and `make docker-scan` pass across all Phase 1–2 modules.

### Phase 3 — Core Reproduction Simulation Pipeline & GM Role-Play Events
- **GitHub Milestone:** `Phase3 - Core Reproduction Simulation Pipeline & GM Role-Play Events`
- **Objective:** Implement the deterministic, event-driven biological reproduction engine, parentless founder generation, gamete-level SQLite stores, and GM-initiated role-play mechanics.
- **Core Deliverables:**
  - **Simulation Time & Founders:**
    - `services/sim-clock` (`sim_clock.*` schema, mandatory `dd/MM/YYYY` `0:00 h` start date, default 1 sim year = 24h real time, GM speed adjust/stop/resume).
    - `services/sim-character-generator` (`SYSTEM_SEED`, `GM_NPC`, `PLAYER_NEW_FAMILY`, `PLAYER_GROUP_JOIN` with server-side seeded PRNGs and age-consistent bootstrapping).
  - **GM Role-Play Engine & Simulation Rules:**
    - `services/sim-roleplay` (GM-only `ACCIDENTAL_PREMATURE_EJACULATION`, `BROKEN_CONDOM`, `FORGOTTEN_CONTRACEPTION_PILL`, GM-only `FEMALE_ORGASM` [`CLITORAL` | `VAGINAL`], extended biological RP events, AD&D `d20` checks, precondition previews, pause-and-play execution, strict 1-male + 1-female & Player-ownership initiation rules from [`#36`](https://github.com/ladrost/princesspink/issues/36), Desire Points depletion/recovery hooks from [`#68`](https://github.com/ladrost/princesspink/issues/68)).
  - **Gamete, Cycle & Fertilization Pipeline (with Pure-Go SQLite `modernc.org/sqlite`):**
    - `services/sim-egg-reserve` (UUID-linked per-female Egg-Reserve SQLite DB with age-adjusted atresia & archive/hydration retention), `services/sim-egg-selection`, `services/sim-menarche`, `services/sim-menstruation`.
    - `services/sim-ejaculation` (event-scoped per-ejaculation SQLite DB with short-interval decay & Viagra interaction), `services/sim-sperm-race`, `services/sim-gamete-surface` (surface receptor–ligand fit where fastest sperm does not automatically win), `services/sim-conception` (6-gate female biological-window validation & twin `gestation_cohort_id` support), and `services/sim-dna` (meiosis, diploid combination, founder synthesis, Mendelian ABO/RhD blood types, genetic-viability markers).
  - **Versioned Read-Only Scientific Reference SQLite Datasets** for all biological curves and modifier tables (zero hardcoded magic numbers).
- **Exit Criteria (Phase 3 → Phase 4):**
  - Deterministic fixed-seed simulation cohort suite (`make test-sim`, `//go:build simulation`) passes across all statistical invariants: Mendelian ABO/RhD & ~50/50 sex ratios, female `fertility_score == 0` pre-ovulation and post-climacterium, male pubertal onset & ~age-21 peak, Viagra/contraception-pill effects, GM-only `FEMALE_ORGASM` (`VAGINAL` > baseline/`CLITORAL` conception boost; `CLITORAL` neutral), `sim-gamete-surface` non-fastest winner cases, Desire Points recovery bounds, and 2-character simulation rules.
  - All SQLite artifacts build with `CGO_ENABLED=0` and pass UUID path-safety and concurrency tests (`-race`).

### Phase 4 — Full Lifecycle, Gamification & Population Features
- **GitHub Milestone:** `Phase4 - Full Lifecycle, Gamification & Population Features`
- **Objective:** Complete the full human biological lifecycle from implantation through natural mortality and multi-generational reappearance, deliver non-distorting scientific gamification and population analytics, and publish Player and Game Master Handbooks.
- **Core Deliverables:**
  - **Gestation, Prenatal Loss, Health & Natural Lifecycle Services:**
    - `services/sim-prenatal-loss` (natural non-graphic prenatal loss evaluation across implantation/gestation, GM-configurable per Group, automatic `CLOSED_PRENATAL_LOSS` ownership cleanup, maternal recovery).
    - `services/sim-birth-date` (LMP/conception gestational duration & Rh/hemodynamic modifiers) and `services/sim-gestation` (trimesters, Rh sensitization, `recovery_end_sim`, resimulation pregnancy consistency per [`#65`](https://github.com/ladrost/princesspink/issues/65)).
    - `services/sim-health` (continuous lifecycle `waking_heart_rate_bpm`, `heart_health`, `muscle_condition`, blood pressure, respiratory/metabolic/immune/sleep/stress dynamics & role-play adaptation).
    - `services/sim-mortality` (health-adjusted actuarial natural mortality & conditional survival for founders) and `services/sim-lifecycle` (growth, pigmentation maturation, death sealing & `REPLAY_IMMUTABLE` participation lifecycle).
  - **Scientific Gamification, Progression & Population Features:**
    - `services/gamification-service` (`gamification.*` schema): multi-generational Lineage Chronicle & interactive family tree (`#28`), Genetic Discovery Codex, cosmetic `CHARACTER_MILESTONE` badges, optional `GROUP_CHALLENGE` objectives, experience/level system (`#67`), archived Dynasty Almanacs, and opt-in public showcase feeds (`public_visibility`, default `false`) wired into `website-service`.
    - `services/attr-milestones`, `services/attr-partner-bond`, and any remaining Phase 4 `attr-*` services.
    - Game Master population & obstetric analytics dashboards in `frontend-gm`.
  - **End-User & Tabletop Handbooks:**
    - **Player Handbook / User Guide ([`#37`](https://github.com/ladrost/princesspink/issues/37))** — combined AD&D-style RPG handbook and software user guide.
    - **Game Master Handbook ([`#40`](https://github.com/ladrost/princesspink/issues/40))** — combined RPG campaign guide and GM portal reference.
- **Exit Criteria (Phase 4 → Phase 5):**
  - Full multi-generational simulation (`CONCEIVED` → `GESTATING` → `ALIVE` → `DECEASED`, prenatal loss, founder seeding, cross-Group reappearance, and resimulation pregnancy per `#65`) verified end-to-end by fixed-seed `make test-sim` and Testcontainers `make test-integration` suites.
  - Gamification zero-distortion invariants verified (zero biological probability mutation from milestones/codex/levels), opt-in-only public Dynasty Almanacs verified in `website-service`, and both Player (`#37`) and Game Master (`#40`) Handbooks published.

### Phase 5 — Production Hardening on Azure AKS
- **GitHub Milestone:** `Phase5 - Production Hardening on Azure AKS`
- **Objective:** Provision hardened, zero-trust private cloud infrastructure on Microsoft Azure AKS, deliver the private technical System Administration portal, complete operational runbooks and security audits, and reach production readiness.
- **Core Deliverables:**
  - **Infrastructure-as-Code & Kubernetes Deployment:**
    - Terraform/Bicep IaC and Helm/Kustomize manifests deploying a private AKS cluster with strict **1:1 namespace-to-private-subnet isolation** (`snet-ingress`, `snet-frontend`, `snet-website`, `snet-user-admin`, `snet-chat`, `snet-character-sheet`, `snet-simulation`, `snet-messaging`, `snet-observability`, `snet-aks-system`, `snet-postgresql`, `snet-private-endpoints`) per [ADR-0012](architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md).
    - Per-subnet Azure NSGs, node taints/placement admission policies, default-deny Kubernetes/Cilium `NetworkPolicy`, Azure Database for PostgreSQL 18+ Flexible Server (`sslmode=verify-full`, Entra ID, PITR, HA), Private Endpoints for ACR, Azure Key Vault (CSI secret rotation), Azure Blob Storage (Egg-Reserve archive & Ejaculation SQLite artifacts), and Azure Monitor Private Link Scope.
    - End-to-end **TLS 1.3 / mTLS** verified across Azure Front Door, ingress-to-frontend, all intra- and cross-subnet gRPC, NATS JetStream, PostgreSQL, and OTLP/Prometheus pipelines.
  - **Technical System Administration Portal ([`#13`](https://github.com/ladrost/princesspink/issues/13)):**
    - Private-only UI/UX and backend implementing predefined technical/Azure operational actions using the authenticated System Admin's delegated Azure credentials per `ADR-0015`, backed by mandatory MFA and immutable audit logs.
  - **Resilience, Scale, Security Audit & Operational Documentation:**
    - HPA, `PodDisruptionBudgets`, PostgreSQL range partitioning for `audit_logs` & `CHARACTER_ATTRIBUTE_HISTORY`, load/chaos tests (`sheet-aggregator` fan-out & `website-service` public traffic bursts), external/internal security penetration review, and GitOps promotion (`dev` → `staging` → `prod`).
    - **Operational Runbooks (`docs/runbooks/`)** (deployment, Key Vault/JWT key rotation, PostgreSQL PITR backup/restore, Egg-Reserve archive recovery, `SYSTEM_ADMIN` bootstrap/MFA recovery, incident response) and **SysAdmin Guide ([`#38`](https://github.com/ladrost/princesspink/issues/38))**.
- **Exit Criteria (Production Release Readiness):**
  - Zero public IPs or plaintext hops verified on all backend subnets; `libs/config` fail-fast transport checks validated in `dev`, `staging`, and `prod`.
  - Automated CI/CD per-service releases (`<service>/v<VERSION>`), Trivy zero-`HIGH`/`CRITICAL` scans, weekly `security.yml` scans, load/resilience SLOs, security audit sign-off, SysAdmin Guide (`#38`), and operational runbooks complete.

---

## 6. Cross-Phase Governance & Definition of Done

Every module or microservice added from **Phase 1 onward** must satisfy this standing Definition of Done before merge:

- [ ] **Workspace & Independent Versioning:** Standalone `go.mod` (`go 1.27`) registered in `go.work` (`make work-use && make work-sync`), plus `VERSION` file (SemVer) and multi-stage `CGO_ENABLED=0` `distroless/static` `Dockerfile` for every service under `services/`.
- [ ] **Compulsory Documentation ([ADR-0014](architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md) & [`#16`](https://github.com/ladrost/princesspink/issues/16)):** `SPDX-License-Identifier: BSD-3-Clause` header on every authored Go file, package `doc.go`, complete Go doc comments on exported declarations, runnable `Example*` tests (for `libs/`), per-module/service `README.md` and `CHANGELOG.md`, and `COMMENTS`-linted `.proto` / SQL / OpenAPI descriptions.
- [ ] **Mandatory Shared Libraries:** Uses `libs/logging`, `libs/telemetry`, `libs/proto`, `libs/config`, and `libs/uuid` exclusively—no competing logging/config/UUID frameworks and no hardcoded scientific constants.
- [ ] **Quality, Security & Safety Gates:** Passes `make check`, `make doc`, `make qodana`, applicable `make test-sim` / `make test-integration`, `make proto-lint` / `make proto-breaking`, and `make docker-scan`, while strictly upholding PrincessPink's **zero-violence, zero-nudity** Content & Safety Policy.
