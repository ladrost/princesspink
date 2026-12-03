// SPDX-License-Identifier: BSD-3-Clause

package telemetry

import "errors"

var (
	// ErrInvalidConfig indicates that telemetry or admin server configuration or
	// constructor options failed validation (for example, missing SERVICE_NAME,
	// invalid ENVIRONMENT, out-of-range ports, invalid sampling ratios, or nil
	// option values).
	ErrInvalidConfig = errors.New("invalid telemetry configuration")

	// ErrInsecureCloudConfig indicates that a telemetry or admin server
	// configuration violates mandatory cloud TLS 1.3 / mTLS guardrails in dev,
	// staging, or prod (for example, OTEL_EXPORTER_OTLP_INSECURE=true, plaintext
	// http:// or grpc:// OTLP endpoints, TLS 1.2 downgrade, InsecureSkipVerify,
	// missing mTLS certificates, or unencrypted /metrics per ADR-0004 and
	// ADR-0012). Returned errors also wrap [config.ErrInsecureCloudConfig].
	ErrInsecureCloudConfig = errors.New("insecure cloud telemetry configuration")

	// ErrTLSConfig indicates that loading or parsing TLS / mTLS certificate,
	// private key, or CA bundle files failed.
	ErrTLSConfig = errors.New("invalid telemetry TLS configuration")

	// ErrInvalidMetricName indicates that a domain, metric name, or unit segment
	// violates PrincessPink's princesspink_<domain>_<metric>_<unit> lowercase
	// snake_case Prometheus naming convention (ADR-0004).
	ErrInvalidMetricName = errors.New("invalid metric name")

	// ErrHighCardinalityLabel indicates that a Prometheus metric attribute uses
	// a prohibited unbounded identifier key such as user_uuid, character_uuid,
	// group_id, ejaculation_id, or connection_id (ADR-0004, ADR-0018, ADR-0022).
	ErrHighCardinalityLabel = errors.New("high-cardinality metric label is forbidden")

	// ErrInvalidLabelValue indicates that a bounded enum metric label (such as
	// Role, EcoTier, WebSocketClass, or WebSocketDirection) received an empty,
	// unrecognized, or unbounded value.
	ErrInvalidLabelValue = errors.New("invalid metric label value")

	// ErrInvalidReadinessCheck indicates that a readiness dependency check
	// registration supplied an empty name or nil [CheckFunc].
	ErrInvalidReadinessCheck = errors.New("invalid readiness check")
)
