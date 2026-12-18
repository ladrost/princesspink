// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/domain"
	"github.com/ladrost/princesspink/services/chat-world-registry/internal/repository"
)

// StarterWorldSeedResult summarizes the bootstrap state of one starter World
// Chat Server and its bound GLOBAL channel.
type StarterWorldSeedResult struct {
	// Slug is the machine slug of the seeded World Chat Server.
	Slug string

	// WorldServerID is the UUIDv7 identifier of the World Chat Server.
	WorldServerID uuid.UUID

	// GlobalChannelID is the UUIDv7 identifier of the bound GLOBAL channel.
	GlobalChannelID *uuid.UUID

	// Created is true when the World Chat Server row was inserted in this run.
	Created bool
}

// BootstrapReport summarizes an idempotent `chat-world-registry bootstrap`
// execution across all 5 starter World Chat Servers (`world-global-1` ..
// `world-rp-3`; docs/SETUP.md Stage 5.4, ADR-0002, ADR-0017).
type BootstrapReport struct {
	// Servers lists each starter World Chat Server seeded or verified.
	Servers []StarterWorldSeedResult
}

// StarterWorldServers returns the canonical 5 starter World Chat Servers
// provisioned idempotently during Stage 5.4 / `chat-world-registry bootstrap`.
func StarterWorldServers() []repository.SeedWorldServerParams {
	return []repository.SeedWorldServerParams{
		{
			Slug:        "world-global-1",
			DisplayName: "World Global 1",
			Region:      "global",
			Language:    "en",
			Category:    domain.WorldServerCategoryGeneral,
			Status:      domain.WorldServerStatusOnline,
			MaxCapacity: 500,
		},
		{
			Slug:        "world-newcomer-1",
			DisplayName: "World Newcomer 1",
			Region:      "global",
			Language:    "en",
			Category:    domain.WorldServerCategoryNewcomer,
			Status:      domain.WorldServerStatusOnline,
			MaxCapacity: 300,
		},
		{
			Slug:        "world-science-1",
			DisplayName: "World Science 1",
			Region:      "global",
			Language:    "en",
			Category:    domain.WorldServerCategoryScience,
			Status:      domain.WorldServerStatusOnline,
			MaxCapacity: 300,
		},
		{
			Slug:        "world-rp-2",
			DisplayName: "World Roleplay 2",
			Region:      "na-east",
			Language:    "en",
			Category:    domain.WorldServerCategoryRoleplay,
			Status:      domain.WorldServerStatusOnline,
			MaxCapacity: 400,
		},
		{
			Slug:        "world-rp-3",
			DisplayName: "World Roleplay 3",
			Region:      "eu-central",
			Language:    "de",
			Category:    domain.WorldServerCategoryRoleplay,
			Status:      domain.WorldServerStatusOnline,
			MaxCapacity: 400,
		},
	}
}

// Bootstrap idempotently seeds the 5 starter World Chat Servers
// (`world-global-1` .. `world-rp-3`) and their bound GLOBAL channels using
// `ON CONFLICT DO NOTHING` (docs/SETUP.md Stage 5.4, ADR-0002, ADR-0017).
func Bootstrap(ctx context.Context, store WorldServerStore, logger *slog.Logger) (BootstrapReport, error) {
	if store == nil {
		return BootstrapReport{}, fmt.Errorf("%w: world server store must not be nil", domain.ErrInvalidArgument)
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	seeds := StarterWorldServers()
	report := BootstrapReport{
		Servers: make([]StarterWorldSeedResult, 0, len(seeds)),
	}

	for _, seed := range seeds {
		srv, created, err := store.SeedStarterWorldServer(ctx, seed)
		if err != nil {
			return BootstrapReport{}, fmt.Errorf("bootstrap starter world server %s: %w", seed.Slug, err)
		}
		report.Servers = append(report.Servers, StarterWorldSeedResult{
			Slug:            srv.Slug,
			WorldServerID:   srv.ID,
			GlobalChannelID: srv.GlobalChannelID,
			Created:         created,
		})
		logger.InfoContext(ctx, "bootstrapped starter world chat server",
			slog.String("world_server_slug", srv.Slug),
			slog.String("category", srv.Category.String()),
			slog.Bool("created", created),
		)
	}
	return report, nil
}
