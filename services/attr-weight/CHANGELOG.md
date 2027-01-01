# Changelog — `services/attr-weight`

All notable changes to **`services/attr-weight`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this microservice adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and scoped release Git tags (`attr-weight/v<MAJOR.MINOR.PATCH>` created after merge via `make tag SERVICE=attr-weight` — never in feature PRs).

## [Unreleased]

### Changed
- Updated LICENSE

## [0.1.0] - 2026-12-31

### Added

- Initial Phase 2 (Wave 2C, `P2-13`) implementation of `services/attr-weight` (`github.com/ladrost/princesspink/services/attr-weight`, Eco Modus Tier 2A, `character-sheet` / `snet-character-sheet`) exposing `princesspink.attribute.v1.AttributeCalculatorService.Calculate` over internal Post-Quantum Hybrid mTLS gRPC (`serve`, `healthcheck`, `version`).
- Sex-specific Cole Box-Cox LMS weight-for-age curves (`who-cdc-iom-weight-lms-v1`, calibrated to WHO 2006/2007, CDC/NHANES adult height-calibrated reference ranges, and gradual late-life sarcopenic trends) interpolated via Fritsch-Carlson monotone piecewise cubic Hermite (PCHIP) splines with Z-scores, clinical percentiles (`0.1`–`99.9`), `P5–P95` / healthy BMI reference bands, and five body-mass bands (`VERY_LOW`..`VERY_HIGH`).
- IOM 2009 / Rasmussen & Yaktine gestational weight gain and physiological recovery delta modeling across singleton and multiple gestations (`TRIMESTER_1`–`TRIMESTER_3`), postpartum delivery shed and involution (`POSTPARTUM_RECOVERY`), and stage-proportional post-prenatal-loss recovery (`POST_LOSS_RECOVERY`), converging back to baseline at `recovery_end_sim` while strictly suppressing obstetric context for male and prenatal characters.
- Audited `LIVE_PRIMARY` `WEIGHT_ADJUSTMENT` provenance marker reporting (`delta_kg`, `delta_pct`, audit IDs, simulated timestamp, role-play rationale, active vs. superseded state, and read-only lock markers) alongside explicit `REPLAY_IMMUTABLE` lock state signaling (`LIVE_PRIMARY_MUTABLE`, `REPLAY_IMMUTABLE_SEALED`, `REPLAY_IMMUTABLE_PREGNANCY_MUTABLE`, `DECEASED_SEALED`, and `NOT_APPLICABLE`).
- Upstream `attr-biological-age` (`P2-10`), optional `attr-height` (`P2-12`), and optional `weight-adjustment` `DependencyAttributeValue` parsing with strict calendar, lifecycle, and UUIDv7 consistency validation.
- Static multi-stage Linux-only container image (`Dockerfile`, `CGO_ENABLED=0`, `gcr.io/distroless/static-debian13:nonroot`) and comprehensive `-race` domain, service, CLI, and gRPC transport test suites.

### Security

- Anti-spoiler `REALISTIC_FOG` gating strips unconfirmed pregnancy and subclinical `PRE_IMPLANTATION_LOSS` gestational/recovery weight attribution, phase labels, summary cues, and §2.8.3 reappearance-pregnancy write-window indicators for non-GM views so unconfirmed gestations remain indistinguishable from same-weight non-pregnant baselines while keeping full visibility in `CLINICAL_TRANSPARENT` and GM supervisory views.
- Defense-in-depth temporal isolation masks future `date_of_birth`, `date_of_death`, `anthropometrics.updated_at_sim`, `adjusted_at_sim`, `pregnancy.started_at_sim`, and `pregnancy.resolved_at_sim` beyond `sim_tick`, rejects invalid `REPLAY_IMMUTABLE`-origin GM weight adjustments, enforces mandatory cloud Post-Quantum Hybrid TLS 1.3 / mTLS (`libs/config`, `libs/proto/grpcutil`), strict RFC 9562 UUIDv7 validation, and zero-PII structured logging (`libs/logging`) with low-cardinality Prometheus metrics (`libs/telemetry`).

[Unreleased]: https://github.com/ladrost/princesspink/compare/attr-weight/v0.1.0...HEAD
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/attr-weight/v0.1.0
