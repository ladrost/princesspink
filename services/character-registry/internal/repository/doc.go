// SPDX-License-Identifier: BSD-3-Clause

// Package repository implements PostgreSQL 19+ persistence, embedded
// forward-only schema migrations, quantum-safe HPKE + ppenc1 AEAD encryption,
// temporal attribute history appending and point-in-time loading, and
// transactional encrypted outbox claiming for services/character-registry
// (ADR-0001, ADR-0017, ADR-0020, ADR-0021, ADR-0024).
package repository
