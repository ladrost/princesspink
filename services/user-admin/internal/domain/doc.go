// SPDX-License-Identifier: BSD-3-Clause

// Package domain defines pure, I/O-free domain entities, enumerations,
// invariants, and sentinel errors for the user-admin microservice (ADR-0010,
// ADR-0015, ADR-0017, ADR-0018, ADR-0024, ADR-0025).
//
// Types in this package must never import database drivers, transport
// frameworks, or messaging clients so domain invariants remain deterministic
// and fast to test in isolation.
package domain
