// SPDX-License-Identifier: BSD-3-Clause

package repository_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	"github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

func TestSanitizeAuditMapAllowsNonPIIStructuralFields(t *testing.T) {
	t.Parallel()

	userID, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID() error: %v", err)
	}
	groupID, err := uuid.NewGroupID()
	if err != nil {
		t.Fatalf("NewGroupID() error: %v", err)
	}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

	familyID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7() error: %v", err)
	}

	input := map[string]any{
		"user_id":               userID,
		"group_id":              groupID,
		"token_family_id":       familyID,
		"role":                  domain.RoleGameMaster,
		"status":                domain.AccountStatusActive,
		"request_type":          domain.GdprRequestTypeErasure,
		"legal_hold_basis":      domain.LegalHoldBasisArt173EAbusePrevention,
		"email_changed":         true,
		"display_name_changed":  false,
		"must_change_password":  true,
		"password_changed":      true,
		"mfa_enabled":           true,
		"failed_login_attempts": int16(0),
		"email_verified_at":     now,
		"locked_until":          now.Add(15 * time.Minute),
		"policy_version":        "v2.1.0",
		"policy_content_sha384": strings.Repeat("a", 96),
		"recorded_at":           now,
		"profile":               domain.EcoModeProfileDeepEco,
		"tier":                  domain.EcoTierStatistics,
		"pin_awake_until":       now.Add(2 * time.Hour),
		"override_count":        2,
	}

	got, err := repository.SanitizeAuditMap(input)
	if err != nil {
		t.Fatalf("SanitizeAuditMap() unexpected error: %v", err)
	}
	if got["user_id"] != userID.String() {
		t.Fatalf("user_id = %v, want %s", got["user_id"], userID.String())
	}
	if got["role"] != "GAME_MASTER" || got["email_changed"] != true {
		t.Fatalf("unexpected sanitized audit map: %+v", got)
	}
}

func TestSanitizeAuditMapRejectsPIIAndDisallowedFields(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		input map[string]any
	}{
		{name: "raw_email_key", input: map[string]any{"email": "player@example.org"}},
		{name: "new_email_key", input: map[string]any{"new_email": "player@example.org"}},
		{name: "display_name_key", input: map[string]any{"display_name": "Alice"}},
		{name: "ip_prefix_key", input: map[string]any{"ip_prefix": "198.51.100.0/24"}},
		{name: "raw_ip_key", input: map[string]any{"ip": "203.0.113.1"}},
		{name: "password_hash_key", input: map[string]any{"password_hash": "$argon2id$" + "v=19$m=65536,t=3,p=2$synthetic$fixture"}},
		{name: "secret_key", input: map[string]any{"mfa_secret": "SYNTHETIC-TOTP-FIXTURE"}},
		{name: "free_text_reason", input: map[string]any{"reason": "Repeated harassment of other players"}},
		{name: "user_statement", input: map[string]any{"user_statement": "Please delete my account"}},
		{name: "unlisted_key", input: map[string]any{"custom_field": "hello"}},
		{name: "email_smuggled_in_allowed_key", input: map[string]any{"reason_code": "alice@example.org"}},
		{name: "ip_smuggled_in_allowed_key", input: map[string]any{"reason_code": "198.51.100.42"}},
		{name: "cidr_smuggled_in_allowed_key", input: map[string]any{"reason_code": "198.51.100.0/24"}},
		{name: "argon2_smuggled_in_allowed_key", input: map[string]any{"policy_version": "$argon2id$v=19$m=65536,t=3,p=2$x$y"}},
		{name: "jwt_smuggled_in_allowed_key", input: map[string]any{"policy_version": "eyJhbGciOiJNTC1EU0EtNjUifQ.eyJzdWIiOiIxMjMifQ.sig"}},
		{name: "non_bool_email_changed", input: map[string]any{"email_changed": "alice@example.org"}},
		{name: "non_bool_must_change_password", input: map[string]any{"must_change_password": "secret-pass"}},
		{name: "non_bool_password_changed", input: map[string]any{"password_changed": "secret-pass"}},
		{name: "invalid_token_family_id", input: map[string]any{"token_family_id": "not-a-uuid"}},
		{name: "multiline_prose", input: map[string]any{"reason_code": "line1\nline2"}},
		{name: "overlong_value", input: map[string]any{"reason_code": strings.Repeat("x", 129)}},
	}

	for _, tc := range cases {
		_, err := repository.SanitizeAuditMap(tc.input)
		if !errors.Is(err, domain.ErrAuditPIIDetected) {
			t.Fatalf("case %s: SanitizeAuditMap() error = %v, want ErrAuditPIIDetected", tc.name, err)
		}
	}
}

func TestDeriveKEKAndMapPGError(t *testing.T) {
	t.Parallel()

	hexKEK := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" +
		"fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	kek, err := repository.DeriveKEK(sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(hexKEK),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
	})
	if err != nil {
		t.Fatalf("DeriveKEK(hex) unexpected error: %v", err)
	}
	if kek == nil || kek.PublicKey() == nil {
		t.Fatal("DeriveKEK(hex) returned nil key")
	}
	wantHexKEK, err := crypto.DeriveKEKFromHex(hexKEK)
	if err != nil {
		t.Fatalf("DeriveKEKFromHex() unexpected error: %v", err)
	}
	sampleDEK, err := crypto.GenerateDEK()
	if err != nil {
		t.Fatalf("GenerateDEK() unexpected error: %v", err)
	}
	wrapped, err := crypto.WrapDEK(wantHexKEK.PublicKey(), sampleDEK, []byte("test-kek-parity"))
	if err != nil {
		t.Fatalf("WrapDEK() unexpected error: %v", err)
	}
	unwrapped, err := crypto.UnwrapDEK(kek, wrapped, []byte("test-kek-parity"))
	if err != nil || string(unwrapped) != string(sampleDEK) {
		t.Fatalf("DeriveKEK(hex) did not match crypto.DeriveKEKFromHex: err=%v", err)
	}

	rawSeed := "raw-high-entropy-key-material-exceeding-32-bytes!"
	rawKEK, err := repository.DeriveKEK(sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(rawSeed),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
	})
	if err != nil || rawKEK == nil {
		t.Fatalf("DeriveKEK(raw) unexpected error: %v", err)
	}
	wantRawKEK, err := crypto.DeriveKEKPair([]byte(rawSeed))
	if err != nil {
		t.Fatalf("DeriveKEKPair(raw) unexpected error: %v", err)
	}
	wrappedRaw, err := crypto.WrapDEK(wantRawKEK.PublicKey(), sampleDEK, []byte("test-raw-parity"))
	if err != nil {
		t.Fatalf("WrapDEK(raw) unexpected error: %v", err)
	}
	unwrappedRaw, err := crypto.UnwrapDEK(rawKEK, wrappedRaw, []byte("test-raw-parity"))
	if err != nil || string(unwrappedRaw) != string(sampleDEK) {
		t.Fatalf("DeriveKEK(raw) did not match crypto.DeriveKEKPair: err=%v", err)
	}

	// Odd-length hex-character strings are treated as raw key bytes (matching libs/config).
	oddHex := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0"
	oddKEK, err := repository.DeriveKEK(sharedcfg.EncryptionConfig{
		KEK:           sharedcfg.NewSecret(oddHex),
		AEADAlgorithm: sharedcfg.AEADAlgorithmAES256GCM,
	})
	if err != nil || oddKEK == nil {
		t.Fatalf("DeriveKEK(odd hex) unexpected error: %v", err)
	}
	wantOddKEK, err := crypto.DeriveKEKPair([]byte(oddHex))
	if err != nil {
		t.Fatalf("DeriveKEKPair(odd hex) unexpected error: %v", err)
	}
	wrappedOdd, err := crypto.WrapDEK(wantOddKEK.PublicKey(), sampleDEK, []byte("test-odd-parity"))
	if err != nil {
		t.Fatalf("WrapDEK(odd hex) unexpected error: %v", err)
	}
	unwrappedOdd, err := crypto.UnwrapDEK(oddKEK, wrappedOdd, []byte("test-odd-parity"))
	if err != nil || string(unwrappedOdd) != string(sampleDEK) {
		t.Fatalf("DeriveKEK(odd hex) did not treat odd-length hex as raw bytes: err=%v", err)
	}

	pgCases := []struct {
		pgErr   *pgconn.PgError
		wantErr error
	}{
		{pgErr: &pgconn.PgError{Code: "23505", ConstraintName: "users_email_bidx_key"}, wantErr: domain.ErrConflict},
		{pgErr: &pgconn.PgError{Code: "40001", Message: "could not serialize access due to read/write dependencies"}, wantErr: domain.ErrConflict},
		{pgErr: &pgconn.PgError{Code: "23514", Message: "SYSTEM_ADMIN role cannot transition"}, wantErr: domain.ErrSystemAdminRoleImmutable},
		{pgErr: &pgconn.PgError{Code: "23514", Message: "user is permanently erased (DELETED)"}, wantErr: domain.ErrUserDeletedImmutable},
		{pgErr: &pgconn.PgError{Code: "23514", Message: "key is permanently SHREDDED"}, wantErr: domain.ErrUserKeyShredded},
		{pgErr: &pgconn.PgError{Code: "23514", Message: "user_admin.system_state bootstrap seal"}, wantErr: domain.ErrBootstrapAlreadySealed},
		{pgErr: &pgconn.PgError{Code: "23503", ConstraintName: "fk_user"}, wantErr: domain.ErrFailedPrecondition},
		{pgErr: &pgconn.PgError{Code: "42501", Message: "permission denied"}, wantErr: domain.ErrPermissionDenied},
	}

	for _, tc := range pgCases {
		got := repository.MapPGError(tc.pgErr)
		if !errors.Is(got, tc.wantErr) {
			t.Fatalf("MapPGError(%+v) = %v, want %v", tc.pgErr, got, tc.wantErr)
		}
	}
}

func TestSanitizeAuditEntryRejectsPIIAcrossAllFields(t *testing.T) {
	t.Parallel()

	userID, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}
	corrID, err := uuid.NewCorrelationID()
	if err != nil {
		t.Fatalf("NewCorrelationID: %v", err)
	}
	consentID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("NewV7: %v", err)
	}

	validCases := []domain.AuditEntry{
		{
			ActorUserID:    &userID,
			Action:         "USER_CONSENT_UPDATED",
			TargetType:     "user_consent",
			TargetID:       &consentID,
			CorrelationID:  corrID,
			ServiceVersion: "0.1.0",
			NewState:       map[string]any{"purpose": "OPTIONAL_COMMUNITY_DISPLAY", "granted": false},
			Metadata:       map[string]any{"policy_version": "2026.12-v1", "policy_sha384": strings.Repeat("a", 96), "source": "ACCOUNT_PRIVACY_UI"},
		},
		{
			ActorUserID:    &userID,
			Action:         "USER_EMAIL_RECTIFIED",
			TargetType:     "user",
			CorrelationID:  corrID,
			ServiceVersion: "0.1.0",
			Metadata:       map[string]any{"email_changed": true, "display_name_changed": false, "bidx_key_version": uint16(1)},
		},
		{
			ActorUserID:    &userID,
			Action:         "USER_GDPR_EXPORT_GENERATED",
			TargetType:     "gdpr_request",
			CorrelationID:  corrID,
			ServiceVersion: "0.1.0",
			NewState:       map[string]any{"request_type": "ACCESS_EXPORT", "status": "COMPLETED"},
			Metadata:       map[string]any{"export_format": "JSON_V1", "export_sha384": strings.Repeat("b", 96), "export_size_bytes": 4096},
		},
	}
	for _, entry := range validCases {
		if err := repository.SanitizeAuditEntry(entry); err != nil {
			t.Fatalf("SanitizeAuditEntry(%s) unexpected error: %v", entry.Action, err)
		}
	}

	invalidCases := []struct {
		name  string
		entry domain.AuditEntry
	}{
		{
			name: "email_in_action",
			entry: domain.AuditEntry{
				Action:        "USER_alice@example.org",
				TargetType:    "user",
				CorrelationID: corrID,
			},
		},
		{
			name: "free_text_in_target_type",
			entry: domain.AuditEntry{
				Action:        "USER_EMAIL_RECTIFIED",
				TargetType:    "Alice Wonder",
				CorrelationID: corrID,
			},
		},
		{
			name: "ip_in_service_version",
			entry: domain.AuditEntry{
				Action:         "USER_EMAIL_RECTIFIED",
				TargetType:     "user",
				CorrelationID:  corrID,
				ServiceVersion: "198.51.100.1",
			},
		},
		{
			name: "free_text_statement_in_reason_code",
			entry: domain.AuditEntry{
				Action:        "USER_GDPR_EXPORT_GENERATED",
				TargetType:    "gdpr_request",
				CorrelationID: corrID,
				Metadata:      map[string]any{"reason_code": "Please export my account data"},
			},
		},
		{
			name: "display_name_space_smuggled_in_grounds_code",
			entry: domain.AuditEntry{
				Action:        "USER_CONSENT_UPDATED",
				TargetType:    "user_consent",
				CorrelationID: corrID,
				Metadata:      map[string]any{"grounds_code": "Clara Chronicler"},
			},
		},
		{
			name: "blind_index_key_blocked",
			entry: domain.AuditEntry{
				Action:        "USER_EMAIL_RECTIFIED",
				TargetType:    "user",
				CorrelationID: corrID,
				Metadata:      map[string]any{"email_bidx": "deadbeef"},
			},
		},
		{
			name: "otpauth_key_blocked",
			entry: domain.AuditEntry{
				Action:        "MFA_TOTP_ENROLLMENT_STARTED",
				TargetType:    "mfa_credential",
				CorrelationID: corrID,
				Metadata:      map[string]any{"otpauth_uri": "otpauth://totp/x"},
			},
		},
		{
			name: "nested_bcrypt_hash_blocked",
			entry: domain.AuditEntry{
				Action:        "USER_EMAIL_RECTIFIED",
				TargetType:    "user",
				CorrelationID: corrID,
				OldState:      map[string]any{"reason_code": "$2b$12$syntheticbcryptfixturehash"},
			},
		},
		{
			name: "ipv6_prefix_in_new_state_blocked",
			entry: domain.AuditEntry{
				Action:        "USER_SESSION_STARTED",
				TargetType:    "session",
				CorrelationID: corrID,
				NewState:      map[string]any{"source": "2001:db8::/48"},
			},
		},
	}

	for _, tc := range invalidCases {
		err := repository.SanitizeAuditEntry(tc.entry)
		if !errors.Is(err, domain.ErrAuditPIIDetected) {
			t.Fatalf("case %s: SanitizeAuditEntry() error = %v, want ErrAuditPIIDetected", tc.name, err)
		}
	}
}
