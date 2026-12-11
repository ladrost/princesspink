// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeAndValidateEmail(t *testing.T) {
	t.Parallel()

	validCases := []struct {
		name string
		in   string
		want string
	}{
		{name: "simple lowercase", in: "alice@example.org", want: "alice@example.org"},
		{name: "trimmed and folded", in: "  Alice.Mendel+lab@Example.ORG  ", want: "alice.mendel+lab@example.org"},
		{name: "subdomain", in: "dr.ada@bio.research.example.eu", want: "dr.ada@bio.research.example.eu"},
	}
	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := NormalizeAndValidateEmail(tc.in)
			if err != nil {
				t.Fatalf("NormalizeAndValidateEmail(%q) unexpected error: %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("NormalizeAndValidateEmail(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}

	invalidCases := []struct {
		name string
		in   string
	}{
		{name: "empty", in: ""},
		{name: "missing at", in: "alice.example.org"},
		{name: "missing dot in domain", in: "alice@localhost"},
		{name: "leading dot in domain", in: "alice@.example.org"},
		{name: "double dot in domain", in: "alice@example..org"},
		{name: "display phrase injection", in: "Alice <alice@example.org>"},
		{name: "embedded space", in: "ali ce@example.org"},
		{name: "control char", in: "alice\x00@example.org"},
		{name: "local part over 64", in: strings.Repeat("a", 65) + "@example.org"},
		{name: "over 254 total", in: strings.Repeat("a", 60) + "@" + strings.Repeat("b", 200) + ".org"},
	}
	for _, tc := range invalidCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := NormalizeAndValidateEmail(tc.in)
			if !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("NormalizeAndValidateEmail(%q) err = %v, want ErrInvalidArgument", tc.in, err)
			}
		})
	}
}

func TestValidatePassword(t *testing.T) {
	t.Parallel()

	if err := ValidatePassword("CorrectHorseBatteryStaple!"); err != nil {
		t.Fatalf("valid password rejected: %v", err)
	}
	if err := ValidatePassword(strings.Repeat("a", minPasswordLength)); err != nil {
		t.Fatalf("exact minimum password rejected: %v", err)
	}
	if err := ValidatePassword(strings.Repeat("a", maxPasswordLength)); err != nil {
		t.Fatalf("exact maximum password rejected: %v", err)
	}

	for name, pw := range map[string]string{
		"too short":       "short123456",
		"too long":        strings.Repeat("a", maxPasswordLength+1),
		"whitespace only": "            ",
		"nul byte":        "ValidPassw0rd\x00!",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if err := ValidatePassword(pw); !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("ValidatePassword(%q) err = %v, want ErrInvalidArgument", name, err)
			}
		})
	}
}

func TestValidateDisplayName(t *testing.T) {
	t.Parallel()

	// Benign RPG and scientific names must never be falsely flagged.
	for _, allowed := range []string{
		"Chronicler Clara",
		"Dr. Ada Mendel",
		"House Essex",
		"Scribe_042",
		"Biologist Élodie",
	} {
		got, err := ValidateDisplayName("  " + allowed + "  ")
		if err != nil {
			t.Fatalf("ValidateDisplayName(%q) unexpectedly failed: %v", allowed, err)
		}
		if got != allowed {
			t.Fatalf("ValidateDisplayName(%q) = %q, want %q", allowed, got, allowed)
		}
	}

	// Violence, weapons, gore, nudity, HTML injection, and invalid bounds must be rejected.
	for name, bad := range map[string]string{
		"too short":      "A",
		"too long":       strings.Repeat("x", maxDisplayNameLength+1),
		"html tag":       "<script>alert(1)</script>",
		"control char":   "Clara\nLine2",
		"violence word":  "Master Killer 99",
		"gore word":      "Bloodbath Baron",
		"weapon word":    "Rifle Ranger",
		"nudity word":    "Nude Portrait",
		"explicit word":  "NSFW_Chronicle",
		"hyphenated bad": "super-violent-player",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := ValidateDisplayName(bad); !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("ValidateDisplayName(%q) err = %v, want ErrInvalidArgument", bad, err)
			}
		})
	}
}

func TestValidatePolicyVersionAndDigest(t *testing.T) {
	t.Parallel()

	digest := strings.Repeat("ab", 48)
	v, d, err := ValidatePolicyVersionAndDigest("  2026.12-v1 ", strings.ToUpper(digest))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if v != "2026.12-v1" || d != digest {
		t.Fatalf("got (%q, %q), want (%q, %q)", v, d, "2026.12-v1", digest)
	}

	if _, _, err := ValidatePolicyVersionAndDigest("", digest); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for empty version, got %v", err)
	}
	if _, _, err := ValidatePolicyVersionAndDigest("v1", "deadbeef"); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for short sha384, got %v", err)
	}
	if _, _, err := ValidatePolicyVersionAndDigest("v1", strings.Repeat("zz", 48)); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for non-hex sha384, got %v", err)
	}
}

func TestNormalizeAndValidateIPPrefix(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in   string
		want string
	}{
		{in: "", want: ""},
		{in: "198.51.100.42", want: "198.51.100.0/24"},
		{in: "198.51.100.42/32", want: "198.51.100.0/24"},
		{in: "198.51.100.0/24", want: "198.51.100.0/24"},
		{in: "2001:db8:abcd:1234::5", want: "2001:db8:abcd::/48"},
		{in: "2001:db8:abcd:1234::5/128", want: "2001:db8:abcd::/48"},
	}
	for _, tc := range cases {
		got, err := NormalizeAndValidateIPPrefix(tc.in)
		if err != nil {
			t.Fatalf("NormalizeAndValidateIPPrefix(%q) err = %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("NormalizeAndValidateIPPrefix(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	if _, err := NormalizeAndValidateIPPrefix("not-an-ip"); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for invalid ip, got %v", err)
	}
}

func TestPostLoginRedirectPath(t *testing.T) {
	t.Parallel()

	if got := PostLoginRedirectPath(RoleSystemAdmin, SessionScopeBootstrapOnboardingOnly); got != "/account/onboarding" {
		t.Fatalf("onboarding redirect = %q, want /account/onboarding", got)
	}
	if got := PostLoginRedirectPath(RolePlayer, SessionScopePrivacyOnly); got != "/account/privacy" {
		t.Fatalf("privacy-only redirect = %q, want /account/privacy", got)
	}
	if got := PostLoginRedirectPath(RolePlayer, SessionScopeFull); got != "/sheets" {
		t.Fatalf("player redirect = %q, want /sheets", got)
	}
	if got := PostLoginRedirectPath(RoleGameMaster, SessionScopeFull); got != "/gm" {
		t.Fatalf("gm redirect = %q, want /gm", got)
	}
	if got := PostLoginRedirectPath(RoleScientist, SessionScopeFull); got != "/science" {
		t.Fatalf("scientist redirect = %q, want /science", got)
	}
	if got := PostLoginRedirectPath(RoleSystemAdmin, SessionScopeFull); got != "/admin/website" {
		t.Fatalf("admin redirect = %q, want /admin/website", got)
	}
}
