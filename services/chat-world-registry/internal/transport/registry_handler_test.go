// SPDX-License-Identifier: BSD-3-Clause

package transport_test

import (
	"context"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	sharedcfg "github.com/ladrost/princesspink/libs/config"
	chatv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/chat/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	svccfg "github.com/ladrost/princesspink/services/chat-world-registry/internal/config"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/repository"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/service"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/transport"
)

type stubStore struct {
	servers map[uuid.UUID]domain.WorldServer
}

func newStubStore() *stubStore {
	s1 := uuid.MustNew()
	c1 := uuid.MustNew()
	s2 := uuid.MustNew()
	c2 := uuid.MustNew()
	now := time.Now().UTC()
	return &stubStore{
		servers: map[uuid.UUID]domain.WorldServer{
			s1: {
				ID: s1, Slug: "world-global-1", DisplayName: "World Global 1",
				Region: "global", Language: "en", Category: domain.WorldServerCategoryGeneral,
				Status: domain.WorldServerStatusOnline, MaxCapacity: 500, ActiveOccupancy: 20,
				PopulationBand: domain.PopulationBandLow, GlobalChannelID: &c1, CreatedAt: now, UpdatedAt: now,
			},
			s2: {
				ID: s2, Slug: "world-rp-3", DisplayName: "World Roleplay 3",
				Region: "eu-central", Language: "de", Category: domain.WorldServerCategoryRoleplay,
				Status: domain.WorldServerStatusDraining, MaxCapacity: 400, ActiveOccupancy: 10,
				PopulationBand: domain.PopulationBandLow, GlobalChannelID: &c2, CreatedAt: now, UpdatedAt: now,
			},
		},
	}
}

func (s *stubStore) SeedStarterWorldServer(context.Context, repository.SeedWorldServerParams) (domain.WorldServer, bool, error) {
	return domain.WorldServer{}, false, nil
}
func (s *stubStore) ListWorldServers(_ context.Context, _ domain.ListWorldServersFilter) (repository.ListWorldServersPage, error) {
	var list []domain.WorldServer
	for _, srv := range s.servers {
		list = append(list, srv)
	}
	return repository.ListWorldServersPage{Servers: list}, nil
}
func (s *stubStore) ListEligibleWorldServers(context.Context) ([]domain.WorldServer, error) {
	var list []domain.WorldServer
	for _, srv := range s.servers {
		if srv.Status.IsEligibleForRecommendation() {
			list = append(list, srv)
		}
	}
	return list, nil
}
func (s *stubStore) GetWorldServerByID(_ context.Context, id uuid.UUID) (domain.WorldServer, error) {
	srv, ok := s.servers[id]
	if !ok {
		return domain.WorldServer{}, domain.ErrNotFound
	}
	return srv, nil
}
func (s *stubStore) GetWorldServerBySlug(_ context.Context, slug string) (domain.WorldServer, error) {
	for _, srv := range s.servers {
		if srv.Slug == slug {
			return srv, nil
		}
	}
	return domain.WorldServer{}, domain.ErrNotFound
}
func (s *stubStore) UpdateWorldServerOccupancy(_ context.Context, p repository.UpdateOccupancyParams) (repository.UpdateOccupancyResult, error) {
	srv, ok := s.servers[p.WorldServerID]
	if !ok {
		return repository.UpdateOccupancyResult{}, domain.ErrNotFound
	}
	prev := srv.Status
	prevBand := srv.PopulationBand
	nextOcc := domain.ResolveNextOccupancy(srv.ActiveOccupancy, p.AbsoluteOccupancy, p.OccupancyDelta)
	nextStatus, nextBand := domain.ComputeOccupancyTransition(prev, nextOcc, srv.MaxCapacity)
	srv.ActiveOccupancy = nextOcc
	srv.Status = nextStatus
	srv.PopulationBand = nextBand
	s.servers[p.WorldServerID] = srv
	return repository.UpdateOccupancyResult{Server: srv, StatusChanged: nextStatus != prev || nextBand != prevBand}, nil
}
func (s *stubStore) SetWorldServerStatus(_ context.Context, p repository.SetWorldServerStatusParams) (domain.WorldServer, bool, error) {
	srv, ok := s.servers[p.WorldServerID]
	if !ok {
		return domain.WorldServer{}, false, domain.ErrNotFound
	}
	changed := srv.Status != p.TargetStatus
	srv.Status = p.TargetStatus
	s.servers[p.WorldServerID] = srv
	return srv, changed, nil
}

type allowAuthz struct{}

func (allowAuthz) AuthorizeAction(_ context.Context, actor domain.Actor, _ useradminv1.AuthorizationAction, _ *uuid.UUID, _ bool) (domain.Role, error) {
	if actor.Role == domain.RoleScientist {
		return "", domain.ErrPermissionDenied
	}
	if !actor.MFAVerified && actor.Role == domain.RoleSystemAdmin {
		return "", domain.ErrPermissionDenied
	}
	return actor.Role, nil
}

func TestRegistryHandlerGRPCLoopback(t *testing.T) {
	t.Parallel()

	store := newStubStore()
	svc, err := service.NewRegistryService(store, allowAuthz{}, "0.1.0", nil, nil)
	if err != nil {
		t.Fatalf("NewRegistryService: %v", err)
	}
	handler, err := transport.NewRegistryHandler(svc)
	if err != nil {
		t.Fatalf("NewRegistryHandler: %v", err)
	}

	lis := bufconn.Listen(1024 * 1024)
	srv := grpc.NewServer()
	chatv1.RegisterChatWorldRegistryServiceServer(srv, handler)
	go func() {
		if serveErr := srv.Serve(lis); serveErr != nil {
			t.Logf("bufconn grpc serve exited: %v", serveErr)
		}
	}()
	t.Cleanup(srv.GracefulStop)

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
			return lis.Dial()
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("grpc.NewClient: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("conn.Close(): %v", closeErr)
		}
	})

	client := chatv1.NewChatWorldRegistryServiceClient(conn)

	listResp, err := client.ListWorldServers(t.Context(), &chatv1.ListWorldServersRequest{})
	if err != nil || len(listResp.GetServers()) != 2 {
		t.Fatalf("ListWorldServers = (%+v, %v)", listResp, err)
	}

	getResp, err := client.GetWorldServer(t.Context(), &chatv1.GetWorldServerRequest{Slug: new("world-global-1")})
	if err != nil || getResp.GetServer().GetSlug() != "world-global-1" {
		t.Fatalf("GetWorldServer = (%+v, %v)", getResp, err)
	}

	uid := uuid.MustNew()
	recResp, err := client.RecommendWorldServer(t.Context(), &chatv1.RecommendWorldServerRequest{
		UserId: &commonv1.Uuid{Value: uid.String()},
	})
	if err != nil || recResp.GetServer().GetSlug() != "world-global-1" {
		t.Fatalf("RecommendWorldServer = (%+v, %v)", recResp, err)
	}

	abs400 := int32(400)
	updResp, err := client.UpdateWorldServerOccupancy(t.Context(), &chatv1.UpdateWorldServerOccupancyRequest{
		WorldServerId:     getResp.GetServer().GetWorldServerId(),
		AbsoluteOccupancy: &abs400,
	})
	if err != nil || !updResp.GetStatusChanged() || updResp.GetOccupancy().GetPopulationBand() != chatv1.PopulationBand_POPULATION_BAND_HIGH {
		t.Fatalf("UpdateWorldServerOccupancy = (%+v, %v)", updResp, err)
	}

	occResp, err := client.GetWorldServerOccupancy(t.Context(), &chatv1.GetWorldServerOccupancyRequest{
		WorldServerId: getResp.GetServer().GetWorldServerId(),
	})
	if err != nil || occResp.GetOccupancy().GetActiveOccupancy() != 400 {
		t.Fatalf("GetWorldServerOccupancy = (%+v, %v)", occResp, err)
	}

	// Non-MFA SYSTEM_ADMIN must be rejected with PermissionDenied.
	_, err = client.SetWorldServerStatus(t.Context(), &chatv1.SetWorldServerStatusRequest{
		Actor: &commonv1.ActorContext{
			UserId:      &commonv1.Uuid{Value: uid.String()},
			Role:        commonv1.Role_ROLE_SYSTEM_ADMIN,
			MfaVerified: false,
		},
		WorldServerId: getResp.GetServer().GetWorldServerId(),
		TargetStatus:  chatv1.WorldServerStatus_WORLD_SERVER_STATUS_MAINTENANCE,
		Rationale:     "Emergency drain",
	})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("SetWorldServerStatus without MFA code = %v, want PermissionDenied", status.Code(err))
	}

	setResp, err := client.SetWorldServerStatus(t.Context(), &chatv1.SetWorldServerStatusRequest{
		Actor: &commonv1.ActorContext{
			UserId:      &commonv1.Uuid{Value: uid.String()},
			Role:        commonv1.Role_ROLE_SYSTEM_ADMIN,
			MfaVerified: true,
		},
		WorldServerId: getResp.GetServer().GetWorldServerId(),
		TargetStatus:  chatv1.WorldServerStatus_WORLD_SERVER_STATUS_MAINTENANCE,
		Rationale:     "Scheduled maintenance",
	})
	if err != nil || setResp.GetServer().GetStatus() != chatv1.WorldServerStatus_WORLD_SERVER_STATUS_MAINTENANCE {
		t.Fatalf("SetWorldServerStatus = (%+v, %v)", setResp, err)
	}

	// NewGRPCServer construction check in local environment.
	grpcSrv, err := transport.NewGRPCServer(svccfg.Config{
		Service: sharedcfg.ServiceInfo{Name: "chat-world-registry", Namespace: "chat", Environment: sharedcfg.EnvironmentLocal},
		Server:  sharedcfg.ServerConfig{Host: "127.0.0.1", GRPCPort: 50051, ShutdownTimeout: 5 * time.Second},
	}, sharedcfg.NewBuildInfo("0.1.0", "test", "2026-12-18"), svc, nil, nil)
	if err != nil {
		t.Fatalf("NewGRPCServer error: %v", err)
	}
	if shutErr := grpcSrv.Shutdown(t.Context()); shutErr != nil {
		t.Fatalf("grpcSrv.Shutdown() error: %v", shutErr)
	}

	// Error & validation branches across RPCs.
	for _, fn := range []struct {
		name string
		call func() error
		want codes.Code
	}{
		{
			name: "ListWorldServers invalid cursor",
			call: func() error {
				_, err := client.ListWorldServers(t.Context(), &chatv1.ListWorldServersRequest{
					Page: &commonv1.PageRequest{Cursor: "bad-cursor"},
				})
				return err
			},
			want: codes.InvalidArgument,
		},
		{
			name: "GetWorldServer not found",
			call: func() error {
				_, err := client.GetWorldServer(t.Context(), &chatv1.GetWorldServerRequest{Slug: new("world-missing-9")})
				return err
			},
			want: codes.NotFound,
		},
		{
			name: "RecommendWorldServer missing user_id",
			call: func() error {
				_, err := client.RecommendWorldServer(t.Context(), &chatv1.RecommendWorldServerRequest{})
				return err
			},
			want: codes.InvalidArgument,
		},
		{
			name: "GetWorldServerOccupancy invalid uuid",
			call: func() error {
				_, err := client.GetWorldServerOccupancy(t.Context(), &chatv1.GetWorldServerOccupancyRequest{
					WorldServerId: &commonv1.Uuid{Value: "bad"},
				})
				return err
			},
			want: codes.InvalidArgument,
		},
		{
			name: "UpdateWorldServerOccupancy not found",
			call: func() error {
				_, err := client.UpdateWorldServerOccupancy(t.Context(), &chatv1.UpdateWorldServerOccupancyRequest{
					WorldServerId: &commonv1.Uuid{Value: uuid.MustNew().String()},
				})
				return err
			},
			want: codes.NotFound,
		},
		{
			name: "SetWorldServerStatus missing rationale",
			call: func() error {
				_, err := client.SetWorldServerStatus(t.Context(), &chatv1.SetWorldServerStatusRequest{
					Actor: &commonv1.ActorContext{
						UserId:      &commonv1.Uuid{Value: uid.String()},
						Role:        commonv1.Role_ROLE_SYSTEM_ADMIN,
						MfaVerified: true,
					},
					WorldServerId: getResp.GetServer().GetWorldServerId(),
					TargetStatus:  chatv1.WorldServerStatus_WORLD_SERVER_STATUS_ONLINE,
				})
				return err
			},
			want: codes.InvalidArgument,
		},
	} {
		t.Run(fn.name, func(t *testing.T) {
			if got := status.Code(fn.call()); got != fn.want {
				t.Fatalf("%s code = %v, want %v", fn.name, got, fn.want)
			}
		})
	}
}
