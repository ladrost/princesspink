// SPDX-License-Identifier: BSD-3-Clause

package natstel_test

import (
	"context"
	"errors"
	"testing"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/telemetry/natstel"
)

func TestPublishAndWrapHandlerPropagateW3CTraceAndLinkSpans(t *testing.T) {
	ctx := context.Background()
	exporter := tracetest.NewInMemoryExporter()

	rt, err := telemetry.Init(
		ctx,
		telemetry.Config{
			Service: config.ServiceInfo{
				Name:        "sim-conception",
				Namespace:   "simulation",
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

	member, err := baggage.NewMember("eco.tier", "simulation-workers")
	if err != nil {
		t.Fatalf("baggage.NewMember: %v", err)
	}
	bag, err := baggage.New(member)
	if err != nil {
		t.Fatalf("baggage.New: %v", err)
	}

	var publishedMsg *nats.Msg
	var producerSpanContext trace.SpanContext

	err = natstel.Publish(
		baggage.ContextWithBaggage(ctx, bag),
		"sim.conception.occurred",
		nil,
		func(pubCtx context.Context, hdr nats.Header) error {
			producerSpanContext = trace.SpanFromContext(pubCtx).SpanContext()
			publishedMsg = &nats.Msg{
				Subject: "sim.conception.occurred",
				Header:  hdr,
				Data:    []byte("event"),
			}
			return nil
		},
		natstel.WithRuntime(rt),
	)
	if err != nil {
		t.Fatalf("Publish() error: %v", err)
	}
	if publishedMsg == nil || publishedMsg.Header.Get("traceparent") == "" {
		t.Fatalf("expected traceparent header in published message, got %+v", publishedMsg)
	}

	var (
		consumerTraceID trace.TraceID
		consumerBaggage string
	)
	wrapped := natstel.WrapHandler(func(consumeCtx context.Context, _ *nats.Msg) error {
		consumerTraceID = trace.SpanFromContext(consumeCtx).SpanContext().TraceID()
		consumerBaggage = baggage.FromContext(consumeCtx).Member("eco.tier").Value()
		return nil
	}, natstel.WithRuntime(rt))

	if err := wrapped(context.Background(), publishedMsg); err != nil {
		t.Fatalf("wrapped handler error: %v", err)
	}

	if consumerTraceID != producerSpanContext.TraceID() {
		t.Errorf("consumer TraceID = %s, want producer TraceID %s", consumerTraceID, producerSpanContext.TraceID())
	}
	if consumerBaggage != "simulation-workers" {
		t.Errorf("consumer baggage eco.tier = %q, want simulation-workers", consumerBaggage)
	}

	spans := exporter.GetSpans()
	if len(spans) != 2 {
		t.Fatalf("expected 2 spans (producer + consumer), got %d", len(spans))
	}
	consumerSpan := spans[1]
	if consumerSpan.SpanKind != trace.SpanKindConsumer {
		t.Errorf("consumer SpanKind = %v, want SpanKindConsumer", consumerSpan.SpanKind)
	}
	if len(consumerSpan.Links) != 1 || consumerSpan.Links[0].SpanContext.SpanID() != producerSpanContext.SpanID() {
		t.Errorf("consumer span links = %+v, want link to producer span %s", consumerSpan.Links, producerSpanContext.SpanID())
	}
}

func TestWrapHandlerRecordsErrorAndHelperEdgeCases(t *testing.T) {
	ctx := context.Background()
	exporter := tracetest.NewInMemoryExporter()

	rt, err := telemetry.Init(
		ctx,
		telemetry.Config{
			Service: config.ServiceInfo{
				Name:        "stats-ingestor",
				Namespace:   "statistics",
				Environment: config.EnvironmentLocal,
			},
			Telemetry: config.TelemetryConfig{
				TraceSampleRatio: 1.0,
				MetricsEnabled:   false,
			},
		},
		config.CurrentBuildInfo(),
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

	boom := errors.New("transient database failure")
	msg := &nats.Msg{Subject: "sim.character.born"}
	natstel.InjectMsg(ctx, msg, natstel.WithRuntime(rt))

	wrapped := natstel.WrapHandler(func(context.Context, *nats.Msg) error {
		return boom
	}, natstel.WithRuntime(rt))

	if gotErr := wrapped(ctx, msg); !errors.Is(gotErr, boom) {
		t.Fatalf("wrapped error = %v, want %v", gotErr, boom)
	}

	spans := exporter.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("expected 1 consumer span, got %d", len(spans))
	}
	if spans[0].Status.Code != codes.Error {
		t.Errorf("consumer span status = %v, want codes.Error", spans[0].Status.Code)
	}

	// Nil safety on helpers.
	natstel.InjectMsg(ctx, nil)
	if got := natstel.ExtractMsg(ctx, nil); got == nil {
		t.Fatal("ExtractMsg(ctx, nil) returned nil context")
	}
	if carrier := natstel.NewCarrier(nil); carrier == nil {
		t.Fatal("NewCarrier(nil) returned nil carrier")
	}
}

func TestWithTracerProviderAndTracerNameOptions(t *testing.T) {
	ctx := context.Background()
	exporter := tracetest.NewInMemoryExporter()

	rt, err := telemetry.Init(
		ctx,
		telemetry.Config{
			Service: config.ServiceInfo{
				Name:        "sim-clock",
				Namespace:   "simulation",
				Environment: config.EnvironmentLocal,
			},
			Telemetry: config.TelemetryConfig{
				TraceSampleRatio: 1.0,
				MetricsEnabled:   false,
			},
		},
		config.CurrentBuildInfo(),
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

	const customScope = "github.com/ladrost/princesspink/services/sim-clock"
	opts := []natstel.Option{
		natstel.WithTracerProvider(rt.TracerProvider()),
		natstel.WithPropagator(rt.Propagator()),
		natstel.WithTracerName(customScope),
		natstel.WithTracerName("   "), // blank override must be ignored
	}

	var publishedMsg *nats.Msg
	if err := natstel.Publish(
		ctx,
		"sim.tick.emitted",
		nil,
		func(_ context.Context, hdr nats.Header) error {
			publishedMsg = &nats.Msg{
				Subject: "sim.tick.emitted",
				Header:  hdr,
			}
			return nil
		},
		opts...,
	); err != nil {
		t.Fatalf("Publish() error: %v", err)
	}

	wrapped := natstel.WrapHandler(func(context.Context, *nats.Msg) error {
		return nil
	}, opts...)
	if err := wrapped(ctx, publishedMsg); err != nil {
		t.Fatalf("wrapped handler error: %v", err)
	}

	spans := exporter.GetSpans()
	if len(spans) != 2 {
		t.Fatalf("expected 2 spans, got %d", len(spans))
	}
	for i, sp := range spans {
		if sp.InstrumentationScope.Name != customScope {
			t.Errorf("spans[%d].InstrumentationScope.Name = %q, want %q", i, sp.InstrumentationScope.Name, customScope)
		}
	}
}
