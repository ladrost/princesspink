// SPDX-License-Identifier: BSD-3-Clause

package gintel_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/telemetry/gintel"
)

func ExampleMiddleware() {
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
		config.NewBuildInfo("0.1.0", "a1b2c3d", "2026-12-03T10:00:00Z"),
		telemetry.WithSpanExporter(exporter),
		telemetry.WithSyncSpanProcessor(),
		telemetry.WithRegisterGlobals(false),
	)
	if err != nil {
		panic(err)
	}
	defer func() {
		if shutErr := rt.Shutdown(ctx); shutErr != nil {
			panic(shutErr)
		}
	}()

	router := gin.New()
	router.Use(gintel.Middleware("frontend-sheets", gintel.WithRuntime(rt)))
	router.GET("/sheets/:id", func(c *gin.Context) {
		sc := trace.SpanFromContext(c.Request.Context()).SpanContext()
		fmt.Println("trace_id:", sc.TraceID())
		c.Status(http.StatusOK)
	})

	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/sheets/0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b", nil)
	req.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	fmt.Println("status:", rec.Code)
	fmt.Println("span_name:", exporter.GetSpans()[0].Name)
	// Output:
	// trace_id: 4bf92f3577b34da6a3ce929d0e0e4736
	// status: 200
	// span_name: GET /sheets/:id
}
