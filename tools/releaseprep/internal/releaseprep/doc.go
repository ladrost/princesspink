// SPDX-License-Identifier: BSD-3-Clause

// Package releaseprep automates multi-module version preparation, dependency
// propagation, Go toolchain upgrades, and release metadata verification across
// PrincessPink's standalone libs/*, tools/*, and services/* Go modules.
//
// All workspace reads and writes are confined inside the repository root via
// [os.Root], all Go toolchain invocations enforce GOWORK=off (matching CI
// parity per ADR-0008 and ADR-0009), and all generated metadata satisfies
// Keep a Changelog 1.1.0, Semantic Versioning 2.0.0, ADR-0014 documentation
// rules, and ADR-0023 Linux-only container packaging.
package releaseprep
