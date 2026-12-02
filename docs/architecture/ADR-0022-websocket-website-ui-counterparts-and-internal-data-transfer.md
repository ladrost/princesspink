# ADR-0022: WebSocket Classification — Mandatory Website/UI Counterparts for User-Facing WebSockets & Direct Microservice Handling for Internal Data-Transfer WebSockets

- **Status:** Accepted
- **Date:** 2026-12-01
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/Concept.md`](../Concept.md), [`docs/ROADMAP.md`](../ROADMAP.md), [`docs/SETUP.md`](../SETUP.md), [`README.md`](../../README.md), [`AGENTS.md`](../../AGENTS.md), [`SECURITY.md`](../../SECURITY.md), [`CONTRIBUTING.md`](../../CONTRIBUTING.md), [`ADR-0002`](ADR-0002-world-chat-microservices-and-server-selection.md), [`ADR-0003`](ADR-0003-shared-logging-library.md), [`ADR-0004`](ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0006`](ADR-0006-shared-configuration-library.md), [`ADR-0007`](ADR-0007-shared-uuid-utilities.md), [`ADR-0010`](ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0011`](ADR-0011-go-as-sole-programming-language.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0014`](ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0015`](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0016`](ADR-0016-technical-system-administration.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md)

---

## Context

PrincessPink is designed so that **every user—Players, Game Masters, Biology Scientists, and System Administrators—can enjoy and operate the entire platform directly in a standard web browser** without installing dedicated desktop clients, third-party WebSocket tools, or CLI utilities.

As PrincessPink's distributed microservices architecture grows across real-time RPG chat (`frontend-chat` / `chat-service` / `chat-world-registry`, [ADR-0002](ADR-0002-world-chat-microservices-and-server-selection.md)), live character sheets and simulation-clock progression (`frontend-sheets`, `frontend-gm`, `sim-clock`), scientific observatory catch-up feedback (`frontend-science`, [ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)), private technical operations (`frontend-sysadmin`, [ADR-0016](ADR-0016-technical-system-administration.md)), and potential internal service-to-service data streams, two opposite architectural failure modes emerge if WebSockets are left ungoverned (GitHub Issue [`#74`](https://github.com/ladrost/princesspink/issues/74)):

1. **Headless / Orphan User-Facing WebSockets:** Exposing a user-facing WebSocket endpoint without a paired website/UI frontend service forces users to rely on raw JSON feeds or third-party clients to experience real-time features, fragments authentication/RBAC/revocation and content-policy enforcement, and breaks PrincessPink's browser-first tabletop RPG and research observatory experience.
2. **Unnecessary Website Wrappers Around Internal Data-Transfer WebSockets:** Conversely, applying a blanket rule requiring a website service for *every* WebSocket in the cluster—including non-user-facing WebSockets used solely for internal machine-to-machine data transfer between backend microservices—would create pointless synthetic frontend services, widen the edge attack surface (`snet-frontend`), and violate least-privilege private-subnet isolation ([ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)).

At the same time, any WebSocket governance policy must integrate seamlessly with PrincessPink's established architectural invariants:
- **Go 1.27+ as Sole Programming Language ([ADR-0011](ADR-0011-go-as-sole-programming-language.md)):** Pure-Go (`CGO_ENABLED=0`) servers, clients, server-rendered HTML/HTMX, and zero-build progressive enhancement—no Node.js/TypeScript SPA build chains.
- **Strict 6-Page Public Allow-List & Default-Deny Login Wall ([ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)):** Zero unauthenticated public WebSockets; every user-facing `wss://` connection requires authentication and explicit RBAC permissions.
- **Private Subnet Isolation & End-to-End Encryption ([ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)):** Mandatory TLS 1.3 / mTLS on every external and cloud-internal WebSocket hop, with backend microservices never accepting direct internet connections.
- **Immediate Session Revocation ([ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md)) & Eco Modus Scale-to-Zero ([ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)):** Instant termination on ban/revocation, login-wall-before-wake anti-Denial-of-Wallet protection, active-connection scale-down guards, and clean `SIGTERM` graceful drain.

We therefore codify **ADR-0022** establishing a strict binary classification and ownership contract for all WebSockets in PrincessPink.

---

## Decision

Every WebSocket endpoint and connection in PrincessPink **must** be explicitly classified into **one of two mutually exclusive classes**—documented in `docs/api/`, the owning service's `README.md`, and the C4 architecture blueprint (`docs/architecture/c4-model.md`):

1. **Class A — User-Facing WebSockets (`USER_FACING`):** **Every user-facing WebSocket MUST have a paired Go + Gin website/UI microservice counterpart** that terminates the browser `wss://` connection behind the authenticated edge and presents the live results in a web page with a complete, accessible browser UI/UX experience. **Zero headless or orphan user-facing WebSockets are permitted.**
2. **Class B — Non-User-Facing Internal Data-Transfer WebSockets (`INTERNAL_DATA_TRANSFER`):** **Non-user-facing WebSockets used strictly for internal service-to-service data transfer DO NOT need a website service counterpart.** Instead, **the asking (calling/consuming) microservice itself handles the WebSocket lifecycle directly** inside private subnets over mandatory mTLS (`wss://` TLS 1.3).

---

### 1. Binary Classification Matrix & Decision Flow

| Dimension | Class A: User-Facing (`USER_FACING`) | Class B: Internal Data Transfer (`INTERNAL_DATA_TRANSFER`) |
| :--- | :--- | :--- |
| **Consumer / Audience** | Human end-users (`PLAYER`, `GAME_MASTER`, `SCIENTIST`, or `SYSTEM_ADMIN`) using a standard web browser. | Another PrincessPink microservice (machine-to-machine internal data transfer only; never a browser or end-user). |
| **Website / UI Service Counterpart** | **Strictly Mandatory (1:1 paired Go + Gin `frontend-*` service).** Must render live streamed results inside an authenticated webpage with full UI/UX. | **Explicitly Exempt (Forbidden to add dummy UI).** No website service, HTML page, or edge route is created. |
| **Who Deals With the WebSocket** | Terminated and bridged by the paired Go + Gin website/UI microservice (`frontend-*`), which translates to internal mTLS gRPC / NATS JetStream backends. | **The asking (consuming) microservice** dials and manages the WebSocket client directly; the serving backend microservice exposes a private internal mTLS WebSocket listener. |
| **Network Placement (`ADR-0012`)** | Browser → Azure Front Door / `snet-ingress` → `snet-frontend` (`frontend-gateway` + paired `frontend-*`), **or** Private VPN/ILB → `snet-sysadmin` (`frontend-sysadmin`). Backend subnets (`snet-chat`, `snet-simulation`, etc.) **never** accept direct browser `wss://`. | Strictly inside private VNet subnets (`snet-*`) permitted by explicit Azure NSGs & default-deny `NetworkPolicy`; **zero route** from public Azure Front Door, `snet-ingress`, or `frontend-gateway`. |
| **Authentication & Transport Security** | Default-deny login wall (`ADR-0013`), Ed25519 JWT / `HttpOnly; Secure; SameSite=Strict` cookie (never `?token=` in URL), exact same-origin `Origin` header check (anti-CSWSH), explicit RBAC + synchronous `user-admin` check, TLS 1.3 `wss://`, immediate close on `user.session.revoked` / `user.banned`. | Mandatory **mTLS (`wss://` TLS 1.3)** via SPIFFE / `cert-manager` workload identities (cloud fail-fast in `libs/config`, rejecting plaintext `ws://` outside `ENVIRONMENT=local`), peer SAN authorization; zero browser session cookies. |
| **Documentation & Metrics Tag** | `ws_class="user_facing"` in Prometheus metrics (`ADR-0004`); paired webpage route family + RBAC roles documented in `docs/api/` & service `README.md` (`ADR-0014`). | `ws_class="internal_data_transfer"` in Prometheus metrics (`ADR-0004`); asking/serving service pair, framing schema & `NetworkPolicy` documented in `docs/api/` & service `README.md` (`ADR-0014`). |

```mermaid
flowchart TD
    Start([Proposed WebSocket Stream]) --> Q1{Is this WebSocket<br/>user-facing / consumed<br/>by a human user?}

    Q1 -->|Yes: USER_FACING| A1[Must pair 1:1 with a Go + Gin<br/>website/UI microservice counterpart<br/>frontend-* in snet-frontend or snet-sysadmin]
    A1 --> A2[Enforce Login Wall, RBAC, Origin Check,<br/>Zero Token-in-URL & Immediate Revocation<br/>ADR-0010 / ADR-0013]
    A2 --> A3[Render Live Results in Browser UI/UX<br/>HTML/HTMX + ARIA + Zero-Violence/Nudity<br/>+ Eco Modus Wake/Drain ADR-0011 / ADR-0018]
    A3 --> A4[Bridge Internally to Backend Services<br/>via mTLS gRPC & NATS JetStream ADR-0012]

    Q1 -->|No: INTERNAL_DATA_TRANSFER| B1{Does standard mTLS gRPC<br/>or NATS JetStream suffice?<br/>ADR-0005 / ADR-0012}
    B1 -->|Yes - Preferred Default| B2[Use mTLS gRPC Streaming or<br/>TLS/mTLS NATS JetStream instead]
    B1 -->|No - Internal WS Needed| B3[NO Website Service Counterpart Needed]
    B3 --> B4[Asking Microservice Handles WebSocket Directly:<br/>Private-Subnet mTLS wss://, Bounded Buffers,<br/>Backoff Reconnect, OTel/slog & SIGTERM Drain]
```

---

### 2. Class A — Mandatory Website/UI Counterpart Registry (User-Facing WebSockets)

Every user-facing WebSocket in PrincessPink—present or future—must map cleanly to its owning Go + Gin website/UI microservice so every role enjoys PrincessPink seamlessly in a browser:

| Domain / Stream | User-Facing WebSocket Endpoint (`wss://`) | Mandatory Paired Website / UI Service Counterpart | Paired Browser UI/UX Routes & Experience | Allowed Roles (Behind Login Wall) | Backend Services Bridged (Internal mTLS) |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **Real-Time RPG Chat** *(Phase 2, [ADR-0002](ADR-0002-world-chat-microservices-and-server-selection.md))* | `wss://<host>/chat/ws` *(single multiplexed socket for World, Group & 1-to-1 DM streams)* | **`frontend-chat`** (`services/frontend-chat/`, `snet-frontend`, Eco Tier 3) | `/chat`, `/chat/*` — Complete RPG Chat Workspace: WoW-style World Chat Server Selector (`/servers`), channel tabs, cursor-paginated history, slash commands (`/world`, `/1`, `/group`, `/whisper`), non-explicit tabletop roll/event cards, mute/block/report & GM moderation controls, live reconnect & Eco Modus wake status banners, and global legal footer. | `PLAYER`, `GAME_MASTER` *(strictly denied for `SCIENTIST`, `SYSTEM_ADMIN` & unauthenticated)* | `chat-service`, `chat-world-registry` (`snet-chat`), `user-admin` (`snet-user-admin`) |
| **Live Character Sheets, Lineage, Transfers & Progression** *(Optional live push, Phase 2+)* | `wss://<host>/sheets/ws` *(if/when real-time push is enabled alongside HTTPS/HTMX)* | **`frontend-sheets`** (`services/frontend-sheets/`, `snet-frontend`, Eco Tier 2) | `/sheets/*`, `/sheets/:id`, `/sheets/lineage*`, `/sheets/transfers*`, `/sheets/progression*` — Live Group `sim-clock` header updates, automatic Character Sheet / Desire Points / clinical attribute invalidation refreshes, incoming transfer & child-ownership alerts, and Fog-safe XP/level notifications rendered directly in the parchment sheet UI. | `PLAYER`, `GAME_MASTER` *(own roster only; `SCIENTIST` & `SYSTEM_ADMIN` denied)* | `sheet-aggregator`, `character-registry`, `gamification-service` (`snet-character-sheet`), `sim-clock` (`snet-simulation`) |
| **Game Master Live Campaign Console** *(Optional live push, Phase 2+)* | `wss://<host>/gm/ws` *(if/when real-time push is enabled alongside HTTPS/HTMX)* | **`frontend-gm`** (`services/frontend-gm/`, `snet-frontend`, Eco Tier 2) | `/gm/*`, `/gm/groups/:id/*` — Real-time `sim-clock` tick ticker, live encounter / reproduction pipeline status, supervisory obstetric & Group alerts, and incoming peer GM promotion notifications rendered directly in the GM Dashboard. | `GAME_MASTER` *(scoped strictly to managed Group `G`; `PLAYER`, `SCIENTIST`, `SYSTEM_ADMIN` denied)* | `sim-clock`, `sim-roleplay`, `character-registry`, `gamification-service`, `user-admin` |
| **Scientific Observatory Freshness & Catch-Up** *(Optional live push, Phase 4+)* | `wss://<host>/science/ws` *(if/when real-time push is enabled alongside HTTPS/HTMX)* | **`frontend-science`** (`services/frontend-science/`, `snet-frontend`, Eco Tier 1) | `/science/*` — Live `stats-ingestor` Eco Modus backlog catch-up progress bar and `stats.snapshot.refreshed` freshness indicators rendered in the Research Observatory shell. **Strictly k-anonymized (`k >= 10`) aggregate metadata only**—never streaming individual character or event records. | `SCIENTIST` **only** *(`PLAYER`, `GAME_MASTER`, `SYSTEM_ADMIN` denied)* | `stats-aggregator` (`snet-statistics`), `user-admin` |
| **Private Technical SysAdmin Live Ops** *(Optional live push, Phase 5+)* | `wss://<private-admin-host>/admin/system/ws` *(strictly Private ILB; `404` on public edge)* | **`frontend-sysadmin`** (`services/frontend-sysadmin/`, `snet-sysadmin`, Private Only) | `/admin/system/*` — Live `sysadmin.action_executions` job state (`QUEUED → RUNNING → SUCCEEDED/FAILED`), live Eco Modus tier readiness transitions, and sanitized structured log stream inside the Private Operations Console. | MFA-verified **`SYSTEM_ADMIN` only** over VPN/ExpressRoute/Bastion *(zero public route)* | `sysadmin-service` (`snet-sysadmin`), `user-admin`, `eco-orchestrator` |
| **6 Public Webpages & Static Portal** (`frontend-gateway`, `frontend-website`) | **NONE — Public WebSockets Strictly Forbidden** | `frontend-gateway` + `frontend-website` (`snet-frontend`, Eco Tier 0) | The **6 public webpages** (`/`, `/imprint`, `/privacy`, `/auth/sign-in`, `/auth/sign-up`, `/auth/password-reset`) use strictly HTTPS HTML/forms and **never** initiate WebSockets. Authenticated `/portal/*` uses cached snapshots over HTTPS/HTMX (`website.service_result_snapshots`), and `/eco/status` uses lightweight HTMX polling (`hx-trigger="every 2s"`) + `<noscript>` refresh fallback. | 6 public pages unauthenticated; `/portal/*` & `/pages/:slug` behind login wall + RBAC | `website-service` (`snet-website`), `user-admin`, `eco-orchestrator` |

**Standing Rule for Future Microservices:** Any future feature introducing a user-facing WebSocket **must** either terminate and render it inside an existing domain `frontend-*` microservice above, or introduce a dedicated independently versioned Go + Gin `frontend-<domain>` website microservice in `snet-frontend` (or `snet-sysadmin` for private operator tools) in the **same delivery phase / pull request**. PRs introducing a backend-only or UI-less user-facing WebSocket must be rejected at architecture and code review.

---

### 3. Browser-First Enjoyability & Pure-Go UI/UX Requirements (`USER_FACING`)

To guarantee that every user enjoys PrincessPink comfortably in a modern desktop or mobile browser while honoring [ADR-0011](ADR-0011-go-as-sole-programming-language.md) (Go as sole programming language):

1. **Go-Native Server-Rendered UI + Declarative Progressive Enhancement:**
   - Paired website services render full pages and live update fragments server-side in Go (`html/template` or `templ`) via **Gin**.
   - Browser WebSocket binding uses declarative **HTMX WebSocket extension** (`ws-connect`, `ws-send`, out-of-band HTML fragment swaps) or minimal, self-hosted, versioned, zero-build progressive-enhancement scripts served exclusively from same-origin `/static/*`—preserving **zero Node.js/TypeScript SPA build chains** and **zero third-party CDN scripts**.
   - Content Security Policy (CSP) strictly enforces `default-src 'self'; script-src 'self'; connect-src 'self' wss://<origin>` with **zero `unsafe-inline` scripts**.
2. **Cohesive, Accessible & Responsive Browser UX (WCAG 2.1 AA):**
   - Live streamed panels use semantic ARIA live regions (`role="log"` with `aria-live="polite"` for chat timelines; `role="status"` for clock ticks, job progress, and connection banners), full keyboard accessibility, responsive layouts across desktop and mobile viewports, colorblind-safe connection indicators, and PrincessPink's shared design system + persistent legal footer (`/imprint`, `/privacy`).
3. **Clear Connection States, Graceful Reconnection & Fallback:**
   - Every paired webpage surfaces clear, non-technical human-readable states (`Connected`, `Waking service...`, `Reconnecting...`, `Session expired — Sign in again`) without ever leaking pod IPs, stack traces, or internal cluster errors.
   - Browser clients perform a lightweight same-origin HTTP preflight (`GET /eco/status?tier=<tier>`) before dialing `new WebSocket(...)` (and on unexpected `1006` disconnects, since the browser `WebSocket` API does not expose HTTP status codes or `Retry-After` headers on failed upgrades) to handle `401`/`403` sign-in redirects and `503` + `Retry-After` Eco Modus wake progress cleanly; implement **capped exponential backoff with jitter** on transient drops or `CloseGoingAway (1001)` rolling restarts/Eco drains; refresh session cookies proactively before access-JWT expiry on long-lived sockets; and **immediately stop reconnecting** on post-upgrade authentication/authorization close codes (`1008`/`4401`/`4403`), directing the user cleanly to `/auth/sign-in` or showing an access-revoked banner.
   - Where applicable (e.g., character sheets, history timelines, GM dashboards, observatory views), full page renders and standard HTTP/HTMX actions remain usable even before the WebSocket upgrades or during transient reconnects.
4. **Content-Policy, Privacy & Anti-Spoiler Enforcement on Every Streamed Frame:**
   - All server-rendered HTML fragments or structured payloads pushed over a user-facing WebSocket are sanitized/escaped server-side in Go (preventing DOM XSS), filtered against PrincessPink's **zero-violence, zero-nudity** policy, filtered through `GROUP.simulation_config.discovery_mode` (`REALISTIC_FOG` — never pushing subclinical conceptions, hidden traits, or `GM_SECRET` events to Players), strictly redacted for non-owned lineage nodes (`(uuid, name, date_of_birth)` only per Concept §2.12), and strictly k-anonymized (`k >= 10`) on `/science/*`.

---

### 4. Class B — Non-User-Facing Internal Data-Transfer WebSockets (`INTERNAL_DATA_TRANSFER`)

When a WebSocket is **not user-facing** and exists strictly for **internal service-to-service data transfer**, PrincessPink enforces the following rules:

1. **Explicit Exemption From Website/UI Counterparts:**
   - Internal data-transfer WebSockets **do not** have a paired website service, browser page, or HTML UI. Contributors must **never** wrap an internal service-to-service WebSocket in a dummy `frontend-*` service or expose it on `snet-ingress` / Azure Front Door.
2. **Internal Transport Hierarchy ([ADR-0005](ADR-0005-shared-grpc-protobuf-contracts.md), [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)):**
   - PrincessPink's **default / preferred** internal inter-service transports remain **mTLS gRPC / Protocol Buffers** (`libs/proto`, including bidirectional gRPC streaming for synchronous internal RPCs) and **TLS 1.3 / mTLS NATS JetStream** (`snet-messaging`, for durable asynchronous pub/sub and Eco Modus backlog buffering).
   - Non-user-facing internal WebSockets are reserved for internal data-transfer scenarios where RFC 6455 framing is genuinely advantageous or required (for example, internal binary/framed bulk stream transfer, NATS-over-WebSocket internal adapter/bridge links, or internal control-plane streaming protocols).
3. **Direct Ownership Contract for the Asking (Consuming) Microservice:**
   Because there is no intermediary website/UI service, **the asking (calling/consuming) microservice itself is fully responsible for managing the internal WebSocket connection**, paired with the serving microservice's private internal listener:
   - **Private-Subnet Placement & Mandatory mTLS (`ADR-0012`):** The internal WebSocket server binds strictly to a private cluster listener inside its own namespace subnet (`snet-*`), permitted solely by explicit Azure NSG and default-deny Kubernetes `NetworkPolicy` allow-lists from the asking microservice's subnet/pod. All cloud traffic (`dev`, `staging`, `prod`) **must** use **`wss://` over mTLS (TLS 1.3)** with workload client certificates (SPIFFE / `cert-manager`); `libs/config` fails fast on startup if plaintext `ws://` is configured outside explicit `ENVIRONMENT=local` dev/test mode.
   - **Peer Identity & Authorization:** Mutual TLS peer certificate / SPIFFE SAN verification (and scoped internal authorization checks where applicable) replaces browser cookies/CSRF; internal WebSockets never accept browser session cookies.
   - **Typed Versioned Payloads & Traceability (`ADR-0005`, `ADR-0007`):** Internal streams exchange strongly typed, versioned schemas—preferring binary Protobuf messages defined in `libs/proto` (or versioned schemas documented in `docs/api/`)—propagating `correlation_id` (UUIDv7), `service_version`, and W3C Trace Context (`traceparent` / `tracestate`) via handshake headers and/or message envelopes.
   - **Full Client Lifecycle Resilience Inside the Asking Microservice:**
     - Pass `context.Context` explicitly for cancellation and handshake/read/write deadlines (never store `context.Context` inside structs).
     - Enforce explicit inbound frame size caps (`SetReadLimit`), bounded send/receive queues, and explicit backpressure handling (no unbounded goroutines or memory growth).
     - Implement ping/pong keepalive heartbeats, dead-peer detection, and **capped exponential backoff with jitter** on reconnect.
     - Ensure idempotent handling of redelivered chunks/messages across reconnects (using UUIDv7 message IDs or monotonic sequence offsets).
     - Handle `SIGTERM` cleanly (`ADR-0018`): flush in-flight transfers/checkpoints, transmit RFC 6455 `CloseNormalClosure (1000)` or `CloseGoingAway (1001)`, and close underlying sockets cleanly within `ECO_MODE_SHUTDOWN_GRACE_PERIOD`.

---

### 5. Security, Revocation, Eco Modus & End-to-End Flows

#### Security & Eco Modus Guardrails Across Both Classes
- **Zero Tokens in Query Strings (`USER_FACING`):** Browser WebSocket upgrades authenticate exclusively via `HttpOnly; Secure; SameSite=Strict` session cookies (validated by `frontend-gateway` + `user-admin`)—never `?token=<jwt>` query strings that leak into access logs, proxy logs, or browser history.
- **Anti-CSWSH Origin Validation (`USER_FACING`):** Both `frontend-gateway` and the paired `frontend-*` service validate the HTTP `Origin` header against an explicit exact-match allow-list before completing the RFC 6455 `101 Switching Protocols` upgrade.
- **Immediate Revocation (`ADR-0010`):** Every `frontend-*` microservice terminating user-facing `wss://` sockets subscribes to `user.session.revoked`, `user.banned`, and `user.gm_role.revoked` on NATS JetStream and immediately closes affected sockets (`1008 Policy Violation` / `4401`) without waiting for short-lived Ed25519 JWT expiration.
- **Eco Modus Compatibility (`ADR-0018`):**
  - Unauthenticated or wrong-role `Upgrade: websocket` requests receive `401` / `403` at `frontend-gateway` **before** any Eco Modus lookup—never waking sleeping tiers (anti-Denial-of-Wallet).
  - Authorized browser WebSocket upgrades targeting a sleeping tier receive `503 Service Unavailable` + `Retry-After: 3` + `X-PrincessPink-Eco-State: waking`, and the paired website UI automatically displays the wake-up banner and reconnects once `/eco/status` reports `READY`.
  - User-facing WebSocket services export `princesspink_<domain>_ws_active_connections{ws_class="user_facing"}` so `eco-orchestrator` never scales a tier down to `0` while active user sessions remain connected, and both Class A and Class B WebSockets send `CloseGoingAway (1001)` during `SIGTERM` graceful drain.

#### Dual-Path End-to-End Architecture Flow

```mermaid
sequenceDiagram
    participant Browser as User Browser (Authenticated)
    participant GW as frontend-gateway (snet-frontend)
    participant UI as Paired Website Service (e.g., frontend-chat, snet-frontend)
    participant UA as user-admin (snet-user-admin)
    participant Backend as Backend Domain Service (e.g., chat-service, snet-chat)
    participant Asker as Asking Microservice (Private Subnet snet-A)
    participant Target as Internal WS Target Service (Private Subnet snet-B)

    Note over Browser,Backend: Path A — Class A: User-Facing WebSocket (Mandatory Paired Website/UI Service Counterpart)
    Browser->>GW: GET /chat (HTTPS TLS 1.3 + HttpOnly Cookie)
    GW->>GW: Verify Login Wall, Ed25519 JWT, Revocation Cache & Role (PLAYER/GM)
    GW->>UI: Forward GET /chat (mTLS)
    UI-->>Browser: Server-rendered RPG Chat HTML + HTMX ws-connect="/chat/ws" (Strict CSP, Cache-Control: private, no-store)

    Browser->>GW: GET /chat/ws (Upgrade: websocket, wss:// TLS 1.3, Cookie, Origin)
    GW->>GW: Verify Auth, RBAC, Origin Allow-List (Anti-CSWSH) & Eco Tier Readiness
    GW->>UI: Proxy Authenticated Upgrade (TLS 1.3 / mTLS)
    UI->>UA: Synchronously verify role/channel membership (mTLS gRPC)
    UA-->>UI: Authorized
    UI-->>Browser: 101 Switching Protocols (Single Multiplexed User-Facing wss://)
    UI->>Backend: Open internal mTLS gRPC stream (never direct Browser -> Backend WS)
    Backend-->>UI: Real-time domain events / messages
    UI-->>Browser: Sanitized live HTML/event frame rendered inside browser UI/UX

    Note over Asker,Target: Path B — Class B: Internal Data-Transfer WebSocket (No Website Counterpart — Asking Service Handles Directly)
    Asker->>Target: Dial wss://target.ns.svc:8443/internal/ws (Private Subnets Only, Mandatory mTLS TLS 1.3 + SPIFFE SAN)
    Target->>Target: Verify Peer mTLS Cert SAN & NetworkPolicy (Zero snet-ingress / Browser Route)
    Target-->>Asker: 101 Switching Protocols (Internal Framed Data Stream)
    Asker<-->Target: Versioned binary/Protobuf frames + W3C traceparent + UUIDv7 correlation_id + ping/pong + bounded buffers
    Note over Asker,Target: On SIGTERM or network fault: Asking microservice handles CloseGoingAway (1001), idempotent resume & jittered backoff reconnect
```

---

### 6. Pure-Go Implementation, Config, Observability & Contract Hygiene

- **Pure-Go Library Discipline (`ADR-0011`):** Both user-facing website counterparts (`frontend-*`) and internal asking/serving microservices standardize on **`github.com/coder/websocket`** (`CGO_ENABLED=0`, idiomatic `context.Context` support, zero CGo dependencies) so static `distroless/static` builds and timeout/cancellation handling stay uniform across the entire workspace.
- **Configuration Fail-Fast (`libs/config`, [ADR-0006](ADR-0006-shared-configuration-library.md)):** Standardized `WebSocketConfig` block configuring `AllowedOrigins` (for `USER_FACING`), `MaxMessageBytes`, `ReadTimeout`, `WriteTimeout`, `PingInterval`, `MaxConnectionsPerUser`, and `TLSConfig`—failing fast in `dev`/`staging`/`prod` if `ws://` (plaintext) or wildcard `*` `AllowedOrigins` is supplied.
- **Structured Logging (`libs/logging`, [ADR-0003](ADR-0003-shared-logging-library.md)):** Log connection open/close codes, duration, `ws_class`, `correlation_id`, `service_version`, and non-PII `user_uuid` (for `USER_FACING`) or peer service identity (for `INTERNAL_DATA_TRANSFER`)—**never** logging raw chat bodies, payload secrets, cookies, or tokens.
- **Low-Cardinality Metrics & Tracing (`libs/telemetry`, [ADR-0004](ADR-0004-shared-opentelemetry-observability.md)):**
  - Propagate W3C `traceparent`/`tracestate` on handshakes and per-message spans/links.
  - Export standardized low-cardinality Prometheus metrics (`princesspink_<domain>_ws_active_connections{ws_class}`, `princesspink_<domain>_ws_messages_total{ws_class,direction}`, `princesspink_<domain>_ws_errors_total{ws_class,reason}`, `princesspink_<domain>_ws_close_codes_total{ws_class,code}`), **strictly forbidding** unbounded labels (`user_uuid`, `character_uuid`, `group_id`, `connection_id`).
- **Compulsory Documentation (`ADR-0014`, `#49`, `#50`):** Every service implementing or consuming a WebSocket must document its `ws_class`, paired website routes (for `USER_FACING`) or asking/serving ownership and framing contract (for `INTERNAL_DATA_TRANSFER`) in `docs/api/`, `docs/architecture/c4-model.md`, and `services/<service>/README.md`.

---

## Options Considered

| Option | Description | Evaluation |
| :--- | :--- | :--- |
| **1. Binary Classification — Mandatory Go + Gin Website/UI Counterpart for All `USER_FACING` WebSockets; Direct Asking-Service Handling for `INTERNAL_DATA_TRANSFER` WebSockets** | Require every user-facing WebSocket to pair 1:1 with a browser-ready Go + Gin `frontend-*` service rendering live results with full UI/UX, while explicitly exempting non-user-facing internal data-transfer WebSockets and assigning full lifecycle ownership directly to the asking microservice over private mTLS. | **Selected.** Guarantees every human user can enjoy all of PrincessPink purely in a web browser, eliminates orphan/headless user-facing WebSockets, avoids synthetic dummy websites for internal machine-to-machine transfers, and integrates cleanly with `ADR-0010`–`ADR-0018`. |
| **2. Blanket Website Counterpart Required for ALL WebSockets (Including Internal Service-to-Service Streams)** | Mandate a paired `frontend-*` website service even for non-user-facing internal data-transfer WebSockets. | **Rejected.** Creates useless synthetic web services with no human audience, wastes AKS pod/memory resources, needlessly expands `snet-frontend` exposure and NSG allow-lists, and complicates internal service-to-service data pipelines. |
| **3. Allow Headless / API-Only User-Facing WebSockets Without a Website Service** | Let backend or edge services expose raw JSON `wss://` streams to users without a paired Go + Gin browser UI/UX. | **Rejected.** Directly violates PrincessPink's goal that all users can enjoy the platform with their browser, fragments auth/revocation/content-policy enforcement, and degrades accessibility and UX. |
| **4. Separate Node.js / TypeScript SPA WebSocket Frontend** | Build a React/TypeScript SPA to consume user-facing WebSockets while keeping Go microservices purely headless. | **Rejected.** Violates [ADR-0011](ADR-0011-go-as-sole-programming-language.md) (Go as sole programming language), introduces a second runtime/toolchain/CVE surface, and duplicates routing, auth, and templates already handled cleanly by Go + Gin + HTMX. |
| **5. Prohibit All Internal WebSockets Entirely** | Ban internal data-transfer WebSockets in all circumstances, allowing only gRPC and NATS. | **Rejected.** While mTLS gRPC and NATS JetStream remain the preferred defaults for internal communication, an absolute ban is unnecessarily rigid when a specialized internal streaming or protocol-adapter use case legitimately uses a private mTLS WebSocket handled directly by the asking microservice. |

---

## Rationale & Alignment with PrincessPink Requirements

1. **Universal Browser Enjoyment (`#74`, `docs/Concept.md` §1.2 & §4.1):**
   Guaranteeing a paired Go + Gin website/UI counterpart for every user-facing WebSocket ensures that Players (chat, live sheets, lineage, transfers, progression), Game Masters (campaign clocks, role-play triggers, moderation), Biology Scientists (Research Observatory), and System Administrators (Private Operations Console) never need external clients or raw API tools to experience any real-time capability.
2. **Pragmatic Microservice Autonomy for Internal Transfers (`#74`, `ADR-0005`, `ADR-0012`):**
   Exempting non-user-facing internal data-transfer WebSockets and making the asking microservice responsible for the connection avoids artificial UI scaffolding, preserves strict private-subnet isolation (`snet-*`), and keeps internal streaming self-contained, resilient, and encrypted end to end.
3. **Full Cohesion With Existing Platform ADRs (`ADR-0002`–`ADR-0018`):**
   Reinforces `frontend-chat` as the canonical Phase 2 user-facing WebSocket counterpart (`ADR-0002`), preserves the zero-public-WebSocket 6-page allow-list (`ADR-0013`), stays 100% pure Go (`ADR-0011`), enforces immediate ban/revocation close propagation (`ADR-0010`), maintains end-to-end TLS 1.3 / mTLS (`ADR-0012`), and ensures Eco Modus scale-to-zero safety and clean `SIGTERM` draining (`ADR-0018`).

---

## Consequences

### Positive
- **Zero Orphan User-Facing WebSockets:** Every user-facing real-time stream is delivered with a first-class, accessible, browser-native UI/UX adhering to PrincessPink's zero-violence/zero-nudity and `REALISTIC_FOG` rules.
- **Clean Separation Between Edge UX and Internal Plumbing:** Backend services (`chat-service`, `sim-*`, `stats-*`) never deal with browser cookies, CSWSH origins, or HTML rendering, while internal machine-to-machine WebSockets never pollute `snet-frontend` with unnecessary website wrappers.
- **Uniform Security & Observability Across All WebSockets:** Both `USER_FACING` and `INTERNAL_DATA_TRANSFER` streams obey fail-fast TLS 1.3 / mTLS (`libs/config`), structured non-PII logging (`libs/logging`), low-cardinality Prometheus metrics (`libs/telemetry`), and clean `SIGTERM` Eco Modus drains (`ADR-0018`).
- **Clear Contract-First Blueprint for `#49` and `#50`:** Directly unblocks C4 container modeling (`docs/architecture/c4-model.md`) and API contract documentation (`docs/api/README.md`) with unambiguous WebSocket ownership rules.

### Trade-offs & Operational Notes
- **Paired Delivery Discipline for New User-Facing Streams:** Adding a new user-facing WebSocket requires shipping its browser UI/UX in the paired Go + Gin `frontend-*` microservice at the same time (including ARIA live regions, reconnect UX, CSWSH `Origin` validation, revocation handling, and Eco Modus `503`/`1001` support).
- **Client Resilience Discipline Inside Asking Microservices:** When a microservice uses an internal data-transfer WebSocket instead of standard gRPC/NATS, that asking microservice must implement full connection-lifecycle discipline (mTLS cert loading, ping/pong keepalive, bounded buffers, jittered reconnect, idempotency, and graceful `SIGTERM` drain) rather than relying on gRPC's built-in channel manager—hence mTLS gRPC and NATS JetStream remain the recommended default whenever they fit equally well.
- **Stage 8 Verification & Code-Review Gate:** Stage 8 `setup-verify` ([ADR-0017](ADR-0017-system-setup-and-bootstrap-process.md)) and PR reviews ([`CONTRIBUTING.md`](../../CONTRIBUTING.md), [`AGENTS.md`](../../AGENTS.md)) must verify that unauthenticated WebSocket upgrades are rejected (`401`), every `USER_FACING` WebSocket maps to an authenticated `frontend-*` webpage, and zero `INTERNAL_DATA_TRANSFER` WebSockets are exposed through `snet-ingress` or public Azure Front Door.
