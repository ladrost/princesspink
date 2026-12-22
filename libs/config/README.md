# `libs/config` — Shared 12-Factor Typed Configuration & Secret Library

- **Module Path:** `github.com/ladrost/princesspink/libs/config`
- **Module Version:** [`VERSION`](VERSION) (`0.1.3`, Go module tag format `libs/config/v<VERSION>`)
- **Changelog:** [`CHANGELOG.md`](CHANGELOG.md)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off` in CI; optional local gitignored `go.work`; zero third-party dependencies; Linux-only per [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Governing Specifications:** [`docs/Concept.md`](../../docs/Concept.md), [`ADR-0001`](../../docs/architecture/ADR-0001-minimum-postgresql-version.md), [`ADR-0003`](../../docs/architecture/ADR-0003-shared-logging-library.md), [`ADR-0004`](../../docs/architecture/ADR-0004-shared-opentelemetry-observability.md), [`ADR-0006`](../../docs/architecture/ADR-0006-shared-configuration-library.md), [`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0016`](../../docs/architecture/ADR-0016-technical-system-administration.md), [`ADR-0017`](../../docs/architecture/ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0022`](../../docs/architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md), [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)

---

## Purpose & Bounded Responsibility

`libs/config` provides PrincessPink's uniform **12-Factor, environment-variable-first, strongly typed configuration loader** for all microservices. It replaces Viper, scattered `os.Getenv` calls, and implicit `.env` loading with a single zero-dependency stdlib loader that validates operational settings fail-fast before any network listener opens.

Key capabilities:

1. **Typed Generic Loader & Paired `*_FILE` Secret Indirection:** `config.Load[T](ctx)` (and `config.LoadWithOptions[T](ctx, opts...)`) binds exported struct fields via explicit struct tags (`env`, `default`, `required`, `envPrefix`, `envSeparator`). For every `env:"<NAME>"` field not already ending in `_FILE`, it resolves **`<NAME>_FILE` first** (reading, size-bounding, and trimming files mounted by the AKS Azure Key Vault Secrets Store CSI Driver or untracked `.local/secrets/` files), then `<NAME>`, then `default`.
2. **Secret Redaction (`config.Secret`):** Sensitive fields wrapped in `config.Secret` unconditionally emit `"[REDACTED]"` across `String()`, `GoString()`, `MarshalJSON()`, `MarshalText()`, and `LogValue()` (`log/slog`), with raw access gated strictly behind explicit `Expose()`.
3. **Standardized Build Metadata (`config.BuildInfo`):** Aligns link-time `Version`, `Commit`, and `BuildDate` variables with root `Makefile` `-ldflags` (`ADR-0008`) for uniform propagation into `libs/logging`, `libs/telemetry`, `/healthz`, and gRPC `service_version` metadata.
4. **Twelve Reusable Shared Configuration Blocks:**
   - `ServiceInfo` (`SERVICE_NAME`, `SERVICE_NAMESPACE`, `ENVIRONMENT`, `SERVICE_INSTANCE_ID`)
   - `ServerConfig` (`SERVER_HOST`, `SERVER_HTTP_PORT`, `SERVER_GRPC_PORT`, `SERVER_ADMIN_PORT`, timeouts, PQ Hybrid TLS 1.3 / mTLS flags, `TLS_PQ_REQUIRED`, `TLS_ALLOW_PURE_MLKEM1024`, cert paths)
   - `GRPCClientTLSConfig` (`GRPC_CLIENT_TLS_ENABLED`, `GRPC_CLIENT_MTLS_ENABLED`, `GRPC_CLIENT_TLS_MIN_VERSION`, `GRPC_CLIENT_TLS_CERT_FILE`, `GRPC_CLIENT_TLS_KEY_FILE`, `GRPC_CLIENT_TLS_CA_FILE`, `GRPC_CLIENT_TLS_SERVER_NAME`; `ResolveForServer`, `ResolveWithEncryption`, `ApplyTo`; `ADR-0005`, `ADR-0012`, `ADR-0024`)
   - `WebSocketConfig` (`WS_CLASS`, `WS_ENDPOINT`, `WS_ALLOWED_ORIGINS`, `WS_MAX_MESSAGE_BYTES`, `WS_READ_TIMEOUT`, `WS_WRITE_TIMEOUT`, `WS_PING_INTERVAL`, `WS_PONG_TIMEOUT`, `WS_MAX_CONNECTIONS_PER_USER`, PQ Hybrid TLS 1.3 / mTLS flags; `ADR-0022`, `ADR-0024`)
   - `PostgresConfig` (`DB_HOST`, `DB_PORT`, `DB_NAME`, `DB_USER`, `DB_PASSWORD` / `DB_PASSWORD_FILE`, `DB_DSN` / `DB_DSN_FILE`, `DB_AUTH_MODE`, `DB_SSLMODE`, `DB_SSLROOTCERT_FILE`, `DB_TLS_MIN_VERSION`, `DB_IO_METHOD`, `DB_IO_MIN_WORKERS`, `DB_IO_MAX_WORKERS`, deprecated `DB_IO_WORKERS` guardrail, pool & timeout settings; `ADR-0001`)
   - `EncryptionConfig` (`KEK_FILE` / `KEK`, `DEK_KEYRING_FILE` / `DEK_KEYRING`, `BIDX_KEY_FILE` / `BIDX_KEY`, `ENCRYPTION_AEAD_ALG` [`AES_256_GCM` | `XCHACHA20_POLY1305`], `TLS_PQ_REQUIRED`, `TLS_ALLOW_PURE_MLKEM1024`; `ADR-0024`)
   - `NATSConfig` (`NATS_URL`, `NATS_CLUSTER_NAME`, `NATS_CLIENT_NAME`, `NATS_TOKEN` / `NATS_TOKEN_FILE`, `NATS_CREDS_FILE`, PQ Hybrid TLS 1.3 / mTLS flags, reconnect & drain timeouts)
   - `TelemetryConfig` (`OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_INSECURE`, OTLP PQ Hybrid TLS 1.3 / mTLS flags, `OTEL_TRACE_SAMPLE_RATIO`, `TELEMETRY_METRICS_ENABLED`, `TELEMETRY_METRICS_TLS_ENABLED`, `TELEMETRY_ADMIN_PORT`, `TELEMETRY_SHUTDOWN_TIMEOUT`; `ADR-0004`, `ADR-0024`)
   - `LogConfig` (`LOG_LEVEL`, `LOG_FORMAT`, `LOG_ADD_SOURCE`; `ADR-0003`)
   - `SQLiteConfig` (`SQLITE_REFERENCE_DIR`, `SQLITE_DATA_DIR`, `SQLITE_MANIFEST_FILE`, `SQLITE_READ_ONLY`, `SQLITE_JOURNAL_MODE`, `SQLITE_SYNCHRONOUS`, `SQLITE_BUSY_TIMEOUT`, `SQLITE_CHECKPOINT_ON_SHUTDOWN`, `SQLITE_BLOB_ENDPOINT`)
   - `EcoModeConfig` (`ECO_MODE_ENABLED`, `ECO_MODE_PROFILE`, `ECO_MODE_IDLE_COOLDOWN`, `ECO_MODE_LOGOUT_COOLDOWN`, `ECO_MODE_WAKE_TIMEOUT`, `ECO_MODE_SHUTDOWN_GRACE_PERIOD`, `ECO_STATS_MAX_BACKLOG_LAG`, `ECO_PREWARM_CHAT_ON_LOGIN`; `ADR-0018`)
   - `SysAdminAzureConfig` (`SYSADMIN_AZURE_PROVIDER`, `SYSADMIN_AZURE_AUTH_MODE`, `SYSADMIN_AZURE_TENANT_ID`, `SYSADMIN_AZURE_CLIENT_ID`, `SYSADMIN_AZURE_SUBSCRIPTION_ID`, `SYSADMIN_AZURE_RESOURCE_GROUP`, `SYSADMIN_AZURE_CLIENT_CERT_FILE`, `SYSADMIN_AZURE_CLIENT_CERT`, `SYSADMIN_AZURE_CLIENT_SECRET`, `REQUIRE_ADMIN_MFA`, `SYSADMIN_REQUIRE_DUAL_APPROVAL`; `ADR-0016`)
5. **Cloud Fail-Fast Guardrails (`dev`, `staging`, `prod`):** `Load` and `ValidateCloudTLS` fail immediately before binding listeners if any cloud transport, cryptography, or authentication invariant is weakened:
   - Disabled TLS 1.3, disabled mTLS, `TLS_PQ_REQUIRED=false`, classical-only key exchange curves, or `TLSInsecureSkipVerify=true` on `ServerConfig`, `GRPCClientTLSConfig`, `NATSConfig`, `TelemetryConfig`, `WebSocketConfig`, `EncryptionConfig`, or `BuildServerTLSConfig`/`BuildClientTLSConfig` (`ADR-0012`, `ADR-0024`), as well as NUL bytes or unpaired client cert/key paths in `GRPCClientTLSConfig`.
   - Missing, unreadable, weak (< 256-bit KEK/DEK or < 384-bit blind-index key), zero-entropy, reused (`KEK == BIDX_KEY`), or non-file-mounted encryption keys in `EncryptionConfig` (`ADR-0024`).
   - Plaintext `ws://` endpoints, plaintext `http://` origins, empty `user_facing` `AllowedOrigins`, or wildcard `*` `AllowedOrigins` on `WebSocketConfig` (`ADR-0022`).
   - PostgreSQL `sslmode != verify-full` (in `DB_SSLMODE` or inside URI/libpq `DB_DSN`), removed PG 18 `DB_IO_WORKERS` / `io_workers` (`ErrUnsupportedPostgresParameter`), invalid `DB_IO_MIN_WORKERS`/`DB_IO_MAX_WORKERS` bounds, or forbidden `io_uring` in `DB_IO_METHOD` or `DB_DSN` (`ErrUnsupportedPostgresIOMethod`, `ADR-0001`).
   - Plaintext `nats://`/`ws://` broker URLs on `NATSConfig`.
   - `OTEL_EXPORTER_OTLP_INSECURE=true`, plaintext `http://`/`grpc://` OTLP endpoints, or unencrypted `/metrics` on `TelemetryConfig` (`ADR-0004`).
   - Non-JSON `LOG_FORMAT` in cloud (`ADR-0003`) or plaintext `http://` `SQLITE_BLOB_ENDPOINT`.
   - `local_mock`/`local_docker` providers, `local_mock`/`client_secret`/`static_secret` auth modes, non-empty `SYSADMIN_AZURE_CLIENT_SECRET` (or `*_FILE`), disabled `REQUIRE_ADMIN_MFA`, or missing Azure RG-scoped identity fields on `SysAdminAzureConfig` (`ADR-0016`).
6. **Shared Post-Quantum Hybrid TLS 1.3 Builders & Test PKI Fixtures:** `ParseTLSMinVersion`, `LoadCertPool`, `LoadKeyPair`, `IsPostQuantumCurve`, `PostQuantumHybridCurvePreferences`, `PostQuantumCurvePreferences`, `BuildServerTLSConfig`, and `BuildClientTLSConfig` assemble validated PEM CA bundles, classical and FIPS 204 `ML-DSA-65`/`ML-DSA-87` key pairs, and PQ Hybrid TLS 1.3 (`tls.SecP384r1MLKEM1024`, `tls.X25519MLKEM768`, `tls.SecP256r1MLKEM768`, optional `tls.MLKEM1024`) / mTLS configs consistently across `libs/telemetry`, `libs/proto/grpcutil`, and services; `libs/config/configtest` supplies both ephemeral ECDSA P-256 (`NewTestPKI`/`GeneratePKI`) and FIPS 204 `ML-DSA-87`/`ML-DSA-65` (`NewMLDSATestPKI`/`GenerateMLDSAPKI`) mTLS fixtures strictly for test packages.

---

## Operational vs. Scientific Parameter Boundary

> **Never place biological, genetic, actuarial, or clinical simulation constants in environment variables or `libs/config` structs.**

`libs/config` governs **operational runtime configuration only** (ports, timeouts, pool bounds, endpoints, TLS certs, and secret/KEK mounts). Scientific model constants live exclusively in versioned `ML-DSA-65`-signed read-only SQLite reference datasets or versioned `GROUP.simulation_config` JSONB payloads in PostgreSQL 19+ so simulation runs remain reproducible and auditable (`docs/Concept.md` §4.4, `ADR-0024`).

---

## Owned Schemas, Interfaces & Configuration

- **PostgreSQL Schemas / SQLite Artifacts Owned:** None (pure shared platform library).
- **Network / RPC / WebSocket / NATS Interfaces:** None (in-process Go library only).
- **Secrets & `.env` Hygiene:** Supports paired `*_FILE` reads (Azure Key Vault CSI / `.local/secrets/` mode `0600`); **never** silently reads `.env` files in container or local runs.

---

## Local Verification Commands

Run all quality gates from the repository root (`GOOS=linux` enforced by root `Makefile`):

```bash
# Full CI quality gate for libs/config (fmt-check, goimports-check, vet, lint, gosec, test-race, vuln)
make check MODULE=libs/config

# Render package documentation and verified executable examples
make doc MODULE=libs/config

# Run race-enabled unit and example tests
make test-race MODULE=libs/config

# Verify SemVer discovery and VERSION hygiene
make versions

# Run JetBrains Qodana Go static analysis (when qodana CLI is installed)
make qodana MODULE=libs/config
```
