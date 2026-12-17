-- SPDX-License-Identifier: BSD-3-Clause
-- PrincessPink — Idempotent Local PostgreSQL 19+ Initialization SQL (website.*)
--
-- Mounted under /docker-entrypoint-initdb.d/02-init-website.sql and also
-- reconciled idempotently by postgres-init on existing local PGDATA volumes.
--
-- Responsibilities (ADR-0001, ADR-0013, ADR-0014, ADR-0017, ADR-0024):
--   1. Verify PostgreSQL 19+ baseline requirements (server_version_num >= 190000,
--      data_checksums = on, io_method = worker, and native uuidv7()).
--   2. Idempotently provision separate least-privilege roles:
--        - website_migrator (DDL jobs only: owns schema website)
--        - website_app      (DML runtime pods only: USAGE on website,
--                            ZERO DDL privileges, ZERO access to public or
--                            any non-website schema)
--      reading local synthetic SCRAM-SHA-256 passwords from /run/pp-secrets/
--      (staged from gitignored .local/secrets/, mode 0600).
--   3. Create the isolated website schema, strip PUBLIC privileges, revoke all
--      cross-schema access on sibling schemas, pin role search_path strictly
--      to website, and configure default DML privileges for future tables
--      created by website_migrator.

BEGIN;

-- Prevent role password statements from ever being recorded if query logging is enabled.
SET LOCAL log_statement = 'none';
SET LOCAL password_encryption = 'scram-sha-256';

DO $$
DECLARE
    v_version_num    int;
    v_checksums      text;
    v_io_method      text;
    v_io_min         int;
    v_io_max         int;
    v_migrator_pass  text;
    v_app_pass       text;
    v_db_name        text := current_database();
    v_sibling_schema text;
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
    v_migrator_pass := trim(both E' \t\r\n' FROM pg_read_file('/run/pp-secrets/website-migrator-password'));
    v_app_pass := trim(both E' \t\r\n' FROM pg_read_file('/run/pp-secrets/website-app-password'));

    IF length(v_migrator_pass) < 16 THEN
        RAISE EXCEPTION 'website_migrator secret password must be at least 16 characters';
    END IF;
    IF length(v_app_pass) < 16 THEN
        RAISE EXCEPTION 'website_app secret password must be at least 16 characters';
    END IF;

    -- -------------------------------------------------------------------------
    -- 3. Idempotent Least-Privilege Role Provisioning (ADR-0017)
    -- -------------------------------------------------------------------------
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'website_migrator') THEN
        EXECUTE format(
            'CREATE ROLE %I WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L',
            'website_migrator',
            v_migrator_pass
        );
    ELSE
        EXECUTE format(
            'ALTER ROLE %I WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L',
            'website_migrator',
            v_migrator_pass
        );
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'website_app') THEN
        EXECUTE format(
            'CREATE ROLE %I WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L',
            'website_app',
            v_app_pass
        );
    ELSE
        EXECUTE format(
            'ALTER ROLE %I WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L',
            'website_app',
            v_app_pass
        );
    END IF;

    -- -------------------------------------------------------------------------
    -- 4. Database, public Schema, Cross-Schema & Isolated website Schema
    -- -------------------------------------------------------------------------
    EXECUTE format('REVOKE ALL ON DATABASE %I FROM PUBLIC', v_db_name);
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO website_migrator, website_app', v_db_name);

    REVOKE ALL ON SCHEMA public FROM PUBLIC, website_migrator, website_app;

    FOREACH v_sibling_schema IN ARRAY ARRAY['user_admin', 'chat', 'character_registry'] LOOP
        IF EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = v_sibling_schema) THEN
            EXECUTE format('REVOKE ALL ON SCHEMA %I FROM website_migrator, website_app', v_sibling_schema);
        END IF;
    END LOOP;

    CREATE SCHEMA IF NOT EXISTS website AUTHORIZATION website_migrator;
    ALTER SCHEMA website OWNER TO website_migrator;

    REVOKE ALL ON SCHEMA website FROM PUBLIC;
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'user_admin_migrator') THEN
        REVOKE ALL ON SCHEMA website FROM user_admin_migrator;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'user_admin_app') THEN
        REVOKE ALL ON SCHEMA website FROM user_admin_app;
    END IF;
    REVOKE CREATE ON SCHEMA website FROM website_app;
    GRANT USAGE, CREATE ON SCHEMA website TO website_migrator;
    GRANT USAGE ON SCHEMA website TO website_app;

    EXECUTE format('ALTER ROLE website_migrator IN DATABASE %I SET search_path = website', v_db_name);
    EXECUTE format('ALTER ROLE website_app IN DATABASE %I SET search_path = website', v_db_name);

    -- -------------------------------------------------------------------------
    -- 5. Default Privileges for Future Migrations by website_migrator
    -- -------------------------------------------------------------------------
    ALTER DEFAULT PRIVILEGES FOR ROLE website_migrator IN SCHEMA website
        REVOKE ALL ON TABLES FROM PUBLIC;
    ALTER DEFAULT PRIVILEGES FOR ROLE website_migrator IN SCHEMA website
        REVOKE ALL ON SEQUENCES FROM PUBLIC;
    ALTER DEFAULT PRIVILEGES FOR ROLE website_migrator IN SCHEMA website
        REVOKE ALL ON FUNCTIONS FROM PUBLIC;

    ALTER DEFAULT PRIVILEGES FOR ROLE website_migrator IN SCHEMA website
        GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO website_app;
    ALTER DEFAULT PRIVILEGES FOR ROLE website_migrator IN SCHEMA website
        GRANT USAGE, SELECT ON SEQUENCES TO website_app;
    ALTER DEFAULT PRIVILEGES FOR ROLE website_migrator IN SCHEMA website
        GRANT EXECUTE ON FUNCTIONS TO website_app;
END
$$;

COMMENT ON SCHEMA website IS
    'Bounded Context 2 (website-service): Static Website Pages, Immutable Published Revisions, Authenticated Portal Result Snapshots & Outbox (ADR-0013, ADR-0017, ADR-0024).';
COMMENT ON ROLE website_migrator IS
    'Least-privilege DDL migrator role for ephemeral website-service migrate Jobs; owns schema website only (ADR-0017).';
COMMENT ON ROLE website_app IS
    'Least-privilege DML runtime role for website-service serving pods; USAGE only on website, zero DDL, zero access to non-website schemas (ADR-0017).';

COMMIT;
