// SPDX-License-Identifier: BSD-3-Clause

// Package domain implements pure, zero-I/O Mendelian ABO and RhD blood-type
// projection, discovery-mode genotype gating, REALISTIC_FOG-safe maternal RhD
// alloimmunization reporting, and structured maternal-fetal compatibility
// indicators for services/attr-blood-type (Concept §2.4–§2.6, §4.3).
//
// All calculations are strictly deterministic from immutable diploid identity
// attributes and point-in-time obstetric context without hardcoded stochastic
// constants or external I/O. Maternal-only RhD sensitization fields are
// structurally suppressed for MALE characters, and unconfirmed subclinical
// sensitization or carrier genotypes never leak under REALISTIC_FOG.
package domain
