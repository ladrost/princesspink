// SPDX-License-Identifier: BSD-3-Clause

// Package grpctel provides PrincessPink's gRPC OpenTelemetry stats handler
// constructors wrapping go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc
// (ADR-0004, ADR-0005).
//
// Pass [NewServerHandler] to grpc.StatsHandler on every internal gRPC server
// and [NewClientHandler] to grpc.WithStatsHandler on every gRPC client so W3C
// Trace Context, W3C Baggage, and RPC latency/count metrics flow uniformly
// across service fan-outs (for example, sheet-aggregator -> attr-* and
// stats-aggregator -> stats-*).
//
// By default, [NewServerHandler] excludes noisy gRPC health probe methods
// ("/grpc.health.v1.Health/Check" and "/grpc.health.v1.Health/Watch") from
// tracing.
package grpctel
