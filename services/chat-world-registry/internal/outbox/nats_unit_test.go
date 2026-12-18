// SPDX-License-Identifier: BSD-3-Clause

package outbox

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
)

type stubJetStream struct {
	jetstream.JetStream
	streamResp    jetstream.Stream
	streamErr     error
	createResp    jetstream.Stream
	createErr     error
	pubErr        error
	capturedMsg   *nats.Msg
	capturedCfg   jetstream.StreamConfig
	createUpdated bool
}

func (s *stubJetStream) Stream(context.Context, string) (jetstream.Stream, error) {
	return s.streamResp, s.streamErr
}

func (s *stubJetStream) CreateOrUpdateStream(_ context.Context, cfg jetstream.StreamConfig) (jetstream.Stream, error) {
	s.createUpdated = true
	s.capturedCfg = cfg
	return s.createResp, s.createErr
}

func (s *stubJetStream) PublishMsg(_ context.Context, msg *nats.Msg, _ ...jetstream.PublishOpt) (*jetstream.PubAck, error) {
	s.capturedMsg = msg
	if s.pubErr != nil {
		return nil, s.pubErr
	}
	return &jetstream.PubAck{Stream: "CHAT_WORLD", Sequence: 1}, nil
}

type stubStream struct {
	jetstream.Stream
	info    *jetstream.StreamInfo
	infoErr error
}

func (s *stubStream) Info(context.Context, ...jetstream.StreamInfoOpt) (*jetstream.StreamInfo, error) {
	return s.info, s.infoErr
}

func writeSelfSignedTestCertPair(t *testing.T, dir string) (string, string, string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tmpl := x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "chat-world-registry-test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment | x509.KeyUsageCertSign,
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatalf("MarshalECPrivateKey: %v", err)
	}
	certPath := filepath.Join(dir, "tls.crt")
	keyPath := filepath.Join(dir, "tls.key")
	caPath := filepath.Join(dir, "ca.crt")

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	if err := os.WriteFile(certPath, certPEM, 0o600); err != nil {
		t.Fatalf("write cert: %v", err)
	}
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	if err := os.WriteFile(caPath, certPEM, 0o600); err != nil {
		t.Fatalf("write ca: %v", err)
	}
	return certPath, keyPath, caPath
}

func TestNATSTLSOptionsStreamAndPublisher(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	certFile, keyFile, caFile := writeSelfSignedTestCertPair(t, dir)

	// Plaintext allowed in local mode.
	tlsCfg, err := resolveNATSTLSConfig(sharedcfg.EnvironmentLocal, sharedcfg.NATSConfig{TLSEnabled: false}, sharedcfg.EncryptionConfig{})
	if err != nil || tlsCfg != nil {
		t.Fatalf("expected nil TLS config in local plaintext mode, got (%v, %v)", tlsCfg, err)
	}

	// Cloud PQ Hybrid mTLS config builds cleanly from PEM files.
	natsCfg := sharedcfg.NATSConfig{
		URL:            "tls://nats.messaging.svc:4222",
		TLSEnabled:     true,
		MTLSEnabled:    true,
		TLSMinVersion:  "1.3",
		TLSCertFile:    certFile,
		TLSKeyFile:     keyFile,
		TLSCAFile:      caFile,
		Token:          sharedcfg.NewSecret("nats-token"),
		ConnectTimeout: 2 * time.Second,
		ReconnectWait:  time.Second,
		MaxReconnects:  2,
	}
	encCfg := sharedcfg.EncryptionConfig{TLSRequirePQ: true}
	opts, err := composeNATSOptions(sharedcfg.EnvironmentProd, natsCfg, encCfg, nil)
	if err != nil || len(opts) < 5 {
		t.Fatalf("composeNATSOptions(prod) = (%d opts, %v)", len(opts), err)
	}

	// Existing stream matching chat.world_server.status_changed is preserved untouched.
	existing := &stubStream{info: &jetstream.StreamInfo{Config: jetstream.StreamConfig{
		Name:     "CHAT_WORLD",
		Subjects: chatWorldStreamSubjects(),
	}}}
	jsExisting := &stubJetStream{streamResp: existing}
	gotStream, err := EnsureChatWorldStream(t.Context(), jsExisting, "", 0)
	if err != nil || gotStream != existing || jsExisting.createUpdated {
		t.Fatalf("EnsureChatWorldStream existing = (%v, updated=%v, err=%v)", gotStream, jsExisting.createUpdated, err)
	}

	// Missing stream creates CHAT_WORLD with expected subject patterns.
	jsCreate := &stubJetStream{streamErr: jetstream.ErrStreamNotFound, createResp: existing}
	if _, createErr := EnsureChatWorldStream(t.Context(), jsCreate, "CHAT_WORLD", 3); createErr != nil {
		t.Fatalf("EnsureChatWorldStream create error: %v", createErr)
	}
	if !jsCreate.createUpdated || jsCreate.capturedCfg.Replicas != 3 {
		t.Fatalf("unexpected created stream config: %+v", jsCreate.capturedCfg)
	}

	// Publisher propagates trace/correlation headers and returns publish errors cleanly.
	pub, err := NewJetStreamPublisher(jsCreate, nil)
	if err != nil {
		t.Fatalf("NewJetStreamPublisher error: %v", err)
	}
	ev := domain.OutboxEvent{
		ID:      uuid.MustNew(),
		Subject: worldStatusSubject,
		Payload: []byte("payload"),
		Headers: map[string]string{"x-correlation-id": "corr-1"},
	}
	if pubErr := pub.Publish(t.Context(), ev); pubErr != nil {
		t.Fatalf("Publish error: %v", pubErr)
	}
	if jsCreate.capturedMsg == nil || jsCreate.capturedMsg.Header.Get("x-correlation-id") != "corr-1" {
		t.Fatalf("captured message headers missing correlation id: %+v", jsCreate.capturedMsg)
	}

	jsCreate.pubErr = errors.New("stream full")
	if pubErr := pub.Publish(t.Context(), ev); pubErr == nil {
		t.Fatal("expected Publish error propagation")
	}
}
