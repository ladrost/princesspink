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
	"github.com/ladrost/princesspink/services/attr-heart-health/internal/domain"
)

const meterName = "github.com/ladrost/princesspink/services/attr-heart-health"

// CalculateParams carries validated request metadata and domain inputs into
// [Calculator.Calculate].
type CalculateParams struct {
	Input         domain.HeartHealthInput
	CharacterID   uuid.CharacterID
	ViewerUserID  uuid.UserID
	GroupID       uuid.GroupID
	CorrelationID uuid.CorrelationID
}

// Calculator orchestrates stateless heart_health classification, active
// role-play training adaptation, and downstream clinical guidance synthesis
// alongside bounded Prometheus telemetry and non-PII structured logging.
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
			"heart_health_calculations",
			"total",
			"Total cardiovascular health attribute calculations classified by tier, source, and outcome.",
		)
		if err != nil {
			return nil, fmt.Errorf("create heart health counter: %w", err)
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

// Calculate evaluates cardiovascular health classification, active role-play
// training adaptation, and clinical narrative guidance for
// attr-waking-heart-rate, attr-blood-pressure, and attr-health-vitality via
// [domain.CalculateHeartHealth] while recording low-cardinality telemetry
// without logging PII.
func (c *Calculator) Calculate(ctx context.Context, params CalculateParams) (domain.HeartHealthResult, error) {
	logCtx := logging.WithDomainContext(ctx, logging.DomainContext{
		CorrelationID: params.CorrelationID,
		UserID:        params.ViewerUserID,
		GroupID:       params.GroupID,
		CharacterID:   params.CharacterID,
	})

	res, err := domain.CalculateHeartHealth(params.Input)
	if err != nil {
		c.recordMetric(logCtx, "NONE", domain.HeartHealthSourceNone, "invalid_argument")
		c.logger.WarnContext(logCtx, "heart health calculation rejected",
			slog.String("reason", err.Error()),
		)
		return domain.HeartHealthResult{}, err
	}

	outcome := "ok"
	tierLabel := string(res.HeartHealth)
	if !res.Applicable {
		outcome = "not_applicable"
		tierLabel = "NONE"
	}
	c.recordMetric(logCtx, tierLabel, res.HeartHealthSource, outcome)

	c.logger.DebugContext(logCtx, "heart health calculated",
		slog.String("developmental_stage", string(res.DevelopmentalStage)),
		slog.String("heart_health", tierLabel),
		slog.String("heart_health_source", string(res.HeartHealthSource)),
		slog.String("lock_state", string(res.LockState)),
		slog.String("age_source", string(res.AgeSource)),
		slog.Bool("applicable", res.Applicable),
		slog.Bool("fog_filtered", res.FogFiltered),
		slog.Bool("profile_missing", res.ProfileMissing),
	)
	return res, nil
}

func (c *Calculator) recordMetric(
	ctx context.Context,
	tier string,
	source domain.HeartHealthSource,
	result string,
) {
	if c.calcCounter == nil {
		return
	}
	if err := c.calcCounter.Add(
		ctx,
		1,
		attribute.String("heart_health_tier", tier),
		attribute.String("heart_health_source", string(source)),
		attribute.String("result", result),
	); err != nil {
		c.logger.WarnContext(ctx, "failed to record heart health metric",
			slog.String("error", err.Error()),
		)
	}
}
