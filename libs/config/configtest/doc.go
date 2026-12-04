// SPDX-License-Identifier: BSD-3-Clause

// Package configtest provides ephemeral, self-contained X.509 / mTLS test
// fixtures for unit and integration tests across PrincessPink shared libraries
// and microservices (ADR-0006, ADR-0012).
//
// This package is intended strictly for test code (*_test.go) so production
// binaries never import the Go testing package or generate self-signed test
// certificates.
package configtest
