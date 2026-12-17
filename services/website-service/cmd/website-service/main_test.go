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
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/website-service/internal/config"
	"github.com/ladrost/princesspink/services/website-service/internal/domain"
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

type stubNATSConn struct {
	connected bool
}

func (c stubNATSConn) IsConnected() bool { return c.connected }

func TestRunVersionHealthcheckAndLifecycleHelpers(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	if err := run(t.Context(), []string{"version"}, &out); err != nil {
		t.Fatalf("run(version) error: %v", err)
	}
	if !strings.Contains(out.String(), "website-service version=") {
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
		t.Fatalf("strconv.Atoi port: %v", err)
	}

	if hcErr := run(t.Context(), []string{"healthcheck", "-port", strconv.Itoa(port)}, &out); hcErr != nil {
		t.Fatalf("run(healthcheck) error: %v", hcErr)
	}
	if probeErr := probeReadyzEndpoint(t.Context(), srv.URL+"/fail", time.Second); probeErr == nil {
		t.Fatal("expected non-200 probeReadyzEndpoint error")
	}

	if _, authErr := (unconfiguredAuthorizer{}).AuthorizeAction(t.Context(), domain.Actor{}, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_UNSPECIFIED, nil, false); !errors.Is(authErr, domain.ErrPermissionDenied) {
		t.Fatalf("unexpected unconfiguredAuthorizer error: %v", authErr)
	}

	rt, err := telemetry.Init(t.Context(), telemetry.Config{
		Service:   sharedcfg.ServiceInfo{Name: "website-service", Namespace: "website", Environment: sharedcfg.EnvironmentLocal},
		Telemetry: sharedcfg.TelemetryConfig{TraceSampleRatio: 0},
		Server:    sharedcfg.ServerConfig{Host: "127.0.0.1", AdminPort: 0},
	}, sharedcfg.NewBuildInfo("0.1.0", "test", "now"))
	if err != nil {
		t.Fatalf("telemetry.Init: %v", err)
	}
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if shutErr := rt.Shutdown(shutCtx); shutErr != nil {
			t.Logf("rt.Shutdown: %v", shutErr)
		}
	}()

	dek, err := sharedcrypto.GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK: %v", err)
	}
	defer sharedcrypto.ZeroBytes(dek)
	ring, err := sharedcrypto.NewKeyRing(sharedcrypto.KeyEntry{Version: 1, Algorithm: sharedcrypto.AlgAES256GCM, Status: sharedcrypto.KeyStatusActive, DEK: dek})
	if err != nil {
		t.Fatalf("NewKeyRing: %v", err)
	}
	defer ring.Zeroize()

	if regErr := registerReadinessChecks(rt, nil, stubNATSConn{connected: true}, ring); regErr != nil {
		t.Fatalf("registerReadinessChecks: %v", regErr)
	}

	runCtx, cancelRun := context.WithCancel(t.Context())
	cancelRun()
	relay := &stubWorker{}
	gdpr := &stubWorker{startErr: errors.New("stream missing yet")}
	natsDrained := false
	grpcStub := &stubGRPCSrv{}
	grpcStub.addr = "127.0.0.1:0"
	app := &websiteApp{
		runtime:          rt,
		adminServer:      &stubAdminSrv{addr: "127.0.0.1:0"},
		grpcServer:       grpcStub,
		outboxRelay:      relay,
		gdprConsumer:     gdpr,
		drainNATS:        func() error { natsDrained = true; return nil },
		outboxStreamName: "WEBSITE_EVENTS",
		shutdownTimeout:  time.Second,
	}
	if runErr := app.run(runCtx); runErr != nil {
		t.Fatalf("websiteApp.run error: %v", runErr)
	}
	if !relay.started || !relay.stopped || !natsDrained || !grpcStub.notServing {
		t.Fatalf("expected full shutdown sequence, relay=%+v nats=%v", relay, natsDrained)
	}

	// Cover initObservability, wireUpstreamClients, and openPoolAndKeyRing validation branches.
	obsCfg := struct {
		log sharedcfg.LogConfig
		svc sharedcfg.ServiceInfo
		tel sharedcfg.TelemetryConfig
		srv sharedcfg.ServerConfig
		pg  sharedcfg.PostgresConfig
		enc sharedcfg.EncryptionConfig
	}{
		log: sharedcfg.LogConfig{Level: "info", Format: "json"},
		svc: sharedcfg.ServiceInfo{Name: "website-service", Namespace: "website", Environment: sharedcfg.EnvironmentLocal},
		tel: sharedcfg.TelemetryConfig{TraceSampleRatio: 0},
		srv: sharedcfg.ServerConfig{Host: "127.0.0.1", AdminPort: 0},
	}
	logger, obsRT, obsCleanup, err := initObservability(t.Context(), svccfg.Config{
		Log:       obsCfg.log,
		Service:   obsCfg.svc,
		Telemetry: obsCfg.tel,
		Server:    obsCfg.srv,
	}, sharedcfg.NewBuildInfo("0.1.0", "test", "now"))
	if err != nil || logger == nil || obsRT == nil {
		t.Fatalf("initObservability: (%v, %v)", obsRT, err)
	}
	wiring, err := wireUpstreamClients(t.Context(), svccfg.Config{
		Service: obsCfg.svc,
		Upstreams: svccfg.UpstreamClientsConfig{
			UserAdminTarget:         "127.0.0.1:50051",
			ChatWorldRegistryTarget: "127.0.0.1:50052",
			CallTimeout:             time.Second,
		},
	}, "0.1.0", obsRT, logger)
	if err != nil {
		t.Fatalf("wireUpstreamClients(local targets): %v", err)
	}
	wiring.closeConns()
	obsCleanup()

	if _, _, err := openPoolAndKeyRing(t.Context(), sharedcfg.PostgresConfig{}, sharedcfg.EnvironmentLocal, sharedcfg.EncryptionConfig{}); err == nil {
		t.Fatal("expected openPoolAndKeyRing error on empty postgres config")
	}

	// Cover drainAndCollectErrors failure path, bindServerListeners failure, and run* invalid env paths.
	if _, _, err := bindServerListeners(t.Context(), "invalid-addr", "127.0.0.1:0"); err == nil {
		t.Fatal("expected bindServerListeners error on invalid admin addr")
	}
	if _, _, err := bindServerListeners(t.Context(), "127.0.0.1:0", "invalid-addr"); err == nil {
		t.Fatal("expected bindServerListeners error on invalid grpc addr")
	}
	failGRPC := &stubGRPCSrv{}
	failGRPC.addr = "127.0.0.1:0"
	failingApp := &websiteApp{
		runtime:     rt,
		adminServer: &stubAdminSrv{addr: "127.0.0.1:0"},
		grpcServer:  failGRPC,
		outboxRelay: &stubWorker{startErr: errors.New("relay boom")},
		drainNATS:   func() error { return errors.New("nats drain boom") },
		logger:      logger,
	}
	if err := failingApp.run(t.Context()); err == nil || !strings.Contains(err.Error(), "start outbox relay") {
		t.Fatalf("expected relay startup error, got %v", err)
	}
	// Run with missing DB/KEK env fails fast in Load* without side effects.
	if err := runMigrate(t.Context(), nil, &out, sharedcfg.NewBuildInfo("0.1.0", "t", "now")); err == nil {
		t.Fatal("expected runMigrate missing env error")
	}
	if err := runBootstrap(t.Context(), nil, &out, sharedcfg.NewBuildInfo("0.1.0", "t", "now")); err == nil {
		t.Fatal("expected runBootstrap missing env error")
	}
	if err := runServe(t.Context(), nil, sharedcfg.NewBuildInfo("0.1.0", "t", "now")); err == nil {
		t.Fatal("expected runServe missing env error")
	}
	_ = uuid.Nil
}
