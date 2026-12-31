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
	"github.com/ladrost/princesspink/services/attr-weight/internal/domain"
)

const meterName = "github.com/ladrost/princesspink/services/attr-weight"

// CalculateParams carries validated request metadata and domain inputs into
// [Calculator.Calculate].
type CalculateParams struct {
	Input         domain.WeightInput
	CharacterID   uuid.CharacterID
	ViewerUserID  uuid.UserID
	GroupID       uuid.GroupID
	CorrelationID uuid.CorrelationID
}

// Calculator orchestrates stateless body-mass, gestational delta, and audited
// WEIGHT_ADJUSTMENT provenance calculations alongside bounded Prometheus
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
			"weight_calculations",
			"total",
			"Total body-mass attribute calculations classified by weight phase, weight source, and outcome.",
		)
		if err != nil {
			return nil, fmt.Errorf("create weight counter: %w", err)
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

// Calculate evaluates current body mass, Cole LMS clinical percentile,
// REALISTIC_FOG-filtered gestational/recovery mass delta context, and audited
// LIVE_PRIMARY WEIGHT_ADJUSTMENT provenance via [domain.CalculateWeight] while
// recording low-cardinality telemetry without logging PII.
func (c *Calculator) Calculate(ctx context.Context, params CalculateParams) (domain.WeightResult, error) {
	logCtx := logging.WithDomainContext(ctx, logging.DomainContext{
		CorrelationID: params.CorrelationID,
		UserID:        params.ViewerUserID,
		GroupID:       params.GroupID,
		CharacterID:   params.CharacterID,
	})

	res, err := domain.CalculateWeight(params.Input)
	if err != nil {
		c.recordMetric(logCtx, domain.WeightPhaseNotApplicable, domain.WeightSourceNone, "invalid_argument")
		c.logger.WarnContext(logCtx, "weight calculation rejected",
			slog.String("reason", err.Error()),
		)
		return domain.WeightResult{}, err
	}

	outcome := "ok"
	if !res.Applicable {
		outcome = "not_applicable"
	}
	c.recordMetric(logCtx, res.WeightPhase, res.WeightSource, outcome)

	c.logger.DebugContext(logCtx, "weight calculated",
		slog.String("developmental_stage", string(res.DevelopmentalStage)),
		slog.String("weight_phase", string(res.WeightPhase)),
		slog.String("weight_source", string(res.WeightSource)),
		slog.String("lock_state", string(res.LockState)),
		slog.String("age_source", string(res.AgeSource)),
		slog.Bool("applicable", res.Applicable),
		slog.Bool("fog_filtered", res.FogFiltered),
		slog.Bool("has_gm_adjustment", res.HasGMAdjustment),
	)
	return res, nil
}

func (c *Calculator) recordMetric(
	ctx context.Context,
	phase domain.WeightPhase,
	source domain.WeightSource,
	result string,
) {
	if c.calcCounter == nil {
		return
	}
	if err := c.calcCounter.Add(
		ctx,
		1,
		attribute.String("weight_phase", string(phase)),
		attribute.String("weight_source", string(source)),
		attribute.String("result", result),
	); err != nil {
		c.logger.WarnContext(ctx, "failed to record weight metric",
			slog.String("error", err.Error()),
		)
	}
}
