// SPDX-License-Identifier: BSD-3-Clause

// Package configtest provides ephemeral, self-contained X.509 / mTLS test
// fixtures (both classical ECDSA P-256 and FIPS 204 ML-DSA-87/ML-DSA-65
// post-quantum hierarchies) for unit and integration tests across PrincessPink
// shared libraries and microservices (ADR-0006, ADR-0012, ADR-0024).
//
// This package is intended strictly for test code (*_test.go) so production
// binaries never import the Go testing package or generate self-signed test
// certificates.
package configtest
