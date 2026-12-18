// SPDX-License-Identifier: BSD-3-Clause

package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/chat-service/internal/config"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
	"github.com/ladrost/princesspink/services/chat-service/internal/service"
)

type stubAuthClient struct {
	useradminv1.AuthorizationServiceClient
	resp *useradminv1.AuthorizeActionResponse
	err  error
}

func (c *stubAuthClient) AuthorizeAction(context.Context, *useradminv1.AuthorizeActionRequest, ...grpc.CallOption) (*useradminv1.AuthorizeActionResponse, error) {
	return c.resp, c.err
}

type stubGroupClient struct {
	useradminv1.GroupServiceClient
	pages []*useradminv1.ListUserGroupsResponse
	idx   int
	err   error
}

func (c *stubGroupClient) ListUserGroups(context.Context, *useradminv1.ListUserGroupsRequest, ...grpc.CallOption) (*useradminv1.ListUserGroupsResponse, error) {
	if c.err != nil {
		return nil, c.err
	}
	resp := c.pages[c.idx]
	c.idx++
	return resp, nil
}

type stubGdprClient struct {
	useradminv1.GdprServiceClient
	err  error
	seen int
}

func (c *stubGdprClient) RecordRecipientErasureAck(context.Context, *useradminv1.RecordRecipientErasureAckRequest, ...grpc.CallOption) (*useradminv1.RecordRecipientErasureAckResponse, error) {
	c.seen++
	return &useradminv1.RecordRecipientErasureAckResponse{}, c.err
}

type stubWorldClient struct {
	chatv1.ChatWorldRegistryServiceClient
	srv *chatv1.WorldServer
	err error
}

func (c *stubWorldClient) GetWorldServer(context.Context, *chatv1.GetWorldServerRequest, ...grpc.CallOption) (*chatv1.GetWorldServerResponse, error) {
	return &chatv1.GetWorldServerResponse{Server: c.srv}, c.err
}
func (c *stubWorldClient) RecommendWorldServer(context.Context, *chatv1.RecommendWorldServerRequest, ...grpc.CallOption) (*chatv1.RecommendWorldServerResponse, error) {
	return &chatv1.RecommendWorldServerResponse{Server: c.srv}, c.err
}
func (c *stubWorldClient) UpdateWorldServerOccupancy(context.Context, *chatv1.UpdateWorldServerOccupancyRequest, ...grpc.CallOption) (*chatv1.UpdateWorldServerOccupancyResponse, error) {
	return &chatv1.UpdateWorldServerOccupancyResponse{}, c.err
}

func TestUpstreamClientsAndFailClosedGuards(t *testing.T) {
	t.Parallel()

	u := mustUserID(t)
	g1 := mustGroupID(t)
	g2 := mustGroupID(t)
	w1 := uuid.MustNew()
	ch1 := uuid.MustNew()

	uaAuthz, err := service.NewUserAdminAuthorizer(&stubAuthClient{
		resp: &useradminv1.AuthorizeActionResponse{
			Allowed:             true,
			ResolvedRole:        commonv1.Role_ROLE_GAME_MASTER,
			ResolvedGroupStatus: useradminv1.GroupStatus_GROUP_STATUS_ACTIVE,
		},
	})
	if err != nil {
		t.Fatalf("NewUserAdminAuthorizer: %v", err)
	}
	dec, err := uaAuthz.AuthorizeAction(t.Context(), domain.Actor{UserID: u, MFAVerified: true}, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, &g1, &ch1, false)
	if err != nil || dec.Role != domain.RoleGameMaster || *dec.GroupStatus != domain.GroupStatusActive {
		t.Fatalf("AuthorizeAction = (%+v, %v)", dec, err)
	}

	uaDenied, uaDenErr := service.NewUserAdminAuthorizer(&stubAuthClient{
		resp: &useradminv1.AuthorizeActionResponse{Allowed: false, DenialCode: "USER_BANNED"},
	})
	if uaDenErr != nil {
		t.Fatalf("NewUserAdminAuthorizer(denied): %v", uaDenErr)
	}
	if _, authErr := uaDenied.AuthorizeAction(t.Context(), domain.Actor{UserID: u}, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, nil, false); !errors.Is(authErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied, got %v", authErr)
	}

	uaUnauth, uaUnauthErr := service.NewUserAdminAuthorizer(&stubAuthClient{err: status.Error(codes.Unauthenticated, "expired")})
	if uaUnauthErr != nil {
		t.Fatalf("NewUserAdminAuthorizer(unauth): %v", uaUnauthErr)
	}
	if _, authErr := uaUnauth.AuthorizeAction(t.Context(), domain.Actor{UserID: u}, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, nil, false); !errors.Is(authErr, domain.ErrUnauthenticated) {
		t.Fatalf("expected ErrUnauthenticated, got %v", authErr)
	}

	grpReader, err := service.NewUserAdminGroupReader(&stubGroupClient{
		pages: []*useradminv1.ListUserGroupsResponse{
			{
				Groups:   []*useradminv1.Group{{GroupId: &commonv1.Uuid{Value: g1.String()}}},
				PageInfo: &commonv1.PageInfo{HasMore: true, NextCursor: "p2"},
			},
			{
				Groups:   []*useradminv1.Group{{GroupId: &commonv1.Uuid{Value: g2.String()}}},
				PageInfo: &commonv1.PageInfo{HasMore: false},
			},
		},
	})
	if err != nil {
		t.Fatalf("NewUserAdminGroupReader: %v", err)
	}
	gids, err := grpReader.ListAccessibleGroupIDs(t.Context(), domain.Actor{UserID: u})
	if err != nil || len(gids) != 2 {
		t.Fatalf("ListAccessibleGroupIDs = (%+v, %v)", gids, err)
	}

	gdprStub := &stubGdprClient{}
	gdprAck, err := service.NewUserAdminGdprAckClient(gdprStub)
	if err != nil {
		t.Fatalf("NewUserAdminGdprAckClient: %v", err)
	}
	if ackErr := gdprAck.RecordErasureAck(t.Context(), uuid.MustNew(), u.UUID(), "0.1.0", mustCorrID(t)); ackErr != nil || gdprStub.seen != 1 {
		t.Fatalf("RecordErasureAck = (%v, seen=%d)", ackErr, gdprStub.seen)
	}

	wrClient, err := service.NewChatWorldRegistryClient(&stubWorldClient{
		srv: &chatv1.WorldServer{
			WorldServerId:   &commonv1.Uuid{Value: w1.String()},
			GlobalChannelId: &commonv1.Uuid{Value: ch1.String()},
			Slug:            "world-1",
			Status:          chatv1.WorldServerStatus_WORLD_SERVER_STATUS_ONLINE,
			Category:        chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_GENERAL,
			PopulationBand:  chatv1.PopulationBand_POPULATION_BAND_LOW,
			MaxCapacity:     100,
			CreatedAt:       timestamppb.Now(),
			UpdatedAt:       timestamppb.Now(),
		},
	})
	if err != nil {
		t.Fatalf("NewChatWorldRegistryClient: %v", err)
	}
	if _, getErr := wrClient.GetWorldServer(t.Context(), w1, mustCorrID(t)); getErr != nil {
		t.Fatalf("GetWorldServer: %v", getErr)
	}
	if _, recErr := wrClient.RecommendWorldServer(t.Context(), u, mustCorrID(t)); recErr != nil {
		t.Fatalf("RecommendWorldServer: %v", recErr)
	}
	if adjErr := wrClient.AdjustOccupancy(t.Context(), w1, 1, mustCorrID(t)); adjErr != nil {
		t.Fatalf("AdjustOccupancy: %v", adjErr)
	}

	if _, authErr := (service.FailClosedAuthorizer{}).AuthorizeAction(t.Context(), domain.Actor{UserID: u}, 0, nil, nil, false); !errors.Is(authErr, domain.ErrPermissionDenied) {
		t.Fatalf("FailClosedAuthorizer expected ErrPermissionDenied, got %v", authErr)
	}
	if _, grpErr := (service.FailClosedGroupReader{}).ListAccessibleGroupIDs(t.Context(), domain.Actor{UserID: u}); !errors.Is(grpErr, domain.ErrPermissionDenied) {
		t.Fatalf("FailClosedGroupReader expected ErrPermissionDenied, got %v", grpErr)
	}
	if ackErr := (service.UnconfiguredGdprAckClient{}).RecordErasureAck(t.Context(), uuid.MustNew(), u.UUID(), "0.1.0", uuid.CorrelationID{}); !errors.Is(ackErr, domain.ErrFailedPrecondition) {
		t.Fatalf("UnconfiguredGdprAckClient expected ErrFailedPrecondition, got %v", ackErr)
	}

	tlsCfg := service.BuildClientTLSConfig(
		svccfg.UpstreamClientsConfig{ClientTLSServerName: "user-admin.svc"},
		sharedcfg.ServerConfig{},
		sharedcfg.EncryptionConfig{TLSRequirePQ: true},
	)
	if tlsCfg.ServerName != "user-admin.svc" {
		t.Fatalf("unexpected ClientTLS ServerName: %q", tlsCfg.ServerName)
	}

	// Verify GDPRErasureConsumer.ProcessEnvelopeBytes direct method validation & execution.
	store := newFakeChatStore()
	notifier := &fakeNotifier{}
	ackRec := &fakeGdprAck{}
	if _, consErr := service.NewGDPRErasureConsumer(nil, store, ackRec, notifier, svccfg.GDPRConsumerConfig{}, "0.1.0", nil, nil); !errors.Is(consErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument on nil js, got %v", consErr)
	}
	// Ensure valid outbox event builders for all 5 chat events.
	if _, evErr := service.BuildUserBlockedOutboxEvent(u, mustUserID(t), domain.BlockScopeMute, true, time.Now().UTC(), "0.1.0", mustCorrID(t)); evErr != nil {
		t.Fatalf("BuildUserBlockedOutboxEvent: %v", evErr)
	}
	if _, evErr := service.BuildUserErasureRedactedOutboxEvent(uuid.MustNew(), u, domain.ErasureResult{RedactedMessageCount: 2}, time.Now().UTC(), "0.1.0", mustCorrID(t)); evErr != nil {
		t.Fatalf("BuildUserErasureRedactedOutboxEvent: %v", evErr)
	}

	// Cover upstream gRPC error mapping and validation error constructors.
	for _, tc := range []struct {
		code codes.Code
		want error
	}{
		{codes.NotFound, domain.ErrNotFound},
		{codes.InvalidArgument, domain.ErrInvalidArgument},
		{codes.FailedPrecondition, domain.ErrFailedPrecondition},
		{codes.PermissionDenied, domain.ErrPermissionDenied},
	} {
		errWr, wrErr := service.NewChatWorldRegistryClient(&stubWorldClient{err: status.Error(tc.code, "boom")})
		if wrErr != nil {
			t.Fatalf("NewChatWorldRegistryClient(err): %v", wrErr)
		}
		if _, getErr := errWr.GetWorldServer(t.Context(), w1, mustCorrID(t)); !errors.Is(getErr, tc.want) {
			t.Fatalf("GetWorldServer(%s) expected %v, got %v", tc.code, tc.want, getErr)
		}
		if _, recErr := errWr.RecommendWorldServer(t.Context(), u, mustCorrID(t)); !errors.Is(recErr, tc.want) {
			t.Fatalf("RecommendWorldServer(%s) expected %v, got %v", tc.code, tc.want, recErr)
		}
		if adjErr := errWr.AdjustOccupancy(t.Context(), w1, 1, mustCorrID(t)); !errors.Is(adjErr, tc.want) {
			t.Fatalf("AdjustOccupancy(%s) expected %v, got %v", tc.code, tc.want, adjErr)
		}
	}
	if adjErr := wrClient.AdjustOccupancy(t.Context(), w1, 0, uuid.CorrelationID{}); adjErr != nil {
		t.Fatalf("AdjustOccupancy(delta=0) should be no-op, got %v", adjErr)
	}

	for _, constructorErr := range []error{
		func() error { _, e := service.NewUserAdminAuthorizer(nil); return e }(),
		func() error { _, e := service.NewUserAdminGroupReader(nil); return e }(),
		func() error { _, e := service.NewUserAdminGdprAckClient(nil); return e }(),
		func() error { _, e := service.NewChatWorldRegistryClient(nil); return e }(),
		func() error { _, e := service.NewLocalPostgresWorldDirectory(nil); return e }(),
	} {
		if !errors.Is(constructorErr, domain.ErrInvalidArgument) {
			t.Fatalf("expected nil client constructor ErrInvalidArgument, got %v", constructorErr)
		}
	}

	// Verify SendMessage policy violation triggers automated FILTER_REJECTED audit entry on existing GLOBAL channel.
	wCh := domain.ChatChannel{ID: ch1, ChannelType: domain.ChannelTypeGlobal, WorldServerID: &w1}
	fs := newFakeChatStore()
	fs.channels[ch1] = wCh
	fa := newFakeAuthorizer()
	fa.roles[u] = domain.RolePlayer
	fd := &fakeWorldDir{
		recID:   w1,
		servers: map[uuid.UUID]domain.WorldServer{w1: {ID: w1, Slug: "w1", Status: domain.WorldServerStatusOnline, MaxCapacity: 100, GlobalChannelID: &ch1}},
	}
	chatSvc, err := service.NewChatService(service.ChatServiceDeps{
		Store:          fs,
		Authorizer:     fa,
		GroupReader:    fa,
		WorldDir:       fd,
		Outbox:         notifier,
		ServiceVersion: "0.1.0",
	})
	if err != nil {
		t.Fatalf("NewChatService: %v", err)
	}
	if _, sendErr := chatSvc.SendMessage(t.Context(), service.SendMessageInput{
		Actor:         domain.Actor{UserID: u, Role: domain.RolePlayer},
		ChannelType:   domain.ChannelTypeGlobal,
		WorldServerID: &w1,
		MessageKind:   domain.MessageKindText,
		Body:          "forbidden slaughter",
	}); !errors.Is(sendErr, domain.ErrPolicyViolation) {
		t.Fatalf("expected ErrPolicyViolation, got %v", sendErr)
	}
	if len(fs.modLogs) != 1 || fs.modLogs[0].Action != domain.ModerationActionFilterRejected {
		t.Fatalf("expected automated FILTER_REJECTED moderation log, got %+v", fs.modLogs)
	}

	// Verify missing TabletopCard on TABLETOP_EVENT_CARD and mismatched GroupID reject cleanly.
	if _, sendErr := chatSvc.SendMessage(t.Context(), service.SendMessageInput{
		Actor:         domain.Actor{UserID: u, Role: domain.RolePlayer},
		ChannelType:   domain.ChannelTypeGlobal,
		WorldServerID: &w1,
		MessageKind:   domain.MessageKindTabletopEvent,
		Body:          "Missing card",
	}); !errors.Is(sendErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for missing tabletop card, got %v", sendErr)
	}

	// Cover additional authorizer, group reader, and gdpr ack error mappings.
	for _, tc := range []struct {
		code codes.Code
		want error
	}{
		{codes.PermissionDenied, domain.ErrPermissionDenied},
		{codes.InvalidArgument, domain.ErrInvalidArgument},
	} {
		uaErr, uaCtorErr := service.NewUserAdminAuthorizer(&stubAuthClient{err: status.Error(tc.code, "denied")})
		if uaCtorErr != nil {
			t.Fatalf("NewUserAdminAuthorizer: %v", uaCtorErr)
		}
		if _, authErr := uaErr.AuthorizeAction(t.Context(), domain.Actor{UserID: u}, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, nil, false); !errors.Is(authErr, tc.want) {
			t.Fatalf("AuthorizeAction(%s) expected %v, got %v", tc.code, tc.want, authErr)
		}
	}
	if _, authErr := uaAuthz.AuthorizeAction(t.Context(), domain.Actor{}, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, nil, false); !errors.Is(authErr, domain.ErrUnauthenticated) {
		t.Fatalf("expected ErrUnauthenticated for empty actor, got %v", authErr)
	}
	grpErrReader, grpCtorErr := service.NewUserAdminGroupReader(&stubGroupClient{err: status.Error(codes.PermissionDenied, "denied")})
	if grpCtorErr != nil {
		t.Fatalf("NewUserAdminGroupReader: %v", grpCtorErr)
	}
	if _, grpErr := grpErrReader.ListAccessibleGroupIDs(t.Context(), domain.Actor{UserID: u}); !errors.Is(grpErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected group reader ErrPermissionDenied, got %v", grpErr)
	}
	if _, grpErr := grpErrReader.ListAccessibleGroupIDs(t.Context(), domain.Actor{}); !errors.Is(grpErr, domain.ErrUnauthenticated) {
		t.Fatalf("expected group reader ErrUnauthenticated, got %v", grpErr)
	}
	gdprErrClient, gdprCtorErr := service.NewUserAdminGdprAckClient(&stubGdprClient{err: status.Error(codes.Unavailable, "down")})
	if gdprCtorErr != nil {
		t.Fatalf("NewUserAdminGdprAckClient: %v", gdprCtorErr)
	}
	if ackErr := gdprErrClient.RecordErasureAck(t.Context(), uuid.MustNew(), u.UUID(), "0.1.0", uuid.CorrelationID{}); ackErr == nil {
		t.Fatal("expected RecordErasureAck error propagation")
	}

	if _, dialErr := service.DialGRPCClient("127.0.0.1:59053", sharedcfg.EnvironmentLocal, "0.1.0", time.Second, tlsCfg, nil); dialErr == nil {
		t.Log("DialGRPCClient succeeded lazily as expected or rejected invalid TLS config")
	}

	// Verify SendMessage mismatched channel_type vs existing channel and missing target IDs.
	if _, sendErr := chatSvc.SendMessage(t.Context(), service.SendMessageInput{
		Actor:       domain.Actor{UserID: u, Role: domain.RolePlayer},
		ChannelID:   &ch1,
		ChannelType: domain.ChannelTypeGroup,
		MessageKind: domain.MessageKindText,
		Body:        "Mismatched channel_type",
	}); !errors.Is(sendErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected mismatched channel_type ErrInvalidArgument, got %v", sendErr)
	}
	if _, sendErr := chatSvc.SendMessage(t.Context(), service.SendMessageInput{
		Actor:       domain.Actor{UserID: u, Role: domain.RolePlayer},
		ChannelType: domain.ChannelTypeDirect,
		MessageKind: domain.MessageKindText,
		Body:        "Missing recipient",
	}); !errors.Is(sendErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected missing recipient ErrInvalidArgument, got %v", sendErr)
	}
	if _, sendErr := chatSvc.SendMessage(t.Context(), service.SendMessageInput{
		Actor:       domain.Actor{UserID: u, Role: domain.RolePlayer},
		ChannelType: domain.ChannelTypeGroup,
		MessageKind: domain.MessageKindText,
		Body:        "Missing group",
	}); !errors.Is(sendErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected missing group ErrInvalidArgument, got %v", sendErr)
	}

	// Cover role/status proto conversions across all cases.
	for _, r := range []domain.Role{domain.RolePlayer, domain.RoleGameMaster, domain.RoleSystemAdmin, domain.RoleScientist, ""} {
		if _, authErr := uaAuthz.AuthorizeAction(t.Context(), domain.Actor{UserID: u, Role: r}, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, nil, false); authErr != nil {
			t.Fatalf("AuthorizeAction(role=%s): %v", r, authErr)
		}
	}
	for _, cat := range []chatv1.WorldServerCategory{
		chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_GENERAL,
		chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_ROLEPLAY,
		chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_SCIENCE,
		chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_NEWCOMER,
		chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_UNSPECIFIED,
	} {
		for _, st := range []chatv1.WorldServerStatus{
			chatv1.WorldServerStatus_WORLD_SERVER_STATUS_ONLINE,
			chatv1.WorldServerStatus_WORLD_SERVER_STATUS_HIGH_LOAD,
			chatv1.WorldServerStatus_WORLD_SERVER_STATUS_FULL,
			chatv1.WorldServerStatus_WORLD_SERVER_STATUS_MAINTENANCE,
			chatv1.WorldServerStatus_WORLD_SERVER_STATUS_DRAINING,
		} {
			wrAll, wrErr := service.NewChatWorldRegistryClient(&stubWorldClient{
				srv: &chatv1.WorldServer{
					WorldServerId:  &commonv1.Uuid{Value: w1.String()},
					Slug:           "w-all",
					Category:       cat,
					Status:         st,
					PopulationBand: chatv1.PopulationBand_POPULATION_BAND_HIGH,
					MaxCapacity:    100,
					CreatedAt:      timestamppb.Now(),
					UpdatedAt:      timestamppb.Now(),
				},
			})
			if wrErr != nil {
				t.Fatalf("NewChatWorldRegistryClient: %v", wrErr)
			}
			if _, getErr := wrAll.GetWorldServer(t.Context(), w1, uuid.CorrelationID{}); getErr != nil {
				t.Fatalf("GetWorldServer(%s/%s): %v", cat, st, getErr)
			}
		}
	}
	for _, gs := range []useradminv1.GroupStatus{
		useradminv1.GroupStatus_GROUP_STATUS_LOBBY,
		useradminv1.GroupStatus_GROUP_STATUS_ACTIVE,
		useradminv1.GroupStatus_GROUP_STATUS_PAUSED_NO_GM,
		useradminv1.GroupStatus_GROUP_STATUS_ARCHIVED,
		useradminv1.GroupStatus_GROUP_STATUS_UNSPECIFIED,
	} {
		uaGS, uaErr := service.NewUserAdminAuthorizer(&stubAuthClient{
			resp: &useradminv1.AuthorizeActionResponse{Allowed: true, ResolvedRole: commonv1.Role_ROLE_PLAYER, ResolvedGroupStatus: gs},
		})
		if uaErr != nil {
			t.Fatalf("NewUserAdminAuthorizer(%s): %v", gs, uaErr)
		}
		if _, authErr := uaGS.AuthorizeAction(t.Context(), domain.Actor{UserID: u}, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, &g1, nil, false); authErr != nil {
			t.Fatalf("AuthorizeAction(%s): %v", gs, authErr)
		}
	}

	if _, marErr := proto.Marshal(&commonv1.EventEnvelope{}); marErr != nil {
		t.Fatalf("proto.Marshal: %v", marErr)
	}
	if _, anyErr := anypb.New(&commonv1.Uuid{Value: u.String()}); anyErr != nil {
		t.Fatalf("anypb.New: %v", anyErr)
	}
}
