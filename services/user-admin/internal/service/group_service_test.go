// SPDX-License-Identifier: BSD-3-Clause

package service_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
	"github.com/ladrost/princesspink/services/user-admin/internal/testkit"
)

const groupTestPassword = "StrongGroupPass!2026"

func seedGroupActors(t *testing.T, h *testkit.Harness) (
	gm1 service.Actor,
	gm2 service.Actor,
	player1 service.Actor,
	player2 service.Actor,
	admin service.Actor,
	scientist service.Actor,
) {
	t.Helper()
	gm1ID := h.SeedDirectUser(t, "gm1@example.org", groupTestPassword, "Game Master One", domain.RoleGameMaster, domain.AccountStatusActive, false)
	gm2ID := h.SeedDirectUser(t, "gm2@example.org", groupTestPassword, "Game Master Two", domain.RoleGameMaster, domain.AccountStatusActive, false)
	p1ID := h.SeedDirectUser(t, "player1@example.org", groupTestPassword, "Player One", domain.RolePlayer, domain.AccountStatusActive, false)
	p2ID := h.SeedDirectUser(t, "player2@example.org", groupTestPassword, "Player Two", domain.RolePlayer, domain.AccountStatusActive, false)
	adminID := h.SeedDirectUser(t, "sysadmin@example.org", groupTestPassword, "System Admin", domain.RoleSystemAdmin, domain.AccountStatusActive, false)
	sciID := h.SeedDirectUser(t, "scientist@example.org", groupTestPassword, "Biology Scientist", domain.RoleScientist, domain.AccountStatusActive, false)

	return service.Actor{UserID: gm1ID, Role: domain.RoleGameMaster},
		service.Actor{UserID: gm2ID, Role: domain.RoleGameMaster},
		service.Actor{UserID: p1ID, Role: domain.RolePlayer},
		service.Actor{UserID: p2ID, Role: domain.RolePlayer},
		service.Actor{UserID: adminID, Role: domain.RoleSystemAdmin},
		service.Actor{UserID: sciID, Role: domain.RoleScientist}
}

func TestGroupServiceGMOnlyCreationAndRoleExclusivity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := testkit.NewHarness(t, "kid-group-rbac", nil)
	gm1, gm2, player1, _, admin, scientist := seedGroupActors(t, h)

	// Non-GM roles (PLAYER, SYSTEM_ADMIN, SCIENTIST) must be rejected on CreateGroup.
	for _, tc := range []struct {
		name  string
		actor service.Actor
	}{
		{name: "PLAYER cannot create group", actor: player1},
		{name: "SYSTEM_ADMIN cannot create group", actor: admin},
		{name: "SCIENTIST cannot create group", actor: scientist},
	} {
		if _, err := h.GroupService.CreateGroup(ctx, service.CreateGroupInput{
			Actor: tc.actor,
			Name:  "Unauthorized Group",
		}); !errors.Is(err, domain.ErrPermissionDenied) {
			t.Fatalf("%s: err = %v, want ErrPermissionDenied", tc.name, err)
		}
	}

	// Active GAME_MASTER creates LOBBY Group with preview start date and config overrides.
	previewDate := domain.SimDate{Year: 1920, Month: 5, Day: 1}
	created, err := h.GroupService.CreateGroup(ctx, service.CreateGroupInput{
		Actor:        gm1,
		Name:         "Alpine Lineage 1920",
		SimStartDate: &previewDate,
		SimulationConfigOverrides: map[string]any{
			"gm_private_notes": "Secret GM storyline seed",
		},
	})
	if err != nil {
		t.Fatalf("CreateGroup by GM1 error: %v", err)
	}
	if created.Group.Status != domain.GroupStatusLobby {
		t.Fatalf("status = %s, want LOBBY", created.Group.Status)
	}
	if created.Group.SimulationConfig.TickRateSimYearsPer24h != 1.0 ||
		!created.Group.SimulationConfig.PrenatalLoss.Enabled ||
		created.Group.SimulationConfig.CommunityVisibility {
		t.Fatalf("default simulation_config invariants broken: %+v", created.Group.SimulationConfig)
	}

	// Other GM, PLAYER, SYSTEM_ADMIN, and SCIENTIST cannot update, start, invite, or archive GM1's Group.
	for _, nonOwner := range []service.Actor{gm2, player1, admin, scientist} {
		if _, opErr := h.GroupService.UpdateGroupConfig(ctx, service.UpdateGroupConfigInput{
			Actor:   nonOwner,
			GroupID: created.Group.ID,
			SimulationConfigOverrides: map[string]any{
				"community_visibility": true,
			},
		}); !errors.Is(opErr, domain.ErrPermissionDenied) {
			t.Fatalf("UpdateGroupConfig by %s: err = %v, want ErrPermissionDenied", nonOwner.Role, opErr)
		}
		if _, opErr := h.GroupService.StartGroup(ctx, service.StartGroupInput{
			Actor:        nonOwner,
			GroupID:      created.Group.ID,
			SimStartDate: &previewDate,
		}); !errors.Is(opErr, domain.ErrPermissionDenied) {
			t.Fatalf("StartGroup by %s: err = %v, want ErrPermissionDenied", nonOwner.Role, opErr)
		}
		if _, opErr := h.GroupService.CreateInvitation(ctx, service.CreateInvitationInput{
			Actor:   nonOwner,
			GroupID: created.Group.ID,
		}); !errors.Is(opErr, domain.ErrPermissionDenied) {
			t.Fatalf("CreateInvitation by %s: err = %v, want ErrPermissionDenied", nonOwner.Role, opErr)
		}
		if _, opErr := h.GroupService.ArchiveGroup(ctx, service.ArchiveGroupInput{
			Actor:   nonOwner,
			GroupID: created.Group.ID,
		}); !errors.Is(opErr, domain.ErrPermissionDenied) {
			t.Fatalf("ArchiveGroup by %s: err = %v, want ErrPermissionDenied", nonOwner.Role, opErr)
		}
	}

	// SYSTEM_ADMIN and SCIENTIST are unconditionally denied targeted invitations,
	// invitation acceptance, GetGroup, and ListUserGroups.
	for _, blocked := range []service.Actor{admin, scientist} {
		blockedID := blocked.UserID
		if _, invErr := h.GroupService.CreateInvitation(ctx, service.CreateInvitationInput{
			Actor:         gm1,
			GroupID:       created.Group.ID,
			InviteeUserID: &blockedID,
		}); !errors.Is(invErr, domain.ErrPermissionDenied) {
			t.Fatalf("CreateInvitation targeting %s: err = %v, want ErrPermissionDenied", blocked.Role, invErr)
		}
		if _, getErr := h.GroupService.GetGroup(ctx, service.GetGroupInput{
			Actor:   blocked,
			GroupID: created.Group.ID,
		}); !errors.Is(getErr, domain.ErrPermissionDenied) {
			t.Fatalf("GetGroup by %s: err = %v, want ErrPermissionDenied", blocked.Role, getErr)
		}
		if _, listErr := h.GroupService.ListUserGroups(ctx, service.ListUserGroupsInput{
			Actor: blocked,
		}); !errors.Is(listErr, domain.ErrPermissionDenied) {
			t.Fatalf("ListUserGroups by %s: err = %v, want ErrPermissionDenied", blocked.Role, listErr)
		}
	}

	// Open invitation token rejected for SYSTEM_ADMIN and SCIENTIST with GROUP_MEMBERSHIP_ROLE_REJECTED audit,
	// yet remains unconsumed for a valid PLAYER.
	inv, err := h.GroupService.CreateInvitation(ctx, service.CreateInvitationInput{
		Actor:   gm1,
		GroupID: created.Group.ID,
	})
	if err != nil {
		t.Fatalf("CreateInvitation open error: %v", err)
	}
	if len(inv.InviteToken) < 40 {
		t.Fatalf("expected >=256-bit base64url invite token, got len=%d", len(inv.InviteToken))
	}
	for _, blocked := range []service.Actor{admin, scientist} {
		if _, accErr := h.GroupService.AcceptInvitation(ctx, service.AcceptInvitationInput{
			Actor:       blocked,
			InviteToken: inv.InviteToken,
		}); !errors.Is(accErr, domain.ErrPermissionDenied) {
			t.Fatalf("AcceptInvitation by %s: err = %v, want ErrPermissionDenied", blocked.Role, accErr)
		}
	}
	joined, err := h.GroupService.AcceptInvitation(ctx, service.AcceptInvitationInput{
		Actor:       player1,
		InviteToken: inv.InviteToken,
	})
	if err != nil {
		t.Fatalf("AcceptInvitation by valid PLAYER error: %v", err)
	}
	if joined.Membership.MemberRole != domain.GroupMemberRolePlayer {
		t.Fatalf("member_role = %s, want PLAYER", joined.Membership.MemberRole)
	}

	// Non-GM member can read Group, but gm_private_notes must be stripped.
	playerView, err := h.GroupService.GetGroup(ctx, service.GetGroupInput{
		Actor:   player1,
		GroupID: created.Group.ID,
	})
	if err != nil {
		t.Fatalf("GetGroup by member PLAYER error: %v", err)
	}
	if playerView.Group.SimulationConfig.GMPrivateNotes != "" {
		t.Fatalf("expected gm_private_notes stripped for PLAYER, got %q", playerView.Group.SimulationConfig.GMPrivateNotes)
	}
	gmView, err := h.GroupService.GetGroup(ctx, service.GetGroupInput{
		Actor:   gm1,
		GroupID: created.Group.ID,
	})
	if err != nil {
		t.Fatalf("GetGroup by managing GM error: %v", err)
	}
	if gmView.Group.SimulationConfig.GMPrivateNotes != "Secret GM storyline seed" {
		t.Fatalf("managing GM should see gm_private_notes, got %q", gmView.Group.SimulationConfig.GMPrivateNotes)
	}

	// Verify GROUP_MEMBERSHIP_ROLE_REJECTED audit entries were recorded.
	var rejectedAuditCount int
	for _, a := range h.Store.Audits() {
		if a.Action == "GROUP_MEMBERSHIP_ROLE_REJECTED" {
			rejectedAuditCount++
		}
	}
	if rejectedAuditCount != 2 {
		t.Fatalf("GROUP_MEMBERSHIP_ROLE_REJECTED audits = %d, want 2", rejectedAuditCount)
	}
}

func TestGroupServiceLifecycleStartDateAndOutboxSubjects(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := testkit.NewHarness(t, "kid-group-lifecycle", nil)
	gm1, _, player1, player2, _, _ := seedGroupActors(t, h)

	grpOut, err := h.GroupService.CreateGroup(ctx, service.CreateGroupInput{
		Actor: gm1,
		Name:  "Riverlands Generation One",
		SimulationConfigOverrides: map[string]any{
			"tick_rate_sim_years_per_24h": 2.0,
		},
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	groupID := grpOut.Group.ID

	// UpdateGroupConfig while in LOBBY updates name, preview start date, and config.
	newName := "Riverlands Dynasty Chronicle"
	preview := domain.SimDate{Year: 1900, Month: 1, Day: 1}
	updOut, err := h.GroupService.UpdateGroupConfig(ctx, service.UpdateGroupConfigInput{
		Actor:        gm1,
		GroupID:      groupID,
		Name:         &newName,
		SimStartDate: &preview,
		SimulationConfigOverrides: map[string]any{
			"discovery_mode":       "CLINICAL_TRANSPARENT",
			"community_visibility": true,
		},
	})
	if err != nil {
		t.Fatalf("UpdateGroupConfig: %v", err)
	}
	if updOut.Group.Name != newName || updOut.Group.SimStartDate == nil || *updOut.Group.SimStartDate != preview {
		t.Fatalf("UpdateGroupConfig mismatch: %+v", updOut.Group)
	}

	// Invite and join player1 and player2.
	inv1, err := h.GroupService.CreateInvitation(ctx, service.CreateInvitationInput{
		Actor:         gm1,
		GroupID:       groupID,
		InviteeUserID: &player1.UserID,
	})
	if err != nil {
		t.Fatalf("CreateInvitation p1: %v", err)
	}
	// Wrong user cannot accept targeted invitation.
	if _, accErr := h.GroupService.AcceptInvitation(ctx, service.AcceptInvitationInput{
		Actor:       player2,
		InviteToken: inv1.InviteToken,
	}); !errors.Is(accErr, domain.ErrPermissionDenied) {
		t.Fatalf("AcceptInvitation by wrong targeted user: err = %v, want ErrPermissionDenied", accErr)
	}
	if _, accErr := h.GroupService.AcceptInvitation(ctx, service.AcceptInvitationInput{
		Actor:       player1,
		InviteToken: inv1.InviteToken,
	}); accErr != nil {
		t.Fatalf("AcceptInvitation p1: %v", accErr)
	}
	// Replay of already-accepted token must fail.
	if _, accErr := h.GroupService.AcceptInvitation(ctx, service.AcceptInvitationInput{
		Actor:       player1,
		InviteToken: inv1.InviteToken,
	}); !errors.Is(accErr, domain.ErrFailedPrecondition) {
		t.Fatalf("replayed invitation token err = %v, want ErrFailedPrecondition", accErr)
	}

	// StartGroup must reject nil SimDate and invalid calendar SimDate.
	if _, stErr := h.GroupService.StartGroup(ctx, service.StartGroupInput{
		Actor:        gm1,
		GroupID:      groupID,
		SimStartDate: nil,
	}); !errors.Is(stErr, domain.ErrInvalidArgument) {
		t.Fatalf("StartGroup nil SimDate err = %v, want ErrInvalidArgument", stErr)
	}
	badDate := domain.SimDate{Year: 1921, Month: 2, Day: 29}
	if _, stErr := h.GroupService.StartGroup(ctx, service.StartGroupInput{
		Actor:        gm1,
		GroupID:      groupID,
		SimStartDate: &badDate,
	}); !errors.Is(stErr, domain.ErrInvalidArgument) {
		t.Fatalf("StartGroup non-leap 29/02/1921 err = %v, want ErrInvalidArgument", stErr)
	}

	// StartGroup must fail when an active PLAYER has not yet selected a character.
	validStart := domain.SimDate{Year: 1924, Month: 2, Day: 29}
	if _, stErr := h.GroupService.StartGroup(ctx, service.StartGroupInput{
		Actor:        gm1,
		GroupID:      groupID,
		SimStartDate: &validStart,
	}); !errors.Is(stErr, domain.ErrFailedPrecondition) {
		t.Fatalf("StartGroup with unselected player err = %v, want ErrFailedPrecondition", stErr)
	}

	// Player1 selects an owned character.
	char1, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID: %v", err)
	}
	selOut, err := h.GroupService.SelectGroupCharacter(ctx, service.SelectGroupCharacterInput{
		Actor:       player1,
		GroupID:     groupID,
		CharacterID: char1,
	})
	if err != nil {
		t.Fatalf("SelectGroupCharacter p1: %v", err)
	}
	if selOut.Membership.SelectionLockedAt != nil {
		t.Fatal("LOBBY character selection must remain unlocked until StartGroup")
	}

	// StartGroup succeeds, transitions LOBBY -> ACTIVE, and locks player1's seat.
	started, err := h.GroupService.StartGroup(ctx, service.StartGroupInput{
		Actor:        gm1,
		GroupID:      groupID,
		SimStartDate: &validStart,
	})
	if err != nil {
		t.Fatalf("StartGroup valid: %v", err)
	}
	if started.Group.Status != domain.GroupStatusActive || started.Group.SimStartDate == nil || *started.Group.SimStartDate != validStart {
		t.Fatalf("StartGroup result mismatch: %+v", started.Group)
	}

	// Locked player cannot change their selected character once ACTIVE.
	charOther, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID: %v", err)
	}
	if _, selErr := h.GroupService.SelectGroupCharacter(ctx, service.SelectGroupCharacterInput{
		Actor:       player1,
		GroupID:     groupID,
		CharacterID: charOther,
	}); !errors.Is(selErr, domain.ErrFailedPrecondition) {
		t.Fatalf("re-selecting locked character err = %v, want ErrFailedPrecondition", selErr)
	}

	// sim_start_date cannot be modified after ACTIVE.
	altStart := domain.SimDate{Year: 1930, Month: 1, Day: 1}
	if _, updErr := h.GroupService.UpdateGroupConfig(ctx, service.UpdateGroupConfigInput{
		Actor:        gm1,
		GroupID:      groupID,
		SimStartDate: &altStart,
	}); !errors.Is(updErr, domain.ErrFailedPrecondition) {
		t.Fatalf("mutating sim_start_date after ACTIVE err = %v, want ErrFailedPrecondition", updErr)
	}

	// Activate unowned NPC succeeds, whereas owned character is rejected with PermissionDenied.
	npcID, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID npc: %v", err)
	}
	if _, actErr := h.GroupService.ActivateGroupNPC(ctx, service.ActivateGroupNPCInput{
		Actor:          gm1,
		GroupID:        groupID,
		NPCCharacterID: npcID,
	}); actErr != nil {
		t.Fatalf("ActivateGroupNPC: %v", actErr)
	}
	h.CharacterVerifier.VerifyNPCFn = func(_ context.Context, _ service.UnownedNPCCheck) (service.NPCEligibilityResult, error) {
		return service.NPCEligibilityResult{Eligible: false, DenialCode: "CHARACTER_IS_OWNED"}, nil
	}
	if _, actErr := h.GroupService.ActivateGroupNPC(ctx, service.ActivateGroupNPCInput{
		Actor:          gm1,
		GroupID:        groupID,
		NPCCharacterID: char1,
	}); !errors.Is(actErr, domain.ErrPermissionDenied) {
		t.Fatalf("ActivateGroupNPC on owned character err = %v, want ErrPermissionDenied", actErr)
	}
	h.CharacterVerifier.VerifyNPCFn = nil

	// Join player2 while ACTIVE, approve NPC claim before player2 selects a character, then test seat transfer + removal.
	inv2, err := h.GroupService.CreateInvitation(ctx, service.CreateInvitationInput{
		Actor:         gm1,
		GroupID:       groupID,
		InviteeUserID: &player2.UserID,
	})
	if err != nil {
		t.Fatalf("CreateInvitation p2: %v", err)
	}
	if _, accErr := h.GroupService.AcceptInvitation(ctx, service.AcceptInvitationInput{
		Actor:       player2,
		InviteToken: inv2.InviteToken,
	}); accErr != nil {
		t.Fatalf("AcceptInvitation p2: %v", accErr)
	}
	claimID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7 claim: %v", err)
	}
	if _, appErr := h.GroupService.ApproveNPCOwnershipClaim(ctx, service.ApproveNPCOwnershipClaimInput{
		Actor:          gm1,
		GroupID:        groupID,
		ClaimID:        claimID,
		ClaimantUserID: player2.UserID,
		NPCCharacterID: npcID,
	}); appErr != nil {
		t.Fatalf("ApproveNPCOwnershipClaim: %v", appErr)
	}

	// Atomic IN_GROUP active PC seat hand-off from player1 -> player2, then managing GM reversal player2 -> player1.
	transferID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7 transfer: %v", err)
	}
	txOut, err := h.GroupService.TransferGroupCharacterSeat(ctx, service.TransferGroupCharacterSeatInput{
		GroupID:     groupID,
		CharacterID: char1,
		FromUserID:  player1.UserID,
		ToUserID:    player2.UserID,
		TransferID:  transferID,
		IsReversal:  false,
	})
	if err != nil {
		t.Fatalf("TransferGroupCharacterSeat: %v", err)
	}
	if len(txOut.UpdatedMemberships) != 2 {
		t.Fatalf("updated memberships = %d, want 2", len(txOut.UpdatedMemberships))
	}
	revOut, err := h.GroupService.TransferGroupCharacterSeat(ctx, service.TransferGroupCharacterSeatInput{
		Actor:       &gm1,
		GroupID:     groupID,
		CharacterID: char1,
		FromUserID:  player2.UserID,
		ToUserID:    player1.UserID,
		TransferID:  transferID,
		IsReversal:  true,
	})
	if err != nil {
		t.Fatalf("TransferGroupCharacterSeat reversal: %v", err)
	}
	if len(revOut.UpdatedMemberships) != 2 {
		t.Fatalf("reversal updated memberships = %d, want 2", len(revOut.UpdatedMemberships))
	}

	// Remove player1 releases char1 and emits group.member.removed with ReleasedCharacterId.
	if _, remErr := h.GroupService.RemoveMember(ctx, service.RemoveMemberInput{
		Actor:        gm1,
		GroupID:      groupID,
		TargetUserID: player1.UserID,
		Reason:       "Campaign hiatus",
	}); remErr != nil {
		t.Fatalf("RemoveMember: %v", remErr)
	}

	// Create a pending invitation to verify ArchiveGroup revokes it and invokes SealGroupTransfersIrreversible.
	pendingInv, err := h.GroupService.CreateInvitation(ctx, service.CreateInvitationInput{
		Actor:   gm1,
		GroupID: groupID,
	})
	if err != nil {
		t.Fatalf("CreateInvitation pending: %v", err)
	}

	archOut, err := h.GroupService.ArchiveGroup(ctx, service.ArchiveGroupInput{
		Actor:   gm1,
		GroupID: groupID,
		Reason:  "End of Chronicle",
	})
	if err != nil {
		t.Fatalf("ArchiveGroup: %v", err)
	}
	if archOut.Group.Status != domain.GroupStatusArchived {
		t.Fatalf("archived status = %s, want ARCHIVED", archOut.Group.Status)
	}

	// Pending invitation revoked on archival.
	if _, accErr := h.GroupService.AcceptInvitation(ctx, service.AcceptInvitationInput{
		Actor:       player1,
		InviteToken: pendingInv.InviteToken,
	}); !errors.Is(accErr, domain.ErrFailedPrecondition) {
		t.Fatalf("revoked invitation after archival err = %v, want ErrFailedPrecondition", accErr)
	}

	// SealGroupTransfersIrreversible called synchronously with exact GroupID.
	sealCalls := h.CharacterVerifier.SealCalls()
	if len(sealCalls) != 1 || sealCalls[0].GroupID != groupID {
		t.Fatalf("SealGroupTransfersIrreversible calls = %+v, want 1 call for %s", sealCalls, groupID)
	}

	// Post-archival reversal must fail immediately (zero async race window).
	if _, revErr := h.GroupService.TransferGroupCharacterSeat(ctx, service.TransferGroupCharacterSeatInput{
		Actor:       &gm1,
		GroupID:     groupID,
		CharacterID: char1,
		FromUserID:  player1.UserID,
		ToUserID:    player2.UserID,
		TransferID:  transferID,
		IsReversal:  true,
	}); !errors.Is(revErr, domain.ErrFailedPrecondition) {
		t.Fatalf("post-archival transfer reversal err = %v, want ErrFailedPrecondition", revErr)
	}

	// Verify outbox contains valid EventEnvelopes for every group.* subject emitted by GroupService.
	seenSubjects := make(map[string]int)
	for _, ev := range h.Store.OutboxEvents() {
		seenSubjects[ev.Subject]++
		var env commonv1.EventEnvelope
		if unErr := proto.Unmarshal(ev.Payload, &env); unErr != nil {
			t.Fatalf("unmarshal EventEnvelope (%s): %v", ev.Subject, unErr)
		}
		if env.GetGroupId().GetValue() != groupID.String() {
			t.Fatalf("event %s envelope group_id = %q, want %q", ev.Subject, env.GetGroupId().GetValue(), groupID.String())
		}
		if ev.Subject == service.SubjectGroupStarted {
			var payload useradminv1.GroupStartedEvent
			if unErr := env.GetPayload().UnmarshalTo(&payload); unErr != nil {
				t.Fatalf("unmarshal GroupStartedEvent: %v", unErr)
			}
			if payload.GetTickRateSimYearsPer_24H() != 2.0 || payload.GetSimStartDate().GetYear() != 1924 {
				t.Fatalf("GroupStartedEvent payload mismatch: %+v", &payload)
			}
		}
		if ev.Subject == service.SubjectGroupMemberRemoved {
			var payload useradminv1.GroupMemberRemovedEvent
			if unErr := env.GetPayload().UnmarshalTo(&payload); unErr != nil {
				t.Fatalf("unmarshal GroupMemberRemovedEvent: %v", unErr)
			}
			if payload.GetReleasedCharacterId().GetValue() != char1.String() {
				t.Fatalf("GroupMemberRemovedEvent released_character_id = %q, want %q", payload.GetReleasedCharacterId().GetValue(), char1.String())
			}
		}
	}

	requiredSubjects := []string{
		service.SubjectGroupCreated,
		service.SubjectGroupConfigUpdated,
		service.SubjectGroupMemberJoined,
		service.SubjectGroupCharacterSelected,
		service.SubjectGroupStarted,
		service.SubjectGroupNPCActivated,
		service.SubjectGroupMemberRemoved,
		service.SubjectGroupArchived,
	}
	for _, subj := range requiredSubjects {
		if seenSubjects[subj] == 0 {
			t.Fatalf("missing expected outbox event for subject %q (seen=%v)", subj, seenSubjects)
		}
	}
}

func TestGroupServiceConcurrentSeatUniqueness(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := testkit.NewHarness(t, "kid-group-race", nil)
	gm1, _, _, _, _, _ := seedGroupActors(t, h)

	grpOut, err := h.GroupService.CreateGroup(ctx, service.CreateGroupInput{
		Actor: gm1,
		Name:  "Concurrency Arena",
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	groupID := grpOut.Group.ID

	// Seat 8 distinct active Players into the Group.
	const numPlayers = 8
	players := make([]service.Actor, numPlayers)
	for i := range numPlayers {
		email := fmt.Sprintf("racer%c@example.org", 'a'+i)
		uid := h.SeedDirectUser(t, email, groupTestPassword, "Racer Player", domain.RolePlayer, domain.AccountStatusActive, false)
		players[i] = service.Actor{UserID: uid, Role: domain.RolePlayer}
		inv, invErr := h.GroupService.CreateInvitation(ctx, service.CreateInvitationInput{
			Actor:         gm1,
			GroupID:       groupID,
			InviteeUserID: &uid,
		})
		if invErr != nil {
			t.Fatalf("CreateInvitation %d: %v", i, invErr)
		}
		if _, accErr := h.GroupService.AcceptInvitation(ctx, service.AcceptInvitationInput{
			Actor:       players[i],
			InviteToken: inv.InviteToken,
		}); accErr != nil {
			t.Fatalf("AcceptInvitation %d: %v", i, accErr)
		}
	}

	// All 8 Players race concurrently to select the EXACT SAME character UUID.
	contestedChar, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID: %v", err)
	}

	startGate := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, numPlayers)
	for i := range numPlayers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startGate
			_, selErr := h.GroupService.SelectGroupCharacter(ctx, service.SelectGroupCharacterInput{
				Actor:       players[idx],
				GroupID:     groupID,
				CharacterID: contestedChar,
			})
			errs[idx] = selErr
		}(i)
	}
	close(startGate)
	wg.Wait()

	var successes, conflicts int
	for _, err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, domain.ErrConflict):
			conflicts++
		default:
			t.Fatalf("unexpected concurrent SelectGroupCharacter error: %v", err)
		}
	}
	if successes != 1 || conflicts != numPlayers-1 {
		t.Fatalf("concurrent seat race: successes=%d conflicts=%d, want 1 success and %d conflicts", successes, conflicts, numPlayers-1)
	}
}

func TestGroupServiceGMMFAAndInvitationExpiry(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := testkit.NewHarness(t, "kid-group-mfa", func(cfg *svccfg.Config) {
		cfg.AuthPolicy.RequireGMMFA = true
		cfg.AuthPolicy.GroupInvitationTTL = 2 * time.Hour
	})
	gm1, _, player1, _, _, _ := seedGroupActors(t, h)

	// Without MFA enabled, GM cannot create a Group when RequireGMMFA is true.
	if _, err := h.GroupService.CreateGroup(ctx, service.CreateGroupInput{
		Actor: gm1,
		Name:  "MFA Protected Campaign",
	}); !errors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("CreateGroup without GM MFA err = %v, want ErrPermissionDenied", err)
	}

	// Enroll MFA for GM1 and authenticate with MFAVerified = true.
	_, _ = h.EnrollAndConfirmTOTP(ctx, t, gm1)
	gm1.MFAVerified = true

	grpOut, err := h.GroupService.CreateGroup(ctx, service.CreateGroupInput{
		Actor: gm1,
		Name:  "MFA Protected Campaign",
	})
	if err != nil {
		t.Fatalf("CreateGroup with GM MFA error: %v", err)
	}

	// Invitation expires after configured 2h TTL.
	inv, err := h.GroupService.CreateInvitation(ctx, service.CreateInvitationInput{
		Actor:   gm1,
		GroupID: grpOut.Group.ID,
	})
	if err != nil {
		t.Fatalf("CreateInvitation: %v", err)
	}
	h.Advance(3 * time.Hour)
	if _, accErr := h.GroupService.AcceptInvitation(ctx, service.AcceptInvitationInput{
		Actor:       player1,
		InviteToken: inv.InviteToken,
	}); !errors.Is(accErr, domain.ErrFailedPrecondition) {
		t.Fatalf("expired invitation err = %v, want ErrFailedPrecondition", accErr)
	}
}

func TestGroupGovernancePrimitives(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := testkit.NewHarness(t, "kid-group-gov", nil)
	gm1, gm2, _, _, _, _ := seedGroupActors(t, h)

	// Create 2 Groups for GM1: start both so they are ACTIVE.
	startDate := domain.SimDate{Year: 1920, Month: 1, Day: 1}
	g1, err := h.GroupService.CreateGroup(ctx, service.CreateGroupInput{Actor: gm1, Name: "Active Campaign One"})
	if err != nil {
		t.Fatalf("CreateGroup 1: %v", err)
	}
	if _, stErr := h.GroupService.StartGroup(ctx, service.StartGroupInput{Actor: gm1, GroupID: g1.Group.ID, SimStartDate: &startDate}); stErr != nil {
		t.Fatalf("StartGroup 1: %v", stErr)
	}
	g2, err := h.GroupService.CreateGroup(ctx, service.CreateGroupInput{Actor: gm1, Name: "Active Campaign Two"})
	if err != nil {
		t.Fatalf("CreateGroup 2: %v", err)
	}
	if _, stErr := h.GroupService.StartGroup(ctx, service.StartGroupInput{Actor: gm1, GroupID: g2.Group.ID, SimStartDate: &startDate}); stErr != nil {
		t.Fatalf("StartGroup 2: %v", stErr)
	}

	activeBefore, err := h.Store.CountActiveGroups(ctx, nil)
	if err != nil || activeBefore != 2 {
		t.Fatalf("CountActiveGroups before = %d (err=%v), want 2", activeBefore, err)
	}

	// PauseActiveGroupsForGM transitions both ACTIVE Groups -> PAUSED_NO_GM with OLD/NEW snapshots.
	paused, err := h.Store.PauseActiveGroupsForGM(ctx, nil, gm1.UserID, h.Now())
	if err != nil {
		t.Fatalf("PauseActiveGroupsForGM: %v", err)
	}
	if len(paused) != 2 {
		t.Fatalf("paused count = %d, want 2", len(paused))
	}
	for _, tr := range paused {
		if tr.Old.Status != domain.GroupStatusActive || tr.New.Status != domain.GroupStatusPausedNoGM {
			t.Fatalf("pause transition mismatch: old=%s new=%s", tr.Old.Status, tr.New.Status)
		}
	}

	// ReassignPausedGroupGM restores g1 to ACTIVE under gm2.
	reassigned, err := h.Store.ReassignPausedGroupGM(ctx, nil, g1.Group.ID, gm2.UserID, h.Now())
	if err != nil {
		t.Fatalf("ReassignPausedGroupGM: %v", err)
	}
	if reassigned.Old.Status != domain.GroupStatusPausedNoGM || reassigned.New.Status != domain.GroupStatusActive || reassigned.New.GameMasterID != gm2.UserID {
		t.Fatalf("reassign transition mismatch: %+v", reassigned)
	}

	// ArchivePausedGroup transitions g2 PAUSED_NO_GM -> ARCHIVED.
	archived, err := h.Store.ArchivePausedGroup(ctx, nil, g2.Group.ID, h.Now())
	if err != nil {
		t.Fatalf("ArchivePausedGroup: %v", err)
	}
	if archived.Old.Status != domain.GroupStatusPausedNoGM || archived.New.Status != domain.GroupStatusArchived {
		t.Fatalf("archive paused transition mismatch: %+v", archived)
	}

	activeAfter, err := h.Store.CountActiveGroups(ctx, nil)
	if err != nil || activeAfter != 1 {
		t.Fatalf("CountActiveGroups after = %d (err=%v), want 1", activeAfter, err)
	}
}
