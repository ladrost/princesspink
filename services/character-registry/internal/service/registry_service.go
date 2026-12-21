// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/refdata"
	"github.com/ladrost/princesspink/services/character-registry/internal/repository"
)

// RegistryService coordinates canonical character point-in-time reconstruction,
// Phase 2 biological window & simulation pair validators, lazy Desire Points +
// breast visual affinity evaluation, LIVE_PRIMARY adjustments, NPC/custody
// ownership workflows, GDPR Art. 15/20 exports, and transactional
// SIMULATION_LIFECYCLE outbox emission.
type RegistryService struct {
	store               RegistryStore
	refData             *refdata.LoadedDatasets
	notifier            OutboxNotifier
	authz               Authorizer
	groupPolicy         GroupPolicyClient
	groupSeat           GroupSeatClient
	chatBlocks          ChatBlockChecker
	clock               Clock
	maxPendingRequests  int
	postDeclineCooldown time.Duration
	serviceVersion      string
	groupSeatExplicit   bool
	requireGMMFA        bool
}

// NewRegistryService constructs a [RegistryService] backed by store, verified
// read-only SQLite reference datasets (optional for baseline unit tests),
// optional outbox relay notifier, embedded serviceVersion, and optional [Option]s.
func NewRegistryService(
	store RegistryStore,
	datasets *refdata.LoadedDatasets,
	notifier OutboxNotifier,
	serviceVersion string,
	opts ...Option,
) (*RegistryService, error) {
	if store == nil {
		return nil, fmt.Errorf("%w: registry store must not be nil", domain.ErrInvalidArgument)
	}
	ver := strings.TrimSpace(serviceVersion)
	if ver == "" {
		ver = "0.1.0-dev"
	}
	svc := &RegistryService{
		store:              store,
		refData:            datasets,
		notifier:           notifier,
		authz:              localRBACAuthorizer{},
		groupPolicy:        DefaultGroupPolicyClient{},
		groupSeat:          localNoopGroupSeatClient{},
		chatBlocks:         localAllowChatBlockChecker{},
		maxPendingRequests: 25,
		clock:              systemClock{},
		serviceVersion:     ver,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	return svc, nil
}

// ServiceVersion returns the embedded character-registry SemVer string.
func (s *RegistryService) ServiceVersion() string {
	return s.serviceVersion
}

// GetCharacterStateAtSimTick reconstructs canonical character state at
// p.AtSim, enforcing RBAC exclusions (SYSTEM_ADMIN single-role exclusivity and
// SCIENTIST zero individual-character sheet access), §2.8.3 reappearance
// pregnancy precedence, zero future-tick leakage, lazy Desire Points recovery
// when SQLite curves are loaded, and REALISTIC_FOG masking.
func (s *RegistryService) GetCharacterStateAtSimTick(
	ctx context.Context,
	p GetCharacterStateParams,
) (domain.CharacterStateSnapshot, error) {
	if err := s.ensureReady(); err != nil {
		return domain.CharacterStateSnapshot{}, err
	}
	if p.Actor != nil {
		if err := ensureGameplayRole(p.Actor.Role); err != nil {
			return domain.CharacterStateSnapshot{}, err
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
	if s.refData != nil && len(s.refData.BaseDPCurves) > 0 {
		desireRes, dErr := domain.EvaluateDesireState(snap, input, nil, s.refData)
		if dErr != nil {
			return domain.CharacterStateSnapshot{}, dErr
		}
		snap.Desire = &desireRes.Snapshot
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
	if err := s.ensureReady(); err != nil {
		return domain.AttributeHistoryEntry{}, err
	}
	if cmd.Actor != nil {
		if err := ensureGameplayRole(cmd.Actor.Role); err != nil {
			return domain.AttributeHistoryEntry{}, err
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

	s.notifyOutbox()
	return entry, nil
}

func (s *RegistryService) ensureReady() error {
	if s == nil || s.store == nil {
		return fmt.Errorf("%w: registry service is not initialized", domain.ErrFailedPrecondition)
	}
	return nil
}

func (s *RegistryService) notifyOutbox() {
	if s.notifier != nil {
		s.notifier.Notify()
	}
}

func ensureGameplayRole(role domain.Role) error {
	switch role {
	case domain.RolePlayer, domain.RoleGameMaster:
		return nil
	case domain.RoleSystemAdmin:
		return fmt.Errorf("%w: SYSTEM_ADMIN is barred from gameplay and character access (single-role exclusivity)", domain.ErrPermissionDenied)
	case domain.RoleScientist:
		return fmt.Errorf("%w: SCIENTIST role is strictly read-only aggregate statistics only (ADR-0015)", domain.ErrPermissionDenied)
	default:
		return fmt.Errorf("%w: caller role %q is not authorized for character operations", domain.ErrPermissionDenied, role)
	}
}
