// SPDX-License-Identifier: BSD-3-Clause

package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-service/internal/domain"
)

func TestEnumsAndSafetyValidation(t *testing.T) {
	t.Parallel()

	for _, r := range []domain.Role{domain.RolePlayer, domain.RoleGameMaster, domain.RoleSystemAdmin, domain.RoleScientist} {
		if !r.IsValid() {
			t.Fatalf("Role %q should be valid", r)
		}
	}
	if domain.Role("UNKNOWN").IsValid() {
		t.Fatal("UNKNOWN role should be invalid")
	}

	if !domain.WorldServerStatusOnline.IsEligibleForSwitch() || !domain.WorldServerStatusHighLoad.IsEligibleForSwitch() {
		t.Fatal("ONLINE and HIGH_LOAD must be eligible for switching")
	}
	if domain.WorldServerStatusFull.IsEligibleForSwitch() || domain.WorldServerStatusMaintenance.IsEligibleForSwitch() {
		t.Fatal("FULL and MAINTENANCE must not be eligible for switching")
	}

	if _, _, err := domain.ValidateMessageBody("Discussing ovulation, intercourse, breast_volume_ml, desire points, and mortality statistics."); err != nil {
		t.Fatalf("scientific biological vocabulary rejected unexpectedly: %v", err)
	}

	for _, unsafe := range []string{
		"graphic gore scene",
		"explicit sex prose",
		"nudity image",
		"gunfire and slaughter",
	} {
		if _, _, err := domain.ValidateMessageBody(unsafe); !errors.Is(err, domain.ErrPolicyViolation) {
			t.Fatalf("expected ErrPolicyViolation for %q, got %v", unsafe, err)
		}
	}

	if _, _, err := domain.ValidateMessageBody(strings.Repeat("a", domain.MaxMessageBodyRunes+1)); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for >2000 runes, got %v", err)
	}
	if _, _, err := domain.ValidateMessageBody("bad\x07bell"); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for control char, got %v", err)
	}

	u1, u1Err := uuid.NewUserID()
	if u1Err != nil {
		t.Fatalf("NewUserID: %v", u1Err)
	}
	u2, u2Err := uuid.NewUserID()
	if u2Err != nil {
		t.Fatalf("NewUserID: %v", u2Err)
	}
	scrubbed, err := domain.SanitizeAndValidateModerationReason("User alice@example.com reported msg " + u1.String())
	if err != nil {
		t.Fatalf("SanitizeAndValidateModerationReason unexpected error: %v", err)
	}
	if strings.Contains(scrubbed, "alice@example.com") || strings.Contains(scrubbed, u1.String()) {
		t.Fatalf("expected PII email and UUID scrubbed from reason: %q", scrubbed)
	}

	low, high, dmErr := domain.CanonicalDMPair(u2, u1)
	if dmErr != nil {
		t.Fatalf("CanonicalDMPair unexpected error: %v", dmErr)
	}
	low2, high2, dmErr2 := domain.CanonicalDMPair(u1, u2)
	if dmErr2 != nil {
		t.Fatalf("CanonicalDMPair reverse error: %v", dmErr2)
	}
	if low != low2 || high != high2 || low == high {
		t.Fatalf("CanonicalDMPair not symmetric/distinct: (%s,%s) vs (%s,%s)", low, high, low2, high2)
	}
	if _, _, selfErr := domain.CanonicalDMPair(u1, u1); !errors.Is(selfErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected self-DM rejection, got %v", selfErr)
	}

	roll := int32(18)
	card := &domain.TabletopEventCard{
		EventCode:  "LINEAGE_CHECK",
		Summary:    "Rolled lineage milestone check",
		D20Roll:    &roll,
		D20Outcome: "SUCCESS",
	}
	if cardErr := domain.ValidateTabletopCard(card); cardErr != nil {
		t.Fatalf("ValidateTabletopCard unexpected error: %v", cardErr)
	}
	badRoll := int32(21)
	if badCardErr := domain.ValidateTabletopCard(&domain.TabletopEventCard{
		EventCode: "BAD_ROLL",
		Summary:   "Out of range",
		D20Roll:   &badRoll,
	}); !errors.Is(badCardErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for d20_roll=21, got %v", badCardErr)
	}

	if lim, limErr := domain.ClampHistoryLimit(120); limErr != nil || lim != domain.MaxHistoryLimit {
		t.Fatalf("ClampHistoryLimit(120) = (%d, %v), want (%d, nil)", lim, limErr, domain.MaxHistoryLimit)
	}
	if lim, limErr := domain.ClampHistoryLimit(0); limErr != nil || lim != domain.DefaultHistoryLimit {
		t.Fatalf("ClampHistoryLimit(0) = (%d, %v)", lim, limErr)
	}
	if _, limErr := domain.ClampHistoryLimit(-1); !errors.Is(limErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for -1 history limit, got %v", limErr)
	}
	if ps, psErr := domain.ClampPageSize(250); psErr != nil || ps != domain.MaxPageSize {
		t.Fatalf("ClampPageSize(250) = (%d, %v), want (%d, nil)", ps, psErr, domain.MaxPageSize)
	}
	if ps, psErr := domain.ClampPageSize(0); psErr != nil || ps != domain.DefaultPageSize {
		t.Fatalf("ClampPageSize(0) = (%d, %v)", ps, psErr)
	}
	if _, psErr := domain.ClampPageSize(-1); !errors.Is(psErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for -1 page size, got %v", psErr)
	}

	for _, ct := range []domain.ChannelType{domain.ChannelTypeGlobal, domain.ChannelTypeGroup, domain.ChannelTypeDirect} {
		if !ct.IsValid() {
			t.Fatalf("ChannelType %q should be valid", ct)
		}
	}
	if domain.ChannelType("INVALID").IsValid() {
		t.Fatal("INVALID ChannelType should be invalid")
	}
	for _, mk := range []domain.MessageKind{domain.MessageKindText, domain.MessageKindSystemNotice, domain.MessageKindTabletopEvent} {
		if !mk.IsValid() {
			t.Fatalf("MessageKind %q should be valid", mk)
		}
	}
	if domain.MessageKind("INVALID").IsValid() {
		t.Fatal("INVALID MessageKind should be invalid")
	}
	for _, bs := range []domain.BlockScope{domain.BlockScopeBlock, domain.BlockScopeMute} {
		if !bs.IsValid() {
			t.Fatalf("BlockScope %q should be valid", bs)
		}
	}
	if domain.BlockScope("INVALID").IsValid() {
		t.Fatal("INVALID BlockScope should be invalid")
	}
	for _, ma := range []domain.ModerationAction{
		domain.ModerationActionRedactMessage,
		domain.ModerationActionMuteInGroup,
		domain.ModerationActionReportContent,
		domain.ModerationActionFilterRejected,
	} {
		if !ma.IsValid() {
			t.Fatalf("ModerationAction %q should be valid", ma)
		}
	}
	if domain.ModerationAction("INVALID").IsValid() {
		t.Fatal("INVALID ModerationAction should be invalid")
	}

	if cn, cnErr := domain.ValidateCustomName("  Campaign Tavern  "); cnErr != nil || cn != "Campaign Tavern" {
		t.Fatalf("ValidateCustomName = (%q, %v)", cn, cnErr)
	}
	if _, cnErr := domain.ValidateCustomName("gore tavern"); !errors.Is(cnErr, domain.ErrPolicyViolation) {
		t.Fatalf("expected ErrPolicyViolation on custom name, got %v", cnErr)
	}
	if _, _, utfErr := domain.ValidateMessageBody(string([]byte{0xff, 0xfe})); !errors.Is(utfErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument on invalid UTF-8, got %v", utfErr)
	}
	if _, _, nilErr := domain.CanonicalDMPair(uuid.UserID{}, u1); !errors.Is(nilErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument on nil DM user, got %v", nilErr)
	}
	if (domain.UserDataExport{}).HasAnyData() {
		t.Fatal("empty export should report HasAnyData() == false")
	}
	if !(domain.UserDataExport{SentMessages: []domain.ExportSentMessage{{Body: "hi"}}}).HasAnyData() {
		t.Fatal("export with sent messages should report HasAnyData() == true")
	}
	if err := domain.ValidateTabletopCard(nil); err != nil {
		t.Fatalf("nil tabletop card should succeed: %v", err)
	}
	if err := domain.ValidateTabletopCard(&domain.TabletopEventCard{EventCode: "bad"}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected invalid event_code error, got %v", err)
	}
}
