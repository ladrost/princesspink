# `services/chat-service` — Real-Time World, Group & Direct Chat Engine

- **Module Path:** `github.com/ladrost/princesspink/services/chat-service`
- **Service Version:** [`VERSION`](VERSION) (`0.1.1`, release tag format `chat-service/v<VERSION>`)
- **Changelog:** [`CHANGELOG.md`](CHANGELOG.md)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off` in CI; optional local gitignored `go.work`; Linux-only static `GOOS=linux` `CGO_ENABLED=0` binaries per [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Kubernetes Namespace / Private Subnet:** `chat` / `snet-chat` ([`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md))
- **Eco Modus Tier:** `Tier 3` (`chat`, [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md))
- **Governing Specifications:** [`docs/Concept.md`](../../docs/Concept.md), [`docs/domain/data-models.md` §5.3](../../docs/domain/data-models.md#53-bounded-context-3--real-time-world-group--direct-chat-chat), [`docs/architecture/c4-model.md`](../../docs/architecture/c4-model.md), [`ADR-0001`](../../docs/architecture/ADR-0001-minimum-postgresql-version.md), [`ADR-0002`](../../docs/architecture/ADR-0002-world-chat-microservices-and-server-selection.md), [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0022`](../../docs/architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md), [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`ADR-0025`](../../docs/architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)

---

## Purpose & Bounded Responsibility

`chat-service` implements PrincessPink's horizontally scalable real-time World, Group, and 1-to-1 Direct Message chat backend ([`ADR-0002`](../../docs/architecture/ADR-0002-world-chat-microservices-and-server-selection.md)):

- **Per-Channel HKDF-SHA-384 AEAD Message Persistence (`ADR-0024`):** Seals `chat.messages.body_enc`, `chat.messages.tabletop_card_enc`, `chat.channels.custom_name_enc`, and `chat.moderation_logs.reason_enc` via `libs/crypto` using per-channel HKDF-SHA-384 subkeys (`ScopedColumnAAD`) bound to `(schema, table, column, row_id, channel_id, sender/actor_id)`, ensuring zero plaintext chat text ever hits PostgreSQL disk, WAL, or PITR backups, and enforcing canonical `dm_user_low_id < dm_user_high_id` DM pairing and `uuidv7()` keyset pagination (`limit <= 50`).
- **World, Group & DM Authorization, Live World Switching & Content Safety:** Synchronously verifies caller and DM recipient authorization via `user-admin.AuthorizationService` (`PLAYER` and `GAME_MASTER` allowed; `SCIENTIST`, `SYSTEM_ADMIN`, `RESTRICTED`, `ERASURE_PENDING`, `BANNED` strictly denied), enforces Group membership via `user-admin` (`GROUP_MEMBERSHIP`), enforces bidirectional `chat.user_blocks` on DMs, applies zero-violence/zero-nudity content safety filtering and per-user rate limits, executes zero-disconnect `SwitchWorldServer` with anti-hopping cooldowns (`chat.user_world_preferences`), and emits strictly non-PII notifications via transactional encrypted `chat.outbox_events` (`CHAT_WORLD`, `CHAT_GROUP`, `CHAT_DM`).
- **EU GDPR Data-Subject Rights (`ADR-0025`):** Implements `CollectUserDataExport` (`UserDataExportCollector`) returning strictly the caller's sent messages, world preference, blocks, and read markers (excluding other users' private messages and reports), and runs a durable JetStream pull consumer (`DeliverAll`, `AckExplicit`) on `USERS_GOVERNANCE` (`user.gdpr.erasure.completed`) redacting sent `messages.body_enc` (`[erased]`), sanitizing moderation identities, purging `user_world_preferences`/`user_blocks`/`channel_read_markers`, and submitting Art. 19 acknowledgments via `user-admin.GdprService.RecordRecipientErasureAck`.

### Package Layout

| Package | Responsibility |
| :--- | :--- |
| **`cmd/chat-service`** | CLI entrypoint dispatching `serve`, `migrate` (PostgreSQL 19+ & `chat.*` readiness verification), `healthcheck`, and `version` with `-ldflags` build metadata and ordered Eco Modus `SIGTERM` graceful drain. |
| **`internal/config`** | Typed operational configuration embedding `libs/config` shared blocks (`ServiceInfo`, `ServerConfig`, `PostgresConfig`, `EncryptionConfig`, `NATSConfig`, `TelemetryConfig`, `LogConfig`, `EcoModeConfig`), `OutboxConfig`, `ChatPolicyConfig`, `GDPRConsumerConfig`, and `UpstreamClientsConfig`. |
| **`internal/domain`** | Pure, zero-I/O domain entities, enumerations, canonical DM pair ordering, zero-violence/zero-nudity content policy & moderation PII scrubber, keyset bounds, and sentinel errors. |
| **`internal/service`** | Domain use-case orchestration (`ChatService`, `GDPRErasureConsumer`, per-user sliding-window `RateLimiter`), synchronous `user-admin` and `chat-world-registry` gRPC clients, non-PII `EventEnvelope` construction, and consumer-side repository/auth interfaces. |
| **`internal/transport`** | Thin Post-Quantum Hybrid mTLS gRPC server (`libs/proto/grpcutil`) and `ChatService` handlers (12 RPCs) with sanitized status mapping. |
| **`internal/repository`** | Parameterized `pgx/v5` repositories operating strictly under `chat_service_app`, `chat.encryption_keys` DEK keyring loading (`CHAT_KEK_FILE`), per-channel HKDF-SHA-384 AEAD encryption, transactional outbox storage, and GDPR export/erasure transactions. |
| **`internal/outbox`** | Transactional encrypted outbox relay publishing strictly non-PII `EventEnvelope` notifications across `CHAT_WORLD`, `CHAT_GROUP`, and `CHAT_DM` with `Nats-Msg-Id` deduplication and W3C Trace Context headers. |

---

## Owned Schemas, Storage & Security Hardening

- **PostgreSQL 19+ Schema Tables Used (`chat.*`, Owned by `chat_migrator` via `chat-world-registry`):**
  - **Read-Only Reference:** `chat.schema_migrations`, `chat.encryption_keys`, `chat.world_servers`
  - **Read/Write Owned Tables (`chat_service_app`):** `chat.user_world_preferences`, `chat.channels` (RLS-enforced `GROUP`/`DIRECT` writes only), `chat.messages`, `chat.channel_read_markers`, `chat.user_blocks`, `chat.moderation_logs` (append-only `SELECT, INSERT`; `REVOKE UPDATE, DELETE` + immutability trigger), and `chat.outbox_events` (RLS-enforced `producer_service = 'chat-service'`).
- **Column / Field Encryption (`ADR-0024`):** Isolated `CHAT_KEK_FILE` unwraps `chat.encryption_keys` DEKs via `hpke.MLKEM1024P384()`. Per-channel HKDF-SHA-384 subkeys (`libs/crypto.ScopedColumnAAD`) protect `messages.body_enc`, `messages.tabletop_card_enc`, `channels.custom_name_enc`, and `moderation_logs.reason_enc`; `outbox_events.payload_enc` uses `libs/crypto.ColumnAAD`.
- **SQLite Artifacts Owned:** `None`.

---

## Network, RPC, HTTP, WebSocket & NATS Interfaces

- **gRPC Services (`SERVER_GRPC_PORT`, default `50051`):**
  - `princesspink.chat.v1.ChatService` (`SendMessage`, `SwitchWorldServer`, `GetActiveWorldServer`, `FetchChannelHistory`, `ListUserChannels`, `MarkChannelRead`, `BlockUser`, `UnblockUser`, `ListBlockedUsers`, `CheckUsersBlocked`, `ModerateMessage`, `CollectUserDataExport`) over mandatory cloud PQ Hybrid mTLS (`libs/proto/grpcutil`), plus `grpc.health.v1.Health` and `local`/`dev`-only `grpc.reflection.v1.ServerReflection`.
- **Outbound gRPC Clients:** `user-admin` (`AuthorizationService.AuthorizeAction`, `GroupService.ListUserGroups`, `GdprService.RecordRecipientErasureAck`) and `chat-world-registry` (`ChatWorldRegistryService`).
- **HTTP & Browser Routes (`SERVER_ADMIN_PORT`, default `9090`):**
  - **Public / Edge Browser Routes (`ADR-0013`):** `None` — internal backend microservice; zero public HTTP routes.
  - **Internal Management Probes (`:9090`):** `/healthz`, `/readyz`, and `/metrics` (Post-Quantum Hybrid HTTPS mTLS in cloud).
- **WebSocket Endpoints (`ADR-0022` Classification):** `None` (user-facing `/chat/ws` terminates at `frontend-chat`).
- **NATS JetStream Streams & Subjects (`NATS_URL`):**
  - **Published Subjects:** `CHAT_WORLD` (`chat.world.<world_server_id>`, `chat.world.switched`, `chat.user.blocked`, `chat.message.moderated`, `chat.user.erasure_redacted`), `CHAT_GROUP` (`chat.group.<group_id>`), and `CHAT_DM` (`chat.dm.<dm_user_low_id>.<dm_user_high_id>`).
  - **Consumed Subjects:** Durable pull consumer (`chat-service-gdpr-erasure`, `DeliverAll`, `AckExplicit`) on `USERS_GOVERNANCE` (`user.gdpr.erasure.completed`).
- **Low-Cardinality Prometheus Metrics (`ADR-0004`):**
  - `princesspink_chat_service_messages_sent` (`channel_type`, `deduplicated`)
  - `princesspink_chat_service_world_switches` (`changed`)
  - `princesspink_chat_service_safety_rejections` (`kind`)
  - `princesspink_chat_service_gdpr_erasure_acks` / `princesspink_chat_service_gdpr_erasure_errors`
  - `princesspink_chat_service_outbox_published_events` / `princesspink_chat_service_outbox_relay_errors`

---

## CLI Subcommands

```bash
# Start the runtime ChatService gRPC server, multi-stream outbox relay, and GDPR erasure consumer
chat-service serve

# Verify PostgreSQL 19+ baseline, chat.* schema readiness, and CHAT_KEK_FILE active DEK unwrap
chat-service migrate

# Probe local loopback /readyz endpoint inside shell-less distroless containers
chat-service healthcheck

# Print embedded semantic version, Git commit, and UTC build timestamp
chat-service version
```

---

## Local Verification Commands

```bash
GOWORK=off make check SERVICE=chat-service
GOWORK=off make test-cover SERVICE=chat-service
GOWORK=off make doc SERVICE=chat-service
GOWORK=off make build SERVICE=chat-service
GOWORK=off make test-integration SERVICE=chat-service
make qodana SERVICE=chat-service
make docker-build SERVICE=chat-service
make docker-scan SERVICE=chat-service
```

---

## Related ADRs

- [`ADR-0001`](../../docs/architecture/ADR-0001-minimum-postgresql-version.md) — Minimum PostgreSQL 19+ baseline (`uuidv7()`, `io_method=worker`).
- [`ADR-0002`](../../docs/architecture/ADR-0002-world-chat-microservices-and-server-selection.md) — World Chat microservices, live server switching, and global blocks.
- [`ADR-0003`](../../docs/architecture/ADR-0003-shared-logging-library.md) & [`ADR-0004`](../../docs/architecture/ADR-0004-shared-opentelemetry-observability.md) — Structured logging & OpenTelemetry observability.
- [`ADR-0005`](../../docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md) & [`ADR-0006`](../../docs/architecture/ADR-0006-shared-configuration-library.md) — `libs/proto` gRPC contracts & `libs/config` typed loading.
- [`ADR-0007`](../../docs/architecture/ADR-0007-shared-uuid-utilities.md) — RFC 9562 UUIDv7 utilities.
- [`ADR-0008`](../../docs/architecture/ADR-0008-multi-module-makefile-build-automation.md) & [`ADR-0009`](../../docs/architecture/ADR-0009-github-actions-ci-cd.md) — Multi-module `Makefile` parity & Linux-only CI/CD pipelines.
- [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md) — Pure-Go sole programming language & Linux-only static binaries (`CGO_ENABLED=0`).
- [`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md) & [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) — 1:1 private subnet isolation, PQ Hybrid TLS 1.3/mTLS & per-channel HKDF-SHA-384 AEAD encryption (`libs/crypto`).
- [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md) — Compulsory Go & open-source source code documentation standards.
- [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md) — Eco Modus Tier 3 activation, `/readyz` probes & `SIGTERM` graceful drain.
- [`ADR-0022`](../../docs/architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md) — User-facing `/chat/ws` paired UI architecture (`frontend-chat`) and `limit <= 50` frame cap.
- [`ADR-0025`](../../docs/architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md) — EU GDPR compliance (`CollectUserDataExport`, `user.gdpr.erasure.completed` consumer & Art. 19 acks).
