// SPDX-License-Identifier: BSD-3-Clause

package natslog

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel/propagation"

	"github.com/ladrost/princesspink/libs/logging"
	"github.com/ladrost/princesspink/libs/uuid"
)

// HandlerFunc processes a single NATS or JetStream message using a
// [context.Context] enriched by [WrapHandler] or [ExtractMsgContext].
type HandlerFunc func(ctx context.Context, msg *nats.Msg) error

type handlerConfig struct {
	generateCorrelationID bool
	successLevel          slog.Level
}

// Option customizes [WrapHandler].
type Option func(*handlerConfig)

// WithGenerateCorrelationID controls whether [WrapHandler] allocates a fresh
// RFC 9562 UUIDv7 correlation_id when an incoming message header omits or
// carries an invalid correlation identifier (defaults to true).
func WithGenerateCorrelationID(enabled bool) Option {
	return func(cfg *handlerConfig) {
		cfg.generateCorrelationID = enabled
	}
}

// WithSuccessLevel configures the [slog.Level] emitted by [WrapHandler] when a
// message handler returns nil (defaults to [slog.LevelInfo]). Failed handlers
// always log at [slog.LevelError].
func WithSuccessLevel(level slog.Level) Option {
	return func(cfg *handlerConfig) {
		cfg.successLevel = level
	}
}

// headerCarrier adapts [nats.Header] to OpenTelemetry's
// [propagation.TextMapCarrier] using case-insensitive lookups so raw map
// literals (such as nats.Header{"traceparent": ...}) and canonical MIME headers
// (such as "Traceparent") both work reliably.
type headerCarrier struct {
	header nats.Header
}

// Get implements [propagation.TextMapCarrier] using case-insensitive header lookup.
func (c headerCarrier) Get(key string) string {
	return lookupHeader(c.header, key)
}

// Set implements [propagation.TextMapCarrier] by storing value under key when the header map is non-nil.
func (c headerCarrier) Set(key, value string) {
	if c.header == nil {
		return
	}
	c.header.Set(key, value)
}

// Keys implements [propagation.TextMapCarrier] by listing all keys present in the header map.
func (c headerCarrier) Keys() []string {
	keys := make([]string, 0, len(c.header))
	for k := range c.header {
		keys = append(keys, k)
	}
	return keys
}

// ExtractContext extracts correlation_id, user_uuid, group_id, character_uuid,
// world_server_id, and W3C Trace Context (traceparent/tracestate) from header
// into a derived [context.Context] (ADR-0003).
//
// Lookups are case-insensitive across both canonical HTTP/MIME header keys
// (for example, X-Correlation-ID, X-Group-ID, X-Character-ID) and snake_case
// aliases (correlation_id, group_id, character_uuid). Invalid or nil UUID
// values are ignored safely. If ctx is nil, [context.Background] is used.
func ExtractContext(ctx context.Context, header nats.Header) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(header) == 0 {
		return ctx
	}

	carrier := headerCarrier{header: header}
	if carrier.Get(logging.HeaderTraceparent) != "" {
		ctx = (propagation.TraceContext{}).Extract(ctx, carrier)
	}

	if raw := lookupHeader(header, logging.HeaderCorrelationID, logging.FieldCorrelationID); raw != "" {
		if id, err := uuid.ParseCorrelationID(raw); err == nil {
			ctx = logging.WithCorrelationID(ctx, id)
		}
	}

	if raw := lookupHeader(header, logging.HeaderUserID, logging.FieldUserUUID, "user_id"); raw != "" {
		if id, err := uuid.ParseUserID(raw); err == nil {
			ctx = logging.WithUserID(ctx, id)
		}
	}

	if raw := lookupHeader(header, logging.HeaderGroupID, logging.FieldGroupID); raw != "" {
		if id, err := uuid.ParseGroupID(raw); err == nil {
			ctx = logging.WithGroupID(ctx, id)
		}
	}

	if raw := lookupHeader(header, logging.HeaderCharacterID, logging.FieldCharacterUUID, "character_id"); raw != "" {
		if id, err := uuid.ParseCharacterID(raw); err == nil {
			ctx = logging.WithCharacterID(ctx, id)
		}
	}

	if raw := lookupHeader(header, logging.HeaderWorldServerID, logging.FieldWorldServerID); raw != "" {
		if id, err := uuid.ParseWorldServerID(raw); err == nil {
			ctx = logging.WithWorldServerID(ctx, id)
		}
	}

	return ctx
}

// ExtractMsgContext extracts correlation, domain, and W3C trace headers from
// msg into a derived [context.Context]. If msg is nil, ctx (or
// [context.Background] when nil) is returned unchanged.
func ExtractMsgContext(ctx context.Context, msg *nats.Msg) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if msg == nil {
		return ctx
	}
	return ExtractContext(ctx, msg.Header)
}

// InjectHeaders copies available correlation_id, domain UUIDs, and W3C trace
// headers from ctx into header and returns the populated [nats.Header]. If
// header is nil, a new header map is allocated.
func InjectHeaders(ctx context.Context, header nats.Header) nats.Header {
	if header == nil {
		header = nats.Header{}
	}
	if ctx == nil {
		return header
	}

	if id, ok := logging.CorrelationIDFromContext(ctx); ok {
		header.Set(logging.HeaderCorrelationID, id.String())
	}
	if id, ok := logging.UserIDFromContext(ctx); ok {
		header.Set(logging.HeaderUserID, id.String())
	}
	if id, ok := logging.GroupIDFromContext(ctx); ok {
		header.Set(logging.HeaderGroupID, id.String())
	}
	if id, ok := logging.CharacterIDFromContext(ctx); ok {
		header.Set(logging.HeaderCharacterID, id.String())
	}
	if id, ok := logging.WorldServerIDFromContext(ctx); ok {
		header.Set(logging.HeaderWorldServerID, id.String())
	}

	(propagation.TraceContext{}).Inject(ctx, headerCarrier{header: header})
	return header
}

// WrapHandler wraps next so incoming NATS/JetStream message headers enrich ctx
// before invoking next and emits structured completion or error logs via logger
// without logging raw message payloads (ADR-0003). If logger is nil, logs are
// discarded safely.
func WrapHandler(logger *slog.Logger, next HandlerFunc, opts ...Option) HandlerFunc {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	cfg := handlerConfig{
		generateCorrelationID: true,
		successLevel:          slog.LevelInfo,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	return func(ctx context.Context, msg *nats.Msg) error {
		start := time.Now()
		enrichedCtx := ExtractMsgContext(ctx, msg)
		if _, ok := logging.CorrelationIDFromContext(enrichedCtx); !ok && cfg.generateCorrelationID {
			if generated, err := uuid.NewCorrelationID(); err == nil {
				enrichedCtx = logging.WithCorrelationID(enrichedCtx, generated)
			}
		}

		var err error
		if next != nil {
			err = next(enrichedCtx, msg)
		}

		subject := ""
		if msg != nil {
			subject = msg.Subject
		}
		duration := time.Since(start)

		attrs := make([]slog.Attr, 0, 4)
		attrs = append(attrs,
			slog.String("nats_subject", subject),
			slog.Duration("duration", duration),
			slog.Float64("duration_ms", float64(duration.Microseconds())/1000.0),
		)

		if err != nil {
			attrs = append(attrs, slog.String("error", err.Error()))
			logger.LogAttrs(enrichedCtx, slog.LevelError, "nats message handling failed", attrs...)
			return err
		}

		logger.LogAttrs(enrichedCtx, cfg.successLevel, "nats message handled", attrs...)
		return nil
	}
}

func lookupHeader(header nats.Header, keys ...string) string {
	for _, key := range keys {
		// Fast path: canonical MIME header lookup and exact map key lookup.
		if val := strings.TrimSpace(header.Get(key)); val != "" {
			return val
		}
		if val := firstTrimmedValue(header[key]); val != "" {
			return val
		}
		// Fallback for non-canonical mixed-case raw map literals.
		for k, vals := range header {
			if strings.EqualFold(k, key) {
				if val := firstTrimmedValue(vals); val != "" {
					return val
				}
			}
		}
	}
	return ""
}

func firstTrimmedValue(vals []string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
