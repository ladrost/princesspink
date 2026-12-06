// SPDX-License-Identifier: BSD-3-Clause

package telemetry_test

import (
	"context"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/config/configtest"
	"github.com/ladrost/princesspink/libs/telemetry"
)

func TestHealthzAndReadyzProbesAndMarkNotReadyDrain(t *testing.T) {
	ctx := context.Background()
	rt, err := telemetry.Init(
		ctx,
		telemetry.Config{
			Service: config.ServiceInfo{
				Name:        "user-admin",
				Namespace:   "user-admin",
				Environment: config.EnvironmentLocal,
				InstanceID:  "user-admin-0",
			},
			Telemetry: config.TelemetryConfig{
				TraceSampleRatio: 1.0,
				MetricsEnabled:   true,
				AdminPort:        9090,
				ShutdownTimeout:  5 * time.Second,
			},
		},
		config.NewBuildInfo("0.4.2", "c0ffee1", "2026-12-03T10:30:00Z"),
		telemetry.WithRegisterGlobals(false),
		telemetry.WithProbeReadinessTimeout(250*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("Init() error: %v", err)
	}
	defer func() {
		if shutErr := rt.Shutdown(ctx); shutErr != nil {
			t.Errorf("Shutdown() error: %v", shutErr)
		}
	}()

	// Reject invalid check registrations.
	if regErr := rt.RegisterReadinessCheck("", func(context.Context) error { return nil }); !errors.Is(regErr, telemetry.ErrInvalidReadinessCheck) {
		t.Fatalf("RegisterReadinessCheck(empty) = %v, want ErrInvalidReadinessCheck", regErr)
	}
	if regErr := rt.RegisterReadinessCheck("postgres", nil); !errors.Is(regErr, telemetry.ErrInvalidReadinessCheck) {
		t.Fatalf("RegisterReadinessCheck(nil) = %v, want ErrInvalidReadinessCheck", regErr)
	}

	var pgCalls atomic.Int32
	var pgFailing atomic.Bool

	if err := rt.RegisterReadinessCheck("postgres", func(_ context.Context) error {
		pgCalls.Add(1)
		if pgFailing.Load() {
			return errors.New("host=pg.internal port=5432 dbname=pp user=app failed: internal-probe-detail")
		}
		return nil
	}); err != nil {
		t.Fatalf("RegisterReadinessCheck(postgres): %v", err)
	}
	if err := rt.RegisterReadinessCheck("nats", func(_ context.Context) error {
		time.Sleep(40 * time.Millisecond)
		return nil
	}); err != nil {
		t.Fatalf("RegisterReadinessCheck(nats): %v", err)
	}
	if err := rt.RegisterReadinessCheck("sqlite_ref", func(_ context.Context) error {
		time.Sleep(40 * time.Millisecond)
		return nil
	}); err != nil {
		t.Fatalf("RegisterReadinessCheck(sqlite_ref): %v", err)
	}

	handler := rt.AdminHandler()

	// 1. GET /healthz returns process identity and embedded service_version.
	healthRec := httptest.NewRecorder()
	handler.ServeHTTP(healthRec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/healthz", nil))
	if healthRec.Code != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", healthRec.Code)
	}
	var health telemetry.HealthResponse
	if err := json.Unmarshal(healthRec.Body.Bytes(), &health); err != nil {
		t.Fatalf("decode /healthz JSON: %v", err)
	}
	if health.Status != "ok" || health.ServiceName != "user-admin" || health.ServiceVersion != "0.4.2" ||
		health.ServiceNamespace != "user-admin" || health.Environment != "local" ||
		health.ServiceInstanceID != "user-admin-0" || health.GitCommit != "c0ffee1" || health.PID <= 0 {
		t.Errorf("unexpected /healthz payload: %+v", health)
	}

	// 2. Method enforcement (POST -> 405, HEAD -> 200 empty body).
	postRec := httptest.NewRecorder()
	handler.ServeHTTP(postRec, httptest.NewRequestWithContext(ctx, http.MethodPost, "/readyz", nil))
	if postRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /readyz status = %d, want 405", postRec.Code)
	}
	headRec := httptest.NewRecorder()
	handler.ServeHTTP(headRec, httptest.NewRequestWithContext(ctx, http.MethodHead, "/healthz", nil))
	if headRec.Code != http.StatusOK || headRec.Body.Len() != 0 {
		t.Fatalf("HEAD /healthz status=%d bodyLen=%d, want 200 and empty body", headRec.Code, headRec.Body.Len())
	}

	// 3. GET /readyz runs dependency checks in parallel well under startupProbe periodSeconds: 1.
	start := time.Now()
	readyRec := httptest.NewRecorder()
	handler.ServeHTTP(readyRec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/readyz", nil))
	elapsed := time.Since(start)
	if readyRec.Code != http.StatusOK {
		t.Fatalf("GET /readyz status = %d, want 200 (body=%s)", readyRec.Code, readyRec.Body.String())
	}
	if elapsed >= 200*time.Millisecond {
		t.Errorf("parallel /readyz took %s, expected parallel execution < 200ms", elapsed)
	}
	var ready telemetry.ReadinessResponse
	if err := json.Unmarshal(readyRec.Body.Bytes(), &ready); err != nil {
		t.Fatalf("decode /readyz JSON: %v", err)
	}
	if !ready.Ready || ready.Status != "ready" || ready.Checks["postgres"] != "ok" || ready.Checks["nats"] != "ok" {
		t.Errorf("unexpected /readyz payload: %+v", ready)
	}

	// 4. Failing dependency check flips /readyz to 503 without leaking raw error/DSN details.
	pgFailing.Store(true)
	failRec := httptest.NewRecorder()
	handler.ServeHTTP(failRec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/readyz", nil))
	if failRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz with failing postgres status = %d, want 503", failRec.Code)
	}
	if strings.Contains(failRec.Body.String(), "pg.internal") || strings.Contains(failRec.Body.String(), "internal-probe-detail") {
		t.Fatalf("/readyz leaked raw dependency error into response: %s", failRec.Body.String())
	}
	pgFailing.Store(false)

	// 5. Recover healthy state before testing SIGTERM MarkNotReady() 200 -> 503 transition.
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, httptest.NewRequestWithContext(ctx, http.MethodGet, "/readyz", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("GET /readyz recovered status = %d, want 200", rec2.Code)
	}
	if !rt.IsReady() {
		t.Fatal("IsReady() = false before MarkNotReady(), want true")
	}

	callsBeforeDrain := pgCalls.Load()
	rt.MarkNotReady()
	if rt.IsReady() {
		t.Fatal("IsReady() = true after MarkNotReady(), want false")
	}

	drainRec := httptest.NewRecorder()
	handler.ServeHTTP(drainRec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/readyz", nil))
	if drainRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz after MarkNotReady() status = %d, want 503", drainRec.Code)
	}
	var drainResp telemetry.ReadinessResponse
	if err := json.Unmarshal(drainRec.Body.Bytes(), &drainResp); err != nil {
		t.Fatalf("decode draining /readyz JSON: %v", err)
	}
	if drainResp.Ready || drainResp.Status != "draining" {
		t.Errorf("draining /readyz = %+v, want ready=false status=draining", drainResp)
	}
	if pgCalls.Load() != callsBeforeDrain {
		t.Errorf("dependency checks executed after MarkNotReady(): before=%d after=%d", callsBeforeDrain, pgCalls.Load())
	}

	// Liveness (/healthz) must continue returning 200 OK during SIGTERM drain.
	drainHealthRec := httptest.NewRecorder()
	handler.ServeHTTP(drainHealthRec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/healthz", nil))
	if drainHealthRec.Code != http.StatusOK {
		t.Fatalf("GET /healthz during drain status = %d, want 200", drainHealthRec.Code)
	}
}

func TestReadinessHandlesTimeoutAndPanicSafely(t *testing.T) {
	ctx := context.Background()
	probes := telemetry.NewProbeRegistry(
		config.ServiceInfo{
			Name:        "sim-clock",
			Namespace:   "simulation",
			Environment: config.EnvironmentLocal,
		},
		config.NewBuildInfo("0.1.0", "1111111", "2026-12-03T10:00:00Z"),
		telemetry.WithReadinessTimeout(60*time.Millisecond),
	)

	if err := probes.RegisterReadinessCheck("slow_dep", func(checkCtx context.Context) error {
		<-checkCtx.Done()
		return checkCtx.Err()
	}); err != nil {
		t.Fatalf("register slow_dep: %v", err)
	}
	if err := probes.RegisterReadinessCheck("panic_dep", func(context.Context) error {
		panic("unexpected nil driver")
	}); err != nil {
		t.Fatalf("register panic_dep: %v", err)
	}

	start := time.Now()
	rec := httptest.NewRecorder()
	probes.ReadyHandler().ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/readyz", nil))
	elapsed := time.Since(start)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz status = %d, want 503", rec.Code)
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("timed-out /readyz took %s, expected ~60ms bound", elapsed)
	}

	var resp telemetry.ReadinessResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode /readyz JSON: %v", err)
	}
	if resp.Checks["slow_dep"] != "unhealthy" || resp.Checks["panic_dep"] != "unhealthy" {
		t.Errorf("expected both slow_dep and panic_dep unhealthy, got %+v", resp.Checks)
	}
}

func TestAdminServerCloudMTLSFailFastAndHandshake(t *testing.T) {
	pki := configtest.NewTestPKI(t, "telemetry-client")
	ctx := context.Background()

	// Cloud environments must fail fast if TLS or mTLS is disabled on the admin server.
	for _, env := range []config.Environment{config.EnvironmentDev, config.EnvironmentStaging, config.EnvironmentProd} {
		t.Run("cloud_fail_fast/"+env.String(), func(t *testing.T) {
			probes := telemetry.NewProbeRegistry(
				config.ServiceInfo{Name: "user-admin", Namespace: "user-admin", Environment: env},
				config.CurrentBuildInfo(),
			)
			_, err := telemetry.NewAdminServer(
				telemetry.AdminConfig{
					Host:              "127.0.0.1",
					Port:              9090,
					Environment:       env,
					MetricsEnabled:    true,
					MetricsTLSEnabled: true,
					TLSEnabled:        false,
					MTLSEnabled:       false,
				},
				probes,
				nil,
			)
			if !errors.Is(err, telemetry.ErrInsecureCloudConfig) || !errors.Is(err, config.ErrInsecureCloudConfig) {
				t.Fatalf("NewAdminServer(%s, plaintext) err = %v, want ErrInsecureCloudConfig", env, err)
			}
		})
	}

	// Start a real cloud-mode TLS 1.3 + mTLS AdminServer on an ephemeral loopback port.
	rt, err := telemetry.Init(
		ctx,
		telemetry.Config{
			Service: config.ServiceInfo{
				Name:        "user-admin",
				Namespace:   "user-admin",
				Environment: config.EnvironmentProd,
			},
			Telemetry: config.TelemetryConfig{
				OTLPEndpoint:      "https://127.0.0.1:4317",
				OTLPTLSEnabled:    true,
				OTLPMTLSEnabled:   true,
				OTLPTLSMinVersion: "1.3",
				OTLPTLSCertFile:   pki.ClientCertFile,
				OTLPTLSKeyFile:    pki.ClientKeyFile,
				OTLPTLSCAFile:     pki.CACertFile,
				TraceSampleRatio:  1.0,
				MetricsEnabled:    true,
				MetricsTLSEnabled: true,
				AdminPort:         9090,
				ShutdownTimeout:   200 * time.Millisecond,
			},
			Server: config.ServerConfig{
				Host:          "127.0.0.1",
				AdminPort:     9090,
				TLSEnabled:    true,
				MTLSEnabled:   true,
				TLSMinVersion: "1.3",
				TLSCertFile:   pki.ServerCertFile,
				TLSKeyFile:    pki.ServerKeyFile,
				TLSCAFile:     pki.CACertFile,
			},
		},
		config.NewBuildInfo("1.0.0", "abcdef0", "2026-12-03T10:00:00Z"),
		telemetry.WithRegisterGlobals(false),
		telemetry.WithRuntimeMetrics(false),
	)
	if err != nil {
		t.Fatalf("Init(prod) error: %v", err)
	}
	defer func() {
		if shutErr := rt.Shutdown(ctx); shutErr != nil {
			t.Errorf("rt.Shutdown() error: %v", shutErr)
		}
	}()

	srv, err := rt.NewAdminServer(telemetry.WithAdminAddr("127.0.0.1", 0))
	if err != nil {
		t.Fatalf("NewAdminServer(prod mTLS) error: %v", err)
	}
	if !srv.TLSEnabled() || !srv.MTLSEnabled() {
		t.Fatalf("expected TLSEnabled=true MTLSEnabled=true, got %v %v", srv.TLSEnabled(), srv.MTLSEnabled())
	}

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
	}
	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.Serve(ln)
	}()

	caPEM, err := os.ReadFile(pki.CACertFile)
	if err != nil {
		t.Fatalf("read CA cert: %v", err)
	}
	rootPool := x509.NewCertPool()
	if !rootPool.AppendCertsFromPEM(caPEM) {
		t.Fatal("failed to append CA PEM")
	}

	validClientCert, err := tls.LoadX509KeyPair(pki.ClientCertFile, pki.ClientKeyFile)
	if err != nil {
		t.Fatalf("load valid client cert: %v", err)
	}
	untrustedClientCert, err := tls.LoadX509KeyPair(pki.OtherCertFile, pki.OtherKeyFile)
	if err != nil {
		t.Fatalf("load untrusted client cert: %v", err)
	}

	// Valid mTLS TLS 1.3 client succeeds on /healthz, /readyz, and /metrics.
	validClient := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion:   tls.VersionTLS13,
				RootCAs:      rootPool,
				Certificates: []tls.Certificate{validClientCert},
				ServerName:   "localhost",
			},
		},
	}
	defer validClient.CloseIdleConnections()

	baseURL := "https://" + ln.Addr().String()
	for _, path := range []string{"/healthz", "/readyz", "/metrics"} {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+path, nil)
		if reqErr != nil {
			t.Fatalf("new request %s: %v", path, reqErr)
		}
		resp, doErr := validClient.Do(req)
		if doErr != nil {
			t.Fatalf("mTLS GET %s failed: %v", path, doErr)
		}
		if _, copyErr := io.Copy(io.Discard, resp.Body); copyErr != nil {
			t.Fatalf("drain body %s: %v", path, copyErr)
		}
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Fatalf("close body %s: %v", path, closeErr)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("mTLS GET %s status = %d, want 200", path, resp.StatusCode)
		}
		if resp.TLS == nil || resp.TLS.Version != tls.VersionTLS13 {
			t.Errorf("mTLS GET %s negotiated TLS version = %v, want TLS 1.3", path, resp.TLS)
		}
		if resp.TLS != nil && !isTelemetryTestPQCurve(resp.TLS.CurveID) {
			t.Errorf("mTLS GET %s negotiated CurveID = %s, want PQ hybrid curve (ADR-0024)", path, resp.TLS.CurveID)
		}
	}

	// Explicit SecP384r1MLKEM1024 client negotiates SecP384r1MLKEM1024 against AdminServer.
	cnsaClient := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion:       tls.VersionTLS13,
				CurvePreferences: []tls.CurveID{tls.SecP384r1MLKEM1024},
				RootCAs:          rootPool,
				Certificates:     []tls.Certificate{validClientCert},
				ServerName:       "localhost",
			},
		},
	}
	defer cnsaClient.CloseIdleConnections()

	cnsaReq, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/metrics", nil)
	if err != nil {
		t.Fatalf("new SecP384r1MLKEM1024 request: %v", err)
	}
	cnsaResp, err := cnsaClient.Do(cnsaReq)
	if err != nil {
		t.Fatalf("SecP384r1MLKEM1024 GET /metrics failed: %v", err)
	}
	if _, copyErr := io.Copy(io.Discard, cnsaResp.Body); copyErr != nil {
		t.Fatalf("drain SecP384r1MLKEM1024 body: %v", copyErr)
	}
	if closeErr := cnsaResp.Body.Close(); closeErr != nil {
		t.Fatalf("close SecP384r1MLKEM1024 body: %v", closeErr)
	}
	if cnsaResp.TLS == nil || cnsaResp.TLS.CurveID != tls.SecP384r1MLKEM1024 {
		t.Fatalf("SecP384r1MLKEM1024 GET /metrics CurveID = %v, want SecP384r1MLKEM1024", cnsaResp.TLS)
	}

	// Classical-only client (X25519) must be rejected by PQ-enforcing cloud AdminServer.
	classicalClient := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion:       tls.VersionTLS13,
				CurvePreferences: []tls.CurveID{tls.X25519},
				RootCAs:          rootPool,
				Certificates:     []tls.Certificate{validClientCert},
				ServerName:       "localhost",
			},
		},
	}
	defer classicalClient.CloseIdleConnections()

	classicalReq, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/metrics", nil)
	if err != nil {
		t.Fatalf("new classical request: %v", err)
	}
	if resp, doErr := classicalClient.Do(classicalReq); doErr == nil {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Errorf("close classical body: %v", closeErr)
		}
		t.Fatal("expected PQ cloud AdminServer to reject classical-only X25519 client")
	}

	// Client without a client certificate must be rejected by mTLS.
	noCertClient := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS13,
				RootCAs:    rootPool,
				ServerName: "localhost",
			},
		},
	}
	defer noCertClient.CloseIdleConnections()

	noCertReq, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/metrics", nil)
	if err != nil {
		t.Fatalf("new no-cert request: %v", err)
	}
	if resp, doErr := noCertClient.Do(noCertReq); doErr == nil {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Errorf("close no-cert body: %v", closeErr)
		}
		t.Fatal("expected mTLS server to reject client without certificate")
	}

	// Client signed by an untrusted CA must also be rejected by mTLS.
	untrustedClient := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion:   tls.VersionTLS13,
				RootCAs:      rootPool,
				Certificates: []tls.Certificate{untrustedClientCert},
				ServerName:   "localhost",
			},
		},
	}
	defer untrustedClient.CloseIdleConnections()

	untrustedReq, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/metrics", nil)
	if err != nil {
		t.Fatalf("new untrusted request: %v", err)
	}
	if resp, doErr := untrustedClient.Do(untrustedReq); doErr == nil {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Errorf("close untrusted body: %v", closeErr)
		}
		t.Fatal("expected mTLS server to reject client certificate from untrusted CA")
	}

	// Shutdown marks /readyz not-ready and stops Serve cleanly.
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("AdminServer.Shutdown() error: %v", err)
	}
	if srv.IsReady() {
		t.Error("expected AdminServer.IsReady() == false after Shutdown()")
	}
	if err := <-serveErrCh; err != nil {
		t.Fatalf("AdminServer.Serve() returned error after Shutdown: %v", err)
	}
}

func TestAdminServerWithAdminTLSOption(t *testing.T) {
	pki := configtest.NewTestPKI(t, "telemetry-client")

	// Cloud mode with WithAdminTLS(..., mtls=true) enables TLS 1.3 + mTLS.
	cloudProbes := telemetry.NewProbeRegistry(
		config.ServiceInfo{Name: "user-admin", Namespace: "user-admin", Environment: config.EnvironmentStaging},
		config.CurrentBuildInfo(),
	)
	cloudSrv, err := telemetry.NewAdminServer(
		telemetry.AdminConfig{
			Host:           "127.0.0.1",
			Port:           9090,
			Environment:    config.EnvironmentStaging,
			MetricsEnabled: true,
		},
		cloudProbes,
		nil,
		telemetry.WithAdminAddr("127.0.0.1", 0),
		telemetry.WithAdminTLS(pki.ServerCertFile, pki.ServerKeyFile, pki.CACertFile, true),
	)
	if err != nil {
		t.Fatalf("NewAdminServer(WithAdminTLS cloud mTLS) error: %v", err)
	}
	if !cloudSrv.TLSEnabled() || !cloudSrv.MTLSEnabled() {
		t.Fatalf("expected TLSEnabled=true MTLSEnabled=true, got %v %v", cloudSrv.TLSEnabled(), cloudSrv.MTLSEnabled())
	}

	// Cloud mode with WithAdminTLS(..., mtls=false) must fail fast.
	if _, cloudErr := telemetry.NewAdminServer(
		telemetry.AdminConfig{
			Host:           "127.0.0.1",
			Port:           9090,
			Environment:    config.EnvironmentProd,
			MetricsEnabled: true,
		},
		cloudProbes,
		nil,
		telemetry.WithAdminTLS(pki.ServerCertFile, pki.ServerKeyFile, pki.CACertFile, false),
	); !errors.Is(cloudErr, telemetry.ErrInsecureCloudConfig) {
		t.Fatalf("NewAdminServer(WithAdminTLS cloud without mTLS) err = %v, want ErrInsecureCloudConfig", cloudErr)
	}

	// Local mode allows TLS 1.3 without client mTLS via WithAdminTLS(..., mtls=false).
	localProbes := telemetry.NewProbeRegistry(
		config.ServiceInfo{Name: "user-admin", Namespace: "user-admin", Environment: config.EnvironmentLocal},
		config.CurrentBuildInfo(),
	)
	localSrv, err := telemetry.NewAdminServer(
		telemetry.AdminConfig{
			Host:           "127.0.0.1",
			Port:           9090,
			Environment:    config.EnvironmentLocal,
			MetricsEnabled: true,
		},
		localProbes,
		nil,
		telemetry.WithAdminTLS(pki.ServerCertFile, pki.ServerKeyFile, "", false),
	)
	if err != nil {
		t.Fatalf("NewAdminServer(WithAdminTLS local TLS) error: %v", err)
	}
	if !localSrv.TLSEnabled() || localSrv.MTLSEnabled() {
		t.Fatalf("expected TLSEnabled=true MTLSEnabled=false, got %v %v", localSrv.TLSEnabled(), localSrv.MTLSEnabled())
	}
}

func isTelemetryTestPQCurve(id tls.CurveID) bool {
	switch id {
	case tls.SecP384r1MLKEM1024, tls.X25519MLKEM768, tls.SecP256r1MLKEM768, tls.MLKEM1024:
		return true
	default:
		return false
	}
}

func writeMLDSATestPeers(t *testing.T, clientCN string) (caFile, srvCertFile, srvKeyFile, cliCertFile, cliKeyFile string) {
	t.Helper()

	dir := t.TempDir()
	now := time.Now()
	peers := []struct {
		prefix string
		params mldsa.Parameters
		tmpl   x509.Certificate
	}{
		{
			prefix: "server",
			params: mldsa.MLDSA65(),
			tmpl: x509.Certificate{
				SerialNumber:          big.NewInt(101),
				Subject:               pkix.Name{CommonName: "localhost"},
				NotBefore:             now.Add(-time.Hour),
				NotAfter:              now.Add(24 * time.Hour),
				KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
				ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
				BasicConstraintsValid: true,
				IsCA:                  true,
				DNSNames:              []string{"localhost"},
				IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
			},
		},
		{
			prefix: "client",
			params: mldsa.MLDSA87(),
			tmpl: x509.Certificate{
				SerialNumber:          big.NewInt(102),
				Subject:               pkix.Name{CommonName: clientCN},
				NotBefore:             now.Add(-time.Hour),
				NotAfter:              now.Add(24 * time.Hour),
				KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
				ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
				BasicConstraintsValid: true,
				IsCA:                  true,
			},
		},
	}

	var (
		trustBundle []byte
		paths       [2][2]string
	)
	for i, peer := range peers {
		sk, err := mldsa.GenerateKey(peer.params)
		if err != nil {
			t.Fatalf("generate %s %s key: %v", peer.params, peer.prefix, err)
		}
		certDER, err := x509.CreateCertificate(rand.Reader, &peer.tmpl, &peer.tmpl, sk.PublicKey(), sk)
		if err != nil {
			t.Fatalf("create %s %s cert: %v", peer.params, peer.prefix, err)
		}
		keyDER, err := x509.MarshalPKCS8PrivateKey(sk)
		if err != nil {
			t.Fatalf("marshal %s %s key: %v", peer.params, peer.prefix, err)
		}
		certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
		keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
		trustBundle = append(trustBundle, certPEM...)

		paths[i][0] = filepath.Join(dir, peer.prefix+".crt")
		paths[i][1] = filepath.Join(dir, peer.prefix+".key")
		if err := os.WriteFile(paths[i][0], certPEM, 0o600); err != nil {
			t.Fatalf("write %s cert: %v", peer.prefix, err)
		}
		if err := os.WriteFile(paths[i][1], keyPEM, 0o600); err != nil {
			t.Fatalf("write %s key: %v", peer.prefix, err)
		}
	}

	caFile = filepath.Join(dir, "ca.crt")
	if err := os.WriteFile(caFile, trustBundle, 0o600); err != nil {
		t.Fatalf("write ML-DSA trust bundle: %v", err)
	}
	return caFile, paths[0][0], paths[0][1], paths[1][0], paths[1][1]
}

func TestAdminServerCloudMLDSA65AndPQOptOutRejection(t *testing.T) {
	ctx := t.Context()
	caFile, srvCertFile, srvKeyFile, cliCertFile, cliKeyFile := writeMLDSATestPeers(t, "prometheus-scraper")

	// Cloud environments must reject TLSRequirePQ=false fail-fast.
	disablePQ := false
	for _, env := range []config.Environment{config.EnvironmentDev, config.EnvironmentStaging, config.EnvironmentProd} {
		probes := telemetry.NewProbeRegistry(
			config.ServiceInfo{Name: "user-admin", Namespace: "user-admin", Environment: env},
			config.CurrentBuildInfo(),
		)
		if _, err := telemetry.NewAdminServer(
			telemetry.AdminConfig{
				Host:              "127.0.0.1",
				Port:              9090,
				Environment:       env,
				MetricsEnabled:    true,
				MetricsTLSEnabled: true,
				TLSEnabled:        true,
				MTLSEnabled:       true,
				TLSMinVersion:     "1.3",
				TLSCertFile:       srvCertFile,
				TLSKeyFile:        srvKeyFile,
				TLSCAFile:         caFile,
				TLSRequirePQ:      &disablePQ,
			},
			probes,
			nil,
		); !errors.Is(err, telemetry.ErrInsecureCloudConfig) {
			t.Fatalf("NewAdminServer(%s, TLSRequirePQ=false) = %v, want ErrInsecureCloudConfig", env, err)
		}
	}

	// Valid ML-DSA-87/ML-DSA-65 + PQ Hybrid TLS 1.3 scrape on /metrics succeeds.
	rt, err := telemetry.Init(
		ctx,
		telemetry.Config{
			Service: config.ServiceInfo{
				Name:        "user-admin",
				Namespace:   "user-admin",
				Environment: config.EnvironmentProd,
			},
			Telemetry: config.TelemetryConfig{
				OTLPEndpoint:      "https://127.0.0.1:4317",
				OTLPTLSEnabled:    true,
				OTLPMTLSEnabled:   true,
				OTLPTLSMinVersion: "1.3",
				OTLPTLSCertFile:   cliCertFile,
				OTLPTLSKeyFile:    cliKeyFile,
				OTLPTLSCAFile:     caFile,
				TraceSampleRatio:  0.1,
				MetricsEnabled:    true,
				MetricsTLSEnabled: true,
				AdminPort:         9090,
				ShutdownTimeout:   200 * time.Millisecond,
			},
			Server: config.ServerConfig{
				Host:          "127.0.0.1",
				AdminPort:     9090,
				TLSEnabled:    true,
				MTLSEnabled:   true,
				TLSMinVersion: "1.3",
				TLSCertFile:   srvCertFile,
				TLSKeyFile:    srvKeyFile,
				TLSCAFile:     caFile,
			},
		},
		config.CurrentBuildInfo(),
		telemetry.WithRegisterGlobals(false),
		telemetry.WithRuntimeMetrics(false),
	)
	if err != nil {
		t.Fatalf("Init(ML-DSA prod) error: %v", err)
	}
	defer func() {
		if shutErr := rt.Shutdown(ctx); shutErr != nil {
			t.Errorf("Shutdown() error: %v", shutErr)
		}
	}()

	srv, err := rt.NewAdminServer(telemetry.WithAdminAddr("127.0.0.1", 0))
	if err != nil {
		t.Fatalf("NewAdminServer(ML-DSA prod) error: %v", err)
	}

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
	}
	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.Serve(ln)
	}()

	caPool, err := config.LoadCertPool(caFile)
	if err != nil {
		t.Fatalf("LoadCertPool(ML-DSA): %v", err)
	}
	cliPair, err := config.LoadKeyPair(cliCertFile, cliKeyFile)
	if err != nil {
		t.Fatalf("LoadKeyPair(ML-DSA): %v", err)
	}

	client := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion:       tls.VersionTLS13,
				CurvePreferences: []tls.CurveID{tls.X25519MLKEM768},
				RootCAs:          caPool,
				Certificates:     []tls.Certificate{cliPair},
				ServerName:       "localhost",
			},
		},
	}
	defer client.CloseIdleConnections()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+ln.Addr().String()+"/metrics", nil)
	if err != nil {
		t.Fatalf("new ML-DSA /metrics request: %v", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("ML-DSA GET /metrics failed: %v", err)
	}
	if _, copyErr := io.Copy(io.Discard, resp.Body); copyErr != nil {
		t.Fatalf("drain ML-DSA body: %v", copyErr)
	}
	if closeErr := resp.Body.Close(); closeErr != nil {
		t.Fatalf("close ML-DSA body: %v", closeErr)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ML-DSA GET /metrics status = %d, want 200", resp.StatusCode)
	}
	if resp.TLS == nil || resp.TLS.Version != tls.VersionTLS13 || resp.TLS.CurveID != tls.X25519MLKEM768 {
		t.Fatalf("ML-DSA GET /metrics TLS = %+v, want TLS 1.3 + X25519MLKEM768", resp.TLS)
	}
	if len(resp.TLS.PeerCertificates) == 0 || resp.TLS.PeerCertificates[0].SignatureAlgorithm != x509.MLDSA65 {
		t.Fatalf("ML-DSA GET /metrics peer cert algorithm = %+v, want ML-DSA-65", resp.TLS.PeerCertificates)
	}

	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("AdminServer.Shutdown() error: %v", err)
	}
	if err := <-serveErrCh; err != nil {
		t.Fatalf("AdminServer.Serve() error: %v", err)
	}
}
