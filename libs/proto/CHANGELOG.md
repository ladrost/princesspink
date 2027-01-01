# Changelog — `libs/proto`

All notable changes to **`libs/proto`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this shared library adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and immutable annotated Go submodule tags (`libs/proto/v<MAJOR.MINOR.PATCH>` created after merge via `make tag MODULE=libs/proto` — never deleted or force-moved once published to `sum.golang.org`).

## [Unreleased]

<!-- Move entries into a dated release section when bumping libs/proto/VERSION. -->

### Changed
- Updated LICENSE

## [0.2.7] - 2026-12-31

### Security

- Upgraded indirect dependency `github.com/jackc/pgx/v5` from `v5.13.0` to `v5.14.1` to remediate `CVE-2026-160082` flagged by Qodana for Go.

## [0.2.6] - 2026-12-22

### Added

- Added `grpcutil.TLSConfigFromFileOptions`, `grpcutil.TLSConfigFromServerAndEncryption`, and `grpcutil.DialClient` (with runnable `ExampleTLSConfigFromFileOptions` / `ExampleDialClient` and unit/loopback mTLS tests) so microservices adopting `libs/config`'s shared `GRPCClientTLSConfig` can assemble outbound PQ Hybrid mTLS credentials and dial internal gRPC targets without duplicating per-service `BuildClientTLSConfig` / `DialGRPCClient` plumbing (`ADR-0005`, `ADR-0012`, `ADR-0024`).

### Fixed

- Preserved `RequirePQ` and `AllowPureMLKEM1024` across `grpcutil.TLSConfigFromServerConfig` and `TLSConfig.toFileOptions` so explicit server-level `TLS_PQ_REQUIRED` and `TLS_ALLOW_PURE_MLKEM1024` settings propagate uniformly into `libs/config` TLS builders (`ADR-0024`).

## [0.2.5] - 2026-12-21

- Hardened `TestDefaultDeadlineEnforcement` in `libs/proto/grpcutil/grpcutil_test.go`

## [0.2.4] - 2026-12-21

- Fixed missing CHANGELOG.md 

## [0.2.3] - 2026-12-21

### Changes

- New config version 0.1.3
- Added gosec to README.md

## [0.2.2] - 2026-12-17

### Fix

- Fixed go.sum

## [0.2.1] - 2026-12-17

### Changed

- Bumped `google.golang.org/grpc` from `v1.85.1` to `v1.86.0` (`#242`).

## [0.2.0] - 2026-12-17

### Added

- **Phase 2 Contract-First Freeze (`P2-01`, `#165`):** Promoted all Phase 2 wire and NATS JetStream event schemas into `libs/proto` with `buf` (`STANDARD` + `COMMENTS`) validation, `FILE` backward-compatibility checks, and committed Go stubs under `gen/go/`:
  - **`princesspink.useradmin.v1`:** Added `AUTHORIZATION_ACTION_STATS_CHANGE_REQUEST_SUBMIT` (`SCIENTIST`) and `AUTHORIZATION_ACTION_STATS_CHANGE_REQUEST_REVIEW` (MFA-verified `SYSTEM_ADMIN`) ahead of Phase 4 (`ADR-0015`, `docs/BIOLOGY_SCIENTIST_GUIDE.md`).
  - **`princesspink.website.v1`:** Defined `WebsiteService` (strict 3-page `PublicSystemPageType` for `/`, `/imprint`, `/privacy` with strong `ETag` and `content_sha384`, authenticated `/pages/:slug` RBAC serving, `/portal/*` snapshot buffering, `SYSTEM_ADMIN` draft/preview/publish/rollback/unpublish lifecycle, and GDPR `CollectUserDataExport`) plus `WEBSITE_EVENTS` payloads (`website.page.published`, `website.page.rolled_back`, `website.service_results.refreshed`).
  - **`princesspink.chat.v1`:** Defined `ChatWorldRegistryService` (`ListWorldServers`, `GetWorldServer`, `RecommendWorldServer`, `GetWorldServerOccupancy`, `UpdateWorldServerOccupancy`, `SetWorldServerStatus`), `ChatService` (`SendMessage`, live `SwitchWorldServer`, `GetActiveWorldServer`, `FetchChannelHistory`, `ListUserChannels`, `MarkChannelRead`, global `BlockUser`/`UnblockUser`/`ListBlockedUsers`/`CheckUsersBlocked`, `ModerateMessage`, and GDPR `CollectUserDataExport`), plus strictly non-PII `CHAT_WORLD`/`CHAT_GROUP`/`CHAT_DM` NATS payloads (`chat.message.created`, `chat.world.switched`, `chat.world_server.status_changed`, `chat.user.blocked`, `chat.message.moderated`, `chat.user.erasure_redacted`).
  - **`princesspink.character.v1`:** Defined `CharacterRegistryService` (as-of `GetCharacterStateAtSimTick`, `ValidateSimulationPairAndTimelines` enforcing strictly two scalar UUID fields `male_character_id` & `female_character_id`, 6-gate `ValidateFemaleBiologicalWindow`, authoritative lazy `EvaluateDesireState` with `GROUP_DESIRE_CHECKPOINT` & `ADR-0021` `comfort_factor`/`partner_breast_affinity`, era-liveness & NPC eligibility checks, audited `LIVE_PRIMARY` weight/health/medication RPCs, `ClaimUnownedNpc`, `ResolveOwnershipAgreement`, `SealGroupTransfersIrreversible`, and `CollectUserDataExport`), `LineageService` (enforcing compile-time `oneof node { OwnedLineageNode owned = 1; RedactedLineageNode redacted = 2; }` where `RedactedLineageNode` carries strictly `(uuid, name, date_of_birth)` only), `CharacterTransferService` (`GIFT`/`REQUEST`, dual acceptance, lazy 7d expiry, 3x initiator-only prolongation, Group-scoped GM reversal), `SheetAggregatorService`, `PortraitRendererService` (structurally zero breast-attribute fields), and strictly non-PII `SIMULATION_LIFECYCLE` (`character.*`, `character.transfer.*`) events.
  - **`princesspink.attribute.v1` & `princesspink.gamification.v1`:** Defined universal `AttributeCalculatorService.Calculate` (typed `CharacterStateSnapshot`, `DiscoveryMode`, `PortraitTraitVector` isolating `attr-portrait-traits` from `attr-breast-size`, `DesirePointsSnapshot`, `BreastProfileSnapshot`, `AdndReproductionScore`) and read-only `GamificationReaderService` (`GetCharacterChronicleSummary`, `GetDynastyAlmanac` preserving 3-field cross-owner redaction).
- Added comprehensive Phase 2 `grpcutil` loopback server/client and `protoreflect` structural invariant & non-PII event tests (`grpcutil/phase2_contracts_test.go`).
## [0.1.4] - 2026-12-13

### Changed

- bumped google.golang.org/grpc to v1.85.1

## [0.1.3] - 2026-12-12

### Changed

- Added standardized README.md and CHANGELOG.md

## [0.1.2] - 2026-12-12

### Changed

- Updated internal `libs/logging` and `libs/telemetry` dependencies to `v0.1.2` and OpenTelemetry dependencies to `v1.48.0` / `v0.73.0`.

## [0.1.1] - 2026-12-11

### Changed

- Hardened `grpcutil/client.go`, `grpcutil/server.go`, `grpcutil/tls.go`, and `grpcutil_test.go` for JetBrains Qodana Go static-analysis compliance (`#153`) and updated internal `libs/*` pins to `v0.1.1`.

## [0.1.0] - 2026-12-09

### Added

- Initial Phase 1 release of `github.com/ladrost/princesspink/libs/proto` (`libs/proto/v0.1.0`; `P1-06`/`#107`, `P1-21`/`#132`, `P1-22`/`#144`, `P1-25`, `ADR-0005`).
- Promoted `buf`-governed Protobuf schemas (`princesspink.common.v1` and `princesspink.useradmin.v1` including `AuthService`, `UserService`, `GdprService`, `RoleGovernanceService`, `EcoPolicyService`, `GroupService`, `AuthorizationService`, and strictly non-PII `USERS_GOVERNANCE` events) with committed Go stubs under `gen/go/`.
- Shared `grpcutil` server/client factories enforcing cloud Post-Quantum Hybrid mTLS (`TLS 1.3`, rejecting `insecure.NewCredentials()` and classical-only curve overrides), `otelgrpc` / `grpclog` interceptors, correlation/version metadata propagation, panic recovery, default client call deadlines, `grpc.health.v1.Health` drain hooks, `local`/`dev`-only reflection, and compulsory `ADR-0014` docs with runnable `Example*` tests.

[Unreleased]: https://github.com/ladrost/princesspink/compare/libs/proto/v0.2.7...HEAD
[0.2.7]: https://github.com/ladrost/princesspink/compare/libs/proto/v0.2.6...libs/proto/v0.2.7
[0.2.6]: https://github.com/ladrost/princesspink/compare/libs/proto/v0.2.5...libs/proto/v0.2.6
[0.2.5]: https://github.com/ladrost/princesspink/compare/libs/proto/v0.2.4...libs/proto/v0.2.5
[0.2.4]: https://github.com/ladrost/princesspink/compare/libs/proto/v0.2.3...libs/proto/v0.2.4
[0.2.3]: https://github.com/ladrost/princesspink/compare/libs/proto/v0.2.2...libs/proto/v0.2.3
[0.2.2]: https://github.com/ladrost/princesspink/compare/libs/proto/v0.2.1...libs/proto/v0.2.2
[0.2.1]: https://github.com/ladrost/princesspink/compare/libs/proto/v0.2.0...libs/proto/v0.2.1
[0.2.0]: https://github.com/ladrost/princesspink/compare/libs/proto/v0.1.4...libs/proto/v0.2.0
[0.1.4]: https://github.com/ladrost/princesspink/compare/libs/proto/v0.1.3...libs/proto/v0.1.4
[0.1.3]: https://github.com/ladrost/princesspink/compare/libs/proto/v0.1.2...libs/proto/v0.1.3
[0.1.2]: https://github.com/ladrost/princesspink/compare/libs/proto/v0.1.1...libs/proto/v0.1.2
[0.1.1]: https://github.com/ladrost/princesspink/compare/libs/proto/v0.1.0...libs/proto/v0.1.1
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/libs/proto/v0.1.0
