# ADR-0005: Shared gRPC & Protocol Buffers Contracts (`libs/proto`)

- **Status:** Accepted
- **Date:** 2026-11-22
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/Concept.md`](../Concept.md), [`docs/SETUP.md`](../SETUP.md), [`README.md`](../../README.md), [`Makefile`](../../Makefile), [`ADR-0002`](ADR-0002-world-chat-microservices-and-server-selection.md), [`ADR-0004`](ADR-0004-shared-opentelemetry-observability.md), [`ADR-0008`](ADR-0008-multi-module-makefile-build-automation.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0014`](ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0015`](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0016`](ADR-0016-technical-system-administration.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0019`](ADR-0019-player-experience-and-add-class-level-system.md), [`ADR-0020`](ADR-0020-character-desire-points-and-biological-recovery.md), [`ADR-0021`](ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md), [`ADR-0022`](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md), [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`ADR-0025`](ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)

---

## Context

PrincessPink's microservices rely heavily on low-latency, strongly typed synchronous internal RPCs (Concept §3.4 & §4.3):

- **High Fan-Out Character Sheet Aggregation:** `sheet-aggregator` invokes `character-registry` and 15+ dedicated `attr-*` microservices concurrently via Go `errgroup` with strict per-call deadlines.
- **Authorization, Sign-Up Governance & Group Rules:** `frontend-gateway`, `website-service`, `stats-aggregator`, `sheet-aggregator`, `character-registry`, `sim-roleplay`, `gamification-service`, and `chat-service` query `user-admin` to verify 4-role RBAC (`PLAYER` / `GAME_MASTER` / `SYSTEM_ADMIN` / `SCIENTIST`, including typed `RegistrationRole` [`PLAYER` | `SCIENTIST` only] on `AuthService.Register`, invariant-enforcing `RoleGovernanceService` RPCs for peer GM promotion, `active_gm_count == 0` initial GM nomination, GM-role revocation, user banning/unbanning, and setup-only `BootstrapSystemAdmin`, mandatory MFA and hard single-role exclusivity for `SYSTEM_ADMIN`, and strict read-only non-gameplay confinement for `SCIENTIST` per [ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md) and [ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)), single-character-per-group selections (including point-in-time era liveness), owning-Player vs. GM unowned-NPC activation (`ActivateGroupNpc`), logged-in Player lineage and family-tree authorization (`LINEAGE_READ_OWNED` / `LINEAGE_READ_GROUP`, Concept §2.12), asynchronous Player-to-Player character transfers (`CHARACTER_TRANSFER_*` authorization, `TransferGroupCharacterSeat`, and synchronous `G.status != ARCHIVED` managing-GM verification on reversal; Concept §2.11), simulation-start authorization (`AuthorizeSimulationStart`: GM-only inside Groups; mutual-owner off-group `PLAYER_STANDALONE` strictly outside all Group membership timelines of both characters; unconditionally denied for `SCIENTIST` and `SYSTEM_ADMIN`; simultaneously alive & fertile; strictly `1 MALE + 1 FEMALE` via two scalar UUID fields—never a repeated participant array or >2 characters; Concept §2.10), GM-only role-play event authorization (including `FEMALE_ORGASM` [`CLITORAL` | `VAGINAL`], `ACCIDENTAL_PREMATURE_EJACULATION`, `BROKEN_CONDOM`, `FORGOTTEN_CONTRACEPTION_PILL`, `TIMED_FERTILE_WINDOW_ENCOUNTER`), `REPLAY_IMMUTABLE` user/manual write denial (while `character-registry` scopes engine-internal pregnancy-driven maternal writes during validated reappearance pregnancies), atomic `ClaimNpcOwnership`, and child ownership rules.
- **Static Website & Authenticated Service Results Portal ([ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)):** `frontend-website` calls `website-service` (`GetPublishedPage`, `ListPages`, `SavePageDraft`, `PublishPageRevision`, `RollbackPageRevision`, `GetPortalShowcaseData`); `website-service` restricts unauthenticated reads strictly to the 3 public static pages (`landing`, `imprint`, `privacy`—part of the strict 6-page public allow-list alongside Sign In, SignUp, and Password Reset), verifies authentication and RBAC role permissions synchronously via `user-admin` for `/pages/:slug`, `/portal/*`, and `/admin/website/*`, and fans out over read-only summary RPCs to `chat-world-registry`, `gamification-service`, and `stats-aggregator` to render authenticated service results natively without external CMS tools.
- **Scientific Biology Statistics & Research Observatory ([ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)):** `frontend-science` calls `stats-aggregator` (`GetObservatoryOverview`, `GetDemographicsStatistics`, `GetGeneticsStatistics`, `GetReproductionStatistics`, `GetObstetricsStatistics`, `GetPhysiologyStatistics`, `ExportAggregateDataset`); `stats-aggregator` synchronously verifies `role == SCIENTIST` via `user-admin`, fans out concurrently to `stats-demographics`, `stats-genetics`, `stats-reproduction`, `stats-obstetrics`, and `stats-physiology` over mTLS gRPC, enforces k-anonymity (`k >= 10`) small-cell suppression, and exposes a restricted overview summary RPC to `website-service`.
- **Real-Time Chat Control & Streaming:** `frontend-chat`, `chat-service`, and `chat-world-registry` exchange World Chat Server listings, occupancy heartbeats, `SwitchWorldServer` commands, and message streams ([ADR-0002](ADR-0002-world-chat-microservices-and-server-selection.md)).
- **Direct Simulation, Role-Play, Gamification & Temporal History Queries:** Synchronous RPCs to `character-registry` (`GetCharacterStateAtSimTick`, `ValidateFemaleBiologicalWindow`, `ValidateSimulationPairAndTimelines`, `ClaimNpcOwnership`, `ActivateGroupNpc`, `CharacterTransferService`: `PreviewCharacterTransfer`, `CreateCharacterTransfer`, `ProlongCharacterTransfer`, `AcceptCharacterTransfer`, `DeclineCharacterTransfer`, `CancelCharacterTransfer`, `RevertCharacterTransfer`, `GetCharacterTransfer`, `ListCharacterTransfers`, `SealGroupTransfersIrreversible`, and **`LineageService`**: `GetCharacterLineageTree`, `ListCharacterChildren`, `ListPlayerLineageRoots` using compile-time `oneof view { OwnedLineageNode; RedactedLineageNode }` enforcing strictly 3 fields `(character_uuid, name, date_of_birth)` on non-owned relatives per Concept §2.12), `sim-character-generator` (`GenerateCharacter`, `GenerateCohort`), `sim-roleplay` (`StartReproductionSimulation`, `PreviewSimulationEligibility`, `TriggerGmRoleplayEvent`, `PreviewRoleplayEventPreconditions`, `ResolveTabletopCheck`—using strictly two scalar fields `male_character_id` and `female_character_id` on every simulation-starting request), `gamification-service` (`GetDynastyChronicle`, `GetGeneticCodex`, `GetGroupChallenges`, `GenerateDynastyAlmanac`, and **`ProgressionService`** per [ADR-0019](ADR-0019-player-experience-and-add-class-level-system.md): `GetPlayerProgression`, `SelectPrimaryClass`, `UpdateCosmeticLoadout`, `ListPlayerXpLedger`, `GetCharacterXpContribution`, `GetPlayerCapacityQuotas`, `ManageGmCampaignPresets`), `sim-dna` (`SynthesizeFounderGenome`), `sim-prenatal-loss`, `sim-birth-date`, `sim-egg-selection`, `sim-menarche`, and `sim-mortality`.

Because every microservice is independently versioned and deployed (Concept §3.5), internal API contracts must enforce strict backward compatibility, prevent accidental breaking changes, and minimize boilerplate across 25+ Go services.

---

## Decision

PrincessPink centralizes all internal gRPC and Protocol Buffers schemas, generated Go bindings, and shared gRPC transport helpers in a dedicated Go module **`libs/proto`**, managed and validated with **`buf`**.

### 1. Schema Layout & Package Versioning

Protobuf source definitions live under `libs/proto/` organized by bounded domain and explicit major API version (`v1`, `v2`, ...):

```text
libs/proto/
├── go.mod
├── buf.yaml
├── buf.gen.yaml
├── princesspink/
│   ├── common/v1/          # Shared types: UUID, SimTick, ServiceVersion, ErrorDetail, PaginationCursor
│   ├── attribute/v1/       # Standardized AttributeCalculator (CalculateRequest / CalculateResponse)
│   ├── useradmin/v1/       # Auth (PLAYER/SCIENTIST RegistrationRole, Art. 7/8 consents), UserService (incl. Art. 16 email rectification), GdprService (ADR-0025 Art. 7-21 DSRs, Wave 1C P1-22), RoleGovernanceService, EcoPolicyService, 4-role RBAC & Group membership checks
│   ├── website/v1/         # website-service static page publishing, public-scope lock, immutable revisions, rollback & authenticated portal service results
│   ├── statistics/v1/      # stats-aggregator & stats-* biology-research query, k-anonymized aggregation & aggregate export contracts (ADR-0015)
│   ├── character/v1/       # character-registry (incl. CharacterTransferService & LineageService oneof redaction) & sheet-aggregator contracts
│   ├── gamification/v1/    # gamification-service Chronicle, Codex, Challenges, Almanacs & ProgressionService (AD&D Player Class Levels, ADR-0019)
│   ├── chat/v1/            # chat-service & chat-world-registry (ListWorldServers, SwitchWorldServer, SendMessage)
│   ├── simulation/v1/      # Synchronous sim-* RPCs & shared domain event envelope schemas
│   ├── eco/v1/             # eco-orchestrator EnsureTierAwake, GetTierStatus, GetEcoOverview & EcoPolicyService contracts (ADR-0018)
│   └── sysadmin/v1/        # frontend-sysadmin & sysadmin-service closed Predefined Action Catalog, execution status & audit contracts (ADR-0016)
├── gen/go/                 # Generated Go Protobuf & gRPC stubs (committed and verified in CI)
└── grpcutil/               # Shared gRPC server/client builders, interceptors, health & deadline helpers
```

- **Standardized Attribute Contract (`princesspink.attribute.v1`):** Implements the uniform `AttributeCalculator.Calculate(CalculateRequest) returns (CalculateResponse)` RPC defined in Concept §4.3, carrying `schema_version` and `service_version` on every response.
- **Domain Event Payloads:** Canonical asynchronous event payloads published on NATS JetStream (e.g., `system.bootstrap.completed`, `user.registered`, `user.profile.rectified`, `user.consent.updated`, `user.gdpr.export.requested`, `user.gdpr.processing_restricted`, `user.gdpr.processing_restriction_lifted`, `user.gdpr.erasure.requested`, `user.gdpr.erasure.cancelled`, `user.gdpr.erasure.completed`, `user.gdpr.objection.submitted`, `user.gdpr.request.resolved`, `user.session.prewarming`, `user.session.started`, `user.session.ended`, `user.gm_promotion.requested`, `user.gm_promotion.approved`, `user.gm_promotion.rejected`, `user.gm.initial_nominated`, `user.gm_role.revoked`, `user.role.updated`, `user.banned`, `user.unbanned`, `user.session.revoked`, `eco.config.updated`, `eco.tier.state_changed`, `sysadmin.action.requested`, `sysadmin.action.completed`, `sysadmin.action.failed`, `sysadmin.maintenance.toggled`, `group.paused_no_gm`, `group.gm_reassigned`, `sim.clock.activity_changed`, `sim.tick.advanced`, `sim.run.started`, `sim.run.completed`, `sim.character.generated`, `sim.gamete_surface.matched`, `sim.conception.occurred`, `sim.dna.calculated`, `sim.desire.depleted`, `character.desire.updated`, `character.breast.updated`, `character.history.appended`, `character.life.completed`, `character.reappearance.activated`, `character.ownership.claimed`, `character.transfer.created`, `character.transfer.prolonged`, `character.transfer.completed`, `character.transfer.declined`, `character.transfer.cancelled`, `character.transfer.expired`, `character.transfer.reverted`, `character.transfer.sealed_irreversible`, `roleplay.event.triggered`, `roleplay.encounter.started`, `roleplay.orgasm.recorded`, `roleplay.contraception.lapsed`, `roleplay.check.resolved`, `gamification.milestone.unlocked`, `gamification.codex.discovered`, `gamification.challenge.updated`, `gamification.xp.awarded`, `gamification.level.up`, `gamification.reward.unlocked`, `website.page.published`, `website.page.rolled_back`, `website.service_results.refreshed`, `stats.snapshot.refreshed`) are also defined in `libs/proto` as Protobuf messages (serialized as Protobuf binary or ProtoJSON) so async schemas benefit from the same linting and breaking-change guarantees.

### 2. Code Generation & Compatibility Governance (`buf`)

- **Tooling:** Managed via `buf` (`make proto-lint`, `make proto-breaking`, `make proto-gen`, `make proto-gen-check` in `Makefile`; [ADR-0008](ADR-0008-multi-module-makefile-build-automation.md)).
- **Linting (`buf lint`):** Enforces `STANDARD` lint rules (package directory matching, `PascalCase` messages/RPCs, `snake_case` fields, versioned packages, `Request`/`Response` suffixes) **plus the `COMMENTS` category** (`COMMENT_SERVICE`, `COMMENT_RPC`, `COMMENT_MESSAGE`, `COMMENT_FIELD`, `COMMENT_ENUM`, `COMMENT_ENUM_VALUE`, `COMMENT_ONEOF` per [ADR-0014](ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)) so every RPC, message, field, enum, and event carries leading documentation that propagates into generated Go doc comments.
- **Breaking Change Detection (`buf breaking`):** CI runs `buf breaking libs/proto --against '.git#branch=main,subdir=libs/proto'` (`make proto-breaking`) on every pull request so fields are never renumbered, retyped, or removed within a major version (`v1`). Breaking contract changes require introducing a new major package version (`v2`) with a deprecation window.
- **Committed Generated Code:** Generated Go code under `libs/proto/gen/go/` is committed to the repository so `go build` and `go test` work out of the box without requiring `protoc`/`buf` on every build machine; CI verifies zero uncommitted diffs under `libs/proto/gen/go/` via `make proto-gen-check`.

### 3. Shared gRPC Runtime Helpers (`libs/proto/grpcutil`)

To keep individual microservices concise and consistent, `libs/proto/grpcutil` provides:
- **Standard Server & Client Factories:** Pre-wired with OpenTelemetry stats handlers ([ADR-0004](ADR-0004-shared-opentelemetry-observability.md)), structured `slog` interceptors ([ADR-0003](ADR-0003-shared-logging-library.md)), panic recovery, shared TLS/policy adapters (`TLSConfigFromFileOptions`, `TLSConfigFromServerConfig`, `TLSConfigFromServerAndEncryption`), `DialClient` convenience dialing alongside `NewClient`, and mandatory **mTLS (TLS 1.3)** transport credentials for all cloud environments (`dev`, `staging`, `prod` on AKS—covering both intra-subnet calls within a namespace and cross-subnet calls across namespaces; `insecure.NewCredentials()` is forbidden outside explicit `local` dev/test mode per [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)).
- **Mandatory Deadlines & Metadata Propagation:** Client helpers enforce a default per-call timeout if the caller omits a deadline (preventing goroutine leaks during `sheet-aggregator` fan-out) and automatically propagate `correlation_id`, `user_uuid`, `group_id`, and `service_version` in gRPC metadata.
- **Standard Health & Reflection:** Registers `grpc.health.v1.Health` on every gRPC server and enables gRPC Server Reflection in `local`/`dev` environments only (disabled in `prod`).

---

## Options Considered

| Option | Description | Evaluation |
| :--- | :--- | :--- |
| **1. Centralized `libs/proto` Module with `buf` + gRPC** | Single versioned standalone contract module (`libs/proto`), linted and breaking-checked by `buf`, with shared `grpcutil` interceptors. | **Selected.** Strong typing, binary HTTP/2 performance for parallel `attr-*` fan-out, automated breaking-change prevention across independently versioned services, and zero `protoc` plugin version drift. |
| **2. Raw `protoc` Shell Scripts** | Invoke `protoc` with manually installed `protoc-gen-go` / `protoc-gen-go-grpc` binaries. | **Rejected.** Fragile across developer machines and CI runners; lacks built-in lint and git-branch breaking-change verification. |
| **3. Separate Proto Repositories per Microservice** | Publish each service's `.proto` files in its own repository or Go module. | **Rejected.** Creates heavy cross-repo release ceremony during early multi-service iteration while our multi-module repository layout already manages modular boundaries cleanly within the monorepo. |
| **4. Internal REST / JSON over HTTP/1.1** | Use JSON/HTTP between `sheet-aggregator`, `attr-*`, `chat-*`, and `sim-*`. | **Rejected.** Higher serialization overhead and latency for 15+ parallel attribute calls, weaker compile-time contract enforcement, and no native bi-directional streaming for `frontend-chat` ↔ `chat-service`. |

---

## Rationale & Alignment with PrincessPink Requirements

1. **Low-Latency Attribute Fan-Out (Concept §4.3 & §8):**
   Binary Protobuf over multiplexed HTTP/2 gRPC connections directly mitigates the high service-count latency risk of PrincessPink's attribute-per-microservice architecture.
2. **Independent Microservice Versioning Safety (Concept §3.5):**
   Because `sheet-aggregator` v1.4.0 may call `attr-eye-color` v1.1.0 and `attr-repro-fertility` v1.3.2 simultaneously, `buf breaking` guarantees wire-level backward compatibility across independent deployment cadences.
3. **Contract Testing & Documentation (Concept §7.2):**
   `buf lint` and `buf breaking` provide automated contract tests in CI, while `.proto` files serve as authoritative, versioned API documentation alongside `docs/api/`.

---

## Consequences

### Positive
- Strongly typed, versioned internal APIs with automated breaking-change protection on every pull request.
- Minimal boilerplate when adding new `attr-*` or `sim-*` microservices thanks to `AttributeCalculator` and `grpcutil`.
- Unified schema language for both synchronous gRPC RPCs and asynchronous NATS JetStream event payloads.

### Trade-offs & Operational Notes
- **Generated Diff Discipline:** Contributors modifying `.proto` files must run `make proto-gen` and commit updated files under `libs/proto/gen/go/`; CI will reject stale generated code.
- **Additive-Only Evolution Within `v1`:** Removing or changing the semantics of existing fields requires reserving field numbers/names and adding new fields—or bumping to `v2`—which requires careful initial schema design.
- **External Browser APIs & WebSocket Classification ([ADR-0022](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md)):** `libs/proto` governs internal service-to-service gRPC and NATS event contracts (the preferred defaults for internal communication). User-facing browser endpoints remain Go + Gin HTML/HTMX/JSON and authenticated `wss://` paired 1:1 with website/UI counterparts (`frontend-*`, documented in `docs/api/`). Where a non-user-facing internal data-transfer WebSocket (`INTERNAL_DATA_TRANSFER`) is used directly between microservices (requiring no website counterpart, owned by the asking microservice), binary payloads should still prefer versioned Protobuf schemas defined in `libs/proto` so `buf lint` and `buf breaking` protect wire compatibility.
