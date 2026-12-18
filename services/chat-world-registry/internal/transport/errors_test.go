// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"errors"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
)

func TestToGRPCErrorAndConverters(t *testing.T) {
	t.Parallel()

	if err := toGRPCError(nil); err != nil {
		t.Fatalf("toGRPCError(nil) = %v, want nil", err)
	}
	existing := status.Error(codes.Unavailable, "downstream")
	if got := toGRPCError(existing); !errors.Is(got, existing) {
		t.Fatalf("toGRPCError(existing) altered status error: %v", got)
	}

	for _, tc := range []struct {
		err  error
		want codes.Code
	}{
		{err: context.Canceled, want: codes.Canceled},
		{err: context.DeadlineExceeded, want: codes.DeadlineExceeded},
		{err: domain.ErrInvalidArgument, want: codes.InvalidArgument},
		{err: domain.ErrPolicyViolation, want: codes.InvalidArgument},
		{err: domain.ErrUnauthenticated, want: codes.Unauthenticated},
		{err: domain.ErrPermissionDenied, want: codes.PermissionDenied},
		{err: domain.ErrNotFound, want: codes.NotFound},
		{err: domain.ErrConflict, want: codes.AlreadyExists},
		{err: domain.ErrNoAvailableWorldServer, want: codes.FailedPrecondition},
		{err: domain.ErrFailedPrecondition, want: codes.FailedPrecondition},
		{err: errors.New("unexpected"), want: codes.Internal},
	} {
		if got := status.Code(toGRPCError(tc.err)); got != tc.want {
			t.Fatalf("toGRPCError(%v) code = %v, want %v", tc.err, got, tc.want)
		}
	}

	for _, c := range []chatv1.WorldServerCategory{
		chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_GENERAL,
		chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_ROLEPLAY,
		chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_SCIENCE,
		chatv1.WorldServerCategory_WORLD_SERVER_CATEGORY_NEWCOMER,
	} {
		parsed, err := categoryFilterFromProto(c)
		if err != nil || parsed == nil || categoryToProto(*parsed) != c {
			t.Fatalf("category roundtrip(%s) = (%v, %v)", c, parsed, err)
		}
	}

	for _, s := range []chatv1.WorldServerStatus{
		chatv1.WorldServerStatus_WORLD_SERVER_STATUS_ONLINE,
		chatv1.WorldServerStatus_WORLD_SERVER_STATUS_HIGH_LOAD,
		chatv1.WorldServerStatus_WORLD_SERVER_STATUS_FULL,
		chatv1.WorldServerStatus_WORLD_SERVER_STATUS_MAINTENANCE,
		chatv1.WorldServerStatus_WORLD_SERVER_STATUS_DRAINING,
	} {
		parsed, err := worldServerStatusFromProto(s)
		if err != nil || worldServerStatusToProto(parsed) != s {
			t.Fatalf("status roundtrip(%s) = (%v, %v)", s, parsed, err)
		}
	}

	for _, b := range []domain.PopulationBand{
		domain.PopulationBandLow,
		domain.PopulationBandMedium,
		domain.PopulationBandHigh,
		domain.PopulationBandFull,
	} {
		if got := populationBandToProto(b); got == chatv1.PopulationBand_POPULATION_BAND_UNSPECIFIED {
			t.Fatalf("populationBandToProto(%s) returned UNSPECIFIED", b)
		}
	}

	uid := uuid.MustNew()
	sid := uuid.MustNew()
	cid := uuid.MustNew()
	actor, err := actorFromProto(&commonv1.ActorContext{
		UserId:        &commonv1.Uuid{Value: uid.String()},
		SessionId:     &commonv1.Uuid{Value: sid.String()},
		CorrelationId: &commonv1.Uuid{Value: cid.String()},
		Role:          commonv1.Role_ROLE_GAME_MASTER,
		MfaVerified:   true,
		MfaVerifiedAt: timestamppb.New(time.Now().UTC()),
	})
	if err != nil || actor.Role != domain.RoleGameMaster || actor.SessionID != sid {
		t.Fatalf("actorFromProto = (%+v, %v)", actor, err)
	}
}
