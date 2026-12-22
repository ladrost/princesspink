# `services/user-admin` — Identity, Auth, RBAC, Group Governance & GDPR Microservice

- **Module Path:** `github.com/ladrost/princesspink/services/user-admin`
- **Service Version:** [`VERSION`](VERSION) (`0.2.1`, release tag format `user-admin/v<VERSION>`)
- **Changelog:** [`CHANGELOG.md`](CHANGELOG.md)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off` in CI; optional local gitignored `go.work`; Linux-only static `GOOS=linux` `CGO_ENABLED=0` binaries per [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Kubernetes Namespace / Private Subnet:** `user-admin` / `snet-user-admin` ([`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md))
- **Eco Modus Tier:** `Tier 0 — Always-On Core` (`core`, [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md))
- **Governing Specifications:** [`docs/Concept.md`](../../docs/Concept.md), [`docs/domain/data-models.md` §5.1](../../docs/domain/data-models.md#51-bounded-context-1--identity-auth-rbac--group-governance-user_admin), [`docs/architecture/c4-model.md`](../../docs/architecture/c4-model.md), [`docs/SETUP.md`](../../docs/SETUP.md), [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md) *(full ADR list in [Related ADRs](#related-adrs))*

---

## Purpose & Bounded Responsibility

`services/user-admin` is PrincessPink's Always-On Tier 0 bounded context governing **identity, authentication, 4-role RBAC, campaign Group governance, Eco Modus policy/role presence, and European GDPR (Regulation (EU) 2016/679) Data-Subject Rights** inside private Kubernetes namespace/subnet `user-admin` / `snet-user-admin`.

Key domain and security invariants enforced by this service:

- **4-Role RBAC & Exclusivity (`ADR-0010`, `ADR-0015`, `ADR-0017`):** Public `/auth/sign-up` accepts strictly `PLAYER` or `SCIENTIST`; `PLAYER` → `GAME_MASTER` promotion occurs exclusively through peer `GM_PROMOTION_REQUEST` (`requester != target`), except the one-time `SYSTEM_ADMIN` nomination when `active_gm_count == 0`; `SYSTEM_ADMIN` is provisioned strictly via sealed first-run `user-admin bootstrap` and obeys hard single-role exclusivity (no character ownership, Groups, chat, `/science/*`, or simulation starts); and `SCIENTIST` is strictly read-only, non-PII, and barred from all gameplay, Groups, chat, and simulation starts.
- **Zero-Violence / Zero-Nudity & Non-Coupling:** Validates display names and Group titles against PrincessPink's Content & Safety Policy; holds no direct database links to gameplay/simulation/statistics schemas (`character_registry.*`, `website.*`, `chat.*`, `stats.*`) and delegates cross-context checks to consumer-side ports (`CharacterOwnershipVerifier`, `UserDataExportCollector`).
- **Quantum-Safe Cryptography & EU GDPR (`ADR-0024`, `ADR-0025`):** Encrypts direct user PII under per-user HPKE `ML-KEM-1024+P-384`-wrapped DEKs (`user_erasure_keys`) for irreversible Art. 17 crypto-shredding while preserving zero-PII `user_admin.audit_logs`, unbundled Art. 7 consents, Art. 8 boolean age attestation, Art. 15/20 `72h` encrypted exports, Art. 16 email rectification, Art. 18 `SESSION_SCOPE_PRIVACY_ONLY` confinement, and advisory-locked `gdpr-sweep` retention enforcement.

### Package Layout

| Package | Responsibility |
| :--- | :--- |
| **`cmd/user-admin`** | CLI entrypoint dispatching `serve`, `migrate`, `bootstrap` (sealed `SERIALIZABLE` first-run `SYSTEM_ADMIN` setup), `admin-recover-mfa` (two-person break-glass MFA reset), `gdpr-sweep` (advisory-locked Art. 5(1)(e) retention and due scheduled erasure CronJob with `--dry-run`), `healthcheck` (loopback `/readyz` probe for `distroless/static` containers), and `version` with `-ldflags` build metadata and ordered Eco Modus `SIGTERM` graceful drain. |
| **`cmd/localsetup`** | Local-only helper CLI (`init-jwt-key`, `verify`) supporting `make setup-local` and `make setup-verify` without bundling dev-only keygen or test probes into the production `distroless/static` container image. |
| **`internal/config`** | Typed operational config embedding `libs/config` (`ServiceInfo`, `ServerConfig`, `PostgresConfig`, `EncryptionConfig` prefixed with `USER_ADMIN_`, `NATSConfig`, `TelemetryConfig`, `LogConfig`, `EcoModeConfig`) plus OWASP Argon2id, `ML-DSA-65` JWT, role/MFA policy, outbox, EU GDPR retention/sweep settings, `UpstreamClientsConfig` (mandatory cloud Phase 2 PQ Hybrid mTLS gRPC endpoints & timeouts), and minimal CLI job subsets (`LoadMigrate`, `LoadBootstrap` with `BOOTSTRAP_ADMIN_*_FILE`, `LoadAdminRecoverMFA`, `LoadGDPRSweep`). *(Zero biological/scientific magic constants.)* |
| **`internal/crypto`** | Quantum-safe domain cryptography engine built on `libs/crypto` with strict zero-PII redaction: OWASP Argon2id + `ppenc1` AEAD password hasher with concurrency semaphore & dummy-hash equalization, per-user HPKE `ML-KEM-1024+P-384` PII DEK crypto-shredding manager (`user_erasure_keys`, `ErrUserKeyShredded`), `ML-DSA-65` (+ transitional `EdDSA`) JWT signer/verifier with overlapping `kid` rotation & `GetJwks`, 256-bit `crypto/rand` `SHA-384` opaque tokens & `HMAC-SHA-384` blind indexes (incl. Art. 17 48-byte CSPRNG replacement), and RFC 6238 TOTP / pure-Go WebAuthn / single-use recovery-code MFA engines. |
| **`internal/domain`** | Pure, zero-I/O domain entities, enumerations (`Role`, `AccountStatus`, `SessionScope`, `GroupStatus`, `GmPromotionStatus`, `EcoModeProfile`, `EcoTier`, `ConsentPurpose`, `GdprRequestType`, `GdprRequestStatus`, `AuthorizationAction` incl. `STATS_CHANGE_REQUEST_SUBMIT`/`REVIEW`, `SimulationScope`), `SimDate` (`dd/MM/YYYY`), bounded `SimulationConfig`, `EcoModePolicy` & `[15m, 24h]` wake-pin validators, email/password/cloud-bootstrap-password/zero-violence-zero-nudity display & Group-name validators, GDPR policy validators, invariants, and sentinel errors (incl. `ErrUpstreamUnavailable`, `ErrUpstreamAborted`). |
| **`internal/repository`** | Embedded forward-only PostgreSQL 19+ SQL migrations across all 23 `user_admin.*` tables, PG 19+ pre-flight baseline verifier, `USER_ADMIN_KEK_FILE` HPKE `ML-KEM-1024+P-384` schema DEK initialization (`ON CONFLICT DO SELECT`), strict ADR-0025 zero-PII structural audit sanitizer (`SanitizeAuditEntry` & `SanitizeAuditMap`), PostgreSQL 19 `RETURNING OLD, NEW` encrypted audit recorder, `FOR UPDATE SKIP LOCKED` transactional encrypted outbox store, and parameterized repositories for users (incl. `UpdateUserEmail`), per-user erasure keys (`user_erasure_keys`), append-only GDPR Art. 7/8 consents (`user_consents`), single-use auth and Art. 16 `email_change_tokens` tokens, rotating sessions / Eco Modus presence, MFA credentials / recovery codes, campaign Groups/memberships/invitations, governance state (`system_state`, `gm_promotion_requests`, `user_bans`), singleton `eco_mode_policies` (Tier 3 `_ppenc` JSONB `pin_reason` encryption), and GDPR DSR/export persistence (`GdprRepository`). |
| **`internal/outbox`** | Post-Quantum Hybrid TLS 1.3 NATS JetStream connector and transactional outbox relay worker publishing decrypted `EventEnvelope` payloads to `USERS_GOVERNANCE` with `Nats-Msg-Id` deduplication and W3C Trace Context headers. |
| **`internal/service`** | Narrow consumer-side persistence/audit/outbox/challenge/presence/character-verifier/GDPR ports (`CharacterOwnershipVerifier` + `Phase1CharacterOwnershipVerifierStub`, `UserDataExportCollector`, `GdprSLAMetricsRecorder`), foundation readiness wiring, `AuthService` (public `PLAYER`/`SCIENTIST` SignUp with GDPR Art. 7/8 consents & per-user `user_erasure_keys`, progressive lockout, anti-enumeration parity, `PRIVACY_ONLY` / `BOOTSTRAP_ONBOARDING_ONLY` session scopes, rotating refresh sessions with family reuse revocation, MFA/WebAuthn step-up, password recovery, JWKS, and Eco Modus two-state role presence), `UserService` (`GetUser`, `UpdateProfile`, verified Art. 16 `RequestEmailChange`/`ConfirmEmailChange`, TOTP/WebAuthn enrollment, `DisableMfa`, `RegenerateRecoveryCodes` — intentionally omitting any generic `UpdateUserRole` RPC), `GroupService` (GM-only campaign lifecycle, bounded `simulation_config`, mandatory `dd/MM/YYYY` `SimDate`, 256-bit `SHA-384` invitations, 1-PC-per-Player & unique-character seat invariants, `IN_GROUP` transfer/reversal seat hand-offs, unowned NPC activation, and NPC claim approval), `RoleGovernanceService` / `BootstrapService` / `BreakGlassRecoveryService` (sealed `SERIALIZABLE` `BootstrapSystemAdmin`, `RecoverAdminMFA`, peer `PLAYER`→`GAME_MASTER` promotion, `FOR UPDATE` zero-GM `NominateInitialGameMaster`, `RevokeGameMasterRole`, `BanUser`/`UnbanUser`, and `PAUSED_NO_GM` Group recovery), `EcoPolicyService` (MFA-verified `SYSTEM_ADMIN` policy & bounded `[15m, 24h]` wake-pin controls + internal non-PII `GetActiveRolePresence` reconciliation), `GdprService` (complete Chapter III DSR engine: Art. 7 consents, Art. 15/20 encrypted export bundles, Art. 17 grace-period scheduling/cancellation & irreversible Phase B crypto-shredding incl. sole-`SYSTEM_ADMIN` Art. 17(3)(b) guard and `BANNED`-user Art. 17(3)(e) bounded holds, Art. 18 processing restriction & Art. 18(3) controller lift notice, Art. 19 downstream recipient acknowledgments, Art. 21 objections, Art. 16 contested governance review, and MFA-step-up admin oversight), and `GdprSweeper` (advisory-locked / `FOR UPDATE SKIP LOCKED` Art. 5(1)(e) retention sweeper & SLA Prometheus metrics). |
| **`internal/transport`** | Hardened internal gRPC server builder (`libs/proto/grpcutil`), all seven `princesspink.useradmin.v1` gRPC handlers (`AuthService`, `UserService`, `GroupService`, `RoleGovernanceService`, `EcoPolicyService`, `GdprService`, and `AuthorizationService`), Protobuf converters, and sanitized domain-error translation. |

---

## Owned Schemas, Storage & Security Hardening

- **PostgreSQL 19+ Schema Owned (`user_admin.*`, 23 Tables):**
  - **Level 0 (Roots — 5):** `schema_migrations`, `encryption_keys`, `users`, `audit_logs`, `outbox_events`.
  - **Level 1 (14):** `user_erasure_keys`, `user_consents`, `system_state`, `email_verification_tokens`, `email_change_tokens`, `password_reset_tokens`, `mfa_credentials`, `mfa_recovery_codes`, `sessions`, `gm_promotion_requests`, `user_bans`, `gdpr_requests`, `eco_mode_policies`, `groups`.
  - **Level 2 (4):** `group_memberships`, `group_invitations`, `gdpr_export_artifacts`, `gdpr_recipient_acknowledgments`.
- **Column / Field Encryption (`ADR-0024`):**
  - **Per-User PII DEK (`user_erasure_keys`, HPKE `ML-KEM-1024+P-384`):** `users.{email_enc,display_name_enc}`, `sessions.ip_prefix_enc`, `email_change_tokens.new_email_enc`, `gm_promotion_requests.request_note_enc`, `gdpr_requests.user_statement_enc`, and `gdpr_export_artifacts.payload_enc` (`ppenc1` AEAD bound to row/column AAD).
  - **Tier 1 Blind Indexing (`48-byte HMAC-SHA-384`):** `users.email_bidx` and `email_change_tokens.new_email_bidx` (replaced with 48-byte CSPRNG tokens upon Art. 17 erasure to release email uniqueness cleanly).
  - **Schema DEK (`user_admin.encryption_keys`):** `users.password_hash_enc` (Argon2id + `ppenc1`), `mfa_credentials.secret_or_key_enc`, `audit_logs.{old_values_enc,new_values_enc}` (strictly zero-PII `SanitizeAuditEntry`), `outbox_events.payload_enc`, `groups.name_enc`, `user_bans.reason_enc`, `gdpr_requests.admin_resolution_note_enc`.
  - **Tier 3 JSONB (`_ppenc`):** `groups.simulation_config` and `eco_mode_policies.tier_overrides` (preserving structural keys for SQL `CHECK` validation while encrypting `pin_reason` values).
- **SQLite Artifacts Owned:** None.
- **Database Hardening:** Dual least-privilege PostgreSQL 19+ roles (`user_admin_migrator` for DDL Jobs only; `user_admin_app` for runtime DML pods only), `BEFORE UPDATE`/`INSERT` seal triggers (`trg_users_seal_system_admin_role`, `trg_users_seal_deleted_tombstone`, `trg_user_erasure_keys_seal_shredded`, `trg_system_state_seal_bootstrap`, `trg_group_memberships_reject_non_gameplay_roles`), `REVOKE UPDATE, DELETE` on `audit_logs` & `user_consents`, `REVOKE DELETE` on `system_state`, `user_bans`, `encryption_keys`, `user_erasure_keys`, and `gdpr_requests`, and `REVOKE ALL ... FROM PUBLIC`.

---

## Network, RPC, HTTP, WebSocket & NATS Interfaces

- **gRPC Services (`SERVER_GRPC_PORT`, default `50051`):** Serves all seven `princesspink.useradmin.v1` services over mandatory cloud Post-Quantum Hybrid mTLS (`libs/proto/grpcutil`) alongside `grpc.health.v1.Health` (and `local`/`dev`-only `grpc.reflection.v1.ServerReflection`):
  - **`AuthService` (12 RPCs):** `Register`, `VerifyEmail`, `Login`, `BeginWebAuthnAssertion`, `VerifyMfa`, `RefreshSession`, `Logout`, `RevokeAllSessions`, `ChangePassword`, `RequestPasswordReset`, `CompletePasswordReset`, `GetJwks`.
  - **`UserService` (10 RPCs):** `GetUser`, `UpdateProfile`, `EnrollTotp`, `ConfirmTotp`, `BeginWebAuthnRegistration`, `RegisterWebAuthnCredential`, `DisableMfa`, `RegenerateRecoveryCodes`, `RequestEmailChange`, `ConfirmEmailChange`.
  - **`GdprService` (20 RPCs):** `ListConsents`, `UpdateConsent`, `AcknowledgePrivacyPolicy`, `RequestDataExport`, `GetDataExportStatus`, `DownloadDataExport`, `RequestAccountErasure`, `CancelAccountErasure`, `ExecuteScheduledErasure`, `RecordRecipientErasureAck`, `RestrictProcessing`, `LiftProcessingRestriction`, `SubmitProcessingObjection`, `RequestRectificationReview`, `ListGdprRequests`, `GetGdprRequest`, `AdminListGdprRequests`, `AdminExtendGdprDeadline`, `AdminResolveGdprRequest`, `AdminFulfillBannedUserDsr`.
  - **`RoleGovernanceService` (12 RPCs):** `BootstrapSystemAdmin`, `RequestGmPromotion`, `CancelGmPromotionRequest`, `ListGmPromotionRequests`, `ApproveGmPromotionRequest`, `RejectGmPromotionRequest`, `NominateInitialGameMaster`, `RevokeGameMasterRole`, `BanUser`, `UnbanUser`, `ReassignPausedGroupGm`, `ArchivePausedGroup`.
  - **`EcoPolicyService` (5 RPCs):** `GetEcoModePolicy`, `UpdateEcoModePolicy`, `PinTierAwake`, `UnpinTier`, `GetActiveRolePresence`.
  - **`GroupService` (14 RPCs):** `CreateGroup`, `GetGroup`, `ListUserGroups`, `UpdateGroupConfig`, `StartGroup`, `ArchiveGroup`, `CreateInvitation`, `AcceptInvitation`, `RemoveMember`, `SelectGroupCharacter`, `TransferGroupCharacterSeat`, `ActivateGroupNpc`, `ApproveNpcOwnershipClaim`, `ListGroupMembers`.
  - **`AuthorizationService` (2 RPCs):** `AuthorizeAction`, `AuthorizeSimulationStart`.
- **HTTP & Browser Routes (`TELEMETRY_ADMIN_PORT`, default `9090`):**
  - **Public / Edge Browser Routes (`ADR-0013`):** None — internal backend microservice; zero public HTTP routes (all browser authentication/privacy/admin UI traffic enters exclusively via `frontend-gateway` / `frontend-website`).
  - **Internal Management Probes (`TELEMETRY_ADMIN_PORT`, default `9090`):** `/healthz`, `/readyz` (checking PostgreSQL 19+, NATS connectivity, and active `user_admin.encryption_keys` DEK), and `/metrics` (Post-Quantum Hybrid HTTPS mTLS in cloud; never exposed on public ingress).
- **WebSocket Endpoints (`ADR-0022` Classification):**
  - **Class A (`USER_FACING`):** None (zero browser WebSockets; emits `user.session.revoked` / `user.banned` to close active `wss://` sockets on paired `frontend-*` services).
  - **Class B (`INTERNAL_DATA_TRANSFER`):** None.
- **NATS JetStream Streams & Subjects (`NATS_URL`):**
  - **Published Subjects (Stream `USERS_GOVERNANCE`, strictly non-PII `EventEnvelope`):**
    - *System & Eco Modus:* `system.bootstrap.completed`, `eco.config.updated`
    - *User Sessions & Lifecycle:* `user.registered`, `user.profile.rectified`, `user.session.prewarming`, `user.session.started`, `user.session.ended`, `user.session.revoked`
    - *RBAC & Governance:* `user.role.updated`, `user.gm_promotion.{requested,approved,rejected,cancelled,expired}`, `user.gm.initial_nominated`, `user.gm_role.revoked`, `user.banned`, `user.unbanned`
    - *EU GDPR:* `user.consent.updated`, `user.gdpr.export.requested`, `user.gdpr.processing_restricted`, `user.gdpr.processing_restriction_lifted`, `user.gdpr.erasure.{requested,cancelled,completed}`, `user.gdpr.objection.submitted`, `user.gdpr.request.resolved`
    - *Groups:* `group.{created,started,paused_no_gm,gm_reassigned,archived,config.updated,member.joined,member.removed,character.selected,npc.activated}`
  - **Consumed Subjects / Durable Consumers:** None (Phase 1 authoritative source service).
- **Low-Cardinality Prometheus Metrics (`ADR-0004`):** `princesspink_useradmin_active_sessions_by_role{role}`, `princesspink_useradmin_gdpr_requests_total{request_type,status}`, `princesspink_useradmin_gdpr_overdue_requests`, `princesspink_useradmin_outbox_published_events`, and `princesspink_useradmin_outbox_relay_errors` (zero `user_uuid` or PII labels).

---

## Eco Modus Tier & Lifecycle Behavior

- **Activation Tier (`ADR-0018`):** `Tier 0 — Always-On Core` (`core`).
- **Wake Triggers & Scale-Down Guards:** Remains continuously running (`>= 1`; HA `>= 2` in `prod`) to authenticate users, publish `user.session.{prewarming,started,ended}` / `user.session.revoked` presence and revocation signals, store authoritative `user_admin.eco_mode_policies`, and answer `GetActiveRolePresence` reconciliation calls from `eco-orchestrator`.
- **Startup & Connection Pool Discipline:** Fast cold-start (`/readyz` `startupProbe`), `pgxpool` `MinConns` (`0` default via `libs/config`), pre-wired `Argon2id` concurrency semaphore (`ARGON2_MAX_CONCURRENT`), and non-blocking initial role-presence gauge sync.
- **Graceful `SIGTERM` Drain (`terminationGracePeriodSeconds: 60`):** `rt.MarkNotReady()` (`/readyz` → `503`) → `grpcSrv.MarkNotServing()` (`grpc.health.v1.Health` `NOT_SERVING`) → shutdown internal HTTP admin server (`:9090`) → `grpcSrv.GracefulStop` → shutdown background outbox relay & `gdprSweeper` → `nc.Drain()` → `telemetry.Shutdown(ctx)` → close `pgxpool` & zeroize `keyRing`, `blindIndexer`, and `jwtManager`.

---

## CLI Subcommands

```bash
# Start the internal PQ Hybrid mTLS gRPC server, /healthz /readyz /metrics admin server, outbox relay, and background gdpr-sweep worker
user-admin serve

# Verify PostgreSQL 19+ baseline, apply embedded migrations, and initialize user_admin.encryption_keys
user-admin migrate

# Seal singleton user_admin.system_state and create the exclusive initial SYSTEM_ADMIN (idempotent exit 0 once sealed)
user-admin bootstrap

# Audited two-person break-glass MFA reset forcing BOOTSTRAP_ONBOARDING_ONLY re-enrollment (docs/SETUP.md §5.3)
user-admin admin-recover-mfa --admin-uuid=<system-admin-uuidv7> --reason="INC-2026-001 hardware token loss"

# Execute one replica-safe Art. 5(1)(e) retention and due scheduled erasure sweep (CronJob mode, or --dry-run)
user-admin gdpr-sweep --once
user-admin gdpr-sweep --once --dry-run

# Probe local loopback /readyz endpoint inside shell-less distroless containers (flags: --port, --timeout)
user-admin healthcheck --port=9090 --timeout=3s

# Print embedded semantic version, Git commit, and UTC build timestamp
user-admin version
```

*(For local Linux development setup automation, `cmd/localsetup` additionally provides `init-jwt-key` and `verify` helpers invoked by `make setup-local` and `make setup-verify`.)*

---

## Operational Configuration (`libs/config` & `*_FILE` Secrets)

All operational settings load via typed `libs/config` (`internal/config.Load`, plus least-privilege job loaders `LoadMigrate`, `LoadBootstrap`, `LoadAdminRecoverMFA`, and `LoadGDPRSweep`) with paired `*_FILE` secret/KEK indirection and fail-fast cloud guardrails. Biological, genetic, actuarial, and clinical simulation constants are **never** stored in environment variables.

| Variable Group | Environment Variables (`*_FILE` supported for secrets) | Purpose / Defaults |
| :--- | :--- | :--- |
| **Service Identity** | `SERVICE_NAME`, `SERVICE_NAMESPACE`, `ENVIRONMENT`, `SERVICE_INSTANCE_ID` | Canonical identity (`user-admin`) & deployment tier (`local`, `dev`, `staging`, `prod`). |
| **Server & TLS** | `SERVER_HOST`, `SERVER_GRPC_PORT` (`50051`), `SERVER_ADMIN_PORT` (`9090`), `SERVER_*_TIMEOUT`, `SERVER_TLS_*`, `SERVER_MTLS_ENABLED`, `TLS_PQ_REQUIRED`, `TLS_ALLOW_PURE_MLKEM1024` | Internal gRPC listener, timeouts, and mandatory cloud PQ Hybrid TLS 1.3 / mTLS (`ADR-0012`, `ADR-0024`). |
| **PostgreSQL 19+** | `DB_HOST`, `DB_PORT`, `DB_NAME`, `DB_USER`, `DB_PASSWORD[_FILE]`, `DB_DSN[_FILE]`, `DB_AUTH_MODE`, `DB_SSLMODE`, `DB_SSLROOTCERT_FILE`, `DB_TLS_MIN_VERSION`, `DB_IO_METHOD`, `DB_IO_MIN_WORKERS`, `DB_IO_MAX_WORKERS`, `DB_POOL_*` | PG 19+ (`io_method=worker`), `verify-full` TLS 1.3, and migrator/app role separation (`ADR-0001`, `ADR-0017`). |
| **Quantum-Safe Encryption** | `USER_ADMIN_KEK_FILE` / `USER_ADMIN_KEK`, `USER_ADMIN_DEK_KEYRING_FILE`, `USER_ADMIN_BIDX_KEY_FILE` / `USER_ADMIN_BIDX_KEY`, `USER_ADMIN_ENCRYPTION_AEAD_ALG` (`AES_256_GCM`), `USER_ADMIN_TLS_PQ_REQUIRED`, `USER_ADMIN_TLS_ALLOW_PURE_MLKEM1024` | Isolated `user_admin.*` Root KEK (`ML-KEM-1024+P-384`), 48-byte `HMAC-SHA-384` blind-index key, and AEAD cipher (`ADR-0024`). |
| **NATS JetStream** | `NATS_URL`, `NATS_CLUSTER_NAME`, `NATS_CLIENT_NAME`, `NATS_TOKEN[_FILE]`, `NATS_CREDS_FILE`, `NATS_TLS_*`, `NATS_MTLS_ENABLED`, `NATS_CONNECT_TIMEOUT`, `NATS_RECONNECT_WAIT`, `NATS_MAX_RECONNECTS`, `NATS_DRAIN_TIMEOUT` | Encrypted JetStream transport (`tls://`, PQ Hybrid mTLS in cloud). |
| **Observability & Logging** | `OTEL_EXPORTER_OTLP_*`, `OTEL_TRACE_SAMPLE_RATIO`, `TELEMETRY_*`, `LOG_LEVEL`, `LOG_FORMAT`, `LOG_ADD_SOURCE` | OTel W3C tracing, Prometheus `/metrics`, and `log/slog` JSON stdout logging (`ADR-0003`, `ADR-0004`). |
| **Eco Modus** | `ECO_MODE_ENABLED`, `ECO_MODE_PROFILE`, `ECO_MODE_IDLE_COOLDOWN`, `ECO_MODE_LOGOUT_COOLDOWN`, `ECO_MODE_WAKE_TIMEOUT`, `ECO_MODE_SHUTDOWN_GRACE_PERIOD`, `ECO_STATS_MAX_BACKLOG_LAG`, `ECO_PREWARM_CHAT_ON_LOGIN` | Eco Modus default profile & drain policy (`ADR-0018`). |
| **Argon2id & JWT** | `ARGON2_MEMORY_KIB` (`65536`), `ARGON2_TIME` (`3`), `ARGON2_PARALLELISM` (`2`), `ARGON2_SALT_LENGTH` (`16`), `ARGON2_KEY_LENGTH` (`32`), `ARGON2_MAX_CONCURRENT` (`4`), `JWT_SIGNING_KEY[_FILE]`, `JWT_SIGNING_ALG` (`ML-DSA-65`), `JWT_TRANSITIONAL_ED25519_KEY[_FILE]`, `JWT_ISSUER`, `JWT_AUDIENCE`, `JWT_ACCESS_TOKEN_TTL` (`15m`), `JWT_REFRESH_TOKEN_TTL` (`168h`) | OWASP Argon2id password derivation and short-lived FIPS 204 `ML-DSA-65`/`87` JWT signing (`ADR-0010`, `ADR-0024`). |
| **Auth & Governance Policy** | `REQUIRE_ADMIN_MFA` (`true`), `REQUIRE_GM_MFA`, `REQUIRE_SCIENTIST_MFA`, `REQUIRE_EMAIL_VERIFICATION`, `AUTH_MAX_FAILED_LOGIN_ATTEMPTS` (`5`), `AUTH_LOCKOUT_DURATION` (`15m`), `AUTH_MFA_STEP_UP_MAX_AGE` (`5m`), `AUTH_SESSION_PRESENCE_GRACE` (`2m`), `AUTH_ECO_PREWARM_TTL` (`90s`), `AUTH_MFA_CHALLENGE_TTL` (`5m`), `AUTH_EMAIL_VERIFICATION_TTL` (`24h`), `AUTH_PASSWORD_RESET_TTL` (`1h`), `GM_PROMOTION_REQUEST_TTL` (`168h`), `GROUP_INVITATION_TTL` (`168h`), `AUTH_TOTP_ISSUER`, `AUTH_WEBAUTHN_RP_ID`, `AUTH_WEBAUTHN_RP_NAME`, `AUTH_WEBAUTHN_ALLOWED_ORIGINS`, `AUTH_WEBAUTHN_REQUIRE_UV` | Role-gated MFA enforcement, lockout, WebAuthn/TOTP settings, and Group/promotion TTLs (`ADR-0010`, `ADR-0015`, `ADR-0016`). |
| **Bootstrap & Break-Glass** | `BOOTSTRAP_ADMIN_EMAIL[_FILE]`, `BOOTSTRAP_ADMIN_PASSWORD[_FILE]`, `BOOTSTRAP_ADMIN_DISPLAY_NAME` (`System Administrator`), `BOOTSTRAP_FORCE_PASSWORD_ROTATION` (`true`), `AUTH_BREAK_GLASS_PRESENCE_TTL` (`17m`) | Ephemeral one-time `bootstrap` secrets (mandatory `*_FILE` + `>= 20`-char password in cloud) and break-glass MFA recovery (`ADR-0017`). |
| **EU GDPR & Sweeper** | `MIN_USER_AGE_YEARS` (`16`, `[13,21]`), `GDPR_ERASURE_GRACE_PERIOD` (`168h`), `GDPR_EXPORT_TTL` (`72h`), `GDPR_EXPORT_COOLDOWN` (`24h`), `GDPR_SESSION_RETENTION_DAYS` (`30`), `GDPR_AUDIT_RETENTION_DAYS` (`730`), `GDPR_BAN_HOLD_RETENTION_DAYS` (`365`), `GDPR_EXPIRED_TOKEN_RETENTION_DAYS` (`7`), `GDPR_TERMINAL_NOTE_RETENTION_DAYS` (`90`), `GDPR_SWEEP_INTERVAL` (`5m`), `GDPR_SWEEP_BATCH_SIZE` (`100`) | GDPR Art. 8 age threshold, Art. 15/20 exports, Art. 17 grace/holds, and Art. 5(1)(e) retention schedules (`ADR-0025`). |
| **Transactional Outbox** | `OUTBOX_POLL_INTERVAL` (`500ms`), `OUTBOX_BATCH_SIZE` (`100`), `OUTBOX_PUBLISH_TIMEOUT` (`5s`), `OUTBOX_STREAM_NAME` (`USERS_GOVERNANCE`) | Relay polling cadence, batch size, publish timeout, and target JetStream stream. |
| **Phase 2 Upstreams** | `CHARACTER_REGISTRY_GRPC_TARGET`, `CHAT_SERVICE_GRPC_TARGET`, `WEBSITE_SERVICE_GRPC_TARGET`, `CHARACTER_REGISTRY_CALL_TIMEOUT` (`5s`), `GDPR_EXPORT_COLLECTOR_CALL_TIMEOUT` (`5s`), `GRPC_CLIENT_TLS_*` | Production PQ Hybrid mTLS gRPC endpoints, bounded per-RPC deadlines, and client mTLS overrides (`ADR-0010`, `ADR-0012`, `ADR-0024`, `ADR-0025`). |

---

## Local Verification Commands

Run all Linux-only quality gates from the repository root (`GOOS=linux` enforced by root [`Makefile`](../../Makefile)):

```bash
# Full CI quality gate (fmt-check, goimports-check, vet, lint, gosec, test-cover [70%–90% coverage + -race], vuln)
GOWORK=off make check SERVICE=user-admin

# Render Go package documentation across all internal packages
GOWORK=off make doc SERVICE=user-admin

# Verify SemVer discovery and VERSION hygiene
make versions

# Build static Linux binary with embedded VERSION/Commit/BuildDate
GOWORK=off make build SERVICE=user-admin

# Run containerized Testcontainers integration tests (postgres:19-alpine + NATS JetStream)
GOWORK=off make test-integration SERVICE=user-admin

# Run JetBrains Qodana Go static analysis (when qodana CLI is installed)
make qodana SERVICE=user-admin

# Build and Trivy-scan static Linux container image
make docker-build SERVICE=user-admin
make docker-scan SERVICE=user-admin
```

---

## Related ADRs

- [`ADR-0001`](../../docs/architecture/ADR-0001-minimum-postgresql-version.md) — Minimum PostgreSQL 19+ baseline (`uuidv7()`, `RETURNING OLD, NEW`, `io_method=worker`).
- [`ADR-0003`](../../docs/architecture/ADR-0003-shared-logging-library.md) — Shared `log/slog` structured non-PII logging (`libs/logging`).
- [`ADR-0004`](../../docs/architecture/ADR-0004-shared-opentelemetry-observability.md) — Shared OpenTelemetry tracing, low-cardinality metrics & probes (`libs/telemetry`).
- [`ADR-0005`](../../docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md) — Shared `buf`-governed Protobuf contracts & PQ mTLS gRPC (`libs/proto`).
- [`ADR-0006`](../../docs/architecture/ADR-0006-shared-configuration-library.md) — Shared 12-Factor typed configuration & `*_FILE` secret loading (`libs/config`).
- [`ADR-0007`](../../docs/architecture/ADR-0007-shared-uuid-utilities.md) — Shared RFC 9562 UUIDv7 utilities (`libs/uuid`).
- [`ADR-0010`](../../docs/architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md) — `user-admin` authentication, 4-role RBAC, peer GM promotion, banning & Group management.
- [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md) — Pure-Go sole programming language & Linux-only static binaries (`CGO_ENABLED=0`).
- [`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md) & [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md) — 1:1 private subnet isolation, PQ Hybrid TLS 1.3/mTLS & column/field AEAD encryption (`libs/crypto`).
- [`ADR-0013`](../../docs/architecture/ADR-0013-static-website-service-and-public-results-presentation.md) — Strict 6-page public allow-list & login-wall preservation.
- [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md) — Compulsory Go & open-source source code documentation standards.
- [`ADR-0015`](../../docs/architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md) — `SCIENTIST` read-only non-gameplay role enforcement.
- [`ADR-0016`](../../docs/architecture/ADR-0016-technical-system-administration.md) — Fresh `<= 5 min` MFA step-up verification for privileged admin actions.
- [`ADR-0017`](../../docs/architecture/ADR-0017-system-setup-and-bootstrap-process.md) — Sealed `user_admin.system_state` first-run setup & break-glass MFA recovery.
- [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md) — Always-On Tier 0 runtime, two-state role-session presence & `EcoPolicyService`.
- [`ADR-0022`](../../docs/architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md) — WebSocket classification & `user.session.revoked` socket termination guarantees.
- [`ADR-0025`](../../docs/architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md) — EU GDPR coordinator, per-user PII DEK crypto-shredding, consent ledger & retention governance.
