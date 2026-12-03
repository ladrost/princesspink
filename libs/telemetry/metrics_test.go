// SPDX-License-Identifier: BSD-3-Clause

package telemetry_test

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/telemetry"
)

func TestBuildAndValidateMetricName(t *testing.T) {
	validCases := []struct {
		domain string
		metric string
		unit   string
		want   string
	}{
		{"useradmin", "registrations", "total", "princesspink_useradmin_registrations_total"},
		{"useradmin", "active_sessions_by_role", "", "princesspink_useradmin_active_sessions_by_role"},
		{"eco", "wake_duration", "seconds", "princesspink_eco_wake_duration_seconds"},
		{"chat", "ws_messages", "total", "princesspink_chat_ws_messages_total"},
		{"chat", "ws_messages_total", "total", "princesspink_chat_ws_messages_total"},
	}

	for _, tc := range validCases {
		got, err := telemetry.BuildMetricName(tc.domain, tc.metric, tc.unit)
		if err != nil {
			t.Errorf("BuildMetricName(%q, %q, %q) unexpected error: %v", tc.domain, tc.metric, tc.unit, err)
			continue
		}
		if got != tc.want {
			t.Errorf("BuildMetricName(%q, %q, %q) = %q, want %q", tc.domain, tc.metric, tc.unit, got, tc.want)
		}
		if err := telemetry.ValidateMetricName(got); err != nil {
			t.Errorf("ValidateMetricName(%q) unexpected error: %v", got, err)
		}
	}

	invalidNames := []struct {
		domain string
		metric string
		unit   string
	}{
		{"", "requests", "total"},
		{"princesspink", "requests", "total"},
		{"princesspink_chat", "requests", "total"},
		{"Chat", "requests", "total"},
		{"chat-svc", "requests", "total"},
		{"chat", "bad__metric", "total"},
		{"chat", "metric_", "total"},
		{"chat", "requests", "Seconds"},
	}
	for _, tc := range invalidNames {
		if _, err := telemetry.BuildMetricName(tc.domain, tc.metric, tc.unit); !errors.Is(err, telemetry.ErrInvalidMetricName) {
			t.Errorf("BuildMetricName(%q, %q, %q) err = %v, want ErrInvalidMetricName", tc.domain, tc.metric, tc.unit, err)
		}
	}

	if err := telemetry.ValidateMetricName("other_prefix_metric"); !errors.Is(err, telemetry.ErrInvalidMetricName) {
		t.Errorf("ValidateMetricName(wrong prefix) = %v, want ErrInvalidMetricName", err)
	}
	if err := telemetry.ValidateMetricName("princesspink_single"); !errors.Is(err, telemetry.ErrInvalidMetricName) {
		t.Errorf("ValidateMetricName(missing metric segment) = %v, want ErrInvalidMetricName", err)
	}
}

func TestHighCardinalityLabelRejection(t *testing.T) {
	forbiddenInputs := []string{
		"user_uuid",
		"UserUUID",
		"user-uuid",
		"user.id",
		"character_uuid",
		"characterUUID",
		"character_id",
		"group_id",
		"GroupID",
		"group.id",
		"ejaculation_id",
		"connection_id",
		"session_id",
		"correlation_id",
		"email",
	}

	for _, key := range forbiddenInputs {
		if !telemetry.IsForbiddenLabelKey(key) {
			t.Errorf("IsForbiddenLabelKey(%q) = false, want true", key)
		}
		err := telemetry.ValidateAttributes(attribute.String(key, "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b"))
		if !errors.Is(err, telemetry.ErrHighCardinalityLabel) {
			t.Errorf("ValidateAttributes(%q) = %v, want ErrHighCardinalityLabel", key, err)
		}
	}

	if len(telemetry.ForbiddenLabelKeys()) == 0 {
		t.Fatal("ForbiddenLabelKeys() returned empty slice")
	}

	allowed := []attribute.KeyValue{
		attribute.String("role", "SCIENTIST"),
		attribute.String("tier", "statistics"),
		attribute.String("ws_class", "user_facing"),
		attribute.String("direction", "inbound"),
		attribute.String("outcome", "ok"),
	}
	if err := telemetry.ValidateAttributes(allowed...); err != nil {
		t.Fatalf("ValidateAttributes(allowed) unexpected error: %v", err)
	}
}

func TestMetricBuilderRolePresenceEcoWebSocketAndPrometheusOutput(t *testing.T) {
	ctx := context.Background()
	rt, err := telemetry.Init(
		ctx,
		telemetry.Config{
			Service: config.ServiceInfo{
				Name:        "user-admin",
				Namespace:   "user-admin",
				Environment: config.EnvironmentLocal,
			},
			Telemetry: config.TelemetryConfig{
				TraceSampleRatio: 1.0,
				MetricsEnabled:   true,
				AdminPort:        9090,
				ShutdownTimeout:  5 * time.Second,
			},
		},
		config.NewBuildInfo("0.1.0", "1234567", "2026-12-03T10:00:00Z"),
		telemetry.WithRegisterGlobals(false),
		telemetry.WithRuntimeMetrics(false),
	)
	if err != nil {
		t.Fatalf("Init() error: %v", err)
	}
	defer func() {
		if shutErr := rt.Shutdown(ctx); shutErr != nil {
			t.Errorf("Shutdown() error: %v", shutErr)
		}
	}()

	// 1. Custom MetricBuilder instrument rejects high-cardinality labels and invalid values.
	builder, err := rt.MetricBuilder("useradmin")
	if err != nil {
		t.Fatalf("MetricBuilder(useradmin): %v", err)
	}
	regCounter, err := builder.Int64Counter("registrations", "total", "Total public user registrations by role.")
	if err != nil {
		t.Fatalf("Int64Counter: %v", err)
	}
	if addErr := regCounter.Add(ctx, 1, attribute.String("user_uuid", "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")); !errors.Is(addErr, telemetry.ErrHighCardinalityLabel) {
		t.Fatalf("Add with user_uuid err = %v, want ErrHighCardinalityLabel", addErr)
	}
	if addErr := regCounter.Add(ctx, 1, attribute.String("character_uuid", "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c")); !errors.Is(addErr, telemetry.ErrHighCardinalityLabel) {
		t.Fatalf("Add with character_uuid err = %v, want ErrHighCardinalityLabel", addErr)
	}
	if addErr := regCounter.Add(ctx, 1, attribute.String("group_id", "0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5d")); !errors.Is(addErr, telemetry.ErrHighCardinalityLabel) {
		t.Fatalf("Add with group_id err = %v, want ErrHighCardinalityLabel", addErr)
	}
	if addErr := regCounter.Add(ctx, -1, attribute.String("registration_role", "PLAYER")); !errors.Is(addErr, telemetry.ErrInvalidLabelValue) {
		t.Fatalf("Add negative delta err = %v, want ErrInvalidLabelValue", addErr)
	}
	if addErr := regCounter.Add(ctx, 2, attribute.String("registration_role", "SCIENTIST")); addErr != nil {
		t.Fatalf("Add valid registration: %v", addErr)
	}

	hist, err := builder.Float64Histogram("auth_latency", "seconds", "s", "Auth RPC latency.")
	if err != nil {
		t.Fatalf("Float64Histogram: %v", err)
	}
	if recErr := hist.Record(ctx, math.NaN()); !errors.Is(recErr, telemetry.ErrInvalidLabelValue) {
		t.Fatalf("Histogram NaN err = %v, want ErrInvalidLabelValue", recErr)
	}
	if recErr := hist.Record(ctx, 0.042, attribute.String("outcome", "ok")); recErr != nil {
		t.Fatalf("Histogram valid record: %v", recErr)
	}

	// 2. Active-role presence gauge (ADR-0004, ADR-0018).
	roleMetrics, err := rt.NewRolePresenceMetrics()
	if err != nil {
		t.Fatalf("NewRolePresenceMetrics: %v", err)
	}
	if setErr := roleMetrics.SetActiveSessions(ctx, telemetry.Role("UNKNOWN"), 1); !errors.Is(setErr, telemetry.ErrInvalidLabelValue) {
		t.Fatalf("SetActiveSessions(UNKNOWN) err = %v, want ErrInvalidLabelValue", setErr)
	}
	if setErr := roleMetrics.SetActiveSessions(ctx, telemetry.RoleScientist, -1); !errors.Is(setErr, telemetry.ErrInvalidLabelValue) {
		t.Fatalf("SetActiveSessions(-1) err = %v, want ErrInvalidLabelValue", setErr)
	}
	if setErr := roleMetrics.SetActiveSessions(ctx, telemetry.RoleScientist, 3); setErr != nil {
		t.Fatalf("SetActiveSessions(SCIENTIST): %v", setErr)
	}

	// 3. Eco Modus metrics (ADR-0004, ADR-0018).
	ecoMetrics, err := rt.NewEcoMetrics()
	if err != nil {
		t.Fatalf("NewEcoMetrics: %v", err)
	}
	for _, state := range []telemetry.EcoTierState{
		telemetry.EcoTierStateSleeping,
		telemetry.EcoTierStateWakingInfra,
		telemetry.EcoTierStateWakingPods,
		telemetry.EcoTierStateCatchingUp,
		telemetry.EcoTierStateDraining,
		telemetry.EcoTierStateReady,
	} {
		if !state.IsValid() {
			t.Fatalf("EcoTierState(%d).IsValid() = false, want true", state)
		}
		if setErr := ecoMetrics.SetTierState(ctx, telemetry.EcoTierStatistics, state); setErr != nil {
			t.Fatalf("SetTierState(%d): %v", state, setErr)
		}
	}
	if invalidState := telemetry.EcoTierState(99); invalidState.IsValid() {
		t.Fatalf("EcoTierState(99).IsValid() = true, want false")
	}
	if setErr := ecoMetrics.SetTierState(ctx, telemetry.EcoTierStatistics, telemetry.EcoTierState(-1)); !errors.Is(setErr, telemetry.ErrInvalidLabelValue) {
		t.Fatalf("SetTierState(-1) err = %v, want ErrInvalidLabelValue", setErr)
	}
	if obsErr := ecoMetrics.ObserveWakeDuration(ctx, telemetry.EcoTierStatistics, telemetry.EcoWakePathWarmNode, 3500*time.Millisecond); obsErr != nil {
		t.Fatalf("ObserveWakeDuration: %v", obsErr)
	}
	if recErr := ecoMetrics.RecordScaleTransition(ctx, telemetry.EcoTierStatistics, telemetry.EcoScaleDirectionUp, "scientist_login"); recErr != nil {
		t.Fatalf("RecordScaleTransition: %v", recErr)
	}
	if addErr := ecoMetrics.AddSleepDuration(ctx, telemetry.EcoTierStatistics, 120*time.Second); addErr != nil {
		t.Fatalf("AddSleepDuration: %v", addErr)
	}
	if setErr := ecoMetrics.SetActiveRunningGroups(ctx, 2); setErr != nil {
		t.Fatalf("SetActiveRunningGroups: %v", setErr)
	}
	if setErr := ecoMetrics.SetTierState(ctx, telemetry.EcoTier("bogus"), telemetry.EcoTierStateReady); !errors.Is(setErr, telemetry.ErrInvalidLabelValue) {
		t.Fatalf("SetTierState(bogus) err = %v, want ErrInvalidLabelValue", setErr)
	}

	// 4. ADR-0022 WebSocket metrics with strict ws_class enforcement.
	wsMetrics, err := rt.NewWebSocketMetrics("chat")
	if err != nil {
		t.Fatalf("NewWebSocketMetrics(chat): %v", err)
	}
	if wsErr := wsMetrics.ConnectionOpened(ctx, config.WebSocketClass("invalid")); !errors.Is(wsErr, telemetry.ErrInvalidLabelValue) {
		t.Fatalf("ConnectionOpened(invalid) err = %v, want ErrInvalidLabelValue", wsErr)
	}
	if wsErr := wsMetrics.ConnectionOpened(ctx, config.WebSocketClassUserFacing); wsErr != nil {
		t.Fatalf("ConnectionOpened(user_facing): %v", wsErr)
	}
	if wsErr := wsMetrics.ConnectionOpened(ctx, config.WebSocketClassInternalDataTransfer); wsErr != nil {
		t.Fatalf("ConnectionOpened(internal_data_transfer): %v", wsErr)
	}
	if wsErr := wsMetrics.ConnectionClosed(ctx, config.WebSocketClassInternalDataTransfer); wsErr != nil {
		t.Fatalf("ConnectionClosed(internal_data_transfer): %v", wsErr)
	}
	if wsErr := wsMetrics.MessageRecorded(ctx, config.WebSocketClassUserFacing, telemetry.WebSocketDirectionInbound); wsErr != nil {
		t.Fatalf("MessageRecorded: %v", wsErr)
	}
	if wsErr := wsMetrics.ErrorRecorded(ctx, config.WebSocketClassUserFacing, "origin_rejected"); wsErr != nil {
		t.Fatalf("ErrorRecorded: %v", wsErr)
	}
	if wsErr := wsMetrics.CloseCodeRecorded(ctx, config.WebSocketClassUserFacing, 1001); wsErr != nil {
		t.Fatalf("CloseCodeRecorded(1001): %v", wsErr)
	}
	if wsErr := wsMetrics.CloseCodeRecorded(ctx, config.WebSocketClassUserFacing, 200); !errors.Is(wsErr, telemetry.ErrInvalidLabelValue) {
		t.Fatalf("CloseCodeRecorded(200) err = %v, want ErrInvalidLabelValue", wsErr)
	}

	// 5. gRPC fan-out error counters.
	fanOut, err := rt.NewFanOutMetrics("sheet")
	if err != nil {
		t.Fatalf("NewFanOutMetrics(sheet): %v", err)
	}
	if recErr := fanOut.RecordError(ctx, "attr-fertility", "DeadlineExceeded", true); recErr != nil {
		t.Fatalf("FanOut.RecordError: %v", recErr)
	}

	// Scrape /metrics and assert exact Prometheus metric names (no duplicated _total_total or _seconds_seconds).
	rec := httptest.NewRecorder()
	rt.AdminHandler().ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()

	expectedSubstrings := []string{
		`princesspink_useradmin_registrations_total{`,
		`registration_role="SCIENTIST"`,
		`princesspink_useradmin_active_sessions_by_role{`,
		`role="SCIENTIST"`,
		`princesspink_eco_tier_state{`,
		`tier="statistics"`,
		`princesspink_eco_wake_duration_seconds_bucket{`,
		`wake_path="warm_node"`,
		`princesspink_eco_scale_transitions_total{`,
		`trigger="scientist_login"`,
		`princesspink_eco_tier_sleep_seconds_total{`,
		`princesspink_sim_active_running_groups`,
		`princesspink_chat_ws_active_connections{`,
		`ws_class="user_facing"`,
		`princesspink_chat_ws_messages_total{`,
		`direction="inbound"`,
		`princesspink_chat_ws_errors_total{`,
		`reason="origin_rejected"`,
		`princesspink_chat_ws_close_codes_total{`,
		`code="1001"`,
		`princesspink_sheet_fanout_errors_total{`,
		`target_service="attr-fertility"`,
	}
	for _, want := range expectedSubstrings {
		if !strings.Contains(body, want) {
			t.Errorf("/metrics missing expected %q\nfull output:\n%s", want, body)
		}
	}

	forbiddenSuffixes := []string{"_total_total", "_seconds_seconds"}
	for _, bad := range forbiddenSuffixes {
		if strings.Contains(body, bad) {
			t.Errorf("/metrics contains duplicated suffix %q\nfull output:\n%s", bad, body)
		}
	}
}
