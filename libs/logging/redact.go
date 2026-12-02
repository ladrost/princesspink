// SPDX-License-Identifier: BSD-3-Clause

package logging

import (
	"log/slog"
	"slices"
	"strings"
	"sync"
	"unicode"
)

// sensitivePattern defines a normalized redaction rule. Short acronyms (such as
// "dsn") match whole delimiter/camelCase tokens to avoid unrelated substring
// false positives, while longer patterns match both snake_case and concatenated
// forms.
type sensitivePattern struct {
	canonical string
	compact   string
	tokenOnly bool
}

func defaultSensitiveKeyNames() []string {
	return []string{
		"password",
		"secret",
		"token",
		"authorization",
		"cookie",
		"mfa_secret",
		"dsn",
		"email",
		"client_assertion",
		"access_token",
		"private_key",
	}
}

func compileSensitivePatterns(keys []string) []sensitivePattern {
	patterns := make([]sensitivePattern, 0, len(keys))
	seen := make(map[string]struct{}, len(keys))
	for _, raw := range keys {
		norm := normalizeKey(raw)
		if norm == "" {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		compact := strings.ReplaceAll(norm, "_", "")
		patterns = append(patterns, sensitivePattern{
			canonical: norm,
			compact:   compact,
			tokenOnly: len(compact) <= 3,
		})
	}
	return patterns
}

var compiledDefaultPatterns = sync.OnceValue(func() []sensitivePattern {
	return compileSensitivePatterns(defaultSensitiveKeyNames())
})

// SensitiveKeys returns a copy of the mandatory baseline sensitive key patterns
// redacted by [ReplaceAttr] per ADR-0003 and ADR-0016.
func SensitiveKeys() []string {
	return defaultSensitiveKeyNames()
}

// IsSensitiveKey reports whether key matches any mandatory sensitive PII or
// secret key pattern (case-insensitive, normalizing hyphens, dots, spaces, and
// camelCase boundaries).
func IsSensitiveKey(key string) bool {
	return matchesSensitivePatterns(key, compiledDefaultPatterns())
}

// ReplaceAttr is a [slog.HandlerOptions] ReplaceAttr hook that redacts every
// attribute whose key (or enclosing group name) matches a mandatory sensitive
// PII or secret pattern to [RedactedValue] ("[REDACTED]") per ADR-0003 and
// ADR-0016.
//
// Empty attributes are returned unchanged so slog continues to drop them
// cleanly. When invoked directly with a [slog.KindGroup] attribute, sensitive
// groups collapse to [RedactedValue] and non-sensitive groups are sanitized
// recursively.
func ReplaceAttr(groups []string, a slog.Attr) slog.Attr {
	return redactAttr(groups, a, compiledDefaultPatterns())
}

// NewReplaceAttr builds a [slog.HandlerOptions] ReplaceAttr hook enforcing all
// mandatory sensitive key patterns from [SensitiveKeys] plus any caller-supplied
// extraSensitiveKeys. Mandatory patterns can never be removed or weakened.
func NewReplaceAttr(extraSensitiveKeys ...string) func(groups []string, a slog.Attr) slog.Attr {
	allKeys := append(defaultSensitiveKeyNames(), extraSensitiveKeys...)
	patterns := compileSensitivePatterns(allKeys)
	return func(groups []string, a slog.Attr) slog.Attr {
		return redactAttr(groups, a, patterns)
	}
}

func redactAttr(groups []string, a slog.Attr, patterns []sensitivePattern) slog.Attr {
	if a.Equal(slog.Attr{}) {
		return a
	}

	// Fast-path standard top-level slog metadata keys when outside any group.
	if len(groups) == 0 {
		switch a.Key {
		case slog.TimeKey, slog.LevelKey, slog.MessageKey, slog.SourceKey:
			return a
		}
	}

	for _, g := range groups {
		if matchesSensitivePatterns(g, patterns) {
			return slog.String(a.Key, RedactedValue)
		}
	}

	if matchesSensitivePatterns(a.Key, patterns) {
		return slog.String(a.Key, RedactedValue)
	}

	if a.Value.Kind() == slog.KindGroup {
		childGroups := append(slices.Clone(groups), a.Key)
		orig := a.Value.Group()
		sanitized := make([]slog.Attr, len(orig))
		for i, child := range orig {
			sanitized[i] = redactAttr(childGroups, child, patterns)
		}
		return slog.Attr{Key: a.Key, Value: slog.GroupValue(sanitized...)}
	}

	return a
}

func matchesSensitivePatterns(key string, patterns []sensitivePattern) bool {
	norm := normalizeKey(key)
	if norm == "" {
		return false
	}
	compact := strings.ReplaceAll(norm, "_", "")
	tokens := strings.Split(norm, "_")

	for _, p := range patterns {
		if p.tokenOnly {
			if norm == p.canonical || slices.Contains(tokens, p.canonical) {
				return true
			}
			continue
		}
		if strings.Contains(norm, p.canonical) || strings.Contains(compact, p.compact) {
			return true
		}
	}
	return false
}

// normalizeKey converts arbitrary attribute keys (snake_case, kebab-case,
// dot.notation, camelCase, and PascalCase acronyms like MFASecret or
// postgresDSN) into lowercase underscore-delimited form.
func normalizeKey(key string) string {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return ""
	}

	runes := []rune(trimmed)
	var b strings.Builder
	b.Grow(len(trimmed) + 4)

	lastUnderscore := true
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			if !lastUnderscore {
				b.WriteByte('_')
				lastUnderscore = true
			}
			continue
		}

		if unicode.IsUpper(r) && i > 0 && !lastUnderscore {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				b.WriteByte('_')
			}
		}

		b.WriteRune(unicode.ToLower(r))
		lastUnderscore = false
	}

	return strings.Trim(b.String(), "_")
}
