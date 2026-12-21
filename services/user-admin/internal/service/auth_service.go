// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ladrost/princesspink/libs/logging"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

// OptionalConsentSelection captures an explicit unbundled GDPR Art. 6(1)(a)
// consent choice supplied during public SignUp (ADR-0025).
type OptionalConsentSelection struct {
	// Purpose must be OPTIONAL_COMMUNITY_DISPLAY or OPTIONAL_PRODUCT_COMMUNICATIONS.
	Purpose domain.ConsentPurpose

	// Granted records the user's explicit opt-in (defaults to false when omitted).
	Granted bool
}

// RegisterInput carries validated public SignUp parameters for [AuthService.Register].
type RegisterInput struct {
	// OptionalConsents lists optional unbundled Art. 6(1)(a) consent selections (default false).
	OptionalConsents []OptionalConsentSelection

	// Email is the registrant's email address (normalized and encrypted at rest).
	Email string

	// Password is the plaintext password immediately hashed via Argon2id + AEAD.
	Password string

	// DisplayName is the user's chosen display name (validated for zero-violence/zero-nudity).
	DisplayName string

	// Role is the requested registration role. Strictly RolePlayer or RoleScientist;
	// any other value is rejected and audit-logged as REGISTRATION_PRIVILEGE_REJECTED.
	Role domain.Role

	// PrivacyPolicyVersion identifies the acknowledged /privacy revision (GDPR Art. 13/14).
	PrivacyPolicyVersion string

	// PrivacyPolicyContentSHA384 is the 96-char hex SHA-384 digest of the acknowledged /privacy page.
	PrivacyPolicyContentSHA384 string

	// CorrelationID links the registration flow across gRPC, audit, and NATS.
	CorrelationID uuid.CorrelationID

	// RoleTampered indicates that the wire transport received an out-of-range
	// or privileged registration role value (such as GAME_MASTER or SYSTEM_ADMIN).
	RoleTampered bool

	// AgeThresholdAttested confirms the user meets MIN_USER_AGE_YEARS without collecting birthdates (GDPR Art. 8).
	AgeThresholdAttested bool
}

// RegisterOutput holds the sanitized profile returned by [AuthService.Register].
type RegisterOutput struct {
	// User is the newly created sanitized user profile.
	User domain.User

	// EmailVerificationRequired reports whether VerifyEmail is required before Login.
	EmailVerificationRequired bool

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// VerifyEmailInput carries parameters for [AuthService.VerifyEmail].
type VerifyEmailInput struct {
	// VerificationToken is the single-use 256-bit crypto/rand token.
	VerificationToken string

	// CorrelationID links verification logs and audit records.
	CorrelationID uuid.CorrelationID
}

// VerifyEmailOutput holds the activated user identifier and status.
type VerifyEmailOutput struct {
	// UserID is the verified user's UUIDv7.
	UserID uuid.UserID

	// Status is the updated account status (ACTIVE).
	Status domain.AccountStatus

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// LoginInput carries credentials and client metadata for [AuthService.Login].
type LoginInput struct {
	// Email is the login email address.
	Email string

	// Password is the login plaintext password.
	Password string

	// UserAgentHash carries the caller-provided client User-Agent digest bytes.
	UserAgentHash []byte

	// IPPrefix carries the optional anonymized client IP prefix.
	IPPrefix string

	// CorrelationID links login logs, audit entries, and Eco Modus events.
	CorrelationID uuid.CorrelationID
}

// LoginOutput holds either issued session credentials or an MFA challenge.
type LoginOutput struct {
	// User is the authenticated sanitized profile (never populated on error).
	User domain.User

	// MFARequired is true when interactive MFA verification must complete before issuing tokens.
	MFARequired bool

	// MFAChallengeToken is the short-lived opaque challenge token (strictly when MFARequired is true).
	MFAChallengeToken string

	// AvailableMFAMethods lists enrolled verified MFA factors when MFARequired is true.
	AvailableMFAMethods []domain.MFAMethod

	// Tokens holds minted session tokens when MFARequired is false.
	Tokens *AuthTokens

	// PostLoginRedirectPath is the recommended browser landing route after authentication.
	PostLoginRedirectPath string

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// BeginWebAuthnAssertionInput requests a server WebAuthn assertion challenge
// for either a pre-session MFA challenge or an authenticated Tier H step-up.
type BeginWebAuthnAssertionInput struct {
	// MFAChallengeToken identifies a pre-session MFA login challenge (empty for step-up).
	MFAChallengeToken string

	// Actor identifies the authenticated caller for in-session Tier H step-up.
	Actor *Actor

	// CorrelationID links logs and telemetry.
	CorrelationID uuid.CorrelationID
}

// BeginWebAuthnAssertionOutput returns W3C PublicKeyCredentialRequestOptions JSON.
type BeginWebAuthnAssertionOutput struct {
	// OptionsJSON is the W3C PublicKeyCredentialRequestOptions payload.
	OptionsJSON []byte

	// ExpiresAt is the challenge expiration UTC timestamp.
	ExpiresAt time.Time

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// VerifyMFAInput completes either an interactive login MFA challenge or an
// authenticated fresh Tier H MFA step-up (ADR-0010, ADR-0016).
type VerifyMFAInput struct {
	// MFAChallengeToken identifies a pre-session login challenge (empty for in-session step-up).
	MFAChallengeToken string

	// Actor identifies the authenticated caller for in-session Tier H step-up.
	Actor *Actor

	// Method selects TOTP or WEBAUTHN verification.
	Method domain.MFAMethod

	// TOTPCode carries the 6-digit RFC 6238 code or single-use recovery code.
	TOTPCode string

	// UseRecoveryCode indicates TOTPCode is a single-use backup recovery code.
	UseRecoveryCode bool

	// WebAuthnAssertionJSON carries the serialized WebAuthn assertion payload.
	WebAuthnAssertionJSON []byte

	// CorrelationID links logs, audits, and Eco Modus presence events.
	CorrelationID uuid.CorrelationID
}

// VerifyMFAOutput holds MFA-verified tokens and fresh mfa_verified_at timestamp.
type VerifyMFAOutput struct {
	// User is the sanitized user profile.
	User domain.User

	// Tokens holds the freshly minted MFA-verified session credentials.
	Tokens AuthTokens

	// MFAVerifiedAt is the fresh UTC timestamp stamped on the session and JWT mfa_at claim.
	MFAVerifiedAt time.Time

	// PostLoginRedirectPath is the recommended browser landing route.
	PostLoginRedirectPath string

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// RefreshSessionInput carries a rotating opaque refresh token and client metadata.
type RefreshSessionInput struct {
	// RefreshToken is the opaque >= 256-bit refresh cookie value.
	RefreshToken string

	// UserAgentHash carries the caller-provided client User-Agent digest bytes.
	UserAgentHash []byte

	// IPPrefix carries the optional anonymized client IP prefix.
	IPPrefix string

	// CorrelationID links logs and Eco Modus presence events.
	CorrelationID uuid.CorrelationID
}

// RefreshSessionOutput holds the rotated session credentials and current user profile.
type RefreshSessionOutput struct {
	// User is the refreshed sanitized user profile.
	User domain.User

	// Tokens holds the rotated session credentials inside the same token_family_id.
	Tokens AuthTokens

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// LogoutInput carries the authenticated actor and optional refresh token for logout.
type LogoutInput struct {
	// Actor identifies the authenticated caller.
	Actor Actor

	// RefreshToken optionally identifies the refresh cookie being cleared.
	RefreshToken string
}

// LogoutOutput reports when the session was revoked.
type LogoutOutput struct {
	// RevokedAt is the UTC session revocation timestamp.
	RevokedAt time.Time

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// RevokeAllSessionsInput identifies the user revoking all active sessions.
type RevokeAllSessionsInput struct {
	// Actor identifies the authenticated caller.
	Actor Actor
}

// RevokeAllSessionsOutput reports how many active sessions were revoked.
type RevokeAllSessionsOutput struct {
	// RevokedSessionCount is the number of sessions transitioned from active to revoked.
	RevokedSessionCount int32

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// ChangePasswordInput carries current and replacement passwords for rotation.
type ChangePasswordInput struct {
	// Actor identifies the authenticated caller (FULL, BOOTSTRAP_ONBOARDING_ONLY, or PRIVACY_ONLY).
	Actor Actor

	// CurrentPassword is verified before rotation.
	CurrentPassword string

	// NewPassword is the validated replacement password.
	NewPassword string
}

// ChangePasswordOutput reports remaining onboarding requirements after password rotation.
type ChangePasswordOutput struct {
	// MustChangePassword is false after successful password rotation.
	MustChangePassword bool

	// MFAEnrollmentRequired is true when role policy still requires MFA enrollment.
	MFAEnrollmentRequired bool

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// RequestPasswordResetInput carries the email address for anti-enumeration recovery.
type RequestPasswordResetInput struct {
	// Email is the requested recovery email address.
	Email string

	// CorrelationID links audit records.
	CorrelationID uuid.CorrelationID
}

// RequestPasswordResetOutput is the uniform anti-enumeration acknowledgement.
type RequestPasswordResetOutput struct {
	// Accepted is unconditionally true for syntactically valid emails.
	Accepted bool

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// CompletePasswordResetInput carries a single-use reset token and new password.
type CompletePasswordResetInput struct {
	// ResetToken is the single-use >= 256-bit crypto/rand password reset token.
	ResetToken string

	// NewPassword is the validated replacement password.
	NewPassword string

	// CorrelationID links audit and revocation events.
	CorrelationID uuid.CorrelationID
}

// CompletePasswordResetOutput reports when password recovery completed.
type CompletePasswordResetOutput struct {
	// CompletedAt is the UTC completion timestamp.
	CompletedAt time.Time

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// GetJWKSOutput returns active and overlapping JWT verification public keys.
type GetJWKSOutput struct {
	// Keys lists active and transitional verification JWKs.
	Keys []*useradminv1.JsonWebKey

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// AuthServiceDeps bundles the dependencies required to construct [AuthService].
type AuthServiceDeps struct {
	// Config holds validated user-admin runtime settings (auth policy, JWT TTLs, GDPR settings).
	Config svccfg.Config

	// ServiceVersion is the embedded SemVer string stamped on responses and outbox events.
	ServiceVersion string

	// ReadDB is an optional non-transactional DBTX (such as *pgxpool.Pool) used for
	// read-only queries before Argon2id hashing so DB locks are never held across KDFs.
	ReadDB repository.DBTX

	// Transactor coordinates atomic PostgreSQL 19+ transactions.
	Transactor Transactor

	// Users persists encrypted user_admin.users rows.
	Users UserStore

	// ErasureKeys persists per-user quantum-safe DEK rows in user_admin.user_erasure_keys.
	ErasureKeys UserErasureKeyTxStore

	// Consents persists append-only GDPR Art. 7/8 rows in user_admin.user_consents.
	Consents ConsentStore

	// Tokens persists single-use SHA-384-hashed verification and reset tokens.
	Tokens AuthTokenStore

	// Sessions manages rotating refresh sessions and Eco Modus active-role presence.
	Sessions SessionStore

	// MFA manages encrypted TOTP/WebAuthn factors and single-use backup codes.
	MFA MFAStore

	// Audit records zero-PII encrypted governance logs in user_admin.audit_logs.
	Audit AuditWriter

	// Outbox enqueues encrypted USERS_GOVERNANCE events in user_admin.outbox_events.
	Outbox OutboxEnqueuer

	// Passwords executes OWASP Argon2id + ppenc1 AEAD hashing and constant-time verification.
	Passwords PasswordHasher

	// BlindIndex computes 48-byte HMAC-SHA-384 email blind indexes and user-agent hashes.
	BlindIndex *uacrypto.BlindIndexer

	// ErasureKeyManager seals and opens per-user PII columns via ML-KEM-1024-wrapped DEKs.
	ErasureKeyManager *uacrypto.UserErasureKeyManager

	// JWT signs and publishes short-lived ML-DSA-65 (+ transitional EdDSA) access tokens and JWKS.
	JWT *uacrypto.JWTManager

	// TOTP verifies RFC 6238 TOTP codes with replay prevention.
	TOTP *uacrypto.TOTPEngine

	// WebAuthn generates and verifies W3C WebAuthn assertions (optional if nil).
	WebAuthn *uacrypto.WebAuthnEngine

	// RecoveryCodes verifies and burns single-use backup recovery codes.
	RecoveryCodes *uacrypto.RecoveryCodeEngine

	// Challenges stores short-lived pre-session MFA and WebAuthn ceremony challenges.
	// Defaults to [NewMemoryChallengeStore] when nil.
	Challenges ChallengeStore

	// Presence records bounded Eco Modus role-presence Prometheus gauges (optional).
	Presence PresenceRecorder

	// Notifications delivers out-of-band verification and password-reset tokens (optional).
	Notifications NotificationDispatcher

	// Logger emits strictly non-PII structured logs via libs/logging.
	Logger *slog.Logger

	// Now overrides the UTC wall clock for deterministic testing (defaults to time.Now).
	Now func() time.Time
}

// AuthService implements PrincessPink's authentication, registration, MFA,
// rotating refresh-session, password recovery, and Eco Modus two-state presence
// domain use cases (ADR-0010, ADR-0015, ADR-0016, ADR-0017, ADR-0018, ADR-0024,
// ADR-0025).
type AuthService struct {
	cfg           svccfg.Config
	version       string
	readDB        repository.DBTX
	tx            Transactor
	users         UserStore
	erasureKeys   UserErasureKeyTxStore
	consents      ConsentStore
	tokens        AuthTokenStore
	sessions      SessionStore
	mfa           MFAStore
	audit         AuditWriter
	outbox        OutboxEnqueuer
	passwords     PasswordHasher
	bidx          *uacrypto.BlindIndexer
	erasureKeyMgr *uacrypto.UserErasureKeyManager
	jwt           *uacrypto.JWTManager
	totp          *uacrypto.TOTPEngine
	webauthn      *uacrypto.WebAuthnEngine
	recoveryCodes *uacrypto.RecoveryCodeEngine
	challenges    ChallengeStore
	presence      PresenceRecorder
	notifications NotificationDispatcher
	logger        *slog.Logger
	nowFn         func() time.Time
}

// NewAuthService validates dependencies and constructs an [AuthService].
func NewAuthService(deps AuthServiceDeps) (*AuthService, error) {
	if deps.Transactor == nil || deps.Users == nil || deps.ErasureKeys == nil ||
		deps.Consents == nil || deps.Tokens == nil || deps.Sessions == nil ||
		deps.MFA == nil || deps.Audit == nil {
		return nil, fmt.Errorf("%w: AuthService requires core persistence and audit dependencies", domain.ErrInvalidArgument)
	}
	if deps.Passwords == nil || deps.BlindIndex == nil || deps.ErasureKeyManager == nil ||
		deps.JWT == nil || deps.TOTP == nil || deps.RecoveryCodes == nil {
		return nil, fmt.Errorf("%w: AuthService requires cryptography engine dependencies", domain.ErrInvalidArgument)
	}

	challenges, logger, nowFn, version := resolveServiceDefaults(deps.Challenges, deps.Logger, deps.Now, deps.ServiceVersion)

	return &AuthService{
		cfg:           deps.Config,
		version:       version,
		readDB:        deps.ReadDB,
		tx:            deps.Transactor,
		users:         deps.Users,
		erasureKeys:   deps.ErasureKeys,
		consents:      deps.Consents,
		tokens:        deps.Tokens,
		sessions:      deps.Sessions,
		mfa:           deps.MFA,
		audit:         deps.Audit,
		outbox:        deps.Outbox,
		passwords:     deps.Passwords,
		bidx:          deps.BlindIndex,
		erasureKeyMgr: deps.ErasureKeyManager,
		jwt:           deps.JWT,
		totp:          deps.TOTP,
		webauthn:      deps.WebAuthn,
		recoveryCodes: deps.RecoveryCodes,
		challenges:    challenges,
		presence:      deps.Presence,
		notifications: deps.Notifications,
		logger:        logger,
		nowFn:         nowFn,
	}, nil
}

func (s *AuthService) now() time.Time {
	return s.nowFn().UTC()
}

func (s *AuthService) presenceTTL() time.Duration {
	return s.cfg.JWT.AccessTokenTTL + s.cfg.AuthPolicy.SessionPresenceGrace
}

// Register creates a new PLAYER or SCIENTIST account with atomic per-user PII
// DEK provisioning (user_admin.user_erasure_keys), GDPR Art. 7/8 consent and
// age-threshold attestation recording, zero-violence/zero-nudity display_name
// validation, optional email verification token creation, zero-PII audit log,
// and non-PII user.registered outbox event (ADR-0010, ADR-0024, ADR-0025).
func (s *AuthService) Register(ctx context.Context, in RegisterInput) (RegisterOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.CorrelationID)
	now := s.now()

	// 1. Structural public registration role gate (ADR-0010): strictly PLAYER or SCIENTIST.
	if in.RoleTampered || !in.Role.CanRegisterPublicly() {
		reasonCode := "UNSPECIFIED_REGISTRATION_ROLE"
		returnErr := fmt.Errorf("%w: registration_role must be PLAYER or SCIENTIST", domain.ErrInvalidArgument)
		if in.RoleTampered || in.Role != "" {
			reasonCode = "PRIVILEGED_OR_TAMPERED_REGISTRATION_ROLE"
			returnErr = fmt.Errorf("%w: public registration accepts strictly PLAYER or SCIENTIST", domain.ErrRegistrationPrivilegeRejected)
		}
		// Record REGISTRATION_PRIVILEGE_REJECTED in a committed standalone transaction so
		// tampered privilege-escalation attempts remain permanently audited (ADR-0010).
		if auditErr := s.recordStandaloneAudit(ctx, domain.AuditEntry{
			Action:         "REGISTRATION_PRIVILEGE_REJECTED",
			TargetType:     "registration",
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			Metadata: map[string]any{
				"reason_code": reasonCode,
				"error_code":  "REGISTRATION_PRIVILEGE_REJECTED",
			},
		}); auditErr != nil {
			s.logger.ErrorContext(ctx, "failed to persist REGISTRATION_PRIVILEGE_REJECTED audit", slog.String("error", auditErr.Error()))
		}
		return RegisterOutput{}, returnErr
	}

	// 2. Validate email, password, display_name (zero-violence/zero-nudity), and GDPR Art. 7/8 inputs.
	normalizedEmail, err := domain.NormalizeAndValidateEmail(in.Email)
	if err != nil {
		return RegisterOutput{}, err
	}
	if pwErr := domain.ValidatePassword(in.Password); pwErr != nil {
		return RegisterOutput{}, pwErr
	}
	cleanDisplayName, err := domain.ValidateDisplayName(in.DisplayName)
	if err != nil {
		return RegisterOutput{}, err
	}
	policyVersion, policyDigest, err := domain.ValidatePolicyVersionAndDigest(in.PrivacyPolicyVersion, in.PrivacyPolicyContentSHA384)
	if err != nil {
		return RegisterOutput{}, err
	}
	if !in.AgeThresholdAttested {
		return RegisterOutput{}, fmt.Errorf("%w: age_threshold_attested must be true (MIN_USER_AGE_YEARS=%d, GDPR Art. 8)", domain.ErrInvalidArgument, s.cfg.GDPR.MinUserAgeYears)
	}

	// Default all optional Art. 6(1)(a) consents strictly to false (Privacy by Default, Art. 25(2)).
	optGranted := map[domain.ConsentPurpose]bool{
		domain.ConsentPurposeOptionalCommunityDisplay:      false,
		domain.ConsentPurposeOptionalProductCommunications: false,
	}
	seenOptional := make(map[domain.ConsentPurpose]bool, len(in.OptionalConsents))
	for _, sel := range in.OptionalConsents {
		if !sel.Purpose.IsOptionalArt6a() {
			return RegisterOutput{}, fmt.Errorf("%w: optional_consents accepts strictly OPTIONAL_COMMUNITY_DISPLAY or OPTIONAL_PRODUCT_COMMUNICATIONS", domain.ErrInvalidArgument)
		}
		if prev, dup := seenOptional[sel.Purpose]; dup && prev != sel.Granted {
			return RegisterOutput{}, fmt.Errorf("%w: conflicting duplicate optional consent for %s", domain.ErrInvalidArgument, sel.Purpose)
		}
		seenOptional[sel.Purpose] = sel.Granted
		optGranted[sel.Purpose] = sel.Granted
	}

	// 3. Pre-compute blind index, Argon2id hash, and per-user ML-KEM-1024-wrapped DEK outside DB tx.
	emailBidxRes, err := s.bidx.ComputeUserEmail(normalizedEmail)
	if err != nil {
		return RegisterOutput{}, fmt.Errorf("compute email blind index: %w", err)
	}
	lookupCandidateResults, err := s.bidx.LookupUserEmailCandidates(normalizedEmail)
	if err != nil {
		return RegisterOutput{}, fmt.Errorf("compute email blind index lookup candidates: %w", err)
	}
	lookupCandidates := blindIndexDigests(lookupCandidateResults)

	userID, err := uuid.NewUserID()
	if err != nil {
		return RegisterOutput{}, fmt.Errorf("generate user UUIDv7: %w", err)
	}
	ctx = logging.WithUserID(ctx, userID)

	passwordHashEnc, err := s.passwords.HashPassword(ctx, userID, in.Password)
	if err != nil {
		return RegisterOutput{}, fmt.Errorf("hash password: %w", err)
	}
	erasureKeyRec, err := s.erasureKeyMgr.GenerateWrappedUserKey(userID)
	if err != nil {
		return RegisterOutput{}, fmt.Errorf("generate per-user erasure key: %w", err)
	}
	erasureKeyRec.CreatedAt = now

	emailEnc, err := s.erasureKeyMgr.SealUserPIIWithRecord(ctx, erasureKeyRec, uacrypto.PIIColumnUserEmail, userID.UUID(), []byte(normalizedEmail))
	if err != nil {
		return RegisterOutput{}, fmt.Errorf("seal users.email_enc: %w", err)
	}
	displayNameEnc, err := s.erasureKeyMgr.SealUserPIIWithRecord(ctx, erasureKeyRec, uacrypto.PIIColumnUserDisplayName, userID.UUID(), []byte(cleanDisplayName))
	if err != nil {
		return RegisterOutput{}, fmt.Errorf("seal users.display_name_enc: %w", err)
	}

	initialStatus := domain.AccountStatusActive
	var emailVerifiedAt *time.Time
	var verificationToken uacrypto.OpaqueToken
	var verificationExpiresAt time.Time
	if s.cfg.AuthPolicy.RequireEmailVerification {
		initialStatus = domain.AccountStatusPendingVerification
		verificationToken, err = uacrypto.GenerateOpaqueToken(uacrypto.TokenKindEmailVerification)
		if err != nil {
			return RegisterOutput{}, fmt.Errorf("generate email verification token: %w", err)
		}
		verificationExpiresAt = now.Add(s.cfg.AuthPolicy.EmailVerificationTTL)
	} else {
		verifiedTS := now
		emailVerifiedAt = &verifiedTS
	}

	consents := []domain.UserConsent{
		{
			UserID:              userID,
			Purpose:             domain.ConsentPurposePrivacyNoticeAcknowledged,
			Granted:             true,
			PolicyVersion:       policyVersion,
			PolicyContentSHA384: policyDigest,
			Source:              domain.ConsentSourceSignUp,
			RecordedAt:          now,
		},
		{
			UserID:              userID,
			Purpose:             domain.ConsentPurposeAgeThresholdAttested,
			Granted:             true,
			PolicyVersion:       policyVersion,
			PolicyContentSHA384: policyDigest,
			Source:              domain.ConsentSourceSignUp,
			RecordedAt:          now,
		},
		{
			UserID:              userID,
			Purpose:             domain.ConsentPurposeOptionalCommunityDisplay,
			Granted:             optGranted[domain.ConsentPurposeOptionalCommunityDisplay],
			PolicyVersion:       policyVersion,
			PolicyContentSHA384: policyDigest,
			Source:              domain.ConsentSourceSignUp,
			RecordedAt:          now,
		},
		{
			UserID:              userID,
			Purpose:             domain.ConsentPurposeOptionalProductCommunications,
			Granted:             optGranted[domain.ConsentPurposeOptionalProductCommunications],
			PolicyVersion:       policyVersion,
			PolicyContentSHA384: policyDigest,
			Source:              domain.ConsentSourceSignUp,
			RecordedAt:          now,
		},
	}

	if emailBidxRes.KeyVersion > math.MaxInt16 {
		return RegisterOutput{}, fmt.Errorf("blind-index key version %d exceeds SMALLINT bounds", emailBidxRes.KeyVersion)
	}
	storedUser := repository.StoredUser{
		ID:              userID,
		EmailEnc:        emailEnc,
		EmailBidx:       emailBidxRes.Digest[:],
		BidxKeyVersion:  int16(emailBidxRes.KeyVersion),
		DisplayNameEnc:  displayNameEnc,
		Role:            in.Role,
		Status:          initialStatus,
		PasswordHashEnc: passwordHashEnc,
		EmailVerifiedAt: emailVerifiedAt,
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	// 4. Commit user, per-user erasure key, consents, verification token, zero-PII audit, and user.registered atomically.
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		// Reject duplicate emails across all active and historical blind-index key versions (including BANNED accounts).
		if _, lookupErr := s.users.GetUserByEmailBlindIndexes(txCtx, tx, lookupCandidates); lookupErr == nil {
			return fmt.Errorf("%w: an account with this email already exists", domain.ErrConflict)
		} else if !errors.Is(lookupErr, domain.ErrNotFound) {
			return fmt.Errorf("check duplicate email: %w", lookupErr)
		}

		if createErr := s.users.CreateUser(txCtx, tx, storedUser); createErr != nil {
			return createErr
		}
		if createErr := s.erasureKeys.Create(txCtx, tx, erasureKeyRec); createErr != nil {
			return createErr
		}
		if consErr := s.consents.AppendConsents(txCtx, tx, consents); consErr != nil {
			return consErr
		}
		if s.cfg.AuthPolicy.RequireEmailVerification {
			if tokErr := s.tokens.CreateEmailVerificationToken(txCtx, tx, repository.AuthTokenRecord{
				UserID:    userID,
				TokenHash: verificationToken.DigestBytes(),
				ExpiresAt: verificationExpiresAt,
				CreatedAt: now,
			}); tokErr != nil {
				return tokErr
			}
		}

		targetUUID := userID.UUID()
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &userID,
			ActorRole:      &in.Role,
			Action:         "USER_REGISTERED",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			NewState: map[string]any{
				"role":                 string(in.Role),
				"status":               string(initialStatus),
				"mfa_enabled":          false,
				"must_change_password": false,
			},
			Metadata: map[string]any{
				"policy_version":       policyVersion,
				"policy_sha384":        policyDigest,
				"verification_enabled": s.cfg.AuthPolicy.RequireEmailVerification,
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserRegistered, s.version, corrID, now, &useradminv1.UserRegisteredEvent{
			UserId: &commonv1.Uuid{Value: userID.String()},
			Role:   domainRoleToProto(in.Role),
			Status: domainStatusToProto(initialStatus),
		})
	})
	if err != nil {
		return RegisterOutput{}, err
	}

	if s.cfg.AuthPolicy.RequireEmailVerification && s.notifications != nil {
		if dispErr := s.notifications.DispatchEmailVerification(ctx, userID, normalizedEmail, verificationToken.Plaintext, verificationExpiresAt); dispErr != nil {
			s.logger.WarnContext(ctx, "failed to dispatch email verification notification", slog.String("error", dispErr.Error()))
		}
	}

	s.logger.InfoContext(ctx, "registered user account", slog.String("role", string(in.Role)), slog.String("status", string(initialStatus)))

	return RegisterOutput{
		User: domain.User{
			ID:              userID,
			Email:           normalizedEmail,
			DisplayName:     cleanDisplayName,
			Role:            in.Role,
			Status:          initialStatus,
			EmailVerifiedAt: emailVerifiedAt,
			CreatedAt:       now,
			UpdatedAt:       now,
		},
		EmailVerificationRequired: s.cfg.AuthPolicy.RequireEmailVerification,
		ServiceVersion:            s.version,
	}, nil
}

// VerifyEmail consumes a single-use 256-bit email verification token, activates
// the pending account (rejecting BANNED/DELETED accounts unconditionally), and
// appends a zero-PII audit entry (ADR-0010).
func (s *AuthService) VerifyEmail(ctx context.Context, in VerifyEmailInput) (VerifyEmailOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.CorrelationID)
	now := s.now()

	digest, err := uacrypto.HashOpaqueToken(in.VerificationToken)
	if err != nil {
		return VerifyEmailOutput{}, fmt.Errorf("%w: invalid email verification token", domain.ErrUnauthenticated)
	}

	var (
		verifiedUserID uuid.UserID
		newStatus      domain.AccountStatus
	)
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		tokenRec, consErr := s.tokens.ConsumeEmailVerificationToken(txCtx, tx, digest[:], now)
		if consErr != nil {
			if errors.Is(consErr, domain.ErrNotFound) {
				return fmt.Errorf("%w: verification token is invalid or expired", domain.ErrUnauthenticated)
			}
			return consErr
		}

		storedUser, loadErr := s.users.GetUserByIDForUpdate(txCtx, tx, tokenRec.UserID)
		if loadErr != nil {
			return fmt.Errorf("%w: verification account unavailable", domain.ErrUnauthenticated)
		}
		if storedUser.Status == domain.AccountStatusBanned ||
			storedUser.Status == domain.AccountStatusDeleted ||
			storedUser.Status == domain.AccountStatusSuspended {
			return fmt.Errorf("%w: account cannot be verified", domain.ErrUnauthenticated)
		}

		tr, actErr := s.users.ActivateVerifiedUser(txCtx, tx, storedUser.ID, now)
		if actErr != nil {
			return fmt.Errorf("%w: account cannot be verified", domain.ErrUnauthenticated)
		}

		verifiedUserID = storedUser.ID
		newStatus = tr.New.Status
		targetUUID := storedUser.ID.UUID()
		role := storedUser.Role
		return recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &storedUser.ID,
			ActorRole:      &role,
			Action:         "AUTH_EMAIL_VERIFIED",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       tr.Old.ToAuditMap(),
			NewState:       tr.New.ToAuditMap(),
		})
	})
	if err != nil {
		return VerifyEmailOutput{}, err
	}

	return VerifyEmailOutput{
		UserID:         verifiedUserID,
		Status:         newStatus,
		ServiceVersion: s.version,
	}, nil
}

// Login authenticates an account using constant-time Argon2id + AEAD verification
// with dummy hashing on unknown, BANNED, DELETED, SUSPENDED, and
// PENDING_VERIFICATION accounts for uniform anti-enumeration parity, enforces
// progressive failed-login lockout, confines RESTRICTED/ERASURE_PENDING users
// strictly to PRIVACY_ONLY scope (zero Eco Modus wake events), confines
// freshly bootstrapped SYSTEM_ADMIN (or MFA-required un-enrolled) users to
// BOOTSTRAP_ONBOARDING_ONLY scope, and emits Eco Modus prewarming or started
// signals strictly for FULL sessions (ADR-0010, ADR-0017, ADR-0018, ADR-0025).
func (s *AuthService) Login(ctx context.Context, in LoginInput) (LoginOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.CorrelationID)
	now := s.now()

	normalizedEmail, err := domain.NormalizeAndValidateEmail(in.Email)
	if err != nil {
		return LoginOutput{}, fmt.Errorf("%w: invalid credentials", domain.ErrUnauthenticated)
	}
	if in.Password == "" || len(in.Password) > uacrypto.MaxPasswordBytes {
		return LoginOutput{}, fmt.Errorf("%w: invalid credentials", domain.ErrUnauthenticated)
	}
	uaHash, err := keyUserAgentHash(s.bidx, in.UserAgentHash)
	if err != nil {
		return LoginOutput{}, err
	}
	normalizedIP, err := domain.NormalizeAndValidateIPPrefix(in.IPPrefix)
	if err != nil {
		return LoginOutput{}, err
	}

	candidateResults, err := s.bidx.LookupUserEmailCandidates(normalizedEmail)
	if err != nil {
		return LoginOutput{}, fmt.Errorf("compute email blind index candidates: %w", err)
	}

	storedUser, lookupErr := s.users.GetUserByEmailBlindIndexes(ctx, s.readDB, blindIndexDigests(candidateResults))
	if lookupErr != nil {
		if errors.Is(lookupErr, domain.ErrNotFound) {
			// Equalize response timing to prevent email enumeration (ADR-0010 §3).
			if dummyErr := s.passwords.VerifyDummy(ctx, in.Password); dummyErr != nil && ctx.Err() != nil {
				return LoginOutput{}, ctx.Err()
			}
			return LoginOutput{}, fmt.Errorf("%w: invalid email or password", domain.ErrUnauthenticated)
		}
		return LoginOutput{}, fmt.Errorf("lookup user by email_bidx: %w", lookupErr)
	}

	ctx = logging.WithUserID(ctx, storedUser.ID)

	// Unconditionally reject BANNED, DELETED, SUSPENDED, and PENDING_VERIFICATION
	// with uniform anti-enumeration timing and response (ADR-0010, ADR-0025).
	switch storedUser.Status {
	case domain.AccountStatusBanned, domain.AccountStatusDeleted, domain.AccountStatusSuspended, domain.AccountStatusPendingVerification:
		if dummyErr := s.passwords.VerifyDummy(ctx, in.Password); dummyErr != nil && ctx.Err() != nil {
			return LoginOutput{}, ctx.Err()
		}
		targetUUID := storedUser.ID.UUID()
		role := storedUser.Role
		if auditErr := s.recordStandaloneAudit(ctx, domain.AuditEntry{
			ActorUserID:    &storedUser.ID,
			ActorRole:      &role,
			Action:         "AUTH_LOGIN_REJECTED",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			Metadata: map[string]any{
				"status":      string(storedUser.Status),
				"reason_code": "ACCOUNT_STATUS_BLOCKED",
			},
		}); auditErr != nil {
			s.logger.WarnContext(ctx, "failed to record rejected login audit", slog.String("error", auditErr.Error()))
		}
		return LoginOutput{}, fmt.Errorf("%w: invalid email or password", domain.ErrUnauthenticated)
	}

	// Enforce active progressive lockout before allowing credential verification.
	if storedUser.LockedUntil != nil && storedUser.LockedUntil.After(now) {
		return LoginOutput{}, fmt.Errorf("%w: account temporarily locked", domain.ErrAccountLocked)
	}

	// Verify Argon2id password outside DB transaction so KDF latency never holds locks.
	verifyRes, err := s.passwords.VerifyPassword(ctx, storedUser.ID, in.Password, storedUser.PasswordHashEnc)
	if err != nil {
		return LoginOutput{}, fmt.Errorf("verify password: %w", err)
	}
	if !verifyRes.Matched {
		return LoginOutput{}, s.handleFailedLogin(ctx, storedUser, corrID, now)
	}

	// Transparent Argon2id parameter / DEK rehash when older stored hash matched.
	var rehashedEnc []byte
	if verifyRes.NeedsRehash {
		rehashedEnc, err = s.passwords.HashPassword(ctx, storedUser.ID, in.Password)
		if err != nil {
			s.logger.WarnContext(ctx, "transparent password rehash failed", slog.String("error", err.Error()))
		}
	}

	// Determine target session scope strictly from live account status, role, and onboarding state.
	effectiveStatus := storedUser.Status
	if effectiveStatus == domain.AccountStatusLocked {
		effectiveStatus = domain.AccountStatusActive
	}
	targetScope := s.resolveLoginScope(storedUser.Role, effectiveStatus, storedUser.MustChangePassword, storedUser.MFAEnabled)

	// Check verified MFA factors if user has MFA enabled.
	var availableMethods []domain.MFAMethod
	if storedUser.MFAEnabled {
		creds, listErr := s.mfa.ListVerifiedMFACredentials(ctx, s.readDB, storedUser.ID)
		if listErr != nil {
			return LoginOutput{}, fmt.Errorf("list verified MFA credentials: %w", listErr)
		}
		availableMethods = collectAvailableMFAMethods(creds)
	}

	// Branch A: Interactive MFA challenge required.
	if storedUser.MFAEnabled && len(availableMethods) > 0 {
		challengeTok, tokErr := uacrypto.GenerateOpaqueToken(uacrypto.TokenKindMFAChallenge)
		if tokErr != nil {
			return LoginOutput{}, fmt.Errorf("generate MFA challenge token: %w", tokErr)
		}
		challengeExpiresAt := now.Add(s.cfg.AuthPolicy.MFAChallengeTTL)
		prewarmExpiresAt := now.Add(s.cfg.AuthPolicy.PrewarmTTL)

		var profile domain.User
		err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
			var prepErr error
			profile, prepErr = s.prepareAuthenticatedProfileTx(txCtx, tx, &storedUser, rehashedEnc, effectiveStatus, now)
			if prepErr != nil {
				return prepErr
			}

			// Emit Eco Modus prewarming strictly for FULL scope non-admin sessions (ADR-0018).
			if shouldPrewarmEcoRole(storedUser.Role, targetScope) {
				if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserSessionPrewarming, s.version, corrID, now, &useradminv1.UserSessionPrewarmingEvent{
					Role:             domainRoleToProto(storedUser.Role),
					PrewarmExpiresAt: timestamppb.New(prewarmExpiresAt),
				}); enqErr != nil {
					return enqErr
				}
			}
			return nil
		})
		if err != nil {
			return LoginOutput{}, err
		}

		if putErr := s.challenges.PutMFAChallenge(ctx, PendingMFAChallenge{
			TokenDigest:   challengeTok.Digest,
			UserID:        storedUser.ID,
			Role:          storedUser.Role,
			TargetScope:   targetScope,
			UserAgentHash: uaHash,
			IPPrefix:      normalizedIP,
			ExpiresAt:     challengeExpiresAt,
		}); putErr != nil {
			return LoginOutput{}, fmt.Errorf("store MFA challenge: %w", putErr)
		}

		return LoginOutput{
			User:                  profile,
			MFARequired:           true,
			MFAChallengeToken:     challengeTok.Plaintext,
			AvailableMFAMethods:   availableMethods,
			PostLoginRedirectPath: domain.PostLoginRedirectPath(storedUser.Role, targetScope),
			ServiceVersion:        s.version,
		}, nil
	}

	// Branch B: Direct session creation (FULL, BOOTSTRAP_ONBOARDING_ONLY, or PRIVACY_ONLY).
	var (
		profile     domain.User
		tokens      AuthTokens
		activeCount int64
	)
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		var prepErr error
		profile, prepErr = s.prepareAuthenticatedProfileTx(txCtx, tx, &storedUser, rehashedEnc, effectiveStatus, now)
		if prepErr != nil {
			return prepErr
		}

		tokens, activeCount, err = s.createSessionTx(txCtx, tx, storedUser, uuid.Nil, targetScope, nil, uaHash, normalizedIP, corrID, now)
		if err != nil {
			return err
		}

		targetUUID := storedUser.ID.UUID()
		role := storedUser.Role
		return recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &storedUser.ID,
			ActorRole:      &role,
			Action:         "AUTH_LOGIN_SUCCEEDED",
			TargetType:     "session",
			TargetID:       &tokens.SessionID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			Metadata: map[string]any{
				"user_id":       targetUUID.String(),
				"role":          string(storedUser.Role),
				"session_scope": string(targetScope),
				"mfa_enabled":   false,
			},
		})
	})
	if err != nil {
		return LoginOutput{}, err
	}

	if targetScope == domain.SessionScopeFull && s.presence != nil {
		s.presence.SetActiveSessions(ctx, storedUser.Role, activeCount)
	}

	return LoginOutput{
		User:                  profile,
		MFARequired:           false,
		Tokens:                &tokens,
		PostLoginRedirectPath: domain.PostLoginRedirectPath(storedUser.Role, targetScope),
		ServiceVersion:        s.version,
	}, nil
}

// BeginWebAuthnAssertion generates W3C PublicKeyCredentialRequestOptions for
// either a pre-session MFA challenge or an authenticated Tier H step-up.
func (s *AuthService) BeginWebAuthnAssertion(ctx context.Context, in BeginWebAuthnAssertionInput) (BeginWebAuthnAssertionOutput, error) {
	ctx, _ = resolveCorrelationID(ctx, in.CorrelationID)
	if s.webauthn == nil {
		return BeginWebAuthnAssertionOutput{}, fmt.Errorf("%w: WebAuthn engine is not configured", domain.ErrFailedPrecondition)
	}
	now := s.now()

	var (
		userID       uuid.UserID
		challengeKey string
	)
	if strings.TrimSpace(in.MFAChallengeToken) != "" {
		digest, err := uacrypto.HashOpaqueToken(in.MFAChallengeToken)
		if err != nil {
			return BeginWebAuthnAssertionOutput{}, fmt.Errorf("%w: invalid MFA challenge token", domain.ErrUnauthenticated)
		}
		pending, err := s.challenges.GetMFAChallenge(ctx, digest, now)
		if err != nil {
			return BeginWebAuthnAssertionOutput{}, fmt.Errorf("%w: MFA challenge expired or unknown", domain.ErrUnauthenticated)
		}
		userID = pending.UserID
		challengeKey = webAuthnAssertionKeyForMFA(digest)
	} else if in.Actor != nil && !in.Actor.UserID.IsNil() && !in.Actor.SessionID.IsNil() {
		sess, err := s.sessions.GetSessionByID(ctx, s.readDB, in.Actor.SessionID)
		if err != nil || sess.UserID != in.Actor.UserID || sess.RevokedAt != nil || !sess.ExpiresAt.After(now) {
			return BeginWebAuthnAssertionOutput{}, fmt.Errorf("%w: active session required", domain.ErrUnauthenticated)
		}
		userID = in.Actor.UserID
		challengeKey = webAuthnAssertionKeyForSession(in.Actor.SessionID, userID)
	} else {
		return BeginWebAuthnAssertionOutput{}, fmt.Errorf("%w: either mfa_challenge_token or authenticated actor session is required", domain.ErrInvalidArgument)
	}

	storedUser, err := s.users.GetUserByID(ctx, s.readDB, userID)
	if err != nil || storedUser.Status == domain.AccountStatusBanned || storedUser.Status == domain.AccountStatusDeleted {
		return BeginWebAuthnAssertionOutput{}, fmt.Errorf("%w: account unavailable", domain.ErrUnauthenticated)
	}

	creds, err := s.mfa.ListVerifiedMFACredentials(ctx, s.readDB, userID)
	if err != nil {
		return BeginWebAuthnAssertionOutput{}, fmt.Errorf("list verified MFA credentials: %w", err)
	}
	var allowIDs [][]byte
	for _, c := range creds {
		if c.Method == domain.MFAMethodWebAuthn && len(c.CredentialID) > 0 {
			allowIDs = append(allowIDs, c.CredentialID)
		}
	}
	if len(allowIDs) == 0 {
		return BeginWebAuthnAssertionOutput{}, fmt.Errorf("%w: no verified WebAuthn credentials enrolled", domain.ErrFailedPrecondition)
	}

	assertionChallenge, err := s.webauthn.BeginAssertion(allowIDs)
	if err != nil {
		return BeginWebAuthnAssertionOutput{}, fmt.Errorf("begin WebAuthn assertion: %w", err)
	}
	expiresAt := now.Add(s.cfg.AuthPolicy.MFAChallengeTTL)
	if err := s.challenges.PutWebAuthnChallenge(ctx, PendingWebAuthnChallenge{
		Key:       challengeKey,
		UserID:    userID,
		Challenge: assertionChallenge.Challenge,
		ExpiresAt: expiresAt,
	}); err != nil {
		return BeginWebAuthnAssertionOutput{}, fmt.Errorf("store WebAuthn assertion challenge: %w", err)
	}

	return BeginWebAuthnAssertionOutput{
		OptionsJSON:    assertionChallenge.OptionsJSON,
		ExpiresAt:      expiresAt,
		ServiceVersion: s.version,
	}, nil
}

// VerifyMFA completes either a pre-session TOTP / WebAuthn / recovery-code
// login challenge or an authenticated fresh Tier H MFA step-up, stamping
// mfa_verified_at on the session and JWT mfa_at claim and emitting Eco Modus
// user.session.started strictly for FULL sessions (ADR-0010, ADR-0016, ADR-0018, ADR-0025).
func (s *AuthService) VerifyMFA(ctx context.Context, in VerifyMFAInput) (VerifyMFAOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.CorrelationID)
	now := s.now()

	isPreSession := strings.TrimSpace(in.MFAChallengeToken) != ""
	var (
		challengeDigest [48]byte
		pendingMFA      PendingMFAChallenge
		existingSess    repository.StoredSession
		userID          uuid.UserID
		webAuthnKey     string
	)

	if isPreSession {
		var hashErr error
		challengeDigest, hashErr = uacrypto.HashOpaqueToken(in.MFAChallengeToken)
		if hashErr != nil {
			return VerifyMFAOutput{}, fmt.Errorf("%w: invalid MFA challenge token", domain.ErrUnauthenticated)
		}
		var getErr error
		pendingMFA, getErr = s.challenges.GetMFAChallenge(ctx, challengeDigest, now)
		if getErr != nil {
			return VerifyMFAOutput{}, fmt.Errorf("%w: MFA challenge expired or unknown", domain.ErrUnauthenticated)
		}
		userID = pendingMFA.UserID
		webAuthnKey = webAuthnAssertionKeyForMFA(challengeDigest)
	} else {
		if in.Actor == nil || in.Actor.UserID.IsNil() || in.Actor.SessionID.IsNil() {
			return VerifyMFAOutput{}, fmt.Errorf("%w: either mfa_challenge_token or authenticated actor session is required", domain.ErrUnauthenticated)
		}
		var sessErr error
		existingSess, sessErr = s.sessions.GetSessionByID(ctx, s.readDB, in.Actor.SessionID)
		if sessErr != nil || existingSess.UserID != in.Actor.UserID || existingSess.RevokedAt != nil || !existingSess.ExpiresAt.After(now) {
			return VerifyMFAOutput{}, fmt.Errorf("%w: active session required for MFA step-up", domain.ErrUnauthenticated)
		}
		userID = in.Actor.UserID
		webAuthnKey = webAuthnAssertionKeyForSession(in.Actor.SessionID, userID)
	}

	ctx = logging.WithUserID(ctx, userID)

	storedUser, err := s.users.GetUserByID(ctx, s.readDB, userID)
	if err != nil {
		return VerifyMFAOutput{}, fmt.Errorf("%w: account unavailable", domain.ErrUnauthenticated)
	}
	// Unconditionally reject BANNED, DELETED, SUSPENDED, PENDING_VERIFICATION.
	if storedUser.Status == domain.AccountStatusBanned ||
		storedUser.Status == domain.AccountStatusDeleted ||
		storedUser.Status == domain.AccountStatusSuspended ||
		storedUser.Status == domain.AccountStatusPendingVerification {
		if isPreSession {
			_, _ = s.challenges.ConsumeMFAChallenge(ctx, challengeDigest, now) //nolint:errcheck // best-effort cleanup of invalid challenge on blocked account
		}
		return VerifyMFAOutput{}, fmt.Errorf("%w: account is not eligible for MFA", domain.ErrUnauthenticated)
	}
	if storedUser.LockedUntil != nil && storedUser.LockedUntil.After(now) {
		return VerifyMFAOutput{}, fmt.Errorf("%w: account temporarily locked", domain.ErrAccountLocked)
	}
	if !storedUser.MFAEnabled {
		return VerifyMFAOutput{}, fmt.Errorf("%w: MFA is not enabled for this account", domain.ErrFailedPrecondition)
	}

	// Verify MFA factor outside write tx; commit replay/burn atomically inside tx.
	var (
		verifiedTOTPCredID   uuid.UUID
		verifiedTOTPTimestep int64
		verifiedWebAuthnID   uuid.UUID
		verifiedSignCount    uint32
		burnedRecoveryID     uuid.UUID
		usedMethodLabel      string
	)

	if in.UseRecoveryCode {
		usedMethodLabel = "RECOVERY_CODE"
		records, listErr := s.mfa.ListRecoveryCodes(ctx, s.readDB, userID)
		if listErr != nil {
			return VerifyMFAOutput{}, fmt.Errorf("list recovery codes: %w", listErr)
		}
		_, burnedID, verifyErr := s.recoveryCodes.VerifyAndBurn(ctx, userID, in.TOTPCode, records, now)
		if verifyErr != nil {
			s.recordMFAFailure(ctx, isPreSession, challengeDigest, storedUser, "RECOVERY_CODE", corrID)
			return VerifyMFAOutput{}, fmt.Errorf("%w: invalid recovery code", domain.ErrUnauthenticated)
		}
		burnedRecoveryID = burnedID
	} else {
		switch in.Method {
		case domain.MFAMethodTOTP:
			usedMethodLabel = string(domain.MFAMethodTOTP)
			creds, listErr := s.mfa.ListVerifiedMFACredentials(ctx, s.readDB, userID)
			if listErr != nil {
				return VerifyMFAOutput{}, fmt.Errorf("list verified MFA credentials: %w", listErr)
			}
			var matched bool
			for _, c := range creds {
				if c.Method != domain.MFAMethodTOTP {
					continue
				}
				step, verifyErr := s.totp.VerifyCode(ctx, userID, c.ID, c.EncryptedSecret, in.TOTPCode, c.LastUsedTimestep, now)
				if verifyErr == nil {
					verifiedTOTPCredID = c.ID
					verifiedTOTPTimestep = step
					matched = true
					break
				}
			}
			if !matched {
				s.recordMFAFailure(ctx, isPreSession, challengeDigest, storedUser, "TOTP", corrID)
				return VerifyMFAOutput{}, fmt.Errorf("%w: invalid TOTP code", domain.ErrUnauthenticated)
			}

		case domain.MFAMethodWebAuthn:
			usedMethodLabel = string(domain.MFAMethodWebAuthn)
			if s.webauthn == nil {
				return VerifyMFAOutput{}, fmt.Errorf("%w: WebAuthn engine is not configured", domain.ErrFailedPrecondition)
			}
			expectedChallenge, chErr := s.challenges.ConsumeWebAuthnChallenge(ctx, webAuthnKey, userID, now)
			if chErr != nil {
				s.recordMFAFailure(ctx, isPreSession, challengeDigest, storedUser, "WEBAUTHN", corrID)
				return VerifyMFAOutput{}, fmt.Errorf("%w: WebAuthn challenge expired or missing", domain.ErrUnauthenticated)
			}
			creds, listErr := s.mfa.ListVerifiedMFACredentials(ctx, s.readDB, userID)
			if listErr != nil {
				return VerifyMFAOutput{}, fmt.Errorf("list verified MFA credentials: %w", listErr)
			}
			matchedCred, ok := findMatchingWebAuthnCredential(creds, in.WebAuthnAssertionJSON)
			if !ok {
				s.recordMFAFailure(ctx, isPreSession, challengeDigest, storedUser, "WEBAUTHN", corrID)
				return VerifyMFAOutput{}, fmt.Errorf("%w: matching WebAuthn credential not found", domain.ErrUnauthenticated)
			}
			var storedSignCount uint32
			if matchedCred.SignCount != nil {
				storedSignCount = *matchedCred.SignCount
			}
			newCount, verifyErr := s.webauthn.VerifyAssertion(ctx, userID, uacrypto.StoredWebAuthnCredential{
				RowID:        matchedCred.ID,
				CredentialID: matchedCred.CredentialID,
				PublicKeyEnc: matchedCred.PublicKeyEnc,
				SignCount:    storedSignCount,
			}, expectedChallenge, in.WebAuthnAssertionJSON)
			if verifyErr != nil {
				reason := "WEBAUTHN_ASSERTION_INVALID"
				if errors.Is(verifyErr, uacrypto.ErrWebAuthnCloneDetected) {
					reason = "WEBAUTHN_CLONE_DETECTED"
				}
				s.recordMFAFailure(ctx, isPreSession, challengeDigest, storedUser, reason, corrID)
				return VerifyMFAOutput{}, fmt.Errorf("%w: WebAuthn assertion failed", domain.ErrUnauthenticated)
			}
			verifiedWebAuthnID = matchedCred.ID
			verifiedSignCount = newCount

		default:
			return VerifyMFAOutput{}, fmt.Errorf("%w: unsupported MFA method %q", domain.ErrInvalidArgument, in.Method)
		}
	}

	// Consume pre-session challenge atomically before minting tokens so concurrent
	// requests cannot mint two sessions from one challenge token.
	if isPreSession {
		if _, consErr := s.challenges.ConsumeMFAChallenge(ctx, challengeDigest, now); consErr != nil {
			return VerifyMFAOutput{}, fmt.Errorf("%w: MFA challenge already consumed or expired", domain.ErrUnauthenticated)
		}
	}

	// Recompute effective session scope from live account status.
	var (
		targetScope  domain.SessionScope
		familyID     uuid.UUID
		uaHash       []byte
		rawIPPrefix  string
		auditAction  string
		shouldEmitUp bool
	)
	if isPreSession {
		targetScope = s.resolveLoginScope(storedUser.Role, storedUser.Status, storedUser.MustChangePassword, true)
		uaHash = pendingMFA.UserAgentHash
		rawIPPrefix = pendingMFA.IPPrefix
		auditAction = "AUTH_MFA_VERIFIED"
		shouldEmitUp = targetScope == domain.SessionScopeFull
	} else {
		targetScope = existingSess.Scope
		if storedUser.Status.RequiresPrivacyOnlyScope() {
			targetScope = domain.SessionScopePrivacyOnly
		}
		familyID = existingSess.TokenFamilyID
		uaHash = existingSess.UserAgentHash
		auditAction = "AUTH_MFA_STEP_UP_VERIFIED"
		shouldEmitUp = targetScope == domain.SessionScopeFull
	}

	mfaAt := now
	var (
		profile     domain.User
		tokens      AuthTokens
		activeCount int64
	)

	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		// Atomically record single-use burn / replay advancement inside tx.
		switch {
		case !burnedRecoveryID.IsNil():
			burned, burnErr := s.mfa.BurnRecoveryCode(txCtx, tx, burnedRecoveryID, userID, now)
			if burnErr != nil {
				return burnErr
			}
			if !burned {
				return fmt.Errorf("%w: recovery code already used", domain.ErrUnauthenticated)
			}
		case !verifiedTOTPCredID.IsNil():
			advanced, advErr := s.mfa.AdvanceTOTPTimestep(txCtx, tx, verifiedTOTPCredID, userID, verifiedTOTPTimestep)
			if advErr != nil {
				return advErr
			}
			if !advanced {
				return fmt.Errorf("%w: TOTP code replay rejected", domain.ErrUnauthenticated)
			}
		case !verifiedWebAuthnID.IsNil():
			advanced, advErr := s.mfa.AdvanceWebAuthnSignCount(txCtx, tx, verifiedWebAuthnID, userID, verifiedSignCount)
			if advErr != nil {
				return advErr
			}
			if !advanced {
				return fmt.Errorf("%w: WebAuthn counter regression rejected", domain.ErrUnauthenticated)
			}
		}

		// For in-session Tier H step-up, atomically rotate the existing session inside its family.
		if !isPreSession {
			rotated, rotErr := s.sessions.MarkSessionRotated(txCtx, tx, existingSess.ID, now)
			if rotErr != nil {
				return rotErr
			}
			if !rotated {
				return fmt.Errorf("%w: session is no longer active", domain.ErrUnauthenticated)
			}
		}

		var decErr error
		profile, decErr = decryptStoredUser(txCtx, tx, s.erasureKeys, s.erasureKeyMgr, storedUser)
		if decErr != nil {
			return decErr
		}

		tokens, activeCount, err = s.createSessionTx(txCtx, tx, storedUser, familyID, targetScope, &mfaAt, uaHash, rawIPPrefix, corrID, now)
		if err != nil {
			return err
		}

		role := storedUser.Role
		return recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &storedUser.ID,
			ActorRole:      &role,
			Action:         auditAction,
			TargetType:     "session",
			TargetID:       &tokens.SessionID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			Metadata: map[string]any{
				"user_id":         storedUser.ID.String(),
				"method":          usedMethodLabel,
				"session_scope":   string(targetScope),
				"mfa_verified_at": mfaAt.Format(time.RFC3339Nano),
			},
		})
	})
	if err != nil {
		return VerifyMFAOutput{}, err
	}

	if shouldEmitUp && s.presence != nil {
		s.presence.SetActiveSessions(ctx, storedUser.Role, activeCount)
	}

	return VerifyMFAOutput{
		User:                  profile,
		Tokens:                tokens,
		MFAVerifiedAt:         mfaAt,
		PostLoginRedirectPath: domain.PostLoginRedirectPath(storedUser.Role, targetScope),
		ServiceVersion:        s.version,
	}, nil
}

// RefreshSession rotates a 256-bit refresh token within its token_family_id,
// preserving session_scope and mfa_verified_at across rotation, triggering
// immediate full-family revocation + AUTH_TOKEN_REUSE_DETECTED audit +
// user.session.revoked on reuse, rejecting BANNED/DELETED accounts, and
// extending Eco Modus active presence strictly for FULL sessions (ADR-0010,
// ADR-0018, ADR-0025).
func (s *AuthService) RefreshSession(ctx context.Context, in RefreshSessionInput) (RefreshSessionOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.CorrelationID)
	now := s.now()

	digest, err := uacrypto.HashOpaqueToken(in.RefreshToken)
	if err != nil {
		return RefreshSessionOutput{}, fmt.Errorf("%w: invalid refresh token", domain.ErrUnauthenticated)
	}
	uaHash, err := keyUserAgentHash(s.bidx, in.UserAgentHash)
	if err != nil {
		return RefreshSessionOutput{}, err
	}
	normalizedIP, err := domain.NormalizeAndValidateIPPrefix(in.IPPrefix)
	if err != nil {
		return RefreshSessionOutput{}, err
	}

	sess, err := s.sessions.GetSessionByRefreshHash(ctx, s.readDB, digest[:])
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return RefreshSessionOutput{}, fmt.Errorf("%w: unknown refresh token", domain.ErrUnauthenticated)
		}
		return RefreshSessionOutput{}, fmt.Errorf("lookup session by refresh hash: %w", err)
	}
	ctx = logging.WithUserID(ctx, sess.UserID)

	// Re-presenting an already-rotated or already-revoked refresh token triggers
	// full-family revocation + AUTH_TOKEN_REUSE_DETECTED + user.session.revoked (ADR-0010).
	if sess.RevokedAt != nil {
		if reuseErr := s.handleTokenReuse(ctx, sess, corrID, now); reuseErr != nil {
			s.logger.ErrorContext(ctx, "failed to record refresh token reuse revocation", slog.String("error", reuseErr.Error()))
		}
		return RefreshSessionOutput{}, fmt.Errorf("%w: refresh token already used", domain.ErrTokenReuseDetected)
	}

	storedUser, err := s.users.GetUserByID(ctx, s.readDB, sess.UserID)
	if err != nil {
		return RefreshSessionOutput{}, fmt.Errorf("%w: account unavailable", domain.ErrUnauthenticated)
	}

	// Handle expired refresh token cleanly.
	if !sess.ExpiresAt.After(now) {
		var remaining int64
		var revokedFull bool
		_ = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error { //nolint:errcheck // best-effort expiry cleanup before returning Unauthenticated
			summary, ok, revErr := s.sessions.RevokeSessionByID(txCtx, tx, sess.ID, sess.UserID, "EXPIRED", now)
			if revErr != nil || !ok {
				return revErr
			}
			if summary.Scope == domain.SessionScopeFull {
				revokedFull = true
				remaining, revErr = s.emitFullSessionsEndedTx(txCtx, tx, []uuid.UUID{sess.ID}, sess.UserID, storedUser.Role, useradminv1.SessionEndReason_SESSION_END_REASON_IDLE_EXPIRED, corrID, now)
				return revErr
			}
			return nil
		})
		if revokedFull && s.presence != nil {
			s.presence.SetActiveSessions(ctx, storedUser.Role, remaining)
		}
		return RefreshSessionOutput{}, fmt.Errorf("%w: refresh token expired", domain.ErrUnauthenticated)
	}

	// Unconditionally reject BANNED, DELETED, SUSPENDED, PENDING_VERIFICATION, or locked accounts,
	// as well as FULL sessions when an account has been placed under GDPR RESTRICTED / ERASURE_PENDING.
	if storedUser.Status == domain.AccountStatusBanned ||
		storedUser.Status == domain.AccountStatusDeleted ||
		storedUser.Status == domain.AccountStatusSuspended ||
		storedUser.Status == domain.AccountStatusPendingVerification ||
		(storedUser.LockedUntil != nil && storedUser.LockedUntil.After(now)) ||
		(storedUser.Status.RequiresPrivacyOnlyScope() && sess.Scope != domain.SessionScopePrivacyOnly) {
		return RefreshSessionOutput{}, fmt.Errorf("%w: session no longer valid for account status", domain.ErrUnauthenticated)
	}

	var (
		profile        domain.User
		tokens         AuthTokens
		activeCount    int64
		concurrentRace bool
	)

	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		rotated, rotErr := s.sessions.MarkSessionRotated(txCtx, tx, sess.ID, now)
		if rotErr != nil {
			return rotErr
		}
		if !rotated {
			// Another concurrent call just rotated this exact refresh token -> reuse!
			concurrentRace = true
			return nil
		}

		// Preserve session_scope and mfa_verified_at across rotation (ADR-0010, ADR-0017, ADR-0025).
		var decErr error
		profile, decErr = decryptStoredUser(txCtx, tx, s.erasureKeys, s.erasureKeyMgr, storedUser)
		if decErr != nil {
			return decErr
		}
		tokens, activeCount, err = s.createSessionTx(txCtx, tx, storedUser, sess.TokenFamilyID, sess.Scope, sess.MFAVerifiedAt, uaHash, normalizedIP, corrID, now)
		return err
	})
	if err != nil {
		return RefreshSessionOutput{}, err
	}
	if concurrentRace {
		if reuseErr := s.handleTokenReuse(ctx, sess, corrID, now); reuseErr != nil {
			s.logger.ErrorContext(ctx, "failed to record concurrent refresh token reuse", slog.String("error", reuseErr.Error()))
		}
		return RefreshSessionOutput{}, fmt.Errorf("%w: concurrent refresh token reuse detected", domain.ErrTokenReuseDetected)
	}

	if sess.Scope == domain.SessionScopeFull && s.presence != nil {
		s.presence.SetActiveSessions(ctx, storedUser.Role, activeCount)
	}

	return RefreshSessionOutput{
		User:           profile,
		Tokens:         tokens,
		ServiceVersion: s.version,
	}, nil
}

// Logout revokes the caller's active session, records a zero-PII audit entry,
// and emits user.session.ended + updates role presence strictly when revoking a
// FULL session (ADR-0010, ADR-0018).
func (s *AuthService) Logout(ctx context.Context, in LogoutInput) (LogoutOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.Actor.UserID.IsNil() {
		return LogoutOutput{}, fmt.Errorf("%w: authenticated actor user_id is required", domain.ErrUnauthenticated)
	}
	ctx = logging.WithUserID(ctx, in.Actor.UserID)

	sessionID := in.Actor.SessionID
	if sessionID.IsNil() && strings.TrimSpace(in.RefreshToken) != "" {
		digest, err := uacrypto.HashOpaqueToken(in.RefreshToken)
		if err != nil {
			return LogoutOutput{}, fmt.Errorf("%w: invalid refresh token", domain.ErrUnauthenticated)
		}
		sess, err := s.sessions.GetSessionByRefreshHash(ctx, s.readDB, digest[:])
		if err != nil || sess.UserID != in.Actor.UserID {
			return LogoutOutput{}, fmt.Errorf("%w: session not found", domain.ErrUnauthenticated)
		}
		sessionID = sess.ID
	}
	if sessionID.IsNil() {
		return LogoutOutput{}, fmt.Errorf("%w: session_id or refresh_token is required", domain.ErrInvalidArgument)
	}

	storedUser, err := s.users.GetUserByID(ctx, s.readDB, in.Actor.UserID)
	if err != nil {
		return LogoutOutput{}, fmt.Errorf("%w: account unavailable", domain.ErrUnauthenticated)
	}
	if storedUser.Status == domain.AccountStatusBanned || storedUser.Status == domain.AccountStatusDeleted {
		return LogoutOutput{}, fmt.Errorf("%w: account unavailable", domain.ErrUnauthenticated)
	}

	var (
		revokedFull bool
		remaining   int64
	)
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		summary, revoked, revErr := s.sessions.RevokeSessionByID(txCtx, tx, sessionID, in.Actor.UserID, "EXPLICIT_LOGOUT", now)
		if revErr != nil {
			return revErr
		}
		if !revoked {
			return nil
		}

		role := storedUser.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &storedUser.ID,
			ActorRole:      &role,
			Action:         "AUTH_LOGOUT",
			TargetType:     "session",
			TargetID:       &summary.ID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			Metadata: map[string]any{
				"session_scope":  string(summary.Scope),
				"revoked_reason": "EXPLICIT_LOGOUT",
			},
		}); auditErr != nil {
			return auditErr
		}

		if summary.Scope == domain.SessionScopeFull {
			revokedFull = true
			var endErr error
			remaining, endErr = s.emitFullSessionsEndedTx(txCtx, tx, []uuid.UUID{summary.ID}, storedUser.ID, storedUser.Role, useradminv1.SessionEndReason_SESSION_END_REASON_EXPLICIT_LOGOUT, corrID, now)
			return endErr
		}
		return nil
	})
	if err != nil {
		return LogoutOutput{}, err
	}

	if revokedFull && s.presence != nil {
		s.presence.SetActiveSessions(ctx, storedUser.Role, remaining)
	}

	return LogoutOutput{
		RevokedAt:      now,
		ServiceVersion: s.version,
	}, nil
}

// RevokeAllSessions revokes every active session belonging to the authenticated
// user, broadcasts user.session.revoked for immediate JWT/wss:// termination,
// and emits user.session.ended + updates presence gauges for any revoked FULL
// sessions (ADR-0010, ADR-0018, ADR-0022).
func (s *AuthService) RevokeAllSessions(ctx context.Context, in RevokeAllSessionsInput) (RevokeAllSessionsOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.Actor.UserID.IsNil() {
		return RevokeAllSessionsOutput{}, fmt.Errorf("%w: authenticated actor user_id is required", domain.ErrUnauthenticated)
	}
	ctx = logging.WithUserID(ctx, in.Actor.UserID)

	storedUser, err := s.users.GetUserByID(ctx, s.readDB, in.Actor.UserID)
	if err != nil || storedUser.Status == domain.AccountStatusBanned || storedUser.Status == domain.AccountStatusDeleted {
		return RevokeAllSessionsOutput{}, fmt.Errorf("%w: account unavailable", domain.ErrUnauthenticated)
	}

	var (
		revokedCount int32
		revokedFull  bool
		remaining    int64
	)
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		summaries, revErr := s.sessions.RevokeAllUserSessions(txCtx, tx, storedUser.ID, "USER_REVOKE_ALL", now)
		if revErr != nil {
			return revErr
		}
		revokedCount = int32(min(len(summaries), math.MaxInt32))

		targetUUID := storedUser.ID.UUID()
		role := storedUser.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &storedUser.ID,
			ActorRole:      &role,
			Action:         "AUTH_SESSIONS_REVOKED_ALL",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			Metadata: map[string]any{
				"revoked_count":  len(summaries),
				"revoked_reason": "USER_REVOKE_ALL",
			},
		}); auditErr != nil {
			return auditErr
		}

		var emitErr error
		revokedFull, remaining, emitErr = s.emitRevocationAndEndedTx(
			txCtx, tx, summaries, uuid.Nil, storedUser.ID, storedUser.Role,
			useradminv1.SessionRevocationReason_SESSION_REVOCATION_REASON_USER_REVOKE_ALL,
			useradminv1.SessionEndReason_SESSION_END_REASON_USER_REVOKE_ALL,
			corrID, now,
		)
		return emitErr
	})
	if err != nil {
		return RevokeAllSessionsOutput{}, err
	}

	if revokedFull && s.presence != nil {
		s.presence.SetActiveSessions(ctx, storedUser.Role, remaining)
	}

	return RevokeAllSessionsOutput{
		RevokedSessionCount: revokedCount,
		ServiceVersion:      s.version,
	}, nil
}

// ChangePassword verifies the current password, updates password_hash_enc via
// Argon2id + AEAD, clears must_change_password, and graduates a
// BOOTSTRAP_ONBOARDING_ONLY session to FULL whenever MFA requirements are also
// satisfied (ADR-0010, ADR-0017).
func (s *AuthService) ChangePassword(ctx context.Context, in ChangePasswordInput) (ChangePasswordOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.Actor.UserID.IsNil() {
		return ChangePasswordOutput{}, fmt.Errorf("%w: authenticated actor user_id is required", domain.ErrUnauthenticated)
	}
	if in.CurrentPassword == "" {
		return ChangePasswordOutput{}, fmt.Errorf("%w: current_password is required", domain.ErrInvalidArgument)
	}
	if err := domain.ValidatePassword(in.NewPassword); err != nil {
		return ChangePasswordOutput{}, err
	}
	if in.CurrentPassword == in.NewPassword {
		return ChangePasswordOutput{}, fmt.Errorf("%w: new_password must differ from current_password", domain.ErrInvalidArgument)
	}
	ctx = logging.WithUserID(ctx, in.Actor.UserID)

	storedUser, err := s.users.GetUserByID(ctx, s.readDB, in.Actor.UserID)
	if err != nil {
		return ChangePasswordOutput{}, fmt.Errorf("%w: account unavailable", domain.ErrUnauthenticated)
	}
	if storedUser.Status == domain.AccountStatusBanned ||
		storedUser.Status == domain.AccountStatusDeleted ||
		storedUser.Status == domain.AccountStatusSuspended ||
		storedUser.Status == domain.AccountStatusPendingVerification {
		return ChangePasswordOutput{}, fmt.Errorf("%w: account cannot change password", domain.ErrUnauthenticated)
	}

	// Verify active session if supplied.
	if !in.Actor.SessionID.IsNil() {
		sess, sessErr := s.sessions.GetSessionByID(ctx, s.readDB, in.Actor.SessionID)
		if sessErr != nil || sess.UserID != in.Actor.UserID || sess.RevokedAt != nil || !sess.ExpiresAt.After(now) {
			return ChangePasswordOutput{}, fmt.Errorf("%w: active session required", domain.ErrUnauthenticated)
		}
	}

	verifyRes, err := s.passwords.VerifyPassword(ctx, storedUser.ID, in.CurrentPassword, storedUser.PasswordHashEnc)
	if err != nil {
		return ChangePasswordOutput{}, fmt.Errorf("verify current password: %w", err)
	}
	if !verifyRes.Matched {
		return ChangePasswordOutput{}, fmt.Errorf("%w: current password is incorrect", domain.ErrUnauthenticated)
	}

	newHashEnc, err := s.passwords.HashPassword(ctx, storedUser.ID, in.NewPassword)
	if err != nil {
		return ChangePasswordOutput{}, fmt.Errorf("hash replacement password: %w", err)
	}

	var (
		mfaEnrollRequired bool
		graduatedToFull   bool
		activeCount       int64
	)

	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		tr, updErr := s.users.UpdatePassword(txCtx, tx, storedUser.ID, newHashEnc, false, now)
		if updErr != nil {
			return updErr
		}
		mfaEnrollRequired = isMFARequiredForRole(tr.New.Role, s.cfg.AuthPolicy) && !tr.New.MFAEnabled

		targetUUID := storedUser.ID.UUID()
		role := tr.New.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &storedUser.ID,
			ActorRole:      &role,
			Action:         "AUTH_PASSWORD_CHANGED",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       tr.Old.ToAuditMap(),
			NewState:       tr.New.ToAuditMap(),
			Metadata: map[string]any{
				"password_changed": true,
			},
		}); auditErr != nil {
			return auditErr
		}

		// If onboarding is now complete (!must_change_password && !mfaEnrollRequired),
		// promote an active BOOTSTRAP_ONBOARDING_ONLY session to FULL (ADR-0017).
		if !mfaEnrollRequired && !in.Actor.SessionID.IsNil() && !tr.New.Status.RequiresPrivacyOnlyScope() {
			upgraded, upgErr := s.sessions.UpgradeOnboardingSession(txCtx, tx, in.Actor.SessionID, storedUser.ID, nil, now)
			if upgErr != nil {
				return upgErr
			}
			if upgraded {
				graduatedToFull = true
				action := "AUTH_ONBOARDING_COMPLETED"
				if tr.New.Role == domain.RoleSystemAdmin {
					action = "SYSTEM_ADMIN_ONBOARDING_COMPLETED"
				}
				if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
					ActorUserID:    &storedUser.ID,
					ActorRole:      &role,
					Action:         action,
					TargetType:     "session",
					TargetID:       &in.Actor.SessionID,
					CorrelationID:  corrID,
					ServiceVersion: s.version,
					Metadata: map[string]any{
						"session_scope": string(domain.SessionScopeFull),
					},
				}); auditErr != nil {
					return auditErr
				}
				count, cntErr := s.sessions.CountActivePresenceByRole(txCtx, tx, tr.New.Role, now.Add(-s.presenceTTL()), now)
				if cntErr != nil {
					return cntErr
				}
				activeCount = count
				return enqueueSessionStartedEvent(txCtx, s.outbox, tx, s.version, corrID, in.Actor.SessionID, storedUser.ID, tr.New.Role, now.Add(s.presenceTTL()), activeCount, now)
			}
		}
		return nil
	})
	if err != nil {
		return ChangePasswordOutput{}, err
	}

	if graduatedToFull && s.presence != nil {
		s.presence.SetActiveSessions(ctx, storedUser.Role, activeCount)
	}

	return ChangePasswordOutput{
		MustChangePassword:    false,
		MFAEnrollmentRequired: mfaEnrollRequired,
		ServiceVersion:        s.version,
	}, nil
}

// RequestPasswordReset initiates password recovery with a uniform
// anti-enumeration response (Accepted: true regardless of whether an active
// account matches; BANNED, DELETED, SUSPENDED, and PENDING_VERIFICATION
// accounts never receive reset tokens; ADR-0010, ADR-0025).
func (s *AuthService) RequestPasswordReset(ctx context.Context, in RequestPasswordResetInput) (RequestPasswordResetOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.CorrelationID)
	now := s.now()

	normalizedEmail, err := domain.NormalizeAndValidateEmail(in.Email)
	if err != nil {
		return RequestPasswordResetOutput{}, err
	}

	candidateResults, err := s.bidx.LookupUserEmailCandidates(normalizedEmail)
	if err != nil {
		return RequestPasswordResetOutput{}, fmt.Errorf("compute email blind index candidates: %w", err)
	}

	storedUser, lookupErr := s.users.GetUserByEmailBlindIndexes(ctx, s.readDB, blindIndexDigests(candidateResults))
	if lookupErr != nil {
		if errors.Is(lookupErr, domain.ErrNotFound) {
			return RequestPasswordResetOutput{Accepted: true, ServiceVersion: s.version}, nil
		}
		return RequestPasswordResetOutput{}, fmt.Errorf("lookup user for password reset: %w", lookupErr)
	}

	ctx = logging.WithUserID(ctx, storedUser.ID)

	// Unconditionally suppress reset token creation for BANNED, DELETED,
	// SUSPENDED, and PENDING_VERIFICATION accounts while preserving uniform
	// anti-enumeration response semantics (ADR-0010, ADR-0025).
	if storedUser.Status == domain.AccountStatusBanned ||
		storedUser.Status == domain.AccountStatusDeleted ||
		storedUser.Status == domain.AccountStatusSuspended ||
		storedUser.Status == domain.AccountStatusPendingVerification {
		targetUUID := storedUser.ID.UUID()
		role := storedUser.Role
		if auditErr := s.recordStandaloneAudit(ctx, domain.AuditEntry{
			ActorUserID:    &storedUser.ID,
			ActorRole:      &role,
			Action:         "AUTH_PASSWORD_RESET_SUPPRESSED",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			Metadata: map[string]any{
				"status":      string(storedUser.Status),
				"reason_code": "ACCOUNT_STATUS_BLOCKED",
			},
		}); auditErr != nil {
			s.logger.WarnContext(ctx, "failed to audit suppressed password reset", slog.String("error", auditErr.Error()))
		}
		return RequestPasswordResetOutput{Accepted: true, ServiceVersion: s.version}, nil
	}

	resetToken, err := uacrypto.GenerateOpaqueToken(uacrypto.TokenKindPasswordReset)
	if err != nil {
		return RequestPasswordResetOutput{}, fmt.Errorf("generate password reset token: %w", err)
	}
	expiresAt := now.Add(s.cfg.AuthPolicy.PasswordResetTTL)

	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		if invErr := s.tokens.InvalidateUnusedPasswordResetTokens(txCtx, tx, storedUser.ID, now); invErr != nil {
			return invErr
		}
		if createErr := s.tokens.CreatePasswordResetToken(txCtx, tx, repository.AuthTokenRecord{
			UserID:    storedUser.ID,
			TokenHash: resetToken.DigestBytes(),
			ExpiresAt: expiresAt,
			CreatedAt: now,
		}); createErr != nil {
			return createErr
		}

		targetUUID := storedUser.ID.UUID()
		role := storedUser.Role
		return recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &storedUser.ID,
			ActorRole:      &role,
			Action:         "AUTH_PASSWORD_RESET_REQUESTED",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
		})
	})
	if err != nil {
		return RequestPasswordResetOutput{}, err
	}

	if s.notifications != nil {
		if dispErr := s.notifications.DispatchPasswordReset(ctx, storedUser.ID, normalizedEmail, resetToken.Plaintext, expiresAt); dispErr != nil {
			s.logger.WarnContext(ctx, "failed to dispatch password reset notification", slog.String("error", dispErr.Error()))
		}
	}

	return RequestPasswordResetOutput{Accepted: true, ServiceVersion: s.version}, nil
}

// CompletePasswordReset consumes a single-use 256-bit password reset token,
// rejects BANNED/DELETED accounts, updates password_hash_enc, clears lockout
// state, revokes all active sessions via user.session.revoked, and emits
// user.session.ended for revoked FULL sessions (ADR-0010, ADR-0018).
func (s *AuthService) CompletePasswordReset(ctx context.Context, in CompletePasswordResetInput) (CompletePasswordResetOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.CorrelationID)
	now := s.now()

	if err := domain.ValidatePassword(in.NewPassword); err != nil {
		return CompletePasswordResetOutput{}, err
	}
	digest, err := uacrypto.HashOpaqueToken(in.ResetToken)
	if err != nil {
		return CompletePasswordResetOutput{}, fmt.Errorf("%w: invalid password reset token", domain.ErrUnauthenticated)
	}

	tokenRec, err := s.tokens.GetValidPasswordResetToken(ctx, s.readDB, digest[:], now)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return CompletePasswordResetOutput{}, fmt.Errorf("%w: password reset token is invalid or expired", domain.ErrUnauthenticated)
		}
		return CompletePasswordResetOutput{}, err
	}
	ctx = logging.WithUserID(ctx, tokenRec.UserID)

	storedUser, err := s.users.GetUserByID(ctx, s.readDB, tokenRec.UserID)
	if err != nil {
		return CompletePasswordResetOutput{}, fmt.Errorf("%w: account unavailable", domain.ErrUnauthenticated)
	}
	if storedUser.Status == domain.AccountStatusBanned ||
		storedUser.Status == domain.AccountStatusDeleted ||
		storedUser.Status == domain.AccountStatusSuspended ||
		storedUser.Status == domain.AccountStatusPendingVerification {
		return CompletePasswordResetOutput{}, fmt.Errorf("%w: account is not eligible for password reset", domain.ErrUnauthenticated)
	}

	// Hash replacement password before opening the DB write transaction.
	newHashEnc, err := s.passwords.HashPassword(ctx, storedUser.ID, in.NewPassword)
	if err != nil {
		return CompletePasswordResetOutput{}, fmt.Errorf("hash replacement password: %w", err)
	}

	var (
		revokedFull bool
		remaining   int64
	)
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		if consErr := s.tokens.ConsumePasswordResetToken(txCtx, tx, tokenRec.ID, now); consErr != nil {
			if errors.Is(consErr, domain.ErrNotFound) {
				return fmt.Errorf("%w: password reset token already used or expired", domain.ErrUnauthenticated)
			}
			return consErr
		}

		tr, updErr := s.users.UpdatePassword(txCtx, tx, storedUser.ID, newHashEnc, true, now)
		if updErr != nil {
			return fmt.Errorf("%w: account is not eligible for password reset", domain.ErrUnauthenticated)
		}

		summaries, revErr := s.sessions.RevokeAllUserSessions(txCtx, tx, storedUser.ID, "PASSWORD_RESET", now)
		if revErr != nil {
			return revErr
		}
		targetUUID := storedUser.ID.UUID()
		role := tr.New.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &storedUser.ID,
			ActorRole:      &role,
			Action:         "AUTH_PASSWORD_RESET_COMPLETED",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       tr.Old.ToAuditMap(),
			NewState:       tr.New.ToAuditMap(),
			Metadata: map[string]any{
				"password_changed": true,
				"revoked_count":    len(summaries),
			},
		}); auditErr != nil {
			return auditErr
		}

		var emitErr error
		revokedFull, remaining, emitErr = s.emitRevocationAndEndedTx(
			txCtx, tx, summaries, uuid.Nil, storedUser.ID, tr.New.Role,
			useradminv1.SessionRevocationReason_SESSION_REVOCATION_REASON_PASSWORD_RESET,
			useradminv1.SessionEndReason_SESSION_END_REASON_PASSWORD_RESET,
			corrID, now,
		)
		return emitErr
	})
	if err != nil {
		return CompletePasswordResetOutput{}, err
	}

	if revokedFull && s.presence != nil {
		s.presence.SetActiveSessions(ctx, storedUser.Role, remaining)
	}

	return CompletePasswordResetOutput{
		CompletedAt:    now,
		ServiceVersion: s.version,
	}, nil
}

// GetJWKS returns the active and overlapping quantum-safe ML-DSA-65 (and
// optional transitional EdDSA) JSON Web Key Set for edge verification (ADR-0010, ADR-0024).
func (s *AuthService) GetJWKS(_ context.Context) (GetJWKSOutput, error) {
	return GetJWKSOutput{
		Keys:           s.jwt.GetProtoJWKS(),
		ServiceVersion: s.version,
	}, nil
}

// RefreshRolePresenceGauges recomputes active two-state FULL session counts
// across all four bounded RBAC roles and updates Prometheus gauges (ADR-0018).
func (s *AuthService) RefreshRolePresenceGauges(ctx context.Context) error {
	now := s.now()
	cutoff := now.Add(-s.presenceTTL())
	for _, role := range []domain.Role{domain.RolePlayer, domain.RoleGameMaster, domain.RoleScientist, domain.RoleSystemAdmin} {
		count, err := s.sessions.CountActivePresenceByRole(ctx, s.readDB, role, cutoff, now)
		if err != nil {
			return fmt.Errorf("count active presence for %s: %w", role, err)
		}
		if s.presence != nil {
			s.presence.SetActiveSessions(ctx, role, count)
		}
	}
	return nil
}

func (s *AuthService) resolveLoginScope(role domain.Role, status domain.AccountStatus, mustChangePassword, mfaEnabled bool) domain.SessionScope {
	// GDPR Art. 17/18 restriction always confines the session to PRIVACY_ONLY (ADR-0025).
	if status.RequiresPrivacyOnlyScope() {
		return domain.SessionScopePrivacyOnly
	}
	// Freshly bootstrapped SYSTEM_ADMIN (ADR-0017) or role requiring mandatory MFA
	// before accessing protected routes stays in BOOTSTRAP_ONBOARDING_ONLY until
	// password rotation and MFA enrollment complete.
	if mustChangePassword || (isMFARequiredForRole(role, s.cfg.AuthPolicy) && !mfaEnabled) {
		return domain.SessionScopeBootstrapOnboardingOnly
	}
	return domain.SessionScopeFull
}

func (s *AuthService) handleFailedLogin(ctx context.Context, storedUser repository.StoredUser, corrID uuid.CorrelationID, now time.Time) error {
	nextAttempts := storedUser.FailedLoginAttempts + 1
	var lockedUntil *time.Time
	nextStatus := storedUser.Status
	lockoutDur := computeProgressiveLockoutDuration(nextAttempts, s.cfg.AuthPolicy.MaxFailedLoginAttempts, s.cfg.AuthPolicy.LockoutDuration)
	isLockedNow := lockoutDur > 0
	if isLockedNow {
		until := now.Add(lockoutDur)
		lockedUntil = &until
		// Preserve RESTRICTED / ERASURE_PENDING GDPR statuses; only flip ACTIVE -> LOCKED.
		if storedUser.Status == domain.AccountStatusActive {
			nextStatus = domain.AccountStatusLocked
		}
	}

	err := runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		tr, updErr := s.users.RecordFailedLogin(txCtx, tx, storedUser.ID, nextAttempts, lockedUntil, nextStatus, now)
		if updErr != nil {
			return updErr
		}
		action := "AUTH_LOGIN_FAILED"
		if isLockedNow {
			action = "AUTH_ACCOUNT_LOCKED"
		}
		targetUUID := storedUser.ID.UUID()
		role := storedUser.Role
		return recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &storedUser.ID,
			ActorRole:      &role,
			Action:         action,
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       tr.Old.ToAuditMap(),
			NewState:       tr.New.ToAuditMap(),
		})
	})
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to record failed login attempt", slog.String("error", err.Error()))
	}

	if isLockedNow {
		return fmt.Errorf("%w: account temporarily locked after repeated failed logins", domain.ErrAccountLocked)
	}
	return fmt.Errorf("%w: invalid email or password", domain.ErrUnauthenticated)
}

func (s *AuthService) handleTokenReuse(ctx context.Context, sess repository.StoredSession, corrID uuid.CorrelationID, now time.Time) error {
	storedUser, err := s.users.GetUserByID(ctx, s.readDB, sess.UserID)
	if err != nil {
		return err
	}
	var (
		revokedFull bool
		remaining   int64
	)
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		summaries, revErr := s.sessions.RevokeSessionFamily(txCtx, tx, sess.TokenFamilyID, "TOKEN_REUSE", now)
		if revErr != nil {
			return revErr
		}
		role := storedUser.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &storedUser.ID,
			ActorRole:      &role,
			Action:         "AUTH_TOKEN_REUSE_DETECTED",
			TargetType:     "session",
			TargetID:       &sess.ID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			Metadata: map[string]any{
				"token_family_id": sess.TokenFamilyID.String(),
				"revoked_count":   len(summaries),
				"session_scope":   string(sess.Scope),
				"reason_code":     "REFRESH_TOKEN_REUSE",
			},
		}); auditErr != nil {
			return auditErr
		}

		var emitErr error
		revokedFull, remaining, emitErr = s.emitRevocationAndEndedTx(
			txCtx, tx, summaries, sess.ID, storedUser.ID, storedUser.Role,
			useradminv1.SessionRevocationReason_SESSION_REVOCATION_REASON_TOKEN_REUSE,
			useradminv1.SessionEndReason_SESSION_END_REASON_TOKEN_REUSE,
			corrID, now,
		)
		return emitErr
	})
	if err != nil {
		return err
	}
	if revokedFull && s.presence != nil {
		s.presence.SetActiveSessions(ctx, storedUser.Role, remaining)
	}
	return nil
}

func (s *AuthService) createSessionTx(
	txCtx context.Context,
	tx repository.DBTX,
	storedUser repository.StoredUser,
	tokenFamilyID uuid.UUID,
	scope domain.SessionScope,
	mfaVerifiedAt *time.Time,
	uaHash []byte,
	rawIPPrefix string,
	corrID uuid.CorrelationID,
	now time.Time,
) (AuthTokens, int64, error) {
	sessionID, err := uuid.NewV7()
	if err != nil {
		return AuthTokens{}, 0, fmt.Errorf("generate session UUIDv7: %w", err)
	}
	if tokenFamilyID.IsNil() {
		tokenFamilyID, err = uuid.NewV7()
		if err != nil {
			return AuthTokens{}, 0, fmt.Errorf("generate token_family_id UUIDv7: %w", err)
		}
	}
	refreshTok, err := uacrypto.GenerateOpaqueToken(uacrypto.TokenKindRefresh)
	if err != nil {
		return AuthTokens{}, 0, fmt.Errorf("generate refresh token: %w", err)
	}

	ipEnc, err := sealOptionalIPPrefix(txCtx, tx, s.erasureKeys, s.erasureKeyMgr, storedUser.ID, sessionID, rawIPPrefix)
	if err != nil {
		return AuthTokens{}, 0, err
	}

	refreshExpiresAt := now.Add(s.cfg.JWT.RefreshTokenTTL)
	if createErr := s.sessions.CreateSession(txCtx, tx, repository.StoredSession{
		ID:               sessionID,
		UserID:           storedUser.ID,
		TokenFamilyID:    tokenFamilyID,
		RefreshTokenHash: refreshTok.DigestBytes(),
		Scope:            scope,
		MFAVerifiedAt:    mfaVerifiedAt,
		UserAgentHash:    uaHash,
		IPPrefixEnc:      ipEnc,
		LastPresenceAt:   now,
		ExpiresAt:        refreshExpiresAt,
		CreatedAt:        now,
	}); createErr != nil {
		return AuthTokens{}, 0, createErr
	}

	signedJWT, err := s.jwt.SignAccessToken(uacrypto.AccessTokenInput{
		UserID:    storedUser.ID,
		Role:      storedUser.Role,
		SessionID: sessionID,
		Scope:     scope,
		MFA:       mfaVerifiedAt != nil,
		MFAAt:     mfaVerifiedAt,
	})
	if err != nil {
		return AuthTokens{}, 0, fmt.Errorf("mint access token: %w", err)
	}

	var activeCount int64
	if scope == domain.SessionScopeFull {
		count, cntErr := s.sessions.CountActivePresenceByRole(txCtx, tx, storedUser.Role, now.Add(-s.presenceTTL()), now)
		if cntErr != nil {
			return AuthTokens{}, 0, cntErr
		}
		activeCount = count
		if err := enqueueSessionStartedEvent(txCtx, s.outbox, tx, s.version, corrID, sessionID, storedUser.ID, storedUser.Role, now.Add(s.presenceTTL()), activeCount, now); err != nil {
			return AuthTokens{}, 0, err
		}
	}

	return AuthTokens{
		AccessToken:           signedJWT.Token,
		AccessTokenExpiresAt:  signedJWT.ExpiresAt,
		RefreshToken:          refreshTok.Plaintext,
		RefreshTokenExpiresAt: refreshExpiresAt,
		SessionID:             sessionID,
		Scope:                 scope,
	}, activeCount, nil
}

func (s *AuthService) recordMFAFailure(
	ctx context.Context,
	isPreSession bool,
	challengeDigest [48]byte,
	storedUser repository.StoredUser,
	reasonCode string,
	corrID uuid.CorrelationID,
) {
	if isPreSession {
		_ = s.challenges.RecordMFAChallengeFailure(ctx, challengeDigest) //nolint:errcheck // best-effort attempt counter increment
	}
	targetUUID := storedUser.ID.UUID()
	role := storedUser.Role
	if err := s.recordStandaloneAudit(ctx, domain.AuditEntry{
		ActorUserID:    &storedUser.ID,
		ActorRole:      &role,
		Action:         "AUTH_MFA_FAILED",
		TargetType:     "user",
		TargetID:       &targetUUID,
		CorrelationID:  corrID,
		ServiceVersion: s.version,
		Metadata: map[string]any{
			"reason_code": reasonCode,
		},
	}); err != nil {
		s.logger.WarnContext(ctx, "failed to record MFA failure audit", slog.String("error", err.Error()))
	}
}

func (s *AuthService) prepareAuthenticatedProfileTx(
	txCtx context.Context,
	tx repository.DBTX,
	storedUser *repository.StoredUser,
	rehashedEnc []byte,
	effectiveStatus domain.AccountStatus,
	now time.Time,
) (domain.User, error) {
	if storedUser.FailedLoginAttempts > 0 || storedUser.LockedUntil != nil || storedUser.Status == domain.AccountStatusLocked || len(rehashedEnc) > 0 {
		if rstErr := s.users.ResetLoginFailuresAndRehash(txCtx, tx, storedUser.ID, rehashedEnc, true, now); rstErr != nil {
			return domain.User{}, rstErr
		}
		storedUser.FailedLoginAttempts = 0
		storedUser.LockedUntil = nil
		storedUser.Status = effectiveStatus
	}
	return decryptStoredUser(txCtx, tx, s.erasureKeys, s.erasureKeyMgr, *storedUser)
}

func (s *AuthService) emitFullSessionsEndedTx(
	txCtx context.Context,
	tx repository.DBTX,
	fullSessionIDs []uuid.UUID,
	userID uuid.UserID,
	role domain.Role,
	reason useradminv1.SessionEndReason,
	corrID uuid.CorrelationID,
	now time.Time,
) (int64, error) {
	count, cntErr := s.sessions.CountActivePresenceByRole(txCtx, tx, role, now.Add(-s.presenceTTL()), now)
	if cntErr != nil {
		return 0, cntErr
	}
	for _, sid := range fullSessionIDs {
		if enqErr := enqueueSessionEndedEvent(txCtx, s.outbox, tx, s.version, corrID, sid, userID, role, reason, count, now); enqErr != nil {
			return 0, enqErr
		}
	}
	return count, nil
}

func (s *AuthService) emitRevocationAndEndedTx(
	txCtx context.Context,
	tx repository.DBTX,
	summaries []repository.RevokedSessionSummary,
	extraRevokedID uuid.UUID,
	userID uuid.UserID,
	role domain.Role,
	revReason useradminv1.SessionRevocationReason,
	endReason useradminv1.SessionEndReason,
	corrID uuid.CorrelationID,
	now time.Time,
) (bool, int64, error) {
	allIDs := make([]uuid.UUID, 0, len(summaries)+1)
	if !extraRevokedID.IsNil() {
		allIDs = append(allIDs, extraRevokedID)
	}
	var fullIDs []uuid.UUID
	for _, sm := range summaries {
		allIDs = append(allIDs, sm.ID)
		if sm.Scope == domain.SessionScopeFull {
			fullIDs = append(fullIDs, sm.ID)
		}
	}
	if enqErr := enqueueSessionRevokedEvent(txCtx, s.outbox, tx, s.version, corrID, userID, allIDs, revReason, now); enqErr != nil {
		return false, 0, enqErr
	}
	if len(fullIDs) == 0 {
		return false, 0, nil
	}
	remaining, err := s.emitFullSessionsEndedTx(txCtx, tx, fullIDs, userID, role, endReason, corrID, now)
	if err != nil {
		return false, 0, err
	}
	return true, remaining, nil
}

func (s *AuthService) recordStandaloneAudit(ctx context.Context, entry domain.AuditEntry) error {
	return runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		return recordAudit(txCtx, s.audit, tx, entry)
	})
}
