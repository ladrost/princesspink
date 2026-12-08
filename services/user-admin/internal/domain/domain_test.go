// SPDX-License-Identifier: BSD-3-Clause

package domain_test

import (
	"errors"
	"testing"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

func TestRolePoliciesAndTransitions(t *testing.T) {
	t.Parallel()

	roleCases := []struct {
		raw           string
		want          domain.Role
		wantErr       bool
		canRegister   bool
		canJoinGroups bool
	}{
		{raw: "PLAYER", want: domain.RolePlayer, canRegister: true, canJoinGroups: true},
		{raw: " game_master ", want: domain.RoleGameMaster, canRegister: false, canJoinGroups: true},
		{raw: "SYSTEM_ADMIN", want: domain.RoleSystemAdmin, canRegister: false, canJoinGroups: false},
		{raw: "scientist", want: domain.RoleScientist, canRegister: true, canJoinGroups: false},
		{raw: "SUPERADMIN", wantErr: true},
		{raw: "", wantErr: true},
	}

	for _, tc := range roleCases {
		got, err := domain.ParseRole(tc.raw)
		if tc.wantErr {
			if !errors.Is(err, domain.ErrInvalidArgument) {
				t.Fatalf("ParseRole(%q) error = %v, want ErrInvalidArgument", tc.raw, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParseRole(%q) unexpected error: %v", tc.raw, err)
		}
		if got != tc.want || got.String() != string(tc.want) {
			t.Fatalf("ParseRole(%q) = %q, want %q", tc.raw, got, tc.want)
		}
		if got.CanRegisterPublicly() != tc.canRegister {
			t.Fatalf("%s.CanRegisterPublicly() = %v, want %v", got, got.CanRegisterPublicly(), tc.canRegister)
		}
		if got.CanJoinGroups() != tc.canJoinGroups {
			t.Fatalf("%s.CanJoinGroups() = %v, want %v", got, got.CanJoinGroups(), tc.canJoinGroups)
		}
	}

	transitionCases := []struct {
		from    domain.Role
		to      domain.Role
		wantErr error
	}{
		{from: domain.RolePlayer, to: domain.RoleGameMaster, wantErr: nil},
		{from: domain.RoleGameMaster, to: domain.RolePlayer, wantErr: nil},
		{from: domain.RoleSystemAdmin, to: domain.RoleSystemAdmin, wantErr: nil},
		{from: domain.RolePlayer, to: domain.RoleSystemAdmin, wantErr: domain.ErrSystemAdminRoleImmutable},
		{from: domain.RoleSystemAdmin, to: domain.RolePlayer, wantErr: domain.ErrSystemAdminRoleImmutable},
		{from: domain.RoleSystemAdmin, to: domain.RoleGameMaster, wantErr: domain.ErrSystemAdminRoleImmutable},
		{from: domain.RoleScientist, to: domain.RoleGameMaster, wantErr: domain.ErrInvalidTransition},
		{from: domain.RolePlayer, to: domain.RoleScientist, wantErr: domain.ErrInvalidTransition},
		{from: domain.Role("INVALID"), to: domain.RolePlayer, wantErr: domain.ErrInvalidArgument},
	}

	for _, tc := range transitionCases {
		err := domain.ValidateRoleTransition(tc.from, tc.to)
		if tc.wantErr == nil {
			if err != nil {
				t.Fatalf("ValidateRoleTransition(%s -> %s) unexpected error: %v", tc.from, tc.to, err)
			}
			continue
		}
		if !errors.Is(err, tc.wantErr) {
			t.Fatalf("ValidateRoleTransition(%s -> %s) error = %v, want %v", tc.from, tc.to, err, tc.wantErr)
		}
	}
}

func TestEnumsValidationAndParsing(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{
		"ACTIVE", "PENDING_VERIFICATION", "SUSPENDED", "LOCKED",
		"BANNED", "RESTRICTED", "ERASURE_PENDING", "DELETED",
	} {
		status, err := domain.ParseAccountStatus(raw)
		if err != nil || !status.IsValid() || status.String() != raw {
			t.Fatalf("ParseAccountStatus(%q) = (%q, %v)", raw, status, err)
		}
		wantPrivacyOnly := status == domain.AccountStatusRestricted || status == domain.AccountStatusErasurePending
		if status.RequiresPrivacyOnlyScope() != wantPrivacyOnly {
			t.Fatalf("%s.RequiresPrivacyOnlyScope() = %v, want %v", status, status.RequiresPrivacyOnlyScope(), wantPrivacyOnly)
		}
	}
	if _, err := domain.ParseAccountStatus("UNKNOWN"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for unknown AccountStatus, got %v", err)
	}

	for _, raw := range []string{"FULL", "BOOTSTRAP_ONBOARDING_ONLY", "PRIVACY_ONLY"} {
		scope, err := domain.ParseSessionScope(raw)
		if err != nil || !scope.IsValid() || scope.String() != raw {
			t.Fatalf("ParseSessionScope(%q) = (%q, %v)", raw, scope, err)
		}
	}
	if _, err := domain.ParseSessionScope("ADMIN"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for unknown SessionScope, got %v", err)
	}

	for _, raw := range []string{"LOBBY", "ACTIVE", "PAUSED_NO_GM", "ARCHIVED"} {
		gs, err := domain.ParseGroupStatus(raw)
		if err != nil || !gs.IsValid() || gs.String() != raw {
			t.Fatalf("ParseGroupStatus(%q) = (%q, %v)", raw, gs, err)
		}
	}
	if _, err := domain.ParseGroupStatus("CLOSED"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for unknown GroupStatus, got %v", err)
	}

	for _, raw := range []string{"PENDING", "APPROVED", "REJECTED", string(domain.GmPromotionStatusCancelled), "EXPIRED"} {
		ps, err := domain.ParseGmPromotionStatus(raw)
		if err != nil || !ps.IsValid() || ps.String() != raw {
			t.Fatalf("ParseGmPromotionStatus(%q) = (%q, %v)", raw, ps, err)
		}
	}
	if _, err := domain.ParseGmPromotionStatus("OPEN"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for unknown GmPromotionStatus, got %v", err)
	}

	for _, raw := range []string{
		"PRIVACY_NOTICE_ACKNOWLEDGED",
		"AGE_THRESHOLD_ATTESTED",
		"OPTIONAL_COMMUNITY_DISPLAY",
		"OPTIONAL_PRODUCT_COMMUNICATIONS",
	} {
		cp, err := domain.ParseConsentPurpose(raw)
		if err != nil || !cp.IsValid() || cp.String() != raw {
			t.Fatalf("ParseConsentPurpose(%q) = (%q, %v)", raw, cp, err)
		}
	}
	if _, err := domain.ParseConsentPurpose("MARKETING"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for unknown ConsentPurpose, got %v", err)
	}

	for _, raw := range []string{"ACCESS_EXPORT", "RECTIFICATION", "ERASURE", "RESTRICTION", "OBJECTION"} {
		rt, err := domain.ParseGdprRequestType(raw)
		if err != nil || !rt.IsValid() || rt.String() != raw {
			t.Fatalf("ParseGdprRequestType(%q) = (%q, %v)", raw, rt, err)
		}
	}
	if _, err := domain.ParseGdprRequestType("DELETE_ALL"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for unknown GdprRequestType, got %v", err)
	}

	for _, raw := range []string{
		"PENDING", "IN_PROGRESS", "GRACE_PERIOD", "COMPLETED",
		"REJECTED", string(domain.GdprRequestStatusCancelled), "PARTIALLY_RETAINED_LEGAL_HOLD",
	} {
		rs, err := domain.ParseGdprRequestStatus(raw)
		if err != nil || !rs.IsValid() || rs.String() != raw {
			t.Fatalf("ParseGdprRequestStatus(%q) = (%q, %v)", raw, rs, err)
		}
	}
	if _, err := domain.ParseGdprRequestStatus("DONE"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for unknown GdprRequestStatus, got %v", err)
	}

	if !domain.GroupMemberRolePlayer.IsValid() || !domain.GroupMemberRoleGameMaster.IsValid() || domain.GroupMemberRole("ADMIN").IsValid() {
		t.Fatal("unexpected GroupMemberRole validity")
	}
	if !domain.InvitationStatusPending.IsValid() || domain.InvitationStatus("UNKNOWN").IsValid() {
		t.Fatal("unexpected InvitationStatus validity")
	}
	if !domain.ConsentSourceSignUp.IsValid() || domain.ConsentSource("UNKNOWN").IsValid() {
		t.Fatal("unexpected ConsentSource validity")
	}
	if !domain.LegalHoldBasisArt173EAbusePrevention.IsValid() || domain.LegalHoldBasis("UNKNOWN").IsValid() {
		t.Fatal("unexpected LegalHoldBasis validity")
	}
	if !domain.ErasureKeyStatusActive.IsValid() || !domain.ErasureKeyStatusShredded.IsValid() || domain.ErasureKeyStatus("DELETED").IsValid() {
		t.Fatal("unexpected ErasureKeyStatus validity")
	}
	if !domain.GdprRecipientAckStatusAcknowledged.IsValid() || domain.GdprRecipientAckStatus("DONE").IsValid() {
		t.Fatal("unexpected GdprRecipientAckStatus validity")
	}
	if !domain.MFAMethodTOTP.IsValid() || !domain.MFAMethodWebAuthn.IsValid() || domain.MFAMethod("SMS").IsValid() {
		t.Fatal("unexpected MFAMethod validity")
	}
}

func TestAuditEntryAndOutboxEventValidation(t *testing.T) {
	t.Parallel()

	corrID, err := uuid.NewCorrelationID()
	if err != nil {
		t.Fatalf("NewCorrelationID() error: %v", err)
	}
	validRole := domain.RoleSystemAdmin
	badRole := domain.Role("ROOT")

	validAudit := domain.AuditEntry{
		ActorRole:     &validRole,
		Action:        "USER_ROLE_UPDATED",
		TargetType:    "user",
		CorrelationID: corrID,
	}
	if err := validAudit.Validate(); err != nil {
		t.Fatalf("valid AuditEntry failed validation: %v", err)
	}

	for name, entry := range map[string]domain.AuditEntry{
		"empty_action": {TargetType: "user", CorrelationID: corrID},
		"empty_target": {Action: "X", CorrelationID: corrID},
		"nil_corr":     {Action: "X", TargetType: "user"},
		"bad_role":     {Action: "X", TargetType: "user", CorrelationID: corrID, ActorRole: &badRole},
	} {
		if err := entry.Validate(); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("case %s: Validate() error = %v, want ErrInvalidArgument", name, err)
		}
	}

	validEvent := domain.OutboxEvent{
		Subject: "user.registered",
		Payload: []byte{0x01, 0x02},
	}
	if err := validEvent.Validate(); err != nil {
		t.Fatalf("valid OutboxEvent failed validation: %v", err)
	}

	for name, ev := range map[string]domain.OutboxEvent{
		"empty_subject":      {Payload: []byte{1}},
		"whitespace_subject": {Subject: "user registered", Payload: []byte{1}},
		"empty_payload":      {Subject: "user.registered"},
	} {
		if err := ev.Validate(); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("case %s: Validate() error = %v, want ErrInvalidArgument", name, err)
		}
	}
}
