// SPDX-License-Identifier: BSD-3-Clause

package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
	"github.com/ladrost/princesspink/services/user-admin/internal/service"
	"github.com/ladrost/princesspink/services/user-admin/internal/testkit"
)

type stubExportCollector struct {
	contextName string
	payload     json.RawMessage
	err         error
	seenUserID  uuid.UserID
	seenRole    domain.Role
}

func (c *stubExportCollector) ContextName() string {
	return c.contextName
}

func (c *stubExportCollector) CollectUserData(_ context.Context, req service.UserDataExportContextRequest) (service.UserDataExportSection, error) {
	c.seenUserID = req.UserID
	c.seenRole = req.Role
	if c.err != nil {
		return service.UserDataExportSection{}, c.err
	}
	return service.UserDataExportSection{
		ContextName: c.contextName,
		Payload:     c.payload,
	}, nil
}

func registerAndLoginTestUser(t *testing.T, h *testkit.Harness, email, password, displayName string) (domain.User, service.AuthTokens) {
	t.Helper()
	ctx := context.Background()
	policyDigest := strings.Repeat("aa", 48)

	regOut, err := h.AuthService.Register(ctx, service.RegisterInput{
		Email:                      email,
		Password:                   password,
		DisplayName:                displayName,
		Role:                       domain.RolePlayer,
		PrivacyPolicyVersion:       "2026.12-v1",
		PrivacyPolicyContentSHA384: policyDigest,
		AgeThresholdAttested:       true,
		OptionalConsents: []service.OptionalConsentSelection{
			{Purpose: domain.ConsentPurposeOptionalCommunityDisplay, Granted: true},
		},
	})
	if err != nil {
		t.Fatalf("Register(%s): %v", email, err)
	}

	loginOut, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:         email,
		Password:      password,
		IPPrefix:      "198.51.100.0/24",
		UserAgentHash: []byte("browser-ua-fixture"),
	})
	if err != nil || loginOut.Tokens == nil {
		t.Fatalf("Login(%s): (%+v, %v)", email, loginOut, err)
	}
	return regOut.User, *loginOut.Tokens
}

func enrollTestUserTOTP(t *testing.T, h *testkit.Harness, actor service.Actor) []byte {
	t.Helper()
	secret, _ := h.EnrollAndConfirmTOTP(context.Background(), t, actor)
	return secret
}

func assertZeroPIIInAudits(t *testing.T, h *testkit.Harness, forbiddenLiterals ...string) {
	t.Helper()
	for _, entry := range h.Store.Audits() {
		if err := repository.SanitizeAuditEntry(entry); err != nil {
			t.Fatalf("audit entry %s failed SanitizeAuditEntry: %v", entry.Action, err)
		}
		rawBytes, err := json.Marshal(entry)
		if err != nil {
			t.Fatalf("marshal audit entry %s: %v", entry.Action, err)
		}
		raw := string(rawBytes)
		for _, lit := range forbiddenLiterals {
			if lit != "" && strings.Contains(strings.ToLower(raw), strings.ToLower(lit)) {
				t.Fatalf("audit entry %s leaked forbidden literal %q in %s", entry.Action, lit, raw)
			}
		}
	}
}

func TestGdprArt7ConsentsAndPolicyReacknowledgment(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := testkit.NewHarness(t, "", nil)

	user, tokens := registerAndLoginTestUser(t, h, "clara.consent@example.org", "ConsentStrongPass!2026", "Clara Consent")
	actor := service.Actor{UserID: user.ID, Role: user.Role, SessionID: tokens.SessionID}

	// 1. Initial ListConsents shows effective defaults (community=true opted in, product=false default).
	initial, err := h.GdprService.ListConsents(ctx, service.ListConsentsInput{Actor: actor})
	if err != nil {
		t.Fatalf("ListConsents(initial): %v", err)
	}
	if len(initial.EffectiveConsents) != 4 || len(initial.History) != 4 {
		t.Fatalf("initial consent lengths = (%d, %d), want (4, 4)", len(initial.EffectiveConsents), len(initial.History))
	}

	// 2. Reject toggling mandatory/attestation purposes via UpdateConsent.
	if _, updErr := h.GdprService.UpdateConsent(ctx, service.UpdateConsentInput{
		Actor:   actor,
		Purpose: domain.ConsentPurposeAgeThresholdAttested,
		Granted: false,
	}); !errors.Is(updErr, domain.ErrInvalidArgument) {
		t.Fatalf("UpdateConsent(AGE_THRESHOLD_ATTESTED) err = %v, want ErrInvalidArgument", updErr)
	}

	// 3. Single-click withdrawal of OPTIONAL_COMMUNITY_DISPLAY without resending policy_version.
	h.Advance(time.Minute)
	uiSource := domain.ConsentSourceAccountPrivacyUI
	withdrawOut, err := h.GdprService.UpdateConsent(ctx, service.UpdateConsentInput{
		Actor:   actor,
		Purpose: domain.ConsentPurposeOptionalCommunityDisplay,
		Granted: false,
		Source:  &uiSource,
	})
	if err != nil {
		t.Fatalf("UpdateConsent(withdraw): %v", err)
	}
	if withdrawOut.Consent.Granted || withdrawOut.Consent.Source != domain.ConsentSourceAccountPrivacyUI {
		t.Fatalf("unexpected withdraw consent row: %+v", withdrawOut.Consent)
	}

	// 4. Grant OPTIONAL_PRODUCT_COMMUNICATIONS, then acknowledge a new Privacy Policy revision.
	h.Advance(time.Minute)
	newDigest := strings.Repeat("cc", 48)
	if _, updErr := h.GdprService.UpdateConsent(ctx, service.UpdateConsentInput{
		Actor:               actor,
		Purpose:             domain.ConsentPurposeOptionalProductCommunications,
		Granted:             true,
		PolicyVersion:       "2026.12-v2",
		PolicyContentSHA384: newDigest,
	}); updErr != nil {
		t.Fatalf("UpdateConsent(grant product): %v", updErr)
	}

	h.Advance(time.Minute)
	reackOut, err := h.GdprService.AcknowledgePrivacyPolicy(ctx, service.AcknowledgePrivacyPolicyInput{
		Actor:               actor,
		PolicyVersion:       "2026.12-v2",
		PolicyContentSHA384: newDigest,
		Source:              &uiSource,
	})
	if err != nil {
		t.Fatalf("AcknowledgePrivacyPolicy: %v", err)
	}
	if reackOut.Consent.Purpose != domain.ConsentPurposePrivacyNoticeAcknowledged ||
		reackOut.Consent.PolicyVersion != "2026.12-v2" ||
		reackOut.Consent.PolicyContentSHA384 != newDigest {
		t.Fatalf("unexpected re-ack consent row: %+v", reackOut.Consent)
	}

	// 5. Verify append-only history newest-first ordering and latest effective states.
	after, err := h.GdprService.ListConsents(ctx, service.ListConsentsInput{Actor: actor})
	if err != nil {
		t.Fatalf("ListConsents(after): %v", err)
	}
	if len(after.History) != 7 {
		t.Fatalf("history len = %d, want 7", len(after.History))
	}
	if after.History[0].ID != reackOut.Consent.ID {
		t.Fatalf("history[0] = %s, want newest %s", after.History[0].ID, reackOut.Consent.ID)
	}
	effMap := make(map[domain.ConsentPurpose]domain.UserConsent, len(after.EffectiveConsents))
	for _, c := range after.EffectiveConsents {
		effMap[c.Purpose] = c
	}
	if effMap[domain.ConsentPurposeOptionalCommunityDisplay].Granted {
		t.Fatal("expected OPTIONAL_COMMUNITY_DISPLAY effective granted == false after withdrawal")
	}
	if !effMap[domain.ConsentPurposeOptionalProductCommunications].Granted {
		t.Fatal("expected OPTIONAL_PRODUCT_COMMUNICATIONS effective granted == true")
	}
	if effMap[domain.ConsentPurposePrivacyNoticeAcknowledged].PolicyVersion != "2026.12-v2" {
		t.Fatalf("expected updated policy_version 2026.12-v2, got %q", effMap[domain.ConsentPurposePrivacyNoticeAcknowledged].PolicyVersion)
	}

	// 6. Verify non-PII user.consent.updated events emitted onto outbox.
	consentEvents := 0
	for _, ev := range h.Store.OutboxEvents() {
		if ev.Subject != service.SubjectUserConsentUpdated {
			continue
		}
		consentEvents++
		var env commonv1.EventEnvelope
		if unmErr := proto.Unmarshal(ev.Payload, &env); unmErr != nil {
			t.Fatalf("unmarshal EventEnvelope: %v", unmErr)
		}
		var ce useradminv1.UserConsentUpdatedEvent
		if unmErr := env.GetPayload().UnmarshalTo(&ce); unmErr != nil {
			t.Fatalf("unmarshal UserConsentUpdatedEvent: %v", unmErr)
		}
		if ce.GetUserId().GetValue() != user.ID.String() {
			t.Fatalf("unexpected consent event user_id: %s", ce.GetUserId().GetValue())
		}
	}
	if consentEvents != 3 {
		t.Fatalf("consent outbox event count = %d, want 3", consentEvents)
	}

	// 7. Cross-user ListConsents: denied for another Player, allowed for MFA-verified SYSTEM_ADMIN.
	otherUser, otherTok := registerAndLoginTestUser(t, h, "bob.consent@example.org", "BobStrongPass!2026", "Bob Consent")
	otherActor := service.Actor{UserID: otherUser.ID, Role: otherUser.Role, SessionID: otherTok.SessionID}
	if _, err := h.GdprService.ListConsents(ctx, service.ListConsentsInput{
		Actor:        otherActor,
		TargetUserID: &user.ID,
	}); !errors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("cross-user ListConsents by PLAYER err = %v, want ErrPermissionDenied", err)
	}

	adminID := h.SeedDirectUser(t, "sysadmin.consent@example.org", "AdminStrongPass!2026", "Admin Consent", domain.RoleSystemAdmin, domain.AccountStatusActive, false)
	adminActor := service.Actor{UserID: adminID, Role: domain.RoleSystemAdmin}
	if _, err := h.GdprService.ListConsents(ctx, service.ListConsentsInput{
		Actor:        adminActor,
		TargetUserID: &user.ID,
	}); !errors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("cross-user ListConsents by un-MFA SYSTEM_ADMIN err = %v, want ErrPermissionDenied", err)
	}
	enrollTestUserTOTP(t, h, adminActor)
	if _, err := h.GdprService.ListConsents(ctx, service.ListConsentsInput{
		Actor:        adminActor,
		TargetUserID: &user.ID,
	}); err != nil {
		t.Fatalf("cross-user ListConsents by MFA SYSTEM_ADMIN err: %v", err)
	}

	assertZeroPIIInAudits(t, h, "clara.consent@example.org", "Clara Consent", "198.51.100.0/24")
}

func TestUserServiceArt16VerifiedEmailRectification(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := testkit.NewHarness(t, "", nil)

	alice, aliceTok := registerAndLoginTestUser(t, h, "alice.old@example.org", "AliceStrongPass!2026", "Alice Rectify")
	aliceActor := service.Actor{UserID: alice.ID, Role: alice.Role, SessionID: aliceTok.SessionID}
	bob, bobTok := registerAndLoginTestUser(t, h, "bob.taken@example.org", "BobStrongPass!2026", "Bob Taken")
	bobActor := service.Actor{UserID: bob.ID, Role: bob.Role, SessionID: bobTok.SessionID}

	// 1. Reject wrong current password and same email.
	if _, err := h.UserService.RequestEmailChange(ctx, service.RequestEmailChangeInput{
		Actor:           aliceActor,
		NewEmail:        "alice.new@example.org",
		CurrentPassword: "WrongPassword!2026",
	}); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("RequestEmailChange(wrong password) err = %v, want ErrUnauthenticated", err)
	}

	if _, err := h.UserService.RequestEmailChange(ctx, service.RequestEmailChangeInput{
		Actor:           aliceActor,
		NewEmail:        "ALICE.OLD@example.org",
		CurrentPassword: "AliceStrongPass!2026",
	}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("RequestEmailChange(same email) err = %v, want ErrInvalidArgument", err)
	}

	// 2. Duplicate email check must return generic ErrConflict without leaking Bob's UUID or email.
	_, dupErr := h.UserService.RequestEmailChange(ctx, service.RequestEmailChangeInput{
		Actor:           aliceActor,
		NewEmail:        "bob.taken@example.org",
		CurrentPassword: "AliceStrongPass!2026",
	})
	if !errors.Is(dupErr, domain.ErrConflict) {
		t.Fatalf("RequestEmailChange(duplicate) err = %v, want ErrConflict", dupErr)
	}
	if strings.Contains(dupErr.Error(), bob.ID.String()) || strings.Contains(dupErr.Error(), "bob") {
		t.Fatalf("duplicate email error leaked cross-account details: %q", dupErr.Error())
	}

	// 3. Enroll TOTP on Alice, require TOTP or fresh <= 5 min step-up.
	totpSecret := enrollTestUserTOTP(t, h, aliceActor)
	h.Advance(10 * time.Minute) // expire any step-up timestamp on session
	if _, err := h.UserService.RequestEmailChange(ctx, service.RequestEmailChangeInput{
		Actor:           aliceActor,
		NewEmail:        "alice.first@example.org",
		CurrentPassword: "AliceStrongPass!2026",
	}); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("RequestEmailChange(stale MFA without TOTP) err = %v, want ErrUnauthenticated", err)
	}

	totpCode, _, err := h.TOTPEngine.GenerateCode(totpSecret, h.Now())
	if err != nil {
		t.Fatalf("GenerateCode: %v", err)
	}
	req1Out, err := h.UserService.RequestEmailChange(ctx, service.RequestEmailChangeInput{
		Actor:           aliceActor,
		NewEmail:        "alice.first@example.org",
		CurrentPassword: "AliceStrongPass!2026",
		TOTPCode:        &totpCode,
	})
	if err != nil || !req1Out.PendingVerification {
		t.Fatalf("RequestEmailChange(valid TOTP): (%+v, %v)", req1Out, err)
	}
	firstToken := h.Store.LastEmailChangeToken()
	if firstToken == "" || h.Store.EmailChangeSentCount() != 1 || h.Store.EmailChangeSecurityNoticeCount() != 1 {
		t.Fatalf("expected dispatched token & security notice, got token=%q sent=%d notices=%d", firstToken, h.Store.EmailChangeSentCount(), h.Store.EmailChangeSecurityNoticeCount())
	}

	// Replaying the same TOTP step must fail immediately.
	if _, replayErr := h.UserService.RequestEmailChange(ctx, service.RequestEmailChangeInput{
		Actor:           aliceActor,
		NewEmail:        "alice.replay@example.org",
		CurrentPassword: "AliceStrongPass!2026",
		TOTPCode:        &totpCode,
	}); !errors.Is(replayErr, domain.ErrUnauthenticated) {
		t.Fatalf("RequestEmailChange(replayed TOTP) err = %v, want ErrUnauthenticated", replayErr)
	}

	// 4. Issuing a second email change request invalidates the first unused token.
	h.Advance(time.Minute)
	totpCode2, _, err := h.TOTPEngine.GenerateCode(totpSecret, h.Now())
	if err != nil {
		t.Fatalf("GenerateCode #2: %v", err)
	}
	req2Out, err := h.UserService.RequestEmailChange(ctx, service.RequestEmailChangeInput{
		Actor:           aliceActor,
		NewEmail:        "  Alice.New@Example.ORG ",
		CurrentPassword: "AliceStrongPass!2026",
		TOTPCode:        &totpCode2,
	})
	if err != nil || !req2Out.PendingVerification {
		t.Fatalf("RequestEmailChange(#2): (%+v, %v)", req2Out, err)
	}
	secondToken := h.Store.LastEmailChangeToken()
	if secondToken == "" || secondToken == firstToken {
		t.Fatalf("expected distinct second token, got %q", secondToken)
	}

	if _, confErr := h.UserService.ConfirmEmailChange(ctx, service.ConfirmEmailChangeInput{
		Actor:       aliceActor,
		ChangeToken: firstToken,
	}); !errors.Is(confErr, domain.ErrUnauthenticated) {
		t.Fatalf("ConfirmEmailChange(superseded firstToken) err = %v, want ErrUnauthenticated", confErr)
	}

	// 5. Cross-account token redemption by Bob fails AND does not consume Alice's token.
	if _, confErr := h.UserService.ConfirmEmailChange(ctx, service.ConfirmEmailChangeInput{
		Actor:       bobActor,
		ChangeToken: secondToken,
	}); !errors.Is(confErr, domain.ErrUnauthenticated) {
		t.Fatalf("ConfirmEmailChange(cross-account) err = %v, want ErrUnauthenticated", confErr)
	}

	// 6. Alice confirms secondToken -> email rectified, event emitted, old token burned.
	confOut, err := h.UserService.ConfirmEmailChange(ctx, service.ConfirmEmailChangeInput{
		Actor:       aliceActor,
		ChangeToken: secondToken,
	})
	if err != nil {
		t.Fatalf("ConfirmEmailChange(valid): %v", err)
	}
	if confOut.User.Email != "alice.new@example.org" || confOut.User.EmailVerifiedAt == nil {
		t.Fatalf("unexpected rectified user profile: %+v", confOut.User)
	}

	// Single-use burn check: replaying secondToken must fail.
	if _, replayConfErr := h.UserService.ConfirmEmailChange(ctx, service.ConfirmEmailChangeInput{
		Actor:       aliceActor,
		ChangeToken: secondToken,
	}); !errors.Is(replayConfErr, domain.ErrUnauthenticated) {
		t.Fatalf("ConfirmEmailChange(replayed) err = %v, want ErrUnauthenticated", replayConfErr)
	}

	// 7. Old email can no longer log in; new email logs in cleanly.
	if _, oldLoginErr := h.AuthService.Login(ctx, service.LoginInput{
		Email:    "alice.old@example.org",
		Password: "AliceStrongPass!2026",
	}); !errors.Is(oldLoginErr, domain.ErrUnauthenticated) {
		t.Fatalf("Login(old email) err = %v, want ErrUnauthenticated", oldLoginErr)
	}
	h.Advance(time.Minute)
	newLogin, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:    "alice.new@example.org",
		Password: "AliceStrongPass!2026",
	})
	if err != nil || !newLogin.MFARequired {
		t.Fatalf("Login(new email) = (%+v, %v), want MFARequired", newLogin, err)
	}

	// Verify user.profile.rectified outbox event carries EmailChanged=true, DisplayNameChanged=false.
	var foundRectified bool
	for _, ev := range h.Store.OutboxEvents() {
		if ev.Subject != service.SubjectUserProfileRectified {
			continue
		}
		var env commonv1.EventEnvelope
		if unmErr := proto.Unmarshal(ev.Payload, &env); unmErr != nil {
			t.Fatalf("unmarshal EventEnvelope: %v", unmErr)
		}
		var re useradminv1.UserProfileRectifiedEvent
		if unmErr := env.GetPayload().UnmarshalTo(&re); unmErr != nil {
			t.Fatalf("unmarshal UserProfileRectifiedEvent: %v", unmErr)
		}
		if re.GetUserId().GetValue() == alice.ID.String() && re.GetEmailChanged() && !re.GetDisplayNameChanged() {
			foundRectified = true
		}
	}
	if !foundRectified {
		t.Fatal("expected user.profile.rectified event with EmailChanged=true, DisplayNameChanged=false")
	}

	// 8. Expired token (> 24h) is rejected.
	totpCode3, _, err := h.TOTPEngine.GenerateCode(totpSecret, h.Now())
	if err != nil {
		t.Fatalf("GenerateCode #3: %v", err)
	}
	if _, err := h.UserService.RequestEmailChange(ctx, service.RequestEmailChangeInput{
		Actor:           aliceActor,
		NewEmail:        "alice.expired@example.org",
		CurrentPassword: "AliceStrongPass!2026",
		TOTPCode:        &totpCode3,
	}); err != nil {
		t.Fatalf("RequestEmailChange(for expiry test): %v", err)
	}
	expToken := h.Store.LastEmailChangeToken()
	h.Advance(25 * time.Hour)
	if _, err := h.UserService.ConfirmEmailChange(ctx, service.ConfirmEmailChangeInput{
		Actor:       aliceActor,
		ChangeToken: expToken,
	}); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("ConfirmEmailChange(expired) err = %v, want ErrUnauthenticated", err)
	}

	assertZeroPIIInAudits(t, h,
		"alice.old@example.org",
		"alice.first@example.org",
		"alice.new@example.org",
		"alice.expired@example.org",
		"bob.taken@example.org",
		"Alice Rectify",
		"198.51.100.0/24",
	)
}

func TestGdprArt1520DataExportManifestCollectorCooldownAndTTL(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := testkit.NewHarness(t, "", nil)

	user, tokens := registerAndLoginTestUser(t, h, "clara.export@example.org", "ExportStrongPass!2026", "Clara Export")
	actor := service.Actor{UserID: user.ID, Role: user.Role, SessionID: tokens.SessionID}
	otherUser, otherTok := registerAndLoginTestUser(t, h, "other.viewer@example.org", "OtherStrongPass!2026", "Other Viewer")
	otherActor := service.Actor{UserID: otherUser.ID, Role: otherUser.Role, SessionID: otherTok.SessionID}

	// Seed a Group membership, outgoing GM promotion, and a user ban (with third-party GM/Admin IDs)
	// to verify personal data inclusion and strict third-party PII redaction.
	gmID := h.SeedDirectUser(t, "gm.thirdparty@example.org", "GmStrongPass!2026", "ThirdParty GM", domain.RoleGameMaster, domain.AccountStatusActive, false)
	adminID := h.SeedDirectUser(t, "admin.thirdparty@example.org", "AdminStrongPass!2026", "ThirdParty Admin", domain.RoleSystemAdmin, domain.AccountStatusActive, false)
	grpOut, err := h.GroupService.CreateGroup(ctx, service.CreateGroupInput{
		Actor: service.Actor{UserID: gmID, Role: domain.RoleGameMaster},
		Name:  "Riverlands Chronicles",
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	invOut, err := h.GroupService.CreateInvitation(ctx, service.CreateInvitationInput{
		Actor:         service.Actor{UserID: gmID, Role: domain.RoleGameMaster},
		GroupID:       grpOut.Group.ID,
		InviteeUserID: &user.ID,
	})
	if err != nil {
		t.Fatalf("CreateInvitation: %v", err)
	}
	if _, accErr := h.GroupService.AcceptInvitation(ctx, service.AcceptInvitationInput{
		Actor:       actor,
		InviteToken: invOut.InviteToken,
	}); accErr != nil {
		t.Fatalf("AcceptInvitation: %v", accErr)
	}

	if _, promErr := h.RoleGovernanceService.RequestGmPromotion(ctx, service.RequestGmPromotionInput{
		Actor:          actor,
		TargetGMUserID: gmID,
		RequestNote:    "I would love to run a science campaign",
	}); promErr != nil {
		t.Fatalf("RequestGmPromotion: %v", promErr)
	}

	// Build custom GdprService with Phase 2/4 UserDataExportCollector mocks.
	charCollector := &stubExportCollector{
		contextName: "character-registry",
		payload:     json.RawMessage(`{"owned_characters":[{"character_id":"01940000-0000-7000-8000-000000000001","name":"Eleanor"}]}`),
	}
	gamifCollector := &stubExportCollector{
		contextName: "gamification-service",
		payload:     json.RawMessage(`{"player_class":"SAGE_GENETICIST","level":4}`),
	}
	gdprWithCollectors, err := service.NewGdprService(service.GdprServiceDeps{
		Config:            h.Config,
		ServiceVersion:    "0.1.0-test",
		Transactor:        h.Store,
		Users:             h.Store,
		ErasureKeys:       h.Store,
		Consents:          h.Store,
		Sessions:          h.Store,
		MFA:               h.Store,
		Tokens:            h.Store,
		Groups:            h.Store,
		Governance:        h.Store,
		Gdpr:              h.Store,
		Audit:             h.Store,
		Outbox:            h.Store,
		Passwords:         h.PasswordHasher(),
		TOTP:              h.TOTPEngine,
		ErasureKeyManager: h.ErasureKeyManager(),
		ExportCollectors:  []service.UserDataExportCollector{gamifCollector, charCollector},
		Now:               h.Now,
	})
	if err != nil {
		t.Fatalf("NewGdprService(with collectors): %v", err)
	}

	// 1. Reject unauthenticated / wrong password re-authentication.
	wrongPass := "WrongExportPass!"
	if _, reqErr := gdprWithCollectors.RequestDataExport(ctx, service.RequestDataExportInput{
		Actor:           actor,
		CurrentPassword: &wrongPass,
	}); !errors.Is(reqErr, domain.ErrUnauthenticated) {
		t.Fatalf("RequestDataExport(wrong password) err = %v, want ErrUnauthenticated", reqErr)
	}

	// 2. Request export with valid password -> succeeds with +30d due_at & +72h TTL.
	goodPass := "ExportStrongPass!2026"
	expOut, err := gdprWithCollectors.RequestDataExport(ctx, service.RequestDataExportInput{
		Actor:           actor,
		CurrentPassword: &goodPass,
	})
	if err != nil {
		t.Fatalf("RequestDataExport(valid): %v", err)
	}
	if expOut.Request.Type != domain.GdprRequestTypeAccessExport || expOut.Request.Status != domain.GdprRequestStatusCompleted {
		t.Fatalf("unexpected export DSR: %+v", expOut.Request)
	}
	if !expOut.Request.DueAt.Equal(expOut.Request.RequestedAt.Add(30 * 24 * time.Hour)) {
		t.Fatalf("due_at = %s, want requested_at + 30d (%s)", expOut.Request.DueAt, expOut.Request.RequestedAt.Add(30*24*time.Hour))
	}
	if !expOut.Artifact.ExpiresAt.Equal(expOut.Artifact.GeneratedAt.Add(72 * time.Hour)) {
		t.Fatalf("expires_at = %s, want generated_at + 72h", expOut.Artifact.ExpiresAt)
	}
	if charCollector.seenUserID != user.ID || gamifCollector.seenRole != domain.RolePlayer {
		t.Fatalf("collectors did not receive user/role metadata")
	}

	// 3. Export cooldown (24h default) rejects immediate repeat export.
	if _, cdErr := gdprWithCollectors.RequestDataExport(ctx, service.RequestDataExportInput{
		Actor:           actor,
		CurrentPassword: &goodPass,
	}); !errors.Is(cdErr, domain.ErrRateLimited) {
		t.Fatalf("RequestDataExport(cooldown) err = %v, want ErrRateLimited", cdErr)
	}

	// 4. Cross-user GetDataExportStatus & DownloadDataExport must be denied for another Player.
	if _, stErr := gdprWithCollectors.GetDataExportStatus(ctx, service.GetDataExportStatusInput{
		Actor:     otherActor,
		RequestID: expOut.Request.ID,
	}); !errors.Is(stErr, domain.ErrPermissionDenied) {
		t.Fatalf("GetDataExportStatus(other player) err = %v, want ErrPermissionDenied", stErr)
	}
	if _, dlErr := gdprWithCollectors.DownloadDataExport(ctx, service.DownloadDataExportInput{
		Actor:     otherActor,
		RequestID: expOut.Request.ID,
	}); !errors.Is(dlErr, domain.ErrPermissionDenied) {
		t.Fatalf("DownloadDataExport(other player) err = %v, want ErrPermissionDenied", dlErr)
	}

	// MFA-verified SYSTEM_ADMIN may inspect status, but STILL cannot download user's bundle.
	adminActor := service.Actor{UserID: adminID, Role: domain.RoleSystemAdmin}
	enrollTestUserTOTP(t, h, adminActor)
	if _, adminStErr := gdprWithCollectors.GetDataExportStatus(ctx, service.GetDataExportStatusInput{
		Actor:     adminActor,
		RequestID: expOut.Request.ID,
	}); adminStErr != nil {
		t.Fatalf("GetDataExportStatus(SYSTEM_ADMIN) err: %v", adminStErr)
	}
	if _, adminDLErr := gdprWithCollectors.DownloadDataExport(ctx, service.DownloadDataExportInput{
		Actor:     adminActor,
		RequestID: expOut.Request.ID,
	}); !errors.Is(adminDLErr, domain.ErrPermissionDenied) {
		t.Fatalf("DownloadDataExport(SYSTEM_ADMIN) err = %v, want ErrPermissionDenied", adminDLErr)
	}

	// 5. DownloadDataExport succeeds for Clara, stamps DownloadedAt, and validates schema/manifest/zero-secrets.
	dlOut, err := gdprWithCollectors.DownloadDataExport(ctx, service.DownloadDataExportInput{
		Actor:     actor,
		RequestID: expOut.Request.ID,
	})
	if err != nil {
		t.Fatalf("DownloadDataExport: %v", err)
	}
	if dlOut.Artifact.DownloadedAt == nil {
		t.Fatal("expected DownloadedAt to be stamped")
	}

	rawStr := string(dlOut.PayloadJSON)
	for _, forbidden := range []string{
		"$argon2",
		"ppenc1:",
		"otpauth://",
		"password_hash",
		"encrypted_secret",
		"refresh_token_hash",
		"user_agent_hash",
		"wrapped_user_dek",
		"email_bidx",
		gmID.String(),
		adminID.String(),
		"gm.thirdparty@example.org",
	} {
		if strings.Contains(rawStr, forbidden) {
			t.Fatalf("export payload leaked forbidden secret or third-party PII %q", forbidden)
		}
	}

	var doc struct {
		SchemaVersion      string   `json:"schema_version"`
		ExportFormat       string   `json:"export_format"`
		DataSubjectID      string   `json:"data_subject_id"`
		IncludedContexts   []string `json:"included_contexts"`
		ProcessingManifest struct {
			Controller                   string         `json:"controller"`
			DataResidency                string         `json:"data_residency"`
			Purposes                     []any          `json:"purposes"`
			PersonalDataCategories       []any          `json:"personal_data_categories"`
			RecipientCategories          []any          `json:"recipient_categories"`
			RetentionSchedule            map[string]int `json:"retention_schedule"`
			DataSubjectRights            []any          `json:"data_subject_rights"`
			SupervisoryAuthorityRight    string         `json:"supervisory_authority_complaint_right"`
			DataSource                   string         `json:"data_source"`
			AutomatedDecisionMakingArt22 struct {
				Performed bool   `json:"performed"`
				Summary   string `json:"summary"`
			} `json:"automated_decision_making_art22"`
		} `json:"processing_manifest"`
		Contexts map[string]json.RawMessage `json:"contexts"`
	}
	if unmErr := json.Unmarshal(dlOut.PayloadJSON, &doc); unmErr != nil {
		t.Fatalf("unmarshal export JSON: %v", unmErr)
	}
	if doc.SchemaVersion != "princesspink.gdpr.export.v1" || doc.ExportFormat != "JSON_V1" || doc.DataSubjectID != user.ID.String() {
		t.Fatalf("unexpected export header: %+v", doc)
	}
	if len(doc.IncludedContexts) != 3 ||
		doc.IncludedContexts[0] != "character-registry" ||
		doc.IncludedContexts[1] != "gamification-service" ||
		doc.IncludedContexts[2] != "user_admin" {
		t.Fatalf("unexpected sorted included_contexts: %v", doc.IncludedContexts)
	}
	if len(doc.ProcessingManifest.Purposes) < 3 ||
		len(doc.ProcessingManifest.PersonalDataCategories) == 0 ||
		len(doc.ProcessingManifest.RecipientCategories) == 0 ||
		len(doc.ProcessingManifest.DataSubjectRights) < 6 ||
		doc.ProcessingManifest.RetentionSchedule["export_artifact_ttl_hours"] != 72 ||
		doc.ProcessingManifest.SupervisoryAuthorityRight == "" ||
		doc.ProcessingManifest.DataSource == "" ||
		doc.ProcessingManifest.AutomatedDecisionMakingArt22.Performed {
		t.Fatalf("incomplete Art. 15(1)(a)-(h) processing manifest: %+v", doc.ProcessingManifest)
	}

	var uaPayload struct {
		Profile struct {
			Email       string `json:"email"`
			DisplayName string `json:"display_name"`
		} `json:"profile"`
		Sessions []struct {
			IPPrefix string `json:"ip_prefix"`
		} `json:"sessions"`
		GroupMemberships []struct {
			GroupName string `json:"group_name"`
		} `json:"group_memberships"`
		GmPromotions []struct {
			Direction      string `json:"direction"`
			OwnRequestNote string `json:"own_request_note"`
		} `json:"gm_promotions"`
	}
	if unmErr := json.Unmarshal(doc.Contexts["user_admin"], &uaPayload); unmErr != nil {
		t.Fatalf("unmarshal user_admin context: %v", unmErr)
	}
	if uaPayload.Profile.Email != "clara.export@example.org" || uaPayload.Profile.DisplayName != "Clara Export" {
		t.Fatalf("unexpected exported profile: %+v", uaPayload.Profile)
	}
	if len(uaPayload.Sessions) == 0 || uaPayload.Sessions[0].IPPrefix != "198.51.100.0/24" {
		t.Fatalf("expected decrypted session ip_prefix in export, got %+v", uaPayload.Sessions)
	}
	if len(uaPayload.GroupMemberships) != 1 || uaPayload.GroupMemberships[0].GroupName != "Riverlands Chronicles" {
		t.Fatalf("unexpected group memberships in export: %+v", uaPayload.GroupMemberships)
	}
	if len(uaPayload.GmPromotions) != 1 || uaPayload.GmPromotions[0].Direction != "OUTGOING" ||
		uaPayload.GmPromotions[0].OwnRequestNote != "I would love to run a science campaign" {
		t.Fatalf("unexpected gm_promotions in export: %+v", uaPayload.GmPromotions)
	}

	// 6. Advance past 24h cooldown AND 72h TTL -> old export download fails; new export succeeds.
	h.Advance(73 * time.Hour)
	// Start a fresh session so session remains valid while verifying expired export artifact TTL.
	login2Out, err := h.AuthService.Login(ctx, service.LoginInput{
		Email:         "clara.export@example.org",
		Password:      goodPass,
		IPPrefix:      "198.51.100.0/24",
		UserAgentHash: []byte("browser-ua-fixture"),
	})
	if err != nil || login2Out.Tokens == nil {
		t.Fatalf("Login after 73h: (%+v, %v)", login2Out, err)
	}
	actor.SessionID = login2Out.Tokens.SessionID
	if _, ttlErr := gdprWithCollectors.DownloadDataExport(ctx, service.DownloadDataExportInput{
		Actor:     actor,
		RequestID: expOut.Request.ID,
	}); !errors.Is(ttlErr, domain.ErrFailedPrecondition) {
		t.Fatalf("DownloadDataExport(after 72h TTL) err = %v, want ErrFailedPrecondition", ttlErr)
	}

	// Verify fresh MFA step-up <= 5m without password also satisfies re-auth when MFA enabled.
	enrollTestUserTOTP(t, h, actor)
	exp2Out, err := gdprWithCollectors.RequestDataExport(ctx, service.RequestDataExportInput{Actor: actor})
	if err != nil {
		t.Fatalf("RequestDataExport(with fresh MFA step-up after cooldown): %v", err)
	}

	// Simulating gdpr-sweep purge also rejects DownloadDataExport immediately.
	if !h.Store.PurgeExportArtifactForTest(exp2Out.Request.ID, h.Now()) {
		t.Fatal("expected PurgeExportArtifactForTest to succeed")
	}
	if _, purgeErr := gdprWithCollectors.DownloadDataExport(ctx, service.DownloadDataExportInput{
		Actor:     actor,
		RequestID: exp2Out.Request.ID,
	}); !errors.Is(purgeErr, domain.ErrFailedPrecondition) {
		t.Fatalf("DownloadDataExport(after purge) err = %v, want ErrFailedPrecondition", purgeErr)
	}

	newCollectorGDPR := func(col service.UserDataExportCollector) *service.GdprService {
		t.Helper()
		svc, svcErr := service.NewGdprService(service.GdprServiceDeps{
			Config: svccfg.Config{
				GDPR: svccfg.GDPRConfig{ExportTTL: 72 * time.Hour, ExportCooldown: 0},
			},
			ServiceVersion:    "0.1.0-test",
			Transactor:        h.Store,
			Users:             h.Store,
			ErasureKeys:       h.Store,
			Consents:          h.Store,
			Sessions:          h.Store,
			MFA:               h.Store,
			Tokens:            h.Store,
			Groups:            h.Store,
			Governance:        h.Store,
			Gdpr:              h.Store,
			Audit:             h.Store,
			Outbox:            h.Store,
			Passwords:         h.PasswordHasher(),
			TOTP:              h.TOTPEngine,
			ErasureKeyManager: h.ErasureKeyManager(),
			ExportCollectors:  []service.UserDataExportCollector{col},
			Now:               h.Now,
		})
		if svcErr != nil {
			t.Fatalf("NewGdprService(%s): %v", col.ContextName(), svcErr)
		}
		return svc
	}

	// 7. Verify buggy UserDataExportCollector attempting to smuggle secrets is rejected before sealing.
	gdprLeaky := newCollectorGDPR(&stubExportCollector{
		contextName: "leaky-context",
		payload:     json.RawMessage(`{"password_hash":"$argon2id$leak"}`),
	})
	if _, leakErr := gdprLeaky.RequestDataExport(ctx, service.RequestDataExportInput{
		Actor:           actor,
		CurrentPassword: &goodPass,
	}); !errors.Is(leakErr, domain.ErrAuditPIIDetected) {
		t.Fatalf("RequestDataExport(leaky collector) err = %v, want ErrAuditPIIDetected", leakErr)
	}

	// Verify remote third-party PII (email, other user_id, counterparty keys) is rejected before sealing.
	gdprThirdParty := newCollectorGDPR(&stubExportCollector{
		contextName: "chat-service",
		payload:     json.RawMessage(`{"counterparty_email":"thirdparty@example.org"}`),
	})
	if _, tpErr := gdprThirdParty.RequestDataExport(ctx, service.RequestDataExportInput{
		Actor:           actor,
		CurrentPassword: &goodPass,
	}); !errors.Is(tpErr, domain.ErrAuditPIIDetected) {
		t.Fatalf("RequestDataExport(third-party collector PII) err = %v, want ErrAuditPIIDetected", tpErr)
	}

	gdprUnavailable := newCollectorGDPR(&stubExportCollector{
		contextName: "website-service",
		err:         fmt.Errorf("%w: website down", domain.ErrUpstreamUnavailable),
	})
	if _, unErr := gdprUnavailable.RequestDataExport(ctx, service.RequestDataExportInput{
		Actor:           actor,
		CurrentPassword: &goodPass,
	}); !errors.Is(unErr, domain.ErrUpstreamUnavailable) {
		t.Fatalf("RequestDataExport(unavailable collector) err = %v, want ErrUpstreamUnavailable", unErr)
	}

	// 8. Verify active open ACCESS_EXPORT request rejects concurrent RequestDataExport with ErrConflict.
	openReqID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7: %v", err)
	}
	h.Store.SeedOpenGdprRequestForTest(repository.StoredGdprRequest{
		ID:                 openReqID,
		UserID:             user.ID,
		Type:               domain.GdprRequestTypeAccessExport,
		Status:             domain.GdprRequestStatusInProgress,
		RequestedByActorID: user.ID,
		RequestedAt:        h.Now(),
		DueAt:              h.Now().Add(30 * 24 * time.Hour),
		UpdatedAt:          h.Now(),
	})
	if _, conflictErr := gdprLeaky.RequestDataExport(ctx, service.RequestDataExportInput{
		Actor:           actor,
		CurrentPassword: &goodPass,
	}); !errors.Is(conflictErr, domain.ErrConflict) {
		t.Fatalf("RequestDataExport(open request) err = %v, want ErrConflict", conflictErr)
	}

	assertZeroPIIInAudits(t, h,
		"clara.export@example.org",
		"Clara Export",
		"other.viewer@example.org",
		"gm.thirdparty@example.org",
		"198.51.100.0/24",
		"Riverlands Chronicles",
		"I would love to run a science campaign",
	)
}

func TestGdprPrivacyOnlySessionAllowedForRestrictedAccount(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := testkit.NewHarness(t, "", nil)

	uid := h.SeedDirectUser(t, "restricted.user@example.org", "RestrictedPass!2026", "Restricted User", domain.RolePlayer, domain.AccountStatusRestricted, false)
	policyDigest := strings.Repeat("dd", 48)
	if err := h.Store.AppendConsents(ctx, nil, []domain.UserConsent{
		{
			UserID:              uid,
			Purpose:             domain.ConsentPurposePrivacyNoticeAcknowledged,
			Granted:             true,
			PolicyVersion:       "2026.12-v1",
			PolicyContentSHA384: policyDigest,
			Source:              domain.ConsentSourceSignUp,
			RecordedAt:          h.Now(),
		},
		{
			UserID:              uid,
			Purpose:             domain.ConsentPurposeOptionalCommunityDisplay,
			Granted:             true,
			PolicyVersion:       "2026.12-v1",
			PolicyContentSHA384: policyDigest,
			Source:              domain.ConsentSourceSignUp,
			RecordedAt:          h.Now(),
		},
	}); err != nil {
		t.Fatalf("AppendConsents: %v", err)
	}

	sessID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7: %v", err)
	}
	if sessErr := h.Store.CreateSession(ctx, nil, repository.StoredSession{
		ID:               sessID,
		UserID:           uid,
		Scope:            domain.SessionScopePrivacyOnly,
		RefreshTokenHash: []byte(strings.Repeat("ab", 24)),
		TokenFamilyID:    sessID,
		LastPresenceAt:   h.Now(),
		ExpiresAt:        h.Now().Add(time.Hour),
		CreatedAt:        h.Now(),
	}); sessErr != nil {
		t.Fatalf("CreateSession: %v", sessErr)
	}
	actor := service.Actor{UserID: uid, Role: domain.RolePlayer, SessionID: sessID}

	if _, updErr := h.GdprService.UpdateConsent(ctx, service.UpdateConsentInput{
		Actor:   actor,
		Purpose: domain.ConsentPurposeOptionalCommunityDisplay,
		Granted: false,
	}); updErr != nil {
		t.Fatalf("UpdateConsent(PRIVACY_ONLY): %v", updErr)
	}
	if _, reqErr := h.UserService.RequestEmailChange(ctx, service.RequestEmailChangeInput{
		Actor:           actor,
		NewEmail:        "restricted.rectified@example.org",
		CurrentPassword: "RestrictedPass!2026",
	}); reqErr != nil {
		t.Fatalf("RequestEmailChange(PRIVACY_ONLY): %v", reqErr)
	}
	if _, confErr := h.UserService.ConfirmEmailChange(ctx, service.ConfirmEmailChangeInput{
		Actor:       actor,
		ChangeToken: h.Store.LastEmailChangeToken(),
	}); confErr != nil {
		t.Fatalf("ConfirmEmailChange(PRIVACY_ONLY): %v", confErr)
	}

	goodPass := "RestrictedPass!2026"
	expOut, err := h.GdprService.RequestDataExport(ctx, service.RequestDataExportInput{
		Actor:           actor,
		CurrentPassword: &goodPass,
	})
	if err != nil {
		t.Fatalf("RequestDataExport(PRIVACY_ONLY): %v", err)
	}
	dlOut, err := h.GdprService.DownloadDataExport(ctx, service.DownloadDataExportInput{
		Actor:     actor,
		RequestID: expOut.Request.ID,
	})
	if err != nil || !strings.Contains(string(dlOut.PayloadJSON), "restricted.rectified@example.org") {
		t.Fatalf("DownloadDataExport(PRIVACY_ONLY): err=%v", err)
	}
}
