// SPDX-License-Identifier: BSD-3-Clause

package ginlog

import (
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"

	"github.com/ladrost/princesspink/libs/logging"
	"github.com/ladrost/princesspink/libs/uuid"
)

const (
	unmatchedRouteLabel = "unmatched"
	maxRequestIDLen     = 128
)

type middlewareConfig struct {
	skipPaths             map[string]struct{}
	correlationHeader     string
	requestIDHeader       string
	generateCorrelationID bool
}

// Option customizes the behavior of [Middleware].
type Option func(*middlewareConfig)

// WithSkipPaths overrides the set of probe paths skipped when healthy (HTTP
// status < 400 and no Gin errors). By default, "/healthz" and "/readyz" are
// skipped when healthy and logged when unhealthy (ADR-0003).
func WithSkipPaths(paths ...string) Option {
	return func(cfg *middlewareConfig) {
		cfg.skipPaths = make(map[string]struct{}, len(paths))
		for _, p := range paths {
			if trimmed := strings.TrimSpace(p); trimmed != "" {
				cfg.skipPaths[trimmed] = struct{}{}
			}
		}
	}
}

// WithCorrelationHeader overrides the HTTP header name used to read and echo
// the RFC 9562 UUIDv7 correlation ID (defaults to
// [logging.HeaderCorrelationID], "X-Correlation-ID").
func WithCorrelationHeader(header string) Option {
	return func(cfg *middlewareConfig) {
		if trimmed := strings.TrimSpace(header); trimmed != "" {
			cfg.correlationHeader = trimmed
		}
	}
}

// WithRequestIDHeader overrides the HTTP header name inspected for an optional
// client request ID logged as client_request_id (defaults to
// [logging.HeaderRequestID], "X-Request-ID").
func WithRequestIDHeader(header string) Option {
	return func(cfg *middlewareConfig) {
		if trimmed := strings.TrimSpace(header); trimmed != "" {
			cfg.requestIDHeader = trimmed
		}
	}
}

// WithGenerateCorrelationID controls whether [Middleware] generates a fresh
// RFC 9562 UUIDv7 correlation_id when the request carries no valid correlation
// header (defaults to true).
func WithGenerateCorrelationID(enabled bool) Option {
	return func(cfg *middlewareConfig) {
		cfg.generateCorrelationID = enabled
	}
}

// Middleware returns a [gin.HandlerFunc] that propagates correlation_id on the
// request context and response header and logs structured request metadata
// using logger (ADR-0003).
//
// Route templates are read from [gin.Context.FullPath] (falling back to
// "unmatched" on 404/405 responses) so query strings, tokens, and high-cardinality
// URL paths are never written to logs. Healthy /healthz and /readyz probe
// requests (status < 400 with zero errors) are skipped automatically unless
// overridden via [WithSkipPaths]. If logger is nil, logs are discarded safely.
func Middleware(logger *slog.Logger, opts ...Option) gin.HandlerFunc {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	cfg := middlewareConfig{
		skipPaths: map[string]struct{}{
			"/healthz": {},
			"/readyz":  {},
		},
		correlationHeader:     logging.HeaderCorrelationID,
		requestIDHeader:       logging.HeaderRequestID,
		generateCorrelationID: true,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	return func(c *gin.Context) {
		start := time.Now()
		ctx := c.Request.Context()

		corrID, hasCorrID := logging.CorrelationIDFromContext(ctx)
		if !hasCorrID {
			if parsed, err := uuid.ParseCorrelationID(strings.TrimSpace(c.GetHeader(cfg.correlationHeader))); err == nil {
				corrID = parsed
				hasCorrID = true
			} else if cfg.generateCorrelationID {
				if generated, genErr := uuid.NewCorrelationID(); genErr == nil {
					corrID = generated
					hasCorrID = true
				}
			}
		}

		if hasCorrID {
			ctx = logging.WithCorrelationID(ctx, corrID)
			c.Request = c.Request.WithContext(ctx)
			c.Writer.Header().Set(cfg.correlationHeader, corrID.String())
		}

		clientRequestID := sanitizeRequestID(c.GetHeader(cfg.requestIDHeader))

		c.Next()

		// Re-read context after c.Next() so auth/domain middleware enrichments
		// (user_uuid, group_id, character_uuid, world_server_id, active spans)
		// are automatically included in the access log record.
		reqCtx := c.Request.Context()
		status := c.Writer.Status()
		route := c.FullPath()
		rawPath := ""
		if c.Request != nil && c.Request.URL != nil {
			rawPath = c.Request.URL.Path
		}

		if isSkippedProbe(cfg.skipPaths, route, rawPath) && status < http.StatusBadRequest && len(c.Errors) == 0 {
			return
		}

		if route == "" {
			route = unmatchedRouteLabel
		}

		duration := time.Since(start)
		respBytes := max(c.Writer.Size(), 0)

		attrs := make([]slog.Attr, 0, 8)
		attrs = append(attrs,
			slog.String("http_method", c.Request.Method),
			slog.String("http_route", route),
			slog.Int("http_status", status),
			slog.Duration("duration", duration),
			slog.Float64("duration_ms", float64(duration.Microseconds())/1000.0),
			slog.Int("response_bytes", respBytes),
		)
		if clientRequestID != "" {
			attrs = append(attrs, slog.String("client_request_id", clientRequestID))
		}
		if len(c.Errors) > 0 {
			attrs = append(attrs, slog.Int("error_count", len(c.Errors)))
		}

		level := slog.LevelInfo
		switch {
		case status >= http.StatusInternalServerError:
			level = slog.LevelError
		case status >= http.StatusBadRequest || len(c.Errors) > 0:
			level = slog.LevelWarn
		}

		logger.LogAttrs(reqCtx, level, "http request completed", attrs...)
	}
}

func isSkippedProbe(skipPaths map[string]struct{}, route, rawPath string) bool {
	if len(skipPaths) == 0 {
		return false
	}
	if _, ok := skipPaths[route]; ok {
		return true
	}
	if _, ok := skipPaths[rawPath]; ok {
		return true
	}
	return false
}

// sanitizeRequestID strips control characters and caps length to prevent log
// injection or oversized header values from untrusted edge clients.
func sanitizeRequestID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(min(len(trimmed), maxRequestIDLen))
	count := 0
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			continue
		}
		if count >= maxRequestIDLen {
			break
		}
		b.WriteRune(r)
		count++
	}
	return strings.TrimSpace(b.String())
}
