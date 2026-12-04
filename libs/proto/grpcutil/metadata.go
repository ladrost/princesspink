// SPDX-License-Identifier: BSD-3-Clause

package grpcutil

import (
	"context"
	"log/slog"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	"github.com/ladrost/princesspink/libs/logging"
	"github.com/ladrost/princesspink/libs/logging/grpclog"
	"github.com/ladrost/princesspink/libs/uuid"
)

// Canonical lowercase gRPC metadata keys propagated across internal
// PrincessPink service-to-service calls (ADR-0003, ADR-0005, docs/api/README.md
// §5.4). Never place emails, passwords, MFA secrets, or raw tokens in gRPC
// metadata.
const (
	// MetadataCorrelationID carries the canonical RFC 9562 UUIDv7 workflow
	// correlation identifier.
	MetadataCorrelationID = grpclog.MetadataCorrelationID

	// MetadataServiceVersion carries the calling or serving microservice's
	// embedded semantic version (for example, "0.1.0").
	MetadataServiceVersion = "x-service-version"

	// MetadataUserID carries the non-PII authenticated user UUIDv7.
	MetadataUserID = grpclog.MetadataUserID

	// MetadataGroupID carries the active campaign Group UUIDv7.
	MetadataGroupID = grpclog.MetadataGroupID

	// MetadataCharacterID carries the target Character UUIDv7.
	MetadataCharacterID = grpclog.MetadataCharacterID

	// MetadataWorldServerID carries the active World Chat server UUIDv7.
	MetadataWorldServerID = grpclog.MetadataWorldServerID
)

type serviceVersionKey struct{}

// WithServiceVersion returns a derived context storing version as the remote
// peer's semantic service version. If ctx is nil, [context.Background] is used.
// If version is blank after trimming, ctx is returned unchanged.
func WithServiceVersion(ctx context.Context, version string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmed := strings.TrimSpace(version)
	if trimmed == "" {
		return ctx
	}
	return context.WithValue(ctx, serviceVersionKey{}, trimmed)
}

// ServiceVersionFromContext returns the remote peer's x-service-version stored
// by [WithServiceVersion] or present in incoming gRPC metadata on ctx. It
// returns ("", false) when ctx is nil or carries no service version.
func ServiceVersionFromContext(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	if v, ok := ctx.Value(serviceVersionKey{}).(string); ok && v != "" {
		return v, true
	}
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if v := firstMetadataValue(md, MetadataServiceVersion); v != "" {
			return v, true
		}
	}
	return "", false
}

// CorrelationIDFromContext resolves the RFC 9562 UUIDv7 correlation identifier
// from ctx by checking [logging.CorrelationIDFromContext] first and falling
// back to incoming gRPC metadata key [MetadataCorrelationID].
func CorrelationIDFromContext(ctx context.Context) (uuid.CorrelationID, bool) {
	if id, ok := logging.CorrelationIDFromContext(ctx); ok {
		return id, true
	}
	if ctx == nil {
		return uuid.CorrelationID{}, false
	}
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if raw := firstMetadataValue(md, MetadataCorrelationID, logging.FieldCorrelationID); raw != "" {
			if parsed, err := uuid.ParseCorrelationID(raw); err == nil {
				return parsed, true
			}
		}
	}
	return uuid.CorrelationID{}, false
}

// InjectOutgoingMetadata enriches ctx with outgoing gRPC metadata carrying
// x-correlation-id (reusing ctx's correlation ID or generating a fresh RFC 9562
// UUIDv7 via libs/uuid when missing), optional domain UUIDs (x-user-id,
// x-group-id, x-character-id, x-world-server-id), W3C trace context when
// present on ctx, and x-service-version when serviceVersion is non-empty.
//
// If ctx is nil, [context.Background] is used.
func InjectOutgoingMetadata(ctx context.Context, serviceVersion string) context.Context {
	ctx = ensureOutgoingContext(ctx, serviceVersion, true)
	return ctx
}

// MetadataUnaryClientInterceptor returns a [grpc.UnaryClientInterceptor] that
// ensures every outbound unary RPC carries a valid RFC 9562 UUIDv7
// x-correlation-id, propagates any PrincessPink domain UUIDs present on ctx,
// and stamps x-service-version with serviceVersion when non-empty.
func MetadataUnaryClientInterceptor(serviceVersion string) grpc.UnaryClientInterceptor {
	trimmedVersion := strings.TrimSpace(serviceVersion)
	return func(
		ctx context.Context,
		method string,
		req, reply any,
		cc *grpc.ClientConn,
		invoker grpc.UnaryInvoker,
		opts ...grpc.CallOption,
	) error {
		enrichedCtx := ensureOutgoingContext(ctx, trimmedVersion, false)
		return invoker(enrichedCtx, method, req, reply, cc, opts...)
	}
}

// MetadataStreamClientInterceptor returns a [grpc.StreamClientInterceptor] that
// ensures every outbound streaming RPC carries a valid RFC 9562 UUIDv7
// x-correlation-id, propagates any PrincessPink domain UUIDs present on ctx,
// and stamps x-service-version with serviceVersion when non-empty.
func MetadataStreamClientInterceptor(serviceVersion string) grpc.StreamClientInterceptor {
	trimmedVersion := strings.TrimSpace(serviceVersion)
	return func(
		ctx context.Context,
		desc *grpc.StreamDesc,
		cc *grpc.ClientConn,
		method string,
		streamer grpc.Streamer,
		opts ...grpc.CallOption,
	) (grpc.ClientStream, error) {
		enrichedCtx := ensureOutgoingContext(ctx, trimmedVersion, false)
		return streamer(enrichedCtx, desc, cc, method, opts...)
	}
}

// MetadataUnaryServerInterceptor returns a [grpc.UnaryServerInterceptor] that
// extracts incoming x-service-version metadata into ctx and attaches server
// response headers x-correlation-id and x-service-version.
func MetadataUnaryServerInterceptor(serviceVersion string, logger *slog.Logger) grpc.UnaryServerInterceptor {
	trimmedVersion := strings.TrimSpace(serviceVersion)
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		enrichedCtx, respMD := prepareServerMetadata(ctx, trimmedVersion)
		if len(respMD) > 0 {
			if err := grpc.SetHeader(enrichedCtx, respMD); err != nil {
				logger.DebugContext(enrichedCtx, "failed to attach gRPC response metadata headers", slog.String("error", err.Error()))
			}
		}
		return handler(enrichedCtx, req)
	}
}

// MetadataStreamServerInterceptor returns a [grpc.StreamServerInterceptor] that
// extracts incoming x-service-version metadata into the wrapped stream context
// and attaches server response headers x-correlation-id and x-service-version.
func MetadataStreamServerInterceptor(serviceVersion string, logger *slog.Logger) grpc.StreamServerInterceptor {
	trimmedVersion := strings.TrimSpace(serviceVersion)
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return func(srv any, ss grpc.ServerStream, _ *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		enrichedCtx, respMD := prepareServerMetadata(ss.Context(), trimmedVersion)
		if len(respMD) > 0 {
			if err := ss.SetHeader(respMD); err != nil {
				logger.DebugContext(enrichedCtx, "failed to attach gRPC stream response metadata headers", slog.String("error", err.Error()))
			}
		}
		wrapped := &wrappedServerStream{
			ServerStream: ss,
			ctx:          enrichedCtx,
		}
		return handler(srv, wrapped)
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

func prepareServerMetadata(ctx context.Context, serverVersion string) (context.Context, metadata.MD) {
	if ctx == nil {
		ctx = context.Background()
	}

	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if peerVersion := firstMetadataValue(md, MetadataServiceVersion); peerVersion != "" {
			ctx = WithServiceVersion(ctx, peerVersion)
		}
	}

	corrID, ok := CorrelationIDFromContext(ctx)
	if !ok {
		if generated, err := uuid.NewCorrelationID(); err == nil {
			corrID = generated
			ctx = logging.WithCorrelationID(ctx, corrID)
		}
	} else if _, inLogCtx := logging.CorrelationIDFromContext(ctx); !inLogCtx {
		ctx = logging.WithCorrelationID(ctx, corrID)
	}

	respMD := metadata.New(nil)
	if !corrID.IsNil() {
		respMD.Set(MetadataCorrelationID, corrID.String())
	}
	if serverVersion != "" {
		respMD.Set(MetadataServiceVersion, serverVersion)
	}
	return ctx, respMD
}

func ensureOutgoingContext(ctx context.Context, serviceVersion string, includeTrace bool) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}

	var md metadata.MD
	if existing, ok := metadata.FromOutgoingContext(ctx); ok {
		md = existing.Copy()
	} else {
		md = metadata.New(nil)
	}

	corrID := resolveOutgoingCorrelationID(ctx, md)
	if !corrID.IsNil() {
		ctx = logging.WithCorrelationID(ctx, corrID)
		md.Set(MetadataCorrelationID, corrID.String())
	}

	if id, ok := logging.UserIDFromContext(ctx); ok && firstMetadataValue(md, MetadataUserID) == "" {
		md.Set(MetadataUserID, id.String())
	}
	if id, ok := logging.GroupIDFromContext(ctx); ok && firstMetadataValue(md, MetadataGroupID) == "" {
		md.Set(MetadataGroupID, id.String())
	}
	if id, ok := logging.CharacterIDFromContext(ctx); ok && firstMetadataValue(md, MetadataCharacterID) == "" {
		md.Set(MetadataCharacterID, id.String())
	}
	if id, ok := logging.WorldServerIDFromContext(ctx); ok && firstMetadataValue(md, MetadataWorldServerID) == "" {
		md.Set(MetadataWorldServerID, id.String())
	}

	if trimmed := strings.TrimSpace(serviceVersion); trimmed != "" {
		md.Set(MetadataServiceVersion, trimmed)
	}

	outCtx := metadata.NewOutgoingContext(ctx, md)
	if includeTrace {
		// Delegate W3C traceparent/tracestate injection to grpclog when used
		// standalone outside otelgrpc's client stats handler.
		outCtx = grpclog.InjectOutgoingMetadata(outCtx)
	}
	return outCtx
}

func resolveOutgoingCorrelationID(ctx context.Context, outMD metadata.MD) uuid.CorrelationID {
	if id, ok := logging.CorrelationIDFromContext(ctx); ok {
		return id
	}
	if raw := firstMetadataValue(outMD, MetadataCorrelationID); raw != "" {
		if parsed, err := uuid.ParseCorrelationID(raw); err == nil {
			return parsed
		}
	}
	if inMD, ok := metadata.FromIncomingContext(ctx); ok {
		if raw := firstMetadataValue(inMD, MetadataCorrelationID, logging.FieldCorrelationID); raw != "" {
			if parsed, err := uuid.ParseCorrelationID(raw); err == nil {
				return parsed
			}
		}
	}
	if generated, err := uuid.NewCorrelationID(); err == nil {
		return generated
	}
	return uuid.CorrelationID{}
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
