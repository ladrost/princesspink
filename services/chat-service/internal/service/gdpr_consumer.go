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
	svccfg "github.com/ladrost/princesspink/services/chat-service/internal/config"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
)

// SubjectUserGDPRErasureCompleted is the NATS JetStream subject published by
// user-admin upon irreversible GDPR Art. 17 erasure completion (ADR-0025).
const SubjectUserGDPRErasureCompleted = "user.gdpr.erasure.completed"

// GDPRErasureConsumer runs a durable JetStream pull consumer (`DeliverAll`,
// `AckExplicit`) on USERS_GOVERNANCE (`user.gdpr.erasure.completed`), redacts sent
// messages.body_enc to "[erased]", purges user_world_preferences, user_blocks,
// and channel_read_markers, emits ChatUserErasureRedactedEvent, and reports Art. 19
// acknowledgments to user-admin.GdprService.RecordRecipientErasureAck (ADR-0025).
type GDPRErasureConsumer struct {
	js             jetstream.JetStream
	store          ChatStore
	ackClient      GdprAckClient
	outbox         OutboxNotifier
	clock          Clock
	logger         *slog.Logger
	telemetry      *telemetry.Runtime
	ackCounter     metric.Int64Counter
	errorCounter   metric.Int64Counter
	cancel         context.CancelFunc
	doneCh         chan struct{}
	serviceVersion string
	cfg            svccfg.GDPRConsumerConfig
	mu             sync.Mutex
	started        bool
}

// NewGDPRErasureConsumer constructs a [GDPRErasureConsumer].
func NewGDPRErasureConsumer(
	js jetstream.JetStream,
	store ChatStore,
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
		return nil, fmt.Errorf("%w: chat store is nil", domain.ErrInvalidArgument)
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
		meter := rt.MeterProvider().Meter("github.com/ladrost/princesspink/services/chat-service/internal/service")
		ackCounter, err := meter.Int64Counter(
			"princesspink_chat_service_gdpr_erasure_acks",
			metric.WithDescription("Total GDPR Art. 19 erasure acknowledgments submitted by chat-service."),
		)
		if err != nil {
			return nil, fmt.Errorf("create gdpr ack counter: %w", err)
		}
		errCounter, err := meter.Int64Counter(
			"princesspink_chat_service_gdpr_erasure_errors",
			metric.WithDescription("Total GDPR erasure consumer processing errors in chat-service."),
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
	if ctx == nil {
		ctx = context.Background()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.started {
		return fmt.Errorf("%w: gdpr erasure consumer is already running", domain.ErrFailedPrecondition)
	}

	stream, err := c.js.Stream(ctx, c.cfg.StreamName)
	if err != nil {
		return fmt.Errorf("lookup stream %q for gdpr consumer: %w", c.cfg.StreamName, err)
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
		return fmt.Errorf("ensure durable gdpr consumer %q: %w", c.cfg.ConsumerName, err)
	}

	runCtx, cancel := context.WithCancel(ctx)
	doneCh := make(chan struct{})
	c.started = true
	c.cancel = cancel
	c.doneCh = doneCh

	go func() {
		defer close(doneCh)
		c.loop(runCtx, cons)
	}()
	return nil
}

// Shutdown stops the consumer loop cleanly within shutdownCtx.
func (c *GDPRErasureConsumer) Shutdown(shutdownCtx context.Context) error {
	if shutdownCtx == nil {
		shutdownCtx = context.Background()
	}
	c.mu.Lock()
	if !c.started {
		c.mu.Unlock()
		return nil
	}
	cancel := c.cancel
	doneCh := c.doneCh
	c.started = false
	c.cancel = nil
	c.doneCh = nil
	c.mu.Unlock()

	cancel()
	select {
	case <-doneCh:
		return nil
	case <-shutdownCtx.Done():
		return fmt.Errorf("wait for gdpr erasure consumer stop: %w", shutdownCtx.Err())
	}
}

func (c *GDPRErasureConsumer) loop(ctx context.Context, cons jetstream.Consumer) {
	for {
		if ctx.Err() != nil {
			return
		}
		msgs, err := cons.Fetch(c.cfg.BatchSize, jetstream.FetchMaxWait(c.cfg.PollTimeout))
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return
			}
			c.logger.WarnContext(ctx, "gdpr erasure consumer fetch failed", slog.String("error", err.Error()))
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			continue
		}

		for msg := range msgs.Messages() {
			if ctx.Err() != nil {
				return
			}
			c.handleJetStreamMsg(ctx, msg)
		}
		if fetchErr := msgs.Error(); fetchErr != nil && !errors.Is(fetchErr, context.Canceled) && !errors.Is(fetchErr, nats.ErrTimeout) {
			c.logger.WarnContext(ctx, "gdpr erasure fetch stream error", slog.String("error", fetchErr.Error()))
		}
	}
}

func (c *GDPRErasureConsumer) handleJetStreamMsg(ctx context.Context, msg jetstream.Msg) {
	handler := natstel.WrapHandler(func(msgCtx context.Context, raw *nats.Msg) error {
		return c.ProcessEnvelopeBytes(msgCtx, raw.Data)
	}, natstel.WithRuntime(c.telemetry))

	msgCtx := natslog.ExtractContext(ctx, msg.Headers())
	natsMsg := &nats.Msg{
		Subject: msg.Subject(),
		Header:  msg.Headers(),
		Data:    msg.Data(),
	}

	if err := handler(msgCtx, natsMsg); err != nil {
		if c.errorCounter != nil {
			c.errorCounter.Add(msgCtx, 1)
		}
		if errors.Is(err, domain.ErrInvalidArgument) {
			c.logger.ErrorContext(msgCtx, "terminating malformed gdpr erasure message", slog.String("error", err.Error()))
			if termErr := msg.Term(); termErr != nil {
				c.logger.WarnContext(msgCtx, "failed to terminate malformed gdpr erasure message", slog.String("error", termErr.Error()))
			}
			return
		}
		c.logger.WarnContext(msgCtx, "retrying transient gdpr erasure processing error", slog.String("error", err.Error()))
		if nakErr := msg.Nak(); nakErr != nil {
			c.logger.WarnContext(msgCtx, "failed to nak gdpr erasure message", slog.String("error", nakErr.Error()))
		}
		return
	}

	if ackErr := msg.Ack(); ackErr != nil {
		c.logger.WarnContext(msgCtx, "failed to ack processed gdpr erasure message", slog.String("error", ackErr.Error()))
	}
}

// ProcessEnvelopeBytes decodes a [commonv1.EventEnvelope] carrying
// [useradminv1.UserGdprErasureCompletedEvent], redacts sent messages.body_enc
// to "[erased]", deletes preferences/blocks/read markers, and submits Art. 19
// acknowledgment to user-admin. Exposed for deterministic unit and integration testing.
func (c *GDPRErasureConsumer) ProcessEnvelopeBytes(ctx context.Context, envelopeBytes []byte) error {
	if len(envelopeBytes) == 0 {
		return fmt.Errorf("%w: empty gdpr erasure envelope", domain.ErrInvalidArgument)
	}
	var env commonv1.EventEnvelope
	if err := proto.Unmarshal(envelopeBytes, &env); err != nil {
		return fmt.Errorf("%w: unmarshal EventEnvelope: %w", domain.ErrInvalidArgument, err)
	}

	var evt useradminv1.UserGdprErasureCompletedEvent
	if env.GetPayload() == nil {
		return fmt.Errorf("%w: missing EventEnvelope payload", domain.ErrInvalidArgument)
	}
	if err := env.GetPayload().UnmarshalTo(&evt); err != nil {
		return fmt.Errorf("%w: unmarshal UserGdprErasureCompletedEvent: %w", domain.ErrInvalidArgument, err)
	}

	requestID, err := uuid.ParseNonNil(evt.GetRequestId().GetValue())
	if err != nil {
		return fmt.Errorf("%w: invalid gdpr request_id: %w", domain.ErrInvalidArgument, err)
	}
	userID, err := uuid.ParseNonNil(evt.GetUserId().GetValue())
	if err != nil {
		return fmt.Errorf("%w: invalid gdpr user_id: %w", domain.ErrInvalidArgument, err)
	}
	erasedUserID, err := uuid.UserIDFromUUID(userID)
	if err != nil {
		return fmt.Errorf("%w: invalid gdpr user_id: %w", domain.ErrInvalidArgument, err)
	}

	corrID, corrErr := uuid.ParseCorrelationID(env.GetCorrelationId().GetValue())
	if corrErr != nil {
		freshCorr, freshErr := uuid.NewCorrelationID()
		if freshErr != nil {
			return fmt.Errorf("generate fallback correlation_id: %w", freshErr)
		}
		corrID = freshCorr
	}

	now := c.clock.Now().UTC()
	res, err := c.store.ApplyUserErasure(ctx, erasedUserID, func(er domain.ErasureResult) (domain.OutboxEvent, error) {
		return BuildUserErasureRedactedOutboxEvent(requestID, erasedUserID, er, now, c.serviceVersion, corrID)
	})
	if err != nil {
		return err
	}
	if c.outbox != nil {
		c.outbox.Notify()
	}

	if err := c.ackClient.RecordErasureAck(ctx, requestID, userID, c.serviceVersion, corrID); err != nil {
		return err
	}

	if c.ackCounter != nil {
		c.ackCounter.Add(ctx, 1)
	}
	c.logger.InfoContext(ctx, "processed gdpr erasure completion and sent Art. 19 ack",
		slog.String("gdpr_request_id", requestID.String()),
		slog.String("erased_user_id", userID.String()),
		slog.Int("redacted_messages", int(res.RedactedMessageCount)),
		slog.Int("deleted_preferences", int(res.DeletedPreferenceCount)),
		slog.Int("deleted_blocks", int(res.DeletedBlockCount)),
		slog.Int("deleted_read_markers", int(res.DeletedReadMarkerCount)),
	)
	return nil
}
