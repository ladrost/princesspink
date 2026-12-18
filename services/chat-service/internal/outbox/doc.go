// SPDX-License-Identifier: BSD-3-Clause

// Package outbox relays decrypted non-PII chat domain events from
// chat.outbox_events onto NATS JetStream streams CHAT_WORLD, CHAT_GROUP, and
// CHAT_DM with W3C trace context propagation and idempotent Nats-Msg-Id keys
// (ADR-0002, ADR-0004, ADR-0024).
package outbox
