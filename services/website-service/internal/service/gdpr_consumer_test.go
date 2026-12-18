// SPDX-License-Identifier: BSD-3-Clause

package service_test

import (
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/website-service/internal/config"
	"github.com/ladrost/princesspink/services/website-service/internal/domain"
	"github.com/ladrost/princesspink/services/website-service/internal/service"
)

type stubJetStream struct {
	jetstream.JetStream
}

func TestGDPRErasureConsumerProcessEnvelopeBytes(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	pages := newMemPageStore()
	snaps := newMemSnapshotStore()
	adminID := mustUserID(t)
	authz := &fakeAuthorizer{
		roles: map[uuid.UserID]domain.Role{adminID: domain.RoleSystemAdmin},
	}

	svc, err := service.NewWebsiteService(
		pages, snaps, authz,
		svccfg.PortalConfig{DefaultSnapshotTTL: 60 * time.Second, RefreshTimeout: time.Second},
		true, "0.1.0", nil, nil,
	)
	if err != nil {
		t.Fatalf("NewWebsiteService: %v", err)
	}

	adminActor := domain.Actor{UserID: adminID, Role: domain.RoleSystemAdmin, MFAVerified: true}
	page, draftRev, err := svc.CreateCustomPage(ctx, adminActor, "gdpr-draft", "en", "Title", "Meta", "# Draft", nil, []domain.Role{domain.RolePlayer}, "Personal draft note")
	if err != nil {
		t.Fatalf("CreateCustomPage: %v", err)
	}

	ackClient := &fakeGdprAckClient{}
	consumer, err := service.NewGDPRErasureConsumer(
		stubJetStream{},
		pages,
		ackClient,
		svccfg.GDPRConsumerConfig{
			StreamName:   svccfg.DefaultGDPRStreamName,
			ConsumerName: svccfg.DefaultGDPRConsumerName,
			BatchSize:    10,
			PollTimeout:  time.Second,
		},
		"0.1.0",
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("NewGDPRErasureConsumer: %v", err)
	}

	reqID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	corrID, err := uuid.NewCorrelationID()
	if err != nil {
		t.Fatalf("uuid.NewCorrelationID: %v", err)
	}
	anyEvt, err := anypb.New(&useradminv1.UserGdprErasureCompletedEvent{
		RequestId: &commonv1.Uuid{Value: reqID.String()},
		UserId:    &commonv1.Uuid{Value: adminID.String()},
	})
	if err != nil {
		t.Fatalf("anypb.New: %v", err)
	}
	envBytes, err := proto.Marshal(&commonv1.EventEnvelope{
		Subject:       service.SubjectUserGDPRErasureCompleted,
		CorrelationId: &commonv1.Uuid{Value: corrID.String()},
		Payload:       anyEvt,
	})
	if err != nil {
		t.Fatalf("proto.Marshal: %v", err)
	}

	if procErr := consumer.ProcessEnvelopeBytes(ctx, envBytes); procErr != nil {
		t.Fatalf("ProcessEnvelopeBytes: %v", procErr)
	}
	if len(ackClient.acks) != 1 || ackClient.acks[0] != reqID {
		t.Fatalf("recorded acks = %v, want [%s]", ackClient.acks, reqID)
	}

	_, rev, err := pages.GetPageRevision(ctx, page.ID, draftRev.ID)
	if err != nil {
		t.Fatalf("GetPageRevision: %v", err)
	}
	if rev.AuthorUserID != domain.BootstrapSystemAuthorID || rev.ChangeSummary != "[erased]" {
		t.Fatalf("expected scrubbed draft revision, got author=%s summary=%q", rev.AuthorUserID, rev.ChangeSummary)
	}
}
