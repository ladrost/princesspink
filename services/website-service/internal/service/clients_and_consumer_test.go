// SPDX-License-Identifier: BSD-3-Clause

package service_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/website-service/internal/config"
	"github.com/ladrost/princesspink/services/website-service/internal/domain"
	"github.com/ladrost/princesspink/services/website-service/internal/service"
)

type fakeAuthzRPCClient struct {
	useradminv1.AuthorizationServiceClient
	resp *useradminv1.AuthorizeActionResponse
	err  error
	last *useradminv1.AuthorizeActionRequest
}

func (f *fakeAuthzRPCClient) AuthorizeAction(_ context.Context, in *useradminv1.AuthorizeActionRequest, _ ...grpc.CallOption) (*useradminv1.AuthorizeActionResponse, error) {
	f.last = in
	return f.resp, f.err
}

type fakeGdprRPCClient struct {
	useradminv1.GdprServiceClient
	err  error
	last *useradminv1.RecordRecipientErasureAckRequest
}

func (f *fakeGdprRPCClient) RecordRecipientErasureAck(_ context.Context, in *useradminv1.RecordRecipientErasureAckRequest, _ ...grpc.CallOption) (*useradminv1.RecordRecipientErasureAckResponse, error) {
	f.last = in
	return &useradminv1.RecordRecipientErasureAckResponse{}, f.err
}

type fakeChatWorldRPCClient struct {
	chatv1.ChatWorldRegistryServiceClient
	resp *chatv1.ListWorldServersResponse
	err  error
}

func (f *fakeChatWorldRPCClient) ListWorldServers(_ context.Context, _ *chatv1.ListWorldServersRequest, _ ...grpc.CallOption) (*chatv1.ListWorldServersResponse, error) {
	return f.resp, f.err
}

func TestUpstreamClientsAdaptersAndTLSBuilder(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	overrideTrue := true
	overrideFalse := false
	tlsCfg := service.BuildClientTLSConfig(
		svccfg.UpstreamClientsConfig{
			ClientTLSEnabled:    &overrideTrue,
			ClientMTLSEnabled:   &overrideFalse,
			ClientTLSMinVersion: "1.3",
			ClientTLSCertFile:   "/tmp/c.crt",
			ClientTLSKeyFile:    "/tmp/c.key",
			ClientTLSCAFile:     "/tmp/ca.crt",
			ClientTLSServerName: "user-admin.internal",
		},
		sharedcfg.ServerConfig{},
		sharedcfg.EncryptionConfig{TLSRequirePQ: true, TLSAllowPureMLKEM1024: true},
	)
	if !tlsCfg.Enabled || tlsCfg.MTLSEnabled || tlsCfg.ServerName != "user-admin.internal" || tlsCfg.RequirePQ == nil || !*tlsCfg.RequirePQ || !tlsCfg.AllowPureMLKEM1024 {
		t.Fatalf("unexpected BuildClientTLSConfig output: %+v", tlsCfg)
	}

	if _, err := service.DialGRPCClient("", sharedcfg.EnvironmentLocal, "0.1.0", time.Second, tlsCfg, nil); err == nil {
		t.Fatal("expected DialGRPCClient empty target failure")
	}
	localConn, err := service.DialGRPCClient("127.0.0.1:50099", sharedcfg.EnvironmentLocal, "0.1.0", time.Second, service.BuildClientTLSConfig(svccfg.UpstreamClientsConfig{}, sharedcfg.ServerConfig{}, sharedcfg.EncryptionConfig{}), nil)
	if err != nil {
		t.Fatalf("DialGRPCClient(local) = %v", err)
	}
	if closeErr := localConn.Close(); closeErr != nil {
		t.Fatalf("localConn.Close: %v", closeErr)
	}

	if _, authErr := service.NewUserAdminAuthorizer(nil); !errors.Is(authErr, domain.ErrInvalidArgument) {
		t.Fatalf("NewUserAdminAuthorizer(nil) = %v", authErr)
	}
	rpcAuth := &fakeAuthzRPCClient{}
	authz, err := service.NewUserAdminAuthorizer(rpcAuth)
	if err != nil {
		t.Fatalf("NewUserAdminAuthorizer: %v", err)
	}

	uid := mustUserID(t)
	resID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7(resID): %v", err)
	}
	sessID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7(sessID): %v", err)
	}
	corrID, err := uuid.NewCorrelationID()
	if err != nil {
		t.Fatalf("NewCorrelationID: %v", err)
	}
	mfaAt := time.Date(2026, 12, 17, 11, 0, 0, 0, time.UTC)
	actor := domain.Actor{
		UserID:        uid,
		Role:          domain.RoleSystemAdmin,
		SessionID:     sessID,
		MFAVerified:   true,
		MFAVerifiedAt: &mfaAt,
		CorrelationID: corrID,
	}

	if _, unauthErr := authz.AuthorizeAction(ctx, domain.Actor{}, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_WEBSITE_ADMIN_MUTATE, nil, false); !errors.Is(unauthErr, domain.ErrUnauthenticated) {
		t.Fatalf("AuthorizeAction(nil actor) = %v", unauthErr)
	}
	rpcAuth.resp = &useradminv1.AuthorizeActionResponse{Allowed: true, ResolvedRole: commonv1.Role_ROLE_SYSTEM_ADMIN}
	role, err := authz.AuthorizeAction(ctx, actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_WEBSITE_ADMIN_MUTATE, &resID, true)
	if err != nil || role != domain.RoleSystemAdmin || rpcAuth.last.GetTargetResourceId().GetValue() != resID.String() {
		t.Fatalf("AuthorizeAction(allow) = (%v, %v)", role, err)
	}

	for _, tc := range []struct {
		name string
		resp *useradminv1.AuthorizeActionResponse
		err  error
		want error
	}{
		{"grpc_unauth", nil, status.Error(codes.Unauthenticated, "expired"), domain.ErrUnauthenticated},
		{"grpc_perm", nil, status.Error(codes.PermissionDenied, "denied"), domain.ErrPermissionDenied},
		{"grpc_inv", nil, status.Error(codes.InvalidArgument, "bad"), domain.ErrInvalidArgument},
		{"denied_sess", &useradminv1.AuthorizeActionResponse{Allowed: false, DenialCode: "SESSION_REVOKED"}, nil, domain.ErrUnauthenticated},
		{"denied_role", &useradminv1.AuthorizeActionResponse{Allowed: false, DenialCode: "ROLE_MISMATCH"}, nil, domain.ErrPermissionDenied},
		{"bad_role", &useradminv1.AuthorizeActionResponse{Allowed: true, ResolvedRole: commonv1.Role_ROLE_UNSPECIFIED}, nil, domain.ErrPermissionDenied},
	} {
		rpcAuth.resp, rpcAuth.err = tc.resp, tc.err
		if _, gotErr := authz.AuthorizeAction(ctx, actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_WEBSITE_ADMIN_MUTATE, nil, false); !errors.Is(gotErr, tc.want) {
			t.Fatalf("AuthorizeAction(%s) = %v, want %v", tc.name, gotErr, tc.want)
		}
	}

	if _, ackNilErr := service.NewUserAdminGdprAckClient(nil); !errors.Is(ackNilErr, domain.ErrInvalidArgument) {
		t.Fatalf("NewUserAdminGdprAckClient(nil) = %v", ackNilErr)
	}
	rpcGdpr := &fakeGdprRPCClient{}
	ackClient, err := service.NewUserAdminGdprAckClient(rpcGdpr)
	if err != nil {
		t.Fatalf("NewUserAdminGdprAckClient: %v", err)
	}
	if ackErr := ackClient.RecordErasureAck(ctx, resID, uid.UUID(), "0.1.0", corrID); ackErr != nil || rpcGdpr.last.GetRequestId().GetValue() != resID.String() {
		t.Fatalf("RecordErasureAck: %v", ackErr)
	}
	rpcGdpr.err = status.Error(codes.Unavailable, "down")
	if ackErr := ackClient.RecordErasureAck(ctx, resID, uid.UUID(), "0.1.0", corrID); ackErr == nil {
		t.Fatal("expected RecordErasureAck gRPC error")
	}

	if _, fetchNilErr := service.NewChatWorldRegistryPortalFetcher(nil); !errors.Is(fetchNilErr, domain.ErrInvalidArgument) {
		t.Fatalf("NewChatWorldRegistryPortalFetcher(nil) = %v", fetchNilErr)
	}
	rpcChat := &fakeChatWorldRPCClient{
		resp: &chatv1.ListWorldServersResponse{
			Servers: []*chatv1.WorldServer{
				{
					WorldServerId: &commonv1.Uuid{Value: resID.String()},
					Slug:          "europe-1",
					DisplayName:   "Europe Standard",
					Language:      "en",
					Region:        "eu-central",
				},
			},
		},
	}
	fetcher, err := service.NewChatWorldRegistryPortalFetcher(rpcChat)
	if err != nil {
		t.Fatalf("NewChatWorldRegistryPortalFetcher: %v", err)
	}
	if _, _, _, fetchErr := fetcher.FetchWidgetPayload(ctx, domain.PortalWidgetPlatformStatus, corrID); !errors.Is(fetchErr, domain.ErrInvalidArgument) {
		t.Fatalf("FetchWidgetPayload(unsupported) = %v", fetchErr)
	}
	srcSvc, srcVer, payload, err := fetcher.FetchWidgetPayload(ctx, domain.PortalWidgetWorldChatDirectory, corrID)
	if err != nil || srcSvc != "chat-world-registry" || srcVer != "0.1.0" || !strings.Contains(string(payload), `"europe-1"`) {
		t.Fatalf("FetchWidgetPayload(ok) = (%q, %q, %s, %v)", srcSvc, srcVer, string(payload), err)
	}
}

type mockJSMsg struct {
	jetstream.Msg
	subject string
	headers nats.Header
	data    []byte
	acked   atomic.Int32
	naked   atomic.Int32
	termed  atomic.Int32
}

func (m *mockJSMsg) Subject() string      { return m.subject }
func (m *mockJSMsg) Headers() nats.Header { return m.headers }
func (m *mockJSMsg) Data() []byte         { return m.data }
func (m *mockJSMsg) Ack() error           { m.acked.Add(1); return nil }
func (m *mockJSMsg) Nak() error           { m.naked.Add(1); return nil }
func (m *mockJSMsg) Term() error          { m.termed.Add(1); return nil }

type mockMsgBatch struct {
	ch  chan jetstream.Msg
	err error
}

func (b *mockMsgBatch) Messages() <-chan jetstream.Msg { return b.ch }
func (b *mockMsgBatch) Error() error                   { return b.err }

type mockConsumer struct {
	jetstream.Consumer
	batches []jetstream.MessageBatch
	idx     atomic.Int32
}

func (c *mockConsumer) Fetch(_ int, _ ...jetstream.FetchOpt) (jetstream.MessageBatch, error) {
	i := int(c.idx.Add(1) - 1)
	if i < len(c.batches) {
		return c.batches[i], nil
	}
	ch := make(chan jetstream.Msg)
	close(ch)
	return &mockMsgBatch{ch: ch, err: nats.ErrTimeout}, nil
}

type mockStream struct {
	jetstream.Stream
	cons jetstream.Consumer
}

func (s *mockStream) CreateOrUpdateConsumer(_ context.Context, _ jetstream.ConsumerConfig) (jetstream.Consumer, error) {
	return s.cons, nil
}

type mockConsumerJS struct {
	jetstream.JetStream
	stream jetstream.Stream
}

func (j *mockConsumerJS) Stream(_ context.Context, _ string) (jetstream.Stream, error) {
	return j.stream, nil
}

func TestGDPRErasureConsumerStartLoopAckTermNakAndShutdown(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	pages := newMemPageStore()
	adminID := mustUserID(t)
	ackClient := &fakeGdprAckClient{}

	rt, err := telemetry.Init(ctx, telemetry.Config{
		Service: sharedcfg.ServiceInfo{Name: "website-service", Namespace: "website", Environment: sharedcfg.EnvironmentLocal},
		Telemetry: sharedcfg.TelemetryConfig{
			TraceSampleRatio: 0.0,
		},
		Server: sharedcfg.ServerConfig{Host: "127.0.0.1", AdminPort: 0},
	}, sharedcfg.NewBuildInfo("0.1.0", "test", "now"))
	if err != nil {
		t.Fatalf("telemetry.Init: %v", err)
	}
	t.Cleanup(func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if shutErr := rt.Shutdown(shutCtx); shutErr != nil {
			t.Logf("rt.Shutdown: %v", shutErr)
		}
	})

	reqID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7(reqID): %v", err)
	}
	anyEvt, err := anypb.New(&useradminv1.UserGdprErasureCompletedEvent{
		RequestId: &commonv1.Uuid{Value: reqID.String()},
		UserId:    &commonv1.Uuid{Value: adminID.String()},
	})
	if err != nil {
		t.Fatalf("anypb.New: %v", err)
	}
	validEnv, err := proto.Marshal(&commonv1.EventEnvelope{
		Subject: service.SubjectUserGDPRErasureCompleted,
		Payload: anyEvt,
	})
	if err != nil {
		t.Fatalf("proto.Marshal: %v", err)
	}

	goodMsg := &mockJSMsg{subject: service.SubjectUserGDPRErasureCompleted, headers: nats.Header{}, data: validEnv}
	badMsg := &mockJSMsg{subject: service.SubjectUserGDPRErasureCompleted, headers: nats.Header{}, data: []byte("corrupt-pb")}

	ch := make(chan jetstream.Msg, 2)
	ch <- badMsg
	ch <- goodMsg
	close(ch)

	cons := &mockConsumer{batches: []jetstream.MessageBatch{&mockMsgBatch{ch: ch}}}
	js := &mockConsumerJS{stream: &mockStream{cons: cons}}

	if _, nilJSErr := service.NewGDPRErasureConsumer(nil, pages, ackClient, svccfg.GDPRConsumerConfig{}, "", nil, nil); !errors.Is(nilJSErr, domain.ErrInvalidArgument) {
		t.Fatalf("NewGDPRErasureConsumer(nil js) = %v", nilJSErr)
	}

	consumer, err := service.NewGDPRErasureConsumer(
		js,
		pages,
		ackClient,
		svccfg.GDPRConsumerConfig{
			StreamName:   svccfg.DefaultGDPRStreamName,
			ConsumerName: svccfg.DefaultGDPRConsumerName,
			BatchSize:    10,
			PollTimeout:  50 * time.Millisecond,
		},
		"0.1.0",
		nil,
		rt,
	)
	if err != nil {
		t.Fatalf("NewGDPRErasureConsumer: %v", err)
	}

	if err := consumer.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := consumer.Start(ctx); !errors.Is(err, domain.ErrFailedPrecondition) {
		t.Fatalf("double Start = %v, want ErrFailedPrecondition", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if goodMsg.acked.Load() == 1 && badMsg.termed.Load() == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if goodMsg.acked.Load() != 1 || badMsg.termed.Load() != 1 {
		t.Fatalf("expected ack=1 term=1, got ack=%d term=%d", goodMsg.acked.Load(), badMsg.termed.Load())
	}

	shutCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := consumer.Shutdown(shutCtx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if err := consumer.Shutdown(shutCtx); err != nil {
		t.Fatalf("idempotent Shutdown: %v", err)
	}
}
