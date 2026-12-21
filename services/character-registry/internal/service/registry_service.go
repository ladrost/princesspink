// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/refdata"
	"github.com/ladrost/princesspink/services/character-registry/internal/repository"
)

// RegistryService coordinates canonical character point-in-time reconstruction
// and append-only temporal ledger mutations with transactional
// SIMULATION_LIFECYCLE outbox emission.
type RegistryService struct {
	store          RegistryStore
	refData        *refdata.LoadedDatasets
	notifier       OutboxNotifier
	serviceVersion string
}

// NewRegistryService constructs a [RegistryService] backed by store, verified
// read-only SQLite reference datasets (optional for unit tests), optional
// outbox relay notifier, and embedded serviceVersion.
func NewRegistryService(
	store RegistryStore,
	datasets *refdata.LoadedDatasets,
	notifier OutboxNotifier,
	serviceVersion string,
) (*RegistryService, error) {
	if store == nil {
		return nil, fmt.Errorf("%w: registry store must not be nil", domain.ErrInvalidArgument)
	}
	ver := strings.TrimSpace(serviceVersion)
	if ver == "" {
		ver = "0.1.0-dev"
	}
	return &RegistryService{
		store:          store,
		refData:        datasets,
		notifier:       notifier,
		serviceVersion: ver,
	}, nil
}

// ServiceVersion returns the embedded character-registry SemVer string.
func (s *RegistryService) ServiceVersion() string {
	return s.serviceVersion
}

// GetCharacterStateAtSimTick reconstructs canonical character state at
// p.AtSim, enforcing RBAC exclusions (SYSTEM_ADMIN single-role exclusivity and
// SCIENTIST zero individual-character sheet access), §2.8.3 reappearance
// pregnancy precedence, zero future-tick leakage, and REALISTIC_FOG masking.
func (s *RegistryService) GetCharacterStateAtSimTick(
	ctx context.Context,
	p GetCharacterStateParams,
) (domain.CharacterStateSnapshot, error) {
	if s == nil || s.store == nil {
		return domain.CharacterStateSnapshot{}, fmt.Errorf("%w: registry service is not initialized", domain.ErrFailedPrecondition)
	}
	if p.Actor != nil {
		switch p.Actor.Role {
		case domain.RoleSystemAdmin:
			return domain.CharacterStateSnapshot{}, fmt.Errorf("%w: SYSTEM_ADMIN cannot access character sheets (single-role exclusivity)", domain.ErrPermissionDenied)
		case domain.RoleScientist:
			return domain.CharacterStateSnapshot{}, fmt.Errorf("%w: SCIENTIST role is restricted to non-PII aggregate statistics only (ADR-0015)", domain.ErrPermissionDenied)
		}
	}
	if p.CharacterID.IsNil() {
		return domain.CharacterStateSnapshot{}, fmt.Errorf("%w: character_id must not be nil", domain.ErrInvalidArgument)
	}
	if p.AtSim.IsZero() {
		return domain.CharacterStateSnapshot{}, fmt.Errorf("%w: at_sim must be set", domain.ErrInvalidArgument)
	}

	var desireVer, mammaryVer string
	if s.refData != nil {
		desireVer = s.refData.DesireVersion
		mammaryVer = s.refData.MammaryVersion
	}

	discovery := p.DiscoveryMode
	if discovery == "" {
		discovery = domain.DiscoveryModeRealisticFog
	}

	input, err := s.store.LoadCharacterStateInput(ctx, repository.LoadStateParams{
		CharacterID:         p.CharacterID,
		AtSim:               p.AtSim,
		GroupID:             p.GroupID,
		DiscoveryMode:       discovery,
		IncludeGenomeDigest: p.IncludeGenomeDigest,
		DesireCurveVersion:  desireVer,
		MammaryCurveVersion: mammaryVer,
	})
	if err != nil {
		return domain.CharacterStateSnapshot{}, err
	}

	snap, err := domain.ReconstructStateAtSimTick(input)
	if err != nil {
		return domain.CharacterStateSnapshot{}, err
	}

	if snap.BreastProfile != nil && s.refData != nil {
		snap.BreastProfile.DesireComfortFactor = float32(s.refData.ComfortFactorForAcheScore(snap.BreastProfile.BreastAcheScore))
	}
	return snap, nil
}

// AppendAttributeHistory atomically appends an immutable attribute transition
// to character_registry.character_attribute_history and queues an encrypted
// CharacterHistoryAppendedEvent onto SIMULATION_LIFECYCLE.
func (s *RegistryService) AppendAttributeHistory(
	ctx context.Context,
	cmd AppendHistoryCommand,
) (domain.AttributeHistoryEntry, error) {
	if s == nil || s.store == nil {
		return domain.AttributeHistoryEntry{}, fmt.Errorf("%w: registry service is not initialized", domain.ErrFailedPrecondition)
	}
	if cmd.Actor != nil {
		switch cmd.Actor.Role {
		case domain.RoleSystemAdmin:
			return domain.AttributeHistoryEntry{}, fmt.Errorf("%w: SYSTEM_ADMIN cannot mutate character history", domain.ErrPermissionDenied)
		case domain.RoleScientist:
			return domain.AttributeHistoryEntry{}, fmt.Errorf("%w: SCIENTIST role is strictly read-only", domain.ErrPermissionDenied)
		}
	}

	entry, err := s.store.AppendAttributeHistory(ctx, repository.AppendHistoryParams{
		CharacterID:                  cmd.CharacterID,
		SourceGroupID:                cmd.SourceGroupID,
		PregnancyID:                  cmd.PregnancyID,
		EffectiveAtSim:               cmd.EffectiveAtSim,
		AttributeDomain:              cmd.AttributeDomain,
		AttributeKey:                 cmd.AttributeKey,
		PreviousValueJSON:            cmd.PreviousValueJSON,
		NewValueJSON:                 cmd.NewValueJSON,
		ChangeSource:                 cmd.ChangeSource,
		IsReappearancePregnancyWrite: cmd.IsReappearancePregnancyWrite,
		ServiceVersion:               s.serviceVersion,
		OutboxBuilder: func(e domain.AttributeHistoryEntry) (*domain.OutboxEvent, error) {
			return buildHistoryAppendedOutboxEvent(ctx, e, cmd.CorrelationID, s.serviceVersion)
		},
	})
	if err != nil {
		return domain.AttributeHistoryEntry{}, err
	}

	if s.notifier != nil {
		s.notifier.Notify()
	}
	return entry, nil
}
