// SPDX-License-Identifier: BSD-3-Clause

// Package gintel provides PrincessPink's Gin HTTP OpenTelemetry middleware
// wrapping go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin
// (ADR-0004).
//
// [Middleware] extracts W3C Trace Context (traceparent, tracestate) and W3C
// Baggage headers from incoming HTTP requests, records low-cardinality Gin
// route templates (c.FullPath(), falling back to "unmatched" so raw URLs and
// query tokens never create unbounded span names or metric series), and skips
// noisy operational probes (/healthz, /readyz, /metrics) by default.
//
// Isolating Gin instrumentation in this subpackage keeps non-HTTP backend
// microservices free of Gin dependencies.
package gintel
