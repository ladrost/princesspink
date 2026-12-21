// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/metric"

	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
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
	runner         *jetStreamPullRunner
	store          RegistryStore
	outbox         OutboxNotifier
	clock          Clock
	eventCounter   metric.Int64Counter
	serviceVersion string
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
	switch {
	case js == nil:
		return nil, fmt.Errorf("%w: jetstream handle is nil", domain.ErrInvalidArgument)
	case store == nil:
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
		store:          store,
		outbox:         outbox,
		clock:          systemClock{},
		serviceVersion: serviceVersion,
	}

	var errCounter metric.Int64Counter
	if rt != nil {
		meter := rt.MeterProvider().Meter("github.com/ladrost/princesspink/services/character-registry/internal/service")
		evtCtr, err := meter.Int64Counter(
			"princesspink_character_registry_governance_events",
			metric.WithDescription("Total USERS_GOVERNANCE group.archived / user restriction reconciliation events processed."),
		)
		if err != nil {
			return nil, fmt.Errorf("create governance event counter: %w", err)
		}
		errCounter, err = meter.Int64Counter(
			"princesspink_character_registry_governance_errors",
			metric.WithDescription("Total USERS_GOVERNANCE consumer processing errors in character-registry."),
		)
		if err != nil {
			return nil, fmt.Errorf("create governance error counter: %w", err)
		}
		c.eventCounter = evtCtr
	}

	c.runner = newJetStreamPullRunner(jetStreamPullRunnerConfig{
		js:           js,
		streamName:   cfg.StreamName,
		consumerName: cfg.ConsumerName,
		subjects: []string{
			subjectGroupArchived,
			subjectUserBanned,
			subjectUserGDPRProcessingRestricted,
		},
		batchSize:    cfg.BatchSize,
		label:        "governance",
		logger:       logger,
		telemetry:    rt,
		errorCounter: errCounter,
		handleFn:     c.processEnvelopeBytes,
	})
	return c, nil
}

// Start creates or attaches the durable multi-subject pull consumer and begins
// reconciling governance events cleanly.
func (c *GovernanceEventConsumer) Start(ctx context.Context) error {
	return c.runner.start(ctx)
}

// Shutdown drains in-flight messages and stops the governance consumer cleanly.
func (c *GovernanceEventConsumer) Shutdown(shutdownCtx context.Context) error {
	return c.runner.shutdown(shutdownCtx)
}

func (c *GovernanceEventConsumer) processEnvelopeBytes(ctx context.Context, subject string, envelopeBytes []byte) error {
	envelope, corrID, err := unmarshalEventEnvelope("governance", envelopeBytes)
	if err != nil {
		return err
	}

	effectiveSubject := envelope.GetSubject()
	if effectiveSubject == "" {
		effectiveSubject = subject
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
