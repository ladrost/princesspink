// SPDX-License-Identifier: BSD-3-Clause

package grpctel

import (
	"strings"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/stats"

	"github.com/ladrost/princesspink/libs/telemetry"
)

type handlerConfig struct {
	tracerProvider trace.TracerProvider
	meterProvider  metric.MeterProvider
	propagator     propagation.TextMapPropagator
	skipMethods    map[string]struct{}
	extraFilter    otelgrpc.Filter
}

// Option customizes [NewServerHandler] and [NewClientHandler].
type Option func(*handlerConfig)

// WithRuntime wires the TracerProvider, MeterProvider, and W3C Propagator from
// rt into the constructed gRPC stats handler. Passing nil is a no-op.
func WithRuntime(rt *telemetry.Runtime) Option {
	return func(cfg *handlerConfig) {
		if rt == nil {
			return
		}
		cfg.tracerProvider = rt.TracerProvider()
		cfg.meterProvider = rt.MeterProvider()
		cfg.propagator = rt.Propagator()
	}
}

// WithTracerProvider overrides the [trace.TracerProvider] used by the gRPC
// stats handler.
func WithTracerProvider(tp trace.TracerProvider) Option {
	return func(cfg *handlerConfig) {
		if tp != nil {
			cfg.tracerProvider = tp
		}
	}
}

// WithMeterProvider overrides the [metric.MeterProvider] used by the gRPC
// stats handler.
func WithMeterProvider(mp metric.MeterProvider) Option {
	return func(cfg *handlerConfig) {
		if mp != nil {
			cfg.meterProvider = mp
		}
	}
}

// WithPropagator overrides the [propagation.TextMapPropagator] used by the
// gRPC stats handler.
func WithPropagator(prop propagation.TextMapPropagator) Option {
	return func(cfg *handlerConfig) {
		if prop != nil {
			cfg.propagator = prop
		}
	}
}

// WithSkipMethods overrides the set of full gRPC method names excluded from
// instrumentation on [NewServerHandler] (defaults to
// "/grpc.health.v1.Health/Check" and "/grpc.health.v1.Health/Watch"). Passing
// no methods disables method skipping.
func WithSkipMethods(methods ...string) Option {
	return func(cfg *handlerConfig) {
		cfg.skipMethods = make(map[string]struct{}, len(methods))
		for _, m := range methods {
			if trimmed := strings.TrimSpace(m); trimmed != "" {
				cfg.skipMethods[trimmed] = struct{}{}
			}
		}
	}
}

// WithFilter installs an additional [otelgrpc.Filter] predicate. An RPC is
// instrumented only when both skip-method filtering and f allow it.
func WithFilter(f otelgrpc.Filter) Option {
	return func(cfg *handlerConfig) {
		if f != nil {
			cfg.extraFilter = f
		}
	}
}

// NewServerHandler constructs a gRPC server [stats.Handler] backed by
// [otelgrpc.NewServerHandler] for use with grpc.StatsHandler (ADR-0004,
// ADR-0005). Standard gRPC health probe methods are excluded by default unless
// overridden via [WithSkipMethods].
func NewServerHandler(opts ...Option) stats.Handler {
	cfg := handlerConfig{
		skipMethods: map[string]struct{}{
			"/grpc.health.v1.Health/Check": {},
			"/grpc.health.v1.Health/Watch": {},
		},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return otelgrpc.NewServerHandler(buildOTelGRPCOptions(cfg)...)
}

// NewClientHandler constructs a gRPC client [stats.Handler] backed by
// [otelgrpc.NewClientHandler] for use with grpc.WithStatsHandler (ADR-0004,
// ADR-0005).
func NewClientHandler(opts ...Option) stats.Handler {
	cfg := handlerConfig{}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return otelgrpc.NewClientHandler(buildOTelGRPCOptions(cfg)...)
}

func buildOTelGRPCOptions(cfg handlerConfig) []otelgrpc.Option {
	otelOpts := make([]otelgrpc.Option, 0, 4)
	if cfg.tracerProvider != nil {
		otelOpts = append(otelOpts, otelgrpc.WithTracerProvider(cfg.tracerProvider))
	}
	if cfg.meterProvider != nil {
		otelOpts = append(otelOpts, otelgrpc.WithMeterProvider(cfg.meterProvider))
	}
	if cfg.propagator != nil {
		otelOpts = append(otelOpts, otelgrpc.WithPropagators(cfg.propagator))
	}
	if len(cfg.skipMethods) > 0 || cfg.extraFilter != nil {
		skip := cfg.skipMethods
		extra := cfg.extraFilter
		otelOpts = append(otelOpts, otelgrpc.WithFilter(func(info *stats.RPCTagInfo) bool {
			if info != nil && len(skip) > 0 {
				if _, excluded := skip[info.FullMethodName]; excluded {
					return false
				}
			}
			if extra != nil {
				return extra(info)
			}
			return true
		}))
	}
	return otelOpts
}
