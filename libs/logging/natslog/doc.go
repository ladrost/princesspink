// SPDX-License-Identifier: BSD-3-Clause

// Package natslog provides NATS and JetStream header context extraction,
// injection, and consumer handler wrapping backed by PrincessPink's
// libs/logging stdlib log/slog layer (ADR-0003).
//
// [ExtractContext] and [ExtractMsgContext] extract correlation_id, user_uuid,
// group_id, character_uuid, world_server_id, and W3C Trace Context
// (traceparent/tracestate) headers from incoming NATS messages into a
// [context.Context] so every downstream *Context log call automatically carries
// full distributed trace and domain correlation without importing
// libs/telemetry.
//
// [InjectHeaders] performs the inverse operation for publishers and
// transactional outbox relays, and [WrapHandler] wraps consumer callbacks with
// automatic context extraction and structured completion/failure logging while
// never logging raw message payloads.
//
// See [ADR-0003], [ADR-0004], and [ADR-0014] for full specifications.
//
// [ADR-0003]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0003-shared-logging-library.md
// [ADR-0004]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0004-shared-opentelemetry-observability.md
// [ADR-0014]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md
package natslog
