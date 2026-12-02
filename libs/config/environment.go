// SPDX-License-Identifier: BSD-3-Clause

package config

import (
	"fmt"
	"strings"
)

// Environment identifies the runtime deployment tier of a PrincessPink service.
//
// Valid values are [EnvironmentLocal], [EnvironmentDev], [EnvironmentStaging],
// and [EnvironmentProd]. Cloud environments ([Environment.IsCloud] == true)
// enforce strict fail-fast TLS 1.3, mTLS, PostgreSQL verify-full, WebSocket,
// OTLP, and SysAdmin authentication guardrails (ADR-0006, ADR-0012).
type Environment string

const (
	// EnvironmentLocal identifies local Linux developer machines, unit tests, and
	// local Docker Compose stacks where optional plaintext loopback shortcuts are
	// permitted.
	EnvironmentLocal Environment = "local"

	// EnvironmentDev identifies the cloud development AKS deployment, where full
	// ADR-0012 cloud encryption and SysAdmin guardrails are enforced.
	EnvironmentDev Environment = "dev"

	// EnvironmentStaging identifies the cloud staging AKS deployment, matching
	// production security and encryption invariants.
	EnvironmentStaging Environment = "staging"

	// EnvironmentProd identifies the production AKS deployment.
	EnvironmentProd Environment = "prod"
)

// ParseEnvironment normalizes and validates a raw environment name against
// [EnvironmentLocal], [EnvironmentDev], [EnvironmentStaging], and
// [EnvironmentProd]. Input is trimmed and matched case-insensitively.
func ParseEnvironment(raw string) (Environment, error) {
	normalized := Environment(strings.ToLower(strings.TrimSpace(raw)))
	if !normalized.IsValid() {
		return "", fmt.Errorf("%w: ENVIRONMENT %q must be one of local, dev, staging, prod", ErrInvalidValue, raw)
	}
	return normalized, nil
}

// String returns the canonical lowercase environment name.
func (e Environment) String() string {
	return string(e)
}

// IsValid reports whether e is one of the four defined deployment environments.
func (e Environment) IsValid() bool {
	switch e {
	case EnvironmentLocal, EnvironmentDev, EnvironmentStaging, EnvironmentProd:
		return true
	default:
		return false
	}
}

// IsCloud reports whether e is a cloud AKS environment (dev, staging, or prod)
// subject to ADR-0012 fail-fast encryption and authentication guardrails.
func (e Environment) IsCloud() bool {
	switch e {
	case EnvironmentDev, EnvironmentStaging, EnvironmentProd:
		return true
	default:
		return false
	}
}

// IsLocal reports whether e is [EnvironmentLocal].
func (e Environment) IsLocal() bool {
	return e == EnvironmentLocal
}

// IsProduction reports whether e is [EnvironmentProd].
func (e Environment) IsProduction() bool {
	return e == EnvironmentProd
}

// MarshalText encodes e into its canonical lowercase UTF-8 name, rejecting
// invalid environment values with [ErrInvalidValue].
func (e Environment) MarshalText() ([]byte, error) {
	if !e.IsValid() {
		return nil, fmt.Errorf("%w: ENVIRONMENT %q is not valid", ErrInvalidValue, string(e))
	}
	return []byte(e), nil
}

// UnmarshalText parses and normalizes a deployment environment string.
func (e *Environment) UnmarshalText(text []byte) error {
	parsed, err := ParseEnvironment(string(text))
	if err != nil {
		return err
	}
	*e = parsed
	return nil
}
