// SPDX-License-Identifier: BSD-3-Clause

package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"testing"
	"time"

	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/website-service/internal/config"
	"github.com/ladrost/princesspink/services/website-service/internal/domain"
	"github.com/ladrost/princesspink/services/website-service/internal/repository"
	"github.com/ladrost/princesspink/services/website-service/internal/service"
)

type memPageRecord struct {
	page        domain.StaticPage
	revisions   []domain.PageRevision
	publishedBy *uuid.UserID
	publishedAt *time.Time
}

type memPageStore struct {
	mu        sync.Mutex
	pages     map[uuid.UUID]*memPageRecord
	bySlugLoc map[string]uuid.UUID
	outbox    []domain.OutboxEvent
	now       time.Time
}

func newMemPageStore() *memPageStore {
	return &memPageStore{
		pages:     make(map[uuid.UUID]*memPageRecord),
		bySlugLoc: make(map[string]uuid.UUID),
		now:       time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC),
	}
}

func (m *memPageStore) GetPublishedPublicSystemPage(_ context.Context, pageType domain.PublicSystemPageType, locale string) (domain.PageView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !pageType.IsValid() {
		return domain.PageView{}, domain.ErrInvalidArgument
	}
	normLoc, err := domain.NormalizeLocale(locale)
	if err != nil {
		return domain.PageView{}, err
	}
	slug, _ := pageType.ToPageType().SystemSlug()
	id, ok := m.bySlugLoc[slug+"|"+normLoc]
	if !ok {
		return domain.PageView{}, domain.ErrNotFound
	}
	rec := m.pages[id]
	if rec.page.PublishedRevisionID == nil {
		return domain.PageView{}, domain.ErrNotFound
	}
	for _, rev := range rec.revisions {
		if rev.ID == *rec.page.PublishedRevisionID {
			return domain.PageView{
				Page:              rec.page,
				Revision:          rev,
				ETag:              domain.FormatStrongETag(rev.ContentSHA384, rev.RevisionNumber),
				ContentSHA384:     rev.ContentSHA384,
				PublishedAt:       *rec.publishedAt,
				PublishedByUserID: *rec.publishedBy,
			}, nil
		}
	}
	return domain.PageView{}, domain.ErrNotFound
}

func (m *memPageStore) GetPublishedCustomPage(_ context.Context, slug, locale string) (domain.PageView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	normLoc, err := domain.NormalizeLocale(locale)
	if err != nil {
		return domain.PageView{}, err
	}
	id, ok := m.bySlugLoc[slug+"|"+normLoc]
	if !ok {
		return domain.PageView{}, domain.ErrNotFound
	}
	rec := m.pages[id]
	if rec.page.PageType != domain.PageTypeCustomStatic || rec.page.PublishedRevisionID == nil {
		return domain.PageView{}, domain.ErrNotFound
	}
	for _, rev := range rec.revisions {
		if rev.ID == *rec.page.PublishedRevisionID {
			return domain.PageView{
				Page:              rec.page,
				Revision:          rev,
				ETag:              domain.FormatStrongETag(rev.ContentSHA384, rev.RevisionNumber),
				ContentSHA384:     rev.ContentSHA384,
				PublishedAt:       *rec.publishedAt,
				PublishedByUserID: *rec.publishedBy,
			}, nil
		}
	}
	return domain.PageView{}, domain.ErrNotFound
}

func (m *memPageStore) ListPages(_ context.Context, accessScope *domain.PageAccessScope, localeFilter string) ([]domain.StaticPage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.StaticPage
	for _, rec := range m.pages {
		if accessScope != nil && rec.page.AccessScope != *accessScope {
			continue
		}
		if localeFilter != "" && rec.page.Locale != localeFilter {
			continue
		}
		out = append(out, rec.page)
	}
	return out, nil
}

func (m *memPageStore) ListPageRevisions(_ context.Context, pageID uuid.UUID) ([]domain.PageRevision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.pages[pageID]
	if !ok {
		return nil, domain.ErrNotFound
	}
	out := append([]domain.PageRevision(nil), rec.revisions...)
	slices.Reverse(out)
	return out, nil
}

func (m *memPageStore) GetPageRevision(_ context.Context, pageID, revisionID uuid.UUID) (domain.StaticPage, domain.PageRevision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.pages[pageID]
	if !ok {
		return domain.StaticPage{}, domain.PageRevision{}, domain.ErrNotFound
	}
	for _, rev := range rec.revisions {
		if rev.ID == revisionID {
			return rec.page, rev, nil
		}
	}
	return domain.StaticPage{}, domain.PageRevision{}, domain.ErrNotFound
}

func (m *memPageStore) CreateCustomPage(_ context.Context, params repository.CreateCustomPageParams) (domain.StaticPage, domain.PageRevision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := params.Slug + "|" + params.Locale
	if _, exists := m.bySlugLoc[key]; exists {
		return domain.StaticPage{}, domain.PageRevision{}, domain.ErrConflict
	}
	pageID, idErr := uuid.NewV7()
	if idErr != nil {
		return domain.StaticPage{}, domain.PageRevision{}, idErr
	}
	revID, idErr := uuid.NewV7()
	if idErr != nil {
		return domain.StaticPage{}, domain.PageRevision{}, idErr
	}
	page := domain.StaticPage{
		ID:           pageID,
		Slug:         params.Slug,
		PageType:     domain.PageTypeCustomStatic,
		Locale:       params.Locale,
		IsSystemPage: false,
		AccessScope:  domain.PageAccessScopeAuthenticatedRBAC,
		Version:      1,
		AllowedRoles: append([]domain.Role(nil), params.AllowedRoles...),
		CreatedAt:    m.now,
		UpdatedAt:    m.now,
	}
	rev := domain.PageRevision{
		ID:              revID,
		PageID:          pageID,
		RevisionNumber:  1,
		Title:           params.Title,
		MetaDescription: params.MetaDescription,
		ContentMarkdown: params.ContentMarkdown,
		RenderedHTML:    params.RenderedHTML,
		ContentSHA384:   params.ContentSHA384,
		ShowcaseConfig:  params.ShowcaseConfig,
		Status:          domain.PageRevisionStatusDraft,
		ChangeSummary:   params.ChangeSummary,
		AuthorUserID:    params.AuthorUserID,
		ServiceVersion:  params.ServiceVersion,
		CreatedAt:       m.now,
	}
	m.pages[pageID] = &memPageRecord{page: page, revisions: []domain.PageRevision{rev}}
	m.bySlugLoc[key] = pageID
	return page, rev, nil
}

func (m *memPageStore) SavePageDraft(_ context.Context, params repository.SavePageDraftParams) (domain.StaticPage, domain.PageRevision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.pages[params.PageID]
	if !ok {
		return domain.StaticPage{}, domain.PageRevision{}, domain.ErrNotFound
	}
	if rec.page.Version != params.ExpectedVersion {
		return domain.StaticPage{}, domain.PageRevision{}, domain.ErrVersionConflict
	}
	if err := domain.ValidateShowcaseConfig(rec.page.AccessScope, params.ShowcaseConfig); err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	if rec.page.IsSystemPage && len(params.AllowedRoles) > 0 {
		return domain.StaticPage{}, domain.PageRevision{}, domain.ErrProtectedSystemPage
	}
	if !rec.page.IsSystemPage && len(params.AllowedRoles) > 0 {
		roles, err := domain.ValidateAllowedRoles(rec.page.PageType, params.AllowedRoles, true)
		if err != nil {
			return domain.StaticPage{}, domain.PageRevision{}, err
		}
		rec.page.AllowedRoles = roles
	}

	var outRev domain.PageRevision
	if params.DraftRevisionID != nil {
		found := false
		for i := range rec.revisions {
			if rec.revisions[i].ID == *params.DraftRevisionID {
				if rec.revisions[i].Status != domain.PageRevisionStatusDraft {
					return domain.StaticPage{}, domain.PageRevision{}, domain.ErrImmutableRevision
				}
				rec.revisions[i].Title = params.Title
				rec.revisions[i].MetaDescription = params.MetaDescription
				rec.revisions[i].ContentMarkdown = params.ContentMarkdown
				rec.revisions[i].RenderedHTML = params.RenderedHTML
				rec.revisions[i].ContentSHA384 = params.ContentSHA384
				rec.revisions[i].ShowcaseConfig = params.ShowcaseConfig
				rec.revisions[i].ChangeSummary = params.ChangeSummary
				rec.revisions[i].AuthorUserID = params.AuthorUserID
				rec.revisions[i].ServiceVersion = params.ServiceVersion
				outRev = rec.revisions[i]
				found = true
				break
			}
		}
		if !found {
			return domain.StaticPage{}, domain.PageRevision{}, domain.ErrNotFound
		}
	} else {
		revID, idErr := uuid.NewV7()
		if idErr != nil {
			return domain.StaticPage{}, domain.PageRevision{}, idErr
		}
		nextNum := len(rec.revisions) + 1
		if nextNum < 1 || nextNum > math.MaxInt32 {
			return domain.StaticPage{}, domain.PageRevision{}, domain.ErrInvalidArgument
		}
		outRev = domain.PageRevision{
			ID:              revID,
			PageID:          rec.page.ID,
			RevisionNumber:  int32(nextNum),
			Title:           params.Title,
			MetaDescription: params.MetaDescription,
			ContentMarkdown: params.ContentMarkdown,
			RenderedHTML:    params.RenderedHTML,
			ContentSHA384:   params.ContentSHA384,
			ShowcaseConfig:  params.ShowcaseConfig,
			Status:          domain.PageRevisionStatusDraft,
			ChangeSummary:   params.ChangeSummary,
			AuthorUserID:    params.AuthorUserID,
			ServiceVersion:  params.ServiceVersion,
			CreatedAt:       m.now,
		}
		rec.revisions = append(rec.revisions, outRev)
	}
	rec.page.Version++
	rec.page.UpdatedAt = m.now
	return rec.page, outRev, nil
}

func (m *memPageStore) commitPublishedRevision(
	rec *memPageRecord,
	rev *domain.PageRevision,
	prevID *uuid.UUID,
	pubBy uuid.UserID,
	buildOutbox func(page domain.StaticPage, rev domain.PageRevision, previousRevID *uuid.UUID, publishedAt time.Time) (domain.OutboxEvent, error),
) (domain.PageView, error) {
	revID := rev.ID
	rec.page.PublishedRevisionID = &revID
	rec.page.Version++
	rec.page.UpdatedAt = m.now
	pubAt := m.now
	rec.publishedAt = &pubAt
	rec.publishedBy = &pubBy
	if buildOutbox != nil {
		ev, err := buildOutbox(rec.page, *rev, prevID, pubAt)
		if err != nil {
			return domain.PageView{}, err
		}
		m.outbox = append(m.outbox, ev)
	}
	return domain.PageView{
		Page:              rec.page,
		Revision:          *rev,
		ETag:              domain.FormatStrongETag(rev.ContentSHA384, rev.RevisionNumber),
		ContentSHA384:     rev.ContentSHA384,
		PublishedAt:       pubAt,
		PublishedByUserID: pubBy,
	}, nil
}

func (m *memPageStore) PublishPageRevision(_ context.Context, params repository.PublishPageRevisionParams) (domain.PageView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.pages[params.PageID]
	if !ok {
		return domain.PageView{}, domain.ErrNotFound
	}
	if rec.page.Version != params.ExpectedVersion {
		return domain.PageView{}, domain.ErrVersionConflict
	}
	for i := range rec.revisions {
		if rec.revisions[i].ID == params.RevisionID {
			if rec.revisions[i].Status != domain.PageRevisionStatusDraft {
				return domain.PageView{}, domain.ErrImmutableRevision
			}
			rec.revisions[i].Status = domain.PageRevisionStatusPublished
			prevID := rec.page.PublishedRevisionID
			return m.commitPublishedRevision(rec, &rec.revisions[i], prevID, params.PublishedByUserID, params.BuildOutbox)
		}
	}
	return domain.PageView{}, domain.ErrNotFound
}

func (m *memPageStore) RollbackPage(_ context.Context, params repository.RollbackPageParams) (domain.PageView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.pages[params.PageID]
	if !ok {
		return domain.PageView{}, domain.ErrNotFound
	}
	if rec.page.Version != params.ExpectedVersion {
		return domain.PageView{}, domain.ErrVersionConflict
	}
	if rec.page.PublishedRevisionID == nil {
		return domain.PageView{}, domain.ErrFailedPrecondition
	}
	if *rec.page.PublishedRevisionID == params.TargetRevisionID {
		return domain.PageView{}, domain.ErrFailedPrecondition
	}
	for i := range rec.revisions {
		if rec.revisions[i].ID == params.TargetRevisionID {
			if rec.revisions[i].Status != domain.PageRevisionStatusPublished {
				return domain.PageView{}, domain.ErrFailedPrecondition
			}
			prevID := rec.page.PublishedRevisionID
			return m.commitPublishedRevision(rec, &rec.revisions[i], prevID, params.PublishedByUserID, params.BuildOutbox)
		}
	}
	return domain.PageView{}, domain.ErrNotFound
}

func (m *memPageStore) UnpublishCustomPage(_ context.Context, pageID uuid.UUID, expectedVersion int64) (domain.StaticPage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.pages[pageID]
	if !ok {
		return domain.StaticPage{}, domain.ErrNotFound
	}
	if rec.page.IsSystemPage {
		return domain.StaticPage{}, domain.ErrProtectedSystemPage
	}
	if rec.page.Version != expectedVersion {
		return domain.StaticPage{}, domain.ErrVersionConflict
	}
	if rec.page.PublishedRevisionID == nil {
		return domain.StaticPage{}, domain.ErrFailedPrecondition
	}
	rec.page.PublishedRevisionID = nil
	rec.publishedAt = nil
	rec.publishedBy = nil
	rec.page.Version++
	return rec.page, nil
}

func (m *memPageStore) SeedBootstrapPage(_ context.Context, seed repository.BootstrapPageSeed) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := seed.Slug + "|" + seed.Locale
	if _, exists := m.bySlugLoc[key]; exists {
		return false, nil
	}
	pageID, idErr := uuid.NewV7()
	if idErr != nil {
		return false, idErr
	}
	revID, idErr := uuid.NewV7()
	if idErr != nil {
		return false, idErr
	}
	pubBy := domain.BootstrapSystemAuthorID
	pubAt := m.now
	page := domain.StaticPage{
		ID:                  pageID,
		Slug:                seed.Slug,
		PageType:            seed.PageType,
		Locale:              seed.Locale,
		IsSystemPage:        seed.PageType.IsSystemPage(),
		AccessScope:         seed.PageType.AccessScope(),
		Version:             1,
		AllowedRoles:        append([]domain.Role(nil), seed.AllowedRoles...),
		PublishedRevisionID: &revID,
		CreatedAt:           m.now,
		UpdatedAt:           m.now,
	}
	rev := domain.PageRevision{
		ID:                     revID,
		PageID:                 pageID,
		RevisionNumber:         1,
		Title:                  seed.Title,
		MetaDescription:        seed.MetaDescription,
		ContentMarkdown:        seed.ContentMarkdown,
		RenderedHTML:           seed.RenderedHTML,
		ContentSHA384:          seed.ContentSHA384,
		ShowcaseConfig:         seed.ShowcaseConfig,
		Status:                 domain.PageRevisionStatusPublished,
		RequiresOperatorReview: seed.RequiresOperatorReview,
		ChangeSummary:          seed.ChangeSummary,
		AuthorUserID:           pubBy,
		ServiceVersion:         seed.ServiceVersion,
		CreatedAt:              m.now,
	}
	m.pages[pageID] = &memPageRecord{page: page, revisions: []domain.PageRevision{rev}, publishedBy: &pubBy, publishedAt: &pubAt}
	m.bySlugLoc[key] = pageID
	return true, nil
}

func (m *memPageStore) CollectUserDataExport(_ context.Context, userID uuid.UserID) (domain.UserDataExportSection, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out domain.UserDataExportSection
	for _, rec := range m.pages {
		for _, rev := range rec.revisions {
			if rev.AuthorUserID == userID {
				out.AuthoredRevisions = append(out.AuthoredRevisions, domain.ExportedRevisionSummary{
					PageID:         rec.page.ID.String(),
					Slug:           rec.page.Slug,
					Locale:         rec.page.Locale,
					PageType:       rec.page.PageType.String(),
					RevisionID:     rev.ID.String(),
					RevisionNumber: rev.RevisionNumber,
					Title:          rev.Title,
					Status:         rev.Status.String(),
					CreatedAt:      rev.CreatedAt,
				})
			}
		}
		if rec.page.PublishedRevisionID != nil && rec.publishedBy != nil && *rec.publishedBy == userID {
			out.Publications = append(out.Publications, domain.ExportedPublicationSummary{
				PageID:              rec.page.ID.String(),
				Slug:                rec.page.Slug,
				Locale:              rec.page.Locale,
				PublishedRevisionID: rec.page.PublishedRevisionID.String(),
				PublishedAt:         *rec.publishedAt,
			})
		}
	}
	return out, nil
}

func (m *memPageStore) ScrubDraftRevisionsForErasedUser(_ context.Context, userID uuid.UserID) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var count int64
	for _, rec := range m.pages {
		for i := range rec.revisions {
			if rec.revisions[i].AuthorUserID == userID && rec.revisions[i].Status == domain.PageRevisionStatusDraft {
				rec.revisions[i].AuthorUserID = domain.BootstrapSystemAuthorID
				rec.revisions[i].ChangeSummary = "[erased]"
				count++
			}
		}
	}
	return count, nil
}

type memSnapshotStore struct {
	mu    sync.Mutex
	snaps map[domain.PortalWidgetKey]domain.PortalWidgetSnapshot
}

func newMemSnapshotStore() *memSnapshotStore {
	return &memSnapshotStore{snaps: make(map[domain.PortalWidgetKey]domain.PortalWidgetSnapshot)}
}

func (m *memSnapshotStore) GetByWidgetKey(_ context.Context, key domain.PortalWidgetKey, nowUTC time.Time) (domain.PortalWidgetSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	snap, ok := m.snaps[key]
	if !ok {
		return domain.PortalWidgetSnapshot{}, domain.ErrNotFound
	}
	snap.IsStale = !nowUTC.Before(snap.ExpiresAt)
	return snap, nil
}

func (m *memSnapshotStore) Upsert(_ context.Context, params repository.UpsertSnapshotParams) (domain.PortalWidgetSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, err := uuid.NewV7()
	if err != nil {
		return domain.PortalWidgetSnapshot{}, err
	}
	if prev, ok := m.snaps[params.WidgetKey]; ok {
		id = prev.ID
	}
	snap := domain.PortalWidgetSnapshot{
		ID:             id,
		WidgetKey:      params.WidgetKey,
		SourceService:  params.SourceService,
		PayloadJSON:    json.RawMessage(append([]byte(nil), params.PayloadJSON...)),
		ContentSHA384:  params.ContentSHA384,
		RequiredRoles:  append([]domain.Role(nil), params.RequiredRoles...),
		RefreshedAt:    params.RefreshedAt,
		ExpiresAt:      params.ExpiresAt,
		ServiceVersion: params.ServiceVersion,
	}
	m.snaps[params.WidgetKey] = snap
	return snap, nil
}

type fakeAuthorizer struct {
	roles map[uuid.UserID]domain.Role
}

func (a *fakeAuthorizer) AuthorizeAction(
	_ context.Context,
	actor domain.Actor,
	action useradminv1.AuthorizationAction,
	_ *uuid.UUID,
	requireMFA bool,
) (domain.Role, error) {
	role, ok := a.roles[actor.UserID]
	if !ok {
		return "", domain.ErrUnauthenticated
	}
	if requireMFA && !actor.MFAVerified {
		return "", fmt.Errorf("%w: mfa step-up required", domain.ErrPermissionDenied)
	}
	switch action {
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_WEBSITE_ADMIN_MUTATE:
		if role != domain.RoleSystemAdmin {
			return "", domain.ErrPermissionDenied
		}
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_PORTAL_VIEW_WORLDS,
		useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_PORTAL_VIEW_ALMANACS:
		if role != domain.RolePlayer && role != domain.RoleGameMaster {
			return "", domain.ErrPermissionDenied
		}
	case useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_PORTAL_VIEW_STATISTICS:
		if role != domain.RolePlayer && role != domain.RoleGameMaster && role != domain.RoleScientist {
			return "", domain.ErrPermissionDenied
		}
	}
	return role, nil
}

type fakeClock struct {
	now time.Time
}

func (c *fakeClock) Now() time.Time { return c.now }

type fakeFetcher struct {
	srcSvc  string
	srcVer  string
	payload []byte
	err     error
}

func (f *fakeFetcher) FetchWidgetPayload(_ context.Context, _ domain.PortalWidgetKey, _ uuid.CorrelationID) (string, string, []byte, error) {
	return f.srcSvc, f.srcVer, f.payload, f.err
}

type fakeGdprAckClient struct {
	acks []uuid.UUID
}

func (c *fakeGdprAckClient) RecordErasureAck(_ context.Context, requestID, _ uuid.UUID, _ string, _ uuid.CorrelationID) error {
	c.acks = append(c.acks, requestID)
	return nil
}

func mustUserID(t *testing.T) uuid.UserID {
	t.Helper()
	id, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("uuid.NewUserID: %v", err)
	}
	return id
}

func newTestServiceHarness(t *testing.T, opts ...service.WebsiteServiceOption) (*service.WebsiteService, *memPageStore, uuid.UserID, uuid.UserID, uuid.UserID) {
	t.Helper()
	pages := newMemPageStore()
	snaps := newMemSnapshotStore()
	adminID := mustUserID(t)
	playerID := mustUserID(t)
	scientistID := mustUserID(t)

	authz := &fakeAuthorizer{
		roles: map[uuid.UserID]domain.Role{
			adminID:     domain.RoleSystemAdmin,
			playerID:    domain.RolePlayer,
			scientistID: domain.RoleScientist,
		},
	}

	svc, err := service.NewWebsiteService(pages, snaps, authz, svccfg.PortalConfig{DefaultSnapshotTTL: 120 * time.Second, RefreshTimeout: 2 * time.Second}, true, "0.1.0", nil, nil, opts...)
	if err != nil {
		t.Fatalf("NewWebsiteService: %v", err)
	}
	return svc, pages, adminID, playerID, scientistID
}

func TestBootstrapAndPublicCustomPageAccess(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	svc, pages, _, _, scientistID := newTestServiceHarness(t)

	report1, err := service.Bootstrap(ctx, pages, nil, "0.1.0", nil)
	if err != nil {
		t.Fatalf("Bootstrap(1): %v", err)
	}
	if len(report1.Pages) != 4 {
		t.Fatalf("seeded page count = %d, want 4", len(report1.Pages))
	}
	for _, p := range report1.Pages {
		if !p.Created || len(p.ContentSHA384) != domain.SHA384HexLength {
			t.Fatalf("unexpected seed result: %+v", p)
		}
	}

	report2, err := service.Bootstrap(ctx, pages, nil, "0.1.0", nil)
	if err != nil {
		t.Fatalf("Bootstrap(2): %v", err)
	}
	for _, p := range report2.Pages {
		if p.Created {
			t.Fatalf("expected idempotent second Bootstrap run for %s", p.Slug)
		}
	}

	pubRes, err := svc.GetPublicSystemPage(ctx, domain.PublicSystemPagePrivacyPolicy, "en", "")
	if err != nil {
		t.Fatalf("GetPublicSystemPage(privacy): %v", err)
	}
	if pubRes.NotModified || pubRes.View.Revision.ContentSHA384 == "" {
		t.Fatalf("unexpected public privacy page view: %+v", pubRes)
	}

	condRes, err := svc.GetPublicSystemPage(ctx, domain.PublicSystemPagePrivacyPolicy, "en", pubRes.View.ETag)
	if err != nil || !condRes.NotModified {
		t.Fatalf("expected ETag NotModified=true, got %+v err=%v", condRes, err)
	}

	// Custom page requires authentication and refuses system slugs.
	if _, authErr := svc.GetCustomPage(ctx, domain.Actor{}, "methodology", "en", ""); !errors.Is(authErr, domain.ErrUnauthenticated) {
		t.Fatalf("expected ErrUnauthenticated for unauthenticated /pages/methodology, got %v", authErr)
	}
	if _, sysErr := svc.GetCustomPage(ctx, domain.Actor{UserID: scientistID}, "privacy", "en", ""); !errors.Is(sysErr, domain.ErrProtectedSystemPage) {
		t.Fatalf("expected ErrProtectedSystemPage for custom slug 'privacy', got %v", sysErr)
	}

	methRes, err := svc.GetCustomPage(ctx, domain.Actor{UserID: scientistID}, "methodology", "en", "")
	if err != nil {
		t.Fatalf("GetCustomPage(methodology) as SCIENTIST: %v", err)
	}
	if methRes.View.Page.Slug != "methodology" {
		t.Fatalf("slug = %q, want methodology", methRes.View.Page.Slug)
	}
}

func TestEditorialLifecycleRBACAndProtectedLocks(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	svc, pages, adminID, playerID, scientistID := newTestServiceHarness(t)
	if _, bootErr := service.Bootstrap(ctx, pages, nil, "0.1.0", nil); bootErr != nil {
		t.Fatalf("Bootstrap: %v", bootErr)
	}

	// Non-MFA SYSTEM_ADMIN and non-admin Player are rejected.
	if _, mfaErr := svc.ListPages(ctx, domain.Actor{UserID: adminID, MFAVerified: false}, nil, ""); !errors.Is(mfaErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected MFA denial, got %v", mfaErr)
	}
	if _, playerErr := svc.ListPages(ctx, domain.Actor{UserID: playerID, MFAVerified: true}, nil, ""); !errors.Is(playerErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected Player denial on admin route, got %v", playerErr)
	}

	adminActor := domain.Actor{UserID: adminID, Role: domain.RoleSystemAdmin, MFAVerified: true}

	// Protected system pages can never carry showcase_config or be unpublished.
	if _, prevErr := svc.PreviewPageDraft(ctx, adminActor, domain.PageTypeLandingPage, "Landing", "Desc", "# Hello", map[string]any{"widget": "x"}); !errors.Is(prevErr, domain.ErrProtectedSystemPage) {
		t.Fatalf("expected ErrProtectedSystemPage for showcase on LANDING_PAGE, got %v", prevErr)
	}
	landingView, err := svc.GetPublicSystemPage(ctx, domain.PublicSystemPageLandingPage, "en", "")
	if err != nil {
		t.Fatalf("GetPublicSystemPage(landing): %v", err)
	}
	if _, unpubErr := svc.UnpublishCustomPage(ctx, adminActor, landingView.View.Page.ID, landingView.View.Page.Version, "Attempt unpublish"); !errors.Is(unpubErr, domain.ErrProtectedSystemPage) {
		t.Fatalf("expected ErrProtectedSystemPage on UnpublishCustomPage(landing), got %v", unpubErr)
	}

	// Create custom page restricted solely to SCIENTIST.
	customPage, draft1, err := svc.CreateCustomPage(
		ctx, adminActor, "lab-notes", "en",
		"Lab Notes", "Scientist notes", "# Initial Draft\n\nSafe biology research.",
		map[string]any{"editorial_notes": "internal"}, []domain.Role{domain.RoleScientist}, "Create lab notes",
	)
	if err != nil {
		t.Fatalf("CreateCustomPage: %v", err)
	}
	pub1, err := svc.PublishPageRevision(ctx, adminActor, customPage.ID, draft1.ID, customPage.Version)
	if err != nil {
		t.Fatalf("PublishPageRevision(1): %v", err)
	}

	// Player denied; Scientist allowed.
	if _, denyErr := svc.GetCustomPage(ctx, domain.Actor{UserID: playerID}, "lab-notes", "en", ""); !errors.Is(denyErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected Player denial on Scientist-only /pages/lab-notes, got %v", denyErr)
	}
	if _, sciErr := svc.GetCustomPage(ctx, domain.Actor{UserID: scientistID}, "lab-notes", "en", ""); sciErr != nil {
		t.Fatalf("expected Scientist access to /pages/lab-notes, got %v", sciErr)
	}

	// Cannot overwrite published revision 1 as a draft.
	if _, _, immErr := svc.SavePageDraft(ctx, adminActor, customPage.ID, pub1.Page.Version, &draft1.ID, "Tamper", "Desc", "# Tamper", nil, nil, "bad"); !errors.Is(immErr, domain.ErrImmutableRevision) {
		t.Fatalf("expected ErrImmutableRevision mutating published revision, got %v", immErr)
	}

	// Save & publish revision 2, then roll back to revision 1, then unpublish custom page.
	updatedPage, draft2, err := svc.SavePageDraft(ctx, adminActor, customPage.ID, pub1.Page.Version, nil, "Lab Notes v2", "Desc v2", "# Updated Draft", nil, nil, "v2")
	if err != nil {
		t.Fatalf("SavePageDraft(2): %v", err)
	}
	pub2, err := svc.PublishPageRevision(ctx, adminActor, updatedPage.ID, draft2.ID, updatedPage.Version)
	if err != nil {
		t.Fatalf("PublishPageRevision(2): %v", err)
	}
	rbView, err := svc.RollbackPage(ctx, adminActor, customPage.ID, draft1.ID, pub2.Page.Version, "Restore v1")
	if err != nil {
		t.Fatalf("RollbackPage: %v", err)
	}
	if rbView.Revision.ID != draft1.ID {
		t.Fatalf("rolled back revision = %s, want %s", rbView.Revision.ID, draft1.ID)
	}
	if len(pages.outbox) != 3 {
		t.Fatalf("expected 3 outbox events (2 publish + 1 rollback), got %d", len(pages.outbox))
	}

	unpubPage, err := svc.UnpublishCustomPage(ctx, adminActor, customPage.ID, rbView.Page.Version, "Archive notes")
	if err != nil {
		t.Fatalf("UnpublishCustomPage: %v", err)
	}
	if unpubPage.PublishedRevisionID != nil {
		t.Fatal("expected nil PublishedRevisionID after unpublish")
	}

	// GDPR export reflects authored revisions & active publications.
	exportRes, err := svc.CollectUserDataExport(ctx, adminID)
	if err != nil {
		t.Fatalf("CollectUserDataExport failed: %v", err)
	}
	if !exportRes.HasData || len(exportRes.PayloadJSON) == 0 {
		t.Fatalf("CollectUserDataExport returned empty export: %+v", exportRes)
	}
}

func TestPortalSnapshotsGracefulDegradationAndGDPRConsumer(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	pages := newMemPageStore()
	snaps := newMemSnapshotStore()
	clk := &fakeClock{now: time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)}

	adminID := mustUserID(t)
	playerID := mustUserID(t)
	scientistID := mustUserID(t)
	authz := &fakeAuthorizer{
		roles: map[uuid.UserID]domain.Role{
			adminID:     domain.RoleSystemAdmin,
			playerID:    domain.RolePlayer,
			scientistID: domain.RoleScientist,
		},
	}

	statsFetcher := &fakeFetcher{
		srcSvc:  "stats-aggregator",
		srcVer:  "0.1.0",
		payload: []byte(`{"total_cohorts":14,"k_anonymity_min":10}`),
	}

	svc, err := service.NewWebsiteService(
		pages,
		snaps,
		authz,
		svccfg.PortalConfig{DefaultSnapshotTTL: 60 * time.Second, RefreshTimeout: 2 * time.Second},
		true,
		"0.1.0",
		nil,
		nil,
		service.WithClock(clk),
		service.WithPortalFetcher(domain.PortalWidgetPopulationStats, statsFetcher),
	)
	if err != nil {
		t.Fatalf("NewWebsiteService: %v", err)
	}

	// Fetch triggers initial caching for SCIENTIST.
	got, err := svc.GetPortalSnapshot(ctx, domain.Actor{UserID: scientistID}, domain.PortalWidgetPopulationStats)
	if err != nil || got == nil || got.IsStale {
		t.Fatalf("expected fresh snapshot on initial fetch, got %+v err=%v", got, err)
	}

	// SYSTEM_ADMIN cannot access population_stats (strict single-role exclusivity).
	if _, denyErr := svc.GetPortalSnapshot(ctx, domain.Actor{UserID: adminID}, domain.PortalWidgetPopulationStats); !errors.Is(denyErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected SYSTEM_ADMIN denial on population_stats, got %v", denyErr)
	}

	// Advance clock past TTL and fail upstream -> graceful stale fallback!
	clk.now = clk.now.Add(2 * time.Minute)
	statsFetcher.err = errors.New("eco modus tier 1 sleeping")

	degraded, err := svc.GetPortalSnapshot(ctx, domain.Actor{UserID: playerID}, domain.PortalWidgetPopulationStats)
	if err != nil || degraded == nil || !degraded.IsStale {
		t.Fatalf("expected graceful stale snapshot fallback, got %+v err=%v", degraded, err)
	}

	// Partial errgroup fan-out failures keep healthy platform_status refreshed.
	refreshErrs := svc.RefreshPortalSnapshots(ctx, uuid.CorrelationID{})
	if len(refreshErrs) != 1 || refreshErrs[domain.PortalWidgetPopulationStats] == nil {
		t.Fatalf("expected population_stats refresh error only, got %v", refreshErrs)
	}
	statusSnap, err := svc.GetPortalSnapshot(ctx, domain.Actor{UserID: adminID}, domain.PortalWidgetPlatformStatus)
	if err != nil || statusSnap == nil {
		t.Fatalf("expected healthy platform_status snapshot after partial errgroup failure, got %+v err=%v", statusSnap, err)
	}

	// Cover constructor validation, PreviewPageDraft, 304 ETag, ListPages, ListPageRevisions, GetPageRevision, and Bootstrap guards.
	if _, nilErr := service.NewWebsiteService(nil, snaps, authz, svccfg.PortalConfig{}, false, "", nil, nil); !errors.Is(nilErr, domain.ErrInvalidArgument) {
		t.Fatalf("NewWebsiteService(nil pages) = %v", nilErr)
	}
	if _, nilErr := service.NewWebsiteService(pages, nil, authz, svccfg.PortalConfig{}, false, "", nil, nil); !errors.Is(nilErr, domain.ErrInvalidArgument) {
		t.Fatalf("NewWebsiteService(nil snaps) = %v", nilErr)
	}
	if _, nilErr := service.NewWebsiteService(pages, snaps, nil, svccfg.PortalConfig{}, false, "", nil, nil); !errors.Is(nilErr, domain.ErrInvalidArgument) {
		t.Fatalf("NewWebsiteService(nil authz) = %v", nilErr)
	}
	if _, bootErr := service.Bootstrap(ctx, nil, domain.NewMarkdownCompiler(), "0.1.0", nil); !errors.Is(bootErr, domain.ErrInvalidArgument) {
		t.Fatalf("Bootstrap(nil store) = %v", bootErr)
	}

	adminActor := domain.Actor{UserID: adminID, Role: domain.RoleSystemAdmin, MFAVerified: true}
	if _, bootErr := service.Bootstrap(ctx, pages, nil, "0.1.0", nil); bootErr != nil {
		t.Fatalf("Bootstrap(nil compiler uses default): %v", bootErr)
	}
	pubRes, err := svc.GetPublicSystemPage(ctx, domain.PublicSystemPageLandingPage, "en", "")
	if err != nil || pubRes.NotModified {
		t.Fatalf("GetPublicSystemPage: (%+v, %v)", pubRes, err)
	}
	pub304, err := svc.GetPublicSystemPage(ctx, domain.PublicSystemPageLandingPage, "en", pubRes.View.ETag)
	if err != nil || !pub304.NotModified {
		t.Fatalf("GetPublicSystemPage(304): (%+v, %v)", pub304, err)
	}
	if _, prevErr := svc.PreviewPageDraft(ctx, adminActor, domain.PageTypeLandingPage, "T", "D", "# Hi", map[string]any{"widget": "x"}); !errors.Is(prevErr, domain.ErrProtectedSystemPage) {
		t.Fatalf("PreviewPageDraft(PUBLIC showcase) = %v", prevErr)
	}
	prevOK, err := svc.PreviewPageDraft(ctx, adminActor, domain.PageTypeLandingPage, "T", "D", "# Hi", nil)
	if err != nil || prevOK.RenderedHTML == "" {
		t.Fatalf("PreviewPageDraft(valid): (%+v, %v)", prevOK, err)
	}
	listed, err := svc.ListPages(ctx, adminActor, nil, "")
	if err != nil || len(listed) == 0 {
		t.Fatalf("ListPages: (%d, %v)", len(listed), err)
	}
	revs, err := svc.ListPageRevisions(ctx, adminActor, listed[0].ID)
	if err != nil || len(revs) == 0 {
		t.Fatalf("ListPageRevisions: (%d, %v)", len(revs), err)
	}
	if _, gotRev, revErr := svc.GetPageRevision(ctx, adminActor, listed[0].ID, revs[0].ID); revErr != nil || gotRev.ID != revs[0].ID {
		t.Fatalf("GetPageRevision: (%+v, %v)", gotRev, revErr)
	}
	if _, snapErr := svc.GetPortalSnapshot(ctx, adminActor, "invalid"); !errors.Is(snapErr, domain.ErrInvalidArgument) {
		t.Fatalf("GetPortalSnapshot(invalid key) = %v", snapErr)
	}
	if _, upSnapErr := svc.UpsertPortalSnapshot(ctx, service.UpsertSnapshotInput{WidgetKey: "invalid", SourceService: "svc", PayloadJSON: []byte("{}")}); !errors.Is(upSnapErr, domain.ErrInvalidArgument) {
		t.Fatalf("UpsertPortalSnapshot(invalid key) = %v", upSnapErr)
	}
	if _, unpubSysErr := svc.UnpublishCustomPage(ctx, adminActor, pubRes.View.Page.ID, pubRes.View.Page.Version, "bad attempt"); !errors.Is(unpubSysErr, domain.ErrProtectedSystemPage) {
		t.Fatalf("UnpublishCustomPage(system page) = %v", unpubSysErr)
	}
}
