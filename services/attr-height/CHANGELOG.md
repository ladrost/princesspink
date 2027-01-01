# Changelog — `services/attr-height`

All notable changes to **`services/attr-height`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this microservice adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and scoped release Git tags (`attr-height/v<MAJOR.MINOR.PATCH>` created after merge via `make tag SERVICE=attr-height` — never in feature PRs).

## [Unreleased]

### Changed
- Updated LICENSE

## [0.1.1] - 2026-12-31

### Security

- Upgraded indirect dependency `github.com/jackc/pgx/v5` from `v5.13.0` to `v5.14.1` to remediate `CVE-2026-160082` flagged by Qodana for Go.

## [0.1.0] - 2026-12-27

### Added

- Initial Phase 2 (Wave 2C, `P2-12`) implementation of `services/attr-height` (`github.com/ladrost/princesspink/services/attr-height`, Eco Modus Tier 2A, `character-sheet` / `snet-character-sheet`) exposing `princesspink.attribute.v1.AttributeCalculatorService.Calculate` over internal Post-Quantum Hybrid mTLS gRPC (`serve`, `healthcheck`, `version`).
- Sex-specific Cole Box-Cox LMS stature reference curves (`who-cdc-blsa-lms-v1`, calibrated to WHO 2006/2007, CDC/NHANES adult plateau, and BLSA late-life decline) interpolated via Fritsch-Carlson monotone piecewise cubic Hermite (PCHIP) splines with exact analytic growth velocity (`cm/yr`), early-childhood polygenic canalization (`0–5` years), age- and sex-matched Z-scores, clinical percentiles (`0.1`–`99.9`), `P5–P95` reference bounds, and five stature bands (`VERY_SHORT`..`VERY_TALL`).
- Full lifecycle and growth-phase coverage across pre-birth N/A (`UNCONCEIVED`, `CONCEIVED`, `GESTATING`, and prenatal loss returning `applicable = false`, `value = "N/A"`, empty `unit`), rapid infancy growth, steady childhood growth, sex-dimorphic adolescent pubertal growth spurts (earlier female PHV vs. later/faster male PHV), late-adolescent epiphyseal taper, flat adult plateau (`20–40` years, `0.00 cm/yr`), gradual late-life decline (`> 40` years through `ELDER`), and post-birth deceased capping at `date_of_death`.
- Upstream `attr-biological-age` (`P2-10`) `DependencyAttributeValue` consumption with strict calendar and lifecycle consistency verification alongside standalone identity-date fallback.
- Static multi-stage Linux-only container image (`Dockerfile`, `CGO_ENABLED=0`, `gcr.io/distroless/static-debian13:nonroot`) and comprehensive `-race` unit, service, and gRPC transport test suites.

### Security

- Anti-spoiler `REALISTIC_FOG` gating conceals raw `height_polygenic_score`, trajectory deltas, and future `projected_adult_height_cm` while evaluating canonical-ledger velocity strictly from observable stature so hidden genetic scores produce indistinguishable player-visible outputs.
- Defense-in-depth temporal isolation masks future `date_of_birth`, future `date_of_death`, and future `anthropometrics.updated_at_sim` beyond `sim_tick`, enforcing mandatory cloud Post-Quantum Hybrid TLS 1.3 / mTLS (`libs/config`, `libs/proto/grpcutil`), strict RFC 9562 UUIDv7 validation, and zero-PII structured logging (`libs/logging`) with low-cardinality Prometheus metrics (`libs/telemetry`).

[Unreleased]: https://github.com/ladrost/princesspink/compare/attr-height/v0.1.1...HEAD
[0.1.1]: https://github.com/ladrost/princesspink/compare/attr-height/v0.1.0...attr-height/v0.1.1
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/attr-height/v0.1.0
