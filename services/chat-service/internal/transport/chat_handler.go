// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
	"github.com/ladrost/princesspink/services/chat-service/internal/service"
)

// ChatHandler adapts [*service.ChatService] to the
// princesspink.chat.v1.ChatService gRPC contract.
type ChatHandler struct {
	chatv1.UnimplementedChatServiceServer
	svc *service.ChatService
}

// NewChatHandler constructs a [ChatHandler].
func NewChatHandler(svc *service.ChatService) (*ChatHandler, error) {
	if svc == nil {
		return nil, fmt.Errorf("%w: ChatService is nil", domain.ErrInvalidArgument)
	}
	return &ChatHandler{svc: svc}, nil
}

// SendMessage validates inputs, delegates persistence and authorization to
// [service.ChatService.SendMessage], and returns the decrypted message DTO.
func (h *ChatHandler) SendMessage(ctx context.Context, req *chatv1.SendMessageRequest) (*chatv1.SendMessageResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, err := actorFromProto(req.GetActor())
	if err != nil {
		return nil, toGRPCError(err)
	}
	clientMsgID, err := parseOptionalUUID(req.GetClientMsgId(), "client_msg_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	chType, err := optionalChannelTypeFromProto(req.GetChannelType())
	if err != nil {
		return nil, toGRPCError(err)
	}
	channelID, err := parseOptionalUUID(req.GetChannelId(), "channel_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	worldID, err := parseOptionalUUID(req.GetWorldServerId(), "world_server_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	groupID, err := parseOptionalGroupID(req.GetGroupId(), "group_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	recipientID, err := parseOptionalUserID(req.GetRecipientUserId(), "recipient_user_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	msgKind, err := messageKindFromProto(req.GetMessageKind())
	if err != nil {
		return nil, toGRPCError(err)
	}
	card, err := tabletopCardFromProto(req.GetTabletopCard())
	if err != nil {
		return nil, toGRPCError(err)
	}

	out, err := h.svc.SendMessage(ctx, service.SendMessageInput{
		Actor:           actor,
		ClientMsgID:     clientMsgID,
		ChannelType:     chType,
		ChannelID:       channelID,
		WorldServerID:   worldID,
		GroupID:         groupID,
		RecipientUserID: recipientID,
		MessageKind:     msgKind,
		Body:            req.GetBody(),
		TabletopCard:    card,
	})
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &chatv1.SendMessageResponse{
		Message:        messageToProto(out.Message),
		Channel:        channelToProto(out.Channel),
		Deduplicated:   out.Deduplicated,
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// SwitchWorldServer atomically switches the caller's active World Chat Server.
func (h *ChatHandler) SwitchWorldServer(ctx context.Context, req *chatv1.SwitchWorldServerRequest) (*chatv1.SwitchWorldServerResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, err := actorFromProto(req.GetActor())
	if err != nil {
		return nil, toGRPCError(err)
	}
	targetWorldID, err := parseRequiredUUID(req.GetTargetWorldServerId(), "target_world_server_id")
	if err != nil {
		return nil, toGRPCError(err)
	}

	out, err := h.svc.SwitchWorldServer(ctx, service.SwitchWorldServerInput{
		Actor:               actor,
		TargetWorldServerID: targetWorldID,
		HistoryLimit:        req.GetHistoryLimit(),
	})
	if err != nil {
		return nil, toGRPCError(err)
	}

	pbRecent := make([]*chatv1.ChatMessage, 0, len(out.RecentMessages))
	for _, msg := range out.RecentMessages {
		pbRecent = append(pbRecent, messageToProto(msg))
	}
	return &chatv1.SwitchWorldServerResponse{
		WorldServer:     worldServerToProto(out.WorldServer),
		GlobalChannel:   channelToProto(out.GlobalChannel),
		RecentMessages:  pbRecent,
		CooldownSeconds: out.CooldownSeconds,
		ServiceVersion:  out.ServiceVersion,
	}, nil
}

// GetActiveWorldServer retrieves or assigns the caller's preferred World Chat Server.
func (h *ChatHandler) GetActiveWorldServer(ctx context.Context, req *chatv1.GetActiveWorldServerRequest) (*chatv1.GetActiveWorldServerResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, err := actorFromProto(req.GetActor())
	if err != nil {
		return nil, toGRPCError(err)
	}

	out, err := h.svc.GetActiveWorldServer(ctx, actor)
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &chatv1.GetActiveWorldServerResponse{
		WorldServer:    worldServerToProto(out.WorldServer),
		GlobalChannel:  channelToProto(out.GlobalChannel),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// FetchChannelHistory retrieves cursor-paginated decrypted channel history.
func (h *ChatHandler) FetchChannelHistory(ctx context.Context, req *chatv1.FetchChannelHistoryRequest) (*chatv1.FetchChannelHistoryResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, err := actorFromProto(req.GetActor())
	if err != nil {
		return nil, toGRPCError(err)
	}
	channelID, err := parseOptionalUUID(req.GetChannelId(), "channel_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	chType, err := optionalChannelTypeFromProto(req.GetChannelType())
	if err != nil {
		return nil, toGRPCError(err)
	}
	worldID, err := parseOptionalUUID(req.GetWorldServerId(), "world_server_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	groupID, err := parseOptionalGroupID(req.GetGroupId(), "group_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	peerID, err := parseOptionalUserID(req.GetPeerUserId(), "peer_user_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	beforeID, err := parseOptionalUUID(req.GetBeforeMessageId(), "before_message_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	afterID, err := parseOptionalUUID(req.GetAfterMessageId(), "after_message_id")
	if err != nil {
		return nil, toGRPCError(err)
	}

	out, err := h.svc.FetchChannelHistory(ctx, service.FetchChannelHistoryInput{
		Actor:           actor,
		ChannelID:       channelID,
		ChannelType:     chType,
		WorldServerID:   worldID,
		GroupID:         groupID,
		PeerUserID:      peerID,
		BeforeMessageID: beforeID,
		AfterMessageID:  afterID,
		Limit:           req.GetLimit(),
	})
	if err != nil {
		return nil, toGRPCError(err)
	}

	pbMsgs := make([]*chatv1.ChatMessage, 0, len(out.Messages))
	for _, msg := range out.Messages {
		pbMsgs = append(pbMsgs, messageToProto(msg))
	}
	return &chatv1.FetchChannelHistoryResponse{
		Channel:        channelToProto(out.Channel),
		Messages:       pbMsgs,
		HasMore:        out.HasMore,
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// ListUserChannels lists accessible World, Group, and Direct Message channels.
func (h *ChatHandler) ListUserChannels(ctx context.Context, req *chatv1.ListUserChannelsRequest) (*chatv1.ListUserChannelsResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, err := actorFromProto(req.GetActor())
	if err != nil {
		return nil, toGRPCError(err)
	}
	chType, err := optionalChannelTypeFromProto(req.GetChannelTypeFilter())
	if err != nil {
		return nil, toGRPCError(err)
	}
	var filterPtr *domain.ChannelType
	if chType != "" {
		filterPtr = &chType
	}
	pageReq := req.GetPage()
	cursor, err := parseOptionalCursorUUID(pageReq.GetCursor())
	if err != nil {
		return nil, toGRPCError(err)
	}

	out, err := h.svc.ListUserChannels(ctx, service.ListUserChannelsInput{
		Actor:             actor,
		ChannelTypeFilter: filterPtr,
		Cursor:            cursor,
		PageSize:          pageReq.GetPageSize(),
	})
	if err != nil {
		return nil, toGRPCError(err)
	}

	pbChannels := make([]*chatv1.ChatChannel, 0, len(out.Channels))
	for _, ch := range out.Channels {
		pbChannels = append(pbChannels, channelToProto(ch))
	}
	return &chatv1.ListUserChannelsResponse{
		Channels: pbChannels,
		PageInfo: &commonv1.PageInfo{
			NextCursor: out.NextCursor,
			HasMore:    out.HasMore,
		},
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// MarkChannelRead advances the caller's channel read marker monotonically.
func (h *ChatHandler) MarkChannelRead(ctx context.Context, req *chatv1.MarkChannelReadRequest) (*chatv1.MarkChannelReadResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, err := actorFromProto(req.GetActor())
	if err != nil {
		return nil, toGRPCError(err)
	}
	channelID, err := parseRequiredUUID(req.GetChannelId(), "channel_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	msgID, err := parseRequiredUUID(req.GetLastReadMessageId(), "last_read_message_id")
	if err != nil {
		return nil, toGRPCError(err)
	}

	out, err := h.svc.MarkChannelRead(ctx, service.MarkChannelReadInput{
		Actor:             actor,
		ChannelID:         channelID,
		LastReadMessageID: msgID,
	})
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &chatv1.MarkChannelReadResponse{
		ChannelId:         &commonv1.Uuid{Value: out.ChannelID.String()},
		LastReadMessageId: &commonv1.Uuid{Value: out.LastReadMessageID.String()},
		UpdatedAt:         timestamppb.New(out.UpdatedAt.UTC()),
		ServiceVersion:    out.ServiceVersion,
	}, nil
}

// BlockUser creates or updates a global block or mute rule.
func (h *ChatHandler) BlockUser(ctx context.Context, req *chatv1.BlockUserRequest) (*chatv1.BlockUserResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, err := actorFromProto(req.GetActor())
	if err != nil {
		return nil, toGRPCError(err)
	}
	blockedID, err := parseRequiredUserID(req.GetBlockedUserId(), "blocked_user_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	scope, err := blockScopeFromProto(req.GetScope())
	if err != nil {
		return nil, toGRPCError(err)
	}

	out, err := h.svc.BlockUser(ctx, service.BlockUserInput{
		Actor:         actor,
		BlockedUserID: blockedID,
		Scope:         scope,
	})
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &chatv1.BlockUserResponse{
		Block:          userBlockToProto(out.Block),
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// UnblockUser removes an active global block or mute rule.
func (h *ChatHandler) UnblockUser(ctx context.Context, req *chatv1.UnblockUserRequest) (*chatv1.UnblockUserResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, err := actorFromProto(req.GetActor())
	if err != nil {
		return nil, toGRPCError(err)
	}
	blockedID, err := parseRequiredUserID(req.GetBlockedUserId(), "blocked_user_id")
	if err != nil {
		return nil, toGRPCError(err)
	}

	out, err := h.svc.UnblockUser(ctx, service.UnblockUserInput{
		Actor:         actor,
		BlockedUserID: blockedID,
	})
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &chatv1.UnblockUserResponse{
		Removed:        out.Removed,
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// ListBlockedUsers returns cursor-paginated global blocks and mutes for actor.
func (h *ChatHandler) ListBlockedUsers(ctx context.Context, req *chatv1.ListBlockedUsersRequest) (*chatv1.ListBlockedUsersResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, err := actorFromProto(req.GetActor())
	if err != nil {
		return nil, toGRPCError(err)
	}
	pageReq := req.GetPage()
	cursor, err := parseOptionalCursorUUID(pageReq.GetCursor())
	if err != nil {
		return nil, toGRPCError(err)
	}

	out, err := h.svc.ListBlockedUsers(ctx, service.ListBlockedUsersInput{
		Actor:    actor,
		Cursor:   cursor,
		PageSize: pageReq.GetPageSize(),
	})
	if err != nil {
		return nil, toGRPCError(err)
	}

	pbBlocks := make([]*chatv1.UserBlockRecord, 0, len(out.Blocks))
	for _, b := range out.Blocks {
		pbBlocks = append(pbBlocks, userBlockToProto(b))
	}
	return &chatv1.ListBlockedUsersResponse{
		Blocks: pbBlocks,
		PageInfo: &commonv1.PageInfo{
			NextCursor: out.NextCursor,
			HasMore:    out.HasMore,
		},
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// CheckUsersBlocked checks bidirectional BLOCK status between two users.
func (h *ChatHandler) CheckUsersBlocked(ctx context.Context, req *chatv1.CheckUsersBlockedRequest) (*chatv1.CheckUsersBlockedResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	userA, err := parseRequiredUserID(req.GetUserAId(), "user_a_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	userB, err := parseRequiredUserID(req.GetUserBId(), "user_b_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	corrID, err := optionalCorrelationIDFromProto(req.GetCorrelationId())
	if err != nil {
		return nil, toGRPCError(err)
	}

	out, err := h.svc.CheckUsersBlocked(ctx, userA, userB, corrID)
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &chatv1.CheckUsersBlockedResponse{
		Blocked:        out.Blocked,
		ABlockedB:      out.ABlockedB,
		BBlockedA:      out.BBlockedA,
		ServiceVersion: out.ServiceVersion,
	}, nil
}

// ModerateMessage performs Group-GM redaction/muting or Player/GM safety reporting.
func (h *ChatHandler) ModerateMessage(ctx context.Context, req *chatv1.ModerateMessageRequest) (*chatv1.ModerateMessageResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	actor, err := actorFromProto(req.GetActor())
	if err != nil {
		return nil, toGRPCError(err)
	}
	channelID, err := parseRequiredUUID(req.GetChannelId(), "channel_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	msgID, err := parseOptionalUUID(req.GetMessageId(), "message_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	targetUserID, err := parseOptionalUserID(req.GetTargetUserId(), "target_user_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	action, err := moderationActionFromProto(req.GetAction())
	if err != nil {
		return nil, toGRPCError(err)
	}

	out, err := h.svc.ModerateMessage(ctx, service.ModerateMessageInput{
		Actor:        actor,
		ChannelID:    channelID,
		MessageID:    msgID,
		TargetUserID: targetUserID,
		Action:       action,
		Reason:       req.GetReason(),
	})
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &chatv1.ModerateMessageResponse{
		Log:             moderationLogToProto(out.Log),
		MessageRedacted: out.MessageRedacted,
		ServiceVersion:  out.ServiceVersion,
	}, nil
}

// CollectUserDataExport implements GDPR Art. 15/20 data portability export collection.
func (h *ChatHandler) CollectUserDataExport(ctx context.Context, req *chatv1.CollectUserDataExportRequest) (*chatv1.CollectUserDataExportResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request must not be nil")
	}
	userID, err := parseRequiredUserID(req.GetUserId(), "user_id")
	if err != nil {
		return nil, toGRPCError(err)
	}
	corrID, err := optionalCorrelationIDFromProto(req.GetCorrelationId())
	if err != nil {
		return nil, toGRPCError(err)
	}

	out, err := h.svc.CollectUserDataExport(ctx, userID, corrID)
	if err != nil {
		return nil, toGRPCError(err)
	}
	return &chatv1.CollectUserDataExportResponse{
		ContextName:    out.ContextName,
		PayloadJson:    out.PayloadJSON,
		HasData:        out.HasData,
		ServiceVersion: out.ServiceVersion,
	}, nil
}
