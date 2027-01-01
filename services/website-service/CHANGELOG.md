# Changelog — `services/website-service`

All notable changes to `services/website-service` will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this service adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

---
## [Unreleased]

### Changed
- Updated LICENSE

## [0.1.8] - 2026-12-31

### Security

- Upgraded `github.com/jackc/pgx/v5` from `v5.13.0` to `v5.14.1` (and indirect `github.com/jackc/puddle/v2` from `v2.2.3` to `v2.2.4`) to remediate `CVE-2026-160082` flagged by Qodana for Go.

## [0.1.7] - 2026-12-26

### Changed

- Bumped goldmark version to 1.8.8

## [0.1.6] - 2026-12-22

### Changed

- new libs versions

## [0.1.5] - 2026-12-21

### Changed

- new libs versions

## [0.1.4] - 2026-12-19

### Changed

- Bumped `libs/crypto` to `0.1.4`.
- Bumped github.com/yuin/goldmark to 1.8.7

## [0.1.3] - 2026-12-18

### Changed

- Bumped `libs/crypto` to `0.1.4`.

## [0.1.2] - 2026-12-17

### Changed

- improved test coverage and performance of make test-cover

## [0.1.1] - 2026-12-17

### Fixed

- Fixed release-service.yml to certify services/website-service version 0.1.1.

## [0.1.0] - 2026-12-17

### Added

- Initial `services/website-service` Always-On Tier 0 pure-Go microservice (`cmd/website-service` with `serve`, `migrate`, `bootstrap`, `healthcheck`, and `version` subcommands) implementing `princesspink.website.v1.WebsiteService`.
- Embedded PostgreSQL 19+ `website.*` schema migrations (`000001_init_website.sql`) covering `website.encryption_keys`, `website.pages`, `website.page_allowed_roles`, `website.page_revisions`, `website.page_publications`, `website.service_result_snapshots`, `website.snapshot_required_roles`, and `website.outbox_events` with `GENERATED ALWAYS` access-scope locks, non-empty `showcase_config` prevention on `PUBLIC` pages, immutable `PUBLISHED` revisions, and system-page deletion/unpublish triggers.
- Idempotent `website-service bootstrap` seeding for Landing Page (`/`), Imprint (`/imprint`), Privacy Policy (`/privacy` with deterministic `content_sha384`), and initial authenticated `/pages/methodology` overview.
- Pure-Go `goldmark` + strict `bluemonday` allow-list Markdown compilation and sanitization with zero-violence/zero-nudity and zero-arbitrary-image-upload enforcement.
- Synchronous `user-admin.AuthorizationService` RBAC + MFA enforcement, `/portal/*` encrypted snapshot buffering with bounded `errgroup` refresh and graceful stale fallback, `WEBSITE_EVENTS` transactional outbox relay, GDPR Art. 15/20 export collector, and `USERS_GOVERNANCE` Art. 17/19 erasure consumer.
- Static multi-stage Linux container build (`Dockerfile`, `CGO_ENABLED=0`, `distroless/static-debian13:nonroot`).

[Unreleased]: https://github.com/ladrost/princesspink/compare/website-service/v0.1.8...HEAD
[0.1.8]: https://github.com/ladrost/princesspink/compare/website-service/v0.1.7...website-service/v0.1.8
[0.1.7]: https://github.com/ladrost/princesspink/releases/tag/website-service/v0.1.7
[0.1.6]: https://github.com/ladrost/princesspink/releases/tag/website-service/v0.1.6
[0.1.5]: https://github.com/ladrost/princesspink/compare/website-service/v0.1.4...website-service/v0.1.5
[0.1.4]: https://github.com/ladrost/princesspink/compare/website-service/v0.1.3...website-service/v0.1.4
[0.1.3]: https://github.com/ladrost/princesspink/compare/website-service/v0.1.2...website-service/v0.1.3
[0.1.2]: https://github.com/ladrost/princesspink/compare/website-service/v0.1.1...website-service/v0.1.2
[0.1.1]: https://github.com/ladrost/princesspink/compare/website-service/v0.1.0...website-service/v0.1.1
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/website-service/v0.1.0
