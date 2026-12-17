// SPDX-License-Identifier: BSD-3-Clause

// Package repository implements PostgreSQL 19+ persistence, embedded
// forward-only website.* schema migrations, per-schema HPKE/AEAD DEK keyring
// loading (WEBSITE_KEK_FILE), encrypted column/JSONB storage, transactional
// outbox writes, and GDPR export/erasure helpers for services/website-service
// (ADR-0001, ADR-0013, ADR-0017, ADR-0024, ADR-0025).
package repository
