// SPDX-License-Identifier: BSD-3-Clause

package outbox

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/chat-service/internal/config"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
)

type stubBatchStore struct {
	events []domain.OutboxEvent
	err    error
	calls  int
}

func (s *stubBatchStore) RelayBatch(ctx context.Context, limit int, publishFn func(ctx context.Context, event domain.OutboxEvent) error) (int, error) {
	s.calls++
	if s.err != nil {
		return 0, s.err
	}
	n := min(limit, len(s.events))
	if n == 0 {
		return 0, nil
	}
	for i := range n {
		if err := publishFn(ctx, s.events[i]); err != nil {
			return i, err
		}
	}
	s.events = s.events[n:]
	return n, nil
}

type stubPublisher struct {
	mu        sync.Mutex
	published []domain.OutboxEvent
	err       error
}

func (p *stubPublisher) Publish(_ context.Context, event domain.OutboxEvent) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return p.err
	}
	p.published = append(p.published, event)
	return nil
}

func (p *stubPublisher) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.published)
}

func TestRelayLifecycleAndValidation(t *testing.T) {
	t.Parallel()

	validCfg := svccfg.OutboxConfig{
		WorldStreamName: "CHAT_WORLD",
		GroupStreamName: "CHAT_GROUP",
		DMStreamName:    "CHAT_DM",
		PollInterval:    20 * time.Millisecond,
		PublishTimeout:  time.Second,
		BatchSize:       2,
	}

	if _, err := NewRelay(nil, &stubPublisher{}, validCfg, nil, nil); err == nil {
		t.Fatal("expected nil store error")
	}
	if _, err := NewRelay(&stubBatchStore{}, nil, validCfg, nil, nil); err == nil {
		t.Fatal("expected nil publisher error")
	}

	rt := initOutboxTestTelemetry(t)

	ev1 := domain.OutboxEvent{ID: uuid.MustNew(), Subject: "chat.world.1", Payload: []byte("one")}
	ev2 := domain.OutboxEvent{ID: uuid.MustNew(), Subject: "chat.group.2", Payload: []byte("two")}
	ev3 := domain.OutboxEvent{ID: uuid.MustNew(), Subject: "chat.dm.3.4", Payload: []byte("three")}
	store := &stubBatchStore{events: []domain.OutboxEvent{ev1, ev2, ev3}}
	pub := &stubPublisher{}

	relay, err := NewRelay(store, pub, validCfg, nil, rt)
	if err != nil {
		t.Fatalf("NewRelay: %v", err)
	}

	if err := relay.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := relay.Start(t.Context()); !errors.Is(err, domain.ErrFailedPrecondition) {
		t.Fatalf("expected double-Start ErrFailedPrecondition, got %v", err)
	}
	relay.Notify()

	deadline := time.Now().Add(2 * time.Second)
	for pub.count() < 3 && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if shutErr := relay.Shutdown(context.Background()); shutErr != nil {
		t.Fatalf("Shutdown: %v", shutErr)
	}
	if pub.count() != 3 {
		t.Fatalf("expected 3 published events, got %d", pub.count())
	}
	if shutErr := relay.Shutdown(context.Background()); shutErr != nil {
		t.Fatalf("idempotent second Shutdown failed: %v", shutErr)
	}
}

func TestNATSHelpersAndPublisherValidation(t *testing.T) {
	t.Parallel()

	hdr := buildNATSHeaders(map[string]string{
		"x-correlation-id": "corr-123",
		"":                 "ignored",
		"empty-val":        "",
	})
	if hdr.Get("x-correlation-id") != "corr-123" || hdr.Get("empty-val") != "" {
		t.Fatalf("unexpected header map: %+v", hdr)
	}

	if _, _, err := ConnectNATS(sharedcfg.EnvironmentProd, sharedcfg.NATSConfig{URL: "nats://127.0.0.1:4222"}, sharedcfg.EncryptionConfig{}, nil); err == nil {
		t.Fatal("expected cloud NATS TLS validation error")
	}
	if err := EnsureChatStreams(t.Context(), nil, svccfg.OutboxConfig{}, 1); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected nil JetStream error, got %v", err)
	}
	if _, err := NewJetStreamPublisher(nil, nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected nil JetStream publisher error, got %v", err)
	}

	uninitPub := &jetStreamPublisher{}
	if err := uninitPub.Publish(t.Context(), domain.OutboxEvent{}); !errors.Is(err, domain.ErrFailedPrecondition) {
		t.Fatalf("expected uninitialized publisher error, got %v", err)
	}

	opts, err := buildNATSOptions(sharedcfg.EnvironmentLocal, sharedcfg.NATSConfig{
		URL:            "nats://127.0.0.1:4222",
		Token:          sharedcfg.NewSecret("dev-token"),
		ConnectTimeout: time.Second,
		ReconnectWait:  time.Second,
		MaxReconnects:  1,
	}, sharedcfg.EncryptionConfig{}, nil)
	if err != nil || len(opts) == 0 {
		t.Fatalf("buildNATSOptions(local) = (%d opts, %v)", len(opts), err)
	}

	// Verify FlushOnce propagates store/publisher errors cleanly.
	errRelay, err := NewRelay(&stubBatchStore{err: errors.New("db error")}, &stubPublisher{}, svccfg.OutboxConfig{
		WorldStreamName: "CHAT_WORLD",
		GroupStreamName: "CHAT_GROUP",
		DMStreamName:    "CHAT_DM",
		PollInterval:    50 * time.Millisecond,
		PublishTimeout:  time.Second,
		BatchSize:       10,
	}, nil, nil)
	if err != nil {
		t.Fatalf("NewRelay(err): %v", err)
	}
	if _, err := errRelay.FlushOnce(t.Context()); err == nil {
		t.Fatal("expected FlushOnce error")
	}
	if _, err := buildNATSTLSConfig(sharedcfg.EnvironmentProd, sharedcfg.NATSConfig{
		URL:                   "tls://nats.internal:4222",
		TLSEnabled:            true,
		MTLSEnabled:           true,
		TLSInsecureSkipVerify: true,
	}, sharedcfg.EncryptionConfig{TLSRequirePQ: true}); err == nil {
		t.Fatal("expected cloud PQ TLS config failure with missing cert files")
	}
	if _, err := buildNATSOptions(sharedcfg.EnvironmentLocal, sharedcfg.NATSConfig{
		URL:            "nats://127.0.0.1:4222",
		CredsFile:      "/tmp/nonexistent.creds",
		ConnectTimeout: time.Second,
		ReconnectWait:  time.Second,
		MaxReconnects:  1,
	}, sharedcfg.EncryptionConfig{}, nil); err != nil {
		t.Fatalf("buildNATSOptions with CredsFile returned unexpected error: %v", err)
	}
}

func initOutboxTestTelemetry(t *testing.T) *telemetry.Runtime {
	t.Helper()
	rt, err := telemetry.Init(t.Context(), telemetry.Config{
		Service: sharedcfg.ServiceInfo{Name: "chat-service", Namespace: "chat", Environment: sharedcfg.EnvironmentLocal},
		Server:  sharedcfg.ServerConfig{GRPCPort: 50052, AdminPort: 9091, ShutdownTimeout: time.Second},
	}, sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-18"))
	if err != nil {
		t.Fatalf("telemetry.Init: %v", err)
	}
	t.Cleanup(func() {
		if shutErr := rt.Shutdown(context.Background()); shutErr != nil {
			t.Errorf("telemetry shutdown: %v", shutErr)
		}
	})
	return rt
}
