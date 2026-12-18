// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/chat-world-registry/internal/config"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
)

type stubAdminSrv struct {
	addr string
	shut bool
}

func (s *stubAdminSrv) Addr() string { return s.addr }
func (s *stubAdminSrv) Serve(ln net.Listener) error {
	return ln.Close()
}
func (s *stubAdminSrv) Shutdown(context.Context) error { s.shut = true; return nil }

type stubGRPCSrv struct {
	stubAdminSrv
	notServing bool
}

func (s *stubGRPCSrv) MarkNotServing() { s.notServing = true }

func newStubGRPCSrv(addr string) *stubGRPCSrv {
	s := &stubGRPCSrv{}
	s.addr = addr
	return s
}

type stubWorker struct {
	startErr error
	started  bool
	stopped  bool
}

func (w *stubWorker) Start(context.Context) error {
	if w.startErr != nil {
		return w.startErr
	}
	w.started = true
	return nil
}
func (w *stubWorker) Shutdown(context.Context) error { w.stopped = true; return nil }

func TestRunVersionHealthcheckAndLifecycleHelpers(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	if err := run(t.Context(), []string{"version"}, &out); err != nil {
		t.Fatalf("run(version) error: %v", err)
	}
	if !strings.Contains(out.String(), "chat-world-registry version=") {
		t.Fatalf("unexpected version output: %q", out.String())
	}

	if err := run(t.Context(), []string{"unknown-cmd"}, &out); err == nil {
		t.Fatal("expected error on unknown subcommand")
	}
	if err := run(t.Context(), []string{"migrate", "extra"}, &out); err == nil {
		t.Fatal("expected migrate extra args error")
	}
	if err := run(t.Context(), []string{"bootstrap", "extra"}, &out); err == nil {
		t.Fatal("expected bootstrap extra args error")
	}
	if err := run(t.Context(), []string{"serve", "extra"}, &out); err == nil {
		t.Fatal("expected serve extra args error")
	}
	if _, _, err := parseHealthcheckFlags([]string{"-port", "0"}); err == nil {
		t.Fatal("expected invalid port error")
	}
	if _, _, err := parseHealthcheckFlags([]string{"-timeout", "0s"}); err == nil {
		t.Fatal("expected invalid timeout error")
	}
	if _, _, err := parseHealthcheckFlags([]string{"extra"}); err == nil {
		t.Fatal("expected positional args error")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/readyz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	parsed, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("url.Parse: %v", err)
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil {
		t.Fatalf("strconv.Atoi: %v", err)
	}
	if hcErr := run(t.Context(), []string{"healthcheck", "-port", strconv.Itoa(port), "-timeout", "2s"}, &out); hcErr != nil {
		t.Fatalf("run(healthcheck) error: %v", hcErr)
	}
	if probeErr := probeReadyzEndpoint(t.Context(), srv.URL+"/other", time.Second); probeErr == nil {
		t.Fatal("expected 503 healthcheck probe error")
	}

	uid, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}
	if _, authErr := (unconfiguredAuthorizer{}).AuthorizeAction(t.Context(), domain.Actor{UserID: uid}, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SYSADMIN_EXECUTE_ACTION, nil, true); !errors.Is(authErr, domain.ErrPermissionDenied) {
		t.Fatalf("unconfiguredAuthorizer err = %v, want ErrPermissionDenied", authErr)
	}

	adminStub := &stubAdminSrv{addr: "127.0.0.1:0"}
	grpcStub := newStubGRPCSrv("127.0.0.1:0")
	relayStub := &stubWorker{}
	natsDrained := false

	app := &registryApp{
		adminServer:      adminStub,
		grpcServer:       grpcStub,
		outboxRelay:      relayStub,
		drainNATS:        func() error { natsDrained = true; return nil },
		outboxStreamName: svccfg.DefaultOutboxStreamName,
		shutdownTimeout:  2 * time.Second,
	}
	if runErr := app.run(t.Context()); runErr != nil {
		t.Fatalf("registryApp.run() error: %v", runErr)
	}
	if !grpcStub.notServing || !grpcStub.shut || !adminStub.shut || !relayStub.started || !relayStub.stopped || !natsDrained {
		t.Fatal("expected complete ordered shutdown sequence on registryApp")
	}

	wiring, err := wireUpstreamClients(t.Context(), svccfg.Config{
		Service: sharedcfg.ServiceInfo{Environment: sharedcfg.EnvironmentLocal},
	}, "0.1.0", nil, nil)
	if err != nil {
		t.Fatalf("wireUpstreamClients(local) error: %v", err)
	}
	if wiring.closeConns != nil {
		wiring.closeConns()
	}

	// Verify wireUpstreamClients with USER_ADMIN_GRPC_TARGET configured & closed cleanly.
	uaWiring, uaErr := wireUpstreamClients(t.Context(), svccfg.Config{
		Service: sharedcfg.ServiceInfo{Environment: sharedcfg.EnvironmentLocal},
		Upstreams: svccfg.UpstreamClientsConfig{
			UserAdminTarget: "127.0.0.1:50051",
			CallTimeout:     2 * time.Second,
		},
	}, "0.1.0", nil, nil)
	if uaErr != nil {
		t.Fatalf("wireUpstreamClients(target) error: %v", uaErr)
	}
	uaWiring.closeConns()

	// Verify observability init & readiness probe registration with an empty KeyRing.
	logger, rt, stopTel, telErr := initObservability(t.Context(), svccfg.Config{
		Service: sharedcfg.ServiceInfo{Name: "chat-world-registry", Namespace: "chat", Environment: sharedcfg.EnvironmentLocal},
		Server:  sharedcfg.ServerConfig{Host: "127.0.0.1", AdminPort: 9090},
		Log:     sharedcfg.LogConfig{Level: "info", Format: "json"},
		Telemetry: sharedcfg.TelemetryConfig{
			AdminPort:         9090,
			ShutdownTimeout:   5 * time.Second,
			OTLPTLSMinVersion: "1.3",
			TraceSampleRatio:  1.0,
			MetricsEnabled:    true,
		},
	}, sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-18"))
	if telErr != nil || logger == nil || rt == nil {
		t.Fatalf("initObservability error: %v", telErr)
	}
	defer stopTel()

	dek, dekErr := sharedcrypto.GenerateDEK()
	if dekErr != nil {
		t.Fatalf("GenerateDEK() error: %v", dekErr)
	}
	activeRing, ringErr := sharedcrypto.NewKeyRing(sharedcrypto.KeyEntry{
		Version:   1,
		DEK:       dek,
		Algorithm: sharedcrypto.AlgAES256GCM,
		Status:    sharedcrypto.KeyStatusActive,
	})
	sharedcrypto.ZeroBytes(dek)
	if ringErr != nil {
		t.Fatalf("NewKeyRing() error: %v", ringErr)
	}
	defer activeRing.Zeroize()
	if regErr := registerReadinessChecks(rt, nil, stubNATS{connected: true}, activeRing); regErr != nil {
		t.Fatalf("registerReadinessChecks error: %v", regErr)
	}

	// Verify admin HTTP /readyz probe end-to-end (fails on nil pool check -> 503, then exercises probe loop).
	adminSrv, adminErr := rt.NewAdminServer(nil)
	if adminErr != nil {
		t.Fatalf("NewAdminServer error: %v", adminErr)
	}
	adminLn, grpcLn, bindErr := bindServerListeners(t.Context(), "127.0.0.1:0", "127.0.0.1:0")
	if bindErr != nil {
		t.Fatalf("bindServerListeners error: %v", bindErr)
	}
	if closeErr := grpcLn.Close(); closeErr != nil {
		t.Fatalf("grpcLn.Close() error: %v", closeErr)
	}
	go func() {
		if serveErr := adminSrv.Serve(adminLn); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			t.Logf("adminSrv.Serve exited: %v", serveErr)
		}
	}()
	defer func() {
		if shutErr := adminSrv.Shutdown(t.Context()); shutErr != nil {
			t.Errorf("adminSrv.Shutdown() error: %v", shutErr)
		}
	}()

	// Exercise the registered readiness checks over HTTP (expects 503 because pool is nil in unit mode).
	if readyErr := probeReadyzEndpoint(t.Context(), "http://"+adminLn.Addr().String()+"/readyz", 2*time.Second); readyErr == nil {
		t.Fatal("expected 503 /readyz when postgres pool is nil")
	}

	// Verify start failure cleans up listeners cleanly.
	errApp := &registryApp{
		adminServer:     &stubAdminSrv{addr: "127.0.0.1:0"},
		grpcServer:      newStubGRPCSrv("127.0.0.1:0"),
		outboxRelay:     &stubWorker{startErr: errors.New("relay boom")},
		shutdownTimeout: time.Second,
	}
	if startFail := errApp.run(t.Context()); startFail == nil {
		t.Fatal("expected registryApp.run error when outboxRelay.Start fails")
	}

	// Verify openPoolAndKeyRing fails fast on invalid postgres config without dialing real sockets.
	if _, _, poolErr := openPoolAndKeyRing(t.Context(), sharedcfg.PostgresConfig{Port: 0}, sharedcfg.EnvironmentLocal, sharedcfg.EncryptionConfig{}); poolErr == nil {
		t.Fatal("expected openPoolAndKeyRing validation failure")
	}
	if _, execErr := executeSchemaMigration(t.Context(), svccfg.MigrateConfig{
		Service:  sharedcfg.ServiceInfo{Environment: sharedcfg.EnvironmentLocal},
		Postgres: sharedcfg.PostgresConfig{Port: 0},
		Log:      sharedcfg.LogConfig{Level: "info", Format: "json"},
	}, sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-18")); execErr == nil {
		t.Fatal("expected executeSchemaMigration failure")
	}
}

func TestRunCloudConfigFailFast(t *testing.T) {
	var out bytes.Buffer
	t.Setenv("ENVIRONMENT", "prod")
	if migErr := run(t.Context(), []string{"migrate"}, &out); migErr == nil {
		t.Fatal("expected run(migrate) cloud config failure")
	}
	if bootErr := run(t.Context(), []string{"bootstrap"}, &out); bootErr == nil {
		t.Fatal("expected run(bootstrap) cloud config failure")
	}
	if serveErr := run(t.Context(), []string{"serve"}, &out); serveErr == nil {
		t.Fatal("expected run(serve) cloud config failure")
	}
}

type stubNATS struct {
	connected bool
}

func (s stubNATS) IsConnected() bool { return s.connected }
