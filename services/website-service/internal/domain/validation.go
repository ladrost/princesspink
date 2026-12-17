// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ladrost/princesspink/libs/uuid"
)

const (
	bootstrapSystemAuthorIDString = "01900000-0000-7000-8000-000000000001"
	minSlugLength                 = 1
	maxSlugLength                 = 80
	minLocaleLength               = 2
	maxLocaleLength               = 16
	maxTitleRunes                 = 200
	maxMetaDescriptionRunes       = 500
	maxChangeSummaryRunes         = 500
	minRationaleRunes             = 3
	maxRationaleRunes             = 500
	maxMarkdownBytes              = 512 << 10
	maxShowcaseConfigBytes        = 32 << 10
	maxPortalPayloadBytes         = 1 << 20

	// MaxSourceServiceRunes caps source_service identifiers on portal snapshots.
	MaxSourceServiceRunes = 100

	// MaxPortalTTLSeconds caps portal snapshot cache freshness TTLs (24h).
	MaxPortalTTLSeconds = 86400

	// SHA384HexLength is the exact hex-encoded byte length of SHA-384 (48 bytes).
	SHA384HexLength = 96
)

var (
	// BootstrapSystemAuthorID is the deterministic RFC 9562 UUIDv7 assigned to
	// initial `website-service bootstrap` seed revisions prior to SYSTEM_ADMIN
	// customization (ADR-0007, ADR-0017).
	BootstrapSystemAuthorID = uuid.MustParseUserID(bootstrapSystemAuthorIDString)

	slugPattern          = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	localePattern        = regexp.MustCompile(`^[a-z]{2,3}(?:-[A-Za-z0-9]{2,8})*$`)
	embeddedEmailPattern = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}`)
)

// reservedCustomSlugs lists system page slugs and top-level application route
// prefixes that CUSTOM_STATIC pages may never claim (ADR-0013 §4.2).
var reservedCustomSlugs = map[string]struct{}{
	"landing":   {},
	"imprint":   {},
	"privacy":   {},
	"auth":      {},
	"portal":    {},
	"science":   {},
	"public":    {},
	"admin":     {},
	"api":       {},
	"sheets":    {},
	"gm":        {},
	"chat":      {},
	"portraits": {},
	"static":    {},
	"healthz":   {},
	"readyz":    {},
	"metrics":   {},
	"eco":       {},
	"account":   {},
	"setup":     {},
	"install":   {},
	"bootstrap": {},
	"robots":    {},
	"favicon":   {},
}

// disallowedPolicyTokens enumerates violence, gore, weapon, nudity, and
// sexually explicit tokens forbidden across PrincessPink static pages and
// metadata (AGENTS.md §2). Matched strictly on normalized alphanumeric word
// tokens so scientific biological terms (such as "reproduction", "ovulation",
// "mammary", "breast", "gestation", "mortality", "prenatal", "blood", or
// "intercourse") are never falsely flagged.
var disallowedPolicyTokens = map[string]struct{}{
	// Violence, weapons, and gore.
	"assault":    {},
	"behead":     {},
	"beheading":  {},
	"bloodbath":  {},
	"bomb":       {},
	"bomber":     {},
	"brutal":     {},
	"butcher":    {},
	"carnage":    {},
	"corpse":     {},
	"decap":      {},
	"decapitate": {},
	"dismember":  {},
	"gore":       {},
	"gory":       {},
	"gun":        {},
	"gunman":     {},
	"homicide":   {},
	"kill":       {},
	"killer":     {},
	"killing":    {},
	"maim":       {},
	"massacre":   {},
	"murder":     {},
	"murderer":   {},
	"mutilate":   {},
	"rifle":      {},
	"slaughter":  {},
	"stab":       {},
	"stabbing":   {},
	"torture":    {},
	"violence":   {},
	"violent":    {},
	"weapon":     {},
	"weapons":    {},
	// Nudity and explicit/adult content.
	"anal":         {},
	"bdsm":         {},
	"blowjob":      {},
	"boob":         {},
	"boobs":        {},
	"cock":         {},
	"cum":          {},
	"cunt":         {},
	"dick":         {},
	"erotic":       {},
	"erotica":      {},
	"fetish":       {},
	"fuck":         {},
	"fucking":      {},
	"hentai":       {},
	"incest":       {},
	"kink":         {},
	"masturbate":   {},
	"masturbation": {},
	"naked":        {},
	"nipple":       {},
	"nipples":      {},
	"nsfw":         {},
	"nude":         {},
	"nudes":        {},
	"nudity":       {},
	"orgy":         {},
	"penis":        {},
	"porn":         {},
	"porno":        {},
	"pornographic": {},
	"pornography":  {},
	"pussy":        {},
	"rape":         {},
	"rapist":       {},
	"sex":          {},
	"sexual":       {},
	"sexually":     {},
	"shit":         {},
	"slut":         {},
	"stripper":     {},
	"tit":          {},
	"tits":         {},
	"topless":      {},
	"vagina":       {},
	"whore":        {},
	"xxx":          {},
}

// ValidateSlug verifies slug against pageType and ADR-0013 reserved route
// restrictions, returning the normalized lowercase slug.
func ValidateSlug(pageType PageType, raw string) (string, error) {
	if !pageType.IsValid() {
		return "", fmt.Errorf("%w: invalid page type", ErrInvalidArgument)
	}
	slug := strings.ToLower(strings.TrimSpace(raw))
	if expected, isSys := pageType.SystemSlug(); isSys {
		if slug == "" {
			slug = expected
		}
		if slug != expected {
			return "", fmt.Errorf("%w: %s page slug must be %q", ErrProtectedSystemPage, pageType, expected)
		}
		return slug, nil
	}

	if len(slug) < minSlugLength || len(slug) > maxSlugLength {
		return "", fmt.Errorf("%w: custom slug length must be between %d and %d", ErrInvalidArgument, minSlugLength, maxSlugLength)
	}
	if !slugPattern.MatchString(slug) {
		return "", fmt.Errorf("%w: custom slug must contain only lowercase ASCII letters, digits, and single hyphens", ErrInvalidArgument)
	}
	if _, reserved := reservedCustomSlugs[slug]; reserved {
		if slug == "landing" || slug == "imprint" || slug == "privacy" {
			return "", fmt.Errorf("%w: slug %q is permanently locked to protected public system pages", ErrProtectedSystemPage, slug)
		}
		return "", fmt.Errorf("%w: slug %q conflicts with a reserved platform route", ErrInvalidArgument, slug)
	}
	return slug, nil
}

// NormalizeLocale validates and normalizes a BCP-47 locale tag, defaulting
// empty inputs to "en".
func NormalizeLocale(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "en", nil
	}
	if len(trimmed) < minLocaleLength || len(trimmed) > maxLocaleLength {
		return "", fmt.Errorf("%w: locale length must be between %d and %d", ErrInvalidArgument, minLocaleLength, maxLocaleLength)
	}
	parts := strings.Split(trimmed, "-")
	parts[0] = strings.ToLower(parts[0])
	if len(parts) > 1 && len(parts[1]) == 2 {
		parts[1] = strings.ToUpper(parts[1])
	}
	normalized := strings.Join(parts, "-")
	if !localePattern.MatchString(normalized) {
		return "", fmt.Errorf("%w: invalid BCP-47 locale %q", ErrInvalidArgument, raw)
	}
	return normalized, nil
}

// ValidateAllowedRoles validates and deduplicates RBAC roles for pageType.
// Protected public system pages strictly reject any allowed_roles entries;
// CUSTOM_STATIC pages validate each role and optionally require >= 1 role.
func ValidateAllowedRoles(pageType PageType, roles []Role, requireNonEmpty bool) ([]Role, error) {
	if !pageType.IsValid() {
		return nil, fmt.Errorf("%w: invalid page type", ErrInvalidArgument)
	}
	if pageType.IsSystemPage() {
		if len(roles) > 0 {
			return nil, fmt.Errorf("%w: PUBLIC system pages cannot define custom allowed_roles", ErrProtectedSystemPage)
		}
		return nil, nil
	}
	seen := make(map[Role]struct{}, len(roles))
	dedup := make([]Role, 0, len(roles))
	for _, r := range roles {
		if !r.IsValid() {
			return nil, fmt.Errorf("%w: invalid role %q in allowed_roles", ErrInvalidArgument, r)
		}
		if _, ok := seen[r]; ok {
			continue
		}
		seen[r] = struct{}{}
		dedup = append(dedup, r)
	}
	slices.Sort(dedup)
	if requireNonEmpty && len(dedup) == 0 {
		return nil, fmt.Errorf("%w: CUSTOM_STATIC pages require at least one allowed role", ErrInvalidArgument)
	}
	return dedup, nil
}

// ValidateShowcaseConfig validates optional portal widget composition JSON for
// accessScope. Non-empty showcase_config is unconditionally rejected on PUBLIC
// pages (ADR-0013 §4.1 & data-models.md §5.2).
func ValidateShowcaseConfig(accessScope PageAccessScope, cfg map[string]any) error {
	if !accessScope.IsValid() {
		return fmt.Errorf("%w: invalid page access scope", ErrInvalidArgument)
	}
	if len(cfg) == 0 {
		return nil
	}
	if accessScope == PageAccessScopePublic {
		return fmt.Errorf("%w: PUBLIC system pages must carry an empty showcase_config", ErrProtectedSystemPage)
	}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("%w: marshal showcase_config: %w", ErrInvalidArgument, err)
	}
	if len(encoded) > maxShowcaseConfigBytes {
		return fmt.Errorf("%w: showcase_config exceeds maximum size of %d bytes", ErrInvalidArgument, maxShowcaseConfigBytes)
	}
	return validateShowcaseValues(cfg)
}

func validateShowcaseValues(v any) error {
	switch typed := v.(type) {
	case map[string]any:
		for k, val := range typed {
			if containsControlChars(k) {
				return fmt.Errorf("%w: showcase_config key contains forbidden control characters", ErrInvalidArgument)
			}
			if err := ValidateContentPolicy("showcase_config", k); err != nil {
				return err
			}
			if err := validateShowcaseValues(val); err != nil {
				return err
			}
		}
	case []any:
		for _, item := range typed {
			if err := validateShowcaseValues(item); err != nil {
				return err
			}
		}
	case string:
		if containsControlChars(typed) {
			return fmt.Errorf("%w: showcase_config string contains forbidden control characters", ErrInvalidArgument)
		}
		if err := ValidateContentPolicy("showcase_config", typed); err != nil {
			return err
		}
	}
	return nil
}

// ValidateTitle validates and trims a page revision title.
func ValidateTitle(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: title must not be empty", ErrInvalidArgument)
	}
	if containsControlChars(trimmed) {
		return "", fmt.Errorf("%w: title contains forbidden control characters", ErrInvalidArgument)
	}
	if utf8.RuneCountInString(trimmed) > maxTitleRunes {
		return "", fmt.Errorf("%w: title must not exceed %d characters", ErrInvalidArgument, maxTitleRunes)
	}
	if err := ValidateContentPolicy("title", trimmed); err != nil {
		return "", err
	}
	return trimmed, nil
}

// ValidateMetaDescription validates and trims an optional page meta description.
func ValidateMetaDescription(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if containsControlChars(trimmed) {
		return "", fmt.Errorf("%w: meta_description contains forbidden control characters", ErrInvalidArgument)
	}
	if utf8.RuneCountInString(trimmed) > maxMetaDescriptionRunes {
		return "", fmt.Errorf("%w: meta_description must not exceed %d characters", ErrInvalidArgument, maxMetaDescriptionRunes)
	}
	if err := ValidateContentPolicy("meta_description", trimmed); err != nil {
		return "", err
	}
	return trimmed, nil
}

// ValidateChangeSummary validates and trims an editorial revision summary.
func ValidateChangeSummary(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if containsControlChars(trimmed) {
		return "", fmt.Errorf("%w: change_summary contains forbidden control characters", ErrInvalidArgument)
	}
	if utf8.RuneCountInString(trimmed) > maxChangeSummaryRunes {
		return "", fmt.Errorf("%w: change_summary must not exceed %d characters", ErrInvalidArgument, maxChangeSummaryRunes)
	}
	if err := ValidateContentPolicy("change_summary", trimmed); err != nil {
		return "", err
	}
	return trimmed, nil
}

// ValidateRationale validates an audited rollback or unpublish rationale.
func ValidateRationale(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if containsControlChars(trimmed) {
		return "", fmt.Errorf("%w: rationale contains forbidden control characters", ErrInvalidArgument)
	}
	n := utf8.RuneCountInString(trimmed)
	if n < minRationaleRunes || n > maxRationaleRunes {
		return "", fmt.Errorf("%w: rationale must be between %d and %d characters", ErrInvalidArgument, minRationaleRunes, maxRationaleRunes)
	}
	if err := ValidateContentPolicy("rationale", trimmed); err != nil {
		return "", err
	}
	return trimmed, nil
}

// ValidateContentPolicy enforces PrincessPink's non-negotiable zero-violence,
// zero-gore, and zero-nudity policy on normalized alphanumeric word tokens and
// prohibited explicit-content phrases (AGENTS.md §2).
func ValidateContentPolicy(field, value string) error {
	if value == "" {
		return nil
	}
	tokens := extractWordTokens(value)
	for i, tok := range tokens {
		if _, banned := disallowedPolicyTokens[tok]; banned {
			return fmt.Errorf("%w: %s violates PrincessPink zero-violence/zero-nudity content policy", ErrPolicyViolation, field)
		}
		if tok == "explicit" && i+1 < len(tokens) {
			switch tokens[i+1] {
			case "content", "imagery", "adult", "scene", "scenes", "video", "videos":
				return fmt.Errorf("%w: %s violates PrincessPink zero-violence/zero-nudity content policy", ErrPolicyViolation, field)
			}
		}
	}
	return nil
}

func extractWordTokens(s string) []string {
	var tokens []string
	var buf strings.Builder
	flush := func() {
		if buf.Len() > 0 {
			tokens = append(tokens, buf.String())
			buf.Reset()
		}
	}
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			buf.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

func containsControlChars(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return true
		}
	}
	return false
}

// ValidatePortalPayloadJSON validates that payloadJSON is well-formed non-empty
// JSON within size bounds and free of disallowed content-policy tokens or raw
// unmasked email addresses (protecting /portal/* against accidental PII leaks).
func ValidatePortalPayloadJSON(payloadJSON []byte) ([]byte, error) {
	if len(payloadJSON) == 0 {
		return nil, fmt.Errorf("%w: portal snapshot payload_json must not be empty", ErrInvalidArgument)
	}
	if len(payloadJSON) > maxPortalPayloadBytes {
		return nil, fmt.Errorf("%w: portal snapshot payload_json exceeds %d bytes", ErrInvalidArgument, maxPortalPayloadBytes)
	}
	if !json.Valid(payloadJSON) {
		return nil, fmt.Errorf("%w: portal snapshot payload_json must be valid JSON", ErrInvalidArgument)
	}
	var parsed any
	if err := json.Unmarshal(payloadJSON, &parsed); err != nil {
		return nil, fmt.Errorf("%w: decode portal snapshot payload_json: %w", ErrInvalidArgument, err)
	}
	if err := validatePortalJSONValue(parsed); err != nil {
		return nil, err
	}
	canonical, err := json.Marshal(parsed)
	if err != nil {
		return nil, fmt.Errorf("canonicalize portal snapshot payload_json: %w", err)
	}
	return canonical, nil
}

var sensitivePortalKeyFragments = []string{
	"email",
	"password",
	"secret",
	"token",
	"private_key",
	"ip_address",
	"ip_prefix",
	"raw_message",
}

func validatePortalJSONValue(v any) error {
	switch typed := v.(type) {
	case map[string]any:
		for k, val := range typed {
			lowerKey := strings.ToLower(strings.TrimSpace(k))
			for _, frag := range sensitivePortalKeyFragments {
				if strings.Contains(lowerKey, frag) {
					return fmt.Errorf("%w: portal snapshot payload_json contains prohibited PII/secret key %q", ErrPolicyViolation, k)
				}
			}
			if err := validatePortalJSONValue(val); err != nil {
				return err
			}
		}
	case []any:
		for _, item := range typed {
			if err := validatePortalJSONValue(item); err != nil {
				return err
			}
		}
	case string:
		if embeddedEmailPattern.MatchString(typed) {
			return fmt.Errorf("%w: portal snapshot payload_json must not contain email PII", ErrPolicyViolation)
		}
		if err := ValidateContentPolicy("payload_json", typed); err != nil {
			return err
		}
	}
	return nil
}

// ComputeContentSHA384 computes a deterministic 96-character lowercase hex
// SHA-384 digest across all published page content components so revisions and
// /privacy consent pinning remain reproducible across restarts (ADR-0013, ADR-0025).
func ComputeContentSHA384(title, metaDescription, markdown, renderedHTML string, canonicalShowcaseJSON []byte) string {
	payload := struct {
		Title           string          `json:"title"`
		MetaDescription string          `json:"meta_description"`
		ContentMarkdown string          `json:"content_markdown"`
		RenderedHTML    string          `json:"rendered_html"`
		ShowcaseConfig  json.RawMessage `json:"showcase_config"`
	}{
		Title:           title,
		MetaDescription: metaDescription,
		ContentMarkdown: markdown,
		RenderedHTML:    renderedHTML,
		ShowcaseConfig:  canonicalShowcaseJSON,
	}
	if len(payload.ShowcaseConfig) == 0 {
		payload.ShowcaseConfig = json.RawMessage(`{}`)
	}
	encoded, marshalErr := json.Marshal(payload)
	if marshalErr != nil {
		// Fall back deterministically across length-delimited string fields if an
		// unvalidated ShowcaseConfig JSON byte slice fails canonical encoding.
		encoded = fmt.Appendf(nil, "%d:%s|%d:%s|%d:%s|%d:%s",
			len(title), title,
			len(metaDescription), metaDescription,
			len(markdown), markdown,
			len(renderedHTML), renderedHTML,
		)
	}
	return ComputeBytesSHA384(encoded)
}

// ComputeBytesSHA384 returns the 96-character lowercase hex SHA-384 digest of data.
func ComputeBytesSHA384(data []byte) string {
	sum := sha512.Sum384(data)
	return hex.EncodeToString(sum[:])
}

// FormatStrongETag formats a strong HTTP ETag validator bound to contentSHA384
// and revisionNumber (website.proto PageView.etag).
func FormatStrongETag(contentSHA384 string, revisionNumber int32) string {
	prefix := contentSHA384
	if len(prefix) > 32 {
		prefix = prefix[:32]
	}
	return fmt.Sprintf(`"sha384-%s-r%d"`, prefix, revisionNumber)
}

// ETagMatches reports whether an If-None-Match header value matches currentETag.
func ETagMatches(ifNoneMatch, currentETag string) bool {
	trimmed := strings.TrimSpace(ifNoneMatch)
	if trimmed == "" || currentETag == "" {
		return false
	}
	if trimmed == "*" {
		return true
	}
	for part := range strings.SplitSeq(trimmed, ",") {
		candidate := strings.TrimSpace(part)
		candidate = strings.TrimPrefix(candidate, "W/")
		if candidate == currentETag {
			return true
		}
		if strings.Trim(candidate, `"`) == strings.Trim(currentETag, `"`) {
			return true
		}
	}
	return false
}
