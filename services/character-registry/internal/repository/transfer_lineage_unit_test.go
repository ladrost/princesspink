// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
)

func TestTransferAndLineageRepoUnitHelpers(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	uninit := &RegistryRepo{}
	uid, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	now := time.Now().UTC()

	if _, uErr := uninit.GetCharacterLineageTree(ctx, GetCharacterLineageTreeParams{}); !errors.Is(uErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected uninit GetCharacterLineageTree ErrFailedPrecondition, got %v", uErr)
	}
	if _, uErr := uninit.ExpandLineageBranch(ctx, ExpandLineageBranchParams{}); !errors.Is(uErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected uninit ExpandLineageBranch ErrFailedPrecondition, got %v", uErr)
	}
	if _, uErr := uninit.GetGroupLineageTree(ctx, GetGroupLineageTreeParams{}); !errors.Is(uErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected uninit GetGroupLineageTree ErrFailedPrecondition, got %v", uErr)
	}
	if _, _, uErr := uninit.InitiateTransfer(ctx, InitiateTransferParams{}); !errors.Is(uErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected uninit InitiateTransfer ErrFailedPrecondition, got %v", uErr)
	}
	if _, uErr := uninit.AcceptTransfer(ctx, AcceptTransferParams{}); !errors.Is(uErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected uninit AcceptTransfer ErrFailedPrecondition, got %v", uErr)
	}
	if _, uErr := uninit.ProlongTransfer(ctx, ProlongTransferParams{}); !errors.Is(uErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected uninit ProlongTransfer ErrFailedPrecondition, got %v", uErr)
	}
	if _, uErr := uninit.DeclineTransfer(ctx, ClosePendingTransferParams{}); !errors.Is(uErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected uninit DeclineTransfer ErrFailedPrecondition, got %v", uErr)
	}
	if _, uErr := uninit.CancelTransfer(ctx, ClosePendingTransferParams{}); !errors.Is(uErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected uninit CancelTransfer ErrFailedPrecondition, got %v", uErr)
	}
	if _, uErr := uninit.RevertGroupTransfer(ctx, RevertGroupTransferParams{}); !errors.Is(uErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected uninit RevertGroupTransfer ErrFailedPrecondition, got %v", uErr)
	}
	if _, _, uErr := uninit.GetTransfer(ctx, uid, now, "0.1.0", nil); !errors.Is(uErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected uninit GetTransfer ErrFailedPrecondition, got %v", uErr)
	}
	if _, uErr := uninit.SealGroupTransfersIrreversible(ctx, SealGroupTransfersParams{GroupID: uid}); !errors.Is(uErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected uninit SealGroupTransfersIrreversible ErrFailedPrecondition, got %v", uErr)
	}
	if _, uErr := uninit.CancelPendingTransfersForUser(ctx, uid, "0.1.0", nil); !errors.Is(uErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected uninit CancelPendingTransfersForUser ErrFailedPrecondition, got %v", uErr)
	}
	if _, uErr := uninit.ExpireOverdueTransfers(ctx, now, 10, "0.1.0", nil); !errors.Is(uErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected uninit ExpireOverdueTransfers ErrFailedPrecondition, got %v", uErr)
	}

	// Test selectLineageRelatives depth lookahead, sibling inclusion, and budget cap.
	a1 := mustUnitUUID(t)
	a2 := mustUnitUUID(t)
	a3 := mustUnitUUID(t)
	d1 := mustUnitUUID(t)
	d2 := mustUnitUUID(t)
	s1 := mustUnitUUID(t)
	sel := selectLineageRelatives(
		[]depthHit{{id: a1, minDepth: 1}, {id: a2, minDepth: 2}, {id: a3, minDepth: 3}},
		[]depthHit{{id: d1, minDepth: 1}, {id: d2, minDepth: 3}},
		[]uuid.UUID{s1},
		2, 2, 3,
	)
	if !sel.hasMoreAncestors || !sel.hasMoreDescendants || len(sel.ordered) != 3 {
		t.Fatalf("unexpected selectLineageRelatives output: %+v", sel)
	}

	// Test buildTransferListFilter predicates.
	for _, scope := range []domain.TransferFilterScope{
		domain.TransferFilterInbox,
		domain.TransferFilterOutbox,
		domain.TransferFilterAllUser,
		"",
	} {
		clause, args, fErr := buildTransferListFilter(ListTransfersParams{
			Actor:       domain.Actor{UserID: uid},
			FilterScope: scope,
		})
		if fErr != nil || clause == "" || len(args) != 1 {
			t.Fatalf("buildTransferListFilter(%q) failed: clause=%q len=%d err=%v", scope, clause, len(args), fErr)
		}
	}
	if _, _, fErr := buildTransferListFilter(ListTransfersParams{FilterScope: domain.TransferFilterGroupGM}); !errors.Is(fErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument when GROUP_GM lacks group_id, got %v", fErr)
	}
	if _, _, fErr := buildTransferListFilter(ListTransfersParams{FilterScope: domain.TransferFilterGroupGM, GroupID: &uid}); fErr != nil {
		t.Fatalf("expected GROUP_GM filter valid with group_id, got %v", fErr)
	}
	if _, _, fErr := buildTransferListFilter(ListTransfersParams{FilterScope: "BOGUS"}); !errors.Is(fErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument on bogus filter scope, got %v", fErr)
	}

	// Test MarshalSeatSnapshotJSON payload.
	gid := mustUnitUUID(t)
	cid := mustUnitUUID(t)
	tid := mustUnitUUID(t)
	raw, jErr := MarshalSeatSnapshotJSON(gid, cid, uid, gid, tid, true, now)
	if jErr != nil {
		t.Fatalf("MarshalSeatSnapshotJSON: %v", jErr)
	}
	var parsed map[string]any
	if uErr := json.Unmarshal(raw, &parsed); uErr != nil || parsed["group_id"] != gid.String() {
		t.Fatalf("unexpected MarshalSeatSnapshotJSON output: %s err=%v", raw, uErr)
	}
}

func TestLineageAndTransferRepoWithStubDB(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	ring, gamKEK := testKeyRingAndKEKs(t)

	ownerID := mustUnitUUID(t)
	otherID := mustUnitUUID(t)
	gmID := mustUnitUUID(t)
	groupID := mustUnitUUID(t)
	focalID := mustUnitUUID(t)
	ancID := mustUnitUUID(t)
	childID := mustUnitUUID(t)
	coparentID := mustUnitUUID(t)
	xferID := mustUnitUUID(t)

	dob := time.Date(1970, 5, 1, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	expiresFuture := now.Add(5 * 24 * time.Hour)
	expiresPast := now.Add(-time.Hour)
	hVal, wVal := float32(170), float32(65)

	focalNameEnc := mustSealUnit(t, ring, crypto.ColumnAAD(schemaName, "characters", "name_enc", focalID.String()), []byte("Clara"))
	ancNameEnc := mustSealUnit(t, ring, crypto.ColumnAAD(schemaName, "characters", "name_enc", ancID.String()), []byte("Mother"))
	childNameEnc := mustSealUnit(t, ring, crypto.ColumnAAD(schemaName, "characters", "name_enc", childID.String()), []byte("Child"))
	coparentNameEnc := mustSealUnit(t, ring, crypto.ColumnAAD(schemaName, "characters", "name_enc", coparentID.String()), []byte("CoParent"))
	noteEnc := mustSealUnit(t, ring, crypto.ColumnAAD(schemaName, transferTableName, transferNoteCol, xferID.String()), []byte("Handing off"))
	revReasonEnc := mustSealUnit(t, ring, crypto.ColumnAAD(schemaName, transferTableName, transferRevertReasonCol, xferID.String()), []byte("GM undo"))

	var (
		xferStatus       = "PENDING"
		xferScope        = "IN_GROUP"
		xferProlongs     = int32(0)
		xferExpires      = expiresFuture
		xferReversible   = true
		xferIrrev        *time.Time
		xferCancelReason *string
		xferLatestID     = xferID
		xferOwner        = ownerID
		xferFrom         = ownerID
		xferTo           = otherID
		xferCompletedAt  = now
	)

	db := &stubDB{
		execFn: func(_ context.Context, _ string, _ ...any) (pgconn.CommandTag, error) {
			return pgconn.NewCommandTag("UPDATE 1"), nil
		},
		queryRowFn: func(_ context.Context, sql string, args ...any) pgx.Row {
			switch {
			case strings.Contains(sql, "FROM character_registry.characters") && len(args) > 0:
				var cid uuid.UUID
				if u, ok := args[0].(uuid.UUID); ok {
					cid = u
				}
				name := focalNameEnc
				own := &xferOwner
				if cid == ancID || cid == coparentID {
					own = &otherID
					name = ancNameEnc
				}
				return stubRow{vals: []any{
					cid, own, &groupID, "SYSTEM_SEED", name,
					"FEMALE", "A+", "ALIVE", "LIVE_SIMULATING",
					nil, nil, &dob, nil, nil, &hVal, &wVal,
				}}
			case strings.Contains(sql, "FROM character_registry.character_transfers t"):
				return stubRow{vals: []any{
					xferID, focalID, focalNameEnc, "GIFT", xferScope, &groupID,
					xferFrom, xferTo, xferFrom, xferStatus, xferCancelReason,
					&now, (*time.Time)(nil), xferProlongs, (*time.Time)(nil), xferExpires, &xferCompletedAt,
					xferReversible, xferIrrev, (*uuid.UUID)(nil), (*time.Time)(nil), revReasonEnc, noteEnc, "0.2.0", now,
				}}
			case strings.Contains(sql, "UPDATE character_registry.characters") && strings.Contains(sql, "RETURNING OLD.owner_user_id"):
				return stubRow{vals: []any{&xferFrom, &xferTo}}
			case strings.Contains(sql, "ORDER BY completed_at DESC"):
				return stubRow{vals: []any{xferLatestID}}
			case strings.Contains(sql, "SELECT EXISTS") && strings.Contains(sql, "character_transfers"):
				return stubRow{vals: []any{false}}
			case strings.Contains(sql, "SELECT EXISTS") && strings.Contains(sql, "group_character_participations"):
				return stubRow{vals: []any{true}}
			case strings.Contains(sql, "SELECT COUNT(*)::int") && strings.Contains(sql, "character_transfers"):
				return stubRow{vals: []any{1}}
			default:
				return stubRow{err: pgx.ErrNoRows}
			}
		},
		queryFn: func(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
			switch {
			case strings.Contains(sql, "WITH RECURSIVE anc"):
				return &stubRows{data: [][]any{{ancID, 1}}}, nil
			case strings.Contains(sql, "WITH RECURSIVE desc_tree"):
				return &stubRows{data: [][]any{{childID, 1}}}, nil
			case strings.Contains(sql, "cp1.child_character_id = $1"):
				return &stubRows{}, nil
			case strings.Contains(sql, "SELECT DISTINCT cp.parent_character_id"):
				return &stubRows{data: [][]any{{coparentID}}}, nil
			case strings.Contains(sql, "SELECT child_character_id, parent_character_id"):
				return &stubRows{data: [][]any{{childID, coparentID}}}, nil
			case strings.Contains(sql, "SELECT c.id, p.gestation_cohort_id"):
				return &stubRows{data: [][]any{{childID, nil}}}, nil
			case strings.Contains(sql, "SELECT DISTINCT c.id") && strings.Contains(sql, "group_character_participations"):
				return &stubRows{data: [][]any{{focalID}}}, nil
			case strings.Contains(sql, "SELECT c.id") && strings.Contains(sql, "NOT EXISTS"):
				return &stubRows{data: [][]any{{focalID}}}, nil
			case strings.Contains(sql, "WITH RECURSIVE up_lineage"):
				return &stubRows{data: [][]any{{focalID, int32(2)}, {childID, int32(3)}}}, nil
			case strings.Contains(sql, "FROM character_registry.characters c") && strings.Contains(sql, "ANY($1)"):
				return &stubRows{data: [][]any{
					{focalID, &ownerID, &groupID, focalNameEnc, "FEMALE", "A+", "ALIVE", "LIVE_SIMULATING", &dob, nil, nil, true},
					{ancID, &otherID, nil, ancNameEnc, "FEMALE", "O+", "ALIVE", "LIVE_SIMULATING", &dob, nil, nil, false},
					{childID, &ownerID, &groupID, childNameEnc, "FEMALE", "A+", "ALIVE", "LIVE_SIMULATING", &dob, nil, nil, true},
					{coparentID, &otherID, nil, coparentNameEnc, "MALE", "B+", "ALIVE", "LIVE_SIMULATING", &dob, nil, nil, false},
				}}, nil
			case strings.Contains(sql, "SELECT cp.parent_character_id, COUNT(*)::int"):
				return &stubRows{data: [][]any{{focalID, int32(1)}}}, nil
			case strings.Contains(sql, "SELECT cp.parent_character_id, cp.child_character_id, cp.parent_role"):
				return &stubRows{data: [][]any{
					{ancID, focalID, "MOTHER", false},
					{focalID, childID, "MOTHER", false},
					{coparentID, childID, "FATHER", false},
				}}, nil
			case strings.Contains(sql, "FROM character_registry.group_character_participations"):
				return &stubRows{data: [][]any{{mustUnitUUID(t), groupID, focalID, "PLAYER_CHARACTER", "LIVE_PRIMARY", ownerID, dob, nil, "ACTIVE", now}}}, nil
			case strings.Contains(sql, "UPDATE character_registry.character_transfers") && strings.Contains(sql, "RETURNING"):
				return &stubRows{data: [][]any{{xferID, focalID, &groupID, "GIFT", xferScope, xferFrom, xferTo, xferFrom, xferExpires, now}}}, nil
			case strings.Contains(sql, "FROM character_registry.character_transfers t"):
				return &stubRows{data: [][]any{{
					xferID, focalID, focalNameEnc, "GIFT", xferScope, &groupID,
					xferFrom, xferTo, xferFrom, xferStatus, xferCancelReason,
					&now, (*time.Time)(nil), xferProlongs, (*time.Time)(nil), xferExpires, &xferCompletedAt,
					xferReversible, xferIrrev, (*uuid.UUID)(nil), (*time.Time)(nil), revReasonEnc, noteEnc, "0.2.0", now,
				}}}, nil
			default:
				return &stubRows{}, nil
			}
		},
	}

	repo, err := newRegistryRepo(db, ring, gamKEK)
	if err != nil {
		t.Fatalf("newRegistryRepo: %v", err)
	}

	// Lineage methods.
	tree, err := repo.GetCharacterLineageTree(ctx, GetCharacterLineageTreeParams{
		ViewerUserID: ownerID, FocalCharacterID: focalID, AncestorDepth: 4, DescendantDepth: 4,
		IncludeSiblings: true, MaxNodes: 50, DiscoveryMode: domain.DiscoveryModeRealisticFog,
	})
	if err != nil || len(tree.Nodes) != 3 || len(tree.Edges) != 3 {
		t.Fatalf("GetCharacterLineageTree unexpected: %+v err=%v", tree, err)
	}
	if _, permErr := repo.GetCharacterLineageTree(ctx, GetCharacterLineageTreeParams{
		ViewerUserID: otherID, FocalCharacterID: focalID, AncestorDepth: 2, DescendantDepth: 2, MaxNodes: 10,
	}); !errors.Is(permErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected non-owner focal ErrPermissionDenied, got %v", permErr)
	}

	if exp, expErr := repo.ExpandLineageBranch(ctx, ExpandLineageBranchParams{
		ViewerUserID: ownerID, FocalCharacterID: focalID, AnchorCharacterID: focalID,
		Direction: domain.LineageDirectionDescendants, AdditionalDepth: 2, MaxNodes: 50, DiscoveryMode: domain.DiscoveryModeRealisticFog,
	}); expErr != nil || len(exp.Nodes) == 0 {
		t.Fatalf("ExpandLineageBranch unexpected: %+v err=%v", exp, expErr)
	}

	if grpTree, gErr := repo.GetGroupLineageTree(ctx, GetGroupLineageTreeParams{
		ViewerUserID: gmID, GroupID: groupID, MaxDepth: 4, MaxNodes: 50,
	}); gErr != nil || len(grpTree.Nodes) == 0 {
		t.Fatalf("GetGroupLineageTree(group-wide) unexpected: %+v err=%v", grpTree, gErr)
	}
	if grpFocal, gfErr := repo.GetGroupLineageTree(ctx, GetGroupLineageTreeParams{
		ViewerUserID: gmID, GroupID: groupID, FocalCharacterID: &focalID, MaxDepth: 4, MaxNodes: 50,
	}); gfErr != nil || len(grpFocal.Nodes) == 0 {
		t.Fatalf("GetGroupLineageTree(focal) unexpected: %+v err=%v", grpFocal, gfErr)
	}

	if children, _, _, chErr := repo.ListCharacterChildren(ctx, ListCharacterChildrenParams{
		ViewerUserID: ownerID, ParentCharacterID: focalID, DiscoveryMode: domain.DiscoveryModeRealisticFog, PageSize: 10,
	}); chErr != nil || len(children) != 1 || children[0].Coparent == nil || children[0].Coparent.Redacted == nil {
		t.Fatalf("ListCharacterChildren unexpected: %+v err=%v", children, chErr)
	}
	if roots, _, _, rtErr := repo.ListPlayerLineageRoots(ctx, ownerID, "", 10); rtErr != nil || len(roots) != 1 {
		t.Fatalf("ListPlayerLineageRoots unexpected: %+v err=%v", roots, rtErr)
	}

	// Transfer methods (Initiate, Prolong x1 + limit error, Lazy expired Accept, Accept completed, Revert + LIFO, Decline, Cancel, Get, List, Seal, UserCancel, Sweep).
	created, _, initErr := repo.InitiateTransfer(ctx, InitiateTransferParams{
		Actor: domain.Actor{UserID: ownerID, Role: domain.RolePlayer}, CharacterID: focalID,
		TransferType: domain.TransferTypeGift, CounterpartyUserID: otherID, Note: "Warm gift",
		Now: now, MaxPendingRequestsPerUser: 10, PostDeclineCooldown: time.Hour, ServiceVersion: "0.2.0",
		ResolveGroupContext: func(_ context.Context, _ domain.CharacterIdentity, _ []domain.GroupParticipation) (TransferGroupContext, error) {
			return TransferGroupContext{Scope: domain.TransferScopeInGroup, GroupID: &groupID}, nil
		},
		InitiatedEventBuilder: func(tr domain.CharacterTransfer) (*domain.OutboxEvent, error) {
			return &domain.OutboxEvent{Subject: "character.transfer.initiated", Payload: []byte(tr.ID.String())}, nil
		},
	})
	if initErr != nil || created.Status != domain.TransferStatusPending {
		t.Fatalf("InitiateTransfer failed: %+v err=%v", created, initErr)
	}

	prolRes, prolErr := repo.ProlongTransfer(ctx, ProlongTransferParams{
		Actor: domain.Actor{UserID: ownerID, Role: domain.RolePlayer}, TransferID: xferID, Now: now, ServiceVersion: "0.2.0",
		ProlongedEventBuilder: func(tr domain.CharacterTransfer) (*domain.OutboxEvent, error) {
			return &domain.OutboxEvent{Subject: "character.transfer.prolonged", Payload: []byte(tr.ID.String())}, nil
		},
	})
	if prolErr != nil || prolRes.Transfer.ProlongationCount != 1 {
		t.Fatalf("ProlongTransfer failed: %+v err=%v", prolRes, prolErr)
	}

	xferProlongs = 3
	if _, p4Err := repo.ProlongTransfer(ctx, ProlongTransferParams{
		Actor: domain.Actor{UserID: ownerID}, TransferID: xferID, Now: now, ServiceVersion: "0.2.0",
	}); !errors.Is(p4Err, domain.ErrFailedPrecondition) {
		t.Fatalf("expected 4th prolongation ErrFailedPrecondition, got %v", p4Err)
	}
	xferProlongs = 0

	// Lazy expiry during GetTransfer / AcceptTransfer.
	xferExpires = expiresPast
	gotExp, lazyExp, gExpErr := repo.GetTransfer(ctx, xferID, now, "0.2.0", nil)
	if gExpErr != nil || !lazyExp || gotExp.Status != domain.TransferStatusExpired {
		t.Fatalf("GetTransfer lazy expiry failed: %+v lazy=%v err=%v", gotExp, lazyExp, gExpErr)
	}
	accExp, accExpErr := repo.AcceptTransfer(ctx, AcceptTransferParams{
		Actor: domain.Actor{UserID: otherID}, TransferID: xferID, Now: now, ServiceVersion: "0.2.0",
	})
	if accExpErr != nil || !accExp.LazyExpired {
		t.Fatalf("AcceptTransfer lazy expiry failed: %+v err=%v", accExp, accExpErr)
	}

	// Happy path AcceptTransfer -> COMPLETED -> RevertGroupTransfer.
	xferExpires = expiresFuture
	accDone, accDoneErr := repo.AcceptTransfer(ctx, AcceptTransferParams{
		Actor: domain.Actor{UserID: otherID}, TransferID: xferID, Now: now, ServiceVersion: "0.2.0",
		SyncGroupSeat: func(_ context.Context, tr domain.CharacterTransfer) ([]byte, error) {
			return MarshalSeatSnapshotJSON(*tr.GroupID, tr.CharacterID, tr.FromUserID, tr.ToUserID, tr.ID, false, now)
		},
		CompletedEventBuilder: func(tr domain.CharacterTransfer) (*domain.OutboxEvent, error) {
			return &domain.OutboxEvent{Subject: "character.transfer.completed", Payload: []byte(tr.ID.String())}, nil
		},
	})
	if accDoneErr != nil || accDone.Transfer.Status != domain.TransferStatusCompleted {
		t.Fatalf("AcceptTransfer failed: %+v err=%v", accDone, accDoneErr)
	}

	if _, decErr := repo.DeclineTransfer(ctx, ClosePendingTransferParams{
		Actor: domain.Actor{UserID: otherID}, TransferID: xferID, Now: now, ServiceVersion: "0.2.0",
	}); decErr != nil {
		t.Fatalf("DeclineTransfer failed: %v", decErr)
	}
	if _, canErr := repo.CancelTransfer(ctx, ClosePendingTransferParams{
		Actor: domain.Actor{UserID: ownerID}, TransferID: xferID, Now: now, ServiceVersion: "0.2.0",
	}); canErr != nil {
		t.Fatalf("CancelTransfer failed: %v", canErr)
	}

	// RevertGroupTransfer LIFO check + valid revert.
	xferStatus = "COMPLETED"
	xferOwner = otherID
	xferLatestID = mustUnitUUID(t)
	if _, lifoErr := repo.RevertGroupTransfer(ctx, RevertGroupTransferParams{
		Actor: domain.Actor{UserID: gmID}, GroupID: groupID, TransferID: xferID, ReversionReason: "Order check", Now: now, ServiceVersion: "0.2.0",
	}); !errors.Is(lifoErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expected LIFO mismatch ErrFailedPrecondition, got %v", lifoErr)
	}
	xferLatestID = xferID
	if rev, revErr := repo.RevertGroupTransfer(ctx, RevertGroupTransferParams{
		Actor: domain.Actor{UserID: gmID}, GroupID: groupID, TransferID: xferID, ReversionReason: "GM undo", Now: now, ServiceVersion: "0.2.0",
		RevertedEventBuilder: func(tr domain.CharacterTransfer) (*domain.OutboxEvent, error) {
			return &domain.OutboxEvent{Subject: "character.transfer.reverted", Payload: []byte(tr.ID.String())}, nil
		},
	}); revErr != nil || rev.Status != domain.TransferStatusReverted {
		t.Fatalf("RevertGroupTransfer failed: %+v err=%v", rev, revErr)
	}

	// ListTransfers, SealGroupTransfersIrreversible, CancelPendingTransfersForUser, ExpireOverdueTransfers.
	if listRes, lstErr := repo.ListTransfers(ctx, ListTransfersParams{
		Actor: domain.Actor{UserID: ownerID}, FilterScope: domain.TransferFilterAllUser, Now: now, PageSize: 10, ServiceVersion: "0.2.0",
	}); lstErr != nil || len(listRes.Transfers) != 1 {
		t.Fatalf("ListTransfers unexpected: %+v err=%v", listRes, lstErr)
	}
	if sealRes, slErr := repo.SealGroupTransfersIrreversible(ctx, SealGroupTransfersParams{
		GroupID: groupID, ArchivedAt: now, ServiceVersion: "0.2.0",
		CancelledEventBuilder: func(tr domain.CharacterTransfer) (*domain.OutboxEvent, error) {
			return &domain.OutboxEvent{Subject: "character.transfer.cancelled", Payload: []byte(tr.ID.String())}, nil
		},
		SealedEventBuilder: func(gid uuid.UUID, _, _ int32, _ time.Time) (*domain.OutboxEvent, error) {
			return &domain.OutboxEvent{Subject: "character.transfer.sealed_irreversible", Payload: []byte(gid.String())}, nil
		},
	}); slErr != nil || sealRes.SealedTransferCount != 1 || sealRes.CancelledPendingCount != 1 {
		t.Fatalf("SealGroupTransfersIrreversible unexpected: %+v err=%v", sealRes, slErr)
	}
	if cnt, cuErr := repo.CancelPendingTransfersForUser(ctx, ownerID, "0.2.0", nil); cuErr != nil || cnt != 1 {
		t.Fatalf("CancelPendingTransfersForUser unexpected: cnt=%d err=%v", cnt, cuErr)
	}
	if expCnt, swErr := repo.ExpireOverdueTransfers(ctx, now, 10, "0.2.0", nil); swErr != nil || expCnt != 1 {
		t.Fatalf("ExpireOverdueTransfers unexpected: expCnt=%d err=%v", expCnt, swErr)
	}
}
