# Local Linux Development Stack (`compose.yaml` & `deploy/local/`)

- **Governing Specifications:** [`ADR-0001`](../../docs/architecture/ADR-0001-minimum-postgresql-version.md) (PostgreSQL 19+), [`ADR-0004`](../../docs/architecture/ADR-0004-shared-opentelemetry-observability.md) (OpenTelemetry & Prometheus), [`ADR-0008`](../../docs/architecture/ADR-0008-multi-module-makefile-build-automation.md) (`Makefile`), [`ADR-0010`](../../docs/architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md) (`user-admin`), [`ADR-0017`](../../docs/architecture/ADR-0017-system-setup-and-bootstrap-process.md) (System Setup & Role Isolation), [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md) (Linux-Only Policy), [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) (Quantum-Safe Encryption at Rest & Per-Context KEKs), and [`docs/SETUP.md` §3.2](../../docs/SETUP.md#32-phase-1-local-linux-runtime-setup-make-dev-up--make-setup-local)

---

## Purpose

This directory contains the declarative configuration, PostgreSQL 19+ initialization SQL, NATS JetStream stream manifests, optional local observability configuration, and idempotent local secret bootstrap scripts used by root [`compose.yaml`](../../compose.yaml) to run PrincessPink's local Linux backing infrastructure without any cloud dependencies.

---

## Services & Loopback Endpoints

All host-published ports bind strictly to `127.0.0.1`:

| Service | Image | Profile | Host Loopback Endpoint(s) | Purpose |
| :--- | :--- | :--- | :--- | :--- |
| **`postgres`** | `postgres:19-alpine` | *(default)* | `127.0.0.1:5432` (`POSTGRES_PORT`) | PostgreSQL 19+ (`PGDATA` under `/var/lib/postgresql`, `data_checksums = on`, `io_method = worker`, `io_min_workers=2`, `io_max_workers=8`, native `uuidv7()`, `btree_gist` relocated in `character_registry`), with 4 isolated schemas (`user_admin`, `website`, `chat`, `character_registry`) and 10 login roles (9 least-privilege domain roles + `postgres`) reconciled idempotently via `postgres-init`. |
| **`postgres-init`** | `postgres:19-alpine` | *(default, one-shot)* | — | Idempotently runs [`deploy/local/postgres/init-schemas.sh`](postgres/init-schemas.sh) against existing or fresh volumes to ensure all 4 Phase 1–2 schemas and 10 login roles match `initdb/` SQL. |
| **`nats`** | `nats:2-alpine` | *(default)* | `127.0.0.1:4222` (`NATS_PORT`), `127.0.0.1:8222` (`NATS_MONITOR_PORT`) | NATS Server with JetStream (`-js`) and native AES-256 disk encryption (`jetstream { cipher: aes ... }`) backed by `.local/secrets/nats-js-key`. |
| **`nats-init`** | `natsio/nats-box:0.19.5` | *(default, one-shot)* | — | Idempotently reconciles declarative stream manifests under `deploy/local/nats/streams/` (`USERS_GOVERNANCE`, `WEBSITE_EVENTS`, `CHAT_WORLD`, `CHAT_GROUP`, `CHAT_DM`, `SIMULATION_LIFECYCLE`, and `ECO_STATE` KV bucket). |
| **`user-admin-secrets`** | `alpine:latest` | `services` *(one-shot)* | — | Stages mode `0400` UID `65532:65532` secret volumes separating runtime secrets (`user-admin-app-password`, `kek-user-admin`, `user-admin-bidx-key`, `jwt-signing-key`) from one-shot job secrets (`user-admin-migrator-password`, `bootstrap-admin-*`). |
| **`user-admin`** | `princesspink.azurecr.io/user-admin` | `services` | `127.0.0.1:50051` (`USER_ADMIN_GRPC_PORT`), `127.0.0.1:9090` (`USER_ADMIN_ADMIN_PORT`) | Hardened non-root `distroless/static` (`65532:65532`, read-only rootfs, zero shell) `services/user-admin` runtime serving internal gRPC, `/healthz`, `/readyz`, `/metrics`, and NATS outbox relay. |
| **`otel-collector`** | `otel/opentelemetry-collector-contrib:0.142.0` | `observability` | `127.0.0.1:4317` (gRPC), `127.0.0.1:4318` (HTTP), `127.0.0.1:8889` (Prom), `127.0.0.1:13133` (health) | Optional local OTLP receiver & Prometheus metrics bridge. |
| **`prometheus`** | `prom/prometheus:v3.16.0` | `observability` | `127.0.0.1:9091` (`PROMETHEUS_PORT`) | Optional local Prometheus UI scraping OTel Collector and local host Go services on `:9090/metrics`. |

---

## Local Synthetic Secrets & Per-Context KEKs (`.local/secrets/`)

Running `make dev-up` executes [`deploy/local/init-secrets.sh`](init-secrets.sh) idempotently before starting containers. It creates `.local/secrets/` (`0700`, gitignored via root [`.gitignore`](../../.gitignore)) with mode `0600` files without ever overwriting existing non-empty files:

- **PostgreSQL 19+ local synthetic passwords (256-bit hex):**
  - `.local/secrets/pg-superuser-password`
  - `.local/secrets/user-admin-migrator-password` / `.local/secrets/user-admin-app-password`
  - `.local/secrets/website-migrator-password` / `.local/secrets/website-app-password`
  - `.local/secrets/chat-migrator-password` / `.local/secrets/chat-world-registry-app-password` / `.local/secrets/chat-service-app-password`
  - `.local/secrets/character-registry-migrator-password` / `.local/secrets/character-registry-app-password`
- **NATS JetStream AES-256 disk encryption & `refdata` signing keys:**
  - `.local/secrets/nats-js-key` (256-bit hex)
  - `.local/secrets/refdata-signing-key` (local development FIPS 204 `ML-DSA-65` reference dataset key)
- **`user-admin` identity, JWT & ephemeral bootstrap secrets (`0600`):**
  - `.local/secrets/user-admin-bidx-key` (`USER_ADMIN_BIDX_KEY_FILE`, 512-bit hex)
  - `.local/secrets/jwt-signing-key` (`JWT_SIGNING_KEY_FILE`, FIPS 204 `ML-DSA-65` PKCS#8 PEM)
  - `.local/secrets/bootstrap-admin-email` (`BOOTSTRAP_ADMIN_EMAIL_FILE`)
  - `.local/secrets/bootstrap-admin-password` (`BOOTSTRAP_ADMIN_PASSWORD_FILE`, 192-bit CSPRNG hex)
- **Isolated per-bounded-context synthetic Root KEKs for `ADR-0024` parity (512-bit hex):**
  - `.local/secrets/kek-user-admin` (`USER_ADMIN_KEK_FILE`)
  - `.local/secrets/kek-website` (`WEBSITE_KEK_FILE`)
  - `.local/secrets/kek-chat` (`CHAT_KEK_FILE`)
  - `.local/secrets/kek-character-registry` (`CHARACTER_REGISTRY_KEK_FILE`)
  - `.local/secrets/kek-economy` (`ECONOMY_KEK_FILE` — provisioned in Phase 3 alongside the `economy` schema, `economy_migrator`/`economy_app` roles, and `ECONOMY_EVENTS` JetStream stream per [`ADR-0026`](../../docs/architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md))
  - `.local/secrets/kek-sim-clock` (`SIM_CLOCK_KEK_FILE`)
  - `.local/secrets/kek-gamification` (`GAMIFICATION_KEK_FILE`)
  - `.local/secrets/kek-stats` (`STATS_KEK_FILE`)
  - `.local/secrets/kek-sysadmin` (`SYSADMIN_KEK_FILE`)
  - `.local/secrets/kek-sqlite-gametes` (`SQLITE_GAMETES_KEK_FILE`)
- **Optional user-supplied local developer tokens (never created or overwritten by `init-secrets.sh`):**
  - `.local/secrets/qodana-token` (`QODANA_TOKEN_FILE`, mode `0600`) — Optional Qodana Cloud project token loaded automatically by `make qodana` when `QODANA_TOKEN` is unset (recommended for local runs and JetBrains Junie sessions; `.local` is excluded from Qodana scans in [`qodana.yaml`](../../qodana.yaml)).

> **Never commit `.local/` or `.env` files to Git.**

---

## Common Commands

```bash
# Start default Linux backing stack (PostgreSQL 19+, AES-256 encrypted NATS JetStream, USERS_GOVERNANCE)
make dev-up

# Idempotently initialize secrets, migrate PG 19+, seal SYSTEM_ADMIN bootstrap, and start user-admin container
make setup-local

# Run non-destructive Phase 1 Stage 8 verification (PG 19+, 23 tables/triggers/REVOKE, /healthz, /readyz, gRPC, gdpr-sweep --dry-run)
make setup-verify

# Reset local Compose volumes & generated .local/secrets (guarded strictly to ENVIRONMENT=local; preserves qodana-token)
make setup-reset-local

# Start backing stack plus optional local OpenTelemetry Collector and Prometheus
COMPOSE_PROFILES=observability make dev-up

# Stop containers cleanly while preserving named volumes (postgres_data, nats_data, prometheus_data)
make dev-down

# Inspect PostgreSQL 19+ baseline settings
docker compose exec postgres psql -U postgres -d princesspink -c \
  "SELECT current_setting('server_version_num'), current_setting('data_checksums'), current_setting('io_method'), current_setting('io_min_workers'), current_setting('io_max_workers'), uuidv7();"

# Verify USERS_GOVERNANCE stream configuration
docker compose run --rm --entrypoint nats nats-init --server=nats://nats:4222 stream info USERS_GOVERNANCE
```
