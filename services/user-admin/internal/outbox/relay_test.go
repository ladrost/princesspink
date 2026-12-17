// SPDX-License-Identifier: BSD-3-Clause

package outbox_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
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

	if _, err := outbox.EnsureGovernanceStream(context.Background(), nil, "", 0); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("EnsureGovernanceStream(nil) = %v", err)
	}
	js := &fakeJetStream{}
	if _, err := outbox.EnsureGovernanceStream(context.Background(), js, "", 0); err != nil {
		t.Fatalf("EnsureGovernanceStream(defaults) = %v", err)
	}
	if js.lastStreamCfg.Name != outbox.DefaultGovernanceStreamName || js.lastStreamCfg.Replicas != 1 {
		t.Fatalf("unexpected stream config: %+v", js.lastStreamCfg)
	}
	js.createErr = errors.New("stream err")
	if _, err := outbox.EnsureGovernanceStream(context.Background(), js, "CUSTOM", 3); err == nil {
		t.Fatal("expected stream error")
	}

	if _, err := outbox.NewJetStreamPublisher(nil, nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("NewJetStreamPublisher(nil) = %v", err)
	}
	pub, err := outbox.NewJetStreamPublisher(js, nil)
	if err != nil {
		t.Fatalf("NewJetStreamPublisher: %v", err)
	}
	evID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7: %v", err)
	}
	if pubErr := pub.Publish(context.Background(), domain.OutboxEvent{
		ID:      evID,
		Subject: "user.registered",
		Payload: []byte("hello"),
		Headers: map[string]string{"x-test": "ok", "": "skip"},
	}); pubErr != nil {
		t.Fatalf("Publish: %v", pubErr)
	}
	if js.lastPubMsg == nil || js.lastPubMsg.Subject != "user.registered" || js.lastPubMsg.Header.Get("x-test") != "ok" {
		t.Fatalf("unexpected published nats msg: %+v", js.lastPubMsg)
	}
	js.pubErr = errors.New("publish boom")
	if pubErr := pub.Publish(context.Background(), domain.OutboxEvent{ID: evID, Subject: "user.registered", Payload: []byte("hello")}); pubErr == nil {
		t.Fatal("expected Publish error")
	}

	if _, nilErr := outbox.NewRelay(nil, pub, svccfg.OutboxConfig{PollInterval: time.Second, BatchSize: 1, PublishTimeout: time.Second, StreamName: outbox.DefaultGovernanceStreamName}, nil, nil); !errors.Is(nilErr, domain.ErrInvalidArgument) {
		t.Fatalf("NewRelay(nil store) = %v", nilErr)
	}
	if _, nilErr := outbox.NewRelay(&memoryBatchStore{}, nil, svccfg.OutboxConfig{PollInterval: time.Second, BatchSize: 1, PublishTimeout: time.Second, StreamName: outbox.DefaultGovernanceStreamName}, nil, nil); !errors.Is(nilErr, domain.ErrInvalidArgument) {
		t.Fatalf("NewRelay(nil pub) = %v", nilErr)
	}
	if _, cfgErr := outbox.NewRelay(&memoryBatchStore{}, pub, svccfg.OutboxConfig{}, nil, nil); cfgErr == nil {
		t.Fatal("expected invalid OutboxConfig error")
	}

	// Verify Start -> double Start rejection -> clean Shutdown -> idempotent Shutdown.
	rStore := &memoryBatchStore{}
	r, err := outbox.NewRelay(rStore, pub, svccfg.OutboxConfig{
		PollInterval: 15 * time.Millisecond, BatchSize: 5, PublishTimeout: time.Second, StreamName: outbox.DefaultGovernanceStreamName,
	}, nil, nil)
	if err != nil {
		t.Fatalf("NewRelay: %v", err)
	}
	if startErr := r.Start(context.Background()); startErr != nil {
		t.Fatalf("Relay.Start: %v", startErr)
	}
	if startErr2 := r.Start(context.Background()); !errors.Is(startErr2, domain.ErrFailedPrecondition) {
		t.Fatalf("double Relay.Start = %v, want ErrFailedPrecondition", startErr2)
	}
	time.Sleep(25 * time.Millisecond)
	shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if shutErr := r.Shutdown(shutCtx); shutErr != nil {
		t.Fatalf("Relay.Shutdown: %v", shutErr)
	}
	if shutErr2 := r.Shutdown(shutCtx); shutErr2 != nil {
		t.Fatalf("idempotent Relay.Shutdown: %v", shutErr2)
	}
}
