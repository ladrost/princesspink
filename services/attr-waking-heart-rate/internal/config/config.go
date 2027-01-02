// SPDX-License-Identifier: BSD-3-Clause

package config

import (
	"context"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
)

// Config is the complete typed runtime configuration loaded by
// `attr-waking-heart-rate serve`. Because attr-waking-heart-rate is a
// stateless Eco Modus Tier 2A attribute calculator, it carries zero
// PostgreSQL, NATS, SQLite, or root-KEK credentials.
type Config struct {
	// Service identifies service name, namespace, and deployment environment.
	Service sharedcfg.ServiceInfo

	// Server configures gRPC/admin listeners and mandatory cloud PQ Hybrid mTLS.
	Server sharedcfg.ServerConfig

	// Telemetry configures OpenTelemetry OTLP/gRPC tracing and Prometheus /metrics.
	Telemetry sharedcfg.TelemetryConfig

	// EcoMode configures Eco Modus Tier 2A graceful drain parameters.
	EcoMode sharedcfg.EcoModeConfig

	// Log configures structured libs/logging output.
	Log sharedcfg.LogConfig
}

// Load populates and validates [Config] from process environment variables and
// paired *_FILE secret mounts via [sharedcfg.LoadWithOptions].
func Load(ctx context.Context, opts ...sharedcfg.Option) (Config, error) {
	return sharedcfg.LoadWithOptions[Config](ctx, opts...)
}
