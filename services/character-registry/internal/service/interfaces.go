// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"time"

	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/refdata"
	"github.com/ladrost/princesspink/services/character-registry/internal/repository"
)

// RegistryStore defines the consumer-side PostgreSQL repository contract
// required by [RegistryService].
type RegistryStore interface {
	LoadCharacterStateInput(ctx context.Context, p repository.LoadStateParams) (domain.StateReconstructionInput, error)
	AppendAttributeHistory(ctx context.Context, p repository.AppendHistoryParams) (domain.AttributeHistoryEntry, error)
	LoadAndVerifyEraAlive(ctx context.Context, groupID, ownerUserID, charID uuid.UUID, refDate domain.SimDate) (domain.EligibilityVerdict, error)
	LoadAndVerifyUnownedNPC(ctx context.Context, groupID, charID uuid.UUID, refDate domain.SimDate, claimantUserID *uuid.UUID, allowSameGroupGMNPC bool, minPlayableAge int) (domain.EligibilityVerdict, error)
	ListOwnedCharacters(ctx context.Context, ownerUserID uuid.UUID, refDate *domain.SimDate, targetGroupID *uuid.UUID, onlyEraEligible bool, cursor string, pageSize int) ([]domain.PlayerCharacterListItem, string, bool, error)
	ValidateFemaleWindowLocked(ctx context.Context, p repository.ValidateFemaleWindowParams) (domain.ValidateFemaleWindowResult, error)
	ValidateSimulationPairLocked(ctx context.Context, p repository.ValidatePairParams, ds *refdata.LoadedDatasets) (domain.ValidateSimulationPairResult, error)
	LoadDesireEvaluationPair(ctx context.Context, p repository.LoadStateParams, partnerID *uuid.UUID) (repository.DesirePairInputs, error)
	ApplyWeightAdjustment(ctx context.Context, p repository.ApplyWeightParams) (repository.ApplyWeightResult, error)
	ApplyHealthAdjustment(ctx context.Context, p repository.ApplyHealthParams) (repository.ApplyHealthResult, error)
	ToggleMedicalDrug(ctx context.Context, p repository.ToggleDrugParams) (repository.ToggleDrugResult, error)
	ClaimUnownedNPC(ctx context.Context, p repository.ClaimNPCParams) (repository.ClaimNPCResult, error)
	ResolveOwnershipAgreement(ctx context.Context, p repository.ResolveAgreementParams) (repository.ResolveAgreementResult, error)
	ListOwnershipAgreements(ctx context.Context, userID uuid.UUID, statusFilter *domain.OwnershipAgreementStatus, cursor string, pageSize int) ([]domain.OwnershipAgreement, string, bool, error)
	CollectUserDataExport(ctx context.Context, userID uuid.UUID, now time.Time) (domain.UserDataExport, error)
	ApplyUserErasure(ctx context.Context, userID uuid.UUID, now time.Time, cancelEventBuilder func(ref repository.CancelledTransferRef) (*domain.OutboxEvent, error)) (domain.ErasureResult, error)
}

// OutboxNotifier signals the outbox relay to wake immediately after an atomic
// transaction commits new outbox_events rows.
type OutboxNotifier interface {
	Notify()
}

// Clock abstracts UTC wall-clock lookup for deterministic unit testing.
type Clock interface {
	Now() time.Time
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now().UTC() }

// AuthorizationDecision summarizes a synchronous verdict from user-admin's
// AuthorizationService.
type AuthorizationDecision struct {
	Allowed             bool
	DenialCode          string
	ResolvedRole        domain.Role
	ResolvedGroupStatus string
}

// Authorizer synchronously verifies actor session status, RBAC role
// exclusivity, MFA, Group membership, and Concept §2.10 simulation authority
// against user-admin.
type Authorizer interface {
	AuthorizeAction(ctx context.Context, actor domain.Actor, action useradminv1.AuthorizationAction, groupID *uuid.UUID, targetResourceID *uuid.UUID, requireMFA bool) (AuthorizationDecision, error)
	AuthorizeSimulationStart(ctx context.Context, actor domain.Actor, scope domain.SimulationScope, groupID *uuid.UUID, maleCharID, femaleCharID uuid.UUID) (AuthorizationDecision, error)
}

// GroupSimulationPolicy aggregates character-registry-relevant sub-configs
// parsed from GROUP.simulation_config.
type GroupSimulationPolicy struct {
	Weight            domain.WeightAdjustmentConfig
	Health            domain.HealthAdjustmentConfig
	NPCOwnershipClaim domain.NPCOwnershipClaimConfig
}

func defaultGroupSimulationPolicy() GroupSimulationPolicy {
	return GroupSimulationPolicy{
		Weight:            domain.DefaultWeightAdjustmentConfig(),
		Health:            domain.DefaultHealthAdjustmentConfig(),
		NPCOwnershipClaim: domain.DefaultNPCOwnershipClaimConfig(),
	}
}

// GroupPolicyClient fetches authoritative GROUP.simulation_config guardrails
// from user-admin.
type GroupPolicyClient interface {
	GetGroupSimulationPolicy(ctx context.Context, actor domain.Actor, groupID uuid.UUID) (GroupSimulationPolicy, error)
}

// GdprAckClient submits GDPR Art. 19 downstream recipient acknowledgments to
// user-admin.GdprService.RecordRecipientErasureAck (ADR-0025).
type GdprAckClient interface {
	RecordErasureAck(ctx context.Context, requestID, userID uuid.UUID, serviceVersion string, correlationID uuid.CorrelationID) error
}

// Option configures optional dependencies on [RegistryService] while
// preserving backwards compatibility for existing unit/integration constructors.
type Option func(*RegistryService)

// WithAuthorizer wires a synchronous [Authorizer].
func WithAuthorizer(a Authorizer) Option {
	return func(s *RegistryService) {
		if a != nil {
			s.authz = a
		}
	}
}

// WithGroupPolicyClient wires a [GroupPolicyClient] fetching Group guardrails.
func WithGroupPolicyClient(c GroupPolicyClient) Option {
	return func(s *RegistryService) {
		if c != nil {
			s.groupPolicy = c
		}
	}
}

// WithRequireGMMFA sets whether GAME_MASTER mutations enforce MFA verification.
func WithRequireGMMFA(require bool) Option {
	return func(s *RegistryService) {
		s.requireGMMFA = require
	}
}

func withClock(c Clock) Option {
	return func(s *RegistryService) {
		if c != nil {
			s.clock = c
		}
	}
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

// VerifyEraAliveCommand captures inputs for [RegistryService.VerifyEraAliveOwnedCharacter].
type VerifyEraAliveCommand struct {
	GroupID          uuid.UUID
	OwnerUserID      uuid.UUID
	CharacterID      uuid.UUID
	ReferenceSimDate domain.SimDate
	CorrelationID    uuid.CorrelationID
}

// VerifyUnownedNPCCommand captures inputs for [RegistryService.VerifyUnownedNpcEligible].
type VerifyUnownedNPCCommand struct {
	GroupID             uuid.UUID
	CharacterID         uuid.UUID
	ReferenceSimDate    domain.SimDate
	ClaimantUserID      *uuid.UUID
	AllowSameGroupGMNPC bool
	CorrelationID       uuid.CorrelationID
}

// ListPlayerCharactersQuery captures inputs for [RegistryService.ListPlayerCharacters].
type ListPlayerCharactersQuery struct {
	Actor            domain.Actor
	ReferenceSimDate *domain.SimDate
	TargetGroupID    *uuid.UUID
	OnlyEraEligible  bool
	Cursor           string
	PageSize         int
}

// ListPlayerCharactersResult packages paginated owned character items.
type ListPlayerCharactersResult struct {
	Items      []domain.PlayerCharacterListItem
	NextCursor string
	HasMore    bool
}

// ValidateFemaleWindowCommand captures inputs for [RegistryService.ValidateFemaleBiologicalWindow].
type ValidateFemaleWindowCommand struct {
	MotherID                uuid.UUID
	GroupID                 *uuid.UUID
	CandidateConceptionSim  time.Time
	ProjectedBirthDate      domain.SimDate
	ProjectedRecoveryEndSim time.Time
	CorrelationID           uuid.CorrelationID
}

// ValidateSimulationPairCommand captures inputs for [RegistryService.ValidateSimulationPairAndTimelines].
type ValidateSimulationPairCommand struct {
	Actor             domain.Actor
	Scope             domain.SimulationScope
	GroupID           *uuid.UUID
	MaleCharacterID   uuid.UUID
	FemaleCharacterID uuid.UUID
	SimulatedAtSim    time.Time
	Protection        domain.EncounterProtection
	IsGMRoleplayEvent bool
}

// EvaluateDesireStateQuery captures inputs for [RegistryService.EvaluateDesireState].
type EvaluateDesireStateQuery struct {
	Actor              *domain.Actor
	CharacterID        uuid.UUID
	AtSim              time.Time
	GroupID            *uuid.UUID
	PartnerCharacterID *uuid.UUID
	DiscoveryMode      domain.DiscoveryMode
	CorrelationID      uuid.CorrelationID
}

// ApplyWeightCommand captures inputs for [RegistryService.ApplyWeightAdjustment].
type ApplyWeightCommand struct {
	Actor       domain.Actor
	GroupID     uuid.UUID
	CharacterID uuid.UUID
	NewWeightKG float32
	Reason      string
	AtSim       time.Time
}

// ApplyHealthCommand captures inputs for [RegistryService.ApplyHealthAdjustment].
type ApplyHealthCommand struct {
	Actor         domain.Actor
	GroupID       uuid.UUID
	CharacterID   uuid.UUID
	IndicatorCode domain.HealthIndicatorCode
	NewValue      string
	Reason        string
	AtSim         time.Time
}

// ToggleDrugCommand captures inputs for [RegistryService.ToggleMedicalDrug].
type ToggleDrugCommand struct {
	Actor       domain.Actor
	GroupID     *uuid.UUID
	CharacterID uuid.UUID
	DrugCode    domain.MedicalDrugCode
	Active      bool
	AtSim       time.Time
}

// ClaimNPCCommand captures inputs for [RegistryService.ClaimUnownedNpc].
type ClaimNPCCommand struct {
	Actor               domain.Actor
	TargetGroupID       uuid.UUID
	CharacterID         uuid.UUID
	ReferenceSimDate    domain.SimDate
	AllowSameGroupGMNPC bool
	RequiresGMApproval  bool
	ApprovedByGMID      *uuid.UUID
}

// ResolveAgreementCommand captures inputs for [RegistryService.ResolveOwnershipAgreement].
type ResolveAgreementCommand struct {
	Actor               domain.Actor
	AgreementID         uuid.UUID
	Accept              bool
	ProposedOwnerUserID *uuid.UUID
}

// ListAgreementsQuery captures inputs for [RegistryService.ListOwnershipAgreements].
type ListAgreementsQuery struct {
	Actor        domain.Actor
	StatusFilter *domain.OwnershipAgreementStatus
	Cursor       string
	PageSize     int
}

// ListAgreementsResult packages paginated OwnershipAgreement items.
type ListAgreementsResult struct {
	Agreements []domain.OwnershipAgreement
	NextCursor string
	HasMore    bool
}

// CollectExportCommand captures inputs for [RegistryService.CollectUserDataExport].
type CollectExportCommand struct {
	UserID        uuid.UUID
	Role          domain.Role
	CorrelationID uuid.CorrelationID
}

// CollectExportResult returns the canonical bounded-context JSON export slice.
type CollectExportResult struct {
	ContextName string
	PayloadJSON []byte
	HasData     bool
}
