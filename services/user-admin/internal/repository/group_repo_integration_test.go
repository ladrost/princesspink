// SPDX-License-Identifier: BSD-3-Clause

//go:build integration

package repository_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
)

func TestGroupRepositoryAndServicePostgres19Integration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	env := startPG19IntegrationEnv(ctx, t)
	appPool := env.appPool
	auditStore := env.auditStore
	outboxStore := env.outboxStore
	userRepo := env.userRepo
	erasureKeyRepo := env.erasureKeyRepo
	sessionRepo := env.sessionRepo
	bidx := env.bidx
	erasureMgr := env.erasureKeyMgr
	pwHasher := env.pwHasher

	groupRepo, err := repository.NewGroupRepository(appPool, env.keyRing)
	if err != nil {
		t.Fatalf("NewGroupRepository: %v", err)
	}

	seedPGUser := func(email, display string, role domain.Role) uuid.UserID {
		t.Helper()
		uid, uErr := uuid.NewUserID()
		if uErr != nil {
			t.Fatalf("NewUserID: %v", uErr)
		}
		norm, normErr := domain.NormalizeAndValidateEmail(email)
		if normErr != nil {
			t.Fatalf("NormalizeAndValidateEmail: %v", normErr)
		}
		bidxRes, bErr := bidx.ComputeUserEmail(norm)
		if bErr != nil {
			t.Fatalf("ComputeUserEmail: %v", bErr)
		}
		pwEnc, pErr := pwHasher.HashPassword(ctx, uid, "Pg19StrongPass!2026")
		if pErr != nil {
			t.Fatalf("HashPassword: %v", pErr)
		}
		keyRec, kErr := erasureMgr.GenerateWrappedUserKey(uid)
		if kErr != nil {
			t.Fatalf("GenerateWrappedUserKey: %v", kErr)
		}
		emailEnc, emErr := erasureMgr.SealUserPIIWithRecord(ctx, keyRec, uacrypto.PIIColumnUserEmail, uid.UUID(), []byte(norm))
		if emErr != nil {
			t.Fatalf("SealUserPII email: %v", emErr)
		}
		dispEnc, dnErr := erasureMgr.SealUserPIIWithRecord(ctx, keyRec, uacrypto.PIIColumnUserDisplayName, uid.UUID(), []byte(display))
		if dnErr != nil {
			t.Fatalf("SealUserPII display_name: %v", dnErr)
		}
		now := time.Now().UTC()
		if txErr := repository.WithTx(ctx, appPool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
			if cErr := userRepo.CreateUser(txCtx, tx, repository.StoredUser{
				ID:              uid,
				EmailEnc:        emailEnc,
				EmailBidx:       bidxRes.Digest[:],
				BidxKeyVersion:  1,
				DisplayNameEnc:  dispEnc,
				Role:            role,
				Status:          domain.AccountStatusActive,
				PasswordHashEnc: pwEnc,
				EmailVerifiedAt: &now,
				CreatedAt:       now,
				UpdatedAt:       now,
			}); cErr != nil {
				return cErr
			}
			return erasureKeyRepo.Create(txCtx, tx, keyRec)
		}); txErr != nil {
			t.Fatalf("seedPGUser(%s): %v", email, txErr)
		}
		return uid
	}

	gm1ID := seedPGUser("pg-gm1@example.org", "PG Game Master 1", domain.RoleGameMaster)
	gm2ID := seedPGUser("pg-gm2@example.org", "PG Game Master 2", domain.RoleGameMaster)
	p1ID := seedPGUser("pg-p1@example.org", "PG Player 1", domain.RolePlayer)
	p2ID := seedPGUser("pg-p2@example.org", "PG Player 2", domain.RolePlayer)
	p3ID := seedPGUser("pg-p3@example.org", "PG Player 3", domain.RolePlayer)
	adminID := seedPGUser("pg-admin@example.org", "PG System Admin", domain.RoleSystemAdmin)
	sciID := seedPGUser("pg-sci@example.org", "PG Scientist", domain.RoleScientist)

	txRunner := repository.NewPoolTransactor(appPool)
	foundation, err := service.NewFoundation(txRunner, auditStore, outboxStore)
	if err != nil {
		t.Fatalf("NewFoundation: %v", err)
	}
	groupSvc, err := service.NewGroupService(service.GroupServiceDeps{
		Config: svccfg.Config{
			AuthPolicy: svccfg.AuthPolicyConfig{
				GroupInvitationTTL: 24 * time.Hour,
			},
		},
		ServiceVersion: "0.1.0-pg19-test",
		ReadDB:         appPool,
		Transactor:     foundation.Transactor(),
		Users:          userRepo,
		Sessions:       sessionRepo,
		Groups:         groupRepo,
		Audit:          auditStore,
		Outbox:         outboxStore,
	})
	if err != nil {
		t.Fatalf("NewGroupService: %v", err)
	}

	gm1Actor := service.Actor{UserID: gm1ID, Role: domain.RoleGameMaster}
	p1Actor := service.Actor{UserID: p1ID, Role: domain.RolePlayer}
	p2Actor := service.Actor{UserID: p2ID, Role: domain.RolePlayer}
	p3Actor := service.Actor{UserID: p3ID, Role: domain.RolePlayer}

	// 1. Create Group with Tier 2 name_enc and Tier 3 _ppenc gm_private_notes; inspect raw PostgreSQL storage.
	privateGMNotes := "Confidential GM dynasty arc 1920"
	groupName := "PG19 Encrypted Lineage"
	created, err := groupSvc.CreateGroup(ctx, service.CreateGroupInput{
		Actor: gm1Actor,
		Name:  groupName,
		SimulationConfigOverrides: map[string]any{
			"tick_rate_sim_years_per_24h": 2.0,
			"gm_private_notes":            privateGMNotes,
		},
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	groupID := created.Group.ID

	var rawNameEnc []byte
	var rawCfgText string
	var queryableDiscovery string
	if scanErr := appPool.QueryRow(
		ctx,
		`SELECT name_enc, simulation_config::text, simulation_config->>'discovery_mode' FROM user_admin.groups WHERE id = $1`,
		groupID,
	).Scan(&rawNameEnc, &rawCfgText, &queryableDiscovery); scanErr != nil {
		t.Fatalf("inspect raw groups row: %v", scanErr)
	}
	if bytes.Contains(rawNameEnc, []byte(groupName)) {
		t.Fatal("groups.name_enc contains plaintext group name on disk")
	}
	if strings.Contains(rawCfgText, privateGMNotes) || !strings.Contains(rawCfgText, `"_ppenc"`) {
		t.Fatalf("groups.simulation_config failed Tier 3 _ppenc sealing: %s", rawCfgText)
	}
	if queryableDiscovery != "REALISTIC_FOG" {
		t.Fatalf("queryable JSONB discovery_mode = %q, want REALISTIC_FOG", queryableDiscovery)
	}

	// 2. Verify PostgreSQL trigger directly rejects SYSTEM_ADMIN and SCIENTIST membership inserts.
	for _, blocked := range []struct {
		uid     uuid.UserID
		wantErr error
	}{
		{uid: adminID, wantErr: domain.ErrSystemAdminRoleImmutable},
		{uid: sciID, wantErr: domain.ErrInvalidArgument},
	} {
		memID, idErr := uuid.NewV7()
		if idErr != nil {
			t.Fatalf("NewV7: %v", idErr)
		}
		_, mErr := groupRepo.CreateMembership(ctx, appPool, domain.GroupMembership{
			ID:         memID,
			GroupID:    groupID,
			UserID:     blocked.uid,
			MemberRole: domain.GroupMemberRolePlayer,
		})
		if !errors.Is(mErr, blocked.wantErr) {
			t.Fatalf("PG trigger for blocked user %s: err = %v, want %v", blocked.uid, mErr, blocked.wantErr)
		}
	}

	// 3. Admit p1, p2, p3 via invitations, then race all 3 Players concurrently on PostgreSQL UNIQUE (group_id, selected_character_id).
	for _, actor := range []service.Actor{p1Actor, p2Actor, p3Actor} {
		uid := actor.UserID
		inv, invErr := groupSvc.CreateInvitation(ctx, service.CreateInvitationInput{
			Actor:         gm1Actor,
			GroupID:       groupID,
			InviteeUserID: &uid,
		})
		if invErr != nil {
			t.Fatalf("CreateInvitation: %v", invErr)
		}
		if _, accErr := groupSvc.AcceptInvitation(ctx, service.AcceptInvitationInput{
			Actor:       actor,
			InviteToken: inv.InviteToken,
		}); accErr != nil {
			t.Fatalf("AcceptInvitation: %v", accErr)
		}
	}

	contestedChar, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID: %v", err)
	}
	raceActors := []service.Actor{p1Actor, p2Actor, p3Actor}
	startGate := make(chan struct{})
	raceErrs := make([]error, len(raceActors))
	var wg sync.WaitGroup
	for i, actor := range raceActors {
		wg.Add(1)
		go func(idx int, a service.Actor) {
			defer wg.Done()
			<-startGate
			_, selErr := groupSvc.SelectGroupCharacter(ctx, service.SelectGroupCharacterInput{
				Actor:       a,
				GroupID:     groupID,
				CharacterID: contestedChar,
			})
			raceErrs[idx] = selErr
		}(i, actor)
	}
	close(startGate)
	wg.Wait()

	var winners, conflicts int
	for _, rErr := range raceErrs {
		switch {
		case rErr == nil:
			winners++
		case errors.Is(rErr, domain.ErrConflict):
			conflicts++
		default:
			t.Fatalf("unexpected PG concurrent SelectGroupCharacter error: %v", rErr)
		}
	}
	if winners != 1 || conflicts != 2 {
		t.Fatalf("PG concurrent seat uniqueness: winners=%d conflicts=%d, want 1 and 2", winners, conflicts)
	}

	// Give the remaining two players unique characters so StartGroup succeeds.
	for i, actor := range raceActors {
		if raceErrs[i] == nil {
			continue
		}
		cid, idErr := uuid.NewCharacterID()
		if idErr != nil {
			t.Fatalf("NewCharacterID: %v", idErr)
		}
		if _, selErr := groupSvc.SelectGroupCharacter(ctx, service.SelectGroupCharacterInput{
			Actor:       actor,
			GroupID:     groupID,
			CharacterID: cid,
		}); selErr != nil {
			t.Fatalf("SelectGroupCharacter player %d: %v", i, selErr)
		}
	}

	startDate := domain.SimDate{Year: 1920, Month: 6, Day: 15}
	if _, stErr := groupSvc.StartGroup(ctx, service.StartGroupInput{
		Actor:        gm1Actor,
		GroupID:      groupID,
		SimStartDate: &startDate,
	}); stErr != nil {
		t.Fatalf("StartGroup: %v", stErr)
	}

	// 4. Test reusable PostgreSQL 19 RETURNING OLD, NEW governance primitives (PauseActiveGroupsForGM, ReassignPausedGroupGM, ArchivePausedGroup).
	gLobby, err := groupSvc.CreateGroup(ctx, service.CreateGroupInput{
		Actor: gm1Actor,
		Name:  "Unstarted Lobby Group",
	})
	if err != nil {
		t.Fatalf("CreateGroup lobby: %v", err)
	}
	gActive2, err := groupSvc.CreateGroup(ctx, service.CreateGroupInput{
		Actor: gm1Actor,
		Name:  "Second Active Group",
	})
	if err != nil {
		t.Fatalf("CreateGroup active2: %v", err)
	}
	if _, stErr := groupSvc.StartGroup(ctx, service.StartGroupInput{
		Actor:        gm1Actor,
		GroupID:      gActive2.Group.ID,
		SimStartDate: &startDate,
	}); stErr != nil {
		t.Fatalf("StartGroup active2: %v", stErr)
	}

	// Archiving an unstarted LOBBY group with NULL sim_start_date must satisfy chk_groups_start_date_required_after_lobby.
	if _, archErr := groupSvc.ArchiveGroup(ctx, service.ArchiveGroupInput{
		Actor:   gm1Actor,
		GroupID: gLobby.Group.ID,
		Reason:  "Canceled before launch",
	}); archErr != nil {
		t.Fatalf("ArchiveGroup LOBBY NULL sim_start_date: %v", archErr)
	}

	// PauseActiveGroupsForGM pauses BOTH ACTIVE groups (groupID and gActive2.Group.ID).
	now := time.Now().UTC()
	var paused []repository.GroupTransition
	if txErr := repository.WithTx(ctx, appPool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		var pErr error
		paused, pErr = groupRepo.PauseActiveGroupsForGM(txCtx, tx, gm1ID, now)
		return pErr
	}); txErr != nil {
		t.Fatalf("PauseActiveGroupsForGM: %v", txErr)
	}
	if len(paused) != 2 {
		t.Fatalf("paused groups = %d, want 2", len(paused))
	}
	for _, tr := range paused {
		if tr.Old.Status != domain.GroupStatusActive || tr.New.Status != domain.GroupStatusPausedNoGM {
			t.Fatalf("PauseActiveGroupsForGM RETURNING OLD/NEW mismatch: old=%s new=%s", tr.Old.Status, tr.New.Status)
		}
	}

	// ReassignPausedGroupGM restores groupID to ACTIVE under gm2ID.
	var reassigned repository.GroupTransition
	if txErr := repository.WithTx(ctx, appPool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		var rErr error
		reassigned, rErr = groupRepo.ReassignPausedGroupGM(txCtx, tx, groupID, gm2ID, now)
		return rErr
	}); txErr != nil {
		t.Fatalf("ReassignPausedGroupGM: %v", txErr)
	}
	if reassigned.Old.GameMasterID != gm1ID || reassigned.New.GameMasterID != gm2ID ||
		reassigned.Old.Status != domain.GroupStatusPausedNoGM || reassigned.New.Status != domain.GroupStatusActive {
		t.Fatalf("ReassignPausedGroupGM RETURNING OLD/NEW mismatch: %+v", reassigned)
	}

	// ArchivePausedGroup archives gActive2 from PAUSED_NO_GM -> ARCHIVED.
	var archPaused repository.GroupTransition
	if txErr := repository.WithTx(ctx, appPool, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		var aErr error
		archPaused, aErr = groupRepo.ArchivePausedGroup(txCtx, tx, gActive2.Group.ID, now)
		return aErr
	}); txErr != nil {
		t.Fatalf("ArchivePausedGroup: %v", txErr)
	}
	if archPaused.Old.Status != domain.GroupStatusPausedNoGM || archPaused.New.Status != domain.GroupStatusArchived {
		t.Fatalf("ArchivePausedGroup RETURNING OLD/NEW mismatch: %+v", archPaused)
	}

	// 5. Verify encrypted outbox rows in PostgreSQL decrypt cleanly to valid EventEnvelopes via RelayBatch.
	subjects := make(map[string]int)
	if _, relayErr := outboxStore.RelayBatch(ctx, 50, func(_ context.Context, ev domain.OutboxEvent) error {
		subjects[ev.Subject]++
		var env commonv1.EventEnvelope
		if unErr := proto.Unmarshal(ev.Payload, &env); unErr != nil {
			return unErr
		}
		return nil
	}); relayErr != nil {
		t.Fatalf("outbox RelayBatch: %v", relayErr)
	}
	for _, want := range []string{
		service.SubjectGroupCreated,
		service.SubjectGroupMemberJoined,
		service.SubjectGroupCharacterSelected,
		service.SubjectGroupStarted,
		service.SubjectGroupArchived,
	} {
		if subjects[want] == 0 {
			t.Fatalf("PG outbox missing subject %q (got=%v)", want, subjects)
		}
	}
}
