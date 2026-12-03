// SPDX-License-Identifier: BSD-3-Clause

// Package grpcutil provides PrincessPink's shared gRPC server and client
// factories, mandatory cloud mTLS (TLS 1.3) transport credential guards,
// metadata propagation, panic recovery, default client call deadlines, standard
// gRPC health registration with graceful drain hooks, and environment-gated
// server reflection (ADR-0005, ADR-0012, ADR-0014, ADR-0018).
//
// # Mandatory Cloud mTLS (TLS 1.3)
//
// Every server created with [NewServer] and every client created with
// [NewClient] enforces end-to-end TLS 1.3 mutual TLS in all cloud deployment
// environments ([config.EnvironmentDev], [config.EnvironmentStaging], and
// [config.EnvironmentProd]). Plaintext connections and
// insecure.NewCredentials() are accepted strictly in [config.EnvironmentLocal]
// and rejected fail-fast with [ErrInsecureCloudConfig] (wrapping
// [config.ErrInsecureCloudConfig]) outside local mode.
//
// # Pre-Wired Observability, Logging, Recovery & Metadata
//
// Servers constructed by [NewServer] wire:
//
//   - OpenTelemetry stats handlers via [grpctel.NewServerHandler] (skipping
//     standard gRPC health probes by default and propagating W3C Trace Context
//     and Baggage).
//   - Structured stdlib log/slog interceptors via [grpclog.UnaryServerInterceptor]
//     and [grpclog.StreamServerInterceptor].
//   - Correlation and version metadata propagation (x-correlation-id via
//     libs/uuid and x-service-version).
//   - Panic recovery interceptors converting handler panics into sanitized
//     codes.Internal responses without leaking stack traces to callers.
//   - Standard grpc.health.v1.Health registration with [Server.MarkNotServing]
//     and [WithOnDrain] hooks for Eco Modus SIGTERM draining.
//   - gRPC Server Reflection enabled strictly in local and dev environments
//     (disabled in staging and prod).
//
// Clients constructed by [NewClient] wire [grpctel.NewClientHandler],
// mandatory default outbound unary call deadlines (default
// [DefaultClientCallTimeout]), and automatic outgoing propagation of
// x-correlation-id (generating a fresh RFC 9562 UUIDv7 when absent), domain
// UUIDs, and x-service-version.
//
// See [ADR-0005], [ADR-0012], [ADR-0014], and [ADR-0018] for full
// specifications.
//
// [ADR-0005]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md
// [ADR-0012]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md
// [ADR-0014]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md
// [ADR-0018]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md
package grpcutil
