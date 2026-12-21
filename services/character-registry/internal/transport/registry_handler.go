// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/service"
)

// registryHandler implements [characterv1.CharacterRegistryServiceServer].
type registryHandler struct {
	characterv1.UnimplementedCharacterRegistryServiceServer
	svc *service.RegistryService
}

func newRegistryHandler(svc *service.RegistryService) (*registryHandler, error) {
	if svc == nil {
		return nil, fmt.Errorf("%w: registry service is nil", domain.ErrInvalidArgument)
	}
	return &registryHandler{svc: svc}, nil
}

// GetCharacterStateAtSimTick validates incoming UUIDv7 and timestamp fields and
// delegates canonical point-in-time reconstruction to [service.RegistryService].
func (h *registryHandler) GetCharacterStateAtSimTick(
	ctx context.Context,
	req *characterv1.GetCharacterStateAtSimTickRequest,
) (*characterv1.GetCharacterStateAtSimTickResponse, error) {
	actor, groupID, charID, atSim, err := parseActorGroupCharAtSim(
		req == nil, false, false,
		func() *commonv1.ActorContext { return req.GetActor() },
		func() *commonv1.Uuid { return req.GetGroupId() },
		func() *commonv1.Uuid { return req.GetCharacterId() },
		func() *timestamppb.Timestamp { return req.GetAtSim() },
	)
	if err != nil {
		return nil, mapDomainError(err)
	}
	corrID, err := parseCorrelationID("correlation_id", req.GetCorrelationId())
	if err != nil {
		return nil, mapDomainError(err)
	}

	snap, err := h.svc.GetCharacterStateAtSimTick(ctx, service.GetCharacterStateParams{
		Actor:               actor,
		CharacterID:         charID,
		AtSim:               atSim,
		GroupID:             groupID,
		DiscoveryMode:       fromProtoDiscoveryMode(req.GetDiscoveryMode()),
		IncludeGenomeDigest: req.GetIncludeGenomeDigest(),
		CorrelationID:       corrID,
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	return &characterv1.GetCharacterStateAtSimTickResponse{
		Snapshot:                      toProtoSnapshot(snap),
		ActiveReappearancePregnancyId: toProtoUUIDPtr(snap.ActiveReappearancePregnancyID),
		SimulationMode:                toProtoSimulationMode(snap.SimulationMode),
		IsImmutableReplay:             snap.IsImmutableReplay,
		ServiceVersion:                h.svc.ServiceVersion(),
	}, nil
}

// ListPlayerCharacters returns cursor-paginated owned characters with optional
// era-liveness computation relative to reference_sim_date.
func (h *registryHandler) ListPlayerCharacters(
	ctx context.Context,
	req *characterv1.ListPlayerCharactersRequest,
) (*characterv1.ListPlayerCharactersResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	actor, err := parseRequiredActor(req.GetActor())
	if err != nil {
		return nil, mapDomainError(err)
	}
	refDate, err := parseOptionalSimDate("reference_sim_date", req.GetReferenceSimDate())
	if err != nil {
		return nil, mapDomainError(err)
	}
	targetGroupID, err := parseOptionalUUID("target_group_id", req.GetTargetGroupId())
	if err != nil {
		return nil, mapDomainError(err)
	}

	res, err := h.svc.ListPlayerCharacters(ctx, service.ListPlayerCharactersQuery{
		Actor:            actor,
		ReferenceSimDate: refDate,
		TargetGroupID:    targetGroupID,
		OnlyEraEligible:  req.GetOnlyEraEligible(),
		Cursor:           req.GetPage().GetCursor(),
		PageSize:         int(req.GetPage().GetPageSize()),
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	items := make([]*characterv1.PlayerCharacterListItem, 0, len(res.Items))
	for _, it := range res.Items {
		items = append(items, &characterv1.PlayerCharacterListItem{
			Identity:              toProtoIdentity(it.Identity),
			EraEligible:           it.EraEligible,
			ActiveGroupId:         toProtoUUIDPtr(it.ActiveGroupID),
			CurrentSimulationMode: toProtoSimulationMode(it.CurrentSimulationMode),
		})
	}
	return &characterv1.ListPlayerCharactersResponse{
		Characters:     items,
		PageInfo:       toProtoPageInfo(res.NextCursor, res.HasMore),
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// ValidateSimulationPairAndTimelines enforces Concept §2.10 Rules 1–4,
// ADR-0020 Desire Points/refractory/zero-erection locks, and ADR-0021
// dual-age partner visual affinity under canonical UUID-ordered FOR UPDATE locks.
func (h *registryHandler) ValidateSimulationPairAndTimelines(
	ctx context.Context,
	req *characterv1.ValidateSimulationPairAndTimelinesRequest,
) (*characterv1.ValidateSimulationPairAndTimelinesResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	actor, err := parseRequiredActor(req.GetActor())
	if err != nil {
		return nil, mapDomainError(err)
	}
	scope, err := fromProtoSimulationScope(req.GetScope())
	if err != nil {
		return nil, mapDomainError(err)
	}
	groupID, err := parseOptionalUUID("group_id", req.GetGroupId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	maleID, err := parseRequiredUUID("male_character_id", req.GetMaleCharacterId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	femaleID, err := parseRequiredUUID("female_character_id", req.GetFemaleCharacterId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	if req.GetSimulatedAtSim() == nil || !req.GetSimulatedAtSim().IsValid() {
		return nil, mapDomainError(fmt.Errorf("%w: simulated_at_sim timestamp is required", domain.ErrInvalidArgument))
	}
	prot, err := fromProtoEncounterProtection(req.GetProtection())
	if err != nil {
		return nil, mapDomainError(err)
	}

	res, err := h.svc.ValidateSimulationPairAndTimelines(ctx, service.ValidateSimulationPairCommand{
		Actor:             actor,
		Scope:             scope,
		GroupID:           groupID,
		MaleCharacterID:   maleID,
		FemaleCharacterID: femaleID,
		SimulatedAtSim:    req.GetSimulatedAtSim().AsTime(),
		Protection:        prot,
		IsGMRoleplayEvent: req.GetIsGmRoleplayEvent(),
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	out := &characterv1.ValidateSimulationPairAndTimelinesResponse{
		Valid:                            res.Valid,
		DenialCode:                       res.DenialCode,
		DenialReason:                     res.DenialReason,
		PartnerVisualAffinity:            toProtoPartnerVisualAffinity(res.PartnerVisualAffinity),
		FemaleBiologicalWindowEligible:   res.FemaleBiologicalWindowEligible,
		IsReappearancePregnancyCandidate: res.IsReappearancePregnancyCandidate,
		ServiceVersion:                   h.svc.ServiceVersion(),
	}
	if res.ETAToWillingSim != nil {
		out.EtaToWillingSim = timestamppb.New(res.ETAToWillingSim.UTC())
	}
	if res.MaleDesire != nil {
		out.MaleDesire = toProtoDesire(res.MaleDesire)
	}
	if res.FemaleDesire != nil {
		out.FemaleDesire = toProtoDesire(res.FemaleDesire)
	}
	return out, nil
}

// ValidateFemaleBiologicalWindow enforces all six Concept §2.8.3 biological,
// timeline, and retained Egg-Reserve gates under FOR UPDATE locking.
func (h *registryHandler) ValidateFemaleBiologicalWindow(
	ctx context.Context,
	req *characterv1.ValidateFemaleBiologicalWindowRequest,
) (*characterv1.ValidateFemaleBiologicalWindowResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	motherID, err := parseRequiredUUID("mother_id", req.GetMotherId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	groupID, err := parseOptionalUUID("group_id", req.GetGroupId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	if req.GetCandidateConceptionSim() == nil || !req.GetCandidateConceptionSim().IsValid() {
		return nil, mapDomainError(fmt.Errorf("%w: candidate_conception_sim is required", domain.ErrInvalidArgument))
	}
	projBirth, err := parseSimDate("projected_birth_date", req.GetProjectedBirthDate())
	if err != nil {
		return nil, mapDomainError(err)
	}
	if req.GetProjectedRecoveryEndSim() == nil || !req.GetProjectedRecoveryEndSim().IsValid() {
		return nil, mapDomainError(fmt.Errorf("%w: projected_recovery_end_sim is required", domain.ErrInvalidArgument))
	}
	corrID, err := parseCorrelationID("correlation_id", req.GetCorrelationId())
	if err != nil {
		return nil, mapDomainError(err)
	}

	res, err := h.svc.ValidateFemaleBiologicalWindow(ctx, service.ValidateFemaleWindowCommand{
		MotherID:                motherID,
		GroupID:                 groupID,
		CandidateConceptionSim:  req.GetCandidateConceptionSim().AsTime(),
		ProjectedBirthDate:      projBirth,
		ProjectedRecoveryEndSim: req.GetProjectedRecoveryEndSim().AsTime(),
		CorrelationID:           corrID,
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	out := &characterv1.ValidateFemaleBiologicalWindowResponse{
		Eligible:                res.Eligible,
		DenialCode:              res.DenialCode,
		DenialReason:            res.DenialReason,
		IsReappearancePregnancy: res.IsReappearancePregnancy,
		AvailableEggCount:       res.AvailableEggCount,
		ServiceVersion:          h.svc.ServiceVersion(),
	}
	if res.NextConflictingPregnancySim != nil {
		out.NextConflictingPregnancyAtSim = timestamppb.New(res.NextConflictingPregnancySim.UTC())
	}
	return out, nil
}

// EvaluateDesireState executes the single authoritative lazy Desire Points
// recovery and dual-age adult male visual affinity evaluator (ADR-0020,
// ADR-0021).
func (h *registryHandler) EvaluateDesireState(
	ctx context.Context,
	req *characterv1.EvaluateDesireStateRequest,
) (*characterv1.EvaluateDesireStateResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	actor, err := parseActor(req.GetActor())
	if err != nil {
		return nil, mapDomainError(err)
	}
	charID, err := parseRequiredUUID("character_id", req.GetCharacterId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	if req.GetAtSim() == nil || !req.GetAtSim().IsValid() {
		return nil, mapDomainError(fmt.Errorf("%w: at_sim timestamp is required", domain.ErrInvalidArgument))
	}
	groupID, err := parseOptionalUUID("group_id", req.GetGroupId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	partnerID, err := parseOptionalUUID("partner_character_id", req.GetPartnerCharacterId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	corrID, err := parseCorrelationID("correlation_id", req.GetCorrelationId())
	if err != nil {
		return nil, mapDomainError(err)
	}

	res, err := h.svc.EvaluateDesireState(ctx, service.EvaluateDesireStateQuery{
		Actor:              actor,
		CharacterID:        charID,
		AtSim:              req.GetAtSim().AsTime(),
		GroupID:            groupID,
		PartnerCharacterID: partnerID,
		DiscoveryMode:      fromProtoDiscoveryMode(req.GetDiscoveryMode()),
		CorrelationID:      corrID,
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	dsPB, affPB := toProtoDesireEvaluation(res)
	return &characterv1.EvaluateDesireStateResponse{
		DesireSnapshot:        dsPB,
		PartnerVisualAffinity: affPB,
		ServiceVersion:        h.svc.ServiceVersion(),
	}, nil
}

// VerifyEraAliveOwnedCharacter synchronously confirms era-liveness and
// ownership for user-admin.SelectGroupCharacter.
func (h *registryHandler) VerifyEraAliveOwnedCharacter(
	ctx context.Context,
	req *characterv1.VerifyEraAliveOwnedCharacterRequest,
) (*characterv1.VerifyEraAliveOwnedCharacterResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	groupID, err := parseRequiredUUID("group_id", req.GetGroupId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	ownerID, err := parseRequiredUUID("owner_user_id", req.GetOwnerUserId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	charID, err := parseRequiredUUID("character_id", req.GetCharacterId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	refDate, err := parseSimDate("reference_sim_date", req.GetReferenceSimDate())
	if err != nil {
		return nil, mapDomainError(err)
	}
	corrID, err := parseCorrelationID("correlation_id", req.GetCorrelationId())
	if err != nil {
		return nil, mapDomainError(err)
	}

	res, err := h.svc.VerifyEraAliveOwnedCharacter(ctx, service.VerifyEraAliveCommand{
		GroupID:          groupID,
		OwnerUserID:      ownerID,
		CharacterID:      charID,
		ReferenceSimDate: refDate,
		CorrelationID:    corrID,
	})
	if err != nil {
		return nil, mapDomainError(err)
	}
	return &characterv1.VerifyEraAliveOwnedCharacterResponse{
		Eligible:        res.Eligible,
		DenialCode:      res.DenialCode,
		DenialReason:    res.DenialReason,
		ReplayImmutable: res.ReplayImmutable,
		ServiceVersion:  h.svc.ServiceVersion(),
	}, nil
}

// VerifyUnownedNpcEligible synchronously confirms unowned NPC era-liveness for
// GM activation or Player NPC_OWNERSHIP_CLAIM.
func (h *registryHandler) VerifyUnownedNpcEligible(
	ctx context.Context,
	req *characterv1.VerifyUnownedNpcEligibleRequest,
) (*characterv1.VerifyUnownedNpcEligibleResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	groupID, err := parseRequiredUUID("group_id", req.GetGroupId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	charID, err := parseRequiredUUID("character_id", req.GetCharacterId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	refDate, err := parseSimDate("reference_sim_date", req.GetReferenceSimDate())
	if err != nil {
		return nil, mapDomainError(err)
	}
	claimantID, err := parseOptionalUUID("claimant_user_id", req.GetClaimantUserId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	corrID, err := parseCorrelationID("correlation_id", req.GetCorrelationId())
	if err != nil {
		return nil, mapDomainError(err)
	}

	res, err := h.svc.VerifyUnownedNpcEligible(ctx, service.VerifyUnownedNPCCommand{
		GroupID:             groupID,
		CharacterID:         charID,
		ReferenceSimDate:    refDate,
		ClaimantUserID:      claimantID,
		AllowSameGroupGMNPC: req.GetAllowSameGroupGmNpc(),
		CorrelationID:       corrID,
	})
	if err != nil {
		return nil, mapDomainError(err)
	}
	return &characterv1.VerifyUnownedNpcEligibleResponse{
		Eligible:        res.Eligible,
		DenialCode:      res.DenialCode,
		DenialReason:    res.DenialReason,
		ReplayImmutable: res.ReplayImmutable,
		ServiceVersion:  h.svc.ServiceVersion(),
	}, nil
}

// ApplyWeightAdjustment applies an audited managing-GM LIVE_PRIMARY weight
// update.
func (h *registryHandler) ApplyWeightAdjustment(
	ctx context.Context,
	req *characterv1.ApplyWeightAdjustmentRequest,
) (*characterv1.ApplyWeightAdjustmentResponse, error) {
	actor, groupID, charID, atSim, err := parseActorGroupCharAtSim(
		req == nil, true, true,
		func() *commonv1.ActorContext { return req.GetActor() },
		func() *commonv1.Uuid { return req.GetGroupId() },
		func() *commonv1.Uuid { return req.GetCharacterId() },
		func() *timestamppb.Timestamp { return req.GetAtSim() },
	)
	if err != nil {
		return nil, mapDomainError(err)
	}

	res, err := h.svc.ApplyWeightAdjustment(ctx, service.ApplyWeightCommand{
		Actor:       *actor,
		GroupID:     *groupID,
		CharacterID: charID,
		NewWeightKG: req.GetNewWeightKg(),
		Reason:      req.GetReason(),
		AtSim:       atSim,
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	w := res.WeightKG
	return &characterv1.ApplyWeightAdjustmentResponse{
		Anthropometrics: &characterv1.AnthropometricState{
			HeightCm:     res.HeightCM,
			WeightKg:     &w,
			UpdatedAtSim: timestamppb.New(res.UpdatedAtSim.UTC()),
		},
		HistoryEntry:   toProtoHistoryEntry(res.HistoryEntry),
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// ApplyHealthAdjustment applies a bounded Player lifestyle or GM health /
// vaginismus adjustment strictly during LIVE_PRIMARY play.
func (h *registryHandler) ApplyHealthAdjustment(
	ctx context.Context,
	req *characterv1.ApplyHealthAdjustmentRequest,
) (*characterv1.ApplyHealthAdjustmentResponse, error) {
	actor, groupID, charID, atSim, err := parseActorGroupCharAtSim(
		req == nil, true, true,
		func() *commonv1.ActorContext { return req.GetActor() },
		func() *commonv1.Uuid { return req.GetGroupId() },
		func() *commonv1.Uuid { return req.GetCharacterId() },
		func() *timestamppb.Timestamp { return req.GetAtSim() },
	)
	if err != nil {
		return nil, mapDomainError(err)
	}
	code, err := fromProtoHealthIndicatorCode(req.GetIndicatorCode())
	if err != nil {
		return nil, mapDomainError(err)
	}

	res, err := h.svc.ApplyHealthAdjustment(ctx, service.ApplyHealthCommand{
		Actor:         *actor,
		GroupID:       *groupID,
		CharacterID:   charID,
		IndicatorCode: code,
		NewValue:      req.GetNewValue(),
		Reason:        req.GetReason(),
		AtSim:         atSim,
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	return &characterv1.ApplyHealthAdjustmentResponse{
		Health:         toProtoHealth(&res.Health),
		HistoryEntry:   toProtoHistoryEntry(res.HistoryEntry),
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// ToggleMedicalDrug toggles gender-eligible VIAGRA or CONTRACEPTION_PILL
// strictly in LIVE_PRIMARY mode.
func (h *registryHandler) ToggleMedicalDrug(
	ctx context.Context,
	req *characterv1.ToggleMedicalDrugRequest,
) (*characterv1.ToggleMedicalDrugResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	actor, err := parseRequiredActor(req.GetActor())
	if err != nil {
		return nil, mapDomainError(err)
	}
	groupID, err := parseOptionalUUID("group_id", req.GetGroupId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	charID, err := parseRequiredUUID("character_id", req.GetCharacterId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	drugCode, err := fromProtoDrugCode(req.GetDrugCode())
	if err != nil {
		return nil, mapDomainError(err)
	}
	if req.GetAtSim() == nil || !req.GetAtSim().IsValid() {
		return nil, mapDomainError(fmt.Errorf("%w: at_sim timestamp is required", domain.ErrInvalidArgument))
	}

	res, err := h.svc.ToggleMedicalDrug(ctx, service.ToggleDrugCommand{
		Actor:       actor,
		GroupID:     groupID,
		CharacterID: charID,
		DrugCode:    drugCode,
		Active:      req.GetActive(),
		AtSim:       req.GetAtSim().AsTime(),
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	return &characterv1.ToggleMedicalDrugResponse{
		Drug:           toProtoActiveDrug(res.Drug),
		HistoryEntry:   toProtoHistoryEntry(res.HistoryEntry),
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// ClaimUnownedNpc atomically assigns permanent ownership of an eligible unowned
// NPC to a Player lacking an era-alive PC.
func (h *registryHandler) ClaimUnownedNpc(
	ctx context.Context,
	req *characterv1.ClaimUnownedNpcRequest,
) (*characterv1.ClaimUnownedNpcResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	actor, err := parseRequiredActor(req.GetActor())
	if err != nil {
		return nil, mapDomainError(err)
	}
	targetGroupID, err := parseRequiredUUID("target_group_id", req.GetTargetGroupId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	charID, err := parseRequiredUUID("character_id", req.GetCharacterId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	refDate, err := parseSimDate("reference_sim_date", req.GetReferenceSimDate())
	if err != nil {
		return nil, mapDomainError(err)
	}
	approvedGM, err := parseOptionalUUID("approved_by_gm_id", req.GetApprovedByGmId())
	if err != nil {
		return nil, mapDomainError(err)
	}

	res, err := h.svc.ClaimUnownedNpc(ctx, service.ClaimNPCCommand{
		Actor:               actor,
		TargetGroupID:       targetGroupID,
		CharacterID:         charID,
		ReferenceSimDate:    refDate,
		AllowSameGroupGMNPC: req.GetAllowSameGroupGmNpc(),
		RequiresGMApproval:  req.GetRequiresGmApproval(),
		ApprovedByGMID:      approvedGM,
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	return &characterv1.ClaimUnownedNpcResponse{
		Character:       toProtoIdentity(res.Character),
		ClaimStatus:     res.ClaimStatus,
		ReplayImmutable: res.ReplayImmutable,
		ServiceVersion:  h.svc.ServiceVersion(),
	}, nil
}

// ResolveOwnershipAgreement records a biological parent Player's consent or
// contest on a child's PENDING custody agreement.
func (h *registryHandler) ResolveOwnershipAgreement(
	ctx context.Context,
	req *characterv1.ResolveOwnershipAgreementRequest,
) (*characterv1.ResolveOwnershipAgreementResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	actor, err := parseRequiredActor(req.GetActor())
	if err != nil {
		return nil, mapDomainError(err)
	}
	agreementID, err := parseRequiredUUID("agreement_id", req.GetAgreementId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	proposedOwner, err := parseOptionalUUID("proposed_owner_user_id", req.GetProposedOwnerUserId())
	if err != nil {
		return nil, mapDomainError(err)
	}

	res, err := h.svc.ResolveOwnershipAgreement(ctx, service.ResolveAgreementCommand{
		Actor:               actor,
		AgreementID:         agreementID,
		Accept:              req.GetAccept(),
		ProposedOwnerUserID: proposedOwner,
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	return &characterv1.ResolveOwnershipAgreementResponse{
		Agreement:      toProtoOwnershipAgreement(res.Agreement),
		Child:          toProtoIdentity(res.Child),
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// ListOwnershipAgreements lists cursor-paginated parental custody agreements
// involving the caller.
func (h *registryHandler) ListOwnershipAgreements(
	ctx context.Context,
	req *characterv1.ListOwnershipAgreementsRequest,
) (*characterv1.ListOwnershipAgreementsResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	actor, err := parseRequiredActor(req.GetActor())
	if err != nil {
		return nil, mapDomainError(err)
	}

	res, err := h.svc.ListOwnershipAgreements(ctx, service.ListAgreementsQuery{
		Actor:        actor,
		StatusFilter: fromProtoAgreementStatus(req.GetStatusFilter()),
		Cursor:       req.GetPage().GetCursor(),
		PageSize:     int(req.GetPage().GetPageSize()),
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	agrs := make([]*characterv1.OwnershipAgreement, 0, len(res.Agreements))
	for _, a := range res.Agreements {
		agrs = append(agrs, toProtoOwnershipAgreement(a))
	}
	return &characterv1.ListOwnershipAgreementsResponse{
		Agreements:     agrs,
		PageInfo:       toProtoPageInfo(res.NextCursor, res.HasMore),
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// CollectUserDataExport implements federated GDPR Art. 15/20 data collection
// for character_registry.* without third-party PII or raw genetic secrets (ADR-0025).
func (h *registryHandler) CollectUserDataExport(
	ctx context.Context,
	req *characterv1.CollectUserDataExportRequest,
) (*characterv1.CollectUserDataExportResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	userID, err := parseRequiredUUID("user_id", req.GetUserId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	var role domain.Role
	if req.GetRole() != commonv1.Role_ROLE_UNSPECIFIED {
		role, err = fromProtoRole(req.GetRole())
		if err != nil {
			return nil, mapDomainError(err)
		}
	}
	corrID, err := parseCorrelationID("correlation_id", req.GetCorrelationId())
	if err != nil {
		return nil, mapDomainError(err)
	}

	res, err := h.svc.CollectUserDataExport(ctx, service.CollectExportCommand{
		UserID:        userID,
		Role:          role,
		CorrelationID: corrID,
	})
	if err != nil {
		return nil, mapDomainError(err)
	}

	return &characterv1.CollectUserDataExportResponse{
		ContextName:    res.ContextName,
		PayloadJson:    res.PayloadJSON,
		HasData:        res.HasData,
		ServiceVersion: h.svc.ServiceVersion(),
	}, nil
}

// SealGroupTransfersIrreversible permanently locks COMPLETED IN_GROUP
// transfers non-reversible and cancels open PENDING offers on Group archival.
func (h *registryHandler) SealGroupTransfersIrreversible(
	ctx context.Context,
	req *characterv1.SealGroupTransfersIrreversibleRequest,
) (*characterv1.SealGroupTransfersIrreversibleResponse, error) {
	if req == nil {
		return nil, mapDomainError(fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument))
	}
	groupID, err := parseRequiredUUID("group_id", req.GetGroupId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	corrID, err := parseCorrelationID("correlation_id", req.GetCorrelationId())
	if err != nil {
		return nil, mapDomainError(err)
	}
	var archivedAt time.Time
	if req.GetArchivedAt() != nil && req.GetArchivedAt().IsValid() {
		archivedAt = req.GetArchivedAt().AsTime().UTC()
	}

	res, err := h.svc.SealGroupTransfersIrreversible(ctx, service.SealGroupTransfersCommand{
		GroupID:       groupID,
		ArchivedAt:    archivedAt,
		CorrelationID: corrID,
	})
	if err != nil {
		return nil, mapDomainError(err)
	}
	return &characterv1.SealGroupTransfersIrreversibleResponse{
		SealedTransferCount:   res.SealedTransferCount,
		CancelledPendingCount: res.CancelledPendingCount,
		ServiceVersion:        h.svc.ServiceVersion(),
	}, nil
}

func parseCorrelationID(field string, raw *commonv1.Uuid) (uuid.CorrelationID, error) {
	parsed, err := parseOptionalUUID(field, raw)
	if err != nil {
		return uuid.CorrelationID{}, err
	}
	if parsed == nil {
		return uuid.CorrelationID{}, nil
	}
	cid, cidErr := uuid.CorrelationIDFromUUID(*parsed)
	if cidErr != nil {
		return uuid.CorrelationID{}, fmt.Errorf("%w: invalid %s: %w", domain.ErrInvalidArgument, field, cidErr)
	}
	return cid, nil
}

func parseActorGroupCharAtSim(
	isNil, requireActor, requireGroup bool,
	getActor func() *commonv1.ActorContext,
	getGroup func() *commonv1.Uuid,
	getChar func() *commonv1.Uuid,
	getAtSim func() *timestamppb.Timestamp,
) (*domain.Actor, *uuid.UUID, uuid.UUID, time.Time, error) {
	if isNil {
		return nil, nil, uuid.UUID{}, time.Time{}, fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument)
	}
	var (
		actor *domain.Actor
		err   error
	)
	if requireActor {
		var a domain.Actor
		a, err = parseRequiredActor(getActor())
		actor = &a
	} else {
		actor, err = parseActor(getActor())
	}
	if err != nil {
		return nil, nil, uuid.UUID{}, time.Time{}, err
	}
	var groupID *uuid.UUID
	if requireGroup {
		g, gErr := parseRequiredUUID("group_id", getGroup())
		if gErr != nil {
			return nil, nil, uuid.UUID{}, time.Time{}, gErr
		}
		groupID = &g
	} else {
		groupID, err = parseOptionalUUID("group_id", getGroup())
		if err != nil {
			return nil, nil, uuid.UUID{}, time.Time{}, err
		}
	}
	charID, err := parseRequiredUUID("character_id", getChar())
	if err != nil {
		return nil, nil, uuid.UUID{}, time.Time{}, err
	}
	ts := getAtSim()
	if ts == nil || !ts.IsValid() {
		return nil, nil, uuid.UUID{}, time.Time{}, fmt.Errorf("%w: at_sim timestamp is required", domain.ErrInvalidArgument)
	}
	return actor, groupID, charID, ts.AsTime(), nil
}
