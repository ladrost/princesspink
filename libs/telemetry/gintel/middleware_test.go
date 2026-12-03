// SPDX-License-Identifier: BSD-3-Clause

package gintel_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/telemetry/gintel"
)

func TestMiddlewarePropagatesW3CAndUsesRouteTemplates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()

	exporter := tracetest.NewInMemoryExporter()
	rt, err := telemetry.Init(
		ctx,
		telemetry.Config{
			Service: config.ServiceInfo{
				Name:        "frontend-sheets",
				Namespace:   "frontend",
				Environment: config.EnvironmentLocal,
			},
			Telemetry: config.TelemetryConfig{
				TraceSampleRatio: 1.0,
				MetricsEnabled:   false,
			},
		},
		config.NewBuildInfo("0.1.0", "abc1234", "2026-12-03T10:00:00Z"),
		telemetry.WithSpanExporter(exporter),
		telemetry.WithSyncSpanProcessor(),
		telemetry.WithRegisterGlobals(false),
	)
	if err != nil {
		t.Fatalf("telemetry.Init() error: %v", err)
	}
	defer func() {
		if shutErr := rt.Shutdown(ctx); shutErr != nil {
			t.Errorf("Shutdown() error: %v", shutErr)
		}
	}()

	var (
		seenTraceID trace.TraceID
		seenTier    string
	)

	router := gin.New()
	router.Use(gintel.Middleware("frontend-sheets", gintel.WithRuntime(rt)))
	router.GET("/sheets/:id", func(c *gin.Context) {
		seenTraceID = trace.SpanFromContext(c.Request.Context()).SpanContext().TraceID()
		seenTier = baggage.FromContext(c.Request.Context()).Member("eco.tier").Value()
		c.Status(http.StatusOK)
	})
	router.GET("/healthz", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	router.GET("/readyz", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	router.GET("/metrics", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	// 1. Probe paths (/healthz, /readyz, /metrics) are skipped by default.
	for _, probePath := range []string{"/healthz", "/readyz", "/metrics"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, probePath, nil)
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", probePath, rec.Code)
		}
	}
	if got := len(exporter.GetSpans()); got != 0 {
		t.Fatalf("expected 0 spans for skipped probes, got %d", got)
	}

	// 2. Incoming W3C traceparent and baggage propagate and span uses route template.
	wantTraceID, err := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	if err != nil {
		t.Fatalf("TraceIDFromHex: %v", err)
	}
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/sheets/0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b?secret=ignore", nil)
	req.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	req.Header.Set("baggage", "eco.tier=gameplay-sheets")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /sheets/:id status = %d, want 200", rec.Code)
	}
	if seenTraceID != wantTraceID {
		t.Errorf("handler TraceID = %s, want %s", seenTraceID, wantTraceID)
	}
	if seenTier != "gameplay-sheets" {
		t.Errorf("handler baggage eco.tier = %q, want gameplay-sheets", seenTier)
	}

	spans := exporter.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("expected 1 traced span, got %d", len(spans))
	}
	if spans[0].Name != "GET /sheets/:id" {
		t.Errorf("span name = %q, want %q (must use route template, never raw UUID/query)", spans[0].Name, "GET /sheets/:id")
	}

	// 3. Unmatched 404 route uses "GET unmatched" rather than raw URL path.
	exporter.Reset()
	notFoundRec := httptest.NewRecorder()
	notFoundReq := httptest.NewRequestWithContext(ctx, http.MethodGet, "/unknown/0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b", nil)
	router.ServeHTTP(notFoundRec, notFoundReq)
	if notFoundRec.Code != http.StatusNotFound {
		t.Fatalf("GET /unknown status = %d, want 404", notFoundRec.Code)
	}
	unmatchedSpans := exporter.GetSpans()
	if len(unmatchedSpans) != 1 || unmatchedSpans[0].Name != "GET unmatched" {
		t.Fatalf("unmatched span = %+v, want single span named %q", unmatchedSpans, "GET unmatched")
	}

	// 4. Explicit provider/propagator/skip-path/filter options work independently of WithRuntime.
	exporter.Reset()
	customRouter := gin.New()
	customRouter.Use(gintel.Middleware(
		"frontend-custom",
		gintel.WithTracerProvider(rt.TracerProvider()),
		gintel.WithMeterProvider(rt.MeterProvider()),
		gintel.WithPropagator(rt.Propagator()),
		gintel.WithSkipPaths("/custom-skip"),
		gintel.WithFilter(func(r *http.Request) bool {
			return r.Header.Get("X-Skip-Trace") != "1"
		}),
	))
	customRouter.GET("/custom-skip", func(c *gin.Context) { c.Status(http.StatusOK) })
	customRouter.GET("/items/:slug", func(c *gin.Context) { c.Status(http.StatusOK) })

	customRouter.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodGet, "/custom-skip", nil))
	filteredReq := httptest.NewRequestWithContext(ctx, http.MethodGet, "/items/alpha", nil)
	filteredReq.Header.Set("X-Skip-Trace", "1")
	customRouter.ServeHTTP(httptest.NewRecorder(), filteredReq)
	if got := len(exporter.GetSpans()); got != 0 {
		t.Fatalf("expected 0 spans for custom skip/filter, got %d", got)
	}

	customRouter.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodGet, "/items/alpha", nil))
	if got := exporter.GetSpans(); len(got) != 1 || got[0].Name != "GET /items/:slug" {
		t.Fatalf("expected 1 traced span GET /items/:slug, got %+v", got)
	}
}
