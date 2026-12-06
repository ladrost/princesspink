#!/bin/sh
# SPDX-License-Identifier: BSD-3-Clause
# PrincessPink — Local NATS Server Entrypoint with AES-256 JetStream Key Loader
#
# Loads the local synthetic JetStream disk encryption key from the read-only
# Docker Compose secret (/run/secrets/nats-js-key -> .local/secrets/nats-js-key,
# mode 0600) into the process environment strictly at exec time so the secret is
# never stored in compose.yaml or exposed in container environment metadata.

set -eu

secret_file="/run/secrets/nats-js-key"
if [ ! -s "${secret_file}" ]; then
    echo "Error: required NATS JetStream encryption key '${secret_file}' is missing or empty (run 'make dev-up' to initialize .local/secrets/)." >&2
    exit 1
fi

NATS_JETSTREAM_KEY="$(tr -d '\r\n' < "${secret_file}")"
if [ "${#NATS_JETSTREAM_KEY}" -lt 32 ]; then
    echo "Error: NATS JetStream encryption key must be at least 32 characters (256-bit minimum)." >&2
    exit 1
fi
export NATS_JETSTREAM_KEY

exec nats-server -js -c /etc/nats/nats-server.conf
