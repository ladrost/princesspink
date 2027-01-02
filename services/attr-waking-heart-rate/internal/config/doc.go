// SPDX-License-Identifier: BSD-3-Clause

// Package config loads and validates typed operational runtime settings for
// services/attr-waking-heart-rate via libs/config (ADR-0006, ADR-0012,
// ADR-0018, ADR-0024). Resting heart rate reference bands and physiological
// parameters are never configured via environment variables.
package config
