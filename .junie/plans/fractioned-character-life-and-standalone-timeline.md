---
sessionId: session-270102-144256-arta
---

# Requirements

### Overview & Goals
This plan assesses and resolves three tightly coupled temporal-simulation requirements in **PrincessPink** while minimizing disruption to the existing 30-table `character_registry` architecture and signed-off Phase 2 Waves `2A`–`2B`:

1. **Assessment of Point 1 (No Aging Outside Groups → Fractioned Character Life Simulation):**
   - *Gap Found:* Currently, [`docs/Concept.md`](docs/Concept.md) §2.8 and `services/character-registry` (`internal/domain/temporal.go`, `internal/domain/validators.go`, `characters.simulated_until_sim`) assume every character's simulated history forms a single contiguous prefix `[date_of_birth, simulated_until_sim]`. When a character leaves Group 1 (e.g., `1900–1910`) and later joins Group 2 in a future era (`1925–1932`) without aging outside Groups, `simulated_until_sim` jumps to `1932`, falsely locking the never-simulated gap `[1910, 1925)` as `REPLAY_IMMUTABLE` and blocking later `LIVE_PRIMARY` writes inside that gap.
   - *Goal:* Replace the single-frontier assumption with **disjoint simulated life intervals** $S(C)$ inside the character's known lifespan `[date_of_birth, date_of_death)` so fractioned character lives work seamlessly—including mid-Group `LIVE_PRIMARY` ↔ `REPLAY_IMMUTABLE` boundary transitions, playable founder pre-generation years `[date_of_birth, reference_sim_date)`, and true full-lifespan completion (`life_simulation_status == COMPLETED` only when every span of `[date_of_birth, date_of_death)` is simulated or on prenatal loss).

2. **Assessment of Point 2 (Non-Aging Off-Group `PLAYER_STANDALONE` Simulations at Fixed `T_sim` with Persistent Outcomes):**
   - *Gap Found:* [`docs/Concept.md`](docs/Concept.md) §2.10.2 (line 1380) currently specifies advancing lifecycle progression up to `T_sim` (and through `recovery_end_sim`) when a `LIVE_SIMULATING` character runs a `PLAYER_STANDALONE` simulation with `T_sim > simulated_until_sim`. That contradicts the rule that off-group simulations occupy only a small fraction of a sim tick and must never age a character.
   - *Goal:* Anchor every `PLAYER_STANDALONE` simulation to a Player-chosen fixed timestamp **`T_sim`** strictly inside the pair's overlapping unsimulated adult/alive/fertile non-Group windows without aging either parent or marking any surrounding life fraction as simulated, while **immediately and deterministically resolving and persisting** any resulting pregnancy (`PREGNANCY` `[T_sim, resolved_at_sim, recovery_end_sim]`, live-born owned child, maternal pregnancy-window overlay) and **child-support obligation** (`economy.child_support_obligations` `[child.dob, child.dob + 18y)`) so every future Group either parent joins automatically enforces the pregnancy and minor child support.

3. **Assessment of Point 3 (Player Visibility of Unsimulated Life Fractions):**
   - *Gap Found:* Neither `CharacterRegistryService` nor `frontend-sheets` (`P2-66`/`P2-67`) currently computes or displays a character's unsimulated life fractions.
   - *Goal:* Expose a dedicated authenticated timeline view showing simulated Group segments, exact unsimulated closed gaps, an **open-ended trailing living span** (keeping scheduled `date_of_death` hidden until witnessed in a simulated Group), and pinned off-group standalone/pregnancy markers.

### Scope

#### In Scope
- Authoring **`ADR-0027`** and consistently updating all authoritative project documentation (`docs/Concept.md`, `docs/domain/data-models.md`, `docs/architecture/c4-model.md`, `docs/architecture/ADR-0026*`, `docs/api/README.md`, `docs/BIOLOGY_SCIENTIST_GUIDE.md`, `docs/DEVELOPER_GUIDE.md`, `AGENTS.md`, `README.md`, `CONTRIBUTING.md`, root `CHANGELOG.md`).
- Phasing implementation into **`docs/ROADMAP.md`**: adding one additive Phase 2 task (**`P2-73`**) ahead of Waves `2D`–`2E`, updating `P2-63`/`P2-66`/`P2-67`/`P2-68`/`P2-71`, and phasing simulation/economy/statistics wiring into **Phases 3 and 4**.
- Adding one minimal Level-1 table (`character_registry.character_simulated_segments`) and additive `libs/proto` `character/v1` timeline contracts while preserving all existing 30 tables, `characters.simulated_until_sim` backward compatibility, and zero rework on Wave `2C` `attr-*` calculators.
- Enforcing non-aging `PLAYER_STANDALONE` fixed-`T_sim` execution with immediate deterministic pregnancy resolution and future-Group child-support carry-over (`ADR-0026`).
- Delivering Player-visible unsimulated life fractions in `frontend-sheets` behind `frontend-gateway`'s default-deny login wall.

#### Out of Scope
- Retroactively modifying signed-off Phase 1 or Phase 2 Wave `2A`–`2B` tasks (`P2-01`–`P2-09`) or renumbering existing GitHub Issues (`#14`, `#165`–`#234`, `#279`).
- Exposing any character timeline or `date_of_death` on the 6 public webpages (`ADR-0013`) or on 3-field `RedactedLineageNode` responses (`Concept.md` §2.12).
- Allowing Players to start simulations inside Groups, allowing `> 2` characters in any simulation, or allowing manual edits inside already-simulated (`REPLAY_IMMUTABLE`) intervals.
- Retroactively billing Love Pound child support or career income for unsimulated gap years elapsed outside any Group.

### User Stories
- **As a Player**, I want my character outside any Group to stop aging and still remain playable in earlier or later Groups across their unsimulated years, so that pausing or leaving a Group never forfeits unplayed eras of my character's life.
- **As a Player**, I want to view all unsimulated fractions of my owned character's life (with exact dates for closed gaps between past Groups and an open-ended trailing span that does not spoil my living character's scheduled passing date), so that I can plan which Groups to join and when to schedule standalone simulations.
- **As a Player**, I want to run an off-group `PLAYER_STANDALONE` simulation between two adult characters I own at a fixed simulated date and time `T_sim` without aging either character, while saving any conceived pregnancy, live-born child, and child-support obligation for all future Groups either parent enters.
- **As a Player with a parentless founder**, I want my founder's pre-generation years (`[date_of_birth, reference_sim_date)`) treated as an unsimulated playable life fraction, so that I can later explore their earlier adult years in an earlier-era Group or standalone encounter.
- **As a Game Master**, I want my Group's clock to seamlessly switch a participating character between `LIVE_PRIMARY` (in unsimulated fractions) and `REPLAY_IMMUTABLE` (when crossing a segment already simulated in another Group), while honoring any saved standalone pregnancies and child-support obligations active during my Group's era.
- **As a Biology Scientist (`SCIENTIST`)**, I want population mortality and fertility statistics in `stats.*` to account for fractioned multi-segment observation (interval censoring), so that unsimulated life gaps do not distort Kaplan-Meier survival or fecundability estimates.

### Functional Requirements

#### FR-1 — Fractioned Character Life Simulation & Scheduled Mortality Handling
1. **Zero Off-Group Aging:** Characters not actively participating in a running Group (`GROUP.status == ACTIVE`, `sim-clock` running) never receive `sim.tick.advanced` progression and never age.
2. **Interval-Based Immutability:** Every `LIVE_PRIMARY` Group stint records a non-overlapping simulated interval `[start_sim, end_sim)` in `character_simulated_segments`. Timestamps inside any recorded simulated segment $S(C)$ are strictly **`REPLAY_IMMUTABLE`** (allowing only §2.8.3 pregnancy-mutable maternal writes); timestamps inside the unsimulated complement $U(C) = [\text{date\_of\_birth}, \text{date\_of\_death}) \setminus S(C)$ remain eligible for **`LIVE_PRIMARY`** simulation.
3. **Mid-Group Boundary Transitions:** When an active Group's `sim-clock` crosses from an unsimulated fraction into an already-simulated segment, the character automatically seals the active `LIVE_PRIMARY` segment and switches to `REPLAY_IMMUTABLE`; upon exiting that segment into another unsimulated span (with no other active `LIVE_PRIMARY` Group), the Group resumes `LIVE_PRIMARY` in a new segment.
4. **Founder Pre-Generation Playability:** Parentless generated characters (`SYSTEM_SEED`, `GM_NPC`, `PLAYER_NEW_FAMILY`, `PLAYER_GROUP_JOIN`) record their generation baseline at `reference_sim_date` without marking `[date_of_birth, reference_sim_date)` as a simulated Group segment, leaving those years inside $U(C)$ and playable in earlier-era Groups or adult (`>= 18`) standalone encounters.
5. **Known Scheduled `date_of_death` & Completion Seal:**
   - Every live-born or parentless living character has an internal scheduled natural `date_of_death` (`> date_of_birth`, and `> reference_sim_date` for founders).
   - While living and unreached by any simulated segment, `sim-mortality` may only adjust scheduled `date_of_death` strictly past `MAX(highest_simulated_end_sim, highest_standalone_recovery_end_sim)`.
   - Once any simulated segment reaches `date_of_death`, `date_of_death` and `natural_cause_category` lock permanently immutable; however, `life_simulation_status` seals to **`COMPLETED`** strictly when $U(C) = \emptyset$ (100% of `[date_of_birth, date_of_death)` covered by simulated segments, or immediately on `PRENATAL_LOSS`).
   - All `LIVE_PRIMARY` write checks (`ApplyWeightAdjustment`, `ApplyHealthAdjustment`, `ToggleMedicalDrug`, `ValidateHistoryAppend`) evaluate **point-in-time liveness** (`date_of_birth <= T_sim < date_of_death`) rather than global `characters.lifecycle_state`, so an unsimulated earlier gap remains playable even if a later era already reached `date_of_death`.

#### FR-2 — Non-Aging Off-Group (`PLAYER_STANDALONE`) Simulations at Fixed `T_sim`
1. **Mandatory Fixed `T_sim` in Unsimulated Non-Group Overlap:** Every `PLAYER_STANDALONE` run requires a Player-chosen timestamp `T_sim` (`simulated_at_sim`, date + time precision) falling strictly outside all `group_character_participations` and `character_simulated_segments` of both characters, inside their overlapping adult (`>= 18`), alive (`dob <= T_sim < dod`), biologically fertile (`fertility_score(T_sim) > 0`), and willing (`DP > 0`, non-refractory) windows, with projected maternal gestation + recovery `[T_sim, projected_recovery_end_sim]` non-overlapping any recorded Group timeline, simulated segment, or existing `PREGNANCY`, and `projected_birth_date < mother.date_of_death`.
2. **Zero Aging & Zero Simulated-Segment Creation:** Executing a `PLAYER_STANDALONE` run never advances any `sim-clock`, never ages either character, never creates a `character_simulated_segments` row, and never seals surrounding unsimulated years.
3. **Immediate Deterministic Outcome Persistence:** When conception succeeds at `T_sim`, the standalone pipeline deterministically resolves `LIVE_BIRTH` vs. `PRENATAL_LOSS` using seed `("standalone", simulation_run_id, simulated_at_sim)` and immediately persists:
   - `SIMULATION_RUN`, `EJACULATION_RECORD`, and atomically `FERTILIZED` oocyte in retained `EGG_RESERVE_DB`;
   - Child `CHARACTER` (`origin_group_id = NULL`; `owner_user_id = actor_user_id` on `LIVE_BIRTH`);
   - `PREGNANCY` (`group_id = NULL`, `[T_sim, resolved_at_sim, recovery_end_sim]`) plus pregnancy-scoped maternal attribute overlay rows (`pregnancy_id = P.id`, zero baseline writes) and monotonic `rh_sensitized` if triggered;
   - Canonical off-group `economy.child_support_obligations` (`group_id = NULL`, `[child.date_of_birth, child.date_of_birth + 18y)`) on `LIVE_BIRTH` (strictly `L£ 0.00` on `PRENATAL_LOSS`).
4. **Future-Group Carry-Over (Zero Spoiler & Zero Phantom Billing):**
   - Any future Group running inside `[T_sim, resolved_at_sim)` displays the standalone pregnancy as `ONGOING` (`filterPregnanciesUpTo` masks future resolution) and enforces `fertility_score = 0` + maternal pregnancy-window attribute precedence across `[T_sim, recovery_end_sim]`.
   - Any future non-`SANDBOX_FREE` Group running during `[child.date_of_birth, child.date_of_birth + 18y)` automatically materializes a Group-scoped `child_support_obligations` row (`group_id = G`, `last_settled_sim = MAX(starts_at_sim, entry_sim_date)`) billing strictly for months actually simulated inside Group `G` (zero retroactive billing for unsimulated gap years).

#### FR-3 — Player Visibility of Unsimulated Life Fractions
1. **Authenticated Timeline Presentation:** Owning Players (`PLAYER` / `GAME_MASTER` personal roster) and managing Group `GAME_MASTER`s inspect a character's life timeline via `/sheets/:character_uuid` (summary card) and `/sheets/:character_uuid/timeline` (full explorer), strictly behind `frontend-gateway`'s default-deny login wall (`Cache-Control: private, no-store`, strict zero-`unsafe-inline` CSP).
2. **Closed Gaps vs. Hidden Scheduled Death:**
   - Every simulated Group segment displays exact `[start_sim, end_sim)` dates, age span, Group label (redacted cleanly if non-owned/archived without leaking other users' PII), and `SIMULATED (IMMUTABLE)` badge.
   - Every **closed unsimulated gap** between two simulated segments (or `[date_of_birth, first_segment_start)` including founder pre-generation years) displays exact `[start_sim, end_sim)` dates and age span (`UNSIMULATED — PLAYABLE`).
   - While no simulated segment has reached `date_of_death`, the **final trailing unsimulated span** renders **open-ended** (`[last_simulated_end] → Open living lifespan`; `end_sim` omitted from API payloads) so scheduled `date_of_death` is never leaked to Players. Once a Group witnesses `date_of_death`, no trailing span remains and `date_of_death` is shown historically.
   - Saved `PLAYER_STANDALONE` encounters, pregnancies (`[T_sim, recovery_end_sim]`), and live-born child-support windows (`[dob, dob + 18y)`) appear as non-aging markers overlaid on their containing unsimulated fraction (respecting `REALISTIC_FOG` when viewing an active in-era sheet prior to `T_sim`).
3. **Strict Access & Redaction Isolation:** Unauthenticated visitors (`303`/`401`), `SCIENTIST` (`403`), `SYSTEM_ADMIN` (`403`), and other Players (`403`) are strictly denied; non-owned lineage nodes (`RedactedLineageNode`) never expose simulated segments, unsimulated fractions, or `date_of_death`.

### Non-Functional Requirements
- **Minimal Disruption & Contract Compatibility:** Zero breaking changes to `libs/proto` (`make proto-breaking` clean), zero rework on signed-off Phase 2 Waves `2A`–`2B` or Wave `2C` `attr-*` calculators, and zero new PostgreSQL schemas or private subnets.
- **Eco Modus Compatibility (`ADR-0018`):** Reading character timelines, sheets, or standalone eligibility previews runs strictly in Tier `2A`/`2B` (`character-registry`, `sheet-aggregator`, `frontend-sheets`) with **zero** wake-up of sleeping Tier `4A`/`4B` simulation pods (`snet-simulation`).
- **Quantum-Safe Security & Content Safety (`ADR-0024`, `Concept.md` §1.3):** Maintain zero-violence, zero-nudity wording on all timeline cards and markers; store zero PII in `character_simulated_segments`; keep all builds static Linux-only (`GOOS=linux`, `CGO_ENABLED=0`, `ADR-0023`).
- **Quality & Coverage Gate:** All touched `services/*` modules pass `GOWORK=off make check` strictly within **`70.0%–90.0%`** statement coverage (`make test-cover`), `make doc`, `make qodana`, `make proto-*`, and zero-CVE `make docker-scan`.

# Technical Design

### Current Implementation
- **`services/character-registry` (`v0.1.2`, 30-table `character_registry.*` PostgreSQL 19+ schema):**
  - `characters` stores `life_simulation_status` (`LIVE_SIMULATING | COMPLETED`), `simulated_until_sim TIMESTAMPTZ`, `date_of_birth DATE`, and `date_of_death DATE` (already nullable while `ALIVE` without forbidding a scheduled `date_of_death`, while `chk_characters_death_cause_only_deceased` restricts `natural_cause_category` to `lifecycle_state = 'DECEASED'`).
  - `group_character_participations` tracks Group attendance `[entry_sim_date, exit_sim_date]` with partial unique index `idx_group_char_part_single_live_primary ON (character_id) WHERE simulation_mode = 'LIVE_PRIMARY' AND status = 'ACTIVE'`.
  - `pregnancies` already enforces non-overlapping maternal `[started_at_sim, recovery_end_sim)` intervals (except shared `gestation_cohort_id` twins) via `btree_gist` (`EXTENSION btree_gist` already installed in `character_registry`).
  - `internal/domain/temporal.go` (`ValidateHistoryAppend`, `resolveSimulationMode`, `ReconstructStateAtSimTick`, `filterPregnanciesUpTo`, `buildPointInTimeIdentity`) and `internal/domain/validators.go` (`isReplayImmutableAt`, `ValidateSimulationPairAndTimelines`) treat `T_sim <= simulated_until_sim` as immutable everywhere, while `internal/repository/mutations_repo.go` (`ToggleMedicalDrug`, `ApplyWeightAdjustment`, `ApplyHealthAdjustment`) checks both `simulated_until_sim` and global `identity.LifecycleState == LifecycleDeceased`.
  - `buildPointInTimeIdentity` already masks `DateOfDeath = nil` and `NaturalCauseCategory = ""` when `born && !deceased`, and `filterPregnanciesUpTo` already masks future `ResolvedAtSim` into `PREGNANCY_OUTCOME_ONGOING` when `cutoff < resolved_at_sim`.
- **`services/user-admin` (`v0.2.0`):** Delegates all character timeline/eligibility validation to `character-registry` via `CharacterOwnershipVerifier` — requiring **zero** code changes in `user-admin`.
- **`economy.*` (`ADR-0026`, `docs/domain/data-models.md` §5.9):** `economy.child_support_obligations` already supports nullable `group_id UUID`, `starts_at_sim`, `ends_at_sim`, `last_settled_sim`, and `UNIQUE (child_character_id, payer_character_id, COALESCE(group_id, '00000000-0000-0000-0000-000000000000'::uuid))`.

### Key Decisions
1. **Dedicated Level-1 `character_simulated_segments` Table with `btree_gist` Exclusion:** Add one small acyclic Level-1 table (`character_registry.character_simulated_segments`) cleanly separating *simulated life coverage* from *Group attendance* (`group_character_participations`), using PostgreSQL 19+ `btree_gist` to guarantee mathematically non-overlapping simulated spans while keeping `characters.simulated_until_sim` as a monotonically updated high-water mark for backward compatibility.
2. **Hide Scheduled `date_of_death` on Trailing Unsimulated Span:** Internally store scheduled `date_of_death` on `characters` and enforce it in Group-join eligibility, standalone validation, and completion checks, but omit `end_sim` (`is_open_ended = true`) on the trailing unsimulated segment in `GetCharacterLifeTimeline` until a simulated segment actually reaches `date_of_death` (preserving `REALISTIC_FOG` suspense).
3. **Founder Pre-Generation Years (`[date_of_birth, reference_sim_date)`) Remain Unsimulated & Playable:** Parentless generation writes baseline anchor profiles at `reference_sim_date` without inserting a `character_simulated_segments` row for `[date_of_birth, reference_sim_date)`, keeping earlier years inside $U(C)$ for earlier-era Groups and adult (`>= 18`) standalone encounters.
4. **Immediate Deterministic Resolution of Non-Aging `PLAYER_STANDALONE` Pregnancies:** Standalone runs execute at fixed `T_sim` inside $U(C)$ without inserting a `character_simulated_segments` row or advancing `simulated_until_sim`, immediately resolving `LIVE_BIRTH` vs. `PRENATAL_LOSS`, persisting `PREGNANCY` `[T_sim, resolved_at_sim, recovery_end_sim]` + pregnancy-scoped maternal overlays (`STANDALONE_GESTATION` / `STANDALONE_PRENATAL_LOSS`), creating live-born owned children, and recording canonical `group_id = NULL` `economy.child_support_obligations` materialized lazily when future Groups overlap `[dob, dob + 18y)`.
5. **Hybrid Tiered Gap State Projection (`Eco Modus` Friendly):** `character-registry` (Tier `2B`) performs lightweight deterministic age/milestone/curve baseline projection on read-only unsimulated timestamps (keeping Tier `4B` `snet-simulation` asleep during sheet views and standalone date picking), while `sim-lifecycle` and `sim-roleplay` (Tier `4B`) compute full clinical baselines when a Group actually starts `LIVE_PRIMARY` inside an unsimulated gap or executes a standalone run.
6. **Additive Phase 2 `P2-73` + Phase 3–4 Phasing:** Deliver `libs/proto v0.2.6` + `character-registry` migration `000002` + `GetCharacterLifeTimeline` as additive task **`P2-73`** before Wave `2D`/`2E` so Players immediately see live unsimulated life fractions on Phase 2 Character Sheets (`P2-66`/`P2-67`), then wire `sim-*`, `economy-service`, and `stats-*` in Phases 3–4.

### Proposed Changes

#### 1. Fractioned Temporal Immutability & Segment Lifecycle (`character-registry` + `sim-clock`)
- Replace single-frontier `T_sim <= simulated_until_sim` checks in `ValidateHistoryAppend`, `resolveSimulationMode`, `isReplayImmutableAt`, `ToggleMedicalDrug`, `ApplyWeightAdjustment`, and `ApplyHealthAdjustment` with **interval membership checks** against `character_simulated_segments` (`start_sim <= T_sim < end_sim` for `SEALED` segments, or owned by another Group if `ACTIVE`).
- Replace global `identity.LifecycleState == LifecycleDeceased` guards on `LIVE_PRIMARY` edits with **point-in-time liveness** (`date_of_birth != nil && date_of_birth <= T_sim < date_of_death`), so earlier unsimulated gaps stay editable even after a later Group witnesses `date_of_death`.
- Seal `life_simulation_status = COMPLETED` strictly when the sorted union of `character_simulated_segments` covers 100% of `[date_of_birth, date_of_death)` (zero remaining unsimulated gaps, or immediately on `PRENATAL_LOSS`).
- When a `LIVE_PRIMARY` segment seals (Group departure, Group archival, death, or hitting the start of a pre-existing future simulated segment), close any open `is_active = true` `character_medical_drugs` rows at `segment.end_sim` so medication intervals stay strictly contained within their simulated Group segment and never block earlier-era `LIVE_PRIMARY` play.
- Guard `sim-mortality` scheduled `date_of_death` reassessment with lower bound `new_date_of_death > MAX(max_segment_end_sim, max_standalone_recovery_end_sim)`, and lock `date_of_death` + `natural_cause_category` permanently once any segment reaches `date_of_death`.

#### 2. Non-Aging Fixed-`T_sim` `PLAYER_STANDALONE` & Future-Group Carry-Over
- Update `ValidateSimulationPairAndTimelines` (`SimulationScopePlayerStandalone`) to verify `T_sim` lies strictly outside all `group_character_participations` **and** `character_simulated_segments` of both characters, `[T_sim, projected_recovery_end_sim]` overlaps zero maternal Group timelines, simulated segments, or existing `pregnancies`, and `projected_birth_date < mother.date_of_death`.
- Generalize `character_attribute_history` pregnancy-window precedence (`resolveAttributeValues` + `findActivePregnancyOverlay`) so **both** §2.8.3 reappearance pregnancies (`is_reappearance_pregnancy == true`) **and** saved standalone pregnancies (`group_id == nil`, `change_source IN ('STANDALONE_GESTATION', 'STANDALONE_PRENATAL_LOSS')`) overlay pregnancy-mutable maternal keys across `[started_at_sim, recovery_end_sim]` without writing non-pregnancy baseline ticks or simulated segments.
- When a future Group `G` simulates across an unsimulated gap containing a saved standalone pregnancy `P`, `GetCharacterStateAtSimTick` automatically exposes `P` (`ONGOING` before `resolved_at_sim`, `LIVE_BIRTH`/`PRENATAL_LOSS` at `resolved_at_sim`, recovery through `recovery_end_sim`) and blocks duplicate conceptions via `excl_pregnancies_no_overlap_except_twins`.
- In `economy-service` (Phase 3–4), standalone live births write a canonical off-group `economy.child_support_obligations` row (`group_id = NULL`, `starts_at_sim = child.date_of_birth`, `ends_at_sim = child.date_of_birth + 18y`). Whenever either parent later activates in any non-`SANDBOX_FREE` Group `G` whose `sim-clock` overlaps `[starts_at_sim, ends_at_sim)`, `economy-service` idempotently materializes a Group-scoped obligation (`group_id = G`, `last_settled_sim = MAX(starts_at_sim, entry_sim_date)`) settling only simulated Group months (zero retroactive gap charges).

#### 3. Hybrid Tiered Unsimulated State Projection & Player Timeline UX
- **Tier 2B Lightweight Read Projection (`character-registry`):** When `GetCharacterStateAtSimTick` targets an unsimulated timestamp `T_sim` (outside $S(C)$), resolve immutable identity/genetics/milestones (`date_of_first_menstruation`, `date_of_first_ovulation`, `climacterium_date`, `date_of_first_fertility`, monotonic `rh_sensitized`), project deterministic age-stage baselines (`height_cm`, `weight_kg`, `waking_heart_rate_bpm`, `fertility_score`, `desire_points_max`, female `breast_size_band` / `PRE_PUBERTAL` lock from `desire_reference_curves.sqlite` & `mammary_reference_curves.sqlite` already loaded in `character-registry`), apply any active saved pregnancy overlay at `T_sim`, and stamp `is_projected_unsimulated = true` (zero DB writes, zero Tier 4B wake).
- **Tier 4B Full Clinical Initialization (`sim-lifecycle` / `sim-roleplay`, Phase 3–4):** When a Group starts `LIVE_PRIMARY` inside an unsimulated gap (forward across a gap or backward into founder pre-generation years) or executes a `PLAYER_STANDALONE` run, `sim-lifecycle` computes the full clinical snapshot from `health_mortality_curves.sqlite` & `reproduction_cycle_curves.sqlite` (persisting an entry anchor row for Group `LIVE_PRIMARY` starts, or zero baseline rows for non-aging standalone runs).
- **Player Timeline UI (`frontend-sheets` `P2-66`/`P2-67` + `sheet-aggregator` `P2-63`):** Render the parchment **Life Timeline & Unsimulated Fractions** summary card on `/sheets/:character_uuid` and interactive explorer on `/sheets/:character_uuid/timeline` (pure-Go HTML/inline SVG, zero `unsafe-inline` scripts), and feed `GetCharacterLifeTimeline` directly into `P2-67`'s `PLAYER_STANDALONE` fixed-`T_sim` date+time selector.

### Data Models / Contracts

#### 1. New PostgreSQL 19+ Migration (`000002_character_simulated_segments.sql`)
```sql
-- Level 1: Non-overlapping LIVE_PRIMARY simulated life intervals per character (ADR-0027)
CREATE TABLE IF NOT EXISTS character_registry.character_simulated_segments (
    id              UUID        PRIMARY KEY DEFAULT uuidv7(),
    character_id    UUID        NOT NULL REFERENCES character_registry.characters(id),
    group_id        UUID        NOT NULL,
    start_sim       TIMESTAMPTZ NOT NULL,
    end_sim         TIMESTAMPTZ NOT NULL,
    status          TEXT        NOT NULL CHECK (status IN ('ACTIVE', 'SEALED')),
    reached_death   BOOLEAN     NOT NULL DEFAULT false,
    service_version TEXT        NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (
        (status = 'ACTIVE' AND end_sim >= start_sim)
        OR (status = 'SEALED' AND end_sim > start_sim)
    ),
    CONSTRAINT excl_character_simulated_segments_no_overlap EXCLUDE USING gist (
        character_id WITH =,
        tstzrange(start_sim, end_sim, '[)') WITH &&
    ) WHERE (end_sim > start_sim)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_char_sim_segments_single_active
    ON character_registry.character_simulated_segments (character_id)
    WHERE status = 'ACTIVE';

CREATE INDEX IF NOT EXISTS idx_char_sim_segments_char_start
    ON character_registry.character_simulated_segments (character_id, start_sim);

-- Append-only retention: REVOKE DELETE FROM character_registry_app;
-- BEFORE UPDATE trigger seals rows once OLD.status = 'SEALED' and enforces monotonic end_sim advance while ACTIVE.
```
- Also in `000002_character_simulated_segments.sql`:
  - Expand `character_attribute_history.change_source` `CHECK` to include `'STANDALONE_GESTATION'` and `'STANDALONE_PRENATAL_LOSS'` (requiring `pregnancy_id IS NOT NULL`, `source_group_id IS NULL`, and pregnancy-mutable maternal allow-list in `fn_attribute_history_before_insert`, without requiring `is_reappearance_pregnancy_write = true` when the pregnancy occurred in an unsimulated gap).
  - Relax `fn_characters_protect_immutability` solely as needed while sealing `date_of_death` and `natural_cause_category` permanently once any `character_simulated_segments.reached_death = true` row exists (even before `life_simulation_status` reaches `COMPLETED`).

#### 2. Unsimulated-Complement Algorithm (`ComputeLifeTimeline`)
```go
// Given dob := character.DateOfBirth.ToTimeUTC(), dod := character.DateOfDeath.ToTimeUTC(),
// sorted disjoint segments S = [(s_i, e_i)] with s_i >= dob and e_i <= dod,
// and deathReached := any(seg.ReachedDeath):
//
// cursor := dob
// for each seg in S:
//     if seg.StartSim > cursor:
//         emit UNSIMULATED{StartSim: cursor, EndSim: &seg.StartSim, IsOpenEnded: false}
//     emit SIMULATED{StartSim: seg.StartSim, EndSim: &seg.EndSim, GroupID: seg.GroupID, Status: seg.Status}
//     cursor = seg.EndSim
// if cursor < dod:
//     if deathReached:
//         emit UNSIMULATED{StartSim: cursor, EndSim: &dod, IsOpenEnded: false} // witnessed death already known
//     else:
//         emit UNSIMULATED{StartSim: cursor, EndSim: nil, IsOpenEnded: true}   // hide scheduled date_of_death!
// isFullySimulated := (len(unsimulated) == 0)
```

#### 3. Additive Protobuf Contracts (`libs/proto/princesspink/character/v1`, `v0.2.6`)
- **`types.proto`:**
  - `enum LifeTimelineSegmentKind { LIFE_TIMELINE_SEGMENT_KIND_UNSPECIFIED = 0; LIFE_TIMELINE_SEGMENT_KIND_SIMULATED = 1; LIFE_TIMELINE_SEGMENT_KIND_UNSIMULATED = 2; }`
  - `message LifeTimelineSegment { LifeTimelineSegmentKind kind = 1; google.protobuf.Timestamp start_sim = 2; optional google.protobuf.Timestamp end_sim = 3; bool is_open_ended = 4; optional princesspink.common.v1.Uuid group_id = 5; bool is_active = 6; int32 start_age_years = 7; optional int32 end_age_years = 8; }`
  - `message StandaloneTimelineMarker { princesspink.common.v1.Uuid simulation_run_id = 1; google.protobuf.Timestamp occurred_at_sim = 2; string outcome = 3; optional princesspink.common.v1.Uuid pregnancy_id = 4; optional google.protobuf.Timestamp recovery_end_sim = 5; optional princesspink.common.v1.Uuid child_character_id = 6; optional princesspink.common.v1.SimDate child_support_ends_date = 7; }`
  - Additive field on `CharacterStateSnapshot`: `bool is_projected_unsimulated = 20;` (preserving all existing field numbers).
- **`registry.proto` (`CharacterRegistryService`):**
  - `rpc GetCharacterLifeTimeline(GetCharacterLifeTimelineRequest) returns (GetCharacterLifeTimelineResponse);` — authorized strictly for owning `PLAYER`, managing `GAME_MASTER`, or internal services; returns `date_of_birth`, `death_witnessed`, `is_fully_simulated`, ordered `repeated LifeTimelineSegment segments`, `repeated StandaloneTimelineMarker standalone_markers`, and `service_version` (never exposing unreached scheduled `date_of_death`).
  - `rpc RecordSimulatedSegment(RecordSimulatedSegmentRequest) returns (RecordSimulatedSegmentResponse);` — internal mTLS RPC for `sim-clock` / `sim-lifecycle` (`OPEN`, `ADVANCE`, `SEAL`) returning boundary crossing hints (`next_simulated_segment_start_sim`, `life_completed`).
  - Additive field on `PlayerCharacterListItem`: `int32 unsimulated_fraction_count = 5;` and `bool has_open_trailing_lifespan = 6;`.
- **`events.proto`:**
  - `CharacterTimelineSegmentSealedEvent` on subject `character.timeline.segment_sealed` (non-PII UUIDv7 + `[start_sim, end_sim)` + `life_completed`) consumed by `sheet-aggregator`, `economy-service`, and `stats-ingestor`.

### Architecture Diagram
```mermaid
graph LR
  UI[frontend-sheets and frontend-gm] -->|mTLS gRPC| AGG[sheet-aggregator Tier 2A]
  UI -->|Timeline and Standalone Picker| CR[character-registry Tier 2B]
  AGG -->|GetCharacterStateAtSimTick and Timeline| CR
  CR --> PGCR[(PG 19+ character_registry.*)]
  CLK[sim-clock Tier 4A] -->|Open Advance Seal Segment| CR
  RP[sim-roleplay and sim-conception Tier 4A/4B] -->|ValidatePair and Save Standalone Overlay| CR
  LC[sim-lifecycle Tier 4B] -->|Full Clinical Gap Entry Init| CR
  CR -->|SIMULATION_LIFECYCLE Events| NATS((NATS JetStream))
  NATS -->|sim.character.born and segment_sealed| ECO[economy-service Tier 2B]
  NATS -->|segment_sealed and lifecycle| STATS[stats-ingestor Tier 1]
  ECO --> PGECO[(PG 19+ economy.*)]
```

### File Structure
- **Added Documentation:**
  - `docs/architecture/ADR-0027-fractioned-character-life-simulation-and-non-aging-standalone-runs.md`
- **Modified Documentation (Consistency Pass + Roadmap Phasing):**
  - `docs/Concept.md` (§2.1, §2.2, §2.3, §2.7, §2.8, §2.10, §2.16, §4.3, §4.4)
  - `docs/domain/data-models.md` (§4.5, §5.4, §5.9)
  - `docs/architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md`
  - `docs/architecture/c4-model.md`
  - `docs/api/README.md`
  - `docs/BIOLOGY_SCIENTIST_GUIDE.md` (§4.2)
  - `docs/DEVELOPER_GUIDE.md`
  - `docs/ROADMAP.md` (§2, §4.2, §5 Phases 2–4, §7 adding `P2-73` and updating `P2-63`, `P2-66`, `P2-67`, `P2-68`, `P2-71`)
  - `AGENTS.md`, `README.md`, `CONTRIBUTING.md`, `CHANGELOG.md` (`## [Unreleased]`)
- **Added / Modified Code (Phase 2 `P2-73` + Wave `2D`–`2E`):**
  - `libs/proto/princesspink/character/v1/{types,registry,events}.proto` + regenerated `libs/proto/gen/go/princesspink/character/v1/*` + `libs/proto/{VERSION,CHANGELOG.md}` (`v0.2.6`)
  - `services/character-registry/internal/repository/migrations/000002_character_simulated_segments.sql` (added)
  - `services/character-registry/internal/domain/{entities,enums,temporal,validators}.go` + new `timeline.go` (added)
  - `services/character-registry/internal/repository/{ledger,mutations,validation}_repo.go` + new `timeline_repo.go` (added)
  - `services/character-registry/internal/service/{interfaces,registry_service,operations_service}.go`
  - `services/character-registry/internal/transport/{converters,converters_enums,registry_handler}.go`
  - `services/character-registry/{VERSION,README.md,CHANGELOG.md}`
  - Phase 2 Wave `2D`–`2E` services when built: `services/sheet-aggregator/`, `services/frontend-sheets/`, `services/frontend-gm/`
  - Phase 3–4 services when built: `services/sim-clock/`, `services/sim-character-generator/`, `services/sim-roleplay/`, `services/sim-conception/`, `services/sim-lifecycle/`, `services/economy-service/`, `services/stats-ingestor/`, `services/stats-demographics/`

### Risks
- **Risk 1 — Global `lifecycle_state = 'DECEASED'` Blocking Earlier Unsimulated Gaps:** If a character reaches `date_of_death` in a later Group while an earlier gap remains unsimulated, legacy code checking `identity.LifecycleState == LifecycleDeceased` would wrongly reject edits in the earlier gap. *Mitigation:* Audit and switch every `LIVE_PRIMARY` mutation guard in `character-registry` (`temporal.go`, `validators.go`, `mutations_repo.go`) to check point-in-time liveness (`dob <= atSim < dod`) and `character_simulated_segments` coverage, backed by explicit regression tests.
- **Risk 2 — `character_medical_drugs` Open Interval Collision Across Disjoint Eras:** Leaving `is_active = true` when a Group archives would trigger `idx_character_medical_drugs_active` if a later Group plays an earlier unsimulated gap. *Mitigation:* Atomically close active `character_medical_drugs` intervals at `segment.end_sim` whenever `RecordSimulatedSegment(SEAL)` runs.
- **Risk 3 — Scheduled `date_of_death` Leakage Through UI or Error Messages:** Returning `date_of_death` in `GetCharacterLifeTimeline`, `ValidateSimulationPairAndTimelines` denial reasons, or `PlayerCharacterListItem` would violate `REALISTIC_FOG`. *Mitigation:* Omit `end_sim` (`is_open_ended = true`) on the trailing segment whenever `death_witnessed == false`, and keep denial messages generic (`"selected date is outside the character's living lifespan"` without printing `date_of_death`).
- **Risk 4 — Standalone Spam & Double-Billing Child Support Across Fractioned Groups:** Players could attempt rapid standalone runs minutes apart or worry about paying phantom child-support years for unsimulated gaps. *Mitigation:* Enforce `ejaculation_records` short-interval decay & Desire Points refractory lockout around `T_sim` (`ADR-0020`), rolling standalone cooldowns, and Group-entry `last_settled_sim = MAX(starts_at_sim, entry_sim_date)` in `economy-service`.
- **Risk 5 — Discontinuity When Entering an Already-Simulated Future Segment:** A Group running `[1918, 1925)` approaching a previously simulated `[1925, 1932]` segment could have diverged `weight_kg` or `heart_health` at `1924-12-31`. *Mitigation:* `sim-lifecycle` (Phase 4) applies smooth physiological boundary-convergence damping during the final simulated ticks before an upcoming sealed segment while preserving strict append-only immutability of `[1925, 1932]` and monotonic milestones (`date_of_first_menstruation`, `climacterium_date`, `rh_sensitized`).

# Testing

### Validation Approach
Validation follows PrincessPink's Linux-only (`ADR-0023`), standalone `GOWORK=off` CI workflow across documentation integrity, Protobuf compatibility, race-enabled unit & Testcontainers integration suites, the mandatory **`70.0%–90.0%` service statement coverage gate** (`make test-cover`), and deterministic simulation cohorts (`make test-sim`).

### Key Scenarios
1. **Fractioned Multi-Group Simulation & Unsimulated Gap Playability (Point 1):**
   - Create living character (`dob = 1900-01-01`, scheduled `dod = 1978-06-15`), seal simulated segments `[1900-01-01, 1910-01-01)` (Group 1) and `[1925-01-01, 1932-01-01)` (Group 2).
   - Verify `GetCharacterLifeTimeline` returns `[1900, 1910)` (`SIMULATED`), `[1910, 1925)` (`UNSIMULATED`, exact dates), `[1925, 1932)` (`SIMULATED`), and `[1932, unset)` (`UNSIMULATED`, `is_open_ended = true`, zero `1978-06-15` leakage).
   - Verify Group 3 entering at `1918-01-01` opens an active `LIVE_PRIMARY` segment, accepts `SIM_TICK` / `ApplyWeightAdjustment` / `ToggleMedicalDrug` inside `[1918, 1925)`, seals `[1918, 1925)` at `1925-01-01`, switches to `REPLAY_IMMUTABLE` across `[1925, 1932)`, and resumes `LIVE_PRIMARY` at `1932-01-01`.
2. **Founder Pre-Generation Years Playability (Point 1 & Round 1):**
   - Generate parentless founder at `reference_sim_date = 1925-01-01` (`initial_age_years = 25`, `dob = 1900-01-01`, scheduled `dod = 1980-05-01`).
   - Verify `character_simulated_segments` is initially empty, `GetCharacterLifeTimeline` exposes `[1900-01-01, unset)` (`is_open_ended = true`), and an earlier-era Group at `1920-01-01` (or adult `PLAYER_STANDALONE` at `1921-06-01`) succeeds with a deterministic age-20/21 biological projection.
3. **Non-Aging Fixed-`T_sim` `PLAYER_STANDALONE` Pregnancy & Future-Group Carry-Over (Point 2):**
   - Run `ValidateSimulationPairAndTimelines` (`PLAYER_STANDALONE`) at fixed `T_sim = 1922-05-14 14:00` inside both mutually owned off-group parents' unsimulated windows.
   - Record standalone conception with immediate deterministic `LIVE_BIRTH` (`child.dob = 1923-02-18`, `recovery_end_sim = 1923-04-01`) and pregnancy-scoped maternal overlay (`STANDALONE_GESTATION`).
   - Verify **zero** `character_simulated_segments` rows were created and `characters.simulated_until_sim` did **not** advance.
   - Verify a future Group entering at `1922-08-01` sees `PREGNANCY.outcome == ONGOING`, maternal `fertility_score == 0`, gestational `weight_kg`/`waking_heart_rate_bpm` overlay, and rejects overlapping conception.
   - Verify a future non-`SANDBOX_FREE` Group entering at `1926-01-01` materializes Group-scoped `economy.child_support_obligations` with `last_settled_sim = 1926-01-01` (zero retroactive billing for `1923–1926`) and settles monthly age-bracket amounts cleanly.
4. **Player Unsimulated Timeline UI & Strict RBAC/Privacy Isolation (Point 3):**
   - Verify `/sheets/:id` and `/sheets/:id/timeline` render simulated bars, closed gaps, open-ended trailing span, and standalone markers strictly for the owning `PLAYER` or managing `GAME_MASTER` (`Cache-Control: private, no-store`, zero `unsafe-inline` scripts).
   - Verify unauthenticated (`303`/`401`), `SCIENTIST` (`403`), `SYSTEM_ADMIN` (`403`), and cross-owner (`403`) requests are rejected, and `RedactedLineageNode` exposes strictly `(uuid, name, date_of_birth)`.

### Edge Cases
- **Later Era Reaches `date_of_death` Before Earlier Gap Is Simulated:** Segment `[1960, 1978-06-15)` sets `reached_death = true`; verify `date_of_death` & `natural_cause_category` lock immutable, `life_simulation_status` remains `LIVE_SIMULATING` while `[1910, 1960)` is unsimulated, `[1910, 1960)` accepts `LIVE_PRIMARY` writes/drugs, and sealing `[1910, 1960)` immediately transitions `life_simulation_status` → `COMPLETED` and emits `character.life.completed`.
- **PostgreSQL `btree_gist` Non-Overlap Exclusion:** Attempt concurrent or overlapping `INSERT`/`UPDATE` into `character_simulated_segments` for the same `character_id` and assert PostgreSQL rejects with exclusion violation mapped to `ErrConflict`/`codes.FailedPrecondition`.
- **Drug Interval Isolation Across Eras:** Activate `CONTRACEPTION_PILL` during Group 2 `[1925, 1932)`, seal segment, verify `stopped_at_sim = 1932-01-01` and `is_active = false`, then activate `CONTRACEPTION_PILL` during earlier Group 3 `[1918, 1924)` with zero unique-index collision.
- **Mortality Reassessment Lower-Bound Guard:** Verify `sim-mortality` rejects any adjusted `date_of_death <= MAX(max_segment_end_sim, max_standalone_recovery_end_sim)`.
- **Standalone Collision & Rapid-Fire Guards:** Verify `PLAYER_STANDALONE` rejects `T_sim` inside any Group participation/segment, rejects when `[T_sim, projected_recovery_end_sim]` collides with a later Group or pregnancy, rejects `projected_birth_date >= mother.date_of_death` without leaking exact `date_of_death`, and enforces male refractory lockout across nearby `T_sim` runs.
- **Eco Modus Zero-Wake Guarantee:** Verify `GetCharacterLifeTimeline`, `GetCharacterStateAtSimTick` (unsimulated projection), and `/sheets/:id/timeline` execute with zero calls to `snet-simulation` services.

### Test Changes
- **Protobuf & Static Gates (`Stage 3`):** `make proto-lint`, `make proto-breaking`, `make proto-gen-check`, `make qodana`, `make doc`.
- **`services/character-registry` (`Stage 3`):** Extend `internal/domain/{domain,desire_validators}_test.go`, add `internal/domain/timeline_test.go`, and extend Testcontainers PG 19+ `internal/repository/phase2_integration_test.go` + `internal/transport/registry_handler_test.go`; pass `GOWORK=off make check SERVICE=character-registry` (`make test-cover` strictly `70.0%–90.0%`).
- **Wave `2D`–`2E` Services (`Stage 4`):** Unit, HTML snapshot, RBAC security matrix, and Compose E2E tests in `services/sheet-aggregator`, `services/frontend-sheets`, `services/frontend-gm`, and `P2-71` within `70.0%–90.0%` coverage.
- **Phase 3–4 Services (`Stage 5`):** Fixed-seed `//go:build simulation` cohort tests (`make test-sim`) and `//go:build integration` tests (`make test-integration`) verifying fractioned `sim-clock` segments, non-aging standalone pregnancies, future-Group child-support settlement, and interval-censored `stats-demographics` survival estimates.

# Delivery Steps

###   Step 1: Author ADR-0027 and synchronize project documentation
Authoritative architecture, domain, data-model, API, scientific, and contributor documentation consistently specify fractioned character life simulation, non-aging fixed-`T_sim` standalone runs with immediate outcome persistence, and Player unsimulated-fraction visibility.

- Create `docs/architecture/ADR-0027-fractioned-character-life-simulation-and-non-aging-standalone-runs.md` capturing all validated requirements, schema invariants, hybrid projection boundaries, child-support carry-over semantics, and Eco Modus / `REALISTIC_FOG` guarantees.
- Update `docs/Concept.md` (§2.1 ER entity `CHARACTER_SIMULATED_SEGMENT`, §2.2–§2.3 lifecycle completion on full coverage, §2.7 founder pre-generation playability, §2.8 interval-based immutability & mid-Group `LIVE_PRIMARY`/`REPLAY_IMMUTABLE` crossing, §2.10.2 replacing the conflicting standalone aging clause with non-aging fixed-`T_sim` immediate resolution, §2.16 standalone child-support carry-over, and §4.3–§4.4 service catalogs).
- Update `docs/domain/data-models.md` (§4.5/§5.4 adding Level-1 `character_registry.character_simulated_segments` [31 tables, `btree_gist` non-overlap exclusion], updating `characters.simulated_until_sim` to high-water cache semantics, and updating §5.9 `economy.child_support_obligations` canonical `group_id = NULL` materialization into future Groups).
- Update `docs/architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md`, `docs/architecture/c4-model.md`, `docs/api/README.md`, `docs/BIOLOGY_SCIENTIST_GUIDE.md` (§4.2 interval-censored exposure confounder), `docs/DEVELOPER_GUIDE.md`, `AGENTS.md`, `README.md`, `CONTRIBUTING.md`, and root `CHANGELOG.md` (`## [Unreleased]` `ADR-0027` entry).

###   Step 2: Phase P2-73 and Phase 3–4 deliverables into docs/ROADMAP.md
`docs/ROADMAP.md` phases all backend, UI, simulation, economy, and statistics work cleanly across Phase 2 (`P2-73` + Wave `2D`/`2E`), Phase 3, and Phase 4 without renumbering existing Phase 2 GitHub Issues.

- Add task card **`P2-73`** (executed ahead of Wave `2D`/`2E`, keeping `P2-01`–`P2-72` issue IDs intact and updating Phase 2 total task count from `72` to `73` in header, Mermaid flowchart, and Master Task Sequence Table) covering additive `libs/proto` `character/v1` timeline contracts and `services/character-registry` migration `000002` + interval engine.
- Update open Wave `2D`/`2E` task cards: `P2-63` (`sheet-aggregator` segment-aware caching & projection non-permanent caching), `P2-66` (`#14` Character Sheet Life Timeline & Unsimulated Fractions card), `P2-67` (`frontend-sheets` `/sheets/:id/timeline`, roster gap badges, and fixed-`T_sim` `PLAYER_STANDALONE` picker), `P2-68` (`frontend-gm` mid-Group `LIVE_PRIMARY`/`REPLAY_IMMUTABLE` crossing preview), and `P2-71` (Phase 2 E2E timeline/privacy/redaction checks).
- Update Phase 3 and Phase 4 Core Deliverables and Exit Criteria in `docs/ROADMAP.md` §2, §4.2, and §5 to cover `sim-clock` segment tracking, `sim-character-generator` unsimulated founder pre-generation years, non-aging `sim-roleplay`/`sim-conception` standalone resolution, `economy-service` standalone child-support carry-over, `sim-lifecycle` gap-entry bootstrapping, and `stats-*` interval-censored person-time exposure.

###   Step 3: Implement P2-73 additive proto contracts and character-registry fractioned timeline engine
`libs/proto` (`v0.2.6`) and `services/character-registry` persist disjoint simulated life segments, enforce interval-based immutability, serve `GetCharacterLifeTimeline` with hidden scheduled `date_of_death`, and provide Tier 2B lightweight unsimulated-state projections.

- Extend `libs/proto/princesspink/character/v1/{types,registry,events}.proto` additively (`LifeTimelineSegment`, `StandaloneTimelineMarker`, `GetCharacterLifeTimeline`, `RecordSimulatedSegment`, `CharacterTimelineSegmentSealedEvent`, optional `unsimulated_gap_count` on `PlayerCharacterListItem`), run `make proto-lint`, `make proto-breaking`, `make proto-gen`, and tag `libs/proto/v0.2.6`.
- Add forward-only PostgreSQL 19+ migration `services/character-registry/internal/repository/migrations/000002_character_simulated_segments.sql` creating `character_registry.character_simulated_segments` (with `btree_gist` non-overlap exclusion, single-active partial unique index, and `REVOKE DELETE`), extending `character_attribute_history.change_source` with `STANDALONE_GESTATION`/`STANDALONE_PRENATAL_LOSS`, and updating `fn_attribute_history_before_insert`.
- Refactor `services/character-registry/internal/domain/{temporal,validators}.go` and `internal/repository/{ledger,mutations,validation}_repo.go` so `ValidateHistoryAppend`, `resolveSimulationMode`, `isReplayImmutableAt`, `ToggleMedicalDrug`, and `Apply*Adjustment` evaluate interval membership in `character_simulated_segments` and point-in-time liveness (not single-frontier `simulated_until_sim` or global `lifecycle_state`), close open `character_medical_drugs` on `LIVE_PRIMARY` segment seal, compute $U(C) = [\text{dob}, \text{dod}) \setminus S(C)$ masking `date_of_death` on open trailing spans, and add lightweight deterministic age/milestone projection for unsimulated timestamps.
- Add `-race` unit and Testcontainers PG 19+ integration tests verifying non-overlapping GiST segments, gap writes, mid-Group boundary transitions, founder pre-generation playability, hidden trailing `date_of_death`, and standalone pregnancy overlays; verify `GOWORK=off make check SERVICE=character-registry` (`70.0%–90.0%` statement coverage), `make doc`, `make qodana`, and `make docker-scan`.

###   Step 4: Integrate Player unsimulated timeline and fixed-T_sim standalone UI across Wave 2D–2E
Logged-in Players and managing Game Masters can inspect simulated vs. unsimulated life fractions on Character Sheets and select valid fixed `T_sim` timestamps for non-aging standalone runs strictly behind the login wall.

- Wire `services/sheet-aggregator` (`P2-63`) to query `GetCharacterLifeTimeline`, partition cache entries cleanly across simulated vs. projected-unsimulated timestamps (short TTL on unsimulated projections; long TTL on sealed segments), and invalidate on `character.timeline.segment_sealed` and `character.history.appended`.
- Add the parchment **Life Timeline & Unsimulated Fractions** card to `services/frontend-sheets` (`P2-66` / `#14` on `/sheets/:character_uuid`) and full timeline explorer (`/sheets/:character_uuid/timeline` in `P2-67`) showing simulated Group spans, exact closed gaps, open-ended trailing living span (zero `date_of_death` leak while living), and pinned standalone encounter / pregnancy / child-support markers.
- Update `P2-67`'s roster (`/sheets`) and `PLAYER_STANDALONE` eligibility UI to constrain the fixed-`T_sim` date+time selector strictly to the pair's overlapping adult (`>= 18`), alive, fertile, unsimulated non-Group windows, and add `P2-68` (`frontend-gm`) mid-Group `LIVE_PRIMARY`/`REPLAY_IMMUTABLE` crossing previews.
- Extend Wave `2E` handler, HTML snapshot, and `P2-71` E2E tests confirming strict `401`/`403` isolation (`SCIENTIST`/`SYSTEM_ADMIN`/cross-owner denied), zero leakage of timeline or `date_of_death` on 3-field `RedactedLineageNode`, and `70.0%–90.0%` service coverage across modified Wave `2D`–`2E` services.

###   Step 5: Wire Phase 3–4 simulation engine, standalone child-support carry-over, and interval-censored statistics
Phase 3–4 simulation, economy, and statistics services execute fractioned Group lives, non-aging fixed-`T_sim` standalone pregnancies with future-Group child-support activation, and unbiased interval-censored biostatistics.

- Implement `sim-clock` + `character-registry` segment lifecycle (Phase 3): advance `character_simulated_segments` strictly for `ACTIVE` Group participants, trigger automatic `LIVE_PRIMARY` ↔ `REPLAY_IMMUTABLE` transitions at pre-existing segment boundaries, never age characters outside Groups, and seal `life_simulation_status = COMPLETED` strictly when $U(C) = \emptyset$.
- Implement `sim-character-generator` (Phase 3) conditional scheduled `date_of_death > reference_sim_date` persistence without creating a pre-generation simulated segment, keeping `[date_of_birth, reference_sim_date)` unsimulated and playable.
- Implement non-aging `PLAYER_STANDALONE` execution in `sim-roleplay` / `sim-conception` / `sim-dna` / `sim-prenatal-loss` / `sim-birth-date` (Phase 3–4): evaluate full clinical baseline at fixed `T_sim` without writing baseline ticks or simulated segments, immediately resolve `LIVE_BIRTH` vs. `PRENATAL_LOSS`, persist `PREGNANCY` `[T_sim, recovery_end_sim]` + pregnancy-scoped maternal overlay, and emit `sim.character.born` for live births.
- Implement `economy-service` (Phase 3–4) canonical `group_id = NULL` `child_support_obligations` (`[child.dob, child.dob + 18y)`) on standalone live births and lazy Group-scoped materialization (`last_settled_sim = MAX(starts_at_sim, entry_sim_date)`) whenever either parent joins a future non-`SANDBOX_FREE` Group overlapping `[dob, dob + 18y)` with zero retroactive gap billing.
- Implement `sim-lifecycle` / `sim-health` / `sim-gestation` / `sim-mortality` (Phase 4) full clinical entry-checkpoint initialization across unsimulated gaps (including backward founder eras), `date_of_death` reassessment lower-bound guard (`> MAX(max_segment_end, max_standalone_recovery_end)`), and `stats-ingestor` / `stats-demographics` interval-censored person-time exposure, validated by fixed-seed `make test-sim` and `make test-integration` suites within `70.0%–90.0%` coverage.