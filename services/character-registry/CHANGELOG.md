# Changelog — `services/character-registry`

All notable changes to **`services/character-registry`** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this microservice adheres independently to [Semantic Versioning](https://semver.org/spec/v2.0.0.html) via [`VERSION`](VERSION) and scoped release Git tags (`character-registry/v<MAJOR.MINOR.PATCH>` created after merge via `make tag SERVICE=character-registry` — never in feature PRs).

## [Unreleased]

### Changed
- Updated LICENSE

## [0.1.4] - 2026-12-31

### Security

- Upgraded `github.com/jackc/pgx/v5` from `v5.13.0` to `v5.14.1` (and indirect `github.com/jackc/puddle/v2` from `v2.2.3` to `v2.2.4`) to remediate `CVE-2026-160082` flagged by Qodana for Go.

## [0.1.3] - 2026-12-22

### Changed
- new libs versions

## [0.1.2] - 2026-12-21

### Fixed
- Fixed a nil-UUID serialization mismatch

## [0.1.1] - 2026-12-21

### Chaged
- new libs/proto version

## [0.1.0] - 2026-12-21

### Added

- **`LineageService` (`Concept.md` §2.12):** PostgreSQL 19+ `WITH RECURSIVE ... CYCLE` bounded pedigree DAG traversal (`max_depth = 10`, `max_nodes = 250`, deduplicated `nodes[]` + `edges[]`, non-owned co-parent lateral branch isolation, `REALISTIC_FOG` subclinical conception concealment, and `oneof` server-side `RedactedLineageNode(uuid, name, date_of_birth)` projection).
- **`CharacterTransferService` (`Concept.md` §2.11):** Async `GIFT`/`REQUEST` offers (`UNIQUE (character_id) WHERE status = 'PENDING'`), synchronous `chat.user_blocks` checks on `REQUEST`, strict `ACTIVE` `PLAYER`/`GAME_MASTER` eligibility, dual explicit acceptance `CHECK` with Group seat synchronization, lazy `7d` UTC expiration + periodic while-awake sweeper, up to `3×` `+7d` initiator-only prolongations, active-Group LIFO GM reversal with zero biological rollback, immediate `OUTSIDE_GROUP` irreversibility, `SealGroupTransfersIrreversible` RPC, and durable NATS `USERS_GOVERNANCE` reconciliation (`group.archived`, `user.banned`, `user.gdpr.processing_restricted`).
(`github.com/ladrost/princesspink/services/character-registry`, Eco Modus Tier 2B, `character-sheet` / `snet-character-sheet`) providing `serve`, `migrate`, `healthcheck`, and `version` CLI subcommands over internal Post-Quantum Hybrid mTLS gRPC (`libs/proto v0.2.2`).
- Complete 30-table (`Levels 0–4`), strictly acyclic encrypted PostgreSQL 19+ schema migration (`character-registry migrate`, `character_registry.*`) per `docs/domain/data-models.md` §4.5 & §5.4: `schema_migrations`, `encryption_keys`, `characters`, `medical_drug_catalog`, `outbox_events`, `character_parents` (DAG cycle + chronological + gender-role triggers), `character_genomes`, `character_generation_records`, `character_health_profiles`, `character_intercourse_profiles`, `character_female_reproductive_profiles`, `character_male_reproductive_profiles`, `character_breast_profiles` (bidirectional `PRE_PUBERTAL` CHECKs + 4 immutable genetic loci seal), `character_egg_reserves` (`artifact_dek_wrapped`), `character_medical_drugs` (gender-eligibility trigger), `menstruation_cycles`, `group_character_participations` (single active `LIVE_PRIMARY` partial unique index), `group_desire_checkpoints`, `ownership_agreements`, `npc_ownership_claims`, `character_transfers` (dual-acceptance & irreversibility CHECKs + archive seal trigger), `weight_adjustments`, `health_adjustments`, `partner_bonds`, `lifecycle_events`, `roleplay_events`, `simulation_runs` (2-scalar-UUID CHECK), `ejaculation_records` (`artifact_dek_wrapped`), `pregnancies` (`btree_gist` twin exclusion `COALESCE(gestation_cohort_id, id) WITH <>`), and `character_attribute_history` (`REVOKE UPDATE, DELETE` + immutability triggers).
- Pure-Go (`modernc.org/sqlite`, `CGO_ENABLED=0`) `ML-DSA-65` + `SHA-384` verifier and `?mode=ro&immutable=1` loader for `desire_reference_curves.sqlite` and `mammary_reference_curves.sqlite`.
- Temporal attribute ledger (`AppendAttributeHistory`) and deterministic point-in-time `GetCharacterStateAtSimTick` enforcing `REPLAY_IMMUTABLE` write guards, zero future-tick leakage across pre-birth/living/deceased states, `Concept.md` §2.8.3 reappearance-pregnancy `pregnancy_id` precedence inside `[started_at_sim, recovery_end_sim)`, post-`recovery_end_sim` baseline convergence, monotonic `rh_sensitized` carry-over, logical menstrual-cycle supersession, and `REALISTIC_FOG` clinical filtering.
- Encrypted transactional outbox relay publishing `SIMULATION_LIFECYCLE` `EventEnvelope` payloads onto NATS JetStream (`character.history.appended`) with `Nats-Msg-Id` deduplication and W3C Trace Context headers.
- Comprehensive `-race` unit and Testcontainers PostgreSQL 19+ / NATS JetStream integration test suites.

### Security

- Dual isolated `libs/config` Root KEKs (`CHARACTER_REGISTRY_KEK_FILE` for `character_registry.encryption_keys` DEKs and `SQLITE_GAMETES_KEK_FILE` for `hpke.MLKEM1024P384()`-wrapped per-artifact SQLite DEKs; `ADR-0024`), `ScopedColumnAAD` `ppenc1` AEAD encryption across sensitive columns and history values, and least-privilege `character_registry_migrator` vs. `character_registry_app` role separation (`ADR-0017`).

[Unreleased]: https://github.com/ladrost/princesspink/compare/character-registry/v0.1.4...HEAD
[0.1.4]: https://github.com/ladrost/princesspink/compare/character-registry/v0.1.3...character-registry/v0.1.4
[0.1.3]: https://github.com/ladrost/princesspink/releases/tag/character-registry/v0.1.3
[0.1.2]: https://github.com/ladrost/princesspink/releases/tag/character-registry/v0.1.2
[0.1.1]: https://github.com/ladrost/princesspink/releases/tag/character-registry/v0.1.1
[0.1.0]: https://github.com/ladrost/princesspink/releases/tag/character-registry/v0.1.0
