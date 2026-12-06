#!/bin/sh
# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Declarative Idempotent NATS JetStream Stream Provisioner
#
# Reconciles every JSON stream manifest under /etc/nats/streams/ against the
# local NATS JetStream server (creating missing streams and idempotently
# updating existing streams without data loss; ADR-0017, ADR-0018).

set -eu

NATS_URL="${NATS_URL:-nats://nats:4222}"
STREAMS_DIR="${STREAMS_DIR:-/etc/nats/streams}"

reconciled=0
for cfg in "${STREAMS_DIR}"/*.json; do
    if [ ! -f "${cfg}" ]; then
        continue
    fi

    stream_name="$(jq -r '.name // empty' "${cfg}")"
    if [ -z "${stream_name}" ]; then
        echo "Error: stream manifest '${cfg}' is missing a valid .name field." >&2
        exit 1
    fi

    if nats --server="${NATS_URL}" stream info "${stream_name}" >/dev/null 2>&1; then
        echo "==> [nats-init] updating existing JetStream stream '${stream_name}' from ${cfg}"
        nats --server="${NATS_URL}" stream edit "${stream_name}" --config "${cfg}" --force >/dev/null
    else
        echo "==> [nats-init] creating JetStream stream '${stream_name}' from ${cfg}"
        nats --server="${NATS_URL}" stream add "${stream_name}" --config "${cfg}" --defaults >/dev/null
    fi

    reconciled=$((reconciled + 1))
done

if [ "${reconciled}" -eq 0 ]; then
    echo "Error: no stream manifest JSON files found under '${STREAMS_DIR}'." >&2
    exit 1
fi

# Verify USERS_GOVERNANCE exists with file storage, R=1, and required subjects.
stream_json="$(nats --server="${NATS_URL}" stream info USERS_GOVERNANCE --json)"
printf '%s\n' "${stream_json}" | jq -e '
    .config.name == "USERS_GOVERNANCE" and
    .config.storage == "file" and
    .config.num_replicas == 1 and
    (.config.subjects | index("system.>") != null) and
    (.config.subjects | index("user.>") != null) and
    (.config.subjects | index("group.>") != null) and
    (.config.subjects | index("eco.>") != null)
' >/dev/null

echo "==> [nats-init] verified USERS_GOVERNANCE stream (subjects: system.>, user.>, group.>, eco.>; storage: file; replicas: 1)"
