// SPDX-License-Identifier: BSD-3-Clause

// Package logging implements PrincessPink's uniform structured logging layer
// built strictly on Go's standard library log/slog (ADR-0003).
//
// All PrincessPink microservices emit structured JSON records to os.Stdout for
// collection by Azure Monitor and Log Analytics, enriched automatically with
// immutable service metadata from libs/config, OpenTelemetry trace identifiers,
// and strongly typed domain identifiers from libs/uuid. Third-party logging
// frameworks such as Zap or Zerolog are prohibited (ADR-0003).
//
// # Logger Initialization and Dynamic Log Levels
//
// Call [New] once at service startup with [Config] (combining
// [config.LogConfig], [config.ServiceInfo], and [config.BuildInfo]) to obtain
// a [*slog.Logger] and its backing [*slog.LevelVar]:
//
//	logger, levelVar, err := logging.New(logging.Config{
//		Log:     cfg.Log,
//		Service: cfg.Service,
//		Build:   config.CurrentBuildInfo(),
//	})
//
// Every emitted record carries four immutable base resource fields:
// [FieldServiceName] ("service_name"), [FieldServiceVersion]
// ("service_version"), [FieldGitCommit] ("git_commit"), and [FieldEnvironment]
// ("environment").
//
// Human-readable text output (LOG_FORMAT=text) is permitted strictly when
// Service.Environment is [config.EnvironmentLocal]; cloud environments (dev,
// staging, and prod) reject text format fail-fast with
// [ErrCloudTextFormatForbidden].
//
// # Context Correlation (ContextHandler)
//
// Services must always invoke context-aware slog methods (InfoContext,
// WarnContext, ErrorContext, DebugContext, or LogAttrs; enforced by sloglint).
// [ContextHandler] automatically attaches:
//
//   - trace_id and span_id from go.opentelemetry.io/otel/trace.SpanFromContext
//     (avoiding any import cycle with libs/telemetry);
//   - correlation_id, user_uuid, group_id, character_uuid, and world_server_id
//     stored via [WithCorrelationID], [WithUserID], [WithGroupID],
//     [WithCharacterID], [WithWorldServerID], or [WithDomainContext] (and
//     extracted together via [DomainContextFromContext]).
//
// # Mandatory PII and Secret Redaction
//
// Every logger constructed by [New] or [NewTestLogger] applies [ReplaceAttr]
// unconditionally as the final attribute sanitizer so sensitive keys
// (password, secret, token, authorization, cookie, mfa_secret, dsn, email,
// client_assertion, access_token, private_key, and case/separator variants)
// always emit [RedactedValue] ("[REDACTED]"). Services must log non-PII
// user_uuid values rather than email addresses, raw tokens, or raw chat bodies.
//
// # Testing Helper
//
// Unit and deterministic simulation tests should construct loggers with
// [NewTestLogger] to capture and inspect structured JSON records in memory
// without writing noisy logs to stdout.
//
// # Transport Adapters
//
// Transport-specific middleware and interceptors live in focused sibling
// packages under this module so backend microservices only link the transports
// they actually use:
//
//   - github.com/ladrost/princesspink/libs/logging/ginlog: Gin HTTP middleware
//     logging route templates while skipping healthy /healthz and /readyz probes.
//   - github.com/ladrost/princesspink/libs/logging/grpclog: gRPC unary and
//     stream server interceptors enriching context from incoming metadata.
//   - github.com/ladrost/princesspink/libs/logging/natslog: NATS and JetStream
//     header context extraction, injection, and consumer handler wrapping.
//
// See [ADR-0003], [ADR-0014], and [ADR-0016] for full specifications.
//
// [ADR-0003]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0003-shared-logging-library.md
// [ADR-0014]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md
// [ADR-0016]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0016-technical-system-administration.md
package logging
