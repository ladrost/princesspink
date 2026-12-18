// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
)

const (
	// SubjectWorldServerStatusChanged is the NATS JetStream subject emitted on
	// stream CHAT_WORLD whenever a World Chat Server status or PopulationBand
	// changes (ADR-0002, deploy/local/nats/streams/chat-world.json).
	SubjectWorldServerStatusChanged = "chat.world_server.status_changed"

	eventProducerService = "chat-world-registry"
	eventSchemaVersion   = "v1"
)

func buildWorldServerStatusChangedOutboxEvent(
	ctx context.Context,
	serviceVersion string,
	correlationID uuid.CorrelationID,
	prevStatus domain.WorldServerStatus,
	updated domain.WorldServer,
	occurredAt time.Time,
) (domain.OutboxEvent, error) {
	payload := &chatv1.ChatWorldServerStatusChangedEvent{
		WorldServerId:   toProtoUUID(updated.ID),
		Slug:            updated.Slug,
		PreviousStatus:  toProtoWorldServerStatus(prevStatus),
		NewStatus:       toProtoWorldServerStatus(updated.Status),
		PopulationBand:  toProtoPopulationBand(updated.PopulationBand),
		ActiveOccupancy: updated.ActiveOccupancy,
		MaxCapacity:     updated.MaxCapacity,
		ChangedAt:       timestamppb.New(occurredAt.UTC()),
	}
	return wrapEnvelopeOutboxEvent(ctx, SubjectWorldServerStatusChanged, serviceVersion, correlationID, occurredAt, payload)
}

func wrapEnvelopeOutboxEvent(
	ctx context.Context,
	subject string,
	serviceVersion string,
	correlationID uuid.CorrelationID,
	occurredAt time.Time,
	payloadMsg proto.Message,
) (domain.OutboxEvent, error) {
	id, corr, err := allocateEnvelopeIDs(correlationID)
	if err != nil {
		return domain.OutboxEvent{}, err
	}
	packed, err := anypb.New(payloadMsg)
	if err != nil {
		return domain.OutboxEvent{}, fmt.Errorf("pack event payload into Any: %w", err)
	}

	headers := buildEnvelopeHeaders(ctx, corr, serviceVersion)
	ts := occurredAt.UTC()
	raw, err := proto.Marshal(&commonv1.EventEnvelope{
		EventId:         toProtoUUID(id),
		Subject:         subject,
		OccurredAt:      timestamppb.New(ts),
		CorrelationId:   toProtoUUID(corr.UUID()),
		ProducerService: eventProducerService,
		ServiceVersion:  serviceVersion,
		SchemaVersion:   eventSchemaVersion,
		Traceparent:     headers["traceparent"],
		Tracestate:      headers["tracestate"],
		Payload:         packed,
	})
	if err != nil {
		return domain.OutboxEvent{}, fmt.Errorf("marshal EventEnvelope for %s: %w", subject, err)
	}

	return domain.OutboxEvent{
		CreatedAt: ts,
		Headers:   headers,
		ID:        id,
		Payload:   raw,
		Subject:   subject,
	}, nil
}

func allocateEnvelopeIDs(corr uuid.CorrelationID) (uuid.UUID, uuid.CorrelationID, error) {
	evID, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, uuid.CorrelationID{}, fmt.Errorf("generate event uuidv7: %w", err)
	}
	if !corr.IsNil() {
		return evID, corr, nil
	}
	genCorr, err := uuid.NewCorrelationID()
	if err != nil {
		return uuid.Nil, uuid.CorrelationID{}, fmt.Errorf("generate correlation uuidv7: %w", err)
	}
	return evID, genCorr, nil
}

func buildEnvelopeHeaders(ctx context.Context, corr uuid.CorrelationID, serviceVersion string) map[string]string {
	injected := telemetry.InjectNATSHeaders(ctx, nil)
	flat := map[string]string{
		"x-correlation-id":  corr.String(),
		"x-service-version": serviceVersion,
	}
	for key, vals := range injected {
		if len(vals) > 0 && vals[0] != "" {
			flat[key] = vals[0]
		}
	}
	return flat
}

func toProtoUUID(id uuid.UUID) *commonv1.Uuid {
	if id.IsNil() {
		return nil
	}
	return &commonv1.Uuid{Value: id.String()}
}

func toProtoWorldServerStatus(s domain.WorldServerStatus) chatv1.WorldServerStatus {
	switch s {
	case domain.WorldServerStatusOnline:
		return chatv1.WorldServerStatus_WORLD_SERVER_STATUS_ONLINE
	case domain.WorldServerStatusHighLoad:
		return chatv1.WorldServerStatus_WORLD_SERVER_STATUS_HIGH_LOAD
	case domain.WorldServerStatusFull:
		return chatv1.WorldServerStatus_WORLD_SERVER_STATUS_FULL
	case domain.WorldServerStatusMaintenance:
		return chatv1.WorldServerStatus_WORLD_SERVER_STATUS_MAINTENANCE
	case domain.WorldServerStatusDraining:
		return chatv1.WorldServerStatus_WORLD_SERVER_STATUS_DRAINING
	default:
		return chatv1.WorldServerStatus_WORLD_SERVER_STATUS_UNSPECIFIED
	}
}

func toProtoPopulationBand(b domain.PopulationBand) chatv1.PopulationBand {
	switch b {
	case domain.PopulationBandLow:
		return chatv1.PopulationBand_POPULATION_BAND_LOW
	case domain.PopulationBandMedium:
		return chatv1.PopulationBand_POPULATION_BAND_MEDIUM
	case domain.PopulationBandHigh:
		return chatv1.PopulationBand_POPULATION_BAND_HIGH
	case domain.PopulationBandFull:
		return chatv1.PopulationBand_POPULATION_BAND_FULL
	default:
		return chatv1.PopulationBand_POPULATION_BAND_UNSPECIFIED
	}
}
