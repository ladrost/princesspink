-- SPDX-License-Identifier: BSD-3-Clause
-- PrincessPink — Idempotent Local PostgreSQL 19+ Initialization SQL (chat.*)
--
-- Mounted under /docker-entrypoint-initdb.d/03-init-chat.sql and also
-- reconciled idempotently by postgres-init on existing local PGDATA volumes.
--
-- Responsibilities (ADR-0001, ADR-0002, ADR-0014, ADR-0017, ADR-0024):
--   1. Verify PostgreSQL 19+ baseline requirements (server_version_num >= 190000,
--      data_checksums = on, io_method = worker, and native uuidv7()).
--   2. Idempotently provision separate least-privilege roles:
--        - chat_migrator           (DDL jobs only: owns schema chat)
--        - chat_world_registry_app (DML runtime role for chat-world-registry;
--                                   USAGE only on chat, non-overlapping table
--                                   grants assigned by chat.* migrations)
--        - chat_service_app        (DML runtime role for chat-service;
--                                   USAGE only on chat, non-overlapping table
--                                   grants assigned by chat.* migrations)
--      reading local synthetic SCRAM-SHA-256 passwords from /run/pp-secrets/
--      (staged from gitignored .local/secrets/, mode 0600).
--   3. Create the isolated chat schema, strip PUBLIC privileges, revoke all
--      cross-schema access on sibling schemas, pin role search_path strictly
--      to chat, and prevent cross-role blanket table DML defaults.

BEGIN;

-- Prevent role password statements from ever being recorded if query logging is enabled.
SET LOCAL log_statement = 'none';
SET LOCAL password_encryption = 'scram-sha-256';

DO $$
DECLARE
    v_version_num           int;
    v_checksums             text;
    v_io_method             text;
    v_io_min                int;
    v_io_max                int;
    v_migrator_pass         text;
    v_world_registry_pass   text;
    v_chat_service_pass     text;
    v_db_name               text := current_database();
    v_sibling_schema        text;
BEGIN
    -- -------------------------------------------------------------------------
    -- 1. PostgreSQL 19+ Baseline Pre-Flight Verification (ADR-0001)
    -- -------------------------------------------------------------------------
    v_version_num := current_setting('server_version_num')::int;
    IF v_version_num < 190000 THEN
        RAISE EXCEPTION 'PrincessPink requires PostgreSQL 19+ (server_version_num >= 190000), got %', v_version_num;
    END IF;

    v_checksums := current_setting('data_checksums');
    IF v_checksums <> 'on' THEN
        RAISE EXCEPTION 'PrincessPink requires data_checksums = on, got %', v_checksums;
    END IF;

    v_io_method := current_setting('io_method');
    IF v_io_method <> 'worker' THEN
        RAISE EXCEPTION 'PrincessPink requires io_method = worker (never io_uring), got %', v_io_method;
    END IF;

    v_io_min := current_setting('io_min_workers')::int;
    v_io_max := current_setting('io_max_workers')::int;
    IF v_io_min < 1 OR v_io_max < v_io_min THEN
        RAISE EXCEPTION 'Invalid PostgreSQL 19 AIO worker configuration: io_min_workers=%, io_max_workers=%', v_io_min, v_io_max;
    END IF;

    IF uuidv7() IS NULL THEN
        RAISE EXCEPTION 'Native PostgreSQL uuidv7() verification failed';
    END IF;

    -- -------------------------------------------------------------------------
    -- 2. Read Local Synthetic Role Passwords from Staged 0600 Secrets
    -- -------------------------------------------------------------------------
    v_migrator_pass := trim(both E' \t\r\n' FROM pg_read_file('/run/pp-secrets/chat-migrator-password'));
    v_world_registry_pass := trim(both E' \t\r\n' FROM pg_read_file('/run/pp-secrets/chat-world-registry-app-password'));
    v_chat_service_pass := trim(both E' \t\r\n' FROM pg_read_file('/run/pp-secrets/chat-service-app-password'));

    IF length(v_migrator_pass) < 16 THEN
        RAISE EXCEPTION 'chat_migrator secret password must be at least 16 characters';
    END IF;
    IF length(v_world_registry_pass) < 16 THEN
        RAISE EXCEPTION 'chat_world_registry_app secret password must be at least 16 characters';
    END IF;
    IF length(v_chat_service_pass) < 16 THEN
        RAISE EXCEPTION 'chat_service_app secret password must be at least 16 characters';
    END IF;

    -- -------------------------------------------------------------------------
    -- 3. Idempotent Least-Privilege Role Provisioning (ADR-0002, ADR-0017)
    -- -------------------------------------------------------------------------
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'chat_migrator') THEN
        EXECUTE format(
            'CREATE ROLE %I WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L',
            'chat_migrator',
            v_migrator_pass
        );
    ELSE
        EXECUTE format(
            'ALTER ROLE %I WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L',
            'chat_migrator',
            v_migrator_pass
        );
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'chat_world_registry_app') THEN
        EXECUTE format(
            'CREATE ROLE %I WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L',
            'chat_world_registry_app',
            v_world_registry_pass
        );
    ELSE
        EXECUTE format(
            'ALTER ROLE %I WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L',
            'chat_world_registry_app',
            v_world_registry_pass
        );
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'chat_service_app') THEN
        EXECUTE format(
            'CREATE ROLE %I WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L',
            'chat_service_app',
            v_chat_service_pass
        );
    ELSE
        EXECUTE format(
            'ALTER ROLE %I WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L',
            'chat_service_app',
            v_chat_service_pass
        );
    END IF;

    -- -------------------------------------------------------------------------
    -- 4. Database, public Schema, Cross-Schema & Isolated chat Schema
    -- -------------------------------------------------------------------------
    EXECUTE format('REVOKE ALL ON DATABASE %I FROM PUBLIC', v_db_name);
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO chat_migrator, chat_world_registry_app, chat_service_app', v_db_name);

    REVOKE ALL ON SCHEMA public FROM PUBLIC, chat_migrator, chat_world_registry_app, chat_service_app;

    FOREACH v_sibling_schema IN ARRAY ARRAY['user_admin', 'website', 'character_registry'] LOOP
        IF EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = v_sibling_schema) THEN
            EXECUTE format('REVOKE ALL ON SCHEMA %I FROM chat_migrator, chat_world_registry_app, chat_service_app', v_sibling_schema);
        END IF;
    END LOOP;

    CREATE SCHEMA IF NOT EXISTS chat AUTHORIZATION chat_migrator;
    ALTER SCHEMA chat OWNER TO chat_migrator;

    REVOKE ALL ON SCHEMA chat FROM PUBLIC;
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'user_admin_migrator') THEN
        REVOKE ALL ON SCHEMA chat FROM user_admin_migrator;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'user_admin_app') THEN
        REVOKE ALL ON SCHEMA chat FROM user_admin_app;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'website_migrator') THEN
        REVOKE ALL ON SCHEMA chat FROM website_migrator;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'website_app') THEN
        REVOKE ALL ON SCHEMA chat FROM website_app;
    END IF;
    REVOKE CREATE ON SCHEMA chat FROM chat_world_registry_app, chat_service_app;
    GRANT USAGE, CREATE ON SCHEMA chat TO chat_migrator;
    GRANT USAGE ON SCHEMA chat TO chat_world_registry_app, chat_service_app;

    EXECUTE format('ALTER ROLE chat_migrator IN DATABASE %I SET search_path = chat', v_db_name);
    EXECUTE format('ALTER ROLE chat_world_registry_app IN DATABASE %I SET search_path = chat', v_db_name);
    EXECUTE format('ALTER ROLE chat_service_app IN DATABASE %I SET search_path = chat', v_db_name);

    -- -------------------------------------------------------------------------
    -- 5. Default Privileges for Future Migrations by chat_migrator
    -- -------------------------------------------------------------------------
    -- Deliberately omit blanket default table INSERT/UPDATE/DELETE grants so
    -- chat-world-registry migrations assign strictly non-overlapping table
    -- grants between chat_world_registry_app (world_servers, GLOBAL channels,
    -- encryption_keys, outbox_events) and chat_service_app (messages,
    -- user_world_preferences, GROUP/DIRECT channels, read_markers, blocks,
    -- moderation_logs, encryption_keys, outbox_events) per data-models.md §2.3.
    ALTER DEFAULT PRIVILEGES FOR ROLE chat_migrator IN SCHEMA chat
        REVOKE ALL ON TABLES FROM PUBLIC;
    ALTER DEFAULT PRIVILEGES FOR ROLE chat_migrator IN SCHEMA chat
        REVOKE ALL ON SEQUENCES FROM PUBLIC;
    ALTER DEFAULT PRIVILEGES FOR ROLE chat_migrator IN SCHEMA chat
        REVOKE ALL ON FUNCTIONS FROM PUBLIC;

    ALTER DEFAULT PRIVILEGES FOR ROLE chat_migrator IN SCHEMA chat
        GRANT USAGE, SELECT ON SEQUENCES TO chat_world_registry_app, chat_service_app;
    ALTER DEFAULT PRIVILEGES FOR ROLE chat_migrator IN SCHEMA chat
        GRANT EXECUTE ON FUNCTIONS TO chat_world_registry_app, chat_service_app;
END
$$;

COMMENT ON SCHEMA chat IS
    'Bounded Context 3 (chat-world-registry, chat-service): World Chat Servers, Channels, Encrypted Messages, Global User Blocks & Moderation Logs (ADR-0002, ADR-0017, ADR-0024).';
COMMENT ON ROLE chat_migrator IS
    'Least-privilege DDL migrator role for chat schema migration Jobs; owns schema chat only (ADR-0017).';
COMMENT ON ROLE chat_world_registry_app IS
    'Least-privilege DML runtime role for chat-world-registry pods; non-overlapping table grants on chat.world_servers and GLOBAL channels only (ADR-0002, ADR-0017).';
COMMENT ON ROLE chat_service_app IS
    'Least-privilege DML runtime role for chat-service pods; non-overlapping table grants on chat messaging, preference, block, and moderation tables only (ADR-0002, ADR-0017).';

COMMIT;
