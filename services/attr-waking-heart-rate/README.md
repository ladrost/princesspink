# `services/attr-waking-heart-rate` — Lifecycle Resting Heart Rate & Age-Stage Reference Band Calculator

- **Module Path:** `github.com/ladrost/princesspink/services/attr-waking-heart-rate`
- **Service Version:** [`VERSION`](VERSION) (`0.1.0`, release tag format `attr-waking-heart-rate/v<VERSION>`)
- **Changelog:** [`CHANGELOG.md`](CHANGELOG.md)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off` in CI; optional local gitignored `go.work`; Linux-only static `GOOS=linux` `CGO_ENABLED=0` binaries per [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Kubernetes Namespace / Private Subnet:** `character-sheet` / `snet-character-sheet` ([`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md))
- **Eco Modus Tier:** `Tier 2A` (`gameplay-sheets`, [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md))
- **Governing Specifications:** [`docs/Concept.md` §2.4, §2.8, §4.3](../../docs/Concept.md), [`docs/BIOLOGY_SCIENTIST_GUIDE.md` §2.6–§2.7](../../docs/BIOLOGY_SCIENTIST_GUIDE.md), [`docs/architecture/c4-model.md`](../../docs/architecture/c4-model.md), [`ADR-0003`](../../docs/architecture/ADR-0003-shared-logging-library.md), [`ADR-0004`](../../docs/architecture/ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](../../docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0006`](../../docs/architecture/ADR-0006-shared-configuration-library.md), [`ADR-0007`](../../docs/architecture/ADR-0007-shared-uuid-utilities.md), [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md), [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)

---

## Purpose & Bounded Responsibility

`attr-waking-heart-rate` is a stateless, deterministic Eco Modus Tier 2A attribute calculator in PrincessPink's `character-sheet` bounded context (`snet-character-sheet`). It implements the uniform `princesspink.attribute.v1.AttributeCalculatorService` gRPC contract (`Calculate`) consumed by `sheet-aggregator` and downstream health, vascular, and reproduction-stat calculators (`attr-blood-pressure`, `attr-health-vitality`, `attr-repro-vitality`, and `attr-intercourse-stamina`):

- **Canonical `waking_heart_rate_bpm` Reporting & Lifecycle Trajectory Fallback:**
  - Projects the authoritative resting waking heart rate (`waking_heart_rate_bpm`, unit `bpm`) directly from `CHARACTER_HEALTH_PROFILE` (`waking_hr_source = "CANONICAL_PROFILE"`) whenever present and not timestamped after `sim_tick`.
  - When `waking_heart_rate_bpm` is absent or masked as future-dated (`updated_at_sim > sim_tick`), computes a deterministic age-, `heart_health`-, lifestyle-, and gestation-calibrated resting heart rate (`waking_hr_source = "LIFECYCLE_TRAJECTORY"`) across PrincessPink's embedded versioned reference model (`waking-hr-lifecycle-bands-v1`).
- **Age-Stage Reference Bands & `heart_health` Band Interpretation (`Concept.md` §2.4):**
  - **Newborn** (`0 to < 28 days`) & **Infant** (`28 days to < 2 years`): `110–140 bpm` physiological baseline (`141–175 bpm` / `141–170 bpm` elevated/unstable for `ILL`).
  - **Child** (`2 to < 12 years`): `80–110 bpm` physiological reference band (`75–95` sporty, `80–105` normal, `90–110` not sporty, `>110` [`111–135 bpm`] elevated/unstable `ILL`).
  - **Adolescent** (`12 to < 18 years`): `65–85 bpm` physiological reference band (`55–68` sporty, `65–80` normal, `75–85` not sporty, `>85` [`86–115 bpm`] elevated/unstable `ILL`).
  - **Adult** (`18 to < 65 years`): `heart_health`-calibrated reference bands — `HEALTHY_SPORTY` (`45–59 bpm`), `HEALTHY_NORMAL` (`60–74 bpm`), `HEALTHY_NOT_SPORTY` (`75–90 bpm`), and `ILL` (elevated/unstable `>90 bpm`, `91–115 bpm`).
  - **Elder** (`>= 65 years`): natural advanced-age autonomic shift — `HEALTHY_SPORTY` (`50–64 bpm`), `HEALTHY_NORMAL` (`64–78 bpm`), `HEALTHY_NOT_SPORTY` (`78–92 bpm`), and `ILL` (elevated/unstable `>92 bpm`, `93–115 bpm`).
  - Interprets observed BPM against both the age-stage reference band and the resolved `heart_health` tier (consuming optional upstream `attr-biological-age` [`P2-10`] and `attr-heart-health` [`P2-14`] dependencies via `DependencyAttributeValue`), classifying concordance (`ALIGNED`, `ALIGNED_GESTATIONAL`, `BELOW_EXPECTED_BAND`, `ABOVE_EXPECTED_BAND`, `UNSTABLE_ILL_ELEVATED`) and adult/elder `heart_health` band match (`ATHLETIC_BRADYCARDIC`, `HEALTHY_SPORTY_BAND`, `HEALTHY_NORMAL_BAND`, `HEALTHY_NOT_SPORTY_BAND`, `ILL_ELEVATED_BAND`).
- **Gestational Elevation (`+10–20 bpm`) & `REALISTIC_FOG` Anti-Spoiler Filtering (`Concept.md` §2.4, §2.8, §2.9.2):**
  - Models trimester-progressive gestational resting heart rate elevation (`+10–20 bpm` due to increased plasma volume and cardiac output across Trimesters 1–3, plus smooth postpartum and post-loss decay through `recovery_end_sim`).
  - Under `REALISTIC_FOG` outside GM supervisory views, unconfirmed pregnancies (`is_clinically_recognized = false`) and subclinical `PRE_IMPLANTATION_LOSS` events emit **zero** pregnancy-adjusted range text, **zero** obstetric summary cues, and omit `gestational_elevation` from `structured_payload` (`fog_filtered = true`), keeping the reported BPM strictly evaluated against non-pregnant reference bands without spoiling hidden conceptions.
  - Exposes `REPLAY_IMMUTABLE_PREGNANCY_MUTABLE` strictly during clinically observable §2.8.3 reappearance pregnancy/recovery windows (`waking_heart_rate_bpm` is allow-listed for pregnancy-driven maternal updates).
- **Role-Play Conditioning Trends & Lifestyle Modifiers:**
  - Consumes optional `rp-lifestyle-profile` and `attr-heart-health` guidance alongside `sleep_recovery_quality`, `stress_level`, and active `VIAGRA` medication state to classify directional resting HR conditioning trends (`DECREASING`, `STABLE`, `INCREASING`, `CLINICALLY_MONITORED`, `DEVELOPMENTAL_MATURATION`, `HISTORICAL_SEALED`).
- **Pre-Birth N/A & Post-Birth Deceased Capping:**
  - Returns `applicable = false`, `value = "N/A"`, and empty `unit` for unconceived, `CONCEIVED`, `GESTATING`, and `PRENATAL_LOSS` characters (filtering subclinical `CONCEIVED` prose under `REALISTIC_FOG`).
  - Caps post-birth deceased records cleanly at `date_of_death` (`DECEASED_SEALED`) and suppresses female-only obstetric signals for `MALE` characters.

### Package Layout

| Package | Responsibility |
| :--- | :--- |
| **`cmd/attr-waking-heart-rate`** | CLI entrypoint dispatching `serve`, `healthcheck`, and `version` with `-ldflags` build metadata and ordered Eco Modus `SIGTERM` graceful drain. |
| **`internal/config`** | Typed operational configuration embedding `libs/config` shared blocks (`ServiceInfo`, `ServerConfig`, `TelemetryConfig`, `LogConfig`, `EcoModeConfig`) with fail-fast cloud PQ Hybrid mTLS guardrails. *(Zero database, NATS, KEK, or biological magic-constant settings.)* |
| **`internal/domain`** | Pure, zero-I/O resting waking heart rate evaluation, age-stage & `heart_health`-calibrated reference bands (`reference.go`), gestational `+10–20 bpm` elevation with `REALISTIC_FOG` anti-spoiler gating, role-play conditioning trends, `REPLAY_IMMUTABLE` lock-state tracking (`waking_heart_rate.go`), and sentinel errors (`errors.go`). |
| **`internal/service`** | Stateless calculation orchestration recording low-cardinality Prometheus metrics (`libs/telemetry`) and structured non-PII `log/slog` diagnostics (`libs/logging`). |
| **`internal/transport`** | Thin Post-Quantum Hybrid mTLS gRPC server (`libs/proto/grpcutil`) implementing `princesspink.attribute.v1.AttributeCalculatorService.Calculate`, strict RFC 9562 UUIDv7 and snapshot validation, `attr-biological-age`, `attr-heart-health`, and `rp-lifestyle-profile` `DependencyAttributeValue` parsing, `structured_payload` projection, and sanitized status mapping. |

---

## Owned Schemas, Storage & Security Hardening

- **PostgreSQL 19+ Schema Owned:** `None` — stateless microservice with zero PostgreSQL credentials.
- **Column / Field Encryption (`ADR-0024`):** `None` — zero persistent storage; all internal gRPC and observability links enforce Post-Quantum Hybrid TLS 1.3 / mTLS in cloud environments (`dev`, `staging`, `prod`).
- **SQLite Artifacts Owned:** `None` (Phase 2 stateless embedded versioned reference model `waking-hr-lifecycle-bands-v1`; Phase 4 introduces signed `health_mortality_curves.sqlite` for `sim-health`/`sim-mortality`).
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
  - `princesspink_sheet_waking_heart_rate_calculations_total` (`developmental_stage`, `waking_hr_source`, `result`) — strictly bounded labels with zero `character_uuid`, `user_uuid`, or `group_id` cardinality.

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
attr-waking-heart-rate serve

# Probe local loopback /readyz endpoint inside shell-less distroless containers
attr-waking-heart-rate healthcheck

# Print embedded semantic version, Git commit, and UTC build timestamp
attr-waking-heart-rate version
```

---

## Operational Configuration (`libs/config`)

All operational settings load via typed `libs/config` (`config.LoadWithOptions`) with fail-fast cloud guardrails. Resting heart rate reference bands and physiological constants are never injected via environment variables.

| Variable Group | Environment Variables | Purpose / Defaults |
| :--- | :--- | :--- |
| **Service Identity** | `SERVICE_NAME`, `SERVICE_NAMESPACE`, `ENVIRONMENT`, `SERVICE_INSTANCE_ID` | Canonical microservice name (`attr-waking-heart-rate`), namespace/subnet (`character-sheet`), deployment tier (`local`, `dev`, `staging`, `prod`), and instance ID. |
| **Server & TLS** | `SERVER_HOST`, `SERVER_GRPC_PORT`, `SERVER_ADMIN_PORT`, `SERVER_SHUTDOWN_TIMEOUT`, `SERVER_TLS_*`, `SERVER_MTLS_ENABLED`, `TLS_PQ_REQUIRED`, `TLS_ALLOW_PURE_MLKEM1024` | Listener ports (`50051`/`9090`), drain timeout, and mandatory cloud PQ Hybrid TLS 1.3 / mTLS (`ADR-0012`, `ADR-0024`). |
| **Observability & Logging** | `OTEL_EXPORTER_OTLP_*`, `OTEL_TRACE_SAMPLE_RATIO`, `TELEMETRY_*`, `LOG_LEVEL`, `LOG_FORMAT`, `LOG_ADD_SOURCE` | OTel W3C tracing, Prometheus `/metrics`, and `log/slog` JSON stdout logging (`ADR-0003`, `ADR-0004`). |
| **Eco Modus** | `ECO_MODE_ENABLED`, `ECO_MODE_PROFILE`, `ECO_MODE_IDLE_COOLDOWN`, `ECO_MODE_LOGOUT_COOLDOWN`, `ECO_MODE_WAKE_TIMEOUT`, `ECO_MODE_SHUTDOWN_GRACE_PERIOD` | Scale-to-zero drain and wake SLO parameters (`ADR-0018`). |

---

## Local Verification Commands

Run all Linux-only quality gates from the repository root (`GOOS=linux` enforced by root [`Makefile`](../../Makefile)):

```bash
GOWORK=off make check SERVICE=attr-waking-heart-rate
GOWORK=off make test-cover SERVICE=attr-waking-heart-rate
GOWORK=off make doc SERVICE=attr-waking-heart-rate
make versions
GOWORK=off make build SERVICE=attr-waking-heart-rate
make qodana SERVICE=attr-waking-heart-rate
make docker-build SERVICE=attr-waking-heart-rate
make docker-scan SERVICE=attr-waking-heart-rate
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
