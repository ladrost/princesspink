// SPDX-License-Identifier: BSD-3-Clause

// Package otelopts shares OpenTelemetry provider and propagator option wiring
// between transport instrumentation subpackages (gintel and grpctel) inside
// libs/telemetry (ADR-0004).
package otelopts

import (
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// Providers holds optional OpenTelemetry provider and propagator overrides for
// transport middleware and handler constructors.
type Providers struct {
	// TracerProvider overrides the global OpenTelemetry TracerProvider when non-nil.
	TracerProvider trace.TracerProvider

	// MeterProvider overrides the global OpenTelemetry MeterProvider when non-nil.
	MeterProvider metric.MeterProvider

	// Propagator overrides the global OpenTelemetry TextMapPropagator when non-nil.
	Propagator propagation.TextMapPropagator
}

// Append appends non-nil TracerProvider, MeterProvider, and Propagator options
// to dst using the caller's transport-specific option constructors.
func Append[O any](
	dst []O,
	p Providers,
	withTP func(trace.TracerProvider) O,
	withMP func(metric.MeterProvider) O,
	withProp func(propagation.TextMapPropagator) O,
) []O {
	if p.TracerProvider != nil {
		dst = append(dst, withTP(p.TracerProvider))
	}
	if p.MeterProvider != nil {
		dst = append(dst, withMP(p.MeterProvider))
	}
	if p.Propagator != nil {
		dst = append(dst, withProp(p.Propagator))
	}
	return dst
}
