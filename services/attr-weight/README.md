# `services/attr-weight` — Lifecycle, Gestational & Bounded GM-Adjusted Weight Attribute Calculator

- **Module Path:** `github.com/ladrost/princesspink/services/attr-weight`
- **Service Version:** [`VERSION`](VERSION) (`0.1.0`, release tag format `attr-weight/v<VERSION>`)
- **Changelog:** [`CHANGELOG.md`](CHANGELOG.md)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off` in CI; optional local gitignored `go.work`; Linux-only static `GOOS=linux` `CGO_ENABLED=0` binaries per [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Kubernetes Namespace / Private Subnet:** `character-sheet` / `snet-character-sheet` ([`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md))
- **Eco Modus Tier:** `Tier 2A` (`gameplay-sheets`, [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md))
- **Governing Specifications:** [`docs/Concept.md` §2.4, §2.8, §4.3](../../docs/Concept.md), [`docs/BIOLOGY_SCIENTIST_GUIDE.md` §2.6, §2.7](../../docs/BIOLOGY_SCIENTIST_GUIDE.md), [`docs/architecture/c4-model.md`](../../docs/architecture/c4-model.md), [`ADR-0003`](../../docs/architecture/ADR-0003-shared-logging-library.md), [`ADR-0004`](../../docs/architecture/ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](../../docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0006`](../../docs/architecture/ADR-0006-shared-configuration-library.md), [`ADR-0007`](../../docs/architecture/ADR-0007-shared-uuid-utilities.md), [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md), [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)

---

## Purpose & Bounded Responsibility

`attr-weight` is a stateless, deterministic Eco Modus Tier 2A attribute calculator in PrincessPink's `character-sheet` bounded context (`snet-character-sheet`). It implements the uniform `princesspink.attribute.v1.AttributeCalculatorService` gRPC contract (`Calculate`) consumed by `sheet-aggregator` and downstream body-composition calculators (`attr-bmi`, `attr-body-surface-area`, `attr-body-fat-index`, `attr-lean-body-mass`, `attr-muscle-mass`, `attr-body-water`, `attr-bone-mass`, `attr-visceral-fat`, and `attr-bmr`):

- **Current Body Mass (`weight_kg`) & Sex-Specific Cole Box-Cox LMS Curves (`who-cdc-iom-weight-lms-v1`):**
  - Reports the authoritative canonical `anthropometrics.weight_kg` reconstructed by `character-registry` as of `sim_tick` (`weight_source = "CANONICAL_LEDGER"` or `"GM_WEIGHT_ADJUSTMENT"` when directly driven by an audited `LIVE_PRIMARY` GM weight adjustment) whenever present and not timestamped after `sim_tick`.
  - When `anthropometrics.weight_kg` is unset on a born character snapshot, projects deterministic lifecycle body mass from Fritsch-Carlson monotone piecewise cubic Hermite (PCHIP) Cole Box-Cox **LMS** weight-for-age curves calibrated to WHO 2006 (0–5 yr), WHO 2007 / CDC (5–19 yr), CDC/NHANES adult baselines (height-calibrated when `height_cm` is available from the snapshot or upstream `attr-height`), and gradual late-life sarcopenic mass shifts (`weight_source = "LIFECYCLE_TRAJECTORY"`).
  - Computes age- and sex-matched LMS Z-scores, clinical percentiles (`0.1`–`99.9`), five body-mass bands (`VERY_LOW`..`VERY_HIGH`), and `P5–P95` (or height-calibrated adult healthy BMI `18.5–24.9`) reference intervals.
- **Gestational & Postpartum / Post-Loss Recovery Mass Delta Context (`Concept.md` §2.4, §2.6, §2.8.3):**
  - For born `FEMALE` characters (strictly suppressed for `MALE` and prenatal characters), evaluates Institute of Medicine (IOM 2009 / Rasmussen & Yaktine) pre-pregnancy-BMI-stratified and singleton/multiple-gestation-calibrated weight-gain curves across Trimesters 1–3 (`GESTATIONAL_GAIN`).
  - Models physiological postpartum recovery (`POSTPARTUM_RECOVERY`, acute delivery mass shed followed by smooth convex involution across `[resolved_at_sim, recovery_end_sim]`) and stage-proportional post-prenatal-loss recovery (`POST_LOSS_RECOVERY`, strictly `0.0 kg` for `PRE_IMPLANTATION_LOSS`, scaling realistically across `EARLY_MISCARRIAGE`, `LATE_MISCARRIAGE`, and `STILLBIRTH`), converging cleanly back to baseline at `recovery_end_sim`.
- **`REALISTIC_FOG` Anti-Spoiler Filtering (`Concept.md` §2.9.2):**
  - Under `REALISTIC_FOG` outside GM supervisory view, unconfirmed pregnancies (`is_clinically_recognized == false`) and subclinical `PRE_IMPLANTATION_LOSS` windows retain the observable scale reading (`weight_kg`) while completely stripping gestational/recovery attribution (`gestational_context` omitted, `weight_phase` remains the normal age-stage baseline, `summary_line` and `confidence_or_range` carry zero obstetric cues, and `weight_lock_state` never reveals an unconfirmed §2.8.3 reappearance pregnancy write window), setting `fog_filtered = true`.
  - Under `CLINICAL_TRANSPARENT`, `is_gm_supervisory_view = true`, or clinically recognized gestations (`is_clinically_recognized == true`), full gestational and recovery mass delta context is surfaced.
- **Audited `LIVE_PRIMARY` `WEIGHT_ADJUSTMENT` Provenance & `REPLAY_IMMUTABLE` Lock State (`Concept.md` §2.4, §2.8):**
  - Consumes optional audited `WEIGHT_ADJUSTMENT` provenance context passed via `DependencyAttributeValue` (`attribute_key = "weight-adjustment"`), surfacing immutable `LIVE_PRIMARY` delta (`kg` and `%`), audit IDs, simulated timestamp, role-play rationale, active vs. superseded status, and read-only lock status while masking any future `adjusted_at_sim > sim_tick` and rejecting invalid `REPLAY_IMMUTABLE`-origin adjustment claims.
  - Explicitly reports `weight_lock_state` (`LIVE_PRIMARY_MUTABLE`, `REPLAY_IMMUTABLE_SEALED`, `REPLAY_IMMUTABLE_PREGNANCY_MUTABLE` for visible §2.8.3 reappearance-pregnancy maternal write windows, `DECEASED_SEALED`, or `NOT_APPLICABLE`), `manual_weight_adjustment_allowed`, and `reappearance_pregnancy_write_window_open`.
- **Pre-Birth N/A Handling & Post-Birth Deceased Capping:**
  - Returns `applicable = false`, `value = "N/A"`, and empty `unit` for unconceived, `CONCEIVED`, `GESTATING`, and prenatal-loss characters (ignoring any pre-birth weight or adjustment fields and never leaking future birth dates).
  - Caps post-birth deceased body mass and chronological age at `date_of_death` (`DECEASED_FINAL`, `DECEASED_SEALED`) while masking future `date_of_death`, `resolved_at_sim`, `adjusted_at_sim`, and `anthropometrics.updated_at_sim` strictly beyond `sim_tick`.

### Package Layout

| Package | Responsibility |
| :--- | :--- |
| **`cmd/attr-weight`** | CLI entrypoint dispatching `serve`, `healthcheck`, and `version` with `-ldflags` build metadata and ordered Eco Modus `SIGTERM` graceful drain. |
| **`internal/config`** | Typed operational configuration embedding `libs/config` shared blocks (`ServiceInfo`, `ServerConfig`, `TelemetryConfig`, `LogConfig`, `EcoModeConfig`) with fail-fast cloud PQ Hybrid mTLS guardrails. *(Zero database, NATS, KEK, or biological magic-constant settings.)* |
| **`internal/domain`** | Pure, zero-I/O Cole Box-Cox LMS sex-specific weight curves and IOM 2009 gestational/recovery curves (`curves.go`), upstream `attr-biological-age`/`attr-height`/`weight-adjustment` reconciliation, pre-birth N/A and deceased capping, `REALISTIC_FOG` anti-spoiler filtering, `REPLAY_IMMUTABLE` lock state evaluation, and sentinel errors (`weight.go`). |
| **`internal/service`** | Stateless calculation orchestration recording low-cardinality Prometheus metrics (`libs/telemetry`) and structured non-PII `log/slog` diagnostics (`libs/logging`). |
| **`internal/transport`** | Thin Post-Quantum Hybrid mTLS gRPC server (`libs/proto/grpcutil`) implementing `princesspink.attribute.v1.AttributeCalculatorService.Calculate`, strict RFC 9562 UUIDv7 and snapshot validation, `attr-biological-age`/`attr-height`/`weight-adjustment` `DependencyAttributeValue` parsing, `structured_payload` projection, and sanitized status mapping. |

---

## Owned Schemas, Storage & Security Hardening

- **PostgreSQL 19+ Schema Owned:** `None` — stateless microservice with zero PostgreSQL credentials.
- **Column / Field Encryption (`ADR-0024`):** `None` — zero persistent storage; all internal gRPC and observability links enforce Post-Quantum Hybrid TLS 1.3 / mTLS in cloud environments (`dev`, `staging`, `prod`).
- **SQLite Artifacts Owned:** `None` (Phase 2 stateless embedded versioned WHO/CDC/IOM LMS weight & gestational curve `who-cdc-iom-weight-lms-v1`; Phase 4 introduces signed `health_mortality_curves.sqlite` for `sim-health`/`sim-mortality`).
- **Database Hardening:** `N/A` (stateless).

---

## Network, RPC, HTTP, WebSocket & NATS Interfaces

- **gRPC Services (`SERVER_GRPC_PORT`, default `50051`):**
  - `princesspink.attribute.v1.AttributeCalculatorService` (`Calculate`) over mandatory cloud PQ Hybrid mTLS (`libs/proto/grpcutil`), plus `grpc.health.v1.Health` and `local`/`dev`-only `grpc.reflection.v1.ServerReflection`.
- **HTTP & Browser Routes (`SERVER_ADMIN_PORT` / `TELEMETRY_ADMIN_PORT`, default `9090`):**
  - **Public / Edge Browser Routes (`ADR-0013`):** `None` — internal backend microservice; zero public HTTP routes.
  - **Internal Management Probes (`:9090`):** `/healthz`, `/readyz`, and `/metrics` (Post-Quantum Hybrid HTTPS mTLS in cloud; never exposed on public ingress).
- **WebSocket Endpoints (`ADR-0022` Classification):** `None`.
- **NATS JetStream Streams & Subjects:** `None`.
- **Low-Cardinality Prometheus Metrics (`ADR-0004`):**
  - `princesspink_sheet_weight_calculations_total` (`weight_phase`, `weight_source`, `result`) — strictly bounded labels with zero `character_uuid`, `user_uuid`, or `group_id` cardinality.

---

## Eco Modus Tier & Lifecycle Behavior

- **Activation Tier (`ADR-0018`):** `Tier 2A` (`gameplay-sheets`).
- **Wake Triggers & Scale-Down Guards:** Wakes on demand alongside `sheet-aggregator` and `frontend-sheets` when authenticated `PLAYER` or `GAME_MASTER` sessions open Character Sheet routes (`/sheets/*`, `/gm/*`) and scales cleanly to `0` replicas after idle cooldown with zero state flush overhead.
- **Startup Discipline:** Instant stateless cold-start (`startupProbe` `/readyz`, zero DB pool warm-up, zero SQLite disk I/O).
- **Graceful `SIGTERM` Drain (`terminationGracePeriodSeconds: 60`):** `telemetry.Runtime.MarkNotReady()` (`/readyz` → `503`) → `grpcutil.Server.MarkNotServing()` → `GracefulStop` gRPC → shutdown internal admin HTTP server → `telemetry.Shutdown(ctx)`.

---

## CLI Subcommands

```bash
# Start the internal PQ Hybrid mTLS gRPC server and /healthz /readyz /metrics probes
attr-weight serve

# Probe local loopback /readyz endpoint inside shell-less distroless containers
attr-weight healthcheck

# Print embedded semantic version, Git commit, and UTC build timestamp
attr-weight version
```

---

## Operational Configuration (`libs/config`)

All operational settings load via typed `libs/config` (`config.LoadWithOptions`) with fail-fast cloud guardrails. Anthropometric, LMS, and gestational curve parameters are never injected via environment variables.

| Variable Group | Environment Variables | Purpose / Defaults |
| :--- | :--- | :--- |
| **Service Identity** | `SERVICE_NAME`, `SERVICE_NAMESPACE`, `ENVIRONMENT`, `SERVICE_INSTANCE_ID` | Canonical microservice name (`attr-weight`), namespace/subnet (`character-sheet`), deployment tier (`local`, `dev`, `staging`, `prod`), and instance ID. |
| **Server & TLS** | `SERVER_HOST`, `SERVER_GRPC_PORT`, `SERVER_ADMIN_PORT`, `SERVER_SHUTDOWN_TIMEOUT`, `SERVER_TLS_*`, `SERVER_MTLS_ENABLED`, `TLS_PQ_REQUIRED`, `TLS_ALLOW_PURE_MLKEM1024` | Listener ports (`50051`/`9090`), drain timeout, and mandatory cloud PQ Hybrid TLS 1.3 / mTLS (`ADR-0012`, `ADR-0024`). |
| **Observability & Logging** | `OTEL_EXPORTER_OTLP_*`, `OTEL_TRACE_SAMPLE_RATIO`, `TELEMETRY_*`, `LOG_LEVEL`, `LOG_FORMAT`, `LOG_ADD_SOURCE` | OTel W3C tracing, Prometheus `/metrics`, and `log/slog` JSON stdout logging (`ADR-0003`, `ADR-0004`). |
| **Eco Modus** | `ECO_MODE_ENABLED`, `ECO_MODE_PROFILE`, `ECO_MODE_IDLE_COOLDOWN`, `ECO_MODE_LOGOUT_COOLDOWN`, `ECO_MODE_WAKE_TIMEOUT`, `ECO_MODE_SHUTDOWN_GRACE_PERIOD` | Scale-to-zero drain and wake SLO parameters (`ADR-0018`). |

---

## Local Verification Commands

Run all Linux-only quality gates from the repository root (`GOOS=linux` enforced by root [`Makefile`](../../Makefile)):

```bash
GOWORK=off make check SERVICE=attr-weight
GOWORK=off make test-cover SERVICE=attr-weight
GOWORK=off make doc SERVICE=attr-weight
make versions
GOWORK=off make build SERVICE=attr-weight
make qodana SERVICE=attr-weight
make docker-build SERVICE=attr-weight
make docker-scan SERVICE=attr-weight
```

---

## Related ADRs

- [`ADR-0003`](../../docs/architecture/ADR-0003-shared-logging-library.md) & [`ADR-0004`](../../docs/architecture/ADR-0004-shared-opentelemetry-observability.md) — Shared `log/slog` structured non-PII logging & OpenTelemetry observability.
- [`ADR-0005`](../../docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md) & [`ADR-0006`](../../docs/architecture/ADR-0006-shared-configuration-library.md) — `libs/proto` gRPC contracts & `libs/config` typed configuration loading.
- [`ADR-0007`](../../docs/architecture/ADR-0007-shared-uuid-utilities.md) — Shared RFC 9562 UUIDv7 utilities.
- [`ADR-0008`](../../docs/architecture/ADR-0008-multi-module-makefile-build-automation.md) & [`ADR-0009`](../../docs/architecture/ADR-0009-github-actions-ci-cd.md) — Multi-module `Makefile` parity & Linux-only CI/CD pipelines.
- [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md) — Pure-Go sole programming language & Linux-only static binaries (`CGO_ENABLED=0`).
- [`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md) & [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) — 1:1 private subnet isolation & mandatory cloud PQ Hybrid TLS 1.3 / mTLS.
- [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md) — Compulsory Go & open-source source code documentation standards.
- [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md) — Eco Modus Tier 2A on-demand activation, `/readyz` probes & `SIGTERM` graceful drain.
