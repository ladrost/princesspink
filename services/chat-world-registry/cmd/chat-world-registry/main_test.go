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

func TestCLIDispatchAndHealthcheck(t *testing.T) {
	t.Parallel()

	t.Run("version", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		if err := run(t.Context(), []string{"version"}, &out); err != nil {
			t.Fatalf("run(version) error: %v", err)
		}
		if !strings.Contains(out.String(), "chat-world-registry version=") {
			t.Fatalf("unexpected version output: %q", out.String())
		}
	})

	t.Run("invalid_subcommands_and_flags", func(t *testing.T) {
		t.Parallel()
		for _, argv := range [][]string{
			{"unknown-cmd"},
			{"migrate", "extra"},
			{"bootstrap", "extra"},
			{"serve", "extra"},
		} {
			var out bytes.Buffer
			if err := run(t.Context(), argv, &out); err == nil {
				t.Fatalf("run(%v) expected error", argv)
			}
		}
		for _, flags := range [][]string{
			{"-port", "0"},
			{"-timeout", "0s"},
			{"extra"},
		} {
			if _, _, err := parseReadinessTarget(flags); err == nil {
				t.Fatalf("parseReadinessTarget(%v) expected error", flags)
			}
		}
	})

	t.Run("http_readiness_probe", func(t *testing.T) {
		t.Parallel()
		mux := http.NewServeMux()
		mux.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
		mux.HandleFunc("/other", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		})
		srv := httptest.NewServer(mux)
		defer srv.Close()

		_, portStr, err := net.SplitHostPort(srv.Listener.Addr().String())
		if err != nil {
			t.Fatalf("SplitHostPort: %v", err)
		}
		var out bytes.Buffer
		if hcErr := run(t.Context(), []string{"healthcheck", "-port", portStr, "-timeout", "2s"}, &out); hcErr != nil {
			t.Fatalf("run(healthcheck) error: %v", hcErr)
		}
		if probeErr := checkHTTPReadiness(t.Context(), srv.URL+"/other", time.Second); probeErr == nil {
			t.Fatal("expected 503 healthcheck probe error")
		}
	})
}

func TestRegistryLifecycleAndWiring(t *testing.T) {
	t.Parallel()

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

	closers := &closerStack{}
	defer closers.closeAll()

	if _, authzErr := openUserAdminAuthorizer(t.Context(), svccfg.Config{
		Service: sharedcfg.ServiceInfo{Environment: sharedcfg.EnvironmentLocal},
	}, "0.1.0", nil, nil, closers); authzErr != nil {
		t.Fatalf("openUserAdminAuthorizer(local) error: %v", authzErr)
	}
	if _, uaErr := openUserAdminAuthorizer(t.Context(), svccfg.Config{
		Service: sharedcfg.ServiceInfo{Environment: sharedcfg.EnvironmentLocal},
		Upstreams: svccfg.UpstreamClientsConfig{
			UserAdminTarget: "127.0.0.1:50051",
			CallTimeout:     2 * time.Second,
		},
	}, "0.1.0", nil, nil, closers); uaErr != nil {
		t.Fatalf("openUserAdminAuthorizer(target) error: %v", uaErr)
	}

	logger, rt, telErr := setupObservability(t.Context(), svccfg.Config{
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
	}, sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-18"), closers)
	if telErr != nil || logger == nil || rt == nil {
		t.Fatalf("setupObservability error: %v", telErr)
	}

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
	closers.add(activeRing.Zeroize)
	if regErr := registerReadinessChecks(rt, nil, stubNATS{connected: true}, activeRing); regErr != nil {
		t.Fatalf("registerReadinessChecks error: %v", regErr)
	}

	adminSrv, adminErr := rt.NewAdminServer(nil)
	if adminErr != nil {
		t.Fatalf("NewAdminServer error: %v", adminErr)
	}
	adminLn, bindErr := openTCPListener(t.Context(), "admin", "127.0.0.1:0")
	if bindErr != nil {
		t.Fatalf("openTCPListener error: %v", bindErr)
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

	if readyErr := checkHTTPReadiness(t.Context(), "http://"+adminLn.Addr().String()+"/readyz", 2*time.Second); readyErr == nil {
		t.Fatal("expected 503 /readyz when postgres pool is nil")
	}

	errApp := &registryApp{
		adminServer:     &stubAdminSrv{addr: "127.0.0.1:0"},
		grpcServer:      newStubGRPCSrv("127.0.0.1:0"),
		outboxRelay:     &stubWorker{startErr: errors.New("relay boom")},
		shutdownTimeout: time.Second,
	}
	if startFail := errApp.run(t.Context()); startFail == nil {
		t.Fatal("expected registryApp.run error when outboxRelay.Start fails")
	}

	if _, _, _, _, dpErr := openEncryptedDataPlane(t.Context(), sharedcfg.PostgresConfig{Port: 0}, sharedcfg.EnvironmentLocal, sharedcfg.EncryptionConfig{}, closers); dpErr == nil {
		t.Fatal("expected openEncryptedDataPlane validation failure")
	}
	if _, execErr := migrateChatSchema(t.Context(), svccfg.MigrateConfig{
		Service:  sharedcfg.ServiceInfo{Environment: sharedcfg.EnvironmentLocal},
		Postgres: sharedcfg.PostgresConfig{Port: 0},
		Log:      sharedcfg.LogConfig{Level: "info", Format: "json"},
	}, sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-18")); execErr == nil {
		t.Fatal("expected migrateChatSchema failure")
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
