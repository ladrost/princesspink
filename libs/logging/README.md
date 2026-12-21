# `libs/logging` — Shared Structured Logging Library (`log/slog`)

- **Module Path:** `github.com/ladrost/princesspink/libs/logging`
- **Module Version:** [`VERSION`](VERSION) (`0.1.6`, Go module tag format `libs/logging/v<VERSION>`)
- **Changelog:** [`CHANGELOG.md`](CHANGELOG.md)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off` in CI; optional local gitignored `go.work`; Linux-only per [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Governing Specifications:** [`docs/Concept.md`](../../docs/Concept.md) (§7.1), [`ADR-0002`](../../docs/architecture/ADR-0002-world-chat-microservices-and-server-selection.md), [`ADR-0003`](../../docs/architecture/ADR-0003-shared-logging-library.md), [`ADR-0004`](../../docs/architecture/ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](../../docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0006`](../../docs/architecture/ADR-0006-shared-configuration-library.md), [`ADR-0007`](../../docs/architecture/ADR-0007-shared-uuid-utilities.md), [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0016`](../../docs/architecture/ADR-0016-technical-system-administration.md)

---

## Purpose & Bounded Responsibility

`libs/logging` provides PrincessPink's uniform structured logging foundation built strictly on Go's standard library **`log/slog`** (no Zap, no Zerolog, no global `slog.*` calls). Every microservice initializes a `*slog.Logger` through `libs/logging` so Azure Monitor / Log Analytics ingests one consistent JSON log schema enriched with OpenTelemetry traces and strongly typed domain identifiers.

### Packages in This Module

Transport adapters are isolated in focused subpackages so non-HTTP backend microservices (`user-admin`, `sim-*`, `attr-*`, `stats-*`) never link Gin into their static `distroless/static` binaries:

| Package | Import Path | Responsibility |
| :--- | :--- | :--- |
| **`logging`** | `github.com/ladrost/princesspink/libs/logging` | Logger initialization (`New`, `*slog.LevelVar`), `ContextHandler`, typed `libs/uuid` context helpers, mandatory PII/secret `ReplaceAttr`, and `NewTestLogger`. |
| **`ginlog`** | `github.com/ladrost/princesspink/libs/logging/ginlog` | Gin HTTP middleware logging route templates (`c.FullPath()`), skipping healthy `/healthz` and `/readyz` probes (status `< 400`), and propagating `X-Correlation-ID`. |
| **`grpclog`** | `github.com/ladrost/princesspink/libs/logging/grpclog` | gRPC unary and stream server interceptors enriching context from incoming metadata (`x-correlation-id`, domain UUIDs, W3C `traceparent`) and `InjectOutgoingMetadata`. |
| **`natslog`** | `github.com/ladrost/princesspink/libs/logging/natslog` | NATS / JetStream header context extraction (`ExtractContext`, `ExtractMsgContext`), header injection (`InjectHeaders`), and consumer wrapper (`WrapHandler`). |

---

## Structured JSON Schema & Automatic Context Fields

Every logger returned by `logging.New` emits newline-delimited JSON to `os.Stdout` by default (`LOG_FORMAT=text` is allowed strictly when `ENVIRONMENT=local`; cloud environments `dev`, `staging`, and `prod` reject text format fail-fast with `ErrCloudTextFormatForbidden`).

| Field | Source | Notes |
| :--- | :--- | :--- |
| `service_name` | `config.ServiceInfo.Name` | Immutable base resource field attached at startup. |
| `service_version` | `config.BuildInfo.Version` | Immutable SemVer from `services/<svc>/VERSION` (`-ldflags`). |
| `git_commit` | `config.BuildInfo.Commit` | Immutable short commit SHA (`-ldflags`). |
| `environment` | `config.ServiceInfo.Environment` | Immutable tier (`local`, `dev`, `staging`, `prod`). |
| `trace_id` / `span_id` | `go.opentelemetry.io/otel/trace.SpanFromContext(ctx)` | Automatically attached by `ContextHandler` with zero import cycle to `libs/telemetry`. |
| `correlation_id` | `logging.WithCorrelationID(ctx, uuid.CorrelationID)` | RFC 9562 UUIDv7 linking HTTP, gRPC, NATS, and audit workflows. |
| `user_uuid` | `logging.WithUserID(ctx, uuid.UserID)` | Non-PII user UUID only (never email, display name, or credentials). |
| `group_id` | `logging.WithGroupID(ctx, uuid.GroupID)` | Active RPG campaign Group UUID. |
| `character_uuid` | `logging.WithCharacterID(ctx, uuid.CharacterID)` | Target Character UUID. |
| `world_server_id` | `logging.WithWorldServerID(ctx, uuid.WorldServerID)` | Active World Chat server UUID (`ADR-0002`). |

All callers **must** use context-aware logging methods (`InfoContext`, `WarnContext`, `ErrorContext`, `DebugContext`, `LogAttrs`) on injected `*slog.Logger` instances (enforced by `sloglint` with `no-global: all` and `context: all`).

---

## Privacy, Secret Redaction & Testing Hygiene

- **Mandatory `ReplaceAttr` Redaction:** Every logger constructed via `logging.New` or `logging.NewTestLogger` applies `logging.ReplaceAttr` unconditionally as the final attribute sanitizer, replacing values for all sensitive key patterns (`password`, `secret`, `token`, `authorization`, `cookie`, `mfa_secret`, `dsn`, `email`, `client_assertion`, `access_token`, `private_key` plus case, separator, camelCase, and sensitive-group variants) with `"[REDACTED]"`.
- **Defense in Depth With `libs/config`:** Pairs seamlessly with `config.Secret` (whose `LogValue()` emits `"[REDACTED]"` regardless of attribute key).
- **Zero Payload Leakage:** `ginlog` logs matched Gin route templates (`c.FullPath()`, falling back to `"unmatched"`), never raw query strings or tokens; `grpclog` and `natslog` never log raw Protobuf or NATS message bodies.
- **Unit & Simulation Tests (`NewTestLogger`):** Call `logger, recorder := logging.NewTestLogger(t)` to capture structured JSON records race-safely in memory with full `ContextHandler` and `ReplaceAttr` behavior and zero stdout noise (dumping captured logs via `t.Log` only if a test fails).

---

## Owned Schemas, Interfaces & Configuration

- **PostgreSQL Schemas / SQLite Artifacts Owned:** None (pure shared platform library; compliance audit trails remain in PostgreSQL 19+ `user_admin.*` / `chat.*`).
- **Network / RPC / WebSocket / NATS Interfaces:** None directly; provides in-process Gin (`ginlog`), gRPC (`grpclog`), and NATS (`natslog`) instrumentation adapters.
- **Operational Configuration (`libs/config`) Keys Consumed:**
  - `LOG_LEVEL` (`DEBUG`, `INFO`, `WARN`, `ERROR`; default `INFO`, backed dynamically by `*slog.LevelVar`)
  - `LOG_FORMAT` (`json` or `text`; default `json`; `text` restricted strictly to `ENVIRONMENT=local`)
  - `LOG_ADD_SOURCE` (`true` / `false`; default `false`)
  - `SERVICE_NAME`, `ENVIRONMENT` (from `config.ServiceInfo`) and `Version`, `Commit` (from `config.BuildInfo`)

---

## Local Verification Commands

Run all quality gates from the repository root (`GOOS=linux` enforced by root `Makefile`):

```bash
# Full CI quality gate for libs/logging (fmt-check, goimports-check, vet, lint including sloglint, gosec, test-race, vuln)
make check MODULE=libs/logging

# Render package documentation and verified executable examples across all packages
make doc MODULE=libs/logging

# Run race-enabled unit and example tests
make test-race MODULE=libs/logging

# Verify SemVer discovery and VERSION hygiene
make versions

# Run JetBrains Qodana Go static analysis (when qodana CLI is installed)
make qodana MODULE=libs/logging
```
