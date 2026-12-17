// SPDX-License-Identifier: BSD-3-Clause

// Package outbox implements NATS JetStream connectivity with cloud
// Post-Quantum Hybrid TLS 1.3 / mTLS and a draining transactional outbox
// relay publishing decrypted website.outbox_events rows onto stream
// WEBSITE_EVENTS (ADR-0005, ADR-0012, ADR-0013, ADR-0018, ADR-0024).
package outbox
