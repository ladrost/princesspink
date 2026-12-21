// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/character-registry/internal/config"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/refdata"
)

func loadTestRefDatasets(t *testing.T) *refdata.LoadedDatasets {
	t.Helper()
	refDir := filepath.Join("..", "..", "..", "..", "data", "refdata")
	ds, err := refdata.LoadAndVerify(
		context.Background(),
		filepath.Join(refDir, "manifest.json"),
		filepath.Join(refDir, "desire_reference_curves.sqlite"),
		filepath.Join(refDir, "mammary_reference_curves.sqlite"),
	)
	if err != nil {
		t.Fatalf("LoadAndVerify: %v", err)
	}
	return ds
}

func mustMarshalTestErasureEnvelope(t *testing.T, reqID, userID, eventID uuid.UUID, corrID uuid.CorrelationID) []byte {
	t.Helper()
	anyEv, err := anypb.New(&useradminv1.UserGdprErasureCompletedEvent{
		RequestId: &commonv1.Uuid{Value: reqID.String()},
		UserId:    &commonv1.Uuid{Value: userID.String()},
	})
	if err != nil {
		t.Fatalf("anypb.New: %v", err)
	}
	wire, err := proto.Marshal(&commonv1.EventEnvelope{
		EventId:       &commonv1.Uuid{Value: eventID.String()},
		Subject:       SubjectUserGDPRErasureCompleted,
		CorrelationId: &commonv1.Uuid{Value: corrID.UUID().String()},
		Payload:       anyEv,
	})
	if err != nil {
		t.Fatalf("proto.Marshal: %v", err)
	}
	return wire
}

type mockJS struct {
	jetstream.JetStream
	stream jetstream.Stream
	err    error
}

func (m *mockJS) Stream(_ context.Context, _ string) (jetstream.Stream, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.stream, nil
}

type mockJSStream struct {
	jetstream.Stream
	cons jetstream.Consumer
	err  error
}

func (m *mockJSStream) CreateOrUpdateConsumer(_ context.Context, _ jetstream.ConsumerConfig) (jetstream.Consumer, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.cons, nil
}

type mockJSConsumer struct {
	jetstream.Consumer
	cc  *mockConsumeCtx
	err error
}

func (m *mockJSConsumer) Consume(handler jetstream.MessageHandler, _ ...jetstream.PullConsumeOpt) (jetstream.ConsumeContext, error) {
	if m.err != nil {
		return nil, m.err
	}
	m.cc.handler = handler
	return m.cc, nil
}

type mockConsumeCtx struct {
	handler jetstream.MessageHandler
	closed  chan struct{}
	stopped bool
	drained bool
}

func (m *mockConsumeCtx) Stop()                   { m.stopped = true }
func (m *mockConsumeCtx) Drain()                  { m.drained = true; closeIfOpen(m.closed) }
func (m *mockConsumeCtx) Closed() <-chan struct{} { return m.closed }

func closeIfOpen(ch chan struct{}) {
	select {
	case <-ch:
	default:
		close(ch)
	}
}

type mockJSMsg struct {
	jetstream.Msg
	data   []byte
	acked  bool
	naked  bool
	termed bool
}

func (m *mockJSMsg) Data() []byte         { return m.data }
func (m *mockJSMsg) Subject() string      { return SubjectUserGDPRErasureCompleted }
func (m *mockJSMsg) Headers() nats.Header { return nats.Header{} }
func (m *mockJSMsg) Ack() error           { m.acked = true; return nil }
func (m *mockJSMsg) Nak() error           { m.naked = true; return nil }
func (m *mockJSMsg) Term() error          { m.termed = true; return nil }

func TestGDPRErasureConsumerLifecycleAndUpstreamErrorMappings(t *testing.T) {
	t.Parallel()

	rt, err := telemetry.Init(
		context.Background(),
		telemetry.Config{
			Service:   sharedcfg.ServiceInfo{Name: "character-registry", Namespace: "character-sheet", Environment: sharedcfg.EnvironmentLocal},
			Telemetry: sharedcfg.TelemetryConfig{AdminPort: 9091, ShutdownTimeout: time.Second, TraceSampleRatio: 1.0, OTLPTLSMinVersion: "1.3"},
			Server:    sharedcfg.ServerConfig{Host: "127.0.0.1", HTTPPort: 8080, GRPCPort: 50051, AdminPort: 9091, ReadTimeout: time.Second, WriteTimeout: time.Second, IdleTimeout: time.Second, ShutdownTimeout: time.Second},
		},
		sharedcfg.NewBuildInfo("0.2.0", "test", "now"),
	)
	if err != nil {
		t.Fatalf("telemetry.Init: %v", err)
	}
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if shutErr := rt.Shutdown(shutCtx); shutErr != nil {
			t.Errorf("telemetry.Shutdown: %v", shutErr)
		}
	}()

	uid, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7(uid): %v", err)
	}
	reqID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7(reqID): %v", err)
	}
	evID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7(evID): %v", err)
	}
	corrID, err := uuid.NewCorrelationID()
	if err != nil {
		t.Fatalf("uuid.NewCorrelationID: %v", err)
	}

	st := &opStore{erasureRes: domain.ErasureResult{DetachedCharacterCount: 1, CancelledPendingTransfers: 1}}
	mockAck := &mockGdprAckClient{}
	ackClient, err := NewUserAdminGdprAckClient(mockAck)
	if err != nil {
		t.Fatalf("NewUserAdminGdprAckClient: %v", err)
	}
	cc := &mockConsumeCtx{closed: make(chan struct{})}
	js := &mockJS{stream: &mockJSStream{cons: &mockJSConsumer{cc: cc}}}

	cfg := svccfg.GDPRConsumerConfig{
		StreamName:   svccfg.DefaultGDPRStreamName,
		ConsumerName: svccfg.DefaultGDPRConsumerName,
		PollTimeout:  time.Second,
		BatchSize:    16,
	}
	consumer, err := NewGDPRErasureConsumer(js, st, ackClient, &stubNotifier{}, cfg, "0.2.0", slog.New(slog.DiscardHandler), rt)
	if err != nil {
		t.Fatalf("NewGDPRErasureConsumer: %v", err)
	}

	if startErr := consumer.Start(context.Background()); startErr != nil {
		t.Fatalf("consumer.Start: %v", startErr)
	}
	if dupErr := consumer.Start(context.Background()); !errors.Is(dupErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected ErrFailedPrecondition on duplicate Start, got %v", dupErr)
	}

	wire := mustMarshalTestErasureEnvelope(t, reqID, uid, evID, corrID)

	okMsg := &mockJSMsg{data: wire}
	cc.handler(okMsg)
	if !okMsg.acked || mockAck.called != 1 {
		t.Fatalf("expected Ack + 1 Art.19 ack call, got ack=%v called=%d", okMsg.acked, mockAck.called)
	}

	badMsg := &mockJSMsg{data: []byte("corrupt")}
	cc.handler(badMsg)
	if !badMsg.termed {
		t.Fatal("expected Term on malformed message")
	}

	st.erasureErr = errors.New("transient pg down")
	retryMsg := &mockJSMsg{data: wire}
	cc.handler(retryMsg)
	if !retryMsg.naked {
		t.Fatal("expected Nak on transient error")
	}

	shutCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if shutErr := consumer.Shutdown(shutCtx); shutErr != nil {
		t.Fatalf("consumer.Shutdown: %v", shutErr)
	}

	// Verify mapUpstreamGRPCError & localRBACAuthorizer coverage cleanly.
	for _, tc := range []struct {
		code codes.Code
		want error
	}{
		{codes.InvalidArgument, domain.ErrInvalidArgument},
		{codes.Unauthenticated, domain.ErrUnauthenticated},
		{codes.PermissionDenied, domain.ErrPermissionDenied},
		{codes.NotFound, domain.ErrNotFound},
		{codes.AlreadyExists, domain.ErrConflict},
		{codes.FailedPrecondition, domain.ErrFailedPrecondition},
	} {
		if err := mapUpstreamGRPCError("op", status.Error(tc.code, "boom")); !errors.Is(err, tc.want) {
			t.Fatalf("mapUpstreamGRPCError(%s) = %v, want %v", tc.code, err, tc.want)
		}
	}

	loc := localRBACAuthorizer{}
	if dec, aErr := loc.AuthorizeAction(context.Background(), domain.Actor{UserID: uid, Role: domain.RoleSystemAdmin}, 0, nil, nil, false); aErr != nil || dec.Allowed {
		t.Fatalf("expected SYSTEM_ADMIN denied, got dec=%+v err=%v", dec, aErr)
	}
	if dec, aErr := loc.AuthorizeSimulationStart(context.Background(), domain.Actor{UserID: uid, Role: domain.RolePlayer}, domain.SimulationScopeGroup, &evID, uid, reqID); aErr != nil || dec.Allowed {
		t.Fatalf("expected PLAYER GROUP simulation denied, got dec=%+v err=%v", dec, aErr)
	}
	if dec, aErr := loc.AuthorizeSimulationStart(context.Background(), domain.Actor{UserID: uid, Role: domain.RoleScientist}, domain.SimulationScopePlayerStandalone, nil, uid, reqID); aErr != nil || dec.Allowed {
		t.Fatalf("expected SCIENTIST simulation denied, got dec=%+v err=%v", dec, aErr)
	}
}
