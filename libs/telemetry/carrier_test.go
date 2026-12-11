// SPDX-License-Identifier: BSD-3-Clause

package telemetry_test

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/ladrost/princesspink/libs/telemetry"
)

func TestNATSHeaderCarrierW3CTraceAndBaggageRoundTrip(t *testing.T) {
	prop := telemetry.NewPropagator()

	traceID, err := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	if err != nil {
		t.Fatalf("TraceIDFromHex: %v", err)
	}
	spanID, err := trace.SpanIDFromHex("00f067aa0ba902b7")
	if err != nil {
		t.Fatalf("SpanIDFromHex: %v", err)
	}
	ts, err := trace.ParseTraceState("pp=sim-conception")
	if err != nil {
		t.Fatalf("ParseTraceState: %v", err)
	}

	srcSC := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: trace.FlagsSampled,
		TraceState: ts,
	})
	member, err := baggage.NewMember("eco.tier", "simulation-workers")
	if err != nil {
		t.Fatalf("baggage.NewMember: %v", err)
	}
	bag, err := baggage.New(member)
	if err != nil {
		t.Fatalf("baggage.New: %v", err)
	}

	ctx := trace.ContextWithSpanContext(context.Background(), srcSC)
	ctx = baggage.ContextWithBaggage(ctx, bag)

	headers := telemetry.InjectNATSHeaders(ctx, nil, prop)
	if got := telemetry.NATSHeaderCarrier(headers).Get("traceparent"); got != "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01" {
		t.Fatalf("traceparent = %q, want canonical W3C header", got)
	}
	if got := telemetry.NATSHeaderCarrier(headers).Get("tracestate"); got != "pp=sim-conception" {
		t.Fatalf("tracestate = %q, want pp=sim-conception", got)
	}
	if got := telemetry.NATSHeaderCarrier(headers).Get("baggage"); got != "eco.tier=simulation-workers" {
		t.Fatalf("baggage = %q, want eco.tier=simulation-workers", got)
	}

	extracted := telemetry.ExtractNATSHeaders(context.Background(), headers, prop)
	gotSC := trace.SpanContextFromContext(extracted)
	if gotSC.TraceID() != traceID || gotSC.SpanID() != spanID || !gotSC.IsSampled() || gotSC.TraceState().Get("pp") != "sim-conception" {
		t.Fatalf("extracted SpanContext mismatch: got=%+v", gotSC)
	}
	if gotBag := baggage.FromContext(extracted).Member("eco.tier").Value(); gotBag != "simulation-workers" {
		t.Fatalf("extracted baggage eco.tier = %q, want simulation-workers", gotBag)
	}
}

func TestNATSHeaderCarrierCaseInsensitiveAndNilSafety(t *testing.T) {
	prop := telemetry.NewPropagator()

	// Canonical MIME-cased headers (e.g., from nats.Header.Set / textproto) must extract cleanly.
	mimeHeaders := map[string][]string{
		"Traceparent": {"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"},
		"Tracestate":  {"pp=chat"},
		"Baggage":     {"ws.class=user_facing"},
	}

	extracted := telemetry.ExtractNATSHeaders(context.Background(), mimeHeaders, prop)
	sc := trace.SpanContextFromContext(extracted)
	if !sc.IsValid() || sc.TraceID().String() != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Fatalf("case-insensitive traceparent extraction failed: %+v", sc)
	}
	if got := baggage.FromContext(extracted).Member("ws.class").Value(); got != "user_facing" {
		t.Fatalf("case-insensitive baggage extraction = %q, want user_facing", got)
	}

	// Re-injecting replaces mixed-case keys without creating duplicates.
	carrier := telemetry.NATSHeaderCarrier(mimeHeaders)
	carrier.Set("traceparent", "00-11111111111111111111111111111111-2222222222222222-01")
	keys := carrier.Keys()
	slices.Sort(keys)
	if slices.Contains(keys, "Traceparent") {
		t.Fatalf("expected old mixed-case Traceparent key to be replaced, keys=%v", keys)
	}
	if got := carrier.Get("TRACEPARENT"); got != "00-11111111111111111111111111111111-2222222222222222-01" {
		t.Fatalf("Get(TRACEPARENT) = %q", got)
	}

	// Nil safety exercised through propagation.TextMapCarrier.
	var nilCarrier propagation.TextMapCarrier = telemetry.NATSHeaderCarrier(nil)
	nilCarrier.Set("traceparent", "ignored")
	if nilCarrier.Get("traceparent") != "" || nilCarrier.Keys() != nil {
		t.Fatal("nil NATSHeaderCarrier must return empty results safely")
	}
}

func TestHTTPHeaderW3CRoundTrip(t *testing.T) {
	prop := telemetry.NewPropagator()

	traceID, err := trace.TraceIDFromHex("11111111111111111111111111111111")
	if err != nil {
		t.Fatalf("TraceIDFromHex: %v", err)
	}
	spanID, err := trace.SpanIDFromHex("2222222222222222")
	if err != nil {
		t.Fatalf("SpanIDFromHex: %v", err)
	}
	member, err := baggage.NewMember("service.tier", "frontend")
	if err != nil {
		t.Fatalf("baggage.NewMember: %v", err)
	}
	bag, err := baggage.New(member)
	if err != nil {
		t.Fatalf("baggage.New: %v", err)
	}

	ctx := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: trace.FlagsSampled,
	}))
	ctx = baggage.ContextWithBaggage(ctx, bag)

	hdr := make(http.Header)
	telemetry.InjectHTTPHeaders(ctx, hdr, prop)
	if hdr.Get("Traceparent") == "" {
		t.Fatal("expected Traceparent HTTP header to be injected")
	}

	outCtx := telemetry.ExtractHTTPHeaders(context.Background(), hdr, prop)
	gotSC := trace.SpanContextFromContext(outCtx)
	if gotSC.TraceID() != traceID || gotSC.SpanID() != spanID {
		t.Fatalf("HTTP extracted SpanContext = %+v, want trace=%s span=%s", gotSC, traceID, spanID)
	}
	if got := baggage.FromContext(outCtx).Member("service.tier").Value(); got != "frontend" {
		t.Fatalf("HTTP extracted baggage = %q, want frontend", got)
	}
}
