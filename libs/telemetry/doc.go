// SPDX-License-Identifier: BSD-3-Clause

// Package telemetry implements PrincessPink's unified OpenTelemetry tracing,
// Prometheus metrics exposition, and Eco Modus operational probe runtime
// (ADR-0004, ADR-0012, ADR-0018, ADR-0022, ADR-0024).
//
// # Unified Bootstrap and Graceful Shutdown
//
// Microservices initialize observability once in main via [Init] with [Config]
// (combining [config.ServiceInfo], [config.TelemetryConfig], and optional
// [config.ServerConfig]) and link-time [config.BuildInfo]:
//
//	rt, err := telemetry.Init(ctx, telemetry.Config{
//		Service:   cfg.Service,
//		Telemetry: cfg.Telemetry,
//		Server:    cfg.Server,
//	}, config.CurrentBuildInfo())
//	if err != nil {
//		return err
//	}
//	defer func() {
//		_ = rt.Shutdown(shutdownCtx)
//	}()
//
// [Init] populates standard OpenTelemetry resource attributes (service.name,
// service.version, service.namespace, deployment.environment,
// deployment.environment.name, and service.instance.id), installs composite W3C
// Trace Context and W3C Baggage propagators, configures parent-based trace
// sampling, bridges OpenTelemetry metrics to a dedicated Prometheus registry
// (including Go runtime metrics), and configures Post-Quantum Hybrid TLS 1.3 /
// mTLS OTLP/gRPC span export (prioritizing SecP384r1MLKEM1024, X25519MLKEM768,
// SecP256r1MLKEM768, optional MLKEM1024, and ML-DSA-65/ML-DSA-87 certificates
// inherited from libs/config per ADR-0024).
//
// When OTEL_EXPORTER_OTLP_ENDPOINT is unset in [config.EnvironmentLocal], [Init]
// cleanly falls back to a local no-op trace exporter while keeping W3C trace
// generation (for log-trace correlation with libs/logging) and Prometheus
// /metrics exposition active. In cloud environments (dev, staging, and prod),
// [Init] fails fast with [ErrInsecureCloudConfig] if plaintext OTLP, disabled
// TLS 1.3 / mTLS, TLS_PQ_REQUIRED=false, certificate verification bypass, or
// unencrypted /metrics is configured (ADR-0012, ADR-0024).
//
// # Internal Admin Server (:9090) and Eco Modus Probes
//
// [AdminServer] exposes operational endpoints on an internal-only management
// port (default 9090, over mandatory Post-Quantum Hybrid HTTPS TLS 1.3 / mTLS
// in cloud environments and never exposed on public ingress):
//
//   - /healthz returns liveness status, process identity, and embedded
//     service_version metadata.
//   - /readyz runs registered dependency checks ([CheckFunc]) in parallel with
//     a fast bounded timeout supporting Kubernetes startupProbe periodSeconds: 1
//     and immediately flips to HTTP 503 Service Unavailable upon [Runtime.MarkNotReady]
//     during SIGTERM graceful drain (ADR-0018).
//   - /metrics exposes the bridged Prometheus registry.
//
// # Low-Cardinality Metrics and Domain Helpers
//
// [MetricBuilder] enforces PrincessPink's princesspink_<domain>_<metric>_<unit>
// naming standard and rejects high-cardinality labels (such as user_uuid,
// character_uuid, group_id, ejaculation_id, and connection_id) with
// [ErrHighCardinalityLabel]. First-class metric sets cover Eco Modus
// active-role presence gauges ([RolePresenceMetrics]), tier lifecycle metrics
// ([EcoMetrics]), ADR-0022 WebSocket ws_class metrics ([WebSocketMetrics]), and
// gRPC fan-out degradation counters ([FanOutMetrics]).
//
// # Transport Instrumentation
//
// [NATSHeaderCarrier] adapts NATS headers (nats.Header or map[string][]string)
// for W3C trace and baggage propagation without pulling NATS into packages that
// do not use it. Framework-specific adapters live in sibling packages so
// services only link the transports they require:
//
//   - github.com/ladrost/princesspink/libs/telemetry/gintel: Gin otelgin HTTP
//     middleware recording route templates and skipping probe paths.
//   - github.com/ladrost/princesspink/libs/telemetry/grpctel: gRPC otelgrpc
//     server and client stats handler constructors.
//   - github.com/ladrost/princesspink/libs/telemetry/natstel: NATS JetStream
//     header propagation and producer/consumer span helpers.
//
// See [ADR-0004], [ADR-0012], [ADR-0014], [ADR-0018], [ADR-0022], and
// [ADR-0024] for full specifications.
//
// [ADR-0004]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0004-shared-opentelemetry-observability.md
// [ADR-0012]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0012-private-subnet-isolation-and-encrypted-cloud-communication.md
// [ADR-0014]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md
// [ADR-0018]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0018-eco-modus-on-demand-microservice-activation.md
// [ADR-0022]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0022-websocket-website-ui-counterparts-and-internal-data-transfer.md
// [ADR-0024]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0024-quantum-safe-cryptography-encryption-at-rest-and-column-field-encryption.md
package telemetry
