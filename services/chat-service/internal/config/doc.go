// SPDX-License-Identifier: BSD-3-Clause

// Package config loads and validates typed operational configuration for
// services/chat-service via libs/config, enforcing isolated CHAT_KEK_FILE
// settings, Post-Quantum Hybrid TLS 1.3 cloud transport, outbox stream names,
// chat rate limits, and GDPR consumer bounds (ADR-0006, ADR-0024, ADR-0025).
package config
