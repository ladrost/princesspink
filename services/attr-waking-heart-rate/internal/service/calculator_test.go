// SPDX-License-Identifier: BSD-3-Clause

package service_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/logging"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/attr-waking-heart-rate/internal/domain"
	"github.com/ladrost/princesspink/services/attr-waking-heart-rate/internal/service"
)

func TestCalculatorEvaluatesAndRecordsMetrics(t *testing.T) {
	t.Parallel()

	logger, _, err := logging.New(logging.Config{
		Log:     sharedcfg.LogConfig{Level: "debug", Format: "json"},
		Service: sharedcfg.ServiceInfo{Name: "attr-waking-heart-rate", Namespace: "character-sheet", Environment: sharedcfg.EnvironmentLocal},
		Build:   sharedcfg.NewBuildInfo("0.1.0", "test", "2027-01-02T00:00:00Z"),
	}, logging.WithOutput(io.Discard))
	if err != nil {
		t.Fatalf("logging.New: %v", err)
	}

	rt, err := telemetry.Init(
		t.Context(),
		telemetry.Config{
			Service: sharedcfg.ServiceInfo{Name: "attr-waking-heart-rate", Namespace: "character-sheet", Environment: sharedcfg.EnvironmentLocal},
			Telemetry: sharedcfg.TelemetryConfig{
				AdminPort:         9090,
				ShutdownTimeout:   2 * time.Second,
				TraceSampleRatio:  1.0,
				OTLPTLSMinVersion: "1.3",
				MetricsEnabled:    true,
			},
			Server: sharedcfg.ServerConfig{
				Host: "127.0.0.1", HTTPPort: 8080, GRPCPort: 50051, AdminPort: 9090,
				ReadTimeout: time.Second, WriteTimeout: time.Second, IdleTimeout: time.Second, ShutdownTimeout: time.Second,
			},
		},
		sharedcfg.NewBuildInfo("0.1.0", "test", "2027-01-02T00:00:00Z"),
		telemetry.WithLogger(logger),
	)
	if err != nil {
		t.Fatalf("telemetry.Init: %v", err)
	}
	t.Cleanup(func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if shutErr := rt.Shutdown(shutCtx); shutErr != nil {
			t.Errorf("rt.Shutdown: %v", shutErr)
		}
	})

	calc, err := service.NewCalculator("0.1.0", logger, rt)
	if err != nil {
		t.Fatalf("NewCalculator: %v", err)
	}
	if calc.ServiceVersion() != "0.1.0" {
		t.Fatalf("ServiceVersion() = %q, want 0.1.0", calc.ServiceVersion())
	}

	charID, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID: %v", err)
	}
	corrID, err := uuid.NewCorrelationID()
	if err != nil {
		t.Fatalf("NewCorrelationID: %v", err)
	}

	dob := domain.SimDate{Year: 2000, Month: 6, Day: 15}
	res, err := calc.Calculate(t.Context(), service.CalculateParams{
		CharacterID:   charID,
		CorrelationID: corrID,
		Input: domain.WakingHeartRateInput{
			SimTime:        time.Date(2026, time.June, 15, 0, 0, 0, 0, time.UTC),
			DateOfBirth:    &dob,
			Gender:         domain.GenderFemale,
			LifecycleState: domain.LifecycleAlive,
			HealthProfile: &domain.HealthProfileInput{
				HeartHealth:        domain.HeartHealthHealthySporty,
				WakingHeartRateBPM: new(52.0),
			},
		},
	})
	if err != nil {
		t.Fatalf("Calculate(adult): %v", err)
	}
	if !res.Applicable || res.WakingHeartRateBPM != 52.0 || res.Unit != domain.UnitBPM {
		t.Fatalf("unexpected adult result: %+v", res)
	}

	// Verify not_applicable metric path (prenatal).
	naRes, err := calc.Calculate(t.Context(), service.CalculateParams{
		CharacterID: charID,
		Input: domain.WakingHeartRateInput{
			SimTime:        time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC),
			ConceivedAtSim: new(time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)),
			Gender:         domain.GenderMale,
			LifecycleState: domain.LifecycleGestating,
		},
	})
	if err != nil || naRes.Applicable {
		t.Fatalf("Calculate(prenatal) = (%+v, %v), want applicable=false, nil", naRes, err)
	}

	// Verify invalid_argument metric path.
	_, err = calc.Calculate(t.Context(), service.CalculateParams{
		CharacterID: charID,
		Input: domain.WakingHeartRateInput{
			SimTime:        time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC),
			Gender:         domain.GenderMale,
			LifecycleState: domain.LifecycleAlive,
		},
	})
	if !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("Calculate(invalid) err = %v, want ErrInvalidArgument", err)
	}

	// Verify Prometheus endpoint exports low-cardinality counter with zero character_uuid label.
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody)
	rt.MetricsHandler().ServeHTTP(rec, req)
	body := rec.Body.String()
	if !strings.Contains(body, "princesspink_sheet_waking_heart_rate_calculations_total") {
		t.Fatalf("expected waking heart rate Prometheus counter in /metrics output")
	}
	if strings.Contains(body, charID.String()) {
		t.Fatalf("high-cardinality character_uuid leaked into /metrics output")
	}
}

func TestNewCalculatorValidation(t *testing.T) {
	t.Parallel()

	if _, err := service.NewCalculator("   ", nil, nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewCalculator(blank version) err = %v, want ErrInvalidArgument", err)
	}
	calc, err := service.NewCalculator("0.1.0", nil, nil)
	if err != nil {
		t.Fatalf("NewCalculator(nil logger & runtime) err: %v", err)
	}
	dob := domain.SimDate{Year: 2020, Month: 1, Day: 1}
	res, err := calc.Calculate(t.Context(), service.CalculateParams{
		Input: domain.WakingHeartRateInput{
			SimTime:        time.Date(2020, time.January, 10, 0, 0, 0, 0, time.UTC),
			DateOfBirth:    &dob,
			Gender:         domain.GenderMale,
			LifecycleState: domain.LifecycleAlive,
		},
	})
	if err != nil || res.DevelopmentalStage != domain.StageNewborn || !res.ProfileMissing {
		t.Fatalf("Calculate(nil runtime) = (%+v, %v), want NEWBORN missing-profile trajectory", res, err)
	}
}
