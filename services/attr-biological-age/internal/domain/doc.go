// SPDX-License-Identifier: BSD-3-Clause

// Package domain implements pure, zero-I/O chronological biological age,
// developmental stage, and adult simulation-eligibility rules for
// services/attr-biological-age (Concept §2.3–§2.4, §2.10, §4.3).
//
// All calculations are strictly deterministic from simulated timestamps and
// Gregorian calendar dates, support leap-year birthdays (including Feb 29
// completing full years on Mar 1 in non-leap years in parity with
// character-registry), cap age cleanly at date_of_death for deceased
// characters, and mask any future date_of_birth, date_of_death, or
// conceived_at_sim values relative to sim_tick.
package domain
