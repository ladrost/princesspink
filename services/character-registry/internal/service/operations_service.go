// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	useradminv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/useradmin/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/repository"
)

const minNPCPlayableAdultAge = 18

// VerifyEraAliveOwnedCharacter synchronously confirms a Player-owned character
// is alive at ReferenceSimDate and playable inside GroupID for user-admin.
func (s *RegistryService) VerifyEraAliveOwnedCharacter(
	ctx context.Context,
	cmd VerifyEraAliveCommand,
) (domain.EligibilityVerdict, error) {
	if err := s.ensureReady(); err != nil {
		return domain.EligibilityVerdict{}, err
	}
	if cmd.GroupID.IsNil() || cmd.OwnerUserID.IsNil() || cmd.CharacterID.IsNil() {
		return domain.EligibilityVerdict{}, fmt.Errorf("%w: group_id, owner_user_id, and character_id are required", domain.ErrInvalidArgument)
	}
	return s.store.LoadAndVerifyEraAlive(ctx, cmd.GroupID, cmd.OwnerUserID, cmd.CharacterID, cmd.ReferenceSimDate)
}

// VerifyUnownedNpcEligible synchronously confirms an unowned NPC is alive at
// ReferenceSimDate for GM activation or Player NPC_OWNERSHIP_CLAIM.
func (s *RegistryService) VerifyUnownedNpcEligible(
	ctx context.Context,
	cmd VerifyUnownedNPCCommand,
) (domain.EligibilityVerdict, error) {
	if err := s.ensureReady(); err != nil {
		return domain.EligibilityVerdict{}, err
	}
	if cmd.GroupID.IsNil() || cmd.CharacterID.IsNil() {
		return domain.EligibilityVerdict{}, fmt.Errorf("%w: group_id and character_id are required", domain.ErrInvalidArgument)
	}
	return s.store.LoadAndVerifyUnownedNPC(
		ctx,
		cmd.GroupID,
		cmd.CharacterID,
		cmd.ReferenceSimDate,
		cmd.ClaimantUserID,
		cmd.AllowSameGroupGMNPC,
		minNPCPlayableAdultAge,
	)
}

// ListPlayerCharacters lists cursor-paginated characters owned by the caller
// with optional era-liveness computation for Group selection.
func (s *RegistryService) ListPlayerCharacters(
	ctx context.Context,
	q ListPlayerCharactersQuery,
) (ListPlayerCharactersResult, error) {
	if err := s.ensureReady(); err != nil {
		return ListPlayerCharactersResult{}, err
	}
	if err := s.authorizeGameplayAction(ctx, q.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SHEET_READ_CHARACTER, nil, nil, false); err != nil {
		return ListPlayerCharactersResult{}, err
	}

	items, nextCursor, hasMore, err := s.store.ListOwnedCharacters(
		ctx, q.Actor.UserID, q.ReferenceSimDate, q.TargetGroupID, q.OnlyEraEligible, q.Cursor, q.PageSize,
	)
	if err != nil {
		return ListPlayerCharactersResult{}, err
	}
	return ListPlayerCharactersResult{
		Items:      items,
		NextCursor: nextCursor,
		HasMore:    hasMore,
	}, nil
}

// ValidateFemaleBiologicalWindow enforces all six Concept §2.8.3 maternal
// biological, timeline, and Egg-Reserve gates under FOR UPDATE locking.
func (s *RegistryService) ValidateFemaleBiologicalWindow(
	ctx context.Context,
	cmd ValidateFemaleWindowCommand,
) (domain.ValidateFemaleWindowResult, error) {
	if err := s.ensureReady(); err != nil {
		return domain.ValidateFemaleWindowResult{}, err
	}
	if cmd.MotherID.IsNil() {
		return domain.ValidateFemaleWindowResult{}, fmt.Errorf("%w: mother_id is required", domain.ErrInvalidArgument)
	}
	if cmd.CandidateConceptionSim.IsZero() || cmd.ProjectedRecoveryEndSim.IsZero() {
		return domain.ValidateFemaleWindowResult{}, fmt.Errorf("%w: candidate_conception_sim and projected_recovery_end_sim are required", domain.ErrInvalidArgument)
	}
	if !cmd.ProjectedRecoveryEndSim.After(cmd.CandidateConceptionSim) {
		return domain.ValidateFemaleWindowResult{}, fmt.Errorf("%w: projected_recovery_end_sim must follow candidate_conception_sim", domain.ErrInvalidArgument)
	}

	var desireVer, mammaryVer string
	if s.refData != nil {
		desireVer = s.refData.DesireVersion
		mammaryVer = s.refData.MammaryVersion
	}

	return s.store.ValidateFemaleWindowLocked(ctx, repository.ValidateFemaleWindowParams{
		MotherID:                cmd.MotherID,
		GroupID:                 cmd.GroupID,
		CandidateConceptionSim:  cmd.CandidateConceptionSim,
		ProjectedBirthDate:      cmd.ProjectedBirthDate,
		ProjectedRecoveryEndSim: cmd.ProjectedRecoveryEndSim,
		DesireCurveVersion:      desireVer,
		MammaryCurveVersion:     mammaryVer,
	})
}

// ValidateSimulationPairAndTimelines authorizes Concept §2.10 pair initiation
// synchronously via user-admin and locks strictly 1 MALE + 1 FEMALE character
// in canonical UUID order via SELECT ... FOR UPDATE to verify Rules 1–4,
// timelines, fertility, lazy DP/refractory readiness, and breast affinity.
func (s *RegistryService) ValidateSimulationPairAndTimelines(
	ctx context.Context,
	cmd ValidateSimulationPairCommand,
) (domain.ValidateSimulationPairResult, error) {
	if err := s.ensureReady(); err != nil {
		return domain.ValidateSimulationPairResult{}, err
	}
	if cmd.Actor.UserID.IsNil() {
		return domain.ValidateSimulationPairResult{}, fmt.Errorf("%w: actor user_id is required", domain.ErrUnauthenticated)
	}
	if !cmd.Scope.Valid() {
		return domain.ValidateSimulationPairResult{}, fmt.Errorf("%w: scope must be GROUP or PLAYER_STANDALONE", domain.ErrInvalidArgument)
	}
	if cmd.MaleCharacterID.IsNil() || cmd.FemaleCharacterID.IsNil() {
		return domain.ValidateSimulationPairResult{}, fmt.Errorf("%w: male_character_id and female_character_id are required", domain.ErrInvalidArgument)
	}
	if cmd.MaleCharacterID == cmd.FemaleCharacterID {
		return domain.ValidateSimulationPairResult{}, fmt.Errorf("%w: male_character_id and female_character_id must differ", domain.ErrInvalidArgument)
	}
	if cmd.SimulatedAtSim.IsZero() {
		return domain.ValidateSimulationPairResult{}, fmt.Errorf("%w: simulated_at_sim is required", domain.ErrInvalidArgument)
	}

	if err := ensureGameplayRole(cmd.Actor.Role); err != nil {
		return domain.ValidateSimulationPairResult{}, err
	}
	if cmd.Scope == domain.SimulationScopeGroup {
		if cmd.Actor.Role != domain.RoleGameMaster {
			return domain.ValidateSimulationPairResult{}, fmt.Errorf("%w: only the managing GAME_MASTER may start Group simulations", domain.ErrPermissionDenied)
		}
		if cmd.GroupID == nil || cmd.GroupID.IsNil() {
			return domain.ValidateSimulationPairResult{}, fmt.Errorf("%w: group_id is required for GROUP scope", domain.ErrInvalidArgument)
		}
	} else {
		if cmd.GroupID != nil {
			return domain.ValidateSimulationPairResult{}, fmt.Errorf("%w: group_id must be omitted for PLAYER_STANDALONE scope", domain.ErrInvalidArgument)
		}
		if cmd.IsGMRoleplayEvent {
			return domain.ValidateSimulationPairResult{}, fmt.Errorf("%w: GM role-play elements are forbidden in PLAYER_STANDALONE simulations", domain.ErrPermissionDenied)
		}
	}

	dec, authErr := s.authz.AuthorizeSimulationStart(ctx, cmd.Actor, cmd.Scope, cmd.GroupID, cmd.MaleCharacterID, cmd.FemaleCharacterID)
	if authErr != nil {
		return domain.ValidateSimulationPairResult{}, authErr
	}
	if !dec.Allowed {
		return domain.ValidateSimulationPairResult{}, fmt.Errorf("%w: simulation initiation denied (%s)", domain.ErrPermissionDenied, dec.DenialCode)
	}

	var desireVer, mammaryVer string
	if s.refData != nil {
		desireVer = s.refData.DesireVersion
		mammaryVer = s.refData.MammaryVersion
	}

	return s.store.ValidateSimulationPairLocked(ctx, repository.ValidatePairParams{
		Actor:               cmd.Actor,
		Scope:               cmd.Scope,
		GroupID:             cmd.GroupID,
		MaleCharacterID:     cmd.MaleCharacterID,
		FemaleCharacterID:   cmd.FemaleCharacterID,
		SimulatedAtSim:      cmd.SimulatedAtSim,
		Protection:          cmd.Protection,
		IsGMRoleplayEvent:   cmd.IsGMRoleplayEvent,
		DesireCurveVersion:  desireVer,
		MammaryCurveVersion: mammaryVer,
	}, s.refData)
}

// EvaluateDesireState executes the single authoritative lazy Desire Points
// recovery and dual-age adult male partner visual affinity evaluator (ADR-0020,
// ADR-0021).
func (s *RegistryService) EvaluateDesireState(
	ctx context.Context,
	q EvaluateDesireStateQuery,
) (domain.DesireEvaluationResult, error) {
	if err := s.ensureReady(); err != nil {
		return domain.DesireEvaluationResult{}, err
	}
	if q.Actor != nil {
		if err := ensureGameplayRole(q.Actor.Role); err != nil {
			return domain.DesireEvaluationResult{}, err
		}
	}
	if q.CharacterID.IsNil() || q.AtSim.IsZero() {
		return domain.DesireEvaluationResult{}, fmt.Errorf("%w: character_id and at_sim are required", domain.ErrInvalidArgument)
	}
	if s.refData == nil || len(s.refData.BaseDPCurves) == 0 {
		return domain.DesireEvaluationResult{}, fmt.Errorf("%w: verified reference SQLite datasets must be loaded", domain.ErrFailedPrecondition)
	}

	discovery := q.DiscoveryMode
	if discovery == "" {
		discovery = domain.DiscoveryModeRealisticFog
	}

	pairIn, err := s.store.LoadDesireEvaluationPair(ctx, repository.LoadStateParams{
		CharacterID:         q.CharacterID,
		AtSim:               q.AtSim,
		GroupID:             q.GroupID,
		DiscoveryMode:       discovery,
		DesireCurveVersion:  s.refData.DesireVersion,
		MammaryCurveVersion: s.refData.MammaryVersion,
	}, q.PartnerCharacterID)
	if err != nil {
		return domain.DesireEvaluationResult{}, err
	}

	charSnap, err := domain.ReconstructStateAtSimTick(pairIn.Character)
	if err != nil {
		return domain.DesireEvaluationResult{}, err
	}

	var partnerSnap *domain.CharacterStateSnapshot
	if pairIn.Partner != nil {
		ps, pErr := domain.ReconstructStateAtSimTick(*pairIn.Partner)
		if pErr != nil {
			return domain.DesireEvaluationResult{}, pErr
		}
		partnerSnap = &ps
	}

	return domain.EvaluateDesireState(charSnap, pairIn.Character, partnerSnap, s.refData)
}

// ApplyWeightAdjustment enforces GM-only authority, safe rationale, and Group
// weight bounds strictly during LIVE_PRIMARY play.
func (s *RegistryService) ApplyWeightAdjustment(
	ctx context.Context,
	cmd ApplyWeightCommand,
) (repository.ApplyWeightResult, error) {
	if err := s.ensureReady(); err != nil {
		return repository.ApplyWeightResult{}, err
	}
	if cmd.GroupID.IsNil() || cmd.CharacterID.IsNil() || cmd.AtSim.IsZero() {
		return repository.ApplyWeightResult{}, fmt.Errorf("%w: group_id, character_id, and at_sim are required", domain.ErrInvalidArgument)
	}
	if cmd.Actor.Role != domain.RoleGameMaster {
		return repository.ApplyWeightResult{}, fmt.Errorf("%w: only managing GAME_MASTER may adjust weight_kg", domain.ErrPermissionDenied)
	}
	reason, err := domain.ValidateSafeRationale("reason", cmd.Reason, domain.MaxAdjustmentReasonRunes, true)
	if err != nil {
		return repository.ApplyWeightResult{}, err
	}

	if authErr := s.authorizeGameplayAction(ctx, cmd.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_GM_CAMPAIGN_MANAGE, &cmd.GroupID, &cmd.CharacterID, s.requireGMMFA); authErr != nil {
		return repository.ApplyWeightResult{}, authErr
	}
	policy, err := s.groupPolicy.GetGroupSimulationPolicy(ctx, cmd.Actor, cmd.GroupID)
	if err != nil {
		return repository.ApplyWeightResult{}, err
	}

	res, err := s.store.ApplyWeightAdjustment(ctx, repository.ApplyWeightParams{
		Actor:          cmd.Actor,
		GroupID:        cmd.GroupID,
		CharacterID:    cmd.CharacterID,
		NewWeightKG:    cmd.NewWeightKG,
		Reason:         reason,
		AtSim:          cmd.AtSim,
		Policy:         policy.Weight,
		ServiceVersion: s.serviceVersion,
		HistoryEventBuilder: func(entry domain.AttributeHistoryEntry) (*domain.OutboxEvent, error) {
			return buildHistoryAppendedOutboxEvent(ctx, entry, cmd.Actor.CorrelationID, s.serviceVersion)
		},
		WeightEventBuilder: func(groupID, charID uuid.UUID, newWeightKG float32, atSim time.Time) (*domain.OutboxEvent, error) {
			return buildWeightUpdatedOutboxEvent(ctx, groupID, charID, newWeightKG, atSim, cmd.Actor.CorrelationID, s.serviceVersion)
		},
	})
	if err != nil {
		return repository.ApplyWeightResult{}, err
	}

	s.notifyOutbox()
	return res, nil
}

// ApplyHealthAdjustment enforces Player lifestyle / GM health adjustment rules
// strictly during LIVE_PRIMARY play.
func (s *RegistryService) ApplyHealthAdjustment(
	ctx context.Context,
	cmd ApplyHealthCommand,
) (repository.ApplyHealthResult, error) {
	if err := s.ensureReady(); err != nil {
		return repository.ApplyHealthResult{}, err
	}
	if cmd.GroupID.IsNil() || cmd.CharacterID.IsNil() || cmd.AtSim.IsZero() {
		return repository.ApplyHealthResult{}, fmt.Errorf("%w: group_id, character_id, and at_sim are required", domain.ErrInvalidArgument)
	}
	if cmd.IndicatorCode == domain.HealthIndicatorVaginismus && cmd.Actor.Role != domain.RoleGameMaster {
		return repository.ApplyHealthResult{}, fmt.Errorf("%w: only managing GAME_MASTER may adjust vaginismus", domain.ErrPermissionDenied)
	}
	reason, err := domain.ValidateSafeRationale("reason", cmd.Reason, domain.MaxAdjustmentReasonRunes, true)
	if err != nil {
		return repository.ApplyHealthResult{}, err
	}

	if authErr := s.authorizeGameplayAction(ctx, cmd.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SHEET_MUTATE, &cmd.GroupID, &cmd.CharacterID, false); authErr != nil {
		return repository.ApplyHealthResult{}, authErr
	}
	policy, err := s.groupPolicy.GetGroupSimulationPolicy(ctx, cmd.Actor, cmd.GroupID)
	if err != nil {
		return repository.ApplyHealthResult{}, err
	}

	res, err := s.store.ApplyHealthAdjustment(ctx, repository.ApplyHealthParams{
		Actor:          cmd.Actor,
		GroupID:        cmd.GroupID,
		CharacterID:    cmd.CharacterID,
		IndicatorCode:  cmd.IndicatorCode,
		NewValue:       cmd.NewValue,
		Reason:         reason,
		AtSim:          cmd.AtSim,
		Policy:         policy.Health,
		ServiceVersion: s.serviceVersion,
		HistoryEventBuilder: func(entry domain.AttributeHistoryEntry) (*domain.OutboxEvent, error) {
			return buildHistoryAppendedOutboxEvent(ctx, entry, cmd.Actor.CorrelationID, s.serviceVersion)
		},
		HealthEventBuilder: func(groupID, charID uuid.UUID, code domain.HealthIndicatorCode, atSim time.Time) (*domain.OutboxEvent, error) {
			return buildHealthUpdatedOutboxEvent(ctx, groupID, charID, code, cmd.Actor.Role, atSim, cmd.Actor.CorrelationID, s.serviceVersion)
		},
	})
	if err != nil {
		return repository.ApplyHealthResult{}, err
	}

	s.notifyOutbox()
	return res, nil
}

// ToggleMedicalDrug toggles gender-eligible VIAGRA or CONTRACEPTION_PILL
// strictly during LIVE_PRIMARY play.
func (s *RegistryService) ToggleMedicalDrug(
	ctx context.Context,
	cmd ToggleDrugCommand,
) (repository.ToggleDrugResult, error) {
	if err := s.ensureReady(); err != nil {
		return repository.ToggleDrugResult{}, err
	}
	if cmd.CharacterID.IsNil() || cmd.AtSim.IsZero() {
		return repository.ToggleDrugResult{}, fmt.Errorf("%w: character_id and at_sim are required", domain.ErrInvalidArgument)
	}
	if cmd.DrugCode != domain.MedicalDrugViagra && cmd.DrugCode != domain.MedicalDrugContraceptionPill {
		return repository.ToggleDrugResult{}, fmt.Errorf("%w: unsupported medical drug code %q", domain.ErrInvalidArgument, cmd.DrugCode)
	}

	if err := s.authorizeGameplayAction(ctx, cmd.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SHEET_MUTATE, cmd.GroupID, &cmd.CharacterID, false); err != nil {
		return repository.ToggleDrugResult{}, err
	}

	res, err := s.store.ToggleMedicalDrug(ctx, repository.ToggleDrugParams{
		Actor:          cmd.Actor,
		GroupID:        cmd.GroupID,
		CharacterID:    cmd.CharacterID,
		DrugCode:       cmd.DrugCode,
		Active:         cmd.Active,
		AtSim:          cmd.AtSim,
		ServiceVersion: s.serviceVersion,
		HistoryEventBuilder: func(entry domain.AttributeHistoryEntry) (*domain.OutboxEvent, error) {
			return buildHistoryAppendedOutboxEvent(ctx, entry, cmd.Actor.CorrelationID, s.serviceVersion)
		},
		DrugEventBuilder: func(groupID *uuid.UUID, charID uuid.UUID, code domain.MedicalDrugCode, active bool, atSim time.Time) (*domain.OutboxEvent, error) {
			return buildMedicationUpdatedOutboxEvent(ctx, groupID, charID, code, active, atSim, cmd.Actor.CorrelationID, s.serviceVersion)
		},
	})
	if err != nil {
		return repository.ToggleDrugResult{}, err
	}

	s.notifyOutbox()
	return res, nil
}

// ClaimUnownedNpc atomically assigns permanent ownership of an eligible unowned
// NPC to a Player lacking an era-alive PC inside TargetGroupID.
func (s *RegistryService) ClaimUnownedNpc(
	ctx context.Context,
	cmd ClaimNPCCommand,
) (repository.ClaimNPCResult, error) {
	if err := s.ensureReady(); err != nil {
		return repository.ClaimNPCResult{}, err
	}
	if cmd.TargetGroupID.IsNil() || cmd.CharacterID.IsNil() {
		return repository.ClaimNPCResult{}, fmt.Errorf("%w: target_group_id and character_id are required", domain.ErrInvalidArgument)
	}

	if err := s.authorizeGameplayAction(ctx, cmd.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SHEET_MUTATE, &cmd.TargetGroupID, &cmd.CharacterID, false); err != nil {
		return repository.ClaimNPCResult{}, err
	}
	policy, err := s.groupPolicy.GetGroupSimulationPolicy(ctx, cmd.Actor, cmd.TargetGroupID)
	if err != nil {
		return repository.ClaimNPCResult{}, err
	}
	if !policy.NPCOwnershipClaim.Enabled {
		return repository.ClaimNPCResult{}, fmt.Errorf("%w: npc_ownership_claim is disabled in group simulation_config", domain.ErrFailedPrecondition)
	}

	res, err := s.store.ClaimUnownedNPC(ctx, repository.ClaimNPCParams{
		ClaimantUserID:      cmd.Actor.UserID,
		TargetGroupID:       cmd.TargetGroupID,
		CharacterID:         cmd.CharacterID,
		ReferenceSimDate:    cmd.ReferenceSimDate,
		AllowSameGroupGMNPC: cmd.AllowSameGroupGMNPC,
		RequiresGMApproval:  cmd.RequiresGMApproval || policy.NPCOwnershipClaim.RequiresGMApproval,
		ApprovedByGMID:      cmd.ApprovedByGMID,
		Policy:              policy.NPCOwnershipClaim,
		Now:                 s.clock.Now().UTC(),
		ClaimEventBuilder: func(claimID, charID, claimantID, targetGroupID uuid.UUID, replayImmutable bool, claimedAt time.Time) (*domain.OutboxEvent, error) {
			return buildOwnershipClaimedOutboxEvent(ctx, claimID, charID, claimantID, targetGroupID, replayImmutable, claimedAt, cmd.Actor.CorrelationID, s.serviceVersion)
		},
	})
	if err != nil {
		return repository.ClaimNPCResult{}, err
	}

	if res.ClaimStatus == "CLAIMED" {
		s.notifyOutbox()
	}
	return res, nil
}

// ResolveOwnershipAgreement records a biological parent Player's consent or
// contest decision on a child's PENDING parental OWNERSHIP_AGREEMENT.
func (s *RegistryService) ResolveOwnershipAgreement(
	ctx context.Context,
	cmd ResolveAgreementCommand,
) (repository.ResolveAgreementResult, error) {
	if err := s.ensureReady(); err != nil {
		return repository.ResolveAgreementResult{}, err
	}
	if cmd.AgreementID.IsNil() {
		return repository.ResolveAgreementResult{}, fmt.Errorf("%w: agreement_id is required", domain.ErrInvalidArgument)
	}
	if err := s.authorizeGameplayAction(ctx, cmd.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SHEET_READ_CHARACTER, nil, &cmd.AgreementID, false); err != nil {
		return repository.ResolveAgreementResult{}, err
	}

	res, err := s.store.ResolveOwnershipAgreement(ctx, repository.ResolveAgreementParams{
		Actor:               cmd.Actor,
		AgreementID:         cmd.AgreementID,
		Accept:              cmd.Accept,
		ProposedOwnerUserID: cmd.ProposedOwnerUserID,
		Now:                 s.clock.Now().UTC(),
		AgreedEventBuilder: func(agreementID, charID, ownerUserID uuid.UUID, originGroupID *uuid.UUID, agreedAt time.Time) (*domain.OutboxEvent, error) {
			return buildOwnershipAgreedOutboxEvent(ctx, agreementID, charID, ownerUserID, originGroupID, agreedAt, cmd.Actor.CorrelationID, s.serviceVersion)
		},
	})
	if err != nil {
		return repository.ResolveAgreementResult{}, err
	}

	if res.Agreement.Status == domain.AgreementStatusAgreed {
		s.notifyOutbox()
	}
	return res, nil
}

// ListOwnershipAgreements lists paginated parental custody agreements involving
// the authenticated PLAYER or GAME_MASTER.
func (s *RegistryService) ListOwnershipAgreements(
	ctx context.Context,
	q ListAgreementsQuery,
) (ListAgreementsResult, error) {
	if err := s.ensureReady(); err != nil {
		return ListAgreementsResult{}, err
	}
	if err := s.authorizeGameplayAction(ctx, q.Actor, useradminv1.AuthorizationAction_AUTHORIZATION_ACTION_SHEET_READ_CHARACTER, nil, nil, false); err != nil {
		return ListAgreementsResult{}, err
	}

	items, nextCursor, hasMore, err := s.store.ListOwnershipAgreements(ctx, q.Actor.UserID, q.StatusFilter, q.Cursor, q.PageSize)
	if err != nil {
		return ListAgreementsResult{}, err
	}
	return ListAgreementsResult{
		Agreements: items,
		NextCursor: nextCursor,
		HasMore:    hasMore,
	}, nil
}

// CollectUserDataExport implements federated GDPR Art. 15/20 data collection
// for character-registry without leaking third-party PII or raw secrets (ADR-0025).
func (s *RegistryService) CollectUserDataExport(
	ctx context.Context,
	cmd CollectExportCommand,
) (CollectExportResult, error) {
	if err := s.ensureReady(); err != nil {
		return CollectExportResult{}, err
	}
	if cmd.UserID.IsNil() {
		return CollectExportResult{}, fmt.Errorf("%w: user_id is required", domain.ErrInvalidArgument)
	}

	exp, err := s.store.CollectUserDataExport(ctx, cmd.UserID, s.clock.Now().UTC())
	if err != nil {
		return CollectExportResult{}, err
	}
	hasData := exp.HasData()
	if !hasData {
		return CollectExportResult{
			ContextName: serviceProducerName,
			PayloadJSON: []byte("{}"),
			HasData:     false,
		}, nil
	}
	raw, err := json.Marshal(exp)
	if err != nil {
		return CollectExportResult{}, fmt.Errorf("marshal character-registry GDPR export: %w", err)
	}
	return CollectExportResult{
		ContextName: serviceProducerName,
		PayloadJSON: raw,
		HasData:     true,
	}, nil
}

func (s *RegistryService) authorizeGameplayAction(
	ctx context.Context,
	actor domain.Actor,
	action useradminv1.AuthorizationAction,
	groupID *uuid.UUID,
	targetResourceID *uuid.UUID,
	requireMFA bool,
) error {
	if actor.UserID.IsNil() {
		return fmt.Errorf("%w: actor user_id is required", domain.ErrUnauthenticated)
	}
	if err := ensureGameplayRole(actor.Role); err != nil {
		return err
	}
	dec, err := s.authz.AuthorizeAction(ctx, actor, action, groupID, targetResourceID, requireMFA)
	if err != nil {
		return err
	}
	if !dec.Allowed {
		return fmt.Errorf("%w: action %s denied (%s)", domain.ErrPermissionDenied, action.String(), dec.DenialCode)
	}
	return nil
}
