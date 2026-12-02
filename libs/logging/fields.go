// SPDX-License-Identifier: BSD-3-Clause

package logging

import "github.com/ladrost/princesspink/libs/config"

// Canonical structured log field keys emitted uniformly across all PrincessPink
// microservices (ADR-0003, Concept §7.1).
const (
	// FieldServiceName is the immutable microservice name from libs/config.
	FieldServiceName = "service_name"

	// FieldServiceVersion is the immutable semantic service version from
	// services/<service>/VERSION injected via Makefile -ldflags.
	FieldServiceVersion = "service_version"

	// FieldGitCommit is the immutable short Git commit SHA injected via
	// Makefile -ldflags.
	FieldGitCommit = "git_commit"

	// FieldEnvironment is the immutable deployment environment (local, dev,
	// staging, or prod).
	FieldEnvironment = "environment"

	// FieldTraceID is the OpenTelemetry 32-hex-character distributed trace ID
	// extracted from trace.SpanFromContext(ctx).
	FieldTraceID = "trace_id"

	// FieldSpanID is the OpenTelemetry 16-hex-character span ID extracted from
	// trace.SpanFromContext(ctx).
	FieldSpanID = "span_id"

	// FieldCorrelationID is the RFC 9562 UUIDv7 workflow correlation ID from
	// libs/uuid.
	FieldCorrelationID = "correlation_id"

	// FieldUserUUID is the non-PII RFC 9562 UUIDv7 of the authenticated user.
	FieldUserUUID = "user_uuid"

	// FieldGroupID is the RFC 9562 UUIDv7 of the active RPG campaign Group.
	FieldGroupID = "group_id"

	// FieldCharacterUUID is the RFC 9562 UUIDv7 of the target Character entity.
	FieldCharacterUUID = "character_uuid"

	// FieldWorldServerID is the RFC 9562 UUIDv7 of the World Chat server
	// (ADR-0002).
	FieldWorldServerID = "world_server_id"
)

// RedactedValue is the constant placeholder substituted by [ReplaceAttr] for
// every sensitive key pattern, aligned with [config.RedactedValue].
const RedactedValue = config.RedactedValue

// Canonical cross-transport propagation header names shared by the ginlog,
// grpclog, and natslog adapters (ADR-0003, ADR-0004).
const (
	// HeaderCorrelationID propagates the RFC 9562 UUIDv7 correlation identifier
	// across HTTP headers, gRPC metadata, and NATS headers.
	HeaderCorrelationID = "X-Correlation-ID"

	// HeaderRequestID carries an optional upstream or client-supplied HTTP
	// request identifier logged as client_request_id.
	HeaderRequestID = "X-Request-ID"

	// HeaderUserID propagates the non-PII user UUID across internal transports.
	HeaderUserID = "X-User-ID"

	// HeaderGroupID propagates the campaign Group UUID across internal transports.
	HeaderGroupID = "X-Group-ID"

	// HeaderCharacterID propagates the Character UUID across internal transports.
	HeaderCharacterID = "X-Character-ID"

	// HeaderWorldServerID propagates the World Chat server UUID across internal
	// transports.
	HeaderWorldServerID = "X-World-Server-ID"

	// HeaderTraceparent is the W3C Trace Context primary propagation header.
	HeaderTraceparent = "traceparent"

	// HeaderTracestate is the W3C Trace Context vendor state propagation header.
	HeaderTracestate = "tracestate"
)
