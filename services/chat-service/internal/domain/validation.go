// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ladrost/princesspink/libs/uuid"
)

const (
	// MinMessageBodyRunes is the minimum trimmed rune count for chat messages.
	MinMessageBodyRunes = 1

	// MaxMessageBodyRunes mirrors PostgreSQL CHECK (body_char_len BETWEEN 1 AND 2000).
	MaxMessageBodyRunes = 2000

	minCustomNameRunes       = 1
	maxCustomNameRunes       = 120
	minModerationReasonRunes = 3
	maxModerationReasonRunes = 500

	// DefaultHistoryLimit is applied when FetchChannelHistory omits limit.
	DefaultHistoryLimit = 50

	// MaxHistoryLimit enforces the ADR-0022 <= 50 message history cap.
	MaxHistoryLimit = 50

	// DefaultPageSize is applied when List RPCs omit page_size.
	DefaultPageSize = 25

	// MaxPageSize caps list RPC page sizes.
	MaxPageSize = 100

	// RedactedBodyPlaceholder replaces Group-GM moderated messages in chat.messages.body_enc.
	RedactedBodyPlaceholder = "[redacted]"

	// ErasedBodyPlaceholder replaces GDPR Art. 17 erased user messages in chat.messages.body_enc.
	ErasedBodyPlaceholder = "[erased]"

	// AutomatedFilterReason records non-PII moderation audit context without storing offending text.
	AutomatedFilterReason = "AUTOMATED_SAFETY_FILTER_REJECTED"
)

var (
	emailPattern = regexp.MustCompile(`(?i)\b[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}\b`)
	uuidPattern  = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	eventCodeRe  = regexp.MustCompile(`^[A-Z0-9_]{2,64}$`)

	// Policy tokens below enforce PrincessPink's zero-violence and zero-nudity
	// safety policy while leaving scientific biological vocabulary (e.g.,
	// ovulation, reproduction, intercourse, contraception, erection, orgasm,
	// vaginismus, mammary, breast, gestation, mortality, blood, desire) intact.
	disallowedPolicyTokens = map[string]struct{}{
		"bloodbath":   {},
		"bloodshed":   {},
		"brutalize":   {},
		"decapitate":  {},
		"erotic":      {},
		"erotica":     {},
		"explicitsex": {},
		"genocide":    {},
		"gore":        {},
		"gunfire":     {},
		"hentai":      {},
		"homicide":    {},
		"massacre":    {},
		"murder":      {},
		"mutilate":    {},
		"mutilation":  {},
		"nsfw":        {},
		"nude":        {},
		"nudity":      {},
		"porn":        {},
		"pornography": {},
		"rape":        {},
		"slaughter":   {},
		"suicide":     {},
		"terrorist":   {},
		"torture":     {},
		"weapon":      {},
		"weapons":     {},
	}
)

// CanonicalDMPair orders two distinct non-nil UserIDs lexicographically so
// dm_user_low_id < dm_user_high_id holds consistently in PostgreSQL and NATS
// DM subjects (dm_user_low_id < dm_user_high_id CHECK constraint).
func CanonicalDMPair(a, b uuid.UserID) (low, high uuid.UserID, err error) {
	if a.IsNil() || b.IsNil() {
		return uuid.UserID{}, uuid.UserID{}, fmt.Errorf("%w: direct message participant user IDs must be non-nil", ErrInvalidArgument)
	}
	if a == b {
		return uuid.UserID{}, uuid.UserID{}, fmt.Errorf("%w: direct message requires two distinct users", ErrInvalidArgument)
	}
	if a.String() < b.String() {
		return a, b, nil
	}
	return b, a, nil
}

// ValidateMessageBody trims whitespace, validates UTF-8 and control characters,
// enforces [MinMessageBodyRunes, MaxMessageBodyRunes], and checks PrincessPink's
// zero-violence/zero-nudity safety policy.
func ValidateMessageBody(raw string) (trimmed string, charLen int32, err error) {
	clean, err := sanitizeAndCheckText("message body", raw, MinMessageBodyRunes, MaxMessageBodyRunes)
	if err != nil {
		return "", 0, err
	}
	if err := validateZeroViolenceZeroNudity(clean); err != nil {
		return "", 0, err
	}
	runeCount := utf8.RuneCountInString(clean)
	if runeCount < MinMessageBodyRunes || runeCount > MaxMessageBodyRunes {
		return "", 0, fmt.Errorf("%w: message body length out of bounds (%d)", ErrInvalidArgument, runeCount)
	}
	return clean, int32(runeCount), nil
}

// ValidateCustomName validates an optional Group channel custom label.
func ValidateCustomName(raw string) (string, error) {
	clean, err := sanitizeAndCheckText("custom_name", raw, minCustomNameRunes, maxCustomNameRunes)
	if err != nil {
		return "", err
	}
	if err := validateZeroViolenceZeroNudity(clean); err != nil {
		return "", err
	}
	return clean, nil
}

// SanitizeAndValidateModerationReason scrubs embedded email PII and raw UUID
// identity strings from moderation notes, enforces length bounds, and verifies
// zero-violence/zero-nudity policy compliance (ADR-0025).
func SanitizeAndValidateModerationReason(raw string) (string, error) {
	scrubbed := emailPattern.ReplaceAllString(raw, "[redacted-email]")
	scrubbed = uuidPattern.ReplaceAllString(scrubbed, "[redacted-id]")
	clean, err := sanitizeAndCheckText("moderation reason", scrubbed, minModerationReasonRunes, maxModerationReasonRunes)
	if err != nil {
		return "", err
	}
	if err := validateZeroViolenceZeroNudity(clean); err != nil {
		return "", err
	}
	return clean, nil
}

// ValidateTabletopCard validates optional non-explicit AD&D event card metadata.
func ValidateTabletopCard(card *TabletopEventCard) error {
	if card == nil {
		return nil
	}
	card.EventCode = strings.TrimSpace(card.EventCode)
	if !eventCodeRe.MatchString(card.EventCode) {
		return fmt.Errorf("%w: tabletop event_code must match ^[A-Z0-9_]{2,64}$", ErrInvalidArgument)
	}
	summary, err := sanitizeAndCheckText("tabletop summary", card.Summary, 1, 500)
	if err != nil {
		return err
	}
	if err := validateZeroViolenceZeroNudity(summary); err != nil {
		return err
	}
	card.Summary = summary

	if card.D20Roll != nil && (*card.D20Roll < 1 || *card.D20Roll > 20) {
		return fmt.Errorf("%w: d20_roll must be in [1, 20]", ErrInvalidArgument)
	}

	outcome := strings.TrimSpace(card.D20Outcome)
	if outcome != "" {
		cleanOutcome, outErr := sanitizeAndCheckText("tabletop d20_outcome", outcome, 1, 64)
		if outErr != nil {
			return outErr
		}
		if polErr := validateZeroViolenceZeroNudity(cleanOutcome); polErr != nil {
			return polErr
		}
		card.D20Outcome = cleanOutcome
	} else {
		card.D20Outcome = ""
	}
	return nil
}

func validateZeroViolenceZeroNudity(text string) error {
	tokens := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for _, tok := range tokens {
		if _, banned := disallowedPolicyTokens[tok]; banned {
			return fmt.Errorf("%w: content violates zero-violence/zero-nudity policy", ErrPolicyViolation)
		}
	}
	for i := 0; i+1 < len(tokens); i++ {
		if tokens[i] == "explicit" && tokens[i+1] == "sex" {
			return fmt.Errorf("%w: content violates zero-violence/zero-nudity policy", ErrPolicyViolation)
		}
	}
	return nil
}

// ClampHistoryLimit enforces FetchChannelHistory's [1, MaxHistoryLimit] cap.
func ClampHistoryLimit(limit int32) (int, error) {
	if limit < 0 {
		return 0, fmt.Errorf("%w: history limit must be >= 0", ErrInvalidArgument)
	}
	if limit == 0 {
		return DefaultHistoryLimit, nil
	}
	return min(int(limit), MaxHistoryLimit), nil
}

// ClampPageSize enforces List RPC pagination bounds in [1, MaxPageSize].
func ClampPageSize(size int32) (int, error) {
	if size < 0 {
		return 0, fmt.Errorf("%w: page_size must be >= 0", ErrInvalidArgument)
	}
	if size == 0 {
		return DefaultPageSize, nil
	}
	return min(int(size), MaxPageSize), nil
}

func sanitizeAndCheckText(field, raw string, minRunes, maxRunes int) (string, error) {
	if !utf8.ValidString(raw) {
		return "", fmt.Errorf("%w: %s must be valid UTF-8", ErrInvalidArgument, field)
	}
	trimmed := strings.TrimSpace(raw)
	for _, r := range trimmed {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return "", fmt.Errorf("%w: %s contains disallowed control characters", ErrInvalidArgument, field)
		}
	}
	n := utf8.RuneCountInString(trimmed)
	if n < minRunes || n > maxRunes {
		return "", fmt.Errorf("%w: %s length must be between %d and %d runes (got %d)", ErrInvalidArgument, field, minRunes, maxRunes, n)
	}
	return trimmed, nil
}
