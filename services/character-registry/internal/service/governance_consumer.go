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

const (
	subjectGroupArchived                = "group.archived"
	subjectUserBanned                   = "user.banned"
	subjectUserGDPRProcessingRestricted = "user.gdpr.processing_restricted"
)

// GovernanceEventConsumer runs a durable JetStream pull consumer
// (`DeliverAll`, `AckExplicit`) on USERS_GOVERNANCE reconciling `group.archived`
// (idempotently sealing IN_GROUP transfers permanently non-reversible) and
// `user.banned` / `user.gdpr.processing_restricted` (canceling open PENDING
// transfers with USER_INACTIVE).
type GovernanceEventConsumer struct {
	js             jetstream.JetStream
	store          RegistryStore
	outbox         OutboxNotifier
	clock          Clock
	logger         *slog.Logger
	telemetry      *telemetry.Runtime
	eventCounter   metric.Int64Counter
	errorCounter   metric.Int64Counter
	consumeCtx     jetstream.ConsumeContext
	stopWatch      func() bool
	runCancel      context.CancelFunc
	serviceVersion string
	cfg            svccfg.GovernanceConsumerConfig
	mu             sync.Mutex
}

// NewGovernanceEventConsumer constructs a [GovernanceEventConsumer].
func NewGovernanceEventConsumer(
	js jetstream.JetStream,
	store RegistryStore,
	outbox OutboxNotifier,
	cfg svccfg.GovernanceConsumerConfig,
	serviceVersion string,
	logger *slog.Logger,
	rt *telemetry.Runtime,
) (*GovernanceEventConsumer, error) {
	if js == nil {
		return nil, fmt.Errorf("%w: jetstream handle is nil", domain.ErrInvalidArgument)
	}
	if store == nil {
		return nil, fmt.Errorf("%w: registry store is nil", domain.ErrInvalidArgument)
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate governance consumer config: %w", err)
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if serviceVersion == "" {
		serviceVersion = "0.1.0"
	}

	c := &GovernanceEventConsumer{
		js:             js,
		store:          store,
		outbox:         outbox,
		clock:          systemClock{},
		cfg:            cfg,
		serviceVersion: serviceVersion,
		logger:         logger,
		telemetry:      rt,
	}

	if rt != nil {
		meter := rt.MeterProvider().Meter("github.com/ladrost/princesspink/services/character-registry/internal/service")
		evtCtr, err := meter.Int64Counter(
			"princesspink_character_registry_governance_events",
			metric.WithDescription("Total USERS_GOVERNANCE group.archived / user restriction reconciliation events processed."),
		)
		if err != nil {
			return nil, fmt.Errorf("create governance event counter: %w", err)
		}
		errCtr, err := meter.Int64Counter(
			"princesspink_character_registry_governance_errors",
			metric.WithDescription("Total USERS_GOVERNANCE consumer processing errors in character-registry."),
		)
		if err != nil {
			return nil, fmt.Errorf("create governance error counter: %w", err)
		}
		c.eventCounter = evtCtr
		c.errorCounter = errCtr
	}
	return c, nil
}

// Start creates or attaches the durable multi-subject pull consumer and begins
// reconciling governance events cleanly.
func (c *GovernanceEventConsumer) Start(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.consumeCtx != nil {
		return fmt.Errorf("%w: governance consumer is already running", domain.ErrFailedPrecondition)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	stream, err := c.js.Stream(ctx, c.cfg.StreamName)
	if err != nil {
		return fmt.Errorf("lookup stream %q for governance consumer: %w", c.cfg.StreamName, err)
	}
	cons, err := stream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{
		Durable: c.cfg.ConsumerName,
		FilterSubjects: []string{
			subjectGroupArchived,
			subjectUserBanned,
			subjectUserGDPRProcessingRestricted,
		},
		AckPolicy:     jetstream.AckExplicitPolicy,
		DeliverPolicy: jetstream.DeliverAllPolicy,
		AckWait:       30 * time.Second,
		MaxDeliver:    -1,
	})
	if err != nil {
		return fmt.Errorf("ensure durable governance consumer %q: %w", c.cfg.ConsumerName, err)
	}

	runCtx, runCancel := context.WithCancel(context.WithoutCancel(ctx))
	handler := natstel.WrapHandler(func(msgCtx context.Context, raw *nats.Msg) error {
		return c.processEnvelopeBytes(msgCtx, raw.Subject, raw.Data)
	}, natstel.WithRuntime(c.telemetry))

	cc, err := cons.Consume(
		func(msg jetstream.Msg) {
			msgCtx := natslog.ExtractContext(runCtx, msg.Headers())
			rawMsg := &nats.Msg{
				Subject: msg.Subject(),
				Header:  msg.Headers(),
				Data:    msg.Data(),
			}
			procErr := handler(msgCtx, rawMsg)
			c.settleMessage(msgCtx, msg, procErr)
		},
		jetstream.PullMaxMessages(c.cfg.BatchSize),
		jetstream.ConsumeErrHandler(func(_ jetstream.ConsumeContext, err error) {
			if err != nil && !errors.Is(err, context.Canceled) {
				c.logger.WarnContext(runCtx, "governance consumer error", slog.String("error", err.Error()))
			}
		}),
	)
	if err != nil {
		runCancel()
		return fmt.Errorf("start jetstream consume for governance consumer %q: %w", c.cfg.ConsumerName, err)
	}

	c.consumeCtx = cc
	c.runCancel = runCancel
	c.stopWatch = context.AfterFunc(ctx, cc.Drain)
	return nil
}

// Shutdown drains in-flight messages and stops the governance consumer cleanly.
func (c *GovernanceEventConsumer) Shutdown(shutdownCtx context.Context) error {
	c.mu.Lock()
	cc := c.consumeCtx
	stopWatch := c.stopWatch
	runCancel := c.runCancel
	c.consumeCtx = nil
	c.stopWatch = nil
	c.runCancel = nil
	c.mu.Unlock()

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
		return fmt.Errorf("wait for governance consumer stop: %w", shutdownCtx.Err())
	}
}

func (c *GovernanceEventConsumer) settleMessage(ctx context.Context, msg jetstream.Msg, procErr error) {
	if procErr == nil {
		if ackErr := msg.Ack(); ackErr != nil {
			c.logger.WarnContext(ctx, "governance message ack failed", slog.String("error", ackErr.Error()))
		}
		return
	}
	if c.errorCounter != nil {
		c.errorCounter.Add(ctx, 1)
	}
	if errors.Is(procErr, domain.ErrInvalidArgument) {
		c.logger.ErrorContext(ctx, "terminating malformed governance message", slog.String("error", procErr.Error()))
		if termErr := msg.Term(); termErr != nil {
			c.logger.WarnContext(ctx, "governance message term failed", slog.String("error", termErr.Error()))
		}
		return
	}
	c.logger.WarnContext(ctx, "retrying transient governance processing error", slog.String("error", procErr.Error()))
	if nakErr := msg.Nak(); nakErr != nil {
		c.logger.WarnContext(ctx, "governance message nak failed", slog.String("error", nakErr.Error()))
	}
}

func (c *GovernanceEventConsumer) processEnvelopeBytes(ctx context.Context, subject string, envelopeBytes []byte) error {
	if len(envelopeBytes) == 0 {
		return fmt.Errorf("%w: empty governance envelope", domain.ErrInvalidArgument)
	}
	var envelope commonv1.EventEnvelope
	if err := proto.Unmarshal(envelopeBytes, &envelope); err != nil {
		return fmt.Errorf("%w: unmarshal EventEnvelope: %w", domain.ErrInvalidArgument, err)
	}
	if envelope.GetPayload() == nil {
		return fmt.Errorf("%w: missing EventEnvelope payload", domain.ErrInvalidArgument)
	}

	effectiveSubject := envelope.GetSubject()
	if effectiveSubject == "" {
		effectiveSubject = subject
	}
	corrID, err := resolveEventCorrelationID(envelope.GetCorrelationId().GetValue())
	if err != nil {
		return err
	}
	now := c.clock.Now().UTC()

	switch effectiveSubject {
	case subjectGroupArchived:
		var evt useradminv1.GroupArchivedEvent
		if unmErr := envelope.GetPayload().UnmarshalTo(&evt); unmErr != nil {
			return fmt.Errorf("%w: unmarshal GroupArchivedEvent: %w", domain.ErrInvalidArgument, unmErr)
		}
		gid, gErr := uuid.ParseNonNil(evt.GetGroupId().GetValue())
		if gErr != nil {
			return fmt.Errorf("%w: invalid group.archived group_id: %w", domain.ErrInvalidArgument, gErr)
		}
		archivedAt := now
		if evt.GetArchivedAt() != nil && evt.GetArchivedAt().IsValid() {
			archivedAt = evt.GetArchivedAt().AsTime().UTC()
		}
		// TODO(#P2-21): Reconcile active reappearance pregnancies on Group archival once sim-gestation attaches.
		res, sealErr := c.store.SealGroupTransfersIrreversible(ctx, buildSealGroupTransfersParams(ctx, gid, archivedAt, c.serviceVersion, corrID))
		if sealErr != nil {
			return sealErr
		}
		if (res.SealedTransferCount > 0 || res.CancelledPendingCount > 0) && c.outbox != nil {
			c.outbox.Notify()
		}

	case subjectUserBanned:
		var evt useradminv1.UserBannedEvent
		if unmErr := envelope.GetPayload().UnmarshalTo(&evt); unmErr != nil {
			return fmt.Errorf("%w: unmarshal UserBannedEvent: %w", domain.ErrInvalidArgument, unmErr)
		}
		uid, uErr := uuid.ParseNonNil(evt.GetUserId().GetValue())
		if uErr != nil {
			return fmt.Errorf("%w: invalid user.banned user_id: %w", domain.ErrInvalidArgument, uErr)
		}
		if cntErr := c.cancelInactiveUserTransfers(ctx, uid, now, corrID); cntErr != nil {
			return cntErr
		}

	case subjectUserGDPRProcessingRestricted:
		var evt useradminv1.UserGdprProcessingRestrictedEvent
		if unmErr := envelope.GetPayload().UnmarshalTo(&evt); unmErr != nil {
			return fmt.Errorf("%w: unmarshal UserGdprProcessingRestrictedEvent: %w", domain.ErrInvalidArgument, unmErr)
		}
		uid, uErr := uuid.ParseNonNil(evt.GetUserId().GetValue())
		if uErr != nil {
			return fmt.Errorf("%w: invalid user.gdpr.processing_restricted user_id: %w", domain.ErrInvalidArgument, uErr)
		}
		if cntErr := c.cancelInactiveUserTransfers(ctx, uid, now, corrID); cntErr != nil {
			return cntErr
		}

	default:
		return nil
	}

	if c.eventCounter != nil {
		c.eventCounter.Add(ctx, 1)
	}
	return nil
}

func (c *GovernanceEventConsumer) cancelInactiveUserTransfers(
	ctx context.Context,
	userID uuid.UUID,
	now time.Time,
	corrID uuid.CorrelationID,
) error {
	count, err := c.store.CancelPendingTransfersForUser(ctx, userID, c.serviceVersion, func(t domain.CharacterTransfer) (*domain.OutboxEvent, error) {
		return buildTransferClosedOutboxEvent(ctx, t, now, corrID, c.serviceVersion)
	})
	if err != nil {
		return err
	}
	if count > 0 && c.outbox != nil {
		c.outbox.Notify()
	}
	return nil
}

func buildSealGroupTransfersParams(
	ctx context.Context,
	groupID uuid.UUID,
	archivedAt time.Time,
	serviceVersion string,
	corrID uuid.CorrelationID,
) repository.SealGroupTransfersParams {
	return repository.SealGroupTransfersParams{
		GroupID:        groupID,
		ArchivedAt:     archivedAt,
		ServiceVersion: serviceVersion,
		CancelledEventBuilder: func(t domain.CharacterTransfer) (*domain.OutboxEvent, error) {
			return buildTransferClosedOutboxEvent(ctx, t, archivedAt, corrID, serviceVersion)
		},
		SealedEventBuilder: func(gid uuid.UUID, sealedCount, cancelledCount int32, sealedAt time.Time) (*domain.OutboxEvent, error) {
			return buildTransferSealedIrreversibleOutboxEvent(ctx, gid, sealedCount, cancelledCount, sealedAt, corrID, serviceVersion)
		},
	}
}
