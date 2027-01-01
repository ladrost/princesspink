// SPDX-License-Identifier: BSD-3-Clause

// Package config loads and validates typed operational runtime settings for
// services/attr-heart-health via libs/config (ADR-0006, ADR-0012, ADR-0018,
// ADR-0024). Cardiovascular classification thresholds and clinical guidance
// bands are never configured via environment variables.
package config
