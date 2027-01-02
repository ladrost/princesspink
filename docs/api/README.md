# PrincessPink — API Contracts & Contract-First Governance (`docs/api`)

- **Status:** Authoritative Specification *(Phase 0 Complete — Gate 4 / Issue `#50`; Phase 1 Exit Audit `#133` Signed Off; Phase 2 Waves `2A` & `2B` [`P2-01`–`P2-09`] Signed Off `2026-12-22` with [`libs/proto/`](../../libs/proto/) [`v0.2.5` -> `v0.2.8` in `P2-73`] & core backend services live — Amended `2026-12-05` via `#128` / `P1-81` for PostgreSQL 19+, Quantum-Safe `ML-DSA-65` JWTs & PQ Hybrid TLS 1.3 per [`ADR-0024`](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), Amended `2026-12-07` for EU GDPR `GdprService` & `/api/v1/users/me/privacy/*` per [`ADR-0025`](../architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md), Amended `2026-12-26` for Phase 3 Love Pound Economy `princesspink.economy.v1` & `ECONOMY_EVENTS` per [`ADR-0026`](../architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md), Amended `2027-01-02` for fractioned life segments, pure gap projection & irreversible post-death gap decisions per [`ADR-0027`](../architecture/ADR-0027-fractioned-character-life-segments-and-standalone-timeline-semantics.md))*
- **Last Updated:** 2027-01-02
- **License:** [BSD-3-Clause](../../LICENSE)
- **Authoritative References:** [`docs/Concept.md`](../Concept.md), [`docs/domain/data-models.md`](../domain/data-models.md), [`docs/ROADMAP.md`](../ROADMAP.md), [`docs/SETUP.md`](../SETUP.md), [`AGENTS.md`](../../AGENTS.md), [`CONTRIBUTING.md`](../../CONTRIBUTING.md), [`SECURITY.md`](../../SECURITY.md), [`ADR-0001`](../architecture/ADR-0001-minimum-postgresql-version.md)–[`ADR-0027`](../architecture/ADR-0027-fractioned-character-life-segments-and-standalone-timeline-semantics.md)

---

## Table of Contents

- [1. Overview & Contract-First Principles](#1-overview--contract-first-principles)
  - [1.1 Phase 0 → Phase 1 Single-Source-of-Truth Promotion Rule](#11-phase-0--phase-1-single-source-of-truth-promotion-rule)
  - [1.2 Protocol Selection Matrix](#12-protocol-selection-matrix)
  - [1.3 Non-Negotiable Content Safety, Privacy & Scientific Invariants](#13-non-negotiable-content-safety-privacy--scientific-invariants)
- [2. Directory Layout & Contract Inventory (Phases 0–5)](#2-directory-layout--contract-inventory-phases-05)
- [3. External Edge HTTP & OpenAPI 3.1.0 Standards (Go + Gin)](#3-external-edge-http--openapi-310-standards-go--gin)
  - [3.1 Strict 6-Page Public Allow-List vs. Default-Deny Login Wall](#31-strict-6-page-public-allow-list-vs-default-deny-login-wall)
  - [3.2 OpenAPI 3.1.0 Authoring, Versioning, Security & Caching Rules](#32-openapi-310-authoring-versioning-security--caching-rules)
  - [3.3 Standardized Error Responses (RFC 9457 Problem Details)](#33-standardized-error-responses-rfc-9457-problem-details)
  - [3.4 Identifiers, Timestamps, Pagination & HTTP Status Mapping](#34-identifiers-timestamps-pagination--http-status-mapping)
- [4. WebSocket Classification & Contract Rules (`ADR-0022`)](#4-websocket-classification--contract-rules-adr-0022)
- [5. Internal gRPC & Protocol Buffers Governance (`libs/proto`, `ADR-0005`)](#5-internal-grpc--protocol-buffers-governance-libsproto-adr-0005)
  - [5.1 Protobuf Authoring & Go Best Practices](#51-protobuf-authoring--go-best-practices)
  - [5.2 `buf` Linting (`STANDARD` + `COMMENTS`), Breaking Detection & Versioning](#52-buf-linting-standard--comments-breaking-detection--versioning)
  - [5.3 Domain & Security Invariants Encoded Structurally in Contracts](#53-domain--security-invariants-encoded-structurally-in-contracts)
  - [5.4 gRPC Transport Security (mTLS), Metadata, Deadlines & Status Mapping](#54-grpc-transport-security-mtls-metadata-deadlines--status-mapping)
- [6. Asynchronous NATS JetStream Event Contracts & Transactional Outbox](#6-asynchronous-nats-jetstream-event-contracts--transactional-outbox)
- [7. Setup, Bootstrap & Internal Operational Endpoints](#7-setup-bootstrap--internal-operational-endpoints)
- [8. Validation Workflow & API Contract Pull Request Checklist](#8-validation-workflow--api-contract-pull-request-checklist)

---

## 1. Overview & Contract-First Principles

**PrincessPink** is an open-source, pure-Go (`Go 1.27.5+`, [`ADR-0011`](../architecture/ADR-0011-go-as-sole-programming-language.md)), multi-module microservice platform modeling scientific population-level human reproduction and generational lineage through a pen-and-paper RPG interface. Every microservice owns its isolated column-/field-encrypted PostgreSQL 19+ schema or encrypted SQLite store ([`docs/domain/data-models.md`](../domain/data-models.md), [`ADR-0024`](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)) and communicates strictly across explicit, versioned API boundaries.

To prevent tight coupling, implicit breaking changes, and security drift across 35+ independently versioned microservices, PrincessPink mandates **contract-first development** starting in Phase 0 and enforced continuously across Phases 1–5:

1. **Design and Review Contracts Before Writing Handlers:** Every new external HTTP route, WebSocket stream, internal gRPC service, or NATS JetStream event must be specified and peer-reviewed in OpenAPI 3.1.0, the WebSocket Contract Registry, or Protocol Buffers **before** implementing Go handlers or client calls.
2. **Defense-in-Depth Security at Every Boundary:** Contracts structurally enforce the **6-page public webpage allow-list** and default-deny login wall ([`ADR-0013`](../architecture/ADR-0013-static-website-service-and-public-results-presentation.md)), **4-role RBAC** (`PLAYER`, `GAME_MASTER`, `SYSTEM_ADMIN`, `SCIENTIST`) with hard `SYSTEM_ADMIN` single-role exclusivity ([`ADR-0010`](../architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md)), **1:1 private subnet isolation & end-to-end TLS 1.3 / mTLS** ([`ADR-0012`](../architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)), and **zero public exposure** of Private Technical System Administration ([`ADR-0016`](../architecture/ADR-0016-technical-system-administration.md)) or setup endpoints ([`ADR-0017`](../architecture/ADR-0017-system-setup-and-bootstrap-process.md)).
3. **Compulsory Contract Documentation ([`ADR-0014`](../architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)):** Every OpenAPI operation, schema, parameter, and response—and every `.proto` service, RPC, message, field, enum, enum value, and oneof—must carry clear, accurate documentation with SPDX BSD-3-Clause headers and zero-violence/zero-nudity examples.
4. **Pure-Go & Linux-Only Tooling ([`ADR-0011`](../architecture/ADR-0011-go-as-sole-programming-language.md), [`ADR-0023`](../architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)):** All API code generation, validation, servers, and clients run exclusively on Linux (`GOOS=linux`, `CGO_ENABLED=0`, `linux/amd64` and `linux/arm64`) using standard Go and `buf` tooling—zero Node.js/Python/Java codegen toolchains and zero Windows or macOS binaries.

### 1.1 Phase 0 → Phase 1 Single-Source-of-Truth Promotion Rule

During **Phase 0 (Concept & Architectural Foundation)**, no Go modules (`go.mod`) existed under `libs/` or `services/` yet ([`docs/ROADMAP.md`](../ROADMAP.md) §2). To guarantee contract-first readiness for Phase 1 while preventing dual-copy drift, PrincessPink separates permanent documentation-owned specifications from the promoted `libs/proto` Go module cleanly:

| Contract Artifact | Phase 0 Location *(Retired)* | Phase 1+ Authoritative Location | Drift-Prevention Rule |
| :--- | :--- | :--- | :--- |
| **API Governance & Catalog** | `docs/api/README.md` | `docs/api/README.md` | Permanently maintained as the entry point and index for all HTTP, WebSocket, gRPC, and event contracts. |
| **OpenAPI 3.1.0 Specs** | `docs/api/openapi/*.yaml` | `docs/api/openapi/*.yaml` | Permanently owned under `docs/api/openapi/`; validated in CI and referenced by `frontend-*` microservices. |
| **WebSocket Classification & Frame Registry** | `docs/api/websockets/websocket-contracts-v1.md` | `docs/api/websockets/websocket-contracts-v1.md` | Permanently owned under `docs/api/websockets/`; enforces [`ADR-0022`](../architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md) on every PR adding a WebSocket. |
| **Protobuf `.proto` Contracts & `buf.yaml`** | ~~`docs/api/proto/princesspink/...`~~ *(deleted upon Phase 1 promotion)* | **[`libs/proto/princesspink/...`](../../libs/proto/princesspink/)** ([`ADR-0005`](../architecture/ADR-0005-shared-grpc-protobuf-contracts.md)) | **Move (promote), never duplicate.** Completed in Phase 1 (`P1-06` / `#107`): `buf.yaml` and all `.proto` files live solely under [`libs/proto/`](../../libs/proto/) alongside `go.mod`, `buf.gen.yaml`, committed `gen/go/` bindings, and `grpcutil`; `docs/api/proto/` has been deleted. |

### 1.2 Protocol Selection Matrix

| Communication Boundary | Standard Protocol | Specification Format | Cloud Transport Security ([`ADR-0012`](../architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)) | Preferred Go Implementation |
| :--- | :--- | :--- | :--- | :--- |
| **Public & Authenticated Browser Edge** | HTTPS (`HTML/HTMX` + JSON `/api/v1/*`) | **OpenAPI 3.1.0** (`docs/api/openapi/`) | TLS 1.3 at Azure Front Door + TLS 1.3 / mTLS re-encryption to `frontend-*` | Go 1.27+ **Gin** (`html/template` / `templ`, strict CSP) |
| **Browser Real-Time Push / Chat** | **`USER_FACING`** WebSocket (`wss://`) | **WebSocket Registry** (`docs/api/websockets/`) | TLS 1.3 `wss://`, cookie-only auth, exact `Origin` allow-list, paired 1:1 with `frontend-*` UI ([`ADR-0022`](../architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md)) | `github.com/coder/websocket` (pure Go) |
| **Internal Synchronous Service-to-Service RPC** | **gRPC / HTTP/2** | **Protobuf (`proto3`)** ([`libs/proto/`](../../libs/proto/)) | Mandatory **mTLS (TLS 1.3)** via `libs/proto/grpcutil` (`cert-manager` / SPIFFE) | `google.golang.org/grpc` + `google.golang.org/protobuf` |
| **Internal Asynchronous Events & Chat Fan-Out** | **NATS JetStream** | **Protobuf `EventEnvelope`** (`libs/proto`) | Mandatory **TLS 1.3 / mTLS** on client, cluster, and leaf-node links | `github.com/nats-io/nats.go` + transactional outbox |
| **Specialized Internal Stream Transfer** *(opt-in only)* | **`INTERNAL_DATA_TRANSFER`** WebSocket (`wss://`) | **WebSocket Registry** + `libs/proto` frames | Private-subnet **mTLS (TLS 1.3)** owned directly by the asking microservice — **no website counterpart** ([`ADR-0022`](../architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md)) | `github.com/coder/websocket` (pure Go) |
| **Internal Operational Probes & Metrics** | HTTP/HTTPS on dedicated admin port (`:9090`) | Standard health & Prometheus exposition | Internal cluster-only TLS 1.3 / mTLS; **never** exposed on public ingress | `libs/telemetry` + `grpc.health.v1.Health` |

### 1.3 Non-Negotiable Content Safety, Privacy & Scientific Invariants

Every API request, response, error message, OpenAPI example, `.proto` comment, and WebSocket payload **must** uphold:

1. **Zero Violence, Zero Gore & Zero Nudity ([`docs/Concept.md`](../Concept.md) §1.3):** Reproduction, anatomy, and mortality are represented exclusively through neutral clinical terminology, scientific metrics, and tabletop RPG abstractions—never explicit text, graphic imagery, or violence.
2. **Portrait Isolation & Child Safety ([`ADR-0020`](../architecture/ADR-0020-character-desire-points-and-biological-recovery.md), [`ADR-0021`](../architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md)):** `portrait-renderer` and `attr-portrait-traits` contracts are strictly restricted to head-and-shoulders comic facial features and must **never** carry `CHARACTER_BREAST_PROFILE` fields. Pre-pubertal characters enforce hard `0 / 0 DP` (`PRE_PUBERTAL`) and `0 mL` (`PRE_PUBERTAL`) child-safety locks.
3. **Zero-PII Logs, Events & Statistics ([`ADR-0003`](../architecture/ADR-0003-shared-logging-library.md), [`ADR-0015`](../architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)):** JWT claims, NATS JetStream events, Prometheus metrics, and `stats.*` APIs must never expose emails, password hashes, MFA secrets, raw chat bodies, or raw subject PII; biology statistics APIs enforce **k-anonymity (`k >= 10`)** plus complementary secondary suppression.
4. **Scientific Traceability (`service_version`):** Every simulation, statistics, and domain response/event carries the producing microservice's semantic `service_version` (embedded via `-ldflags` from `services/<service>/VERSION`) alongside a `correlation_id` (UUIDv7).

---

## 2. Directory Layout & Contract Inventory (Phases 0–5)

```text
docs/api/
├── README.md                                  # This authoritative API architecture & governance guide
├── openapi/
│   └── edge-auth-groups-v1.yaml               # Phase 1-2 OpenAPI 3.1.0 spec (6 public pages, Auth/MFA, Eco /eco/status, #81 Governance, Groups)
└── websockets/
    └── websocket-contracts-v1.md              # ADR-0022 WebSocket classification (USER_FACING vs. INTERNAL_DATA_TRANSFER) & v1 chat frames

libs/proto/                                    # Authoritative Phase 1+ Protobuf & gRPC module (promoted from docs/api/proto/; ADR-0005)
├── go.mod                                     # Standalone Go 1.27+ module (github.com/ladrost/princesspink/libs/proto; GOWORK=off in CI)
├── README.md                                  # Module overview, buf workflow, grpcutil usage, and ADR links (ADR-0014)
├── buf.yaml                                   # Authoritative Buf v2 lint (STANDARD + COMMENTS) & breaking (FILE) configuration
├── buf.gen.yaml                               # Pinned Buf v2 Go Protobuf & gRPC code generation configuration
├── princesspink/
│   ├── common/v1/
│   │   └── common.proto                       # Shared Uuid, SimDate, SimTick, Role, AccountStatus, EcoModeProfile, EcoTier, PageRequest, ErrorDetail, ActorContext, EventEnvelope
│   ├── useradmin/v1/
│   │   ├── auth.proto                         # AuthService (PLAYER|SCIENTIST-only RegistrationRole, Art. 7/8 consents) & UserService (incl. Art. 16 email rectification; no UpdateUserRole)
│   │   ├── gdpr.proto                         # GdprService (ADR-0025: Art. 7 consents, Art. 15/20 exports, Art. 17 erasure, Art. 18 restriction, Art. 19 acks, Art. 21 objections, Admin DSR; added in Wave 1C P1-22)
│   │   ├── governance.proto                   # RoleGovernanceService (#81/#82) & EcoPolicyService (#83)
│   │   ├── group.proto                        # GroupService & AuthorizationService (AuthorizeAction incl. GDPR_* & STATS_CHANGE_REQUEST_*, 2-char scalar AuthorizeSimulationStart)
│   │   └── events.proto                       # Non-PII USERS_GOVERNANCE NATS JetStream event payloads (#81, #82, #83, ADR-0025 user.gdpr.*)
│   ├── website/v1/
│   │   ├── website.proto                      # WebsiteService (/, /imprint, /privacy, /pages/:slug, /portal/* snapshots, SYSTEM_ADMIN revisions, CollectUserDataExport)
│   │   └── events.proto                       # Non-PII WEBSITE_EVENTS payloads (website.page.published, website.page.rolled_back, website.service_results.refreshed)
│   ├── chat/v1/
│   │   ├── chat.proto                         # ChatWorldRegistryService & ChatService (World/Group/DM chat, SwitchWorldServer, FetchChannelHistory, blocks, moderation, CollectUserDataExport)
│   │   └── events.proto                       # Strictly non-PII CHAT_WORLD / CHAT_GROUP / CHAT_DM event payloads (zero raw chat bodies)
│   ├── character/v1/
│   │   ├── types.proto                        # CharacterIdentity (incl. post_death_gap_decision in v0.2.8), Health/Intercourse/Female/Male/BreastProfile/DesirePoints snapshots (is_projected_unsimulated), LifeSegment/LifeGap, AttributeHistoryEntry
│   │   ├── registry.proto                     # CharacterRegistryService (3-regime as-of reconstruction, GetCharacterLifeTimeline, RecordPostDeathGapDecision, strict 2-UUID non-aging standalone validation, 6-gate female window, lazy DP evaluator, CollectUserDataExport)
│   │   ├── lineage.proto                      # LineageService enforcing compile-time oneof { OwnedLineageNode; RedactedLineageNode(uuid, name, date_of_birth) }
│   │   ├── transfer.proto                     # CharacterTransferService (GIFT/REQUEST, dual acceptance, lazy 7d expiry, 3x initiator-only prolongation, GM reversal)
│   │   ├── aggregator.proto                   # SheetAggregatorService (bounded parallel errgroup fan-out, graceful degradation, viewer-redacted strips)
│   │   ├── portrait.proto                     # PortraitRendererService (head-and-shoulders-only SVG/PNG portraits; zero breast-attribute fields)
│   │   └── events.proto                       # Non-PII SIMULATION_LIFECYCLE payloads (character.*, character.transfer.*)
│   ├── attribute/v1/
│   │   └── attribute.proto                    # AttributeCalculatorService.Calculate uniform contract for all 54 attr-* services (incl. attr-wallet-balance) & PortraitTraitVector
│   └── gamification/v1/
│       └── gamification.proto                 # Read-only Phase 2 GamificationReaderService (GetCharacterChronicleSummary, GetDynastyAlmanac)
├── gen/go/                                    # Committed generated Go Protobuf & gRPC bindings (verified via make proto-gen-check)
└── grpcutil/                                  # Shared mTLS server/client factories, otelgrpc, libs/logging interceptors, recovery, deadlines, health & reflection
```

### Master Contract Roadmap Inventory

| Contract Package / File | Format | Owning Service(s) | Private Subnet (`ADR-0012`) | Eco Tier (`ADR-0018`) | Target Phase | Status |
| :--- | :--- | :--- | :--- | :--- | :---: | :---: |
| [`openapi/edge-auth-groups-v1.yaml`](openapi/edge-auth-groups-v1.yaml) | OpenAPI 3.1.0 | `frontend-gateway`, `frontend-website`, `user-admin` | `snet-frontend`, `snet-user-admin` | Tier 0 (Core) | Phase 1–2 | **Active Spec (`Phase 2`)** |
| [`websockets/websocket-contracts-v1.md`](websockets/websocket-contracts-v1.md) | WebSocket `v1` | `frontend-chat` (`chat-service`, `chat-world-registry`) & optional future `frontend-*` | `snet-frontend`, `snet-chat` | Tier 3 (`chat`) | Phase 2–5 | **Active Spec (`Phase 2`)** |
| [`libs/proto/.../common/v1/common.proto`](../../libs/proto/princesspink/common/v1/common.proto) | Protobuf `v1` | Shared across all microservices (`libs/proto`) | All subnets | All tiers | **Phase 1** *(Complete)* | **Promoted (`libs/proto v0.2.0`)** |
| [`libs/proto/.../useradmin/v1/*.proto`](../../libs/proto/princesspink/useradmin/v1/auth.proto) | Protobuf `v1` | `user-admin` (`Auth`, `User`, `Gdpr` [`P1-22`], `RoleGovernance`, `EcoPolicy`, `Group`, `Authorization`, `Events`) | `snet-user-admin` | Tier 0 (Core) | **Phase 1** *(Complete; `STATS_CHANGE_REQUEST_*` actions added in `P2-01`)* | **Promoted (`libs/proto v0.2.0`, `user-admin v0.1.1`)** |
| [`libs/proto/.../website/v1/*.proto`](../../libs/proto/princesspink/website/v1/website.proto) + `openapi/edge-website-portal-v1.yaml` | Protobuf + OpenAPI | `website-service`, `frontend-website` (public 3 static pages, `/admin/website/*`, `/pages/:slug`, `/portal/*`) | `snet-website`, `snet-frontend` | Tier 0 (Core) | **Phase 2** *(Active)* | **Proto Promoted (`libs/proto v0.2.0`, `P2-01` / `#165`)** |
| [`libs/proto/.../chat/v1/*.proto`](../../libs/proto/princesspink/chat/v1/chat.proto) | Protobuf `v1` | `chat-world-registry`, `chat-service` (`ListWorldServers`, `SwitchWorldServer`, `SendMessage`, moderation) | `snet-chat` | Tier 3 (`chat`) | **Phase 2** *(Active)* | **Proto Promoted (`libs/proto v0.2.0`, `P2-01` / `#165`)** |
| [`libs/proto/.../character/v1/*.proto`](../../libs/proto/princesspink/character/v1/registry.proto) + `openapi/edge-sheets-lineage-v1.yaml` | Protobuf + OpenAPI | `character-registry`, `sheet-aggregator`, `portrait-renderer` (`GetCharacterStateAtSimTick`, `LineageService`, `CharacterTransferService`, `ValidateSimulationPairAndTimelines`, `ValidateFemaleBiologicalWindow`, `EvaluateDesireState`) | `snet-character-sheet` | Tier 2 (`gameplay-sheets`) | **Phase 2** *(Active)* | **Proto Promoted (`libs/proto v0.2.0`, `P2-01` / `#165`)** |
| [`libs/proto/.../attribute/v1/attribute.proto`](../../libs/proto/princesspink/attribute/v1/attribute.proto) | Protobuf `v1` | `sheet-aggregator`, all 54 `attr-*` services (`AttributeCalculatorService.Calculate`, incl. `P2-72` `attr-wallet-balance`), head-and-shoulders-only `portrait-renderer` | `snet-character-sheet`, `snet-frontend` | Tier 2 (`gameplay-sheets`) | **Phase 2** *(Active)* | **Proto Promoted (`libs/proto v0.2.0`, `P2-01` / `#165`)** |
| `princesspink.simulation.v1` + `openapi/edge-simulation-gm-v1.yaml` | Protobuf + OpenAPI | 18 `sim-*` services (`sim-clock`, `sim-character-generator`, `sim-roleplay`, gamete & lifecycle services) | `snet-simulation` | Tier 4A / 4B | Phase 3–4 | Planned |
| `princesspink.economy.v1` + `openapi/edge-economy-v1.yaml` | Protobuf + OpenAPI | `economy-service`, live client wiring in Phase 2 `attr-wallet-balance` (`P2-72`), `frontend-sheets`, `frontend-gm` (`EconomyService` double-entry Love Pound `1 LP = 100 lp` wallets, contraceptive/clinical shop, founder endowments, earnings, P2P transfers/payment requests, GM grants/stipends/reversals, Phase 4 child support & GDPR export; `ADR-0026`) | `snet-character-sheet`, `snet-frontend` | Tier `2B` (`economy-service`), Tier `2A` (`attr-wallet-balance`) | Phase 3–4 *(Phase 2 `attr-wallet-balance` fallback)* | Planned |
| [`libs/proto/.../gamification/v1/gamification.proto`](../../libs/proto/princesspink/gamification/v1/gamification.proto) | Protobuf `v1` | `gamification-service` (Phase 2 read-only `GamificationReaderService` stub; full `ProgressionService` `ADR-0019`, Codex, Challenges in Phase 3–4) | `snet-character-sheet` | Tier 2 (`gameplay-sheets`) | Phase 2 stub / Phase 3–4 full | **Read-Only Stub Promoted (`libs/proto v0.2.0`, `P2-01` / `#165`)** |
| `princesspink.statistics.v1` + `openapi/edge-science-v1.yaml` | Protobuf + OpenAPI | `stats-ingestor`, `stats-aggregator` (incl. `ResearchChangeRequestService`), 5 `stats-*` calculators, `frontend-science` (`SCIENTIST`-only `/science/*` incl. `/science/guide` & `/science/change-requests*`, `k >= 10`) | `snet-statistics`, `snet-frontend` | Tier 1 (`statistics`) | Phase 4 *(auth actions reserved in `P2-01`)* | Planned |
| `princesspink.eco.v1` | Protobuf `v1` | `eco-orchestrator` (`EnsureTierAwake`, `GetTierStatus`, `GetEcoOverview`, KEDA `ExternalPushScaler`) | `snet-observability` | Tier 0 (Core) | Phase 5 *(events in Phase 1)* | Planned |
| `princesspink.sysadmin.v1` + `openapi/private-sysadmin-v1.yaml` | Protobuf + OpenAPI | `frontend-sysadmin`, `sysadmin-service`, `sysadmin-azcli-runner` Jobs (strictly Private ILB — `404` on public edge) | `snet-sysadmin` | Always-On (`prod`) / `0` idle Jobs | Phase 5 | Planned |

---

## 3. External Edge HTTP & OpenAPI 3.1.0 Standards (Go + Gin)

### 3.1 Strict 6-Page Public Allow-List vs. Default-Deny Login Wall

Per [`ADR-0013`](../architecture/ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0016`](../architecture/ADR-0016-technical-system-administration.md), and [`ADR-0017`](../architecture/ADR-0017-system-setup-and-bootstrap-process.md), `frontend-gateway` enforces a **closed, default-deny public allow-list**. Exactly **six (6) webpages** (plus their exact unauthenticated auth submission actions and immutable `/static/*` theme assets) are reachable without authentication:

| Route Pattern | Access Boundary | Allowed Role(s) | Backing Edge / Backend | Cache Policy & Security Notes |
| :--- | :--- | :--- | :--- | :--- |
| **`/`**, **`/imprint`**, **`/privacy`** | **Public (3 of 6)** | Unauthenticated or any | `frontend-website` → `website-service` | `Cache-Control: public, max-age=60, stale-while-revalidate=300` + strong `ETag`; **zero microservice result widgets**; **zero WebSockets**. |
| **`/auth/sign-in`**, **`/auth/sign-up`**, **`/auth/password-reset`** *(+ `/api/v1/auth/{login,mfa/verify,register,email/verify,password-reset/*}`)* | **Public (3 of 6)** | Unauthenticated | `frontend-gateway` → `user-admin` | **`Cache-Control: private, no-store`**; pre-session double-submit CSRF token (`X-CSRF-Token`); SignUp accepts strictly `PLAYER` \| `SCIENTIST`; email verification completes through `/auth/sign-in` (never adding a 7th public webpage); zero WebSockets. |
| `/eco/status` | **Login Wall** | Any `ACTIVE` role *(scoped to role's allowed tiers)* | `frontend-gateway` → `eco-orchestrator` | Auth + RBAC verified **before** querying `eco-orchestrator` (anti-Denial-of-Wallet); `Cache-Control: private, no-store`. |
| `/portal/status` | **Login Wall** | `PLAYER`, `GAME_MASTER`, `SYSTEM_ADMIN`, `SCIENTIST` | `frontend-website` → `website-service` | Reads Tier 0 cached `website.service_result_snapshots` (never wakes sleeping Eco tiers); `private, no-store`. |
| `/portal/statistics` | **Login Wall** | `PLAYER`, `GAME_MASTER`, `SCIENTIST` | `frontend-website` → `website-service` | High-level `k >= 10` snapshot summary only; `private, no-store`. |
| `/portal/worlds`, `/portal/almanacs`, `/portal/codex` | **Login Wall** | `PLAYER`, `GAME_MASTER` only *(denied `SCIENTIST`, `SYSTEM_ADMIN`)* | `frontend-website` → `website-service` | Strictly opt-in `community_visibility = true` Groups; non-owned lineage nodes redacted to 3 fields. |
| `/pages/:slug` | **Login Wall** | Explicit `website.page_allowed_roles` (`>= 1` role) | `frontend-website` → `website-service` | Custom static pages can never be marked `PUBLIC` (PostgreSQL `CHECK`). |
| `/account/privacy*`, `/api/v1/users/me/privacy/*`, `/api/v1/users/me/email/*` | **Login Wall** *(incl. `PRIVACY_ONLY` scope)* | Any `ACTIVE`, `RESTRICTED`, or `ERASURE_PENDING` user (`PLAYER`, `GAME_MASTER`, `SCIENTIST`, `SYSTEM_ADMIN`) | `frontend-gateway`, `frontend-website` → `user-admin` (`GdprService`, `UserService`) | EU GDPR self-service center ([`ADR-0025`](../architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)): Art. 7 consents, Art. 15/20 JSON exports, Art. 16 email rectification, Art. 17 erasure, Art. 18 restriction, Art. 21 objections; preserves strict 6-page public allow-list; `private, no-store`, CSRF protected. |
| `/account/gm-promotion`, `/api/v1/account/gm-promotions*` | **Login Wall** | `PLAYER` only | `frontend-gateway` → `user-admin` | Peer GM promotion requests (`requester != target_gm`). |
| `/sheets/*`, `/sheets/:id/timeline*`, `/sheets/lineage*`, `/sheets/transfers*`, `/sheets/economy*`, `/sheets/:id/shop`, `/sheets/progression*`, `/portraits/*`, `/api/v1/groups*` | **Login Wall** | `PLAYER`, `GAME_MASTER` *(denied `SCIENTIST`, `SYSTEM_ADMIN`)* | `frontend-sheets`, `portrait-renderer` → `character-registry`, `economy-service` *(Phase 3+)*, `sheet-aggregator`, `gamification-service`, `user-admin` | Strict ownership checks, `REALISTIC_FOG`, 3-field non-owned redaction, head-and-shoulders-only portraits, Life Timeline & CSRF-protected two-step irreversible post-death **Attention Confirmation Dialog** (`ADR-0027`), exact integer Love Pound (`1 LP = 100 lp`) CSRF-protected shop & P2P transfers (`ADR-0026`), `private, no-store`. |
| `/gm/*`, `/gm/promotions`, `/gm/groups/:id/*` *(incl. `/gm/groups/:id/economy*`)* | **Login Wall** | `GAME_MASTER` only *(own managed Group `G`)* | `frontend-gm` → `user-admin`, `sim-clock`, `sim-roleplay`, `character-registry`, `economy-service` *(Phase 3+)*, `gamification-service` | Exclusive in-Group simulation starts, GM RP triggers, Group-isolated Love Pound grants/stipends/reversals (`ADR-0026`), character transfer reversal while `G.status != ARCHIVED`. |
| `/chat/*`, `wss://<host>/chat/ws` | **Login Wall** | `PLAYER`, `GAME_MASTER` only | `frontend-chat` → `chat-service`, `chat-world-registry` | Mandatory paired UI (`ADR-0022`), cookie-only auth, exact `Origin` check, immediate revocation close. |
| `/science/*`, `/api/v1/science/*` | **Login Wall** | **`SCIENTIST` only** *(denied `PLAYER`, `GAME_MASTER`, `SYSTEM_ADMIN`)* | `frontend-science` → `stats-aggregator` + 5 `stats-*` | Read-only de-identified statistics, `k >= 10` suppression, audited aggregate exports, embedded Biology Scientist Guide (`/science/guide`), and Research Change-Request submissions (`/science/change-requests*` — zero runtime mutation). |
| `/admin/website/*`, `/admin/science-requests*`, `/admin/users/*`, `/admin/users/gdpr*`, `/api/v1/admin/users/*` | **Login Wall + MFA** | MFA-verified **`SYSTEM_ADMIN` only** | `frontend-website` → `website-service`, `stats-aggregator`, `user-admin` | Protected editorial CMS, Phase 4 Research Change-Request review triage, initial GM nomination (`active_gm_count == 0`), GM revocation, user banning, and GDPR DSR oversight / offline `BANNED`-user DSR fulfillment (`<= 5 min` fresh MFA step-up, [`ADR-0025`](../architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)). |
| **`/admin/system/*`** | **Private ILB Only** (`snet-sysadmin`) | MFA-verified **`SYSTEM_ADMIN` only** over VPN/Bastion | `frontend-sysadmin` → `sysadmin-service` | **Unconditionally returns `404 Not Found` on public Azure Front Door & `frontend-gateway`** (`ADR-0016`). Fresh `<= 5 min` MFA step-up for Tier H. |
| **`/setup`, `/install`, `/bootstrap`, `/public/*`, `/metrics`** | **FORBIDDEN ON EDGE** | None | Never routed on public ingress | Zero public setup wizard (`ADR-0017`); zero unauthenticated `/public/*` showcases (`ADR-0013`); `/metrics` internal-only (`ADR-0004`). |

**Unauthenticated & Wrong-Role Rejection Semantics:**
- Browser HTML navigations without a valid session receive **`303 See Other`** redirecting to `/auth/sign-in?next=<validated-same-origin-path>` (strictly rejecting protocol-relative or external URLs to prevent open redirects).
- API (`/api/v1/*`), HTMX (`HX-Request: true`), and WebSocket upgrade requests without a valid session receive **`401 Unauthorized`** with RFC 9457 `application/problem+json`.
- Authenticated requests whose role lacks permission receive **`403 Forbidden`** immediately at `frontend-gateway` (and synchronously via `user-admin.AuthorizationService` at the backend) **without triggering Eco Modus wake-ups**.

### 3.2 OpenAPI 3.1.0 Authoring, Versioning, Security & Caching Rules

All HTTP/REST and edge specifications under `docs/api/openapi/` must follow these Open Source & Go standards:

1. **OpenAPI Version & License Header:** Target **OpenAPI `3.1.0`** (aligned with JSON Schema Draft 2020-12), begin every YAML file with `# SPDX-License-Identifier: BSD-3-Clause`, and populate `info.license` (`identifier: BSD-3-Clause`), `info.contact`, `servers`, and `tags`.
2. **Explicit URL Path Versioning:** Version machine-consumed JSON endpoints under `/api/v1/...` (bump to `/api/v2/...` only for breaking payload or behavioral changes while keeping `v1` deprecated during a documented sunset window). Server-rendered HTML/HTMX routes (`/sheets/*`, `/gm/*`, `/science/*`, `/portal/*`) keep stable human-readable paths.
3. **Default-Deny Global Security:** Declare root-level `security` requiring `SessionCookieAuth` + `CsrfTokenHeader` or `BearerEdDSA`. Only the 6 public webpages and unauthenticated auth-submission operations may override `security: []`.
4. **Authentication & Session Hygiene ([`ADR-0010`](../architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md)):**
   - Refresh tokens travel exclusively in `HttpOnly; Secure; SameSite=Strict` cookies with family-based rotation and reuse detection.
   - Short-lived (`10–15 min`) FIPS 204 **`ML-DSA-65`** (with transitional `Ed25519` `EdDSA` JWKS compatibility per [`ADR-0024`](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)) access JWTs carry `kid` in the JOSE header and strictly non-PII payload claims (`sub`, `role`, `sid`, `mfa`, `mfa_at`, `scope`, `jti`, `iss`, `aud`, `iat`, `exp`).
   - State-changing browser requests (`POST`, `PUT`, `PATCH`, `DELETE`) using cookies must validate an `X-CSRF-Token` synchronizer token.
5. **Mandatory Response Headers:**
   - Every `/auth/*` and authenticated response must emit `Cache-Control: private, no-store`, `Vary: Cookie, Authorization`, `X-Correlation-Id` (UUIDv7), and strict `Content-Security-Policy` (forbidding `unsafe-inline` scripts and external CDNs).
   - Propagate W3C Trace Context (`traceparent`, `tracestate`) across `frontend-gateway` → `frontend-*` → gRPC backends ([`ADR-0004`](../architecture/ADR-0004-shared-opentelemetry-observability.md)).
6. **Compulsory Documentation ([`ADR-0014`](../architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)):** Every operation must define a unique camelCase `operationId`, concise `summary`, rich `description` naming required roles and invariants, typed request/response schemas, all expected error responses (`400`, `401`, `403`, `404`, `409`, `412`, `429`, `503`), and synthetic zero-violence/zero-nudity examples.

### 3.3 Standardized Error Responses (RFC 9457 Problem Details)

All JSON error responses across PrincessPink edge services use `Content-Type: application/problem+json` conforming to **RFC 9457** and mapped deterministically from `princesspink.common.v1.ErrorDetail`. Responses **never** include Go stack traces, raw PostgreSQL/SQLite errors, DSNs, internal hostnames, or other users' PII.

```json
{
  "type": "https://princesspink.example/errors/desire-points-satisfied",
  "title": "Character is currently satisfied and unwilling to start intercourse",
  "status": 412,
  "code": "DESIRE_POINTS_SATISFIED",
  "detail": "One or both selected characters currently have 0 Desire Points and cannot start a reproduction simulation.",
  "correlation_id": "0195a3d8-7c10-7b2a-9e4f-8a1b2c3d4e5f",
  "service_version": "0.1.0",
  "field_violations": []
}
```

### 3.4 Identifiers, Timestamps, Pagination & HTTP Status Mapping

- **Identifiers ([`ADR-0007`](../architecture/ADR-0007-shared-uuid-utilities.md)):** All domain resource IDs (`user_id`, `group_id`, `character_id`, `transfer_id`, `request_id`, `correlation_id`) are canonical 36-character lowercase **RFC 9562 UUIDv7** strings. Nil UUIDs (`00000000-0000-0000-0000-000000000000`) are always rejected with `400 Bad Request` / `codes.InvalidArgument`. Security secrets (session IDs/cookies, refresh tokens, invite tokens, password-reset/verification tokens, CSRF tokens) are **never** UUIDs—they use `crypto/rand` tokens of at least 256 bits.
- **Wall-Clock vs. Simulation Time:**
  - Real-world wall-clock timestamps (`created_at`, `expires_at`, `published_at`, 7-day transfer deadlines) use **RFC 3339 UTC** (`2026-12-01T20:15:30Z`).
  - Game Master Group start dates (`sim_start_date`) use explicit **`dd/MM/YYYY`** calendar date format (always starting at **`00:00 h`** in `sim-clock`; represented structurally via `princesspink.common.v1.SimDate` in Protobuf to avoid timezone drift).
- **Cursor Pagination:** All list endpoints use UUIDv7 keyset/cursor pagination (`cursor` + `limit` clamped server-side to `[1, 100]`, returning `page_info: { next_cursor, has_more }`)—never unbounded `OFFSET` scans.
- **Canonical HTTP Status Codes:**

| HTTP Status | Meaning in PrincessPink APIs |
| :---: | :--- |
| `200 OK` | Successful read, update, or synchronous action. |
| `201 Created` | New resource persisted (`register`, `createGroup`, `requestGmPromotion`, `createInvitation`). |
| `202 Accepted` | Accepted asynchronous or anti-enumeration request (`password-reset/request`, long-running SysAdmin Job). |
| `204 No Content` | Successful action with empty body (`logout`). |
| `303 See Other` | Login-wall redirect for unauthenticated browser HTML requests to `/auth/sign-in?next=...`. |
| `400 Bad Request` | Malformed JSON, nil/invalid UUIDv7, invalid `dd/MM/YYYY` date, or schema validation failure. |
| `401 Unauthorized` | Missing, expired, invalid, or revoked (`user.session.revoked`) authentication credentials. |
| `403 Forbidden` | Valid session lacking required role (`SCIENTIST`/`SYSTEM_ADMIN` boundaries), MFA, fresh step-up, or ownership; tampered privileged signup (`REGISTRATION_PRIVILEGE_REJECTED`). |
| `404 Not Found` | Unknown resource, cross-owner hidden resource, or public-edge request to private `/admin/system/*`. |
| `409 Conflict` | Uniqueness or concurrency conflict (duplicate email, open transfer/promotion request, optimistic lock `version` mismatch, active `LIVE_PRIMARY` conflict). |
| `412 Precondition Failed` | Domain gate unmet (`active_gm_count > 0` on initial GM nomination, `0 DP` / refractory lockout, `REPLAY_IMMUTABLE` violation, closed biological window, Group already `ARCHIVED`). |
| `423 Locked` | Account temporarily locked after repeated failed Argon2id logins. |
| `429 Too Many Requests` | Rate limit or anti-hopping cooldown exceeded (includes `Retry-After`). |
| `503 Service Unavailable` | Authenticated Eco Modus on-demand tier currently waking (`Retry-After` + `X-PrincessPink-Eco-State: waking`) or transient downstream outage. |

---

## 4. WebSocket Classification & Contract Rules (`ADR-0022`)

Every WebSocket endpoint in PrincessPink falls strictly into one of two classes defined in [`ADR-0022`](../architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md) and cataloged in [`docs/api/websockets/websocket-contracts-v1.md`](websockets/websocket-contracts-v1.md):

```mermaid
flowchart LR
    Browser["Authenticated User Browser\n(Any Modern Browser)"] -->|"HTTPS + wss:// TLS 1.3\nCookie Auth + Exact Origin"| GW["frontend-gateway\n(Login Wall + RBAC + Eco Gate)"]
    GW -->|"Class A: USER_FACING\nMandatory 1:1 Website/UI Counterpart"| FE["Paired Go + Gin frontend-* UI\n(frontend-chat / sheets / gm / science)"]
    FE -->|"mTLS gRPC / TLS 1.3 NATS"| BE1["Backend Services\n(chat-service, sheet-aggregator, stats-*)"]

    AskSvc["Asking Internal Microservice\n(Private Subnet snet-*)"] -.->|"Class B: INTERNAL_DATA_TRANSFER\nDirect Ownership — NO Website Counterpart\nMandatory Private mTLS wss://"| SrvSvc["Serving Internal Microservice\n(Private Subnet snet-*)"]
```

- **Class A (`USER_FACING`):** **Always** paired 1:1 with a Go + Gin website/UI microservice (`frontend-chat` for `/chat/ws`, plus optional future live push on `frontend-sheets`, `frontend-gm`, `frontend-science`, and private `frontend-sysadmin`) delivering a full browser UI/UX. Zero public WebSockets on the 6 public webpages; zero `?token=` query-string credentials; exact `Origin` anti-CSWSH verification; immediate closure on `user.session.revoked`/`user.banned`/`user.gm_role.revoked`; `503` + `CloseGoingAway (1001)` Eco Modus wake/drain UX.
- **Class B (`INTERNAL_DATA_TRANSFER`):** Used strictly when mTLS gRPC or TLS 1.3 NATS JetStream is unsuitable for internal machine-to-machine streaming. **Never** create a website/UI counterpart or edge ingress route—the **asking microservice** manages the full private-subnet mTLS `wss://` client lifecycle directly (`libs/config` fails fast on plaintext `ws://` in cloud).

See [`docs/api/websockets/websocket-contracts-v1.md`](websockets/websocket-contracts-v1.md) for the complete endpoint registry, close-code table, and Phase 2 `/chat/ws` JSON frame contract.

---

## 5. Internal gRPC & Protocol Buffers Governance (`libs/proto`, `ADR-0005`)

All synchronous internal service-to-service RPCs and asynchronous NATS JetStream event schemas use **Protocol Buffers (`proto3`)** managed by **`buf`** ([`ADR-0005`](../architecture/ADR-0005-shared-grpc-protobuf-contracts.md)).

### 5.1 Protobuf Authoring & Go Best Practices

1. **SPDX Header & File Overview:** Start every `.proto` file with `// SPDX-License-Identifier: BSD-3-Clause` followed by a blank line and a package-purpose doc comment.
2. **Package & `go_package` Naming:**
   - Protobuf package: `princesspink.<domain>.v<major>` matching directory `princesspink/<domain>/v<major>/`.
   - `option go_package`: `"github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/<domain>/v<major>;<domain>v<major>"`.
3. **Identifier Casing (`buf` `STANDARD`):**
   - Files: `lower_snake_case.proto` (`auth.proto`, `governance.proto`).
   - Services: `PascalCase` ending in `Service` (`AuthService`, `RoleGovernanceService`, `GroupService`).
   - RPCs, Messages & Enums: `PascalCase` with standard acronym casing (`Uuid`, `GetJwks`, `VerifyMfa`, `ApproveGmPromotionRequest` — avoiding all-caps message names like `UUID`).
   - Fields: `lower_snake_case` with explicit physical or clinical units where applicable (`height_cm`, `weight_kg`, `breast_volume_ml`, `waking_heart_rate_bpm`, `refractory_period_minutes`, `tick_rate_sim_years_per_24h`).
   - Enum values: `UPPER_SNAKE_CASE` prefixed with the enum name and always starting with `<ENUM_NAME>_UNSPECIFIED = 0`.
4. **Dedicated Request/Response Messages:** Every RPC `Foo` uses unique top-level `FooRequest` and `FooResponse` messages (never reusing `google.protobuf.Empty` or sharing a request type across RPCs) so fields can always be added non-breakingly.
5. **Presence, Nullability & Generated Go Idioms:**
   - Use proto3 `optional` for nullable/absent scalar or message fields (`optional princesspink.common.v1.Uuid group_id`, `optional google.protobuf.Timestamp lifted_at`) so Go distinguishes unset from zero values.
   - Always access Protobuf fields in Go using generated getters (`req.GetGroupId()`, enforced by `protogetter` in root [`.golangci.yml`](../../.golangci.yml)) to prevent nil-pointer dereferences.
   - Include `service_version` on responses and `correlation_id` (or `ActorContext`) on requests for end-to-end observability.

### 5.2 `buf` Linting (`STANDARD` + `COMMENTS`), Breaking Detection & Versioning

Per [`ADR-0005`](../architecture/ADR-0005-shared-grpc-protobuf-contracts.md) and [`ADR-0014`](../architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`libs/proto/buf.yaml`](../../libs/proto/buf.yaml) enforces:

- **`lint.use: [STANDARD, COMMENTS]`:** Requires leading comments on **every** `service`, `rpc`, `message`, `field`, `enum`, `enum value`, and `oneof`, plus canonical naming and directory alignment.
- **`breaking.use: [FILE]`:** CI (`make proto-breaking`) compares pull requests against `main` and fails on any wire-incompatible or Go-source-incompatible change inside an existing major version (`v1`).
- **Additive Evolution & Deprecation Policy:**
  - Within `v1`, only **additive** changes are permitted (new RPCs, new optional fields, new enum values handled gracefully by default branches).
  - Never change a field's number, wire type, or semantic meaning; when retiring a field, mark both its number and name `reserved` (`reserved 7; reserved "legacy_field";`).
  - Deprecate obsolete fields/RPCs with `[deprecated = true]` and a doc comment `// Deprecated: Use <Replacement> instead.` before removing them in a new major package (`v2`).
  - Generated Go bindings (`libs/proto/gen/go/`) are **committed to Git** in Phase 1+ and verified clean in CI so standard `go build` / `go test` work without installing `buf` or `protoc`.

### 5.3 Domain & Security Invariants Encoded Structurally in Contracts

PrincessPink encodes critical safety and security invariants **directly into contract types** so illegal states cannot compile:

| Architectural Invariant | Structural Contract Enforcement | Governing Spec |
| :--- | :--- | :--- |
| **SignUp strictly `PLAYER` \| `SCIENTIST`** | `RegistrationRole` enum contains **only** `PLAYER` and `SCIENTIST`; `GAME_MASTER` and `SYSTEM_ADMIN` do not exist in the registration schema. | [`ADR-0010`](../architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md), [`auth.proto`](../../libs/proto/princesspink/useradmin/v1/auth.proto) |
| **No generic `UpdateUserRole` bypass** | `UserService` intentionally omits `UpdateUserRole`; every role change and ban routes through typed `RoleGovernanceService` RPCs (`ApproveGmPromotionRequest`, `NominateInitialGameMaster`, `RevokeGameMasterRole`, `BanUser`). | [`ADR-0010`](../architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md), [`governance.proto`](../../libs/proto/princesspink/useradmin/v1/governance.proto) |
| **Strict 2-character reproduction (`1 MALE + 1 FEMALE`, never >2)** | `AuthorizeSimulationStartRequest` and [`ValidateSimulationPairAndTimelinesRequest`](../../libs/proto/princesspink/character/v1/registry.proto) use **two scalar UUID fields** (`male_character_id`, `female_character_id`)—never a `repeated` participant array. | [`Concept.md`](../Concept.md) §2.10, [`group.proto`](../../libs/proto/princesspink/useradmin/v1/group.proto), [`registry.proto`](../../libs/proto/princesspink/character/v1/registry.proto) |
| **Cross-owner 3-field lineage redaction** | `character-registry.LineageService` projects every relative via compile-time `oneof node { OwnedLineageNode owned = 1; RedactedLineageNode redacted = 2; }` where `RedactedLineageNode` contains **exclusively** `(uuid, name, date_of_birth)`. | [`Concept.md`](../Concept.md) §2.12, [`lineage.proto`](../../libs/proto/princesspink/character/v1/lineage.proto) |
| **Portrait head-and-shoulders isolation** | [`PortraitRendererService`](../../libs/proto/princesspink/character/v1/portrait.proto) and [`PortraitTraitVector`](../../libs/proto/princesspink/attribute/v1/attribute.proto) structurally omit all `CHARACTER_BREAST_PROFILE` and below-shoulder anatomy fields. | [`ADR-0021`](../architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md), [`portrait.proto`](../../libs/proto/princesspink/character/v1/portrait.proto), [`attribute.proto`](../../libs/proto/princesspink/attribute/v1/attribute.proto) |
| **Zero-DP satiety & male zero-erection lock** | [`DesirePointsSnapshot`](../../libs/proto/princesspink/character/v1/types.proto) (`EvaluateDesireState`, `attr-desire-points`) exposes explicit `willing_to_start_intercourse` and male `erection_achievable` booleans blocking intercourse unconditionally at `0 DP` / refractory lockout (never bypassed by `VIAGRA`). | [`ADR-0020`](../architecture/ADR-0020-character-desire-points-and-biological-recovery.md), [`types.proto`](../../libs/proto/princesspink/character/v1/types.proto) |
| **Uniform `attr-*` fan-out contract** | Every `attr-*` microservice implements [`princesspink.attribute.v1.AttributeCalculatorService`](../../libs/proto/princesspink/attribute/v1/attribute.proto) (`rpc Calculate(CalculateRequest) returns (CalculateResponse)`) for bounded `errgroup` fan-out with graceful degradation. | [`Concept.md`](../Concept.md) §4.3, [`attribute.proto`](../../libs/proto/princesspink/attribute/v1/attribute.proto) |
| **k-Anonymity & non-mutating scientific change proposals** | Phase 4 `princesspink.statistics.v1` responses carry `k_threshold` (`>= 10`), `suppressed_cell_count`, and explicit `suppressed: true` cell flags with zero raw UUIDs or PII; `ResearchChangeRequestService` requires `identifier_type`/`citation_identifier` literature citations and transitions strictly through maintainer-reviewed release versions without mutating live cohorts. | [`ADR-0015`](../architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`BIOLOGY_SCIENTIST_GUIDE.md`](../BIOLOGY_SCIENTIST_GUIDE.md) |
| **Closed Technical SysAdmin Action Catalog** | Phase 5 `princesspink.sysadmin.v1` accepts strictly a compile-time `PredefinedActionId` enum + typed `oneof` parameters—never free-text shell, `kubectl`, or raw SQL strings. | [`ADR-0016`](../architecture/ADR-0016-technical-system-administration.md) |
| **EU GDPR Data Minimization, Unbundled Consent & `PRIVACY_ONLY` Confinement** | `RegisterRequest` captures boolean age-threshold attestation (zero real birthdates) and unbundled optional `ConsentPurpose` selections defaulting to `false`; `SESSION_SCOPE_PRIVACY_ONLY` confines `RESTRICTED`/`ERASURE_PENDING` accounts strictly to `AUTHORIZATION_ACTION_GDPR_SELF_SERVICE`; `user.gdpr.*` events carry zero raw PII. | [`ADR-0025`](../architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md) *(Wave 1C `P1-22`)* |
| **Exact Integer Love Pennies & Zero-Sum Double-Entry Economy** | Phase 3 `princesspink.economy.v1` represents every price, balance, wage, transfer, and child-support obligation strictly as `int64 *_pennies` (`1 Love Pound = 100 Love pennies`, zero `float`/`double` monetary fields), requires explicit `idempotency_key` on all mutations, separates `IN_GROUP` vs. `PERSONAL` scopes structurally, and exposes zero real-money or biological-buff RPCs. | [`ADR-0026`](../architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md) *(Phase 3)* |
| **Fractioned Life Segments, Pure Gap Projection & Irreversible Post-Death Decision** | `libs/proto v0.2.8` (`P2-73`) adds `LifeSegment`/`LifeGap`, `CharacterStateSnapshot.is_projected_unsimulated = 23`, `GetCharacterLifeTimeline`, and `RecordPostDeathGapDecision` requiring `acknowledged_irreversible = true` + owning-Player actor (`LOCK_LIFE_FINAL` \| `ALLOW_GAP_SIMULATION`; DB trigger permanently forbids modification once set), while keeping `PLAYER_STANDALONE` fixed-`T_sim` non-aging and holding `PENDING` characters out of unsimulated gaps. | [`ADR-0027`](../architecture/ADR-0027-fractioned-character-life-segments-and-standalone-timeline-semantics.md) *(Phase 2 `P2-73`)* |

### 5.4 gRPC Transport Security (mTLS), Metadata, Deadlines & Status Mapping

Every gRPC server and client created through `libs/proto/grpcutil` enforces:

1. **Mandatory Cloud Post-Quantum mTLS ([`ADR-0012`](../architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0024`](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)):** In `dev`, `staging`, and `prod`, `libs/config` fails fast if `insecure.NewCredentials()`, plaintext TLS, or classical-only fallback (`TLS_PQ_REQUIRED=false`) is configured. All intra-subnet and cross-subnet gRPC hops authenticate mutually via **Post-Quantum Hybrid TLS 1.3** (`SecP384r1MLKEM1024`, `X25519MLKEM768`, `ML-DSA-65`/`ML-DSA-87` internal PKI).
2. **Mandatory Deadlines & Interceptors:** Every outbound gRPC client call must attach a bounded `context.Context` deadline (`200 ms–2 s` for sheet/auth reads; `5 s–15 s` for heavy simulation/export RPCs). `grpcutil` chains OpenTelemetry (`otelgrpc`), `libs/logging` context propagation, panic recovery, and Prometheus low-cardinality metrics automatically.
3. **Standard gRPC Metadata Keys:** `x-correlation-id` (UUIDv7), `x-service-version` (SemVer), `traceparent`, and `tracestate`. Never place emails, passwords, MFA secrets, or raw refresh tokens in gRPC metadata.
4. **Standard gRPC Health Protocol:** Every gRPC server registers `grpc.health.v1.Health` alongside HTTP `/healthz` and `/readyz` probes.
5. **Canonical gRPC Status Code → HTTP Status Code Mapping:**

| gRPC `codes.*` | HTTP Edge Status | Typical PrincessPink Usage |
| :--- | :---: | :--- |
| `codes.OK` | `200` / `201` / `204` | Operation succeeded. |
| `codes.InvalidArgument` | `400 Bad Request` | Invalid UUIDv7, malformed `SimDate`, out-of-range parameters, invalid `RegistrationRole`. |
| `codes.Unauthenticated` | `401 Unauthorized` | Invalid/expired JWT, bad Argon2id credentials, revoked session, invalid MFA code. |
| `codes.PermissionDenied` | `403 Forbidden` | Wrong RBAC role, missing MFA / stale Tier H step-up, non-owner/non-GM scope violation, `BANNED` account. |
| `codes.NotFound` | `404 Not Found` | Entity does not exist or hidden by cross-owner isolation. |
| `codes.AlreadyExists` | `409 Conflict` | Duplicate email, duplicate pending GM promotion or character transfer, already-joined Group. |
| `codes.Aborted` | `409 Conflict` | Optimistic lock (`version`) mismatch, serialization conflict, or active `sysadmin.action_locks` contention. |
| `codes.FailedPrecondition` | `412 Precondition Failed` | `BOOTSTRAP_REPLAY_REJECTED`, `active_gm_count > 0`, `0 DP` / refractory lockout, `REPLAY_IMMUTABLE` edit attempt, Group `ARCHIVED`. |
| `codes.ResourceExhausted` | `429 Too Many Requests` | Rate limit, roster quota, or anti-hopping cooldown exceeded. |
| `codes.Unavailable` | `503 Service Unavailable` | Eco Modus waking tier or transient dependency outage. |
| `codes.DeadlineExceeded` | `504 Gateway Timeout` | Per-RPC deadline expired (degraded gracefully on non-critical fan-out attributes). |

---

## 6. Asynchronous NATS JetStream Event Contracts & Transactional Outbox

All asynchronous cross-service state changes are serialized inside [`princesspink.common.v1.EventEnvelope`](../../libs/proto/princesspink/common/v1/common.proto), persisted atomically as AEAD-sealed `payload_enc` (`ppenc1`, [`ADR-0024`](../architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)) in the producer's PostgreSQL 19+ `<schema>.outbox_events` table in the same transaction as the domain mutation, and relayed onto encrypted **NATS JetStream** streams (`snet-messaging`, Post-Quantum Hybrid TLS 1.3 / mTLS + AES-256 JetStream disk encryption).

- **At-Least-Once Idempotent Delivery:** Every consumer deduplicates on `EventEnvelope.event_id` (UUIDv7) using a dedicated idempotency table (for example, `stats.ingested_events` or `gamification.xp_ledger.idempotency_key`).
- **Eco Modus Sleep Safety ([`ADR-0018`](../architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)):** Durable pull consumers (`DeliverAll`, `AckExplicit`) are pre-registered during Stage 6 Setup ([`ADR-0017`](../architecture/ADR-0017-system-setup-and-bootstrap-process.md)) with `MaxAge >= 14 days` so sleeping tiers (`statistics`, `gameplay-sheets`, `simulation`) resume with zero lost domain facts.
- **Strict Zero-PII Event Payloads:** Domain events carry UUIDv7 IDs and domain classifications only—never user emails, password hashes, MFA secrets, or raw chat message text.

### Canonical NATS JetStream Stream & Subject Catalog

| JetStream Stream | Subject Pattern(s) | Producer(s) | Primary Consumers | Key Phase 1–5 Subjects |
| :--- | :--- | :--- | :--- | :--- |
| **`USERS_GOVERNANCE`** | `system.>`, `user.>`, `group.>`, `eco.>` | `user-admin`, `eco-orchestrator` | `frontend-gateway`, `frontend-*`, `eco-orchestrator`, `sim-clock`, `character-registry`, `economy-service`, `gamification-service`, `chat-service` | `system.bootstrap.completed` (`#82`), `user.registered`, `user.profile.rectified` / `user.consent.updated` / `user.gdpr.{export.requested,processing_restricted,processing_restriction_lifted,erasure.requested,erasure.cancelled,erasure.completed,objection.submitted,request.resolved}` (`ADR-0025`), `user.session.prewarming` / `started` / `ended` (`#83`), `user.session.revoked` / `user.banned` / `user.unbanned` / `user.gm_promotion.*` / `user.gm_role.revoked` (`#81`), `eco.config.updated` (`#83`), `group.{created,started,paused_no_gm,gm_reassigned,archived,config.updated,member.*,character.selected,npc.activated}` |
| **`WEBSITE_EVENTS`** | `website.>` | `website-service` | `frontend-website` | `website.page.published`, `website.page.rolled_back`, `website.service_results.refreshed` |
| **`CHAT_WORLD`** / **`CHAT_GROUP`** / **`CHAT_DM`** | `chat.world.<server_id>`, `chat.group.<group_id>`, `chat.dm.<dm_user_low_id>.<dm_user_high_id>`, `chat.world_server.>` | `chat-service`, `chat-world-registry` | `frontend-chat`, `website-service` *(status metadata only)* | Real-time chat fan-out (never logged or ingested by `stats-ingestor`), `chat.world_server.status_changed` |
| **`SIMULATION_LIFECYCLE`** | `sim.>`, `character.>`, `roleplay.>` | `sim-*`, `character-registry` | `sim-*`, `sheet-aggregator`, `economy-service`, `gamification-service`, `stats-ingestor` *(de-identifying ACL)*, `eco-orchestrator` (`sim.clock.activity_changed`) | `sim.tick.advanced`, `sim.clock.{started,stopped,resumed,config.updated,activity_changed}`, `sim.character.{generated,born,deceased}`, `sim.conception.occurred`, `sim.gamete_surface.matched`, `sim.prenatal_loss.occurred`, `sim.desire.depleted`, `character.{history.appended,segment.sealed,post_death_decision.recorded,life.completed,ownership.*,transfer.*,breast.updated,desire.updated}`, `roleplay.{event.triggered,check.resolved}` |
| **`ECONOMY_EVENTS`** *(Phase 3)* | `economy.>` | `economy-service` | `sheet-aggregator`, `frontend-sheets`, `frontend-gm` *(strictly isolated from `stats-ingestor`)* | `economy.wallet.credited`, `economy.item.purchased`, `economy.subscription.lapsed_insufficient_funds`, `economy.transfer.{completed,reverted}`, `economy.gm_grant.issued`, `economy.child_support.{settled,arrears_updated}` (`ADR-0026`) |
| **`STATISTICS_EVENTS`** | `stats.>` | `stats-ingestor`, `stats-aggregator` | `frontend-science`, `frontend-website`, `website-service` | `stats.snapshot.refreshed`, `stats.export.completed`, `stats.change_request.{submitted,reviewed,implemented}` |
| **`SYSADMIN_EVENTS`** | `sysadmin.>` | `sysadmin-service` | `frontend-sysadmin`, observability alerting | `sysadmin.action.{requested,completed,failed}`, `sysadmin.maintenance.toggled` |
| **`ECO_STATE` (KV Bucket)** | Tier status keys | `eco-orchestrator` | `frontend-gateway`, `sysadmin-service` | Ephemeral tier state cache (`SLEEPING`..`READY`), zero PII |

---

## 7. Setup, Bootstrap & Internal Operational Endpoints

1. **Zero Unauthenticated Setup Surface ([`ADR-0017`](../architecture/ADR-0017-system-setup-and-bootstrap-process.md)):** PrincessPink never exposes `/setup`, `/install`, or `/bootstrap` on the web edge. Initial provisioning runs via namespace-scoped, pure-Go Linux `migrate` and `bootstrap` Kubernetes Jobs inside each service's private subnet using `<schema>_migrator` credentials. `user-admin bootstrap` invokes sealed `RoleGovernanceService.BootstrapSystemAdmin`, irreversibly locking `user_admin.system_state (id = 1)` and emitting `system.bootstrap.completed`.
2. **First-Login `SYSTEM_ADMIN` Onboarding Ceremony:** Until the bootstrapped `SYSTEM_ADMIN` rotates the temporary password (`POST /api/v1/auth/password`) and enrolls MFA (`POST /api/v1/users/me/mfa/totp/enroll` + `confirm` or WebAuthn), `user-admin` confines the session strictly to `SESSION_SCOPE_BOOTSTRAP_ONBOARDING_ONLY`.
3. **Internal Operational Port (`:9090` — Never Publicly Routed, [`ADR-0004`](../architecture/ADR-0004-shared-opentelemetry-observability.md), [`ADR-0018`](../architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)):** Every microservice exposes:
   - `GET /healthz` — Liveness probe (process responsive; zero external DB calls).
   - `GET /readyz` — Fast readiness probe (PostgreSQL/NATS/SQLite SHA-384 checks; flips immediately to `503` on `SIGTERM` for graceful drain and supports `startupProbe` `periodSeconds: 1` for Eco Modus fast wake).
   - `GET /metrics` — Prometheus exposition over internal TLS 1.3 / mTLS using `princesspink_<domain>_<metric>_<unit>` naming with strictly low-cardinality labels (zero `user_uuid`, `character_uuid`, or `group_id` labels).

---

## 8. Validation Workflow & API Contract Pull Request Checklist

All contract linting, code generation, and Go builds run strictly in a **Linux execution environment** (`linux/amd64` or `linux/arm64`, [`ADR-0023`](../architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md)) via the root [`Makefile`](../../Makefile) ([`ADR-0008`](../architecture/ADR-0008-multi-module-makefile-build-automation.md)):

```bash
# 1. Install pinned Go developer tools (goimports, golangci-lint v2, gosec, govulncheck, buf)
make tools

# 2. Validate OpenAPI 3.1.0 YAML syntax locally using Go-native tooling (e.g. vacuum or yq, ADR-0011)
yq '.' docs/api/openapi/edge-auth-groups-v1.yaml > /dev/null

# 3. Validate Protobuf contracts and generated stubs under libs/proto/
make proto-lint      # Enforce buf STANDARD + COMMENTS across libs/proto/
make proto-breaking  # Enforce backward compatibility against main
make proto-gen       # Regenerate Go Protobuf/gRPC bindings under libs/proto/gen/go/
make proto-gen-check # Verify zero uncommitted diffs under libs/proto/gen/go/
make check           # Full CI gate: fmt-check, goimports-check, vet, lint (.golangci.yml), gosec, test-gate, vuln
make doc             # Render Go package docs & verify runnable Example* tests
make qodana          # Optional JetBrains Qodana Go static analysis (qodana.yaml)
```

### Mandatory Pull Request Review Checklist for API Contract Changes

Before opening a pull request that adds or modifies an API contract, verify every item:

- [ ] **Content & Safety Policy:** Zero violence, zero gore, zero nudity, zero explicit text, and zero portrait exposure of breast-size attributes across all paths, schemas, comments, and examples.
- [ ] **6-Page Public Allow-List & RBAC:** No 7th public webpage added; default-deny login wall, explicit RBAC roles, `Cache-Control: private, no-store`, and `SYSTEM_ADMIN` single-role exclusivity preserved; `/admin/system/*` strictly absent from public-edge OpenAPI specs.
- [ ] **WebSocket Classification (`ADR-0022`):** Any new WebSocket is registered in [`websockets/websocket-contracts-v1.md`](websockets/websocket-contracts-v1.md) as either `USER_FACING` (paired 1:1 with a Go + Gin `frontend-*` UI, cookie-only auth, exact `Origin` check, zero public-page sockets) or `INTERNAL_DATA_TRANSFER` (direct asking-microservice private mTLS, zero website counterpart).
- [ ] **Protobuf & Documentation Standards (`ADR-0005`, `ADR-0014`):** SPDX BSD-3-Clause header present; `buf` `STANDARD` + `COMMENTS` clean (every service, RPC, message, field, enum, enum value, and oneof documented; `*_UNSPECIFIED = 0`; unique `<Rpc>Request`/`<Rpc>Response`; PascalCase acronyms like `Uuid`); additive-only within `v1` with `reserved` tags for retired fields; OpenAPI `operationId`, `summary`, `description`, `security`, headers, and RFC 9457 error responses complete.
- [ ] **Identifiers, Privacy & Observability:** RFC 9562 UUIDv7 for domain IDs (`crypto/rand` ≥256-bit for secrets), zero PII in JWTs/events/metrics, `service_version` + `correlation_id` present, `k >= 10` disclosure metadata on statistics APIs, and Eco Modus login-wall-before-wake semantics preserved.
- [ ] **Synchronized Documentation:** `docs/api/README.md`, relevant service `README.md`, and affected ADRs or `docs/domain/data-models.md` updated atomically in the same PR.
