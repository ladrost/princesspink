# Changelog — `services/user-admin`

All notable changes to **`services/user-admin`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this microservice adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and scoped release Git tags (`user-admin/v<MAJOR.MINOR.PATCH>` created after merge via `make tag SERVICE=user-admin` — never in feature PRs).

## [Unreleased]

<!-- Move entries into a dated release section when bumping services/user-admin/VERSION. -->

### Changed
- Updated LICENSE

## [0.2.2] - 2026-12-31

### Security

- Upgraded `github.com/jackc/pgx/v5` from `v5.13.0` to `v5.14.1` (and indirect `github.com/jackc/puddle/v2` from `v2.2.3` to `v2.2.4`) to remediate `CVE-2026-160082` flagged by Qodana for Go.

## [0.2.1] - 2026-12-22

### Changed

- new libs versions.

## [0.2.0] - 2026-12-21

### Added

- Wired production Post-Quantum Hybrid mTLS gRPC upstream clients (`internal/service/clients.go`, `internal/config/UpstreamClientsConfig`, `cmd/user-admin`) replacing Phase 1 stubs (`P2-09`):
  - Connected `GroupService` (`SelectGroupCharacter`, `ActivateGroupNpc`, `ArchiveGroup`) to `character-registry.CharacterRegistryService` (`VerifyEraAliveOwnedCharacter`, `VerifyUnownedNpcEligible`, `SealGroupTransfersIrreversible`) with bounded per-RPC deadlines and fail-closed `Aborted`/`Unavailable` mapping (`ErrUpstreamAborted`, `ErrUpstreamUnavailable`).
  - Wired parallel `errgroup`-bounded `UserDataExportCollector` adapters calling `character-registry`, `chat-service`, and `website-service` `CollectUserDataExport` into `GdprService.RequestDataExport` (`princesspink.gdpr.export.v1`), hardening third-party PII and secret filtering (`validateRemoteSectionsZeroSecretsAndThirdPartyPII`) and verifying cross-service `RecordRecipientErasureAck` completion tracking via `USERS_GOVERNANCE` JetStream events.
- Expanded `AuthorizationService` matrix (`domain.AuthActionStatsChangeRequestSubmit`, `domain.AuthActionStatsChangeRequestReview`) enforcing `SCIENTIST`-only change-request submission and `SYSTEM_ADMIN` + fresh `<= 300s` MFA step-up change-request review (`ADR-0015`).
- Added Testcontainers cross-service integration suite (`cmd/user-admin/cross_service_integration_test.go`) exercising `user-admin`, `character-registry`, `chat-service`, and `website-service` over Post-Quantum Hybrid mTLS 1.3 (`postgres:19-alpine` + `nats:2-alpine`).

### Security

- Enforced mandatory cloud (`dev`, `staging`, `prod`) `CHARACTER_REGISTRY_GRPC_TARGET`, `CHAT_SERVICE_GRPC_TARGET`, and `WEBSITE_SERVICE_GRPC_TARGET` presence plus TLS 1.3 mTLS / PQ policy validation in `UpstreamClientsConfig.ValidateForEnvironment`.
- Updated `Dockerfile` `ARG SERVICE_VERSION` to `0.2.0`.

## [0.1.5] - 2026-12-21

### Changed

- new libs versions
- fixed gosec issues

## [0.1.4] - 2026-12-19

### Changed

- bumped `libs/crypto` to [`v0.1.5`](https://github.com/ladrost/princesspink/compare/libs/crypto/v0.1.4...libs/crypto/v0.1.5)
- bumped golang.org/x/crypto to 0.62.0

## [0.1.3] - 2026-12-18

### Changed

- Bumped `libs/crypto` to `0.1.4`.

## [0.1.2] - 2026-12-17

### Changed

- improved test coverage and performance of make test-cover
- Bumped `google.golang.org/grpc` from `v1.85.1` to `v1.86.0` (`#242`).

### Security

- Updated `Dockerfile` runtime base image from deprecated `gcr.io/distroless/static-debian12:nonroot` to `gcr.io/distroless/static-debian13:nonroot` (and builder from `golang:1.27.5-bookworm` to `golang:1.27.5-trixie`) to remediate `DLA-4845-1` (`ca-certificates` compromised CA root removal) and `DLA-4792-1` / `DLA-4854-1` / `DLA-4867-1` (`tzdata`).

## [0.1.1] - 2026-12-13

### Changed

- Bumped `libs/uuid` to `0.1.3`, `libs/crypto` to `0.1.3`, `libs/logging` to `0.1.4`, `libs/telemetry` to `0.1.4`, and `libs/proto` to `0.1.4` in `go.mod`.

## [0.1.0] - 2026-12-12

### Added

- Initial Phase 1 implementation of `services/user-admin` (`github.com/ladrost/princesspink/services/user-admin`, Always-On Tier 0 `snet-user-admin` identity, authentication, 4-role RBAC, Group governance, Eco Modus policy, and EU GDPR coordinator; `P1-10`–`P1-16`, `P1-23`–`P1-24`).
- Embedded forward-only PostgreSQL 19+ SQL migrations (`000001_init_user_admin.sql`) establishing all 23 `user_admin.*` tables (`uuidv7()`, `RETURNING OLD, NEW` zero-PII encrypted audit logs, `FOR UPDATE SKIP LOCKED` encrypted transactional outbox, per-schema DEK keyring, `user_erasure_keys`, append-only `user_consents`, `gdpr_requests`, `gdpr_export_artifacts`, `gdpr_recipient_acknowledgments`, `system_state`, `eco_mode_policies`, and campaign Group tables) with least-privilege `user_admin_migrator` vs. `user_admin_app` roles and seal triggers (`ADR-0001`, `ADR-0017`, `ADR-0024`, `ADR-0025`).
- Quantum-safe domain cryptography engine (`internal/crypto`) on `libs/crypto`: OWASP Argon2id + `ppenc1` AEAD password hasher with concurrency semaphore and dummy-hash equalization, per-user HPKE `ML-KEM-1024+P-384` PII DEKs (`UserErasureKeyManager`), FIPS 204 `ML-DSA-65` (+ transitional `EdDSA`) JWT/JWKS rotation (`JWTManager`), 256-bit `SHA-384` opaque tokens, `HMAC-SHA-384` email blind indexing, and RFC 6238 TOTP / pure-Go WebAuthn / single-use recovery-code MFA engines.
- Complete 7-service `princesspink.useradmin.v1` gRPC runtime over `libs/proto/grpcutil` (`AuthService`, `UserService`, `GdprService`, `RoleGovernanceService`, `EcoPolicyService`, `GroupService`, `AuthorizationService`, and `grpc.health.v1.Health`), transactional outbox relay publishing 37 non-PII subjects onto NATS JetStream stream `USERS_GOVERNANCE`, and consumer-side `CharacterOwnershipVerifier` & `UserDataExportCollector` integration ports.
- European GDPR (Regulation (EU) 2016/679) compliance engine (`ADR-0025`): unbundled Art. 7(1)/(3) consent ledger (`OPTIONAL_*` defaulting `false`), Art. 8 boolean minimum-age attestation, Art. 15/20 `princesspink.gdpr.export.v1` portable JSON exports (`72h` TTL, zero secrets/third-party PII), Art. 16 verified email rectification, Art. 17 grace-period scheduling and atomic crypto-shredding + `email_bidx` release, Art. 18 `SESSION_SCOPE_PRIVACY_ONLY` confinement, Art. 19 downstream recipient acknowledgments, Art. 21 objections, MFA-verified `SYSTEM_ADMIN` DSR oversight (including offline `BANNED`-user DSRs with bounded Art. 17(3)(e) holds), and advisory-locked `gdpr-sweep` retention enforcement.
- CLI subcommands (`serve`, `migrate`, `bootstrap`, `admin-recover-mfa`, `gdpr-sweep`, `healthcheck`, `version`) plus local helper `cmd/localsetup` (`init-jwt-key`, `verify`), hardened multi-stage static Linux `Dockerfile` (`GOOS=linux`, `CGO_ENABLED=0`, non-root `distroless/static`), `compose.yaml` integration, `make setup-local` / `make setup-verify` / `make setup-reset-local` automation, and Testcontainers (`postgres:19-alpine` + NATS JetStream) end-to-end integration tests.

### Security

- Enforced strict public `/auth/sign-up` `RegistrationRole` restriction (`PLAYER` | `SCIENTIST` only, auditing `REGISTRATION_PRIVILEGE_REJECTED`), `SYSTEM_ADMIN` hard single-role exclusivity, sealed first-run setup (`user_admin.system_state` + `BOOTSTRAP_ONBOARDING_ONLY` + `BOOTSTRAP_REPLAY_REJECTED`), peer `GAME_MASTER` promotion, `active_gm_count == 0` initial GM nomination, GM revocation, immediate `user.session.revoked` / `user.banned` revocation, `AuthorizationService` fresh `<= 5 min` MFA step-up checks, zero-PII structural audit sanitization (`SanitizeAuditEntry`), and Post-Quantum Hybrid TLS 1.3 / mTLS fail-fast cloud configuration (`ADR-0010`, `ADR-0012`, `ADR-0015`, `ADR-0016`, `ADR-0024`).

[Unreleased]: https://github.com/ladrost/princesspink/compare/user-admin/v0.2.2...HEAD
[0.2.2]: https://github.com/ladrost/princesspink/compare/user-admin/v0.2.1...user-admin/v0.2.2
[0.2.1]: https://github.com/ladrost/princesspink/releases/tag/user-admin/v0.2.1
[0.2.0]: https://github.com/ladrost/princesspink/compare/user-admin/v0.1.5...user-admin/v0.2.0
[0.1.5]: https://github.com/ladrost/princesspink/releases/tag/user-admin/v0.1.5
[0.1.4]: https://github.com/ladrost/princesspink/releases/tag/user-admin/v0.1.4
[0.1.3]: https://github.com/ladrost/princesspink/releases/tag/user-admin/v0.1.3
[0.1.2]: https://github.com/ladrost/princesspink/compare/user-admin/v0.1.1...user-admin/v0.1.2
[0.1.1]: https://github.com/ladrost/princesspink/compare/user-admin/v0.1.0...user-admin/v0.1.1
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/user-admin/v0.1.0
