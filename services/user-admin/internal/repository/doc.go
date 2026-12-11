// SPDX-License-Identifier: BSD-3-Clause

// Package repository implements PostgreSQL 19+ persistence, embedded SQL schema
// migrations, per-schema quantum-safe DEK bootstrapping, PostgreSQL 19
// RETURNING OLD, NEW zero-PII encrypted audit capture, the transactional
// encrypted outbox store, and parameterized repositories for users, per-user
// erasure keys, GDPR Art. 7/8 consents, single-use auth tokens, rotating
// sessions with Eco Modus presence queries, MFA credentials / recovery codes,
// and campaign Groups, memberships, invitations, and governance transitions for
// services/user-admin (ADR-0001, ADR-0010, ADR-0017, ADR-0018, ADR-0024,
// ADR-0025).
package repository
