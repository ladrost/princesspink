-- SPDX-License-Identifier: BSD-3-Clause
-- Test fixture mirror of services/chat-world-registry/internal/repository/migrations/000001_init_chat.sql
-- used solely by Testcontainers integration tests to provision Bounded Context 3 (`chat.*`).

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = 'chat') THEN
        CREATE SCHEMA chat;
    END IF;
END
$$;

CREATE TABLE IF NOT EXISTS chat.schema_migrations (
    version    BIGINT      PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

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
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_chat_world_servers_filter
    ON chat.world_servers (status, language, region, category);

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

CREATE TABLE IF NOT EXISTS chat.user_world_preferences (
    user_id         UUID        PRIMARY KEY,
    world_server_id UUID        NOT NULL REFERENCES chat.world_servers (id) ON DELETE RESTRICT,
    switched_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_chat_user_world_preferences_server
    ON chat.user_world_preferences (world_server_id);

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

CREATE TABLE IF NOT EXISTS chat.channel_read_markers (
    user_id              UUID        NOT NULL,
    channel_id           UUID        NOT NULL REFERENCES chat.channels (id) ON DELETE RESTRICT,
    last_read_message_id UUID        NOT NULL REFERENCES chat.messages (id) ON DELETE RESTRICT,
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, channel_id)
);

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

ALTER TABLE chat.channels ENABLE ROW LEVEL SECURITY;
ALTER TABLE chat.outbox_events ENABLE ROW LEVEL SECURITY;

DO $$
BEGIN
    REVOKE ALL ON ALL TABLES IN SCHEMA chat FROM PUBLIC;

    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'chat_world_registry_app') THEN
        GRANT USAGE ON SCHEMA chat TO chat_world_registry_app;
        REVOKE ALL ON ALL TABLES IN SCHEMA chat FROM chat_world_registry_app;
        GRANT SELECT ON chat.schema_migrations, chat.encryption_keys TO chat_world_registry_app;
        GRANT SELECT, INSERT, UPDATE ON chat.world_servers, chat.channels, chat.outbox_events TO chat_world_registry_app;
        REVOKE DELETE ON chat.encryption_keys FROM chat_world_registry_app;

        DROP POLICY IF EXISTS pol_chat_channels_world_registry_select ON chat.channels;
        CREATE POLICY pol_chat_channels_world_registry_select ON chat.channels FOR SELECT TO chat_world_registry_app USING (channel_type = 'GLOBAL');
        DROP POLICY IF EXISTS pol_chat_channels_world_registry_insert ON chat.channels;
        CREATE POLICY pol_chat_channels_world_registry_insert ON chat.channels FOR INSERT TO chat_world_registry_app WITH CHECK (channel_type = 'GLOBAL');
        DROP POLICY IF EXISTS pol_chat_channels_world_registry_update ON chat.channels;
        CREATE POLICY pol_chat_channels_world_registry_update ON chat.channels FOR UPDATE TO chat_world_registry_app USING (channel_type = 'GLOBAL') WITH CHECK (channel_type = 'GLOBAL');
        DROP POLICY IF EXISTS pol_chat_outbox_world_registry_all ON chat.outbox_events;
        CREATE POLICY pol_chat_outbox_world_registry_all ON chat.outbox_events FOR ALL TO chat_world_registry_app USING (producer_service = 'chat-world-registry') WITH CHECK (producer_service = 'chat-world-registry');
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
        CREATE POLICY pol_chat_channels_service_select ON chat.channels FOR SELECT TO chat_service_app USING (true);
        DROP POLICY IF EXISTS pol_chat_channels_service_insert ON chat.channels;
        CREATE POLICY pol_chat_channels_service_insert ON chat.channels FOR INSERT TO chat_service_app WITH CHECK (channel_type IN ('GROUP', 'DIRECT'));
        DROP POLICY IF EXISTS pol_chat_channels_service_update ON chat.channels;
        CREATE POLICY pol_chat_channels_service_update ON chat.channels FOR UPDATE TO chat_service_app USING (channel_type IN ('GROUP', 'DIRECT')) WITH CHECK (channel_type IN ('GROUP', 'DIRECT'));
        DROP POLICY IF EXISTS pol_chat_outbox_service_all ON chat.outbox_events;
        CREATE POLICY pol_chat_outbox_service_all ON chat.outbox_events FOR ALL TO chat_service_app USING (producer_service = 'chat-service') WITH CHECK (producer_service = 'chat-service');
    END IF;
END
$$;
