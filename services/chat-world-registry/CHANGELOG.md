# Changelog — `services/chat-world-registry`

All notable changes to **`services/chat-world-registry`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this microservice adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and scoped release Git tags (`chat-world-registry/v<MAJOR.MINOR.PATCH>` created after merge via `make tag SERVICE=chat-world-registry` — never in feature PRs).

## [Unreleased]

### Changed
- Updated LICENSE

## [0.1.6] - 2026-12-31

### Security

- Upgraded `github.com/jackc/pgx/v5` from `v5.13.0` to `v5.14.1` (and indirect `github.com/jackc/puddle/v2` from `v2.2.3` to `v2.2.4`) to remediate `CVE-2026-160082` flagged by Qodana for Go.

## [0.1.5] - 2026-12-22

### Fixed
- CHANGELOG.md

## [0.1.4] - 2026-12-22

### Changed

- new libs versions

## [0.1.3] - 2026-12-21

### Changed

- new libs versions

## [0.1.2] - 2026-12-19

### Fixed

- bumped `libs/crypto` to [`v0.1.5`](https://github.com/ladrost/princesspink/compare/libs/crypto/v0.1.4...libs/crypto/v0.1.5)

## [0.1.1] - 2026-12-18

- Bumped libs/crypto to `v0.1.4`

## [0.1.0] - 2026-12-18

### Added

- Initial Phase 2 implementation of `services/chat-world-registry` (`github.com/ladrost/princesspink/services/chat-world-registry`, Eco Modus Tier 3, `chat` / `snet-chat`) exposing `princesspink.chat.v1.ChatWorldRegistryService` over internal Post-Quantum Hybrid mTLS gRPC (`serve`, `migrate`, `bootstrap`, `healthcheck`, `version`).
- Authoritative PostgreSQL 19+ `chat.*` baseline migration (`000001_init_chat.sql`) executed by `chat_migrator`, provisioning `chat.schema_migrations`, `chat.encryption_keys`, `chat.world_servers`, `chat.user_world_preferences`, `chat.channels` (normalized 3-way exclusivity `CHECK` across `GLOBAL`/`GROUP`/`DIRECT`), `chat.messages`, `chat.channel_read_markers`, `chat.user_blocks`, `chat.moderation_logs` (immutable `REVOKE UPDATE, DELETE` + trigger), and `chat.outbox_events` (`payload_enc`).
- Idempotent `chat-world-registry bootstrap` seeding of the 5 starter World Chat Servers (`world-global-1` .. `world-rp-3`) and matching `GLOBAL` `chat.channels` rows (`ON CONFLICT DO NOTHING`).
- Real-time occupancy tracking (`GetWorldServerOccupancy`, `UpdateWorldServerOccupancy`), low-cardinality `PopulationBand` calculation (`LOW` | `MEDIUM` | `HIGH` | `FULL`), preference-aware load-balanced `RecommendWorldServer` selection (excluding `MAINTENANCE`, `DRAINING`, and `FULL` realms), `ListWorldServers` / `GetWorldServer`, and `CHAT_WORLD` transactional outbox relay emitting `chat.world_server.status_changed`.
- Static multi-stage Linux-only container build (`Dockerfile`, `CGO_ENABLED=0`, `distroless/static-debian13:nonroot`) and comprehensive `-race` unit & Testcontainers PostgreSQL 19+ / NATS JetStream integration test suites.

### Security

- Strict non-overlapping least-privilege PostgreSQL grants and Row-Level Security policies separating `chat_world_registry_app` (`world_servers`, `GLOBAL` `channels`, `chat-world-registry` `outbox_events`, read-only `encryption_keys`) from `chat_service_app`, preventing `chat_world_registry_app` from reading or writing `chat.messages`, `chat.user_blocks`, `chat.moderation_logs`, or `chat.user_world_preferences`.
- Isolated `CHAT_KEK_FILE` + `chat.encryption_keys` HPKE `ML-KEM-1024+P-384` DEK wrapping and `ppenc1` AEAD encryption for `chat.outbox_events.payload_enc` (`ADR-0024`), plus synchronous `user-admin.AuthorizationService` MFA-verified `SYSTEM_ADMIN` checks on `SetWorldServerStatus` (`ONLINE`, `DRAINING`, `MAINTENANCE`) and RBAC validation on actor-scoped directory queries.



[Unreleased]: https://github.com/ladrost/princesspink/compare/chat-world-registry/v0.1.6...HEAD
[0.1.6]: https://github.com/ladrost/princesspink/compare/chat-world-registry/v0.1.5...chat-world-registry/v0.1.6
[0.1.5]: https://github.com/ladrost/princesspink/releases/tag/chat-world-registry/v0.1.5
[0.1.4]: https://github.com/ladrost/princesspink/releases/tag/chat-world-registry/v0.1.4
[0.1.3]: https://github.com/ladrost/princesspink/releases/tag/chat-world-registry/v0.1.3
[0.1.2]: https://github.com/ladrost/princesspink/releases/tag/chat-world-registry/v0.1.2
[0.1.1]: https://github.com/ladrost/princesspink/releases/tag/chat-world-registry/v0.1.1
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/chat-world-registry/v0.1.0
