// SPDX-License-Identifier: BSD-3-Clause

package ginlog_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/ladrost/princesspink/libs/logging"
	"github.com/ladrost/princesspink/libs/logging/ginlog"
	"github.com/ladrost/princesspink/libs/uuid"
)

func TestMain(m *testing.M) {
	// Configure Gin test mode once before parallel tests to avoid data races
	// on Gin's global mode state.
	gin.SetMode(gin.TestMode)
	os.Exit(m.Run())
}

func TestMiddlewareLogsRouteTemplateWithoutQueryTokens(t *testing.T) {
	t.Parallel()

	logger, recorder := logging.NewTestLogger(t)
	router := gin.New()
	router.Use(ginlog.Middleware(logger))

	corrID := uuid.MustParseCorrelationID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")
	userID := uuid.MustParseUserID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c")
	charID := uuid.MustParseCharacterID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5e")

	var handlerSawCorrID uuid.CorrelationID
	router.GET("/sheets/:id/lineage", func(c *gin.Context) {
		gotCorr, ok := logging.CorrelationIDFromContext(c.Request.Context())
		if ok {
			handlerSawCorrID = gotCorr
		}
		// Simulate downstream auth/domain middleware enriching request context.
		enriched := logging.WithUserID(c.Request.Context(), userID)
		enriched = logging.WithCharacterID(enriched, charID)
		c.Request = c.Request.WithContext(enriched)
		c.String(http.StatusOK, "ok")
	})

	req := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		"/sheets/0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5e/lineage?token=super-secret-query&email=alice@example.org",
		nil,
	)
	req.Header.Set(logging.HeaderCorrelationID, corrID.String())
	req.Header.Set(logging.HeaderRequestID, "req-123\r\ninjected")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if handlerSawCorrID != corrID {
		t.Fatalf("handler correlation_id = %s, want %s", handlerSawCorrID, corrID)
	}
	if gotHeader := rec.Header().Get(logging.HeaderCorrelationID); gotHeader != corrID.String() {
		t.Errorf("response %s = %q, want %q", logging.HeaderCorrelationID, gotHeader, corrID.String())
	}

	raw := recorder.String()
	for _, forbidden := range []string{"super-secret-query", "alice@example.org", "\ninjected"} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("access log leaked %q: %s", forbidden, raw)
		}
	}

	entries := recorder.MustEntries(t)
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}

	e := entries[0]
	if e.Level != "INFO" {
		t.Errorf("level = %q, want INFO", e.Level)
	}
	if e.String("http_method") != http.MethodGet {
		t.Errorf("http_method = %q, want GET", e.String("http_method"))
	}
	if e.String("http_route") != "/sheets/:id/lineage" {
		t.Errorf("http_route = %q, want /sheets/:id/lineage", e.String("http_route"))
	}
	if statusVal, ok := e.Raw["http_status"].(float64); !ok || int(statusVal) != http.StatusOK {
		t.Errorf("http_status = %v, want 200", e.Raw["http_status"])
	}
	if e.String("client_request_id") != "req-123injected" {
		t.Errorf("client_request_id = %q, want sanitized req-123injected", e.String("client_request_id"))
	}
	if e.String(logging.FieldCorrelationID) != corrID.String() {
		t.Errorf("correlation_id = %q, want %q", e.String(logging.FieldCorrelationID), corrID.String())
	}
	if e.String(logging.FieldUserUUID) != userID.String() {
		t.Errorf("user_uuid = %q, want %q", e.String(logging.FieldUserUUID), userID.String())
	}
	if e.String(logging.FieldCharacterUUID) != charID.String() {
		t.Errorf("character_uuid = %q, want %q", e.String(logging.FieldCharacterUUID), charID.String())
	}
	if !e.Has("duration_ms") {
		t.Error("expected duration_ms attribute")
	}
}

func TestMiddlewareSkipsHealthyProbesAndLogsUnhealthyProbes(t *testing.T) {
	t.Parallel()

	logger, recorder := logging.NewTestLogger(t)
	router := gin.New()
	router.Use(ginlog.Middleware(logger))

	readyStatus := http.StatusOK
	router.GET("/healthz", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	router.GET("/readyz", func(c *gin.Context) {
		c.Status(readyStatus)
	})

	// Healthy probes must be skipped silently.
	for _, path := range []string{"/healthz", "/readyz"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", path, rec.Code)
		}
	}
	if recorder.Len() != 0 {
		t.Fatalf("expected 0 log records for healthy /healthz and /readyz probes, got %d: %s", recorder.Len(), recorder.String())
	}

	// Failing /readyz (e.g., Eco Modus SIGTERM drain returning 503) MUST be logged.
	readyStatus = http.StatusServiceUnavailable
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz status = %d, want 503", rec.Code)
	}

	entries := recorder.MustEntries(t)
	if len(entries) != 1 {
		t.Fatalf("expected 1 log entry for unhealthy /readyz probe, got %d", len(entries))
	}
	if entries[0].Level != "ERROR" {
		t.Errorf("unhealthy probe level = %q, want ERROR", entries[0].Level)
	}
	if entries[0].String("http_route") != "/readyz" {
		t.Errorf("http_route = %q, want /readyz", entries[0].String("http_route"))
	}
}

func TestMiddlewareGeneratesCorrelationIDHandlesUnmatchedAndStatusLevels(t *testing.T) {
	t.Parallel()

	logger, recorder := logging.NewTestLogger(t)
	router := gin.New()
	router.Use(ginlog.Middleware(logger))

	router.GET("/fail", func(c *gin.Context) {
		if ginErr := c.Error(errors.New("internal failure")); ginErr == nil {
			t.Error("expected non-nil gin error")
		}
		c.Status(http.StatusInternalServerError)
	})

	// Unmatched 404 with invalid correlation ID header -> regenerates valid UUIDv7,
	// logs route as "unmatched" at WARN without leaking query parameters.
	req404 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/unknown/path?secret=do-not-log", nil)
	req404.Header.Set(logging.HeaderCorrelationID, "not-a-valid-uuid")
	rec404 := httptest.NewRecorder()
	router.ServeHTTP(rec404, req404)

	if rec404.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec404.Code)
	}
	generatedHeader := rec404.Header().Get(logging.HeaderCorrelationID)
	if _, err := uuid.ParseCorrelationID(generatedHeader); err != nil {
		t.Fatalf("expected valid generated correlation header, got %q: %v", generatedHeader, err)
	}

	// 500 with Gin error -> ERROR level with error_count.
	rec500 := httptest.NewRecorder()
	router.ServeHTTP(rec500, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/fail", nil))

	if strings.Contains(recorder.String(), "do-not-log") {
		t.Fatalf("unmatched route leaked query string: %s", recorder.String())
	}

	entries := recorder.MustEntries(t)
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}
	if entries[0].Level != "WARN" || entries[0].String("http_route") != "unmatched" {
		t.Errorf("404 entry = (level=%q, route=%q), want (WARN, unmatched)", entries[0].Level, entries[0].String("http_route"))
	}
	if entries[0].String(logging.FieldCorrelationID) != generatedHeader {
		t.Errorf("404 correlation_id = %q, want %q", entries[0].String(logging.FieldCorrelationID), generatedHeader)
	}
	if entries[1].Level != "ERROR" {
		t.Errorf("500 entry level = %q, want ERROR", entries[1].Level)
	}
	if errCount, ok := entries[1].Raw["error_count"].(float64); !ok || int(errCount) != 1 {
		t.Errorf("500 error_count = %v, want 1", entries[1].Raw["error_count"])
	}
}

func TestMiddlewareOptionsAndNilLogger(t *testing.T) {
	t.Parallel()

	router := gin.New()
	router.Use(ginlog.Middleware(
		nil,
		ginlog.WithSkipPaths("/custom-live"),
		ginlog.WithCorrelationHeader("X-Custom-Corr"),
		ginlog.WithRequestIDHeader("X-Custom-Req"),
		ginlog.WithGenerateCorrelationID(false),
	))
	router.GET("/ping", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/ping", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if got := rec.Header().Get("X-Custom-Corr"); got != "" {
		t.Errorf("expected empty correlation header when generation disabled, got %q", got)
	}
}
