// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcrypto "github.com/ladrost/princesspink/libs/crypto"
	"github.com/ladrost/princesspink/libs/logging"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	uacrypto "github.com/ladrost/princesspink/services/user-admin/internal/crypto"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

const (
	// Exponential lockout doubling caps at 16x base duration (2^4).
	maxProgressiveLockoutShift = 4

	// Progressive failed-login lockouts are capped at 24 hours.
	maxProgressiveLockoutDuration = 24 * time.Hour

	// Non-PII placeholder returned when a SYSTEM_ADMIN inspects an irreversibly
	// crypto-shredded GDPR Art. 17 tombstone (ADR-0025).
	deletedUserDisplayName = "Deleted User"
)

// runTx executes fn inside a ReadCommitted PostgreSQL transaction via tr and
// passes the transaction as a [repository.DBTX].
func runTx(ctx context.Context, tr Transactor, fn func(txCtx context.Context, db repository.DBTX) error) error {
	return tr.WithTx(ctx, pgx.ReadCommitted, func(txCtx context.Context, tx pgx.Tx) error {
		return fn(txCtx, tx)
	})
}

// resolveServiceDefaults normalizes optional runtime dependencies shared by
// [AuthService] and [UserService].
func resolveServiceDefaults(
	challenges ChallengeStore,
	logger *slog.Logger,
	nowFn func() time.Time,
	serviceVersion string,
) (ChallengeStore, *slog.Logger, func() time.Time, string) {
	if challenges == nil {
		challenges = NewMemoryChallengeStore(DefaultMaxPendingChallenges)
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	version := strings.TrimSpace(serviceVersion)
	if version == "" {
		version = "0.1.0"
	}
	return challenges, logger, nowFn, version
}

// recordAudit appends entry via audit inside db, discarding the generated
// audit row ID when the caller only requires atomicity.
func recordAudit(ctx context.Context, audit AuditWriter, db repository.DBTX, entry domain.AuditEntry) error {
	_, err := audit.Record(ctx, db, entry)
	return err
}

// isMFARequiredForRole reports whether policy mandates MFA for role (ADR-0010,
// ADR-0015, ADR-0016, ADR-0017).
func isMFARequiredForRole(role domain.Role, policy svccfg.AuthPolicyConfig) bool {
	switch role {
	case domain.RoleSystemAdmin:
		return policy.RequireAdminMFA
	case domain.RoleGameMaster:
		return policy.RequireGMMFA
	case domain.RoleScientist:
		return policy.RequireScientistMFA
	default:
		return false
	}
}

// shouldPrewarmEcoRole reports whether entering an interactive MFA challenge for
// role in FULL scope should emit an Eco Modus user.session.prewarming signal
// (ADR-0018). SYSTEM_ADMIN operates strictly on Always-On Tier 0 / private
// sysadmin so it never triggers gameplay/statistics pre-warming.
func shouldPrewarmEcoRole(role domain.Role, scope domain.SessionScope) bool {
	if scope != domain.SessionScopeFull {
		return false
	}
	switch role {
	case domain.RoleScientist, domain.RolePlayer, domain.RoleGameMaster:
		return true
	default:
		return false
	}
}

// computeProgressiveLockoutDuration calculates the exponential lockout window
// once failedAttempts reaches or exceeds maxAttempts: base * 2^(min(excess, 4))
// capped at 24h (ADR-0010).
func computeProgressiveLockoutDuration(failedAttempts, maxAttempts int16, base time.Duration) time.Duration {
	if failedAttempts < maxAttempts || base <= 0 {
		return 0
	}
	excess := min(int(failedAttempts-maxAttempts), maxProgressiveLockoutShift)
	dur := base
	for range excess {
		if dur > maxProgressiveLockoutDuration/2 {
			return maxProgressiveLockoutDuration
		}
		dur *= 2
	}
	if dur > maxProgressiveLockoutDuration {
		return maxProgressiveLockoutDuration
	}
	return dur
}

// resolveCorrelationID extracts or generates a valid RFC 9562 UUIDv7
// correlation identifier and attaches it to ctx for structured logging.
func resolveCorrelationID(ctx context.Context, explicit uuid.CorrelationID) (context.Context, uuid.CorrelationID) {
	if !explicit.IsNil() {
		return logging.WithCorrelationID(ctx, explicit), explicit
	}
	if existing, ok := logging.CorrelationIDFromContext(ctx); ok {
		return ctx, existing
	}
	if generated, err := uuid.NewCorrelationID(); err == nil {
		return logging.WithCorrelationID(ctx, generated), generated
	}
	return ctx, uuid.CorrelationID{}
}

// keyUserAgentHash converts an optional caller-provided client User-Agent
// digest (or raw bytes) into the exact 0- or 48-byte HMAC-SHA-384 slice
// required by user_admin.sessions.user_agent_hash.
func keyUserAgentHash(bidx *uacrypto.BlindIndexer, raw []byte) ([]byte, error) {
	if len(raw) == 0 {
		return []byte{}, nil
	}
	if bidx == nil {
		return nil, fmt.Errorf("%w: blind indexer is not initialized", domain.ErrFailedPrecondition)
	}
	digest, err := bidx.HashUserAgent(hex.EncodeToString(raw))
	if err != nil {
		return nil, fmt.Errorf("hash user_agent_hash: %w", err)
	}
	out := make([]byte, len(digest))
	copy(out, digest[:])
	return out, nil
}

// blindIndexDigests extracts raw 48-byte digest slices from candidate results
// for PostgreSQL ANY($1) blind-index lookups.
func blindIndexDigests(results []sharedcrypto.BlindIndexResult) [][]byte {
	out := make([][]byte, 0, len(results))
	for _, r := range results {
		cp := make([]byte, len(r.Digest))
		copy(cp, r.Digest[:])
		out = append(out, cp)
	}
	return out
}

// decryptStoredUser decrypts email_enc and display_name_enc for stored using
// the user's per-user PII DEK record from erasureKeys (ADR-0025). When the user
// is irreversibly DELETED / SHREDDED, returns the safe non-PII tombstone view.
func decryptStoredUser(
	ctx context.Context,
	db repository.DBTX,
	erasureKeys UserErasureKeyTxStore,
	keyMgr *uacrypto.UserErasureKeyManager,
	stored repository.StoredUser,
) (domain.User, error) {
	user := domain.User{
		ID:                  stored.ID,
		Role:                stored.Role,
		Status:              stored.Status,
		ErasedAt:            stored.ErasedAt,
		MustChangePassword:  stored.MustChangePassword,
		MFAEnabled:          stored.MFAEnabled,
		EmailVerifiedAt:     stored.EmailVerifiedAt,
		FailedLoginAttempts: stored.FailedLoginAttempts,
		LockedUntil:         stored.LockedUntil,
		CreatedAt:           stored.CreatedAt,
		UpdatedAt:           stored.UpdatedAt,
	}

	if stored.Status == domain.AccountStatusDeleted {
		user.DisplayName = deletedUserDisplayName
		return user, nil
	}

	keyRec, err := erasureKeys.Get(ctx, db, stored.ID)
	if err != nil {
		return domain.User{}, fmt.Errorf("load user erasure key: %w", err)
	}
	if keyRec.Status == domain.ErasureKeyStatusShredded {
		user.DisplayName = deletedUserDisplayName
		return user, nil
	}

	emailBytes, err := keyMgr.OpenUserPIIWithRecord(ctx, keyRec, uacrypto.PIIColumnUserEmail, stored.ID.UUID(), stored.EmailEnc)
	if err != nil {
		if errors.Is(err, uacrypto.ErrUserKeyShredded) {
			user.DisplayName = deletedUserDisplayName
			return user, nil
		}
		return domain.User{}, fmt.Errorf("decrypt users.email_enc: %w", err)
	}
	displayBytes, err := keyMgr.OpenUserPIIWithRecord(ctx, keyRec, uacrypto.PIIColumnUserDisplayName, stored.ID.UUID(), stored.DisplayNameEnc)
	if err != nil {
		if errors.Is(err, uacrypto.ErrUserKeyShredded) {
			user.DisplayName = deletedUserDisplayName
			return user, nil
		}
		return domain.User{}, fmt.Errorf("decrypt users.display_name_enc: %w", err)
	}
	user.Email = string(emailBytes)
	user.DisplayName = string(displayBytes)
	return user, nil
}

// sealOptionalIPPrefix normalizes and encrypts ipPrefix under userID's per-user
// PII DEK bound to sessionID (ADR-0024, ADR-0025). Empty input returns nil.
func sealOptionalIPPrefix(
	ctx context.Context,
	db repository.DBTX,
	erasureKeys UserErasureKeyTxStore,
	keyMgr *uacrypto.UserErasureKeyManager,
	userID uuid.UserID,
	sessionID uuid.UUID,
	rawIPPrefix string,
) ([]byte, error) {
	normalized, err := domain.NormalizeAndValidateIPPrefix(rawIPPrefix)
	if err != nil {
		return nil, err
	}
	if normalized == "" {
		return nil, nil
	}
	keyRec, err := erasureKeys.Get(ctx, db, userID)
	if err != nil {
		return nil, fmt.Errorf("load erasure key for session ip_prefix: %w", err)
	}
	ct, err := keyMgr.SealUserPIIWithRecord(ctx, keyRec, uacrypto.PIIColumnSessionIPPrefix, sessionID, []byte(normalized))
	if err != nil {
		return nil, fmt.Errorf("encrypt sessions.ip_prefix_enc: %w", err)
	}
	return ct, nil
}

// domainRoleToProto converts a domain [domain.Role] to its wire [commonv1.Role] enum.
func domainRoleToProto(role domain.Role) commonv1.Role {
	switch role {
	case domain.RolePlayer:
		return commonv1.Role_ROLE_PLAYER
	case domain.RoleGameMaster:
		return commonv1.Role_ROLE_GAME_MASTER
	case domain.RoleSystemAdmin:
		return commonv1.Role_ROLE_SYSTEM_ADMIN
	case domain.RoleScientist:
		return commonv1.Role_ROLE_SCIENTIST
	default:
		return commonv1.Role_ROLE_UNSPECIFIED
	}
}

// domainStatusToProto converts a domain [domain.AccountStatus] to its wire [commonv1.AccountStatus] enum.
func domainStatusToProto(status domain.AccountStatus) commonv1.AccountStatus {
	switch status {
	case domain.AccountStatusActive:
		return commonv1.AccountStatus_ACCOUNT_STATUS_ACTIVE
	case domain.AccountStatusPendingVerification:
		return commonv1.AccountStatus_ACCOUNT_STATUS_PENDING_VERIFICATION
	case domain.AccountStatusSuspended:
		return commonv1.AccountStatus_ACCOUNT_STATUS_SUSPENDED
	case domain.AccountStatusLocked:
		return commonv1.AccountStatus_ACCOUNT_STATUS_LOCKED
	case domain.AccountStatusBanned:
		return commonv1.AccountStatus_ACCOUNT_STATUS_BANNED
	case domain.AccountStatusRestricted:
		return commonv1.AccountStatus_ACCOUNT_STATUS_RESTRICTED
	case domain.AccountStatusErasurePending:
		return commonv1.AccountStatus_ACCOUNT_STATUS_ERASURE_PENDING
	case domain.AccountStatusDeleted:
		return commonv1.AccountStatus_ACCOUNT_STATUS_DELETED
	default:
		return commonv1.AccountStatus_ACCOUNT_STATUS_UNSPECIFIED
	}
}

// extractWebAuthnAssertionCredID parses the base64url credential ID ("rawId" or
// "id") from a W3C WebAuthn assertion JSON payload to select the matching
// credential in user_admin.mfa_credentials.
func extractWebAuthnAssertionCredID(assertionJSON []byte) ([]byte, error) {
	var header struct {
		ID    string `json:"id"`
		RawID string `json:"rawId"`
	}
	if err := json.Unmarshal(assertionJSON, &header); err != nil {
		return nil, fmt.Errorf("%w: invalid webauthn assertion json", domain.ErrInvalidArgument)
	}
	rawStr := strings.TrimSpace(header.RawID)
	if rawStr == "" {
		rawStr = strings.TrimSpace(header.ID)
	}
	if rawStr == "" {
		return nil, nil
	}
	if decoded, err := base64.RawURLEncoding.DecodeString(rawStr); err == nil {
		return decoded, nil
	}
	if decoded, err := base64.URLEncoding.DecodeString(rawStr); err == nil {
		return decoded, nil
	}
	return nil, fmt.Errorf("%w: invalid webauthn assertion credential id encoding", domain.ErrInvalidArgument)
}

func findMatchingWebAuthnCredential(creds []repository.StoredMFACredential, assertionJSON []byte) (repository.StoredMFACredential, bool) {
	var webAuthnCreds []repository.StoredMFACredential
	for _, c := range creds {
		if c.Method == domain.MFAMethodWebAuthn && c.VerifiedAt != nil {
			webAuthnCreds = append(webAuthnCreds, c)
		}
	}
	if len(webAuthnCreds) == 0 {
		return repository.StoredMFACredential{}, false
	}

	targetID, err := extractWebAuthnAssertionCredID(assertionJSON)
	if err != nil {
		return repository.StoredMFACredential{}, false
	}
	if len(targetID) == 0 {
		if len(webAuthnCreds) == 1 {
			return webAuthnCreds[0], true
		}
		return repository.StoredMFACredential{}, false
	}
	for _, c := range webAuthnCreds {
		if subtle.ConstantTimeCompare(c.CredentialID, targetID) == 1 {
			return c, true
		}
	}
	return repository.StoredMFACredential{}, false
}

func collectAvailableMFAMethods(creds []repository.StoredMFACredential) []domain.MFAMethod {
	var hasTOTP, hasWebAuthn bool
	for _, c := range creds {
		if c.VerifiedAt == nil {
			continue
		}
		switch c.Method {
		case domain.MFAMethodTOTP:
			hasTOTP = true
		case domain.MFAMethodWebAuthn:
			hasWebAuthn = true
		}
	}
	var methods []domain.MFAMethod
	if hasTOTP {
		methods = append(methods, domain.MFAMethodTOTP)
	}
	if hasWebAuthn {
		methods = append(methods, domain.MFAMethodWebAuthn)
	}
	return methods
}

func toProtoUUIDList(ids []uuid.UUID) []*commonv1.Uuid {
	out := make([]*commonv1.Uuid, 0, len(ids))
	for _, id := range ids {
		out = append(out, &commonv1.Uuid{Value: id.String()})
	}
	return out
}

func clampInt32(n int64) int32 {
	if n < 0 {
		return 0
	}
	if n > math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(n)
}

func enqueueSessionStartedEvent(
	ctx context.Context,
	outbox OutboxEnqueuer,
	tx repository.DBTX,
	serviceVersion string,
	correlationID uuid.CorrelationID,
	sessionID uuid.UUID,
	userID uuid.UserID,
	role domain.Role,
	presenceExpiresAt time.Time,
	activeCount int64,
	now time.Time,
) error {
	return enqueueDomainEvent(ctx, outbox, tx, SubjectUserSessionStarted, serviceVersion, correlationID, now, &useradminv1.UserSessionStartedEvent{
		SessionId:             &commonv1.Uuid{Value: sessionID.String()},
		UserId:                &commonv1.Uuid{Value: userID.String()},
		Role:                  domainRoleToProto(role),
		PresenceExpiresAt:     timestamppb.New(presenceExpiresAt.UTC()),
		ActiveSessionsForRole: clampInt32(activeCount),
	})
}

func enqueueSessionEndedEvent(
	ctx context.Context,
	outbox OutboxEnqueuer,
	tx repository.DBTX,
	serviceVersion string,
	correlationID uuid.CorrelationID,
	sessionID uuid.UUID,
	userID uuid.UserID,
	role domain.Role,
	reason useradminv1.SessionEndReason,
	activeCount int64,
	now time.Time,
) error {
	return enqueueDomainEvent(ctx, outbox, tx, SubjectUserSessionEnded, serviceVersion, correlationID, now, &useradminv1.UserSessionEndedEvent{
		SessionId:             &commonv1.Uuid{Value: sessionID.String()},
		UserId:                &commonv1.Uuid{Value: userID.String()},
		Role:                  domainRoleToProto(role),
		Reason:                reason,
		ActiveSessionsForRole: clampInt32(activeCount),
	})
}

func enqueueSessionRevokedEvent(
	ctx context.Context,
	outbox OutboxEnqueuer,
	tx repository.DBTX,
	serviceVersion string,
	correlationID uuid.CorrelationID,
	userID uuid.UserID,
	sessionIDs []uuid.UUID,
	reason useradminv1.SessionRevocationReason,
	now time.Time,
) error {
	return enqueueDomainEvent(ctx, outbox, tx, SubjectUserSessionRevoked, serviceVersion, correlationID, now, &useradminv1.UserSessionRevokedEvent{
		UserId:        &commonv1.Uuid{Value: userID.String()},
		SessionIds:    toProtoUUIDList(sessionIDs),
		RevokedBefore: timestamppb.New(now.UTC()),
		Reason:        reason,
	})
}

type verifiedTOTPUsage struct {
	credentialID uuid.UUID
	timestep     int64
}

func isFreshMFAStepUp(
	user repository.StoredUser,
	sess *repository.StoredSession,
	actor Actor,
	stepUpMaxAge time.Duration,
	now time.Time,
) bool {
	if !user.MFAEnabled {
		return false
	}
	if stepUpMaxAge <= 0 {
		stepUpMaxAge = 5 * time.Minute
	}
	var mfaAt *time.Time
	if sess != nil {
		mfaAt = sess.MFAVerifiedAt
	} else if actor.MFAVerified {
		mfaAt = actor.MFAVerifiedAt
	}
	if mfaAt == nil {
		return false
	}
	ts := mfaAt.UTC()
	return !ts.After(now) && now.Sub(ts) <= stepUpMaxAge
}

type actorUserReader interface {
	GetUserByID(ctx context.Context, db repository.DBTX, userID uuid.UserID) (repository.StoredUser, error)
}

type actorSessionReader interface {
	GetSessionByID(ctx context.Context, db repository.DBTX, sessionID uuid.UUID) (repository.StoredSession, error)
}

func loadAuthenticatedActor(
	ctx context.Context,
	db repository.DBTX,
	users actorUserReader,
	sessions actorSessionReader,
	actor Actor,
	rejectOnboardingScope bool,
	now time.Time,
) (repository.StoredUser, *repository.StoredSession, error) {
	if actor.UserID.IsNil() {
		return repository.StoredUser{}, nil, fmt.Errorf("%w: authenticated actor user_id is required", domain.ErrUnauthenticated)
	}
	ctx = logging.WithUserID(ctx, actor.UserID)

	storedUser, err := users.GetUserByID(ctx, db, actor.UserID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return repository.StoredUser{}, nil, fmt.Errorf("%w: actor account not found", domain.ErrUnauthenticated)
		}
		return repository.StoredUser{}, nil, err
	}
	if storedUser.Status == domain.AccountStatusBanned ||
		storedUser.Status == domain.AccountStatusDeleted ||
		storedUser.Status == domain.AccountStatusSuspended ||
		storedUser.Status == domain.AccountStatusPendingVerification {
		return repository.StoredUser{}, nil, fmt.Errorf("%w: actor account is not active", domain.ErrUnauthenticated)
	}

	if actor.SessionID.IsNil() {
		return storedUser, nil, nil
	}
	sess, err := sessions.GetSessionByID(ctx, db, actor.SessionID)
	if err != nil || sess.UserID != actor.UserID || sess.RevokedAt != nil || !sess.ExpiresAt.After(now) {
		return repository.StoredUser{}, nil, fmt.Errorf("%w: active session required", domain.ErrUnauthenticated)
	}
	if rejectOnboardingScope && sess.Scope == domain.SessionScopeBootstrapOnboardingOnly {
		return repository.StoredUser{}, nil, fmt.Errorf("%w: complete onboarding before accessing GDPR privacy operations", domain.ErrPermissionDenied)
	}
	return storedUser, &sess, nil
}

type totpCredentialReader interface {
	ListVerifiedMFACredentials(ctx context.Context, db repository.DBTX, userID uuid.UserID) ([]repository.StoredMFACredential, error)
}

func verifyTOTPForUser(
	ctx context.Context,
	db repository.DBTX,
	mfa totpCredentialReader,
	totp *uacrypto.TOTPEngine,
	userID uuid.UserID,
	code string,
	now time.Time,
) (*verifiedTOTPUsage, error) {
	if mfa == nil || totp == nil {
		return nil, fmt.Errorf("%w: TOTP verification engine is not initialized", domain.ErrFailedPrecondition)
	}
	creds, err := mfa.ListVerifiedMFACredentials(ctx, db, userID)
	if err != nil {
		return nil, fmt.Errorf("list verified MFA credentials: %w", err)
	}
	for _, cred := range creds {
		if cred.Method != domain.MFAMethodTOTP || cred.VerifiedAt == nil {
			continue
		}
		step, verErr := totp.VerifyCode(ctx, userID, cred.ID, cred.EncryptedSecret, code, cred.LastUsedTimestep, now)
		if verErr == nil {
			return &verifiedTOTPUsage{
				credentialID: cred.ID,
				timestep:     step,
			}, nil
		}
	}
	return nil, fmt.Errorf("%w: invalid TOTP verification code", domain.ErrUnauthenticated)
}

func verifySensitiveUserReauth(
	ctx context.Context,
	db repository.DBTX,
	passwords *uacrypto.PasswordHasher,
	mfa totpCredentialReader,
	totp *uacrypto.TOTPEngine,
	policy svccfg.AuthPolicyConfig,
	user repository.StoredUser,
	sess *repository.StoredSession,
	actor Actor,
	currentPassword string,
	totpCode *string,
	allowFreshStepUpWithoutPassword bool,
	now time.Time,
) (*verifiedTOTPUsage, error) {
	freshMFA := isFreshMFAStepUp(user, sess, actor, policy.MFAStepUpMaxAge, now)
	trimmedTOTP := ""
	if totpCode != nil {
		trimmedTOTP = strings.TrimSpace(*totpCode)
	}

	if currentPassword != "" {
		verRes, err := passwords.VerifyPassword(ctx, user.ID, currentPassword, user.PasswordHashEnc)
		if err != nil {
			return nil, fmt.Errorf("verify current password: %w", err)
		}
		if !verRes.Matched {
			return nil, fmt.Errorf("%w: current password is incorrect", domain.ErrUnauthenticated)
		}
	} else if !allowFreshStepUpWithoutPassword || !freshMFA {
		return nil, fmt.Errorf("%w: current password or fresh MFA step-up is required", domain.ErrUnauthenticated)
	}

	if !user.MFAEnabled {
		return nil, nil
	}
	if trimmedTOTP != "" {
		return verifyTOTPForUser(ctx, db, mfa, totp, user.ID, trimmedTOTP, now)
	}
	if freshMFA {
		return nil, nil
	}
	return nil, fmt.Errorf("%w: fresh MFA step-up or TOTP code is required", domain.ErrUnauthenticated)
}

func domainConsentPurposeToProto(p domain.ConsentPurpose) useradminv1.ConsentPurpose {
	switch p {
	case domain.ConsentPurposePrivacyNoticeAcknowledged:
		return useradminv1.ConsentPurpose_CONSENT_PURPOSE_PRIVACY_NOTICE_ACKNOWLEDGED
	case domain.ConsentPurposeAgeThresholdAttested:
		return useradminv1.ConsentPurpose_CONSENT_PURPOSE_AGE_THRESHOLD_ATTESTED
	case domain.ConsentPurposeOptionalCommunityDisplay:
		return useradminv1.ConsentPurpose_CONSENT_PURPOSE_OPTIONAL_COMMUNITY_DISPLAY
	case domain.ConsentPurposeOptionalProductCommunications:
		return useradminv1.ConsentPurpose_CONSENT_PURPOSE_OPTIONAL_PRODUCT_COMMUNICATIONS
	default:
		return useradminv1.ConsentPurpose_CONSENT_PURPOSE_UNSPECIFIED
	}
}
