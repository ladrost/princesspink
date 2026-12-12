#!/usr/bin/env bash
# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Non-Destructive Phase 1 Local Setup Verification (Stage 8, ADR-0017, ADR-0024, ADR-0025)

set -euo pipefail

if [ "${ENVIRONMENT:-local}" != "local" ]; then
    echo "Error: setup-verify local harness expects ENVIRONMENT=local (got ENVIRONMENT='${ENVIRONMENT}')." >&2
    exit 1
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
DOCKER="${DOCKER:-docker}"
REGISTRY="${REGISTRY:-princesspink.azurecr.io}"
USER_ADMIN_VERSION="$(tr -d '[:space:]' < "${REPO_ROOT}/services/user-admin/VERSION")"
export USER_ADMIN_VERSION REGISTRY

cd "${REPO_ROOT}"

if [ -z "$("${DOCKER}" compose --profile services ps -q user-admin 2>/dev/null || true)" ]; then
    echo "Error: user-admin container is not running (run 'make dev-up && make setup-local' first)." >&2
    exit 1
fi

DOCKER="${DOCKER}" "${SCRIPT_DIR}/wait-healthy.sh"

echo "==> [setup-verify] running PostgreSQL 19+, schema/trigger/REVOKE, HTTP probe & gRPC security-gate verification"
(
    cd "${REPO_ROOT}/services/user-admin"
    GOWORK=off go run ./cmd/localsetup verify \
        --pg-host=127.0.0.1 \
        --pg-port="${POSTGRES_PORT:-5432}" \
        --pg-db=princesspink \
        --pg-user=user_admin_app \
        --pg-password-file="${REPO_ROOT}/.local/secrets/user-admin-app-password" \
        --kek-file="${REPO_ROOT}/.local/secrets/kek-user-admin" \
        --admin-addr="127.0.0.1:${USER_ADMIN_ADMIN_PORT:-9090}" \
        --grpc-addr="127.0.0.1:${USER_ADMIN_GRPC_PORT:-50051}"
)

echo "==> [setup-verify] running read-only 'user-admin gdpr-sweep --once --dry-run'"
sweep_out="$("${DOCKER}" compose --profile services run --rm --no-deps -T user-admin gdpr-sweep --once --dry-run)"
printf '%s\n' "${sweep_out}"
if ! printf '%s\n' "${sweep_out}" | grep -q 'dry_run=true' || ! printf '%s\n' "${sweep_out}" | grep -q 'lock_acquired=true'; then
    echo "Error: expected user-admin gdpr-sweep --dry-run output to report dry_run=true and lock_acquired=true." >&2
    exit 1
fi

echo "==> [setup-verify] ALL Phase 1 Stage 8 verification checks passed."
