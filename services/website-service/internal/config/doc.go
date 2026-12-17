// SPDX-License-Identifier: BSD-3-Clause

// Package config loads and validates typed operational configuration for
// services/website-service via libs/config (including *_FILE secret/KEK mounts
// for WEBSITE_KEK_FILE, cloud Post-Quantum Hybrid TLS 1.3 / mTLS guardrails,
// and least-privilege migrate and bootstrap job subsets; ADR-0006, ADR-0012,
// ADR-0013, ADR-0017, ADR-0024).
package config
