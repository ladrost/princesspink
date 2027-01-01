# Changelog — `services/attr-biological-age`

All notable changes to **`services/attr-biological-age`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this microservice adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and scoped release Git tags (`attr-biological-age/v<MAJOR.MINOR.PATCH>` created after merge via `make tag SERVICE=attr-biological-age` — never in feature PRs).

## [Unreleased]

### Changed
- Updated LICENSE

## [0.1.1] - 2026-12-31

### Security

- Upgraded indirect dependency `github.com/jackc/pgx/v5` from `v5.13.0` to `v5.14.1` to remediate `CVE-2026-160082` flagged by Qodana for Go.

## [0.1.0] - 2026-12-24

### Added

- Initial Phase 2 (Wave 2C, `P2-10`) implementation of `services/attr-biological-age` (`github.com/ladrost/princesspink/services/attr-biological-age`, Eco Modus Tier 2A, `character-sheet` / `snet-character-sheet`) exposing `princesspink.attribute.v1.AttributeCalculatorService.Calculate` over internal Post-Quantum Hybrid mTLS gRPC (`serve`, `healthcheck`, `version`).
- Deterministic Gregorian chronological age engine (`years`, `months`, `days`, `total_days`, `age_years_decimal`) with leap-year handling (`Feb 29` births completing their 18th year on `Mar 1` in non-leap years), canonical 7-stage `DevelopmentalStage` classification (`PRENATAL` | `NEWBORN` | `INFANT` | `CHILD` | `ADOLESCENT` | `ADULT` | `ELDER`), and strict adult simulation-eligibility calculation (`>= 18` simulated years and alive at `sim_tick`).
- Complete lifecycle handling for `CONCEIVED` / `GESTATING` pre-birth characters (`date_of_birth == nil`), natural prenatal losses (`date_of_birth == nil && date_of_death != nil`), living characters, and post-birth `DECEASED` characters capping chronological age cleanly at `date_of_death - date_of_birth`.
- Static multi-stage Linux-only container image (`Dockerfile`, `CGO_ENABLED=0`, `gcr.io/distroless/static-debian13:nonroot`) and comprehensive table-driven `-race` unit, boundary, and gRPC transport tests.

### Security

- Defense-in-depth future-date masking preventing scheduled `date_of_death > sim_date`, future `date_of_birth > sim_date`, or future `conceived_at_sim > sim_time` values from leaking into scalar values, summaries, or `structured_payload`, paired with `REALISTIC_FOG` filtering for subclinical `CONCEIVED` gestational precision.
- Stateless zero-DB architecture enforcing mandatory cloud Post-Quantum Hybrid TLS 1.3 / mTLS (`libs/config`, `libs/proto/grpcutil`), strict RFC 9562 non-nil UUIDv7 and calendar-date validation, and zero-PII structured logging (`libs/logging`) with low-cardinality Prometheus metrics (`libs/telemetry`).

[Unreleased]: https://github.com/ladrost/princesspink/compare/attr-biological-age/v0.1.1...HEAD
[0.1.1]: https://github.com/ladrost/princesspink/compare/attr-biological-age/v0.1.0...attr-biological-age/v0.1.1
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/attr-biological-age/v0.1.0
