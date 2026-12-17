// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

// Actor identifies the authenticated caller verified by the edge gateway or
// internal caller context.
type Actor struct {
	// UserID is the authenticated user's RFC 9562 UUIDv7.
	UserID uuid.UserID

	// SessionID is the active session UUIDv7 when operating within a session.
	SessionID uuid.UUID

	// CorrelationID links gRPC, audit, and NATS JetStream traces.
	CorrelationID uuid.CorrelationID

	// Role is the caller's role claim (always re-verified against live DB state).
	Role domain.Role

	// MFAVerifiedAt records the latest MFA verification timestamp for step-up checks.
	MFAVerifiedAt *time.Time

	// MFAVerified reports whether the active session completed MFA verification.
	MFAVerified bool

	// BootstrapOnboardingOnly reflects the wire ActorContext onboarding claim.
	BootstrapOnboardingOnly bool
}

// AuthTokens holds newly minted access JWT and rotating opaque refresh token
// credentials returned by authentication and onboarding graduation flows.
type AuthTokens struct {
	// AccessToken is the short-lived ML-DSA-65 (or transitional EdDSA) JWT.
	AccessToken string

	// AccessTokenExpiresAt is the UTC expiration timestamp of AccessToken.
	AccessTokenExpiresAt time.Time

	// RefreshToken is the newly generated >= 256-bit crypto/rand opaque refresh token.
	RefreshToken string

	// RefreshTokenExpiresAt is the UTC expiration timestamp of RefreshToken.
	RefreshTokenExpiresAt time.Time

	// SessionID is the newly created or rotated session UUIDv7.
	SessionID uuid.UUID

	// Scope is the active authorization scope of this session.
	Scope domain.SessionScope
}

// UserStore is the narrow consumer-side persistence interface for
// user_admin.users required by [AuthService] and [UserService].
type UserStore interface {
	// CreateUser inserts a new encrypted user record inside db.
	CreateUser(ctx context.Context, db repository.DBTX, user repository.StoredUser) error

	// GetUserByID fetches a user row by UUIDv7 identifier.
	GetUserByID(ctx context.Context, db repository.DBTX, userID uuid.UserID) (repository.StoredUser, error)

	// GetUserByIDForUpdate fetches and locks a user row inside a transaction.
	GetUserByIDForUpdate(ctx context.Context, db repository.DBTX, userID uuid.UserID) (repository.StoredUser, error)

	// GetUserByEmailBlindIndexes looks up a user matching any of the supplied email blind-index digests.
	GetUserByEmailBlindIndexes(ctx context.Context, db repository.DBTX, digests [][]byte) (repository.StoredUser, error)

	// RecordFailedLogin atomically updates failed login count, lockout deadline, and status.
	RecordFailedLogin(ctx context.Context, db repository.DBTX, userID uuid.UserID, nextAttempts int16, lockedUntil *time.Time, nextStatus domain.AccountStatus, now time.Time) (repository.UserAuthTransition, error)

	// ResetLoginFailuresAndRehash clears lockout state and optionally upgrades password_hash_enc.
	ResetLoginFailuresAndRehash(ctx context.Context, db repository.DBTX, userID uuid.UserID, newPasswordHashEnc []byte, restoreActive bool, now time.Time) error

	// ActivateVerifiedUser transitions PENDING_VERIFICATION -> ACTIVE and stamps email_verified_at.
	ActivateVerifiedUser(ctx context.Context, db repository.DBTX, userID uuid.UserID, verifiedAt time.Time) (repository.UserAuthTransition, error)

	// UpdatePassword replaces password_hash_enc and clears must_change_password (and optionally lockout).
	UpdatePassword(ctx context.Context, db repository.DBTX, userID uuid.UserID, newPasswordHashEnc []byte, clearLockout bool, now time.Time) (repository.UserAuthTransition, error)

	// UpdateDisplayName replaces display_name_enc on a non-deleted user.
	UpdateDisplayName(ctx context.Context, db repository.DBTX, userID uuid.UserID, displayNameEnc []byte, now time.Time) (time.Time, error)

	// SetMFAEnabled updates mfa_enabled on user_admin.users.
	SetMFAEnabled(ctx context.Context, db repository.DBTX, userID uuid.UserID, enabled bool, now time.Time) (repository.UserAuthTransition, error)

	// UpdateUserEmail atomically replaces email_enc, email_bidx, bidx_key_version, and email_verified_at using PostgreSQL 19 RETURNING OLD, NEW.
	UpdateUserEmail(ctx context.Context, db repository.DBTX, userID uuid.UserID, emailEnc, emailBidx []byte, bidxKeyVersion uint16, verifiedAt, now time.Time) (repository.UserAuthTransition, error)
}

// UserErasureKeyTxStore provides transactional read/write access to
// user_admin.user_erasure_keys inside a caller's database transaction.
type UserErasureKeyTxStore interface {
	// Create inserts a new ACTIVE per-user erasure key record inside db.
	Create(ctx context.Context, db repository.DBTX, record uacrypto.UserErasureKeyRecord) error

	// Get fetches the per-user erasure key record for userID inside db.
	Get(ctx context.Context, db repository.DBTX, userID uuid.UserID) (uacrypto.UserErasureKeyRecord, error)

	// Shred irreversibly destroys userID's wrapped per-user PII DEK inside db
	// (setting key_status = 'SHREDDED' and wrapped_user_dek = NULL per ADR-0025).
	Shred(ctx context.Context, db repository.DBTX, userID uuid.UserID, shreddedAt time.Time) error
}

// ConsentStore persists append-only GDPR Art. 7/8 consent and attestation records.
type ConsentStore interface {
	// AppendConsents inserts one or more immutable rows into user_admin.user_consents.
	AppendConsents(ctx context.Context, db repository.DBTX, entries []domain.UserConsent) error

	// ListConsentsByUser lists consent rows recorded for userID ordered chronologically.
	ListConsentsByUser(ctx context.Context, db repository.DBTX, userID uuid.UserID) ([]domain.UserConsent, error)

	// ListConsentsNewestFirst lists consent rows recorded for userID ordered newest first.
	ListConsentsNewestFirst(ctx context.Context, db repository.DBTX, userID uuid.UserID) ([]domain.UserConsent, error)
}

// EmailChangeTokenStore manages single-use encrypted GDPR Art. 16 email
// change tokens in user_admin.email_change_tokens (ADR-0024, ADR-0025).
type EmailChangeTokenStore interface {
	// CreateEmailChangeToken inserts an encrypted pending email change token.
	CreateEmailChangeToken(ctx context.Context, db repository.DBTX, rec repository.EmailChangeTokenRecord) error

	// InvalidateUnusedEmailChangeTokens marks prior unused email change tokens for userID consumed.
	InvalidateUnusedEmailChangeTokens(ctx context.Context, db repository.DBTX, userID uuid.UserID, now time.Time) error

	// ConsumeEmailChangeTokenForUser atomically consumes an unused, unexpired token strictly owned by userID.
	ConsumeEmailChangeTokenForUser(ctx context.Context, db repository.DBTX, userID uuid.UserID, tokenHash []byte, now time.Time) (repository.EmailChangeTokenRecord, error)
}

// EmailChangeNotifier is an optional consumer-side out-of-band delivery hook
// for verified GDPR Art. 16 email rectification requests (never logged and
// never returned in gRPC responses; ADR-0025).
type EmailChangeNotifier interface {
	// DispatchEmailChangeVerification delivers the single-use confirmation token to newEmail.
	DispatchEmailChangeVerification(ctx context.Context, userID uuid.UserID, newEmail, token string, expiresAt time.Time) error

	// DispatchEmailChangeSecurityNotice delivers a security alert to existingEmail when an email change is initiated.
	DispatchEmailChangeSecurityNotice(ctx context.Context, userID uuid.UserID, existingEmail string, expiresAt time.Time) error
}

// AuthTokenStore manages single-use SHA-384-hashed email verification and
// password reset tokens.
type AuthTokenStore interface {
	// CreateEmailVerificationToken stores a hashed verification token.
	CreateEmailVerificationToken(ctx context.Context, db repository.DBTX, rec repository.AuthTokenRecord) error

	// ConsumeEmailVerificationToken atomically consumes an unused, unexpired verification token.
	ConsumeEmailVerificationToken(ctx context.Context, db repository.DBTX, tokenHash []byte, now time.Time) (repository.AuthTokenRecord, error)

	// CreatePasswordResetToken stores a hashed password reset token.
	CreatePasswordResetToken(ctx context.Context, db repository.DBTX, rec repository.AuthTokenRecord) error

	// InvalidateUnusedPasswordResetTokens invalidates prior unused reset tokens for userID.
	InvalidateUnusedPasswordResetTokens(ctx context.Context, db repository.DBTX, userID uuid.UserID, now time.Time) error

	// GetValidPasswordResetToken retrieves an unused, unexpired reset token read-only.
	GetValidPasswordResetToken(ctx context.Context, db repository.DBTX, tokenHash []byte, now time.Time) (repository.AuthTokenRecord, error)

	// ConsumePasswordResetToken atomically consumes tokenID if still unused and unexpired.
	ConsumePasswordResetToken(ctx context.Context, db repository.DBTX, tokenID uuid.UUID, now time.Time) error
}

// SessionStore manages rotating refresh sessions and Eco Modus two-state active
// presence counts in user_admin.sessions.
type SessionStore interface {
	// CreateSession inserts a new session row.
	CreateSession(ctx context.Context, db repository.DBTX, sess repository.StoredSession) error

	// GetSessionByID retrieves a session by UUIDv7.
	GetSessionByID(ctx context.Context, db repository.DBTX, sessionID uuid.UUID) (repository.StoredSession, error)

	// GetSessionByRefreshHash retrieves a session (including revoked rows) by 48-byte SHA-384 refresh hash.
	GetSessionByRefreshHash(ctx context.Context, db repository.DBTX, refreshHash []byte) (repository.StoredSession, error)

	// MarkSessionRotated atomically marks an active session rotated; returns false on concurrent reuse.
	MarkSessionRotated(ctx context.Context, db repository.DBTX, sessionID uuid.UUID, rotatedAt time.Time) (bool, error)

	// RevokeSessionFamily revokes all active sessions sharing tokenFamilyID.
	RevokeSessionFamily(ctx context.Context, db repository.DBTX, tokenFamilyID uuid.UUID, reason string, revokedAt time.Time) ([]repository.RevokedSessionSummary, error)

	// RevokeSessionByID revokes a single active session owned by userID.
	RevokeSessionByID(ctx context.Context, db repository.DBTX, sessionID uuid.UUID, userID uuid.UserID, reason string, revokedAt time.Time) (repository.RevokedSessionSummary, bool, error)

	// RevokeAllUserSessions revokes all active sessions belonging to userID.
	RevokeAllUserSessions(ctx context.Context, db repository.DBTX, userID uuid.UserID, reason string, revokedAt time.Time) ([]repository.RevokedSessionSummary, error)

	// UpgradeOnboardingSession upgrades an active BOOTSTRAP_ONBOARDING_ONLY session to FULL.
	UpgradeOnboardingSession(ctx context.Context, db repository.DBTX, sessionID uuid.UUID, userID uuid.UserID, mfaVerifiedAt *time.Time, now time.Time) (bool, error)

	// StampSessionMFAVerified updates mfa_verified_at and last_presence_at on an active session.
	StampSessionMFAVerified(ctx context.Context, db repository.DBTX, sessionID uuid.UUID, userID uuid.UserID, mfaVerifiedAt time.Time) error

	// CountActivePresenceByRole returns active FULL session count for ACTIVE users of role within presenceCutoff.
	CountActivePresenceByRole(ctx context.Context, db repository.DBTX, role domain.Role, presenceCutoff, now time.Time) (int64, error)
}

// MFAStore manages encrypted TOTP/WebAuthn factors and single-use backup codes.
type MFAStore interface {
	// DeletePendingTOTPCredentials clears unconfirmed TOTP enrollments for userID.
	DeletePendingTOTPCredentials(ctx context.Context, db repository.DBTX, userID uuid.UserID) error

	// CreateMFACredential inserts a TOTP or WebAuthn credential row.
	CreateMFACredential(ctx context.Context, db repository.DBTX, cred repository.StoredMFACredential) error

	// GetMFACredentialByID retrieves a credential owned by userID.
	GetMFACredentialByID(ctx context.Context, db repository.DBTX, credID uuid.UUID, userID uuid.UserID) (repository.StoredMFACredential, error)

	// ListVerifiedMFACredentials lists all confirmed MFA credentials for userID.
	ListVerifiedMFACredentials(ctx context.Context, db repository.DBTX, userID uuid.UserID) ([]repository.StoredMFACredential, error)

	// ConfirmTOTPCredential atomically confirms a pending TOTP credential and records its initial timestep.
	ConfirmTOTPCredential(ctx context.Context, db repository.DBTX, credID uuid.UUID, userID uuid.UserID, timestep int64, verifiedAt time.Time) (bool, error)

	// AdvanceTOTPTimestep atomically advances last_used_timestep if strictly greater than prior step.
	AdvanceTOTPTimestep(ctx context.Context, db repository.DBTX, credID uuid.UUID, userID uuid.UserID, timestep int64) (bool, error)

	// AdvanceWebAuthnSignCount atomically advances WebAuthn sign_count.
	AdvanceWebAuthnSignCount(ctx context.Context, db repository.DBTX, credID uuid.UUID, userID uuid.UserID, newSignCount uint32) (bool, error)

	// DeleteAllMFACredentials deletes every MFA factor belonging to userID.
	DeleteAllMFACredentials(ctx context.Context, db repository.DBTX, userID uuid.UserID) error

	// ReplaceRecoveryCodes replaces all recovery codes for userID with records.
	ReplaceRecoveryCodes(ctx context.Context, db repository.DBTX, userID uuid.UserID, records []uacrypto.RecoveryCodeRecord) error

	// ListRecoveryCodes lists all recovery code records for userID.
	ListRecoveryCodes(ctx context.Context, db repository.DBTX, userID uuid.UserID) ([]uacrypto.RecoveryCodeRecord, error)

	// BurnRecoveryCode atomically marks a single recovery code used.
	BurnRecoveryCode(ctx context.Context, db repository.DBTX, codeID uuid.UUID, userID uuid.UserID, usedAt time.Time) (bool, error)

	// DeleteAllRecoveryCodes deletes every recovery code belonging to userID.
	DeleteAllRecoveryCodes(ctx context.Context, db repository.DBTX, userID uuid.UserID) error
}

// NotificationDispatcher is an optional consumer-side out-of-band delivery hook
// for single-use verification and password reset tokens (never logged and never
// embedded in gRPC responses).
type NotificationDispatcher interface {
	// DispatchEmailVerification delivers a single-use verification token to email.
	DispatchEmailVerification(ctx context.Context, userID uuid.UserID, email, token string, expiresAt time.Time) error

	// DispatchPasswordReset delivers a single-use password reset token to email.
	DispatchPasswordReset(ctx context.Context, userID uuid.UserID, email, token string, expiresAt time.Time) error
}

// PasswordHasher executes password hashing, constant-time verification,
// unknown-account dummy equalization, and GDPR Art. 17 tombstone sealing.
type PasswordHasher interface {
	// HashPassword hashes and seals password bound to userID.
	HashPassword(ctx context.Context, userID uuid.UserID, password string) ([]byte, error)

	// VerifyPassword verifies password against sealedHash bound to userID.
	VerifyPassword(ctx context.Context, userID uuid.UserID, password string, sealedHash []byte) (uacrypto.PasswordVerifyResult, error)

	// VerifyDummy equalizes latency on unknown or non-active login lookups.
	VerifyDummy(ctx context.Context, candidatePassword string) error

	// SealTombstonePassword produces an unmatchable password_hash_enc tombstone for userID.
	SealTombstonePassword(ctx context.Context, userID uuid.UserID) ([]byte, error)
}

// Compile-time assertions that PostgreSQL repositories and crypto engines satisfy consumer-side ports.
var (
	_ UserStore             = (*repository.UserRepository)(nil)
	_ UserErasureKeyTxStore = (*repository.UserErasureKeyRepository)(nil)
	_ ConsentStore          = (*repository.ConsentRepository)(nil)
	_ AuthTokenStore        = (*repository.AuthTokenRepository)(nil)
	_ EmailChangeTokenStore = (*repository.AuthTokenRepository)(nil)
	_ SessionStore          = (*repository.SessionRepository)(nil)
	_ MFAStore              = (*repository.MFARepository)(nil)
	_ PasswordHasher        = (*uacrypto.PasswordHasher)(nil)
)
