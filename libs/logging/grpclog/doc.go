// SPDX-License-Identifier: BSD-3-Clause

// Package grpclog provides gRPC unary and stream server interceptors and
// metadata propagation helpers backed by PrincessPink's libs/logging stdlib
// log/slog layer (ADR-0003, ADR-0005).
//
// [UnaryServerInterceptor] and [StreamServerInterceptor] enrich the RPC
// [context.Context] from incoming gRPC metadata (x-correlation-id, optional
// domain UUIDs, and W3C traceparent/tracestate when no active span is already
// attached by otelgrpc), invoke the handler, and emit structured completion
// logs containing grpc_method, grpc_type, grpc_code, duration, and duration_ms
// without logging raw Protobuf payloads.
//
// Healthy gRPC health probe RPCs (/grpc.health.v1.Health/Check and
// /grpc.health.v1.Health/Watch returning codes.OK) are skipped by default while
// failing probes are always logged.
//
// See [ADR-0003], [ADR-0005], and [ADR-0014] for full specifications.
//
// [ADR-0003]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0003-shared-logging-library.md
// [ADR-0005]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md
// [ADR-0014]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md
package grpclog
