// SPDX-License-Identifier: BSD-3-Clause

// Package config defines typed runtime and migration configuration for
// services/character-registry backed by libs/config, enforcing dual isolated
// Root KEKs (CHARACTER_REGISTRY_KEK_FILE and SQLITE_GAMETES_KEK_FILE),
// signed read-only reference SQLite dataset paths, and ADR-0012/ADR-0024 cloud
// Post-Quantum Hybrid TLS 1.3 and mTLS fail-fast guardrails.
package config
