// SPDX-License-Identifier: BSD-3-Clause

package outbox_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/outbox"
)

type memoryBatchStore struct {
	mu      sync.Mutex
	pending []domain.OutboxEvent
}

func (m *memoryBatchStore) add(ev domain.OutboxEvent) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pending = append(m.pending, ev)
}

func (m *memoryBatchStore) remaining() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.pending)
}

func (m *memoryBatchStore) RelayBatch(ctx context.Context, limit int, publishFn func(ctx context.Context, event domain.OutboxEvent) error) (int, error) {
	m.mu.Lock()
	batchSize := min(limit, len(m.pending))
	batch := make([]domain.OutboxEvent, batchSize)
	copy(batch, m.pending[:batchSize])
	m.mu.Unlock()

	published := 0
	var pubErr error
	for _, ev := range batch {
		if err := publishFn(ctx, ev); err != nil {
			pubErr = err
			break
		}
		published++
	}

	if published > 0 {
		m.mu.Lock()
		m.pending = m.pending[published:]
		m.mu.Unlock()
	}
	return published, pubErr
}

type recordingPublisher struct {
	mu      sync.Mutex
	events  []domain.OutboxEvent
	failErr error
}

func (p *recordingPublisher) Publish(_ context.Context, event domain.OutboxEvent) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failErr != nil {
		return p.failErr
	}
	p.events = append(p.events, event)
	return nil
}

func (p *recordingPublisher) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.events)
}

func TestRelayNotifyFlushAndShutdownDrain(t *testing.T) {
	t.Parallel()

	store := &memoryBatchStore{}
	pub := &recordingPublisher{}

	cfg := svccfg.OutboxConfig{
		PollInterval:   25 * time.Millisecond,
		BatchSize:      10,
		PublishTimeout: time.Second,
		StreamName:     outbox.DefaultGovernanceStreamName,
	}
	relay, err := outbox.NewRelay(store, pub, cfg, nil, nil)
	if err != nil {
		t.Fatalf("NewRelay() error: %v", err)
	}

	id1, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7() error: %v", err)
	}
	store.add(domain.OutboxEvent{
		ID:      id1,
		Subject: "user.registered",
		Payload: []byte("pb-bytes-1"),
	})

	if startErr := relay.Start(context.Background()); startErr != nil {
		t.Fatalf("Start() error: %v", startErr)
	}
	relay.Notify()

	deadline := time.Now().Add(2 * time.Second)
	for pub.count() < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if pub.count() != 1 {
		t.Fatalf("published count = %d, want 1", pub.count())
	}

	// Enqueue one more event right before Shutdown to verify final SIGTERM drain.
	id2, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7() error: %v", err)
	}
	store.add(domain.OutboxEvent{
		ID:      id2,
		Subject: "group.started",
		Payload: []byte("pb-bytes-2"),
	})

	shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := relay.Shutdown(shutCtx); err != nil {
		t.Fatalf("Shutdown() error: %v", err)
	}
	if pub.count() != 2 || store.remaining() != 0 {
		t.Fatalf("after Shutdown: published=%d remaining=%d, want 2 and 0", pub.count(), store.remaining())
	}
}

func TestRelayFlushOncePropagatesPublishError(t *testing.T) {
	t.Parallel()

	store := &memoryBatchStore{}
	wantErr := errors.New("nats unavailable")
	pub := &recordingPublisher{failErr: wantErr}

	id, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7() error: %v", err)
	}
	store.add(domain.OutboxEvent{ID: id, Subject: "user.banned", Payload: []byte("payload")})

	relay, err := outbox.NewRelay(store, pub, svccfg.OutboxConfig{
		PollInterval:   time.Second,
		BatchSize:      5,
		PublishTimeout: time.Second,
		StreamName:     outbox.DefaultGovernanceStreamName,
	}, nil, nil)
	if err != nil {
		t.Fatalf("NewRelay() error: %v", err)
	}

	count, err := relay.FlushOnce(context.Background())
	if !errors.Is(err, wantErr) || count != 0 || store.remaining() != 1 {
		t.Fatalf("FlushOnce() = (%d, %v), remaining=%d; want 0, %v, 1", count, err, store.remaining(), wantErr)
	}
}
