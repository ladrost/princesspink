# ADR-0021: Female Breast Size (Visible Appearance Attribute, Lifespan & Pregnancy Dynamics, Mastalgia, Male Desire Coupling & Breast-Cancer Mortality)

- **Status:** Accepted
- **Date:** 2026-12-01
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/Concept.md`](../Concept.md), [`docs/ROADMAP.md`](../ROADMAP.md), [`docs/SETUP.md`](../SETUP.md), [`README.md`](../../README.md), [`AGENTS.md`](../../AGENTS.md), [`SECURITY.md`](../../SECURITY.md), [`CONTRIBUTING.md`](../../CONTRIBUTING.md), [`ADR-0001`](ADR-0001-minimum-postgresql-version.md), [`ADR-0003`](ADR-0003-shared-logging-library.md), [`ADR-0004`](ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0007`](ADR-0007-shared-uuid-utilities.md), [`ADR-0010`](ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0011`](ADR-0011-go-as-sole-programming-language.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0015`](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0019`](ADR-0019-player-experience-and-add-class-level-system.md), [`ADR-0020`](ADR-0020-character-desire-points-and-biological-recovery.md)

---

## Context

PrincessPink models human biology, reproduction, and generational lineage through a pen-and-paper RPG interface strictly governed by a **zero-violence, zero-nudity** Content & Safety Policy (`docs/Concept.md` §1.3). Visible Appearance Attributes currently comprise `eye_color`, `hair_color`, and `skin_color` (`docs/Concept.md` §2.4), each anchored in immutable diploid DNA (`sim-dna`) while evolving naturally across life stages. GitHub Issue [`#78`](https://github.com/ladrost/princesspink/issues/78) introduces **Female Breast Size** as a new female-specific **Visible Appearance Attribute** that connects five tightly linked biological and tabletop systems:

1. **Visible Appearance & Lifespan Age Evolution (`gender == FEMALE`):** Breast size and visible contour/tissue firmness are anchored in polygenic DNA and co-evolve across a female character's lifetime with pubertal maturation (thelarche), body composition (`body_fat_percentage` / `weight_kg`), cumulative parity, and age-related fibroglandular involution and dermal/Cooper's-ligament remodeling (`18` → `70+` years).
2. **Pregnancy Size Change & Postpartum / Post-Loss Involution:** Gestational mammogenesis (driven by escalating estrogen, progesterone, human placental lactogen [hPL], and prolactin) enlarges breast volume progressively across Trimesters 1–3, peaks briefly during early postpartum secretory activation, and undergoes physiological involution across `recovery_end_sim` (or reverts proportionally following natural `PRENATAL_LOSS`). For already-simulated (`REPLAY_IMMUTABLE`) females conceiving validated reappearance pregnancies (`#65`), these gestational changes must reconcile cleanly into the pregnancy-mutable maternal allow-list (`docs/Concept.md` §2.8.3).
3. **Breast Ache / Tenderness (Gestational Mastalgia) During Pregnancy:** Pregnancy-induced breast ache/tenderness peaks prominently in the 1st trimester (providing an authentic, clinically observable early cue under `REALISTIC_FOG`), eases in the 2nd trimester, returns with mechanical heaviness in the 3rd trimester, and spikes transiently during early postpartum engorgement. This directly fulfills the reserved **`comfort_factor` hook** in [ADR-0020](ADR-0020-character-desire-points-and-biological-recovery.md) (`#68`) modulating female Desire Points (`DP`) and `sim-health` sleep/stress load.
4. **Male Partner Willingness for Intercourse (Desire Points) & Age-Dependent Effect on Men:** Empirical human psychophysiology shows substantial individual diversity in male partner preferences alongside age-dependent modulation on **both** sides: as a woman's visible breast size and age-related firmness/contour change across her lifespan (and temporarily during pregnancy), and as a man's own chronological age shifts his relative reliance from acute visual arousal cues (highest in late teens/20s) toward emotional bonding (`PARTNER_BOND`) and own-age-cohort adaptation in midlife and older age, a male character's liking (or disliking) of a female partner's visible appearance modulates his pair-context **Desire Points** and willingness to initiate intercourse—while strictly honoring [ADR-0020](ADR-0020-character-desire-points-and-biological-recovery.md)'s non-bypassable `0 DP` (`SATISFIED`) and male refractory zero-erection invariants.
5. **Epidemiologically Grounded Effects on Natural Mortality (Breast Cancer):** Peer-reviewed epidemiology links fibroglandular breast size/tissue density, hereditary autosomal susceptibility loci (inherited from both mothers and fathers), advancing age, cumulative ovulatory estrogen exposure (menarche-to-climacterium span), parity and age at first full-term live birth, postmenopausal adiposity (`BMI` / `visceral_fat_rating`) vs. aerobic/muscular conditioning, active hormonal contraception, and clinical care era (`HISTORICAL` / `STANDARD` / `ADVANCED`) to competing-risk **natural breast-cancer mortality** (`sim-mortality`), recorded strictly as non-graphic natural clinical cause metadata.
6. **Non-Negotiable Safety, Privacy & Architectural Guardrails:**
   - **Zero Nudity & Head-and-Shoulders-Only Portraits (`Concept §1.3`):** `portrait-renderer` and `attr-portrait-traits` **must never receive or depict** breast attributes. Portraits remain strictly comic-art head-and-shoulders face portraits, and sheet displays remain strictly clinical, neutral, and abstract.
   - **Pre-Pubertal & Minor Child-Safety Lock (`PRE_PUBERTAL` / Adult Floor `>= 18`):** Pre-thelarche girls have strictly `0 mL` / `PRE_PUBERTAL` (hidden on sheets as `N/A — Pre-Pubertal`), and **all characters under `18` simulated years (`PRE_PUBERTAL` or `ADOLESCENT_MATURING` / `DEVELOPING`) of either sex are unconditionally excluded from all partner-attraction (`partner_breast_affinity = 0.0`), male visual preference activation, and Desire Point / intercourse simulation calculations**.
   - **Zero Hardcoded Magic Numbers, `REPLAY_IMMUTABLE` Safety, Cross-Owner Redaction & Eco Modus:** All biological, obstetric, attraction, and actuarial hazard curves reside in versioned read-only SQLite (`mammary_reference_curves.sqlite`); `RedactedLineageNode` remains strictly `(uuid, name, date_of_birth)` only (`#28`); `attr-breast-size` runs inside Eco Modus Tier 2 `gameplay-sheets` with zero polling ([ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)); and AD&D Player class levels never distort mammary biology or mortality ([ADR-0019](ADR-0019-player-experience-and-add-class-level-system.md)).

---

## Decision

PrincessPink introduces **Female Breast Size** as a clinical, zero-nudity **Visible Appearance Attribute** modeled in **`character_registry.character_breast_profiles`** (`gender == FEMALE`), paired with immutable encrypted individual male visual preference traits on **`character_registry.character_male_reproductive_profiles`** (`gender == MALE`), non-graphic `natural_cause_category` metadata on **`character_registry.characters`**, a dedicated independently versioned pure-Go attribute microservice **`attr-breast-size`** (`services/attr-breast-size/`, `character-sheet` namespace / `snet-character-sheet`, Eco Modus Tier 2 `gameplay-sheets`), and an `ML-DSA-65` + `SHA-384`-verified read-only SQLite reference dataset **`mammary_reference_curves.sqlite`** consumed by `sim-lifecycle`, `sim-gestation`, `sim-health`, `sim-mortality`, `sim-character-generator`, `sim-roleplay`, `attr-breast-size`, and `attr-desire-points` ([ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)).

---

### 1. Clinical Visible Appearance Attribute & Lifespan Age Trajectory (`gender == FEMALE`)

#### 1.1 Immutable Polygenic Genetic Foundation (`sim-dna`)
Every character's immutable 23-pair diploid `GENOME` carries autosomal loci governing mammary development, connective-tissue aging, and hereditary cancer risk. **Crucially, both `MALE` and `FEMALE` characters carry and transmit these autosomal alleles via Mendelian inheritance to offspring** (allowing paternal-lineage inheritance of breast-size potential and hereditary cancer susceptibility to daughters), while mammary phenotypic expression (`CHARACTER_BREAST_PROFILE`) occurs strictly for `gender == FEMALE`:

- `breast_genetic_baseline` (`REAL [0.00 .. 1.00]`): Polygenic baseline mammary fibroglandular and stromal volume potential.
- `breast_tissue_elasticity_gene` (`REAL [0.75 .. 1.25]`): Polygenic dermal collagen and Cooper's suspensory ligament resilience factor governing how gracefully visible firmness ages across decades and pregnancies.
- `fibroglandular_density_gene` (`REAL [0.00 .. 1.00]`): Heritable mammographic/fibroglandular parenchyma density propensity (an independent epidemiological driver of breast-cancer hazard).
- `breast_cancer_genetic_risk` (`REAL [0.50 .. 10.00]`): Combined polygenic risk score (`PRS`, `0.60–1.80×`) multiplied by rare autosomal-dominant high-penetrance carrier status (`BRCA1`/`BRCA2`-analogous discrete locus in `GENOME`, ~`0.2–0.5%` population carrier rate in Hardy-Weinberg founder tables, `3.5–6.0×`)—stored as a read-only projection from immutable `GENOME` and **never** exposed in `sheet-aggregator` DTOs or to Players under `REALISTIC_FOG`.

#### 1.2 Standardized Clinical Volume & Visible Size Bands (`mammary_reference_curves.sqlite`)
Canonical simulation math operates on continuous unilateral estimated volume (`breast_volume_ml`, in milliliters `mL`), mapped via versioned SQLite chest-frame (`height_cm`, `BMI`) thresholds to standardized, zero-nudity clinical visible-appearance bands:

| `breast_size_band` | Clinical Label (Sheet Display) | Typical Unilateral Volume (`mL`) | Clinical Context |
| :--- | :--- | :---: | :--- |
| **`PRE_PUBERTAL`** | `N/A — Pre-Pubertal` *(section hidden)* | `0` | Hard child-safety lock prior to pubertal thelarche (Tanner Stage I). |
| **`DEVELOPING`** | `Developing (Adolescent)` | `20 – 179` | Pubertal Tanner II–V maturation (`age_years < 18`); switches deterministically to adult band (`VERY_SMALL`..`VERY_LARGE`) upon reaching age `18`. Excluded from all attraction math. |
| **`VERY_SMALL`** | `Very Small (Clinical Band AA)` | `< 180` *(adult `>= 18`)* | Low baseline fibroglandular + adipose volume. |
| **`SMALL`** | `Small (Clinical Band A)` | `180 – 299` | Compact adult volume. |
| **`SMALL_MEDIUM`** | `Small-Medium (Clinical Band B)` | `300 – 449` | Moderate-compact adult volume. |
| **`MEDIUM`** | `Medium (Clinical Band C)` | `450 – 649` | Population median adult volume band. |
| **`MEDIUM_LARGE`** | `Medium-Large (Clinical Band D)` | `650 – 899` | Above-median adult volume band. |
| **`LARGE`** | `Large (Clinical Band DD/E)` | `900 – 1,199` | High adult volume; higher gestational ligament load. |
| **`VERY_LARGE`** | `Very Large (Clinical Band F/G+)` | `>= 1,200` | Clinically macromastic range; subtle chronic postural/sleep load if `muscle_condition == WEAK`. |

#### 1.3 Age-Evolving Visible Appearance & Tissue Firmness (`breast_age_appearance_stage`, `breast_firmness_index`)
Reflecting real human mammary histology (fibroglandular-to-adipose composition shift, dermal collagen decline, and Cooper's suspensory ligament stretching from age, parity, and weight swings), **visible appearance changes continuously with age**:

| `breast_age_appearance_stage` | Typical Age / State | Typical `breast_firmness_index` (`0–100`) | Biological & Visible Appearance Evolution |
| :--- | :--- | :---: | :--- |
| **`PRE_PUBERTAL`** | Pre-thelarche childhood | `0` *(N/A)* | Child-safety lock; no mammary development or adult appearance state. |
| **`ADOLESCENT_MATURING`** | Thelarche (~9–12) → ~17 yrs | `80 – 95` | Estrogen-driven Tanner II–V ductal/stromal growth toward genetic adult baseline; dense fibroglandular parenchyma. |
| **`YOUTHFUL_FIRM`** | Young adulthood (~18–29 yrs) | `75 – 95` | Peak dermal collagen and ligament elasticity (`Regnault Grade 0`); highest glandular-to-adipose ratio; responsive to `body_fat_percentage` and luteal fluid retention (`+3%–7%`). |
| **`MATURE_BALANCED`** | Mid-adulthood (~30–44 yrs) | `55 – 80` | Gradual collagen softening (`Grade 0–I`), modulated by cumulative full-term parity, `breast_tissue_elasticity_gene`, adult `body_fat_percentage` trajectory, and `muscle_condition` postural support. |
| **`PERIMENOPAUSAL_INVOLUTING`** | Perimenopause (~45–54 yrs) | `35 – 62` | Fluctuating ovarian steroids initiate progressive lobular involution replaced partially by adipose tissue (`Grade I–II`); total volume rises modestly if adult `BMI` increases or softens if lean. |
| **`POSTMENOPAUSAL_ATROPHIC`** | `CLIMACTERIC` *(takes precedence over age)* or `~55+ → 70+` yrs | `15 – 45` | Post-climacteric glandular atrophy (predominantly adipose/stromal tissue, lower mammographic density), reduced ligament tone (`Grade II–III`), and gradual late-life volume tapering alongside geriatric body-composition decline. *(Whenever `climacterium_state == CLIMACTERIC` occurs early, e.g. age 42, this stage immediately takes precedence over chronological age.)* |

```text
// Deterministic volume & firmness evaluation (zero hardcoded constants — all curves from mammary_reference_curves.sqlite)
if age_years < thelarche_age(character):
    breast_volume_ml = 0; breast_firmness_index = 0; band = PRE_PUBERTAL
else:
    V_nonpreg = BaseAdultVolume_curve(breast_genetic_baseline, height_cm)
              * PubertalMaturation_curve(age_years, thelarche_age)
              * AdiposityElasticity_curve(body_fat_percentage, age_years)
              * LifespanInvolution_curve(age_years, climacterium_state)
              * ParityRemodeling_curve(live_birth_parity, breast_tissue_elasticity_gene)
              * CycleAndPillFullness_curve(ovarian_cycle_phase, contraception_pill_active)
    breast_volume_ml = clamp(V_nonpreg + pregnancy_volume_delta_ml(T_sim), 20.0, 2600.0)

    firmness_raw = AgeFirmness_curve(age_years, climacterium_state)
                 * breast_tissue_elasticity_gene
                 * ParityLigament_curve(live_birth_parity, peak_gestational_delta_ml)
                 * WeightSwing_curve(cumulative_large_weight_swings_kg)
                 * PostureAndFitness_curve(muscle_condition, heart_health, sleep_recovery_quality)
    breast_firmness_index = clamp(round(firmness_raw), 10, 98)
```

---

### 2. Pregnancy Breast Size Change, Gestational Mastalgia (Breast Ache) & `REPLAY_IMMUTABLE` Reconciliation

During pregnancy and postpartum/post-loss recovery (`sim-gestation`, `sim-prenatal-loss`, `sim-health`), escalating placental steroids, hPL, and prolactin drive deterministic **volume expansion (`pregnancy_volume_delta_ml`)** and **clinical breast ache / mastalgia (`breast_ache_severity` & `breast_ache_score` `0–100`)**—which **maps via a single monotone function `ComfortFactor(breast_ache_score)` directly into the reserved `F_clinical_comfort` hook in [ADR-0020](ADR-0020-character-desire-points-and-biological-recovery.md) (applied once, zero double-counting)**:

| Obstetric / Cycle Phase | Volume Change (`pregnancy_volume_delta`) | Typical Integer Band Shift *(Derived from Total mL)* | Breast Ache (`breast_ache_severity` / `0–100`) | Desire Points `comfort_factor` ([ADR-0020](ADR-0020-character-desire-points-and-biological-recovery.md)) | `REALISTIC_FOG` & Health Effects |
| :--- | :---: | :---: | :---: | :---: | :--- |
| **Non-Pregnant Baseline (Follicular)** | `0%` | `0` | `NONE` (`0–9`) | `1.00` | Resting baseline. |
| **Non-Pregnant Late Luteal (Premenstrual)** | `+3% to +7%` | `0` | `NONE`–`MODERATE` (`5–45`, cyclic overlap in ~15% of cycles) | `0.80–1.00` | Mild-to-moderate cyclic premenstrual fullness/tenderness (overlaps low T1 scores so `REALISTIC_FOG` tenderness stays a probabilistic cue rather than a deterministic spoiler). |
| **1st Trimester (Weeks 1–12)** | **`+12% to +25%`** | `0 to +1` | **`MILD`–`SEVERE`** (`35–78`, peak wks 6–10; stronger in nulliparas & twins) | **`0.62–0.86`** | **Authentic `REALISTIC_FOG` Early Cue:** Before pregnancy is clinically confirmed, transient volume folds silently into total volume and sheets display neutral *"Breast Tenderness"* without revealing pregnancy labels or raw numeric multipliers; mild `sleep_recovery_quality` attenuation if `SEVERE`. |
| **2nd Trimester (Weeks 13–27)** | **`+25% to +45%`** | `+1` | `NONE`–`MILD` (`8–32`; `MODERATE` if rapid/macromastic) | `0.88–0.99` | Endocrine stabilization eases acute mastalgia cleanly (aligning with `ADR-0020`'s 2nd-trimester desire rebound). |
| **3rd Trimester (Weeks 28–40+)** | **`+35% to +65%`** *(+10–15% for twins)* | `+1 to +2` | `MILD`–`MODERATE` (`25–62`; `SEVERE` in `VERY_LARGE`/twins) | `0.72–0.90` | Mechanical ligament tension and colostrum fullness compound late-gestation sleep/stamina load. |
| **Early Postpartum Engorgement (Days 2–28 Post-`LIVE_BIRTH`)** | **`+45% to +75%`** *(peak days 3–10; tapers across first 2–6 wks to `recovery_end_sim`)* | `+1 to +2` | **`SEVERE`–`ACUTE_ENGORGEMENT`** (`70–95` days 3–10, tapering rapidly) | **`0.35–0.58`** | Secretory activation engorgement compounds postpartum hyperprolactinemia (`ADR-0020`); tapers cleanly to `NONE` by `recovery_end_sim`. |
| **Post-`PRENATAL_LOSS` Recovery (`[resolved_at_sim, recovery_end_sim]`)** | Reverts proportionally to `loss_stage` (`0%` pre-implantation; 1–3 wks early loss; 3–6 wks late loss; 6–10 wks stillbirth w/ brief prolactin fullness) | Reverts to `0` | `NONE` (pre-impl.) → `MILD`/`MODERATE` → brief `SEVERE` (stillbirth), resolving by `recovery_end_sim` | `0.50–0.95` *(stage-scaled)* | Converges smoothly back to non-pregnant baseline at `recovery_end_sim`. |

- **Post-Pregnancy Parity Remodeling (`LIVE_PRIMARY` Only):** Each full-term live birth leaves a bounded permanent parity remodeling step in `LIVE_PRIMARY` mode (minor baseline volume shift `-5% to +10%` tied to postpartum weight trajectory, plus permanent `breast_firmness_index` softening `-3 to -8 pts` scaled by `breast_tissue_elasticity_gene` and gestational volume delta).
- **`REPLAY_IMMUTABLE` Scoped Reappearance-Pregnancy Reconciliation (`Concept §2.8.3`, `#65`):**
  - When an already-simulated (`REPLAY_IMMUTABLE`) female conceives a validated reappearance pregnancy (`PREGNANCY.is_reappearance_pregnancy == true`), **`breast_volume_ml`, `breast_size_band`, `pregnancy_volume_delta_ml`, `breast_ache_severity`, and `breast_ache_score` are explicitly included in the pregnancy-mutable maternal allow-list** across `[PREGNANCY.started_at_sim, PREGNANCY.recovery_end_sim]` (`pregnancy_id = PREGNANCY.id`, `is_reappearance_pregnancy_write = true`, `change_source = REAPPEARANCE_GESTATION | REAPPEARANCE_PRENATAL_LOSS`).
  - At `PREGNANCY.recovery_end_sim`, all transient gestational volume and mastalgia values converge cleanly back to her sealed non-pregnant baseline trajectory (`GetCharacterStateAtSimTick`), while her non-pregnancy baseline volume, `breast_genetic_baseline`, `breast_tissue_elasticity_gene`, `fibroglandular_density_gene`, `breast_cancer_genetic_risk`, non-pregnancy aging curve, and **`date_of_death`** remain **100% immutable**.

---

### 3. Male Partner Preference, Willingness for Intercourse (Desire Points) & Age-Dependent Effect on Men

To model realistic human interpersonal attraction without uniform stereotypes, sexualized language, or violation of [ADR-0020](ADR-0020-character-desire-points-and-biological-recovery.md)'s consensual `0 DP` gate:

#### 3.1 Immutable Individual Male Visual Preference Profile (`CHARACTER_INTERCOURSE_PROFILE`, `gender == MALE`)
Synthesized deterministically at conception (`sim-dna` / `sim-lifecycle`) or founder generation (`sim-character-generator`) from versioned population distributions in `mammary_reference_curves.sqlite` (strictly `NULL` for females; completely inactive and hidden before adult age `18` as `N/A — Pre-Adult`):

- **`preferred_breast_size_band`** (`VERY_SMALL` .. `VERY_LARGE`): Each male character's favored clinical visible size center (population distribution centered around `MEDIUM`/`MEDIUM_LARGE` while preserving genuine diversity across smaller and larger bands).
- **`breast_preference_tolerance`** (`REAL [1.0 .. 3.0]` clinical bands): Breadth of his attraction curve (broad-preference men respond positively across a wide range of sizes; narrow-preference men show sharper affinity around their favored band).
- **`breast_visual_salience`** (`REAL [0.20 .. 1.00]`): Individual weighting of visual breast appearance relative to relational `PARTNER_BOND` synchrony, somatic health, and tonic endocrine drive.

#### 3.2 Dual Age-Dependent Visual Affinity Equation (`partner_breast_affinity ∈ [-1.0, +1.0]`)
Both the **female character's age-evolving visible appearance** (size + firmness/contour stage + active gestational size shift) AND the **male character's own chronological age** (visual reactivity peaking in late teens/20s and attenuating gradually with age as `PARTNER_BOND` intimacy and own-age-cohort adaptation grow in weight) determine deterministic `partner_breast_affinity(male, female, T_sim)` lazily on demand (zero RNG, zero DB polling):

```text
if male.age_years(T_sim) < 18 || female.age_years(T_sim) < 18
   || female.breast_size_band(T_sim) in (PRE_PUBERTAL, DEVELOPING)
   || female.breast_age_appearance_stage(T_sim) in (PRE_PUBERTAL, ADOLESCENT_MATURING):
    partner_breast_affinity = 0.0   // Hard child/minor safety lock (simulations require both adults >= 18)
else:
    // 1. Visible adult size match (band_index in [0..6] for VERY_SMALL..VERY_LARGE, incl. gestational shift)
    size_distance = abs(band_index(female.breast_size_band(T_sim)) - band_index(male.preferred_breast_size_band))
    S_size_match  = exp(-0.5 * (size_distance / male.breast_preference_tolerance)^2)     // [0.0 .. 1.0]

    // 2. Age-dependent visible contour/firmness cue, adapted by male's own age cohort & PARTNER_BOND
    //    (synchrony_score defaults to 0 for unbonded / PLAYER_STANDALONE pairs)
    S_age_visual  = AgeVisualCurve(
                        female.breast_age_appearance_stage(T_sim),
                        female.breast_firmness_index(T_sim),
                        male.age_years(T_sim),
                        partner_bond.synchrony_score)                                    // [0.0 .. 1.0]

    // 3. Male age-dependent visual reactivity (smooth curve: peaks ~1.20x at age 18-29, tapers to ~0.65-0.80x at 60+)
    A_male_age    = MaleVisualReactivityCurve(male.age_years(T_sim))                     // [0.65 .. 1.25]

    // 4. Composite deterministic affinity bounded to [-1.0, +1.0] (w_size + w_age = 1.0 from SQLite, e.g. 0.65 / 0.35)
    raw_affinity  = male.breast_visual_salience * A_male_age
                  * (w_size * (2.0 * S_size_match - 1.0) + w_age * (2.0 * S_age_visual - 1.0))
    // High PARTNER_BOND.synchrony_score softens negative visual mismatch (BondMismatchBuffer in [0.35 .. 1.00])
    if raw_affinity < 0:
        raw_affinity = raw_affinity * BondMismatchBuffer_curve(partner_bond.synchrony_score)
    partner_breast_affinity = clamp(raw_affinity, -1.0, +1.0)
```

| Male Age Cohort (`male_age_years`) | Visual Reactivity (`A_male_age`) | Own-Age-Cohort & Relational Adaptation (`S_age_visual` + `PARTNER_BOND`) | Emergent Simulation Behavior |
| :--- | :---: | :--- | :--- |
| **Young Adulthood (`18–29`)** | **`1.15 – 1.25×`** *(Peak; smooth spline into 30s)* | Sharpest visual response to `YOUTHFUL_FIRM` contour and exact `preferred_breast_size_band` match; strong visual DP boost when he likes her appearance. | Young adult men respond most strongly to visible appearance cues (and notice pregnancy size increases when aligned with their preference). |
| **Prime Adulthood (`30–44`)** | **`0.95 – 1.10×`** | Balanced visual reactivity; `MATURE_BALANCED` appearance aligns closely with own-age cohort; `PARTNER_BOND` begins buffering size/firmness drift. | Stable partner willingness across long-term relationships; visual preference still noticeably differentiates liked vs. disliked partners. |
| **Midlife (`45–59`)** | **`0.80 – 0.95×`** | Attenuating acute visual salience; rising cohort adaptation reduces visual penalty for `PERIMENOPAUSAL_INVOLUTING` partners when `PARTNER_BOND` is high. | Relational intimacy, cardiovascular fitness, and sleep increasingly outweigh pure visual cues while preference remains perceptible. |
| **Older Adulthood (`60+`)** | **`0.65 – 0.80×`** | Lowest acute visual amplitude; strong cohort adaptation for bonded partners (`POSTMENOPAUSAL_ATROPHIC`); low-bond severe mismatch still dampens marginal DP. | Authentic late-life psychophysiology dominated by health, `PARTNER_BOND`, and refractory recovery rather than teenage visual spikes. |

#### 3.3 Exact Coupling Into Male Desire Points & Intercourse Willingness ([ADR-0020](ADR-0020-character-desire-points-and-biological-recovery.md))
When evaluating a specific **`1 MALE + 1 FEMALE`** pair (in `character-registry.ValidateSimulationPairAndTimelines`, `sim-roleplay.PreviewSimulationEligibility` / `StartReproductionSimulation` / `TriggerGmRoleplayEvent`, and `attr-desire-points` partner preview):

1. **Non-Bypassable `0 DP` & Refractory Guard (Hard Invariant):**
   - If `male.desire_points_current(T_sim) == 0` (`SATISFIED`) **OR** `T_sim < male.desire_refractory_until_sim` (`REFRACTORY_SATISFIED`), **`partner_breast_affinity` NEVER bypasses `0 DP` or produces an erection**—`effective_encounter_dp = 0`, `willing_to_start_intercourse = false`, and `effective_erection_quality = 0` unconditionally.
2. **Pair-Context Effective Encounter Desire Points (`effective_encounter_dp`) & Willingness Gate:**
   - When both characters are adults (`>= 18`), `male.desire_points_current(T_sim) > 0`, and past refractory lockout:
     - **Neutral Dead Zone (`|partner_breast_affinity| < 0.08`):** `delta_dp_partner = 0` (continuous transition with zero jump at `0`).
     - **`partner_breast_affinity >= +0.08` (He Likes Her Visible Appearance):** Adds a bounded positive partner arousal bonus (`delta_dp_partner = round(6 * partner_breast_affinity) ∈ [+1 .. +6 DP]`, capped so `effective_encounter_dp <= male.desire_points_max(T_sim)`) AND adds a bounded central arousal boost (`+3 to +10` pts, capped at `100`) to pair-context `effective_erection_quality`.
     - **`partner_breast_affinity <= -0.08` (Low Affinity / Dislike):** Subtracts a bounded partner unwillingness penalty (`delta_dp_partner = round(8 * partner_breast_affinity) ∈ [-8 .. -1 DP]`, clamped at `>= 0`). **Crucially:** if the male has low residual Desire Points (e.g., `4 / 32 DP`) and strong visual mismatch (`-5 DP`), **`effective_encounter_dp` reaches `0`**, setting **`willing_to_start_intercourse = false`** (`codes.FailedPrecondition`, reason `MALE_UNWILLING_LOW_PARTNER_ATTRACTION`) and **`effective_erection_quality = 0` strictly for that partner**—until his baseline DP recovers higher or `PARTNER_BOND` deepens! Encounter depletion always subtracts from baseline `desire_points_current`.
3. **Pair-Context Male Desire Recovery Velocity (`F_partner_visual`):**
   - Inside an active Group where a `PARTNER_BOND` exists, `partner_breast_affinity` supplies a bounded lazy recovery sub-factor **`F_partner_visual ∈ [0.85 .. 1.18×]`** composed inside [ADR-0020](ADR-0020-character-desire-points-and-biological-recovery.md)'s `F_relational_bond` (`1.00×` in unbonded / standalone baseline), so a male recovers desire modestly faster for a partner whose visible appearance he likes and slower when visual affinity is low—with **zero canonical history mutation** for `REPLAY_IMMUTABLE` characters.

---

### 4. Epidemiologically Grounded Breast-Cancer Natural Mortality Model (`sim-mortality`)

In strict alignment with PrincessPink's **zero-violence, natural biological lifecycle** policy (`Concept §1.3`), `sim-mortality` integrates **breast cancer (`BREAST_NEOPLASM_NATURAL`)** as an explicit competing natural mortality hazard alongside cardiovascular, metabolic, respiratory, infectious, and senescence actuarial hazards (all baseline hazard tables and hazard ratios stored strictly in versioned read-only SQLite `mammary_reference_curves.sqlite` and `sim-mortality` life tables):

$$h_{\text{total}}(a) = h_{\text{other,cause-deleted}}(a) + h_{\text{bc}}(a)$$

$$h_{\text{bc}}(a) = \min\!\Big(h_{\text{bc,cap}}(a),\; h_{\text{bc,base}}(a) \cdot \min(\text{HR}_{\text{cap}},\; \text{HR}_{\text{size\_density}} \cdot \text{HR}_{\text{genetic}} \cdot \text{HR}_{\text{estrogen\_span}} \cdot \text{HR}_{\text{parity}} \cdot \text{HR}_{\text{bmi\_fitness}} \cdot \text{HR}_{\text{pill}}) \cdot M_{\text{care\_tier}}\Big)$$

*(Calibration Law: `h_other,cause-deleted(a)` excludes breast-cancer mortality from the baseline life table to prevent double-counting, `HR_size_density` always evaluates the non-pregnant adult baseline band rather than pregnancy-inflated volume, and fixed-seed `make test-sim` cohort tests verify population lifetime breast-cancer natural mortality stays calibrated to ~`2.5–3.2%` under `STANDARD` care with high-penetrance carrier cumulative lifetime risk capped ~`55–70%` modulated by care tier.)*

| Epidemiological Factor | Biological Mechanism & Source Data in PrincessPink | Modeled Hazard Effect (Versioned SQLite Curves) |
| :--- | :--- | :--- |
| **1. Age Baseline (`h_bc,base(a)`)** | SEER / GLOBOCAN age-specific breast-cancer mortality curve (`gender == FEMALE`). | Strictly **`0`** pre-puberty; negligible `< 25`; gradual rise `30–49`; steep post-50 acceleration across `50–85+`. *(Males carry `< 1%` background risk and primarily transmit autosomal susceptibility alleles to daughters.)* |
| **2. Fibroglandular Breast Size & Tissue Density (`HR_size_density`)** | Higher fibroglandular parenchymal mass & shared IGF-1/estrogen growth loci (Kusano et al., Eriksson et al.) + high mammographic fibroglandular density (`fibroglandular_density_gene`) + modest late-palpation effect in low care tiers. | Modest, realistic gradient across adult clinical bands (**`HR ~ 0.90–0.95`** for `VERY_SMALL`/`SMALL`, `1.00` baseline `MEDIUM`, **`HR ~ 1.10–1.35`** for `LARGE`/`VERY_LARGE` fibroglandular mass), compounded independently by high `fibroglandular_density_gene` (`HR ~ 1.00–1.75`). |
| **3. Immutable Hereditary Risk (`HR_genetic`, `sim-dna`)** | Autosomal polygenic risk score (`PRS`) plus rare autosomal-dominant high-penetrance carrier variants (`BRCA`-analogous, ~`0.2–0.5%` prevalence, 50% Mendelian transmission from **either mother or father**). | `PRS` spans `0.60–1.80×`; rare high-penetrance carriers face markedly elevated earlier-onset hazard (`HR ~ 3.5–6.0×`, modulated by care tier)—discoverable posthumously in `GENETIC_CODEX_ENTRY` and `stats-genetics`. |
| **4. Cumulative Ovulatory Estrogen Span (`HR_estrogen_span`)** | `date_of_first_menstruation` (`sim-menarche`) and `climacterium_date` (`sim-menstruation`). | Early menarche (`< 12`) and late climacterium (`> 53`) modestly elevate hazard (~`+3–4%` per extra ovulatory year); early menopause reduces it proportionally. |
| **5. Parity, Lactation Proxy & Age at First Full-Term Live Birth (`HR_parity`, `PREGNANCY`)** | Full-term mammary lobular terminal differentiation & associated lactation protection (`Rosner–Colditz` model) from `PREGNANCY.outcome == LIVE_BIRTH`. | Protective long-term reduction (~`-7%` per full-term live birth; strongest when first live birth `< 25`); higher relative risk for nulliparity or late first birth (`>= 35`, with realistic brief 5–10 yr post-birth transient bump before long-term protection dominates). |
| **6. Adiposity, Fitness & Pill (`HR_bmi_fitness`, `HR_pill`)** | Post-climacteric adipose aromatase estrogen synthesis (`BMI`, `visceral_fat_rating`, `metabolic_health`; premenopausal high BMI remains neutral/modestly protective per epidemiology), protective physical conditioning (`HEALTHY_SPORTY`, `SPORTY`/`BODY_BUILDER`, `ATHLETIC` `VO2 max`), and active `CONTRACEPTION_PILL`. | Postmenopausal high `BMI`/`IMPAIRED` metabolic: `1.20–1.50×`; `HEALTHY_SPORTY` / `SPORTY` conditioning: `0.78–0.88×` protective; active long-term `CONTRACEPTION_PILL`: transient `1.10–1.18×` decaying cleanly back to `1.00×` within ~`5–10` sim yrs after stopping. |
| **7. Healthcare / Care Tier (`M_care_tier`)** | `GROUP.simulation_config.prenatal_care_tier` / healthcare era (`HISTORICAL` \| `STANDARD` \| `ADVANCED`). | Scales **case-fatality mortality** (not biological incidence): `HISTORICAL` (`1.60–1.90×` case fatality, zero screening/modern oncology), `STANDARD` (`1.00×`), `ADVANCED` (`0.55–0.70×` early screening & targeted therapy). |

- **Non-Graphic Natural Cause Metadata & `REPLAY_IMMUTABLE` Seal:**
  - When a `LIVE_PRIMARY` character reaches natural `DECEASED`, `sim-mortality` records `CHARACTER.natural_cause_category` (`BREAST_NEOPLASM_NATURAL`, `CARDIOVASCULAR_NATURAL`, `SENESCENCE_NATURAL`, `METABOLIC_NATURAL`, `RESPIRATORY_NATURAL`, `INFECTIOUS_NATURAL`, `OTHER_NATURAL` — or `PRENATAL_LOSS` via `sim-prenatal-loss`), never emitting violent or graphic descriptions and never revealing a living character's future `date_of_death` or hidden risk score under `REALISTIC_FOG`.
  - Once `life_simulation_status == COMPLETED` (or during `REPLAY_IMMUTABLE` reappearance, including validated reappearance pregnancies), `sim-mortality` **never** recalculates or modifies sealed `date_of_death` or `natural_cause_category`.

---

### 5. Character Sheet Presentation (`attr-breast-size`), Persistence, Contracts, Statistics & Safety

#### 5.1 Clinical Character Sheet Presentation (`frontend-sheets` / `frontend-gm`, Unblocking `#14`)
Displayed inside the **Visible Appearance** card on authenticated **post-pubertal `FEMALE`** character sheets (strictly behind `frontend-gateway`'s default-deny login wall, `Cache-Control: private, no-store`, strict CSP, zero `unsafe-inline` scripts):

```text
CLINICAL_TRANSPARENT / Confirmed Pregnancy / GM Supervisory View:
+---------------------------------------------------------------------------+
|  VISIBLE APPEARANCE                                                       |
|  ==================                                                       |
|  Eye Color:   Hazel        |  Hair Color: Dark Brown  |  Skin: Medium     |
|  Breast Size: Medium-Large (Band D, ~675 mL) [Pregnancy Change: +135 mL]  |
|  Age Contour: Mature Balanced (Firmness 72/100)                           |
|  Clinical Comfort: Breast Tenderness — Moderate (DP Comfort: 0.82x)       |
+---------------------------------------------------------------------------+

REALISTIC_FOG Player View (Unconfirmed Early Pregnancy — Zero Spoiler):
+---------------------------------------------------------------------------+
|  VISIBLE APPEARANCE                                                       |
|  ==================                                                       |
|  Eye Color:   Hazel        |  Hair Color: Dark Brown  |  Skin: Medium     |
|  Breast Size: Medium-Large (Band D, ~675 mL)                              |
|  Age Contour: Mature Balanced (Firmness 72/100)                           |
|  Clinical Comfort: Breast Tenderness — Moderate                           |
+---------------------------------------------------------------------------+

Pre-Pubertal Female Sheet (Hard Child-Safety Lock):
  Breast Size: [Section Hidden / N/A — Pre-Pubertal]

Portrait Renderer Contract (Concept §1.3):
  portrait-renderer receives ONLY attr-portrait-traits (face, eyes, hair, skin,
  age stage, head-and-shoulders framing). attr-breast-size is NEVER passed to
  portrait-renderer under any circumstance.
```

- **Male Sheet Partner-Affinity Note (`frontend-sheets` / `frontend-gm`):** Post-pubertal male sheets show only a single neutral, abstract tabletop summary inside Intercourse / Desire Preferences (e.g., *Partner Visual Preference: Medium–Large (Broad Tolerance)* — hidden pre-puberty as `N/A — Pre-Pubertal`), and encounter precondition previews show neutral partner-affinity Desire Point adjustments (e.g., *Partner Visual Affinity: +3 Effective DP* or *Unwilling — Low Effective Desire (0 DP)*).
- **Cross-Owner Lineage Redaction (`Concept §2.12`):** Breast attributes, mastalgia, male visual preferences, and `natural_cause_category` are **never** returned on `RedactedLineageNode` (strictly `(uuid, name, date_of_birth)` only).

#### 5.2 PostgreSQL 19+ Normalized Schema (`character_registry.*`, [ADR-0001](ADR-0001-minimum-postgresql-version.md), [ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md))
- **`character_registry.character_breast_profiles`** (`character_id` FK PK referencing `characters(id)`, female-only trigger/check):
  - Immutable genetic columns: `breast_genetic_baseline`, `breast_tissue_elasticity_gene`, `fibroglandular_density_gene`, `breast_cancer_genetic_risk_enc` (`ppenc1` AEAD per `ADR-0024`).
  - Dynamic frontier columns: `breast_volume_ml`, `breast_size_band`, `breast_age_appearance_stage`, `breast_firmness_index`, `pregnancy_volume_delta_ml`, `breast_ache_severity`, `breast_ache_score`, `mammary_curve_version`, `updated_at_sim`.
- **`character_registry.character_male_reproductive_profiles`** (for `gender == MALE` per `data-models.md`): `visual_preferences_enc` (`ppenc1` AEAD sealing immutable `preferred_breast_size_band`, `breast_preference_tolerance`, `breast_visual_salience`).
- **`character_registry.characters`** (additive nullable column): `natural_cause_category` (set immutably on `DECEASED` transition).
- **`character_registry.character_attribute_history`**: Delta-only lifetime rows under `APPEARANCE` (`breast_volume_ml`, `breast_size_band`, `breast_age_appearance_stage`, `breast_firmness_index`) and `HEALTH` (`pregnancy_volume_delta_ml`, `breast_ache_severity`, `breast_ache_score`), using `pregnancy_id` + `is_reappearance_pregnancy_write = true` precedence during validated reappearance pregnancies.

#### 5.3 Internal Contracts (`libs/proto`), Telemetry (`ADR-0004`), Biostatistics (`ADR-0015`), Eco Modus (`ADR-0018`) & Gamification (`ADR-0019`)
- **`libs/proto` ([ADR-0005](ADR-0005-shared-grpc-protobuf-contracts.md)):** Additive `BreastProfileSnapshot` and `PartnerVisualAffinity` messages in `princesspink.character.v1` / `attribute.v1` / `simulation.v1` (`buf` `COMMENTS`-linted); canonical NATS event `character.breast.updated` invalidating `sheet-aggregator` caches and feeding de-identified facts into `stats-ingestor`.
- **Observability ([ADR-0004](ADR-0004-shared-opentelemetry-observability.md)):** Low-cardinality Prometheus metrics `princesspink_desire_simulations_blocked_total{reason,gender}` (adding bounded `reason="low_partner_attraction"`) and `princesspink_mortality_natural_cause_total{cause_category,gender}` (zero `character_uuid` / `user_uuid` labels).
- **Biostatistics ([ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)):** De-identified `stats.*` projections enable k-anonymized (`k >= 10`) competing-risk `BREAST_NEOPLASM_NATURAL` survival curves by care tier/parity/size band (`stats-demographics`), gestational volume & mastalgia quantiles (`stats-obstetrics`), age-stratified volume/firmness curves & BMI/mortality correlations (`stats-physiology`), and male age-stratified visual-affinity Desire Point distributions (`stats-reproduction`).
- **Eco Modus ([ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)):** `attr-breast-size` deploys inside existing `character-sheet` / `snet-character-sheet` (Eco Modus Tier 2 `gameplay-sheets`), requiring zero new subnets ([ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)), zero Always-On Tier 0 pods, and zero background polling.
- **Zero Gamification Distortion ([ADR-0019](ADR-0019-player-experience-and-add-class-level-system.md)):** Player AD&D class levels (`1–20`) never modify breast size, firmness, gestational mastalgia, male visual affinity, or breast-cancer mortality hazard; posthumous discovery of hereditary familial breast-cancer patterns may unlock strictly non-distorting `SAGE_GENETICIST` `GENETIC_CODEX_ENTRY` entries without spoiling living characters' `date_of_death`.

```mermaid
stateDiagram-v2
    [*] --> PRE_PUBERTAL : Birth / Pre-Pubertal Founder (0 mL, Hidden, Child-Safety Lock)
    PRE_PUBERTAL --> ADOLESCENT_MATURING : Pubertal Thelarche (Tanner II-V, Under 18 — Attraction Locked)
    ADOLESCENT_MATURING --> YOUTHFUL_FIRM : Adult Maturation (~18-29 yrs, Peak Firmness)
    YOUTHFUL_FIRM --> MATURE_BALANCED : Mid-Adulthood & Parity Remodeling (~30-44 yrs)
    MATURE_BALANCED --> PERIMENOPAUSAL_INVOLUTING : Perimenopausal Estrogen Shift (~45-54 yrs)
    PERIMENOPAUSAL_INVOLUTING --> POSTMENOPAUSAL_ATROPHIC : Climacterium / Menopause (55+ yrs)

    state "Active Pregnancy Overlay (LIVE_PRIMARY or Validated REPLAY_IMMUTABLE)" as PregOverlay {
        [*] --> T1_Growth_Mastalgia : Conception -> T1 (+12-25% vol, MODERATE-SEVERE ache, DP comfort 0.62-0.85x)
        T1_Growth_Mastalgia --> T2_Growth_Relief : T2 (+25-45% vol, NONE-MILD ache, DP comfort 0.88-0.98x)
        T2_Growth_Relief --> T3_Peak_Load : T3 (+35-65% vol, MILD-MODERATE ache, DP comfort 0.72-0.90x)
        T3_Peak_Load --> Postpartum_Engorgement : LIVE_BIRTH (+45-75% peak, SEVERE/ACUTE ache, DP comfort 0.35-0.58x)
        T1_Growth_Mastalgia --> PostLoss_Reversion : PRENATAL_LOSS (Proportional reversion)
        T2_Growth_Relief --> PostLoss_Reversion : PRENATAL_LOSS (Proportional reversion)
        T3_Peak_Load --> PostLoss_Reversion : PRENATAL_LOSS / STILLBIRTH
        Postpartum_Engorgement --> [*] : recovery_end_sim (Involution complete)
        PostLoss_Reversion --> [*] : recovery_end_sim (Involution complete)
    }

    YOUTHFUL_FIRM --> PregOverlay : Conception (Fertile Window)
    MATURE_BALANCED --> PregOverlay : Conception (Fertile Window)
    PERIMENOPAUSAL_INVOLUTING --> PregOverlay : Conception (Pre-Climacterium)
    PregOverlay --> YOUTHFUL_FIRM : Converge to Age Stage (LIVE_PRIMARY parity step / REPLAY_IMMUTABLE baseline)
    PregOverlay --> MATURE_BALANCED : Converge to Age Stage
    PregOverlay --> PERIMENOPAUSAL_INVOLUTING : Converge to Age Stage

    PRE_PUBERTAL --> DECEASED : Natural Mortality
    ADOLESCENT_MATURING --> DECEASED : Natural Mortality
    YOUTHFUL_FIRM --> DECEASED : Natural Mortality (incl. competing BREAST_NEOPLASM_NATURAL)
    MATURE_BALANCED --> DECEASED : Natural Mortality (incl. competing BREAST_NEOPLASM_NATURAL)
    PERIMENOPAUSAL_INVOLUTING --> DECEASED : Natural Mortality (incl. competing BREAST_NEOPLASM_NATURAL)
    POSTMENOPAUSAL_ATROPHIC --> DECEASED : Natural Mortality (incl. competing BREAST_NEOPLASM_NATURAL)
```

```mermaid
sequenceDiagram
    participant Caller as GM (GROUP) or Mutual-Owner Player (PLAYER_STANDALONE)
    participant RP as sim-roleplay (snet-simulation)
    participant Reg as character-registry (PG 19+ & Single Desire/Affinity Evaluator)
    participant Gest as sim-gestation & sim-health
    participant Mort as sim-mortality (mammary_reference_curves.sqlite)

    Note over Caller,Reg: 1. Pair Willingness Evaluation (Adult >= 18 + Male Visual Preference + Female Mastalgia Comfort)
    Caller->>RP: PreviewSimulationEligibility / StartReproductionSimulation (male_id, female_id, T_sim)
    RP->>Reg: ValidateSimulationPairAndTimelines (FOR UPDATE canonical UUID order)
    Reg->>Reg: Enforce age >= 18 & resolve Female DP(T_sim) using breast_ache comfort_factor (0.35-1.00x)
    Reg->>Reg: Resolve Male DP(T_sim) & partner_breast_affinity(male_pref, male_age, female_size_at_T_sim, female_age_stage, partner_bond)
    alt Under 18 (Pre-Adult)
        Reg-->>Caller: FailedPrecondition (PRE_ADULT_BLOCKED)
    else Male Refractory Lockout
        Reg-->>Caller: FailedPrecondition (MALE_REFRACTORY_LOCKOUT, effective_erection=0)
    else Male baseline DP == 0
        Reg-->>Caller: FailedPrecondition (MALE_NO_ERECTION_ZERO_DESIRE - visual affinity NEVER bypasses 0 DP)
    else Female DP == 0 (e.g. Satisfied or Severe Mastalgia/Postpartum Suppression)
        Reg-->>Caller: FailedPrecondition (CHARACTER_SATISFIED_ZERO_DESIRE)
    else Male effective_encounter_dp <= 0 (Low Baseline DP + Strong Negative Visual Affinity)
        Reg-->>Caller: FailedPrecondition (MALE_UNWILLING_LOW_PARTNER_ATTRACTION, effective_erection=0)
    else Both Willing & Fertile
        RP->>Gest: Proceed with 2-character reproduction pipeline (applying bounded arousal/erection modifier when liked)
    end

    Note over Gest,Mort: 2. Pregnancy Mammogenesis, Mastalgia & Competing-Risk Breast-Cancer Mortality
    Gest->>Reg: Append pregnancy_volume_delta_ml & breast_ache_score (pregnancy_id precedence if REPLAY_IMMUTABLE)
    Reg-->>RP: Emit character.breast.updated (invalidate sheet-aggregator; filtered under REALISTIC_FOG)
    opt LIVE_PRIMARY Female Only (Never Recalculated if REPLAY_IMMUTABLE)
        Gest->>Mort: Live birth parity / age-at-first-birth / longitudinal size & BMI update (deterministic seed (group_id, sim_tick, event_id))
        Mort->>Reg: Reassess competing natural hazard h_total = h_other,cause-deleted + h_bc (record natural_cause_category upon DECEASED)
    end
```

---

## Options Considered

| Option | Description | Evaluation |
| :--- | :--- | :--- |
| **1. Dedicated Clinical `CHARACTER_BREAST_PROFILE` + `attr-breast-size` + Per-Male Preference + `mammary_reference_curves.sqlite`** | Model female breast size as a continuous clinical volume (`mL`) mapped to standardized clinical bands and age-contour firmness stages, with pregnancy growth/mastalgia plugging into `ADR-0020`'s `comfort_factor` hook, diverse immutable per-male visual preferences modulated by both female & male age + `PARTNER_BOND`, competing-risk breast-cancer natural mortality in `sim-mortality`, and zero coupling to head-and-shoulders `portrait-renderer`. | **Selected.** Satisfies every scientific and tabletop requirement of Issue `#78`, strictly upholds zero-nudity and pre-pubertal safety, reconciles cleanly with `REPLAY_IMMUTABLE` pregnancies (`#65`), plugs natively into Desire Points (`ADR-0020`), yields rich k-anonymized epidemiology (`ADR-0015`), and adds zero new subnets or Always-On pods. |
| **2. Static Immutable Cup-Size Enum Only (`A`..`E` Set Once at Puberty)** | Store a single unchanging letter label with no volume curve, age contour, pregnancy shift, mastalgia, or male-age modulation. | **Rejected.** Fails core issue requirements (pregnancy volume change, pregnancy breast ache, age-dependent visible appearance and effect on men, and realistic breast-cancer epidemiology). |
| **3. Render Breast Size Visually Inside `portrait-renderer`** | Extend `portrait-renderer` beyond head-and-shoulders portraits to draw torso/chest contours. | **Rejected (Policy Violation).** Directly violates PrincessPink's non-negotiable **zero-nudity & head-and-shoulders-only comic face portrait** Content & Safety Policy (`Concept §1.3`). |
| **4. Uniform Universal Male Preference ("Bigger Always Better") or Letting Attraction Bypass `0 DP`** | Apply an identical monotonic attraction bonus across all men or allow strong visual attraction to force intercourse at `0 DP` / during refractory lockout. | **Rejected.** Scientifically inaccurate (real human male preferences are diverse and attenuate with male age + partner bonding) and violates `ADR-0020`'s non-consensual `0 DP` block and male refractory zero-erection physiology. |

---

## Rationale & Alignment with PrincessPink Requirements

1. **Strict Zero-Nudity, Child-Safety & Safe-by-Design Visuals (`Concept §1.3`):** Clinical bands, unilateral volume (`mL`), age-contour descriptors, and mastalgia severity maintain a scholarly, non-explicit tabletop tone; `portrait-renderer` remains 100% head-and-shoulders face portraits; and pre-pubertal characters carry an unconditional `PRE_PUBERTAL` lock hidden from sheets and excluded from attraction math.
2. **Deep Cross-System Biological Coherence:** Rather than bolting on an isolated cosmetic string, female breast biology ties directly into existing PrincessPink engines: diploid autosomal inheritance via both parents (`sim-dna`), body composition (`body_fat_percentage`/`weight_kg`), menstrual/contraception hormone curves (`sim-menstruation`), pregnancy mammogenesis & mastalgia (`sim-gestation`/`sim-health`), Desire Points `comfort_factor` & male pair willingness ([ADR-0020](ADR-0020-character-desire-points-and-biological-recovery.md)), parity/age-at-first-birth/fitness/care-tier competing-risk mortality (`sim-mortality`), and k-anonymized research dashboards (`stats-*`, [ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)).
3. **Unblocks Remaining Phase 0 & Phase 2 Deliverables (`#14`, `#51`, `#50`, `#54`):** Completes the final Phase 0 domain attribute design—freezing the complete Character Sheet field contract for `#14`, exact normalized `character_registry.*` tables for `#51`, additive Protobuf contracts for `#50`, and testable biological/safety invariants for `#54`.
4. **Zero Infrastructure Footprint Expansion:** Reuses existing `character-sheet` / `snet-character-sheet` (Eco Modus Tier 2 `gameplay-sheets`), `simulation` / `snet-simulation`, and `statistics` / `snet-statistics` in 100% pure Go 1.27+ ([ADR-0011](ADR-0011-go-as-sole-programming-language.md), [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)).

---

## Consequences

### Positive
- Female Character Sheets gain a realistic, clinical, lifespan-evolving Visible Appearance attribute with authentic pregnancy changes and early-pregnancy mastalgia cues under `REALISTIC_FOG`.
- Fulfilling `ADR-0020`'s `comfort_factor` hook and adding age-modulated male partner visual affinity creates genuinely emergent, biologically realistic tabletop relationship dynamics while strictly respecting `0 DP` satiety and consensual readiness.
- Competing-risk breast-cancer natural mortality connects parity, age at first birth, hereditary diploid genetics (including paternal carrier lineages), body composition, physical conditioning, and healthcare era into measurable population-level survival curves for `SCIENTIST` researchers.

### Trade-offs & Operational Notes
- **Strict `REALISTIC_FOG` Anti-Spoiler Discipline:** Under `REALISTIC_FOG`, `attr-breast-size` must render early 1st-trimester tenderness neutrally (e.g., *"Breast Tenderness: Moderate"*) without prematurely labeling it `"Pregnancy-Related"` until pregnancy is clinically recognized, and must never reveal a living character's hidden `breast_cancer_genetic_risk` or scheduled `date_of_death`.
- **Single-Source Deterministic Curve Dataset (`mammary_reference_curves.sqlite`):** `character-registry` (authoritative comfort/pair-affinity evaluator), `attr-breast-size`, `sim-lifecycle`, `sim-gestation`, `sim-health`, `sim-mortality`, `sim-character-generator`, and `sim-roleplay` must verify SHA-256 checksums and pin the same semantic dataset version (`mammary_curve_version`) during Stage 4 setup ([ADR-0017](ADR-0017-system-setup-and-bootstrap-process.md)) so sheet displays and simulation gates stay 100% synchronized.
- **Phased Delivery (`docs/ROADMAP.md`):** Phase 2 ships the PostgreSQL schema (`character-registry`), minimal v1 `mammary_reference_curves.sqlite` baseline dataset, `attr-breast-size`, and clinical Visible Appearance sheet section (`frontend-sheets`, `#14`); Phase 3 expands `mammary_reference_curves.sqlite` with founder initialization (`sim-character-generator`) and adult male partner visual-affinity Desire Point gating (`sim-roleplay`); Phase 4 completes gestational volume & mastalgia dynamics (`sim-gestation`, `sim-health`), competing-risk breast-cancer natural mortality (`sim-mortality`), `REPLAY_IMMUTABLE` reappearance-pregnancy reconciliation, and `stats-*` epidemiology dashboards.
