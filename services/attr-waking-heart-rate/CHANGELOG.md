# Changelog — `services/attr-waking-heart-rate`

All notable changes to **`services/attr-waking-heart-rate`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this microservice adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and scoped release Git tags (`attr-waking-heart-rate/v<MAJOR.MINOR.PATCH>` created after merge via `make tag SERVICE=attr-waking-heart-rate` — never in feature PRs).

## [Unreleased]

## [0.1.0] - 2027-01-02

### Added

- Initial Phase 2 (Wave 2C, `P2-15`) implementation of `services/attr-waking-heart-rate` (`github.com/ladrost/princesspink/services/attr-waking-heart-rate`, Eco Modus Tier 2A, `character-sheet` / `snet-character-sheet`) exposing `princesspink.attribute.v1.AttributeCalculatorService.Calculate` over internal Post-Quantum Hybrid mTLS gRPC (`serve`, `healthcheck`, `version`).
- Authoritative `waking_heart_rate_bpm` reporting (`unit = "bpm"`) from `CHARACTER_HEALTH_PROFILE` with deterministic lifecycle trajectory fallback across developmental stages (`NEWBORN`, `INFANT`, `CHILD`, `ADOLESCENT`, `ADULT`, `ELDER`), upstream `attr-biological-age` (`P2-10`) and `attr-heart-health` (`P2-14`) dependency reconciliation, and post-birth deceased capping at `date_of_death`.
- Versioned physiological age-stage reference bands (`waking-hr-lifecycle-bands-v1`: newborn/infant `110–140 bpm`, child `80–110 bpm`, adolescent `65–85 bpm`, adult `heart_health`-calibrated bands `45–59` / `60–74` / `75–90` / elevated `ILL` `>90 bpm`, and elder late-life bands) with `heart_health` band interpretation, concordance grading, and downstream cardiovascular vitality sub-score.
- Gestational hemodynamic resting heart rate elevation (`+10–20 bpm` across Trimesters 1–3 with postpartum and post-loss recovery decay) and role-play conditioning trend analysis (`rp-lifestyle-profile`, sleep recovery, stress load, and active medication cues) respecting `LIVE_PRIMARY` vs. `REPLAY_IMMUTABLE` and §2.8.3 reappearance pregnancy mutability windows.
- Static multi-stage Linux-only container image (`Dockerfile`, `CGO_ENABLED=0`, `gcr.io/distroless/static-debian13:nonroot`) and comprehensive `-race` domain, service, CLI, and gRPC transport test suites covering age-band thresholds, `REALISTIC_FOG` pregnancy elevation formatting, and `heart_health` band interpretation.

### Security

- Anti-spoiler `REALISTIC_FOG` gating conceals unconfirmed pregnancies, subclinical `PRE_IMPLANTATION_LOSS`, subclinical `CONCEIVED` prose, and unconfirmed §2.8.3 reappearance pregnancy windows for non-GM views so unconfirmed gestations emit zero pregnancy-adjusted ranges or obstetric cues while keeping full clinical detail in `CLINICAL_TRANSPARENT` and GM supervisory views.
- Defense-in-depth temporal isolation masks future `date_of_birth`, `date_of_death`, `health.updated_at_sim`, `rp-lifestyle-profile.updated_at_sim`, and `active_pregnancy` timestamps beyond `sim_tick`, enforces mandatory cloud Post-Quantum Hybrid TLS 1.3 / mTLS (`libs/config`, `libs/proto/grpcutil`), strict RFC 9562 UUIDv7 validation, and zero-PII structured logging (`libs/logging`) with low-cardinality Prometheus metrics (`libs/telemetry`).

[Unreleased]: https://github.com/ladrost/princesspink/compare/attr-waking-heart-rate/v0.1.0...HEAD
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/attr-waking-heart-rate/v0.1.0
