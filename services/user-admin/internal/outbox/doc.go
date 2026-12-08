// SPDX-License-Identifier: BSD-3-Clause

// Package outbox implements the transactional outbox relay worker and
// Post-Quantum Hybrid TLS 1.3 NATS JetStream publisher for services/user-admin
// (ADR-0004, ADR-0005, ADR-0012, ADR-0018, ADR-0024).
//
// Pending rows persisted in user_admin.outbox_events (with payload_enc sealed
// via ppenc1 AEAD) are claimed under FOR UPDATE SKIP LOCKED, decrypted in
// memory, published to NATS JetStream stream USERS_GOVERNANCE with native
// Nats-Msg-Id deduplication and W3C Trace Context headers, and marked
// published_at = now() with clean SIGTERM drain semantics.
package outbox
