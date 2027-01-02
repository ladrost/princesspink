# ADR-0027: Fractioned Character Life Segments, Fixed-`T_sim` Non-Aging Standalone Runs & Irreversible Post-Death Gap Decisions

- **Status:** Accepted *(Phase 2 Wave 2C/2D `P2-73` [`libs/proto v0.2.8` & `services/character-registry v0.2.0`] & Waves 2D–2E Sheet/Timeline/Post-Death Decision UI [`P2-63`, `P2-66`, `P2-67`, `P2-68`, `P2-71`] -> Phase 3 Simulation Engine & Love Pound Economy Alignment -> Phase 4 Full Lifecycle, Child Support & `stats-*` Censoring)*
- **Date:** 2027-01-02
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/Concept.md`](../Concept.md) (§2.1, §2.2, §2.3, §2.8, §2.10, §2.16, §4.3, §4.4, §8, §10), [`docs/domain/data-models.md`](../domain/data-models.md) (§4.5, §5.4, §5.9, §7), [`docs/ROADMAP.md`](../ROADMAP.md) (§4.2, §5, §7 `P2-73`, `P2-63`, `P2-66`–`P2-68`, `P2-71`), [`docs/BIOLOGY_SCIENTIST_GUIDE.md`](../BIOLOGY_SCIENTIST_GUIDE.md) (§4.2), [`docs/api/README.md`](../api/README.md), [`docs/architecture/c4-model.md`](c4-model.md), [`ADR-0001`](ADR-0001-minimum-postgresql-version.md), [`ADR-0005`](ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0010`](ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0015`](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0019`](ADR-0019-player-experience-and-add-class-level-system.md), [`ADR-0020`](ADR-0020-character-desire-points-and-biological-recovery.md), [`ADR-0021`](ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md), [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`ADR-0025`](ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md), [`ADR-0026`](ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md)

---

## Context

PrincessPink allows each Game Master's Group to run an independent simulation clock (`sim-clock`) starting on any `dd/MM/YYYY` date at `0:00 h`, while Players may reuse their owned characters across multiple Groups running in different historical or future eras within `[date_of_birth, date_of_death)`—and may also run off-group **`PLAYER_STANDALONE`** reproduction simulations between two mutually owned characters outside any active Group and outside all recorded Group membership timelines (`docs/Concept.md` §2.8, §2.10).

Reviewing the original single-frontier model (`characters.simulated_until_sim`) against real multi-Group and off-group gameplay revealed **three critical gaps**:

1. **Single High-Water-Mark Cannot Represent Fractioned Character Lives:**
   Modeling a character's simulated history strictly with a single scalar high-water mark (`simulated_until_sim`) assumes every character's life is simulated chronologically as one contiguous prefix `[date_of_birth, simulated_until_sim]`. In practice, a character can live in **multiple non-contiguous simulated fractions (segments)** across different Groups:
   - *Example:* Character `C` is born `2000-01-01`. Group `G1` simulates `C` in **`2020–2024`** (ages 20–24). Later, Group `G2` runs in **`2035–2040`** (ages 35–40). Later still, Group `G3` starts in **`2026`** (age 26, inside the unsimulated gap `2024–2035`).
   - Under a single scalar `simulated_until_sim`, once `G2` pushed `simulated_until_sim = 2040`, the unsimulated gap `[2024, 2035)` was falsely treated as `<= simulated_until_sim` (`REPLAY_IMMUTABLE`) even though zero `LIVE_PRIMARY` simulation ever happened during `2024–2035`!
2. **Contradictory Aging Semantics on `PLAYER_STANDALONE` Off-Group Simulations:**
   Because a `PLAYER_STANDALONE` simulation has no Group and no `sim-clock` (`group_id = NULL`), running a standalone simulation at a Player-selected timestamp `T_sim` must **never** advance time, age either parent, open a `LIVE_PRIMARY` life segment, or push `simulated_until_sim` forward. However, a single sentence in `docs/Concept.md` §2.10.2 previously stated that `LIVE_SIMULATING` standalone runs with `T_sim > simulated_until_sim` would evaluate lifecycle progression up to `T_sim`—contradicting the core principle that standalone simulations are strictly fixed-`T_sim` point-in-time evaluations.
3. **Player Agency When Witnessing `date_of_death` With Unsimulated Earlier Gaps Remaining:**
   When a character enters a later-era Group and witnesses natural mortality (`date_of_death`) while **earlier unsimulated life gaps still exist** ($U(C) \neq \emptyset$), two conflicting player preferences arise:
   - Some Players prefer classic tabletop finality: once a character's death has occurred, they want to **lock the character's life down permanently** without ever playing or simulating the earlier unsimulated gaps.
   - Other Players are comfortable knowing their character's locked `date_of_death` (analogous to playing a prequel chapter of a beloved character's life) and want to **keep the unsimulated earlier gaps open** to play and simulate later.
   - Auto-locking immediately would strip agency from Players who want to play earlier chapters; auto-opening without consent would surprise Players expecting death to seal the character permanently. Furthermore, Players should **not** be forced to decide under pressure at the exact moment of death—yet once they enter their choice, the decision **must be permanently irreversible** and protected by an explicit **Attention Confirmation Dialog** so no Player enters it accidentally.

---

## Decision

PrincessPink adopts an **Interval-Set Fractioned Character Life Model**, **Fixed-`T_sim` Non-Aging `PLAYER_STANDALONE` Semantics**, and an **Irreversible Player Post-Death Gap Decision Workflow** across `character-registry`, `libs/proto`, `sheet-aggregator`, `frontend-sheets`, `frontend-gm`, `sim-*`, `economy-service`, and `stats-*`.

### 1. Interval-Set Fractioned Character Life Model (`character_simulated_segments`)

Replace the assumption of a single contiguous simulated prefix with an explicit, persisted set of **non-overlapping simulated half-open intervals** stored in **`character_registry.character_simulated_segments`** (31st table in `character_registry.*`, topological Level 1):

- **Simulated Set $S(C)$:** The disjoint union of all simulated segments for character $C$:
  $$S(C) = \bigcup_{i} [\text{start\_sim}_i,\; \text{end\_sim}_i)$$
  created exclusively by **`GROUP`** `LIVE_PRIMARY` participations (`group_id NOT NULL`). Enforced at the PostgreSQL 19+ layer by a GiST temporal exclusion constraint (`EXCLUDE USING gist (character_id WITH =, tstzrange(start_sim, end_sim, '[)') WITH &&)`).
- **Unsimulated Gap Set $U(C)$:** The ordered complement inside the character's living lifespan:
  $$U(C) = [\text{date\_of\_birth},\; \text{upper\_bound}) \setminus S(C)$$
  where $\text{upper\_bound} = \text{date\_of\_death}$ once natural mortality has been reached/locked (or open-ended $+\infty$ while `date_of_death` has not yet been reached in any simulated segment).
- **Single Active `LIVE_PRIMARY` Writer Invariant (Preserved):** At most one segment per character may be `ACTIVE` at any real-world instant (`UNIQUE (character_id) WHERE status = 'ACTIVE'`), alongside the existing `UNIQUE (character_id) WHERE simulation_mode = 'LIVE_PRIMARY' AND status = 'ACTIVE'` index on `group_character_participations`—guaranteeing zero parallel timeline forks.
- **Derived Backward-Compatibility Mirror (`characters.simulated_until_sim`):** Retained on `character_registry.characters` strictly as the derived maximum frontier `MAX(end_sim)` across `character_simulated_segments` (nullable before birth/first segment) so existing queries and Phase 2 services never suffer breaking schema churn, while **all mutability, replay, and sealing decisions consult `character_simulated_segments` and `post_death_gap_decision` authoritatively**.
- **Look-Ahead Boundary Clamping (`LIVE_PRIMARY` $\to$ `REPLAY_IMMUTABLE` Auto-Transition):**
  - When character $C$ enters Group `G` at clock timestamp $T_{\text{entry}}$:
    - If $T_{\text{entry}} \in S(C)$: $C$ enters strictly in **`REPLAY_IMMUTABLE`** mode.
    - If $T_{\text{entry}} \in U(C)$ (and neither `life_simulation_status == COMPLETED` nor `post_death_gap_decision == PENDING` blocks gap entry): $C$ opens a **`LIVE_PRIMARY`** segment starting at $T_{\text{entry}}$ with computed look-ahead upper clamp $G_{\text{end}} = \min\{\text{start\_sim}_k \mid \text{start\_sim}_k > T_{\text{entry}}\}$ (or locked `date_of_death` if smaller; open if no later segment exists).
  - The moment Group `G`'s `sim-clock` reaches $G_{\text{end}}$ (collision with an already-simulated later segment), `character-registry` and `sim-lifecycle` **atomically seal** the active segment (`end_sim = G_end`, `status = SEALED`, `seal_reason = HIT_NEXT_SEGMENT`), emit `character.segment.sealed`, automatically transition $C$'s participation in Group `G` from `LIVE_PRIMARY` $\to$ **`REPLAY_IMMUTABLE`** (continuing seamlessly into the already-simulated later segment without overwriting a single historical row!), and evaluate lifespan completion ($U(C) = \emptyset \land \text{reached\_death} \implies$ `life_simulation_status = COMPLETED`).
- **Life Completion Rule (`life_simulation_status == COMPLETED`):**
  A character transitions irreversibly to `life_simulation_status = COMPLETED` in **exactly three cases**:
  1. **`PRENATAL_LOSS`:** `date_of_birth IS NULL` and `lifecycle_state == DECEASED` (no living gaps exist; `post_death_gap_decision = NOT_APPLICABLE`).
  2. **`FULL_LIFESPAN_SIMULATED`:** A simulated segment reaches `date_of_death` (`reached_death = true`) **and** zero unsimulated gaps remain ($U(C) = \emptyset$; `post_death_gap_decision = NOT_APPLICABLE` if no gaps remained at death, or `ALLOW_GAP_SIMULATION` once the final remaining gap finishes simulating).
  3. **`POST_DEATH_PLAYER_LOCKED`:** A simulated segment reached `date_of_death` while $U(C) \neq \emptyset$, and the owning Player explicitly entered the irreversible decision **`LOCK_LIFE_FINAL`** (see §2 below).

---

### 2. Irreversible Player Post-Death Gap Decision (`post_death_gap_decision`) & Attention Dialog UX

Whenever a character hits natural mortality (`date_of_death`, `reached_death = true`) during a simulated Group while **one or more unsimulated gaps remain earlier in `[date_of_birth, date_of_death)` ($U(C) \neq \emptyset$)**:

1. **Immediate Mortality Lock & Deferred Choice State (`PENDING`):**
   - `date_of_death` and `natural_cause_category` seal permanently immutable on `character_registry.characters`.
   - `characters.post_death_gap_decision` transitions from `NOT_APPLICABLE` $\to$ **`PENDING`** (keeping `life_simulation_status = 'LIVE_SIMULATING'`).
   - **No Immediate Pressure:** The owning Player does **not** have to decide immediately. They may close/dismiss the prompt, inspect their character's timeline, continue playing other characters, or come back days/weeks later to enter their decision.
   - **Safe Gap Hold While `PENDING`:** While `post_death_gap_decision == PENDING`, **new `LIVE_PRIMARY` gap simulations inside $U(C)$ and new `PLAYER_STANDALONE` runs inside $U(C)$ are held (`codes.FailedPrecondition` / `POST_DEATH_DECISION_PENDING`)** so the character's unsimulated gaps are neither accidentally mutated nor prematurely lost before the Player explicitly chooses. Viewing `/sheets/:id`, `/sheets/:id/timeline`, `/sheets/:id/lineage`, and participating in `REPLAY_IMMUTABLE` mode strictly inside already-simulated segments $S(C)$ remain permitted while `PENDING`.
2. **Two Mutually Exclusive, Permanently Irreversible Player Choices (`RecordPostDeathGapDecision`):**
   - **`LOCK_LIFE_FINAL` — Lock Life Permanently (No Gap Simulation):**
     - Immediately and irreversibly transitions `life_simulation_status` $\to$ **`COMPLETED`** (`completion_reason = POST_DEATH_PLAYER_LOCKED`), even though $U(C) \neq \emptyset$.
     - Permanently closes all unsimulated gaps in $U(C)$ against any future `LIVE_PRIMARY` Group simulation or `PLAYER_STANDALONE` run (`POST_DEATH_LIFE_LOCKED`).
     - Already-simulated segments $S(C)$ remain permanently queryable and replayable in `REPLAY_IMMUTABLE` mode (preserving lineage trees and Group history).
     - Emits `character.post_death_decision.recorded` and `character.life.completed`.
   - **`ALLOW_GAP_SIMULATION` — Accept Known Date of Death & Simulate Remaining Gaps Later:**
     - Records the owning Player's explicit acknowledgment that they know the character's immutable `date_of_death` and choose to leave the unsimulated gaps $U(C)$ open for future play.
     - Unlocks all remaining gaps in $U(C)$ for future `LIVE_PRIMARY` Group entries (auto-clamping at subsequent segment boundaries / locked `date_of_death`) and eligible fixed-`T_sim` `PLAYER_STANDALONE` runs (`projected_birth_date < date_of_death`).
     - `date_of_death` and `natural_cause_category` remain permanently immutable (`sim-mortality` never recalculates them during gap simulations).
     - Once all remaining gaps are eventually simulated ($U(C) = \emptyset$), `life_simulation_status` seals automatically to `COMPLETED` (`completion_reason = FULL_LIFESPAN_SIMULATED`).
     - Emits `character.post_death_decision.recorded`.

```mermaid
stateDiagram-v2
    [*] --> NOT_APPLICABLE : Character born or generated (LIVE_SIMULATING)

    NOT_APPLICABLE --> NOT_APPLICABLE : Prenatal loss OR reaches date_of_death with U(C) == empty -> life_simulation_status = COMPLETED
    NOT_APPLICABLE --> PENDING : Reaches date_of_death while unsimulated gaps U(C) != empty (date_of_death locked - gap starts held)

    PENDING --> LOCK_LIFE_FINAL : Owning Player confirms irreversible LOCK_LIFE_FINAL via Attention Dialog -> life_simulation_status = COMPLETED (gaps permanently closed)
    PENDING --> ALLOW_GAP_SIMULATION : Owning Player confirms irreversible ALLOW_GAP_SIMULATION via Attention Dialog -> gaps unlocked - auto-COMPLETED once U(C) == empty

    LOCK_LIFE_FINAL --> [*] : Permanently Sealed (DB Trigger + gRPC Reject Any Change)
    ALLOW_GAP_SIMULATION --> [*] : Permanently Sealed (DB Trigger + gRPC Reject Any Change)
```

3. **Multi-Layer Irreversibility, Authorization & Edge-Case Rules:**
   - **Database Layer (`character_registry.characters`):**
     - Additive columns: `post_death_gap_decision TEXT NOT NULL DEFAULT 'NOT_APPLICABLE' CHECK (post_death_gap_decision IN ('NOT_APPLICABLE','PENDING','LOCK_LIFE_FINAL','ALLOW_GAP_SIMULATION'))`, `post_death_gap_decision_at TIMESTAMPTZ`, `post_death_gap_decision_by_user_id UUID` (logical ref $\to$ `user_admin.users.id`).
     - Table `CHECK` constraints enforce timestamp/actor presence iff decided (`LOCK_LIFE_FINAL` | `ALLOW_GAP_SIMULATION`) and `post_death_gap_decision <> 'LOCK_LIFE_FINAL' OR life_simulation_status = 'COMPLETED'`.
     - `BEFORE UPDATE` trigger `fn_characters_protect_immutability` **permanently blocks any change** to `post_death_gap_decision`, `post_death_gap_decision_at`, or `post_death_gap_decision_by_user_id` once `OLD.post_death_gap_decision IN ('LOCK_LIFE_FINAL','ALLOW_GAP_SIMULATION')`—even from a `GAME_MASTER`, `SYSTEM_ADMIN`, or after an ownership transfer.
   - **Owning-Player Exclusivity (`user-admin` + `character-registry`):**
     - `CharacterRegistryService.RecordPostDeathGapDecision` acquires `SELECT ... FOR UPDATE`, verifies `character.owner_user_id == actor_user_id` (`PLAYER` or `GAME_MASTER` personal roster), verifies `acknowledged_irreversible == true`, verifies `post_death_gap_decision == PENDING`, records an audited entry (non-PII `character_uuid`, `actor_user_id`, chosen enum, timestamp), and publishes `character.post_death_decision.recorded` via transactional outbox.
     - Other Players, managing GMs of Player-owned characters, `SCIENTIST`, and `SYSTEM_ADMIN` receive `codes.PermissionDenied`.
   - **Unowned NPCs & `CHARACTER_TRANSFER` Edge Cases:**
     - If an **unowned NPC** (`owner_user_id IS NULL`) reaches `date_of_death` with $U(C) \neq \emptyset$, `post_death_gap_decision` enters `PENDING`; no Game Master may unilaterally record a Player's irreversible lock decision. If a Player later claims permanent ownership (`NPC_OWNERSHIP_CLAIM`), the new owning Player makes the decision.
     - If a Player-owned character is transferred via `CHARACTER_TRANSFER` while `PENDING`, the recipient Player inherits the `PENDING` choice (surfaced clearly in the Transfer Center preview!). If transferred **after** a decision was already recorded, the permanently sealed decision (`LOCK_LIFE_FINAL` or `ALLOW_GAP_SIMULATION`) is preserved verbatim and never reset.
4. **Mandatory Attention Confirmation Dialog UI/UX (`frontend-sheets`, `P2-66` & `P2-67`):**
   - Served strictly behind `frontend-gateway`'s default-deny login wall (`Cache-Control: private, no-store`, strict zero-`unsafe-inline` CSP, CSRF protected).
   - **Non-Blocking Reminder Banner (`/sheets/:id` & `/sheets/:id/timeline`):** Whenever `post_death_gap_decision == PENDING`, renders a prominent, dismissible-for-session notice: *"Life End Reached (`<date_of_death>`) — `<N>` Unsimulated Life Gap(s) Remaining. Choose whether to lock this character's life permanently or keep earlier gaps open for future simulation. You do not need to decide right now, but once entered your decision is permanent."*
   - **Two-Step Attention Confirmation Dialog (`GET /sheets/:id/timeline/post-death-decision/confirm?decision=...` $\to$ `POST /sheets/:id/timeline/post-death-decision`):**
     - Clicking either option **never** mutates state directly; it opens a high-contrast accessible **Attention Dialog** (`role="alertdialog"`, `aria-modal="true"`, `aria-labelledby`, `aria-describedby`, delivered via pure-Go HTMX modal swap with progressive-enhancement full-page fallback and zero inline JavaScript) displaying:
       1. A clear visual **Attention / Warning** header and icon,
       2. The exact selected choice (**Lock Life Permanently — Close All Remaining Gaps** vs. **Accept Known Date of Death — Keep Remaining Gaps Open**),
       3. The exact list/count of affected unsimulated gap intervals (e.g., `2000–2020`, `2024–2035`) and locked `date_of_death`,
       4. A bold, unambiguous irreversibility notice: **"Attention: This decision is permanent and cannot be undone by you, a Game Master, or a System Administrator."**,
       5. A mandatory explicit acknowledgment checkbox (`name="acknowledged_irreversible"`, HTML `required` AND validated server-side): *"I understand that this decision is permanent and irreversible."*,
       6. Distinct **Confirm Irreversible Decision** (warning-styled submit button) and **Cancel / Decide Later** (safe default-focus return action).

---

### 3. Three-Regime `GetCharacterStateAtSimTick` & Pure Deterministic Gap Projection

Every call to `CharacterRegistryService.GetCharacterStateAtSimTick(character_id, sim_tick, viewer_context)` classifies `sim_tick` into one of **three mutually exclusive regimes**:

| Regime | Condition on `sim_tick` | `is_immutable_replay` | `is_projected_unsimulated` | State Reconstruction Source & Write Rules |
| :--- | :--- | :---: | :---: | :--- |
| **1. Simulated Segment Replay** | `sim_tick` $\in S(C)$ | `true` | `false` | Reconstruct canonical state from `character_attribute_history` with §2.8.3 pregnancy-window precedence (`pregnancy_id = P.id` inside `[started_at_sim, recovery_end_sim]`), monotonic `rh_sensitized`, and logical `menstruation_cycles` supersession. Manual edits forbidden; allow-listed reappearance-pregnancy writes only. |
| **2. Active `LIVE_PRIMARY` Frontier** | `sim_tick` $\in U(C)$ inside Group `G`'s active `LIVE_PRIMARY` segment | `false` | `false` | Standard mutable `LIVE_PRIMARY` simulation (appending new rows to `character_attribute_history` and advancing the active segment's `end_sim` up to look-ahead clamp $G_{\text{end}}$). |
| **3. Unsimulated Gap Pure Projection** | `sim_tick` $\in U(C)$ outside active `LIVE_PRIMARY` *(e.g. `PLAYER_STANDALONE`, sheet preview, pre-entry check)* | `true` *(read-only view)* | **`true`** | **Pure, zero-write deterministic projection** computed strictly from immutable `character_genomes` + `date_of_birth` + sealed milestones (`date_of_first_menstruation`, `date_of_first_ovulation`, `climacterium_date`, `date_of_first_fertility`, `desire_genetic_temperament`, `breast_profiles` genetic loci) + versioned `ML-DSA-65`-signed read-only SQLite curves (`desire_reference_curves.sqlite`, `mammary_reference_curves.sqlite`, `health_mortality_curves.sqlite`) + any recorded `pregnancies` overlapping `sim_tick` + monotonic `rh_sensitized` from resolved prior pregnancies. **Zero writes** to `character_attribute_history` or `character_simulated_segments`. |

- **`REALISTIC_FOG` Era-Consistent Death Masking:** When a character is viewed or played in an earlier active era ($T_{\text{sim}} < \text{date\_of\_death}$) under `GROUP.simulation_config.discovery_mode == REALISTIC_FOG`, `sheet-aggregator` masks witnessed `date_of_death` and `natural_cause_category` on the active in-era sheet (rendering the character alive at $T_{\text{sim}}$), while displaying the full witnessed `date_of_death`, segments, gaps, and any pending post-death decision banner strictly on the owning Player's Life Timeline (`/sheets/:id/timeline`) or under `CLINICAL_TRANSPARENT`.

---

### 4. Fixed-`T_sim` Non-Aging `PLAYER_STANDALONE` Simulation & Pregnancy-Only Overlay

`PLAYER_STANDALONE` (`scope = PLAYER_STANDALONE`, `group_id = NULL`) executes **strictly at the Player-chosen fixed timestamp `T_sim`** without running a `sim-clock` or aging either character:

1. **Strict Pre-Flight Gate (`ValidateSimulationPairAndTimelines`):** Under canonical-UUID-ordered `SELECT ... FOR UPDATE` row locks on `(male_character_id, female_character_id)`, verifies every §2.10 rule plus `ADR-0027` timeline guards:
   - Strictly **2 distinct characters (`1 MALE + 1 FEMALE`)**, both **adults (`>= 18` simulated years at `T_sim`)**, mutually owned by `actor_user_id` (`PLAYER` or `GAME_MASTER` personal roster; `SCIENTIST` & `SYSTEM_ADMIN` strictly denied).
   - Neither character is currently in any non-`ARCHIVED` Group (zero active `group_character_participations` and zero active `group_memberships` selections).
   - **Post-Death Decision & Lock Guard (Both Characters):** Neither character has `post_death_gap_decision == PENDING` (`POST_DEATH_DECISION_PENDING`) nor `life_simulation_status == COMPLETED` (`POST_DEATH_LIFE_LOCKED` / `LIFE_COMPLETED`). *(If a character witnessed `date_of_death` earlier with gaps remaining, `PLAYER_STANDALONE` in a gap requires the Player to have explicitly entered `ALLOW_GAP_SIMULATION`.)*
   - **`T_sim` Strictly Outside ALL Group Timelines & Simulated Segments:** For both characters, `T_sim` lies strictly outside every `[entry_sim_date, exit_sim_date]` Group participation interval and every `[start_sim, end_sim)` `character_simulated_segments` interval.
   - **Female Gestation/Recovery Non-Overlap & Locked-Death Bound:** Projected `[T_sim, projected_recovery_end_sim]` must not overlap any recorded Group membership timeline, any recorded `character_simulated_segments` row, or any existing `pregnancies` `[started_at_sim, recovery_end_sim]` of `female_character_id`; if `female.date_of_death` is already locked, `projected_birth_date < female.date_of_death`.
   - **Simultaneous Liveness, Biological Fertility & Desire Readiness at Fixed `T_sim`:** Reconstructed via Regime 3 pure deterministic projection (without mutating baseline history or advancing age!).
2. **Two-State Non-Aging Execution Semantics:**
   - **Case A — `outcome = NO_CONCEPTION`:** Writes strictly `simulation_runs`, `ejaculation_records` (for short-interval decay & refractory tracking), and standalone Desire Point/refractory checkpoint. **Zero** `character_simulated_segments` rows, **zero** `character_attribute_history` aging rows, **zero** `simulated_until_sim` advance.
   - **Case B — `outcome = CONCEIVED`:** Still **zero** aging of either parent, **zero** `character_simulated_segments` rows, and **zero** `simulated_until_sim` advance! Records `pregnancies` (`group_id = NULL`, `is_reappearance_pregnancy = false`, `[T_sim, recovery_end_sim]`), appends deterministic **pregnancy-scoped maternal overlay rows** (`pregnancy_id = P.id`, `source_group_id = NULL`, `change_source = STANDALONE_GESTATION | STANDALONE_PRENATAL_LOSS`) strictly inside `[T_sim, recovery_end_sim]` (plus monotonic `rh_sensitized` if triggered), and creates the live-born offspring directly owned by the mutual-parent Player (`origin_group_id = NULL`, `owner_user_id = actor_user_id`)—or handles `PRENATAL_LOSS` identically to §2.6. Non-pregnancy baseline periods before `T_sim` and after `recovery_end_sim` remain **unsimulated gaps** cleanly available for future `LIVE_PRIMARY` Group simulation, while any future Group whose clock passes through `[T_sim, recovery_end_sim]` seamlessly observes the recorded standalone pregnancy via Pregnancy-Window Precedence!

---

### 5. PostgreSQL 19+ Schema Extension (`character_registry.*` — 31 Tables) & Additive `libs/proto v0.2.8` Contracts

1. **Additive Migration (`000002_character_simulated_segments.sql`, Implemented in `P2-73`):**
   - **New Level-1 Table `character_registry.character_simulated_segments` (31st table in `character_registry.*`, 122nd table platform-wide):**
     - `id UUID PRIMARY KEY DEFAULT uuidv7()`
     - `character_id UUID NOT NULL REFERENCES character_registry.characters(id)`
     - `group_id UUID NOT NULL` *(logical ref $\to$ `user_admin.groups.id`; strictly `GROUP` runs only — `PLAYER_STANDALONE` never inserts here)*
     - `start_sim TIMESTAMPTZ NOT NULL`
     - `end_sim TIMESTAMPTZ NOT NULL` (`CHECK (end_sim > start_sim)`)
     - `status TEXT NOT NULL CHECK (status IN ('ACTIVE','SEALED'))`
     - `seal_reason TEXT CHECK (seal_reason IS NULL OR seal_reason IN ('GROUP_ARCHIVED','CHARACTER_DEPARTED','HIT_NEXT_SEGMENT','REACHED_DEATH'))`
     - `reached_death BOOLEAN NOT NULL DEFAULT false`
     - `service_version TEXT NOT NULL`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `sealed_at TIMESTAMPTZ`
     - **Constraints & Triggers:**
       - `EXCLUDE USING gist (character_id WITH =, tstzrange(start_sim, end_sim, '[)') WITH &&)` (requires existing `btree_gist` extension — mathematically forbids overlapping simulated segments)
       - `UNIQUE (character_id) WHERE status = 'ACTIVE'` (enforces single active `LIVE_PRIMARY` writer)
       - `CHECK ((status = 'ACTIVE' AND sealed_at IS NULL AND seal_reason IS NULL AND reached_death = false) OR (status = 'SEALED' AND sealed_at IS NOT NULL AND seal_reason IS NOT NULL))`
       - `REVOKE DELETE ON character_registry.character_simulated_segments FROM character_registry_app;`
       - `BEFORE UPDATE` trigger forbidding any modification once `OLD.status = 'SEALED'` and preventing `end_sim` regression while `ACTIVE`.
   - **Additive Columns & Trigger Update on `character_registry.characters`:**
     - `post_death_gap_decision TEXT NOT NULL DEFAULT 'NOT_APPLICABLE' CHECK (post_death_gap_decision IN ('NOT_APPLICABLE','PENDING','LOCK_LIFE_FINAL','ALLOW_GAP_SIMULATION'))`
     - `post_death_gap_decision_at TIMESTAMPTZ`
     - `post_death_gap_decision_by_user_id UUID`
     - `CHECK` constraints enforcing decision-metadata consistency and `post_death_gap_decision <> 'LOCK_LIFE_FINAL' OR life_simulation_status = 'COMPLETED'`.
     - Updated `fn_characters_protect_immutability` trigger sealing `post_death_gap_decision*` permanently once decided (`LOCK_LIFE_FINAL` | `ALLOW_GAP_SIMULATION`).
   - **Additive `change_source` Values on `character_registry.character_attribute_history`:**
     - Add `'STANDALONE_GESTATION'` and `'STANDALONE_PRENATAL_LOSS'` to the `change_source` `CHECK` constraint (`pregnancy_id IS NOT NULL AND source_group_id IS NULL`).
   - **Idempotent Backfill:** Any pre-existing `character_registry.characters` rows with non-null `date_of_birth` and `simulated_until_sim > date_of_birth` backfill a matching `SEALED` initial segment cleanly inside migration `000002`.
2. **Additive `libs/proto v0.2.8` Contracts (Zero Breaking Changes — `buf breaking` Clean):**
   - `types.proto`:
     - Enum `PostDeathGapDecision` (`POST_DEATH_GAP_DECISION_UNSPECIFIED = 0`, `NOT_APPLICABLE = 1`, `PENDING = 2`, `LOCK_LIFE_FINAL = 3`, `ALLOW_GAP_SIMULATION = 4`), `SegmentStatus`, `SegmentSealReason`, `LifeCompletionReason`.
     - Additive field `PostDeathGapDecision post_death_gap_decision = 17` on `CharacterIdentity` *(fields `1..16` already assigned)*.
     - Additive field `bool is_projected_unsimulated = 23` on `CharacterStateSnapshot` *(fields `1..22` already assigned)*.
     - Additive enum values `HISTORY_CHANGE_SOURCE_STANDALONE_GESTATION = 12` and `HISTORY_CHANGE_SOURCE_STANDALONE_PRENATAL_LOSS = 13` on `HistoryChangeSource` *(values `0..11` already assigned)*.
     - Messages `LifeSegment`, `LifeGap`.
   - `registry.proto`:
     - `rpc GetCharacterLifeTimeline(GetCharacterLifeTimelineRequest) returns (GetCharacterLifeTimelineResponse)` (returns `segments[]`, `gaps[]`, `is_fractioned`, `life_simulation_status`, `post_death_gap_decision`, `post_death_gap_decision_at`, `date_of_birth`, masked/unmasked `date_of_death`, and next look-ahead clamp).
     - `rpc RecordPostDeathGapDecision(RecordPostDeathGapDecisionRequest) returns (RecordPostDeathGapDecisionResponse)` (accepts `actor`, `character_id`, `decision` [`LOCK_LIFE_FINAL` | `ALLOW_GAP_SIMULATION`], `acknowledged_irreversible = true`).
   - `events.proto` (on stream `SIMULATION_LIFECYCLE`):
     - `CharacterSegmentSealedEvent` (`character.segment.sealed`).
     - `CharacterPostDeathDecisionRecordedEvent` (`character.post_death_decision.recorded`).
     - Additive `LifeCompletionReason completion_reason = 9` on `CharacterLifeCompletedEvent`.

---

### 6. Risks & Adopted Mitigations

All five architectural risks identified during design plus post-death irreversible-decision UX safety are formally mitigated as normative requirements across Phases 2–4:

| # | Risk | Concrete Mitigation Adopted | Owning Component(s) |
| :-: | :--- | :--- | :--- |
| **1** | **Timeline Discontinuity / Biological Paradox Across Fractioned Segments** *(e.g., non-pregnant in 2040–2050, later conceiving at 2039.8 inside a 2030–2040 gap)* | **(a)** Look-ahead boundary clamping automatically transitions `LIVE_PRIMARY` $\to$ `REPLAY_IMMUTABLE` the moment `sim-clock` reaches the next segment's `start_sim` ($G_{\text{end}}$) without overwriting future history. **(b)** `ValidateFemaleBiologicalWindow` & `pregnancies` GiST exclusion check the entire lifespan (past and future pregnancies). **(c)** Any gap-initiated gestation whose tail crosses into a non-pregnant already-simulated future segment reconciles cleanly via §2.8.3 Pregnancy-Window Precedence (`pregnancy_id` precedence inside `[started_at_sim, recovery_end_sim]`, converging back to sealed baseline at `recovery_end_sim`). **(d)** Monotonic `rh_sensitized` and sealed milestones (`menarche`, `climacterium`, `date_of_death`) carry consistently across all segments. | `character-registry` (`P2-73`), `sim-lifecycle`, `sim-gestation`, `sim-conception` (Phase 3–4) |
| **2** | **`date_of_death` Spoiler & Early-Death Dilemma When Playing Late Before Early** | **(a)** Under `REALISTIC_FOG`, `sheet-aggregator` masks witnessed `date_of_death` and `natural_cause_category` on active earlier-era character sheets while showing them on the owning Player's Life Timeline (`/sheets/:id/timeline`). **(b)** Hitting `date_of_death` with $U(C) \neq \emptyset$ enters **`post_death_gap_decision = PENDING`** (holding new gap starts without forcing immediate choice) until the owning Player enters an **irreversible decision** (`LOCK_LIFE_FINAL` vs. `ALLOW_GAP_SIMULATION`) guarded by an accessible **Attention Confirmation Dialog** + DB trigger. **(c)** Under `ALLOW_GAP_SIMULATION`, `sim-mortality` never recalculates locked `date_of_death`. | `character-registry` (`P2-73`), `sheet-aggregator` (`P2-63`), `frontend-sheets` (`P2-66`, `P2-67`), `sim-mortality` (Phase 4) |
| **3** | **`PLAYER_STANDALONE` Conception vs. Non-Aging Invariant** | Explicitly separate `NO_CONCEPTION` (pure point-in-time run; zero segments, zero aging) from `CONCEIVED` (still zero parent aging & zero `character_simulated_segments`; writes strictly a `pregnancies` reservation + deterministic `STANDALONE_GESTATION`/`STANDALONE_PRENATAL_LOSS` maternal overlay across `[T_sim, recovery_end_sim]` + direct mutual-parent child ownership `origin_group_id = NULL`, leaving surrounding non-pregnancy eras cleanly unsimulated). Reject standalone runs when `post_death_gap_decision == PENDING` or `life_simulation_status == COMPLETED`. | `character-registry` (`P2-73`), `sim-roleplay`, `sim-conception`, `sim-gestation` (Phase 3–4) |
| **4** | **`economy-service` (`ADR-0026`) Double-Billing / Retconning Across Non-Chronological Segments & Standalone Births** | **(a)** Key `SIM_MONTHLY_INCOME` and recurring drug renewals strictly per `(character_id, group_id, sim_year_month)` rather than assuming monotonic `last_settled_sim` across different Groups; fixed-`T_sim` `PLAYER_STANDALONE` runs never trigger monthly income or monthly auto-renewals (single-encounter consumables deduct normally). **(b)** Track `economy.child_support_obligations` per `(obligation_id, sim_year_month)` with a hard lifetime ceiling of **`<= 216` simulated months** (18 years), settling strictly for simulated months actively advanced in a Group (zero double-charging on `REPLAY_IMMUTABLE` replays; zero retroactive 18-year lump-sum drain on `PLAYER_STANDALONE` births). **(c)** Guard `ESTATE_INHERITANCE` with a strict once-per-character idempotency key (`UNIQUE (deceased_character_id)`) the first time `date_of_death` is reached. | `economy-service` (Phase 3–4), [`ADR-0026`](ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md) |
| **5** | **`stats-*` (`ADR-0015`) Longitudinal & Survival Denominator Distortion** | Record `timeline_completeness_status` (`CONTINUOUS_SINGLE_RUN` \| `FRACTIONED_MULTI_SEGMENT` \| `PARTIAL_LOCKED_AT_DEATH` \| `UNSIMULATED_GAP_STANDALONE`) and `total_simulated_days` interval-censoring exposure on `stats.cohort_subjects` / `stats.reproduction_events` (documented as **Confounder #8** in [`docs/BIOLOGY_SCIENTIST_GUIDE.md` §4.2](../BIOLOGY_SCIENTIST_GUIDE.md#42-controlling-simulation-confounders--stratification-discipline)). `stats-demographics` excludes fractioned/partially locked lifespans from unconditional birth-to-death Kaplan-Meier `e_0` life tables unless explicitly stratified. | `stats-ingestor`, `stats-demographics`, `stats-reproduction` (Phase 4) |
| **6** | **Accidental Irreversible Lockout or Unauthorized Override of `post_death_gap_decision`** | **(a)** Non-blocking deferred prompt prevents rushed decisions at death. **(b)** Mandatory two-step pure-Go HTMX **Attention Confirmation Dialog** (`role="alertdialog"`, bold irreversibility warning, required `acknowledged_irreversible` checkbox verified server-side, safe Cancel/Decide-Later default). **(c)** PostgreSQL `BEFORE UPDATE` immutability trigger + `owner_user_id == actor_user_id` RBAC prevents reversal or unauthorized overrides by GMs, other Players, `SCIENTIST`, or `SYSTEM_ADMIN`, and preserves sealed decisions across `CHARACTER_TRANSFER`. | `character-registry` (`P2-73`), `frontend-sheets` (`P2-66`, `P2-67`), `frontend-gm` (`P2-68`) |

---

## Options Considered

| Option | Description | Evaluation |
| :--- | :--- | :--- |
| **1. Persisted Interval Set (`character_simulated_segments` + GiST) + Derived `simulated_until_sim` Mirror + Pure Gap Projection + Irreversible Player Post-Death Decision** | Track disjoint simulated intervals explicitly in `character_registry.*`, keep `simulated_until_sim` as a derived `MAX(end_sim)` compatibility mirror, keep `PLAYER_STANDALONE` fixed-`T_sim` non-aging with pregnancy-only overlays, and require an explicit irreversible Player decision (`LOCK_LIFE_FINAL` vs. `ALLOW_GAP_SIMULATION`) with an Attention Dialog when hitting `date_of_death` with remaining gaps. | **Selected.** Mathematically exact, zero breaking changes to Phase 2 Waves `2A`–`2B`, preserves `REPLAY_IMMUTABLE` and `PLAYER_STANDALONE` non-aging purity, maximizes Player agency without forced immediate decisions, and enforces irreversibility at DB, gRPC, and UI layers. |
| **2. Keep Single High-Water-Mark `simulated_until_sim` & Forbid Non-Chronological Play** | Force characters to only ever join Groups chronologically after `simulated_until_sim`. | **Rejected.** Severely restricts multi-Group RPG campaigns running in different eras and makes it impossible to play an earlier chapter of a character's life after visiting a later Group. |
| **3. Auto-Lock `COMPLETED` Immediately Upon Hitting `date_of_death` (Even With Unsimulated Gaps)** | Automatically seal all earlier unsimulated gaps forever the instant a later Group reaches `date_of_death`. | **Rejected.** Removes Player agency for Players who explicitly want to play prequel chapters inside earlier unsimulated gaps despite knowing the character's eventual date of death. |
| **4. Auto-Open Gaps Without Asking or Allow Reversible Toggling** | Silently leave gaps open forever or allow Players to flip freely between locked and unlocked. | **Rejected.** Surprises Players who want death to permanently finalize a character's story, and allowing reversible toggling invites confusion, inconsistent `COMPLETED` audit/gamification events (`character.life.completed`), and timeline-seal churn. |
| **5. Allow `PLAYER_STANDALONE` to Advance Character Age & Write `LIVE_PRIMARY` Segments** | Let standalone off-group runs advance `simulated_until_sim` and write simulated life segments without a Group `sim-clock`. | **Rejected.** Violates the core invariant that `PLAYER_STANDALONE` runs strictly at fixed `T_sim` without aging either character, creates synthetic un-clocked gap fragments, and conflicts with Group-driven lifecycle and economy schedules. |

---

## Phased Rollout Plan (Zero Rework on Signed-Off Waves `2A`–`2B`)

All documentation and roadmap updates land first; **code implementation starts strictly with `P2-73`** and flows cleanly through Phases 2–4:

1. **Phase 2 — `P2-73` (Wave 2C/2D Boundary, Two-PR `GOWORK=off` Workflow):**
   - *PR 1 (`libs/proto v0.2.8`):* Add additive `character/v1` messages, enums, RPCs (`GetCharacterLifeTimeline`, `RecordPostDeathGapDecision`), and events (`character.segment.sealed`, `character.post_death_decision.recorded`); pass `make proto-lint`, `make proto-breaking`, `make proto-gen-check`, `make check`, `make qodana`, and tag `libs/proto/v0.2.8`.
   - *PR 2 (`services/character-registry v0.2.0`):* Pin `libs/proto v0.2.8`, ship `000002_character_simulated_segments.sql`, implement interval-set ledger, 3-regime `GetCharacterStateAtSimTick`, pure deterministic gap projection, `GetCharacterLifeTimeline`, `RecordPostDeathGapDecision` (with irreversibility & RBAC guards), updated `ValidateSimulationPairAndTimelines` (holding `PENDING`, rejecting `LOCK_LIFE_FINAL`/`COMPLETED`, non-aging fixed-`T_sim` rules), and Testcontainers integration tests (`70.0%–90.0%` service statement coverage via `make test-cover`).
2. **Phase 2 — Open Waves `2D`–`2E` (`P2-63`, `P2-66`, `P2-67`, `P2-68`, `P2-71`):**
   - `sheet-aggregator` (`P2-63`): consume `is_projected_unsimulated`, subscribe to `character.segment.sealed` & `character.post_death_decision.recorded`, mask witnessed `date_of_death` under `REALISTIC_FOG` in earlier active eras.
   - `frontend-sheets` (`P2-66`, `P2-67`): render Life Timeline Strip, `"Projected (Unsimulated Era)"` badge, `/sheets/:id/timeline`, non-blocking **"Life End Reached — Irreversible Choice Pending"** banner, two-step accessible **Attention Confirmation Dialog** (`/sheets/:id/timeline/post-death-decision/confirm`), and non-aging fixed-`T_sim` `PLAYER_STANDALONE` gap picker.
   - `frontend-gm` (`P2-68`): display entry mode (`LIVE_PRIMARY` vs. `REPLAY_IMMUTABLE`) + next-segment look-ahead boundary $G_{\text{end}}$; enforce zero GM override of Player `post_death_gap_decision`.
   - Phase 2 E2E Gate (`P2-71`): verify fractioned segments, fixed-`T_sim` non-aging standalone validation, and irreversible post-death gap decision + attention dialog end-to-end.
3. **Phase 3 (`sim-*` & `economy-service`):**
   - `sim-clock`, `sim-roleplay`, `sim-conception`, `sim-dna`: enforce look-ahead segment boundary auto-clamping (`LIVE_PRIMARY` $\to$ `REPLAY_IMMUTABLE`), fixed-`T_sim` non-aging standalone execution, and standalone pregnancy-only overlay writes.
   - `economy-service`: key `SIM_MONTHLY_INCOME` & recurring drug renewals by `(character_id, group_id, sim_year_month)` and enforce once-per-character `ESTATE_INHERITANCE`.
4. **Phase 4 (`sim-gestation`, `sim-health`, `sim-mortality`, `sim-lifecycle`, `economy-service`, `stats-*`, Handbooks):**
   - `sim-mortality` skips recalculation whenever `date_of_death` is already locked; `sim-lifecycle` seals segments & triggers `PENDING` vs. `COMPLETED` on death; `economy-service` enforces bounded `<= 216`-month child support across fractioned lifespans; `stats-ingestor`/`stats-demographics` persist `timeline_completeness_status` & interval-censoring exposure; Player (`#37`) & GM (`#40`) Handbooks document fractioned timelines and the irreversible post-death choice.

---

## Consequences

### Positive
- Characters can live authentic multi-era lives across non-chronological Groups with mathematically enforced non-overlapping simulated segments (`EXCLUDE USING gist`) and seamless automatic `LIVE_PRIMARY` $\to$ `REPLAY_IMMUTABLE` transitions at segment boundaries.
- `PLAYER_STANDALONE` off-group simulations remain 100% fixed-`T_sim` and non-aging, eliminating the historical contradiction in `docs/Concept.md` §2.10.2 while keeping standalone conceptions biologically consistent across future Groups.
- Players gain full agency when a character hits `date_of_death` with unsimulated earlier gaps remaining—without pressure to decide immediately, yet protected against accidental irreversible choices by an explicit accessible Attention Dialog and database-enforced finality.
- Economic ledgers (`ADR-0026`) and biological research statistics (`ADR-0015`) remain free of double-billing, lump-sum shocks, and unstratified censoring bias.

### Trade-offs & Operational Notes
- Adds one additional Level-1 PostgreSQL 19+ table (`character_registry.character_simulated_segments`, bringing `character_registry.*` to **31 tables** and the full platform to **122 tables** across 9 schemas) reusing the existing `btree_gist` extension.
- Requires one additive SemVer release of `libs/proto` (`v0.2.8`) and one minor upgrade of `services/character-registry` (`v0.2.0`) during `P2-73`, strictly following the two-PR `GOWORK=off` workflow before Wave `2D` (`P2-63` `sheet-aggregator`) begins.
- Pure deterministic gap projections (Regime 3) must draw strictly from immutable genetic/milestone facts and versioned signed SQLite curves so projected values remain byte-identical across repeated reads without mutating the append-only attribute ledger.
