# `libs/telemetry` — Shared OpenTelemetry, Prometheus & Eco Modus Probe Runtime

- **Module Path:** `github.com/ladrost/princesspink/libs/telemetry`
- **Module Version:** [`VERSION`](VERSION) (`0.1.7`, Go module tag format `libs/telemetry/v<VERSION>`)
- **Changelog:** [`CHANGELOG.md`](CHANGELOG.md)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off` in CI; optional local gitignored `go.work`; Linux-only per [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Governing Specifications:** [`docs/Concept.md`](../../docs/Concept.md) (§6.1, §6.3, §6.5, §7.1), [`ADR-0003`](../../docs/architecture/ADR-0003-shared-logging-library.md), [`ADR-0004`](../../docs/architecture/ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](../../docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0006`](../../docs/architecture/ADR-0006-shared-configuration-library.md), [`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0022`](../../docs/architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md), [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)

---

## Purpose & Bounded Responsibility

`libs/telemetry` provides PrincessPink's unified OpenTelemetry tracing, Prometheus metrics exposition, and Eco Modus operational probe foundation across all microservices. Every service initializes telemetry once in `main()` via `telemetry.Init(ctx, cfg, buildInfo)` so distributed traces, Prometheus scrapes, and fast Kubernetes wake/drain probes behave identically from local Linux development to Azure Kubernetes Service (AKS).

### Packages in This Module

Framework-specific transport instrumentation is isolated in focused sibling subpackages matching `libs/logging`, keeping non-HTTP backend binaries free of Gin dependencies:

| Package | Import Path | Responsibility |
| :--- | :--- | :--- |
| **`telemetry`** | `github.com/ladrost/princesspink/libs/telemetry` | Unified `Init` / `Shutdown` bootstrap, OTel resource metadata, W3C Trace Context + Baggage propagators, cloud TLS 1.3 / mTLS OTLP/gRPC export (with clean local no-op fallback), internal `:9090` `AdminServer` (`/healthz`, `/readyz`, `/metrics`, atomic `MarkNotReady()`), `NATSHeaderCarrier`, HTTP/WebSocket header propagation helpers, and low-cardinality metric builders (`MetricBuilder`, `RolePresenceMetrics`, `EcoMetrics`, `WebSocketMetrics`, `FanOutMetrics`). |
| **`gintel`** | `github.com/ladrost/princesspink/libs/telemetry/gintel` | Gin `otelgin` HTTP middleware recording matched route templates (`c.FullPath()`, falling back to `"unmatched"`) and skipping operational probe paths (`/healthz`, `/readyz`, `/metrics`) by default. |
| **`grpctel`** | `github.com/ladrost/princesspink/libs/telemetry/grpctel` | Modern gRPC `otelgrpc` server and client `stats.Handler` constructors (`NewServerHandler`, `NewClientHandler`) filtering `/grpc.health.v1.Health/{Check,Watch}` probes by default. |
| **`natstel`** | `github.com/ladrost/princesspink/libs/telemetry/natstel` | NATS JetStream W3C header injection/extraction (`Inject`, `Extract`, `InjectMsg`, `ExtractMsg`) and `spancheck`-safe producer/consumer wrappers (`Publish`, `WrapHandler`) linking causal spans across asynchronous pipelines. |

---

## Unified Bootstrap, Resource Identity & Cloud Encryption Guardrails

Calling `telemetry.Init(ctx, cfg, buildInfo)` performs:

1. **Standard OTel Resource Identity:** Populates `service.name`, `service.version`, `service.namespace`, `deployment.environment`, `deployment.environment.name`, and `service.instance.id` (falling back to `os.Hostname()` when unset).
2. **W3C Propagation & Parent-Based Sampling:** Registers composite W3C `TraceContext` (`traceparent`, `tracestate`) and `Baggage` (`baggage`) propagators and `ParentBased(TraceIDRatioBased(OTEL_TRACE_SAMPLE_RATIO))`.
3. **Post-Quantum Hybrid TLS 1.3 Cloud OTLP/gRPC & Local No-Op Fallback (`ADR-0004`, `ADR-0012`, `ADR-0024`):**
   - Both OTLP/gRPC exporters and the internal `:9090` `/metrics` `AdminServer` automatically inherit Go 1.27+ Post-Quantum Hybrid TLS 1.3 `CurvePreferences` (`tls.SecP384r1MLKEM1024`, `tls.X25519MLKEM768`, `tls.SecP256r1MLKEM768`, optional `tls.MLKEM1024`) and FIPS 204 `ML-DSA-65`/`ML-DSA-87` X.509 certificate support from `libs/config`.
   - When `OTEL_EXPORTER_OTLP_ENDPOINT` is unset in `ENVIRONMENT=local`, `Init` cleanly falls back to a local no-op trace exporter (zero network dials, while preserving W3C trace/span IDs for `libs/logging` correlation and keeping Prometheus `/metrics` active).
   - In all cloud environments (`dev`, `staging`, `prod`), `Init` and `NewAdminServer` fail fast with `ErrInsecureCloudConfig` (wrapping `config.ErrInsecureCloudConfig`) if `OTEL_EXPORTER_OTLP_INSECURE=true`, plaintext `http://`/`grpc://` endpoints, disabled TLS 1.3 or mTLS, `TLS_PQ_REQUIRED=false`, `InsecureSkipVerify=true`, missing cert/key/CA files, or unencrypted `/metrics` is configured. `otlptracegrpc.WithInsecure()` is structurally unreachable in cloud environments.
4. **Bounded Graceful Shutdown (`ADR-0018`):** `Runtime.Shutdown(ctx)` is idempotent and bounds span/metric flushing to `TELEMETRY_SHUTDOWN_TIMEOUT` (default `5s`) or `ctx`'s deadline, whichever expires first.

---

## Internal Admin Server (`:9090`) & Eco Modus Probes

`AdminServer` (created via `rt.NewAdminServer(...)` or `telemetry.NewAdminServer(...)`) binds strictly to an internal management port (default `:9090`, never exposed on public AKS ingress; mandatory HTTPS TLS 1.3 + mTLS in `dev`, `staging`, and `prod`):

| Endpoint | Methods | Purpose & Eco Modus Contract (`ADR-0004`, `ADR-0018`) |
| :--- | :---: | :--- |
| `/healthz` | `GET`, `HEAD` | Liveness probe returning JSON process identity (`service_name`, `service_version`, `service_namespace`, `environment`, `service_instance_id`, `git_commit`, `build_date`, `pid`). Continues returning `200 OK` during `SIGTERM` drain so Kubernetes never kills a draining pod prematurely. |
| `/readyz` | `GET`, `HEAD` | Fast readiness and Kubernetes `startupProbe` (`periodSeconds: 1`) target running registered `CheckFunc` dependency checks in parallel under a bounded `800ms` deadline (never leaking raw DSNs/secrets on failure). Calling atomic `MarkNotReady()` immediately flips `/readyz` from `200 OK` to `503 Service Unavailable` (`status: "draining"`) without waiting on dependency checks. |
| `/metrics` | `GET`, `HEAD` | OpenTelemetry-to-Prometheus scrape endpoint backed by an isolated `*prometheus.Registry` with automatic Go runtime metrics (`go.opentelemetry.io/contrib/instrumentation/runtime`). |

---

## Low-Cardinality Metric Conventions & `ADR-0022` WebSocket Instrumentation

All domain metrics constructed via `MetricBuilder` follow `princesspink_<domain>_<metric>_<unit>` and enforce strict cardinality discipline on every write:

- **Forbidden High-Cardinality Labels (`ErrHighCardinalityLabel`):** `user_uuid`, `character_uuid`, `group_id`, `ejaculation_id`, `connection_id`, `session_id`, `correlation_id`, `email`, `client_ip`, `raw_url`, and camelCase/dot/hyphen variants are rejected at record time. Attach entity identifiers strictly to trace span attributes and `libs/logging` records.
- **Built-In Low-Cardinality Metric Sets:**
  - `RolePresenceMetrics`: `princesspink_useradmin_active_sessions_by_role{role}` (`PLAYER`, `GAME_MASTER`, `SCIENTIST`, `SYSTEM_ADMIN`) driving Eco Modus role-aware activation (`ADR-0018`).
  - `EcoMetrics`: `princesspink_eco_tier_state{tier}`, `princesspink_eco_wake_duration_seconds{tier,wake_path}`, `princesspink_eco_scale_transitions_total{tier,direction,trigger}`, `princesspink_eco_tier_sleep_seconds_total{tier}`, and `princesspink_sim_active_running_groups`.
  - `WebSocketMetrics` (`ADR-0022`): `princesspink_<domain>_ws_active_connections{ws_class}`, `princesspink_<domain>_ws_messages_total{ws_class,direction}`, `princesspink_<domain>_ws_errors_total{ws_class,reason}`, and `princesspink_<domain>_ws_close_codes_total{ws_class,code}` with `ws_class` strictly constrained to `user_facing` or `internal_data_transfer`.
  - `FanOutMetrics`: `princesspink_<domain>_fanout_errors_total{target_service,grpc_code,degraded}` for graceful-degradation visibility.

---

## Owned Schemas, Interfaces & Configuration

- **PostgreSQL Schemas / SQLite Artifacts Owned:** None (pure shared platform library).
- **Exposed Interfaces:** Internal-only HTTP/HTTPS (mTLS in cloud) admin server (`/healthz`, `/readyz`, `/metrics` on `:9090`); zero public web or WebSocket endpoints (WebSocket metric helpers support both `USER_FACING` paired `frontend-*` services and `INTERNAL_DATA_TRANSFER` direct microservice streams per `ADR-0022`).
- **Operational Configuration (`libs/config`) Keys Consumed:**
  - `SERVICE_NAME`, `SERVICE_NAMESPACE`, `ENVIRONMENT`, `SERVICE_INSTANCE_ID` (`config.ServiceInfo`)
  - `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_INSECURE`, `OTEL_EXPORTER_OTLP_TLS_*`, `OTEL_EXPORTER_OTLP_MTLS_ENABLED`, `OTEL_TRACE_SAMPLE_RATIO`, `TELEMETRY_METRICS_ENABLED`, `TELEMETRY_METRICS_TLS_ENABLED`, `TELEMETRY_ADMIN_PORT`, `TELEMETRY_SHUTDOWN_TIMEOUT` (`config.TelemetryConfig`)
  - `SERVER_HOST`, `SERVER_ADMIN_PORT`, `SERVER_*_TIMEOUT`, `SERVER_TLS_*`, `SERVER_MTLS_ENABLED`, `TLS_PQ_REQUIRED`, `TLS_ALLOW_PURE_MLKEM1024` (`config.ServerConfig`)
  - `Version`, `Commit`, `BuildDate` (`config.BuildInfo`)

---

## Local Verification Commands

Run all quality gates from the repository root (`GOOS=linux` enforced by root `Makefile`):

```bash
# Full CI quality gate for libs/telemetry (fmt-check, goimports-check, vet, lint including spancheck & promlinter, gosec, test-race, vuln)
make check MODULE=libs/telemetry

# Render package documentation and verified executable examples across all packages
make doc MODULE=libs/telemetry

# Run race-enabled unit and example tests
make test-race MODULE=libs/telemetry

# Verify SemVer discovery and VERSION hygiene
make versions

# Run JetBrains Qodana Go static analysis (when qodana CLI is installed)
make qodana MODULE=libs/telemetry
```
