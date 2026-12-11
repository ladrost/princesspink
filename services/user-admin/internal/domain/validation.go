// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"encoding/hex"
	"fmt"
	"net/mail"
	"net/netip"
	"strings"
	"unicode"
	"unicode/utf8"

	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
)

const (
	// MinEmailLength is the shortest syntactically valid normalized email address ("a@b.c").
	MinEmailLength = 5

	// MaxEmailLength enforces RFC 5321 maximum normalized email address length.
	MaxEmailLength = 254

	// MaxEmailLocalPartLength enforces RFC 5321 maximum local-part length.
	MaxEmailLocalPartLength = 64

	// MinPasswordLength is the minimum accepted password length in Unicode runes
	// aligned with docs/api/openapi/edge-auth-groups-v1.yaml and ADR-0010.
	MinPasswordLength = 12

	// MinBootstrapCloudPasswordLength is the minimum high-entropy initial
	// SYSTEM_ADMIN bootstrap password length required in cloud environments
	// (dev, staging, prod; ADR-0017).
	MinBootstrapCloudPasswordLength = 20

	// MaxPasswordLength bounds password byte length aligned with OpenAPI schemas.
	MaxPasswordLength = 128

	// MinPromotionNoteLength is the minimum rune length for peer GM promotion
	// request notes aligned with docs/api/openapi/edge-auth-groups-v1.yaml.
	MinPromotionNoteLength = 5

	// MaxPromotionNoteLength bounds peer GM promotion request notes and decision reasons.
	MaxPromotionNoteLength = 500

	// MinGovernanceRationaleLength is the minimum rune length for mandatory
	// administrative governance rationales, ban reasons, and break-glass ticket references.
	MinGovernanceRationaleLength = 3

	// MaxGovernanceRationaleLength bounds mandatory administrative governance
	// rationales, ban reasons, and Eco Modus policy justifications.
	MaxGovernanceRationaleLength = 500

	// MinDisplayNameLength is the minimum rune length for user display names.
	MinDisplayNameLength = 2

	// MaxDisplayNameLength is the maximum rune length for user display names.
	MaxDisplayNameLength = 64

	// MaxPolicyVersionLength bounds Privacy Policy revision identifiers.
	MaxPolicyVersionLength = 64

	// PolicySHA384HexLength is the exact hex-encoded byte length of a SHA-384 digest (48 bytes = 96 hex chars).
	PolicySHA384HexLength = 96

	// MaxIPPrefixLength bounds serialized client IP/CIDR prefix strings.
	MaxIPPrefixLength = 64
)

// disallowedDisplayNameTokens enumerates prohibited violence, gore, weapon,
// nudity, and explicit/adult words rejected in user display names under
// PrincessPink's non-negotiable content and safety policy (AGENTS.md §2).
// Matched strictly on normalized alphanumeric word tokens so benign names such
// as "Chronicler Clara", "Dr. Ada Mendel", or "Essex" are never falsely flagged.
var disallowedDisplayNameTokens = map[string]struct{}{
	// Violence, weapons, and gore.
	"assault":   {},
	"behead":    {},
	"beheading": {},
	"bloodbath": {},
	"bomb":      {},
	"bomber":    {},
	"brutal":    {},
	"butcher":   {},
	"carnage":   {},
	"corpse":    {},
	"decap":     {},
	"dismember": {},
	"gore":      {},
	"gory":      {},
	"gun":       {},
	"gunman":    {},
	"homicide":  {},
	"kill":      {},
	"killer":    {},
	"killing":   {},
	"knife":     {},
	"massacre":  {},
	"murder":    {},
	"murderer":  {},
	"mutilate":  {},
	"rape":      {},
	"rapist":    {},
	"rifle":     {},
	"shoot":     {},
	"shooter":   {},
	"slaughter": {},
	"stab":      {},
	"stabber":   {},
	"suicide":   {},
	"terror":    {},
	"terrorist": {},
	"torture":   {},
	"violence":  {},
	"violent":   {},
	"weapon":    {},

	// Nudity and explicit/adult content.
	"boob":     {},
	"boobs":    {},
	"brothel":  {},
	"cock":     {},
	"cunt":     {},
	"dick":     {},
	"erotic":   {},
	"erotica":  {},
	"escort":   {},
	"fetish":   {},
	"fuck":     {},
	"fucker":   {},
	"fucking":  {},
	"hentai":   {},
	"naked":    {},
	"nsfw":     {},
	"nude":     {},
	"nudes":    {},
	"nudity":   {},
	"orgy":     {},
	"penis":    {},
	"porn":     {},
	"porno":    {},
	"pornstar": {},
	"pussy":    {},
	"sex":      {},
	"sexy":     {},
	"slut":     {},
	"stripper": {},
	"tits":     {},
	"titties":  {},
	"vagina":   {},
	"whore":    {},
	"xxx":      {},
}

// NormalizeAndValidateEmail applies Unicode NFC normalization, trimming, and
// lowercasing via [sharedcrypto.NormalizeEmail] and validates RFC 5321 / 5322
// email address syntax without allowing display phrases, whitespace, or control
// characters.
func NormalizeAndValidateEmail(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", fmt.Errorf("%w: email must be valid UTF-8", ErrInvalidArgument)
	}
	normalized := sharedcrypto.NormalizeValue(raw, sharedcrypto.NormalizeEmail)
	if len(normalized) < MinEmailLength || len(normalized) > MaxEmailLength {
		return "", fmt.Errorf("%w: email length must be in [%d, %d]", ErrInvalidArgument, MinEmailLength, MaxEmailLength)
	}
	for _, r := range normalized {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return "", fmt.Errorf("%w: email must not contain whitespace or control characters", ErrInvalidArgument)
		}
	}

	addr, err := mail.ParseAddress(normalized)
	if err != nil || addr.Name != "" || addr.Address != normalized {
		return "", fmt.Errorf("%w: invalid email address format", ErrInvalidArgument)
	}

	local, host, ok := strings.Cut(normalized, "@")
	if !ok || local == "" || len(local) > MaxEmailLocalPartLength || host == "" {
		return "", fmt.Errorf("%w: invalid email local or domain part", ErrInvalidArgument)
	}
	if !strings.Contains(host, ".") || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") || strings.Contains(host, "..") {
		return "", fmt.Errorf("%w: email domain must contain a valid dot-separated host", ErrInvalidArgument)
	}
	for label := range strings.SplitSeq(host, ".") {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", fmt.Errorf("%w: email domain contains invalid host label", ErrInvalidArgument)
		}
	}
	return normalized, nil
}

// ValidatePassword enforces PrincessPink password strength and safety bounds
// (12..128 characters, valid UTF-8, zero NUL bytes, and not purely whitespace;
// ADR-0010, docs/api/openapi/edge-auth-groups-v1.yaml).
func ValidatePassword(password string) error {
	if !utf8.ValidString(password) {
		return fmt.Errorf("%w: password must be valid UTF-8", ErrInvalidArgument)
	}
	if strings.ContainsRune(password, 0) {
		return fmt.Errorf("%w: password must not contain NUL bytes", ErrInvalidArgument)
	}
	if len(password) > MaxPasswordLength {
		return fmt.Errorf("%w: password length must not exceed %d bytes", ErrInvalidArgument, MaxPasswordLength)
	}
	if utf8.RuneCountInString(password) < MinPasswordLength {
		return fmt.Errorf("%w: password must be at least %d characters", ErrInvalidArgument, MinPasswordLength)
	}
	if strings.TrimSpace(password) == "" {
		return fmt.Errorf("%w: password must not be purely whitespace", ErrInvalidArgument)
	}
	return nil
}

// ValidateBootstrapPassword enforces [ValidatePassword] plus the ADR-0017
// >= 20-character high-entropy minimum for cloud initial SYSTEM_ADMIN bootstrap
// secrets (dev, staging, and prod).
func ValidateBootstrapPassword(password string, isCloud bool) error {
	if err := ValidatePassword(password); err != nil {
		return err
	}
	if isCloud && utf8.RuneCountInString(password) < MinBootstrapCloudPasswordLength {
		return fmt.Errorf("%w: cloud bootstrap password must be at least %d characters", ErrInvalidArgument, MinBootstrapCloudPasswordLength)
	}
	return nil
}

// ValidateRequiredSafeText validates a mandatory bounded governance text field
// (such as a peer GM promotion note, ban rationale, break-glass ticket reason,
// or Eco Modus operational justification) against length bounds, UTF-8/control
// safety, and PrincessPink's zero-violence and zero-nudity policy.
func ValidateRequiredSafeText(field, raw string, minRunes, maxRunes int) (string, error) {
	cleaned, err := ValidateBoundedSafeText(field, raw, maxRunes, false)
	if err != nil {
		return "", err
	}
	if utf8.RuneCountInString(cleaned) < minRunes {
		return "", fmt.Errorf("%w: %s must be at least %d characters", ErrInvalidArgument, field, minRunes)
	}
	return cleaned, nil
}

// ValidateDisplayName trims and validates a user's display name against length
// bounds (2..64 runes), control-character safety, and PrincessPink's
// non-negotiable zero-violence, zero-gore, and zero-nudity content policy
// (AGENTS.md §2, ADR-0010, ADR-0025).
func ValidateDisplayName(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", fmt.Errorf("%w: display_name must be valid UTF-8", ErrInvalidArgument)
	}
	trimmed := strings.TrimSpace(raw)
	runeCount := utf8.RuneCountInString(trimmed)
	if runeCount < MinDisplayNameLength || runeCount > MaxDisplayNameLength {
		return "", fmt.Errorf("%w: display_name length must be in [%d, %d] characters", ErrInvalidArgument, MinDisplayNameLength, MaxDisplayNameLength)
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("%w: display_name must not contain control characters", ErrInvalidArgument)
		}
		if r == '<' || r == '>' {
			return "", fmt.Errorf("%w: display_name must not contain HTML angle brackets", ErrInvalidArgument)
		}
	}

	for _, tok := range tokenizeAlphanumericLower(trimmed) {
		if _, banned := disallowedDisplayNameTokens[tok]; banned {
			return "", fmt.Errorf("%w: display_name violates zero-violence and zero-nudity content policy", ErrInvalidArgument)
		}
	}
	return trimmed, nil
}

// ValidatePolicyVersionAndDigest validates a Privacy Policy revision identifier
// and its 96-character hex-encoded SHA-384 content digest required for GDPR
// Art. 7/13/14 proof-of-consent records (ADR-0025).
func ValidatePolicyVersionAndDigest(version, sha384Hex string) (cleanVersion, cleanDigest string, err error) {
	cleanVersion = strings.TrimSpace(version)
	if cleanVersion == "" || len(cleanVersion) > MaxPolicyVersionLength {
		return "", "", fmt.Errorf("%w: privacy_policy_version must be 1..%d characters", ErrInvalidArgument, MaxPolicyVersionLength)
	}
	for _, r := range cleanVersion {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return "", "", fmt.Errorf("%w: privacy_policy_version must not contain whitespace or control characters", ErrInvalidArgument)
		}
	}

	cleanDigest = strings.ToLower(strings.TrimSpace(sha384Hex))
	if len(cleanDigest) != PolicySHA384HexLength {
		return "", "", fmt.Errorf("%w: privacy_policy_content_sha384 must be a 96-character hex SHA-384 digest", ErrInvalidArgument)
	}
	if _, decErr := hex.DecodeString(cleanDigest); decErr != nil {
		return "", "", fmt.Errorf("%w: privacy_policy_content_sha384 must be valid hexadecimal", ErrInvalidArgument)
	}
	return cleanVersion, cleanDigest, nil
}

// NormalizeAndValidateIPPrefix validates an optional anonymized client IP
// prefix (/24 IPv4 or /48 IPv6) for GDPR Art. 5(1)(c) data minimization
// (ADR-0025). Empty input returns ("", nil). Bare IP addresses are truncated
// automatically to /24 (IPv4) or /48 (IPv6) network prefixes.
func NormalizeAndValidateIPPrefix(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > MaxIPPrefixLength {
		return "", fmt.Errorf("%w: ip_prefix exceeds %d bytes", ErrInvalidArgument, MaxIPPrefixLength)
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return "", fmt.Errorf("%w: ip_prefix must not contain whitespace or control characters", ErrInvalidArgument)
		}
	}

	if pfx, err := netip.ParsePrefix(trimmed); err == nil {
		addr := pfx.Addr().Unmap()
		bits := pfx.Bits()
		if addr.Is4() && bits > 24 {
			bits = 24
		} else if addr.Is6() && bits > 48 {
			bits = 48
		}
		return netip.PrefixFrom(addr, bits).Masked().String(), nil
	}
	if addr, err := netip.ParseAddr(trimmed); err == nil {
		unmapped := addr.Unmap()
		if unmapped.Is4() {
			return netip.PrefixFrom(unmapped, 24).Masked().String(), nil
		}
		return netip.PrefixFrom(unmapped, 48).Masked().String(), nil
	}
	return "", fmt.Errorf("%w: ip_prefix must be a valid IP address or CIDR prefix", ErrInvalidArgument)
}

// PostLoginRedirectPath returns the canonical authenticated browser landing
// path for role under session scope (ADR-0010, ADR-0013, ADR-0015, ADR-0017,
// ADR-0025).
func PostLoginRedirectPath(role Role, scope SessionScope) string {
	switch scope {
	case SessionScopeBootstrapOnboardingOnly:
		return "/account/onboarding"
	case SessionScopePrivacyOnly:
		return "/account/privacy"
	}
	switch role {
	case RolePlayer:
		return "/sheets"
	case RoleGameMaster:
		return "/gm"
	case RoleScientist:
		return "/science"
	case RoleSystemAdmin:
		return "/admin/website"
	default:
		return "/"
	}
}

func tokenizeAlphanumericLower(s string) []string {
	var (
		tokens []string
		buf    strings.Builder
	)
	flush := func() {
		if buf.Len() > 0 {
			tokens = append(tokens, buf.String())
			buf.Reset()
		}
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			buf.WriteRune(unicode.ToLower(r))
		} else {
			flush()
		}
	}
	flush()
	return tokens
}
