// SPDX-License-Identifier: BSD-3-Clause

// Package service implements website-service domain use cases, idempotent
// first-run page seeding, synchronous user-admin RBAC/MFA verification,
// bounded /portal/* snapshot fan-out with graceful degradation, transactional
// outbox publishing, and durable EU GDPR erasure handling (ADR-0010, ADR-0013,
// ADR-0017, ADR-0024, ADR-0025).
package service
