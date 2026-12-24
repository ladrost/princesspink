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
	"github.com/ladrost/princesspink/services/attr-blood-type/internal/domain"
	"github.com/ladrost/princesspink/services/attr-blood-type/internal/service"
)

func TestCalculatorEvaluatesAndRecordsLowCardinalityMetrics(t *testing.T) {
	t.Parallel()

	logger, _, err := logging.New(logging.Config{
		Log:     sharedcfg.LogConfig{Level: "debug", Format: "json"},
		Service: sharedcfg.ServiceInfo{Name: "attr-blood-type", Namespace: "character-sheet", Environment: sharedcfg.EnvironmentLocal},
		Build:   sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-24T00:00:00Z"),
	}, logging.WithOutput(io.Discard))
	if err != nil {
		t.Fatalf("logging.New: %v", err)
	}

	rt, err := telemetry.Init(
		t.Context(),
		telemetry.Config{
			Service: sharedcfg.ServiceInfo{Name: "attr-blood-type", Namespace: "character-sheet", Environment: sharedcfg.EnvironmentLocal},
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
		sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-24T00:00:00Z"),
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

	res, err := calc.Calculate(t.Context(), service.CalculateParams{
		CharacterID:   charID,
		CorrelationID: corrID,
		Input: domain.BloodTypeInput{
			SimTime:        time.Date(2025, time.June, 15, 0, 0, 0, 0, time.UTC),
			Gender:         domain.GenderFemale,
			BloodType:      domain.BloodTypeONeg,
			LifecycleState: domain.LifecycleAlive,
			DiscoveryMode:  domain.DiscoveryModeClinicalTransparent,
			FemaleReproduction: &domain.FemaleReproductionInput{
				RhSensitized: true,
			},
		},
	})
	if err != nil {
		t.Fatalf("Calculate(O- female): %v", err)
	}
	if res.FormattedValue != "O-" || res.MaternalSensitization == nil || !*res.MaternalSensitization.RhSensitized {
		t.Fatalf("unexpected O- female result: %+v", res)
	}

	// Verify not_applicable path (pre-conception).
	futureConception := time.Date(2030, time.January, 1, 0, 0, 0, 0, time.UTC)
	naRes, err := calc.Calculate(t.Context(), service.CalculateParams{
		CharacterID: charID,
		Input: domain.BloodTypeInput{
			SimTime:        time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC),
			ConceivedAtSim: &futureConception,
			Gender:         domain.GenderMale,
			BloodType:      domain.BloodTypeAPos,
			LifecycleState: domain.LifecycleConceived,
		},
	})
	if err != nil || naRes.Applicable {
		t.Fatalf("Calculate(pre-conception) = (%+v, %v), want applicable=false, nil", naRes, err)
	}

	// Verify unconfirmed CONCEIVED fog path.
	pastConception := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)
	fogRes, err := calc.Calculate(t.Context(), service.CalculateParams{
		CharacterID: charID,
		Input: domain.BloodTypeInput{
			SimTime:        time.Date(2025, time.January, 5, 0, 0, 0, 0, time.UTC),
			ConceivedAtSim: &pastConception,
			Gender:         domain.GenderMale,
			BloodType:      domain.BloodTypeAPos,
			LifecycleState: domain.LifecycleConceived,
			DiscoveryMode:  domain.DiscoveryModeRealisticFog,
		},
	})
	if err != nil || !fogRes.FogFiltered || fogRes.BloodTypeConfirmed {
		t.Fatalf("Calculate(CONCEIVED fog) = (%+v, %v), want fog_filtered=true", fogRes, err)
	}

	// Verify invalid_argument path.
	_, err = calc.Calculate(t.Context(), service.CalculateParams{
		CharacterID: charID,
		Input: domain.BloodTypeInput{
			SimTime:        time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC),
			Gender:         domain.GenderMale,
			BloodType:      "BAD",
			LifecycleState: domain.LifecycleAlive,
		},
	})
	if !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("Calculate(invalid) err = %v, want ErrInvalidArgument", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody)
	rt.MetricsHandler().ServeHTTP(rec, req)
	body := rec.Body.String()
	if !strings.Contains(body, "princesspink_sheet_blood_type_calculations_total") {
		t.Fatalf("expected blood type Prometheus counter in /metrics output")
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
	res, err := calc.Calculate(t.Context(), service.CalculateParams{
		Input: domain.BloodTypeInput{
			SimTime:        time.Date(2025, time.January, 10, 0, 0, 0, 0, time.UTC),
			Gender:         domain.GenderMale,
			BloodType:      domain.BloodTypeABPos,
			LifecycleState: domain.LifecycleAlive,
		},
	})
	if err != nil || res.BloodType != domain.BloodTypeABPos {
		t.Fatalf("Calculate(nil runtime) = (%+v, %v), want AB+, nil", res, err)
	}
}
