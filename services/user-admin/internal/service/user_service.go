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

	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

// GetUserInput carries parameters for [UserService.GetUser].
type GetUserInput struct {
	// Actor identifies the authenticated caller.
	Actor Actor

	// TargetUserID optionally specifies another user (permitted strictly for MFA-verified ACTIVE SYSTEM_ADMIN in FULL scope).
	TargetUserID *uuid.UserID
}

// GetUserOutput holds the sanitized user profile.
type GetUserOutput struct {
	// User is the sanitized profile (never contains password hashes or MFA secrets).
	User domain.User

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// UpdateProfileInput carries non-privileged profile updates (GDPR Art. 16 display_name rectification).
type UpdateProfileInput struct {
	// Actor identifies the authenticated caller.
	Actor Actor

	// DisplayName is the replacement display name (validated for zero-violence/zero-nudity).
	DisplayName string
}

// UpdateProfileOutput returns the updated sanitized profile.
type UpdateProfileOutput struct {
	// User is the updated sanitized profile.
	User domain.User

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// RequestEmailChangeInput carries parameters for [UserService.RequestEmailChange].
type RequestEmailChangeInput struct {
	// Actor identifies the authenticated caller.
	Actor Actor

	// NewEmail is the candidate replacement email address to verify via single-use token.
	NewEmail string

	// CurrentPassword confirms the caller's current password before dispatching verification.
	CurrentPassword string

	// TOTPCode optionally supplies a fresh RFC 6238 code when MFA is enabled without a fresh step-up.
	TOTPCode *string
}

// RequestEmailChangeOutput reports the pending Art. 16 email rectification expiry.
type RequestEmailChangeOutput struct {
	// PendingVerification is true when the single-use confirmation token was stored and dispatched.
	PendingVerification bool

	// ExpiresAt records the UTC expiration timestamp of the pending change token.
	ExpiresAt time.Time

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// ConfirmEmailChangeInput carries parameters for [UserService.ConfirmEmailChange].
type ConfirmEmailChangeInput struct {
	// Actor identifies the authenticated caller completing email rectification.
	Actor Actor

	// ChangeToken is the single-use opaque confirmation token sent to the candidate new email.
	ChangeToken string
}

// ConfirmEmailChangeOutput returns the rectified user profile.
type ConfirmEmailChangeOutput struct {
	// User holds the updated sanitized profile with the new verified email address.
	User domain.User

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// EnrollTOTPInput starts RFC 6238 TOTP MFA enrollment (permitted in FULL and BOOTSTRAP_ONBOARDING_ONLY).
type EnrollTOTPInput struct {
	// Actor identifies the authenticated caller.
	Actor Actor
}

// EnrollTOTPOutput returns the pending credential ID and one-time otpauth:// URI.
type EnrollTOTPOutput struct {
	// CredentialID is the pending mfa_credentials row UUIDv7.
	CredentialID uuid.UUID

	// OTPAuthURI is the one-time RFC 6238 provisioning URI for authenticator apps.
	OTPAuthURI string

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// ConfirmTOTPInput confirms a pending TOTP enrollment with an initial 6-digit code.
type ConfirmTOTPInput struct {
	// Actor identifies the authenticated caller.
	Actor Actor

	// CredentialID is the pending credential UUIDv7 returned by EnrollTOTP.
	CredentialID uuid.UUID

	// TOTPCode is the 6-digit RFC 6238 verification code.
	TOTPCode string
}

// ConfirmTOTPOutput returns single-use backup codes and optional upgraded FULL tokens
// when completing BOOTSTRAP_ONBOARDING_ONLY onboarding (ADR-0017).
type ConfirmTOTPOutput struct {
	// RecoveryCodes holds the newly issued single-use backup recovery codes (shown once).
	RecoveryCodes []string

	// UpgradedTokens is populated when an onboarding session graduates to FULL scope.
	UpgradedTokens *AuthTokens

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// BeginWebAuthnRegistrationInput initiates W3C WebAuthn Passkey enrollment.
type BeginWebAuthnRegistrationInput struct {
	// Actor identifies the authenticated caller.
	Actor Actor
}

// BeginWebAuthnRegistrationOutput returns W3C PublicKeyCredentialCreationOptions JSON.
type BeginWebAuthnRegistrationOutput struct {
	// OptionsJSON is the serialized W3C PublicKeyCredentialCreationOptions payload.
	OptionsJSON []byte

	// ExpiresAt is the server challenge expiration timestamp.
	ExpiresAt time.Time

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// RegisterWebAuthnCredentialInput finishes W3C WebAuthn credential registration.
type RegisterWebAuthnCredentialInput struct {
	// Actor identifies the authenticated caller.
	Actor Actor

	// AttestationJSON is the serialized browser attestation payload.
	AttestationJSON []byte
}

// RegisterWebAuthnCredentialOutput returns the stored credential ID, optional
// first-time recovery codes, and optional upgraded FULL onboarding tokens.
type RegisterWebAuthnCredentialOutput struct {
	// CredentialID is the newly stored mfa_credentials row UUIDv7.
	CredentialID uuid.UUID

	// RecoveryCodes holds backup codes when this is the user's first verified MFA factor.
	RecoveryCodes []string

	// UpgradedTokens is populated when an onboarding session graduates to FULL scope.
	UpgradedTokens *AuthTokens

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// DisableMFAInput disables MFA after password verification when policy permits.
type DisableMFAInput struct {
	// Actor identifies the authenticated caller (strictly FULL scope).
	Actor Actor

	// CurrentPassword is verified before removing MFA credentials.
	CurrentPassword string
}

// DisableMFAOutput confirms MFA is disabled.
type DisableMFAOutput struct {
	// MFAEnabled is false after disabling MFA.
	MFAEnabled bool

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// RegenerateRecoveryCodesInput replaces existing backup codes after password verification.
type RegenerateRecoveryCodesInput struct {
	// Actor identifies the authenticated caller (strictly FULL scope with MFA enabled).
	Actor Actor

	// CurrentPassword is verified before replacing backup codes.
	CurrentPassword string
}

// RegenerateRecoveryCodesOutput returns the freshly generated one-time recovery codes.
type RegenerateRecoveryCodesOutput struct {
	// RecoveryCodes lists the newly generated single-use backup codes.
	RecoveryCodes []string

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// UserServiceDeps bundles dependencies required to construct [UserService].
type UserServiceDeps struct {
	// Config holds validated user-admin runtime settings.
	Config svccfg.Config

	// ServiceVersion is the embedded SemVer string.
	ServiceVersion string

	// ReadDB is an optional non-transactional DBTX (such as *pgxpool.Pool).
	ReadDB repository.DBTX

	// Transactor coordinates atomic PostgreSQL 19+ transactions.
	Transactor Transactor

	// Users persists encrypted user_admin.users rows.
	Users UserStore

	// ErasureKeys persists per-user PII DEK rows in user_admin.user_erasure_keys.
	ErasureKeys UserErasureKeyTxStore

	// Sessions manages rotating refresh sessions and Eco Modus active-role presence.
	Sessions SessionStore

	// MFA manages encrypted TOTP/WebAuthn factors and single-use backup codes.
	MFA MFAStore

	// Audit records zero-PII encrypted governance logs in user_admin.audit_logs.
	Audit AuditWriter

	// Outbox enqueues encrypted USERS_GOVERNANCE events in user_admin.outbox_events.
	Outbox OutboxEnqueuer

	// Passwords verifies current passwords via Argon2id + AEAD.
	Passwords PasswordHasher

	// ErasureKeyManager seals and opens per-user PII columns via ML-KEM-1024-wrapped DEKs.
	ErasureKeyManager *uacrypto.UserErasureKeyManager

	// JWT signs upgraded FULL access tokens upon onboarding completion.
	JWT *uacrypto.JWTManager

	// TOTP generates and verifies RFC 6238 TOTP enrollments.
	TOTP *uacrypto.TOTPEngine

	// WebAuthn generates and verifies W3C WebAuthn registrations (optional if nil).
	WebAuthn *uacrypto.WebAuthnEngine

	// RecoveryCodes generates single-use hashed backup recovery codes.
	RecoveryCodes *uacrypto.RecoveryCodeEngine

	// Challenges stores short-lived single-use WebAuthn registration challenges.
	Challenges ChallengeStore

	// EmailChangeTokens persists single-use encrypted GDPR Art. 16 email change tokens.
	EmailChangeTokens EmailChangeTokenStore

	// BlindIndex computes keyed 48-byte HMAC-SHA-384 blind indexes for email uniqueness checks.
	BlindIndex *uacrypto.BlindIndexer

	// EmailChangeNotifier dispatches out-of-band confirmation and security notice emails (optional).
	EmailChangeNotifier EmailChangeNotifier

	// Presence records bounded Eco Modus role-presence Prometheus gauges (optional).
	Presence PresenceRecorder

	// Logger emits strictly non-PII structured logs via libs/logging.
	Logger *slog.Logger

	// Now overrides the UTC wall clock for deterministic testing.
	Now func() time.Time
}

// UserService manages authenticated user profiles and MFA factor enrollment.
// Generic UpdateUserRole operations are intentionally omitted so every role
// mutation routes strictly through RoleGovernanceService (ADR-0010, ADR-0017, ADR-0025).
type UserService struct {
	cfg                 svccfg.Config
	version             string
	readDB              repository.DBTX
	tx                  Transactor
	users               UserStore
	erasureKeys         UserErasureKeyTxStore
	sessions            SessionStore
	mfa                 MFAStore
	audit               AuditWriter
	outbox              OutboxEnqueuer
	passwords           PasswordHasher
	erasureKeyMgr       *uacrypto.UserErasureKeyManager
	jwt                 *uacrypto.JWTManager
	totp                *uacrypto.TOTPEngine
	webauthn            *uacrypto.WebAuthnEngine
	recoveryCodes       *uacrypto.RecoveryCodeEngine
	challenges          ChallengeStore
	emailChangeTokens   EmailChangeTokenStore
	blindIndex          *uacrypto.BlindIndexer
	emailChangeNotifier EmailChangeNotifier
	presence            PresenceRecorder
	logger              *slog.Logger
	nowFn               func() time.Time
}

// NewUserService validates dependencies and constructs a [UserService].
func NewUserService(deps UserServiceDeps) (*UserService, error) {
	if deps.Transactor == nil || deps.Users == nil || deps.ErasureKeys == nil ||
		deps.Sessions == nil || deps.MFA == nil || deps.Audit == nil {
		return nil, fmt.Errorf("%w: UserService requires core persistence and audit dependencies", domain.ErrInvalidArgument)
	}
	if deps.Passwords == nil || deps.ErasureKeyManager == nil || deps.JWT == nil ||
		deps.TOTP == nil || deps.RecoveryCodes == nil {
		return nil, fmt.Errorf("%w: UserService requires cryptography engine dependencies", domain.ErrInvalidArgument)
	}

	challenges, logger, nowFn, version := resolveServiceDefaults(deps.Challenges, deps.Logger, deps.Now, deps.ServiceVersion)

	return &UserService{
		cfg:                 deps.Config,
		version:             version,
		readDB:              deps.ReadDB,
		tx:                  deps.Transactor,
		users:               deps.Users,
		erasureKeys:         deps.ErasureKeys,
		sessions:            deps.Sessions,
		mfa:                 deps.MFA,
		audit:               deps.Audit,
		outbox:              deps.Outbox,
		passwords:           deps.Passwords,
		erasureKeyMgr:       deps.ErasureKeyManager,
		jwt:                 deps.JWT,
		totp:                deps.TOTP,
		webauthn:            deps.WebAuthn,
		recoveryCodes:       deps.RecoveryCodes,
		challenges:          challenges,
		emailChangeTokens:   deps.EmailChangeTokens,
		blindIndex:          deps.BlindIndex,
		emailChangeNotifier: deps.EmailChangeNotifier,
		presence:            deps.Presence,
		logger:              logger,
		nowFn:               nowFn,
	}, nil
}

func (s *UserService) now() time.Time {
	return s.nowFn().UTC()
}

func (s *UserService) presenceTTL() time.Duration {
	return s.cfg.JWT.AccessTokenTTL + s.cfg.AuthPolicy.SessionPresenceGrace
}

// GetUser returns the sanitized profile for the authenticated caller, or for a
// target user when invoked by an MFA-verified ACTIVE SYSTEM_ADMIN in FULL scope.
func (s *UserService) GetUser(ctx context.Context, in GetUserInput) (GetUserOutput, error) {
	ctx, _ = resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	actorUser, actorSess, err := s.loadAndVerifyActor(ctx, in.Actor, now)
	if err != nil {
		return GetUserOutput{}, err
	}

	targetID := actorUser.ID
	if in.TargetUserID != nil && !in.TargetUserID.IsNil() {
		targetID = *in.TargetUserID
	}

	if targetID != actorUser.ID {
		// Strictly SYSTEM_ADMIN in ACTIVE FULL scope (with MFA when required) may inspect another user.
		if actorUser.Role != domain.RoleSystemAdmin || actorUser.Status != domain.AccountStatusActive {
			return GetUserOutput{}, fmt.Errorf("%w: cross-user profile lookup requires active SYSTEM_ADMIN", domain.ErrPermissionDenied)
		}
		if actorSess != nil && actorSess.Scope != domain.SessionScopeFull {
			return GetUserOutput{}, fmt.Errorf("%w: FULL session scope required for administrative user lookup", domain.ErrPermissionDenied)
		}
		if s.cfg.AuthPolicy.RequireAdminMFA && (!actorUser.MFAEnabled || (actorSess != nil && actorSess.MFAVerifiedAt == nil)) {
			return GetUserOutput{}, fmt.Errorf("%w: MFA verification required for SYSTEM_ADMIN lookup", domain.ErrPermissionDenied)
		}
	}

	targetStored, err := s.users.GetUserByID(ctx, s.readDB, targetID)
	if err != nil {
		return GetUserOutput{}, err
	}
	profile, err := decryptStoredUser(ctx, s.readDB, s.erasureKeys, s.erasureKeyMgr, targetStored)
	if err != nil {
		return GetUserOutput{}, err
	}

	return GetUserOutput{
		User:           profile,
		ServiceVersion: s.version,
	}, nil
}

// UpdateProfile updates the caller's display_name (validated against
// zero-violence/zero-nudity rules), records a strictly zero-PII audit log, and
// emits non-PII user.profile.rectified via transactional outbox (ADR-0010, ADR-0025).
func (s *UserService) UpdateProfile(ctx context.Context, in UpdateProfileInput) (UpdateProfileOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	actorUser, actorSess, err := s.loadAndVerifyActor(ctx, in.Actor, now)
	if err != nil {
		return UpdateProfileOutput{}, err
	}
	if actorSess != nil && actorSess.Scope == domain.SessionScopeBootstrapOnboardingOnly {
		return UpdateProfileOutput{}, fmt.Errorf("%w: complete onboarding before updating profile", domain.ErrPermissionDenied)
	}

	cleanDisplayName, err := domain.ValidateDisplayName(in.DisplayName)
	if err != nil {
		return UpdateProfileOutput{}, err
	}

	var profile domain.User
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		keyRec, keyErr := s.erasureKeys.Get(txCtx, tx, actorUser.ID)
		if keyErr != nil {
			return fmt.Errorf("load erasure key for profile update: %w", keyErr)
		}
		displayEnc, sealErr := s.erasureKeyMgr.SealUserPIIWithRecord(txCtx, keyRec, uacrypto.PIIColumnUserDisplayName, actorUser.ID.UUID(), []byte(cleanDisplayName))
		if sealErr != nil {
			return fmt.Errorf("seal updated display_name_enc: %w", sealErr)
		}

		updatedAt, updErr := s.users.UpdateDisplayName(txCtx, tx, actorUser.ID, displayEnc, now)
		if updErr != nil {
			return updErr
		}
		actorUser.DisplayNameEnc = displayEnc
		actorUser.UpdatedAt = updatedAt

		var decErr error
		profile, decErr = decryptStoredUser(txCtx, tx, s.erasureKeys, s.erasureKeyMgr, actorUser)
		if decErr != nil {
			return decErr
		}

		targetUUID := actorUser.ID.UUID()
		role := actorUser.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &actorUser.ID,
			ActorRole:      &role,
			Action:         "USER_PROFILE_UPDATED",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			Metadata: map[string]any{
				"display_name_changed": true,
				"email_changed":        false,
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserProfileRectified, s.version, corrID, now, &useradminv1.UserProfileRectifiedEvent{
			UserId:             &commonv1.Uuid{Value: actorUser.ID.String()},
			EmailChanged:       false,
			DisplayNameChanged: true,
			RectifiedAt:        timestamppb.New(now),
		})
	})
	if err != nil {
		return UpdateProfileOutput{}, err
	}

	return UpdateProfileOutput{
		User:           profile,
		ServiceVersion: s.version,
	}, nil
}

// RequestEmailChange initiates verified GDPR Art. 16 email rectification by
// validating the caller's current password (and MFA factor if enabled), checking
// uniqueness without leaking cross-account state, sealing the candidate email
// with the user's per-user PII DEK in user_admin.email_change_tokens, and
// emitting a zero-PII audit log (ADR-0024, ADR-0025).
func (s *UserService) RequestEmailChange(ctx context.Context, in RequestEmailChangeInput) (RequestEmailChangeOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if s.emailChangeTokens == nil || s.blindIndex == nil {
		return RequestEmailChangeOutput{}, fmt.Errorf("%w: email change dependencies are not configured", domain.ErrFailedPrecondition)
	}
	if in.CurrentPassword == "" {
		return RequestEmailChangeOutput{}, fmt.Errorf("%w: current_password is required", domain.ErrInvalidArgument)
	}

	normalizedNewEmail, err := domain.NormalizeAndValidateEmail(in.NewEmail)
	if err != nil {
		return RequestEmailChangeOutput{}, err
	}

	actorUser, actorSess, err := s.loadAndVerifyActor(ctx, in.Actor, now)
	if err != nil {
		return RequestEmailChangeOutput{}, err
	}
	if actorSess != nil && actorSess.Scope == domain.SessionScopeBootstrapOnboardingOnly {
		return RequestEmailChangeOutput{}, fmt.Errorf("%w: complete onboarding before changing email", domain.ErrPermissionDenied)
	}

	totpUsage, err := verifySensitiveUserReauth(
		ctx,
		s.readDB,
		s.passwords,
		s.mfa,
		s.totp,
		s.cfg.AuthPolicy,
		actorUser,
		actorSess,
		in.Actor,
		in.CurrentPassword,
		in.TOTPCode,
		false,
		now,
	)
	if err != nil {
		return RequestEmailChangeOutput{}, err
	}

	keyRec, err := s.erasureKeys.Get(ctx, s.readDB, actorUser.ID)
	if err != nil {
		return RequestEmailChangeOutput{}, fmt.Errorf("load erasure key for email change request: %w", err)
	}
	if keyRec.Status == domain.ErasureKeyStatusShredded {
		return RequestEmailChangeOutput{}, fmt.Errorf("%w: account PII key has been shredded", domain.ErrFailedPrecondition)
	}
	currentEmailBytes, err := s.erasureKeyMgr.OpenUserPIIWithRecord(ctx, keyRec, uacrypto.PIIColumnUserEmail, actorUser.ID.UUID(), actorUser.EmailEnc)
	if err != nil {
		return RequestEmailChangeOutput{}, fmt.Errorf("decrypt current user email: %w", err)
	}
	currentEmail := string(currentEmailBytes)
	if normalizedNewEmail == currentEmail {
		return RequestEmailChangeOutput{}, fmt.Errorf("%w: new email must differ from current email", domain.ErrInvalidArgument)
	}

	lookupCandidates, err := s.blindIndex.LookupUserEmailCandidates(normalizedNewEmail)
	if err != nil {
		return RequestEmailChangeOutput{}, fmt.Errorf("compute email uniqueness blind indexes: %w", err)
	}
	if _, lookupErr := s.users.GetUserByEmailBlindIndexes(ctx, s.readDB, blindIndexDigests(lookupCandidates)); lookupErr == nil {
		// Return a uniform conflict error without leaking which account holds the address.
		return RequestEmailChangeOutput{}, fmt.Errorf("%w: requested email address is unavailable", domain.ErrConflict)
	} else if !errors.Is(lookupErr, domain.ErrNotFound) {
		return RequestEmailChangeOutput{}, fmt.Errorf("check replacement email availability: %w", lookupErr)
	}

	tokenID, err := uuid.NewV7()
	if err != nil {
		return RequestEmailChangeOutput{}, fmt.Errorf("generate email change token UUIDv7: %w", err)
	}
	changeToken, err := uacrypto.GenerateOpaqueToken(uacrypto.TokenKindEmailChange)
	if err != nil {
		return RequestEmailChangeOutput{}, fmt.Errorf("generate opaque email change token: %w", err)
	}
	changeBidx, err := s.blindIndex.ComputeEmailChange(normalizedNewEmail)
	if err != nil {
		return RequestEmailChangeOutput{}, fmt.Errorf("compute email_change_tokens blind index: %w", err)
	}
	newEmailEnc, err := s.erasureKeyMgr.SealUserPIIWithRecord(
		ctx,
		keyRec,
		uacrypto.PIIColumnEmailChangeNewEmail,
		tokenID,
		[]byte(normalizedNewEmail),
	)
	if err != nil {
		return RequestEmailChangeOutput{}, fmt.Errorf("seal pending replacement email: %w", err)
	}

	tokenTTL := s.cfg.AuthPolicy.EmailVerificationTTL
	if tokenTTL <= 0 {
		tokenTTL = 24 * time.Hour
	}
	expiresAt := now.Add(tokenTTL)
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		if totpUsage != nil {
			advanced, advErr := s.mfa.AdvanceTOTPTimestep(txCtx, tx, totpUsage.credentialID, actorUser.ID, totpUsage.timestep)
			if advErr != nil {
				return advErr
			}
			if !advanced {
				return fmt.Errorf("%w: TOTP verification code has already been used", domain.ErrUnauthenticated)
			}
		}

		// Re-check email availability inside the transaction before creating the token.
		if _, dupErr := s.users.GetUserByEmailBlindIndexes(txCtx, tx, blindIndexDigests(lookupCandidates)); dupErr == nil {
			return fmt.Errorf("%w: requested email address is unavailable", domain.ErrConflict)
		} else if !errors.Is(dupErr, domain.ErrNotFound) {
			return fmt.Errorf("re-check replacement email availability: %w", dupErr)
		}

		if invErr := s.emailChangeTokens.InvalidateUnusedEmailChangeTokens(txCtx, tx, actorUser.ID, now); invErr != nil {
			return invErr
		}
		if createErr := s.emailChangeTokens.CreateEmailChangeToken(txCtx, tx, repository.EmailChangeTokenRecord{
			ID:             tokenID,
			UserID:         actorUser.ID,
			NewEmailEnc:    newEmailEnc,
			NewEmailBidx:   changeBidx.Digest[:],
			BidxKeyVersion: changeBidx.KeyVersion,
			TokenHash:      changeToken.DigestBytes(),
			ExpiresAt:      expiresAt,
			CreatedAt:      now,
		}); createErr != nil {
			return createErr
		}

		targetUUID := actorUser.ID.UUID()
		role := actorUser.Role
		return recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &actorUser.ID,
			ActorRole:      &role,
			Action:         "USER_EMAIL_CHANGE_REQUESTED",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			Metadata: map[string]any{
				"expires_at":       expiresAt.UTC().Format(time.RFC3339Nano),
				"bidx_key_version": changeBidx.KeyVersion,
			},
		})
	})
	if err != nil {
		return RequestEmailChangeOutput{}, err
	}

	if s.emailChangeNotifier != nil {
		if notifyErr := s.emailChangeNotifier.DispatchEmailChangeVerification(ctx, actorUser.ID, normalizedNewEmail, changeToken.Plaintext, expiresAt); notifyErr != nil {
			s.logger.WarnContext(ctx, "failed to dispatch email change verification token", "error", notifyErr.Error())
		}
		if noticeErr := s.emailChangeNotifier.DispatchEmailChangeSecurityNotice(ctx, actorUser.ID, currentEmail, expiresAt); noticeErr != nil {
			s.logger.WarnContext(ctx, "failed to dispatch email change security notice", "error", noticeErr.Error())
		}
	}

	return RequestEmailChangeOutput{
		PendingVerification: true,
		ExpiresAt:           expiresAt,
		ServiceVersion:      s.version,
	}, nil
}

// ConfirmEmailChange consumes a single-use email change verification token
// owned by the caller, decrypts the replacement email, updates users.email_enc,
// email_bidx, and email_verified_at using PostgreSQL 19 RETURNING OLD, NEW,
// records a zero-PII audit log, and emits user.profile.rectified (ADR-0001,
// ADR-0024, ADR-0025).
func (s *UserService) ConfirmEmailChange(ctx context.Context, in ConfirmEmailChangeInput) (ConfirmEmailChangeOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if s.emailChangeTokens == nil || s.blindIndex == nil {
		return ConfirmEmailChangeOutput{}, fmt.Errorf("%w: email change dependencies are not configured", domain.ErrFailedPrecondition)
	}
	if strings.TrimSpace(in.ChangeToken) == "" {
		return ConfirmEmailChangeOutput{}, fmt.Errorf("%w: change_token is required", domain.ErrInvalidArgument)
	}
	tokenDigest, err := uacrypto.HashOpaqueToken(in.ChangeToken)
	if err != nil {
		return ConfirmEmailChangeOutput{}, fmt.Errorf("%w: email change token is invalid", domain.ErrUnauthenticated)
	}

	actorUser, actorSess, err := s.loadAndVerifyActor(ctx, in.Actor, now)
	if err != nil {
		return ConfirmEmailChangeOutput{}, err
	}
	if actorSess != nil && actorSess.Scope == domain.SessionScopeBootstrapOnboardingOnly {
		return ConfirmEmailChangeOutput{}, fmt.Errorf("%w: complete onboarding before confirming email change", domain.ErrPermissionDenied)
	}

	var profile domain.User
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		tokenRec, consumeErr := s.emailChangeTokens.ConsumeEmailChangeTokenForUser(txCtx, tx, actorUser.ID, tokenDigest[:], now)
		if consumeErr != nil {
			if errors.Is(consumeErr, domain.ErrNotFound) {
				return fmt.Errorf("%w: email change token is invalid or expired", domain.ErrUnauthenticated)
			}
			return consumeErr
		}

		keyRec, keyErr := s.erasureKeys.Get(txCtx, tx, actorUser.ID)
		if keyErr != nil {
			return fmt.Errorf("load erasure key for email change confirmation: %w", keyErr)
		}
		if keyRec.Status == domain.ErasureKeyStatusShredded {
			return fmt.Errorf("%w: account PII key has been shredded", domain.ErrFailedPrecondition)
		}

		plainNewEmail, openErr := s.erasureKeyMgr.OpenUserPIIWithRecord(
			txCtx,
			keyRec,
			uacrypto.PIIColumnEmailChangeNewEmail,
			tokenRec.ID,
			tokenRec.NewEmailEnc,
		)
		if openErr != nil {
			return fmt.Errorf("decrypt pending replacement email: %w", openErr)
		}
		normalizedNewEmail, valErr := domain.NormalizeAndValidateEmail(string(plainNewEmail))
		if valErr != nil {
			return valErr
		}

		lookupCandidates, bidxErr := s.blindIndex.LookupUserEmailCandidates(normalizedNewEmail)
		if bidxErr != nil {
			return fmt.Errorf("compute replacement email blind index candidates: %w", bidxErr)
		}
		if existing, lookupErr := s.users.GetUserByEmailBlindIndexes(txCtx, tx, blindIndexDigests(lookupCandidates)); lookupErr == nil {
			if existing.ID != actorUser.ID {
				return fmt.Errorf("%w: requested email address is unavailable", domain.ErrConflict)
			}
		} else if !errors.Is(lookupErr, domain.ErrNotFound) {
			return fmt.Errorf("check replacement email availability on confirm: %w", lookupErr)
		}

		userEmailBidx, computeErr := s.blindIndex.ComputeUserEmail(normalizedNewEmail)
		if computeErr != nil {
			return fmt.Errorf("compute users.email_bidx: %w", computeErr)
		}
		if userEmailBidx.KeyVersion > math.MaxInt16 {
			return fmt.Errorf("blind-index key version %d exceeds SMALLINT bounds", userEmailBidx.KeyVersion)
		}
		bidxKeyVersion := int16(userEmailBidx.KeyVersion)
		newEmailEnc, sealErr := s.erasureKeyMgr.SealUserPIIWithRecord(
			txCtx,
			keyRec,
			uacrypto.PIIColumnUserEmail,
			actorUser.ID.UUID(),
			[]byte(normalizedNewEmail),
		)
		if sealErr != nil {
			return fmt.Errorf("seal rectified users.email_enc: %w", sealErr)
		}

		tr, updErr := s.users.UpdateUserEmail(
			txCtx,
			tx,
			actorUser.ID,
			newEmailEnc,
			userEmailBidx.Digest[:],
			userEmailBidx.KeyVersion,
			now,
			now,
		)
		if updErr != nil {
			return updErr
		}

		actorUser.EmailEnc = newEmailEnc
		actorUser.EmailBidx = userEmailBidx.Digest[:]
		actorUser.BidxKeyVersion = bidxKeyVersion
		actorUser.EmailVerifiedAt = tr.New.EmailVerifiedAt
		actorUser.UpdatedAt = now

		var decErr error
		profile, decErr = decryptStoredUser(txCtx, tx, s.erasureKeys, s.erasureKeyMgr, actorUser)
		if decErr != nil {
			return decErr
		}

		targetUUID := actorUser.ID.UUID()
		role := tr.New.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &actorUser.ID,
			ActorRole:      &role,
			Action:         "USER_EMAIL_RECTIFIED",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       tr.Old.ToAuditMap(),
			NewState:       tr.New.ToAuditMap(),
			Metadata: map[string]any{
				"email_changed":        true,
				"display_name_changed": false,
				"bidx_key_version":     userEmailBidx.KeyVersion,
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserProfileRectified, s.version, corrID, now, &useradminv1.UserProfileRectifiedEvent{
			UserId:             &commonv1.Uuid{Value: actorUser.ID.String()},
			EmailChanged:       true,
			DisplayNameChanged: false,
			RectifiedAt:        timestamppb.New(now),
		})
	})
	if err != nil {
		return ConfirmEmailChangeOutput{}, err
	}

	return ConfirmEmailChangeOutput{
		User:           profile,
		ServiceVersion: s.version,
	}, nil
}

// EnrollTOTP generates a new encrypted pending TOTP credential in
// user_admin.mfa_credentials and returns a one-time otpauth:// provisioning URI.
// Permitted in FULL and BOOTSTRAP_ONBOARDING_ONLY scopes (ADR-0010, ADR-0017).
func (s *UserService) EnrollTOTP(ctx context.Context, in EnrollTOTPInput) (EnrollTOTPOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	actorUser, actorSess, err := s.loadAndVerifyActor(ctx, in.Actor, now)
	if err != nil {
		return EnrollTOTPOutput{}, err
	}
	if actorUser.Status.RequiresPrivacyOnlyScope() || (actorSess != nil && actorSess.Scope == domain.SessionScopePrivacyOnly) {
		return EnrollTOTPOutput{}, fmt.Errorf("%w: MFA enrollment is unavailable during PRIVACY_ONLY scope", domain.ErrPermissionDenied)
	}

	profile, err := decryptStoredUser(ctx, s.readDB, s.erasureKeys, s.erasureKeyMgr, actorUser)
	if err != nil {
		return EnrollTOTPOutput{}, err
	}
	accountLabel := profile.Email
	if strings.TrimSpace(accountLabel) == "" {
		accountLabel = actorUser.ID.String()
	}

	enrollment, err := s.totp.Enroll(ctx, actorUser.ID, uuid.Nil, accountLabel)
	if err != nil {
		return EnrollTOTPOutput{}, fmt.Errorf("generate TOTP enrollment: %w", err)
	}

	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		if delErr := s.mfa.DeletePendingTOTPCredentials(txCtx, tx, actorUser.ID); delErr != nil {
			return delErr
		}
		if createErr := s.mfa.CreateMFACredential(txCtx, tx, repository.StoredMFACredential{
			ID:              enrollment.CredentialID,
			UserID:          actorUser.ID,
			Method:          domain.MFAMethodTOTP,
			EncryptedSecret: enrollment.EncryptedSecret,
			CreatedAt:       now,
		}); createErr != nil {
			return createErr
		}

		role := actorUser.Role
		return recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &actorUser.ID,
			ActorRole:      &role,
			Action:         "MFA_TOTP_ENROLLMENT_STARTED",
			TargetType:     "mfa_credential",
			TargetID:       &enrollment.CredentialID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			Metadata: map[string]any{
				"method": string(domain.MFAMethodTOTP),
			},
		})
	})
	if err != nil {
		return EnrollTOTPOutput{}, err
	}

	return EnrollTOTPOutput{
		CredentialID:   enrollment.CredentialID,
		OTPAuthURI:     enrollment.OtpauthURI,
		ServiceVersion: s.version,
	}, nil
}

// ConfirmTOTP verifies the initial 6-digit RFC 6238 code against a pending TOTP
// credential, activates MFA, generates single-use recovery codes, and upgrades
// a BOOTSTRAP_ONBOARDING_ONLY session to FULL once password rotation is also
// complete (ADR-0010, ADR-0017, ADR-0018).
func (s *UserService) ConfirmTOTP(ctx context.Context, in ConfirmTOTPInput) (ConfirmTOTPOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.CredentialID.IsNil() {
		return ConfirmTOTPOutput{}, fmt.Errorf("%w: credential_id must not be nil", domain.ErrInvalidArgument)
	}
	actorUser, actorSess, err := s.loadAndVerifyActor(ctx, in.Actor, now)
	if err != nil {
		return ConfirmTOTPOutput{}, err
	}
	if actorUser.Status.RequiresPrivacyOnlyScope() || (actorSess != nil && actorSess.Scope == domain.SessionScopePrivacyOnly) {
		return ConfirmTOTPOutput{}, fmt.Errorf("%w: MFA confirmation is unavailable during PRIVACY_ONLY scope", domain.ErrPermissionDenied)
	}

	cred, err := s.mfa.GetMFACredentialByID(ctx, s.readDB, in.CredentialID, actorUser.ID)
	if err != nil {
		return ConfirmTOTPOutput{}, err
	}
	if cred.Method != domain.MFAMethodTOTP {
		return ConfirmTOTPOutput{}, fmt.Errorf("%w: credential is not a TOTP factor", domain.ErrInvalidArgument)
	}
	if cred.VerifiedAt != nil {
		return ConfirmTOTPOutput{}, fmt.Errorf("%w: TOTP credential is already confirmed", domain.ErrFailedPrecondition)
	}

	step, err := s.totp.VerifyCode(ctx, actorUser.ID, cred.ID, cred.EncryptedSecret, in.TOTPCode, nil, now)
	if err != nil {
		return ConfirmTOTPOutput{}, fmt.Errorf("%w: invalid TOTP verification code", domain.ErrUnauthenticated)
	}

	generatedCodes, err := s.recoveryCodes.Generate(ctx, actorUser.ID, uacrypto.DefaultRecoveryCodeCount)
	if err != nil {
		return ConfirmTOTPOutput{}, fmt.Errorf("generate MFA recovery codes: %w", err)
	}

	var (
		upgradedTokens *AuthTokens
		graduatedFull  bool
		activeCount    int64
	)

	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		confirmed, confErr := s.mfa.ConfirmTOTPCredential(txCtx, tx, cred.ID, actorUser.ID, step, now)
		if confErr != nil {
			return confErr
		}
		if !confirmed {
			return fmt.Errorf("%w: TOTP credential is no longer pending", domain.ErrFailedPrecondition)
		}

		tr, updErr := s.users.SetMFAEnabled(txCtx, tx, actorUser.ID, true, now)
		if updErr != nil {
			return updErr
		}
		if repErr := s.mfa.ReplaceRecoveryCodes(txCtx, tx, actorUser.ID, generatedCodes.Records); repErr != nil {
			return repErr
		}

		role := tr.New.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &actorUser.ID,
			ActorRole:      &role,
			Action:         "MFA_TOTP_CONFIRMED",
			TargetType:     "mfa_credential",
			TargetID:       &cred.ID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       tr.Old.ToAuditMap(),
			NewState:       tr.New.ToAuditMap(),
			Metadata: map[string]any{
				"method":      string(domain.MFAMethodTOTP),
				"codes_count": len(generatedCodes.Records),
			},
		}); auditErr != nil {
			return auditErr
		}

		upgradedTokens, graduatedFull, activeCount, err = s.maybeGraduateOnboardingSessionTx(txCtx, tx, actorUser, tr.New, actorSess, corrID, now)
		return err
	})
	if err != nil {
		return ConfirmTOTPOutput{}, err
	}

	if graduatedFull && s.presence != nil {
		s.presence.SetActiveSessions(ctx, actorUser.Role, activeCount)
	}

	return ConfirmTOTPOutput{
		RecoveryCodes:  generatedCodes.Codes,
		UpgradedTokens: upgradedTokens,
		ServiceVersion: s.version,
	}, nil
}

// BeginWebAuthnRegistration generates W3C PublicKeyCredentialCreationOptions
// and stores a single-use server registration challenge bound to the caller's
// active session (ADR-0010, ADR-0017).
func (s *UserService) BeginWebAuthnRegistration(ctx context.Context, in BeginWebAuthnRegistrationInput) (BeginWebAuthnRegistrationOutput, error) {
	ctx, _ = resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()
	actorUser, actorSess, err := s.loadWebAuthnActor(ctx, in.Actor, now)
	if err != nil {
		return BeginWebAuthnRegistrationOutput{}, err
	}

	profile, err := decryptStoredUser(ctx, s.readDB, s.erasureKeys, s.erasureKeyMgr, actorUser)
	if err != nil {
		return BeginWebAuthnRegistrationOutput{}, err
	}

	existingCreds, err := s.mfa.ListVerifiedMFACredentials(ctx, s.readDB, actorUser.ID)
	if err != nil {
		return BeginWebAuthnRegistrationOutput{}, fmt.Errorf("list verified MFA credentials: %w", err)
	}
	var excludeIDs [][]byte
	for _, c := range existingCreds {
		if c.Method == domain.MFAMethodWebAuthn && len(c.CredentialID) > 0 {
			excludeIDs = append(excludeIDs, c.CredentialID)
		}
	}

	regChallenge, err := s.webauthn.BeginRegistration(actorUser.ID, profile.Email, profile.DisplayName, excludeIDs)
	if err != nil {
		return BeginWebAuthnRegistrationOutput{}, fmt.Errorf("begin WebAuthn registration: %w", err)
	}

	expiresAt := now.Add(s.cfg.AuthPolicy.MFAChallengeTTL)
	if err := s.challenges.PutWebAuthnChallenge(ctx, PendingWebAuthnChallenge{
		Key:       webAuthnRegistrationKey(actorSess.ID, actorUser.ID),
		UserID:    actorUser.ID,
		Challenge: regChallenge.Challenge,
		ExpiresAt: expiresAt,
	}); err != nil {
		return BeginWebAuthnRegistrationOutput{}, fmt.Errorf("store WebAuthn registration challenge: %w", err)
	}

	return BeginWebAuthnRegistrationOutput{
		OptionsJSON:    regChallenge.OptionsJSON,
		ExpiresAt:      expiresAt,
		ServiceVersion: s.version,
	}, nil
}

// RegisterWebAuthnCredential verifies a browser attestation payload against the
// single-use registration challenge, seals public_key_enc via row-bound ppenc1
// AEAD, activates MFA (issuing recovery codes if first factor), and graduates
// BOOTSTRAP_ONBOARDING_ONLY sessions to FULL once password rotation is complete.
func (s *UserService) RegisterWebAuthnCredential(ctx context.Context, in RegisterWebAuthnCredentialInput) (RegisterWebAuthnCredentialOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()
	actorUser, actorSess, err := s.loadWebAuthnActor(ctx, in.Actor, now)
	if err != nil {
		return RegisterWebAuthnCredentialOutput{}, err
	}

	expectedChallenge, err := s.challenges.ConsumeWebAuthnChallenge(ctx, webAuthnRegistrationKey(actorSess.ID, actorUser.ID), actorUser.ID, now)
	if err != nil {
		return RegisterWebAuthnCredentialOutput{}, fmt.Errorf("%w: WebAuthn registration challenge expired or missing", domain.ErrFailedPrecondition)
	}

	storedCred, err := s.webauthn.FinishRegistration(ctx, actorUser.ID, uuid.Nil, expectedChallenge, in.AttestationJSON)
	if err != nil {
		return RegisterWebAuthnCredentialOutput{}, fmt.Errorf("%w: invalid WebAuthn attestation (%w)", domain.ErrInvalidArgument, err)
	}

	var generatedCodes *uacrypto.GeneratedRecoveryCodes
	if !actorUser.MFAEnabled {
		gen, genErr := s.recoveryCodes.Generate(ctx, actorUser.ID, uacrypto.DefaultRecoveryCodeCount)
		if genErr != nil {
			return RegisterWebAuthnCredentialOutput{}, fmt.Errorf("generate MFA recovery codes: %w", genErr)
		}
		generatedCodes = &gen
	}

	var (
		upgradedTokens *AuthTokens
		graduatedFull  bool
		activeCount    int64
	)

	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		verifiedTS := now
		signCount := storedCred.SignCount
		if createErr := s.mfa.CreateMFACredential(txCtx, tx, repository.StoredMFACredential{
			ID:           storedCred.RowID,
			UserID:       actorUser.ID,
			Method:       domain.MFAMethodWebAuthn,
			CredentialID: storedCred.CredentialID,
			PublicKeyEnc: storedCred.PublicKeyEnc,
			SignCount:    &signCount,
			VerifiedAt:   &verifiedTS,
			CreatedAt:    now,
		}); createErr != nil {
			return createErr
		}

		tr, updErr := s.users.SetMFAEnabled(txCtx, tx, actorUser.ID, true, now)
		if updErr != nil {
			return updErr
		}
		if generatedCodes != nil {
			if repErr := s.mfa.ReplaceRecoveryCodes(txCtx, tx, actorUser.ID, generatedCodes.Records); repErr != nil {
				return repErr
			}
		}

		role := tr.New.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &actorUser.ID,
			ActorRole:      &role,
			Action:         "MFA_WEBAUTHN_REGISTERED",
			TargetType:     "mfa_credential",
			TargetID:       &storedCred.RowID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       tr.Old.ToAuditMap(),
			NewState:       tr.New.ToAuditMap(),
			Metadata: map[string]any{
				"method": string(domain.MFAMethodWebAuthn),
			},
		}); auditErr != nil {
			return auditErr
		}

		upgradedTokens, graduatedFull, activeCount, err = s.maybeGraduateOnboardingSessionTx(txCtx, tx, actorUser, tr.New, actorSess, corrID, now)
		return err
	})
	if err != nil {
		return RegisterWebAuthnCredentialOutput{}, err
	}

	if graduatedFull && s.presence != nil {
		s.presence.SetActiveSessions(ctx, actorUser.Role, activeCount)
	}

	var codes []string
	if generatedCodes != nil {
		codes = generatedCodes.Codes
	}
	return RegisterWebAuthnCredentialOutput{
		CredentialID:   storedCred.RowID,
		RecoveryCodes:  codes,
		UpgradedTokens: upgradedTokens,
		ServiceVersion: s.version,
	}, nil
}

// DisableMFA removes MFA credentials and backup codes after verifying the
// caller's password when environment policy permits. Unconditionally rejected
// for SYSTEM_ADMIN in cloud (and whenever role MFA is mandated by policy;
// ADR-0010, ADR-0015, ADR-0016).
func (s *UserService) DisableMFA(ctx context.Context, in DisableMFAInput) (DisableMFAOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.CurrentPassword == "" {
		return DisableMFAOutput{}, fmt.Errorf("%w: current_password is required", domain.ErrInvalidArgument)
	}
	actorUser, actorSess, err := s.loadAndVerifyActor(ctx, in.Actor, now)
	if err != nil {
		return DisableMFAOutput{}, err
	}
	if actorSess != nil && actorSess.Scope != domain.SessionScopeFull {
		return DisableMFAOutput{}, fmt.Errorf("%w: FULL session scope is required to disable MFA", domain.ErrPermissionDenied)
	}
	if actorUser.Status.RequiresPrivacyOnlyScope() {
		return DisableMFAOutput{}, fmt.Errorf("%w: MFA cannot be disabled while processing is restricted", domain.ErrPermissionDenied)
	}

	// Reject disabling MFA whenever policy mandates MFA for this role (always for SYSTEM_ADMIN in cloud).
	if (actorUser.Role == domain.RoleSystemAdmin && (s.cfg.Service.Environment.IsCloud() || s.cfg.AuthPolicy.RequireAdminMFA)) ||
		isMFARequiredForRole(actorUser.Role, s.cfg.AuthPolicy) {
		targetUUID := actorUser.ID.UUID()
		role := actorUser.Role
		_ = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error { //nolint:errcheck // best-effort audit on rejected disable
			return recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
				ActorUserID:    &actorUser.ID,
				ActorRole:      &role,
				Action:         "MFA_DISABLE_REJECTED",
				TargetType:     "user",
				TargetID:       &targetUUID,
				CorrelationID:  corrID,
				ServiceVersion: s.version,
				Metadata: map[string]any{
					"role":        string(actorUser.Role),
					"reason_code": "MANDATORY_ROLE_MFA",
				},
			})
		})
		return DisableMFAOutput{}, fmt.Errorf("%w: MFA is mandatory for role %s in this environment", domain.ErrPermissionDenied, actorUser.Role)
	}

	verifyRes, err := s.passwords.VerifyPassword(ctx, actorUser.ID, in.CurrentPassword, actorUser.PasswordHashEnc)
	if err != nil {
		return DisableMFAOutput{}, fmt.Errorf("verify password: %w", err)
	}
	if !verifyRes.Matched {
		return DisableMFAOutput{}, fmt.Errorf("%w: current password is incorrect", domain.ErrUnauthenticated)
	}

	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		if delErr := s.mfa.DeleteAllMFACredentials(txCtx, tx, actorUser.ID); delErr != nil {
			return delErr
		}
		if delErr := s.mfa.DeleteAllRecoveryCodes(txCtx, tx, actorUser.ID); delErr != nil {
			return delErr
		}
		tr, updErr := s.users.SetMFAEnabled(txCtx, tx, actorUser.ID, false, now)
		if updErr != nil {
			return updErr
		}
		targetUUID := actorUser.ID.UUID()
		role := tr.New.Role
		return recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &actorUser.ID,
			ActorRole:      &role,
			Action:         "MFA_DISABLED",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       tr.Old.ToAuditMap(),
			NewState:       tr.New.ToAuditMap(),
		})
	})
	if err != nil {
		return DisableMFAOutput{}, err
	}

	return DisableMFAOutput{
		MFAEnabled:     false,
		ServiceVersion: s.version,
	}, nil
}

// RegenerateRecoveryCodes replaces all existing MFA backup codes after password
// verification on an MFA-enabled FULL session (ADR-0010).
func (s *UserService) RegenerateRecoveryCodes(ctx context.Context, in RegenerateRecoveryCodesInput) (RegenerateRecoveryCodesOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.CurrentPassword == "" {
		return RegenerateRecoveryCodesOutput{}, fmt.Errorf("%w: current_password is required", domain.ErrInvalidArgument)
	}
	actorUser, actorSess, err := s.loadAndVerifyActor(ctx, in.Actor, now)
	if err != nil {
		return RegenerateRecoveryCodesOutput{}, err
	}
	if actorSess != nil && actorSess.Scope != domain.SessionScopeFull {
		return RegenerateRecoveryCodesOutput{}, fmt.Errorf("%w: FULL session scope is required to regenerate recovery codes", domain.ErrPermissionDenied)
	}
	if !actorUser.MFAEnabled {
		return RegenerateRecoveryCodesOutput{}, fmt.Errorf("%w: MFA must be enabled before regenerating recovery codes", domain.ErrFailedPrecondition)
	}

	verifyRes, err := s.passwords.VerifyPassword(ctx, actorUser.ID, in.CurrentPassword, actorUser.PasswordHashEnc)
	if err != nil {
		return RegenerateRecoveryCodesOutput{}, fmt.Errorf("verify password: %w", err)
	}
	if !verifyRes.Matched {
		return RegenerateRecoveryCodesOutput{}, fmt.Errorf("%w: current password is incorrect", domain.ErrUnauthenticated)
	}

	generated, err := s.recoveryCodes.Generate(ctx, actorUser.ID, uacrypto.DefaultRecoveryCodeCount)
	if err != nil {
		return RegenerateRecoveryCodesOutput{}, fmt.Errorf("generate MFA recovery codes: %w", err)
	}

	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		if repErr := s.mfa.ReplaceRecoveryCodes(txCtx, tx, actorUser.ID, generated.Records); repErr != nil {
			return repErr
		}
		targetUUID := actorUser.ID.UUID()
		role := actorUser.Role
		return recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &actorUser.ID,
			ActorRole:      &role,
			Action:         "MFA_RECOVERY_CODES_REGENERATED",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			Metadata: map[string]any{
				"codes_count": len(generated.Records),
			},
		})
	})
	if err != nil {
		return RegenerateRecoveryCodesOutput{}, err
	}

	return RegenerateRecoveryCodesOutput{
		RecoveryCodes:  generated.Codes,
		ServiceVersion: s.version,
	}, nil
}

func (s *UserService) loadWebAuthnActor(ctx context.Context, actor Actor, now time.Time) (repository.StoredUser, *repository.StoredSession, error) {
	if s.webauthn == nil {
		return repository.StoredUser{}, nil, fmt.Errorf("%w: WebAuthn engine is not configured", domain.ErrFailedPrecondition)
	}
	actorUser, actorSess, err := s.loadAndVerifyActor(ctx, actor, now)
	if err != nil {
		return repository.StoredUser{}, nil, err
	}
	if actorSess == nil {
		return repository.StoredUser{}, nil, fmt.Errorf("%w: active session_id is required for WebAuthn registration", domain.ErrUnauthenticated)
	}
	if actorUser.Status.RequiresPrivacyOnlyScope() || actorSess.Scope == domain.SessionScopePrivacyOnly {
		return repository.StoredUser{}, nil, fmt.Errorf("%w: WebAuthn registration is unavailable during PRIVACY_ONLY scope", domain.ErrPermissionDenied)
	}
	return actorUser, actorSess, nil
}

func (s *UserService) loadAndVerifyActor(ctx context.Context, actor Actor, now time.Time) (repository.StoredUser, *repository.StoredSession, error) {
	return loadAuthenticatedActor(ctx, s.readDB, s.users, s.sessions, actor, false, now)
}

// maybeGraduateOnboardingSessionTx upgrades a BOOTSTRAP_ONBOARDING_ONLY session
// to a freshly rotated MFA-verified FULL session once must_change_password is
// false and MFA is enabled (ADR-0017, ADR-0018). When must_change_password is
// still true, stamps mfa_verified_at on the onboarding session so a subsequent
// ChangePassword call can complete graduation.
func (s *UserService) maybeGraduateOnboardingSessionTx(
	txCtx context.Context,
	tx repository.DBTX,
	actorUser repository.StoredUser,
	newState repository.UserAuthState,
	actorSess *repository.StoredSession,
	corrID uuid.CorrelationID,
	now time.Time,
) (*AuthTokens, bool, int64, error) {
	if actorSess == nil {
		return nil, false, 0, nil
	}
	if actorSess.Scope != domain.SessionScopeBootstrapOnboardingOnly {
		if err := s.sessions.StampSessionMFAVerified(txCtx, tx, actorSess.ID, actorUser.ID, now); err != nil {
			return nil, false, 0, err
		}
		return nil, false, 0, nil
	}
	if newState.MustChangePassword {
		if err := s.sessions.StampSessionMFAVerified(txCtx, tx, actorSess.ID, actorUser.ID, now); err != nil {
			return nil, false, 0, err
		}
		return nil, false, 0, nil
	}

	// Both password rotation and MFA enrollment are complete: rotate the
	// onboarding session into a fresh FULL MFA-verified session within the same
	// token_family_id and emit Eco Modus user.session.started (ADR-0017, ADR-0018).
	rotated, err := s.sessions.MarkSessionRotated(txCtx, tx, actorSess.ID, now)
	if err != nil {
		return nil, false, 0, err
	}
	if !rotated {
		return nil, false, 0, fmt.Errorf("%w: onboarding session is no longer active", domain.ErrUnauthenticated)
	}

	newSessionID, err := uuid.NewV7()
	if err != nil {
		return nil, false, 0, fmt.Errorf("generate upgraded session UUIDv7: %w", err)
	}
	refreshTok, err := uacrypto.GenerateOpaqueToken(uacrypto.TokenKindRefresh)
	if err != nil {
		return nil, false, 0, fmt.Errorf("generate upgraded refresh token: %w", err)
	}

	mfaAt := now
	refreshExpiresAt := now.Add(s.cfg.JWT.RefreshTokenTTL)
	if createErr := s.sessions.CreateSession(txCtx, tx, repository.StoredSession{
		ID:               newSessionID,
		UserID:           actorUser.ID,
		TokenFamilyID:    actorSess.TokenFamilyID,
		RefreshTokenHash: refreshTok.DigestBytes(),
		Scope:            domain.SessionScopeFull,
		MFAVerifiedAt:    &mfaAt,
		UserAgentHash:    actorSess.UserAgentHash,
		LastPresenceAt:   now,
		ExpiresAt:        refreshExpiresAt,
		CreatedAt:        now,
	}); createErr != nil {
		return nil, false, 0, createErr
	}

	signedJWT, err := s.jwt.SignAccessToken(uacrypto.AccessTokenInput{
		UserID:    actorUser.ID,
		Role:      newState.Role,
		SessionID: newSessionID,
		Scope:     domain.SessionScopeFull,
		MFA:       true,
		MFAAt:     &mfaAt,
	})
	if err != nil {
		return nil, false, 0, fmt.Errorf("mint upgraded access token: %w", err)
	}

	action := "AUTH_ONBOARDING_COMPLETED"
	if newState.Role == domain.RoleSystemAdmin {
		action = "SYSTEM_ADMIN_ONBOARDING_COMPLETED"
	}
	role := newState.Role
	if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
		ActorUserID:    &actorUser.ID,
		ActorRole:      &role,
		Action:         action,
		TargetType:     "session",
		TargetID:       &newSessionID,
		CorrelationID:  corrID,
		ServiceVersion: s.version,
		Metadata: map[string]any{
			"session_scope":   string(domain.SessionScopeFull),
			"mfa_verified_at": mfaAt.Format(time.RFC3339Nano),
		},
	}); auditErr != nil {
		return nil, false, 0, auditErr
	}

	activeCount, err := s.sessions.CountActivePresenceByRole(txCtx, tx, newState.Role, now.Add(-s.presenceTTL()), now)
	if err != nil {
		return nil, false, 0, err
	}
	if err := enqueueSessionStartedEvent(txCtx, s.outbox, tx, s.version, corrID, newSessionID, actorUser.ID, newState.Role, now.Add(s.presenceTTL()), activeCount, now); err != nil {
		return nil, false, 0, err
	}

	return &AuthTokens{
		AccessToken:           signedJWT.Token,
		AccessTokenExpiresAt:  signedJWT.ExpiresAt,
		RefreshToken:          refreshTok.Plaintext,
		RefreshTokenExpiresAt: refreshExpiresAt,
		SessionID:             newSessionID,
		Scope:                 domain.SessionScopeFull,
	}, true, activeCount, nil
}
