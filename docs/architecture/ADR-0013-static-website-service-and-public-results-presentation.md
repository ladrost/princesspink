# ADR-0013: Built-In Static Website Service (`frontend-website` & `website-service`), Strict 6-Page Public Surface, System Admin Editorial Portal & Authenticated Service Results Presentation

- **Status:** Accepted *(Amended 2026-11-30 — Strict 6-Page Public Webpage Allow-List [#77](https://github.com/ladrost/princesspink/issues/77) & Scientific Research Observatory Login Wall Alignment [#73](https://github.com/ladrost/princesspink/issues/73))*
- **Date:** 2026-11-27
- **Amended:** 2026-11-30
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/Concept.md`](../Concept.md), [`docs/ROADMAP.md`](../ROADMAP.md), [`README.md`](../../README.md), [`AGENTS.md`](../../AGENTS.md), [`SECURITY.md`](../../SECURITY.md), [`CONTRIBUTING.md`](../../CONTRIBUTING.md), [`ADR-0001`](ADR-0001-minimum-postgresql-version.md), [`ADR-0002`](ADR-0002-world-chat-microservices-and-server-selection.md), [`ADR-0003`](ADR-0003-shared-logging-library.md), [`ADR-0004`](ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0006`](ADR-0006-shared-configuration-library.md), [`ADR-0007`](ADR-0007-shared-uuid-utilities.md), [`ADR-0010`](ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0011`](ADR-0011-go-as-sole-programming-language.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0015`](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)

---

## Context

Every PrincessPink deployment requires a reliable, legally compliant, strictly minimal public entry surface paired with an authenticated, role-gated web experience—without introducing third-party CMS tools:

1. **Strict 6-Page Public Webpage Allow-List (Default-Deny Login Wall Everywhere Else):** To minimize unauthenticated attack surface, prevent unauthenticated scraping or data leakage, and enforce explicit role-based visibility across all microservice outputs, **only six (6) webpages** in the entire PrincessPink platform may be accessed publicly without logging in:
   1. **Landing Page** (`/`)
   2. **Imprint** (`/imprint` — statutory operator identification / *Impressum*)
   3. **Privacy Policy** (`/privacy` — GDPR/data-protection disclosures)
   4. **Sign In** (`/auth/sign-in`)
   5. **SignUp** (`/auth/sign-up`)
   6. **Password Reset** (`/auth/password-reset`)

   **Every other webpage produced by any microservice is strictly non-public, sits behind a login wall, and requires specific role permissions.** A **System Admin (`SYSTEM_ADMIN`)** must be able to edit, preview, version, publish, and roll back the three editable public pages (**Landing Page**, **Imprint**, **Privacy Policy**) directly inside PrincessPink without redeploying containers or manually editing HTML files in Git.
2. **Native Presentation of Authenticated Service Results Without Third-Party CMS / Website Generators:** Inside the authenticated application, PrincessPink produces rich scientific and community results across its microservices—such as live **World Chat Server** directory status and population bands (`chat-world-registry`), **anonymized population and Mendelian blood-type / longevity statistics** (`character-registry` & `sim-clock`), **opted-in community Dynasty Almanacs and Lineage Chronicles** (`gamification-service` & `portrait-renderer`), global **Genetic Discovery Codex** unlock distributions, sanitized platform status, and optional custom informational pages (rules, safety guide, FAQ). Relying on a third-party website generator or CMS such as **Ghost** (Node.js), **WordPress** (PHP/MySQL), **Drupal** (PHP), or an external static-site generator pipeline would violate PrincessPink's Go-only policy ([ADR-0011](ADR-0011-go-as-sole-programming-language.md)), introduce a high-CVE plugin ecosystem, duplicate authentication and RBAC, and require brittle synchronization scripts to render live results from internal gRPC microservices.
3. **Strict RBAC & Network-Security Alignment:** [ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md) enforces `PLAYER`, `GAME_MASTER`, `SYSTEM_ADMIN`, and `SCIENTIST` roles with strict separation of duties—neither `PLAYER`, `GAME_MASTER`, nor `SCIENTIST` may edit platform-wide legal documents or the Landing Page, while every authenticated microservice webpage (including the dedicated `SCIENTIST`-only Research Observatory `/science/*` per [ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)) must enforce explicit role permissions. Meanwhile, [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md) prohibits `frontend` pods (`snet-frontend`) from connecting directly to PostgreSQL (`snet-postgresql`) and requires strict 1:1 namespace-to-private-subnet isolation with mandatory TLS 1.3 / mTLS across all cloud communication.

We therefore establish a first-class, pure-Go **Static Website Service** and **strict 6-page public allow-list** integrated seamlessly with `frontend-gateway`, `user-admin` (`SYSTEM_ADMIN` & per-route RBAC), PostgreSQL 18+, NATS JetStream, and PrincessPink's internal gRPC microservices.

---

## Decision

PrincessPink implements a **built-in, pure-Go Static Website Service** decomposed along the platform's established micro-frontend / backend security boundary—**`frontend-website`** (`frontend` namespace / `snet-frontend`) and **`website-service`** (`website` namespace / `snet-website`)—backed by a dedicated **`website.*` schema in PostgreSQL 18+** ([ADR-0001](ADR-0001-minimum-postgresql-version.md)), governed by a **strict 6-page public webpage allow-list and default-deny login wall** at `frontend-gateway` + backend microservices ([ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md)), managed exclusively by an MFA-verified **`SYSTEM_ADMIN`**, and rendering authenticated role-gated microservice results natively in Go with **zero dependency on Ghost, WordPress, Drupal, or any other third-party website generator**.

### 1. Strict 6-Page Public Webpage Allow-List & Default-Deny Login Wall

PrincessPink enforces a **default-deny authentication boundary** across the entire web edge (`frontend-gateway`) and every downstream microservice. **Only the exact six webpages below are publicly accessible without authentication—zero other webpages or microservice outputs may be accessed by an unauthenticated visitor:**

| Webpage / Route Family | Producing Microservice(s) | Access Policy | Required Authentication & Role Permission |
| :--- | :--- | :--- | :--- |
| **1. Landing Page** (`/`) | `frontend-website` + `website-service` | **Public (1/6)** | None. Strictly static `SYSTEM_ADMIN`-authored editorial content (vision, zero-violence/zero-nudity overview, announcements, calls to action linking to Sign In / SignUp / Password Reset, and legal footer). **Zero live or cached microservice result widgets.** |
| **2. Imprint** (`/imprint`) | `frontend-website` + `website-service` | **Public (2/6)** | None. Protected statutory operator disclosure (*Impressum*); linked persistently in the global footer across all public and authenticated frontends. |
| **3. Privacy Policy** (`/privacy`) | `frontend-website` + `website-service` | **Public (3/6)** | None. Protected GDPR/data-protection policy displaying published revision number and effective `published_at` timestamp; linked in the global footer and on auth forms. |
| **4. Sign In** (`/auth/sign-in`) | `frontend-gateway` + `user-admin` | **Public (4/6)** | None. Email/password authentication entry point plus TOTP/WebAuthn MFA verification step (`user-admin.AuthService`: `Login`, `VerifyMFA`). |
| **5. SignUp** (`/auth/sign-up`) | `frontend-gateway` + `user-admin` | **Public (5/6)** | None. New account self-registration (`user-admin.AuthService.Register`); unconditionally assigns `role = PLAYER` (never `GAME_MASTER`, `SYSTEM_ADMIN`, or `SCIENTIST`). |
| **6. Password Reset** (`/auth/password-reset`) | `frontend-gateway` + `user-admin` | **Public (6/6)** | None. Password recovery request and single-use `crypto/rand` token completion (`RequestPasswordReset`, `CompletePasswordReset`) with uniform anti-enumeration responses. |
| **Authenticated Custom Static Pages** (`/pages/:slug`) | `frontend-website` + `website-service` | **Login Wall + RBAC** | **Logged-in user required.** Access restricted to roles explicitly listed in `website.pages.allowed_roles` (`PLAYER`, `GAME_MASTER`, `SYSTEM_ADMIN`, `SCIENTIST`). |
| **World Chat Server Directory** (`/portal/worlds`) | `frontend-website` + `website-service` → `chat-world-registry` | **Login Wall + RBAC** | **Logged-in user required** (`PLAYER` or `GAME_MASTER` only; `SCIENTIST` denied). Denied unauthenticated. |
| **Population & Scientific Summary** (`/portal/statistics`) | `frontend-website` + `website-service` → `stats-aggregator` | **Login Wall + RBAC** | **Logged-in user required** (`PLAYER`, `GAME_MASTER`, or `SCIENTIST` — high-level anonymized population overview sourced from `stats-aggregator`; deep research datasets live at `/science/*` for `SCIENTIST` only). Denied unauthenticated. |
| **Scientific Research Observatory** (`/science/*`) | `frontend-science` → `stats-aggregator`, `stats-*` ([ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)) | **Login Wall + RBAC** | **Logged-in `SCIENTIST` only** (read-only k-anonymized biology statistics & reproducible aggregate CSV/JSON exports; `PLAYER`, `GAME_MASTER`, and `SYSTEM_ADMIN` receive `403 Forbidden` / `PermissionDenied`). Denied unauthenticated. |
| **Community Dynasty Almanacs & Genetic Codex** (`/portal/almanacs`, `/portal/codex`) | `frontend-website` + `website-service` → `gamification-service` | **Login Wall + RBAC** | **Logged-in user required** (`PLAYER` or `GAME_MASTER` only; `SCIENTIST` denied). Shows strictly opt-in Groups (`GROUP.simulation_config.community_visibility = true`, default `false`). Denied unauthenticated. |
| **Platform Status & Service Catalog** (`/portal/status`) | `frontend-website` + `website-service` | **Login Wall + RBAC** | **Logged-in user required** (`PLAYER`, `GAME_MASTER`, `SYSTEM_ADMIN`, or `SCIENTIST`; sanitized availability and semantic `VERSION` only—never pod IPs or `/metrics`). Denied unauthenticated. |
| **Character Sheets, Roster & Standalone Sim** (`/sheets/*`, `/portraits/*`) | `frontend-sheets`, `portrait-renderer` → `sheet-aggregator`, `character-registry`, `attr-*` | **Login Wall + RBAC** | **Logged-in user required** (`PLAYER` or `GAME_MASTER` with strict ownership/Group scoping; `SCIENTIST` and `SYSTEM_ADMIN` denied). |
| **Game Master Portal** (`/gm/*`) | `frontend-gm` → `user-admin`, `character-registry`, `sim-clock`, `sim-roleplay`, `sim-character-generator` | **Login Wall + RBAC** | **Logged-in `GAME_MASTER` only** (scoped to managed Group `G`; `PLAYER`, `SCIENTIST`, and `SYSTEM_ADMIN` receive `403 Forbidden` / `PermissionDenied`). |
| **Real-Time RPG Chat & WebSockets** (`/chat/*`, `wss://`) | `frontend-chat` → `chat-service`, `chat-world-registry` | **Login Wall + RBAC** | **Logged-in `PLAYER` or `GAME_MASTER` only** (Group/DM membership verified via `user-admin`; `SCIENTIST` and `SYSTEM_ADMIN` denied). |
| **Static Website Admin Portal** (`/admin/website/*`) | `frontend-website` → `website-service`, `user-admin` | **Login Wall + RBAC + MFA** | **Logged-in, MFA-verified `SYSTEM_ADMIN` only** (`PLAYER`, `GAME_MASTER`, and `SCIENTIST` receive `403 Forbidden` / `PermissionDenied`). |

#### Enforcement Mechanics (Defense in Depth)
- **Default-Deny Edge Allow-List (`frontend-gateway`):** `frontend-gateway` maintains an explicit, closed allow-list containing **only** the 6 public webpages above (plus their exact auth form `POST` endpoints and read-only bundled `/static/*` theme CSS/SVG assets required to render those 6 pages—containing zero dynamic or microservice data). Every other path—including any newly added microservice UI route—is rejected by default unless a valid, verified Ed25519 session token and required RBAC role permission are present.
- **Unauthenticated Rejection Behavior:** Unauthenticated browser page requests outside the 6-page allow-list receive an HTTP `303 See Other` / `302 Found` redirect to `/auth/sign-in` (with strict same-origin path validation on any `next` parameter to prevent open redirects), returning zero page HTML or domain metadata; unauthenticated HTMX/JSON/API/WebSocket requests receive `401 Unauthorized`. Authenticated users missing the required role permission receive `403 Forbidden` (HTTP) / `codes.PermissionDenied` (gRPC).
- **No Unauthenticated `/public/*` Routes or Public Microservice Leaks:** Legacy `/public/*` unauthenticated showcase routes are prohibited. Operational endpoints (`/healthz`, `/readyz`, `/metrics`) remain strictly on internal cluster management ports blocked at public ingress ([ADR-0004](ADR-0004-shared-opentelemetry-observability.md), [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)). Crawler controls (`/robots.txt`) disallow indexing of all authenticated prefixes (`/pages/`, `/portal/`, `/science/`, `/sheets/`, `/gm/`, `/chat/`, `/portraits/`, `/admin/`, `/api/`).

### 2. Service Decomposition & Private-Subnet Isolation ([ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md))

To keep `snet-frontend` completely isolated from `snet-postgresql` while mirroring the established `frontend-chat` + `chat-*` and `frontend-sheets` + `sheet-aggregator`/`character-registry` patterns, static website delivery, authentication edge enforcement, and content/portal management are decomposed cleanly across independently versioned Go 1.27+ microservices:

| Microservice | AKS Namespace (Private Subnet) | Responsibilities |
| :--- | :--- | :--- |
| **`frontend-gateway`** (`services/frontend-gateway/`) | `frontend` (`snet-frontend`, private / non-public) | Edge Go + **Gin** BFF enforcing the **strict 6-page public allow-list** and default-deny login wall for all other routes. Serves the 3 public authentication webpages (**Sign In** `/auth/sign-in`, **SignUp** `/auth/sign-up`, **Password Reset** `/auth/password-reset`, sharing `frontend-website`'s pure-Go design system and legal footer) via `user-admin.AuthService`, forwards the 3 public editorial/legal webpages (`/`, `/imprint`, `/privacy`) to `frontend-website`, validates Ed25519 JWTs/cookies, CSRF tokens, MFA claims, and coarse-grained role permissions, and routes authenticated requests to `frontend-website` (`/pages/:slug`, `/portal/*`, `/admin/website/*`), `frontend-science` (`/science/*`, `SCIENTIST` only per [ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)), `frontend-sheets`, `frontend-gm`, `frontend-chat`, and `portrait-renderer`. |
| **`frontend-website`** (`services/frontend-website/`) | `frontend` (`snet-frontend`, private / non-public) | Stateless Go + **Gin** renderer serving: (1) the **3 public static/editorial webpages** (`/` Landing Page, `/imprint` Imprint, `/privacy` Privacy Policy) with strong `ETag` / `Cache-Control` and strict CSP headers, (2) **authenticated, role-gated** custom static pages (`/pages/:slug`) and native **Authenticated Service Results Portal** views (`/portal/worlds`, `/portal/statistics`, `/portal/almanacs`, `/portal/codex`, `/portal/status`) using server-rendered Go templates (`html/template` / `templ`), progressive HTMX fragments, and deterministic SVG portraits (`portrait-renderer`), and (3) the authenticated, MFA-verified **`SYSTEM_ADMIN`-only editorial UI** (`/admin/website/*`). Zero direct PostgreSQL access; communicates exclusively over mTLS gRPC with `website-service` and `user-admin` (via `frontend-gateway`). |
| **`website-service`** (`services/website-service/`) | `website` (`snet-website`, private / non-public) | Authoritative Go backend microservice owning the **`website.*`** PostgreSQL 18+ schema (`sslmode=verify-full`), exposing `libs/proto/website/v1` over mandatory mTLS gRPC. Enforces the PostgreSQL `PUBLIC` lock restricting unauthenticated pages strictly to `landing`, `imprint`, and `privacy`; enforces authenticated RBAC (`allowed_roles`) synchronously via `user-admin` for `/pages/:slug` and `/portal/*`; enforces **`SYSTEM_ADMIN` + mandatory MFA** synchronously via `user-admin` for `/admin/website/*`; performs server-side Markdown compilation, allow-list HTML sanitization, and zero-violence/zero-nudity content validation; maintains append-only immutable revision history (`website.page_revisions`); publishes cache-invalidation events via transactional outbox to NATS JetStream (`snet-messaging`); and aggregates read-only, non-PII **authenticated service results** into cached `website.service_result_snapshots`. |

### 3. `SYSTEM_ADMIN` Role & Separation of Duties ([ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md))

`user-admin` enforces four platform roles (**`PLAYER | GAME_MASTER | SYSTEM_ADMIN | SCIENTIST`**) with strict least-privilege and separation-of-duties guarantees:

- **Exclusive Static Website Management:** Only authenticated users with `role == SYSTEM_ADMIN` and verified **MFA (TOTP or WebAuthn/Passkeys)** may access `/admin/website/*` or invoke editorial/publish/rollback/portal-widget configuration RPCs on `website-service`. `PLAYER`, `GAME_MASTER`, and `SCIENTIST` receive `PermissionDenied` on all administrative website endpoints.
- **Mandatory Cloud MFA & Synchronous Verification:** `REQUIRE_ADMIN_MFA` is strictly enforced (`true`) in all cloud environments (`dev`, `staging`, `prod`). Every editorial write, draft read, preview, publish, rollback, and portal showcase configuration change in `website-service` performs a **synchronous `AuthorizationService.AuthorizeAction` check against `user-admin`** (never relying solely on a cached JWT) and records immutable before/after state in `user_admin.audit_logs` (`RETURNING OLD, NEW`). Likewise, every authenticated `/pages/:slug` and `/portal/*` request verifies authentication and role permissions before returning content.
- **Strict Separation from Campaign Gameplay & Scientific Research:** Holding `SYSTEM_ADMIN` does **not** grant implicit Game Master powers inside any Group or `SCIENTIST` access to `/science/*`—a System Admin cannot read private character sheets, adjust `weight_kg`/health, trigger GM-only Role-Play Elements (`FEMALE_ORGASM`, `BROKEN_CONDOM`, etc.), read private Group Chats, or view 1-to-1 Direct Messages unless they hold explicit Player/GM membership in a specific Group (operational best practice recommends separate admin vs. gameplay accounts).
- **Safe Provisioning:** Public self-registration (`/auth/sign-up` → `AuthService.Register`) always assigns `role = PLAYER` and never allows registering as `GAME_MASTER`, `SYSTEM_ADMIN`, or `SCIENTIST`. Initial `SYSTEM_ADMIN` bootstrapping and `SCIENTIST` role assignment are performed strictly via internal mTLS operator tooling / audited promotion in `user-admin`.

### 4. Managed Static Pages, Structural Public-Scope Lock, Safe Authoring & Immutable Versioning

1. **Built-In Protected Public System Pages (`is_system_page = true`, `access_scope = 'PUBLIC'`):**
   - **`landing` (`/` — Landing Page):** Editable static/editorial hero, project vision, zero-violence/zero-nudity policy statement, announcements, and calls to action linking to **Sign In** (`/auth/sign-in`), **SignUp** (`/auth/sign-up`), and **Password Reset** (`/auth/password-reset`). **Strictly static editorial content only** (`showcase_config` must be empty `{}`)—never embeds unauthenticated live or cached microservice results.
   - **`imprint` (`/imprint` — Imprint / *Impressum*):** Editable statutory operator identification and legal disclosures; linked persistently in the global footer across all 6 public webpages and all authenticated PrincessPink frontends (`frontend-website`, `frontend-science`, `frontend-sheets`, `frontend-gm`, `frontend-chat`).
   - **`privacy` (`/privacy` — Privacy Policy):** Editable GDPR/data-protection policy linked persistently in the global footer and on Sign In / SignUp / Password Reset forms, displaying its published revision number and effective publication timestamp (`published_at`) for compliance traceability.
   - **Deletion, Unpublish & Public-Scope Protection:** Protected system slugs (`landing`, `imprint`, `privacy`) are seeded with safe default placeholders on initial bootstrap and **can never be deleted or unpublished**. Conversely, a PostgreSQL `CHECK` constraint on `website.pages` structurally enforces that **only** `landing`, `imprint`, and `privacy` may carry `access_scope = 'PUBLIC'`, making it impossible even via `/admin/website/*` to expose a fourth unauthenticated static page.
2. **Optional Authenticated Custom Static Pages (`page_type = CUSTOM_STATIC`, `/pages/:slug`, `access_scope = 'AUTHENTICATED_RBAC'`):**
   - System Admins may optionally author additional static informational pages (e.g., `/pages/about`, `/pages/rules`, `/pages/safety`, `/pages/methodology`, `/pages/faq`) **strictly behind the login wall**, specifying a non-empty `allowed_roles` list (e.g., `['PLAYER', 'GAME_MASTER', 'SYSTEM_ADMIN', 'SCIENTIST']`).
   - Reserved route prefixes (`/`, `/imprint`, `/privacy`, `/auth`, `/portal`, `/science`, `/public`, `/admin`, `/api`, `/sheets`, `/gm`, `/chat`, `/portraits`, `/static`, `/healthz`, `/readyz`, `/metrics`) are rejected by slug validation so custom pages can never hijack application, scientific research, or authentication endpoints.
3. **Pure-Go Markdown Compilation, Sanitization & Zero-Violence/Zero-Nudity Policy:**
   - System Admins edit structured fields (`title`, `meta_description`, `locale`, `content_markdown`, `allowed_roles` [for custom pages], `showcase_config` JSONB [strictly rejected on `PUBLIC` pages], `change_summary`) in `/admin/website`.
   - `website-service` compiles Markdown in pure Go (e.g., `goldmark`) and filters the output through a strict allow-list HTML sanitizer (e.g., `bluemonday` stripping `<script>`, `<iframe>`, `<object>`, `<embed>`, inline `on*` event handlers, `javascript:`/`data:` script URIs, and third-party tracking beacons), then validates text against PrincessPink's **zero-violence, zero-nudity** content-policy filter before persisting `rendered_html`.
   - **No Arbitrary Image Uploads:** Public webpages use strictly bundled versioned theme SVG/CSS assets; authenticated portal/sheet views additionally use deterministic head-and-shoulders comic portraits from authenticated `portrait-renderer`, upholding Concept §1.3 safe-by-design visuals.
4. **Draft → Preview → Publish → One-Click Rollback Workflow:**
   - Every saved draft appends an immutable row to `website.page_revisions` (`REVOKE UPDATE, DELETE` on published/archived revisions).
   - System Admins preview drafts at `/admin/website/pages/:slug/preview` before promoting a revision atomically via `PublishPageRevision` (guarded by optimistic concurrency `version` checks).
   - Publishing updates `website.pages.current_published_revision_id` (`RETURNING OLD, NEW`), writes a `user_admin.audit_logs` entry, and emits `website.page.published` via `website.outbox_events` to NATS JetStream so all `frontend-website` pods invalidate in-memory compiled HTML caches immediately (and update `ETag` headers for Azure Front Door on `/`, `/imprint`, `/privacy`).
   - System Admins can roll back to any previous immutable revision in one click (`RollbackPageRevision`), audited identically.

### 5. Native Presentation of Authenticated Role-Gated Service Results (Zero Third-Party Website Generators)

To ensure PrincessPink **never requires Ghost, WordPress, Drupal, or any external CMS/static-site generator** to present cross-service summaries and community chronicles while strictly keeping every microservice output **behind the login wall with explicit role permissions**, `website-service` includes a native, privacy-preserving **Authenticated Service Results Aggregator** rendered directly by `frontend-website` under `/portal/*`:

| Authenticated Service Result View | Upstream Summary Source (mTLS gRPC) | Authenticated Route | Required Roles & Privacy Boundary |
| :--- | :--- | :--- | :--- |
| **World Chat Server Directory** | `chat-world-registry` (`snet-chat`) → `ListWorldServers` | `/portal/worlds` | **Authenticated `PLAYER` \| `GAME_MASTER` only.** Displays server display name, slug, region, language, category (`GENERAL`/`ROLEPLAY`/`SCIENCE`/`NEWCOMER`), status (`ONLINE`/`MAINTENANCE`), and banded occupancy (`LOW`/`MEDIUM`/`HIGH`/`FULL`). **Never** exposed unauthenticated; **never** exposes chat message bodies, user lists, or `user_uuid`s. |
| **Population & Scientific Summary** | `stats-aggregator` (`snet-statistics`, [ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)) → read-only overview summary RPC | `/portal/statistics` | **Authenticated `PLAYER` \| `GAME_MASTER` \| `SCIENTIST`.** Displays high-level, k-anonymized population aggregates (active eras, total simulated characters, generational depth distribution, observed ABO/RhD blood-type distribution vs. Hardy-Weinberg baseline, observed sex ratio, longevity/twin cohort summary). Deep biology-scientist statistics, stratification filters, SVG curves, and reproducible exports live in the dedicated **`SCIENTIST`-only** Research Observatory (`/science/*`, `frontend-science` + `stats-*`). **Never** exposed unauthenticated; **zero** personal user data or unaggregated private group data. |
| **Community Dynasty Almanacs, Lineage Chronicles & Genetic Discovery Codex** | `gamification-service` (`snet-character-sheet`) + `portrait-renderer` (`snet-frontend`, authenticated) → `ListCommunityDynastyAlmanacs`, `GetCommunityCodexStats` | `/portal/almanacs`, `/portal/codex` | **Authenticated `PLAYER` \| `GAME_MASTER` only.** Shows **strictly opt-in** Groups where the managing GM explicitly enabled `GROUP.simulation_config.community_visibility` (default `false`), rendering non-PII Dynasty Almanacs, character-only Lineage Chronicles with deterministic comic face portraits, aggregate Genetic Discovery Codex unlock rates, and completed community Group Challenges. **Never** exposed unauthenticated; **never** exposes Player emails, private Group Chats, private `GM_SECRET` role-play events, or opted-out campaigns. |
| **Platform Status & Independent Service Catalog** | `website-service` aggregated health/version registry | `/portal/status` | **Authenticated `PLAYER` \| `GAME_MASTER` \| `SYSTEM_ADMIN` \| `SCIENTIST`.** Shows high-level service availability and released semantic versions (`VERSION`, including `sim-*` and `stats-*` scientific model versions) without leaking internal cluster topology, pod IPs, or internal `/metrics`. **Never** exposed unauthenticated. |

#### Traffic Protection, Caching & Graceful Degradation
- **Bounded Parallel Fan-Out (`errgroup`):** `website-service` refreshes authenticated portal summaries concurrently with strict per-RPC deadlines (mirroring `sheet-aggregator` in Concept §4.3).
- **Read-Through Snapshot Cache (`website.service_result_snapshots`):** Aggregated non-PII payloads are cached in PostgreSQL 18+ and pod memory with short configurable TTLs (e.g., `30s–300s`) and refreshed asynchronously on NATS JetStream summary events (`gamification.almanac.published`, `chat.world_server.status_changed`, `website.service_results.refreshed`). Authenticated dashboard bursts hitting `/portal/*` are served from `website.service_result_snapshots` and **never amplify query load onto `character-registry`, `sim-*`, `chat-*`, or `user-admin`**.
- **No Public CDN Caching of Authenticated Responses:** Only the 3 static public webpages (`/`, `/imprint`, `/privacy`) and immutable `/static/*` theme assets may carry public CDN cache headers (`Cache-Control: public, ...` + `ETag`). All 3 auth webpages (`/auth/*`) and all authenticated `/pages/:slug`, `/portal/*`, and `/admin/website/*` responses **must** emit `Cache-Control: private, no-store` and `Vary: Cookie, Authorization` so Azure Front Door or intermediary proxies never cache authenticated HTML across users.
- **Graceful Degradation:** If any upstream summary service is temporarily unavailable, `frontend-website` serves the last cached snapshot (marked with a `"Last updated ..."` timestamp) or cleanly degrades that individual portal widget without breaking other authenticated pages—and because the public Landing Page (`/`) contains zero microservice widgets, upstream outages can never degrade `/`, `/imprint`, or `/privacy`.
- **System Admin Portal Composition:** Through `website.pages.showcase_config` JSONB in `/admin/website`, the `SYSTEM_ADMIN` controls widget layout, ordering, display titles, and narrative strictly on authenticated `/portal/*` views (validation unconditionally rejects non-empty `showcase_config` on `PUBLIC` pages)—providing full editorial flexibility with zero external CMS.

### 6. PostgreSQL 18+ Persistence Schema (`website.*`)

`website-service` owns the isolated **`website.*`** schema in PostgreSQL 18+ (`pgx/v5`, least-privilege role `website_service_app`, `sslmode=verify-full` over `snet-postgresql`, native `uuidv7()` primary keys, and `RETURNING OLD, NEW` audit capture):

| Table | Key Columns & Constraints | Purpose |
| :--- | :--- | :--- |
| **`website.pages`** | `id` (`uuidv7()` PK), `slug` (`TEXT NOT NULL`), `page_type` (`LANDING_PAGE` \| `IMPRINT` \| `PRIVACY_POLICY` \| `CUSTOM_STATIC`), `locale` (default `'en'`), `is_system_page` (`BOOLEAN`), `access_scope` (`PUBLIC` \| `AUTHENTICATED_RBAC`), `allowed_roles` (`TEXT[] NOT NULL DEFAULT '{}'`), `current_published_revision_id` (nullable FK → `website.page_revisions`), `version` (`BIGINT` optimistic lock), `created_at`, `updated_at`; `UNIQUE (slug, locale)`; `CHECK ((is_system_page = true AND slug IN ('landing', 'imprint', 'privacy') AND access_scope = 'PUBLIC') OR (is_system_page = false AND access_scope = 'AUTHENTICATED_RBAC' AND cardinality(allowed_roles) > 0))` | Canonical page registry structurally locking unauthenticated `PUBLIC` visibility exclusively to `landing`, `imprint`, and `privacy`, preventing deletion/unpublishing of core legal pages, and enforcing explicit `allowed_roles` on all custom static pages. |
| **`website.page_revisions`** | `id` (`uuidv7()` PK), `page_id` (FK), `revision_number` (`INT`), `title`, `meta_description`, `content_markdown` (`TEXT`), `rendered_html` (`TEXT`), `content_sha256` (`TEXT`), `showcase_config` (`JSONB NOT NULL DEFAULT '{}'`, enforced empty on `PUBLIC` pages), `status` (`DRAFT` \| `PUBLISHED` \| `ARCHIVED`), `change_summary`, `author_user_id` (`UUID`), `published_by_user_id` (nullable `UUID`), `published_at` (nullable), `service_version`, `created_at`; `UNIQUE (page_id, revision_number)` | Immutable version history of every draft and published page revision (`REVOKE UPDATE, DELETE` on published rows via DB policy/triggers) enabling instant auditability and one-click rollback. |
| **`website.service_result_snapshots`** | `id` (`uuidv7()` PK), `widget_key` (`UNIQUE`, e.g., `world_chat_directory`, `population_stats`, `community_almanacs`, `codex_stats`, `platform_status`), `source_service`, `required_roles` (`TEXT[] NOT NULL`), `payload` (`JSONB`), `content_sha256`, `refreshed_at`, `expires_at`, `service_version` | Cached, non-PII **authenticated** service result projections decoupling logged-in portal traffic from core backend databases and simulation services. Never served to unauthenticated visitors. |
| **`website.outbox_events`** | `id` (`uuidv7()` PK), `subject`, `payload` (`BYTEA`), `headers` (`JSONB`), `created_at`, `published_at` (nullable) | Transactional outbox relaying `website.page.published`, `website.page.rolled_back`, and `website.service_results.refreshed` reliably to NATS JetStream (`snet-messaging`). |

### 7. End-to-End Request, Login-Wall & Publishing Flows

```mermaid
sequenceDiagram
    participant Visitor as Unauthenticated Browser
    participant User as Logged-In User Browser (Role X)
    participant Admin as System Admin Browser (MFA)
    participant GW as frontend-gateway (snet-frontend)
    participant WebUI as frontend-website (snet-frontend)
    participant WebSvc as website-service (snet-website)
    participant UA as user-admin (snet-user-admin)
    participant UpSvcs as Domain Services (chat-world-registry, gamification, stats-aggregator)
    participant PG as PostgreSQL 18+ (website.*)
    participant Bus as NATS JetStream (snet-messaging)

    Note over Visitor,UA: Path A — Strict 6-Page Public Allow-List (/, /imprint, /privacy, /auth/sign-in, /auth/sign-up, /auth/password-reset)
    Visitor->>GW: GET / or /imprint or /privacy (HTTPS TLS 1.3)
    GW->>WebUI: Forward allow-listed static public page (mTLS / TLS 1.3)
    WebUI->>WebSvc: gRPC GetPublishedPage(slug, access_scope=PUBLIC)
    WebSvc->>PG: Read published rendered_html (zero microservice widgets)
    WebSvc-->>WebUI: Sanitized static rendered_html + ETag
    WebUI-->>Visitor: Server-rendered HTML + strict CSP + Cache-Control / ETag

    Visitor->>GW: GET /auth/sign-in or /auth/sign-up or /auth/password-reset
    GW->>UA: AuthService (Login / VerifyMFA / Register / PasswordReset over mTLS)
    GW-->>Visitor: Auth form / session cookie (Cache-Control: private, no-store)

    Visitor->>GW: GET /portal/almanacs or /science/* or /pages/rules or /sheets/* or /gm/* or /chat/*
    GW-->>Visitor: 303 Redirect to /auth/sign-in (or 401 for API/HTMX/WS) — Zero content leaked

    Note over User,UpSvcs: Path B — Authenticated Role-Gated Microservice Pages (/pages/:slug, /portal/*)
    User->>GW: GET /portal/almanacs (HTTPS + Ed25519 JWT / Session Cookie)
    GW->>GW: Verify JWT signature & coarse role permission
    GW->>WebUI: Forward authenticated request with verified identity context (mTLS)
    WebUI->>WebSvc: gRPC GetPortalShowcaseData(widget_key="community_almanacs", actor)
    WebSvc->>UA: gRPC AuthorizeAction(user_id, role, action=PORTAL_VIEW_ALMANACS)
    UA-->>WebSvc: Authorized (or PermissionDenied -> HTTP 403)
    WebSvc->>PG: Read valid website.service_result_snapshots (TLS verify-full)
    opt Snapshot TTL Expired
        WebSvc->>UpSvcs: Bounded errgroup read-only summary RPCs (mTLS, graceful degradation)
        WebSvc->>PG: Upsert website.service_result_snapshots
    end
    WebSvc-->>WebUI: Role-authorized non-PII portal data
    WebUI-->>User: Server-rendered HTML (Cache-Control: private, no-store) + strict CSP

    Note over Admin,Bus: Path C — System Admin Editorial & Publish Path (/admin/website/*)
    Admin->>GW: POST /admin/website/pages/privacy/publish (HTTPS + CSRF + Ed25519 JWT + MFA)
    GW->>WebUI: Forward authenticated SYSTEM_ADMIN request (mTLS)
    WebUI->>WebSvc: gRPC PublishPageRevision(slug="privacy", revision_id, expected_version)
    WebSvc->>UA: gRPC AuthorizeAction(user_id, role=SYSTEM_ADMIN, require_mfa=true, action=WEBSITE_PUBLISH)
    UA-->>WebSvc: Authorized (denied for PLAYER & GAME_MASTER)
    WebSvc->>WebSvc: Compile Markdown -> Allow-List Sanitize HTML -> Zero-Violence/Zero-Nudity Filter -> Reject widgets on PUBLIC
    WebSvc->>PG: Atomic UPDATE website.pages + INSERT audit/outbox (RETURNING OLD, NEW)
    WebSvc->>UA: Record immutable audit_logs entry
    WebSvc->>Bus: Publish website.page.published (TLS 1.3 / mTLS)
    Bus-->>WebUI: Invalidate cached compiled page & rotate ETag across all frontend-website pods
    WebSvc-->>WebUI: Published (revision_number, published_at, content_sha256)
    WebUI-->>Admin: Render updated live status & revision history
```

---

## Options Considered

| Option | Description | Evaluation |
| :--- | :--- | :--- |
| **1. Built-In Pure-Go Static Website Service + Strict 6-Page Public Allow-List & Authenticated Role-Gated Portal (`frontend-gateway` + `frontend-website` + `website-service`)** | Serve **strictly 6 public webpages** (`/`, `/imprint`, `/privacy`, `/auth/sign-in`, `/auth/sign-up`, `/auth/password-reset`), lock every other microservice webpage (`/pages/:slug`, `/portal/*`, `/sheets/*`, `/gm/*`, `/chat/*`, `/portraits/*`, `/admin/website/*`) behind a default-deny login wall + explicit RBAC roles, enforce the 3-page `PUBLIC` limit in PostgreSQL, and natively render authenticated service results in pure Go. | **Selected.** Satisfies the strict 6-page public shortlist with defense in depth across edge, gRPC, and DB layers; eliminates third-party CMS dependencies (zero Ghost/WordPress/Drupal); stays 100% Go-only ([ADR-0011](ADR-0011-go-as-sole-programming-language.md)); preserves zero `snet-frontend` → `snet-postgresql` exposure ([ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)); and enforces `SYSTEM_ADMIN` + MFA + per-route RBAC via `user-admin`. |
| **2. Unauthenticated `/public/*` Showcases & Unauthenticated `/pages/:slug` Routes** | Expose World Chat directories, population statistics, Dynasty Almanacs, Codex stats, platform status, and arbitrary custom pages without authentication (the pre-amendment ADR-0013 design). | **Rejected (Superseded by `#77`).** Violates the strict 6-page public webpage requirement; unnecessarily expands the unauthenticated attack and scraping surface; allows unauthenticated visitors to view microservice-produced pages without role-based permission controls. |
| **3. Third-Party CMS (WordPress, Drupal, or Ghost)** | Deploy WordPress (PHP + MySQL/MariaDB), Drupal (PHP), or Ghost (Node.js + MySQL) alongside AKS for Landing Page, Imprint, Privacy Policy, and portal pages. | **Rejected.** Directly violates the requirement to operate without third-party website generators and breaks PrincessPink's sole-language Go policy ([ADR-0011](ADR-0011-go-as-sole-programming-language.md)). Introduces a second database engine (MySQL), large non-distroless runtimes, frequent plugin/theme CVEs, duplicated user authentication/RBAC, and brittle webhook/sync scripts. |
| **4. External Static Site Generator (Hugo / Jekyll / Astro) Built in Git CI** | Store Imprint, Privacy Policy, and Landing Page in Git Markdown files and rebuild static bundles in CI whenever content changes. | **Rejected.** Forces System Admins to use Git commits and CI deployments for urgent legal updates (Imprint / Privacy Policy) rather than editing directly through the static website service, and cannot natively render live authenticated role-gated microservice results without external rebuild pipelines. |
| **5. Single Service Inside `frontend` Namespace Talking Directly to PostgreSQL** | Collapse `website-service` into `frontend-website` inside `snet-frontend` and open an NSG/NetworkPolicy route from `snet-frontend` to `snet-postgresql`. | **Rejected.** Weakens [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md) defense-in-depth by granting an internet-facing edge subnet (`snet-frontend`) direct L3/L4 access to the central PostgreSQL subnet (`snet-postgresql`), expanding blast radius if an edge HTTP handler is compromised. |

---

## Rationale & Alignment with PrincessPink Requirements

1. **Minimal, Strictly Audited Public Attack Surface (`#77`):**
   Limiting unauthenticated access to **exactly 6 webpages** (Landing Page, Imprint, Privacy Policy, Sign In, SignUp, Password Reset)—enforced via a closed allow-list in `frontend-gateway`, mandatory role verification on every other microservice route, and a PostgreSQL `CHECK` constraint restricting `access_scope = 'PUBLIC'` strictly to `landing`, `imprint`, and `privacy`—prevents accidental exposure of microservice pages, eliminates unauthenticated scraping/DoS amplification against backend services, and guarantees every internal microservice view enforces explicit RBAC role permissions.
2. **Eliminates External Website Generators Completely ([ADR-0011](ADR-0011-go-as-sole-programming-language.md)):**
   PrincessPink renders its 3 public static/legal pages, 3 public auth pages, authenticated custom informational pages, and authenticated service-result portal views purely in Go (`CGO_ENABLED=0`, `distroless/static`) using the exact same `go.work`, `libs/*`, `Makefile`, Qodana, `golangci-lint`, `govulncheck`, and Trivy security pipeline as every other microservice—with zero Ghost, WordPress, Drupal, PHP, or Node.js components.
3. **First-Class Legal & Operational Maintainability for `SYSTEM_ADMIN`:**
   System Admins can update the Imprint, Privacy Policy, and Landing Page immediately via `/admin/website` with Markdown preview, immutable version tracking, effective legal timestamps, and one-click rollback—while protected system slugs guarantee legal pages can never be accidentally deleted or unpublished.
4. **Zero-Trust Security & Subnet Isolation ([ADR-0010](ADR-0010-user-admin-auth-rbac-and-group-management.md), [ADR-0012](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md)):**
   Separating `frontend-website` (`snet-frontend`) from `website-service` (`snet-website`) keeps `snet-frontend` completely cut off from `snet-postgresql`. Mandatory `SYSTEM_ADMIN` MFA, synchronous `user-admin` authorization checks, strict HTML allow-list sanitization, CSP without `unsafe-inline` scripts, `Cache-Control: private, no-store` on authenticated/auth routes, and immutable PostgreSQL 18 audit logs harden the web edge against stored XSS, defacement, cache poisoning, and privilege escalation.

---

## Consequences

### Positive
- **Zero Unintended Public Exposure:** Every webpage outside the exact 6-page public shortlist is unreachable without logging in and holding the required RBAC role permission.
- Self-contained web presence (editable Landing Page, Imprint, Privacy Policy, plus authenticated custom pages and role-gated service result portal views) with zero third-party CMS operational or security overhead.
- Consistent Go 1.27+ design system across both the 6 public webpages and all authenticated in-app views (`frontend-sheets`, `frontend-gm`, `frontend-chat`, `frontend-website`), sharing `libs/*` observability/logging/config/UUIDv7 guarantees and hardened `distroless/static` containers.
- Preserves strict 1:1 namespace-to-private-subnet isolation (`snet-website`) and zero direct frontend-to-PostgreSQL access.
- Protects legal compliance through protected system pages, structural `PUBLIC` DB constraints, immutable revision history, publication timestamps, and full audit trails.

### Trade-offs & Operational Notes
- **Two Independently Versioned Services & One Dedicated Private Subnet:** Adds `services/frontend-website/` (`snet-frontend`) and `services/website-service/` (`website` namespace → `snet-website`), requiring corresponding `libs/proto/website/v1` contracts, Azure VNet subnet CIDR allocation, NSG/NetworkPolicy allow-lists, and CI/CD entries.
- **No Unauthenticated Search-Engine Discovery of In-App Chronicles or Statistics:** Because World Chat directories, scientific statistics, Dynasty Almanacs, Lineage Chronicles, and custom pages require login + role permissions, only the Landing Page, Imprint, and Privacy Policy are indexable/public—an intentional privacy and access-control decision.
- **Focused Scope (Not a Full General-Purpose Blog/Plugin CMS):** Intentionally omits third-party themes, arbitrary JavaScript embeds, custom PHP/Node plugins, and free-form image upload galleries; richer visual layouts remain version-controlled Go templates in `frontend-website` so security, CSP, and the zero-violence/zero-nudity policy remain strictly verifiable.
- **Service Result Snapshot Freshness:** Caching authenticated service results in `website.service_result_snapshots` introduces bounded staleness (e.g., 30–300 seconds between refreshes unless invalidated via NATS events), shielding transactional and simulation microservices from authenticated dashboard traffic bursts.
- **Strict CDN Cache-Header Hygiene:** Because Azure Front Door sits in front of `frontend-gateway`, integration tests must verify that only `/`, `/imprint`, `/privacy`, and immutable `/static/*` assets emit public cache headers while `/auth/*` and all authenticated routes emit `Cache-Control: private, no-store`.
- **Mandatory `SYSTEM_ADMIN` Bootstrap Discipline:** Operations runbooks (`docs/runbooks/`) must document secure initial `SYSTEM_ADMIN` account provisioning, MFA recovery procedures, and separation of admin vs. gameplay accounts.
