// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

// GdprUserStore defines user lookup, status transition, role locking, and
// Art. 17 tombstoning methods consumed by [GdprService] and [GdprSweeper].
type GdprUserStore interface {
	// GetUserByID fetches a user row by UUIDv7 without acquiring a row lock.
	GetUserByID(ctx context.Context, db repository.DBTX, userID uuid.UserID) (repository.StoredUser, error)

	// GetUserByIDForUpdate locks and fetches a user row inside a transaction.
	GetUserByIDForUpdate(ctx context.Context, db repository.DBTX, userID uuid.UserID) (repository.StoredUser, error)

	// LockActiveUsersByRole locks and returns ACTIVE user IDs holding role.
	LockActiveUsersByRole(ctx context.Context, db repository.DBTX, role domain.Role) ([]uuid.UserID, error)

	// SetAccountGDPRStatus atomically transitions account status (excluding DELETED).
	SetAccountGDPRStatus(ctx context.Context, db repository.DBTX, userID uuid.UserID, allowedFrom []domain.AccountStatus, targetStatus domain.AccountStatus, now time.Time) (repository.UserAuthTransition, error)

	// SealDeletedUserTombstone irreversibly tombstones userID as DELETED.
	SealDeletedUserTombstone(ctx context.Context, db repository.DBTX, userID uuid.UserID, tombstoneEmailEnc, randomEmailBidx, tombstoneDisplayNameEnc, tombstonePasswordHashEnc []byte, erasedAt time.Time) (repository.UserAuthTransition, error)
}

// GdprSessionStore defines session validation, scope-scoped revocation,
// erasure scrubbing, and retention purging consumed by [GdprService] and
// [GdprSweeper].
type GdprSessionStore interface {
	// GetSessionByID retrieves a session row by UUIDv7.
	GetSessionByID(ctx context.Context, db repository.DBTX, sessionID uuid.UUID) (repository.StoredSession, error)

	// RevokeAllUserSessions revokes every active session owned by userID.
	RevokeAllUserSessions(ctx context.Context, db repository.DBTX, userID uuid.UserID, reason string, revokedAt time.Time) ([]repository.RevokedSessionSummary, error)

	// RevokeUserSessionsByScope revokes active sessions for userID matching scope.
	RevokeUserSessionsByScope(ctx context.Context, db repository.DBTX, userID uuid.UserID, scope domain.SessionScope, reason string, revokedAt time.Time) ([]repository.RevokedSessionSummary, error)

	// ScrubSessionsForErasure zeroes ip_prefix_enc and user_agent_hash for userID.
	ScrubSessionsForErasure(ctx context.Context, db repository.DBTX, userID uuid.UserID) (int64, error)

	// CountActivePresenceByRole counts active FULL sessions within presenceCutoff..now.
	CountActivePresenceByRole(ctx context.Context, db repository.DBTX, role domain.Role, presenceCutoff, now time.Time) (int64, error)

	// PurgeExpiredSessions hard-deletes up to limit expired/revoked sessions past cutoff.
	PurgeExpiredSessions(ctx context.Context, db repository.DBTX, cutoff time.Time, limit int) (int64, error)
}

// GdprMFAStore defines TOTP verification, anti-replay state updates, and
// Art. 17 credential hard-deletion consumed by [GdprService].
type GdprMFAStore interface {
	// ListVerifiedMFACredentials lists verified MFA factors for userID.
	ListVerifiedMFACredentials(ctx context.Context, db repository.DBTX, userID uuid.UserID) ([]repository.StoredMFACredential, error)

	// AdvanceTOTPTimestep atomically advances last_used_timestep if step is strictly newer.
	AdvanceTOTPTimestep(ctx context.Context, db repository.DBTX, credID uuid.UUID, userID uuid.UserID, step int64) (bool, error)

	// DeleteAllMFACredentials hard-deletes all MFA factors belonging to userID.
	DeleteAllMFACredentials(ctx context.Context, db repository.DBTX, userID uuid.UserID) error

	// DeleteAllRecoveryCodes hard-deletes all MFA recovery codes belonging to userID.
	DeleteAllRecoveryCodes(ctx context.Context, db repository.DBTX, userID uuid.UserID) error
}

// GdprTokenStore deletes per-user auth tokens on Art. 17 erasure and purges
// expired auth tokens during automated Art. 5(1)(e) retention sweeps.
type GdprTokenStore interface {
	// DeleteAllAuthTokensForUser deletes email verification, reset, and email change tokens for userID.
	DeleteAllAuthTokensForUser(ctx context.Context, db repository.DBTX, userID uuid.UserID) (int64, error)

	// PurgeExpiredTokens hard-deletes expired auth tokens past cutoff up to limit per table.
	PurgeExpiredTokens(ctx context.Context, db repository.DBTX, cutoff time.Time, limit int) (int64, error)
}

// GdprGroupStore pauses GM-managed Groups to PAUSED_NO_GM and cancels/expires
// Group invitations on GDPR restriction, erasure, and retention sweeps.
type GdprGroupStore interface {
	// PauseActiveGroupsForGM transitions active Groups managed by gmUserID to PAUSED_NO_GM.
	PauseActiveGroupsForGM(ctx context.Context, db repository.DBTX, gmUserID uuid.UserID, now time.Time) ([]repository.GroupTransition, error)

	// CancelPendingInvitationsForUser revokes PENDING invitations involving userID.
	CancelPendingInvitationsForUser(ctx context.Context, db repository.DBTX, userID uuid.UserID) (int64, error)

	// ExpireStalePendingInvitations marks up to limit stale PENDING invitations EXPIRED.
	ExpireStalePendingInvitations(ctx context.Context, db repository.DBTX, now time.Time, limit int) (int64, error)
}

// GdprGovernanceStore cancels/scrubs promotion requests and manages bounded
// Art. 17(3)(e) user_bans legal holds on GDPR erasure and retention sweeps.
type GdprGovernanceStore interface {
	// CancelPendingPromotionsForTargetGM cancels PENDING promotion requests targeting gmUserID.
	CancelPendingPromotionsForTargetGM(ctx context.Context, db repository.DBTX, gmUserID uuid.UserID, now time.Time) ([]repository.GmPromotionTransition, error)

	// CancelPendingPromotionsForRequester cancels PENDING promotion requests authored by requesterUserID.
	CancelPendingPromotionsForRequester(ctx context.Context, db repository.DBTX, requesterUserID uuid.UserID, now time.Time) ([]repository.GmPromotionTransition, error)

	// ScrubPromotionNotesForUser clears request_note_enc for requesterUserID.
	ScrubPromotionNotesForUser(ctx context.Context, db repository.DBTX, userID uuid.UserID) (int64, error)

	// ScrubExpiredTerminalPromotionNotes scrubs terminal promotion notes older than cutoff.
	ScrubExpiredTerminalPromotionNotes(ctx context.Context, db repository.DBTX, cutoff time.Time, limit int) (int64, error)

	// HasActiveBanForUserForUpdate locks and reports whether userID has an active ban.
	HasActiveBanForUserForUpdate(ctx context.Context, db repository.DBTX, userID uuid.UserID) (bool, error)

	// SetActiveBanRetentionExpiry records retention_expires_at on userID's active ban.
	SetActiveBanRetentionExpiry(ctx context.Context, db repository.DBTX, userID uuid.UserID, retentionExpiresAt time.Time) (bool, error)

	// ScrubExpiredBanHolds clears up to limit expired Art. 17(3)(e) ban-evasion holds.
	ScrubExpiredBanHolds(ctx context.Context, db repository.DBTX, now time.Time, limit int) (int64, error)
}

// GdprStore defines the consumer-side PostgreSQL persistence contract consumed
// by [GdprService] and [GdprSweeper] for GDPR DSRs, Art. 15/20 encrypted export
// artifacts, Art. 19 downstream acknowledgments, retention sweeps, and SLA
// metrics (ADR-0024, ADR-0025).
type GdprStore interface {
	// HasOpenGdprRequest reports whether userID has an active DSR of type reqType.
	HasOpenGdprRequest(ctx context.Context, db repository.DBTX, userID uuid.UserID, reqType domain.GdprRequestType) (bool, error)

	// GetLatestExportArtifactForUser returns the newest gdpr_export_artifacts row for userID.
	GetLatestExportArtifactForUser(ctx context.Context, db repository.DBTX, userID uuid.UserID) (repository.StoredGdprExportArtifact, error)

	// CreateAccessExportRequestAndArtifact inserts the ACCESS_EXPORT DSR and sealed export artifact atomically.
	CreateAccessExportRequestAndArtifact(ctx context.Context, db repository.DBTX, req repository.StoredGdprRequest, artifact repository.StoredGdprExportArtifact) (repository.StoredGdprRequest, repository.StoredGdprExportArtifact, error)

	// CreateGdprRequest inserts a tracked DSR into user_admin.gdpr_requests.
	CreateGdprRequest(ctx context.Context, db repository.DBTX, req repository.StoredGdprRequest) (repository.StoredGdprRequest, error)

	// GetGdprRequestByID fetches a single DSR and its Art. 19 recipient acknowledgments.
	GetGdprRequestByID(ctx context.Context, db repository.DBTX, requestID uuid.UUID) (repository.StoredGdprRequest, error)

	// GetGdprRequestByIDForUpdate locks and fetches a single DSR and its Art. 19 acks.
	GetGdprRequestByIDForUpdate(ctx context.Context, db repository.DBTX, requestID uuid.UUID) (repository.StoredGdprRequest, error)

	// GetOpenGdprRequestByUserAndTypeForUpdate locks and fetches the open DSR for (userID, reqType).
	GetOpenGdprRequestByUserAndTypeForUpdate(ctx context.Context, db repository.DBTX, userID uuid.UserID, reqType domain.GdprRequestType) (repository.StoredGdprRequest, error)

	// UpdateGdprRequest updates workflow state, deadlines, rationale, and legal hold fields.
	UpdateGdprRequest(ctx context.Context, db repository.DBTX, req repository.StoredGdprRequest) (repository.StoredGdprRequest, error)

	// ListGdprRequests queries cursor-paginated DSRs matching filter ordered newest first.
	ListGdprRequests(ctx context.Context, db repository.DBTX, filter repository.GdprRequestFilter) (repository.GdprRequestPage, error)

	// SeedRecipientAcknowledgments idempotently inserts initial PENDING Art. 19 ack rows.
	SeedRecipientAcknowledgments(ctx context.Context, db repository.DBTX, requestID uuid.UUID, services []string, now time.Time) ([]domain.GdprRecipientAcknowledgment, error)

	// UpsertRecipientAcknowledgment persists an Art. 19 acknowledgment for requestID.
	UpsertRecipientAcknowledgment(ctx context.Context, db repository.DBTX, ack domain.GdprRecipientAcknowledgment) (domain.GdprRecipientAcknowledgment, error)

	// PurgeUserExportArtifactsForErasure wipes payload_enc on unpurged artifacts for userID.
	PurgeUserExportArtifactsForErasure(ctx context.Context, db repository.DBTX, userID uuid.UserID, purgedAt time.Time) (int64, error)

	// ScrubUserGdprRequestsForErasure clears user_statement_enc and closes superseded open DSRs.
	ScrubUserGdprRequestsForErasure(ctx context.Context, db repository.DBTX, userID uuid.UserID, excludeRequestID uuid.UUID, closedReason string, now time.Time) (int64, error)

	// ListDueScheduledErasureIDs lists due GRACE_PERIOD ERASURE DSR IDs ordered oldest due first.
	ListDueScheduledErasureIDs(ctx context.Context, db repository.DBTX, now time.Time, limit int) ([]uuid.UUID, error)

	// LockDueScheduledErasureForUpdate claims a single due ERASURE DSR with FOR UPDATE SKIP LOCKED.
	LockDueScheduledErasureForUpdate(ctx context.Context, db repository.DBTX, requestID uuid.UUID, now time.Time) (repository.StoredGdprRequest, error)

	// PurgeExpiredExportArtifacts wipes payload_enc on up to limit expired export artifacts.
	PurgeExpiredExportArtifacts(ctx context.Context, db repository.DBTX, now time.Time, limit int) (int64, error)

	// CollectGdprSLAMetrics returns strictly aggregate DSR counts and overdue SLA count.
	CollectGdprSLAMetrics(ctx context.Context, db repository.DBTX, now time.Time) (repository.GdprSLAMetricCounts, error)

	// GetExportArtifactByRequestID fetches the 1:1 gdpr_export_artifacts row for requestID.
	GetExportArtifactByRequestID(ctx context.Context, db repository.DBTX, requestID uuid.UUID) (repository.StoredGdprExportArtifact, error)

	// MarkExportArtifactDownloaded stamps downloaded_at on an unpurged, unexpired artifact owned by userID.
	MarkExportArtifactDownloaded(ctx context.Context, db repository.DBTX, artifactID uuid.UUID, userID uuid.UserID, downloadedAt time.Time) (time.Time, error)

	// CollectUserAdminExportSnapshot collects sanitized user_admin.* rows for Art. 15/20 export assembly.
	CollectUserAdminExportSnapshot(ctx context.Context, db repository.DBTX, userID uuid.UserID) (repository.UserAdminExportSnapshot, error)

	// WithSweepAdvisoryLock coordinates exclusive gdpr-sweep execution across horizontal replicas.
	WithSweepAdvisoryLock(ctx context.Context, lockID int64, fn func(ctx context.Context) error) (bool, error)
}

// GdprSLAMetricsRecorder updates low-cardinality Prometheus GDPR SLA metrics
// (princesspink_useradmin_gdpr_requests_total and
// princesspink_useradmin_gdpr_overdue_requests) without ever attaching PII or
// high-cardinality labels (ADR-0004, ADR-0025).
type GdprSLAMetricsRecorder interface {
	// RecordRequestTransition increments princesspink_useradmin_gdpr_requests_total{request_type,status}.
	RecordRequestTransition(ctx context.Context, reqType domain.GdprRequestType, status domain.GdprRequestStatus)

	// SetOverdueRequests records princesspink_useradmin_gdpr_overdue_requests.
	SetOverdueRequests(ctx context.Context, overdue int64)
}

// GdprSweepDryRunCounter counts pending GDPR retention and erasure work in
// read-only dry-run mode without modifying any database rows (ADR-0025).
type GdprSweepDryRunCounter interface {
	// CountPendingSweepCandidates inspects pending sweep counts as of cutoffs.
	CountPendingSweepCandidates(ctx context.Context, db repository.DBTX, cutoffs repository.GdprSweepCutoffs) (repository.GdprSweepCandidateCounts, error)
}

// Compile-time assertions that PostgreSQL repositories satisfy [GdprService] ports.
var (
	_ GdprUserStore          = (*repository.UserRepository)(nil)
	_ GdprSessionStore       = (*repository.SessionRepository)(nil)
	_ GdprMFAStore           = (*repository.MFARepository)(nil)
	_ GdprTokenStore         = (*repository.AuthTokenRepository)(nil)
	_ GdprGroupStore         = (*repository.GroupRepository)(nil)
	_ GdprGovernanceStore    = (*repository.GovernanceRepository)(nil)
	_ GdprStore              = (*repository.GdprRepository)(nil)
	_ GdprSweepDryRunCounter = (*repository.GdprRepository)(nil)
)
