-- SPDX-License-Identifier: BSD-3-Clause
-- PrincessPink — Bounded Context 1 (`user_admin.*`) Authoritative PostgreSQL 19+ Schema
--
-- Governing Specifications:
--   - docs/domain/data-models.md §4.5 & §5.1 (23 tables, >=3NF, strictly acyclic L0 -> L1 -> L2)
--   - ADR-0001 (PostgreSQL 19+, native uuidv7(), RETURNING OLD/NEW, ON CONFLICT DO SELECT)
--   - ADR-0010 (Identity, Auth, 4-Role RBAC, Peer GM Promotion, User Bans, Groups)
--   - ADR-0015 (SCIENTIST strict non-gameplay isolation)
--   - ADR-0017 (Sealed first-run SYSTEM_ADMIN bootstrap & migrator vs app role split)
--   - ADR-0018 (Eco Modus singleton policy & two-state session presence)
--   - ADR-0024 (Four-layer quantum-safe encryption: Tier 0..3 column/field classification)
--   - ADR-0025 (EU GDPR compliance: per-user crypto-shredding, append-only consents, DSRs, zero-PII audits)

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = 'user_admin') THEN
        CREATE SCHEMA user_admin;
    END IF;
END
$$;

-- =============================================================================
-- LEVEL 0 — Infrastructure & Root Tables (Zero Foreign Keys)
-- =============================================================================

-- 1. user_admin.schema_migrations
CREATE TABLE IF NOT EXISTS user_admin.schema_migrations (
    version    BIGINT      PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

COMMENT ON TABLE user_admin.schema_migrations IS
    'Forward-only SQL migration ledger owned exclusively by user_admin_migrator (ADR-0017).';
COMMENT ON COLUMN user_admin.schema_migrations.version IS
    'TIER_0_PUBLIC_STRUCTURAL: Monotonic numeric migration version identifier.';
COMMENT ON COLUMN user_admin.schema_migrations.applied_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when the migration was committed.';

-- 2. user_admin.encryption_keys
CREATE TABLE IF NOT EXISTS user_admin.encryption_keys (
    key_version SMALLINT    PRIMARY KEY CHECK (key_version >= 1),
    dek_id      UUID        NOT NULL UNIQUE DEFAULT uuidv7(),
    wrap_alg    TEXT        NOT NULL CHECK (wrap_alg IN ('HPKE_MLKEM1024_P384_AES256GCM', 'AZURE_HSM_CMK')),
    wrapped_dek BYTEA       NOT NULL,
    aead_alg    TEXT        NOT NULL CHECK (aead_alg IN ('AES_256_GCM', 'XCHACHA20_POLY1305')),
    status      TEXT        NOT NULL CHECK (status IN ('ACTIVE', 'DECRYPT_ONLY', 'RETIRED')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    rotated_at  TIMESTAMPTZ
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_encryption_keys_single_active
    ON user_admin.encryption_keys (status)
    WHERE status = 'ACTIVE';

COMMENT ON TABLE user_admin.encryption_keys IS
    'Per-schema quantum-safe DEK keyring wrapped by isolated USER_ADMIN_KEK_FILE (ADR-0024); REVOKE DELETE from user_admin_app.';
COMMENT ON COLUMN user_admin.encryption_keys.key_version IS
    'TIER_0_PUBLIC_STRUCTURAL: 1-based monotonic DEK version embedded in ppenc1 headers.';
COMMENT ON COLUMN user_admin.encryption_keys.dek_id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 identifier of the wrapped DEK entry.';
COMMENT ON COLUMN user_admin.encryption_keys.wrap_alg IS
    'TIER_0_PUBLIC_STRUCTURAL: Post-quantum hybrid HPKE or Azure HSM CMK key-wrapping algorithm.';
COMMENT ON COLUMN user_admin.encryption_keys.wrapped_dek IS
    'TIER_2_COLUMN_ENCRYPTED: KEK-wrapped 256-bit schema DEK ciphertext (PPKW/HPKE ML-KEM-1024+P-384).';
COMMENT ON COLUMN user_admin.encryption_keys.aead_alg IS
    'TIER_0_PUBLIC_STRUCTURAL: Symmetric AEAD cipher paired with this DEK (AES_256_GCM or XCHACHA20_POLY1305).';
COMMENT ON COLUMN user_admin.encryption_keys.status IS
    'TIER_0_PUBLIC_STRUCTURAL: Key rotation lifecycle state (ACTIVE, DECRYPT_ONLY, RETIRED).';
COMMENT ON COLUMN user_admin.encryption_keys.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC creation timestamp.';
COMMENT ON COLUMN user_admin.encryption_keys.rotated_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when superseded from ACTIVE.';

-- 3. user_admin.users
CREATE TABLE IF NOT EXISTS user_admin.users (
    id                    UUID        PRIMARY KEY DEFAULT uuidv7(),
    email_enc             BYTEA       NOT NULL,
    email_bidx            BYTEA       NOT NULL UNIQUE CHECK (octet_length(email_bidx) = 48),
    bidx_key_version      SMALLINT    NOT NULL DEFAULT 1 CHECK (bidx_key_version >= 1),
    display_name_enc      BYTEA       NOT NULL,
    role                  TEXT        NOT NULL CHECK (role IN ('PLAYER', 'GAME_MASTER', 'SYSTEM_ADMIN', 'SCIENTIST')),
    status                TEXT        NOT NULL CHECK (status IN ('ACTIVE', 'PENDING_VERIFICATION', 'SUSPENDED', 'LOCKED', 'BANNED', 'RESTRICTED', 'ERASURE_PENDING', 'DELETED')),
    erased_at             TIMESTAMPTZ,
    password_hash_enc     BYTEA       NOT NULL,
    must_change_password  BOOLEAN     NOT NULL DEFAULT false,
    mfa_enabled           BOOLEAN     NOT NULL DEFAULT false,
    email_verified_at     TIMESTAMPTZ,
    failed_login_attempts SMALLINT    NOT NULL DEFAULT 0 CHECK (failed_login_attempts >= 0),
    locked_until          TIMESTAMPTZ,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_users_deleted_erased_at CHECK (
        (status = 'DELETED' AND erased_at IS NOT NULL)
        OR (status <> 'DELETED' AND erased_at IS NULL)
    )
);

CREATE INDEX IF NOT EXISTS idx_users_active_game_masters
    ON user_admin.users (role)
    WHERE role = 'GAME_MASTER' AND status = 'ACTIVE';

CREATE OR REPLACE FUNCTION user_admin.fn_users_seal_system_admin_role()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = user_admin, pg_catalog
AS $$
BEGIN
    IF (OLD.role = 'SYSTEM_ADMIN' OR NEW.role = 'SYSTEM_ADMIN') AND OLD.role IS DISTINCT FROM NEW.role THEN
        RAISE EXCEPTION 'SYSTEM_ADMIN role obeys hard single-role exclusivity and cannot transition (% -> %)', OLD.role, NEW.role
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_users_seal_system_admin_role ON user_admin.users;
CREATE TRIGGER trg_users_seal_system_admin_role
    BEFORE UPDATE ON user_admin.users
    FOR EACH ROW
    EXECUTE FUNCTION user_admin.fn_users_seal_system_admin_role();

CREATE OR REPLACE FUNCTION user_admin.fn_users_seal_deleted_tombstone()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = user_admin, pg_catalog
AS $$
BEGIN
    IF OLD.status = 'DELETED' THEN
        RAISE EXCEPTION 'user % is permanently erased (DELETED) and immutable under GDPR Art. 17', OLD.id
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_users_seal_deleted_tombstone ON user_admin.users;
CREATE TRIGGER trg_users_seal_deleted_tombstone
    BEFORE UPDATE ON user_admin.users
    FOR EACH ROW
    EXECUTE FUNCTION user_admin.fn_users_seal_deleted_tombstone();

COMMENT ON TABLE user_admin.users IS
    'Canonical user accounts with per-user PII AEAD encryption, HMAC-SHA-384 email blind index, single-role exclusivity triggers, and irreversible GDPR Art. 17 DELETED tombstone seals (ADR-0010, ADR-0024, ADR-0025).';
COMMENT ON COLUMN user_admin.users.id IS
    'TIER_0_PUBLIC_STRUCTURAL: Permanent RFC 9562 UUIDv7 user identifier.';
COMMENT ON COLUMN user_admin.users.email_enc IS
    'TIER_1_BLIND_INDEXED: ppenc1 AEAD ciphertext of normalized email encrypted via per-user user_pii_dek (user_erasure_keys).';
COMMENT ON COLUMN user_admin.users.email_bidx IS
    'TIER_1_BLIND_INDEXED: 48-byte HMAC-SHA-384 blind index of canonical lowercase email; replaced with 48 CSPRNG bytes on Art. 17 erasure.';
COMMENT ON COLUMN user_admin.users.bidx_key_version IS
    'TIER_1_BLIND_INDEXED: Version of the blind-index master key used to compute email_bidx.';
COMMENT ON COLUMN user_admin.users.display_name_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext of display_name encrypted via per-user user_pii_dek.';
COMMENT ON COLUMN user_admin.users.role IS
    'TIER_0_PUBLIC_STRUCTURAL: Single mutually exclusive platform RBAC role (PLAYER, GAME_MASTER, SYSTEM_ADMIN, SCIENTIST).';
COMMENT ON COLUMN user_admin.users.status IS
    'TIER_0_PUBLIC_STRUCTURAL: Account lifecycle status including GDPR RESTRICTED, ERASURE_PENDING, and sealed DELETED.';
COMMENT ON COLUMN user_admin.users.erased_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when GDPR Art. 17 erasure completed (non-null iff status = DELETED).';
COMMENT ON COLUMN user_admin.users.password_hash_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext wrapping PHC Argon2id password hash via schema DEK.';
COMMENT ON COLUMN user_admin.users.must_change_password IS
    'TIER_0_PUBLIC_STRUCTURAL: Forces password rotation on next login (true on cloud-bootstrapped SYSTEM_ADMIN).';
COMMENT ON COLUMN user_admin.users.mfa_enabled IS
    'TIER_0_PUBLIC_STRUCTURAL: Reports whether at least one verified MFA factor is active.';
COMMENT ON COLUMN user_admin.users.email_verified_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp of verified email ownership.';
COMMENT ON COLUMN user_admin.users.failed_login_attempts IS
    'TIER_0_PUBLIC_STRUCTURAL: Consecutive failed password counter for progressive lockout.';
COMMENT ON COLUMN user_admin.users.locked_until IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC expiration timestamp of temporary failed-login lockout.';
COMMENT ON COLUMN user_admin.users.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC account creation timestamp.';
COMMENT ON COLUMN user_admin.users.updated_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC last account update timestamp.';

-- 4. user_admin.audit_logs
CREATE TABLE IF NOT EXISTS user_admin.audit_logs (
    id              UUID        PRIMARY KEY DEFAULT uuidv7(),
    occurred_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    actor_user_id   UUID,
    actor_role      TEXT,
    action          TEXT        NOT NULL,
    target_type     TEXT        NOT NULL,
    target_id       UUID,
    group_id        UUID,
    correlation_id  UUID        NOT NULL,
    service_version TEXT        NOT NULL,
    old_state_enc   BYTEA,
    new_state_enc   BYTEA,
    metadata_enc    BYTEA       NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_occurred_at
    ON user_admin.audit_logs (occurred_at DESC);

CREATE INDEX IF NOT EXISTS idx_audit_logs_actor_occurred
    ON user_admin.audit_logs (actor_user_id, occurred_at DESC);

CREATE INDEX IF NOT EXISTS idx_audit_logs_correlation_id
    ON user_admin.audit_logs (correlation_id);

COMMENT ON TABLE user_admin.audit_logs IS
    'Append-only zero-PII encrypted governance and security audit ledger (zero FKs; REVOKE UPDATE, DELETE from user_admin_app; ADR-0010, ADR-0024, ADR-0025).';
COMMENT ON COLUMN user_admin.audit_logs.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 audit record identifier bound into row AAD.';
COMMENT ON COLUMN user_admin.audit_logs.occurred_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when the audited action occurred.';
COMMENT ON COLUMN user_admin.audit_logs.actor_user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Non-PII UUIDv7 of acting user (nullable for internal jobs; intentionally zero FK).';
COMMENT ON COLUMN user_admin.audit_logs.actor_role IS
    'TIER_0_PUBLIC_STRUCTURAL: Platform role of actor at the time of action.';
COMMENT ON COLUMN user_admin.audit_logs.action IS
    'TIER_0_PUBLIC_STRUCTURAL: Canonical audited action code.';
COMMENT ON COLUMN user_admin.audit_logs.target_type IS
    'TIER_0_PUBLIC_STRUCTURAL: Audited entity category (for example, user, group, gdpr_request).';
COMMENT ON COLUMN user_admin.audit_logs.target_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Non-PII UUIDv7 of target entity.';
COMMENT ON COLUMN user_admin.audit_logs.group_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Optional campaign Group UUIDv7 context.';
COMMENT ON COLUMN user_admin.audit_logs.correlation_id IS
    'TIER_0_PUBLIC_STRUCTURAL: End-to-end UUIDv7 request correlation identifier.';
COMMENT ON COLUMN user_admin.audit_logs.service_version IS
    'TIER_0_PUBLIC_STRUCTURAL: Producing user-admin SemVer string.';
COMMENT ON COLUMN user_admin.audit_logs.old_state_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext (schema DEK) of strictly zero-PII pre-mutation structural JSON snapshot.';
COMMENT ON COLUMN user_admin.audit_logs.new_state_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext (schema DEK) of strictly zero-PII post-mutation structural JSON snapshot.';
COMMENT ON COLUMN user_admin.audit_logs.metadata_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext (schema DEK) of strictly zero-PII structured audit metadata.';

-- 5. user_admin.outbox_events
CREATE TABLE IF NOT EXISTS user_admin.outbox_events (
    id           UUID        PRIMARY KEY DEFAULT uuidv7(),
    subject      TEXT        NOT NULL,
    payload_enc  BYTEA       NOT NULL,
    headers      JSONB       NOT NULL DEFAULT '{}'::jsonb,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_outbox_events_unpublished
    ON user_admin.outbox_events (created_at)
    WHERE published_at IS NULL;

COMMENT ON TABLE user_admin.outbox_events IS
    'Transactional encrypted outbox relaying non-PII Protobuf EventEnvelope payloads to NATS JetStream USERS_GOVERNANCE (ADR-0005, ADR-0024).';
COMMENT ON COLUMN user_admin.outbox_events.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 event identifier used as row AAD and Nats-Msg-Id deduplication key.';
COMMENT ON COLUMN user_admin.outbox_events.subject IS
    'TIER_0_PUBLIC_STRUCTURAL: Canonical NATS JetStream subject under USERS_GOVERNANCE.';
COMMENT ON COLUMN user_admin.outbox_events.payload_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext (schema DEK) of serialized Protobuf princesspink.common.v1.EventEnvelope.';
COMMENT ON COLUMN user_admin.outbox_events.headers IS
    'TIER_0_PUBLIC_STRUCTURAL: Non-PII JSONB map carrying W3C traceparent/tracestate/baggage and X-Correlation-ID.';
COMMENT ON COLUMN user_admin.outbox_events.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when the outbox event was enqueued.';
COMMENT ON COLUMN user_admin.outbox_events.published_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when JetStream acknowledged publication (NULL while pending).';

-- =============================================================================
-- LEVEL 1 — Tables Referencing user_admin.users
-- =============================================================================

-- 6. user_admin.user_erasure_keys
CREATE TABLE IF NOT EXISTS user_admin.user_erasure_keys (
    user_id          UUID        PRIMARY KEY REFERENCES user_admin.users (id),
    wrapped_user_dek BYTEA,
    wrap_alg         TEXT        NOT NULL CHECK (wrap_alg IN ('HPKE_MLKEM1024_P384_AES256GCM', 'AZURE_HSM_CMK')),
    key_status       TEXT        NOT NULL DEFAULT 'ACTIVE' CHECK (key_status IN ('ACTIVE', 'SHREDDED')),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    shredded_at      TIMESTAMPTZ,
    CONSTRAINT chk_user_erasure_keys_state CHECK (
        (key_status = 'ACTIVE' AND wrapped_user_dek IS NOT NULL AND shredded_at IS NULL)
        OR (key_status = 'SHREDDED' AND wrapped_user_dek IS NULL AND shredded_at IS NOT NULL)
    )
);

CREATE INDEX IF NOT EXISTS idx_user_erasure_keys_shredded
    ON user_admin.user_erasure_keys (shredded_at DESC)
    WHERE key_status = 'SHREDDED';

CREATE OR REPLACE FUNCTION user_admin.fn_user_erasure_keys_seal_shredded()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = user_admin, pg_catalog
AS $$
BEGIN
    IF OLD.key_status = 'SHREDDED' THEN
        RAISE EXCEPTION 'per-user erasure key for user % is permanently SHREDDED and immutable under GDPR Art. 17', OLD.user_id
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_user_erasure_keys_seal_shredded ON user_admin.user_erasure_keys;
CREATE TRIGGER trg_user_erasure_keys_seal_shredded
    BEFORE UPDATE ON user_admin.user_erasure_keys
    FOR EACH ROW
    EXECUTE FUNCTION user_admin.fn_user_erasure_keys_seal_shredded();

COMMENT ON TABLE user_admin.user_erasure_keys IS
    'Per-user quantum-safe PII DEK store enabling irreversible GDPR Art. 17 crypto-shredding across live data and PITR backups (ADR-0024, ADR-0025); REVOKE DELETE from user_admin_app.';
COMMENT ON COLUMN user_admin.user_erasure_keys.user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: 1:1 primary key referencing user_admin.users(id).';
COMMENT ON COLUMN user_admin.user_erasure_keys.wrapped_user_dek IS
    'TIER_2_COLUMN_ENCRYPTED: HPKE ML-KEM-1024+P-384 wrapped 256-bit user_pii_dek; set NULL atomically on Art. 17 erasure.';
COMMENT ON COLUMN user_admin.user_erasure_keys.wrap_alg IS
    'TIER_0_PUBLIC_STRUCTURAL: Key-wrapping algorithm used for wrapped_user_dek.';
COMMENT ON COLUMN user_admin.user_erasure_keys.key_status IS
    'TIER_0_PUBLIC_STRUCTURAL: ACTIVE or irreversibly sealed SHREDDED state.';
COMMENT ON COLUMN user_admin.user_erasure_keys.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC key provisioning timestamp.';
COMMENT ON COLUMN user_admin.user_erasure_keys.shredded_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when wrapped_user_dek was destroyed.';

-- 7. user_admin.user_consents
CREATE TABLE IF NOT EXISTS user_admin.user_consents (
    id                    UUID        PRIMARY KEY DEFAULT uuidv7(),
    user_id               UUID        NOT NULL REFERENCES user_admin.users (id),
    purpose               TEXT        NOT NULL CHECK (purpose IN ('PRIVACY_NOTICE_ACKNOWLEDGED', 'AGE_THRESHOLD_ATTESTED', 'OPTIONAL_COMMUNITY_DISPLAY', 'OPTIONAL_PRODUCT_COMMUNICATIONS')),
    granted               BOOLEAN     NOT NULL,
    policy_version        TEXT        NOT NULL,
    policy_content_sha384 TEXT        NOT NULL,
    source                TEXT        NOT NULL CHECK (source IN ('SIGN_UP', 'ACCOUNT_PRIVACY_UI', 'API', 'ADMIN_RECORDED')),
    recorded_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_user_consents_user_purpose_recorded
    ON user_admin.user_consents (user_id, purpose, recorded_at DESC);

COMMENT ON TABLE user_admin.user_consents IS
    'Append-only GDPR Art. 7(1) proof-of-consent and Art. 8 boolean age-threshold attestation ledger (zero real birthdates; REVOKE UPDATE, DELETE from user_admin_app; ADR-0025).';
COMMENT ON COLUMN user_admin.user_consents.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 consent ledger entry identifier.';
COMMENT ON COLUMN user_admin.user_consents.user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Data subject user UUIDv7.';
COMMENT ON COLUMN user_admin.user_consents.purpose IS
    'TIER_0_PUBLIC_STRUCTURAL: Closed GDPR consent or transparency notice purpose enum.';
COMMENT ON COLUMN user_admin.user_consents.granted IS
    'TIER_0_PUBLIC_STRUCTURAL: Boolean consent grant/withdrawal or age-threshold attestation flag.';
COMMENT ON COLUMN user_admin.user_consents.policy_version IS
    'TIER_0_PUBLIC_STRUCTURAL: Version string of the acknowledged Privacy Policy revision.';
COMMENT ON COLUMN user_admin.user_consents.policy_content_sha384 IS
    'TIER_0_PUBLIC_STRUCTURAL: SHA-384 digest pinning the exact policy notice text.';
COMMENT ON COLUMN user_admin.user_consents.source IS
    'TIER_0_PUBLIC_STRUCTURAL: Capture channel (SIGN_UP, ACCOUNT_PRIVACY_UI, API, ADMIN_RECORDED).';
COMMENT ON COLUMN user_admin.user_consents.recorded_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when the consent event was recorded.';

-- 8. user_admin.system_state
CREATE TABLE IF NOT EXISTS user_admin.system_state (
    id                        SMALLINT    PRIMARY KEY CHECK (id = 1),
    bootstrap_completed_at    TIMESTAMPTZ NOT NULL,
    initial_system_admin_id   UUID        NOT NULL REFERENCES user_admin.users (id),
    bootstrap_service_version TEXT        NOT NULL,
    environment               TEXT        NOT NULL CHECK (environment IN ('local', 'dev', 'staging', 'prod')),
    initial_gm_nominated_at   TIMESTAMPTZ,
    initial_gm_user_id        UUID        REFERENCES user_admin.users (id)
);

CREATE OR REPLACE FUNCTION user_admin.fn_system_state_seal_bootstrap()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = user_admin, pg_catalog
AS $$
BEGIN
    IF OLD.id IS DISTINCT FROM NEW.id
       OR OLD.bootstrap_completed_at IS DISTINCT FROM NEW.bootstrap_completed_at
       OR OLD.initial_system_admin_id IS DISTINCT FROM NEW.initial_system_admin_id
       OR OLD.bootstrap_service_version IS DISTINCT FROM NEW.bootstrap_service_version
       OR OLD.environment IS DISTINCT FROM NEW.environment THEN
        RAISE EXCEPTION 'user_admin.system_state bootstrap seal columns are permanently immutable (ADR-0017)'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_system_state_seal_bootstrap ON user_admin.system_state;
CREATE TRIGGER trg_system_state_seal_bootstrap
    BEFORE UPDATE ON user_admin.system_state
    FOR EACH ROW
    EXECUTE FUNCTION user_admin.fn_system_state_seal_bootstrap();

COMMENT ON TABLE user_admin.system_state IS
    'Singleton sealed setup lock table protecting initial SYSTEM_ADMIN bootstrap and coordinating active_gm_count == 0 nomination locking (REVOKE DELETE from user_admin_app; ADR-0010, ADR-0017).';
COMMENT ON COLUMN user_admin.system_state.id IS
    'TIER_0_PUBLIC_STRUCTURAL: Singleton primary key fixed to 1.';
COMMENT ON COLUMN user_admin.system_state.bootstrap_completed_at IS
    'TIER_0_PUBLIC_STRUCTURAL: Permanently sealed UTC timestamp of initial setup completion.';
COMMENT ON COLUMN user_admin.system_state.initial_system_admin_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Permanently sealed UUIDv7 of setup-provisioned SYSTEM_ADMIN.';
COMMENT ON COLUMN user_admin.system_state.bootstrap_service_version IS
    'TIER_0_PUBLIC_STRUCTURAL: Permanently sealed user-admin SemVer at bootstrap time.';
COMMENT ON COLUMN user_admin.system_state.environment IS
    'TIER_0_PUBLIC_STRUCTURAL: Permanently sealed environment name (local, dev, staging, prod).';
COMMENT ON COLUMN user_admin.system_state.initial_gm_nominated_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when the first GAME_MASTER was nominated.';
COMMENT ON COLUMN user_admin.system_state.initial_gm_user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: UUIDv7 of the initially nominated GAME_MASTER.';

-- 9. user_admin.email_verification_tokens
CREATE TABLE IF NOT EXISTS user_admin.email_verification_tokens (
    id         UUID        PRIMARY KEY DEFAULT uuidv7(),
    user_id    UUID        NOT NULL REFERENCES user_admin.users (id),
    token_hash BYTEA       NOT NULL UNIQUE CHECK (octet_length(token_hash) = 48),
    expires_at TIMESTAMPTZ NOT NULL,
    used_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_email_verification_tokens_user_created
    ON user_admin.email_verification_tokens (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_email_verification_tokens_unused_expires
    ON user_admin.email_verification_tokens (expires_at)
    WHERE used_at IS NULL;

COMMENT ON TABLE user_admin.email_verification_tokens IS
    'Single-use SHA-384 hashed email verification tokens purged 7d past expiry or immediately on GDPR Art. 17 erasure (ADR-0010, ADR-0024, ADR-0025).';
COMMENT ON COLUMN user_admin.email_verification_tokens.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 token row identifier.';
COMMENT ON COLUMN user_admin.email_verification_tokens.user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Owning user UUIDv7.';
COMMENT ON COLUMN user_admin.email_verification_tokens.token_hash IS
    'TIER_0_PUBLIC_STRUCTURAL: 48-byte SHA-384 digest of >= 256-bit crypto/rand opaque token.';
COMMENT ON COLUMN user_admin.email_verification_tokens.expires_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC token expiration timestamp.';
COMMENT ON COLUMN user_admin.email_verification_tokens.used_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC single-use consumption timestamp.';
COMMENT ON COLUMN user_admin.email_verification_tokens.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC token creation timestamp.';

-- 10. user_admin.email_change_tokens
CREATE TABLE IF NOT EXISTS user_admin.email_change_tokens (
    id               UUID        PRIMARY KEY DEFAULT uuidv7(),
    user_id          UUID        NOT NULL REFERENCES user_admin.users (id),
    new_email_enc    BYTEA       NOT NULL,
    new_email_bidx   BYTEA       NOT NULL CHECK (octet_length(new_email_bidx) = 48),
    bidx_key_version SMALLINT    NOT NULL DEFAULT 1 CHECK (bidx_key_version >= 1),
    token_hash       BYTEA       NOT NULL UNIQUE CHECK (octet_length(token_hash) = 48),
    expires_at       TIMESTAMPTZ NOT NULL,
    used_at          TIMESTAMPTZ,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_email_change_tokens_user_created
    ON user_admin.email_change_tokens (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_email_change_tokens_unused_expires
    ON user_admin.email_change_tokens (expires_at)
    WHERE used_at IS NULL;

COMMENT ON TABLE user_admin.email_change_tokens IS
    'Single-use tokens powering GDPR Art. 16 verified email rectification; hard-deleted on erasure or 7d past expiry (ADR-0024, ADR-0025).';
COMMENT ON COLUMN user_admin.email_change_tokens.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 token row identifier.';
COMMENT ON COLUMN user_admin.email_change_tokens.user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Owning user UUIDv7.';
COMMENT ON COLUMN user_admin.email_change_tokens.new_email_enc IS
    'TIER_1_BLIND_INDEXED: ppenc1 AEAD ciphertext of pending new email encrypted via per-user user_pii_dek.';
COMMENT ON COLUMN user_admin.email_change_tokens.new_email_bidx IS
    'TIER_1_BLIND_INDEXED: 48-byte HMAC-SHA-384 blind index of pending normalized new email.';
COMMENT ON COLUMN user_admin.email_change_tokens.bidx_key_version IS
    'TIER_1_BLIND_INDEXED: Blind-index key version used for new_email_bidx.';
COMMENT ON COLUMN user_admin.email_change_tokens.token_hash IS
    'TIER_0_PUBLIC_STRUCTURAL: 48-byte SHA-384 digest of >= 256-bit crypto/rand verification token.';
COMMENT ON COLUMN user_admin.email_change_tokens.expires_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC token expiration timestamp.';
COMMENT ON COLUMN user_admin.email_change_tokens.used_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC single-use confirmation timestamp.';
COMMENT ON COLUMN user_admin.email_change_tokens.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC token creation timestamp.';

-- 11. user_admin.password_reset_tokens
CREATE TABLE IF NOT EXISTS user_admin.password_reset_tokens (
    id         UUID        PRIMARY KEY DEFAULT uuidv7(),
    user_id    UUID        NOT NULL REFERENCES user_admin.users (id),
    token_hash BYTEA       NOT NULL UNIQUE CHECK (octet_length(token_hash) = 48),
    expires_at TIMESTAMPTZ NOT NULL,
    used_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_password_reset_tokens_user_created
    ON user_admin.password_reset_tokens (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_password_reset_tokens_unused_expires
    ON user_admin.password_reset_tokens (expires_at)
    WHERE used_at IS NULL;

COMMENT ON TABLE user_admin.password_reset_tokens IS
    'Single-use SHA-384 hashed password reset tokens purged 7d past expiry or immediately on GDPR Art. 17 erasure (ADR-0010, ADR-0024, ADR-0025).';
COMMENT ON COLUMN user_admin.password_reset_tokens.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 token row identifier.';
COMMENT ON COLUMN user_admin.password_reset_tokens.user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Owning user UUIDv7.';
COMMENT ON COLUMN user_admin.password_reset_tokens.token_hash IS
    'TIER_0_PUBLIC_STRUCTURAL: 48-byte SHA-384 digest of >= 256-bit crypto/rand reset token.';
COMMENT ON COLUMN user_admin.password_reset_tokens.expires_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC token expiration timestamp.';
COMMENT ON COLUMN user_admin.password_reset_tokens.used_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC single-use consumption timestamp.';
COMMENT ON COLUMN user_admin.password_reset_tokens.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC token creation timestamp.';

-- 12. user_admin.mfa_credentials
CREATE TABLE IF NOT EXISTS user_admin.mfa_credentials (
    id                 UUID        PRIMARY KEY DEFAULT uuidv7(),
    user_id            UUID        NOT NULL REFERENCES user_admin.users (id),
    method             TEXT        NOT NULL CHECK (method IN ('TOTP', 'WEBAUTHN')),
    encrypted_secret   BYTEA,
    last_used_timestep BIGINT,
    credential_id      BYTEA       UNIQUE,
    public_key_enc     BYTEA,
    sign_count         BIGINT      CHECK (sign_count IS NULL OR sign_count >= 0),
    verified_at        TIMESTAMPTZ,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_mfa_credentials_method_fields CHECK (
        (method = 'TOTP' AND encrypted_secret IS NOT NULL AND credential_id IS NULL)
        OR (method = 'WEBAUTHN' AND credential_id IS NOT NULL AND public_key_enc IS NOT NULL AND encrypted_secret IS NULL)
    )
);

CREATE INDEX IF NOT EXISTS idx_mfa_credentials_user_method
    ON user_admin.mfa_credentials (user_id, method);

COMMENT ON TABLE user_admin.mfa_credentials IS
    'Column-encrypted TOTP and WebAuthn MFA factors sealed via schema DEK with row-bound AAD; hard-deleted immediately on GDPR Art. 17 erasure (ADR-0010, ADR-0024, ADR-0025).';
COMMENT ON COLUMN user_admin.mfa_credentials.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 MFA credential identifier.';
COMMENT ON COLUMN user_admin.mfa_credentials.user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Owning user UUIDv7.';
COMMENT ON COLUMN user_admin.mfa_credentials.method IS
    'TIER_0_PUBLIC_STRUCTURAL: MFA factor method (TOTP or WEBAUTHN).';
COMMENT ON COLUMN user_admin.mfa_credentials.encrypted_secret IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext (schema DEK) of RFC 6238 TOTP shared secret.';
COMMENT ON COLUMN user_admin.mfa_credentials.last_used_timestep IS
    'TIER_0_PUBLIC_STRUCTURAL: Last accepted TOTP 30-second step for replay prevention.';
COMMENT ON COLUMN user_admin.mfa_credentials.credential_id IS
    'TIER_0_PUBLIC_STRUCTURAL: WebAuthn authenticator credential identifier bytes.';
COMMENT ON COLUMN user_admin.mfa_credentials.public_key_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext (schema DEK) of WebAuthn COSE public key.';
COMMENT ON COLUMN user_admin.mfa_credentials.sign_count IS
    'TIER_0_PUBLIC_STRUCTURAL: Monotonic WebAuthn authenticator signature counter.';
COMMENT ON COLUMN user_admin.mfa_credentials.verified_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when enrollment confirmation succeeded.';
COMMENT ON COLUMN user_admin.mfa_credentials.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC creation timestamp.';

-- 13. user_admin.mfa_recovery_codes
CREATE TABLE IF NOT EXISTS user_admin.mfa_recovery_codes (
    id         UUID        PRIMARY KEY DEFAULT uuidv7(),
    user_id    UUID        NOT NULL REFERENCES user_admin.users (id),
    code_hash  TEXT        NOT NULL,
    used_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_mfa_recovery_codes_unused
    ON user_admin.mfa_recovery_codes (user_id)
    WHERE used_at IS NULL;

COMMENT ON TABLE user_admin.mfa_recovery_codes IS
    'Single-use hashed MFA backup recovery codes; hard-deleted immediately on GDPR Art. 17 erasure (ADR-0010, ADR-0025).';
COMMENT ON COLUMN user_admin.mfa_recovery_codes.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 recovery code identifier.';
COMMENT ON COLUMN user_admin.mfa_recovery_codes.user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Owning user UUIDv7.';
COMMENT ON COLUMN user_admin.mfa_recovery_codes.code_hash IS
    'TIER_0_PUBLIC_STRUCTURAL: Argon2id or keyed HMAC-SHA-384 digest of single-use recovery code.';
COMMENT ON COLUMN user_admin.mfa_recovery_codes.used_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC single-use burn timestamp.';
COMMENT ON COLUMN user_admin.mfa_recovery_codes.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC creation timestamp.';

-- 14. user_admin.sessions
CREATE TABLE IF NOT EXISTS user_admin.sessions (
    id                 UUID        PRIMARY KEY DEFAULT uuidv7(),
    user_id            UUID        NOT NULL REFERENCES user_admin.users (id),
    token_family_id    UUID        NOT NULL,
    refresh_token_hash BYTEA       NOT NULL UNIQUE CHECK (octet_length(refresh_token_hash) = 48),
    session_scope      TEXT        NOT NULL DEFAULT 'FULL' CHECK (session_scope IN ('FULL', 'BOOTSTRAP_ONBOARDING_ONLY', 'PRIVACY_ONLY')),
    mfa_verified_at    TIMESTAMPTZ,
    user_agent_hash    BYTEA       NOT NULL CHECK (octet_length(user_agent_hash) IN (0, 48)),
    ip_prefix_enc      BYTEA,
    last_presence_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at         TIMESTAMPTZ NOT NULL,
    revoked_at         TIMESTAMPTZ,
    revoked_reason     TEXT,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_sessions_active_user
    ON user_admin.sessions (user_id)
    WHERE revoked_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_sessions_token_family
    ON user_admin.sessions (token_family_id);

CREATE INDEX IF NOT EXISTS idx_sessions_active_presence
    ON user_admin.sessions (last_presence_at DESC)
    WHERE revoked_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_sessions_expires_at
    ON user_admin.sessions (expires_at);

COMMENT ON TABLE user_admin.sessions IS
    'Rotating refresh-token sessions supporting reuse detection, Eco Modus two-state presence, BOOTSTRAP_ONBOARDING_ONLY, and GDPR PRIVACY_ONLY scope (ADR-0010, ADR-0018, ADR-0024, ADR-0025).';
COMMENT ON COLUMN user_admin.sessions.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 session identifier.';
COMMENT ON COLUMN user_admin.sessions.user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Authenticated user UUIDv7.';
COMMENT ON COLUMN user_admin.sessions.token_family_id IS
    'TIER_0_PUBLIC_STRUCTURAL: UUIDv7 family identifier for refresh-token reuse revocation.';
COMMENT ON COLUMN user_admin.sessions.refresh_token_hash IS
    'TIER_0_PUBLIC_STRUCTURAL: 48-byte SHA-384 digest of >= 256-bit crypto/rand refresh token.';
COMMENT ON COLUMN user_admin.sessions.session_scope IS
    'TIER_0_PUBLIC_STRUCTURAL: Session scope (FULL, BOOTSTRAP_ONBOARDING_ONLY, PRIVACY_ONLY).';
COMMENT ON COLUMN user_admin.sessions.mfa_verified_at IS
    'TIER_0_PUBLIC_STRUCTURAL: Latest MFA verification timestamp preserved across refresh rotation for <= 5m step-up checks.';
COMMENT ON COLUMN user_admin.sessions.user_agent_hash IS
    'TIER_0_PUBLIC_STRUCTURAL: 48-byte HMAC-SHA-384 user-agent fingerprint (empty bytea on Art. 17 scrub).';
COMMENT ON COLUMN user_admin.sessions.ip_prefix_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext (per-user user_pii_dek) of truncated /24 or /48 client IP prefix; nulled on Art. 17 scrub.';
COMMENT ON COLUMN user_admin.sessions.last_presence_at IS
    'TIER_0_PUBLIC_STRUCTURAL: Latest Eco Modus active presence timestamp.';
COMMENT ON COLUMN user_admin.sessions.expires_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC refresh-session expiration timestamp.';
COMMENT ON COLUMN user_admin.sessions.revoked_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC revocation timestamp (NULL while active).';
COMMENT ON COLUMN user_admin.sessions.revoked_reason IS
    'TIER_0_PUBLIC_STRUCTURAL: Bounded non-PII revocation reason code.';
COMMENT ON COLUMN user_admin.sessions.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC session creation timestamp.';

-- 15. user_admin.gm_promotion_requests
CREATE TABLE IF NOT EXISTS user_admin.gm_promotion_requests (
    id                  UUID        PRIMARY KEY DEFAULT uuidv7(),
    requester_user_id   UUID        NOT NULL REFERENCES user_admin.users (id),
    target_gm_user_id   UUID        NOT NULL REFERENCES user_admin.users (id),
    status              TEXT        NOT NULL CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED', 'CANCELLED', 'EXPIRED')),
    request_note_enc    BYTEA,
    decision_reason_enc BYTEA,
    decided_at          TIMESTAMPTZ,
    expires_at          TIMESTAMPTZ NOT NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_gm_promotion_no_self_request CHECK (requester_user_id <> target_gm_user_id)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_gm_promotion_requests_one_pending_per_requester
    ON user_admin.gm_promotion_requests (requester_user_id)
    WHERE status = 'PENDING';

CREATE INDEX IF NOT EXISTS idx_gm_promotion_requests_target_status_expires
    ON user_admin.gm_promotion_requests (target_gm_user_id, status, expires_at);

COMMENT ON TABLE user_admin.gm_promotion_requests IS
    'Peer PLAYER -> GAME_MASTER promotion requests preventing self-promotion and limiting each Player to one open request (ADR-0010, ADR-0024, ADR-0025).';
COMMENT ON COLUMN user_admin.gm_promotion_requests.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 promotion request identifier.';
COMMENT ON COLUMN user_admin.gm_promotion_requests.requester_user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Requesting active PLAYER UUIDv7.';
COMMENT ON COLUMN user_admin.gm_promotion_requests.target_gm_user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Addressed active GAME_MASTER UUIDv7.';
COMMENT ON COLUMN user_admin.gm_promotion_requests.status IS
    'TIER_0_PUBLIC_STRUCTURAL: Request status (PENDING, APPROVED, REJECTED, CANCELLED, EXPIRED).';
COMMENT ON COLUMN user_admin.gm_promotion_requests.request_note_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext (requester user_pii_dek) of promotion note; nulled on Art. 17 erasure or 90d post-terminal scrub.';
COMMENT ON COLUMN user_admin.gm_promotion_requests.decision_reason_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext (schema DEK) of reviewing GM decision rationale.';
COMMENT ON COLUMN user_admin.gm_promotion_requests.decided_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC decision timestamp.';
COMMENT ON COLUMN user_admin.gm_promotion_requests.expires_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC pending review deadline.';
COMMENT ON COLUMN user_admin.gm_promotion_requests.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC creation timestamp.';

-- 16. user_admin.user_bans
CREATE TABLE IF NOT EXISTS user_admin.user_bans (
    id                 UUID        PRIMARY KEY DEFAULT uuidv7(),
    user_id            UUID        NOT NULL REFERENCES user_admin.users (id),
    banned_by_admin_id UUID        NOT NULL REFERENCES user_admin.users (id),
    prior_role         TEXT        NOT NULL CHECK (prior_role IN ('PLAYER', 'GAME_MASTER', 'SCIENTIST')),
    reason_enc         BYTEA       NOT NULL,
    banned_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    retention_expires_at TIMESTAMPTZ,
    lifted_at          TIMESTAMPTZ,
    lifted_by_admin_id UUID        REFERENCES user_admin.users (id),
    lift_reason_enc    BYTEA,
    CONSTRAINT chk_user_bans_no_self_ban CHECK (user_id <> banned_by_admin_id),
    CONSTRAINT chk_user_bans_lift_pair CHECK (
        (lifted_at IS NULL AND lifted_by_admin_id IS NULL)
        OR (lifted_at IS NOT NULL AND lifted_by_admin_id IS NOT NULL)
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_user_bans_single_active
    ON user_admin.user_bans (user_id)
    WHERE lifted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_user_bans_user_banned_at
    ON user_admin.user_bans (user_id, banned_at DESC);

CREATE INDEX IF NOT EXISTS idx_user_bans_retention_expires
    ON user_admin.user_bans (retention_expires_at)
    WHERE retention_expires_at IS NOT NULL;

COMMENT ON TABLE user_admin.user_bans IS
    'Immutable governance record of SYSTEM_ADMIN user bans with optional bounded Art. 17(3)(e) hold retention (REVOKE DELETE from user_admin_app; ADR-0010, ADR-0024, ADR-0025).';
COMMENT ON COLUMN user_admin.user_bans.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 ban record identifier.';
COMMENT ON COLUMN user_admin.user_bans.user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Banned user UUIDv7 (PLAYER, GAME_MASTER, or SCIENTIST).';
COMMENT ON COLUMN user_admin.user_bans.banned_by_admin_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Enacting SYSTEM_ADMIN UUIDv7.';
COMMENT ON COLUMN user_admin.user_bans.prior_role IS
    'TIER_0_PUBLIC_STRUCTURAL: Role immediately prior to banning (never SYSTEM_ADMIN).';
COMMENT ON COLUMN user_admin.user_bans.reason_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext (schema DEK) of mandatory administrative ban rationale.';
COMMENT ON COLUMN user_admin.user_bans.banned_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when ban took effect.';
COMMENT ON COLUMN user_admin.user_bans.retention_expires_at IS
    'TIER_0_PUBLIC_STRUCTURAL: Optional bounded Art. 17(3)(e) legal-hold expiration timestamp after banned-user erasure.';
COMMENT ON COLUMN user_admin.user_bans.lifted_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC unban timestamp (NULL while ban is active).';
COMMENT ON COLUMN user_admin.user_bans.lifted_by_admin_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Unbanning SYSTEM_ADMIN UUIDv7.';
COMMENT ON COLUMN user_admin.user_bans.lift_reason_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext (schema DEK) of administrative unban rationale.';

-- 17. user_admin.gdpr_requests
CREATE TABLE IF NOT EXISTS user_admin.gdpr_requests (
    id                    UUID        PRIMARY KEY DEFAULT uuidv7(),
    user_id               UUID        NOT NULL REFERENCES user_admin.users (id),
    request_type          TEXT        NOT NULL CHECK (request_type IN ('ACCESS_EXPORT', 'RECTIFICATION', 'ERASURE', 'RESTRICTION', 'OBJECTION')),
    status                TEXT        NOT NULL CHECK (status IN ('PENDING', 'IN_PROGRESS', 'GRACE_PERIOD', 'COMPLETED', 'REJECTED', 'CANCELLED', 'PARTIALLY_RETAINED_LEGAL_HOLD')),
    grounds_code          TEXT,
    user_statement_enc    BYTEA,
    resolution_reason_enc BYTEA,
    legal_hold_basis      TEXT        CHECK (legal_hold_basis IS NULL OR legal_hold_basis IN ('ART_17_3_B_LEGAL_OBLIGATION', 'ART_17_3_E_ABUSE_PREVENTION', 'ART_17_3_E_LEGAL_CLAIMS')),
    requested_by_actor_id UUID        NOT NULL REFERENCES user_admin.users (id),
    resolved_by_admin_id  UUID        REFERENCES user_admin.users (id),
    requested_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    due_at                TIMESTAMPTZ NOT NULL DEFAULT (now() + INTERVAL '30 days'),
    extended_due_at       TIMESTAMPTZ,
    execute_after         TIMESTAMPTZ,
    completed_at          TIMESTAMPTZ,
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_gdpr_requests_extension_bound CHECK (
        extended_due_at IS NULL OR extended_due_at <= requested_at + INTERVAL '90 days'
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_gdpr_requests_one_open_per_type
    ON user_admin.gdpr_requests (user_id, request_type)
    WHERE status IN ('PENDING', 'IN_PROGRESS', 'GRACE_PERIOD');

CREATE INDEX IF NOT EXISTS idx_gdpr_requests_grace_period_execute
    ON user_admin.gdpr_requests (status, execute_after)
    WHERE status = 'GRACE_PERIOD';

CREATE INDEX IF NOT EXISTS idx_gdpr_requests_open_due_at
    ON user_admin.gdpr_requests (status, due_at)
    WHERE status IN ('PENDING', 'IN_PROGRESS', 'GRACE_PERIOD');

COMMENT ON TABLE user_admin.gdpr_requests IS
    'Authoritative GDPR Chapter III Data-Subject Request workflow, Art. 12(3) SLA tracker, erasure grace-period scheduler, and Art. 17(3) legal-hold ledger (REVOKE DELETE from user_admin_app; ADR-0025).';
COMMENT ON COLUMN user_admin.gdpr_requests.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 DSR identifier.';
COMMENT ON COLUMN user_admin.gdpr_requests.user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Data subject user UUIDv7.';
COMMENT ON COLUMN user_admin.gdpr_requests.request_type IS
    'TIER_0_PUBLIC_STRUCTURAL: Statutory right invoked (ACCESS_EXPORT, RECTIFICATION, ERASURE, RESTRICTION, OBJECTION).';
COMMENT ON COLUMN user_admin.gdpr_requests.status IS
    'TIER_0_PUBLIC_STRUCTURAL: DSR lifecycle state.';
COMMENT ON COLUMN user_admin.gdpr_requests.grounds_code IS
    'TIER_0_PUBLIC_STRUCTURAL: Bounded non-PII statutory ground code.';
COMMENT ON COLUMN user_admin.gdpr_requests.user_statement_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext (per-user user_pii_dek) of user DSR statement; nulled on Art. 17 erasure.';
COMMENT ON COLUMN user_admin.gdpr_requests.resolution_reason_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext (schema DEK, zero PII) of admin resolution summary.';
COMMENT ON COLUMN user_admin.gdpr_requests.legal_hold_basis IS
    'TIER_0_PUBLIC_STRUCTURAL: Optional Art. 17(3) statutory hold basis.';
COMMENT ON COLUMN user_admin.gdpr_requests.requested_by_actor_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Initiating user or admin actor UUIDv7.';
COMMENT ON COLUMN user_admin.gdpr_requests.resolved_by_admin_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Resolving SYSTEM_ADMIN UUIDv7.';
COMMENT ON COLUMN user_admin.gdpr_requests.requested_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC request submission timestamp.';
COMMENT ON COLUMN user_admin.gdpr_requests.due_at IS
    'TIER_0_PUBLIC_STRUCTURAL: Statutory Art. 12(3) response deadline (default requested_at + 30 days).';
COMMENT ON COLUMN user_admin.gdpr_requests.extended_due_at IS
    'TIER_0_PUBLIC_STRUCTURAL: Optional Art. 12(3) extended deadline (max requested_at + 90 days).';
COMMENT ON COLUMN user_admin.gdpr_requests.execute_after IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp after which gdpr-sweep executes scheduled Art. 17 erasure.';
COMMENT ON COLUMN user_admin.gdpr_requests.completed_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC completion or termination timestamp.';
COMMENT ON COLUMN user_admin.gdpr_requests.updated_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC last modification timestamp.';

-- 18. user_admin.eco_mode_policies
CREATE TABLE IF NOT EXISTS user_admin.eco_mode_policies (
    id                  SMALLINT    PRIMARY KEY CHECK (id = 1),
    profile             TEXT        NOT NULL CHECK (profile IN ('OFF', 'BALANCED', 'DEEP_ECO')),
    tier_overrides      JSONB       NOT NULL DEFAULT '{}'::jsonb,
    updated_by_admin_id UUID        NOT NULL REFERENCES user_admin.users (id),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

COMMENT ON TABLE user_admin.eco_mode_policies IS
    'Singleton MFA-audited Eco Modus operational policy broadcast via eco.config.updated (ADR-0018, ADR-0024).';
COMMENT ON COLUMN user_admin.eco_mode_policies.id IS
    'TIER_0_PUBLIC_STRUCTURAL: Singleton primary key fixed to 1.';
COMMENT ON COLUMN user_admin.eco_mode_policies.profile IS
    'TIER_0_PUBLIC_STRUCTURAL: Active Eco Modus profile (OFF, BALANCED, DEEP_ECO).';
COMMENT ON COLUMN user_admin.eco_mode_policies.tier_overrides IS
    'TIER_3_FIELD_ENCRYPTED_JSONB: Per-tier cooldown/pin overrides sealing sensitive notes via _ppenc envelopes.';
COMMENT ON COLUMN user_admin.eco_mode_policies.updated_by_admin_id IS
    'TIER_0_PUBLIC_STRUCTURAL: SYSTEM_ADMIN UUIDv7 who last updated the policy.';
COMMENT ON COLUMN user_admin.eco_mode_policies.updated_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC last update timestamp.';

-- 19. user_admin.groups
CREATE TABLE IF NOT EXISTS user_admin.groups (
    id                UUID        PRIMARY KEY DEFAULT uuidv7(),
    name_enc          BYTEA       NOT NULL,
    game_master_id    UUID        NOT NULL REFERENCES user_admin.users (id),
    status            TEXT        NOT NULL CHECK (status IN ('LOBBY', 'ACTIVE', 'PAUSED_NO_GM', 'ARCHIVED')),
    sim_start_date    DATE,
    simulation_config JSONB       NOT NULL DEFAULT '{}'::jsonb,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_groups_start_date_required_after_lobby CHECK (
        status = 'LOBBY' OR sim_start_date IS NOT NULL
    )
);

CREATE INDEX IF NOT EXISTS idx_groups_gm_status
    ON user_admin.groups (game_master_id, status);

CREATE INDEX IF NOT EXISTS idx_groups_status_updated
    ON user_admin.groups (status, updated_at DESC);

COMMENT ON TABLE user_admin.groups IS
    'Authoritative campaign Group metadata, encrypted campaign name, GM ownership, mandatory start date, and Tier 3 field-encrypted simulation_config (ADR-0010, ADR-0024).';
COMMENT ON COLUMN user_admin.groups.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 Group identifier.';
COMMENT ON COLUMN user_admin.groups.name_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext (schema DEK) of campaign Group display name.';
COMMENT ON COLUMN user_admin.groups.game_master_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Managing GAME_MASTER user UUIDv7.';
COMMENT ON COLUMN user_admin.groups.status IS
    'TIER_0_PUBLIC_STRUCTURAL: Group lifecycle state (LOBBY, ACTIVE, PAUSED_NO_GM, ARCHIVED).';
COMMENT ON COLUMN user_admin.groups.sim_start_date IS
    'TIER_0_PUBLIC_STRUCTURAL: Simulated campaign start calendar date (00:00 h; mandatory once ACTIVE).';
COMMENT ON COLUMN user_admin.groups.simulation_config IS
    'TIER_3_FIELD_ENCRYPTED_JSONB: Versioned campaign configuration sealing sensitive nested fields via _ppenc envelopes.';
COMMENT ON COLUMN user_admin.groups.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC Group creation timestamp.';
COMMENT ON COLUMN user_admin.groups.updated_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC last update timestamp.';

-- =============================================================================
-- LEVEL 2 — Tables Referencing Level 1 & Level 0 Tables
-- =============================================================================

-- 20. user_admin.group_memberships
CREATE TABLE IF NOT EXISTS user_admin.group_memberships (
    id                    UUID        PRIMARY KEY DEFAULT uuidv7(),
    group_id              UUID        NOT NULL REFERENCES user_admin.groups (id),
    user_id               UUID        NOT NULL REFERENCES user_admin.users (id),
    member_role           TEXT        NOT NULL CHECK (member_role IN ('PLAYER', 'GAME_MASTER')),
    selected_character_id UUID,
    selection_locked_at   TIMESTAMPTZ,
    joined_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
    removed_at            TIMESTAMPTZ
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_group_memberships_active_user_per_group
    ON user_admin.group_memberships (group_id, user_id)
    WHERE removed_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_group_memberships_active_character_per_group
    ON user_admin.group_memberships (group_id, selected_character_id)
    WHERE selected_character_id IS NOT NULL AND removed_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_group_memberships_selected_character
    ON user_admin.group_memberships (selected_character_id)
    WHERE removed_at IS NULL;

CREATE OR REPLACE FUNCTION user_admin.fn_group_memberships_reject_non_gameplay_roles()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = user_admin, pg_catalog
AS $$
DECLARE
    v_role TEXT;
BEGIN
    SELECT u.role INTO v_role
    FROM user_admin.users AS u
    WHERE u.id = NEW.user_id;

    IF v_role IN ('SYSTEM_ADMIN', 'SCIENTIST') THEN
        RAISE EXCEPTION 'user % with role % is strictly forbidden from joining campaign groups (ADR-0010, ADR-0015)', NEW.user_id, v_role
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_group_memberships_reject_non_gameplay_roles ON user_admin.group_memberships;
CREATE TRIGGER trg_group_memberships_reject_non_gameplay_roles
    BEFORE INSERT OR UPDATE OF user_id ON user_admin.group_memberships
    FOR EACH ROW
    EXECUTE FUNCTION user_admin.fn_group_memberships_reject_non_gameplay_roles();

COMMENT ON TABLE user_admin.group_memberships IS
    'Enforces campaign Group membership, hard exclusion of SYSTEM_ADMIN and SCIENTIST via trigger, and one-character-per-player-per-group uniqueness (ADR-0010, ADR-0015).';
COMMENT ON COLUMN user_admin.group_memberships.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 membership row identifier.';
COMMENT ON COLUMN user_admin.group_memberships.group_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Owning campaign Group UUIDv7.';
COMMENT ON COLUMN user_admin.group_memberships.user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Participating PLAYER or GAME_MASTER user UUIDv7.';
COMMENT ON COLUMN user_admin.group_memberships.member_role IS
    'TIER_0_PUBLIC_STRUCTURAL: Seat role inside the Group (PLAYER or GAME_MASTER).';
COMMENT ON COLUMN user_admin.group_memberships.selected_character_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Logical UUIDv7 reference to character_registry.characters(id) played in this Group.';
COMMENT ON COLUMN user_admin.group_memberships.selection_locked_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when selected_character_id locked upon Group start.';
COMMENT ON COLUMN user_admin.group_memberships.joined_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when membership began.';
COMMENT ON COLUMN user_admin.group_memberships.removed_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when membership ended (NULL while active).';

-- 21. user_admin.group_invitations
CREATE TABLE IF NOT EXISTS user_admin.group_invitations (
    id                UUID        PRIMARY KEY DEFAULT uuidv7(),
    group_id          UUID        NOT NULL REFERENCES user_admin.groups (id),
    invited_by_user_id UUID       NOT NULL REFERENCES user_admin.users (id),
    invitee_user_id   UUID        REFERENCES user_admin.users (id),
    invite_token_hash BYTEA       NOT NULL UNIQUE CHECK (octet_length(invite_token_hash) = 48),
    status            TEXT        NOT NULL CHECK (status IN ('PENDING', 'ACCEPTED', 'DECLINED', 'EXPIRED', 'REVOKED')),
    expires_at        TIMESTAMPTZ NOT NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_group_invitations_group_status
    ON user_admin.group_invitations (group_id, status);

CREATE INDEX IF NOT EXISTS idx_group_invitations_invitee_status
    ON user_admin.group_invitations (invitee_user_id, status)
    WHERE invitee_user_id IS NOT NULL;

COMMENT ON TABLE user_admin.group_invitations IS
    'GM-issued campaign Group invitations backed by SHA-384 hashed >= 256-bit crypto/rand tokens (ADR-0010, ADR-0024).';
COMMENT ON COLUMN user_admin.group_invitations.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 invitation identifier.';
COMMENT ON COLUMN user_admin.group_invitations.group_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Target campaign Group UUIDv7.';
COMMENT ON COLUMN user_admin.group_invitations.invited_by_user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Inviting GAME_MASTER user UUIDv7.';
COMMENT ON COLUMN user_admin.group_invitations.invitee_user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Optional targeted invitee user UUIDv7.';
COMMENT ON COLUMN user_admin.group_invitations.invite_token_hash IS
    'TIER_0_PUBLIC_STRUCTURAL: 48-byte SHA-384 digest of >= 256-bit crypto/rand invitation token.';
COMMENT ON COLUMN user_admin.group_invitations.status IS
    'TIER_0_PUBLIC_STRUCTURAL: Invitation status (PENDING, ACCEPTED, DECLINED, EXPIRED, REVOKED).';
COMMENT ON COLUMN user_admin.group_invitations.expires_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC invitation expiration timestamp.';
COMMENT ON COLUMN user_admin.group_invitations.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC invitation creation timestamp.';

-- 22. user_admin.gdpr_export_artifacts
CREATE TABLE IF NOT EXISTS user_admin.gdpr_export_artifacts (
    id                     UUID        PRIMARY KEY DEFAULT uuidv7(),
    request_id             UUID        NOT NULL UNIQUE REFERENCES user_admin.gdpr_requests (id),
    user_id                UUID        NOT NULL REFERENCES user_admin.users (id),
    export_format          TEXT        NOT NULL DEFAULT 'JSON_V1' CHECK (export_format IN ('JSON_V1')),
    export_schema_version  TEXT        NOT NULL,
    included_contexts_json JSONB       NOT NULL DEFAULT '["user_admin"]'::jsonb,
    payload_enc            BYTEA,
    payload_sha384         TEXT,
    payload_size_bytes     BIGINT      CHECK (payload_size_bytes IS NULL OR payload_size_bytes >= 0),
    generated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at             TIMESTAMPTZ NOT NULL,
    downloaded_at          TIMESTAMPTZ,
    purged_at              TIMESTAMPTZ,
    CONSTRAINT chk_gdpr_export_artifacts_purge_state CHECK (
        (purged_at IS NULL AND payload_enc IS NOT NULL)
        OR (purged_at IS NOT NULL AND payload_enc IS NULL)
    )
);

CREATE INDEX IF NOT EXISTS idx_gdpr_export_artifacts_user_generated
    ON user_admin.gdpr_export_artifacts (user_id, generated_at DESC);

CREATE INDEX IF NOT EXISTS idx_gdpr_export_artifacts_unpurged_expires
    ON user_admin.gdpr_export_artifacts (expires_at)
    WHERE purged_at IS NULL;

COMMENT ON TABLE user_admin.gdpr_export_artifacts IS
    'Ephemeral per-user encrypted GDPR Art. 15/20 machine-readable JSON portability bundles purged after 72h or upon Art. 17 erasure (ADR-0024, ADR-0025).';
COMMENT ON COLUMN user_admin.gdpr_export_artifacts.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 export artifact identifier.';
COMMENT ON COLUMN user_admin.gdpr_export_artifacts.request_id IS
    'TIER_0_PUBLIC_STRUCTURAL: 1:1 foreign key referencing user_admin.gdpr_requests(id).';
COMMENT ON COLUMN user_admin.gdpr_export_artifacts.user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Data subject user UUIDv7.';
COMMENT ON COLUMN user_admin.gdpr_export_artifacts.export_format IS
    'TIER_0_PUBLIC_STRUCTURAL: Portable export serialization format (JSON_V1).';
COMMENT ON COLUMN user_admin.gdpr_export_artifacts.export_schema_version IS
    'TIER_0_PUBLIC_STRUCTURAL: Versioned export schema identifier (for example, princesspink.gdpr.export.v1).';
COMMENT ON COLUMN user_admin.gdpr_export_artifacts.included_contexts_json IS
    'TIER_0_PUBLIC_STRUCTURAL: JSONB list of bounded contexts included in this federated export.';
COMMENT ON COLUMN user_admin.gdpr_export_artifacts.payload_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext (per-user user_pii_dek) of UTF-8 JSON export bundle; nulled on 72h purge or Art. 17 erasure.';
COMMENT ON COLUMN user_admin.gdpr_export_artifacts.payload_sha384 IS
    'TIER_0_PUBLIC_STRUCTURAL: SHA-384 hex integrity digest of plaintext JSON bundle.';
COMMENT ON COLUMN user_admin.gdpr_export_artifacts.payload_size_bytes IS
    'TIER_0_PUBLIC_STRUCTURAL: Plaintext JSON bundle byte length.';
COMMENT ON COLUMN user_admin.gdpr_export_artifacts.generated_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC export generation timestamp.';
COMMENT ON COLUMN user_admin.gdpr_export_artifacts.expires_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC deadline after which gdpr-sweep purges payload_enc.';
COMMENT ON COLUMN user_admin.gdpr_export_artifacts.downloaded_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp of download by the data subject.';
COMMENT ON COLUMN user_admin.gdpr_export_artifacts.purged_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when payload_enc was wiped to NULL.';

-- 23. user_admin.gdpr_recipient_acknowledgments
CREATE TABLE IF NOT EXISTS user_admin.gdpr_recipient_acknowledgments (
    request_id        UUID        NOT NULL REFERENCES user_admin.gdpr_requests (id),
    recipient_service TEXT        NOT NULL CHECK (recipient_service IN ('character-registry', 'chat-service', 'gamification-service', 'website-service', 'stats-aggregator')),
    status            TEXT        NOT NULL CHECK (status IN ('PENDING', 'ACKNOWLEDGED', 'FAILED')),
    service_version   TEXT,
    acknowledged_at   TIMESTAMPTZ,
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (request_id, recipient_service)
);

CREATE INDEX IF NOT EXISTS idx_gdpr_recipient_acknowledgments_status_updated
    ON user_admin.gdpr_recipient_acknowledgments (status, updated_at DESC);

COMMENT ON TABLE user_admin.gdpr_recipient_acknowledgments IS
    'Tracks GDPR Art. 19 downstream microservice erasure and restriction acknowledgments cleanly across Eco Modus tiers (ADR-0025).';
COMMENT ON COLUMN user_admin.gdpr_recipient_acknowledgments.request_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Foreign key referencing user_admin.gdpr_requests(id).';
COMMENT ON COLUMN user_admin.gdpr_recipient_acknowledgments.recipient_service IS
    'TIER_0_PUBLIC_STRUCTURAL: Downstream PrincessPink microservice name.';
COMMENT ON COLUMN user_admin.gdpr_recipient_acknowledgments.status IS
    'TIER_0_PUBLIC_STRUCTURAL: Downstream fulfillment state (PENDING, ACKNOWLEDGED, FAILED).';
COMMENT ON COLUMN user_admin.gdpr_recipient_acknowledgments.service_version IS
    'TIER_0_PUBLIC_STRUCTURAL: SemVer of the downstream service that reported acknowledgment.';
COMMENT ON COLUMN user_admin.gdpr_recipient_acknowledgments.acknowledged_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when downstream acknowledgment was recorded.';
COMMENT ON COLUMN user_admin.gdpr_recipient_acknowledgments.updated_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC last status update timestamp.';

-- =============================================================================
-- HARDENING GRANTS — Least-Privilege Runtime Protection (ADR-0017, ADR-0024, ADR-0025)
-- =============================================================================

DO $$
BEGIN
    REVOKE ALL ON ALL TABLES IN SCHEMA user_admin FROM PUBLIC;

    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'user_admin_app') THEN
        REVOKE INSERT, UPDATE, DELETE ON user_admin.schema_migrations FROM user_admin_app;
        REVOKE UPDATE, DELETE ON user_admin.audit_logs, user_admin.user_consents FROM user_admin_app;
        REVOKE DELETE ON
            user_admin.system_state,
            user_admin.user_bans,
            user_admin.encryption_keys,
            user_admin.user_erasure_keys,
            user_admin.gdpr_requests
        FROM user_admin_app;
    END IF;
END
$$;
