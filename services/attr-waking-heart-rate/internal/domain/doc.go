// SPDX-License-Identifier: BSD-3-Clause

// Package domain implements pure, zero-I/O lifecycle waking heart rate
// evaluation, age-stage reference bands (newborn/infant 110–140 bpm, child
// 80–110 bpm, adolescent 65–85 bpm, adult heart_health-calibrated bands
// 45–59/60–74/75–90/elevated ILL, and elder shift), gestational +10–20 bpm
// elevation with REALISTIC_FOG anti-spoiler gating, role-play conditioning
// trend analysis, and REPLAY_IMMUTABLE lock-state tracking for
// services/attr-waking-heart-rate (Concept §2.4, §2.8, §4.3; Biology Scientist
// Guide §2.6–§2.7).
//
// All evaluations are deterministic across Linux architectures, handle
// unconceived, prenatal, prenatal-loss, and missing-profile states cleanly
// without leaking future dates or unconfirmed obstetric cues under
// REALISTIC_FOG, cap post-birth deceased records at date_of_death, and emit
// structured physiological metrics consumed by sheet-aggregator,
// attr-blood-pressure, attr-health-vitality, attr-repro-vitality, and
// attr-intercourse-stamina.
package domain
