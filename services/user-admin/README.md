# `services/user-admin` — Identity, Auth, RBAC, Group Governance & GDPR Microservice

- **Module Path:** `github.com/ladrost/princesspink/services/user-admin`
- **Service Version:** [`VERSION`](VERSION) (`0.1.0`, release tag format `user-admin/v<VERSION>`)
- **Go Baseline:** Go 1.27.5+ (standalone Go module verified with `GOWORK=off` in CI; optional local gitignored `go.work`; Linux-only static `GOOS=linux` `CGO_ENABLED=0` binaries per [`ADR-0011`](../../docs/architecture/ADR-0011-go-as-sole-programming-language.md) & [`ADR-0023`](../../docs/architecture/ADR-0023-linux-binaries-only-for-dev-test-and-prod.md))
- **License:** [BSD-3-Clause](LICENSE)
- **Governing Specifications:** [`docs/Concept.md`](../../docs/Concept.md), [`docs/domain/data-models.md` §5.1](../../docs/domain/data-models.md#51-bounded-context-1--identity-auth-rbac--group-governance-user_admin), [`docs/SETUP.md`](../../docs/SETUP.md), [`ADR-0001`](../../docs/architecture/ADR-0001-minimum-postgresql-version.md), [`ADR-0003`](../../docs/architecture/ADR-0003-shared-logging-library.md), [`ADR-0004`](../../docs/architecture/ADR-0004-shared-opentelemetry-observability.md), [`ADR-0005`](../../docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md), [`ADR-0006`](../../docs/architecture/ADR-0006-shared-configuration-library.md), [`ADR-0007`](../../docs/architecture/ADR-0007-shared-uuid-utilities.md), [`ADR-0010`](../../docs/architecture/ADR-0010-user-admin-auth-rbac-and-group-management.md), [`ADR-0012`](../../docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md), [`ADR-0014`](../../docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md), [`ADR-0015`](../../docs/architecture/ADR-0015-scientific-access-role-and-biology-statistics-microservices.md), [`ADR-0017`](../../docs/architecture/ADR-0017-system-setup-and-bootstrap-process.md), [`ADR-0018`](../../docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md), [`ADR-0024`](../../docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md), [`ADR-0025`](../../docs/architecture/ADR-0025-eu-gdpr-compliance-and-user-data-subject-rights.md)

---

## Purpose & Bounded Responsibility

`services/user-admin` is PrincessPink's Always-On Tier 0 identity, authentication, 4-role RBAC (`PLAYER`, `GAME_MASTER`, `SYSTEM_ADMIN`, `SCIENTIST`), campaign Group lifecycle, Eco Modus policy, and European GDPR Data-Subject Rights coordinator running inside private Kubernetes namespace/subnet `user-admin` / `snet-user-admin`.

### Package Layout

| Package | Responsibility |
| :--- | :--- |
| **`cmd/user-admin`** | CLI entrypoint dispatching `serve`, `migrate`, `bootstrap` (sealed `SERIALIZABLE` first-run `SYSTEM_ADMIN` setup), `admin-recover-mfa` (two-person break-glass MFA reset), `gdpr-sweep` (advisory-locked Art. 5(1)(e) retention and due scheduled erasure CronJob with `--dry-run`), `healthcheck` (loopback `/readyz` probe for `distroless/static` containers), and `version` with `-ldflags` build metadata and ordered Eco Modus `SIGTERM` graceful drain. |
| **`cmd/localsetup`** | Local-only helper CLI (`init-jwt-key`, `verify`) supporting `make setup-local` and `make setup-verify` without bundling dev-only keygen or test probes into the production `distroless/static` container image. |
| **`internal/config`** | Typed operational config embedding `libs/config` (`PostgresConfig`, `EncryptionConfig` prefixed with `USER_ADMIN_`, `NATSConfig`, `TelemetryConfig`, `LogConfig`, `ServerConfig`, `EcoModeConfig`) plus OWASP Argon2id, `ML-DSA-65` JWT, role/MFA policy, outbox, EU GDPR retention/sweep settings, and minimal CLI job subsets (`LoadMigrate`, `LoadBootstrap` with `BOOTSTRAP_ADMIN_*_FILE`, `LoadAdminRecoverMFA`, `LoadGDPRSweep`). |
| **`internal/crypto`** | Quantum-safe domain cryptography engine built on `libs/crypto` with strict zero-PII redaction: OWASP Argon2id + `ppenc1` AEAD password hasher with concurrency semaphore & dummy-hash equalization, per-user HPKE `ML-KEM-1024+P-384` PII DEK crypto-shredding manager (`user_erasure_keys`, `ErrUserKeyShredded`), `ML-DSA-65` (+ transitional `EdDSA`) JWT signer/verifier with overlapping `kid` rotation & `GetJwks`, 256-bit `crypto/rand` `SHA-384` opaque tokens & `HMAC-SHA-384` blind indexes (incl. Art. 17 48-byte CSPRNG replacement), and RFC 6238 TOTP / pure-Go WebAuthn / single-use recovery-code MFA engines. |
| **`internal/domain`** | Pure, zero-I/O domain entities, enumerations (`Role`, `AccountStatus`, `SessionScope`, `GroupStatus`, `GmPromotionStatus`, `EcoModeProfile`, `EcoTier`, `ConsentPurpose`, `GdprRequestType`, `GdprRequestStatus`, `AuthorizationAction`, `SimulationScope`), `SimDate` (`dd/MM/YYYY`), bounded `SimulationConfig`, `EcoModePolicy` & `[15m, 24h]` wake-pin validators, email/password/cloud-bootstrap-password/zero-violence-zero-nudity display & Group-name validators, GDPR policy validators, invariants, and sentinel errors. |
| **`internal/repository`** | Embedded forward-only PostgreSQL 19+ SQL migrations across all 23 `user_admin.*` tables, PG 19+ pre-flight baseline verifier, `USER_ADMIN_KEK_FILE` HPKE `ML-KEM-1024+P-384` schema DEK initialization (`ON CONFLICT DO SELECT`), strict ADR-0025 zero-PII structural audit sanitizer (`SanitizeAuditEntry` & `SanitizeAuditMap`), PostgreSQL 19 `RETURNING OLD, NEW` encrypted audit recorder, `FOR UPDATE SKIP LOCKED` transactional encrypted outbox store, and parameterized repositories for users (incl. `UpdateUserEmail`), per-user erasure keys (`user_erasure_keys`), append-only GDPR Art. 7/8 consents (`user_consents`), single-use auth and Art. 16 `email_change_tokens` tokens, rotating sessions / Eco Modus presence, MFA credentials / recovery codes, campaign Groups/memberships/invitations, governance state (`system_state`, `gm_promotion_requests`, `user_bans`), singleton `eco_mode_policies` (Tier 3 `_ppenc` JSONB `pin_reason` encryption), and GDPR DSR/export persistence (`GdprRepository`). |
| **`internal/outbox`** | Post-Quantum Hybrid TLS 1.3 NATS JetStream connector and transactional outbox relay worker publishing decrypted `EventEnvelope` payloads to `USERS_GOVERNANCE` with `Nats-Msg-Id` deduplication and W3C Trace Context headers. |
| **`internal/service`** | Narrow consumer-side persistence/audit/outbox/challenge/presence/character-verifier/GDPR ports (`CharacterOwnershipVerifier` + `Phase1CharacterOwnershipVerifierStub`, `UserDataExportCollector`, `GdprSLAMetricsRecorder`), foundation readiness wiring, `AuthService` (public `PLAYER`/`SCIENTIST` SignUp with GDPR Art. 7/8 consents & per-user `user_erasure_keys`, progressive lockout, anti-enumeration parity, `PRIVACY_ONLY` / `BOOTSTRAP_ONBOARDING_ONLY` session scopes, rotating refresh sessions with family reuse revocation, MFA/WebAuthn step-up, password recovery, JWKS, and Eco Modus two-state role presence), `UserService` (`GetUser`, `UpdateProfile`, verified Art. 16 `RequestEmailChange`/`ConfirmEmailChange`, TOTP/WebAuthn enrollment, `DisableMfa`, `RegenerateRecoveryCodes` — intentionally omitting any generic `UpdateUserRole` RPC), `GroupService` (GM-only campaign lifecycle, bounded `simulation_config`, mandatory `dd/MM/YYYY` `SimDate`, 256-bit `SHA-384` invitations, 1-PC-per-Player & unique-character seat invariants, `IN_GROUP` transfer/reversal seat hand-offs, unowned NPC activation, and NPC claim approval), `RoleGovernanceService` / `BootstrapService` / `BreakGlassRecoveryService` (sealed `SERIALIZABLE` `BootstrapSystemAdmin`, `RecoverAdminMFA`, peer `PLAYER`→`GAME_MASTER` promotion, `FOR UPDATE` zero-GM `NominateInitialGameMaster`, `RevokeGameMasterRole`, `BanUser`/`UnbanUser`, and `PAUSED_NO_GM` Group recovery), `EcoPolicyService` (MFA-verified `SYSTEM_ADMIN` policy & bounded `[15m, 24h]` wake-pin controls + internal non-PII `GetActiveRolePresence` reconciliation), `GdprService` (complete Chapter III DSR engine: Art. 7 consents, Art. 15/20 encrypted export bundles, Art. 17 grace-period scheduling/cancellation & irreversible Phase B crypto-shredding incl. sole-`SYSTEM_ADMIN` Art. 17(3)(b) guard and `BANNED`-user Art. 17(3)(e) bounded holds, Art. 18 processing restriction & Art. 18(3) controller lift notice, Art. 19 downstream recipient acknowledgments, Art. 21 objections, Art. 16 contested governance review, and MFA-step-up admin oversight), and `GdprSweeper` (advisory-locked / `FOR UPDATE SKIP LOCKED` Art. 5(1)(e) retention sweeper & SLA Prometheus metrics). |
| **`internal/transport`** | Hardened internal gRPC server builder (`libs/proto/grpcutil`), all seven `princesspink.useradmin.v1` gRPC handlers (`AuthService`, `UserService`, `GroupService`, `RoleGovernanceService`, `EcoPolicyService`, `GdprService`, and `AuthorizationService`), Protobuf converters, and sanitized domain-error translation. |

---

## Owned Schemas, Interfaces & Configuration

- **PostgreSQL 19+ Schema Owned (`user_admin.*`, 23 Tables):**
  - **Level 0 (Roots):** `schema_migrations`, `encryption_keys`, `users`, `audit_logs`, `outbox_events`.
  - **Level 1:** `user_erasure_keys`, `user_consents`, `system_state`, `email_verification_tokens`, `email_change_tokens`, `password_reset_tokens`, `mfa_credentials`, `mfa_recovery_codes`, `sessions`, `gm_promotion_requests`, `user_bans`, `gdpr_requests`, `eco_mode_policies`, `groups`.
  - **Level 2:** `group_memberships`, `group_invitations`, `gdpr_export_artifacts`, `gdpr_recipient_acknowledgments`.
  - **SQLite Artifacts Owned:** None.
- **Database Hardening:** Dual least-privilege roles (`user_admin_migrator` for DDL Jobs only; `user_admin_app` for runtime DML pods only), `BEFORE UPDATE` seal triggers on `users.role = 'SYSTEM_ADMIN'`, `users.status = 'DELETED'`, `user_erasure_keys.key_status = 'SHREDDED'`, and `system_state` bootstrap fields, `BEFORE INSERT` role guard rejecting `SYSTEM_ADMIN`/`SCIENTIST` from `group_memberships`, `REVOKE UPDATE, DELETE` on `audit_logs` & `user_consents`, and `REVOKE DELETE` on `system_state`, `user_bans`, `encryption_keys`, `user_erasure_keys`, and `gdpr_requests`.
- **Network / RPC / Messaging Interfaces:**
  - Internal mTLS gRPC (`libs/proto/princesspink/useradmin/v1`, `grpc.health.v1.Health`) on `SERVER_GRPC_PORT` (default `50051`).
  - Internal `/healthz`, `/readyz`, and `/metrics` admin server on `TELEMETRY_ADMIN_PORT` (default `9090`).
  - NATS JetStream publisher to `USERS_GOVERNANCE` (`user.>`, `group.>`, `eco.>`, `system.bootstrap.>`).
  - Zero public HTTP routes and zero browser WebSockets (`ADR-0013`, `ADR-0022`).
- **Key Operational Configuration (`libs/config` + `*_FILE` Secrets):**
  - Core: `SERVICE_NAME`, `SERVICE_NAMESPACE`, `ENVIRONMENT`, `SERVER_*`, `DB_*`, `NATS_*`, `OTEL_*`, `TELEMETRY_*`, `LOG_*`, `ECO_*`.
  - Encryption (`ADR-0024`): `USER_ADMIN_KEK_FILE`, `USER_ADMIN_BIDX_KEY_FILE`, `USER_ADMIN_ENCRYPTION_AEAD_ALG`, `USER_ADMIN_TLS_PQ_REQUIRED`.
  - Auth / JWT (`ADR-0010`): `ARGON2_MEMORY_KIB`, `ARGON2_TIME`, `ARGON2_PARALLELISM`, `ARGON2_SALT_LENGTH`, `ARGON2_KEY_LENGTH`, `ARGON2_MAX_CONCURRENT`, `JWT_SIGNING_KEY_FILE`, `JWT_SIGNING_ALG`, `JWT_TRANSITIONAL_ED25519_KEY_FILE`, `REQUIRE_ADMIN_MFA`, `REQUIRE_GM_MFA`, `REQUIRE_SCIENTIST_MFA`, `REQUIRE_EMAIL_VERIFICATION`, `GROUP_INVITATION_TTL`, `AUTH_EMAIL_VERIFICATION_TTL`, `AUTH_PASSWORD_RESET_TTL`, `AUTH_MFA_CHALLENGE_TTL`, `AUTH_ECO_PREWARM_TTL`, `AUTH_TOTP_ISSUER`, `AUTH_WEBAUTHN_RP_ID`, `AUTH_WEBAUTHN_RP_NAME`, `AUTH_WEBAUTHN_ALLOWED_ORIGINS`, `AUTH_WEBAUTHN_REQUIRE_UV`.
  - Setup Bootstrap & Break-Glass (`ADR-0017`, `docs/SETUP.md` §5.3): `BOOTSTRAP_ADMIN_EMAIL_FILE`, `BOOTSTRAP_ADMIN_PASSWORD_FILE`, `BOOTSTRAP_ADMIN_DISPLAY_NAME`, `BOOTSTRAP_FORCE_PASSWORD_ROTATION`, `AUTH_BREAK_GLASS_PRESENCE_TTL`.
  - EU GDPR (`ADR-0025`): `MIN_USER_AGE_YEARS`, `GDPR_ERASURE_GRACE_PERIOD`, `GDPR_EXPORT_TTL`, `GDPR_EXPORT_COOLDOWN`, `GDPR_SESSION_RETENTION_DAYS`, `GDPR_AUDIT_RETENTION_DAYS`, `GDPR_BAN_HOLD_RETENTION_DAYS`, `GDPR_EXPIRED_TOKEN_RETENTION_DAYS`, `GDPR_TERMINAL_NOTE_RETENTION_DAYS`, `GDPR_SWEEP_INTERVAL`, `GDPR_SWEEP_BATCH_SIZE`.
  - Outbox: `OUTBOX_POLL_INTERVAL`, `OUTBOX_BATCH_SIZE`, `OUTBOX_PUBLISH_TIMEOUT`, `OUTBOX_STREAM_NAME`.

---

## CLI Subcommands

```bash
# Verify PostgreSQL 19+ baseline, apply embedded migrations, and initialize user_admin.encryption_keys
user-admin migrate

# Seal singleton user_admin.system_state and create the exclusive initial SYSTEM_ADMIN (idempotent exit 0 once sealed)
user-admin bootstrap

# Audited two-person break-glass MFA reset forcing BOOTSTRAP_ONBOARDING_ONLY re-enrollment (docs/SETUP.md §5.3)
user-admin admin-recover-mfa --admin-uuid=<system-admin-uuidv7> --reason="INC-2026-001 hardware token loss"

# Start the internal gRPC server, /healthz /readyz /metrics admin server, outbox relay, and background gdpr-sweep worker
user-admin serve

# Execute one replica-safe Art. 5(1)(e) retention and due scheduled erasure sweep (CronJob mode, or --dry-run)
user-admin gdpr-sweep --once
user-admin gdpr-sweep --once --dry-run

# Probe local loopback /readyz endpoint inside distroless containers
user-admin healthcheck

# Print embedded semantic version, Git commit, and UTC build timestamp
user-admin version
```

---

## Local Verification Commands

Run all Linux-only quality gates from the repository root (`GOOS=linux` enforced by root `Makefile`):

```bash
# Full CI quality gate (fmt-check, vet, lint, test-race, vuln)
GOWORK=off make check SERVICE=user-admin

# Render Go package documentation across all internal packages
GOWORK=off make doc SERVICE=user-admin

# Verify SemVer discovery
make versions

# Build static Linux binary with embedded VERSION/Commit/BuildDate
GOWORK=off make build SERVICE=user-admin

# Run Testcontainers integration tests (postgres:19-alpine + NATS JetStream)
GOWORK=off make test-integration SERVICE=user-admin

# Run JetBrains Qodana Go static analysis (when qodana CLI is installed)
make qodana SERVICE=user-admin
```
