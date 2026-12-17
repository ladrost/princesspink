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
	// website-service events (ADR-0013, deploy/local/nats/streams/website-events.json).
	DefaultOutboxStreamName = "WEBSITE_EVENTS"

	// DefaultGDPRStreamName is the NATS JetStream stream publishing user-admin
	// GDPR Art. 17 completion events consumed by website-service (ADR-0025).
	DefaultGDPRStreamName = "USERS_GOVERNANCE"

	// DefaultGDPRConsumerName is the durable pull consumer name for GDPR erasure
	// Art. 19 acknowledgments in website-service.
	DefaultGDPRConsumerName = "website-service-gdpr-erasure"

	maxOutboxBatchSize   = 1000
	minPortalTTL         = 5 * time.Second
	maxPortalTTL         = 24 * time.Hour
	maxCallTimeout       = 60 * time.Second
	maxGDPRConsumerBatch = 500
)

// OutboxConfig configures website-service's transactional outbox relay worker.
type OutboxConfig struct {
	// PollInterval controls how frequently unpublished website.outbox_events
	// rows are polled when idle (default 500ms).
	PollInterval time.Duration `env:"OUTBOX_POLL_INTERVAL" default:"500ms"`

	// BatchSize caps how many unpublished outbox rows are claimed per poll cycle
	// (default 100; max 1000).
	BatchSize int `env:"OUTBOX_BATCH_SIZE" default:"100"`

	// PublishTimeout bounds each individual NATS JetStream publish call (default 5s).
	PublishTimeout time.Duration `env:"OUTBOX_PUBLISH_TIMEOUT" default:"5s"`

	// StreamName names the target NATS JetStream stream (default WEBSITE_EVENTS).
	StreamName string `env:"OUTBOX_STREAM_NAME" default:"WEBSITE_EVENTS"`
}

// Validate checks positive timing bounds, batch limits, and stream naming.
func (c OutboxConfig) Validate() error {
	var errs []error
	if c.PollInterval <= 0 {
		errs = append(errs, fmt.Errorf("%w: OUTBOX_POLL_INTERVAL must be > 0 (got %s)", sharedcfg.ErrInvalidValue, c.PollInterval))
	}
	if c.BatchSize < 1 || c.BatchSize > maxOutboxBatchSize {
		errs = append(errs, fmt.Errorf("%w: OUTBOX_BATCH_SIZE must be in [1, %d] (got %d)", sharedcfg.ErrInvalidValue, maxOutboxBatchSize, c.BatchSize))
	}
	if c.PublishTimeout <= 0 {
		errs = append(errs, fmt.Errorf("%w: OUTBOX_PUBLISH_TIMEOUT must be > 0 (got %s)", sharedcfg.ErrInvalidValue, c.PublishTimeout))
	}
	if strings.TrimSpace(c.StreamName) == "" {
		errs = append(errs, fmt.Errorf("%w: OUTBOX_STREAM_NAME must not be empty", sharedcfg.ErrInvalidValue))
	}
	return errors.Join(errs...)
}

// UpstreamClientsConfig configures synchronous mTLS gRPC clients calling
// user-admin (AuthorizationService and GdprService) and optional /portal/*
// summary sources (chat-world-registry, stats-aggregator, gamification-service).
type UpstreamClientsConfig struct {
	// UserAdminTarget is the gRPC endpoint for services/user-admin
	// (for example, "user-admin.user-admin.svc:50051"). Mandatory in cloud.
	UserAdminTarget string `env:"USER_ADMIN_GRPC_TARGET"`

	// CallTimeout bounds synchronous outbound gRPC calls such as
	// AuthorizationService.AuthorizeAction and RecordRecipientErasureAck.
	CallTimeout time.Duration `env:"USER_ADMIN_CALL_TIMEOUT" default:"5s"`

	// RequireAdminMFA enforces verified MFA for all SYSTEM_ADMIN editorial
	// actions (nil defaults to true; mandatory true in dev, staging, and prod).
	RequireAdminMFA *bool `env:"REQUIRE_ADMIN_MFA" default:"true"`

	// ChatWorldRegistryTarget optionally points to chat-world-registry for
	// /portal/worlds snapshot refreshes.
	ChatWorldRegistryTarget string `env:"CHAT_WORLD_REGISTRY_GRPC_TARGET"`

	// StatsAggregatorTarget optionally points to stats-aggregator for
	// /portal/statistics snapshot refreshes.
	StatsAggregatorTarget string `env:"STATS_AGGREGATOR_GRPC_TARGET"`

	// GamificationTarget optionally points to gamification-service for
	// /portal/almanacs and /portal/codex snapshot refreshes.
	GamificationTarget string `env:"GAMIFICATION_GRPC_TARGET"`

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

// AdminMFARequired reports whether SYSTEM_ADMIN operations require MFA (default true).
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
		"USER_ADMIN_GRPC_TARGET":          c.UserAdminTarget,
		"CHAT_WORLD_REGISTRY_GRPC_TARGET": c.ChatWorldRegistryTarget,
		"STATS_AGGREGATOR_GRPC_TARGET":    c.StatsAggregatorTarget,
		"GAMIFICATION_GRPC_TARGET":        c.GamificationTarget,
		"GRPC_CLIENT_TLS_CERT_FILE":       c.ClientTLSCertFile,
		"GRPC_CLIENT_TLS_KEY_FILE":        c.ClientTLSKeyFile,
		"GRPC_CLIENT_TLS_CA_FILE":         c.ClientTLSCAFile,
		"GRPC_CLIENT_TLS_SERVER_NAME":     c.ClientTLSServerName,
	} {
		if strings.ContainsRune(val, 0) {
			errs = append(errs, fmt.Errorf("%w: %s must not contain NUL bytes", sharedcfg.ErrInvalidValue, name))
		}
	}
	return errors.Join(errs...)
}

// ValidateForEnvironment enforces mandatory user-admin synchronous authorization
// connectivity and SYSTEM_ADMIN MFA in cloud environments (ADR-0010, ADR-0013).
func (c UpstreamClientsConfig) ValidateForEnvironment(env sharedcfg.Environment) error {
	if !env.IsCloud() {
		return nil
	}
	var errs []error
	if strings.TrimSpace(c.UserAdminTarget) == "" {
		errs = append(errs, fmt.Errorf("%w: USER_ADMIN_GRPC_TARGET must be configured in cloud environment %q", sharedcfg.ErrMissingRequired, env))
	}
	if !c.AdminMFARequired() {
		errs = append(errs, fmt.Errorf("%w: REQUIRE_ADMIN_MFA must be true in cloud environment %q (ADR-0013, ADR-0016)", sharedcfg.ErrInsecureCloudConfig, env))
	}
	return errors.Join(errs...)
}

// PortalConfig configures /portal/* snapshot TTLs and bounded fan-out timeouts.
type PortalConfig struct {
	// DefaultSnapshotTTL configures default freshness TTL for buffered
	// website.service_result_snapshots rows (default 120s).
	DefaultSnapshotTTL time.Duration `env:"WEBSITE_PORTAL_SNAPSHOT_TTL" default:"120s"`

	// RefreshTimeout bounds parallel errgroup fan-out refreshes across upstream
	// services (default 3s).
	RefreshTimeout time.Duration `env:"WEBSITE_PORTAL_REFRESH_TIMEOUT" default:"3s"`
}

// Validate enforces bounded portal snapshot TTLs and refresh deadlines.
func (c PortalConfig) Validate() error {
	var errs []error
	if c.DefaultSnapshotTTL < minPortalTTL || c.DefaultSnapshotTTL > maxPortalTTL {
		errs = append(errs, fmt.Errorf("%w: WEBSITE_PORTAL_SNAPSHOT_TTL must be in [%s, %s] (got %s)", sharedcfg.ErrInvalidValue, minPortalTTL, maxPortalTTL, c.DefaultSnapshotTTL))
	}
	if c.RefreshTimeout <= 0 || c.RefreshTimeout > maxCallTimeout {
		errs = append(errs, fmt.Errorf("%w: WEBSITE_PORTAL_REFRESH_TIMEOUT must be in (0, %s] (got %s)", sharedcfg.ErrInvalidValue, maxCallTimeout, c.RefreshTimeout))
	}
	return errors.Join(errs...)
}

// GDPRConsumerConfig configures the durable JetStream pull consumer processing
// user.gdpr.erasure.completed events and reporting Art. 19 acknowledgments back
// to user-admin (ADR-0025).
type GDPRConsumerConfig struct {
	// Enabled controls whether the NATS GDPR erasure consumer runs during serve
	// (nil defaults to true).
	Enabled *bool `env:"WEBSITE_GDPR_CONSUMER_ENABLED" default:"true"`

	// StreamName identifies the upstream JetStream stream (default USERS_GOVERNANCE).
	StreamName string `env:"WEBSITE_GDPR_STREAM_NAME" default:"USERS_GOVERNANCE"`

	// ConsumerName identifies the durable pull consumer (default website-service-gdpr-erasure).
	ConsumerName string `env:"WEBSITE_GDPR_CONSUMER_NAME" default:"website-service-gdpr-erasure"`

	// BatchSize bounds messages fetched per JetStream pull batch (default 32).
	BatchSize int `env:"WEBSITE_GDPR_BATCH_SIZE" default:"32"`

	// PollTimeout bounds each Fetch wait duration (default 2s).
	PollTimeout time.Duration `env:"WEBSITE_GDPR_POLL_TIMEOUT" default:"2s"`
}

// IsEnabled reports whether the GDPR erasure consumer is enabled (default true).
func (c GDPRConsumerConfig) IsEnabled() bool {
	return c.Enabled == nil || *c.Enabled
}

// Validate checks stream, consumer, batch, and polling timeout bounds.
func (c GDPRConsumerConfig) Validate() error {
	var errs []error
	if strings.TrimSpace(c.StreamName) == "" {
		errs = append(errs, fmt.Errorf("%w: WEBSITE_GDPR_STREAM_NAME must not be empty", sharedcfg.ErrInvalidValue))
	}
	if strings.TrimSpace(c.ConsumerName) == "" {
		errs = append(errs, fmt.Errorf("%w: WEBSITE_GDPR_CONSUMER_NAME must not be empty", sharedcfg.ErrInvalidValue))
	}
	if c.BatchSize < 1 || c.BatchSize > maxGDPRConsumerBatch {
		errs = append(errs, fmt.Errorf("%w: WEBSITE_GDPR_BATCH_SIZE must be in [1, %d] (got %d)", sharedcfg.ErrInvalidValue, maxGDPRConsumerBatch, c.BatchSize))
	}
	if c.PollTimeout <= 0 {
		errs = append(errs, fmt.Errorf("%w: WEBSITE_GDPR_POLL_TIMEOUT must be > 0 (got %s)", sharedcfg.ErrInvalidValue, c.PollTimeout))
	}
	return errors.Join(errs...)
}

// Config is the complete typed runtime configuration loaded by `website-service serve`.
type Config struct {
	// Service identifies service name, namespace, and deployment environment.
	Service sharedcfg.ServiceInfo

	// Server configures gRPC/admin listeners and cloud PQ Hybrid mTLS.
	Server sharedcfg.ServerConfig

	// Postgres configures PostgreSQL 19+ runtime connectivity (website_app).
	Postgres sharedcfg.PostgresConfig

	// Encryption configures website-service's isolated Root KEK (WEBSITE_KEK_FILE),
	// AEAD cipher, and PQ TLS enforcement (ADR-0024).
	Encryption sharedcfg.EncryptionConfig `envPrefix:"WEBSITE_"`

	// NATS configures NATS JetStream connectivity and cloud PQ Hybrid mTLS.
	NATS sharedcfg.NATSConfig

	// Telemetry configures OpenTelemetry OTLP/gRPC tracing and Prometheus /metrics.
	Telemetry sharedcfg.TelemetryConfig

	// Log configures structured libs/logging output.
	Log sharedcfg.LogConfig

	// EcoMode configures Eco Modus graceful drain parameters.
	EcoMode sharedcfg.EcoModeConfig

	// Outbox configures the transactional WEBSITE_EVENTS outbox relay.
	Outbox OutboxConfig

	// Upstreams configures user-admin and optional /portal/* gRPC clients.
	Upstreams UpstreamClientsConfig

	// Portal configures /portal/* snapshot TTLs and refresh timeouts.
	Portal PortalConfig

	// GDPRConsumer configures the durable USERS_GOVERNANCE Art. 17/19 consumer.
	GDPRConsumer GDPRConsumerConfig
}

// MigrateConfig is the least-privilege configuration subset required by the
// ephemeral `website-service migrate` Job (ADR-0017), mounting strictly
// PostgreSQL migrator credentials and WEBSITE_KEK_FILE.
type MigrateConfig struct {
	// Service identifies service name, namespace, and deployment environment.
	Service sharedcfg.ServiceInfo

	// Postgres configures PostgreSQL 19+ migrator connectivity.
	Postgres sharedcfg.PostgresConfig

	// Encryption configures WEBSITE_KEK_FILE for website.encryption_keys initialization.
	Encryption sharedcfg.EncryptionConfig `envPrefix:"WEBSITE_"`

	// Log configures structured libs/logging output.
	Log sharedcfg.LogConfig
}

// BootstrapConfig is the least-privilege configuration subset required by the
// idempotent `website-service bootstrap` Job (ADR-0013, ADR-0017), mounting
// PostgreSQL runtime credentials and WEBSITE_KEK_FILE without requiring gRPC
// server or NATS credentials.
type BootstrapConfig struct {
	// Service identifies service name, namespace, and deployment environment.
	Service sharedcfg.ServiceInfo

	// Postgres configures PostgreSQL 19+ runtime connectivity.
	Postgres sharedcfg.PostgresConfig

	// Encryption configures WEBSITE_KEK_FILE for sealing seeded page revisions.
	Encryption sharedcfg.EncryptionConfig `envPrefix:"WEBSITE_"`

	// Log configures structured libs/logging output.
	Log sharedcfg.LogConfig
}

// Load populates and validates [Config] from process environment variables and
// paired *_FILE secret mounts using libs/config.
func Load(ctx context.Context, opts ...sharedcfg.Option) (Config, error) {
	return sharedcfg.LoadWithOptions[Config](ctx, opts...)
}

// LoadMigrate populates and validates [MigrateConfig] for `website-service migrate`.
func LoadMigrate(ctx context.Context, opts ...sharedcfg.Option) (MigrateConfig, error) {
	return sharedcfg.LoadWithOptions[MigrateConfig](ctx, opts...)
}

// LoadBootstrap populates and validates [BootstrapConfig] for `website-service bootstrap`.
func LoadBootstrap(ctx context.Context, opts ...sharedcfg.Option) (BootstrapConfig, error) {
	return sharedcfg.LoadWithOptions[BootstrapConfig](ctx, opts...)
}
