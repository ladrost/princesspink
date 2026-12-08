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
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

// BatchStore is the narrow consumer-side interface implemented by
// [repository.OutboxStore] to claim, decrypt, and mark published outbox batches.
type BatchStore interface {
	RelayBatch(ctx context.Context, limit int, publishFn func(ctx context.Context, event domain.OutboxEvent) error) (int, error)
}

// Publisher transmits a decrypted [domain.OutboxEvent] to NATS JetStream.
type Publisher interface {
	Publish(ctx context.Context, event domain.OutboxEvent) error
}

// Relay continuously drains pending user_admin.outbox_events rows onto NATS
// JetStream and supports clean SIGTERM shutdown with in-flight batch drain
// (ADR-0005, ADR-0018, ADR-0024).
type Relay struct {
	store     BatchStore
	publisher Publisher
	cfg       svccfg.OutboxConfig
	logger    *slog.Logger

	publishedCounter metric.Int64Counter
	errorCounter     metric.Int64Counter

	wakeCh chan struct{}

	mu      sync.Mutex
	started bool
	cancel  context.CancelFunc
	doneCh  chan struct{}
}

// NewRelay constructs an outbox [Relay] polling store and publishing via
// publisher using low-cardinality OpenTelemetry metrics when rt is non-nil.
func NewRelay(
	store BatchStore,
	publisher Publisher,
	cfg svccfg.OutboxConfig,
	logger *slog.Logger,
	rt *telemetry.Runtime,
) (*Relay, error) {
	if store == nil {
		return nil, fmt.Errorf("%w: outbox store is nil", domain.ErrInvalidArgument)
	}
	if publisher == nil {
		return nil, fmt.Errorf("%w: outbox publisher is nil", domain.ErrInvalidArgument)
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate outbox config: %w", err)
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

	if rt != nil {
		meter := rt.MeterProvider().Meter("github.com/ladrost/princesspink/services/user-admin/internal/outbox")
		pubCounter, err := meter.Int64Counter(
			"princesspink_useradmin_outbox_published_events",
			metric.WithDescription("Total transactional outbox events successfully relayed to NATS JetStream."),
		)
		if err != nil {
			return nil, fmt.Errorf("create outbox published counter: %w", err)
		}
		errCounter, err := meter.Int64Counter(
			"princesspink_useradmin_outbox_relay_errors",
			metric.WithDescription("Total transactional outbox relay batch errors."),
		)
		if err != nil {
			return nil, fmt.Errorf("create outbox error counter: %w", err)
		}
		relay.publishedCounter = pubCounter
		relay.errorCounter = errCounter
	}

	return relay, nil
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
	doneCh := make(chan struct{})
	r.started = true
	r.cancel = cancel
	r.doneCh = doneCh

	go func() {
		defer close(doneCh)
		r.loop(runCtx)
	}()
	return nil
}

// Notify wakes the background polling loop immediately so newly committed
// outbox rows are relayed without waiting for the next poll tick.
func (r *Relay) Notify() {
	select {
	case r.wakeCh <- struct{}{}:
	default:
	}
}

// FlushOnce claims and publishes up to cfg.BatchSize pending outbox events
// immediately, returning the number of rows acknowledged and marked published.
func (r *Relay) FlushOnce(ctx context.Context) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	count, err := r.store.RelayBatch(ctx, r.cfg.BatchSize, func(batchCtx context.Context, event domain.OutboxEvent) error {
		pubCtx, cancel := context.WithTimeout(batchCtx, r.cfg.PublishTimeout)
		defer cancel()
		return r.publisher.Publish(pubCtx, event)
	})

	if count > 0 && r.publishedCounter != nil {
		r.publishedCounter.Add(ctx, int64(count))
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		if r.errorCounter != nil {
			r.errorCounter.Add(ctx, 1)
		}
		return count, err
	}
	return count, err
}

// Shutdown stops the polling loop, attempts a final bounded best-effort flush
// using shutdownCtx so pending events are not stranded during Eco Modus
// scale-to-zero, and waits for the worker goroutine to exit cleanly (ADR-0018).
func (r *Relay) Shutdown(shutdownCtx context.Context) error {
	if shutdownCtx == nil {
		shutdownCtx = context.Background()
	}

	r.mu.Lock()
	if !r.started {
		r.mu.Unlock()
		return nil
	}
	cancel := r.cancel
	doneCh := r.doneCh
	r.started = false
	r.cancel = nil
	r.doneCh = nil
	r.mu.Unlock()

	cancel()

	select {
	case <-doneCh:
	case <-shutdownCtx.Done():
		return fmt.Errorf("wait for outbox relay stop: %w", shutdownCtx.Err())
	}

	// Drain any remaining pending outbox rows within the graceful shutdown budget.
	for {
		count, err := r.FlushOnce(shutdownCtx)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return fmt.Errorf("final outbox drain: %w", err)
			}
			r.logger.WarnContext(shutdownCtx, "final outbox drain encountered error", slog.String("error", err.Error()))
			return err
		}
		if count < r.cfg.BatchSize {
			return nil
		}
	}
}

func (r *Relay) loop(ctx context.Context) {
	ticker := time.NewTicker(r.cfg.PollInterval)
	defer ticker.Stop()

	for {
		r.drainUntilQuiet(ctx)

		select {
		case <-ctx.Done():
			return
		case <-r.wakeCh:
		case <-ticker.C:
		}
	}
}

func (r *Relay) drainUntilQuiet(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		count, err := r.FlushOnce(ctx)
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				r.logger.ErrorContext(ctx, "outbox relay batch failed",
					slog.Int("published_before_error", count),
					slog.String("error", err.Error()),
				)
			}
			return
		}
		if count < r.cfg.BatchSize {
			return
		}
	}
}
