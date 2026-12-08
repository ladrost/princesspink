// SPDX-License-Identifier: BSD-3-Clause

package service_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

type stubTransactor struct{}

func (stubTransactor) WithTx(ctx context.Context, _ pgx.TxIsoLevel, fn func(ctx context.Context, tx pgx.Tx) error) error {
	return fn(ctx, nil)
}

type stubAuditWriter struct{}

func (stubAuditWriter) Record(_ context.Context, _ repository.DBTX, _ domain.AuditEntry) (uuid.UUID, error) {
	return uuid.NewV7()
}

type stubOutboxEnqueuer struct{}

func (stubOutboxEnqueuer) Enqueue(_ context.Context, _ repository.DBTX, _ domain.OutboxEvent) (uuid.UUID, error) {
	return uuid.NewV7()
}

func TestFoundationAndReadinessChecks(t *testing.T) {
	t.Parallel()

	f, err := service.NewFoundation(stubTransactor{}, stubAuditWriter{}, stubOutboxEnqueuer{})
	if err != nil {
		t.Fatalf("NewFoundation() error: %v", err)
	}
	if f.Transactor() == nil || f.Audit() == nil || f.Outbox() == nil {
		t.Fatal("Foundation accessors must not return nil")
	}
	if _, nilErr := service.NewFoundation(nil, stubAuditWriter{}, stubOutboxEnqueuer{}); !errors.Is(nilErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for nil transactor, got %v", nilErr)
	}

	rt, err := telemetry.Init(
		context.Background(),
		telemetry.Config{
			Service: sharedcfg.ServiceInfo{
				Name:        "user-admin",
				Namespace:   "user-admin",
				Environment: sharedcfg.EnvironmentLocal,
			},
			Telemetry: sharedcfg.TelemetryConfig{
				TraceSampleRatio: 1.0,
				MetricsEnabled:   false,
			},
		},
		sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-08T00:00:00Z"),
		telemetry.WithRegisterGlobals(false),
		telemetry.WithRuntimeMetrics(false),
	)
	if err != nil {
		t.Fatalf("telemetry.Init() error: %v", err)
	}
	defer func() {
		if shutErr := rt.Shutdown(context.Background()); shutErr != nil {
			t.Errorf("telemetry.Shutdown() error: %v", shutErr)
		}
	}()

	if err := service.RegisterReadinessChecks(rt, service.ReadinessDependencies{
		PostgresPing: func(_ context.Context) error { return nil },
		NATSPing:     func(_ context.Context) error { return nil },
		KeyRingCheck: func(_ context.Context) error { return nil },
	}); err != nil {
		t.Fatalf("RegisterReadinessChecks() error: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.AdminHandler().ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/readyz", http.NoBody))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /readyz = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
}
