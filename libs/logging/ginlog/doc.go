// SPDX-License-Identifier: BSD-3-Clause

// Package ginlog provides Gin HTTP structured logging middleware backed by
// PrincessPink's libs/logging stdlib log/slog layer (ADR-0003).
//
// [Middleware] extracts or generates an RFC 9562 UUIDv7 correlation_id (via
// libs/uuid), attaches it to both the request [context.Context] and the
// outbound X-Correlation-ID response header, and logs the HTTP method, matched
// Gin route template (never raw query strings or tokens), status code, latency,
// response size, and optional client_request_id.
//
// Healthy Kubernetes liveness and readiness probe requests (/healthz and
// /readyz returning HTTP status < 400 with zero Gin errors) are skipped to
// avoid log noise, while failing probes (for example, HTTP 503 during Eco
// Modus SIGTERM drain) are always logged.
//
// See [ADR-0003] and [ADR-0014] for full specifications.
//
// [ADR-0003]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0003-shared-logging-library.md
// [ADR-0014]: https://github.com/ladrost/princesspink/blob/main/docs/architecture/ADR-0014-compulsory-go-and-open-source-source-code-documentation.md
package ginlog
