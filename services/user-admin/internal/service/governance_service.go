// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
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
	defaultPromotionPageSize = 25
	defaultPromotionTTL      = 168 * time.Hour
)

type alreadySealedInTxError struct {
	state domain.SystemState
}

func (e alreadySealedInTxError) Error() string {
	return domain.ErrBootstrapAlreadySealed.Error()
}

var errPromotionExpiredInTx = errors.New("gm promotion request expired")

// RoleGovernanceServiceDeps bundles dependencies for [NewRoleGovernanceService].
type RoleGovernanceServiceDeps struct {
	// Config holds validated user-admin runtime configuration.
	Config svccfg.Config

	// ServiceVersion is the embedded user-admin build SemVer.
	ServiceVersion string

	// ReadDB is the non-transactional read pool (nil permitted for in-memory tests).
	ReadDB repository.DBTX

	// Transactor executes atomic PostgreSQL transactions (including SERIALIZABLE bootstrap).
	Transactor Transactor

	// Users persists and queries encrypted user_admin.users rows.
	Users GovernanceUserStore

	// ErasureKeys reads and creates per-user user_admin.user_erasure_keys rows.
	ErasureKeys UserErasureKeyTxStore

	// Governance persists user_admin.{system_state,gm_promotion_requests,user_bans}.
	Governance GovernanceStore

	// EcoPolicies optionally seeds singleton user_admin.eco_mode_policies during bootstrap.
	EcoPolicies EcoPolicyStore

	// Groups provides PauseActiveGroupsForGM, ReassignPausedGroupGM, and ArchivePausedGroup.
	Groups GroupGovernanceStore

	// Sessions validates actor sessions and revokes all user sessions immediately.
	Sessions GovernanceSessionStore

	// MFA deletes MFA credentials and recovery codes during break-glass recovery.
	MFA GovernanceMFAStore

	// Tokens invalidates unused password reset tokens when banning a user.
	Tokens GovernanceTokenInvalidator

	// Audit appends immutable zero-PII records into user_admin.audit_logs.
	Audit AuditWriter

	// Outbox enqueues USERS_GOVERNANCE events into user_admin.outbox_events.
	Outbox OutboxEnqueuer

	// Passwords hashes bootstrap passwords via OWASP Argon2id + AEAD.
	Passwords PasswordHasher

	// BlindIndex computes 48-byte HMAC-SHA-384 email blind indexes.
	BlindIndex *uacrypto.BlindIndexer

	// ErasureKeyManager seals and opens per-user encrypted PII columns.
	ErasureKeyManager *uacrypto.UserErasureKeyManager

	// CharacterVerifier optionally seals IN_GROUP transfers when archiving a PAUSED_NO_GM Group.
	CharacterVerifier CharacterOwnershipVerifier

	// Presence optionally updates bounded low-cardinality Prometheus role presence gauges.
	Presence PresenceRecorder

	// Logger writes structured non-PII service logs (defaults to discard).
	Logger *slog.Logger

	// Now overrides the UTC wall clock for deterministic testing.
	Now func() time.Time
}

// BootstrapServiceDeps bundles minimal dependencies for the ephemeral
// `user-admin bootstrap` CLI Job (ADR-0017).
type BootstrapServiceDeps struct {
	// Environment identifies the deployment tier (local, dev, staging, prod).
	Environment sharedcfg.Environment

	// DefaultEcoProfile optionally sets the initial eco_mode_policies profile.
	DefaultEcoProfile domain.EcoModeProfile

	// ServiceVersion is the embedded user-admin build SemVer.
	ServiceVersion string

	// ReadDB is the non-transactional read pool.
	ReadDB repository.DBTX

	// Transactor executes SERIALIZABLE PostgreSQL transactions.
	Transactor Transactor

	// Users inserts the initial SYSTEM_ADMIN row.
	Users GovernanceUserStore

	// ErasureKeys inserts the initial SYSTEM_ADMIN per-user erasure key row.
	ErasureKeys UserErasureKeyTxStore

	// Governance seals singleton user_admin.system_state (id = 1).
	Governance GovernanceStore

	// EcoPolicies optionally seeds singleton user_admin.eco_mode_policies (id = 1).
	EcoPolicies EcoPolicyStore

	// Audit records SYSTEM_ADMIN_BOOTSTRAPPED / BOOTSTRAP_REPLAY_REJECTED.
	Audit AuditWriter

	// Outbox enqueues system.bootstrap.completed.
	Outbox OutboxEnqueuer

	// Passwords hashes the initial bootstrap password via Argon2id + AEAD.
	Passwords PasswordHasher

	// BlindIndex computes the 48-byte HMAC-SHA-384 email blind index.
	BlindIndex *uacrypto.BlindIndexer

	// ErasureKeyManager wraps the per-user PII DEK and seals email/display_name.
	ErasureKeyManager *uacrypto.UserErasureKeyManager

	// Logger writes structured non-PII logs.
	Logger *slog.Logger

	// Now overrides the UTC wall clock.
	Now func() time.Time
}

// BreakGlassRecoveryDeps bundles minimal dependencies for the two-person
// private-cluster `user-admin admin-recover-mfa` CLI Job (ADR-0017,
// docs/SETUP.md §5.3).
type BreakGlassRecoveryDeps struct {
	// ServiceVersion is the embedded user-admin build SemVer.
	ServiceVersion string

	// PresenceTTL bounds the Eco Modus active presence query when emitting user.session.ended.
	PresenceTTL time.Duration

	// ReadDB is the non-transactional read pool.
	ReadDB repository.DBTX

	// Transactor executes atomic PostgreSQL transactions.
	Transactor Transactor

	// Users locks and resets the SYSTEM_ADMIN account.
	Users GovernanceUserStore

	// Sessions revokes all active sessions for the recovered administrator.
	Sessions GovernanceSessionStore

	// MFA deletes all stale MFA credentials and recovery codes for the recovered administrator.
	MFA GovernanceMFAStore

	// Audit records SYSTEM_ADMIN_BREAK_GLASS_MFA_RESET.
	Audit AuditWriter

	// Outbox enqueues user.session.revoked and user.session.ended.
	Outbox OutboxEnqueuer

	// Presence optionally updates low-cardinality role presence gauges.
	Presence PresenceRecorder

	// Logger writes structured non-PII logs.
	Logger *slog.Logger

	// Now overrides the UTC wall clock.
	Now func() time.Time
}

// BootstrapSystemAdminInput carries parameters for sealed initial SYSTEM_ADMIN provisioning.
type BootstrapSystemAdminInput struct {
	// Email is the initial SYSTEM_ADMIN email loaded from BOOTSTRAP_ADMIN_EMAIL_FILE.
	Email string

	// Password is the high-entropy initial password (>= 20 chars in cloud) loaded from *_FILE.
	Password string

	// DisplayName is the initial SYSTEM_ADMIN display name.
	DisplayName string

	// Environment optionally specifies the expected deployment tier (defaults to configured environment).
	Environment string

	// CorrelationID links logs, audits, and outbox events.
	CorrelationID uuid.CorrelationID

	// ForcePasswordRotation mandates first-login BOOTSTRAP_ONBOARDING_ONLY password rotation (mandatory true in cloud).
	ForcePasswordRotation bool

	// IdempotentCLI causes re-runs on an already-sealed system to succeed without
	// mutation (exit 0 for `user-admin bootstrap` Job), whereas false (gRPC)
	// rejects replays with [domain.ErrBootstrapAlreadySealed] + BOOTSTRAP_REPLAY_REJECTED audit.
	IdempotentCLI bool
}

// BootstrapSystemAdminOutput holds the sealed bootstrap result.
type BootstrapSystemAdminOutput struct {
	// AdminUserID is the sealed initial SYSTEM_ADMIN UUIDv7.
	AdminUserID uuid.UserID

	// BootstrapCompletedAt is the sealed UTC bootstrap timestamp.
	BootstrapCompletedAt time.Time

	// AlreadySealed reports whether user_admin.system_state (id = 1) was already sealed (CLI idempotent path).
	AlreadySealed bool

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// RecoverAdminMFAInput carries parameters for audited break-glass SYSTEM_ADMIN MFA recovery.
type RecoverAdminMFAInput struct {
	// AdminUserID is the target SYSTEM_ADMIN UUIDv7.
	AdminUserID uuid.UserID

	// Reason is the mandatory two-person incident ticket / approval reference.
	Reason string

	// CorrelationID links break-glass audit and session revocation events.
	CorrelationID uuid.CorrelationID
}

// RecoverAdminMFAOutput reports the outcome of break-glass MFA recovery.
type RecoverAdminMFAOutput struct {
	// AdminUserID is the recovered SYSTEM_ADMIN UUIDv7.
	AdminUserID uuid.UserID

	// RevokedSessionCount is the count of active sessions immediately revoked.
	RevokedSessionCount int32

	// RecoveredAt is the UTC timestamp of the break-glass reset.
	RecoveredAt time.Time

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// RequestGmPromotionInput carries parameters for [RoleGovernanceService.RequestGmPromotion].
type RequestGmPromotionInput struct {
	// Actor must be an ACTIVE PLAYER with FULL session scope.
	Actor Actor

	// TargetGMUserID is the existing ACTIVE GAME_MASTER asked to review the request.
	TargetGMUserID uuid.UserID

	// RequestNote is the requester's non-explicit rationale note (5..500 runes).
	RequestNote string
}

// RequestGmPromotionOutput returns the created peer GM promotion request.
type RequestGmPromotionOutput struct {
	// Request is the created PENDING promotion request.
	Request domain.GmPromotionRequest

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// CancelGmPromotionRequestInput carries parameters for [RoleGovernanceService.CancelGmPromotionRequest].
type CancelGmPromotionRequestInput struct {
	// Actor must be the requesting ACTIVE PLAYER.
	Actor Actor

	// RequestID is the PENDING promotion request UUIDv7.
	RequestID uuid.UUID
}

// CancelGmPromotionRequestOutput returns the canceled promotion request.
type CancelGmPromotionRequestOutput struct {
	// Request is the updated canceled promotion request.
	Request domain.GmPromotionRequest

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// ListGmPromotionRequestsInput carries parameters for [RoleGovernanceService.ListGmPromotionRequests].
type ListGmPromotionRequestsInput struct {
	// Actor must be an ACTIVE PLAYER (outgoing) or ACTIVE GAME_MASTER (incoming + outgoing).
	Actor Actor

	// StatusFilter optionally filters requests by lifecycle status.
	StatusFilter *domain.GmPromotionStatus

	// PageSize bounds items returned per page (clamped to [1, 100]).
	PageSize int

	// Cursor optionally provides the opaque UUIDv7 pagination cursor.
	Cursor string
}

// ListGmPromotionRequestsOutput returns cursor-paginated peer GM promotion requests.
type ListGmPromotionRequestsOutput struct {
	// Requests holds the visible decrypted promotion requests.
	Requests []domain.GmPromotionRequest

	// NextCursor is the opaque UUIDv7 cursor for the next page, if HasMore is true.
	NextCursor string

	// HasMore reports whether additional pages remain.
	HasMore bool

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// DecideGmPromotionRequestInput carries parameters for approving or rejecting a peer GM promotion request.
type DecideGmPromotionRequestInput struct {
	// Actor must be the addressed ACTIVE GAME_MASTER (respecting REQUIRE_GM_MFA).
	Actor Actor

	// RequestID is the PENDING promotion request UUIDv7.
	RequestID uuid.UUID

	// DecisionReason is an optional bounded decision rationale (0..500 runes).
	DecisionReason string
}

// ApproveGmPromotionRequestOutput returns the approved request and promoted user profile.
type ApproveGmPromotionRequestOutput struct {
	// Request is the APPROVED promotion request.
	Request domain.GmPromotionRequest

	// PromotedUser is the newly promoted GAME_MASTER profile.
	PromotedUser domain.User

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// RejectGmPromotionRequestOutput returns the rejected promotion request.
type RejectGmPromotionRequestOutput struct {
	// Request is the REJECTED promotion request.
	Request domain.GmPromotionRequest

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// NominateInitialGameMasterInput carries parameters for [RoleGovernanceService.NominateInitialGameMaster].
type NominateInitialGameMasterInput struct {
	// Actor must be an MFA-verified ACTIVE SYSTEM_ADMIN.
	Actor Actor

	// TargetPlayerUserID is the ACTIVE PLAYER nominated as the initial GAME_MASTER.
	TargetPlayerUserID uuid.UserID

	// Rationale is the mandatory governance justification.
	Rationale string
}

// NominateInitialGameMasterOutput returns the nominated GAME_MASTER profile and timestamp.
type NominateInitialGameMasterOutput struct {
	// PromotedUser is the newly nominated GAME_MASTER profile.
	PromotedUser domain.User

	// NominatedAt is the UTC nomination timestamp recorded in user_admin.system_state.
	NominatedAt time.Time

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// RevokeGameMasterRoleInput carries parameters for [RoleGovernanceService.RevokeGameMasterRole].
type RevokeGameMasterRoleInput struct {
	// Actor must be an MFA-verified ACTIVE SYSTEM_ADMIN.
	Actor Actor

	// TargetUserID is the ACTIVE GAME_MASTER reverted to PLAYER.
	TargetUserID uuid.UserID

	// Rationale is the mandatory governance justification.
	Rationale string
}

// RevokeGameMasterRoleOutput returns the reverted PLAYER profile and side-effect counts.
type RevokeGameMasterRoleOutput struct {
	// User is the reverted PLAYER profile.
	User domain.User

	// PausedGroupIDs lists all ACTIVE Groups transitioned into PAUSED_NO_GM.
	PausedGroupIDs []uuid.GroupID

	// CanceledPromotionRequestCount counts incoming PENDING promotion requests canceled.
	CanceledPromotionRequestCount int32

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// BanUserInput carries parameters for [RoleGovernanceService.BanUser].
type BanUserInput struct {
	// Actor must be an MFA-verified ACTIVE SYSTEM_ADMIN.
	Actor Actor

	// TargetUserID is the PLAYER, GAME_MASTER, or SCIENTIST account to ban (never self or SYSTEM_ADMIN).
	TargetUserID uuid.UserID

	// Reason is the mandatory administrative ban rationale.
	Reason string
}

// BanUserOutput returns the immutable ban record and immediate enforcement counts.
type BanUserOutput struct {
	// Ban is the persisted immutable user_admin.user_bans record.
	Ban domain.UserBan

	// PausedGroupIDs lists all ACTIVE Groups transitioned into PAUSED_NO_GM if target was a GM.
	PausedGroupIDs []uuid.GroupID

	// RevokedSessionCount counts active sessions immediately revoked.
	RevokedSessionCount int32

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// UnbanUserInput carries parameters for [RoleGovernanceService.UnbanUser].
type UnbanUserInput struct {
	// Actor must be an MFA-verified ACTIVE SYSTEM_ADMIN.
	Actor Actor

	// TargetUserID is the BANNED account to reinstate.
	TargetUserID uuid.UserID

	// LiftReason is the mandatory administrative rationale for lifting the ban.
	LiftReason string
}

// UnbanUserOutput returns the lifted ban record and reinstated user profile.
type UnbanUserOutput struct {
	// Ban is the updated user_admin.user_bans record with lifted_at populated.
	Ban domain.UserBan

	// User is the reinstated ACTIVE user profile (retaining PLAYER or SCIENTIST role).
	User domain.User

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// ReassignPausedGroupGMInput carries parameters for [RoleGovernanceService.ReassignPausedGroupGM].
type ReassignPausedGroupGMInput struct {
	// Actor must be an MFA-verified ACTIVE SYSTEM_ADMIN.
	Actor Actor

	// GroupID is the PAUSED_NO_GM Group to reassign.
	GroupID uuid.GroupID

	// NewGameMasterUserID is the ACTIVE GAME_MASTER assuming management of GroupID.
	NewGameMasterUserID uuid.UserID

	// Rationale is the mandatory administrative justification.
	Rationale string
}

// ReassignPausedGroupGMOutput returns the reactivated Group.
type ReassignPausedGroupGMOutput struct {
	// Group is the updated ACTIVE Group under its new GAME_MASTER.
	Group domain.Group

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// ArchivePausedGroupInput carries parameters for [RoleGovernanceService.ArchivePausedGroup].
type ArchivePausedGroupInput struct {
	// Actor must be an MFA-verified ACTIVE SYSTEM_ADMIN.
	Actor Actor

	// GroupID is the PAUSED_NO_GM Group to archive permanently.
	GroupID uuid.GroupID

	// Rationale is the mandatory administrative justification.
	Rationale string
}

// ArchivePausedGroupOutput returns the archived Group.
type ArchivePausedGroupOutput struct {
	// Group is the updated terminal ARCHIVED Group.
	Group domain.Group

	// ServiceVersion is the embedded user-admin SemVer string.
	ServiceVersion string
}

// RoleGovernanceService enforces sealed initial SYSTEM_ADMIN provisioning,
// audited break-glass MFA recovery, peer GAME_MASTER promotion, zero-GM
// initial nomination, GM revocation, user banning, and PAUSED_NO_GM Group
// recovery (ADR-0010, ADR-0017, ADR-0018, ADR-0024, ADR-0025).
type RoleGovernanceService struct {
	cfg           svccfg.Config
	version       string
	readDB        repository.DBTX
	tx            Transactor
	users         GovernanceUserStore
	erasureKeys   UserErasureKeyTxStore
	governance    GovernanceStore
	eco           EcoPolicyStore
	groups        GroupGovernanceStore
	sessions      GovernanceSessionStore
	mfa           GovernanceMFAStore
	tokens        GovernanceTokenInvalidator
	audit         AuditWriter
	outbox        OutboxEnqueuer
	passwords     PasswordHasher
	blindIndex    *uacrypto.BlindIndexer
	erasureKeyMgr *uacrypto.UserErasureKeyManager
	charVerifier  CharacterOwnershipVerifier
	presence      PresenceRecorder
	logger        *slog.Logger
	nowFn         func() time.Time
}

// NewRoleGovernanceService validates dependencies and constructs a
// [RoleGovernanceService].
func NewRoleGovernanceService(deps RoleGovernanceServiceDeps) (*RoleGovernanceService, error) {
	if deps.Transactor == nil || deps.Users == nil || deps.ErasureKeys == nil ||
		deps.Governance == nil || deps.Groups == nil || deps.Sessions == nil ||
		deps.MFA == nil || deps.Tokens == nil || deps.Audit == nil || deps.Outbox == nil ||
		deps.Passwords == nil || deps.BlindIndex == nil || deps.ErasureKeyManager == nil {
		return nil, fmt.Errorf("%w: missing required RoleGovernanceService dependencies", domain.ErrInvalidArgument)
	}
	ver := deps.ServiceVersion
	if ver == "" {
		ver = "0.0.0-dev"
	}
	logger := deps.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	nowFn := deps.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	charVerifier := deps.CharacterVerifier
	if charVerifier == nil {
		charVerifier = NewPhase1CharacterOwnershipVerifierStub(logger)
	}
	return &RoleGovernanceService{
		cfg:           deps.Config,
		version:       ver,
		readDB:        deps.ReadDB,
		tx:            deps.Transactor,
		users:         deps.Users,
		erasureKeys:   deps.ErasureKeys,
		governance:    deps.Governance,
		eco:           deps.EcoPolicies,
		groups:        deps.Groups,
		sessions:      deps.Sessions,
		mfa:           deps.MFA,
		tokens:        deps.Tokens,
		audit:         deps.Audit,
		outbox:        deps.Outbox,
		passwords:     deps.Passwords,
		blindIndex:    deps.BlindIndex,
		erasureKeyMgr: deps.ErasureKeyManager,
		charVerifier:  charVerifier,
		presence:      deps.Presence,
		logger:        logger,
		nowFn:         nowFn,
	}, nil
}

// BootstrapService executes the minimal least-privilege `user-admin bootstrap`
// CLI Job using the exact same SERIALIZABLE sealing logic as
// [RoleGovernanceService.BootstrapSystemAdmin] (ADR-0017).
type BootstrapService struct {
	env               sharedcfg.Environment
	defaultEcoProfile domain.EcoModeProfile
	version           string
	readDB            repository.DBTX
	tx                Transactor
	users             GovernanceUserStore
	erasureKeys       UserErasureKeyTxStore
	governance        GovernanceStore
	eco               EcoPolicyStore
	audit             AuditWriter
	outbox            OutboxEnqueuer
	passwords         PasswordHasher
	blindIndex        *uacrypto.BlindIndexer
	erasureKeyMgr     *uacrypto.UserErasureKeyManager
	logger            *slog.Logger
	nowFn             func() time.Time
}

// NewBootstrapService constructs a minimal [BootstrapService] for the
// ephemeral `user-admin bootstrap` CLI Job.
func NewBootstrapService(deps BootstrapServiceDeps) (*BootstrapService, error) {
	if deps.Transactor == nil || deps.Users == nil || deps.ErasureKeys == nil ||
		deps.Governance == nil || deps.Audit == nil || deps.Outbox == nil ||
		deps.Passwords == nil || deps.BlindIndex == nil || deps.ErasureKeyManager == nil {
		return nil, fmt.Errorf("%w: missing required BootstrapService dependencies", domain.ErrInvalidArgument)
	}
	env := deps.Environment
	if !env.IsValid() {
		env = sharedcfg.EnvironmentLocal
	}
	profile := deps.DefaultEcoProfile
	if !profile.IsValid() {
		profile = domain.EcoModeProfileBalanced
	}
	ver := deps.ServiceVersion
	if ver == "" {
		ver = "0.0.0-dev"
	}
	logger := deps.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	nowFn := deps.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return &BootstrapService{
		env:               env,
		defaultEcoProfile: profile,
		version:           ver,
		readDB:            deps.ReadDB,
		tx:                deps.Transactor,
		users:             deps.Users,
		erasureKeys:       deps.ErasureKeys,
		governance:        deps.Governance,
		eco:               deps.EcoPolicies,
		audit:             deps.Audit,
		outbox:            deps.Outbox,
		passwords:         deps.Passwords,
		blindIndex:        deps.BlindIndex,
		erasureKeyMgr:     deps.ErasureKeyManager,
		logger:            logger,
		nowFn:             nowFn,
	}, nil
}

// BootstrapSystemAdmin executes the sealed one-time initial SYSTEM_ADMIN setup
// transaction for the CLI bootstrap Job (ADR-0017).
func (b *BootstrapService) BootstrapSystemAdmin(ctx context.Context, in BootstrapSystemAdminInput) (BootstrapSystemAdminOutput, error) {
	return runBootstrapSystemAdmin(ctx, bootstrapCoreDeps{
		env:               b.env,
		defaultEcoProfile: b.defaultEcoProfile,
		version:           b.version,
		readDB:            b.readDB,
		tx:                b.tx,
		users:             b.users,
		erasureKeys:       b.erasureKeys,
		governance:        b.governance,
		eco:               b.eco,
		audit:             b.audit,
		outbox:            b.outbox,
		passwords:         b.passwords,
		blindIndex:        b.blindIndex,
		erasureKeyMgr:     b.erasureKeyMgr,
		logger:            b.logger,
		now:               b.nowFn().UTC(),
	}, in)
}

// BreakGlassRecoveryService executes the audited two-person private-cluster
// `user-admin admin-recover-mfa` CLI Job using the exact same recovery logic as
// [RoleGovernanceService.RecoverAdminMFA] (ADR-0017, docs/SETUP.md §5.3).
type BreakGlassRecoveryService struct {
	version     string
	presenceTTL time.Duration
	readDB      repository.DBTX
	tx          Transactor
	users       GovernanceUserStore
	sessions    GovernanceSessionStore
	mfa         GovernanceMFAStore
	audit       AuditWriter
	outbox      OutboxEnqueuer
	presence    PresenceRecorder
	logger      *slog.Logger
	nowFn       func() time.Time
}

// NewBreakGlassRecoveryService constructs a minimal [BreakGlassRecoveryService]
// for the `user-admin admin-recover-mfa` CLI Job.
func NewBreakGlassRecoveryService(deps BreakGlassRecoveryDeps) (*BreakGlassRecoveryService, error) {
	if deps.Transactor == nil || deps.Users == nil || deps.Sessions == nil ||
		deps.MFA == nil || deps.Audit == nil || deps.Outbox == nil {
		return nil, fmt.Errorf("%w: missing required BreakGlassRecoveryService dependencies", domain.ErrInvalidArgument)
	}
	ver := deps.ServiceVersion
	if ver == "" {
		ver = "0.0.0-dev"
	}
	ttl := deps.PresenceTTL
	if ttl <= 0 {
		ttl = svccfg.DefaultBreakGlassPresenceTTL
	}
	logger := deps.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	nowFn := deps.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return &BreakGlassRecoveryService{
		version:     ver,
		presenceTTL: ttl,
		readDB:      deps.ReadDB,
		tx:          deps.Transactor,
		users:       deps.Users,
		sessions:    deps.Sessions,
		mfa:         deps.MFA,
		audit:       deps.Audit,
		outbox:      deps.Outbox,
		presence:    deps.Presence,
		logger:      logger,
		nowFn:       nowFn,
	}, nil
}

// RecoverAdminMFA executes audited break-glass SYSTEM_ADMIN MFA recovery
// (docs/SETUP.md §5.3).
func (r *BreakGlassRecoveryService) RecoverAdminMFA(ctx context.Context, in RecoverAdminMFAInput) (RecoverAdminMFAOutput, error) {
	return runRecoverAdminMFA(ctx, breakGlassCoreDeps{
		version:     r.version,
		presenceTTL: r.presenceTTL,
		tx:          r.tx,
		users:       r.users,
		sessions:    r.sessions,
		mfa:         r.mfa,
		audit:       r.audit,
		outbox:      r.outbox,
		presence:    r.presence,
		logger:      r.logger,
		now:         r.nowFn().UTC(),
	}, in)
}

func (s *RoleGovernanceService) now() time.Time {
	return s.nowFn().UTC()
}

func (s *RoleGovernanceService) presenceTTL() time.Duration {
	accessTTL := s.cfg.JWT.AccessTokenTTL
	if accessTTL <= 0 {
		accessTTL = 10 * time.Minute
	}
	grace := s.cfg.AuthPolicy.SessionPresenceGrace
	if grace <= 0 {
		grace = 2 * time.Minute
	}
	return accessTTL + grace
}

func (s *RoleGovernanceService) promotionTTL() time.Duration {
	if s.cfg.AuthPolicy.GmPromotionTTL > 0 {
		return s.cfg.AuthPolicy.GmPromotionTTL
	}
	return defaultPromotionTTL
}

func (s *RoleGovernanceService) defaultEcoProfile() domain.EcoModeProfile {
	if p, err := domain.ParseEcoModeProfile(string(s.cfg.EcoMode.Profile)); err == nil {
		return p
	}
	return domain.EcoModeProfileBalanced
}

// BootstrapSystemAdmin runs a SERIALIZABLE transaction against singleton
// user_admin.system_state (id = 1) to create the sole initial exclusive
// SYSTEM_ADMIN account, record SYSTEM_ADMIN_BOOTSTRAPPED in audit_logs, and
// enqueue system.bootstrap.completed (ADR-0010, ADR-0017).
//
// When in.IdempotentCLI is true (`user-admin bootstrap` Job), re-runs after
// sealing succeed idempotently without modifying credentials. When false
// (direct gRPC call), replays fail with [domain.ErrBootstrapAlreadySealed]
// (codes.FailedPrecondition) and append a BOOTSTRAP_REPLAY_REJECTED audit entry.
func (s *RoleGovernanceService) BootstrapSystemAdmin(ctx context.Context, in BootstrapSystemAdminInput) (BootstrapSystemAdminOutput, error) {
	return runBootstrapSystemAdmin(ctx, bootstrapCoreDeps{
		env:               s.cfg.Service.Environment,
		defaultEcoProfile: s.defaultEcoProfile(),
		version:           s.version,
		readDB:            s.readDB,
		tx:                s.tx,
		users:             s.users,
		erasureKeys:       s.erasureKeys,
		governance:        s.governance,
		eco:               s.eco,
		audit:             s.audit,
		outbox:            s.outbox,
		passwords:         s.passwords,
		blindIndex:        s.blindIndex,
		erasureKeyMgr:     s.erasureKeyMgr,
		logger:            s.logger,
		now:               s.now(),
	}, in)
}

// RecoverAdminMFA performs the audited two-person private-cluster break-glass
// MFA reset on a SYSTEM_ADMIN account (ADR-0017, docs/SETUP.md §5.3).
func (s *RoleGovernanceService) RecoverAdminMFA(ctx context.Context, in RecoverAdminMFAInput) (RecoverAdminMFAOutput, error) {
	return runRecoverAdminMFA(ctx, breakGlassCoreDeps{
		version:     s.version,
		presenceTTL: s.presenceTTL(),
		tx:          s.tx,
		users:       s.users,
		sessions:    s.sessions,
		mfa:         s.mfa,
		audit:       s.audit,
		outbox:      s.outbox,
		presence:    s.presence,
		logger:      s.logger,
		now:         s.now(),
	}, in)
}

type bootstrapCoreDeps struct {
	env               sharedcfg.Environment
	defaultEcoProfile domain.EcoModeProfile
	version           string
	readDB            repository.DBTX
	tx                Transactor
	users             GovernanceUserStore
	erasureKeys       UserErasureKeyTxStore
	governance        GovernanceStore
	eco               EcoPolicyStore
	audit             AuditWriter
	outbox            OutboxEnqueuer
	passwords         PasswordHasher
	blindIndex        *uacrypto.BlindIndexer
	erasureKeyMgr     *uacrypto.UserErasureKeyManager
	logger            *slog.Logger
	now               time.Time
}

func runBootstrapSystemAdmin(ctx context.Context, deps bootstrapCoreDeps, in BootstrapSystemAdminInput) (BootstrapSystemAdminOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.CorrelationID)

	expectedEnv := deps.env
	if !expectedEnv.IsValid() {
		expectedEnv = sharedcfg.EnvironmentLocal
	}
	targetEnv := expectedEnv
	if strings.TrimSpace(in.Environment) != "" {
		parsedEnv, parseErr := sharedcfg.ParseEnvironment(in.Environment)
		if parseErr != nil {
			return BootstrapSystemAdminOutput{}, fmt.Errorf("%w: invalid bootstrap environment %q", domain.ErrInvalidArgument, in.Environment)
		}
		if parsedEnv != expectedEnv {
			return BootstrapSystemAdminOutput{}, fmt.Errorf("%w: bootstrap environment %q does not match configured environment %q", domain.ErrInvalidArgument, parsedEnv, expectedEnv)
		}
		targetEnv = parsedEnv
	}

	if targetEnv.IsCloud() && !in.ForcePasswordRotation {
		return BootstrapSystemAdminOutput{}, fmt.Errorf("%w: force_password_rotation must be true in cloud environment %q", domain.ErrInvalidArgument, targetEnv)
	}
	normEmail, err := domain.NormalizeAndValidateEmail(in.Email)
	if err != nil {
		return BootstrapSystemAdminOutput{}, err
	}
	if pwErr := domain.ValidateBootstrapPassword(in.Password, targetEnv.IsCloud()); pwErr != nil {
		return BootstrapSystemAdminOutput{}, pwErr
	}
	cleanDisplayName, err := domain.ValidateDisplayName(in.DisplayName)
	if err != nil {
		return BootstrapSystemAdminOutput{}, err
	}

	// Fast pre-check before incurring Argon2id CPU cost; the authoritative
	// singleton check still runs inside the SERIALIZABLE transaction below.
	if existing, getErr := deps.governance.GetSystemState(ctx, deps.readDB); getErr == nil {
		return handleAlreadySealedBootstrap(ctx, deps, existing, targetEnv, corrID, in.IdempotentCLI)
	} else if !errors.Is(getErr, domain.ErrNotFound) {
		return BootstrapSystemAdminOutput{}, fmt.Errorf("check system_state seal: %w", getErr)
	}

	// Compute Argon2id hash, HPKE-wrapped per-user DEK, blind index, and AEAD
	// ciphertexts outside the SERIALIZABLE transaction so KDF latency never holds DB locks.
	adminID, err := uuid.NewUserID()
	if err != nil {
		return BootstrapSystemAdminOutput{}, fmt.Errorf("generate bootstrap admin UUIDv7: %w", err)
	}
	bidxRes, err := deps.blindIndex.ComputeUserEmail(normEmail)
	if err != nil {
		return BootstrapSystemAdminOutput{}, fmt.Errorf("compute bootstrap admin email blind index: %w", err)
	}
	if bidxRes.KeyVersion > math.MaxInt16 {
		return BootstrapSystemAdminOutput{}, fmt.Errorf("blind-index key version %d exceeds SMALLINT bounds", bidxRes.KeyVersion)
	}
	bidxKeyVersion := int16(bidxRes.KeyVersion)
	pwEnc, err := deps.passwords.HashPassword(ctx, adminID, in.Password)
	if err != nil {
		return BootstrapSystemAdminOutput{}, fmt.Errorf("hash bootstrap admin password: %w", err)
	}
	keyRec, err := deps.erasureKeyMgr.GenerateWrappedUserKey(adminID)
	if err != nil {
		return BootstrapSystemAdminOutput{}, fmt.Errorf("generate bootstrap admin erasure key: %w", err)
	}
	emailEnc, err := deps.erasureKeyMgr.SealUserPIIWithRecord(ctx, keyRec, uacrypto.PIIColumnUserEmail, adminID.UUID(), []byte(normEmail))
	if err != nil {
		return BootstrapSystemAdminOutput{}, fmt.Errorf("seal bootstrap admin email: %w", err)
	}
	displayEnc, err := deps.erasureKeyMgr.SealUserPIIWithRecord(ctx, keyRec, uacrypto.PIIColumnUserDisplayName, adminID.UUID(), []byte(cleanDisplayName))
	if err != nil {
		return BootstrapSystemAdminOutput{}, fmt.Errorf("seal bootstrap admin display_name: %w", err)
	}

	mustChangePW := in.ForcePasswordRotation || targetEnv.IsCloud()
	var (
		sealedState domain.SystemState
		txErr       error
	)
	const maxSerializableRetries = 5
	for attempt := range maxSerializableRetries {
		txErr = deps.tx.WithTx(ctx, pgx.Serializable, func(txCtx context.Context, tx pgx.Tx) error {
			var db repository.DBTX
			if tx != nil {
				db = tx
			}

			if existing, getErr := deps.governance.GetSystemState(txCtx, db); getErr == nil {
				return alreadySealedInTxError{state: existing}
			} else if !errors.Is(getErr, domain.ErrNotFound) {
				return fmt.Errorf("check system_state inside serializable tx: %w", getErr)
			}

			verifiedAt := deps.now
			storedAdmin := repository.StoredUser{
				ID:                 adminID,
				EmailEnc:           emailEnc,
				EmailBidx:          bidxRes.Digest[:],
				BidxKeyVersion:     bidxKeyVersion,
				DisplayNameEnc:     displayEnc,
				Role:               domain.RoleSystemAdmin,
				Status:             domain.AccountStatusActive,
				PasswordHashEnc:    pwEnc,
				MustChangePassword: mustChangePW,
				MFAEnabled:         false,
				EmailVerifiedAt:    &verifiedAt,
				CreatedAt:          deps.now,
				UpdatedAt:          deps.now,
			}
			if createErr := deps.users.CreateUser(txCtx, db, storedAdmin); createErr != nil {
				return createErr
			}
			if keyErr := deps.erasureKeys.Create(txCtx, db, keyRec); keyErr != nil {
				return keyErr
			}

			createdState, sealErr := deps.governance.CreateSystemState(txCtx, db, domain.SystemState{
				BootstrapCompletedAt:    deps.now,
				InitialSystemAdminID:    adminID,
				BootstrapServiceVersion: deps.version,
				Environment:             string(targetEnv),
			})
			if sealErr != nil {
				return sealErr
			}
			sealedState = createdState

			if deps.eco != nil {
				if ecoErr := deps.eco.EnsureDefaultEcoModePolicy(txCtx, db, deps.defaultEcoProfile, adminID, deps.now); ecoErr != nil {
					return ecoErr
				}
			}

			targetUUID := adminID.UUID()
			newState := repository.UserAuthState{
				Role:               domain.RoleSystemAdmin,
				Status:             domain.AccountStatusActive,
				MustChangePassword: mustChangePW,
				MFAEnabled:         false,
				EmailVerifiedAt:    &verifiedAt,
			}
			if auditErr := recordAudit(txCtx, deps.audit, db, domain.AuditEntry{
				Action:         "SYSTEM_ADMIN_BOOTSTRAPPED",
				TargetType:     "user",
				TargetID:       &targetUUID,
				CorrelationID:  corrID,
				ServiceVersion: deps.version,
				NewState:       newState.ToAuditMap(),
				Metadata: map[string]any{
					"environment":             string(targetEnv),
					"initial_system_admin_id": adminID.String(),
					"bootstrap_completed_at":  sealedState.BootstrapCompletedAt.UTC().Format(time.RFC3339Nano),
					"must_change_password":    mustChangePW,
					"reason_code":             "INITIAL_SYSTEM_SETUP",
				},
			}); auditErr != nil {
				return auditErr
			}

			return enqueueDomainEvent(txCtx, deps.outbox, db, SubjectSystemBootstrapCompleted, deps.version, corrID, deps.now, &useradminv1.SystemBootstrapCompletedEvent{
				InitialSystemAdminId: &commonv1.Uuid{Value: adminID.String()},
				Environment:          string(targetEnv),
				BootstrapCompletedAt: timestamppb.New(sealedState.BootstrapCompletedAt.UTC()),
			})
		})
		if txErr == nil {
			break
		}
		if sealedInTx, ok := errors.AsType[alreadySealedInTxError](txErr); ok {
			return handleAlreadySealedBootstrap(ctx, deps, sealedInTx.state, targetEnv, corrID, in.IdempotentCLI)
		}
		if errors.Is(txErr, domain.ErrBootstrapAlreadySealed) || errors.Is(txErr, domain.ErrConflict) {
			if existing, getErr := deps.governance.GetSystemState(ctx, deps.readDB); getErr == nil {
				return handleAlreadySealedBootstrap(ctx, deps, existing, targetEnv, corrID, in.IdempotentCLI)
			}
			if attempt < maxSerializableRetries-1 {
				continue
			}
		}
		return BootstrapSystemAdminOutput{}, txErr
	}

	deps.logger.InfoContext(
		ctx,
		"SYSTEM_ADMIN_BOOTSTRAPPED",
		slog.String("initial_system_admin_id", sealedState.InitialSystemAdminID.String()),
		slog.String("environment", sealedState.Environment),
		slog.Bool("must_change_password", mustChangePW),
	)
	return BootstrapSystemAdminOutput{
		AdminUserID:          sealedState.InitialSystemAdminID,
		BootstrapCompletedAt: sealedState.BootstrapCompletedAt,
		AlreadySealed:        false,
		ServiceVersion:       deps.version,
	}, nil
}

func handleAlreadySealedBootstrap(
	ctx context.Context,
	deps bootstrapCoreDeps,
	existing domain.SystemState,
	targetEnv sharedcfg.Environment,
	corrID uuid.CorrelationID,
	idempotentCLI bool,
) (BootstrapSystemAdminOutput, error) {
	if idempotentCLI {
		deps.logger.InfoContext(
			ctx,
			"SYSTEM_ADMIN_BOOTSTRAP_ALREADY_SEALED",
			slog.String("initial_system_admin_id", existing.InitialSystemAdminID.String()),
			slog.String("environment", existing.Environment),
		)
		return BootstrapSystemAdminOutput{
			AdminUserID:          existing.InitialSystemAdminID,
			BootstrapCompletedAt: existing.BootstrapCompletedAt,
			AlreadySealed:        true,
			ServiceVersion:       deps.version,
		}, nil
	}

	targetUUID := existing.InitialSystemAdminID.UUID()
	if auditErr := runTx(ctx, deps.tx, func(txCtx context.Context, tx repository.DBTX) error {
		return recordAudit(txCtx, deps.audit, tx, domain.AuditEntry{
			Action:         "BOOTSTRAP_REPLAY_REJECTED",
			TargetType:     "system_state",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: deps.version,
			Metadata: map[string]any{
				"environment":             string(targetEnv),
				"initial_system_admin_id": existing.InitialSystemAdminID.String(),
				"reason_code":             "SYSTEM_STATE_ALREADY_SEALED",
				"error_code":              "BOOTSTRAP_REPLAY_REJECTED",
			},
		})
	}); auditErr != nil {
		deps.logger.WarnContext(ctx, "failed to record BOOTSTRAP_REPLAY_REJECTED audit", slog.String("error", auditErr.Error()))
	}

	deps.logger.WarnContext(
		ctx,
		"BOOTSTRAP_REPLAY_REJECTED",
		slog.String("environment", string(targetEnv)),
	)
	return BootstrapSystemAdminOutput{}, fmt.Errorf("%w: system bootstrap is permanently sealed", domain.ErrBootstrapAlreadySealed)
}

type breakGlassCoreDeps struct {
	version     string
	presenceTTL time.Duration
	tx          Transactor
	users       GovernanceUserStore
	sessions    GovernanceSessionStore
	mfa         GovernanceMFAStore
	audit       AuditWriter
	outbox      OutboxEnqueuer
	presence    PresenceRecorder
	logger      *slog.Logger
	now         time.Time
}

func runRecoverAdminMFA(ctx context.Context, deps breakGlassCoreDeps, in RecoverAdminMFAInput) (RecoverAdminMFAOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.CorrelationID)
	if in.AdminUserID.IsNil() {
		return RecoverAdminMFAOutput{}, fmt.Errorf("%w: admin_uuid is required", domain.ErrInvalidArgument)
	}
	cleanReason, err := domain.ValidateRequiredSafeText("reason", in.Reason, domain.MinGovernanceRationaleLength, domain.MaxGovernanceRationaleLength)
	if err != nil {
		return RecoverAdminMFAOutput{}, err
	}
	reasonDigest := sha512.Sum384([]byte(cleanReason))
	reasonSHA384 := hex.EncodeToString(reasonDigest[:])

	ctx = logging.WithUserID(ctx, in.AdminUserID)

	var (
		revokedCount int32
		revokedFull  bool
		remaining    int64
	)
	err = runTx(ctx, deps.tx, func(txCtx context.Context, tx repository.DBTX) error {
		target, getErr := deps.users.GetUserByIDForUpdate(txCtx, tx, in.AdminUserID)
		if getErr != nil {
			return getErr
		}
		if target.Role != domain.RoleSystemAdmin {
			return fmt.Errorf("%w: break-glass MFA recovery is restricted strictly to SYSTEM_ADMIN accounts", domain.ErrPermissionDenied)
		}
		if target.Status == domain.AccountStatusDeleted {
			return fmt.Errorf("%w: deleted SYSTEM_ADMIN account cannot be recovered", domain.ErrUserDeletedImmutable)
		}
		if target.Status == domain.AccountStatusBanned {
			return fmt.Errorf("%w: banned account cannot undergo break-glass MFA recovery", domain.ErrFailedPrecondition)
		}

		if delErr := deps.mfa.DeleteAllMFACredentials(txCtx, tx, target.ID); delErr != nil {
			return delErr
		}
		if delErr := deps.mfa.DeleteAllRecoveryCodes(txCtx, tx, target.ID); delErr != nil {
			return delErr
		}

		tr, resetErr := deps.users.ResetAdminMFAForBreakGlass(txCtx, tx, target.ID, deps.now)
		if resetErr != nil {
			return resetErr
		}

		summaries, revErr := deps.sessions.RevokeAllUserSessions(txCtx, tx, target.ID, "BREAK_GLASS_MFA_RESET", deps.now)
		if revErr != nil {
			return revErr
		}
		revokedCount = clampInt64ToInt32(int64(len(summaries)))

		var emitErr error
		revokedFull, remaining, emitErr = emitGovernanceSessionRevocationTx(
			txCtx,
			deps.sessions,
			deps.outbox,
			tx,
			deps.version,
			deps.presenceTTL,
			summaries,
			target.ID,
			domain.RoleSystemAdmin,
			useradminv1.SessionRevocationReason_SESSION_REVOCATION_REASON_USER_REVOKE_ALL,
			useradminv1.SessionEndReason_SESSION_END_REASON_USER_REVOKE_ALL,
			corrID,
			deps.now,
		)
		if emitErr != nil {
			return emitErr
		}

		targetUUID := target.ID.UUID()
		return recordAudit(txCtx, deps.audit, tx, domain.AuditEntry{
			Action:         "SYSTEM_ADMIN_BREAK_GLASS_MFA_RESET",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: deps.version,
			OldState:       tr.Old.ToAuditMap(),
			NewState:       tr.New.ToAuditMap(),
			Metadata: map[string]any{
				"reason_code":           "BREAK_GLASS_MFA_RESET",
				"ticket_ref_sha384":     reasonSHA384,
				"revoked_session_count": revokedCount,
			},
		})
	})
	if err != nil {
		return RecoverAdminMFAOutput{}, err
	}

	if revokedFull && deps.presence != nil {
		deps.presence.SetActiveSessions(ctx, domain.RoleSystemAdmin, remaining)
	}

	deps.logger.WarnContext(
		ctx,
		"SYSTEM_ADMIN_BREAK_GLASS_MFA_RESET",
		slog.Int("revoked_session_count", int(revokedCount)),
	)
	return RecoverAdminMFAOutput{
		AdminUserID:         in.AdminUserID,
		RevokedSessionCount: revokedCount,
		RecoveredAt:         deps.now,
		ServiceVersion:      deps.version,
	}, nil
}

// RequestGmPromotion opens a single PENDING peer promotion request from an
// active PLAYER addressed to an existing active GAME_MASTER (ADR-0010).
// SCIENTIST and SYSTEM_ADMIN accounts are unconditionally denied; self-requests
// and duplicate open requests are rejected.
func (s *RoleGovernanceService) RequestGmPromotion(ctx context.Context, in RequestGmPromotionInput) (RequestGmPromotionOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.TargetGMUserID.IsNil() {
		return RequestGmPromotionOutput{}, fmt.Errorf("%w: target_gm_user_id is required", domain.ErrInvalidArgument)
	}
	cleanNote, err := domain.ValidateRequiredSafeText("request_note", in.RequestNote, domain.MinPromotionNoteLength, domain.MaxPromotionNoteLength)
	if err != nil {
		return RequestGmPromotionOutput{}, err
	}

	actorUser, err := verifyActiveGovernanceUser(ctx, s.readDB, s.users, s.sessions, in.Actor, now)
	if err != nil {
		return RequestGmPromotionOutput{}, err
	}
	ctx = logging.WithUserID(ctx, actorUser.ID)

	switch actorUser.Role {
	case domain.RolePlayer:
	case domain.RoleGameMaster:
		return RequestGmPromotionOutput{}, fmt.Errorf("%w: account already holds GAME_MASTER role", domain.ErrFailedPrecondition)
	default:
		return RequestGmPromotionOutput{}, fmt.Errorf("%w: role %s cannot request GAME_MASTER promotion", domain.ErrPermissionDenied, actorUser.Role)
	}
	if actorUser.ID == in.TargetGMUserID {
		return RequestGmPromotionOutput{}, fmt.Errorf("%w: self-promotion to GAME_MASTER is forbidden", domain.ErrInvalidArgument)
	}

	reqID, err := uuid.NewV7()
	if err != nil {
		return RequestGmPromotionOutput{}, fmt.Errorf("generate gm_promotion_requests UUIDv7: %w", err)
	}
	expiresAt := now.Add(s.promotionTTL())

	var created domain.GmPromotionRequest
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		requester, targetGM, lockErr := s.lockUserPairInCanonicalOrder(txCtx, tx, actorUser.ID, in.TargetGMUserID)
		if lockErr != nil {
			return lockErr
		}
		if requester.Status != domain.AccountStatusActive || requester.Role != domain.RolePlayer {
			return fmt.Errorf("%w: requester must be an ACTIVE PLAYER", domain.ErrFailedPrecondition)
		}
		if targetGM.Status != domain.AccountStatusActive || targetGM.Role != domain.RoleGameMaster {
			return fmt.Errorf("%w: target must be an existing ACTIVE GAME_MASTER", domain.ErrFailedPrecondition)
		}

		// Lazily expire any stale PENDING request for this requester so the
		// partial unique index does not permanently block after expiry.
		expiredList, expErr := s.governance.ExpireStalePendingPromotionsForRequester(txCtx, tx, requester.ID, now)
		if expErr != nil {
			return expErr
		}
		for _, expTr := range expiredList {
			if recErr := s.recordExpiredPromotionTx(txCtx, tx, expTr, corrID, now); recErr != nil {
				return recErr
			}
		}

		keyRec, keyErr := s.erasureKeys.Get(txCtx, tx, requester.ID)
		if keyErr != nil {
			return fmt.Errorf("load requester erasure key: %w", keyErr)
		}
		noteEnc, sealErr := s.erasureKeyMgr.SealUserPIIWithRecord(txCtx, keyRec, uacrypto.PIIColumnGmPromotionRequestNote, reqID, []byte(cleanNote))
		if sealErr != nil {
			return fmt.Errorf("seal request_note_enc: %w", sealErr)
		}

		stored, createErr := s.governance.CreateGmPromotionRequest(txCtx, tx, repository.StoredGmPromotionRequest{
			ID:              reqID,
			RequesterUserID: requester.ID,
			TargetGMUserID:  targetGM.ID,
			Status:          domain.GmPromotionStatusPending,
			RequestNoteEnc:  noteEnc,
			ExpiresAt:       expiresAt,
			CreatedAt:       now,
		})
		if createErr != nil {
			return createErr
		}
		created = domain.GmPromotionRequest{
			ID:              stored.ID,
			RequesterUserID: stored.RequesterUserID,
			TargetGMUserID:  stored.TargetGMUserID,
			Status:          stored.Status,
			RequestNote:     cleanNote,
			DecisionReason:  stored.DecisionReason,
			DecidedAt:       stored.DecidedAt,
			ExpiresAt:       stored.ExpiresAt,
			CreatedAt:       stored.CreatedAt,
		}

		newState := repository.GmPromotionAuditState{
			RequestID:       stored.ID,
			RequesterUserID: stored.RequesterUserID,
			TargetGMUserID:  stored.TargetGMUserID,
			Status:          stored.Status,
			ExpiresAt:       stored.ExpiresAt,
		}
		role := requester.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &requester.ID,
			ActorRole:      &role,
			Action:         "GM_PROMOTION_REQUESTED",
			TargetType:     "gm_promotion_request",
			TargetID:       &stored.ID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			NewState:       newState.ToAuditMap(),
			Metadata: map[string]any{
				"requester_user_id": requester.ID.String(),
				"target_gm_user_id": targetGM.ID.String(),
				"expires_at":        stored.ExpiresAt.UTC().Format(time.RFC3339Nano),
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGmPromotionRequested, s.version, corrID, now, &useradminv1.UserGmPromotionRequestedEvent{
			RequestId:       &commonv1.Uuid{Value: stored.ID.String()},
			RequesterUserId: &commonv1.Uuid{Value: stored.RequesterUserID.String()},
			TargetGmUserId:  &commonv1.Uuid{Value: stored.TargetGMUserID.String()},
			ExpiresAt:       timestamppb.New(stored.ExpiresAt.UTC()),
		})
	})
	if err != nil {
		return RequestGmPromotionOutput{}, err
	}

	return RequestGmPromotionOutput{
		Request:        created,
		ServiceVersion: s.version,
	}, nil
}

// CancelGmPromotionRequest withdraws the caller's own PENDING peer GM
// promotion request (ADR-0010).
func (s *RoleGovernanceService) CancelGmPromotionRequest(ctx context.Context, in CancelGmPromotionRequestInput) (CancelGmPromotionRequestOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.RequestID.IsNil() {
		return CancelGmPromotionRequestOutput{}, fmt.Errorf("%w: request_id is required", domain.ErrInvalidArgument)
	}

	actorUser, err := verifyActiveGovernanceUser(ctx, s.readDB, s.users, s.sessions, in.Actor, now)
	if err != nil {
		return CancelGmPromotionRequestOutput{}, err
	}
	if !actorUser.Role.CanJoinGroups() {
		return CancelGmPromotionRequestOutput{}, fmt.Errorf("%w: role %s cannot manage GM promotion requests", domain.ErrPermissionDenied, actorUser.Role)
	}
	ctx = logging.WithUserID(ctx, actorUser.ID)

	var canceled domain.GmPromotionRequest
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		req, getErr := s.governance.GetGmPromotionRequestByIDForUpdate(txCtx, tx, in.RequestID)
		if getErr != nil {
			return getErr
		}
		if req.RequesterUserID != actorUser.ID {
			return fmt.Errorf("%w: only the requesting player may cancel this promotion request", domain.ErrPermissionDenied)
		}
		if req.Status != domain.GmPromotionStatusPending {
			return fmt.Errorf("%w: promotion request is already in terminal status %s", domain.ErrInvalidTransition, req.Status)
		}
		if !req.ExpiresAt.After(now) {
			return errPromotionExpiredInTx
		}

		tr, resErr := s.governance.ResolveGmPromotionRequest(txCtx, tx, req.ID, domain.GmPromotionStatusPending, domain.GmPromotionStatusCancelled, "", now)
		if resErr != nil {
			return resErr
		}

		role := actorUser.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &actorUser.ID,
			ActorRole:      &role,
			Action:         "GM_PROMOTION_CANCELED",
			TargetType:     "gm_promotion_request",
			TargetID:       &tr.Request.ID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       tr.Old.ToAuditMap(),
			NewState:       tr.New.ToAuditMap(),
			Metadata: map[string]any{
				"reason_code": "REQUESTER_CANCELED",
			},
		}); auditErr != nil {
			return auditErr
		}

		if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGmPromotionCanceled, s.version, corrID, now, &useradminv1.UserGmPromotionCancelledEvent{
			RequestId:       &commonv1.Uuid{Value: tr.Request.ID.String()},
			RequesterUserId: &commonv1.Uuid{Value: tr.Request.RequesterUserID.String()},
			TargetGmUserId:  &commonv1.Uuid{Value: tr.Request.TargetGMUserID.String()},
		}); enqErr != nil {
			return enqErr
		}

		var decErr error
		canceled, decErr = s.decryptGmPromotionRequest(txCtx, tx, tr.Request)
		return decErr
	})
	if errors.Is(err, errPromotionExpiredInTx) {
		s.persistSingleExpiredPromotion(ctx, in.RequestID, corrID, now)
		return CancelGmPromotionRequestOutput{}, fmt.Errorf("%w: promotion request has expired", domain.ErrFailedPrecondition)
	}
	if err != nil {
		return CancelGmPromotionRequestOutput{}, err
	}

	return CancelGmPromotionRequestOutput{
		Request:        canceled,
		ServiceVersion: s.version,
	}, nil
}

// ListGmPromotionRequests returns cursor-paginated peer GM promotion requests
// visible to the caller (outgoing for PLAYER; incoming and outgoing for
// GAME_MASTER; SCIENTIST and SYSTEM_ADMIN strictly denied; ADR-0010).
func (s *RoleGovernanceService) ListGmPromotionRequests(ctx context.Context, in ListGmPromotionRequestsInput) (ListGmPromotionRequestsOutput, error) {
	ctx, _ = resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	actorUser, err := verifyActiveGovernanceUser(ctx, s.readDB, s.users, s.sessions, in.Actor, now)
	if err != nil {
		return ListGmPromotionRequestsOutput{}, err
	}
	if !actorUser.Role.CanJoinGroups() {
		return ListGmPromotionRequestsOutput{}, fmt.Errorf("%w: role %s cannot list peer GM promotion requests", domain.ErrPermissionDenied, actorUser.Role)
	}
	if in.StatusFilter != nil && !in.StatusFilter.IsValid() {
		return ListGmPromotionRequestsOutput{}, fmt.Errorf("%w: invalid gm promotion status filter", domain.ErrInvalidArgument)
	}
	var cursor *uuid.UUID
	if trimmed := strings.TrimSpace(in.Cursor); trimmed != "" {
		parsed, parseErr := uuid.ParseNonNil(trimmed)
		if parseErr != nil {
			return ListGmPromotionRequestsOutput{}, fmt.Errorf("%w: invalid pagination cursor", domain.ErrInvalidArgument)
		}
		cursor = &parsed
	}

	pageSize := clampPageSize(in.PageSize, defaultPromotionPageSize)
	storedList, nextCursor, hasMore, err := s.governance.ListGmPromotionRequests(ctx, s.readDB, repository.GmPromotionListFilter{
		ActorUserID:     actorUser.ID,
		IncludeIncoming: actorUser.Role == domain.RoleGameMaster,
		StatusFilter:    in.StatusFilter,
		Cursor:          cursor,
		PageSize:        pageSize,
	})
	if err != nil {
		return ListGmPromotionRequestsOutput{}, err
	}

	requests := make([]domain.GmPromotionRequest, 0, len(storedList))
	for _, st := range storedList {
		dec, decErr := s.decryptGmPromotionRequest(ctx, s.readDB, st)
		if decErr != nil {
			return ListGmPromotionRequestsOutput{}, decErr
		}
		requests = append(requests, dec)
	}

	var nextCursorStr string
	if nextCursor != nil {
		nextCursorStr = nextCursor.String()
	}
	return ListGmPromotionRequestsOutput{
		Requests:       requests,
		NextCursor:     nextCursorStr,
		HasMore:        hasMore,
		ServiceVersion: s.version,
	}, nil
}

// ApproveGmPromotionRequest allows the addressed ACTIVE GAME_MASTER (enforcing
// REQUIRE_GM_MFA) to atomically promote an ACTIVE PLAYER to GAME_MASTER using
// PostgreSQL 19 RETURNING OLD, NEW and emit user.gm_promotion.approved plus
// user.role.updated (ADR-0010).
func (s *RoleGovernanceService) ApproveGmPromotionRequest(ctx context.Context, in DecideGmPromotionRequestInput) (ApproveGmPromotionRequestOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.RequestID.IsNil() {
		return ApproveGmPromotionRequestOutput{}, fmt.Errorf("%w: request_id is required", domain.ErrInvalidArgument)
	}
	cleanReason, err := domain.ValidateBoundedSafeText("decision_reason", in.DecisionReason, domain.MaxPromotionNoteLength, false)
	if err != nil {
		return ApproveGmPromotionRequestOutput{}, err
	}

	gmUser, err := verifyPeerGMActor(ctx, s.readDB, s.users, s.sessions, s.cfg.AuthPolicy, in.Actor, now)
	if err != nil {
		return ApproveGmPromotionRequestOutput{}, err
	}
	ctx = logging.WithUserID(ctx, gmUser.ID)

	var (
		approvedReq  domain.GmPromotionRequest
		promotedUser domain.User
	)
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		req, getErr := s.governance.GetGmPromotionRequestByIDForUpdate(txCtx, tx, in.RequestID)
		if getErr != nil {
			return getErr
		}
		if req.TargetGMUserID != gmUser.ID {
			return fmt.Errorf("%w: only the addressed GAME_MASTER may approve this promotion request", domain.ErrPermissionDenied)
		}
		if req.RequesterUserID == gmUser.ID {
			return fmt.Errorf("%w: self-promotion to GAME_MASTER is forbidden", domain.ErrPermissionDenied)
		}
		if req.Status != domain.GmPromotionStatusPending {
			return fmt.Errorf("%w: promotion request is already in terminal status %s", domain.ErrInvalidTransition, req.Status)
		}
		if !req.ExpiresAt.After(now) {
			return errPromotionExpiredInTx
		}

		requester, lockedGM, lockErr := s.lockUserPairInCanonicalOrder(txCtx, tx, req.RequesterUserID, gmUser.ID)
		if lockErr != nil {
			return lockErr
		}
		if lockedGM.Status != domain.AccountStatusActive || lockedGM.Role != domain.RoleGameMaster {
			return fmt.Errorf("%w: approving actor is no longer an ACTIVE GAME_MASTER", domain.ErrPermissionDenied)
		}
		if requester.Role == domain.RoleSystemAdmin {
			return fmt.Errorf("%w: SYSTEM_ADMIN role is immutable", domain.ErrSystemAdminRoleImmutable)
		}
		if requester.Role != domain.RolePlayer || requester.Status != domain.AccountStatusActive {
			return fmt.Errorf("%w: requester must be an ACTIVE PLAYER to be promoted", domain.ErrFailedPrecondition)
		}

		promTr, resErr := s.governance.ResolveGmPromotionRequest(txCtx, tx, req.ID, domain.GmPromotionStatusPending, domain.GmPromotionStatusApproved, cleanReason, now)
		if resErr != nil {
			return resErr
		}
		userTr, roleErr := s.users.UpdateUserRole(txCtx, tx, requester.ID, domain.RolePlayer, domain.RoleGameMaster, now)
		if roleErr != nil {
			return roleErr
		}
		requester.Role = domain.RoleGameMaster
		requester.UpdatedAt = now

		actorRole := lockedGM.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &lockedGM.ID,
			ActorRole:      &actorRole,
			Action:         "GM_PROMOTION_APPROVED",
			TargetType:     "gm_promotion_request",
			TargetID:       &promTr.Request.ID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       promTr.Old.ToAuditMap(),
			NewState:       promTr.New.ToAuditMap(),
			Metadata: map[string]any{
				"requester_user_id": requester.ID.String(),
				"target_gm_user_id": lockedGM.ID.String(),
			},
		}); auditErr != nil {
			return auditErr
		}

		targetUUID := requester.ID.UUID()
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &lockedGM.ID,
			ActorRole:      &actorRole,
			Action:         "USER_ROLE_UPDATED",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       userTr.Old.ToAuditMap(),
			NewState:       userTr.New.ToAuditMap(),
			Metadata: map[string]any{
				"request_id":  promTr.Request.ID.String(),
				"reason_code": "PEER_GM_PROMOTION_APPROVED",
			},
		}); auditErr != nil {
			return auditErr
		}

		if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGmPromotionApproved, s.version, corrID, now, &useradminv1.UserGmPromotionApprovedEvent{
			RequestId:         &commonv1.Uuid{Value: promTr.Request.ID.String()},
			PromotedUserId:    &commonv1.Uuid{Value: requester.ID.String()},
			ApprovingGmUserId: &commonv1.Uuid{Value: lockedGM.ID.String()},
		}); enqErr != nil {
			return enqErr
		}
		if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserRoleUpdated, s.version, corrID, now, &useradminv1.UserRoleUpdatedEvent{
			UserId:      &commonv1.Uuid{Value: requester.ID.String()},
			OldRole:     domainRoleToProto(domain.RolePlayer),
			NewRole:     domainRoleToProto(domain.RoleGameMaster),
			ActorUserId: &commonv1.Uuid{Value: lockedGM.ID.String()},
		}); enqErr != nil {
			return enqErr
		}

		var decErr error
		approvedReq, decErr = s.decryptGmPromotionRequest(txCtx, tx, promTr.Request)
		if decErr != nil {
			return decErr
		}
		promotedUser, decErr = decryptStoredUser(txCtx, tx, s.erasureKeys, s.erasureKeyMgr, requester)
		return decErr
	})
	if errors.Is(err, errPromotionExpiredInTx) {
		s.persistSingleExpiredPromotion(ctx, in.RequestID, corrID, now)
		return ApproveGmPromotionRequestOutput{}, fmt.Errorf("%w: promotion request has expired", domain.ErrFailedPrecondition)
	}
	if err != nil {
		return ApproveGmPromotionRequestOutput{}, err
	}

	s.refreshPresenceBestEffort(ctx, now, domain.RolePlayer, domain.RoleGameMaster)
	return ApproveGmPromotionRequestOutput{
		Request:        approvedReq,
		PromotedUser:   promotedUser,
		ServiceVersion: s.version,
	}, nil
}

// RejectGmPromotionRequest allows the addressed ACTIVE GAME_MASTER (enforcing
// REQUIRE_GM_MFA) to decline a PENDING peer promotion request (ADR-0010).
func (s *RoleGovernanceService) RejectGmPromotionRequest(ctx context.Context, in DecideGmPromotionRequestInput) (RejectGmPromotionRequestOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.RequestID.IsNil() {
		return RejectGmPromotionRequestOutput{}, fmt.Errorf("%w: request_id is required", domain.ErrInvalidArgument)
	}
	cleanReason, err := domain.ValidateBoundedSafeText("decision_reason", in.DecisionReason, domain.MaxPromotionNoteLength, false)
	if err != nil {
		return RejectGmPromotionRequestOutput{}, err
	}

	gmUser, err := verifyPeerGMActor(ctx, s.readDB, s.users, s.sessions, s.cfg.AuthPolicy, in.Actor, now)
	if err != nil {
		return RejectGmPromotionRequestOutput{}, err
	}
	ctx = logging.WithUserID(ctx, gmUser.ID)

	var rejected domain.GmPromotionRequest
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		req, getErr := s.governance.GetGmPromotionRequestByIDForUpdate(txCtx, tx, in.RequestID)
		if getErr != nil {
			return getErr
		}
		if req.TargetGMUserID != gmUser.ID {
			return fmt.Errorf("%w: only the addressed GAME_MASTER may reject this promotion request", domain.ErrPermissionDenied)
		}
		if req.Status != domain.GmPromotionStatusPending {
			return fmt.Errorf("%w: promotion request is already in terminal status %s", domain.ErrInvalidTransition, req.Status)
		}
		if !req.ExpiresAt.After(now) {
			return errPromotionExpiredInTx
		}

		tr, resErr := s.governance.ResolveGmPromotionRequest(txCtx, tx, req.ID, domain.GmPromotionStatusPending, domain.GmPromotionStatusRejected, cleanReason, now)
		if resErr != nil {
			return resErr
		}

		actorRole := gmUser.Role
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &gmUser.ID,
			ActorRole:      &actorRole,
			Action:         "GM_PROMOTION_REJECTED",
			TargetType:     "gm_promotion_request",
			TargetID:       &tr.Request.ID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       tr.Old.ToAuditMap(),
			NewState:       tr.New.ToAuditMap(),
			Metadata: map[string]any{
				"requester_user_id": tr.Request.RequesterUserID.String(),
				"target_gm_user_id": gmUser.ID.String(),
			},
		}); auditErr != nil {
			return auditErr
		}

		if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGmPromotionRejected, s.version, corrID, now, &useradminv1.UserGmPromotionRejectedEvent{
			RequestId:         &commonv1.Uuid{Value: tr.Request.ID.String()},
			RequesterUserId:   &commonv1.Uuid{Value: tr.Request.RequesterUserID.String()},
			RejectingGmUserId: &commonv1.Uuid{Value: gmUser.ID.String()},
		}); enqErr != nil {
			return enqErr
		}

		var decErr error
		rejected, decErr = s.decryptGmPromotionRequest(txCtx, tx, tr.Request)
		return decErr
	})
	if errors.Is(err, errPromotionExpiredInTx) {
		s.persistSingleExpiredPromotion(ctx, in.RequestID, corrID, now)
		return RejectGmPromotionRequestOutput{}, fmt.Errorf("%w: promotion request has expired", domain.ErrFailedPrecondition)
	}
	if err != nil {
		return RejectGmPromotionRequestOutput{}, err
	}

	return RejectGmPromotionRequestOutput{
		Request:        rejected,
		ServiceVersion: s.version,
	}, nil
}

// NominateInitialGameMaster allows an MFA-verified SYSTEM_ADMIN to nominate
// the first GAME_MASTER from an ACTIVE PLAYER strictly when active_gm_count == 0
// under a SELECT ... FOR UPDATE lock on user_admin.system_state (ADR-0010,
// ADR-0017, docs/SETUP.md §5.2).
func (s *RoleGovernanceService) NominateInitialGameMaster(ctx context.Context, in NominateInitialGameMasterInput) (NominateInitialGameMasterOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.TargetPlayerUserID.IsNil() {
		return NominateInitialGameMasterOutput{}, fmt.Errorf("%w: target_player_user_id is required", domain.ErrInvalidArgument)
	}
	if _, err := domain.ValidateRequiredSafeText("rationale", in.Rationale, domain.MinGovernanceRationaleLength, domain.MaxGovernanceRationaleLength); err != nil {
		return NominateInitialGameMasterOutput{}, err
	}

	adminUser, err := verifySystemAdminActor(ctx, s.readDB, s.users, s.sessions, s.cfg.AuthPolicy, in.Actor, now)
	if err != nil {
		return NominateInitialGameMasterOutput{}, err
	}
	ctx = logging.WithUserID(ctx, adminUser.ID)

	if in.TargetPlayerUserID == adminUser.ID {
		return NominateInitialGameMasterOutput{}, fmt.Errorf("%w: SYSTEM_ADMIN cannot hold GAME_MASTER role", domain.ErrSystemAdminRoleImmutable)
	}

	var promotedUser domain.User
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		// Serialize all concurrent initial-GM nominations against the singleton
		// sealed system_state row so active_gm_count == 0 is strictly atomic.
		if _, stateErr := s.governance.GetSystemStateForUpdate(txCtx, tx); stateErr != nil {
			if errors.Is(stateErr, domain.ErrNotFound) {
				return fmt.Errorf("%w: system bootstrap must be sealed before nominating an initial GAME_MASTER", domain.ErrFailedPrecondition)
			}
			return stateErr
		}

		activeGMCount, cntErr := s.users.CountActiveUsersByRole(txCtx, tx, domain.RoleGameMaster)
		if cntErr != nil {
			return cntErr
		}
		if activeGMCount > 0 {
			return fmt.Errorf("%w: initial GAME_MASTER nomination is closed while active_gm_count=%d (use peer GM promotion)", domain.ErrFailedPrecondition, activeGMCount)
		}

		target, getErr := s.users.GetUserByIDForUpdate(txCtx, tx, in.TargetPlayerUserID)
		if getErr != nil {
			return getErr
		}
		if target.Role == domain.RoleSystemAdmin {
			return fmt.Errorf("%w: SYSTEM_ADMIN cannot transition to GAME_MASTER", domain.ErrSystemAdminRoleImmutable)
		}
		if target.Status == domain.AccountStatusDeleted {
			return fmt.Errorf("%w: deleted account cannot be nominated", domain.ErrUserDeletedImmutable)
		}
		if target.Role != domain.RolePlayer || target.Status != domain.AccountStatusActive {
			return fmt.Errorf("%w: initial GAME_MASTER target must be an ACTIVE PLAYER", domain.ErrFailedPrecondition)
		}

		// Cancel any lingering pending promotion request opened by the nominated player.
		canceledReqs, cancelErr := s.governance.CancelPendingPromotionsForRequester(txCtx, tx, target.ID, now)
		if cancelErr != nil {
			return cancelErr
		}
		for _, cTr := range canceledReqs {
			if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGmPromotionCanceled, s.version, corrID, now, &useradminv1.UserGmPromotionCancelledEvent{
				RequestId:       &commonv1.Uuid{Value: cTr.Request.ID.String()},
				RequesterUserId: &commonv1.Uuid{Value: cTr.Request.RequesterUserID.String()},
				TargetGmUserId:  &commonv1.Uuid{Value: cTr.Request.TargetGMUserID.String()},
			}); enqErr != nil {
				return enqErr
			}
		}

		userTr, roleErr := s.users.UpdateUserRole(txCtx, tx, target.ID, domain.RolePlayer, domain.RoleGameMaster, now)
		if roleErr != nil {
			return roleErr
		}
		target.Role = domain.RoleGameMaster
		target.UpdatedAt = now

		if _, nomErr := s.governance.RecordInitialGMNomination(txCtx, tx, target.ID, now); nomErr != nil {
			return nomErr
		}

		actorRole := adminUser.Role
		targetUUID := target.ID.UUID()
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &adminUser.ID,
			ActorRole:      &actorRole,
			Action:         "INITIAL_GM_NOMINATED",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       userTr.Old.ToAuditMap(),
			NewState:       userTr.New.ToAuditMap(),
			Metadata: map[string]any{
				"target_user_id":  target.ID.String(),
				"nominated_at":    now.Format(time.RFC3339Nano),
				"active_gm_count": activeGMCount,
				"reason_code":     "INITIAL_GM_NOMINATION",
			},
		}); auditErr != nil {
			return auditErr
		}

		if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGmInitialNominated, s.version, corrID, now, &useradminv1.UserGmInitialNominatedEvent{
			NominatedUserId:   &commonv1.Uuid{Value: target.ID.String()},
			NominatingAdminId: &commonv1.Uuid{Value: adminUser.ID.String()},
		}); enqErr != nil {
			return enqErr
		}
		if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserRoleUpdated, s.version, corrID, now, &useradminv1.UserRoleUpdatedEvent{
			UserId:      &commonv1.Uuid{Value: target.ID.String()},
			OldRole:     domainRoleToProto(domain.RolePlayer),
			NewRole:     domainRoleToProto(domain.RoleGameMaster),
			ActorUserId: &commonv1.Uuid{Value: adminUser.ID.String()},
		}); enqErr != nil {
			return enqErr
		}

		var decErr error
		promotedUser, decErr = decryptStoredUser(txCtx, tx, s.erasureKeys, s.erasureKeyMgr, target)
		return decErr
	})
	if err != nil {
		return NominateInitialGameMasterOutput{}, err
	}

	s.refreshPresenceBestEffort(ctx, now, domain.RolePlayer, domain.RoleGameMaster)
	return NominateInitialGameMasterOutput{
		PromotedUser:   promotedUser,
		NominatedAt:    now,
		ServiceVersion: s.version,
	}, nil
}

// RevokeGameMasterRole allows an MFA-verified SYSTEM_ADMIN to revert an ACTIVE
// GAME_MASTER back to PLAYER, cancel all pending incoming peer promotion
// requests, pause all ACTIVE managed Groups into PAUSED_NO_GM via P1-13
// PauseActiveGroupsForGM, and revoke all active sessions immediately via
// user.session.revoked + user.gm_role.revoked (ADR-0010, ADR-0019).
func (s *RoleGovernanceService) RevokeGameMasterRole(ctx context.Context, in RevokeGameMasterRoleInput) (RevokeGameMasterRoleOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.TargetUserID.IsNil() {
		return RevokeGameMasterRoleOutput{}, fmt.Errorf("%w: target_user_id is required", domain.ErrInvalidArgument)
	}
	if _, err := domain.ValidateRequiredSafeText("rationale", in.Rationale, domain.MinGovernanceRationaleLength, domain.MaxGovernanceRationaleLength); err != nil {
		return RevokeGameMasterRoleOutput{}, err
	}

	adminUser, err := verifySystemAdminActor(ctx, s.readDB, s.users, s.sessions, s.cfg.AuthPolicy, in.Actor, now)
	if err != nil {
		return RevokeGameMasterRoleOutput{}, err
	}
	ctx = logging.WithUserID(ctx, adminUser.ID)

	var (
		revertedUser   domain.User
		pausedGroupIDs []uuid.GroupID
		canceledCount  int32
		revokedFull    bool
		remainingGM    int64
	)
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		target, getErr := s.users.GetUserByIDForUpdate(txCtx, tx, in.TargetUserID)
		if getErr != nil {
			return getErr
		}
		if target.Role == domain.RoleSystemAdmin {
			return fmt.Errorf("%w: SYSTEM_ADMIN role is immutable", domain.ErrSystemAdminRoleImmutable)
		}
		if target.Status == domain.AccountStatusDeleted {
			return fmt.Errorf("%w: deleted account cannot be modified", domain.ErrUserDeletedImmutable)
		}
		if target.Role != domain.RoleGameMaster {
			return fmt.Errorf("%w: target user does not hold GAME_MASTER role", domain.ErrFailedPrecondition)
		}
		if target.Status != domain.AccountStatusActive {
			return fmt.Errorf("%w: target GAME_MASTER account is not ACTIVE", domain.ErrFailedPrecondition)
		}

		userTr, roleErr := s.users.UpdateUserRole(txCtx, tx, target.ID, domain.RoleGameMaster, domain.RolePlayer, now)
		if roleErr != nil {
			return roleErr
		}
		target.Role = domain.RolePlayer
		target.UpdatedAt = now

		canceledReqs, cancelErr := s.governance.CancelPendingPromotionsForTargetGM(txCtx, tx, target.ID, now)
		if cancelErr != nil {
			return cancelErr
		}
		canceledCount = clampInt64ToInt32(int64(len(canceledReqs)))
		for _, cTr := range canceledReqs {
			if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGmPromotionCanceled, s.version, corrID, now, &useradminv1.UserGmPromotionCancelledEvent{
				RequestId:       &commonv1.Uuid{Value: cTr.Request.ID.String()},
				RequesterUserId: &commonv1.Uuid{Value: cTr.Request.RequesterUserID.String()},
				TargetGmUserId:  &commonv1.Uuid{Value: cTr.Request.TargetGMUserID.String()},
			}); enqErr != nil {
				return enqErr
			}
		}

		pausedTransitions, pauseErr := s.groups.PauseActiveGroupsForGM(txCtx, tx, target.ID, now)
		if pauseErr != nil {
			return pauseErr
		}
		actorRole := adminUser.Role
		pausedGroupIDs = make([]uuid.GroupID, 0, len(pausedTransitions))
		pausedProtoIDs := make([]*commonv1.Uuid, 0, len(pausedTransitions))
		for _, gTr := range pausedTransitions {
			gid := gTr.Group.ID
			pausedGroupIDs = append(pausedGroupIDs, gid)
			pausedProtoIDs = append(pausedProtoIDs, &commonv1.Uuid{Value: gid.String()})
			if recErr := s.recordGroupPausedNoGMTx(txCtx, tx, adminUser.ID, actorRole, target.ID, gTr, "GM_ROLE_REVOKED", corrID, now); recErr != nil {
				return recErr
			}
		}

		summaries, revErr := s.sessions.RevokeAllUserSessions(txCtx, tx, target.ID, "GM_ROLE_REVOKED", now)
		if revErr != nil {
			return revErr
		}
		var emitErr error
		revokedFull, remainingGM, emitErr = emitGovernanceSessionRevocationTx(
			txCtx,
			s.sessions,
			s.outbox,
			tx,
			s.version,
			s.presenceTTL(),
			summaries,
			target.ID,
			domain.RoleGameMaster,
			useradminv1.SessionRevocationReason_SESSION_REVOCATION_REASON_GM_ROLE_REVOKED,
			useradminv1.SessionEndReason_SESSION_END_REASON_REVOKED_GM_ROLE,
			corrID,
			now,
		)
		if emitErr != nil {
			return emitErr
		}

		targetUUID := target.ID.UUID()
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &adminUser.ID,
			ActorRole:      &actorRole,
			Action:         "GM_ROLE_REVOKED",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       userTr.Old.ToAuditMap(),
			NewState:       userTr.New.ToAuditMap(),
			Metadata: map[string]any{
				"target_user_id":                   target.ID.String(),
				"paused_group_count":               len(pausedGroupIDs),
				"canceled_promotion_request_count": canceledCount,
				"revoked_session_count":            len(summaries),
				"reason_code":                      "ADMIN_GM_ROLE_REVOKED",
			},
		}); auditErr != nil {
			return auditErr
		}

		if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGmRoleRevoked, s.version, corrID, now, &useradminv1.UserGmRoleRevokedEvent{
			UserId:           &commonv1.Uuid{Value: target.ID.String()},
			RevokedByAdminId: &commonv1.Uuid{Value: adminUser.ID.String()},
			PausedGroupIds:   pausedProtoIDs,
		}); enqErr != nil {
			return enqErr
		}
		if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserRoleUpdated, s.version, corrID, now, &useradminv1.UserRoleUpdatedEvent{
			UserId:      &commonv1.Uuid{Value: target.ID.String()},
			OldRole:     domainRoleToProto(domain.RoleGameMaster),
			NewRole:     domainRoleToProto(domain.RolePlayer),
			ActorUserId: &commonv1.Uuid{Value: adminUser.ID.String()},
		}); enqErr != nil {
			return enqErr
		}

		var decErr error
		revertedUser, decErr = decryptStoredUser(txCtx, tx, s.erasureKeys, s.erasureKeyMgr, target)
		return decErr
	})
	if err != nil {
		return RevokeGameMasterRoleOutput{}, err
	}

	if revokedFull && s.presence != nil {
		s.presence.SetActiveSessions(ctx, domain.RoleGameMaster, remainingGM)
	}
	s.refreshPresenceBestEffort(ctx, now, domain.RoleGameMaster, domain.RolePlayer)

	return RevokeGameMasterRoleOutput{
		User:                          revertedUser,
		PausedGroupIDs:                pausedGroupIDs,
		CanceledPromotionRequestCount: canceledCount,
		ServiceVersion:                s.version,
	}, nil
}

// BanUser allows an MFA-verified SYSTEM_ADMIN to ban any PLAYER, GAME_MASTER,
// or SCIENTIST account (strictly forbidding banning self or any SYSTEM_ADMIN),
// inserting an immutable encrypted user_admin.user_bans record, permanently
// stripping GAME_MASTER -> PLAYER and pausing managed Groups when applicable,
// canceling pending promotion requests and password-reset tokens, and revoking
// all active sessions immediately via user.banned + user.session.revoked
// (ADR-0010, ADR-0022).
func (s *RoleGovernanceService) BanUser(ctx context.Context, in BanUserInput) (BanUserOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.TargetUserID.IsNil() {
		return BanUserOutput{}, fmt.Errorf("%w: target_user_id is required", domain.ErrInvalidArgument)
	}
	cleanReason, err := domain.ValidateRequiredSafeText("reason", in.Reason, domain.MinGovernanceRationaleLength, domain.MaxGovernanceRationaleLength)
	if err != nil {
		return BanUserOutput{}, err
	}

	adminUser, err := verifySystemAdminActor(ctx, s.readDB, s.users, s.sessions, s.cfg.AuthPolicy, in.Actor, now)
	if err != nil {
		return BanUserOutput{}, err
	}
	ctx = logging.WithUserID(ctx, adminUser.ID)

	if in.TargetUserID == adminUser.ID {
		return BanUserOutput{}, fmt.Errorf("%w: SYSTEM_ADMIN cannot ban own account", domain.ErrFailedPrecondition)
	}

	banID, err := uuid.NewV7()
	if err != nil {
		return BanUserOutput{}, fmt.Errorf("generate user_bans UUIDv7: %w", err)
	}

	var (
		createdBan     domain.UserBan
		pausedGroupIDs []uuid.GroupID
		revokedCount   int32
		priorRole      domain.Role
		revokedFull    bool
		remainingRole  int64
	)
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		target, getErr := s.users.GetUserByIDForUpdate(txCtx, tx, in.TargetUserID)
		if getErr != nil {
			return getErr
		}
		if target.Role == domain.RoleSystemAdmin {
			return fmt.Errorf("%w: SYSTEM_ADMIN accounts cannot be banned", domain.ErrSystemAdminRoleImmutable)
		}
		if target.Status == domain.AccountStatusDeleted {
			return fmt.Errorf("%w: deleted account cannot be banned", domain.ErrUserDeletedImmutable)
		}
		if target.Status == domain.AccountStatusBanned {
			return fmt.Errorf("%w: target user is already BANNED", domain.ErrFailedPrecondition)
		}

		priorRole = target.Role
		stripGM := priorRole == domain.RoleGameMaster

		userTr, banErr := s.users.BanUserAccount(txCtx, tx, target.ID, stripGM, now)
		if banErr != nil {
			return banErr
		}

		var createBanErr error
		createdBan, createBanErr = s.governance.CreateUserBan(txCtx, tx, domain.UserBan{
			ID:              banID,
			UserID:          target.ID,
			BannedByAdminID: adminUser.ID,
			PriorRole:       priorRole,
			Reason:          cleanReason,
			BannedAt:        now,
		})
		if createBanErr != nil {
			return createBanErr
		}

		// Revoke pending password reset links so a banned account cannot reset credentials (ADR-0010).
		if tokErr := s.tokens.InvalidateUnusedPasswordResetTokens(txCtx, tx, target.ID, now); tokErr != nil {
			return tokErr
		}

		// Cancel both outgoing and incoming pending GM promotion requests.
		var canceledCount int
		if stripGM {
			incoming, cErr := s.governance.CancelPendingPromotionsForTargetGM(txCtx, tx, target.ID, now)
			if cErr != nil {
				return cErr
			}
			canceledCount += len(incoming)
			for _, cTr := range incoming {
				if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGmPromotionCanceled, s.version, corrID, now, &useradminv1.UserGmPromotionCancelledEvent{
					RequestId:       &commonv1.Uuid{Value: cTr.Request.ID.String()},
					RequesterUserId: &commonv1.Uuid{Value: cTr.Request.RequesterUserID.String()},
					TargetGmUserId:  &commonv1.Uuid{Value: cTr.Request.TargetGMUserID.String()},
				}); enqErr != nil {
					return enqErr
				}
			}
		}
		outgoing, outErr := s.governance.CancelPendingPromotionsForRequester(txCtx, tx, target.ID, now)
		if outErr != nil {
			return outErr
		}
		canceledCount += len(outgoing)
		for _, cTr := range outgoing {
			if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGmPromotionCanceled, s.version, corrID, now, &useradminv1.UserGmPromotionCancelledEvent{
				RequestId:       &commonv1.Uuid{Value: cTr.Request.ID.String()},
				RequesterUserId: &commonv1.Uuid{Value: cTr.Request.RequesterUserID.String()},
				TargetGmUserId:  &commonv1.Uuid{Value: cTr.Request.TargetGMUserID.String()},
			}); enqErr != nil {
				return enqErr
			}
		}

		actorRole := adminUser.Role
		pausedProtoIDs := make([]*commonv1.Uuid, 0)
		if stripGM {
			pausedTransitions, pauseErr := s.groups.PauseActiveGroupsForGM(txCtx, tx, target.ID, now)
			if pauseErr != nil {
				return pauseErr
			}
			pausedGroupIDs = make([]uuid.GroupID, 0, len(pausedTransitions))
			for _, gTr := range pausedTransitions {
				gid := gTr.Group.ID
				pausedGroupIDs = append(pausedGroupIDs, gid)
				pausedProtoIDs = append(pausedProtoIDs, &commonv1.Uuid{Value: gid.String()})
				if recErr := s.recordGroupPausedNoGMTx(txCtx, tx, adminUser.ID, actorRole, target.ID, gTr, "USER_BANNED", corrID, now); recErr != nil {
					return recErr
				}
			}
		}

		summaries, revErr := s.sessions.RevokeAllUserSessions(txCtx, tx, target.ID, "USER_BANNED", now)
		if revErr != nil {
			return revErr
		}
		revokedCount = clampInt64ToInt32(int64(len(summaries)))
		var emitErr error
		revokedFull, remainingRole, emitErr = emitGovernanceSessionRevocationTx(
			txCtx,
			s.sessions,
			s.outbox,
			tx,
			s.version,
			s.presenceTTL(),
			summaries,
			target.ID,
			priorRole,
			useradminv1.SessionRevocationReason_SESSION_REVOCATION_REASON_USER_BANNED,
			useradminv1.SessionEndReason_SESSION_END_REASON_REVOKED_BAN,
			corrID,
			now,
		)
		if emitErr != nil {
			return emitErr
		}

		targetUUID := target.ID.UUID()
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &adminUser.ID,
			ActorRole:      &actorRole,
			Action:         "USER_BANNED",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       userTr.Old.ToAuditMap(),
			NewState:       userTr.New.ToAuditMap(),
			Metadata: map[string]any{
				"ban_id":                           createdBan.ID.String(),
				"target_user_id":                   target.ID.String(),
				"prior_role":                       priorRole,
				"paused_group_count":               len(pausedGroupIDs),
				"revoked_session_count":            revokedCount,
				"canceled_promotion_request_count": canceledCount,
				"reason_code":                      "ADMIN_USER_BANNED",
			},
		}); auditErr != nil {
			return auditErr
		}

		if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserBanned, s.version, corrID, now, &useradminv1.UserBannedEvent{
			BanId:           &commonv1.Uuid{Value: createdBan.ID.String()},
			UserId:          &commonv1.Uuid{Value: target.ID.String()},
			PriorRole:       domainRoleToProto(priorRole),
			BannedByAdminId: &commonv1.Uuid{Value: adminUser.ID.String()},
			PausedGroupIds:  pausedProtoIDs,
		}); enqErr != nil {
			return enqErr
		}

		if stripGM {
			if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGmRoleRevoked, s.version, corrID, now, &useradminv1.UserGmRoleRevokedEvent{
				UserId:           &commonv1.Uuid{Value: target.ID.String()},
				RevokedByAdminId: &commonv1.Uuid{Value: adminUser.ID.String()},
				PausedGroupIds:   pausedProtoIDs,
			}); enqErr != nil {
				return enqErr
			}
			if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserRoleUpdated, s.version, corrID, now, &useradminv1.UserRoleUpdatedEvent{
				UserId:      &commonv1.Uuid{Value: target.ID.String()},
				OldRole:     domainRoleToProto(domain.RoleGameMaster),
				NewRole:     domainRoleToProto(domain.RolePlayer),
				ActorUserId: &commonv1.Uuid{Value: adminUser.ID.String()},
			}); enqErr != nil {
				return enqErr
			}
		}
		return nil
	})
	if err != nil {
		return BanUserOutput{}, err
	}

	if revokedFull && s.presence != nil {
		s.presence.SetActiveSessions(ctx, priorRole, remainingRole)
	}
	s.refreshPresenceBestEffort(ctx, now, priorRole)

	return BanUserOutput{
		Ban:                 createdBan,
		PausedGroupIDs:      pausedGroupIDs,
		RevokedSessionCount: revokedCount,
		ServiceVersion:      s.version,
	}, nil
}

// UnbanUser allows an MFA-verified SYSTEM_ADMIN to lift an active user ban,
// returning the account to ACTIVE without automatically restoring any
// previously stripped GAME_MASTER role (ADR-0010).
func (s *RoleGovernanceService) UnbanUser(ctx context.Context, in UnbanUserInput) (UnbanUserOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.TargetUserID.IsNil() {
		return UnbanUserOutput{}, fmt.Errorf("%w: target_user_id is required", domain.ErrInvalidArgument)
	}
	cleanLiftReason, err := domain.ValidateRequiredSafeText("lift_reason", in.LiftReason, domain.MinGovernanceRationaleLength, domain.MaxGovernanceRationaleLength)
	if err != nil {
		return UnbanUserOutput{}, err
	}

	adminUser, err := verifySystemAdminActor(ctx, s.readDB, s.users, s.sessions, s.cfg.AuthPolicy, in.Actor, now)
	if err != nil {
		return UnbanUserOutput{}, err
	}
	ctx = logging.WithUserID(ctx, adminUser.ID)

	var (
		liftedBan      domain.UserBan
		reinstatedUser domain.User
	)
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		target, getErr := s.users.GetUserByIDForUpdate(txCtx, tx, in.TargetUserID)
		if getErr != nil {
			return getErr
		}
		if target.Status == domain.AccountStatusDeleted {
			return fmt.Errorf("%w: deleted account cannot be unbanned", domain.ErrUserDeletedImmutable)
		}
		if target.Status != domain.AccountStatusBanned {
			return fmt.Errorf("%w: target user is not currently BANNED", domain.ErrFailedPrecondition)
		}

		banTr, liftErr := s.governance.LiftActiveUserBan(txCtx, tx, target.ID, adminUser.ID, cleanLiftReason, now)
		if liftErr != nil {
			return liftErr
		}
		liftedBan = banTr.Ban

		userTr, unbanErr := s.users.UnbanUserAccount(txCtx, tx, target.ID, now)
		if unbanErr != nil {
			return unbanErr
		}
		target.Status = domain.AccountStatusActive
		target.FailedLoginAttempts = 0
		target.LockedUntil = nil
		target.UpdatedAt = now

		actorRole := adminUser.Role
		targetUUID := target.ID.UUID()
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &adminUser.ID,
			ActorRole:      &actorRole,
			Action:         "USER_UNBANNED",
			TargetType:     "user",
			TargetID:       &targetUUID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       userTr.Old.ToAuditMap(),
			NewState:       userTr.New.ToAuditMap(),
			Metadata: map[string]any{
				"ban_id":         liftedBan.ID.String(),
				"target_user_id": target.ID.String(),
				"role":           target.Role,
				"reason_code":    "ADMIN_USER_UNBANNED",
			},
		}); auditErr != nil {
			return auditErr
		}

		if enqErr := enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserUnbanned, s.version, corrID, now, &useradminv1.UserUnbannedEvent{
			BanId:           &commonv1.Uuid{Value: liftedBan.ID.String()},
			UserId:          &commonv1.Uuid{Value: target.ID.String()},
			RestoredRole:    domainRoleToProto(target.Role),
			LiftedByAdminId: &commonv1.Uuid{Value: adminUser.ID.String()},
		}); enqErr != nil {
			return enqErr
		}

		var decErr error
		reinstatedUser, decErr = decryptStoredUser(txCtx, tx, s.erasureKeys, s.erasureKeyMgr, target)
		return decErr
	})
	if err != nil {
		return UnbanUserOutput{}, err
	}

	return UnbanUserOutput{
		Ban:            liftedBan,
		User:           reinstatedUser,
		ServiceVersion: s.version,
	}, nil
}

// ReassignPausedGroupGM allows an MFA-verified SYSTEM_ADMIN to reassign a
// PAUSED_NO_GM Group to another ACTIVE GAME_MASTER via P1-13
// ReassignPausedGroupGM without ever assuming GM powers (ADR-0010).
func (s *RoleGovernanceService) ReassignPausedGroupGM(ctx context.Context, in ReassignPausedGroupGMInput) (ReassignPausedGroupGMOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.GroupID.IsNil() || in.NewGameMasterUserID.IsNil() {
		return ReassignPausedGroupGMOutput{}, fmt.Errorf("%w: group_id and new_game_master_user_id are required", domain.ErrInvalidArgument)
	}
	if _, err := domain.ValidateRequiredSafeText("rationale", in.Rationale, domain.MinGovernanceRationaleLength, domain.MaxGovernanceRationaleLength); err != nil {
		return ReassignPausedGroupGMOutput{}, err
	}

	adminUser, err := verifySystemAdminActor(ctx, s.readDB, s.users, s.sessions, s.cfg.AuthPolicy, in.Actor, now)
	if err != nil {
		return ReassignPausedGroupGMOutput{}, err
	}
	ctx = logging.WithUserID(ctx, adminUser.ID)
	ctx = logging.WithGroupID(ctx, in.GroupID)

	var reassigned domain.Group
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		newGM, getErr := s.users.GetUserByIDForUpdate(txCtx, tx, in.NewGameMasterUserID)
		if getErr != nil {
			return getErr
		}
		if newGM.Role == domain.RoleSystemAdmin {
			return fmt.Errorf("%w: SYSTEM_ADMIN cannot manage campaign groups", domain.ErrSystemAdminRoleImmutable)
		}
		if newGM.Role != domain.RoleGameMaster || newGM.Status != domain.AccountStatusActive {
			return fmt.Errorf("%w: replacement game master must be an ACTIVE GAME_MASTER", domain.ErrFailedPrecondition)
		}

		tr, reErr := s.groups.ReassignPausedGroupGM(txCtx, tx, in.GroupID, newGM.ID, now)
		if reErr != nil {
			return reErr
		}
		reassigned = tr.Group

		actorRole := adminUser.Role
		targetUUID := in.GroupID.UUID()
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &adminUser.ID,
			ActorRole:      &actorRole,
			Action:         "GROUP_GM_REASSIGNED",
			TargetType:     "group",
			TargetID:       &targetUUID,
			GroupID:        &in.GroupID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       tr.Old.ToAuditMap(),
			NewState:       tr.New.ToAuditMap(),
			Metadata: map[string]any{
				"group_id":           in.GroupID.String(),
				"new_game_master_id": newGM.ID.String(),
				"reason_code":        "ADMIN_REASSIGNED_PAUSED_GROUP",
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueGroupDomainEvent(txCtx, s.outbox, tx, SubjectGroupGMReassigned, s.version, in.GroupID, corrID, now, &useradminv1.GroupGmReassignedEvent{
			GroupId:             &commonv1.Uuid{Value: in.GroupID.String()},
			NewGameMasterId:     &commonv1.Uuid{Value: newGM.ID.String()},
			ReassignedByAdminId: &commonv1.Uuid{Value: adminUser.ID.String()},
		})
	})
	if err != nil {
		return ReassignPausedGroupGMOutput{}, err
	}

	return ReassignPausedGroupGMOutput{
		Group:          reassigned,
		ServiceVersion: s.version,
	}, nil
}

// ArchivePausedGroup allows an MFA-verified SYSTEM_ADMIN to permanently archive
// a PAUSED_NO_GM Group, emit group.archived, and seal all completed IN_GROUP
// transfers permanently irreversible (Concept §2.11.3, ADR-0010).
func (s *RoleGovernanceService) ArchivePausedGroup(ctx context.Context, in ArchivePausedGroupInput) (ArchivePausedGroupOutput, error) {
	ctx, corrID := resolveCorrelationID(ctx, in.Actor.CorrelationID)
	now := s.now()

	if in.GroupID.IsNil() {
		return ArchivePausedGroupOutput{}, fmt.Errorf("%w: group_id is required", domain.ErrInvalidArgument)
	}
	if _, err := domain.ValidateRequiredSafeText("rationale", in.Rationale, domain.MinGovernanceRationaleLength, domain.MaxGovernanceRationaleLength); err != nil {
		return ArchivePausedGroupOutput{}, err
	}

	adminUser, err := verifySystemAdminActor(ctx, s.readDB, s.users, s.sessions, s.cfg.AuthPolicy, in.Actor, now)
	if err != nil {
		return ArchivePausedGroupOutput{}, err
	}
	ctx = logging.WithUserID(ctx, adminUser.ID)
	ctx = logging.WithGroupID(ctx, in.GroupID)

	var archived domain.Group
	err = runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		tr, archErr := s.groups.ArchivePausedGroup(txCtx, tx, in.GroupID, now)
		if archErr != nil {
			return archErr
		}
		archived = tr.Group

		actorRole := adminUser.Role
		targetUUID := in.GroupID.UUID()
		if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
			ActorUserID:    &adminUser.ID,
			ActorRole:      &actorRole,
			Action:         "GROUP_PAUSED_ARCHIVED",
			TargetType:     "group",
			TargetID:       &targetUUID,
			GroupID:        &in.GroupID,
			CorrelationID:  corrID,
			ServiceVersion: s.version,
			OldState:       tr.Old.ToAuditMap(),
			NewState:       tr.New.ToAuditMap(),
			Metadata: map[string]any{
				"group_id":    in.GroupID.String(),
				"archived_at": now.Format(time.RFC3339Nano),
				"reason_code": "ADMIN_ARCHIVED_PAUSED_GROUP",
			},
		}); auditErr != nil {
			return auditErr
		}

		return enqueueGroupDomainEvent(txCtx, s.outbox, tx, SubjectGroupArchived, s.version, in.GroupID, corrID, now, &useradminv1.GroupArchivedEvent{
			GroupId:          &commonv1.Uuid{Value: in.GroupID.String()},
			ArchivedByUserId: &commonv1.Uuid{Value: adminUser.ID.String()},
			ArchivedAt:       timestamppb.New(now),
		})
	})
	if err != nil {
		return ArchivePausedGroupOutput{}, err
	}

	if s.charVerifier != nil {
		if _, sealErr := s.charVerifier.SealGroupTransfersIrreversible(ctx, in.GroupID, now, corrID); sealErr != nil {
			s.logger.WarnContext(
				ctx,
				"synchronous SealGroupTransfersIrreversible failed after durable paused-group archival; group.archived outbox event will reconcile idempotently",
				slog.String("error", sealErr.Error()),
			)
		}
	}

	return ArchivePausedGroupOutput{
		Group:          archived,
		ServiceVersion: s.version,
	}, nil
}

func (s *RoleGovernanceService) lockUserPairInCanonicalOrder(
	ctx context.Context,
	tx repository.DBTX,
	firstID, secondID uuid.UserID,
) (repository.StoredUser, repository.StoredUser, error) {
	if firstID.String() <= secondID.String() {
		u1, err := s.users.GetUserByIDForUpdate(ctx, tx, firstID)
		if err != nil {
			return repository.StoredUser{}, repository.StoredUser{}, err
		}
		u2, err := s.users.GetUserByIDForUpdate(ctx, tx, secondID)
		if err != nil {
			return repository.StoredUser{}, repository.StoredUser{}, err
		}
		return u1, u2, nil
	}
	u2, err := s.users.GetUserByIDForUpdate(ctx, tx, secondID)
	if err != nil {
		return repository.StoredUser{}, repository.StoredUser{}, err
	}
	u1, err := s.users.GetUserByIDForUpdate(ctx, tx, firstID)
	if err != nil {
		return repository.StoredUser{}, repository.StoredUser{}, err
	}
	return u1, u2, nil
}

func (s *RoleGovernanceService) decryptGmPromotionRequest(
	ctx context.Context,
	db repository.DBTX,
	stored repository.StoredGmPromotionRequest,
) (domain.GmPromotionRequest, error) {
	var requestNote string
	if len(stored.RequestNoteEnc) > 0 {
		keyRec, keyErr := s.erasureKeys.Get(ctx, db, stored.RequesterUserID)
		if keyErr == nil && keyRec.Status == domain.ErasureKeyStatusActive {
			plain, openErr := s.erasureKeyMgr.OpenUserPIIWithRecord(ctx, keyRec, uacrypto.PIIColumnGmPromotionRequestNote, stored.ID, stored.RequestNoteEnc)
			if openErr != nil && !errors.Is(openErr, uacrypto.ErrUserKeyShredded) {
				return domain.GmPromotionRequest{}, fmt.Errorf("open gm_promotion_requests.request_note_enc: %w", openErr)
			}
			if openErr == nil {
				requestNote = string(plain)
			}
		}
	}
	return domain.GmPromotionRequest{
		ID:              stored.ID,
		RequesterUserID: stored.RequesterUserID,
		TargetGMUserID:  stored.TargetGMUserID,
		Status:          stored.Status,
		RequestNote:     requestNote,
		DecisionReason:  stored.DecisionReason,
		DecidedAt:       stored.DecidedAt,
		ExpiresAt:       stored.ExpiresAt,
		CreatedAt:       stored.CreatedAt,
	}, nil
}

func (s *RoleGovernanceService) recordExpiredPromotionTx(
	txCtx context.Context,
	tx repository.DBTX,
	tr repository.GmPromotionTransition,
	corrID uuid.CorrelationID,
	now time.Time,
) error {
	if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
		Action:         "GM_PROMOTION_EXPIRED",
		TargetType:     "gm_promotion_request",
		TargetID:       &tr.Request.ID,
		CorrelationID:  corrID,
		ServiceVersion: s.version,
		OldState:       tr.Old.ToAuditMap(),
		NewState:       tr.New.ToAuditMap(),
		Metadata: map[string]any{
			"reason_code": "PROMOTION_TTL_EXPIRED",
		},
	}); auditErr != nil {
		return auditErr
	}
	return enqueueDomainEvent(txCtx, s.outbox, tx, SubjectUserGmPromotionExpired, s.version, corrID, now, &useradminv1.UserGmPromotionExpiredEvent{
		RequestId:       &commonv1.Uuid{Value: tr.Request.ID.String()},
		RequesterUserId: &commonv1.Uuid{Value: tr.Request.RequesterUserID.String()},
		TargetGmUserId:  &commonv1.Uuid{Value: tr.Request.TargetGMUserID.String()},
	})
}

func (s *RoleGovernanceService) persistSingleExpiredPromotion(ctx context.Context, reqID uuid.UUID, corrID uuid.CorrelationID, now time.Time) {
	if err := runTx(ctx, s.tx, func(txCtx context.Context, tx repository.DBTX) error {
		tr, resErr := s.governance.ResolveGmPromotionRequest(txCtx, tx, reqID, domain.GmPromotionStatusPending, domain.GmPromotionStatusExpired, "", now)
		if resErr != nil {
			if errors.Is(resErr, domain.ErrNotFound) {
				return nil
			}
			return resErr
		}
		return s.recordExpiredPromotionTx(txCtx, tx, tr, corrID, now)
	}); err != nil {
		s.logger.WarnContext(ctx, "failed to persist lazy expired gm promotion request", slog.String("error", err.Error()))
	}
}

func (s *RoleGovernanceService) recordGroupPausedNoGMTx(
	txCtx context.Context,
	tx repository.DBTX,
	adminUserID uuid.UserID,
	actorRole domain.Role,
	formerGMID uuid.UserID,
	gTr repository.GroupTransition,
	reasonCode string,
	corrID uuid.CorrelationID,
	now time.Time,
) error {
	gid := gTr.Group.ID
	targetUUID := gid.UUID()
	if auditErr := recordAudit(txCtx, s.audit, tx, domain.AuditEntry{
		ActorUserID:    &adminUserID,
		ActorRole:      &actorRole,
		Action:         "GROUP_PAUSED_NO_GM",
		TargetType:     "group",
		TargetID:       &targetUUID,
		GroupID:        &gid,
		CorrelationID:  corrID,
		ServiceVersion: s.version,
		OldState:       gTr.Old.ToAuditMap(),
		NewState:       gTr.New.ToAuditMap(),
		Metadata: map[string]any{
			"group_id":              gid.String(),
			"former_game_master_id": formerGMID.String(),
			"reason_code":           reasonCode,
		},
	}); auditErr != nil {
		return auditErr
	}
	return enqueueGroupDomainEvent(txCtx, s.outbox, tx, SubjectGroupPausedNoGM, s.version, gid, corrID, now, &useradminv1.GroupPausedNoGmEvent{
		GroupId:            &commonv1.Uuid{Value: gid.String()},
		FormerGameMasterId: &commonv1.Uuid{Value: formerGMID.String()},
	})
}

func (s *RoleGovernanceService) refreshPresenceBestEffort(ctx context.Context, now time.Time, roles ...domain.Role) {
	if s.presence == nil {
		return
	}
	cutoff := now.Add(-s.presenceTTL())
	for _, role := range roles {
		cnt, err := s.sessions.CountActivePresenceByRole(ctx, s.readDB, role, cutoff, now)
		if err != nil {
			s.logger.WarnContext(ctx, "failed to refresh role presence gauge", slog.String("role", role.String()), slog.String("error", err.Error()))
			continue
		}
		s.presence.SetActiveSessions(ctx, role, cnt)
	}
}

func emitGovernanceSessionRevocationTx(
	txCtx context.Context,
	sessions GovernanceSessionStore,
	outbox OutboxEnqueuer,
	tx repository.DBTX,
	version string,
	presenceTTL time.Duration,
	summaries []repository.RevokedSessionSummary,
	userID uuid.UserID,
	role domain.Role,
	revReason useradminv1.SessionRevocationReason,
	endReason useradminv1.SessionEndReason,
	corrID uuid.CorrelationID,
	now time.Time,
) (bool, int64, error) {
	allIDs := make([]uuid.UUID, 0, len(summaries))
	var fullIDs []uuid.UUID
	for _, sm := range summaries {
		allIDs = append(allIDs, sm.ID)
		if sm.Scope == domain.SessionScopeFull {
			fullIDs = append(fullIDs, sm.ID)
		}
	}
	// Always emit user.session.revoked so edge gateways and WebSocket servers
	// immediately drop any still-valid short-lived access JWTs for userID.
	if enqErr := enqueueSessionRevokedEvent(txCtx, outbox, tx, version, corrID, userID, allIDs, revReason, now); enqErr != nil {
		return false, 0, enqErr
	}
	if len(fullIDs) == 0 {
		return false, 0, nil
	}
	remaining, cntErr := sessions.CountActivePresenceByRole(txCtx, tx, role, now.Add(-presenceTTL), now)
	if cntErr != nil {
		return false, 0, cntErr
	}
	for _, sid := range fullIDs {
		if enqErr := enqueueSessionEndedEvent(txCtx, outbox, tx, version, corrID, sid, userID, role, endReason, remaining, now); enqErr != nil {
			return false, 0, enqErr
		}
	}
	return true, remaining, nil
}

func verifyActiveGovernanceUser(
	ctx context.Context,
	db repository.DBTX,
	users GovernanceUserStore,
	sessions GovernanceSessionStore,
	actor Actor,
	now time.Time,
) (repository.StoredUser, error) {
	if actor.UserID.IsNil() {
		return repository.StoredUser{}, fmt.Errorf("%w: authenticated actor user_id is required", domain.ErrUnauthenticated)
	}
	storedUser, err := users.GetUserByID(ctx, db, actor.UserID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return repository.StoredUser{}, fmt.Errorf("%w: actor account not found", domain.ErrUnauthenticated)
		}
		return repository.StoredUser{}, err
	}
	if storedUser.Status.RequiresPrivacyOnlyScope() {
		return repository.StoredUser{}, fmt.Errorf("%w: account in %s status is restricted to GDPR privacy endpoints", domain.ErrPermissionDenied, storedUser.Status)
	}
	if storedUser.Status != domain.AccountStatusActive {
		return repository.StoredUser{}, fmt.Errorf("%w: actor account is not ACTIVE", domain.ErrUnauthenticated)
	}
	if !actor.SessionID.IsNil() {
		sess, sessErr := sessions.GetSessionByID(ctx, db, actor.SessionID)
		if sessErr != nil || sess.UserID != actor.UserID || sess.RevokedAt != nil || !sess.ExpiresAt.After(now) {
			return repository.StoredUser{}, fmt.Errorf("%w: active session required", domain.ErrUnauthenticated)
		}
		if sess.Scope != domain.SessionScopeFull {
			return repository.StoredUser{}, fmt.Errorf("%w: FULL session scope is required for governance operations", domain.ErrPermissionDenied)
		}
	}
	return storedUser, nil
}

func verifySystemAdminActor(
	ctx context.Context,
	db repository.DBTX,
	users GovernanceUserStore,
	sessions GovernanceSessionStore,
	policy svccfg.AuthPolicyConfig,
	actor Actor,
	now time.Time,
) (repository.StoredUser, error) {
	user, err := verifyActiveGovernanceUser(ctx, db, users, sessions, actor, now)
	if err != nil {
		return repository.StoredUser{}, err
	}
	if user.Role != domain.RoleSystemAdmin {
		return repository.StoredUser{}, fmt.Errorf("%w: active SYSTEM_ADMIN role is required", domain.ErrPermissionDenied)
	}
	if user.MustChangePassword {
		return repository.StoredUser{}, fmt.Errorf("%w: SYSTEM_ADMIN onboarding password rotation must be completed first", domain.ErrPermissionDenied)
	}
	if policy.RequireAdminMFA {
		if mfaErr := verifyGovernanceActorMFA(ctx, db, sessions, user, actor, now, "SYSTEM_ADMIN"); mfaErr != nil {
			return repository.StoredUser{}, mfaErr
		}
	}
	return user, nil
}

func verifyPeerGMActor(
	ctx context.Context,
	db repository.DBTX,
	users GovernanceUserStore,
	sessions GovernanceSessionStore,
	policy svccfg.AuthPolicyConfig,
	actor Actor,
	now time.Time,
) (repository.StoredUser, error) {
	user, err := verifyActiveGovernanceUser(ctx, db, users, sessions, actor, now)
	if err != nil {
		return repository.StoredUser{}, err
	}
	if user.Role != domain.RoleGameMaster {
		return repository.StoredUser{}, fmt.Errorf("%w: active GAME_MASTER role is required", domain.ErrPermissionDenied)
	}
	if policy.RequireGMMFA {
		if mfaErr := verifyGovernanceActorMFA(ctx, db, sessions, user, actor, now, "GAME_MASTER"); mfaErr != nil {
			return repository.StoredUser{}, mfaErr
		}
	}
	return user, nil
}

func verifyGovernanceActorMFA(
	ctx context.Context,
	db repository.DBTX,
	sessions GovernanceSessionStore,
	user repository.StoredUser,
	actor Actor,
	now time.Time,
	roleLabel string,
) error {
	if !user.MFAEnabled {
		return fmt.Errorf("%w: MFA enrollment is required for %s operations", domain.ErrPermissionDenied, roleLabel)
	}
	if !actor.SessionID.IsNil() {
		sess, err := sessions.GetSessionByID(ctx, db, actor.SessionID)
		if err != nil || sess.UserID != actor.UserID || sess.RevokedAt != nil || !sess.ExpiresAt.After(now) {
			return fmt.Errorf("%w: active session required", domain.ErrUnauthenticated)
		}
		if sess.MFAVerifiedAt == nil {
			return fmt.Errorf("%w: MFA-verified session is required for %s operations", domain.ErrPermissionDenied, roleLabel)
		}
		return nil
	}
	if !actor.MFAVerified {
		return fmt.Errorf("%w: MFA verification is required for %s operations", domain.ErrPermissionDenied, roleLabel)
	}
	return nil
}
