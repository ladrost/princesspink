// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/outbox"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
	"github.com/ladrost/princesspink/services/user-admin/internal/testkit"
	"github.com/ladrost/princesspink/services/user-admin/internal/transport"
)

func TestRunVersionAndUnknownSubcommand(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	if err := run(context.Background(), []string{"version"}, &buf); err != nil {
		t.Fatalf("run(version) unexpected error: %v", err)
	}
	if !strings.Contains(buf.String(), "user-admin version=") {
		t.Fatalf("unexpected version output: %q", buf.String())
	}

	if err := run(context.Background(), []string{"unknown-cmd"}, &buf); err == nil {
		t.Fatal("expected error for unknown subcommand, got nil")
	}

	if err := run(context.Background(), []string{"bootstrap", "--unexpected"}, &buf); err == nil {
		t.Fatal("expected error when passing unexpected flags to bootstrap")
	}
}

func TestParseAdminRecoverMFAArgs(t *testing.T) {
	t.Parallel()

	validID, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}

	parsed, err := parseAdminRecoverMFAArgs([]string{
		"--admin-uuid=" + validID.String(),
		"--reason=INC-2026-901 two-person hardware key loss",
	})
	if err != nil {
		t.Fatalf("parseAdminRecoverMFAArgs valid error: %v", err)
	}
	if parsed.AdminUserID != validID {
		t.Fatalf("AdminUserID = %s, want %s", parsed.AdminUserID, validID)
	}
	if parsed.Reason != "INC-2026-901 two-person hardware key loss" {
		t.Fatalf("Reason = %q", parsed.Reason)
	}

	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "missing both flags", args: nil},
		{name: "invalid uuid", args: []string{"--admin-uuid=not-a-uuid", "--reason=INC-100"}},
		{name: "nil uuid", args: []string{"--admin-uuid=00000000-0000-0000-0000-000000000000", "--reason=INC-100"}},
		{name: "missing reason", args: []string{"--admin-uuid=" + validID.String()}},
		{name: "short reason", args: []string{"--admin-uuid=" + validID.String(), "--reason=no"}},
		{name: "unexpected positional arg", args: []string{"--admin-uuid=" + validID.String(), "--reason=INC-100", "extra"}},
	} {
		if _, badErr := parseAdminRecoverMFAArgs(tc.args); badErr == nil {
			t.Fatalf("%s: expected parse error, got nil", tc.name)
		}
	}
}

func TestParseGdprSweepArgs(t *testing.T) {
	t.Parallel()

	def, err := parseGdprSweepArgs(nil)
	if err != nil {
		t.Fatalf("parseGdprSweepArgs(nil) error: %v", err)
	}
	if !def.Once || def.DryRun {
		t.Fatalf("default gdprSweepFlags = %+v, want {Once:true DryRun:false}", def)
	}

	dry, err := parseGdprSweepArgs([]string{"--dry-run"})
	if err != nil {
		t.Fatalf("parseGdprSweepArgs(--dry-run) error: %v", err)
	}
	if !dry.Once || !dry.DryRun {
		t.Fatalf("--dry-run gdprSweepFlags = %+v, want {Once:true DryRun:true}", dry)
	}

	daemon, err := parseGdprSweepArgs([]string{"--once=false"})
	if err != nil {
		t.Fatalf("parseGdprSweepArgs(--once=false) error: %v", err)
	}
	if daemon.Once || daemon.DryRun {
		t.Fatalf("--once=false gdprSweepFlags = %+v, want {Once:false DryRun:false}", daemon)
	}

	for _, bad := range [][]string{
		{"--dry-run", "--once=false"},
		{"--unknown"},
		{"extra"},
	} {
		if _, badErr := parseGdprSweepArgs(bad); badErr == nil {
			t.Fatalf("expected parseGdprSweepArgs(%v) to fail", bad)
		}
	}
}

func TestRunHealthcheck(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/readyz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	_, portStr, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatalf("SplitHostPort: %v", err)
	}
	var out bytes.Buffer
	if runErr := run(context.Background(), []string{"healthcheck", "--port=" + portStr}, &out); runErr != nil {
		t.Fatalf("run(healthcheck 200) unexpected error: %v", runErr)
	}

	unready := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer unready.Close()
	_, badPort, err := net.SplitHostPort(strings.TrimPrefix(unready.URL, "http://"))
	if err != nil {
		t.Fatalf("SplitHostPort(unready): %v", err)
	}
	if badErr := run(context.Background(), []string{"healthcheck", "--port=" + badPort}, &out); badErr == nil {
		t.Fatal("expected run(healthcheck 503) to fail")
	}

	for _, args := range [][]string{
		{"healthcheck", "--port=0"},
		{"healthcheck", "--timeout=0s"},
		{"healthcheck", "extra"},
	} {
		if badErr := run(context.Background(), args, &out); badErr == nil {
			t.Fatalf("expected %v to fail", args)
		}
	}
}

type memoryRelayBatchStore struct {
	mu      sync.Mutex
	pending []domain.OutboxEvent
}

func (s *memoryRelayBatchStore) enqueue(ev domain.OutboxEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = append(s.pending, ev)
}

func (s *memoryRelayBatchStore) RelayBatch(ctx context.Context, limit int, publishFn func(ctx context.Context, event domain.OutboxEvent) error) (int, error) {
	s.mu.Lock()
	if len(s.pending) == 0 {
		s.mu.Unlock()
		return 0, nil
	}
	n := min(limit, len(s.pending))
	batch := append([]domain.OutboxEvent(nil), s.pending[:n]...)
	s.mu.Unlock()

	published := 0
	for _, ev := range batch {
		if err := publishFn(ctx, ev); err != nil {
			return published, err
		}
		published++
	}

	s.mu.Lock()
	s.pending = s.pending[published:]
	s.mu.Unlock()
	return published, nil
}

type recordingOutboxPublisher struct {
	mu        sync.Mutex
	published []domain.OutboxEvent
}

func (p *recordingOutboxPublisher) Publish(_ context.Context, event domain.OutboxEvent) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.published = append(p.published, event)
	return nil
}

func (p *recordingOutboxPublisher) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.published)
}

func TestServeLifecycleAllSevenServicesAndSIGTERMDrainZeroLeaks(t *testing.T) {
	// Not parallel: measures process goroutines and sends real SIGTERM to os.Getpid().
	h := testkit.NewHarness(t, "", func(cfg *svccfg.Config) {
		cfg.Server.Host = "127.0.0.1"
		cfg.Server.GRPCPort = 0
		cfg.Server.AdminPort = 0
		cfg.Server.ShutdownTimeout = 5 * time.Second
		cfg.Telemetry = sharedcfg.TelemetryConfig{
			MetricsEnabled:   true,
			TraceSampleRatio: 1.0,
			ShutdownTimeout:  5 * time.Second,
		}
		cfg.GDPR.SweepInterval = time.Hour
	})

	buildInfo := sharedcfg.NewBuildInfo("0.1.0-lifecycle", "deadbeef", "2026-12-12T00:00:00Z")
	playerID, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}
	now := h.Now()
	bidx := make([]byte, 48)
	copy(bidx, playerID.String())
	if createErr := h.Store.CreateUser(context.Background(), nil, repository.StoredUser{
		ID:              playerID,
		EmailEnc:        []byte("enc:lifecycle-player@example.org"),
		EmailBidx:       bidx,
		BidxKeyVersion:  1,
		DisplayNameEnc:  []byte("enc:Lifecycle"),
		Role:            domain.RolePlayer,
		Status:          domain.AccountStatusActive,
		PasswordHashEnc: []byte("ppenc1:test-hash"),
		EmailVerifiedAt: &now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}); createErr != nil {
		t.Fatalf("CreateUser: %v", createErr)
	}

	// Register SIGTERM handler before capturing baseline goroutines so Go's
	// process-wide singleton os/signal.loop() is already accounted for.
	sigCtx, stopSig := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stopSig()

	runtime.GC()
	baselineGoroutines := runtime.NumGoroutine()

	rt, err := telemetry.Init(
		context.Background(),
		telemetry.Config{
			Service:   h.Config.Service,
			Telemetry: h.Config.Telemetry,
			Server:    h.Config.Server,
		},
		buildInfo,
		telemetry.WithRegisterGlobals(false),
		telemetry.WithRuntimeMetrics(false),
	)
	if err != nil {
		t.Fatalf("telemetry.Init: %v", err)
	}

	var readyCount atomic.Int32
	if regErr := service.RegisterReadinessChecks(rt, service.ReadinessDependencies{
		PostgresPing: func(_ context.Context) error {
			readyCount.Add(1)
			return nil
		},
		NATSPing:     func(_ context.Context) error { return nil },
		KeyRingCheck: func(_ context.Context) error { return nil },
	}); regErr != nil {
		t.Fatalf("RegisterReadinessChecks: %v", regErr)
	}

	adminSrv, err := rt.NewAdminServer(telemetry.WithAdminAddr("127.0.0.1", 0))
	if err != nil {
		t.Fatalf("rt.NewAdminServer: %v", err)
	}

	svcOpts, err := transport.AllServiceOptions(transport.ServiceSet{
		Auth:           h.AuthService,
		User:           h.UserService,
		Group:          h.GroupService,
		RoleGovernance: h.RoleGovernanceService,
		EcoPolicy:      h.EcoPolicyService,
		Gdpr:           h.GdprService,
		Authorization:  h.AuthorizationService,
	})
	if err != nil {
		t.Fatalf("AllServiceOptions: %v", err)
	}

	grpcSrv, err := transport.NewGRPCServer(
		h.Config,
		buildInfo,
		h.Foundation,
		nil,
		rt,
		append(svcOpts, transport.WithGRPCAddr("127.0.0.1", 0))...,
	)
	if err != nil {
		t.Fatalf("NewGRPCServer: %v", err)
	}

	batchStore := &memoryRelayBatchStore{}
	outboxPub := &recordingOutboxPublisher{}
	relay, err := outbox.NewRelay(batchStore, outboxPub, svccfg.OutboxConfig{
		PollInterval:   time.Hour,
		BatchSize:      10,
		PublishTimeout: 2 * time.Second,
		StreamName:     outbox.DefaultGovernanceStreamName,
	}, nil, rt)
	if err != nil {
		t.Fatalf("outbox.NewRelay: %v", err)
	}

	var natsDrained atomic.Bool

	type addrs struct {
		admin string
		grpc  string
	}
	readyCh := make(chan addrs, 1)
	doneCh := make(chan error, 1)

	go func() {
		doneCh <- runServeLifecycle(sigCtx, serveLifecycleConfig{
			Runtime:          rt,
			AdminServer:      adminSrv,
			GRPCServer:       grpcSrv,
			OutboxRelay:      relay,
			GdprSweeper:      h.GdprSweeper,
			DrainNATS:        func() error { natsDrained.Store(true); return nil },
			ShutdownTimeout:  h.Config.Server.ShutdownTimeout,
			OutboxStreamName: outbox.DefaultGovernanceStreamName,
			OnReady: func(adminAddr, grpcAddr string) {
				readyCh <- addrs{admin: adminAddr, grpc: grpcAddr}
			},
		})
	}()

	var bound addrs
	select {
	case bound = <-readyCh:
	case earlyErr := <-doneCh:
		t.Fatalf("runServeLifecycle exited before ready: %v", earlyErr)
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for runServeLifecycle OnReady")
	}

	// Verify HTTP /healthz, /readyz, and /metrics while running.
	httpClient := &http.Client{Timeout: 3 * time.Second}
	for _, tc := range []struct {
		path string
		want int
	}{
		{path: "/healthz", want: http.StatusOK},
		{path: "/readyz", want: http.StatusOK},
		{path: "/metrics", want: http.StatusOK},
	} {
		req, reqErr := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+bound.admin+tc.path, http.NoBody)
		if reqErr != nil {
			t.Fatalf("NewRequest(%s): %v", tc.path, reqErr)
		}
		resp, doErr := httpClient.Do(req)
		if doErr != nil {
			t.Fatalf("GET %s error: %v", tc.path, doErr)
		}
		_, readErr := io.Copy(io.Discard, resp.Body)
		closeErr := resp.Body.Close()
		if readErr != nil {
			t.Fatalf("read %s response body: %v", tc.path, readErr)
		}
		if closeErr != nil {
			t.Fatalf("close %s response body: %v", tc.path, closeErr)
		}
		if resp.StatusCode != tc.want {
			t.Fatalf("GET %s = %d, want %d", tc.path, resp.StatusCode, tc.want)
		}
	}
	if readyCount.Load() == 0 {
		t.Fatal("expected /readyz to invoke readiness dependency checks")
	}

	// Verify all 7 gRPC services are SERVING and AuthorizationService responds cleanly.
	conn, err := grpc.NewClient(bound.grpc, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("grpc.NewClient: %v", err)
	}
	healthClient := healthpb.NewHealthClient(conn)
	for _, svcName := range []string{
		useradminv1.AuthService_ServiceDesc.ServiceName,
		useradminv1.UserService_ServiceDesc.ServiceName,
		useradminv1.GroupService_ServiceDesc.ServiceName,
		useradminv1.RoleGovernanceService_ServiceDesc.ServiceName,
		useradminv1.EcoPolicyService_ServiceDesc.ServiceName,
		useradminv1.GdprService_ServiceDesc.ServiceName,
		useradminv1.AuthorizationService_ServiceDesc.ServiceName,
	} {
		hc, hcErr := healthClient.Check(context.Background(), &healthpb.HealthCheckRequest{Service: svcName})
		if hcErr != nil || hc.GetStatus() != healthpb.HealthCheckResponse_SERVING {
			t.Fatalf("Health.Check(%q) = (%v, %v), want SERVING", svcName, hc, hcErr)
		}
	}

	authzClient := useradminv1.NewAuthorizationServiceClient(conn)
	authzResp, err := authzClient.AuthorizeAction(context.Background(), &useradminv1.AuthorizeActionRequest{
		Actor:  &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: playerID.String()}},
		Action: useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_PORTAL_VIEW_STATUS,
	})
	if err != nil || !authzResp.GetAllowed() {
		t.Fatalf("AuthorizeAction over lifecycle server = (%+v, %v), want allowed", authzResp, err)
	}
	if closeErr := conn.Close(); closeErr != nil {
		t.Fatalf("conn.Close: %v", closeErr)
	}

	// Enqueue one pending outbox event and verify graceful drain flushes it on SIGTERM.
	evID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7 outbox event: %v", err)
	}
	batchStore.enqueue(domain.OutboxEvent{
		ID:        evID,
		Subject:   "user.lifecycle.checked",
		Payload:   []byte(`{"ok":true}`),
		CreatedAt: time.Now().UTC(),
	})

	if killErr := syscall.Kill(os.Getpid(), syscall.SIGTERM); killErr != nil {
		t.Fatalf("syscall.Kill(SIGTERM): %v", killErr)
	}

	select {
	case lifecycleErr := <-doneCh:
		if lifecycleErr != nil {
			t.Fatalf("runServeLifecycle returned error: %v", lifecycleErr)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for SIGTERM graceful drain")
	}

	if rt.Probes().IsReady() {
		t.Fatal("expected Telemetry Runtime probes to be marked not ready after SIGTERM drain")
	}
	if grpcSrv.IsServing() {
		t.Fatal("expected gRPC server health to be marked NOT_SERVING after SIGTERM drain")
	}
	if outboxPub.count() != 1 {
		t.Fatalf("outbox published count = %d, want 1 flushed during graceful drain", outboxPub.count())
	}
	if !natsDrained.Load() {
		t.Fatal("expected DrainNATS callback to run during graceful drain")
	}

	if shutErr := rt.Shutdown(context.Background()); shutErr != nil {
		t.Fatalf("rt.Shutdown: %v", shutErr)
	}
	stopSig()

	// Allow HTTP idle connection / runtime cleanup goroutines to wind down and verify zero leaks.
	httpClient.CloseIdleConnections()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runtime.GC()
		if runtime.NumGoroutine() <= baselineGoroutines {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	buf := make([]byte, 64<<10)
	n := runtime.Stack(buf, true)
	t.Fatalf("goroutine leak detected: after=%d > baseline=%d\n%s", runtime.NumGoroutine(), baselineGoroutines, string(buf[:n]))
}

func TestRunHealthcheckAndCLISubcommandErrors(t *testing.T) {
	for _, args := range [][]string{
		{"--port=0"},
		{"--timeout=0s"},
		{"extra"},
	} {
		if err := runHealthcheck(context.Background(), args); err == nil {
			t.Fatalf("runHealthcheck(%v) expected error", args)
		}
	}

	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer failSrv.Close()
	if err := run(context.Background(), []string{"healthcheck", "--port=" + strings.TrimPrefix(failSrv.URL, "http://127.0.0.1:")}, io.Discard); err == nil {
		t.Fatal("expected non-200 healthcheck error")
	}

	// Ensure CLI entrypoints fail cleanly when required DB/KEK env vars are absent.
	t.Setenv("DB_HOST", "")
	t.Setenv("USER_ADMIN_KEK_FILE", "")
	t.Setenv("USER_ADMIN_KEK", "")
	t.Setenv("BOOTSTRAP_ADMIN_EMAIL_FILE", "")

	var buf bytes.Buffer
	if err := run(context.Background(), []string{"migrate"}, &buf); err == nil {
		t.Fatal("expected run(migrate) error without DB env")
	}
	if err := run(context.Background(), []string{"bootstrap"}, &buf); err == nil {
		t.Fatal("expected run(bootstrap) error without DB/KEK env")
	}
	uid, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}
	if recErr := run(context.Background(), []string{"admin-recover-mfa", "--admin-uuid=" + uid.String(), "--reason=INC-2026-test"}, &buf); recErr == nil {
		t.Fatal("expected run(admin-recover-mfa) error without DB env")
	}
	if swErr := run(context.Background(), []string{"gdpr-sweep", "--once=true", "--dry-run=true"}, &buf); swErr == nil {
		t.Fatal("expected run(gdpr-sweep) error without DB env")
	}
	if srvErr := run(context.Background(), []string{"serve"}, &buf); srvErr == nil {
		t.Fatal("expected run(serve) error without env")
	}

	// Verify cliStorage.Close handles zero-value safely.
	(&cliStorage{}).Close()

	// Verify runServeLifecycle returns errors cleanly for invalid listener addresses
	// and when the outbox relay fails to start.
	for _, tc := range []struct {
		name  string
		admin string
		grpc  string
		relay serveOutboxRelay
	}{
		{name: "invalid admin addr", admin: "invalid-addr", grpc: "127.0.0.1:0"},
		{name: "invalid grpc addr", admin: "127.0.0.1:0", grpc: "invalid-addr"},
		{name: "relay start failure", admin: "127.0.0.1:0", grpc: "127.0.0.1:0", relay: failingOutboxRelay{}},
	} {
		if lcErr := runServeLifecycle(context.Background(), serveLifecycleConfig{
			AdminServer: stubLifecycleServer{addr: tc.admin},
			GRPCServer:  stubLifecycleServer{addr: tc.grpc},
			OutboxRelay: tc.relay,
			DrainNATS:   func() error { return nil },
		}); lcErr == nil {
			t.Fatalf("%s: expected runServeLifecycle error", tc.name)
		}
	}
}

type stubLifecycleServer struct {
	addr string
}

func (s stubLifecycleServer) Addr() string              { return s.addr }
func (stubLifecycleServer) Serve(ln net.Listener) error { return ln.Close() }
func (stubLifecycleServer) Shutdown(context.Context) error {
	return nil
}
func (stubLifecycleServer) MarkNotServing() {}

type failingOutboxRelay struct{}

func (failingOutboxRelay) Start(context.Context) error    { return errors.New("relay start failed") }
func (failingOutboxRelay) Shutdown(context.Context) error { return nil }

func TestOpenUpstreamClientsAndCleanup(t *testing.T) {
	t.Parallel()

	// Unconfigured local targets return FailClosedCharacterOwnershipVerifier and zero collectors.
	emptyCfg := svccfg.Config{
		Service: sharedcfg.ServiceInfo{Environment: sharedcfg.EnvironmentLocal},
	}
	v0, cols0, conns0, err := openUpstreamClients(emptyCfg, "0.2.0-test", nil, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("openUpstreamClients(empty local): %v", err)
	}
	if len(cols0) != 0 || len(conns0) != 0 {
		t.Fatalf("expected 0 collectors and 0 conns, got cols=%d conns=%d", len(cols0), len(conns0))
	}
	if _, ok := v0.(service.FailClosedCharacterOwnershipVerifier); !ok {
		t.Fatalf("expected FailClosedCharacterOwnershipVerifier, got %T", v0)
	}

	// Configured local targets wire CharacterRegistryOwnershipVerifier + 3 collectors cleanly.
	fullCfg := svccfg.Config{
		Service: sharedcfg.ServiceInfo{Environment: sharedcfg.EnvironmentLocal},
		Upstreams: svccfg.UpstreamClientsConfig{
			CharacterRegistryTarget:      "127.0.0.1:50054",
			ChatServiceTarget:            "127.0.0.1:50053",
			WebsiteServiceTarget:         "127.0.0.1:50052",
			CharacterRegistryCallTimeout: 2 * time.Second,
			ExportCollectorCallTimeout:   2 * time.Second,
		},
	}
	v1, cols1, conns1, err := openUpstreamClients(fullCfg, "0.2.0-test", nil, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("openUpstreamClients(full local): %v", err)
	}
	if _, ok := v1.(*service.CharacterRegistryOwnershipVerifier); !ok {
		t.Fatalf("expected *CharacterRegistryOwnershipVerifier, got %T", v1)
	}
	if len(cols1) != 3 || len(conns1) != 3 {
		t.Fatalf("expected 3 collectors and 3 conns, got cols=%d conns=%d", len(cols1), len(conns1))
	}
	closeUpstreamConns(context.Background(), append(conns1, nil), slog.New(slog.DiscardHandler))

	// Cloud environment missing TLS materials fails fast during client creation.
	badCloudCfg := fullCfg
	badCloudCfg.Service.Environment = sharedcfg.EnvironmentProd
	badCloudCfg.Server.TLSEnabled = false
	if _, _, _, badErr := openUpstreamClients(badCloudCfg, "0.2.0-test", nil, slog.New(slog.DiscardHandler)); badErr == nil {
		t.Fatal("expected insecure cloud dial failure")
	}
}
