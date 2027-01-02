// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"go.opentelemetry.io/otel/attribute"

	"github.com/ladrost/princesspink/libs/logging"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/attr-waking-heart-rate/internal/domain"
)

const meterName = "github.com/ladrost/princesspink/services/attr-waking-heart-rate"

// CalculateParams carries validated request metadata and domain inputs into
// [Calculator.Calculate].
type CalculateParams struct {
	Input         domain.WakingHeartRateInput
	CharacterID   uuid.CharacterID
	ViewerUserID  uuid.UserID
	GroupID       uuid.GroupID
	CorrelationID uuid.CorrelationID
}

// Calculator orchestrates stateless waking_heart_rate_bpm evaluation, age-stage
// and heart_health reference banding, REALISTIC_FOG-gated gestational elevation,
// and role-play conditioning trend analysis alongside bounded Prometheus
// telemetry and non-PII structured logging.
type Calculator struct {
	logger         *slog.Logger
	calcCounter    *telemetry.SafeInt64Counter
	serviceVersion string
}

// NewCalculator constructs a [Calculator] tagged with serviceVersion. When rt
// is non-nil, low-cardinality metrics are registered on rt's meter provider
// under the princesspink_sheet_* namespace (ADR-0004).
func NewCalculator(serviceVersion string, logger *slog.Logger, rt *telemetry.Runtime) (*Calculator, error) {
	ver := strings.TrimSpace(serviceVersion)
	if ver == "" {
		return nil, fmt.Errorf("%w: service version must not be empty", domain.ErrInvalidArgument)
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	var calcCounter *telemetry.SafeInt64Counter
	if rt != nil {
		builder, err := telemetry.NewMetricBuilder(rt.Meter(meterName), "sheet")
		if err != nil {
			return nil, fmt.Errorf("create sheet metric builder: %w", err)
		}
		calcCounter, err = builder.Int64Counter(
			"waking_heart_rate_calculations",
			"total",
			"Total waking heart rate attribute calculations classified by developmental stage, source, and outcome.",
		)
		if err != nil {
			return nil, fmt.Errorf("create waking heart rate counter: %w", err)
		}
	}

	return &Calculator{
		logger:         logger,
		calcCounter:    calcCounter,
		serviceVersion: ver,
	}, nil
}

// ServiceVersion returns the embedded semantic version reported on every
// CalculateResponse for scientific traceability (Concept §3.5).
func (c *Calculator) ServiceVersion() string {
	return c.serviceVersion
}

// Calculate evaluates waking_heart_rate_bpm, age-stage & heart_health reference
// bands, gestational elevation, and role-play conditioning trends via
// [domain.CalculateWakingHeartRate] while recording low-cardinality telemetry
// without logging PII.
func (c *Calculator) Calculate(ctx context.Context, params CalculateParams) (domain.WakingHeartRateResult, error) {
	logCtx := logging.WithDomainContext(ctx, logging.DomainContext{
		CorrelationID: params.CorrelationID,
		UserID:        params.ViewerUserID,
		GroupID:       params.GroupID,
		CharacterID:   params.CharacterID,
	})

	res, err := domain.CalculateWakingHeartRate(params.Input)
	if err != nil {
		c.recordMetric(logCtx, string(domain.StageUnspecified), domain.WakingHRSourceNone, "invalid_argument")
		c.logger.WarnContext(logCtx, "waking heart rate calculation rejected",
			slog.String("reason", err.Error()),
		)
		return domain.WakingHeartRateResult{}, err
	}

	outcome := "ok"
	if !res.Applicable {
		outcome = "not_applicable"
	}
	c.recordMetric(logCtx, string(res.DevelopmentalStage), res.WakingHRSource, outcome)

	c.logger.DebugContext(logCtx, "waking heart rate calculated",
		slog.String("developmental_stage", string(res.DevelopmentalStage)),
		slog.String("heart_health", string(res.HeartHealth)),
		slog.String("waking_hr_source", string(res.WakingHRSource)),
		slog.String("band_concordance", string(res.BandConcordance)),
		slog.String("lock_state", string(res.LockState)),
		slog.String("age_source", string(res.AgeSource)),
		slog.Bool("applicable", res.Applicable),
		slog.Bool("fog_filtered", res.FogFiltered),
		slog.Bool("gestational_revealed", res.GestationalElevationRevealed),
	)
	return res, nil
}

func (c *Calculator) recordMetric(
	ctx context.Context,
	stage string,
	source domain.WakingHRSource,
	result string,
) {
	if c.calcCounter == nil {
		return
	}
	if err := c.calcCounter.Add(
		ctx,
		1,
		attribute.String("developmental_stage", stage),
		attribute.String("waking_hr_source", string(source)),
		attribute.String("result", result),
	); err != nil {
		c.logger.WarnContext(ctx, "failed to record waking heart rate metric",
			slog.String("error", err.Error()),
		)
	}
}
