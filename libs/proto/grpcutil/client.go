// SPDX-License-Identifier: BSD-3-Clause

package grpcutil

import (
	"crypto/tls"
	"errors"
	"fmt"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/telemetry/grpctel"
)

// DefaultClientKeepaliveTime is the default client HTTP/2 keepalive ping
// interval on idle connections.
const DefaultClientKeepaliveTime = 30 * time.Second

// ClientConfig configures a managed gRPC client connection constructed by
// [NewClient] (ADR-0005, ADR-0012).
type ClientConfig struct {
	// Target is the gRPC endpoint to connect to (for example,
	// "user-admin.user-admin.svc:50051" or "127.0.0.1:50051").
	Target string

	// Environment is the deployment tier governing mandatory cloud mTLS
	// enforcement (local, dev, staging, or prod).
	Environment config.Environment

	// ServiceVersion is the calling microservice's semantic version propagated
	// in outgoing x-service-version gRPC metadata.
	ServiceVersion string

	// TLS configures TLS 1.3 and mTLS client transport credentials. In dev,
	// staging, and prod, TLS 1.3 and mTLS client certificates are mandatory.
	TLS TLSConfig

	// DefaultTimeout is the mandatory outbound deadline applied automatically
	// to unary RPCs whose context omits a deadline (defaults to
	// [DefaultClientCallTimeout], 5s, when zero).
	DefaultTimeout time.Duration

	// DefaultStreamTimeout optionally bounds streaming RPCs whose context omits
	// a deadline. Zero leaves long-lived streaming RPCs controlled by caller
	// cancellation.
	DefaultStreamTimeout time.Duration

	// KeepaliveTime overrides the client HTTP/2 keepalive ping interval
	// (defaults to [DefaultClientKeepaliveTime] when zero).
	KeepaliveTime time.Duration

	// KeepaliveTimeout overrides the HTTP/2 keepalive acknowledgement timeout
	// (defaults to [DefaultKeepaliveTimeout] when zero).
	KeepaliveTimeout time.Duration
}

// Validate checks [ClientConfig] target, environment, timeout bounds, and
// environment-specific TLS/mTLS requirements.
func (c ClientConfig) Validate() error {
	return c.validate(true)
}

func (c ClientConfig) validate(validateFileTLS bool) error {
	var errs []error
	if strings.TrimSpace(c.Target) == "" {
		errs = append(errs, fmt.Errorf("%w: gRPC client Target must not be empty", ErrInvalidConfig))
	}
	if !c.Environment.IsValid() {
		errs = append(errs, fmt.Errorf("%w: ENVIRONMENT %q must be one of local, dev, staging, prod", ErrInvalidConfig, string(c.Environment)))
	}
	if c.DefaultTimeout < 0 {
		errs = append(errs, fmt.Errorf("%w: DefaultTimeout must be >= 0 (got %s)", ErrInvalidConfig, c.DefaultTimeout))
	}
	if c.DefaultStreamTimeout < 0 {
		errs = append(errs, fmt.Errorf("%w: DefaultStreamTimeout must be >= 0 (got %s)", ErrInvalidConfig, c.DefaultStreamTimeout))
	}
	if c.KeepaliveTime < 0 {
		errs = append(errs, fmt.Errorf("%w: KeepaliveTime must be >= 0 (got %s)", ErrInvalidConfig, c.KeepaliveTime))
	}
	if c.KeepaliveTimeout < 0 {
		errs = append(errs, fmt.Errorf("%w: KeepaliveTimeout must be >= 0 (got %s)", ErrInvalidConfig, c.KeepaliveTimeout))
	}

	if validateFileTLS && c.Environment.IsValid() {
		if err := c.TLS.ValidateForEnvironment(c.Environment); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

type clientOptions struct {
	telemetryRuntime   *telemetry.Runtime
	customTLSConfig    *tls.Config
	customCreds        credentials.TransportCredentials
	statsOpts          []grpctel.Option
	unaryInterceptors  []grpc.UnaryClientInterceptor
	streamInterceptors []grpc.StreamClientInterceptor
	extraDialOpts      []grpc.DialOption
	customTLSProvided  bool
	customCredsSet     bool
}

// ClientOption customizes a gRPC client connection created by [NewClient].
type ClientOption func(*clientOptions)

// WithClientTelemetry wires rt's TracerProvider, MeterProvider, and W3C
// Propagator into [grpctel.NewClientHandler]. Passing nil is a no-op.
func WithClientTelemetry(rt *telemetry.Runtime) ClientOption {
	return func(o *clientOptions) {
		if rt != nil {
			o.telemetryRuntime = rt
		}
	}
}

// WithClientStatsOptions appends additional [grpctel.Option] settings to the
// client's OpenTelemetry stats handler.
func WithClientStatsOptions(opts ...grpctel.Option) ClientOption {
	return func(o *clientOptions) {
		for _, opt := range opts {
			if opt != nil {
				o.statsOpts = append(o.statsOpts, opt)
			}
		}
	}
}

// WithClientTLSConfig supplies a pre-built [*tls.Config] for the gRPC client.
// In cloud environments, MinVersion >= TLS 1.3, RootCAs, client certificates,
// and InsecureSkipVerify == false are strictly enforced fail-fast.
func WithClientTLSConfig(tlsCfg *tls.Config) ClientOption {
	return func(o *clientOptions) {
		o.customTLSConfig = tlsCfg
		o.customTLSProvided = true
	}
}

// WithClientTransportCredentials supplies explicit
// [credentials.TransportCredentials] for the gRPC client. In cloud environments
// (dev, staging, prod), nil credentials and insecure.NewCredentials() are
// rejected fail-fast with [ErrInsecureCloudConfig].
func WithClientTransportCredentials(creds credentials.TransportCredentials) ClientOption {
	return func(o *clientOptions) {
		o.customCreds = creds
		o.customCredsSet = true
	}
}

// WithClientUnaryInterceptors appends additional unary client interceptors
// after grpcutil's built-in default deadline and metadata propagation
// interceptors.
func WithClientUnaryInterceptors(interceptors ...grpc.UnaryClientInterceptor) ClientOption {
	return func(o *clientOptions) {
		for _, ic := range interceptors {
			if ic != nil {
				o.unaryInterceptors = append(o.unaryInterceptors, ic)
			}
		}
	}
}

// WithClientStreamInterceptors appends additional stream client interceptors
// after grpcutil's built-in stream deadline and metadata propagation
// interceptors.
func WithClientStreamInterceptors(interceptors ...grpc.StreamClientInterceptor) ClientOption {
	return func(o *clientOptions) {
		for _, ic := range interceptors {
			if ic != nil {
				o.streamInterceptors = append(o.streamInterceptors, ic)
			}
		}
	}
}

// WithDialOptions appends additional low-level [grpc.DialOption] values passed
// to [grpc.NewClient]. Validated transport credentials, stats handlers, and
// interceptors are applied after extra dial options so cloud mTLS cannot be
// downgraded.
func WithDialOptions(opts ...grpc.DialOption) ClientOption {
	return func(o *clientOptions) {
		for _, opt := range opts {
			if opt != nil {
				o.extraDialOpts = append(o.extraDialOpts, opt)
			}
		}
	}
}

// NewClient creates a validated [grpc.ClientConn] pre-wired with mandatory
// cloud mTLS (TLS 1.3), OpenTelemetry [grpctel.NewClientHandler], mandatory
// default outbound unary deadlines, and automatic x-correlation-id and
// x-service-version metadata propagation (ADR-0005, ADR-0012).
//
// In cloud environments (dev, staging, prod), NewClient fails fast with
// [ErrInsecureCloudConfig] (wrapping [config.ErrInsecureCloudConfig]) if mTLS
// (TLS 1.3) is disabled or insecure.NewCredentials() is supplied. Callers are
// responsible for closing the returned [*grpc.ClientConn].
func NewClient(cfg ClientConfig, opts ...ClientOption) (*grpc.ClientConn, error) {
	var options clientOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}

	if options.customTLSProvided && options.customCredsSet {
		return nil, fmt.Errorf("%w: WithClientTLSConfig and WithClientTransportCredentials cannot both be set", ErrInvalidConfig)
	}

	useFileTLS := !options.customTLSProvided && !options.customCredsSet
	if err := cfg.validate(useFileTLS); err != nil {
		return nil, err
	}

	creds, err := resolveClientCredentials(cfg, options)
	if err != nil {
		return nil, err
	}

	defaultTimeout := cfg.DefaultTimeout
	if defaultTimeout == 0 {
		defaultTimeout = DefaultClientCallTimeout
	}
	keepaliveTime := cfg.KeepaliveTime
	if keepaliveTime == 0 {
		keepaliveTime = DefaultClientKeepaliveTime
	}
	keepaliveTimeout := cfg.KeepaliveTimeout
	if keepaliveTimeout == 0 {
		keepaliveTimeout = DefaultKeepaliveTimeout
	}

	statsOpts := make([]grpctel.Option, 0, len(options.statsOpts)+2)
	if options.telemetryRuntime != nil {
		statsOpts = append(statsOpts, grpctel.WithRuntime(options.telemetryRuntime))
	} else {
		statsOpts = append(statsOpts, grpctel.WithPropagator(defaultPropagator()))
	}
	statsOpts = append(statsOpts, options.statsOpts...)

	unaryChain := make([]grpc.UnaryClientInterceptor, 0, 2+len(options.unaryInterceptors))
	unaryChain = append(unaryChain,
		DefaultDeadlineUnaryClientInterceptor(defaultTimeout),
		MetadataUnaryClientInterceptor(cfg.ServiceVersion),
	)
	unaryChain = append(unaryChain, options.unaryInterceptors...)

	streamChain := make([]grpc.StreamClientInterceptor, 0, 2+len(options.streamInterceptors))
	streamChain = append(streamChain,
		DefaultDeadlineStreamClientInterceptor(cfg.DefaultStreamTimeout),
		MetadataStreamClientInterceptor(cfg.ServiceVersion),
	)
	streamChain = append(streamChain, options.streamInterceptors...)

	dialOpts := make([]grpc.DialOption, 0, len(options.extraDialOpts)+5)
	dialOpts = append(dialOpts, options.extraDialOpts...)
	dialOpts = append(dialOpts,
		grpc.WithKeepaliveParams(keepalive.ClientParameters{
			Time:                keepaliveTime,
			Timeout:             keepaliveTimeout,
			PermitWithoutStream: true,
		}),
		grpc.WithStatsHandler(grpctel.NewClientHandler(statsOpts...)),
		grpc.WithChainUnaryInterceptor(unaryChain...),
		grpc.WithChainStreamInterceptor(streamChain...),
		// Applied last so caller-supplied WithDialOptions cannot downgrade
		// validated cloud mTLS transport credentials.
		grpc.WithTransportCredentials(creds),
	)

	conn, err := grpc.NewClient(strings.TrimSpace(cfg.Target), dialOpts...)
	if err != nil {
		return nil, fmt.Errorf("create grpc client for %q: %w", cfg.Target, err)
	}
	return conn, nil
}

// DialClient establishes a validated [*grpc.ClientConn] to target via
// [NewClient] with optional [telemetry.Runtime] propagation, default call
// deadline, and caller-supplied [ClientOption] overrides (ADR-0005, ADR-0012,
// ADR-0024).
func DialClient(
	target string,
	env config.Environment,
	serviceVersion string,
	callTimeout time.Duration,
	tlsCfg TLSConfig,
	rt *telemetry.Runtime,
	opts ...ClientOption,
) (*grpc.ClientConn, error) {
	allOpts := make([]ClientOption, 0, len(opts)+1)
	if rt != nil {
		allOpts = append(allOpts, WithClientTelemetry(rt))
	}
	allOpts = append(allOpts, opts...)
	return NewClient(ClientConfig{
		Target:         strings.TrimSpace(target),
		Environment:    env,
		ServiceVersion: serviceVersion,
		TLS:            tlsCfg,
		DefaultTimeout: callTimeout,
	}, allOpts...)
}

func resolveClientCredentials(cfg ClientConfig, options clientOptions) (credentials.TransportCredentials, error) {
	if options.customTLSProvided {
		if err := validateCustomClientTLSConfig(cfg.Environment, options.customTLSConfig); err != nil {
			return nil, err
		}
		cloned := options.customTLSConfig.Clone()
		hardenCustomCloudTLSConfig(cfg.Environment, cloned)
		return credentials.NewTLS(cloned), nil
	}

	if options.customCredsSet {
		if err := ValidateTransportCredentials(cfg.Environment, options.customCreds); err != nil {
			return nil, err
		}
		return options.customCreds, nil
	}

	return NewClientCredentials(cfg.Environment, cfg.TLS)
}
