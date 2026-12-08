// SPDX-License-Identifier: BSD-3-Clause

package repository

import (
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
)

const (
	// Maximum byte length for bounded structural string tokens (such as UUIDs,
	// enums, SHA-384 hex digests, and RFC 3339 timestamps) so free-form user
	// prose can never be smuggled into immutable audit_logs (ADR-0025).
	maxAuditStringLen = 128

	// Maximum recursive map/slice nesting depth permitted in audit payloads.
	maxAuditNestingDepth = 4
)

// auditAllowedExactKeys enumerates the closed set of non-PII structural keys
// permitted inside user_admin.audit_logs.{old_state_enc,new_state_enc,metadata_enc}
// per ADR-0025 §3.1.2.
var auditAllowedExactKeys = map[string]struct{}{
	"action":               {},
	"aead_alg":             {},
	"bidx_key_version":     {},
	"environment":          {},
	"error_code":           {},
	"export_format":        {},
	"granted":              {},
	"grounds_code":         {},
	"key_status":           {},
	"key_version":          {},
	"legal_hold_basis":     {},
	"member_role":          {},
	"method":               {},
	"must_change_password": {},
	"prior_role":           {},
	"profile":              {},
	"purpose":              {},
	"reason_code":          {},
	"recipient_service":    {},
	"request_type":         {},
	"revoked_reason":       {},
	"role":                 {},
	"session_scope":        {},
	"sim_start_date":       {},
	"source":               {},
	"status":               {},
	"target_type":          {},
	"wrap_alg":             {},
}

// auditAllowedKeySuffixes enumerates safe structural key suffixes (UUIDv7
// references, boolean change/feature indicators, timestamps, counts, versions,
// and SHA-384 policy/payload digests). Every key is checked against
// auditForbiddenKeySubstrings first so PII keys can never slip through.
var auditAllowedKeySuffixes = []string{
	"_id",
	"_uuid",
	"_changed",
	"_enabled",
	"_attested",
	"_required",
	"_at",
	"_until",
	"_after",
	"_count",
	"_attempts",
	"_days",
	"_bytes",
	"_version",
	"_sha384",
	"_code",
	"_status",
	"_role",
	"_scope",
}

// auditForbiddenKeySubstrings explicitly blocks PII, credential, and free-text
// prose key names even when combined with an otherwise safe suffix (ADR-0025).
var auditForbiddenKeySubstrings = []string{
	"email",
	"display_name",
	"username",
	"full_name",
	"first_name",
	"last_name",
	"password",
	"passwd",
	"secret",
	"token",
	"jwt",
	"totp",
	"recovery_code",
	"public_key",
	"private_key",
	"wrapped_dek",
	"wrapped_user_dek",
	"user_dek",
	"kek",
	"ip_prefix",
	"client_ip",
	"remote_addr",
	"ip_addr",
	"user_agent",
	"statement",
	"request_note",
	"decision_reason",
	"lift_reason",
	"resolution_reason",
	"rationale",
	"prose",
	"comment",
	"message",
	"body",
	"payload",
	"address",
	"phone",
	"birthdate",
	"date_of_birth",
	"dob",
}

// auditForbiddenExactKeys blocks short ambiguous keys (such as "ip", "name",
// "note", or "reason") that cannot carry safe non-PII values.
var auditForbiddenExactKeys = map[string]struct{}{
	"ip":     {},
	"name":   {},
	"note":   {},
	"reason": {},
	"dek":    {},
	"hash":   {},
}

// SanitizeAuditMap enforces the ADR-0025 §3.1.2 zero-PII structural allow-list
// invariant for user_admin.audit_logs snapshots and metadata.
//
// Any key outside the structural allow-list, any forbidden PII/secret/prose
// key name, or any string value resembling an email address, IP/CIDR address,
// Argon2id hash, JWT, or free-form prose fails closed with
// [domain.ErrAuditPIIDetected]. A nil input map returns nil, nil.
func SanitizeAuditMap(input map[string]any) (map[string]any, error) {
	if input == nil {
		return nil, nil
	}
	return sanitizeAuditObject(input, 0)
}

func sanitizeAuditObject(input map[string]any, depth int) (map[string]any, error) {
	if depth > maxAuditNestingDepth {
		return nil, fmt.Errorf("%w: audit payload nesting exceeds depth %d", domain.ErrAuditPIIDetected, maxAuditNestingDepth)
	}
	out := make(map[string]any, len(input))
	for rawKey, rawVal := range input {
		key := strings.ToLower(strings.TrimSpace(rawKey))
		if !isAllowedAuditKey(key) {
			return nil, fmt.Errorf("%w: key %q is not permitted in zero-PII audit_logs", domain.ErrAuditPIIDetected, rawKey)
		}
		sanitizedVal, err := sanitizeAuditValue(key, rawVal, depth)
		if err != nil {
			return nil, err
		}
		out[key] = sanitizedVal
	}
	return out, nil
}

func isAllowedAuditKey(key string) bool {
	if key == "" {
		return false
	}
	if _, forbidden := auditForbiddenExactKeys[key]; forbidden {
		return false
	}
	// Allow explicit boolean change indicators like "email_changed" or
	// "display_name_changed" documented in ADR-0025 §3.1.2, while blocking
	// every other key containing "email", "display_name", etc.
	if key == "email_changed" || key == "display_name_changed" {
		return true
	}
	for _, sub := range auditForbiddenKeySubstrings {
		if strings.Contains(key, sub) {
			return false
		}
	}
	if _, allowed := auditAllowedExactKeys[key]; allowed {
		return true
	}
	for _, suffix := range auditAllowedKeySuffixes {
		if strings.HasSuffix(key, suffix) {
			return true
		}
	}
	return false
}

func sanitizeAuditValue(key string, val any, depth int) (any, error) {
	if val == nil {
		return nil, nil
	}

	switch v := val.(type) {
	case bool:
		return v, nil
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return v, nil
	case time.Time:
		return v.UTC().Format(time.RFC3339Nano), nil
	case uuid.UUID:
		return v.String(), nil
	case uuid.UserID:
		return v.String(), nil
	case uuid.GroupID:
		return v.String(), nil
	case uuid.CorrelationID:
		return v.String(), nil
	case uuid.CharacterID:
		return v.String(), nil
	case domain.Role:
		return validateAuditString(key, v.String())
	case domain.AccountStatus:
		return validateAuditString(key, v.String())
	case domain.SessionScope:
		return validateAuditString(key, v.String())
	case domain.GroupStatus:
		return validateAuditString(key, v.String())
	case domain.GroupMemberRole:
		return validateAuditString(key, v.String())
	case domain.InvitationStatus:
		return validateAuditString(key, v.String())
	case domain.GmPromotionStatus:
		return validateAuditString(key, v.String())
	case domain.ConsentPurpose:
		return validateAuditString(key, v.String())
	case domain.ConsentSource:
		return validateAuditString(key, v.String())
	case domain.GdprRequestType:
		return validateAuditString(key, v.String())
	case domain.GdprRequestStatus:
		return validateAuditString(key, v.String())
	case domain.LegalHoldBasis:
		return validateAuditString(key, v.String())
	case domain.ErasureKeyStatus:
		return validateAuditString(key, v.String())
	case domain.GdprRecipientAckStatus:
		return validateAuditString(key, v.String())
	case domain.MFAMethod:
		return validateAuditString(key, v.String())
	case string:
		return validateAuditString(key, v)
	case map[string]any:
		return sanitizeAuditObject(v, depth+1)
	case []string:
		if depth >= maxAuditNestingDepth {
			return nil, fmt.Errorf("%w: audit slice nesting exceeds depth %d", domain.ErrAuditPIIDetected, maxAuditNestingDepth)
		}
		out := make([]string, len(v))
		for i, item := range v {
			s, err := validateAuditString(key, item)
			if err != nil {
				return nil, err
			}
			out[i] = s
		}
		return out, nil
	default:
		return nil, fmt.Errorf("%w: unsupported audit value type %T for key %q", domain.ErrAuditPIIDetected, val, key)
	}
}

func validateAuditString(key, raw string) (string, error) {
	if key == "email_changed" || key == "display_name_changed" {
		return "", fmt.Errorf("%w: key %q must be boolean, not string", domain.ErrAuditPIIDetected, key)
	}
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > maxAuditStringLen {
		return "", fmt.Errorf("%w: value for key %q exceeds max structural token length %d", domain.ErrAuditPIIDetected, key, maxAuditStringLen)
	}
	if strings.ContainsRune(trimmed, '@') {
		return "", fmt.Errorf("%w: value for key %q appears to contain an email address", domain.ErrAuditPIIDetected, key)
	}
	if strings.HasPrefix(trimmed, "$argon2") || strings.HasPrefix(trimmed, "$2a$") || strings.HasPrefix(trimmed, "$2b$") {
		return "", fmt.Errorf("%w: value for key %q appears to contain a password hash", domain.ErrAuditPIIDetected, key)
	}
	if strings.HasPrefix(trimmed, "eyJ") && strings.Count(trimmed, ".") == 2 {
		return "", fmt.Errorf("%w: value for key %q appears to contain a JWT token", domain.ErrAuditPIIDetected, key)
	}
	if _, err := netip.ParseAddr(trimmed); err == nil {
		return "", fmt.Errorf("%w: value for key %q appears to contain an IP address", domain.ErrAuditPIIDetected, key)
	}
	if _, err := netip.ParsePrefix(trimmed); err == nil {
		return "", fmt.Errorf("%w: value for key %q appears to contain an IP CIDR prefix", domain.ErrAuditPIIDetected, key)
	}
	if strings.ContainsAny(trimmed, "\r\n") {
		return "", fmt.Errorf("%w: value for key %q must not contain multiline prose", domain.ErrAuditPIIDetected, key)
	}
	return trimmed, nil
}
