# ADR-0006: Shared Configuration Library (`libs/config`)

- **Status:** Accepted *(Amended 2026-12-05 — PostgreSQL 19+ AIO Guardrails, Post-Quantum Hybrid TLS 1.3 Enforcement & `EncryptionConfig` Key File Indirection per [ADR-0001](ADR-0001-minimum-postgresql-version.md) & [ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md))*
- **Date:** 2026-11-22
- **Amended:** 2026-12-05
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/Concept.md`](../Concept.md), [`docs/SETUP.md`](../SETUP.md), [`README.md`](../../README.md), [`ADR-0001`](ADR-0001-minimum-postgresql-version.md), [`ADR-0003`](ADR-0003-shared-logging-library.md), [`ADR-0004`](ADR-0004-shared-opentelemetry-observability.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0016`](ADR-0016-technical-system-administration.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0022`](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md), [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)

---

## Context

Every PrincessPink microservice runs across multiple environments—local developer machines, Docker Compose / `kind`, GitHub Actions CI, and **Azure Kubernetes Service (AKS)** (`dev`, `staging`, `prod`)—and integrates with shared platform infrastructure:

- **Azure Database for PostgreSQL Flexible Server (19+)** with Microsoft Entra ID / `SCRAM-SHA-256` authentication and auto-scaling `worker` I/O (`io_min_workers` / `io_max_workers`; [ADR-0001](ADR-0001-minimum-postgresql-version.md)).
- **Azure Key Vault Premium (FIPS 140-3 Level 3 HSM-backed keys) + Secrets Store CSI Driver**, which mounts database credentials, `ML-DSA-65`/`Ed25519` JWT signing keys, per-bounded-context KEKs/DEKs (`ADR-0024`), and TLS/mTLS certificates as **files** inside AKS pods (Concept §6.2).
- **NATS JetStream**, **OpenTelemetry Collector**, **SQLite** database paths (read-only reference DBs, writable `StatefulSet` PVCs, Egg-Reserve and Ejaculation artifact storage), and build-time service versions (`VERSION`, `Commit`, `BuildDate`).

At the same time, Concept §4.4 requires a strict separation between **operational runtime configuration** (ports, timeouts, endpoints, secrets) and **versioned scientific simulation parameters** (e.g., luteal phase distributions, mutation rates, receptor-binding thresholds).

---

## Decision

PrincessPink establishes a shared Go module **`libs/config`** implementing a **12-Factor, environment-variable-first, strongly typed configuration loader** with native support for **file-mounted secrets** (Azure Key Vault CSI Driver), **fail-fast startup validation**, and reusable infrastructure config structs.

### 1. Configuration Loading & Precedence

- **Typed Struct Binding:** Each microservice defines a Go `Config` struct embedding relevant shared blocks from `libs/config` (e.g., `ServiceInfo`, `ServerConfig`, `GRPCClientTLSConfig` [covering optional `GRPC_CLIENT_TLS_*` and `GRPC_CLIENT_MTLS_ENABLED` outbound gRPC TLS overrides layered over `ServerConfig`/`EncryptionConfig` via `ResolveForServer`/`ResolveWithEncryption`], `WebSocketConfig` [covering `AllowedOrigins`, `MaxMessageBytes`, `ReadTimeout`, `WriteTimeout`, `PingInterval`, `MaxConnectionsPerUser`, and mandatory `wss://` PQ hybrid mTLS/TLS 1.3 per [ADR-0022](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md) & [ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)], `PostgresConfig`, `EncryptionConfig` [covering per-context `*_KEK_FILE`, `*_DEK_KEYRING_FILE`, `*_BIDX_KEY_FILE`, `ENCRYPTION_AEAD_ALG`, and `TLS_PQ_REQUIRED` per [ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)], `NATSConfig`, `TelemetryConfig`, `LogConfig`, `SQLiteConfig`, `SysAdminAzureConfig` covering `SYSADMIN_AZURE_PROVIDER`, `SYSADMIN_AZURE_AUTH_MODE`, `SYSADMIN_AZURE_TENANT_ID`, `SYSADMIN_AZURE_CLIENT_ID`, `SYSADMIN_AZURE_SUBSCRIPTION_ID`, `SYSADMIN_AZURE_RESOURCE_GROUP`, `SYSADMIN_AZURE_CLIENT_CERT_FILE`, and `SYSADMIN_REQUIRE_DUAL_APPROVAL` per [ADR-0016](ADR-0016-technical-system-administration.md), and `EcoModeConfig` covering `ECO_MODE_ENABLED`, `ECO_MODE_PROFILE`, `ECO_MODE_IDLE_COOLDOWN`, `ECO_MODE_LOGOUT_COOLDOWN`, `ECO_MODE_WAKE_TIMEOUT`, `ECO_MODE_SHUTDOWN_GRACE_PERIOD`, `ECO_STATS_MAX_BACKLOG_LAG`, and `ECO_PREWARM_CHAT_ON_LOGIN` per [ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)) annotated with explicit struct tags (`env:"..."`, `default:"..."`, `required:"true"`).
- **Environment-First with `*_FILE` Secret Indirection:** For any secret field (e.g., `DB_PASSWORD`, `JWT_SIGNING_KEY`, per-context `<SCHEMA>_KEK` / `<SCHEMA>_BIDX_KEY`, `NATS_TOKEN`, `STATS_HMAC_PEPPER`, optional `SYSADMIN_AZURE_CLIENT_CERT`, and ephemeral Stage 5 `BOOTSTRAP_ADMIN_EMAIL` / `BOOTSTRAP_ADMIN_PASSWORD` per [ADR-0017](ADR-0017-system-setup-and-bootstrap-process.md)), `libs/config` supports a paired `*_FILE` variable (e.g., `DB_PASSWORD_FILE=/mnt/secrets-store/db-password`). When `*_FILE` is set, `libs/config` reads and trims the mounted secret file from the AKS **Secrets Store CSI Driver** (or local untracked `.local/secrets/` / Docker secret) so secrets are never passed as plaintext Kubernetes environment variables or CLI arguments. In `dev`/`staging`/`prod`, `SysAdminAzureConfig` fails fast if `local_mock` or plaintext static client secrets are supplied.
- **No Implicit `.env` Loading in Production:** Local development may opt into a local `.env` file via `Makefile` / Docker Compose, but `libs/config` never silently reads workspace files in container builds.

### 2. Fail-Fast Validation & Safe Redaction

- **Startup Validation, Post-Quantum TLS & Cloud Encryption Guardrails ([ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [ADR-0022](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md), [ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)):** `config.Load[T](ctx)` validates all required fields, port ranges, URLs, positive timeouts, and enum values (`ENVIRONMENT`, `LOG_LEVEL`) before the service opens network listeners—and **fails fast** in all cloud environments (`dev`, `staging`, `prod`) if TLS 1.3 / mTLS or Post-Quantum Hybrid key exchange (`TLS_PQ_REQUIRED=true` enforcing `tls.SecP384r1MLKEM1024`, `tls.X25519MLKEM768`, `tls.SecP256r1MLKEM768`, optional `tls.MLKEM1024`) is disabled, if required `EncryptionConfig` KEK/DEK key files are missing/weak, or if insecure flags are supplied on `ServerConfig`, `GRPCClientTLSConfig`, `WebSocketConfig` (rejecting plaintext `ws://` for both user-facing and internal data-transfer WebSockets, and rejecting wildcard `*` `AllowedOrigins`), `PostgresConfig`, `NATSConfig`, or `TelemetryConfig`. Invalid configuration exits immediately with a clear, non-secret error message so Kubernetes surfaces misconfigurations during rollout.
- **PostgreSQL 19+ Guardrails ([ADR-0001](ADR-0001-minimum-postgresql-version.md), [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)):** `PostgresConfig` enforces TLS 1.3 (`sslmode=verify-full` across all cloud environments `dev`/`staging`/`prod`), supports Microsoft Entra ID token auth alongside DSN credentials over the private `snet-postgresql` subnet, configures PostgreSQL 19 auto-scaling AIO (`io_min_workers`/`io_max_workers` with `io_method = worker`), and explicitly rejects removed PG 18 `io_workers` as well as `io_uring` settings incompatible with Azure Flexible Server.
- **Secret-Safe `slog.LogValuer`:** Sensitive fields use a `config.Secret` wrapper type whose `String()`, `MarshalJSON()`, and `LogValue()` methods always return `"[REDACTED]"`, preventing accidental secret leakage in startup logs or panic dumps.

### 3. Build Metadata & Scientific Parameter Boundary

- **Build-Time Version Metadata (`config.BuildInfo`):** Standardizes the `-ldflags`-injected variables (`Version`, `Commit`, `BuildDate`) populated by `Makefile` ([ADR-0008](ADR-0008-multi-module-makefile-build-automation.md)) and propagates them automatically to `libs/logging`, `libs/telemetry`, `/healthz`, and gRPC `service_version` fields.
- **Strict Separation from Scientific Parameters:** `libs/config` is strictly for **operational/deployment settings**. Biological and genetic model constants (e.g., crossover rates, menarche distributions, actuarial life tables, receptor-binding matrices) are **not** stored as environment variables; they live as versioned scientific reference datasets (ML-DSA-65-signed read-only SQLite reference DBs or versioned `GROUP.simulation_config` JSONB payloads in PostgreSQL 19+) so simulation runs remain scientifically reproducible and auditable (Concept §4.4).

---

## Options Considered

| Option | Description | Evaluation |
| :--- | :--- | :--- |
| **1. Typed Struct-Tag Env + File-Secret Loader (`libs/config`)** | Lightweight Go generic `config.Load[T]()` using typed structs, `*_FILE` secret resolution, `config.Secret` redaction, and fail-fast validation (built on stdlib or a minimal zero-bloat parser like `caarlos0/env`). | **Selected.** Minimal dependency footprint, idiomatic Kubernetes/12-Factor workflow, native Azure Key Vault CSI file support, compile-time type safety, and zero hidden global state. |
| **2. `github.com/spf13/viper`** | Feature-rich configuration framework supporting YAML/TOML/JSON files, flags, env vars, and remote watchers. | **Rejected.** Pulls a large transitive dependency tree into every `distroless/static` microservice, encourages mutable global state (`viper.Get*`), and adds unnecessary file-format complexity for Kubernetes workloads. |
| **3. Raw `os.Getenv` in Each Microservice** | Parse and validate environment variables manually in every service's `main.go`. | **Rejected.** Duplicates parsing, default handling, secret file loading, and validation across 25+ microservices; leads to inconsistent variable names and silent misconfigurations. |
| **4. Centralized Dynamic Config Server (Consul / etcd)** | Fetch runtime configuration over the network from a dedicated config service. | **Rejected.** Adds an extra stateful failure domain on AKS when Kubernetes ConfigMaps, Azure Key Vault CSI Driver, and immutable rolling deployments already solve operational configuration cleanly. |

---

## Rationale & Alignment with PrincessPink Requirements

1. **Azure Key Vault & Zero-Trust Alignment (Concept §6.2 & §6.3):**
   First-class `*_FILE` secret loading integrates cleanly with AKS's Azure Key Vault Secrets Store CSI Driver and read-only root filesystems without exposing secrets in `kubectl describe pod` or process environment dumps.
2. **Low Boilerplate Across 25+ Microservices (Concept §8):**
   Reusable embedded config blocks (`ServerConfig`, `PostgresConfig`, `NATSConfig`, `TelemetryConfig`, `SQLiteConfig`) keep new `attr-*` and `sim-*` services concise and uniformly configurable.
3. **Scientific Reproducibility (Concept §4.4):**
   Drawing an explicit boundary between operational config (`libs/config`) and versioned scientific datasets ensures that deployment tuning (e.g., timeouts, log levels) cannot silently alter biological simulation outcomes.

---

## Consequences

### Positive
- Every microservice shares identical environment variable naming conventions, startup validation behavior, and build-version metadata.
- Secrets loaded from Azure Key Vault CSI volumes are protected from accidental logging via `config.Secret`.
- Minimal dependency footprint keeps `govulncheck` clean and container images small.

### Trade-offs & Operational Notes
- **Restart-on-Config-Change Model:** Operational configuration is loaded once at startup (immutable for the pod's lifetime); changing a Kubernetes ConfigMap or rotated secret triggers a standard rolling pod restart (or, for short-lived Entra ID DB tokens / TLS certs, uses dedicated credential refresh hooks rather than mutating global config).
- **Documentation Discipline:** Each service should document its accepted environment variables (or support a `--print-config-schema` / generated reference) so Helm/Kustomize manifests stay synchronized with struct tags.
