// SPDX-License-Identifier: BSD-3-Clause

package grpctel_test

import (
	"context"
	"net"
	"testing"

	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/stats"

	"github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/telemetry/grpctel"
)

type echoServer interface {
	Ping(ctx context.Context, req *healthpb.HealthCheckRequest) (*healthpb.HealthCheckResponse, error)
}

type echoServerImpl struct {
	seenTraceID trace.TraceID
	seenTier    string
}

func (s *echoServerImpl) Ping(ctx context.Context, _ *healthpb.HealthCheckRequest) (*healthpb.HealthCheckResponse, error) {
	s.seenTraceID = trace.SpanFromContext(ctx).SpanContext().TraceID()
	s.seenTier = baggage.FromContext(ctx).Member("eco.tier").Value()
	return &healthpb.HealthCheckResponse{Status: healthpb.HealthCheckResponse_SERVING}, nil
}

var echoServiceDesc = grpc.ServiceDesc{
	ServiceName: "princesspink.test.v1.EchoService",
	HandlerType: (*echoServer)(nil),
	Methods: []grpc.MethodDesc{
		{
			MethodName: "Ping",
			Handler: func(srv any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
				in := new(healthpb.HealthCheckRequest)
				if err := dec(in); err != nil {
					return nil, err
				}
				impl, ok := srv.(echoServer)
				if !ok {
					return nil, grpc.ErrServerStopped
				}
				if interceptor == nil {
					return impl.Ping(ctx, in)
				}
				info := &grpc.UnaryServerInfo{
					Server:     srv,
					FullMethod: "/princesspink.test.v1.EchoService/Ping",
				}
				handler := func(callCtx context.Context, req any) (any, error) {
					typedReq, reqOK := req.(*healthpb.HealthCheckRequest)
					if !reqOK {
						return nil, grpc.ErrServerStopped
					}
					return impl.Ping(callCtx, typedReq)
				}
				return interceptor(ctx, in, info, handler)
			},
		},
	},
	Streams:  []grpc.StreamDesc{},
	Metadata: "echo.proto",
}

func TestGRPCStatsHandlersPropagateW3CAndFilterHealth(t *testing.T) {
	ctx := context.Background()
	exporter := tracetest.NewInMemoryExporter()

	rt, err := telemetry.Init(
		ctx,
		telemetry.Config{
			Service: config.ServiceInfo{
				Name:        "sheet-aggregator",
				Namespace:   "character-sheet",
				Environment: config.EnvironmentLocal,
			},
			Telemetry: config.TelemetryConfig{
				TraceSampleRatio: 1.0,
				MetricsEnabled:   false,
			},
		},
		config.NewBuildInfo("0.1.0", "abc1234", "2026-12-03T10:00:00Z"),
		telemetry.WithSpanExporter(exporter),
		telemetry.WithSyncSpanProcessor(),
		telemetry.WithRegisterGlobals(false),
	)
	if err != nil {
		t.Fatalf("telemetry.Init() error: %v", err)
	}
	defer func() {
		if shutErr := rt.Shutdown(ctx); shutErr != nil {
			t.Errorf("Shutdown() error: %v", shutErr)
		}
	}()

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
	}

	echoImpl := &echoServerImpl{}
	srv := grpc.NewServer(grpc.StatsHandler(grpctel.NewServerHandler(grpctel.WithRuntime(rt))))
	srv.RegisterService(&echoServiceDesc, echoImpl)
	healthSrv := health.NewServer()
	healthSrv.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(srv, healthSrv)

	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.Serve(ln)
	}()
	t.Cleanup(func() {
		srv.GracefulStop()
		if serveErr := <-serveErrCh; serveErr != nil {
			t.Errorf("grpc.Serve() error: %v", serveErr)
		}
	})

	conn, err := grpc.NewClient(
		ln.Addr().String(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(grpctel.NewClientHandler(grpctel.WithRuntime(rt))),
	)
	if err != nil {
		t.Fatalf("grpc.NewClient() error: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("conn.Close() error: %v", closeErr)
		}
	})

	// 1. Health Check RPC must not create a server span due to default skip filter.
	healthClient := healthpb.NewHealthClient(conn)
	if _, checkErr := healthClient.Check(ctx, &healthpb.HealthCheckRequest{}); checkErr != nil {
		t.Fatalf("Health.Check() error: %v", checkErr)
	}
	for _, s := range exporter.GetSpans() {
		if s.SpanKind == trace.SpanKindServer {
			t.Fatalf("expected Health.Check to be skipped on server, got server span %q", s.Name)
		}
	}
	exporter.Reset()

	// 2. Normal RPC propagates W3C traceparent and baggage end-to-end.
	member, err := baggage.NewMember("eco.tier", "gameplay-sheets")
	if err != nil {
		t.Fatalf("baggage.NewMember: %v", err)
	}
	bag, err := baggage.New(member)
	if err != nil {
		t.Fatalf("baggage.New: %v", err)
	}

	callCtx, rootSpan := rt.Tracer("caller").Start(baggage.ContextWithBaggage(ctx, bag), "aggregate.sheet")
	wantTraceID := rootSpan.SpanContext().TraceID()
	resp := new(healthpb.HealthCheckResponse)
	invokeErr := conn.Invoke(callCtx, "/princesspink.test.v1.EchoService/Ping", &healthpb.HealthCheckRequest{}, resp)
	rootSpan.End()
	if invokeErr != nil {
		t.Fatalf("EchoService.Ping invoke error: %v", invokeErr)
	}

	if echoImpl.seenTraceID != wantTraceID {
		t.Errorf("server saw TraceID = %s, want %s", echoImpl.seenTraceID, wantTraceID)
	}
	if echoImpl.seenTier != "gameplay-sheets" {
		t.Errorf("server saw baggage eco.tier = %q, want gameplay-sheets", echoImpl.seenTier)
	}

	var sawClientSpan, sawServerSpan bool
	for _, s := range exporter.GetSpans() {
		if s.SpanContext.TraceID() != wantTraceID {
			t.Errorf("span %q TraceID = %s, want %s", s.Name, s.SpanContext.TraceID(), wantTraceID)
		}
		if s.SpanKind == trace.SpanKindClient {
			sawClientSpan = true
		}
		if s.SpanKind == trace.SpanKindServer {
			sawServerSpan = true
		}
	}
	if !sawClientSpan || !sawServerSpan {
		t.Fatalf("expected both client and server spans, got client=%v server=%v", sawClientSpan, sawServerSpan)
	}

	// 3. Explicit provider/propagator/skip-methods/filter options construct valid handlers.
	customServerHandler := grpctel.NewServerHandler(
		grpctel.WithTracerProvider(rt.TracerProvider()),
		grpctel.WithMeterProvider(rt.MeterProvider()),
		grpctel.WithPropagator(rt.Propagator()),
		grpctel.WithSkipMethods("/princesspink.test.v1.EchoService/Ping"),
		grpctel.WithFilter(func(*stats.RPCTagInfo) bool { return true }),
	)
	customClientHandler := grpctel.NewClientHandler(
		grpctel.WithTracerProvider(rt.TracerProvider()),
		grpctel.WithMeterProvider(rt.MeterProvider()),
		grpctel.WithPropagator(rt.Propagator()),
	)
	if customServerHandler == nil || customClientHandler == nil {
		t.Fatal("expected non-nil custom gRPC stats handlers")
	}
}
