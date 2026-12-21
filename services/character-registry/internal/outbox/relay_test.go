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
	svccfg "github.com/ladrost/princesspink/services/character-registry/internal/config"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
)

type fakeBatchStore struct {
	mu      sync.Mutex
	pending []domain.OutboxEvent
	err     error
}

func (s *fakeBatchStore) RelayBatch(ctx context.Context, limit int, publishFn func(ctx context.Context, event domain.OutboxEvent) error) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return 0, s.err
	}
	count := min(limit, len(s.pending))
	published := 0
	for i := range count {
		if err := publishFn(ctx, s.pending[i]); err != nil {
			s.pending = s.pending[published:]
			return published, err
		}
		published++
	}
	s.pending = s.pending[published:]
	return published, nil
}

type fakePublisher struct {
	mu     sync.Mutex
	events []domain.OutboxEvent
	fail   error
}

func (p *fakePublisher) Publish(_ context.Context, event domain.OutboxEvent) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fail != nil {
		return p.fail
	}
	p.events = append(p.events, event)
	return nil
}

func TestRelayFlushNotifyAndShutdownDrain(t *testing.T) {
	t.Parallel()

	id1, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	id2, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	store := &fakeBatchStore{
		pending: []domain.OutboxEvent{
			{ID: id1, Subject: "character.history.appended", Payload: []byte("p1")},
			{ID: id2, Subject: "character.history.appended", Payload: []byte("p2")},
		},
	}
	pub := &fakePublisher{}
	cfg := svccfg.OutboxConfig{
		StreamName:     svccfg.DefaultOutboxStreamName,
		PollInterval:   20 * time.Millisecond,
		PublishTimeout: time.Second,
		BatchSize:      1,
	}

	relay, err := NewRelay(store, pub, cfg, nil, nil)
	if err != nil {
		t.Fatalf("NewRelay: %v", err)
	}

	if startErr := relay.Start(context.Background()); startErr != nil {
		t.Fatalf("Start: %v", startErr)
	}
	relay.Notify()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		pub.mu.Lock()
		n := len(pub.events)
		pub.mu.Unlock()
		if n == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if shutErr := relay.Shutdown(shutdownCtx); shutErr != nil {
		t.Fatalf("Shutdown: %v", shutErr)
	}

	pub.mu.Lock()
	gotCount := len(pub.events)
	pub.fail = errors.New("broker unavailable")
	pub.mu.Unlock()
	if gotCount != 2 {
		t.Fatalf("published %d events, want 2", gotCount)
	}

	store.mu.Lock()
	store.pending = append(store.pending, domain.OutboxEvent{ID: id1, Subject: "character.history.appended", Payload: []byte("p3")})
	store.mu.Unlock()
	if _, flushErr := relay.FlushOnce(context.Background()); flushErr == nil {
		t.Fatal("expected FlushOnce error when publisher fails")
	}

	// Cover NewRelay validation and telemetry meter wiring.
	if _, rErr := NewRelay(nil, pub, cfg, nil, nil); rErr == nil {
		t.Fatal("expected error for nil store")
	}
	if _, rErr := NewRelay(store, nil, cfg, nil, nil); rErr == nil {
		t.Fatal("expected error for nil publisher")
	}
	rt, rtErr := telemetry.Init(
		context.Background(),
		telemetry.Config{
			Service:   sharedcfg.ServiceInfo{Name: "character-registry", Namespace: "character-sheet", Environment: sharedcfg.EnvironmentLocal},
			Telemetry: sharedcfg.TelemetryConfig{AdminPort: 9090, ShutdownTimeout: time.Second, TraceSampleRatio: 1.0, OTLPTLSMinVersion: "1.3"},
			Server:    sharedcfg.ServerConfig{Host: "127.0.0.1", HTTPPort: 8080, GRPCPort: 50051, AdminPort: 9090, ReadTimeout: time.Second, WriteTimeout: time.Second, IdleTimeout: time.Second, ShutdownTimeout: time.Second},
		},
		sharedcfg.NewBuildInfo("0.1.0", "test", "now"),
	)
	if rtErr != nil {
		t.Fatalf("telemetry.Init: %v", rtErr)
	}
	defer func() {
		if shutErr := rt.Shutdown(context.Background()); shutErr != nil {
			t.Errorf("rt.Shutdown: %v", shutErr)
		}
	}()
	if _, rErr := NewRelay(store, pub, cfg, nil, rt); rErr != nil {
		t.Fatalf("NewRelay with telemetry runtime: %v", rErr)
	}
	if _, _, connErr := ConnectNATS(sharedcfg.EnvironmentProd, sharedcfg.NATSConfig{URL: "nats://127.0.0.1:4222"}, sharedcfg.EncryptionConfig{}, nil); connErr == nil {
		t.Fatal("expected cloud validation error on plaintext nats:// in prod")
	}
	if _, sErr := EnsureSimulationLifecycleStream(context.Background(), nil, "", 1); sErr == nil {
		t.Fatal("expected error on nil JetStream handle")
	}
	if _, pErr := NewJetStreamPublisher(nil, nil); pErr == nil {
		t.Fatal("expected error on nil JetStream handle")
	}
	if _, tlsErr := buildNATSTLSConfig(sharedcfg.EnvironmentProd, sharedcfg.NATSConfig{
		URL:                   "tls://nats.internal:4222",
		TLSEnabled:            true,
		MTLSEnabled:           true,
		TLSInsecureSkipVerify: true,
		TLSMinVersion:         "1.3",
	}, sharedcfg.EncryptionConfig{TLSRequirePQ: true}); tlsErr == nil {
		t.Fatal("expected cloud TLS rejection when TLSInsecureSkipVerify=true")
	}
	if _, optErr := buildNATSOptions(sharedcfg.EnvironmentLocal, sharedcfg.NATSConfig{
		URL:            "nats://127.0.0.1:4222",
		ConnectTimeout: time.Second,
		ReconnectWait:  time.Second,
		MaxReconnects:  1,
		Token:          sharedcfg.NewSecret("dev-token"),
	}, sharedcfg.EncryptionConfig{}, nil); optErr != nil {
		t.Fatalf("buildNATSOptions: %v", optErr)
	}
}
