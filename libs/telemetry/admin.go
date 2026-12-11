// SPDX-License-Identifier: BSD-3-Clause

package telemetry

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ladrost/princesspink/libs/config"
)

const (
	// DefaultAdminHost is the default bind address for the internal admin server.
	DefaultAdminHost = "0.0.0.0"

	// DefaultAdminPort is the default internal management port serving /healthz,
	// /readyz, and /metrics (ADR-0004, ADR-0018).
	DefaultAdminPort = 9090

	// DefaultReadinessTimeout bounds parallel dependency check execution inside
	// /readyz so Kubernetes startupProbe periodSeconds: 1 probes complete rapidly
	// during Eco Modus pod wake-ups (ADR-0018).
	DefaultReadinessTimeout = 800 * time.Millisecond

	// DefaultAdminReadTimeout bounds full request reads on the internal admin server.
	DefaultAdminReadTimeout = 15 * time.Second

	// DefaultAdminReadHeaderTimeout bounds request header reads on the admin server.
	DefaultAdminReadHeaderTimeout = 5 * time.Second

	// DefaultAdminWriteTimeout bounds response writes on the internal admin server.
	DefaultAdminWriteTimeout = 30 * time.Second

	// DefaultAdminIdleTimeout bounds keep-alive idle connections on the admin server.
	DefaultAdminIdleTimeout = 60 * time.Second
)

// CheckFunc validates a single readiness dependency (for example, PostgreSQL
// ping, NATS connection health, or mounted SQLite reference DB integrity).
// Implementations must respect ctx cancellation and return nil when healthy.
type CheckFunc func(ctx context.Context) error

// HealthResponse is the JSON payload returned by GET /healthz carrying process
// identity and embedded service_version metadata (ADR-0004, ADR-0008).
type HealthResponse struct {
	// Status is always "ok" while the process is alive.
	Status string `json:"status"`

	// ServiceName is the canonical microservice name from config.ServiceInfo.
	ServiceName string `json:"service_name"`

	// ServiceVersion is the embedded semantic version from services/<svc>/VERSION.
	ServiceVersion string `json:"service_version"`

	// ServiceNamespace is the Kubernetes namespace and private subnet domain.
	ServiceNamespace string `json:"service_namespace"`

	// Environment is the deployment tier (local, dev, staging, or prod).
	Environment string `json:"environment"`

	// ServiceInstanceID identifies the pod or host instance.
	ServiceInstanceID string `json:"service_instance_id"`

	// GitCommit is the short commit SHA embedded at link time.
	GitCommit string `json:"git_commit"`

	// BuildDate is the UTC RFC 3339 build timestamp embedded at link time.
	BuildDate string `json:"build_date"`

	// PID is the current Linux process identifier.
	PID int `json:"pid"`
}

// ReadinessResponse is the JSON payload returned by GET /readyz (ADR-0004,
// ADR-0018).
type ReadinessResponse struct {
	// Status is "ready", "not_ready", or "draining".
	Status string `json:"status"`

	// Ready reports whether the service is ready to receive traffic.
	Ready bool `json:"ready"`

	// ServiceName is the canonical microservice name.
	ServiceName string `json:"service_name"`

	// ServiceVersion is the embedded semantic version.
	ServiceVersion string `json:"service_version"`

	// Checks maps each registered dependency check name to "ok" or "unhealthy".
	// Raw underlying errors are intentionally omitted so /readyz never leaks
	// connection strings, credentials, or internal stack traces.
	Checks map[string]string `json:"checks,omitempty"`
}

type probeOptions struct {
	readinessTimeout time.Duration
	logger           *slog.Logger
}

// ProbeOption customizes a [ProbeRegistry].
type ProbeOption func(*probeOptions)

// WithReadinessTimeout overrides the per-request deadline applied when /readyz
// executes registered dependency checks (default [DefaultReadinessTimeout],
// 800 ms, to stay below Kubernetes startupProbe periodSeconds: 1).
func WithReadinessTimeout(timeout time.Duration) ProbeOption {
	return func(o *probeOptions) {
		if timeout > 0 {
			o.readinessTimeout = timeout
		}
	}
}

// WithProbeLogger attaches a structured [*slog.Logger] for reporting internal
// probe response write failures or recovered check panics. Passing nil falls
// back to a discard logger.
func WithProbeLogger(logger *slog.Logger) ProbeOption {
	return func(o *probeOptions) {
		if logger != nil {
			o.logger = logger
		}
	}
}

// ProbeRegistry manages liveness (/healthz) metadata, fast parallel readiness
// dependency checks (/readyz), and an atomic SIGTERM drain trigger
// ([ProbeRegistry.MarkNotReady]) per ADR-0004 and ADR-0018.
//
// All methods on ProbeRegistry are safe for concurrent use.
type ProbeRegistry struct {
	service          config.ServiceInfo
	build            config.BuildInfo
	instanceID       string
	readinessTimeout time.Duration
	logger           *slog.Logger

	notReady atomic.Bool

	mu     sync.RWMutex
	checks map[string]CheckFunc
}

// NewProbeRegistry constructs a [ProbeRegistry] populated with service
// identity and normalized [config.BuildInfo].
func NewProbeRegistry(service config.ServiceInfo, buildInfo config.BuildInfo, opts ...ProbeOption) *ProbeRegistry {
	options := probeOptions{
		readinessTimeout: DefaultReadinessTimeout,
		logger:           slog.New(slog.DiscardHandler),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}

	instanceID := strings.TrimSpace(service.InstanceID)
	if instanceID == "" {
		instanceID = resolveHostname()
	}

	namespace := strings.TrimSpace(service.Namespace)
	if namespace == "" {
		namespace = "default"
	}

	normService := service
	normService.Name = strings.TrimSpace(service.Name)
	normService.Namespace = namespace
	normService.InstanceID = instanceID

	return &ProbeRegistry{
		service:          normService,
		build:            config.NewBuildInfo(buildInfo.Version, buildInfo.Commit, buildInfo.BuildDate),
		instanceID:       instanceID,
		readinessTimeout: options.readinessTimeout,
		logger:           options.logger,
		checks:           make(map[string]CheckFunc),
	}
}

// RegisterReadinessCheck registers or replaces a named dependency check
// executed on GET /readyz. Name must be non-empty and check must be non-nil,
// otherwise [ErrInvalidReadinessCheck] is returned.
func (p *ProbeRegistry) RegisterReadinessCheck(name string, check CheckFunc) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return fmt.Errorf("%w: readiness check name must not be empty", ErrInvalidReadinessCheck)
	}
	if check == nil {
		return fmt.Errorf("%w: readiness check %q must not be nil", ErrInvalidReadinessCheck, trimmed)
	}

	p.mu.Lock()
	p.checks[trimmed] = check
	p.mu.Unlock()
	return nil
}

// MarkNotReady atomically marks the service as draining so GET /readyz
// immediately returns HTTP 503 Service Unavailable without waiting for
// dependency checks (ADR-0018). MarkNotReady is idempotent and safe to call
// concurrently from SIGTERM handlers.
func (p *ProbeRegistry) MarkNotReady() {
	p.notReady.Store(true)
}

// IsReady reports whether [ProbeRegistry.MarkNotReady] has not yet been
// triggered. It does not invoke registered dependency checks.
func (p *ProbeRegistry) IsReady() bool {
	return !p.notReady.Load()
}

// CheckReadiness evaluates readiness immediately: if [ProbeRegistry.MarkNotReady]
// has been called it returns (false, "draining", nil) without running checks;
// otherwise it executes all registered [CheckFunc] callbacks in parallel
// bounded by the configured readiness timeout.
func (p *ProbeRegistry) CheckReadiness(ctx context.Context) (bool, string, map[string]string) {
	if p.notReady.Load() {
		return false, "draining", nil
	}

	if ctx == nil {
		ctx = context.Background()
	}

	p.mu.RLock()
	snapshot := make(map[string]CheckFunc, len(p.checks))
	maps.Copy(snapshot, p.checks)
	p.mu.RUnlock()

	if len(snapshot) == 0 {
		return true, "ready", nil
	}

	checkCtx, cancel := context.WithTimeout(ctx, p.readinessTimeout)
	defer cancel()

	type checkResult struct {
		name string
		ok   bool
	}

	resultsCh := make(chan checkResult, len(snapshot))
	var wg sync.WaitGroup
	for name, fn := range snapshot {
		wg.Add(1)
		go func(checkName string, checkFn CheckFunc) {
			defer wg.Done()
			ok := p.runCheckSafely(checkCtx, checkName, checkFn)
			resultsCh <- checkResult{name: checkName, ok: ok}
		}(name, fn)
	}

	wg.Wait()
	close(resultsCh)

	// Re-check atomic drain trigger in case SIGTERM fired while checks ran.
	if p.notReady.Load() {
		return false, "draining", nil
	}

	statuses := make(map[string]string, len(snapshot))
	allHealthy := true
	for res := range resultsCh {
		if res.ok {
			statuses[res.name] = "ok"
		} else {
			statuses[res.name] = "unhealthy"
			allHealthy = false
		}
	}

	if !allHealthy {
		return false, "not_ready", statuses
	}
	return true, "ready", statuses
}

func (p *ProbeRegistry) runCheckSafely(ctx context.Context, name string, fn CheckFunc) (healthy bool) {
	defer func() {
		if recovered := recover(); recovered != nil {
			p.logger.ErrorContext(ctx, "readiness check panicked",
				slog.String("check_name", name),
			)
			healthy = false
		}
	}()
	return fn(ctx) == nil
}

// HealthHandler returns an [http.Handler] serving GET/HEAD /healthz with
// process identity and embedded service_version metadata (ADR-0004).
// Liveness continues returning HTTP 200 OK even after [ProbeRegistry.MarkNotReady]
// so Kubernetes does not kill a pod while it is gracefully draining on SIGTERM.
func (p *ProbeRegistry) HealthHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowProbeMethod(w, r) {
			return
		}
		resp := HealthResponse{
			Status:            "ok",
			ServiceName:       p.service.Name,
			ServiceVersion:    p.build.Version,
			ServiceNamespace:  p.service.Namespace,
			Environment:       p.service.Environment.String(),
			ServiceInstanceID: p.instanceID,
			GitCommit:         p.build.Commit,
			BuildDate:         p.build.BuildDate,
			PID:               os.Getpid(),
		}
		p.writeJSON(r.Context(), w, r.Method, http.StatusOK, resp)
	})
}

// ReadyHandler returns an [http.Handler] serving GET/HEAD /readyz. It returns
// HTTP 200 OK when not draining and all registered dependency checks succeed,
// or HTTP 503 Service Unavailable immediately upon [ProbeRegistry.MarkNotReady]
// or whenever any registered dependency check fails or times out (ADR-0018).
func (p *ProbeRegistry) ReadyHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowProbeMethod(w, r) {
			return
		}
		ready, state, checks := p.CheckReadiness(r.Context())
		statusCode := http.StatusOK
		if !ready {
			statusCode = http.StatusServiceUnavailable
		}
		resp := ReadinessResponse{
			Status:         state,
			Ready:          ready,
			ServiceName:    p.service.Name,
			ServiceVersion: p.build.Version,
			Checks:         checks,
		}
		p.writeJSON(r.Context(), w, r.Method, statusCode, resp)
	})
}

func (p *ProbeRegistry) writeJSON(ctx context.Context, w http.ResponseWriter, method string, statusCode int, payload any) {
	body, err := json.Marshal(payload)
	if err != nil {
		p.logger.ErrorContext(ctx, "failed to encode probe response", slog.String("error", err.Error()))
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	body = append(body, '\n')

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(statusCode)
	if method == http.MethodHead {
		return
	}
	if _, writeErr := w.Write(body); writeErr != nil {
		p.logger.DebugContext(ctx, "failed to write probe response", slog.String("error", writeErr.Error()))
	}
}

func allowProbeMethod(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	w.Header().Set("Allow", "GET, HEAD")
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
	return false
}

// AdminConfig configures the internal-only observability and Eco Modus probe
// server exposing /healthz, /readyz, and /metrics (default port 9090;
// ADR-0004, ADR-0012, ADR-0018).
//
// In cloud environments (dev, staging, and prod), TLS 1.3 and mutual TLS
// client authentication are mandatory and verified fail-fast before any
// listener opens.
type AdminConfig struct {
	// Host is the network interface address to bind (default "0.0.0.0").
	Host string

	// Environment is the deployment tier governing cloud mTLS enforcement.
	Environment config.Environment

	// TLSMinVersion sets the minimum TLS version ("1.2" or "1.3"; mandatory "1.3" in cloud).
	TLSMinVersion string

	// TLSCertFile is the PEM server certificate path for HTTPS/mTLS.
	TLSCertFile string

	// TLSKeyFile is the PEM server private key path matching TLSCertFile.
	TLSKeyFile string

	// TLSCAFile is the PEM CA bundle path used to verify mTLS scrape/probe clients.
	TLSCAFile string

	// TLSRequirePQ enforces Post-Quantum Hybrid TLS 1.3 key exchange
	// (SecP384r1MLKEM1024, X25519MLKEM768, SecP256r1MLKEM768, optional
	// MLKEM1024). Nil defaults to true; setting false fails fast with
	// [ErrInsecureCloudConfig] in dev, staging, and prod (ADR-0024).
	TLSRequirePQ *bool

	// Port is the internal TCP port (default 9090).
	Port int

	// ReadTimeout bounds total HTTP request read duration (default 15s).
	ReadTimeout time.Duration

	// ReadHeaderTimeout bounds HTTP header read duration (default 5s).
	ReadHeaderTimeout time.Duration

	// WriteTimeout bounds HTTP response write duration (default 30s).
	WriteTimeout time.Duration

	// IdleTimeout bounds keep-alive idle connection duration (default 60s).
	IdleTimeout time.Duration

	// ShutdownTimeout bounds graceful admin server shutdown (default 5s).
	ShutdownTimeout time.Duration

	// MetricsEnabled controls whether /metrics is mounted when a metrics handler
	// is supplied.
	MetricsEnabled bool

	// MetricsTLSEnabled reflects TELEMETRY_METRICS_TLS_ENABLED (mandatory true
	// in cloud whenever MetricsEnabled is true).
	MetricsTLSEnabled bool

	// TLSEnabled enables HTTPS on the internal admin server (mandatory true in cloud).
	TLSEnabled bool

	// MTLSEnabled requires verified client certificates on the internal admin
	// server (mandatory true in cloud).
	MTLSEnabled bool

	// TLSInsecureSkipVerify is forbidden in cloud environments.
	TLSInsecureSkipVerify bool

	// TLSAllowPureMLKEM1024 optionally appends pure FIPS 203 [tls.MLKEM1024]
	// alongside hybrid post-quantum key exchanges for internal AKS mTLS scrapes.
	TLSAllowPureMLKEM1024 bool
}

// Validate checks [AdminConfig] port bounds, timeouts, and TLS / cloud mTLS
// invariants fail-fast (ADR-0004, ADR-0012).
func (c AdminConfig) Validate() error {
	var errs []error
	if !c.Environment.IsValid() {
		errs = append(errs, fmt.Errorf("%w: admin ENVIRONMENT %q must be one of local, dev, staging, prod", ErrInvalidConfig, string(c.Environment)))
	}
	if c.Port < 0 || c.Port > maxTCPPort {
		errs = append(errs, fmt.Errorf("%w: admin port must be in [0, %d] (got %d)", ErrInvalidConfig, maxTCPPort, c.Port))
	}
	if c.ReadTimeout < 0 {
		errs = append(errs, fmt.Errorf("%w: admin ReadTimeout must be >= 0 (got %s)", ErrInvalidConfig, c.ReadTimeout))
	}
	if c.ReadHeaderTimeout < 0 {
		errs = append(errs, fmt.Errorf("%w: admin ReadHeaderTimeout must be >= 0 (got %s)", ErrInvalidConfig, c.ReadHeaderTimeout))
	}
	if c.WriteTimeout < 0 {
		errs = append(errs, fmt.Errorf("%w: admin WriteTimeout must be >= 0 (got %s)", ErrInvalidConfig, c.WriteTimeout))
	}
	if c.IdleTimeout < 0 {
		errs = append(errs, fmt.Errorf("%w: admin IdleTimeout must be >= 0 (got %s)", ErrInvalidConfig, c.IdleTimeout))
	}
	if c.ShutdownTimeout < 0 {
		errs = append(errs, fmt.Errorf("%w: admin ShutdownTimeout must be >= 0 (got %s)", ErrInvalidConfig, c.ShutdownTimeout))
	}
	if _, err := config.ParseTLSMinVersion(c.TLSMinVersion); err != nil {
		errs = append(errs, fmt.Errorf("%w: %w", ErrInvalidConfig, err))
	}

	if c.TLSEnabled {
		if strings.TrimSpace(c.TLSCertFile) == "" {
			errs = append(errs, fmt.Errorf("%w: admin TLS cert file is required when TLSEnabled=true", ErrInvalidConfig))
		}
		if strings.TrimSpace(c.TLSKeyFile) == "" {
			errs = append(errs, fmt.Errorf("%w: admin TLS key file is required when TLSEnabled=true", ErrInvalidConfig))
		}
	}
	if c.MTLSEnabled {
		if !c.TLSEnabled {
			errs = append(errs, fmt.Errorf("%w: admin TLSEnabled must be true when MTLSEnabled=true", ErrInvalidConfig))
		}
		if strings.TrimSpace(c.TLSCAFile) == "" {
			errs = append(errs, fmt.Errorf("%w: admin TLS CA file is required when MTLSEnabled=true", ErrInvalidConfig))
		}
	}

	if c.Environment.IsCloud() {
		if !c.TLSEnabled {
			errs = append(errs, fmt.Errorf("%w: %w: internal admin server TLS must be enabled in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, c.Environment))
		}
		if !c.MTLSEnabled {
			errs = append(errs, fmt.Errorf("%w: %w: internal admin server mTLS must be enabled in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, c.Environment))
		}
		if strings.TrimSpace(c.TLSMinVersion) != "" && strings.TrimSpace(c.TLSMinVersion) != tlsVersion13 {
			errs = append(errs, fmt.Errorf("%w: %w: internal admin server TLS minimum version must be 1.3 in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, c.Environment))
		}
		if c.TLSInsecureSkipVerify {
			errs = append(errs, fmt.Errorf("%w: %w: internal admin server TLSInsecureSkipVerify is forbidden in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, c.Environment))
		}
		if c.TLSRequirePQ != nil && !*c.TLSRequirePQ {
			errs = append(errs, fmt.Errorf("%w: %w: internal admin server TLS_PQ_REQUIRED must be true in cloud environment %q (ADR-0024)", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, c.Environment))
		}
		if strings.TrimSpace(c.TLSCertFile) == "" || strings.TrimSpace(c.TLSKeyFile) == "" || strings.TrimSpace(c.TLSCAFile) == "" {
			errs = append(errs, fmt.Errorf("%w: %w: internal admin server TLS cert, key, and CA files are required in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, c.Environment))
		}
		if c.MetricsEnabled && !c.MetricsTLSEnabled {
			errs = append(errs, fmt.Errorf("%w: %w: TELEMETRY_METRICS_TLS_ENABLED must be true in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, c.Environment))
		}
	}

	return errors.Join(errs...)
}

type adminOptions struct {
	logger       *slog.Logger
	hostOverride *string
	portOverride *int
	tlsOverride  *tlsSettings
}

// AdminOption customizes an [AdminServer] constructed via [NewAdminServer] or
// [Runtime.NewAdminServer].
type AdminOption func(*adminOptions)

// WithAdminLogger attaches a structured [*slog.Logger] for admin server error
// logging. Passing nil falls back to a discard logger.
func WithAdminLogger(logger *slog.Logger) AdminOption {
	return func(o *adminOptions) {
		if logger != nil {
			o.logger = logger
		}
	}
}

// WithAdminAddr overrides the host and port bound by [AdminServer]. A port of
// 0 requests an ephemeral OS-assigned port (useful in tests).
func WithAdminAddr(host string, port int) AdminOption {
	return func(o *adminOptions) {
		h := strings.TrimSpace(host)
		o.hostOverride = &h
		p := port
		o.portOverride = &p
	}
}

// WithAdminTLS overrides TLS 1.3 / mTLS certificate paths for [AdminServer].
func WithAdminTLS(certFile, keyFile, caFile string, mtls bool) AdminOption {
	return func(o *adminOptions) {
		o.tlsOverride = &tlsSettings{
			enabled:     true,
			mtlsEnabled: mtls,
			minVersion:  tlsVersion13,
			certFile:    certFile,
			keyFile:     keyFile,
			caFile:      caFile,
		}
	}
}

// AdminServer serves PrincessPink's internal-only /healthz, /readyz, and
// /metrics endpoints on port 9090 (or configured AdminPort) over HTTP locally
// and mandatory HTTPS TLS 1.3 / mTLS in cloud environments (ADR-0004,
// ADR-0012, ADR-0018).
type AdminServer struct {
	server          *http.Server
	probes          *ProbeRegistry
	tlsConfig       *tls.Config
	shutdownTimeout time.Duration
	logger          *slog.Logger
}

// NewAdminServer constructs a validated [AdminServer] mounting /healthz,
// /readyz, and (when enabled and non-nil) /metrics.
//
// In cloud environments (dev, staging, and prod), NewAdminServer enforces
// mandatory TLS 1.3 and mTLS fail-fast before returning.
func NewAdminServer(cfg AdminConfig, probes *ProbeRegistry, metricsHandler http.Handler, opts ...AdminOption) (*AdminServer, error) {
	if probes == nil {
		return nil, fmt.Errorf("%w: probe registry must not be nil", ErrInvalidConfig)
	}

	options := adminOptions{
		logger: slog.New(slog.DiscardHandler),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}

	normalized := cfg
	if options.hostOverride != nil && *options.hostOverride != "" {
		normalized.Host = *options.hostOverride
	}
	if strings.TrimSpace(normalized.Host) == "" {
		normalized.Host = DefaultAdminHost
	}
	if options.portOverride != nil {
		normalized.Port = *options.portOverride
	} else if normalized.Port == 0 {
		normalized.Port = DefaultAdminPort
	}
	if options.tlsOverride != nil {
		normalized.TLSEnabled = options.tlsOverride.enabled
		normalized.MTLSEnabled = options.tlsOverride.mtlsEnabled
		normalized.TLSMinVersion = options.tlsOverride.minVersion
		normalized.TLSCertFile = options.tlsOverride.certFile
		normalized.TLSKeyFile = options.tlsOverride.keyFile
		normalized.TLSCAFile = options.tlsOverride.caFile
		if normalized.MetricsEnabled {
			normalized.MetricsTLSEnabled = options.tlsOverride.enabled
		}
	}

	if err := normalized.Validate(); err != nil {
		return nil, err
	}

	var tlsCfg *tls.Config
	if normalized.TLSEnabled {
		var err error
		tlsCfg, err = buildServerTLSConfig(normalized.Environment, tlsSettings{
			enabled:            normalized.TLSEnabled,
			mtlsEnabled:        normalized.MTLSEnabled,
			minVersion:         normalized.TLSMinVersion,
			certFile:           normalized.TLSCertFile,
			keyFile:            normalized.TLSKeyFile,
			caFile:             normalized.TLSCAFile,
			requirePQ:          normalized.TLSRequirePQ,
			allowPureMLKEM1024: normalized.TLSAllowPureMLKEM1024,
		})
		if err != nil {
			return nil, err
		}
	}

	readTimeout := normalized.ReadTimeout
	if readTimeout == 0 {
		readTimeout = DefaultAdminReadTimeout
	}
	readHeaderTimeout := normalized.ReadHeaderTimeout
	if readHeaderTimeout == 0 {
		readHeaderTimeout = DefaultAdminReadHeaderTimeout
	}
	writeTimeout := normalized.WriteTimeout
	if writeTimeout == 0 {
		writeTimeout = DefaultAdminWriteTimeout
	}
	idleTimeout := normalized.IdleTimeout
	if idleTimeout == 0 {
		idleTimeout = DefaultAdminIdleTimeout
	}
	shutdownTimeout := normalized.ShutdownTimeout
	if shutdownTimeout == 0 {
		shutdownTimeout = DefaultShutdownTimeout
	}

	mux := http.NewServeMux()
	mux.Handle("/healthz", probes.HealthHandler())
	mux.Handle("/readyz", probes.ReadyHandler())
	if normalized.MetricsEnabled && metricsHandler != nil {
		mux.Handle("/metrics", metricsHandler)
	}

	httpServer := &http.Server{
		Addr:              net.JoinHostPort(normalized.Host, strconv.Itoa(normalized.Port)),
		Handler:           mux,
		TLSConfig:         tlsCfg,
		ReadTimeout:       readTimeout,
		ReadHeaderTimeout: readHeaderTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		ErrorLog:          slog.NewLogLogger(options.logger.Handler(), slog.LevelWarn),
	}

	return &AdminServer{
		server:          httpServer,
		probes:          probes,
		tlsConfig:       tlsCfg,
		shutdownTimeout: shutdownTimeout,
		logger:          options.logger,
	}, nil
}

// Addr returns the configured host:port address for the internal admin server.
func (s *AdminServer) Addr() string {
	return s.server.Addr
}

// Handler returns the underlying [http.Handler] serving /healthz, /readyz, and
// /metrics for direct inspection or httptest integration.
func (s *AdminServer) Handler() http.Handler {
	return s.server.Handler
}

// TLSEnabled reports whether the internal admin server requires TLS / HTTPS.
func (s *AdminServer) TLSEnabled() bool {
	return s.tlsConfig != nil
}

// MTLSEnabled reports whether the internal admin server enforces client
// certificate verification.
func (s *AdminServer) MTLSEnabled() bool {
	return s.tlsConfig != nil && s.tlsConfig.ClientAuth == tls.RequireAndVerifyClientCert
}

// RegisterReadinessCheck registers a named dependency check on the underlying
// [ProbeRegistry].
func (s *AdminServer) RegisterReadinessCheck(name string, check CheckFunc) error {
	return s.probes.RegisterReadinessCheck(name, check)
}

// MarkNotReady immediately flips GET /readyz to HTTP 503 Service Unavailable
// ahead of graceful SIGTERM draining (ADR-0018).
func (s *AdminServer) MarkNotReady() {
	s.probes.MarkNotReady()
}

// IsReady reports whether [AdminServer.MarkNotReady] has not yet been called.
func (s *AdminServer) IsReady() bool {
	return s.probes.IsReady()
}

// ListenAndServe opens a TCP listener on [AdminServer.Addr] using ctx and
// serves requests until [AdminServer.Shutdown] is invoked, returning nil on
// clean [http.ErrServerClosed].
func (s *AdminServer) ListenAndServe(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", s.server.Addr)
	if err != nil {
		return fmt.Errorf("listen admin server %s: %w", s.server.Addr, err)
	}
	return s.Serve(ln)
}

// Serve accepts incoming connections on ln, wrapping with TLS 1.3 / mTLS when
// enabled. It returns nil when shut down cleanly via [AdminServer.Shutdown].
func (s *AdminServer) Serve(ln net.Listener) error {
	var err error
	if s.tlsConfig != nil {
		// Certificates are already loaded in s.server.TLSConfig.
		err = s.server.ServeTLS(ln, "", "")
	} else {
		err = s.server.Serve(ln)
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Shutdown immediately marks /readyz not-ready (HTTP 503) and gracefully
// drains in-flight admin requests within ctx or the configured shutdown
// timeout, whichever expires first.
func (s *AdminServer) Shutdown(ctx context.Context) error {
	s.probes.MarkNotReady()

	if ctx == nil {
		ctx = context.Background()
	}
	shutdownCtx, cancel := context.WithTimeout(ctx, s.shutdownTimeout)
	defer cancel()

	if err := s.server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown admin server: %w", err)
	}
	return nil
}

func resolveHostname() string {
	hostname, err := os.Hostname()
	if err != nil || strings.TrimSpace(hostname) == "" {
		return "unknown"
	}
	return strings.TrimSpace(hostname)
}
