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
	svccfg "github.com/ladrost/princesspink/services/chat-world-registry/internal/config"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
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
// chat-world-registry onto NATS JetStream stream CHAT_WORLD and supports clean
// SIGTERM shutdown with in-flight batch drain.
type Relay struct {
	store            BatchStore
	publisher        Publisher
	logger           *slog.Logger
	publishedCounter metric.Int64Counter
	errorCounter     metric.Int64Counter
	wakeCh           chan struct{}
	cancel           context.CancelFunc
	wg               sync.WaitGroup
	cfg              svccfg.OutboxConfig
	mu               sync.Mutex
	started          bool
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
	if err := validateRelayArgs(store, publisher, cfg); err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	relay := &Relay{
		store:     store,
		publisher: publisher,
		cfg:       cfg,
		logger:    logger,
		wakeCh:    make(chan struct{}, 1),
	}
	if err := relay.initMetrics(rt); err != nil {
		return nil, err
	}
	return relay, nil
}

func validateRelayArgs(store BatchStore, publisher Publisher, cfg svccfg.OutboxConfig) error {
	switch {
	case store == nil:
		return fmt.Errorf("%w: outbox store is nil", domain.ErrInvalidArgument)
	case publisher == nil:
		return fmt.Errorf("%w: outbox publisher is nil", domain.ErrInvalidArgument)
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("validate outbox config: %w", err)
	}
	return nil
}

func (r *Relay) initMetrics(rt *telemetry.Runtime) error {
	if rt == nil {
		return nil
	}
	meter := rt.MeterProvider().Meter("github.com/ladrost/princesspink/services/chat-world-registry/internal/outbox")
	pubCounter, err := meter.Int64Counter(
		"princesspink_chat_world_registry_outbox_published_events",
		metric.WithDescription("Total transactional outbox events successfully relayed to NATS JetStream CHAT_WORLD."),
	)
	if err != nil {
		return fmt.Errorf("create outbox published counter: %w", err)
	}
	errCounter, err := meter.Int64Counter(
		"princesspink_chat_world_registry_outbox_relay_errors",
		metric.WithDescription("Total transactional outbox relay batch errors."),
	)
	if err != nil {
		return fmt.Errorf("create outbox error counter: %w", err)
	}
	r.publishedCounter = pubCounter
	r.errorCounter = errCounter
	return nil
}

// Start launches the background polling goroutine tied to a derived cancellable
// context. Call [Relay.Shutdown] on SIGTERM to drain the active batch cleanly.
func (r *Relay) Start(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.started {
		return fmt.Errorf("%w: outbox relay is already running", domain.ErrFailedPrecondition)
	}

	runCtx, cancel := context.WithCancel(ctx)
	r.started = true
	r.cancel = cancel
	r.wg.Go(func() {
		r.loop(runCtx)
	})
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
	r.recordFlushMetrics(ctx, count, err)
	return count, err
}

func (r *Relay) publishWithDeadline(ctx context.Context, event domain.OutboxEvent) error {
	pubCtx, cancel := context.WithTimeout(ctx, r.cfg.PublishTimeout)
	defer cancel()
	return r.publisher.Publish(pubCtx, event)
}

func (r *Relay) recordFlushMetrics(ctx context.Context, count int, err error) {
	if count > 0 && r.publishedCounter != nil {
		r.publishedCounter.Add(ctx, int64(count))
	}
	if err != nil && !errors.Is(err, context.Canceled) && r.errorCounter != nil {
		r.errorCounter.Add(ctx, 1)
	}
}

// Shutdown stops the polling loop, attempts a bounded best-effort flush using
// shutdownCtx, and waits for the worker goroutine to exit cleanly.
func (r *Relay) Shutdown(shutdownCtx context.Context) error {
	if shutdownCtx == nil {
		shutdownCtx = context.Background()
	}
	if !r.stopWorker() {
		return nil
	}
	if err := waitWithContext(shutdownCtx, &r.wg); err != nil {
		return fmt.Errorf("wait for outbox relay stop: %w", err)
	}
	if err := r.drainBatches(shutdownCtx); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("final outbox drain: %w", err)
		}
		r.logger.WarnContext(shutdownCtx, "final outbox drain encountered error", slog.String("error", err.Error()))
		return err
	}
	return nil
}

func (r *Relay) stopWorker() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.started {
		return false
	}
	cancel := r.cancel
	r.started = false
	r.cancel = nil
	cancel()
	return true
}

func waitWithContext(ctx context.Context, wg *sync.WaitGroup) error {
	done := make(chan struct{})
	go func() {
		defer close(done)
		wg.Wait()
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *Relay) loop(ctx context.Context) {
	ticker := time.NewTicker(r.cfg.PollInterval)
	defer ticker.Stop()

	for {
		if err := r.drainBatches(ctx); err != nil && !errors.Is(err, context.Canceled) {
			r.logger.WarnContext(ctx, "outbox relay batch failed", slog.String("error", err.Error()))
		}

		select {
		case <-ctx.Done():
			return
		case <-r.wakeCh:
		case <-ticker.C:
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
