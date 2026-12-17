// SPDX-License-Identifier: BSD-3-Clause

package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/ladrost/princesspink/services/website-service/internal/domain"
)

func TestValidateSlugAndSystemLocks(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		pageType domain.PageType
		raw      string
		want     string
		wantErr  error
	}{
		{name: "landing canonical", pageType: domain.PageTypeLandingPage, raw: "landing", want: "landing"},
		{name: "imprint empty defaults", pageType: domain.PageTypeImprint, raw: "", want: "imprint"},
		{name: "privacy canonical", pageType: domain.PageTypePrivacyPolicy, raw: "PRIVACY", want: "privacy"},
		{name: "landing wrong slug rejected", pageType: domain.PageTypeLandingPage, raw: "home", wantErr: domain.ErrProtectedSystemPage},
		{name: "custom valid slug", pageType: domain.PageTypeCustomStatic, raw: " Methodology ", want: "methodology"},
		{name: "custom hyphenated slug", pageType: domain.PageTypeCustomStatic, raw: "safety-policy-2026", want: "safety-policy-2026"},
		{name: "custom cannot use privacy", pageType: domain.PageTypeCustomStatic, raw: "privacy", wantErr: domain.ErrProtectedSystemPage},
		{name: "custom cannot use landing", pageType: domain.PageTypeCustomStatic, raw: "landing", wantErr: domain.ErrProtectedSystemPage},
		{name: "custom cannot use auth", pageType: domain.PageTypeCustomStatic, raw: "auth", wantErr: domain.ErrInvalidArgument},
		{name: "custom cannot use science", pageType: domain.PageTypeCustomStatic, raw: "science", wantErr: domain.ErrInvalidArgument},
		{name: "custom rejects path slash", pageType: domain.PageTypeCustomStatic, raw: "pages/about", wantErr: domain.ErrInvalidArgument},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := domain.ValidateSlug(tc.pageType, tc.raw)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("ValidateSlug(%s, %q) err = %v, want %v", tc.pageType, tc.raw, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ValidateSlug(%s, %q) unexpected error: %v", tc.pageType, tc.raw, err)
			}
			if got != tc.want {
				t.Fatalf("ValidateSlug(%s, %q) = %q, want %q", tc.pageType, tc.raw, got, tc.want)
			}
		})
	}
}

func TestValidateAllowedRolesAndShowcaseConfig(t *testing.T) {
	t.Parallel()

	if _, err := domain.ValidateAllowedRoles(domain.PageTypeLandingPage, []domain.Role{domain.RolePlayer}, false); !errors.Is(err, domain.ErrProtectedSystemPage) {
		t.Fatalf("expected ErrProtectedSystemPage for PUBLIC page roles, got %v", err)
	}
	if _, err := domain.ValidateAllowedRoles(domain.PageTypeCustomStatic, nil, true); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for empty required CUSTOM_STATIC roles, got %v", err)
	}
	roles, err := domain.ValidateAllowedRoles(domain.PageTypeCustomStatic, []domain.Role{domain.RoleScientist, domain.RolePlayer, domain.RoleScientist}, true)
	if err != nil {
		t.Fatalf("ValidateAllowedRoles valid unexpected error: %v", err)
	}
	if len(roles) != 2 || roles[0] != domain.RolePlayer || roles[1] != domain.RoleScientist {
		t.Fatalf("dedup/sorted roles = %v, want [PLAYER SCIENTIST]", roles)
	}

	if err := domain.ValidateShowcaseConfig(domain.PageAccessScopePublic, map[string]any{"widget": "population_stats"}); !errors.Is(err, domain.ErrProtectedSystemPage) {
		t.Fatalf("expected ErrProtectedSystemPage for non-empty showcase_config on PUBLIC page, got %v", err)
	}
	if err := domain.ValidateShowcaseConfig(domain.PageAccessScopePublic, nil); err != nil {
		t.Fatalf("empty showcase_config on PUBLIC page failed: %v", err)
	}
	if err := domain.ValidateShowcaseConfig(domain.PageAccessScopeAuthenticatedRBAC, map[string]any{"layout": "two-column"}); err != nil {
		t.Fatalf("valid showcase_config on AUTHENTICATED_RBAC page failed: %v", err)
	}
}

func TestMarkdownCompilerSanitizationAndPolicyGuard(t *testing.T) {
	t.Parallel()

	compiler := domain.NewMarkdownCompiler()

	// Benign scientific biology content must compile cleanly with zero warnings.
	okRes, err := compiler.Compile("# Human Reproduction & Genetics\n\nSimulation covers ABO blood types, ovulation cycles, mammary development, gestation, prenatal loss, and mortality.\n\n[Read Methodology](/pages/methodology)")
	if err != nil {
		t.Fatalf("Compile scientific content failed: %v", err)
	}
	if !strings.Contains(okRes.RenderedHTML, `<h1>Human Reproduction`) || !strings.Contains(okRes.RenderedHTML, `<a href="/pages/methodology">`) {
		t.Fatalf("unexpected compiled HTML: %s", okRes.RenderedHTML)
	}
	if len(okRes.PolicyWarnings) != 0 {
		t.Fatalf("unexpected policy warnings on benign scientific Markdown: %v", okRes.PolicyWarnings)
	}

	// Unsafe script, iframe, and javascript: URIs must be stripped and flagged.
	xssRes, err := compiler.Compile("<script>alert(1)</script>\n\n<iframe src=\"https://evil.example\"></iframe>\n\n[Click](javascript:alert(1))\n\nSafe paragraph.")
	if err != nil {
		t.Fatalf("Compile XSS input failed: %v", err)
	}
	lowerHTML := strings.ToLower(xssRes.RenderedHTML)
	if strings.Contains(lowerHTML, "<script") || strings.Contains(lowerHTML, "<iframe") || strings.Contains(lowerHTML, "javascript:") || strings.Contains(lowerHTML, "<img") {
		t.Fatalf("sanitizer leaked unsafe markup: %s", xssRes.RenderedHTML)
	}
	if len(xssRes.PolicyWarnings) == 0 {
		t.Fatal("expected sanitization policy warnings for stripped script/iframe/javascript:")
	}

	// Arbitrary image uploads must be rejected.
	if _, err := compiler.Compile("![upload](https://evil.example/pic.png)"); !errors.Is(err, domain.ErrPolicyViolation) {
		t.Fatalf("expected ErrPolicyViolation for markdown image embed, got %v", err)
	}
	if _, err := compiler.Compile("data:image/png;base64,iVBORw0KGgo="); !errors.Is(err, domain.ErrPolicyViolation) {
		t.Fatalf("expected ErrPolicyViolation for data:image upload, got %v", err)
	}

	// GDPR and deterministic PRNG phrasing ("explicit consent") must remain permitted,
	// whereas "explicit adult" / "explicit content" must fail content-policy checks.
	if err := domain.ValidateContentPolicy("privacy", "Users grant explicit consent under GDPR Art. 7."); err != nil {
		t.Fatalf("ValidateContentPolicy rejected valid GDPR explicit consent wording: %v", err)
	}
	if err := domain.ValidateContentPolicy("draft", "Contains explicit adult imagery."); !errors.Is(err, domain.ErrPolicyViolation) {
		t.Fatalf("expected ErrPolicyViolation for 'explicit adult', got %v", err)
	}

	// Obfuscated violence/nudity terms must fail content-policy checks.
	if _, err := compiler.Compile("This features *g**o**r**e* and **nude** scenes."); !errors.Is(err, domain.ErrPolicyViolation) {
		t.Fatalf("expected ErrPolicyViolation for obfuscated policy violation, got %v", err)
	}
}

func TestPortalPayloadValidationAndETagHelpers(t *testing.T) {
	t.Parallel()

	if _, err := domain.ValidatePortalPayloadJSON([]byte(`{"email":"alice@example.com"}`)); !errors.Is(err, domain.ErrPolicyViolation) {
		t.Fatalf("expected ErrPolicyViolation for email key in portal snapshot, got %v", err)
	}
	if _, err := domain.ValidatePortalPayloadJSON([]byte(`{"summary":"User alice@example.com joined"}`)); !errors.Is(err, domain.ErrPolicyViolation) {
		t.Fatalf("expected ErrPolicyViolation for embedded email PII, got %v", err)
	}
	if _, err := domain.ValidatePortalPayloadJSON([]byte(`{"summary":"Non-PII cohort stats","total_characters":120}`)); err != nil {
		t.Fatalf("ValidatePortalPayloadJSON valid failed: %v", err)
	}

	sha := domain.ComputeContentSHA384("Privacy", "GDPR Notice", "# Privacy", "<h1>Privacy</h1>", []byte(`{}`))
	if len(sha) != domain.SHA384HexLength {
		t.Fatalf("SHA-384 hex length = %d, want %d", len(sha), domain.SHA384HexLength)
	}
	etag := domain.FormatStrongETag(sha, 1)
	if !domain.ETagMatches(etag, etag) || !domain.ETagMatches(`W/`+etag, etag) || !domain.ETagMatches(`"other", `+etag, etag) {
		t.Fatalf("ETagMatches failed for %s", etag)
	}
	if domain.ETagMatches(`"sha384-different"`, etag) {
		t.Fatal("ETagMatches matched unequal ETag")
	}
}
