// SPDX-License-Identifier: BSD-3-Clause

package grpcutil

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"

	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ladrost/princesspink/libs/telemetry"
)

// PanicHandlerFunc is an optional callback invoked after a gRPC server
// interceptor recovers a handler panic (for example, to increment a
// low-cardinality Prometheus panic counter). Implementations must not panic.
type PanicHandlerFunc func(ctx context.Context, fullMethod string, recovered any)

// RecoveryUnaryServerInterceptor returns a [grpc.UnaryServerInterceptor] that
// catches panics from downstream interceptors or RPC handlers, logs the panic
// and stack trace via logger with full request correlation context, records an
// error on the active OpenTelemetry span, and returns a sanitized
// [codes.Internal] error without leaking panic details or stack traces to
// callers (ADR-0005, AGENTS.md §5.4).
func RecoveryUnaryServerInterceptor(logger *slog.Logger, onPanic PanicHandlerFunc) grpc.UnaryServerInterceptor {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		defer func() {
			if recovered := recover(); recovered != nil {
				method := ""
				if info != nil {
					method = info.FullMethod
				}
				handleRecoveredPanic(ctx, logger, onPanic, "unary", method, recovered)
				resp = nil
				err = status.Error(codes.Internal, "internal server error")
			}
		}()
		return handler(ctx, req)
	}
}

// RecoveryStreamServerInterceptor returns a [grpc.StreamServerInterceptor] that
// catches panics from downstream interceptors or stream handlers, logs the
// panic and stack trace via logger with full request correlation context,
// records an error on the active OpenTelemetry span, and returns a sanitized
// [codes.Internal] error without leaking panic details or stack traces to
// callers (ADR-0005, AGENTS.md §5.4).
func RecoveryStreamServerInterceptor(logger *slog.Logger, onPanic PanicHandlerFunc) grpc.StreamServerInterceptor {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) (err error) {
		defer func() {
			if recovered := recover(); recovered != nil {
				method := ""
				if info != nil {
					method = info.FullMethod
				}
				var ctx context.Context
				if ss != nil {
					ctx = ss.Context()
				}
				handleRecoveredPanic(ctx, logger, onPanic, "stream", method, recovered)
				err = status.Error(codes.Internal, "internal server error")
			}
		}()
		return handler(srv, ss)
	}
}

func handleRecoveredPanic(
	ctx context.Context,
	logger *slog.Logger,
	onPanic PanicHandlerFunc,
	rpcType string,
	method string,
	recovered any,
) {
	if ctx == nil {
		ctx = context.Background()
	}

	logger.ErrorContext(ctx, "grpc handler panicked",
		slog.String("grpc_method", method),
		slog.String("grpc_type", rpcType),
		slog.String("panic_type", fmt.Sprintf("%T", recovered)),
		slog.String("panic", fmt.Sprint(recovered)),
		slog.String("stack", string(debug.Stack())),
	)

	telemetry.RecordSpanError(
		trace.SpanFromContext(ctx),
		fmt.Errorf("grpc %s handler panicked (%T)", rpcType, recovered),
	)

	if onPanic != nil {
		onPanic(ctx, method, recovered)
	}
}
