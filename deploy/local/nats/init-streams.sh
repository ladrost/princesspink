#!/bin/sh
# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Declarative Idempotent NATS JetStream Stream & KV Provisioner
#
# Reconciles every JSON stream and KV bucket manifest under /etc/nats/streams/
# against the local NATS JetStream server (creating missing streams/KV buckets
# and idempotently updating existing ones without data loss; ADR-0017,
# ADR-0018, ADR-0024).

set -eu

NATS_URL="${NATS_URL:-nats://nats:4222}"
STREAMS_DIR="${STREAMS_DIR:-/etc/nats/streams}"

reconciled=0
for cfg in "${STREAMS_DIR}"/*.json; do
    if [ ! -f "${cfg}" ]; then
        continue
    fi

    manifest_kind="$(jq -r '.kind // "stream"' "${cfg}")"
    if [ "${manifest_kind}" = "kv" ]; then
        kv_bucket="$(jq -r '.bucket // empty' "${cfg}")"
        if [ -z "${kv_bucket}" ]; then
            echo "Error: KV manifest '${cfg}' is missing a valid .bucket field." >&2
            exit 1
        fi

        desc="$(jq -r '.description // ""' "${cfg}")"
        history="$(jq -r '.history // 1' "${cfg}")"
        storage="$(jq -r '.storage // "file"' "${cfg}")"
        ttl="$(jq -r '.ttl // "24h"' "${cfg}")"
        replicas="$(jq -r '.replicas // 1' "${cfg}")"
        max_value_size="$(jq -r '.max_value_size // 65536' "${cfg}")"
        max_bucket_size="$(jq -r '.max_bucket_size // 67108864' "${cfg}")"

        if nats --server="${NATS_URL}" kv info "${kv_bucket}" >/dev/null 2>&1; then
            echo "==> [nats-init] updating existing JetStream KV bucket '${kv_bucket}' from ${cfg}"
            nats --server="${NATS_URL}" kv edit "${kv_bucket}" \
                --description="${desc}" \
                --history="${history}" \
                --ttl="${ttl}" \
                --replicas="${replicas}" \
                --max-value-size="${max_value_size}" \
                --max-bucket-size="${max_bucket_size}" >/dev/null
        else
            echo "==> [nats-init] creating JetStream KV bucket '${kv_bucket}' from ${cfg}"
            nats --server="${NATS_URL}" kv add "${kv_bucket}" \
                --description="${desc}" \
                --history="${history}" \
                --storage="${storage}" \
                --ttl="${ttl}" \
                --replicas="${replicas}" \
                --max-value-size="${max_value_size}" \
                --max-bucket-size="${max_bucket_size}" >/dev/null
        fi

        reconciled=$((reconciled + 1))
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
    echo "Error: no stream or KV manifest JSON files found under '${STREAMS_DIR}'." >&2
    exit 1
fi

verify_stream() {
    name="$1"
    jq_filter="$2"
    stream_json="$(nats --server="${NATS_URL}" stream info "${name}" --json)"
    if ! printf '%s\n' "${stream_json}" | jq -e "${jq_filter}" >/dev/null; then
        echo "Error: verification failed for JetStream stream '${name}'." >&2
        exit 1
    fi
}

verify_stream "USERS_GOVERNANCE" '
    .config.name == "USERS_GOVERNANCE" and
    .config.storage == "file" and
    .config.num_replicas == 1 and
    (.config.subjects | index("system.>") != null) and
    (.config.subjects | index("user.>") != null) and
    (.config.subjects | index("group.>") != null) and
    (.config.subjects | index("eco.>") != null)
'

verify_stream "WEBSITE_EVENTS" '
    .config.name == "WEBSITE_EVENTS" and
    .config.storage == "file" and
    .config.num_replicas == 1 and
    (.config.subjects | index("website.>") != null)
'

verify_stream "CHAT_WORLD" '
    .config.name == "CHAT_WORLD" and
    .config.storage == "file" and
    .config.num_replicas == 1 and
    (.config.subjects | index("chat.world.*") != null) and
    (.config.subjects | index("chat.world_server.*") != null) and
    (.config.subjects | index("chat.user.*") != null) and
    (.config.subjects | index("chat.message.*") != null)
'

verify_stream "CHAT_GROUP" '
    .config.name == "CHAT_GROUP" and
    .config.storage == "file" and
    .config.num_replicas == 1 and
    (.config.subjects | index("chat.group.*") != null)
'

verify_stream "CHAT_DM" '
    .config.name == "CHAT_DM" and
    .config.storage == "file" and
    .config.num_replicas == 1 and
    (.config.subjects | index("chat.dm.*") != null) and
    (.config.subjects | index("chat.dm.*.*") != null)
'

verify_stream "SIMULATION_LIFECYCLE" '
    .config.name == "SIMULATION_LIFECYCLE" and
    .config.storage == "file" and
    .config.num_replicas == 1 and
    (.config.subjects | index("sim.>") != null) and
    (.config.subjects | index("character.>") != null) and
    (.config.subjects | index("roleplay.>") != null) and
    (.config.subjects | index("gamification.>") != null)
'

nats --server="${NATS_URL}" kv info ECO_STATE >/dev/null
kv_json="$(nats --server="${NATS_URL}" stream info KV_ECO_STATE --json)"
if ! printf '%s\n' "${kv_json}" | jq -e '
    .config.name == "KV_ECO_STATE" and
    .config.storage == "file" and
    .config.num_replicas == 1 and
    .config.max_msgs_per_subject == 5 and
    (.config.subjects | index("$KV.ECO_STATE.>") != null)
' >/dev/null; then
    echo "Error: verification failed for JetStream KV bucket 'ECO_STATE'." >&2
    exit 1
fi

echo "==> [nats-init] verified 6 JetStream streams (USERS_GOVERNANCE, WEBSITE_EVENTS, CHAT_WORLD, CHAT_GROUP, CHAT_DM, SIMULATION_LIFECYCLE) + ECO_STATE KV bucket (storage: file, replicas: 1)"
