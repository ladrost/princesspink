# `services/attr-height` — Polygenic & Lifecycle Height Trajectory Attribute Calculator

- **Module Path:** `github.com/ladrost/princesspink/services/attr-height`
- **Service Version:** [`VERSION`](VERSION) (`0.1.1`, release tag format `attr-height/v<VERSION>`)
- **Changelog:** [`CHANGELOG.md`](CHANGELOG.md)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off` in CI; optional local gitignored `go.work`; Linux-only static `GOOS=linux` `CGO_ENABLED=0` binaries per [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Kubernetes Namespace / Private Subnet:** `character-sheet` / `snet-character-sheet` ([`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md))
- **Eco Modus Tier:** `Tier 2A` (`gameplay-sheets`, [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md))
- **Governing Specifications:** [`docs/Concept.md` §2.4, §4.3](../../docs/Concept.md), [`docs/BIOLOGY_SCIENTIST_GUIDE.md` §2.7, §3.3](../../docs/BIOLOGY_SCIENTIST_GUIDE.md), [`docs/architecture/c4-model.md`](../../docs/architecture/c4-model.md), [`ADR-0003`](../../docs/architecture/ADR-0003-shared-logging-library.md), [`ADR-0004`](../../docs/architecture/ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](../../docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0006`](../../docs/architecture/ADR-0006-shared-configuration-library.md), [`ADR-0007`](../../docs/architecture/ADR-0007-shared-uuid-utilities.md), [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md), [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)

---

## Purpose & Bounded Responsibility

`attr-height` is a stateless, deterministic Eco Modus Tier 2A attribute calculator in PrincessPink's `character-sheet` bounded context (`snet-character-sheet`). It implements the uniform `princesspink.attribute.v1.AttributeCalculatorService` gRPC contract (`Calculate`) consumed by `sheet-aggregator` and downstream body-composition calculators (`attr-bmi`, `attr-body-surface-area`, `attr-ideal-weight`, `attr-body-fat-index`, `attr-lean-body-mass`, `attr-body-water`, `attr-bone-mass`, and `attr-bmr`):

- **Current Stature (`height_cm`, `height_m`) from Canonical Ledger or Polygenic Trajectory:**
  - Uses the authoritative canonical `anthropometrics.height_cm` reconstructed by `character-registry` as of `sim_tick` (`height_source = "CANONICAL_LEDGER"`) whenever present and not timestamped after `sim_tick`.
  - When `anthropometrics.height_cm` is unset on a born character snapshot, projects stature deterministically from the character's sex-specific Cole Box-Cox **LMS** polygenic height trajectory (`height_source = "POLYGENIC_TRAJECTORY"`), incorporating early-childhood genetic canalization (`0–5` years) from `genome_digest.height_polygenic_score`.
- **Sex-Dimorphic Developmental Growth Curves, Percentiles & Growth Velocity (`who-cdc-blsa-lms-v1`):**
  - Evaluates $C^1$-smooth Fritsch-Carlson monotone piecewise cubic Hermite (PCHIP) Cole LMS curves calibrated to WHO 2006 (0–5 yr), WHO 2007 (5–19 yr), CDC/NHANES adult plateau (20–40 yr), and Baltimore Longitudinal Study of Aging late-life decline (40–115 yr, Sorkin et al. 1999).
  - Models every lifespan growth regime: rapid newborn/infant growth (`INFANT_RAPID_GROWTH`), steady childhood growth (`CHILDHOOD_STEADY_GROWTH`), sex-dimorphic adolescent pubertal growth spurts (`ADOLESCENT_PUBERTAL_SPURT`: female PHV ~11.5–12.0 yr vs. male PHV ~13.5–14.0 yr), late-adolescent epiphyseal taper (`LATE_ADOLESCENT_DECELERATION`), flat adult plateau (`ADULT_PLATEAU`, `0.00 cm/yr`), and gradual late-life decline (`LATE_LIFE_DECLINE`, `< 0.00 cm/yr`).
  - Computes age- and sex-specific LMS Z-scores, clinical percentiles (`0.1`–`99.9`), stature bands (`VERY_SHORT`, `SHORT`, `AVERAGE`, `TALL`, `VERY_TALL`), `P5–P95` clinical reference ranges, and analytic growth velocity (`cm/yr`).
- **Upstream `attr-biological-age` (`P2-10`) Dependency Integration & Fallback:**
  - Consumes upstream `DependencyAttributeValue` entries with `attribute_key = "attr-biological-age"` (`age_source = "DEPENDENCY_BIOLOGICAL_AGE"`), cross-validating developmental stage, born/deceased/prenatal-loss flags, and decimal age consistency against `context_snapshot.identity`, while falling back cleanly to exact Gregorian calendar age calculation (`age_source = "SNAPSHOT_IDENTITY"`) when omitted.
- **Pre-Birth N/A Handling, Deceased Capping & `REALISTIC_FOG` Anti-Spoiler Protection:**
  - Returns `applicable = false`, `value = "N/A"`, and empty `unit` for unconceived, `CONCEIVED`, `GESTATING`, and prenatal-loss characters (never leaking future birth dates or post-birth stature).
  - Caps post-birth deceased stature and age cleanly at `date_of_death` with `growth_phase = "DECEASED_FINAL"` and `0.00 cm/yr` velocity while masking future `date_of_death` or `anthropometrics.updated_at_sim` beyond `sim_tick`.
  - Under `REALISTIC_FOG` (outside GM supervisory view), conceals raw `height_polygenic_score`, trajectory deltas, and future `projected_adult_height_cm`, and derives canonical-ledger velocity strictly from observable stature so hidden polygenic scores never leak.

### Package Layout

| Package | Responsibility |
| :--- | :--- |
| **`cmd/attr-height`** | CLI entrypoint dispatching `serve`, `healthcheck`, and `version` with `-ldflags` build metadata and ordered Eco Modus `SIGTERM` graceful drain. |
| **`internal/config`** | Typed operational configuration embedding `libs/config` shared blocks (`ServiceInfo`, `ServerConfig`, `TelemetryConfig`, `LogConfig`, `EcoModeConfig`) with fail-fast cloud PQ Hybrid mTLS guardrails. *(Zero database, NATS, KEK, or biological magic-constant settings.)* |
| **`internal/domain`** | Pure, zero-I/O Cole Box-Cox LMS sex-specific stature curves (`lms.go`), PCHIP monotone cubic Hermite interpolation and analytic velocity derivatives, genetic canalization, biological age dependency reconciliation, pre-birth N/A and deceased capping rules, `REALISTIC_FOG` gating, and sentinel errors (`height.go`). |
| **`internal/service`** | Stateless calculation orchestration recording low-cardinality Prometheus metrics (`libs/telemetry`) and structured non-PII `log/slog` diagnostics (`libs/logging`). |
| **`internal/transport`** | Thin Post-Quantum Hybrid mTLS gRPC server (`libs/proto/grpcutil`) implementing `princesspink.attribute.v1.AttributeCalculatorService.Calculate`, strict RFC 9562 UUIDv7 and snapshot validation, `attr-biological-age` `DependencyAttributeValue` parsing, `structured_payload` projection, and sanitized status mapping. |

---

## Owned Schemas, Storage & Security Hardening

- **PostgreSQL 19+ Schema Owned:** `None` — stateless microservice with zero PostgreSQL credentials.
- **Column / Field Encryption (`ADR-0024`):** `None` — zero persistent storage; all internal gRPC and observability links enforce Post-Quantum Hybrid TLS 1.3 / mTLS in cloud environments (`dev`, `staging`, `prod`).
- **SQLite Artifacts Owned:** `None` (Phase 2 stateless embedded versioned WHO/CDC/BLSA LMS reference curve `who-cdc-blsa-lms-v1`; Phase 4 introduces signed `health_mortality_curves.sqlite` for `sim-health`/`sim-mortality`).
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
  - `princesspink_sheet_height_calculations_total` (`growth_phase`, `height_source`, `result`) — strictly bounded labels with zero `character_uuid`, `user_uuid`, or `group_id` cardinality.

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
attr-height serve

# Probe local loopback /readyz endpoint inside shell-less distroless containers
attr-height healthcheck

# Print embedded semantic version, Git commit, and UTC build timestamp
attr-height version
```

---

## Operational Configuration (`libs/config`)

All operational settings load via typed `libs/config` (`config.LoadWithOptions`) with fail-fast cloud guardrails. Anthropometric and Cole LMS curve parameters are never injected via environment variables.

| Variable Group | Environment Variables | Purpose / Defaults |
| :--- | :--- | :--- |
| **Service Identity** | `SERVICE_NAME`, `SERVICE_NAMESPACE`, `ENVIRONMENT`, `SERVICE_INSTANCE_ID` | Canonical microservice name (`attr-height`), namespace/subnet (`character-sheet`), deployment tier (`local`, `dev`, `staging`, `prod`), and instance ID. |
| **Server & TLS** | `SERVER_HOST`, `SERVER_GRPC_PORT`, `SERVER_ADMIN_PORT`, `SERVER_SHUTDOWN_TIMEOUT`, `SERVER_TLS_*`, `SERVER_MTLS_ENABLED`, `TLS_PQ_REQUIRED`, `TLS_ALLOW_PURE_MLKEM1024` | Listener ports (`50051`/`9090`), drain timeout, and mandatory cloud PQ Hybrid TLS 1.3 / mTLS (`ADR-0012`, `ADR-0024`). |
| **Observability & Logging** | `OTEL_EXPORTER_OTLP_*`, `OTEL_TRACE_SAMPLE_RATIO`, `TELEMETRY_*`, `LOG_LEVEL`, `LOG_FORMAT`, `LOG_ADD_SOURCE` | OTel W3C tracing, Prometheus `/metrics`, and `log/slog` JSON stdout logging (`ADR-0003`, `ADR-0004`). |
| **Eco Modus** | `ECO_MODE_ENABLED`, `ECO_MODE_PROFILE`, `ECO_MODE_IDLE_COOLDOWN`, `ECO_MODE_LOGOUT_COOLDOWN`, `ECO_MODE_WAKE_TIMEOUT`, `ECO_MODE_SHUTDOWN_GRACE_PERIOD` | Scale-to-zero drain and wake SLO parameters (`ADR-0018`). |

---

## Local Verification Commands

Run all Linux-only quality gates from the repository root (`GOOS=linux` enforced by root [`Makefile`](../../Makefile)):

```bash
GOWORK=off make check SERVICE=attr-height
GOWORK=off make test-cover SERVICE=attr-height
GOWORK=off make doc SERVICE=attr-height
make versions
GOWORK=off make build SERVICE=attr-height
make qodana SERVICE=attr-height
make docker-build SERVICE=attr-height
make docker-scan SERVICE=attr-height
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
