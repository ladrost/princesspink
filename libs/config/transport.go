// SPDX-License-Identifier: BSD-3-Clause

package config

import (
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// WebSocketClass classifies a WebSocket endpoint under ADR-0022's mutually
// exclusive binary taxonomy.
type WebSocketClass string

const (
	// WebSocketClassUserFacing identifies a browser-facing WebSocket paired 1:1
	// with an authenticated Go + Gin frontend-* website microservice.
	WebSocketClassUserFacing WebSocketClass = "user_facing"

	// WebSocketClassInternalDataTransfer identifies a non-user-facing
	// machine-to-machine WebSocket owned directly by the asking microservice
	// inside private subnets over mandatory cloud mTLS.
	WebSocketClassInternalDataTransfer WebSocketClass = "internal_data_transfer"
)

// IsValid reports whether c is a defined [WebSocketClass].
func (c WebSocketClass) IsValid() bool {
	switch c {
	case WebSocketClassUserFacing, WebSocketClassInternalDataTransfer:
		return true
	default:
		return false
	}
}

// UnmarshalText parses and normalizes a [WebSocketClass] case-insensitively.
func (c *WebSocketClass) UnmarshalText(text []byte) error {
	normalized := WebSocketClass(strings.ToLower(strings.TrimSpace(string(text))))
	if !normalized.IsValid() {
		return fmt.Errorf("%w: WS_CLASS %q must be one of user_facing, internal_data_transfer", ErrInvalidValue, string(text))
	}
	*c = normalized
	return nil
}

// WebSocketConfig configures both user-facing and internal data-transfer
// WebSockets, enforcing frame limits, keepalives, exact Origin anti-CSWSH
// controls, and mandatory cloud wss:// TLS 1.3 / mTLS (ADR-0006, ADR-0012,
// ADR-0022).
type WebSocketConfig struct {
	// Class declares whether this WebSocket is "user_facing" or
	// "internal_data_transfer" (ADR-0022).
	Class WebSocketClass `env:"WS_CLASS" default:"user_facing"`

	// Endpoint optionally configures the advertised or dialed WebSocket URL
	// (ws:// or wss://). Plaintext ws:// is rejected in cloud environments.
	Endpoint string `env:"WS_ENDPOINT"`

	// AllowedOrigins lists exact allowed browser Origin headers for
	// USER_FACING WebSockets (comma-separated). Wildcard entries (*) and
	// plaintext http:// origins are rejected in cloud environments.
	AllowedOrigins []string `env:"WS_ALLOWED_ORIGINS"`

	// MaxMessageBytes caps inbound RFC 6455 frame sizes via SetReadLimit
	// (default 16384 bytes = 16 KiB).
	MaxMessageBytes int64 `env:"WS_MAX_MESSAGE_BYTES" default:"16384"`

	// ReadTimeout bounds per-frame read deadlines.
	ReadTimeout time.Duration `env:"WS_READ_TIMEOUT" default:"60s"`

	// WriteTimeout bounds per-frame write deadlines.
	WriteTimeout time.Duration `env:"WS_WRITE_TIMEOUT" default:"10s"`

	// PingInterval sets the WebSocket heartbeat ping cadence (default 30s).
	PingInterval time.Duration `env:"WS_PING_INTERVAL" default:"30s"`

	// PongTimeout bounds how long a peer has to answer a ping frame (default 10s).
	PongTimeout time.Duration `env:"WS_PONG_TIMEOUT" default:"10s"`

	// MaxConnectionsPerUser caps concurrent browser WebSockets per user account.
	MaxConnectionsPerUser int `env:"WS_MAX_CONNECTIONS_PER_USER" default:"5"`

	// TLSEnabled enables TLS 1.3 transport encryption for WebSocket traffic
	// (mandatory true in dev, staging, and prod).
	TLSEnabled bool `env:"WS_TLS_ENABLED" default:"false"`

	// MTLSEnabled enables mutual TLS peer verification (mandatory true for
	// internal_data_transfer WebSockets in cloud environments).
	MTLSEnabled bool `env:"WS_MTLS_ENABLED" default:"false"`

	// TLSMinVersion sets the minimum TLS protocol version ("1.2" or "1.3";
	// mandatory "1.3" in cloud).
	TLSMinVersion string `env:"WS_TLS_MIN_VERSION" default:"1.3"`

	// TLSCertFile is the PEM client/server certificate path for mTLS WebSockets.
	TLSCertFile string `env:"WS_TLS_CERT_FILE"`

	// TLSKeyFile is the PEM private key path matching TLSCertFile.
	TLSKeyFile string `env:"WS_TLS_KEY_FILE"`

	// TLSCAFile is the PEM CA bundle path verifying peer certificates.
	TLSCAFile string `env:"WS_TLS_CA_FILE"`

	// TLSInsecureSkipVerify disables TLS verification when true (forbidden in cloud).
	TLSInsecureSkipVerify bool `env:"WS_TLS_INSECURE_SKIP_VERIFY" default:"false"`

	// TLSRequirePQ enforces Post-Quantum Hybrid TLS 1.3 key exchange
	// (TLS_PQ_REQUIRED; nil defaults to true; mandatory true in cloud per ADR-0024).
	TLSRequirePQ *bool `env:"TLS_PQ_REQUIRED" default:"true"`

	// TLSAllowPureMLKEM1024 optionally enables pure FIPS 203 tls.MLKEM1024
	// alongside hybrid post-quantum key exchanges for internal mTLS links.
	TLSAllowPureMLKEM1024 bool `env:"TLS_ALLOW_PURE_MLKEM1024" default:"false"`
}

// Validate checks [WebSocketConfig] bounds, class, URL/origin syntax, and TLS
// option consistency.
func (c WebSocketConfig) Validate() error {
	var errs []error
	if !c.Class.IsValid() {
		errs = append(errs, fmt.Errorf("%w: WS_CLASS %q must be one of user_facing, internal_data_transfer", ErrInvalidValue, string(c.Class)))
	}
	if c.MaxMessageBytes <= 0 {
		errs = append(errs, fmt.Errorf("%w: WS_MAX_MESSAGE_BYTES must be > 0 (got %d)", ErrInvalidValue, c.MaxMessageBytes))
	}
	if err := validatePositiveDuration("WS_READ_TIMEOUT", c.ReadTimeout); err != nil {
		errs = append(errs, err)
	}
	if err := validatePositiveDuration("WS_WRITE_TIMEOUT", c.WriteTimeout); err != nil {
		errs = append(errs, err)
	}
	if err := validatePositiveDuration("WS_PING_INTERVAL", c.PingInterval); err != nil {
		errs = append(errs, err)
	}
	if err := validatePositiveDuration("WS_PONG_TIMEOUT", c.PongTimeout); err != nil {
		errs = append(errs, err)
	}
	if c.MaxConnectionsPerUser <= 0 {
		errs = append(errs, fmt.Errorf("%w: WS_MAX_CONNECTIONS_PER_USER must be > 0 (got %d)", ErrInvalidValue, c.MaxConnectionsPerUser))
	}
	if err := validateTLSVersionSyntax("WS_TLS_MIN_VERSION", c.TLSMinVersion); err != nil {
		errs = append(errs, err)
	}
	if trimmed := strings.TrimSpace(c.Endpoint); trimmed != "" {
		parsed, parseErr := url.Parse(trimmed)
		if parseErr != nil || parsed.Host == "" || (parsed.Scheme != "ws" && parsed.Scheme != "wss") {
			errs = append(errs, fmt.Errorf("%w: WS_ENDPOINT %q must be a valid ws:// or wss:// URL", ErrInvalidValue, c.Endpoint))
		}
	}
	for _, origin := range c.AllowedOrigins {
		trimmed := strings.TrimSpace(origin)
		if strings.Contains(trimmed, "*") {
			// Wildcard origins are validated strictly in ValidateForEnvironment;
			// allow syntax pass here only when exact "*" is checked in cloud.
			continue
		}
		if err := validateOriginSyntax(trimmed); err != nil {
			errs = append(errs, err)
		}
	}
	certSet := strings.TrimSpace(c.TLSCertFile) != ""
	keySet := strings.TrimSpace(c.TLSKeyFile) != ""
	if certSet != keySet {
		errs = append(errs, fmt.Errorf("%w: WS_TLS_CERT_FILE and WS_TLS_KEY_FILE must both be set or both empty", ErrInvalidValue))
	}
	if c.MTLSEnabled {
		if !c.TLSEnabled {
			errs = append(errs, fmt.Errorf("%w: WS_TLS_ENABLED must be true when WS_MTLS_ENABLED=true", ErrInvalidValue))
		}
		if !certSet || !keySet || strings.TrimSpace(c.TLSCAFile) == "" {
			errs = append(errs, fmt.Errorf("%w: WS_TLS_CERT_FILE, WS_TLS_KEY_FILE, and WS_TLS_CA_FILE are required when WS_MTLS_ENABLED=true", ErrInvalidValue))
		}
	}
	return errors.Join(errs...)
}

// ValidateForEnvironment enforces ADR-0012 and ADR-0022 WebSocket encryption
// and anti-CSWSH origin rules in dev, staging, and prod.
func (c WebSocketConfig) ValidateForEnvironment(env Environment) error {
	if !env.IsCloud() {
		return nil
	}
	var errs []error
	if !c.TLSEnabled {
		errs = append(errs, fmt.Errorf("%w: WS_TLS_ENABLED must be true in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.TLSMinVersion) != tlsVersion13 {
		errs = append(errs, fmt.Errorf("%w: WS_TLS_MIN_VERSION must be %q in cloud environment %q (got %q)", ErrInsecureCloudConfig, tlsVersion13, env, c.TLSMinVersion))
	}
	if c.TLSInsecureSkipVerify {
		errs = append(errs, fmt.Errorf("%w: WS_TLS_INSECURE_SKIP_VERIFY must be false in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if c.TLSRequirePQ != nil && !*c.TLSRequirePQ {
		errs = append(errs, fmt.Errorf("%w: TLS_PQ_REQUIRED must be true for WebSockets in cloud environment %q (ADR-0024)", ErrInsecureCloudConfig, env))
	}
	if trimmed := strings.TrimSpace(c.Endpoint); trimmed != "" {
		parsed, parseErr := url.Parse(trimmed)
		if parseErr != nil || parsed.Scheme != "wss" {
			errs = append(errs, fmt.Errorf("%w: WS_ENDPOINT must use wss:// (never plaintext ws://) in cloud environment %q", ErrInsecureCloudConfig, env))
		}
	}

	if c.Class == WebSocketClassInternalDataTransfer {
		if !c.MTLSEnabled {
			errs = append(errs, fmt.Errorf("%w: WS_MTLS_ENABLED must be true for internal_data_transfer WebSockets in cloud environment %q", ErrInsecureCloudConfig, env))
		}
		if strings.TrimSpace(c.TLSCertFile) == "" || strings.TrimSpace(c.TLSKeyFile) == "" || strings.TrimSpace(c.TLSCAFile) == "" {
			errs = append(errs, fmt.Errorf("%w: WS_TLS_CERT_FILE, WS_TLS_KEY_FILE, and WS_TLS_CA_FILE are required for internal_data_transfer WebSockets in cloud environment %q", ErrInsecureCloudConfig, env))
		}
	}

	if c.Class == WebSocketClassUserFacing && len(c.AllowedOrigins) == 0 {
		errs = append(errs, fmt.Errorf("%w: WS_ALLOWED_ORIGINS must specify at least one exact https:// origin in cloud environment %q", ErrInsecureCloudConfig, env))
	}

	for _, origin := range c.AllowedOrigins {
		trimmed := strings.TrimSpace(origin)
		if strings.Contains(trimmed, "*") {
			errs = append(errs, fmt.Errorf("%w: WS_ALLOWED_ORIGINS must not contain wildcard %q in cloud environment %q", ErrInsecureCloudConfig, trimmed, env))
			continue
		}
		parsed, parseErr := url.Parse(trimmed)
		if parseErr != nil || parsed.Scheme != "https" || parsed.Host == "" {
			errs = append(errs, fmt.Errorf("%w: WS_ALLOWED_ORIGINS entry %q must be an exact https:// origin in cloud environment %q", ErrInsecureCloudConfig, trimmed, env))
		}
	}
	return errors.Join(errs...)
}

func validateOriginSyntax(origin string) error {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fmt.Errorf("%w: WS_ALLOWED_ORIGINS entry %q must be a valid http:// or https:// origin", ErrInvalidValue, origin)
	}
	if parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("%w: WS_ALLOWED_ORIGINS entry %q must not contain a path, query, or fragment", ErrInvalidValue, origin)
	}
	return nil
}

// PostgresConfig configures PostgreSQL 19+ connectivity over pgx/v5 with
// paired *_FILE secret indirection, Entra ID support, Eco Modus pool bounds,
// PostgreSQL 19 auto-scaling worker AIO (io_min_workers / io_max_workers),
// mandatory cloud sslmode=verify-full (TLS 1.3), and strict rejection of
// removed PG 18 io_workers and forbidden io_uring (ADR-0001, ADR-0006,
// ADR-0012, ADR-0018).
type PostgresConfig struct {
	// Host is the PostgreSQL server hostname (ignored when DSN is set).
	Host string `env:"DB_HOST" default:"localhost"`

	// Port is the PostgreSQL server TCP port (default 5432).
	Port int `env:"DB_PORT" default:"5432"`

	// Database is the logical PostgreSQL database name.
	Database string `env:"DB_NAME" default:"princesspink"`

	// User is the least-privilege PostgreSQL role (<schema>_app or <schema>_migrator).
	User string `env:"DB_USER"`

	// Password is the SCRAM-SHA-256 credential, loaded via DB_PASSWORD_FILE in
	// AKS and .local/secrets/ locally. Always redacted in logs/JSON/fmt.
	Password Secret `env:"DB_PASSWORD"`

	// DSN optionally holds a full PostgreSQL connection URI or libpq key=value
	// string (also supporting DB_DSN_FILE). Always redacted in logs/JSON/fmt
	// and never echoed in validation errors.
	DSN Secret `env:"DB_DSN"`

	// AuthMode selects "password" (SCRAM-SHA-256) or "entra_id" (Microsoft Entra
	// ID token auth per ADR-0001 and ADR-0006).
	AuthMode string `env:"DB_AUTH_MODE" default:"password"`

	// SSLMode configures PostgreSQL TLS verification (default "verify-full";
	// mandatory "verify-full" in dev, staging, and prod).
	SSLMode string `env:"DB_SSLMODE" default:"verify-full"`

	// SSLRootCertFile optionally points to a custom CA certificate bundle.
	SSLRootCertFile string `env:"DB_SSLROOTCERT_FILE"`

	// TLSMinVersion enforces minimum PostgreSQL TLS version ("1.2" or "1.3";
	// mandatory "1.3" in cloud).
	TLSMinVersion string `env:"DB_TLS_MIN_VERSION" default:"1.3"`

	// IOMethod documents the PostgreSQL 19 AIO method ("worker" or "sync").
	// Setting "io_uring" fails fast everywhere with [ErrUnsupportedPostgresIOMethod]
	// because Azure Database for PostgreSQL Flexible Server does not support io_uring.
	IOMethod string `env:"DB_IO_METHOD" default:"worker"`

	// IOMinWorkers sets PostgreSQL 19's minimum auto-scaling AIO worker count
	// paired with io_method=worker (default 2; ADR-0001).
	IOMinWorkers int `env:"DB_IO_MIN_WORKERS" default:"2"`

	// IOMaxWorkers sets PostgreSQL 19's maximum auto-scaling AIO worker count
	// paired with io_method=worker (default 8; must be >= IOMinWorkers; ADR-0001).
	IOMaxWorkers int `env:"DB_IO_MAX_WORKERS" default:"8"`

	// DeprecatedIOWorkers binds PostgreSQL 18's removed DB_IO_WORKERS setting
	// strictly so startup validation fails fast with
	// [ErrUnsupportedPostgresParameter] (PostgreSQL 19 removed io_workers in
	// favor of io_min_workers and io_max_workers; ADR-0001).
	DeprecatedIOWorkers string `env:"DB_IO_WORKERS"`

	// MinConns sets pgxpool MinConns (default 0 for Eco Modus PgBouncer safety).
	MinConns int32 `env:"DB_POOL_MIN_CONNS" default:"0"`

	// MaxConns sets pgxpool MaxConns (default 10).
	MaxConns int32 `env:"DB_POOL_MAX_CONNS" default:"10"`

	// MaxConnLifetime bounds the maximum age of pooled connections.
	MaxConnLifetime time.Duration `env:"DB_POOL_MAX_CONN_LIFETIME" default:"30m"`

	// MaxConnIdleTime bounds how long idle pooled connections remain open.
	MaxConnIdleTime time.Duration `env:"DB_POOL_MAX_CONN_IDLE_TIME" default:"5m"`

	// HealthCheckPeriod sets the background health check interval for pooled connections.
	HealthCheckPeriod time.Duration `env:"DB_POOL_HEALTH_CHECK_PERIOD" default:"1m"`

	// ConnectTimeout bounds initial TCP/TLS connection establishment.
	ConnectTimeout time.Duration `env:"DB_CONNECT_TIMEOUT" default:"10s"`

	// ApplicationName optionally tags sessions in pg_stat_activity.
	ApplicationName string `env:"DB_APPLICATION_NAME"`
}

// Validate checks PostgreSQL port/pool/timeout bounds, enum values, DSN syntax,
// and unconditionally rejects PostgreSQL io_uring (ADR-0001). Validation errors
// never include raw DSN or password contents.
func (c PostgresConfig) Validate() error {
	var errs []error
	if c.DSN.IsEmpty() {
		if strings.TrimSpace(c.Host) == "" {
			errs = append(errs, fmt.Errorf("%w: DB_HOST must not be empty when DB_DSN is unset", ErrInvalidValue))
		}
		if err := validatePort("DB_PORT", c.Port); err != nil {
			errs = append(errs, err)
		}
		if strings.TrimSpace(c.Database) == "" {
			errs = append(errs, fmt.Errorf("%w: DB_NAME must not be empty when DB_DSN is unset", ErrInvalidValue))
		}
	}

	switch strings.ToLower(strings.TrimSpace(c.AuthMode)) {
	case "password", "entra_id":
	default:
		errs = append(errs, fmt.Errorf("%w: DB_AUTH_MODE %q must be one of password, entra_id", ErrInvalidValue, c.AuthMode))
	}

	if err := validatePostgresSSLModeSyntax(c.SSLMode); err != nil {
		errs = append(errs, err)
	}
	if err := validateTLSVersionSyntax("DB_TLS_MIN_VERSION", c.TLSMinVersion); err != nil {
		errs = append(errs, err)
	}

	ioMethod := strings.ToLower(strings.TrimSpace(c.IOMethod))
	switch ioMethod {
	case "worker", "sync":
	case "io_uring":
		errs = append(errs, fmt.Errorf("%w: DB_IO_METHOD=\"io_uring\" is forbidden (Azure Database for PostgreSQL Flexible Server requires worker I/O; ADR-0001)", ErrUnsupportedPostgresIOMethod))
	default:
		errs = append(errs, fmt.Errorf("%w: DB_IO_METHOD %q must be one of worker, sync", ErrInvalidValue, c.IOMethod))
	}

	if c.IOMinWorkers <= 0 {
		errs = append(errs, fmt.Errorf("%w: DB_IO_MIN_WORKERS must be >= 1 (got %d)", ErrInvalidValue, c.IOMinWorkers))
	}
	if c.IOMaxWorkers <= 0 {
		errs = append(errs, fmt.Errorf("%w: DB_IO_MAX_WORKERS must be >= 1 (got %d)", ErrInvalidValue, c.IOMaxWorkers))
	}
	if c.IOMinWorkers > 0 && c.IOMaxWorkers > 0 && c.IOMinWorkers > c.IOMaxWorkers {
		errs = append(errs, fmt.Errorf("%w: DB_IO_MIN_WORKERS (%d) must be <= DB_IO_MAX_WORKERS (%d)", ErrInvalidValue, c.IOMinWorkers, c.IOMaxWorkers))
	}
	if strings.TrimSpace(c.DeprecatedIOWorkers) != "" {
		errs = append(errs, fmt.Errorf("%w: DB_IO_WORKERS (io_workers) was removed in PostgreSQL 19; use DB_IO_MIN_WORKERS and DB_IO_MAX_WORKERS with DB_IO_METHOD=worker (ADR-0001)", ErrUnsupportedPostgresParameter))
	}

	if !c.DSN.IsEmpty() {
		dsnInfo, parseErr := inspectPostgresDSN(c.DSN.Expose())
		if parseErr != nil {
			errs = append(errs, parseErr)
		} else {
			if dsnInfo.sslMode != "" {
				if err := validatePostgresSSLModeSyntax(dsnInfo.sslMode); err != nil {
					errs = append(errs, err)
				}
			}
			if dsnInfo.usesIOUring {
				errs = append(errs, fmt.Errorf("%w: DB_DSN configures forbidden io_uring I/O method (ADR-0001)", ErrUnsupportedPostgresIOMethod))
			}
			if dsnInfo.usesIOWorkers {
				errs = append(errs, fmt.Errorf("%w: DB_DSN configures removed PostgreSQL 18 io_workers parameter; use io_min_workers and io_max_workers (ADR-0001)", ErrUnsupportedPostgresParameter))
			}
			if err := validateDSNWorkerBounds(dsnInfo); err != nil {
				errs = append(errs, err)
			}
		}
	}

	if c.MinConns < 0 {
		errs = append(errs, fmt.Errorf("%w: DB_POOL_MIN_CONNS must be >= 0 (got %d)", ErrInvalidValue, c.MinConns))
	}
	if c.MaxConns <= 0 {
		errs = append(errs, fmt.Errorf("%w: DB_POOL_MAX_CONNS must be > 0 (got %d)", ErrInvalidValue, c.MaxConns))
	}
	if c.MinConns > c.MaxConns {
		errs = append(errs, fmt.Errorf("%w: DB_POOL_MIN_CONNS (%d) must be <= DB_POOL_MAX_CONNS (%d)", ErrInvalidValue, c.MinConns, c.MaxConns))
	}
	if err := validatePositiveDuration("DB_POOL_MAX_CONN_LIFETIME", c.MaxConnLifetime); err != nil {
		errs = append(errs, err)
	}
	if err := validatePositiveDuration("DB_POOL_MAX_CONN_IDLE_TIME", c.MaxConnIdleTime); err != nil {
		errs = append(errs, err)
	}
	if err := validatePositiveDuration("DB_POOL_HEALTH_CHECK_PERIOD", c.HealthCheckPeriod); err != nil {
		errs = append(errs, err)
	}
	if err := validatePositiveDuration("DB_CONNECT_TIMEOUT", c.ConnectTimeout); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// ValidateForEnvironment enforces mandatory PostgreSQL TLS 1.3 and
// sslmode=verify-full (across both DB_SSLMODE and DB_DSN) in dev, staging,
// and prod (ADR-0001, ADR-0006, ADR-0012).
func (c PostgresConfig) ValidateForEnvironment(env Environment) error {
	if !env.IsCloud() {
		return nil
	}
	var errs []error
	if strings.ToLower(strings.TrimSpace(c.SSLMode)) != "verify-full" {
		errs = append(errs, fmt.Errorf("%w: DB_SSLMODE must be \"verify-full\" in cloud environment %q (got %q)", ErrInsecureCloudConfig, env, c.SSLMode))
	}
	if strings.TrimSpace(c.TLSMinVersion) != tlsVersion13 {
		errs = append(errs, fmt.Errorf("%w: DB_TLS_MIN_VERSION must be %q in cloud environment %q (got %q)", ErrInsecureCloudConfig, tlsVersion13, env, c.TLSMinVersion))
	}
	if !c.DSN.IsEmpty() {
		dsnInfo, parseErr := inspectPostgresDSN(c.DSN.Expose())
		if parseErr != nil {
			errs = append(errs, parseErr)
		} else if dsnInfo.sslMode != "" && !strings.EqualFold(dsnInfo.sslMode, "verify-full") {
			errs = append(errs, fmt.Errorf("%w: DB_DSN sslmode must be \"verify-full\" in cloud environment %q (got %q)", ErrInsecureCloudConfig, env, dsnInfo.sslMode))
		}
	}
	return errors.Join(errs...)
}

func (c PostgresConfig) validatePostgresIO() error {
	var errs []error
	if strings.EqualFold(strings.TrimSpace(c.IOMethod), "io_uring") {
		errs = append(errs, fmt.Errorf("%w: DB_IO_METHOD=\"io_uring\" is forbidden (Azure Database for PostgreSQL Flexible Server requires worker I/O; ADR-0001)", ErrUnsupportedPostgresIOMethod))
	}
	if strings.TrimSpace(c.DeprecatedIOWorkers) != "" {
		errs = append(errs, fmt.Errorf("%w: DB_IO_WORKERS (io_workers) was removed in PostgreSQL 19; use DB_IO_MIN_WORKERS and DB_IO_MAX_WORKERS with DB_IO_METHOD=worker (ADR-0001)", ErrUnsupportedPostgresParameter))
	}
	if c.IOMinWorkers < 0 {
		errs = append(errs, fmt.Errorf("%w: DB_IO_MIN_WORKERS must be >= 1 (got %d)", ErrInvalidValue, c.IOMinWorkers))
	}
	if c.IOMaxWorkers < 0 {
		errs = append(errs, fmt.Errorf("%w: DB_IO_MAX_WORKERS must be >= 1 (got %d)", ErrInvalidValue, c.IOMaxWorkers))
	}
	if c.IOMinWorkers > 0 && c.IOMaxWorkers > 0 && c.IOMinWorkers > c.IOMaxWorkers {
		errs = append(errs, fmt.Errorf("%w: DB_IO_MIN_WORKERS (%d) must be <= DB_IO_MAX_WORKERS (%d)", ErrInvalidValue, c.IOMinWorkers, c.IOMaxWorkers))
	}
	if !c.DSN.IsEmpty() {
		if dsnInfo, parseErr := inspectPostgresDSN(c.DSN.Expose()); parseErr == nil {
			if dsnInfo.usesIOUring {
				errs = append(errs, fmt.Errorf("%w: DB_DSN configures forbidden io_uring I/O method (ADR-0001)", ErrUnsupportedPostgresIOMethod))
			}
			if dsnInfo.usesIOWorkers {
				errs = append(errs, fmt.Errorf("%w: DB_DSN configures removed PostgreSQL 18 io_workers parameter; use io_min_workers and io_max_workers (ADR-0001)", ErrUnsupportedPostgresParameter))
			}
			if err := validateDSNWorkerBounds(dsnInfo); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func validateDSNWorkerBounds(info postgresDSNInspection) error {
	var (
		errs      []error
		minParsed int
		hasMin    bool
		maxParsed int
		hasMax    bool
	)
	if info.ioMinWorkers != "" {
		n, err := strconv.Atoi(info.ioMinWorkers)
		if err != nil || n <= 0 {
			errs = append(errs, fmt.Errorf("%w: DB_DSN io_min_workers must be a positive integer (ADR-0001)", ErrInvalidValue))
		} else {
			minParsed = n
			hasMin = true
		}
	}
	if info.ioMaxWorkers != "" {
		n, err := strconv.Atoi(info.ioMaxWorkers)
		if err != nil || n <= 0 {
			errs = append(errs, fmt.Errorf("%w: DB_DSN io_max_workers must be a positive integer (ADR-0001)", ErrInvalidValue))
		} else {
			maxParsed = n
			hasMax = true
		}
	}
	if hasMin && hasMax && minParsed > maxParsed {
		errs = append(errs, fmt.Errorf("%w: DB_DSN io_min_workers (%d) must be <= io_max_workers (%d)", ErrInvalidValue, minParsed, maxParsed))
	}
	return errors.Join(errs...)
}

func validatePostgresSSLModeSyntax(mode string) error {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
		return nil
	default:
		return fmt.Errorf("%w: DB_SSLMODE %q is not a valid PostgreSQL sslmode", ErrInvalidValue, mode)
	}
}

type postgresDSNInspection struct {
	sslMode       string
	usesIOUring   bool
	usesIOWorkers bool
	ioMinWorkers  string
	ioMaxWorkers  string
}

// inspectPostgresDSN parses URI (postgres://, postgresql://) and libpq
// key=value connection strings strictly for security metadata without ever
// exposing the raw DSN or embedded password in returned errors.
func inspectPostgresDSN(raw string) (postgresDSNInspection, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return postgresDSNInspection{}, nil
	}

	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://") {
		parsed, err := url.Parse(trimmed)
		if err != nil || parsed.Host == "" {
			return postgresDSNInspection{}, fmt.Errorf("%w: DB_DSN is not a valid PostgreSQL URI", ErrInvalidValue)
		}
		q := parsed.Query()
		info := postgresDSNInspection{
			sslMode:      strings.TrimSpace(q.Get("sslmode")),
			ioMinWorkers: strings.TrimSpace(q.Get("io_min_workers")),
			ioMaxWorkers: strings.TrimSpace(q.Get("io_max_workers")),
		}
		if strings.EqualFold(strings.TrimSpace(q.Get("io_method")), "io_uring") {
			info.usesIOUring = true
		}
		if hasQueryKeyFold(q, "io_workers") {
			info.usesIOWorkers = true
		}
		for _, opt := range q["options"] {
			inspectPostgresOptions(opt, &info)
		}
		return info, nil
	}

	pairs, err := parseLibpqKeyValue(trimmed)
	if err != nil {
		return postgresDSNInspection{}, fmt.Errorf("%w: DB_DSN is not a valid libpq connection string", ErrInvalidValue)
	}
	info := postgresDSNInspection{
		sslMode:      strings.TrimSpace(pairs["sslmode"]),
		ioMinWorkers: strings.TrimSpace(pairs["io_min_workers"]),
		ioMaxWorkers: strings.TrimSpace(pairs["io_max_workers"]),
	}
	if strings.EqualFold(strings.TrimSpace(pairs["io_method"]), "io_uring") {
		info.usesIOUring = true
	}
	if _, hasIOWorkers := pairs["io_workers"]; hasIOWorkers {
		info.usesIOWorkers = true
	}
	inspectPostgresOptions(pairs["options"], &info)
	return info, nil
}

func hasQueryKeyFold(q url.Values, target string) bool {
	for k := range q {
		if strings.EqualFold(strings.TrimSpace(k), target) {
			return true
		}
	}
	return false
}

func inspectPostgresOptions(opt string, info *postgresDSNInspection) {
	if opt == "" {
		return
	}
	if containsIOUringToken(opt) {
		info.usesIOUring = true
	}
	if containsPostgresParameter(opt, "io_workers") {
		info.usesIOWorkers = true
	}
	if info.ioMinWorkers == "" {
		info.ioMinWorkers = extractPostgresOptionParamValue(opt, "io_min_workers")
	}
	if info.ioMaxWorkers == "" {
		info.ioMaxWorkers = extractPostgresOptionParamValue(opt, "io_max_workers")
	}
}

func containsIOUringToken(raw string) bool {
	return strings.Contains(strings.ToLower(raw), "io_uring")
}

func containsPostgresParameter(raw, param string) bool {
	lower := strings.ToLower(raw)
	target := strings.ToLower(param)
	offset := 0
	for {
		idx := strings.Index(lower[offset:], target)
		if idx < 0 {
			return false
		}
		start := offset + idx
		end := start + len(target)
		beforeOK := start == 0 || !isPGIdentChar(lower[start-1])
		afterOK := end == len(lower) || !isPGIdentChar(lower[end])
		if beforeOK && afterOK {
			return true
		}
		offset = start + 1
	}
}

func extractPostgresOptionParamValue(raw, param string) string {
	lower := strings.ToLower(raw)
	target := strings.ToLower(param)
	offset := 0
	for {
		idx := strings.Index(lower[offset:], target)
		if idx < 0 {
			return ""
		}
		start := offset + idx
		end := start + len(target)
		beforeOK := start == 0 || !isPGIdentChar(lower[start-1])
		afterOK := end == len(lower) || !isPGIdentChar(lower[end])
		if beforeOK && afterOK {
			i := end
			for i < len(raw) && isASCIIWhitespace(raw[i]) {
				i++
			}
			if i < len(raw) && raw[i] == '=' {
				i++
				for i < len(raw) && isASCIIWhitespace(raw[i]) {
					i++
				}
				valStart := i
				for i < len(raw) && !isASCIIWhitespace(raw[i]) {
					i++
				}
				return strings.Trim(raw[valStart:i], "'\"")
			}
		}
		offset = start + 1
	}
}

func isPGIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '_'
}

func parseLibpqKeyValue(s string) (map[string]string, error) {
	pairs := make(map[string]string)
	i := 0
	n := len(s)
	for i < n {
		for i < n && isASCIIWhitespace(s[i]) {
			i++
		}
		if i >= n {
			break
		}

		keyStart := i
		for i < n && s[i] != '=' && !isASCIIWhitespace(s[i]) {
			i++
		}
		key := strings.ToLower(s[keyStart:i])
		if key == "" {
			return nil, ErrInvalidValue
		}

		for i < n && isASCIIWhitespace(s[i]) {
			i++
		}
		if i >= n || s[i] != '=' {
			return nil, ErrInvalidValue
		}
		i++ // consume '='
		for i < n && isASCIIWhitespace(s[i]) {
			i++
		}
		if i >= n {
			pairs[key] = ""
			break
		}

		var val strings.Builder
		if s[i] == '\'' {
			i++ // consume opening quote
			closed := false
			for i < n {
				if s[i] == '\\' && i+1 < n {
					i++
					val.WriteByte(s[i])
					i++
					continue
				}
				if s[i] == '\'' {
					i++
					closed = true
					break
				}
				val.WriteByte(s[i])
				i++
			}
			if !closed {
				return nil, ErrInvalidValue
			}
		} else {
			for i < n && !isASCIIWhitespace(s[i]) {
				if s[i] == '\\' && i+1 < n {
					i++
				}
				val.WriteByte(s[i])
				i++
			}
		}
		pairs[key] = val.String()
	}

	if len(pairs) == 0 {
		return nil, ErrInvalidValue
	}
	return pairs, nil
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

// NATSConfig configures NATS JetStream client connectivity, credentials,
// graceful drain, and mandatory cloud TLS 1.3 / mTLS (ADR-0006, ADR-0012,
// ADR-0018).
type NATSConfig struct {
	// URL is a single NATS endpoint or comma-separated list of cluster server
	// URLs (for example, "tls://nats-0.messaging.svc:4222,tls://nats-1.messaging.svc:4222").
	URL string `env:"NATS_URL" default:"nats://localhost:4222"`

	// ClusterName optionally identifies the target NATS cluster.
	ClusterName string `env:"NATS_CLUSTER_NAME"`

	// ClientName optionally tags the connection in NATS monitoring views.
	ClientName string `env:"NATS_CLIENT_NAME"`

	// Token optionally supplies a bearer authentication token (supporting
	// NATS_TOKEN_FILE indirection). Always redacted in logs/JSON/fmt.
	Token Secret `env:"NATS_TOKEN"`

	// CredsFile optionally points to a mounted per-namespace NATS .creds file.
	CredsFile string `env:"NATS_CREDS_FILE"`

	// TLSEnabled enables TLS transport encryption (mandatory true in cloud).
	TLSEnabled bool `env:"NATS_TLS_ENABLED" default:"false"`

	// MTLSEnabled enables mutual TLS client authentication (mandatory true in cloud).
	MTLSEnabled bool `env:"NATS_MTLS_ENABLED" default:"false"`

	// TLSMinVersion sets the minimum TLS protocol version ("1.2" or "1.3";
	// mandatory "1.3" in cloud).
	TLSMinVersion string `env:"NATS_TLS_MIN_VERSION" default:"1.3"`

	// TLSCertFile is the PEM client certificate path for NATS mTLS.
	TLSCertFile string `env:"NATS_TLS_CERT_FILE"`

	// TLSKeyFile is the PEM private key path matching TLSCertFile.
	TLSKeyFile string `env:"NATS_TLS_KEY_FILE"`

	// TLSCAFile is the PEM CA bundle path verifying the NATS server certificate.
	TLSCAFile string `env:"NATS_TLS_CA_FILE"`

	// TLSInsecureSkipVerify disables server certificate checks (forbidden in cloud).
	TLSInsecureSkipVerify bool `env:"NATS_TLS_INSECURE_SKIP_VERIFY" default:"false"`

	// TLSRequirePQ enforces Post-Quantum Hybrid TLS 1.3 key exchange
	// (TLS_PQ_REQUIRED; nil defaults to true; mandatory true in cloud per ADR-0024).
	TLSRequirePQ *bool `env:"TLS_PQ_REQUIRED" default:"true"`

	// TLSAllowPureMLKEM1024 optionally enables pure FIPS 203 tls.MLKEM1024
	// alongside hybrid post-quantum key exchanges for internal AKS mTLS links.
	TLSAllowPureMLKEM1024 bool `env:"TLS_ALLOW_PURE_MLKEM1024" default:"false"`

	// ConnectTimeout bounds initial broker connection establishment.
	ConnectTimeout time.Duration `env:"NATS_CONNECT_TIMEOUT" default:"5s"`

	// ReconnectWait sets the delay between reconnect attempts.
	ReconnectWait time.Duration `env:"NATS_RECONNECT_WAIT" default:"2s"`

	// MaxReconnects limits reconnect attempts (-1 means unlimited).
	MaxReconnects int `env:"NATS_MAX_RECONNECTS" default:"-1"`

	// DrainTimeout bounds consumer draining during SIGTERM shutdown (ADR-0018).
	DrainTimeout time.Duration `env:"NATS_DRAIN_TIMEOUT" default:"30s"`
}

// Validate checks NATS server URL syntax, timeouts, reconnect bounds, and TLS
// option consistency.
func (c NATSConfig) Validate() error {
	var errs []error
	urls, urlErr := parseNATSURLs(c.URL)
	if urlErr != nil {
		errs = append(errs, urlErr)
	} else if len(urls) == 0 {
		errs = append(errs, fmt.Errorf("%w: NATS_URL must not be empty", ErrInvalidValue))
	}

	if err := validatePositiveDuration("NATS_CONNECT_TIMEOUT", c.ConnectTimeout); err != nil {
		errs = append(errs, err)
	}
	if err := validatePositiveDuration("NATS_RECONNECT_WAIT", c.ReconnectWait); err != nil {
		errs = append(errs, err)
	}
	if err := validatePositiveDuration("NATS_DRAIN_TIMEOUT", c.DrainTimeout); err != nil {
		errs = append(errs, err)
	}
	if c.MaxReconnects < -1 {
		errs = append(errs, fmt.Errorf("%w: NATS_MAX_RECONNECTS must be >= -1 (got %d)", ErrInvalidValue, c.MaxReconnects))
	}
	if err := validateTLSVersionSyntax("NATS_TLS_MIN_VERSION", c.TLSMinVersion); err != nil {
		errs = append(errs, err)
	}
	if c.MTLSEnabled {
		if !c.TLSEnabled {
			errs = append(errs, fmt.Errorf("%w: NATS_TLS_ENABLED must be true when NATS_MTLS_ENABLED=true", ErrInvalidValue))
		}
		if strings.TrimSpace(c.TLSCertFile) == "" || strings.TrimSpace(c.TLSKeyFile) == "" || strings.TrimSpace(c.TLSCAFile) == "" {
			errs = append(errs, fmt.Errorf("%w: NATS_TLS_CERT_FILE, NATS_TLS_KEY_FILE, and NATS_TLS_CA_FILE are required when NATS_MTLS_ENABLED=true", ErrInvalidValue))
		}
	}
	return errors.Join(errs...)
}

// ValidateForEnvironment enforces mandatory TLS 1.3 / mTLS and encrypted
// tls:// or wss:// NATS URLs in dev, staging, and prod (ADR-0012).
func (c NATSConfig) ValidateForEnvironment(env Environment) error {
	if !env.IsCloud() {
		return nil
	}
	var errs []error
	if !c.TLSEnabled {
		errs = append(errs, fmt.Errorf("%w: NATS_TLS_ENABLED must be true in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if !c.MTLSEnabled {
		errs = append(errs, fmt.Errorf("%w: NATS_MTLS_ENABLED must be true in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.TLSMinVersion) != tlsVersion13 {
		errs = append(errs, fmt.Errorf("%w: NATS_TLS_MIN_VERSION must be %q in cloud environment %q (got %q)", ErrInsecureCloudConfig, tlsVersion13, env, c.TLSMinVersion))
	}
	if c.TLSInsecureSkipVerify {
		errs = append(errs, fmt.Errorf("%w: NATS_TLS_INSECURE_SKIP_VERIFY must be false in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if c.TLSRequirePQ != nil && !*c.TLSRequirePQ {
		errs = append(errs, fmt.Errorf("%w: TLS_PQ_REQUIRED must be true for NATS in cloud environment %q (ADR-0024)", ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.TLSCertFile) == "" {
		errs = append(errs, fmt.Errorf("%w: NATS_TLS_CERT_FILE is required in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.TLSKeyFile) == "" {
		errs = append(errs, fmt.Errorf("%w: NATS_TLS_KEY_FILE is required in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.TLSCAFile) == "" {
		errs = append(errs, fmt.Errorf("%w: NATS_TLS_CA_FILE is required in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	urls, urlErr := parseNATSURLs(c.URL)
	if urlErr != nil {
		errs = append(errs, urlErr)
	} else {
		for _, u := range urls {
			if u.Scheme != "tls" && u.Scheme != "wss" {
				errs = append(errs, fmt.Errorf("%w: NATS_URL entry %q must use tls:// or wss:// in cloud environment %q", ErrInsecureCloudConfig, u.Redacted(), env))
			}
		}
	}
	return errors.Join(errs...)
}

func parseNATSURLs(raw string) ([]*url.URL, error) {
	parts := strings.Split(raw, ",")
	out := make([]*url.URL, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		u, err := url.Parse(trimmed)
		if err != nil || u.Host == "" {
			return nil, fmt.Errorf("%w: NATS_URL contains invalid server URL", ErrInvalidValue)
		}
		switch u.Scheme {
		case "nats", "tls", "ws", "wss":
			out = append(out, u)
		default:
			return nil, fmt.Errorf("%w: NATS_URL scheme %q must be one of nats, tls, ws, wss", ErrInvalidValue, u.Scheme)
		}
	}
	return out, nil
}

// TelemetryConfig configures OpenTelemetry OTLP/gRPC tracing, Prometheus
// /metrics exposition, sampling ratio, and mandatory cloud TLS 1.3 / mTLS
// observability transport (ADR-0004, ADR-0006, ADR-0012).
type TelemetryConfig struct {
	// OTLPEndpoint is the OTLP/gRPC collector address (host:port or URL).
	// Leaving it unset in local mode enables a clean no-op trace exporter.
	OTLPEndpoint string `env:"OTEL_EXPORTER_OTLP_ENDPOINT"`

	// OTLPInsecure enables plaintext OTLP export (otlptracegrpc.WithInsecure).
	// Strictly forbidden in dev, staging, and prod (ADR-0004, ADR-0012).
	OTLPInsecure bool `env:"OTEL_EXPORTER_OTLP_INSECURE" default:"false"`

	// OTLPTLSEnabled enables TLS on OTLP/gRPC export (mandatory true in cloud).
	OTLPTLSEnabled bool `env:"OTEL_EXPORTER_OTLP_TLS_ENABLED" default:"false"`

	// OTLPMTLSEnabled enables mTLS client authentication on OTLP/gRPC export
	// (mandatory true in cloud).
	OTLPMTLSEnabled bool `env:"OTEL_EXPORTER_OTLP_MTLS_ENABLED" default:"false"`

	// OTLPTLSMinVersion sets minimum TLS version for OTLP export ("1.2" or "1.3";
	// mandatory "1.3" in cloud).
	OTLPTLSMinVersion string `env:"OTEL_EXPORTER_OTLP_TLS_MIN_VERSION" default:"1.3"`

	// OTLPTLSCertFile is the PEM client certificate path for OTLP mTLS.
	OTLPTLSCertFile string `env:"OTEL_EXPORTER_OTLP_TLS_CERT_FILE"`

	// OTLPTLSKeyFile is the PEM private key path matching OTLPTLSCertFile.
	OTLPTLSKeyFile string `env:"OTEL_EXPORTER_OTLP_TLS_KEY_FILE"`

	// OTLPTLSCAFile is the PEM CA bundle path verifying the OTel Collector.
	OTLPTLSCAFile string `env:"OTEL_EXPORTER_OTLP_TLS_CA_FILE"`

	// OTLPTLSInsecureSkipVerify disables OTLP server verification (forbidden in cloud).
	OTLPTLSInsecureSkipVerify bool `env:"OTEL_EXPORTER_OTLP_TLS_INSECURE_SKIP_VERIFY" default:"false"`

	// OTLPTLSRequirePQ enforces Post-Quantum Hybrid TLS 1.3 key exchange on
	// OTLP/gRPC export (TLS_PQ_REQUIRED; nil defaults to true; mandatory true
	// in cloud per ADR-0024).
	OTLPTLSRequirePQ *bool `env:"TLS_PQ_REQUIRED" default:"true"`

	// OTLPTLSAllowPureMLKEM1024 optionally enables pure FIPS 203 tls.MLKEM1024
	// alongside hybrid post-quantum key exchanges for internal OTLP mTLS links.
	OTLPTLSAllowPureMLKEM1024 bool `env:"TLS_ALLOW_PURE_MLKEM1024" default:"false"`

	// TraceSampleRatio sets the ParentBased(TraceIDRatioBased) sampling ratio in [0.0, 1.0].
	TraceSampleRatio float64 `env:"OTEL_TRACE_SAMPLE_RATIO" default:"1.0"`

	// MetricsEnabled controls Prometheus /metrics exposition on AdminPort.
	MetricsEnabled bool `env:"TELEMETRY_METRICS_ENABLED" default:"true"`

	// MetricsTLSEnabled requires HTTPS / mTLS on the internal /metrics admin
	// server (mandatory true in cloud whenever MetricsEnabled is true).
	MetricsTLSEnabled bool `env:"TELEMETRY_METRICS_TLS_ENABLED" default:"false"`

	// AdminPort is the internal port exposing /healthz, /readyz, and /metrics (default 9090).
	AdminPort int `env:"TELEMETRY_ADMIN_PORT" default:"9090"`

	// ShutdownTimeout bounds graceful OTel exporter flushing on SIGTERM (default 5s).
	ShutdownTimeout time.Duration `env:"TELEMETRY_SHUTDOWN_TIMEOUT" default:"5s"`
}

// Validate checks [TelemetryConfig] port, sampling ratio, timeout, endpoint
// syntax, and TLS flag consistency.
func (c TelemetryConfig) Validate() error {
	var errs []error
	if math.IsNaN(c.TraceSampleRatio) || math.IsInf(c.TraceSampleRatio, 0) || c.TraceSampleRatio < 0 || c.TraceSampleRatio > 1 {
		errs = append(errs, fmt.Errorf("%w: OTEL_TRACE_SAMPLE_RATIO must be in [0.0, 1.0] (got %v)", ErrInvalidValue, c.TraceSampleRatio))
	}
	if err := validatePort("TELEMETRY_ADMIN_PORT", c.AdminPort); err != nil {
		errs = append(errs, err)
	}
	if err := validatePositiveDuration("TELEMETRY_SHUTDOWN_TIMEOUT", c.ShutdownTimeout); err != nil {
		errs = append(errs, err)
	}
	if err := validateTLSVersionSyntax("OTEL_EXPORTER_OTLP_TLS_MIN_VERSION", c.OTLPTLSMinVersion); err != nil {
		errs = append(errs, err)
	}
	if trimmed := strings.TrimSpace(c.OTLPEndpoint); trimmed != "" {
		if _, err := parseOTLPEndpoint(trimmed); err != nil {
			errs = append(errs, err)
		}
	}
	if c.OTLPInsecure && c.OTLPTLSEnabled {
		errs = append(errs, fmt.Errorf("%w: OTEL_EXPORTER_OTLP_INSECURE and OTEL_EXPORTER_OTLP_TLS_ENABLED cannot both be true", ErrInvalidValue))
	}
	if c.OTLPMTLSEnabled {
		if !c.OTLPTLSEnabled {
			errs = append(errs, fmt.Errorf("%w: OTEL_EXPORTER_OTLP_TLS_ENABLED must be true when OTEL_EXPORTER_OTLP_MTLS_ENABLED=true", ErrInvalidValue))
		}
		if strings.TrimSpace(c.OTLPTLSCertFile) == "" || strings.TrimSpace(c.OTLPTLSKeyFile) == "" || strings.TrimSpace(c.OTLPTLSCAFile) == "" {
			errs = append(errs, fmt.Errorf("%w: OTLP TLS cert, key, and CA files are required when OTEL_EXPORTER_OTLP_MTLS_ENABLED=true", ErrInvalidValue))
		}
	}
	return errors.Join(errs...)
}

// ValidateForEnvironment enforces encrypted TLS 1.3 / mTLS OTLP export and
// encrypted internal /metrics exposition across dev, staging, and prod
// (ADR-0004, ADR-0012).
func (c TelemetryConfig) ValidateForEnvironment(env Environment) error {
	if !env.IsCloud() {
		return nil
	}
	var errs []error
	if c.OTLPInsecure {
		errs = append(errs, fmt.Errorf("%w: OTEL_EXPORTER_OTLP_INSECURE must be false in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if !c.OTLPTLSEnabled {
		errs = append(errs, fmt.Errorf("%w: OTEL_EXPORTER_OTLP_TLS_ENABLED must be true in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if !c.OTLPMTLSEnabled {
		errs = append(errs, fmt.Errorf("%w: OTEL_EXPORTER_OTLP_MTLS_ENABLED must be true in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.OTLPTLSMinVersion) != tlsVersion13 {
		errs = append(errs, fmt.Errorf("%w: OTEL_EXPORTER_OTLP_TLS_MIN_VERSION must be %q in cloud environment %q (got %q)", ErrInsecureCloudConfig, tlsVersion13, env, c.OTLPTLSMinVersion))
	}
	if c.OTLPTLSInsecureSkipVerify {
		errs = append(errs, fmt.Errorf("%w: OTEL_EXPORTER_OTLP_TLS_INSECURE_SKIP_VERIFY must be false in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if c.OTLPTLSRequirePQ != nil && !*c.OTLPTLSRequirePQ {
		errs = append(errs, fmt.Errorf("%w: TLS_PQ_REQUIRED must be true for OTLP telemetry in cloud environment %q (ADR-0024)", ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.OTLPTLSCertFile) == "" || strings.TrimSpace(c.OTLPTLSKeyFile) == "" || strings.TrimSpace(c.OTLPTLSCAFile) == "" {
		errs = append(errs, fmt.Errorf("%w: OTEL_EXPORTER_OTLP_TLS_CERT_FILE, KEY_FILE, and CA_FILE are required in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if trimmed := strings.TrimSpace(c.OTLPEndpoint); trimmed != "" {
		scheme, parseErr := parseOTLPEndpoint(trimmed)
		if parseErr != nil {
			errs = append(errs, parseErr)
		} else if scheme == "http" || scheme == "grpc" {
			errs = append(errs, fmt.Errorf("%w: OTEL_EXPORTER_OTLP_ENDPOINT must not use plaintext scheme %q in cloud environment %q", ErrInsecureCloudConfig, scheme, env))
		}
	}
	if c.MetricsEnabled && !c.MetricsTLSEnabled {
		errs = append(errs, fmt.Errorf("%w: TELEMETRY_METRICS_TLS_ENABLED must be true when metrics are enabled in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	return errors.Join(errs...)
}

func parseOTLPEndpoint(raw string) (string, error) {
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			return "", fmt.Errorf("%w: OTEL_EXPORTER_OTLP_ENDPOINT %q is not a valid URL", ErrInvalidValue, raw)
		}
		switch u.Scheme {
		case "http", "https", "grpc", "grpcs":
			return u.Scheme, nil
		default:
			return "", fmt.Errorf("%w: OTEL_EXPORTER_OTLP_ENDPOINT scheme %q must be one of http, https, grpc, grpcs", ErrInvalidValue, u.Scheme)
		}
	}

	host, portStr, err := net.SplitHostPort(raw)
	if err != nil || strings.TrimSpace(host) == "" {
		return "", fmt.Errorf("%w: OTEL_EXPORTER_OTLP_ENDPOINT %q must be host:port or a valid URL", ErrInvalidValue, raw)
	}
	port, portErr := strconv.Atoi(portStr)
	if portErr != nil || port < minTCPPort || port > maxTCPPort {
		return "", fmt.Errorf("%w: OTEL_EXPORTER_OTLP_ENDPOINT %q has invalid port", ErrInvalidValue, raw)
	}
	return "", nil
}

// SysAdminAzureProvider selects the backend provider for Private Technical
// System Administration (ADR-0016).
type SysAdminAzureProvider string

const (
	// SysAdminProviderLocalMock uses an in-process mock backend strictly for
	// local Linux development and unit tests (rejected in cloud).
	SysAdminProviderLocalMock SysAdminAzureProvider = "local_mock"

	// SysAdminProviderLocalDocker inspects the local Docker Compose stack
	// strictly in ENVIRONMENT=local (rejected in cloud).
	SysAdminProviderLocalDocker SysAdminAzureProvider = "local_docker"

	// SysAdminProviderAzure targets live Microsoft Azure ARM / AKS resources
	// scoped strictly to rg-princesspink-<env>.
	SysAdminProviderAzure SysAdminAzureProvider = "azure"
)

// IsValid reports whether p is a defined [SysAdminAzureProvider].
func (p SysAdminAzureProvider) IsValid() bool {
	switch p {
	case SysAdminProviderLocalMock, SysAdminProviderLocalDocker, SysAdminProviderAzure:
		return true
	default:
		return false
	}
}

// UnmarshalText parses and normalizes a [SysAdminAzureProvider] case-insensitively.
func (p *SysAdminAzureProvider) UnmarshalText(text []byte) error {
	normalized := SysAdminAzureProvider(strings.ToLower(strings.TrimSpace(string(text))))
	if !normalized.IsValid() {
		return fmt.Errorf("%w: SYSADMIN_AZURE_PROVIDER %q must be one of local_mock, local_docker, azure", ErrInvalidValue, string(text))
	}
	*p = normalized
	return nil
}

// SysAdminAzureAuthMode selects how sysadmin-service authenticates to Azure
// ARM using its dedicated RG-scoped identity (ADR-0016).
type SysAdminAzureAuthMode string

const (
	// SysAdminAuthModeWorkloadIdentity authenticates via AKS Workload Identity
	// OIDC federation (id-princesspink-sysadmin-<env>) with zero static secrets.
	SysAdminAuthModeWorkloadIdentity SysAdminAzureAuthMode = "workload_identity"

	// SysAdminAuthModeServicePrincipalCert authenticates via a Key Vault CSI
	// mounted X.509 certificate wrapped in [Secret].
	SysAdminAuthModeServicePrincipalCert SysAdminAzureAuthMode = "service_principal_cert"

	// SysAdminAuthModeLocalMock disables cloud authentication strictly in
	// ENVIRONMENT=local (rejected in cloud).
	SysAdminAuthModeLocalMock SysAdminAzureAuthMode = "local_mock"

	// SysAdminAuthModeClientSecret represents a plaintext static client secret
	// mode, recognized strictly so cloud startup validation fails fast with
	// [ErrInsecureCloudConfig].
	SysAdminAuthModeClientSecret SysAdminAzureAuthMode = "client_secret"

	// SysAdminAuthModeStaticSecret is an alias for static secret authentication,
	// recognized strictly so cloud startup validation fails fast with
	// [ErrInsecureCloudConfig].
	SysAdminAuthModeStaticSecret SysAdminAzureAuthMode = "static_secret"
)

// IsValid reports whether m is a recognized [SysAdminAzureAuthMode].
func (m SysAdminAzureAuthMode) IsValid() bool {
	switch m {
	case SysAdminAuthModeWorkloadIdentity,
		SysAdminAuthModeServicePrincipalCert,
		SysAdminAuthModeLocalMock,
		SysAdminAuthModeClientSecret,
		SysAdminAuthModeStaticSecret:
		return true
	default:
		return false
	}
}

// UnmarshalText parses and normalizes a [SysAdminAzureAuthMode] case-insensitively.
func (m *SysAdminAzureAuthMode) UnmarshalText(text []byte) error {
	normalized := SysAdminAzureAuthMode(strings.ToLower(strings.TrimSpace(string(text))))
	if !normalized.IsValid() {
		return fmt.Errorf("%w: SYSADMIN_AZURE_AUTH_MODE %q must be one of workload_identity, service_principal_cert, local_mock", ErrInvalidValue, string(text))
	}
	*m = normalized
	return nil
}

// SysAdminAzureConfig holds dedicated Azure identity, blast-radius scope, MFA,
// and dual-approval configuration for Private Technical System Administration
// (ADR-0006, ADR-0016).
//
// In cloud environments (dev, staging, prod), [Load] and [ValidateCloudTLS]
// fail fast if local_mock/local_docker, plaintext static client secrets, or
// disabled REQUIRE_ADMIN_MFA are configured.
type SysAdminAzureConfig struct {
	// Provider selects "local_mock", "local_docker" (local only), or "azure"
	// (mandatory in dev, staging, and prod).
	Provider SysAdminAzureProvider `env:"SYSADMIN_AZURE_PROVIDER" default:"local_mock"`

	// AuthMode selects "workload_identity" or "service_principal_cert" in cloud.
	// "local_mock", "client_secret", and "static_secret" fail fast in cloud.
	AuthMode SysAdminAzureAuthMode `env:"SYSADMIN_AZURE_AUTH_MODE" default:"workload_identity"`

	// TenantID is the Entra ID tenant UUID (required in cloud).
	TenantID string `env:"SYSADMIN_AZURE_TENANT_ID"`

	// ClientID is the dedicated SysAdmin Managed Identity or App Registration
	// client UUID (required in cloud).
	ClientID string `env:"SYSADMIN_AZURE_CLIENT_ID"`

	// SubscriptionID is the Azure subscription UUID (required in cloud).
	SubscriptionID string `env:"SYSADMIN_AZURE_SUBSCRIPTION_ID"`

	// ResourceGroup restricts Azure RBAC scope strictly to rg-princesspink-<env>
	// (required in cloud).
	ResourceGroup string `env:"SYSADMIN_AZURE_RESOURCE_GROUP"`

	// ClientCertFile is the Key Vault CSI mounted PEM certificate path used when
	// AuthMode is "service_principal_cert".
	ClientCertFile string `env:"SYSADMIN_AZURE_CLIENT_CERT_FILE"`

	// ClientCert holds the trimmed certificate material automatically loaded from
	// SYSADMIN_AZURE_CLIENT_CERT_FILE via *_FILE indirection and redacted in logs.
	ClientCert Secret `env:"SYSADMIN_AZURE_CLIENT_CERT"`

	// ClientSecret binds any accidentally supplied SYSADMIN_AZURE_CLIENT_SECRET
	// (or SYSADMIN_AZURE_CLIENT_SECRET_FILE) so cloud validation always fails
	// fast without ever logging the value.
	ClientSecret Secret `env:"SYSADMIN_AZURE_CLIENT_SECRET"`

	// RequireAdminMFA enforces mandatory TOTP/WebAuthn MFA for SYSTEM_ADMIN
	// operations (mandatory true in dev, staging, and prod per ADR-0016).
	RequireAdminMFA bool `env:"REQUIRE_ADMIN_MFA" default:"false"`

	// RequireDualApproval enables two-person approval for HIGH_IMPACT_PROTECTED
	// (Tier H) actions when >= 2 SYSTEM_ADMIN accounts exist (ADR-0016).
	RequireDualApproval bool `env:"SYSADMIN_REQUIRE_DUAL_APPROVAL" default:"false"`
}

// Validate checks environment-independent [SysAdminAzureConfig] enum values
// and certificate completeness.
func (c SysAdminAzureConfig) Validate() error {
	var errs []error
	if !c.Provider.IsValid() {
		errs = append(errs, fmt.Errorf("%w: SYSADMIN_AZURE_PROVIDER %q is invalid", ErrInvalidValue, string(c.Provider)))
	}
	if !c.AuthMode.IsValid() {
		errs = append(errs, fmt.Errorf("%w: SYSADMIN_AZURE_AUTH_MODE %q is invalid", ErrInvalidValue, string(c.AuthMode)))
	}
	if c.AuthMode == SysAdminAuthModeServicePrincipalCert {
		if strings.TrimSpace(c.ClientCertFile) == "" {
			errs = append(errs, fmt.Errorf("%w: SYSADMIN_AZURE_CLIENT_CERT_FILE is required when SYSADMIN_AZURE_AUTH_MODE=service_principal_cert", ErrInvalidValue))
		}
		if c.ClientCert.IsEmpty() {
			errs = append(errs, fmt.Errorf("%w: SYSADMIN_AZURE_CLIENT_CERT material is required when SYSADMIN_AZURE_AUTH_MODE=service_principal_cert", ErrInvalidValue))
		}
	}
	return errors.Join(errs...)
}

// ValidateForEnvironment enforces ADR-0006 and ADR-0016 cloud guardrails,
// rejecting local_mock/local_docker providers, static client secrets, disabled
// REQUIRE_ADMIN_MFA, and incomplete Azure RG-scoped identity metadata in dev,
// staging, and prod.
func (c SysAdminAzureConfig) ValidateForEnvironment(env Environment) error {
	if !env.IsCloud() {
		return nil
	}
	var errs []error
	if c.Provider != SysAdminProviderAzure {
		errs = append(errs, fmt.Errorf("%w: SYSADMIN_AZURE_PROVIDER must be %q in cloud environment %q (got %q)", ErrInsecureCloudConfig, SysAdminProviderAzure, env, string(c.Provider)))
	}
	switch c.AuthMode {
	case SysAdminAuthModeWorkloadIdentity, SysAdminAuthModeServicePrincipalCert:
	default:
		errs = append(errs, fmt.Errorf("%w: SYSADMIN_AZURE_AUTH_MODE %q is forbidden in cloud environment %q (use workload_identity or service_principal_cert)", ErrInsecureCloudConfig, string(c.AuthMode), env))
	}
	if !c.ClientSecret.IsEmpty() {
		errs = append(errs, fmt.Errorf("%w: SYSADMIN_AZURE_CLIENT_SECRET static secret authentication is forbidden in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if !c.RequireAdminMFA {
		errs = append(errs, fmt.Errorf("%w: REQUIRE_ADMIN_MFA must be true in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.TenantID) == "" {
		errs = append(errs, fmt.Errorf("%w: SYSADMIN_AZURE_TENANT_ID is required in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.ClientID) == "" {
		errs = append(errs, fmt.Errorf("%w: SYSADMIN_AZURE_CLIENT_ID is required in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.SubscriptionID) == "" {
		errs = append(errs, fmt.Errorf("%w: SYSADMIN_AZURE_SUBSCRIPTION_ID is required in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if strings.TrimSpace(c.ResourceGroup) == "" {
		errs = append(errs, fmt.Errorf("%w: SYSADMIN_AZURE_RESOURCE_GROUP is required in cloud environment %q", ErrInsecureCloudConfig, env))
	}
	if c.AuthMode == SysAdminAuthModeServicePrincipalCert {
		if strings.TrimSpace(c.ClientCertFile) == "" || c.ClientCert.IsEmpty() {
			errs = append(errs, fmt.Errorf("%w: SYSADMIN_AZURE_CLIENT_CERT_FILE must mount a valid certificate in cloud environment %q", ErrInsecureCloudConfig, env))
		}
	}
	return errors.Join(errs...)
}
