// SPDX-License-Identifier: BSD-3-Clause

package config

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
)

const (
	// DefaultOutboxStreamName is the NATS JetStream stream publishing
	// non-PII character lifecycle, attribute ledger, and simulation events
	// (deploy/local/nats/streams/simulation-lifecycle.json).
	DefaultOutboxStreamName = "SIMULATION_LIFECYCLE"

	// DefaultDesireReferenceCurvesFile is the canonical filename for ADR-0020
	// Desire Points biological recovery curves inside RefDataConfig.Dir.
	DefaultDesireReferenceCurvesFile = "desire_reference_curves.sqlite"

	// DefaultMammaryReferenceCurvesFile is the canonical filename for ADR-0021
	// clinical female mammary appearance and mastalgia curves inside
	// RefDataConfig.Dir.
	DefaultMammaryReferenceCurvesFile = "mammary_reference_curves.sqlite"

	// DefaultRefDataManifestFile is the canonical ML-DSA-65 signed dataset
	// manifest filename inside RefDataConfig.Dir.
	DefaultRefDataManifestFile = "manifest.json"

	// DefaultGDPRStreamName is the NATS JetStream stream publishing user-admin
	// GDPR Art. 17 completion events consumed by character-registry (ADR-0025).
	DefaultGDPRStreamName = "USERS_GOVERNANCE"

	// DefaultGDPRConsumerName is the durable pull consumer name for GDPR erasure
	// Art. 19 acknowledgments in character-registry.
	DefaultGDPRConsumerName = "character-registry-gdpr-erasure"

	maxOutboxBatchSize   = 1000
	maxPublishTimeout    = 60 * time.Second
	maxCallTimeout       = 60 * time.Second
	maxGDPRConsumerBatch = 500
	maxTransferSweepPoll = 24 * time.Hour
	maxPendingRequests   = 500
	maxDeclineCooldown   = 7 * 24 * time.Hour
)

// RefDataConfig locates and governs cryptographic verification of the read-only
// ML-DSA-65 + SHA-384 signed biological reference SQLite datasets
// (desire_reference_curves.sqlite and mammary_reference_curves.sqlite) loaded
// with ?mode=ro&immutable=1 via pure-Go modernc.org/sqlite (ADR-0020,
// ADR-0021, ADR-0024).
type RefDataConfig struct {
	// Dir optionally points to the directory containing manifest.json,
	// desire_reference_curves.sqlite, and mammary_reference_curves.sqlite
	// (for example, "/etc/princesspink/refdata" or "data/refdata").
	Dir string `env:"REFDATA_DIR"`

	// ManifestPath explicitly overrides the signed manifest.json path when
	// artifacts are mounted individually.
	ManifestPath string `env:"REFDATA_MANIFEST_PATH"`

	// DesireCurvesPath explicitly overrides desire_reference_curves.sqlite.
	DesireCurvesPath string `env:"DESIRE_REFERENCE_CURVES_PATH"`

	// MammaryCurvesPath explicitly overrides mammary_reference_curves.sqlite.
	MammaryCurvesPath string `env:"MAMMARY_REFERENCE_CURVES_PATH"`

	// VerifyOnStartup controls whether serve fails fast unless both reference
	// SQLite datasets pass ML-DSA-65 + SHA-384 verification (nil defaults to true).
	VerifyOnStartup *bool `env:"REFDATA_VERIFY_ON_STARTUP" default:"true"`
}

// ShouldVerifyOnStartup reports whether startup cryptographic verification of
// reference SQLite datasets is enabled (default true).
func (c RefDataConfig) ShouldVerifyOnStartup() bool {
	return c.VerifyOnStartup == nil || *c.VerifyOnStartup
}

// ResolvedPaths resolves the effective filesystem paths for manifest.json,
// desire_reference_curves.sqlite, and mammary_reference_curves.sqlite by
// combining explicit overrides with Dir defaults.
func (c RefDataConfig) ResolvedPaths() (manifestPath, desirePath, mammaryPath string) {
	dir := strings.TrimSpace(c.Dir)
	manifestPath = strings.TrimSpace(c.ManifestPath)
	desirePath = strings.TrimSpace(c.DesireCurvesPath)
	mammaryPath = strings.TrimSpace(c.MammaryCurvesPath)

	if dir != "" {
		if manifestPath == "" {
			manifestPath = filepath.Join(dir, DefaultRefDataManifestFile)
		}
		if desirePath == "" {
			desirePath = filepath.Join(dir, DefaultDesireReferenceCurvesFile)
		}
		if mammaryPath == "" {
			mammaryPath = filepath.Join(dir, DefaultMammaryReferenceCurvesFile)
		}
	}
	return manifestPath, desirePath, mammaryPath
}

// Configured reports whether any reference dataset directory or explicit SQLite
// path is configured.
func (c RefDataConfig) Configured() bool {
	manifestPath, desirePath, mammaryPath := c.ResolvedPaths()
	return manifestPath != "" || desirePath != "" || mammaryPath != ""
}

// Validate enforces path hygiene and complete three-file pairing whenever
// reference SQLite datasets are configured.
func (c RefDataConfig) Validate() error {
	var errs []error
	for name, val := range map[string]string{
		"REFDATA_DIR":                   c.Dir,
		"REFDATA_MANIFEST_PATH":         c.ManifestPath,
		"DESIRE_REFERENCE_CURVES_PATH":  c.DesireCurvesPath,
		"MAMMARY_REFERENCE_CURVES_PATH": c.MammaryCurvesPath,
	} {
		if strings.ContainsRune(val, 0) {
			errs = append(errs, fmt.Errorf("%w: %s must not contain NUL bytes", sharedcfg.ErrInvalidValue, name))
		}
	}

	manifestPath, desirePath, mammaryPath := c.ResolvedPaths()
	if c.Configured() {
		if manifestPath == "" {
			errs = append(errs, fmt.Errorf("%w: REFDATA_MANIFEST_PATH (or REFDATA_DIR) is required when reference datasets are configured", sharedcfg.ErrMissingRequired))
		}
		if desirePath == "" {
			errs = append(errs, fmt.Errorf("%w: DESIRE_REFERENCE_CURVES_PATH (or REFDATA_DIR) is required when reference datasets are configured", sharedcfg.ErrMissingRequired))
		}
		if mammaryPath == "" {
			errs = append(errs, fmt.Errorf("%w: MAMMARY_REFERENCE_CURVES_PATH (or REFDATA_DIR) is required when reference datasets are configured", sharedcfg.ErrMissingRequired))
		}
	}

	return errors.Join(errs...)
}

// ValidateForEnvironment enforces mandatory signed read-only reference SQLite
// paths and startup ML-DSA-65 verification in cloud environments (dev, staging,
// prod; ADR-0020, ADR-0021, ADR-0024).
func (c RefDataConfig) ValidateForEnvironment(env sharedcfg.Environment) error {
	if !env.IsCloud() {
		return nil
	}
	var errs []error
	if !c.Configured() {
		errs = append(errs, fmt.Errorf("%w: REFDATA_DIR or explicit signed SQLite dataset paths must be configured in cloud environment %q", sharedcfg.ErrMissingRequired, env))
	}
	if !c.ShouldVerifyOnStartup() {
		errs = append(errs, fmt.Errorf("%w: REFDATA_VERIFY_ON_STARTUP must be true in cloud environment %q (ADR-0024)", sharedcfg.ErrInsecureCloudConfig, env))
	}
	return errors.Join(errs...)
}

// OutboxConfig configures character-registry's transactional outbox relay
// publishing non-PII EventEnvelope messages onto SIMULATION_LIFECYCLE.
type OutboxConfig struct {
	// StreamName names the target NATS JetStream stream (default SIMULATION_LIFECYCLE).
	StreamName string `env:"OUTBOX_STREAM_NAME" default:"SIMULATION_LIFECYCLE"`

	// PollInterval controls how frequently unpublished
	// character_registry.outbox_events rows are polled when idle (default 500ms).
	PollInterval time.Duration `env:"OUTBOX_POLL_INTERVAL" default:"500ms"`

	// PublishTimeout bounds each individual NATS JetStream publish call (default 5s).
	PublishTimeout time.Duration `env:"OUTBOX_PUBLISH_TIMEOUT" default:"5s"`

	// BatchSize caps how many unpublished outbox rows are claimed per poll
	// cycle (default 100; max 1000).
	BatchSize int `env:"OUTBOX_BATCH_SIZE" default:"100"`
}

// Validate checks positive timing bounds, batch limits, and stream name presence.
func (c OutboxConfig) Validate() error {
	return errors.Join(
		checkPositiveDuration("OUTBOX_POLL_INTERVAL", c.PollInterval),
		checkDurationRange("OUTBOX_PUBLISH_TIMEOUT", c.PublishTimeout, time.Nanosecond, maxPublishTimeout),
		checkIntRange("OUTBOX_BATCH_SIZE", c.BatchSize, 1, maxOutboxBatchSize),
		checkNonBlankString("OUTBOX_STREAM_NAME", c.StreamName),
	)
}

// Config is the complete typed runtime configuration loaded by
// `character-registry serve`.
type Config struct {
	// Service identifies service name, namespace, and deployment environment.
	Service sharedcfg.ServiceInfo

	// Server configures gRPC/admin listeners and cloud PQ Hybrid mTLS.
	Server sharedcfg.ServerConfig

	// Postgres configures PostgreSQL 19+ runtime connectivity (character_registry_app).
	Postgres sharedcfg.PostgresConfig

	// Encryption configures character-registry's isolated PostgreSQL Root KEK
	// (CHARACTER_REGISTRY_KEK_FILE), AEAD cipher, and PQ TLS enforcement (ADR-0024).
	Encryption sharedcfg.EncryptionConfig `envPrefix:"CHARACTER_REGISTRY_"`

	// GametesEncryption configures the isolated SQLite gamete artifact Root KEK
	// (SQLITE_GAMETES_KEK_FILE) for HPKE ML-KEM-1024+P-384 wrapping of
	// per-female egg reserves and per-ejaculation cohorts (ADR-0024).
	GametesEncryption sharedcfg.EncryptionConfig `envPrefix:"SQLITE_GAMETES_"`

	// NATS configures NATS JetStream connectivity and cloud PQ Hybrid mTLS.
	NATS sharedcfg.NATSConfig

	// Telemetry configures OpenTelemetry OTLP/gRPC tracing and Prometheus /metrics.
	Telemetry sharedcfg.TelemetryConfig

	// Log configures structured libs/logging output.
	Log sharedcfg.LogConfig

	// EcoMode configures Eco Modus graceful drain parameters.
	EcoMode sharedcfg.EcoModeConfig

	// RefData locates and verifies read-only biological reference SQLite datasets.
	RefData RefDataConfig

	// Outbox configures the transactional SIMULATION_LIFECYCLE outbox relay.
	Outbox OutboxConfig

	// Upstreams configures authenticated mTLS gRPC connections to user-admin
	// for synchronous RBAC, Group simulation_config lookup, and GDPR Art. 19
	// erasure acknowledgments (ADR-0010, ADR-0012, ADR-0024, ADR-0025).
	Upstreams UpstreamClientsConfig

	// GDPRConsumer configures the durable NATS JetStream consumer handling
	// user.gdpr.erasure.completed events on USERS_GOVERNANCE (ADR-0025).
	GDPRConsumer GDPRConsumerConfig

	// GovernanceConsumer configures the durable NATS JetStream consumer
	// handling group.archived, user.banned, and user.gdpr.processing_restricted
	// reconciliation on USERS_GOVERNANCE (Concept §2.11).
	GovernanceConsumer GovernanceConsumerConfig

	// TransferPolicy configures bounded REQUEST transfer quotas, cooldowns, and
	// while-awake overdue expiry sweeping (Concept §2.11).
	TransferPolicy TransferPolicyConfig
}

// UpstreamClientsConfig configures mTLS gRPC calls from character-registry to
// user-admin and chat-service (ADR-0010, ADR-0012, ADR-0024).
type UpstreamClientsConfig struct {
	// UserAdminTarget is the host:port of user-admin's internal gRPC endpoint.
	UserAdminTarget string `env:"USER_ADMIN_GRPC_TARGET"`

	// ChatServiceTarget is the host:port of chat-service's internal gRPC
	// endpoint for synchronous CheckUsersBlocked verification on REQUEST transfers.
	ChatServiceTarget string `env:"CHAT_SERVICE_GRPC_TARGET"`

	// RequireGMMFA enforces verified MFA for GAME_MASTER supervisory actions
	// when delegating synchronous checks to user-admin.
	RequireGMMFA *bool `env:"REQUIRE_GM_MFA" default:"false"`

	// ClientTLSEnabled overrides client TLS transport for upstream calls
	// (defaults to true in cloud environments).
	ClientTLSEnabled *bool `env:"GRPC_CLIENT_TLS_ENABLED"`

	// ClientMTLSEnabled overrides client mutual TLS authentication (defaults to
	// true in cloud environments).
	ClientMTLSEnabled *bool `env:"GRPC_CLIENT_MTLS_ENABLED"`

	// ClientTLSMinVersion sets minimum TLS protocol version ("1.3" enforced in cloud).
	ClientTLSMinVersion string `env:"GRPC_CLIENT_TLS_MIN_VERSION"`

	// ClientTLSCertFile is the PEM client certificate path for mTLS.
	ClientTLSCertFile string `env:"GRPC_CLIENT_TLS_CERT_FILE"`

	// ClientTLSKeyFile is the PEM client private key path for mTLS.
	ClientTLSKeyFile string `env:"GRPC_CLIENT_TLS_KEY_FILE"`

	// ClientTLSCAFile is the PEM root CA certificate path verifying user-admin.
	ClientTLSCAFile string `env:"GRPC_CLIENT_TLS_CA_FILE"`

	// ClientTLSServerName optionally overrides the TLS ServerName for SAN verification.
	ClientTLSServerName string `env:"GRPC_CLIENT_TLS_SERVER_NAME"`

	// CallTimeout bounds individual outbound user-admin gRPC calls (default 5s).
	CallTimeout time.Duration `env:"USER_ADMIN_CALL_TIMEOUT" default:"5s"`

	// ChatCallTimeout bounds individual outbound chat-service CheckUsersBlocked calls (default 5s).
	ChatCallTimeout time.Duration `env:"CHAT_SERVICE_CALL_TIMEOUT" default:"5s"`
}

// RequireGMMFABool reports whether GM MFA enforcement is enabled.
func (c UpstreamClientsConfig) RequireGMMFABool() bool {
	return c.RequireGMMFA != nil && *c.RequireGMMFA
}

// Validate verifies bounded upstream timeouts and clean TLS credential pairing.
func (c UpstreamClientsConfig) Validate() error {
	var errs []error
	if err := checkDurationRange("USER_ADMIN_CALL_TIMEOUT", c.CallTimeout, time.Nanosecond, maxCallTimeout); err != nil {
		errs = append(errs, err)
	}
	if c.ChatCallTimeout != 0 {
		if err := checkDurationRange("CHAT_SERVICE_CALL_TIMEOUT", c.ChatCallTimeout, time.Nanosecond, maxCallTimeout); err != nil {
			errs = append(errs, err)
		}
	}
	if strings.ContainsRune(c.UserAdminTarget, 0) {
		errs = append(errs, fmt.Errorf("%w: USER_ADMIN_GRPC_TARGET must not contain NUL bytes", sharedcfg.ErrInvalidValue))
	}
	if strings.ContainsRune(c.ChatServiceTarget, 0) {
		errs = append(errs, fmt.Errorf("%w: CHAT_SERVICE_GRPC_TARGET must not contain NUL bytes", sharedcfg.ErrInvalidValue))
	}
	hasCert := strings.TrimSpace(c.ClientTLSCertFile) != ""
	hasKey := strings.TrimSpace(c.ClientTLSKeyFile) != ""
	if hasCert != hasKey {
		errs = append(errs, fmt.Errorf("%w: GRPC_CLIENT_TLS_CERT_FILE and GRPC_CLIENT_TLS_KEY_FILE must both be set when enabling mTLS client certs", sharedcfg.ErrInvalidValue))
	}
	return errors.Join(errs...)
}

// ValidateForEnvironment enforces mandatory user-admin and chat-service targets
// and mTLS transport security in cloud environments (dev, staging, prod).
func (c UpstreamClientsConfig) ValidateForEnvironment(env sharedcfg.Environment) error {
	if !env.IsCloud() {
		return nil
	}
	var errs []error
	if strings.TrimSpace(c.UserAdminTarget) == "" {
		errs = append(errs, fmt.Errorf("%w: USER_ADMIN_GRPC_TARGET is required in cloud environment %q", sharedcfg.ErrMissingRequired, env))
	}
	if strings.TrimSpace(c.ChatServiceTarget) == "" {
		errs = append(errs, fmt.Errorf("%w: CHAT_SERVICE_GRPC_TARGET is required in cloud environment %q", sharedcfg.ErrMissingRequired, env))
	}
	if c.ClientTLSEnabled != nil && !*c.ClientTLSEnabled {
		errs = append(errs, fmt.Errorf("%w: GRPC_CLIENT_TLS_ENABLED cannot be false in cloud environment %q (ADR-0012)", sharedcfg.ErrInsecureCloudConfig, env))
	}
	if c.ClientMTLSEnabled != nil && !*c.ClientMTLSEnabled {
		errs = append(errs, fmt.Errorf("%w: GRPC_CLIENT_MTLS_ENABLED cannot be false in cloud environment %q (ADR-0012)", sharedcfg.ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.ClientTLSMinVersion) != "" && strings.TrimSpace(c.ClientTLSMinVersion) != "1.3" {
		errs = append(errs, fmt.Errorf("%w: GRPC_CLIENT_TLS_MIN_VERSION must be 1.3 in cloud environment %q", sharedcfg.ErrInsecureCloudConfig, env))
	}
	return errors.Join(errs...)
}

// GDPRConsumerConfig configures character-registry's durable JetStream pull
// consumer reacting to user.gdpr.erasure.completed events (ADR-0025).
type GDPRConsumerConfig struct {
	// Enabled toggles starting the background GDPR erasure consumer (default true).
	Enabled *bool `env:"CHARACTER_REGISTRY_GDPR_CONSUMER_ENABLED" default:"true"`

	// StreamName names the JetStream stream publishing user governance events
	// (default USERS_GOVERNANCE).
	StreamName string `env:"CHARACTER_REGISTRY_GDPR_STREAM_NAME" default:"USERS_GOVERNANCE"`

	// ConsumerName names the durable JetStream pull consumer
	// (default character-registry-gdpr-erasure).
	ConsumerName string `env:"CHARACTER_REGISTRY_GDPR_CONSUMER_NAME" default:"character-registry-gdpr-erasure"`

	// PollTimeout bounds each Fetch batch wait interval (default 2s).
	PollTimeout time.Duration `env:"CHARACTER_REGISTRY_GDPR_POLL_TIMEOUT" default:"2s"`

	// BatchSize caps how many erasure events are fetched per cycle (default 32).
	BatchSize int `env:"CHARACTER_REGISTRY_GDPR_BATCH_SIZE" default:"32"`
}

// IsEnabled reports whether the durable GDPR consumer should start.
func (c GDPRConsumerConfig) IsEnabled() bool {
	return c.Enabled == nil || *c.Enabled
}

// Validate checks positive timeouts, stream/consumer names, and batch limits.
func (c GDPRConsumerConfig) Validate() error {
	return errors.Join(
		checkNonBlankString("CHARACTER_REGISTRY_GDPR_STREAM_NAME", c.StreamName),
		checkNonBlankString("CHARACTER_REGISTRY_GDPR_CONSUMER_NAME", c.ConsumerName),
		checkDurationRange("CHARACTER_REGISTRY_GDPR_POLL_TIMEOUT", c.PollTimeout, time.Nanosecond, maxCallTimeout),
		checkIntRange("CHARACTER_REGISTRY_GDPR_BATCH_SIZE", c.BatchSize, 1, maxGDPRConsumerBatch),
	)
}

// GovernanceConsumerConfig configures character-registry's durable JetStream
// pull consumer reconciling group.archived, user.banned, and
// user.gdpr.processing_restricted events from USERS_GOVERNANCE (Concept §2.11).
type GovernanceConsumerConfig struct {
	// Enabled toggles starting the background governance consumer (default true).
	Enabled *bool `env:"CHARACTER_REGISTRY_GOVERNANCE_CONSUMER_ENABLED" default:"true"`

	// StreamName names the JetStream stream publishing governance events
	// (default USERS_GOVERNANCE).
	StreamName string `env:"CHARACTER_REGISTRY_GOVERNANCE_STREAM_NAME" default:"USERS_GOVERNANCE"`

	// ConsumerName names the durable JetStream pull consumer
	// (default character-registry-governance).
	ConsumerName string `env:"CHARACTER_REGISTRY_GOVERNANCE_CONSUMER_NAME" default:"character-registry-governance"`

	// PollTimeout bounds each Fetch batch wait interval (default 2s).
	PollTimeout time.Duration `env:"CHARACTER_REGISTRY_GOVERNANCE_POLL_TIMEOUT" default:"2s"`

	// BatchSize caps how many governance events are fetched per cycle (default 32).
	BatchSize int `env:"CHARACTER_REGISTRY_GOVERNANCE_BATCH_SIZE" default:"32"`
}

// IsEnabled reports whether the durable governance consumer should start.
func (c GovernanceConsumerConfig) IsEnabled() bool {
	return c.Enabled == nil || *c.Enabled
}

// Validate checks positive timeouts, stream/consumer names, and batch limits.
func (c GovernanceConsumerConfig) Validate() error {
	return errors.Join(
		checkNonBlankString("CHARACTER_REGISTRY_GOVERNANCE_STREAM_NAME", c.StreamName),
		checkNonBlankString("CHARACTER_REGISTRY_GOVERNANCE_CONSUMER_NAME", c.ConsumerName),
		checkDurationRange("CHARACTER_REGISTRY_GOVERNANCE_POLL_TIMEOUT", c.PollTimeout, time.Nanosecond, maxCallTimeout),
		checkIntRange("CHARACTER_REGISTRY_GOVERNANCE_BATCH_SIZE", c.BatchSize, 1, maxGDPRConsumerBatch),
	)
}

// TransferPolicyConfig configures REQUEST transfer quotas, post-decline
// cooldowns, and periodic while-awake overdue expiry sweeping (Concept §2.11).
type TransferPolicyConfig struct {
	// MaxPendingRequestsPerUser caps open PENDING REQUEST offers initiated by one Player.
	MaxPendingRequestsPerUser int `env:"CHARACTER_REGISTRY_TRANSFER_MAX_PENDING_REQUESTS" default:"25"`

	// PostDeclineCooldown enforces a cooldown before re-requesting the same character after DECLINED.
	PostDeclineCooldown time.Duration `env:"CHARACTER_REGISTRY_TRANSFER_DECLINE_COOLDOWN" default:"0s"`

	// SweeperEnabled toggles the while-awake periodic expiry sweeper (complementing lazy RPC expiry).
	SweeperEnabled *bool `env:"CHARACTER_REGISTRY_TRANSFER_SWEEPER_ENABLED" default:"true"`

	// SweepInterval sets the polling interval for the while-awake expiry sweeper (default 1m).
	SweepInterval time.Duration `env:"CHARACTER_REGISTRY_TRANSFER_SWEEP_INTERVAL" default:"1m"`

	// SweepBatchSize caps overdue rows transitioned per sweep iteration (default 50).
	SweepBatchSize int `env:"CHARACTER_REGISTRY_TRANSFER_SWEEP_BATCH_SIZE" default:"50"`
}

// IsSweeperEnabled reports whether the periodic while-awake transfer expiry sweeper is enabled.
func (c TransferPolicyConfig) IsSweeperEnabled() bool {
	return c.SweeperEnabled == nil || *c.SweeperEnabled
}

// Validate checks bounded quotas, cooldown durations, and sweep parameters.
func (c TransferPolicyConfig) Validate() error {
	return errors.Join(
		checkIntRange("CHARACTER_REGISTRY_TRANSFER_MAX_PENDING_REQUESTS", c.MaxPendingRequestsPerUser, 1, maxPendingRequests),
		checkDurationRange("CHARACTER_REGISTRY_TRANSFER_DECLINE_COOLDOWN", c.PostDeclineCooldown, 0, maxDeclineCooldown),
		checkDurationRange("CHARACTER_REGISTRY_TRANSFER_SWEEP_INTERVAL", c.SweepInterval, time.Millisecond, maxTransferSweepPoll),
		checkIntRange("CHARACTER_REGISTRY_TRANSFER_SWEEP_BATCH_SIZE", c.SweepBatchSize, 1, maxOutboxBatchSize),
	)
}

// Validate enforces cross-field security invariants across Config, including
// strict cryptographic independence between CHARACTER_REGISTRY_KEK_FILE and
// SQLITE_GAMETES_KEK_FILE (ADR-0024).
func (c Config) Validate() error {
	return validateDistinctKEKs(c.Encryption, c.GametesEncryption)
}

// MigrateConfig is the least-privilege configuration subset required by the
// ephemeral `character-registry migrate` Job (ADR-0017), mounting strictly
// PostgreSQL migrator credentials, dual isolated KEKs, and optional refdata
// verification paths without requiring gRPC server or NATS credentials.
type MigrateConfig struct {
	// Service identifies service name, namespace, and deployment environment.
	Service sharedcfg.ServiceInfo

	// Postgres configures PostgreSQL 19+ migrator connectivity.
	Postgres sharedcfg.PostgresConfig

	// Encryption configures CHARACTER_REGISTRY_KEK_FILE for
	// character_registry.encryption_keys initialization.
	Encryption sharedcfg.EncryptionConfig `envPrefix:"CHARACTER_REGISTRY_"`

	// GametesEncryption configures SQLITE_GAMETES_KEK_FILE validation during
	// environment verification.
	GametesEncryption sharedcfg.EncryptionConfig `envPrefix:"SQLITE_GAMETES_"`

	// RefData optionally verifies reference SQLite curves during migrate.
	RefData RefDataConfig

	// Log configures structured libs/logging output.
	Log sharedcfg.LogConfig
}

// Validate enforces strict cryptographic independence between
// CHARACTER_REGISTRY_KEK_FILE and SQLITE_GAMETES_KEK_FILE (ADR-0024).
func (c MigrateConfig) Validate() error {
	return validateDistinctKEKs(c.Encryption, c.GametesEncryption)
}

// Load populates and validates [Config] from process environment variables and
// paired *_FILE secret mounts using libs/config.
func Load(ctx context.Context, opts ...sharedcfg.Option) (Config, error) {
	return sharedcfg.LoadWithOptions[Config](ctx, opts...)
}

// LoadMigrate populates and validates [MigrateConfig] for
// `character-registry migrate`.
func LoadMigrate(ctx context.Context, opts ...sharedcfg.Option) (MigrateConfig, error) {
	return sharedcfg.LoadWithOptions[MigrateConfig](ctx, opts...)
}

func validateDistinctKEKs(registryEnc, gametesEnc sharedcfg.EncryptionConfig) error {
	regRaw := strings.TrimSpace(registryEnc.KEK.Expose())
	gamRaw := strings.TrimSpace(gametesEnc.KEK.Expose())
	if regRaw != "" && gamRaw != "" && subtle.ConstantTimeCompare([]byte(regRaw), []byte(gamRaw)) == 1 {
		return fmt.Errorf("%w: SQLITE_GAMETES_KEK must be cryptographically independent from CHARACTER_REGISTRY_KEK (ADR-0024)", sharedcfg.ErrInvalidValue)
	}
	return nil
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
