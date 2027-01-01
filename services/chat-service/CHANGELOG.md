# Changelog — `services/chat-service`

All notable changes to **`services/chat-service`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this microservice adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and scoped release Git tags (`chat-service/v<MAJOR.MINOR.PATCH>` created after merge via `make tag SERVICE=chat-service` — never in feature PRs).

## [Unreleased]

### Changed
- Updated LICENSE

## [0.1.6] - 2026-12-31

### Security

- Upgraded `github.com/jackc/pgx/v5` from `v5.13.0` to `v5.14.1` (and indirect `github.com/jackc/puddle/v2` from `v2.2.3` to `v2.2.4`) to remediate `CVE-2026-160082` flagged by Qodana for Go.

## [0.1.5] - 2026-12-22

### Changed
- new libs versions

## [0.1.4] - 2026-12-21

### Changed
- new libs/proto version

## [0.1.3] - 2026-12-21

### Fixed 
- Added missing dates to CHANGELOG.md

## [0.1.2] - 2026-12-21

### Fixed 
- Qoadana issue
- new libs versions

## [0.1.1] - 2026-12-19

### Fixed

- bumped `libs/crypto` to [`v0.1.5`](https://github.com/ladrost/princesspink/compare/libs/crypto/v0.1.4...libs/crypto/v0.1.5)

## [0.1.0] - 2026-12-18

### Added

- Initial Phase 2 implementation of `services/chat-service` (`github.com/ladrost/princesspink/services/chat-service`, Eco Modus Tier 3, `chat` / `snet-chat`) exposing `princesspink.chat.v1.ChatService` (12 RPCs) over internal Post-Quantum Hybrid mTLS gRPC (`serve`, `migrate`, `healthcheck`, `version`).
- Per-channel HKDF-SHA-384 AEAD persistence (`libs/crypto.ScopedColumnAAD`) sealing `chat.messages.body_enc`, `chat.messages.tabletop_card_enc`, `chat.channels.custom_name_enc`, and `chat.moderation_logs.reason_enc` with row/column/channel/sender AAD binding, canonical `dm_user_low_id < dm_user_high_id` DM ordering, `client_msg_id` idempotency, and `uuidv7()` keyset pagination (`limit <= 50`).
- Synchronous `user-admin.AuthorizationService` checks across all user actions and DM recipients (`PLAYER` and `GAME_MASTER` allowed; `SCIENTIST`, `SYSTEM_ADMIN`, `RESTRICTED`, `ERASURE_PENDING`, `BANNED` strictly denied), `GROUP_MEMBERSHIP` isolation via `user-admin`, bidirectional `chat.user_blocks` DM enforcement, zero-violence/zero-nudity content safety filtering, per-user rate limiting, and zero-disconnect `SwitchWorldServer` with anti-hopping cooldowns (`chat.user_world_preferences`).
- Transactional encrypted outbox relay publishing non-PII `EventEnvelope` payloads onto `CHAT_WORLD`, `CHAT_GROUP`, and `CHAT_DM` NATS JetStream streams.
- EU GDPR Art. 15/20 `CollectUserDataExport` collector (strictly excluding other users' private messages) and durable JetStream pull consumer (`DeliverAll`, `AckExplicit`) on `user.gdpr.erasure.completed` redacting sent `messages.body_enc` (`[erased]`), sanitizing moderation identities, deleting preferences/blocks/read markers, and calling `user-admin.GdprService.RecordRecipientErasureAck` (`ADR-0025`).
- Static multi-stage Linux-only container build (`Dockerfile`, `CGO_ENABLED=0`, `distroless/static-debian13:nonroot`) and `-race` unit & Testcontainers PostgreSQL 19+ / NATS JetStream integration test suites.

### Security

- Isolated `CHAT_KEK_FILE` + `chat.encryption_keys` HPKE `ML-KEM-1024+P-384` DEK wrapping (`ADR-0024`), least-privilege `chat_service_app` table/RLS isolation, Group-GM moderation authorization (`AUTHORIZATION_ACTION_CHAT_MODERATE_GROUP`), and PII-scrubbed append-only `chat.moderation_logs` entries.

[Unreleased]: https://github.com/ladrost/princesspink/compare/chat-service/v0.1.6...HEAD
[0.1.6]: https://github.com/ladrost/princesspink/compare/chat-service/v0.1.5...chat-service/v0.1.6
[0.1.5]: https://github.com/ladrost/princesspink/releases/tag/chat-service/v0.1.5
[0.1.4]: https://github.com/ladrost/princesspink/compare/chat-service/v0.1.3...chat-service/v0.1.4
[0.1.3]: https://github.com/ladrost/princesspink/compare/chat-service/v0.1.2...chat-service/v0.1.3
[0.1.2]: https://github.com/ladrost/princesspink/compare/chat-service/v0.1.1...chat-service/v0.1.2
[0.1.1]: https://github.com/ladrost/princesspink/compare/chat-service/v0.1.0...chat-service/v0.1.1
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/chat-service/v0.1.0
