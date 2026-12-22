# `libs/proto` — Shared Protobuf Contracts, Generated Go Bindings & gRPC Runtime Helpers

- **Module Path:** `github.com/ladrost/princesspink/libs/proto`
- **Module Version:** [`VERSION`](VERSION) (`0.2.6`, Go module tag format `libs/proto/v<VERSION>`)
- **Changelog:** [`CHANGELOG.md`](CHANGELOG.md)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off` in CI; optional local gitignored `go.work`; Linux-only per [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Governing Specifications:** [`docs/api/README.md`](../../docs/api/README.md), [`docs/Concept.md`](../../docs/Concept.md), [`ADR-0002`](../../docs/architecture/ADR-0002-world-chat-microservices-and-server-selection.md), [`ADR-0003`](../../docs/architecture/ADR-0003-shared-logging-library.md), [`ADR-0004`](../../docs/architecture/ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](../../docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0006`](../../docs/architecture/ADR-0006-shared-configuration-library.md), [`ADR-0007`](../../docs/architecture/ADR-0007-shared-uuid-utilities.md), [`ADR-0010`](../../docs/architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](../../docs/architecture/ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0015`](../../docs/architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0019`](../../docs/architecture/ADR-0019-player-experience-and-add-class-level-system.md), [`ADR-0020`](../../docs/architecture/ADR-0020-character-desire-points-and-biological-recovery.md), [`ADR-0021`](../../docs/architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md), [`ADR-0022`](../../docs/architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md), [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`ADR-0025`](../../docs/architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)

---

## Purpose & Bounded Responsibility

`libs/proto` is PrincessPink's **single authoritative source of truth** for internal service-to-service gRPC contracts, asynchronous NATS JetStream Protobuf event payloads, committed Go Protobuf/gRPC stubs, and shared gRPC transport runtime helpers (`grpcutil`).

Phase 0 contract-first blueprints originally drafted under `docs/api/proto/` were promoted (moved, never duplicated) into `libs/proto/` per [`docs/api/README.md` §1.1](../../docs/api/README.md#11-phase-0--phase-1-single-source-of-truth-promotion-rule).

### Module Layout & Packages

| Path / Package | Import Path | Responsibility |
| :--- | :--- | :--- |
| **`buf.yaml`** | — | Authoritative Buf v2 lint (`STANDARD` + `COMMENTS`, `ADR-0014`) and breaking-change (`FILE`) rules. |
| **`buf.gen.yaml`** | — | Pinned Buf v2 remote BSR codegen config (`protoc-gen-go`, `protoc-gen-go-grpc`) emitting deterministic stubs under `gen/go/`. |
| **`princesspink/common/v1`** | `github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1` | Shared domain primitives (`Uuid`, `SimDate`, `SimTick`, `ServiceVersion`, `Role`, `AccountStatus` [incl. GDPR `RESTRICTED` & `ERASURE_PENDING`], `EcoModeProfile`, `EcoTier`, `SimulationScope`, `PageRequest`, `PageInfo`, `ErrorDetail`, `ActorContext`, `EventEnvelope`). |
| **`princesspink/useradmin/v1`** | `github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1` | `user-admin` gRPC services (`AuthService` [incl. Art. 7/8 SignUp consents & `SESSION_SCOPE_PRIVACY_ONLY`], `UserService` [incl. Art. 16 `RequestEmailChange`/`ConfirmEmailChange`], `GdprService` [`ADR-0025` Art. 7/12–21 self-service & admin DSR oversight], `RoleGovernanceService`, `EcoPolicyService`, `GroupService`, `AuthorizationService` [incl. `AUTHORIZATION_ACTION_GDPR_*` & `AUTHORIZATION_ACTION_STATS_CHANGE_REQUEST_*`]) and strictly non-PII `USERS_GOVERNANCE` NATS JetStream event payloads (incl. `user.profile.rectified`, `user.consent.updated`, and `user.gdpr.*`). |
| **`princesspink/website/v1`** | `github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/website/v1` | `website-service` gRPC (`WebsiteService` for `/`, `/imprint`, `/privacy`, `/pages/:slug`, `/portal/*` buffered snapshots, `SYSTEM_ADMIN` draft/preview/publish/rollback revisions, and GDPR `CollectUserDataExport`) plus `WEBSITE_EVENTS` NATS payloads (`website.page.*`, `website.service_results.refreshed`). |
| **`princesspink/chat/v1`** | `github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1` | `chat-world-registry` (`ChatWorldRegistryService`) and `chat-service` (`ChatService` for `SendMessage`, `SwitchWorldServer`, `FetchChannelHistory`, global blocks, moderation, GDPR `CollectUserDataExport`) plus strictly non-PII `CHAT_WORLD`/`CHAT_GROUP`/`CHAT_DM` NATS notifications. |
| **`princesspink/character/v1`** | `github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1` | `character-registry` (`CharacterRegistryService`, `LineageService` with compile-time 3-field `RedactedLineageNode`, `CharacterTransferService`), `sheet-aggregator` (`SheetAggregatorService`), `portrait-renderer` (`PortraitRendererService`, zero breast fields), Desire Points & clinical breast snapshots (`ADR-0020`/`ADR-0021`), and `SIMULATION_LIFECYCLE` (`character.*`, `character.transfer.*`) events. |
| **`princesspink/attribute/v1`** | `github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/attribute/v1` | Universal `AttributeCalculatorService.Calculate` implemented by all 53 `attr-*` calculators (typed `CharacterStateSnapshot`, `DiscoveryMode`, head-and-shoulders-only `PortraitTraitVector`, `DesirePointsSnapshot`, `BreastProfileSnapshot`, `AdndReproductionScore`). |
| **`princesspink/gamification/v1`** | `github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/gamification/v1` | Read-only Phase 2 `GamificationReaderService` (`GetCharacterChronicleSummary`, `GetDynastyAlmanac` preserving `OwnedLineageNode` vs. 3-field `RedactedLineageNode`) consumed by `attr-milestones`, `sheet-aggregator`, and `/portal/*` ahead of Phase 3 (`ADR-0019`). |
| **`grpcutil`** | `github.com/ladrost/princesspink/libs/proto/grpcutil` | Shared gRPC server/client factories pre-wired with mandatory cloud **mTLS (TLS 1.3)**, `otelgrpc` stats handlers (`libs/telemetry`), structured `libs/logging` interceptors, panic recovery, mandatory default outbound client call deadlines, `x-correlation-id`/`x-service-version` metadata propagation, `grpc.health.v1.Health` drain hooks, and `local`/`dev`-only reflection. |

---

## Contract Governance & Evolution Rules (`buf`)

1. **Compulsory Documentation (`STANDARD` + `COMMENTS`):** Every `.proto` `service`, `rpc`, `message`, `field`, `enum`, `enum value`, and `oneof` must carry a leading comment (`make proto-lint`) that flows directly into generated Go doc comments.
2. **Additive-Only `v1` Evolution (`FILE` Breaking Detection):** Never renumber, retype, or remove existing fields inside `v1`; reserve retired field numbers and names (`reserved 7; reserved "old_field";`) and introduce `v2` for breaking changes (`make proto-breaking`).
3. **Committed Generated Bindings:** Generated Go files under `libs/proto/gen/go/` are committed to Git and checked in CI via `make proto-gen-check` so standard `go build` and `go test` never require local `buf` or `protoc` installations.
4. **Safe Field Access (`protogetter`):** Always read generated Protobuf fields through generated getters (for example, `req.GetGroupId()`).

---

## Shared gRPC Runtime (`libs/proto/grpcutil`)

Every microservice builds its gRPC server via `grpcutil.NewServer` and outbound client channels via `grpcutil.NewClient` (or `grpcutil.DialClient`):

1. **Mandatory Cloud Post-Quantum Hybrid mTLS (`TLS 1.3`, `ADR-0012`, `ADR-0024`):**
   - `NewServer`, `NewClient`, `DialClient`, `TLSConfigFromFileOptions`, `TLSConfigFromServerConfig`, `TLSConfigFromServerAndEncryption`, `NewServerTLSConfig`, `NewClientTLSConfig`, `NewServerCredentials`, and `NewClientCredentials` inherit Go 1.27+ Post-Quantum Hybrid TLS 1.3 `CurvePreferences` (`tls.SecP384r1MLKEM1024`, `tls.X25519MLKEM768`, `tls.SecP256r1MLKEM768`, optional `tls.MLKEM1024`) and FIPS 204 `ML-DSA-65`/`ML-DSA-87` X.509 certificate support from `libs/config`.
   - In `dev`, `staging`, and `prod`, they fail fast with `ErrInsecureCloudConfig` (wrapping `config.ErrInsecureCloudConfig`) if TLS is disabled, mTLS is disabled, TLS minimum version is below `1.3`, `TLS_PQ_REQUIRED=false`, classical-only `CurvePreferences` are supplied on a custom `*tls.Config`, `InsecureSkipVerify` is enabled, certificate/key/CA paths are missing, or `insecure.NewCredentials()` is supplied.
   - Plaintext loopback connections are permitted strictly in `ENVIRONMENT=local`.
2. **Pre-Wired Observability, Logging & Panic Recovery (`ADR-0003`, `ADR-0004`):**
   - Servers wire `grpctel.NewServerHandler` (`otelgrpc`, filtering health probes by default), `grpclog` unary/stream logging interceptors, `MetadataUnaryServerInterceptor` / `MetadataStreamServerInterceptor`, and `RecoveryUnaryServerInterceptor` / `RecoveryStreamServerInterceptor` (logging stack traces internally with full `trace_id`/`correlation_id` context while returning sanitized `codes.Internal` errors to callers).
   - Clients wire `grpctel.NewClientHandler`, `DefaultDeadlineUnaryClientInterceptor` (default `5s` when callers omit a context deadline), optional `DefaultDeadlineStreamClientInterceptor`, and `MetadataUnaryClientInterceptor` / `MetadataStreamClientInterceptor`.
3. **Metadata Propagation (`x-correlation-id`, `x-service-version`):**
   - Outbound calls automatically propagate `x-correlation-id` (generating a fresh RFC 9562 UUIDv7 via `libs/uuid` if absent), optional non-PII domain UUIDs (`x-user-id`, `x-group-id`, `x-character-id`, `x-world-server-id`), W3C Trace Context / Baggage, and `x-service-version`.
   - Servers extract caller `x-service-version` into `ctx` (`ServiceVersionFromContext`) and stamp `x-correlation-id` and `x-service-version` onto response headers.
4. **Standard gRPC Health & Eco Modus Drain (`ADR-0018`):**
   - `grpcutil.Server` implements `grpc.ServiceRegistrar`, automatically registers `grpc.health.v1.Health`, marks registered services `SERVING`, and exposes idempotent `MarkNotServing()` and `WithOnDrain(...)` hooks (for coordinating `telemetry.ProbeRegistry.MarkNotReady()` + gRPC `NOT_SERVING` + bounded `Shutdown(ctx)` on `SIGTERM`).
5. **Environment-Gated Server Reflection:**
   - gRPC Server Reflection is enabled automatically in `local` and `dev` only, disabled by default in `staging` and `prod`, and fails fast with `ErrInsecureCloudConfig` if explicitly forced on in `staging` or `prod`.

---

## Owned Schemas, Interfaces & Configuration

- **PostgreSQL Schemas / SQLite Artifacts Owned:** None (shared API contract and gRPC transport library).
- **Exposed Interfaces:** Internal service-to-service Protobuf/gRPC contracts (`princesspink.{common,useradmin,website,chat,character,attribute,gamification}.v1`), `grpc.health.v1.Health`, and `local`/`dev`-only `grpc.reflection.v1.ServerReflection`; zero public HTTP or browser WebSocket endpoints (`ADR-0022`).
- **Operational Configuration (`libs/config`) Keys Consumed:**
  - `SERVICE_NAME`, `SERVICE_NAMESPACE`, `ENVIRONMENT` (`config.ServiceInfo`)
  - `SERVER_HOST`, `SERVER_GRPC_PORT`, `SERVER_SHUTDOWN_TIMEOUT`, `SERVER_TLS_ENABLED`, `SERVER_MTLS_ENABLED`, `SERVER_TLS_MIN_VERSION`, `SERVER_TLS_CERT_FILE`, `SERVER_TLS_KEY_FILE`, `SERVER_TLS_CA_FILE`, `SERVER_TLS_INSECURE_SKIP_VERIFY`, `TLS_PQ_REQUIRED`, `TLS_ALLOW_PURE_MLKEM1024` (`config.ServerConfig`)
  - `Version`, `Commit`, `BuildDate` (`config.BuildInfo`)

---

## Local Verification Commands

Run all quality gates from the repository root (`GOOS=linux` enforced by root `Makefile`):

```bash
# Lint Protobuf contracts under libs/proto/ (STANDARD + COMMENTS)
make proto-lint

# Regenerate Go Protobuf/gRPC bindings under libs/proto/gen/go/
make proto-gen

# Verify zero uncommitted diffs under libs/proto/gen/go/
make proto-gen-check

# Check backward compatibility against main
make proto-breaking

# Full CI quality gate for libs/proto (fmt-check, goimports-check, vet, lint, gosec, test-race, vuln)
make check MODULE=libs/proto

# Render Go package documentation and verified executable examples
make doc MODULE=libs/proto

# Verify SemVer discovery and VERSION hygiene
make versions

# Run JetBrains Qodana Go static analysis (when qodana CLI is installed)
make qodana MODULE=libs/proto
```
