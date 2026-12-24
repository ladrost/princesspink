# `services/attr-blood-type` — Immutable Mendelian ABO + RhD Blood Group & Maternal `rh_sensitized` Attribute Calculator

- **Module Path:** `github.com/ladrost/princesspink/services/attr-blood-type`
- **Service Version:** [`VERSION`](VERSION) (`0.1.0`, release tag format `attr-blood-type/v<VERSION>`)
- **Changelog:** [`CHANGELOG.md`](CHANGELOG.md)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off` in CI; optional local gitignored `go.work`; Linux-only static `GOOS=linux` `CGO_ENABLED=0` binaries per [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Kubernetes Namespace / Private Subnet:** `character-sheet` / `snet-character-sheet` ([`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md))
- **Eco Modus Tier:** `Tier 2A` (`gameplay-sheets`, [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md))
- **Governing Specifications:** [`docs/Concept.md` §2.4–§2.6, §4.3](../../docs/Concept.md), [`docs/BIOLOGY_SCIENTIST_GUIDE.md` §2.2, §2.6](../../docs/BIOLOGY_SCIENTIST_GUIDE.md), [`docs/architecture/c4-model.md`](../../docs/architecture/c4-model.md), [`ADR-0003`](../../docs/architecture/ADR-0003-shared-logging-library.md), [`ADR-0004`](../../docs/architecture/ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](../../docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0006`](../../docs/architecture/ADR-0006-shared-configuration-library.md), [`ADR-0007`](../../docs/architecture/ADR-0007-shared-uuid-utilities.md), [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md), [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)

---

## Purpose & Bounded Responsibility

`attr-blood-type` is a stateless, deterministic Eco Modus Tier 2A attribute calculator in PrincessPink's `character-sheet` bounded context (`snet-character-sheet`). It implements the uniform `princesspink.attribute.v1.AttributeCalculatorService` gRPC contract (`Calculate`) consumed by `sheet-aggregator` and downstream clinical calculators:

- **Immutable Mendelian ABO + RhD Phenotype Projection:** Projects all eight canonical human blood groups (`A+`, `A-`, `B+`, `B-`, `AB+`, `AB-`, `O+`, `O-`) together with expressed RBC surface antigens, naturally occurring plasma antibodies, non-`O` vascular predisposition flag, and symmetric RBC donor/recipient compatibility lists.
- **Discovery-Mode-Gated Allele Genotype Digest (`I^A`/`I^B`/`i`, `D`/`d`):**
  - Validates any supplied `GenomeSummaryDigest` allele codes (`AA`, `AO`, `BB`, `BO`, `AB`, `OO` on chromosome `9q34`; `DD`, `Dd`, `dd` on chromosome `1p36`) for strict Mendelian consistency against `blood_type` in all modes.
  - Under `CLINICAL_TRANSPARENT` or `is_gm_supervisory_view`, reveals the formatted diploid Mendelian genotype digest (e.g., `I^A / i ; D / d`), zygosity classifications, and deterministic phenotype-inferred allele possibilities when a digest is omitted.
  - Under `REALISTIC_FOG`, suppresses hidden carrier allele codes and zygosity completely (`genotype_revealed = false`, `fog_filtered = true` when withheld) and masks subclinical `CONCEIVED` prenatal typing prior to clinical recognition.
- **`REALISTIC_FOG`-Safe Maternal `rh_sensitized` Status for `Rh-` Females & Strict Male Suppression:**
  - For born `Rh-` `FEMALE` characters, reports confirmed `SENSITIZED` / `UNSENSITIZED` status when permitted by `CLINICAL_TRANSPARENT`, GM supervisory view, `PRE_MENARCHE` baseline, or clinically recognized obstetric screening/high-risk evidence on or before `sim_tick`. Prior to confirmation under `REALISTIC_FOG`, emits strictly indistinguishable `UNCONFIRMED` status and omits the `rh_sensitized` and `rhig_prophylaxis_relevant` booleans so zero secret bits leak.
  - Rejects biologically impossible states (`rh_sensitized = true` on `Rh+`, `PRE_MENARCHE`, or prenatal females) with `codes.InvalidArgument`.
  - For all `MALE` characters, strictly suppresses all maternal-only sensitization fields across both transport and domain layers (`rh_sensitized`, `rh_sensitization_status`, `rh_sensitization_confirmed`, `maternal_rh_sensitization_applicable`, `rhig_prophylaxis_relevant`, and maternal Rh incompatibility fields are never emitted).
- **Structured Maternal-Fetal & Paternal Compatibility Indicators:**
  - Born `FEMALE` characters receive structured `MATERNAL` compatibility metadata covering RhD fetal incompatibility risk (`NONE`, `SENSITIZATION_ELIGIBLE`, `HIGH_SENSITIZED`, `UNCONFIRMED_RH_NEGATIVE`), RhIg prophylaxis relevance (when confirmed), ABO maternal-fetal incompatibility band (`NONE`, `MINOR`, `MILD_TO_MODERATE`), compatible/incompatible fetal antigen groups, and non-`O` vascular predisposition.
  - Born `MALE` characters receive structured `PATERNAL` Mendelian transmission metadata (`NONE_NEGATIVE`, `POSSIBLE_POSITIVE`, `OBLIGATE_POSITIVE`, `HETEROZYGOUS_50_PERCENT`, and revealed transmissible ABO alleles) with zero maternal sensitization exposure.

### Package Layout

| Package | Responsibility |
| :--- | :--- |
| **`cmd/attr-blood-type`** | CLI entrypoint dispatching `serve`, `healthcheck`, and `version` with `-ldflags` build metadata and ordered Eco Modus `SIGTERM` graceful drain. |
| **`internal/config`** | Typed operational configuration embedding `libs/config` shared blocks (`ServiceInfo`, `ServerConfig`, `TelemetryConfig`, `LogConfig`, `EcoModeConfig`) with fail-fast cloud PQ Hybrid mTLS guardrails. *(Zero database, NATS, KEK, or biological magic-constant settings.)* |
| **`internal/domain`** | Pure, zero-I/O Mendelian ABO + RhD phenotype catalog, allele consistency validation, discovery-mode genotype gating, anti-spoiler `REALISTIC_FOG` maternal sensitization confirmation logic, male maternal-field suppression, and structured compatibility builders. |
| **`internal/service`** | Stateless calculation orchestration recording low-cardinality Prometheus metrics (`libs/telemetry`) and structured non-PII `log/slog` diagnostics (`libs/logging`). |
| **`internal/transport`** | Thin Post-Quantum Hybrid mTLS gRPC server (`libs/proto/grpcutil`) implementing `princesspink.attribute.v1.AttributeCalculatorService.Calculate`, strict RFC 9562 UUIDv7 and snapshot validation, `structured_payload` projection, and sanitized status mapping. |

---

## Owned Schemas, Storage & Security Hardening

- **PostgreSQL 19+ Schema Owned:** `None` — stateless microservice with zero PostgreSQL credentials.
- **Column / Field Encryption (`ADR-0024`):** `None` — zero persistent storage; all internal gRPC and observability links enforce Post-Quantum Hybrid TLS 1.3 / mTLS in cloud environments (`dev`, `staging`, `prod`).
- **SQLite Artifacts Owned:** `None`.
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
  - `princesspink_sheet_blood_type_calculations_total` (`blood_type`, `discovery_mode`, `result`) — strictly bounded labels with zero `character_uuid`, `user_uuid`, or `group_id` cardinality.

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
attr-blood-type serve

# Probe local loopback /readyz endpoint inside shell-less distroless containers
attr-blood-type healthcheck

# Print embedded semantic version, Git commit, and UTC build timestamp
attr-blood-type version
```

---

## Operational Configuration (`libs/config`)

All operational settings load via typed `libs/config` (`config.LoadWithOptions`) with fail-fast cloud guardrails. Genetic and immunogenetic constants are never injected via environment variables.

| Variable Group | Environment Variables | Purpose / Defaults |
| :--- | :--- | :--- |
| **Service Identity** | `SERVICE_NAME`, `SERVICE_NAMESPACE`, `ENVIRONMENT`, `SERVICE_INSTANCE_ID` | Canonical microservice name (`attr-blood-type`), namespace/subnet (`character-sheet`), deployment tier (`local`, `dev`, `staging`, `prod`), and instance ID. |
| **Server & TLS** | `SERVER_HOST`, `SERVER_GRPC_PORT`, `SERVER_ADMIN_PORT`, `SERVER_SHUTDOWN_TIMEOUT`, `SERVER_TLS_*`, `SERVER_MTLS_ENABLED`, `TLS_PQ_REQUIRED`, `TLS_ALLOW_PURE_MLKEM1024` | Listener ports (`50051`/`9090`), drain timeout, and mandatory cloud PQ Hybrid TLS 1.3 / mTLS (`ADR-0012`, `ADR-0024`). |
| **Observability & Logging** | `OTEL_EXPORTER_OTLP_*`, `OTEL_TRACE_SAMPLE_RATIO`, `TELEMETRY_*`, `LOG_LEVEL`, `LOG_FORMAT`, `LOG_ADD_SOURCE` | OTel W3C tracing, Prometheus `/metrics`, and `log/slog` JSON stdout logging (`ADR-0003`, `ADR-0004`). |
| **Eco Modus** | `ECO_MODE_ENABLED`, `ECO_MODE_PROFILE`, `ECO_MODE_IDLE_COOLDOWN`, `ECO_MODE_LOGOUT_COOLDOWN`, `ECO_MODE_WAKE_TIMEOUT`, `ECO_MODE_SHUTDOWN_GRACE_PERIOD` | Scale-to-zero drain and wake SLO parameters (`ADR-0018`). |

---

## Local Verification Commands

Run all Linux-only quality gates from the repository root (`GOOS=linux` enforced by root [`Makefile`](../../Makefile)):

```bash
GOWORK=off make check SERVICE=attr-blood-type
GOWORK=off make test-cover SERVICE=attr-blood-type
GOWORK=off make doc SERVICE=attr-blood-type
make versions
GOWORK=off make build SERVICE=attr-blood-type
make qodana SERVICE=attr-blood-type
make docker-build SERVICE=attr-blood-type
make docker-scan SERVICE=attr-blood-type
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
