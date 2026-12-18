// SPDX-License-Identifier: BSD-3-Clause

package outbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"go.opentelemetry.io/otel/metric"

	"github.com/ladrost/princesspink/libs/telemetry"
	svccfg "github.com/ladrost/princesspink/services/chat-service/internal/config"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
)

// BatchStore claims, decrypts, and marks published outbox batches.
type BatchStore interface {
	RelayBatch(ctx context.Context, limit int, publishFn func(ctx context.Context, event domain.OutboxEvent) error) (int, error)
}

// Publisher transmits a decrypted [domain.OutboxEvent] to NATS JetStream.
type Publisher interface {
	Publish(ctx context.Context, event domain.OutboxEvent) error
}

// Relay continuously drains pending chat.outbox_events rows owned by
// chat-service onto NATS JetStream and supports clean SIGTERM shutdown with
// in-flight batch drain.
type Relay struct {
	store     BatchStore
	publisher Publisher
	logger    *slog.Logger
	metrics   relayMetrics
	wakeCh    chan struct{}
	cancel    context.CancelFunc
	stoppedCh chan struct{}
	cfg       svccfg.OutboxConfig
	mu        sync.Mutex
}

type relayMetrics struct {
	published metric.Int64Counter
	errors    metric.Int64Counter
}

func newRelayMetrics(rt *telemetry.Runtime) (relayMetrics, error) {
	if rt == nil {
		return relayMetrics{}, nil
	}
	meter := rt.MeterProvider().Meter("github.com/ladrost/princesspink/services/chat-service/internal/outbox")
	pub, err := meter.Int64Counter(
		"princesspink_chat_service_outbox_published_events",
		metric.WithDescription("Total transactional outbox events successfully relayed to NATS JetStream."),
	)
	if err != nil {
		return relayMetrics{}, fmt.Errorf("create outbox published counter: %w", err)
	}
	errs, err := meter.Int64Counter(
		"princesspink_chat_service_outbox_relay_errors",
		metric.WithDescription("Total transactional outbox relay batch errors."),
	)
	if err != nil {
		return relayMetrics{}, fmt.Errorf("create outbox error counter: %w", err)
	}
	return relayMetrics{published: pub, errors: errs}, nil
}

func (m relayMetrics) record(ctx context.Context, count int, err error) {
	if count > 0 && m.published != nil {
		m.published.Add(ctx, int64(count))
	}
	if err != nil && !errors.Is(err, context.Canceled) && m.errors != nil {
		m.errors.Add(ctx, 1)
	}
}

// NewRelay constructs an outbox [Relay] polling store and publishing via
// publisher with low-cardinality OpenTelemetry metrics when rt is non-nil.
func NewRelay(
	store BatchStore,
	publisher Publisher,
	cfg svccfg.OutboxConfig,
	logger *slog.Logger,
	rt *telemetry.Runtime,
) (*Relay, error) {
	if err := checkRelayDeps(store, publisher, cfg); err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	metrics, err := newRelayMetrics(rt)
	if err != nil {
		return nil, err
	}
	return &Relay{
		store:     store,
		publisher: publisher,
		logger:    logger,
		metrics:   metrics,
		wakeCh:    make(chan struct{}, 1),
		cfg:       cfg,
	}, nil
}

func checkRelayDeps(store BatchStore, publisher Publisher, cfg svccfg.OutboxConfig) error {
	if store == nil {
		return fmt.Errorf("%w: outbox store is nil", domain.ErrInvalidArgument)
	}
	if publisher == nil {
		return fmt.Errorf("%w: outbox publisher is nil", domain.ErrInvalidArgument)
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("validate outbox config: %w", err)
	}
	return nil
}

// Start launches the background polling goroutine tied to a derived cancellable
// context. Call [Relay.Shutdown] on SIGTERM to drain the active batch cleanly.
func (r *Relay) Start(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel != nil {
		return fmt.Errorf("%w: outbox relay is already running", domain.ErrFailedPrecondition)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	runCtx, cancel := context.WithCancel(ctx)
	stoppedCh := make(chan struct{})
	r.cancel = cancel
	r.stoppedCh = stoppedCh
	go r.runPollingLoop(runCtx, stoppedCh)
	return nil
}

// Notify wakes the background polling loop immediately after an outbox commit.
func (r *Relay) Notify() {
	if r == nil {
		return
	}
	select {
	case r.wakeCh <- struct{}{}:
	default:
	}
}

// FlushOnce claims and publishes up to cfg.BatchSize pending outbox events
// immediately, returning the count marked published.
func (r *Relay) FlushOnce(ctx context.Context) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	count, err := r.store.RelayBatch(ctx, r.cfg.BatchSize, r.publishWithDeadline)
	r.metrics.record(ctx, count, err)
	return count, err
}

func (r *Relay) publishWithDeadline(ctx context.Context, event domain.OutboxEvent) error {
	pubCtx, cancel := context.WithTimeout(ctx, r.cfg.PublishTimeout)
	defer cancel()
	return r.publisher.Publish(pubCtx, event)
}

// Shutdown stops the polling loop, attempts a bounded best-effort flush using
// shutdownCtx, and waits for the worker goroutine to exit cleanly.
func (r *Relay) Shutdown(shutdownCtx context.Context) error {
	cancel, stoppedCh, ok := r.detachWorker()
	if !ok {
		return nil
	}
	if shutdownCtx == nil {
		shutdownCtx = context.Background()
	}

	cancel()
	select {
	case <-stoppedCh:
	case <-shutdownCtx.Done():
		return fmt.Errorf("wait for outbox relay stop: %w", shutdownCtx.Err())
	}
	return r.finalFlush(shutdownCtx)
}

func (r *Relay) detachWorker() (context.CancelFunc, chan struct{}, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel == nil {
		return nil, nil, false
	}
	cancel := r.cancel
	stoppedCh := r.stoppedCh
	r.cancel = nil
	r.stoppedCh = nil
	return cancel, stoppedCh, true
}

func (r *Relay) finalFlush(ctx context.Context) error {
	err := r.drainBatches(ctx)
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("final outbox drain: %w", err)
	}
	r.logger.WarnContext(ctx, "final outbox drain encountered error", slog.String("error", err.Error()))
	return err
}

func (r *Relay) runPollingLoop(ctx context.Context, stoppedCh chan struct{}) {
	defer close(stoppedCh)

	timer := time.NewTimer(r.cfg.PollInterval)
	defer timer.Stop()

	for {
		if err := r.drainBatches(ctx); err != nil && !errors.Is(err, context.Canceled) {
			r.logger.WarnContext(ctx, "outbox relay batch failed", slog.String("error", err.Error()))
		}
		if ctx.Err() != nil {
			return
		}

		timer.Reset(r.cfg.PollInterval)
		select {
		case <-ctx.Done():
			return
		case <-r.wakeCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-timer.C:
		}
	}
}

func (r *Relay) drainBatches(ctx context.Context) error {
	for ctx.Err() == nil {
		count, err := r.FlushOnce(ctx)
		if err != nil {
			return err
		}
		if count < r.cfg.BatchSize {
			return nil
		}
	}
	return ctx.Err()
}
