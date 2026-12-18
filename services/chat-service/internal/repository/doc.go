// SPDX-License-Identifier: BSD-3-Clause

// Package repository implements PostgreSQL 19+ persistence, CHAT_KEK_FILE key
// unwrapping, per-channel HKDF-SHA-384 AEAD encryption (libs/crypto),
// transactional encrypted outbox storage, and GDPR export/erasure operations
// for services/chat-service (ADR-0001, ADR-0002, ADR-0024, ADR-0025).
package repository
