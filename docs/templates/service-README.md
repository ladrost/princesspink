# `services/<service-name>` — <Short Descriptive Title>

- **Module Path:** `github.com/ladrost/princesspink/services/<service-name>`
- **Service Version:** [`VERSION`](VERSION) (`0.1.0`, release tag format `<service-name>/v<VERSION>`)
- **Changelog:** [`CHANGELOG.md`](CHANGELOG.md)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off` in CI; optional local gitignored `go.work`; Linux-only static `GOOS=linux` `CGO_ENABLED=0` binaries per [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Kubernetes Namespace / Private Subnet:** `<namespace>` / `snet-<subnet>` ([`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md))
- **Eco Modus Tier:** `Tier <0|1|2|2A|2B|3|4A|4B>` (`<core|statistics|gameplay-sheets|chat|simulation-control|simulation-workers>`, [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md))
- **Governing Specifications:** [`docs/Concept.md`](../../docs/Concept.md), [`docs/domain/data-models.md`](../../docs/domain/data-models.md), [`docs/architecture/c4-model.md`](../../docs/architecture/c4-model.md), [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md) *(add service-specific ADRs & specs)*

---

## Purpose & Bounded Responsibility

<!-- Summarize the microservice's single bounded context, core domain invariants (zero-violence/zero-nudity enforcement, REPLAY_IMMUTABLE rules, k-anonymity >= 10, deterministic seeding), permitted vs. denied RBAC roles (PLAYER, GAME_MASTER, SCIENTIST, SYSTEM_ADMIN), and strict monorepo anti-coupling rules. -->

### Package Layout

| Package | Responsibility |
| :--- | :--- |
| **`cmd/<service-name>`** | CLI entrypoint dispatching `serve`, `migrate` / `bootstrap` *(if stateful)*, `healthcheck`, and `version` with `-ldflags` build metadata and ordered Eco Modus `SIGTERM` graceful drain. |
| **`internal/config`** | Typed operational configuration embedding `libs/config` shared blocks (`ServiceInfo`, `ServerConfig`, `PostgresConfig`, `EncryptionConfig`, `NATSConfig`, `TelemetryConfig`, `LogConfig`, `EcoModeConfig`, etc.) plus service-specific settings and fail-fast cloud guardrails. *(Zero biological/scientific magic constants.)* |
| **`internal/domain`** | Pure, zero-I/O domain entities, enumerations, biological/RPG invariants, validators, and sentinel errors. |
| **`internal/service`** | Domain use-case orchestration and small consumer-side repository/client interfaces. |
| **`internal/transport`** | Thin transport adapters (mTLS gRPC handlers via `libs/proto/grpcutil`, Gin HTTP/HTMX routes, `USER_FACING` / `INTERNAL_DATA_TRANSFER` `wss://` handlers, or NATS consumers) and sanitized error mapping. |
| **`internal/repository`** | Parameterized `pgx/v5` SQL repositories, embedded forward-only SQL migrations (`embed.FS`), per-schema DEK keyring initialization, `ADR-0024` column/field AEAD, and/or pure-Go `modernc.org/sqlite` + `libs/crypto/sqlitevfs` adapters. *(State `None` if stateless.)* |
| **`internal/outbox`** | Transactional encrypted outbox relay publishing strictly non-PII `EventEnvelope` payloads to NATS JetStream with `Nats-Msg-Id` deduplication and W3C Trace Context headers. *(Omit or state `None` if read-only/stateless.)* |

---

## Owned Schemas, Storage & Security Hardening

- **PostgreSQL 19+ Schema Owned (`<schema>.*`, `<N>` Tables):** *(Or `None — stateless microservice with zero PostgreSQL credentials.`)*
  - **Level 0 (Roots):** `<table_1>`, `<table_2>`
  - **Level 1:** `<table_3>`
  - **Level 2:** `<table_4>`
- **Column / Field Encryption (`ADR-0024`):** <!-- Document TIER_1_BLIND_INDEXED (48-byte HMAC-SHA-384), TIER_2_COLUMN_ENCRYPTED (ppenc1 AEAD + row/column AAD), TIER_3_FIELD_ENCRYPTED_JSONB (_ppenc), or `None`. -->
- **SQLite Artifacts Owned:** <!-- Document ML-DSA-65 + SHA-384 verified read-only reference datasets (`mode=ro&immutable=1`), per-female `egg_reserve_<uuid>.sqlite.enc`, or per-ejaculation `ejaculation_<uuid>.sqlite.enc` (`sqlitevfs` + `ppenc-stream1`), or `None`. -->
- **Database Hardening:** <!-- Document dual least-privilege roles (`<schema>_migrator` for DDL Jobs only vs. `<schema>_app` for runtime DML pods only), `BEFORE INSERT`/`UPDATE` seal triggers, and `REVOKE UPDATE, DELETE` / `REVOKE DELETE` ledger rules, or `N/A`. -->

---

## Network, RPC, HTTP, WebSocket & NATS Interfaces

- **gRPC Services (`SERVER_GRPC_PORT`, default `50051`):** <!-- List `princesspink.<domain>.v1` services & RPCs served over mandatory cloud Post-Quantum Hybrid mTLS (`libs/proto/grpcutil`), plus `grpc.health.v1.Health` and `local`/`dev`-only `grpc.reflection.v1.ServerReflection`. Or `None`. -->
- **HTTP & Browser Routes (`SERVER_HTTP_PORT`, default `8080` / `TELEMETRY_ADMIN_PORT`, default `9090`):**
  - **Public / Edge Browser Routes (`ADR-0013`):** <!-- List routes with strict 6-page public allow-list vs. default-deny login-wall & RBAC rules, or `None — internal backend microservice; zero public HTTP routes (ADR-0013).` -->
  - **Internal Management Probes (`TELEMETRY_ADMIN_PORT`, default `9090`):** `/healthz`, `/readyz`, and `/metrics` (Post-Quantum Hybrid HTTPS mTLS in cloud; never exposed on public ingress).
- **WebSocket Endpoints (`ADR-0022` Classification):**
  - **Class A (`USER_FACING`):** <!-- Route, paired `frontend-*` browser UI/UX microservice, cookie/origin/RBAC rules, and Eco Modus reconnect behavior — or `None`. -->
  - **Class B (`INTERNAL_DATA_TRANSFER`):** <!-- Asking/serving microservice pair, private-subnet mTLS `wss://` endpoint, and framing schema (explicitly zero paired UI) — or `None`. -->
- **NATS JetStream Streams & Subjects (`NATS_URL`):**
  - **Published Subjects (Stream `<STREAM_NAME>`):** <!-- List published strictly non-PII subjects, or `None`. -->
  - **Consumed Subjects / Durable Consumers:** <!-- List durable pull consumers (`DeliverAll`, `AckExplicit`) and subjects, or `None`. -->
- **Low-Cardinality Prometheus Metrics (`ADR-0004`):** <!-- List `princesspink_<domain>_<metric>_<unit>` metrics exported via `libs/telemetry` (zero `user_uuid`, `character_uuid`, `group_id`, or `ejaculation_id` labels). -->

---

## Eco Modus Tier & Lifecycle Behavior

- **Activation Tier (`ADR-0018`):** `Tier <0|1|2|2A|2B|3|4A|4B>` (`<tier-id>`).
- **Wake Triggers & Scale-Down Guards:** <!-- Document Always-On Core status or authenticated/internal wake triggers, active scale-down guards, and idle/logout cooldowns. -->
- **Startup & Connection Pool Discipline:** Fast cold-start (`startupProbe` `/readyz`, `periodSeconds: 1`), bounded `pgxpool` `MinConns` (`0` or `1`) paired with PgBouncer *(if stateful)*, and `ML-DSA-65` + `SHA-384` manifest verification for read-only SQLite reference DBs *(if applicable)*.
- **Graceful `SIGTERM` Drain (`terminationGracePeriodSeconds: 60`):** `telemetry.Runtime.MarkNotReady()` (`/readyz` → `503`) → `grpcutil.Server.MarkNotServing()` → drain HTTP/Gin & WebSockets (`CloseGoingAway 1001`) → `GracefulStop` gRPC → drain outbox/workers/NATS (`Drain()`) → flush writable SQLite (`PRAGMA wal_checkpoint(TRUNCATE)` + `ppenc-stream1` Blob upload) → `telemetry.Shutdown(ctx)` → close DB pool & zeroize key material.

---

## CLI Subcommands

```bash
# Start the runtime server (and background workers)
<service-name> serve

# Verify PostgreSQL 19+ baseline, apply embedded SQL migrations, and initialize encryption keys (if stateful)
<service-name> migrate

# Execute idempotent first-run setup seeding (if applicable; ADR-0017)
<service-name> bootstrap

# Probe local loopback /readyz endpoint inside shell-less distroless containers
<service-name> healthcheck

# Print embedded semantic version, Git commit, and UTC build timestamp
<service-name> version
```

---

## Operational Configuration (`libs/config` & `*_FILE` Secrets)

All operational settings load via typed `libs/config` (`config.Load`) with paired `*_FILE` secret/KEK indirection (Azure Key Vault Secrets Store CSI in AKS; `.local/secrets/` locally) and fail-fast cloud guardrails. Biological, genetic, actuarial, and clinical simulation constants are **never** stored in environment variables.

| Variable Group | Environment Variables (`*_FILE` supported for secrets) | Purpose / Defaults |
| :--- | :--- | :--- |
| **Service Identity** | `SERVICE_NAME`, `SERVICE_NAMESPACE`, `ENVIRONMENT`, `SERVICE_INSTANCE_ID` | Canonical microservice name, namespace/subnet, deployment tier (`local`, `dev`, `staging`, `prod`), and instance ID. |
| **Server & TLS** | `SERVER_HOST`, `SERVER_HTTP_PORT`, `SERVER_GRPC_PORT`, `SERVER_ADMIN_PORT`, `SERVER_*_TIMEOUT`, `SERVER_TLS_*`, `SERVER_MTLS_ENABLED`, `TLS_PQ_REQUIRED`, `TLS_ALLOW_PURE_MLKEM1024` | Listener ports (`8080`/`50051`/`9090`), timeouts, and mandatory cloud PQ Hybrid TLS 1.3 / mTLS (`ADR-0012`, `ADR-0024`). |
| **Outbound gRPC Client TLS** | `GRPC_CLIENT_TLS_ENABLED`, `GRPC_CLIENT_MTLS_ENABLED`, `GRPC_CLIENT_TLS_MIN_VERSION`, `GRPC_CLIENT_TLS_CERT_FILE`, `GRPC_CLIENT_TLS_KEY_FILE`, `GRPC_CLIENT_TLS_CA_FILE`, `GRPC_CLIENT_TLS_SERVER_NAME` | Optional shared `libs/config.GRPCClientTLSConfig` overrides layered over `ServerConfig` / `EncryptionConfig` (`ADR-0005`, `ADR-0012`, `ADR-0024`). *(Omit if no outbound gRPC calls.)* |
| **PostgreSQL 19+** | `DB_HOST`, `DB_PORT`, `DB_NAME`, `DB_USER`, `DB_PASSWORD[_FILE]`, `DB_DSN[_FILE]`, `DB_AUTH_MODE`, `DB_SSLMODE`, `DB_SSLROOTCERT_FILE`, `DB_TLS_MIN_VERSION`, `DB_IO_METHOD`, `DB_IO_MIN_WORKERS`, `DB_IO_MAX_WORKERS`, `DB_POOL_*` | PG 19+ (`io_method=worker`), `verify-full` TLS 1.3, and PgBouncer-safe pool sizing (`ADR-0001`). *(Omit if stateless.)* |
| **Quantum-Safe Encryption** | `<SCHEMA>_KEK_FILE`, `<SCHEMA>_DEK_KEYRING_FILE`, `<SCHEMA>_BIDX_KEY_FILE`, `<SCHEMA>_ENCRYPTION_AEAD_ALG`, `<SCHEMA>_TLS_PQ_REQUIRED` | Isolated per-context Root KEK, optional 48-byte blind-index key, and `AES_256_GCM` / `XCHACHA20_POLY1305` (`ADR-0024`). *(Omit if stateless.)* |
| **NATS JetStream** | `NATS_URL`, `NATS_CLUSTER_NAME`, `NATS_CLIENT_NAME`, `NATS_TOKEN[_FILE]`, `NATS_CREDS_FILE`, `NATS_TLS_*`, `NATS_MTLS_ENABLED`, `NATS_CONNECT_TIMEOUT`, `NATS_RECONNECT_WAIT`, `NATS_MAX_RECONNECTS`, `NATS_DRAIN_TIMEOUT` | Encrypted JetStream connectivity (`tls://`, PQ Hybrid mTLS in cloud). *(Omit if unused.)* |
| **Observability & Logging** | `OTEL_EXPORTER_OTLP_*`, `OTEL_TRACE_SAMPLE_RATIO`, `TELEMETRY_*`, `LOG_LEVEL`, `LOG_FORMAT`, `LOG_ADD_SOURCE` | OTel W3C tracing, Prometheus `/metrics`, and `log/slog` JSON stdout logging (`ADR-0003`, `ADR-0004`). |
| **Eco Modus** | `ECO_MODE_ENABLED`, `ECO_MODE_PROFILE`, `ECO_MODE_IDLE_COOLDOWN`, `ECO_MODE_LOGOUT_COOLDOWN`, `ECO_MODE_WAKE_TIMEOUT`, `ECO_MODE_SHUTDOWN_GRACE_PERIOD`, `ECO_STATS_MAX_BACKLOG_LAG`, `ECO_PREWARM_CHAT_ON_LOGIN` | Scale-to-zero drain, wake SLO, and policy settings (`ADR-0018`). |
| **Service-Specific** | `<SERVICE_SPECIFIC_ENV_VARS>` | Document every service-specific setting, valid range, and default. |

---

## Local Verification Commands

Run all Linux-only quality gates from the repository root (`GOOS=linux` enforced by root [`Makefile`](../../Makefile)):

```bash
# Full CI quality gate (fmt-check, goimports-check, vet, lint, gosec, test-cover [70%–90% coverage + -race], vuln)
GOWORK=off make check SERVICE=<service-name>

# Run Linux race-enabled tests and enforce 70%–90% statement coverage
GOWORK=off make test-cover SERVICE=<service-name>

# Render Go package documentation across all internal packages
GOWORK=off make doc SERVICE=<service-name>

# Verify SemVer discovery and VERSION hygiene
make versions

# Build static Linux binary with embedded VERSION/Commit/BuildDate
GOWORK=off make build SERVICE=<service-name>

# Run deterministic fixed-seed simulation cohort tests (if applicable)
GOWORK=off make test-sim SERVICE=<service-name>

# Run containerized Testcontainers integration tests (postgres:19-alpine + NATS JetStream)
GOWORK=off make test-integration SERVICE=<service-name>

# Run JetBrains Qodana Go static analysis (when qodana CLI is installed)
make qodana SERVICE=<service-name>

# Build and Trivy-scan static Linux container image
make docker-build SERVICE=<service-name>
make docker-scan SERVICE=<service-name>
```

---

## Related ADRs

- [`ADR-0001`](../../docs/architecture/ADR-0001-minimum-postgresql-version.md) — Minimum PostgreSQL 19+ baseline (`uuidv7()`, `RETURNING OLD, NEW`, `io_method=worker`).
- [`ADR-0003`](../../docs/architecture/ADR-0003-shared-logging-library.md) — Shared `log/slog` structured non-PII logging (`libs/logging`).
- [`ADR-0004`](../../docs/architecture/ADR-0004-shared-opentelemetry-observability.md) — Shared OpenTelemetry tracing, low-cardinality metrics & probes (`libs/telemetry`).
- [`ADR-0005`](../../docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md) — Shared `buf`-governed Protobuf contracts & PQ mTLS gRPC (`libs/proto`).
- [`ADR-0006`](../../docs/architecture/ADR-0006-shared-configuration-library.md) — Shared 12-Factor typed configuration & `*_FILE` secret loading (`libs/config`).
- [`ADR-0007`](../../docs/architecture/ADR-0007-shared-uuid-utilities.md) — Shared RFC 9562 UUIDv7 utilities (`libs/uuid`).
- [`ADR-0008`](../../docs/architecture/ADR-0008-multi-module-makefile-build-automation.md) & [`ADR-0009`](../../docs/architecture/ADR-0009-github-actions-ci-cd.md) — Multi-module `Makefile` parity & Linux-only CI/CD pipelines.
- [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md) — Pure-Go sole programming language & Linux-only static binaries (`CGO_ENABLED=0`).
- [`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md) & [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) — 1:1 private subnet isolation, PQ Hybrid TLS 1.3/mTLS & column/field AEAD encryption (`libs/crypto`).
- [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md) — Compulsory Go & open-source source code documentation standards.
- [`ADR-0017`](../../docs/architecture/ADR-0017-system-setup-and-bootstrap-process.md) — Idempotent setup & migrator/app least-privilege role split.
- [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md) — Eco Modus tier activation, `/readyz` probes & `SIGTERM` graceful drain.
- [`ADR-0022`](../../docs/architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md) — WebSocket classification (`USER_FACING` vs. `INTERNAL_DATA_TRANSFER`).
