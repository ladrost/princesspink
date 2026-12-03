// SPDX-License-Identifier: BSD-3-Clause

package gintel

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/ladrost/princesspink/libs/telemetry"
)

const unmatchedRouteLabel = "unmatched"

type middlewareConfig struct {
	tracerProvider trace.TracerProvider
	meterProvider  metric.MeterProvider
	propagator     propagation.TextMapPropagator
	skipPaths      map[string]struct{}
	extraFilters   []otelgin.Filter
}

// Option customizes [Middleware].
type Option func(*middlewareConfig)

// WithRuntime wires the TracerProvider, MeterProvider, and W3C Propagator from
// rt into [Middleware]. Passing nil is a no-op.
func WithRuntime(rt *telemetry.Runtime) Option {
	return func(cfg *middlewareConfig) {
		if rt == nil {
			return
		}
		cfg.tracerProvider = rt.TracerProvider()
		cfg.meterProvider = rt.MeterProvider()
		cfg.propagator = rt.Propagator()
	}
}

// WithTracerProvider overrides the [trace.TracerProvider] used by [Middleware].
func WithTracerProvider(tp trace.TracerProvider) Option {
	return func(cfg *middlewareConfig) {
		if tp != nil {
			cfg.tracerProvider = tp
		}
	}
}

// WithMeterProvider overrides the [metric.MeterProvider] used by [Middleware].
func WithMeterProvider(mp metric.MeterProvider) Option {
	return func(cfg *middlewareConfig) {
		if mp != nil {
			cfg.meterProvider = mp
		}
	}
}

// WithPropagator overrides the [propagation.TextMapPropagator] used by
// [Middleware].
func WithPropagator(prop propagation.TextMapPropagator) Option {
	return func(cfg *middlewareConfig) {
		if prop != nil {
			cfg.propagator = prop
		}
	}
}

// WithSkipPaths overrides the set of request paths excluded from OpenTelemetry
// tracing (defaults to "/healthz", "/readyz", and "/metrics"). Passing no paths
// disables path skipping.
func WithSkipPaths(paths ...string) Option {
	return func(cfg *middlewareConfig) {
		cfg.skipPaths = make(map[string]struct{}, len(paths))
		for _, p := range paths {
			if trimmed := strings.TrimSpace(p); trimmed != "" {
				cfg.skipPaths[trimmed] = struct{}{}
			}
		}
	}
}

// WithFilter appends an additional [otelgin.Filter] predicate. Requests are
// traced only when all registered filters return true.
func WithFilter(f otelgin.Filter) Option {
	return func(cfg *middlewareConfig) {
		if f != nil {
			cfg.extraFilters = append(cfg.extraFilters, f)
		}
	}
}

// Middleware returns a [gin.HandlerFunc] backed by [otelgin.Middleware] that
// extracts W3C Trace Context and Baggage headers, labels spans with Gin's
// matched route template (c.FullPath(), falling back to "unmatched"), and
// excludes operational probe paths (/healthz, /readyz, /metrics) by default
// (ADR-0004).
func Middleware(serviceName string, opts ...Option) gin.HandlerFunc {
	cfg := middlewareConfig{
		skipPaths: map[string]struct{}{
			"/healthz": {},
			"/readyz":  {},
			"/metrics": {},
		},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	otelOpts := make([]otelgin.Option, 0, 5+len(cfg.extraFilters))
	if cfg.tracerProvider != nil {
		otelOpts = append(otelOpts, otelgin.WithTracerProvider(cfg.tracerProvider))
	}
	if cfg.meterProvider != nil {
		otelOpts = append(otelOpts, otelgin.WithMeterProvider(cfg.meterProvider))
	}
	if cfg.propagator != nil {
		otelOpts = append(otelOpts, otelgin.WithPropagators(cfg.propagator))
	}
	if len(cfg.skipPaths) > 0 {
		skip := cfg.skipPaths
		otelOpts = append(otelOpts, otelgin.WithFilter(func(req *http.Request) bool {
			if req == nil || req.URL == nil {
				return true
			}
			_, excluded := skip[req.URL.Path]
			return !excluded
		}))
	}
	for _, f := range cfg.extraFilters {
		otelOpts = append(otelOpts, otelgin.WithFilter(f))
	}

	// Format spans strictly from matched route templates so arbitrary 404 paths
	// or dynamic IDs cannot create high-cardinality span names.
	otelOpts = append(otelOpts, otelgin.WithSpanNameFormatter(func(c *gin.Context) string {
		route := c.FullPath()
		if route == "" {
			route = unmatchedRouteLabel
		}
		if c.Request == nil {
			return route
		}
		return c.Request.Method + " " + route
	}))

	return otelgin.Middleware(strings.TrimSpace(serviceName), otelOpts...)
}
