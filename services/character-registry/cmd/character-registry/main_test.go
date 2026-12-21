// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/telemetry"
	svccfg "github.com/ladrost/princesspink/services/character-registry/internal/config"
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

func TestRunVersionHealthcheckAndLifecycleHelpers(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	if err := run(t.Context(), []string{"version"}, &out); err != nil {
		t.Fatalf("version subcommand: %v", err)
	}
	if !strings.Contains(out.String(), "character-registry version=") {
		t.Fatalf("unexpected version output: %q", out.String())
	}

	for _, badArgs := range [][]string{
		{"unknown"},
		{"migrate", "extra"},
		{"serve", "extra"},
	} {
		if err := run(t.Context(), badArgs, &out); err == nil {
			t.Fatalf("expected error for args %v", badArgs)
		}
	}

	if _, _, err := parseHealthcheckFlags([]string{"-port", "0"}); err == nil {
		t.Fatal("expected invalid port error")
	}
	if _, _, err := parseHealthcheckFlags([]string{"-timeout", "0s"}); err == nil {
		t.Fatal("expected invalid timeout error")
	}
	if _, _, err := parseHealthcheckFlags([]string{"--unknown"}); err == nil {
		t.Fatal("expected flag parse error")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/readyz" {
			w.WriteHeader(http.StatusOK)
			if _, err := w.Write([]byte(`{"status":"ready"}`)); err != nil {
				t.Errorf("write healthcheck body: %v", err)
			}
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
	if err := runHealthcheck(t.Context(), []string{"-port", strconv.Itoa(port), "-timeout", "2s"}); err != nil {
		t.Fatalf("runHealthcheck(/readyz): %v", err)
	}
	if err := probeReadyzEndpoint(t.Context(), srv.URL+"/fail", time.Second); err == nil {
		t.Fatal("expected non-200 probeReadyzEndpoint error")
	}
}

func TestRegistryAppRunAndDrainAndCommandLogger(t *testing.T) {
	t.Parallel()

	logger, err := newCommandLogger(
		sharedcfg.LogConfig{Level: "info", Format: "json"},
		sharedcfg.ServiceInfo{Name: "character-registry", Namespace: "character-sheet", Environment: sharedcfg.EnvironmentLocal},
		sharedcfg.NewBuildInfo("0.1.0", "abc", "2026-12-21T00:00:00Z"),
	)
	if err != nil {
		t.Fatalf("newCommandLogger: %v", err)
	}

	rt, err := telemetry.Init(
		t.Context(),
		telemetry.Config{
			Service: sharedcfg.ServiceInfo{Name: "character-registry", Namespace: "character-sheet", Environment: sharedcfg.EnvironmentLocal},
			Telemetry: sharedcfg.TelemetryConfig{
				AdminPort:         9090,
				ShutdownTimeout:   2 * time.Second,
				TraceSampleRatio:  1.0,
				OTLPTLSMinVersion: "1.3",
			},
			Server: sharedcfg.ServerConfig{Host: "127.0.0.1", HTTPPort: 8080, GRPCPort: 50051, AdminPort: 9090, ReadTimeout: time.Second, WriteTimeout: time.Second, IdleTimeout: time.Second, ShutdownTimeout: time.Second},
		},
		sharedcfg.NewBuildInfo("0.1.0", "abc", "2026-12-21T00:00:00Z"),
		telemetry.WithLogger(logger),
	)
	if err != nil {
		t.Fatalf("telemetry.Init: %v", err)
	}
	defer func() {
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer shutCancel()
		if shutErr := rt.Shutdown(shutCtx); shutErr != nil {
			t.Errorf("rt.Shutdown: %v", shutErr)
		}
	}()

	drainedNATS := false
	adminStub := &stubAdminSrv{addr: "127.0.0.1:0"}
	grpcStub := &stubGRPCSrv{}
	grpcStub.addr = "127.0.0.1:0"
	workerStub := &stubWorker{}
	govStub := &stubWorker{}
	sweepStub := &stubWorker{}

	app := &registryApp{
		runtime:            rt,
		adminServer:        adminStub,
		grpcServer:         grpcStub,
		outboxRelay:        workerStub,
		governanceConsumer: govStub,
		transferSweeper:    sweepStub,
		drainNATS:          func() error { drainedNATS = true; return nil },
		logger:             logger,
		shutdownTimeout:    2 * time.Second,
	}

	runCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if runErr := app.run(runCtx); runErr != nil {
		t.Fatalf("app.run: %v", runErr)
	}
	if !adminStub.shut || !grpcStub.shut || !grpcStub.notServing || !workerStub.started || !workerStub.stopped || !govStub.started || !govStub.stopped || !sweepStub.started || !sweepStub.stopped || !drainedNATS {
		t.Fatalf("expected full ordered drain lifecycle, got admin=%v grpc=%v notServing=%v worker=(%v,%v) gov=(%v,%v) sweep=(%v,%v) nats=%v",
			adminStub.shut, grpcStub.shut, grpcStub.notServing, workerStub.started, workerStub.stopped, govStub.started, govStub.stopped, sweepStub.started, sweepStub.stopped, drainedNATS)
	}

	// Verify openUpstreamClients builds fail-closed and configured clients cleanly in local mode.
	var cleanups []func()
	_, _, _, _, _, upErr := openUpstreamClients(t.Context(), svccfg.Config{
		Service: sharedcfg.ServiceInfo{Name: "character-registry", Namespace: "character-sheet", Environment: sharedcfg.EnvironmentLocal},
		Upstreams: svccfg.UpstreamClientsConfig{
			UserAdminTarget:   "127.0.0.1:50051",
			ChatServiceTarget: "127.0.0.1:50052",
			CallTimeout:       time.Second,
			ChatCallTimeout:   time.Second,
		},
	}, "0.1.0", rt, logger, &cleanups)
	if upErr != nil {
		t.Fatalf("openUpstreamClients: %v", upErr)
	}
	for _, fn := range cleanups {
		fn()
	}

	// Also verify LoadMigrate fails cleanly when required DB env is absent.
	if _, loadErr := svccfg.LoadMigrate(t.Context(), sharedcfg.WithLookupEnv(func(string) (string, bool) { return "", false })); loadErr == nil {
		t.Fatal("expected LoadMigrate validation error on empty env")
	}
}
