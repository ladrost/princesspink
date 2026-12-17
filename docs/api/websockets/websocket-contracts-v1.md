# PrincessPink — WebSocket Classification & Frame Contract Registry (`v1`)

- **Status:** Authoritative Specification *(Phase 0 Complete — Gate 4 / Issue `#50`, Reconciled via Phase 0 Exit Audit `#54`; Phase 2 Protobuf parity verified against `libs/proto v0.2.0` [`princesspink.chat.v1`, `princesspink.website.v1`] via `P2-01` / `#165`; enforces [`ADR-0022`](../../architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md))*
- **Last Updated:** 2026-12-17
- **License:** BSD-3-Clause
- **Governing References:** [`docs/api/README.md`](../README.md), [`ADR-0002`](../../architecture/ADR-0002-world-chat-microservices-and-server-selection.md), [`ADR-0004`](../../architecture/ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](../../architecture/ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0010`](../../architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0011`](../../architecture/ADR-0011-go-as-sole-programming-language.md), [`ADR-0012`](../../architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](../../architecture/ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0014`](../../architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0018`](../../architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0022`](../../architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md)

---

## 1. Binary Classification Law (`ADR-0022`)

Every WebSocket endpoint in PrincessPink **must** be registered in this document under **one of two mutually exclusive classes** (`ws_class`):

1. **Class A — User-Facing WebSockets (`USER_FACING`):**
   - Consumed by human end-users (`PLAYER`, `GAME_MASTER`, `SCIENTIST`, or `SYSTEM_ADMIN`) inside a standard web browser.
   - **Mandatory 1:1 Paired Website/UI Counterpart:** Must be terminated by a paired Go + Gin `frontend-*` microservice presenting the streamed results inside an authenticated webpage with complete, accessible pure-Go HTML/HTMX UI/UX. **Zero headless or orphan user-facing WebSockets are permitted.**
   - **Zero Public WebSockets:** The **6 public webpages** (`/`, `/imprint`, `/privacy`, `/auth/sign-in`, `/auth/sign-up`, `/auth/password-reset`) never initiate WebSockets (`401 Unauthorized` unauthenticated).
2. **Class B — Non-User-Facing Internal Data-Transfer WebSockets (`INTERNAL_DATA_TRANSFER`):**
   - Used strictly for machine-to-machine internal service-to-service data transfer inside private Azure VNet subnets (`snet-*`).
   - **Explicitly Exempt from Website Counterparts:** Never wrap an internal data-transfer WebSocket in a dummy `frontend-*` website service or expose it on `snet-ingress` / Azure Front Door.
   - **Asking Microservice Direct Ownership:** Whenever mTLS gRPC (`libs/proto`) or TLS 1.3 / mTLS NATS JetStream does not suffice, **the asking (consuming) microservice owns the WebSocket client lifecycle directly** over mandatory cloud mTLS (`wss://` TLS 1.3).

---

## 2. Class A — `USER_FACING` WebSocket Registry (Paired Website/UI Counterparts)

| Endpoint (`wss://`) | `ws_class` | Mandatory Paired Website/UI Service | Paired Browser Routes | Target Phase | Allowed Roles (Behind Login Wall) | Internal Backend Bridge (mTLS) |
| :--- | :--- | :--- | :--- | :---: | :--- | :--- |
| `wss://<host>/chat/ws` | `user_facing` | **`frontend-chat`** (`snet-frontend`, Eco Tier 3) | `/chat`, `/chat/*` (World Server Selector, World/Group/DM tabs, slash commands, moderation) | **Phase 2** | `PLAYER`, `GAME_MASTER` *(denied `SCIENTIST`, `SYSTEM_ADMIN`, unauthenticated)* | `chat-service`, `chat-world-registry` (`snet-chat`), `user-admin` (`snet-user-admin`) |
| `wss://<host>/sheets/ws` *(optional live push)* | `user_facing` | **`frontend-sheets`** (`snet-frontend`, Eco Tier 2) | `/sheets/*`, `/sheets/:id`, `/sheets/lineage*`, `/sheets/transfers*`, `/sheets/progression*` | Phase 2+ | `PLAYER`, `GAME_MASTER` *(own roster only)* | `sheet-aggregator`, `character-registry`, `gamification-service`, `sim-clock` |
| `wss://<host>/gm/ws` *(optional live push)* | `user_facing` | **`frontend-gm`** (`snet-frontend`, Eco Tier 2) | `/gm/*`, `/gm/groups/:id/*` | Phase 2+ | `GAME_MASTER` *(managed Group `G` only)* | `sim-clock`, `sim-roleplay`, `character-registry`, `gamification-service`, `user-admin` |
| `wss://<host>/science/ws` *(optional live push)* | `user_facing` | **`frontend-science`** (`snet-frontend`, Eco Tier 1) | `/science/*` *(k-anonymized `k >= 10` freshness/catch-up metadata only)* | Phase 4+ | `SCIENTIST` **only** | `stats-aggregator` (`snet-statistics`), `user-admin` |
| `wss://<private-admin-host>/admin/system/ws` *(optional live push)* | `user_facing` | **`frontend-sysadmin`** (`snet-sysadmin`, Private ILB only — `404` on public edge) | `/admin/system/*` | Phase 5+ | MFA-verified **`SYSTEM_ADMIN` only** over VPN/ExpressRoute/Bastion | `sysadmin-service` (`snet-sysadmin`), `user-admin`, `eco-orchestrator` |
| Public webpages (`/`, `/imprint`, `/privacy`, `/auth/*`) | **FORBIDDEN** | `frontend-gateway` + `frontend-website` | Strictly HTTPS HTML/forms only — **zero WebSockets** | Phase 2 | Unauthenticated (6 public pages only) | N/A |

### 2.1 Handshake, Security, Revocation & Eco Modus Contract (`USER_FACING`)

Every `USER_FACING` WebSocket upgrade **must** enforce all six controls:

1. **Cookie-Only Authentication (Zero `?token=` Query Strings):** Upgrades authenticate exclusively via the `HttpOnly; Secure; SameSite=Strict` session cookie validated by `frontend-gateway` and synchronously verified via `user-admin`. Query-string bearer tokens (`?token=...`) are forbidden.
2. **Anti-CSWSH Exact `Origin` Validation:** Both `frontend-gateway` and the paired `frontend-*` service reject any `Upgrade: websocket` whose `Origin` header does not exactly match the configured deployment origin allow-list (`403 Forbidden`; wildcard `*` fails fast in `libs/config` in cloud environments).
3. **Login-Wall-Before-Wake & Browser Preflight (`ADR-0018`):** Unauthenticated upgrades receive `401 Unauthorized` and wrong-role upgrades receive `403 Forbidden` at `frontend-gateway` **before** querying `eco-orchestrator` (never waking sleeping tiers). Authorized upgrades targeting a waking tier receive `503 Service Unavailable` + `Retry-After: 3` + `X-PrincessPink-Eco-State: waking`. Because the browser `WebSocket` API does not expose HTTP status codes or `Retry-After` headers on failed upgrades (emitting only generic close `1006`), the paired website UI performs a lightweight same-origin HTTP preflight (`GET /eco/status?tier=<tier>`) before dialing `new WebSocket(...)` (and on unexpected `1006` disconnects) to surface `401`/`403` redirects or `503` wake progress cleanly, while long-lived sockets refresh session cookies periodically via `POST /api/v1/auth/refresh` before the 10–15 min access-JWT TTL elapses.
4. **Immediate Revocation Closure (`ADR-0010`):** Paired `frontend-*` services subscribe to `user.session.revoked`, `user.banned`, and `user.gm_role.revoked` on NATS JetStream and close affected sockets immediately without waiting for JWT expiration (precedence: `1008` for bans/policy violations, `4401` when `user.session.revoked` invalidates the session—including `GM_ROLE_REVOKED` session termination—and `4403` for in-session channel/Group removal without session revocation).
5. **Bounded Frames, Backpressure & Safety Filtering:** Enforce `MaxMessageBytes` (`SetReadLimit`, default `16 KiB` for `/chat/ws`), per-user connection caps (`MaxConnectionsPerUser`), ping/pong keepalives (`30 s` interval, `10 s` pong deadline), server-side HTML escaping/sanitization, zero-violence/zero-nudity filtering, `REALISTIC_FOG` anti-spoiler filtering, 3-field non-owned lineage redaction, and `k >= 10` disclosure control on `/science/ws`.
6. **Standardized RFC 6455 & Application Close Codes:**

| Close Code | Name | Meaning | Paired Browser UI Behavior |
| :---: | :--- | :--- | :--- |
| `1000` | `Normal Closure` | Intentional user disconnect or explicit logout. | No reconnect; clean disconnect banner. |
| `1001` | `Going Away` | Rolling pod restart or Eco Modus `SIGTERM` graceful drain (`ADR-0018`). | Display `"Reconnecting..."` banner; reconnect with capped exponential backoff + jitter. |
| `1008` | `Policy Violation` | Content-policy violation, invalid frame, or immediate `user.banned` closure. | **Stop reconnecting immediately**; show policy/account notice and link to `/auth/sign-in`. |
| `1009` | `Message Too Big` | Inbound client frame exceeded `MaxMessageBytes`. | Stop retry of offending message; display validation hint. |
| `4401` | `Unauthorized / Expired` | Session expired or revoked (`user.session.revoked`, including `GM_ROLE_REVOKED` / `PASSWORD_RESET`). | **Stop reconnecting immediately**; prompt refresh or redirect to `/auth/sign-in`. |
| `4403` | `Forbidden / Access Changed` | Channel membership or Group access removed while session remains valid. | **Stop reconnecting immediately**; refresh page/permissions. |
| `4429` | `Rate Limited` | Client exceeded per-user message or world-server switch rate limits. | Honor cooldown banner; keep connection open or back off per server hint. |

### 2.2 Phase 2 Multiplexed Chat Frame Contract (`wss://<host>/chat/ws`)

`frontend-chat` multiplexes **World Chat**, **Group Chat**, and **1-to-1 Direct Messages** over a single authenticated `wss://` socket per browser tab using versioned UTF-8 JSON (or HTMX OOB HTML fragments rendered server-side in Go). Switching World Chat Servers **never** closes the socket or interrupts Group/DM channels (`ADR-0002`).

#### Canonical Client → Server Frame Envelope

```json
{
  "schema_version": "v1",
  "type": "chat.message.send",
  "client_msg_id": "0195a3d8-7c10-7b2a-9e4f-8a1b2c3d4e5f",
  "payload": {
    "channel_type": "GLOBAL",
    "world_server_id": "0195a3d0-1122-7abc-8def-0123456789ab",
    "body": "Greetings from the 1920 Alpine chronicle!"
  }
}
```

#### Canonical Server → Client Frame Envelope

```json
{
  "schema_version": "v1",
  "type": "chat.message.received",
  "event_id": "0195a3d8-7c15-7e11-8a2b-9c8d7e6f5a4b",
  "correlation_id": "0195a3d8-7c10-7b2a-9e4f-8a1b2c3d4e5f",
  "service_version": "0.1.0",
  "sent_at": "2026-12-01T20:15:30Z",
  "payload": {
    "message_id": "0195a3d8-7c14-7a01-9f00-112233445566",
    "channel_id": "0195a3d0-2233-7def-8abc-fedcba987654",
    "channel_type": "GLOBAL",
    "world_server_id": "0195a3d0-1122-7abc-8def-0123456789ab",
    "sender_user_id": "0195a3c0-0001-7000-8000-000000000001",
    "sender_display_name": "Chronicler Clara",
    "sender_class_flair": "Master Chronicler",
    "body": "Greetings from the 1920 Alpine chronicle!"
  }
}
```

#### Supported `v1` Chat Frame Types

| Frame `type` | Direction | Purpose & Constraints |
| :--- | :---: | :--- |
| `chat.message.send` | Client → Server | Sends a World (`world_server_id`), Group (`group_id`), or Direct (`recipient_user_id`) message. Validated for zero-violence/zero-nudity, global `chat.user_blocks`, Group membership, and rate limits. |
| `chat.world.switch` | Client → Server | Switches active World Chat Server (`target_world_server_id`) live without dropping Group or DM streams; persists `chat.user_world_preferences` and enforces anti-hopping cooldown. |
| `chat.history.fetch` | Client → Server | Requests cursor-paginated `uuidv7()` message history (`channel_id`, `before_message_id`, `limit <= 50` — an intentional chat frame-size cap tighter than the global `[1, 100]` HTTP pagination bound). |
| `chat.message.received` | Server → Client | Delivers an authorized, sanitized World, Group, or DM message (or non-explicit structured tabletop `d20` roll / event summary card in Group Chat). |
| `chat.world.switched` | Server → Client | Confirms live World Server switch (`world_server_id`, `display_name`, `population_band`) followed by recent channel history. |
| `chat.notice` | Server → Client | Non-technical system notice (e.g., server entering `DRAINING`, cooldown active, message filtered). |
| `chat.error` | Server → Client | Structured non-sensitive error payload (`code`, `message`, `correlation_id`, optional `retry_after_seconds`). |

---

## 3. Class B — `INTERNAL_DATA_TRANSFER` WebSocket Contract (Asking Microservice Ownership)

Per [`ADR-0022`](../../architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md) §4, **mTLS gRPC streaming (`libs/proto`)** and **TLS 1.3 / mTLS NATS JetStream (`snet-messaging`)** remain the preferred default internal transports. Currently, **zero** `INTERNAL_DATA_TRANSFER` WebSocket streams are required for Phase 1–2.

Whenever a future microservice legitimately introduces a non-user-facing `INTERNAL_DATA_TRANSFER` WebSocket (for example, framed internal bulk stream transfer or NATS-over-WebSocket internal adapter links):

1. **No Website Counterpart:** Do **not** create a `frontend-*` wrapper, HTML page, or `snet-ingress` / Azure Front Door route.
2. **Direct Asking-Microservice Ownership:** The asking (consuming) microservice dials and manages the full client lifecycle directly (using pure-Go `github.com/coder/websocket` with `CGO_ENABLED=0`), while the serving microservice binds strictly to a private-subnet listener governed by explicit Azure NSG and default-deny Kubernetes `NetworkPolicy` allow-lists.
3. **Mandatory Cloud mTLS & Peer Verification (`ADR-0012`):** `libs/config` must fail fast on startup if plaintext `ws://` is configured outside `ENVIRONMENT=local`. Peer SPIFFE / `cert-manager` SAN verification replaces browser cookies/CSRF.
4. **Versioned Binary Framing & Traceability:** Exchange strongly typed versioned Protobuf payloads defined in `libs/proto` (`EventEnvelope` or domain stream frames), propagating W3C `traceparent`/`tracestate`, `correlation_id` (UUIDv7), and `service_version` in handshake headers and frame envelopes.
5. **Resilience & Observability (`ADR-0003`, `ADR-0004`, `ADR-0018`):** Enforce explicit `context.Context` deadlines, `SetReadLimit`, bounded queues/backpressure, ping/pong keepalive, capped exponential backoff with jitter, idempotent sequence/UUIDv7 resumption, low-cardinality Prometheus metrics (`ws_class="internal_data_transfer"`), and clean `CloseGoingAway (1001)` drain on `SIGTERM`.
6. **Mandatory Registration:** Add an explicit entry to the table below and update both the asking and serving microservices' `README.md` files and `docs/architecture/c4-model.md` in the same PR.

| Internal Stream ID | `ws_class` | Asking Microservice (Owner) | Serving Microservice (Private Listener) | Allowed Subnets (`NetworkPolicy`) | Payload Protobuf Schema | Status |
| :--- | :--- | :--- | :--- | :--- | :--- | :---: |
| *(None registered in Phase 0–2)* | `internal_data_transfer` | — | — | Prefer mTLS gRPC (`libs/proto`) or TLS 1.3 NATS JetStream first | — | Reserve for justified internal streams |
