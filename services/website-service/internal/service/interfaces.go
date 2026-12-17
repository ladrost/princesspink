// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"time"

	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/website-service/internal/domain"
	"github.com/ladrost/princesspink/services/website-service/internal/repository"
)

// PageStore abstracts website.pages, website.page_allowed_roles,
// website.page_revisions, and website.page_publications persistence.
type PageStore interface {
	GetPublishedPublicSystemPage(ctx context.Context, pageType domain.PublicSystemPageType, locale string) (domain.PageView, error)
	GetPublishedCustomPage(ctx context.Context, slug, locale string) (domain.PageView, error)
	ListPages(ctx context.Context, accessScope *domain.PageAccessScope, localeFilter string) ([]domain.StaticPage, error)
	ListPageRevisions(ctx context.Context, pageID uuid.UUID) ([]domain.PageRevision, error)
	GetPageRevision(ctx context.Context, pageID, revisionID uuid.UUID) (domain.StaticPage, domain.PageRevision, error)
	CreateCustomPage(ctx context.Context, params repository.CreateCustomPageParams) (domain.StaticPage, domain.PageRevision, error)
	SavePageDraft(ctx context.Context, params repository.SavePageDraftParams) (domain.StaticPage, domain.PageRevision, error)
	PublishPageRevision(ctx context.Context, params repository.PublishPageRevisionParams) (domain.PageView, error)
	RollbackPage(ctx context.Context, params repository.RollbackPageParams) (domain.PageView, error)
	UnpublishCustomPage(ctx context.Context, pageID uuid.UUID, expectedVersion int64) (domain.StaticPage, error)
	SeedBootstrapPage(ctx context.Context, seed repository.BootstrapPageSeed) (bool, error)
	CollectUserDataExport(ctx context.Context, userID uuid.UserID) (domain.UserDataExportSection, error)
	ScrubDraftRevisionsForErasedUser(ctx context.Context, userID uuid.UserID) (int64, error)
}

// SnapshotStore abstracts encrypted /portal/* widget snapshot persistence.
type SnapshotStore interface {
	GetByWidgetKey(ctx context.Context, widgetKey domain.PortalWidgetKey, nowUTC time.Time) (domain.PortalWidgetSnapshot, error)
	Upsert(ctx context.Context, params repository.UpsertSnapshotParams) (domain.PortalWidgetSnapshot, error)
}

// Authorizer synchronously verifies active user status, mutually exclusive
// role, and optional MFA compliance via user-admin.AuthorizationService.
type Authorizer interface {
	AuthorizeAction(
		ctx context.Context,
		actor domain.Actor,
		action useradminv1.AuthorizationAction,
		targetResourceID *uuid.UUID,
		requireMFA bool,
	) (domain.Role, error)
}

// GdprAckClient reports Art. 19 downstream erasure fulfillment back to
// user-admin.GdprService.RecordRecipientErasureAck.
type GdprAckClient interface {
	RecordErasureAck(
		ctx context.Context,
		requestID uuid.UUID,
		userID uuid.UUID,
		serviceVersion string,
		correlationID uuid.CorrelationID,
	) error
}

// PortalWidgetFetcher optionally retrieves fresh sanitized non-PII JSON
// summaries for a specific [domain.PortalWidgetKey] from upstream services.
type PortalWidgetFetcher interface {
	FetchWidgetPayload(
		ctx context.Context,
		widgetKey domain.PortalWidgetKey,
		correlationID uuid.CorrelationID,
	) (sourceService string, sourceServiceVersion string, payloadJSON []byte, err error)
}

// Clock provides deterministic UTC timestamps in tests and wall-clock UTC in
// production.
type Clock interface {
	Now() time.Time
}

type systemClock struct{}

func (systemClock) Now() time.Time {
	return time.Now().UTC()
}
