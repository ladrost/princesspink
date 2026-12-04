// SPDX-License-Identifier: BSD-3-Clause

package grpclog

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/ladrost/princesspink/libs/logging"
	"github.com/ladrost/princesspink/libs/uuid"
)

// Lowercase gRPC metadata keys matching HTTP/2 header normalization rules.
const (
	// MetadataCorrelationID is the gRPC metadata key carrying the RFC 9562
	// UUIDv7 correlation identifier.
	MetadataCorrelationID = "x-correlation-id"

	// MetadataUserID is the gRPC metadata key carrying the non-PII user UUID.
	MetadataUserID = "x-user-id"

	// MetadataGroupID is the gRPC metadata key carrying the campaign Group UUID.
	MetadataGroupID = "x-group-id"

	// MetadataCharacterID is the gRPC metadata key carrying the Character UUID.
	MetadataCharacterID = "x-character-id"

	// MetadataWorldServerID is the gRPC metadata key carrying the World Chat
	// server UUID.
	MetadataWorldServerID = "x-world-server-id"
)

type interceptorConfig struct {
	skipMethods           map[string]struct{}
	generateCorrelationID bool
}

// Option customizes [UnaryServerInterceptor], [StreamServerInterceptor], and
// [EnrichContextFromMetadata].
type Option func(*interceptorConfig)

// WithSkipMethods overrides the set of full gRPC method names skipped when the
// RPC succeeds with [codes.OK]. By default, "/grpc.health.v1.Health/Check" and
// "/grpc.health.v1.Health/Watch" are skipped on OK and logged on failure.
func WithSkipMethods(methods ...string) Option {
	return func(cfg *interceptorConfig) {
		cfg.skipMethods = make(map[string]struct{}, len(methods))
		for _, m := range methods {
			if trimmed := strings.TrimSpace(m); trimmed != "" {
				cfg.skipMethods[trimmed] = struct{}{}
			}
		}
	}
}

// WithGenerateCorrelationID controls whether incoming RPCs lacking a valid
// x-correlation-id metadata value receive a newly generated RFC 9562 UUIDv7
// correlation_id (defaults to true).
func WithGenerateCorrelationID(enabled bool) Option {
	return func(cfg *interceptorConfig) {
		cfg.generateCorrelationID = enabled
	}
}

func defaultConfig(opts ...Option) interceptorConfig {
	cfg := interceptorConfig{
		skipMethods: map[string]struct{}{
			"/grpc.health.v1.Health/Check": {},
			"/grpc.health.v1.Health/Watch": {},
		},
		generateCorrelationID: true,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return cfg
}

// metadataCarrier adapts gRPC [metadata.MD] to OpenTelemetry's
// [propagation.TextMapCarrier] for W3C traceparent/tracestate extraction and
// injection without importing libs/telemetry.
type metadataCarrier metadata.MD

// Get implements [propagation.TextMapCarrier] by returning the first metadata value for key.
func (c metadataCarrier) Get(key string) string {
	vals := metadata.MD(c).Get(key)
	if len(vals) == 0 {
		return ""
	}
	return vals[0]
}

// Set implements [propagation.TextMapCarrier] by writing value under the lowercase metadata key.
func (c metadataCarrier) Set(key, value string) {
	metadata.MD(c).Set(strings.ToLower(key), value)
}

// Keys implements [propagation.TextMapCarrier] by listing all keys present in the metadata map.
func (c metadataCarrier) Keys() []string {
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	return keys
}

// EnrichContextFromMetadata extracts correlation_id, optional PrincessPink
// domain UUIDs (user_uuid, group_id, character_uuid, world_server_id), and W3C
// Trace Context (traceparent/tracestate) from incoming gRPC metadata on ctx
// (ADR-0003).
//
// Existing active OpenTelemetry spans on ctx (for example, created by otelgrpc)
// are preserved untouched. Invalid or nil UUID metadata values are ignored
// safely.
func EnrichContextFromMetadata(ctx context.Context, opts ...Option) context.Context {
	return enrichContext(ctx, defaultConfig(opts...))
}

func enrichContext(ctx context.Context, cfg interceptorConfig) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}

	md, hasMD := metadata.FromIncomingContext(ctx)
	if hasMD {
		if !trace.SpanFromContext(ctx).SpanContext().IsValid() {
			ctx = (propagation.TraceContext{}).Extract(ctx, metadataCarrier(md))
		}

		if _, ok := logging.CorrelationIDFromContext(ctx); !ok {
			if raw := firstMetadataValue(md, MetadataCorrelationID, logging.FieldCorrelationID); raw != "" {
				if parsed, err := uuid.ParseCorrelationID(raw); err == nil {
					ctx = logging.WithCorrelationID(ctx, parsed)
				}
			}
		}

		if _, ok := logging.UserIDFromContext(ctx); !ok {
			if raw := firstMetadataValue(md, MetadataUserID, logging.FieldUserUUID); raw != "" {
				if parsed, err := uuid.ParseUserID(raw); err == nil {
					ctx = logging.WithUserID(ctx, parsed)
				}
			}
		}

		if _, ok := logging.GroupIDFromContext(ctx); !ok {
			if raw := firstMetadataValue(md, MetadataGroupID, logging.FieldGroupID); raw != "" {
				if parsed, err := uuid.ParseGroupID(raw); err == nil {
					ctx = logging.WithGroupID(ctx, parsed)
				}
			}
		}

		if _, ok := logging.CharacterIDFromContext(ctx); !ok {
			if raw := firstMetadataValue(md, MetadataCharacterID, logging.FieldCharacterUUID); raw != "" {
				if parsed, err := uuid.ParseCharacterID(raw); err == nil {
					ctx = logging.WithCharacterID(ctx, parsed)
				}
			}
		}

		if _, ok := logging.WorldServerIDFromContext(ctx); !ok {
			if raw := firstMetadataValue(md, MetadataWorldServerID, logging.FieldWorldServerID); raw != "" {
				if parsed, err := uuid.ParseWorldServerID(raw); err == nil {
					ctx = logging.WithWorldServerID(ctx, parsed)
				}
			}
		}
	}

	if _, ok := logging.CorrelationIDFromContext(ctx); !ok && cfg.generateCorrelationID {
		if generated, err := uuid.NewCorrelationID(); err == nil {
			ctx = logging.WithCorrelationID(ctx, generated)
		}
	}

	return ctx
}

// InjectOutgoingMetadata copies available correlation_id, domain UUIDs, and W3C
// trace context from ctx into outgoing gRPC metadata for downstream RPC calls.
// If ctx is nil, [context.Background] is used.
func InjectOutgoingMetadata(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}

	var md metadata.MD
	if existing, ok := metadata.FromOutgoingContext(ctx); ok {
		md = existing.Copy()
	} else {
		md = metadata.New(nil)
	}

	if id, ok := logging.CorrelationIDFromContext(ctx); ok {
		md.Set(MetadataCorrelationID, id.String())
	}
	if id, ok := logging.UserIDFromContext(ctx); ok {
		md.Set(MetadataUserID, id.String())
	}
	if id, ok := logging.GroupIDFromContext(ctx); ok {
		md.Set(MetadataGroupID, id.String())
	}
	if id, ok := logging.CharacterIDFromContext(ctx); ok {
		md.Set(MetadataCharacterID, id.String())
	}
	if id, ok := logging.WorldServerIDFromContext(ctx); ok {
		md.Set(MetadataWorldServerID, id.String())
	}
	(propagation.TraceContext{}).Inject(ctx, metadataCarrier(md))

	return metadata.NewOutgoingContext(ctx, md)
}

// UnaryServerInterceptor returns a [grpc.UnaryServerInterceptor] that enriches
// ctx from incoming gRPC metadata and emits structured completion logs via
// logger (ADR-0003). If logger is nil, logs are discarded safely.
func UnaryServerInterceptor(logger *slog.Logger, opts ...Option) grpc.UnaryServerInterceptor {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	cfg := defaultConfig(opts...)

	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		start := time.Now()
		enrichedCtx := enrichContext(ctx, cfg)

		resp, err := handler(enrichedCtx, req)

		method := ""
		if info != nil {
			method = info.FullMethod
		}
		logRPCCompletion(enrichedCtx, logger, cfg.skipMethods, "unary", method, time.Since(start), err)
		return resp, err
	}
}

// StreamServerInterceptor returns a [grpc.StreamServerInterceptor] that wraps
// the incoming [grpc.ServerStream] with an enriched context from incoming gRPC
// metadata and emits structured completion logs via logger (ADR-0003). If
// logger is nil, logs are discarded safely.
func StreamServerInterceptor(logger *slog.Logger, opts ...Option) grpc.StreamServerInterceptor {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	cfg := defaultConfig(opts...)

	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		start := time.Now()
		enrichedCtx := enrichContext(ss.Context(), cfg)
		wrapped := &wrappedServerStream{
			ServerStream: ss,
			ctx:          enrichedCtx,
		}

		err := handler(srv, wrapped)

		method := ""
		if info != nil {
			method = info.FullMethod
		}
		logRPCCompletion(enrichedCtx, logger, cfg.skipMethods, "stream", method, time.Since(start), err)
		return err
	}
}

type wrappedServerStream struct {
	grpc.ServerStream
	//nolint:containedctx // grpc.ServerStream.Context() requires returning the interceptor-enriched context per google.golang.org/grpc API.
	ctx context.Context
}

// Context implements [grpc.ServerStream] by returning the interceptor-enriched context.
func (w *wrappedServerStream) Context() context.Context {
	return w.ctx
}

func logRPCCompletion(
	ctx context.Context,
	logger *slog.Logger,
	skipMethods map[string]struct{},
	rpcType string,
	method string,
	duration time.Duration,
	err error,
) {
	code := status.Code(err)
	if code == codes.OK {
		if _, skip := skipMethods[method]; skip {
			return
		}
	}

	attrs := make([]slog.Attr, 0, 6)
	attrs = append(attrs,
		slog.String("grpc_method", method),
		slog.String("grpc_type", rpcType),
		slog.String("grpc_code", code.String()),
		slog.Duration("duration", duration),
		slog.Float64("duration_ms", float64(duration.Microseconds())/1000.0),
	)
	if err != nil {
		attrs = append(attrs, slog.String("grpc_error", status.Convert(err).Message()))
	}

	logger.LogAttrs(ctx, codeToLevel(code), "grpc request completed", attrs...)
}

func codeToLevel(code codes.Code) slog.Level {
	switch code {
	case codes.OK:
		return slog.LevelInfo
	case codes.Canceled,
		codes.InvalidArgument,
		codes.NotFound,
		codes.AlreadyExists,
		codes.PermissionDenied,
		codes.ResourceExhausted,
		codes.FailedPrecondition,
		codes.Aborted,
		codes.OutOfRange,
		codes.Unauthenticated:
		return slog.LevelWarn
	default:
		return slog.LevelError
	}
}

func firstMetadataValue(md metadata.MD, keys ...string) string {
	for _, key := range keys {
		vals := md.Get(key)
		for _, v := range vals {
			if trimmed := strings.TrimSpace(v); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}
