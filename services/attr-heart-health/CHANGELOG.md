# Changelog — `services/attr-heart-health`

All notable changes to **`services/attr-heart-health`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this microservice adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and scoped release Git tags (`attr-heart-health/v<MAJOR.MINOR.PATCH>` created after merge via `make tag SERVICE=attr-heart-health` — never in feature PRs).

## [Unreleased]

## [0.1.0] - 2027-01-01

### Added

- Initial Phase 2 (Wave 2C, `P2-14`) implementation of `services/attr-heart-health` (`github.com/ladrost/princesspink/services/attr-heart-health`, Eco Modus Tier 2A, `character-sheet` / `snet-character-sheet`) exposing `princesspink.attribute.v1.AttributeCalculatorService.Calculate` over internal Post-Quantum Hybrid mTLS gRPC (`serve`, `healthcheck`, `version`).
- Four-tier cardiovascular classification (`ILL`, `HEALTHY_NOT_SPORTY`, `HEALTHY_NORMAL`, `HEALTHY_SPORTY`) from canonical `CHARACTER_HEALTH_PROFILE` snapshots, deterministic physiological biomarker inference when `heart_health` is unspecified, and age-stage baseline fallback when `CHARACTER_HEALTH_PROFILE` is absent or masked as future-dated.
- Active role-play training adaptation (`rp-lifestyle-profile` dependency) integrated across developmental age stages (`NEWBORN` through `ELDER`, gating structured aerobic training off during infancy and sealing historical trends in `REPLAY_IMMUTABLE` and `DECEASED` states) alongside upstream `attr-biological-age` (`P2-10`) dependency reconciliation.
- Structured clinical narrative guidance (`cardio-tier-guidance-v1`) for downstream `attr-waking-heart-rate` (`P2-15`, age-stage & tier waking HR bands, training drift, gestational `+10–20 bpm` elevation), `attr-blood-pressure` (`P2-32`, systolic/diastolic bands, vascular resistance profile, cardiovascular contraindication & non-`O` vascular cues), and `attr-health-vitality` (`P2-33`, strictly monotone `0–100` cardiovascular vitality score, `0.18` axis weight, and `ADR-0020` Desire Points recovery multiplier cue).
- Static multi-stage Linux-only container image (`Dockerfile`, `CGO_ENABLED=0`, `gcr.io/distroless/static-debian13:nonroot`) and comprehensive `-race` domain, service, CLI, and gRPC transport test suites verifying all four tiers, missing/prenatal handling, and concurrent determinism.

### Security

- Anti-spoiler `REALISTIC_FOG` gating conceals unconfirmed pregnancies, subclinical `CONCEIVED` gestation prose, and unconfirmed §2.8.3 reappearance pregnancy write windows for non-GM views so unconfirmed gestations emit zero obstetric cues while keeping full clinical detail in `CLINICAL_TRANSPARENT` and GM supervisory views.
- Defense-in-depth temporal isolation masks future `date_of_birth`, `date_of_death`, `health.updated_at_sim`, `rp-lifestyle-profile.updated_at_sim`, and `active_pregnancy.started_at_sim` beyond `sim_tick`, enforces mandatory cloud Post-Quantum Hybrid TLS 1.3 / mTLS (`libs/config`, `libs/proto/grpcutil`), strict RFC 9562 UUIDv7 validation, and zero-PII structured logging (`libs/logging`) with low-cardinality Prometheus metrics (`libs/telemetry`).

[Unreleased]: https://github.com/ladrost/princesspink/compare/attr-heart-health/v0.1.0...HEAD
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/attr-heart-health/v0.1.0
