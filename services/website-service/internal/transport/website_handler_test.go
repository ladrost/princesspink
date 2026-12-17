// SPDX-License-Identifier: BSD-3-Clause

package transport_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/ladrost/princesspink/libs/config"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	websitev1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/website/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/website-service/internal/config"
	"github.com/ladrost/princesspink/services/website-service/internal/domain"
	"github.com/ladrost/princesspink/services/website-service/internal/repository"
	"github.com/ladrost/princesspink/services/website-service/internal/service"
	"github.com/ladrost/princesspink/services/website-service/internal/transport"
)

type stubStore struct {
	pages map[string]domain.PageView
	snaps map[domain.PortalWidgetKey]domain.PortalWidgetSnapshot
}

func (s *stubStore) GetPublishedPublicSystemPage(_ context.Context, pageType domain.PublicSystemPageType, locale string) (domain.PageView, error) {
	slug, _ := pageType.ToPageType().SystemSlug()
	v, ok := s.pages[slug+"|"+locale]
	if !ok {
		return domain.PageView{}, domain.ErrNotFound
	}
	return v, nil
}
func (s *stubStore) GetPublishedCustomPage(_ context.Context, slug, locale string) (domain.PageView, error) {
	v, ok := s.pages[slug+"|"+locale]
	if !ok {
		return domain.PageView{}, domain.ErrNotFound
	}
	return v, nil
}
func (s *stubStore) ListPages(_ context.Context, _ *domain.PageAccessScope, _ string) ([]domain.StaticPage, error) {
	out := make([]domain.StaticPage, 0, len(s.pages))
	for _, v := range s.pages {
		out = append(out, v.Page)
	}
	return out, nil
}
func (s *stubStore) ListPageRevisions(_ context.Context, pageID uuid.UUID) ([]domain.PageRevision, error) {
	for _, v := range s.pages {
		if v.Page.ID == pageID {
			return []domain.PageRevision{v.Revision}, nil
		}
	}
	return nil, domain.ErrNotFound
}
func (s *stubStore) GetPageRevision(_ context.Context, pageID, revID uuid.UUID) (domain.StaticPage, domain.PageRevision, error) {
	for _, v := range s.pages {
		if v.Page.ID == pageID && v.Revision.ID == revID {
			return v.Page, v.Revision, nil
		}
	}
	return domain.StaticPage{}, domain.PageRevision{}, domain.ErrNotFound
}
func (s *stubStore) CreateCustomPage(_ context.Context, p repository.CreateCustomPageParams) (domain.StaticPage, domain.PageRevision, error) {
	pid, err := uuid.NewV7()
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	rid, err := uuid.NewV7()
	if err != nil {
		return domain.StaticPage{}, domain.PageRevision{}, err
	}
	return domain.StaticPage{ID: pid, Slug: p.Slug, PageType: domain.PageTypeCustomStatic, Locale: p.Locale, AccessScope: domain.PageAccessScopeAuthenticatedRBAC, Version: 1, AllowedRoles: p.AllowedRoles},
		domain.PageRevision{ID: rid, PageID: pid, RevisionNumber: 1, Title: p.Title, ContentMarkdown: p.ContentMarkdown, RenderedHTML: p.RenderedHTML, ContentSHA384: p.ContentSHA384, Status: domain.PageRevisionStatusDraft, AuthorUserID: p.AuthorUserID, ServiceVersion: p.ServiceVersion},
		nil
}
func (s *stubStore) SavePageDraft(_ context.Context, p repository.SavePageDraftParams) (domain.StaticPage, domain.PageRevision, error) {
	for k, v := range s.pages {
		if v.Page.ID == p.PageID {
			v.Page.Version++
			revID, idErr := uuid.NewV7()
			if idErr != nil {
				return domain.StaticPage{}, domain.PageRevision{}, idErr
			}
			rev := domain.PageRevision{
				ID: revID, PageID: v.Page.ID, RevisionNumber: v.Revision.RevisionNumber + 1,
				Title: p.Title, MetaDescription: p.MetaDescription, ContentMarkdown: p.ContentMarkdown,
				RenderedHTML: p.RenderedHTML, ContentSHA384: p.ContentSHA384, ShowcaseConfig: p.ShowcaseConfig,
				Status: domain.PageRevisionStatusDraft, ChangeSummary: p.ChangeSummary,
				AuthorUserID: p.AuthorUserID, ServiceVersion: p.ServiceVersion, CreatedAt: time.Now().UTC(),
			}
			v.Revision = rev
			s.pages[k] = v
			return v.Page, rev, nil
		}
	}
	return domain.StaticPage{}, domain.PageRevision{}, domain.ErrNotFound
}
func (s *stubStore) PublishPageRevision(_ context.Context, p repository.PublishPageRevisionParams) (domain.PageView, error) {
	for k, v := range s.pages {
		if v.Page.ID == p.PageID {
			if v.Revision.Status != domain.PageRevisionStatusDraft {
				return domain.PageView{}, domain.ErrImmutableRevision
			}
			v.Page.Version++
			v.Page.PublishedRevisionID = &p.RevisionID
			v.Revision.Status = domain.PageRevisionStatusPublished
			v.ETag = domain.FormatStrongETag(v.Revision.ContentSHA384, v.Revision.RevisionNumber)
			v.PublishedAt = time.Now().UTC()
			v.PublishedByUserID = p.PublishedByUserID
			s.pages[k] = v
			return v, nil
		}
	}
	return domain.PageView{}, domain.ErrNotFound
}
func (s *stubStore) RollbackPage(_ context.Context, p repository.RollbackPageParams) (domain.PageView, error) {
	for k, v := range s.pages {
		if v.Page.ID == p.PageID {
			v.Page.Version++
			v.Page.PublishedRevisionID = &p.TargetRevisionID
			v.PublishedAt = time.Now().UTC()
			v.PublishedByUserID = p.PublishedByUserID
			s.pages[k] = v
			return v, nil
		}
	}
	return domain.PageView{}, domain.ErrNotFound
}
func (s *stubStore) UnpublishCustomPage(_ context.Context, pageID uuid.UUID, _ int64) (domain.StaticPage, error) {
	for k, v := range s.pages {
		if v.Page.ID == pageID {
			if v.Page.IsSystemPage {
				return domain.StaticPage{}, domain.ErrProtectedSystemPage
			}
			v.Page.Version++
			v.Page.PublishedRevisionID = nil
			s.pages[k] = v
			return v.Page, nil
		}
	}
	return domain.StaticPage{}, domain.ErrNotFound
}
func (s *stubStore) SeedBootstrapPage(_ context.Context, _ repository.BootstrapPageSeed) (bool, error) {
	return false, nil
}
func (s *stubStore) CollectUserDataExport(_ context.Context, _ uuid.UserID) (domain.UserDataExportSection, error) {
	return domain.UserDataExportSection{
		Publications: []domain.ExportedPublicationSummary{{Slug: "landing", Locale: "en", PageID: "p1", PublishedRevisionID: "r1", PublishedAt: time.Now().UTC()}},
	}, nil
}
func (s *stubStore) ScrubDraftRevisionsForErasedUser(_ context.Context, _ uuid.UserID) (int64, error) {
	return 0, nil
}
func (s *stubStore) GetByWidgetKey(_ context.Context, k domain.PortalWidgetKey, now time.Time) (domain.PortalWidgetSnapshot, error) {
	v, ok := s.snaps[k]
	if !ok {
		return domain.PortalWidgetSnapshot{}, domain.ErrNotFound
	}
	v.IsStale = !now.Before(v.ExpiresAt)
	return v, nil
}
func (s *stubStore) Upsert(_ context.Context, p repository.UpsertSnapshotParams) (domain.PortalWidgetSnapshot, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return domain.PortalWidgetSnapshot{}, err
	}
	snap := domain.PortalWidgetSnapshot{
		ID: id, WidgetKey: p.WidgetKey, SourceService: p.SourceService, PayloadJSON: json.RawMessage(p.PayloadJSON),
		ContentSHA384: p.ContentSHA384, RequiredRoles: p.RequiredRoles, RefreshedAt: p.RefreshedAt, ExpiresAt: p.ExpiresAt, ServiceVersion: p.ServiceVersion,
	}
	s.snaps[p.WidgetKey] = snap
	return snap, nil
}

type stubAuthz struct{}

func (stubAuthz) AuthorizeAction(_ context.Context, actor domain.Actor, action useradminv1.AuthorizationAction, _ *uuid.UUID, requireMFA bool) (domain.Role, error) {
	if actor.Role == "" {
		return "", domain.ErrUnauthenticated
	}
	if requireMFA && !actor.MFAVerified {
		return "", domain.ErrPermissionDenied
	}
	if action == useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_WEBSITE_ADMIN_MUTATE && actor.Role != domain.RoleSystemAdmin {
		return "", domain.ErrPermissionDenied
	}
	return actor.Role, nil
}

func TestWebsiteHandlerGRPCRoundTripAndErrorMapping(t *testing.T) {
	t.Parallel()

	pageID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7(pageID): %v", err)
	}
	revID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7(revID): %v", err)
	}
	adminID, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("uuid.NewUserID(adminID): %v", err)
	}
	sha := domain.ComputeContentSHA384("Landing", "Desc", "# Hi", "<h1>Hi</h1>", []byte(`{}`))
	now := time.Now().UTC()

	store := &stubStore{
		pages: map[string]domain.PageView{
			"landing|en": {
				Page: domain.StaticPage{
					ID: pageID, Slug: "landing", PageType: domain.PageTypeLandingPage, Locale: "en",
					IsSystemPage: true, AccessScope: domain.PageAccessScopePublic, Version: 1, PublishedRevisionID: &revID, CreatedAt: now, UpdatedAt: now,
				},
				Revision: domain.PageRevision{
					ID: revID, PageID: pageID, RevisionNumber: 1, Title: "Landing", ContentMarkdown: "# Hi", RenderedHTML: "<h1>Hi</h1>",
					ContentSHA384: sha, Status: domain.PageRevisionStatusPublished, AuthorUserID: adminID, ServiceVersion: "0.1.0", CreatedAt: now,
				},
				ETag: domain.FormatStrongETag(sha, 1), ContentSHA384: sha, PublishedAt: now, PublishedByUserID: adminID,
			},
		},
		snaps: make(map[domain.PortalWidgetKey]domain.PortalWidgetSnapshot),
	}

	svc, err := service.NewWebsiteService(store, store, stubAuthz{}, svccfg.PortalConfig{DefaultSnapshotTTL: 60 * time.Second, RefreshTimeout: time.Second}, true, "0.1.0", nil, nil)
	if err != nil {
		t.Fatalf("NewWebsiteService: %v", err)
	}
	handler, err := transport.NewWebsiteHandler(svc)
	if err != nil {
		t.Fatalf("NewWebsiteHandler: %v", err)
	}

	lis := bufconn.Listen(1 << 20)
	srv := grpc.NewServer()
	websitev1.RegisterWebsiteServiceServer(srv, handler)
	go func() {
		if serveErr := srv.Serve(lis); serveErr != nil && !errors.Is(serveErr, grpc.ErrServerStopped) {
			t.Logf("bufconn serve error: %v", serveErr)
		}
	}()
	t.Cleanup(srv.Stop)

	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("grpc.NewClient: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Logf("close bufconn connection: %v", closeErr)
		}
	})

	client := websitev1.NewWebsiteServiceClient(conn)
	ctx := t.Context()

	pubResp, err := client.GetPublicSystemPage(ctx, &websitev1.GetPublicSystemPageRequest{
		PageType: websitev1.PublicSystemPageType_PUBLIC_SYSTEM_PAGE_TYPE_LANDING_PAGE,
		Locale:   "en",
	})
	if err != nil || pubResp.GetPageView().GetPage().GetSlug() != "landing" {
		t.Fatalf("GetPublicSystemPage = (%+v, %v)", pubResp, err)
	}

	adminActor := &commonv1.ActorContext{
		UserId:      &commonv1.Uuid{Value: adminID.String()},
		Role:        commonv1.Role_ROLE_SYSTEM_ADMIN,
		MfaVerified: true,
	}

	// Protected system page unpublish maps cleanly to codes.FailedPrecondition.
	_, err = client.UnpublishCustomPage(ctx, &websitev1.UnpublishCustomPageRequest{
		Actor:           adminActor,
		PageId:          &commonv1.Uuid{Value: pageID.String()},
		ExpectedVersion: 1,
		Rationale:       "Should fail cleanly",
	})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("UnpublishCustomPage(landing) code = %s, want FailedPrecondition", status.Code(err))
	}

	// Snapshot upsert + retrieval.
	_, err = client.UpsertPortalSnapshot(ctx, &websitev1.UpsertPortalSnapshotRequest{
		WidgetKey:     websitev1.PortalWidgetKey_PORTAL_WIDGET_KEY_POPULATION_STATS,
		SourceService: "stats-aggregator",
		PayloadJson:   []byte(`{"cohorts":3}`),
		RequiredRoles: []commonv1.Role{commonv1.Role_ROLE_SCIENTIST, commonv1.Role_ROLE_PLAYER},
		TtlSeconds:    60,
	})
	if err != nil {
		t.Fatalf("UpsertPortalSnapshot: %v", err)
	}

	sciID, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("uuid.NewUserID(sciID): %v", err)
	}
	snapResp, err := client.GetPortalSnapshot(ctx, &websitev1.GetPortalSnapshotRequest{
		Actor:     &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: sciID.String()}, Role: commonv1.Role_ROLE_SCIENTIST},
		WidgetKey: websitev1.PortalWidgetKey_PORTAL_WIDGET_KEY_POPULATION_STATS,
	})
	if err != nil || snapResp.GetSnapshot().GetSourceService() != "stats-aggregator" {
		t.Fatalf("GetPortalSnapshot = (%+v, %v)", snapResp, err)
	}

	exportResp, err := client.CollectUserDataExport(ctx, &websitev1.CollectUserDataExportRequest{
		UserId: &commonv1.Uuid{Value: adminID.String()},
	})
	if err != nil || !exportResp.GetHasData() || exportResp.GetContextName() != "website-service" {
		t.Fatalf("CollectUserDataExport = (%+v, %v)", exportResp, err)
	}

	// Custom page round-trip: Create -> SaveDraft -> Preview -> Publish -> Rollback -> GetCustomPage -> List -> Unpublish.
	createResp, err := client.CreateCustomPage(ctx, &websitev1.CreateCustomPageRequest{
		Actor:           adminActor,
		Slug:            "faq",
		Locale:          "en",
		Title:           "FAQ",
		MetaDescription: "Frequently asked questions",
		ContentMarkdown: "# FAQ",
		AllowedRoles:    []commonv1.Role{commonv1.Role_ROLE_PLAYER, commonv1.Role_ROLE_SCIENTIST},
		ChangeSummary:   "init",
	})
	if err != nil || createResp.GetPage().GetSlug() != "faq" {
		t.Fatalf("CreateCustomPage = (%+v, %v)", createResp, err)
	}

	customPageID := createResp.GetPage().GetPageId().GetValue()
	parsedCustomID, err := uuid.ParseNonNil(customPageID)
	if err != nil {
		t.Fatalf("ParseNonNil(customPageID): %v", err)
	}
	store.pages["faq|en"] = domain.PageView{
		Page: domain.StaticPage{
			ID: parsedCustomID, Slug: "faq", PageType: domain.PageTypeCustomStatic, Locale: "en",
			AccessScope: domain.PageAccessScopeAuthenticatedRBAC, Version: 1, AllowedRoles: []domain.Role{domain.RolePlayer, domain.RoleScientist},
			CreatedAt: now, UpdatedAt: now,
		},
		Revision: domain.PageRevision{
			ID: revID, PageID: parsedCustomID, RevisionNumber: 1, Title: "FAQ", ContentMarkdown: "# FAQ",
			RenderedHTML: "<h1>FAQ</h1>", ContentSHA384: sha, Status: domain.PageRevisionStatusDraft,
			AuthorUserID: adminID, ServiceVersion: "0.1.0", CreatedAt: now,
		},
	}

	draftResp, err := client.SavePageDraft(ctx, &websitev1.SavePageDraftRequest{
		Actor:           adminActor,
		PageId:          &commonv1.Uuid{Value: customPageID},
		ExpectedVersion: 1,
		Title:           "FAQ v2",
		MetaDescription: "Updated",
		ContentMarkdown: "# FAQ v2",
		AllowedRoles:    []commonv1.Role{commonv1.Role_ROLE_SCIENTIST},
		ChangeSummary:   "rev2",
	})
	if err != nil || draftResp.GetDraftRevision().GetTitle() != "FAQ v2" {
		t.Fatalf("SavePageDraft = (%+v, %v)", draftResp, err)
	}

	prevResp, err := client.PreviewPageDraft(ctx, &websitev1.PreviewPageDraftRequest{
		Actor:           adminActor,
		PageType:        websitev1.PageType_PAGE_TYPE_CUSTOM_STATIC,
		Title:           "Preview",
		MetaDescription: "Summary",
		ContentMarkdown: "# Preview",
	})
	if err != nil || prevResp.GetRenderedHtml() == "" {
		t.Fatalf("PreviewPageDraft = (%+v, %v)", prevResp, err)
	}

	pubCustomResp, err := client.PublishPageRevision(ctx, &websitev1.PublishPageRevisionRequest{
		Actor:           adminActor,
		PageId:          &commonv1.Uuid{Value: customPageID},
		RevisionId:      draftResp.GetDraftRevision().GetRevisionId(),
		ExpectedVersion: draftResp.GetPage().GetVersion(),
	})
	if err != nil || pubCustomResp.GetPageView().GetRevision().GetStatus() != websitev1.PageRevisionStatus_PAGE_REVISION_STATUS_PUBLISHED {
		t.Fatalf("PublishPageRevision = (%+v, %v)", pubCustomResp, err)
	}

	getCustomResp, err := client.GetCustomPage(ctx, &websitev1.GetCustomPageRequest{
		Actor:  &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: sciID.String()}, Role: commonv1.Role_ROLE_SCIENTIST},
		Slug:   "faq",
		Locale: "en",
	})
	if err != nil || getCustomResp.GetPageView().GetPage().GetSlug() != "faq" {
		t.Fatalf("GetCustomPage = (%+v, %v)", getCustomResp, err)
	}
	etag := getCustomResp.GetPageView().GetEtag()
	getCustom304, err := client.GetCustomPage(ctx, &websitev1.GetCustomPageRequest{
		Actor:           &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: sciID.String()}, Role: commonv1.Role_ROLE_SCIENTIST},
		Slug:            "faq",
		Locale:          "en",
		IfNoneMatchEtag: &etag,
	})
	if err != nil || !getCustom304.GetNotModified() {
		t.Fatalf("GetCustomPage(304) = (%+v, %v)", getCustom304, err)
	}

	listResp, err := client.ListPages(ctx, &websitev1.ListPagesRequest{
		Actor: adminActor,
		Page:  &commonv1.PageRequest{PageSize: 1},
	})
	if err != nil || len(listResp.GetPages()) != 1 || !listResp.GetPageInfo().GetHasMore() {
		t.Fatalf("ListPages = (%+v, %v)", listResp, err)
	}

	revsResp, err := client.ListPageRevisions(ctx, &websitev1.ListPageRevisionsRequest{
		Actor:  adminActor,
		PageId: &commonv1.Uuid{Value: customPageID},
	})
	if err != nil || len(revsResp.GetRevisions()) != 1 {
		t.Fatalf("ListPageRevisions = (%+v, %v)", revsResp, err)
	}
	revResp, err := client.GetPageRevision(ctx, &websitev1.GetPageRevisionRequest{
		Actor:      adminActor,
		PageId:     &commonv1.Uuid{Value: customPageID},
		RevisionId: revsResp.GetRevisions()[0].GetRevisionId(),
	})
	if err != nil || revResp.GetRevision().GetRevisionId().GetValue() == "" {
		t.Fatalf("GetPageRevision = (%+v, %v)", revResp, err)
	}

	rbResp, err := client.RollbackPage(ctx, &websitev1.RollbackPageRequest{
		Actor:            adminActor,
		PageId:           &commonv1.Uuid{Value: customPageID},
		TargetRevisionId: revsResp.GetRevisions()[0].GetRevisionId(),
		ExpectedVersion:  pubCustomResp.GetPageView().GetPage().GetVersion(),
		Rationale:        "Revert back after inspection",
	})
	if err != nil || rbResp.GetPageView().GetPage().GetPageId().GetValue() != customPageID {
		t.Fatalf("RollbackPage = (%+v, %v)", rbResp, err)
	}

	unpubCustom, err := client.UnpublishCustomPage(ctx, &websitev1.UnpublishCustomPageRequest{
		Actor:           adminActor,
		PageId:          &commonv1.Uuid{Value: customPageID},
		ExpectedVersion: rbResp.GetPageView().GetPage().GetVersion(),
		Rationale:       "Retiring custom page",
	})
	if err != nil || unpubCustom.GetPage().GetPageId().GetValue() != customPageID {
		t.Fatalf("UnpublishCustomPage(custom) = (%+v, %v)", unpubCustom, err)
	}

	// Verify NewGRPCServer nil-service guard and clean server construction.
	if _, srvErr := transport.NewGRPCServer(svccfg.Config{}, config.BuildInfo{}, nil, nil, nil); srvErr == nil {
		t.Fatal("expected NewGRPCServer(nil svc) error")
	}
	managedSrv, err := transport.NewGRPCServer(svccfg.Config{
		Service: config.ServiceInfo{Name: "website-service", Namespace: "website", Environment: config.EnvironmentLocal},
		Server:  config.ServerConfig{Host: "127.0.0.1", GRPCPort: 0, ShutdownTimeout: time.Second},
	}, config.NewBuildInfo("0.1.0", "test", "now"), svc, nil, nil)
	if err != nil {
		t.Fatalf("NewGRPCServer(valid): %v", err)
	}
	if err := managedSrv.Shutdown(ctx); err != nil {
		t.Fatalf("managedSrv.Shutdown: %v", err)
	}

	// Exercise error mapping and nil/invalid request guards across RPCs.
	for _, call := range []struct {
		name string
		err  error
		want codes.Code
	}{
		{"nil_handler", func() error { _, e := transport.NewWebsiteHandler(nil); return e }(), codes.Unknown},
		{"nil_get_pub", func() error { _, e := handler.GetPublicSystemPage(ctx, nil); return e }(), codes.InvalidArgument},
		{"bad_pub_type", func() error {
			_, e := client.GetPublicSystemPage(ctx, &websitev1.GetPublicSystemPageRequest{Locale: "en"})
			return e
		}(), codes.InvalidArgument},
		{"unauth_custom", func() error {
			_, e := client.GetCustomPage(ctx, &websitev1.GetCustomPageRequest{Slug: "faq", Locale: "en"})
			return e
		}(), codes.Unauthenticated},
		{"nil_list_pages", func() error { _, e := handler.ListPages(ctx, nil); return e }(), codes.InvalidArgument},
		{"bad_cursor", func() error {
			_, e := client.ListPages(ctx, &websitev1.ListPagesRequest{Actor: adminActor, Page: &commonv1.PageRequest{Cursor: "-1"}})
			return e
		}(), codes.InvalidArgument},
		{"bad_scope", func() error {
			_, e := client.ListPages(ctx, &websitev1.ListPagesRequest{Actor: adminActor, AccessScopeFilter: websitev1.PageAccessScope(99)})
			return e
		}(), codes.InvalidArgument},
		{"bad_rev_id", func() error {
			_, e := client.GetPageRevision(ctx, &websitev1.GetPageRevisionRequest{Actor: adminActor, PageId: &commonv1.Uuid{Value: customPageID}, RevisionId: &commonv1.Uuid{Value: "bad"}})
			return e
		}(), codes.InvalidArgument},
		{"bad_draft_rev_id", func() error {
			_, e := client.SavePageDraft(ctx, &websitev1.SavePageDraftRequest{Actor: adminActor, PageId: &commonv1.Uuid{Value: customPageID}, DraftRevisionId: &commonv1.Uuid{Value: "bad"}})
			return e
		}(), codes.InvalidArgument},
		{"policy_violation", func() error {
			_, e := client.PreviewPageDraft(ctx, &websitev1.PreviewPageDraftRequest{Actor: adminActor, PageType: websitev1.PageType_PAGE_TYPE_CUSTOM_STATIC, Title: "Gore Title", ContentMarkdown: "ok"})
			return e
		}(), codes.InvalidArgument},
		{"immutable_rev", func() error {
			_, e := client.PublishPageRevision(ctx, &websitev1.PublishPageRevisionRequest{Actor: adminActor, PageId: &commonv1.Uuid{Value: customPageID}, RevisionId: revsResp.GetRevisions()[0].GetRevisionId(), ExpectedVersion: unpubCustom.GetPage().GetVersion()})
			return e
		}(), codes.FailedPrecondition},
		{"bad_corr_snapshot", func() error {
			_, e := client.UpsertPortalSnapshot(ctx, &websitev1.UpsertPortalSnapshotRequest{WidgetKey: websitev1.PortalWidgetKey_PORTAL_WIDGET_KEY_PLATFORM_STATUS, CorrelationId: &commonv1.Uuid{Value: "bad"}})
			return e
		}(), codes.InvalidArgument},
		{"bad_export_uid", func() error {
			_, e := client.CollectUserDataExport(ctx, &websitev1.CollectUserDataExportRequest{UserId: &commonv1.Uuid{Value: "bad"}})
			return e
		}(), codes.InvalidArgument},
		{"perm_denied", func() error {
			_, e := client.ListPages(ctx, &websitev1.ListPagesRequest{Actor: &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: sciID.String()}, Role: commonv1.Role_ROLE_SCIENTIST}})
			return e
		}(), codes.PermissionDenied},
		{"not_found", func() error {
			_, e := client.GetPublicSystemPage(ctx, &websitev1.GetPublicSystemPageRequest{PageType: websitev1.PublicSystemPageType_PUBLIC_SYSTEM_PAGE_TYPE_IMPRINT, Locale: "en"})
			return e
		}(), codes.NotFound},
		{"nil_get_custom", func() error { _, e := handler.GetCustomPage(ctx, nil); return e }(), codes.InvalidArgument},
		{"nil_list_revs", func() error { _, e := handler.ListPageRevisions(ctx, nil); return e }(), codes.InvalidArgument},
		{"nil_get_rev", func() error { _, e := handler.GetPageRevision(ctx, nil); return e }(), codes.InvalidArgument},
		{"nil_create_page", func() error { _, e := handler.CreateCustomPage(ctx, nil); return e }(), codes.InvalidArgument},
		{"nil_save_draft", func() error { _, e := handler.SavePageDraft(ctx, nil); return e }(), codes.InvalidArgument},
		{"nil_preview", func() error { _, e := handler.PreviewPageDraft(ctx, nil); return e }(), codes.InvalidArgument},
		{"nil_publish", func() error { _, e := handler.PublishPageRevision(ctx, nil); return e }(), codes.InvalidArgument},
		{"nil_rollback", func() error { _, e := handler.RollbackPage(ctx, nil); return e }(), codes.InvalidArgument},
		{"nil_unpublish", func() error { _, e := handler.UnpublishCustomPage(ctx, nil); return e }(), codes.InvalidArgument},
		{"nil_get_snap", func() error { _, e := handler.GetPortalSnapshot(ctx, nil); return e }(), codes.InvalidArgument},
		{"nil_upsert_snap", func() error { _, e := handler.UpsertPortalSnapshot(ctx, nil); return e }(), codes.InvalidArgument},
		{"nil_collect_export", func() error { _, e := handler.CollectUserDataExport(ctx, nil); return e }(), codes.InvalidArgument},
		{"bad_actor_sess", func() error {
			_, e := client.ListPages(ctx, &websitev1.ListPagesRequest{Actor: &commonv1.ActorContext{UserId: &commonv1.Uuid{Value: adminID.String()}, SessionId: &commonv1.Uuid{Value: "bad"}, Role: commonv1.Role_ROLE_SYSTEM_ADMIN}})
			return e
		}(), codes.Unauthenticated},
		{"bad_role_list", func() error {
			_, e := client.CreateCustomPage(ctx, &websitev1.CreateCustomPageRequest{Actor: adminActor, Slug: "r2", Locale: "en", Title: "T", ContentMarkdown: "C", AllowedRoles: []commonv1.Role{commonv1.Role_ROLE_UNSPECIFIED}})
			return e
		}(), codes.InvalidArgument},
		{"bad_preview_type", func() error {
			_, e := client.PreviewPageDraft(ctx, &websitev1.PreviewPageDraftRequest{Actor: adminActor, Title: "T", ContentMarkdown: "C"})
			return e
		}(), codes.InvalidArgument},
		{"bad_widget_key", func() error {
			_, e := client.GetPortalSnapshot(ctx, &websitev1.GetPortalSnapshotRequest{Actor: adminActor})
			return e
		}(), codes.InvalidArgument},
	} {
		if call.want == codes.Unknown {
			if call.err == nil {
				t.Fatalf("%s expected non-nil error", call.name)
			}
			continue
		}
		if status.Code(call.err) != call.want {
			t.Fatalf("%s status code = %s, want %s (err=%v)", call.name, status.Code(call.err), call.want, call.err)
		}
	}
}
