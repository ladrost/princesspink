// SPDX-License-Identifier: BSD-3-Clause

package telemetry_test

import (
	"context"
	"crypto/tls"
	"errors"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/config/configtest"
	"github.com/ladrost/princesspink/libs/telemetry"
)

func resourceAttrMap(attrs []attribute.KeyValue) map[string]string {
	out := make(map[string]string, len(attrs))
	for _, a := range attrs {
		out[string(a.Key)] = a.Value.String()
	}
	return out
}

func TestInitLocalNoopModeAndResourceIdentity(t *testing.T) {
	ctx := context.Background()
	cfg := telemetry.Config{
		Service: config.ServiceInfo{
			Name:        "user-admin",
			Namespace:   "user-admin",
			Environment: config.EnvironmentLocal,
			InstanceID:  "user-admin-pod-0",
		},
		Telemetry: config.TelemetryConfig{
			TraceSampleRatio: 1.0,
			MetricsEnabled:   true,
			AdminPort:        9090,
			ShutdownTimeout:  5 * time.Second,
		},
	}
	build := config.NewBuildInfo("0.2.1", "abc1234", "2026-12-03T10:00:00Z")

	rt, err := telemetry.Init(ctx, cfg, build)
	if err != nil {
		t.Fatalf("Init(local no-op) unexpected error: %v", err)
	}
	t.Cleanup(func() {
		if shutErr := rt.Shutdown(context.Background()); shutErr != nil {
			t.Errorf("Shutdown() error: %v", shutErr)
		}
	})

	if rt.TracingExportEnabled() {
		t.Fatal("TracingExportEnabled() = true when OTLPEndpoint is unset, want false (local no-op fallback)")
	}
	if !rt.MetricsEnabled() {
		t.Fatal("MetricsEnabled() = false, want true")
	}

	attrs := resourceAttrMap(rt.Resource().Attributes())
	wantAttrs := map[string]string{
		"service.name":                "user-admin",
		"service.version":             "0.2.1",
		"service.namespace":           "user-admin",
		"deployment.environment":      "local",
		"deployment.environment.name": "local",
		"service.instance.id":         "user-admin-pod-0",
	}
	for k, want := range wantAttrs {
		if got := attrs[k]; got != want {
			t.Errorf("resource[%q] = %q, want %q", k, got, want)
		}
	}

	// Verify global W3C TraceContext + Baggage propagators are installed.
	fields := otel.GetTextMapPropagator().Fields()
	fieldSet := make(map[string]bool, len(fields))
	for _, f := range fields {
		fieldSet[f] = true
	}
	for _, wantField := range []string{"traceparent", "tracestate", "baggage"} {
		if !fieldSet[wantField] {
			t.Errorf("global propagator missing W3C field %q (got %v)", wantField, fields)
		}
	}

	// Local no-op mode still produces valid W3C trace/span IDs for log correlation.
	spanCtx, span := rt.Tracer("test").Start(ctx, "local.op")
	sc := trace.SpanFromContext(spanCtx).SpanContext()
	span.End()
	if !sc.IsValid() {
		t.Fatal("expected valid SpanContext in local no-op mode for log-trace correlation")
	}

	// Prometheus /metrics remains active in local no-op mode and exports Go runtime metrics.
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/metrics", nil)
	rt.AdminHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /metrics status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "target_info") || !strings.Contains(body, `service_name="user-admin"`) {
		t.Errorf("expected target_info with service_name in /metrics output:\n%s", body)
	}
	if !strings.Contains(body, "go_") {
		t.Errorf("expected Go runtime metrics in /metrics output:\n%s", body)
	}

	// Shutdown must be idempotent.
	if err := rt.Shutdown(ctx); err != nil {
		t.Fatalf("first Shutdown() error: %v", err)
	}
	if err := rt.Shutdown(ctx); err != nil {
		t.Fatalf("second Shutdown() error: %v", err)
	}
}

func TestInitParentBasedSampling(t *testing.T) {
	ctx := context.Background()
	exporter := tracetest.NewInMemoryExporter()

	rt, err := telemetry.Init(
		ctx,
		telemetry.Config{
			Service: config.ServiceInfo{
				Name:        "sim-conception",
				Namespace:   "simulation",
				Environment: config.EnvironmentLocal,
			},
			Telemetry: config.TelemetryConfig{
				TraceSampleRatio: 0.0,
				MetricsEnabled:   false,
				AdminPort:        9090,
				ShutdownTimeout:  2 * time.Second,
			},
		},
		config.NewBuildInfo("0.1.0", "deadbee", "2026-12-03T10:00:00Z"),
		telemetry.WithSpanExporter(exporter),
		telemetry.WithSyncSpanProcessor(),
		telemetry.WithRegisterGlobals(false),
	)
	if err != nil {
		t.Fatalf("Init() error: %v", err)
	}
	defer func() {
		if shutErr := rt.Shutdown(ctx); shutErr != nil {
			t.Errorf("Shutdown() error: %v", shutErr)
		}
	}()

	// Root span with sample ratio 0.0 must not be sampled.
	_, rootSpan := rt.Tracer("sim").Start(ctx, "unsampled.root")
	rootSpan.End()
	if got := len(exporter.GetSpans()); got != 0 {
		t.Fatalf("expected 0 spans for unsampled root with ratio 0.0, got %d", got)
	}

	// Child span inheriting a remote sampled parent must still be sampled (ParentBased).
	traceID, err := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	if err != nil {
		t.Fatalf("TraceIDFromHex: %v", err)
	}
	parentSpanID, err := trace.SpanIDFromHex("00f067aa0ba902b7")
	if err != nil {
		t.Fatalf("SpanIDFromHex: %v", err)
	}
	parentCtx := trace.ContextWithRemoteSpanContext(ctx, trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     parentSpanID,
		TraceFlags: trace.FlagsSampled,
		Remote:     true,
	}))
	_, childSpan := rt.Tracer("sim").Start(parentCtx, "sampled.child")
	childSpan.End()

	spans := exporter.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("expected 1 sampled child span via ParentBased sampler, got %d", len(spans))
	}
	if spans[0].SpanContext.TraceID() != traceID {
		t.Errorf("child TraceID = %s, want %s", spans[0].SpanContext.TraceID(), traceID)
	}
	if spans[0].Parent.SpanID() != parentSpanID {
		t.Errorf("child ParentSpanID = %s, want %s", spans[0].Parent.SpanID(), parentSpanID)
	}
}

type blockingSpanExporter struct {
	started chan struct{}
}

func (e *blockingSpanExporter) ExportSpans(_ context.Context, _ []sdktrace.ReadOnlySpan) error {
	return nil
}

func (e *blockingSpanExporter) Shutdown(ctx context.Context) error {
	close(e.started)
	<-ctx.Done()
	return ctx.Err()
}

func TestShutdownEnforcesBoundedTimeout(t *testing.T) {
	ctx := context.Background()
	exp := &blockingSpanExporter{started: make(chan struct{})}

	rt, err := telemetry.Init(
		ctx,
		telemetry.Config{
			Service: config.ServiceInfo{
				Name:        "stats-aggregator",
				Namespace:   "statistics",
				Environment: config.EnvironmentLocal,
			},
			Telemetry: config.TelemetryConfig{
				TraceSampleRatio: 1.0,
				MetricsEnabled:   false,
				AdminPort:        9090,
				ShutdownTimeout:  80 * time.Millisecond,
			},
		},
		config.CurrentBuildInfo(),
		telemetry.WithSpanExporter(exp),
		telemetry.WithRegisterGlobals(false),
	)
	if err != nil {
		t.Fatalf("Init() error: %v", err)
	}

	start := time.Now()
	shutErr := rt.Shutdown(context.Background())
	elapsed := time.Since(start)

	if !errors.Is(shutErr, context.DeadlineExceeded) {
		t.Fatalf("Shutdown() error = %v, want context.DeadlineExceeded", shutErr)
	}
	if elapsed > time.Second {
		t.Fatalf("Shutdown() took %s, expected bounded ~80ms timeout", elapsed)
	}
}

func TestInitCloudFailFastRejectsInsecureOTLPAndMetrics(t *testing.T) {
	pki := configtest.NewTestPKI(t, "telemetry-client")

	validCloudTelemetry := func() config.TelemetryConfig {
		return config.TelemetryConfig{
			OTLPEndpoint:              "https://otel-collector.observability.svc:4317",
			OTLPInsecure:              false,
			OTLPTLSEnabled:            true,
			OTLPMTLSEnabled:           true,
			OTLPTLSMinVersion:         "1.3",
			OTLPTLSCertFile:           pki.ClientCertFile,
			OTLPTLSKeyFile:            pki.ClientKeyFile,
			OTLPTLSCAFile:             pki.CACertFile,
			OTLPTLSInsecureSkipVerify: false,
			TraceSampleRatio:          0.25,
			MetricsEnabled:            true,
			MetricsTLSEnabled:         true,
			AdminPort:                 9090,
			ShutdownTimeout:           5 * time.Second,
		}
	}

	cloudEnvs := []config.Environment{
		config.EnvironmentDev,
		config.EnvironmentStaging,
		config.EnvironmentProd,
	}

	cases := []struct {
		name   string
		mutate func(*config.TelemetryConfig)
	}{
		{
			name: "OTLPInsecure enabled",
			mutate: func(tc *config.TelemetryConfig) {
				tc.OTLPInsecure = true
				tc.OTLPTLSEnabled = false
				tc.OTLPMTLSEnabled = false
			},
		},
		{
			name: "OTLP TLS disabled",
			mutate: func(tc *config.TelemetryConfig) {
				tc.OTLPTLSEnabled = false
				tc.OTLPMTLSEnabled = false
			},
		},
		{
			name: "OTLP mTLS disabled",
			mutate: func(tc *config.TelemetryConfig) {
				tc.OTLPMTLSEnabled = false
			},
		},
		{
			name: "OTLP TLS 1.2 downgraded",
			mutate: func(tc *config.TelemetryConfig) {
				tc.OTLPTLSMinVersion = "1.2"
			},
		},
		{
			name: "OTLP TLSInsecureSkipVerify enabled",
			mutate: func(tc *config.TelemetryConfig) {
				tc.OTLPTLSInsecureSkipVerify = true
			},
		},
		{
			name: "OTLP plaintext http endpoint",
			mutate: func(tc *config.TelemetryConfig) {
				tc.OTLPEndpoint = "http://otel-collector.observability.svc:4317"
			},
		},
		{
			name: "OTLP plaintext grpc endpoint",
			mutate: func(tc *config.TelemetryConfig) {
				tc.OTLPEndpoint = "grpc://otel-collector.observability.svc:4317"
			},
		},
		{
			name: "OTLP missing client cert",
			mutate: func(tc *config.TelemetryConfig) {
				tc.OTLPTLSCertFile = ""
			},
		},
		{
			name: "Metrics enabled without MetricsTLSEnabled",
			mutate: func(tc *config.TelemetryConfig) {
				tc.MetricsEnabled = true
				tc.MetricsTLSEnabled = false
			},
		},
	}

	for _, env := range cloudEnvs {
		for _, tc := range cases {
			t.Run(env.String()+"/"+tc.name, func(t *testing.T) {
				telCfg := validCloudTelemetry()
				tc.mutate(&telCfg)

				rt, err := telemetry.Init(
					context.Background(),
					telemetry.Config{
						Service: config.ServiceInfo{
							Name:        "user-admin",
							Namespace:   "user-admin",
							Environment: env,
						},
						Telemetry: telCfg,
					},
					config.CurrentBuildInfo(),
					telemetry.WithRegisterGlobals(false),
				)
				if err == nil {
					if shutErr := rt.Shutdown(context.Background()); shutErr != nil {
						t.Errorf("unexpected shutdown error: %v", shutErr)
					}
					t.Fatalf("Init(%s, %s) succeeded, expected fail-fast ErrInsecureCloudConfig", env, tc.name)
				}
				if !errors.Is(err, telemetry.ErrInsecureCloudConfig) {
					t.Errorf("err = %v, want errors.Is(..., telemetry.ErrInsecureCloudConfig)", err)
				}
				if !errors.Is(err, config.ErrInsecureCloudConfig) {
					t.Errorf("err = %v, want errors.Is(..., config.ErrInsecureCloudConfig)", err)
				}
			})
		}
	}
}

func TestInitCloudValidMTLSOTLPAndLocalInsecureOTLP(t *testing.T) {
	pki := configtest.NewTestPKI(t, "telemetry-client")
	ctx := context.Background()

	for _, endpoint := range []string{
		"https://127.0.0.1:4317",
		"grpcs://127.0.0.1:4317",
		"127.0.0.1:4317",
	} {
		t.Run("cloud_mtls/"+endpoint, func(t *testing.T) {
			rt, err := telemetry.Init(
				ctx,
				telemetry.Config{
					Service: config.ServiceInfo{
						Name:        "sheet-aggregator",
						Namespace:   "character-sheet",
						Environment: config.EnvironmentProd,
					},
					Telemetry: config.TelemetryConfig{
						OTLPEndpoint:      endpoint,
						OTLPTLSEnabled:    true,
						OTLPMTLSEnabled:   true,
						OTLPTLSMinVersion: "1.3",
						OTLPTLSCertFile:   pki.ClientCertFile,
						OTLPTLSKeyFile:    pki.ClientKeyFile,
						OTLPTLSCAFile:     pki.CACertFile,
						TraceSampleRatio:  0.2,
						MetricsEnabled:    true,
						MetricsTLSEnabled: true,
						AdminPort:         9090,
						ShutdownTimeout:   200 * time.Millisecond,
					},
				},
				config.NewBuildInfo("0.3.0", "1234567", "2026-12-03T10:00:00Z"),
				telemetry.WithRegisterGlobals(false),
				telemetry.WithRuntimeMetrics(false),
			)
			if err != nil {
				t.Fatalf("Init(prod mTLS, %s) unexpected error: %v", endpoint, err)
			}
			if !rt.TracingExportEnabled() {
				t.Fatal("TracingExportEnabled() = false, want true")
			}
			if err := rt.Shutdown(ctx); err != nil {
				t.Fatalf("Shutdown() unexpected error: %v", err)
			}
		})
	}

	t.Run("local allows insecure OTLP endpoint", func(t *testing.T) {
		rt, err := telemetry.Init(
			ctx,
			telemetry.Config{
				Service: config.ServiceInfo{
					Name:        "chat-service",
					Namespace:   "chat",
					Environment: config.EnvironmentLocal,
				},
				Telemetry: config.TelemetryConfig{
					OTLPEndpoint:     "127.0.0.1:4317",
					OTLPInsecure:     true,
					TraceSampleRatio: 1.0,
					MetricsEnabled:   false,
					AdminPort:        9090,
					ShutdownTimeout:  200 * time.Millisecond,
				},
			},
			config.CurrentBuildInfo(),
			telemetry.WithRegisterGlobals(false),
		)
		if err != nil {
			t.Fatalf("Init(local insecure OTLP) unexpected error: %v", err)
		}
		if !rt.TracingExportEnabled() {
			t.Fatal("TracingExportEnabled() = false, want true")
		}
		if err := rt.Shutdown(ctx); err != nil {
			t.Fatalf("Shutdown() unexpected error: %v", err)
		}
	})

	t.Run("cloud rejects nonexistent mTLS cert file", func(t *testing.T) {
		_, err := telemetry.Init(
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
					OTLPTLSCertFile:   filepath.Join(t.TempDir(), "missing.crt"),
					OTLPTLSKeyFile:    pki.ClientKeyFile,
					OTLPTLSCAFile:     pki.CACertFile,
					TraceSampleRatio:  1.0,
					MetricsEnabled:    true,
					MetricsTLSEnabled: true,
				},
			},
			config.CurrentBuildInfo(),
			telemetry.WithRegisterGlobals(false),
		)
		if !errors.Is(err, telemetry.ErrTLSConfig) {
			t.Fatalf("Init(missing cert) error = %v, want ErrTLSConfig", err)
		}
	})
}

func TestInitRejectsInvalidConfigAndOptions(t *testing.T) {
	ctx := context.Background()

	_, err := telemetry.Init(
		ctx,
		telemetry.Config{
			Service: config.ServiceInfo{
				Name:        "",
				Environment: "invalid",
			},
			Telemetry: config.TelemetryConfig{
				OTLPEndpoint:      "ftp://collector:4317",
				OTLPInsecure:      true,
				OTLPTLSEnabled:    true,
				OTLPTLSMinVersion: "1.0",
				TraceSampleRatio:  math.NaN(),
				AdminPort:         70000,
				ShutdownTimeout:   -time.Second,
			},
		},
		config.CurrentBuildInfo(),
		telemetry.WithSpanExporter(nil),
		telemetry.WithMetricReader(nil),
		telemetry.WithPrometheusRegistry(nil),
		telemetry.WithLogger(nil),
		telemetry.WithProbeReadinessTimeout(0),
	)
	if !errors.Is(err, telemetry.ErrInvalidConfig) {
		t.Fatalf("Init(invalid config) error = %v, want ErrInvalidConfig", err)
	}
}

func TestRecordSpanErrorAndMetricsDisabledAdminRoute(t *testing.T) {
	ctx := context.Background()
	exporter := tracetest.NewInMemoryExporter()

	rt, err := telemetry.Init(
		ctx,
		telemetry.Config{
			Service: config.ServiceInfo{
				Name:        "sim-dna",
				Namespace:   "simulation",
				Environment: config.EnvironmentLocal,
			},
			Telemetry: config.TelemetryConfig{
				TraceSampleRatio: 1.0,
				MetricsEnabled:   false,
			},
		},
		config.CurrentBuildInfo(),
		telemetry.WithSpanExporter(exporter),
		telemetry.WithSyncSpanProcessor(),
		telemetry.WithRegisterGlobals(false),
	)
	if err != nil {
		t.Fatalf("Init() error: %v", err)
	}
	defer func() {
		if shutErr := rt.Shutdown(ctx); shutErr != nil {
			t.Errorf("Shutdown() error: %v", shutErr)
		}
	}()

	// Safe no-ops on nil span/err.
	telemetry.RecordSpanError(nil, errors.New("ignored"))
	_, span := rt.Tracer("test").Start(ctx, "failing.op")
	telemetry.RecordSpanError(span, nil)
	telemetry.RecordSpanError(span, errors.New("expected boom"))
	span.End()

	spans := exporter.GetSpans()
	if len(spans) != 1 || spans[0].Status.Description != "expected boom" {
		t.Fatalf("unexpected span after RecordSpanError: %+v", spans)
	}

	// /metrics must return 404 when MetricsEnabled is false.
	rec := httptest.NewRecorder()
	rt.AdminHandler().ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /metrics when disabled status = %d, want 404", rec.Code)
	}
}

func TestOTLPExporterPropagatesPQHybridTLS13(t *testing.T) {
	pki := configtest.NewTestPKI(t, "otlp-exporter-client")

	cases := []struct {
		name             string
		serverCurves     []tls.CurveID
		wantHandshakeErr bool
		wantCurve        tls.CurveID
	}{
		{
			name:         "default OTLP exporter negotiates X25519MLKEM768",
			serverCurves: []tls.CurveID{tls.SecP384r1MLKEM1024, tls.X25519MLKEM768, tls.SecP256r1MLKEM768},
			wantCurve:    tls.X25519MLKEM768,
		},
		{
			name:         "OTLP exporter negotiates SecP384r1MLKEM1024 with CNSA collector",
			serverCurves: []tls.CurveID{tls.SecP384r1MLKEM1024},
			wantCurve:    tls.SecP384r1MLKEM1024,
		},
		{
			name:             "OTLP exporter rejects classical-only X25519 collector",
			serverCurves:     []tls.CurveID{tls.X25519},
			wantHandshakeErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			var lc net.ListenConfig
			ln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatalf("listen loopback OTLP collector: %v", err)
			}
			defer func() {
				if closeErr := ln.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
					t.Errorf("close collector listener: %v", closeErr)
				}
			}()

			collectorTLS := &tls.Config{
				MinVersion:       tls.VersionTLS13,
				CurvePreferences: tc.serverCurves,
				Certificates:     []tls.Certificate{pki.ServerCert},
				ClientCAs:        pki.CAPool,
				ClientAuth:       tls.RequireAndVerifyClientCert,
				NextProtos:       []string{"h2"},
			}

			type collectorResult struct {
				state tls.ConnectionState
				err   error
			}
			resCh := make(chan collectorResult, 1)
			go func() {
				rawConn, acceptErr := ln.Accept()
				if acceptErr != nil {
					resCh <- collectorResult{err: acceptErr}
					return
				}
				tlsConn := tls.Server(rawConn, collectorTLS)
				defer func() {
					if closeErr := tlsConn.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
						t.Errorf("close collector tls conn: %v", closeErr)
					}
				}()

				hsErr := tlsConn.HandshakeContext(ctx)
				resCh <- collectorResult{state: tlsConn.ConnectionState(), err: hsErr}
			}()

			rt, err := telemetry.Init(
				ctx,
				telemetry.Config{
					Service: config.ServiceInfo{
						Name:        "user-admin",
						Namespace:   "user-admin",
						Environment: config.EnvironmentProd,
					},
					Telemetry: config.TelemetryConfig{
						OTLPEndpoint:      "https://" + ln.Addr().String(),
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
						ShutdownTimeout:   400 * time.Millisecond,
					},
				},
				config.CurrentBuildInfo(),
				telemetry.WithRegisterGlobals(false),
				telemetry.WithRuntimeMetrics(false),
			)
			if err != nil {
				t.Fatalf("Init(prod OTLP) unexpected error: %v", err)
			}

			// Emit a span and trigger a bounded flush via Shutdown so the OTLP/gRPC
			// exporter completes a real TLS 1.3 mTLS handshake against the collector.
			_, span := rt.Tracer("pq-test").Start(ctx, "pq.otlp.probe")
			span.End()

			shutCtx, shutCancel := context.WithTimeout(ctx, 500*time.Millisecond)
			if shutErr := rt.Shutdown(shutCtx); shutErr != nil {
				t.Logf("stub collector shutdown note: %v", shutErr)
			}
			shutCancel()

			select {
			case res := <-resCh:
				if tc.wantHandshakeErr {
					if res.err == nil {
						t.Fatalf("expected OTLP TLS handshake failure against classical collector, got CurveID=%s", res.state.CurveID)
					}
					return
				}
				if res.err != nil {
					t.Fatalf("OTLP collector TLS handshake failed: %v", res.err)
				}
				if res.state.Version != tls.VersionTLS13 {
					t.Fatalf("OTLP negotiated TLS version = 0x%04x, want TLS 1.3", res.state.Version)
				}
				if res.state.CurveID != tc.wantCurve {
					t.Fatalf("OTLP negotiated CurveID = %s, want %s", res.state.CurveID, tc.wantCurve)
				}
				if len(res.state.VerifiedChains) == 0 || res.state.VerifiedChains[0][0].Subject.CommonName != "otlp-exporter-client" {
					t.Fatalf("OTLP mTLS verified client cert mismatch: %+v", res.state.VerifiedChains)
				}
			case <-ctx.Done():
				t.Fatal("timed out waiting for OTLP exporter TLS handshake on loopback collector")
			}
		})
	}
}
