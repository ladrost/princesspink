# ADR-0020: Character Desire Points (AD&D-Style Pool, Satiety & Scientifically Grounded Recovery)

- **Status:** Accepted
- **Date:** 2026-12-01
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/Concept.md`](../Concept.md), [`docs/ROADMAP.md`](../ROADMAP.md), [`README.md`](../../README.md), [`AGENTS.md`](../../AGENTS.md), [`SECURITY.md`](../../SECURITY.md), [`CONTRIBUTING.md`](../../CONTRIBUTING.md), [`ADR-0001`](ADR-0001-minimum-postgresql-version.md), [`ADR-0003`](ADR-0003-shared-logging-library.md), [`ADR-0004`](ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0007`](ADR-0007-shared-uuid-utilities.md), [`ADR-0010`](ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0011`](ADR-0011-go-as-sole-programming-language.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0015`](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0019`](ADR-0019-player-experience-and-add-class-level-system.md), [`ADR-0021`](ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md)

---

## Context

PrincessPink models human biology, reproduction, and generational lineage through a pen-and-paper RPG interface inspired by classic **Advanced Dungeons & Dragons (AD&D)** while strictly enforcing a **zero-violence, zero-nudity** policy (`docs/Concept.md` §1.3). Although characters already carry six AD&D-style biological reproduction ability scores (`FER`, `CON`, `VIT`, `HOR`, `REC`, `COM`), lifecycle-dynamic clinical health indicators (`CHARACTER_HEALTH_PROFILE`), and tonic intercourse parameters (`CHARACTER_INTERCOURSE_PROFILE`: `fertility_score`, `libido_score`, `erection_quality`, `ejaculation_quality`, `vaginismus`, `lubrication_quality`, `refractory_period_minutes`, `intercourse_stamina`, `climacterium_state`), the domain lacked a dynamic, spendable tabletop pool analogous to **AD&D Life Points / Hit Points (HP)** (GitHub Issue [`#68`](https://github.com/ladrost/princesspink/issues/68)).

In classic AD&D, a character's **Hit Points (HP)** sit prominently at the top of the character sheet (`Current / Max`), drop during encounters, and trigger a decisive state transition at **`0`** (death in combat RPGs). In PrincessPink's non-violent biological RPG:

1. **Zero-Desire Satiety & Consensual Readiness:** When a character reaches **`0` Desire Points (`desire_points_current == 0`)**, the character is **satisfied (satiated)** and **is not willing to start intercourse**—preventing further intercourse simulation starts until biological and psychological recovery restores desire above `0`.
2. **Hard Male Erectile Physiology at `0` Desire Points:** When a biological **`MALE`** character reaches **`0` Desire Points**, **he does not get an erection** (`effective_erection_quality = 0`, `erection_achievable = false`)—even if peripheral vascular medication (`VIAGRA`) is active, reflecting real human pharmacology where PDE5 inhibitors cannot produce an erection without central sexual desire / nitric oxide signaling.
3. **Classic AD&D Character Sheet Presentation (`#14`):** Desire Points must be displayed prominently on every post-pubertal character sheet in the signature style of AD&D Life Points / Hit Points (`Current / Max DP`, segmented status meter, clear state badge, and recovery indicator) via a dedicated pure-Go attribute microservice (`attr-desire-points`).
4. **Scientifically Grounded Recovery Across Human Biology & Psychophysiology:** Desire Point recovery must model peer-reviewed human biological and psychological science—differentiating **biological sex** (male androgen-driven tonic recovery with biphasic prolactin/serotonin absolute refractory lockout vs. female circular/dual-control responsive recovery and ovarian-cycle oscillation), **age across the human lifespan**, **endocrine/reproductive states** (menstrual phases, pregnancy trimesters, postpartum/lactational hyperprolactinemia, post-prenatal-loss recovery, climacterium/menopause, hormonal contraception), **somatic health** (sleep/circadian rhythm, cardiovascular/endothelial fitness, metabolic/body composition, immune sickness behavior, pelvic/clinical comfort), and **psychological/relational conditions** (HPA-axis cortisol stress, acute life events, and `PARTNER_BOND` emotional synchrony)—stored strictly in **versioned read-only SQLite reference curves** (never hardcoded magic constants).
5. **Compatibility with Core Architectural Invariants:** The design must preserve:
   - **Pre-Pubertal Safety & Zero-Nudity (`Concept §1.3`):** Pre-pubertal children must have strictly `0 / 0 DP` (`PRE_PUBERTAL`) with zero Desire Point gameplay mechanics; all labels, tooltips, and clinical pills remain strictly abstract and non-explicit.
   - **Immutable Life History & Reappearance (`REPLAY_IMMUTABLE`, `Concept §2.8`):** Already-simulated characters reappearing in a new Group must obey Desire Points and male zero-erection rules during that Group's encounters **without mutating their sealed canonical `CHARACTER_ATTRIBUTE_HISTORY`**, while pregnancy-driven maternal Desire Point shifts during validated reappearance pregnancies (`#65`) integrate cleanly into the pregnancy-mutable maternal allow-list.
   - **Zero Polling Under Eco Modus ([ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)) & Zero History Write Amplification:** Recovery must evaluate lazily and deterministically from elapsed simulated time (`T_sim - last_desire_updated_at_sim`) rather than running background tick-writing pollers when services sleep at `0` replicas.
   - **Strict Login Wall, Cross-Owner Lineage Redaction (`#28`) & Non-Distorting Player Class Levels ([ADR-0019](ADR-0019-player-experience-and-add-class-level-system.md)):** Desire Points appear strictly behind the login wall (`frontend-sheets` / `frontend-gm`), are never exposed on redacted non-owned lineage nodes (`(uuid, name, date_of_birth)` only), and are never inflated or bypassed by Player AD&D class levels (`1–20`).

---

## Decision

PrincessPink introduces **Character Desire Points (`DP`)** as a first-class biological & tabletop resource modeled inside **`CHARACTER_INTERCOURSE_PROFILE`** (`character_registry.*`), calculated and presented on Character Sheets by the dedicated, independently versioned Go microservice **`attr-desire-points`** (`services/attr-desire-points/`, `character-sheet` namespace / `snet-character-sheet`, Eco Modus Tier 2 `gameplay-sheets`), and enforced across simulation initiation and encounter resolution by **`character-registry`**, **`sim-roleplay`**, **`sim-ejaculation`**, and **`sim-lifecycle`** using **versioned read-only SQLite physiological recovery curves**.

---

### 1. AD&D-Inspired Desire Points Model & Relationship to Existing Attributes

To preserve a razor-sharp separation of concerns with zero duplication or contradiction against existing `CHARACTER_INTERCOURSE_PROFILE` fields (`Concept §2.4`):

| Parameter | Role in Domain Model | AD&D Parallel |
| :--- | :--- | :--- |
| **`libido_score` (`0–100`)** | **Tonic endocrine drive baseline** evolving smoothly with age, sex, `HOR`/`VIT`, health, menstrual cycle, pregnancy, and medications. Does not snap to `0` after a single encounter. | Analogous to **Constitution (`CON`)** ability score (helps determine ceiling and recovery capacity). |
| **`desire_points_max` (`0` pre-pubertal; `6–60` post-pubertal integer)** | **Maximum Desire Point pool (`Max DP`)** at `T_sim`, derived from age–sex baseline curves, immutable DNA temperament (`desire_genetic_temperament`), `libido_score`/`HOR`, health/`VIT`, cycle/gestation phase, medications, and relational/stress state. | Analogous to **Maximum Hit Points / Life Points (`Max HP`)**. |
| **`desire_points_current` (`0 .. desire_points_max` integer)** | **Live, spendable, depletable, and recoverable desire pool (`Current DP`)** at `T_sim`. Consumed by intercourse/satisfaction events and regenerated lazily over simulated time. | Analogous to **Current Hit Points / Life Points (`Current HP`)**. |
| **`refractory_period_minutes` (`MALE` only)** | **Absolute physiological post-ejaculatory refractory floor** (`desire_refractory_until_sim`) driven by acute prolactin/serotonin surge and sympathetic detumescence. Locks male DP regeneration at `0` and blocks erection until elapsed. | Analogous to a temporary post-exertion recovery lockout before regeneration resumes. |

#### Core Zero-Desire Invariants (`desire_points_current == 0`)

1. **Satisfied / Unwilling State (Both Genders):** Whenever `desire_points_current == 0` for an eligible adult character, `desire_state` is **`SATISFIED`** (or **`REFRACTORY_SATISFIED`** for a male inside `T_sim < desire_refractory_until_sim`, and **`REFRACTORY_LOCKED`** if a male retains residual `DP > 0` inside his absolute refractory window) and **`willing_to_start_intercourse = false`**. State badge bands on active adult pools map deterministically to percentage of `DP_max`: **`PEAK_DESIRE` (`>= 85%`)**, **`HIGH_DESIRE` (`60–84%`)**, **`RECEPTIVE` (`25–59%`)**, **`LOW_DESIRE` (`1–24%`)**, and **`SATISFIED` (`0%`)**. The character is satisfied and **is not willing to start intercourse**.
2. **Male Zero-Erection Rule (`gender == MALE`):** Whenever a male character has `desire_points_current == 0` (or is inside his absolute post-ejaculatory refractory period `T_sim < desire_refractory_until_sim`, even if residual `DP > 0`), **`erection_achievable = false`** and **`effective_erection_quality = 0`**—he **does not get an erection**.
   - **Pharmacological Realism (`VIAGRA` Non-Bypass):** Active `VIAGRA` (sildenafil, a peripheral PDE5 inhibitor) **never bypasses `desire_points_current == 0` or an active absolute refractory lockout** because nitric oxide / cGMP erection pathways strictly require central sexual desire and arousal. When `desire_points_current > 0` and past the refractory floor, `VIAGRA` continues to boost `erection_quality` within safe cardiovascular bounds, and—when active at ejaculation time—modestly shortens the newly computed `desire_refractory_until_sim` (`0.80–0.90×` vascular tail) without ever overriding an already-active lockout.
3. **Female Arousal Coupling (`gender == FEMALE`):** Whenever a female character has `desire_points_current == 0`, `willing_to_start_intercourse = false`, arousal-mediated lubrication returns to resting mucosal baseline, and encounter-linked `FEMALE_ORGASM` events are rejected (`CHARACTER_SATISFIED_ZERO_DESIRE`).
4. **Child & Minor Safety Guard (`PRE_PUBERTAL` / Adult Age Floor `>= 18`):** While biological pubertal milestones (`date_of_first_menstruation`, `date_of_first_ovulation`, `date_of_first_fertility`) remain tracked clinically for developmental demography, **Desire Points gameplay and intercourse-readiness activation require both biological puberty AND adult age (`age_years >= 18` simulated years)**. Before age `18` (or before biological puberty), **`desire_points_max = 0`**, **`desire_points_current = 0`**, **`recovery_rate = 0`**, and `desire_state = PRE_PUBERTAL` (keyed strictly by age/developmental state—never solely by `DP_max == 0`). Pre-adult sheets hide the Desire Points bar entirely (`N/A — Pre-Adult`), and transitioning to adulthood initializes at `DP_current = DP_max(T_18)` (`PEAK_DESIRE`).
5. **Post-Climacteric (`CLIMACTERIC`) Realism:** Post-menopausal females have `fertility_score == 0` (preventing conception and blocking reproduction simulations per `Concept §2.10` Rule 3), while retaining a realistic, gradually age-tapering non-zero `desire_points_max` (sustained by adrenal/stromal androgens, health, and `PARTNER_BOND` synchrony) rather than an artificial cliff to `0`.

#### Computing `desire_points_max` (Zero Hardcoded Magic Numbers)

All curves and bounds (`dp_min_adult = 6`, `dp_max_cap = 60`, `min_multiplier = 0.05`, `max_multiplier = 3.00`) are loaded from versioned read-only SQLite reference tables (`desire_reference_curves.sqlite`, verified by `ML-DSA-65` + `SHA-384` during Setup Stage 4/6 per [ADR-0017](ADR-0017-system-setup-and-bootstrap-process.md) & [ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)):

```text
if age_years(T_sim) < 18 || pre_pubertal(character, T_sim) || deceased(character, T_sim):
    DP_max = 0
else:
    raw = BaseDP_curve(gender, age_years)
        * desire_genetic_temperament       // Immutable DNA polygenic trait [0.80..1.20] (AD&D Hit Die analog)
        * M_libido_hormonal(libido_score, HOR_mod)
        * M_health_vitality(heart_health, waking_hr, metabolic, immune, BMI, VIT_mod) // Somatic ceiling; sleep/stress govern recovery velocity below (zero double-counting)
        * M_reproductive_state(ovarian_cycle_phase, pregnancy_trimester, postpartum_stage, climacterium_state)
        * M_pharmacology(CONTRACEPTION_PILL_shbg_sensitivity)   // VIAGRA = 1.00 (no central libido inflation)
        * M_relational_comfort(partner_bond_synchrony, vaginismus)
    DP_max = clamp(round(raw), dp_min_adult, dp_max_cap)   // Typical adult ceiling: 12..48 DP (bounded [6..60]; temporary acute suppression drops DP_current/recovery rather than colliding with 0/0 child lock)
```

---

### 2. Desire Point Depletion & Unconditional Simulation-Start Gate

Every completed intercourse encounter drains `desire_points_current` deterministically from versioned SQLite satisfaction-cost tables (`dp_cost`, scaled by optional bounded `GROUP.simulation_config.desire_points.depletion_cost_multiplier` [`0.5–2.0`, default `1.0`]):

| Encounter / Event Context | Male DP Depletion (`MALE`) | Female DP Depletion (`FEMALE`) | Refractory / Follow-On Effect |
| :--- | :--- | :--- | :--- |
| **Standard Completed Intercourse / `PLAYER_STANDALONE` / `TIMED_FERTILE_WINDOW_ENCOUNTER` / `BROKEN_CONDOM` / `FORGOTTEN_CONTRACEPTION_PILL`** | High age-scaled ejaculatory drain (`~18–26 DP`, clamped to `>= 0`). Peak young adults (`36–48 DP`) may retain residual DP for a 2nd same-day encounter (hitting `0 DP` thereafter, aligned with short-interval `ejaculation_quality` decay); midlife/older or fatigued males reach `0 DP` (`SATISFIED`) in 1 encounter. | Moderate-to-high baseline encounter satisfaction drain (`~10–18 DP`, modulated by `PARTNER_BOND.synchrony_score` and stamina); reaching `0 DP` triggers `SATISFIED`. Additional drain if paired with GM-initiated `FEMALE_ORGASM`. | Male immediately enters `desire_refractory_until_sim = T_sim + refractory_period_minutes` (`effective_erection_quality = 0` throughout absolute refractory floor; if `DP == 0`, stays locked at `0` until floor elapses). |
| **`ACCIDENTAL_PREMATURE_EJACULATION` (GM-only)** | Full ejaculatory prolactin/dopamine drain (`~16–24 DP`) + full `refractory_period_minutes` lockout. | Minimal satisfaction drain (`~0–4 DP`, reflecting brief/incomplete encounter; unless paired with `FEMALE_ORGASM`). | Male enters refractory lockout; female typically remains above `0 DP`. |
| **`FEMALE_ORGASM` — `VAGINAL` (GM-only)** | *(Applies to paired encounter if male ejaculates)* | Deep cervicouterine oxytocin/prolactin satiety drain (`~14–22 DP`, often bringing `desire_points_current` to `0` = `SATISFIED`). | Brief post-orgasmic satiation latency (`~15–45 sim min`) when `DP == 0`, then context/cycle-modulated recovery. |
| **`FEMALE_ORGASM` — `CLITORAL` (GM-only)** | *(Applies to paired encounter if male ejaculates)* | Moderate clitoral satiety drain (`~8–14 DP`), authentically modeling female multi-orgasmic capacity when starting from high `DP` while reaching `0 DP` (`SATISFIED`) cumulatively. | Shorter satiation latency (`~5–15 sim min`) if `DP == 0`; bounded `LIVE_PRIMARY` stress/sleep/lubrication/`vaginismus` relief (`sim-health`) aids subsequent recovery. |
| **Impeded / Uncompleted Attempt (e.g., `vaginismus == true`)** | Small non-ejaculatory fatigue drain (`~2–5 DP`, no refractory lockout). | Small discomfort/frustration drain (`~2–6 DP`, transient stress bump; does not falsely mark as `SATISFIED`). | Preserves `REPLAY_IMMUTABLE` immutability; no `EJACULATION_DB` generated. |

#### Unconditional Readiness Gate (Zero Non-Consensual & Zero No-Erection Bypass)

- **`character-registry.ValidateSimulationPairAndTimelines` & `sim-roleplay` (Concept §2.10 Integration):**
  - Before creating any `SIMULATION_RUN` (`scope = GROUP` **or** `scope = PLAYER_STANDALONE`) or firing any intercourse-starting GM Role-Play Element (`ACCIDENTAL_PREMATURE_EJACULATION`, `BROKEN_CONDOM`, `FORGOTTEN_CONTRACEPTION_PILL`, `TIMED_FERTILE_WINDOW_ENCOUNTER`, or encounter-linked `FEMALE_ORGASM`), **`character-registry`** (as the single authoritative evaluator) atomically resolves both participants' live `desire_points_current(T_sim)` under canonical-UUID-ordered row locks and enforces in deterministic precedence order:
    1. **Adult-age safety gate:** `age_years(male, T_sim) >= 18` **AND** `age_years(female, T_sim) >= 18` (`PRE_ADULT_BLOCKED`).
    2. **Male absolute refractory lockout & zero-desire guard:** `T_sim >= male.desire_refractory_until_sim` (`MALE_REFRACTORY_LOCKOUT`) **AND** `male.desire_points_current(T_sim) > 0` (`MALE_NO_ERECTION_ZERO_DESIRE`).
    3. **Female willingness guard:** `female.desire_points_current(T_sim) > 0` (`CHARACTER_SATISFIED_ZERO_DESIRE`).
    4. **Male pair-context effective willingness & erection guard ([ADR-0021](ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md)):** `male.effective_encounter_dp(T_sim, female) > 0` **AND** `male.effective_erection_quality(T_sim, female) > 0` (`MALE_UNWILLING_LOW_PARTNER_ATTRACTION`).
  - Violation is rejected up front (`codes.FailedPrecondition`) with the structured reason code above and piecewise-computed `eta_to_willing_sim` (`NULL` if permanently blocked or `R_DP == 0` outside a finite lockout) before any `EJACULATION_DB` is built. Encounter depletion always subtracts from baseline `desire_points_current` (never from `partner_breast_affinity`-inflated `effective_encounter_dp`).
  - **Safety & Governance Invariant:** Neither a Game Master nor a Player may override `desire_points_current == 0`. A satisfied character who is unwilling to start intercourse can never be forced into an encounter, upholding PrincessPink's **zero-violence policy** (`Concept §1.3`) and physiological male zero-erection realism.

---

### 3. Scientifically Grounded Recovery Model (Gender, Age & Biological / Psychological Conditions)

Desire Point recovery is computed **lazily and deterministically** by **`character-registry`** (with an in-memory cache over read-only `desire_reference_curves.sqlite`) between the most recent prior checkpoint `t_0 <= T_sim` (selecting the latest prior Group/standalone encounter `<= T_sim` for non-chronological `PLAYER_STANDALONE` or `REPLAY_IMMUTABLE` evaluations) and `T_sim` using **piecewise saturating integration** across physiological interval boundaries (refractory/satiation expiry, sleep/diurnal transitions, cycle/trimester boundaries) so **zero per-tick polling writes** are ever required:

```text
dp_real = float64(DP(t_0))                              // Continuous accumulator across pieces (avoids truncating fractions mid-interval)
For each piecewise-constant interval [a, b] partitioning [t_0, T_sim]:
    if gender == MALE and a < desire_refractory_until_sim:
        R_DP = 0                                        // Absolute prolactin/serotonin refractory lockout
    else if gender == FEMALE and a < female_satiation_latency_until_sim:
        R_DP = 0                                        // Brief post-orgasmic satiation pause when hitting 0 DP
    else:
        M_total = clamp(
            F_endocrine_cycle(gender, cycle_phase, climacterium_state, diurnal_hour, age_years)
          * F_gestation_postpartum(pregnancy_trimester, postpartum_days, lactation_proxy, post_loss_stage)
          * F_somatic_health(heart_health, waking_hr, bp, vo2_max, metabolic, BMI, visceral_fat, immune)
          * F_sleep_circadian(sleep_recovery_quality, nocturnal_sleep_window)
          * F_psych_stress(stress_level, acute_life_event_decay)
          * F_relational_bond(gender, partner_bond_synchrony, F_partner_visual)
          * F_pharmacology(CONTRACEPTION_PILL_shbg_effect)
          * F_clinical_comfort(vaginismus, breast_ache_comfort_factor) // Applied ONCE here (zero double-counting)
          * F_cumulative_fatigue(recent_24h_encounter_count),
            min_multiplier, max_multiplier)             // Versioned SQLite bounds [0.05 .. 3.00]
        R_DP = R_base(gender, age_years) * M_total * group_config.recovery_rate_multiplier
    dp_real = min(float64(DP_max(b)), dp_real + R_DP * hours(b - a)) // Saturating per-piece clamp
DP(T_sim) = int(floor(dp_real))                         // Persisted checkpoints advance t_0 to the exact whole-DP timestamp
```

#### Reference Recovery Dimensions Grounded in Human Biology Science

All exact lookup curves reside in read-only **`desire_reference_curves.sqlite`** (version-stamped on outputs); the table below defines the authoritative scientific structure and expected biological behavior verified by `make test-sim`:

| Scientific Dimension | Biological / Psychological Mechanism | Quantitative Model Behavior (Versioned SQLite Curves) |
| :--- | :--- | :--- |
| **1. Gender Neuroendocrinology (`gender`)** | **Male:** Pulsatile GnRH → LH → Leydig testosterone + mesolimbic dopamine tonic drive; acute post-ejaculatory **prolactin + serotonin (5-HT)** surge & sympathetic vasoconstriction enforce an **absolute refractory period** (`refractory_period_minutes`) followed by steady androgenic recovery with a mild **early-morning circadian testosterone acrophase** (`06:00–10:00`, `+10–15%` in young adulthood, attenuating naturally with advancing age).<br>**Female:** **Dual-Control Model** (Bancroft & Janssen SES/SIS balance) + **Circular Responsive Model** (Basson): no obligate cavernosal erectile lockout; short post-orgasmic satiation latency (`5–45 min` by `CLITORAL` vs. `VAGINAL`), cyclical ovarian-hormone modulation, and stronger positive responsiveness to emotional safety / `PARTNER_BOND`. | **Male:** $R_{\text{DP}} = 0$ during `[t_ejac, t_ejac + refractory_period_minutes]`, then steady recovery with cumulative same-day encounter fatigue reset by restorative sleep.<br>**Female:** Brief satiation pause only upon reaching `0 DP`; recovery velocity tracks estradiol/progesterone ratio and relational synchrony cleanly. |
| **2. Lifespan & Age Curves (`age_years`)** | **Male (MMAS / Travison et al.):** Peak androgenic drive in young adulthood (`18–24`); gradual ~`1–2%/yr` decline in bioavailable testosterone & endothelial NO with rising SHBG after age 30–35; lengthening refractory period from minutes (20s) to hours (40s–50s) to half-day/days (65+).<br>**Female (SWAN / Lindau et al.):** Adult peak reproductive years (`18–38 yrs`), variable perimenopausal transition (`40–51 yrs`), and lower non-zero post-climacteric baseline sustained by adrenal/stromal androgens and relational/vascular health. | **Typical Full-Pool Recovery (`0 → Max DP`, healthy adult baseline `>= 18`):**<br>• Male `18–24`: ~`4–12 sim hrs` (refractory `10–25 min`)<br>• Male `25–39`: ~`10–22 sim hrs` (refractory `25–60 min`)<br>• Male `40–59`: ~`20–48 sim hrs` (refractory `1–5 hrs`)<br>• Male `60+`: ~`48–120 sim hrs` (refractory `6–24+ hrs`)<br>• Female `18–38`: ~`6–18 sim hrs` (periovulatory) / `16–36 sim hrs` (luteal)<br>• Female `39–50` (perimenopausal): ~`18–54 sim hrs`<br>• Female `CLIMACTERIC`: ~`36–96 sim hrs` *(strongly buffered by high `PARTNER_BOND` & fitness)* |
| **3. Female Ovarian Cycle (`sim-menstruation`)** | **Roney & Simmons (2013):** Rising follicular estradiol and the late-follicular / periovulatory **estradiol + LH/free-testosterone surge** heighten central SES excitation; post-ovulatory **progesterone** exerts an inhibitory neurosteroid brake in the luteal phase. | • **Periovulatory (`T_ovul - 3d .. T_ovul`):** `1.30–1.45×` recovery & `+15–25%` `DP_max` *(natural `REALISTIC_FOG` cue)*<br>• **Mid-Follicular:** `1.00–1.15×`<br>• **Mid/Late Luteal (progesterone):** `0.70–0.85×`<br>• **Menstrual:** `0.80–0.95×` |
| **4. Pregnancy, Postpartum & Prenatal Loss (`sim-gestation`, `sim-prenatal-loss`)** | **1st Trimester:** Rapid hCG/progesterone rise, fatigue & nausea suppress desire.<br>**2nd Trimester:** Stabilized symptoms + pelvic vascularity permit rebound.<br>**3rd Trimester:** Mechanical load, elevated `waking_heart_rate_bpm`, poor sleep taper desire.<br>**Postpartum / Lactational Hyperprolactinemia:** High **prolactin**, lochia/tissue healing, and sleep fragmentation suppress HPG axis and elevate SIS inhibition across `[resolved_at_sim, recovery_end_sim]`.<br>**Post-Prenatal-Loss:** Stage-proportional endocrine recalibration + acute bereavement stress. | • **1st Trimester:** `0.55–0.75×` recovery (`DP_max 0.65–0.80×`)<br>• **2nd Trimester:** `0.85–1.05×` recovery<br>• **3rd Trimester:** `0.45–0.65×` recovery (`DP_max 0.55–0.75×`)<br>• **Early Postpartum (first ~2–6 wks):** `0.05–0.25×` (gradually normalizing toward `1.0×` by `recovery_end_sim`)<br>• **Post-Prenatal-Loss:** `0.20–0.65×` scaled by `loss_stage`, converging by `recovery_end_sim`. |
| **5. Sleep & Circadian Consolidation (`sleep_recovery_quality`)** | **Leproult & Van Cauter (*JAMA* 2011); Kalmbach et al. (*J Sex Med* 2015):** Sleep restriction suppresses nocturnal LH/testosterone pulsatility (`-10–15%`) and impairs next-day female desire/arousal; restorative sleep resets dopaminergic satiety and clears cumulative encounter fatigue. | • **`OPTIMAL`:** `1.20×` *(+ nocturnal consolidation pulse)*<br>• **`GOOD`:** `1.00×`<br>• **`FAIR`:** `0.75×`<br>• **`POOR`:** `0.45×` *(slows recovery sharply and impairs fatigue reset)* |
| **6. Stress & Psychological Allostatic Load (`stress_level`, `ACUTE_LIFE_EVENT`)** | **HPA-Axis Inhibition (Chrousos; Hamilton & Meston):** Elevated **CRH/ACTH/Cortisol** suppresses hypothalamic GnRH and gonadal steroids while strongly engaging central **SIS** inhibition; acute psychological stressors (grief, high strain) further dampen recovery, whereas restorative sabbaticals lift inhibition. | • **`LOW`:** `1.15×`<br>• **`MODERATE`:** `1.00×`<br>• **`ELEVATED`:** `0.70×`<br>• **`HIGH`:** `0.35–0.45×`<br>• **`ACUTE_LIFE_EVENT`:** Bounded decaying psychological factor (`0.40–1.25×`). |
| **7. Cardiovascular, Metabolic & Body Composition (`CHARACTER_HEALTH_PROFILE`, `attr-*`)** | Endothelial nitric oxide (NO) bioavailability (`heart_health`, `blood_pressure`, `waking_heart_rate_bpm`, `VO2 max`) governs genital hemodynamic responsiveness; visceral adiposity (`visceral_fat_rating`, `metabolic_health = IMPAIRED`) increases aromatase/inflammation; severe underweight / low `body_fat_percentage` (RED-S) suppresses hypothalamic kisspeptin/GnRH. | • **`HEALTHY_SPORTY` + `ATHLETIC` `VO2 max`:** `1.10–1.20×`<br>• **`ILL` heart / `HIGH` BP / `IMPAIRED` respiratory:** `0.45–0.70×` *(+ longer male refractory)*<br>• **`IMPAIRED` metabolic / obesity / RED-S underweight:** `0.50–0.80×`. |
| **8. Immune Health & Acute Sickness Behavior (`immune_health`)** | **Cytokine-Mediated Sickness Behavior (Dantzer et al., *Nat Rev Neurosci* 2008):** Pro-inflammatory cytokines (`IL-1β`, `IL-6`, `TNF-α`) during acute illness or `COMPROMISED` immunity conserve energy for host defense by suppressing reproductive drive. | • **`ROBUST` / `NORMAL`:** `1.00–1.05×`<br>• **`BELOW_AVERAGE`:** `0.85×`<br>• **`COMPROMISED` / acute febrile illness:** `0.25–0.55×`. |
| **9. Relational Synchrony, Partner Visual Affinity & Emotional Safety (`PARTNER_BOND`, [ADR-0021](ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md))** | Oxytocinergic trust and emotional comfort lower SIS inhibition and amplify responsive desire (Basson / Dual-Control models), with a stronger positive multiplier for females while benefiting both sexes. For paired adult male encounters (`>= 18` yrs), age-modulated **`partner_breast_affinity`** ([ADR-0021](ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md)) adds a bounded pair willingness/arousal delta (`+1..+6` or `-1..-8` effective encounter DP, with neutral dead zone around `0`, capable of reducing low residual male DP to `0` = `MALE_UNWILLING_LOW_PARTNER_ATTRACTION` while **never bypassing `0 DP` or refractory lockout**) and a bounded recovery sub-factor `F_partner_visual`. | `PARTNER_BOND.synchrony_score` (`0..100`, defaulting to `0` when unbonded/standalone) maps smoothly across **`0.90–1.15×` (`MALE`, composed with `F_partner_visual ∈ [0.85..1.18×]` giving combined `[0.765..1.357×]` when bonded)** and **`0.85–1.25×` (`FEMALE`)** inside active Groups (`1.00×` baseline in `PLAYER_STANDALONE`). |
| **10. Pharmacology (`CHARACTER_MEDICAL_DRUG`) & Clinical Comfort (`vaginismus`, Mastalgia [ADR-0021](ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md))** | **`CONTRACEPTION_PILL` (`FEMALE`):** Hepatic **SHBG** elevation reduces bioavailable free testosterone and abolishes the periovulatory surge (`0.80–0.95×` by DNA SHBG-sensitivity).<br>**`VIAGRA` (`MALE`):** Zero direct `DP_max` or recovery boost; trims newly computed vascular refractory tail (`0.80–0.90×`) at ejaculation time only.<br>**`vaginismus == true` (`FEMALE`):** Pain-anticipation SIS brake (`0.65–0.80×`).<br>**Clinical Comfort — Gestational Mastalgia ([ADR-0021](ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md) / `#78`):** Female `breast_ache_score` (`0–100`, severity `NONE`..`ACUTE_ENGORGEMENT`) maps via a single monotone function to **`comfort_factor` (`0.35–1.00×`)** applied once inside `F_clinical_comfort`. | All recovery modifiers compose multiplicatively with hard versioned physiological clamping (`[min_multiplier = 0.05, max_multiplier = 3.00]` in `desire_reference_curves.sqlite` outside absolute lockout) to prevent numerical divergence or negative rates. |

---

### 4. AD&D-Style Character Sheet Display Contract (`attr-desire-points`, `frontend-sheets`, Unblocking `#14`)

Desire Points are displayed on every authenticated Character Sheet (`/sheets/:character_uuid` in `frontend-sheets` and supervisory `/gm/groups/:id/characters/:uuid` in `frontend-gm`, strictly behind the login wall with `Cache-Control: private, no-store` and strict CSP) **in the signature visual position and layout of Life Points / Hit Points in classic AD&D**:

```text
+---------------------------------------------------------------------------+
|  DESIRE POINTS (DP)                             [ STATE: RECEPTIVE ]      |
|  ==================                                                       |
|      18 / 32 DP          [################............]  56%              |
|                                                                           |
|  Willing to Start Intercourse: Yes    |  Erection (Male): Achievable (78) |
|  Recovery: Brisk (~1.8 DP / sim hr)   |  Full in: ~8 sim hrs              |
|  Active Factors: [Optimal Sleep +20%] [Healthy Sporty +15%] [Stress -0%]  |
+---------------------------------------------------------------------------+

When current == 0 (Satisfied — PrincessPink mirror of AD&D 0 HP):
+---------------------------------------------------------------------------+
|  DESIRE POINTS (DP)                  [ STATE: SATISFIED (0 DP) ]          |
|  ==================                                                       |
|       0 / 28 DP          [............................]   0%              |
|                                                                           |
|  Satisfied — Not willing to start intercourse                             |
|  Male Erection: None (0 — No erection achievable while satisfied)         |
|  Recovery: Paused (Refractory ~35 sim min) -> Willing in ~1.2 sim hrs     |
+---------------------------------------------------------------------------+
```

- **Pure-Go Accessible Rendering (`ADR-0011`):** Rendered server-side via Go `html/template` / `templ` and inline colorblind-safe SVG segmented meters with ARIA attributes (`role="meter"`, `aria-valuenow`, `aria-valuemin="0"`, `aria-valuemax`, explicit text badge — never color-only signaling, zero `unsafe-inline` scripts).
- **Consistent `attr-erection-quality` Pairing (Male Sheets):** When `desire_points_current == 0` (or `T_sim < desire_refractory_until_sim`), `attr-erection-quality` displays **`0 (Satisfied — No Erection)`** alongside his resting vascular baseline (e.g., *Baseline Potential: 82*) so Players clearly distinguish temporary post-satisfaction satiety from cardiovascular dysfunction.
- **`REALISTIC_FOG` Protection:** In `REALISTIC_FOG` mode, active modifier pills display only **clinically observable factors** (sleep quality, visible stress/health tier, known medications, known/confirmed pregnancy, general *"Heightened Cycle Readiness"* cue near ovulation without exposing exact hidden ovulation timestamps or concealed pre-implantation conceptions). Full exact multipliers appear in `CLINICAL_TRANSPARENT` and GM supervisory views.
- **Cross-Owner Lineage Redaction (`Concept §2.12`):** Desire Points are **never** returned on redacted non-owned lineage nodes (`RedactedLineageNode` remains strictly `(uuid, name, date_of_birth)` only).

---

### 5. `REPLAY_IMMUTABLE` Compatibility, Persistence (`character_registry.*`), Contracts & Eco Modus

1. **Zero History Write Amplification & Eco Modus Compatibility ([ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)):**
   - Recovery is computed **lazily on read and on encounter validation** from `(last_desire_updated_at_sim, T_sim)` rather than writing every simulation tick to PostgreSQL—avoiding history table bloat and allowing Tier 2 (`gameplay-sheets`, including `attr-desire-points`) and Tier 4B (`sim-*`) to sleep at **`0` replicas** cleanly while Desire Points continue advancing strictly as a function of simulated calendar time.
2. **PostgreSQL 19+ Normalized Storage (`character_registry.*`, [ADR-0001](ADR-0001-minimum-postgresql-version.md), [ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)):**
   - **`character_registry.character_intercourse_profiles`:** Adds `desire_points_max` (`SMALLINT CHECK (desire_points_max = 0 OR desire_points_max BETWEEN 6 AND 60)`), `desire_points_current` (`SMALLINT`, table-level `CHECK (desire_points_current >= 0 AND desire_points_current <= desire_points_max)` with write-time clamping when `DP_max` shifts), `desire_genetic_temperament` (`REAL CHECK BETWEEN 0.80 AND 1.20`), `desire_refractory_until_sim` (`TIMESTAMPTZ`, nullable — on `character_male_reproductive_profiles` per `data-models.md`), `last_desire_updated_at_sim` (`TIMESTAMPTZ NOT NULL`), and `desire_curve_version` (`TEXT NOT NULL`).
   - **`character_registry.group_desire_checkpoints` (Group-Local Overlay for `REPLAY_IMMUTABLE` Reappearance):** Keyed by `id` (`uuidv7()` PK) with `UNIQUE (group_id, character_id)`, storing `desire_points_current`, `desire_refractory_until_sim`, `last_desire_event_at_sim`, `consecutive_encounter_count`, and `updated_at`.
     - During **`LIVE_PRIMARY`** play: encounter depletions and material `DP_max` shifts append delta-only rows to canonical `CHARACTER_ATTRIBUTE_HISTORY` (`desire_points_checkpoint`, `desire_points_max`).
     - During **`REPLAY_IMMUTABLE`** reappearance in Group `G`: canonical sealed `CHARACTER_ATTRIBUTE_HISTORY` is **never mutated by encounters or ejaculations**; instead, `DP_max(T_sim)` and physiological multipliers are reconstructed read-only as of `T_sim`, while Group `G`'s encounter depletions and refractory lockouts write strictly to `group_desire_checkpoints`! Thus reused males remain 100% non-mutating on canonical history while still fully obeying `0 DP` satiety and zero-erection rules inside Group `G`.
     - **Reappearance-Pregnancy Consistency Exception (`Concept §2.8.3`, `#65`):** Solely when a reused female conceives a validated reappearance pregnancy (`PREGNANCY.is_reappearance_pregnancy == true`), pregnancy-modulated `desire_points_max` and gestational/postpartum recovery shifts join the pregnancy-mutable maternal allow-list across `[started_at_sim, recovery_end_sim]`, converging cleanly back to her sealed baseline at `recovery_end_sim`.
   - **`PLAYER_STANDALONE` Anti-Spam Consistency:** Standalone simulations (`group_id = NULL`) evaluate Desire Points and refractory intervals deterministically against prior standalone `SIMULATION_RUN` timestamps around `T_sim`, preventing Players from firing rapid consecutive off-group runs while a character is at `0 DP` or refractory.
3. **Internal Contracts (`libs/proto`, [ADR-0005](ADR-0005-shared-grpc-protobuf-contracts.md)), Telemetry ([ADR-0004](ADR-0004-shared-opentelemetry-observability.md)) & Biostatistics ([ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)):**
   - `princesspink.character.v1` / `attribute.v1` / `simulation.v1` carry structured `DesirePointsSnapshot` (`current_dp`, `max_dp`, `desire_state`, `willing_to_start_intercourse`, `erection_achievable`, `effective_erection_quality`, `recovery_rate_per_sim_hour`, `refractory_until_sim`, `eta_to_willing_sim`, `eta_to_full_sim`, `active_modifiers`, `curve_version`).
   - Canonical NATS events: `character.desire.updated` and `sim.desire.depleted` (consumed by `sheet-aggregator` for immediate cache invalidation and by `stats-ingestor` to record de-identified `desire_points_max` and recovery-duration analytics into `stats.physiology_observations` / `stats.reproduction_events`, surfaced in `/science/reproduction` & `/science/physiology` with `k >= 10` suppression).
   - Low-cardinality Prometheus metrics (`libs/telemetry`): `princesspink_desire_simulations_blocked_total{reason,gender}` and `princesspink_desire_recovery_eval_duration_seconds` (zero `character_uuid` / `user_uuid` labels).
   - **Zero Gamification Distortion ([ADR-0019](ADR-0019-player-experience-and-add-class-level-system.md)):** Player AD&D class levels (`1–20`) never modify `desire_points_max`, recovery velocity, or `0 DP` satiety rules, and rejected zero-DP attempts award strictly `0 XP`.

```mermaid
stateDiagram-v2
    [*] --> PRE_PUBERTAL : Birth / Pre-Pubertal Founder (0 / 0 DP)
    PRE_PUBERTAL --> HIGH_DESIRE : Pubertal Onset (date_of_first_fertility / menarche)

    PEAK_DESIRE --> HIGH_DESIRE : Minor Fatigue / Cycle Shift / Encounter Drain
    HIGH_DESIRE --> RECEPTIVE : Encounter Drain (DP > 0)
    RECEPTIVE --> LOW_DESIRE : Additional Drain (DP > 0)

    PEAK_DESIRE --> REFRACTORY_SATISFIED : Male Ejaculation reaching 0 DP (No Erection; Recovery = 0)
    HIGH_DESIRE --> REFRACTORY_SATISFIED : Male Ejaculation reaching 0 DP (No Erection; Recovery = 0)
    RECEPTIVE --> REFRACTORY_SATISFIED : Male Ejaculation reaching 0 DP (No Erection; Recovery = 0)
    LOW_DESIRE --> REFRACTORY_SATISFIED : Male Ejaculation reaching 0 DP (No Erection; Recovery = 0)

    PEAK_DESIRE --> SATISFIED : Female Satisfaction / Orgasm reaching 0 DP (Unwilling)
    HIGH_DESIRE --> SATISFIED : Female Satisfaction / Orgasm reaching 0 DP (Unwilling)
    RECEPTIVE --> SATISFIED : Female Satisfaction / Orgasm reaching 0 DP (Unwilling)
    LOW_DESIRE --> SATISFIED : Female Satisfaction / Orgasm reaching 0 DP (Unwilling)

    REFRACTORY_SATISFIED --> SATISFIED : Refractory Period Elapsed (Prolactin Clearing; Recovery Begins)
    SATISFIED --> LOW_DESIRE : Biological & Psychological Recovery Restores DP >= 1 (Willing Again; Male Erection Achievable)
    LOW_DESIRE --> RECEPTIVE : Continued Recovery
    RECEPTIVE --> HIGH_DESIRE : Continued Recovery
    HIGH_DESIRE --> PEAK_DESIRE : Restorative Sleep / Fertile Surge / High Synchrony

    PEAK_DESIRE --> DECEASED : Natural Mortality (date_of_death)
    HIGH_DESIRE --> DECEASED : Natural Mortality (date_of_death)
    RECEPTIVE --> DECEASED : Natural Mortality (date_of_death)
    LOW_DESIRE --> DECEASED : Natural Mortality (date_of_death)
    SATISFIED --> DECEASED : Natural Mortality (date_of_death)
    REFRACTORY_SATISFIED --> DECEASED : Natural Mortality (date_of_death)
    PRE_PUBERTAL --> DECEASED : Natural Mortality (date_of_death)
```

```mermaid
sequenceDiagram
    participant Caller as GM (GROUP) or Mutual-Owner Player (PLAYER_STANDALONE)
    participant RP as sim-roleplay (snet-simulation)
    participant Reg as character-registry (PG 19+)
    participant DP as attr-desire-points (snet-character-sheet)
    participant Ejac as sim-ejaculation (snet-simulation)
    participant Bus as NATS JetStream (TLS 1.3)
    participant Agg as sheet-aggregator / frontend-sheets

    Note over Caller,Reg: 1. Pre-Encounter Desire & Male Erection Readiness Gate
    Caller->>RP: StartReproductionSimulation / TriggerGmRoleplayEvent (1 MALE + 1 FEMALE, T_sim)
    RP->>Reg: ValidateSimulationPairAndTimelines (FOR UPDATE canonical UUID order)
    Reg->>Reg: Lazily integrate DP(T_sim) from checkpoint (or group_desire_checkpoints if REPLAY_IMMUTABLE)
    alt Male DP == 0 OR T_sim < refractory_until_sim
        Reg-->>Caller: FailedPrecondition (MALE_NO_ERECTION_ZERO_DESIRE, effective_erection=0, eta_to_willing_sim)
    else Female DP == 0
        Reg-->>Caller: FailedPrecondition (CHARACTER_SATISFIED_ZERO_DESIRE, eta_to_willing_sim)
    else Both DP > 0 AND Male Erection Achievable AND Alive & Fertile
        RP->>Ejac: Execute deterministic 2-character reproduction pipeline
        Ejac-->>Reg: Deplete male & female DP (canonical checkpoint if LIVE_PRIMARY - group_desire_checkpoints if REPLAY_IMMUTABLE) + set male refractory_until_sim
        Reg->>Bus: Publish sim.desire.depleted & character.desire.updated (transactional outbox)
        Bus-->>Agg: Invalidate sheet-aggregator cache -> Sheet shows updated DP (e.g. 0 / 28 DP Satisfied)
    end

    Note over Agg,DP: 2. Authenticated Character Sheet Display (AD&D HP Box Style)
    Agg->>Reg: GetCharacterStateAtSimTick + EvaluateDesireState(character_uuid, T_sim)
    Agg->>DP: AttributeCalculator.Calculate(desire_snapshot, discovery_mode) [mTLS gRPC]
    DP->>DP: Format AD&D DP display, state badge & REALISTIC_FOG modifier pills
    DP-->>Agg: Current / Max DP, state badge, willingness, male erection achievability & recovery ETA
```

---

## Options Considered

| Option | Description | Evaluation |
| :--- | :--- | :--- |
| **1. Dedicated AD&D-Style Integer Desire Points Pool (`desire_points_current / desire_points_max`) with Lazy Closed-Form Recovery & `attr-desire-points`** | Model Desire Points as an AD&D Hit-Points-style integer pool (`0..Max DP`, typical adult `12–48 DP`) cleanly layered on top of tonic `libido_score` and male `refractory_period_minutes`, evaluated lazily from versioned read-only SQLite curves, persisted via event-driven checkpoints (`character_intercourse_profiles` + `group_desire_checkpoints` for `REPLAY_IMMUTABLE`), and rendered prominently on Character Sheets by `attr-desire-points`. | **Selected.** Delivers an unmistakable AD&D Life Points tabletop experience; models rich, peer-reviewed human biological & psychological recovery accurately; enforces zero-erection at `0 DP` (including `VIAGRA` non-bypass) and consensual readiness; preserves `REPLAY_IMMUTABLE` purity; causes zero PostgreSQL write amplification; and stays 100% Eco Modus-friendly at `0` idle replicas. |
| **2. Repurpose `libido_score` (`0–100`) Directly as a Depletable Counter** | Drop `libido_score` directly to `0` after encounters and regenerate it over time without introducing Desire Points. | **Rejected.** Conflates **tonic endocrine drive** (which evolves gradually with age, menstrual cycle, and health) with **phasic post-encounter satiety**; breaks existing `libido_score` baseline expectations in `sim-lifecycle` and `stats-physiology`; and feels like a generic percentage slider rather than classic AD&D Life Points (`Current / Max`). |
| **3. Tick-by-Tick Persisted Desire Regeneration Worker Writing PostgreSQL Every Tick** | Run a continuous simulation worker incrementing `desire_points_current` in `CHARACTER_ATTRIBUTE_HISTORY` on every `sim.tick.advanced`. | **Rejected.** Generates massive PostgreSQL write amplification and append-only history bloat across thousands of characters; conflicts with Eco Modus scale-to-zero ([ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)); and creates unnecessary cache churn in `sheet-aggregator` when closed-form lazy time integration produces mathematically identical deterministic results. |
| **4. Simplistic Uniform Cooldown Timer (Fixed Hours for All Characters)** | Lock every character out of intercourse for a fixed number of simulated hours regardless of gender, age, health, cycle, sleep, or stress. | **Rejected.** Fails the core biological-science requirement to model recovery specifically across gender neuroendocrinology, lifespan aging, menstrual/gestational/postpartum states, somatic health, sleep, stress, medications, and partner synchrony. |

---

## Rationale & Alignment with PrincessPink Requirements

1. **Authentic AD&D Pen-and-Paper Feel Without Violence:** Translating AD&D's iconic `Current / Max` Life Points box into **Desire Points (`0` = Satisfied, unwilling to start intercourse, and no male erection)** gives Players and Game Masters an immediately recognizable tabletop vitality resource while remaining 100% faithful to PrincessPink's zero-violence, zero-nudity philosophy.
2. **End-to-End Biological & Pharmacological Accuracy:** Coupling `desire_points_current`, tonic `libido_score`, male `refractory_period_minutes`, `VIAGRA`'s peripheral-only mechanism, female ovarian-cycle/trimester/postpartum/climacterium curves, sleep/stress/immune/cardiovascular health (`CHARACTER_HEALTH_PROFILE`), `vaginismus`, and `PARTNER_BOND` synchrony produces emergent, scientifically meaningful population behavior verifiable in fixed-seed cohort tests (`make test-sim`) and `stats-*` scientific dashboards ([ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)).
3. **Unblocks Remaining Phase 0 Gates (`#78`, `#51`, `#14`, `#54`):**
   - **`#78` (Female Breast Size Clinical Attribute — Fulfilled in [ADR-0021](ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md)):** Directly consumes the `comfort_factor` modifier slot for gestational breast tenderness / mastalgia (`0.35–1.00×`) and layers dual age-modulated male `partner_breast_affinity` willingness onto pair evaluation without ever bypassing `0 DP` or refractory lockout.
   - **`#51` (`docs/domain/data-models.md`):** Pins exact normalized PostgreSQL 19+ columns on `character_registry.character_intercourse_profiles` and `character_registry.group_desire_checkpoints` with zero cyclic FKs.
   - **`#14` (Character Sheet Template):** Defines the exact AD&D-style top-banner Desire Points box, segmented SVG meter, state badges, male zero-erection callout, and `REALISTIC_FOG`-filtered modifier pills.
   - **`#54` (Phase 0 Audit):** Establishes concrete, testable biological, security, safety, and game-mechanics invariants.
4. **Zero Infrastructure Overhead:** `attr-desire-points` deploys inside existing `character-sheet` / `snet-character-sheet` (Eco Modus Tier 2 `gameplay-sheets`), requiring zero new subnets ([ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)), zero Always-On Tier 0 pods ([ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)), and 100% pure Go 1.27+ ([ADR-0011](ADR-0011-go-as-sole-programming-language.md)).

---

## Consequences

### Positive
- Character Sheets gain an unmistakable AD&D Life Points equivalent (`Current / Max DP`) that makes encounter pacing, satisfaction, male erectile readiness, and recovery immediately intuitive in tabletop play.
- Every biological and psychological health factor already simulated in PrincessPink (`sim-health`, `sim-menstruation`, `sim-gestation`, `sim-prenatal-loss`, `PARTNER_BOND`, medications) becomes tangibly meaningful to Players in everyday role-play.
- Lazy closed-form recovery eliminates PostgreSQL write amplification, keeps `REPLAY_IMMUTABLE` life history uncorrupted via `group_desire_checkpoints`, and preserves Eco Modus scale-to-zero efficiency.
- Biology researchers (`SCIENTIST`, [ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)) gain rich, k-anonymized empirical recovery curves stratified by gender, age, cycle phase, sleep, stress, and obstetric state.

### Trade-offs & Operational Notes
- **Single Authoritative Recovery Evaluator (`character-registry`, Eco Tier 2B):** To guarantee zero cross-module `internal/` Go import violations (`ADR-0011`), zero biological logic inside `libs/`, zero Eco Modus Tier 2B → Tier 2A wake inversions (`ADR-0018`), and zero `1 DP` drift between Character Sheets and simulation gates, **`character-registry`** (which stays awake whenever either sheets or simulations run) is the **single authoritative Desire Points recovery & pair-affinity evaluator** backed by an in-memory cache of SHA-256-verified `desire_reference_curves.sqlite`; both `sim-roleplay` and `attr-desire-points` consume its evaluated `DesirePointsSnapshot` over mTLS gRPC (`EvaluateDesireState` / `ValidateSimulationPairAndTimelines`).
- **Piecewise Integration Across Long Idle Intervals:** When a character has no encounter for simulated days or months, recovery saturates rapidly at `DP_max(T_sim)`; using an in-memory curve cache and short-circuiting immediately once cumulative recovery reaches `DP_max` keeps evaluation latency sub-millisecond in the common saturated case.
- **Strict `REALISTIC_FOG` Discipline on Cycle Cues:** Modifier pills on Player sheets under `REALISTIC_FOG` must present only natural observable cues (e.g., *"Heightened Cycle Readiness"* rather than raw ovulation countdowns, and never revealing concealed pre-implantation conceptions).
- **Phased Delivery (`docs/ROADMAP.md`):** Phase 2 ships the PostgreSQL schema (`character-registry`), minimal v1 `desire_reference_curves.sqlite` baseline dataset, `EvaluateDesireState`, `attr-desire-points`, and the AD&D Desire Points sheet box (`frontend-sheets`, `#14`); Phase 3 expands `desire_reference_curves.sqlite` with full encounter depletion, simulation-start readiness gating, and `sim-roleplay` / `sim-ejaculation` / `sim-lifecycle` integration; Phase 4 completes gestation/postpartum/post-loss/health coupling (`sim-gestation`, `sim-prenatal-loss`, `sim-health`) and `stats-*` biostatistics dashboards.
