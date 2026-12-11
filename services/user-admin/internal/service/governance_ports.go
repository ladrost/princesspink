// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

// GovernanceUserStore defines the consumer-side user persistence contract
// consumed by [RoleGovernanceService], [BreakGlassRecoveryService], and
// [EcoPolicyService] (ADR-0010, ADR-0017, ADR-0018).
type GovernanceUserStore interface {
	// CreateUser inserts a new encrypted user row (used by sealed bootstrap).
	CreateUser(ctx context.Context, db repository.DBTX, user repository.StoredUser) error

	// GetUserByID retrieves an encrypted user row by UUIDv7.
	GetUserByID(ctx context.Context, db repository.DBTX, userID uuid.UserID) (repository.StoredUser, error)

	// GetUserByIDForUpdate retrieves and row-locks a user row inside a transaction.
	GetUserByIDForUpdate(ctx context.Context, db repository.DBTX, userID uuid.UserID) (repository.StoredUser, error)

	// CountActiveUsersByRole returns the live count of ACTIVE accounts holding role.
	CountActiveUsersByRole(ctx context.Context, db repository.DBTX, role domain.Role) (int64, error)

	// UpdateUserRole atomically transitions an ACTIVE user between PLAYER and GAME_MASTER.
	UpdateUserRole(ctx context.Context, db repository.DBTX, userID uuid.UserID, expectedRole, newRole domain.Role, now time.Time) (repository.UserAuthTransition, error)

	// BanUserAccount atomically transitions a non-SYSTEM_ADMIN account to BANNED.
	BanUserAccount(ctx context.Context, db repository.DBTX, userID uuid.UserID, stripGMRole bool, now time.Time) (repository.UserAuthTransition, error)

	// UnbanUserAccount atomically reinstates a BANNED account to ACTIVE without restoring GM role.
	UnbanUserAccount(ctx context.Context, db repository.DBTX, userID uuid.UserID, now time.Time) (repository.UserAuthTransition, error)

	// ResetAdminMFAForBreakGlass resets mfa_enabled=false and must_change_password=true on a SYSTEM_ADMIN.
	ResetAdminMFAForBreakGlass(ctx context.Context, db repository.DBTX, userID uuid.UserID, now time.Time) (repository.UserAuthTransition, error)
}

// GovernanceStore defines the consumer-side persistence contract for sealed
// setup state, peer GM promotion requests, and immutable ban records
// (ADR-0010, ADR-0017).
type GovernanceStore interface {
	// GetSystemState reads singleton user_admin.system_state (id = 1).
	GetSystemState(ctx context.Context, db repository.DBTX) (domain.SystemState, error)

	// GetSystemStateForUpdate row-locks singleton user_admin.system_state (id = 1).
	GetSystemStateForUpdate(ctx context.Context, db repository.DBTX) (domain.SystemState, error)

	// CreateSystemState inserts and permanently seals user_admin.system_state (id = 1).
	CreateSystemState(ctx context.Context, db repository.DBTX, state domain.SystemState) (domain.SystemState, error)

	// RecordInitialGMNomination records the initial GAME_MASTER nomination timestamp and user ID.
	RecordInitialGMNomination(ctx context.Context, db repository.DBTX, gmUserID uuid.UserID, nominatedAt time.Time) (repository.SystemStateTransition, error)

	// CreateGmPromotionRequest inserts a PENDING peer GM promotion request.
	CreateGmPromotionRequest(ctx context.Context, db repository.DBTX, req repository.StoredGmPromotionRequest) (repository.StoredGmPromotionRequest, error)

	// GetGmPromotionRequestByIDForUpdate row-locks a peer GM promotion request inside a transaction.
	GetGmPromotionRequestByIDForUpdate(ctx context.Context, db repository.DBTX, reqID uuid.UUID) (repository.StoredGmPromotionRequest, error)

	// ListGmPromotionRequests returns cursor-paginated peer GM promotion requests visible to filter.ActorUserID.
	ListGmPromotionRequests(ctx context.Context, db repository.DBTX, filter repository.GmPromotionListFilter) ([]repository.StoredGmPromotionRequest, *uuid.UUID, bool, error)

	// ResolveGmPromotionRequest atomically transitions a promotion request to a terminal status.
	ResolveGmPromotionRequest(ctx context.Context, db repository.DBTX, reqID uuid.UUID, expectedStatus, newStatus domain.GmPromotionStatus, decisionReason string, decidedAt time.Time) (repository.GmPromotionTransition, error)

	// ExpireStalePendingPromotionsForRequester marks expired PENDING requests by requesterID as EXPIRED.
	ExpireStalePendingPromotionsForRequester(ctx context.Context, db repository.DBTX, requesterID uuid.UserID, now time.Time) ([]repository.GmPromotionTransition, error)

	// CancelPendingPromotionsForTargetGM cancels all PENDING requests addressed to targetGMID.
	CancelPendingPromotionsForTargetGM(ctx context.Context, db repository.DBTX, targetGMID uuid.UserID, decidedAt time.Time) ([]repository.GmPromotionTransition, error)

	// CancelPendingPromotionsForRequester cancels any PENDING request opened by requesterID.
	CancelPendingPromotionsForRequester(ctx context.Context, db repository.DBTX, requesterID uuid.UserID, decidedAt time.Time) ([]repository.GmPromotionTransition, error)

	// CreateUserBan inserts an immutable encrypted ban record into user_admin.user_bans.
	CreateUserBan(ctx context.Context, db repository.DBTX, ban domain.UserBan) (domain.UserBan, error)

	// LiftActiveUserBan atomically lifts the active ban record for userID.
	LiftActiveUserBan(ctx context.Context, db repository.DBTX, userID, liftedByAdminID uuid.UserID, liftReason string, liftedAt time.Time) (repository.UserBanTransition, error)
}

// GovernanceTokenInvalidator invalidates outstanding password-reset links when
// an account is banned (ADR-0010).
type GovernanceTokenInvalidator interface {
	// InvalidateUnusedPasswordResetTokens marks unused password reset tokens for userID consumed.
	InvalidateUnusedPasswordResetTokens(ctx context.Context, db repository.DBTX, userID uuid.UserID, now time.Time) error
}

// GovernanceSessionStore defines the narrow session contract consumed by
// governance, break-glass recovery, and Eco Modus presence reconciliation.
type GovernanceSessionStore interface {
	// GetSessionByID fetches a session by UUIDv7 for live actor validation.
	GetSessionByID(ctx context.Context, db repository.DBTX, sessionID uuid.UUID) (repository.StoredSession, error)

	// RevokeAllUserSessions revokes every active session belonging to userID.
	RevokeAllUserSessions(ctx context.Context, db repository.DBTX, userID uuid.UserID, reason string, revokedAt time.Time) ([]repository.RevokedSessionSummary, error)

	// CountActivePresenceByRole returns non-PII active FULL session counts for role.
	CountActivePresenceByRole(ctx context.Context, db repository.DBTX, role domain.Role, presenceCutoff, now time.Time) (int64, error)
}

// GovernanceMFAStore defines the narrow MFA factor cleanup contract consumed by
// audited break-glass recovery (ADR-0017, docs/SETUP.md §5.3).
type GovernanceMFAStore interface {
	// DeleteAllMFACredentials removes all MFA credentials owned by userID.
	DeleteAllMFACredentials(ctx context.Context, db repository.DBTX, userID uuid.UserID) error

	// DeleteAllRecoveryCodes removes all MFA recovery codes owned by userID.
	DeleteAllRecoveryCodes(ctx context.Context, db repository.DBTX, userID uuid.UserID) error
}

// EcoPolicyStore defines the consumer-side persistence contract for singleton
// user_admin.eco_mode_policies (ADR-0018, ADR-0024).
type EcoPolicyStore interface {
	// GetEcoModePolicy reads singleton user_admin.eco_mode_policies (id = 1).
	GetEcoModePolicy(ctx context.Context, db repository.DBTX) (domain.EcoModePolicy, error)

	// GetEcoModePolicyForUpdate row-locks singleton user_admin.eco_mode_policies (id = 1).
	GetEcoModePolicyForUpdate(ctx context.Context, db repository.DBTX) (domain.EcoModePolicy, error)

	// EnsureDefaultEcoModePolicy idempotently seeds a default policy if none exists.
	EnsureDefaultEcoModePolicy(ctx context.Context, db repository.DBTX, profile domain.EcoModeProfile, adminID uuid.UserID, now time.Time) error

	// UpsertEcoModePolicy atomically saves policy and captures PostgreSQL 19 RETURNING OLD, NEW snapshots.
	UpsertEcoModePolicy(ctx context.Context, db repository.DBTX, policy domain.EcoModePolicy) (repository.EcoPolicyTransition, error)
}

// PrewarmingCounter reports non-PII active post-password pre-MFA challenge
// counts per RBAC role for Eco Modus reconciliation (ADR-0018).
type PrewarmingCounter interface {
	// CountPrewarmingByRole returns unexpired prewarming counts keyed by bounded RBAC role.
	CountPrewarmingByRole(ctx context.Context, now time.Time) (map[domain.Role]int64, error)
}

// Compile-time assertions that concrete PostgreSQL repositories and challenge
// stores satisfy consumer-side governance and Eco Modus interfaces.
var (
	_ GovernanceUserStore        = (*repository.UserRepository)(nil)
	_ GovernanceStore            = (*repository.GovernanceRepository)(nil)
	_ GovernanceTokenInvalidator = (*repository.AuthTokenRepository)(nil)
	_ GovernanceSessionStore     = (*repository.SessionRepository)(nil)
	_ GovernanceMFAStore         = (*repository.MFARepository)(nil)
	_ EcoPolicyStore             = (*repository.EcoPolicyRepository)(nil)
	_ PrewarmingCounter          = (*MemoryChallengeStore)(nil)
)
