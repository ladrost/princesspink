// SPDX-License-Identifier: BSD-3-Clause

// Package repository implements PostgreSQL 19+ persistence, embedded SQL schema
// migrations, per-schema quantum-safe DEK bootstrapping, PostgreSQL 19
// RETURNING OLD, NEW zero-PII encrypted audit capture, and the transactional
// encrypted outbox store for services/user-admin (ADR-0001, ADR-0010, ADR-0017,
// ADR-0024, ADR-0025).
package repository
