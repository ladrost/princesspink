// SPDX-License-Identifier: BSD-3-Clause

// Package refdata verifies and loads PrincessPink's signed, read-only
// scientific reference SQLite datasets (desire_reference_curves.sqlite and
// mammary_reference_curves.sqlite) strictly as ?mode=ro&immutable=1 via pure-Go
// modernc.org/sqlite (CGO_ENABLED=0) after validating both SHA-384 digests and
// FIPS 204 ML-DSA-65 manifest signatures (ADR-0020, ADR-0021, ADR-0024).
package refdata
