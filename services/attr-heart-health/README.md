# `services/attr-heart-health` — Cardiovascular Classification & Conditioning Tier Attribute Calculator

- **Module Path:** `github.com/ladrost/princesspink/services/attr-heart-health`
- **Service Version:** [`VERSION`](VERSION) (`0.1.0`, release tag format `attr-heart-health/v<VERSION>`)
- **Changelog:** [`CHANGELOG.md`](CHANGELOG.md)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off` in CI; optional local gitignored `go.work`; Linux-only static `GOOS=linux` `CGO_ENABLED=0` binaries per [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Kubernetes Namespace / Private Subnet:** `character-sheet` / `snet-character-sheet` ([`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md))
- **Eco Modus Tier:** `Tier 2A` (`gameplay-sheets`, [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md))
- **Governing Specifications:** [`docs/Concept.md` §2.4, §2.8, §4.3](../../docs/Concept.md), [`docs/BIOLOGY_SCIENTIST_GUIDE.md` §2.6–§2.7](../../docs/BIOLOGY_SCIENTIST_GUIDE.md), [`docs/architecture/c4-model.md`](../../docs/architecture/c4-model.md), [`ADR-0003`](../../docs/architecture/ADR-0003-shared-logging-library.md), [`ADR-0004`](../../docs/architecture/ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](../../docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0006`](../../docs/architecture/ADR-0006-shared-configuration-library.md), [`ADR-0007`](../../docs/architecture/ADR-0007-shared-uuid-utilities.md), [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0020`](../../docs/architecture/ADR-0020-character-desire-points-and-biological-recovery.md), [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md), [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)

---

## Purpose & Bounded Responsibility

`attr-heart-health` is a stateless, deterministic Eco Modus Tier 2A attribute calculator in PrincessPink's `character-sheet` bounded context (`snet-character-sheet`). It implements the uniform `princesspink.attribute.v1.AttributeCalculatorService` gRPC contract (`Calculate`) consumed by `sheet-aggregator` and downstream health, vascular, and tabletop calculators (`attr-waking-heart-rate`, `attr-blood-pressure`, `attr-health-vitality`, `attr-medical-drugs`, `attr-repro-fertility`, `attr-repro-constitution`, `attr-refractory-period`, `attr-intercourse-stamina`, and `attr-erection-quality`):

- **Four-Tier Cardiovascular Classification (`ILL` | `HEALTHY_NOT_SPORTY` | `HEALTHY_NORMAL` | `HEALTHY_SPORTY`):**
  - Projects the authoritative `heart_health` classification from `CHARACTER_HEALTH_PROFILE` (`heart_health_source = "CANONICAL_PROFILE"`) whenever present and not timestamped after `sim_tick`.
  - When `heart_health` is unspecified (`HEART_HEALTH_UNSPECIFIED`) while companion clinical biomarkers are present (`waking_heart_rate_bpm`, `blood_pressure`, `respiratory_health`, `vo2_max_ml_kg_min`, `muscle_condition`, `metabolic_health`, `immune_health`, `sleep_recovery_quality`, `stress_level`), deterministically infers the cardiovascular tier calibrated to developmental stage (`heart_health_source = "PHYSIOLOGICAL_INFERENCE"`).
  - When `CHARACTER_HEALTH_PROFILE` is missing, empty, or masked as future-dated (`updated_at_sim > sim_tick`), gracefully evaluates active role-play training (`"TRAINING_INFERRED"`) on eligible developmental stages or falls back cleanly to the age-stage `HEALTHY_NORMAL` baseline (`"MISSING_PROFILE_BASELINE"`, `profile_missing = true`) without erroring.
- **Developmental Age Stage & Active Role-Play Training State (`Concept.md` §2.4, §2.8):**
  - Consumes optional upstream `attr-biological-age` (`P2-10`) and `rp-lifestyle-profile` (`cardio_training_level`, `activity_status`, `weekly_cardio_minutes`, `training_consistency_pct`, `sustained_weeks`) via `DependencyAttributeValue` with strict consistency and temporal-isolation validation.
  - Evaluates `training_adaptation` across `NEWBORN`..`ELDER` stages (gating structured aerobic training strictly off for `NEWBORN`/`INFANT`, flagging `CLINICALLY_CONSTRAINED` / `RECOVERING` guidance for `ILL` characters, and sealing training trends as `HISTORICAL_SEALED` in `REPLAY_IMMUTABLE` and `DECEASED` states).
- **Clinical Narrative Guidance for Downstream Calculators (`cardio-tier-guidance-v1`):**
  - **`waking_heart_rate_guidance` (`attr-waking-heart-rate`):** Age-stage & tier-calibrated resting heart rate bands (`110–140 bpm` newborn/infant, `75–110+ bpm` child, `55–88+ bpm` adolescent, `45–59`/`60–74`/`75–90`/`>90 bpm` adult, elder shift), training HR drift trend, snapshot HR concordance, and `REALISTIC_FOG`-gated `+10–20 bpm` gestational elevation cue.
  - **`blood_pressure_guidance` (`attr-blood-pressure`, `attr-medical-drugs`):** Stage- and tier-calibrated systolic/diastolic target bands (`NORMAL` | `ELEVATED` | `HIGH`), vascular resistance profile, cardiovascular contraindication cue (`ILL`), modest non-`O` blood group vascular baseline note, snapshot BP concordance, and `REALISTIC_FOG`-gated gestational hemodynamic shift cue.
  - **`health_vitality_guidance` (`attr-health-vitality`):** Strictly monotone `[0..100]` cardiovascular vitality sub-score, recommended `0.18` synthesis weight, Desire Points recovery multiplier cue (`0.55`..`1.15`, `ADR-0020`), vitality trend, and clinical interpretation narrative.
- **Pre-Birth N/A, `REALISTIC_FOG` Anti-Spoiler & Post-Birth Deceased Capping:**
  - Returns `applicable = false` and `value = "N/A"` for unconceived, `CONCEIVED`, `GESTATING`, and `PRENATAL_LOSS` characters (ignoring pre-birth health or training inputs and filtering subclinical `CONCEIVED` prose under `REALISTIC_FOG`).
  - Conceals unconfirmed maternal pregnancies and unconfirmed §2.8.3 reappearance pregnancy write windows under `REALISTIC_FOG` outside GM supervisory view, and caps post-birth deceased records cleanly at `date_of_death` (`DECEASED_SEALED`).

### Package Layout

| Package | Responsibility |
| :--- | :--- |
| **`cmd/attr-heart-health`** | CLI entrypoint dispatching `serve`, `healthcheck`, and `version` with `-ldflags` build metadata and ordered Eco Modus `SIGTERM` graceful drain. |
| **`internal/config`** | Typed operational configuration embedding `libs/config` shared blocks (`ServiceInfo`, `ServerConfig`, `TelemetryConfig`, `LogConfig`, `EcoModeConfig`) with fail-fast cloud PQ Hybrid mTLS guardrails. *(Zero database, NATS, KEK, or biological magic-constant settings.)* |
| **`internal/domain`** | Pure, zero-I/O four-tier `heart_health` evaluation, biomarker inference, active RP training adaptation, `REALISTIC_FOG` & `REPLAY_IMMUTABLE` lock-state logic (`heart_health.go`), versioned downstream guidance builders (`guidance.go`), and sentinel errors (`errors.go`). |
| **`internal/service`** | Stateless calculation orchestration recording low-cardinality Prometheus metrics (`libs/telemetry`) and structured non-PII `log/slog` diagnostics (`libs/logging`). |
| **`internal/transport`** | Thin Post-Quantum Hybrid mTLS gRPC server (`libs/proto/grpcutil`) implementing `princesspink.attribute.v1.AttributeCalculatorService.Calculate`, strict RFC 9562 UUIDv7 and snapshot validation, `attr-biological-age` & `rp-lifestyle-profile` `DependencyAttributeValue` parsing, `structured_payload` projection, and sanitized status mapping. |

---

## Owned Schemas, Storage & Security Hardening

- **PostgreSQL 19+ Schema Owned:** `None` — stateless microservice with zero PostgreSQL credentials.
- **Column / Field Encryption (`ADR-0024`):** `None` — zero persistent storage; all internal gRPC and observability links enforce Post-Quantum Hybrid TLS 1.3 / mTLS in cloud environments (`dev`, `staging`, `prod`).
- **SQLite Artifacts Owned:** `None` (Phase 2 stateless embedded versioned guidance model `cardio-tier-guidance-v1`; Phase 4 introduces signed `health_mortality_curves.sqlite` for `sim-health`/`sim-mortality`).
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
  - `princesspink_sheet_heart_health_calculations_total` (`heart_health_tier`, `heart_health_source`, `result`) — strictly bounded labels with zero `character_uuid`, `user_uuid`, or `group_id` cardinality.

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
attr-heart-health serve

# Probe local loopback /readyz endpoint inside shell-less distroless containers
attr-heart-health healthcheck

# Print embedded semantic version, Git commit, and UTC build timestamp
attr-heart-health version
```

---

## Operational Configuration (`libs/config`)

All operational settings load via typed `libs/config` (`config.LoadWithOptions`) with fail-fast cloud guardrails. Cardiovascular tier thresholds and reference bands are never injected via environment variables.

| Variable Group | Environment Variables | Purpose / Defaults |
| :--- | :--- | :--- |
| **Service Identity** | `SERVICE_NAME`, `SERVICE_NAMESPACE`, `ENVIRONMENT`, `SERVICE_INSTANCE_ID` | Canonical microservice name (`attr-heart-health`), namespace/subnet (`character-sheet`), deployment tier (`local`, `dev`, `staging`, `prod`), and instance ID. |
| **Server & TLS** | `SERVER_HOST`, `SERVER_GRPC_PORT`, `SERVER_ADMIN_PORT`, `SERVER_SHUTDOWN_TIMEOUT`, `SERVER_TLS_*`, `SERVER_MTLS_ENABLED`, `TLS_PQ_REQUIRED`, `TLS_ALLOW_PURE_MLKEM1024` | Listener ports (`50051`/`9090`), drain timeout, and mandatory cloud PQ Hybrid TLS 1.3 / mTLS (`ADR-0012`, `ADR-0024`). |
| **Observability & Logging** | `OTEL_EXPORTER_OTLP_*`, `OTEL_TRACE_SAMPLE_RATIO`, `TELEMETRY_*`, `LOG_LEVEL`, `LOG_FORMAT`, `LOG_ADD_SOURCE` | OTel W3C tracing, Prometheus `/metrics`, and `log/slog` JSON stdout logging (`ADR-0003`, `ADR-0004`). |
| **Eco Modus** | `ECO_MODE_ENABLED`, `ECO_MODE_PROFILE`, `ECO_MODE_IDLE_COOLDOWN`, `ECO_MODE_LOGOUT_COOLDOWN`, `ECO_MODE_WAKE_TIMEOUT`, `ECO_MODE_SHUTDOWN_GRACE_PERIOD` | Scale-to-zero drain and wake SLO parameters (`ADR-0018`). |

---

## Local Verification Commands

Run all Linux-only quality gates from the repository root (`GOOS=linux` enforced by root [`Makefile`](../../Makefile)):

```bash
GOWORK=off make check SERVICE=attr-heart-health
GOWORK=off make test-cover SERVICE=attr-heart-health
GOWORK=off make doc SERVICE=attr-heart-health
make versions
GOWORK=off make build SERVICE=attr-heart-health
make qodana SERVICE=attr-heart-health
make docker-build SERVICE=attr-heart-health
make docker-scan SERVICE=attr-heart-health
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
- [`ADR-0020`](../../docs/architecture/ADR-0020-character-desire-points-and-biological-recovery.md) — Cardiovascular Desire Points recovery multiplier alignment.
