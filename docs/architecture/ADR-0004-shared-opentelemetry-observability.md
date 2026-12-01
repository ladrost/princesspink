# ADR-0004: Shared OpenTelemetry & Observability Library (`libs/telemetry`)

- **Status:** Accepted
- **Date:** 2026-11-22
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/Concept.md`](../Concept.md), [`README.md`](../../README.md), [`ADR-0003`](ADR-0003-shared-logging-library.md), [`ADR-0005`](ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0006`](ADR-0006-shared-configuration-library.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0015`](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0016`](ADR-0016-technical-system-administration.md), [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0019`](ADR-0019-player-experience-and-add-class-level-system.md), [`ADR-0020`](ADR-0020-character-desire-points-and-biological-recovery.md), [`ADR-0021`](ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md), [`ADR-0022`](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md)

---

## Context

PrincessPink executes both high-fan-out synchronous request trees and multi-stage asynchronous biological pipelines on **Azure Kubernetes Service (AKS)**:

- **Synchronous Fan-Out:** `frontend-sheets` → `sheet-aggregator` → `character-registry` + 15+ parallel `attr-*` microservices over gRPC (Concept §4.3), `frontend-science` → `stats-aggregator` → five parallel biology-statistics `stats-*` microservices over gRPC ([ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)), and `frontend-website` → `website-service` → authenticated, role-gated read-only service-result summary fan-out across `chat-world-registry`, `gamification-service`, and `stats-aggregator` ([ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)).
- **Real-Time Messaging:** `frontend-chat` (`wss://`) → `chat-world-registry` / `chat-service` → NATS JetStream (`chat.world.<world_server_id>`, `chat.group.<group_id>`, `chat.dm.<pair_id>`) ([ADR-0002](ADR-0002-world-chat-microservices-and-server-selection.md)).
- **Asynchronous Simulation Pipelines:** `sim-clock` / `sim-roleplay` → `sim-egg-selection` / `sim-menstruation` → `sim-ejaculation` → `sim-sperm-race` → `sim-gamete-surface` → `sim-conception` → `sim-dna` → `sim-prenatal-loss` / `sim-gestation` → `sim-birth-date` / `sim-egg-reserve` / `sim-menarche` / `sim-mortality` → `gamification-service`, as well as parentless character generation via `sim-character-generator` → `sim-dna` / `character-registry` / `sim-health` / `sim-lifecycle` / `sim-mortality` / `sim-egg-reserve` / `sim-menarche` / `sim-menstruation` (Concept §2.7, §2.9 & §4.4).

Without a shared observability bootstrap in `libs/telemetry`, services would diverge in trace context propagation, metric naming, resource metadata, and graceful exporter shutdown—breaking end-to-end distributed traces and HPA/SLO dashboards in the AKS `observability` namespace.

---

## Decision

PrincessPink establishes a shared Go module **`libs/telemetry`** built on the **OpenTelemetry Go SDK (`go.opentelemetry.io/otel`)**, exporting traces via encrypted **OTLP/gRPC (TLS 1.3 / mTLS in all cloud environments per [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md))** to the in-cluster OpenTelemetry Collector (`observability` namespace / `snet-observability`) and exposing **Prometheus-compatible metrics** over encrypted internal admin transport alongside standardized instrumentation helpers for Gin, gRPC, PostgreSQL, SQLite, and NATS JetStream.

### 1. Unified Bootstrap & Resource Identity

Every microservice initializes telemetry once in `main()` via `telemetry.Init(ctx, cfg)`:

- **Standard OTel Resource Attributes:** Automatically populates `service.name`, `service.version` (from `services/<service>/VERSION`), `service.namespace` (AKS namespace, e.g., `simulation`, `statistics`, `character-sheet`, `chat`, `frontend`, `website`, `user-admin`, `sysadmin`), `deployment.environment`, and `service.instance.id` (pod name / hostname).
- **Graceful Shutdown Hook:** Returns a `Shutdown(ctx)` function invoked on `SIGTERM`/`SIGINT` with a bounded timeout (e.g., 5 seconds) to flush buffered spans and metric batches before pod termination.
- **No-Op / Local Mode:** When `OTEL_EXPORTER_OTLP_ENDPOINT` is unset (e.g., unit tests or minimal local runs), `libs/telemetry` cleanly falls back to a no-op trace exporter while keeping Prometheus `/metrics` active.

### 2. Distributed Tracing & Context Propagation

- **Propagators:** Globally registers **W3C Trace Context** (`traceparent`, `tracestate`) and **W3C Baggage** (`baggage`) propagators.
- **Transport Instrumentation:**
  - **Gin HTTP (`frontend-*`):** Provides `otelgin` middleware extracting/injecting W3C headers and recording HTTP route templates (preventing high-cardinality URL paths).
  - **gRPC (All Internal Services):** Provides `otelgrpc` stats handlers (the modern OTel Go gRPC instrumentation) paired with `libs/proto` client/server helpers ([ADR-0005](ADR-0005-shared-grpc-protobuf-contracts.md)).
  - **NATS JetStream:** Provides a thin header carrier adapter (`NATSHeaderCarrier`) to inject trace context on publish and extract/link parent spans on async consumption—preserving causal traces across multi-step biological event chains.
  - **WebSockets (`USER_FACING` & `INTERNAL_DATA_TRANSFER`, [ADR-0022](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md)):** Propagates W3C `traceparent`/`tracestate` on handshake headers and message envelopes and exports standardized low-cardinality WebSocket metrics (`princesspink_<domain>_ws_active_connections{ws_class}`, `princesspink_<domain>_ws_messages_total{ws_class,direction}`, `princesspink_<domain>_ws_errors_total{ws_class,reason}`, `princesspink_<domain>_ws_close_codes_total{ws_class,code}` with `ws_class` ∈ `{"user_facing","internal_data_transfer"}` — never `user_uuid` or `connection_id` labels).
- **Sampling Policy:** Parent-based trace sampling (`ParentBased(TraceIDRatioBased)`), defaulting to `1.0` in `dev`/`staging` and configurable (e.g., `0.1`–`0.25`) in `prod`, with errors and slow fan-outs eligible for tail-based sampling in the AKS OpenTelemetry Collector.

### 3. Metrics & Domain Instrumentation

- **Prometheus-Compatible Exposition:** Uses the OpenTelemetry Go `prometheus` exporter bridged to a dedicated `/metrics` endpoint (bound on an internal management port over HTTPS / mTLS in cloud environments and never exposed through public AKS Ingress; [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)) scraped by Prometheus / Azure Monitor Managed Prometheus.
- **Standard Service Metrics:** Automatically registers Go runtime metrics (`runtime`), HTTP/gRPC request counts and latency histograms (p50/p95/p99), and gRPC client fan-out error counters (critical for `sheet-aggregator` graceful degradation visibility).
- **Domain Metric Conventions:** Defines shared metric naming conventions (`princesspink_<domain>_<metric>_<unit>`, e.g., `princesspink_useradmin_registrations_total`, `princesspink_useradmin_active_sessions_by_role`, `princesspink_useradmin_governance_actions_total`, `princesspink_sysadmin_actions_total`, `princesspink_sysadmin_action_duration_seconds`, `princesspink_sim_active_running_groups`, `princesspink_eco_tier_state`, `princesspink_eco_wake_duration_seconds`, `princesspink_eco_scale_transitions_total`, `princesspink_eco_tier_sleep_seconds_total`, `princesspink_sim_tick_duration_seconds`, `princesspink_sim_characters_generated_total`, `princesspink_sim_reappearances_total`, `princesspink_character_npc_claims_total`, `princesspink_character_transfers_total`, `princesspink_lineage_queries_total`, `princesspink_roleplay_events_total`, `princesspink_gamification_milestones_total`, `princesspink_gamification_xp_awarded_total`, `princesspink_gamification_level_ups_total`, `princesspink_desire_simulations_blocked_total`, `princesspink_desire_recovery_eval_duration_seconds`, `princesspink_mortality_natural_cause_total`, `princesspink_sim_conceptions_total`, `princesspink_sim_prenatal_losses_total`, `princesspink_sheet_attr_degraded_total`, `princesspink_chat_world_sessions_active`, `princesspink_website_publishes_total`, `princesspink_website_widget_degraded_total`, `princesspink_stats_query_duration_seconds`, `princesspink_stats_exports_total`, `princesspink_stats_suppressed_cells_total`) and strictly forbids high-cardinality labels such as `character_uuid`, `user_uuid`, or `ejaculation_id` on Prometheus metrics (those belong on traces and structured logs; use strictly bounded enums like `role`, `action_id`, `risk_tier`, `executor_backend`, `outcome`, `tier`, `wake_path`, `direction`, `trigger`, `registration_role`, `governance_action`, `creation_source`, `simulation_mode`, `participation_role`, `transfer_type`, `transfer_scope`, `view_scope`, `event_type`, `orgasm_type`, `milestone_category`, `class_code`, `xp_source`, `reward_category`, `reason`, `cause_category`, `gender`, `loss_stage`, `page_type`, `widget_key`, `cache_status`, `stats_domain`, or `export_format`).

### 4. Health, Readiness & Eco Modus Fast-Wake / Drain Probes

`libs/telemetry` (or its companion HTTP admin server helper) standardizes the operational probes required by AKS and Eco Modus ([ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md), Concept §3.5, §6.3 & §6.5):
- `/healthz` — Liveness probe returning service identity and embedded `service_version`.
- `/readyz` — Fast readiness & Kubernetes `startupProbe` target (`periodSeconds: 1` for sub-10-second Eco Modus pod wake-ups) running registered dependency checks (e.g., PostgreSQL ping, NATS connection, mounted SQLite reference DB check) and immediately flipping to `503 Service Unavailable` upon `SIGTERM` before graceful gRPC/HTTP/NATS/SQLite drain.
- `/metrics` — Internal Prometheus scrape endpoint.

---

## Options Considered

| Option | Description | Evaluation |
| :--- | :--- | :--- |
| **1. OpenTelemetry Go SDK + OTLP Collector + Prometheus Exporter (`libs/telemetry`)** | Vendor-neutral OpenTelemetry SDK exporting traces to the in-cluster OTel Collector and metrics via Prometheus/OTLP. | **Selected.** Cloud- and vendor-neutral, natively integrates with AKS `observability` (Prometheus, Grafana, Azure Monitor), unifies HTTP/gRPC/NATS tracing, and directly implements Concept §6.1 & §7.1. |
| **2. Vendor-Specific Azure Monitor / Application Insights SDK** | Instrument Go services directly with proprietary Azure telemetry SDKs. | **Rejected.** Locks service code to a single cloud vendor, provides weaker Go gRPC/NATS ergonomics, and complicates local Docker Compose / `kind` development. |
| **3. Separate Point Solutions (Direct `prometheus/client_golang` + Jaeger/Zipkin SDKs)** | Wire unrelated tracing and metrics libraries independently in each service. | **Rejected.** Duplicates resource metadata, diverges from W3C standards, and increases maintenance burden across 25+ microservices. |

---

## Rationale & Alignment with PrincessPink Requirements

1. **Visibility into Attribute Fan-Out & Graceful Degradation (Concept §4.3 & §8):**
   Distributed spans across `sheet-aggregator` → `attr-*` immediately pinpoint which specific attribute microservice breached its gRPC deadline or triggered graceful degradation.
2. **End-to-End Biological Pipeline Traceability (Concept §4.4):**
   Propagating W3C trace context through NATS JetStream headers links an entire reproduction chain (`sim-ejaculation` → `sim-sperm-race` → `sim-gamete-surface` → `sim-conception` → `sim-dna`) into a single navigable trace.
3. **Log–Trace Correlation ([ADR-0003](ADR-0003-shared-logging-library.md)):**
   `libs/logging` reads `trace_id` and `span_id` directly from the OpenTelemetry span context initialized by `libs/telemetry`, enabling one-click navigation between logs and traces.
4. **AKS & Azure Monitor Compatibility (Concept §6.1 & §6.2):**
   Exporting OTLP to the `observability` namespace OpenTelemetry Collector decouples microservices from backend storage choices—the Collector can fan out to Azure Monitor, Grafana Tempo, or local Jaeger without recompiling any service.

---

## Consequences

### Positive
- Consistent traces, metrics, and health/readiness probes across all Go microservices with minimal per-service boilerplate.
- Full local-to-AKS parity: developers can inspect traces locally (e.g., Jaeger/Grafana OTLP in Docker Compose) using the exact same instrumentation running on AKS.
- Strict cardinality discipline prevents Prometheus memory exhaustion as simulated populations grow across generations.

### Trade-offs & Operational Notes
- **Collector Dependency & Encrypted Transport in AKS ([ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)):** Requires deploying and maintaining an OpenTelemetry Collector in the private `observability` namespace subnet (`snet-observability`) with explicit Azure NSG and `NetworkPolicy` egress rules from `frontend`, `website`, `user-admin`, `chat`, `character-sheet`, `simulation`, `statistics`, `messaging`, and `sysadmin`. In all cloud environments (`dev`, `staging`, `prod`), OTLP/gRPC export must use TLS 1.3 / mTLS (never `otlptracegrpc.WithInsecure()`).
- **Internal Admin Port Isolation:** `/metrics` must bind to an encrypted (HTTPS / mTLS) internal admin port in cloud environments (and remain blocked at Ingress) so internal operational telemetry is never publicly exposed or transmitted in plaintext.
- **Cardinality Reviews:** Code reviews and CI checks must ensure `character_uuid`, `user_uuid`, and `group_id` are attached to trace span attributes and `slog` logs—never as unbounded Prometheus metric labels.
