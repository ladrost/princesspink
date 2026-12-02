// SPDX-License-Identifier: BSD-3-Clause

package grpclog_test

import (
	"context"
	"log/slog"
	"testing"

	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/ladrost/princesspink/libs/logging"
	"github.com/ladrost/princesspink/libs/logging/grpclog"
	"github.com/ladrost/princesspink/libs/uuid"
)

type fakeServerStream struct {
	grpc.ServerStream
	//nolint:containedctx // Test stub implementing grpc.ServerStream.Context() per google.golang.org/grpc API.
	ctx context.Context
}

func (f *fakeServerStream) Context() context.Context {
	return f.ctx
}

func TestUnaryServerInterceptorEnrichesMetadataAndLogs(t *testing.T) {
	t.Parallel()

	logger, recorder := logging.NewTestLogger(t)
	interceptor := grpclog.UnaryServerInterceptor(logger)

	corrID := uuid.MustParseCorrelationID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")
	userID := uuid.MustParseUserID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c")
	groupID := uuid.MustParseGroupID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5d")
	charID := uuid.MustParseCharacterID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5e")
	worldID := uuid.MustParseWorldServerID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5f")

	md := metadata.Pairs(
		grpclog.MetadataCorrelationID, corrID.String(),
		grpclog.MetadataUserID, userID.String(),
		grpclog.MetadataGroupID, groupID.String(),
		grpclog.MetadataCharacterID, charID.String(),
		grpclog.MetadataWorldServerID, worldID.String(),
		logging.HeaderTraceparent, "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",
	)
	inCtx := metadata.NewIncomingContext(t.Context(), md)

	var seenCorr uuid.CorrelationID
	resp, err := interceptor(
		inCtx,
		"req",
		&grpc.UnaryServerInfo{FullMethod: "/princesspink.useradmin.v1.AuthService/Login"},
		func(ctx context.Context, _ any) (any, error) {
			seenCorr, _ = logging.CorrelationIDFromContext(ctx)
			logger.InfoContext(ctx, "inside unary handler")
			return "resp", nil
		},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp != "resp" {
		t.Fatalf("resp = %v, want resp", resp)
	}
	if seenCorr != corrID {
		t.Fatalf("handler correlation_id = %s, want %s", seenCorr, corrID)
	}

	entries := recorder.MustEntries(t)
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries (handler + interceptor), got %d", len(entries))
	}

	completion := entries[1]
	wantFields := map[string]string{
		"grpc_method":              "/princesspink.useradmin.v1.AuthService/Login",
		"grpc_type":                "unary",
		"grpc_code":                codes.OK.String(),
		logging.FieldTraceID:       "4bf92f3577b34da6a3ce929d0e0e4736",
		logging.FieldSpanID:        "00f067aa0ba902b7",
		logging.FieldCorrelationID: corrID.String(),
		logging.FieldUserUUID:      userID.String(),
		logging.FieldGroupID:       groupID.String(),
		logging.FieldCharacterUUID: charID.String(),
		logging.FieldWorldServerID: worldID.String(),
	}
	for key, want := range wantFields {
		if got := completion.String(key); got != want {
			t.Errorf("field %q = %q, want %q", key, got, want)
		}
	}
	if !completion.Has("duration_ms") {
		t.Error("expected duration_ms attribute")
	}
}

func TestStreamServerInterceptorWrapsStreamContextAndLogs(t *testing.T) {
	t.Parallel()

	logger, recorder := logging.NewTestLogger(t)
	interceptor := grpclog.StreamServerInterceptor(logger)

	corrID := uuid.MustParseCorrelationID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")
	groupID := uuid.MustParseGroupID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5d")
	inCtx := metadata.NewIncomingContext(t.Context(), metadata.Pairs(
		grpclog.MetadataCorrelationID, corrID.String(),
		grpclog.MetadataGroupID, groupID.String(),
	))
	ss := &fakeServerStream{ctx: inCtx}

	err := interceptor(
		nil,
		ss,
		&grpc.StreamServerInfo{FullMethod: "/princesspink.chat.v1.ChatService/StreamMessages"},
		func(_ any, stream grpc.ServerStream) error {
			gotGroup, ok := logging.GroupIDFromContext(stream.Context())
			if !ok || gotGroup != groupID {
				t.Errorf("stream context group_id = (%s, %v), want %s", gotGroup, ok, groupID)
			}
			logger.InfoContext(stream.Context(), "stream message delivered")
			return status.Error(codes.PermissionDenied, "group membership required")
		},
	)
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("status code = %v, want PermissionDenied", status.Code(err))
	}

	entries := recorder.MustEntries(t)
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}
	if entries[0].String(logging.FieldGroupID) != groupID.String() {
		t.Errorf("stream handler log missing group_id: %v", entries[0].Raw)
	}
	if entries[1].Level != "WARN" {
		t.Errorf("PermissionDenied level = %q, want WARN", entries[1].Level)
	}
	if entries[1].String("grpc_type") != "stream" {
		t.Errorf("grpc_type = %q, want stream", entries[1].String("grpc_type"))
	}
	if entries[1].String("grpc_code") != codes.PermissionDenied.String() {
		t.Errorf("grpc_code = %q, want PermissionDenied", entries[1].String("grpc_code"))
	}
	if entries[1].String("grpc_error") != "group membership required" {
		t.Errorf("grpc_error = %q, want %q", entries[1].String("grpc_error"), "group membership required")
	}
}

func TestInterceptorsSkipHealthyHealthCheckAndLogFailingHealthCheck(t *testing.T) {
	t.Parallel()

	logger, recorder := logging.NewTestLogger(t)
	interceptor := grpclog.UnaryServerInterceptor(logger)

	_, err := interceptor(
		t.Context(),
		nil,
		&grpc.UnaryServerInfo{FullMethod: "/grpc.health.v1.Health/Check"},
		func(_ context.Context, _ any) (any, error) {
			return "SERVING", nil
		},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if recorder.Len() != 0 {
		t.Fatalf("expected 0 records for healthy gRPC health check, got %d", recorder.Len())
	}

	_, err = interceptor(
		t.Context(),
		nil,
		&grpc.UnaryServerInfo{FullMethod: "/grpc.health.v1.Health/Check"},
		func(_ context.Context, _ any) (any, error) {
			return nil, status.Error(codes.Unavailable, "draining for eco modus")
		},
	)
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("expected Unavailable, got %v", err)
	}

	entries := recorder.MustEntries(t)
	if len(entries) != 1 || entries[0].Level != "ERROR" {
		t.Fatalf("expected 1 ERROR record for failing health check, got %+v", entries)
	}
}

func TestInjectOutgoingMetadataRoundTripAndPreserveExistingSpan(t *testing.T) {
	t.Parallel()

	traceID, err := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	if err != nil {
		t.Fatalf("parse trace id: %v", err)
	}
	spanID, err := trace.SpanIDFromHex("00f067aa0ba902b7")
	if err != nil {
		t.Fatalf("parse span id: %v", err)
	}
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: trace.FlagsSampled,
	})

	corrID := uuid.MustParseCorrelationID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")
	userID := uuid.MustParseUserID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c")
	groupID := uuid.MustParseGroupID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5d")
	charID := uuid.MustParseCharacterID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5e")
	worldID := uuid.MustParseWorldServerID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5f")

	srcCtx := trace.ContextWithSpanContext(t.Context(), sc)
	srcCtx = logging.WithDomainContext(srcCtx, logging.DomainContext{
		CorrelationID: corrID,
		UserID:        userID,
		GroupID:       groupID,
		CharacterID:   charID,
		WorldServerID: worldID,
	})

	outCtx := grpclog.InjectOutgoingMetadata(srcCtx)
	outMD, ok := metadata.FromOutgoingContext(outCtx)
	if !ok {
		t.Fatal("expected outgoing metadata to be attached")
	}

	// Simulate receiving outgoing metadata on the server side.
	inCtx := metadata.NewIncomingContext(t.Context(), outMD)
	enriched := grpclog.EnrichContextFromMetadata(inCtx, grpclog.WithGenerateCorrelationID(false))

	gotSC := trace.SpanFromContext(enriched).SpanContext()
	if gotSC.TraceID() != traceID || gotSC.SpanID() != spanID {
		t.Errorf("round-tripped span context = (%s, %s), want (%s, %s)", gotSC.TraceID(), gotSC.SpanID(), traceID, spanID)
	}
	if got, _ := logging.CorrelationIDFromContext(enriched); got != corrID {
		t.Errorf("correlation_id = %s, want %s", got, corrID)
	}
	if got, _ := logging.UserIDFromContext(enriched); got != userID {
		t.Errorf("user_uuid = %s, want %s", got, userID)
	}
	if got, _ := logging.GroupIDFromContext(enriched); got != groupID {
		t.Errorf("group_id = %s, want %s", got, groupID)
	}
	if got, _ := logging.CharacterIDFromContext(enriched); got != charID {
		t.Errorf("character_uuid = %s, want %s", got, charID)
	}
	if got, _ := logging.WorldServerIDFromContext(enriched); got != worldID {
		t.Errorf("world_server_id = %s, want %s", got, worldID)
	}

	// Verify an already-active local span is NOT overwritten by incoming metadata.
	otherSpanID, err := trace.SpanIDFromHex("1111111111111111")
	if err != nil {
		t.Fatalf("parse other span id: %v", err)
	}
	activeCtx := trace.ContextWithSpanContext(inCtx, trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     otherSpanID,
		TraceFlags: trace.FlagsSampled,
	}))
	preserved := grpclog.EnrichContextFromMetadata(activeCtx)
	if got := trace.SpanFromContext(preserved).SpanContext().SpanID(); got != otherSpanID {
		t.Errorf("expected existing span %s to be preserved, got %s", otherSpanID, got)
	}

	// Verify nil logger and WithSkipMethods do not panic.
	nilUnary := grpclog.UnaryServerInterceptor(nil, grpclog.WithSkipMethods())
	if _, callErr := nilUnary(t.Context(), nil, &grpc.UnaryServerInfo{FullMethod: "/test.Svc/Ping"}, func(_ context.Context, _ any) (any, error) {
		return nil, nil
	}); callErr != nil {
		t.Fatalf("nilUnary returned error: %v", callErr)
	}

	nilStream := grpclog.StreamServerInterceptor(nil, grpclog.WithSkipMethods())
	if callErr := nilStream(nil, &fakeServerStream{ctx: t.Context()}, &grpc.StreamServerInfo{FullMethod: "/test.Svc/Stream"}, func(_ any, _ grpc.ServerStream) error {
		return nil
	}); callErr != nil {
		t.Fatalf("nilStream returned error: %v", callErr)
	}

	// Ensure unused slog import isn't needed while confirming slog.Level types stay aligned.
	_ = slog.LevelInfo
}
