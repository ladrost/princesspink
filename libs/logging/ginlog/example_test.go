// SPDX-License-Identifier: BSD-3-Clause

package ginlog_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"

	"github.com/gin-gonic/gin"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/logging"
	"github.com/ladrost/princesspink/libs/logging/ginlog"
)

func ExampleMiddleware() {
	var buf bytes.Buffer
	logger, _, err := logging.New(
		logging.Config{
			Log:     config.LogConfig{Level: "INFO", Format: "json"},
			Service: config.ServiceInfo{Name: "frontend-sheets", Environment: config.EnvironmentLocal},
			Build:   config.NewBuildInfo("0.1.0", "a1b2c3d", "2026-12-02T19:00:00Z"),
		},
		logging.WithOutput(&buf),
		logging.WithExtraReplaceAttr(func(_ []string, a slog.Attr) slog.Attr {
			switch a.Key {
			case slog.TimeKey, "duration", "duration_ms":
				return slog.Attr{}
			default:
				return a
			}
		}),
	)
	if err != nil {
		panic(err)
	}

	router := gin.New()
	router.Use(ginlog.Middleware(logger))
	router.GET("/healthz", func(c *gin.Context) { c.Status(http.StatusOK) })
	router.GET("/sheets/:id", func(c *gin.Context) { c.String(http.StatusOK, "sheet") })

	// Healthy /healthz probe is skipped.
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/healthz", nil))

	// Matched route logs template without raw query parameters.
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/sheets/0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5e?token=hidden", nil)
	req.Header.Set(logging.HeaderCorrelationID, "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")
	router.ServeHTTP(httptest.NewRecorder(), req)

	fmt.Print(buf.String())
	// Output:
	// {"level":"INFO","msg":"http request completed","service_name":"frontend-sheets","service_version":"0.1.0","git_commit":"a1b2c3d","environment":"local","http_method":"GET","http_route":"/sheets/:id","http_status":200,"response_bytes":5,"correlation_id":"0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b"}
}
