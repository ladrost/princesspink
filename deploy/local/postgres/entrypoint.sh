#!/usr/bin/env bash
# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Local PostgreSQL 19+ Secret-Staging Entrypoint Wrapper
#
# Official postgres:19-alpine drops privileges from UID 0 (root) to UID 70
# (postgres) before executing /docker-entrypoint-initdb.d/*.sql. Host-mounted
# .local/secrets/* files stay strictly mode 0600 owned by the host developer,
# which UID 70 cannot read directly. This wrapper stages those read-only secrets
# into a private in-memory /run/pp-secrets directory (0700 postgres:postgres,
# files 0600 postgres:postgres) before delegating to the official entrypoint.

set -euo pipefail

if [ "$(id -u)" = '0' ]; then
    # Run secret staging in a subshell so umask 077 never leaks into
    # official docker-entrypoint.sh when it creates /var/lib/postgresql/19.
    (
        umask 077
        mkdir -p /run/pp-secrets
        chown postgres:postgres /run/pp-secrets
        chmod 0700 /run/pp-secrets

        for secret_name in \
            pg-superuser-password \
            user-admin-migrator-password \
            user-admin-app-password \
            website-migrator-password \
            website-app-password \
            chat-migrator-password \
            chat-world-registry-app-password \
            chat-service-app-password \
            character-registry-migrator-password \
            character-registry-app-password; do
            src="/run/secrets/${secret_name}"
            dst="/run/pp-secrets/${secret_name}"
            if [ ! -s "${src}" ]; then
                echo "Error: required PostgreSQL secret '${src}' is missing or empty (run 'make dev-up' to initialize .local/secrets/)." >&2
                exit 1
            fi
            tr -d '\r\n' < "${src}" > "${dst}"
            if [ ! -s "${dst}" ]; then
                echo "Error: PostgreSQL secret '${src}' contained only whitespace." >&2
                exit 1
            fi
            chown postgres:postgres "${dst}"
            chmod 0600 "${dst}"
        done
    )
fi

exec /usr/local/bin/docker-entrypoint.sh "$@"
