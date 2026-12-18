// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"errors"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
)

func TestToGRPCErrorMappings(t *testing.T) {
	t.Parallel()

	cases := []struct {
		err  error
		want codes.Code
	}{
		{context.Canceled, codes.Canceled},
		{context.DeadlineExceeded, codes.DeadlineExceeded},
		{domain.ErrInvalidArgument, codes.InvalidArgument},
		{domain.ErrPolicyViolation, codes.InvalidArgument},
		{domain.ErrUnauthenticated, codes.Unauthenticated},
		{domain.ErrPermissionDenied, codes.PermissionDenied},
		{domain.ErrNotFound, codes.NotFound},
		{domain.ErrConflict, codes.AlreadyExists},
		{domain.ErrRateLimited, codes.ResourceExhausted},
		{domain.ErrFailedPrecondition, codes.FailedPrecondition},
		{errors.New("unexpected"), codes.Internal},
	}

	if toGRPCError(nil) != nil {
		t.Fatal("nil error must map to nil")
	}
	already := status.Error(codes.Unavailable, "downstream")
	if !errors.Is(toGRPCError(already), already) {
		t.Fatal("existing gRPC status error must pass through unchanged")
	}
	for _, tc := range cases {
		if got := status.Code(toGRPCError(tc.err)); got != tc.want {
			t.Fatalf("toGRPCError(%v) code = %s, want %s", tc.err, got, tc.want)
		}
	}
}

func TestConverterEdgeMappings(t *testing.T) {
	t.Parallel()

	for _, r := range []commonv1.Role{
		commonv1.Role_ROLE_PLAYER,
		commonv1.Role_ROLE_GAME_MASTER,
		commonv1.Role_ROLE_SYSTEM_ADMIN,
		commonv1.Role_ROLE_SCIENTIST,
		commonv1.Role_ROLE_UNSPECIFIED,
	} {
		_ = roleFromProto(r)
	}
	for _, ct := range []chatv1.ChannelType{
		chatv1.ChannelType_CHANNEL_TYPE_UNSPECIFIED,
		chatv1.ChannelType_CHANNEL_TYPE_GLOBAL,
		chatv1.ChannelType_CHANNEL_TYPE_GROUP,
		chatv1.ChannelType_CHANNEL_TYPE_DIRECT,
	} {
		if _, err := optionalChannelTypeFromProto(ct); err != nil {
			t.Fatalf("optionalChannelTypeFromProto(%s) error: %v", ct, err)
		}
	}
	if _, err := optionalChannelTypeFromProto(chatv1.ChannelType(99)); err == nil {
		t.Fatal("expected unsupported channel_type error")
	}
	if _, err := messageKindFromProto(chatv1.MessageKind_MESSAGE_KIND_UNSPECIFIED); err == nil {
		t.Fatal("expected unsupported message_kind error")
	}
	if _, err := blockScopeFromProto(chatv1.BlockScope_BLOCK_SCOPE_UNSPECIFIED); err == nil {
		t.Fatal("expected unsupported block_scope error")
	}
	if _, err := moderationActionFromProto(chatv1.ModerationAction_MODERATION_ACTION_UNSPECIFIED); err == nil {
		t.Fatal("expected unsupported moderation_action error")
	}

	for _, s := range []domain.WorldServerStatus{
		domain.WorldServerStatusOnline,
		domain.WorldServerStatusHighLoad,
		domain.WorldServerStatusFull,
		domain.WorldServerStatusMaintenance,
		domain.WorldServerStatusDraining,
		"",
	} {
		_ = worldStatusToProto(s)
	}
	for _, c := range []domain.WorldServerCategory{
		domain.WorldServerCategoryGeneral,
		domain.WorldServerCategoryRoleplay,
		domain.WorldServerCategoryScience,
		domain.WorldServerCategoryNewcomer,
		"",
	} {
		_ = worldCategoryToProto(c)
	}
	for _, b := range []domain.PopulationBand{
		domain.PopulationBandLow,
		domain.PopulationBandMedium,
		domain.PopulationBandHigh,
		domain.PopulationBandFull,
		"",
	} {
		_ = populationBandToProto(b)
	}
	for _, ma := range []domain.ModerationAction{
		domain.ModerationActionRedactMessage,
		domain.ModerationActionMuteInGroup,
		domain.ModerationActionReportContent,
		domain.ModerationActionFilterRejected,
		"",
	} {
		_ = moderationActionToProto(ma)
	}
	u, uErr := uuid.NewUserID()
	if uErr != nil {
		t.Fatalf("NewUserID: %v", uErr)
	}
	gid, gidErr := uuid.NewGroupID()
	if gidErr != nil {
		t.Fatalf("NewGroupID: %v", gidErr)
	}
	msgID := uuid.MustNew()
	custom := "Campaign Chat"
	pbCh := channelToProto(domain.ChatChannel{
		ID:                uuid.MustNew(),
		ChannelType:       domain.ChannelTypeDirect,
		GroupID:           &gid,
		DMUserLowID:       &u,
		DMUserHighID:      &u,
		CustomName:        &custom,
		LastReadMessageID: &msgID,
		CreatedAt:         time.Now().UTC(),
	})
	if pbCh.GetCustomName() != custom {
		t.Fatalf("unexpected CustomName %q", pbCh.GetCustomName())
	}
	pbMod := moderationLogToProto(domain.ModerationLogRecord{
		ID:              uuid.MustNew(),
		ChannelID:       uuid.MustNew(),
		TargetMessageID: &msgID,
		ActorUserID:     u,
		TargetUserID:    &u,
		Action:          domain.ModerationActionRedactMessage,
		Reason:          "clean",
		ServiceVersion:  "0.1.0",
		OccurredAt:      time.Now().UTC(),
	})
	if pbMod.GetMessageId().GetValue() != msgID.String() {
		t.Fatalf("unexpected moderation message_id %q", pbMod.GetMessageId().GetValue())
	}
	if _, err := NewChatHandler(nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected NewChatHandler(nil) ErrInvalidArgument, got %v", err)
	}
	if _, err := actorFromProto(&commonv1.ActorContext{UserId: &commonv1.Uuid{Value: "bad"}}); err == nil {
		t.Fatal("expected invalid actor user_id error")
	}
	if _, err := actorFromProto(&commonv1.ActorContext{
		UserId:    &commonv1.Uuid{Value: u.String()},
		SessionId: &commonv1.Uuid{Value: "bad"},
	}); err == nil {
		t.Fatal("expected invalid actor session_id error")
	}
	if _, err := parseRequiredUUID(nil, "channel_id"); err == nil {
		t.Fatal("expected missing required uuid error")
	}
	if _, err := parseRequiredUserID(&commonv1.Uuid{Value: "bad"}, "user_id"); err == nil {
		t.Fatal("expected invalid required user_id error")
	}
	if _, err := parseOptionalUUID(&commonv1.Uuid{Value: "bad"}, "channel_id"); err == nil {
		t.Fatal("expected invalid optional uuid error")
	}
	if _, err := parseOptionalUserID(&commonv1.Uuid{Value: "bad"}, "user_id"); err == nil {
		t.Fatal("expected invalid optional user_id error")
	}
	if _, err := parseOptionalGroupID(&commonv1.Uuid{Value: "bad"}, "group_id"); err == nil {
		t.Fatal("expected invalid optional group_id error")
	}
	if _, err := parseOptionalCursorUUID("bad"); err == nil {
		t.Fatal("expected invalid cursor uuid error")
	}
	if _, err := optionalCorrelationIDFromProto(&commonv1.Uuid{Value: "bad"}); err == nil {
		t.Fatal("expected invalid correlation_id error")
	}
	_ = blockScopeToProto("")
	_ = channelTypeToProto("")
	_ = messageKindToProto("")
}
