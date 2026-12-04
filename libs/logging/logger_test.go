// SPDX-License-Identifier: BSD-3-Clause

package logging_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/slogtest"

	"go.opentelemetry.io/otel/trace"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/logging"
	"github.com/ladrost/princesspink/libs/uuid"
)

func TestNewJSONSchemaAndBaseFields(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	logger, levelVar, err := logging.New(
		logging.Config{
			Log: config.LogConfig{
				Level:     "INFO",
				Format:    "json",
				AddSource: true,
			},
			Service: config.ServiceInfo{
				Name:        "sim-conception",
				Environment: config.EnvironmentProd,
			},
			Build: config.NewBuildInfo("1.4.2", "abc1234", "2026-12-02T19:00:00Z"),
		},
		logging.WithOutput(&buf),
	)
	if err != nil {
		t.Fatalf("logging.New returned unexpected error: %v", err)
	}
	if levelVar.Level() != slog.LevelInfo {
		t.Fatalf("expected initial level INFO, got %v", levelVar.Level())
	}

	ctx := t.Context()
	logger.DebugContext(ctx, "should be filtered at INFO")
	logger.InfoContext(ctx, "conception evaluated", slog.Int("sim_tick", 42))

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected 1 log line, got %d: %q", len(lines), buf.String())
	}

	var rec map[string]any
	if unmarshalErr := json.Unmarshal([]byte(lines[0]), &rec); unmarshalErr != nil {
		t.Fatalf("unmarshal log line: %v", unmarshalErr)
	}

	wantStrings := map[string]string{
		slog.LevelKey:               "INFO",
		slog.MessageKey:             "conception evaluated",
		logging.FieldServiceName:    "sim-conception",
		logging.FieldServiceVersion: "1.4.2",
		logging.FieldGitCommit:      "abc1234",
		logging.FieldEnvironment:    "prod",
	}
	for k, want := range wantStrings {
		got, ok := rec[k].(string)
		if !ok || got != want {
			t.Errorf("field %q = %v (%T), want %q", k, rec[k], rec[k], want)
		}
	}
	if _, ok := rec[slog.TimeKey]; !ok {
		t.Error("expected standard time field in JSON output")
	}
	if _, ok := rec[slog.SourceKey]; !ok {
		t.Error("expected source field when AddSource=true")
	}
	if tick, ok := rec["sim_tick"].(float64); !ok || tick != 42 {
		t.Errorf("field sim_tick = %v, want 42", rec["sim_tick"])
	}

	// Dynamic LevelVar adjustment must take effect immediately without recreating logger.
	levelVar.Set(slog.LevelDebug)
	logger.DebugContext(ctx, "now visible at DEBUG")
	allLines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(allLines) != 2 {
		t.Fatalf("expected 2 log lines after raising verbosity to DEBUG, got %d", len(allLines))
	}
}

func TestNewDefaultsAndExternalLevelVar(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	sharedLevel := new(slog.LevelVar)
	sharedLevel.Set(slog.LevelError)

	logger, returnedLevel, err := logging.New(
		logging.Config{
			Service: config.ServiceInfo{
				Name:        "user-admin",
				Environment: config.EnvironmentLocal,
			},
		},
		logging.WithOutput(&buf),
		logging.WithLevelVar(sharedLevel),
	)
	if err != nil {
		t.Fatalf("logging.New failed: %v", err)
	}
	if returnedLevel != sharedLevel {
		t.Fatal("expected New to return the caller-provided LevelVar pointer")
	}
	if sharedLevel.Level() != slog.LevelInfo {
		t.Fatalf("expected default level INFO to initialize LevelVar, got %v", sharedLevel.Level())
	}

	logger.InfoContext(t.Context(), "startup complete")

	var rec map[string]any
	if unmarshalErr := json.Unmarshal(buf.Bytes(), &rec); unmarshalErr != nil {
		t.Fatalf("unmarshal log line: %v", unmarshalErr)
	}
	if rec[logging.FieldServiceVersion] != config.DefaultBuildVersion {
		t.Errorf("service_version = %v, want %q", rec[logging.FieldServiceVersion], config.DefaultBuildVersion)
	}
	if rec[logging.FieldGitCommit] != config.DefaultBuildUnknown {
		t.Errorf("git_commit = %v, want %q", rec[logging.FieldGitCommit], config.DefaultBuildUnknown)
	}
}

func TestNewTextFormatStrictlyLocal(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	logger, _, err := logging.New(
		logging.Config{
			Log: config.LogConfig{
				Level:  "INFO",
				Format: "text",
			},
			Service: config.ServiceInfo{
				Name:        "frontend-gateway",
				Environment: config.EnvironmentLocal,
			},
			Build: config.NewBuildInfo("0.1.0", "deadbee", "2026-12-02T19:00:00Z"),
		},
		logging.WithOutput(&buf),
	)
	if err != nil {
		t.Fatalf("expected text format to succeed in local environment, got: %v", err)
	}

	logger.InfoContext(t.Context(), "local terminal log", slog.String("password", "hunter2"))
	out := buf.String()
	for _, wantSubstr := range []string{
		"level=INFO",
		`msg="local terminal log"`,
		"service_name=frontend-gateway",
		"service_version=0.1.0",
		"git_commit=deadbee",
		"environment=local",
		"password=[REDACTED]",
	} {
		if !strings.Contains(out, wantSubstr) {
			t.Errorf("text output %q missing %q", out, wantSubstr)
		}
	}
	if strings.Contains(out, "hunter2") {
		t.Errorf("text output leaked secret value: %q", out)
	}

	for _, env := range []config.Environment{
		config.EnvironmentDev,
		config.EnvironmentStaging,
		config.EnvironmentProd,
	} {
		_, _, cloudErr := logging.New(
			logging.Config{
				Log: config.LogConfig{
					Level:  "INFO",
					Format: "text",
				},
				Service: config.ServiceInfo{
					Name:        "frontend-gateway",
					Environment: env,
				},
			},
			logging.WithOutput(&buf),
		)
		if !errors.Is(cloudErr, logging.ErrCloudTextFormatForbidden) {
			t.Errorf("env %q: expected ErrCloudTextFormatForbidden, got %v", env, cloudErr)
		}
	}
}

func TestNewValidationErrors(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	cases := []struct {
		name    string
		cfg     logging.Config
		opts    []logging.Option
		wantErr error
	}{
		{
			name: "empty service name",
			cfg: logging.Config{
				Service: config.ServiceInfo{Environment: config.EnvironmentLocal},
			},
			opts:    []logging.Option{logging.WithOutput(&buf)},
			wantErr: logging.ErrInvalidConfig,
		},
		{
			name: "whitespace service name",
			cfg: logging.Config{
				Service: config.ServiceInfo{Name: "bad name", Environment: config.EnvironmentLocal},
			},
			opts:    []logging.Option{logging.WithOutput(&buf)},
			wantErr: logging.ErrInvalidConfig,
		},
		{
			name: "invalid environment",
			cfg: logging.Config{
				Service: config.ServiceInfo{Name: "user-admin", Environment: config.Environment("qa")},
			},
			opts:    []logging.Option{logging.WithOutput(&buf)},
			wantErr: logging.ErrInvalidConfig,
		},
		{
			name: "invalid log level",
			cfg: logging.Config{
				Log:     config.LogConfig{Level: "TRACE", Format: "json"},
				Service: config.ServiceInfo{Name: "user-admin", Environment: config.EnvironmentLocal},
			},
			opts:    []logging.Option{logging.WithOutput(&buf)},
			wantErr: logging.ErrInvalidConfig,
		},
		{
			name: "invalid log format",
			cfg: logging.Config{
				Log:     config.LogConfig{Level: "INFO", Format: "xml"},
				Service: config.ServiceInfo{Name: "user-admin", Environment: config.EnvironmentLocal},
			},
			opts:    []logging.Option{logging.WithOutput(&buf)},
			wantErr: logging.ErrInvalidFormat,
		},
		{
			name: "nil output writer option",
			cfg: logging.Config{
				Service: config.ServiceInfo{Name: "user-admin", Environment: config.EnvironmentLocal},
			},
			opts:    []logging.Option{logging.WithOutput(nil)},
			wantErr: logging.ErrInvalidConfig,
		},
		{
			name: "nil level var option",
			cfg: logging.Config{
				Service: config.ServiceInfo{Name: "user-admin", Environment: config.EnvironmentLocal},
			},
			opts:    []logging.Option{logging.WithOutput(&buf), logging.WithLevelVar(nil)},
			wantErr: logging.ErrInvalidConfig,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, err := logging.New(tc.cfg, tc.opts...)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("New() error = %v, want errors.Is(_, %v)", err, tc.wantErr)
			}
		})
	}
}

func TestContextHandlerAutomaticCorrelationAndTraceAttachment(t *testing.T) {
	t.Parallel()

	logger, recorder := logging.NewTestLogger(t)

	corrID := uuid.MustParseCorrelationID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")
	userID := uuid.MustParseUserID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c")
	groupID := uuid.MustParseGroupID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5d")
	charID := uuid.MustParseCharacterID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5e")
	worldID := uuid.MustParseWorldServerID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5f")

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

	ctx := trace.ContextWithSpanContext(t.Context(), sc)
	ctx = logging.WithCorrelationID(ctx, corrID)
	ctx = logging.WithUserID(ctx, userID)
	ctx = logging.WithGroupID(ctx, groupID)
	ctx = logging.WithCharacterID(ctx, charID)
	ctx = logging.WithWorldServerID(ctx, worldID)

	logger.InfoContext(ctx, "character action processed", slog.String("action", "sheet_view"))

	entries := recorder.MustEntries(t)
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}

	entry := entries[0]
	wantFields := map[string]string{
		logging.FieldTraceID:       "4bf92f3577b34da6a3ce929d0e0e4736",
		logging.FieldSpanID:        "00f067aa0ba902b7",
		logging.FieldCorrelationID: corrID.String(),
		logging.FieldUserUUID:      userID.String(),
		logging.FieldGroupID:       groupID.String(),
		logging.FieldCharacterUUID: charID.String(),
		logging.FieldWorldServerID: worldID.String(),
		"action":                   "sheet_view",
	}
	for key, want := range wantFields {
		if got := entry.String(key); got != want {
			t.Errorf("field %q = %q, want %q", key, got, want)
		}
	}
}

func TestContextHandlerNilIDsAndEmptyContextOmitted(t *testing.T) {
	t.Parallel()

	logger, recorder := logging.NewTestLogger(t)

	// Zero-value IDs must never attach 00000000-... to context or logs.
	ctx := logging.WithDomainContext(t.Context(), logging.DomainContext{})
	logger.InfoContext(ctx, "no correlation fields")

	entries := recorder.MustEntries(t)
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}

	for _, field := range []string{
		logging.FieldTraceID,
		logging.FieldSpanID,
		logging.FieldCorrelationID,
		logging.FieldUserUUID,
		logging.FieldGroupID,
		logging.FieldCharacterUUID,
		logging.FieldWorldServerID,
	} {
		if entries[0].Has(field) {
			t.Errorf("expected field %q to be omitted for empty/nil context, got %v", field, entries[0].Raw[field])
		}
	}
}

func TestContextHandlerPreservesTopLevelFieldsWithGroups(t *testing.T) {
	t.Parallel()

	logger, recorder := logging.NewTestLogger(t)

	userID := uuid.MustParseUserID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c")
	groupID := uuid.MustParseGroupID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5d")
	ctx := logging.WithDomainContext(t.Context(), logging.DomainContext{
		UserID:  userID,
		GroupID: groupID,
	})

	grouped := logger.WithGroup("simulation").With(slog.String("stage", "egg_selection"))
	grouped.InfoContext(ctx, "stage completed", slog.Int("candidates", 3))

	entries := recorder.MustEntries(t)
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}

	entry := entries[0]
	if entry.String(logging.FieldUserUUID) != userID.String() {
		t.Errorf("expected top-level user_uuid %q, got %v", userID.String(), entry.Raw[logging.FieldUserUUID])
	}
	if entry.String(logging.FieldGroupID) != groupID.String() {
		t.Errorf("expected top-level group_id %q, got %v", groupID.String(), entry.Raw[logging.FieldGroupID])
	}

	simGroup, ok := entry.Raw["simulation"].(map[string]any)
	if !ok {
		t.Fatalf("expected simulation group object, got %T (%v)", entry.Raw["simulation"], entry.Raw["simulation"])
	}
	if simGroup["stage"] != "egg_selection" {
		t.Errorf("simulation.stage = %v, want egg_selection", simGroup["stage"])
	}
	if simGroup["candidates"] != float64(3) {
		t.Errorf("simulation.candidates = %v, want 3", simGroup["candidates"])
	}
	if _, leaked := simGroup[logging.FieldUserUUID]; leaked {
		t.Error("expected user_uuid to stay at top level, not nested under simulation group")
	}
}

func TestContextHandlerRecordKeyCollisionAvoidance(t *testing.T) {
	t.Parallel()

	logger, recorder := logging.NewTestLogger(t)

	parentChar := uuid.MustParseCharacterID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a51")
	childChar := uuid.MustParseCharacterID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a52")
	ctx := logging.WithCharacterID(t.Context(), parentChar)

	logger.InfoContext(ctx, "child conceived", slog.Any(logging.FieldCharacterUUID, childChar))

	lines := recorder.Lines()
	if len(lines) != 1 {
		t.Fatalf("expected 1 line, got %d", len(lines))
	}
	if strings.Count(lines[0], `"`+logging.FieldCharacterUUID+`"`) != 1 {
		t.Fatalf("expected single %q key in JSON line, got: %s", logging.FieldCharacterUUID, lines[0])
	}

	entries := recorder.MustEntries(t)
	if entries[0].String(logging.FieldCharacterUUID) != childChar.String() {
		t.Errorf("character_uuid = %q, want explicit %q", entries[0].String(logging.FieldCharacterUUID), childChar.String())
	}
}

func TestContextHandlerErrorsAndNilSafety(t *testing.T) {
	t.Parallel()

	if _, err := logging.NewContextHandler(nil); !errors.Is(err, logging.ErrNilHandler) {
		t.Fatalf("NewContextHandler(nil) error = %v, want ErrNilHandler", err)
	}

	var zero logging.ContextHandler
	if zero.Enabled(t.Context(), slog.LevelInfo) {
		t.Error("zero ContextHandler must report Enabled == false")
	}
	if err := zero.Handle(t.Context(), slog.Record{}); !errors.Is(err, logging.ErrNilHandler) {
		t.Errorf("zero ContextHandler.Handle error = %v, want ErrNilHandler", err)
	}
	if zero.WithAttrs([]slog.Attr{slog.String("k", "v")}) != &zero {
		t.Error("zero ContextHandler.WithAttrs should return receiver unchanged")
	}
	if zero.WithGroup("g") != &zero {
		t.Error("zero ContextHandler.WithGroup should return receiver unchanged")
	}
}

func TestContextHandlerSlogtestCompliance(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	handler, err := logging.NewContextHandler(slog.NewJSONHandler(&buf, nil))
	if err != nil {
		t.Fatalf("NewContextHandler: %v", err)
	}

	results := func() []map[string]any {
		raw := strings.TrimSpace(buf.String())
		if raw == "" {
			return nil
		}
		lines := strings.Split(raw, "\n")
		out := make([]map[string]any, 0, len(lines))
		for _, line := range lines {
			var m map[string]any
			if unmarshalErr := json.Unmarshal([]byte(line), &m); unmarshalErr != nil {
				t.Fatalf("unmarshal slogtest line %q: %v", line, unmarshalErr)
			}
			out = append(out, m)
		}
		return out
	}

	if testErr := slogtest.TestHandler(handler, results); testErr != nil {
		t.Fatalf("slogtest.TestHandler failed: %v", testErr)
	}
}

func TestNewTestLoggerConcurrencyAndReset(t *testing.T) {
	t.Parallel()

	logger, recorder := logging.NewTestLogger(t)
	userID := uuid.MustParseUserID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c")
	ctx := logging.WithUserID(t.Context(), userID)

	const workers = 16
	const perWorker = 10
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := range workers {
		go func(workerID int) {
			defer wg.Done()
			for j := range perWorker {
				logger.InfoContext(ctx, "concurrent event",
					slog.Int("worker", workerID),
					slog.Int("seq", j),
				)
			}
		}(i)
	}
	wg.Wait()

	if got := recorder.Len(); got != workers*perWorker {
		t.Fatalf("recorder.Len() = %d, want %d", got, workers*perWorker)
	}

	entries := recorder.MustEntries(t)
	if len(entries) != workers*perWorker {
		t.Fatalf("MustEntries len = %d, want %d", len(entries), workers*perWorker)
	}
	for _, entry := range entries {
		if entry.String(logging.FieldUserUUID) != userID.String() {
			t.Fatalf("missing user_uuid on concurrent entry: %v", entry.Raw)
		}
	}

	recorder.Reset()
	if recorder.Len() != 0 {
		t.Fatalf("expected 0 records after Reset, got %d", recorder.Len())
	}

	recorder.LevelVar().Set(slog.LevelWarn)
	logger.InfoContext(ctx, "suppressed at WARN")
	logger.WarnContext(ctx, "emitted at WARN")
	if recorder.Len() != 1 {
		t.Fatalf("expected 1 record after raising test level to WARN, got %d", recorder.Len())
	}
}

func TestDomainContextFromContext(t *testing.T) {
	t.Parallel()

	var nilCtx context.Context
	if got := logging.DomainContextFromContext(nilCtx); got != (logging.DomainContext{}) {
		t.Fatalf("DomainContextFromContext(nil) = %+v, want zero value", got)
	}

	want := logging.DomainContext{
		CorrelationID: uuid.MustParseCorrelationID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b"),
		UserID:        uuid.MustParseUserID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c"),
		GroupID:       uuid.MustParseGroupID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5d"),
	}
	ctx := logging.WithDomainContext(t.Context(), want)
	if got := logging.DomainContextFromContext(ctx); got != want {
		t.Fatalf("DomainContextFromContext() = %+v, want %+v", got, want)
	}
}
