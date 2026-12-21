// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/ladrost/princesspink/libs/logging"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/user-admin/internal/config"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

const maxFreshMFAStepUpWindow = 300 * time.Second

type authorizationUserReader interface {
	GetUserByID(ctx context.Context, db repository.DBTX, userID uuid.UserID) (repository.StoredUser, error)
}

type authorizationSessionReader interface {
	GetSessionByID(ctx context.Context, db repository.DBTX, sessionID uuid.UUID) (repository.StoredSession, error)
}

type authorizationGroupReader interface {
	GetGroupByID(ctx context.Context, db repository.DBTX, groupID uuid.GroupID) (domain.Group, error)
	GetActiveMembership(ctx context.Context, db repository.DBTX, groupID uuid.GroupID, userID uuid.UserID) (domain.GroupMembership, error)
}

// AuthorizeActionInput represents the validated inputs to
// [AuthorizationService.AuthorizeAction].
type AuthorizeActionInput struct {
	// Actor identifies the authenticated caller and optional session/MFA claims.
	Actor Actor

	// Action specifies the platform capability being synchronously verified.
	Action domain.AuthorizationAction

	// GroupID optionally scopes the authorization check to a campaign Group.
	GroupID *uuid.GroupID

	// TargetResourceID optionally carries the target entity UUID for audit context.
	TargetResourceID *uuid.UUID

	// RequireMFA requires MFA enrollment and session/actor MFA verification.
	RequireMFA bool

	// RequireFreshMFAStepUpSeconds mandates mfa_verified_at within this window
	// (capped at 300s / AUTH_MFA_STEP_UP_MAX_AGE for Tier H SysAdmin and GDPR
	// oversight actions).
	RequireFreshMFAStepUpSeconds int32
}

// AuthorizeActionOutput returns the synchronous defense-in-depth decision from
// [AuthorizationService.AuthorizeAction].
type AuthorizeActionOutput struct {
	// Allowed reports whether the caller is authorized to execute the action.
	Allowed bool

	// DenialCode is a stable machine-readable reason code when Allowed is false.
	DenialCode string

	// ResolvedRole returns the caller's live authoritative role from user_admin.users.
	ResolvedRole domain.Role

	// ResolvedGroupStatus returns the live Group status when group_id was resolved.
	ResolvedGroupStatus domain.GroupStatus

	// ServiceVersion carries the embedded SemVer string of user-admin.
	ServiceVersion string
}

// AuthorizeSimulationStartInput represents the validated inputs to
// [AuthorizationService.AuthorizeSimulationStart] (Concept §2.10).
type AuthorizeSimulationStartInput struct {
	// Actor identifies the authenticated caller initiating the simulation.
	Actor Actor

	// Scope distinguishes Group (GM-only) from PLAYER_STANDALONE simulations.
	Scope domain.SimulationScope

	// GroupID identifies the ACTIVE Group for GROUP simulations (must be nil for PLAYER_STANDALONE).
	GroupID *uuid.GroupID

	// MaleCharacterID identifies the single MALE participant (must differ from FemaleCharacterID).
	MaleCharacterID uuid.CharacterID

	// FemaleCharacterID identifies the single FEMALE participant (must differ from MaleCharacterID).
	FemaleCharacterID uuid.CharacterID
}

// AuthorizeSimulationStartOutput returns the synchronous simulation-start
// authorization verdict from [AuthorizationService.AuthorizeSimulationStart].
type AuthorizeSimulationStartOutput struct {
	// Allowed reports whether the caller may initiate the simulation.
	Allowed bool

	// DenialCode is a stable machine-readable reason code when Allowed is false.
	DenialCode string

	// ServiceVersion carries the embedded SemVer string of user-admin.
	ServiceVersion string
}

// AuthorizationServiceDeps bundles dependencies required to construct
// [AuthorizationService].
type AuthorizationServiceDeps struct {
	// Config holds validated user-admin runtime and MFA policy settings.
	Config svccfg.Config

	// ServiceVersion is the embedded SemVer string.
	ServiceVersion string

	// ReadDB is an optional non-transactional DBTX (such as *pgxpool.Pool).
	ReadDB repository.DBTX

	// Users reads live account roles, statuses, and MFA enrollment flags.
	Users authorizationUserReader

	// Sessions reads live session state (revocation, expiry, scope, MFA timestamp).
	Sessions authorizationSessionReader

	// Groups reads Group status, managing GM ownership, and active memberships.
	Groups authorizationGroupReader

	// Logger emits strictly non-PII structured authorization telemetry via libs/logging.
	Logger *slog.Logger

	// Now overrides the UTC wall clock for deterministic testing.
	Now func() time.Time
}

// AuthorizationService enforces PrincessPink's centralized synchronous
// defense-in-depth RBAC, live account status, onboarding/privacy session scope,
// MFA / fresh step-up, Group scope, and Concept §2.10 simulation-start rules
// (ADR-0010, ADR-0013, ADR-0015, ADR-0016, ADR-0025).
type AuthorizationService struct {
	cfg      svccfg.Config
	version  string
	readDB   repository.DBTX
	users    authorizationUserReader
	sessions authorizationSessionReader
	groups   authorizationGroupReader
	logger   *slog.Logger
	nowFn    func() time.Time
}

// NewAuthorizationService validates dependencies and constructs an
// [AuthorizationService].
func NewAuthorizationService(deps AuthorizationServiceDeps) (*AuthorizationService, error) {
	if deps.Users == nil || deps.Sessions == nil || deps.Groups == nil {
		return nil, fmt.Errorf("%w: AuthorizationService requires user, session, and group readers", domain.ErrInvalidArgument)
	}
	_, logger, nowFn, version := resolveServiceDefaults(nil, deps.Logger, deps.Now, deps.ServiceVersion)
	return &AuthorizationService{
		cfg:      deps.Config,
		version:  version,
		readDB:   deps.ReadDB,
		users:    deps.Users,
		sessions: deps.Sessions,
		groups:   deps.Groups,
		logger:   logger,
		nowFn:    nowFn,
	}, nil
}

func (s *AuthorizationService) now() time.Time {
	return s.nowFn().UTC()
}

// AuthorizeAction synchronously evaluates live users.status, session revocation
// and scope (BOOTSTRAP_ONBOARDING_ONLY and PRIVACY_ONLY), RBAC role matrix
// rules, MFA and <= 300s fresh step-up requirements, and optional Group
// membership/management bounds (ADR-0010, ADR-0013, ADR-0015, ADR-0016,
// ADR-0018, ADR-0019, ADR-0025).
func (s *AuthorizationService) AuthorizeAction(
	ctx context.Context,
	in AuthorizeActionInput,
) (AuthorizeActionOutput, error) {
	ctx, _ = resolveCorrelationID(ctx, in.Actor.CorrelationID)
	if in.Actor.UserID.IsNil() {
		return AuthorizeActionOutput{}, fmt.Errorf("%w: authenticated actor user_id is required", domain.ErrUnauthenticated)
	}
	if !in.Action.IsValid() {
		return AuthorizeActionOutput{}, fmt.Errorf("%w: authorization action must be specified", domain.ErrInvalidArgument)
	}
	if in.GroupID != nil && in.GroupID.IsNil() {
		return AuthorizeActionOutput{}, fmt.Errorf("%w: group_id must not be nil when supplied", domain.ErrInvalidArgument)
	}
	if in.TargetResourceID != nil && in.TargetResourceID.IsNil() {
		return AuthorizeActionOutput{}, fmt.Errorf("%w: target_resource_id must not be nil when supplied", domain.ErrInvalidArgument)
	}
	if in.RequireFreshMFAStepUpSeconds < 0 {
		return AuthorizeActionOutput{}, fmt.Errorf("%w: require_fresh_mfa_step_up_seconds must be >= 0", domain.ErrInvalidArgument)
	}

	ctx = logging.WithUserID(ctx, in.Actor.UserID)
	if in.GroupID != nil {
		ctx = logging.WithGroupID(ctx, *in.GroupID)
	}

	now := s.now()
	storedUser, sess, denialCode, err := s.loadAndVerifyActor(ctx, in.Actor, now)
	if err != nil {
		return AuthorizeActionOutput{}, err
	}
	if denialCode != "" {
		return s.denyAction(ctx, in.Action, storedUser.Role, "", denialCode), nil
	}

	// Onboarding sessions are restricted strictly to password rotation and MFA
	// enrollment RPCs and may not execute any platform action.
	if (sess != nil && sess.Scope == domain.SessionScopeBootstrapOnboardingOnly) ||
		in.Actor.BootstrapOnboardingOnly ||
		storedUser.MustChangePassword {
		return s.denyAction(ctx, in.Action, storedUser.Role, "", "ONBOARDING_REQUIRED"), nil
	}

	if statusCode := checkActionAccountAndScope(storedUser.Status, sess, in.Action); statusCode != "" {
		return s.denyAction(ctx, in.Action, storedUser.Role, "", statusCode), nil
	}

	if roleAllowed, roleDenial := isRoleAllowedForAction(storedUser.Role, in.Action); !roleAllowed {
		return s.denyAction(ctx, in.Action, storedUser.Role, "", roleDenial), nil
	}

	if mfaDenial := s.checkActionMFA(storedUser, sess, in, now); mfaDenial != "" {
		return s.denyAction(ctx, in.Action, storedUser.Role, "", mfaDenial), nil
	}

	groupStatus, groupDenial, err := s.evaluateGroupScope(ctx, storedUser, in.Action, in.GroupID)
	if err != nil {
		return AuthorizeActionOutput{}, err
	}
	if groupDenial != "" {
		return s.denyAction(ctx, in.Action, storedUser.Role, groupStatus, groupDenial), nil
	}

	return AuthorizeActionOutput{
		Allowed:             true,
		ResolvedRole:        storedUser.Role,
		ResolvedGroupStatus: groupStatus,
		ServiceVersion:      s.version,
	}, nil
}

// AuthorizeSimulationStart synchronously verifies Concept §2.10 pair, role,
// account status, session scope, and Group management rules before any
// reproduction simulation run begins.
func (s *AuthorizationService) AuthorizeSimulationStart(
	ctx context.Context,
	in AuthorizeSimulationStartInput,
) (AuthorizeSimulationStartOutput, error) {
	ctx, _ = resolveCorrelationID(ctx, in.Actor.CorrelationID)
	if in.Actor.UserID.IsNil() {
		return AuthorizeSimulationStartOutput{}, fmt.Errorf("%w: authenticated actor user_id is required", domain.ErrUnauthenticated)
	}
	if !in.Scope.IsValid() {
		return AuthorizeSimulationStartOutput{}, fmt.Errorf("%w: simulation scope must be GROUP or PLAYER_STANDALONE", domain.ErrInvalidArgument)
	}
	if in.MaleCharacterID.IsNil() || in.FemaleCharacterID.IsNil() {
		return AuthorizeSimulationStartOutput{}, fmt.Errorf("%w: male_character_id and female_character_id are both required", domain.ErrInvalidArgument)
	}
	if in.MaleCharacterID == in.FemaleCharacterID {
		return AuthorizeSimulationStartOutput{}, fmt.Errorf("%w: male_character_id and female_character_id must be distinct characters", domain.ErrInvalidArgument)
	}
	if in.Scope == domain.SimulationScopeGroup {
		if in.GroupID == nil || in.GroupID.IsNil() {
			return AuthorizeSimulationStartOutput{}, fmt.Errorf("%w: group_id is mandatory for SIMULATION_SCOPE_GROUP", domain.ErrInvalidArgument)
		}
	} else if in.GroupID != nil {
		return AuthorizeSimulationStartOutput{}, fmt.Errorf("%w: group_id must be omitted for SIMULATION_SCOPE_PLAYER_STANDALONE", domain.ErrInvalidArgument)
	}

	ctx = logging.WithUserID(ctx, in.Actor.UserID)
	if in.GroupID != nil {
		ctx = logging.WithGroupID(ctx, *in.GroupID)
	}

	now := s.now()
	storedUser, sess, denialCode, err := s.loadAndVerifyActor(ctx, in.Actor, now)
	if err != nil {
		return AuthorizeSimulationStartOutput{}, err
	}
	if denialCode != "" {
		return s.denySimulation(ctx, in.Scope, storedUser.Role, denialCode), nil
	}

	if (sess != nil && sess.Scope == domain.SessionScopeBootstrapOnboardingOnly) ||
		in.Actor.BootstrapOnboardingOnly ||
		storedUser.MustChangePassword {
		return s.denySimulation(ctx, in.Scope, storedUser.Role, "ONBOARDING_REQUIRED"), nil
	}
	if sess != nil && sess.Scope == domain.SessionScopePrivacyOnly {
		return s.denySimulation(ctx, in.Scope, storedUser.Role, "PRIVACY_ONLY_SCOPE_CONFINED"), nil
	}

	if statusCode := checkStrictActiveStatus(storedUser.Status); statusCode != "" {
		return s.denySimulation(ctx, in.Scope, storedUser.Role, statusCode), nil
	}

	switch storedUser.Role {
	case domain.RoleScientist:
		return s.denySimulation(ctx, in.Scope, storedUser.Role, "SCIENTIST_SIMULATION_FORBIDDEN"), nil
	case domain.RoleSystemAdmin:
		return s.denySimulation(ctx, in.Scope, storedUser.Role, "SYSTEM_ADMIN_EXCLUSIVE_NO_GAMEPLAY"), nil
	case domain.RolePlayer, domain.RoleGameMaster:
	default:
		return s.denySimulation(ctx, in.Scope, storedUser.Role, "ROLE_NOT_AUTHORIZED"), nil
	}

	if in.Scope == domain.SimulationScopePlayerStandalone {
		return AuthorizeSimulationStartOutput{
			Allowed:        true,
			ServiceVersion: s.version,
		}, nil
	}

	// SIMULATION_SCOPE_GROUP is strictly restricted to the Group's managing GAME_MASTER
	// while the Group is ACTIVE (Concept §2.10 Rule 1).
	if storedUser.Role != domain.RoleGameMaster {
		return s.denySimulation(ctx, in.Scope, storedUser.Role, "PLAYER_GROUP_SIMULATION_FORBIDDEN"), nil
	}
	if s.cfg.AuthPolicy.RequireGMMFA {
		if mfaDenial := verifyMFAState(storedUser, sess, in.Actor, 0, now); mfaDenial != "" {
			return s.denySimulation(ctx, in.Scope, storedUser.Role, mfaDenial), nil
		}
	}

	grp, grpErr := s.groups.GetGroupByID(ctx, s.readDB, *in.GroupID)
	if grpErr != nil {
		if errors.Is(grpErr, domain.ErrNotFound) {
			return s.denySimulation(ctx, in.Scope, storedUser.Role, "GROUP_NOT_FOUND"), nil
		}
		return AuthorizeSimulationStartOutput{}, grpErr
	}
	if grp.GameMasterID != storedUser.ID {
		return s.denySimulation(ctx, in.Scope, storedUser.Role, "NOT_MANAGING_GM"), nil
	}
	switch grp.Status {
	case domain.GroupStatusActive:
		return AuthorizeSimulationStartOutput{
			Allowed:        true,
			ServiceVersion: s.version,
		}, nil
	case domain.GroupStatusLobby:
		return s.denySimulation(ctx, in.Scope, storedUser.Role, "GROUP_NOT_STARTED"), nil
	case domain.GroupStatusPausedNoGM:
		return s.denySimulation(ctx, in.Scope, storedUser.Role, "GROUP_PAUSED_NO_GM"), nil
	case domain.GroupStatusArchived:
		return s.denySimulation(ctx, in.Scope, storedUser.Role, "GROUP_ARCHIVED"), nil
	default:
		return s.denySimulation(ctx, in.Scope, storedUser.Role, "GROUP_NOT_ACTIVE"), nil
	}
}

func (s *AuthorizationService) loadAndVerifyActor(
	ctx context.Context,
	actor Actor,
	now time.Time,
) (repository.StoredUser, *repository.StoredSession, string, error) {
	storedUser, err := s.users.GetUserByID(ctx, s.readDB, actor.UserID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return repository.StoredUser{}, nil, "USER_NOT_FOUND", nil
		}
		return repository.StoredUser{}, nil, "", err
	}

	if actor.SessionID.IsNil() {
		return storedUser, nil, "", nil
	}

	sess, sessErr := s.sessions.GetSessionByID(ctx, s.readDB, actor.SessionID)
	if sessErr != nil {
		if errors.Is(sessErr, domain.ErrNotFound) {
			return storedUser, nil, "SESSION_NOT_FOUND", nil
		}
		return repository.StoredUser{}, nil, "", sessErr
	}
	if sess.UserID != actor.UserID {
		return storedUser, nil, "SESSION_USER_MISMATCH", nil
	}
	if sess.RevokedAt != nil {
		return storedUser, nil, "SESSION_REVOKED", nil
	}
	if !sess.ExpiresAt.After(now) {
		return storedUser, nil, "SESSION_EXPIRED", nil
	}
	return storedUser, &sess, "", nil
}

func checkActionAccountAndScope(
	status domain.AccountStatus,
	sess *repository.StoredSession,
	action domain.AuthorizationAction,
) string {
	switch status {
	case domain.AccountStatusActive:
		if sess != nil && sess.Scope == domain.SessionScopePrivacyOnly && !action.PermitsPrivacyOnlyScope() {
			return "PRIVACY_ONLY_SCOPE_CONFINED"
		}
		return ""
	case domain.AccountStatusRestricted:
		if sess != nil && sess.Scope != domain.SessionScopePrivacyOnly {
			return "PRIVACY_ONLY_SCOPE_REQUIRED"
		}
		if !action.PermitsPrivacyOnlyScope() {
			return "ACCOUNT_RESTRICTED"
		}
		return ""
	case domain.AccountStatusErasurePending:
		if sess != nil && sess.Scope != domain.SessionScopePrivacyOnly {
			return "PRIVACY_ONLY_SCOPE_REQUIRED"
		}
		if !action.PermitsPrivacyOnlyScope() {
			return "ACCOUNT_ERASURE_PENDING"
		}
		return ""
	default:
		return checkStrictActiveStatus(status)
	}
}

func checkStrictActiveStatus(status domain.AccountStatus) string {
	switch status {
	case domain.AccountStatusActive:
		return ""
	case domain.AccountStatusBanned:
		return "ACCOUNT_BANNED"
	case domain.AccountStatusDeleted:
		return "ACCOUNT_DELETED"
	case domain.AccountStatusRestricted:
		return "ACCOUNT_RESTRICTED"
	case domain.AccountStatusErasurePending:
		return "ACCOUNT_ERASURE_PENDING"
	case domain.AccountStatusSuspended:
		return "ACCOUNT_SUSPENDED"
	case domain.AccountStatusLocked:
		return "ACCOUNT_LOCKED"
	case domain.AccountStatusPendingVerification:
		return "ACCOUNT_PENDING_VERIFICATION"
	default:
		return "ACCOUNT_INACTIVE"
	}
}

func isRoleAllowedForAction(role domain.Role, action domain.AuthorizationAction) (bool, string) {
	switch action {
	case domain.AuthActionWebsiteReadCustomPage,
		domain.AuthActionPortalViewStatus,
		domain.AuthActionEcoStatusView,
		domain.AuthActionGdprSelfService:
		if role.IsValid() {
			return true, ""
		}
		return false, "ROLE_NOT_AUTHORIZED"

	case domain.AuthActionPortalViewStatistics:
		switch role {
		case domain.RolePlayer, domain.RoleGameMaster, domain.RoleScientist:
			return true, ""
		case domain.RoleSystemAdmin:
			return false, "SYSTEM_ADMIN_EXCLUSIVE_NO_GAMEPLAY"
		default:
			return false, "ROLE_NOT_AUTHORIZED"
		}

	case domain.AuthActionPortalViewWorlds,
		domain.AuthActionPortalViewAlmanacs,
		domain.AuthActionSheetReadCharacter,
		domain.AuthActionLineageReadOwned,
		domain.AuthActionCharacterTransferMutate,
		domain.AuthActionProgressionAccess,
		domain.AuthActionChatParticipate,
		domain.AuthActionSheetMutate,
		domain.AuthActionGMPromotionManage:
		return allowGameplayRole(role)

	case domain.AuthActionLineageReadGroup,
		domain.AuthActionCharacterTransferRevert,
		domain.AuthActionGMCampaignManage,
		domain.AuthActionChatModerateGroup:
		return allowGameMasterOnly(role)

	case domain.AuthActionStatsReadObservatory,
		domain.AuthActionStatsExportAggregate,
		domain.AuthActionStatsChangeRequestSubmit:
		if role == domain.RoleScientist {
			return true, ""
		}
		return false, "ROLE_SCIENTIST_REQUIRED"

	case domain.AuthActionWebsiteAdminMutate,
		domain.AuthActionSysAdminExecuteAction,
		domain.AuthActionSysAdminExecuteHighImpact,
		domain.AuthActionAdminUsersManage,
		domain.AuthActionGdprAdminManage,
		domain.AuthActionStatsChangeRequestReview:
		if role == domain.RoleSystemAdmin {
			return true, ""
		}
		return false, "ROLE_SYSTEM_ADMIN_REQUIRED"

	default:
		return false, "ACTION_NOT_SUPPORTED"
	}
}

func allowGameplayRole(role domain.Role) (bool, string) {
	switch role {
	case domain.RolePlayer, domain.RoleGameMaster:
		return true, ""
	case domain.RoleSystemAdmin:
		return false, "SYSTEM_ADMIN_EXCLUSIVE_NO_GAMEPLAY"
	case domain.RoleScientist:
		return false, "SCIENTIST_NON_GAMEPLAY_DENIED"
	default:
		return false, "ROLE_NOT_AUTHORIZED"
	}
}

func allowGameMasterOnly(role domain.Role) (bool, string) {
	switch role {
	case domain.RoleGameMaster:
		return true, ""
	case domain.RoleSystemAdmin:
		return false, "SYSTEM_ADMIN_EXCLUSIVE_NO_GAMEPLAY"
	case domain.RoleScientist:
		return false, "SCIENTIST_NON_GAMEPLAY_DENIED"
	case domain.RolePlayer:
		return false, "ROLE_GAME_MASTER_REQUIRED"
	default:
		return false, "ROLE_NOT_AUTHORIZED"
	}
}

func (s *AuthorizationService) checkActionMFA(
	user repository.StoredUser,
	sess *repository.StoredSession,
	in AuthorizeActionInput,
	now time.Time,
) string {
	maxStepUp := s.cfg.AuthPolicy.MFAStepUpMaxAge
	if maxStepUp <= 0 || maxStepUp > maxFreshMFAStepUpWindow {
		maxStepUp = maxFreshMFAStepUpWindow
	}

	requireMFA := in.RequireMFA
	var stepUpWindow time.Duration

	if in.Action.RequiresFreshMFAStepUp() {
		requireMFA = true
		stepUpWindow = maxStepUp
		if in.RequireFreshMFAStepUpSeconds > 0 {
			stepUpWindow = min(stepUpWindow, time.Duration(in.RequireFreshMFAStepUpSeconds)*time.Second)
		}
	} else if in.RequireFreshMFAStepUpSeconds > 0 {
		requireMFA = true
		stepUpWindow = min(time.Duration(in.RequireFreshMFAStepUpSeconds)*time.Second, maxStepUp)
	}

	if user.Role == domain.RoleSystemAdmin && in.Action.RequiresAdminMFA() && s.cfg.AuthPolicy.RequireAdminMFA {
		requireMFA = true
	}
	if user.Role == domain.RoleGameMaster && in.Action.RequiresGMMFA() && s.cfg.AuthPolicy.RequireGMMFA {
		requireMFA = true
	}
	if user.Role == domain.RoleScientist && in.Action.RequiresScientistMFA() && s.cfg.AuthPolicy.RequireScientistMFA {
		requireMFA = true
	}

	if !requireMFA {
		return ""
	}
	return verifyMFAState(user, sess, in.Actor, stepUpWindow, now)
}

func verifyMFAState(
	user repository.StoredUser,
	sess *repository.StoredSession,
	actor Actor,
	stepUpWindow time.Duration,
	now time.Time,
) string {
	if !user.MFAEnabled {
		return "MFA_ENROLLMENT_REQUIRED"
	}

	var (
		mfaVerified   bool
		mfaVerifiedAt *time.Time
	)
	if sess != nil {
		mfaVerified = sess.MFAVerifiedAt != nil
		mfaVerifiedAt = sess.MFAVerifiedAt
	} else {
		mfaVerified = actor.MFAVerified
		mfaVerifiedAt = actor.MFAVerifiedAt
	}

	if !mfaVerified {
		return "MFA_VERIFICATION_REQUIRED"
	}
	if stepUpWindow > 0 {
		if mfaVerifiedAt == nil {
			return "MFA_STEP_UP_REQUIRED"
		}
		ts := mfaVerifiedAt.UTC()
		if ts.After(now) || now.Sub(ts) > stepUpWindow {
			return "MFA_STEP_UP_REQUIRED"
		}
	}
	return ""
}

func (s *AuthorizationService) evaluateGroupScope(
	ctx context.Context,
	user repository.StoredUser,
	action domain.AuthorizationAction,
	groupID *uuid.GroupID,
) (domain.GroupStatus, string, error) {
	if groupID == nil {
		if action.RequiresGroupID() {
			return "", "GROUP_ID_REQUIRED", nil
		}
		return "", "", nil
	}

	if !user.Role.CanJoinGroups() {
		return "", "NON_GAMEPLAY_ROLE_GROUP_FORBIDDEN", nil
	}

	grp, err := s.groups.GetGroupByID(ctx, s.readDB, *groupID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return "", "GROUP_NOT_FOUND", nil
		}
		return "", "", err
	}

	isManagingGM := user.Role == domain.RoleGameMaster && grp.GameMasterID == user.ID

	switch action {
	case domain.AuthActionLineageReadGroup:
		if !isManagingGM {
			return grp.Status, "NOT_MANAGING_GM", nil
		}
		if grp.Status == domain.GroupStatusPausedNoGM {
			return grp.Status, "GROUP_PAUSED_NO_GM", nil
		}
		return grp.Status, "", nil

	case domain.AuthActionCharacterTransferRevert,
		domain.AuthActionGMCampaignManage,
		domain.AuthActionChatModerateGroup:
		if !isManagingGM {
			return grp.Status, "NOT_MANAGING_GM", nil
		}
		switch grp.Status {
		case domain.GroupStatusArchived:
			return grp.Status, "GROUP_ARCHIVED", nil
		case domain.GroupStatusPausedNoGM:
			return grp.Status, "GROUP_PAUSED_NO_GM", nil
		default:
			return grp.Status, "", nil
		}

	case domain.AuthActionCharacterTransferMutate:
		if grp.Status == domain.GroupStatusArchived {
			return grp.Status, "GROUP_ARCHIVED", nil
		}
		return grp.Status, "", nil

	case domain.AuthActionSheetMutate:
		ok, memErr := s.isActivePlayerOrManagingGM(ctx, *groupID, user.ID, isManagingGM)
		if memErr != nil {
			return grp.Status, "", memErr
		}
		if !ok {
			return grp.Status, "NOT_GROUP_MEMBER", nil
		}
		switch grp.Status {
		case domain.GroupStatusArchived:
			return grp.Status, "GROUP_ARCHIVED", nil
		case domain.GroupStatusPausedNoGM:
			return grp.Status, "GROUP_PAUSED_NO_GM", nil
		default:
			return grp.Status, "", nil
		}

	default:
		ok, memErr := s.isActivePlayerOrManagingGM(ctx, *groupID, user.ID, isManagingGM)
		if memErr != nil {
			return grp.Status, "", memErr
		}
		if !ok {
			return grp.Status, "NOT_GROUP_MEMBER", nil
		}
		return grp.Status, "", nil
	}
}

func (s *AuthorizationService) isActivePlayerOrManagingGM(
	ctx context.Context,
	groupID uuid.GroupID,
	userID uuid.UserID,
	isManagingGM bool,
) (bool, error) {
	if isManagingGM {
		return true, nil
	}
	mem, err := s.groups.GetActiveMembership(ctx, s.readDB, groupID, userID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return mem.MemberRole == domain.GroupMemberRolePlayer, nil
}

func (s *AuthorizationService) denyAction(
	ctx context.Context,
	action domain.AuthorizationAction,
	role domain.Role,
	groupStatus domain.GroupStatus,
	denialCode string,
) AuthorizeActionOutput {
	s.logger.WarnContext(ctx, "authorization action denied",
		slog.String("action", string(action)),
		slog.String("resolved_role", string(role)),
		slog.String("resolved_group_status", string(groupStatus)),
		slog.String("denial_code", denialCode),
	)
	return AuthorizeActionOutput{
		Allowed:             false,
		DenialCode:          denialCode,
		ResolvedRole:        role,
		ResolvedGroupStatus: groupStatus,
		ServiceVersion:      s.version,
	}
}

func (s *AuthorizationService) denySimulation(
	ctx context.Context,
	scope domain.SimulationScope,
	role domain.Role,
	denialCode string,
) AuthorizeSimulationStartOutput {
	s.logger.WarnContext(ctx, "simulation start authorization denied",
		slog.String("simulation_scope", string(scope)),
		slog.String("resolved_role", string(role)),
		slog.String("denial_code", denialCode),
	)
	return AuthorizeSimulationStartOutput{
		Allowed:        false,
		DenialCode:     denialCode,
		ServiceVersion: s.version,
	}
}
