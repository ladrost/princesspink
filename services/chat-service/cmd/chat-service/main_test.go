// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	svccfg "github.com/ladrost/princesspink/services/chat-service/internal/config"
)

type stubServer struct {
	addr     string
	serveErr error
	shutErr  error
	marked   bool
}

func (s *stubServer) Addr() string { return s.addr }
func (s *stubServer) Serve(ln net.Listener) error {
	if err := ln.Close(); err != nil {
		return err
	}
	return s.serveErr
}
func (s *stubServer) Shutdown(context.Context) error { return s.shutErr }
func (s *stubServer) MarkNotServing()                { s.marked = true }

type stubWorker struct {
	started bool
	stopped bool
	err     error
}

func (w *stubWorker) Start(context.Context) error {
	w.started = true
	return w.err
}
func (w *stubWorker) Shutdown(context.Context) error {
	w.stopped = true
	return nil
}

func TestCLISubcommandsAndReadinessProbe(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	if err := run(t.Context(), []string{"version"}, &out); err != nil {
		t.Fatalf("run(version): %v", err)
	}
	if !strings.Contains(out.String(), "chat-service version=") {
		t.Fatalf("unexpected version output: %q", out.String())
	}

	if err := run(t.Context(), []string{"bogus"}, &out); err == nil {
		t.Fatal("expected unknown subcommand error")
	}

	if _, _, err := parseReadinessTarget([]string{"extra"}); err == nil {
		t.Fatal("expected positional argument error")
	}
	if _, _, err := parseReadinessTarget([]string{"-port", "70000"}); err == nil {
		t.Fatal("expected invalid port error")
	}
	if _, _, err := parseReadinessTarget([]string{"-timeout", "0s"}); err == nil {
		t.Fatal("expected zero timeout error")
	}

	target, timeout, err := parseReadinessTarget([]string{"-port", "9090", "-timeout", "2s"})
	if err != nil || !strings.Contains(target, "127.0.0.1:9090/readyz") || timeout != 2*time.Second {
		t.Fatalf("parseReadinessTarget = (%q, %s, %v)", target, timeout, err)
	}

	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer okSrv.Close()
	if err := checkHTTPReadiness(t.Context(), okSrv.URL, time.Second); err != nil {
		t.Fatalf("checkHTTPReadiness(200) failed: %v", err)
	}

	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer failSrv.Close()
	if err := checkHTTPReadiness(t.Context(), failSrv.URL, time.Second); err == nil {
		t.Fatal("expected 503 readiness failure")
	}
}

func TestCloserStackAndAppShutdown(t *testing.T) {
	t.Parallel()

	var order []int
	cs := &closerStack{}
	cs.add(func() { order = append(order, 1) })
	cs.add(func() { order = append(order, 2) })
	cs.closeAll()
	if len(order) != 2 || order[0] != 2 || order[1] != 1 {
		t.Fatalf("expected LIFO closer execution [2 1], got %v", order)
	}

	logger, err := newCommandLogger(
		sharedcfg.LogConfig{Level: "info", Format: "json"},
		sharedcfg.ServiceInfo{Name: "chat-service", Namespace: "chat", Environment: sharedcfg.EnvironmentLocal},
		sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-18"),
	)
	if err != nil {
		t.Fatalf("newCommandLogger: %v", err)
	}

	adminSrv := &stubServer{addr: "127.0.0.1:0", serveErr: http.ErrServerClosed}
	grpcSrv := &stubServer{addr: "127.0.0.1:0"}
	outboxW := &stubWorker{}
	gdprW := &stubWorker{}
	var drained bool

	app := &chatApp{
		adminServer:     adminSrv,
		grpcServer:      grpcSrv,
		outboxRelay:     outboxW,
		gdprConsumer:    gdprW,
		drainNATS:       func() error { drained = true; return nil },
		logger:          logger,
		shutdownTimeout: time.Second,
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := app.run(ctx); err != nil {
		t.Fatalf("app.run returned unexpected error: %v", err)
	}
	if !outboxW.started || !outboxW.stopped || !gdprW.started || !gdprW.stopped || !grpcSrv.marked || !drained {
		t.Fatalf("expected clean ordered startup and shutdown across workers: outbox=%+v gdpr=%+v grpcMarked=%v drained=%v", outboxW, gdprW, grpcSrv.marked, drained)
	}

	errWorker := &stubWorker{err: errors.New("boom")}
	appErr := &chatApp{
		adminServer: &stubServer{addr: "127.0.0.1:0", serveErr: http.ErrServerClosed},
		grpcServer:  &stubServer{addr: "127.0.0.1:0"},
		outboxRelay: errWorker,
		logger:      logger,
	}
	if err := appErr.run(t.Context()); err == nil {
		t.Fatal("expected outbox Start error")
	}
}

func TestOpenUpstreamClientsFallback(t *testing.T) {
	t.Parallel()

	closers := &closerStack{}
	defer closers.closeAll()

	logger, err := newCommandLogger(
		sharedcfg.LogConfig{Level: "info", Format: "json"},
		sharedcfg.ServiceInfo{Name: "chat-service", Namespace: "chat", Environment: sharedcfg.EnvironmentLocal},
		sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-18"),
	)
	if err != nil {
		t.Fatalf("newCommandLogger: %v", err)
	}

	if openErr := func() error {
		_, e := openUpstreamClients(t.Context(), svccfg.Config{}, nil, "0.1.0", nil, logger, closers)
		return e
	}(); openErr == nil {
		t.Fatal("expected error when chatRepo is nil in local fallback")
	}

	// Verify openUpstreamClients dials valid local gRPC targets lazily and populates clients.
	upClients, err := openUpstreamClients(t.Context(), svccfg.Config{
		Service: sharedcfg.ServiceInfo{Name: "chat-service", Namespace: "chat", Environment: sharedcfg.EnvironmentLocal},
		Upstreams: svccfg.UpstreamClientsConfig{
			UserAdminTarget:         "127.0.0.1:59051",
			ChatWorldRegistryTarget: "127.0.0.1:59052",
			CallTimeout:             time.Second,
		},
	}, nil, "0.1.0", nil, logger, closers)
	if err != nil || upClients.authz == nil || upClients.groupReader == nil || upClients.gdprAck == nil || upClients.worldDir == nil {
		t.Fatalf("openUpstreamClients(targets) = (%+v, %v)", upClients, err)
	}

	// Verify initTelemetry and registerReadinessChecks execute cleanly.
	closers2 := &closerStack{}
	rt, err := func() (any, error) {
		assembler := &chatAppAssembler{
			closers: closers2,
			cfg: svccfg.Config{
				Service: sharedcfg.ServiceInfo{Name: "chat-service", Namespace: "chat", Environment: sharedcfg.EnvironmentLocal},
				Server:  sharedcfg.ServerConfig{GRPCPort: 50051, AdminPort: 9090, ShutdownTimeout: time.Second},
				Log:     sharedcfg.LogConfig{Level: "info", Format: "json"},
			},
			buildInfo: sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-18"),
		}
		if obsErr := assembler.initTelemetry(t.Context()); obsErr != nil {
			return nil, obsErr
		}
		rtInit := assembler.rt
		dek := make([]byte, 32)
		ring, ringErr := sharedcrypto.NewKeyRing(sharedcrypto.KeyEntry{Version: 1, Algorithm: sharedcrypto.AlgAES256GCM, Status: sharedcrypto.KeyStatusActive, DEK: dek})
		if ringErr != nil {
			return nil, ringErr
		}
		defer ring.Zeroize()
		if chkErr := registerReadinessChecks(rtInit, nil, stubNATSConn{connected: false}, ring); chkErr != nil {
			return nil, chkErr
		}
		adm, admErr := rtInit.NewAdminServer(nil)
		if admErr != nil {
			return nil, admErr
		}
		ln, lnErr := openTCPListener(t.Context(), "test-admin", "127.0.0.1:0")
		if lnErr != nil {
			return nil, lnErr
		}
		go func() {
			if serveErr := adm.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
				t.Errorf("admin Serve error: %v", serveErr)
			}
		}()
		defer func() {
			if shutErr := adm.Shutdown(context.Background()); shutErr != nil {
				t.Errorf("admin Shutdown error: %v", shutErr)
			}
		}()
		if readyErr := checkHTTPReadiness(t.Context(), "http://"+ln.Addr().String()+"/readyz", time.Second); readyErr == nil {
			return nil, errors.New("expected /readyz failure when postgres is nil and nats disconnected")
		}
		return rtInit, nil
	}()
	if err != nil || rt == nil {
		t.Fatalf("initTelemetry/registerReadinessChecks error: %v", err)
	}
	closers2.closeAll()

	if err := run(t.Context(), []string{"serve", "extra"}, nil); err == nil {
		t.Fatal("expected serve positional argument error")
	}
	if err := run(t.Context(), []string{"migrate", "extra"}, nil); err == nil {
		t.Fatal("expected migrate positional argument error")
	}
	if err := run(t.Context(), []string{"healthcheck", "-port", "0"}, nil); err == nil {
		t.Fatal("expected healthcheck invalid port error")
	}
	if _, err := openTCPListener(t.Context(), "test", "invalid:addr:99999"); err == nil {
		t.Fatal("expected openTCPListener failure on bad address")
	}
}

type stubNATSConn struct{ connected bool }

func (s stubNATSConn) IsConnected() bool { return s.connected }
