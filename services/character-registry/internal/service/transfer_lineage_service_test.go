// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/character-registry/internal/config"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/repository"
)

type scriptStore struct {
	stubStore
	initFn         func(context.Context, repository.InitiateTransferParams) (domain.CharacterTransfer, bool, error)
	acceptFn       func(context.Context, repository.AcceptTransferParams) (repository.AcceptTransferResult, error)
	prolongFn      func(context.Context, repository.ProlongTransferParams) (repository.ProlongTransferResult, error)
	declineFn      func(context.Context, repository.ClosePendingTransferParams) (repository.ClosePendingTransferResult, error)
	cancelFn       func(context.Context, repository.ClosePendingTransferParams) (repository.ClosePendingTransferResult, error)
	revertFn       func(context.Context, repository.RevertGroupTransferParams) (domain.CharacterTransfer, error)
	getTransferFn  func(context.Context, uuid.UUID) (domain.CharacterTransfer, bool, error)
	listTransfers  func(context.Context, repository.ListTransfersParams) (repository.ListTransfersResult, error)
	sealFn         func(context.Context, repository.SealGroupTransfersParams) (domain.SealGroupTransfersResult, error)
	cancelInactive func(context.Context, uuid.UUID, string, func(domain.CharacterTransfer) (*domain.OutboxEvent, error)) (int, error)
	expireSweepFn  func(context.Context, time.Time, int, string, func(domain.CharacterTransfer) (*domain.OutboxEvent, error)) (int, error)
}

func (s *scriptStore) InitiateTransfer(ctx context.Context, p repository.InitiateTransferParams) (domain.CharacterTransfer, bool, error) {
	if s.initFn != nil {
		return s.initFn(ctx, p)
	}
	return s.stubStore.InitiateTransfer(ctx, p)
}

func (s *scriptStore) AcceptTransfer(ctx context.Context, p repository.AcceptTransferParams) (repository.AcceptTransferResult, error) {
	if s.acceptFn != nil {
		return s.acceptFn(ctx, p)
	}
	return s.stubStore.AcceptTransfer(ctx, p)
}

func (s *scriptStore) ProlongTransfer(ctx context.Context, p repository.ProlongTransferParams) (repository.ProlongTransferResult, error) {
	if s.prolongFn != nil {
		return s.prolongFn(ctx, p)
	}
	return s.stubStore.ProlongTransfer(ctx, p)
}

func (s *scriptStore) DeclineTransfer(ctx context.Context, p repository.ClosePendingTransferParams) (repository.ClosePendingTransferResult, error) {
	if s.declineFn != nil {
		return s.declineFn(ctx, p)
	}
	return s.stubStore.DeclineTransfer(ctx, p)
}

func (s *scriptStore) CancelTransfer(ctx context.Context, p repository.ClosePendingTransferParams) (repository.ClosePendingTransferResult, error) {
	if s.cancelFn != nil {
		return s.cancelFn(ctx, p)
	}
	return s.stubStore.CancelTransfer(ctx, p)
}

func (s *scriptStore) RevertGroupTransfer(ctx context.Context, p repository.RevertGroupTransferParams) (domain.CharacterTransfer, error) {
	if s.revertFn != nil {
		return s.revertFn(ctx, p)
	}
	return s.stubStore.RevertGroupTransfer(ctx, p)
}

func (s *scriptStore) GetTransfer(ctx context.Context, id uuid.UUID, now time.Time, ver string, fn func(domain.CharacterTransfer) (*domain.OutboxEvent, error)) (domain.CharacterTransfer, bool, error) {
	if s.getTransferFn != nil {
		return s.getTransferFn(ctx, id)
	}
	return s.stubStore.GetTransfer(ctx, id, now, ver, fn)
}

func (s *scriptStore) ListTransfers(ctx context.Context, p repository.ListTransfersParams) (repository.ListTransfersResult, error) {
	if s.listTransfers != nil {
		return s.listTransfers(ctx, p)
	}
	return s.stubStore.ListTransfers(ctx, p)
}

func (s *scriptStore) SealGroupTransfersIrreversible(ctx context.Context, p repository.SealGroupTransfersParams) (domain.SealGroupTransfersResult, error) {
	if s.sealFn != nil {
		return s.sealFn(ctx, p)
	}
	return s.stubStore.SealGroupTransfersIrreversible(ctx, p)
}

func (s *scriptStore) CancelPendingTransfersForUser(ctx context.Context, uid uuid.UUID, ver string, fn func(domain.CharacterTransfer) (*domain.OutboxEvent, error)) (int, error) {
	if s.cancelInactive != nil {
		return s.cancelInactive(ctx, uid, ver, fn)
	}
	return s.stubStore.CancelPendingTransfersForUser(ctx, uid, ver, fn)
}

func (s *scriptStore) ExpireOverdueTransfers(ctx context.Context, now time.Time, limit int, ver string, fn func(domain.CharacterTransfer) (*domain.OutboxEvent, error)) (int, error) {
	if s.expireSweepFn != nil {
		return s.expireSweepFn(ctx, now, limit, ver, fn)
	}
	return s.stubStore.ExpireOverdueTransfers(ctx, now, limit, ver, fn)
}

type mockChatClient struct {
	chatv1.ChatServiceClient
	blocked bool
	err     error
}

func (m *mockChatClient) CheckUsersBlocked(_ context.Context, _ *chatv1.CheckUsersBlockedRequest, _ ...grpc.CallOption) (*chatv1.CheckUsersBlockedResponse, error) {
	if m.err != nil {
		return nil, m.err
	}
	return &chatv1.CheckUsersBlockedResponse{Blocked: m.blocked}, nil
}

type scriptedAuthorizer struct {
	fn func(actor domain.Actor, action useradminv1.AuthorizationAction, groupID *uuid.UUID) AuthorizationDecision
}

func (a scriptedAuthorizer) AuthorizeAction(_ context.Context, actor domain.Actor, action useradminv1.AuthorizationAction, groupID *uuid.UUID, _ *uuid.UUID, _ bool) (AuthorizationDecision, error) {
	return a.fn(actor, action, groupID), nil
}

func (a scriptedAuthorizer) AuthorizeSimulationStart(_ context.Context, actor domain.Actor, _ domain.SimulationScope, _ *uuid.UUID, _, _ uuid.UUID) (AuthorizationDecision, error) {
	return AuthorizationDecision{Allowed: true, ResolvedRole: actor.Role}, nil
}

type mockGroupSeatExtension struct {
	mockGroupClient
	lobbyGroups []uuid.UUID
	seatCalls   int
	seatErr     error
}

func (m *mockGroupSeatExtension) ListUserGroups(_ context.Context, _ *useradminv1.ListUserGroupsRequest, _ ...grpc.CallOption) (*useradminv1.ListUserGroupsResponse, error) {
	var groups []*useradminv1.Group
	for _, gid := range m.lobbyGroups {
		groups = append(groups, &useradminv1.Group{GroupId: toProtoUUID(gid)})
	}
	return &useradminv1.ListUserGroupsResponse{Groups: groups}, nil
}

func (m *mockGroupSeatExtension) ListGroupMembers(_ context.Context, req *useradminv1.ListGroupMembersRequest, _ ...grpc.CallOption) (*useradminv1.ListGroupMembersResponse, error) {
	return &useradminv1.ListGroupMembersResponse{
		Members: []*useradminv1.GroupMember{
			{
				UserId:              req.GetActor().GetUserId(),
				SelectedCharacterId: req.GetActor().GetUserId(), // matched when charID == test owner if passed
			},
		},
	}, nil
}

func (m *mockGroupSeatExtension) TransferGroupCharacterSeat(_ context.Context, req *useradminv1.TransferGroupCharacterSeatRequest, _ ...grpc.CallOption) (*useradminv1.TransferGroupCharacterSeatResponse, error) {
	m.seatCalls++
	if m.seatErr != nil {
		return nil, m.seatErr
	}
	return &useradminv1.TransferGroupCharacterSeatResponse{
		UpdatedMemberships: []*useradminv1.GroupMember{{UserId: req.GetToUserId()}},
	}, nil
}

func mustSvcUUID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	return id
}

func TestLineageServiceRBACAndValidation(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	st := &scriptStore{}
	svc, err := NewRegistryService(st, nil, nil, "0.1.0")
	if err != nil {
		t.Fatalf("NewRegistryService: %v", err)
	}

	pID := mustSvcUUID(t)
	gmID := mustSvcUUID(t)
	sciID := mustSvcUUID(t)
	charID := mustSvcUUID(t)
	anchorID := mustSvcUUID(t)
	groupID := mustSvcUUID(t)

	player := domain.Actor{UserID: pID, Role: domain.RolePlayer}
	gm := domain.Actor{UserID: gmID, Role: domain.RoleGameMaster}
	scientist := domain.Actor{UserID: sciID, Role: domain.RoleScientist}

	if _, err := svc.GetCharacterLineageTree(ctx, GetCharacterLineageTreeQuery{Actor: scientist, FocalCharacterID: charID}); !errors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("expected SCIENTIST denied on GetCharacterLineageTree, got %v", err)
	}
	if _, err := svc.GetCharacterLineageTree(ctx, GetCharacterLineageTreeQuery{Actor: player, FocalCharacterID: charID, AncestorDepth: -1}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for negative AncestorDepth, got %v", err)
	}
	if res, err := svc.GetCharacterLineageTree(ctx, GetCharacterLineageTreeQuery{Actor: player, FocalCharacterID: charID}); err != nil || res.FocalNode.ID != charID {
		t.Fatalf("unexpected GetCharacterLineageTree result: %+v err=%v", res, err)
	}

	if _, err := svc.GetGroupLineageTree(ctx, GetGroupLineageTreeQuery{Actor: player, GroupID: groupID}); !errors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("expected PLAYER denied on GetGroupLineageTree, got %v", err)
	}
	if res, err := svc.GetGroupLineageTree(ctx, GetGroupLineageTreeQuery{Actor: gm, GroupID: groupID}); err != nil || res.GroupID != groupID {
		t.Fatalf("unexpected GetGroupLineageTree result: %+v err=%v", res, err)
	}

	if _, err := svc.ExpandLineageBranch(ctx, ExpandLineageBranchQuery{Actor: player, FocalCharacterID: charID, AnchorCharacterID: anchorID, Direction: "BAD"}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected invalid direction rejected, got %v", err)
	}
	if _, err := svc.ExpandLineageBranch(ctx, ExpandLineageBranchQuery{Actor: player, FocalCharacterID: charID, AnchorCharacterID: anchorID, Direction: domain.LineageDirectionAncestors}); err != nil {
		t.Fatalf("ExpandLineageBranch failed: %v", err)
	}

	if _, err := svc.ListCharacterChildren(ctx, ListCharacterChildrenQuery{Actor: player}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected missing parent_character_id rejected, got %v", err)
	}
	if _, err := svc.ListCharacterChildren(ctx, ListCharacterChildrenQuery{Actor: player, ParentCharacterID: charID}); err != nil {
		t.Fatalf("ListCharacterChildren failed: %v", err)
	}
	if _, err := svc.ListPlayerLineageRoots(ctx, ListPlayerLineageRootsQuery{Actor: player}); err != nil {
		t.Fatalf("ListPlayerLineageRoots failed: %v", err)
	}
}

func TestTransferServiceLifecycleValidationAndClients(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	ownerID := mustSvcUUID(t)
	recipientID := mustSvcUUID(t)
	scientistID := mustSvcUUID(t)
	gmID := mustSvcUUID(t)
	charID := mustSvcUUID(t)
	groupID := mustSvcUUID(t)
	group2ID := mustSvcUUID(t)
	transferID := mustSvcUUID(t)
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)

	blockedChat, err := NewChatServiceBlockChecker(&mockChatClient{blocked: true})
	if err != nil {
		t.Fatalf("NewChatServiceBlockChecker: %v", err)
	}
	allowChat, err := NewChatServiceBlockChecker(&mockChatClient{blocked: false})
	if err != nil {
		t.Fatalf("NewChatServiceBlockChecker: %v", err)
	}
	grpExt := &mockGroupSeatExtension{lobbyGroups: []uuid.UUID{groupID}}
	grpClient, err := NewUserAdminGroupClient(grpExt)
	if err != nil {
		t.Fatalf("NewUserAdminGroupClient: %v", err)
	}

	authz := scriptedAuthorizer{fn: func(actor domain.Actor, action useradminv1.AuthorizationAction, gid *uuid.UUID) AuthorizationDecision {
		if actor.UserID == scientistID {
			return AuthorizationDecision{Allowed: false, DenialCode: "SCIENTIST_READ_ONLY_DENIED", ResolvedRole: domain.RoleScientist}
		}
		if gid != nil && *gid == groupID {
			if action == useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHARACTER_TRANSFER_REVERT && actor.UserID != gmID {
				return AuthorizationDecision{Allowed: false, DenialCode: "NOT_MANAGING_GM", ResolvedRole: actor.Role, ResolvedGroupStatus: "GROUP_STATUS_ACTIVE"}
			}
			return AuthorizationDecision{Allowed: true, ResolvedRole: actor.Role, ResolvedGroupStatus: "GROUP_STATUS_ACTIVE"}
		}
		if gid != nil && *gid == group2ID {
			return AuthorizationDecision{Allowed: true, ResolvedRole: actor.Role, ResolvedGroupStatus: groupStatusPausedNoGM}
		}
		return AuthorizationDecision{Allowed: true, ResolvedRole: actor.Role}
	}}

	notifier := &stubNotifier{}
	st := &scriptStore{
		initFn: func(c context.Context, p repository.InitiateTransferParams) (domain.CharacterTransfer, bool, error) {
			gCtx, rErr := p.ResolveGroupContext(c, domain.CharacterIdentity{
				ID:             charID,
				OwnerUserID:    &ownerID,
				OriginGroupID:  &groupID,
				CreationSource: domain.CreationSourceConception,
			}, []domain.GroupParticipation{{GroupID: groupID, ParticipationRole: domain.ParticipationRolePlayerCharacter}})
			if rErr != nil {
				return domain.CharacterTransfer{}, false, rErr
			}
			tr := domain.CharacterTransfer{
				ID: transferID, CharacterID: charID, TransferType: p.TransferType, TransferScope: gCtx.Scope, GroupID: gCtx.GroupID,
				FromUserID: ownerID, ToUserID: recipientID, InitiatorUserID: p.Actor.UserID,
				Status: domain.TransferStatusPending, ExpiresAt: now.Add(7 * 24 * time.Hour), CreatedAt: now,
			}
			if _, evErr := p.InitiatedEventBuilder(tr); evErr != nil {
				return domain.CharacterTransfer{}, false, evErr
			}
			return tr, false, nil
		},
		acceptFn: func(c context.Context, p repository.AcceptTransferParams) (repository.AcceptTransferResult, error) {
			tr := domain.CharacterTransfer{
				ID: transferID, CharacterID: charID, TransferType: domain.TransferTypeGift, TransferScope: domain.TransferScopeInGroup, GroupID: &groupID,
				FromUserID: ownerID, ToUserID: recipientID, InitiatorUserID: ownerID, Status: domain.TransferStatusCompleted,
				IsReversible: true, CompletedAt: &now, ExpiresAt: now.Add(7 * 24 * time.Hour), CreatedAt: now,
			}
			reason, vErr := p.VerifyAcceptContext(c, tr, domain.CharacterIdentity{
				ID: charID, OwnerUserID: &ownerID, OriginGroupID: &groupID, CreationSource: domain.CreationSourceConception,
			}, nil)
			if vErr != nil {
				return repository.AcceptTransferResult{}, vErr
			}
			if reason != "" {
				return repository.AcceptTransferResult{CancellationReason: reason}, nil
			}
			if _, sErr := p.SyncGroupSeat(c, tr); sErr != nil {
				return repository.AcceptTransferResult{}, sErr
			}
			if _, evErr := p.CompletedEventBuilder(tr); evErr != nil {
				return repository.AcceptTransferResult{}, evErr
			}
			return repository.AcceptTransferResult{Transfer: tr}, nil
		},
		prolongFn: func(_ context.Context, p repository.ProlongTransferParams) (repository.ProlongTransferResult, error) {
			tr := domain.CharacterTransfer{ID: p.TransferID, CharacterID: charID, InitiatorUserID: ownerID, Status: domain.TransferStatusExpired}
			if _, evErr := p.ExpiredEventBuilder(tr); evErr != nil {
				return repository.ProlongTransferResult{}, evErr
			}
			return repository.ProlongTransferResult{Transfer: tr, LazyExpired: true}, nil
		},
		revertFn: func(c context.Context, p repository.RevertGroupTransferParams) (domain.CharacterTransfer, error) {
			tr := domain.CharacterTransfer{
				ID: p.TransferID, CharacterID: charID, TransferScope: domain.TransferScopeInGroup, GroupID: &p.GroupID,
				FromUserID: ownerID, ToUserID: recipientID, RevertedByGMID: &p.Actor.UserID, RevertedAt: &now,
				Status: domain.TransferStatusReverted, ReversionReason: p.ReversionReason,
			}
			if vErr := p.VerifyRevertAllowed(c, tr); vErr != nil {
				return domain.CharacterTransfer{}, vErr
			}
			if sErr := p.RestoreGroupSeat(c, tr); sErr != nil {
				return domain.CharacterTransfer{}, sErr
			}
			if _, evErr := p.RevertedEventBuilder(tr); evErr != nil {
				return domain.CharacterTransfer{}, evErr
			}
			return tr, nil
		},
		getTransferFn: func(_ context.Context, id uuid.UUID) (domain.CharacterTransfer, bool, error) {
			return domain.CharacterTransfer{
				ID: id, TransferScope: domain.TransferScopeInGroup, GroupID: &groupID,
				FromUserID: ownerID, ToUserID: recipientID,
			}, false, nil
		},
	}

	owner := domain.Actor{UserID: ownerID, Role: domain.RolePlayer}
	recipient := domain.Actor{UserID: recipientID, Role: domain.RolePlayer}
	gm := domain.Actor{UserID: gmID, Role: domain.RoleGameMaster}

	// Blocked REQUEST check.
	blockedSvc, err := NewRegistryService(st, nil, notifier, "0.1.0",
		WithAuthorizer(authz), WithGroupPolicyClient(grpClient), WithChatBlockChecker(blockedChat),
		WithTransferPolicy(5, time.Minute), WithClock(fixedClock{now: now}),
	)
	if err != nil {
		t.Fatalf("NewRegistryService(blocked): %v", err)
	}
	if _, initErr := blockedSvc.InitiateTransfer(ctx, InitiateTransferCommand{
		Actor: recipient, CharacterID: charID, TransferType: domain.TransferTypeRequest, CounterpartyUserID: ownerID,
	}); !errors.Is(initErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected REQUEST blocked by chat.user_blocks, got %v", initErr)
	}

	svc, err := NewRegistryService(st, nil, notifier, "0.1.0",
		WithAuthorizer(authz), WithGroupPolicyClient(grpClient), WithChatBlockChecker(allowChat),
		WithClock(fixedClock{now: now}),
	)
	if err != nil {
		t.Fatalf("NewRegistryService(allow): %v", err)
	}

	// Self-transfer and SCIENTIST counterparty denied.
	if _, selfErr := svc.InitiateTransfer(ctx, InitiateTransferCommand{
		Actor: owner, CharacterID: charID, TransferType: domain.TransferTypeGift, CounterpartyUserID: ownerID,
	}); !errors.Is(selfErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected self-transfer ErrInvalidArgument, got %v", selfErr)
	}
	if _, sciErr := svc.InitiateTransfer(ctx, InitiateTransferCommand{
		Actor: owner, CharacterID: charID, TransferType: domain.TransferTypeGift, CounterpartyUserID: scientistID,
	}); !errors.Is(sciErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected SCIENTIST counterparty ErrPermissionDenied, got %v", sciErr)
	}

	// Valid GIFT + Accept + Revert + Get + List + Seal + Prolong lazy expiry.
	tr, err := svc.InitiateTransfer(ctx, InitiateTransferCommand{
		Actor: owner, CharacterID: charID, TransferType: domain.TransferTypeGift, CounterpartyUserID: recipientID, Note: "Friendly handoff",
	})
	if err != nil || tr.TransferScope != domain.TransferScopeInGroup {
		t.Fatalf("InitiateTransfer failed: %+v err=%v", tr, err)
	}
	acc, err := svc.AcceptTransfer(ctx, AcceptTransferCommand{Actor: recipient, TransferID: transferID})
	if err != nil || acc.Status != domain.TransferStatusCompleted || grpExt.seatCalls != 1 {
		t.Fatalf("AcceptTransfer failed: %+v seatCalls=%d err=%v", acc, grpExt.seatCalls, err)
	}
	if _, prErr := svc.ProlongTransfer(ctx, TransferActionCommand{Actor: owner, TransferID: transferID}); !errors.Is(prErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected lazy expired ProlongTransfer ErrFailedPrecondition, got %v", prErr)
	}
	if _, decErr := svc.DeclineTransfer(ctx, TransferActionCommand{Actor: recipient, TransferID: transferID}); decErr != nil {
		t.Fatalf("DeclineTransfer failed: %v", decErr)
	}
	if _, canErr := svc.CancelTransfer(ctx, TransferActionCommand{Actor: owner, TransferID: transferID}); canErr != nil {
		t.Fatalf("CancelTransfer failed: %v", canErr)
	}
	if _, revPermErr := svc.RevertGroupTransfer(ctx, RevertGroupTransferCommand{Actor: owner, GroupID: groupID, TransferID: transferID, ReversionReason: "no"}); !errors.Is(revPermErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected PLAYER RevertGroupTransfer ErrPermissionDenied, got %v", revPermErr)
	}
	rev, err := svc.RevertGroupTransfer(ctx, RevertGroupTransferCommand{Actor: gm, GroupID: groupID, TransferID: transferID, ReversionReason: "Timeline continuity"})
	if err != nil || rev.Status != domain.TransferStatusReverted || grpExt.seatCalls != 2 {
		t.Fatalf("RevertGroupTransfer failed: %+v seatCalls=%d err=%v", rev, grpExt.seatCalls, err)
	}

	// GetTransfer authorized for GM of Group G, denied for unrelated third party.
	if _, gtErr := svc.GetTransfer(ctx, TransferActionCommand{Actor: gm, TransferID: transferID}); gtErr != nil {
		t.Fatalf("GM GetTransfer failed: %v", gtErr)
	}
	if _, gtDeniedErr := svc.GetTransfer(ctx, TransferActionCommand{Actor: domain.Actor{UserID: mustSvcUUID(t), Role: domain.RolePlayer}, TransferID: transferID}); !errors.Is(gtDeniedErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected unrelated user GetTransfer denied, got %v", gtDeniedErr)
	}

	if _, ltPermErr := svc.ListTransfers(ctx, ListTransfersQuery{Actor: owner, FilterScope: domain.TransferFilterGroupGM, GroupID: &groupID}); !errors.Is(ltPermErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected PLAYER ListTransfers(GROUP_GM) denied, got %v", ltPermErr)
	}
	if _, ltErr := svc.ListTransfers(ctx, ListTransfersQuery{Actor: gm, FilterScope: domain.TransferFilterGroupGM, GroupID: &groupID}); ltErr != nil {
		t.Fatalf("GM ListTransfers(GROUP_GM) failed: %v", ltErr)
	}
	if _, slErr := svc.SealGroupTransfersIrreversible(ctx, SealGroupTransfersCommand{GroupID: groupID, ArchivedAt: now}); slErr != nil {
		t.Fatalf("SealGroupTransfersIrreversible failed: %v", slErr)
	}

	// FailClosed adapters must return ErrFailedPrecondition.
	if _, cbErr := (FailClosedChatBlockChecker{}).CheckUsersBlocked(ctx, ownerID, recipientID, uuid.CorrelationID{}); !errors.Is(cbErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected FailClosedChatBlockChecker ErrFailedPrecondition, got %v", cbErr)
	}
	if _, lgErr := (FailClosedGroupSeatClient{}).ResolveOwnerLobbyGroups(ctx, owner, charID); !errors.Is(lgErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected FailClosedGroupSeatClient ErrFailedPrecondition, got %v", lgErr)
	}
	if _, gsErr := (FailClosedGroupSeatClient{}).TransferGroupCharacterSeat(ctx, owner, groupID, charID, ownerID, recipientID, transferID, false); !errors.Is(gsErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected FailClosedGroupSeatClient seat ErrFailedPrecondition, got %v", gsErr)
	}
	if rdErr := svc.ensureReady(); rdErr != nil {
		t.Fatalf("unexpected ensureReady error: %v", rdErr)
	}
}

func TestGovernanceConsumerAndTransferSweeper(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	gid := mustSvcUUID(t)
	uid1 := mustSvcUUID(t)
	uid2 := mustSvcUUID(t)
	corrID, corrErr := uuid.NewCorrelationID()
	if corrErr != nil {
		t.Fatalf("NewCorrelationID: %v", corrErr)
	}

	var (
		mu       sync.Mutex
		sealed   int
		canceled int
		swept    int
	)
	notifier := &stubNotifier{}
	st := &scriptStore{
		sealFn: func(_ context.Context, p repository.SealGroupTransfersParams) (domain.SealGroupTransfersResult, error) {
			mu.Lock()
			sealed++
			mu.Unlock()
			if _, evErr := p.CancelledEventBuilder(domain.CharacterTransfer{ID: mustSvcUUID(t), CharacterID: mustSvcUUID(t), GroupID: &gid, Status: domain.TransferStatusCancelled, CancellationReason: domain.TransferCancelGroupEnded}); evErr != nil {
				return domain.SealGroupTransfersResult{}, evErr
			}
			if _, evErr := p.SealedEventBuilder(gid, 1, 1, p.ArchivedAt); evErr != nil {
				return domain.SealGroupTransfersResult{}, evErr
			}
			return domain.SealGroupTransfersResult{SealedTransferCount: 1, CancelledPendingCount: 1}, nil
		},
		cancelInactive: func(_ context.Context, _ uuid.UUID, _ string, fn func(domain.CharacterTransfer) (*domain.OutboxEvent, error)) (int, error) {
			mu.Lock()
			canceled++
			mu.Unlock()
			if _, evErr := fn(domain.CharacterTransfer{ID: mustSvcUUID(t), CharacterID: mustSvcUUID(t), Status: domain.TransferStatusCancelled, CancellationReason: domain.TransferCancelUserInactive}); evErr != nil {
				return 0, evErr
			}
			return 1, nil
		},
		expireSweepFn: func(_ context.Context, _ time.Time, _ int, _ string, fn func(domain.CharacterTransfer) (*domain.OutboxEvent, error)) (int, error) {
			mu.Lock()
			swept++
			mu.Unlock()
			if _, evErr := fn(domain.CharacterTransfer{ID: mustSvcUUID(t), CharacterID: mustSvcUUID(t), Status: domain.TransferStatusExpired}); evErr != nil {
				return 0, evErr
			}
			return 1, nil
		},
	}

	cons := &GovernanceEventConsumer{
		store:          st,
		outbox:         notifier,
		clock:          fixedClock{now: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)},
		serviceVersion: "0.1.0",
		logger:         slog.New(slog.DiscardHandler),
	}

	wrap := func(subj string, msg proto.Message) []byte {
		a, err := anypb.New(msg)
		if err != nil {
			t.Fatalf("anypb.New: %v", err)
		}
		b, err := proto.Marshal(&commonv1.EventEnvelope{
			EventId:       toProtoUUID(mustSvcUUID(t)),
			Subject:       subj,
			CorrelationId: toProtoUUID(corrID.UUID()),
			Payload:       a,
		})
		if err != nil {
			t.Fatalf("proto.Marshal: %v", err)
		}
		return b
	}

	if err := cons.processEnvelopeBytes(ctx, subjectGroupArchived, wrap(subjectGroupArchived, &useradminv1.GroupArchivedEvent{
		GroupId:    toProtoUUID(gid),
		ArchivedAt: timestamppb.New(time.Now().UTC()),
	})); err != nil {
		t.Fatalf("group.archived envelope failed: %v", err)
	}
	if err := cons.processEnvelopeBytes(ctx, subjectUserBanned, wrap(subjectUserBanned, &useradminv1.UserBannedEvent{
		UserId: toProtoUUID(uid1),
	})); err != nil {
		t.Fatalf("user.banned envelope failed: %v", err)
	}
	if err := cons.processEnvelopeBytes(ctx, subjectUserGDPRProcessingRestricted, wrap(subjectUserGDPRProcessingRestricted, &useradminv1.UserGdprProcessingRestrictedEvent{
		UserId: toProtoUUID(uid2),
	})); err != nil {
		t.Fatalf("user.gdpr.processing_restricted envelope failed: %v", err)
	}
	if err := cons.processEnvelopeBytes(ctx, "unknown.subject", wrap("unknown.subject", &useradminv1.UserBannedEvent{UserId: toProtoUUID(uid1)})); err != nil {
		t.Fatalf("unknown subject should no-op cleanly, got %v", err)
	}
	if err := cons.processEnvelopeBytes(ctx, subjectGroupArchived, nil); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument on empty envelope, got %v", err)
	}

	mu.Lock()
	if sealed != 1 || canceled != 2 {
		t.Fatalf("expected sealed=1 canceled=2, got %d/%d", sealed, canceled)
	}
	mu.Unlock()

	sweeper, err := NewTransferExpirySweeper(st, notifier, svccfg.TransferPolicyConfig{
		MaxPendingRequestsPerUser: 10,
		SweepInterval:             15 * time.Millisecond,
		SweepBatchSize:            20,
	}, "0.1.0", nil)
	if err != nil {
		t.Fatalf("NewTransferExpirySweeper: %v", err)
	}
	if startErr := sweeper.Start(ctx); startErr != nil {
		t.Fatalf("sweeper.Start: %v", startErr)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		c := swept
		mu.Unlock()
		if c >= 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if shutErr := sweeper.Shutdown(ctx); shutErr != nil {
		t.Fatalf("sweeper.Shutdown: %v", shutErr)
	}
	mu.Lock()
	sweptCount := swept
	mu.Unlock()
	if sweptCount < 1 || notifier.notified == 0 {
		t.Fatalf("expected sweeper runs >= 1 & notifications > 0, got swept=%d notified=%d", sweptCount, notifier.notified)
	}

	// Cover constructor guards + settleMessage Ack/Term/Nak + double-Start rejection.
	if _, consErr := NewGovernanceEventConsumer(nil, st, notifier, svccfg.GovernanceConsumerConfig{}, "0.1.0", nil, nil); !errors.Is(consErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected nil jetstream error, got %v", consErr)
	}
	if _, swErr := NewTransferExpirySweeper(nil, notifier, svccfg.TransferPolicyConfig{}, "0.1.0", nil); !errors.Is(swErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected nil store error, got %v", swErr)
	}

	// Cover AcceptTransfer lazy expiry & automatic cancellation reasons + ResolveOwnerLobbyGroups + OUTSIDE_GROUP context.
	group1 := mustSvcUUID(t)
	group2 := mustSvcUUID(t)
	owner := mustSvcUUID(t)
	char := mustSvcUUID(t)
	other := mustSvcUUID(t)
	authMulti := scriptedAuthorizer{fn: func(actor domain.Actor, _ useradminv1.AuthorizationAction, gidPtr *uuid.UUID) AuthorizationDecision {
		if actor.UserID == other {
			return AuthorizationDecision{Allowed: false, DenialCode: "USER_BANNED", ResolvedRole: domain.RolePlayer}
		}
		if gidPtr != nil && *gidPtr == group2 {
			return AuthorizationDecision{Allowed: true, ResolvedRole: actor.Role, ResolvedGroupStatus: groupStatusArchived}
		}
		return AuthorizationDecision{Allowed: true, ResolvedRole: actor.Role, ResolvedGroupStatus: "GROUP_STATUS_ACTIVE"}
	}}
	svcMulti, smErr := NewRegistryService(&scriptStore{}, nil, nil, "0.1.0", WithAuthorizer(authMulti))
	if smErr != nil {
		t.Fatalf("NewRegistryService(svcMulti): %v", smErr)
	}
	ctxRes, _, archFn, ctxErr := svcMulti.resolveTransferGroupContext(ctx, domain.CharacterIdentity{ID: char, OwnerUserID: &owner}, nil, corrID)
	if ctxErr != nil || ctxRes.Scope != domain.TransferScopeOutsideGroup || archFn(group1) {
		t.Fatalf("expected OUTSIDE_GROUP fallback, got %+v err=%v", ctxRes, ctxErr)
	}
	_, _, arch2Fn, ctx2Err := svcMulti.resolveTransferGroupContext(ctx, domain.CharacterIdentity{ID: char, OriginGroupID: &group2, CreationSource: domain.CreationSourceConception}, []domain.GroupParticipation{{GroupID: group2}}, corrID)
	if ctx2Err != nil || !arch2Fn(group2) {
		t.Fatalf("expected archived group status tracked in isGroupArchived closure, err=%v", ctx2Err)
	}

	// Verify AcceptTransfer surfaces LazyExpired & CancellationReason cleanly.
	expStore := &scriptStore{
		acceptFn: func(_ context.Context, _ repository.AcceptTransferParams) (repository.AcceptTransferResult, error) {
			return repository.AcceptTransferResult{LazyExpired: true}, nil
		},
	}
	expSvc, esErr := NewRegistryService(expStore, nil, notifier, "0.1.0")
	if esErr != nil {
		t.Fatalf("NewRegistryService(expSvc): %v", esErr)
	}
	if _, accErr := expSvc.AcceptTransfer(ctx, AcceptTransferCommand{Actor: domain.Actor{UserID: owner, Role: domain.RolePlayer}, TransferID: mustSvcUUID(t)}); !errors.Is(accErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected AcceptTransfer LazyExpired ErrFailedPrecondition, got %v", accErr)
	}

	cancelStore := &scriptStore{
		acceptFn: func(_ context.Context, _ repository.AcceptTransferParams) (repository.AcceptTransferResult, error) {
			return repository.AcceptTransferResult{CancellationReason: domain.TransferCancelGroupEnded}, nil
		},
		prolongFn: func(_ context.Context, _ repository.ProlongTransferParams) (repository.ProlongTransferResult, error) {
			return repository.ProlongTransferResult{LazyExpired: true}, nil
		},
		declineFn: func(_ context.Context, _ repository.ClosePendingTransferParams) (repository.ClosePendingTransferResult, error) {
			return repository.ClosePendingTransferResult{LazyExpired: true}, nil
		},
		cancelFn: func(_ context.Context, _ repository.ClosePendingTransferParams) (repository.ClosePendingTransferResult, error) {
			return repository.ClosePendingTransferResult{LazyExpired: true}, nil
		},
	}
	cancelSvc, csErr := NewRegistryService(cancelStore, nil, notifier, "0.1.0")
	if csErr != nil {
		t.Fatalf("NewRegistryService(cancelSvc): %v", csErr)
	}
	tid := mustSvcUUID(t)
	act := domain.Actor{UserID: owner, Role: domain.RolePlayer}
	if _, accErr := cancelSvc.AcceptTransfer(ctx, AcceptTransferCommand{Actor: act, TransferID: tid}); !errors.Is(accErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected AcceptTransfer auto-cancel ErrFailedPrecondition, got %v", accErr)
	}
	if _, decErr := cancelSvc.DeclineTransfer(ctx, TransferActionCommand{Actor: act, TransferID: tid}); !errors.Is(decErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected DeclineTransfer lazy expiry ErrFailedPrecondition, got %v", decErr)
	}
	if _, canErr := cancelSvc.CancelTransfer(ctx, TransferActionCommand{Actor: act, TransferID: tid}); !errors.Is(canErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected CancelTransfer lazy expiry ErrFailedPrecondition, got %v", canErr)
	}

	// Cover ResolveOwnerLobbyGroups with matching SelectedCharacterId.
	seatExt := &mockGroupSeatExtension{lobbyGroups: []uuid.UUID{group1}}
	gc, gcErr := NewUserAdminGroupClient(seatExt)
	if gcErr != nil {
		t.Fatalf("NewUserAdminGroupClient: %v", gcErr)
	}
	seatClient, ok := gc.(GroupSeatClient)
	if !ok {
		t.Fatal("expected userAdminGroupClient to implement GroupSeatClient")
	}
	lobbyIDs, lErr := seatClient.ResolveOwnerLobbyGroups(ctx, domain.Actor{UserID: owner, Role: domain.RolePlayer}, owner)
	if lErr != nil || len(lobbyIDs) != 1 || lobbyIDs[0] != group1 {
		t.Fatalf("ResolveOwnerLobbyGroups unexpected: ids=%v err=%v", lobbyIDs, lErr)
	}

	// Cover GovernanceEventConsumer Start/Consume/Ack/Term/Nak/Shutdown lifecycle with telemetry runtime.
	rt, rtErr := telemetry.Init(
		ctx,
		telemetry.Config{
			Service:   sharedcfg.ServiceInfo{Name: "character-registry", Namespace: "character-sheet", Environment: sharedcfg.EnvironmentLocal},
			Telemetry: sharedcfg.TelemetryConfig{AdminPort: 9092, ShutdownTimeout: time.Second, TraceSampleRatio: 1.0, OTLPTLSMinVersion: "1.3"},
			Server:    sharedcfg.ServerConfig{Host: "127.0.0.1", HTTPPort: 8080, GRPCPort: 50051, AdminPort: 9092, ReadTimeout: time.Second, WriteTimeout: time.Second, IdleTimeout: time.Second, ShutdownTimeout: time.Second},
		},
		sharedcfg.NewBuildInfo("0.2.0", "test", "now"),
	)
	if rtErr != nil {
		t.Fatalf("telemetry.Init: %v", rtErr)
	}
	defer func() {
		if shutErr := rt.Shutdown(context.Background()); shutErr != nil {
			t.Errorf("telemetry shutdown: %v", shutErr)
		}
	}()

	cc := &mockConsumeCtx{closed: make(chan struct{})}
	js := &mockJS{stream: &mockJSStream{cons: &mockJSConsumer{cc: cc}}}
	govCons, err := NewGovernanceEventConsumer(js, st, notifier, svccfg.GovernanceConsumerConfig{
		StreamName:   "USERS_GOVERNANCE",
		ConsumerName: "char-reg-gov-unit",
		PollTimeout:  time.Second,
		BatchSize:    16,
	}, "0.2.0", slog.New(slog.DiscardHandler), rt)
	if err != nil {
		t.Fatalf("NewGovernanceEventConsumer: %v", err)
	}
	if sErr := govCons.Start(ctx); sErr != nil {
		t.Fatalf("govCons.Start: %v", sErr)
	}
	if dupErr := govCons.Start(ctx); !errors.Is(dupErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected duplicate Start ErrFailedPrecondition, got %v", dupErr)
	}

	okMsg := &mockJSMsg{data: wrap(subjectGroupArchived, &useradminv1.GroupArchivedEvent{GroupId: toProtoUUID(gid)})}
	cc.handler(okMsg)
	if !okMsg.acked {
		t.Fatal("expected Ack on valid group.archived message")
	}

	termMsg := &mockJSMsg{data: []byte("bad-protobuf")}
	cc.handler(termMsg)
	if !termMsg.termed {
		t.Fatal("expected Term on malformed protobuf message")
	}

	transientStore := &scriptStore{
		sealFn: func(_ context.Context, _ repository.SealGroupTransfersParams) (domain.SealGroupTransfersResult, error) {
			return domain.SealGroupTransfersResult{}, errors.New("transient pg connection reset")
		},
	}
	govCons.store = transientStore
	nakMsg := &mockJSMsg{data: wrap(subjectGroupArchived, &useradminv1.GroupArchivedEvent{GroupId: toProtoUUID(gid)})}
	cc.handler(nakMsg)
	if !nakMsg.naked {
		t.Fatal("expected Nak on transient error")
	}

	if shutErr := govCons.Shutdown(ctx); shutErr != nil || !cc.drained {
		t.Fatalf("expected clean governance consumer Shutdown, drained=%v err=%v", cc.drained, shutErr)
	}
}
