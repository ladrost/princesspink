// SPDX-License-Identifier: BSD-3-Clause

// Package repository implements PostgreSQL 19+ schema migrations, isolated
// chat.encryption_keys DEK keyring initialization, encrypted chat.outbox_events
// persistence, and World Chat Server / GLOBAL channel data access for
// chat-world-registry (ADR-0001, ADR-0002, ADR-0017, ADR-0024).
package repository
