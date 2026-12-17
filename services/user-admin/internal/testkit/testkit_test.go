// SPDX-License-Identifier: BSD-3-Clause

package testkit_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
	"github.com/ladrost/princesspink/services/user-admin/internal/testkit"
)

func TestHarnessInMemStoreAndDoubles(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := testkit.NewHarness(t, "testkit-kid-1", nil)

	start := h.Now()
	h.Advance(5 * time.Minute)
	if !h.Now().Equal(start.Add(5 * time.Minute)) {
		t.Fatalf("Advance failed: got %v, want %v", h.Now(), start.Add(5*time.Minute))
	}

	adminID := h.SeedDirectUser(t, "tk-admin@example.org", "StrongAdminPass!2026", "Admin", domain.RoleSystemAdmin, domain.AccountStatusActive, false)
	playerID := h.SeedDirectUser(t, "tk-player@example.org", "StrongPlayerPass!2026", "Player", domain.RolePlayer, domain.AccountStatusActive, false)

	// Verify fastTestPasswordHasher password hashing, mismatch, tombstone, and dummy parity.
	sealed, err := h.PasswordHasher().HashPassword(ctx, playerID, "Secret!2026")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	okRes, err := h.PasswordHasher().VerifyPassword(ctx, playerID, "Secret!2026", sealed)
	if err != nil || !okRes.Matched {
		t.Fatalf("VerifyPassword(match) = (%+v, %v)", okRes, err)
	}
	badRes, err := h.PasswordHasher().VerifyPassword(ctx, playerID, "Wrong!2026", sealed)
	if err != nil || badRes.Matched {
		t.Fatalf("VerifyPassword(wrong) = (%+v, %v)", badRes, err)
	}
	if dummyErr := h.PasswordHasher().VerifyDummy(ctx, "any"); dummyErr != nil {
		t.Fatalf("VerifyDummy: %v", dummyErr)
	}
	tomb, err := h.PasswordHasher().SealTombstonePassword(ctx, playerID)
	if err != nil {
		t.Fatalf("SealTombstonePassword: %v", err)
	}
	if _, tombErr := h.PasswordHasher().VerifyPassword(ctx, playerID, "Secret!2026", tomb); tombErr == nil {
		t.Fatal("expected tombstone verify error")
	}

	// Login + EnrollAndConfirmTOTP helper.
	loginOut, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:    "tk-player@example.org",
		Password: "StrongPlayerPass!2026",
	})
	if err != nil || loginOut.Tokens == nil {
		t.Fatalf("Login: (%+v, %v)", loginOut, err)
	}
	playerActor := service.Actor{
		UserID:    playerID,
		Role:      domain.RolePlayer,
		SessionID: loginOut.Tokens.SessionID,
	}
	_, confOut := h.EnrollAndConfirmTOTP(ctx, t, playerActor)
	if len(confOut.RecoveryCodes) == 0 {
		t.Fatal("expected recovery codes from EnrollAndConfirmTOTP")
	}

	// RecordingGdprMetrics + FakeCharacterVerifier + InMemStore audit/snapshot/tx checks.
	h.SLAMetrics.RecordRequestTransition(ctx, domain.GdprRequestTypeAccessExport, domain.GdprRequestStatusCompleted)
	h.SLAMetrics.SetOverdueRequests(ctx, 2)
	if h.SLAMetrics.TransitionCount(domain.GdprRequestTypeAccessExport, domain.GdprRequestStatusCompleted) != 1 || h.SLAMetrics.OverdueCount() != 2 {
		t.Fatalf("unexpected RecordingGdprMetrics state: count=%d overdue=%d", h.SLAMetrics.TransitionCount(domain.GdprRequestTypeAccessExport, domain.GdprRequestStatusCompleted), h.SLAMetrics.OverdueCount())
	}

	gid, err := uuid.NewGroupID()
	if err != nil {
		t.Fatalf("NewGroupID: %v", err)
	}
	h.CharacterVerifier.SealFn = func(context.Context, uuid.GroupID, time.Time, uuid.CorrelationID) (service.SealGroupTransfersResult, error) {
		return service.SealGroupTransfersResult{}, errors.New("seal err")
	}
	if _, sealErr := h.CharacterVerifier.SealGroupTransfersIrreversible(ctx, gid, h.Now(), uuid.CorrelationID{}); sealErr == nil {
		t.Fatal("expected configured SealFn error")
	}
	if len(h.CharacterVerifier.SealCalls()) != 1 {
		t.Fatalf("expected 1 SealCalls entry, got %d", len(h.CharacterVerifier.SealCalls()))
	}

	if len(h.Store.Audits()) == 0 {
		t.Fatal("expected recorded audit logs in MemoryStore")
	}
	if h.ErasureKeyManager() == nil {
		t.Fatal("expected non-nil ErasureKeyManager")
	}
	_ = adminID
}

func TestMemoryStoreGovernanceGroupEcoAndGdprFlows(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := testkit.NewHarness(t, "testkit-full-kid", func(c *svccfg.Config) {
		c.AuthPolicy.RequireAdminMFA = false
		c.AuthPolicy.RequireGMMFA = false
		c.AuthPolicy.RequireScientistMFA = false
	})

	bootOut, err := h.RoleGovernanceService.BootstrapSystemAdmin(ctx, service.BootstrapSystemAdminInput{
		Email: "tk-boot-admin@example.org", Password: "AdminPass!2026", DisplayName: "Bootstrap Admin",
	})
	if err != nil {
		t.Fatalf("BootstrapSystemAdmin: %v", err)
	}
	adminID := bootOut.AdminUserID
	gm1ID := h.SeedDirectUser(t, "tk-gm1@example.org", "GmPass!2026", "GM One", domain.RolePlayer, domain.AccountStatusActive, false)
	player1ID := h.SeedDirectUser(t, "tk-p1@example.org", "Player1Pass!2026", "Player One", domain.RolePlayer, domain.AccountStatusActive, false)
	player2ID := h.SeedDirectUser(t, "tk-p2@example.org", "Player2Pass!2026", "Player Two", domain.RolePlayer, domain.AccountStatusActive, false)

	// Log in admin, enroll TOTP + rotate onboarding password, re-login for full MFA actor.
	loginAdmin, err := h.AuthService.Login(ctx, service.LoginInput{Email: "tk-boot-admin@example.org", Password: "AdminPass!2026"})
	if err != nil {
		t.Fatalf("Login(admin): %v", err)
	}
	onboardActor := service.Actor{
		UserID:                  adminID,
		Role:                    domain.RoleSystemAdmin,
		SessionID:               loginAdmin.Tokens.SessionID,
		BootstrapOnboardingOnly: loginAdmin.Tokens.Scope == domain.SessionScopeBootstrapOnboardingOnly,
	}
	totpSec, _ := h.EnrollAndConfirmTOTP(ctx, t, onboardActor)
	if _, chgErr := h.AuthService.ChangePassword(ctx, service.ChangePasswordInput{
		Actor: onboardActor, CurrentPassword: "AdminPass!2026", NewPassword: "RotatedAdminPass!2027",
	}); chgErr != nil {
		t.Fatalf("ChangePassword(admin): %v", chgErr)
	}
	h.Advance(31 * time.Second)
	adminChal, err := h.AuthService.Login(ctx, service.LoginInput{Email: "tk-boot-admin@example.org", Password: "RotatedAdminPass!2027"})
	if err != nil {
		t.Fatalf("Login(admin MFA): %v", err)
	}
	code, _, err := h.TOTPEngine.GenerateCode(totpSec, h.Now())
	if err != nil {
		t.Fatalf("GenerateCode: %v", err)
	}
	adminVerified, err := h.AuthService.VerifyMFA(ctx, service.VerifyMFAInput{
		MFAChallengeToken: adminChal.MFAChallengeToken, Method: domain.MFAMethodTOTP, TOTPCode: code,
	})
	if err != nil {
		t.Fatalf("VerifyMFA(admin): %v", err)
	}
	mfaAt := h.Now()
	adminActor := service.Actor{
		UserID: adminID, Role: domain.RoleSystemAdmin, SessionID: adminVerified.Tokens.SessionID, MFAVerified: true, MFAVerifiedAt: &mfaAt,
	}

	// Governance flows: initial GM nomination -> peer promotion request/approve/reject/cancel -> revoke -> pause/reassign/archive -> ban/unban.
	if _, nomErr := h.RoleGovernanceService.NominateInitialGameMaster(ctx, service.NominateInitialGameMasterInput{
		Actor: adminActor, TargetPlayerUserID: gm1ID, Rationale: "Initial GM nomination",
	}); nomErr != nil {
		t.Fatalf("NominateInitialGameMaster: %v", nomErr)
	}
	gmLogin, err := h.AuthService.Login(ctx, service.LoginInput{Email: "tk-gm1@example.org", Password: "GmPass!2026"})
	if err != nil {
		t.Fatalf("Login(gm1): %v", err)
	}
	gm1Actor := service.Actor{UserID: gm1ID, Role: domain.RoleGameMaster, SessionID: gmLogin.Tokens.SessionID}

	p1Login, err := h.AuthService.Login(ctx, service.LoginInput{Email: "tk-p1@example.org", Password: "Player1Pass!2026"})
	if err != nil {
		t.Fatalf("Login(p1): %v", err)
	}
	p1Actor := service.Actor{UserID: player1ID, Role: domain.RolePlayer, SessionID: p1Login.Tokens.SessionID}
	p2Login, err := h.AuthService.Login(ctx, service.LoginInput{Email: "tk-p2@example.org", Password: "Player2Pass!2026"})
	if err != nil {
		t.Fatalf("Login(p2): %v", err)
	}
	p2Actor := service.Actor{UserID: player2ID, Role: domain.RolePlayer, SessionID: p2Login.Tokens.SessionID}

	cancelReq, cancReqErr := h.RoleGovernanceService.RequestGmPromotion(ctx, service.RequestGmPromotionInput{
		Actor: p1Actor, TargetGMUserID: gm1ID, RequestNote: "Cancel test note",
	})
	if cancReqErr != nil {
		t.Fatalf("RequestGmPromotion(cancel): %v", cancReqErr)
	}
	if _, cancErr := h.RoleGovernanceService.CancelGmPromotionRequest(ctx, service.CancelGmPromotionRequestInput{
		Actor: p1Actor, RequestID: cancelReq.Request.ID,
	}); cancErr != nil {
		t.Fatalf("CancelGmPromotionRequest: %v", cancErr)
	}
	rejReq, err := h.RoleGovernanceService.RequestGmPromotion(ctx, service.RequestGmPromotionInput{
		Actor: p1Actor, TargetGMUserID: gm1ID, RequestNote: "Reject test note",
	})
	if err != nil {
		t.Fatalf("RequestGmPromotion(reject): %v", err)
	}
	if _, rejErr := h.RoleGovernanceService.RejectGmPromotionRequest(ctx, service.DecideGmPromotionRequestInput{
		Actor: gm1Actor, RequestID: rejReq.Request.ID, DecisionReason: "Need more sessions",
	}); rejErr != nil {
		t.Fatalf("RejectGmPromotionRequest: %v", rejErr)
	}
	appReq, err := h.RoleGovernanceService.RequestGmPromotion(ctx, service.RequestGmPromotionInput{
		Actor: p2Actor, TargetGMUserID: gm1ID, RequestNote: "Promote p2 to GM",
	})
	if err != nil {
		t.Fatalf("RequestGmPromotion(approve): %v", err)
	}
	if _, appErr := h.RoleGovernanceService.ApproveGmPromotionRequest(ctx, service.DecideGmPromotionRequestInput{
		Actor: gm1Actor, RequestID: appReq.Request.ID, DecisionReason: "Approved",
	}); appErr != nil {
		t.Fatalf("ApproveGmPromotionRequest: %v", appErr)
	}
	p2GMLogin, err := h.AuthService.Login(ctx, service.LoginInput{Email: "tk-p2@example.org", Password: "Player2Pass!2026"})
	if err != nil {
		t.Fatalf("Login(p2 GM): %v", err)
	}
	p2GMActor := service.Actor{UserID: player2ID, Role: domain.RoleGameMaster, SessionID: p2GMLogin.Tokens.SessionID}

	// Group flows: Create -> Update -> Invite -> Accept -> SelectChar -> TransferSeat -> Start -> Revoke GM (pauses group) -> ReassignGM -> ArchivePausedGroup.
	sd := domain.SimDate{Year: 1930, Month: 1, Day: 1}
	grpOut, err := h.GroupService.CreateGroup(ctx, service.CreateGroupInput{
		Actor: p2GMActor, Name: "Testkit Chronicle", SimStartDate: &sd,
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	grpID := grpOut.Group.ID
	if _, updErr := h.GroupService.UpdateGroupConfig(ctx, service.UpdateGroupConfigInput{
		Actor: p2GMActor, GroupID: grpID, Name: new("Testkit Chronicle v2"), SimStartDate: &sd,
	}); updErr != nil {
		t.Fatalf("UpdateGroupConfig: %v", updErr)
	}
	invOut, err := h.GroupService.CreateInvitation(ctx, service.CreateInvitationInput{
		Actor: p2GMActor, GroupID: grpID, InviteeUserID: &player1ID,
	})
	if err != nil {
		t.Fatalf("CreateInvitation: %v", err)
	}
	if _, accErr := h.GroupService.AcceptInvitation(ctx, service.AcceptInvitationInput{
		Actor: p1Actor, InviteToken: invOut.InviteToken,
	}); accErr != nil {
		t.Fatalf("AcceptInvitation: %v", accErr)
	}
	charID, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID: %v", err)
	}
	if _, selErr := h.GroupService.SelectGroupCharacter(ctx, service.SelectGroupCharacterInput{
		Actor: p1Actor, GroupID: grpID, CharacterID: charID,
	}); selErr != nil {
		t.Fatalf("SelectGroupCharacter: %v", selErr)
	}
	if _, getErr := h.GroupService.GetGroup(ctx, service.GetGroupInput{Actor: p1Actor, GroupID: grpID}); getErr != nil {
		t.Fatalf("GetGroup: %v", getErr)
	}
	if _, luErr := h.GroupService.ListUserGroups(ctx, service.ListUserGroupsInput{Actor: p1Actor}); luErr != nil {
		t.Fatalf("ListUserGroups: %v", luErr)
	}
	if _, lmErr := h.GroupService.ListGroupMembers(ctx, service.ListGroupMembersInput{Actor: p2GMActor, GroupID: grpID}); lmErr != nil {
		t.Fatalf("ListGroupMembers: %v", lmErr)
	}
	if _, stErr := h.GroupService.StartGroup(ctx, service.StartGroupInput{
		Actor: p2GMActor, GroupID: grpID, SimStartDate: &sd,
	}); stErr != nil {
		t.Fatalf("StartGroup: %v", stErr)
	}
	if _, npcErr := h.GroupService.ActivateGroupNPC(ctx, service.ActivateGroupNPCInput{
		Actor: p2GMActor, GroupID: grpID, NPCCharacterID: charID,
	}); npcErr != nil {
		t.Fatalf("ActivateGroupNPC: %v", npcErr)
	}

	// Revoke p2 GM role -> pauses active group -> ReassignPausedGroupGM -> ArchiveGroup.
	if _, revErr := h.RoleGovernanceService.RevokeGameMasterRole(ctx, service.RevokeGameMasterRoleInput{
		Actor: adminActor, TargetUserID: player2ID, Rationale: "Pause managed group",
	}); revErr != nil {
		t.Fatalf("RevokeGameMasterRole: %v", revErr)
	}
	if _, reErr := h.RoleGovernanceService.ReassignPausedGroupGM(ctx, service.ReassignPausedGroupGMInput{
		Actor: adminActor, GroupID: grpID, NewGameMasterUserID: gm1ID, Rationale: "Handing off campaign",
	}); reErr != nil {
		t.Fatalf("ReassignPausedGroupGM: %v", reErr)
	}
	if _, rmErr := h.GroupService.RemoveMember(ctx, service.RemoveMemberInput{
		Actor: gm1Actor, GroupID: grpID, TargetUserID: player1ID, Reason: "Seat cleanup",
	}); rmErr != nil {
		t.Fatalf("RemoveMember: %v", rmErr)
	}
	if _, archErr := h.GroupService.ArchiveGroup(ctx, service.ArchiveGroupInput{
		Actor: gm1Actor, GroupID: grpID, Reason: "Campaign ended",
	}); archErr != nil {
		t.Fatalf("ArchiveGroup: %v", archErr)
	}
	if authOut, authErr := h.AuthorizationService.AuthorizeAction(ctx, service.AuthorizeActionInput{
		Actor: gm1Actor, Action: domain.AuthActionWebsiteReadCustomPage,
	}); authErr != nil || !authOut.Allowed {
		t.Fatalf("AuthorizeAction = (%+v, %v)", authOut, authErr)
	}

	// EcoPolicyService + GDPR flows + AuthorizationService.
	if _, ecoErr := h.EcoPolicyService.UpdateEcoModePolicy(ctx, service.UpdateEcoModePolicyInput{
		Actor: adminActor, Profile: domain.EcoModeProfileDeepEco, Rationale: "Eco check",
	}); ecoErr != nil {
		t.Fatalf("UpdateEcoModePolicy: %v", ecoErr)
	}
	if _, pinErr := h.EcoPolicyService.PinTierAwake(ctx, service.PinTierAwakeInput{
		Actor: adminActor, Tier: domain.EcoTierStatistics, PinAwakeUntil: h.Now().Add(30 * time.Minute), Reason: "Pin test",
	}); pinErr != nil {
		t.Fatalf("PinTierAwake: %v", pinErr)
	}
	if _, unpinErr := h.EcoPolicyService.UnpinTier(ctx, service.UnpinTierInput{
		Actor: adminActor, Tier: domain.EcoTierStatistics, Reason: "Unpin test",
	}); unpinErr != nil {
		t.Fatalf("UnpinTier: %v", unpinErr)
	}

	expOut, err := h.GdprService.RequestDataExport(ctx, service.RequestDataExportInput{
		Actor: p1Actor, CurrentPassword: new("Player1Pass!2026"),
	})
	if err != nil {
		t.Fatalf("RequestDataExport: %v", err)
	}
	if _, stErr := h.GdprService.GetDataExportStatus(ctx, service.GetDataExportStatusInput{
		Actor: p1Actor, RequestID: expOut.Request.ID,
	}); stErr != nil {
		t.Fatalf("GetDataExportStatus: %v", stErr)
	}
	if _, dlErr := h.GdprService.DownloadDataExport(ctx, service.DownloadDataExportInput{
		Actor: p1Actor, RequestID: expOut.Request.ID,
	}); dlErr != nil {
		t.Fatalf("DownloadDataExport: %v", dlErr)
	}
	if _, ucErr := h.GdprService.UpdateConsent(ctx, service.UpdateConsentInput{
		Actor: p1Actor, Purpose: domain.ConsentPurposeOptionalCommunityDisplay, Granted: true,
		PolicyVersion: "2026.12-v1", PolicyContentSHA384: expOut.Artifact.PayloadSHA384,
	}); ucErr != nil {
		t.Fatalf("UpdateConsent: %v", ucErr)
	}
	if _, ackErr := h.GdprService.AcknowledgePrivacyPolicy(ctx, service.AcknowledgePrivacyPolicyInput{
		Actor: p1Actor, PolicyVersion: "2026.12-v2", PolicyContentSHA384: expOut.Artifact.PayloadSHA384,
	}); ackErr != nil {
		t.Fatalf("AcknowledgePrivacyPolicy: %v", ackErr)
	}
	if _, restErr := h.GdprService.RestrictProcessing(ctx, service.RestrictProcessingInput{
		Actor: p1Actor, Ground: domain.ProcessingRestrictionGroundAccuracyContested, Statement: "Review",
	}); restErr != nil {
		t.Fatalf("RestrictProcessing: %v", restErr)
	}
	p1Priv, err := h.AuthService.Login(ctx, service.LoginInput{Email: "tk-p1@example.org", Password: "Player1Pass!2026"})
	if err != nil {
		t.Fatalf("Login(p1 restricted): %v", err)
	}
	p1PrivActor := service.Actor{UserID: player1ID, Role: domain.RolePlayer, SessionID: p1Priv.Tokens.SessionID}
	if _, liftErr := h.GdprService.LiftProcessingRestriction(ctx, service.LiftProcessingRestrictionInput{Actor: p1PrivActor}); liftErr != nil {
		t.Fatalf("LiftProcessingRestriction: %v", liftErr)
	}
	p1Full2, err := h.AuthService.Login(ctx, service.LoginInput{Email: "tk-p1@example.org", Password: "Player1Pass!2026"})
	if err != nil {
		t.Fatalf("Login(p1 active): %v", err)
	}
	p1Full2Actor := service.Actor{UserID: player1ID, Role: domain.RolePlayer, SessionID: p1Full2.Tokens.SessionID}
	if _, objErr := h.GdprService.SubmitProcessingObjection(ctx, service.SubmitProcessingObjectionInput{
		Actor: p1Full2Actor, Scope: domain.ObjectionScopeSessionSecurityMetadata, Statement: "Opt out",
	}); objErr != nil {
		t.Fatalf("SubmitProcessingObjection: %v", objErr)
	}
	eraseOut, err := h.GdprService.RequestAccountErasure(ctx, service.RequestAccountErasureInput{
		Actor: p1Full2Actor, CurrentPassword: "Player1Pass!2026", ConfirmIrreversible: true,
	})
	if err != nil {
		t.Fatalf("RequestAccountErasure: %v", err)
	}
	h.Advance(8 * 24 * time.Hour)
	adminChal2, err := h.AuthService.Login(ctx, service.LoginInput{Email: "tk-boot-admin@example.org", Password: "RotatedAdminPass!2027"})
	if err != nil {
		t.Fatalf("Login(admin MFA #2): %v", err)
	}
	code2, _, err := h.TOTPEngine.GenerateCode(totpSec, h.Now())
	if err != nil {
		t.Fatalf("GenerateCode #2: %v", err)
	}
	adminVerified2, err := h.AuthService.VerifyMFA(ctx, service.VerifyMFAInput{
		MFAChallengeToken: adminChal2.MFAChallengeToken, Method: domain.MFAMethodTOTP, TOTPCode: code2,
	})
	if err != nil {
		t.Fatalf("VerifyMFA(admin #2): %v", err)
	}
	mfaAt2 := h.Now()
	adminActor = service.Actor{
		UserID: adminID, Role: domain.RoleSystemAdmin, SessionID: adminVerified2.Tokens.SessionID, MFAVerified: true, MFAVerifiedAt: &mfaAt2,
	}
	if _, execErr := h.GdprService.ExecuteScheduledErasure(ctx, service.ExecuteScheduledErasureInput{
		Actor: &adminActor, RequestID: eraseOut.Request.ID,
	}); execErr != nil {
		t.Fatalf("ExecuteScheduledErasure: %v", execErr)
	}
	if _, recAckErr := h.GdprService.RecordRecipientErasureAck(ctx, service.RecordRecipientErasureAckInput{
		RequestID: eraseOut.Request.ID, UserID: player1ID, RecipientService: "website-service", Status: domain.GdprRecipientAckStatusAcknowledged, RecipientServiceVersion: "0.1.0",
	}); recAckErr != nil {
		t.Fatalf("RecordRecipientErasureAck: %v", recAckErr)
	}
	if _, admListErr := h.GdprService.AdminListGdprRequests(ctx, service.AdminListGdprRequestsInput{Actor: adminActor, Limit: 10}); admListErr != nil {
		t.Fatalf("AdminListGdprRequests: %v", admListErr)
	}
	if _, banErr := h.RoleGovernanceService.BanUser(ctx, service.BanUserInput{
		Actor: adminActor, TargetUserID: player2ID, Reason: "Test ban",
	}); banErr != nil {
		t.Fatalf("BanUser: %v", banErr)
	}
	if _, unbanErr := h.RoleGovernanceService.UnbanUser(ctx, service.UnbanUserInput{
		Actor: adminActor, TargetUserID: player2ID, LiftReason: "Lift test ban",
	}); unbanErr != nil {
		t.Fatalf("UnbanUser: %v", unbanErr)
	}
}

func TestMemoryStoreEmailVerificationLockoutSeatTransferAndSweep(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := testkit.NewHarness(t, "testkit-extra-kid", func(c *svccfg.Config) {
		c.AuthPolicy.RequireEmailVerification = true
		c.AuthPolicy.RequireAdminMFA = false
		c.AuthPolicy.RequireGMMFA = false
		c.AuthPolicy.MaxFailedLoginAttempts = 2
		c.AuthPolicy.LockoutDuration = 5 * time.Minute
	})

	// 1. Register with email verification required -> VerifyEmail -> UpdateProfile -> Lockout -> Reset.
	policyDigest := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	reg1, err := h.AuthService.Register(ctx, service.RegisterInput{
		Email: "tk-verify1@example.org", Password: "VerifyPass1!2026", DisplayName: "V1",
		Role:                 domain.RolePlayer,
		PrivacyPolicyVersion: "2026.12-v1", PrivacyPolicyContentSHA384: policyDigest, AgeThresholdAttested: true,
	})
	if err != nil {
		t.Fatalf("Register(v1): %v", err)
	}
	if _, verErr := h.AuthService.VerifyEmail(ctx, service.VerifyEmailInput{
		VerificationToken: h.Store.LastVerifyToken(),
	}); verErr != nil {
		t.Fatalf("VerifyEmail: %v", verErr)
	}
	// Trigger lockout after 2 failed logins.
	if _, err1 := h.AuthService.Login(ctx, service.LoginInput{Email: "tk-verify1@example.org", Password: "WrongPassword!1"}); err1 == nil {
		t.Fatal("expected failed login #1")
	}
	if _, err2 := h.AuthService.Login(ctx, service.LoginInput{Email: "tk-verify1@example.org", Password: "WrongPassword!2"}); err2 == nil {
		t.Fatal("expected failed login #2")
	}
	if _, lockedErr := h.AuthService.Login(ctx, service.LoginInput{Email: "tk-verify1@example.org", Password: "VerifyPass1!2026"}); lockedErr == nil {
		t.Fatal("expected lockout error")
	}
	h.Advance(6 * time.Minute)
	v1Login, err := h.AuthService.Login(ctx, service.LoginInput{Email: "tk-verify1@example.org", Password: "VerifyPass1!2026"})
	if err != nil {
		t.Fatalf("Login(post-lockout): %v", err)
	}
	v1Actor := service.Actor{UserID: reg1.User.ID, Role: domain.RolePlayer, SessionID: v1Login.Tokens.SessionID}
	if _, profErr := h.UserService.UpdateProfile(ctx, service.UpdateProfileInput{Actor: v1Actor, DisplayName: "V1 Renamed"}); profErr != nil {
		t.Fatalf("UpdateProfile: %v", profErr)
	}

	// 2. Art. 16 verified email change flow through MemoryStore.
	if _, ecErr := h.UserService.RequestEmailChange(ctx, service.RequestEmailChangeInput{
		Actor: v1Actor, NewEmail: "tk-verify1-new@example.org", CurrentPassword: "VerifyPass1!2026",
	}); ecErr != nil {
		t.Fatalf("RequestEmailChange: %v", ecErr)
	}
	if _, evErr := h.UserService.ConfirmEmailChange(ctx, service.ConfirmEmailChangeInput{
		Actor: v1Actor, ChangeToken: h.Store.LastEmailChangeToken(),
	}); evErr != nil {
		t.Fatalf("ConfirmEmailChange: %v", evErr)
	}
	if h.Store.EmailChangeSentCount() != 1 || h.Store.EmailChangeSecurityNoticeCount() != 1 {
		t.Fatal("expected email change verification and security notice counts == 1")
	}

	// 3. Governance: ListGmPromotionRequests, Pause -> ArchivePausedGroup, TransferCharacterSeat, and ResetAdminMFAForBreakGlass.
	adminID := h.SeedDirectUser(t, "tk-adm2@example.org", "AdmPass!2026", "Adm2", domain.RoleSystemAdmin, domain.AccountStatusActive, false)
	admLogin, err := h.AuthService.Login(ctx, service.LoginInput{Email: "tk-adm2@example.org", Password: "AdmPass!2026"})
	if err != nil {
		t.Fatalf("Login(adm2): %v", err)
	}
	totpSec, _ := h.EnrollAndConfirmTOTP(ctx, t, service.Actor{UserID: adminID, Role: domain.RoleSystemAdmin, SessionID: admLogin.Tokens.SessionID})
	h.Advance(31 * time.Second)
	admChal, err := h.AuthService.Login(ctx, service.LoginInput{Email: "tk-adm2@example.org", Password: "AdmPass!2026"})
	if err != nil {
		t.Fatalf("Login(adm2 mfa): %v", err)
	}
	code, _, err := h.TOTPEngine.GenerateCode(totpSec, h.Now())
	if err != nil {
		t.Fatalf("GenerateCode: %v", err)
	}
	admVer, err := h.AuthService.VerifyMFA(ctx, service.VerifyMFAInput{MFAChallengeToken: admChal.MFAChallengeToken, Method: domain.MFAMethodTOTP, TOTPCode: code})
	if err != nil {
		t.Fatalf("VerifyMFA(adm2): %v", err)
	}
	mfaAt := h.Now()
	adminActor := service.Actor{UserID: adminID, Role: domain.RoleSystemAdmin, SessionID: admVer.Tokens.SessionID, MFAVerified: true, MFAVerifiedAt: &mfaAt}

	gmID := h.SeedDirectUser(t, "tk-gm2@example.org", "Gm2Pass!2026", "GM2", domain.RoleGameMaster, domain.AccountStatusActive, false)
	p2ID := h.SeedDirectUser(t, "tk-p3@example.org", "P3Pass!2026", "P3", domain.RolePlayer, domain.AccountStatusActive, false)
	gmLogin, err := h.AuthService.Login(ctx, service.LoginInput{Email: "tk-gm2@example.org", Password: "Gm2Pass!2026"})
	if err != nil {
		t.Fatalf("Login(gm2): %v", err)
	}
	gmActor := service.Actor{UserID: gmID, Role: domain.RoleGameMaster, SessionID: gmLogin.Tokens.SessionID}
	p2Login, err := h.AuthService.Login(ctx, service.LoginInput{Email: "tk-p3@example.org", Password: "P3Pass!2026"})
	if err != nil {
		t.Fatalf("Login(p3): %v", err)
	}
	p2Actor := service.Actor{UserID: p2ID, Role: domain.RolePlayer, SessionID: p2Login.Tokens.SessionID}

	if _, promoErr := h.RoleGovernanceService.RequestGmPromotion(ctx, service.RequestGmPromotionInput{
		Actor: v1Actor, TargetGMUserID: gmID, RequestNote: "List test",
	}); promoErr != nil {
		t.Fatalf("RequestGmPromotion: %v", promoErr)
	}
	if promos, listErr := h.RoleGovernanceService.ListGmPromotionRequests(ctx, service.ListGmPromotionRequestsInput{
		Actor: gmActor, PageSize: 10,
	}); listErr != nil || len(promos.Requests) != 1 {
		t.Fatalf("ListGmPromotionRequests = (%+v, %v)", promos, listErr)
	}

	sd := domain.SimDate{Year: 1935, Month: 1, Day: 1}
	grpOut, err := h.GroupService.CreateGroup(ctx, service.CreateGroupInput{Actor: gmActor, Name: "Seat Group", SimStartDate: &sd})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	charID, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID: %v", err)
	}
	inv1, err := h.GroupService.CreateInvitation(ctx, service.CreateInvitationInput{Actor: gmActor, GroupID: grpOut.Group.ID, InviteeUserID: &reg1.User.ID})
	if err != nil {
		t.Fatalf("CreateInvitation(1): %v", err)
	}
	if _, accErr := h.GroupService.AcceptInvitation(ctx, service.AcceptInvitationInput{Actor: v1Actor, InviteToken: inv1.InviteToken}); accErr != nil {
		t.Fatalf("AcceptInvitation(1): %v", accErr)
	}
	inv2, err := h.GroupService.CreateInvitation(ctx, service.CreateInvitationInput{Actor: gmActor, GroupID: grpOut.Group.ID, InviteeUserID: &p2ID})
	if err != nil {
		t.Fatalf("CreateInvitation(2): %v", err)
	}
	if _, accErr := h.GroupService.AcceptInvitation(ctx, service.AcceptInvitationInput{Actor: p2Actor, InviteToken: inv2.InviteToken}); accErr != nil {
		t.Fatalf("AcceptInvitation(2): %v", accErr)
	}
	char2ID, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID(2): %v", err)
	}
	if _, selErr := h.GroupService.SelectGroupCharacter(ctx, service.SelectGroupCharacterInput{Actor: v1Actor, GroupID: grpOut.Group.ID, CharacterID: charID}); selErr != nil {
		t.Fatalf("SelectGroupCharacter(1): %v", selErr)
	}
	if _, selErr := h.GroupService.SelectGroupCharacter(ctx, service.SelectGroupCharacterInput{Actor: p2Actor, GroupID: grpOut.Group.ID, CharacterID: char2ID}); selErr != nil {
		t.Fatalf("SelectGroupCharacter(2): %v", selErr)
	}
	if _, stErr := h.GroupService.StartGroup(ctx, service.StartGroupInput{Actor: gmActor, GroupID: grpOut.Group.ID, SimStartDate: &sd}); stErr != nil {
		t.Fatalf("StartGroup: %v", stErr)
	}
	if _, trErr := h.Store.TransferCharacterSeat(ctx, nil, grpOut.Group.ID, charID, reg1.User.ID, p2ID, false, h.Now()); trErr != nil {
		t.Fatalf("TransferCharacterSeat: %v", trErr)
	}
	if _, revErr := h.RoleGovernanceService.RevokeGameMasterRole(ctx, service.RevokeGameMasterRoleInput{
		Actor: adminActor, TargetUserID: gmID, Rationale: "Pause for archive",
	}); revErr != nil {
		t.Fatalf("RevokeGameMasterRole: %v", revErr)
	}
	if _, archErr := h.RoleGovernanceService.ArchivePausedGroup(ctx, service.ArchivePausedGroupInput{
		Actor: adminActor, GroupID: grpOut.Group.ID, Rationale: "Archive paused",
	}); archErr != nil {
		t.Fatalf("ArchivePausedGroup: %v", archErr)
	}

	// 4. GDPR sweeper + Store helper methods (PurgeExportArtifactForTest, SeedOpenGdprRequestForTest, CountActiveGroups, WithTx error rollback).
	if cnt, cntErr := h.Store.CountActiveGroups(ctx, nil); cntErr != nil || cnt != 0 {
		t.Fatalf("CountActiveGroups = (%d, %v)", cnt, cntErr)
	}
	if _, swErr := h.GdprSweeper.RunOnce(ctx); swErr != nil {
		t.Fatalf("GdprSweeper.RunOnce: %v", swErr)
	}
	if _, drErr := h.GdprSweeper.DryRunOnce(ctx); drErr != nil {
		t.Fatalf("GdprSweeper.DryRunOnce: %v", drErr)
	}
	seedReqID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7: %v", err)
	}
	h.Store.SeedOpenGdprRequestForTest(repository.StoredGdprRequest{
		ID: seedReqID, UserID: reg1.User.ID, Type: domain.GdprRequestTypeObjection, Status: domain.GdprRequestStatusPending,
		RequestedByActorID: reg1.User.ID, RequestedAt: h.Now(), DueAt: h.Now().Add(30 * 24 * time.Hour),
	})
	h.Store.PurgeExportArtifactForTest(seedReqID, h.Now())
	wantRbErr := errors.New("tx rollback test")
	if rbErr := h.Store.WithTx(ctx, pgx.Serializable, func(context.Context, pgx.Tx) error { return wantRbErr }); !errors.Is(rbErr, wantRbErr) {
		t.Fatalf("WithTx rollback err = %v, want %v", rbErr, wantRbErr)
	}
}
