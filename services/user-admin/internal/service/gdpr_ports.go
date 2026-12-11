// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/user-admin/internal/domain"
	"github.com/ladrost/princesspink/services/user-admin/internal/repository"
)

// GdprUserStore defines user lookup and row locking methods consumed by [GdprService].
type GdprUserStore interface {
	// GetUserByID fetches a user row by UUIDv7 without acquiring a row lock.
	GetUserByID(ctx context.Context, db repository.DBTX, userID uuid.UserID) (repository.StoredUser, error)

	// GetUserByIDForUpdate locks and fetches a user row inside a transaction.
	GetUserByIDForUpdate(ctx context.Context, db repository.DBTX, userID uuid.UserID) (repository.StoredUser, error)
}

// GdprSessionStore defines session validation methods consumed by [GdprService].
type GdprSessionStore interface {
	// GetSessionByID retrieves a session row by UUIDv7.
	GetSessionByID(ctx context.Context, db repository.DBTX, sessionID uuid.UUID) (repository.StoredSession, error)
}

// GdprMFAStore defines TOTP verification and anti-replay state updates consumed by [GdprService].
type GdprMFAStore interface {
	// ListVerifiedMFACredentials lists verified MFA factors for userID.
	ListVerifiedMFACredentials(ctx context.Context, db repository.DBTX, userID uuid.UserID) ([]repository.StoredMFACredential, error)

	// AdvanceTOTPTimestep atomically advances last_used_timestep if step is strictly newer.
	AdvanceTOTPTimestep(ctx context.Context, db repository.DBTX, credID uuid.UUID, userID uuid.UserID, step int64) (bool, error)
}

// GdprStore defines the consumer-side PostgreSQL persistence contract consumed
// by [GdprService] for GDPR DSRs, Art. 15/20 encrypted export artifacts, and
// sanitized user_admin.* export snapshots (ADR-0024, ADR-0025).
type GdprStore interface {
	// HasOpenGdprRequest reports whether userID has an active DSR of type reqType.
	HasOpenGdprRequest(ctx context.Context, db repository.DBTX, userID uuid.UserID, reqType domain.GdprRequestType) (bool, error)

	// GetLatestExportArtifactForUser returns the newest gdpr_export_artifacts row for userID.
	GetLatestExportArtifactForUser(ctx context.Context, db repository.DBTX, userID uuid.UserID) (repository.StoredGdprExportArtifact, error)

	// CreateAccessExportRequestAndArtifact inserts the ACCESS_EXPORT DSR and sealed export artifact atomically.
	CreateAccessExportRequestAndArtifact(ctx context.Context, db repository.DBTX, req repository.StoredGdprRequest, artifact repository.StoredGdprExportArtifact) (repository.StoredGdprRequest, repository.StoredGdprExportArtifact, error)

	// GetGdprRequestByID fetches a single DSR and its Art. 19 recipient acknowledgments.
	GetGdprRequestByID(ctx context.Context, db repository.DBTX, requestID uuid.UUID) (repository.StoredGdprRequest, error)

	// GetExportArtifactByRequestID fetches the 1:1 gdpr_export_artifacts row for requestID.
	GetExportArtifactByRequestID(ctx context.Context, db repository.DBTX, requestID uuid.UUID) (repository.StoredGdprExportArtifact, error)

	// MarkExportArtifactDownloaded stamps downloaded_at on an unpurged, unexpired artifact owned by userID.
	MarkExportArtifactDownloaded(ctx context.Context, db repository.DBTX, artifactID uuid.UUID, userID uuid.UserID, downloadedAt time.Time) (time.Time, error)

	// CollectUserAdminExportSnapshot collects sanitized user_admin.* rows for Art. 15/20 export assembly.
	CollectUserAdminExportSnapshot(ctx context.Context, db repository.DBTX, userID uuid.UserID) (repository.UserAdminExportSnapshot, error)
}

// Compile-time assertions that PostgreSQL repositories satisfy [GdprService] ports.
var (
	_ GdprUserStore    = (*repository.UserRepository)(nil)
	_ GdprSessionStore = (*repository.SessionRepository)(nil)
	_ GdprMFAStore     = (*repository.MFARepository)(nil)
	_ GdprStore        = (*repository.GdprRepository)(nil)
)
