// SPDX-License-Identifier: BSD-3-Clause

// Package dataset builds, ML-DSA-65 signs, and verifies PrincessPink's
// versioned read-only scientific SQLite reference datasets (ADR-0020,
// ADR-0021, ADR-0024, docs/domain/data-models.md §6.3).
//
// All datasets use pure-Go modernc.org/sqlite (CGO_ENABLED=0), store strictly
// non-PII scientific curves and peer-reviewed citations, and are opened by
// runtime consumers strictly with ?mode=ro&immutable=1 after dual-layer
// SHA-384 and FIPS 204 ML-DSA-65 signature verification via libs/crypto.
package dataset
