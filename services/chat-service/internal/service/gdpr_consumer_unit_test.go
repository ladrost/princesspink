// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/chat-service/internal/config"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
	"github.com/ladrost/princesspink/services/chat-service/internal/repository"
)

type stubErasureStore struct {
	ChatStore
	res    domain.ErasureResult
	err    error
	called bool
}

func (s *stubErasureStore) ApplyUserErasure(_ context.Context, _ uuid.UserID, buildOutbox func(domain.ErasureResult) (domain.OutboxEvent, error)) (domain.ErasureResult, error) {
	s.called = true
	if s.err != nil {
		return domain.ErasureResult{}, s.err
	}
	if buildOutbox != nil {
		if _, err := buildOutbox(s.res); err != nil {
			return domain.ErasureResult{}, err
		}
	}
	return s.res, nil
}

type stubAckRecorder struct {
	err   error
	count int
}

func (r *stubAckRecorder) RecordErasureAck(context.Context, uuid.UUID, uuid.UUID, string, uuid.CorrelationID) error {
	if r.err != nil {
		return r.err
	}
	r.count++
	return nil
}

type stubPingNotifier struct {
	count int
}

func (n *stubPingNotifier) Notify() { n.count++ }

func TestGDPRErasureConsumerProcessEnvelopeBytes(t *testing.T) {
	t.Parallel()

	store := &stubErasureStore{
		res: domain.ErasureResult{
			RedactedMessageCount:   3,
			DeletedPreferenceCount: 1,
			DeletedBlockCount:      2,
			DeletedReadMarkerCount: 4,
		},
	}
	ackRec := &stubAckRecorder{}
	notifier := &stubPingNotifier{}
	cons := &GDPRErasureConsumer{
		store:          store,
		ackClient:      ackRec,
		outbox:         notifier,
		clock:          systemClock{},
		cfg:            svccfg.GDPRConsumerConfig{StreamName: "USERS_GOVERNANCE", ConsumerName: "chat-service-gdpr-erasure", BatchSize: 10, PollTimeout: time.Second},
		serviceVersion: "0.1.0",
		logger:         slog.New(slog.DiscardHandler),
	}

	// Malformed envelopes must return ErrInvalidArgument so JetStream terminates them.
	for _, bad := range [][]byte{nil, []byte("not-proto")} {
		if err := cons.ProcessEnvelopeBytes(t.Context(), bad); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("expected ErrInvalidArgument for malformed payload %q, got %v", bad, err)
		}
	}

	uID, uidErr := uuid.NewUserID()
	if uidErr != nil {
		t.Fatalf("NewUserID: %v", uidErr)
	}
	reqID := uuid.MustNew()
	corrID, corrErr := uuid.NewCorrelationID()
	if corrErr != nil {
		t.Fatalf("NewCorrelationID: %v", corrErr)
	}
	anyEvt, err := anypb.New(&useradminv1.UserGdprErasureCompletedEvent{
		RequestId: &commonv1.Uuid{Value: reqID.String()},
		UserId:    &commonv1.Uuid{Value: uID.String()},
		ErasedAt:  timestamppb.Now(),
	})
	if err != nil {
		t.Fatalf("anypb.New: %v", err)
	}
	rawEnv, err := proto.Marshal(&commonv1.EventEnvelope{
		EventId:         &commonv1.Uuid{Value: uuid.MustNew().String()},
		Subject:         SubjectUserGDPRErasureCompleted,
		OccurredAt:      timestamppb.Now(),
		CorrelationId:   &commonv1.Uuid{Value: corrID.String()},
		ProducerService: "user-admin",
		ServiceVersion:  "0.1.1",
		SchemaVersion:   "v1",
		Payload:         anyEvt,
	})
	if err != nil {
		t.Fatalf("proto.Marshal: %v", err)
	}

	if procErr := cons.ProcessEnvelopeBytes(t.Context(), rawEnv); procErr != nil {
		t.Fatalf("ProcessEnvelopeBytes valid event failed: %v", procErr)
	}
	if !store.called || ackRec.count != 1 || notifier.count != 1 {
		t.Fatalf("unexpected consumer state: storeCalled=%v acks=%d notifies=%d", store.called, ackRec.count, notifier.count)
	}

	// Transient ACK failure must bubble up for JetStream NAK/redelivery.
	ackRec.err = errors.New("user-admin unavailable")
	if procErr := cons.ProcessEnvelopeBytes(t.Context(), rawEnv); procErr == nil {
		t.Fatal("expected error when RecordErasureAck fails")
	}

	// Nil payload / invalid request_id / invalid user_id must yield ErrInvalidArgument.
	nilPayloadEnv, marErr := proto.Marshal(&commonv1.EventEnvelope{EventId: &commonv1.Uuid{Value: uuid.MustNew().String()}})
	if marErr != nil {
		t.Fatalf("proto.Marshal nilPayloadEnv: %v", marErr)
	}
	if procErr := cons.ProcessEnvelopeBytes(t.Context(), nilPayloadEnv); !errors.Is(procErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for nil payload, got %v", procErr)
	}
	badReqAny, anyErr := anypb.New(&useradminv1.UserGdprErasureCompletedEvent{RequestId: &commonv1.Uuid{Value: "bad"}})
	if anyErr != nil {
		t.Fatalf("anypb.New badReqAny: %v", anyErr)
	}
	badReqEnv, marErr2 := proto.Marshal(&commonv1.EventEnvelope{Payload: badReqAny})
	if marErr2 != nil {
		t.Fatalf("proto.Marshal badReqEnv: %v", marErr2)
	}
	if procErr := cons.ProcessEnvelopeBytes(t.Context(), badReqEnv); !errors.Is(procErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for bad request_id, got %v", procErr)
	}
	badUserAny, anyErr2 := anypb.New(&useradminv1.UserGdprErasureCompletedEvent{
		RequestId: &commonv1.Uuid{Value: uuid.MustNew().String()},
		UserId:    &commonv1.Uuid{Value: "bad"},
	})
	if anyErr2 != nil {
		t.Fatalf("anypb.New badUserAny: %v", anyErr2)
	}
	badUserEnv, marErr3 := proto.Marshal(&commonv1.EventEnvelope{Payload: badUserAny})
	if marErr3 != nil {
		t.Fatalf("proto.Marshal badUserEnv: %v", marErr3)
	}
	if procErr := cons.ProcessEnvelopeBytes(t.Context(), badUserEnv); !errors.Is(procErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for bad user_id, got %v", procErr)
	}

	// Shutdown on unstarted consumer is idempotent.
	if shutErr := cons.Shutdown(t.Context()); shutErr != nil {
		t.Fatalf("unstarted Shutdown: %v", shutErr)
	}
	_ = repository.SendMessageParams{}
}

type fakeJetStreamMsg struct {
	jetstream.Msg
	subject string
	headers nats.Header
	data    []byte
	ackErr  error
	nakErr  error
	termErr error
	acked   int
	naked   int
	termed  int
}

func (m *fakeJetStreamMsg) Data() []byte         { return m.data }
func (m *fakeJetStreamMsg) Headers() nats.Header { return m.headers }
func (m *fakeJetStreamMsg) Subject() string      { return m.subject }
func (m *fakeJetStreamMsg) Ack() error           { m.acked++; return m.ackErr }
func (m *fakeJetStreamMsg) Nak() error           { m.naked++; return m.nakErr }
func (m *fakeJetStreamMsg) Term() error          { m.termed++; return m.termErr }

type stubJS struct{ jetstream.JetStream }

func TestGDPRErasureConsumerMessageSettlementAndValidation(t *testing.T) {
	t.Parallel()

	rt, err := telemetry.Init(t.Context(), telemetry.Config{
		Service: sharedcfg.ServiceInfo{Name: "chat-service", Namespace: "chat", Environment: sharedcfg.EnvironmentLocal},
		Server:  sharedcfg.ServerConfig{GRPCPort: 50053, AdminPort: 9092, ShutdownTimeout: time.Second},
	}, sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-18"))
	if err != nil {
		t.Fatalf("telemetry.Init: %v", err)
	}
	t.Cleanup(func() {
		if shutErr := rt.Shutdown(context.Background()); shutErr != nil {
			t.Errorf("telemetry shutdown: %v", shutErr)
		}
	})

	validCfg := svccfg.GDPRConsumerConfig{
		StreamName:   "USERS_GOVERNANCE",
		ConsumerName: "chat-service-gdpr-erasure",
		BatchSize:    10,
		PollTimeout:  time.Second,
	}
	if _, consErr := NewGDPRErasureConsumer(nil, &stubErasureStore{}, &stubAckRecorder{}, nil, validCfg, "", nil, nil); !errors.Is(consErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected nil JetStream error, got %v", consErr)
	}
	if _, consErr := NewGDPRErasureConsumer(stubJS{}, nil, &stubAckRecorder{}, nil, validCfg, "", nil, nil); !errors.Is(consErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected nil store error, got %v", consErr)
	}
	if _, consErr := NewGDPRErasureConsumer(stubJS{}, &stubErasureStore{}, nil, nil, validCfg, "", nil, nil); !errors.Is(consErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected nil ackClient error, got %v", consErr)
	}

	cons, err := NewGDPRErasureConsumer(stubJS{}, &stubErasureStore{}, &stubAckRecorder{}, nil, validCfg, "", nil, rt)
	if err != nil {
		t.Fatalf("NewGDPRErasureConsumer: %v", err)
	}

	okMsg := &fakeJetStreamMsg{subject: SubjectUserGDPRErasureCompleted}
	cons.processJetStreamMessage(t.Context(), func(context.Context, *nats.Msg) error { return nil }, okMsg)
	if okMsg.acked != 1 || okMsg.naked != 0 || okMsg.termed != 0 {
		t.Fatalf("expected Ack on success, got ack=%d nak=%d term=%d", okMsg.acked, okMsg.naked, okMsg.termed)
	}

	badMsg := &fakeJetStreamMsg{subject: SubjectUserGDPRErasureCompleted, termErr: errors.New("term fail")}
	cons.processJetStreamMessage(t.Context(), func(context.Context, *nats.Msg) error { return domain.ErrInvalidArgument }, badMsg)
	if badMsg.termed != 1 || badMsg.acked != 0 || badMsg.naked != 0 {
		t.Fatalf("expected Term on ErrInvalidArgument, got ack=%d nak=%d term=%d", badMsg.acked, badMsg.naked, badMsg.termed)
	}

	transientMsg := &fakeJetStreamMsg{subject: SubjectUserGDPRErasureCompleted, nakErr: errors.New("nak fail")}
	cons.processJetStreamMessage(t.Context(), func(context.Context, *nats.Msg) error { return errors.New("transient") }, transientMsg)
	if transientMsg.naked != 1 || transientMsg.acked != 0 || transientMsg.termed != 0 {
		t.Fatalf("expected Nak on transient error, got ack=%d nak=%d term=%d", transientMsg.acked, transientMsg.naked, transientMsg.termed)
	}

	ackFailMsg := &fakeJetStreamMsg{subject: SubjectUserGDPRErasureCompleted, ackErr: errors.New("ack fail")}
	cons.settleJetStreamMessage(t.Context(), ackFailMsg, nil)
	if ackFailMsg.acked != 1 {
		t.Fatalf("expected Ack attempt even when Ack fails")
	}
}
