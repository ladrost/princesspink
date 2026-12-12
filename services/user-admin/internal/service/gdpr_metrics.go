// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"fmt"
	"log/slog"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

// telemetryGdprMetrics exports PrincessPink's low-cardinality GDPR Data-Subject
// Request SLA metrics (princesspink_useradmin_gdpr_requests_total and
// princesspink_useradmin_gdpr_overdue_requests) via libs/telemetry
// [telemetry.MetricBuilder], structurally prohibiting high-cardinality or PII
// labels such as user_uuid (ADR-0004, ADR-0025).
type telemetryGdprMetrics struct {
	requestsTotal   *telemetry.SafeInt64Counter
	overdueRequests *telemetry.SafeInt64Gauge
	logger          *slog.Logger
}

var _ GdprSLAMetricsRecorder = (*telemetryGdprMetrics)(nil)

// NewTelemetryGdprMetrics registers princesspink_useradmin_gdpr_requests_total
// and princesspink_useradmin_gdpr_overdue_requests on meter.
func NewTelemetryGdprMetrics(meter metric.Meter, logger *slog.Logger) (GdprSLAMetricsRecorder, error) {
	if meter == nil {
		return nil, fmt.Errorf("%w: meter must not be nil", domain.ErrInvalidArgument)
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	builder, err := telemetry.NewMetricBuilder(meter, "useradmin")
	if err != nil {
		return nil, fmt.Errorf("create useradmin metric builder: %w", err)
	}
	requestsTotal, err := builder.Int64Counter(
		"gdpr_requests",
		"total",
		"Total GDPR Data-Subject Request lifecycle transitions classified by bounded request_type and status.",
	)
	if err != nil {
		return nil, fmt.Errorf("create gdpr_requests counter: %w", err)
	}
	overdueRequests, err := builder.Int64Gauge(
		"gdpr_overdue_requests",
		"",
		"Current number of open GDPR Data-Subject Requests past their statutory Art. 12(3) deadline.",
	)
	if err != nil {
		return nil, fmt.Errorf("create gdpr_overdue_requests gauge: %w", err)
	}
	return &telemetryGdprMetrics{
		requestsTotal:   requestsTotal,
		overdueRequests: overdueRequests,
		logger:          logger,
	}, nil
}

// RecordRequestTransition increments princesspink_useradmin_gdpr_requests_total
// for bounded request_type and status labels.
func (m *telemetryGdprMetrics) RecordRequestTransition(ctx context.Context, reqType domain.GdprRequestType, status domain.GdprRequestStatus) {
	if m == nil || m.requestsTotal == nil || !reqType.IsValid() || !status.IsValid() {
		return
	}
	if err := m.requestsTotal.Add(
		ctx,
		1,
		attribute.String("request_type", reqType.String()),
		attribute.String("status", status.String()),
	); err != nil {
		m.logger.WarnContext(ctx, "failed to record gdpr_requests metric", slog.String("error", err.Error()))
	}
}

// SetOverdueRequests updates princesspink_useradmin_gdpr_overdue_requests.
func (m *telemetryGdprMetrics) SetOverdueRequests(ctx context.Context, overdue int64) {
	if m == nil || m.overdueRequests == nil {
		return
	}
	if overdue < 0 {
		overdue = 0
	}
	if err := m.overdueRequests.Record(ctx, overdue); err != nil {
		m.logger.WarnContext(ctx, "failed to record gdpr_overdue_requests metric", slog.String("error", err.Error()))
	}
}
