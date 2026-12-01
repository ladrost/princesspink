# ADR-0001: Minimum PostgreSQL Version (PostgreSQL 18+)

- **Status:** Accepted
- **Date:** 2026-11-21
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/Concept.md`](../Concept.md), [`docs/SETUP.md`](../SETUP.md), [`README.md`](../../README.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0015`](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0016`](ADR-0016-technical-system-administration.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0019`](ADR-0019-player-experience-and-add-class-level-system.md), [`ADR-0020`](ADR-0020-character-desire-points-and-biological-recovery.md), [`ADR-0021`](ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md)

---

## Context

PrincessPink uses a polyglot persistence architecture in which **Azure Database for PostgreSQL (Flexible Server)** serves as the authoritative central transactional store for:

- `user-admin` (`user_admin.*` schema): Users (exclusive `role` & `status` including `BANNED`), `Argon2id` password hashes, singleton `system_state` setup lock, email verification tokens, peer `gm_promotion_requests`, `user_bans`, MFA secrets, sessions/refresh tokens, groups (including `PAUSED_NO_GM`), RBAC policies, and immutable audit logs ([ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md)).
- `character-registry` (`character_registry.*` schema): Canonical character records (`UUID`, ownership, group scoping, immutable `creation_source`, `life_simulation_status` [`LIVE_SIMULATING` | `COMPLETED`], `simulated_until_sim`, append-only attribute-change timeline `CHARACTER_ATTRIBUTE_HISTORY` [`REVOKE UPDATE, DELETE`, carrying nullable `source_group_id`, nullable `pregnancy_id` & `is_reappearance_pregnancy_write` for scoped pregnancy-driven maternal history reconciliation during reappearance or standalone pregnancies], cross-group participation timelines `GROUP_CHARACTER_PARTICIPATION` recording `[entry_sim_date, exit_sim_date]` per Group stint with partial unique `LIVE_PRIMARY` lock, strictly 2-character simulation run records `SIMULATION_RUN` with scalar `male_character_id` + `female_character_id` and `CHECK (male_character_id <> female_character_id)`, atomic Player NPC takeover records `NPC_OWNERSHIP_CLAIM`, asynchronous Player-to-Player character transfer ledger `CHARACTER_TRANSFER` with `UNIQUE (character_id) WHERE status = 'PENDING'`, dual-acceptance and `OUTSIDE_GROUP` irreversibility `CHECK` constraints, `prolongation_count BETWEEN 0 AND 3`, `REVOKE DELETE`, and `BEFORE UPDATE` immutability trigger, parentless generation audit records `CHARACTER_GENERATION_RECORD`, `gender`, immutable `blood_type`, female `rh_sensitized` status, `lifecycle_state`, nullable `conceived_at_sim`, `date_of_birth`, `date_of_death`, nullable non-graphic `natural_cause_category` [ADR-0021], `height_cm`, `weight_kg`, pregnancy & prenatal-loss outcome records `PREGNANCY` including nullable `group_id`, `simulation_run_id`, `gestation_cohort_id`, `triggered_by_roleplay_event_id`, `recovery_end_sim`, and `is_reappearance_pregnancy`, parental child-ownership agreements `OWNERSHIP_AGREEMENT` including `CLOSED_PRENATAL_LOSS` and NPC-parent policies, GM & tabletop role-play events `ROLEPLAY_EVENT`, non-explicit `PARTNER_BOND` records, GM role-play weight adjustment audit history, health & fitness indicator profiles, female clinical breast appearance/pregnancy/mastalgia profiles `CHARACTER_BREAST_PROFILE` [ADR-0021], intercourse, fertility, Desire Points & male visual preference profiles (`CHARACTER_INTERCOURSE_PROFILE`, `GROUP_DESIRE_CHECKPOINT` [ADR-0020]), role-play health/intercourse adjustment history, active/historical role-play medical drug selections, `date_of_first_menstruation`, `date_of_first_ovulation`, `climacterium_date`, `date_of_first_fertility`, `menstruation_dates`, Egg-Reserve SQLite DB links, nullable parental lineage for parentless founders guarded by non-self-parent DAG `CHECK` constraints and partial indexes supporting bounded `WITH RECURSIVE ... CYCLE` family-tree traversal in `LineageService` [Concept §2.12], and immutable diploid genome references).
- `gamification-service` (`gamification.*` schema): Non-distorting player & campaign chronicle records (`CHARACTER_MILESTONE`, `GENETIC_CODEX_ENTRY`, `GROUP_CHALLENGE`, archived Dynasty Almanac projections) and the Player-Level Experience & AD&D Class Level System (`player_class_profiles`, `player_class_progress`, append-only `xp_ledger` with `REVOKE UPDATE, DELETE`, `player_reward_unlocks`, `xp_daily_caps`, `gm_campaign_presets`, and `outbox_events` per [ADR-0019](ADR-0019-player-experience-and-add-class-level-system.md)).
- `chat-service` (`chat.*` schema): Global, Group, and 1-to-1 Direct Message channels, cursor-paginated message history, read markers, mute/block lists, and moderation audit logs.
- `website-service` (`website.*` schema): Managed static pages (`Landing Page`, `Imprint`, `Privacy Policy` as the 3 public editable pages, plus authenticated role-gated custom static pages with DB-enforced `access_scope`/`allowed_roles`), append-only immutable page revisions (`website.page_revisions`), cached non-PII authenticated service result snapshots (`website.service_result_snapshots`), and publication outbox (`website.outbox_events`) ([ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)).
- `stats-ingestor`, `stats-aggregator` & `stats-*` (`stats.*` schema): De-identified, non-PII analytical read models (`stats.ingested_events`, `stats.cohort_subjects`, `stats.reproduction_events`, `stats.pregnancy_outcomes`, `stats.physiology_observations`), k-anonymized (`k >= 10`) materialized snapshots (`stats.computed_snapshots`), and append-only scientific export audit trails (`stats.export_audits`) serving biology scientists ([ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)).
- `sysadmin-service` (`sysadmin.*` schema): Isolated operational execution ledger (`sysadmin.action_executions` sealed immutable on terminal states with `REVOKE DELETE`), target concurrency locks (`sysadmin.action_locks`), and transactional outbox (`sysadmin.outbox_events`) serving Private Technical System Administration with zero grants on gameplay, chat, or PII schemas ([ADR-0016](ADR-0016-technical-system-administration.md)).
- `sim-clock` and transactional outbox tables used to guarantee atomic state commits and event bus publication.

PrincessPink is currently a greenfield project (**Phase 0 / Architectural Foundation**) already targeting a modern toolchain (**Go 1.27+**). We need to establish a clear **minimum PostgreSQL major version** that:

1. Is **Generally Available (GA)** across all public regions on **Azure Database for PostgreSQL Flexible Server**.
2. Provides a multi-year upstream community security support runway so Phase 1–5 development and production operation do not face an immediate forced major-version upgrade.
3. Directly supports PrincessPink's domain, performance, and security requirements without unnecessary third-party extensions.

---

## Decision

The minimum required PostgreSQL version for PrincessPink is **PostgreSQL 18 (`18+`)** across all environments:

- **Production & Staging:** Azure Database for PostgreSQL Flexible Server running **PostgreSQL 18** (or a newer GA major version).
- **Local Development & CI:** Docker Compose stacks and Testcontainers integration tests targeting **PostgreSQL 18** (e.g., `postgres:18` / `postgres:18-alpine`).

---

## Options Considered

Status verified as of **November 2026** against the PostgreSQL community versioning policy and Azure Database for PostgreSQL Flexible Server supported versions:

| Major Version | Community EOL | Azure Flexible Server Status | Evaluation |
| :--- | :--- | :--- | :--- |
| **PostgreSQL 14** (and older) | 12 Nov 2026 *(EOL)* | Legacy / Extended Support | **Rejected.** Already end-of-life upstream; unsuitable for a new project. |
| **PostgreSQL 15** | 11 Nov 2027 | GA | **Rejected.** Less than 1 year of community support remaining; would force an upgrade before or shortly after production launch. |
| **PostgreSQL 16** | 9 Nov 2028 | GA | **Rejected.** Only ~2 years of runway; lacks PG 17 SQL/JSON (`JSON_TABLE`) and PG 18 native `uuidv7()`, `RETURNING OLD/NEW`, B-tree skip scans, AIO, and OAuth 2.0. |
| **PostgreSQL 17** | 8 Nov 2029 | GA | **Viable fallback, not chosen.** Mature and GA on Azure with ~3 years of runway and strong JSON/vacuum improvements, but lacks PG 18's native `uuidv7()`, `RETURNING OLD/NEW`, B-tree skip scans, asynchronous I/O, and OAuth 2.0 support—with no legacy constraint preventing adoption of PG 18. |
| **PostgreSQL 18** | **14 Nov 2030** | **GA (all public regions)** | **Selected.** Mature release (18.6+), GA across all Azure public regions with Major Version Upgrade (MVU), Microsoft Entra ID authentication, and Terraform support, ~4 years of community support runway, and strong feature alignment. |
| **PostgreSQL 19** | ~Nov 2031 | Preview *(East Asia only, launched 19 Nov 2026)* | **Not yet eligible as minimum.** Just released upstream and only available in single-region Preview on Azure Flexible Server; cannot be required for production yet. |

---

## Rationale & Alignment with PrincessPink Requirements

1. **UUID-Everywhere Data Model & Cursor Pagination (`uuidv7()`):**
   Every core entity (`USER`, `GM_PROMOTION_REQUEST`, `USER_BAN`, `GROUP`, `CHARACTER`, `CHARACTER_ATTRIBUTE_HISTORY`, `GROUP_CHARACTER_PARTICIPATION`, `GROUP_DESIRE_CHECKPOINT`, `SIMULATION_RUN`, `NPC_OWNERSHIP_CLAIM`, `CHARACTER_TRANSFER`, `CHARACTER_GENERATION_RECORD`, `PREGNANCY`, `ROLEPLAY_EVENT`, `PARTNER_BOND`, `CHARACTER_MILESTONE`, `GENETIC_CODEX_ENTRY`, `GROUP_CHALLENGE`, `PLAYER_CLASS_PROGRESS`, `XP_LEDGER_ENTRY`, `PLAYER_REWARD_UNLOCK`, `GM_CAMPAIGN_PRESET`, `STATIC_PAGE`, `STATIC_PAGE_REVISION`, `SERVICE_RESULT_SNAPSHOT`, `STATISTICAL_DATASET_SNAPSHOT`, `SCIENTIFIC_EXPORT_AUDIT`, `SYSADMIN_ACTION_EXECUTION`, `CHAT_CHANNEL`, `CHAT_MESSAGE`, `MENSTRUATION_CYCLE`, `LIFECYCLE_EVENT`, outbox entries, and audit logs) uses `UUID` primary keys. PostgreSQL 18 introduces native RFC 9562 **`uuidv7()`** in core without requiring external extensions. Time-ordered UUIDv7 keys dramatically improve B-tree index locality, reduce page splits on append-heavy tables (`character_attribute_history`, `gamification.xp_ledger`, `website.page_revisions`, `stats.*`, `sysadmin.action_executions`, `chat.*` messages, audit logs, outbox), and simplify cursor-based pagination.
2. **State-of-the-Art Security Posture (Concept §4.2, §6.2 & [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)):**
   PostgreSQL 18 aligns with PrincessPink's security requirements: MD5 authentication is deprecated in favor of `SCRAM-SHA-256`, native OAuth 2.0 authentication is supported, TLS 1.3 cipher handling is hardened, and data checksums are enabled by default. On Azure Flexible Server, PostgreSQL 18 has full GA support for Microsoft Entra ID authentication and deployment in a dedicated delegated private / non-public VNet subnet (`snet-postgresql`, with public access disabled and mandatory TLS 1.3 `sslmode=verify-full`), matching PrincessPink's private per-namespace subnet and end-to-end encrypted cloud communication model ([ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)).
3. **Audit Logging, Immutable History, Outbox & Composite Query Performance:**
   - `OLD` / `NEW` support in `RETURNING` clauses enables atomic before/after capture for immutable audit trails (`user_admin.*` including peer GM promotion, initial GM nomination, GM-role revocation, and user bans, `chat.*`, `website.*`), race-free atomic `NPC_OWNERSHIP_CLAIM` transfers (`UPDATE ... WHERE owner_user_id IS NULL RETURNING OLD, NEW`), and atomic Player-to-Player `CHARACTER_TRANSFER` acceptance & managing-GM reversal (`UPDATE ... WHERE owner_user_id = $expected RETURNING OLD, NEW`) in a single round trip.
   - **B-tree skip scans & DAG recursive queries** improve query efficiency on composite and partial indexes (e.g., `(character_id, attribute_key, effective_at_sim DESC)` and pregnancy-scoped `(character_id, pregnancy_id, attribute_key, effective_at_sim DESC)` for point-in-time "as-of `T_sim`" character state reconstruction and pregnancy-window precedence in `CHARACTER_ATTRIBUTE_HISTORY`, `(character_id, entry_sim_date, exit_sim_date)` for `PLAYER_STANDALONE` Group-membership timeline exclusion in `GROUP_CHARACTER_PARTICIPATION`, unique `(group_id, character_id)` in `GROUP_DESIRE_CHECKPOINT` isolating `REPLAY_IMMUTABLE` Desire Point encounter depletion per [ADR-0020](ADR-0020-character-desire-points-and-biological-recovery.md), `(to_user_id, status, expires_at)` and `(group_id, status, completed_at DESC)` in `CHARACTER_TRANSFER`, partial indexes `(mother_uuid)`, `(father_uuid)`, and `(owner_user_id)` supporting bounded `WITH RECURSIVE ... CYCLE` lineage & family-tree queries in `character_registry.characters` per Concept §2.12, `(user_id, occurred_at DESC)` and partial `(user_id, source_character_id, occurred_at DESC) WHERE source_character_id IS NOT NULL` in `gamification.xp_ledger` per [ADR-0019](ADR-0019-player-experience-and-add-class-level-system.md), and `(group_id, sent_at)` or `(channel_id, id)` in `chat.*`).
   - **Asynchronous I/O (`AIO`)** improves read, bitmap scan, and `VACUUM` throughput for growing append-only attribute-history, population, and chat tables.
4. **JSONB & Simulation Configuration (`GROUP.simulation_config`):**
   Retains and builds upon PostgreSQL 17's standard SQL/JSON functions (`JSON_TABLE`, `JSON_VALUE`, `JSON_QUERY`, `JSON_EXISTS`) for querying and validating structured `jsonb` configuration and event payloads.
5. **Long Support Runway on Azure:**
   With community support through **14 November 2030** and GA availability across all Azure public regions, PostgreSQL 18 avoids early upgrade churn while keeping a clean Major Version Upgrade (MVU) path to PostgreSQL 19+ once it reaches GA.

---

## Consequences

### Positive
- Single modern baseline (`PostgreSQL 18+`) aligned with `Go 1.27+` across local dev, CI, and Azure AKS production.
- Zero reliance on third-party extensions for time-ordered UUIDs (`uuidv7()`).
- Nearly four years of upstream security support before the next mandatory major-version upgrade.

### Trade-offs & Operational Notes
- **Azure Flexible Server AIO Limitation & Setup Pre-Flight ([ADR-0017](ADR-0017-system-setup-and-bootstrap-process.md)):** On Azure Database for PostgreSQL Flexible Server, `io_method = io_uring` is not available; services must rely on the default `worker` I/O method and must not hardcode `io_uring` in database configuration or migrations. During Stage 2 system setup, pre-flight checks fail fast if `server_version_num < 180000`, native `uuidv7()` fails, `ssl` is off in cloud, or `io_uring` is active, and provision separate least-privilege `<schema>_migrator` (ephemeral DDL Jobs) vs. `<schema>_app` (runtime DML pods) roles per schema.
- **Developer Environment Alignment:** Contributors running PostgreSQL locally without Docker must install **PostgreSQL 18+** (Docker Compose with `postgres:18-alpine` is recommended to guarantee parity).
- **Future Upgrades:** Once PostgreSQL 19 (or later) reaches General Availability on Azure Database for PostgreSQL Flexible Server across target regions, the minimum or recommended target version may be revisited in a superseding ADR using Azure's in-place Major Version Upgrade (MVU).
