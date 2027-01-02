# ADR-0026: In-Game Currency ("Love Pound" & "Love pennies"), Reproductive Pricing, Child Support & Role-Play Economy

- **Status:** Accepted *(Phase 2 Wave 2C `attr-wallet-balance` [`P2-72`] & Waves 2D–2E Sheet/Route Integration -> Phase 3 Core Economy Launch -> Phase 4 Full Child-Support, Inheritance & Gamification Bounties -> Phases 4.5–5 Cloud Hardening)*
- **Date:** 2026-12-26
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/Concept.md`](../Concept.md), [`docs/domain/data-models.md`](../domain/data-models.md), [`docs/ROADMAP.md`](../ROADMAP.md), [`docs/api/README.md`](../api/README.md), [`docs/SETUP.md`](../SETUP.md), [`docs/DEVELOPER_GUIDE.md`](../DEVELOPER_GUIDE.md), [`docs/BIOLOGY_SCIENTIST_GUIDE.md`](../BIOLOGY_SCIENTIST_GUIDE.md), [`docs/PHASE5_AZURE_GITHUB_CHECKLIST.md`](../PHASE5_AZURE_GITHUB_CHECKLIST.md), [`docs/architecture/system-context.md`](system-context.md), [`docs/architecture/c4-model.md`](c4-model.md), [`README.md`](../../README.md), [`AGENTS.md`](../../AGENTS.md), [`SECURITY.md`](../../SECURITY.md), [`CONTRIBUTING.md`](../../CONTRIBUTING.md), [`ADR-0001`](ADR-0001-minimum-postgresql-version.md), [`ADR-0003`](ADR-0003-shared-logging-library.md), [`ADR-0004`](ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0006`](ADR-0006-shared-configuration-library.md), [`ADR-0007`](ADR-0007-shared-uuid-utilities.md), [`ADR-0010`](ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0011`](ADR-0011-go-as-sole-programming-language.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0015`](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0016`](ADR-0016-technical-system-administration.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0019`](ADR-0019-player-experience-and-add-class-level-system.md), [`ADR-0020`](ADR-0020-character-desire-points-and-biological-recovery.md), [`ADR-0021`](ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md), [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`ADR-0025`](ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)

---

## Context

PrincessPink presents a scientific, population-level simulation of human reproduction and multi-generational lineage through an AD&D-inspired pen-and-paper RPG interface (`docs/Concept.md`). Players toggle gender-eligible medical drugs (`CONTRACEPTION_PILL`, `VIAGRA`), declare non-pharmacological barrier contraception (`CONDOM`, `DUAL_METHOD`), navigate `EMERGENCY_CONTRACEPTION` and clinical care (`STANDARD`/`ADVANCED` prenatal checkups, `RhIg` prophylaxis, `vaginismus` therapy, `REALISTIC_FOG` pregnancy/ovulation tests), generate parentless founder characters (`sim-character-generator`), raise multi-generational children across Groups and `PLAYER_STANDALONE` lineages, and collaborate with other Players and Game Masters.

Until now, PrincessPink's gameplay lacked an **in-game currency and economic loop**. Without an explicit currency:
- Contraceptive pills, condoms, Viagra, emergency contraception, and diagnostic/clinical kits carried zero opportunity cost, weakening tabletop budgeting and realistic family-planning trade-offs;
- Raising multiple children carried no ongoing financial commitment (**child support**), eliminating the classic real-world economic relationship between modest preventive contraception costs and substantial 18-year child-rearing costs;
- Newly generated **founder characters** lacked a realistic starting financial footing; and
- Players and Game Masters had no structured, audited mechanism to **earn money**, **send or request money between Players**, or **award role-play stipends/grants from a Game Master**.

Designing an in-game economy for PrincessPink must satisfy **eight hard domain and architectural constraints**:

1. **Exact Currency Unit & Zero-Float Precision:** The sole in-game currency is the **Love Pound (`LP`, display symbol `L£`)**, subdivided into **`1 Love Pound = 100 Love pennies` (`1 LP = 100 lp`)**. All stored prices, balances, wages, transfers, and child-support calculations must use exact signed/unsigned **64-bit integer minor units (`amount_pennies`)** — never floating-point arithmetic.
2. **Mathematical Consistency Across Contraceptives, Clinical Care, Child Support, Wages & Founder Starting Amounts:** Prices for condoms, contraceptive pills, Viagra, emergency contraception, diagnostic/clinical services, ongoing **child support** (ages `0–17`), adult disposable income, and **founder starting amounts** must sit on a coherent, real-world-inspired purchasing-power scale stored strictly in an **`ML-DSA-65` + `SHA-384`-signed read-only SQLite reference dataset** (`economy_reference_curves.sqlite`, zero hardcoded magic constants) and scaled uniformly per Group so relative affordability ratios always remain consistent.
3. **100% Virtual Currency, Zero Real-Money, Zero Violence & Zero Pay-to-Win (`Concept §1.3`, `ADR-0019`):** Love Pounds are strictly fictional tabletop RPG currency — never purchased with fiat/crypto, never redeemable for real money, and never allowed to buy biological stat buffs (`FER`–`COM`), DNA rerolls, menopause bypasses, `0 DP` satiety or male zero-erection bypasses (`ADR-0020`), breast/mortality modifiers (`ADR-0021`), AD&D class XP/levels (`ADR-0019`), or `GAME_MASTER` privileges (`ADR-0010`). Unpaid child support must never inflict violence, punitive imprisonment, or artificial biological harm on children.
4. **Compatibility With `REPLAY_IMMUTABLE` History, Multi-Group Campaigns & Anti-Farming (`Concept §2.8`):**
   - Already-simulated `REPLAY_IMMUTABLE` characters reappearing in a new Group must participate in that Group's economy (buying encounter condoms, receiving GM grants, paying child support for newly conceived reappearance children) **without mutating sealed `CHARACTER_ATTRIBUTE_HISTORY` or historical `CONTRACEPTION_PILL`/`VIAGRA` intervals**.
   - Love Pounds minted by a Game Master (`GM_GRANT`) inside Group `G1` must **never** leak uncapped into another GM's Group `G2` or destabilize the global off-group economy.
   - Generating throwaway founder characters (`PLAYER_NEW_FAMILY` / `PLAYER_GROUP_JOIN`) must **never** allow infinite starter-grant money farming.
5. **Strict Login Wall, 4-Role RBAC & Lineage Redaction (`ADR-0010`, `ADR-0013`, `ADR-0015`):** All economy UIs sit behind `frontend-gateway`'s default-deny login wall (preserving the strict 6-page public allow-list), accessible exclusively to active **`PLAYER`** and **`GAME_MASTER`** accounts. **`SCIENTIST`** (read-only de-identified statistics) and **`SYSTEM_ADMIN`** (hard single-role exclusivity) are strictly denied (`403` / `codes.PermissionDenied`). Wallet balances and arrears must never leak on 3-field `RedactedLineageNode` family-tree responses (`Concept §2.12`).
6. **Clean DDD Bounded-Context Isolation & Zero Rework on Signed-Off Phase 2 Waves `2A`–`2B` (`docs/domain/data-models.md`):** Phase 2 Waves `2A`–`2B` (`P2-01`–`P2-09`) are already signed off on `main` with frozen `user_admin.*`, `website.*`, `chat.*`, and `character_registry.*` schemas. The economy must NOT bloat `character_registry.*` (keeping biology pure) or violate `gamification-service`'s read-only async consumer role, and must fit inside the existing **14 private Azure VNet subnets** (`ADR-0012`) with zero new subnets.
7. **Quantum-Safe Encryption (`ADR-0024`) & EU GDPR Compliance (`ADR-0025`):** Free-text transfer memos, GM rationales, and outbox payloads must use `libs/crypto` `ppenc1` AEAD under an isolated schema Root KEK (`ECONOMY_KEK_FILE`), support federated Art. 15/20 JSON export (redacting third-party counterparty PII per Art. 15(4)), and handle Art. 17 erasure cleanly without breaking double-entry accounting invariants.
8. **Eco Modus Scale-to-Zero Compatibility (`ADR-0018`):** Recurring monthly income, subscription renewals, 7-day payment-request expirations, and monthly child-support installments must evaluate **lazily on read/write and coarse monthly `sim.tick.advanced` milestones** with zero always-on background polling pods.

---

## Decision

PrincessPink introduces the **Love Pound (`LP` / `L£`)** in-game currency (**`1 Love Pound = 100 Love pennies`**, stored strictly as exact integer `BIGINT` minor units `amount_pennies`), implemented by a dedicated, independently versioned pure-Go microservice **`services/economy-service`** deployed inside the existing **`character-sheet` Kubernetes namespace / `snet-character-sheet` private subnet** (Eco Modus **Tier `2B`**, zero new subnets) owning the isolated **9th PostgreSQL 19+ schema `economy.*`** (Bounded Context **`BC-10`**, isolated Root KEK **`ECONOMY_KEK_FILE`**, least-privilege roles `economy_migrator` / `economy_app`), backed by the `ML-DSA-65` + `SHA-384`-signed read-only **`data/refdata/economy_reference_curves.sqlite`** reference dataset, dedicated **`ECONOMY_EVENTS`** encrypted NATS JetStream stream (`economy.>`), and the stateless **Phase 2 (`P2-72`)** character-sheet attribute calculator **`services/attr-wallet-balance`** (Eco Modus Tier `2A`, shipping in Phase 2 Wave `2C` with a consumer-side `EconomyReader` port and graceful Phase 2 `L£ 0.00` fallback so the Character Sheet displays the character's money balance from day one and connects live to `economy-service` in Phase 3).

---

### 1. Currency Specification & Representation

| Property | Authoritative Standard |
| :--- | :--- |
| **Major Unit** | **Love Pound** — code **`LP`**, display symbol **`L£`** (e.g., `L£ 15.00`) |
| **Minor Unit** | **Love penny** (plural: **Love pennies**) — code **`lp`**, exact ratio **`1 Love Pound = 100 Love pennies`** (`1 LP = 100 lp`) |
| **Storage & Wire Type** | Exact integer minor units exclusively: PostgreSQL **`BIGINT` (`amount_pennies`)**, Go **`int64`**, Protobuf **`int64`**, SQLite **`INTEGER`**. **Zero floating-point (`float32`/`float64`/`REAL`) monetary math anywhere in the codebase.** |
| **Display Formatting** | Values `>= 100 lp` format deterministically as `L£ <major>.<2-digit-minor>` (e.g., `1500` → `L£ 15.00`, `840` → `L£ 8.40`); sub-pound unit prices may show `L£ 0.80 (80 lp)`. |
| **Legal / Gameplay Scope** | **100% virtual tabletop RPG currency.** Never sold for real money, never exchangeable for fiat or cryptocurrency, zero third-party payment gateways, zero pay-to-win biological stat buffs or XP purchases. |

---

### 2. Multi-Scope Double-Entry Wallet Architecture (`economy.wallet_accounts`)

To support founder starting amounts, multi-Group fairness, off-group `PLAYER_STANDALONE` play, Player-to-Player transfers, Game Master grants, and `REPLAY_IMMUTABLE` safety simultaneously, `economy-service` models every balance as a typed **double-entry account** (`economy.wallet_accounts`) where every financial event creates an immutable `economy.ledger_transactions` record plus two or more `economy.ledger_postings` rows strictly summing to **`0` (`SUM(signed_amount_pennies) == 0`)**:

| Account Scope (`account_scope`) | Unique Key & Owner | Purpose & Isolation Invariant |
| :--- | :--- | :--- |
| **`CHARACTER_GROUP`** | `(character_id, group_id)` *(owned by `CHARACTER.owner_user_id`, or `NULL` for budgeted `GM_NPC`)* | Active campaign purse of Character `C` inside Group `G`. Used for all in-Group earnings, pharmacy/condom purchases, child support, in-Group P2P transfers, and **GM grants/stipends**. **100% isolated per Group `G`** so `REPLAY_IMMUTABLE` reappearances never corrupt parallel timelines and GM `G1`'s grants never inflate GM `G2`'s economy. |
| **`CHARACTER_PERSONAL`** | `(character_id)` with `group_id IS NULL` | Character `C`'s personal off-group purse. Initialized immediately with the **Founder Starting Amount (`FOUNDER_GRANT`)** on `PLAYER_NEW_FAMILY` creation; funds `PLAYER_STANDALONE` contraceptive/drug purchases and standalone child support; receives bounded earned carryover on Group archive; settles on natural `DECEASED` via **Estate Inheritance**. |
| **`PLAYER_HOUSEHOLD`** | `(owner_user_id)` with `character_id IS NULL, group_id IS NULL` | Player account-level Love Pound treasury (active `PLAYER` / `GAME_MASTER` only; `SCIENTIST` & `SYSTEM_ADMIN` barred). Receives off-group P2P gifts, Phase 4 `gamification-service` Codex/Milestone/Challenge bounties, daily off-group Household Work earnings, and deceased-character estate settlements. Players may transfer funds into their own off-group characters (or bring up to `GROUP.simulation_config.economy.max_brought_in_pennies` when entering a Group). |
| **`SYSTEM_TREASURY`** | `(treasury_bucket, group_id)` *(platform or Group-local sink/mint)* | Double-entry counterparty accounts (`FOUNDER_MINT`, `INCOME_MINT`, `GM_MINT`, `PHARMACY_SHOP_SINK`, `CLINICAL_CARE_SINK`, `CHILD_UPKEEP_SINK`, `BOUNTY_MINT`). Ensures 100% closed double-entry conservation across every transaction. |

#### Entry Into a Group & `REPLAY_IMMUTABLE` Separation
- **New `PLAYER_GROUP_JOIN` Founder:** Opens `CHARACTER_GROUP(C, G)` credited directly with Group `G`'s scaled **Founder Starting Amount** (`FOUNDER_GRANT`).
- **Existing `LIVE_PRIMARY` Owned Character Entering Group `G`:** Opens `CHARACTER_GROUP(C, G)` funded from `CHARACTER_PERSONAL(C)` / `PLAYER_HOUSEHOLD` up to Group `G`'s configured cap (`max_brought_in_pennies`, default `L£ 2,500.00`) — or receives Group `G`'s configured starting stipend if entering below Group minimum — preventing wealthy characters from trivializing a low-income historical campaign.
- **Reappearing `REPLAY_IMMUTABLE` Character Entering Group `G`:** Opens a fresh Group-local `CHARACTER_GROUP(C, G)` initialized to Group `G`'s `reappearance_starting_pennies` (default `L£ 1,500.00` scaled by `price_level_multiplier`). Canonical sealed `CHARACTER_ATTRIBUTE_HISTORY` and historical `CONTRACEPTION_PILL`/`VIAGRA` checkboxes remain **100% immutable and read-only**; only Group-local encounter consumables (e.g., `CONDOM`s), Group-local income/transfers/GM grants, and child support for newly conceived reappearance children transact inside `CHARACTER_GROUP(C, G)`.
- **Group Archival (`group.archived`) Carryover Cap:** When Group `G` transitions to `ARCHIVED`, net **earned** campaign savings (excluding uncapped `GM_MINT` surplus, capped by `max_archive_carryover_pennies`, default `L£ 3,000.00`) settle cleanly into the owning character's `CHARACTER_PERSONAL` purse (or `PLAYER_HOUSEHOLD` if `REPLAY_IMMUTABLE`), preserving cross-Group economic balance.

---

### 3. Consistent Reference Pricing Catalog, Child Support & Purchasing-Power Calibration (`economy_reference_curves.sqlite`)

All baseline prices, founder starting endowments, monthly net adult incomes, child-support age brackets, multi-child scaling factors, and earning schedules live inside **`data/refdata/economy_reference_curves.sqlite`** (`ML-DSA-65` + `SHA-384`-signed, opened strictly as `?mode=ro&immutable=1` — **zero hardcoded magic numbers**).

Baseline values are calibrated to an intuitive **`1 L£ ≈ £1` European purchasing-power anchor** so **both Love Pounds and Love pennies (`lp`)** appear naturally on character sheets and every preventive item sits in realistic mathematical proportion to 18-year child support and monthly disposable income.

#### 3.1 Contraceptives, Medical Drugs, Diagnostics & Clinical Care Pricing (`item_price_catalog`)

| `item_code` | Category | Display Name | Eligible Gender | Min Care Tier | Unit / Cadence | Baseline Price (`L£`) | Minor Units (`lp`) | Economic Consistency Anchor |
| :--- | :--- | :--- | :---: | :---: | :--- | :---: | :---: | :--- |
| **`CONDOM_SINGLE`** | `BARRIER` | Standard Condom (Single) | `ALL` | `STANDARD` | `1` encounter | **`L£ 0.80`** | `80` | `0.25%` of 1 mo infant child support (`1/400th`); `~0.12%` of early-adult net mo income |
| **`CONDOM_PACK_12`** | `BARRIER` | Standard Condoms (12-Pack) | `ALL` | `STANDARD` | `12` encounters | **`L£ 8.40`** | `840` | `70 lp` / condom (`12.5%` bulk discount); `1.3%` of young-adult mo income |
| **`CONDOM_CLINICAL_12`** | `BARRIER` | Clinical-Grade Condoms (12-Pack) | `ALL` | `ADVANCED` | `12` encounters | **`L£ 11.40`** | `1,140` | `95 lp` / condom; optional higher-grade catalog tier (`BROKEN_CONDOM` remains GM-authored) |
| **`CONDOM_HISTORICAL`** | `BARRIER` | Historical Barrier Sheath (Single) | `ALL` | `HISTORICAL` | `1` encounter | **`L£ 1.20`** | `120` | Era-appropriate historical barrier available when modern drugs are unavailable |
| **`CONTRACEPTION_PILL_1M`** | `MEDICAL_DRUG` | Contraception Pill (28-Day / 1 Sim Month) | `FEMALE` | `STANDARD` | `1` sim month | **`L£ 15.00`** | `1,500` | `50 lp / sim day`; `2.3%` of young-adult mo income; `~4.7%` of full mo infant child support (`~1/27th` of 18-yr child support) |
| **`CONTRACEPTION_PILL_3M`** | `MEDICAL_DRUG` | Contraception Pill (3-Month Pack) | `FEMALE` | `STANDARD` | `3` sim months | **`L£ 42.00`** | `4,200` | `L£ 14.00 / mo` (`6.7%` multi-month savings) |
| **`VIAGRA_DOSE`** | `MEDICAL_DRUG` | Viagra Single-Encounter Dose | `MALE` | `STANDARD` | `1` encounter | **`L£ 6.50`** | `650` | Real-world PDE5 single-dose pricing; never bypasses `0 DP` (`ADR-0020`) |
| **`VIAGRA_MONTHLY`** | `MEDICAL_DRUG` | Viagra Monthly Regimen (4-Dose Pack) | `MALE` | `STANDARD` | `1` sim month | **`L£ 24.00`** | `2,400` | `L£ 6.00 / dose`; `3.7%` of young-adult mo income |
| **`EMERGENCY_CONTRACEPTION`** | `EMERGENCY_CARE` | Emergency Contraception (Single Dose) | `FEMALE` | `STANDARD` | `1` post-coital use (`<=72–120h`) | **`L£ 25.00`** | `2,500` | `~31×` single condom / `~1.67×` 1 mo pills, yet `< 8%` of 1 mo infant child support — incentivizes planned contraception |
| **`PREGNANCY_TEST_KIT`** | `DIAGNOSTIC` | Early Pregnancy Test Kit (`REALISTIC_FOG`) | `FEMALE` | `STANDARD` | `1` diagnostic check | **`L£ 8.50`** | `850` | Unlocks clinical early confirmation under `REALISTIC_FOG` (`Concept §2.9.2`) |
| **`OVULATION_KIT`** | `DIAGNOSTIC` | Basal Thermometer & Cycle Tracking Kit | `FEMALE` | `STANDARD` | `6` sim months | **`L£ 14.50`** | `1,450` | Refines `REALISTIC_FOG` fertile-window cues (`Concept §2.9.2`) |
| **`PRENATAL_CHECKUP_STD`** | `CLINICAL_CARE` | Standard Prenatal Checkup Visit | `FEMALE` | `STANDARD` | `1` visit | **`L£ 45.00`** | `4,500` | Clinical prenatal monitoring (`sim-gestation` / `attr-pregnancy-status`) |
| **`PRENATAL_CHECKUP_ADV`** | `CLINICAL_CARE` | Advanced Prenatal Screening Visit | `FEMALE` | `ADVANCED` | `1` visit | **`L£ 95.00`** | `9,500` | Care-tier prenatal trait discovery (`gender`/`blood_type` under `REALISTIC_FOG`) |
| **`RHIG_PROPHYLAXIS`** | `CLINICAL_CARE` | RhIg Alloimmunization Prophylaxis Dose | `FEMALE` | `STANDARD` | `1` pregnancy / loss | **`L£ 75.00`** | `7,500` | Prevents maternal `rh_sensitized` conversion in `Rh-` mothers carrying `Rh+` fetuses (`Concept §2.6`) |
| **`VAGINISMUS_THERAPY`** | `CLINICAL_CARE` | Clinical Pelvic-Floor & Comfort Therapy Session | `FEMALE` | `STANDARD` | `1` RP milestone | **`L£ 55.00`** | `5,500` | Supports audited `LIVE_PRIMARY` `vaginismus` therapeutic progression (`Concept §2.9.1`) |
| **`CONDITIONING_PASS_1M`** | `LIFESTYLE` | Athletic & Health Conditioning Pass | `ALL` | `STANDARD` | `1` sim month | **`L£ 35.00`** | `3,500` | Optional `LIVE_PRIMARY` RP fitness routine support (`sim-health`, zero guaranteed stat override) |

#### 3.2 Child Support Schedule (`child_support_age_brackets` & `child_support_multi_child_scales`)

Modeled after European age-stepped statutory guidelines (such as the German *Düsseldorfer Tabelle* and UK CMS brackets), every living dependent child (`lifecycle_state == ALIVE`, chronological age `0 <= age_years < 18`) establishes a recurring monthly **`CHILD_SUPPORT_OBLIGATION`** starting strictly at **live birth (`sim.character.born`)**:

| Dependent Child Age Bracket | Total Monthly Child Upkeep (`L£ / sim mo`) | Minor Units (`lp`) | Default 50% Share per Biological Parent (`L£ / sim mo`) | Annual Total (`L£ / sim yr`) |
| :--- | :---: | :---: | :---: | :---: |
| **Age `0–2` (Infancy)** | **`L£ 320.00`** | `32,000` | **`L£ 160.00`** (`16,000 lp`) | `L£ 3,840.00` |
| **Age `3–5` (Early Childhood)** | **`L£ 360.00`** | `36,000` | **`L£ 180.00`** (`18,000 lp`) | `L£ 4,320.00` |
| **Age `6–11` (School Age)** | **`L£ 420.00`** | `42,000` | **`L£ 210.00`** (`21,000 lp`) | `L£ 5,040.00` |
| **Age `12–17` (Adolescence)** | **`L£ 500.00`** | `50,000` | **`L£ 250.00`** (`25,000 lp`) | `L£ 6,000.00` |
| **Age `18+` (Adult) / `DECEASED` / `PRENATAL_LOSS`** | **`L£ 0.00`** | `0` | **`L£ 0.00`** | `L£ 0.00` *(Terminated / Never Created)* |

- **18-Year Consistency Proof:** Raising one child from birth (`0`) to adulthood (`18`) totals `3×3,840 + 3×4,320 + 6×5,040 + 6×6,000` = **`L£ 90,720.00`** combined (`L£ 45,360.00` per parent at 50/50 split) — compared to 18 continuous years of `CONTRACEPTION_PILL_1M` (`L£ 3,240.00` → **~28:1 child-to-pill cost ratio**) or `CONDOM_PACK_12` (`L£ 8.40` per 12 encounters → **~1/38th** of a single month's infant upkeep). Contraception is always economically rational while child support remains genuinely affordable for 1–2 children and strategically challenging for 4+ children.
- **Multi-Child Household Economies-of-Scale Factor (`child_support_multi_child_scales`):** Ordered oldest-to-youngest across a parent's concurrently active living minor dependents: 1st child **`1.00×`** (`10,000 bps`), 2nd child **`0.90×`** (`9,000 bps`), 3rd child **`0.85×`** (`8,500 bps`), 4th+ child **`0.80×`** (`8,000 bps`). Applied using exact integer basis-point arithmetic `(base_pennies * scale_bps + 5000) / 10000`.
- **Custodial vs. Non-Custodial Settlement Rules:**
  1. **Prenatal Loss (`sim.prenatal_loss.occurred`):** Strictly **zero** child-support obligation is ever created (no live birth occurred; preserves `REALISTIC_FOG` anti-spoiler discipline because obligations only activate on observable `sim.character.born`).
  2. **Before `OWNERSHIP_AGREEMENT` (or Shared Co-Parenting Household):** Each living biological parent pays their `split_share_bps` (`5000` = `50%` default) to `SYSTEM_TREASURY:CHILD_UPKEEP_SINK`.
  3. **After `OWNERSHIP_AGREEMENT` Assigns Custody to One Parent's Player:** The **non-custodial parent's wallet** transfers their statutory `50%` share directly to the **custodial parent's wallet** (`CHILD_SUPPORT_PAYMENT` — visible Player-to-Player child support!), while the custodial parent settles `100%` upkeep to `CHILD_UPKEEP_SINK`. If the same Player owns both biological parents (e.g., `PLAYER_STANDALONE`), the single Player pays `100%` upkeep directly with zero self-transfer.
  4. **PC + Unowned NPC Parent:** The PC parent pays their `50%` share (or `100%` if the PC claimed sole custodial ownership and the unowned NPC carries no GM budget, configurable in `GROUP.simulation_config.economy`).
  5. **Natural Death (`DECEASED`) & Humane Arrears:** Obligations terminate automatically at age `18` (`COMPLETED_AGE_18`), child death (`ENDED_CHILD_DECEASED`), or payer death (`ENDED_PAYER_DECEASED` — zero inherited debt). If a payer's balance cannot cover an installment, available balance settles first (down to `0 lp`), unpaid remainder accrues in `arrears_pennies`, and future net income automatically garnishes **`50%` (`5,000 bps`)** until arrears reach `0`. **Zero-Violence & Biological Purity Law:** Arrears NEVER cause violence, jail, or artificial biological harm to children, and basic contraceptives (`CONDOM_SINGLE`, `CONTRACEPTION_PILL_1M`) remain purchasable or GM-subsidizable even while arrears exist so Players are never trapped in an involuntary cycle.
  6. **Fractioned Character Life Segments & Non-Aging Standalone Alignment ([`ADR-0027`](ADR-0027-fractioned-character-life-segments-and-standalone-timeline-semantics.md)):** Monthly child-support settlements key idempotently by `(obligation_id, sim_year_month)` strictly for simulated months actively advanced inside a Group with a hard lifetime cap of **`<= 216` simulated months** (`settled_months_count`, 18 years) — preventing double-charging when parents replay an already-settled era in `REPLAY_IMMUTABLE` mode and preventing any retroactive 18-year lump-sum drain upon fixed-`T_sim` non-aging `PLAYER_STANDALONE` births.

#### 3.3 Founder Starting Endowments & Monthly Net Adult Income (`founder_starting_endowments`, `adult_monthly_income_curves`)

| Adult Age Band (Simulated Years) | Founder Starting Amount (`FOUNDER_GRANT`, `L£`) | Minor Units (`lp`) | Monthly Net Disposable Income (`L£ / sim mo`) | Minor Units (`lp`) |
| :--- | :---: | :---: | :---: | :---: |
| **`< 18` (Minor `GM_NPC` / `SYSTEM_SEED`)** | **`L£ 0.00`** *(optional `L£ 150.00` trust unlocked at 18)* | `0` | **`L£ 0.00`** | `0` |
| **`18–24` (Early Career Adult)** | **`L£ 1,200.00`** *(~1.85 mo net income)* | `120,000` | **`L£ 650.00`** | `65,000` |
| **`25–34` (Established Adult)** | **`L£ 1,800.00`** *(2.0 mo net income)* | `180,000` | **`L£ 900.00`** | `90,000` |
| **`35–54` (Peak Career Adult)** | **`L£ 2,400.00`** *(~2.09 mo net income)* | `240,000` | **`L£ 1,150.00`** | `115,000` |
| **`55–64` (Late Career Adult)** | **`L£ 2,100.00`** *(~2.21 mo net income)* | `210,000` | **`L£ 950.00`** | `95,000` |
| **`65+` (Retirement / Pension)** | **`L£ 1,800.00`** *(~3.27 mo pension)* | `180,000` | **`L£ 550.00`** | `55,000` |

- **Health Modulation on Monthly Income (`income_health_modifiers`):** Bounded `0.75×`–`1.25×` (`7,500–12,500 bps`) from `CHARACTER_HEALTH_PROFILE` (`HEALTHY_SPORTY` / `OPTIMAL` sleep slightly lifts earning vitality; `ILL` heart or `HIGH` stress modestly reduces earning stamina without ever dropping below `75%` baseline).
- **Per-Group Economy Configuration (`GROUP.simulation_config.economy`):**
  - `enabled` (`bool`, default **`true`**);
  - `preset`: **`STANDARD_BALANCED`** *(default, `1.00×`)*, **`HISTORICAL_MODEST`** *(`0.50×` price/income/child-support scale + `HISTORICAL` catalog)*, **`AFFLUENT_DYNASTY`** *(`1.50×` founder & income scale)*, or **`SANDBOX_FREE`** *(waives item charges and child support for pure unconstrained biological cohort experiments)*;
  - `price_level_multiplier_bps` (bounded `[5000 .. 20000]`, i.e., `0.50×`–`2.00×`, scaling **prices, child support, AND wages proportionally** so relative purchasing-power consistency holds automatically!), `founder_starting_multiplier_bps` (`[2500 .. 30000]`), `child_support_split_mode` (`EQUAL_50_50` [default] | `INCOME_PROPORTIONAL`), `max_single_gm_grant_pennies` (default `500000` = `L£ 5,000.00`), and `max_brought_in_pennies` (default `250000` = `L£ 2,500.00`).

---

### 4. Earning Money, Player-to-Player Transfers & Game Master Grants

#### 4.1 Five Ways Players Earn Love Pounds (`INCOME_EARNED` & `ESTATE_INHERITANCE`)

| Earning Channel | Trigger / Flow | Reference Payout (`L£`) | Anti-Farming & `REALISTIC_FOG` Guardrails |
| :--- | :--- | :---: | :--- |
| **1. Simulated Career / Living Income (`SIM_MONTHLY_INCOME`)** | Settled lazily on simulated month boundaries (`sim.tick.advanced` or on-demand read/purchase) for active living adults (`>= 18` yrs) in `CHARACTER_GROUP` | `L£ 550.00` – `L£ 1,150.00 / sim mo` *(× health & GM stipend multipliers)* | Scoped strictly to Group `G`'s purse and keyed idempotently per `(character_id, group_id, sim_year_month)` across non-chronological life segments (never triggered by fixed-`T_sim` non-aging `PLAYER_STANDALONE` runs per [`ADR-0027`](ADR-0027-fractioned-character-life-segments-and-standalone-timeline-semantics.md)); accelerated `sim-clock` speeds scale wages, pill renewals, and child support in exact simulated-time lockstep (zero cross-Group farming). |
| **2. Tabletop Work & `d20` Check Payouts (`RP_WORK_EARNING`)** | `sim-roleplay` emits `roleplay.check.resolved` (Career/Craft, Vitality Stewardship, Clinical Diligence checks) | `L£ 15.00` *(attempt)* – `L£ 75.00` *(success)* | Durable UTC daily cap in `economy.earning_daily_caps` (`max 6 rewarded checks / UTC day`, aligned with `ADR-0019` XP caps). |
| **3. Off-Group Daily Household Shift (`STANDALONE_ACTIVITY_EARNING`)** | Authenticated Player invokes `ClaimDailyHouseholdEarnings` in `/sheets/economy` (for off-group / `PLAYER_STANDALONE` Players) | `L£ 120.00` base + deterministic seeded `d20` bonus (`L£ 0`–`L£ 40.00`) | Strictly `1×` per rolling UTC calendar day per Player (`economy.earning_daily_caps`), ensuring Players outside any Group can always earn Love Pounds actively. |
| **4. Scientific Gamification Bounties (`GAMIFICATION_BOUNTY` — Phase 4)** | Async NATS events from `gamification-service`: unique `GENETIC_CODEX_ENTRY`, `CHARACTER_MILESTONE`, AD&D level-up, multi-Player `GROUP_CHALLENGE` | `L£ 40.00` – `L£ 500.00` *(one-time per idempotency key)* | Strictly `REALISTIC_FOG`-safe (zero payout on concealed `CONCEIVED` or `GM_SECRET` events); strictly non-P2W (currency can never buy XP or levels). |
| **5. Generational Estate Inheritance (`ESTATE_INHERITANCE` — Phase 4)** | `sim.character.deceased` settles remaining positive `CHARACTER_PERSONAL` purse (plus bounded Group archive carryover) | Remaining positive balance (`>= 0 lp`, zero inherited debt) | Settled strictly **once per character** (`UNIQUE (deceased_character_id)` idempotency key upon first witnessed `date_of_death` — never re-triggered during `ALLOW_GAP_SIMULATION` earlier-gap play or `REPLAY_IMMUTABLE` replays per [`ADR-0027`](ADR-0027-fractioned-character-life-segments-and-standalone-timeline-semantics.md)); transfers atomically to owning Player's `PLAYER_HOUSEHOLD` (or splits evenly across owned living children's purses if configured); prevents wealth deletion on natural mortality. |

#### 4.2 Anti-Founder-Farming Guardrails
To ensure **every founder character genuinely starts with their full Starting Amount (`L£ 1,200`–`L£ 2,400`)** while making throwaway-founder money farming impossible:
1. **Starter-Principal Transfer Lock (`starter_locked_pennies`):** Founder grant principal is immediately **100% spendable** on that founder's own condoms, contraception pills, Viagra, emergency contraception, clinical care, and child support, but **cannot be sent to another Player via `P2P_TRANSFER`** until the founder has logged `>= 1` simulated active year (or unlocked dynamically as earned income replaces starter principal).
2. **Rolling 7-Day UTC Founder-Grant Quota:** Enforced in `economy.earning_daily_caps` (default max **`2` full founder grants per Player per rolling `7` UTC days**; additional founders within that window still receive a basic non-transferable contraceptive/starter stipend of `L£ 150.00`), layered on top of `sim-character-generator`'s existing roster quotas and cooldowns.

#### 4.3 Player-to-Player Money Transfers (`P2P_TRANSFER` & Async `REQUEST_PAYMENT`)
- **Authorization:** Active **`PLAYER`** and **`GAME_MASTER`** accounts only (`SCIENTIST`, `SYSTEM_ADMIN`, `RESTRICTED`, `ERASURE_PENDING`, `BANNED`, and unauthenticated visitors strictly denied via `frontend-gateway` + `user-admin.AuthorizationService`).
- **Two Scopes:**
  1. **`IN_GROUP` (`CHARACTER_GROUP` → `CHARACTER_GROUP` inside the same active Group `G`):** Verified via `user-admin.GetGroupState` (`G.status != ARCHIVED`, both users active Group members). Enables partners to split condom/pill costs, fund shared child support, or conduct tabletop commerce.
  2. **`PERSONAL` (`PLAYER_HOUSEHOLD` → `PLAYER_HOUSEHOLD` off-group):** Direct gift or payment request between any two active Players outside Groups.
- **Direct Send (`SEND`) & Asynchronous Payment Request (`REQUEST_PAYMENT`):**
  - `SEND` executes immediately in a single atomic transaction (canonical UUID-ordered `SELECT ... FOR UPDATE` on both accounts, verifying `sender != recipient`, `amount_pennies > 0`, `available_transferable_pennies >= amount_pennies`, zero `chat.user_blocks` block between users, and rolling 24h UTC transfer cap).
  - `REQUEST_PAYMENT` creates a `PENDING` `economy.payment_requests` row expiring lazily after **`7 days` (`168h` UTC)** — no simultaneous online presence required, matching `CHARACTER_TRANSFER`'s async UX! Only `payer_user_id` may explicitly accept (`AcceptPaymentRequest` with CSRF) or decline (`DeclinePaymentRequest`).
- **Memo Hygiene:** Optional transfer memo (`<= 140` chars) is validated against the zero-violence/zero-nudity content filter and stored encrypted (`memo_enc BYTEA` via `ppenc1` AEAD).

#### 4.4 Game Master Money Grants, Stipends & Active-Group Reversals (`GM_GRANT`, `GM_STIPEND`, `GM_REVERSAL`)
- **Exclusive Managing-GM Authority:** Synchronously verified via `user-admin.AuthorizationService` (`G.game_master_id == actor_user_id`, `role == GAME_MASTER`, `G.status IN ('LOBBY','ACTIVE')`). Players, other GMs, `SCIENTIST`, and `SYSTEM_ADMIN` receive `codes.PermissionDenied`.
- **Capabilities:**
  1. **One-Time Role-Play Grant (`GmGrantFunds`):** Awards up to `GROUP.simulation_config.economy.max_single_gm_grant_pennies` (default `L£ 5,000.00`) from `SYSTEM_TREASURY:GM_MINT(G)` into an active character's `CHARACTER_GROUP(C, G)` purse with a mandatory audited rationale (`reason_enc` `ppenc1` AEAD) recorded in `economy.ledger_transactions` and `user_admin.audit_logs` (non-PII UUIDv7 + amount metadata).
  2. **Recurring Role-Play Stipend / Salary Override (`GmSetCharacterStipend`):** Configures an active character's campaign profession/salary multiplier (`[5,000 .. 30,000 bps]`, i.e., `0.50×`–`3.00×`) or fixed monthly bonus inside Group `G` (`economy.gm_character_stipends`).
  3. **Active-Group Compensating Transfer Reversal (`GmRevertGroupTransfer`):** Strictly while `G.status != ARCHIVED`, the managing GM may revert a mistaken/disputed in-Group `P2P_TRANSFER` by appending a balanced compensating `GM_REVERSAL` transaction (never `UPDATE`/`DELETE`ing immutable ledger rows!), with mandatory rationale and `user_admin.audit_logs` entry. Once Group `G` archives, all Group transactions are permanently irreversible.
- **Cross-Group Anti-Inflation Firewall:** All `GM_GRANT` funds remain isolated inside `CHARACTER_GROUP(C, G)` and are excluded from uncapped off-group export on `ArchiveGroup`.

---

### 5. Purchase Gating & Interaction With Existing Gameplay Services

| Action | Calling / Coordinating Service | Economy Behavior (`LIVE_PRIMARY` vs. `REPLAY_IMMUTABLE`) |
| :--- | :--- | :--- |
| **Generate Founder Character** | `sim-character-generator` → `economy-service.GrantFounderStartingBalance` | Atomically provisions `CHARACTER_PERSONAL` (or `CHARACTER_GROUP` for `PLAYER_GROUP_JOIN` / budgeted `GM_NPC`) and credits the age-calibrated `FOUNDER_GRANT` (idempotency key `founder:<character_id>`). |
| **Toggle `CONTRACEPTION_PILL` / `VIAGRA` Checkbox** | `frontend-sheets` → `character-registry.ToggleMedicalDrug` → `economy-service` | **`LIVE_PRIMARY`:** Checking the box requires active supply (`active_until_sim > T_sim`) or purchases `CONTRACEPTION_PILL_1M` (`L£ 15.00`) / `VIAGRA_MONTHLY` (`L£ 24.00`) atomically (failing with `412 INSUFFICIENT_FUNDS` if unaffordable). Monthly auto-renewal charges lazily on simulated month ticks; if funds run dry, auto-renewal lapses gracefully with an in-sheet notice (`economy.subscription.lapsed_insufficient_funds`). **`REPLAY_IMMUTABLE`:** Historical checkboxes stay permanently locked read-only and are never mutated by wallet balances. |
| **Encounter Barrier (`CONDOM` / `DUAL_METHOD` / `BROKEN_CONDOM`)** | `sim-roleplay` → `economy-service.ConsumeInventoryItem` | Decrements `quantity_remaining` by `1` from the character's `CONDOM` inventory in `CHARACTER_GROUP` (or `CHARACTER_PERSONAL` for `PLAYER_STANDALONE`); if `quantity_remaining == 0`, attempts auto-purchase of `CONDOM_SINGLE` (`L£ 0.80`) or rejects with `INSUFFICIENT_FUNDS` (`412`). Works identically for both `LIVE_PRIMARY` and `REPLAY_IMMUTABLE` Group encounters with zero `CHARACTER_ATTRIBUTE_HISTORY` mutation! |
| **Emergency Contraception & Clinical Care** | `sim-roleplay` / `sim-gestation` / `sim-health` → `economy-service.PurchaseItem` | Deducts `EMERGENCY_CONTRACEPTION` (`L£ 25.00`), `PREGNANCY_TEST_KIT` (`L£ 8.50`), `PRENATAL_CHECKUP_*`, `RHIG_PROPHYLAXIS` (`L£ 75.00`), or `VAGINISMUS_THERAPY` (`L£ 55.00`) strictly when care-tier eligible (`STANDARD`/`ADVANCED`) and `LIVE_PRIMARY` (`SANDBOX_FREE` waives charge cleanly). |
| **Live Birth (`sim.character.born`) & Custody (`character.ownership.agreed`)** | Durable NATS consumer in `economy-service` (Phase 4) | Opens `economy.child_support_obligations` strictly on `sim.character.born` (zero on `PRENATAL_LOSS`); re-routes non-custodial parent's `50%` share directly to custodial parent's wallet upon `character.ownership.agreed`. |

---

### 6. Normalized PostgreSQL 19+ Schema (`economy.*` — 12 Tables, ≥3NF, Strictly Acyclic 2-Level DAG)

Owned exclusively by **`services/economy-service`** (`character-sheet` namespace / `snet-character-sheet`, Eco Modus **Tier `2B`**) using **`economy_migrator`** (DDL Jobs) and **`economy_app`** (DML pods) with isolated Root KEK **`ECONOMY_KEK_FILE`** (`economy.encryption_keys` per [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)). Zero cross-schema foreign keys; full DDL in [`docs/domain/data-models.md` §5.9](../domain/data-models.md#59-bounded-context-10--in-game-economy--love-pound-ledger-economy):

| Table (Topological Level) | Key Columns & Constraints | Immutability / Encryption / Locking |
| :--- | :--- | :--- |
| **`economy.item_catalog`** *(L0)* | `item_code TEXT PK`, `category`, `display_name`, `eligible_gender`, `min_care_tier`, `base_price_pennies BIGINT CHECK (>= 0)`, `unit_quantity INT CHECK (> 0)`, `billing_cadence`, `is_active` | Seeded idempotently from `economy_reference_curves.sqlite` (`economy-service bootstrap`); 3NF single source of truth. |
| **`economy.wallet_accounts`** *(L0)* | `id UUID PK DEFAULT uuidv7()`, `account_scope CHECK ('CHARACTER_GROUP','CHARACTER_PERSONAL','PLAYER_HOUSEHOLD','SYSTEM_TREASURY')`, `owner_user_id UUID`, `character_id UUID`, `group_id UUID`, `treasury_bucket TEXT`, `balance_pennies BIGINT NOT NULL DEFAULT 0`, `starter_locked_pennies BIGINT NOT NULL DEFAULT 0`, `last_income_settled_sim TIMESTAMPTZ`, `version BIGINT NOT NULL DEFAULT 1` | Strict 4-way scope exclusivity `CHECK` + partial `UNIQUE` indexes; `CHECK (account_scope = 'SYSTEM_TREASURY' OR balance_pennies >= 0)`; canonical UUID-ordered `SELECT ... FOR UPDATE` prevents deadlocks. |
| **`economy.ledger_transactions`** *(L0)* | `id UUID PK DEFAULT uuidv7()`, `idempotency_key TEXT NOT NULL UNIQUE`, `transaction_type`, `group_id UUID`, `initiated_by_user_id UUID`, `actor_role`, `reference_entity_id UUID`, `sim_time TIMESTAMPTZ`, `memo_enc BYTEA` *(Tier 2 `ppenc1`)*, `dataset_version TEXT`, `service_version TEXT`, `occurred_at TIMESTAMPTZ` | **`REVOKE UPDATE, DELETE`** from `economy_app`; range-partitioned by `occurred_at` in Phase 5. |
| **`economy.earning_daily_caps`** *(L0)* | `user_id UUID`, `utc_day DATE`, `cap_bucket TEXT` (`PRIMARY KEY`), `action_count INT CHECK (>= 0)`, `amount_pennies BIGINT CHECK (>= 0)` | Durable anti-farming & transfer-velocity cap store surviving Eco Modus `0 <-> N` restarts. |
| **`economy.ledger_postings`** *(L1)* | `id UUID PK DEFAULT uuidv7()`, `transaction_id UUID FK -> ledger_transactions`, `account_id UUID FK -> wallet_accounts`, `signed_amount_pennies BIGINT CHECK (<> 0)`, `balance_after_pennies BIGINT NOT NULL`, `occurred_at TIMESTAMPTZ` | **`REVOKE UPDATE, DELETE`** + `CONSTRAINT TRIGGER` (`DEFERRABLE INITIALLY DEFERRED`) enforcing exact zero-sum **`SUM(signed_amount_pennies) = 0`** per `transaction_id`. |
| **`economy.character_consumable_inventory`** *(L1)* | `wallet_account_id UUID FK -> wallet_accounts`, `item_code TEXT FK -> item_catalog` (`PRIMARY KEY`), `quantity_remaining INT CHECK (>= 0)`, `active_until_sim TIMESTAMPTZ`, `auto_renew BOOLEAN`, `updated_at TIMESTAMPTZ` | Scoped cleanly to `CHARACTER_GROUP` or `CHARACTER_PERSONAL` wallet (zero cross-Group bleed). |
| **`economy.payment_requests`** *(L1)* | `id UUID PK DEFAULT uuidv7()`, `scope CHECK ('IN_GROUP','PERSONAL')`, `group_id UUID`, `requester_user_id`, `payer_user_id`, `requester_account_id FK`, `payer_account_id FK`, `amount_pennies BIGINT CHECK (> 0)`, `memo_enc BYTEA` *(Tier 2 `ppenc1`)*, `status`, `expires_at TIMESTAMPTZ` *(lazy `+7d` UTC)*, `settlement_transaction_id UUID FK -> ledger_transactions` | `CHECK (requester_user_id <> payer_user_id)`; lazy `expires_at > now()` check requires zero background cron pods. |
| **`economy.child_support_obligations`** *(L1)* | `id UUID PK DEFAULT uuidv7()`, `child_character_id UUID`, `payer_character_id UUID`, `payer_account_id FK -> wallet_accounts`, `payee_account_id FK -> wallet_accounts`, `group_id UUID`, `split_share_bps SMALLINT CHECK (BETWEEN 1 AND 10000)`, `monthly_amount_pennies BIGINT CHECK (>= 0)`, `arrears_pennies BIGINT NOT NULL DEFAULT 0 CHECK (>= 0)`, `last_settled_sim TIMESTAMPTZ`, `starts_at_sim`, `ends_at_sim`, `status` | Partial unique indexes per `(child_character_id, payer_character_id, group_id)` / personal scope; lazy monthly settlement + bounded `50%` arrears garnishment. |
| **`economy.gm_character_stipends`** *(L1)* | `id UUID PK DEFAULT uuidv7()`, `group_id UUID`, `character_id UUID`, `account_id FK -> wallet_accounts`, `set_by_gm_id UUID`, `income_multiplier_bps SMALLINT CHECK (BETWEEN 5000 AND 30000)`, `monthly_bonus_pennies BIGINT CHECK (>= 0)`, `reason_enc BYTEA` *(Tier 2 `ppenc1`)*, `effective_from_sim`, `is_active` | `UNIQUE (account_id) WHERE is_active = true`; strictly Group-scoped. |
| **Standard Infrastructure Tables** *(L0)* | `economy.schema_migrations`, `economy.encryption_keys` (`ECONOMY_KEK_FILE`), `economy.outbox_events` (`payload_enc` -> `ECONOMY_EVENTS`) | Matches all other PrincessPink schemas ([`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)). |

---

### 7. Contracts (`libs/proto`), Authenticated UI/UX, GDPR (`ADR-0025`) & Eco Modus (`ADR-0018`)

- **Protobuf & NATS Contracts (`libs/proto/princesspink/economy/v1`, Phase 3):**
  - `EconomyService` (mTLS TLS 1.3): `GetWalletSummary`, `ListItemCatalog`, `PurchaseItem`, `ConsumeInventoryItem`, `GrantFounderStartingBalance`, `ClaimDailyHouseholdEarnings`, `SendPlayerTransfer`, `CreatePaymentRequest`, `RespondPaymentRequest`, `GmGrantFunds`, `GmSetCharacterStipend`, `GmRevertGroupTransfer`, `ListChildSupportObligations`, `ListLedgerTransactions`, and `CollectUserDataExport`.
  - Dedicated encrypted NATS JetStream stream **`ECONOMY_EVENTS`** (`economy.>`): `economy.wallet.credited`, `economy.item.purchased`, `economy.subscription.lapsed_insufficient_funds`, `economy.transfer.completed`, `economy.transfer.reverted`, `economy.gm_grant.issued`, `economy.child_support.settled`, `economy.child_support.arrears_updated` — strictly isolated from biological `SIMULATION_LIFECYCLE` so `stats-ingestor` never ingests currency transactions.
- **Authenticated Pure-Go UI/UX (Strictly Behind Login Wall — Zero 7th Public Page):**
  - **`frontend-sheets` (`/sheets/:character_uuid`, `/sheets/:id/shop`, `/sheets/economy`, `/sheets/economy/transfers`):** Parchment **Purse & Living Ledger (`L£`)** panel on owned Character Sheets (showing `L£` balance, monthly income vs. child support, condom/pill inventory, and Love Pound price labels on gender-filtered drug checkboxes), **Apothecary & Clinical Shop** (era/care-tier & gender filtered), **Daily Household Work** action, **Child Support Statement**, and **Player-to-Player Transfer & Payment Request Center** (`Cache-Control: private, no-store`, strict CSP, zero `unsafe-inline` scripts).
  - **`frontend-gm` (`/gm/groups/:id/economy`):** Managing-GM **Campaign Economy Console** to select economy preset/multipliers, grant one-time Love Pound awards (`GM_GRANT`), configure character profession stipends (`GM_STIPEND`), inspect Group ledgers & child-support arrears, and execute audited active-Group compensating reversals (`GM_REVERSAL`).
- **EU GDPR Coordination (`ADR-0025`):**
  - Phase 3 extends `user_admin.gdpr_recipient_acknowledgments.recipient_service` additively to include `'economy-service'` and registers `economy-service.CollectUserDataExport` in `user-admin`'s `UserDataExportCollector` fan-out (exporting the user's own wallets, ledger entries, and obligations while redacting counterparty PII per Art. 15(4)).
  - On `user.gdpr.erasure.completed`, `economy-service`'s durable JetStream consumer scrubs `memo_enc` / `reason_enc` (`[erased]`), cancels `PENDING` `payment_requests`, sets `owner_user_id = NULL` on detached wallets (preserving balanced double-entry `ledger_postings` so other Players' counterparty statements stay intact!), and calls `user-admin.GdprService.RecordRecipientErasureAck`.
- **Eco Modus (`ADR-0018`):** `economy-service` runs in existing **Tier `2B`** (waking with `gameplay-sheets` and staying awake alongside `character-registry` while `running_group_clocks_count > 0`); `attr-wallet-balance` runs in **Tier `2A`**. Zero new Always-On Tier 0 pods and zero new subnets.

```mermaid
sequenceDiagram
    participant Player as Logged-In Player / GM Browser
    participant FE as frontend-sheets / frontend-gm (Login Wall)
    participant UA as user-admin (RBAC & Group State)
    participant Eco as economy-service (snet-character-sheet · Tier 2B)
    participant PG as PostgreSQL 19+ (economy.*)
    participant CR as character-registry / sim-roleplay
    participant Bus as NATS JetStream (ECONOMY_EVENTS)

    Note over Player,Bus: 1. Purchasing Contraception Pill / Condoms (or Triggering Encounter)
    Player->>FE: POST /sheets/:id/shop/purchase (item=CONTRACEPTION_PILL_1M, CSRF)
    FE->>Eco: gRPC PurchaseItem(actor, character_id, group_id, item_code, idempotency_key)
    Eco->>UA: gRPC AuthorizeAction(actor, ECONOMY_PURCHASE, group_id) [deny SCIENTIST & SYSTEM_ADMIN]
    UA-->>Eco: Authorized (PLAYER/GAME_MASTER ACTIVE)
    Eco->>PG: Atomic TX: lazy income/child-support settle + SELECT FOR UPDATE wallet & PHARMACY_SHOP_SINK
    Eco->>PG: Verify balance >= 1,500 lp -> INSERT ledger_transactions + balanced ledger_postings (SUM=0) + UPSERT inventory + outbox
    Eco->>Bus: Publish economy.item.purchased
    Eco-->>FE: Updated balance (L£) & active pill coverage until T_sim + 1 month

    Note over Player,Bus: 2. Live Birth -> Automatic Child Support Obligation (Phase 4)
    CR->>Bus: Publish sim.character.born (child_id, mother_id, father_id, group_id, T_birth)
    Bus-->>Eco: Durable consumer: lookup child_support_age_brackets (economy_reference_curves.sqlite)
    Eco->>PG: Atomic TX: INSERT economy.child_support_obligations (50/50 split, age 0-2 = L£ 320.00/mo, ends at age 18)
```

---

## Options Considered

| Option | Description | Evaluation |
| :--- | :--- | :--- |
| **1. Dedicated `services/economy-service` + Isolated 9th PG 19+ Schema `economy.*` (`snet-character-sheet`, Eco Tier `2B`) + Signed `economy_reference_curves.sqlite` + Multi-Scope Double-Entry Wallets** | Separate double-entry financial bounded context (`BC-10`) inside the existing `character-sheet` namespace/subnet, with Group-isolated `CHARACTER_GROUP`, `CHARACTER_PERSONAL`, `PLAYER_HOUSEHOLD`, and `SYSTEM_TREASURY` accounts, exact integer Love pennies, and Phase 2-slot -> Phase 3-core -> Phase 4-child-support rollout. | **Selected.** Zero rework to signed-off Phase 2 Waves `2A`–`2B`; keeps `character_registry.*` 100% biologically pure and `gamification-service` strictly passive; prevents cross-Group GM inflation and founder-grant farming; requires zero new AKS subnets; guarantees double-entry mathematical integrity and clean `ADR-0024`/`ADR-0025` encryption & GDPR handling. |
| **2. Embed Currency Columns & Ledgers Directly Inside `character_registry.*`** | Add `balance_pennies` directly onto `character_registry.characters` and ledger tables inside `character_registry.*`. | **Rejected.** Violates DDD Bounded Context purity (same reason `ADR-0019` excluded XP from `character_registry.*`), forces churn on already-signed-off Phase 2 Wave 2B migrations (`P2-06`–`P2-08`), conflicts with `REPLAY_IMMUTABLE` multi-Group reappearances, and couples financial locking (`SELECT ... FOR UPDATE`) directly onto hot biological profile rows. |
| **3. Fold Economy Into `gamification-service` (`gamification.*`)** | Store Love Pound wallets and execute shop purchases inside Phase 4 `gamification-service`. | **Rejected.** Violates `gamification-service`'s strict architectural law (`docs/domain/data-models.md` §2.2: passive async consumer with zero synchronous write/gate authority over gameplay actions), delays founder grants and contraceptive pricing until Phase 4 (after Phase 3 `sim-character-generator` & `sim-roleplay` are already built), and mixes cosmetic XP progression with double-entry financial accounting. |
| **4. Single Global Flat Player Wallet (No Character/Group Isolation)** | Give each Player one single global Love Pound balance shared across all Groups and characters. | **Rejected.** Fails the founder starting-amount requirement cleanly, allows a single generous GM in Group `G1` to mint millions of Love Pounds and ruin Group `G2`'s balanced economy, and obscures character-level child support and generational estate inheritance. |
| **5. Floating-Point Currency (`DOUBLE PRECISION` / `float64`) With Hardcoded Go Price Constants** | Store Love Pounds as decimal floats and hardcode item prices in Go packages. | **Rejected.** Causes classic IEEE-754 penny-rounding drift (`0.1 + 0.2 != 0.3`) breaking zero-sum ledger checks and violates PrincessPink's zero-hardcoded-constants / `ML-DSA-65`-signed SQLite reference provenance law. |

---

## Rationale & Alignment with PrincessPink Requirements

1. **Coherent Tabletop Family-Planning Economics:** Grounding condoms (`L£ 0.80` / `L£ 8.40` 12-pack), monthly contraception pills (`L£ 15.00`), Viagra (`L£ 24.00/mo`), emergency contraception (`L£ 25.00`), diagnostic/clinical services (`L£ 8.50`–`L£ 95.00`), age-stepped child support (`L£ 320`–`L£ 500/mo`), adult net income (`L£ 650`–`L£ 1,150/mo`), and founder starting balances (`L£ 1,200`–`L£ 2,400`) on one signed reference dataset makes every financial choice in PrincessPink immediately intuitive, proportional, and dramatically rewarding in pen-and-paper RPG storytelling.
2. **Zero Scientific or Biological Distortion (`BIOLOGY_SCIENTIST_GUIDE.md`):** Biological kernels (`sim-dna`, `sim-gamete-surface`, `sim-conception`, `sim-prenatal-loss`, `sim-mortality`) never read Love Pound balances; `stats.*` remains strictly de-identified biology (`SCIENTIST` never sees `economy.*`), recording only a coarse `economy_mode` (`STANDARD` | `SANDBOX_FREE`) confounder covariate on `stats.reproduction_events` so biologists can stratify behavioral contraception-uptake effects cleanly.
3. **Zero Rework & Exact Roadmap Phasing (`docs/ROADMAP.md`):**
   - **Phase 2 (Open Waves `2C`–`2E`):** Implement **`services/attr-wallet-balance` (`P2-72`)** in Wave `2C` (stateless Tier `2A`, exact integer `1 LP = 100 lp` formatting, consumer-side `EconomyReader` port + graceful Phase 2 `L£ 0.00` fallback), wire all 54 `attr-*` services into `P2-63` (`sheet-aggregator`) and `P2-66` (`#14` Character Sheet template's live **Purse & Living Ledger (`L£`)** panel), reserve optional price metadata in `P2-40` (`attr-medical-drugs`), and reserve login-wall routes (`/sheets/economy*`, `/gm/groups/:id/economy*`) in `P2-67` (`frontend-sheets`), `P2-68` (`frontend-gm`), and `P2-70` (`frontend-gateway`) — **zero changes to signed-off `P2-01`–`P2-09`**.
   - **Phase 3 (Core Economy Launch):** Ship `libs/proto/.../economy/v1`, signed `economy_reference_curves.sqlite`, `services/economy-service` (`economy.*` 12-table encrypted PG 19+ schema, `ECONOMY_EVENTS` stream, GDPR handlers), live `economy/v1` wiring into Phase 2 `services/attr-wallet-balance` (`P2-72`) and `attr-medical-drugs` (`P2-40`), founder starting grants (`sim-character-generator`), contraceptive/drug/condom/diagnostic purchasing (`sim-roleplay` & `character-registry`), monthly income (`sim-clock`), `d20` & daily household earning, P2P transfers & payment requests, GM grants/stipends/reversals, and live `/sheets/economy*` & `/gm/groups/:id/economy*` UIs.
   - **Phase 4 (Full Lifecycle Maturity):** Activate live-birth `CHILD_SUPPORT_OBLIGATION` settlement (`sim.character.born` -> custodial P2P flow -> automatic stop at age 18/`DECEASED`, zero on `PRENATAL_LOSS`), prenatal/RhIg/`vaginismus`/conditioning care billing (`sim-gestation`/`sim-health`), generational estate inheritance (`sim.character.deceased`), Fog-safe `gamification-service` Love Pound bounties, `stats.*` `economy_mode` confounder tag, and Player (`#37`) / GM (`#40`) Handbook economy chapters.
   - **Extraordinary Phase 4.5 & Phase 5 (Cloud Hardening):** Provision `ECONOMY_KEK_FILE` + `economy_migrator`/`economy_app` in **Azure Key Vault Premium** (FIPS 140-3 Level 3 HSM-backed CMKs & CSI secrets), deploy `economy-service` (Tier `2B`) & `attr-wallet-balance` (Tier `2A`) in `snet-character-sheet`, apply PG 19+ declarative range partitioning + `REPACK (CONCURRENTLY)` on `economy.ledger_{transactions,postings}`, and add `economy.*` checks to `sysadmin-service` & Stage 8 `setup-verify`.

---

## Consequences

### Positive
- Delivers a rich, consistent, non-violent, non-P2W tabletop RPG economy with exact `1 Love Pound = 100 Love pennies` double-entry accounting.
- Makes contraceptive planning (pills, condoms, emergency contraception, clinical kits) vs. 18-year child support an authentic, proportional strategic dimension of multi-generational play.
- Gives every founder character a meaningful starting amount while preventing throwaway-founder farming and cross-Group GM currency inflation.
- Enables flexible earning (career income, `d20` checks, daily off-group household work, gamification bounties, estate inheritance), asynchronous Player-to-Player money transfers & payment requests, and audited Game Master grants/stipends.
- Preserves all existing architectural invariants: 14-subnet AKS topology, 6-page public allow-list, `REPLAY_IMMUTABLE` seals, `REALISTIC_FOG`, 3-field lineage redaction, `ADR-0024` encryption, `ADR-0025` GDPR rights, and `ADR-0018` Eco Modus scale-to-zero.

### Trade-offs & Operational Notes
- **9th PostgreSQL 19+ Schema & KEK:** Introduces one additional isolated schema (`economy.*`, `ECONOMY_KEK_FILE`, `economy_migrator`/`economy_app`) and one additional NATS JetStream stream (`ECONOMY_EVENTS`), adding minor Stage 2–3 setup/migration scope starting in Phase 3 while reusing the existing `snet-character-sheet` subnet and Eco Tier `2B` node pool.
- **Synchronous Purchase Check Latency:** Toggling `CONTRACEPTION_PILL`/`VIAGRA` in `LIVE_PRIMARY` mode or consuming a `CONDOM` in `sim-roleplay` adds a single bounded intra-subnet/private-subnet PQ mTLS gRPC call (`< 5 ms` p95) to `economy-service` with strict `idempotency_key` deduplication (bypassed cleanly in `SANDBOX_FREE` Groups).
- **Ledger Growth Management:** Append-only `economy.ledger_transactions` and `economy.ledger_postings` grow linearly with simulated months and transactions; both use `uuidv7()` keys + `occurred_at` indexes from Day 1 and migrate cleanly to PostgreSQL 19 declarative range partitioning + `REPACK (CONCURRENTLY)` in Phase 5.
- **Balancing Iterations:** Because all prices, wages, founder endowments, and child-support curves live in `ML-DSA-65`-signed `economy_reference_curves.sqlite` (never hardcoded in Go), community playtest balance updates ship safely via versioned dataset bumps verified by deterministic `make test-sim` economy tests without breaking historical ledger records (`dataset_version` stamped on every transaction).
