// SPDX-License-Identifier: BSD-3-Clause

// Package config loads and validates typed operational runtime settings for
// services/attr-muscle-condition via libs/config (ADR-0006, ADR-0012, ADR-0018,
// ADR-0024). Musculoskeletal conditioning thresholds, sarcopenia attenuation
// factors, and lean-mass guidance offsets are never configured via environment
// variables.
package config
