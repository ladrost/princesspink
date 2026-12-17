#!/usr/bin/env bash
# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Local Compose Readiness & One-Shot Init Waiter
#
# Waits cleanly for long-running services with healthchecks (postgres, nats, and
# optional prometheus) to become healthy AND for the one-shot nats-init job to
# exit with code 0. Avoids Docker Compose's `--wait` bug where standalone exit-0
# init containers cause a non-zero exit code.

set -euo pipefail

DOCKER="${DOCKER:-docker}"
TIMEOUT_SECONDS="${DEV_UP_TIMEOUT:-90}"
DEADLINE=$((SECONDS + TIMEOUT_SECONDS))

container_id_for() {
    local svc="$1"
    "${DOCKER}" compose ps -a -q "${svc}" 2>/dev/null | head -n 1
}

wait_for_healthy() {
    local svc="$1"
    local cid=""
    local state=""
    local health=""

    while [ "${SECONDS}" -lt "${DEADLINE}" ]; do
        cid="$(container_id_for "${svc}")"
        if [ -n "${cid}" ]; then
            state="$("${DOCKER}" inspect --format '{{.State.Status}}' "${cid}" 2>/dev/null || true)"
            health="$("${DOCKER}" inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}' "${cid}" 2>/dev/null || true)"
            if [ "${health}" = "healthy" ]; then
                echo "==> [dev-up] ${svc}: healthy"
                return 0
            fi
            if [ "${health}" = "unhealthy" ] || [ "${state}" = "exited" ] || [ "${state}" = "dead" ]; then
                echo "Error: service '${svc}' failed to become healthy (state=${state}, health=${health})." >&2
                "${DOCKER}" compose logs --tail=50 "${svc}" >&2 || true
                return 1
            fi
        fi
        sleep 1
    done

    echo "Error: timed out after ${TIMEOUT_SECONDS}s waiting for '${svc}' to become healthy." >&2
    "${DOCKER}" compose logs --tail=50 "${svc}" >&2 || true
    return 1
}

wait_for_completed() {
    local svc="$1"
    local cid=""
    local state=""
    local exit_code=""

    while [ "${SECONDS}" -lt "${DEADLINE}" ]; do
        cid="$(container_id_for "${svc}")"
        if [ -n "${cid}" ]; then
            state="$("${DOCKER}" inspect --format '{{.State.Status}}' "${cid}" 2>/dev/null || true)"
            exit_code="$("${DOCKER}" inspect --format '{{.State.ExitCode}}' "${cid}" 2>/dev/null || true)"
            if [ "${state}" = "exited" ]; then
                if [ "${exit_code}" = "0" ]; then
                    echo "==> [dev-up] ${svc}: completed successfully (exit 0)"
                    return 0
                fi
                echo "Error: init service '${svc}' exited with code ${exit_code}." >&2
                "${DOCKER}" compose logs --tail=50 "${svc}" >&2 || true
                return 1
            fi
            if [ "${state}" = "dead" ]; then
                echo "Error: init service '${svc}' entered dead state." >&2
                "${DOCKER}" compose logs --tail=50 "${svc}" >&2 || true
                return 1
            fi
        fi
        sleep 1
    done

    echo "Error: timed out after ${TIMEOUT_SECONDS}s waiting for '${svc}' to complete." >&2
    "${DOCKER}" compose logs --tail=50 "${svc}" >&2 || true
    return 1
}

wait_for_healthy "postgres"
wait_for_completed "postgres-init"
wait_for_healthy "nats"
wait_for_completed "nats-init"

# If user-admin (services profile) has been started, wait for it to report healthy.
if [ -n "$(container_id_for "user-admin")" ]; then
    wait_for_healthy "user-admin"
fi

# If the optional observability profile was enabled, wait for Prometheus too.
if [ -n "$(container_id_for "prometheus")" ]; then
    wait_for_healthy "prometheus"
fi

echo "==> [dev-up] local Linux stack is ready:"
echo "    PostgreSQL 19+ : 127.0.0.1:${POSTGRES_PORT:-5432} (db=princesspink, schemas=user_admin,website,chat,character_registry)"
echo "    NATS JetStream : nats://127.0.0.1:${NATS_PORT:-4222} (monitor http://127.0.0.1:${NATS_MONITOR_PORT:-8222}, streams=6, kv=ECO_STATE)"
if [ -n "$(container_id_for "user-admin")" ]; then
    echo "    user-admin     : 127.0.0.1:${USER_ADMIN_GRPC_PORT:-50051} (gRPC) / http://127.0.0.1:${USER_ADMIN_ADMIN_PORT:-9090} (health/metrics)"
fi
if [ -n "$(container_id_for "prometheus")" ]; then
    echo "    OTel Collector : 127.0.0.1:${OTEL_GRPC_PORT:-4317} (gRPC) / 127.0.0.1:${OTEL_HTTP_PORT:-4318} (HTTP)"
    echo "    Prometheus     : http://127.0.0.1:${PROMETHEUS_PORT:-9091}"
fi
