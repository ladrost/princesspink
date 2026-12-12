#!/usr/bin/env bash
# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Idempotent Phase 1 Local Setup Orchestrator (ADR-0017, ADR-0024, ADR-0025)
#
# Safely initializes untracked mode 0600 local secrets/KEKs, builds the static
# Linux user-admin distroless image, stages non-root UID 65532 secret volumes,
# executes idempotent `user-admin migrate` and sealed `user-admin bootstrap`,
# and starts/verifies the Compose `user-admin` container. Never prints secrets.

set -euo pipefail

if [ "${ENVIRONMENT:-local}" != "local" ]; then
    echo "Error: setup-local is strictly restricted to ENVIRONMENT=local (got ENVIRONMENT='${ENVIRONMENT}')." >&2
    exit 1
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
DOCKER="${DOCKER:-docker}"
REGISTRY="${REGISTRY:-princesspink.azurecr.io}"
USER_ADMIN_VERSION="$(tr -d '[:space:]' < "${REPO_ROOT}/services/user-admin/VERSION")"
export USER_ADMIN_VERSION REGISTRY

cd "${REPO_ROOT}"

echo "==> [setup-local] Step 1/5: ensuring untracked 0600 local secrets & per-context KEKs"
"${SCRIPT_DIR}/init-secrets.sh"

echo "==> [setup-local] Step 2/5: ensuring local PostgreSQL 19+ and NATS JetStream backing stack are healthy"
if [ -z "$("${DOCKER}" compose ps -q postgres 2>/dev/null || true)" ] || [ -z "$("${DOCKER}" compose ps -q nats 2>/dev/null || true)" ]; then
    "${DOCKER}" compose up -d
fi
DOCKER="${DOCKER}" "${SCRIPT_DIR}/wait-healthy.sh"

echo "==> [setup-local] Step 3/5: staging UID 65532 secret volumes & building user-admin v${USER_ADMIN_VERSION}"
make --no-print-directory docker-build SERVICE=user-admin REGISTRY="${REGISTRY}"
"${DOCKER}" compose --profile services run --rm --no-deps -T user-admin-secrets

echo "==> [setup-local] Step 4/5: running idempotent user-admin migrate & sealed bootstrap"
"${DOCKER}" compose --profile services run --rm --no-deps -T \
    -v user_admin_job_secrets:/run/pp-secrets/jobs:ro \
    -e DB_USER=user_admin_migrator \
    -e DB_PASSWORD_FILE=/run/pp-secrets/jobs/user-admin-migrator-password \
    user-admin migrate

"${DOCKER}" compose --profile services run --rm --no-deps -T \
    -v user_admin_job_secrets:/run/pp-secrets/jobs:ro \
    -e BOOTSTRAP_ADMIN_EMAIL_FILE=/run/pp-secrets/jobs/bootstrap-admin-email \
    -e BOOTSTRAP_ADMIN_PASSWORD_FILE=/run/pp-secrets/jobs/bootstrap-admin-password \
    user-admin bootstrap

echo "==> [setup-local] Step 5/5: starting hardened user-admin runtime container & waiting for /readyz"
"${DOCKER}" compose --profile services up -d user-admin
DOCKER="${DOCKER}" "${SCRIPT_DIR}/wait-healthy.sh"

echo "==> [setup-local] Phase 1 local stack initialized idempotently:"
echo "    gRPC endpoint   : 127.0.0.1:${USER_ADMIN_GRPC_PORT:-50051}"
echo "    Admin probes    : http://127.0.0.1:${USER_ADMIN_ADMIN_PORT:-9090}/healthz (/readyz, /metrics)"
echo "    Secrets dir     : .local/secrets/ (mode 0600, gitignored; values never printed)"
echo "    Next verification: make setup-verify"
