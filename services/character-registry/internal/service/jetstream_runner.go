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
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/telemetry/natstel"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
)

type jetStreamPullRunnerConfig struct {
	js           jetstream.JetStream
	streamName   string
	consumerName string
	subjects     []string
	batchSize    int
	label        string
	logger       *slog.Logger
	telemetry    *telemetry.Runtime
	errorCounter metric.Int64Counter
	handleFn     func(ctx context.Context, subject string, data []byte) error
}

type jetStreamPullRunner struct {
	cfg        jetStreamPullRunnerConfig
	mu         sync.Mutex
	consumeCtx jetstream.ConsumeContext
	stopWatch  func() bool
	runCancel  context.CancelFunc
}

func newJetStreamPullRunner(cfg jetStreamPullRunnerConfig) *jetStreamPullRunner {
	if cfg.logger == nil {
		cfg.logger = slog.New(slog.DiscardHandler)
	}
	return &jetStreamPullRunner{cfg: cfg}
}

func (r *jetStreamPullRunner) start(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.consumeCtx != nil {
		return fmt.Errorf("%w: %s consumer is already running", domain.ErrFailedPrecondition, r.cfg.label)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	cons, err := r.ensureDurableConsumer(ctx)
	if err != nil {
		return err
	}

	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	wrapped := natstel.WrapHandler(func(msgCtx context.Context, raw *nats.Msg) error {
		return r.cfg.handleFn(msgCtx, raw.Subject, raw.Data)
	}, natstel.WithRuntime(r.cfg.telemetry))

	cc, err := cons.Consume(
		func(msg jetstream.Msg) {
			r.dispatch(runCtx, wrapped, msg)
		},
		jetstream.PullMaxMessages(r.cfg.batchSize),
		jetstream.ConsumeErrHandler(func(_ jetstream.ConsumeContext, cErr error) {
			if cErr != nil && !errors.Is(cErr, context.Canceled) {
				r.cfg.logger.WarnContext(runCtx, r.cfg.label+" consume error", slog.String("error", cErr.Error()))
			}
		}),
	)
	if err != nil {
		cancel()
		return fmt.Errorf("start jetstream consume for %s consumer %q: %w", r.cfg.label, r.cfg.consumerName, err)
	}

	r.consumeCtx = cc
	r.runCancel = cancel
	r.stopWatch = context.AfterFunc(ctx, cc.Drain)
	return nil
}

func (r *jetStreamPullRunner) ensureDurableConsumer(ctx context.Context) (jetstream.Consumer, error) {
	stream, err := r.cfg.js.Stream(ctx, r.cfg.streamName)
	if err != nil {
		return nil, fmt.Errorf("lookup stream %q for %s consumer: %w", r.cfg.streamName, r.cfg.label, err)
	}

	cfg := jetstream.ConsumerConfig{
		Durable:       r.cfg.consumerName,
		AckPolicy:     jetstream.AckExplicitPolicy,
		DeliverPolicy: jetstream.DeliverAllPolicy,
		AckWait:       30 * time.Second,
		MaxDeliver:    -1,
	}
	if len(r.cfg.subjects) == 1 {
		cfg.FilterSubject = r.cfg.subjects[0]
	} else {
		cfg.FilterSubjects = r.cfg.subjects
	}

	cons, err := stream.CreateOrUpdateConsumer(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("ensure durable %s consumer %q: %w", r.cfg.label, r.cfg.consumerName, err)
	}
	return cons, nil
}

func (r *jetStreamPullRunner) shutdown(shutdownCtx context.Context) error {
	cc, stopWatch, cancel := r.takeConsumeState()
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
		cancel()
		return nil
	case <-shutdownCtx.Done():
		cc.Stop()
		cancel()
		return fmt.Errorf("wait for %s consumer stop: %w", r.cfg.label, shutdownCtx.Err())
	}
}

func (r *jetStreamPullRunner) takeConsumeState() (jetstream.ConsumeContext, func() bool, context.CancelFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cc := r.consumeCtx
	stopWatch := r.stopWatch
	cancel := r.runCancel
	r.consumeCtx = nil
	r.stopWatch = nil
	r.runCancel = nil
	return cc, stopWatch, cancel
}

func (r *jetStreamPullRunner) dispatch(
	baseCtx context.Context,
	handler func(context.Context, *nats.Msg) error,
	msg jetstream.Msg,
) {
	msgCtx := natslog.ExtractContext(baseCtx, msg.Headers())
	err := handler(msgCtx, &nats.Msg{
		Subject: msg.Subject(),
		Header:  msg.Headers(),
		Data:    msg.Data(),
	})
	r.settleMessage(msgCtx, msg, err)
}

func (r *jetStreamPullRunner) settleMessage(ctx context.Context, msg jetstream.Msg, procErr error) {
	if procErr == nil {
		if ackErr := msg.Ack(); ackErr != nil {
			r.cfg.logger.WarnContext(ctx, r.cfg.label+" message ack failed", slog.String("error", ackErr.Error()))
		}
		return
	}
	if r.cfg.errorCounter != nil {
		r.cfg.errorCounter.Add(ctx, 1)
	}
	if errors.Is(procErr, domain.ErrInvalidArgument) {
		r.cfg.logger.ErrorContext(ctx, "terminating malformed "+r.cfg.label+" message", slog.String("error", procErr.Error()))
		if termErr := msg.Term(); termErr != nil {
			r.cfg.logger.WarnContext(ctx, r.cfg.label+" message term failed", slog.String("error", termErr.Error()))
		}
		return
	}
	r.cfg.logger.WarnContext(ctx, "retrying transient "+r.cfg.label+" processing error", slog.String("error", procErr.Error()))
	if nakErr := msg.Nak(); nakErr != nil {
		r.cfg.logger.WarnContext(ctx, r.cfg.label+" message nak failed", slog.String("error", nakErr.Error()))
	}
}

func decodeEnvelopePayload[T any, PT interface {
	*T
	proto.Message
}](label string, raw []byte) (*T, uuid.CorrelationID, error) {
	envelope, corrID, err := unmarshalEventEnvelope(label, raw)
	if err != nil {
		return nil, uuid.CorrelationID{}, err
	}
	var payload T
	if unmErr := envelope.GetPayload().UnmarshalTo(PT(&payload)); unmErr != nil {
		return nil, uuid.CorrelationID{}, fmt.Errorf("%w: unmarshal %T: %w", domain.ErrInvalidArgument, &payload, unmErr)
	}
	return &payload, corrID, nil
}

func parseEnvelopeUUID(raw, fieldName string) (uuid.UUID, error) {
	parsed, err := uuid.ParseNonNil(raw)
	if err != nil {
		return uuid.Nil, fmt.Errorf("%w: invalid %s: %w", domain.ErrInvalidArgument, fieldName, err)
	}
	return parsed, nil
}

func unmarshalEventEnvelope(label string, raw []byte) (*commonv1.EventEnvelope, uuid.CorrelationID, error) {
	if len(raw) == 0 {
		return nil, uuid.CorrelationID{}, fmt.Errorf("%w: empty %s envelope", domain.ErrInvalidArgument, label)
	}
	var envelope commonv1.EventEnvelope
	if err := proto.Unmarshal(raw, &envelope); err != nil {
		return nil, uuid.CorrelationID{}, fmt.Errorf("%w: unmarshal EventEnvelope: %w", domain.ErrInvalidArgument, err)
	}
	if envelope.GetPayload() == nil {
		return nil, uuid.CorrelationID{}, fmt.Errorf("%w: missing EventEnvelope payload", domain.ErrInvalidArgument)
	}
	corrID, err := resolveEventCorrelationID(envelope.GetCorrelationId().GetValue())
	if err != nil {
		return nil, uuid.CorrelationID{}, err
	}
	return &envelope, corrID, nil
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
