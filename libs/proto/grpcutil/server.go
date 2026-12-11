// SPDX-License-Identifier: BSD-3-Clause

package grpcutil

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/propagation"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/reflection"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/logging/grpclog"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/telemetry/grpctel"
)

const (
	// DefaultServerHost is the default bind interface for gRPC servers.
	DefaultServerHost = "0.0.0.0"

	// DefaultGRPCPort is the default TCP port for internal PrincessPink gRPC
	// servers (aligned with config.ServerConfig).
	DefaultGRPCPort = 50051

	// DefaultShutdownTimeout bounds graceful gRPC server draining on SIGTERM
	// before falling back to hard Stop (ADR-0018).
	DefaultShutdownTimeout = 45 * time.Second

	// DefaultServerKeepaliveTime is the server HTTP/2 keepalive ping interval
	// for idle connections.
	DefaultServerKeepaliveTime = 2 * time.Minute

	// DefaultKeepaliveTimeout bounds how long a peer waits for an HTTP/2
	// keepalive ping acknowledgement before closing the connection.
	DefaultKeepaliveTimeout = 20 * time.Second

	// DefaultMaxMessageBytes caps inbound and outbound Protobuf message sizes
	// (4 MiB) to bound memory allocation on gRPC servers.
	DefaultMaxMessageBytes = 4 << 20

	maxTCPPort = 65535
)

// ServerConfig configures a managed gRPC server constructed by [NewServer]
// (ADR-0005, ADR-0012, ADR-0018).
type ServerConfig struct {
	// Service carries the microservice's canonical name, namespace, and
	// deployment environment (local, dev, staging, or prod).
	Service config.ServiceInfo

	// Server carries the gRPC host/port binding, shutdown timeout, and TLS 1.3
	// / mTLS settings loaded via libs/config.
	Server config.ServerConfig

	// Build carries link-time Version, Commit, and BuildDate metadata
	// propagated in x-service-version response headers.
	Build config.BuildInfo

	// KeepaliveTime overrides the HTTP/2 server keepalive ping interval
	// (defaults to [DefaultServerKeepaliveTime] when zero).
	KeepaliveTime time.Duration

	// KeepaliveTimeout overrides the HTTP/2 keepalive acknowledgement timeout
	// (defaults to [DefaultKeepaliveTimeout] when zero).
	KeepaliveTimeout time.Duration

	// MaxRecvMsgSize caps inbound Protobuf payload size in bytes (defaults to
	// [DefaultMaxMessageBytes] when zero).
	MaxRecvMsgSize int

	// MaxSendMsgSize caps outbound Protobuf payload size in bytes (defaults to
	// [DefaultMaxMessageBytes] when zero).
	MaxSendMsgSize int
}

// Validate checks environment validity, gRPC port/timeout/size bounds, and TLS
// invariants. Cloud mTLS checks are enforced whenever custom credentials are
// not replacing file-based TLS settings.
func (c ServerConfig) Validate() error {
	return c.validate(true)
}

func (c ServerConfig) validate(validateFileTLS bool) error {
	var errs []error
	if !c.Service.Environment.IsValid() {
		errs = append(errs, fmt.Errorf("%w: ENVIRONMENT %q must be one of local, dev, staging, prod", ErrInvalidConfig, string(c.Service.Environment)))
	}
	if c.Server.GRPCPort < 0 || c.Server.GRPCPort > maxTCPPort {
		errs = append(errs, fmt.Errorf("%w: SERVER_GRPC_PORT must be in [0, %d] (got %d)", ErrInvalidConfig, maxTCPPort, c.Server.GRPCPort))
	}
	if c.Server.ShutdownTimeout < 0 {
		errs = append(errs, fmt.Errorf("%w: SERVER_SHUTDOWN_TIMEOUT must be >= 0 (got %s)", ErrInvalidConfig, c.Server.ShutdownTimeout))
	}
	if c.KeepaliveTime < 0 {
		errs = append(errs, fmt.Errorf("%w: KeepaliveTime must be >= 0 (got %s)", ErrInvalidConfig, c.KeepaliveTime))
	}
	if c.KeepaliveTimeout < 0 {
		errs = append(errs, fmt.Errorf("%w: KeepaliveTimeout must be >= 0 (got %s)", ErrInvalidConfig, c.KeepaliveTimeout))
	}
	if c.MaxRecvMsgSize < 0 {
		errs = append(errs, fmt.Errorf("%w: MaxRecvMsgSize must be >= 0 (got %d)", ErrInvalidConfig, c.MaxRecvMsgSize))
	}
	if c.MaxSendMsgSize < 0 {
		errs = append(errs, fmt.Errorf("%w: MaxSendMsgSize must be >= 0 (got %d)", ErrInvalidConfig, c.MaxSendMsgSize))
	}

	if validateFileTLS && c.Service.Environment.IsValid() {
		tlsCfg := TLSConfigFromServerConfig(c.Server)
		if err := tlsCfg.ValidateForEnvironment(c.Service.Environment); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

type serverOptions struct {
	logger             *slog.Logger
	telemetryRuntime   *telemetry.Runtime
	hostOverride       *string
	portOverride       *int
	customTLSConfig    *tls.Config
	customCreds        credentials.TransportCredentials
	reflectionOverride *bool
	panicHandler       PanicHandlerFunc
	statsOpts          []grpctel.Option
	logOpts            []grpclog.Option
	onDrainHooks       []func()
	unaryInterceptors  []grpc.UnaryServerInterceptor
	streamInterceptors []grpc.StreamServerInterceptor
	extraServerOpts    []grpc.ServerOption
	initialHealth      healthpb.HealthCheckResponse_ServingStatus
	customTLSProvided  bool
	customCredsSet     bool
}

// ServerOption customizes a managed gRPC [Server] constructed by [NewServer].
type ServerOption func(*serverOptions)

// WithLogger attaches a structured libs/logging [*slog.Logger] used by the
// gRPC logging and panic recovery interceptors. Passing nil falls back to a
// discard logger.
func WithLogger(logger *slog.Logger) ServerOption {
	return func(o *serverOptions) {
		if logger != nil {
			o.logger = logger
		}
	}
}

// WithTelemetry wires rt's TracerProvider, MeterProvider, and W3C Propagator
// into [grpctel.NewServerHandler]. Passing nil is a no-op.
func WithTelemetry(rt *telemetry.Runtime) ServerOption {
	return func(o *serverOptions) {
		if rt != nil {
			o.telemetryRuntime = rt
		}
	}
}

// WithServerStatsOptions appends additional [grpctel.Option] settings to the
// server's OpenTelemetry stats handler.
func WithServerStatsOptions(opts ...grpctel.Option) ServerOption {
	return func(o *serverOptions) {
		for _, opt := range opts {
			if opt != nil {
				o.statsOpts = append(o.statsOpts, opt)
			}
		}
	}
}

// WithLogOptions appends additional [grpclog.Option] settings to the server's
// structured logging interceptors.
func WithLogOptions(opts ...grpclog.Option) ServerOption {
	return func(o *serverOptions) {
		for _, opt := range opts {
			if opt != nil {
				o.logOpts = append(o.logOpts, opt)
			}
		}
	}
}

// WithServerAddr overrides the host and TCP port used by [Server.Addr] and
// [Server.ListenAndServe]. Port 0 requests an ephemeral OS-assigned port.
func WithServerAddr(host string, port int) ServerOption {
	return func(o *serverOptions) {
		trimmed := strings.TrimSpace(host)
		o.hostOverride = &trimmed
		p := port
		o.portOverride = &p
	}
}

// WithServerTLSConfig supplies a pre-built [*tls.Config] for the gRPC server
// (for example, from a dynamic cert-manager or SPIFFE certificate loader). In
// cloud environments, MinVersion >= TLS 1.3, RequireAndVerifyClientCert,
// ClientCAs, and server certificates are strictly validated fail-fast.
func WithServerTLSConfig(tlsCfg *tls.Config) ServerOption {
	return func(o *serverOptions) {
		o.customTLSConfig = tlsCfg
		o.customTLSProvided = true
	}
}

// WithServerTransportCredentials supplies explicit
// [credentials.TransportCredentials] for the gRPC server. In cloud environments
// (dev, staging, prod), nil credentials and insecure.NewCredentials() are
// rejected fail-fast with [ErrInsecureCloudConfig].
func WithServerTransportCredentials(creds credentials.TransportCredentials) ServerOption {
	return func(o *serverOptions) {
		o.customCreds = creds
		o.customCredsSet = true
	}
}

// WithReflection explicitly enables or disables gRPC Server Reflection. By
// default, reflection is enabled strictly in [config.EnvironmentLocal] and
// [config.EnvironmentDev] and disabled in [config.EnvironmentStaging] and
// [config.EnvironmentProd]. Passing enabled == true in staging or prod fails
// fast with [ErrInsecureCloudConfig].
func WithReflection(enabled bool) ServerOption {
	return func(o *serverOptions) {
		val := enabled
		o.reflectionOverride = &val
	}
}

// WithInitialHealthStatus overrides the initial serving status registered for
// the overall server service name "" on grpc.health.v1.Health (defaults to
// [healthpb.HealthCheckResponse_SERVING]).
func WithInitialHealthStatus(status healthpb.HealthCheckResponse_ServingStatus) ServerOption {
	return func(o *serverOptions) {
		o.initialHealth = status
	}
}

// WithOnDrain registers a callback invoked once when [Server.MarkNotServing] or
// [Server.Shutdown] begins graceful draining (for example, passing
// [telemetry.Runtime.MarkNotReady] so HTTP /readyz and grpc.health.v1.Health
// transition atomically on SIGTERM per ADR-0018).
func WithOnDrain(fn func()) ServerOption {
	return func(o *serverOptions) {
		if fn != nil {
			o.onDrainHooks = append(o.onDrainHooks, fn)
		}
	}
}

// WithPanicHandler registers a [PanicHandlerFunc] invoked whenever the server's
// panic recovery interceptors catch a handler panic.
func WithPanicHandler(fn PanicHandlerFunc) ServerOption {
	return func(o *serverOptions) {
		o.panicHandler = fn
	}
}

// WithUnaryInterceptors appends additional unary server interceptors after
// grpcutil's built-in logging, metadata, and panic recovery interceptors.
func WithUnaryInterceptors(interceptors ...grpc.UnaryServerInterceptor) ServerOption {
	return func(o *serverOptions) {
		for _, ic := range interceptors {
			if ic != nil {
				o.unaryInterceptors = append(o.unaryInterceptors, ic)
			}
		}
	}
}

// WithStreamInterceptors appends additional stream server interceptors after
// grpcutil's built-in logging, metadata, and panic recovery interceptors.
func WithStreamInterceptors(interceptors ...grpc.StreamServerInterceptor) ServerOption {
	return func(o *serverOptions) {
		for _, ic := range interceptors {
			if ic != nil {
				o.streamInterceptors = append(o.streamInterceptors, ic)
			}
		}
	}
}

// WithServerOptions appends additional low-level [grpc.ServerOption] values
// passed to [grpc.NewServer]. Transport credentials must still be configured
// through [ServerConfig], [WithServerTLSConfig], or
// [WithServerTransportCredentials] so cloud mTLS enforcement applies.
func WithServerOptions(opts ...grpc.ServerOption) ServerOption {
	return func(o *serverOptions) {
		for _, opt := range opts {
			if opt != nil {
				o.extraServerOpts = append(o.extraServerOpts, opt)
			}
		}
	}
}

// Server wraps a pre-wired [grpc.Server] with mandatory cloud mTLS,
// OpenTelemetry stats handlers, structured libs/logging interceptors, panic
// recovery, metadata propagation, grpc.health.v1.Health drain control, and
// local/dev-only server reflection (ADR-0005, ADR-0012, ADR-0018).
//
// Server implements [grpc.ServiceRegistrar], so generated
// Register<Service>Server helpers can register directly against *Server.
type Server struct {
	grpcServer        *grpc.Server
	healthServer      *health.Server
	addr              string
	shutdownTimeout   time.Duration
	tlsEnabled        bool
	mtlsEnabled       bool
	reflectionEnabled bool
	logger            *slog.Logger

	serving   atomic.Bool
	drainOnce sync.Once
	drainFns  []func()
}

var _ grpc.ServiceRegistrar = (*Server)(nil)

// NewServer constructs a validated, production-ready gRPC [Server] configured
// from cfg and opts (ADR-0005, ADR-0012, ADR-0018).
//
// In cloud environments (dev, staging, prod), NewServer fails fast with
// [ErrInsecureCloudConfig] (wrapping [config.ErrInsecureCloudConfig]) if mTLS
// (TLS 1.3) is disabled, insecure credentials are supplied, or reflection is
// forced on in staging or prod.
func NewServer(cfg ServerConfig, opts ...ServerOption) (*Server, error) {
	options := serverOptions{
		logger:        slog.New(slog.DiscardHandler),
		initialHealth: healthpb.HealthCheckResponse_SERVING,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}

	if options.customTLSProvided && options.customCredsSet {
		return nil, fmt.Errorf("%w: WithServerTLSConfig and WithServerTransportCredentials cannot both be set", ErrInvalidConfig)
	}

	normalized := cfg
	if options.hostOverride != nil && *options.hostOverride != "" {
		normalized.Server.Host = *options.hostOverride
	}
	if strings.TrimSpace(normalized.Server.Host) == "" {
		normalized.Server.Host = DefaultServerHost
	}
	if options.portOverride != nil {
		normalized.Server.GRPCPort = *options.portOverride
	} else if normalized.Server.GRPCPort == 0 {
		normalized.Server.GRPCPort = DefaultGRPCPort
	}

	useFileTLS := !options.customTLSProvided && !options.customCredsSet
	if err := normalized.validate(useFileTLS); err != nil {
		return nil, err
	}

	creds, tlsEnabled, mtlsEnabled, err := resolveServerCredentials(normalized, options)
	if err != nil {
		return nil, err
	}

	reflectionEnabled, err := resolveReflectionPolicy(normalized.Service.Environment, options.reflectionOverride)
	if err != nil {
		return nil, err
	}

	buildInfo := config.NewBuildInfo(normalized.Build.Version, normalized.Build.Commit, normalized.Build.BuildDate)

	shutdownTimeout := normalized.Server.ShutdownTimeout
	if shutdownTimeout == 0 {
		shutdownTimeout = DefaultShutdownTimeout
	}
	keepaliveTime := normalized.KeepaliveTime
	if keepaliveTime == 0 {
		keepaliveTime = DefaultServerKeepaliveTime
	}
	keepaliveTimeout := normalized.KeepaliveTimeout
	if keepaliveTimeout == 0 {
		keepaliveTimeout = DefaultKeepaliveTimeout
	}
	maxRecv := normalized.MaxRecvMsgSize
	if maxRecv == 0 {
		maxRecv = DefaultMaxMessageBytes
	}
	maxSend := normalized.MaxSendMsgSize
	if maxSend == 0 {
		maxSend = DefaultMaxMessageBytes
	}

	statsOpts := make([]grpctel.Option, 0, len(options.statsOpts)+2)
	if options.telemetryRuntime != nil {
		statsOpts = append(statsOpts, grpctel.WithRuntime(options.telemetryRuntime))
	} else {
		statsOpts = append(statsOpts, grpctel.WithPropagator(defaultPropagator()))
	}
	statsOpts = append(statsOpts, options.statsOpts...)

	unaryChain := make([]grpc.UnaryServerInterceptor, 0, 3+len(options.unaryInterceptors))
	unaryChain = append(unaryChain,
		grpclog.UnaryServerInterceptor(options.logger, options.logOpts...),
		MetadataUnaryServerInterceptor(buildInfo.Version, options.logger),
		RecoveryUnaryServerInterceptor(options.logger, options.panicHandler),
	)
	unaryChain = append(unaryChain, options.unaryInterceptors...)

	streamChain := make([]grpc.StreamServerInterceptor, 0, 3+len(options.streamInterceptors))
	streamChain = append(streamChain,
		grpclog.StreamServerInterceptor(options.logger, options.logOpts...),
		MetadataStreamServerInterceptor(buildInfo.Version, options.logger),
		RecoveryStreamServerInterceptor(options.logger, options.panicHandler),
	)
	streamChain = append(streamChain, options.streamInterceptors...)

	grpcOpts := make([]grpc.ServerOption, 0, 7+len(options.extraServerOpts))
	grpcOpts = append(grpcOpts,
		grpc.StatsHandler(grpctel.NewServerHandler(statsOpts...)),
		grpc.ChainUnaryInterceptor(unaryChain...),
		grpc.ChainStreamInterceptor(streamChain...),
		grpc.KeepaliveParams(keepalive.ServerParameters{
			Time:    keepaliveTime,
			Timeout: keepaliveTimeout,
		}),
		grpc.MaxRecvMsgSize(maxRecv),
		grpc.MaxSendMsgSize(maxSend),
	)
	grpcOpts = append(grpcOpts, options.extraServerOpts...)
	if creds != nil {
		grpcOpts = append(grpcOpts, grpc.Creds(creds))
	}

	grpcSrv := grpc.NewServer(grpcOpts...)

	healthSrv := health.NewServer()
	healthSrv.SetServingStatus("", options.initialHealth)
	healthpb.RegisterHealthServer(grpcSrv, healthSrv)

	if reflectionEnabled {
		reflection.Register(grpcSrv)
	}

	srv := &Server{
		grpcServer:        grpcSrv,
		healthServer:      healthSrv,
		addr:              net.JoinHostPort(normalized.Server.Host, strconv.Itoa(normalized.Server.GRPCPort)),
		shutdownTimeout:   shutdownTimeout,
		tlsEnabled:        tlsEnabled,
		mtlsEnabled:       mtlsEnabled,
		reflectionEnabled: reflectionEnabled,
		logger:            options.logger,
		drainFns:          options.onDrainHooks,
	}
	srv.serving.Store(options.initialHealth == healthpb.HealthCheckResponse_SERVING)
	return srv, nil
}

// RegisterService registers a gRPC service implementation on the underlying
// [grpc.Server] and marks its service name as SERVING on grpc.health.v1.Health
// when the server is currently serving.
func (s *Server) RegisterService(desc *grpc.ServiceDesc, impl any) {
	s.grpcServer.RegisterService(desc, impl)
	if desc != nil && strings.TrimSpace(desc.ServiceName) != "" {
		statusVal := healthpb.HealthCheckResponse_NOT_SERVING
		if s.serving.Load() {
			statusVal = healthpb.HealthCheckResponse_SERVING
		}
		s.healthServer.SetServingStatus(desc.ServiceName, statusVal)
	}
}

// GRPCServer returns the underlying [*grpc.Server] for advanced registration
// or inspection.
func (s *Server) GRPCServer() *grpc.Server {
	return s.grpcServer
}

// HealthServer returns the registered grpc.health.v1 [*health.Server].
func (s *Server) HealthServer() *health.Server {
	return s.healthServer
}

// SetServingStatus updates the grpc.health.v1.Health serving status for
// service (use "" for the overall server status).
func (s *Server) SetServingStatus(service string, status healthpb.HealthCheckResponse_ServingStatus) {
	s.healthServer.SetServingStatus(service, status)
	if service == "" {
		s.serving.Store(status == healthpb.HealthCheckResponse_SERVING)
	}
}

// SetServing marks service (or "" for overall health) as SERVING.
func (s *Server) SetServing(service string) {
	s.SetServingStatus(service, healthpb.HealthCheckResponse_SERVING)
}

// SetNotServing marks service (or "" for overall health) as NOT_SERVING.
func (s *Server) SetNotServing(service string) {
	s.SetServingStatus(service, healthpb.HealthCheckResponse_NOT_SERVING)
}

// MarkNotServing transitions grpc.health.v1.Health for "" and every registered
// service to NOT_SERVING (waking active Health.Watch streams) and invokes any
// callbacks registered via [WithOnDrain] exactly once (ADR-0018).
//
// MarkNotServing is idempotent and safe to call concurrently from SIGTERM
// handlers.
func (s *Server) MarkNotServing() {
	s.serving.Store(false)
	s.healthServer.Shutdown()
	s.drainOnce.Do(func() {
		for _, fn := range s.drainFns {
			fn()
		}
	})
}

// IsServing reports whether the server is currently marked SERVING and has not
// entered graceful drain via [Server.MarkNotServing].
func (s *Server) IsServing() bool {
	return s.serving.Load()
}

// Addr returns the configured host:port address for the gRPC server.
func (s *Server) Addr() string {
	return s.addr
}

// TLSEnabled reports whether TLS transport encryption is enabled on the server.
func (s *Server) TLSEnabled() bool {
	return s.tlsEnabled
}

// MTLSEnabled reports whether mutual TLS client certificate verification is
// enforced on the server.
func (s *Server) MTLSEnabled() bool {
	return s.mtlsEnabled
}

// ReflectionEnabled reports whether gRPC Server Reflection is registered on
// the server (true only in local and dev unless explicitly disabled).
func (s *Server) ReflectionEnabled() bool {
	return s.reflectionEnabled
}

// ListenAndServe opens a TCP listener on [Server.Addr] using ctx and serves
// incoming gRPC requests until [Server.Shutdown] or [Server.Stop] is called.
func (s *Server) ListenAndServe(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", s.addr)
	if err != nil {
		return fmt.Errorf("listen grpc server %s: %w", s.addr, err)
	}
	return s.Serve(ln)
}

// Serve accepts incoming gRPC connections on ln and blocks until the server
// stops. It returns nil on clean shutdown ([grpc.ErrServerStopped]).
func (s *Server) Serve(ln net.Listener) error {
	err := s.grpcServer.Serve(ln)
	if errors.Is(err, grpc.ErrServerStopped) {
		return nil
	}
	return err
}

// Shutdown immediately marks grpc.health.v1.Health NOT_SERVING (triggering
// registered drain hooks), then drains in-flight RPCs via GracefulStop bounded
// by ctx or the configured shutdown timeout, whichever expires first. If the
// deadline elapses before GracefulStop completes, Shutdown forces Stop and
// returns the context error (ADR-0018).
func (s *Server) Shutdown(ctx context.Context) error {
	s.MarkNotServing()

	if ctx == nil {
		ctx = context.Background()
	}
	shutdownCtx, cancel := context.WithTimeout(ctx, s.shutdownTimeout)
	defer cancel()

	done := make(chan struct{})
	go func() {
		s.grpcServer.GracefulStop()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-shutdownCtx.Done():
		s.grpcServer.Stop()
		<-done
		return fmt.Errorf("shutdown grpc server: %w", shutdownCtx.Err())
	}
}

// Stop immediately transitions health to NOT_SERVING and terminates all active
// connections and RPCs without waiting for graceful drain.
func (s *Server) Stop() {
	s.MarkNotServing()
	s.grpcServer.Stop()
}

func resolveServerCredentials(
	cfg ServerConfig,
	options serverOptions,
) (credentials.TransportCredentials, bool, bool, error) {
	env := cfg.Service.Environment

	if options.customTLSProvided {
		if err := validateCustomServerTLSConfig(env, options.customTLSConfig); err != nil {
			return nil, false, false, err
		}
		cloned := options.customTLSConfig.Clone()
		hardenCustomCloudTLSConfig(env, cloned)
		mtls := cloned.ClientAuth == tls.RequireAndVerifyClientCert
		return credentials.NewTLS(cloned), true, mtls, nil
	}

	if options.customCredsSet {
		if err := ValidateTransportCredentials(env, options.customCreds); err != nil {
			return nil, false, false, err
		}
		isTLS := strings.EqualFold(strings.TrimSpace(options.customCreds.Info().SecurityProtocol), "tls")
		return options.customCreds, isTLS, isTLS && env.IsCloud(), nil
	}

	tlsCfg := TLSConfigFromServerConfig(cfg.Server)
	creds, err := NewServerCredentials(env, tlsCfg)
	if err != nil {
		return nil, false, false, err
	}
	return creds, tlsCfg.Enabled, tlsCfg.Enabled && tlsCfg.MTLSEnabled, nil
}

func resolveReflectionPolicy(env config.Environment, override *bool) (bool, error) {
	defaultAllowed := env == config.EnvironmentLocal || env == config.EnvironmentDev
	if override == nil {
		return defaultAllowed, nil
	}
	if *override && !defaultAllowed {
		return false, fmt.Errorf(
			"%w: %w: gRPC server reflection is restricted to local and dev environments (forbidden in %q)",
			ErrInsecureCloudConfig,
			config.ErrInsecureCloudConfig,
			env,
		)
	}
	return *override, nil
}

func defaultPropagator() propagation.TextMapPropagator {
	return propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	)
}
