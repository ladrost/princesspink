// SPDX-License-Identifier: BSD-3-Clause

package service_test

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"slices"
	"testing"
	"time"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
	"github.com/ladrost/princesspink/services/user-admin/internal/testkit"
)

func hasOutboxSubject(h *testkit.Harness, subject string) bool {
	return slices.Contains(h.Store.OutboxSubjects(), subject)
}

func newTestAdminStepUpFunc(
	ctx context.Context,
	t *testing.T,
	h *testkit.Harness,
	email string,
	password string,
	displayName string,
) func() service.Actor {
	t.Helper()
	adminID := h.SeedDirectUser(t, email, password, displayName, domain.RoleSystemAdmin, domain.AccountStatusActive, false)
	adminLogin, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:    email,
		Password: password,
	})
	if err != nil {
		t.Fatalf("Admin Login: %v", err)
	}
	adminSecret, confirmOut := h.EnrollAndConfirmTOTP(ctx, t, service.Actor{
		UserID:    adminID,
		Role:      domain.RoleSystemAdmin,
		SessionID: adminLogin.Tokens.SessionID,
	})
	adminSessID := adminLogin.Tokens.SessionID
	if confirmOut.UpgradedTokens != nil {
		adminSessID = confirmOut.UpgradedTokens.SessionID
	}

	return func() service.Actor {
		h.Advance(time.Minute)
		code, _, genErr := h.TOTPEngine.GenerateCode(adminSecret, h.Now())
		if genErr != nil {
			t.Fatalf("GenerateCode(admin): %v", genErr)
		}
		baseActor := service.Actor{UserID: adminID, Role: domain.RoleSystemAdmin, SessionID: adminSessID}
		stepOut, stepErr := h.AuthService.VerifyMFA(ctx, service.VerifyMFAInput{
			Actor:    &baseActor,
			Method:   domain.MFAMethodTOTP,
			TOTPCode: code,
		})
		if stepErr != nil {
			t.Fatalf("VerifyMFA(step-up): %v", stepErr)
		}
		adminSessID = stepOut.Tokens.SessionID
		return service.Actor{
			UserID:        adminID,
			Role:          domain.RoleSystemAdmin,
			SessionID:     adminSessID,
			MFAVerified:   true,
			MFAVerifiedAt: &stepOut.MFAVerifiedAt,
		}
	}
}

func TestGdprErasureGracePeriodCancellationAndPrivacyOnlyScope(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := testkit.NewHarness(t, "gdpr-erasure-grace-kid-1", nil)

	adminActor := bootstrapAndOnboardAdmin(t, h, "admin.grace@example.org", "AdminPass!123456")

	gmUser, gmTok := registerAndLoginTestUser(t, h, "gm.grace@example.org", "GmStrongPass!123", "Grace GM")
	gmFullActor := service.Actor{
		UserID:    gmUser.ID,
		Role:      domain.RolePlayer,
		SessionID: gmTok.SessionID,
	}
	if _, err := h.RoleGovernanceService.NominateInitialGameMaster(ctx, service.NominateInitialGameMasterInput{
		Actor:              adminActor,
		TargetPlayerUserID: gmUser.ID,
		Rationale:          "Bootstrap initial Game Master for GDPR erasure test",
	}); err != nil {
		t.Fatalf("NominateInitialGameMaster: %v", err)
	}
	gmFullActor.Role = domain.RoleGameMaster

	simStart := domain.SimDate{Year: 1890, Month: 5, Day: 1}
	groupOut, err := h.GroupService.CreateGroup(ctx, service.CreateGroupInput{
		Actor:        gmFullActor,
		Name:         "Grace Dynasty",
		SimStartDate: &simStart,
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}

	charID, err := uuid.NewCharacterID()
	if err != nil {
		t.Fatalf("NewCharacterID: %v", err)
	}
	pUser, pTok := registerAndLoginTestUser(t, h, "player.grace@example.org", "PlayerPass!1234", "Grace Player")
	playerActor := service.Actor{UserID: pUser.ID, Role: domain.RolePlayer, SessionID: pTok.SessionID}

	invOut, err := h.GroupService.CreateInvitation(ctx, service.CreateInvitationInput{
		Actor:         gmFullActor,
		GroupID:       groupOut.Group.ID,
		InviteeUserID: &pUser.ID,
	})
	if err != nil {
		t.Fatalf("CreateInvitation(1): %v", err)
	}
	if _, invErr := h.GroupService.AcceptInvitation(ctx, service.AcceptInvitationInput{
		Actor:       playerActor,
		InviteToken: invOut.InviteToken,
	}); invErr != nil {
		t.Fatalf("AcceptInvitation: %v", invErr)
	}
	if _, selErr := h.GroupService.SelectGroupCharacter(ctx, service.SelectGroupCharacterInput{
		Actor:       playerActor,
		GroupID:     groupOut.Group.ID,
		CharacterID: charID,
	}); selErr != nil {
		t.Fatalf("SelectGroupCharacter: %v", selErr)
	}
	if _, startErr := h.GroupService.StartGroup(ctx, service.StartGroupInput{
		Actor:        gmFullActor,
		GroupID:      groupOut.Group.ID,
		SimStartDate: &simStart,
	}); startErr != nil {
		t.Fatalf("StartGroup: %v", startErr)
	}

	// Open second pending invitation & incoming GM promotion targeting the GM.
	inviteeUser, inviteeTok := registerAndLoginTestUser(t, h, "invitee.grace@example.org", "InviteePass!123", "Grace Invitee")
	if _, inv2Err := h.GroupService.CreateInvitation(ctx, service.CreateInvitationInput{
		Actor:         gmFullActor,
		GroupID:       groupOut.Group.ID,
		InviteeUserID: &inviteeUser.ID,
	}); inv2Err != nil {
		t.Fatalf("CreateInvitation(2): %v", inv2Err)
	}
	if _, promErr := h.RoleGovernanceService.RequestGmPromotion(ctx, service.RequestGmPromotionInput{
		Actor:          service.Actor{UserID: inviteeUser.ID, Role: domain.RolePlayer, SessionID: inviteeTok.SessionID},
		TargetGMUserID: gmUser.ID,
		RequestNote:    "Please promote me before erasure.",
	}); promErr != nil {
		t.Fatalf("RequestGmPromotion: %v", promErr)
	}

	// Enroll TOTP MFA on GM and advance 1m so subsequent TOTP timestep is strictly newer.
	gmSecret, _ := h.EnrollAndConfirmTOTP(ctx, t, gmFullActor)
	h.Advance(time.Minute)
	totpCode, _, err := h.TOTPEngine.GenerateCode(gmSecret, h.Now())
	if err != nil {
		t.Fatalf("GenerateCode: %v", err)
	}

	// Unconfirmed erasure must fail before mutating state.
	if _, badErr := h.GdprService.RequestAccountErasure(ctx, service.RequestAccountErasureInput{
		Actor:               gmFullActor,
		CurrentPassword:     "GmStrongPass!123",
		TOTPCode:            &totpCode,
		ConfirmIrreversible: false,
	}); !errors.Is(badErr, domain.ErrInvalidArgument) {
		t.Fatalf("ConfirmIrreversible=false err = %v, want ErrInvalidArgument", badErr)
	}

	// Phase A: RequestAccountErasure transitions to ERASURE_PENDING, revokes FULL
	// sessions, pauses Group G to PAUSED_NO_GM, cancels open invitations/promotions.
	reqOut, err := h.GdprService.RequestAccountErasure(ctx, service.RequestAccountErasureInput{
		Actor:               gmFullActor,
		CurrentPassword:     "GmStrongPass!123",
		TOTPCode:            &totpCode,
		ConfirmIrreversible: true,
	})
	if err != nil {
		t.Fatalf("RequestAccountErasure: %v", err)
	}
	if reqOut.AccountStatus != domain.AccountStatusErasurePending ||
		reqOut.Request.Status != domain.GdprRequestStatusGracePeriod ||
		reqOut.RevokedSessionCount != 1 ||
		len(reqOut.PausedGroupIDs) != 1 || reqOut.PausedGroupIDs[0] != groupOut.Group.ID {
		t.Fatalf("unexpected RequestAccountErasure output: %+v", reqOut)
	}

	storedGroup, err := h.Store.GetGroupByID(ctx, nil, groupOut.Group.ID)
	if err != nil {
		t.Fatalf("GetGroupByID: %v", err)
	}
	if storedGroup.Status != domain.GroupStatusPausedNoGM {
		t.Fatalf("group status = %s, want PAUSED_NO_GM", storedGroup.Status)
	}
	if !hasOutboxSubject(h, service.SubjectUserGdprErasureRequested) {
		t.Fatal("expected user.gdpr.erasure.requested outbox event")
	}

	// Logging in while ERASURE_PENDING yields MFA challenge -> VerifyMFA returns PRIVACY_ONLY scope.
	privChallenge, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:    "gm.grace@example.org",
		Password: "GmStrongPass!123",
	})
	if err != nil || !privChallenge.MFARequired {
		t.Fatalf("Login(ERASURE_PENDING) = (%+v, %v), want MFA challenge", privChallenge, err)
	}
	h.Advance(time.Minute)
	privCode, _, err := h.TOTPEngine.GenerateCode(gmSecret, h.Now())
	if err != nil {
		t.Fatalf("GenerateCode(priv): %v", err)
	}
	privLogin, err := h.AuthService.VerifyMFA(ctx, service.VerifyMFAInput{
		MFAChallengeToken: privChallenge.MFAChallengeToken,
		Method:            domain.MFAMethodTOTP,
		TOTPCode:          privCode,
	})
	if err != nil {
		t.Fatalf("VerifyMFA(ERASURE_PENDING): %v", err)
	}
	if privLogin.Tokens.Scope != domain.SessionScopePrivacyOnly {
		t.Fatalf("SessionScope = %s, want PRIVACY_ONLY", privLogin.Tokens.Scope)
	}
	privActor := service.Actor{
		UserID:    gmUser.ID,
		Role:      domain.RoleGameMaster,
		SessionID: privLogin.Tokens.SessionID,
	}
	if _, gpErr := h.GroupService.CreateGroup(ctx, service.CreateGroupInput{
		Actor:        privActor,
		Name:         "Blocked Group",
		SimStartDate: &simStart,
	}); !errors.Is(gpErr, domain.ErrPermissionDenied) {
		t.Fatalf("CreateGroup under PRIVACY_ONLY err = %v, want ErrPermissionDenied", gpErr)
	}

	// CancelAccountErasure strictly before execute_after restores ACTIVE.
	h.Advance(12 * time.Hour)
	cancelOut, err := h.GdprService.CancelAccountErasure(ctx, service.CancelAccountErasureInput{
		Actor:     privActor,
		RequestID: &reqOut.Request.ID,
	})
	if err != nil {
		t.Fatalf("CancelAccountErasure: %v", err)
	}
	if cancelOut.AccountStatus != domain.AccountStatusActive ||
		cancelOut.Request.Status != domain.GdprRequestStatusCancelled {
		t.Fatalf("unexpected CancelAccountErasure output: %+v", cancelOut)
	}
	if !hasOutboxSubject(h, service.SubjectUserGdprErasureCancelled) {
		t.Fatal("expected user.gdpr.erasure.cancelled outbox event")
	}

	// Re-request erasure via fresh FULL login and advance past 7d grace period: cancellation must fail.
	h.Advance(time.Minute)
	activeChallenge, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:    "gm.grace@example.org",
		Password: "GmStrongPass!123",
	})
	if err != nil {
		t.Fatalf("Login(ACTIVE): %v", err)
	}
	totpCode2, _, err := h.TOTPEngine.GenerateCode(gmSecret, h.Now())
	if err != nil {
		t.Fatalf("GenerateCode(2): %v", err)
	}
	activeVerified, err := h.AuthService.VerifyMFA(ctx, service.VerifyMFAInput{
		MFAChallengeToken: activeChallenge.MFAChallengeToken,
		Method:            domain.MFAMethodTOTP,
		TOTPCode:          totpCode2,
	})
	if err != nil {
		t.Fatalf("VerifyMFA(ACTIVE): %v", err)
	}
	h.Advance(time.Minute)
	totpCode3, _, err := h.TOTPEngine.GenerateCode(gmSecret, h.Now())
	if err != nil {
		t.Fatalf("GenerateCode(3): %v", err)
	}
	reqOut2, err := h.GdprService.RequestAccountErasure(ctx, service.RequestAccountErasureInput{
		Actor:               service.Actor{UserID: gmUser.ID, Role: domain.RoleGameMaster, SessionID: activeVerified.Tokens.SessionID},
		CurrentPassword:     "GmStrongPass!123",
		TOTPCode:            &totpCode3,
		ConfirmIrreversible: true,
	})
	if err != nil {
		t.Fatalf("RequestAccountErasure(2): %v", err)
	}

	// Attempting scheduled execution BEFORE execute_after must fail.
	if _, earlyErr := h.GdprService.ExecuteScheduledErasure(ctx, service.ExecuteScheduledErasureInput{
		RequestID: reqOut2.Request.ID,
	}); !errors.Is(earlyErr, domain.ErrFailedPrecondition) {
		t.Fatalf("early ExecuteScheduledErasure err = %v, want ErrFailedPrecondition", earlyErr)
	}

	h.Advance(8 * 24 * time.Hour)
	if _, lateCancelErr := h.GdprService.CancelAccountErasure(ctx, service.CancelAccountErasureInput{
		Actor:     service.Actor{UserID: gmUser.ID, Role: domain.RoleGameMaster},
		RequestID: &reqOut2.Request.ID,
	}); !errors.Is(lateCancelErr, domain.ErrFailedPrecondition) {
		t.Fatalf("late CancelAccountErasure err = %v, want ErrFailedPrecondition", lateCancelErr)
	}
}

func TestGdprIrreversibleCryptoShreddingEmailReuseAndRecipientAcks(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := testkit.NewHarness(t, "gdpr-shred-kid-1", nil)

	user, tok := registerAndLoginTestUser(t, h, "shred.target@example.org", "ShredPass!123456", "Shred Target")
	actor := service.Actor{
		UserID:    user.ID,
		Role:      domain.RolePlayer,
		SessionID: tok.SessionID,
	}

	// Enroll MFA + capture pre-erasure ciphertext & export artifact.
	secret, _ := h.EnrollAndConfirmTOTP(ctx, t, actor)
	h.Advance(time.Minute)
	pass := "ShredPass!123456"
	codeExp, _, err := h.TOTPEngine.GenerateCode(secret, h.Now())
	if err != nil {
		t.Fatalf("GenerateCode(export): %v", err)
	}
	expOut, err := h.GdprService.RequestDataExport(ctx, service.RequestDataExportInput{
		Actor:           actor,
		CurrentPassword: &pass,
		TOTPCode:        &codeExp,
	})
	if err != nil {
		t.Fatalf("RequestDataExport: %v", err)
	}
	storedUserBefore, err := h.Store.GetUserByID(ctx, nil, user.ID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	storedArtBefore, err := h.Store.GetExportArtifactByRequestID(ctx, nil, expOut.Request.ID)
	if err != nil {
		t.Fatalf("GetExportArtifactByRequestID: %v", err)
	}
	savedEmailEnc := append([]byte(nil), storedUserBefore.EmailEnc...)
	savedExportPayloadEnc := append([]byte(nil), storedArtBefore.PayloadEnc...)

	// Submit Art. 21 objection before erasure to verify cross-DSR scrubbing/closure.
	objOut, err := h.GdprService.SubmitProcessingObjection(ctx, service.SubmitProcessingObjectionInput{
		Actor:     actor,
		Scope:     domain.ObjectionScopeSessionSecurityMetadata,
		Statement: "Please clear my session telemetry.",
	})
	if err != nil {
		t.Fatalf("SubmitProcessingObjection: %v", err)
	}

	// Schedule erasure and advance past 7d grace period.
	h.Advance(time.Minute)
	codeErase, _, err := h.TOTPEngine.GenerateCode(secret, h.Now())
	if err != nil {
		t.Fatalf("GenerateCode(erasure): %v", err)
	}
	erasureReqOut, err := h.GdprService.RequestAccountErasure(ctx, service.RequestAccountErasureInput{
		Actor:               actor,
		CurrentPassword:     "ShredPass!123456",
		TOTPCode:            &codeErase,
		ConfirmIrreversible: true,
	})
	if err != nil {
		t.Fatalf("RequestAccountErasure: %v", err)
	}

	h.Advance(7*24*time.Hour + time.Minute)
	execOut, err := h.GdprService.ExecuteScheduledErasure(ctx, service.ExecuteScheduledErasureInput{
		RequestID: erasureReqOut.Request.ID,
	})
	if err != nil {
		t.Fatalf("ExecuteScheduledErasure: %v", err)
	}
	if execOut.AccountStatus != domain.AccountStatusDeleted ||
		execOut.Request.Status != domain.GdprRequestStatusCompleted ||
		len(execOut.Request.RecipientAcknowledgments) != len(service.CanonicalGdprRecipientServices) {
		t.Fatalf("unexpected ExecuteScheduledErasure output: %+v", execOut)
	}

	// Verify user_erasure_keys SHREDDED and old ciphertexts permanently undecryptable.
	keyRec, err := h.Store.Get(ctx, nil, user.ID)
	if err != nil || keyRec.Status != domain.ErasureKeyStatusShredded || len(keyRec.WrappedUserDEK) != 0 {
		t.Fatalf("erasure key record = (%+v, %v), want SHREDDED + nil wrapped DEK", keyRec, err)
	}
	if _, decErr := h.ErasureKeyManager().OpenUserPII(ctx, user.ID, uacrypto.PIIColumnUserEmail, user.ID.UUID(), savedEmailEnc); !errors.Is(decErr, uacrypto.ErrUserKeyShredded) {
		t.Fatalf("OpenUserPII(email after shred) err = %v, want ErrUserKeyShredded", decErr)
	}
	if _, decErr := h.ErasureKeyManager().OpenUserPII(ctx, user.ID, uacrypto.PIIColumnGdprExportPayload, storedArtBefore.ID, savedExportPayloadEnc); !errors.Is(decErr, uacrypto.ErrUserKeyShredded) {
		t.Fatalf("OpenUserPII(export after shred) err = %v, want ErrUserKeyShredded", decErr)
	}

	// Verify export payload wiped, MFA/tokens deleted, sessions scrubbed, and prior OBJECTION DSR scrubbed/closed.
	storedArtAfter, err := h.Store.GetExportArtifactByRequestID(ctx, nil, expOut.Request.ID)
	if err != nil || len(storedArtAfter.PayloadEnc) != 0 || storedArtAfter.PurgedAt == nil {
		t.Fatalf("export artifact after erasure = (%+v, %v), want nil payload_enc + purged_at", storedArtAfter, err)
	}
	mfaCreds, credErr := h.Store.ListVerifiedMFACredentials(ctx, nil, user.ID)
	if credErr != nil {
		t.Fatalf("ListVerifiedMFACredentials: %v", credErr)
	}
	if len(mfaCreds) != 0 {
		t.Fatalf("expected 0 MFA credentials after erasure, got %d", len(mfaCreds))
	}
	sessAfter, err := h.Store.GetSessionByID(ctx, nil, tok.SessionID)
	if err != nil || len(sessAfter.IPPrefixEnc) != 0 || len(sessAfter.UserAgentHash) != 0 || sessAfter.RevokedAt == nil {
		t.Fatalf("session after erasure = (%+v, %v), want scrubbed and revoked", sessAfter, err)
	}
	objAfter, err := h.Store.GetGdprRequestByID(ctx, nil, objOut.Request.ID)
	if err != nil || len(objAfter.UserStatementEnc) != 0 || objAfter.Status != domain.GdprRequestStatusCompleted {
		t.Fatalf("prior OBJECTION request after erasure = (%+v, %v), want scrubbed + COMPLETED", objAfter, err)
	}

	// Login with old credentials must fail, while re-registration with the freed email succeeds!
	if _, loginErr := h.AuthService.Login(ctx, service.LoginInput{
		Email:    "shred.target@example.org",
		Password: "ShredPass!123456",
	}); !errors.Is(loginErr, domain.ErrUnauthenticated) {
		t.Fatalf("Login after erasure err = %v, want ErrUnauthenticated", loginErr)
	}
	reUser, _ := registerAndLoginTestUser(t, h, "shred.target@example.org", "NewAccountPass!99", "Reborn Player")
	if reUser.ID == user.ID {
		t.Fatal("expected distinct UserID on re-registration after erasure")
	}

	// Record Art. 19 downstream recipient acknowledgments (ACKNOWLEDGED and invalid rejection).
	ackOut, err := h.GdprService.RecordRecipientErasureAck(ctx, service.RecordRecipientErasureAckInput{
		RequestID:               execOut.Request.ID,
		UserID:                  user.ID,
		RecipientService:        "character-registry",
		Status:                  domain.GdprRecipientAckStatusAcknowledged,
		RecipientServiceVersion: "0.2.0",
	})
	if err != nil || ackOut.Acknowledgment.Status != domain.GdprRecipientAckStatusAcknowledged {
		t.Fatalf("RecordRecipientErasureAck = (%+v, %v)", ackOut, err)
	}
	if _, badAckErr := h.GdprService.RecordRecipientErasureAck(ctx, service.RecordRecipientErasureAckInput{
		RequestID:               execOut.Request.ID,
		UserID:                  user.ID,
		RecipientService:        "unknown-service",
		Status:                  domain.GdprRecipientAckStatusAcknowledged,
		RecipientServiceVersion: "0.1.0",
	}); !errors.Is(badAckErr, domain.ErrInvalidArgument) {
		t.Fatalf("unknown recipient service err = %v, want ErrInvalidArgument", badAckErr)
	}
	if !hasOutboxSubject(h, service.SubjectUserGdprErasureCompleted) {
		t.Fatal("expected user.gdpr.erasure.completed outbox event")
	}
}

func TestGdprImmediateLocalErasureVsProdAndSoleSystemAdminGuard(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	// 1. Sole remaining active SYSTEM_ADMIN cannot self-erase (Art. 17(3)(b)).
	hSole := testkit.NewHarness(t, "gdpr-sole-admin-kid-1", func(cfg *svccfg.Config) {
		cfg.GDPR.ErasureGracePeriod = 0
		cfg.Service.Environment = sharedcfg.EnvironmentLocal
	})
	soleAdminID := hSole.SeedDirectUser(t, "sole.admin@example.org", "SoleAdminPass!1234", "Sole Admin", domain.RoleSystemAdmin, domain.AccountStatusActive, false)
	soleAdminActor := service.Actor{UserID: soleAdminID, Role: domain.RoleSystemAdmin}
	secret, _ := hSole.EnrollAndConfirmTOTP(ctx, t, soleAdminActor)
	hSole.Advance(time.Minute)
	code1, _, err := hSole.TOTPEngine.GenerateCode(secret, hSole.Now())
	if err != nil {
		t.Fatalf("GenerateCode: %v", err)
	}
	if _, soleErr := hSole.GdprService.RequestAccountErasure(ctx, service.RequestAccountErasureInput{
		Actor:                       soleAdminActor,
		CurrentPassword:             "SoleAdminPass!1234",
		TOTPCode:                    &code1,
		ConfirmIrreversible:         true,
		ExecuteImmediatelyIfAllowed: true,
	}); !errors.Is(soleErr, domain.ErrFailedPrecondition) {
		t.Fatalf("sole SYSTEM_ADMIN erasure err = %v, want ErrFailedPrecondition", soleErr)
	}

	// Seed second active SYSTEM_ADMIN -> first admin can now execute immediate local erasure.
	_ = hSole.SeedDirectUser(t, "second.admin@example.org", "SecondAdmin!1234", "Second Admin", domain.RoleSystemAdmin, domain.AccountStatusActive, false)
	hSole.Advance(time.Minute)
	code2, _, err := hSole.TOTPEngine.GenerateCode(secret, hSole.Now())
	if err != nil {
		t.Fatalf("GenerateCode(2): %v", err)
	}
	immOut, err := hSole.GdprService.RequestAccountErasure(ctx, service.RequestAccountErasureInput{
		Actor:                       soleAdminActor,
		CurrentPassword:             "SoleAdminPass!1234",
		TOTPCode:                    &code2,
		ConfirmIrreversible:         true,
		ExecuteImmediatelyIfAllowed: true,
	})
	if err != nil {
		t.Fatalf("RequestAccountErasure(with second admin): %v", err)
	}
	if immOut.AccountStatus != domain.AccountStatusDeleted || immOut.Request.Status != domain.GdprRequestStatusCompleted {
		t.Fatalf("expected immediate DELETED completion in local env, got %+v", immOut)
	}

	// 2. Prod environment MUST never execute immediately even if requested.
	hProd := testkit.NewHarness(t, "gdpr-prod-grace-kid-1", func(cfg *svccfg.Config) {
		cfg.GDPR.ErasureGracePeriod = 0
		cfg.Service.Environment = sharedcfg.EnvironmentProd
	})
	prodUser, prodTok := registerAndLoginTestUser(t, hProd, "prod.user@example.org", "ProdUserPass!123", "Prod User")
	prodOut, err := hProd.GdprService.RequestAccountErasure(ctx, service.RequestAccountErasureInput{
		Actor:                       service.Actor{UserID: prodUser.ID, Role: domain.RolePlayer, SessionID: prodTok.SessionID},
		CurrentPassword:             "ProdUserPass!123",
		ConfirmIrreversible:         true,
		ExecuteImmediatelyIfAllowed: true,
	})
	if err != nil {
		t.Fatalf("prod RequestAccountErasure: %v", err)
	}
	if prodOut.AccountStatus != domain.AccountStatusErasurePending || prodOut.Request.Status != domain.GdprRequestStatusGracePeriod {
		t.Fatalf("prod environment must stay in ERASURE_PENDING/GRACE_PERIOD, got %+v", prodOut)
	}
}

func TestGdprBannedUserArt17HoldAndSweeperExpiry(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := testkit.NewHarness(t, "gdpr-banned-hold-kid-1", nil)

	adminStepUp := newTestAdminStepUpFunc(ctx, t, h, "admin.banned@example.org", "AdminPass!123456", "Admin Ban")

	bannedUser, _ := registerAndLoginTestUser(t, h, "banned.subject@example.org", "BannedPass!12345", "Banned Subject")
	h.Advance(time.Minute)
	freshAdmin := adminStepUp()
	if _, banErr := h.RoleGovernanceService.BanUser(ctx, service.BanUserInput{
		Actor:        freshAdmin,
		TargetUserID: bannedUser.ID,
		Reason:       "Repeated abuse of simulation rate limits",
	}); banErr != nil {
		t.Fatalf("BanUser: %v", banErr)
	}

	// Stale > 5 min MFA step-up must be rejected by AdminFulfillBannedUserDsr.
	h.Advance(6 * time.Minute)
	if _, staleErr := h.GdprService.AdminFulfillBannedUserDsr(ctx, service.AdminFulfillBannedUserDsrInput{
		Actor:                 freshAdmin,
		TargetUserID:          bannedUser.ID,
		RequestType:           domain.GdprRequestTypeAccessExport,
		VerificationReference: "TICKET-OFFLINE-8821",
		Rationale:             "Verified offline identity for Art. 15 export",
	}); !errors.Is(staleErr, domain.ErrUnauthenticated) {
		t.Fatalf("stale MFA AdminFulfillBannedUserDsr err = %v, want ErrUnauthenticated", staleErr)
	}

	// Fresh MFA step-up fulfills BANNED ACCESS_EXPORT without leaking raw ticket ID into audit_logs.
	h.Advance(time.Minute)
	freshAdmin = adminStepUp()
	bannedExpOut, err := h.GdprService.AdminFulfillBannedUserDsr(ctx, service.AdminFulfillBannedUserDsrInput{
		Actor:                 freshAdmin,
		TargetUserID:          bannedUser.ID,
		RequestType:           domain.GdprRequestTypeAccessExport,
		VerificationReference: "TICKET-OFFLINE-8821",
		Rationale:             "Verified offline identity for Art. 15 export",
	})
	if err != nil {
		t.Fatalf("AdminFulfillBannedUserDsr(ACCESS_EXPORT): %v", err)
	}
	if bannedExpOut.AccountStatus != domain.AccountStatusBanned || bannedExpOut.ExportArtifact == nil {
		t.Fatalf("unexpected banned export output: %+v", bannedExpOut)
	}

	// Verify audit_logs hashed VerificationReference as SHA-384 and never stored plaintext ticket.
	expectedDigest := sha512.Sum384([]byte("TICKET-OFFLINE-8821"))
	expectedHex := hex.EncodeToString(expectedDigest[:])
	foundDigest := false
	for _, a := range h.Store.Audits() {
		if a.Action == "USER_GDPR_BANNED_DSR_FULFILLED" {
			if got := a.Metadata["verification_ref_sha384"]; got == expectedHex {
				foundDigest = true
			}
		}
	}
	if !foundDigest {
		t.Fatal("expected verification_ref_sha384 digest in USER_GDPR_BANNED_DSR_FULFILLED audit metadata")
	}

	// Fresh MFA step-up fulfills BANNED ERASURE under Art. 17(3)(e) bounded 365d hold.
	h.Advance(time.Minute)
	freshAdmin = adminStepUp()
	bannedEraseOut, err := h.GdprService.AdminFulfillBannedUserDsr(ctx, service.AdminFulfillBannedUserDsrInput{
		Actor:                 freshAdmin,
		TargetUserID:          bannedUser.ID,
		RequestType:           domain.GdprRequestTypeErasure,
		VerificationReference: "TICKET-OFFLINE-8822",
		Rationale:             "Verified offline Art. 17 erasure with bounded 365d abuse-prevention hold",
	})
	if err != nil {
		t.Fatalf("AdminFulfillBannedUserDsr(ERASURE): %v", err)
	}
	if bannedEraseOut.AccountStatus != domain.AccountStatusDeleted ||
		bannedEraseOut.Request.Status != domain.GdprRequestStatusPartiallyRetainedLegalHold ||
		bannedEraseOut.Request.LegalHoldBasis == nil ||
		*bannedEraseOut.Request.LegalHoldBasis != domain.LegalHoldBasisArt173EAbusePrevention {
		t.Fatalf("unexpected banned erasure output: %+v", bannedEraseOut)
	}

	// At 364 days: sweep must preserve the Art. 17(3)(e) ban hold.
	h.Advance(364 * 24 * time.Hour)
	repBefore, err := h.GdprSweeper.RunOnce(ctx)
	if err != nil {
		t.Fatalf("GdprSweeper.RunOnce(364d): %v", err)
	}
	if repBefore.ClearedExpiredBanHolds != 0 {
		t.Fatalf("ClearedExpiredBanHolds at 364d = %d, want 0", repBefore.ClearedExpiredBanHolds)
	}

	// Past 365 days: sweep clears user_bans retention_expires_at and scrubs ban reason.
	h.Advance(2 * 24 * time.Hour)
	repAfter, err := h.GdprSweeper.RunOnce(ctx)
	if err != nil {
		t.Fatalf("GdprSweeper.RunOnce(366d): %v", err)
	}
	if repAfter.ClearedExpiredBanHolds != 1 {
		t.Fatalf("ClearedExpiredBanHolds at 366d = %d, want 1", repAfter.ClearedExpiredBanHolds)
	}
}

func TestGdprRestrictionObjectionRectificationAdminOversightAndSweeper(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := testkit.NewHarness(t, "gdpr-rights-sweep-kid-1", nil)

	bootAdminActor := bootstrapAndOnboardAdmin(t, h, "admin.rights@example.org", "AdminPass!123456")

	// Also create a second active SYSTEM_ADMIN with known TOTP secret for repeated step-ups.
	stepUpAdmin := newTestAdminStepUpFunc(ctx, t, h, "admin.rights.stepup@example.org", "AdminPass!123456", "Admin StepUp")

	gmUser, gmTok := registerAndLoginTestUser(t, h, "gm.rights@example.org", "GmRightsPass!123", "Rights GM")
	if _, nomErr := h.RoleGovernanceService.NominateInitialGameMaster(ctx, service.NominateInitialGameMasterInput{
		Actor:              bootAdminActor,
		TargetPlayerUserID: gmUser.ID,
		Rationale:          "Initial GM for Art. 18 restriction test",
	}); nomErr != nil {
		t.Fatalf("NominateInitialGameMaster: %v", nomErr)
	}
	gmActor := service.Actor{UserID: gmUser.ID, Role: domain.RoleGameMaster, SessionID: gmTok.SessionID}
	simStart := domain.SimDate{Year: 1910, Month: 1, Day: 1}
	grpOut, err := h.GroupService.CreateGroup(ctx, service.CreateGroupInput{
		Actor:        gmActor,
		Name:         "Restricted Dynasty",
		SimStartDate: &simStart,
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	charID, charErr := uuid.NewCharacterID()
	if charErr != nil {
		t.Fatalf("NewCharacterID: %v", charErr)
	}
	pUser, pTok := registerAndLoginTestUser(t, h, "member.rights@example.org", "MemberPass!1234", "Rights Member")
	pActor := service.Actor{UserID: pUser.ID, Role: domain.RolePlayer, SessionID: pTok.SessionID}
	inv, invErr := h.GroupService.CreateInvitation(ctx, service.CreateInvitationInput{Actor: gmActor, GroupID: grpOut.Group.ID, InviteeUserID: &pUser.ID})
	if invErr != nil {
		t.Fatalf("CreateInvitation: %v", invErr)
	}
	if _, accErr := h.GroupService.AcceptInvitation(ctx, service.AcceptInvitationInput{Actor: pActor, InviteToken: inv.InviteToken}); accErr != nil {
		t.Fatalf("AcceptInvitation: %v", accErr)
	}
	if _, selErr := h.GroupService.SelectGroupCharacter(ctx, service.SelectGroupCharacterInput{Actor: pActor, GroupID: grpOut.Group.ID, CharacterID: charID}); selErr != nil {
		t.Fatalf("SelectGroupCharacter: %v", selErr)
	}
	if _, startErr := h.GroupService.StartGroup(ctx, service.StartGroupInput{Actor: gmActor, GroupID: grpOut.Group.ID, SimStartDate: &simStart}); startErr != nil {
		t.Fatalf("StartGroup: %v", startErr)
	}

	// 1. Art. 18 RestrictProcessing: revokes FULL sessions, pauses Group, restricts to PRIVACY_ONLY.
	restrOut, err := h.GdprService.RestrictProcessing(ctx, service.RestrictProcessingInput{
		Actor:     gmActor,
		Ground:    domain.ProcessingRestrictionGroundAccuracyContested,
		Statement: "Contesting governance metadata accuracy",
	})
	if err != nil {
		t.Fatalf("RestrictProcessing: %v", err)
	}
	if restrOut.AccountStatus != domain.AccountStatusRestricted ||
		len(restrOut.PausedGroupIDs) != 1 ||
		restrOut.RevokedSessionCount != 1 {
		t.Fatalf("unexpected RestrictProcessing output: %+v", restrOut)
	}

	// Admin controller-initiated lift requires rationale and fresh MFA.
	h.Advance(time.Minute)
	freshAdmin := stepUpAdmin()
	if _, badLift := h.GdprService.LiftProcessingRestriction(ctx, service.LiftProcessingRestrictionInput{
		Actor:        freshAdmin,
		TargetUserID: &gmUser.ID,
	}); !errors.Is(badLift, domain.ErrInvalidArgument) {
		t.Fatalf("admin LiftProcessingRestriction without prior notice rationale err = %v, want ErrInvalidArgument", badLift)
	}

	liftOut, err := h.GdprService.LiftProcessingRestriction(ctx, service.LiftProcessingRestrictionInput{
		Actor:                freshAdmin,
		TargetUserID:         &gmUser.ID,
		PriorNoticeRationale: "Art. 18(3) prior notice delivered on verified accuracy confirmation.",
	})
	if err != nil || liftOut.AccountStatus != domain.AccountStatusActive || liftOut.Request == nil || liftOut.Request.Status != domain.GdprRequestStatusCompleted {
		t.Fatalf("LiftProcessingRestriction = (%+v, %v)", liftOut, err)
	}
	if !hasOutboxSubject(h, service.SubjectUserGdprProcessingRestrictionLifted) {
		t.Fatal("expected user.gdpr.processing_restriction_lifted event")
	}

	// 2. Art. 21 SubmitProcessingObjection with interim restriction + Art. 16 contested review.
	p2User, p2Tok := registerAndLoginTestUser(t, h, "objector@example.org", "ObjectorPass!123", "Objector User")
	p2Actor := service.Actor{UserID: p2User.ID, Role: domain.RolePlayer, SessionID: p2Tok.SessionID}

	objOut, err := h.GdprService.SubmitProcessingObjection(ctx, service.SubmitProcessingObjectionInput{
		Actor:                     p2Actor,
		Scope:                     domain.ObjectionScopeGovernanceAuditInterest,
		Statement:                 "Objecting to non-essential governance interest logging.",
		RequestInterimRestriction: true,
	})
	if err != nil || objOut.AccountStatus != domain.AccountStatusRestricted || objOut.Request.Type != domain.GdprRequestTypeObjection {
		t.Fatalf("SubmitProcessingObjection = (%+v, %v)", objOut, err)
	}
	if !hasOutboxSubject(h, service.SubjectUserGdprObjectionSubmitted) {
		t.Fatal("expected user.gdpr.objection.submitted event")
	}

	// Interim restriction revoked p2Actor's FULL session; logging back in yields PRIVACY_ONLY scope.
	p2PrivLogin, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:    "objector@example.org",
		Password: "ObjectorPass!123",
	})
	if err != nil || p2PrivLogin.Tokens.Scope != domain.SessionScopePrivacyOnly {
		t.Fatalf("Login(after interim restriction) = (%+v, %v), want PRIVACY_ONLY", p2PrivLogin, err)
	}
	p2PrivActor := service.Actor{UserID: p2User.ID, Role: domain.RolePlayer, SessionID: p2PrivLogin.Tokens.SessionID}

	rectOut, err := h.GdprService.RequestRectificationReview(ctx, service.RequestRectificationReviewInput{
		Actor:                     p2PrivActor,
		ContestedField:            "role_history",
		Statement:                 "Please inspect my promotion request history log.",
		RequestInterimRestriction: false,
	})
	if err != nil || rectOut.Request.Type != domain.GdprRequestTypeRectification {
		t.Fatalf("RequestRectificationReview = (%+v, %v)", rectOut, err)
	}

	// Self-list and AdminListGdprRequests cursor checks.
	listOut, err := h.GdprService.ListGdprRequests(ctx, service.ListGdprRequestsInput{
		Actor: p2PrivActor,
		Limit: 1,
	})
	if err != nil || len(listOut.Requests) != 1 || !listOut.HasMore || listOut.NextCursor == nil {
		t.Fatalf("ListGdprRequests(page1) = (%+v, %v)", listOut, err)
	}
	listOut2, err := h.GdprService.ListGdprRequests(ctx, service.ListGdprRequestsInput{
		Actor:  p2PrivActor,
		Cursor: listOut.NextCursor,
		Limit:  5,
	})
	if err != nil || len(listOut2.Requests) != 1 || listOut2.HasMore {
		t.Fatalf("ListGdprRequests(page2) = (%+v, %v)", listOut2, err)
	}

	// 3. AdminExtendGdprDeadline (>90d rejected, <=90d succeeds) + AdminResolveGdprRequest.
	h.Advance(time.Minute)
	freshAdmin = stepUpAdmin()
	if _, overErr := h.GdprService.AdminExtendGdprDeadline(ctx, service.AdminExtendGdprDeadlineInput{
		Actor:         freshAdmin,
		RequestID:     objOut.Request.ID,
		ExtendedDueAt: objOut.Request.RequestedAt.Add(95 * 24 * time.Hour),
		Rationale:     "Exceeds statutory 90-day limit",
	}); !errors.Is(overErr, domain.ErrInvalidArgument) {
		t.Fatalf("AdminExtendGdprDeadline(>90d) err = %v, want ErrInvalidArgument", overErr)
	}

	extDue := objOut.Request.RequestedAt.Add(60 * 24 * time.Hour)
	extOut, err := h.GdprService.AdminExtendGdprDeadline(ctx, service.AdminExtendGdprDeadlineInput{
		Actor:         freshAdmin,
		RequestID:     objOut.Request.ID,
		ExtendedDueAt: extDue,
		Rationale:     "Complex multi-service Art. 12(3) verification required",
	})
	if err != nil || extOut.Request.ExtendedDueAt == nil || !extOut.Request.ExtendedDueAt.Equal(extDue) {
		t.Fatalf("AdminExtendGdprDeadline = (%+v, %v)", extOut, err)
	}

	resOut, err := h.GdprService.AdminResolveGdprRequest(ctx, service.AdminResolveGdprRequestInput{
		Actor:            freshAdmin,
		RequestID:        rectOut.Request.ID,
		ResolutionStatus: domain.GdprRequestStatusCompleted,
		Rationale:        "Reviewed and confirmed governance history record",
	})
	if err != nil || resOut.Request.Status != domain.GdprRequestStatusCompleted {
		t.Fatalf("AdminResolveGdprRequest = (%+v, %v)", resOut, err)
	}
	if !hasOutboxSubject(h, service.SubjectUserGdprRequestResolved) {
		t.Fatal("expected user.gdpr.request.resolved event")
	}

	if got := h.SLAMetrics.TransitionCount(domain.GdprRequestTypeObjection, domain.GdprRequestStatusPending); got == 0 {
		t.Fatal("expected recorded OBJECTION:PENDING metric transition")
	}
	if got := h.SLAMetrics.TransitionCount(domain.GdprRequestTypeRectification, domain.GdprRequestStatusCompleted); got == 0 {
		t.Fatal("expected recorded RECTIFICATION:COMPLETED metric transition")
	}

	// 4. Seed expired export, expired token, expired sessions, and overdue SLA -> GdprSweeper.RunOnce.
	pass := "GmRightsPass!123"
	loginGM2, err := h.AuthService.Login(ctx, service.LoginInput{Email: "gm.rights@example.org", Password: pass})
	if err != nil {
		t.Fatalf("Login(GM after lift): %v", err)
	}
	_, err = h.GdprService.RequestDataExport(ctx, service.RequestDataExportInput{
		Actor:           service.Actor{UserID: gmUser.ID, Role: domain.RoleGameMaster, SessionID: loginGM2.Tokens.SessionID},
		CurrentPassword: &pass,
	})
	if err != nil {
		t.Fatalf("RequestDataExport(GM): %v", err)
	}

	tokID, tokErr := uuid.NewV7()
	if tokErr != nil {
		t.Fatalf("NewV7: %v", tokErr)
	}
	past := h.Now().Add(-10 * 24 * time.Hour)
	if createTokErr := h.Store.CreatePasswordResetToken(ctx, nil, repository.AuthTokenRecord{
		ID:        tokID,
		UserID:    gmUser.ID,
		TokenHash: []byte("expired-token-hash"),
		ExpiresAt: past,
		CreatedAt: past.Add(-time.Hour),
	}); createTokErr != nil {
		t.Fatalf("CreatePasswordResetToken: %v", createTokErr)
	}

	h.Advance(65 * 24 * time.Hour)

	// Dry-run inspection must report exact pending candidates without mutating state.
	drySweep, err := h.GdprSweeper.DryRunOnce(ctx)
	if err != nil {
		t.Fatalf("GdprSweeper.DryRunOnce: %v", err)
	}
	if !drySweep.AdvisoryLockAcquired ||
		drySweep.PurgedExportArtifacts == 0 ||
		drySweep.PurgedExpiredTokens == 0 ||
		drySweep.PurgedExpiredSessions == 0 ||
		drySweep.OverdueRequests == 0 {
		t.Fatalf("unexpected GdprSweeper.DryRunOnce report: %+v", drySweep)
	}

	sweep1, err := h.GdprSweeper.RunOnce(ctx)
	if err != nil {
		t.Fatalf("GdprSweeper.RunOnce(1): %v", err)
	}
	if sweep1 != drySweep {
		t.Fatalf("RunOnce report %+v != DryRunOnce report %+v", sweep1, drySweep)
	}

	// Second immediate sweep is strictly idempotent (0 additional mutations).
	sweep2, err := h.GdprSweeper.RunOnce(ctx)
	if err != nil {
		t.Fatalf("GdprSweeper.RunOnce(2): %v", err)
	}
	if sweep2.ExecutedErasures != 0 || sweep2.PurgedExportArtifacts != 0 || sweep2.PurgedExpiredTokens != 0 || sweep2.PurgedExpiredSessions != 0 {
		t.Fatalf("expected idempotent 0-mutation second sweep, got %+v", sweep2)
	}
}
