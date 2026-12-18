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
	eventID, err := uuid.NewV7()
	if err != nil {
		return domain.OutboxEvent{}, fmt.Errorf("generate event uuidv7: %w", err)
	}
	if correlationID.IsNil() {
		corrID, corrErr := uuid.NewCorrelationID()
		if corrErr != nil {
			return domain.OutboxEvent{}, fmt.Errorf("generate correlation uuidv7: %w", corrErr)
		}
		correlationID = corrID
	}

	anyPayload, err := anypb.New(payloadMsg)
	if err != nil {
		return domain.OutboxEvent{}, fmt.Errorf("pack event payload into Any: %w", err)
	}

	rawHeaders := telemetry.InjectNATSHeaders(ctx, nil)
	headers := make(map[string]string, len(rawHeaders)+2)
	for k, vals := range rawHeaders {
		if len(vals) > 0 && vals[0] != "" {
			headers[k] = vals[0]
		}
	}
	headers["x-correlation-id"] = correlationID.String()
	headers["x-service-version"] = serviceVersion

	env := &commonv1.EventEnvelope{
		EventId:         toProtoUUID(eventID),
		Subject:         subject,
		OccurredAt:      timestamppb.New(occurredAt.UTC()),
		CorrelationId:   toProtoUUID(correlationID.UUID()),
		ProducerService: eventProducerService,
		ServiceVersion:  serviceVersion,
		SchemaVersion:   eventSchemaVersion,
		Traceparent:     headers["traceparent"],
		Tracestate:      headers["tracestate"],
		Payload:         anyPayload,
	}

	rawBytes, err := proto.Marshal(env)
	if err != nil {
		return domain.OutboxEvent{}, fmt.Errorf("marshal EventEnvelope for %s: %w", subject, err)
	}

	return domain.OutboxEvent{
		ID:        eventID,
		Subject:   subject,
		Payload:   rawBytes,
		Headers:   headers,
		CreatedAt: occurredAt.UTC(),
	}, nil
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
