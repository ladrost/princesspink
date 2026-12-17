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
func (s *stubStore) SavePageDraft(_ context.Context, _ repository.SavePageDraftParams) (domain.StaticPage, domain.PageRevision, error) {
	return domain.StaticPage{}, domain.PageRevision{}, domain.ErrNotFound
}
func (s *stubStore) PublishPageRevision(_ context.Context, _ repository.PublishPageRevisionParams) (domain.PageView, error) {
	return domain.PageView{}, domain.ErrNotFound
}
func (s *stubStore) RollbackPage(_ context.Context, _ repository.RollbackPageParams) (domain.PageView, error) {
	return domain.PageView{}, domain.ErrNotFound
}
func (s *stubStore) UnpublishCustomPage(_ context.Context, pageID uuid.UUID, _ int64) (domain.StaticPage, error) {
	for _, v := range s.pages {
		if v.Page.ID == pageID && v.Page.IsSystemPage {
			return domain.StaticPage{}, domain.ErrProtectedSystemPage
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
}
