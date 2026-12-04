// SPDX-License-Identifier: BSD-3-Clause

package telemetry

import (
	"context"
	"net/http"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// NewPropagator returns PrincessPink's standard composite OpenTelemetry text
// map propagator supporting W3C Trace Context (traceparent, tracestate) and W3C
// Baggage (baggage) across HTTP, gRPC, WebSocket, and NATS transports
// (ADR-0004).
func NewPropagator() propagation.TextMapPropagator {
	return propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	)
}

// NATSHeaderCarrier adapts NATS message headers (such as nats.Header or any
// map[string][]string) to OpenTelemetry's [propagation.TextMapCarrier] for W3C
// Trace Context and Baggage propagation across NATS JetStream subjects
// (ADR-0004).
//
// Header lookups are case-insensitive so both raw lowercase map literals
// ("traceparent", "tracestate", "baggage") and canonical MIME header keys
// ("Traceparent", "Tracestate", "Baggage") interoperate cleanly.
type NATSHeaderCarrier map[string][]string

var _ propagation.TextMapCarrier = (NATSHeaderCarrier)(nil)

// Get returns the first non-empty header value matching key case-insensitively,
// or the empty string when absent.
func (c NATSHeaderCarrier) Get(key string) string {
	if len(c) == 0 || key == "" {
		return ""
	}
	// Prefer an exact key match; fall back to the first case-insensitive match.
	fallback := ""
	for k, vals := range c {
		if k != key && (fallback != "" || !strings.EqualFold(k, key)) {
			continue
		}
		for _, v := range vals {
			if trimmed := strings.TrimSpace(v); trimmed != "" {
				if k == key {
					return trimmed
				}
				fallback = trimmed
				break
			}
		}
	}
	return fallback
}

// Set stores value under key in c, replacing any existing case-variant entry so
// duplicate headers differing only in case do not accumulate on re-injection.
// Calling Set on a nil carrier is a safe no-op.
func (c NATSHeaderCarrier) Set(key, value string) {
	if c == nil || key == "" {
		return
	}
	for k := range c {
		if k != key && strings.EqualFold(k, key) {
			delete(c, k)
		}
	}
	c[key] = []string{value}
}

// Keys returns all header keys currently present in c.
func (c NATSHeaderCarrier) Keys() []string {
	if len(c) == 0 {
		return nil
	}
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	return keys
}

// InjectNATSHeaders injects W3C Trace Context and Baggage from ctx into
// headers using [NATSHeaderCarrier] and returns the populated header map.
//
// If headers is nil, a new map is allocated. If prop is omitted or nil, the
// active global OpenTelemetry propagator (falling back to [NewPropagator] when
// unset) is used.
func InjectNATSHeaders(ctx context.Context, headers map[string][]string, prop ...propagation.TextMapPropagator) map[string][]string {
	if headers == nil {
		headers = make(map[string][]string)
	}
	if ctx == nil {
		return headers
	}
	resolvePropagator(prop...).Inject(ctx, NATSHeaderCarrier(headers))
	return headers
}

// ExtractNATSHeaders extracts W3C Trace Context and Baggage from headers into a
// derived [context.Context] using [NATSHeaderCarrier].
//
// If ctx is nil, [context.Background] is used. If prop is omitted or nil, the
// active global OpenTelemetry propagator (falling back to [NewPropagator] when
// unset) is used.
func ExtractNATSHeaders(ctx context.Context, headers map[string][]string, prop ...propagation.TextMapPropagator) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(headers) == 0 {
		return ctx
	}
	return resolvePropagator(prop...).Extract(ctx, NATSHeaderCarrier(headers))
}

// InjectHTTPHeaders injects W3C Trace Context and Baggage from ctx into HTTP
// headers (for example, outbound HTTP requests or ADR-0022 WebSocket upgrade
// handshakes). Calling InjectHTTPHeaders with a nil headers map is a safe no-op.
func InjectHTTPHeaders(ctx context.Context, headers http.Header, prop ...propagation.TextMapPropagator) {
	if ctx == nil || headers == nil {
		return
	}
	resolvePropagator(prop...).Inject(ctx, propagation.HeaderCarrier(headers))
}

// ExtractHTTPHeaders extracts W3C Trace Context and Baggage from HTTP headers
// (for example, incoming HTTP requests or ADR-0022 WebSocket handshakes) into a
// derived [context.Context].
func ExtractHTTPHeaders(ctx context.Context, headers http.Header, prop ...propagation.TextMapPropagator) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(headers) == 0 {
		return ctx
	}
	return resolvePropagator(prop...).Extract(ctx, propagation.HeaderCarrier(headers))
}

func resolvePropagator(prop ...propagation.TextMapPropagator) propagation.TextMapPropagator {
	for _, p := range prop {
		if p != nil {
			return p
		}
	}
	global := otel.GetTextMapPropagator()
	if global != nil && len(global.Fields()) > 0 {
		return global
	}
	return NewPropagator()
}
