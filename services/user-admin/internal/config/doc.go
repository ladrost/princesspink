// SPDX-License-Identifier: BSD-3-Clause

// Package config loads and fail-fast validates typed operational configuration
// for the user-admin microservice on top of libs/config (ADR-0001, ADR-0006,
// ADR-0010, ADR-0012, ADR-0015, ADR-0017, ADR-0018, ADR-0024, ADR-0025).
//
// It embeds shared platform blocks (PostgreSQL 19+, per-context EncryptionConfig
// bound to USER_ADMIN_KEK_FILE, NATS JetStream, OpenTelemetry, logging, server,
// and Eco Modus) alongside user-admin Argon2id OWASP minimums, ML-DSA-65 JWT
// settings, role/MFA policy flags, outbox relay tuning, and EU GDPR retention
// schedules.
package config
