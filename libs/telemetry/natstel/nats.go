// SPDX-License-Identifier: BSD-3-Clause

package natstel

import (
	"context"
	"strings"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/ladrost/princesspink/libs/telemetry"
)

const defaultTracerName = "github.com/ladrost/princesspink/libs/telemetry/natstel"

// HandlerFunc processes a single NATS or JetStream message using a
// [context.Context] enriched with extracted W3C Trace Context and Baggage.
type HandlerFunc func(ctx context.Context, msg *nats.Msg) error

type natsConfig struct {
	tracerProvider trace.TracerProvider
	propagator     propagation.TextMapPropagator
	tracerName     string
}

// Option customizes NATS trace propagation and span instrumentation helpers.
type Option func(*natsConfig)

// WithRuntime wires the TracerProvider and W3C Propagator from rt. Passing nil
// is a no-op.
func WithRuntime(rt *telemetry.Runtime) Option {
	return func(cfg *natsConfig) {
		if rt == nil {
			return
		}
		cfg.tracerProvider = rt.TracerProvider()
		cfg.propagator = rt.Propagator()
	}
}

// WithTracerProvider overrides the [trace.TracerProvider] used to start
// producer and consumer spans.
func WithTracerProvider(tp trace.TracerProvider) Option {
	return func(cfg *natsConfig) {
		if tp != nil {
			cfg.tracerProvider = tp
		}
	}
}

// WithPropagator overrides the [propagation.TextMapPropagator] used to inject
// and extract W3C headers.
func WithPropagator(prop propagation.TextMapPropagator) Option {
	return func(cfg *natsConfig) {
		if prop != nil {
			cfg.propagator = prop
		}
	}
}

// WithTracerName overrides the instrumentation scope name for NATS producer
// and consumer spans.
func WithTracerName(name string) Option {
	return func(cfg *natsConfig) {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			cfg.tracerName = trimmed
		}
	}
}

func resolveConfig(opts ...Option) natsConfig {
	cfg := natsConfig{
		tracerName: defaultTracerName,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.tracerProvider == nil {
		cfg.tracerProvider = otel.GetTracerProvider()
	}
	return cfg
}

// NewCarrier wraps header in a [telemetry.NATSHeaderCarrier]. If header is
// nil, an empty initialized carrier is returned.
func NewCarrier(header nats.Header) telemetry.NATSHeaderCarrier {
	if header == nil {
		return telemetry.NATSHeaderCarrier{}
	}
	return telemetry.NATSHeaderCarrier(header)
}

// Inject writes W3C Trace Context and Baggage from ctx into header and returns
// the populated [nats.Header]. If header is nil, a new header map is allocated.
func Inject(ctx context.Context, header nats.Header, opts ...Option) nats.Header {
	cfg := resolveConfig(opts...)
	return nats.Header(telemetry.InjectNATSHeaders(ctx, header, cfg.propagator))
}

// Extract reads W3C Trace Context and Baggage from header into a derived
// [context.Context]. If ctx is nil, [context.Background] is used.
func Extract(ctx context.Context, header nats.Header, opts ...Option) context.Context {
	cfg := resolveConfig(opts...)
	return telemetry.ExtractNATSHeaders(ctx, header, cfg.propagator)
}

// InjectMsg writes W3C Trace Context and Baggage from ctx into msg.Header,
// allocating msg.Header if nil. Passing a nil msg is a safe no-op.
func InjectMsg(ctx context.Context, msg *nats.Msg, opts ...Option) {
	if msg == nil {
		return
	}
	msg.Header = Inject(ctx, msg.Header, opts...)
}

// ExtractMsg reads W3C Trace Context and Baggage from msg.Header into a
// derived [context.Context]. If msg is nil, ctx (or [context.Background] when
// nil) is returned unchanged.
func ExtractMsg(ctx context.Context, msg *nats.Msg, opts ...Option) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if msg == nil {
		return ctx
	}
	return Extract(ctx, msg.Header, opts...)
}

// Publish executes fn inside an OpenTelemetry producer span for subject,
// injecting the active span's W3C Trace Context and Baggage into header before
// invoking fn, recording any returned error on the span, and ending the span
// automatically (ADR-0004).
func Publish(
	ctx context.Context,
	subject string,
	header nats.Header,
	fn func(ctx context.Context, header nats.Header) error,
	opts ...Option,
) error {
	if ctx == nil {
		ctx = context.Background()
	}
	cfg := resolveConfig(opts...)
	trimmedSubject := strings.TrimSpace(subject)
	spanName := "nats.publish"
	if trimmedSubject != "" {
		spanName = trimmedSubject + " publish"
	}

	attrs := []attribute.KeyValue{
		semconv.MessagingSystemKey.String("nats"),
		semconv.MessagingOperationTypeKey.String("send"),
	}
	if trimmedSubject != "" {
		attrs = append(attrs, semconv.MessagingDestinationName(trimmedSubject))
	}

	pubCtx, span := cfg.tracerProvider.Tracer(cfg.tracerName).Start(
		ctx,
		spanName,
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(attrs...),
	)
	defer span.End()

	populated := Inject(pubCtx, header, WithPropagator(cfg.propagator))
	if fn == nil {
		return nil
	}
	if err := fn(pubCtx, populated); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

// WrapHandler wraps next so each incoming NATS/JetStream message extracts W3C
// Trace Context and Baggage, executes inside a consumer span linked to the
// upstream producer, records any handler error on the span, and ends the span
// upon return (ADR-0004).
func WrapHandler(next HandlerFunc, opts ...Option) HandlerFunc {
	cfg := resolveConfig(opts...)
	return func(ctx context.Context, msg *nats.Msg) error {
		if ctx == nil {
			ctx = context.Background()
		}
		extractedCtx := ExtractMsg(ctx, msg, WithPropagator(cfg.propagator))

		subject := ""
		if msg != nil {
			subject = strings.TrimSpace(msg.Subject)
		}
		spanName := "nats.process"
		if subject != "" {
			spanName = subject + " process"
		}

		attrs := []attribute.KeyValue{
			semconv.MessagingSystemKey.String("nats"),
			semconv.MessagingOperationTypeKey.String("process"),
		}
		if subject != "" {
			attrs = append(attrs, semconv.MessagingDestinationName(subject))
		}

		spanOpts := []trace.SpanStartOption{
			trace.WithSpanKind(trace.SpanKindConsumer),
			trace.WithAttributes(attrs...),
		}
		if upstreamSC := trace.SpanContextFromContext(extractedCtx); upstreamSC.IsValid() {
			spanOpts = append(spanOpts, trace.WithLinks(trace.Link{SpanContext: upstreamSC}))
		}

		consumeCtx, span := cfg.tracerProvider.Tracer(cfg.tracerName).Start(extractedCtx, spanName, spanOpts...)
		defer span.End()

		if next == nil {
			return nil
		}
		if err := next(consumeCtx, msg); err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return err
		}
		return nil
	}
}
