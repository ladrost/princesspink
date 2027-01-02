# Changelog — `services/attr-muscle-condition`

All notable changes to **`services/attr-muscle-condition`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this microservice adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and scoped release Git tags (`attr-muscle-condition/v<MAJOR.MINOR.PATCH>` created after merge via `make tag SERVICE=attr-muscle-condition` — never in feature PRs).

## [Unreleased]

## [0.1.0] - 2027-01-02

### Added

- Initial Phase 2 (Wave 2C, `P2-16`) implementation of `services/attr-muscle-condition` (`github.com/ladrost/princesspink/services/attr-muscle-condition`, Eco Modus Tier 2A, `character-sheet` / `snet-character-sheet`) exposing `princesspink.attribute.v1.AttributeCalculatorService.Calculate` over internal Post-Quantum Hybrid mTLS gRPC (`serve`, `healthcheck`, `version`).
- Four-tier musculoskeletal conditioning evaluation (`WEAK`, `NORMAL`, `SPORTY`, `BODY_BUILDER`) from canonical `CHARACTER_HEALTH_PROFILE` snapshots, deterministic physiological biomarker inference when `muscle_condition` is unspecified, active role-play strength/resistance training inference (`rp-lifestyle-profile`), and developmental baseline fallback when `CHARACTER_HEALTH_PROFILE` is absent or masked as future-dated.
- Developmental growth and sarcopenia lifecycle annotations (`musculoskeletal-tier-guidance-v1`) spanning `NEWBORN` (`NEONATAL_MYOGENESIS`), `INFANT` (`INFANT_MOTOR_DEVELOPMENT`), `CHILD` (`CHILDHOOD_GROWTH`), `ADOLESCENT` (`PUBERTAL_ACCRUAL`), `ADULT` (`PEAK_ADULT_MASS`, `MID_ADULT_MAINTENANCE`, `LATE_ADULT_PRE_SARCOPENIC`), and `ELDER` (`ELDER_SARCOPENIA_WINDOW`), with calibrated sarcopenia risk bands, attenuation factors, and hypertrophy eligibility guards.
- Downstream lean-mass clinical interpretation guidance for `attr-bmi` (`P2-22`, distinguishing athletic and body-builder muscular weight from excess adiposity plus low-lean-mass caution for `WEAK`), `attr-body-fat-index` (`P2-25`, sex- and stage-calibrated body-fat percentage offsets, essential-fat floors, skeletal muscle share of lean body mass, bone mechanical loading stimulus, and BMR lean-mass multiplier cues for `attr-lean-body-mass`, `attr-muscle-mass`, `attr-bone-mass`, and `attr-bmr`), and `attr-health-vitality` (`P2-33`, monotone `0–100` musculoskeletal vitality sub-score).
- Static multi-stage Linux-only container image (`Dockerfile`, `CGO_ENABLED=0`, `gcr.io/distroless/static-debian13:nonroot`) and comprehensive `-race` domain, service, CLI, and gRPC transport test suites verifying all four `muscle_condition` states, developmental growth/sarcopenia annotations, downstream lean-mass guidance, pre-birth/deceased handling, and concurrent determinism.

### Security

- Anti-spoiler `REALISTIC_FOG` gating conceals unconfirmed pregnancies, subclinical `CONCEIVED` gestation prose, and unconfirmed §2.8.3 reappearance pregnancy write windows for non-GM views so unconfirmed gestations emit zero obstetric cues while keeping full clinical detail in `CLINICAL_TRANSPARENT` and GM supervisory views.
- Defense-in-depth temporal isolation masks future `date_of_birth`, `date_of_death`, `health.updated_at_sim`, `anthropometrics.updated_at_sim`, `rp-lifestyle-profile.updated_at_sim`, and `active_pregnancy.started_at_sim` beyond `sim_tick`, enforces mandatory cloud Post-Quantum Hybrid TLS 1.3 / mTLS (`libs/config`, `libs/proto/grpcutil`), strict RFC 9562 UUIDv7 validation, and zero-PII structured logging (`libs/logging`) with low-cardinality Prometheus metrics (`libs/telemetry`).

[Unreleased]: https://github.com/ladrost/princesspink/compare/attr-muscle-condition/v0.1.0...HEAD
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/attr-muscle-condition/v0.1.0
