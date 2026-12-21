// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/repository"
)

// RegistryStore defines the consumer-side PostgreSQL repository contract
// required by [RegistryService].
type RegistryStore interface {
	LoadCharacterStateInput(ctx context.Context, p repository.LoadStateParams) (domain.StateReconstructionInput, error)
	AppendAttributeHistory(ctx context.Context, p repository.AppendHistoryParams) (domain.AttributeHistoryEntry, error)
}

// OutboxNotifier signals the outbox relay to wake immediately after an atomic
// transaction commits new outbox_events rows.
type OutboxNotifier interface {
	Notify()
}

// GetCharacterStateParams captures the inputs for [RegistryService.GetCharacterStateAtSimTick].
type GetCharacterStateParams struct {
	Actor               *domain.Actor
	CharacterID         uuid.UUID
	AtSim               time.Time
	GroupID             *uuid.UUID
	DiscoveryMode       domain.DiscoveryMode
	IncludeGenomeDigest bool
	CorrelationID       uuid.CorrelationID
}

// AppendHistoryCommand captures the inputs for [RegistryService.AppendAttributeHistory].
type AppendHistoryCommand struct {
	Actor                        *domain.Actor
	CharacterID                  uuid.UUID
	SourceGroupID                *uuid.UUID
	PregnancyID                  *uuid.UUID
	EffectiveAtSim               time.Time
	AttributeDomain              domain.AttributeDomain
	AttributeKey                 string
	PreviousValueJSON            []byte
	NewValueJSON                 []byte
	ChangeSource                 domain.HistoryChangeSource
	IsReappearancePregnancyWrite bool
	CorrelationID                uuid.CorrelationID
}
