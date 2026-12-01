# PrincessPink

[![License: BSD-3-Clause](https://img.shields.io/badge/License-BSD_3--Clause-blue.svg)](LICENSE)
[![Go Version](https://img.shields.io/badge/Go-1.27.4+-00ADD8?logo=go&logoColor=white)](go.work)
[![Status](https://img.shields.io/badge/Status-Concept%20%26%20Architecture-informational)](docs/Concept.md)
[![Contributor Covenant](https://img.shields.io/badge/Contributor%20Covenant-2.0-4baaaa.svg)](CODE_OF_CONDUCT.md)

**PrincessPink** is an open-source, scientific, population-level simulation of human reproduction and generational lineage presented through a pen-and-paper role-playing game (RPG) interface. Inspired by classic tabletop character sheets (such as AD&D), it gamifies human biology, genetics, and family trees while visualizing each character with a deterministically generated comic-style face portrait.

---

## Table of Contents

- [Content & Safety Policy](#content--safety-policy)
- [Key Features](#key-features)
- [Architecture at a Glance](#architecture-at-a-glance)
- [Repository Structure](#repository-structure)
- [Getting Started](#getting-started)
- [Project Status & Roadmap](#project-status--roadmap)
- [Documentation](#documentation)
- [Contributing](#contributing)
- [Code of Conduct](#code-of-conduct)
- [Security](#security)
- [License](#license)

---

## Content & Safety Policy

PrincessPink enforces a strict, non-negotiable **zero-violence, zero-nudity** policy:

- **No violence or gore:** Unlike combat-oriented RPGs, there are no weapons, battles, injury graphics, or violent mechanics. Characters live and pass away strictly through natural biological lifecycles.
- **No nudity or explicit content:** Human reproduction is modeled purely through abstract scientific data, biological state transitions, and tabletop-style attributes and events—never through explicit text, imagery, or adult themes.
- **Safe-by-design visuals:** Visual representation is strictly limited to stylized **comic-art face portraits** (head and shoulders) derived deterministically from a character's phenotypic traits and age stage, with no free-form image uploads.

---

## Key Features

- **Pen-and-Paper Character Sheets, Physical & Medical Body Composition:** Tabletop-inspired sheets displaying identity, lineage, immutable Mendelian **Blood Type** (`A+`, `A-`, `B+`, `B-`, `AB+`, `AB-`, `O+`, `O-`), a comic-style face portrait, visible appearance traits (`eye_color`, `hair_color`, `skin_color`) anchored in DNA that evolve naturally after birth and across life stages, and physical measurements (`height_cm`, `weight_kg`) together with derived medical body-composition metrics (**BMI**, Body Fat Index/Percentage, Lean Body Mass, Skeletal Muscle Mass, Total Body Water, Bone Mass, Visceral Fat Rating, Basal Metabolic Rate, Body Surface Area, and Ideal Weight Range).
- **Lifecycle & Role-Play Health Indicators:** Dynamic clinical health and fitness indicators simulated across every character's lifecycle (`sim-health`) and influenced by role-play (Player lifestyle/training routines and bounded Game Master adjustments)—including **Heart Health** (`ILL`, `HEALTHY_NOT_SPORTY`, `HEALTHY_NORMAL`, `HEALTHY_SPORTY`), **Waking Heart Rate** (`waking_heart_rate_bpm`, resting morning heart rate shortly after waking up across infancy, adulthood, pregnancy, and old age), **Muscles / Muscular Conditioning** (`WEAK`, `NORMAL`, `SPORTY`, `BODY_BUILDER`), **Blood Pressure**, **Respiratory / Aerobic Health (`VO2 max`)**, **Metabolic Health**, **Immune Health**, **Sleep & Recovery Quality**, and **Stress & Allostatic Load**—directly influencing body composition, intercourse & fertility values, reproduction attributes, fertility/menstruation, spermatogenesis/erection quality, gestation resilience, and natural mortality.
- **Intercourse & Fertility Values:** Abstract, clinical, zero-nudity reproductive parameters (`CHARACTER_INTERCOURSE_PROFILE`) tracked across every character's lifecycle and reflected on gender-filtered character sheets (`attr-*`) and throughout the simulation—including **Fertility (`fertility_score`, `0–100`)** shaped by age, gender, health, and body composition (strictly `0` for females before first ovulation and upon climacterium with young women more fertile than older women; strictly `0` for pre-pubertal boys, rising from teenage onset to a peak around age 21 and declining slowly thereafter), male **Quality of Erection (`erection_quality`)**, **Quality of Ejaculation (`ejaculation_quality`)**, and **Refractory Period (`refractory_period_minutes`)**, female **Vaginismus (`vaginismus`, boolean)** influencing role-play and penetrative attempt completion, **Lubrication Quality (`lubrication_quality`)**, and **Climacterium State (`climacterium_state`)**, plus universal **Libido (`libido_score`)** and **Intercourse Stamina (`intercourse_stamina`)**.
- **6 AD&D-Style Reproduction Attributes:** Every character sheet features six numeric tabletop stats (e.g., `3–18` scale with derived modifiers) that directly influence reproduction attempts: **Fertility (`FER`)**, **Constitution (`CON`)**, **Vitality (`VIT`)**, **Hormonal Balance (`HOR`)**, **Receptivity (`REC`)**, and **Compatibility (`COM`)**.
- **Permanent Character Lifecycle & Immutable Life History (`CHARACTER_ATTRIBUTE_HISTORY`):** Every character receives a globally unique, immutable `UUID` at conception—or at parentless character generation—and is tracked across its entire existence (`CONCEIVED` → `GESTATING` → `ALIVE` → `DECEASED`, including natural prenatal loss `CONCEIVED`/`GESTATING` → `DECEASED` when enabled, or direct `ALIVE` → `DECEASED` for parentless founders) with `creation_source`, `gender`, immutable `blood_type`, `date_of_birth`, `date_of_death`, and parental lineage (null for generation-`0` founders). **All dynamic attribute changes across a character's life are stored in append-only history** so the character may **reappear in any new Group running during their living lifetime (`[date_of_birth, date_of_death)`)**. Once a character's life has been simulated (`life_simulation_status == COMPLETED`), manual Player/GM edits, non-pregnancy attributes, male attributes, and `date_of_death` can never change again—the **only** things an already-simulated character (`REPLAY_IMMUTABLE`) may do are participate in new simulations and have **additional children**, with **female characters strictly restricted to periods allowed biologically by their finished life simulation** (alive with projected birth `< date_of_death`, post-ovulation and pre-climacterium, resolved `fertility_score > 0`, non-overlapping with any recorded pregnancy or recovery period including forward lookahead, consistent with canonical cycle/contraception state, and with an unfertilized oocyte available in her retained Egg-Reserve DB). **When an already-simulated female becomes pregnant during reuse in a Group, immutability is lifted strictly for pregnancy-driven maternal character values** (gestational weight and body composition, waking heart rate, blood pressure, pregnancy health/recovery indicators, menstrual cycle suppression, `fertility_score = 0` and pregnancy intercourse/hormonal values across `[started_at_sim, recovery_end_sim]`, plus persistent `rh_sensitized` conversion if triggered) so the pregnancy is written consistently into her simulated life while all non-pregnancy attributes and manual edits stay immutable.
- **Parentless Character Generation (`sim-character-generator`) & NPC Ownership Takeover (`NPC_OWNERSHIP_CLAIM`):** Generates biologically complete, genetically valid generation-`0` characters without parents in the system (`mother_uuid = null`, `father_uuid = null`)—with synthesized immutable diploid DNA (`sim-dna`), `gender`, Mendelian ABO + RhD `blood_type`, age-consistent health/body-composition/intercourse baselines, age-adjusted female Egg-Reserve SQLite databases & menstrual/climacterium state, and conditional natural mortality (`date_of_death > T_sim`)—across four audited pathways: **system bootstrap seeding** (`SYSTEM_SEED`), **Game Master role-play NPC generation** (`GM_NPC`), and **Player character generation** either to **start a new family** (`PLAYER_NEW_FAMILY`) or to **join a Group when they do not own an eligible character alive in the time period shown by the Group's simulation clock** (`PLAYER_GROUP_JOIN`). Alternatively, when a Player has no owned character alive during a Group's simulated period, they may **take permanent ownership of an eligible unowned NPC within the system** (`NPC_OWNERSHIP_CLAIM`).
- **Prenatal Loss & Pregnancy Outcomes (`sim-prenatal-loss`):** Models natural, non-graphic prenatal pregnancy loss before birth (`PRE_IMPLANTATION_LOSS`, `EARLY_MISCARRIAGE`, `LATE_MISCARRIAGE`, `STILLBIRTH`) in a dedicated, independently versioned microservice using available PrincessPink data—diploid genetic/chromosomal viability, egg & sperm quality (including short-interval ejaculation decay), maternal & paternal age and perimenopausal reserve, maternal-fetal RhD sensitization (`rh_sensitized`) & non-`O` vascular predisposition, maternal health & body-composition indicators, reproduction attributes (`CON`, `HOR`, `REC`, `VIT`, `FER`), prior obstetric history, breakthrough contraception, and post-term timing—strictly upholding the zero-violence, zero-nudity policy. Enabled by default and configurable per Group in `GROUP.simulation_config` (`prenatal_loss.enabled`, `prenatal_care_tier` / RhIg prophylaxis, bounded `risk_multiplier`, and `track_pre_implantation_loss`), with automatic pending `OWNERSHIP_AGREEMENT` closure (`CLOSED_PRENATAL_LOSS`) and stage-proportional maternal health and cycle recovery.
- **Gender-Specific Biological & Gamete Simulation:**
  - *Female characters:* At birth (or upon parentless female character generation with age-adjusted atresia), `sim-egg-reserve` generates the character's supply of oocytes into a dedicated **per-female Egg-Reserve SQLite database** linked to her `character_uuid` (retained/archived rather than permanently deleted on menopause or death so already-simulated females can still supply unfertilized oocytes during valid reappearance windows). After menarche (`sim-menarche`), `sim-egg-selection` selects the ovulated egg cell each cycle alongside full `menstruation_dates` tracking.
  - *Male characters:* Models spermatogenesis and builds a dedicated **per-ejaculation SQLite database** (`sim-ejaculation`) of simulated sperm cells, each with its own haploid DNA, motility, morphology, viability, and surface ligand profile.
- **Role-Play Medical Drugs (Gender-Filtered Checkboxes) & Barrier Protection:** Players can toggle gender-eligible medical drugs directly on their character sheet by clicking the checkbox in front of each available drug—**Viagra** (male) increases erection quality and the chance of one or more ejaculations within a day (with progressive ejaculation quality decrease for consecutive ejaculations within a short period of time), while the **Contraception Pill** (female) influences the menstruation period and substantially reduces the chance of conceiving a baby—and may declare non-pharmacological encounter barrier protection (e.g., `CONDOM`).
- **Game Master-Initiated Role-Play Elements (`sim-roleplay`):** Strictly zero-nudity, biologically grounded tabletop role-play triggers initiated exclusively by a Group's Game Master (`ROLEPLAY_EVENT`, audited with deterministic seeded PRNGs and versioned read-only SQLite curves)—including **Accidental / Premature Ejaculation**, **Broken Condom**, **Forgotten Contraception Pill**, and **Timed Fertile-Window Encounter** (immediately starting the 2-character `1 MALE + 1 FEMALE` reproduction simulation pipeline at `T_sim`, even while `sim-clock` is paused for a scene; `FORGOTTEN_CONTRACEPTION_PILL` restricted to `LIVE_PRIMARY` females with an active pill regimen), **Female Orgasm** (**strictly GM-only**—Players are denied via RBAC—requiring the GM to choose **`CLITORAL`** vs. **`VAGINAL`**, where **`VAGINAL`** improves pregnancy probability via cervicouterine sperm-transport and receptive synergy while **`CLITORAL`** remains conception-neutral with bounded `LIVE_PRIMARY` stress/sleep/lubrication/`vaginismus` relief), plus scientifically grounded extensions (`EMERGENCY_CONTRACEPTION` ovulation delay ineffective post-implantation, `OVULATION_SHIFT`, `HYPEROVULATION_EVENT` dizygotic twins, `POST_COITAL_REST_MODIFIER`, `ACUTE_LIFE_EVENT`, `CLINICAL_SUPPORT_EVENT`, and `ENVIRONMENTAL_SEASON_EVENT`)—never overriding hard biological laws (`fertility_score == 0`, ovulation, `sim-gamete-surface`, or `REPLAY_IMMUTABLE` biological windows).
- **Simulation Initiation, Off-Group Player Simulations & Strict 2-Character Pair Rules (`SIMULATION_RUN`, [`docs/Concept.md` §2.10](docs/Concept.md#210-simulation-initiation-group-timeline-isolation--two-character-pair-rules)):** Every reproduction simulation strictly enforces four rules: (1) **within a Group, simulations may only be started by the managing Game Master** (never by a Player); (2) **Players may only start a standalone simulation (`PLAYER_STANDALONE`) when they own BOTH the male and female characters, BOTH characters are not part of any Group at that moment, and the simulation's date and time occurs strictly outside all Group membership timelines (`[entry_sim_date, exit_sim_date]`) of both characters** (using platform-default scientific parameters and zero GM role-play triggers); (3) **simulations are only possible between characters that are simultaneously alive and biologically fertile during the same time period (`T_sim`)**; and (4) **simulations always require strictly one `MALE` and one `FEMALE` character and are strictly restricted to 2 characters—never more than 2 characters**.
- **Tabletop Game Mechanics & Scientific Gamification (`gamification-service`):** Pen-and-paper RPG depth built strictly without biological contradiction or pay-to-win stat inflation—including deterministic AD&D `d20` attribute checks (`FER`, `CON`, `VIT`, `HOR`, `REC`, `COM`), **Progressive Clinical Discovery (`REALISTIC_FOG` vs. `CLINICAL_TRANSPARENT`)** mirroring real biological observation, non-explicit **`PARTNER_BOND`** relationship synchrony, multi-generational **Lineage Chronicles**, a collectible **Genetic Discovery Codex** (recording Mendelian blood types, phenotype maturation, slower-sperm surface-fit wins, twins, and reappearance branches), cosmetic **Character Milestones**, optional non-violent **Group Campaign Challenges**, and post-campaign **Dynasty Almanacs**.
- **Gamete-Level DNA & Surface-Compatibility Fertilization:** Both egg cells and sperm cells carry individual haploid DNA derived via simulated meiosis (crossover, recombination, independent assortment, and rare mutations). During fertilization, `sim-sperm-race` and `sim-gamete-surface` evaluate both arrival order and molecular receptor–ligand fit—the fastest sperm cell does not automatically win if its surface does not fit. Upon fusion, `sim-dna` combines maternal and paternal haploid DNA into the child's immutable 23-pair diploid genome (`XX` or `XY`) and Mendelian ABO + RhD `blood_type` (which further informs maternal-fetal Rh/ABO compatibility in `sim-gestation` / `sim-birth-date`, cardiovascular and immune baselines in `sim-health`, and natural mortality curves in `sim-mortality`).
- **Real-Time RPG Chat:** Built-in WebSocket chat (`frontend-chat` + `chat-service` + `chat-world-registry`) supporting World of Warcraft-style **Global / World Chat** with player-selectable World Chat Servers (by language, region, category, and population), private **Group Chat** (Game Master and Group members), and **1-to-1 Direct Messages** between Players, with moderation and zero-violence/zero-nudity content filtering (see [ADR-0002](docs/architecture/ADR-0002-world-chat-microservices-and-server-selection.md)).
- **Players, Game Masters, Groups, Reappearance Activation & Child/NPC Ownership:** Role-based access control where **Players** may own multiple characters in their personal roster, decide exclusively whether any of their owned characters becomes active again in a new Group, and play **only one character per group**—strictly selected from owned characters **alive during the time period the Group simulates** (`date_of_birth IS NOT NULL`, `date_of_birth <= T_sim`, `date_of_death IS NULL OR T_sim < date_of_death`, non-child-in-origin-group—including already-simulated owned characters reappearing in `REPLAY_IMMUTABLE` mode). If a Player has **no owned character alive during that Group's simulated time period**, the Player must either **generate a new parentless founder character** (`PLAYER_GROUP_JOIN`) or **take ownership of an eligible unowned NPC within the system** (`NPC_OWNERSHIP_CLAIM`). Children conceived or born during a simulation start as **NPCs** until parental ownership is agreed (and even once owned, remain NPCs in their origin group, playable only in a **future group**). **Game Masters** oversee simulation groups, generate bounded parentless **role-play NPCs** (`GM_NPC`) or **activate existing unowned characters (`owner_user_id = null`, alive at `T_sim`) as NPCs** in their managed group(s) (never Player-owned characters), initialize each group's simulation with a mandatory start date (`dd/MM/YYYY`, starting at `0:00 h`), adjust the per-group simulation tick speed (default: **1 simulated year = 24 hours real time**), stop and resume the simulation tick whenever role-play needs it, inspect group characters and NPCs, adjust character `weight_kg` and health indicators strictly for `LIVE_PRIMARY` characters within configured bounds (never for already-simulated `REPLAY_IMMUTABLE` characters; with audit logging), and moderate Group Chat.
- **Built-In Static Website Service, Strict 6-Page Public Surface, Sign-Up & Role Governance (`frontend-gateway` + `frontend-website` + `website-service` + `user-admin`, [ADR-0010](docs/architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md), [ADR-0013](docs/architecture/ADR-0013-static-website-service-and-public-results-presentation.md)):** Self-contained pure-Go web edge enforcing a **strict 6-page public allow-list**—only **Landing Page** (`/`), **Imprint** (`/imprint`), **Privacy Policy** (`/privacy`), **Sign In** (`/auth/sign-in`), **SignUp** (`/auth/sign-up`, where new users may register strictly as **`PLAYER` or `SCIENTIST`**—never `GAME_MASTER` or `SYSTEM_ADMIN`), and **Password Reset** (`/auth/password-reset`) are accessible without logging in, while **every other webpage produced by any microservice sits behind a login wall and requires explicit role permissions**. A `PLAYER` obtains the `GAME_MASTER` role exclusively by asking an existing `GAME_MASTER` to promote them (after the setup-provisioned `SYSTEM_ADMIN` nominates the initial `GAME_MASTER` at system start when zero active GMs exist). The **System Admin (`SYSTEM_ADMIN`)** is provisioned strictly during initial system setup, **may not hold any other role** (`PLAYER`, `GAME_MASTER`, or `SCIENTIST`), and with mandatory MFA edits, previews, versions, publishes, and rolls back the protected legal/entry pages (`/`, `/imprint`, `/privacy`) plus authenticated custom static pages (`/pages/:slug`) with allow-list HTML sanitization and immutable revision history (`website.*`), removes the `GAME_MASTER` role from a Player, and bans abusive users from the system (with immediate session/WebSocket revocation). Authenticated, role-gated portal views (`/portal/*`) natively render World Chat Server directories, high-level scientific population summaries, opted-in community Dynasty Almanacs & Lineage Chronicles, and Genetic Discovery Codex summaries directly in Go templates—completely eliminating any need for third-party website generators or CMS platforms like **Ghost**, **WordPress**, or **Drupal**.
- **Scientific Access (`SCIENTIST` Role), Dedicated Biology Statistics Microservices & Authenticated Research Observatory (`frontend-science` + `stats-*`, [ADR-0015](docs/architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)):** A dedicated 4th platform role built specifically for **biology scientists**—selectable directly during SignUp (`/auth/sign-up`) alongside `PLAYER`—that grants strictly **read-only, non-PII access to statistical data only**, forbidding role-play, Group membership, character ownership/sheets, Chat, static website editing, `GAME_MASTER` promotion, and starting any simulation (neither inside Groups nor standalone). Seven independently versioned pure-Go microservices (`stats-ingestor`, `stats-aggregator`, `stats-demographics`, `stats-genetics`, `stats-reproduction`, `stats-obstetrics`, `stats-physiology`) running in their own private AKS namespace/subnet (`statistics` / `snet-statistics`) over de-identified CQRS read models (`stats.*`) compute publication-grade biological statistics—including Kaplan-Meier survival & abridged life tables, ABO/RhD Hardy-Weinberg $\chi^2$/$p$-values & Wright's $F_{IS}$, gamete surface-fit selection & oocyte atresia curves, age- and sex-stratified fertility/fecundability Wilson 95% CIs, stage-specific prenatal loss & RhD prophylaxis epidemiology, LMS anthropometric/waking-HR curves, and physiological correlation matrices—with mandatory **k-anonymity small-cell suppression (`k >= 10`)**, presented through the dedicated pure-Go **Scientific Research Observatory UI/UX** (`frontend-science`, `/science/*`, pure-Go inline SVG charts, progressive HTMX filters, and audited aggregate-only CSV/JSON exports) strictly behind the login wall.
- **Private Technical System Administration (`frontend-sysadmin` & `sysadmin-service`, [ADR-0016](docs/architecture/ADR-0016-technical-system-administration.md)):** A strictly private Operations Console deployed in its own isolated private subnet (`sysadmin` / `snet-sysadmin`, invisible on public Azure Front Door with `404` and reachable solely via Private Internal Load Balancer over VPN/ExpressRoute/Bastion after `SYSTEM_ADMIN` login + mandatory cloud MFA) that lets System Administrators perform frequent technical administration of PrincessPink **without logging into the Azure Portal**—offering a dedicated pure-Go + Gin + HTMX command-center UI/UX uniting `/admin/system/*`, `/admin/website/*`, and `/admin/users/*`, a closed catalog of predefined risk-tiered operational actions (AKS workloads/restarts/logs, Eco Modus controls, PostgreSQL 18+ backups & non-destructive PITR clones, SQLite/Blob compliance, NATS JetStream lag, TLS/JWT rotation, Stage 8 `setup-verify`, World Chat draining, and maintenance mode) with fresh MFA step-up on high-impact mutations, its own dedicated RG-scoped Azure credentials (`id-princesspink-sysadmin-<env>`), and pure-Go Azure SDK execution supplemented by zero-shell sandboxed ephemeral Azure CLI (`az`) Jobs where needed.
- **Modular Microservices with Independent Versioning:** Each character sheet attribute (`attr-*`) and biological subsystem (`sim-*`) is designed as an independently versioned Go microservice (`VERSION` file, scoped Git tags, and versioned event traceability) for scientific clarity and reproducibility.

---

## Architecture at a Glance

| Layer | Technology / Approach |
| :--- | :--- |
| **Language & Workspace** | Go 1.27+ as sole programming language (`go.work` multi-module workspace, `toolchain go1.27.4`, independent semantic versioning per service; [ADR-0011](docs/architecture/ADR-0011-go-as-sole-programming-language.md)) |
| **Frontend Microservices** | Go + **Gin** HTTP framework (`frontend-gateway`, `frontend-website`, `frontend-science`, `frontend-sheets`, `frontend-gm`, `frontend-chat`, `portrait-renderer`, plus strictly private `frontend-sysadmin` in `snet-sysadmin`) with server-rendered HTML/HTMX, pure-Go SVG charts/portraits, and authenticated WebSockets (`wss://`) |
| **Static Website & 6-Page Public Surface** | Built-in pure-Go `frontend-gateway` + `frontend-website` + `website-service` (`website.*` in PostgreSQL 18+, [ADR-0013](docs/architecture/ADR-0013-static-website-service-and-public-results-presentation.md)) exposing **strictly 6 public webpages** (Landing Page, Imprint, Privacy Policy, Sign In, SignUp, Password Reset), locking every other microservice webpage (including `/science/*`) behind a default-deny login wall + RBAC roles, enabling MFA-verified `SYSTEM_ADMIN` editing/versioning, and natively rendering authenticated role-gated service results with zero third-party CMS (no Ghost, WordPress, or Drupal) |
| **Internal Communication** | **gRPC / Protocol Buffers** (`libs/proto`, [ADR-0005](docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md)) over mandatory **mTLS (TLS 1.3)** for synchronous RPC & parallel attribute fan-out; encrypted **NATS JetStream** (TLS 1.3 / mTLS) or Azure Service Bus (Private Endpoint) for simulation ticks, lifecycle events, and chat pub/sub — **all cloud communication happens encrypted** ([ADR-0012](docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)) |
| **User Administration & Security** | `user-admin` backed by **PostgreSQL 18+** with `Argon2id` password hashing, MFA (TOTP / WebAuthn, mandatory for `SYSTEM_ADMIN`), 4-role RBAC (`PLAYER` / `GAME_MASTER` / `SYSTEM_ADMIN` / `SCIENTIST` — `PLAYER`/`SCIENTIST`-only public SignUp, peer `GAME_MASTER` promotion, setup-only exclusive `SYSTEM_ADMIN` with zero other roles, initial-GM nomination, GM-role revocation & immediate-revocation user banning), TLS 1.3 / mTLS, and immutable audit logging ([ADR-0010](docs/architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md), [ADR-0015](docs/architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)) |
| **Character Sheet & Attributes** | `character-registry`, `sheet-aggregator` (concurrent `errgroup` fan-out with graceful degradation, `discovery_mode` filtering, and tick-based caching), `gamification-service` (Lineage Chronicle, Genetic Discovery Codex, Milestones, Challenges & Dynasty Almanac), and dedicated `attr-*` microservices (including `attr-milestones` and `attr-partner-bond`) |
| **Simulation & Genetics Engine** | Event-driven Go microservices (`sim-clock`, `sim-character-generator`, `sim-roleplay`, `sim-egg-reserve`, `sim-egg-selection`, `sim-menarche`, `sim-menstruation`, `sim-ejaculation`, `sim-sperm-race`, `sim-gamete-surface`, `sim-conception`, `sim-dna`, `sim-prenatal-loss`, `sim-birth-date`, `sim-gestation`, `sim-health`, `sim-mortality`, `sim-lifecycle`) using **SQLite** for scientific reference data, per-female egg-reserve databases, and per-ejaculation sperm-cell artifacts |
| **Scientific Research & Statistics** | Dedicated read-only, non-PII pure-Go microservices (`stats-ingestor`, `stats-aggregator`, `stats-demographics`, `stats-genetics`, `stats-reproduction`, `stats-obstetrics`, `stats-physiology` in `statistics`/`snet-statistics`, `stats.*` CQRS schema in PostgreSQL 18+, k-anonymity `k >= 10`) paired with the authenticated **`SCIENTIST`-only** Research Observatory UI (`frontend-science`, `/science/*` behind the login wall; [ADR-0015](docs/architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)) |
| **Real-Time Chat** | `frontend-chat` + `chat-service` + `chat-world-registry` with player-selectable World Chat Servers (`chat.world.<world_server_id>`), PostgreSQL 18+ persistence (`chat.*` schema), NATS JetStream fan-out, rate limiting, and content-policy moderation ([ADR-0002](docs/architecture/ADR-0002-world-chat-microservices-and-server-selection.md)) |
| **Observability & Quality** | **OpenTelemetry** tracing ([ADR-0004](docs/architecture/ADR-0004-shared-opentelemetry-observability.md)), `log/slog` structured JSON logging ([ADR-0003](docs/architecture/ADR-0003-shared-logging-library.md)), Prometheus metrics, deterministic fixed-seed simulation tests, compulsory Go & Open-Source source code documentation ([ADR-0014](docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)), `golangci-lint` (`.golangci.yml`), JetBrains Qodana (`qodana.yaml`), `govulncheck`, and Trivy container scanning (`Makefile` [ADR-0008](docs/architecture/ADR-0008-multi-module-makefile-build-automation.md) & GitHub Actions [ADR-0009](docs/architecture/ADR-0009-github-actions-ci-cd.md)) |
| **Deployment Target** | Hardened non-root `distroless/static` containers on private **Microsoft Azure Kubernetes Service (AKS)** with all backend services (and PostgreSQL 18+) in **private / non-public subnets** isolated **1:1 by Kubernetes namespace** (14 subnets including isolated `snet-sysadmin`), per-subnet NSGs + `NetworkPolicy`, end-to-end encrypted cloud traffic (TLS 1.3 / mTLS), Private Endpoints for ACR/Key Vault/Blob Storage ([ADR-0012](docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)), **Private Technical System Administration** (`frontend-sysadmin` + `sysadmin-service`, [ADR-0016](docs/architecture/ADR-0016-technical-system-administration.md)), and **Eco Modus** role-aware on-demand scale-to-zero (`eco-orchestrator` + AKS-managed KEDA `ExternalPushScaler`, [ADR-0018](docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)) |

For full entity-relationship models, architecture diagrams, SQLite deployment patterns, and service catalogs, see the [Technical Concept](docs/Concept.md).

---

## Repository Structure

```text
princesspink/
├── .github/
│   └── workflows/          # CI/CD pipelines (lint, test, security scan, container build & deploy)
├── docs/
│   ├── Concept.md          # Comprehensive technical concept & architecture specification
│   ├── ROADMAP.md          # High-level project roadmap, Phase 0 exit gates & issue triage
│   ├── SETUP.md            # End-to-end 9-stage Setup & Bootstrap guide (local Linux & Azure AKS)
│   ├── api/                # OpenAPI & Protobuf API specifications
│   ├── architecture/       # Architecture Decision Records (ADRs) & infrastructure specs
│   └── runbooks/           # Operational & incident response runbooks
├── libs/                   # Shared Go libraries (gRPC/Protobuf contracts, auth middleware, telemetry, helpers)
├── services/               # Independently deployable and versioned Go microservices
├── .golangci.yml           # Root golangci-lint v2 config (compulsory docs per ADR-0014, safety & Go standards)
├── AGENTS.md               # Authoritative coding, documentation & architecture guidelines for AI agents and devs
├── CODE_OF_CONDUCT.md      # Contributor Covenant Code of Conduct (v2.0)
├── CONTRIBUTING.md         # Contribution workflow, local setup, testing & code review standards
├── LICENSE                 # BSD 3-Clause License
├── Makefile                # Multi-module build, test, lint, doc, Protobuf, versioning, and container targets
├── README.md               # Project overview and developer entry point
├── SECURITY.md             # Vulnerability reporting & security policy
├── go.work                 # Go multi-module workspace definition
└── qodana.yaml             # JetBrains Qodana Go static analysis & doc inspection configuration
```

---

## Getting Started

### Prerequisites

- [Go](https://go.dev/) 1.27+ (`toolchain go1.27.4` in `go.work`)
- [Git](https://git-scm.com/)
- GNU `make`
- *(Optional / for upcoming service builds and local stacks)* [Docker](https://www.docker.com/) (with Compose), [PostgreSQL](https://www.postgresql.org/) 18+ (see [ADR-0001](docs/architecture/ADR-0001-minimum-postgresql-version.md)), `kubectl`, and [Trivy](https://trivy.dev/)

### Clone the Repository

```bash
git clone https://github.com/ladrost/princesspink.git
cd princesspink
```

### Developer Workflow (`Makefile`)

The repository provides a multi-module `Makefile` (see [ADR-0008](docs/architecture/ADR-0008-multi-module-makefile-build-automation.md)) supporting workspace-wide commands as well as single-service scoping via `SERVICE=<service-name>`:

```bash
# List all available targets and examples
make help

# Install Go developer tooling (golangci-lint, govulncheck, buf)
make tools

# Run the full CI quality gate (fmt-check, vet, lint, test-race, vuln)
make check

# Build, test, or version a single microservice (once services are added under services/)
make build SERVICE=sim-gamete-surface
make test-race SERVICE=user-admin
make test-sim
make versions
```

> **Note:** PrincessPink is currently in the **concept and architectural foundation** stage—no microservice implementations have been committed under `libs/` or `services/` yet. Start by reading [`docs/Concept.md`](docs/Concept.md) to explore the domain model, service boundaries, and implementation plan, and see [`docs/SETUP.md`](docs/SETUP.md) for the full Phase 0 workstation setup and Phase 1–5 local Linux & Azure AKS bootstrap workflow.

---

## Project Status & Roadmap

PrincessPink is currently in **Phase 0 / Architectural Foundation**. See [`docs/ROADMAP.md`](docs/ROADMAP.md) for the high-level project roadmap, mandatory **Phase 0 → Phase 1 transition criteria**, and GitHub issue triage (aligned with [docs/Concept.md](docs/Concept.md#9-phased-implementation-roadmap)):

1. **Phase 1 — Platform Foundation:** Shared `libs/` libraries (logging [ADR-0003](docs/architecture/ADR-0003-shared-logging-library.md), OpenTelemetry [ADR-0004](docs/architecture/ADR-0004-shared-opentelemetry-observability.md), gRPC contracts [ADR-0005](docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md), config [ADR-0006](docs/architecture/ADR-0006-shared-configuration-library.md), UUID utilities [ADR-0007](docs/architecture/ADR-0007-shared-uuid-utilities.md)), `Makefile` ([ADR-0008](docs/architecture/ADR-0008-multi-module-makefile-build-automation.md)), GitHub Actions CI ([ADR-0009](docs/architecture/ADR-0009-github-actions-ci-cd.md)), and `user-admin` with PostgreSQL, Argon2id auth, 4-role RBAC (`PLAYER` / `GAME_MASTER` / `SYSTEM_ADMIN` / `SCIENTIST` — `PLAYER`/`SCIENTIST`-only SignUp, peer GM promotion, setup-only exclusive `SYSTEM_ADMIN`, initial-GM nomination, GM revocation & user banning), and Group management ([ADR-0010](docs/architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md), [ADR-0015](docs/architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)).
2. **Phase 2 — Character Sheet, Chat, Static Website & Frontend MVP:** `frontend-gateway` (strict 6-page public allow-list—Landing Page, Imprint, Privacy Policy, Sign In, SignUp [`PLAYER` | `SCIENTIST`], Password Reset—and default-deny login wall, real-time revocation, and role enforcement for every other microservice route), `frontend-website`, `website-service` (built-in pure-Go static website service editable by `SYSTEM_ADMIN` for Landing Page, Imprint, Privacy Policy, `/admin/users/*` user-governance UI, plus authenticated role-gated custom static pages and service-result portal views without Ghost/WordPress/Drupal per [ADR-0013](docs/architecture/ADR-0013-static-website-service-and-public-results-presentation.md)), `frontend-sheets`, `frontend-gm` (incl. peer GM promotion UI), `frontend-chat`, `chat-service`, `chat-world-registry` (player-selectable World Chat Servers, Group Chat, and 1-to-1 Direct Messages), `character-registry`, `sheet-aggregator`, initial `attr-*` microservices, and `portrait-renderer`.
3. **Phase 3 — Core Reproduction Simulation Pipeline & GM Role-Play Events:** `sim-clock`, `sim-character-generator`, `sim-roleplay` (strict 2-character `1 MALE + 1 FEMALE` simulation initiation enforcing GM-only Group starts, mutual-owner off-group `PLAYER_STANDALONE` starts outside all Group timelines, and simultaneous alive-and-fertile checks; plus GM-only role-play elements including `ACCIDENTAL_PREMATURE_EJACULATION`, `BROKEN_CONDOM`, `FORGOTTEN_CONTRACEPTION_PILL`, `TIMED_FERTILE_WINDOW_ENCOUNTER`, GM-only `FEMALE_ORGASM` [`CLITORAL` | `VAGINAL`], extended biological RP events, AD&D checks, and `discovery_mode`), `sim-egg-reserve`, `sim-egg-selection`, `sim-menarche`, `sim-menstruation`, `sim-ejaculation`, `sim-sperm-race`, `sim-gamete-surface`, `sim-conception`, and `sim-dna` with SQLite stores, event bus integration, and fixed-seed cohort tests.
4. **Phase 4 — Full Lifecycle, Gamification, Biology Statistics & Population Features:** `sim-prenatal-loss`, `sim-birth-date`, `sim-gestation`, `sim-health`, `sim-mortality`, `sim-lifecycle`, `gamification-service` (Lineage Chronicle, Genetic Discovery Codex, Milestones, Group Challenges & Dynasty Almanacs), dedicated biology-scientist statistics microservices (`stats-ingestor`, `stats-aggregator`, `stats-demographics`, `stats-genetics`, `stats-reproduction`, `stats-obstetrics`, `stats-physiology`) paired with the authenticated `SCIENTIST`-only Research Observatory UI (`frontend-science`, `/science/*`, [ADR-0015](docs/architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)), `attr-milestones`, `attr-partner-bond`, multi-generational family trees, and Game Master population analytics.
5. **Phase 5 — Production Hardening on Azure AKS:** Full Infrastructure-as-Code and Helm/Kustomize manifests, private / non-public per-namespace VNet subnets and NSGs (14 subnets including isolated `snet-sysadmin`), Azure PostgreSQL 18+, Key Vault / ACR / Blob Private Endpoints, `NetworkPolicy`, mandatory end-to-end TLS 1.3 / mTLS for all cloud communication ([ADR-0012](docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)), **Private Technical System Administration** (`frontend-sysadmin` + `sysadmin-service` + ephemeral `sysadmin-azcli-runner` Jobs using dedicated RG-scoped Azure credentials per [ADR-0016](docs/architecture/ADR-0016-technical-system-administration.md)), **Eco Modus on-demand scale-to-zero** (`eco-orchestrator` + KEDA `ExternalPushScaler` + `minCount = 0` per-namespace node pools per [ADR-0018](docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)), automated setup ([ADR-0017](docs/architecture/ADR-0017-system-setup-and-bootstrap-process.md)), HPA, observability dashboards, security audit, and operational runbooks.

---

## Documentation

- **[Technical Concept (`docs/Concept.md`)](docs/Concept.md)** — Full domain model, ER & sequence diagrams, character lifecycle, gamete DNA & SQLite architecture, microservice catalog, chat design, Azure AKS topology, and glossary.
- **[Project Roadmap (`docs/ROADMAP.md`)](docs/ROADMAP.md)** — High-level project roadmap (Phases 0–5), Phase 0 → Phase 1 transition criteria, phase exit gates, and GitHub issue triage.
- **[System Setup & Bootstrap Guide (`docs/SETUP.md`)](docs/SETUP.md)** — End-to-end 9-stage (Stages 0–8) idempotent setup blueprint for local Linux dev/test (`make dev-up`, `make setup-local`, `make setup-verify`) and Azure AKS cloud deployments ([ADR-0017](docs/architecture/ADR-0017-system-setup-and-bootstrap-process.md)).
- **[API Specifications (`docs/api/`)](docs/api/)** — OpenAPI and Protobuf contract documentation (planned).
- **[Architecture Docs (`docs/architecture/`)](docs/architecture/)** — Architecture Decision Records (ADRs) and infrastructure specifications:
  - [ADR-0001: Minimum PostgreSQL Version (PostgreSQL 18+)](docs/architecture/ADR-0001-minimum-postgresql-version.md)
  - [ADR-0002: World Chat in a Microservice Environment & Player World Chat Server Selection](docs/architecture/ADR-0002-world-chat-microservices-and-server-selection.md)
  - [ADR-0003: Shared Structured Logging Library (`libs/logging`)](docs/architecture/ADR-0003-shared-logging-library.md)
  - [ADR-0004: Shared OpenTelemetry & Observability Library (`libs/telemetry`)](docs/architecture/ADR-0004-shared-opentelemetry-observability.md)
  - [ADR-0005: Shared gRPC & Protocol Buffers Contracts (`libs/proto`)](docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md)
  - [ADR-0006: Shared Configuration Library (`libs/config`)](docs/architecture/ADR-0006-shared-configuration-library.md)
  - [ADR-0007: Shared UUID Utilities Library (`libs/uuid`)](docs/architecture/ADR-0007-shared-uuid-utilities.md)
  - [ADR-0008: Multi-Module Developer Workflow & Build Automation (`Makefile`)](docs/architecture/ADR-0008-multi-module-makefile-build-automation.md)
  - [ADR-0009: GitHub Actions CI/CD Architecture (`.github/workflows/`)](docs/architecture/ADR-0009-github-actions-ci-cd.md)
  - [ADR-0010: User Administration Service (`user-admin`) — PostgreSQL 18+, Argon2id Auth, 4-Role RBAC & Group Management](docs/architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md)
  - [ADR-0011: Go as the Sole Programming Language (Go 1.27+)](docs/architecture/ADR-0011-go-as-sole-programming-language.md)
  - [ADR-0012: Private Subnet Isolation per Namespace & End-to-End Encrypted Cloud Communication](docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)
  - [ADR-0013: Built-In Static Website Service (`frontend-website` & `website-service`), Strict 6-Page Public Surface, System Admin Editorial Portal & Authenticated Service Results Presentation](docs/architecture/ADR-0013-static-website-service-and-public-results-presentation.md)
  - [ADR-0014: Compulsory Go & Open-Source Source Code Documentation Standards](docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md)
  - [ADR-0015: Scientific Access (`SCIENTIST` Role), Dedicated Biology Statistics Microservices (`stats-*`) & Authenticated Research Observatory UI (`frontend-science`)](docs/architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)
  - [ADR-0016: Private Technical System Administration (`frontend-sysadmin` & `sysadmin-service`) — Predefined Operations, Dedicated Azure Credentials, Sandboxed Azure CLI & Operations UI/UX](docs/architecture/ADR-0016-technical-system-administration.md)
  - [ADR-0017: System Setup & Idempotent First-Run Bootstrap Process](docs/architecture/ADR-0017-system-setup-and-bootstrap-process.md)
  - [ADR-0018: Eco Modus — On-Demand Microservice Activation & Scale-to-Zero](docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md)
- **[Operational Runbooks (`docs/runbooks/`)](docs/runbooks/)** — Deployment, backup, and incident response runbooks (planned).

---

## Contributing

Contributions, architectural feedback, and scientific modeling discussions are welcome!

1. Read the [Technical Concept](docs/Concept.md), the [Content & Safety Policy](#content--safety-policy), and our [Code of Conduct](CODE_OF_CONDUCT.md).
2. Open an issue to discuss bugs, scientific modeling proposals, or architectural changes before submitting large pull requests.
3. Fork the repository, create a feature branch, and ensure `make check` passes for any Go changes.
4. Submit a pull request with a clear description, rationale, and relevant unit or deterministic simulation tests.

All contributions must strictly respect the project's **zero-violence, zero-nudity** principles. Please see [CONTRIBUTING.md](CONTRIBUTING.md) for the full contributor guide, local setup, testing commands, and code review standards.

---

## Code of Conduct

This project adheres to the Contributor Covenant Code of Conduct (version 2.0). By participating, you are expected to uphold this code. Please see [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) for details.

---

## Security

PrincessPink is designed with security in mind (`Argon2id`, MFA, RBAC, private / non-public per-namespace subnets, end-to-end TLS 1.3 / mTLS for all external and cloud-internal communication, `govulncheck`, and Trivy image scanning—see [docs/Concept.md](docs/Concept.md#42-user-administration--security-service), [ADR-0010](docs/architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md), and [ADR-0012](docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)).

If you discover a security vulnerability, please **do not** open a public issue. Instead, report it privately to the project maintainers via GitHub Security Advisories as detailed in [SECURITY.md](SECURITY.md).

---

## License

This project is licensed under the **BSD 3-Clause License** — see the [LICENSE](LICENSE) file for details.