// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

func TestGovernanceRepositoryUnit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ring, _, _ := newTestSchemaRingAndKEK(t)

	adminID := mustTestUserID(t)
	gmID := mustTestUserID(t)
	playerID := mustTestUserID(t)
	reqID := mustTestUUID(t)
	banID := mustTestUUID(t)

	var reasonEnc []byte
	var decisionEnc []byte

	govDB := newScriptedDB(
		sqlRule{contains: []string{"INSERT INTO user_admin.system_state"}, row: []any{fixedTestNow, adminID.String(), "0.1.1", "local", nil, nil}},
		sqlRule{contains: []string{"UPDATE user_admin.system_state"}, row: []any{fixedTestNow, adminID.String(), "local", nil, nil, fixedTestNow, adminID.String(), "0.1.1", "local", fixedTestNow, gmID.String()}},
		sqlRule{contains: []string{"FROM user_admin.system_state"}, row: []any{fixedTestNow, adminID.String(), "0.1.1", "local", fixedTestNow, gmID.String()}},
		sqlRule{
			contains: []string{"INSERT INTO user_admin.gm_promotion_requests"},
			row:      []any{reqID.String(), playerID.String(), gmID.String(), "PENDING", []byte("note"), nil, nil, fixedTestNow.Add(24 * time.Hour), fixedTestNow},
		},
		sqlRule{
			contains: []string{"UPDATE user_admin.gm_promotion_requests", "WHERE id = $1", "RETURNING"},
			fn: func(_ string, args []any) ([]any, [][]any, pgconn.CommandTag, error) {
				decisionEnc = mustArg[[]byte](args, 3)
				return []any{"PENDING", nil, reqID.String(), playerID.String(), gmID.String(), "APPROVED", []byte("note"), decisionEnc, fixedTestNow, fixedTestNow.Add(24 * time.Hour), fixedTestNow}, nil, pgconn.CommandTag{}, nil
			},
		},
		sqlRule{
			contains: []string{"UPDATE user_admin.gm_promotion_requests", "RETURNING"},
			fn: func(string, []any) ([]any, [][]any, pgconn.CommandTag, error) {
				return nil, [][]any{{"PENDING", nil, reqID.String(), playerID.String(), gmID.String(), domain.GmPromotionStatusCancelled.String(), []byte("note"), decisionEnc, fixedTestNow, fixedTestNow.Add(24 * time.Hour), fixedTestNow}}, pgconn.CommandTag{}, nil
			},
		},
		sqlRule{
			contains: []string{"FROM user_admin.gm_promotion_requests", "ORDER BY id DESC"},
			fn: func(string, []any) ([]any, [][]any, pgconn.CommandTag, error) {
				return nil, [][]any{
					{reqID.String(), playerID.String(), gmID.String(), "APPROVED", []byte("note"), decisionEnc, fixedTestNow, fixedTestNow.Add(24 * time.Hour), fixedTestNow},
					{reqID.String(), playerID.String(), gmID.String(), "APPROVED", []byte("note"), decisionEnc, fixedTestNow, fixedTestNow.Add(24 * time.Hour), fixedTestNow},
				}, pgconn.CommandTag{}, nil
			},
		},
		sqlRule{
			contains: []string{"FROM user_admin.gm_promotion_requests"},
			fn: func(string, []any) ([]any, [][]any, pgconn.CommandTag, error) {
				return []any{reqID.String(), playerID.String(), gmID.String(), "PENDING", []byte("note"), decisionEnc, nil, fixedTestNow.Add(24 * time.Hour), fixedTestNow}, nil, pgconn.CommandTag{}, nil
			},
		},
		sqlRule{
			contains: []string{"SELECT EXISTS", "FROM user_admin.user_bans"},
			row:      []any{true},
		},
		sqlRule{
			contains: []string{"INSERT INTO user_admin.user_bans"},
			fn: func(_ string, args []any) ([]any, [][]any, pgconn.CommandTag, error) {
				reasonEnc = mustArg[[]byte](args, 4)
				return []any{banID.String(), playerID.String(), adminID.String(), "PLAYER", reasonEnc, fixedTestNow, nil, nil, nil, nil}, nil, pgconn.CommandTag{}, nil
			},
		},
		sqlRule{
			contains: []string{"SELECT id", "FROM user_admin.user_bans"},
			row:      []any{banID.String()},
		},
		sqlRule{
			contains: []string{"UPDATE user_admin.user_bans", "RETURNING"},
			fn: func(_ string, args []any) ([]any, [][]any, pgconn.CommandTag, error) {
				liftEnc := mustArg[[]byte](args, 3)
				return []any{nil, nil, banID.String(), playerID.String(), adminID.String(), "PLAYER", reasonEnc, fixedTestNow, nil, fixedTestNow, adminID.String(), liftEnc}, nil, pgconn.CommandTag{}, nil
			},
		},
	)

	govRepo, err := newGovernanceRepository(govDB, ring)
	if err != nil {
		t.Fatalf("newGovernanceRepository: %v", err)
	}

	if _, ce := govRepo.CreateSystemState(ctx, nil, domain.SystemState{
		BootstrapCompletedAt: fixedTestNow, InitialSystemAdminID: adminID, BootstrapServiceVersion: "0.1.1", Environment: "local",
	}); ce != nil {
		t.Fatalf("CreateSystemState: %v", ce)
	}
	if _, ne := govRepo.RecordInitialGMNomination(ctx, nil, gmID, fixedTestNow); ne != nil {
		t.Fatalf("RecordInitialGMNomination: %v", ne)
	}
	if _, ge := govRepo.GetSystemState(ctx, nil); ge != nil {
		t.Fatalf("GetSystemState: %v", ge)
	}
	if _, ge := govRepo.GetSystemStateForUpdate(ctx, nil); ge != nil {
		t.Fatalf("GetSystemStateForUpdate: %v", ge)
	}

	if _, creErr := govRepo.CreateGmPromotionRequest(ctx, nil, StoredGmPromotionRequest{
		ID: reqID, RequesterUserID: playerID, TargetGMUserID: gmID, Status: domain.GmPromotionStatusPending, RequestNoteEnc: []byte("note"), ExpiresAt: fixedTestNow.Add(24 * time.Hour),
	}); creErr != nil {
		t.Fatalf("CreateGmPromotionRequest: %v", creErr)
	}
	if _, resErr := govRepo.ResolveGmPromotionRequest(ctx, nil, reqID, domain.GmPromotionStatusPending, domain.GmPromotionStatusApproved, "Strong GM track record", fixedTestNow); resErr != nil {
		t.Fatalf("ResolveGmPromotionRequest: %v", resErr)
	}
	if _, ge := govRepo.GetGmPromotionRequestByIDForUpdate(ctx, nil, reqID); ge != nil {
		t.Fatalf("GetGmPromotionRequestByIDForUpdate: %v", ge)
	}
	if _, ce := govRepo.CancelPendingPromotionsForRequester(ctx, nil, playerID, fixedTestNow); ce != nil {
		t.Fatalf("CancelPendingPromotionsForRequester: %v", ce)
	}
	if _, ce := govRepo.CancelPendingPromotionsForTargetGM(ctx, nil, gmID, fixedTestNow); ce != nil {
		t.Fatalf("CancelPendingPromotionsForTargetGM: %v", ce)
	}
	if _, ee := govRepo.ExpireStalePendingPromotionsForRequester(ctx, nil, playerID, fixedTestNow); ee != nil {
		t.Fatalf("ExpireStalePendingPromotionsForRequester: %v", ee)
	}
	stFilter := domain.GmPromotionStatusApproved
	if recs, _, hasMore, le := govRepo.ListGmPromotionRequests(ctx, nil, GmPromotionListFilter{
		ActorUserID: playerID, IncludeIncoming: true, StatusFilter: &stFilter, PageSize: 1,
	}); le != nil || len(recs) != 1 || !hasMore {
		t.Fatalf("ListGmPromotionRequests = (%d, %v, %v)", len(recs), hasMore, le)
	}
	if _, se := govRepo.ScrubPromotionNotesForUser(ctx, nil, playerID); se != nil {
		t.Fatalf("ScrubPromotionNotesForUser: %v", se)
	}
	if _, se := govRepo.ScrubExpiredTerminalPromotionNotes(ctx, nil, fixedTestNow, 25); se != nil {
		t.Fatalf("ScrubExpiredTerminalPromotionNotes: %v", se)
	}

	if hasBan, be := govRepo.HasActiveBanForUserForUpdate(ctx, nil, playerID); be != nil || !hasBan {
		t.Fatalf("HasActiveBanForUserForUpdate = (%v, %v)", hasBan, be)
	}
	if _, ce := govRepo.CreateUserBan(ctx, nil, domain.UserBan{
		ID: banID, UserID: playerID, BannedByAdminID: adminID, PriorRole: domain.RolePlayer, Reason: "Abuse report confirmed", BannedAt: fixedTestNow,
	}); ce != nil {
		t.Fatalf("CreateUserBan: %v", ce)
	}
	if _, le := govRepo.LiftActiveUserBan(ctx, nil, playerID, adminID, "Appeal accepted", fixedTestNow); le != nil {
		t.Fatalf("LiftActiveUserBan: %v", le)
	}
	if ok, se := govRepo.SetActiveBanRetentionExpiry(ctx, nil, playerID, fixedTestNow.Add(24*time.Hour)); se != nil || !ok {
		t.Fatalf("SetActiveBanRetentionExpiry = (%v, %v)", ok, se)
	}
	if _, se := govRepo.ScrubExpiredBanHolds(ctx, nil, fixedTestNow, 20); se != nil {
		t.Fatalf("ScrubExpiredBanHolds: %v", se)
	}
}

func TestGroupRepositoryUnit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ring, _, _ := newTestSchemaRingAndKEK(t)

	gid := mustTestGroupID(t)
	gmID := mustTestUserID(t)
	newGMID := mustTestUserID(t)
	playerID := mustTestUserID(t)
	player2ID := mustTestUserID(t)
	memID := mustTestUUID(t)
	mem2ID := mustTestUUID(t)
	invID := mustTestUUID(t)
	charID, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID: %v", err)
	}

	nameEnc, err := ring.Seal(ctx, crypto.ColumnAAD(schemaName, groupsTableName, groupsNameCol, gid.String()), []byte("Chronicle North"))
	if err != nil {
		t.Fatalf("Seal group name: %v", err)
	}
	var sealedCfg []byte
	simPG := pgtype.Date{Time: time.Date(1925, 6, 1, 0, 0, 0, 0, time.UTC), Valid: true}
	charPG := charID.PgUUID()
	digest := testSHA384Digest("inv")

	groupDB := newScriptedDB(
		sqlRule{contains: []string{"SELECT COUNT(*)"}, row: []any{int64(3)}},
		sqlRule{
			contains: []string{"INSERT INTO user_admin.groups"},
			fn: func(_ string, args []any) ([]any, [][]any, pgconn.CommandTag, error) {
				sealedCfg = mustArg[[]byte](args, 5)
				return []any{gid, mustArg[[]byte](args, 1), gmID, "LOBBY", simPG, sealedCfg, fixedTestNow, fixedTestNow}, nil, pgconn.CommandTag{}, nil
			},
		},
		sqlRule{
			contains: []string{"UPDATE user_admin.groups", "RETURNING"},
			fn: func(string, []any) ([]any, [][]any, pgconn.CommandTag, error) {
				row := []any{gmID, "LOBBY", simPG, gid, nameEnc, gmID, "ACTIVE", simPG, sealedCfg, fixedTestNow, fixedTestNow}
				return row, [][]any{row}, pgconn.CommandTag{}, nil
			},
		},
		sqlRule{
			contains: []string{"FROM user_admin.groups", "ORDER BY g.id DESC"},
			fn: func(string, []any) ([]any, [][]any, pgconn.CommandTag, error) {
				row := []any{gid, nameEnc, gmID, "ACTIVE", simPG, sealedCfg, fixedTestNow, fixedTestNow}
				return nil, [][]any{row, row}, pgconn.CommandTag{}, nil
			},
		},
		sqlRule{
			contains: []string{"FROM user_admin.groups"},
			fn: func(string, []any) ([]any, [][]any, pgconn.CommandTag, error) {
				return []any{gid, nameEnc, gmID, "ACTIVE", simPG, sealedCfg, fixedTestNow, fixedTestNow}, nil, pgconn.CommandTag{}, nil
			},
		},
		sqlRule{
			contains: []string{"INSERT INTO user_admin.group_memberships"},
			row:      []any{memID, gid, playerID, "PLAYER", charPG, fixedTestNow, fixedTestNow, nil},
		},
		sqlRule{
			contains: []string{"SELECT user_id", "FROM user_admin.group_memberships"},
			row:      []any{playerID},
		},
		sqlRule{
			contains: []string{"UPDATE user_admin.group_memberships", "RETURNING"},
			row:      []any{memID, gid, playerID, "PLAYER", charPG, fixedTestNow, nil, memID, gid, player2ID, "PLAYER", charPG, fixedTestNow, fixedTestNow, nil},
		},
		sqlRule{
			contains: []string{"FROM user_admin.group_memberships", "ORDER BY user_id ASC"},
			rows: [][]any{
				{memID, gid, playerID, "PLAYER", charPG, fixedTestNow, fixedTestNow, nil},
				{mem2ID, gid, player2ID, "PLAYER", pgtype.UUID{}, nil, fixedTestNow, nil},
			},
		},
		sqlRule{
			contains: []string{"FROM user_admin.group_memberships", "ORDER BY"},
			rows: [][]any{
				{memID, gid, playerID, "PLAYER", charPG, fixedTestNow, fixedTestNow, nil},
				{mem2ID, gid, player2ID, "PLAYER", pgtype.UUID{}, nil, fixedTestNow, nil},
			},
		},
		sqlRule{
			contains: []string{"FROM user_admin.group_memberships"},
			row:      []any{memID, gid, playerID, "PLAYER", charPG, fixedTestNow, fixedTestNow, nil},
		},
		sqlRule{
			contains: []string{"user_admin.group_invitations"},
			row:      []any{invID, gid, gmID, pgtype.UUID{}, "PENDING", fixedTestNow.Add(24 * time.Hour), fixedTestNow},
		},
	)

	grpRepo, err := newGroupRepository(groupDB, ring)
	if err != nil {
		t.Fatalf("newGroupRepository: %v", err)
	}
	simCfg := domain.DefaultSimulationConfig()
	simCfg.GMPrivateNotes = "Keep secret campaign outline encrypted"
	createdGrp, err := grpRepo.CreateGroup(ctx, nil, domain.Group{
		ID: gid, Name: "Chronicle North", GameMasterID: gmID, Status: domain.GroupStatusLobby, SimulationConfig: simCfg,
	})
	if err != nil || createdGrp.SimulationConfig.GMPrivateNotes != "Keep secret campaign outline encrypted" {
		t.Fatalf("CreateGroup = (%+v, %v)", createdGrp, err)
	}
	if _, ge := grpRepo.GetGroupByID(ctx, nil, gid); ge != nil {
		t.Fatalf("GetGroupByID: %v", ge)
	}
	if _, ge := grpRepo.GetGroupByIDForUpdate(ctx, nil, gid); ge != nil {
		t.Fatalf("GetGroupByIDForUpdate: %v", ge)
	}
	if cnt, ce := grpRepo.CountActiveGroups(ctx, nil); ce != nil || cnt != 3 {
		t.Fatalf("CountActiveGroups = (%d, %v)", cnt, ce)
	}
	if grps, _, hasMore, le := grpRepo.ListGroupsForUser(ctx, nil, gmID, nil, nil, 1); le != nil || len(grps) != 1 || !hasMore {
		t.Fatalf("ListGroupsForUser = (%d, %v, %v)", len(grps), hasMore, le)
	}

	simDate := domain.SimDate{Year: 1925, Month: 6, Day: 1}
	if _, ue := grpRepo.UpdateGroupConfig(ctx, nil, gid, "Chronicle North Revised", &simDate, simCfg, fixedTestNow); ue != nil {
		t.Fatalf("UpdateGroupConfig: %v", ue)
	}
	if _, se := grpRepo.StartGroup(ctx, nil, gid, simDate, fixedTestNow); se != nil {
		t.Fatalf("StartGroup: %v", se)
	}
	if _, pe := grpRepo.PauseActiveGroupsForGM(ctx, nil, gmID, fixedTestNow); pe != nil {
		t.Fatalf("PauseActiveGroupsForGM: %v", pe)
	}
	if _, re := grpRepo.ReassignPausedGroupGM(ctx, nil, gid, newGMID, fixedTestNow); re != nil {
		t.Fatalf("ReassignPausedGroupGM: %v", re)
	}
	if _, ae := grpRepo.ArchiveGroup(ctx, nil, gid, fixedTestNow); ae != nil {
		t.Fatalf("ArchiveGroup: %v", ae)
	}
	if _, ae := grpRepo.ArchivePausedGroup(ctx, nil, gid, fixedTestNow); ae != nil {
		t.Fatalf("ArchivePausedGroup: %v", ae)
	}

	if _, ce := grpRepo.CreateMembership(ctx, nil, domain.GroupMembership{
		ID: memID, GroupID: gid, UserID: playerID, MemberRole: domain.GroupMemberRolePlayer, SelectedCharacterID: &charID, JoinedAt: fixedTestNow,
	}); ce != nil {
		t.Fatalf("CreateMembership: %v", ce)
	}
	if _, ge := grpRepo.GetActiveMembership(ctx, nil, gid, playerID); ge != nil {
		t.Fatalf("GetActiveMembership: %v", ge)
	}
	if _, ge := grpRepo.GetActiveMembershipForUpdate(ctx, nil, gid, playerID); ge != nil {
		t.Fatalf("GetActiveMembershipForUpdate: %v", ge)
	}
	if mems, _, hasMore, le := grpRepo.ListActiveMembers(ctx, nil, gid, nil, 1); le != nil || len(mems) != 1 || !hasMore {
		t.Fatalf("ListActiveMembers = (%d, %v, %v)", len(mems), hasMore, le)
	}
	if mems, le := grpRepo.ListAllActiveMembersForUpdate(ctx, nil, gid); le != nil || len(mems) != 2 {
		t.Fatalf("ListAllActiveMembersForUpdate = (%d, %v)", len(mems), le)
	}
	if _, se := grpRepo.SelectCharacter(ctx, nil, gid, playerID, charID, true, fixedTestNow); se != nil {
		t.Fatalf("SelectCharacter: %v", se)
	}
	if _, le := grpRepo.LockPlayerCharacterSelections(ctx, nil, gid, fixedTestNow); le != nil {
		t.Fatalf("LockPlayerCharacterSelections: %v", le)
	}
	if trs, te := grpRepo.TransferCharacterSeat(ctx, nil, gid, charID, playerID, player2ID, true, fixedTestNow); te != nil || len(trs) != 2 {
		t.Fatalf("TransferCharacterSeat = (%d, %v)", len(trs), te)
	}
	if _, re := grpRepo.RemoveMembership(ctx, nil, gid, playerID, fixedTestNow); re != nil {
		t.Fatalf("RemoveMembership: %v", re)
	}

	if _, ce := grpRepo.CreateInvitation(ctx, nil, domain.GroupInvitation{
		ID: invID, GroupID: gid, InvitedByUserID: gmID, Status: domain.InvitationStatusPending, ExpiresAt: fixedTestNow.Add(24 * time.Hour),
	}, digest); ce != nil {
		t.Fatalf("CreateInvitation: %v", ce)
	}
	if _, ce := grpRepo.ConsumeInvitationByTokenHash(ctx, nil, digest, player2ID, fixedTestNow); ce != nil {
		t.Fatalf("ConsumeInvitationByTokenHash: %v", ce)
	}
	if _, ce := grpRepo.CancelPendingInvitationsForUser(ctx, nil, playerID); ce != nil {
		t.Fatalf("CancelPendingInvitationsForUser: %v", ce)
	}
	if _, re := grpRepo.RevokePendingInvitationsForGroup(ctx, nil, gid); re != nil {
		t.Fatalf("RevokePendingInvitationsForGroup: %v", re)
	}
	if _, ee := grpRepo.ExpireStalePendingInvitations(ctx, nil, fixedTestNow, 25); ee != nil {
		t.Fatalf("ExpireStalePendingInvitations: %v", ee)
	}
}

func TestGdprRepositoryUnit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ring, _, _ := newTestSchemaRingAndKEK(t)

	uid := mustTestUserID(t)
	adminID := mustTestUserID(t)
	reqID := mustTestUUID(t)
	artID := mustTestUUID(t)
	memID := mustTestUUID(t)
	gid := mustTestGroupID(t)
	banID := mustTestUUID(t)
	audID := mustTestUUID(t)
	digest := testSHA384Digest("art")

	groupNameEnc, err := ring.Seal(ctx, crypto.ColumnAAD(schemaName, groupsTableName, groupsNameCol, gid.String()), []byte("Alpha Group"))
	if err != nil {
		t.Fatalf("Seal group name: %v", err)
	}
	banReasonEnc, err := ring.Seal(ctx, crypto.ColumnAAD(schemaName, userBansTableName, userBansReasonCol, banID.String()), []byte("Ban reason"))
	if err != nil {
		t.Fatalf("Seal ban reason: %v", err)
	}
	audMetaEnc, err := ring.Seal(ctx, crypto.ColumnAAD(schemaName, auditTableName, "metadata_enc", audID.String()), []byte(`{"reason_code":"OK"}`))
	if err != nil {
		t.Fatalf("Seal audit meta: %v", err)
	}

	var resReasonEnc []byte
	reqRow := func() []any {
		return []any{
			reqID.String(), uid.String(), string(domain.GdprRequestTypeErasure), string(domain.GdprRequestStatusGracePeriod),
			"ART_17", []byte("stmt"), resReasonEnc, nil, uid.String(), adminID.String(),
			fixedTestNow, fixedTestNow.Add(30 * 24 * time.Hour), nil, fixedTestNow, nil, fixedTestNow,
		}
	}
	artRow := []any{
		artID.String(), reqID.String(), uid.String(), "JSON", "v1", []byte(`["user-admin"]`),
		[]byte("payload"), testSHA384Hex("payload"), int64(128), fixedTestNow, fixedTestNow.Add(72 * time.Hour), nil, nil,
	}
	ackRow := []any{reqID.String(), "website-service", string(domain.GdprRecipientAckStatusAcknowledged), "0.1.0", fixedTestNow, fixedTestNow}

	gdprDB := newScriptedDB(
		sqlRule{contains: []string{"SELECT EXISTS", "FROM user_admin.gdpr_requests"}, row: []any{true}},
		sqlRule{contains: []string{"due_erasures"}, row: []any{int64(1), int64(2), int64(3), int64(4), int64(5), int64(6), int64(7)}},
		sqlRule{contains: []string{"SELECT COUNT(*)"}, row: []any{int64(4)}},
		sqlRule{contains: []string{"INSERT INTO user_admin.gdpr_requests"}, fn: func(_ string, args []any) ([]any, [][]any, pgconn.CommandTag, error) {
			resReasonEnc = mustArg[[]byte](args, 6)
			return reqRow(), nil, pgconn.CommandTag{}, nil
		}},
		sqlRule{contains: []string{"UPDATE user_admin.gdpr_requests", "RETURNING"}, fn: func(_ string, args []any) ([]any, [][]any, pgconn.CommandTag, error) {
			if len(args) > 3 {
				if b, ok := args[3].([]byte); ok {
					resReasonEnc = b
				}
			}
			return reqRow(), nil, pgconn.CommandTag{}, nil
		}},
		sqlRule{contains: []string{"SELECT id", "FROM user_admin.gdpr_requests"}, rows: [][]any{{reqID.String()}}},
		sqlRule{contains: []string{"SELECT request_type, status, COUNT(*)"}, rows: [][]any{{"ACCESS_EXPORT", "COMPLETED", int64(3)}}},
		sqlRule{contains: []string{"FROM user_admin.gdpr_requests", "ORDER BY id DESC"}, fn: func(string, []any) ([]any, [][]any, pgconn.CommandTag, error) {
			return nil, [][]any{reqRow(), reqRow()}, pgconn.CommandTag{}, nil
		}},
		sqlRule{contains: []string{"FROM user_admin.gdpr_requests", "ORDER BY requested_at ASC"}, fn: func(string, []any) ([]any, [][]any, pgconn.CommandTag, error) {
			return nil, [][]any{reqRow()}, pgconn.CommandTag{}, nil
		}},
		sqlRule{contains: []string{"FROM user_admin.gdpr_requests"}, fn: func(string, []any) ([]any, [][]any, pgconn.CommandTag, error) {
			return reqRow(), nil, pgconn.CommandTag{}, nil
		}},
		sqlRule{contains: []string{"INSERT INTO user_admin.gdpr_export_artifacts"}, row: artRow},
		sqlRule{contains: []string{"UPDATE user_admin.gdpr_export_artifacts", "RETURNING downloaded_at"}, row: []any{fixedTestNow}},
		sqlRule{contains: []string{"FROM user_admin.gdpr_export_artifacts"}, row: artRow},
		sqlRule{contains: []string{"user_admin.gdpr_recipient_acknowledgments"}, row: ackRow, rows: [][]any{ackRow}},
		sqlRule{contains: []string{"FROM user_admin.mfa_credentials"}, rows: [][]any{{reqID.String(), "TOTP", fixedTestNow, fixedTestNow}}},
		sqlRule{contains: []string{"FROM user_admin.mfa_recovery_codes"}, row: []any{5}},
		sqlRule{contains: []string{"FROM user_admin.sessions"}, rows: [][]any{{reqID.String(), "FULL", []byte("ip"), fixedTestNow, fixedTestNow, fixedTestNow.Add(time.Hour), nil, nil, fixedTestNow}}},
		sqlRule{contains: []string{"FROM user_admin.group_memberships"}, rows: [][]any{{memID.String(), gid.String(), groupNameEnc, "ACTIVE", "PLAYER", pgtype.UUID{}, nil, fixedTestNow, nil}}},
		sqlRule{contains: []string{"FROM user_admin.gm_promotion_requests"}, rows: [][]any{{reqID.String(), "OUTGOING", "PENDING", []byte("n"), nil, nil, fixedTestNow.Add(time.Hour), fixedTestNow}}},
		sqlRule{contains: []string{"FROM user_admin.user_bans"}, rows: [][]any{{banID.String(), "PLAYER", banReasonEnc, fixedTestNow, nil, nil, nil}}},
		sqlRule{contains: []string{"FROM user_admin.audit_logs"}, rows: [][]any{{audID.String(), fixedTestNow, "USER_SIGNED_UP", "USER", uid.String(), nil, "0.1.1", nil, nil, audMetaEnc}}},
		sqlRule{contains: []string{"pg_try_advisory_lock"}, row: []any{true}},
		sqlRule{contains: []string{"pg_advisory_unlock"}, row: []any{true}},
	)

	sweepConnStub := &stubSweepConn{db: gdprDB}
	gdprRepo, err := newGdprRepository(gdprDB, func(context.Context) (sweepConn, error) {
		return sweepConnStub, nil
	}, ring)
	if err != nil {
		t.Fatalf("newGdprRepository: %v", err)
	}

	if has, he := gdprRepo.HasOpenGdprRequest(ctx, nil, uid, domain.GdprRequestTypeErasure); he != nil || !has {
		t.Fatalf("HasOpenGdprRequest = (%v, %v)", has, he)
	}
	if _, _, ce := gdprRepo.CreateAccessExportRequestAndArtifact(ctx, nil, StoredGdprRequest{
		ID: reqID, UserID: uid, Type: domain.GdprRequestTypeAccessExport, Status: domain.GdprRequestStatusCompleted, RequestedByActorID: uid, RequestedAt: fixedTestNow, DueAt: fixedTestNow.Add(30 * 24 * time.Hour),
	}, StoredGdprExportArtifact{
		ID: artID, RequestID: reqID, UserID: uid, ExportFormat: "JSON", ExportSchemaVersion: "v1", IncludedContexts: []string{"user-admin"}, PayloadEnc: []byte("p"), PayloadSHA384: testSHA384Hex("p"), PayloadSizeBytes: 1, GeneratedAt: fixedTestNow, ExpiresAt: fixedTestNow.Add(72 * time.Hour),
	}); ce != nil {
		t.Fatalf("CreateAccessExportRequestAndArtifact: %v", ce)
	}
	if _, ce := gdprRepo.CreateGdprRequest(ctx, nil, StoredGdprRequest{
		ID: reqID, UserID: uid, Type: domain.GdprRequestTypeErasure, Status: domain.GdprRequestStatusGracePeriod, ResolutionReason: "Grace scheduled", RequestedByActorID: uid, RequestedAt: fixedTestNow, DueAt: fixedTestNow.Add(30 * 24 * time.Hour),
	}); ce != nil {
		t.Fatalf("CreateGdprRequest: %v", ce)
	}
	if _, ge := gdprRepo.GetGdprRequestByID(ctx, nil, reqID); ge != nil {
		t.Fatalf("GetGdprRequestByID: %v", ge)
	}
	if _, ge := gdprRepo.GetGdprRequestByIDForUpdate(ctx, nil, reqID); ge != nil {
		t.Fatalf("GetGdprRequestByIDForUpdate: %v", ge)
	}
	if _, ge := gdprRepo.GetOpenGdprRequestByUserAndTypeForUpdate(ctx, nil, uid, domain.GdprRequestTypeErasure); ge != nil {
		t.Fatalf("GetOpenGdprRequestByUserAndTypeForUpdate: %v", ge)
	}
	if _, ue := gdprRepo.UpdateGdprRequest(ctx, nil, StoredGdprRequest{
		ID: reqID, Status: domain.GdprRequestStatusCompleted, ResolutionReason: "Completed cleanly", UpdatedAt: fixedTestNow,
	}); ue != nil {
		t.Fatalf("UpdateGdprRequest: %v", ue)
	}
	reqType := domain.GdprRequestTypeErasure
	reqStat := domain.GdprRequestStatusGracePeriod
	if pgRes, le := gdprRepo.ListGdprRequests(ctx, nil, GdprRequestFilter{
		UserID: &uid, RequestType: &reqType, Status: &reqStat, OverdueOnly: true, Now: fixedTestNow, Limit: 1,
	}); le != nil || len(pgRes.Requests) != 1 || !pgRes.HasMore {
		t.Fatalf("ListGdprRequests = (%+v, %v)", pgRes, le)
	}
	if _, ge := gdprRepo.GetLatestExportArtifactForUser(ctx, nil, uid); ge != nil {
		t.Fatalf("GetLatestExportArtifactForUser: %v", ge)
	}
	if _, ge := gdprRepo.GetExportArtifactByRequestID(ctx, nil, reqID); ge != nil {
		t.Fatalf("GetExportArtifactByRequestID: %v", ge)
	}
	if _, me := gdprRepo.MarkExportArtifactDownloaded(ctx, nil, artID, uid, fixedTestNow); me != nil {
		t.Fatalf("MarkExportArtifactDownloaded: %v", me)
	}
	if acks, se := gdprRepo.SeedRecipientAcknowledgments(ctx, nil, reqID, []string{"website-service"}, fixedTestNow); se != nil || len(acks) == 0 {
		t.Fatalf("SeedRecipientAcknowledgments = (%d, %v)", len(acks), se)
	}
	if _, ae := gdprRepo.UpsertRecipientAcknowledgment(ctx, nil, domain.GdprRecipientAcknowledgment{
		RequestID: reqID, RecipientService: "website-service", Status: domain.GdprRecipientAckStatusAcknowledged, ServiceVersion: "0.1.0", AcknowledgedAt: &fixedTestNow, UpdatedAt: fixedTestNow,
	}); ae != nil {
		t.Fatalf("UpsertRecipientAcknowledgment: %v", ae)
	}
	if _, pe := gdprRepo.PurgeUserExportArtifactsForErasure(ctx, nil, uid, fixedTestNow); pe != nil {
		t.Fatalf("PurgeUserExportArtifactsForErasure: %v", pe)
	}
	if _, se := gdprRepo.ScrubUserGdprRequestsForErasure(ctx, nil, uid, reqID, "SUPERSEDED_BY_ERASURE", fixedTestNow); se != nil {
		t.Fatalf("ScrubUserGdprRequestsForErasure: %v", se)
	}
	if ids, le := gdprRepo.ListDueScheduledErasureIDs(ctx, nil, fixedTestNow, 25); le != nil || len(ids) != 1 {
		t.Fatalf("ListDueScheduledErasureIDs = (%d, %v)", len(ids), le)
	}
	if _, le := gdprRepo.LockDueScheduledErasureForUpdate(ctx, nil, reqID, fixedTestNow); le != nil {
		t.Fatalf("LockDueScheduledErasureForUpdate: %v", le)
	}
	if _, pe := gdprRepo.PurgeExpiredExportArtifacts(ctx, nil, fixedTestNow, 25); pe != nil {
		t.Fatalf("PurgeExpiredExportArtifacts: %v", pe)
	}
	if sla, ce := gdprRepo.CollectGdprSLAMetrics(ctx, nil, fixedTestNow); ce != nil || sla.OverdueCount != 4 || len(sla.StatusCounts) != 1 {
		t.Fatalf("CollectGdprSLAMetrics = (%+v, %v)", sla, ce)
	}
	if cand, ce := gdprRepo.CountPendingSweepCandidates(ctx, nil, GdprSweepCutoffs{Now: fixedTestNow, TokenCutoff: fixedTestNow, SessionCutoff: fixedTestNow, NoteCutoff: fixedTestNow}); ce != nil || cand.ExpiredBanHolds != 7 {
		t.Fatalf("CountPendingSweepCandidates = (%+v, %v)", cand, ce)
	}
	acquired, lockErr := gdprRepo.WithSweepAdvisoryLock(ctx, 12345, func(context.Context) error { return nil })
	if lockErr != nil || !acquired || !sweepConnStub.released {
		t.Fatalf("WithSweepAdvisoryLock = (%v, %v, released=%v)", acquired, lockErr, sweepConnStub.released)
	}
	snap, snapErr := gdprRepo.CollectUserAdminExportSnapshot(ctx, nil, uid)
	if snapErr != nil || snap.RecoveryCodesRemainingCount != 4 || len(snap.GroupMemberships) != 1 || len(snap.AuditLogs) != 1 {
		t.Fatalf("CollectUserAdminExportSnapshot = (%+v, %v)", snap, snapErr)
	}
	_ = digest
}
