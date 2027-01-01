# ADR-0025: European GDPR Compliance & User Data-Subject Rights Architecture (`user-admin` Coordinator, Per-User Crypto-Shredding, Consent Ledger & Retention Governance)

- **Status:** Accepted *(Phase 1 Wave 1C Design — Governs `services/user-admin` [`P1-22`, `P1-23`, `P1-24`], Phase 2–4 Downstream Consumers & Phase 5 EU Cloud Residency)*
- **Date:** 2026-12-07
- **Deciders:** PrincessPink Architecture
- **Related Documents:** [`docs/Concept.md`](../Concept.md), [`docs/domain/data-models.md`](../domain/data-models.md), [`docs/api/README.md`](../api/README.md), [`docs/api/openapi/edge-auth-groups-v1.yaml`](../api/openapi/edge-auth-groups-v1.yaml), [`docs/ROADMAP.md`](../ROADMAP.md), [`docs/SETUP.md`](../SETUP.md), [`docs/DEVELOPER_GUIDE.md`](../DEVELOPER_GUIDE.md), [`SECURITY.md`](../../SECURITY.md), [`AGENTS.md`](../../AGENTS.md), [`README.md`](../../README.md), [`CONTRIBUTING.md`](../../CONTRIBUTING.md), [`ADR-0001`](ADR-0001-minimum-postgresql-version.md), [`ADR-0003`](ADR-0003-shared-logging-library.md), [`ADR-0005`](ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0006`](ADR-0006-shared-configuration-library.md), [`ADR-0007`](ADR-0007-shared-uuid-utilities.md), [`ADR-0010`](ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0012`](ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0013`](ADR-0013-static-website-service-and-public-results-presentation.md), [`ADR-0015`](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0016`](ADR-0016-technical-system-administration.md), [`ADR-0017`](ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0018`](ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0019`](ADR-0019-player-experience-and-add-class-level-system.md), [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md)

---

## Context

PrincessPink is an open-source web platform accessible to users across the European Union and European Economic Area (EU/EEA). Processing user accounts, email addresses, display names, authentication sessions, chat messages, and campaign ownership links falls squarely under the **European Union General Data Protection Regulation — Regulation (EU) 2016/679 (GDPR / DSGVO)** and the accompanying EU ePrivacy Directive (2002/58/EC).

While PrincessPink already establishes strong security foundations—zero-PII JWTs and structured logs ([ADR-0003](ADR-0003-shared-logging-library.md)), strictly truncated IP prefixes (`/24`/`/48`), de-identified `k >= 10` biology statistics ([ADR-0015](ADR-0015-scientific-access-role-and-biology-statistics-microservices.md)), a protected public `/privacy` page ([ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)), and quantum-safe column-/field-level encryption ([ADR-0024](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md))—true GDPR compliance requires **first-class architectural mechanisms** engineered directly into **`services/user-admin/`** from Phase 1 Wave 1C onward before the first user row is ever written:

1. **Statutory Data-Subject Rights (GDPR Chapter III, Articles 12–22):** Users must be able to exercise every applicable right cleanly, transparently, and within statutory deadlines (`<= 30 days`, extendable by up to `60 days` under Art. 12(3)):
   - **Art. 12–14 (Transparency):** Clear disclosure of controller/DPO contact, lawful bases, retention periods, recipients, and EU/EEA residency via public `/privacy` without adding a 7th public webpage.
   - **Art. 15 (Right of Access) & Art. 20 (Right to Data Portability):** Structured, commonly used, machine-readable export of a user's personal data plus mandatory processing metadata, strictly protecting third-party rights and secrets (Art. 15(4), Art. 20(4)).
   - **Art. 16 (Right to Rectification):** Verified self-service rectification of `display_name` AND `email` (previously absent from `UserService`), plus contested-record review.
   - **Art. 17 (Right to Erasure / "Right to be Forgotten"):** Verifiable, irreversible erasure of personal data across live databases and backups without breaking other Players' shared multi-generational family trees, `REPLAY_IMMUTABLE` biological histories, or statutory security/compliance audit trails.
   - **Art. 18 (Right to Restriction of Processing):** Ability to pause all active gameplay/chat/research processing while preserving account access strictly for privacy/data-subject operations.
   - **Art. 19 (Notification Obligation):** Propagating rectification, erasure, and restriction reliably to every internal downstream bounded context with provable fulfillment tracking.
   - **Art. 21 (Right to Object):** Formal objection workflow for Art. 6(1)(f) legitimate-interest processing with human review and interim restriction.
   - **Art. 22 (Automated Decision-Making & Profiling):** Architectural guarantee that PrincessPink performs zero automated legal or similarly significant profiling of natural persons.
2. **Lawful Bases, Unbundled Consent & Digital Age Threshold (Articles 6, 7, 8 & 25):** Optional processing must never be bundled with SignUp (`false` by default, Privacy by Default Art. 25(2)), consent withdrawal must be as easy as granting (Art. 7(3)), proof of consent must be immutable (Art. 7(1)), and age-of-consent compliance (Art. 8) must avoid collecting unnecessary real-world birthdates (data minimization Art. 5(1)(c)).
3. **Resolving Classic Architectural Tensions Cleanly:**
   - **Immutable `user_admin.audit_logs` vs. Art. 17 Erasure:** Append-only security logs (`REVOKE UPDATE, DELETE`) violate Art. 17 if they copy raw emails, display names, or IP prefixes into `old_state_enc`/`new_state_enc`.
   - **Shared Multi-Generational Lineages (`REPLAY_IMMUTABLE`) vs. Art. 17 Erasure:** Hard-deleting a Player's fictional RPG characters would corrupt other Players' family trees, co-parent lineages, and completed simulations.
   - **Encrypted PostgreSQL PITR Backups vs. Art. 17 Erasure:** Traditional row `DELETE` leaves recoverable PII in WAL archives and PITR snapshots unless backed by **per-user cryptographic erasure (crypto-shredding)**.
   - **`BANNED` & `RESTRICTED` Accounts vs. Statutory GDPR Rights:** Suspending or banning an account cannot strip a natural person of their statutory Art. 15–21 rights, nor may anti-abuse ban records remain indefinite without a bounded Art. 17(3)(e) legal hold.
   - **Strict 6-Page Public Allow-List ([ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)) & Eco Modus ([ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)):** GDPR self-service workflows must sit behind `frontend-gateway`'s default-deny login wall (never adding a 7th public webpage) and propagate downstream via durable NATS JetStream consumers so sleeping Eco Modus tiers (`gameplay-sheets`, `chat`, `statistics`) process erasures cleanly upon wake without losing events.

We therefore designate **`user-admin`** (`snet-user-admin`, Eco Modus **Tier 0 Always-On Core**) as PrincessPink's authoritative **GDPR Data-Subject Rights (DSR) & Privacy Coordinator**, backed by per-user quantum-safe cryptographic erasure, an append-only consent ledger, federated export/erasure orchestration, and automated storage-limitation retention enforcement.

---

## Decision

PrincessPink embeds **European GDPR (Regulation (EU) 2016/679) compliance by design and by default** into **`services/user-admin/`** (`user_admin.*` PostgreSQL 19+ schema, `libs/proto/princesspink/useradmin/v1/gdpr.proto`, `USERS_GOVERNANCE` NATS JetStream events, and `user-admin gdpr-sweep` retention automation) and coordinates privacy invariants across all 8 PostgreSQL 19+ schemas and 4 SQLite persistence patterns.

### 1. Personal Data Scope, Art. 9 Fictional-Character Boundary & Art. 22 Guarantee

1. **Clear Boundary Between Real-Person Personal Data (Art. 4(1)) and Fictional Simulation Data (Art. 9 Clarification):**
   - **Personal Data (Covered by GDPR):** Real-person account credentials and identifiers (`email`, `display_name`, MFA device metadata, truncated session IP prefix & user-agent hash, consent ledger, DSR statements, Group memberships, user-authored chat messages, user-authored Dynasty House Mottos/campaign presets, and user-to-character `owner_user_id` ownership links).
   - **Strictly Non-Art.-9 Fictional Simulation Data:** All simulated human biology—23-pair diploid genomes (`character_genomes`), blood types, health indicators, menstrual/fertility/Desire Points (`ADR-0020`), clinical female breast profiles (`ADR-0021`), and gamete SQLite files—models **fictional, deterministically generated RPG characters**, never real natural persons. PrincessPink collects **zero** real-person health, genetic, biometric, or sexual-orientation data under GDPR Art. 9. Arbitrary user image uploads are prohibited (`Concept §1.3`), and WebAuthn/Passkeys keep all device biometrics strictly on the user's hardware authenticator (storing only public keys on the server).
   - **De-Identified Research Data (`stats.*`, Recital 26):** `stats.cohort_subjects`, `stats.physiology_observations`, `stats.reproduction_events`, and `stats.pregnancy_outcomes` hold strictly anonymous fictional-character aggregates (keyed 48-byte `HMAC-SHA-384` hashes, zero user PII, mandatory `k >= 10` disclosure control) and therefore fall outside Art. 4(1) personal data. Only `stats.export_audits.scientist_user_id` links to a `SCIENTIST` account for security accountability.
2. **Zero Automated Legal Decision-Making or Profiling (Art. 22):**
   - PrincessPink performs **zero** automated individual decision-making or profiling producing legal or similarly significant effects on real users. All stochastic simulation mechanics affect fictional characters only. Account bans (`BanUser`), GM revocations (`RevokeGameMasterRole`), and GDPR dispute/objection resolutions (`AdminResolveGdprRequest`) require explicit human `SYSTEM_ADMIN` action with audited rationales. Automatic progressive login lockout (`failed_login_attempts`, `locked_until`) is strictly a temporary Art. 32 brute-force defense with automatic expiration and self-service password reset.
3. **Strictly Necessary Cookies Only (ePrivacy Directive Art. 5(3) + GDPR Art. 25(2)):**
   - PrincessPink uses **exclusively** strictly necessary security cookies (`pp_session`, `pp_refresh`, and pre-session CSRF cookie — `HttpOnly; Secure; SameSite=Strict`) and **zero** advertising cookies, third-party analytics trackers, social pixels, or external CDNs/fonts (enforced via strict CSP `default-src 'self'`). All cookies, their names, purposes, and lifetimes are disclosed transparently on `/privacy`.

---

### 2. Lawful Bases (Art. 6), Unbundled Consent Ledger (Art. 7) & Age Attestation (Art. 8)

| Processing Activity | GDPR Lawful Basis | Storage / Enforcement Mechanism | Opt-In / Withdrawal Behavior |
| :--- | :--- | :--- | :--- |
| **Account Creation, Auth, MFA, Session Security, Group Play & Chat Delivery** | **Art. 6(1)(b)** *(Performance of Contract)* | `user_admin.{users,mfa_credentials,sessions,groups,group_memberships}`, `chat.*`, `character_registry.*` | Necessary to deliver the requested service; ended via Art. 17 Account Erasure or paused via Art. 18 Restriction. |
| **Transparency Notice (`/privacy`), DSR Handling, Legal Holds & Breach Logging** | **Art. 6(1)(c)** *(Legal Obligation)* | `website.pages` (`privacy`), `user_admin.{user_consents,gdpr_requests,gdpr_recipient_acknowledgments}` | Privacy notice revision & `content_sha384` acknowledged at SignUp (non-consent transparency receipt per Art. 13/14). |
| **Brute-Force Protection, Token-Reuse Detection, Security `audit_logs`, `user_bans`, `stats.export_audits`** | **Art. 6(1)(f)** *(Legitimate Interests — Platform Security & Abuse Prevention)* | Truncated `/24`/`/48` `ip_prefix_enc`, zero-PII `audit_logs`, TTL-bounded `user_bans` | Documented Legitimate Interest Assessment (LIA) in `/privacy`; subject to Art. 21 Right to Object via `SubmitProcessingObjection`. |
| **Optional Community Attribution (`OPTIONAL_COMMUNITY_DISPLAY`)** | **Art. 6(1)(a)** *(Explicit Unbundled Consent)* | `user_admin.user_consents` (default **`false`** — Privacy by Default Art. 25(2)) | Never required for SignUp; toggled anytime via `UpdateConsent` (`user.consent.updated` hides attribution immediately). |
| **Optional Non-Essential Product Notices (`OPTIONAL_PRODUCT_COMMUNICATIONS`)** | **Art. 6(1)(a)** *(Explicit Unbundled Consent)* | `user_admin.user_consents` (default **`false`**) | Never required for SignUp; single-click withdrawal via `/account/privacy` (Art. 7(3)). |
| **Digital Age-of-Consent Threshold (`AGE_THRESHOLD_ATTESTED`)** | **Art. 8** + **Art. 5(1)(c)** *(Data Minimization)* | `user_admin.user_consents` recording boolean attestation + `MIN_USER_AGE_YEARS` threshold | Configurable (`MIN_USER_AGE_YEARS`, default **`16`**, operator-configurable to **`18`** for adult-only deployments). **Never collects or stores real-world dates of birth.** |

---

### 3. Complete Data-Subject Rights Architecture Inside `user-admin` (Articles 12–21)

#### 3.1 Per-User Quantum-Safe Cryptographic Erasure (`user_admin.user_erasure_keys`) & Zero-PII `audit_logs`

Extending [`ADR-0024`](ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) with **per-user crypto-shredding** solves the fundamental tension between Art. 17 erasure, PostgreSQL PITR backups, and immutable audit trails:

1. **Per-User 256-Bit PII DEK (`user_erasure_keys`):**
   - When `AuthService.Register` or `BootstrapSystemAdmin` creates a user, `user-admin` generates a unique cryptographically random **256-bit `user_pii_dek`** via `crypto/rand`, wraps it with `USER_ADMIN_KEK_FILE` using **`hpke.MLKEM1024P384()`** (`libs/crypto`), and persists it in **`user_admin.user_erasure_keys (user_id PK, wrapped_user_dek, wrap_alg, key_status = 'ACTIVE')`**.
   - All direct user PII columns in `user_admin.*`—`users.email_enc`, `users.display_name_enc`, `sessions.ip_prefix_enc`, `gm_promotion_requests.request_note_enc`, `email_change_tokens.new_email_enc`, `gdpr_requests.user_statement_enc`, and `gdpr_export_artifacts.payload_enc`—are encrypted via `ppenc1` AEAD using per-column **`HKDF-SHA-384`** subkeys derived from that user's `user_pii_dek` (bound to `(schema, table, column, row_id, user_id)` AAD).
   - Non-user structural governance columns (such as `groups.name_enc`, `audit_logs.{old_state_enc,new_state_enc,metadata_enc}`, `user_bans.reason_enc`, `outbox_events.payload_enc`) continue using the schema DEK ring (`user_admin.encryption_keys`) and **must never contain raw user PII**.
2. **Zero-PII `user_admin.audit_logs` Data-Minimization Invariant (Art. 5(1)(c) & Art. 17(3)(b)/(e)):**
   - Every `user_admin.audit_logs` writer (`internal/audit`) enforces a strict structural allow-list sanitizer: `old_state_enc`, `new_state_enc`, and `metadata_enc` record strictly non-PII UUIDv7 references (`user_id`, `group_id`, `request_id`), enums (`role`, `status`, `request_type`, `legal_hold_basis`), booleans (`email_changed`, `display_name_changed`, `mfa_enabled`), and policy versions—**never** raw emails, display names, IP prefixes, password hashes, MFA secrets, or personal prose.
   - Because `audit_logs` holds zero PII from inception, retaining `REVOKE UPDATE, DELETE` security accountability records until partition retention expiry (`GDPR_AUDIT_RETENTION_DAYS`, default `730 days`) never conflicts with Art. 17 erasure.
3. **Irreversible Crypto-Shredding + Live Scrubbing on Art. 17 Execution:**
   - Executing erasure inside an atomic PostgreSQL transaction:
     1. Shreds the per-user key: `UPDATE user_admin.user_erasure_keys SET wrapped_user_dek = NULL, key_status = 'SHREDDED', shredded_at = now() WHERE user_id = $1;` (irreversibly sealed by a `BEFORE UPDATE` trigger).
     2. Hard-deletes ephemeral/credential rows: `DELETE` from `mfa_credentials`, `mfa_recovery_codes`, `email_verification_tokens`, `password_reset_tokens`, `email_change_tokens`, and purges `gdpr_export_artifacts.payload_enc = NULL, purged_at = now()`.
     3. Scrubs `sessions` (`revoked_at = now(), revoked_reason = 'GDPR_ERASURE', ip_prefix_enc = NULL, user_agent_hash = '\x'`) and scrubs `gm_promotion_requests.request_note_enc` / `gdpr_requests.user_statement_enc`.
     4. Overwrites `user_admin.users` into a permanently sealed tombstone: `status = 'DELETED'`, `erased_at = now()`, `email_enc = <tombstone>`, **`email_bidx = <48 random CSPRNG bytes>`** (immediately releasing the real email address so it cannot be re-matched via `HMAC-SHA-384`), `display_name_enc = <tombstone "Deleted User">`, `password_hash_enc = <unmatchable CSPRNG tombstone>`, `mfa_enabled = false`, `email_verified_at = NULL`. A `BEFORE UPDATE` trigger forbids any `DELETED` user from ever returning to `ACTIVE` or authenticating again.
     5. If the user was restored in a future disaster-recovery PostgreSQL PITR clone, replaying the non-PII `SHREDDED` erasure manifest immediately re-shreds `user_erasure_keys` and re-applies tombstones, rendering historical backup PII cryptographically unrecoverable (aligned with CNIL / BSI / EDPB guidance).

#### 3.2 `SESSION_SCOPE_PRIVACY_ONLY` & Access Rights for `RESTRICTED` / `ERASURE_PENDING` / `BANNED` Accounts

- **`AccountStatus` Additive States:** `user_admin.users.status` adds **`RESTRICTED`** (Art. 18 processing restriction active) and **`ERASURE_PENDING`** (Art. 17 erasure scheduled inside grace period) alongside `ACTIVE`, `PENDING_VERIFICATION`, `SUSPENDED`, `LOCKED`, `BANNED`, and `DELETED`.
- **`SessionScope` Additive Scope (`SESSION_SCOPE_PRIVACY_ONLY`):**
  - Users whose account is `RESTRICTED` or `ERASURE_PENDING` can still sign in at `/auth/sign-in` (or keep a downgraded privacy session) strictly with `scope = PRIVACY_ONLY`.
  - Both `frontend-gateway` and `user-admin.AuthorizationService` confine `PRIVACY_ONLY` sessions exclusively to **`/account/privacy*`** and **`/api/v1/users/me/privacy/*`** (`AUTHORIZATION_ACTION_GDPR_SELF_SERVICE` — viewing status, downloading/requesting an Art. 15/20 export, rectifying data, lifting a restriction, or cancelling/accelerating erasure), rejecting all gameplay (`/sheets/*`, `/gm/*`), `/chat/*`, `/science/*`, `/portal/*`, and simulation actions with `403 Forbidden` / `codes.PermissionDenied` (and emitting **zero** Eco Modus gameplay/science wake events!).
  - `DELETED` accounts are unconditionally rejected on login, token refresh, and `AuthorizationService` (uniform anti-enumeration response on login).
- **Statutory Rights for `BANNED` Users (Art. 15–21 + Art. 17(3)(e) Balancing):**
  - `BANNED` users cannot log into the application, but retain statutory GDPR rights by contacting the Controller/DPO listed on public `/imprint` and `/privacy`.
  - An MFA-verified `SYSTEM_ADMIN` (with fresh `<= 5 min` MFA step-up) processes verified offline requests via `GdprService.AdminFulfillBannedUserDsr` (`/admin/users/gdpr*`).
  - When a `BANNED` user invokes Art. 17 erasure, `user-admin` executes full PII erasure (shredding `user_erasure_keys`, erasing `display_name`, MFA, sessions, chat, and gamification data) while optionally recording **`status = 'PARTIALLY_RETAINED_LEGAL_HOLD'`** with **`legal_hold_basis = 'ART_17_3_E_ABUSE_PREVENTION'`** to retain strictly a bounded-TTL ban-evasion record in `user_admin.user_bans` until `retention_expires_at` (default `12 months`), after which `gdpr-sweep` purges it automatically.

#### 3.3 Right of Access (Art. 15) & Data Portability (Art. 20) — Federated JSON Export

- **Self-Service Flow (`RequestDataExport` → `GetDataExportStatus` → `DownloadDataExport`):**
  - Requires fresh re-authentication (current password or fresh `<= 5 min` MFA step-up) to prevent mass PII exfiltration from a hijacked browser session.
  - Rate-limited to one active/pending export per user and a configurable cooldown (`GDPR_EXPORT_COOLDOWN`, default `24h`).
  - Produces a structured, UTF-8, machine-readable JSON document (`schema_version: "princesspink.gdpr.export.v1"`) containing:
    1. **`processing_manifest` (Art. 15(1)(a)–(h)):** Processing purposes, Art. 6 lawful bases, retention schedules, recipient/sub-processor categories, EU/EEA storage region, Art. 22 zero-automated-profiling notice, and right to lodge a complaint with a supervisory authority.
    2. **`user_admin` Section (Phase 1+):** Decrypted own profile (`email`, `display_name`, `role`, `status`, timestamps), MFA factor metadata (type, enrolled timestamp, friendly label — **never** raw TOTP secrets, password hashes, or recovery code hashes), session metadata (timestamps, truncated IP prefix, revocation reason — **never** refresh token hashes), full `user_consents` history, `gdpr_requests` history, own `group_memberships` & own `groups` names (redacting other members' PII per Art. 15(4) & Art. 20(4)), own `gm_promotion_requests` (redacting third-party notes), own `user_bans` summary, and user-scoped non-third-party `audit_logs` summary.
    3. **Federated Cross-Service Sections (Phase 2–4 via Consumer-Side `UserDataExportCollector` Interface):** `user-admin` defines a clean Go consumer-side interface `UserDataExportCollector` (mirroring `CharacterOwnershipVerifier` in `P1-13`). Phase 1 registers the local `user-admin` collector (`included_contexts: ["user_admin"]`); Phase 2 plugs in `character-registry` (owned characters & transfers, strictly applying 3-field `RedactedLineageNode` redaction on non-owned relatives per Art. 15(4)) and `chat-service` (user's own sent messages, blocks & preferences, redacting other users' messages per Art. 15(4)); Phase 4 plugs in `gamification-service` (own AD&D progression, XP ledger, presets) and `stats-aggregator` (for `SCIENTIST`: own `stats.export_audits`).
  - Sealed at rest in `user_admin.gdpr_export_artifacts.payload_enc` using the user's `user_pii_dek` (`ppenc1` AEAD) + `payload_sha384` integrity digest, with strict **`72-hour` TTL** (`expires_at`) after which `gdpr-sweep` unconditionally sets `payload_enc = NULL, purged_at = now()`.
  - Served exclusively behind the login wall with `Cache-Control: private, no-store`, `Vary: Cookie, Authorization`, and `Content-Disposition: attachment`.

#### 3.4 Right to Rectification (Art. 16), Restriction (Art. 18), Notification (Art. 19) & Objection (Art. 21)

- **Art. 16 Rectification:**
  - `UserService.UpdateProfile` rectifies `display_name` (validated against zero-violence/zero-nudity policy, audit-logged without raw PII, emitting `user.profile.rectified`).
  - **`UserService.RequestEmailChange` + `ConfirmEmailChange`** (new in Wave 1C `P1-22`/`P1-23`) provide verified self-service email rectification backed by `user_admin.email_change_tokens` (256-bit `crypto/rand` token stored as 48-byte `SHA-384` hash, 24h TTL, requiring current password + MFA if enabled, sending verification to the new address and security notice to the old address, atomically updating `email_enc`/`email_bidx`/`email_verified_at` via `RETURNING OLD, NEW`, and emitting `user.profile.rectified`).
  - **`GdprService.RequestRectificationReview`** enables contesting governance metadata (such as ban or role records) with optional Art. 18(1)(a) interim restriction while an MFA-verified `SYSTEM_ADMIN` reviews and resolves the ticket.
- **Art. 18 Restriction of Processing:**
  - `GdprService.RestrictProcessing` transitions `users.status → RESTRICTED` (recording statutory ground: `ACCURACY_CONTESTED`, `UNLAWFUL_PROCESSING_OPPOSED_ERASURE`, `LEGAL_CLAIMS_RETENTION`, or `PENDING_OBJECTION_VERIFICATION`), immediately revokes active gameplay/research sessions (`SESSION_REVOCATION_REASON_GDPR_RESTRICTED`), pauses any active Groups managed by a `GAME_MASTER` into `PAUSED_NO_GM` (`PauseActiveGroupsForGM`), emits `user.gdpr.processing_restricted`, and limits sessions strictly to `SESSION_SCOPE_PRIVACY_ONLY`.
  - `GdprService.LiftProcessingRestriction` restores `ACTIVE` status (recording mandatory Art. 18(3) prior user notification when lifted by an administrator) and emits `user.gdpr.processing_restriction_lifted`.
- **Art. 19 Downstream Notification & Fulfillment Tracking:**
  - Every completed rectification, erasure, or restriction publishes a strictly non-PII Protobuf event on NATS JetStream `USERS_GOVERNANCE` (`user.profile.rectified`, `user.gdpr.erasure.completed`, `user.gdpr.processing_restricted`, `user.gdpr.processing_restriction_lifted`), retained with `MaxAge >= 14 days` for durable pull consumers across sleeping Eco Modus tiers ([ADR-0018](ADR-0018-eco-modus-on-demand-microservice-activation.md)).
  - Downstream microservices call `GdprService.RecordRecipientErasureAck` (or emit completion events relayed into `user_admin.gdpr_recipient_acknowledgments`) so `user-admin` holds provable Art. 19 / Art. 5(2) completion records per bounded context.
- **Art. 21 Right to Object:**
  - `GdprService.SubmitProcessingObjection` creates a tracked `OBJECTION` DSR (`due_at = now() + 30 days`) with optional interim Art. 18(1)(d) processing restriction, reviewed and resolved via `GdprService.AdminResolveGdprRequest` (either upholding the objection and ceasing processing, or recording documented compelling legitimate grounds under Art. 21(1)).

---

### 4. PostgreSQL 19+ `user_admin.*` Schema Extensions (≥3NF, Strictly Acyclic, Encrypted)

All GDPR persistence lives inside `user-admin`'s isolated **`user_admin.*`** schema (`docs/domain/data-models.md` §5.1) with **0 foreign-key cycles**, strict ≥3NF normalization (zero multi-valued arrays), and `ADR-0024` column-level AEAD encryption:

| Table (Topological Level) | Key Columns & Constraints | Immutability / GDPR Protection |
| :--- | :--- | :--- |
| **`user_admin.users`** *(L0 — Amended)* | Expanded `status CHECK` adding `'RESTRICTED'`, `'ERASURE_PENDING'`; adds `erased_at TIMESTAMPTZ` with `CHECK ((status = 'DELETED' AND erased_at IS NOT NULL) OR (status <> 'DELETED' AND erased_at IS NULL))`; `email_enc`/`display_name_enc` encrypted via per-user `user_pii_dek`. | **`BEFORE UPDATE` trigger** seals `OLD.status = 'DELETED'` permanently (irreversible tombstone). |
| **`user_admin.sessions`** *(L1 — Amended)* | Expanded `session_scope CHECK` adding `'PRIVACY_ONLY'`; `ip_prefix_enc` nullable & encrypted via per-user `user_pii_dek` (scrubbed on erasure; purged after `GDPR_SESSION_RETENTION_DAYS`). | Enables Art. 15–21 self-service during `RESTRICTED` / `ERASURE_PENDING` without unlocking gameplay/science. |
| **`user_admin.user_bans`** *(L1 — Amended)* | Adds nullable `retention_expires_at TIMESTAMPTZ` for Art. 17(3)(e) bounded anti-evasion retention after banned-user erasure. | Automatically purged/scrubbed by `gdpr-sweep` once `retention_expires_at <= now()`. |
| **`user_admin.user_erasure_keys`** *(L1 — NEW)* | `user_id UUID PRIMARY KEY REFERENCES users(id)`, `wrapped_user_dek BYTEA`, `wrap_alg TEXT NOT NULL`, `key_status TEXT NOT NULL DEFAULT 'ACTIVE' CHECK (key_status IN ('ACTIVE','SHREDDED'))`, `created_at`, `shredded_at`; `CHECK` binding `ACTIVE ↔ wrapped_user_dek NOT NULL` and `SHREDDED ↔ wrapped_user_dek NULL AND shredded_at NOT NULL`. | `REVOKE DELETE`; **`BEFORE UPDATE` trigger** permanently seals `SHREDDED` (quantum-safe per-user crypto-shredding). |
| **`user_admin.user_consents`** *(L1 — NEW)* | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `user_id UUID NOT NULL REFERENCES users(id)`, `purpose TEXT NOT NULL CHECK (purpose IN ('PRIVACY_NOTICE_ACKNOWLEDGED','AGE_THRESHOLD_ATTESTED','OPTIONAL_COMMUNITY_DISPLAY','OPTIONAL_PRODUCT_COMMUNICATIONS'))`, `granted BOOLEAN NOT NULL`, `policy_version TEXT NOT NULL`, `policy_content_sha384 TEXT NOT NULL`, `source TEXT NOT NULL CHECK (source IN ('SIGN_UP','ACCOUNT_PRIVACY_UI','API','ADMIN_RECORDED'))`, `recorded_at TIMESTAMPTZ NOT NULL DEFAULT now()`. | **`REVOKE UPDATE, DELETE`** (append-only Art. 7(1) proof ledger; zero raw PII columns; latest row per `(user_id, purpose)` is current effective state). |
| **`user_admin.email_change_tokens`** *(L1 — NEW)* | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `user_id UUID NOT NULL REFERENCES users(id)`, `new_email_enc BYTEA NOT NULL` *(per-user `user_pii_dek`)*, `new_email_bidx BYTEA NOT NULL` *(48-byte `HMAC-SHA-384`)*, `bidx_key_version SMALLINT NOT NULL DEFAULT 1`, `token_hash BYTEA NOT NULL UNIQUE` *(48-byte `SHA-384`)*, `expires_at TIMESTAMPTZ NOT NULL`, `used_at TIMESTAMPTZ`, `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`. | Hard-deleted immediately on Art. 17 erasure or 7 days after expiry via `gdpr-sweep`. |
| **`user_admin.gdpr_requests`** *(L1 — NEW)* | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `user_id UUID NOT NULL REFERENCES users(id)`, `request_type TEXT NOT NULL CHECK (request_type IN ('ACCESS_EXPORT','RECTIFICATION','ERASURE','RESTRICTION','OBJECTION'))`, `status TEXT NOT NULL CHECK (status IN ('PENDING','IN_PROGRESS','GRACE_PERIOD','COMPLETED','REJECTED','CANCELLED','PARTIALLY_RETAINED_LEGAL_HOLD'))`, `grounds_code TEXT`, `user_statement_enc BYTEA` *(per-user `user_pii_dek`; nulled on erasure)*, `resolution_reason_enc BYTEA` *(non-PII schema DEK)*, `legal_hold_basis TEXT CHECK (...)`, `requested_by_actor_id UUID NOT NULL REFERENCES users(id)`, `resolved_by_admin_id UUID REFERENCES users(id)`, `requested_at`, `due_at` *(default `+30d`)*, `extended_due_at` *(max `+90d`)*, `execute_after` *(erasure grace period)*, `completed_at`, `updated_at`. | `REVOKE DELETE`; partial `UNIQUE (user_id, request_type) WHERE status IN ('PENDING','IN_PROGRESS','GRACE_PERIOD')`; `(status, execute_after)` index for `gdpr-sweep`; `(status, due_at)` index for Art. 12(3) SLA monitoring. |
| **`user_admin.gdpr_export_artifacts`** *(L2 — NEW)* | `id UUID PRIMARY KEY DEFAULT uuidv7()`, `request_id UUID NOT NULL UNIQUE REFERENCES gdpr_requests(id)`, `user_id UUID NOT NULL REFERENCES users(id)`, `export_format TEXT NOT NULL DEFAULT 'JSON_V1'`, `export_schema_version TEXT NOT NULL`, `included_contexts_json JSONB NOT NULL`, `payload_enc BYTEA` *(per-user `user_pii_dek`; nulled on purge)*, `payload_sha384 TEXT`, `payload_size_bytes BIGINT`, `generated_at`, `expires_at` *(default `+72h`)*, `downloaded_at`, `purged_at`; `CHECK` binding `purged_at IS NULL ↔ payload_enc IS NOT NULL`. | Automatic 72h purge via `gdpr-sweep` and immediate purge on Art. 17 erasure. |
| **`user_admin.gdpr_recipient_acknowledgments`** *(L2 — NEW)* | `request_id UUID NOT NULL REFERENCES gdpr_requests(id)`, `recipient_service TEXT NOT NULL CHECK (recipient_service IN ('character-registry','chat-service','gamification-service','website-service','stats-aggregator'))`, `status TEXT NOT NULL CHECK (status IN ('PENDING','ACKNOWLEDGED','FAILED'))`, `service_version TEXT`, `acknowledged_at`, `updated_at`, `PRIMARY KEY (request_id, recipient_service)`. | Tracks Art. 19 cross-service erasure/restriction propagation cleanly across Eco Modus tiers. |

---

### 5. Cross-Bounded-Context GDPR Orchestration Matrix (All 8 Schemas & 4 SQLite Patterns)

```mermaid
sequenceDiagram
    participant User as Authenticated User Browser
    participant GW as frontend-gateway (Login Wall)
    participant UA as user-admin (GdprService · Tier 0)
    participant PG as PostgreSQL 19+ (user_admin.*)
    participant Bus as NATS JetStream (USERS_GOVERNANCE)
    participant CR as character-registry (Tier 2)
    participant Chat as chat-service (Tier 3)
    participant Gam as gamification-service (Tier 2)

    User->>GW: POST /api/v1/users/me/privacy/erasure (Password + MFA + CSRF)
    GW->>UA: gRPC GdprService.RequestAccountErasure
    UA->>PG: Atomic TX: users.status=ERASURE_PENDING, revoke sessions, pause GM Groups, INSERT gdpr_requests (execute_after=+7d), INSERT outbox
    UA->>Bus: Publish user.session.revoked + user.gdpr.erasure.requested
    Bus-->>GW: Evict JWT / close wss:// (downgrade future auth to PRIVACY_ONLY during grace window)
    UA-->>User: 202 Accepted (grace_period_ends_at, cancellation & export instructions)

    Note over UA,PG: After grace period expires (or immediate execution in local/dev) via user-admin gdpr-sweep
    UA->>PG: Atomic TX: SHRED user_erasure_keys (wrapped_user_dek=NULL), DELETE MFA/tokens, scrub sessions/notes, tombstone users (status=DELETED, random email_bidx), seed gdpr_recipient_acknowledgments, INSERT outbox
    UA->>Bus: Publish user.gdpr.erasure.completed (non-PII user_id UUIDv7 + request_id)
    Bus-->>CR: Durable consumer: SET owner_user_id=NULL (preserve shared lineages & REPLAY_IMMUTABLE), cancel PENDING transfers/agreements, scrub user notes -> RecordRecipientErasureAck
    Bus-->>Chat: Durable consumer: DELETE prefs/read_markers/blocks, redact sent messages.body_enc -> RecordRecipientErasureAck
    Bus-->>Gam: Durable consumer: DELETE/scrub player_class_profiles, mottos, presets -> RecordRecipientErasureAck
```

| Bounded Context (Schema / Store) | Personal Data Stored | Art. 17 Erasure Action (on `user.gdpr.erasure.completed`) | Art. 15/20 Export Scope |
| :--- | :--- | :--- | :--- |
| **`user_admin.*`** *(Phase 1)* | Account PII, MFA, sessions, consents, groups, governance notes | **Immediate:** Shred `user_erasure_keys`; hard-delete MFA/tokens; scrub sessions/notes; tombstone `users` (`DELETED`, random `email_bidx`); bounded legal hold only if `BANNED` (Art. 17(3)(e)). | Full own profile, metadata, consents, DSRs, own memberships & non-third-party audit summary. |
| **`character_registry.*`** *(Phase 2)* | Ownership link (`owner_user_id`), pending transfers/agreements, free-text notes (`offer_note_enc`, `reason_enc`) | **Detach & Anonymize (Preserving Shared Lineages):** Set `characters.owner_user_id = NULL` (converting remaining characters into unowned NPCs so other Players' family trees & `REPLAY_IMMUTABLE` histories stay intact), cancel `PENDING` `character_transfers` & `ownership_agreements`, and scrub user-authored free-text notes. Users are prompted pre-erasure to gift desired characters via `/sheets/transfers` first. | Owned characters' sheets, generation metadata, and transfers (strictly 3-field `RedactedLineageNode` for non-owned relatives per Art. 15(4)). |
| **`chat.*`** *(Phase 2)* | `user_world_preferences`, `channel_read_markers`, `user_blocks`, `messages.body_enc` | Hard-delete `user_world_preferences`, `channel_read_markers`, and `user_blocks`; overwrite `messages.body_enc` for `sender_user_id` with tombstone ciphertext & `is_redacted = true` (preserving channel structure without retaining user text). | User's own sent messages, preferences, and block list (excluding other users' DM messages/identities per Art. 15(4)). |
| **`gamification.*`** *(Phase 4)* | `player_class_profiles` (mottos/crests), progress, presets, codex, `xp_ledger` | Delete/anonymize `player_class_profiles`, `player_class_progress`, `xp_daily_caps`, `gm_campaign_presets`, and `dynasty_house_{crest,motto}_enc`; strip user attribution from `dynasty_almanacs`. | Own class levels, XP ledger, unlocks, codex entries, and GM presets. |
| **`stats.*`** *(Phase 4)* | Biological tables: **ZERO user PII** (Recital 26 anonymous fictional-character aggregates). `export_audits.scientist_user_id` & `research_change_requests.submitted_by_user_id` / `research_change_status_history.actor_user_id`: UUIDv7 accountability/authorship refs only (`ppenc1` rationales/citations contain zero user PII). | **Zero mutation to biological cohorts** (not personal data); `stats.export_audits` retains only now-unlinked `scientist_user_id` UUIDv7 until partition expiry under Art. 6(1)(f)/17(3)(e); **`stats.research_change_requests.submitted_by_user_id` and `stats.research_change_status_history.actor_user_id` are nulled (`NULL`)** so de-identified peer-reviewed scientific citations and model-change provenance remain intact without retaining user identity (`stats-aggregator` calls `RecordRecipientErasureAck`). | For `SCIENTIST`: own `stats.export_audits` history & own `stats.research_change_requests` / `citations` (excluding third-party proposals/reviewers per Art. 15(4)); no microdata (`k >= 10` anonymous). |
| **`website.*` & `sysadmin.*`** *(Phase 2 & 5)* | `SYSTEM_ADMIN` author/operator UUIDv7 provenance (`author_user_id`, `requested_by_admin_id`) | Sole remaining `SYSTEM_ADMIN` cannot self-erase (`FailedPrecondition`, Art. 17(3)(b)); if a secondary `SYSTEM_ADMIN` erases after offboarding, UUIDv7 provenance remains unlinked to any real person (`user_erasure_keys` shredded). | Own operator publication/execution ID summary (zero secrets or other users' data). |
| **SQLite Stores (4 Patterns)** | **ZERO real-user PII** (fictional gamete DNA & read-only scientific curves) | **Zero action needed** (fictional gametes contain zero natural-person PII; expired ejaculation cohorts are already crypto-shredded on TTL per `ADR-0024`). | None (no real-person PII). |

---

### 6. Storage Limitation Retention Schedule (Art. 5(1)(e)), EU Residency (Chapter V) & Breach Readiness (Art. 33–34)

1. **Automated Retention Enforcement (`user-admin gdpr-sweep` CLI & Background Worker):**
   `services/user-admin` runs a PostgreSQL advisory-locked / `FOR UPDATE SKIP LOCKED` periodic sweeper (also invocable manually/via CronJob as `user-admin gdpr-sweep`) enforcing explicit typed `libs/config` retention limits:
   - `email_verification_tokens`, `password_reset_tokens`, `email_change_tokens`: hard-deleted **7 days** after `expires_at`.
   - `gdpr_export_artifacts`: `payload_enc` purged (`NULL`, `purged_at = now()`) **72 hours** after `generated_at`.
   - `sessions`: expired or revoked rows hard-deleted after **`GDPR_SESSION_RETENTION_DAYS`** (default **`30 days`**).
   - `gdpr_requests` (`ERASURE` in `GRACE_PERIOD`): automatically executed when `execute_after <= now()` (default **`GDPR_ERASURE_GRACE_PERIOD = 168h` [7 days]** in cloud; configurable `0s` in `local`/`dev`; strictly `< 30 days` per Art. 12(3)).
   - Terminal `gm_promotion_requests` & `group_invitations`: personal notes scrubbed **90 days** after terminal resolution.
   - `user_bans` with `retention_expires_at` (post-erasure Art. 17(3)(e) legal hold): scrubbed/purged once `retention_expires_at <= now()` (default **365 days**).
   - Non-PII `user_admin.audit_logs`: retained per **`GDPR_AUDIT_RETENTION_DAYS`** (default **`730 days`** / 2 years; dropped cleanly by declarative PostgreSQL 19 monthly partition in Phase 5).
2. **Authenticated Self-Service UI/UX Without Breaking the 6-Page Public Allow-List ([ADR-0013](ADR-0013-static-website-service-and-public-results-presentation.md)):**
   - Public `/privacy` (Page 3 of the strict 6-page public allow-list) serves Art. 13/14 transparency notices (including operator/DPO identity, lawful bases, retention schedule, strictly-necessary cookies list, EU/EEA region, sub-processors, supervisory-authority complaint notice, revision number, `published_at`, and `content_sha384`).
   - All authenticated users (`PLAYER`, `GAME_MASTER`, `SCIENTIST`, `SYSTEM_ADMIN` — including `RESTRICTED` and `ERASURE_PENDING` users under `SESSION_SCOPE_PRIVACY_ONLY`) manage consents, email rectification, Art. 15/20 JSON exports, Art. 18 processing restriction, Art. 21 objections, and Art. 17 account erasure strictly behind the login wall at **`/account/privacy*`** (`/api/v1/users/me/privacy/*`, `Cache-Control: private, no-store`, CSRF protected).
   - MFA-verified `SYSTEM_ADMIN` operators oversee DSR deadlines, Art. 21 objections, Art. 12(3) extensions, and offline `BANNED`-user DSRs at **`/admin/users/gdpr*`** (`/api/v1/admin/users/gdpr/*`).
3. **EU/EEA Cloud Data Residency (GDPR Chapter V, Art. 44–49):**
   - Production EU deployments provision Azure AKS, Azure Database for PostgreSQL 19+ Flexible Server, **Azure Key Vault Premium** (FIPS 140-3 Level 3 HSM-backed keys), Azure Blob Storage, Azure Container Registry, and Azure Monitor strictly in **EU/EEA Azure regions**, targeting **`swedencentral`** (Sweden Central, with EU paired geo-backup region **`swedensouth`**) as the primary hosting region where required PostgreSQL 19+ GA and compute SKUs are available—falling back to **`germanywestcentral`** (Frankfurt) or **`westeurope`** (Netherlands) if needed (see [`docs/PHASE5_AZURE_GITHUB_CHECKLIST.md` §6.2](../PHASE5_AZURE_GITHUB_CHECKLIST.md#62-target-azure-region-sweden-central-swedencentral--postgresql-19-availability)). Any external transactional SMTP relay must reside in the EU/EEA or execute EU Standard Contractual Clauses (SCCs) disclosed on `/privacy`.
4. **72-Hour Data Breach Readiness (Art. 33–34):**
   - `ADR-0024` Double CMK Disk Encryption + `libs/crypto` per-user `ppenc1` AEAD column encryption directly supports **Art. 34(3)(a)** (state-of-the-art encryption rendering compromised ciphertext unintelligible to unauthorized parties).
   - Security anomaly events (`AUTH_TOKEN_REUSE_DETECTED`, `REGISTRATION_PRIVILEGE_REJECTED`, `BOOTSTRAP_REPLAY_REJECTED`), `libs/logging` `correlation_id` trails, and `user_admin.audit_logs` feed alerting and the Phase 5 `docs/runbooks/` 72-hour GDPR supervisory-authority & data-subject breach notification runbook.

---

## Options Considered

| Option | Description | Evaluation |
| :--- | :--- | :--- |
| **1. `user-admin` as Authoritative GDPR Coordinator + Per-User ML-KEM-1024-Wrapped PII DEK Crypto-Shredding + Event-Driven Cross-Service Erasure & Federated Export** | Embed `GdprService`, 6 normalized `user_admin.*` tables, per-user `user_erasure_keys` crypto-shredding, zero-PII `audit_logs`, `PRIVACY_ONLY` session scope, `gdpr-sweep` retention sweeper, and `USERS_GOVERNANCE` durable events directly into `user-admin` from Phase 1 Wave 1C. | **Selected.** Covers every GDPR Chapter III right (Art. 12–22) natively in pure Go without adding a separate Tier 0 service; guarantees cryptographic erasure across PostgreSQL PITR backups (`ADR-0024`); preserves shared `REPLAY_IMMUTABLE` lineages & `stats.*` cohorts; respects the 6-page public allow-list (`ADR-0013`) and Eco Modus (`ADR-0018`). |
| **2. Dedicated Standalone `gdpr-service` Microservice** | Deploy an extra always-on microservice in its own namespace/subnet that calls `user-admin` and all other services to manage consents and erasures. | **Rejected.** Splits core identity, authentication, session revocation, consent capture at SignUp, and `users` table ownership across two Tier 0 services, adding unnecessary distributed transactions and operational overhead during Phase 1 while `user-admin` already owns all identity PII. |
| **3. Hard `DELETE FROM user_admin.users` + Cascading Character Deletion** | Physically delete user rows and hard-delete all characters owned by the erased user across `character_registry.*`. | **Rejected.** Destroys other Players' multi-generational family trees, co-parent lineages, and `REPLAY_IMMUTABLE` biological histories (harming the rights of other Players), breaks FK integrity on non-PII accountability ledgers, and still leaves plaintext/schema-key-encrypted PII recoverable inside PostgreSQL PITR backups. |
| **4. Soft-Delete Flag (`deleted_at`) Without Crypto-Shredding or Scrubbing** | Mark `users.status = 'DELETED'` while leaving `email_enc`, `display_name_enc`, sessions, and chat bodies intact in PostgreSQL. | **Rejected.** Fails GDPR Art. 17 (Right to Erasure) and Art. 5(1)(e) (Storage Limitation) because personal data remains indefinitely retained and decryptable by the controller. |
| **5. Third-Party Consent Management Platform (CMP) / SaaS Privacy Portal** | Embed external JavaScript CMP widgets or third-party SaaS DSR portals. | **Rejected.** Violates PrincessPink's pure-Go self-hosted architecture (`ADR-0011`), strict zero-external-script CSP (`ADR-0013`), and data-minimization goals by introducing third-party sub-processors and cross-site trackers where strictly necessary cookies require no third-party CMP. |

---

## Rationale & Alignment with PrincessPink Requirements

1. **Zero-Rework Phase 1 Foundation (`docs/ROADMAP.md` Wave 1C):** Designing GDPR directly into `user-admin` before `P1-10`–`P1-16` are implemented prevents costly post-hoc schema rewrites, retroactive key-hierarchy migrations, or scrubbing PII out of already-deployed append-only `audit_logs`.
2. **Synergy With `ADR-0024` Quantum-Safe Encryption:** Reusing `libs/crypto` (`hpke.MLKEM1024P384()`, `HKDF-SHA-384`, `ppenc1` AEAD, `HMAC-SHA-384`, `SHA-384`) for per-user PII DEKs delivers both post-quantum confidentiality and instant cryptographic erasure across live storage and backups with zero new external dependencies (`CGO_ENABLED=0`).
3. **Preserves Every PrincessPink Domain Invariant:**
   - **6-Page Public Allow-List (`ADR-0013`):** Zero 7th public webpage; `/privacy` carries Art. 13/14 notices while `/account/privacy*` sits behind the login wall.
   - **Immutable Lineages & `REPLAY_IMMUTABLE` (`Concept §2.8`):** Detaching `owner_user_id = NULL` on erasure preserves shared multi-generational family trees without retaining personal data of the erased user.
   - **De-Identified Research (`ADR-0015`):** `stats.*` remains strictly anonymous (`HMAC-SHA-384`, `k >= 10`), protecting scientific reproducibility while upholding GDPR Recital 26.
   - **Eco Modus Compatibility (`ADR-0018`):** `user-admin` stays Always-On Tier 0 so GDPR requests are accepted immediately at `0 ms`, while durable NATS JetStream consumers propagate erasures reliably to sleeping Tiers 1–4 when they wake.

---

## Consequences

### Positive
- Complete, auditable technical foundation for European GDPR compliance (Articles 5–9, 12–22, 25, 30, 32–34, 44–49) from the very first deployed microservice (`user-admin`).
- Per-user quantum-safe crypto-shredding (`user_admin.user_erasure_keys`) + live scrubbing makes erased user PII cryptographically unrecoverable even in historical PostgreSQL PITR backups.
- Strict zero-PII `audit_logs` design satisfies both immutable security auditing and GDPR Art. 17 erasure simultaneously.
- `SESSION_SCOPE_PRIVACY_ONLY` guarantees `RESTRICTED` and `ERASURE_PENDING` users retain self-service access to statutory rights without unlocking gameplay or waking Eco Modus tiers.
- Automated `gdpr-sweep` retention enforcement eliminates unbounded buildup of expired tokens, sessions, export archives, and legal-hold expiry records.

### Trade-offs & Operational Notes
- **Per-User DEK Lookup Overhead:** Reading or writing a user's direct PII in `user-admin` requires unwrapping `user_erasure_keys.wrapped_user_dek` once per operation (or caching safely in a short-TTL in-memory LRU immediately evicted on `user.gdpr.erasure.completed` and zeroed on eviction), adding minor CPU overhead (`< 0.5 ms` with ML-KEM-1024 / cached DEK) strictly isolated to `user-admin`.
- **Backup Restoration Replay Discipline:** Phase 5 PITR disaster-recovery runbooks (`docs/runbooks/`) must include replaying the non-PII `SHREDDED` erasure manifest (`user_erasure_keys` where `key_status = 'SHREDDED'`) before reopening traffic after any backup restore, ensuring erased users never reappear from older snapshots.
- **Operator Legal Responsibility:** PrincessPink provides the complete technical GDPR architecture, default templates, and automated controls; each deployment operator remains the legal **Data Controller** responsible for populating accurate operator/DPO identity, sub-processor disclosures, and jurisdiction-specific retention notices on `/imprint` and `/privacy` during Stage 7 setup (`docs/SETUP.md`) prior to public launch.
- **Phased Cross-Service Rollout:** Phase 1 Wave 1C (`P1-22`, `P1-23`, `P1-24`, `P1-10`–`P1-16`) delivers the full `user-admin` GDPR engine, contracts, schemas, crypto-shredding, consent ledger, email rectification, own-schema export, erasure/restriction/objection workflows, and `gdpr-sweep`; Phase 2 adds `/account/privacy*` + `/admin/users/gdpr*` UIs in `frontend-gateway`/`frontend-website` and downstream erasure/export handlers in `character-registry` & `chat-service`; Phase 4 wires `gamification-service` & `stats-aggregator` export audits; Phase 5 completes EU-region AKS IaC defaults and the 72-hour breach-response & post-PITR erasure-replay runbooks.
