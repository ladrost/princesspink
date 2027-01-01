# Changelog — `services/attr-blood-type`

All notable changes to **`services/attr-blood-type`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this microservice adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and scoped release Git tags (`attr-blood-type/v<MAJOR.MINOR.PATCH>` created after merge via `make tag SERVICE=attr-blood-type` — never in feature PRs).

## [Unreleased]

### Changed
- Updated LICENSE

## [0.1.1] - 2026-12-31

### Security

- Upgraded indirect dependency `github.com/jackc/pgx/v5` from `v5.13.0` to `v5.14.1` to remediate `CVE-2026-160082` flagged by Qodana for Go.

## [0.1.0] - 2026-12-24

### Added

- Initial Phase 2 (Wave 2C, `P2-11`) implementation of `services/attr-blood-type` (`github.com/ladrost/princesspink/services/attr-blood-type`, Eco Modus Tier 2A, `character-sheet` / `snet-character-sheet`) exposing `princesspink.attribute.v1.AttributeCalculatorService.Calculate` over internal Post-Quantum Hybrid mTLS gRPC (`serve`, `healthcheck`, `version`).
- Immutable Mendelian ABO + RhD phenotype engine covering all eight human blood groups (`A+`, `A-`, `B+`, `B-`, `AB+`, `AB-`, `O+`, `O-`), surface antigens, plasma antibodies, non-`O` vascular predisposition flag, and symmetric RBC donor/recipient compatibility lists.
- Discovery-mode-gated diploid allele genotype digest (`I^A`/`I^B`/`i` on chromosome `9q34`, `D`/`d` on chromosome `1p36`) with fail-fast Mendelian consistency verification against `blood_type`, revealed strictly under `CLINICAL_TRANSPARENT` or GM supervisory views and suppressed under `REALISTIC_FOG`.
- `REALISTIC_FOG`-safe maternal `rh_sensitized` status reporting for born `Rh-` females (requiring observable clinical antenatal screening or high-risk obstetric confirmation prior to disclosure), complete male suppression of maternal-only sensitization fields, and structured `MATERNAL` / `PATERNAL` compatibility indicators.
- Static multi-stage Linux-only container image (`Dockerfile`, `CGO_ENABLED=0`, `gcr.io/distroless/static-debian13:nonroot`) and comprehensive `-race` unit, anti-spoiler, and gRPC transport test suites.

### Security

- Anti-spoiler `REALISTIC_FOG` gating guarantees unconfirmed sensitized and unsensitized `Rh-` female states produce indistinguishable player-visible outputs prior to clinical confirmation, masks subclinical `CONCEIVED` prenatal blood typing, and ignores future pregnancy records beyond `sim_tick`.
- Stateless zero-DB architecture enforcing mandatory cloud Post-Quantum Hybrid TLS 1.3 / mTLS (`libs/config`, `libs/proto/grpcutil`), strict RFC 9562 non-nil UUIDv7 and Mendelian validation, and zero-PII structured logging (`libs/logging`) with low-cardinality Prometheus metrics (`libs/telemetry`).

[Unreleased]: https://github.com/ladrost/princesspink/compare/attr-blood-type/v0.1.1...HEAD
[0.1.1]: https://github.com/ladrost/princesspink/compare/attr-blood-type/v0.1.0...attr-blood-type/v0.1.1
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/attr-blood-type/v0.1.0
