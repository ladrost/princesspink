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
	// DefaultWorldOutboxStreamName is the NATS JetStream stream for World Chat
	// notifications, world switch events, user blocks, moderation, and GDPR
	// redaction notices (deploy/local/nats/streams/chat-world.json).
	DefaultWorldOutboxStreamName = "CHAT_WORLD"

	// DefaultGroupOutboxStreamName is the NATS JetStream stream for Group Chat
	// notifications (deploy/local/nats/streams/chat-group.json).
	DefaultGroupOutboxStreamName = "CHAT_GROUP"

	// DefaultDMOutboxStreamName is the NATS JetStream stream for 1-to-1 Direct
	// Message notifications (deploy/local/nats/streams/chat-dm.json).
	DefaultDMOutboxStreamName = "CHAT_DM"

	// DefaultGDPRStreamName is the NATS JetStream stream publishing user-admin
	// GDPR Art. 17 completion events consumed by chat-service (ADR-0025).
	DefaultGDPRStreamName = "USERS_GOVERNANCE"

	// DefaultGDPRConsumerName is the durable pull consumer name for GDPR erasure
	// Art. 19 acknowledgments in chat-service.
	DefaultGDPRConsumerName = "chat-service-gdpr-erasure"

	maxOutboxBatchSize   = 1000
	maxCallTimeout       = 60 * time.Second
	maxSwitchCooldown    = 24 * time.Hour
	maxRateLimitMessages = 500
	maxRateLimitWindow   = 10 * time.Minute
	maxGDPRConsumerBatch = 500
)

// OutboxConfig configures chat-service's transactional outbox relay worker
// publishing strictly non-PII EventEnvelope notifications across CHAT_WORLD,
// CHAT_GROUP, and CHAT_DM.
type OutboxConfig struct {
	// WorldStreamName names the World Chat JetStream stream (default CHAT_WORLD).
	WorldStreamName string `env:"OUTBOX_WORLD_STREAM_NAME" default:"CHAT_WORLD"`

	// GroupStreamName names the Group Chat JetStream stream (default CHAT_GROUP).
	GroupStreamName string `env:"OUTBOX_GROUP_STREAM_NAME" default:"CHAT_GROUP"`

	// DMStreamName names the DM Chat JetStream stream (default CHAT_DM).
	DMStreamName string `env:"OUTBOX_DM_STREAM_NAME" default:"CHAT_DM"`

	// PollInterval controls how frequently unpublished chat.outbox_events rows
	// are polled when idle (default 500ms).
	PollInterval time.Duration `env:"OUTBOX_POLL_INTERVAL" default:"500ms"`

	// PublishTimeout bounds each individual NATS JetStream publish call (default 5s).
	PublishTimeout time.Duration `env:"OUTBOX_PUBLISH_TIMEOUT" default:"5s"`

	// BatchSize caps how many unpublished outbox rows are claimed per poll cycle
	// (default 100; max 1000).
	BatchSize int `env:"OUTBOX_BATCH_SIZE" default:"100"`
}

// Validate checks positive timing bounds, batch limits, and distinct stream names.
func (c OutboxConfig) Validate() error {
	return errors.Join(
		checkPositiveDuration("OUTBOX_POLL_INTERVAL", c.PollInterval),
		checkIntRange("OUTBOX_BATCH_SIZE", c.BatchSize, 1, maxOutboxBatchSize),
		checkPositiveDuration("OUTBOX_PUBLISH_TIMEOUT", c.PublishTimeout),
		checkNonBlankString("OUTBOX_WORLD_STREAM_NAME", c.WorldStreamName),
		checkNonBlankString("OUTBOX_GROUP_STREAM_NAME", c.GroupStreamName),
		checkNonBlankString("OUTBOX_DM_STREAM_NAME", c.DMStreamName),
	)
}

// ChatPolicyConfig configures operational anti-spam and anti-hopping bounds
// enforced by chat-service (ADR-0002).
type ChatPolicyConfig struct {
	// WorldSwitchCooldown enforces the minimum real-time UTC interval between
	// consecutive World Chat Server switches per user (default 30s).
	WorldSwitchCooldown time.Duration `env:"CHAT_WORLD_SWITCH_COOLDOWN" default:"30s"`

	// MessageRateWindow defines the sliding window for per-user message rate
	// limiting (default 10s).
	MessageRateWindow time.Duration `env:"CHAT_MESSAGE_RATE_WINDOW" default:"10s"`

	// MessageRateLimit caps accepted messages per user within
	// MessageRateWindow (default 20).
	MessageRateLimit int `env:"CHAT_MESSAGE_RATE_LIMIT" default:"20"`
}

// Validate checks non-negative switch cooldowns and positive rate-limit bounds.
func (c ChatPolicyConfig) Validate() error {
	var errs []error
	if c.WorldSwitchCooldown < 0 || c.WorldSwitchCooldown > maxSwitchCooldown {
		errs = append(errs, fmt.Errorf("%w: CHAT_WORLD_SWITCH_COOLDOWN must be in [0s, %s] (got %s)", sharedcfg.ErrInvalidValue, maxSwitchCooldown, c.WorldSwitchCooldown))
	}
	errs = append(errs,
		checkIntRange("CHAT_MESSAGE_RATE_LIMIT", c.MessageRateLimit, 1, maxRateLimitMessages),
		checkDurationRange("CHAT_MESSAGE_RATE_WINDOW", c.MessageRateWindow, time.Second, maxRateLimitWindow),
	)
	return errors.Join(errs...)
}

// UpstreamClientsConfig configures synchronous mTLS gRPC clients calling
// user-admin (AuthorizationService, GroupService, GdprService) and
// chat-world-registry (ChatWorldRegistryService).
type UpstreamClientsConfig struct {
	// RequireGMMFA enforces verified MFA for managing-GM Group moderation
	// actions (nil defaults to false so local/player campaigns work without
	// mandatory GM MFA unless enabled by environment policy).
	RequireGMMFA *bool `env:"REQUIRE_GM_MFA" default:"false"`

	// ClientTLSEnabled overrides TLS client enablement for outbound gRPC calls.
	ClientTLSEnabled *bool `env:"GRPC_CLIENT_TLS_ENABLED"`

	// ClientMTLSEnabled overrides mTLS peer authentication on outbound gRPC calls.
	ClientMTLSEnabled *bool `env:"GRPC_CLIENT_MTLS_ENABLED"`

	// UserAdminTarget is the gRPC endpoint for services/user-admin
	// (for example, "user-admin.user-admin.svc:50051"). Mandatory in cloud.
	UserAdminTarget string `env:"USER_ADMIN_GRPC_TARGET"`

	// ChatWorldRegistryTarget is the gRPC endpoint for services/chat-world-registry
	// (for example, "chat-world-registry.chat.svc:50051"). Mandatory in cloud.
	ChatWorldRegistryTarget string `env:"CHAT_WORLD_REGISTRY_GRPC_TARGET"`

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

	// CallTimeout bounds synchronous outbound gRPC RPC calls (default 5s).
	CallTimeout time.Duration `env:"USER_ADMIN_CALL_TIMEOUT" default:"5s"`
}

// GMMFARequired reports whether managing-GM Group moderation requires MFA.
func (c UpstreamClientsConfig) GMMFARequired() bool {
	return c.RequireGMMFA != nil && *c.RequireGMMFA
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

// ValidateForEnvironment enforces mandatory user-admin and chat-world-registry
// gRPC connectivity in cloud environments (ADR-0002, ADR-0010, ADR-0012).
func (c UpstreamClientsConfig) ValidateForEnvironment(env sharedcfg.Environment) error {
	if !env.IsCloud() {
		return nil
	}
	var errs []error
	if strings.TrimSpace(c.UserAdminTarget) == "" {
		errs = append(errs, fmt.Errorf("%w: USER_ADMIN_GRPC_TARGET must be configured in cloud environment %q", sharedcfg.ErrMissingRequired, env))
	}
	if strings.TrimSpace(c.ChatWorldRegistryTarget) == "" {
		errs = append(errs, fmt.Errorf("%w: CHAT_WORLD_REGISTRY_GRPC_TARGET must be configured in cloud environment %q", sharedcfg.ErrMissingRequired, env))
	}
	return errors.Join(errs...)
}

// GDPRConsumerConfig configures the durable JetStream pull consumer processing
// user.gdpr.erasure.completed events and reporting Art. 19 acknowledgments back
// to user-admin (ADR-0025).
type GDPRConsumerConfig struct {
	// Enabled controls whether the NATS GDPR erasure consumer runs during serve
	// (nil defaults to true).
	Enabled *bool `env:"CHAT_GDPR_CONSUMER_ENABLED" default:"true"`

	// StreamName identifies the upstream JetStream stream (default USERS_GOVERNANCE).
	StreamName string `env:"CHAT_GDPR_STREAM_NAME" default:"USERS_GOVERNANCE"`

	// ConsumerName identifies the durable pull consumer (default chat-service-gdpr-erasure).
	ConsumerName string `env:"CHAT_GDPR_CONSUMER_NAME" default:"chat-service-gdpr-erasure"`

	// PollTimeout bounds each Fetch wait duration (default 2s).
	PollTimeout time.Duration `env:"CHAT_GDPR_POLL_TIMEOUT" default:"2s"`

	// BatchSize bounds messages fetched per JetStream pull batch (default 32).
	BatchSize int `env:"CHAT_GDPR_BATCH_SIZE" default:"32"`
}

// IsEnabled reports whether the GDPR erasure consumer is enabled (default true).
func (c GDPRConsumerConfig) IsEnabled() bool {
	return c.Enabled == nil || *c.Enabled
}

// Validate checks stream, consumer, batch, and polling timeout bounds.
func (c GDPRConsumerConfig) Validate() error {
	return errors.Join(
		checkNonBlankString("CHAT_GDPR_STREAM_NAME", c.StreamName),
		checkNonBlankString("CHAT_GDPR_CONSUMER_NAME", c.ConsumerName),
		checkIntRange("CHAT_GDPR_BATCH_SIZE", c.BatchSize, 1, maxGDPRConsumerBatch),
		checkPositiveDuration("CHAT_GDPR_POLL_TIMEOUT", c.PollTimeout),
	)
}

// Config is the complete typed runtime configuration loaded by `chat-service serve`.
type Config struct {
	// Service identifies service name, namespace, and deployment environment.
	Service sharedcfg.ServiceInfo

	// Server configures gRPC/admin listeners and cloud PQ Hybrid mTLS.
	Server sharedcfg.ServerConfig

	// Postgres configures PostgreSQL 19+ runtime connectivity (chat_service_app).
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

	// Outbox configures the multi-stream transactional outbox relay.
	Outbox OutboxConfig

	// ChatPolicy configures anti-hopping cooldowns and per-user rate limits.
	ChatPolicy ChatPolicyConfig

	// Upstreams configures synchronous user-admin and chat-world-registry clients.
	Upstreams UpstreamClientsConfig

	// GDPRConsumer configures the durable USERS_GOVERNANCE Art. 17/19 consumer.
	GDPRConsumer GDPRConsumerConfig
}

// MigrateConfig is the least-privilege configuration subset required by
// `chat-service migrate` to verify PostgreSQL 19+ baseline, chat.* schema
// tables, and active chat.encryption_keys unwrapping under CHAT_KEK_FILE.
type MigrateConfig struct {
	// Service identifies service name, namespace, and deployment environment.
	Service sharedcfg.ServiceInfo

	// Postgres configures PostgreSQL 19+ connectivity.
	Postgres sharedcfg.PostgresConfig

	// Encryption configures CHAT_KEK_FILE for verifying chat.encryption_keys.
	Encryption sharedcfg.EncryptionConfig `envPrefix:"CHAT_"`

	// Log configures structured libs/logging output.
	Log sharedcfg.LogConfig
}

// Load populates and validates [Config] from process environment variables and
// paired *_FILE secret mounts using libs/config.
func Load(ctx context.Context, opts ...sharedcfg.Option) (Config, error) {
	return sharedcfg.LoadWithOptions[Config](ctx, opts...)
}

// LoadMigrate populates and validates [MigrateConfig] for `chat-service migrate`.
func LoadMigrate(ctx context.Context, opts ...sharedcfg.Option) (MigrateConfig, error) {
	return sharedcfg.LoadWithOptions[MigrateConfig](ctx, opts...)
}

func checkPositiveDuration(field string, val time.Duration) error {
	if val <= 0 {
		return fmt.Errorf("%w: %s must be > 0 (got %s)", sharedcfg.ErrInvalidValue, field, val)
	}
	return nil
}

func checkDurationRange(field string, val, minVal, maxVal time.Duration) error {
	if val < minVal || val > maxVal {
		return fmt.Errorf("%w: %s must be in [%s, %s] (got %s)", sharedcfg.ErrInvalidValue, field, minVal, maxVal, val)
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
