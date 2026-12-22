// SPDX-License-Identifier: BSD-3-Clause

// Package grpcutil provides PrincessPink's shared gRPC server and client
// factories, mandatory cloud Post-Quantum Hybrid mTLS (TLS 1.3) transport
// credential guards, metadata propagation, panic recovery, default client call
// deadlines, standard gRPC health registration with graceful drain hooks, and
// environment-gated server reflection (ADR-0005, ADR-0012, ADR-0014, ADR-0018,
// ADR-0024).
//
// # Mandatory Cloud Post-Quantum Hybrid mTLS (TLS 1.3)
//
// Every server created with [NewServer] and every client created with
// [NewClient] inherits Go 1.27+ Post-Quantum Hybrid TLS 1.3 key exchange
// (prioritizing SecP384r1MLKEM1024, X25519MLKEM768, SecP256r1MLKEM768, and
// optional MLKEM1024) and FIPS 204 ML-DSA-65/ML-DSA-87 X.509 certificate
// support from libs/config, enforcing end-to-end mutual TLS in all cloud
// deployment environments ([config.EnvironmentDev], [config.EnvironmentStaging],
// and [config.EnvironmentProd]). Plaintext connections,
// insecure.NewCredentials(), TLS_PQ_REQUIRED=false, and classical-only curve
// overrides are rejected fail-fast with [ErrInsecureCloudConfig] (wrapping
// [config.ErrInsecureCloudConfig]) outside [config.EnvironmentLocal].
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
// Clients constructed by [NewClient] (or [DialClient]) wire
// [grpctel.NewClientHandler], mandatory default outbound unary call deadlines
// (default [DefaultClientCallTimeout]), and automatic outgoing propagation of
// x-correlation-id (generating a fresh RFC 9562 UUIDv7 when absent), domain
// UUIDs, and x-service-version, while [TLSConfigFromFileOptions],
// [TLSConfigFromServerConfig], and [TLSConfigFromServerAndEncryption] adapt
// libs/config TLS policies uniformly.
//
// See [ADR-0005], [ADR-0012], [ADR-0014], [ADR-0018], and [ADR-0024] for full
// specifications.
//
// [ADR-0005]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0005-shared-grpc-protobuf-contracts.md
// [ADR-0012]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md
// [ADR-0014]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md
// [ADR-0018]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md
// [ADR-0024]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md
package grpcutil
