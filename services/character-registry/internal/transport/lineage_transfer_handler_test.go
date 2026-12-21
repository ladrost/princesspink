// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/character-registry/internal/config"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/repository"
	"github.com/ladrost/princesspink/services/character-registry/internal/service"
)

type lineageRedactionStore struct {
	fakeRegistryStore
	relID uuid.UUID
}

func (l *lineageRedactionStore) GetCharacterLineageTree(_ context.Context, p repository.GetCharacterLineageTreeParams) (domain.LineageTreeResult, error) {
	dob := domain.SimDate{Year: 1990, Month: 6, Day: 15}
	return domain.LineageTreeResult{
		FocalNode: domain.OwnedLineageNode{
			ID:                   p.FocalCharacterID,
			Name:                 "Clara",
			DateOfBirth:          &dob,
			Gender:               domain.GenderFemale,
			BloodType:            domain.BloodTypeAPos,
			LifecycleState:       domain.LifecycleAlive,
			LifeSimulationStatus: domain.LifeSimulationStatusLiveSimulating,
			SheetPath:            "/sheets/" + p.FocalCharacterID.String(),
		},
		Nodes: []domain.LineageNode{
			{
				Redacted: &domain.RedactedLineageNode{
					ID:          l.relID,
					Name:        "ExternalCoParent",
					DateOfBirth: &dob,
				},
			},
		},
		Edges: []domain.LineageEdge{
			{ParentID: l.relID, ChildID: p.FocalCharacterID, Role: domain.ParentRoleFather},
		},
	}, nil
}

func (l *lineageRedactionStore) ListCharacterChildren(_ context.Context, _ repository.ListCharacterChildrenParams) ([]domain.ChildWithCoparent, string, bool, error) {
	dob := domain.SimDate{Year: 2015, Month: 3, Day: 10}
	childID := mustTestTransferID()
	return []domain.ChildWithCoparent{
		{
			Child: domain.LineageNode{Redacted: &domain.RedactedLineageNode{ID: childID, Name: "Kid", DateOfBirth: &dob}},
			Coparent: &domain.LineageNode{
				Redacted: &domain.RedactedLineageNode{ID: l.relID, Name: "ExternalCoParent", DateOfBirth: &dob},
			},
		},
	}, "", false, nil
}

func TestLineageHandlersAndWireRedaction(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	userID := mustTestUUID(t)
	gmID := mustTestUUID(t)
	charID := mustTestUUID(t)
	relID := mustTestUUID(t)
	groupID := mustTestUUID(t)

	store := &lineageRedactionStore{relID: relID}
	store.input = domain.StateReconstructionInput{Identity: domain.CharacterIdentity{ID: charID}}
	svc, err := service.NewRegistryService(store, nil, nil, "0.1.0")
	if err != nil {
		t.Fatalf("NewRegistryService: %v", err)
	}
	lh, err := newLineageHandler(svc)
	if err != nil {
		t.Fatalf("newLineageHandler: %v", err)
	}

	playerActor := &commonv1.ActorContext{UserId: toProtoUUID(userID), Role: commonv1.Role_ROLE_PLAYER}
	gmActor := &commonv1.ActorContext{UserId: toProtoUUID(gmID), Role: commonv1.Role_ROLE_GAME_MASTER}

	treeResp, err := lh.GetCharacterLineageTree(ctx, &characterv1.GetCharacterLineageTreeRequest{
		Actor:            playerActor,
		FocalCharacterId: toProtoUUID(charID),
		IncludeSiblings:  true,
	})
	if err != nil {
		t.Fatalf("GetCharacterLineageTree: %v", err)
	}
	if len(treeResp.GetNodes()) != 1 || treeResp.GetNodes()[0].GetOwned() != nil || treeResp.GetNodes()[0].GetRedacted() == nil {
		t.Fatalf("expected strictly RedactedLineageNode on non-owned relative, got %+v", treeResp.GetNodes())
	}

	// Verify serialized Protobuf wire bytes inside RedactedLineageNode contain ONLY tags 1, 2, 3.
	wire, err := proto.Marshal(treeResp.GetNodes()[0].GetRedacted())
	if err != nil {
		t.Fatalf("proto.Marshal RedactedLineageNode: %v", err)
	}
	for len(wire) > 0 {
		num, wtype, n := protowire.ConsumeTag(wire)
		if n < 0 {
			t.Fatalf("invalid wire tag: %v", protowire.ParseError(n))
		}
		if num < 1 || num > 3 {
			t.Fatalf("unexpected non-3-field proto tag %d in RedactedLineageNode", num)
		}
		wire = wire[n:]
		m := protowire.ConsumeFieldValue(num, wtype, wire)
		if m < 0 {
			t.Fatalf("invalid wire field %d: %v", num, protowire.ParseError(m))
		}
		wire = wire[m:]
	}

	if _, gErr := lh.GetGroupLineageTree(ctx, &characterv1.GetGroupLineageTreeRequest{Actor: gmActor, GroupId: toProtoUUID(groupID)}); gErr != nil {
		t.Fatalf("GetGroupLineageTree: %v", gErr)
	}
	if _, eErr := lh.ExpandLineageBranch(ctx, &characterv1.ExpandLineageBranchRequest{
		Actor:             playerActor,
		FocalCharacterId:  toProtoUUID(charID),
		AnchorCharacterId: toProtoUUID(charID),
		Direction:         characterv1.LineageBranchDirection_LINEAGE_BRANCH_DIRECTION_ANCESTORS,
	}); eErr != nil {
		t.Fatalf("ExpandLineageBranch: %v", eErr)
	}
	childResp, err := lh.ListCharacterChildren(ctx, &characterv1.ListCharacterChildrenRequest{
		Actor:             playerActor,
		ParentCharacterId: toProtoUUID(charID),
	})
	if err != nil || len(childResp.GetChildren()) != 1 {
		t.Fatalf("ListCharacterChildren: %+v err=%v", childResp, err)
	}
	rootsResp, err := lh.ListPlayerLineageRoots(ctx, &characterv1.ListPlayerLineageRootsRequest{Actor: playerActor})
	if err != nil || len(rootsResp.GetRoots()) != 1 {
		t.Fatalf("ListPlayerLineageRoots: %+v err=%v", rootsResp, err)
	}

	// Negative validation checks.
	if _, err := lh.GetCharacterLineageTree(ctx, nil); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument on nil request, got %v", err)
	}
	if _, err := lh.ExpandLineageBranch(ctx, &characterv1.ExpandLineageBranchRequest{
		Actor:             playerActor,
		FocalCharacterId:  toProtoUUID(charID),
		AnchorCharacterId: toProtoUUID(charID),
		Direction:         characterv1.LineageBranchDirection_LINEAGE_BRANCH_DIRECTION_UNSPECIFIED,
	}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument on unspecified direction, got %v", err)
	}
}

func TestTransferHandlersSealAndGRPCRegistration(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	ownerID := mustTestUUID(t)
	recipientID := mustTestUUID(t)
	gmID := mustTestUUID(t)
	charID := mustTestUUID(t)
	groupID := mustTestUUID(t)
	transferID := mustTestUUID(t)

	store := &fakeRegistryStore{input: domain.StateReconstructionInput{Identity: domain.CharacterIdentity{ID: ownerID}}}
	svc, err := service.NewRegistryService(store, nil, nil, "0.1.0")
	if err != nil {
		t.Fatalf("NewRegistryService: %v", err)
	}
	rh, err := newRegistryHandler(svc)
	if err != nil {
		t.Fatalf("newRegistryHandler: %v", err)
	}
	th, err := newTransferHandler(svc)
	if err != nil {
		t.Fatalf("newTransferHandler: %v", err)
	}

	ownerActor := &commonv1.ActorContext{UserId: toProtoUUID(ownerID), Role: commonv1.Role_ROLE_PLAYER}
	recipientActor := &commonv1.ActorContext{UserId: toProtoUUID(recipientID), Role: commonv1.Role_ROLE_PLAYER}
	gmActor := &commonv1.ActorContext{UserId: toProtoUUID(gmID), Role: commonv1.Role_ROLE_GAME_MASTER}

	if _, iErr := th.InitiateTransfer(ctx, &characterv1.InitiateTransferRequest{
		Actor:              ownerActor,
		CharacterId:        toProtoUUID(charID),
		TransferType:       characterv1.TransferType_TRANSFER_TYPE_GIFT,
		CounterpartyUserId: toProtoUUID(recipientID),
		Note:               "Campaign shift",
	}); iErr != nil {
		t.Fatalf("InitiateTransfer: %v", iErr)
	}
	if _, aErr := th.AcceptTransfer(ctx, &characterv1.AcceptTransferRequest{
		Actor:                 recipientActor,
		TransferId:            toProtoUUID(transferID),
		ExpectedTransferScope: characterv1.TransferScope_TRANSFER_SCOPE_OUTSIDE_GROUP,
	}); aErr != nil {
		t.Fatalf("AcceptTransfer: %v", aErr)
	}
	if _, pErr := th.ProlongTransfer(ctx, &characterv1.ProlongTransferRequest{
		Actor:      ownerActor,
		TransferId: toProtoUUID(transferID),
	}); pErr != nil {
		t.Fatalf("ProlongTransfer: %v", pErr)
	}
	if _, dErr := th.DeclineTransfer(ctx, &characterv1.DeclineTransferRequest{
		Actor:      recipientActor,
		TransferId: toProtoUUID(transferID),
	}); dErr != nil {
		t.Fatalf("DeclineTransfer: %v", dErr)
	}
	if _, cErr := th.CancelTransfer(ctx, &characterv1.CancelTransferRequest{
		Actor:      ownerActor,
		TransferId: toProtoUUID(transferID),
	}); cErr != nil {
		t.Fatalf("CancelTransfer: %v", cErr)
	}
	if _, rvErr := th.RevertGroupTransfer(ctx, &characterv1.RevertGroupTransferRequest{
		Actor:           gmActor,
		GroupId:         toProtoUUID(groupID),
		TransferId:      toProtoUUID(transferID),
		ReversionReason: "Disputed handoff",
	}); rvErr != nil {
		t.Fatalf("RevertGroupTransfer: %v", rvErr)
	}
	if _, gtErr := th.GetTransfer(ctx, &characterv1.GetTransferRequest{
		Actor:      ownerActor,
		TransferId: toProtoUUID(transferID),
	}); gtErr != nil {
		t.Fatalf("GetTransfer: %v", gtErr)
	}
	if _, ltErr := th.ListTransfers(ctx, &characterv1.ListTransfersRequest{
		Actor:        ownerActor,
		FilterScope:  characterv1.TransferFilterScope_TRANSFER_FILTER_SCOPE_INBOX,
		StatusFilter: characterv1.TransferStatus_TRANSFER_STATUS_PENDING,
	}); ltErr != nil {
		t.Fatalf("ListTransfers: %v", ltErr)
	}

	sealResp, err := rh.SealGroupTransfersIrreversible(ctx, &characterv1.SealGroupTransfersIrreversibleRequest{
		GroupId:    toProtoUUID(groupID),
		ArchivedAt: timestamppb.New(time.Now().UTC()),
	})
	if err != nil || sealResp.GetSealedTransferCount() != 2 || sealResp.GetCancelledPendingCount() != 1 {
		t.Fatalf("SealGroupTransfersIrreversible: %+v err=%v", sealResp, err)
	}

	// Verify NewGRPCServer constructs and registers all three services cleanly in local mode.
	cfg := svccfg.Config{
		Service: sharedcfg.ServiceInfo{Name: "character-registry", Namespace: "character-sheet", Environment: sharedcfg.EnvironmentLocal},
		Server:  sharedcfg.ServerConfig{Host: "127.0.0.1", HTTPPort: 8080, GRPCPort: 0, AdminPort: 9090, ReadTimeout: time.Second, WriteTimeout: time.Second, IdleTimeout: time.Second, ShutdownTimeout: time.Second},
	}
	grpcSrv, err := NewGRPCServer(cfg, sharedcfg.NewBuildInfo("0.1.0", "test", "now"), svc, nil, nil)
	if err != nil {
		t.Fatalf("NewGRPCServer: %v", err)
	}
	grpcSrv.MarkNotServing()
	if shutErr := grpcSrv.Shutdown(ctx); shutErr != nil {
		t.Fatalf("grpcSrv.Shutdown: %v", shutErr)
	}

	// Cover negative validation & enum error branches in handlers and converters.
	lh, err := newLineageHandler(svc)
	if err != nil {
		t.Fatalf("newLineageHandler: %v", err)
	}
	for _, fn := range []func() error{
		func() error { _, e := th.InitiateTransfer(ctx, nil); return e },
		func() error { _, e := th.AcceptTransfer(ctx, nil); return e },
		func() error { _, e := th.ProlongTransfer(ctx, nil); return e },
		func() error { _, e := th.DeclineTransfer(ctx, nil); return e },
		func() error { _, e := th.CancelTransfer(ctx, nil); return e },
		func() error { _, e := th.RevertGroupTransfer(ctx, nil); return e },
		func() error { _, e := th.GetTransfer(ctx, nil); return e },
		func() error { _, e := th.ListTransfers(ctx, nil); return e },
		func() error { _, e := rh.SealGroupTransfersIrreversible(ctx, nil); return e },
		func() error { _, e := lh.GetGroupLineageTree(ctx, nil); return e },
		func() error { _, e := lh.ListCharacterChildren(ctx, nil); return e },
		func() error { _, e := lh.ListPlayerLineageRoots(ctx, nil); return e },
	} {
		if callErr := fn(); status.Code(callErr) != codes.InvalidArgument {
			t.Fatalf("expected InvalidArgument on nil request, got %v", callErr)
		}
	}

	if _, e := fromProtoTransferType(characterv1.TransferType_TRANSFER_TYPE_UNSPECIFIED); e == nil {
		t.Fatal("expected unspecified transfer type error")
	}
	if _, e := fromProtoOptionalTransferScope(characterv1.TransferScope(99)); e == nil {
		t.Fatal("expected unknown transfer scope error")
	}
	if _, e := fromProtoTransferFilterScope(characterv1.TransferFilterScope(99)); e == nil {
		t.Fatal("expected unknown transfer filter scope error")
	}
	if _, e := fromProtoOptionalTransferStatus(characterv1.TransferStatus(99)); e == nil {
		t.Fatal("expected unknown transfer status error")
	}
	for _, st := range []domain.TransferStatus{
		domain.TransferStatusPending, domain.TransferStatusCompleted, domain.TransferStatusReverted,
		domain.TransferStatusDeclined, domain.TransferStatusCancelled, domain.TransferStatusExpired, "BAD",
	} {
		_ = toProtoTransferStatusEnum(st)
	}
	for _, cr := range []domain.TransferCancellationReason{
		domain.TransferCancelInitiatorWithdrawn, domain.TransferCancelGroupEnded,
		domain.TransferCancelContextChanged, domain.TransferCancelUserInactive,
		domain.TransferCancelGMReversalSuperseded, "BAD",
	} {
		_ = toProtoTransferCancellationReasonEnum(cr)
	}
	_ = toProtoParentRole(domain.ParentRoleMother)
	_ = toProtoParentRole(domain.ParentRoleFather)
	_ = toProtoParentRole("BAD")
}
