-- SPDX-License-Identifier: BSD-3-Clause
-- PrincessPink — Idempotent Local PostgreSQL 19+ Initialization SQL
--
-- Mounted under /docker-entrypoint-initdb.d/01-init-user-admin.sql and safe to
-- re-run repeatedly as the PostgreSQL superuser against the target database.
--
-- Responsibilities (ADR-0001, ADR-0010, ADR-0014, ADR-0017, ADR-0024):
--   1. Verify PostgreSQL 19+ baseline requirements (server_version_num >= 190000,
--      data_checksums = on, io_method = worker with valid io_min_workers and
--      io_max_workers, and native uuidv7()).
--   2. Idempotently provision separate least-privilege roles:
--        - user_admin_migrator (DDL jobs only: owns schema user_admin)
--        - user_admin_app      (DML runtime pods only: USAGE on user_admin,
--                               ZERO DDL privileges, ZERO access to public or
--                               any non-user_admin schema)
--      reading local synthetic SCRAM-SHA-256 passwords from /run/pp-secrets/
--      (staged from gitignored .local/secrets/, mode 0600).
--   3. Create the isolated user_admin schema, revoke default PUBLIC access on
--      the database and public schema, pin role search_path strictly to
--      user_admin, and configure default DML privileges for future objects
--      created by user_admin_migrator without overwriting per-table REVOKE
--      hardening applied by service migrations.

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
    v_migrator_pass := trim(both E' \t\r\n' FROM pg_read_file('/run/pp-secrets/user-admin-migrator-password'));
    v_app_pass := trim(both E' \t\r\n' FROM pg_read_file('/run/pp-secrets/user-admin-app-password'));

    IF length(v_migrator_pass) < 16 THEN
        RAISE EXCEPTION 'user_admin_migrator secret password must be at least 16 characters';
    END IF;
    IF length(v_app_pass) < 16 THEN
        RAISE EXCEPTION 'user_admin_app secret password must be at least 16 characters';
    END IF;

    -- -------------------------------------------------------------------------
    -- 3. Idempotent Least-Privilege Role Provisioning (ADR-0017)
    -- -------------------------------------------------------------------------
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'user_admin_migrator') THEN
        EXECUTE format(
            'CREATE ROLE %I WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L',
            'user_admin_migrator',
            v_migrator_pass
        );
    ELSE
        EXECUTE format(
            'ALTER ROLE %I WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L',
            'user_admin_migrator',
            v_migrator_pass
        );
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'user_admin_app') THEN
        EXECUTE format(
            'CREATE ROLE %I WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L',
            'user_admin_app',
            v_app_pass
        );
    ELSE
        EXECUTE format(
            'ALTER ROLE %I WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD %L',
            'user_admin_app',
            v_app_pass
        );
    END IF;

    -- -------------------------------------------------------------------------
    -- 4. Database, public Schema & Isolated user_admin Schema Hardening
    -- -------------------------------------------------------------------------
    -- Strip default PUBLIC privileges on the database (incl. TEMP/CREATE) and
    -- the public schema so domain roles cannot access non-owned schemas.
    EXECUTE format('REVOKE ALL ON DATABASE %I FROM PUBLIC', v_db_name);
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO user_admin_migrator, user_admin_app', v_db_name);

    REVOKE ALL ON SCHEMA public FROM PUBLIC, user_admin_migrator, user_admin_app;

    -- Create the isolated user_admin schema owned exclusively by user_admin_migrator.
    CREATE SCHEMA IF NOT EXISTS user_admin AUTHORIZATION user_admin_migrator;
    ALTER SCHEMA user_admin OWNER TO user_admin_migrator;

    REVOKE ALL ON SCHEMA user_admin FROM PUBLIC;
    REVOKE CREATE ON SCHEMA user_admin FROM user_admin_app;
    GRANT USAGE, CREATE ON SCHEMA user_admin TO user_admin_migrator;
    GRANT USAGE ON SCHEMA user_admin TO user_admin_app;

    -- Pin search_path strictly to user_admin (pg_catalog remains implicitly searched
    -- for native uuidv7(), now(), etc., while public is excluded).
    EXECUTE format('ALTER ROLE user_admin_migrator IN DATABASE %I SET search_path = user_admin', v_db_name);
    EXECUTE format('ALTER ROLE user_admin_app IN DATABASE %I SET search_path = user_admin', v_db_name);

    -- -------------------------------------------------------------------------
    -- 5. Default Privileges for Future Migrations by user_admin_migrator
    -- -------------------------------------------------------------------------
    -- Using ALTER DEFAULT PRIVILEGES ensures future tables/sequences created by
    -- user_admin_migrator grant runtime DML to user_admin_app while preserving
    -- explicit per-table REVOKE statements applied by migrations (for example,
    -- REVOKE UPDATE, DELETE ON user_admin.audit_logs and REVOKE DELETE ON
    -- user_admin.system_state, user_admin.user_bans, user_admin.encryption_keys).
    ALTER DEFAULT PRIVILEGES FOR ROLE user_admin_migrator IN SCHEMA user_admin
        REVOKE ALL ON TABLES FROM PUBLIC;
    ALTER DEFAULT PRIVILEGES FOR ROLE user_admin_migrator IN SCHEMA user_admin
        REVOKE ALL ON SEQUENCES FROM PUBLIC;
    ALTER DEFAULT PRIVILEGES FOR ROLE user_admin_migrator IN SCHEMA user_admin
        REVOKE ALL ON FUNCTIONS FROM PUBLIC;

    ALTER DEFAULT PRIVILEGES FOR ROLE user_admin_migrator IN SCHEMA user_admin
        GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO user_admin_app;
    ALTER DEFAULT PRIVILEGES FOR ROLE user_admin_migrator IN SCHEMA user_admin
        GRANT USAGE, SELECT ON SEQUENCES TO user_admin_app;
    ALTER DEFAULT PRIVILEGES FOR ROLE user_admin_migrator IN SCHEMA user_admin
        GRANT EXECUTE ON FUNCTIONS TO user_admin_app;
END
$$;

COMMENT ON SCHEMA user_admin IS
    'Bounded Context 1 (user-admin): Identity, Auth, RBAC, Sessions, Role Governance, Eco Policies, and Group Management (ADR-0010, ADR-0017, ADR-0024).';
COMMENT ON ROLE user_admin_migrator IS
    'Least-privilege DDL migrator role for ephemeral user-admin migrate Jobs; owns schema user_admin only (ADR-0017).';
COMMENT ON ROLE user_admin_app IS
    'Least-privilege DML runtime role for user-admin serving pods; USAGE only on user_admin, zero DDL, zero access to non-user_admin schemas (ADR-0017).';

COMMIT;
