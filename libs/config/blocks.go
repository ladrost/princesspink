// SPDX-License-Identifier: BSD-3-Clause

package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	minTCPPort = 1
	maxTCPPort = 65535

	tlsVersion12 = "1.2"
	tlsVersion13 = "1.3"
)

// ServiceInfo captures the core runtime identity of a PrincessPink microservice
// (ADR-0003, ADR-0004, ADR-0006).
type ServiceInfo struct {
	// Name is the canonical microservice name (for example, "user-admin" or
	// "sim-gamete-surface").
	Name string `env:"SERVICE_NAME" required:"true"`

	// Namespace is the Kubernetes namespace and private subnet domain (for
	// example, "user-admin", "character-sheet", "simulation", "statistics", or
	// "sysadmin").
	Namespace string `env:"SERVICE_NAMESPACE" default:"default"`

	// Environment is the deployment tier (local, dev, staging, or prod).
	Environment Environment `env:"ENVIRONMENT" default:"local"`

	// InstanceID optionally identifies the pod or host instance for OTel
	// service.instance.id correlation.
	InstanceID string `env:"SERVICE_INSTANCE_ID"`
}

// Validate checks environment-independent [ServiceInfo] invariants.
func (c ServiceInfo) Validate() error {
	var errs []error
	trimmedName := strings.TrimSpace(c.Name)
	if trimmedName == "" {
		errs = append(errs, fmt.Errorf("%w: SERVICE_NAME must not be empty", ErrMissingRequired))
	} else if strings.ContainsAny(trimmedName, " \t\r\n") {
		errs = append(errs, fmt.Errorf("%w: SERVICE_NAME %q must not contain whitespace", ErrInvalidValue, c.Name))
	}
	if !c.Environment.IsValid() {
		errs = append(errs, fmt.Errorf("%w: ENVIRONMENT %q must be one of local, dev, staging, prod", ErrInvalidValue, string(c.Environment)))
	}
	if strings.TrimSpace(c.Namespace) == "" {
		errs = append(errs, fmt.Errorf("%w: SERVICE_NAMESPACE must not be empty", ErrInvalidValue))
	}
	return errors.Join(errs...)
}

// ServerConfig defines shared HTTP, gRPC, and internal admin listener bindings,
// timeouts, and TLS 1.3 / mTLS transport settings (ADR-0004, ADR-0005,
// ADR-0006, ADR-0012).
type ServerConfig struct {
	// Host is the network interface address to bind (default "0.0.0.0").
	Host string `env:"SERVER_HOST" default:"0.0.0.0"`

	// TLSMinVersion sets the minimum TLS protocol version ("1.2" or "1.3";
	// mandatory "1.3" in cloud).
	TLSMinVersion string `env:"SERVER_TLS_MIN_VERSION" default:"1.3"`

	// TLSCertFile is the path to the PEM-encoded X.509 server certificate.
	TLSCertFile string `env:"SERVER_TLS_CERT_FILE"`

	// TLSKeyFile is the path to the PEM-encoded private key matching TLSCertFile.
	TLSKeyFile string `env:"SERVER_TLS_KEY_FILE"`

	// TLSCAFile is the path to the PEM-encoded CA bundle used to verify mTLS peers.
	TLSCAFile string `env:"SERVER_TLS_CA_FILE"`

	// TLSRequirePQ enforces Post-Quantum Hybrid TLS 1.3 key exchange
	// (TLS_PQ_REQUIRED; nil defaults to true; mandatory true in dev, staging,
	// and prod per ADR-0024).
	TLSRequirePQ *bool `env:"TLS_PQ_REQUIRED" default:"true"`

	// HTTPPort is the TCP port for HTTP/Gin listeners (default 8080).
	HTTPPort int `env:"SERVER_HTTP_PORT" default:"8080"`

	// GRPCPort is the TCP port for internal gRPC listeners (default 50051).
	GRPCPort int `env:"SERVER_GRPC_PORT" default:"50051"`

	// AdminPort is the internal-only management port serving /healthz, /readyz,
	// and /metrics (default 9090; never exposed on public ingress).
	AdminPort int `env:"SERVER_ADMIN_PORT" default:"9090"`

	// ReadTimeout bounds total request read time on HTTP servers.
	ReadTimeout time.Duration `env:"SERVER_READ_TIMEOUT" default:"15s"`

	// ReadHeaderTimeout bounds request header read time to mitigate Slowloris attacks.
	ReadHeaderTimeout time.Duration `env:"SERVER_READ_HEADER_TIMEOUT" default:"5s"`

	// WriteTimeout bounds HTTP response write time.
	WriteTimeout time.Duration `env:"SERVER_WRITE_TIMEOUT" default:"30s"`

	// IdleTimeout bounds keep-alive idle connection duration.
	IdleTimeout time.Duration `env:"SERVER_IDLE_TIMEOUT" default:"60s"`

	// ShutdownTimeout bounds graceful listener drain on SIGTERM (ADR-0018).
	ShutdownTimeout time.Duration `env:"SERVER_SHUTDOWN_TIMEOUT" default:"45s"`

	// TLSEnabled enables TLS termination on service listeners (mandatory true in cloud).
	TLSEnabled bool `env:"SERVER_TLS_ENABLED" default:"false"`

	// MTLSEnabled requires verified client certificates (mandatory true in cloud).
	MTLSEnabled bool `env:"SERVER_MTLS_ENABLED" default:"false"`

	// TLSInsecureSkipVerify disables certificate verification when true
	// (strictly forbidden in dev, staging, and prod).
	TLSInsecureSkipVerify bool `env:"SERVER_TLS_INSECURE_SKIP_VERIFY" default:"false"`

	// TLSAllowPureMLKEM1024 optionally enables pure FIPS 203 tls.MLKEM1024
	// alongside hybrid post-quantum key exchanges for internal AKS mTLS links
	// (ADR-0024).
	TLSAllowPureMLKEM1024 bool `env:"TLS_ALLOW_PURE_MLKEM1024" default:"false"`
}

// TLSRequirePQEnabled reports whether Post-Quantum Hybrid TLS 1.3 key exchange
// is required for this server configuration (defaulting to true when unset).
func (c ServerConfig) TLSRequirePQEnabled() bool {
	return c.TLSRequirePQ == nil || *c.TLSRequirePQ
}

// TLSFileOptions constructs a [TLSFileOptions] value populated from c for
// [BuildServerTLSConfig].
func (c ServerConfig) TLSFileOptions() TLSFileOptions {
	return TLSFileOptions{
		MTLSEnabled:        c.MTLSEnabled,
		MinVersion:         c.TLSMinVersion,
		CertFile:           c.TLSCertFile,
		KeyFile:            c.TLSKeyFile,
		CAFile:             c.TLSCAFile,
		InsecureSkipVerify: c.TLSInsecureSkipVerify,
		RequirePQ:          c.TLSRequirePQ,
		AllowPureMLKEM1024: c.TLSAllowPureMLKEM1024,
	}
}

// HTTPAddr returns the host:port address for the HTTP listener.
func (c ServerConfig) HTTPAddr() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.HTTPPort))
}

// GRPCAddr returns the host:port address for the gRPC listener.
func (c ServerConfig) GRPCAddr() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.GRPCPort))
}

// AdminAddr returns the host:port address for the internal admin listener.
func (c ServerConfig) AdminAddr() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.AdminPort))
}

// Validate checks port ranges, positive timeouts, and TLS flag consistency.
func (c ServerConfig) Validate() error {
	var errs []error
	if err := validatePort("SERVER_HTTP_PORT", c.HTTPPort); err != nil {
		errs = append(errs, err)
	}
	if err := validatePort("SERVER_GRPC_PORT", c.GRPCPort); err != nil {
		errs = append(errs, err)
	}
	if err := validatePort("SERVER_ADMIN_PORT", c.AdminPort); err != nil {
		errs = append(errs, err)
	}
	if err := validatePositiveDuration("SERVER_READ_TIMEOUT", c.ReadTimeout); err != nil {
		errs = append(errs, err)
	}
	if err := validatePositiveDuration("SERVER_READ_HEADER_TIMEOUT", c.ReadHeaderTimeout); err != nil {
		errs = append(errs, err)
	}
	if err := validatePositiveDuration("SERVER_WRITE_TIMEOUT", c.WriteTimeout); err != nil {
		errs = append(errs, err)
	}
	if err := validatePositiveDuration("SERVER_IDLE_TIMEOUT", c.IdleTimeout); err != nil {
		errs = append(errs, err)
	}
	if err := validatePositiveDuration("SERVER_SHUTDOWN_TIMEOUT", c.ShutdownTimeout); err != nil {
		errs = append(errs, err)
	}
	if err := validateTLSVersionSyntax("SERVER_TLS_MIN_VERSION", c.TLSMinVersion); err != nil {
		errs = append(errs, err)
	}
	if c.TLSEnabled {
		if strings.TrimSpace(c.TLSCertFile) == "" {
			errs = append(errs, fmt.Errorf("%w: SERVER_TLS_CERT_FILE is required when SERVER_TLS_ENABLED=true", ErrInvalidValue))
		}
		if strings.TrimSpace(c.TLSKeyFile) == "" {
			errs = append(errs, fmt.Errorf("%w: SERVER_TLS_KEY_FILE is required when SERVER_TLS_ENABLED=true", ErrInvalidValue))
		}
	}
	if c.MTLSEnabled {
		if !c.TLSEnabled {
			errs = append(errs, fmt.Errorf("%w: SERVER_TLS_ENABLED must be true when SERVER_MTLS_ENABLED=true", ErrInvalidValue))
		}
		if strings.TrimSpace(c.TLSCAFile) == "" {
			errs = append(errs, fmt.Errorf("%w: SERVER_TLS_CA_FILE is required when SERVER_MTLS_ENABLED=true", ErrInvalidValue))
		}
	}
	return errors.Join(errs...)
}

// ValidateForEnvironment enforces ADR-0012 mandatory TLS 1.3 and mTLS listener
// settings across all cloud environments (dev, staging, and prod).
func (c ServerConfig) ValidateForEnvironment(env Environment) error {
	if !env.IsCloud() {
		return nil
	}
	var errs []error
	if !c.TLSEnabled {
		errs = append(errs, fmt.Errorf("%w: SERVER_TLS_ENABLED must be true in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if !c.MTLSEnabled {
		errs = append(errs, fmt.Errorf("%w: SERVER_MTLS_ENABLED must be true in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.TLSMinVersion) != tlsVersion13 {
		errs = append(errs, fmt.Errorf("%w: SERVER_TLS_MIN_VERSION must be %q in cloud environment %q (got %q)", ErrInsecureCloudConfig, tlsVersion13, env, c.TLSMinVersion))
	}
	if c.TLSInsecureSkipVerify {
		errs = append(errs, fmt.Errorf("%w: SERVER_TLS_INSECURE_SKIP_VERIFY must be false in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if !c.TLSRequirePQEnabled() {
		errs = append(errs, fmt.Errorf("%w: TLS_PQ_REQUIRED must be true for server listeners in cloud environment %q (ADR-0024)", ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.TLSCertFile) == "" {
		errs = append(errs, fmt.Errorf("%w: SERVER_TLS_CERT_FILE is required in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.TLSKeyFile) == "" {
		errs = append(errs, fmt.Errorf("%w: SERVER_TLS_KEY_FILE is required in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.TLSCAFile) == "" {
		errs = append(errs, fmt.Errorf("%w: SERVER_TLS_CA_FILE is required in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	return errors.Join(errs...)
}

// LogConfig configures structured log/slog output consumed by libs/logging
// (ADR-0003, ADR-0006).
type LogConfig struct {
	// Level sets the minimum log severity (DEBUG, INFO, WARN, or ERROR; default "INFO").
	Level string `env:"LOG_LEVEL" default:"INFO"`

	// Format selects the log output encoding ("json" or "text"; default "json").
	// Text format is restricted strictly to local developer terminals (ADR-0003).
	Format string `env:"LOG_FORMAT" default:"json"`

	// AddSource includes Go source file and line numbers in log records when true.
	AddSource bool `env:"LOG_ADD_SOURCE" default:"false"`
}

// SlogLevel converts [LogConfig.Level] into its corresponding [slog.Level].
func (c LogConfig) SlogLevel() (slog.Level, error) {
	switch strings.ToUpper(strings.TrimSpace(c.Level)) {
	case "DEBUG":
		return slog.LevelDebug, nil
	case "INFO":
		return slog.LevelInfo, nil
	case "WARN":
		return slog.LevelWarn, nil
	case "ERROR":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("%w: LOG_LEVEL %q must be one of DEBUG, INFO, WARN, ERROR", ErrInvalidValue, c.Level)
	}
}

// Validate checks [LogConfig.Level] and [LogConfig.Format] against allowed values.
func (c LogConfig) Validate() error {
	var errs []error
	if _, err := c.SlogLevel(); err != nil {
		errs = append(errs, err)
	}
	switch strings.ToLower(strings.TrimSpace(c.Format)) {
	case "json", "text":
	default:
		errs = append(errs, fmt.Errorf("%w: LOG_FORMAT %q must be one of json, text", ErrInvalidValue, c.Format))
	}
	return errors.Join(errs...)
}

// ValidateForEnvironment ensures JSON structured logging in all cloud
// environments so Azure Monitor and Log Analytics ingest uniform records (ADR-0003).
func (c LogConfig) ValidateForEnvironment(env Environment) error {
	if !env.IsCloud() {
		return nil
	}
	if strings.ToLower(strings.TrimSpace(c.Format)) != "json" {
		return fmt.Errorf("%w: LOG_FORMAT must be \"json\" in cloud environment %q (got %q)", ErrInvalidValue, env, c.Format)
	}
	return nil
}

// SQLiteConfig configures local SQLite reference databases, writable
// Egg-Reserve / Ejaculation artifact directories, WAL checkpointing, and
// optional Azure Blob Storage sync endpoints (ADR-0006, ADR-0018).
type SQLiteConfig struct {
	// ReferenceDir is the directory containing read-only scientific SQLite
	// reference datasets (opened mode=ro&immutable=1).
	ReferenceDir string `env:"SQLITE_REFERENCE_DIR"`

	// DataDir is the writable PVC directory for per-female Egg-Reserve and
	// per-ejaculation SQLite artifacts.
	DataDir string `env:"SQLITE_DATA_DIR"`

	// ManifestFile optionally points to the SHA-256 verification manifest for
	// read-only scientific reference databases.
	ManifestFile string `env:"SQLITE_MANIFEST_FILE"`

	// JournalMode configures SQLite's journal mode (default "WAL").
	JournalMode string `env:"SQLITE_JOURNAL_MODE" default:"WAL"`

	// Synchronous configures SQLite's synchronous durability mode (default "NORMAL").
	Synchronous string `env:"SQLITE_SYNCHRONOUS" default:"NORMAL"`

	// BlobEndpoint optionally points to the Azure Blob Storage endpoint used
	// to hydrate and flush Egg-Reserve and Ejaculation SQLite artifacts
	// (must use https:// in cloud environments per ADR-0012).
	BlobEndpoint string `env:"SQLITE_BLOB_ENDPOINT"`

	// BusyTimeout bounds how long SQLite waits on database locks (default 5s).
	BusyTimeout time.Duration `env:"SQLITE_BUSY_TIMEOUT" default:"5s"`

	// ReadOnly marks the SQLite store as strictly read-only.
	ReadOnly bool `env:"SQLITE_READ_ONLY" default:"false"`

	// CheckpointOnShutdown executes PRAGMA wal_checkpoint(TRUNCATE) during
	// SIGTERM drain before closing writable handles (ADR-0018).
	CheckpointOnShutdown bool `env:"SQLITE_CHECKPOINT_ON_SHUTDOWN" default:"true"`
}

// Validate checks SQLite paths, PRAGMA enum values, timeout bounds, and URL syntax.
func (c SQLiteConfig) Validate() error {
	var errs []error
	for name, pathVal := range map[string]string{
		"SQLITE_REFERENCE_DIR": c.ReferenceDir,
		"SQLITE_DATA_DIR":      c.DataDir,
		"SQLITE_MANIFEST_FILE": c.ManifestFile,
	} {
		if strings.ContainsRune(pathVal, 0) {
			errs = append(errs, fmt.Errorf("%w: %s must not contain NUL bytes", ErrInvalidValue, name))
		}
	}

	switch strings.ToUpper(strings.TrimSpace(c.JournalMode)) {
	case "WAL", "DELETE", "TRUNCATE", "PERSIST", "MEMORY", "OFF":
	default:
		errs = append(errs, fmt.Errorf("%w: SQLITE_JOURNAL_MODE %q is invalid", ErrInvalidValue, c.JournalMode))
	}

	switch strings.ToUpper(strings.TrimSpace(c.Synchronous)) {
	case "OFF", "NORMAL", "FULL", "EXTRA":
	default:
		errs = append(errs, fmt.Errorf("%w: SQLITE_SYNCHRONOUS %q is invalid", ErrInvalidValue, c.Synchronous))
	}

	if err := validatePositiveDuration("SQLITE_BUSY_TIMEOUT", c.BusyTimeout); err != nil {
		errs = append(errs, err)
	}

	if trimmed := strings.TrimSpace(c.BlobEndpoint); trimmed != "" {
		parsed, parseErr := url.Parse(trimmed)
		if parseErr != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			errs = append(errs, fmt.Errorf("%w: SQLITE_BLOB_ENDPOINT %q must be a valid http or https URL", ErrInvalidValue, c.BlobEndpoint))
		}
	}

	return errors.Join(errs...)
}

// ValidateForEnvironment ensures any configured SQLite Blob Storage endpoint
// uses HTTPS TLS 1.3 in cloud environments (ADR-0012).
func (c SQLiteConfig) ValidateForEnvironment(env Environment) error {
	if !env.IsCloud() {
		return nil
	}
	if trimmed := strings.TrimSpace(c.BlobEndpoint); trimmed != "" {
		parsed, parseErr := url.Parse(trimmed)
		if parseErr != nil || parsed.Scheme != "https" {
			return fmt.Errorf("%w: SQLITE_BLOB_ENDPOINT must use https:// in cloud environment %q", ErrInsecureCloudConfig, env)
		}
	}
	return nil
}

// EcoModeProfile identifies the scale-to-zero profile enforced by
// eco-orchestrator and AKS KEDA (ADR-0018).
type EcoModeProfile string

const (
	// EcoModeProfileOff keeps all tiers continuously warm without scale-to-zero.
	EcoModeProfileOff EcoModeProfile = "OFF"

	// EcoModeProfileBalanced scales idle on-demand pods to zero while keeping
	// minimal anchor nodes warm for fast (< 10 s) pod wake-up.
	EcoModeProfileBalanced EcoModeProfile = "BALANCED"

	// EcoModeProfileDeepEco scales idle on-demand pods and per-namespace AKS
	// node pools down to zero VMs for maximum idle compute savings.
	EcoModeProfileDeepEco EcoModeProfile = "DEEP_ECO"
)

// IsValid reports whether p is a defined [EcoModeProfile].
func (p EcoModeProfile) IsValid() bool {
	switch p {
	case EcoModeProfileOff, EcoModeProfileBalanced, EcoModeProfileDeepEco:
		return true
	default:
		return false
	}
}

// UnmarshalText parses and normalizes an [EcoModeProfile] case-insensitively.
func (p *EcoModeProfile) UnmarshalText(text []byte) error {
	normalized := EcoModeProfile(strings.ToUpper(strings.TrimSpace(string(text))))
	if !normalized.IsValid() {
		return fmt.Errorf("%w: ECO_MODE_PROFILE %q must be one of OFF, BALANCED, DEEP_ECO", ErrInvalidValue, string(text))
	}
	*p = normalized
	return nil
}

// EcoModeConfig holds on-demand microservice activation, cooldown, wake SLO,
// graceful drain, and NATS backlog catch-up thresholds (ADR-0006, ADR-0018).
type EcoModeConfig struct {
	// Profile selects OFF, BALANCED, or DEEP_ECO scaling behavior.
	Profile EcoModeProfile `env:"ECO_MODE_PROFILE" default:"BALANCED"`

	// IdleCooldown is the idle window before an unused on-demand tier scales to zero.
	IdleCooldown time.Duration `env:"ECO_MODE_IDLE_COOLDOWN" default:"10m"`

	// LogoutCooldown is the grace window after the last active role session logs out.
	LogoutCooldown time.Duration `env:"ECO_MODE_LOGOUT_COOLDOWN" default:"2m"`

	// WakeTimeout bounds how long callers wait for a sleeping tier to become READY.
	WakeTimeout time.Duration `env:"ECO_MODE_WAKE_TIMEOUT" default:"90s"`

	// ShutdownGracePeriod bounds SIGTERM HTTP/gRPC/WebSocket/NATS/SQLite drain.
	ShutdownGracePeriod time.Duration `env:"ECO_MODE_SHUTDOWN_GRACE_PERIOD" default:"45s"`

	// StatsMaxBacklogLag is the durable JetStream consumer lag high-water mark
	// that wakes stats-ingestor solo to drain pending events into stats.*.
	StatsMaxBacklogLag int64 `env:"ECO_STATS_MAX_BACKLOG_LAG" default:"25000"`

	// Enabled activates Eco Modus scale-to-zero orchestration (defaults false
	// for fast local inner-loop development).
	Enabled bool `env:"ECO_MODE_ENABLED" default:"false"`

	// PrewarmChatOnLogin pre-warms Tier 3 (chat) upon authenticated PLAYER or
	// GAME_MASTER sign-in when true.
	PrewarmChatOnLogin bool `env:"ECO_PREWARM_CHAT_ON_LOGIN" default:"true"`
}

// Validate checks [EcoModeConfig] profile consistency and positive numeric and
// duration thresholds.
func (c EcoModeConfig) Validate() error {
	var errs []error
	if !c.Profile.IsValid() {
		errs = append(errs, fmt.Errorf("%w: ECO_MODE_PROFILE %q must be one of OFF, BALANCED, DEEP_ECO", ErrInvalidValue, string(c.Profile)))
	}
	if c.Enabled && c.Profile == EcoModeProfileOff {
		errs = append(errs, fmt.Errorf("%w: ECO_MODE_PROFILE cannot be OFF when ECO_MODE_ENABLED=true", ErrInvalidValue))
	}
	if err := validatePositiveDuration("ECO_MODE_IDLE_COOLDOWN", c.IdleCooldown); err != nil {
		errs = append(errs, err)
	}
	if err := validatePositiveDuration("ECO_MODE_LOGOUT_COOLDOWN", c.LogoutCooldown); err != nil {
		errs = append(errs, err)
	}
	if err := validatePositiveDuration("ECO_MODE_WAKE_TIMEOUT", c.WakeTimeout); err != nil {
		errs = append(errs, err)
	}
	if err := validatePositiveDuration("ECO_MODE_SHUTDOWN_GRACE_PERIOD", c.ShutdownGracePeriod); err != nil {
		errs = append(errs, err)
	}
	if c.StatsMaxBacklogLag <= 0 {
		errs = append(errs, fmt.Errorf("%w: ECO_STATS_MAX_BACKLOG_LAG must be > 0 (got %d)", ErrInvalidValue, c.StatsMaxBacklogLag))
	}
	return errors.Join(errs...)
}

func validatePort(name string, port int) error {
	if port < minTCPPort || port > maxTCPPort {
		return fmt.Errorf("%w: %s must be in [%d, %d] (got %d)", ErrInvalidValue, name, minTCPPort, maxTCPPort, port)
	}
	return nil
}

func validatePositiveDuration(name string, d time.Duration) error {
	if d <= 0 {
		return fmt.Errorf("%w: %s must be > 0 (got %s)", ErrInvalidValue, name, d)
	}
	return nil
}

func validateTLSVersionSyntax(name, v string) error {
	switch strings.TrimSpace(v) {
	case tlsVersion12, tlsVersion13:
		return nil
	default:
		return fmt.Errorf("%w: %s %q must be %q or %q", ErrInvalidValue, name, v, tlsVersion12, tlsVersion13)
	}
}
