-- SPDX-License-Identifier: BSD-3-Clause
-- PrincessPink — Bounded Context 3 (`chat.*`) Authoritative PostgreSQL 19+ Schema
--
-- Governing Specifications:
--   - docs/domain/data-models.md §5.3 (10 tables, >=3NF, strictly acyclic L0 -> L3)
--   - ADR-0001 (PostgreSQL 19+, native uuidv7(), ON CONFLICT DO SELECT)
--   - ADR-0002 (World Chat Servers, partitioned World/Group/DM channels, global blocks)
--   - ADR-0017 (Least-privilege chat_migrator vs chat_world_registry_app vs chat_service_app)
--   - ADR-0024 (Four-layer quantum-safe encryption: Tier 0..2 column/outbox AEAD)

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = 'chat') THEN
        CREATE SCHEMA chat;
    END IF;
END
$$;

-- =============================================================================
-- LEVEL 0 — Infrastructure & Root Tables (Zero Foreign Keys)
-- =============================================================================

-- 1. chat.schema_migrations
CREATE TABLE IF NOT EXISTS chat.schema_migrations (
    version    BIGINT      PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

COMMENT ON TABLE chat.schema_migrations IS
    'Forward-only SQL migration ledger owned exclusively by chat_migrator (ADR-0017).';
COMMENT ON COLUMN chat.schema_migrations.version IS
    'TIER_0_PUBLIC_STRUCTURAL: Monotonic numeric migration version identifier.';
COMMENT ON COLUMN chat.schema_migrations.applied_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when the migration was committed.';

-- 2. chat.encryption_keys
CREATE TABLE IF NOT EXISTS chat.encryption_keys (
    key_version SMALLINT    PRIMARY KEY CHECK (key_version >= 1),
    dek_id      UUID        NOT NULL UNIQUE DEFAULT uuidv7(),
    wrap_alg    TEXT        NOT NULL CHECK (wrap_alg IN ('HPKE_MLKEM1024_P384_AES256GCM', 'AZURE_HSM_CMK')),
    wrapped_dek BYTEA       NOT NULL,
    aead_alg    TEXT        NOT NULL CHECK (aead_alg IN ('AES_256_GCM', 'XCHACHA20_POLY1305')),
    status      TEXT        NOT NULL CHECK (status IN ('ACTIVE', 'DECRYPT_ONLY', 'RETIRED')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    rotated_at  TIMESTAMPTZ
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_chat_encryption_keys_single_active
    ON chat.encryption_keys (status)
    WHERE status = 'ACTIVE';

COMMENT ON TABLE chat.encryption_keys IS
    'Per-schema quantum-safe DEK keyring wrapped by isolated CHAT_KEK_FILE (ADR-0024); REVOKE DELETE from app roles.';
COMMENT ON COLUMN chat.encryption_keys.key_version IS
    'TIER_0_PUBLIC_STRUCTURAL: 1-based monotonic DEK version embedded in ppenc1 headers.';
COMMENT ON COLUMN chat.encryption_keys.dek_id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 identifier of the wrapped DEK entry.';
COMMENT ON COLUMN chat.encryption_keys.wrap_alg IS
    'TIER_0_PUBLIC_STRUCTURAL: Post-quantum hybrid HPKE or Azure HSM CMK key-wrapping algorithm.';
COMMENT ON COLUMN chat.encryption_keys.wrapped_dek IS
    'TIER_2_COLUMN_ENCRYPTED: KEK-wrapped 256-bit schema DEK ciphertext (PPKW/HPKE ML-KEM-1024+P-384).';
COMMENT ON COLUMN chat.encryption_keys.aead_alg IS
    'TIER_0_PUBLIC_STRUCTURAL: Symmetric AEAD cipher paired with this DEK (AES_256_GCM or XCHACHA20_POLY1305).';
COMMENT ON COLUMN chat.encryption_keys.status IS
    'TIER_0_PUBLIC_STRUCTURAL: Key rotation lifecycle state (ACTIVE, DECRYPT_ONLY, RETIRED).';
COMMENT ON COLUMN chat.encryption_keys.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC creation timestamp.';
COMMENT ON COLUMN chat.encryption_keys.rotated_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when superseded from ACTIVE.';

-- 3. chat.world_servers
CREATE TABLE IF NOT EXISTS chat.world_servers (
    id               UUID        PRIMARY KEY DEFAULT uuidv7(),
    slug             TEXT        NOT NULL UNIQUE,
    display_name     TEXT        NOT NULL,
    region           TEXT        NOT NULL,
    language         TEXT        NOT NULL,
    category         TEXT        NOT NULL CHECK (category IN ('GENERAL', 'ROLEPLAY', 'SCIENCE', 'NEWCOMER')),
    status           TEXT        NOT NULL CHECK (status IN ('ONLINE', 'HIGH_LOAD', 'FULL', 'MAINTENANCE', 'DRAINING')),
    max_capacity     INT         NOT NULL CHECK (max_capacity > 0),
    active_occupancy INT         NOT NULL DEFAULT 0 CHECK (active_occupancy >= 0),
    population_band  TEXT        GENERATED ALWAYS AS (
        CASE
            WHEN active_occupancy >= max_capacity THEN 'FULL'
            WHEN active_occupancy::bigint * 100 >= max_capacity::bigint * 75 THEN 'HIGH'
            WHEN active_occupancy::bigint * 100 >= max_capacity::bigint * 40 THEN 'MEDIUM'
            ELSE 'LOW'
        END
    ) STORED,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_chat_world_servers_slug_format CHECK (
        slug ~ '^[a-z0-9]+(?:-[a-z0-9]+)*$' AND char_length(slug) BETWEEN 1 AND 80
    ),
    CONSTRAINT chk_chat_world_servers_display_name_nonempty CHECK (
        char_length(trim(display_name)) BETWEEN 1 AND 120
    ),
    CONSTRAINT chk_chat_world_servers_region_format CHECK (
        region ~ '^[a-z0-9]+(?:-[a-z0-9]+)*$' AND char_length(region) BETWEEN 1 AND 64
    ),
    CONSTRAINT chk_chat_world_servers_language_format CHECK (
        language ~ '^[a-z]{2,3}(?:-[a-z0-9]{2,8})*$' AND char_length(language) BETWEEN 2 AND 16
    )
);

CREATE INDEX IF NOT EXISTS idx_chat_world_servers_filter
    ON chat.world_servers (status, language, region, category);

COMMENT ON TABLE chat.world_servers IS
    'Logical World Chat Servers directory and occupancy state managed by chat-world-registry (ADR-0002, data-models.md §5.3).';
COMMENT ON COLUMN chat.world_servers.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 identifier of the World Chat Server.';
COMMENT ON COLUMN chat.world_servers.slug IS
    'TIER_0_PUBLIC_STRUCTURAL: Unique lowercase machine slug (for example, world-global-1).';
COMMENT ON COLUMN chat.world_servers.display_name IS
    'TIER_0_PUBLIC_STRUCTURAL: User-visible realm display name.';
COMMENT ON COLUMN chat.world_servers.region IS
    'TIER_0_PUBLIC_STRUCTURAL: Lowercase geographic or logical realm region code.';
COMMENT ON COLUMN chat.world_servers.language IS
    'TIER_0_PUBLIC_STRUCTURAL: Lowercase BCP-47 realm language tag.';
COMMENT ON COLUMN chat.world_servers.category IS
    'TIER_0_PUBLIC_STRUCTURAL: Community focus classification (GENERAL, ROLEPLAY, SCIENCE, NEWCOMER).';
COMMENT ON COLUMN chat.world_servers.status IS
    'TIER_0_PUBLIC_STRUCTURAL: Operational availability (ONLINE, HIGH_LOAD, FULL, MAINTENANCE, DRAINING).';
COMMENT ON COLUMN chat.world_servers.max_capacity IS
    'TIER_0_PUBLIC_STRUCTURAL: Positive concurrent session ceiling before FULL status.';
COMMENT ON COLUMN chat.world_servers.active_occupancy IS
    'TIER_0_PUBLIC_STRUCTURAL: Current connected session count aggregated from heartbeats.';
COMMENT ON COLUMN chat.world_servers.population_band IS
    'TIER_0_PUBLIC_STRUCTURAL: Generated low-cardinality occupancy bucket (LOW, MEDIUM, HIGH, FULL).';
COMMENT ON COLUMN chat.world_servers.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC server registration timestamp.';
COMMENT ON COLUMN chat.world_servers.updated_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp of the last occupancy or status transition.';

-- 4. chat.user_blocks
CREATE TABLE IF NOT EXISTS chat.user_blocks (
    blocker_user_id UUID        NOT NULL,
    blocked_user_id UUID        NOT NULL,
    scope           TEXT        NOT NULL CHECK (scope IN ('BLOCK', 'MUTE')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (blocker_user_id, blocked_user_id),
    CONSTRAINT chk_chat_user_blocks_distinct CHECK (blocker_user_id <> blocked_user_id)
);

CREATE INDEX IF NOT EXISTS idx_chat_user_blocks_blocked
    ON chat.user_blocks (blocked_user_id);

COMMENT ON TABLE chat.user_blocks IS
    'Global user-to-user block and mute rules enforced across all World Chat Servers and DM channels (ADR-0002).';
COMMENT ON COLUMN chat.user_blocks.blocker_user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Logical reference to initiating user_admin.users(id).';
COMMENT ON COLUMN chat.user_blocks.blocked_user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Logical reference to blocked/muted user_admin.users(id).';
COMMENT ON COLUMN chat.user_blocks.scope IS
    'TIER_0_PUBLIC_STRUCTURAL: Enforcement mode (BLOCK or MUTE).';
COMMENT ON COLUMN chat.user_blocks.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when the block or mute took effect.';

-- 5. chat.outbox_events
CREATE TABLE IF NOT EXISTS chat.outbox_events (
    id               UUID        PRIMARY KEY DEFAULT uuidv7(),
    producer_service TEXT        NOT NULL DEFAULT 'chat-world-registry' CHECK (producer_service IN ('chat-world-registry', 'chat-service')),
    subject          TEXT        NOT NULL CHECK (char_length(trim(subject)) > 0),
    payload_enc      BYTEA       NOT NULL,
    headers          JSONB       NOT NULL DEFAULT '{}'::jsonb,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at     TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_chat_outbox_events_unpublished
    ON chat.outbox_events (producer_service, created_at, id)
    WHERE published_at IS NULL;

COMMENT ON TABLE chat.outbox_events IS
    'Transactional encrypted NATS JetStream outbox shared cleanly via producer_service RLS between chat-world-registry and chat-service (ADR-0002, ADR-0024).';
COMMENT ON COLUMN chat.outbox_events.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 event identifier and Nats-Msg-Id deduplication key.';
COMMENT ON COLUMN chat.outbox_events.producer_service IS
    'TIER_0_PUBLIC_STRUCTURAL: Originating chat microservice partitioning RLS claim ownership.';
COMMENT ON COLUMN chat.outbox_events.subject IS
    'TIER_0_PUBLIC_STRUCTURAL: Target NATS JetStream subject (for example, chat.world_server.status_changed).';
COMMENT ON COLUMN chat.outbox_events.payload_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext of serialized commonv1.EventEnvelope bytes.';
COMMENT ON COLUMN chat.outbox_events.headers IS
    'TIER_0_PUBLIC_STRUCTURAL: Non-PII W3C trace context and correlation metadata headers.';
COMMENT ON COLUMN chat.outbox_events.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC outbox enqueue timestamp.';
COMMENT ON COLUMN chat.outbox_events.published_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when relayed to NATS JetStream (NULL while pending).';

-- =============================================================================
-- LEVEL 1 — Tables Referencing Level 0 Tables
-- =============================================================================

-- 6. chat.user_world_preferences
CREATE TABLE IF NOT EXISTS chat.user_world_preferences (
    user_id         UUID        PRIMARY KEY,
    world_server_id UUID        NOT NULL REFERENCES chat.world_servers (id) ON DELETE RESTRICT,
    switched_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_chat_user_world_preferences_server
    ON chat.user_world_preferences (world_server_id);

COMMENT ON TABLE chat.user_world_preferences IS
    'Persists each Player and Game Master selected World Chat Server across logins and Eco Modus wakes (ADR-0002).';
COMMENT ON COLUMN chat.user_world_preferences.user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Logical reference to user_admin.users(id).';
COMMENT ON COLUMN chat.user_world_preferences.world_server_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Foreign key referencing active chat.world_servers(id).';
COMMENT ON COLUMN chat.user_world_preferences.switched_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp of the most recent World Server switch (anti-hopping cooldown).';
COMMENT ON COLUMN chat.user_world_preferences.updated_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when preference row was last modified.';

-- 7. chat.channels
CREATE TABLE IF NOT EXISTS chat.channels (
    id              UUID        PRIMARY KEY DEFAULT uuidv7(),
    channel_type    TEXT        NOT NULL CHECK (channel_type IN ('GLOBAL', 'GROUP', 'DIRECT')),
    world_server_id UUID        REFERENCES chat.world_servers (id) ON DELETE RESTRICT,
    group_id        UUID,
    dm_user_low_id  UUID,
    dm_user_high_id UUID,
    custom_name_enc BYTEA,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_chat_channels_subtype_exclusivity CHECK (
        (
            channel_type = 'GLOBAL'
            AND world_server_id IS NOT NULL
            AND group_id IS NULL
            AND dm_user_low_id IS NULL
            AND dm_user_high_id IS NULL
            AND custom_name_enc IS NULL
        )
        OR (
            channel_type = 'GROUP'
            AND group_id IS NOT NULL
            AND world_server_id IS NULL
            AND dm_user_low_id IS NULL
            AND dm_user_high_id IS NULL
        )
        OR (
            channel_type = 'DIRECT'
            AND dm_user_low_id IS NOT NULL
            AND dm_user_high_id IS NOT NULL
            AND dm_user_low_id < dm_user_high_id
            AND world_server_id IS NULL
            AND group_id IS NULL
            AND custom_name_enc IS NULL
        )
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_chat_channels_global_world
    ON chat.channels (world_server_id)
    WHERE channel_type = 'GLOBAL';

CREATE UNIQUE INDEX IF NOT EXISTS idx_chat_channels_group
    ON chat.channels (group_id)
    WHERE channel_type = 'GROUP';

CREATE UNIQUE INDEX IF NOT EXISTS idx_chat_channels_direct_pair
    ON chat.channels (dm_user_low_id, dm_user_high_id)
    WHERE channel_type = 'DIRECT';

CREATE INDEX IF NOT EXISTS idx_chat_channels_direct_high
    ON chat.channels (dm_user_high_id)
    WHERE channel_type = 'DIRECT';

COMMENT ON TABLE chat.channels IS
    'Normalized 3-way exclusive channel registry (GLOBAL, GROUP, DIRECT) enforcing subtype isolation via CHECK and partial unique indexes (data-models.md §5.3).';
COMMENT ON COLUMN chat.channels.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 channel identifier.';
COMMENT ON COLUMN chat.channels.channel_type IS
    'TIER_0_PUBLIC_STRUCTURAL: Exclusive channel subtype (GLOBAL, GROUP, DIRECT).';
COMMENT ON COLUMN chat.channels.world_server_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Populated strictly for GLOBAL channels referencing chat.world_servers(id).';
COMMENT ON COLUMN chat.channels.group_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Populated strictly for GROUP channels referencing logical user_admin.groups(id).';
COMMENT ON COLUMN chat.channels.dm_user_low_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Lexicographically smaller user UUIDv7 populated strictly for DIRECT channels.';
COMMENT ON COLUMN chat.channels.dm_user_high_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Lexicographically larger user UUIDv7 populated strictly for DIRECT channels.';
COMMENT ON COLUMN chat.channels.custom_name_enc IS
    'TIER_2_COLUMN_ENCRYPTED: Optional ppenc1 AEAD custom Group channel label (strictly NULL for GLOBAL and DIRECT).';
COMMENT ON COLUMN chat.channels.created_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC channel creation timestamp.';

-- =============================================================================
-- LEVEL 2 — Tables Referencing Level 1 Tables
-- =============================================================================

-- 8. chat.messages
CREATE TABLE IF NOT EXISTS chat.messages (
    id                UUID        PRIMARY KEY DEFAULT uuidv7(),
    channel_id        UUID        NOT NULL REFERENCES chat.channels (id) ON DELETE RESTRICT,
    sender_user_id    UUID        NOT NULL,
    client_msg_id     UUID,
    message_kind      TEXT        NOT NULL DEFAULT 'USER_TEXT' CHECK (message_kind IN ('USER_TEXT', 'TABLETOP_EVENT_CARD', 'SYSTEM_NOTICE')),
    body_enc          BYTEA       NOT NULL,
    tabletop_card_enc BYTEA,
    body_char_len     SMALLINT    NOT NULL CHECK (body_char_len BETWEEN 1 AND 2000),
    is_redacted       BOOLEAN     NOT NULL DEFAULT false,
    sent_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_chat_messages_channel_cursor
    ON chat.messages (channel_id, id DESC);

CREATE INDEX IF NOT EXISTS idx_chat_messages_sender_sent
    ON chat.messages (sender_user_id, sent_at DESC);

CREATE UNIQUE INDEX IF NOT EXISTS idx_chat_messages_client_dedup
    ON chat.messages (channel_id, sender_user_id, client_msg_id)
    WHERE client_msg_id IS NOT NULL;

COMMENT ON TABLE chat.messages IS
    'Encrypted real-time chat messages with per-channel HKDF-SHA-384 AEAD body_enc and uuidv7() keyset cursor pagination (ADR-0002, ADR-0024).';
COMMENT ON COLUMN chat.messages.id IS
    'TIER_0_PUBLIC_STRUCTURAL: Time-ordered RFC 9562 UUIDv7 message primary key.';
COMMENT ON COLUMN chat.messages.channel_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Owning chat.channels(id) foreign key.';
COMMENT ON COLUMN chat.messages.sender_user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Logical reference to authoring user_admin.users(id).';
COMMENT ON COLUMN chat.messages.client_msg_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Optional client-supplied UUIDv7 deduplicating retries per channel and sender.';
COMMENT ON COLUMN chat.messages.message_kind IS
    'TIER_0_PUBLIC_STRUCTURAL: Message classification (USER_TEXT, TABLETOP_EVENT_CARD, SYSTEM_NOTICE).';
COMMENT ON COLUMN chat.messages.body_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext sealed under per-channel HKDF-SHA-384 subkey and (channel_id, id, sender_user_id) AAD.';
COMMENT ON COLUMN chat.messages.tabletop_card_enc IS
    'TIER_2_COLUMN_ENCRYPTED: Optional ppenc1 AEAD ciphertext of structured non-explicit TabletopEventCard metadata.';
COMMENT ON COLUMN chat.messages.body_char_len IS
    'TIER_0_PUBLIC_STRUCTURAL: Validated plaintext character count (1..2000).';
COMMENT ON COLUMN chat.messages.is_redacted IS
    'TIER_0_PUBLIC_STRUCTURAL: True when moderated or scrubbed under GDPR Art. 17 erasure.';
COMMENT ON COLUMN chat.messages.sent_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC persistence timestamp.';

-- =============================================================================
-- LEVEL 3 — Tables Referencing Level 1 & Level 2 Tables
-- =============================================================================

-- 9. chat.channel_read_markers
CREATE TABLE IF NOT EXISTS chat.channel_read_markers (
    user_id              UUID        NOT NULL,
    channel_id           UUID        NOT NULL REFERENCES chat.channels (id) ON DELETE RESTRICT,
    last_read_message_id UUID        NOT NULL REFERENCES chat.messages (id) ON DELETE RESTRICT,
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, channel_id)
);

COMMENT ON TABLE chat.channel_read_markers IS
    'Per-user read cursors across World, Group, and Direct Message channels (data-models.md §5.3).';
COMMENT ON COLUMN chat.channel_read_markers.user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Logical reference to user_admin.users(id).';
COMMENT ON COLUMN chat.channel_read_markers.channel_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Foreign key referencing chat.channels(id).';
COMMENT ON COLUMN chat.channel_read_markers.last_read_message_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Foreign key referencing the latest read chat.messages(id).';
COMMENT ON COLUMN chat.channel_read_markers.updated_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when the cursor was advanced.';

-- 10. chat.moderation_logs (append-only immutable ledger)
CREATE TABLE IF NOT EXISTS chat.moderation_logs (
    id              UUID        PRIMARY KEY DEFAULT uuidv7(),
    channel_id      UUID        NOT NULL REFERENCES chat.channels (id) ON DELETE RESTRICT,
    message_id      UUID        REFERENCES chat.messages (id) ON DELETE RESTRICT,
    actor_user_id   UUID        NOT NULL,
    target_user_id  UUID,
    action          TEXT        NOT NULL CHECK (action IN ('REDACT_MESSAGE', 'MUTE_IN_GROUP', 'REPORT_CONTENT', 'FILTER_REJECTED')),
    reason_enc      BYTEA       NOT NULL,
    service_version TEXT        NOT NULL CHECK (char_length(trim(service_version)) > 0),
    occurred_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_chat_moderation_logs_channel
    ON chat.moderation_logs (channel_id, occurred_at DESC);

CREATE INDEX IF NOT EXISTS idx_chat_moderation_logs_target
    ON chat.moderation_logs (target_user_id, occurred_at DESC)
    WHERE target_user_id IS NOT NULL;

CREATE OR REPLACE FUNCTION chat.fn_moderation_logs_immutable()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = chat, pg_catalog
AS $$
BEGIN
    RAISE EXCEPTION 'chat.moderation_logs row % is append-only and immutable (data-models.md §5.3)', OLD.id
        USING ERRCODE = 'check_violation';
END
$$;

DROP TRIGGER IF EXISTS trg_chat_moderation_logs_immutable ON chat.moderation_logs;
CREATE TRIGGER trg_chat_moderation_logs_immutable
    BEFORE UPDATE OR DELETE ON chat.moderation_logs
    FOR EACH ROW
    EXECUTE FUNCTION chat.fn_moderation_logs_immutable();

COMMENT ON TABLE chat.moderation_logs IS
    'Append-only immutable chat moderation and safety filter ledger (REVOKE UPDATE, DELETE + trigger; data-models.md §5.3).';
COMMENT ON COLUMN chat.moderation_logs.id IS
    'TIER_0_PUBLIC_STRUCTURAL: RFC 9562 UUIDv7 moderation log primary key.';
COMMENT ON COLUMN chat.moderation_logs.channel_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Foreign key referencing chat.channels(id).';
COMMENT ON COLUMN chat.moderation_logs.message_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Optional foreign key referencing moderated chat.messages(id).';
COMMENT ON COLUMN chat.moderation_logs.actor_user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Logical reference to moderating/reporting user_admin.users(id).';
COMMENT ON COLUMN chat.moderation_logs.target_user_id IS
    'TIER_0_PUBLIC_STRUCTURAL: Optional logical reference to targeted user_admin.users(id).';
COMMENT ON COLUMN chat.moderation_logs.action IS
    'TIER_0_PUBLIC_STRUCTURAL: Moderation action classification.';
COMMENT ON COLUMN chat.moderation_logs.reason_enc IS
    'TIER_2_COLUMN_ENCRYPTED: ppenc1 AEAD ciphertext of non-explicit moderation rationale.';
COMMENT ON COLUMN chat.moderation_logs.service_version IS
    'TIER_0_PUBLIC_STRUCTURAL: chat-service SemVer that recorded the moderation action.';
COMMENT ON COLUMN chat.moderation_logs.occurred_at IS
    'TIER_0_PUBLIC_STRUCTURAL: UTC timestamp when moderation occurred.';

-- =============================================================================
-- HARDENING GRANTS & ROW-LEVEL SECURITY — Non-Overlapping Least Privilege
-- =============================================================================

ALTER TABLE chat.channels ENABLE ROW LEVEL SECURITY;
ALTER TABLE chat.outbox_events ENABLE ROW LEVEL SECURITY;

DO $$
BEGIN
    REVOKE ALL ON ALL TABLES IN SCHEMA chat FROM PUBLIC;

    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'chat_world_registry_app') THEN
        GRANT USAGE ON SCHEMA chat TO chat_world_registry_app;
        REVOKE ALL ON ALL TABLES IN SCHEMA chat FROM chat_world_registry_app;

        -- Strictly read-only access to migration & DEK metadata; write access scoped
        -- strictly to world_servers, GLOBAL channels, and chat-world-registry outbox.
        -- Zero grants on messages, user_world_preferences, channel_read_markers,
        -- user_blocks, or moderation_logs.
        GRANT SELECT ON chat.schema_migrations, chat.encryption_keys TO chat_world_registry_app;
        GRANT SELECT, INSERT, UPDATE ON chat.world_servers, chat.channels, chat.outbox_events TO chat_world_registry_app;
        REVOKE DELETE ON chat.encryption_keys FROM chat_world_registry_app;

        DROP POLICY IF EXISTS pol_chat_channels_world_registry_select ON chat.channels;
        CREATE POLICY pol_chat_channels_world_registry_select
            ON chat.channels
            FOR SELECT
            TO chat_world_registry_app
            USING (channel_type = 'GLOBAL');

        DROP POLICY IF EXISTS pol_chat_channels_world_registry_insert ON chat.channels;
        CREATE POLICY pol_chat_channels_world_registry_insert
            ON chat.channels
            FOR INSERT
            TO chat_world_registry_app
            WITH CHECK (channel_type = 'GLOBAL');

        DROP POLICY IF EXISTS pol_chat_channels_world_registry_update ON chat.channels;
        CREATE POLICY pol_chat_channels_world_registry_update
            ON chat.channels
            FOR UPDATE
            TO chat_world_registry_app
            USING (channel_type = 'GLOBAL')
            WITH CHECK (channel_type = 'GLOBAL');

        DROP POLICY IF EXISTS pol_chat_outbox_world_registry_all ON chat.outbox_events;
        CREATE POLICY pol_chat_outbox_world_registry_all
            ON chat.outbox_events
            FOR ALL
            TO chat_world_registry_app
            USING (producer_service = 'chat-world-registry')
            WITH CHECK (producer_service = 'chat-world-registry');
    END IF;

    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'chat_service_app') THEN
        GRANT USAGE ON SCHEMA chat TO chat_service_app;
        REVOKE ALL ON ALL TABLES IN SCHEMA chat FROM chat_service_app;

        GRANT SELECT ON chat.schema_migrations, chat.encryption_keys, chat.world_servers TO chat_service_app;
        GRANT SELECT, INSERT, UPDATE, DELETE ON chat.user_world_preferences, chat.channel_read_markers, chat.user_blocks TO chat_service_app;
        GRANT SELECT, INSERT, UPDATE ON chat.channels, chat.messages, chat.outbox_events TO chat_service_app;
        GRANT SELECT, INSERT ON chat.moderation_logs TO chat_service_app;
        REVOKE UPDATE, DELETE ON chat.moderation_logs FROM chat_service_app;
        REVOKE DELETE ON chat.encryption_keys FROM chat_service_app;

        DROP POLICY IF EXISTS pol_chat_channels_service_select ON chat.channels;
        CREATE POLICY pol_chat_channels_service_select
            ON chat.channels
            FOR SELECT
            TO chat_service_app
            USING (true);

        DROP POLICY IF EXISTS pol_chat_channels_service_insert ON chat.channels;
        CREATE POLICY pol_chat_channels_service_insert
            ON chat.channels
            FOR INSERT
            TO chat_service_app
            WITH CHECK (channel_type IN ('GROUP', 'DIRECT'));

        DROP POLICY IF EXISTS pol_chat_channels_service_update ON chat.channels;
        CREATE POLICY pol_chat_channels_service_update
            ON chat.channels
            FOR UPDATE
            TO chat_service_app
            USING (channel_type IN ('GROUP', 'DIRECT'))
            WITH CHECK (channel_type IN ('GROUP', 'DIRECT'));

        DROP POLICY IF EXISTS pol_chat_outbox_service_all ON chat.outbox_events;
        CREATE POLICY pol_chat_outbox_service_all
            ON chat.outbox_events
            FOR ALL
            TO chat_service_app
            USING (producer_service = 'chat-service')
            WITH CHECK (producer_service = 'chat-service');
    END IF;
END
$$;
