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
	"github.com/ladrost/princesspink/services/attr-blood-type/internal/domain"
)

const meterName = "github.com/ladrost/princesspink/services/attr-blood-type"

// CalculateParams carries validated request metadata and domain inputs into
// [Calculator.Calculate].
type CalculateParams struct {
	Input         domain.BloodTypeInput
	CharacterID   uuid.CharacterID
	ViewerUserID  uuid.UserID
	GroupID       uuid.GroupID
	CorrelationID uuid.CorrelationID
}

// Calculator orchestrates stateless blood-type projections alongside bounded
// Prometheus telemetry and non-PII structured logging.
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
			"blood_type_calculations",
			"total",
			"Total blood-type attribute calculations classified by blood type, discovery mode, and outcome.",
		)
		if err != nil {
			return nil, fmt.Errorf("create blood type counter: %w", err)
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

// Calculate projects Mendelian ABO + RhD phenotype, discovery-mode-gated
// allele genotype digest, REALISTIC_FOG-safe maternal sensitization status,
// and compatibility indicators via [domain.CalculateBloodType].
func (c *Calculator) Calculate(ctx context.Context, params CalculateParams) (domain.BloodTypeResult, error) {
	logCtx := logging.WithDomainContext(ctx, logging.DomainContext{
		CorrelationID: params.CorrelationID,
		UserID:        params.ViewerUserID,
		GroupID:       params.GroupID,
		CharacterID:   params.CharacterID,
	})

	res, err := domain.CalculateBloodType(params.Input)
	if err != nil {
		c.recordMetric(logCtx, "UNSPECIFIED", "UNSPECIFIED", "invalid_argument")
		c.logger.WarnContext(logCtx, "blood type calculation rejected",
			slog.String("reason", err.Error()),
		)
		return domain.BloodTypeResult{}, err
	}

	outcome := "ok"
	btLabel := string(res.BloodType)
	if !res.Applicable {
		outcome = "not_applicable"
		btLabel = "UNSPECIFIED"
	} else if !res.BloodTypeConfirmed {
		btLabel = "UNCONFIRMED"
	}
	c.recordMetric(logCtx, btLabel, string(res.DiscoveryMode), outcome)

	c.logger.DebugContext(logCtx, "blood type calculated",
		slog.String("blood_type", btLabel),
		slog.String("discovery_mode", string(res.DiscoveryMode)),
		slog.Bool("applicable", res.Applicable),
		slog.Bool("fog_filtered", res.FogFiltered),
		slog.Bool("genotype_revealed", res.GenotypeRevealed),
	)
	return res, nil
}

func (c *Calculator) recordMetric(ctx context.Context, bloodTypeLabel, discoveryMode, result string) {
	if c.calcCounter == nil {
		return
	}
	if err := c.calcCounter.Add(
		ctx,
		1,
		attribute.String("blood_type", bloodTypeLabel),
		attribute.String("discovery_mode", discoveryMode),
		attribute.String("result", result),
	); err != nil {
		c.logger.WarnContext(ctx, "failed to record blood type metric",
			slog.String("error", err.Error()),
		)
	}
}
