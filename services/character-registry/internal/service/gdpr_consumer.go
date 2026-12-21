// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/metric"

	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/character-registry/internal/config"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/repository"
)

// SubjectUserGDPRErasureCompleted is the NATS JetStream subject published by
// user-admin upon irreversible GDPR Art. 17 erasure completion (ADR-0025).
const SubjectUserGDPRErasureCompleted = "user.gdpr.erasure.completed"

// GDPRErasureConsumer runs a durable JetStream pull consumer (`DeliverAll`,
// `AckExplicit`) on USERS_GOVERNANCE (`user.gdpr.erasure.completed`), detaches
// characters non-destructively via owner_user_id = NULL (never deleting shared
// REPLAY_IMMUTABLE lineages!), cancels pending agreements/transfers, emits
// canceled transfer outbox events, and submits Art. 19 acknowledgments to
// user-admin.GdprService.RecordRecipientErasureAck (ADR-0025).
type GDPRErasureConsumer struct {
	runner         *jetStreamPullRunner
	store          RegistryStore
	ackClient      GdprAckClient
	outbox         OutboxNotifier
	clock          Clock
	logger         *slog.Logger
	ackCounter     metric.Int64Counter
	serviceVersion string
}

// NewGDPRErasureConsumer constructs a [GDPRErasureConsumer].
func NewGDPRErasureConsumer(
	js jetstream.JetStream,
	store RegistryStore,
	ackClient GdprAckClient,
	outbox OutboxNotifier,
	cfg svccfg.GDPRConsumerConfig,
	serviceVersion string,
	logger *slog.Logger,
	rt *telemetry.Runtime,
) (*GDPRErasureConsumer, error) {
	switch {
	case js == nil:
		return nil, fmt.Errorf("%w: jetstream handle is nil", domain.ErrInvalidArgument)
	case store == nil:
		return nil, fmt.Errorf("%w: registry store is nil", domain.ErrInvalidArgument)
	case ackClient == nil:
		return nil, fmt.Errorf("%w: gdpr ack client is nil", domain.ErrInvalidArgument)
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate gdpr consumer config: %w", err)
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if serviceVersion == "" {
		serviceVersion = "0.1.0"
	}

	c := &GDPRErasureConsumer{
		store:          store,
		ackClient:      ackClient,
		outbox:         outbox,
		clock:          systemClock{},
		serviceVersion: serviceVersion,
		logger:         logger,
	}

	var errCounter metric.Int64Counter
	if rt != nil {
		meter := rt.MeterProvider().Meter("github.com/ladrost/princesspink/services/character-registry/internal/service")
		ackCounter, err := meter.Int64Counter(
			"princesspink_character_registry_gdpr_erasure_acks",
			metric.WithDescription("Total GDPR Art. 19 erasure acknowledgments submitted by character-registry."),
		)
		if err != nil {
			return nil, fmt.Errorf("create gdpr ack counter: %w", err)
		}
		errCounter, err = meter.Int64Counter(
			"princesspink_character_registry_gdpr_erasure_errors",
			metric.WithDescription("Total GDPR erasure consumer processing errors in character-registry."),
		)
		if err != nil {
			return nil, fmt.Errorf("create gdpr error counter: %w", err)
		}
		c.ackCounter = ackCounter
	}

	c.runner = newJetStreamPullRunner(jetStreamPullRunnerConfig{
		js:           js,
		streamName:   cfg.StreamName,
		consumerName: cfg.ConsumerName,
		subjects:     []string{SubjectUserGDPRErasureCompleted},
		batchSize:    cfg.BatchSize,
		label:        "gdpr erasure",
		logger:       logger,
		telemetry:    rt,
		errorCounter: errCounter,
		handleFn: func(msgCtx context.Context, _ string, data []byte) error {
			return c.processEnvelopeBytes(msgCtx, data)
		},
	})
	return c, nil
}

// Start creates or attaches the durable pull consumer (`DeliverAll`,
// `AckExplicit`) and begins consuming `user.gdpr.erasure.completed` events.
func (c *GDPRErasureConsumer) Start(ctx context.Context) error {
	return c.runner.start(ctx)
}

// Shutdown drains in-flight messages and stops the consumer cleanly within shutdownCtx.
func (c *GDPRErasureConsumer) Shutdown(shutdownCtx context.Context) error {
	return c.runner.shutdown(shutdownCtx)
}

type decodedErasureEnvelope struct {
	requestID     uuid.UUID
	erasedUserID  uuid.UUID
	correlationID uuid.CorrelationID
}

func decodeErasureEnvelope(envelopeBytes []byte) (decodedErasureEnvelope, error) {
	event, corrID, err := decodeEnvelopePayload[useradminv1.UserGdprErasureCompletedEvent]("gdpr erasure", envelopeBytes)
	if err != nil {
		return decodedErasureEnvelope{}, err
	}
	requestID, err := parseEnvelopeUUID(event.GetRequestId().GetValue(), "gdpr request_id")
	if err != nil {
		return decodedErasureEnvelope{}, err
	}
	erasedUserID, err := parseEnvelopeUUID(event.GetUserId().GetValue(), "gdpr user_id")
	if err != nil {
		return decodedErasureEnvelope{}, err
	}
	return decodedErasureEnvelope{
		requestID:     requestID,
		erasedUserID:  erasedUserID,
		correlationID: corrID,
	}, nil
}

// processEnvelopeBytes decodes a [commonv1.EventEnvelope] carrying
// [useradminv1.UserGdprErasureCompletedEvent], sets owner_user_id = NULL across
// owned characters while preserving shared REPLAY_IMMUTABLE lineages, cancels
// pending transfers and custody agreements, rejects pending NPC claims, and
// submits Art. 19 acknowledgment to user-admin.
func (c *GDPRErasureConsumer) processEnvelopeBytes(ctx context.Context, envelopeBytes []byte) error {
	decoded, err := decodeErasureEnvelope(envelopeBytes)
	if err != nil {
		return err
	}

	now := c.clock.Now().UTC()
	res, err := c.store.ApplyUserErasure(ctx, decoded.erasedUserID, now, func(ref repository.CancelledTransferRef) (*domain.OutboxEvent, error) {
		return buildTransferCancelledOutboxEvent(ctx, ref, now, decoded.correlationID, c.serviceVersion)
	})
	if err != nil {
		return err
	}
	if res.CancelledPendingTransfers > 0 && c.outbox != nil {
		c.outbox.Notify()
	}

	if err := c.ackClient.RecordErasureAck(ctx, decoded.requestID, decoded.erasedUserID, c.serviceVersion, decoded.correlationID); err != nil {
		return err
	}

	if c.ackCounter != nil {
		c.ackCounter.Add(ctx, 1)
	}
	if c.logger != nil {
		c.logger.InfoContext(ctx, "processed gdpr erasure completion and sent Art. 19 ack",
			slog.String("gdpr_request_id", decoded.requestID.String()),
			slog.String("erased_user_id", decoded.erasedUserID.String()),
			slog.Int("detached_characters", res.DetachedCharacterCount),
			slog.Int("canceled_pending_transfers", res.CancelledPendingTransfers),
			slog.Int("closed_pending_agreements", res.ClosedPendingAgreements),
			slog.Int("rejected_pending_claims", res.RejectedPendingClaims),
		)
	}
	return nil
}
