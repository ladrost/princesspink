# ADR-0018: Eco Modus — On-Demand Microservice Activation & Scale-to-Zero

- **Status:** Accepted
- **Date:** 2026-12-01
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/Concept.md`](../Concept.md), [`docs/ROADMAP.md`](../ROADMAP.md), [`docs/SETUP.md`](../SETUP.md), [`README.md`](../../README.md), [`AGENTS.md`](../../AGENTS.md), [`SECURITY.md`](../../SECURITY.md), [`CONTRIBUTING.md`](../../CONTRIBUTING.md), [`ADR-0001`](ADR-0001-minimum-postgresql-version.md), [`ADR-0002`](ADR-0002-world-chat-microservices-and-server-selection.md), [`ADR-0003`](ADR-0003-shared-logging-library.md), [`ADR-0004`](ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0006`](ADR-0006-shared-configuration-library.md), [`ADR-0008`](ADR-0008-multi-module-makefile-build-automation.md), [`ADR-0010`](ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0011`](ADR-0011-go-as-sole-programming-language.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0015`](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0016`](ADR-0016-technical-system-administration.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0019`](ADR-0019-player-experience-and-add-class-level-system.md), [`ADR-0020`](ADR-0020-character-desire-points-and-biological-recovery.md), [`ADR-0021`](ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md), [`ADR-0022`](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md)

---

## Context

PrincessPink decomposes its scientific reproduction simulation, tabletop RPG interface, real-time chat, static website, and biology research observatory into **35+ independently versioned Go microservices** across ten Kubernetes workload namespaces on **Microsoft Azure Kubernetes Service (AKS)**. Per [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), every Kubernetes namespace maps **1:1 to a dedicated private / non-public Azure VNet subnet** (`snet-frontend`, `snet-website`, `snet-user-admin`, `snet-chat`, `snet-character-sheet`, `snet-simulation`, `snet-statistics`, `snet-messaging`, `snet-observability`, `snet-aks-system`, plus `snet-ingress`, `snet-postgresql`, and `snet-private-endpoints`) enforced by dedicated per-namespace AKS node pools, node taints, Azure NSGs, and default-deny `NetworkPolicy`.

Keeping every microservice—and every dedicated per-namespace node pool—running continuously (`replicas >= 1`, 24/7) creates substantial idle cloud compute, memory, database-connection, and energy waste during periods when entire domains have zero active demand:

1. **Idle Scientific Research Tier (`statistics`):** When **zero `SCIENTIST` users are logged in**, running `frontend-science`, `stats-ingestor`, `stats-aggregator`, `stats-demographics`, `stats-genetics`, `stats-reproduction`, `stats-obstetrics`, and `stats-physiology` (plus their dedicated `snet-statistics` node pool) yields zero end-user value—yet the moment a `SCIENTIST` signs in, those services must wake rapidly and present complete, up-to-date biological statistics with zero missed events.
2. **Idle Simulation & Burst Gamete Tier (`simulation`):** When zero Groups have a `RUNNING` simulation clock (`sim-clock` stopped/paused/archived) and zero `PLAYER_STANDALONE` simulations are executing, all 18 `sim-*` microservices (and `snet-simulation`) are completely idle. Even while a campaign clock is `RUNNING` at the default speed (**1 simulated year = 24 real hours**), burst gamete/fertilization services (`sim-ejaculation`, `sim-sperm-race`, `sim-gamete-surface`, `sim-conception`, `sim-dna`, `sim-egg-reserve`, `sim-birth-date`, `sim-mortality`) only perform work during discrete encounters, conceptions, or births.
3. **Idle Gameplay & Chat Tiers (`character-sheet` & `chat`):** When zero `PLAYER` or `GAME_MASTER` sessions are active (e.g., overnight or off-peak hours), `frontend-sheets`, `frontend-gm`, `frontend-chat`, `portrait-renderer`, `sheet-aggregator`, 15+ `attr-*` calculators, `chat-service`, and `chat-world-registry` do not need to run continuously.
4. **Hard Non-Negotiable Platform Constraints:** Any cost-saving **Eco Modus** design must simultaneously preserve:
   - **Zero Cold-Start on the 6 Public Webpages ([ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)):** Landing Page (`/`), Imprint (`/imprint`), Privacy Policy (`/privacy`), Sign In (`/auth/sign-in`), SignUp (`/auth/sign-up`), and Password Reset (`/auth/password-reset`) must remain instantly responsive with zero unauthenticated wake-up amplification (preventing Cloud Denial-of-Wallet attacks).
   - **Strict 1:1 Namespace-to-Private-Subnet Isolation & End-to-End TLS 1.3 / mTLS ([ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)):** Eco Modus must never collapse namespaces onto a shared subnet or open plaintext control paths.
   - **Go as the Sole Programming Language ([ADR-0011](ADR-0011-go-as-sole-programming-language.md)):** All custom orchestration and service readiness/drain code must be pure Go (`CGO_ENABLED=0`, `distroless/static`) without introducing Python/Node.js/JVM autoscaling sidecars.
   - **Zero Data Loss, Zero Stalled Campaigns & Clean SQLite Integrity (`Concept §4.4, §5.2`, [ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)):** Active `RUNNING` `sim-clock` campaigns must never stall just because browsers closed; durable NATS JetStream events must never be dropped while `stats-ingestor` or `gamification-service` sleep; and per-female Egg-Reserve / per-ejaculation SQLite databases must flush WAL cleanly before scale-down.

We therefore establish **PrincessPink Eco Modus**—an event-driven, role-aware, demand-activated scale-to-zero architecture governing pods, per-namespace AKS node pools, gateway wake-up UX, event durability, and `SYSTEM_ADMIN` cost governance.

---

## Decision

PrincessPink implements **Eco Modus (`ADR-0018`)** by partitioning the platform into an **Always-On Core (`Tier 0`)** and **five demand-activated microservice tiers (`Tiers 1–4B`)** that scale cleanly down to **`0` replicas** (and optionally **`0` VM nodes** on their dedicated per-namespace AKS node pools) when idle, and wake rapidly upon authenticated role sign-in, authorized route demand, active campaign clocks, or NATS JetStream backlog—orchestrated by a lightweight pure-Go **`eco-orchestrator`** paired with **AKS-managed KEDA** (`ExternalPushScaler` + NATS JetStream scalers) and the **AKS Cluster Autoscaler**.

### 1. Core Architectural Principles

1. **Always-On Minimal Core, Scale-to-Zero Everywhere Else:** Only the minimal public edge, authentication/session authority, static website, durable event bus, central database, observability, and autoscaling control plane stay continuously running. Every scientific, gameplay, chat, and simulation microservice runs strictly when active demand exists.
2. **Role-Presence & Demand-Driven Activation (Never Unauthenticated):** Scaling decisions are driven strictly by verified internal signals: active authenticated role sessions (`user-admin`), authorized route/WebSocket demand (`frontend-gateway`), active running Group clocks (`sim-clock`), and durable NATS JetStream consumer lag (`snet-messaging`). Unauthenticated traffic **never** wakes any sleeping tier.
3. **Predictive Sign-In Wake-Up + Seamless Readiness UX:** Waking begins the instant authentication succeeds (and optionally via a post-password pre-MFA hint for `SCIENTIST`), hiding cold-start latency behind normal MFA entry and redirects. If a tier is still warming when the user arrives, `frontend-gateway` presents a clean, branded HTMX wake-up readiness screen—never raw `502`/`503` gateway errors.
4. **Zero Event Loss & Campaign Continuity:** NATS JetStream (`snet-messaging`) remains Always-On with persistent durable pull consumers (`DeliverAll` / `AckExplicit`), buffering domain events while consumers sleep and enforcing a high-water-mark wake guard for `stats-ingestor`. Active `RUNNING` `sim-clock` campaigns keep required tick workers awake regardless of browser presence unless a GM explicitly stops the clock (or opts into idle auto-pause).
5. **100% Pure-Go & Zero-Trust Subnet Compliance ([ADR-0011](ADR-0011-go-as-sole-programming-language.md), [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)):** Both `eco-orchestrator` (`CGO_ENABLED=0`, `distroless/static`) and the AKS-managed **KEDA** add-on are written in Go, communicate exclusively over **mTLS (TLS 1.3)**, preserve strict 1:1 namespace-to-private-subnet placement, and uphold least privilege (`eco-orchestrator` holds zero PostgreSQL credentials and zero Kubernetes write RBAC).

---

### 2. Activation Tier Taxonomy (Always-On Core vs. On-Demand Tiers)

Every PrincessPink microservice belongs to exactly one Eco Modus activation tier:

| Tier | Tier ID | Microservices & Namespaces (Private Subnets) | Idle Floor (Eco ON) | Wake Triggers (Strictly Authenticated / Internal) | Scale-Down Guards (Never Scale to `0` While True) | Default Idle Cooldown |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **Tier 0 — Always-On Core** | `core` | `ingress` (`snet-ingress`); `frontend-gateway`, `frontend-website` (`snet-frontend`); `website-service` (`snet-website`); `user-admin` (`snet-user-admin`); NATS JetStream (`snet-messaging`); OTel Collector, Prometheus, `eco-orchestrator` (`snet-observability`); lightweight `frontend-sysadmin` + `sysadmin-service` in `prod` (`snet-sysadmin`, while ephemeral `sysadmin-azcli-runner` Jobs stay at `0` idle pods per [ADR-0016](ADR-0016-technical-system-administration.md)); AKS System Pool + KEDA (`snet-aks-system`); Azure PostgreSQL 19+ (`snet-postgresql`) | **Always Running (`>= 1`; HA `>= 2` in `prod`, `1` tiny replica for `sysadmin` emergency control)** — never scaled to `0` in `prod` *(optional scale-to-zero for `np-sysadmin` in cloud `dev`)* | Always active | Always active (zero cold-start on the 6 public webpages, `/admin/*` including emergency incident controls, cached `/portal/*`, auth/revocation, and durable event buffering) | N/A |
| **Tier 1 — Scientific Observatory & Biology Statistics** | `statistics` | **`frontend-science`** (`snet-frontend`) + **`stats-ingestor`, `stats-aggregator`, `stats-demographics`, `stats-genetics`, `stats-reproduction`, `stats-obstetrics`, `stats-physiology`** (`statistics` / `snet-statistics`) | **`0` replicas** *(+ optional `snet-statistics` node pool `minCount = 0`)* | 1. **`SCIENTIST` sign-in (`user.session.started{role=SCIENTIST}`)** + post-password `user.session.prewarming{role=SCIENTIST}` hint during MFA.<br>2. Authenticated `SCIENTIST` access to `/science/*`.<br>3. **Solo `stats-ingestor` high-water-mark wake:** If durable `SIMULATION_LIFECYCLE` consumer lag exceeds `ECO_STATS_MAX_BACKLOG_LAG` (e.g., 25,000 events or 50% stream age), KEDA wakes **only `stats-ingestor`** to drain into `stats.*` and return to `0` without waking `frontend-science` or the five `stats-*` calculators. | Active `SCIENTIST` session presence `> 0` **OR** in-flight `/science/*` requests/exports **OR** `stats-ingestor` durable NATS lag `> 0` (must drain lag to `0` and refresh snapshots before sleeping) | **15 min** inactivity *(**3 min** post-explicit-logout hysteresis)* |
| **Tier 2 — Interactive RPG Sheets, GM Portal & Portraits** | `gameplay-sheets` | **`frontend-sheets`, `frontend-gm`, `portrait-renderer`** (`snet-frontend`) + **`character-registry`, `sheet-aggregator`, `gamification-service`, all `attr-*` (incl. `attr-desire-points` & `attr-breast-size`)** (`character-sheet` / `snet-character-sheet`) | **`0` replicas** *(+ optional `snet-character-sheet` node pool `minCount = 0`)* | 1. **`PLAYER` sign-in (`user.session.started{role=PLAYER}`)** wakes `frontend-sheets`, `portrait-renderer`, `character-registry`, `sheet-aggregator`, `gamification-service`, and `attr-*`.<br>2. **`GAME_MASTER` sign-in (`user.session.started{role=GAME_MASTER}`)** additionally wakes `frontend-gm`.<br>3. Authenticated access to `/sheets/*`, `/sheets/lineage*`, `/sheets/:id/lineage*`, `/sheets/transfers*`, `/sheets/progression*`, `/portraits/*`, `/gm/*`, `/gm/groups/:id/lineage`, `/gm/groups/:id/transfers*`, `/gm/progression`, `/gm/presets`, `/account/gm-promotion`, `/gm/promotions` *(open `CHARACTER_TRANSFER` 1-week expiration uses lazy PostgreSQL `expires_at > NOW()` enforcement on read/write, Desire Points & male partner visual affinity use lazy timestamp-based evaluation per [ADR-0020](ADR-0020-character-desire-points-and-biological-recovery.md) & [ADR-0021](ADR-0021-female-breast-size-clinical-appearance-pregnancy-desire-and-mortality.md), and `gamification-service` uses durable NATS JetStream consumers + PostgreSQL `xp_daily_caps` per [ADR-0019](ADR-0019-player-experience-and-add-class-level-system.md) so idle offers, Desire Point recovery, mammary calculations, or XP rules never keep Tier 2 awake)*.<br>4. **Dependency wake:** `character-registry` & `gamification-service` wake automatically whenever Tier 4A/4B (`simulation`) is active (and `gamification-service` drains durable NATS backlog). | Active `PLAYER`/`GAME_MASTER` session presence `> 0` **OR** `running_group_clocks_count > 0` / active `SIMULATION_RUN` (keeps `character-registry` & `gamification-service` awake even if UI/`attr-*` sleep!) **OR** `gamification-service` NATS lag `> 0` | **15 min** inactivity *(**3 min** post-logout)* |
| **Tier 3 — Real-Time RPG Chat** | `chat` | **`frontend-chat`** (`snet-frontend`) + **`chat-service`, `chat-world-registry`** (`chat` / `snet-chat`) | **`0` replicas** *(+ optional `snet-chat` node pool `minCount = 0`)* | 1. Authenticated `PLAYER` or `GAME_MASTER` opens `/chat/*` or initiates a `wss://` upgrade (optional `ECO_PREWARM_CHAT_ON_LOGIN=true` to pre-warm on login; default `false` so sheet-only visits leave chat asleep).<br>2. Authorized `chat.world_server` admin maintenance action. | Active `wss://` WebSocket connections `> 0` **OR** pending `CHAT_*` NATS delivery backlog | **10 min** after last `wss://` disconnect |
| **Tier 4A — Simulation Coordinator & Clock** | `simulation-control` | **`sim-clock`, `sim-roleplay`, `sim-character-generator`** (`simulation` / `snet-simulation`) | **`0` replicas** *(only when `running_group_clocks_count == 0`)* | 1. `GAME_MASTER` starts/resumes a Group (`StartGroup` / `ResumeClock`), triggers a GM Role-Play Element, or generates `GM_NPC`s.<br>2. `PLAYER` initiates `PLAYER_NEW_FAMILY` / `PLAYER_GROUP_JOIN` founder generation or starts a `PLAYER_STANDALONE` simulation.<br>3. `eco-orchestrator` boot/reconciliation check detecting any `ACTIVE` Group with `clock_state == RUNNING`. | **HARD GUARD:** `running_group_clocks_count > 0` **OR** any `SIMULATION_RUN` in `IN_PROGRESS` **OR** active `GAME_MASTER` session on `/gm/*` | **10 min** *(strictly after `running_group_clocks_count == 0` AND all runs finish)* |
| **Tier 4B — Simulation Biological Workers** | `simulation-workers` | **Tick Workers (`4B-tick`):** `sim-lifecycle`, `sim-health`, `sim-menstruation`, `sim-gestation`, `sim-prenatal-loss`<br>**Burst Gamete & Event Workers (`4B-burst`):** `sim-egg-reserve`, `sim-egg-selection`, `sim-menarche`, `sim-ejaculation`, `sim-sperm-race`, `sim-gamete-surface`, `sim-conception`, `sim-dna`, `sim-birth-date`, `sim-mortality` (`simulation` / `snet-simulation`) | **`0` replicas** *(+ optional `snet-simulation` node pool `minCount = 0` when both 4A and 4B are at `0`)* | 1. **`4B-tick`:** Wakes whenever `running_group_clocks_count > 0` OR pending `sim.tick.advanced` / `sim.character.generated` NATS JetStream messages exist.<br>2. **`4B-burst`:** Wakes strictly on demand via NATS JetStream durable consumer queue depth OR synchronous pre-wake signal from `sim-roleplay` / `sim-character-generator` when a reproduction simulation, founder generation, or birth occurs—scaling back to `0` even while `sim-clock` continues ticking slowly at 1 sim year / 24h! | Pending NATS JetStream durable consumer messages `> 0` **OR** active `SIMULATION_RUN` (`IN_PROGRESS`) **OR** active SQLite WAL checkpoint / Blob upload in progress | **5 min** (`4B-burst`) / **10 min** (`4B-tick` after `running_group_clocks_count == 0`) |

> **Sub-Tier Granularity Advantage:** Splitting `gameplay-sheets` (UI/`attr-*` vs. `character-registry`) and `simulation` (`4A` coordinator, `4B-tick`, and `4B-burst`) allows a `RUNNING` overnight campaign to keep **only `sim-clock`, `4B-tick`, and `character-registry`** running while **all frontends (`frontend-sheets`, `frontend-gm`, `frontend-chat`, `frontend-science`, `portrait-renderer`), 15+ `attr-*`, `chat-*`, 7 `stats-*`, and 10 `4B-burst` gamete services stay at `0` replicas**!

---

### 3. Eco Modus Profiles, Pod vs. Node-Pool Scale-to-Zero & Cold-Start SLOs (`ADR-0012` Trade-Offs)

Because [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md) binds each Kubernetes namespace 1:1 to a dedicated private subnet via dedicated AKS user node pools (`np-statistics` → `snet-statistics`, `np-simulation` → `snet-simulation`, `np-character-sheet` → `snet-character-sheet`, `np-chat` → `snet-chat`), Eco Modus explicitly distinguishes **pod-level scale-to-zero** from **node-pool-level scale-to-zero (`minCount = 0`)** and exposes three operator-selectable profiles (`ECO_MODE_PROFILE`):

| Eco Modus Profile | Pod Scale-to-Zero (`0 ↔ N`) | On-Demand AKS Node Pool Floor (`np-statistics`, `np-simulation`, `np-character-sheet`, `np-chat`) | Target Wake-Up SLO (p95) | Estimated Idle Compute Savings | Recommended Environment |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **`OFF`** *(Always-On)* | Disabled (`minReplicas >= 1` for all tiers) | `minCount >= 1` on all pools | **0 s** (instant) | `0%` (baseline) | High-traffic `prod` peak seasons, load testing, or `ENVIRONMENT=local` dev default |
| **`BALANCED`** *(Fast-Wake Eco)* | **Enabled** for Tiers `1–4B` | Hybrid per pool: keep 1 small burstable anchor VM (`Standard_B2s_v2`) in interactive pools (`np-character-sheet`, `np-chat`) and/or `np-statistics` if sub-10s research wake is prioritized; set `minCount = 0` on heavy/infrequent pools (`np-simulation` or `np-statistics` per operator choice) | **`<= 10 s`** *(warm node: pod `0 → 1`)*<br>**`<= 90 s`** *(cold VM: node + pod `0 → 1`)* | **~40–60%** *(smaller VMs, zero idle pod/DB-pool overhead, selective `0`-VM pools)* | Active community `staging` & `prod` prioritizing snappy sub-10s wake-ups |
| **`DEEP_ECO`** *(Max Savings)* | **Enabled** for Tiers `1–4B` | **`minCount = 0` on ALL four on-demand private-subnet node pools** (`np-statistics`, `np-simulation`, `np-character-sheet`, `np-chat`), backed by Azure **Ephemeral OS Disks** (`--node-osdisk-type Ephemeral`) and AKS Cluster Autoscaler (`scale-down-unneeded-time: 10m`) | **`<= 10 s`** *(if node still within 10m cooldown)*<br>**`<= 90 s`** *(full cold VM + pod `0 → 1`)* | **~65–80%** *(near-zero compute spend on all 4 idle workload subnets while preserving 100% `ADR-0012` isolation)* | Cloud `dev`, low-traffic community `prod`, and off-peak / overnight schedules |

> **Why Go 1.27+ Makes Eco Modus Uniquely Effective ([ADR-0011](ADR-0011-go-as-sole-programming-language.md)):** Static `CGO_ENABLED=0` Go binaries packaged in ~10–25 MB `distroless/static` containers initialize in `< 200 ms` and pass `/readyz` in `2–5 seconds` once scheduled on a node—achieving fast wake-up times that JVM, Python/SciPy, or Node.js runtimes cannot match without heavy warm pools.

---

### 4. Event-Driven Activation Architecture (`eco-orchestrator`, KEDA & `user-admin` Presence Signals)

PrincessPink combines a lightweight, independently versioned pure-Go **`eco-orchestrator`** microservice (`services/eco-orchestrator/`, deployed in Always-On `observability` / `snet-observability`) with the **AKS-managed KEDA add-on** (deployed in Always-On `kube-system` / `snet-aks-system`):

- **Zero Polling Latency via KEDA `ExternalPushScaler`:** Instead of waiting for slow 15–30 second metric scrape intervals, `eco-orchestrator` implements KEDA's standard gRPC **`ExternalPushScaler`** (`StreamIsActive` over mandatory mTLS TLS 1.3). The instant `user-admin` emits `user.session.started{role=SCIENTIST}` or `frontend-gateway` invokes `EnsureTierAwake`, `eco-orchestrator` pushes `IsActive = true` to KEDA in `< 10 ms`, scaling all workloads in the target tier in parallel from `0 → 1`.
- **Dual-Signal Scaling for Async Workers:** Event-driven workers (`stats-ingestor`, `gamification-service`, `4B-burst` `sim-*` workers) attach **both** the `eco-orchestrator` `ExternalPushScaler` trigger **and** KEDA's native encrypted **NATS JetStream scaler** (reading durable consumer pending message count over TLS 1.3 / mTLS), so queued messages automatically wake workers even without a UI session.
- **Zero Kubernetes Write RBAC & Zero Database Credentials in `eco-orchestrator`:** `eco-orchestrator` holds strictly **read-only** Kubernetes RBAC (`get`/`list`/`watch` on `EndpointSlice` and `Deployment`/`StatefulSet` ready replicas across workload namespaces) to compute accurate tier readiness states (`SLEEPING` → `WAKING_INFRA` → `WAKING_PODS` → `CATCHING_UP` → `READY` → `DRAINING`), while KEDA executes the actual `scale` subresource updates. `eco-orchestrator` has **zero network route and zero credentials** for `snet-postgresql`.
- **Two-State Session Presence (`user-admin`, Preventing Zombie Refresh-Cookie Keeps-Alives):** Because browser refresh cookies can persist for days while users close their laptops without clicking Logout, `user-admin` tracks **active session presence** distinctly from refresh-token lifetime:
  - `Login`, `VerifyMFA`, and `RefreshSession` (every 10–15 min while a tab is active) establish/extend an active presence lease (`session_presence_ttl = access_jwt_ttl + 2m`), emit `user.session.started` (on `0 → 1` or new session), and update `princesspink_useradmin_active_sessions_by_role{role}`.
  - When a `SCIENTIST` passes primary `Argon2id` password verification and enters MFA challenge (`VerifyMFA`), `user-admin` emits an optional `user.session.prewarming{role=SCIENTIST}` (90s TTL) so Tier 1 (`statistics`) starts waking **while the Scientist completes TOTP/WebAuthn**, shaving 5–15 seconds off perceived wait time.
  - Explicit `Logout`, `RevokeAllSessions`, `BanUser`, or `RevokeGameMasterRole` immediately emit `user.session.ended` (applying a short 3-minute post-logout hysteresis window to avoid logout/re-login thrashing).
  - Unattended tabs whose access JWT expires without a `RefreshSession` or batched `frontend-gateway` tier-activity heartbeat expire their presence lease (`user.session.ended{reason=IDLE_EXPIRED}`), allowing idle tiers to sleep cleanly.
  - Authoritative Eco Modus policy overrides (`user_admin.eco_mode_policies`) live in `user-admin` (MFA-verified `SYSTEM_ADMIN`, `RETURNING OLD, NEW` audited in `user_admin.audit_logs`, broadcast via transactional outbox `eco.config.updated`), and `eco-orchestrator` reconciles active counts and policies from `user-admin` + NATS JetStream KV (`ECO_STATE`) on startup.

#### Tier Activation Lifecycle State Machine

```mermaid
stateDiagram-v2
    [*] --> SLEEPING : Eco Modus ON (0 replicas / optional 0 VM nodes)

    SLEEPING --> WAKING_INFRA : Valid auth role sign-in / EnsureTierAwake / NATS lag / running clock (Node pool at 0 VMs)
    SLEEPING --> WAKING_PODS : Valid auth role sign-in / EnsureTierAwake / NATS lag / running clock (Warm node available)

    WAKING_INFRA --> WAKING_PODS : AKS Cluster Autoscaler provisions node & Cilium ready
    WAKING_PODS --> CATCHING_UP : Tier pods pass /readyz & durable NATS backlog > 0 (e.g. stats-ingestor)
    WAKING_PODS --> READY : Tier pods pass /readyz & backlog == 0
    CATCHING_UP --> READY : Durable NATS lag drained to 0 & snapshots refreshed

    READY --> DRAINING : All scale-down guards false AND idle/logout cooldown elapsed
    DRAINING --> READY : New wake signal arrives before drain finishes
    DRAINING --> SLEEPING : SIGTERM drain complete (gRPC/HTTP/WS drained, SQLite WAL flushed to Blob, replicas = 0)
```

#### End-to-End `SCIENTIST` Sign-In Wake-Up & Durable Catch-Up Flow

```mermaid
sequenceDiagram
    participant Sci as Biology Scientist Browser (SCIENTIST)
    participant GW as frontend-gateway (Tier 0, snet-frontend)
    participant UA as user-admin (Tier 0, snet-user-admin)
    participant Bus as NATS JetStream (Tier 0, snet-messaging)
    participant Eco as eco-orchestrator (Tier 0, snet-observability)
    participant KEDA as KEDA + AKS Autoscaler (Tier 0, snet-aks-system)
    participant SciTier as frontend-science + 7 stats-* (Tier 1, snet-statistics)
    participant PG as PostgreSQL 19+ (stats.*, verify-full)

    Note over SciTier: Idle state: Zero SCIENTIST sessions active -> Tier 1 at 0 replicas (optional 0 VMs)
    Sci->>GW: POST /auth/sign-in (credentials)
    GW->>UA: AuthService.Login (mTLS gRPC)
    UA->>UA: Verify Argon2id password (ACTIVE SCIENTIST, not banned)
    opt Cloud MFA Required (REQUIRE_SCIENTIST_MFA = true)
        UA->>Bus: Publish user.session.prewarming (role=SCIENTIST, 90s TTL)
        Bus-->>Eco: Trigger early Tier 1 wake while Scientist enters TOTP/WebAuthn!
        Eco->>KEDA: ExternalPushScaler StreamIsActive(tier=statistics, active=true)
        KEDA->>SciTier: Scale frontend-science & 7 stats-* from 0 -> 1 in parallel
        Sci->>GW: POST /auth/mfa (TOTP / WebAuthn)
        GW->>UA: AuthService.VerifyMFA
    end
    UA->>Bus: Publish user.session.started (role=SCIENTIST) & gauge active_sessions{role=SCIENTIST}=1
    Bus-->>Eco: Confirm active SCIENTIST presence (cancels any cooldown)
    GW-->>Sci: 303 Redirect -> /science

    Sci->>GW: GET /science (valid ML-DSA-65 JWT role=SCIENTIST)
    GW->>Eco: GetTierStatus("statistics") / EnsureTierAwake("statistics") (mTLS)
    alt Tier 1 Still Waking (WAKING_INFRA or WAKING_PODS)
        Eco-->>GW: state=WAKING_PODS (ready 3/8, estimated <= 10s)
        GW-->>Sci: 202 HTML Eco Readiness Screen (Cache-Control: private, no-store - HTMX polls /eco/status?tier=statistics every 2s + meta-refresh fallback)
    end

    SciTier->>SciTier: Start Go binaries (< 200ms), verify config/mTLS, pass /readyz
    SciTier->>Bus: stats-ingestor resumes durable consumer on SIMULATION_LIFECYCLE (DeliverAll)
    Bus-->>SciTier: Deliver buffered biological events accumulated while sleeping
    SciTier->>PG: Idempotently upsert de-identified facts into stats.* & refresh stats.computed_snapshots
    Eco-->>GW: Tier 1 state=READY (or CATCHING_UP with snapshot ready)
    GW->>SciTier: Forward GET /science to frontend-science (mTLS)
    SciTier-->>Sci: Render Scientific Research Observatory (+ optional non-blocking catch-up banner until lag=0)

    Note over Sci,SciTier: Later: Last Scientist logs out (or idle > 15m) AND stats-ingestor lag == 0
    Sci->>GW: POST /auth/logout
    GW->>UA: AuthService.Logout -> user.session.ended (active_sessions{role=SCIENTIST}=0)
    Eco->>Eco: Wait post-logout hysteresis (3m) & verify zero requests + zero NATS lag
    Eco->>KEDA: ExternalPushScaler StreamIsActive(tier=statistics, active=false)
    KEDA->>SciTier: Graceful SIGTERM drain -> 0 replicas (AKS Autoscaler releases snet-statistics VM in DEEP_ECO)
```

---

### 5. `frontend-gateway` Wake-on-Demand Readiness UX & 6-Page Public Allow-List Preservation

`frontend-gateway` (Tier 0 Always-On) ensures Eco Modus feels intentional, responsive, and completely invisible on public pages:

1. **Zero Impact on the 6 Public Webpages ([ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)):** `/`, `/imprint`, `/privacy`, `/auth/sign-in`, `/auth/sign-up`, and `/auth/password-reset` are served entirely by Tier 0 (`frontend-gateway`, `frontend-website`, `website-service`, `user-admin`) with zero cold-start latency.
2. **Strict Login-Wall & RBAC First (Zero Unauthenticated Wake-Ups):** When any request targets an on-demand route (`/science/*`, `/sheets/*`, `/portraits/*`, `/gm/*`, `/chat/*`, `/eco/status`), `frontend-gateway` **first** validates authentication (`ML-DSA-65` / transitional `Ed25519` JWT/cookie + `user.session.revoked` check) and **coarse RBAC role permission** (e.g., `role == SCIENTIST` for `/science/*`, `role == GAME_MASTER` for `/gm/*`). Unauthenticated visitors immediately get `303`/`302` → `/auth/sign-in` (or `401`), and wrong-role users immediately get `403 Forbidden`—**never triggering a wake-up**.
3. **Graceful Authenticated Wake-Up Screen:** Only after authentication and RBAC succeed, if `eco-orchestrator` reports the target tier is `SLEEPING` / `WAKING_INFRA` / `WAKING_PODS`:
   - `frontend-gateway` calls idempotent `EnsureTierAwake(tier_id)` (coalesced per tier against thundering herds).
   - For browser HTML navigations: renders a lightweight, accessible, zero-external-JS branded readiness view (sharing `frontend-website`'s pure-Go design system and legal footer) displaying clear human-readable phase progress (e.g., *"Waking Scientific Research Observatory..."* — never exposing pod names, node IPs, or internal cluster details), using HTMX `hx-get="/eco/status?tier=<tier>&next=<validated-same-origin-path>"` (`hx-trigger="every 2s"`) with a `<noscript><meta http-equiv="refresh" content="3"></noscript>` fallback. Once `READY` (or `CATCHING_UP` with valid snapshots), it automatically redirects to `next`.
   - For API / HTMX partial requests: returns `503 Service Unavailable` with `Retry-After: 3` and structured JSON/HTMX header `X-PrincessPink-Eco-State: waking` so partial widgets retry cleanly.
   - For authenticated user-facing WebSocket upgrades (`wss://` on `/chat/ws` or any optional authenticated `/sheets/ws`, `/gm/ws`, `/science/ws` paired with its website/UI service per [ADR-0022](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md)): returns `503` + `Retry-After: 3` + `X-PrincessPink-Eco-State: waking` while the target tier wakes, and the paired browser webpage displays a wake banner and auto-reconnects seamlessly once `/eco/status?tier=<tier>` reports `READY` (active user-facing `wss://` sockets also export `princesspink_<domain>_ws_active_connections{ws_class="user_facing"}` as a scale-down guard).
   - All wake-up responses emit `Cache-Control: private, no-store`, `Vary: Cookie, Authorization`, and strict CSP (zero `unsafe-inline` scripts).
4. **Zero Accidental Wake-Ups from `/portal/*`:** Authenticated `/portal/worlds`, `/portal/statistics`, `/portal/almanacs`, `/portal/codex`, and `/portal/status` requests are served by Tier 0 `website-service` directly from cached encrypted `website.service_result_snapshots` in PostgreSQL 19+ without waking sleeping `chat`, `statistics`, or `character-sheet` pods (snapshots refresh asynchronously whenever upstream tiers are already active).

---

### 6. Data Durability, NATS JetStream Catch-Up, Active-Group `sim-clock` Guards & SQLite Lifecycle

1. **Durable NATS JetStream Event Buffering (`snet-messaging`):**
   - JetStream (`R=3` in `staging`/`prod`) remains Always-On with persistent file storage and retention windows sized for multi-day sleep (`MaxAge >= 14 days`).
   - Stage 6 Setup ([ADR-0017](ADR-0017-system-setup-and-bootstrap-process.md)) pre-registers durable pull consumers (`DeliverAll`, `AckExplicit`) for `stats-ingestor`, `gamification-service`, and async `sim-*` workers.
   - **High-Water-Mark Backlog Guard:** KEDA monitors durable consumer pending counts; if `stats-ingestor` lag exceeds `ECO_STATS_MAX_BACKLOG_LAG` (e.g., 25,000 messages) or stream retention approaches `50%`, KEDA wakes **only `stats-ingestor`** to drain into PostgreSQL `stats.*` and return to `0`, guaranteeing zero data loss even if no `SCIENTIST` logs in for weeks.
   - Upon `SCIENTIST` wake-up, `stats-ingestor` drains any remaining lag idempotently (`stats.ingested_events`), while `frontend-science` shows a non-blocking freshness notice until `stats.snapshot.refreshed` confirms lag `== 0`.
2. **Active-Group `sim-clock` Continuity & Optional GM Idle Auto-Pause:**
   - Because PrincessPink campaigns run independently at configurable tick speeds (default: `1 simulated year = 24 real hours`), `sim-clock` publishes `sim.clock.activity_changed` (`running_group_clocks_count`) and exports `princesspink_sim_active_running_groups`.
   - **Hard Scale-Down Invariant:** While `running_group_clocks_count > 0` or any `SIMULATION_RUN` is `IN_PROGRESS`, `eco-orchestrator` **never** scales down `sim-clock`, `4B-tick` workers, or `character-registry`—even if all Players and GMs log out. Meanwhile, UI frontends, `attr-*`, `chat-*`, `statistics`, and idle `4B-burst` gamete workers still sleep cleanly at `0`.
   - **Three Concrete `simulation` Namespace Operating States:**
     - *Zero Running Clocks & Zero Active Runs:* When all Groups are `STOPPED`, `LOBBY`, `PAUSED_NO_GM`, or `ARCHIVED` and no `PLAYER_STANDALONE` simulation is active, **all 18 `sim-*` microservices scale to `0` replicas** (and `np-simulation` scales to `0` VMs in `DEEP_ECO`).
     - *Running Campaign Overnight (No Users Logged In):* Only `sim-clock`, `4B-tick` (`sim-lifecycle`, `sim-health`, `sim-menstruation`, `sim-gestation`, `sim-prenatal-loss`), and `character-registry` remain awake, while all 10 `4B-burst` gamete/event services (`sim-egg-reserve`, `sim-egg-selection`, `sim-menarche`, `sim-ejaculation`, `sim-sperm-race`, `sim-gamete-surface`, `sim-conception`, `sim-dna`, `sim-birth-date`, `sim-mortality`), UI frontends, `attr-*`, `chat-*`, and `stats-*` sleep at `0`.
     - *GM Role-Play Trigger, Founder Generation, or `PLAYER_STANDALONE` Simulation:* `frontend-gateway` / `sim-roleplay` / `sim-character-generator` wakes `4B-burst` (via `EnsureTierAwake` + NATS JetStream queue depth), executes the deterministic 2-character reproduction or founder pipeline, flushes SQLite artifacts cleanly to Azure Blob Storage, and returns `4B-burst` to `0` replicas after 5 minutes of inactivity.
   - **Optional Opt-In Campaign Idle Auto-Pause (`GROUP.simulation_config.eco_auto_pause_after_idle_hours`, default `0` = disabled):** A Game Master may optionally configure a Group to automatically pause `sim-clock` (`sim.clock.stopped`, reason `ECO_IDLE_AUTO_PAUSE`, notifying the GM) if no Group member has logged in for a chosen threshold (e.g., `72–168 hours`), preventing forgotten campaigns from keeping `snet-simulation` permanently awake without ever surprising GMs who want continuous 24/7 campaigns.
   - Whenever `sim-clock` wakes from `0` replicas, it restores exact per-Group `sim_current_timestamp` from PostgreSQL `sim_clock.*` with zero tick drift or missed `0:00 h` start dates.
3. **Clean SQLite WAL Flush, Encrypted Blob Sync & Lazy Hydration (`Concept §5.2`, [ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)):**
   - **Read-Only Reference SQLite DBs (`mode=ro&immutable=1`):** Immutable image/volume assets verified against `ML-DSA-65` + `SHA-384` manifests at startup (`< 50 ms`)—zero flush needed on scale-down.
   - **Per-Female Egg-Reserve SQLite DBs (`egg_reserve_<uuid>.sqlite.enc`):** On `SIGTERM`, `sim-egg-reserve` and `sim-egg-selection` stop accepting new work, complete in-flight transactions, execute `PRAGMA wal_checkpoint(TRUNCATE);` via `libs/crypto/sqlitevfs`, close DB handles (checking close errors), stream-seal (`ppenc-stream1`) updated files to private CMK Azure Blob Storage (`egg-reserves`) over TLS 1.3 Private Endpoint, and release per-`character_uuid` blob leases before exiting `0`. On wake-up (`0 → 1`), services **never** bulk-preload all Egg-Reserve DBs; they hydrate each `egg_reserve_<uuid>.sqlite.enc` lazily on demand when a female character ovulates, conceives, or reappears (`REPLAY_IMMUTABLE`).
   - **Per-Ejaculation SQLite DBs (`ejaculation_<uuid>.sqlite.enc`):** `sim-ejaculation` completes any in-flight build, `ppenc-stream1` sealing, and Blob upload to `ejaculation-cohorts` during `SIGTERM` drain before exiting `0`.

---

### 7. Fast Cold-Start & Graceful `SIGTERM` Drain Standards (`libs/*` & All Services)

Every microservice built from Phase 1 onward adopts these standing Eco Modus engineering conventions:

1. **Fast Startup (`<= 2–5 s` Container-to-Ready):**
   - Compact static Linux `CGO_ENABLED=0` `distroless/static` images (`linux/amd64`, `linux/arm64`) with ACR Artifact Streaming / Ephemeral OS Disks on on-demand AKS node pools.
   - Aggressive Kubernetes `startupProbe` (`httpGet /readyz`, `periodSeconds: 1`, `failureThreshold: 30`) so freshly started Go pods receive traffic within `1–2 seconds` of opening their listener rather than waiting on slow default readiness intervals.
   - Lazy/low `pgxpool` `MinConns` (`0` or `1`) and bounded `MaxConns` paired with Azure PostgreSQL Flexible Server built-in **PgBouncer** connection pooling so parallel wake-ups of 15+ `attr-*` or 7 `stats-*` services never exhaust PostgreSQL connections.
2. **Standardized Graceful `SIGTERM` Drain (`terminationGracePeriodSeconds: 60`):**
   - Immediately flip `/readyz` to `503` (paired with a `2–3 s` `preStop` delay for Cilium/kube-proxy endpoint removal).
   - Drain HTTP (`http.Server.Shutdown`), gRPC (`grpc.Server.GracefulStop`), and WebSocket connections (sending RFC 6455 `CloseGoingAway (1001)` on both `USER_FACING` and `INTERNAL_DATA_TRANSFER` sockets so paired browser UIs and asking internal microservices reconnect/resume cleanly per [ADR-0022](ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md)) within `ECO_MODE_SHUTDOWN_GRACE_PERIOD` (default `45 s`).
   - Drain NATS JetStream consumers cleanly (`Drain()` / NAK unstarted fetches).
   - Flush and close SQLite WAL/Blob leases (`PRAGMA wal_checkpoint(TRUNCATE)`).
   - Flush OpenTelemetry spans and metrics via `libs/telemetry` bounded `Shutdown(ctx)` (`<= 5 s`).
3. **Configuration (`libs/config`, [ADR-0006](ADR-0006-shared-configuration-library.md)) & Observability (`libs/telemetry`, [ADR-0004](ADR-0004-shared-opentelemetry-observability.md)):**
   - Typed `EcoModeConfig` block (`ECO_MODE_ENABLED`, `ECO_MODE_PROFILE`, `ECO_MODE_IDLE_COOLDOWN`, `ECO_MODE_LOGOUT_COOLDOWN`, `ECO_MODE_WAKE_TIMEOUT`, `ECO_MODE_SHUTDOWN_GRACE_PERIOD`, `ECO_STATS_MAX_BACKLOG_LAG`, `ECO_PREWARM_CHAT_ON_LOGIN`).
   - Strictly low-cardinality Prometheus metrics (`princesspink_useradmin_active_sessions_by_role{role}`, `princesspink_sim_active_running_groups`, `princesspink_eco_tier_state{tier}`, `princesspink_eco_wake_duration_seconds{tier,wake_path}`, `princesspink_eco_scale_transitions_total{tier,direction,trigger}`, `princesspink_eco_tier_sleep_seconds_total{tier}`) — zero `user_uuid`, `character_uuid`, or `group_id` labels.

---

### 8. `SYSTEM_ADMIN` Controls, Security Guardrails & Anti-Abuse

- **Exclusive MFA-Verified `SYSTEM_ADMIN` Governance (`user-admin` + [`ADR-0016`](ADR-0016-technical-system-administration.md) `/admin/system/eco`):**
  - `user-admin` owns `user_admin.eco_mode_policies` and exposes MFA-gated `EcoPolicyService` RPCs (`GetEcoModePolicy`, `UpdateEcoModePolicy`, `PinTierAwake`, `UnpinTier`) strictly for **`SYSTEM_ADMIN`** (`PLAYER`, `GAME_MASTER`, and `SCIENTIST` receive `PermissionDenied`).
  - Operators can toggle Eco Modus (`OFF` | `BALANCED` | `DEEP_ECO`), adjust bounded per-tier cooldowns, or temporarily **pin a tier awake** with a mandatory auto-expiry TTL (e.g., ahead of a university biology class or scheduled RPG event so attendees experience 0s latency, automatically returning to Eco Modus once the event ends).
  - Every policy change is captured atomically via PostgreSQL 19 `RETURNING OLD, NEW` in encrypted `user_admin.audit_logs` and broadcast via `eco.config.updated` to `eco-orchestrator`.
- **Anti-Denial-of-Wallet & Wake-Flood Protection:**
  - Unauthenticated requests and unauthorized roles are blocked at `frontend-gateway` before any Eco Modus lookup.
  - Per-tier wake deduplication in `eco-orchestrator` ensures concurrent logins produce a single `0 → 1` scale transition.
  - `user-admin` rate-limits login/signup bursts; `frontend-gateway` rate-limits `/eco/status` polling; and KEDA enforces explicit `minReplicaCount: 0` and bounded `maxReplicaCount` per service so an abusive authenticated account cannot trigger unbounded scale-out (and can be immediately banned via `user-admin.BanUser` + `user.session.revoked`).

---

### 9. Local Development Parity & Phased Delivery Alignment

| Roadmap Phase | Eco Modus Deliverable |
| :--- | :--- |
| **Phase 0 *(Done)*** | Accept `ADR-0018` and align `docs/Concept.md`, `docs/ROADMAP.md`, `docs/SETUP.md`, `AGENTS.md`, `README.md`, `CONTRIBUTING.md`, `SECURITY.md`, and cross-referenced ADRs. |
| **Phase 1 — Platform Foundation** | Add `EcoModeConfig` (`libs/config`), Eco Modus low-cardinality metrics & fast `/readyz` + bounded `SIGTERM` drain helpers (`libs/telemetry`), `eco/v1` + `user.session.prewarming`/`started`/`ended` event schemas (`libs/proto`), and active-role session presence + `user_admin.eco_mode_policies` in `user-admin`. (`ENVIRONMENT=local` defaults `ECO_MODE_ENABLED=false` for fast inner-loop dev.) |
| **Phase 2 — Frontend, Website, Chat & Sheets MVP** | Implement `frontend-gateway` authenticated Eco Modus wake-on-demand readiness UX (`/eco/status`, HTMX polling + `<noscript>` fallback, strict login-wall/RBAC-before-wake), `website-service` snapshot serving without waking sleeping tiers, and `frontend-chat` graceful `CloseGoingAway (1001)` reconnect handling. |
| **Phase 3 — Core Simulation Pipeline** | Implement `sim-clock` `running_group_clocks_count` liveness signals (`sim.clock.activity_changed`), optional opt-in `eco_auto_pause_after_idle_hours`, `sim-roleplay` / `sim-character-generator` burst pre-wake signals, and `sim-egg-reserve` / `sim-egg-selection` / `sim-ejaculation` `SIGTERM` `PRAGMA wal_checkpoint(TRUNCATE)` + Blob flush + lazy on-demand hydration. |
| **Phase 4 — Full Lifecycle, Gamification & Biology Statistics** | Verify `stats-ingestor` and `gamification-service` durable NATS JetStream catch-up from `0` replicas (including high-water-mark solo `stats-ingestor` drain) and `frontend-science` non-blocking synchronization banner. |
| **Phase 5 — Production Hardening on Azure AKS** | Deploy `services/eco-orchestrator/` (`snet-observability`), enable AKS-managed KEDA (`snet-aks-system`) + `ScaledObject` manifests for Tiers `1–4B`, configure Ephemeral OS Disks + `minCount = 0` on `np-statistics`/`np-simulation`/`np-character-sheet`/`np-chat` (per `ECO_MODE_PROFILE`), integrate `SYSTEM_ADMIN` controls into the Private Technical System Administration console (`/admin/system/eco`, `#13` / [`ADR-0016`](ADR-0016-technical-system-administration.md)), verify cold-start SLOs & Stage 8 `setup-verify` Eco checks in `staging`, and document operations in `docs/runbooks/` & SysAdmin Guide (`#38`). |

---

## Options Considered

| Option | Description | Evaluation |
| :--- | :--- | :--- |
| **1. Hybrid Pure-Go `eco-orchestrator` + AKS-Managed KEDA (`ExternalPushScaler` + NATS JetStream Scalers) + AKS Cluster Autoscaler** | Keep Tier 0 Core always on; run a tiny pure-Go `eco-orchestrator` (`snet-observability`, zero DB creds, zero K8s write RBAC) receiving `user-admin` role-session presence events and `frontend-gateway` wake requests over mTLS and pushing instant scale signals via KEDA's `ExternalPushScaler` (combined with NATS JetStream queue-depth scaling and AKS `minCount = 0` node pools per profile). | **Selected.** Instant `< 10 ms` wake dispatch on `SCIENTIST`/`PLAYER`/`GM` sign-in, 100% pure Go (`ADR-0011`), preserves 1:1 private-subnet isolation (`ADR-0012`) without adding a new node pool, protects active `sim-clock` campaigns and durable NATS consumers natively, and offers clean `OFF` / `BALANCED` / `DEEP_ECO` cost-vs-latency profiles. |
| **2. Always-On Static Sizing + Standard HPA (`minReplicas >= 1`)** | Keep all 35+ microservices and all 10 workload node pools running 24/7, using HPA only to scale up under load. | **Rejected.** Wastes 65–80% of idle compute on `snet-statistics`, `snet-simulation`, `snet-character-sheet`, and `snet-chat` when no scientists or players are active, making community-hosted cloud operation unnecessarily expensive. |
| **3. Knative Serving + Istio / Kourier Serverless Scale-to-Zero** | Adopt Knative Serving to proxy all HTTP/gRPC requests and handle `0 ↔ N` cold starts automatically. | **Rejected.** Heavy operational footprint (Knative Serving + activator + autoscaler + Istio/Kourier ingress layering) that conflicts with PrincessPink's explicit Gin/HTMX + gRPC + WebSocket + NATS JetStream event-driven architecture, lacks native multi-service role-session pre-warming (`SCIENTIST` sign-in waking 8 services at once before hitting `/science`), and handles stateful `sim-clock` / SQLite `StatefulSet` guards poorly. |
| **4. KEDA HTTP Add-On / Prometheus Polling Only (No `eco-orchestrator`)** | Rely strictly on KEDA HTTP proxy interception and 15–30s Prometheus scraping without an event-driven Go orchestrator. | **Rejected.** Introduces 15–30s metric-scrape lag before scale-up even begins, cannot pre-warm an entire multi-service tier (e.g., `frontend-science` + 7 `stats-*` services) atomically upon `user-admin` sign-in/pre-MFA events, offers poor browser UX during 45–90s cold AKS VM provisioning (HTTP timeouts instead of branded HTMX progress), and lacks a unified `SYSTEM_ADMIN` pin/override API. |
| **5. Collapse Workload Namespaces onto One Shared AKS Node Pool to Avoid Per-Subnet VM Idle Cost** | Abandon `ADR-0012` per-namespace node pools and bin-pack `statistics`, `simulation`, `character-sheet`, and `chat` onto a single shared subnet/node pool. | **Rejected.** Directly violates [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)'s mandatory 1:1 namespace-to-private-subnet defense-in-depth boundary. Scaling dedicated per-namespace node pools to `minCount = 0` achieves deep cost savings **without** weakening cloud-layer subnet and NSG isolation. |

---

## Rationale & Alignment with PrincessPink Requirements

1. **Direct Fulfillment of Role-Aware On-Demand Activation (`#83`):**
   When zero `SCIENTIST` users are logged in, all eight `statistics` services (`frontend-science` + 7 `stats-*`) scale down to `0` replicas (and `0` VMs in `DEEP_ECO`), and wake automatically the instant a `SCIENTIST` authenticates—with identical demand-driven behavior across `simulation`, `character-sheet`, and `chat`.
2. **Preserves Every Security & Architectural Invariant (`ADR-0010`–`ADR-0017`):**
   - **6-Page Public Allow-List (`ADR-0013`):** Public pages live in Always-On Tier 0 (`0 ms` cold start) and unauthenticated traffic can never wake backend tiers.
   - **Private Subnets & Encryption (`ADR-0012`):** Every namespace retains its dedicated private subnet; every Eco Modus control hop (`user-admin` → NATS → `eco-orchestrator` ↔ KEDA ↔ `frontend-gateway`) uses TLS 1.3 / mTLS.
   - **Pure Go (`ADR-0011`):** Both `eco-orchestrator` and KEDA are Go-native, and Go's `< 200 ms` binary startup makes sub-10-second pod wake-ups practical.
   - **Setup Compatibility (`ADR-0017`):** Ephemeral `migrate`/`bootstrap` Jobs execute independently of Eco Modus, and Stage 6 registers durable JetStream consumers so services can sleep at `0` immediately after setup.
3. **Protects Scientific Integrity & Tabletop Continuity:**
   Durable NATS JetStream consumers + high-water-mark solo `stats-ingestor` draining ensure zero lost biological facts; active-Group `sim-clock` guards ensure running campaigns never silently freeze; and `SIGTERM` WAL checkpoints + lazy Blob hydration keep Egg-Reserve and Ejaculation SQLite stores corruption-free.

---

## Consequences

### Positive
- **Substantial Cloud Cost & Energy Savings:** Cuts idle AKS compute expenditure by **~40–60%** (`BALANCED`) to **~65–80%** (`DEEP_ECO`) by idling `statistics`, `simulation`, `character-sheet`, and `chat` pods and node pools when unused.
- **Fast, Transparent User Experience:** Predictive sign-in/pre-MFA wake-up plus `frontend-gateway`'s branded HTMX readiness screen eliminate raw `502`/`503` cold-start failures while keeping the 6 public webpages and `/admin/*` portals permanently instantaneous.
- **Zero Regression in Security, Isolation, or Scientific Completeness:** Preserves 1:1 private-subnet isolation (`ADR-0012`), zero-PII de-identification (`ADR-0015`), durable event completeness, active-Group clock continuity, and anti-Denial-of-Wallet login-wall enforcement.
- **Operator Flexibility:** `SYSTEM_ADMIN` can switch profiles (`OFF` / `BALANCED` / `DEEP_ECO`) or pin tiers awake for scheduled classes or RPG events with automatic expiry and full `user_admin.audit_logs` traceability.

### Trade-offs & Operational Notes
- **Cold VM Provisioning Latency in `DEEP_ECO`:** Scaling a dedicated per-namespace AKS node pool from `0 → 1` VM takes ~45–90 seconds even with Ephemeral OS Disks and tiny `distroless/static` images. Deployments prioritizing `< 10 s` wake-up for frequent interactive logins should run **`BALANCED`** (keeping minimal burstable anchor nodes warm on active pools) or use scheduled `PinTierAwake` windows for peak community hours.
- **One Additional Lightweight Control-Plane Microservice (`services/eco-orchestrator/`):** Adds a small independently versioned Go microservice in `snet-observability` (Phase 5) alongside AKS-managed KEDA in `snet-aks-system`, requiring corresponding `libs/proto/princesspink/eco/v1` contracts, read-only Kubernetes RBAC, and `NetworkPolicy` allow-lists.
- **Always-On Tier 0 Baseline Cost Remains:** `snet-ingress`, `snet-frontend` (`frontend-gateway` + `frontend-website`), `snet-website`, `snet-user-admin`, `snet-messaging` (NATS JetStream), `snet-observability`, `snet-aks-system`, and Azure Database for PostgreSQL 19+ (`snet-postgresql`) remain continuously available to serve the 6 public webpages, authenticate users, buffer events, and orchestrate wake-ups; right-sizing Tier 0 with burstable SKUs in `dev`/`staging` minimizes this baseline floor.
- **PgBouncer & Connection Pool Discipline:** Simultaneous wake-up of `gameplay-sheets` (15+ `attr-*` + `character-registry`) or `statistics` (7 `stats-*`) requires low `pgxpool` `MinConns` (`0`/`1`), bounded `MaxConns`, and Azure PostgreSQL Flexible Server's built-in **PgBouncer** to avoid connection spikes.
- **Standing Engineering Discipline Across Phases 1–4:** Every microservice must implement fast startup (`startupProbe`), clean `SIGTERM` graceful drain (`terminationGracePeriodSeconds: 60`), durable idempotent NATS consumption, and (for SQLite writers) `PRAGMA wal_checkpoint(TRUNCATE)` + Blob flush before exit, validated by Phase 1–5 integration and cold-start chaos tests.
