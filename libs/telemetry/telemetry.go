// SPDX-License-Identifier: BSD-3-Clause

package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/prometheus/otlptranslator"
	otelruntime "go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/credentials"

	"github.com/ladrost/princesspink/libs/config"
)

const (
	// DefaultShutdownTimeout is the default bounded deadline applied by
	// [Runtime.Shutdown] when flushing spans and metrics on SIGTERM (ADR-0004,
	// ADR-0018).
	DefaultShutdownTimeout = 5 * time.Second

	// AttrDeploymentEnvironment is the ADR-0004 OpenTelemetry resource attribute
	// key ("deployment.environment"), emitted alongside semconv's
	// deployment.environment.name for collector and dashboard compatibility.
	AttrDeploymentEnvironment = attribute.Key("deployment.environment")

	minTCPPort = 1
	maxTCPPort = 65535
)

// Config bundles service identity, OpenTelemetry/Prometheus operational
// configuration, and optional internal admin listener settings consumed by
// [Init] (ADR-0004, ADR-0006, ADR-0012).
type Config struct {
	// Service supplies service.name, service.namespace, deployment.environment,
	// and optional service.instance.id.
	Service config.ServiceInfo

	// Telemetry configures OTLP/gRPC tracing export, sampling ratio, Prometheus
	// exposition, admin port, and shutdown timeout.
	Telemetry config.TelemetryConfig

	// Server optionally supplies bind host, HTTP server timeouts, and server
	// TLS 1.3 / mTLS certificate paths for [Runtime.NewAdminServer].
	Server config.ServerConfig
}

type initOptions struct {
	spanExporter    sdktrace.SpanExporter
	syncSpanProc    bool
	metricReaders   []sdkmetric.Reader
	promRegistry    *prometheus.Registry
	registerGlobals bool
	runtimeMetrics  bool
	logger          *slog.Logger
	readinessWindow time.Duration
	validationErrs  []error
}

// Option customizes [Init].
type Option func(*initOptions)

// WithSpanExporter installs an explicit [sdktrace.SpanExporter] instead of
// constructing an OTLP/gRPC exporter (for example, tracetest.InMemoryExporter
// in unit tests). Passing nil causes [Init] to fail with [ErrInvalidConfig].
func WithSpanExporter(exporter sdktrace.SpanExporter) Option {
	return func(o *initOptions) {
		if exporter == nil {
			o.validationErrs = append(o.validationErrs, fmt.Errorf("%w: span exporter must not be nil", ErrInvalidConfig))
			return
		}
		o.spanExporter = exporter
	}
}

// WithSyncSpanProcessor exports completed spans synchronously instead of
// batching them asynchronously. Intended strictly for deterministic unit tests.
func WithSyncSpanProcessor() Option {
	return func(o *initOptions) {
		o.syncSpanProc = true
	}
}

// WithMetricReader attaches an additional [sdkmetric.Reader] (for example,
// sdkmetric.NewManualReader in tests) to the initialized [sdkmetric.MeterProvider].
// Passing nil causes [Init] to fail with [ErrInvalidConfig].
func WithMetricReader(reader sdkmetric.Reader) Option {
	return func(o *initOptions) {
		if reader == nil {
			o.validationErrs = append(o.validationErrs, fmt.Errorf("%w: metric reader must not be nil", ErrInvalidConfig))
			return
		}
		o.metricReaders = append(o.metricReaders, reader)
	}
}

// WithPrometheusRegistry binds the OpenTelemetry Prometheus exporter to reg
// instead of allocating a fresh dedicated [*prometheus.Registry]. Passing nil
// causes [Init] to fail with [ErrInvalidConfig].
func WithPrometheusRegistry(reg *prometheus.Registry) Option {
	return func(o *initOptions) {
		if reg == nil {
			o.validationErrs = append(o.validationErrs, fmt.Errorf("%w: prometheus registry must not be nil", ErrInvalidConfig))
			return
		}
		o.promRegistry = reg
	}
}

// WithRegisterGlobals controls whether [Init] installs the created
// TracerProvider, MeterProvider, and W3C TextMapPropagator as process-wide
// OpenTelemetry globals (defaults to true). Set to false in isolated parallel
// tests that should not mutate global providers.
func WithRegisterGlobals(enabled bool) Option {
	return func(o *initOptions) {
		o.registerGlobals = enabled
	}
}

// WithRuntimeMetrics controls automatic Go runtime metric registration via
// go.opentelemetry.io/contrib/instrumentation/runtime when metrics are enabled
// (defaults to true per ADR-0004).
func WithRuntimeMetrics(enabled bool) Option {
	return func(o *initOptions) {
		o.runtimeMetrics = enabled
	}
}

// WithLogger injects a structured [*slog.Logger] used by [ProbeRegistry] and
// [Runtime.NewAdminServer]. Passing nil causes [Init] to fail with
// [ErrInvalidConfig].
func WithLogger(logger *slog.Logger) Option {
	return func(o *initOptions) {
		if logger == nil {
			o.validationErrs = append(o.validationErrs, fmt.Errorf("%w: logger must not be nil", ErrInvalidConfig))
			return
		}
		o.logger = logger
	}
}

// WithProbeReadinessTimeout overrides the per-request deadline applied when
// /readyz runs registered dependency checks (default [DefaultReadinessTimeout]).
func WithProbeReadinessTimeout(timeout time.Duration) Option {
	return func(o *initOptions) {
		if timeout <= 0 {
			o.validationErrs = append(o.validationErrs, fmt.Errorf("%w: readiness timeout must be > 0 (got %s)", ErrInvalidConfig, timeout))
			return
		}
		o.readinessWindow = timeout
	}
}

// Runtime holds the initialized OpenTelemetry tracing, Prometheus metrics, and
// Eco Modus probe runtime returned by [Init] (ADR-0004, ADR-0018).
//
// Callers must invoke [Runtime.Shutdown] during SIGTERM/SIGINT graceful drain
// to flush buffered spans and metric batches within a bounded timeout.
type Runtime struct {
	service              config.ServiceInfo
	telemetryCfg         config.TelemetryConfig
	serverCfg            config.ServerConfig
	build                config.BuildInfo
	resource             *resource.Resource
	propagator           propagation.TextMapPropagator
	tracerProvider       *sdktrace.TracerProvider
	meterProvider        *sdkmetric.MeterProvider
	promRegistry         *prometheus.Registry
	metricsHandler       http.Handler
	probes               *ProbeRegistry
	logger               *slog.Logger
	tracingExportEnabled bool
	metricsEnabled       bool
	shutdownTimeout      time.Duration

	shutdownOnce sync.Once
	shutdownErr  error
}

// Init validates cfg, enforces ADR-0004 and ADR-0012 cloud encryption
// guardrails fail-fast, builds standard OpenTelemetry resources (service.name,
// service.version, service.namespace, deployment.environment,
// deployment.environment.name, and service.instance.id), configures composite
// W3C Trace Context + Baggage propagation, ParentBased(TraceIDRatioBased)
// sampling, encrypted TLS 1.3 / mTLS OTLP/gRPC tracing (with clean local no-op
// fallback when OTEL_EXPORTER_OTLP_ENDPOINT is unset), and a Prometheus
// /metrics bridge with Go runtime metrics.
//
// In cloud environments (dev, staging, and prod), Init rejects
// OTEL_EXPORTER_OTLP_INSECURE=true, plaintext http:// or grpc:// OTLP
// endpoints, disabled TLS 1.3 or mTLS, InsecureSkipVerify, missing mTLS cert
// paths, or unencrypted /metrics fail-fast with [ErrInsecureCloudConfig] (also
// wrapping [config.ErrInsecureCloudConfig]).
func Init(ctx context.Context, cfg Config, buildInfo config.BuildInfo, opts ...Option) (*Runtime, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	options := initOptions{
		registerGlobals: true,
		runtimeMetrics:  true,
		logger:          slog.New(slog.DiscardHandler),
		readinessWindow: DefaultReadinessTimeout,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}

	normService, normTel, err := normalizeAndValidateConfig(cfg, options.validationErrs)
	if err != nil {
		return nil, err
	}

	normBuild := config.NewBuildInfo(buildInfo.Version, buildInfo.Commit, buildInfo.BuildDate)

	res, err := buildResource(normService, normBuild)
	if err != nil {
		return nil, err
	}

	prop := NewPropagator()
	sampler := sdktrace.ParentBased(sdktrace.TraceIDRatioBased(normTel.TraceSampleRatio))

	tpOpts := []sdktrace.TracerProviderOption{
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sampler),
	}

	tracingExportEnabled := false
	switch {
	case options.spanExporter != nil:
		tracingExportEnabled = true
		if options.syncSpanProc {
			tpOpts = append(tpOpts, sdktrace.WithSyncer(options.spanExporter))
		} else {
			tpOpts = append(tpOpts, sdktrace.WithBatcher(options.spanExporter))
		}
	case strings.TrimSpace(normTel.OTLPEndpoint) != "":
		exp, expErr := buildOTLPTraceExporter(ctx, normService.Environment, normTel)
		if expErr != nil {
			return nil, expErr
		}
		tracingExportEnabled = true
		if options.syncSpanProc {
			tpOpts = append(tpOpts, sdktrace.WithSyncer(exp))
		} else {
			tpOpts = append(tpOpts, sdktrace.WithBatcher(exp))
		}
	default:
		// Clean no-op trace export fallback when OTLP endpoint is unset:
		// zero network dials or background batchers while preserving W3C trace
		// and span IDs for libs/logging correlation and carrier tests.
	}

	tp := sdktrace.NewTracerProvider(tpOpts...)

	var (
		mp             *sdkmetric.MeterProvider
		promReg        *prometheus.Registry
		metricsHandler http.Handler
	)

	mpOpts := []sdkmetric.Option{sdkmetric.WithResource(res)}
	for _, reader := range options.metricReaders {
		mpOpts = append(mpOpts, sdkmetric.WithReader(reader))
	}

	if normTel.MetricsEnabled {
		promReg = options.promRegistry
		if promReg == nil {
			promReg = prometheus.NewRegistry()
		}
		promExporter, promErr := otelprom.New(
			otelprom.WithRegisterer(promReg),
			otelprom.WithTranslationStrategy(otlptranslator.UnderscoreEscapingWithSuffixes),
		)
		if promErr != nil {
			return nil, errors.Join(fmt.Errorf("create prometheus exporter: %w", promErr), tp.Shutdown(ctx))
		}
		mpOpts = append(mpOpts, sdkmetric.WithReader(promExporter))
		metricsHandler = promhttp.HandlerFor(promReg, promhttp.HandlerOpts{})
	}

	if normTel.MetricsEnabled || len(options.metricReaders) > 0 {
		mp = sdkmetric.NewMeterProvider(mpOpts...)
		if normTel.MetricsEnabled && options.runtimeMetrics {
			if rtErr := otelruntime.Start(otelruntime.WithMeterProvider(mp)); rtErr != nil {
				return nil, errors.Join(
					fmt.Errorf("start Go runtime metrics: %w", rtErr),
					mp.Shutdown(ctx),
					tp.Shutdown(ctx),
				)
			}
		}
	}

	if options.registerGlobals {
		otel.SetTextMapPropagator(prop)
		otel.SetTracerProvider(tp)
		if mp != nil {
			otel.SetMeterProvider(mp)
		} else {
			otel.SetMeterProvider(metricnoop.NewMeterProvider())
		}
	}

	probes := NewProbeRegistry(
		normService,
		normBuild,
		WithReadinessTimeout(options.readinessWindow),
		WithProbeLogger(options.logger),
	)

	return &Runtime{
		service:              normService,
		telemetryCfg:         normTel,
		serverCfg:            cfg.Server,
		build:                normBuild,
		resource:             res,
		propagator:           prop,
		tracerProvider:       tp,
		meterProvider:        mp,
		promRegistry:         promReg,
		metricsHandler:       metricsHandler,
		probes:               probes,
		logger:               options.logger,
		tracingExportEnabled: tracingExportEnabled,
		metricsEnabled:       normTel.MetricsEnabled,
		shutdownTimeout:      normTel.ShutdownTimeout,
	}, nil
}

func normalizeAndValidateConfig(cfg Config, optionErrs []error) (config.ServiceInfo, config.TelemetryConfig, error) {
	var errs []error
	errs = append(errs, optionErrs...)

	normService := cfg.Service
	normService.Name = strings.TrimSpace(normService.Name)
	normService.Namespace = strings.TrimSpace(normService.Namespace)
	if normService.Namespace == "" {
		normService.Namespace = "default"
	}
	normService.InstanceID = strings.TrimSpace(normService.InstanceID)
	if normService.InstanceID == "" {
		normService.InstanceID = resolveHostname()
	}

	if err := normService.Validate(); err != nil {
		errs = append(errs, fmt.Errorf("%w: %w", ErrInvalidConfig, err))
	}

	normTel := cfg.Telemetry
	normTel.OTLPEndpoint = strings.TrimSpace(normTel.OTLPEndpoint)
	normTel.OTLPTLSMinVersion = strings.TrimSpace(normTel.OTLPTLSMinVersion)
	if normTel.OTLPTLSMinVersion == "" {
		normTel.OTLPTLSMinVersion = tlsVersion13
	}
	if normTel.AdminPort == 0 {
		if cfg.Server.AdminPort > 0 {
			normTel.AdminPort = cfg.Server.AdminPort
		} else {
			normTel.AdminPort = DefaultAdminPort
		}
	}
	if normTel.ShutdownTimeout == 0 {
		normTel.ShutdownTimeout = DefaultShutdownTimeout
	}

	if math.IsNaN(normTel.TraceSampleRatio) || math.IsInf(normTel.TraceSampleRatio, 0) || normTel.TraceSampleRatio < 0 || normTel.TraceSampleRatio > 1 {
		errs = append(errs, fmt.Errorf("%w: OTEL_TRACE_SAMPLE_RATIO must be in [0.0, 1.0] (got %v)", ErrInvalidConfig, normTel.TraceSampleRatio))
	}
	if normTel.AdminPort < minTCPPort || normTel.AdminPort > maxTCPPort {
		errs = append(errs, fmt.Errorf("%w: TELEMETRY_ADMIN_PORT must be in [%d, %d] (got %d)", ErrInvalidConfig, minTCPPort, maxTCPPort, normTel.AdminPort))
	}
	if normTel.ShutdownTimeout <= 0 {
		errs = append(errs, fmt.Errorf("%w: TELEMETRY_SHUTDOWN_TIMEOUT must be > 0 (got %s)", ErrInvalidConfig, normTel.ShutdownTimeout))
	}
	if _, err := parseTLSMinVersion(normTel.OTLPTLSMinVersion); err != nil {
		errs = append(errs, err)
	}
	if normTel.OTLPEndpoint != "" {
		if _, _, err := parseAndNormalizeOTLPEndpoint(normTel.OTLPEndpoint); err != nil {
			errs = append(errs, err)
		}
	}
	if normTel.OTLPInsecure && normTel.OTLPTLSEnabled {
		errs = append(errs, fmt.Errorf("%w: OTEL_EXPORTER_OTLP_INSECURE and OTEL_EXPORTER_OTLP_TLS_ENABLED cannot both be true", ErrInvalidConfig))
	}
	if normTel.OTLPMTLSEnabled {
		if !normTel.OTLPTLSEnabled {
			errs = append(errs, fmt.Errorf("%w: OTEL_EXPORTER_OTLP_TLS_ENABLED must be true when OTEL_EXPORTER_OTLP_MTLS_ENABLED=true", ErrInvalidConfig))
		}
		if strings.TrimSpace(normTel.OTLPTLSCertFile) == "" || strings.TrimSpace(normTel.OTLPTLSKeyFile) == "" || strings.TrimSpace(normTel.OTLPTLSCAFile) == "" {
			errs = append(errs, fmt.Errorf("%w: OTLP TLS cert, key, and CA files are required when OTEL_EXPORTER_OTLP_MTLS_ENABLED=true", ErrInvalidConfig))
		}
	}

	if normService.Environment.IsValid() && normService.Environment.IsCloud() {
		if cloudErr := normTel.ValidateForEnvironment(normService.Environment); cloudErr != nil {
			errs = append(errs, fmt.Errorf("%w: %w", ErrInsecureCloudConfig, cloudErr))
		}
	}

	if len(errs) > 0 {
		return config.ServiceInfo{}, config.TelemetryConfig{}, errors.Join(errs...)
	}
	return normService, normTel, nil
}

func buildResource(service config.ServiceInfo, build config.BuildInfo) (*resource.Resource, error) {
	custom := resource.NewSchemaless(
		semconv.ServiceName(service.Name),
		semconv.ServiceVersion(build.Version),
		semconv.ServiceNamespace(service.Namespace),
		AttrDeploymentEnvironment.String(service.Environment.String()),
		semconv.DeploymentEnvironmentNameKey.String(service.Environment.String()),
		semconv.ServiceInstanceID(service.InstanceID),
	)
	res, err := resource.Merge(resource.Default(), custom)
	if err != nil {
		return nil, fmt.Errorf("build OpenTelemetry resource: %w", err)
	}
	return res, nil
}

func buildOTLPTraceExporter(ctx context.Context, env config.Environment, cfg config.TelemetryConfig) (sdktrace.SpanExporter, error) {
	scheme, hostPort, err := parseAndNormalizeOTLPEndpoint(cfg.OTLPEndpoint)
	if err != nil {
		return nil, err
	}

	exporterOpts := []otlptracegrpc.Option{
		otlptracegrpc.WithEndpoint(hostPort),
	}

	if env.IsCloud() {
		// Defense-in-depth cloud guard: otlptracegrpc.WithInsecure() is
		// structurally unreachable in dev, staging, and prod (ADR-0004, ADR-0012).
		if cfg.OTLPInsecure || !cfg.OTLPTLSEnabled || !cfg.OTLPMTLSEnabled || scheme == "http" || scheme == "grpc" {
			return nil, fmt.Errorf("%w: %w: insecure OTLP export is forbidden in cloud environment %q", ErrInsecureCloudConfig, config.ErrInsecureCloudConfig, env)
		}
		tlsCfg, tlsErr := buildClientTLSConfig(env, tlsSettings{
			enabled:            cfg.OTLPTLSEnabled,
			mtlsEnabled:        cfg.OTLPMTLSEnabled,
			minVersion:         cfg.OTLPTLSMinVersion,
			certFile:           cfg.OTLPTLSCertFile,
			keyFile:            cfg.OTLPTLSKeyFile,
			caFile:             cfg.OTLPTLSCAFile,
			insecureSkipVerify: cfg.OTLPTLSInsecureSkipVerify,
		})
		if tlsErr != nil {
			return nil, tlsErr
		}
		exporterOpts = append(exporterOpts, otlptracegrpc.WithTLSCredentials(credentials.NewTLS(tlsCfg)))
	} else {
		useInsecure := cfg.OTLPInsecure || (!cfg.OTLPTLSEnabled && (scheme == "http" || scheme == "grpc"))
		if useInsecure {
			exporterOpts = append(exporterOpts, otlptracegrpc.WithInsecure())
		} else {
			tlsCfg, tlsErr := buildClientTLSConfig(env, tlsSettings{
				enabled:            true,
				mtlsEnabled:        cfg.OTLPMTLSEnabled,
				minVersion:         cfg.OTLPTLSMinVersion,
				certFile:           cfg.OTLPTLSCertFile,
				keyFile:            cfg.OTLPTLSKeyFile,
				caFile:             cfg.OTLPTLSCAFile,
				insecureSkipVerify: cfg.OTLPTLSInsecureSkipVerify,
			})
			if tlsErr != nil {
				return nil, tlsErr
			}
			exporterOpts = append(exporterOpts, otlptracegrpc.WithTLSCredentials(credentials.NewTLS(tlsCfg)))
		}
	}

	exp, err := otlptracegrpc.New(ctx, exporterOpts...)
	if err != nil {
		return nil, fmt.Errorf("create OTLP/gRPC trace exporter: %w", err)
	}
	return exp, nil
}

func parseAndNormalizeOTLPEndpoint(raw string) (string, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", fmt.Errorf("%w: OTEL_EXPORTER_OTLP_ENDPOINT must not be empty", ErrInvalidConfig)
	}
	if strings.Contains(trimmed, "://") {
		u, err := url.Parse(trimmed)
		if err != nil || u.Host == "" {
			return "", "", fmt.Errorf("%w: OTEL_EXPORTER_OTLP_ENDPOINT %q is not a valid URL", ErrInvalidConfig, raw)
		}
		switch u.Scheme {
		case "http", "https", "grpc", "grpcs":
			return u.Scheme, u.Host, nil
		default:
			return "", "", fmt.Errorf("%w: OTEL_EXPORTER_OTLP_ENDPOINT scheme %q must be one of http, https, grpc, grpcs", ErrInvalidConfig, u.Scheme)
		}
	}

	host, portStr, err := net.SplitHostPort(trimmed)
	if err != nil || strings.TrimSpace(host) == "" {
		return "", "", fmt.Errorf("%w: OTEL_EXPORTER_OTLP_ENDPOINT %q must be host:port or a valid URL", ErrInvalidConfig, raw)
	}
	port, portErr := strconv.Atoi(portStr)
	if portErr != nil || port < minTCPPort || port > maxTCPPort {
		return "", "", fmt.Errorf("%w: OTEL_EXPORTER_OTLP_ENDPOINT %q has invalid port", ErrInvalidConfig, raw)
	}
	return "", trimmed, nil
}

// Shutdown flushes buffered spans and metric batches within ctx or the
// configured [config.TelemetryConfig.ShutdownTimeout] (default 5 s), whichever
// expires first. Shutdown is idempotent and safe to call multiple times.
func (r *Runtime) Shutdown(ctx context.Context) error {
	r.shutdownOnce.Do(func() {
		if ctx == nil {
			ctx = context.Background()
		}
		shutdownCtx, cancel := context.WithTimeout(ctx, r.shutdownTimeout)
		defer cancel()

		var errs []error
		if r.tracerProvider != nil {
			if err := r.tracerProvider.Shutdown(shutdownCtx); err != nil {
				errs = append(errs, fmt.Errorf("shutdown tracer provider: %w", err))
			}
		}
		if r.meterProvider != nil {
			if err := r.meterProvider.Shutdown(shutdownCtx); err != nil {
				errs = append(errs, fmt.Errorf("shutdown meter provider: %w", err))
			}
		}
		r.shutdownErr = errors.Join(errs...)
	})
	return r.shutdownErr
}

// TracerProvider returns the initialized OpenTelemetry [trace.TracerProvider].
func (r *Runtime) TracerProvider() trace.TracerProvider {
	return r.tracerProvider
}

// MeterProvider returns the initialized OpenTelemetry [metric.MeterProvider],
// falling back to a no-op meter provider when metrics are disabled.
func (r *Runtime) MeterProvider() metric.MeterProvider {
	if r.meterProvider == nil {
		return metricnoop.NewMeterProvider()
	}
	return r.meterProvider
}

// Tracer returns an OpenTelemetry [trace.Tracer] scoped to name from this
// runtime's TracerProvider.
func (r *Runtime) Tracer(name string, opts ...trace.TracerOption) trace.Tracer {
	return r.tracerProvider.Tracer(name, opts...)
}

// Meter returns an OpenTelemetry [metric.Meter] scoped to name from this
// runtime's MeterProvider.
func (r *Runtime) Meter(name string, opts ...metric.MeterOption) metric.Meter {
	return r.MeterProvider().Meter(name, opts...)
}

// Propagator returns the composite W3C Trace Context + Baggage propagator
// configured by [Init].
func (r *Runtime) Propagator() propagation.TextMapPropagator {
	return r.propagator
}

// Resource returns the immutable OpenTelemetry [*resource.Resource] describing
// this microservice instance.
func (r *Runtime) Resource() *resource.Resource {
	return r.resource
}

// ServiceInfo returns the normalized [config.ServiceInfo] bound to this runtime.
func (r *Runtime) ServiceInfo() config.ServiceInfo {
	return r.service
}

// BuildInfo returns the normalized link-time [config.BuildInfo] bound to this
// runtime.
func (r *Runtime) BuildInfo() config.BuildInfo {
	return r.build
}

// PrometheusRegistry returns the dedicated [*prometheus.Registry] bridged to
// OpenTelemetry metrics, or nil when metrics are disabled.
func (r *Runtime) PrometheusRegistry() *prometheus.Registry {
	return r.promRegistry
}

// MetricsHandler returns the Prometheus HTTP scrape handler for /metrics, or
// nil when metrics are disabled.
func (r *Runtime) MetricsHandler() http.Handler {
	return r.metricsHandler
}

// TracingExportEnabled reports whether span export is active (false in local
// no-op trace fallback mode when OTEL_EXPORTER_OTLP_ENDPOINT is unset).
func (r *Runtime) TracingExportEnabled() bool {
	return r.tracingExportEnabled
}

// MetricsEnabled reports whether Prometheus /metrics exposition is enabled.
func (r *Runtime) MetricsEnabled() bool {
	return r.metricsEnabled
}

// Probes returns the runtime's [ProbeRegistry] powering /healthz, /readyz, and
// [Runtime.MarkNotReady].
func (r *Runtime) Probes() *ProbeRegistry {
	return r.probes
}

// RegisterReadinessCheck registers a named dependency check executed by
// GET /readyz (for example, PostgreSQL ping, NATS status, or SQLite reference
// DB verification).
func (r *Runtime) RegisterReadinessCheck(name string, check CheckFunc) error {
	return r.probes.RegisterReadinessCheck(name, check)
}

// MarkNotReady atomically flips GET /readyz to HTTP 503 Service Unavailable on
// SIGTERM drain without waiting for dependency checks (ADR-0018).
func (r *Runtime) MarkNotReady() {
	r.probes.MarkNotReady()
}

// IsReady reports whether [Runtime.MarkNotReady] has not yet been called.
func (r *Runtime) IsReady() bool {
	return r.probes.IsReady()
}

// AdminHandler returns a standalone [http.Handler] serving /healthz, /readyz,
// and (when enabled) /metrics without binding a TCP listener.
func (r *Runtime) AdminHandler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/healthz", r.probes.HealthHandler())
	mux.Handle("/readyz", r.probes.ReadyHandler())
	if r.metricsEnabled && r.metricsHandler != nil {
		mux.Handle("/metrics", r.metricsHandler)
	}
	return mux
}

// NewAdminServer constructs a validated internal [AdminServer] bound to
// AdminPort (default 9090) using this runtime's [ProbeRegistry], Prometheus
// /metrics handler, and server TLS 1.3 / mTLS configuration (ADR-0004,
// ADR-0012, ADR-0018).
func (r *Runtime) NewAdminServer(opts ...AdminOption) (*AdminServer, error) {
	adminCfg := AdminConfig{
		Host:                  r.serverCfg.Host,
		Port:                  r.telemetryCfg.AdminPort,
		Environment:           r.service.Environment,
		MetricsEnabled:        r.telemetryCfg.MetricsEnabled,
		MetricsTLSEnabled:     r.telemetryCfg.MetricsTLSEnabled,
		TLSEnabled:            r.serverCfg.TLSEnabled,
		MTLSEnabled:           r.serverCfg.MTLSEnabled,
		TLSMinVersion:         r.serverCfg.TLSMinVersion,
		TLSCertFile:           r.serverCfg.TLSCertFile,
		TLSKeyFile:            r.serverCfg.TLSKeyFile,
		TLSCAFile:             r.serverCfg.TLSCAFile,
		TLSInsecureSkipVerify: r.serverCfg.TLSInsecureSkipVerify,
		ReadTimeout:           r.serverCfg.ReadTimeout,
		ReadHeaderTimeout:     r.serverCfg.ReadHeaderTimeout,
		WriteTimeout:          r.serverCfg.WriteTimeout,
		IdleTimeout:           r.serverCfg.IdleTimeout,
		ShutdownTimeout:       r.shutdownTimeout,
	}

	allOpts := make([]AdminOption, 0, len(opts)+1)
	allOpts = append(allOpts, WithAdminLogger(r.logger))
	allOpts = append(allOpts, opts...)
	return NewAdminServer(adminCfg, r.probes, r.metricsHandler, allOpts...)
}

// MetricBuilder returns a low-cardinality [MetricBuilder] scoped to domain and
// backed by this runtime's MeterProvider.
func (r *Runtime) MetricBuilder(domain string) (*MetricBuilder, error) {
	return NewMetricBuilder(r.Meter("github.com/ladrost/princesspink/"+r.service.Name), domain)
}

// NewRolePresenceMetrics registers princesspink_useradmin_active_sessions_by_role
// on this runtime's MeterProvider (ADR-0004, ADR-0018).
func (r *Runtime) NewRolePresenceMetrics() (*RolePresenceMetrics, error) {
	return NewRolePresenceMetrics(r.Meter("github.com/ladrost/princesspink/" + r.service.Name))
}

// NewEcoMetrics registers PrincessPink's Eco Modus lifecycle metrics on this
// runtime's MeterProvider (ADR-0004, ADR-0018).
func (r *Runtime) NewEcoMetrics() (*EcoMetrics, error) {
	return NewEcoMetrics(r.Meter("github.com/ladrost/princesspink/" + r.service.Name))
}

// NewWebSocketMetrics registers ADR-0022 WebSocket ws_class metrics under
// domain on this runtime's MeterProvider.
func (r *Runtime) NewWebSocketMetrics(domain string) (*WebSocketMetrics, error) {
	return NewWebSocketMetrics(r.Meter("github.com/ladrost/princesspink/"+r.service.Name), domain)
}

// NewFanOutMetrics registers gRPC client fan-out error counters under domain on
// this runtime's MeterProvider (ADR-0004).
func (r *Runtime) NewFanOutMetrics(domain string) (*FanOutMetrics, error) {
	return NewFanOutMetrics(r.Meter("github.com/ladrost/princesspink/"+r.service.Name), domain)
}
