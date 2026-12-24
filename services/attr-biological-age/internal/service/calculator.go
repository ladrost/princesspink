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
	"github.com/ladrost/princesspink/services/attr-biological-age/internal/domain"
)

const meterName = "github.com/ladrost/princesspink/services/attr-biological-age"

// CalculateParams carries validated request metadata and domain inputs into
// [Calculator.Calculate].
type CalculateParams struct {
	CharacterID   uuid.CharacterID
	ViewerUserID  uuid.UserID
	GroupID       uuid.GroupID
	CorrelationID uuid.CorrelationID
	Input         domain.AgeInput
}

// Calculator orchestrates stateless biological age calculations alongside
// bounded Prometheus telemetry and non-PII structured logging.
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
			"biological_age_calculations",
			"total",
			"Total biological age attribute calculations classified by developmental stage, adult eligibility, and outcome.",
		)
		if err != nil {
			return nil, fmt.Errorf("create biological age counter: %w", err)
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

// Calculate evaluates chronological age, developmental stage, and adult
// simulation eligibility via [domain.CalculateBiologicalAge] and records
// low-cardinality telemetry without logging PII.
func (c *Calculator) Calculate(ctx context.Context, params CalculateParams) (domain.AgeResult, error) {
	logCtx := logging.WithDomainContext(ctx, logging.DomainContext{
		CorrelationID: params.CorrelationID,
		UserID:        params.ViewerUserID,
		GroupID:       params.GroupID,
		CharacterID:   params.CharacterID,
	})

	res, err := domain.CalculateBiologicalAge(params.Input)
	if err != nil {
		c.recordMetric(logCtx, domain.StageUnspecified, false, "invalid_argument")
		c.logger.WarnContext(logCtx, "biological age calculation rejected",
			slog.String("reason", err.Error()),
		)
		return domain.AgeResult{}, err
	}

	outcome := "ok"
	if !res.Applicable {
		outcome = "not_applicable"
	}
	c.recordMetric(logCtx, res.DevelopmentalStage, res.AdultSimulationEligible, outcome)

	c.logger.DebugContext(logCtx, "biological age calculated",
		slog.String("developmental_stage", string(res.DevelopmentalStage)),
		slog.String("effective_lifecycle_state", string(res.EffectiveLifecycleState)),
		slog.Bool("adult_simulation_eligible", res.AdultSimulationEligible),
		slog.Bool("applicable", res.Applicable),
	)
	return res, nil
}

func (c *Calculator) recordMetric(
	ctx context.Context,
	stage domain.DevelopmentalStage,
	adultEligible bool,
	result string,
) {
	if c.calcCounter == nil {
		return
	}
	if err := c.calcCounter.Add(
		ctx,
		1,
		attribute.String("developmental_stage", string(stage)),
		attribute.Bool("adult_eligible", adultEligible),
		attribute.String("result", result),
	); err != nil {
		c.logger.WarnContext(ctx, "failed to record biological age metric",
			slog.String("error", err.Error()),
		)
	}
}
