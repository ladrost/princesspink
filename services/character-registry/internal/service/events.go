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
	"github.com/ladrost/princesspink/services/character-registry/internal/repository"
)

const (
	subjectCharacterHistoryAppended   = "character.history.appended"
	subjectCharacterWeightUpdated     = "character.weight.updated"
	subjectCharacterHealthUpdated     = "character.health.updated"
	subjectCharacterMedicationUpdated = "character.medication.updated"
	subjectCharacterOwnershipClaimed  = "character.ownership.claimed"
	subjectCharacterOwnershipAgreed   = "character.ownership.agreed"
	subjectCharacterTransferCancelled = "character.transfer.cancelled"

	serviceProducerName = "character-registry"
	eventSchemaVersion  = "v1"
)

func buildHistoryAppendedOutboxEvent(
	ctx context.Context,
	entry domain.AttributeHistoryEntry,
	correlationID uuid.CorrelationID,
	serviceVersion string,
) (*domain.OutboxEvent, error) {
	payloadMsg := &characterv1.CharacterHistoryAppendedEvent{
		HistoryId:                    toProtoUUID(entry.ID),
		CharacterId:                  toProtoUUID(entry.CharacterID),
		SourceGroupId:                toProtoUUIDPtr(entry.SourceGroupID),
		PregnancyId:                  toProtoUUIDPtr(entry.PregnancyID),
		EffectiveAtSim:               timestamppb.New(entry.EffectiveAtSim.UTC()),
		AttributeDomain:              ToProtoAttributeDomain(entry.AttributeDomain),
		ChangeSource:                 ToProtoHistoryChangeSource(entry.ChangeSource),
		IsReappearancePregnancyWrite: entry.IsReappearancePregnancyWrite,
		RecordedAt:                   timestamppb.New(entry.RecordedAt.UTC()),
	}
	return buildEnvelopeEvent(ctx, subjectCharacterHistoryAppended, entry.SourceGroupID, correlationID, entry.RecordedAt.UTC(), serviceVersion, payloadMsg)
}

func buildWeightUpdatedOutboxEvent(
	ctx context.Context,
	groupID, charID uuid.UUID,
	weightKG float32,
	atSim time.Time,
	correlationID uuid.CorrelationID,
	serviceVersion string,
) (*domain.OutboxEvent, error) {
	payloadMsg := &characterv1.CharacterWeightUpdatedEvent{
		CharacterId:  toProtoUUID(charID),
		GroupId:      toProtoUUID(groupID),
		WeightKg:     weightKG,
		ChangeSource: characterv1.HistoryChangeSource_HISTORY_CHANGE_SOURCE_GM_ADJUSTMENT,
		AtSim:        timestamppb.New(atSim.UTC()),
	}
	return buildEnvelopeEvent(ctx, subjectCharacterWeightUpdated, &groupID, correlationID, time.Now().UTC(), serviceVersion, payloadMsg)
}

func buildHealthUpdatedOutboxEvent(
	ctx context.Context,
	groupID, charID uuid.UUID,
	code domain.HealthIndicatorCode,
	actorRole domain.Role,
	atSim time.Time,
	correlationID uuid.CorrelationID,
	serviceVersion string,
) (*domain.OutboxEvent, error) {
	changeSrc := characterv1.HistoryChangeSource_HISTORY_CHANGE_SOURCE_RP_LIFESTYLE
	if actorRole == domain.RoleGameMaster {
		changeSrc = characterv1.HistoryChangeSource_HISTORY_CHANGE_SOURCE_GM_ADJUSTMENT
	}
	payloadMsg := &characterv1.CharacterHealthUpdatedEvent{
		CharacterId:   toProtoUUID(charID),
		GroupId:       toProtoUUID(groupID),
		IndicatorCode: toProtoHealthIndicatorCode(code),
		ChangeSource:  changeSrc,
		AtSim:         timestamppb.New(atSim.UTC()),
	}
	return buildEnvelopeEvent(ctx, subjectCharacterHealthUpdated, &groupID, correlationID, time.Now().UTC(), serviceVersion, payloadMsg)
}

func buildMedicationUpdatedOutboxEvent(
	ctx context.Context,
	groupID *uuid.UUID,
	charID uuid.UUID,
	code domain.MedicalDrugCode,
	active bool,
	atSim time.Time,
	correlationID uuid.CorrelationID,
	serviceVersion string,
) (*domain.OutboxEvent, error) {
	payloadMsg := &characterv1.CharacterMedicationUpdatedEvent{
		CharacterId: toProtoUUID(charID),
		GroupId:     toProtoUUIDPtr(groupID),
		DrugCode:    toProtoMedicalDrugCode(code),
		Active:      active,
		AtSim:       timestamppb.New(atSim.UTC()),
	}
	return buildEnvelopeEvent(ctx, subjectCharacterMedicationUpdated, groupID, correlationID, time.Now().UTC(), serviceVersion, payloadMsg)
}

func buildOwnershipClaimedOutboxEvent(
	ctx context.Context,
	claimID, charID, claimantID, targetGroupID uuid.UUID,
	replayImmutable bool,
	claimedAt time.Time,
	correlationID uuid.CorrelationID,
	serviceVersion string,
) (*domain.OutboxEvent, error) {
	payloadMsg := &characterv1.CharacterOwnershipClaimedEvent{
		ClaimId:         toProtoUUID(claimID),
		CharacterId:     toProtoUUID(charID),
		ClaimingUserId:  toProtoUUID(claimantID),
		TargetGroupId:   toProtoUUID(targetGroupID),
		ReplayImmutable: replayImmutable,
		ClaimedAt:       timestamppb.New(claimedAt.UTC()),
	}
	return buildEnvelopeEvent(ctx, subjectCharacterOwnershipClaimed, &targetGroupID, correlationID, claimedAt.UTC(), serviceVersion, payloadMsg)
}

func buildOwnershipAgreedOutboxEvent(
	ctx context.Context,
	agreementID, charID, ownerUserID uuid.UUID,
	originGroupID *uuid.UUID,
	agreedAt time.Time,
	correlationID uuid.CorrelationID,
	serviceVersion string,
) (*domain.OutboxEvent, error) {
	payloadMsg := &characterv1.CharacterOwnershipAgreedEvent{
		AgreementId:   toProtoUUID(agreementID),
		CharacterId:   toProtoUUID(charID),
		OwnerUserId:   toProtoUUID(ownerUserID),
		OriginGroupId: toProtoUUIDPtr(originGroupID),
		AgreedAt:      timestamppb.New(agreedAt.UTC()),
	}
	return buildEnvelopeEvent(ctx, subjectCharacterOwnershipAgreed, originGroupID, correlationID, agreedAt.UTC(), serviceVersion, payloadMsg)
}

func buildTransferCancelledOutboxEvent(
	ctx context.Context,
	ref repository.CancelledTransferRef,
	closedAt time.Time,
	correlationID uuid.CorrelationID,
	serviceVersion string,
) (*domain.OutboxEvent, error) {
	payloadMsg := &characterv1.CharacterTransferCancelledEvent{
		TransferId:         toProtoUUID(ref.TransferID),
		CharacterId:        toProtoUUID(ref.CharacterID),
		GroupId:            toProtoUUIDPtr(ref.GroupID),
		FinalStatus:        characterv1.TransferStatus_TRANSFER_STATUS_CANCELLED, //nolint:misspell // Generated Protobuf enum uses double-L spelling.
		CancellationReason: characterv1.TransferCancellationReason_TRANSFER_CANCELLATION_REASON_USER_INACTIVE,
		ClosedAt:           timestamppb.New(closedAt.UTC()),
	}
	return buildEnvelopeEvent(ctx, subjectCharacterTransferCancelled, ref.GroupID, correlationID, closedAt.UTC(), serviceVersion, payloadMsg)
}

func buildEnvelopeEvent(
	ctx context.Context,
	subject string,
	groupID *uuid.UUID,
	correlationID uuid.CorrelationID,
	occurredAt time.Time,
	serviceVersion string,
	payloadMsg proto.Message,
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

	anyPayload, err := anypb.New(payloadMsg)
	if err != nil {
		return nil, fmt.Errorf("marshal %s Any: %w", subject, err)
	}

	headers := map[string]string{
		"X-Correlation-Id": corrID.String(),
	}
	if ctx != nil {
		otel.GetTextMapPropagator().Inject(ctx, propagation.MapCarrier(headers))
	}

	occurred := occurredAt.UTC()
	if occurred.IsZero() {
		occurred = time.Now().UTC()
	}

	envelope := &commonv1.EventEnvelope{
		EventId:         toProtoUUID(eventID),
		Subject:         subject,
		OccurredAt:      timestamppb.New(occurred),
		CorrelationId:   toProtoUUID(corrID),
		ProducerService: serviceProducerName,
		ServiceVersion:  serviceVersion,
		SchemaVersion:   eventSchemaVersion,
		GroupId:         toProtoUUIDPtr(groupID),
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
		Subject:   subject,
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

// ToProtoAttributeDomain maps a domain [domain.AttributeDomain] to its Protobuf enum.
func ToProtoAttributeDomain(d domain.AttributeDomain) characterv1.AttributeDomain {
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

// ToProtoHistoryChangeSource maps a domain [domain.HistoryChangeSource] to its Protobuf enum.
func ToProtoHistoryChangeSource(s domain.HistoryChangeSource) characterv1.HistoryChangeSource {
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

func toProtoHealthIndicatorCode(c domain.HealthIndicatorCode) characterv1.HealthIndicatorCode {
	switch c {
	case domain.HealthIndicatorHeart:
		return characterv1.HealthIndicatorCode_HEALTH_INDICATOR_CODE_HEART_HEALTH
	case domain.HealthIndicatorMuscle:
		return characterv1.HealthIndicatorCode_HEALTH_INDICATOR_CODE_MUSCLE_CONDITION
	case domain.HealthIndicatorRespiratory:
		return characterv1.HealthIndicatorCode_HEALTH_INDICATOR_CODE_RESPIRATORY_HEALTH
	case domain.HealthIndicatorMetabolic:
		return characterv1.HealthIndicatorCode_HEALTH_INDICATOR_CODE_METABOLIC_HEALTH
	case domain.HealthIndicatorImmune:
		return characterv1.HealthIndicatorCode_HEALTH_INDICATOR_CODE_IMMUNE_HEALTH
	case domain.HealthIndicatorSleep:
		return characterv1.HealthIndicatorCode_HEALTH_INDICATOR_CODE_SLEEP_RECOVERY_QUALITY
	case domain.HealthIndicatorStress:
		return characterv1.HealthIndicatorCode_HEALTH_INDICATOR_CODE_STRESS_LEVEL
	case domain.HealthIndicatorVaginismus:
		return characterv1.HealthIndicatorCode_HEALTH_INDICATOR_CODE_VAGINISMUS
	default:
		return characterv1.HealthIndicatorCode_HEALTH_INDICATOR_CODE_UNSPECIFIED
	}
}

func toProtoMedicalDrugCode(c domain.MedicalDrugCode) characterv1.MedicalDrugCode {
	switch c {
	case domain.MedicalDrugViagra:
		return characterv1.MedicalDrugCode_MEDICAL_DRUG_CODE_VIAGRA
	case domain.MedicalDrugContraceptionPill:
		return characterv1.MedicalDrugCode_MEDICAL_DRUG_CODE_CONTRACEPTION_PILL
	default:
		return characterv1.MedicalDrugCode_MEDICAL_DRUG_CODE_UNSPECIFIED
	}
}
