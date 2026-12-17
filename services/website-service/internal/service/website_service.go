// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"golang.org/x/sync/errgroup"

	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/website-service/internal/config"
	"github.com/ladrost/princesspink/services/website-service/internal/domain"
	"github.com/ladrost/princesspink/services/website-service/internal/repository"
)

// PreviewDraftResult carries the compiled HTML, integrity digest, and
// non-blocking sanitization warnings produced by [WebsiteService.PreviewPageDraft].
type PreviewDraftResult struct {
	// RenderedHTML is the allow-list sanitized HTML output.
	RenderedHTML string

	// ContentSHA384 is the 96-character lowercase hex SHA-384 digest.
	ContentSHA384 string

	// PolicyWarnings lists any non-blocking formatting or sanitization notices.
	PolicyWarnings []string
}

// GetPageResult wraps a conditional page fetch supporting ETag 304 responses.
type GetPageResult struct {
	// View holds the active published PageView when NotModified is false.
	View domain.PageView

	// NotModified is true when the caller's If-None-Match ETag matched View.ETag.
	NotModified bool
}

// UpsertSnapshotInput carries inputs for [WebsiteService.UpsertPortalSnapshot].
type UpsertSnapshotInput struct {
	// SourceService names the originating PrincessPink microservice.
	SourceService string

	// SourceServiceVersion stamps the originating service SemVer.
	SourceServiceVersion string

	// WidgetKey selects the target /portal/* snapshot slot.
	WidgetKey domain.PortalWidgetKey

	// PayloadJSON carries sanitized non-PII JSON bytes.
	PayloadJSON []byte

	// RequiredRoles specifies RBAC roles permitted to view the widget.
	RequiredRoles []domain.Role

	// CorrelationID links the refresh back to the triggering workflow.
	CorrelationID uuid.CorrelationID

	// TTLSeconds overrides default freshness duration in [1, 86400].
	TTLSeconds int64
}

// CollectUserDataExportResult carries website-service's GDPR Art. 15/20 slice.
type CollectUserDataExportResult struct {
	// PayloadJSON holds serialized JSON data when HasData is true.
	PayloadJSON []byte

	// HasData reports whether the user owns authored revisions or publications.
	HasData bool
}

// WebsiteServiceOption customizes [NewWebsiteService].
type WebsiteServiceOption func(*websiteServiceOptions)

type websiteServiceOptions struct {
	clock          Clock
	compiler       *domain.MarkdownCompiler
	portalFetchers map[domain.PortalWidgetKey]PortalWidgetFetcher
	outboxWakeFn   func()
	requireMFA     bool
}

// WithClock overrides wall-clock UTC time for deterministic testing.
func WithClock(clock Clock) WebsiteServiceOption {
	return func(o *websiteServiceOptions) {
		if clock != nil {
			o.clock = clock
		}
	}
}

// WithPortalFetcher registers an optional upstream fetcher for a closed
// [domain.PortalWidgetKey], supporting bounded errgroup refresh with graceful
// degradation when the upstream tier is sleeping or offline.
func WithPortalFetcher(key domain.PortalWidgetKey, fetcher PortalWidgetFetcher) WebsiteServiceOption {
	return func(o *websiteServiceOptions) {
		if key.IsValid() && fetcher != nil {
			o.portalFetchers[key] = fetcher
		}
	}
}

// WithOutboxNotify registers an optional wake callback invoked immediately
// after transactional outbox commits.
func WithOutboxNotify(fn func()) WebsiteServiceOption {
	return func(o *websiteServiceOptions) {
		o.outboxWakeFn = fn
	}
}

// WebsiteService implements all website-service use cases: public system-page
// retrieval, RBAC-gated custom pages, MFA-verified SYSTEM_ADMIN drafting/
// previewing/publishing/rollback, protected system-page locks, buffered /portal/*
// snapshots with graceful degradation, and GDPR Art. 15/20 export collection.
type WebsiteService struct {
	pages         PageStore
	snapshots     SnapshotStore
	authorizer    Authorizer
	compiler      *domain.MarkdownCompiler
	clock         Clock
	logger        *slog.Logger
	portalFetcher map[domain.PortalWidgetKey]PortalWidgetFetcher
	outboxWakeFn  func()
	portalCfg     svccfg.PortalConfig
	serviceVer    string
	requireMFA    bool

	pageReadsCounter    metric.Int64Counter
	mutationsCounter    metric.Int64Counter
	snapshotReadCounter metric.Int64Counter
}

// NewWebsiteService constructs a validated [WebsiteService].
func NewWebsiteService(
	pages PageStore,
	snapshots SnapshotStore,
	authorizer Authorizer,
	portalCfg svccfg.PortalConfig,
	requireAdminMFA bool,
	serviceVersion string,
	logger *slog.Logger,
	rt *telemetry.Runtime,
	opts ...WebsiteServiceOption,
) (*WebsiteService, error) {
	if pages == nil {
		return nil, fmt.Errorf("%w: page store is nil", domain.ErrInvalidArgument)
	}
	if snapshots == nil {
		return nil, fmt.Errorf("%w: snapshot store is nil", domain.ErrInvalidArgument)
	}
	if authorizer == nil {
		return nil, fmt.Errorf("%w: authorizer is nil", domain.ErrInvalidArgument)
	}
	if err := portalCfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate portal config: %w", err)
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if strings.TrimSpace(serviceVersion) == "" {
		serviceVersion = "0.1.0"
	}

	options := websiteServiceOptions{
		clock:          systemClock{},
		compiler:       domain.NewMarkdownCompiler(),
		portalFetchers: make(map[domain.PortalWidgetKey]PortalWidgetFetcher),
		requireMFA:     requireAdminMFA,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}

	svc := &WebsiteService{
		pages:         pages,
		snapshots:     snapshots,
		authorizer:    authorizer,
		compiler:      options.compiler,
		clock:         options.clock,
		logger:        logger,
		portalFetcher: options.portalFetchers,
		outboxWakeFn:  options.outboxWakeFn,
		portalCfg:     portalCfg,
		serviceVer:    serviceVersion,
		requireMFA:    options.requireMFA,
	}

	if rt != nil {
		meter := rt.MeterProvider().Meter("github.com/ladrost/princesspink/services/website-service/internal/service")
		var err error
		svc.pageReadsCounter, err = meter.Int64Counter(
			"princesspink_website_page_reads",
			metric.WithDescription("Total static webpage reads partitioned by access_scope and outcome."),
		)
		if err != nil {
			return nil, fmt.Errorf("create page reads counter: %w", err)
		}
		svc.mutationsCounter, err = meter.Int64Counter(
			"princesspink_website_editorial_mutations",
			metric.WithDescription("Total authenticated SYSTEM_ADMIN static website editorial mutations."),
		)
		if err != nil {
			return nil, fmt.Errorf("create mutations counter: %w", err)
		}
		svc.snapshotReadCounter, err = meter.Int64Counter(
			"princesspink_website_portal_snapshot_fetches",
			metric.WithDescription("Total /portal/* snapshot fetches partitioned by widget_key and freshness."),
		)
		if err != nil {
			return nil, fmt.Errorf("create portal snapshot counter: %w", err)
		}
	}

	return svc, nil
}

// ServiceVersion returns the embedded semantic version of website-service.
func (s *WebsiteService) ServiceVersion() string {
	return s.serviceVer
}

// GetPublicSystemPage returns one of the three strictly public system pages
// (LANDING_PAGE, IMPRINT, PRIVACY_POLICY) with conditional ETag support.
func (s *WebsiteService) GetPublicSystemPage(
	ctx context.Context,
	pageType domain.PublicSystemPageType,
	locale string,
	ifNoneMatchETag string,
) (GetPageResult, error) {
	view, err := s.pages.GetPublishedPublicSystemPage(ctx, pageType, locale)
	if err != nil {
		s.recordPageRead(ctx, "PUBLIC", "error")
		return GetPageResult{}, err
	}
	if domain.ETagMatches(ifNoneMatchETag, view.ETag) {
		s.recordPageRead(ctx, "PUBLIC", "not_modified")
		return GetPageResult{View: view, NotModified: true}, nil
	}
	s.recordPageRead(ctx, "PUBLIC", "ok")
	return GetPageResult{View: view}, nil
}

// GetCustomPage authorizes the caller synchronously against user-admin, verifies
// the caller's role belongs to page_allowed_roles, and returns the published
// CUSTOM_STATIC page (never serving system pages).
func (s *WebsiteService) GetCustomPage(
	ctx context.Context,
	actor domain.Actor,
	slug string,
	locale string,
	ifNoneMatchETag string,
) (GetPageResult, error) {
	if actor.UserID.IsNil() {
		return GetPageResult{}, fmt.Errorf("%w: authenticated actor required for custom pages", domain.ErrUnauthenticated)
	}
	normSlug, err := domain.ValidateSlug(domain.PageTypeCustomStatic, slug)
	if err != nil {
		return GetPageResult{}, err
	}

	resolvedRole, err := s.authorizer.AuthorizeAction(
		ctx,
		actor,
		useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_WEBSITE_READ_CUSTOM_PAGE,
		nil,
		false,
	)
	if err != nil {
		s.recordPageRead(ctx, "AUTHENTICATED_RBAC", "denied")
		return GetPageResult{}, err
	}

	view, err := s.pages.GetPublishedCustomPage(ctx, normSlug, locale)
	if err != nil {
		s.recordPageRead(ctx, "AUTHENTICATED_RBAC", "not_found")
		return GetPageResult{}, err
	}

	if !slices.Contains(view.Page.AllowedRoles, resolvedRole) {
		s.recordPageRead(ctx, "AUTHENTICATED_RBAC", "denied")
		return GetPageResult{}, fmt.Errorf("%w: role %s is not permitted to read /pages/%s", domain.ErrPermissionDenied, resolvedRole, normSlug)
	}

	if domain.ETagMatches(ifNoneMatchETag, view.ETag) {
		s.recordPageRead(ctx, "AUTHENTICATED_RBAC", "not_modified")
		return GetPageResult{View: view, NotModified: true}, nil
	}
	s.recordPageRead(ctx, "AUTHENTICATED_RBAC", "ok")
	return GetPageResult{View: view}, nil
}

// ListPages lists pages for an MFA-verified SYSTEM_ADMIN.
func (s *WebsiteService) ListPages(
	ctx context.Context,
	actor domain.Actor,
	accessScope *domain.PageAccessScope,
	localeFilter string,
) ([]domain.StaticPage, error) {
	if _, err := s.authorizeAdmin(ctx, actor, nil); err != nil {
		return nil, err
	}
	return s.pages.ListPages(ctx, accessScope, localeFilter)
}

// ListPageRevisions returns all decrypted revisions for pageID for an
// MFA-verified SYSTEM_ADMIN.
func (s *WebsiteService) ListPageRevisions(ctx context.Context, actor domain.Actor, pageID uuid.UUID) ([]domain.PageRevision, error) {
	if pageID.IsNil() {
		return nil, fmt.Errorf("%w: page_id must not be nil", domain.ErrInvalidArgument)
	}
	if _, err := s.authorizeAdmin(ctx, actor, &pageID); err != nil {
		return nil, err
	}
	return s.pages.ListPageRevisions(ctx, pageID)
}

// GetPageRevision returns a single decrypted revision and its owning [domain.StaticPage]
// metadata for an MFA-verified SYSTEM_ADMIN.
func (s *WebsiteService) GetPageRevision(ctx context.Context, actor domain.Actor, pageID, revisionID uuid.UUID) (domain.StaticPage, domain.PageRevision, error) {
	if pageID.IsNil() || revisionID.IsNil() {
		return domain.StaticPage{}, domain.PageRevision{}, fmt.Errorf("%w: page_id and revision_id must not be nil", domain.ErrInvalidArgument)
	}
	if _, err := s.authorizeAdmin(ctx, actor, &pageID); err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	return s.pages.GetPageRevision(ctx, pageID, revisionID)
}

// CreateCustomPage creates a new CUSTOM_STATIC page, non-empty RBAC role
// allow-list, and initial encrypted DRAFT revision 1.
func (s *WebsiteService) CreateCustomPage(
	ctx context.Context,
	actor domain.Actor,
	slug string,
	locale string,
	title string,
	metaDescription string,
	contentMarkdown string,
	showcaseConfig map[string]any,
	allowedRoles []domain.Role,
	changeSummary string,
) (domain.StaticPage, domain.PageRevision, error) {
	if _, err := s.authorizeAdmin(ctx, actor, nil); err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}

	normSlug, err := domain.ValidateSlug(domain.PageTypeCustomStatic, slug)
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	normLocale, err := domain.NormalizeLocale(locale)
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	normRoles, err := domain.ValidateAllowedRoles(domain.PageTypeCustomStatic, allowedRoles, true)
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	normTitle, err := domain.ValidateTitle(title)
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	normMeta, err := domain.ValidateMetaDescription(metaDescription)
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	normSum, err := domain.ValidateChangeSummary(changeSummary)
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	if scErr := domain.ValidateShowcaseConfig(domain.PageAccessScopeAuthenticatedRBAC, showcaseConfig); scErr != nil {
		return domain.StaticPage{}, domain.PageRevision{}, scErr
	}
	compiled, err := s.compiler.Compile(contentMarkdown)
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	showcaseBytes, err := marshalCanonicalShowcase(showcaseConfig)
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	contentSHA := domain.ComputeContentSHA384(normTitle, normMeta, compiled.NormalizedMarkdown, compiled.RenderedHTML, showcaseBytes)

	page, rev, err := s.pages.CreateCustomPage(ctx, repository.CreateCustomPageParams{
		Slug:            normSlug,
		Locale:          normLocale,
		Title:           normTitle,
		MetaDescription: normMeta,
		ContentMarkdown: compiled.NormalizedMarkdown,
		RenderedHTML:    compiled.RenderedHTML,
		ContentSHA384:   contentSHA,
		ShowcaseConfig:  showcaseConfig,
		AllowedRoles:    normRoles,
		ChangeSummary:   normSum,
		AuthorUserID:    actor.UserID,
		ServiceVersion:  s.serviceVer,
	})
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	s.recordMutation(ctx, "create_custom_page")
	return page, rev, nil
}

// SavePageDraft compiles, sanitizes, policy-checks, and stores an encrypted
// DRAFT revision (either updating an existing DRAFT or appending next revision).
func (s *WebsiteService) SavePageDraft(
	ctx context.Context,
	actor domain.Actor,
	pageID uuid.UUID,
	expectedVersion int64,
	draftRevisionID *uuid.UUID,
	title string,
	metaDescription string,
	contentMarkdown string,
	showcaseConfig map[string]any,
	allowedRoles []domain.Role,
	changeSummary string,
) (domain.StaticPage, domain.PageRevision, error) {
	if pageID.IsNil() {
		return domain.StaticPage{}, domain.PageRevision{}, fmt.Errorf("%w: page_id must not be nil", domain.ErrInvalidArgument)
	}
	if expectedVersion < 1 {
		return domain.StaticPage{}, domain.PageRevision{}, fmt.Errorf("%w: expected_version must be >= 1", domain.ErrInvalidArgument)
	}
	if draftRevisionID != nil && draftRevisionID.IsNil() {
		return domain.StaticPage{}, domain.PageRevision{}, fmt.Errorf("%w: draft_revision_id must not be nil when supplied", domain.ErrInvalidArgument)
	}
	if _, err := s.authorizeAdmin(ctx, actor, &pageID); err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}

	normTitle, err := domain.ValidateTitle(title)
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	normMeta, err := domain.ValidateMetaDescription(metaDescription)
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	normSum, err := domain.ValidateChangeSummary(changeSummary)
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	compiled, err := s.compiler.Compile(contentMarkdown)
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	showcaseBytes, err := marshalCanonicalShowcase(showcaseConfig)
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	contentSHA := domain.ComputeContentSHA384(normTitle, normMeta, compiled.NormalizedMarkdown, compiled.RenderedHTML, showcaseBytes)

	page, rev, err := s.pages.SavePageDraft(ctx, repository.SavePageDraftParams{
		PageID:          pageID,
		ExpectedVersion: expectedVersion,
		DraftRevisionID: draftRevisionID,
		Title:           normTitle,
		MetaDescription: normMeta,
		ContentMarkdown: compiled.NormalizedMarkdown,
		RenderedHTML:    compiled.RenderedHTML,
		ContentSHA384:   contentSHA,
		ShowcaseConfig:  showcaseConfig,
		AllowedRoles:    allowedRoles,
		ChangeSummary:   normSum,
		AuthorUserID:    actor.UserID,
		ServiceVersion:  s.serviceVer,
	})
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	s.recordMutation(ctx, "save_page_draft")
	return page, rev, nil
}

// PreviewPageDraft compiles and sanitizes candidate Markdown without persisting state.
func (s *WebsiteService) PreviewPageDraft(
	ctx context.Context,
	actor domain.Actor,
	pageType domain.PageType,
	title string,
	metaDescription string,
	contentMarkdown string,
	showcaseConfig map[string]any,
) (PreviewDraftResult, error) {
	if !pageType.IsValid() {
		return PreviewDraftResult{}, fmt.Errorf("%w: invalid page_type", domain.ErrInvalidArgument)
	}
	if _, err := s.authorizeAdmin(ctx, actor, nil); err != nil {
		return PreviewDraftResult{}, err
	}
	if err := domain.ValidateShowcaseConfig(pageType.AccessScope(), showcaseConfig); err != nil {
		return PreviewDraftResult{}, err
	}
	normTitle, err := domain.ValidateTitle(title)
	if err != nil {
		return PreviewDraftResult{}, err
	}
	normMeta, err := domain.ValidateMetaDescription(metaDescription)
	if err != nil {
		return PreviewDraftResult{}, err
	}
	compiled, err := s.compiler.Compile(contentMarkdown)
	if err != nil {
		return PreviewDraftResult{}, err
	}
	showcaseBytes, err := marshalCanonicalShowcase(showcaseConfig)
	if err != nil {
		return PreviewDraftResult{}, err
	}
	contentSHA := domain.ComputeContentSHA384(normTitle, normMeta, compiled.NormalizedMarkdown, compiled.RenderedHTML, showcaseBytes)

	return PreviewDraftResult{
		RenderedHTML:   compiled.RenderedHTML,
		ContentSHA384:  contentSHA,
		PolicyWarnings: compiled.PolicyWarnings,
	}, nil
}

// PublishPageRevision seals a DRAFT revision as PUBLISHED, switches
// website.page_publications atomically, and emits website.page.published.
func (s *WebsiteService) PublishPageRevision(
	ctx context.Context,
	actor domain.Actor,
	pageID uuid.UUID,
	revisionID uuid.UUID,
	expectedVersion int64,
) (domain.PageView, error) {
	if pageID.IsNil() || revisionID.IsNil() {
		return domain.PageView{}, fmt.Errorf("%w: page_id and revision_id must not be nil", domain.ErrInvalidArgument)
	}
	if expectedVersion < 1 {
		return domain.PageView{}, fmt.Errorf("%w: expected_version must be >= 1", domain.ErrInvalidArgument)
	}
	if _, err := s.authorizeAdmin(ctx, actor, &pageID); err != nil {
		return domain.PageView{}, err
	}

	view, err := s.pages.PublishPageRevision(ctx, repository.PublishPageRevisionParams{
		PageID:            pageID,
		RevisionID:        revisionID,
		PublishedByUserID: actor.UserID,
		ExpectedVersion:   expectedVersion,
		BuildOutbox: func(page domain.StaticPage, rev domain.PageRevision, _ *uuid.UUID, publishedAt time.Time) (domain.OutboxEvent, error) {
			return buildPagePublishedOutboxEvent(ctx, s.serviceVer, actor.CorrelationID, page, rev, actor.UserID, publishedAt)
		},
	})
	if err != nil {
		return domain.PageView{}, err
	}
	s.notifyOutbox()
	s.recordMutation(ctx, "publish_page_revision")
	return view, nil
}

// RollbackPage switches website.page_publications back to an earlier PUBLISHED
// revision and emits website.page.rolled_back without mutating revisions.
func (s *WebsiteService) RollbackPage(
	ctx context.Context,
	actor domain.Actor,
	pageID uuid.UUID,
	targetRevisionID uuid.UUID,
	expectedVersion int64,
	rationale string,
) (domain.PageView, error) {
	if pageID.IsNil() || targetRevisionID.IsNil() {
		return domain.PageView{}, fmt.Errorf("%w: page_id and target_revision_id must not be nil", domain.ErrInvalidArgument)
	}
	if expectedVersion < 1 {
		return domain.PageView{}, fmt.Errorf("%w: expected_version must be >= 1", domain.ErrInvalidArgument)
	}
	if _, err := domain.ValidateRationale(rationale); err != nil {
		return domain.PageView{}, err
	}
	if _, err := s.authorizeAdmin(ctx, actor, &pageID); err != nil {
		return domain.PageView{}, err
	}

	view, err := s.pages.RollbackPage(ctx, repository.RollbackPageParams{
		PageID:            pageID,
		TargetRevisionID:  targetRevisionID,
		PublishedByUserID: actor.UserID,
		ExpectedVersion:   expectedVersion,
		BuildOutbox: func(page domain.StaticPage, rev domain.PageRevision, prevID *uuid.UUID, publishedAt time.Time) (domain.OutboxEvent, error) {
			return buildPageRolledBackOutboxEvent(ctx, s.serviceVer, actor.CorrelationID, page, rev, prevID, actor.UserID, publishedAt)
		},
	})
	if err != nil {
		return domain.PageView{}, err
	}
	s.notifyOutbox()
	s.recordMutation(ctx, "rollback_page")
	return view, nil
}

// UnpublishCustomPage unpublishes an authenticated CUSTOM_STATIC page while
// unconditionally blocking protected PUBLIC system pages.
func (s *WebsiteService) UnpublishCustomPage(
	ctx context.Context,
	actor domain.Actor,
	pageID uuid.UUID,
	expectedVersion int64,
	rationale string,
) (domain.StaticPage, error) {
	if pageID.IsNil() {
		return domain.StaticPage{}, fmt.Errorf("%w: page_id must not be nil", domain.ErrInvalidArgument)
	}
	if expectedVersion < 1 {
		return domain.StaticPage{}, fmt.Errorf("%w: expected_version must be >= 1", domain.ErrInvalidArgument)
	}
	if _, err := domain.ValidateRationale(rationale); err != nil {
		return domain.StaticPage{}, err
	}
	if _, err := s.authorizeAdmin(ctx, actor, &pageID); err != nil {
		return domain.StaticPage{}, err
	}

	page, err := s.pages.UnpublishCustomPage(ctx, pageID, expectedVersion)
	if err != nil {
		return domain.StaticPage{}, err
	}
	s.recordMutation(ctx, "unpublish_custom_page")
	return page, nil
}

// GetPortalSnapshot enforces login-wall and per-widget RBAC via user-admin,
// returns fresh buffered /portal/* snapshots, refreshes stale/missing entries
// when an upstream fetcher is active, and gracefully degrades to stale cached
// snapshots whenever upstream tiers are asleep or unavailable (ADR-0013, ADR-0018).
func (s *WebsiteService) GetPortalSnapshot(
	ctx context.Context,
	actor domain.Actor,
	widgetKey domain.PortalWidgetKey,
) (*domain.PortalWidgetSnapshot, error) {
	if actor.UserID.IsNil() {
		return nil, fmt.Errorf("%w: authenticated actor required for /portal/* snapshots", domain.ErrUnauthenticated)
	}
	if !widgetKey.IsValid() {
		return nil, fmt.Errorf("%w: invalid portal widget_key", domain.ErrInvalidArgument)
	}

	action, ok := portalActionForWidget(widgetKey)
	if !ok {
		return nil, fmt.Errorf("%w: unsupported portal widget_key", domain.ErrInvalidArgument)
	}
	resolvedRole, err := s.authorizer.AuthorizeAction(ctx, actor, action, nil, false)
	if err != nil {
		return nil, err
	}
	if !widgetKey.IsRoleAllowed(resolvedRole) {
		return nil, fmt.Errorf("%w: role %s cannot inspect widget %s", domain.ErrPermissionDenied, resolvedRole, widgetKey)
	}

	now := s.clock.Now().UTC()
	cached, err := s.snapshots.GetByWidgetKey(ctx, widgetKey, now)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	hasCached := err == nil
	if hasCached && len(cached.RequiredRoles) > 0 && !slices.Contains(cached.RequiredRoles, resolvedRole) {
		return nil, fmt.Errorf("%w: role %s is excluded from cached widget %s", domain.ErrPermissionDenied, resolvedRole, widgetKey)
	}
	if hasCached && !cached.IsStale {
		s.recordSnapshotFetch(ctx, widgetKey, "fresh")
		return &cached, nil
	}

	// Attempt bounded upstream refresh when cache is absent or expired.
	if refreshed, refreshErr := s.tryRefreshWidget(ctx, widgetKey, actor.CorrelationID); refreshErr == nil && refreshed != nil {
		s.recordSnapshotFetch(ctx, widgetKey, "refreshed")
		return refreshed, nil
	} else if refreshErr != nil {
		s.logger.WarnContext(ctx, "portal snapshot upstream refresh failed; applying graceful degradation",
			slog.String("widget_key", widgetKey.String()),
			slog.String("error", refreshErr.Error()),
		)
	}

	if hasCached {
		cached.IsStale = true
		s.recordSnapshotFetch(ctx, widgetKey, "stale_fallback")
		return &cached, nil
	}
	s.recordSnapshotFetch(ctx, widgetKey, "unavailable")
	return nil, nil
}

// RefreshPortalSnapshots fans out concurrent bounded refreshes across all
// registered [PortalWidgetFetcher] adapters using errgroup, tolerating
// individual upstream unavailability cleanly without failing healthy widgets.
func (s *WebsiteService) RefreshPortalSnapshots(ctx context.Context, correlationID uuid.CorrelationID) map[domain.PortalWidgetKey]error {
	results := make(map[domain.PortalWidgetKey]error)
	if len(s.portalFetcher) == 0 {
		return results
	}

	keys := make([]domain.PortalWidgetKey, 0, len(s.portalFetcher)+1)
	for k := range s.portalFetcher {
		keys = append(keys, k)
	}
	if !slices.Contains(keys, domain.PortalWidgetPlatformStatus) {
		keys = append(keys, domain.PortalWidgetPlatformStatus)
	}

	errsCh := make(chan struct {
		key domain.PortalWidgetKey
		err error
	}, len(keys))

	refreshCtx, cancel := context.WithTimeout(ctx, s.portalCfg.RefreshTimeout)
	defer cancel()

	g, gCtx := errgroup.WithContext(refreshCtx)
	g.SetLimit(4)
	for _, key := range keys {
		g.Go(func() error {
			_, err := s.tryRefreshWidget(gCtx, key, correlationID)
			if err != nil {
				errsCh <- struct {
					key domain.PortalWidgetKey
					err error
				}{key: key, err: err}
			}
			// Never abort sibling widget refreshes when one upstream sleeps/fails.
			return nil
		})
	}
	if waitErr := g.Wait(); waitErr != nil {
		s.logger.WarnContext(ctx, "portal snapshot refresh fan-out completed with warning", slog.String("error", waitErr.Error()))
	}
	close(errsCh)

	for item := range errsCh {
		results[item.key] = item.err
	}
	return results
}

// UpsertPortalSnapshot validates, encrypts, and stores a buffered /portal/*
// widget snapshot and emits website.service_results.refreshed.
func (s *WebsiteService) UpsertPortalSnapshot(ctx context.Context, input UpsertSnapshotInput) (domain.PortalWidgetSnapshot, error) {
	if !input.WidgetKey.IsValid() {
		return domain.PortalWidgetSnapshot{}, fmt.Errorf("%w: invalid widget_key", domain.ErrInvalidArgument)
	}
	sourceSvc := strings.TrimSpace(input.SourceService)
	if sourceSvc == "" || len(sourceSvc) > domain.MaxSourceServiceRunes {
		return domain.PortalWidgetSnapshot{}, fmt.Errorf("%w: invalid source_service", domain.ErrInvalidArgument)
	}
	sourceVer := strings.TrimSpace(input.SourceServiceVersion)
	if sourceVer == "" {
		sourceVer = s.serviceVer
	}
	ttl := time.Duration(input.TTLSeconds) * time.Second
	if input.TTLSeconds <= 0 {
		ttl = s.portalCfg.DefaultSnapshotTTL
	} else if input.TTLSeconds > domain.MaxPortalTTLSeconds {
		return domain.PortalWidgetSnapshot{}, fmt.Errorf("%w: ttl_seconds must be in [1, %d]", domain.ErrInvalidArgument, domain.MaxPortalTTLSeconds)
	}

	canonicalPayload, err := domain.ValidatePortalPayloadJSON(input.PayloadJSON)
	if err != nil {
		return domain.PortalWidgetSnapshot{}, err
	}

	roles, err := validateSnapshotRoles(input.WidgetKey, input.RequiredRoles)
	if err != nil {
		return domain.PortalWidgetSnapshot{}, err
	}

	now := s.clock.Now().UTC()
	sha := domain.ComputeBytesSHA384(canonicalPayload)

	snap, err := s.snapshots.Upsert(ctx, repository.UpsertSnapshotParams{
		WidgetKey:      input.WidgetKey,
		SourceService:  sourceSvc,
		PayloadJSON:    canonicalPayload,
		ContentSHA384:  sha,
		RequiredRoles:  roles,
		RefreshedAt:    now,
		ExpiresAt:      now.Add(ttl),
		ServiceVersion: sourceVer,
		BuildOutbox: func(saved domain.PortalWidgetSnapshot) (domain.OutboxEvent, error) {
			return buildSnapshotRefreshedOutboxEvent(ctx, s.serviceVer, input.CorrelationID, saved)
		},
	})
	if err != nil {
		return domain.PortalWidgetSnapshot{}, err
	}
	s.notifyOutbox()
	return snap, nil
}

// CollectUserDataExport implements UserDataExportCollector for EU GDPR Art. 15
// and Art. 20 federated personal data portability (ADR-0025).
func (s *WebsiteService) CollectUserDataExport(ctx context.Context, userID uuid.UserID) (CollectUserDataExportResult, error) {
	if userID.IsNil() {
		return CollectUserDataExportResult{}, fmt.Errorf("%w: user_id must not be nil", domain.ErrInvalidArgument)
	}

	section, err := s.pages.CollectUserDataExport(ctx, userID)
	if err != nil {
		return CollectUserDataExportResult{}, err
	}
	if len(section.AuthoredRevisions) == 0 && len(section.Publications) == 0 {
		return CollectUserDataExportResult{HasData: false}, nil
	}

	encoded, err := json.Marshal(section)
	if err != nil {
		return CollectUserDataExportResult{}, fmt.Errorf("marshal website-service gdpr export section: %w", err)
	}
	return CollectUserDataExportResult{
		HasData:     true,
		PayloadJSON: encoded,
	}, nil
}

func (s *WebsiteService) tryRefreshWidget(
	ctx context.Context,
	widgetKey domain.PortalWidgetKey,
	correlationID uuid.CorrelationID,
) (*domain.PortalWidgetSnapshot, error) {
	fetcher, hasFetcher := s.portalFetcher[widgetKey]
	if !hasFetcher {
		if widgetKey == domain.PortalWidgetPlatformStatus {
			payload, err := json.Marshal(map[string]any{
				"status":          "operational",
				"website_service": s.serviceVer,
				"refreshed_at":    s.clock.Now().UTC().Format(time.RFC3339),
			})
			if err != nil {
				return nil, err
			}
			saved, err := s.UpsertPortalSnapshot(ctx, UpsertSnapshotInput{
				WidgetKey:            domain.PortalWidgetPlatformStatus,
				SourceService:        eventProducerService,
				SourceServiceVersion: s.serviceVer,
				PayloadJSON:          payload,
				RequiredRoles:        domain.PortalWidgetPlatformStatus.AllowedRolePolicy(),
				TTLSeconds:           int64(s.portalCfg.DefaultSnapshotTTL.Seconds()),
				CorrelationID:        correlationID,
			})
			if err != nil {
				return nil, err
			}
			return &saved, nil
		}
		return nil, nil
	}

	callCtx, cancel := context.WithTimeout(ctx, s.portalCfg.RefreshTimeout)
	defer cancel()

	srcSvc, srcVer, rawPayload, err := fetcher.FetchWidgetPayload(callCtx, widgetKey, correlationID)
	if err != nil {
		return nil, err
	}
	saved, err := s.UpsertPortalSnapshot(ctx, UpsertSnapshotInput{
		WidgetKey:            widgetKey,
		SourceService:        srcSvc,
		SourceServiceVersion: srcVer,
		PayloadJSON:          rawPayload,
		RequiredRoles:        widgetKey.AllowedRolePolicy(),
		TTLSeconds:           int64(s.portalCfg.DefaultSnapshotTTL.Seconds()),
		CorrelationID:        correlationID,
	})
	if err != nil {
		return nil, err
	}
	return &saved, nil
}

func (s *WebsiteService) authorizeAdmin(ctx context.Context, actor domain.Actor, targetPageID *uuid.UUID) (domain.Role, error) {
	if actor.UserID.IsNil() {
		return "", fmt.Errorf("%w: authenticated SYSTEM_ADMIN actor required", domain.ErrUnauthenticated)
	}
	resolved, err := s.authorizer.AuthorizeAction(
		ctx,
		actor,
		useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_WEBSITE_ADMIN_MUTATE,
		targetPageID,
		s.requireMFA,
	)
	if err != nil {
		return "", err
	}
	if resolved != domain.RoleSystemAdmin {
		return "", fmt.Errorf("%w: role %s is forbidden from website administration", domain.ErrPermissionDenied, resolved)
	}
	return resolved, nil
}

func validateSnapshotRoles(widgetKey domain.PortalWidgetKey, rawRoles []domain.Role) ([]domain.Role, error) {
	if len(rawRoles) == 0 {
		return widgetKey.AllowedRolePolicy(), nil
	}
	seen := make(map[domain.Role]struct{}, len(rawRoles))
	out := make([]domain.Role, 0, len(rawRoles))
	for _, r := range rawRoles {
		if !r.IsValid() {
			return nil, fmt.Errorf("%w: invalid role %q in snapshot required_roles", domain.ErrInvalidArgument, r)
		}
		if !widgetKey.IsRoleAllowed(r) {
			return nil, fmt.Errorf("%w: role %s violates RBAC policy for portal widget %s", domain.ErrPermissionDenied, r, widgetKey)
		}
		if _, dup := seen[r]; dup {
			continue
		}
		seen[r] = struct{}{}
		out = append(out, r)
	}
	slices.Sort(out)
	return out, nil
}

func portalActionForWidget(widgetKey domain.PortalWidgetKey) (useradminv1.AuthorizationAction, bool) {
	switch widgetKey {
	case domain.PortalWidgetWorldChatDirectory:
		return useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_PORTAL_VIEW_WORLDS, true
	case domain.PortalWidgetPopulationStats:
		return useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_PORTAL_VIEW_STATISTICS, true
	case domain.PortalWidgetCommunityAlmanacs, domain.PortalWidgetCodexStats:
		return useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_PORTAL_VIEW_ALMANACS, true
	case domain.PortalWidgetPlatformStatus:
		return useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_PORTAL_VIEW_STATUS, true
	default:
		return useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_UNSPECIFIED, false
	}
}

func marshalCanonicalShowcase(cfg map[string]any) ([]byte, error) {
	if len(cfg) == 0 {
		return []byte(`{}`), nil
	}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("%w: marshal showcase_config: %w", domain.ErrInvalidArgument, err)
	}
	return encoded, nil
}

func (s *WebsiteService) notifyOutbox() {
	if s.outboxWakeFn != nil {
		s.outboxWakeFn()
	}
}

func (s *WebsiteService) recordPageRead(ctx context.Context, accessScope, outcome string) {
	if s.pageReadsCounter != nil {
		s.pageReadsCounter.Add(ctx, 1, metric.WithAttributes(
			attribute.String("access_scope", accessScope),
			attribute.String("outcome", outcome),
		))
	}
}

func (s *WebsiteService) recordMutation(ctx context.Context, op string) {
	if s.mutationsCounter != nil {
		s.mutationsCounter.Add(ctx, 1, metric.WithAttributes(
			attribute.String("operation", op),
		))
	}
}

func (s *WebsiteService) recordSnapshotFetch(ctx context.Context, widgetKey domain.PortalWidgetKey, state string) {
	if s.snapshotReadCounter != nil {
		s.snapshotReadCounter.Add(ctx, 1, metric.WithAttributes(
			attribute.String("widget_key", widgetKey.String()),
			attribute.String("cache_state", state),
		))
	}
}
