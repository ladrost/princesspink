-- SPDX-License-Identifier: BSD-3-Clause
-- PrincessPink — Idempotent Local PostgreSQL 19+ Initialization SQL (character_registry.*)
--
-- Mounted under /docker-entrypoint-initdb.d/04-init-character-registry.sql and
-- also reconciled idempotently by postgres-init on existing local PGDATA volumes.
--
-- Responsibilities (ADR-0001, ADR-0014, ADR-0017, ADR-0020, ADR-0021, ADR-0024):
--   1. Verify PostgreSQL 19+ baseline requirements (server_version_num >= 190000,
--      data_checksums = on, io_method = worker, and native uuidv7()).
--   2. Idempotently provision separate least-privilege roles:
--        - character_registry_migrator (DDL jobs only: owns character_registry)
--        - character_registry_app      (DML runtime pods only: USAGE only, ZERO
--                                       DDL privileges, ZERO cross-schema access)
--      reading local synthetic SCRAM-SHA-256 passwords from /run/pp-secrets/
--      (staged from gitignored .local/secrets/, mode 0600).
--   3. Create the isolated character_registry schema, install/relocate the
--      standard btree_gist extension inside character_registry (required by
--      character_registry.pregnancies GiST twin-cohort temporal exclusion per
--      docs/domain/data-models.md §7.1), strip PUBLIC privileges, revoke all
--      cross-schema access across all 4 Phase 1-2 schemas, pin search_path,
--      and configure default DML privileges for character_registry_app.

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
    v_other_role     text;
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
    v_migrator_pass := trim(both E' \t\r\n' FROM pg_read_file('/run/pp-secrets/character-registry-migrator-password'));
    v_app_pass := trim(both E' \t\r\n' FROM pg_read_file('/run/pp-secrets/character-registry-app-password'));

    IF length(v_migrator_pass) < 16 THEN
        RAISE EXCEPTION 'character_registry_migrator secret password must be at least 16 characters';
    END IF;
    IF length(v_app_pass) < 16 THEN
        RAISE EXCEPTION 'character_registry_app secret password must be at least 16 characters';
    END IF;

    -- -------------------------------------------------------------------------
    -- 3. Idempotent Least-Privilege Role Provisioning (ADR-0017)
    -- -------------------------------------------------------------------------
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'character_registry_migrator') THEN
        EXECUTE format(
            'CREATE ROLE %I WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L',
            'character_registry_migrator',
            v_migrator_pass
        );
    ELSE
        EXECUTE format(
            'ALTER ROLE %I WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L',
            'character_registry_migrator',
            v_migrator_pass
        );
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'character_registry_app') THEN
        EXECUTE format(
            'CREATE ROLE %I WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L',
            'character_registry_app',
            v_app_pass
        );
    ELSE
        EXECUTE format(
            'ALTER ROLE %I WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L',
            'character_registry_app',
            v_app_pass
        );
    END IF;

    -- -------------------------------------------------------------------------
    -- 4. Database, public Schema, Cross-Schema & Isolated character_registry
    -- -------------------------------------------------------------------------
    EXECUTE format('REVOKE ALL ON DATABASE %I FROM PUBLIC', v_db_name);
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO character_registry_migrator, character_registry_app', v_db_name);

    REVOKE ALL ON SCHEMA public FROM PUBLIC, character_registry_migrator, character_registry_app;

    FOREACH v_sibling_schema IN ARRAY ARRAY['user_admin', 'website', 'chat'] LOOP
        IF EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = v_sibling_schema) THEN
            EXECUTE format('REVOKE ALL ON SCHEMA %I FROM character_registry_migrator, character_registry_app', v_sibling_schema);
        END IF;
    END LOOP;

    CREATE SCHEMA IF NOT EXISTS character_registry AUTHORIZATION character_registry_migrator;
    ALTER SCHEMA character_registry OWNER TO character_registry_migrator;

    REVOKE ALL ON SCHEMA character_registry FROM PUBLIC;
    FOREACH v_other_role IN ARRAY ARRAY[
        'user_admin_migrator',
        'user_admin_app',
        'website_migrator',
        'website_app',
        'chat_migrator',
        'chat_world_registry_app',
        'chat_service_app'
    ] LOOP
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = v_other_role) THEN
            EXECUTE format('REVOKE ALL ON SCHEMA character_registry FROM %I', v_other_role);
        END IF;
    END LOOP;
    REVOKE CREATE ON SCHEMA character_registry FROM character_registry_app;
    GRANT USAGE, CREATE ON SCHEMA character_registry TO character_registry_migrator;
    GRANT USAGE ON SCHEMA character_registry TO character_registry_app;

    EXECUTE format('ALTER ROLE character_registry_migrator IN DATABASE %I SET search_path = character_registry', v_db_name);
    EXECUTE format('ALTER ROLE character_registry_app IN DATABASE %I SET search_path = character_registry', v_db_name);

    -- Install or relocate btree_gist inside character_registry so NOSUPERUSER
    -- character_registry_migrator can define GiST temporal exclusion
    -- constraints on character_registry.pregnancies without accessing public.
    IF NOT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'btree_gist') THEN
        CREATE EXTENSION btree_gist SCHEMA character_registry;
    ELSIF EXISTS (
        SELECT 1
        FROM pg_extension e
        JOIN pg_namespace n ON n.oid = e.extnamespace
        WHERE e.extname = 'btree_gist' AND n.nspname <> 'character_registry'
    ) THEN
        ALTER EXTENSION btree_gist SET SCHEMA character_registry;
    END IF;

    -- -------------------------------------------------------------------------
    -- 5. Default Privileges for Future Migrations by character_registry_migrator
    -- -------------------------------------------------------------------------
    -- Service migrations subsequently REVOKE UPDATE, DELETE on append-only
    -- ledgers (character_attribute_history, character_parents, etc.) and REVOKE
    -- DELETE on delete-protected entities (characters, pregnancies, transfers,
    -- encryption_keys) per docs/domain/data-models.md §5.4.
    ALTER DEFAULT PRIVILEGES FOR ROLE character_registry_migrator IN SCHEMA character_registry
        REVOKE ALL ON TABLES FROM PUBLIC;
    ALTER DEFAULT PRIVILEGES FOR ROLE character_registry_migrator IN SCHEMA character_registry
        REVOKE ALL ON SEQUENCES FROM PUBLIC;
    ALTER DEFAULT PRIVILEGES FOR ROLE character_registry_migrator IN SCHEMA character_registry
        REVOKE ALL ON FUNCTIONS FROM PUBLIC;

    ALTER DEFAULT PRIVILEGES FOR ROLE character_registry_migrator IN SCHEMA character_registry
        GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO character_registry_app;
    ALTER DEFAULT PRIVILEGES FOR ROLE character_registry_migrator IN SCHEMA character_registry
        GRANT USAGE, SELECT ON SEQUENCES TO character_registry_app;
    ALTER DEFAULT PRIVILEGES FOR ROLE character_registry_migrator IN SCHEMA character_registry
        GRANT EXECUTE ON FUNCTIONS TO character_registry_app;
END
$$;

COMMENT ON SCHEMA character_registry IS
    'Bounded Context 4 (character-registry): Canonical Character Identity, Genomes, Temporal Attribute Ledger, Pregnancies, Lineage DAG, Transfers & Desire Checkpoints (ADR-0017, ADR-0020, ADR-0021, ADR-0024).';
COMMENT ON ROLE character_registry_migrator IS
    'Least-privilege DDL migrator role for ephemeral character-registry migrate Jobs; owns schema character_registry only (ADR-0017).';
COMMENT ON ROLE character_registry_app IS
    'Least-privilege DML runtime role for character-registry serving pods; USAGE only on character_registry, zero DDL, zero access to non-character_registry schemas (ADR-0017).';

COMMIT;
