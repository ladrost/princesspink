#!/usr/bin/env bash
# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Idempotent Local Synthetic Secret & Per-Context KEK Generator
#
# Generates untracked, local-only synthetic credentials and ADR-0024 per-context
# Root KEK files under .local/secrets/ (directory mode 0700, file mode 0600).
# Safe to re-run repeatedly: existing non-empty files are never overwritten, and
# secret material is never printed to stdout or stderr.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
SECRETS_DIR="${REPO_ROOT}/.local/secrets"

# Restrict default permissions for all newly created directories and files.
umask 077

mkdir -p "${SECRETS_DIR}"
chmod 0700 "${SECRETS_DIR}"

generate_hex_secret() {
    local byte_len="$1"
    if command -v openssl >/dev/null 2>&1; then
        openssl rand -hex "${byte_len}" | tr -d '\r\n'
    else
        # Pure Linux fallback using kernel CSPRNG when openssl is unavailable.
        od -An -tx1 -N "${byte_len}" /dev/urandom | tr -d ' \t\r\n'
    fi
}

ensure_secret_file() {
    local filename="$1"
    local byte_len="$2"
    local target="${SECRETS_DIR}/${filename}"

    if [ -s "${target}" ]; then
        chmod 0600 "${target}"
        return 0
    fi

    local tmp_file
    tmp_file="$(mktemp "${SECRETS_DIR}/.${filename}.XXXXXX")"
    chmod 0600 "${tmp_file}"
    generate_hex_secret "${byte_len}" > "${tmp_file}"
    if [ ! -s "${tmp_file}" ]; then
        rm -f "${tmp_file}"
        echo "Error: failed to generate non-empty local secret '${filename}'." >&2
        exit 1
    fi
    mv -f "${tmp_file}" "${target}"
    chmod 0600 "${target}"
    CREATED_COUNT=$((CREATED_COUNT + 1))
}

CREATED_COUNT=0

# Local PostgreSQL 19+ superuser and least-privilege user_admin role passwords
# (256-bit CSPRNG hex; ADR-0001, ADR-0017).
ensure_secret_file "pg-superuser-password" 32
ensure_secret_file "user-admin-migrator-password" 32
ensure_secret_file "user-admin-app-password" 32

# Local NATS JetStream native AES-256 disk encryption key (256-bit CSPRNG hex;
# ADR-0024).
ensure_secret_file "nats-js-key" 32

# Isolated per-bounded-context synthetic Root KEK files for ADR-0024 parity
# (512-bit CSPRNG hex, strictly 1 per PostgreSQL schema + 1 for SQLite gametes).
for kek_name in \
    kek-user-admin \
    kek-website \
    kek-chat \
    kek-character-registry \
    kek-sim-clock \
    kek-gamification \
    kek-stats \
    kek-sysadmin \
    kek-sqlite-gametes; do
    ensure_secret_file "${kek_name}" 64
done

if [ "${CREATED_COUNT}" -gt 0 ]; then
    echo "==> [dev-secrets] initialized ${CREATED_COUNT} local synthetic secret/KEK file(s) under .local/secrets/ (mode 0600)"
else
    echo "==> [dev-secrets] verified existing local synthetic secrets & KEKs under .local/secrets/ (mode 0600)"
fi
