// SPDX-License-Identifier: BSD-3-Clause

package natstel_test

import (
	"context"
	"fmt"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/telemetry/natstel"
)

func ExampleWrapHandler() {
	ctx := context.Background()
	exporter := tracetest.NewInMemoryExporter()

	rt, err := telemetry.Init(
		ctx,
		telemetry.Config{
			Service: config.ServiceInfo{
				Name:        "sim-dna",
				Namespace:   "simulation",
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

	var msg *nats.Msg
	var publishedTraceID trace.TraceID
	if err := natstel.Publish(ctx, "sim.conception.occurred", nil, func(pubCtx context.Context, hdr nats.Header) error {
		publishedTraceID = trace.SpanFromContext(pubCtx).SpanContext().TraceID()
		msg = &nats.Msg{Subject: "sim.conception.occurred", Header: hdr}
		return nil
	}, natstel.WithRuntime(rt)); err != nil {
		panic(err)
	}

	handler := natstel.WrapHandler(func(consumeCtx context.Context, m *nats.Msg) error {
		consumedTraceID := trace.SpanFromContext(consumeCtx).SpanContext().TraceID()
		fmt.Println("subject:", m.Subject)
		fmt.Println("trace matched:", consumedTraceID == publishedTraceID)
		return nil
	}, natstel.WithRuntime(rt))

	if err := handler(context.Background(), msg); err != nil {
		panic(err)
	}
	// Output:
	// subject: sim.conception.occurred
	// trace matched: true
}
