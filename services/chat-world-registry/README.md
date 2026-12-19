# `services/chat-world-registry` — World Chat Server Directory, Occupancy & `chat.*` Baseline Migrations

- **Module Path:** `github.com/ladrost/princesspink/services/chat-world-registry`
- **Service Version:** [`VERSION`](VERSION) (`0.1.2`, release tag format `chat-world-registry/v<VERSION>`)
- **Changelog:** [`CHANGELOG.md`](CHANGELOG.md)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off` in CI; optional local gitignored `go.work`; Linux-only static `GOOS=linux` `CGO_ENABLED=0` binaries per [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Kubernetes Namespace / Private Subnet:** `chat` / `snet-chat` ([`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md))
- **Eco Modus Tier:** `Tier 3` (`chat`, [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md))
- **Governing Specifications:** [`docs/Concept.md`](../../docs/Concept.md), [`docs/domain/data-models.md` §5.3](../../docs/domain/data-models.md#53-bounded-context-3--real-time-world-group--direct-chat-chat), [`docs/architecture/c4-model.md`](../../docs/architecture/c4-model.md), [`ADR-0001`](../../docs/architecture/ADR-0001-minimum-postgresql-version.md), [`ADR-0002`](../../docs/architecture/ADR-0002-world-chat-microservices-and-server-selection.md), [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0016`](../../docs/architecture/ADR-0016-technical-system-administration.md), [`ADR-0017`](../../docs/architecture/ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)

---

## Purpose & Bounded Responsibility

`chat-world-registry` is the authoritative World Chat Server catalog, occupancy-band coordinator, and `chat.*` schema migration owner for PrincessPink's World of Warcraft-style World Chat architecture ([`ADR-0002`](../../docs/architecture/ADR-0002-world-chat-microservices-and-server-selection.md)):

- **Canonical `chat.*` Baseline Migrations (`chat-world-registry migrate`):** Executes idempotent PostgreSQL 19+ DDL under `chat_migrator` creating all 10 `chat.*` tables (`schema_migrations`, `encryption_keys`, `world_servers`, `user_world_preferences`, `channels` with 3-way `GLOBAL`/`GROUP`/`DIRECT` subtype exclusivity, `messages`, `channel_read_markers`, `user_blocks`, immutable `moderation_logs`, and `outbox_events`) and initializes `chat.encryption_keys` from `CHAT_KEK_FILE`.
- **Idempotent Starter Realm Seeding (`chat-world-registry bootstrap`):** Seeds the 5 starter World Chat Servers (`world-global-1`, `world-newcomer-1`, `world-science-1`, `world-rp-2`, `world-rp-3`) and matching `GLOBAL` `chat.channels` rows (`ON CONFLICT DO NOTHING`).
- **Load-Balanced Discovery & Live Occupancy:** Serves `ListWorldServers`, `GetWorldServer`, `RecommendWorldServer` (balancing occupancy while strictly excluding `MAINTENANCE`, `DRAINING`, and `FULL` realms), `GetWorldServerOccupancy`, and `UpdateWorldServerOccupancy` (computing low-cardinality `PopulationBand` buckets `LOW` / `MEDIUM` / `HIGH` / `FULL` and emitting `chat.world_server.status_changed` via `CHAT_WORLD`).
- **Maintenance & Drain Controls:** Enforces synchronous `user-admin.AuthorizationService` MFA-verified `SYSTEM_ADMIN` verification (`AUTHORIZATION_ACTION_SYSADMIN_EXECUTE_ACTION`) and mandatory audited rationales on `SetWorldServerStatus` (`ONLINE`, `DRAINING`, `MAINTENANCE`), while denying `SCIENTIST` accounts on actor-scoped gameplay queries.
- **Zero User PII / Zero Chat Body Access:** Never touches `chat.messages`, `chat.user_world_preferences`, `chat.channel_read_markers`, `chat.user_blocks`, or `chat.moderation_logs`.

### Package Layout

| Package | Responsibility |
| :--- | :--- |
| **`cmd/chat-world-registry`** | CLI entrypoint dispatching `serve`, `migrate`, `bootstrap`, `healthcheck`, and `version` with `-ldflags` build metadata and ordered Eco Modus `SIGTERM` graceful drain. |
| **`internal/config`** | Typed operational configuration embedding `libs/config` shared blocks (`ServiceInfo`, `ServerConfig`, `PostgresConfig`, `EncryptionConfig`, `NATSConfig`, `TelemetryConfig`, `LogConfig`, `EcoModeConfig`), `OutboxConfig`, and `UpstreamClientsConfig`. |
| **`internal/domain`** | Pure, zero-I/O domain entities, enumerations, `PopulationBand` & status derivation rules, preference-aware load-balanced server selection, validation, and sentinel errors. |
| **`internal/service`** | Domain use-case orchestration (`Bootstrap`, `RegistryService`), synchronous `user-admin` authorization client, `EventEnvelope` construction, and consumer-side repository/auth interfaces. |
| **`internal/transport`** | Thin Post-Quantum Hybrid mTLS gRPC server (`libs/proto/grpcutil`) and `ChatWorldRegistryService` handlers with sanitized status mapping. |
| **`internal/repository`** | Parameterized `pgx/v5` repositories, embedded forward-only SQL migrations (`embed.FS`), `chat.encryption_keys` DEK keyring initialization, `ADR-0024` `outbox_events.payload_enc` AEAD encryption, and world server/channel queries. |
| **`internal/outbox`** | Transactional encrypted outbox relay publishing non-PII `chat.world_server.status_changed` `EventEnvelope` payloads onto NATS JetStream stream `CHAT_WORLD` with `Nats-Msg-Id` deduplication and W3C Trace Context headers. |

---

## Owned Schemas, Storage & Security Hardening

- **PostgreSQL 19+ Schema Created (`chat.*`, 10 Tables; Owned by `chat_migrator`):**
  - **Level 0 (Roots):** `schema_migrations`, `encryption_keys`, `world_servers`, `user_blocks`, `outbox_events`
  - **Level 1:** `user_world_preferences`, `channels`
  - **Level 2:** `messages`
  - **Level 3:** `channel_read_markers`, `moderation_logs`
- **Column / Field Encryption (`ADR-0024`):** `chat.encryption_keys` wraps the per-schema 256-bit DEK via `hpke.MLKEM1024P384()` under `CHAT_KEK_FILE`; `chat.outbox_events.payload_enc` is sealed via `ppenc1` AEAD (`AES-256-GCM` / `XChaCha20-Poly1305`) bound to `(chat, outbox_events, payload_enc, id)` AAD. (`chat.world_servers` and `GLOBAL` `chat.channels` contain strictly non-PII catalog metadata; `chat.messages.body_enc`, `chat.channels.custom_name_enc`, and `chat.moderation_logs.reason_enc` are encrypted/owned exclusively by `chat-service`.)
- **SQLite Artifacts Owned:** `None`.
- **Database Hardening:** Strict non-overlapping table privileges and PostgreSQL Row-Level Security policies separate `chat_world_registry_app` (`world_servers`, `GLOBAL` `channels`, `producer_service = 'chat-world-registry'` `outbox_events`, read-only `encryption_keys` & `schema_migrations`) from `chat_service_app` (`user_world_preferences`, `GROUP`/`DIRECT` `channels`, `messages`, `channel_read_markers`, `user_blocks`, append-only `moderation_logs` with `REVOKE UPDATE, DELETE` + immutability trigger, and `producer_service = 'chat-service'` `outbox_events`). `chat_world_registry_app` receives zero privileges on `chat.messages` or user social tables.

---

## Network, RPC, HTTP, WebSocket & NATS Interfaces

- **gRPC Services (`SERVER_GRPC_PORT`, default `50051`):**
  - `princesspink.chat.v1.ChatWorldRegistryService` (`ListWorldServers`, `GetWorldServer`, `RecommendWorldServer`, `GetWorldServerOccupancy`, `UpdateWorldServerOccupancy`, `SetWorldServerStatus`) over mandatory cloud PQ Hybrid mTLS (`libs/proto/grpcutil`), plus `grpc.health.v1.Health` and `local`/`dev`-only `grpc.reflection.v1.ServerReflection`.
- **Outbound gRPC Clients:** `user-admin` (`AuthorizationService.AuthorizeAction`) for MFA-verified `SYSTEM_ADMIN` checks (`SetWorldServerStatus`) and actor-scoped `ListWorldServers` checks.
- **HTTP & Browser Routes (`SERVER_ADMIN_PORT` / `TELEMETRY_ADMIN_PORT`, default `9090`):**
  - **Public / Edge Browser Routes (`ADR-0013`):** `None` — internal backend microservice; zero public HTTP routes.
  - **Internal Management Probes (`:9090`):** `/healthz`, `/readyz`, and `/metrics` (Post-Quantum Hybrid HTTPS mTLS in cloud; never exposed on public ingress).
- **WebSocket Endpoints (`ADR-0022` Classification):** `None` (user-facing chat WebSockets terminate at `frontend-chat`).
- **NATS JetStream Streams & Subjects (`NATS_URL`):**
  - **Published Subjects (Stream `CHAT_WORLD`):** `chat.world_server.status_changed` (carrying strictly non-PII `ChatWorldServerStatusChangedEvent` wrapped in `commonv1.EventEnvelope`).
  - **Consumed Subjects / Durable Consumers:** `None`.
- **Low-Cardinality Prometheus Metrics (`ADR-0004`):**
  - `princesspink_chat_world_registry_recommendations` (`result`, `category`)
  - `princesspink_chat_world_registry_occupancy_updates` (`status_changed`, `population_band`)
  - `princesspink_chat_world_registry_status_transitions` (`target_status`)
  - `princesspink_chat_world_registry_outbox_published_events` / `princesspink_chat_world_registry_outbox_relay_errors`

---

## Eco Modus Tier & Lifecycle Behavior

- **Activation Tier (`ADR-0018`):** `Tier 3` (`chat`).
- **Wake Triggers & Scale-Down Guards:** Wakes alongside `chat` tier when authenticated `PLAYER` or `GAME_MASTER` sessions open `/chat/*`, or on-demand for `/portal/worlds` snapshot refreshes (`website-service` falls back cleanly to buffered `website.service_result_snapshots` while `chat` sleeps). Scales cleanly to `0` replicas once active chat `wss://` sessions drop to zero past the idle cooldown.
- **Startup & Connection Pool Discipline:** Fast cold-start (`startupProbe` `/readyz`), low `pgxpool` `MinConns` (`0` or `1`) paired with PgBouncer.
- **Graceful `SIGTERM` Drain (`terminationGracePeriodSeconds: 60`):** `telemetry.Runtime.MarkNotReady()` (`/readyz` → `503`) → `grpcutil.Server.MarkNotServing()` → `GracefulStop` gRPC → drain outbox relay & NATS (`Drain()`) → `telemetry.Shutdown(ctx)` → close DB pool & zeroize key material.

---

## CLI Subcommands

```bash
# Start the runtime server and CHAT_WORLD outbox relay
chat-world-registry serve

# Verify PostgreSQL 19+ baseline, apply embedded chat.* migrations, and initialize chat.encryption_keys
chat-world-registry migrate

# Idempotently seed the 5 starter World Chat Servers (world-global-1 .. world-rp-3) and GLOBAL channels
chat-world-registry bootstrap

# Probe local loopback /readyz endpoint inside shell-less distroless containers
chat-world-registry healthcheck

# Print embedded semantic version, Git commit, and UTC build timestamp
chat-world-registry version
```

---

## Operational Configuration (`libs/config` & `*_FILE` Secrets)

All operational settings load via typed `libs/config` (`config.Load`) with paired `*_FILE` secret/KEK indirection and fail-fast cloud guardrails.

| Variable Group | Environment Variables (`*_FILE` supported for secrets) | Purpose / Defaults |
| :--- | :--- | :--- |
| **Service Identity** | `SERVICE_NAME`, `SERVICE_NAMESPACE`, `ENVIRONMENT`, `SERVICE_INSTANCE_ID` | Canonical microservice name, namespace/subnet (`chat`), deployment tier (`local`, `dev`, `staging`, `prod`), and instance ID. |
| **Server & TLS** | `SERVER_HOST`, `SERVER_GRPC_PORT`, `SERVER_ADMIN_PORT`, `SERVER_SHUTDOWN_TIMEOUT`, `SERVER_TLS_*`, `SERVER_MTLS_ENABLED`, `TLS_PQ_REQUIRED`, `TLS_ALLOW_PURE_MLKEM1024` | Listener ports (`50051`/`9090`), drain timeout, and mandatory cloud PQ Hybrid TLS 1.3 / mTLS (`ADR-0012`, `ADR-0024`). |
| **PostgreSQL 19+** | `DB_HOST`, `DB_PORT`, `DB_NAME`, `DB_USER`, `DB_PASSWORD[_FILE]`, `DB_DSN[_FILE]`, `DB_AUTH_MODE`, `DB_SSLMODE`, `DB_SSLROOTCERT_FILE`, `DB_TLS_MIN_VERSION`, `DB_IO_METHOD`, `DB_IO_MIN_WORKERS`, `DB_IO_MAX_WORKERS`, `DB_POOL_*` | PG 19+ (`io_method=worker`), `verify-full` TLS 1.3, and PgBouncer-safe pool sizing (`chat_migrator` for `migrate`; `chat_world_registry_app` for `bootstrap` & `serve`). |
| **Quantum-Safe Encryption** | `CHAT_KEK_FILE`, `CHAT_DEK_KEYRING_FILE`, `CHAT_ENCRYPTION_AEAD_ALG`, `CHAT_TLS_PQ_REQUIRED` | Isolated `chat.*` Root KEK and `AES_256_GCM` / `XCHACHA20_POLY1305` cipher (`ADR-0024`). |
| **NATS JetStream & Outbox** | `NATS_URL`, `NATS_CLUSTER_NAME`, `NATS_CLIENT_NAME`, `NATS_TOKEN[_FILE]`, `NATS_CREDS_FILE`, `NATS_TLS_*`, `NATS_MTLS_ENABLED`, `OUTBOX_STREAM_NAME`, `OUTBOX_POLL_INTERVAL`, `OUTBOX_BATCH_SIZE`, `OUTBOX_PUBLISH_TIMEOUT` | Encrypted JetStream connectivity (`CHAT_WORLD` stream default) and outbox relay tuning. |
| **Upstream Authorization** | `USER_ADMIN_GRPC_TARGET`, `USER_ADMIN_CALL_TIMEOUT`, `REQUIRE_ADMIN_MFA`, `GRPC_CLIENT_TLS_*` | Mandatory cloud `user-admin.AuthorizationService` target and `SYSTEM_ADMIN` MFA enforcement. |
| **Observability & Logging** | `OTEL_EXPORTER_OTLP_*`, `OTEL_TRACE_SAMPLE_RATIO`, `TELEMETRY_*`, `LOG_LEVEL`, `LOG_FORMAT`, `LOG_ADD_SOURCE` | OTel W3C tracing, Prometheus `/metrics`, and `log/slog` JSON stdout logging (`ADR-0003`, `ADR-0004`). |
| **Eco Modus** | `ECO_MODE_ENABLED`, `ECO_MODE_PROFILE`, `ECO_MODE_IDLE_COOLDOWN`, `ECO_MODE_LOGOUT_COOLDOWN`, `ECO_MODE_WAKE_TIMEOUT`, `ECO_MODE_SHUTDOWN_GRACE_PERIOD` | Scale-to-zero drain and wake SLO parameters (`ADR-0018`). |

---

## Local Verification Commands

Run all Linux-only quality gates from the repository root (`GOOS=linux` enforced by root [`Makefile`](../../Makefile)):

```bash
GOWORK=off make check SERVICE=chat-world-registry
GOWORK=off make test-cover SERVICE=chat-world-registry
GOWORK=off make doc SERVICE=chat-world-registry
GOWORK=off make build SERVICE=chat-world-registry
GOWORK=off make test-integration SERVICE=chat-world-registry
make qodana SERVICE=chat-world-registry
make docker-build SERVICE=chat-world-registry
make docker-scan SERVICE=chat-world-registry
```

---

## Related ADRs

- [`ADR-0001`](../../docs/architecture/ADR-0001-minimum-postgresql-version.md) — Minimum PostgreSQL 19+ baseline (`uuidv7()`, `ON CONFLICT DO SELECT`, `io_method=worker`).
- [`ADR-0002`](../../docs/architecture/ADR-0002-world-chat-microservices-and-server-selection.md) — World Chat microservices, server selection, and occupancy bands.
- [`ADR-0003`](../../docs/architecture/ADR-0003-shared-logging-library.md) & [`ADR-0004`](../../docs/architecture/ADR-0004-shared-opentelemetry-observability.md) — Structured logging & OpenTelemetry observability.
- [`ADR-0005`](../../docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md) & [`ADR-0006`](../../docs/architecture/ADR-0006-shared-configuration-library.md) — `libs/proto` gRPC contracts & `libs/config` typed loading.
- [`ADR-0007`](../../docs/architecture/ADR-0007-shared-uuid-utilities.md) — RFC 9562 UUIDv7 utilities.
- [`ADR-0008`](../../docs/architecture/ADR-0008-multi-module-makefile-build-automation.md) & [`ADR-0009`](../../docs/architecture/ADR-0009-github-actions-ci-cd.md) — Multi-module `Makefile` parity & Linux-only CI/CD pipelines.
- [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md) — Pure-Go sole programming language & Linux-only static binaries (`CGO_ENABLED=0`).
- [`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md) & [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) — 1:1 private subnet isolation, PQ Hybrid TLS 1.3/mTLS & column/field AEAD encryption (`libs/crypto`).
- [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md) — Compulsory Go & open-source source code documentation standards.
- [`ADR-0016`](../../docs/architecture/ADR-0016-technical-system-administration.md) & [`ADR-0017`](../../docs/architecture/ADR-0017-system-setup-and-bootstrap-process.md) — Private SysAdmin `WORLD_CHAT_SERVER_MANAGE` & idempotent setup/bootstrap.
- [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md) — Eco Modus Tier 3 activation, `/readyz` probes & `SIGTERM` graceful drain.
