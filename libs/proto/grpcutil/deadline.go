// SPDX-License-Identifier: BSD-3-Clause

package grpcutil

import (
	"context"
	"sync"
	"time"

	"google.golang.org/grpc"
)

// DefaultClientCallTimeout is the default outbound unary gRPC deadline enforced
// when a caller omits a context deadline (ADR-0005, docs/api/README.md §5.4).
const DefaultClientCallTimeout = 5 * time.Second

// DefaultDeadlineUnaryClientInterceptor returns a [grpc.UnaryClientInterceptor]
// that attaches defaultTimeout whenever the caller's context has no deadline.
// Existing caller deadlines are preserved untouched. If defaultTimeout <= 0,
// [DefaultClientCallTimeout] is used.
func DefaultDeadlineUnaryClientInterceptor(defaultTimeout time.Duration) grpc.UnaryClientInterceptor {
	timeout := defaultTimeout
	if timeout <= 0 {
		timeout = DefaultClientCallTimeout
	}
	return func(
		ctx context.Context,
		method string,
		req, reply any,
		cc *grpc.ClientConn,
		invoker grpc.UnaryInvoker,
		opts ...grpc.CallOption,
	) error {
		if ctx == nil {
			ctx = context.Background()
		}
		if _, hasDeadline := ctx.Deadline(); !hasDeadline {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, timeout)
			defer cancel()
		}
		return invoker(ctx, method, req, reply, cc, opts...)
	}
}

// DefaultDeadlineStreamClientInterceptor returns a
// [grpc.StreamClientInterceptor] that attaches defaultTimeout to streaming RPCs
// whose caller context lacks a deadline. Existing caller deadlines are
// preserved untouched, and the derived timer is released automatically when
// stream setup fails or when [grpc.ClientStream.RecvMsg] terminates.
//
// If defaultTimeout <= 0, the returned interceptor passes calls through without
// adding a deadline so long-lived watch or chat streams remain governed by
// caller cancellation.
func DefaultDeadlineStreamClientInterceptor(defaultTimeout time.Duration) grpc.StreamClientInterceptor {
	return func(
		ctx context.Context,
		desc *grpc.StreamDesc,
		cc *grpc.ClientConn,
		method string,
		streamer grpc.Streamer,
		opts ...grpc.CallOption,
	) (grpc.ClientStream, error) {
		if ctx == nil {
			ctx = context.Background()
		}
		if defaultTimeout <= 0 {
			return streamer(ctx, desc, cc, method, opts...)
		}
		if _, hasDeadline := ctx.Deadline(); hasDeadline {
			return streamer(ctx, desc, cc, method, opts...)
		}

		streamCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
		stream, err := streamer(streamCtx, desc, cc, method, opts...)
		if err != nil {
			cancel()
			return nil, err
		}
		return &deadlineClientStream{
			ClientStream: stream,
			cancel:       cancel,
		}, nil
	}
}

type deadlineClientStream struct {
	grpc.ClientStream
	cancelOnce sync.Once
	cancel     context.CancelFunc
}

func (s *deadlineClientStream) release() {
	s.cancelOnce.Do(s.cancel)
}

// RecvMsg implements [grpc.ClientStream] and releases the derived deadline timer on stream error.
func (s *deadlineClientStream) RecvMsg(m any) error {
	err := s.ClientStream.RecvMsg(m)
	if err != nil {
		s.release()
	}
	return err
}

// SendMsg implements [grpc.ClientStream] and releases the derived deadline timer on stream error.
func (s *deadlineClientStream) SendMsg(m any) error {
	err := s.ClientStream.SendMsg(m)
	if err != nil {
		s.release()
	}
	return err
}
