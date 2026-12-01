# ADR-0015: Scientific Access (`SCIENTIST` Role), Dedicated Biology Statistics Microservices (`stats-*`) & Authenticated Research Observatory UI (`frontend-science`)

- **Status:** Accepted *(Amended 2026-12-01 — Self-Service `SCIENTIST` Sign-Up & Role-Governance Reconciliation [#81](https://github.com/ladrost/princesspink/issues/81))*
- **Date:** 2026-11-30
- **Amended:** 2026-12-01
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/Concept.md`](../Concept.md), [`docs/ROADMAP.md`](../ROADMAP.md), [`docs/SETUP.md`](../SETUP.md), [`README.md`](../../README.md), [`AGENTS.md`](../../AGENTS.md), [`SECURITY.md`](../../SECURITY.md), [`CONTRIBUTING.md`](../../CONTRIBUTING.md), [`ADR-0001`](ADR-0001-minimum-postgresql-version.md), [`ADR-0003`](ADR-0003-shared-logging-library.md), [`ADR-0004`](ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0006`](ADR-0006-shared-configuration-library.md), [`ADR-0007`](ADR-0007-shared-uuid-utilities.md), [`ADR-0010`](ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0011`](ADR-0011-go-as-sole-programming-language.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0014`](ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0016`](ADR-0016-technical-system-administration.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md)

---

## Context

PrincessPink models human biology, Mendelian genetics, gamete meiosis and receptor–ligand selection, hormonal cycles, fertility, prenatal loss, gestation, anthropometrics, cardiovascular health, and actuarial mortality across multi-generational simulated populations. Because all stochastic simulation steps use deterministic seeded PRNGs and versioned read-only scientific reference curves (`docs/Concept.md` §4.4 & §5.2), the resulting population dataset is uniquely valuable for **biology scientists**—including reproductive biologists, population geneticists, perinatal epidemiologists, demographers, and human physiologists—who want to inspect empirical outcomes, validate biological hypotheses, and compare model behavior across cohorts and microservice versions.

Enabling scientific access introduces five architectural requirements that cannot be met cleanly by existing gameplay or administrative roles (`PLAYER`, `GAME_MASTER`, `SYSTEM_ADMIN`):

1. **Dedicated Non-Gameplay RBAC Role (`SCIENTIST`):** Biology scientists require authenticated access **exclusively to statistical data**. They must **never** participate in tabletop role-play, join Groups, own or view individual characters, access chat channels, mutate static website content, or start any simulation (neither inside a Group nor as a standalone simulation).
2. **Biologically Useful, Dedicated Go Microservices:** High-level RPG summary widgets are insufficient for scientific research. Scientists need rigorous biostatistical metrics—such as Kaplan-Meier survival and abridged life tables, Hardy-Weinberg Equilibrium ($\chi^2$ / $p$-value) and Wright's $F_{IS}$ drift analyses, gamete surface-fit selection ratios, age- and sex-stratified fecundability and fertility quantile curves, stage-specific prenatal-loss epidemiology and RhD alloimmunization/RhIg prophylaxis rates, and anthropometric/cardiovascular lifecycle reference curves—computed by **independently versioned, pure-Go microservices** ([ADR-0011](ADR-0011-go-as-sole-programming-language.md)) without introducing Python, R, or Node.js technology breaks.
3. **Strict Isolation from Live OLTP Gameplay & Zero PII Disclosure:** Heavy analytical aggregations across multi-generational populations must never degrade transactional latency on `user_admin.*`, `character_registry.*`, or active `sim-*` pipelines. Furthermore, scientists must never view Player PII (emails, display names, `user_uuid`), private Group metadata, individual character sheets or `character_uuid`s, individual genomes, or raw per-female Egg-Reserve / per-ejaculation SQLite files—and narrow filter combinations must not permit individual re-identification.
4. **Dedicated Website UI/UX Experience Behind the Login Wall:** Scientific statistics must be presented through a clean, accessible, purpose-built web UI/UX tailored to biology scientists (interactive cohort stratification, scientific charts, methodological provenance, and reproducible aggregate dataset exports) sitting **strictly behind the login wall**, fully preserving PrincessPink's **strict 6-page public webpage allow-list** (**Landing Page `/`, Imprint `/imprint`, Privacy Policy `/privacy`, Sign In `/auth/sign-in`, SignUp `/auth/sign-up`, Password Reset `/auth/password-reset`**; [ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)).
5. **Zero-Trust Private Networking & Content Safety:** All new services must adhere to 1:1 namespace-to-private-subnet isolation and end-to-end TLS 1.3 / mTLS encryption ([ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)) as well as PrincessPink's non-negotiable **zero-violence, zero-nudity** Content & Safety Policy.

---

## Decision

PrincessPink introduces a **4th platform RBAC role (`SCIENTIST`)**, a dedicated **Scientific Statistics & Research Analytics subsystem** composed of independently versioned pure-Go microservices in a dedicated private AKS namespace/subnet (**`statistics` → `snet-statistics`**), an isolated de-identified read-model schema (**`stats.*`** in PostgreSQL 18+), and a dedicated Go + **Gin** micro-frontend (**`frontend-science`** in `frontend` → `snet-frontend`) presenting the **Scientific Research Observatory** at **`/science/*` strictly behind the login wall**.

### 1. The `SCIENTIST` RBAC Role & Strict Non-Gameplay Isolation ([ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md))

`user-admin` extends its platform role enum to **`PLAYER | GAME_MASTER | SYSTEM_ADMIN | SCIENTIST`** with strict read-only statistical confinement:

- **Provisioning & Authentication:**
  - Public self-registration (`/auth/sign-up` → `AuthService.Register`, [ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md)) allows new users to sign up strictly as **`PLAYER` or `SCIENTIST`** (using a typed `RegistrationRole` enum; users can **never** self-register as `GAME_MASTER` or `SYSTEM_ADMIN`).
  - `SCIENTIST` accounts are strictly non-transferable: a `SCIENTIST` **cannot** request or receive `GAME_MASTER` promotion (`RequestGmPromotion` / `NominateInitialGameMaster` strictly reject `SCIENTIST`), **cannot** switch to `PLAYER` or `SYSTEM_ADMIN`, and a `SYSTEM_ADMIN` may **never** hold the `SCIENTIST` role (hard single-role exclusivity). Anyone wishing to both play the RPG and inspect `/science/*` must use separate `PLAYER` and `SCIENTIST` accounts.
  - Because `SCIENTIST` accounts are self-registered, abuse prevention relies on defense in depth: configurable email verification (`REQUIRE_EMAIL_VERIFICATION` in `staging`/`prod`), TOTP/WebAuthn MFA (`REQUIRE_SCIENTIST_MFA`, default `false` in `local`/`dev`, enforced `true` in `staging`/`prod`), zero-PII de-identification in `stats.*`, mandatory k-anonymity (`k >= 10`) + complementary secondary suppression, per-user query & export rate limits, immutable `stats.export_audits` + `user_admin.audit_logs` records, and immediate **`SYSTEM_ADMIN` user banning (`BanUser`)** revoking all sessions/JWTs immediately via `user.session.revoked`.
  - Short-lived Ed25519 access JWTs carry `role = "SCIENTIST"` with zero PII. Upon login at `/auth/sign-in`, `frontend-gateway` redirects `SCIENTIST` users directly to `/science`.
- **Permitted Capabilities (Statistical Read-Only Scope Only):**
  - Access the 6 public webpages (`/`, `/imprint`, `/privacy`, `/auth/sign-in`, `/auth/sign-up`, `/auth/password-reset`).
  - Access the dedicated authenticated **Scientific Research Observatory** (`/science/*` on `frontend-science`) and invoke read-only `libs/proto/princesspink/statistics/v1` statistical query & aggregate-export RPCs through `stats-aggregator` (synchronously verified via `user-admin.AuthorizationService.AuthorizeAction`).
  - Access authenticated `/portal/statistics` (high-level overview), `/portal/status` (sanitized service availability and released semantic `VERSION` catalog for scientific reproducibility), and custom static documentation pages (`/pages/:slug`, e.g., `/pages/methodology`, `/pages/safety`) strictly when `SCIENTIST` is explicitly listed in `website.pages.allowed_roles`.
  - Manage own account security settings (password change, MFA enrollment, session revocation).
- **Strictly Denied Capabilities (`403 Forbidden` / `codes.PermissionDenied` Everywhere):**
  - **Zero Role-Play Access:** Denied `/sheets/*`, `/portraits/*`, `/gm/*`, `/portal/almanacs`, `/portal/codex`, Group creation/joining (`AcceptInvitation`, `GROUP_MEMBERSHIP`), Character ownership/selection/roster management, parentless character generation (`PLAYER_NEW_FAMILY`, `PLAYER_GROUP_JOIN`, `GM_NPC`), `NPC_OWNERSHIP_CLAIM`, Child `OWNERSHIP_AGREEMENT`, Medical Drug toggles, RP lifestyle/health/weight adjustments, `PARTNER_BOND`, AD&D tabletop checks, and individual Lineage Chronicles.
  - **Zero Simulation Initiation or Clock Control:** `user-admin.AuthorizationService.AuthorizeSimulationStart` and `sim-roleplay` **unconditionally reject** `role == SCIENTIST` for **both** in-Group simulations (`scope = GROUP`) **and** standalone simulations (`scope = PLAYER_STANDALONE`). Denied all GM-only Role-Play Elements (`FEMALE_ORGASM`, `BROKEN_CONDOM`, `ACCIDENTAL_PREMATURE_EJACULATION`, `FORGOTTEN_CONTRACEPTION_PILL`, `TIMED_FERTILE_WINDOW_ENCOUNTER`, etc.) and all `sim-clock` controls.
  - **Zero Chat Access:** Denied `/chat/*`, `wss://`, `/portal/worlds`, Global/World Chat, Group Chat, and 1-to-1 Direct Messages (`frontend-chat` and `chat-service` reject `SCIENTIST`).
  - **Zero Administrative or Role-Promotion Access:** Denied `/admin/website/*`, `/admin/users/*`, `/admin/system/*` ([ADR-0016](ADR-0016-technical-system-administration.md)), all `website-service` editorial mutations (`SYSTEM_ADMIN` only), and all `GAME_MASTER` promotion workflows (`RequestGmPromotion` / `ApproveGmPromotionRequest` / `NominateInitialGameMaster`).
- **Exclusive Research Route Protection:** Conversely, `/science/*` and deep `stats-*` research RPCs are restricted strictly to authenticated `SCIENTIST` accounts (`PLAYER`, `GAME_MASTER`, and `SYSTEM_ADMIN` receive `403 Forbidden` / `PermissionDenied` on `/science/*`; Players and GMs use `/portal/statistics` for high-level summaries and GMs use `frontend-gm` for their own Group supervisory views).

### 2. Dedicated Pure-Go Statistics Microservices & Namespace Decomposition

Mirroring PrincessPink's proven `frontend-*` + `sheet-aggregator` + `attr-*` pattern and maintaining strict **1:1 namespace-to-private-subnet isolation** ([ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)) with **Go 1.27+ as the sole programming language** ([ADR-0011](ADR-0011-go-as-sole-programming-language.md)), scientific statistics are decomposed into **one dedicated frontend microservice** and **seven independently versioned backend Go microservices**:

| Microservice | AKS Namespace (Private Subnet) | Primary Responsibility |
| :--- | :--- | :--- |
| **`frontend-science`** (`services/frontend-science/`) | `frontend` (`snet-frontend`, private / non-public) | Dedicated Go + **Gin** micro-frontend rendering the authenticated **Scientific Research Observatory UI/UX** at `/science/*` (behind `frontend-gateway`'s login wall). Produces server-rendered HTML/HTMX views, pure-Go accessible inline SVG scientific charts, cohort filter controls, methodological provenance cards, and aggregate-only CSV/JSON downloads. Zero direct PostgreSQL access; calls `stats-aggregator` over mTLS gRPC. |
| **`stats-ingestor`** (`services/stats-ingestor/`) | `statistics` (`snet-statistics`, private / non-public) | Idempotent NATS JetStream consumer subscribing to simulation and lifecycle domain events, stripping all direct personal/group/character identifiers (de-identification at ingestion), and writing normalized analytical fact tables into the isolated **`stats.*`** PostgreSQL 18+ schema (`sslmode=verify-full`). |
| **`stats-aggregator`** (`services/stats-aggregator/`) | `statistics` (`snet-statistics`, private / non-public) | Coordinator & query gateway exposing `libs/proto/princesspink/statistics/v1` over mTLS gRPC. Synchronously verifies `SCIENTIST` RBAC via `user-admin`, validates cohort filter bounds, executes bounded parallel `errgroup` fan-out across the five `stats-*` calculator microservices with graceful degradation, enforces **statistical disclosure control (k-anonymity small-cell suppression)**, manages materialized snapshot caching (`stats.computed_snapshots`), and records export audit events (`stats.export_audits` + `user_admin.audit_logs`). Also exposes a restricted high-level overview RPC to `website-service` for `/portal/statistics`. |
| **`stats-demographics`** (`services/stats-demographics/`) | `statistics` (`snet-statistics`, private / non-public) | Pure-Go microservice computing **Population Demography & Actuarial Mortality** statistics (age–sex pyramids, secondary sex ratio at birth, generation-depth & twin cohorts, Kaplan-Meier survival curves, abridged life tables $l_x, q_x, e_x$, TFR, NRR, ASFR, parity, and inter-birth intervals). |
| **`stats-genetics`** (`services/stats-genetics/`) | `statistics` (`snet-statistics`, private / non-public) | Pure-Go microservice computing **Population Genetics, Mendelian Inheritance & Gamete Selection** statistics (ABO/RhD Hardy-Weinberg Equilibrium $\chi^2$/$p$-values across generations, Mendelian trio segregation, observed vs. expected heterozygosity $H_o/H_e$, Wright's $F_{IS}$, mutation rates, oocyte atresia depletion, X/Y sperm ratios, `sim-gamete-surface` non-fastest-sperm win rates, consecutive-ejaculation `quality_factor` decay, and post-birth pigment maturation curves). |
| **`stats-reproduction`** (`services/stats-reproduction/`) | `statistics` (`snet-statistics`, private / non-public) | Pure-Go microservice computing **Reproductive Biology, Endocrinology & Fertility Dynamics** statistics (menarche & climacterium age distributions, cycle length/variability strata, empirical age- & sex-stratified `fertility_score` quantile fans, per-cycle/per-encounter fecundability with Wilson 95% CIs, contraception pill/breakthrough & condom/rupture failure rates, emergency contraception BMI attenuation, Viagra trade-offs, `FEMALE_ORGASM` `VAGINAL` vs. `CLITORAL` stratified relative risk, `vaginismus` completion effects, and `LIVE_PRIMARY` vs. `REPLAY_IMMUTABLE` conception comparisons). |
| **`stats-obstetrics`** (`services/stats-obstetrics/`) | `statistics` (`snet-statistics`, private / non-public) | Pure-Go microservice computing **Gestation, Prenatal Loss & Perinatal Epidemiology** statistics (gestational duration & preterm/term/post-term strata by parity and twin cohort, stage-specific `sim-prenatal-loss` incidence [`PRE_IMPLANTATION_LOSS`, `EARLY_MISCARRIAGE`, `LATE_MISCARRIAGE`, `STILLBIRTH`] with 95% CIs, maternal/paternal age hazard curves, attribution breakdowns, maternal-fetal RhD sensitization & `prenatal_care_tier`/RhIg prophylaxis efficacy, recurrent-loss risk, gestational `waking_heart_rate_bpm`/weight trajectories, and postpartum/post-loss recovery intervals). |
| **`stats-physiology`** (`services/stats-physiology/`) | `statistics` (`snet-statistics`, private / non-public) | Pure-Go microservice computing **Human Physiology, Anthropometrics & Clinical Health Trajectories** statistics (age- and sex-stratified LMS/quantile growth & medical body-composition curves for height, weight, BMI, body fat, lean mass, skeletal muscle, water, bone mass, visceral fat, BMR, and BSA by `muscle_condition`; lifecycle `waking_heart_rate_bpm` quantiles by `heart_health`; systolic/diastolic blood pressure by `blood_type`; `VO2 max`, metabolic, immune, sleep, and stress Spearman $\rho$ / Pearson $r$ correlation matrices with fertility/intercourse indicators and mortality hazards). |

### 3. Biology-Research Statistical Domains & Methodological Rigor

Every statistic returned by the `stats-*` microservices includes structured scientific metadata so biology researchers can evaluate validity and reproducibility directly:

- **Point Estimates & Uncertainty Quantification:** Proportions include **Wilson score 95% confidence intervals**; continuous biological traits include sample size $N$, mean, standard deviation, and robust quantiles (`p5`, `p25`, `p50` median, `p75`, `p95`, IQR); hypothesis/goodness-of-fit summaries include test statistic ($\chi^2$, log-rank, Mantel-Haenszel relative risk / odds ratio), degrees of freedom, and $p$-value calculated deterministically in pure Go.
- **Cohort Stratification & Filtering:** Scientists may stratify queries across bounded biological dimensions: simulated calendar era / decade, biological sex (`FEMALE` | `MALE`), chronological age band, generation depth (`G0`..`Gn`), `creation_source` (`CONCEPTION` | `SYSTEM_SEED` | `GM_NPC` | `PLAYER_NEW_FAMILY` | `PLAYER_GROUP_JOIN`), `simulation_scope` (`GROUP` | `PLAYER_STANDALONE`), `simulation_mode` (`LIVE_PRIMARY` | `REPLAY_IMMUTABLE`), `prenatal_care_tier`, `blood_type` / `rh_sensitized`, `heart_health`, `muscle_condition`, active pharmacological class, and producing `sim-*` semantic `service_version` (enabling longitudinal model-version validation as biological microservices evolve).
- **Provenance & Scientific Traceability:** Every computed response and exported aggregate dataset embeds exact `stats-*` and upstream `sim-*` semantic `service_version` ranges, snapshot UTC timestamp, applied cohort filters, minimum k-anonymity threshold, and cell-suppression flags.

### 4. Privacy, De-Identification & Statistical Disclosure Control (Zero PII)

To guarantee that `SCIENTIST` access exposes **only** anonymized statistical data and can never identify Players, Groups, or individual Characters:

1. **CQRS Separation & De-Identification at Ingestion (`stats-ingestor`):**
   - `stats-ingestor` consumes domain events asynchronously from NATS JetStream (`snet-messaging`) and persists into its isolated **`stats.*`** PostgreSQL 18+ schema (`stats_app` least-privilege DB role with **zero `SELECT` privileges on `user_admin.*`, `chat.*`, `website.*`, or `character_registry.*`**).
   - Direct identifiers (`user_uuid`, email, display name, Group name, character `name`, raw `character_uuid`, raw diploid DNA sequences, raw SQLite files) are **stripped prior to storage**—replaced solely with non-reversible keyed cohort/subject deduplication hashes (`HMAC-SHA-256` with rotation-isolated analytics salt stored in Azure Key Vault) so longitudinal transitions (e.g., survival duration or inter-birth intervals) can be aggregated accurately without ever revealing identity.
   - `snet-statistics` has **zero network route** (enforced by Azure NSGs + Kubernetes `NetworkPolicy` per [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)) to `snet-simulation`, `snet-chat`, or `snet-character-sheet` OLTP RPCs.
2. **k-Anonymity Small-Cell Suppression & Secondary Suppression (`stats-aggregator` & `stats-*`):**
   - Every query result enforces a mandatory minimum cohort cell size **`k >= 10`** (configurable via `libs/config` `STATS_MIN_COHORT_K`, default `10`, fail-fast rejecting `< 10` in `staging`/`prod`).
   - Any stratum or histogram bin containing fewer than `k` distinct simulated individuals (or fewer than `k` distinct events where applicable) is suppressed (`suppressed: true`, value omitted) alongside **complementary secondary suppression** on totals/sibling strata when a single suppressed cell could otherwise be deduced by subtraction.
   - Continuous distributions expose binned histograms and quantiles (`p5`–`p95`)—never raw unmasked single-subject extrema (`min`/`max`) that could fingerprint an outlier character.
3. **Aggregate-Only Exports & Immutable Auditing:**
   - Reproducible CSV and JSON exports under `/science/exports/*` contain **exclusively k-anonymized aggregate statistical tables** with methodology headers—never row-level individual character microdata.
   - Export requests are rate-limited and recorded in `stats.export_audits` and `user_admin.audit_logs` (`SCIENTIFIC_EXPORT_REQUESTED` with `user_uuid`, filter fingerprint, dataset domain, format, and `service_version`).

### 5. Website UI/UX Experience Behind the Login Wall (`frontend-science`, `/science/*`)

The **Scientific Research Observatory** delivers a dedicated, publication-grade web experience built strictly in pure Go (`frontend-science`, Go + **Gin**, `html/template` / `templ`, progressive HTMX, and server-rendered inline SVG visualizations—zero Node.js/TypeScript SPA build chain and zero external CDN scripts per [ADR-0011](ADR-0011-go-as-sole-programming-language.md)):

- **Login Wall & Strict 6-Page Public Allow-List Alignment ([ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)):**
  - `/science` and `/science/*` sit strictly behind `frontend-gateway`'s default-deny login wall: unauthenticated HTML requests receive `303`/`302` redirect to `/auth/sign-in` (with same-origin `next` validation); unauthenticated HTMX/JSON/export requests receive `401 Unauthorized`; authenticated non-`SCIENTIST` roles (`PLAYER`, `GAME_MASTER`, `SYSTEM_ADMIN`) receive `403 Forbidden`.
  - All `/science/*` responses emit `Cache-Control: private, no-store`, `Vary: Cookie, Authorization`, and strict CSP headers (zero `unsafe-inline` scripts). `/science/` is disallowed in `/robots.txt`.
- **Research-Focused Information Architecture & UX:**
  - **Clean Scientific Workspace Shell:** Shares `frontend-website`'s accessible typography and persistent legal footer (`/imprint`, `/privacy`), while intentionally omitting all RPG chrome (no Character Sheet links, no Group/Campaign switchers, no Start Simulation triggers, no Chat panel, no GM/Admin menus).
  - **Dedicated Domain Dashboards:**
    - `/science` — **Observatory Overview:** Population-scale KPI cards, active biological model `service_version` summary, latest refresh timestamp, k-anonymity compliance banner, and navigation into the five scientific research workspaces.
    - `/science/demographics` — **Demography & Actuarial Survival:** Age–sex population pyramid SVG, Kaplan-Meier survival curves with 95% CI bands, abridged life table ($l_x, q_x, e_x$), TFR/NRR/ASFR trends, and sex-ratio $\chi^2$ panel.
    - `/science/genetics` — **Population Genetics & Gamete Selection:** ABO/RhD Hardy-Weinberg observed-vs.-expected grouped bar SVG with $\chi^2$/$p$-value badges, multi-generational heterozygosity & $F_{IS}$ trajectory plots, oocyte reserve atresia curves, `sim-gamete-surface` non-fastest-sperm selection breakdown, and consecutive-ejaculation decay charts.
    - `/science/reproduction` — **Reproductive Biology & Fertility:** Menarche & climacterium age curves, male & female age-stratified `fertility_score` quantile fan SVGs, cycle-length histograms, and stratified fecundability / contraception / pharmacological / `FEMALE_ORGASM` (`VAGINAL` vs. `CLITORAL`) comparative risk tables.
    - `/science/obstetrics` — **Gestation, Prenatal Loss & Perinatal Epidemiology:** Gestational-age distribution SVG, stage-specific prenatal-loss cascade & maternal/paternal age hazard curves, RhD sensitization & `prenatal_care_tier`/RhIg prophylaxis comparison tables, and maternal gestational HR/weight/recovery curves.
    - `/science/physiology` — **Physiology, Anthropometrics & Health:** Age- and sex-stratified LMS anthropometric & body-composition curves (`BMI`, `body_fat_percentage`, `lean_body_mass_kg`, `bmr_kcal`), lifecycle `waking_heart_rate_bpm` bands by `heart_health`, blood pressure & `VO2 max` distributions, and Spearman/Pearson physiological correlation heatmap SVG.
    - `/science/exports` — **Reproducible Aggregate Data Exports:** Interactive aggregate table preview and one-click CSV / JSON download embedding methodological provenance, filter specification, suppression flags, and semantic `service_version` metadata.
  - **Accessible Visualizations & Progressive Interactivity:** Every inline SVG chart uses colorblind-safe palettes, semantic `<title>`/`<desc>` ARIA metadata, and a synchronized accessible HTML data table toggle. Filter forms use progressive HTMX partial swaps (`hx-get`, `hx-target`) that degrade cleanly to standard HTTP `GET` form submissions if JavaScript is disabled.
  - **Graceful Degradation:** When any single `stats-*` backend service is temporarily unavailable or exceeds its gRPC deadline, `stats-aggregator` serves the last valid `stats.computed_snapshots` entry with a visible `"Last updated ..."` freshness notice or degrades solely that dashboard panel without failing the remaining research views.

### 6. PostgreSQL 18+ Read-Model Schema (`stats.*`)

`stats-ingestor`, `stats-aggregator`, and `stats-*` operate on the isolated **`stats.*`** schema in PostgreSQL 18+ ([ADR-0001](ADR-0001-minimum-postgresql-version.md), `pgx/v5`, least-privilege role `stats_app`, `sslmode=verify-full` over `snet-postgresql`, native `uuidv7()` primary keys):

| Table | Key Columns & Constraints | Purpose |
| :--- | :--- | :--- |
| **`stats.ingested_events`** | `event_id` (`UUID` PK), `event_subject` (`TEXT`), `source_service_version` (`TEXT`), `ingested_at` (`TIMESTAMPTZ`) | Idempotency ledger ensuring at-least-once NATS JetStream deliveries never double-count analytical facts. |
| **`stats.cohort_subjects`** | `subject_hash` (`BYTEA` PK — keyed HMAC-SHA-256, zero PII/raw UUID), `gender`, `creation_source`, `generation_depth`, `blood_type`, `birth_era_year`, `death_era_year` (nullable), `lifespan_days` (nullable), `is_prenatal_loss` (`BOOLEAN`), `menarche_age_days` (nullable), `climacterium_age_days` (nullable), `is_twin` (`BOOLEAN`), `source_versions` (`JSONB`) | De-identified subject-level analytical projection supporting life tables, Kaplan-Meier survival, HWE genetics, and demographic stratification with zero direct identifiers. |
| **`stats.reproduction_events`** | `id` (`uuidv7()` PK), `event_era_year`, `simulation_scope`, `simulation_mode`, `maternal_age_band`, `paternal_age_band`, `maternal_fertility_band`, `paternal_fertility_band`, `contraception_state`, `roleplay_modifier_class`, `orgasm_type` (nullable), `ejaculation_quality_factor`, `surface_fit_non_fastest_win` (nullable `BOOLEAN`), `conceived` (`BOOLEAN`), `source_service_version` | De-identified reproduction & gamete-selection analytical facts for fecundability, contraception, sperm-surface selection, and `FEMALE_ORGASM` epidemiology. |
| **`stats.pregnancy_outcomes`** | `id` (`uuidv7()` PK), `conception_era_year`, `simulation_mode`, `is_reappearance_pregnancy`, `maternal_age_band`, `paternal_age_band`, `maternal_blood_type`, `rh_sensitized_prior`, `rh_sensitized_post`, `prenatal_care_tier`, `gestation_days`, `is_multiple_gestation`, `outcome` (`LIVE_BIRTH` \| `PRE_IMPLANTATION_LOSS` \| `EARLY_MISCARRIAGE` \| `LATE_MISCARRIAGE` \| `STILLBIRTH`), `primary_cause_category`, `recovery_days`, `source_service_version` | De-identified obstetric and prenatal-loss epidemiological facts supporting gestational duration, stage-specific loss hazards, and RhD prophylaxis statistics. |
| **`stats.physiology_observations`** | `id` (`uuidv7()` PK), `subject_hash`, `observation_era_year`, `age_band`, `gender`, `is_pregnant`, `height_cm`, `weight_kg`, `bmi`, `body_fat_pct`, `lean_body_mass_kg`, `bmr_kcal`, `heart_health`, `waking_heart_rate_bpm`, `muscle_condition`, `bp_systolic`, `bp_diastolic`, `vo2_max`, `metabolic_health`, `immune_health`, `sleep_quality`, `stress_level`, `fertility_score`, `source_service_version` | De-identified longitudinal physiological and anthropometric measurements supporting growth/body-composition reference curves, waking-HR bands, and health correlation matrices. |
| **`stats.computed_snapshots`** | `id` (`uuidv7()` PK), `dataset_key` (`TEXT`), `filter_fingerprint` (`TEXT`), `k_threshold` (`INT CHECK (k_threshold >= 10)`), `sample_size_n` (`INT`), `payload` (`JSONB`), `content_sha256` (`TEXT`), `refreshed_at`, `expires_at`, `service_version`; `UNIQUE (dataset_key, filter_fingerprint)` | Materialized, k-anonymized aggregate statistical snapshots accelerating Observatory page loads and enabling graceful degradation. |
| **`stats.export_audits`** | `id` (`uuidv7()` PK), `occurred_at`, `scientist_user_id` (`UUID`), `dataset_key`, `filter_fingerprint`, `export_format` (`CSV` \| `JSON`), `k_threshold`, `suppressed_cell_count`, `correlation_id`, `service_version` | Append-only audit trail (`REVOKE UPDATE, DELETE`) tracking every aggregate dataset export alongside `user_admin.audit_logs`. |

### 7. End-to-End Ingestion, Login-Wall & Scientific Query Flow

```mermaid
sequenceDiagram
    participant Sim as sim-* & character-registry (snet-simulation / snet-character-sheet)
    participant Bus as NATS JetStream (snet-messaging, TLS 1.3)
    participant Ingest as stats-ingestor (snet-statistics)
    participant PG as PostgreSQL 18+ (stats.*, verify-full)
    participant Visitor as Unauthenticated Browser / Non-Scientist
    participant Scientist as Biology Scientist Browser (SCIENTIST)
    participant GW as frontend-gateway (snet-frontend)
    participant SciUI as frontend-science (snet-frontend)
    participant Agg as stats-aggregator (snet-statistics)
    participant Calc as stats-demographics / genetics / reproduction / obstetrics / physiology
    participant UA as user-admin (snet-user-admin)

    Note over Sim,PG: Path A — Asynchronous De-Identified CQRS Ingestion (Zero OLTP Impact, Zero PII)
    Sim->>Bus: Publish domain events (sim.conception.occurred, sim.dna.calculated, sim.prenatal_loss.occurred, sim.health.updated, ...)
    Bus-->>Ingest: Deliver event batch (TLS 1.3 / mTLS)
    Ingest->>Ingest: Check stats.ingested_events idempotency - strip user_uuid, names & raw character_uuid - HMAC-hash subject key
    Ingest->>PG: Upsert de-identified facts into stats.* (stats_app role only)
    Ingest->>Bus: Publish stats.snapshot.refreshed (cache invalidation signal)

    Note over Visitor,GW: Path B — Login Wall & Non-Scientist Rejection
    Visitor->>GW: GET /science/genetics (unauthenticated)
    GW-->>Visitor: 303 Redirect to /auth/sign-in (or 401 for HTMX/JSON) - Zero statistics leaked
    Visitor->>GW: GET /science/genetics (authenticated PLAYER / GAME_MASTER / SYSTEM_ADMIN)
    GW-->>Visitor: 403 Forbidden (role mismatch)
    Scientist->>GW: GET /sheets/* or /chat/* or POST /sim/start (authenticated SCIENTIST)
    GW-->>Scientist: 403 Forbidden (SCIENTIST strictly barred from role-play, chat & simulation starts)

    Note over Scientist,UA: Path C — Authenticated Biology Scientist Observatory Query & Export
    Scientist->>GW: GET /science/genetics?generation=all&era=1900-2000 (HTTPS + Ed25519 JWT role=SCIENTIST)
    GW->>GW: Verify Ed25519 JWT signature & role equals SCIENTIST
    GW->>SciUI: Forward authenticated SCIENTIST request (mTLS)
    SciUI->>Agg: gRPC GetGeneticsStatistics(filters, actor_context) (mTLS)
    Agg->>UA: gRPC AuthorizeAction(user_id, role=SCIENTIST, action=STATS_READ_GENETICS)
    UA-->>Agg: Authorized (strictly read-only scientific scope)
    Agg->>PG: Check valid stats.computed_snapshots (filter_fingerprint, k >= 10)
    opt Snapshot Miss or Expired
        Agg->>Calc: Bounded errgroup mTLS gRPC fan-out (stats-genetics, stats-demographics, ...)
        Calc->>PG: Query de-identified stats.* tables (zero PII columns)
        Calc-->>Agg: Aggregate statistics (HWE chi-square, p-values, 95% CIs, k-anonymity cell counts)
        Agg->>Agg: Enforce k-anonymity (>= 10) & complementary secondary suppression
        Agg->>PG: Cache k-anonymized result in stats.computed_snapshots
    end
    Agg-->>SciUI: k-anonymized GeneticsStatistics + service_version provenance
    SciUI-->>Scientist: Server-rendered HTML + accessible inline SVG charts + Cache-Control private, no-store
```

---

## Options Considered

| Option | Description | Evaluation |
| :--- | :--- | :--- |
| **1. Dedicated `SCIENTIST` Role + Dedicated Pure-Go `stats-*` Microservices (`statistics` / `snet-statistics`) + `frontend-science` (`/science/*`) Behind Login Wall** | Add `SCIENTIST` as the 4th RBAC role strictly barred from role-play/simulations/chat/admin, decouple de-identified analytical read models (`stats.*`) via NATS JetStream (`stats-ingestor`), compute domain statistics in five pure-Go calculator services coordinated by `stats-aggregator` with k-anonymity suppression, and render an authenticated pure-Go Observatory UI via `frontend-science`. | **Selected.** Satisfies every scientific, security, privacy, Go-only ([ADR-0011](ADR-0011-go-as-sole-programming-language.md)), private-subnet ([ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)), and 6-page-public-allow-list ([ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)) invariant cleanly while shielding live OLTP gameplay from analytical query load. |
| **2. Python / R Analytics Stack (FastAPI + pandas/SciPy/JupyterHub)** | Deploy Python or R microservices/notebooks for biological statistics and plotting. | **Rejected.** Directly violates PrincessPink's Go-only policy ([ADR-0011](ADR-0011-go-as-sole-programming-language.md)), introduces heavy non-distroless images, duplicates `libs/*` auth/logging/telemetry/config/mTLS infrastructure, and expands CVE/supply-chain risk. Pure Go cleanly computes life tables, $\chi^2$, Wilson CIs, correlations, and server-side SVG charts. |
| **3. Direct Read Queries Against Live `character_registry.*` Tables from `website-service`** | Reuse `website-service` and grant it SQL read access to `character_registry.*` and `sim_clock.*` to run analytical aggregations on demand. | **Rejected.** Violates bounded-context schema isolation (`website.*` vs. `character_registry.*`), risks heavy analytical `GROUP BY` scans degrading live RPG character-sheet and simulation latency, couples editorial CMS traffic with scientific research workloads, and weakens zero-PII isolation. |
| **4. Reuse `PLAYER` or `GAME_MASTER` Role with a Feature Flag for Scientists** | Give biology scientists a `PLAYER` or `GAME_MASTER` account flagged to view extended statistics. | **Rejected.** Directly violates the requirement that scientific access **only** allows statistical data and forbids role-play and starting simulations. Mixing roles breaks least-privilege separation of duties and invites accidental gameplay/simulation access. |
| **5. Publicly Accessible Unauthenticated Statistics Dashboard** | Expose the biology research observatory publicly without logging in. | **Rejected.** Directly violates both the user requirement to present statistics behind a login wall and PrincessPink's strict **6-page public webpage allow-list** ([ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)). |

---

## Rationale & Alignment with PrincessPink Requirements

1. **Strict Separation of Duties & Zero Role-Play / Simulation Surface ([ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md)):**
   Making `SCIENTIST` a dedicated, non-gameplay 4th role guarantees defense in depth at `frontend-gateway`, `user-admin`, and every domain microservice: a biology scientist can explore deep empirical population statistics while remaining structurally incapable of joining Groups, viewing character sheets, using chat, triggering GM role-play events, or starting either `GROUP` or `PLAYER_STANDALONE` simulations.
2. **Genuine Scientific Utility for Biology Researchers:**
   Decomposing calculations into five focused biological domains (`stats-demographics`, `stats-genetics`, `stats-reproduction`, `stats-obstetrics`, `stats-physiology`) directly exposes PrincessPink's deepest biological mechanics—Mendelian ABO/RhD Hardy-Weinberg dynamics, gamete surface-fit selection, oocyte atresia, age-specific fertility and fecundability, prenatal loss and RhD prophylaxis epidemiology, waking heart rate and anthropometric curves, and actuarial mortality—with proper statistical rigor (confidence intervals, hypothesis tests, version provenance, and reproducible aggregate exports).
3. **Zero Technology Breaks & Uniform Engineering Discipline ([ADR-0011](ADR-0011-go-as-sole-programming-language.md), [ADR-0014](ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)):**
   All eight new services (`frontend-science` + 7 `stats-*` services) are pure Go 1.27+ (`CGO_ENABLED=0`, `distroless/static`) sharing `go.work`, `libs/logging`, `libs/telemetry`, `libs/proto`, `libs/config`, `libs/uuid`, `Makefile`, `golangci-lint`, Qodana, `govulncheck`, and Trivy—using server-rendered HTML/HTMX and pure-Go SVG charts with strict CSP.
4. **Hard Network, Schema & Privacy Boundaries ([ADR-0001](ADR-0001-minimum-postgresql-version.md), [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)):**
   Isolating `stats-*` in private subnet `snet-statistics` with zero L3/L4 route to `snet-simulation`/`snet-character-sheet`/`snet-chat`, isolating data in `stats.*` via de-identifying CQRS ingestion, enforcing k-anonymity (`k >= 10`) + secondary suppression, and locking `/science/*` behind the login wall with `Cache-Control: private, no-store` ensures zero PII disclosure, zero OLTP contention, and full preservation of the 6-page public allow-list.

---

## Consequences

### Positive
- Biology scientists gain a dedicated, purpose-built, accessible Research Observatory (`/science/*`) delivering genuinely useful, publication-grade biological statistics behind the login wall.
- Role-play, Group campaigns, character ownership, chat, and simulation initiation remain 100% unreachable by `SCIENTIST` accounts across edge, RPC, and database layers.
- Live RPG gameplay and simulation pipelines (`character-registry`, `sim-*`) are completely shielded from heavy analytical query loads via asynchronous `stats.*` CQRS read models and snapshot caching.
- Independent semantic versioning of each `stats-*` microservice lets statistical methods evolve and be cited alongside `sim-*` model versions without breaking contracts (`libs/proto/princesspink/statistics/v1`).

### Trade-offs & Operational Notes
- **Additional Microservices & Private Subnet:** Adds `services/frontend-science/` (`snet-frontend`) and seven `services/stats-*/` microservices in a new private AKS namespace/subnet (`statistics` → `snet-statistics`), requiring VNet CIDR allocation, per-subnet NSGs, `NetworkPolicy`, `libs/proto/princesspink/statistics/v1` contracts, and CI/CD entries.
- **Bounded Eventual Consistency:** Because `stats-ingestor` consumes NATS JetStream events asynchronously and `stats-aggregator` caches materialized snapshots (`stats.computed_snapshots`), research dashboards reflect newly simulated events after bounded ingestion/cache lag (seconds to minutes)—clearly communicated via a `"Last updated ..."` timestamp on every Observatory view.
- **Eco Modus On-Demand Activation & Zero-Loss Backlog Catch-Up ([ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)):** Under Eco Modus (`Tier 1: statistics`), `frontend-science` and all seven `stats-*` microservices scale cleanly to **`0` replicas** (and `np-statistics` to `0` VMs in `DEEP_ECO`) whenever zero `SCIENTIST` sessions are active past the idle/post-logout cooldown and `stats-ingestor` durable consumer lag is `0`. Upon `SCIENTIST` sign-in (`user.session.prewarming` / `user.session.started`), `eco-orchestrator` + KEDA `ExternalPushScaler` wake all eight services in parallel (`<= 10 s` warm node / `<= 90 s` cold VM), `frontend-gateway` displays a branded HTMX readiness screen (`/eco/status`) if still warming, and `stats-ingestor` drains buffered `SIMULATION_LIFECYCLE` events idempotently via its durable JetStream consumer while `frontend-science` renders a non-blocking synchronization banner until `stats.snapshot.refreshed` confirms lag `== 0`. A high-water-mark KEDA backlog trigger (`ECO_STATS_MAX_BACKLOG_LAG`) wakes **strictly `stats-ingestor` alone** during long offline periods so biological facts are never dropped even if no `SCIENTIST` logs in for weeks.
- **Small-Cohort Suppression & Idempotent Bootstrap Readiness on Fresh Deployments ([ADR-0017](ADR-0017-system-setup-and-bootstrap-process.md)):** During initial system setup, `stats-ingestor migrate` and `stats-ingestor bootstrap` run inside `snet-statistics` using least-privilege `stats_migrator`/`stats_app` credentials (zero grants on any non-`stats.*` schema), verify `STATS_HMAC_PEPPER_FILE` key-version parity, enforce `STATS_MIN_COHORT_K >= 10` (`staging`/`prod`), and register durable NATS JetStream consumers on `SIMULATION_LIFECYCLE`. Newly bootstrapped deployments with small simulated populations (`< 10` characters in a stratum) will display k-anonymity suppression notices until sufficient population volume accumulates; fixed-seed `//go:build simulation` tests must verify both mathematical accuracy on large cohorts and strict suppression on sub-threshold cohorts.
- **Self-Service `SCIENTIST` Registration & Anti-Abuse Discipline (`#81`):** Permitting direct `SCIENTIST` sign-up at `/auth/sign-up` lowers friction for biology researchers while preserving confidentiality through layered safeguards: login-wall enforcement, zero-PII `stats.*` CQRS de-identification, k-anonymity (`k >= 10`) + secondary suppression + quantile-only reporting, email verification & cloud MFA (`REQUIRE_SCIENTIST_MFA`), query/export rate limiting, immutable export audits, and immediate `SYSTEM_ADMIN` banning (`BanUser`) for abusive accounts.
- **Phased Delivery Alignment:** `SCIENTIST` self-registration (`AuthService.Register` with `RegistrationRole`), email verification, JWT claims, MFA policy, `SYSTEM_ADMIN` banning, and 4-role `AuthorizationService` rules land in **Phase 1** (`user-admin`), while `frontend-science`, `stats-ingestor`, `stats-aggregator`, and the five `stats-*` calculator microservices land in **Phase 4** once full lifecycle, prenatal-loss, health, and mortality event streams are live (with `snet-statistics` AKS IaC finalized in **Phase 5**).
