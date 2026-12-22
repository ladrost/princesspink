// SPDX-License-Identifier: BSD-3-Clause

package grpcutil_test

import (
	"context"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	reflectionpb "google.golang.org/grpc/reflection/grpc_reflection_v1"
	"google.golang.org/grpc/stats"
	"google.golang.org/grpc/status"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/config/configtest"
	"github.com/ladrost/princesspink/libs/logging"
	"github.com/ladrost/princesspink/libs/logging/grpclog"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/proto/grpcutil"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/telemetry/grpctel"
	"github.com/ladrost/princesspink/libs/uuid"
)

func newTestTelemetry(t *testing.T) (*telemetry.Runtime, *tracetest.InMemoryExporter) {
	t.Helper()

	exporter := tracetest.NewInMemoryExporter()
	rt, err := telemetry.Init(
		t.Context(),
		telemetry.Config{
			Service: config.ServiceInfo{
				Name:        "user-admin",
				Namespace:   "user-admin",
				Environment: config.EnvironmentLocal,
			},
			Telemetry: config.TelemetryConfig{
				TraceSampleRatio: 1.0,
				MetricsEnabled:   false,
				ShutdownTimeout:  2 * time.Second,
			},
		},
		config.NewBuildInfo("0.4.0", "deadbee", "2026-12-03T18:00:00Z"),
		telemetry.WithSpanExporter(exporter),
		telemetry.WithSyncSpanProcessor(),
		telemetry.WithRegisterGlobals(false),
	)
	if err != nil {
		t.Fatalf("telemetry.Init() error: %v", err)
	}
	t.Cleanup(func() {
		if shutErr := rt.Shutdown(context.Background()); shutErr != nil {
			t.Errorf("telemetry.Shutdown() error: %v", shutErr)
		}
	})
	return rt, exporter
}

// waitForClientAndServerSpans polls exporter briefly because grpc.Server.processRPC
// invokes stats.Handler.HandleRPC(&stats.End{}) inside a defer after WriteStatus
// flushes the response status to the client.
func waitForClientAndServerSpans(
	t *testing.T,
	exporter *tracetest.InMemoryExporter,
	match func(tracetest.SpanStub) bool,
) (sawClient, sawServer bool) {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)
	for {
		sawClient, sawServer = false, false
		for _, sp := range exporter.GetSpans() {
			if match != nil && !match(sp) {
				continue
			}
			switch sp.SpanKind {
			case trace.SpanKindClient:
				sawClient = true
			case trace.SpanKindServer:
				sawServer = true
			}
		}
		if sawClient && sawServer {
			return true, true
		}
		if time.Now().After(deadline) {
			return sawClient, sawServer
		}
		time.Sleep(2 * time.Millisecond)
	}
}

type capturedRPC struct {
	baggageTier      string
	peerVersion      string
	peerCN           string
	remainingTimeout time.Duration
	tlsVersion       uint16
	tlsCurveID       tls.CurveID
	traceID          trace.TraceID
	corrID           uuid.CorrelationID
	userID           uuid.UserID
	groupID          uuid.GroupID
	charID           uuid.CharacterID
	worldID          uuid.WorldServerID
	hasDeadline      bool
}

type testAuthService struct {
	useradminv1.UnimplementedAuthServiceServer

	mu         sync.Mutex
	captured   capturedRPC
	delay      time.Duration
	shouldKill bool
	blockCh    chan struct{}
	startedCh  chan struct{}
}

func (s *testAuthService) GetJwks(ctx context.Context, _ *useradminv1.GetJwksRequest) (*useradminv1.GetJwksResponse, error) {
	var rec capturedRPC
	rec.traceID = trace.SpanFromContext(ctx).SpanContext().TraceID()
	rec.baggageTier = baggage.FromContext(ctx).Member("eco.tier").Value()
	rec.corrID, _ = logging.CorrelationIDFromContext(ctx)
	rec.userID, _ = logging.UserIDFromContext(ctx)
	rec.groupID, _ = logging.GroupIDFromContext(ctx)
	rec.charID, _ = logging.CharacterIDFromContext(ctx)
	rec.worldID, _ = logging.WorldServerIDFromContext(ctx)
	rec.peerVersion, _ = grpcutil.ServiceVersionFromContext(ctx)
	if dl, ok := ctx.Deadline(); ok {
		rec.hasDeadline = true
		rec.remainingTimeout = time.Until(dl)
	}
	if p, ok := peer.FromContext(ctx); ok && p.AuthInfo != nil {
		if tlsInfo, isTLS := p.AuthInfo.(credentials.TLSInfo); isTLS {
			rec.tlsVersion = tlsInfo.State.Version
			rec.tlsCurveID = tlsInfo.State.CurveID
			if len(tlsInfo.State.VerifiedChains) > 0 && len(tlsInfo.State.VerifiedChains[0]) > 0 {
				rec.peerCN = tlsInfo.State.VerifiedChains[0][0].Subject.CommonName
			}
		}
	}

	s.mu.Lock()
	s.captured = rec
	delay := s.delay
	shouldKill := s.shouldKill
	blockCh := s.blockCh
	startedCh := s.startedCh
	s.mu.Unlock()

	if startedCh != nil {
		select {
		case <-startedCh:
		default:
			close(startedCh)
		}
	}

	if shouldKill {
		panic("sensitive-internal-secret-panic-state")
	}

	if blockCh != nil {
		select {
		case <-blockCh:
		case <-ctx.Done():
			return nil, status.FromContextError(ctx.Err()).Err()
		}
	}

	if delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return nil, status.FromContextError(ctx.Err()).Err()
		}
	}

	return &useradminv1.GetJwksResponse{
		Keys: []*useradminv1.JsonWebKey{
			{Kid: "k1", Kty: "OKP", Crv: "Ed25519", Alg: "EdDSA", Use: "sig", X: "pub"},
		},
		ServiceVersion: "0.1.0",
	}, nil
}

func (s *testAuthService) lastCaptured() capturedRPC {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.captured
}

// Custom test streaming service for exercising stream interceptors, panic
// recovery, stream metadata propagation, and stream deadlines.
type streamProbeServer interface {
	Probe(grpc.ServerStream) error
}

type streamProbeImpl struct {
	mu          sync.Mutex
	seenCorr    uuid.CorrelationID
	seenVersion string
	seenTraceID trace.TraceID
	hasDeadline bool
	shouldPanic bool
	delay       time.Duration
}

func (s *streamProbeImpl) Probe(ss grpc.ServerStream) error {
	ctx := ss.Context()
	corrID, _ := logging.CorrelationIDFromContext(ctx)
	peerVer, _ := grpcutil.ServiceVersionFromContext(ctx)
	traceID := trace.SpanFromContext(ctx).SpanContext().TraceID()
	_, hasDeadline := ctx.Deadline()

	s.mu.Lock()
	s.seenCorr = corrID
	s.seenVersion = peerVer
	s.seenTraceID = traceID
	s.hasDeadline = hasDeadline
	shouldPanic := s.shouldPanic
	delay := s.delay
	s.mu.Unlock()

	if shouldPanic {
		panic("stream-secret-panic-detail")
	}
	if delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return status.FromContextError(ctx.Err()).Err()
		}
	}

	return ss.SendMsg(&commonv1.Uuid{Value: corrID.String()})
}

var streamProbeServiceDesc = grpc.ServiceDesc{
	ServiceName: "princesspink.test.v1.StreamProbeService",
	HandlerType: (*streamProbeServer)(nil),
	Methods:     []grpc.MethodDesc{},
	Streams: []grpc.StreamDesc{
		{
			StreamName:    "Probe",
			ServerStreams: true,
			Handler: func(srv any, stream grpc.ServerStream) error {
				impl, ok := srv.(streamProbeServer)
				if !ok {
					return status.Error(codes.Internal, "invalid server")
				}
				return impl.Probe(stream)
			},
		},
	},
	Metadata: "stream_probe.proto",
}

func startServerLoopback(t *testing.T, srv *grpcutil.Server) string {
	t.Helper()

	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
	}

	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.Serve(ln)
	}()

	t.Cleanup(func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if shutErr := srv.Shutdown(shutCtx); shutErr != nil && !errors.Is(shutErr, context.DeadlineExceeded) {
			t.Errorf("srv.Shutdown() error: %v", shutErr)
		}
		if serveErr := <-serveErrCh; serveErr != nil {
			t.Errorf("srv.Serve() error: %v", serveErr)
		}
	})

	return ln.Addr().String()
}

func TestCloudMTLSEnforcementRejectsInsecureConfigsAndCredentials(t *testing.T) {
	t.Parallel()

	pki := configtest.NewTestPKI(t, "frontend-gateway")
	cloudEnvs := []config.Environment{
		config.EnvironmentDev,
		config.EnvironmentStaging,
		config.EnvironmentProd,
	}

	validServerTLS := func() config.ServerConfig {
		return config.ServerConfig{
			Host:            "127.0.0.1",
			GRPCPort:        50051,
			ShutdownTimeout: 5 * time.Second,
			TLSEnabled:      true,
			MTLSEnabled:     true,
			TLSMinVersion:   "1.3",
			TLSCertFile:     pki.ServerCertFile,
			TLSKeyFile:      pki.ServerKeyFile,
			TLSCAFile:       pki.CACertFile,
		}
	}

	validClientTLS := func() grpcutil.TLSConfig {
		return grpcutil.TLSConfig{
			Enabled:     true,
			MTLSEnabled: true,
			MinVersion:  "1.3",
			CertFile:    pki.ClientCertFile,
			KeyFile:     pki.ClientKeyFile,
			CAFile:      pki.CACertFile,
			ServerName:  "localhost",
		}
	}

	serverCases := []struct {
		name   string
		mutate func(*config.ServerConfig)
		opts   []grpcutil.ServerOption
	}{
		{
			name: "TLS disabled",
			mutate: func(sc *config.ServerConfig) {
				sc.TLSEnabled = false
				sc.MTLSEnabled = false
			},
		},
		{
			name: "mTLS disabled",
			mutate: func(sc *config.ServerConfig) {
				sc.MTLSEnabled = false
			},
		},
		{
			name: "TLS 1.2 downgraded",
			mutate: func(sc *config.ServerConfig) {
				sc.TLSMinVersion = "1.2"
			},
		},
		{
			name: "TLSInsecureSkipVerify enabled",
			mutate: func(sc *config.ServerConfig) {
				sc.TLSInsecureSkipVerify = true
			},
		},
		{
			name: "missing cert file",
			mutate: func(sc *config.ServerConfig) {
				sc.TLSCertFile = ""
			},
		},
		{
			name: "missing CA file",
			mutate: func(sc *config.ServerConfig) {
				sc.TLSCAFile = ""
			},
		},
		{
			name: "explicit insecure.NewCredentials",
			opts: []grpcutil.ServerOption{
				grpcutil.WithServerTransportCredentials(insecure.NewCredentials()),
			},
		},
		{
			name: "explicit nil transport credentials",
			opts: []grpcutil.ServerOption{
				grpcutil.WithServerTransportCredentials(nil),
			},
		},
		{
			name: "custom tls.Config without TLS 1.3",
			opts: []grpcutil.ServerOption{
				grpcutil.WithServerTLSConfig(&tls.Config{
					MinVersion:   tls.VersionTLS12,
					Certificates: []tls.Certificate{pki.ServerCert},
					ClientCAs:    pki.CAPool,
					ClientAuth:   tls.RequireAndVerifyClientCert,
				}),
			},
		},
		{
			name: "custom tls.Config without RequireAndVerifyClientCert",
			opts: []grpcutil.ServerOption{
				grpcutil.WithServerTLSConfig(&tls.Config{
					MinVersion:   tls.VersionTLS13,
					Certificates: []tls.Certificate{pki.ServerCert},
					ClientCAs:    pki.CAPool,
					ClientAuth:   tls.NoClientCert,
				}),
			},
		},
	}

	clientCases := []struct {
		name   string
		mutate func(*grpcutil.TLSConfig)
		opts   []grpcutil.ClientOption
	}{
		{
			name: "TLS disabled",
			mutate: func(tc *grpcutil.TLSConfig) {
				tc.Enabled = false
				tc.MTLSEnabled = false
			},
		},
		{
			name: "mTLS disabled",
			mutate: func(tc *grpcutil.TLSConfig) {
				tc.MTLSEnabled = false
			},
		},
		{
			name: "TLS 1.2 downgraded",
			mutate: func(tc *grpcutil.TLSConfig) {
				tc.MinVersion = "1.2"
			},
		},
		{
			name: "InsecureSkipVerify enabled",
			mutate: func(tc *grpcutil.TLSConfig) {
				tc.InsecureSkipVerify = true
			},
		},
		{
			name: "missing client key file",
			mutate: func(tc *grpcutil.TLSConfig) {
				tc.KeyFile = ""
			},
		},
		{
			name: "missing CA file",
			mutate: func(tc *grpcutil.TLSConfig) {
				tc.CAFile = ""
			},
		},
		{
			name: "explicit insecure.NewCredentials",
			opts: []grpcutil.ClientOption{
				grpcutil.WithClientTransportCredentials(insecure.NewCredentials()),
			},
		},
		{
			name: "explicit nil transport credentials",
			opts: []grpcutil.ClientOption{
				grpcutil.WithClientTransportCredentials(nil),
			},
		},
		{
			name: "custom tls.Config without TLS 1.3",
			opts: []grpcutil.ClientOption{
				grpcutil.WithClientTLSConfig(&tls.Config{
					MinVersion:   tls.VersionTLS12,
					Certificates: []tls.Certificate{pki.ClientCert},
					RootCAs:      pki.CAPool,
				}),
			},
		},
		{
			name: "custom tls.Config without client cert",
			opts: []grpcutil.ClientOption{
				grpcutil.WithClientTLSConfig(&tls.Config{
					MinVersion: tls.VersionTLS13,
					RootCAs:    pki.CAPool,
				}),
			},
		},
	}

	for _, env := range cloudEnvs {
		for _, tc := range serverCases {
			t.Run("server/"+env.String()+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				sc := validServerTLS()
				if tc.mutate != nil {
					tc.mutate(&sc)
				}
				srv, err := grpcutil.NewServer(
					grpcutil.ServerConfig{
						Service: config.ServiceInfo{
							Name:        "user-admin",
							Namespace:   "user-admin",
							Environment: env,
						},
						Server: sc,
					},
					tc.opts...,
				)
				if err == nil {
					srv.Stop()
					t.Fatalf("NewServer(%s, %s) succeeded, want ErrInsecureCloudConfig", env, tc.name)
				}
				if !errors.Is(err, grpcutil.ErrInsecureCloudConfig) {
					t.Errorf("err = %v, want ErrInsecureCloudConfig", err)
				}
				if !errors.Is(err, config.ErrInsecureCloudConfig) {
					t.Errorf("err = %v, want config.ErrInsecureCloudConfig", err)
				}
			})
		}

		for _, tc := range clientCases {
			t.Run("client/"+env.String()+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				tlsCfg := validClientTLS()
				if tc.mutate != nil {
					tc.mutate(&tlsCfg)
				}
				conn, err := grpcutil.NewClient(
					grpcutil.ClientConfig{
						Target:      "127.0.0.1:50051",
						Environment: env,
						TLS:         tlsCfg,
					},
					tc.opts...,
				)
				if err == nil {
					if closeErr := conn.Close(); closeErr != nil {
						t.Errorf("conn.Close() error: %v", closeErr)
					}
					t.Fatalf("NewClient(%s, %s) succeeded, want ErrInsecureCloudConfig", env, tc.name)
				}
				if !errors.Is(err, grpcutil.ErrInsecureCloudConfig) {
					t.Errorf("err = %v, want ErrInsecureCloudConfig", err)
				}
				if !errors.Is(err, config.ErrInsecureCloudConfig) {
					t.Errorf("err = %v, want config.ErrInsecureCloudConfig", err)
				}
			})
		}
	}
}

func TestCloudMTLSHandshakeRoundTripAndPeerVerification(t *testing.T) {
	t.Parallel()

	pki := configtest.NewTestPKI(t, "frontend-gateway")
	authImpl := &testAuthService{}

	srv, err := grpcutil.NewServer(grpcutil.ServerConfig{
		Service: config.ServiceInfo{
			Name:        "user-admin",
			Namespace:   "user-admin",
			Environment: config.EnvironmentProd,
		},
		Server: config.ServerConfig{
			Host:            "127.0.0.1",
			GRPCPort:        0,
			ShutdownTimeout: 5 * time.Second,
			TLSEnabled:      true,
			MTLSEnabled:     true,
			TLSMinVersion:   "1.3",
			TLSCertFile:     pki.ServerCertFile,
			TLSKeyFile:      pki.ServerKeyFile,
			TLSCAFile:       pki.CACertFile,
		},
		Build: config.NewBuildInfo("1.2.3", "abc1234", "2026-12-03T18:00:00Z"),
	})
	if err != nil {
		t.Fatalf("NewServer(prod mTLS) error: %v", err)
	}
	if !srv.TLSEnabled() || !srv.MTLSEnabled() {
		t.Fatalf("expected TLSEnabled=true MTLSEnabled=true, got tls=%v mtls=%v", srv.TLSEnabled(), srv.MTLSEnabled())
	}
	if srv.ReflectionEnabled() {
		t.Fatal("expected ReflectionEnabled=false in prod")
	}

	useradminv1.RegisterAuthServiceServer(srv, authImpl)
	addr := startServerLoopback(t, srv)

	// 1. Valid TLS 1.3 mTLS client succeeds and proves peer certificate + TLS 1.3.
	validConn, err := grpcutil.NewClient(grpcutil.ClientConfig{
		Target:         addr,
		Environment:    config.EnvironmentProd,
		ServiceVersion: "0.9.0",
		DefaultTimeout: 2 * time.Second,
		TLS: grpcutil.TLSConfig{
			Enabled:     true,
			MTLSEnabled: true,
			MinVersion:  "1.3",
			CertFile:    pki.ClientCertFile,
			KeyFile:     pki.ClientKeyFile,
			CAFile:      pki.CACertFile,
			ServerName:  "localhost",
		},
	})
	if err != nil {
		t.Fatalf("NewClient(prod mTLS) error: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := validConn.Close(); closeErr != nil {
			t.Errorf("validConn.Close() error: %v", closeErr)
		}
	})

	resp, err := useradminv1.NewAuthServiceClient(validConn).GetJwks(t.Context(), &useradminv1.GetJwksRequest{})
	if err != nil {
		t.Fatalf("mTLS GetJwks() error: %v", err)
	}
	if resp.GetServiceVersion() != "0.1.0" {
		t.Errorf("resp.ServiceVersion = %q, want 0.1.0", resp.GetServiceVersion())
	}

	captured := authImpl.lastCaptured()
	if captured.tlsVersion != tls.VersionTLS13 {
		t.Errorf("negotiated TLS version = %#x, want TLS 1.3 (%#x)", captured.tlsVersion, tls.VersionTLS13)
	}
	if !isTestPQCurve(captured.tlsCurveID) {
		t.Errorf("negotiated gRPC TLS CurveID = %s, want post-quantum hybrid curve (ADR-0024)", captured.tlsCurveID)
	}
	if captured.peerCN != "frontend-gateway" {
		t.Errorf("verified mTLS client CN = %q, want frontend-gateway", captured.peerCN)
	}
	if captured.peerVersion != "0.9.0" {
		t.Errorf("peer x-service-version = %q, want 0.9.0", captured.peerVersion)
	}

	// 2. Client presenting a certificate from an untrusted CA is rejected at TLS handshake.
	untrustedConn, err := grpcutil.NewClient(grpcutil.ClientConfig{
		Target:         addr,
		Environment:    config.EnvironmentProd,
		DefaultTimeout: time.Second,
		TLS: grpcutil.TLSConfig{
			Enabled:     true,
			MTLSEnabled: true,
			MinVersion:  "1.3",
			CertFile:    pki.OtherCertFile,
			KeyFile:     pki.OtherKeyFile,
			CAFile:      pki.CACertFile,
			ServerName:  "localhost",
		},
	})
	if err != nil {
		t.Fatalf("NewClient(untrusted cert) error: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := untrustedConn.Close(); closeErr != nil {
			t.Errorf("untrustedConn.Close() error: %v", closeErr)
		}
	})

	if _, callErr := useradminv1.NewAuthServiceClient(untrustedConn).GetJwks(t.Context(), &useradminv1.GetJwksRequest{}); callErr == nil {
		t.Fatal("expected mTLS server to reject client signed by untrusted CA, got nil error")
	}

	// 3. One-way TLS client (no client certificate) is rejected by mTLS server.
	oneWayConn, err := grpcutil.NewClient(grpcutil.ClientConfig{
		Target:         addr,
		Environment:    config.EnvironmentLocal,
		DefaultTimeout: time.Second,
		TLS: grpcutil.TLSConfig{
			Enabled:     true,
			MTLSEnabled: false,
			MinVersion:  "1.3",
			CAFile:      pki.CACertFile,
			ServerName:  "localhost",
		},
	})
	if err != nil {
		t.Fatalf("NewClient(one-way TLS) error: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := oneWayConn.Close(); closeErr != nil {
			t.Errorf("oneWayConn.Close() error: %v", closeErr)
		}
	})

	if _, callErr := useradminv1.NewAuthServiceClient(oneWayConn).GetJwks(t.Context(), &useradminv1.GetJwksRequest{}); callErr == nil {
		t.Fatal("expected mTLS server to reject client without client certificate, got nil error")
	}
}

func TestLoopbackRoundTripTraceCorrelationAndMetadataPropagation(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	rt, exporter := newTestTelemetry(t)
	logger, recorder := logging.NewTestLogger(t)
	authImpl := &testAuthService{}
	streamImpl := &streamProbeImpl{}

	srv, err := grpcutil.NewServer(
		grpcutil.ServerConfig{
			Service: config.ServiceInfo{
				Name:        "user-admin",
				Namespace:   "user-admin",
				Environment: config.EnvironmentLocal,
			},
			Build: config.NewBuildInfo("0.4.0", "deadbee", "2026-12-03T18:00:00Z"),
		},
		grpcutil.WithLogger(logger),
		grpcutil.WithTelemetry(rt),
	)
	if err != nil {
		t.Fatalf("NewServer() error: %v", err)
	}
	useradminv1.RegisterAuthServiceServer(srv, authImpl)
	srv.RegisterService(&streamProbeServiceDesc, streamImpl)

	addr := startServerLoopback(t, srv)

	conn, err := grpcutil.NewClient(
		grpcutil.ClientConfig{
			Target:         addr,
			Environment:    config.EnvironmentLocal,
			ServiceVersion: "0.7.1",
			DefaultTimeout: 3 * time.Second,
		},
		grpcutil.WithClientTelemetry(rt),
	)
	if err != nil {
		t.Fatalf("NewClient() error: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("conn.Close() error: %v", closeErr)
		}
	})

	// 1. Unary call with explicit trace span, W3C baggage, and domain IDs.
	corrID := uuid.MustParseCorrelationID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")
	userID := uuid.MustParseUserID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5c")
	groupID := uuid.MustParseGroupID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5d")
	charID := uuid.MustParseCharacterID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5e")
	worldID := uuid.MustParseWorldServerID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5f")

	member, err := baggage.NewMember("eco.tier", "core")
	if err != nil {
		t.Fatalf("baggage.NewMember: %v", err)
	}
	bag, err := baggage.New(member)
	if err != nil {
		t.Fatalf("baggage.New: %v", err)
	}

	callCtx := baggage.ContextWithBaggage(ctx, bag)
	callCtx = logging.WithDomainContext(callCtx, logging.DomainContext{
		CorrelationID: corrID,
		UserID:        userID,
		GroupID:       groupID,
		CharacterID:   charID,
		WorldServerID: worldID,
	})
	callCtx, rootSpan := rt.Tracer("frontend-gateway").Start(callCtx, "edge.get_jwks")
	wantTraceID := rootSpan.SpanContext().TraceID()

	var respHeader metadata.MD
	_, invokeErr := useradminv1.NewAuthServiceClient(conn).GetJwks(
		callCtx,
		&useradminv1.GetJwksRequest{},
		grpc.Header(&respHeader),
	)
	rootSpan.End()
	if invokeErr != nil {
		t.Fatalf("GetJwks() error: %v", invokeErr)
	}

	got := authImpl.lastCaptured()
	if got.traceID != wantTraceID {
		t.Errorf("server TraceID = %s, want %s", got.traceID, wantTraceID)
	}
	if got.baggageTier != "core" {
		t.Errorf("server baggage eco.tier = %q, want core", got.baggageTier)
	}
	if got.corrID != corrID {
		t.Errorf("server correlation_id = %s, want %s", got.corrID, corrID)
	}
	if got.userID != userID {
		t.Errorf("server user_uuid = %s, want %s", got.userID, userID)
	}
	if got.groupID != groupID {
		t.Errorf("server group_id = %s, want %s", got.groupID, groupID)
	}
	if got.charID != charID {
		t.Errorf("server character_uuid = %s, want %s", got.charID, charID)
	}
	if got.worldID != worldID {
		t.Errorf("server world_server_id = %s, want %s", got.worldID, worldID)
	}
	if got.peerVersion != "0.7.1" {
		t.Errorf("server peer x-service-version = %q, want 0.7.1", got.peerVersion)
	}

	if vals := respHeader.Get(grpcutil.MetadataCorrelationID); len(vals) != 1 || vals[0] != corrID.String() {
		t.Errorf("response header x-correlation-id = %v, want [%s]", vals, corrID)
	}
	if vals := respHeader.Get(grpcutil.MetadataServiceVersion); len(vals) != 1 || vals[0] != "0.4.0" {
		t.Errorf("response header x-service-version = %v, want [0.4.0]", vals)
	}

	// Verify both client and server OTel spans share wantTraceID.
	sawClientSpan, sawServerSpan := waitForClientAndServerSpans(t, exporter, func(s tracetest.SpanStub) bool {
		return s.SpanContext.TraceID() == wantTraceID
	})
	if !sawClientSpan || !sawServerSpan {
		t.Fatalf("expected both client and server spans for trace %s (client=%v server=%v)", wantTraceID, sawClientSpan, sawServerSpan)
	}

	// Verify structured libs/logging record contains trace_id, correlation_id, and domain IDs.
	entries := recorder.MustEntries(t)
	if len(entries) != 1 {
		t.Fatalf("expected 1 structured log entry, got %d", len(entries))
	}
	logEntry := entries[0]
	wantLogFields := map[string]string{
		"grpc_method":              useradminv1.AuthService_GetJwks_FullMethodName,
		"grpc_code":                codes.OK.String(),
		logging.FieldTraceID:       wantTraceID.String(),
		logging.FieldCorrelationID: corrID.String(),
		logging.FieldUserUUID:      userID.String(),
		logging.FieldGroupID:       groupID.String(),
		logging.FieldCharacterUUID: charID.String(),
		logging.FieldWorldServerID: worldID.String(),
	}
	for k, want := range wantLogFields {
		if gotField := logEntry.String(k); gotField != want {
			t.Errorf("log field %q = %q, want %q", k, gotField, want)
		}
	}

	// 2. When caller omits correlation_id, client auto-generates RFC 9562 UUIDv7 and server echoes it.
	var autoHeader metadata.MD
	if _, autoErr := useradminv1.NewAuthServiceClient(conn).GetJwks(
		ctx,
		&useradminv1.GetJwksRequest{},
		grpc.Header(&autoHeader),
	); autoErr != nil {
		t.Fatalf("auto-correlation GetJwks() error: %v", autoErr)
	}
	autoCaptured := authImpl.lastCaptured()
	if !autoCaptured.corrID.UUID().IsV7() {
		t.Fatalf("expected auto-generated UUIDv7 correlation_id, got %s", autoCaptured.corrID)
	}
	if vals := autoHeader.Get(grpcutil.MetadataCorrelationID); len(vals) != 1 || vals[0] != autoCaptured.corrID.String() {
		t.Errorf("echoed auto x-correlation-id = %v, want [%s]", vals, autoCaptured.corrID)
	}

	// 3. Streaming RPC propagates trace, correlation_id, and x-service-version end-to-end.
	streamCtx, streamSpan := rt.Tracer("frontend-gateway").Start(
		logging.WithCorrelationID(ctx, corrID),
		"edge.stream_probe",
	)
	wantStreamTrace := streamSpan.SpanContext().TraceID()
	cs, streamErr := conn.NewStream(streamCtx, &streamProbeServiceDesc.Streams[0], "/princesspink.test.v1.StreamProbeService/Probe")
	if streamErr != nil {
		streamSpan.End()
		t.Fatalf("NewStream() error: %v", streamErr)
	}
	var outMsg commonv1.Uuid
	if recvErr := cs.RecvMsg(&outMsg); recvErr != nil {
		streamSpan.End()
		t.Fatalf("RecvMsg() error: %v", recvErr)
	}
	streamHdr, hdrErr := cs.Header()
	streamSpan.End()
	if hdrErr != nil {
		t.Fatalf("stream.Header() error: %v", hdrErr)
	}
	if outMsg.GetValue() != corrID.String() {
		t.Errorf("stream echoed correlation_id = %q, want %s", outMsg.GetValue(), corrID)
	}
	if vals := streamHdr.Get(grpcutil.MetadataServiceVersion); len(vals) != 1 || vals[0] != "0.4.0" {
		t.Errorf("stream response header x-service-version = %v, want [0.4.0]", vals)
	}

	streamImpl.mu.Lock()
	gotStreamTrace := streamImpl.seenTraceID
	gotStreamVer := streamImpl.seenVersion
	streamImpl.mu.Unlock()
	if gotStreamTrace != wantStreamTrace {
		t.Errorf("stream server TraceID = %s, want %s", gotStreamTrace, wantStreamTrace)
	}
	if gotStreamVer != "0.7.1" {
		t.Errorf("stream server peer x-service-version = %q, want 0.7.1", gotStreamVer)
	}
}

func TestDefaultDeadlineEnforcement(t *testing.T) {
	t.Parallel()

	authImpl := &testAuthService{delay: 500 * time.Millisecond}
	streamImpl := &streamProbeImpl{delay: 500 * time.Millisecond}

	srv, err := grpcutil.NewServer(grpcutil.ServerConfig{
		Service: config.ServiceInfo{
			Name:        "attr-eye-color",
			Namespace:   "character-sheet",
			Environment: config.EnvironmentLocal,
		},
	})
	if err != nil {
		t.Fatalf("NewServer() error: %v", err)
	}
	useradminv1.RegisterAuthServiceServer(srv, authImpl)
	srv.RegisterService(&streamProbeServiceDesc, streamImpl)

	addr := startServerLoopback(t, srv)

	conn, err := grpcutil.NewClient(grpcutil.ClientConfig{
		Target:               addr,
		Environment:          config.EnvironmentLocal,
		DefaultTimeout:       150 * time.Millisecond,
		DefaultStreamTimeout: 150 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewClient() error: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("conn.Close() error: %v", closeErr)
		}
	})

	// Warm the lazy HTTP/2 transport before enforcing the tight default timeout so
	// initial TCP/HTTP2 setup under -race contention does not expire before server entry.
	warmCtx, warmCancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer warmCancel()
	if _, warmErr := healthpb.NewHealthClient(conn).Check(warmCtx, &healthpb.HealthCheckRequest{}); warmErr != nil {
		t.Fatalf("warm-up Health.Check() error: %v", warmErr)
	}

	// 1. Unary call without caller deadline fails fast with DeadlineExceeded.
	start := time.Now()
	_, callErr := useradminv1.NewAuthServiceClient(conn).GetJwks(context.Background(), &useradminv1.GetJwksRequest{})
	elapsed := time.Since(start)
	if status.Code(callErr) != codes.DeadlineExceeded {
		t.Fatalf("expected codes.DeadlineExceeded for unbounded call, got %v", callErr)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("default deadline took %s, expected ~150ms", elapsed)
	}
	captured := authImpl.lastCaptured()
	if !captured.hasDeadline {
		t.Fatal("expected server context to receive propagated default deadline")
	}

	// 2. Caller with explicit generous deadline succeeds (default deadline does not shrink it).
	callerCtx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if _, okErr := useradminv1.NewAuthServiceClient(conn).GetJwks(callerCtx, &useradminv1.GetJwksRequest{}); okErr != nil {
		t.Fatalf("expected explicit 3s caller deadline to succeed over 500ms handler, got %v", okErr)
	}

	// 3. Stream call without caller deadline honors DefaultStreamTimeout.
	cs, streamErr := conn.NewStream(context.Background(), &streamProbeServiceDesc.Streams[0], "/princesspink.test.v1.StreamProbeService/Probe")
	if streamErr != nil {
		t.Fatalf("NewStream() error: %v", streamErr)
	}
	var msg commonv1.Uuid
	recvErr := cs.RecvMsg(&msg)
	if status.Code(recvErr) != codes.DeadlineExceeded {
		t.Fatalf("expected stream codes.DeadlineExceeded, got %v", recvErr)
	}
}

func TestHealthServingToNotServingTransitionAndDrainHook(t *testing.T) {
	t.Parallel()

	var drainHookCalls atomic.Int32
	probes := telemetry.NewProbeRegistry(
		config.ServiceInfo{
			Name:        "user-admin",
			Namespace:   "user-admin",
			Environment: config.EnvironmentLocal,
		},
		config.NewBuildInfo("0.1.0", "abc1234", "2026-12-03T18:00:00Z"),
	)

	srv, err := grpcutil.NewServer(
		grpcutil.ServerConfig{
			Service: config.ServiceInfo{
				Name:        "user-admin",
				Namespace:   "user-admin",
				Environment: config.EnvironmentLocal,
			},
		},
		grpcutil.WithOnDrain(func() {
			drainHookCalls.Add(1)
			probes.MarkNotReady()
		}),
	)
	if err != nil {
		t.Fatalf("NewServer() error: %v", err)
	}
	useradminv1.RegisterAuthServiceServer(srv, &testAuthService{})

	addr := startServerLoopback(t, srv)

	conn, err := grpcutil.NewClient(grpcutil.ClientConfig{
		Target:         addr,
		Environment:    config.EnvironmentLocal,
		DefaultTimeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewClient() error: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("conn.Close() error: %v", closeErr)
		}
	})

	healthClient := healthpb.NewHealthClient(conn)

	// Verify SERVING for both overall "" and registered AuthService.
	for _, serviceName := range []string{"", useradminv1.AuthService_ServiceDesc.ServiceName} {
		checkResp, checkErr := healthClient.Check(t.Context(), &healthpb.HealthCheckRequest{Service: serviceName})
		if checkErr != nil {
			t.Fatalf("Health.Check(%q) error: %v", serviceName, checkErr)
		}
		if checkResp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
			t.Fatalf("Health.Check(%q) = %s, want SERVING", serviceName, checkResp.GetStatus())
		}
	}
	if !srv.IsServing() || !probes.IsReady() {
		t.Fatal("expected server serving and HTTP probes ready before drain")
	}

	// Open Health.Watch stream before draining so we observe the live transition.
	watchCtx, cancelWatch := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancelWatch()
	watchStream, err := healthClient.Watch(watchCtx, &healthpb.HealthCheckRequest{Service: ""})
	if err != nil {
		t.Fatalf("Health.Watch() error: %v", err)
	}
	firstUpdate, err := watchStream.Recv()
	if err != nil {
		t.Fatalf("Health.Watch first Recv() error: %v", err)
	}
	if firstUpdate.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		t.Fatalf("initial Health.Watch status = %s, want SERVING", firstUpdate.GetStatus())
	}

	// Trigger SIGTERM drain hook (idempotent across concurrent/repeated calls).
	srv.MarkNotServing()
	srv.MarkNotServing()

	if srv.IsServing() {
		t.Fatal("expected IsServing() == false after MarkNotServing()")
	}
	if probes.IsReady() {
		t.Fatal("expected HTTP ProbeRegistry.IsReady() == false after drain hook")
	}
	if got := drainHookCalls.Load(); got != 1 {
		t.Fatalf("drain hook invoked %d times, want 1 (idempotent)", got)
	}

	// Watch stream immediately receives NOT_SERVING.
	secondUpdate, err := watchStream.Recv()
	if err != nil {
		t.Fatalf("Health.Watch second Recv() error: %v", err)
	}
	if secondUpdate.GetStatus() != healthpb.HealthCheckResponse_NOT_SERVING {
		t.Fatalf("post-drain Health.Watch status = %s, want NOT_SERVING", secondUpdate.GetStatus())
	}
	cancelWatch()

	// Health.Check returns NOT_SERVING for both "" and AuthService.
	for _, serviceName := range []string{"", useradminv1.AuthService_ServiceDesc.ServiceName} {
		checkResp, checkErr := healthClient.Check(t.Context(), &healthpb.HealthCheckRequest{Service: serviceName})
		if checkErr != nil {
			t.Fatalf("post-drain Health.Check(%q) error: %v", serviceName, checkErr)
		}
		if checkResp.GetStatus() != healthpb.HealthCheckResponse_NOT_SERVING {
			t.Fatalf("post-drain Health.Check(%q) = %s, want NOT_SERVING", serviceName, checkResp.GetStatus())
		}
	}
}

func TestPanicRecoveryUnaryAndStreamSanitizesErrorsAndLogs(t *testing.T) {
	t.Parallel()

	logger, recorder := logging.NewTestLogger(t)
	var panicMethods []string
	var panicMu sync.Mutex

	authImpl := &testAuthService{shouldKill: true}
	streamImpl := &streamProbeImpl{shouldPanic: true}

	srv, err := grpcutil.NewServer(
		grpcutil.ServerConfig{
			Service: config.ServiceInfo{
				Name:        "sim-roleplay",
				Namespace:   "simulation",
				Environment: config.EnvironmentLocal,
			},
		},
		grpcutil.WithLogger(logger),
		grpcutil.WithPanicHandler(func(_ context.Context, fullMethod string, _ any) {
			panicMu.Lock()
			panicMethods = append(panicMethods, fullMethod)
			panicMu.Unlock()
		}),
	)
	if err != nil {
		t.Fatalf("NewServer() error: %v", err)
	}
	useradminv1.RegisterAuthServiceServer(srv, authImpl)
	srv.RegisterService(&streamProbeServiceDesc, streamImpl)

	addr := startServerLoopback(t, srv)

	conn, err := grpcutil.NewClient(grpcutil.ClientConfig{
		Target:         addr,
		Environment:    config.EnvironmentLocal,
		DefaultTimeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewClient() error: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("conn.Close() error: %v", closeErr)
		}
	})

	corrID := uuid.MustParseCorrelationID("0193a8b2-c4d5-7e6f-8a9b-0c1d2e3f4a5b")
	callCtx := logging.WithCorrelationID(t.Context(), corrID)

	// 1. Panicking unary RPC returns sanitized codes.Internal without leaking panic text.
	_, unaryErr := useradminv1.NewAuthServiceClient(conn).GetJwks(callCtx, &useradminv1.GetJwksRequest{})
	st := status.Convert(unaryErr)
	if st.Code() != codes.Internal {
		t.Fatalf("unary panic code = %s, want Internal", st.Code())
	}
	if strings.Contains(st.Message(), "sensitive-internal-secret") {
		t.Fatalf("unary panic leaked internal detail in client error: %q", st.Message())
	}

	// 2. Panicking stream RPC returns sanitized codes.Internal without crashing server.
	cs, streamErr := conn.NewStream(callCtx, &streamProbeServiceDesc.Streams[0], "/princesspink.test.v1.StreamProbeService/Probe")
	if streamErr != nil {
		t.Fatalf("NewStream() error: %v", streamErr)
	}
	var out commonv1.Uuid
	recvErr := cs.RecvMsg(&out)
	streamStatus := status.Convert(recvErr)
	if streamStatus.Code() != codes.Internal {
		t.Fatalf("stream panic code = %s, want Internal", streamStatus.Code())
	}
	if strings.Contains(streamStatus.Message(), "stream-secret-panic-detail") {
		t.Fatalf("stream panic leaked internal detail in client error: %q", streamStatus.Message())
	}

	// 3. Server remains healthy and serves subsequent RPCs normally.
	authImpl.mu.Lock()
	authImpl.shouldKill = false
	authImpl.mu.Unlock()
	if _, okErr := useradminv1.NewAuthServiceClient(conn).GetJwks(callCtx, &useradminv1.GetJwksRequest{}); okErr != nil {
		t.Fatalf("expected server to remain operational after panic recovery, got %v", okErr)
	}

	panicMu.Lock()
	gotMethods := append([]string(nil), panicMethods...)
	panicMu.Unlock()
	if len(gotMethods) != 2 {
		t.Fatalf("panic handler called %d times (%v), want 2", len(gotMethods), gotMethods)
	}

	var sawUnaryPanicLog, sawStreamPanicLog bool
	for _, entry := range recorder.MustEntries(t) {
		if entry.Message != "grpc handler panicked" {
			continue
		}
		if entry.String(logging.FieldCorrelationID) != corrID.String() {
			t.Errorf("panic log missing correlation_id %s: %v", corrID, entry.Raw)
		}
		if !entry.Has("stack") {
			t.Errorf("panic log missing stack trace: %v", entry.Raw)
		}
		switch entry.String("grpc_type") {
		case "unary":
			sawUnaryPanicLog = true
		case "stream":
			sawStreamPanicLog = true
		}
	}
	if !sawUnaryPanicLog || !sawStreamPanicLog {
		t.Fatalf("expected both unary and stream panic logs (unary=%v stream=%v)", sawUnaryPanicLog, sawStreamPanicLog)
	}
}

func TestReflectionPolicyByEnvironment(t *testing.T) {
	t.Parallel()

	pki := configtest.NewTestPKI(t, "frontend-gateway")

	cases := []struct {
		env            config.Environment
		wantReflection bool
	}{
		{env: config.EnvironmentLocal, wantReflection: true},
		{env: config.EnvironmentDev, wantReflection: true},
		{env: config.EnvironmentStaging, wantReflection: false},
		{env: config.EnvironmentProd, wantReflection: false},
	}

	for _, tc := range cases {
		t.Run(tc.env.String(), func(t *testing.T) {
			t.Parallel()

			serverCfg := grpcutil.ServerConfig{
				Service: config.ServiceInfo{
					Name:        "user-admin",
					Namespace:   "user-admin",
					Environment: tc.env,
				},
			}
			clientCfg := grpcutil.ClientConfig{
				Environment:    tc.env,
				DefaultTimeout: 2 * time.Second,
			}
			if tc.env.IsCloud() {
				serverCfg.Server = config.ServerConfig{
					TLSEnabled:    true,
					MTLSEnabled:   true,
					TLSMinVersion: "1.3",
					TLSCertFile:   pki.ServerCertFile,
					TLSKeyFile:    pki.ServerKeyFile,
					TLSCAFile:     pki.CACertFile,
				}
				clientCfg.TLS = grpcutil.TLSConfig{
					Enabled:     true,
					MTLSEnabled: true,
					MinVersion:  "1.3",
					CertFile:    pki.ClientCertFile,
					KeyFile:     pki.ClientKeyFile,
					CAFile:      pki.CACertFile,
					ServerName:  "localhost",
				}
			}

			srv, err := grpcutil.NewServer(serverCfg)
			if err != nil {
				t.Fatalf("NewServer(%s) error: %v", tc.env, err)
			}
			if srv.ReflectionEnabled() != tc.wantReflection {
				t.Fatalf("ReflectionEnabled(%s) = %v, want %v", tc.env, srv.ReflectionEnabled(), tc.wantReflection)
			}
			useradminv1.RegisterAuthServiceServer(srv, &testAuthService{})
			clientCfg.Target = startServerLoopback(t, srv)

			conn, err := grpcutil.NewClient(clientCfg)
			if err != nil {
				t.Fatalf("NewClient(%s) error: %v", tc.env, err)
			}
			t.Cleanup(func() {
				if closeErr := conn.Close(); closeErr != nil {
					t.Errorf("conn.Close() error: %v", closeErr)
				}
			})

			refClient := reflectionpb.NewServerReflectionClient(conn)
			stream, err := refClient.ServerReflectionInfo(t.Context())
			if err != nil {
				t.Fatalf("ServerReflectionInfo() setup error: %v", err)
			}
			sendErr := stream.Send(&reflectionpb.ServerReflectionRequest{
				MessageRequest: &reflectionpb.ServerReflectionRequest_ListServices{
					ListServices: "*",
				},
			})
			if sendErr != nil && !errors.Is(sendErr, io.EOF) {
				t.Fatalf("reflection Send() error: %v", sendErr)
			}
			resp, recvErr := stream.Recv()
			if tc.wantReflection {
				if recvErr != nil {
					t.Fatalf("expected reflection in %s, got Recv error: %v", tc.env, recvErr)
				}
				var foundAuth bool
				for _, svc := range resp.GetListServicesResponse().GetService() {
					if svc.GetName() == useradminv1.AuthService_ServiceDesc.ServiceName {
						foundAuth = true
						break
					}
				}
				if !foundAuth {
					t.Fatalf("reflection in %s did not list %s", tc.env, useradminv1.AuthService_ServiceDesc.ServiceName)
				}
			} else if status.Code(recvErr) != codes.Unimplemented {
				t.Fatalf("expected codes.Unimplemented for reflection in %s, got resp=%v err=%v", tc.env, resp, recvErr)
			}
		})
	}

	// Explicitly enabling reflection in staging/prod fails fast with ErrInsecureCloudConfig.
	for _, env := range []config.Environment{config.EnvironmentStaging, config.EnvironmentProd} {
		_, err := grpcutil.NewServer(
			grpcutil.ServerConfig{
				Service: config.ServiceInfo{
					Name:        "user-admin",
					Namespace:   "user-admin",
					Environment: env,
				},
				Server: config.ServerConfig{
					TLSEnabled:    true,
					MTLSEnabled:   true,
					TLSMinVersion: "1.3",
					TLSCertFile:   pki.ServerCertFile,
					TLSKeyFile:    pki.ServerKeyFile,
					TLSCAFile:     pki.CACertFile,
				},
			},
			grpcutil.WithReflection(true),
		)
		if !errors.Is(err, grpcutil.ErrInsecureCloudConfig) {
			t.Fatalf("WithReflection(true) in %s error = %v, want ErrInsecureCloudConfig", env, err)
		}
	}

	// Explicitly disabling reflection in local works cleanly.
	localNoRef, err := grpcutil.NewServer(
		grpcutil.ServerConfig{
			Service: config.ServiceInfo{
				Name:        "user-admin",
				Namespace:   "user-admin",
				Environment: config.EnvironmentLocal,
			},
		},
		grpcutil.WithReflection(false),
	)
	if err != nil {
		t.Fatalf("NewServer(local, WithReflection(false)) error: %v", err)
	}
	if localNoRef.ReflectionEnabled() {
		t.Fatal("expected ReflectionEnabled() == false when explicitly disabled in local")
	}
}

func TestShutdownForcesStopWhenGracefulDeadlineExpires(t *testing.T) {
	t.Parallel()

	blockCh := make(chan struct{})
	startedCh := make(chan struct{})
	authImpl := &testAuthService{
		blockCh:   blockCh,
		startedCh: startedCh,
	}

	srv, err := grpcutil.NewServer(grpcutil.ServerConfig{
		Service: config.ServiceInfo{
			Name:        "user-admin",
			Namespace:   "user-admin",
			Environment: config.EnvironmentLocal,
		},
		Server: config.ServerConfig{
			ShutdownTimeout: 60 * time.Millisecond,
		},
	})
	if err != nil {
		t.Fatalf("NewServer() error: %v", err)
	}
	useradminv1.RegisterAuthServiceServer(srv, authImpl)

	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.Serve(ln)
	}()

	conn, err := grpcutil.NewClient(grpcutil.ClientConfig{
		Target:         ln.Addr().String(),
		Environment:    config.EnvironmentLocal,
		DefaultTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewClient() error: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("conn.Close() error: %v", closeErr)
		}
	})

	rpcDone := make(chan error, 1)
	go func() {
		_, rpcErr := useradminv1.NewAuthServiceClient(conn).GetJwks(t.Context(), &useradminv1.GetJwksRequest{})
		rpcDone <- rpcErr
	}()

	<-startedCh

	shutErr := srv.Shutdown(t.Context())
	close(blockCh)
	if !errors.Is(shutErr, context.DeadlineExceeded) {
		t.Fatalf("Shutdown() with stuck RPC error = %v, want context.DeadlineExceeded", shutErr)
	}
	if srv.IsServing() {
		t.Fatal("expected IsServing() == false after Shutdown()")
	}
	if serveErr := <-serveErrCh; serveErr != nil {
		t.Fatalf("Serve() error: %v", serveErr)
	}
	if rpcErr := <-rpcDone; rpcErr == nil {
		t.Fatal("expected in-flight RPC interrupted by forced Stop to fail")
	}
}

func TestConfigValidationAndStandaloneHelpers(t *testing.T) {
	t.Parallel()

	pki := configtest.NewTestPKI(t, "frontend-gateway")

	// Invalid / empty environment must never silently fall back to local plaintext.
	if _, err := grpcutil.NewServer(grpcutil.ServerConfig{}); !errors.Is(err, grpcutil.ErrInvalidConfig) {
		t.Fatalf("NewServer(empty env) error = %v, want ErrInvalidConfig", err)
	}
	if _, err := grpcutil.NewClient(grpcutil.ClientConfig{Target: "127.0.0.1:50051"}); !errors.Is(err, grpcutil.ErrInvalidConfig) {
		t.Fatalf("NewClient(empty env) error = %v, want ErrInvalidConfig", err)
	}
	if _, err := grpcutil.NewClient(grpcutil.ClientConfig{Environment: config.EnvironmentLocal}); !errors.Is(err, grpcutil.ErrInvalidConfig) {
		t.Fatalf("NewClient(empty target) error = %v, want ErrInvalidConfig", err)
	}
	if _, err := grpcutil.NewClient(grpcutil.ClientConfig{
		Target:         "127.0.0.1:50051",
		Environment:    config.EnvironmentLocal,
		DefaultTimeout: -time.Second,
	}); !errors.Is(err, grpcutil.ErrInvalidConfig) {
		t.Fatalf("NewClient(negative timeout) error = %v, want ErrInvalidConfig", err)
	}

	// Missing PEM files fail fast with ErrTLSConfig.
	_, err := grpcutil.NewClient(grpcutil.ClientConfig{
		Target:      "127.0.0.1:50051",
		Environment: config.EnvironmentProd,
		TLS: grpcutil.TLSConfig{
			Enabled:     true,
			MTLSEnabled: true,
			MinVersion:  "1.3",
			CertFile:    filepath.Join(t.TempDir(), "missing.crt"),
			KeyFile:     pki.ClientKeyFile,
			CAFile:      pki.CACertFile,
		},
	})
	if !errors.Is(err, grpcutil.ErrTLSConfig) {
		t.Fatalf("NewClient(missing cert file) error = %v, want ErrTLSConfig", err)
	}

	// InjectOutgoingMetadata generates UUIDv7 correlation ID and sets x-service-version.
	outCtx := grpcutil.InjectOutgoingMetadata(t.Context(), "0.5.2")
	outMD, ok := metadata.FromOutgoingContext(outCtx)
	if !ok {
		t.Fatal("expected outgoing metadata from InjectOutgoingMetadata")
	}
	if vals := outMD.Get(grpcutil.MetadataServiceVersion); len(vals) != 1 || vals[0] != "0.5.2" {
		t.Errorf("x-service-version = %v, want [0.5.2]", vals)
	}
	corrVals := outMD.Get(grpcutil.MetadataCorrelationID)
	if len(corrVals) != 1 {
		t.Fatalf("x-correlation-id = %v, want 1 value", corrVals)
	}
	parsedCorr, parseErr := uuid.ParseCorrelationID(corrVals[0])
	if parseErr != nil || !parsedCorr.UUID().IsV7() {
		t.Fatalf("expected valid UUIDv7 correlation_id, got %q (err=%v)", corrVals[0], parseErr)
	}

	// CorrelationIDFromContext and ServiceVersionFromContext fall back cleanly to incoming metadata.
	inCtx := metadata.NewIncomingContext(t.Context(), metadata.Pairs(
		grpcutil.MetadataCorrelationID, parsedCorr.String(),
		grpcutil.MetadataServiceVersion, "0.5.2",
	))
	gotCorr, hasCorr := grpcutil.CorrelationIDFromContext(inCtx)
	if !hasCorr || gotCorr != parsedCorr {
		t.Errorf("CorrelationIDFromContext() = (%s, %v), want (%s, true)", gotCorr, hasCorr, parsedCorr)
	}
	gotVer, hasVer := grpcutil.ServiceVersionFromContext(inCtx)
	if !hasVer || gotVer != "0.5.2" {
		t.Errorf("ServiceVersionFromContext() = (%q, %v), want (0.5.2, true)", gotVer, hasVer)
	}

	// Nil contexts and blank/invalid values are handled safely without panicking.
	var nilCtx context.Context
	if _, okCorr := grpcutil.CorrelationIDFromContext(nilCtx); okCorr {
		t.Error("expected CorrelationIDFromContext(nil) == false")
	}
	if _, okVer := grpcutil.ServiceVersionFromContext(nilCtx); okVer {
		t.Error("expected ServiceVersionFromContext(nil) == false")
	}
	blankVerCtx := grpcutil.WithServiceVersion(t.Context(), "   ")
	if _, okVer := grpcutil.ServiceVersionFromContext(blankVerCtx); okVer {
		t.Error("expected blank WithServiceVersion to be ignored")
	}
	nilOutCtx := grpcutil.InjectOutgoingMetadata(nilCtx, "0.1.0")
	if md, hasMD := metadata.FromOutgoingContext(nilOutCtx); !hasMD || len(md.Get(grpcutil.MetadataCorrelationID)) == 0 {
		t.Errorf("expected InjectOutgoingMetadata(nil) to attach correlation_id, got %v", md)
	}
	reusedOutCtx := grpcutil.InjectOutgoingMetadata(inCtx, "")
	if md, hasMD := metadata.FromOutgoingContext(reusedOutCtx); !hasMD || md.Get(grpcutil.MetadataCorrelationID)[0] != parsedCorr.String() {
		t.Errorf("expected InjectOutgoingMetadata to reuse incoming correlation_id %s, got %v", parsedCorr, md)
	}

	// Invalid server config bounds and conflicting credential options fail fast.
	badServerCfg := grpcutil.ServerConfig{
		Service: config.ServiceInfo{Environment: config.EnvironmentLocal},
		Server: config.ServerConfig{
			GRPCPort:        70000,
			ShutdownTimeout: -time.Second,
			TLSMinVersion:   "1.0",
			TLSCertFile:     pki.ServerCertFile,
		},
		KeepaliveTime:    -time.Second,
		KeepaliveTimeout: -time.Second,
		MaxRecvMsgSize:   -1,
		MaxSendMsgSize:   -1,
	}
	if valErr := badServerCfg.Validate(); !errors.Is(valErr, grpcutil.ErrInvalidConfig) {
		t.Fatalf("badServerCfg.Validate() = %v, want ErrInvalidConfig", valErr)
	}
	if _, conflictErr := grpcutil.NewServer(
		grpcutil.ServerConfig{Service: config.ServiceInfo{Environment: config.EnvironmentLocal}},
		grpcutil.WithServerTLSConfig(&tls.Config{MinVersion: tls.VersionTLS13}),
		grpcutil.WithServerTransportCredentials(insecure.NewCredentials()),
	); !errors.Is(conflictErr, grpcutil.ErrInvalidConfig) {
		t.Fatalf("conflicting server TLS options = %v, want ErrInvalidConfig", conflictErr)
	}
	if _, conflictErr := grpcutil.NewClient(
		grpcutil.ClientConfig{Target: "127.0.0.1:50051", Environment: config.EnvironmentLocal},
		grpcutil.WithClientTLSConfig(&tls.Config{MinVersion: tls.VersionTLS13}),
		grpcutil.WithClientTransportCredentials(insecure.NewCredentials()),
	); !errors.Is(conflictErr, grpcutil.ErrInvalidConfig) {
		t.Fatalf("conflicting client TLS options = %v, want ErrInvalidConfig", conflictErr)
	}

	// Corrupt PEM CA bundle fails fast with ErrTLSConfig.
	corruptCA := filepath.Join(t.TempDir(), "corrupt-ca.crt")
	if writeErr := os.WriteFile(corruptCA, []byte("not-a-pem-cert"), 0o600); writeErr != nil {
		t.Fatalf("write corrupt CA: %v", writeErr)
	}
	if _, pemErr := grpcutil.NewServerCredentials(config.EnvironmentProd, grpcutil.TLSConfig{
		Enabled:     true,
		MTLSEnabled: true,
		MinVersion:  "1.3",
		CertFile:    pki.ServerCertFile,
		KeyFile:     pki.ServerKeyFile,
		CAFile:      corruptCA,
	}); !errors.Is(pemErr, grpcutil.ErrTLSConfig) {
		t.Fatalf("corrupt CA bundle error = %v, want ErrTLSConfig", pemErr)
	}
}

func TestCustomTLSConfigInterceptorsAndDialOptionHardening(t *testing.T) {
	t.Parallel()

	pki := configtest.NewTestPKI(t, "frontend-gateway")
	var serverExtraCalled, clientExtraCalled atomic.Bool

	serverTLS := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{pki.ServerCert},
		ClientCAs:    pki.CAPool,
		ClientAuth:   tls.RequireAndVerifyClientCert,
	}
	clientTLS := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{pki.ClientCert},
		RootCAs:      pki.CAPool,
		ServerName:   "localhost",
	}

	srv, err := grpcutil.NewServer(
		grpcutil.ServerConfig{
			Service: config.ServiceInfo{
				Name:        "user-admin",
				Namespace:   "user-admin",
				Environment: config.EnvironmentProd,
			},
			Build: config.NewBuildInfo("2.0.0", "feedface", "2026-12-03T18:00:00Z"),
		},
		grpcutil.WithServerAddr("127.0.0.1", 0),
		grpcutil.WithServerTLSConfig(serverTLS),
		grpcutil.WithInitialHealthStatus(healthpb.HealthCheckResponse_NOT_SERVING),
		grpcutil.WithUnaryInterceptors(func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
			serverExtraCalled.Store(true)
			return handler(ctx, req)
		}),
		grpcutil.WithStreamInterceptors(func(srv any, ss grpc.ServerStream, _ *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
			return handler(srv, ss)
		}),
		grpcutil.WithServerOptions(grpc.MaxConcurrentStreams(64)),
	)
	if err != nil {
		t.Fatalf("NewServer(custom mTLS) error: %v", err)
	}
	if srv.Addr() != "127.0.0.1:0" {
		t.Errorf("srv.Addr() = %q, want 127.0.0.1:0", srv.Addr())
	}
	if srv.GRPCServer() == nil || srv.HealthServer() == nil {
		t.Fatal("expected non-nil GRPCServer() and HealthServer()")
	}
	if srv.IsServing() {
		t.Fatal("expected initial NOT_SERVING status")
	}

	srv.SetServing("")
	if !srv.IsServing() {
		t.Fatal("expected IsServing() == true after SetServing(\"\")")
	}
	srv.SetNotServing("")
	if srv.IsServing() {
		t.Fatal("expected IsServing() == false after SetNotServing(\"\")")
	}
	srv.SetServing("")

	authImpl := &testAuthService{}
	useradminv1.RegisterAuthServiceServer(srv, authImpl)
	addr := startServerLoopback(t, srv)

	// Attempting to downgrade transport credentials via raw WithDialOptions in prod
	// must NOT bypass validated cloud mTLS credentials.
	conn, err := grpcutil.NewClient(
		grpcutil.ClientConfig{
			Target:         addr,
			Environment:    config.EnvironmentProd,
			ServiceVersion: "2.1.0",
		},
		grpcutil.WithClientTLSConfig(clientTLS),
		grpcutil.WithDialOptions(grpc.WithTransportCredentials(insecure.NewCredentials())),
		grpcutil.WithClientUnaryInterceptors(func(
			ctx context.Context,
			method string,
			req, reply any,
			cc *grpc.ClientConn,
			invoker grpc.UnaryInvoker,
			opts ...grpc.CallOption,
		) error {
			clientExtraCalled.Store(true)
			return invoker(ctx, method, req, reply, cc, opts...)
		}),
		grpcutil.WithClientStreamInterceptors(func(
			ctx context.Context,
			desc *grpc.StreamDesc,
			cc *grpc.ClientConn,
			method string,
			streamer grpc.Streamer,
			opts ...grpc.CallOption,
		) (grpc.ClientStream, error) {
			return streamer(ctx, desc, cc, method, opts...)
		}),
	)
	if err != nil {
		t.Fatalf("NewClient(custom mTLS) error: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("conn.Close() error: %v", closeErr)
		}
	})

	if _, callErr := useradminv1.NewAuthServiceClient(conn).GetJwks(t.Context(), &useradminv1.GetJwksRequest{}); callErr != nil {
		t.Fatalf("custom mTLS GetJwks() error: %v", callErr)
	}
	if !serverExtraCalled.Load() || !clientExtraCalled.Load() {
		t.Fatalf("expected extra interceptors to run (server=%v client=%v)", serverExtraCalled.Load(), clientExtraCalled.Load())
	}
	if got := authImpl.lastCaptured(); got.tlsVersion != tls.VersionTLS13 || got.peerCN != "frontend-gateway" {
		t.Errorf("expected TLS 1.3 mTLS despite WithDialOptions attempt, got tls=%#x cn=%q", got.tlsVersion, got.peerCN)
	}

	// ListenAndServe starts and stops cleanly on an ephemeral loopback port.
	ephemeralSrv, err := grpcutil.NewServer(
		grpcutil.ServerConfig{
			Service: config.ServiceInfo{
				Name:        "ephemeral-svc",
				Namespace:   "default",
				Environment: config.EnvironmentLocal,
			},
		},
		grpcutil.WithServerAddr("127.0.0.1", 0),
	)
	if err != nil {
		t.Fatalf("NewServer(ephemeral) error: %v", err)
	}
	listenErrCh := make(chan error, 1)
	go func() {
		listenErrCh <- ephemeralSrv.ListenAndServe(t.Context())
	}()
	// Wait briefly for ListenAndServe to bind, then verify clean Stop.
	time.Sleep(25 * time.Millisecond)
	ephemeralSrv.Stop()
	if listenErr := <-listenErrCh; listenErr != nil {
		t.Fatalf("ListenAndServe() error after Stop: %v", listenErr)
	}
}

func TestStatsAndLogOptionOverrides(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	const (
		getJwksMethod = "/princesspink.useradmin.v1.AuthService/GetJwks"
		healthMethod  = "/grpc.health.v1.Health/Check"
	)

	rt, exporter := newTestTelemetry(t)
	logger, recorder := logging.NewTestLogger(t)
	var serverFilterSawHealth, clientFilterSawJwks atomic.Bool

	srv, err := grpcutil.NewServer(
		grpcutil.ServerConfig{
			Service: config.ServiceInfo{
				Name:        "user-admin",
				Namespace:   "user-admin",
				Environment: config.EnvironmentLocal,
			},
			Build: config.NewBuildInfo("0.4.0", "deadbee", "2026-12-03T18:00:00Z"),
		},
		grpcutil.WithLogger(logger),
		grpcutil.WithTelemetry(rt),
		grpcutil.WithServerStatsOptions(
			nil,
			grpctel.WithSkipMethods(getJwksMethod),
			grpctel.WithFilter(func(info *stats.RPCTagInfo) bool {
				if info != nil && info.FullMethodName == healthMethod {
					serverFilterSawHealth.Store(true)
				}
				return true
			}),
		),
		grpcutil.WithLogOptions(
			nil,
			grpclog.WithSkipMethods(getJwksMethod),
		),
	)
	if err != nil {
		t.Fatalf("NewServer() error: %v", err)
	}
	useradminv1.RegisterAuthServiceServer(srv, &testAuthService{})
	addr := startServerLoopback(t, srv)

	conn, err := grpcutil.NewClient(
		grpcutil.ClientConfig{
			Target:         addr,
			Environment:    config.EnvironmentLocal,
			ServiceVersion: "0.7.1",
			DefaultTimeout: 3 * time.Second,
		},
		grpcutil.WithClientTelemetry(rt),
		grpcutil.WithClientStatsOptions(
			nil,
			grpctel.WithFilter(func(info *stats.RPCTagInfo) bool {
				if info != nil && info.FullMethodName == getJwksMethod {
					clientFilterSawJwks.Store(true)
					return false
				}
				return true
			}),
		),
	)
	if err != nil {
		t.Fatalf("NewClient() error: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("conn.Close() error: %v", closeErr)
		}
	})

	// 1. AuthService.GetJwks is skipped by WithServerStatsOptions,
	// WithClientStatsOptions, and WithLogOptions: zero spans and zero OK logs.
	if _, callErr := useradminv1.NewAuthServiceClient(conn).GetJwks(ctx, &useradminv1.GetJwksRequest{}); callErr != nil {
		t.Fatalf("GetJwks() error: %v", callErr)
	}
	if !clientFilterSawJwks.Load() {
		t.Fatal("expected WithClientStatsOptions filter to inspect GetJwks")
	}
	if spans := exporter.GetSpans(); len(spans) != 0 {
		t.Fatalf("expected 0 spans for filtered GetJwks RPC, got %d", len(spans))
	}
	if recorder.Len() != 0 {
		t.Fatalf("expected 0 log entries for skipped GetJwks RPC, got %d", recorder.Len())
	}

	// 2. Health.Check is no longer in the overridden skip lists, so both client
	// and server spans plus the server completion log entry must be emitted.
	if _, checkErr := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{}); checkErr != nil {
		t.Fatalf("Health.Check() error: %v", checkErr)
	}
	if !serverFilterSawHealth.Load() {
		t.Fatal("expected WithServerStatsOptions filter to inspect Health.Check")
	}

	sawClientSpan, sawServerSpan := waitForClientAndServerSpans(t, exporter, func(sp tracetest.SpanStub) bool {
		return sp.Name == "grpc.health.v1.Health/Check"
	})
	if !sawClientSpan || !sawServerSpan {
		t.Fatalf("expected both client and server spans for Health.Check, got client=%v server=%v", sawClientSpan, sawServerSpan)
	}
	for _, sp := range exporter.GetSpans() {
		if sp.Name != "grpc.health.v1.Health/Check" {
			t.Fatalf("unexpected span %q (expected GetJwks to be filtered)", sp.Name)
		}
	}

	entries := recorder.MustEntries(t)
	var sawHealthLog bool
	for _, entry := range entries {
		if entry.String("grpc_method") == healthMethod && entry.String("grpc_code") == codes.OK.String() {
			sawHealthLog = true
			break
		}
	}
	if !sawHealthLog {
		t.Fatalf("expected OK server completion log for %s after WithLogOptions override, got %+v", healthMethod, entries)
	}
}

func isTestPQCurve(id tls.CurveID) bool {
	switch id {
	case tls.SecP384r1MLKEM1024, tls.X25519MLKEM768, tls.SecP256r1MLKEM768, tls.MLKEM1024:
		return true
	default:
		return false
	}
}

func generateTestMLDSAPKI(t *testing.T, clientCN string) (caFile, srvCertFile, srvKeyFile, cliCertFile, cliKeyFile string) {
	t.Helper()

	dir := t.TempDir()
	now := time.Now()

	caKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatalf("generate ML-DSA-87 CA key: %v", err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "gRPC ML-DSA-87 Test CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, caKey.PublicKey(), caKey)
	if err != nil {
		t.Fatalf("create ML-DSA-87 CA cert: %v", err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatalf("parse ML-DSA-87 CA cert: %v", err)
	}
	caFile = filepath.Join(dir, "ca.crt")
	if err := os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), 0o600); err != nil {
		t.Fatalf("write CA cert: %v", err)
	}

	issueLeaf := func(prefix, cn string, serial int64, dnsNames []string, ips []net.IP, usage x509.ExtKeyUsage) (string, string) {
		leafKey, keyErr := mldsa.GenerateKey(mldsa.MLDSA65())
		if keyErr != nil {
			t.Fatalf("generate ML-DSA-65 %s key: %v", prefix, keyErr)
		}
		leafTmpl := &x509.Certificate{
			SerialNumber: big.NewInt(serial),
			Subject:      pkix.Name{CommonName: cn},
			NotBefore:    now.Add(-time.Hour),
			NotAfter:     now.Add(24 * time.Hour),
			KeyUsage:     x509.KeyUsageDigitalSignature,
			ExtKeyUsage:  []x509.ExtKeyUsage{usage},
			DNSNames:     dnsNames,
			IPAddresses:  ips,
		}
		leafDER, certErr := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, leafKey.PublicKey(), caKey)
		if certErr != nil {
			t.Fatalf("create ML-DSA-65 %s cert: %v", prefix, certErr)
		}
		keyDER, marshalErr := x509.MarshalPKCS8PrivateKey(leafKey)
		if marshalErr != nil {
			t.Fatalf("marshal ML-DSA-65 %s key: %v", prefix, marshalErr)
		}
		cPath := filepath.Join(dir, prefix+".crt")
		kPath := filepath.Join(dir, prefix+".key")
		if writeErr := os.WriteFile(cPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}), 0o600); writeErr != nil {
			t.Fatalf("write %s cert: %v", prefix, writeErr)
		}
		if writeErr := os.WriteFile(kPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); writeErr != nil {
			t.Fatalf("write %s key: %v", prefix, writeErr)
		}
		return cPath, kPath
	}

	srvCertFile, srvKeyFile = issueLeaf("server", "localhost", 2, []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, x509.ExtKeyUsageServerAuth)
	cliCertFile, cliKeyFile = issueLeaf("client", clientCN, 3, nil, nil, x509.ExtKeyUsageClientAuth)
	return caFile, srvCertFile, srvKeyFile, cliCertFile, cliKeyFile
}

func TestCloudPQHybridTLSHandshakeMLDSAAndGuardrails(t *testing.T) {
	t.Parallel()

	caFile, srvCertFile, srvKeyFile, cliCertFile, cliKeyFile := generateTestMLDSAPKI(t, "user-admin-pq")

	// 1. Verify server and client TLS configs inherit explicit PQ Hybrid CurvePreferences.
	wantCurves := []tls.CurveID{
		tls.SecP384r1MLKEM1024,
		tls.X25519MLKEM768,
		tls.SecP256r1MLKEM768,
	}
	srvTLS, err := grpcutil.NewServerTLSConfig(config.EnvironmentProd, grpcutil.TLSConfig{
		Enabled:     true,
		MTLSEnabled: true,
		MinVersion:  "1.3",
		CertFile:    srvCertFile,
		KeyFile:     srvKeyFile,
		CAFile:      caFile,
	})
	if err != nil {
		t.Fatalf("NewServerTLSConfig(ML-DSA prod) error: %v", err)
	}
	if srvTLS == nil {
		t.Fatal("NewServerTLSConfig(ML-DSA prod) returned nil *tls.Config")
	}
	if !slices.Equal(srvTLS.CurvePreferences, wantCurves) {
		t.Fatalf("gRPC server CurvePreferences = %v, want %v", srvTLS.CurvePreferences, wantCurves)
	}

	// 2. Full gRPC mTLS round-trip with ML-DSA-87 CA + ML-DSA-65 leaves negotiating SecP384r1MLKEM1024.
	authImpl := &testAuthService{}
	srv, err := grpcutil.NewServer(grpcutil.ServerConfig{
		Service: config.ServiceInfo{
			Name:        "user-admin",
			Namespace:   "user-admin",
			Environment: config.EnvironmentProd,
		},
		Server: config.ServerConfig{
			Host:            "127.0.0.1",
			GRPCPort:        0,
			ShutdownTimeout: 5 * time.Second,
			TLSEnabled:      true,
			MTLSEnabled:     true,
			TLSMinVersion:   "1.3",
			TLSCertFile:     srvCertFile,
			TLSKeyFile:      srvKeyFile,
			TLSCAFile:       caFile,
		},
		Build: config.NewBuildInfo("0.2.0", "pq12345", "2026-12-06T06:00:00Z"),
	})
	if err != nil {
		t.Fatalf("NewServer(ML-DSA prod) error: %v", err)
	}
	useradminv1.RegisterAuthServiceServer(srv, authImpl)
	addr := startServerLoopback(t, srv)

	cliTLS, err := grpcutil.NewClientTLSConfig(config.EnvironmentProd, grpcutil.TLSConfig{
		Enabled:     true,
		MTLSEnabled: true,
		MinVersion:  "1.3",
		CertFile:    cliCertFile,
		KeyFile:     cliKeyFile,
		CAFile:      caFile,
		ServerName:  "localhost",
	})
	if err != nil {
		t.Fatalf("NewClientTLSConfig(ML-DSA prod) error: %v", err)
	}
	if cliTLS == nil {
		t.Fatal("NewClientTLSConfig(ML-DSA prod) returned nil *tls.Config")
	}
	if !slices.Equal(cliTLS.CurvePreferences, wantCurves) {
		t.Fatalf("gRPC client CurvePreferences = %v, want %v", cliTLS.CurvePreferences, wantCurves)
	}

	// Restrict client to SecP384r1MLKEM1024 to verify explicit CNSA 2.0 hybrid negotiation.
	cnsaTLS := cliTLS.Clone()
	cnsaTLS.CurvePreferences = []tls.CurveID{tls.SecP384r1MLKEM1024}
	cnsaConn, err := grpcutil.NewClient(
		grpcutil.ClientConfig{
			Target:         addr,
			Environment:    config.EnvironmentProd,
			ServiceVersion: "0.2.0",
			DefaultTimeout: 2 * time.Second,
		},
		grpcutil.WithClientTLSConfig(cnsaTLS),
	)
	if err != nil {
		t.Fatalf("NewClient(ML-DSA SecP384r1MLKEM1024) error: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := cnsaConn.Close(); closeErr != nil {
			t.Errorf("cnsaConn.Close() error: %v", closeErr)
		}
	})

	if _, callErr := useradminv1.NewAuthServiceClient(cnsaConn).GetJwks(t.Context(), &useradminv1.GetJwksRequest{}); callErr != nil {
		t.Fatalf("ML-DSA SecP384r1MLKEM1024 GetJwks() error: %v", callErr)
	}
	captured := authImpl.lastCaptured()
	if captured.tlsVersion != tls.VersionTLS13 || captured.tlsCurveID != tls.SecP384r1MLKEM1024 {
		t.Fatalf("negotiated TLS = (0x%04x, %s), want (TLS 1.3, SecP384r1MLKEM1024)", captured.tlsVersion, captured.tlsCurveID)
	}
	if captured.peerCN != "user-admin-pq" {
		t.Fatalf("verified ML-DSA peer CN = %q, want user-admin-pq", captured.peerCN)
	}

	// 3. Classical-only client (X25519) is rejected by the PQ-enforcing gRPC server.
	classicalTLS := cliTLS.Clone()
	classicalTLS.CurvePreferences = []tls.CurveID{tls.X25519}
	classicalTLS.VerifyConnection = nil
	classicalConn, err := grpcutil.NewClient(
		grpcutil.ClientConfig{
			Target:         addr,
			Environment:    config.EnvironmentLocal, // Bypass client-side cloud check to test server enforcement.
			DefaultTimeout: time.Second,
		},
		grpcutil.WithClientTLSConfig(classicalTLS),
	)
	if err != nil {
		t.Fatalf("NewClient(classical local) error: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := classicalConn.Close(); closeErr != nil {
			t.Errorf("classicalConn.Close() error: %v", closeErr)
		}
	})
	if _, classicErr := useradminv1.NewAuthServiceClient(classicalConn).GetJwks(t.Context(), &useradminv1.GetJwksRequest{}); classicErr == nil {
		t.Fatal("expected PQ gRPC server to reject classical-only X25519 client")
	}

	// 4. Cloud fail-fast rejects RequirePQ=false and classical custom CurvePreferences.
	disablePQ := false
	for _, env := range []config.Environment{config.EnvironmentDev, config.EnvironmentStaging, config.EnvironmentProd} {
		if _, pqErr := grpcutil.NewServerTLSConfig(env, grpcutil.TLSConfig{
			Enabled:     true,
			MTLSEnabled: true,
			MinVersion:  "1.3",
			CertFile:    srvCertFile,
			KeyFile:     srvKeyFile,
			CAFile:      caFile,
			RequirePQ:   &disablePQ,
		}); !errors.Is(pqErr, grpcutil.ErrInsecureCloudConfig) {
			t.Fatalf("NewServerTLSConfig(%s, RequirePQ=false) = %v, want ErrInsecureCloudConfig", env, pqErr)
		}

		classicalSrv := srvTLS.Clone()
		classicalSrv.CurvePreferences = []tls.CurveID{tls.X25519}
		if _, customErr := grpcutil.NewServer(
			grpcutil.ServerConfig{Service: config.ServiceInfo{Name: "user-admin", Environment: env}},
			grpcutil.WithServerTLSConfig(classicalSrv),
		); !errors.Is(customErr, grpcutil.ErrInsecureCloudConfig) {
			t.Fatalf("NewServer(%s, classical custom TLS) = %v, want ErrInsecureCloudConfig", env, customErr)
		}

		if _, customCliErr := grpcutil.NewClient(
			grpcutil.ClientConfig{Target: addr, Environment: env},
			grpcutil.WithClientTLSConfig(classicalTLS),
		); !errors.Is(customCliErr, grpcutil.ErrInsecureCloudConfig) {
			t.Fatalf("NewClient(%s, classical custom TLS) = %v, want ErrInsecureCloudConfig", env, customCliErr)
		}
	}
}

func TestTLSConfigAdaptersAndDialClient(t *testing.T) {
	pqFalse := false
	serverCfg := config.ServerConfig{
		TLSEnabled:            true,
		MTLSEnabled:           true,
		TLSMinVersion:         "1.3",
		TLSCertFile:           "/mnt/certs/tls.crt",
		TLSKeyFile:            "/mnt/certs/tls.key",
		TLSCAFile:             "/mnt/certs/ca.crt",
		TLSRequirePQ:          &pqFalse,
		TLSAllowPureMLKEM1024: true,
	}

	adaptedServer := grpcutil.TLSConfigFromServerConfig(serverCfg)
	if !adaptedServer.Enabled || !adaptedServer.MTLSEnabled || !adaptedServer.AllowPureMLKEM1024 {
		t.Fatalf("TLSConfigFromServerConfig dropped flags: %+v", adaptedServer)
	}
	if adaptedServer.RequirePQ == nil || *adaptedServer.RequirePQ {
		t.Fatalf("TLSConfigFromServerConfig did not propagate RequirePQ=false: %+v", adaptedServer.RequirePQ)
	}
	// Mutating ServerConfig pointer must not alias adaptedServer.
	*serverCfg.TLSRequirePQ = true
	if *adaptedServer.RequirePQ {
		t.Fatal("expected TLSConfigFromServerConfig to clone RequirePQ pointer")
	}

	encCfg := config.EncryptionConfig{
		TLSRequirePQ:          true,
		TLSAllowPureMLKEM1024: true,
	}
	combined := grpcutil.TLSConfigFromServerAndEncryption(serverCfg, encCfg)
	if combined.RequirePQ == nil || !*combined.RequirePQ || !combined.AllowPureMLKEM1024 {
		t.Fatalf("TLSConfigFromServerAndEncryption unexpected PQ settings: %+v", combined)
	}

	// Verify TLSConfigFromFileOptions copies ServerName and all PQ flags cleanly.
	opts := serverCfg.TLSFileOptions()
	opts.ServerName = "user-admin.user-admin.svc"
	fromOpts := grpcutil.TLSConfigFromFileOptions(true, opts)
	if fromOpts.ServerName != "user-admin.user-admin.svc" || !fromOpts.AllowPureMLKEM1024 {
		t.Fatalf("TLSConfigFromFileOptions unexpected fields: %+v", fromOpts)
	}

	// Verify DialClient dials mTLS PQ endpoints cleanly with telemetry and rejects cloud plaintext.
	dir := t.TempDir()
	pki, err := configtest.GeneratePKI(dir, "localhost")
	if err != nil {
		t.Fatalf("GeneratePKI() error: %v", err)
	}

	rt, exporter := newTestTelemetry(t)
	srv, err := grpcutil.NewServer(
		grpcutil.ServerConfig{
			Service: config.ServiceInfo{Name: "user-admin", Namespace: "user-admin", Environment: config.EnvironmentProd},
			Server: config.ServerConfig{
				Host:          "127.0.0.1",
				GRPCPort:      0,
				TLSEnabled:    true,
				MTLSEnabled:   true,
				TLSMinVersion: "1.3",
				TLSCertFile:   pki.ServerCertFile,
				TLSKeyFile:    pki.ServerKeyFile,
				TLSCAFile:     pki.CACertFile,
			},
			Build: config.NewBuildInfo("0.2.5", "dial123", "2026-12-22T10:00:00Z"),
		},
		grpcutil.WithTelemetry(rt),
	)
	if err != nil {
		t.Fatalf("NewServer(prod) error: %v", err)
	}
	authImpl := &testAuthService{}
	useradminv1.RegisterAuthServiceServer(srv, authImpl)
	addr := startServerLoopback(t, srv)

	cliFileOpts := config.TLSFileOptions{
		MTLSEnabled: true,
		MinVersion:  "1.3",
		CertFile:    pki.ClientCertFile,
		KeyFile:     pki.ClientKeyFile,
		CAFile:      pki.CACertFile,
		ServerName:  "localhost",
	}
	cliTLS := grpcutil.TLSConfigFromFileOptions(true, encCfg.ApplyTLSPolicy(cliFileOpts))
	conn, err := grpcutil.DialClient(addr, config.EnvironmentProd, "0.2.6", 2*time.Second, cliTLS, rt)
	if err != nil {
		t.Fatalf("DialClient(prod) error: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("conn.Close() error: %v", closeErr)
		}
	})

	resp, err := useradminv1.NewAuthServiceClient(conn).GetJwks(t.Context(), &useradminv1.GetJwksRequest{})
	if err != nil {
		t.Fatalf("GetJwks() error: %v", err)
	}
	if resp.GetServiceVersion() != "0.1.0" {
		t.Fatalf("GetJwks().ServiceVersion = %q, want 0.1.0", resp.GetServiceVersion())
	}
	captured := authImpl.lastCaptured()
	if captured.peerVersion != "0.2.6" || captured.tlsVersion != tls.VersionTLS13 {
		t.Fatalf("unexpected captured RPC metadata: %+v", captured)
	}
	sawClient, sawServer := waitForClientAndServerSpans(t, exporter, nil)
	if !sawClient || !sawServer {
		t.Fatalf("expected both client and server spans via DialClient, got client=%v server=%v", sawClient, sawServer)
	}

	if _, badErr := grpcutil.DialClient(addr, config.EnvironmentProd, "0.2.6", 2*time.Second, grpcutil.TLSConfig{}, nil); !errors.Is(badErr, grpcutil.ErrInsecureCloudConfig) {
		t.Fatalf("DialClient(prod plaintext) = %v, want ErrInsecureCloudConfig", badErr)
	}
}
