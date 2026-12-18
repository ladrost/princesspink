// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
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
