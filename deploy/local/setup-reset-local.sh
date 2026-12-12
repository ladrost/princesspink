#!/usr/bin/env bash
# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Strictly Guarded Local Environment Reset (ADR-0017)
#
# Tears down local Docker Compose containers & persistent volumes and removes
# generated local secrets under .local/secrets/ (preserving optional user
# developer tokens such as .local/secrets/qodana-token). Strictly refuses to
# execute unless ENVIRONMENT=local.

set -euo pipefail

if [ "${ENVIRONMENT:-local}" != "local" ]; then
    echo "Error: setup-reset-local is strictly forbidden outside ENVIRONMENT=local (got ENVIRONMENT='${ENVIRONMENT}')." >&2
    exit 1
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
SECRETS_DIR="${REPO_ROOT}/.local/secrets"
DOCKER="${DOCKER:-docker}"

cd "${REPO_ROOT}"

echo "==> [setup-reset-local] tearing down local Compose containers & persistent volumes"
"${DOCKER}" compose --profile "*" down -v --remove-orphans

if [ -d "${SECRETS_DIR}" ]; then
    echo "==> [setup-reset-local] removing generated synthetic secrets under .local/secrets/ (preserving qodana-token if present)"
    find "${SECRETS_DIR}" -maxdepth 1 -type f ! -name 'qodana-token' -delete
fi

echo "==> [setup-reset-local] local environment reset complete. Run 'make dev-up && make setup-local' for a clean first-run bootstrap."
