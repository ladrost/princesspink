#!/usr/bin/env bash
# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Local PostgreSQL 19+ Healthcheck
#
# Verifies readiness and enforces ADR-0001 & ADR-0017 baseline invariants:
#   - server_version_num >= 190000 (PostgreSQL 19+)
#   - data_checksums = on
#   - io_method = worker with valid io_min_workers / io_max_workers (never io_uring)
#   - native uuidv7() succeeds without extensions
#   - isolated user_admin schema and least-privilege migrator/app roles exist

set -euo pipefail

db_user="${POSTGRES_USER:-postgres}"
db_name="${POSTGRES_DB:-princesspink}"

pg_isready -U "${db_user}" -d "${db_name}" -q

psql -U "${db_user}" -d "${db_name}" -v ON_ERROR_STOP=1 -qtA <<'SQL'
DO $$
DECLARE
    v_version_num int;
    v_checksums   text;
    v_io_method   text;
    v_io_min      int;
    v_io_max      int;
    v_uuid        uuid;
BEGIN
    v_version_num := current_setting('server_version_num')::int;
    IF v_version_num < 190000 THEN
        RAISE EXCEPTION 'PostgreSQL 19+ required (server_version_num >= 190000), got %', v_version_num;
    END IF;

    v_checksums := current_setting('data_checksums');
    IF v_checksums <> 'on' THEN
        RAISE EXCEPTION 'data_checksums must be on, got %', v_checksums;
    END IF;

    v_io_method := current_setting('io_method');
    IF v_io_method <> 'worker' THEN
        RAISE EXCEPTION 'io_method must be worker (never io_uring), got %', v_io_method;
    END IF;

    v_io_min := current_setting('io_min_workers')::int;
    v_io_max := current_setting('io_max_workers')::int;
    IF v_io_min < 1 OR v_io_max < v_io_min THEN
        RAISE EXCEPTION 'invalid PG 19 AIO worker bounds: io_min_workers=%, io_max_workers=%', v_io_min, v_io_max;
    END IF;

    v_uuid := uuidv7();
    IF v_uuid IS NULL THEN
        RAISE EXCEPTION 'native uuidv7() returned NULL';
    END IF;

    IF NOT EXISTS (SELECT 1 FROM information_schema.schemata WHERE schema_name = 'user_admin') THEN
        RAISE EXCEPTION 'schema user_admin is missing';
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'user_admin_migrator') THEN
        RAISE EXCEPTION 'role user_admin_migrator is missing';
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'user_admin_app') THEN
        RAISE EXCEPTION 'role user_admin_app is missing';
    END IF;
END
$$;
SQL
