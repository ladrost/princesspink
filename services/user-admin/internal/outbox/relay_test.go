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

func TestConnectNATSValidationAndTLSGuards(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		env        sharedcfg.Environment
		nats       sharedcfg.NATSConfig
		enc        sharedcfg.EncryptionConfig
		wantSubstr string
	}{
		{
			name:       "empty config rejected",
			env:        sharedcfg.EnvironmentLocal,
			wantSubstr: "validate nats config",
		},
		{
			name: "cloud plaintext rejected",
			env:  sharedcfg.EnvironmentProd,
			nats: sharedcfg.NATSConfig{
				URL:                   "nats://127.0.0.1:4222",
				ConnectTimeout:        time.Second,
				ReconnectWait:         time.Second,
				MaxReconnects:         1,
				DrainTimeout:          time.Second,
				TLSMinVersion:         "1.3",
				TLSInsecureSkipVerify: true,
			},
			enc:        sharedcfg.EncryptionConfig{TLSRequirePQ: true},
			wantSubstr: "validate cloud nats config",
		},
		{
			name: "missing TLS CA file rejected",
			env:  sharedcfg.EnvironmentProd,
			nats: sharedcfg.NATSConfig{
				URL:            "tls://127.0.0.1:4222",
				ConnectTimeout: time.Second,
				ReconnectWait:  time.Second,
				MaxReconnects:  1,
				DrainTimeout:   time.Second,
				TLSEnabled:     true,
				MTLSEnabled:    true,
				TLSCertFile:    "/nonexistent/nats.crt",
				TLSKeyFile:     "/nonexistent/nats.key",
				TLSCAFile:      "/nonexistent/nats-ca.pem",
				TLSMinVersion:  "1.3",
			},
			enc:        sharedcfg.EncryptionConfig{TLSRequirePQ: true},
			wantSubstr: "build nats PQ TLS 1.3 config",
		},
		{
			name: "unreachable local broker fails connect",
			env:  sharedcfg.EnvironmentLocal,
			nats: sharedcfg.NATSConfig{
				URL:            "nats://127.0.0.1:1",
				ConnectTimeout: 50 * time.Millisecond,
				ReconnectWait:  50 * time.Millisecond,
				MaxReconnects:  0,
				DrainTimeout:   50 * time.Millisecond,
				TLSMinVersion:  "1.3",
				Token:          sharedcfg.NewSecret("tok"),
			},
			wantSubstr: "connect nats",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, connErr := outbox.ConnectNATS(tc.env, tc.nats, tc.enc, nil)
			if connErr == nil || !strings.Contains(connErr.Error(), tc.wantSubstr) {
				t.Fatalf("ConnectNATS() error = %v, want substring %q", connErr, tc.wantSubstr)
			}
		})
	}
}

func TestGovernanceStreamAndPublisherGuards(t *testing.T) {
	t.Parallel()

	t.Run("EnsureGovernanceStream", func(t *testing.T) {
		t.Parallel()

		if _, nilErr := outbox.EnsureGovernanceStream(t.Context(), nil, "", 0); !errors.Is(nilErr, domain.ErrInvalidArgument) {
			t.Fatalf("EnsureGovernanceStream(nil) = %v, want ErrInvalidArgument", nilErr)
		}

		js := &fakeJetStream{}
		if _, defErr := outbox.EnsureGovernanceStream(t.Context(), js, "", 0); defErr != nil {
			t.Fatalf("EnsureGovernanceStream(defaults) = %v", defErr)
		}
		if js.lastStreamCfg.Name != outbox.DefaultGovernanceStreamName || js.lastStreamCfg.Replicas != 1 || len(js.lastStreamCfg.Subjects) != 4 {
			t.Fatalf("unexpected default stream config: %+v", js.lastStreamCfg)
		}

		if _, custErr := outbox.EnsureGovernanceStream(t.Context(), js, "GOV_CUSTOM", 3); custErr != nil {
			t.Fatalf("EnsureGovernanceStream(custom) = %v", custErr)
		}
		if js.lastStreamCfg.Name != "GOV_CUSTOM" || js.lastStreamCfg.Replicas != 3 {
			t.Fatalf("unexpected custom stream config: %+v", js.lastStreamCfg)
		}

		js.createErr = errors.New("stream err")
		if _, failErr := outbox.EnsureGovernanceStream(t.Context(), js, "FAIL_STREAM", 1); failErr == nil || !strings.Contains(failErr.Error(), "stream err") {
			t.Fatalf("expected stream error, got %v", failErr)
		}
	})

	t.Run("JetStreamPublisher", func(t *testing.T) {
		t.Parallel()

		if _, nilErr := outbox.NewJetStreamPublisher(nil, nil); !errors.Is(nilErr, domain.ErrInvalidArgument) {
			t.Fatalf("NewJetStreamPublisher(nil) = %v, want ErrInvalidArgument", nilErr)
		}

		js := &fakeJetStream{}
		pub, pubNewErr := outbox.NewJetStreamPublisher(js, nil)
		if pubNewErr != nil {
			t.Fatalf("NewJetStreamPublisher: %v", pubNewErr)
		}

		evID, idErr := uuid.NewV7()
		if idErr != nil {
			t.Fatalf("NewV7: %v", idErr)
		}
		if invalidErr := pub.Publish(t.Context(), domain.OutboxEvent{ID: evID}); !errors.Is(invalidErr, domain.ErrInvalidArgument) {
			t.Fatalf("Publish(invalid event) = %v, want ErrInvalidArgument", invalidErr)
		}

		if pubErr := pub.Publish(t.Context(), domain.OutboxEvent{
			ID:      evID,
			Subject: "group.created",
			Payload: []byte("group-payload"),
			Headers: map[string]string{"x-corr": "abc", "": "ignored"},
		}); pubErr != nil {
			t.Fatalf("Publish(valid): %v", pubErr)
		}
		if js.lastPubMsg == nil || js.lastPubMsg.Subject != "group.created" || js.lastPubMsg.Header.Get("x-corr") != "abc" {
			t.Fatalf("unexpected published message: %+v", js.lastPubMsg)
		}

		js.pubErr = errors.New("publish boom")
		if boomErr := pub.Publish(t.Context(), domain.OutboxEvent{ID: evID, Subject: "group.created", Payload: []byte("group-payload")}); boomErr == nil {
			t.Fatal("expected Publish error propagation")
		}
	})
}

func TestRelayConstructorAndLifecycleGuards(t *testing.T) {
	t.Parallel()

	pub := &recordingPublisher{}
	validCfg := svccfg.OutboxConfig{
		PollInterval:   15 * time.Millisecond,
		BatchSize:      5,
		PublishTimeout: time.Second,
		StreamName:     outbox.DefaultGovernanceStreamName,
	}

	for _, tc := range []struct {
		name  string
		store outbox.BatchStore
		pub   outbox.Publisher
		cfg   svccfg.OutboxConfig
	}{
		{name: "nil store", pub: pub, cfg: validCfg},
		{name: "nil publisher", store: &memoryBatchStore{}, cfg: validCfg},
		{name: "invalid config", store: &memoryBatchStore{}, pub: pub},
	} {
		if _, err := outbox.NewRelay(tc.store, tc.pub, tc.cfg, nil, nil); err == nil {
			t.Fatalf("%s: expected NewRelay validation error", tc.name)
		}
	}

	relay, err := outbox.NewRelay(&memoryBatchStore{}, pub, validCfg, nil, nil)
	if err != nil {
		t.Fatalf("NewRelay: %v", err)
	}
	if startErr := relay.Start(t.Context()); startErr != nil {
		t.Fatalf("Relay.Start: %v", startErr)
	}
	if dupErr := relay.Start(t.Context()); !errors.Is(dupErr, domain.ErrFailedPrecondition) {
		t.Fatalf("double Relay.Start = %v, want ErrFailedPrecondition", dupErr)
	}
	time.Sleep(25 * time.Millisecond)

	shutCtx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if shutErr := relay.Shutdown(shutCtx); shutErr != nil {
		t.Fatalf("Relay.Shutdown: %v", shutErr)
	}
	if shutErr2 := relay.Shutdown(shutCtx); shutErr2 != nil {
		t.Fatalf("idempotent Relay.Shutdown: %v", shutErr2)
	}
}
