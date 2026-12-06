// SPDX-License-Identifier: BSD-3-Clause

package telemetry_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/trace"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/telemetry"
)

func ExampleInit() {
	ctx := context.Background()

	rt, err := telemetry.Init(
		ctx,
		telemetry.Config{
			Service: config.ServiceInfo{
				Name:        "user-admin",
				Namespace:   "user-admin",
				Environment: config.EnvironmentLocal,
				InstanceID:  "user-admin-0",
			},
			Telemetry: config.TelemetryConfig{
				TraceSampleRatio: 1.0,
				MetricsEnabled:   true,
			},
		},
		config.NewBuildInfo("0.1.0", "a1b2c3d", "2026-12-03T10:00:00Z"),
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

	fmt.Println("service:", rt.ServiceInfo().Name)
	fmt.Println("version:", rt.BuildInfo().Version)
	fmt.Println("otlp_export:", rt.TracingExportEnabled())
	fmt.Println("metrics:", rt.MetricsEnabled())
	// Output:
	// service: user-admin
	// version: 0.1.0
	// otlp_export: false
	// metrics: true
}

func ExampleProbeRegistry_MarkNotReady() {
	ctx := context.Background()
	probes := telemetry.NewProbeRegistry(
		config.ServiceInfo{
			Name:        "character-registry",
			Namespace:   "character-sheet",
			Environment: config.EnvironmentLocal,
		},
		config.NewBuildInfo("0.2.0", "f00ba42", "2026-12-03T10:00:00Z"),
	)
	if err := probes.RegisterReadinessCheck("postgres", func(context.Context) error { return nil }); err != nil {
		panic(err)
	}

	readyRec := httptest.NewRecorder()
	probes.ReadyHandler().ServeHTTP(readyRec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/readyz", nil))

	probes.MarkNotReady()

	drainingRec := httptest.NewRecorder()
	probes.ReadyHandler().ServeHTTP(drainingRec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/readyz", nil))

	fmt.Println("before drain:", readyRec.Code)
	fmt.Println("after MarkNotReady:", drainingRec.Code)
	// Output:
	// before drain: 200
	// after MarkNotReady: 503
}

func ExampleNATSHeaderCarrier() {
	prop := telemetry.NewPropagator()
	traceID, err := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	if err != nil {
		panic(err)
	}
	spanID, err := trace.SpanIDFromHex("00f067aa0ba902b7")
	if err != nil {
		panic(err)
	}
	member, err := baggage.NewMember("tier", "simulation-workers")
	if err != nil {
		panic(err)
	}
	bag, err := baggage.New(member)
	if err != nil {
		panic(err)
	}

	ctx := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: trace.FlagsSampled,
	}))
	ctx = baggage.ContextWithBaggage(ctx, bag)

	headers := telemetry.InjectNATSHeaders(ctx, nil, prop)
	extracted := telemetry.ExtractNATSHeaders(context.Background(), headers, prop)

	fmt.Println("trace_id:", trace.SpanContextFromContext(extracted).TraceID())
	fmt.Println("baggage tier:", baggage.FromContext(extracted).Member("tier").Value())
	// Output:
	// trace_id: 4bf92f3577b34da6a3ce929d0e0e4736
	// baggage tier: simulation-workers
}

func ExampleMetricBuilder() {
	ctx := context.Background()
	rt, err := telemetry.Init(
		ctx,
		telemetry.Config{
			Service: config.ServiceInfo{
				Name:        "frontend-chat",
				Namespace:   "frontend",
				Environment: config.EnvironmentLocal,
			},
			Telemetry: config.TelemetryConfig{
				MetricsEnabled: true,
			},
		},
		config.CurrentBuildInfo(),
		telemetry.WithRegisterGlobals(false),
		telemetry.WithRuntimeMetrics(false),
	)
	if err != nil {
		panic(err)
	}
	defer func() {
		if shutErr := rt.Shutdown(ctx); shutErr != nil {
			panic(shutErr)
		}
	}()

	wsMetrics, err := rt.NewWebSocketMetrics("chat")
	if err != nil {
		panic(err)
	}
	if recErr := wsMetrics.MessageRecorded(ctx, config.WebSocketClassUserFacing, telemetry.WebSocketDirectionInbound); recErr != nil {
		panic(recErr)
	}

	builder, err := rt.MetricBuilder("chat")
	if err != nil {
		panic(err)
	}
	counter, err := builder.Int64Counter("room_switches", "total", "Total World Chat server switches.")
	if err != nil {
		panic(err)
	}

	err = counter.Add(ctx, 1, attribute.String("user_uuid", "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b"))
	fmt.Println("metric:", counter.Name())
	fmt.Println("high-cardinality rejected:", errors.Is(err, telemetry.ErrHighCardinalityLabel))
	// Output:
	// metric: princesspink_chat_room_switches_total
	// high-cardinality rejected: true
}

func ExampleNewAdminServer() {
	probes := telemetry.NewProbeRegistry(
		config.ServiceInfo{
			Name:        "user-admin",
			Namespace:   "user-admin",
			Environment: config.EnvironmentProd,
		},
		config.NewBuildInfo("0.1.0", "a1b2c3d", "2026-12-03T10:00:00Z"),
	)

	disablePQ := false
	_, err := telemetry.NewAdminServer(
		telemetry.AdminConfig{
			Host:           "127.0.0.1",
			Port:           9090,
			Environment:    config.EnvironmentProd,
			MetricsEnabled: true,
			TLSEnabled:     true,
			MTLSEnabled:    true,
			TLSMinVersion:  "1.3",
			TLSRequirePQ:   &disablePQ,
		},
		probes,
		nil,
	)

	fmt.Println("cloud pq opt-out rejected:", errors.Is(err, telemetry.ErrInsecureCloudConfig))
	// Output:
	// cloud pq opt-out rejected: true
}
