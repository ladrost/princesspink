// SPDX-License-Identifier: BSD-3-Clause

package outbox_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/website-service/internal/config"
	"github.com/ladrost/princesspink/services/website-service/internal/domain"
	"github.com/ladrost/princesspink/services/website-service/internal/outbox"
)

type fakeBatchStore struct {
	mu      sync.Mutex
	pending []domain.OutboxEvent
	failErr error
}

func (f *fakeBatchStore) enqueue(ev domain.OutboxEvent) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pending = append(f.pending, ev)
}

func (f *fakeBatchStore) RelayBatch(ctx context.Context, limit int, publishFn func(ctx context.Context, event domain.OutboxEvent) error) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failErr != nil {
		return 0, f.failErr
	}
	if len(f.pending) == 0 {
		return 0, nil
	}
	n := min(limit, len(f.pending))
	published := 0
	for i := range n {
		if err := publishFn(ctx, f.pending[i]); err != nil {
			f.pending = f.pending[published:]
			return published, err
		}
		published++
	}
	f.pending = f.pending[published:]
	return published, nil
}

type fakePublisher struct {
	mu        sync.Mutex
	published []domain.OutboxEvent
	failFirst atomic.Bool
}

func (p *fakePublisher) Publish(_ context.Context, ev domain.OutboxEvent) error {
	if p.failFirst.Swap(false) {
		return errors.New("transient nats error")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.published = append(p.published, ev)
	return nil
}

func (p *fakePublisher) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.published)
}

func mustUUIDv7(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	return id
}

func TestRelayFlushAndGracefulShutdownDrain(t *testing.T) {
	t.Parallel()

	store := &fakeBatchStore{}
	pub := &fakePublisher{}
	pub.failFirst.Store(true)

	id1 := mustUUIDv7(t)
	id2 := mustUUIDv7(t)
	store.enqueue(domain.OutboxEvent{ID: id1, Subject: "website.page.published", Payload: []byte("p1")})
	store.enqueue(domain.OutboxEvent{ID: id2, Subject: "website.page.rolled_back", Payload: []byte("p2")})

	relay, err := outbox.NewRelay(
		store,
		pub,
		svccfg.OutboxConfig{
			PollInterval:   25 * time.Millisecond,
			BatchSize:      10,
			PublishTimeout: 2 * time.Second,
			StreamName:     svccfg.DefaultOutboxStreamName,
		},
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("NewRelay unexpected error: %v", err)
	}

	if err := relay.Start(t.Context()); err != nil {
		t.Fatalf("Relay.Start error: %v", err)
	}
	relay.Notify()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if pub.count() == 2 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if got := pub.count(); got != 2 {
		t.Fatalf("published event count = %d, want 2", got)
	}

	id3 := mustUUIDv7(t)
	store.enqueue(domain.OutboxEvent{ID: id3, Subject: "website.service_results.refreshed", Payload: []byte("p3")})

	shutCtx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := relay.Shutdown(shutCtx); err != nil {
		t.Fatalf("Relay.Shutdown unexpected error: %v", err)
	}
	if got := pub.count(); got != 3 {
		t.Fatalf("expected final drain on Shutdown to publish event 3, got count %d", got)
	}
}
