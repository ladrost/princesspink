# PrincessPink — Biology Scientist Guide: Mechanistic Grounds, Simulation Architecture, Statistical Value & Research Change Requests

- **Status:** Authoritative Scientific & Biostatistical Guide *(Phased across Phases 1–5 per [`docs/Concept.md` §9](Concept.md#9-phased-implementation-roadmap) and [`docs/ROADMAP.md` §5](ROADMAP.md#5-phased-implementation-plan-phases-05); live in-app `/science/guide` & `/science/change-requests*` dashboards activate in Phase 4)*
- **Last Updated:** 2026-12-15
- **Audience:** Reproductive Biologists, Population Geneticists, Perinatal Epidemiologists, Human Physiologists, Demographers, and Biostatisticians (`SCIENTIST` role)
- **License:** [BSD-3-Clause](../LICENSE)
- **Authoritative Technical References:** [`docs/Concept.md`](Concept.md), [`ADR-0015`](architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0020`](architecture/ADR-0020-character-desire-points-and-biological-recovery.md), [`ADR-0021`](architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md), [`docs/domain/data-models.md`](domain/data-models.md), [`docs/api/README.md`](api/README.md), [`docs/ROADMAP.md`](ROADMAP.md)

---

## Table of Contents

- [1. Scope, Epistemic Framing & Scientific Terminology Crosswalk](#1-scope-epistemic-framing--scientific-terminology-crosswalk)
  - [1.1 Purpose & Target Scientific Questions](#11-purpose--target-scientific-questions)
  - [1.2 Terminology Crosswalk: Platform Abstractions to Biological Concepts](#12-terminology-crosswalk-platform-abstractions-to-biological-concepts)
- [2. Biological Grounds: Mechanistic Foundations & Parameter Provenance](#2-biological-grounds-mechanistic-foundations--parameter-provenance)
  - [2.1 Cryptographic Parameter Provenance (Zero Hardcoded Magic Constants)](#21-cryptographic-parameter-provenance-zero-hardcoded-magic-constants)
  - [2.2 Transmission & Population Genetics (`sim-dna`, `genetics_reference.sqlite`)](#22-transmission--population-genetics-sim-dna-genetics_referencesqlite)
  - [2.3 Gametogenesis, Follicular Atresia & Receptor–Ligand Fertilization (`sim-egg-*`, `sim-ejaculation`, `sim-sperm-race`, `sim-gamete-surface`)](#23-gametogenesis-follicular-atresia--receptorligand-fertilization-sim-egg--sim-ejaculation-sim-sperm-race-sim-gamete-surface)
  - [2.4 Reproductive Neuroendocrinology, Ovarian Cycling & Behavioral Readiness (`sim-menarche`, `sim-menstruation`, `attr-desire-points`)](#24-reproductive-neuroendocrinology-ovarian-cycling--behavioral-readiness-sim-menarche-sim-menstruation-attr-desire-points)
  - [2.5 Mammary Biology, Gestational Mastalgia & Competing-Risk Breast-Neoplasm Mortality (`attr-breast-size`, `mammary_reference_curves.sqlite`, `sim-mortality`)](#25-mammary-biology-gestational-mastalgia--competing-risk-breast-neoplasm-mortality-attr-breast-size-mammary_reference_curvessqlite-sim-mortality)
  - [2.6 Gestation, Perinatal Epidemiology & Natural Prenatal Loss (`sim-birth-date`, `sim-gestation`, `sim-prenatal-loss`)](#26-gestation-perinatal-epidemiology--natural-prenatal-loss-sim-birth-date-sim-gestation-sim-prenatal-loss)
  - [2.7 Human Anthropometrics, Cardiometabolic Physiology & Actuarial Mortality (`sim-health`, `sim-mortality`, `sim-lifecycle`)](#27-human-anthropometrics-cardiometabolic-physiology--actuarial-mortality-sim-health-sim-mortality-sim-lifecycle)
- [3. Computational Mechanics: How Things Are Simulated & Measured](#3-computational-mechanics-how-things-are-simulated--measured)
  - [3.1 Longitudinal Execution Pipeline & Temporal Replay Architecture](#31-longitudinal-execution-pipeline--temporal-replay-architecture)
  - [3.2 Deterministic Stochasticity & Continuous Analytic Integration](#32-deterministic-stochasticity--continuous-analytic-integration)
  - [3.3 Biostatistical Estimators Computed by `stats-*` Microservices](#33-biostatistical-estimators-computed-by-stats--microservices)
  - [3.4 De-Identification & Statistical Disclosure Control (`k >= 10`)](#34-de-identification--statistical-disclosure-control-k--10)
- [4. Scientific Value of the Statistics: Analytical Design & Epistemic Boundaries](#4-scientific-value-of-the-statistics-analytical-design--epistemic-boundaries)
  - [4.1 Why Synthetic Multi-Generational Micro-Simulation Statistics Have Value](#41-why-synthetic-multi-generational-micro-simulation-statistics-have-value)
  - [4.2 Controlling Simulation Confounders & Stratification Discipline](#42-controlling-simulation-confounders--stratification-discipline)
  - [4.3 Explicit Epistemic Boundaries & Non-Clinical Disclaimer](#43-explicit-epistemic-boundaries--non-clinical-disclaimer)
- [5. Requesting Model & Parameter Changes from Current Research (`/science/change-requests`)](#5-requesting-model--parameter-changes-from-current-research-sciencechange-requests)
  - [5.1 Purpose & Read-Only Separation Safety](#51-purpose--read-only-separation-safety)
  - [5.2 End-to-End Change-Request Workflow Inside the Scientist Area](#52-end-to-end-change-request-workflow-inside-the-scientist-area)
  - [5.3 Proposal Structure, Citation Standards & Lifecycle States](#53-proposal-structure-citation-standards--lifecycle-states)
  - [5.4 Review, Fixed-Seed Verification & Signed Release Governance](#54-review-fixed-seed-verification--signed-release-governance)
- [6. Phased Rollout Across PrincessPink's 5 Implementation Phases](#6-phased-rollout-across-the-5-implementation-phases)

---

## 1. Scope, Epistemic Framing & Scientific Terminology Crosswalk

### 1.1 Purpose & Target Scientific Questions

**PrincessPink** models human reproduction, diploid transmission genetics, ovarian and testicular gametogenesis, gestational physiology, natural prenatal loss, anthropometrics, and actuarial survival across multi-generational synthetic human cohorts. Although players interact with individuals through a pen-and-paper tabletop role-playing interface, the underlying simulation kernel is an **explicitly parameterized, stochastic individual-based demographic and physiological micro-simulation** (IBMS) governed by fixed, reproducible biological equations and cryptographically signed empirical reference curves.

This guide serves three functions for biology scientists accessing the authenticated **Scientific Research Observatory** (`/science/*`, `SCIENTIST` role; [`ADR-0015`](architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)):

1. **Mechanistic Transparency (*On Which Grounds It Works*):** Documents the biological hypotheses, physiological compartments, genetic transmission rules, epidemiological risk curves, and signed SQLite reference datasets driving every `sim-*` and `attr-*` microservice.
2. **Methodological Precision (*How Things Are Simulated & Estimated*):** Specifies discrete vs. continuous execution mechanics, deterministic `ChaCha8` PRNG seeding, exact biostatistical estimators (Kaplan-Meier, Hardy-Weinberg $\chi^2$, Wright's $F_{IS}$, Wilson 95% CIs, Cole LMS percentiles, competing-risk hazard attribution), and Statistical Disclosure Control (`k >= 10`).
3. **Closed-Loop Scientific Currency (*Why Statistics Have Value & How to Request Research Updates*):** Explains legitimate research, sensitivity-analysis, and pedagogical uses of the aggregated data, defines mandatory confounder-stratification rules, and establishes the formal in-app **`/science/change-requests`** workflow allowing scientists to propose literature-grounded model recalibrations as reproductive, genetic, or perinatal biology advances.

> **Content & Safety Policy Notice (`Concept.md` §1.3):** Every mechanistic model, variable name, reference table, and statistical endpoint strictly complies with PrincessPink's zero-violence, zero-nudity policy. Mortality occurs exclusively via natural biological processes (`sim-mortality`, `sim-prenatal-loss`), and reproductive variables are represented solely as abstract physiological, endocrine, and clinical parameters.

### 1.2 Terminology Crosswalk: Platform Abstractions to Biological Concepts

To ensure clarity between software engineering documentation and biological literature, the table below maps PrincessPink domain terms to standard scientific terminology:

| Platform Term | Biological / Biostatistical Equivalent | Analytical Representation in `stats.*` / `sim-*` |
| :--- | :--- | :--- |
| **Character (Agent)** | Simulated individual human ($i$) tracked from conception or founder initialization through natural mortality | Keyed non-reversible 48-byte `HMAC-SHA-384` `subject_hash` in `stats.cohort_subjects` (zero direct UUIDs/names) |
| **Group (`GROUP`)** | Isolated demographic/environmental cohort or longitudinal study arm with an independent simulated calendar (`sim_clock`) | Partitioned via cohort variables (`simulation_scope`, `prenatal_care_tier`, `creation_source`) without exposing Group identities |
| **Simulation Tick (`T_sim`)** | Discrete simulated epoch advancing biological clocks (default: 1 simulated year per 24 real hours) | Era-year / chronological age bands (`age_band`, `observation_era_year`, `lifespan_days`) |
| **Parentless Founder (`creation_source`)** | Generation-`0` synthetic baseline individual initialized without ancestral records in-system (`SYSTEM_SEED`, `GM_NPC`, `PLAYER_NEW_FAMILY`, `PLAYER_GROUP_JOIN`) | Genotype drawn from Hardy-Weinberg population allele frequencies; conditional life expectancy strictly $> T_{\text{sim}}$ |
| **`REPLAY_IMMUTABLE` Life History** | Frozen canonical longitudinal trajectory re-entered at $T_{\text{sim}} \in [t_{\text{birth}}, t_{\text{death}})$ with immutable baseline traits; permits only validated female reappearance pregnancies (`[started_at_sim, recovery_end_sim]`) | Stratified explicitly via `simulation_mode` (`LIVE_PRIMARY` vs. `REPLAY_IMMUTABLE`) and `is_reappearance_pregnancy` |
| **Egg-Reserve / Ejaculation SQLite DB** | Individual finite ovarian follicle cohort (`Oocyte` array) and single-event semen cohort (`Spermatozoon` array) | De-identified event aggregates (`surface_fit_non_fastest_win`, `ejaculation_quality_factor`) |
| **Desire Points (`Current / Max DP`)** | Operationalized neuroendocrine & behavioral sexual motivation capacity / satiety floor (`0 DP` = absolute non-initiation; male refractory floor) | `desire_points_max_*`, `desire_recovery_minutes_male`, conditioned on cycle, pregnancy, mastalgia, and allostatic state |
| **AD&D Reproduction Scores (`FER`, `CON`, `VIT`, `HOR`, `REC`, `COM`)** | Gamified ordinal/scaled composite indices (3–18 scale) summarizing latent reproductive reserve, obstetric constitution, cardiorespiratory vitality, HPG endocrine tone, endometrial/mucosal receptivity, and genetic/HLA compatibility | Derived outputs used in tabletop probability checks and documented in `stats-reproduction` / `stats-obstetrics` |
| **`prenatal_care_tier`** | Antenatal care & perinatal screening regime (`HISTORICAL`, `STANDARD`, `ADVANCED`) | Stratification covariate governing RhIg prophylaxis coverage, anomaly/gestational hypertension buffering, and cause-deleted breast-cancer hazard |
| **`roleplay_modifier_class`** | Exogenous experimental perturbation or tabletop modifier (`BASELINE`, `BARRIER_CONDOM`, `BROKEN_CONDOM`, `PILL`, `FORGOTTEN_PILL`, `EMERGENCY_CONTRACEPTION`, `FEMALE_ORGASM_VAGINAL`, `FEMALE_ORGASM_CLITORAL`, `PDE5_INHIBITOR`, etc.) | Mandatory stratification variable in `stats.reproduction_events` so observational strata are never conflated with perturbed trials |

---

## 2. Biological Grounds: Mechanistic Foundations & Parameter Provenance

### 2.1 Cryptographic Parameter Provenance (Zero Hardcoded Magic Constants)

A foundational rule of PrincessPink's software and scientific architecture is that **biological constants, hazard ratios, endocrine curves, and demographic priors must never be hardcoded as arbitrary numbers inside Go source code or runtime environment variables** ([`Concept.md` §5.2](Concept.md#52-local-sqlite-in-simulation-microservices-pure-go-encrypted-at-rest--column-level-cgo_enabled0), [`docs/domain/data-models.md` §6.3](domain/data-models.md#63-versioned-read-only-scientific-reference-sqlite-datasets)).

All quantitative biological assumptions live inside **eight versioned, normalized, read-only SQLite reference datasets** opened strictly as `?mode=ro&immutable=1` and verified cryptographically at microservice startup using **SHA-384** digests and **FIPS 204 `ML-DSA-65`** digital signatures (`libs/crypto`):

1. `genetics_reference.sqlite` — Gene loci, population ABO/RhD & polygenic allele frequencies, zona pellucida / oolemma receptor–ligand affinities, founder demographic priors.
2. `reproduction_cycle_curves.sqlite` — Menarche age distributions, bi-exponential ovarian follicular atresia curves, follicular/luteal hormone curves, male pubertal & lifespan fertility curves, consecutive-ejaculation depletion curves, cervical/uterine sperm attrition, and pharmacological contraception efficacy curves.
3. `desire_reference_curves.sqlite` — Sex- and age-specific baseline Desire Point ceilings (`6–60 DP`), post-orgasm refractory pause distributions, piecewise saturating recovery velocities, and physiological/pharmacological multiplier bounds (`[0.05, 3.00]`).
4. `mammary_reference_curves.sqlite` — Lifespan fibroglandular/adipose volume and firmness contours, trimester/postpartum mammogenesis expansion curves, gestational mastalgia (`breast_ache_score`, `comfort_factor`), male age-dependent visual preference reactivity, and cause-deleted breast-neoplasm annual mortality hazard rates and relative hazard ratios.
5. `obstetrics_prenatal_curves.sqlite` — Gestational duration distributions, stage-stratified baseline prenatal-loss probabilities (`PRE_IMPLANTATION_LOSS`, `EARLY_MISCARRIAGE`, `LATE_MISCARRIAGE`, `STILLBIRTH`), multi-factor odds ratios, and `prenatal_care_tier`-conditioned RhD alloimmunization (`rh_sensitized`) rates.
6. `health_mortality_curves.sqlite` — Sex- and age-specific Cole LMS anthropometric reference tables, resting morning heart-rate (`waking_heart_rate_bpm`) curves by cardiorespiratory conditioning, abridged actuarial mortality tables ($q_x$), and health-indicator hazard ratios.
7. `roleplay_modifier_curves.sqlite` — Mechanistic timing/deposition/peristalsis/barrier-failure parameters for GM-initiated biological perturbations and AD&D check difficulty baselines.
8. `gamification_progression_curves.sqlite` — Strictly non-biological RPG progression tables isolated inside `gamification-service` (never read by `sim-*` or `stats-*`).

Every dataset carries a root `dataset_metadata` row recording `dataset_key`, `semantic_version`, `schema_version`, `content_sha384`, `signature_mldsa65`, `signing_key_id`, `scientific_sources` (structured peer-reviewed citations/DOIs), and `built_at`. Every persisted simulation event and statistical dashboard view stamps both the producing **`service_version`** (e.g., `sim-prenatal-loss v0.4.2`) and **`dataset_semantic_version`**, ensuring exact longitudinal provenance across model updates.

---

### 2.2 Transmission & Population Genetics (`sim-dna`, `genetics_reference.sqlite`)

PrincessPink represents nuclear human inheritance using a **23-pair diploid architecture** (`22` autosomal chromosome pairs plus sex chromosomes `XX` or `XY`):

- **Meiotic Gamete Formation (`sim-egg-reserve`, `sim-ejaculation`, `sim-dna`):**
  During oogenesis and spermatogenesis, each diploid parent genome undergoes simulated meiosis comprising independent assortment across chromosome pairs, intra-chromosomal homologous crossover recombination along linkage maps, and bounded *de novo* point-mutation rates (increasing modestly with paternal age for male spermatogonial divisions). Each resulting oocyte carries `22 autosomes + X`; each spermatozoon carries `22 autosomes + X` or `Y` (~`50:50` primary meiotic segregation, preserving realistic secondary sex ratio perturbations when differential prenatal viability or X/Y transport modifiers apply).
- **Mendelian ABO and RhD Blood Groups:**
  Blood type is resolved permanently at conception (or synthesized for generation-`0` founders) from two classical unlinked Mendelian loci:
  - **ABO locus (chromosome 9q34):** Three-allele codominant/recessive system ($I^A, I^B, i$), mapping $(I^A I^A, I^A i) \to \text{A}$, $(I^B I^B, I^B i) \to \text{B}$, $(I^A I^B) \to \text{AB}$, and $(i i) \to \text{O}$.
  - **RhD locus (chromosome 1p36):** Two-allele dominant/recessive system ($D, d$), mapping $(DD, Dd) \to \text{RhD}^+$ and $(dd) \to \text{RhD}^-$.
  - Founders are sampled directly from population genotype proportions consistent with **Hardy-Weinberg Equilibrium** ($p^2 + 2pq + q^2$), letting scientists verify empirical maintenance of HWE or quantify selection, genetic drift, and assortative/non-random mating deviations across subsequent simulated generations (`G1..Gn`).
- **Polygenic & Sex-Limited Autosomal Inheritance:**
  Stature (`height_cm`), iris/hair/skin pigmentation (including postnatal eumelanin/pheomelanin maturation), baseline metabolic resilience, and female mammary volume/fibroglandular density/hereditary neoplasm susceptibility (`breast_cancer_genetic_risk`) are encoded across **autosomal polygenic loci transmitted equally by both mothers and fathers**, with sex-limited phenotypic expression (e.g., paternal alleles contributing ~50% of a daughter's adult mammary volume and hereditary breast-cancer risk despite unexpressed male phenotype).
- **Embryonic Genetic Viability Load:**
  Chromosomal aneuploidy and lethal recessive homozygote combinations are evaluated at fertilization and implantation, feeding directly into pre-implantation attrition and early first-trimester loss (`sim-prenatal-loss`).

---

### 2.3 Gametogenesis, Follicular Atresia & Receptor–Ligand Fertilization (`sim-egg-*`, `sim-ejaculation`, `sim-sperm-race`, `sim-gamete-surface`)

Unlike simplistic coin-flip fertility models, PrincessPink explicitly decouples **gamete production**, **cervicouterine transport**, **molecular recognition**, and **syngamy**:

1. **Finite Ovarian Reserve & Bi-Exponential Follicular Atresia (`sim-egg-reserve`, `sim-egg-selection`):**
   Every `FEMALE` character receives a persistent, UUID-indexed oocyte database (`egg_reserve_<uuid>.sqlite.enc`) at live birth (or at parentless founder generation after simulating cumulative prior follicular atresia up to founder age). Ovarian reserve declines continuously over chronological time according to a bi-exponential Faddy–Gosden depletion curve that accelerates past ~37.5 years of age. At each ovulatory cycle after menarche, `sim-egg-selection` recruits the dominant follicle (or two follicles in dizygotic `HYPEROVULATION_EVENT` cohorts); when remaining functional follicular reserve crosses the threshold, the character enters perimenopause and **climacterium**, permanently setting `fertility_score = 0` while preserving archived unfertilized oocytes purely for valid pre-climacterium historical reappearance windows (`REPLAY_IMMUTABLE`).
2. **Spermatogenesis Onset, Short-Interval Depletion & PDE5 Pharmacology (`sim-ejaculation`):**
   Males exhibit strictly zero fertility pre-pubertally, initiate spermatogenesis at pubertal onset (`date_of_first_fertility`), reach peak semen quality near age `21` years, and undergo gradual senescence thereafter. Each ejaculation instantiates an event-specific cohort (`ejaculation_<event_uuid>.sqlite.enc`) whose `cell_count`, progressive motility, normal morphology, and viability depend on baseline health, metabolic/allostatic state, and **short-interval consecutive-ejaculation depletion** (`quality_factor` decaying asymptotically until spermatogenic epididymal replenishment).
   - *Pharmacological boundary:* `VIAGRA` (PDE5-inhibitor analog) enhances penile vascular smooth-muscle perfusion (`erection_quality`) strictly downstream of central arousal—it **never induces an erection when central motivation is exhausted (`desire_points_current == 0`) or during absolute post-ejaculatory prolactin/serotonin refractory lockout** ([`ADR-0020`](architecture/ADR-0020-character-desire-points-and-biological-recovery.md)), and it does not prevent consecutive-ejaculation semen depletion.
3. **Cervical Mucus Rheology, Peristalsis & Zona/Oolemma Receptor–Ligand Fit (`sim-sperm-race`, `sim-gamete-surface`):**
   - *Transport attrition:* Ascending spermatozoa face vaginal pH/cervical mucus barriers modulated by ovulatory estrogenization (`lubrication_quality`), progestin thickening (`CONTRACEPTION_PILL`), `vaginismus` completion impedance, and oxytocin-mediated cervicouterine peristalsis.
   - *Orgasm classification asymmetry:* Under `FEMALE_ORGASM` (`sim-roleplay`), **`VAGINAL`** physiological responses model oxytocin-assisted inward uterine peristalsis and receptive timing synergy (`sim-sperm-race` / `sim-conception`), measurably increasing conception odds only when an ovulated viable oocyte is present, whereas **`CLITORAL`** physiological responses apply **zero** upward conception shift (modeling strictly stress/sleep/lubrication/`vaginismus` recovery).
   - *Molecular surface recognition (`sim-gamete-surface`):* Arriving motile spermatozoa must match the oocyte's **zona pellucida (`ZP3`/`ZP2`) and oolemma (`Izumo1`–`Juno`) receptor–ligand compatibility profile**. Consequently, the fastest-arriving spermatozoon (`motility_score`) is rejected (`REJECTED_SURFACE`) if its surface ligand signature fails compatibility thresholds—frequently allowing a moderately slower but receptor-compatible spermatozoon to achieve syngamy (`surface_fit_non_fastest_win = true` in `stats.reproduction_events`).

---

### 2.4 Reproductive Neuroendocrinology, Ovarian Cycling & Behavioral Readiness (`sim-menarche`, `sim-menstruation`, `attr-desire-points`)

- **HPG-Axis Puberty & Menarche (`sim-menarche`):** Female menarche timing is simulated from genetic heritability, childhood somatic growth (`height_cm`, `weight_kg`, body-fat critical mass / leptin proxy), and chronic allostatic stress (`stress_level`). Before first ovulation, `fertility_score` is strictly `0`.
- **Menstrual Cycling & Exogenous Steroids (`sim-menstruation`):** Ovulatory cycle duration and luteal/follicular phase symmetry vary with age, `BMI`, metabolic/immune health, and stress. Active `CONTRACEPTION_PILL` suppresses endogenous gonadotropin peaks and thickens cervical mucus, reducing conception risk substantially; `FORGOTTEN_CONTRACEPTION_PILL` models missed-dose escape ovulation risk, while `EMERGENCY_CONTRACEPTION` models pre-ovulatory LH-surge delay (ineffective once ovulation/implantation has already occurred and attenuated at higher `BMI` strata).
- **Dual-Control Neuroendocrine Desire & Recovery (`attr-desire-points`, [`ADR-0020`](architecture/ADR-0020-character-desire-points-and-biological-recovery.md)):**
  - Every post-pubertal adult (`>= 18` years) carries a bounded dynamic motivational reserve `desire_points_current / desire_points_max` (`6–60 DP`, pre-pubertal children strictly locked to `0 / 0 DP`). At `0 DP` (`SATISFIED`), initiation is unconditionally blocked for both sexes, and males exhibit `effective_erection_quality = 0`.
  - **Sexual dimorphism in recovery:** Male recovery exhibits a **biphasic post-ejaculatory trajectory**—an absolute neuroendocrine refractory lockout (prolactin/serotonin inhibition scaling with age and vascular health) during which recovery rate is `0`, followed by steady androgen/tonic recovery. Female recovery exhibits **dual-control cyclic and responsive dynamics** modulated by follicular/periovulatory estradiol peaks, luteal progesterone attenuation, pregnancy trimester profiles, postpartum/post-loss endocrine involution, `CONTRACEPTION_PILL`, pelvic-floor `vaginismus`, and gestational mastalgia `comfort_factor`.
  - **Systemic physiological modulation:** Both sexes respond multiplicatively (bounded `[0.05, 3.00]`) to restorative sleep (`sleep_recovery_quality`), HPA-axis cortisol load (`stress_level`), cardiometabolic/immune sickness behavior (`heart_health`, `metabolic_health`, `immune_health`), and interpersonal `PARTNER_BOND` synchrony.

---

### 2.5 Mammary Biology, Gestational Mastalgia & Competing-Risk Breast-Neoplasm Mortality (`attr-breast-size`, `mammary_reference_curves.sqlite`, `sim-mortality`)

Modeled strictly with neutral clinical metrics (`CHARACTER_BREAST_PROFILE`, [`ADR-0021`](architecture/ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md); `PRE_PUBERTAL` = `0 mL` locked; never depicted on head-and-shoulders facial portraits):

- **Allometric & Lifespan Remodeling:** Post-thelarche unilateral mammary volume (`breast_volume_ml`, mapped to chest-frame-adjusted clinical bands `VERY_SMALL`..`VERY_LARGE`) reflects autosomal polygenic inheritance (via both parents), adipose fraction (`body_fat_pct`, `BMI`), and parity. Dermal collagen and Cooper's suspensory ligament integrity evolve monotonically across five clinical tissue-contour stages (`ADOLESCENT_MATURING` $\to$ `YOUTHFUL_FIRM` $\to$ `MATURE_BALANCED` $\to$ `PERIMENOPAUSAL_INVOLUTING` $\to$ `POSTMENOPAUSAL_ATROPHIC`), tempered by muscular conditioning (`muscle_condition`) and cumulative rapid weight oscillations.
- **Gestational Mammogenesis & Mastalgia:** Rising hPL, prolactin, estrogen, and progesterone induce progressive glandular expansion across Trimesters 1–3 (`+12%–65%`) peaking in early postpartum (`+45%–75%`) before gradual postpartum or proportional post-loss involution. Early-pregnancy stromal edema and hormonal surges drive **clinical mastalgia (`breast_ache_score`)** peaking in Trimester 1—serving simultaneously as a non-spoilering `REALISTIC_FOG` somatic cue and attenuating Desire Point recovery via `comfort_factor` (`0.35–1.00×`, applied strictly once without double-counting).
- **Dual Age-Modulated Partner Visual Preference:** Adult males (`>= 18` yrs) carry immutable phenotypic preference distributions (`preferred_breast_size_band`, `breast_preference_tolerance`, `breast_visual_salience`). Crucially, visual salience is modulated by **both** the female partner's clinical contour/age stage and **the male's own age-dependent visual reactivity** (peaking at `18–29` yrs and tapering across `45–60+` yrs as `PARTNER_BOND` weighting rises), adjusting pair willingness (`effective_encounter_dp`) without ever overriding `0 DP` satiety or refractory lockouts.
- **Cause-Deleted Breast-Neoplasm Mortality (`sim-mortality`):** Baseline all-cause mortality is cleanly partitioned into $h_{\text{other}}(t)$ and cause-specific breast-neoplasm hazard $h_{\text{bc}}(t)$ (preventing double counting against overall life tables). Relative hazard multipliers in `mammary_reference_curves.sqlite` integrate non-pregnant fibroglandular tissue burden/density propensity, diploid hereditary risk (`breast_cancer_genetic_risk`, transmitted autosomally via both parents), cumulative ovulatory-estrogen exposure span (`climacterium_date - date_of_first_ovulation`), protective parity and younger age at first full-term live birth, postmenopausal adiposity vs. aerobic conditioning, exogenous pill duration, and clinical screening/treatment regime (`prenatal_care_tier` proxy: `HISTORICAL` / `STANDARD` / `ADVANCED`).

---

### 2.6 Gestation, Perinatal Epidemiology & Natural Prenatal Loss (`sim-birth-date`, `sim-gestation`, `sim-prenatal-loss`)

- **Gestational Duration (`sim-birth-date`, `sim-gestation`):** Computes expected delivery timing from conception and LMP dynamics, shifted realistically by nulliparity vs. multiparity, dizygotic twin gestation (`is_multiple_gestation`), maternal hemodynamics, and maternal-fetal compatibility. Maternal physiological state evolves longitudinally across Trimesters 1–3 (`+10–20 bpm` `waking_heart_rate_bpm`, gestational weight gain, blood pressure, mammary expansion/mastalgia) and recovers cleanly over `[delivery_or_loss_sim, recovery_end_sim]`.
- **Stage-Stratified Natural Prenatal Loss (`sim-prenatal-loss`):**
  Enabled by default (`GROUP.simulation_config.prenatal_loss.enabled`) and strictly non-violent, prenatal attrition is stratified into four biologically distinct stages modeled from `obstetrics_prenatal_curves.sqlite`:
  1. **`PRE_IMPLANTATION_LOSS`:** Driven predominantly by gamete quality (diploid viability, oocyte atresia/maternal age, short-interval sperm depletion) and luteal/endometrial receptivity (`HOR`, `REC`).
  2. **`EARLY_MISCARRIAGE` (<12 weeks):** Driven by embryonic chromosomal viability, U-shaped maternal age curve (steeply rising >35 years), advancing paternal age *de novo* load, severe metabolic/immune dysregulation, breakthrough-pill luteal instability, and composite `CON`/`HOR`.
  3. **`LATE_MISCARRIAGE` (12–21 weeks) & `STILLBIRTH` ($\ge 22$ weeks):** Driven by **maternal-fetal RhD alloimmunization** (`rh_sensitized == true` in `RhD-` mothers carrying `RhD+` fetuses), vascular/thrombotic predisposition (modestly higher risk in non-`O` maternal blood groups), maternal hypertension/`heart_health`/BMI extremes, twin gestation, post-term placental senescence ($\ge 42$ weeks), and prior recurrent loss history.
- **RhD Sensitization & Antenatal Prophylaxis:** If an unsensitized `RhD-` female carries or loses an `RhD+` conception (`EARLY_MISCARRIAGE`, `LATE_MISCARRIAGE`, `STILLBIRTH`, or `LIVE_BIRTH`), conversion to persistent `rh_sensitized = true` depends strongly on `prenatal_care_tier`: high sensitization without RhIg prophylaxis in `HISTORICAL`, rare residual conversion in `STANDARD`, and near-zero conversion under full `ADVANCED` prophylaxis—creating clean counterfactual comparisons in `stats-obstetrics`.

---

### 2.7 Human Anthropometrics, Cardiometabolic Physiology & Actuarial Mortality (`sim-health`, `sim-mortality`, `sim-lifecycle`)

- **Anthropometrics & Body Composition (`sim-health`, `attr-height`, `attr-weight`, `attr-bmi`..`attr-bmr`):**
  Growth across infancy, childhood, adolescent pubertal velocity spurts, adult plateau, gestational shifts, and late-life stature contraction follows Cole's Box-Cox **LMS** curves ($L, M, S$). Derived body-composition metrics apply clinical anthropometric equations (BMI, fat mass index / body-fat percentage conditioned on sex, age, and `muscle_condition`, fat-free lean mass, skeletal muscle mass, Watson total body water, estimated mineral bone mass, abdominal visceral fat rating, lean-mass-adjusted Mifflin-St Jeor BMR, and Mosteller/Du Bois BSA).
- **Cardiorespiratory, Metabolic & Immune Dynamics (`sim-health`):**
  Simulates longitudinal `waking_heart_rate_bpm` (neonatal `110–140 bpm` $\to$ childhood `80–110 bpm` $\to$ adult aerobic-stratified bands `45–90+ bpm` $\to$ pregnancy hemodynamic elevation), systolic/diastolic blood pressure (including ABO blood-group modest baseline endothelial variance), estimated $\text{VO}_2\max$, glycemic/metabolic stability, immune maturation & immunosenescence, sleep quality, and allostatic stress load.
- **Actuarial Competing-Risk Survival (`sim-mortality`, `sim-lifecycle`):**
  Computes conditional longevity ($T_{\text{death}} > T_{\text{sim}}$ for founders; unconstrained at birth for conceived offspring) by integrating baseline age-sex mortality hazards $q_x$ from `health_mortality_curves.sqlite` with multiplicative proportional-hazard adjustments from `heart_health`, blood pressure, metabolic/immune/respiratory status, severe BMI/visceral-fat tails, modest non-`O` cardiovascular hazard modifiers, and cause-deleted breast-neoplasm risk (`ADR-0021`). Once a character completes their life simulation (`life_simulation_status == COMPLETED`), their sealed `date_of_death` and `natural_cause_category` remain immutable across any subsequent Group reappearances.

---

## 3. Computational Mechanics: How Things Are Simulated & Measured

### 3.1 Longitudinal Execution Pipeline & Temporal Replay Architecture

```mermaid
flowchart LR
    Gate["1. Pre-Encounter Gate\ncharacter-registry\n(2 Adults >=18, 1M+1F,\nAlive/Fertile at T_sim,\nDP > 0, 6-Gate Window)"]
    Gamete["2. Discrete Gamete Phase\nsim-ejaculation -> SQLite\nsim-egg-selection -> SQLite\nsim-sperm-race & sim-gamete-surface"]
    Syngamy["3. Syngamy & Genetics\nsim-conception + sim-dna\n(Meiosis + ABO/RhD + PRS)"]
    Longitudinal["4. Longitudinal Tick Loop (sim-clock)\nsim-prenatal-loss -> sim-birth-date\nsim-gestation -> sim-health\nsim-mortality -> sim-lifecycle"]
    Ingest["5. De-Identifying CQRS ACL\nNATS SIMULATION_LIFECYCLE -> stats-ingestor\n(Strip PII/UUIDs, 48B HMAC-SHA-384 -> stats.*)"]
    Obs["6. Research Observatory (/science/*)\nstats-aggregator -> 5 stats-* Calculators\n(k >= 10 SDC -> Inline SVG + Audited CSV/JSON)"]

    Gate --> Gamete --> Syngamy --> Longitudinal --> Ingest --> Obs
```

1. **Structural Temporal Consistency (`CHARACTER_ATTRIBUTE_HISTORY` & `REPLAY_IMMUTABLE`):**
   Every dynamic physiological transition is recorded append-only in `character_registry.character_attribute_history` indexed by `(character_id, attribute_key, effective_at_sim)`. When an already-simulated character reappears in a later campaign at an earlier simulated date $T_{\text{sim}} \in [t_{\text{birth}}, t_{\text{death}})$, non-pregnancy baselines and `date_of_death` remain strictly immutable; only validated reappearance pregnancies (`is_reappearance_pregnancy = true`) append allow-listed gestational transitions within `[started_at_sim, recovery_end_sim]` (plus persistent `rh_sensitized`), ensuring longitudinal physiological coherence without rewriting prior life history.
2. **Event-Driven Analytical Projection (`stats-ingestor`):**
   Simulation services publish domain events onto encrypted NATS JetStream (`SIMULATION_LIFECYCLE`). `stats-ingestor` deduplicates by `event_id`, strips all user/group/character names and raw UUIDs, computes a keyed non-reversible 48-byte **`HMAC-SHA-384` `subject_hash`** (using `STATS_HMAC_PEPPER_FILE` stored in **Azure Key Vault Premium**) strictly for within-subject longitudinal tracking (`cohort_subjects` / `physiology_observations`), and stores unlinked banded records for sensitive encounter/pregnancy events (`reproduction_events` / `pregnancy_outcomes`) to prevent cross-event subject linkage.

### 3.2 Deterministic Stochasticity & Continuous Analytic Integration

- **Cryptographically Separated ChaCha8 PRNG Streams (`math/rand/v2`):**
  Every stochastic draw in PrincessPink derives a deterministic 256-bit seed via length-prefixed SHA-256 over canonical coordinates (`(group_id, sim_tick, event_id, subsystem_tag)` for Group simulations, `("standalone", simulation_run_id, simulated_at_sim, subsystem_tag)` for standalone runs, or `("system_seed", manifest_version, cohort_index, subsystem_tag)` for bootstrap cohorts). Uniforms are consumed directly from `ChaCha8.Uint64()`, guaranteeing bit-exact reproducibility across Linux `amd64`/`arm64` nodes and Go toolchain upgrades.
- **Exact Piecewise Analytic Recovery (Zero Euler Step Drift):**
  Rather than polling or applying noisy Euler increments every tick, **Desire Point recovery** ([`ADR-0020`](architecture/ADR-0020-character-desire-points-and-biological-recovery.md)) integrates piecewise-constant biological state intervals cleanly over $[t_{\text{last}}, T_{\text{sim}}]$:
  $$D(t) = \min\!\left(D_{\max}(t), \; D(t_0) + \int_{t_0}^{t} r(\tau)\, d\tau\right)$$
  where $r(\tau) = 0$ throughout any active male absolute refractory lockout interval $[t_{\text{ejac}}, t_{\text{refrac}}]$ and transitions analytically across cycle, gestation, sleep, and comfort breakpoints. This removes step-size numerical error entirely while preserving Eco Modus scale-to-zero efficiency.

### 3.3 Biostatistical Estimators Computed by `stats-*` Microservices

All five calculator microservices implement deterministic pure-Go statistical algorithms (`CGO_ENABLED=0`, zero external R/Python bindings):

| Microservice | Key Estimators & Hypothesis Tests | Uncertainty & Reference Output |
| :--- | :--- | :--- |
| **`stats-demographics`** | **Kaplan-Meier Product-Limit Survival:** $\hat{S}(t) = \prod_{t_j \le t} \left(1 - \frac{d_j}{n_j}\right)$; **Abridged Actuarial Life Tables:** age-interval mortality $q_x$, survivors $l_x$, deaths $d_x$, person-years $L_x$, cumulative person-years $T_x$, life expectancy $e_x$; **Competing-Risk CIF** (incl. `BREAST_NEOPLASM_NATURAL`); **TFR, NRR, ASFR**; **Secondary Sex Ratio** | Greenwood-formula 95% confidence bands around $\hat{S}(t)$; log-rank test $\chi^2$ across care tiers or conditioning strata; exact binomial 95% CIs and $\chi^2$ vs. `0.512` / `0.500` sex ratio baselines |
| **`stats-genetics`** | **Hardy-Weinberg Equilibrium (HWE):** allele frequencies ($\hat{p}_A, \hat{p}_B, \hat{p}_O$; $\hat{p}_D, \hat{p}_d$) and expected genotype/phenotype counts via Bernstein/EM estimators; Pearson $\chi^2 = \sum \frac{(O_i - E_i)^2}{E_i}$; **Wright's Fixation Index:** $F_{IS} = 1 - \frac{H_o}{H_e}$; **Mendelian Trio Segregation Ratios**; **Follicular Atresia & Non-Fastest Sperm Selection Rates** | Degrees of freedom ($\text{df} = 1$ for RhD/diallelic, $\text{df} = 3$ for ABO phenotypes), analytical $p$-values, Wilson 95% CIs on `surface_fit_non_fastest_win`, and consecutive-ejaculation decay quantiles (`p10`–`p90`) |
| **`stats-reproduction`** | **Per-Encounter & Per-Cycle Fecundability**; **Stratified Relative Risk (RR) & Mantel-Haenszel Odds Ratios (OR)** across `FEMALE_ORGASM` (`VAGINAL` vs. `CLITORAL` vs. `NONE`), pill/broken-condom/missed-pill regimes, and BMI-stratified emergency contraception; **DP Ceiling & Recovery Latency Distributions**; **Menarche/Climacterium Age Curves** | **Wilson score 95% confidence intervals** $\frac{\hat{p} + \frac{z^2}{2n} \pm z\sqrt{\frac{\hat{p}(1-\hat{p})}{n} + \frac{z^2}{4n^2}}}{1 + \frac{z^2}{n}}$ (well-behaved even near $p \to 0$ or $p \to 1$), robust deciles/quartiles, and stratified $2\times 2$ Mantel-Haenszel $p$-values |
| **`stats-obstetrics`** | **Stage-Stratified Prenatal Loss Incidence** (per 1,000 conceptions for `PRE_IMPLANTATION_LOSS`; per 1,000 clinical pregnancies/births for `EARLY_MISCARRIAGE`, `LATE_MISCARRIAGE`, `STILLBIRTH`); **Gestational Age Curves** (preterm $<37\text{ wk}$, term, post-term $\ge 42\text{ wk}$); **RhD Alloimmunization Risk Ratios** across `prenatal_care_tier`; **Gestational Mammary/Mastalgia/HR Trajectories** | Wilson 95% CIs, multivariable stratum incidence rates by maternal/paternal age bands, proportional attribution shares, and longitudinal trimester quantiles (`p5`, `p25`, `p50`, `p75`, `p95`) |
| **`stats-physiology`** | **Cole LMS Growth & Body-Composition Parameterization:** $Z = \frac{(y/M)^L - 1}{L \cdot S}$ ($L \ne 0$); **Empirical Percentiles (`p5`–`p95`)** for anthropometrics, female `breast_volume_ml` / `breast_firmness_index`, `waking_heart_rate_bpm`, BP, and $\text{VO}_2\max$; **Bivariate Physiological Correlation Matrices** | Pearson product-moment $r$ and rank-based Spearman $\rho$ (robust to skewed endocrine/HR tails) with $N$ and Fisher-$z$ 95% CIs across physiological traits, DP recovery velocity, and survival hazards |

### 3.4 De-Identification & Statistical Disclosure Control (`k >= 10`)

Before any summary or aggregate CSV/JSON export leaves `stats-aggregator` (`snet-statistics`), mandatory **Statistical Disclosure Control (SDC)** runs synchronously:

1. **Primary k-Anonymity Suppression:** Any cell, age/era stratum, or histogram bin representing fewer than `STATS_MIN_COHORT_K` distinct subjects or events (**strictly `k >= 10`**, enforced in code and PostgreSQL `CHECK (k_threshold >= 10)`) is masked (`suppressed: true`, value omitted).
2. **Complementary Secondary Suppression:** If suppressing a single sub-threshold cell would allow an analyst to algebraically reconstruct its exact count by subtracting all remaining visible cells from a marginal total, `stats-aggregator` suppresses the next-smallest sibling cell in that row/column.
3. **Outlier Protection:** Continuous distributions expose strictly binned histograms and `p5`–`p95` quantiles—never raw `min`/`max` extrema that could fingerprint extreme traits.

---

## 4. Scientific Value of the Statistics: Analytical Design & Epistemic Boundaries

### 4.1 Why Synthetic Multi-Generational Micro-Simulation Statistics Have Value

Biologists rightly ask: *If the simulation is parameterized by known biological curves, why do the resulting population statistics have genuine scientific value?* Five distinct properties give `stats.*` observatory outputs empirical and analytical utility beyond simple restatement of input tables:

1. **Emergent Multi-System Non-Linear Interactions:**
   Individual reference tables describe isolated marginal relationships (e.g., follicular atresia vs. age, or consecutive-ejaculation decay vs. interval). However, population outcomes emerge from **coupled feedback across 18 independent biological services**—such as how `heart_health` $\to$ `Desire Points` recovery $\to$ coital frequency $\to$ short-interval sperm depletion $\to$ `sim-gamete-surface` ligand selection $\to$ maternal-fetal RhD incompatibility $\to$ `prenatal_care_tier` RhIg prophylaxis $\to$ parity shifts $\to$ cause-deleted breast-neoplasm hazard interact over 4–10+ generations. Observed summary statistics quantify the **net emergent behavior and variance propagation** of those coupled systems, revealing sensitivities and edge-case regime shifts impossible to verify analytically from single marginal curves alone.
2. **Complete Ascertainment Without Clinical Detection Bias:**
   Real-world human reproductive cohorts suffer acute left-censoring and ascertainment bias—particularly during **pre-implantation attrition (`PRE_IMPLANTATION_LOSS`)** and subclinical early losses occurring prior to clinical pregnancy recognition. Even when players experience `REALISTIC_FOG` gameplay visibility, `stats-ingestor` captures complete biological event streams (`conception` $\to$ `implantation` $\to$ `outcome`), enabling quantitative inspection of **total physiological vs. clinically recognized** fecundability and loss cascades.
3. **Counterfactual Sensitivity & Quasi-Experimental Comparison (`REPLAY_IMMUTABLE` & `prenatal_care_tier`):**
   Because identical genotypes (`REPLAY_IMMUTABLE`) and controlled regimens (`HISTORICAL` vs. `STANDARD` vs. `ADVANCED` care tiers; `VAGINAL` vs. `CLITORAL` vs. unperturbed baseline) can be simulated across diverging behavioral or clinical environments with deterministic seed provenance, researchers can study structural variance, variance decomposition (heritable vs. allostatic/environmental components), and competing-risk censoring effects (e.g., how reducing cardiovascular or obstetric mortality shifts lifetime cumulative neoplasm incidence via longevity extension).
4. **Pedagogical & Biostatistical Methodological Benchmarking:**
   `stats.*` produces realistic, multi-generational cohorts exhibiting genuine biological phenomena—Hardy-Weinberg equilibrium and drift under finite population sizes, Simpson's paradox across unstratified age/care-tier mixtures, right-censored Kaplan-Meier estimation, competing risks, and Wilson score vs. Wald CI behavior at boundary proportions—making the Research Observatory an interactive, reproducible testbed for teaching and validating biostatistical methods without exposing real patient data.
5. **Model-to-Literature Verification & Empirical Anomaly Detection:**
   Comparing live observatory output against newly published demographic, obstetric, or genetic benchmarks (for example, checking whether simulated secondary sex ratios, menarche shifts, BMI-attenuated emergency contraception failure rates, or stage-specific miscarriage curves diverge from current meta-analyses) creates an **auditable empirical feedback loop** directly feeding the Research Change-Request workflow (§5).

### 4.2 Controlling Simulation Confounders & Stratification Discipline

Because PrincessPink supports simultaneous RPG campaigns, founder seeding, fractioned multi-Group character lifespans, and off-group scenarios alongside structured biological runs, **unstratified raw averages can exhibit strong confounding (e.g., Simpson's paradox)**. Biology scientists querying `/science/*` must control for eight primary structural confounders using the Observatory's built-in stratification filters:

| Confounder | Mechanism of Distortion if Uncontrolled | Mandatory Stratification Control |
| :--- | :--- | :--- |
| **`simulation_scope` (`GROUP` vs. `PLAYER_STANDALONE`)** | Standalone runs exclude GM role-play events and can cluster non-randomly in age/parity | Stratify or filter explicitly to `GROUP` vs. `PLAYER_STANDALONE` when estimating natural encounter fecundability |
| **`simulation_mode` (`LIVE_PRIMARY` vs. `REPLAY_IMMUTABLE`) & `is_reappearance_pregnancy`** | Reappearing characters carry pre-selected survivor lifespans (immortal-time / survivorship selection) and conditional pregnancy selection | Exclude `REPLAY_IMMUTABLE` / `is_reappearance_pregnancy = true` from unconditional life-table or birth-cohort fertility denominators |
| **`creation_source` (`CONCEPTION` vs. founders)** | Parentless founders (`SYSTEM_SEED`, `GM_NPC`, `PLAYER_*`) are conditioned on survival $> T_{\text{sim}}$ (left-truncated at recruitment age) | Filter strictly to `creation_source = CONCEPTION` for unbiased birth-to-death Kaplan-Meier (`e_0`), HWE Mendelian trio tests, and prenatal loss denominators |
| **`roleplay_modifier_class` & `contraception_state`** | GM-triggered events (`TIMED_FERTILE_WINDOW_ENCOUNTER`, `BROKEN_CONDOM`, `FORGOTTEN_CONTRACEPTION_PILL`, `FEMALE_ORGASM`) intentionally enrich or alter cycle timing | Stratify fecundability and contraception-efficacy queries strictly by `roleplay_modifier_class` and `contraception_state` |
| **`prenatal_care_tier`** | `HISTORICAL` vs. `STANDARD` vs. `ADVANCED` alters RhD sensitization, stillbirth hazard, and breast-cancer mortality | Never pool mixed care tiers when estimating RhD alloimmunization or life expectancy |
| **`economy_mode` (`STANDARD` vs. `SANDBOX_FREE`, Phase 4, [`ADR-0026`](architecture/ADR-0026-ingame-currency-love-pound-pricing-child-support-and-economy.md))** | In-game Love Pound balances **never** alter biological kernels, gamete physics, or mortality hazards (and zero currency data enters `stats.*`), **but** player contraceptive uptake (`CONTRACEPTION_PILL`, `CONDOM`, `EMERGENCY_CONTRACEPTION`) and family-size choices can differ behaviorally between budgeted campaigns (`STANDARD`) and unconstrained `SANDBOX_FREE` runs | Stratify behavioral contraception-prevalence and parity comparisons by `economy_mode` on `stats.reproduction_events` when pooling Groups across economy presets |
| **`timeline_completeness_status` & `total_simulated_days` (`CONTINUOUS_SINGLE_RUN` \| `FRACTIONED_MULTI_SEGMENT` \| `PARTIAL_LOCKED_AT_DEATH` \| `UNSIMULATED_GAP_STANDALONE`, [`ADR-0027`](architecture/ADR-0027-fractioned-character-life-segments-and-standalone-timeline-semantics.md))** | Characters simulated across non-contiguous Group segments, locked early at `date_of_death` with unsimulated earlier gaps (`LOCK_LIFE_FINAL`), or participating in fixed-`T_sim` non-aging `PLAYER_STANDALONE` runs carry interval-censored / partial-exposure lifespans that distort unconditional continuous birth-to-death life tables (`e_0`) and longitudinal hazard denominators if pooled naively | Filter unconditional Kaplan-Meier life tables (`e_0`) strictly to `timeline_completeness_status = CONTINUOUS_SINGLE_RUN` (default in `stats-demographics`), or explicitly select interval-censored multi-segment stratification using `total_simulated_days` |
| **`source_service_version` & `dataset_semantic_version`** | Accepted scientific change requests update curves across semantic versions | Always stratify or record `source_service_version` ranges on exported tables to avoid temporal model-drift mixing |

### 4.3 Explicit Epistemic Boundaries & Non-Clinical Disclaimer

- **Synthetic Simulation Only — Zero Human Clinical Data:** All statistics in `stats.*` reflect *in silico* outputs generated by PrincessPink's mathematical models and reference curves—**never** real patient electronic health records or observational human cohorts.
- **No Medical or Diagnostic Inference:** PrincessPink's models and outputs are strictly for scientific simulation, computational biology exploration, and RPG play; they must never be used to guide clinical diagnosis, prognosis, fertility counseling, or medical decisions.
- **No Unbounded Microdata Extraction:** To preserve player privacy and prevent re-identification under EU GDPR ([`ADR-0025`](architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)), `SCIENTIST` accounts receive strictly k-anonymized (`k >= 10`) aggregate tables and descriptive statistics—never individual records or raw genomes.

---

## 5. Requesting Model & Parameter Changes from Current Research (`/science/change-requests`)

### 5.1 Purpose & Read-Only Separation Safety

Scientific biology evolves continuously: updated WHO anthropometric LMS charts, refined meta-analyses of BMI-stratified emergency contraception pharmacology, revised stage-specific aneuploidy or maternal-age prenatal-loss hazard curves, or updated competing-risk mammary density hazard ratios emerge regularly in peer-reviewed literature.

To ensure biology scientists inside the **Scientist Area (`/science/*`)** can directly drive model currency **without compromising [`ADR-0015`](architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)'s strict read-only non-gameplay guarantees**, PrincessPink introduces an authenticated **Research Change-Request Workflow (`/science/change-requests*`)** inside `frontend-science` and `stats-aggregator`:

- **Zero Direct Runtime Mutation:** Submitting a Research Change Request **never** alters live simulation curves, active PostgreSQL biological data, or ongoing Group campaigns on the fly.
- **Audited Scientific Governance Bridge:** Every proposal enters `stats.research_change_requests` (de-identified, `ppenc1`-encrypted rationales, immutable status ledger) for peer-grounded maintainer review, fixed-seed `make test-sim` biological verification, versioned `ML-DSA-65`-signed SQLite / `sim-*` SemVer release, and transparent version provenance linking the implemented release back to `/science/guide` and `/science/change-requests`.

### 5.2 End-to-End Change-Request Workflow Inside the Scientist Area

```mermaid
sequenceDiagram
    participant Sci as Biology Scientist (SCIENTIST)
    participant GW as frontend-gateway (Login Wall)
    participant SciUI as frontend-science (/science/*)
    participant Agg as stats-aggregator (snet-statistics)
    participant UA as user-admin (AuthorizeAction)
    participant PG as PostgreSQL 19+ (stats.*)
    participant Admin as Maintainer / SYSTEM_ADMIN (MFA)

    Sci->>GW: GET /science/guide or /science/change-requests
    GW->>SciUI: Verify ML-DSA-65 JWT role=SCIENTIST
    SciUI-->>Sci: Render Guide & Research Change-Request Portal
    Sci->>SciUI: POST /science/change-requests (Target Model, Delta, DOIs/PMIDs)
    SciUI->>Agg: gRPC SubmitResearchChangeRequest (mTLS)
    Agg->>UA: AuthorizeAction(role=SCIENTIST, action=STATS_CHANGE_REQUEST_SUBMIT)
    UA-->>Agg: Authorized (rate-limited, non-gameplay scope)
    Agg->>Agg: Validate zero-violence/zero-nudity & structured DOI/PMID citations
    Agg->>PG: Insert stats.research_change_requests + citations + status_history + outbox
    Agg-->>SciUI: 201 Created (Request UUIDv7 + status=SUBMITTED)

    Note over Admin,PG: Review, Fixed-Seed Verification & Signed Dataset Release
    Admin->>Agg: ReviewResearchChangeRequest (MFA verified, STATS_CHANGE_REQUEST_REVIEW)
    Agg->>PG: Transition status -> UNDER_SCIENTIFIC_REVIEW -> ACCEPTED_FOR_RELEASE
    Note over Admin: Code/SQLite dataset PR validated by make test-sim + ML-DSA-65 signing
    Admin->>Agg: Mark IMPLEMENTED_IN_VERSION (resolved_in_version="sim-prenatal-loss v0.5.0")
    Agg->>PG: Append immutable status_history + emit stats.change_request.implemented
```

1. **Inspect Grounds & Empirical Divergence (`/science/guide` + `/science/*`):**
   Every statistical dashboard (`/science/demographics`, `/genetics`, `/reproduction`, `/obstetrics`, `/physiology`) provides contextual links directly to the corresponding section of **`/science/guide`** alongside the active `service_version` and `dataset_semantic_version`, plus a one-click **"Propose Research Update"** action pre-filling the target domain and current versions.
2. **Author a Structured Change Proposal (`/science/change-requests/new`):**
   Scientists complete a structured, zero-PII form specifying the biological target, quantitative empirical delta, and peer-reviewed evidence (§5.3).
3. **Track Peer & Maintainer Review (`/science/change-requests` & `/science/change-requests/:id`):**
   Authenticated `SCIENTIST` users can browse submitted community proposals (displaying request UUID, domain, current/proposed parameter summary, literature citations, and review status—never exposing submitter emails or personal PII), reply to `NEEDS_CLARIFICATION` maintainer questions on their own proposals, or withdraw their own open proposals (`WITHDRAWN`).

### 5.3 Proposal Structure, Citation Standards & Lifecycle States

Every Research Change Request stored in `stats.research_change_requests` and `stats.research_change_citations` enforces strict schema discipline (`docs/domain/data-models.md` §5.7):

- **Required Target & Classification Metadata:**
  - `biological_domain`: `DEMOGRAPHICS_MORTALITY` | `POPULATION_GENETICS_GAMETES` | `REPRODUCTION_ENDOCRINOLOGY` | `OBSTETRICS_PRENATAL_LOSS` | `PHYSIOLOGY_ANTHROPOMETRICS` | `MAMMARY_BIOLOGY` | `DESIRE_BEHAVIORAL` | `STATISTICAL_METHODOLOGY`.
  - `target_component`: Explicit microservice or signed SQLite reference dataset (e.g., `sim-prenatal-loss`, `desire_reference_curves.sqlite`, `mammary_reference_curves.sqlite`, `stats-reproduction`).
  - `observed_service_version` & `target_dataset_version`: Exact SemVer observed in `/science/*`.
  - `change_type`:
    - `PARAMETER_RECALIBRATION` — Updated reference-curve values, odds ratios, hazard rates, or LMS percentiles in signed SQLite datasets.
    - `MECHANISTIC_MODEL_UPDATE` — Refined biological causal coupling or physiological equation in `sim-*` / `attr-*`.
    - `NEW_BIOLOGICAL_FACTOR` — Addition of a missing clinically grounded biological mechanism (subject to zero-violence/zero-nudity and architectural review).
    - `STATISTICAL_METRIC_ADDITION` — New estimator, stratification dimension, or hypothesis test in `stats-*`.
    - `DOCUMENTATION_CORRECTION` — Clarification or correction of formulas, assumptions, or citations in `/science/guide`.
- **Mandatory Peer-Reviewed Citations (`stats.research_change_citations`, minimum 1 required):**
  Every proposal must attach at least one structured primary/secondary literature reference typed as `DOI` | `PMID` | `PMCID` | `ISBN` | `PREPRINT_ARCHIVE` | `DATASET_REGISTRY`, together with `publication_year` (`1800–2100`) and structured summary (`study_design`, `cohort_size_n`, `key_finding`).
- **Content Safety, Zero-PII & Anti-Spam Safeguards:**
  - Enforces PrincessPink's zero-violence, zero-nudity filter and rejects any raw personal PII on submission.
  - Subject to per-account daily submission caps (`STATS_CHANGE_REQUEST_DAILY_LIMIT`) and immediate `SYSTEM_ADMIN` moderation/banning (`BanUser`) for abuse; under GDPR Art. 17 account erasure (`ADR-0025`), `submitted_by_user_id` is scrubbed to `NULL` so peer-reviewed scientific citations and model audit history remain intact cleanly without retaining user identity.
- **Immutable State Machine (`stats.research_change_status_history`, `REVOKE UPDATE, DELETE`):**
  - `SUBMITTED` $\to$ `UNDER_SCIENTIFIC_REVIEW` $\to$ `NEEDS_CLARIFICATION` (reversible back to `UNDER_SCIENTIFIC_REVIEW` upon scientist reply) $\to$ `ACCEPTED_FOR_RELEASE` $\to$ `IMPLEMENTED_IN_VERSION` *(terminal, stamps `resolved_in_version`)*, or terminal `DECLINED` *(with documented scientific rationale)* / `WITHDRAWN` *(by submitter before terminal resolution)*.

### 5.4 Review, Fixed-Seed Verification & Signed Release Governance

Accepted proposals follow PrincessPink's strict engineering release gate (never ad-hoc hot edits):

1. **Maintainer / `SYSTEM_ADMIN` Triage (`/admin/science-requests*`):** MFA-verified maintainers review requests via `stats-aggregator.ReviewResearchChangeRequest` (`AUTHORIZATION_ACTION_STATS_CHANGE_REQUEST_REVIEW`), preserving `SCIENTIST` non-administrative isolation.
2. **Code, Reference SQLite & Fixed-Seed Verification:** Engineers/maintainers implement the recalibrated curves inside the canonical dataset builder (and/or `sim-*`/`stats-*` Go code), update `dataset_metadata.scientific_sources` and `docs/BIOLOGY_SCIENTIST_GUIDE.md`, verify epidemiological invariants with deterministic `make test-sim` (`//go:build simulation`) suites, and re-sign the `.sqlite` dataset with **`SHA-384` + FIPS 204 `ML-DSA-65`** (`make refdata-verify`).
3. **SemVer Tagging & Provenance Visibility:** Once released as a tagged SemVer artifact (`<service>/v<VERSION>` and updated `dataset_semantic_version`), `stats-aggregator` transitions the proposal to `IMPLEMENTED_IN_VERSION`, stamps `resolved_in_version`, and surfaces the version change automatically in `/science/guide` and `/science/*` cohort-filter provenance.

---

## 6. Phased Rollout Across PrincessPink's 5 Implementation Phases

In strict alignment with [`docs/Concept.md` §9](Concept.md#9-phased-implementation-roadmap) and [`docs/ROADMAP.md` §5](ROADMAP.md#5-phased-implementation-plan-phases-05), both the **Biology Scientist Guide** (scientific foundations + in-app `/science/guide`) and the **Research Change-Request capability** (`/science/change-requests*`) are phased incrementally across all five delivery phases without introducing circular dependencies:

| Phase | Milestone Focus | Biology Scientist Guide Deliverables | Research Change-Request Deliverables |
| :---: | :--- | :--- | :--- |
| **Phase 1** *(Complete & Signed Off — `#133`)* | Platform Foundation (`libs/*`, CI/CD, `user-admin`) | Establishes foundational **4th RBAC role `SCIENTIST`** (self-registration at `/auth/sign-up`, MFA hooks, `AuthorizationService` read-only confinement), **`libs/crypto`** `ML-DSA-65` + `SHA-384` signing primitives for scientific reference SQLite provenance, and zero-PII `audit_logs` + GDPR foundations ([`ADR-0015`](architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0024`](architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`ADR-0025`](architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)). | `user-admin` establishes `AuthorizationService`, `SCIENTIST` role isolation, and `BanUser` governance primitives upon which later research-submission permissions build. |
| **Phase 2** *(In Progress — `P2-01`–`P2-73`)* | Character Sheet, Chat, Static Website & Frontend MVP | **1.** Publish initial authoritative `docs/BIOLOGY_SCIENTIST_GUIDE.md` covering genetic/endocrine/clinical sheet parameters.<br>**2.** Embed structured peer-reviewed citations (`dataset_metadata.scientific_sources`) inside Phase 2 signed datasets `desire_reference_curves.sqlite` & `mammary_reference_curves.sqlite` (`P2-02` `#166`).<br>**3.** Document all 53 biological/clinical `attr-*` equations (`P2-10`–`P2-62`; `P2-72` `attr-wallet-balance` is non-biological economy state isolated from `stats.*`) and seed an initial authenticated methodology overview `/pages/methodology` accessible to `SCIENTIST` via `website-service` (`P2-03`, `P2-65`). | Reserve additive **`AUTHORIZATION_ACTION_STATS_CHANGE_REQUEST_SUBMIT`** (`SCIENTIST`) and **`AUTHORIZATION_ACTION_STATS_CHANGE_REQUEST_REVIEW`** (MFA-verified `SYSTEM_ADMIN`) inside `libs/proto/v0.2.0` (`P2-01` `#165`) and wire their RBAC matrix coverage in `user-admin v0.2.0` (`P2-09` `#173`) so Phase 4 requires zero breaking `user-admin` proto changes. |
| **Phase 3** | Core Reproduction Simulation Pipeline & GM Role-Play Events | Expand `docs/BIOLOGY_SCIENTIST_GUIDE.md` and signed `dataset_metadata.scientific_sources` across all Phase 3 reproduction engines (`sim-dna` HWE/meiosis/ABO/RhD, `sim-egg-reserve` bi-exponential atresia, `sim-ejaculation` short-interval depletion, `sim-sperm-race`/`sim-gamete-surface` receptor–ligand fit, `sim-menarche`/`sim-menstruation`, and `sim-roleplay` `FEMALE_ORGASM` `CLITORAL`/`VAGINAL` & contraception curves in `genetics_reference.sqlite`, `reproduction_cycle_curves.sqlite`, `roleplay_modifier_curves.sqlite`), backed by deterministic `make test-sim` biological cohort validation. | Finalize exact parameter schema keys and dataset-version metadata mappings used by `target_component` and `proposed_parameters_enc` for all Phase 3 curves and `sim-*` outputs. |
| **Phase 4** | Full Lifecycle, Gamification, Biology Statistics & Population Features | **1.** Complete `docs/BIOLOGY_SCIENTIST_GUIDE.md` with Phase 4 perinatal epidemiology (`sim-prenatal-loss`, RhD prophylaxis, `obstetrics_prenatal_curves.sqlite`), anthropometric/cardiorespiratory/breast-neoplasm competing-risk mortality (`health_mortality_curves.sqlite`), full biostatistical estimator proofs (`stats-*`), and confounder/value guidance.<br>**2.** Embed and serve **`/science/guide`** natively inside `services/frontend-science/` behind the login wall (`SCIENTIST` only), contextually cross-linked from all 5 Observatory workspaces and synced to active `service_version`/`dataset_semantic_version`. | **Deliver Full In-App Workflow:**<br>**1.** Add `princesspink.statistics.v1.ResearchChangeRequestService` & `openapi/edge-science-v1.yaml` (`/api/v1/science/change-requests*`).<br>**2.** Migrate encrypted `stats.research_change_requests`, `stats.research_change_citations`, and append-only `stats.research_change_status_history` (`stats.*`, [`docs/domain/data-models.md` §5.7](domain/data-models.md#57-bounded-context-7--de-identified-biology-statistics-cqrs-read-models-stats)), plus `stats-aggregator` business logic, GDPR Art. 17 anonymization/export support, and `STATISTICS_EVENTS` outbox.<br>**3.** Build `/science/change-requests*` UI/UX in `frontend-science` (`SCIENTIST` submit/track/clarify/withdraw) and `/admin/science-requests*` MFA-verified review UI in `frontend-website`. |
| **Phase 5** | Production Hardening on Azure AKS | Harden `frontend-science` + `/science/guide` under **Eco Modus Tier 1** (`ADR-0018`, instant `SCIENTIST` sign-in wake + zero-loss backlog catch-up), verify all read-only `.sqlite` dataset `ML-DSA-65` + `SHA-384` signatures & `scientific_sources` integrity via `sysadmin-service` (`ADR-0016`), and publish operational runbooks + SysAdmin Guide (`#38`) documenting the end-to-end accepted-change release cycle (`Research Change Request` $\to$ `make test-sim` $\to$ signed SQLite/`sim-*` SemVer rollout). | Enforce production security, `STATS_KEK_FILE` rotation / `REPACK (CONCURRENTLY)` compatibility, **Azure Key Vault Premium** HSM-backed CMK Double Encryption on `stats.research_change_*`, daily submission rate-limiting & alerting on `STATISTICS_EVENTS`, and end-to-end audit correlation between `stats.research_change_status_history` and `user_admin.audit_logs` in `staging`/`prod`. |
