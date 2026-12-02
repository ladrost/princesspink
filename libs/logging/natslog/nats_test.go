// SPDX-License-Identifier: BSD-3-Clause

package natslog_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel/trace"

	"github.com/ladrost/princesspink/libs/logging"
	"github.com/ladrost/princesspink/libs/logging/natslog"
	"github.com/ladrost/princesspink/libs/uuid"
)

func TestExtractContextHandlesCanonicalAndSnakeCaseHeaders(t *testing.T) {
	t.Parallel()

	corrID := uuid.MustParseCorrelationID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")
	userID := uuid.MustParseUserID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c")
	groupID := uuid.MustParseGroupID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5d")
	charID := uuid.MustParseCharacterID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5e")
	worldID := uuid.MustParseWorldServerID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5f")

	// Raw map literal with lowercase snake_case keys (not canonicalized by textproto).
	rawHeader := nats.Header{
		"correlation_id":  []string{corrID.String()},
		"user_uuid":       []string{userID.String()},
		"group_id":        []string{groupID.String()},
		"character_uuid":  []string{charID.String()},
		"world_server_id": []string{worldID.String()},
		"traceparent":     []string{"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"},
	}

	ctx := natslog.ExtractContext(t.Context(), rawHeader)

	logger, recorder := logging.NewTestLogger(t)
	logger.InfoContext(ctx, "simulation event received")

	entries := recorder.MustEntries(t)
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}

	wantFields := map[string]string{
		logging.FieldTraceID:       "4bf92f3577b34da6a3ce929d0e0e4736",
		logging.FieldSpanID:        "00f067aa0ba902b7",
		logging.FieldCorrelationID: corrID.String(),
		logging.FieldUserUUID:      userID.String(),
		logging.FieldGroupID:       groupID.String(),
		logging.FieldCharacterUUID: charID.String(),
		logging.FieldWorldServerID: worldID.String(),
	}
	for key, want := range wantFields {
		if got := entries[0].String(key); got != want {
			t.Errorf("field %q = %q, want %q", key, got, want)
		}
	}
}

func TestInjectHeadersAndExtractMsgContextRoundTrip(t *testing.T) {
	t.Parallel()

	traceID, err := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	if err != nil {
		t.Fatalf("parse trace id: %v", err)
	}
	spanID, err := trace.SpanIDFromHex("00f067aa0ba902b7")
	if err != nil {
		t.Fatalf("parse span id: %v", err)
	}

	corrID := uuid.MustParseCorrelationID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")
	userID := uuid.MustParseUserID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c")
	groupID := uuid.MustParseGroupID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5d")
	charID := uuid.MustParseCharacterID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5e")
	worldID := uuid.MustParseWorldServerID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5f")

	srcCtx := trace.ContextWithSpanContext(t.Context(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: trace.FlagsSampled,
	}))
	srcCtx = logging.WithDomainContext(srcCtx, logging.DomainContext{
		CorrelationID: corrID,
		UserID:        userID,
		GroupID:       groupID,
		CharacterID:   charID,
		WorldServerID: worldID,
	})

	header := natslog.InjectHeaders(srcCtx, nil)
	msg := &nats.Msg{
		Subject: "sim.conception.evaluated",
		Header:  header,
		Data:    []byte("raw-sensitive-payload-must-never-be-logged"),
	}

	extracted := natslog.ExtractMsgContext(t.Context(), msg)
	gotSC := trace.SpanFromContext(extracted).SpanContext()
	if gotSC.TraceID() != traceID || gotSC.SpanID() != spanID {
		t.Errorf("span context = (%s, %s), want (%s, %s)", gotSC.TraceID(), gotSC.SpanID(), traceID, spanID)
	}
	if got, _ := logging.CorrelationIDFromContext(extracted); got != corrID {
		t.Errorf("correlation_id = %s, want %s", got, corrID)
	}
	if got, _ := logging.UserIDFromContext(extracted); got != userID {
		t.Errorf("user_uuid = %s, want %s", got, userID)
	}
	if got, _ := logging.GroupIDFromContext(extracted); got != groupID {
		t.Errorf("group_id = %s, want %s", got, groupID)
	}
	if got, _ := logging.CharacterIDFromContext(extracted); got != charID {
		t.Errorf("character_uuid = %s, want %s", got, charID)
	}
	if got, _ := logging.WorldServerIDFromContext(extracted); got != worldID {
		t.Errorf("world_server_id = %s, want %s", got, worldID)
	}
}

func TestWrapHandlerSuccessFailureAndNeverLogsPayload(t *testing.T) {
	t.Parallel()

	logger, recorder := logging.NewTestLogger(t)
	groupID := uuid.MustParseGroupID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5d")
	charID := uuid.MustParseCharacterID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5e")

	msg := &nats.Msg{
		Subject: "sim.character.born",
		Header:  nats.Header{},
		Data:    []byte("private-chat-or-secret-payload"),
	}
	msg.Header.Set(logging.HeaderGroupID, groupID.String())
	msg.Header.Set(logging.HeaderCharacterID, charID.String())

	okHandler := natslog.WrapHandler(
		logger,
		func(ctx context.Context, _ *nats.Msg) error {
			if _, ok := logging.CorrelationIDFromContext(ctx); !ok {
				t.Error("expected generated correlation_id in wrapped handler context")
			}
			return nil
		},
		natslog.WithSuccessLevel(slog.LevelDebug),
	)
	if err := okHandler(t.Context(), msg); err != nil {
		t.Fatalf("okHandler returned unexpected error: %v", err)
	}

	failHandler := natslog.WrapHandler(
		logger,
		func(_ context.Context, _ *nats.Msg) error {
			return errors.New("consumer processing failed")
		},
		natslog.WithGenerateCorrelationID(false),
	)
	if err := failHandler(t.Context(), msg); err == nil {
		t.Fatal("expected error from failHandler")
	}

	if strings.Contains(recorder.String(), "private-chat-or-secret-payload") {
		t.Fatalf("NATS log leaked raw message payload: %s", recorder.String())
	}

	entries := recorder.MustEntries(t)
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}

	if entries[0].Level != "DEBUG" || entries[0].String("nats_subject") != "sim.character.born" {
		t.Errorf("success entry = (level=%q, subject=%q), want (DEBUG, sim.character.born)", entries[0].Level, entries[0].String("nats_subject"))
	}
	if entries[0].String(logging.FieldGroupID) != groupID.String() {
		t.Errorf("group_id = %q, want %q", entries[0].String(logging.FieldGroupID), groupID.String())
	}
	if entries[0].String(logging.FieldCharacterUUID) != charID.String() {
		t.Errorf("character_uuid = %q, want %q", entries[0].String(logging.FieldCharacterUUID), charID.String())
	}
	if entries[1].Level != "ERROR" || entries[1].String("error") != "consumer processing failed" {
		t.Errorf("failure entry = (level=%q, error=%q), want (ERROR, consumer processing failed)", entries[1].Level, entries[1].String("error"))
	}
}

func TestExtractContextIgnoresMalformedAndNilInputs(t *testing.T) {
	t.Parallel()

	badHeader := nats.Header{
		"X-Correlation-ID": []string{"00000000-0000-0000-0000-000000000000"},
		"X-Group-ID":       []string{"not-a-uuid"},
	}

	ctx := natslog.ExtractContext(t.Context(), badHeader)
	if _, ok := logging.CorrelationIDFromContext(ctx); ok {
		t.Error("expected nil correlation UUID to be ignored")
	}
	if _, ok := logging.GroupIDFromContext(ctx); ok {
		t.Error("expected malformed group UUID to be ignored")
	}

	if got := natslog.ExtractMsgContext(t.Context(), nil); got == nil {
		t.Fatal("expected non-nil context when msg is nil")
	}

	nilWrapped := natslog.WrapHandler(nil, nil)
	if err := nilWrapped(t.Context(), nil); err != nil {
		t.Fatalf("expected nil handler with nil msg to succeed, got %v", err)
	}
}
