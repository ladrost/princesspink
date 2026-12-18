// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"time"

	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/repository"
)

// WorldServerStore abstracts chat.world_servers, GLOBAL chat.channels, and
// chat.outbox_events persistence behind consumer-defined service methods.
type WorldServerStore interface {
	SeedStarterWorldServer(ctx context.Context, params repository.SeedWorldServerParams) (domain.WorldServer, bool, error)
	ListWorldServers(ctx context.Context, filter domain.ListWorldServersFilter) (repository.ListWorldServersPage, error)
	ListEligibleWorldServers(ctx context.Context) ([]domain.WorldServer, error)
	GetWorldServerByID(ctx context.Context, id uuid.UUID) (domain.WorldServer, error)
	GetWorldServerBySlug(ctx context.Context, slug string) (domain.WorldServer, error)
	UpdateWorldServerOccupancy(ctx context.Context, params repository.UpdateOccupancyParams) (repository.UpdateOccupancyResult, error)
	SetWorldServerStatus(ctx context.Context, params repository.SetWorldServerStatusParams) (domain.WorldServer, bool, error)
}

// Authorizer synchronously verifies active account status, mutually exclusive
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

// Clock provides deterministic UTC timestamps in tests and wall-clock UTC in
// production.
type Clock interface {
	Now() time.Time
}

type systemClock struct{}

func (systemClock) Now() time.Time {
	return time.Now().UTC()
}
