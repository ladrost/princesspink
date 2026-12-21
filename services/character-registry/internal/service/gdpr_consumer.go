// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/metric"
	"google.golang.org/protobuf/proto"

	"github.com/ladrost/princesspink/libs/logging/natslog"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/telemetry/natstel"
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
	js             jetstream.JetStream
	store          RegistryStore
	ackClient      GdprAckClient
	outbox         OutboxNotifier
	clock          Clock
	logger         *slog.Logger
	telemetry      *telemetry.Runtime
	ackCounter     metric.Int64Counter
	errorCounter   metric.Int64Counter
	consumeCtx     jetstream.ConsumeContext
	stopWatch      func() bool
	runCancel      context.CancelFunc
	serviceVersion string
	cfg            svccfg.GDPRConsumerConfig
	mu             sync.Mutex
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
	if js == nil {
		return nil, fmt.Errorf("%w: jetstream handle is nil", domain.ErrInvalidArgument)
	}
	if store == nil {
		return nil, fmt.Errorf("%w: registry store is nil", domain.ErrInvalidArgument)
	}
	if ackClient == nil {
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
		js:             js,
		store:          store,
		ackClient:      ackClient,
		outbox:         outbox,
		clock:          systemClock{},
		cfg:            cfg,
		serviceVersion: serviceVersion,
		logger:         logger,
		telemetry:      rt,
	}

	if rt != nil {
		meter := rt.MeterProvider().Meter("github.com/ladrost/princesspink/services/character-registry/internal/service")
		ackCounter, err := meter.Int64Counter(
			"princesspink_character_registry_gdpr_erasure_acks",
			metric.WithDescription("Total GDPR Art. 19 erasure acknowledgments submitted by character-registry."),
		)
		if err != nil {
			return nil, fmt.Errorf("create gdpr ack counter: %w", err)
		}
		errCounter, err := meter.Int64Counter(
			"princesspink_character_registry_gdpr_erasure_errors",
			metric.WithDescription("Total GDPR erasure consumer processing errors in character-registry."),
		)
		if err != nil {
			return nil, fmt.Errorf("create gdpr error counter: %w", err)
		}
		c.ackCounter = ackCounter
		c.errorCounter = errCounter
	}

	return c, nil
}

// Start creates or attaches the durable pull consumer (`DeliverAll`,
// `AckExplicit`) and begins consuming `user.gdpr.erasure.completed` events.
func (c *GDPRErasureConsumer) Start(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.consumeCtx != nil {
		return fmt.Errorf("%w: gdpr erasure consumer is already running", domain.ErrFailedPrecondition)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	cons, err := c.ensurePullConsumer(ctx)
	if err != nil {
		return err
	}

	runCtx, runCancel := context.WithCancel(context.WithoutCancel(ctx))
	handler := natstel.WrapHandler(func(msgCtx context.Context, raw *nats.Msg) error {
		return c.processEnvelopeBytes(msgCtx, raw.Data)
	}, natstel.WithRuntime(c.telemetry))

	cc, err := cons.Consume(
		func(msg jetstream.Msg) {
			c.processJetStreamMessage(runCtx, handler, msg)
		},
		jetstream.PullMaxMessages(c.cfg.BatchSize),
		jetstream.ConsumeErrHandler(func(_ jetstream.ConsumeContext, err error) {
			if err != nil && !errors.Is(err, context.Canceled) {
				c.logger.WarnContext(runCtx, "gdpr erasure consume error", slog.String("error", err.Error()))
			}
		}),
	)
	if err != nil {
		runCancel()
		return fmt.Errorf("start jetstream consume for gdpr consumer %q: %w", c.cfg.ConsumerName, err)
	}

	c.consumeCtx = cc
	c.runCancel = runCancel
	c.stopWatch = context.AfterFunc(ctx, cc.Drain)
	return nil
}

func (c *GDPRErasureConsumer) ensurePullConsumer(ctx context.Context) (jetstream.Consumer, error) {
	stream, err := c.js.Stream(ctx, c.cfg.StreamName)
	if err != nil {
		return nil, fmt.Errorf("lookup stream %q for gdpr consumer: %w", c.cfg.StreamName, err)
	}
	cons, err := stream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{
		Durable:       c.cfg.ConsumerName,
		FilterSubject: SubjectUserGDPRErasureCompleted,
		AckPolicy:     jetstream.AckExplicitPolicy,
		DeliverPolicy: jetstream.DeliverAllPolicy,
		AckWait:       30 * time.Second,
		MaxDeliver:    -1,
	})
	if err != nil {
		return nil, fmt.Errorf("ensure durable gdpr consumer %q: %w", c.cfg.ConsumerName, err)
	}
	return cons, nil
}

// Shutdown drains in-flight messages and stops the consumer cleanly within shutdownCtx.
func (c *GDPRErasureConsumer) Shutdown(shutdownCtx context.Context) error {
	cc, stopWatch, runCancel := c.detachConsumeContext()
	if cc == nil {
		return nil
	}
	if shutdownCtx == nil {
		shutdownCtx = context.Background()
	}
	if stopWatch != nil {
		stopWatch()
	}

	cc.Drain()
	select {
	case <-cc.Closed():
		runCancel()
		return nil
	case <-shutdownCtx.Done():
		cc.Stop()
		runCancel()
		return fmt.Errorf("wait for gdpr erasure consumer stop: %w", shutdownCtx.Err())
	}
}

func (c *GDPRErasureConsumer) detachConsumeContext() (jetstream.ConsumeContext, func() bool, context.CancelFunc) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.consumeCtx == nil {
		return nil, nil, nil
	}
	cc := c.consumeCtx
	stopWatch := c.stopWatch
	runCancel := c.runCancel
	c.consumeCtx = nil
	c.stopWatch = nil
	c.runCancel = nil
	return cc, stopWatch, runCancel
}

func (c *GDPRErasureConsumer) processJetStreamMessage(
	baseCtx context.Context,
	handler func(context.Context, *nats.Msg) error,
	msg jetstream.Msg,
) {
	msgCtx := natslog.ExtractContext(baseCtx, msg.Headers())
	rawMsg := &nats.Msg{
		Subject: msg.Subject(),
		Header:  msg.Headers(),
		Data:    msg.Data(),
	}
	err := handler(msgCtx, rawMsg)
	c.settleJetStreamMessage(msgCtx, msg, err)
}

func (c *GDPRErasureConsumer) settleJetStreamMessage(ctx context.Context, msg jetstream.Msg, procErr error) {
	if procErr == nil {
		c.applyDisposition(ctx, "ack processed", msg.Ack)
		return
	}
	if c.errorCounter != nil {
		c.errorCounter.Add(ctx, 1)
	}
	if errors.Is(procErr, domain.ErrInvalidArgument) {
		c.logger.ErrorContext(ctx, "terminating malformed gdpr erasure message", slog.String("error", procErr.Error()))
		c.applyDisposition(ctx, "terminate malformed", msg.Term)
		return
	}
	c.logger.WarnContext(ctx, "retrying transient gdpr erasure processing error", slog.String("error", procErr.Error()))
	c.applyDisposition(ctx, "nak", msg.Nak)
}

func (c *GDPRErasureConsumer) applyDisposition(ctx context.Context, action string, op func() error) {
	if err := op(); err != nil {
		c.logger.WarnContext(ctx, "gdpr erasure message "+action+" failed", slog.String("error", err.Error()))
	}
}

type decodedErasureEnvelope struct {
	requestID     uuid.UUID
	erasedUserID  uuid.UUID
	correlationID uuid.CorrelationID
}

func decodeErasureEnvelope(envelopeBytes []byte) (decodedErasureEnvelope, error) {
	if len(envelopeBytes) == 0 {
		return decodedErasureEnvelope{}, fmt.Errorf("%w: empty gdpr erasure envelope", domain.ErrInvalidArgument)
	}

	var envelope commonv1.EventEnvelope
	if err := proto.Unmarshal(envelopeBytes, &envelope); err != nil {
		return decodedErasureEnvelope{}, fmt.Errorf("%w: unmarshal EventEnvelope: %w", domain.ErrInvalidArgument, err)
	}
	if envelope.GetPayload() == nil {
		return decodedErasureEnvelope{}, fmt.Errorf("%w: missing EventEnvelope payload", domain.ErrInvalidArgument)
	}

	var event useradminv1.UserGdprErasureCompletedEvent
	if err := envelope.GetPayload().UnmarshalTo(&event); err != nil {
		return decodedErasureEnvelope{}, fmt.Errorf("%w: unmarshal UserGdprErasureCompletedEvent: %w", domain.ErrInvalidArgument, err)
	}

	requestID, err := uuid.ParseNonNil(event.GetRequestId().GetValue())
	if err != nil {
		return decodedErasureEnvelope{}, fmt.Errorf("%w: invalid gdpr request_id: %w", domain.ErrInvalidArgument, err)
	}
	erasedUserID, err := uuid.ParseNonNil(event.GetUserId().GetValue())
	if err != nil {
		return decodedErasureEnvelope{}, fmt.Errorf("%w: invalid gdpr user_id: %w", domain.ErrInvalidArgument, err)
	}
	corrID, corrErr := resolveEventCorrelationID(envelope.GetCorrelationId().GetValue())
	if corrErr != nil {
		return decodedErasureEnvelope{}, corrErr
	}
	return decodedErasureEnvelope{
		requestID:     requestID,
		erasedUserID:  erasedUserID,
		correlationID: corrID,
	}, nil
}

func resolveEventCorrelationID(raw string) (uuid.CorrelationID, error) {
	if parsed, err := uuid.ParseCorrelationID(raw); err == nil {
		return parsed, nil
	}
	fresh, err := uuid.NewCorrelationID()
	if err != nil {
		return uuid.CorrelationID{}, fmt.Errorf("generate fallback correlation_id: %w", err)
	}
	return fresh, nil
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
