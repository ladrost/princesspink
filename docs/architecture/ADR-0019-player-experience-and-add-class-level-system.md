# ADR-0019: Player Experience & AD&D-Inspired Class Level System

- **Status:** Accepted
- **Date:** 2026-12-01
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/Concept.md`](../Concept.md), [`docs/ROADMAP.md`](../ROADMAP.md), [`README.md`](../../README.md), [`AGENTS.md`](../../AGENTS.md), [`SECURITY.md`](../../SECURITY.md), [`CONTRIBUTING.md`](../../CONTRIBUTING.md), [`ADR-0001`](ADR-0001-minimum-postgresql-version.md), [`ADR-0003`](ADR-0003-shared-logging-library.md), [`ADR-0004`](ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0007`](ADR-0007-shared-uuid-utilities.md), [`ADR-0010`](ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0011`](ADR-0011-go-as-sole-programming-language.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0015`](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0020`](ADR-0020-character-desire-points-and-biological-recovery.md), [`ADR-0021`](ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md)

---

## Context

PrincessPink presents a scientific, population-level simulation of human reproduction and multi-generational lineage through a pen-and-paper RPG interface inspired by classic **Advanced Dungeons & Dragons (AD&D)**. While the domain already defines six AD&D-style biological reproduction attributes (`FER`, `CON`, `VIT`, `HOR`, `REC`, `COM`), deterministic `d20` tabletop checks, `CHARACTER_MILESTONE` badges, a `GENETIC_CODEX_ENTRY` journal, `GROUP_CHALLENGE` objectives, and post-campaign Dynasty Almanacs (`docs/Concept.md` §2.4 & §2.9), it lacked a cohesive **Experience (XP) and Level Progression System** similar to AD&D class levels that gives playing and simulating a tangible, long-term reward.

Designing an experience level system for PrincessPink requires explicitly evaluating and deciding a foundational architectural question (GitHub Issue [`#67`](https://github.com/ladrost/princesspink/issues/67)):

> **Should experience points and AD&D-style class levels belong to Players (user accounts) or to Characters (simulated human individuals)—or both?**

This choice directly determines bounded-context ownership (`gamification.*` vs. `character_registry.*` vs. `user_admin.*`), unblocks normalized schema modeling (`#51`) and the Character Sheet UI/UX template (`#14`), and must satisfy **seven hard domain and architectural constraints**:

1. **Finite Natural Character Lifespans & Multi-Generational Play (`Concept §2.3, §4.4`):** At the default simulation clock speed (**1 simulated year = 24 real hours**), a simulated human character ages continuously from birth to natural mortality (`date_of_death`) in roughly 3–4 real-world days, and children born in a Group live their origin campaign strictly as unplayable NPCs (`Future-Group-Only Playability`). A rewarding level system must sustain long-term progression across generations rather than resetting every few days.
2. **Immutable Life History & Reappearance (`REPLAY_IMMUTABLE`, `Concept §2.8`):** Once a character's life simulation completes (`life_simulation_status == COMPLETED`) or for any timestamp `T_sim <= simulated_until_sim`, `CHARACTER_ATTRIBUTE_HISTORY` is permanently append-only and sealed (lifting immutability solely for allow-listed maternal pregnancy-driven values during validated reappearance pregnancies). Level progression must never break point-in-time `"as-of T_sim"` historical reconstruction or penalize replaying already-simulated ancestors.
3. **Zero Biological Distortion & Non-Pay-to-Win Scientific Realism (`Concept §1.2, §2.9.3`):** Unlike combat RPGs where AD&D levels grant Hit Dice, THAC0, saving throws, or spell power, PrincessPink forbids any progression mechanic that inflates `fertility_score`, overrides gamete surface compatibility (`sim-gamete-surface`), delays climacterium, suppresses natural `sim-prenatal-loss` / `sim-mortality`, mutates diploid `GENOME`, or alters `FER`/`CON`/`VIT`/`HOR`/`REC`/`COM` or `d20` check outcomes.
4. **Zero-Violence, Zero-Nudity & Safe-by-Design Visuals (`Concept §1.3`):** Every class name, title, reward, heraldic crest, and UI badge must uphold strict zero-violence, zero-nudity, and deterministic-visual rules (zero custom image uploads).
5. **Compatibility with Ownership Transfers (`#31`) & Cross-Owner Lineage Redaction (`#28`):** Characters may change ownership asynchronously via `CHARACTER_TRANSFER` (`GIFT`/`REQUEST`) or be claimed via `NPC_OWNERSHIP_CLAIM`, and non-owned relatives in family trees are strictly redacted server-side to `(uuid, name, date_of_birth)` only. Experience progression must never incentivize "boosted character trading" or leak redacted attributes.
6. **Progressive Clinical Discovery (`REALISTIC_FOG`) & RBAC Boundaries ([ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md), [ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md), [ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)):** XP notifications must never spoil subclinical pregnancies or `GM_SECRET` events under `REALISTIC_FOG`; all progression screens must sit strictly behind `frontend-gateway`'s default-deny login wall (preserving the strict 6-page public allow-list); `SYSTEM_ADMIN` (single-role exclusivity) and `SCIENTIST` (read-only statistical scope) must remain completely excluded from gameplay XP; and levels must never grant `GAME_MASTER` privileges (which remain strictly peer-GM-promoted).
7. **Eco Modus Scale-to-Zero & Pure-Go Discipline ([ADR-0011](ADR-0011-go-as-sole-programming-language.md), [ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)):** XP evaluation must run idempotently over durable NATS JetStream consumers inside existing `gamification-service` (Tier 2 `gameplay-sheets`) with zero always-on polling pods and zero hardcoded magic numbers.

---

## Decision

PrincessPink adopts a **Player-Level Experience & AD&D-Inspired Class Level System**, keyed strictly by **`user_id`** (active **`PLAYER`** and **`GAME_MASTER`** accounts only) and owned exclusively by **`gamification-service`** (`services/gamification-service/`, `character-sheet` namespace / `snet-character-sheet`) in its isolated PostgreSQL 19+ **`gamification.*`** schema.

**Characters do NOT carry independent XP bars or class levels**—leaving `character_registry.*` 100% biologically and genealogically pure, preserving `REPLAY_IMMUTABLE` immutability, and preventing transfer-farming exploits. To maintain an intuitive tabletop link on individual character sheets (`frontend-sheets`, unblocking `#14`), `gamification-service` and `attr-milestones` expose a **read-only "Character XP Contribution" summary** strictly to a character's owning Player (projected from `gamification.xp_ledger` where `user_id == viewer_user_id AND source_character_id == character_id`), alongside the owning Player's active Class, Level, AD&D Title, and unlocked sheet/portrait cosmetics.

---

### 1. AD&D-Inspired Class Taxonomy (4 Core Player Classes + 1 Exclusive `GAME_MASTER` Class)

Mirroring classic AD&D (1st & 2nd Edition) vocations—where distinct classes celebrate different playstyles via asymmetric advancement tables, level-by-level evocative titles, **Name Level (Level 9)** legacy milestones, a **+10% Prime Focus XP Bonus**, and **Multi-Classing**—PrincessPink defines **five non-violent, biologically faithful classes**:

| Class Code | Display Name | AD&D Archetype & Curve Parallel | Eligible Roles | Core XP Domain (100% Zero Biological Distortion) | Name Level (Lvl 9) Title | Grandmaster (Lvl 20) Title |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **`TABLETOP_CHRONICLER`** (`CHRON`) | **Tabletop Chronicler** | AD&D *Rogue / Bard* *(Fastest early curve)* | `PLAYER`, `GAME_MASTER` | AD&D `d20` tabletop checks (`ResolveTabletopCheck`), `PARTNER_BOND` synchrony milestones, `REALISTIC_FOG` clinical discoveries, navigating observable GM Role-Play Event arcs, completing `GROUP_CHALLENGE`s | *Master Chronicler* | *Grand Lorekeeper of Ages* |
| **`VITALITY_STEWARD`** (`STEW`) | **Vitality Steward** | AD&D *Cleric / Druid* *(Steady mid-fast curve)* | `PLAYER`, `GAME_MASTER` | `LIVE_PRIMARY` health & fitness stewardship (`HEALTHY_SPORTY`, athletic `waking_heart_rate_bpm`, `SPORTY`/`BODY_BUILDER` conditioning), therapeutic `vaginismus` resolution, prenatal-care / RhIg stewardship, natural longevity & `Centenarian` milestones | *High Steward of Vitality* | *Ascendant Caretaker* |
| **`DYNASTY_KEEPER`** (`DYNA`) | **Dynasty Keeper** | AD&D *Fighter / Paladin* *(Balanced heroic curve)* | `PLAYER`, `GAME_MASTER` | Multi-generational live births & generation depth (`Gen 1` → `Gen 5+`), cooperative `OWNERSHIP_AGREEMENT`s, twin cohorts, completing full natural lifespans, and biologically valid `REPLAY_IMMUTABLE` ancestor reappearance branches | *Lineage Warden* | *Sovereign of Generations* |
| **`SAGE_GENETICIST`** (`GENE`) | **Sage Geneticist** | AD&D *Magic-User / Wizard* *(Steeper early scholarly curve)* | `PLAYER`, `GAME_MASTER` | Unlocking unique account-wide `GENETIC_CODEX_ENTRY` discoveries, Mendelian ABO/RhD & recessive trait observations, `sim-gamete-surface` slower-sperm surface-fit victories, maintaining high outcrossed dynasty heterozygosity, verified `PLAYER_STANDALONE` scientific observations | *Arch-Geneticist* | *Grand Sage of Heredity* |
| **`CAMPAIGN_ARCHITECT`** (`ARCH`) | **Campaign Architect** | AD&D *Dungeon Master / Archmage* *(GM-exclusive curve)* | **`GAME_MASTER` only** *(frozen read-only if GM role revoked)* | Guiding multi-Player active Groups (`>= 2` active Players) across simulated decades, curating balanced GM Role-Play Elements, guiding Groups to complete `GROUP_CHALLENGE`s, archiving Groups with published **Dynasty Almanacs**, and mentoring newly promoted peer GMs | *Grand Worldbuilder* | *Eternal Chronicler of Worlds* |

---

### 2. Asymmetric AD&D XP Progression Tables (Levels 1–20), Name Level & Prime Focus Bonus

All class XP thresholds, level titles, XP award baselines, daily anti-farming caps, and reward-unlock definitions are stored in a **versioned read-only progression reference dataset** (SQLite reference DB / versioned catalog loaded by `gamification-service`—never hardcoded magic constants), stamping `progression_table_version` and `service_version` on every `gamification.xp_ledger` row.

#### Canonical Asymmetric XP Threshold Table (Levels 1–20)

Echoing AD&D 1e/2e's signature **rapidly accelerating early progression** (doubling cleanly through Level 5 and stepping smoothly into **Name Level at Level 9**) followed by **monotonically non-decreasing linear increments through Level 20**:

| Level | `TABLETOP_CHRONICLER` *(Rogue/Bard)* | `VITALITY_STEWARD` *(Cleric/Druid)* | `DYNASTY_KEEPER` *(Fighter/Paladin)* | `SAGE_GENETICIST` *(Wizard/Sage)* | `CAMPAIGN_ARCHITECT` *(GM Exclusive)* | Key AD&D Progression Milestone |
| :---: | :---: | :---: | :---: | :---: | :---: | :--- |
| **1** | `0` | `0` | `0` | `0` | `0` | Apprentice Class Title & Standard Parchment Sheet |
| **2** | `1,000` | `1,250` | `1,500` | `2,000` | `1,500` | Novice Title & Opt-In Chat Class Emblem |
| **3** | `2,000` | `2,500` | `3,000` | `4,000` | `3,000` | Class Parchment Sheet Theme I & Bounded Roster / Bookmark Perk I |
| **4** | `4,000` | `5,000` | `6,000` | `8,000` | `6,000` | Chronicle Journal Annotations & Tabletop `d20` Dice Tray Theme I |
| **5** | `8,000` | `10,000` | `12,000` | `16,000` | `12,000` | Mid-Tier Class Utility Feature (*Illuminated Sheet Theme*, *Punnett Estimator* + Standalone Quota Tier I, *Dynasty Growth Overlay*, or *GM Group Slot Tier II*) |
| **6** | `15,000` | `18,000` | `22,000` | `30,000` | `22,000` | Deterministic Portrait Heraldic Frame I & Roster / Bookmark Perk II |
| **7** | `25,000` | `30,000` | `36,000` | `50,000` | `36,000` | Interactive Family Tree SVG Style (*Botanical* / *Archival*) & Dice Theme II |
| **8** | `40,000` | `48,000` | `56,000` | `80,000` | `56,000` | Senior Class Title & Print-Ready Personal Dynasty Chronicle Export |
| **9 *(Name Level)*** | **`60,000`** | **`72,000`** | **`85,000`** | **`120,000`** | **`85,000`** | **AD&D Name Level Milestone:** Curated **Dynasty House Crest & Motto** (Players) / **Reusable Campaign Preset Templates** (GM), Royal Botanical Sheet Theme & Roster Perk III |
| **10** | `80,000` *(+20k)* | `96,000` *(+24k)* | `114,000` *(+29k)* | `160,000` *(+40k)* | `115,000` *(+30k)* | Linear AD&D High-Level Steps Begin; Portrait Heraldic Frame II & Standalone Quota Tier II |
| **11–19** | `+20,000 / lvl` | `+24,000 / lvl` | `+29,000 / lvl` | `+40,000 / lvl` | `+30,000 / lvl` | Progressive Veteran Titles (`Lvl 11–19`), *Archivist's Gilded Tome* Theme (`Lvl 14`), Roster Perk IV / Standalone Quota Tier III (`Lvl 15`), Gilded Tree Crest (`Lvl 17`), Roster Perk V & Master Dice Tray (`Lvl 18`) |
| **20 *(Grandmaster)*** | **`280,000`** | **`336,000`** | **`404,000`** | **`560,000`** | **`415,000`** | **Grandmaster Class Title**, *Grand Master's Codex* Sheet Theme & Eternal Dynasty Seal |

#### Classic AD&D Specialization & Multi-Class Mechanics
- **AD&D "Prime Focus" (+10% XP Bonus):** Each Player designates one **Primary Class** (`primary_class_code`, switchable on a **rolling 168-hour [7-day] cooldown**). Analogous to AD&D's iconic `+10%` Prime Requisite XP bonus, every XP award earned in the designated Primary Class receives an explicit **`+10%` bonus** (`floor(base_xp * 0.10)`, logged transparently in `gamification.xp_ledger.prime_focus_bonus_xp`). If `CAMPAIGN_ARCHITECT` freezes upon `RevokeGameMasterRole`, `primary_class_code` automatically falls back to the Player's highest active core class without consuming the 168-hour switch cooldown (and `CAMPAIGN_ARCHITECT` unfreezes cleanly if the Player is later re-promoted via peer GM approval).
- **Frictionless Multi-Class Advancement:** All eligible classes advance organically whenever their matching gameplay/simulation events occur—without forcing Players to abandon progress or split XP pools. Reaching **Name Level (`Lvl 9`) in `2+` classes** unlocks honorary **AD&D Multi-Class Prestige Titles** (e.g., *Polymath of Lineage* [2 Name Levels], *Arch-Sage of Chronicles* [3 Name Levels], *Grand Polymath of Ages* [4+ Name Levels]).
- **Every Level Carries a Unique Gender-Neutral AD&D Title:** Levels 1–20 in every class define distinct, non-violent, scholarly/tabletop titles (e.g., *Apprentice Scribe* → *Master Chronicler* → *Grand Lorekeeper of Ages*; *Mendelian Initiate* → *Arch-Geneticist* → *Grand Sage of Heredity*).

---

### 3. XP Earning Rules, `REALISTIC_FOG` Anti-Spoiler Timing & Anti-Farming Guardrails

`gamification-service` evaluates XP strictly asynchronously from canonical NATS JetStream domain events—with deterministic idempotency keys (`UNIQUE (idempotency_key)` derived from `(source_event_id, user_id, class_code, source_event_type)`) so at-least-once broker redeliveries can **never** double-award XP:

| Triggering Domain Event / Activity | Awarded Class | Reference Base XP | `REALISTIC_FOG` Anti-Spoiler & Anti-Farming Guardrails |
| :--- | :--- | :---: | :--- |
| **Live Birth in Owned Bloodline (`sim.character.born`)** | `DYNASTY_KEEPER` | `250` + `50 × min(gen_depth, 10)` *(+`150` twin cohort)* | **Fog-Safe:** Awarded strictly upon live birth (`sim.character.born`)—never on subclinical `CONCEIVED` so `REALISTIC_FOG` is never spoiled. Credited to owning Player(s) of biological parents (or mutual parent in `PLAYER_STANDALONE`, capped per UTC day in `xp_daily_caps`). |
| **Valid `REPLAY_IMMUTABLE` Reappearance Birth (`sim.character.born`, reused parent)** | `DYNASTY_KEEPER` | `350` | Rewards extending a bloodline through a valid biological window without mutating sealed character history; capped per parent per Group. |
| **Mutual Child Custody Agreement (`character.ownership.agreed`, `ACCEPTED`)** | `DYNASTY_KEEPER` | `100` *(both parent Players)* | One-time per live-born child's `OWNERSHIP_AGREEMENT`; zero XP on `CLOSED_PRENATAL_LOSS`. |
| **Natural Lifespan Completion (`character.life.completed`)** | `DYNASTY_KEEPER` (`+300`) & `VITALITY_STEWARD` (`+200` age ≥ 80 / `+400` age ≥ 100) | `300–700` | One-time per live-born or active played character (`date_of_birth IS NOT NULL`) reaching natural `DECEASED`—credited strictly to the owning Player who played/stewarded the character for `>= 10` simulated active Group years (zero XP for unplayed throwaway founders or near-death transferred characters, preserving the Zero-XP Firewall). |
| **Account-Wide `GENETIC_CODEX_ENTRY` Unlock (`gamification.codex.discovered`)** | `SAGE_GENETICIST` | `400–800` *(by rarity tier)* | Strictly one-time per `(user_id, discovery_code)`; deferred until observable post-birth/post-maturation milestones under `REALISTIC_FOG`. |
| **Slower-Sperm Surface-Fit Win & High Dynasty Heterozygosity (`sim.gamete_surface.matched` + birth)** | `SAGE_GENETICIST` | `300` / `250` | Surface-fit XP is deferred strictly until live birth (`sim.character.born`) so subclinical conceptions cannot be inferred from XP notifications. |
| **Health & Vitality `CHARACTER_MILESTONE` (`gamification.milestone.unlocked`)** | `VITALITY_STEWARD` | `200–500` | One-time per `(character_id, milestone_code)` with diminishing returns across subsequent characters (`100%` first → `50%` 2nd–3rd → `25%` thereafter) to prevent throwaway-founder farming. |
| **Sustained `LIVE_PRIMARY` Conditioning & Prenatal Care Completion** | `VITALITY_STEWARD` | `150–250` | Requires sustained `>= 5` simulated years of `LIVE_PRIMARY` conditioning or completed prenatal-care gestation; zero XP for rapid lifestyle/checkbox toggling. |
| **AD&D `d20` Attribute & Skill Check (`roleplay.check.resolved`)** | `TABLETOP_CHRONICLER` | `35` *(success)* / `15` *(attempt)* | Daily UTC cap (`max 6 rewarded checks / UTC day` in `xp_daily_caps`) + per-Group cooldown; rewards genuine tabletop engagement even on failed rolls. |
| **`PARTNER_BOND` Synchrony Tier (`PARTNER`, `SPOUSE`, `CO_PARENT`, synchrony `50/80/95`)** | `TABLETOP_CHRONICLER` | `150–300` | One-time per `(group_id, partner_bond_id, tier)`. |
| **Observable GM Role-Play Event Arc (`roleplay.event.triggered`)** | `TABLETOP_CHRONICLER` | `150` | **Never awards or notifies Player on `GM_SECRET` events** until clinically revealed or Group archived; daily cap per Group prevents GM/Player farming. |
| **Optional `GROUP_CHALLENGE` Completed (`gamification.challenge.updated`)** | `TABLETOP_CHRONICLER` *(Players)* & `CAMPAIGN_ARCHITECT` *(GM)* | `500–1,000` | Requires active multi-Player Group (`>= 2` active Players); one-time per `(group_id, challenge_code)`. |
| **GM Decade Stewardship, Balanced RP Curation, Dynasty Almanac & Peer GM Mentoring** | `CAMPAIGN_ARCHITECT` *(GM only)* | `400` *(decade)* / `750` *(almanac)* / `300` *(mentoring)* | Requires `G.game_master_id == user_id`, `role == GAME_MASTER`, `>= 2` active Players, and **minimum `24h` real-world UTC elapsed per rewarded simulated decade** (prevents `100x` `sim-clock` speed-farming); mentoring capped per UTC quarter. |
| **Explicit Zero-XP Firewall Actions** | **None (`0 XP`)** | **`0`** | Parentless generation (`PLAYER_NEW_FAMILY`, `PLAYER_GROUP_JOIN`, `GM_NPC`, `SYSTEM_SEED`), `NPC_OWNERSHIP_CLAIM`, `CHARACTER_TRANSFER` (`GIFT`/`REQUEST`/reversals), chat messages, medical drug toggles, rejected `SIMULATION_RUN` attempts, and 0-Player solo Groups. |

---

### 4. Concrete Non-Distorting Rewards vs. Strictly Forbidden Distortions

To ensure playing and simulating deliver genuinely exciting AD&D-style rewards without ever corrupting scientific modeling or security invariants:

| Permitted AD&D-Style Class Rewards (Unlocked in `gamification.player_reward_unlocks`) | Strictly Forbidden Biological / Security Distortions (Hard Audit Gate `#54`) |
| :--- | :--- |
| **1. Prestige Identity & AD&D Level Titles:** Unique Level 1–20 class titles + Multi-Class Prestige Titles selectable on Profile, Roster, Character Sheet header, opt-in Chat flair (`frontend-chat`), and opt-in Dynasty Almanacs (`/portal/almanacs`). | **Zero Biological / Simulation Stat Inflation:** Levels NEVER modify `fertility_score`, **Desire Points (`desire_points_max`, recovery rate, or `0 DP` satiety per [ADR-0020](ADR-0020-character-desire-points-and-biological-recovery.md))**, **female clinical breast appearance, gestational mastalgia, male `partner_breast_affinity`, or competing-risk breast-cancer mortality hazard ([ADR-0021](ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md))**, `sim-egg-reserve`, `sim-egg-selection`, `sim-menarche`, `sim-menstruation`, `sim-ejaculation`, `sim-sperm-race`, `sim-gamete-surface`, `sim-conception`, `sim-dna`, `sim-prenatal-loss`, `sim-birth-date`, `sim-gestation`, `sim-health`, `sim-mortality`, or `sim-lifecycle`. |
| **2. Parchment Character Sheet Themes & Portrait Heraldic Frames (`#14`):** Server-rendered pure-Go CSS/SVG themes (*Apothecary Ledger*, *Scholar's Folio*, *Illuminated Manuscript*, *Royal Botanical Folio*, *Archivist's Gilded Tome*, *Grand Master's Codex*) and deterministic head-and-shoulders portrait crest borders (`portrait-renderer`, zero custom uploads). | **Zero AD&D Attribute / `d20` Roll Buffs:** Levels NEVER add bonuses to the 6 biological reproduction attributes (`FER`, `CON`, `VIT`, `HOR`, `REC`, `COM`) or alter `ResolveTabletopCheck` `d20` roll values or DCs. |
| **3. Interactive Family Tree SVG Styles & Print Chronicles (`#28`):** Alternate pure-Go SVG family-tree themes (*Botanical Pedigree*, *Archival Chart*, *Gilded Dynasty*), dynasty quick-bookmarks, and print-ready personal chronicle exports. | **Zero Privacy / Redaction / Fog Bypass:** Never reveals more than `(uuid, name, date_of_birth)` on non-owned lineage nodes (`Concept §2.12`), never leaks hidden `GENOME` alleles, never bypasses `REALISTIC_FOG` concealment, and never exceeds `max_depth = 10` / `max_nodes = 250`. |
| **4. AD&D Non-Weapon Proficiency Utilities:** Policy-filtered personal Chronicle Journal Annotations (`Lvl 4`), Owned Dynasty Growth & Waking-HR Comparison Overlay (`STEW`/`DYNA Lvl 5`), Observable-Phenotype Mendelian Punnett Estimator (`GENE Lvl 5`, strictly using already-observable owned phenotypes), and cosmetic `d20` Dice Tray Themes (`CHRON Lvl 4/7/18`). | **Zero `REPLAY_IMMUTABLE` or Simulation-Rule Bypass:** Never unlocks edits on `REPLAY_IMMUTABLE` characters, never alters `date_of_death`, never bypasses the 6 `ValidateFemaleBiologicalWindow` gates, and never bypasses §2.10 `1 MALE + 1 FEMALE` / Group-timeline isolation rules. |
| **5. Bounded Quality-of-Life Capacity Tiers (Within Hard Safety Ceilings):** Modest expansion of `PLAYER_NEW_FAMILY` founder-lineage roster slots (e.g., baseline `5` → hard platform cap `20` across Lvl `3/6/9/15/18`), bounded `PLAYER_STANDALONE` daily/weekly quota tiers (`GENE Lvl 5/10/15`), and bounded GM concurrent active Group slots (`ARCH Lvl 5/9/15`). | **Zero RBAC Privilege Escalation & Zero Pay-to-Win:** Reaching Level 20 NEVER grants `GAME_MASTER` (remains strictly peer GM promotion per `ADR-0010`), `SYSTEM_ADMIN`, or `SCIENTIST`. XP, levels, and rewards are strictly earned through play/simulation—never sold, bought, or transferred between users. |
| **6. AD&D Name Level (`Lvl 9`) Stronghold / Legacy Unlocks:** Curated pure-Go SVG **Dynasty House Crest & Motto** studio (Players, policy-filtered zero-violence/zero-nudity) and **Reusable Campaign Preset Templates** saving validated `GROUP.simulation_config` presets + curated SVG Almanac banners (`GAME_MASTER` `CAMPAIGN_ARCHITECT Lvl 9`). | **Zero Unmoderated Uploads or Guardrail Relaxation:** House Crests compose strictly curated vector primitives; Campaign Presets always pass full `GROUP.simulation_config` physiological guardrail validation. |

---

### 5. RBAC Role Matrix & Account Lifecycle Semantics ([ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md), [ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md))

| Platform Role | Eligible Classes & Progression Access | Edge & gRPC Enforcement |
| :--- | :--- | :--- |
| **`PLAYER` (`ACTIVE`)** | Full access to the **4 core Player classes** (`TABLETOP_CHRONICLER`, `VITALITY_STEWARD`, `DYNASTY_KEEPER`, `SAGE_GENETICIST`), `/sheets/progression*`, cosmetic loadout, and read-only Character XP Contribution summaries for own characters. | Authenticated login wall + synchronous `user-admin` check (`PROGRESSION_READ_OWN`, `PROGRESSION_WRITE_OWN`). Denied `CAMPAIGN_ARCHITECT` and `/gm/presets`. |
| **`GAME_MASTER` (`ACTIVE`)** | Full access to the **4 core Player classes** **PLUS** exclusive 5th class **`CAMPAIGN_ARCHITECT`** (`ARCH`), `/gm/progression`, and Level 9 `/gm/presets` Campaign Preset Templates. | Authenticated login wall + synchronous `user-admin` check (`PROGRESSION_GM_PRESETS`). If `RevokeGameMasterRole` (`user.gm_role.revoked`) occurs, `CAMPAIGN_ARCHITECT` flips to `is_frozen = true` (read-only historical record; zero new `ARCH` XP; GM presets inactive) while the 4 Player classes stay active. |
| **`SCIENTIST`** | **Strictly Excluded (`403 Forbidden` / `codes.PermissionDenied`).** | Zero XP ledger rows, zero class profile, zero access to `/sheets/progression*` (strictly read-only `/science/*` k-anonymized statistics per [ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)). |
| **`SYSTEM_ADMIN`** | **Strictly Excluded (`403 Forbidden` / `codes.PermissionDenied`).** | Hard single-role exclusivity ([ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md)): zero gameplay XP, zero classes, zero access to `/sheets/progression*` or `/gm/progression`. |
| **Unauthenticated Visitor** | **Strictly Denied (Default-Deny Login Wall).** | `303`/`302` redirect to `/auth/sign-in` for HTML; `401 Unauthorized` for HTMX/JSON—preserving the strict 6-page public allow-list ([ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)). |
| **`BANNED` Account (`user.banned`)** | **Frozen & Omitted.** | XP ingestion immediately halts on `user.banned`; immutable `gamification.xp_ledger` rows are retained for audit integrity while active sessions are terminated and opt-in community portal badges omit banned accounts. If later reinstated (`user.unbanned`), XP ingestion resumes strictly for new post-unban events (zero retroactive backfill during ban; `CAMPAIGN_ARCHITECT` remains frozen since banning strips GM role). |

---

### 6. Normalized PostgreSQL 19+ Schema (`gamification.*`) & Bounded-Context Ownership

All progression tables reside strictly inside **`gamification.*`** (owned by `gamification-service` using `gamification_migrator` for DDL Jobs and `gamification_app` for DML pods per [ADR-0001](ADR-0001-minimum-postgresql-version.md) and [ADR-0017](ADR-0017-system-setup-and-bootstrap-process.md), with `GAMIFICATION_KEK_FILE` column/field AEAD encryption per [ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)), normalized to **≥3NF** with **zero cyclic foreign-key dependencies** and **zero cross-schema foreign keys** (full DDL specification in [`docs/domain/data-models.md` §5.6](../domain/data-models.md#56-bounded-context-6--scientific-gamification--add-player-progression-gamification)):

| Table / View | Key Columns & Constraints | Purpose |
| :--- | :--- | :--- |
| **`gamification.player_class_profiles`** | `user_id` (`UUID PRIMARY KEY`), `primary_class_code` (`TEXT NOT NULL CHECK (...)`), `primary_class_changed_at` (`TIMESTAMPTZ`, nullable), `selected_title_code`, `selected_sheet_theme`, `selected_portrait_frame`, `selected_tree_style`, `selected_dice_theme`, `show_title_in_chat` (`BOOLEAN DEFAULT true`), `dynasty_house_crest` (`JSONB`, nullable until any class reaches Lvl 9), `dynasty_house_motto` (`TEXT`, nullable), `created_at`, `updated_at` (`TIMESTAMPTZ NOT NULL`) | Root per-Player progression profile, active `+10%` Prime Focus class selection (7-day UTC cooldown), active cosmetic loadout, and Name Level House Crest/Motto. Derived account rollups (`highest_class_level`, `name_level_class_count`, `total_xp`) are exposed via `gamification.v_player_class_summary` over the `<= 5` `player_class_progress` rows to avoid 3NF drift. |
| **`gamification.player_class_progress`** | `id` (`uuidv7()` PK), `user_id` (`UUID NOT NULL FK → player_class_profiles`), `class_code` (`TEXT NOT NULL CHECK (...)`), `current_xp` (`BIGINT NOT NULL DEFAULT 0 CHECK >= 0`), `current_level` (`SMALLINT NOT NULL DEFAULT 1 CHECK BETWEEN 1 AND 20`), `is_frozen` (`BOOLEAN NOT NULL DEFAULT false`), `name_level_reached_at` (`TIMESTAMPTZ`, nullable), `updated_at`; `UNIQUE (user_id, class_code)` | Current XP, cached AD&D level (1–20, recalculated monotonically upon `progression_table_version` updates without ever demoting already-earned levels/unlocks), and frozen state (`CAMPAIGN_ARCHITECT` on GM revocation) for each of the Player's 4 (or 5 for GM) class tracks. |
| **`gamification.v_player_class_summary`** *(View)* | `user_id`, `highest_class_level`, `name_level_class_count`, `total_xp` aggregated over `player_class_progress` (`<= 5` rows per user) | Read-only 3NF summary view eliminating mutable aggregate drift. |
| **`gamification.xp_ledger`** | `id` (`uuidv7()` PK), `idempotency_key` (`TEXT NOT NULL UNIQUE`), `user_id`, `class_code`, composite `FOREIGN KEY (user_id, class_code) REFERENCES player_class_progress(user_id, class_code)`, `source_event_type`, `source_event_id` (`UUID`), `source_group_id` (nullable `UUID`), `source_character_id` (nullable `UUID`), `base_xp` (`INT CHECK > 0`), `prime_focus_bonus_xp` (`INT CHECK >= 0`), `total_awarded_xp` (`INT CHECK = base_xp + prime_focus_bonus_xp`), `level_before`, `level_after`, `progression_table_version`, `service_version`, `occurred_at`; `REVOKE UPDATE, DELETE` from `gamification_app`; indexes on `(user_id, occurred_at DESC)` and `(user_id, source_character_id, occurred_at DESC) WHERE source_character_id IS NOT NULL` | Immutable, append-only XP audit trail preventing double-awards on NATS redelivery, supporting cursor-paginated Player XP history and read-only Character XP Contribution summaries on owned character sheets. |
| **`gamification.player_reward_unlocks`** | `id` (`uuidv7()` PK), `user_id` (`UUID NOT NULL FK → player_class_profiles`), `reward_code`, `reward_category` (`TITLE` \| `SHEET_THEME` \| `PORTRAIT_FRAME` \| `TREE_STYLE` \| `DICE_THEME` \| `UTILITY_PERK` \| `CAPACITY_TIER` \| `NAME_LEVEL_LEGACY`), `unlocked_by_class_code`, `unlocked_at_level` (`SMALLINT CHECK BETWEEN 1 AND 20`), `unlocked_at`; `UNIQUE (user_id, reward_code)` | Authoritative entitlement ledger verified whenever a Player equips cosmetics, accesses utility perks, or resolves bounded capacity tiers. |
| **`gamification.xp_daily_caps`** | `user_id` (`UUID NOT NULL FK → player_class_profiles`), `utc_day` (`DATE NOT NULL`), `cap_bucket` (`TEXT NOT NULL`), `awarded_count` (`INT DEFAULT 0`), `awarded_xp` (`INT DEFAULT 0`); `PRIMARY KEY (user_id, utc_day, cap_bucket)` | Durable PostgreSQL anti-farming rate/cap tracker surviving pod restarts and Eco Modus `0 ↔ N` scale transitions cleanly. |
| **`gamification.gm_campaign_presets`** | `id` (`uuidv7()` PK), `owner_gm_user_id` (`UUID NOT NULL FK → player_class_profiles`), `name`, `description`, `simulation_config` (`JSONB NOT NULL`), `created_at`, `updated_at` | Reusable validated `GROUP.simulation_config` presets unlocked at `CAMPAIGN_ARCHITECT` Name Level (`Lvl 9`), bounded per GM. |
| **`gamification.outbox_events`** | `id` (`uuidv7()` PK), `subject`, `payload` (`BYTEA`), `headers` (`JSONB`), `created_at`, `published_at` | Transactional outbox relaying `gamification.xp.awarded`, `gamification.level.up`, and `gamification.reward.unlocked` atomically to NATS JetStream. |

---

### 7. Internal Contracts (`libs/proto`), Authenticated UI/UX & Eco Modus Integration

- **gRPC & NATS Contracts (`libs/proto/princesspink/gamification/v1`, [ADR-0005](ADR-0005-shared-grpc-protobuf-contracts.md)):**
  - `ProgressionService` (served by `gamification-service` over mandatory mTLS TLS 1.3): `GetPlayerProgression`, `SelectPrimaryClass`, `UpdateCosmeticLoadout`, `ListPlayerXpLedger`, `GetCharacterXpContribution`, `GetPlayerCapacityQuotas`, and `ManageGmCampaignPresets`.
  - NATS JetStream events: `gamification.xp.awarded`, `gamification.level.up`, `gamification.reward.unlocked` (consumed by `sheet-aggregator` for theme/title cache invalidation and optionally by `frontend-chat` for in-app level-up banners strictly honoring `REALISTIC_FOG`).
  - **Graceful Degradation for Capacity Lookups:** When `sim-character-generator`, `sim-roleplay`, or `user-admin` checks `GetPlayerCapacityQuotas` with a strict gRPC deadline, any transient `gamification-service` outage gracefully falls back to the Level 1 baseline quota so core gameplay never breaks.
- **Authenticated Go + Gin + HTMX UI/UX (Strictly Behind Login Wall, [ADR-0011](ADR-0011-go-as-sole-programming-language.md), [ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)):**
  - **`/sheets/progression` & `/sheets/progression/*` (`frontend-sheets`):** Dedicated **AD&D Class & Progression Hall** (`Cache-Control: private, no-store`, strict CSP with zero `unsafe-inline` scripts, `<noscript>` fallback) presenting parchment class cards for all 4 Player classes (plus 5th `Campaign Architect` card for `GAME_MASTER`), pure-Go inline SVG XP progress bars, interactive Level 1–20 advancement table reference, Primary Class (`+10%` Prime Focus) switcher, Cosmetic Loadout wardrobe, Level 9 Dynasty House Crest & Motto builder, and cursor-paginated XP Ledger.
  - **Character Sheet Integration (`/sheets/:character_uuid`, unblocking `#14`):** Applies the owning Player's unlocked Parchment Theme and Portrait Heraldic Frame, displays the Player's active Class/Level/Title badge in the sheet header, and renders a compact read-only **"Chronicle XP Contributed"** breakdown inside the `attr-milestones` panel without adding mutable level fields to the Character entity.
  - **GM Portal Integration (`/gm/progression` & `/gm/presets`, `frontend-gm`):** Surfaces `CAMPAIGN_ARCHITECT` progression and Level 9 Campaign Preset Templates strictly for `GAME_MASTER` accounts.
- **Eco Modus Compatibility ([ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)):** All progression routes and `gamification-service` reside in existing **Tier 2 (`gameplay-sheets`)**—introducing **zero new Always-On Tier 0 pods** and **zero new Kubernetes namespaces/subnets** ([ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)). Durable NATS JetStream pull consumers (`DeliverAll` / `AckExplicit`) ensure events published while Tier 2 sleeps are caught up idempotently on wake-up with zero lost XP.

```mermaid
sequenceDiagram
    participant Sim as Simulation / Roleplay / User-Admin
    participant Bus as NATS JetStream (Durable Consumer)
    participant Gamify as gamification-service (snet-character-sheet)
    participant PG as PostgreSQL 19+ (gamification.*)
    participant UA as user-admin (RBAC & Status)
    participant SheetUI as frontend-sheets / frontend-gm (Login Wall)
    participant Player as Logged-In Player / GM Browser

    Note over Sim,PG: 1. Asynchronous Fog-Safe XP Awarding (Zero Biological Write-Back)
    Sim->>Bus: Emit observable event (e.g. sim.character.born, roleplay.check.resolved, gamification.codex.discovered)
    Bus->>Gamify: Deliver event (durable pull consumer, Eco Modus safe)
    Gamify->>Gamify: Check REALISTIC_FOG & zero-XP firewall + compute idempotency_key + lookup versioned AD&D table
    Gamify->>PG: Tx: check xp_daily_caps + INSERT xp_ledger (ON CONFLICT DO NOTHING) + apply +10% Prime Focus if primary_class
    Gamify->>PG: Tx: UPDATE player_class_progress (level up across Lvl 1..20) + INSERT player_reward_unlocks + INSERT outbox_events
    Gamify->>Bus: Relay gamification.xp.awarded & gamification.level.up (never mutates character_registry or sim-*)

    Note over Player,PG: 2. Authenticated Progression Hall & Character Sheet Rendering (Login Wall Enforced)
    Player->>SheetUI: GET /sheets/progression (or GET /sheets/:owned_uuid) [ML-DSA-65 JWT + Session Cookie]
    SheetUI->>Gamify: gRPC GetPlayerProgression(viewer_user_id) [mTLS TLS 1.3]
    Gamify->>UA: gRPC AuthorizeAction(viewer_user_id, PROGRESSION_READ_OWN) [deny SCIENTIST & SYSTEM_ADMIN]
    UA-->>Gamify: Authorized (role PLAYER or GAME_MASTER, status ACTIVE)
    Gamify->>PG: Read player_class_profiles, player_class_progress, player_reward_unlocks & xp_ledger
    Gamify-->>SheetUI: Class levels (1..20), AD&D titles, Prime Focus bonus, unlocked themes/perks & XP ledger
    SheetUI-->>Player: Render Pure-Go Parchment Progression Hall / Themed Sheet (Cache-Control: private, no-store, strict CSP)
```

---

## Options Considered

| Option | Description | Evaluation |
| :--- | :--- | :--- |
| **1. Player-Level Experience & AD&D Class Level System (`gamification.*`, keyed by `user_id`)** | Experience points and 5 AD&D-inspired class tracks (4 Player classes + 1 exclusive GM class, Levels 1–20, Name Level 9, `+10%` Prime Focus) belong to the Player/GM account in `gamification.*`; individual Character Sheets display a read-only XP contribution summary strictly to the owning Player. | **Selected.** Aligns natively with PrincessPink's multi-generational, mortal-character loop (~3–4 real days per life); preserves `REPLAY_IMMUTABLE` immutability and biological realism 100%; avoids `CHARACTER_TRANSFER` / `NPC_OWNERSHIP_CLAIM` boosting exploits; preserves 3-field cross-owner lineage redaction; rewards **both** Players and Game Masters; and keeps `character_registry.*` and `user_admin.*` cleanly decoupled. |
| **2. Character-Level Experience & Class Level System (`character_registry.*`, keyed by `character_id`)** | Each simulated Character earns XP and advances AD&D class levels on its own character record. | **Rejected.** Fundamentally conflicts with PrincessPink's core domain invariants: (a) natural mortality ends every character's primary life in ~3–4 real days, causing perpetual level resets; (b) `REPLAY_IMMUTABLE` seals completed characters, making reappearance either unrewarding or history-corrupting; (c) biological realism forbids character-level combat/fertility/stat buffs, duplicating existing `CHARACTER_MILESTONE` badges; (d) `CHARACTER_TRANSFER` and `NPC_OWNERSHIP_CLAIM` enable level-gifting/windfall exploits; and (e) Game Masters running campaigns without a PC receive zero progression. |
| **3. Hybrid Dual-Level System (Player Account Level + Independent Character Class Levels)** | Track both an account-wide Player Level and separate per-Character XP/class levels simultaneously. | **Rejected.** Inherits all `REPLAY_IMMUTABLE`, mortal-reset, and `CHARACTER_TRANSFER` conflicts on the Character side while doubling database schema, Protobuf contracts, and Character Sheet UI clutter—whereas Characters already express lifecycle maturity and accomplishments cleanly via `attr-biological-age`, the 6 AD&D biological stats (`FER`–`COM`), generation depth, and `CHARACTER_MILESTONE` badges. |

---

## Rationale & Alignment with PrincessPink Requirements

1. **Solves the Mortal-Character Paradox:** In classic AD&D, a single hero survives for months or years of sessions. In PrincessPink, characters are biologically realistic mortals who live, reproduce, pass on their diploid DNA, and die naturally so new generations can rise. Placing AD&D class progression on the **Player** makes the human steward the enduring hero across centuries—turning every birth, every natural lifespan completion, every Genetic Discovery Codex entry, and every campaign into lasting progress.
2. **Protects Scientific Integrity & `REPLAY_IMMUTABLE` Purity:** Because `gamification-service` is strictly an asynchronous downstream consumer with zero write access to `character_registry.*` or `sim-*`, scientific cohort tests (`make test-sim`) and biology-scientist statistics (`stats-*`, [ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)) remain 100% undistorted regardless of whether a cohort is played by Level 1 novices or Level 20 veterans.
3. **Unblocks Phase 0 Exit Gates (`#51`, `#14`, `#54`):**
   - **`#51` (`docs/domain/data-models.md`):** Clearly pins all progression tables to `gamification.*` (≥3NF, acyclic DAG, native `uuidv7()`, zero changes to `character_registry.*` or `user_admin.*`).
   - **`#14` (Character Sheet Template):** Defines exact sheet presentation slots (Player Level/Class/Title badge, unlocked Parchment Theme & Portrait Heraldic Frame, and read-only Character XP Contribution inside `attr-milestones`).
   - **`#54` (Phase 0 Audit):** Establishes testable invariants for zero biological distortion, `REALISTIC_FOG` anti-spoiler XP timing, anti-farming caps, and RBAC confinement.
4. **Zero Infrastructure Overhead:** Reuses existing `gamification-service` (`snet-character-sheet`, Eco Modus Tier 2), `frontend-sheets`, `frontend-gm`, PostgreSQL 19+ `gamification.*`, and durable NATS JetStream—requiring zero new subnets, zero new Always-On pods, and 100% pure Go ([ADR-0011](ADR-0011-go-as-sole-programming-language.md), [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md), [ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)).

---

## Consequences

### Positive
- Playing, role-playing, exploring genetics, stewardship of healthy lifecycles, and running campaigns as a Game Master all yield persistent, AD&D-flavored progression and meaningful, zero-distortion rewards.
- `character_registry.*`, `CHARACTER_ATTRIBUTE_HISTORY`, `REPLAY_IMMUTABLE` seals, `CHARACTER_TRANSFER`, `LineageService` redaction, and `stats.*` biostatistics remain completely unaffected and scientifically pure.
- Versioned progression reference tables (`progression_table_version`) allow tuning XP pacing cleanly across releases without breaking historical `gamification.xp_ledger` auditability.

### Trade-offs & Operational Notes
- **Balance & Anti-Farming Tuning:** Daily UTC caps (`xp_daily_caps`), diminishing milestone returns, and minimum `24h` real-world UTC decade windows for `CAMPAIGN_ARCHITECT` must be covered by unit and simulation tests (`make test-race`, `make test-sim`) so accelerated `sim-clock` Groups or `PLAYER_STANDALONE` bursts cannot exploit progression.
- **Strict `REALISTIC_FOG` Event Gating:** Developers adding new XP triggers in `gamification-service` must verify that no XP award or notification fires on unobservable subclinical conceptions (`CONCEIVED`), unrevealed fetal traits, or `GM_SECRET` role-play events.
- **Eventual Consistency Under Eco Modus:** While Tier 2 (`gameplay-sheets`) sleeps at `0` replicas during overnight campaigns, XP events accumulate durably in NATS JetStream and finalize automatically via `gamification-service`'s idempotent consumer on wake-up—so Players may see a brief catch-up delay (`<= 10 s`) before freshly earned overnight XP renders in `/sheets/progression`.
- **Phased Delivery (`docs/ROADMAP.md`):** Phase 2 reserves the read-only progression header/theme slots in the Character Sheet template (`#14`), while full XP ledger ingestion, class advancement, cosmetic wardrobe, and Name Level legacy tools ship in Phase 4 inside `gamification-service`.
