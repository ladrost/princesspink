// SPDX-License-Identifier: BSD-3-Clause

package config

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
)

const (
	// DefaultOutboxStreamName is the NATS JetStream stream receiving decrypted
	// chat-world-registry status transition events (ADR-0002,
	// deploy/local/nats/streams/chat-world.json).
	DefaultOutboxStreamName = "CHAT_WORLD"

	maxOutboxBatchSize = 1000
	maxCallTimeout     = 60 * time.Second
)

// OutboxConfig configures chat-world-registry's transactional outbox relay
// worker publishing events onto NATS JetStream stream CHAT_WORLD.
type OutboxConfig struct {
	// PollInterval controls how frequently unpublished chat.outbox_events rows
	// are polled when idle (default 500ms).
	PollInterval time.Duration `env:"OUTBOX_POLL_INTERVAL" default:"500ms"`

	// BatchSize caps how many unpublished outbox rows are claimed per poll cycle
	// (default 100; max 1000).
	BatchSize int `env:"OUTBOX_BATCH_SIZE" default:"100"`

	// PublishTimeout bounds each individual NATS JetStream publish call (default 5s).
	PublishTimeout time.Duration `env:"OUTBOX_PUBLISH_TIMEOUT" default:"5s"`

	// StreamName names the target NATS JetStream stream (default CHAT_WORLD).
	StreamName string `env:"OUTBOX_STREAM_NAME" default:"CHAT_WORLD"`
}

// Validate checks positive timing bounds, batch limits, and stream naming.
func (c OutboxConfig) Validate() error {
	return errors.Join(
		checkPositiveDuration("OUTBOX_POLL_INTERVAL", c.PollInterval),
		checkIntRange("OUTBOX_BATCH_SIZE", c.BatchSize, 1, maxOutboxBatchSize),
		checkPositiveDuration("OUTBOX_PUBLISH_TIMEOUT", c.PublishTimeout),
		checkNonBlankString("OUTBOX_STREAM_NAME", c.StreamName),
	)
}

// UpstreamClientsConfig configures the synchronous mTLS gRPC client calling
// user-admin.AuthorizationService for SYSTEM_ADMIN and actor-scoped checks
// (ADR-0002, ADR-0010, ADR-0016).
type UpstreamClientsConfig struct {
	// UserAdminTarget is the gRPC endpoint for services/user-admin
	// (for example, "user-admin.user-admin.svc:50051"). Mandatory in cloud.
	UserAdminTarget string `env:"USER_ADMIN_GRPC_TARGET"`

	// CallTimeout bounds synchronous outbound AuthorizationService RPCs.
	CallTimeout time.Duration `env:"USER_ADMIN_CALL_TIMEOUT" default:"5s"`

	// RequireAdminMFA enforces verified MFA for SYSTEM_ADMIN SetWorldServerStatus
	// transitions (nil defaults to true; mandatory true in dev, staging, prod).
	RequireAdminMFA *bool `env:"REQUIRE_ADMIN_MFA" default:"true"`

	// ClientTLSEnabled overrides mTLS client enablement for outbound gRPC calls.
	ClientTLSEnabled *bool `env:"GRPC_CLIENT_TLS_ENABLED"`

	// ClientMTLSEnabled overrides mTLS peer authentication on outbound gRPC calls.
	ClientMTLSEnabled *bool `env:"GRPC_CLIENT_MTLS_ENABLED"`

	// ClientTLSMinVersion overrides minimum TLS version on outbound gRPC calls.
	ClientTLSMinVersion string `env:"GRPC_CLIENT_TLS_MIN_VERSION"`

	// ClientTLSCertFile overrides the PEM client certificate file path.
	ClientTLSCertFile string `env:"GRPC_CLIENT_TLS_CERT_FILE"`

	// ClientTLSKeyFile overrides the PEM client private key file path.
	ClientTLSKeyFile string `env:"GRPC_CLIENT_TLS_KEY_FILE"`

	// ClientTLSCAFile overrides the PEM CA bundle verifying upstream servers.
	ClientTLSCAFile string `env:"GRPC_CLIENT_TLS_CA_FILE"`

	// ClientTLSServerName optionally overrides TLS SNI hostname verification.
	ClientTLSServerName string `env:"GRPC_CLIENT_TLS_SERVER_NAME"`
}

// AdminMFARequired reports whether SYSTEM_ADMIN operations require verified MFA
// (defaults to true).
func (c UpstreamClientsConfig) AdminMFARequired() bool {
	return c.RequireAdminMFA == nil || *c.RequireAdminMFA
}

// Validate checks timeout and path hygiene bounds.
func (c UpstreamClientsConfig) Validate() error {
	var errs []error
	if c.CallTimeout <= 0 || c.CallTimeout > maxCallTimeout {
		errs = append(errs, fmt.Errorf("%w: USER_ADMIN_CALL_TIMEOUT must be in (0, %s] (got %s)", sharedcfg.ErrInvalidValue, maxCallTimeout, c.CallTimeout))
	}
	for name, val := range map[string]string{
		"USER_ADMIN_GRPC_TARGET":      c.UserAdminTarget,
		"GRPC_CLIENT_TLS_CERT_FILE":   c.ClientTLSCertFile,
		"GRPC_CLIENT_TLS_KEY_FILE":    c.ClientTLSKeyFile,
		"GRPC_CLIENT_TLS_CA_FILE":     c.ClientTLSCAFile,
		"GRPC_CLIENT_TLS_SERVER_NAME": c.ClientTLSServerName,
	} {
		if strings.ContainsRune(val, 0) {
			errs = append(errs, fmt.Errorf("%w: %s must not contain NUL bytes", sharedcfg.ErrInvalidValue, name))
		}
	}
	return errors.Join(errs...)
}

// ValidateForEnvironment enforces mandatory user-admin authorization
// connectivity and SYSTEM_ADMIN MFA in cloud environments (ADR-0010, ADR-0016).
func (c UpstreamClientsConfig) ValidateForEnvironment(env sharedcfg.Environment) error {
	if !env.IsCloud() {
		return nil
	}
	var errs []error
	if strings.TrimSpace(c.UserAdminTarget) == "" {
		errs = append(errs, fmt.Errorf("%w: USER_ADMIN_GRPC_TARGET must be configured in cloud environment %q", sharedcfg.ErrMissingRequired, env))
	}
	if !c.AdminMFARequired() {
		errs = append(errs, fmt.Errorf("%w: REQUIRE_ADMIN_MFA must be true in cloud environment %q (ADR-0016)", sharedcfg.ErrInsecureCloudConfig, env))
	}
	return errors.Join(errs...)
}

// Config is the complete typed runtime configuration loaded by
// `chat-world-registry serve`.
type Config struct {
	// Service identifies service name, namespace, and deployment environment.
	Service sharedcfg.ServiceInfo

	// Server configures gRPC/admin listeners and cloud PQ Hybrid mTLS.
	Server sharedcfg.ServerConfig

	// Postgres configures PostgreSQL 19+ runtime connectivity (chat_world_registry_app).
	Postgres sharedcfg.PostgresConfig

	// Encryption configures chat.*'s isolated Root KEK (CHAT_KEK_FILE), AEAD
	// cipher, and PQ TLS enforcement (ADR-0024).
	Encryption sharedcfg.EncryptionConfig `envPrefix:"CHAT_"`

	// NATS configures NATS JetStream connectivity and cloud PQ Hybrid mTLS.
	NATS sharedcfg.NATSConfig

	// Telemetry configures OpenTelemetry OTLP/gRPC tracing and Prometheus /metrics.
	Telemetry sharedcfg.TelemetryConfig

	// Log configures structured libs/logging output.
	Log sharedcfg.LogConfig

	// EcoMode configures Eco Modus graceful drain parameters (Tier 3).
	EcoMode sharedcfg.EcoModeConfig

	// Outbox configures the transactional CHAT_WORLD outbox relay.
	Outbox OutboxConfig

	// Upstreams configures the synchronous user-admin AuthorizationService client.
	Upstreams UpstreamClientsConfig
}

// MigrateConfig is the least-privilege configuration subset required by the
// ephemeral `chat-world-registry migrate` Job (ADR-0017), mounting strictly
// PostgreSQL migrator credentials (chat_migrator) and CHAT_KEK_FILE.
type MigrateConfig struct {
	// Service identifies service name, namespace, and deployment environment.
	Service sharedcfg.ServiceInfo

	// Postgres configures PostgreSQL 19+ migrator connectivity.
	Postgres sharedcfg.PostgresConfig

	// Encryption configures CHAT_KEK_FILE for chat.encryption_keys initialization.
	Encryption sharedcfg.EncryptionConfig `envPrefix:"CHAT_"`

	// Log configures structured libs/logging output.
	Log sharedcfg.LogConfig
}

// BootstrapConfig is the least-privilege configuration subset required by the
// idempotent `chat-world-registry bootstrap` Job (ADR-0002, ADR-0017),
// connecting strictly as chat_world_registry_app to seed world_servers and
// GLOBAL channels without requiring KEK, NATS, or gRPC listener credentials.
type BootstrapConfig struct {
	// Service identifies service name, namespace, and deployment environment.
	Service sharedcfg.ServiceInfo

	// Postgres configures PostgreSQL 19+ runtime connectivity (chat_world_registry_app).
	Postgres sharedcfg.PostgresConfig

	// Log configures structured libs/logging output.
	Log sharedcfg.LogConfig

	// TLSRequirePQ enforces Post-Quantum Hybrid TLS 1.3 toward PostgreSQL in
	// cloud deployments without requiring CHAT_KEK_FILE (ADR-0024).
	TLSRequirePQ bool `env:"TLS_PQ_REQUIRED" default:"true"`

	// TLSAllowPureMLKEM1024 optionally enables pure FIPS 203 MLKEM1024.
	TLSAllowPureMLKEM1024 bool `env:"TLS_ALLOW_PURE_MLKEM1024" default:"false"`
}

// Load populates and validates [Config] from process environment variables and
// paired *_FILE secret mounts using libs/config.
func Load(ctx context.Context, opts ...sharedcfg.Option) (Config, error) {
	return sharedcfg.LoadWithOptions[Config](ctx, opts...)
}

// LoadMigrate populates and validates [MigrateConfig] for `chat-world-registry migrate`.
func LoadMigrate(ctx context.Context, opts ...sharedcfg.Option) (MigrateConfig, error) {
	return sharedcfg.LoadWithOptions[MigrateConfig](ctx, opts...)
}

// LoadBootstrap populates and validates [BootstrapConfig] for `chat-world-registry bootstrap`.
func LoadBootstrap(ctx context.Context, opts ...sharedcfg.Option) (BootstrapConfig, error) {
	return sharedcfg.LoadWithOptions[BootstrapConfig](ctx, opts...)
}

func checkPositiveDuration(field string, val time.Duration) error {
	if val <= 0 {
		return fmt.Errorf("%w: %s must be > 0 (got %s)", sharedcfg.ErrInvalidValue, field, val)
	}
	return nil
}

func checkIntRange(field string, val, minVal, maxVal int) error {
	if val < minVal || val > maxVal {
		return fmt.Errorf("%w: %s must be in [%d, %d] (got %d)", sharedcfg.ErrInvalidValue, field, minVal, maxVal, val)
	}
	return nil
}

func checkNonBlankString(field, val string) error {
	if strings.TrimSpace(val) == "" {
		return fmt.Errorf("%w: %s must not be empty", sharedcfg.ErrInvalidValue, field)
	}
	return nil
}
