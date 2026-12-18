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
	if store == nil || publisher == nil {
		return nil, fmt.Errorf("%w: outbox store and publisher must not be nil", domain.ErrInvalidArgument)
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate outbox config: %w", err)
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	pubCounter, errCounter, err := newRelayCounters(rt)
	if err != nil {
		return nil, err
	}

	return &Relay{
		store:            store,
		publisher:        publisher,
		logger:           logger,
		publishedCounter: pubCounter,
		errorCounter:     errCounter,
		wakeCh:           make(chan struct{}, 1),
		cfg:              cfg,
	}, nil
}

func newRelayCounters(rt *telemetry.Runtime) (metric.Int64Counter, metric.Int64Counter, error) {
	if rt == nil {
		return nil, nil, nil
	}
	meter := rt.MeterProvider().Meter("github.com/ladrost/princesspink/services/chat-world-registry/internal/outbox")
	pub, err := meter.Int64Counter(
		"princesspink_chat_world_registry_outbox_published_events",
		metric.WithDescription("Total transactional outbox events successfully relayed to NATS JetStream CHAT_WORLD."),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("create outbox published counter: %w", err)
	}
	errs, err := meter.Int64Counter(
		"princesspink_chat_world_registry_outbox_relay_errors",
		metric.WithDescription("Total transactional outbox relay batch errors."),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("create outbox error counter: %w", err)
	}
	return pub, errs, nil
}

// Start launches the background polling goroutine tied to a derived cancellable
// context. Call [Relay.Shutdown] on SIGTERM to drain the active batch cleanly.
func (r *Relay) Start(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel != nil {
		return fmt.Errorf("%w: outbox relay is already running", domain.ErrFailedPrecondition)
	}

	runCtx, cancel := context.WithCancel(ctx)
	r.cancel = cancel
	r.wg.Go(func() {
		r.pollForever(runCtx)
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
	count, err := r.store.RelayBatch(ctx, r.cfg.BatchSize, r.publishSingle)
	r.observeFlush(ctx, count, err)
	return count, err
}

func (r *Relay) publishSingle(ctx context.Context, ev domain.OutboxEvent) error {
	pubCtx, cancel := context.WithTimeout(ctx, r.cfg.PublishTimeout)
	defer cancel()
	return r.publisher.Publish(pubCtx, ev)
}

func (r *Relay) observeFlush(ctx context.Context, count int, err error) {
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
	r.mu.Lock()
	cancel := r.cancel
	r.cancel = nil
	r.mu.Unlock()
	if cancel == nil {
		return nil
	}
	cancel()

	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		r.wg.Wait()
	}()
	select {
	case <-stopped:
	case <-shutdownCtx.Done():
		return fmt.Errorf("wait for outbox relay stop: %w", shutdownCtx.Err())
	}

	drainErr := r.drainPending(shutdownCtx)
	if drainErr == nil {
		return nil
	}
	if errors.Is(drainErr, context.Canceled) || errors.Is(drainErr, context.DeadlineExceeded) {
		return fmt.Errorf("final outbox drain: %w", drainErr)
	}
	r.logger.WarnContext(shutdownCtx, "final outbox drain encountered error", slog.String("error", drainErr.Error()))
	return drainErr
}

func (r *Relay) pollForever(ctx context.Context) {
	timer := time.NewTimer(r.cfg.PollInterval)
	defer timer.Stop()

	for {
		if err := r.drainPending(ctx); err != nil && !errors.Is(err, context.Canceled) {
			r.logger.WarnContext(ctx, "outbox relay batch failed", slog.String("error", err.Error()))
		}
		if !r.awaitNextPoll(ctx, timer) {
			return
		}
	}
}

func (r *Relay) awaitNextPoll(ctx context.Context, timer *time.Timer) bool {
	select {
	case <-ctx.Done():
		return false
	case <-r.wakeCh:
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(r.cfg.PollInterval)
		return true
	case <-timer.C:
		timer.Reset(r.cfg.PollInterval)
		return true
	}
}

func (r *Relay) drainPending(ctx context.Context) error {
	for ctx.Err() == nil {
		n, err := r.FlushOnce(ctx)
		if err != nil {
			return err
		}
		if n < r.cfg.BatchSize {
			return nil
		}
	}
	return ctx.Err()
}
