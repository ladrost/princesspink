// SPDX-License-Identifier: BSD-3-Clause

package outbox_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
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

type fakeJetStream struct {
	jetstream.JetStream
	lastStreamCfg jetstream.StreamConfig
	createErr     error
	lastPubMsg    *nats.Msg
	pubErr        error
}

func (f *fakeJetStream) CreateOrUpdateStream(_ context.Context, cfg jetstream.StreamConfig) (jetstream.Stream, error) {
	f.lastStreamCfg = cfg
	if f.createErr != nil {
		return nil, f.createErr
	}
	return nil, nil
}

func (f *fakeJetStream) PublishMsg(_ context.Context, msg *nats.Msg, _ ...jetstream.PublishOpt) (*jetstream.PubAck, error) {
	f.lastPubMsg = msg
	if f.pubErr != nil {
		return nil, f.pubErr
	}
	return &jetstream.PubAck{Stream: f.lastStreamCfg.Name, Sequence: 1}, nil
}

func TestConnectNATSValidationEnsureStreamAndJetStreamPublisher(t *testing.T) {
	t.Parallel()

	if _, _, err := outbox.ConnectNATS(sharedcfg.EnvironmentLocal, sharedcfg.NATSConfig{}, sharedcfg.EncryptionConfig{}, nil); err == nil {
		t.Fatal("expected error for empty NATSConfig")
	}
	cloudCfg := sharedcfg.NATSConfig{
		URL:                   "nats://127.0.0.1:4222",
		ConnectTimeout:        time.Second,
		ReconnectWait:         time.Second,
		MaxReconnects:         1,
		DrainTimeout:          time.Second,
		TLSEnabled:            false,
		TLSInsecureSkipVerify: true,
	}
	if _, _, err := outbox.ConnectNATS(sharedcfg.EnvironmentProd, cloudCfg, sharedcfg.EncryptionConfig{TLSRequirePQ: true}, nil); err == nil {
		t.Fatal("expected cloud plaintext rejection from ConnectNATS")
	}
	if _, _, err := outbox.ConnectNATS(sharedcfg.EnvironmentLocal, sharedcfg.NATSConfig{
		URL:            "nats://127.0.0.1:1",
		ConnectTimeout: 50 * time.Millisecond,
		ReconnectWait:  50 * time.Millisecond,
		MaxReconnects:  0,
		DrainTimeout:   50 * time.Millisecond,
		TLSMinVersion:  "1.3",
		Token:          sharedcfg.NewSecret("tok"),
	}, sharedcfg.EncryptionConfig{}, nil); err == nil || !strings.Contains(err.Error(), "connect nats") {
		t.Fatalf("expected unreachable local nats connect error, got %v", err)
	}

	if _, err := outbox.EnsureWebsiteStream(t.Context(), nil, "", 0); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("EnsureWebsiteStream(nil) = %v", err)
	}
	js := &fakeJetStream{}
	if _, err := outbox.EnsureWebsiteStream(t.Context(), js, "", 0); err != nil {
		t.Fatalf("EnsureWebsiteStream(defaults) = %v", err)
	}
	if js.lastStreamCfg.Name != "WEBSITE_EVENTS" || js.lastStreamCfg.Replicas != 1 {
		t.Fatalf("unexpected stream config: %+v", js.lastStreamCfg)
	}
	js.createErr = errors.New("stream err")
	if _, err := outbox.EnsureWebsiteStream(t.Context(), js, "CUSTOM", 3); err == nil {
		t.Fatal("expected stream error")
	}

	if _, err := outbox.NewJetStreamPublisher(nil, nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewJetStreamPublisher(nil) = %v", err)
	}
	pub, err := outbox.NewJetStreamPublisher(js, nil)
	if err != nil {
		t.Fatalf("NewJetStreamPublisher: %v", err)
	}
	evID := mustUUIDv7(t)
	if err := pub.Publish(t.Context(), domain.OutboxEvent{
		ID:      evID,
		Subject: "website.page.published",
		Payload: []byte("hello"),
		Headers: map[string]string{"x-test": "ok", "": "skip"},
	}); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if js.lastPubMsg == nil || js.lastPubMsg.Subject != "website.page.published" || js.lastPubMsg.Header.Get("x-test") != "ok" {
		t.Fatalf("unexpected published nats msg: %+v", js.lastPubMsg)
	}
	js.pubErr = errors.New("publish boom")
	if err := pub.Publish(t.Context(), domain.OutboxEvent{ID: evID, Subject: "website.page.published", Payload: []byte("hello")}); err == nil {
		t.Fatal("expected Publish error")
	}

	// Relay argument validation branches.
	if _, err := outbox.NewRelay(nil, pub, svccfg.OutboxConfig{PollInterval: time.Second, BatchSize: 1, PublishTimeout: time.Second}, nil, nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewRelay(nil store) = %v", err)
	}
	if _, err := outbox.NewRelay(&fakeBatchStore{}, nil, svccfg.OutboxConfig{PollInterval: time.Second, BatchSize: 1, PublishTimeout: time.Second}, nil, nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewRelay(nil pub) = %v", err)
	}
	if _, err := outbox.NewRelay(&fakeBatchStore{}, pub, svccfg.OutboxConfig{}, nil, nil); err == nil {
		t.Fatal("expected invalid OutboxConfig error")
	}
}
