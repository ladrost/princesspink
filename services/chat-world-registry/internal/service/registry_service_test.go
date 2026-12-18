// SPDX-License-Identifier: BSD-3-Clause

package service_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/telemetry"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/chat-world-registry/internal/config"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/repository"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/service"
)

type fixedClock struct {
	now time.Time
}

func (c fixedClock) Now() time.Time {
	return c.now
}

type fakeAuthzClient struct {
	useradminv1.AuthorizationServiceClient
	resp *useradminv1.AuthorizeActionResponse
	err  error
}

func (f *fakeAuthzClient) AuthorizeAction(context.Context, *useradminv1.AuthorizeActionRequest, ...grpc.CallOption) (*useradminv1.AuthorizeActionResponse, error) {
	return f.resp, f.err
}

type fakeAuthorizer struct {
	denyErr error
}

func (f fakeAuthorizer) AuthorizeAction(
	_ context.Context,
	actor domain.Actor,
	action useradminv1.AuthorizationAction,
	_ *uuid.UUID,
	requireMFA bool,
) (domain.Role, error) {
	if f.denyErr != nil {
		return "", f.denyErr
	}
	if actor.Role == domain.RoleScientist {
		return "", domain.ErrPermissionDenied
	}
	if action == useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SYSADMIN_EXECUTE_ACTION {
		if actor.Role != domain.RoleSystemAdmin {
			return "", domain.ErrPermissionDenied
		}
		if requireMFA && !actor.MFAVerified {
			return "", domain.ErrPermissionDenied
		}
	}
	if !actor.Role.IsValid() {
		return domain.RolePlayer, nil
	}
	return actor.Role, nil
}

type memWorldStore struct {
	mu      sync.Mutex
	servers map[uuid.UUID]domain.WorldServer
	bySlug  map[string]uuid.UUID
	outbox  []domain.OutboxEvent
}

func newMemWorldStore() *memWorldStore {
	return &memWorldStore{
		servers: make(map[uuid.UUID]domain.WorldServer),
		bySlug:  make(map[string]uuid.UUID),
	}
}

func (m *memWorldStore) SeedStarterWorldServer(_ context.Context, p repository.SeedWorldServerParams) (domain.WorldServer, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existingID, ok := m.bySlug[p.Slug]; ok {
		return m.servers[existingID], false, nil
	}
	id := uuid.MustNew()
	chID := uuid.MustNew()
	now := time.Now().UTC()
	srv := domain.WorldServer{
		ID:              id,
		Slug:            p.Slug,
		DisplayName:     p.DisplayName,
		Region:          p.Region,
		Language:        p.Language,
		Category:        p.Category,
		Status:          p.Status,
		MaxCapacity:     p.MaxCapacity,
		ActiveOccupancy: 0,
		PopulationBand:  domain.PopulationBandLow,
		GlobalChannelID: &chID,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	m.servers[id] = srv
	m.bySlug[p.Slug] = id
	return srv, true, nil
}

func (m *memWorldStore) ListWorldServers(_ context.Context, f domain.ListWorldServersFilter) (repository.ListWorldServersPage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var list []domain.WorldServer
	for _, s := range m.servers {
		if f.Language != "" && s.Language != f.Language {
			continue
		}
		if f.Region != "" && s.Region != f.Region {
			continue
		}
		if f.Category != nil && s.Category != *f.Category {
			continue
		}
		if f.ExcludeUnavailable && (!s.Status.IsEligibleForRecommendation() || s.ActiveOccupancy >= s.MaxCapacity) {
			continue
		}
		if f.AfterID != nil && s.ID.String() <= f.AfterID.String() {
			continue
		}
		list = append(list, s)
	}
	slices.SortFunc(list, func(a, b domain.WorldServer) int {
		if a.ID.String() < b.ID.String() {
			return -1
		}
		return 1
	})
	page := repository.ListWorldServersPage{}
	if len(list) > f.Limit {
		page.HasMore = true
		list = list[:f.Limit]
		page.NextCursor = list[len(list)-1].ID.String()
	}
	page.Servers = list
	return page, nil
}

func (m *memWorldStore) ListEligibleWorldServers(_ context.Context) ([]domain.WorldServer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var eligible []domain.WorldServer
	for _, s := range m.servers {
		if s.Status.IsEligibleForRecommendation() && s.ActiveOccupancy < s.MaxCapacity {
			eligible = append(eligible, s)
		}
	}
	return eligible, nil
}

func (m *memWorldStore) GetWorldServerByID(_ context.Context, id uuid.UUID) (domain.WorldServer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	srv, ok := m.servers[id]
	if !ok {
		return domain.WorldServer{}, domain.ErrNotFound
	}
	return srv, nil
}

func (m *memWorldStore) GetWorldServerBySlug(_ context.Context, slug string) (domain.WorldServer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.bySlug[slug]
	if !ok {
		return domain.WorldServer{}, domain.ErrNotFound
	}
	return m.servers[id], nil
}

func (m *memWorldStore) UpdateWorldServerOccupancy(_ context.Context, p repository.UpdateOccupancyParams) (repository.UpdateOccupancyResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	srv, ok := m.servers[p.WorldServerID]
	if !ok {
		return repository.UpdateOccupancyResult{}, domain.ErrNotFound
	}
	prevStatus := srv.Status
	prevBand := srv.PopulationBand
	nextOcc := domain.ResolveNextOccupancy(srv.ActiveOccupancy, p.AbsoluteOccupancy, p.OccupancyDelta)
	nextStatus, nextBand := domain.ComputeOccupancyTransition(prevStatus, nextOcc, srv.MaxCapacity)
	changed := nextStatus != prevStatus || nextBand != prevBand

	srv.ActiveOccupancy = nextOcc
	srv.Status = nextStatus
	srv.PopulationBand = nextBand
	srv.UpdatedAt = p.UpdatedAt
	m.servers[p.WorldServerID] = srv

	if changed && p.BuildOutbox != nil {
		ev, err := p.BuildOutbox(prevStatus, srv)
		if err != nil {
			return repository.UpdateOccupancyResult{}, err
		}
		m.outbox = append(m.outbox, ev)
	}
	return repository.UpdateOccupancyResult{Server: srv, StatusChanged: changed}, nil
}

func (m *memWorldStore) SetWorldServerStatus(_ context.Context, p repository.SetWorldServerStatusParams) (domain.WorldServer, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	srv, ok := m.servers[p.WorldServerID]
	if !ok {
		return domain.WorldServer{}, false, domain.ErrNotFound
	}
	prevStatus := srv.Status
	nextStatus := p.TargetStatus
	if nextStatus == domain.WorldServerStatusOnline {
		nextStatus = domain.DeriveOperationalStatus(srv.ActiveOccupancy, srv.MaxCapacity)
	}
	changed := nextStatus != prevStatus
	srv.Status = nextStatus
	srv.UpdatedAt = p.UpdatedAt
	m.servers[p.WorldServerID] = srv

	if changed && p.BuildOutbox != nil {
		ev, err := p.BuildOutbox(prevStatus, srv)
		if err != nil {
			return domain.WorldServer{}, false, err
		}
		m.outbox = append(m.outbox, ev)
	}
	return srv, changed, nil
}

func TestBootstrapListRecommendOccupancyAndAdminStatus(t *testing.T) {
	t.Parallel()

	store := newMemWorldStore()
	report, err := service.Bootstrap(t.Context(), store, nil)
	if err != nil {
		t.Fatalf("Bootstrap() error: %v", err)
	}
	if len(report.Servers) != 5 {
		t.Fatalf("seeded server count = %d, want 5", len(report.Servers))
	}
	// Re-running Bootstrap must remain idempotent.
	second, err := service.Bootstrap(t.Context(), store, nil)
	if err != nil {
		t.Fatalf("second Bootstrap() error: %v", err)
	}
	for _, s := range second.Servers {
		if s.Created {
			t.Fatalf("starter server %s reported created=true on second bootstrap", s.Slug)
		}
	}

	wakeCount := 0
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	svc, err := service.NewRegistryService(
		store,
		fakeAuthorizer{},
		"0.1.0",
		nil,
		nil,
		service.WithClock(fixedClock{now: now}),
		service.WithOutboxNotifier(func() { wakeCount++ }),
		service.WithRequireAdminMFA(true),
	)
	if err != nil {
		t.Fatalf("NewRegistryService() error: %v", err)
	}

	// SCIENTIST must be denied actor-scoped directory queries; PLAYER passes.
	uid, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}
	if _, listErr := svc.ListWorldServers(t.Context(), service.ListWorldServersInput{
		Actor: &domain.Actor{UserID: uid, Role: domain.RoleScientist},
	}); !errors.Is(listErr, domain.ErrPermissionDenied) {
		t.Fatalf("SCIENTIST ListWorldServers err = %v, want ErrPermissionDenied", listErr)
	}

	listRes, err := svc.ListWorldServers(t.Context(), service.ListWorldServersInput{
		Actor:          &domain.Actor{UserID: uid, Role: domain.RolePlayer},
		LanguageFilter: "de",
		PageSize:       200,
	})
	if err != nil || len(listRes.Servers) != 1 || listRes.Servers[0].Slug != "world-rp-3" {
		t.Fatalf("filtered ListWorldServers = (%+v, %v)", listRes, err)
	}

	globalSrv, err := svc.GetWorldServer(t.Context(), service.GetWorldServerInput{Slug: "world-global-1"})
	if err != nil {
		t.Fatalf("GetWorldServer(world-global-1) error: %v", err)
	}

	// Update occupancy from LOW -> HIGH_LOAD (400/500 = 80%) and verify outbox EventEnvelope.
	abs400 := int32(400)
	occRes, err := svc.UpdateWorldServerOccupancy(t.Context(), service.UpdateOccupancyInput{
		WorldServerID:     globalSrv.ID,
		AbsoluteOccupancy: &abs400,
	})
	if err != nil {
		t.Fatalf("UpdateWorldServerOccupancy error: %v", err)
	}
	if !occRes.StatusChanged || occRes.Server.PopulationBand != domain.PopulationBandHigh || occRes.Server.Status != domain.WorldServerStatusHighLoad {
		t.Fatalf("unexpected occupancy transition: %+v", occRes)
	}
	if wakeCount != 1 || len(store.outbox) != 1 {
		t.Fatalf("wakeCount=%d outbox=%d, want 1/1", wakeCount, len(store.outbox))
	}
	var env commonv1.EventEnvelope
	if unmarshalErr := proto.Unmarshal(store.outbox[0].Payload, &env); unmarshalErr != nil {
		t.Fatalf("proto.Unmarshal EventEnvelope: %v", unmarshalErr)
	}
	if env.GetSubject() != service.SubjectWorldServerStatusChanged {
		t.Fatalf("outbox subject = %q, want %q", env.GetSubject(), service.SubjectWorldServerStatusChanged)
	}
	var changedEv chatv1.ChatWorldServerStatusChangedEvent
	if anyErr := anypb.UnmarshalTo(env.GetPayload(), &changedEv, proto.UnmarshalOptions{}); anyErr != nil {
		t.Fatalf("UnmarshalTo ChatWorldServerStatusChangedEvent: %v", anyErr)
	}
	if changedEv.GetSlug() != "world-global-1" || changedEv.GetPopulationBand() != chatv1.PopulationBand_POPULATION_BAND_HIGH {
		t.Fatalf("unexpected status changed event payload: %+v", &changedEv)
	}

	// RecommendWorldServer for EN should avoid HIGH_LOAD world-global-1 in favor of 0-occupancy EN realm.
	rec, err := svc.RecommendWorldServer(t.Context(), service.RecommendWorldServerInput{
		UserID:            uid,
		PreferredLanguage: "en",
	})
	if err != nil {
		t.Fatalf("RecommendWorldServer error: %v", err)
	}
	if rec.Server.Slug == "world-global-1" {
		t.Fatal("RecommendWorldServer picked 80% HIGH_LOAD world-global-1 over 0% EN servers")
	}

	// Non-admin and unverified-MFA admin must fail SetWorldServerStatus.
	if _, mfaErr := svc.SetWorldServerStatus(t.Context(), service.SetWorldServerStatusInput{
		Actor:         domain.Actor{UserID: uid, Role: domain.RoleSystemAdmin, MFAVerified: false},
		WorldServerID: globalSrv.ID,
		TargetStatus:  domain.WorldServerStatusDraining,
		Rationale:     "Scheduled maintenance window",
	}); !errors.Is(mfaErr, domain.ErrPermissionDenied) {
		t.Fatalf("expected ErrPermissionDenied without MFA, got %v", mfaErr)
	}

	updated, err := svc.SetWorldServerStatus(t.Context(), service.SetWorldServerStatusInput{
		Actor:         domain.Actor{UserID: uid, Role: domain.RoleSystemAdmin, MFAVerified: true},
		WorldServerID: globalSrv.ID,
		TargetStatus:  domain.WorldServerStatusDraining,
		Rationale:     "Scheduled maintenance window",
	})
	if err != nil || updated.Status != domain.WorldServerStatusDraining {
		t.Fatalf("SetWorldServerStatus(DRAINING) = (%+v, %v)", updated, err)
	}
	if wakeCount != 2 || len(store.outbox) != 2 {
		t.Fatalf("expected outbox notification on status transition, wakeCount=%d outbox=%d", wakeCount, len(store.outbox))
	}

	occSnap, err := svc.GetWorldServerOccupancy(t.Context(), globalSrv.ID)
	if err != nil || occSnap.Status != domain.WorldServerStatusDraining {
		t.Fatalf("GetWorldServerOccupancy = (%+v, %v)", occSnap, err)
	}
}

func TestUserAdminAuthorizerAndClientTLS(t *testing.T) {
	t.Parallel()

	uid, err := uuid.NewUserID()
	if err != nil {
		t.Fatalf("NewUserID: %v", err)
	}

	authz, err := service.NewUserAdminAuthorizer(&fakeAuthzClient{
		resp: &useradminv1.AuthorizeActionResponse{
			Allowed:      true,
			ResolvedRole: commonv1.Role_ROLE_SYSTEM_ADMIN,
		},
	})
	if err != nil {
		t.Fatalf("NewUserAdminAuthorizer: %v", err)
	}
	role, err := authz.AuthorizeAction(t.Context(), domain.Actor{UserID: uid, Role: domain.RoleSystemAdmin, MFAVerified: true}, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SYSADMIN_EXECUTE_ACTION, nil, true)
	if err != nil || role != domain.RoleSystemAdmin {
		t.Fatalf("AuthorizeAction allowed = (%s, %v)", role, err)
	}

	deniedAuthz, deniedSetupErr := service.NewUserAdminAuthorizer(&fakeAuthzClient{
		resp: &useradminv1.AuthorizeActionResponse{Allowed: false, DenialCode: "SESSION_REVOKED"},
	})
	if deniedSetupErr != nil {
		t.Fatalf("NewUserAdminAuthorizer(denied): %v", deniedSetupErr)
	}
	if _, authErr := deniedAuthz.AuthorizeAction(t.Context(), domain.Actor{UserID: uid}, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, false); !errors.Is(authErr, domain.ErrUnauthenticated) {
		t.Fatalf("expected ErrUnauthenticated for SESSION_REVOKED, got %v", authErr)
	}

	for _, tc := range []struct {
		grpcErr error
		want    error
	}{
		{grpcErr: status.Error(codes.Unauthenticated, "expired"), want: domain.ErrUnauthenticated},
		{grpcErr: status.Error(codes.PermissionDenied, "denied"), want: domain.ErrPermissionDenied},
		{grpcErr: status.Error(codes.InvalidArgument, "bad"), want: domain.ErrInvalidArgument},
	} {
		errClient, setupErr := service.NewUserAdminAuthorizer(&fakeAuthzClient{err: tc.grpcErr})
		if setupErr != nil {
			t.Fatalf("NewUserAdminAuthorizer(err): %v", setupErr)
		}
		if _, gotErr := errClient.AuthorizeAction(t.Context(), domain.Actor{UserID: uid}, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_CHAT_PARTICIPATE, nil, false); !errors.Is(gotErr, tc.want) {
			t.Fatalf("AuthorizeAction(%v) = %v, want %v", tc.grpcErr, gotErr, tc.want)
		}
	}

	tlsEnabled := true
	tlsCfg := service.BuildClientTLSConfig(
		svccfg.UpstreamClientsConfig{ClientTLSEnabled: &tlsEnabled, ClientTLSMinVersion: "1.3"},
		sharedcfg.ServerConfig{},
		sharedcfg.EncryptionConfig{TLSRequirePQ: true},
	)
	if !tlsCfg.Enabled || tlsCfg.MinVersion != "1.3" || tlsCfg.RequirePQ == nil || !*tlsCfg.RequirePQ {
		t.Fatalf("unexpected BuildClientTLSConfig output: %+v", tlsCfg)
	}
}

func TestRegistryServiceValidationAndEdgeCases(t *testing.T) {
	t.Parallel()

	store := newMemWorldStore()
	if _, err := service.Bootstrap(t.Context(), store, nil); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	rt, rtErr := telemetry.Init(t.Context(), telemetry.Config{
		Service: sharedcfg.ServiceInfo{Name: "chat-world-registry", Namespace: "chat", Environment: sharedcfg.EnvironmentLocal},
		Server:  sharedcfg.ServerConfig{Host: "127.0.0.1", AdminPort: 9090},
		Telemetry: sharedcfg.TelemetryConfig{
			AdminPort:         9090,
			ShutdownTimeout:   5 * time.Second,
			OTLPTLSMinVersion: "1.3",
			TraceSampleRatio:  1.0,
			MetricsEnabled:    true,
		},
	}, sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-18"))
	if rtErr != nil {
		t.Fatalf("telemetry.Init error: %v", rtErr)
	}
	defer func() {
		if shutErr := rt.Shutdown(t.Context()); shutErr != nil {
			t.Errorf("rt.Shutdown() error: %v", shutErr)
		}
	}()

	svc, err := service.NewRegistryService(store, fakeAuthorizer{}, "0.1.0", nil, rt)
	if err != nil {
		t.Fatalf("NewRegistryService: %v", err)
	}

	uid, uidErr := uuid.NewUserID()
	if uidErr != nil {
		t.Fatalf("NewUserID: %v", uidErr)
	}
	badCat := domain.WorldServerCategory("INVALID")
	genCat := domain.WorldServerCategoryGeneral

	// Actor validation & SYSTEM_ADMIN directory query path.
	if _, listErr := svc.ListWorldServers(t.Context(), service.ListWorldServersInput{
		Actor: &domain.Actor{UserID: uid, Role: domain.RoleSystemAdmin, MFAVerified: true},
	}); listErr != nil {
		t.Fatalf("SYSTEM_ADMIN ListWorldServers failed: %v", listErr)
	}
	if _, listErr := svc.ListWorldServers(t.Context(), service.ListWorldServersInput{
		LanguageFilter: "bad-lang-999999999",
	}); !errors.Is(listErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected invalid language filter error, got %v", listErr)
	}
	if _, listErr := svc.ListWorldServers(t.Context(), service.ListWorldServersInput{
		RegionFilter: "invalid region!",
	}); !errors.Is(listErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected invalid region filter error, got %v", listErr)
	}
	if _, listErr := svc.ListWorldServers(t.Context(), service.ListWorldServersInput{
		CategoryFilter: &badCat,
	}); !errors.Is(listErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected invalid category filter error, got %v", listErr)
	}
	if _, listErr := svc.ListWorldServers(t.Context(), service.ListWorldServersInput{
		Cursor: "not-a-uuid",
	}); !errors.Is(listErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected invalid cursor error, got %v", listErr)
	}
	page1, err := svc.ListWorldServers(t.Context(), service.ListWorldServersInput{
		PageSize:           2,
		ExcludeUnavailable: true,
		CategoryFilter:     &genCat,
	})
	if err != nil || len(page1.Servers) == 0 {
		t.Fatalf("paginated ListWorldServers = (%+v, %v)", page1, err)
	}

	// GetWorldServer by ID, mismatch slug, missing args, nil ID.
	srv := page1.Servers[0]
	gotByID, err := svc.GetWorldServer(t.Context(), service.GetWorldServerInput{WorldServerID: &srv.ID})
	if err != nil || gotByID.Slug != srv.Slug {
		t.Fatalf("GetWorldServer(ID) = (%+v, %v)", gotByID, err)
	}
	if _, mismatchErr := svc.GetWorldServer(t.Context(), service.GetWorldServerInput{
		WorldServerID: &srv.ID,
		Slug:          "world-rp-3",
	}); !errors.Is(mismatchErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected mismatch error, got %v", mismatchErr)
	}
	if _, emptyErr := svc.GetWorldServer(t.Context(), service.GetWorldServerInput{}); !errors.Is(emptyErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected missing selector error, got %v", emptyErr)
	}
	var nilID uuid.UUID
	if _, nilErr := svc.GetWorldServer(t.Context(), service.GetWorldServerInput{WorldServerID: &nilID}); !errors.Is(nilErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected nil ID error, got %v", nilErr)
	}

	// RecommendWorldServer error branches.
	if _, recErr := svc.RecommendWorldServer(t.Context(), service.RecommendWorldServerInput{}); !errors.Is(recErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected missing user_id error, got %v", recErr)
	}
	if _, recErr := svc.RecommendWorldServer(t.Context(), service.RecommendWorldServerInput{
		UserID:            uid,
		PreferredCategory: &badCat,
	}); !errors.Is(recErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected invalid preferred_category error, got %v", recErr)
	}

	// UpdateWorldServerOccupancy steady state (statusChanged == false).
	steadyRes, err := svc.UpdateWorldServerOccupancy(t.Context(), service.UpdateOccupancyInput{
		WorldServerID:  srv.ID,
		OccupancyDelta: 5,
	})
	if err != nil || steadyRes.StatusChanged || steadyRes.Server.ActiveOccupancy != 5 {
		t.Fatalf("steady UpdateWorldServerOccupancy = (%+v, %v)", steadyRes, err)
	}

	// SetWorldServerStatus invalid inputs & ONLINE restore.
	if _, statusErr := svc.SetWorldServerStatus(t.Context(), service.SetWorldServerStatusInput{
		Actor:         domain.Actor{UserID: uid, Role: domain.RoleSystemAdmin, MFAVerified: true},
		WorldServerID: srv.ID,
		TargetStatus:  domain.WorldServerStatusFull,
		Rationale:     "Invalid direct status",
	}); !errors.Is(statusErr, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for FULL target, got %v", statusErr)
	}
	if _, statusErr := svc.SetWorldServerStatus(t.Context(), service.SetWorldServerStatusInput{
		Actor:         domain.Actor{UserID: uid, Role: domain.RoleSystemAdmin, MFAVerified: true},
		WorldServerID: srv.ID,
		TargetStatus:  domain.WorldServerStatusOnline,
		Rationale:     "Verified healthy",
	}); statusErr != nil {
		t.Fatalf("SetWorldServerStatus(ONLINE) failed: %v", statusErr)
	}
}
