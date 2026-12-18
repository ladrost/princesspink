// SPDX-License-Identifier: BSD-3-Clause

package transport_test

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/chat-service/internal/config"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
	"github.com/ladrost/princesspink/services/chat-service/internal/repository"
	"github.com/ladrost/princesspink/services/chat-service/internal/service"
	"github.com/ladrost/princesspink/services/chat-service/internal/transport"
)

type stubAuthz struct{}

func (stubAuthz) AuthorizeAction(_ context.Context, actor domain.Actor, _ useradminv1.AuthorizationAction, _ *uuid.GroupID, _ *uuid.UUID, _ bool) (service.AuthorizationDecision, error) {
	if actor.Role == domain.RoleScientist || actor.Role == domain.RoleSystemAdmin {
		return service.AuthorizationDecision{}, domain.ErrPermissionDenied
	}
	return service.AuthorizationDecision{Role: domain.RolePlayer}, nil
}

func (stubAuthz) ListAccessibleGroupIDs(context.Context, domain.Actor) ([]uuid.GroupID, error) {
	return nil, nil
}

type stubWorldDir struct {
	srv domain.WorldServer
}

func (d stubWorldDir) GetWorldServer(context.Context, uuid.UUID, uuid.CorrelationID) (domain.WorldServer, error) {
	return d.srv, nil
}
func (d stubWorldDir) RecommendWorldServer(context.Context, uuid.UserID, uuid.CorrelationID) (domain.WorldServer, error) {
	return d.srv, nil
}
func (d stubWorldDir) AdjustOccupancy(context.Context, uuid.UUID, int32, uuid.CorrelationID) error {
	return nil
}

type memStore struct {
	ch  domain.ChatChannel
	msg domain.ChatMessage
}

func (m *memStore) GetChannelByID(context.Context, uuid.UUID) (domain.ChatChannel, error) {
	return m.ch, nil
}
func (m *memStore) GetChannelByWorldServerID(context.Context, uuid.UUID) (domain.ChatChannel, error) {
	return m.ch, nil
}
func (m *memStore) GetChannelByGroupID(context.Context, uuid.GroupID) (domain.ChatChannel, error) {
	return domain.ChatChannel{}, domain.ErrNotFound
}
func (m *memStore) GetChannelByDMPair(context.Context, uuid.UserID, uuid.UserID) (domain.ChatChannel, error) {
	return domain.ChatChannel{}, domain.ErrNotFound
}
func (m *memStore) SendMessage(_ context.Context, p repository.SendMessageParams, _ repository.OutboxEventBuilder) (repository.SendMessageResult, error) {
	m.msg = domain.ChatMessage{
		ID:            uuid.MustNew(),
		ChannelID:     m.ch.ID,
		ChannelType:   m.ch.ChannelType,
		WorldServerID: m.ch.WorldServerID,
		SenderUserID:  p.SenderUserID,
		MessageKind:   p.MessageKind,
		Body:          p.Body,
		BodyCharLen:   p.BodyCharLen,
		SentAt:        p.SentAt,
	}
	return repository.SendMessageResult{Channel: m.ch, Message: m.msg}, nil
}
func (m *memStore) FetchChannelHistory(context.Context, domain.ChatChannel, uuid.UserID, *uuid.UUID, *uuid.UUID, int) ([]domain.ChatMessage, bool, error) {
	return []domain.ChatMessage{m.msg}, false, nil
}
func (m *memStore) ListUserChannels(context.Context, uuid.UserID, *domain.ChannelType, []uuid.GroupID, *uuid.UUID, int) ([]domain.ChatChannel, *uuid.UUID, bool, error) {
	return []domain.ChatChannel{m.ch}, nil, false, nil
}
func (m *memStore) MarkChannelRead(_ context.Context, _ uuid.UserID, _, msgID uuid.UUID, now time.Time) (uuid.UUID, time.Time, error) {
	return msgID, now, nil
}
func (m *memStore) GetUserWorldPreference(_ context.Context, uid uuid.UserID) (domain.UserWorldPreference, bool, error) {
	return domain.UserWorldPreference{UserID: uid, WorldServerID: *m.ch.WorldServerID, SwitchedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}, true, nil
}
func (m *memStore) InitOrRepairWorldPreference(_ context.Context, uid uuid.UserID, wid uuid.UUID, s, n time.Time) (domain.UserWorldPreference, bool, error) {
	return domain.UserWorldPreference{UserID: uid, WorldServerID: wid, SwitchedAt: s, UpdatedAt: n}, true, nil
}
func (m *memStore) SwitchWorldPreference(_ context.Context, uid uuid.UserID, wid uuid.UUID, _ time.Duration, now time.Time, _ func(*uuid.UUID, time.Time) (domain.OutboxEvent, error)) (repository.SwitchWorldResult, error) {
	return repository.SwitchWorldResult{Preference: domain.UserWorldPreference{UserID: uid, WorldServerID: wid, SwitchedAt: now, UpdatedAt: now}, Changed: true}, nil
}
func (m *memStore) UpsertUserBlock(_ context.Context, a, b uuid.UserID, sc domain.BlockScope, now time.Time, _ func(domain.UserBlockRecord) (domain.OutboxEvent, error)) (domain.UserBlockRecord, error) {
	return domain.UserBlockRecord{BlockerUserID: a, BlockedUserID: b, Scope: sc, CreatedAt: now}, nil
}
func (m *memStore) DeleteUserBlock(context.Context, uuid.UserID, uuid.UserID, func() (domain.OutboxEvent, error)) (bool, error) {
	return true, nil
}
func mustUserID(t *testing.T) uuid.UserID {
	t.Helper()
	id, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}
	return id
}

func mustCorrID(t *testing.T) uuid.CorrelationID {
	t.Helper()
	id, err := uuid.NewCorrelationID()
	if err != nil {
		t.Fatalf("NewCorrelationID: %v", err)
	}
	return id
}

func (m *memStore) ListBlockedUsers(_ context.Context, a uuid.UserID, _ *uuid.UUID, _ int) ([]domain.UserBlockRecord, *uuid.UUID, bool, error) {
	b, bErr := uuid.NewUserID()
	if bErr != nil {
		return nil, nil, false, bErr
	}
	return []domain.UserBlockRecord{{BlockerUserID: a, BlockedUserID: b, Scope: domain.BlockScopeBlock, CreatedAt: time.Now().UTC()}}, nil, false, nil
}
func (m *memStore) CheckUsersBlocked(context.Context, uuid.UserID, uuid.UserID) (bool, bool, error) {
	return false, true, nil
}
func (m *memStore) RedactMessageAndLog(_ context.Context, p repository.RedactMessageParams, _ func(domain.ModerationLogRecord) (domain.OutboxEvent, error)) (domain.ModerationLogRecord, error) {
	return domain.ModerationLogRecord{ID: uuid.MustNew(), ChannelID: p.ChannelID, ActorUserID: p.ActorUserID, Action: domain.ModerationActionRedactMessage, Reason: p.Reason, ServiceVersion: p.ServiceVersion, OccurredAt: p.Now}, nil
}
func (m *memStore) RecordModerationLog(_ context.Context, p repository.RecordModerationParams, _ func(domain.ModerationLogRecord) (domain.OutboxEvent, error)) (domain.ModerationLogRecord, error) {
	return domain.ModerationLogRecord{ID: uuid.MustNew(), ChannelID: p.ChannelID, ActorUserID: p.ActorUserID, TargetUserID: p.TargetUserID, Action: p.Action, Reason: p.Reason, ServiceVersion: p.ServiceVersion, OccurredAt: p.Now}, nil
}
func (m *memStore) CollectUserDataExport(_ context.Context, uid uuid.UserID, now time.Time) (domain.UserDataExport, error) {
	return domain.UserDataExport{UserID: uid.String(), ExportedAt: now, WorldPreference: &domain.ExportWorldPreference{WorldServerID: m.ch.WorldServerID.String()}}, nil
}
func (m *memStore) ApplyUserErasure(context.Context, uuid.UserID, func(domain.ErasureResult) (domain.OutboxEvent, error)) (domain.ErasureResult, error) {
	return domain.ErasureResult{}, nil
}

func TestChatHandlerRoundTripAndServerStartup(t *testing.T) {
	t.Parallel()

	wID := uuid.MustNew()
	chID := uuid.MustNew()
	store := &memStore{
		ch: domain.ChatChannel{ID: chID, ChannelType: domain.ChannelTypeGlobal, WorldServerID: &wID, CreatedAt: time.Now().UTC()},
	}
	svc, err := service.NewChatService(service.ChatServiceDeps{
		Store:          store,
		Authorizer:     stubAuthz{},
		GroupReader:    stubAuthz{},
		WorldDir:       stubWorldDir{srv: domain.WorldServer{ID: wID, Slug: "world-1", Status: domain.WorldServerStatusOnline, MaxCapacity: 100, GlobalChannelID: &chID}},
		ServiceVersion: "0.1.0",
	})
	if err != nil {
		t.Fatalf("NewChatService: %v", err)
	}

	grpcSrv, err := transport.NewGRPCServer(svccfg.Config{
		Service: sharedcfg.ServiceInfo{Name: "chat-service", Namespace: "chat", Environment: sharedcfg.EnvironmentLocal},
		Server:  sharedcfg.ServerConfig{GRPCPort: 50051, AdminPort: 9090, ShutdownTimeout: time.Second},
	}, sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-18"), svc, nil, nil)
	if err != nil {
		t.Fatalf("NewGRPCServer: %v", err)
	}
	_ = grpcSrv

	lis := bufconn.Listen(1024 * 1024)
	handler, err := transport.NewChatHandler(svc)
	if err != nil {
		t.Fatalf("NewChatHandler: %v", err)
	}
	srv := grpc.NewServer()
	chatv1.RegisterChatServiceServer(srv, handler)
	go func() {
		if serveErr := srv.Serve(lis); serveErr != nil && !errors.Is(serveErr, grpc.ErrServerStopped) {
			t.Errorf("bufconn serve error: %v", serveErr)
		}
	}()
	t.Cleanup(srv.GracefulStop)

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("grpc.NewClient: %v", err)
	}
	t.Cleanup(func() {
		if cErr := conn.Close(); cErr != nil {
			t.Errorf("close client conn: %v", cErr)
		}
	})
	client := chatv1.NewChatServiceClient(conn)

	u1 := mustUserID(t)
	u2 := mustUserID(t)
	actor := &commonv1.ActorContext{
		UserId:        &commonv1.Uuid{Value: u1.String()},
		Role:          commonv1.Role_ROLE_PLAYER,
		CorrelationId: &commonv1.Uuid{Value: mustCorrID(t).String()},
	}

	roll := int32(14)
	gid, gidErr := uuid.NewGroupID()
	if gidErr != nil {
		t.Fatalf("NewGroupID: %v", gidErr)
	}
	if _, rpcErr := client.SendMessage(t.Context(), &chatv1.SendMessageRequest{
		Actor:         actor,
		ClientMsgId:   &commonv1.Uuid{Value: uuid.MustNew().String()},
		ChannelType:   chatv1.ChannelType_CHANNEL_TYPE_GLOBAL,
		WorldServerId: &commonv1.Uuid{Value: wID.String()},
		MessageKind:   chatv1.MessageKind_MESSAGE_KIND_TABLETOP_EVENT_CARD,
		Body:          "Hello via gRPC!",
		TabletopCard: &chatv1.TabletopEventCard{
			EventCode:  "LINEAGE_CHECK",
			Summary:    "Tabletop milestone summary",
			GroupId:    &commonv1.Uuid{Value: gid.String()},
			D20Roll:    &roll,
			D20Outcome: new("SUCCESS"),
		},
	}); rpcErr != nil {
		t.Fatalf("SendMessage RPC failed: %v", rpcErr)
	}

	if _, rpcErr := client.GetActiveWorldServer(t.Context(), &chatv1.GetActiveWorldServerRequest{Actor: actor}); rpcErr != nil {
		t.Fatalf("GetActiveWorldServer RPC failed: %v", rpcErr)
	}
	if _, rpcErr := client.SwitchWorldServer(t.Context(), &chatv1.SwitchWorldServerRequest{Actor: actor, TargetWorldServerId: &commonv1.Uuid{Value: wID.String()}, HistoryLimit: 10}); rpcErr != nil {
		t.Fatalf("SwitchWorldServer RPC failed: %v", rpcErr)
	}
	histResp, err := client.FetchChannelHistory(t.Context(), &chatv1.FetchChannelHistoryRequest{Actor: actor, ChannelId: &commonv1.Uuid{Value: chID.String()}, Limit: 10})
	if err != nil {
		t.Fatalf("FetchChannelHistory RPC failed: %v", err)
	}
	if len(histResp.GetMessages()) != 1 {
		t.Fatalf("FetchChannelHistory count = %d, want 1", len(histResp.GetMessages()))
	}
	if _, rpcErr := client.ListUserChannels(t.Context(), &chatv1.ListUserChannelsRequest{Actor: actor}); rpcErr != nil {
		t.Fatalf("ListUserChannels RPC failed: %v", rpcErr)
	}
	if _, rpcErr := client.MarkChannelRead(t.Context(), &chatv1.MarkChannelReadRequest{Actor: actor, ChannelId: &commonv1.Uuid{Value: chID.String()}, LastReadMessageId: histResp.GetMessages()[0].GetMessageId()}); rpcErr != nil {
		t.Fatalf("MarkChannelRead RPC failed: %v", rpcErr)
	}
	if _, rpcErr := client.BlockUser(t.Context(), &chatv1.BlockUserRequest{Actor: actor, BlockedUserId: &commonv1.Uuid{Value: u2.String()}, Scope: chatv1.BlockScope_BLOCK_SCOPE_BLOCK}); rpcErr != nil {
		t.Fatalf("BlockUser RPC failed: %v", rpcErr)
	}
	if _, rpcErr := client.ListBlockedUsers(t.Context(), &chatv1.ListBlockedUsersRequest{Actor: actor}); rpcErr != nil {
		t.Fatalf("ListBlockedUsers RPC failed: %v", rpcErr)
	}
	chkResp, err := client.CheckUsersBlocked(t.Context(), &chatv1.CheckUsersBlockedRequest{UserAId: &commonv1.Uuid{Value: u1.String()}, UserBId: &commonv1.Uuid{Value: u2.String()}})
	if err != nil || !chkResp.GetBlocked() {
		t.Fatalf("CheckUsersBlocked = (%+v, %v)", chkResp, err)
	}
	if _, rpcErr := client.UnblockUser(t.Context(), &chatv1.UnblockUserRequest{Actor: actor, BlockedUserId: &commonv1.Uuid{Value: u2.String()}}); rpcErr != nil {
		t.Fatalf("UnblockUser RPC failed: %v", rpcErr)
	}
	if _, rpcErr := client.ModerateMessage(t.Context(), &chatv1.ModerateMessageRequest{Actor: actor, ChannelId: &commonv1.Uuid{Value: chID.String()}, MessageId: histResp.GetMessages()[0].GetMessageId(), Action: chatv1.ModerationAction_MODERATION_ACTION_REPORT_CONTENT, Reason: "Safety review check"}); rpcErr != nil {
		t.Fatalf("ModerateMessage RPC failed: %v", rpcErr)
	}
	expResp, err := client.CollectUserDataExport(t.Context(), &chatv1.CollectUserDataExportRequest{UserId: &commonv1.Uuid{Value: u1.String()}})
	if err != nil || !expResp.GetHasData() {
		t.Fatalf("CollectUserDataExport = (%+v, %v)", expResp, err)
	}

	// Verify SCIENTIST denial maps cleanly to codes.PermissionDenied.
	if _, err := client.SendMessage(t.Context(), &chatv1.SendMessageRequest{
		Actor:         &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: u2.String()}, Role: commonv1.Role_ROLE_SCIENTIST},
		ChannelType:   chatv1.ChannelType_CHANNEL_TYPE_GLOBAL,
		WorldServerId: &commonv1.Uuid{Value: wID.String()},
		MessageKind:   chatv1.MessageKind_MESSAGE_KIND_USER_TEXT,
		Body:          "Denied",
	}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected codes.PermissionDenied, got %v", err)
	}

	// Nil requests & malformed UUIDs must return codes.InvalidArgument / Unauthenticated cleanly.
	if _, err := handler.SendMessage(t.Context(), nil); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("nil SendMessage expected InvalidArgument, got %v", err)
	}
	if _, err := handler.SwitchWorldServer(t.Context(), nil); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("nil SwitchWorldServer expected InvalidArgument, got %v", err)
	}
	if _, err := handler.GetActiveWorldServer(t.Context(), nil); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("nil GetActiveWorldServer expected InvalidArgument, got %v", err)
	}
	if _, err := handler.FetchChannelHistory(t.Context(), nil); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("nil FetchChannelHistory expected InvalidArgument, got %v", err)
	}
	if _, err := handler.ListUserChannels(t.Context(), nil); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("nil ListUserChannels expected InvalidArgument, got %v", err)
	}
	if _, err := handler.MarkChannelRead(t.Context(), nil); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("nil MarkChannelRead expected InvalidArgument, got %v", err)
	}
	if _, err := handler.BlockUser(t.Context(), nil); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("nil BlockUser expected InvalidArgument, got %v", err)
	}
	if _, err := handler.UnblockUser(t.Context(), nil); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("nil UnblockUser expected InvalidArgument, got %v", err)
	}
	if _, err := handler.ListBlockedUsers(t.Context(), nil); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("nil ListBlockedUsers expected InvalidArgument, got %v", err)
	}
	if _, err := handler.CheckUsersBlocked(t.Context(), nil); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("nil CheckUsersBlocked expected InvalidArgument, got %v", err)
	}
	if _, err := handler.ModerateMessage(t.Context(), nil); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("nil ModerateMessage expected InvalidArgument, got %v", err)
	}
	if _, err := handler.CollectUserDataExport(t.Context(), nil); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("nil CollectUserDataExport expected InvalidArgument, got %v", err)
	}
	if _, rpcErr := handler.SendMessage(t.Context(), &chatv1.SendMessageRequest{}); status.Code(rpcErr) != codes.Unauthenticated {
		t.Fatalf("missing actor expected Unauthenticated, got %v", rpcErr)
	}
}
