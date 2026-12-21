// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"fmt"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
)

const (
	subjectCharacterHistoryAppended = "character.history.appended"
	serviceProducerName             = "character-registry"
	eventSchemaVersion              = "v1"
)

func buildHistoryAppendedOutboxEvent(
	ctx context.Context,
	entry domain.AttributeHistoryEntry,
	correlationID uuid.CorrelationID,
	serviceVersion string,
) (*domain.OutboxEvent, error) {
	eventID, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("generate event_id uuidv7: %w", err)
	}
	corrID := correlationID.UUID()
	if corrID.IsNil() {
		corrID, err = uuid.NewV7()
		if err != nil {
			return nil, fmt.Errorf("generate correlation_id uuidv7: %w", err)
		}
	}

	payloadMsg := &characterv1.CharacterHistoryAppendedEvent{
		HistoryId:                    toProtoUUID(entry.ID),
		CharacterId:                  toProtoUUID(entry.CharacterID),
		SourceGroupId:                toProtoUUIDPtr(entry.SourceGroupID),
		PregnancyId:                  toProtoUUIDPtr(entry.PregnancyID),
		EffectiveAtSim:               timestamppb.New(entry.EffectiveAtSim.UTC()),
		AttributeDomain:              toProtoAttributeDomain(entry.AttributeDomain),
		ChangeSource:                 toProtoHistoryChangeSource(entry.ChangeSource),
		IsReappearancePregnancyWrite: entry.IsReappearancePregnancyWrite,
		RecordedAt:                   timestamppb.New(entry.RecordedAt.UTC()),
	}

	anyPayload, err := anypb.New(payloadMsg)
	if err != nil {
		return nil, fmt.Errorf("marshal CharacterHistoryAppendedEvent Any: %w", err)
	}

	headers := map[string]string{
		"X-Correlation-Id": corrID.String(),
	}
	otel.GetTextMapPropagator().Inject(ctx, propagation.MapCarrier(headers))

	occurred := entry.RecordedAt.UTC()
	if occurred.IsZero() {
		occurred = time.Now().UTC()
	}

	envelope := &commonv1.EventEnvelope{
		EventId:         toProtoUUID(eventID),
		Subject:         subjectCharacterHistoryAppended,
		OccurredAt:      timestamppb.New(occurred),
		CorrelationId:   toProtoUUID(corrID),
		ProducerService: serviceProducerName,
		ServiceVersion:  serviceVersion,
		SchemaVersion:   eventSchemaVersion,
		GroupId:         toProtoUUIDPtr(entry.SourceGroupID),
		Traceparent:     headers["traceparent"],
		Tracestate:      headers["tracestate"],
		Payload:         anyPayload,
	}

	wire, err := proto.Marshal(envelope)
	if err != nil {
		return nil, fmt.Errorf("marshal commonv1.EventEnvelope: %w", err)
	}

	return &domain.OutboxEvent{
		ID:        eventID,
		Subject:   subjectCharacterHistoryAppended,
		Payload:   wire,
		Headers:   headers,
		CreatedAt: occurred,
	}, nil
}

func toProtoUUID(id uuid.UUID) *commonv1.Uuid {
	return &commonv1.Uuid{Value: id.String()}
}

func toProtoUUIDPtr(id *uuid.UUID) *commonv1.Uuid {
	if id == nil || id.IsNil() {
		return nil
	}
	return &commonv1.Uuid{Value: id.String()}
}

func toProtoAttributeDomain(d domain.AttributeDomain) characterv1.AttributeDomain {
	switch d {
	case domain.AttributeDomainAppearance:
		return characterv1.AttributeDomain_ATTRIBUTE_DOMAIN_APPEARANCE
	case domain.AttributeDomainAnthropometric:
		return characterv1.AttributeDomain_ATTRIBUTE_DOMAIN_ANTHROPOMETRIC
	case domain.AttributeDomainHealth:
		return characterv1.AttributeDomain_ATTRIBUTE_DOMAIN_HEALTH
	case domain.AttributeDomainIntercourse:
		return characterv1.AttributeDomain_ATTRIBUTE_DOMAIN_INTERCOURSE
	case domain.AttributeDomainMedication:
		return characterv1.AttributeDomain_ATTRIBUTE_DOMAIN_MEDICATION
	case domain.AttributeDomainReproduction:
		return characterv1.AttributeDomain_ATTRIBUTE_DOMAIN_REPRODUCTION
	case domain.AttributeDomainLifecycle:
		return characterv1.AttributeDomain_ATTRIBUTE_DOMAIN_LIFECYCLE
	default:
		return characterv1.AttributeDomain_ATTRIBUTE_DOMAIN_UNSPECIFIED
	}
}

func toProtoHistoryChangeSource(s domain.HistoryChangeSource) characterv1.HistoryChangeSource {
	switch s {
	case domain.HistorySourceSimTick:
		return characterv1.HistoryChangeSource_HISTORY_CHANGE_SOURCE_SIM_TICK
	case domain.HistorySourceSimGeneration:
		return characterv1.HistoryChangeSource_HISTORY_CHANGE_SOURCE_SIM_GENERATION
	case domain.HistorySourceRPLifestyle:
		return characterv1.HistoryChangeSource_HISTORY_CHANGE_SOURCE_RP_LIFESTYLE
	case domain.HistorySourceRPMedication:
		return characterv1.HistoryChangeSource_HISTORY_CHANGE_SOURCE_RP_MEDICATION
	case domain.HistorySourceRPEvent:
		return characterv1.HistoryChangeSource_HISTORY_CHANGE_SOURCE_RP_EVENT
	case domain.HistorySourceGMAdjustment:
		return characterv1.HistoryChangeSource_HISTORY_CHANGE_SOURCE_GM_ADJUSTMENT
	case domain.HistorySourceGestation:
		return characterv1.HistoryChangeSource_HISTORY_CHANGE_SOURCE_GESTATION
	case domain.HistorySourcePrenatalLoss:
		return characterv1.HistoryChangeSource_HISTORY_CHANGE_SOURCE_PRENATAL_LOSS
	case domain.HistorySourceReappearanceGestation:
		return characterv1.HistoryChangeSource_HISTORY_CHANGE_SOURCE_REAPPEARANCE_GESTATION
	case domain.HistorySourceReappearancePrenatalLoss:
		return characterv1.HistoryChangeSource_HISTORY_CHANGE_SOURCE_REAPPEARANCE_PRENATAL_LOSS
	case domain.HistorySourceLifecycle:
		return characterv1.HistoryChangeSource_HISTORY_CHANGE_SOURCE_LIFECYCLE
	default:
		return characterv1.HistoryChangeSource_HISTORY_CHANGE_SOURCE_UNSPECIFIED
	}
}
