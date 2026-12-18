// SPDX-License-Identifier: BSD-3-Clause

package outbox_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/chat-world-registry/internal/config"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/outbox"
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

func TestRelayFlushAndGracefulShutdownDrain(t *testing.T) {
	t.Parallel()

	store := &fakeBatchStore{}
	pub := &fakePublisher{}
	pub.failFirst.Store(true)

	store.enqueue(domain.OutboxEvent{ID: uuid.MustNew(), Subject: "chat.world_server.status_changed", Payload: []byte("p1")})
	store.enqueue(domain.OutboxEvent{ID: uuid.MustNew(), Subject: "chat.world_server.status_changed", Payload: []byte("p2")})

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
		t.Fatalf("NewRelay() error: %v", err)
	}

	if err := relay.Start(t.Context()); err != nil {
		t.Fatalf("Start() error: %v", err)
	}
	if err := relay.Start(t.Context()); !errors.Is(err, domain.ErrFailedPrecondition) {
		t.Fatalf("duplicate Start() err = %v, want ErrFailedPrecondition", err)
	}

	relay.Notify()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && pub.count() < 2 {
		time.Sleep(15 * time.Millisecond)
	}
	if got := pub.count(); got != 2 {
		t.Fatalf("published count = %d, want 2", got)
	}

	// Enqueue one more event right before Shutdown to verify final drain.
	store.enqueue(domain.OutboxEvent{ID: uuid.MustNew(), Subject: "chat.world_server.status_changed", Payload: []byte("p3")})
	shutCtx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := relay.Shutdown(shutCtx); err != nil {
		t.Fatalf("Shutdown() error: %v", err)
	}
	if got := pub.count(); got != 3 {
		t.Fatalf("final published count after drain = %d, want 3", got)
	}
}

func TestOutboxConstructorsValidation(t *testing.T) {
	t.Parallel()

	if _, _, err := outbox.ConnectNATS(sharedcfg.EnvironmentProd, sharedcfg.NATSConfig{}, sharedcfg.EncryptionConfig{}, nil); err == nil {
		t.Fatal("expected ConnectNATS failure on empty cloud NATS config")
	}
	if _, err := outbox.EnsureChatWorldStream(t.Context(), nil, "", 1); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("EnsureChatWorldStream(nil) err = %v, want ErrInvalidArgument", err)
	}
	if _, err := outbox.NewJetStreamPublisher(nil, nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewJetStreamPublisher(nil) err = %v, want ErrInvalidArgument", err)
	}
	if _, err := outbox.NewRelay(nil, &fakePublisher{}, svccfg.OutboxConfig{}, nil, nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewRelay(nil store) err = %v, want ErrInvalidArgument", err)
	}
	if _, err := outbox.NewRelay(&fakeBatchStore{}, &fakePublisher{}, svccfg.OutboxConfig{}, nil, nil); !errors.Is(err, sharedcfg.ErrInvalidValue) {
		t.Fatalf("NewRelay(invalid cfg) err = %v, want ErrInvalidValue", err)
	}
}

func TestRelayErrorMetricsAndShutdownBeforeStart(t *testing.T) {
	t.Parallel()

	telCfg, loadErr := sharedcfg.LoadWithOptions[telemetry.Config](t.Context(), sharedcfg.WithLookupEnv(func(k string) (string, bool) {
		switch k {
		case "SERVICE_NAME":
			return "chat-world-registry", true
		case "ENVIRONMENT":
			return "local", true
		default:
			return "", false
		}
	}))
	if loadErr != nil {
		t.Fatalf("load telemetry config: %v", loadErr)
	}
	rt, err := telemetry.Init(t.Context(), telCfg, sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-18"))
	if err != nil {
		t.Fatalf("telemetry.Init error: %v", err)
	}
	defer func() {
		if shutErr := rt.Shutdown(t.Context()); shutErr != nil {
			t.Errorf("rt.Shutdown() error: %v", shutErr)
		}
	}()

	store := &fakeBatchStore{failErr: errors.New("db unavailable")}
	pub := &fakePublisher{}
	relay, err := outbox.NewRelay(
		store,
		pub,
		svccfg.OutboxConfig{
			PollInterval:   20 * time.Millisecond,
			BatchSize:      5,
			PublishTimeout: time.Second,
			StreamName:     svccfg.DefaultOutboxStreamName,
		},
		nil,
		rt,
	)
	if err != nil {
		t.Fatalf("NewRelay() error: %v", err)
	}
	if shutErr := relay.Shutdown(t.Context()); shutErr != nil {
		t.Fatalf("Shutdown before Start failed: %v", shutErr)
	}
	if _, flushErr := relay.FlushOnce(t.Context()); flushErr == nil {
		t.Fatal("expected FlushOnce to propagate RelayBatch error")
	}
}
