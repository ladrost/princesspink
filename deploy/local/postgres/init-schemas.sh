#!/usr/bin/env bash
# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Idempotent PostgreSQL 19+ Multi-Schema Reconciler & Verifier
#
# Executes all mounted /etc/pp-postgres-initdb/*.sql scripts in order against
# the running PostgreSQL 19+ instance so both brand-new PGDATA volumes and
# existing Phase 1 volumes converge cleanly on all 4 schemas (user_admin,
# website, chat, character_registry) and least-privilege role boundaries.

set -euo pipefail

PGHOST="${PGHOST:-postgres}"
PGPORT="${PGPORT:-5432}"
PGUSER="${PGUSER:-postgres}"
PGDATABASE="${PGDATABASE:-princesspink}"
INITDB_DIR="${INITDB_DIR:-/etc/pp-postgres-initdb}"
PG_PASS_FILE="${PG_PASS_FILE:-/run/secrets/pg-superuser-password}"

if [ ! -s "${PG_PASS_FILE}" ]; then
    echo "Error: PostgreSQL superuser password file '${PG_PASS_FILE}' is missing or empty." >&2
    exit 1
fi

export PGPASSWORD
PGPASSWORD="$(tr -d '\r\n' < "${PG_PASS_FILE}")"

applied=0
for sql_file in "${INITDB_DIR}"/*.sql; do
    if [ ! -f "${sql_file}" ]; then
        continue
    fi
    echo "==> [postgres-init] reconciling $(basename "${sql_file}")"
    psql -h "${PGHOST}" -p "${PGPORT}" -U "${PGUSER}" -d "${PGDATABASE}" -v ON_ERROR_STOP=1 -qtA -f "${sql_file}"
    applied=$((applied + 1))
done

if [ "${applied}" -eq 0 ]; then
    echo "Error: no initialization SQL scripts found under '${INITDB_DIR}'." >&2
    exit 1
fi

# Verify all 4 schemas, expected least-privilege roles, btree_gist extension
# placement, and zero cross-schema or PUBLIC privilege leakage.
psql -h "${PGHOST}" -p "${PGPORT}" -U "${PGUSER}" -d "${PGDATABASE}" -v ON_ERROR_STOP=1 -qtA <<'SQL'
DO $$
DECLARE
    v_pair RECORD;
    v_role text;
    v_schema text;
    v_priv_leak boolean;
BEGIN
    FOR v_pair IN
        SELECT * FROM (VALUES
            ('user_admin', 'user_admin_migrator'),
            ('website', 'website_migrator'),
            ('chat', 'chat_migrator'),
            ('character_registry', 'character_registry_migrator')
        ) AS t(schema_name, owner_role)
    LOOP
        IF NOT EXISTS (
            SELECT 1
            FROM information_schema.schemata s
            WHERE s.schema_name = v_pair.schema_name
              AND s.schema_owner = v_pair.owner_role
        ) THEN
            RAISE EXCEPTION 'Schema % missing or not owned by %', v_pair.schema_name, v_pair.owner_role;
        END IF;
    END LOOP;

    IF NOT EXISTS (
        SELECT 1
        FROM pg_extension e
        JOIN pg_namespace n ON n.oid = e.extnamespace
        WHERE e.extname = 'btree_gist' AND n.nspname = 'character_registry'
    ) THEN
        RAISE EXCEPTION 'btree_gist must be installed in schema character_registry';
    END IF;

    FOREACH v_role IN ARRAY ARRAY[
        'user_admin_migrator',
        'user_admin_app',
        'website_migrator',
        'website_app',
        'chat_migrator',
        'chat_world_registry_app',
        'chat_service_app',
        'character_registry_migrator',
        'character_registry_app'
    ] LOOP
        IF NOT EXISTS (
            SELECT 1
            FROM pg_roles
            WHERE rolname = v_role
              AND rolcanlogin = true
              AND rolsuper = false
              AND rolcreatedb = false
              AND rolcreaterole = false
              AND rolinherit = false
              AND rolreplication = false
              AND rolbypassrls = false
        ) THEN
            RAISE EXCEPTION 'Least-privilege role invariants violated for %', v_role;
        END IF;

        IF has_schema_privilege(v_role, 'public', 'USAGE')
           OR has_schema_privilege(v_role, 'public', 'CREATE') THEN
            RAISE EXCEPTION 'Role % must not hold privileges on schema public', v_role;
        END IF;
    END LOOP;

    FOREACH v_schema IN ARRAY ARRAY['user_admin', 'website', 'chat', 'character_registry'] LOOP
        IF has_schema_privilege('public', v_schema, 'USAGE')
           OR has_schema_privilege('public', v_schema, 'CREATE') THEN
            RAISE EXCEPTION 'PUBLIC must not hold privileges on schema %', v_schema;
        END IF;
    END LOOP;

    SELECT
        has_schema_privilege('user_admin_migrator', 'website', 'USAGE')
        OR has_schema_privilege('user_admin_migrator', 'chat', 'USAGE')
        OR has_schema_privilege('user_admin_migrator', 'character_registry', 'USAGE')
        OR has_schema_privilege('user_admin_app', 'website', 'USAGE')
        OR has_schema_privilege('user_admin_app', 'chat', 'USAGE')
        OR has_schema_privilege('user_admin_app', 'character_registry', 'USAGE')
        OR has_schema_privilege('website_migrator', 'user_admin', 'USAGE')
        OR has_schema_privilege('website_migrator', 'chat', 'USAGE')
        OR has_schema_privilege('website_migrator', 'character_registry', 'USAGE')
        OR has_schema_privilege('website_app', 'user_admin', 'USAGE')
        OR has_schema_privilege('website_app', 'chat', 'USAGE')
        OR has_schema_privilege('website_app', 'character_registry', 'USAGE')
        OR has_schema_privilege('chat_migrator', 'user_admin', 'USAGE')
        OR has_schema_privilege('chat_migrator', 'website', 'USAGE')
        OR has_schema_privilege('chat_migrator', 'character_registry', 'USAGE')
        OR has_schema_privilege('chat_world_registry_app', 'user_admin', 'USAGE')
        OR has_schema_privilege('chat_world_registry_app', 'website', 'USAGE')
        OR has_schema_privilege('chat_world_registry_app', 'character_registry', 'USAGE')
        OR has_schema_privilege('chat_service_app', 'user_admin', 'USAGE')
        OR has_schema_privilege('chat_service_app', 'website', 'USAGE')
        OR has_schema_privilege('chat_service_app', 'character_registry', 'USAGE')
        OR has_schema_privilege('character_registry_migrator', 'user_admin', 'USAGE')
        OR has_schema_privilege('character_registry_migrator', 'website', 'USAGE')
        OR has_schema_privilege('character_registry_migrator', 'chat', 'USAGE')
        OR has_schema_privilege('character_registry_app', 'user_admin', 'USAGE')
        OR has_schema_privilege('character_registry_app', 'website', 'USAGE')
        OR has_schema_privilege('character_registry_app', 'chat', 'USAGE')
        OR has_schema_privilege('user_admin_app', 'user_admin', 'CREATE')
        OR has_schema_privilege('website_app', 'website', 'CREATE')
        OR has_schema_privilege('chat_world_registry_app', 'chat', 'CREATE')
        OR has_schema_privilege('chat_service_app', 'chat', 'CREATE')
        OR has_schema_privilege('character_registry_app', 'character_registry', 'CREATE')
    INTO v_priv_leak;

    IF v_priv_leak THEN
        RAISE EXCEPTION 'Cross-schema or app DDL privilege leak detected across local roles';
    END IF;
END
$$;
SQL

echo "==> [postgres-init] verified 4 schemas (user_admin, website, chat, character_registry), 10 PostgreSQL login roles (9 least-privilege domain roles + postgres), btree_gist, and strict cross-schema isolation"
