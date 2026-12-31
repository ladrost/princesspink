// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	attributev1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/attribute/v1"
	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/attr-weight/internal/domain"
	"github.com/ladrost/princesspink/services/attr-weight/internal/service"
)

const (
	biologicalAgeDependencyKey    = "attr-biological-age"
	heightDependencyKey           = "attr-height"
	weightAdjustmentDependencyKey = "weight-adjustment"
)

// calculatorHandler implements [attributev1.AttributeCalculatorServiceServer].
type calculatorHandler struct {
	attributev1.UnimplementedAttributeCalculatorServiceServer
	calc *service.Calculator
}

type parsedDependencies struct {
	bioAge    *domain.BiologicalAgeDependency
	height    *domain.HeightDependency
	weightAdj *domain.WeightAdjustmentInput
}

type parsedAnthropometrics struct {
	weightKG  *float64
	heightCM  *float64
	updatedAt *time.Time
}

type parsedFemaleContext struct {
	activePregnancy               *domain.PregnancyContext
	obstetricHistory              []domain.PregnancyContext
	activeReappearancePregnancyID string
	cycleIndicatesPregnant        bool
}

// Calculate validates incoming UUIDv7, identity, anthropometric snapshot,
// obstetric, GM weight-adjustment provenance, and upstream dependency fields,
// invokes [service.Calculator.Calculate], and projects the canonical
// AttributeCalculator response.
func (h *calculatorHandler) Calculate(
	ctx context.Context,
	req *attributev1.CalculateRequest,
) (*attributev1.CalculateResponse, error) {
	params, err := parseCalculateRequest(req)
	if err != nil {
		return nil, mapDomainError(err)
	}

	res, err := h.calc.Calculate(ctx, params)
	if err != nil {
		return nil, mapDomainError(err)
	}

	payload, err := buildStructuredPayload(res)
	if err != nil {
		return nil, mapDomainError(err)
	}

	return &attributev1.CalculateResponse{
		AttributeKey:      domain.AttributeKey,
		DisplayName:       domain.DisplayName,
		Value:             res.FormattedValue,
		Unit:              res.Unit,
		ConfidenceOrRange: res.ConfidenceOrRange,
		SummaryLine:       res.SummaryLine,
		Applicable:        res.Applicable,
		FogFiltered:       res.FogFiltered,
		StructuredPayload: payload,
		ComputedAtTick:    proto.CloneOf(req.GetSimTick()),
		SchemaVersion:     domain.SchemaVersion,
		ServiceVersion:    h.calc.ServiceVersion(),
	}, nil
}

func parseCalculateRequest(req *attributev1.CalculateRequest) (service.CalculateParams, error) {
	if req == nil {
		return service.CalculateParams{}, fmt.Errorf("%w: request is nil", domain.ErrInvalidArgument)
	}

	charID, simTime, viewerID, groupID, corrID, err := parseRequestEnvelope(req)
	if err != nil {
		return service.CalculateParams{}, err
	}

	snap := req.GetContextSnapshot()
	if snap == nil || snap.GetIdentity() == nil {
		return service.CalculateParams{}, fmt.Errorf("%w: context_snapshot.identity is required", domain.ErrInvalidArgument)
	}
	ident := snap.GetIdentity()

	if err = validateSnapshotIdentityID(charID, ident.GetCharacterId()); err != nil {
		return service.CalculateParams{}, err
	}

	gender, lifecycle, discovery, simMode, muscle, err := parseSnapshotEnums(req, snap, ident)
	if err != nil {
		return service.CalculateParams{}, err
	}

	conceivedAt, err := parseOptionalTimestamp("conceived_at_sim", ident.GetConceivedAtSim())
	if err != nil {
		return service.CalculateParams{}, err
	}

	anthro, err := parseAnthropometrics(snap.GetAnthropometrics())
	if err != nil {
		return service.CalculateParams{}, err
	}

	femaleCtx, err := parseFemaleContext(gender, snap)
	if err != nil {
		return service.CalculateParams{}, err
	}

	deps, err := parseDependencies(req.GetDependencyValues())
	if err != nil {
		return service.CalculateParams{}, err
	}

	isImmutableReplay := req.GetIsImmutableReplay() ||
		snap.GetIsImmutableReplay() ||
		snap.GetSimulationMode() == characterv1.SimulationMode_SIMULATION_MODE_REPLAY_IMMUTABLE ||
		ident.GetLifeSimulationStatus() == characterv1.LifeSimulationStatus_LIFE_SIMULATION_STATUS_COMPLETED

	return service.CalculateParams{
		CharacterID:   charID,
		ViewerUserID:  viewerID,
		GroupID:       groupID,
		CorrelationID: corrID,
		Input: domain.WeightInput{
			SimTime:                           simTime,
			ConceivedAtSim:                    conceivedAt,
			DateOfBirth:                       fromProtoSimDate(ident.GetDateOfBirth()),
			DateOfDeath:                       fromProtoSimDate(ident.GetDateOfDeath()),
			RecordedWeightKG:                  anthro.weightKG,
			RecordedHeightCM:                  anthro.heightCM,
			AnthropometricUpdatedAt:           anthro.updatedAt,
			BiologicalAge:                     deps.bioAge,
			HeightDependency:                  deps.height,
			ActivePregnancy:                   femaleCtx.activePregnancy,
			WeightAdjustment:                  deps.weightAdj,
			ObstetricHistory:                  femaleCtx.obstetricHistory,
			ActiveReappearancePregnancyID:     femaleCtx.activeReappearancePregnancyID,
			Gender:                            gender,
			LifecycleState:                    lifecycle,
			DiscoveryMode:                     discovery,
			SimulationMode:                    simMode,
			MuscleCondition:                   muscle,
			IsGMSupervisoryView:               req.GetIsGmSupervisoryView(),
			IsImmutableReplay:                 isImmutableReplay,
			FemaleCyclePhaseIndicatesPregnant: femaleCtx.cycleIndicatesPregnant,
		},
	}, nil
}

func parseRequestEnvelope(req *attributev1.CalculateRequest) (
	uuid.CharacterID,
	time.Time,
	uuid.UserID,
	uuid.GroupID,
	uuid.CorrelationID,
	error,
) {
	charID, err := parseRequiredCharacterID(req.GetCharacterId())
	if err != nil {
		return uuid.CharacterID{}, time.Time{}, uuid.UserID{}, uuid.GroupID{}, uuid.CorrelationID{}, err
	}
	simTime, err := parseRequiredSimTick(req.GetSimTick())
	if err != nil {
		return uuid.CharacterID{}, time.Time{}, uuid.UserID{}, uuid.GroupID{}, uuid.CorrelationID{}, err
	}
	viewerID, err := parseOptionalUserID("viewer_user_id", req.GetViewerUserId())
	if err != nil {
		return uuid.CharacterID{}, time.Time{}, uuid.UserID{}, uuid.GroupID{}, uuid.CorrelationID{}, err
	}
	groupID, err := parseOptionalGroupID("group_id", req.GetGroupId())
	if err != nil {
		return uuid.CharacterID{}, time.Time{}, uuid.UserID{}, uuid.GroupID{}, uuid.CorrelationID{}, err
	}
	corrID, err := parseOptionalCorrelationID(req.GetCorrelationId())
	if err != nil {
		return uuid.CharacterID{}, time.Time{}, uuid.UserID{}, uuid.GroupID{}, uuid.CorrelationID{}, err
	}
	return charID, simTime, viewerID, groupID, corrID, nil
}

func parseSnapshotEnums(
	req *attributev1.CalculateRequest,
	snap *characterv1.CharacterStateSnapshot,
	ident *characterv1.CharacterIdentity,
) (
	domain.Gender,
	domain.LifecycleState,
	domain.DiscoveryMode,
	domain.SimulationMode,
	domain.MuscleCondition,
	error,
) {
	gender, err := fromProtoGender(ident.GetGender())
	if err != nil {
		return "", "", "", "", "", err
	}
	lifecycle, err := fromProtoLifecycleState(ident.GetLifecycleState())
	if err != nil {
		return "", "", "", "", "", err
	}
	discovery, err := resolveDiscoveryMode(req.GetDiscoveryMode(), snap.GetDiscoveryMode())
	if err != nil {
		return "", "", "", "", "", err
	}
	simMode, err := fromProtoSimulationMode(snap.GetSimulationMode())
	if err != nil {
		return "", "", "", "", "", err
	}
	muscle, err := fromProtoMuscleCondition(snap.GetHealth())
	if err != nil {
		return "", "", "", "", "", err
	}
	return gender, lifecycle, discovery, simMode, muscle, nil
}

func parseAnthropometrics(ant *characterv1.AnthropometricState) (parsedAnthropometrics, error) {
	if ant == nil {
		return parsedAnthropometrics{}, nil
	}
	updatedAt, err := parseOptionalTimestamp("anthropometrics.updated_at_sim", ant.GetUpdatedAtSim())
	if err != nil {
		return parsedAnthropometrics{}, err
	}
	out := parsedAnthropometrics{updatedAt: updatedAt}
	if ant.WeightKg != nil {
		v := float64(ant.GetWeightKg())
		out.weightKG = &v
	}
	if ant.HeightCm != nil {
		v := float64(ant.GetHeightCm())
		out.heightCM = &v
	}
	return out, nil
}

func parseFemaleContext(gender domain.Gender, snap *characterv1.CharacterStateSnapshot) (parsedFemaleContext, error) {
	// Strictly drop female-only obstetric and reproductive inputs for MALE
	// characters as defense-in-depth alongside domain-layer suppression.
	if gender != domain.GenderFemale {
		return parsedFemaleContext{}, nil
	}

	reappID, err := parseOptionalUUIDString("active_reappearance_pregnancy_id", snap.GetActiveReappearancePregnancyId())
	if err != nil {
		return parsedFemaleContext{}, err
	}
	activePreg, err := fromProtoOptionalPregnancy("active_pregnancy", snap.GetActivePregnancy())
	if err != nil {
		return parsedFemaleContext{}, err
	}
	history, err := fromProtoPregnancies(snap.GetObstetricHistory())
	if err != nil {
		return parsedFemaleContext{}, err
	}

	cyclePregnant := false
	if fr := snap.GetFemaleReproduction(); fr != nil {
		switch fr.GetCurrentCyclePhase() {
		case characterv1.OvarianCyclePhase_OVARIAN_CYCLE_PHASE_PREGNANT,
			characterv1.OvarianCyclePhase_OVARIAN_CYCLE_PHASE_POSTPARTUM_RECOVERY,
			characterv1.OvarianCyclePhase_OVARIAN_CYCLE_PHASE_POST_LOSS_RECOVERY:
			cyclePregnant = true
		}
	}

	return parsedFemaleContext{
		activePregnancy:               activePreg,
		obstetricHistory:              history,
		activeReappearancePregnancyID: reappID,
		cycleIndicatesPregnant:        cyclePregnant,
	}, nil
}

func parseDependencies(deps []*attributev1.DependencyAttributeValue) (parsedDependencies, error) {
	var out parsedDependencies
	for _, dep := range deps {
		if dep == nil {
			continue
		}
		switch strings.TrimSpace(dep.GetAttributeKey()) {
		case biologicalAgeDependencyKey:
			if out.bioAge != nil {
				return parsedDependencies{}, fmt.Errorf("%w: duplicate %s dependency_values entry", domain.ErrInvalidArgument, biologicalAgeDependencyKey)
			}
			parsed, err := decodeBiologicalAgeDependency(dep)
			if err != nil {
				return parsedDependencies{}, err
			}
			out.bioAge = parsed
		case heightDependencyKey:
			if out.height != nil {
				return parsedDependencies{}, fmt.Errorf("%w: duplicate %s dependency_values entry", domain.ErrInvalidArgument, heightDependencyKey)
			}
			parsed, err := decodeHeightDependency(dep)
			if err != nil {
				return parsedDependencies{}, err
			}
			out.height = parsed
		case weightAdjustmentDependencyKey:
			if out.weightAdj != nil {
				return parsedDependencies{}, fmt.Errorf("%w: duplicate %s dependency_values entry", domain.ErrInvalidArgument, weightAdjustmentDependencyKey)
			}
			parsed, err := decodeWeightAdjustmentDependency(dep)
			if err != nil {
				return parsedDependencies{}, err
			}
			out.weightAdj = parsed
		}
	}
	return out, nil
}

func decodeBiologicalAgeDependency(dep *attributev1.DependencyAttributeValue) (*domain.BiologicalAgeDependency, error) {
	out := &domain.BiologicalAgeDependency{}
	fields := dep.GetStructuredData().GetFields()

	stageFromStr, err := parseDepStageString(fields)
	if err != nil {
		return nil, err
	}
	stageFromEnum, err := parseDepStageEnum(fields)
	if err != nil {
		return nil, err
	}
	if stageFromStr != "" && stageFromEnum != "" && stageFromStr != stageFromEnum {
		return nil, fmt.Errorf("%w: %s developmental_stage %q disagrees with developmental_stage_enum %q",
			domain.ErrInvalidArgument, biologicalAgeDependencyKey, stageFromStr, stageFromEnum)
	}
	if stageFromStr != "" {
		out.DevelopmentalStage = stageFromStr
	} else {
		out.DevelopmentalStage = stageFromEnum
	}

	if out.AgeYearsDecimal, err = parseOptionalStructNumberOrFallback(fields, biologicalAgeDependencyKey, "age_years_decimal", dep); err != nil {
		return nil, err
	}
	if out.IsBorn, err = parseOptionalStructBool(fields, biologicalAgeDependencyKey, "is_born"); err != nil {
		return nil, err
	}
	if out.IsDeceased, err = parseOptionalStructBool(fields, biologicalAgeDependencyKey, "is_deceased"); err != nil {
		return nil, err
	}
	if out.IsPrenatalLoss, err = parseOptionalStructBool(fields, biologicalAgeDependencyKey, "is_prenatal_loss"); err != nil {
		return nil, err
	}
	if out.EffectiveLifecycleState, err = parseDepLifecycleString(fields); err != nil {
		return nil, err
	}

	return out, nil
}

func decodeHeightDependency(dep *attributev1.DependencyAttributeValue) (*domain.HeightDependency, error) {
	fields := dep.GetStructuredData().GetFields()
	h, err := parseOptionalStructNumberOrFallback(fields, heightDependencyKey, "height_cm", dep)
	if err != nil {
		return nil, err
	}
	return &domain.HeightDependency{HeightCM: h}, nil
}

func decodeWeightAdjustmentDependency(dep *attributev1.DependencyAttributeValue) (*domain.WeightAdjustmentInput, error) {
	fields := dep.GetStructuredData().GetFields()
	if len(fields) == 0 {
		return nil, fmt.Errorf("%w: %s structured_data is required", domain.ErrInvalidArgument, weightAdjustmentDependencyKey)
	}

	prevW, err := parseRequiredStructNumber(fields, weightAdjustmentDependencyKey, "previous_weight_kg")
	if err != nil {
		return nil, err
	}
	newWPtr, err := parseOptionalStructNumberOrFallback(fields, weightAdjustmentDependencyKey, "new_weight_kg", dep)
	if err != nil {
		return nil, err
	}
	if newWPtr == nil {
		return nil, fmt.Errorf("%w: %s new_weight_kg is required", domain.ErrInvalidArgument, weightAdjustmentDependencyKey)
	}
	adjTime, err := parseRequiredStructTimestamp(fields, weightAdjustmentDependencyKey, "adjusted_at_sim")
	if err != nil {
		return nil, err
	}

	adjID, groupID, gmID, err := parseAdjustmentUUIDFields(fields)
	if err != nil {
		return nil, err
	}
	reason, changeSource, originMode, adjCount, err := parseAdjustmentMetadataFields(fields)
	if err != nil {
		return nil, err
	}

	return &domain.WeightAdjustmentInput{
		AdjustedAtSim:        adjTime,
		AdjustmentID:         adjID,
		GroupID:              groupID,
		AdjustedByGMID:       gmID,
		Reason:               reason,
		ChangeSource:         changeSource,
		OriginSimulationMode: originMode,
		PreviousWeightKG:     prevW,
		NewWeightKG:          *newWPtr,
		AdjustmentCount:      adjCount,
	}, nil
}

func parseAdjustmentUUIDFields(fields map[string]*structpb.Value) (adjID, groupID, gmID string, err error) {
	rawAdjID, err := parseOptionalStructString(fields, weightAdjustmentDependencyKey, "adjustment_id")
	if err != nil {
		return "", "", "", err
	}
	if rawAdjID != "" {
		parsed, pErr := uuid.Parse(rawAdjID)
		if pErr != nil {
			return "", "", "", fmt.Errorf("%w: %s adjustment_id: %w", domain.ErrInvalidArgument, weightAdjustmentDependencyKey, pErr)
		}
		adjID = parsed.String()
	}

	rawGroupID, err := parseOptionalStructString(fields, weightAdjustmentDependencyKey, "group_id")
	if err != nil {
		return "", "", "", err
	}
	if rawGroupID != "" {
		parsed, pErr := uuid.ParseGroupID(rawGroupID)
		if pErr != nil {
			return "", "", "", fmt.Errorf("%w: %s group_id: %w", domain.ErrInvalidArgument, weightAdjustmentDependencyKey, pErr)
		}
		groupID = parsed.String()
	}

	rawGMID, err := parseOptionalStructString(fields, weightAdjustmentDependencyKey, "adjusted_by_gm_id")
	if err != nil {
		return "", "", "", err
	}
	if rawGMID != "" {
		parsed, pErr := uuid.ParseUserID(rawGMID)
		if pErr != nil {
			return "", "", "", fmt.Errorf("%w: %s adjusted_by_gm_id: %w", domain.ErrInvalidArgument, weightAdjustmentDependencyKey, pErr)
		}
		gmID = parsed.String()
	}
	return adjID, groupID, gmID, nil
}

func parseAdjustmentMetadataFields(fields map[string]*structpb.Value) (
	reason string,
	changeSource string,
	originMode domain.SimulationMode,
	adjCount int,
	err error,
) {
	reason, err = parseOptionalStructString(fields, weightAdjustmentDependencyKey, "reason")
	if err != nil {
		return "", "", "", 0, err
	}
	changeSource, err = parseOptionalStructString(fields, weightAdjustmentDependencyKey, "change_source")
	if err != nil {
		return "", "", "", 0, err
	}
	rawOrigin, err := parseOptionalStructString(fields, weightAdjustmentDependencyKey, "origin_simulation_mode")
	if err != nil {
		return "", "", "", 0, err
	}
	originMode = domain.SimulationMode(rawOrigin)

	rawCount, ok := fields["adjustment_count"]
	if ok && rawCount != nil {
		if _, isNum := rawCount.GetKind().(*structpb.Value_NumberValue); !isNum {
			return "", "", "", 0, fmt.Errorf("%w: %s adjustment_count must be a number", domain.ErrInvalidArgument, weightAdjustmentDependencyKey)
		}
		num := rawCount.GetNumberValue()
		if math.IsNaN(num) || math.IsInf(num, 0) || math.Trunc(num) != num || num < 0 || num > 100000 {
			return "", "", "", 0, fmt.Errorf("%w: %s adjustment_count %v is out of range", domain.ErrInvalidArgument, weightAdjustmentDependencyKey, num)
		}
		adjCount = int(num)
	}
	return reason, changeSource, originMode, adjCount, nil
}

func parseDepStageString(fields map[string]*structpb.Value) (domain.DevelopmentalStage, error) {
	s, err := parseOptionalStructString(fields, biologicalAgeDependencyKey, "developmental_stage")
	if err != nil {
		return "", err
	}
	return domain.DevelopmentalStage(s), nil
}

func parseDepStageEnum(fields map[string]*structpb.Value) (domain.DevelopmentalStage, error) {
	raw, ok := fields["developmental_stage_enum"]
	if !ok || raw == nil {
		return "", nil
	}
	if _, isNum := raw.GetKind().(*structpb.Value_NumberValue); !isNum {
		return "", fmt.Errorf("%w: %s developmental_stage_enum must be a number", domain.ErrInvalidArgument, biologicalAgeDependencyKey)
	}
	num := raw.GetNumberValue()
	if math.IsNaN(num) || math.IsInf(num, 0) || math.Trunc(num) != num || num < 0 || num > 7 {
		return "", fmt.Errorf("%w: %s developmental_stage_enum %v is out of range", domain.ErrInvalidArgument, biologicalAgeDependencyKey, num)
	}
	return fromProtoDevelopmentalStage(attributev1.DevelopmentalStage(int32(num)))
}

func parseDepLifecycleString(fields map[string]*structpb.Value) (domain.LifecycleState, error) {
	s, err := parseOptionalStructString(fields, biologicalAgeDependencyKey, "effective_lifecycle_state")
	if err != nil {
		return "", err
	}
	return domain.LifecycleState(s), nil
}

func parseRequiredStructNumber(fields map[string]*structpb.Value, depKey, key string) (float64, error) {
	raw, ok := fields[key]
	if !ok || raw == nil {
		return 0, fmt.Errorf("%w: %s %s is required", domain.ErrInvalidArgument, depKey, key)
	}
	if _, isNum := raw.GetKind().(*structpb.Value_NumberValue); !isNum {
		return 0, fmt.Errorf("%w: %s %s must be a number", domain.ErrInvalidArgument, depKey, key)
	}
	return raw.GetNumberValue(), nil
}

func parseOptionalStructNumberOrFallback(
	fields map[string]*structpb.Value,
	depKey, key string,
	dep *attributev1.DependencyAttributeValue,
) (*float64, error) {
	if raw, ok := fields[key]; ok && raw != nil {
		if _, isNum := raw.GetKind().(*structpb.Value_NumberValue); !isNum {
			return nil, fmt.Errorf("%w: %s %s must be a number", domain.ErrInvalidArgument, depKey, key)
		}
		v := raw.GetNumberValue()
		return &v, nil
	}
	if dep.NumericValue != nil {
		v := dep.GetNumericValue()
		return &v, nil
	}
	return nil, nil
}

func parseRequiredStructTimestamp(fields map[string]*structpb.Value, depKey, key string) (time.Time, error) {
	raw, err := parseOptionalStructString(fields, depKey, key)
	if err != nil {
		return time.Time{}, err
	}
	if raw == "" {
		return time.Time{}, fmt.Errorf("%w: %s %s is required", domain.ErrInvalidArgument, depKey, key)
	}
	parsed, pErr := time.Parse(time.RFC3339Nano, raw)
	if pErr != nil {
		return time.Time{}, fmt.Errorf("%w: %s %s must be RFC3339 timestamp: %w", domain.ErrInvalidArgument, depKey, key, pErr)
	}
	return parsed.UTC(), nil
}

func parseOptionalStructString(fields map[string]*structpb.Value, depKey, key string) (string, error) {
	raw, ok := fields[key]
	if !ok || raw == nil {
		return "", nil
	}
	if _, isStr := raw.GetKind().(*structpb.Value_StringValue); !isStr {
		return "", fmt.Errorf("%w: %s %s must be a string", domain.ErrInvalidArgument, depKey, key)
	}
	return strings.TrimSpace(raw.GetStringValue()), nil
}

func parseOptionalStructBool(fields map[string]*structpb.Value, depKey, key string) (*bool, error) {
	raw, ok := fields[key]
	if !ok || raw == nil {
		return nil, nil
	}
	if _, isBool := raw.GetKind().(*structpb.Value_BoolValue); !isBool {
		return nil, fmt.Errorf("%w: %s %s must be a boolean", domain.ErrInvalidArgument, depKey, key)
	}
	v := raw.GetBoolValue()
	return &v, nil
}

func fromProtoOptionalPregnancy(field string, p *characterv1.PregnancyRecord) (*domain.PregnancyContext, error) {
	if p == nil {
		return nil, nil
	}
	pc, err := fromProtoPregnancy(field, p)
	if err != nil {
		return nil, err
	}
	return &pc, nil
}

func fromProtoPregnancies(items []*characterv1.PregnancyRecord) ([]domain.PregnancyContext, error) {
	if len(items) == 0 {
		return nil, nil
	}
	out := make([]domain.PregnancyContext, 0, len(items))
	for i, p := range items {
		if p == nil {
			continue
		}
		pc, err := fromProtoPregnancy(fmt.Sprintf("obstetric_history[%d]", i), p)
		if err != nil {
			return nil, err
		}
		out = append(out, pc)
	}
	return out, nil
}

func fromProtoPregnancy(field string, p *characterv1.PregnancyRecord) (domain.PregnancyContext, error) {
	pregID, err := parseOptionalUUIDString(field+".pregnancy_id", p.GetPregnancyId())
	if err != nil {
		return domain.PregnancyContext{}, err
	}
	startedAt, err := parseOptionalTimestamp(field+".started_at_sim", p.GetStartedAtSim())
	if err != nil {
		return domain.PregnancyContext{}, err
	}
	if startedAt == nil {
		return domain.PregnancyContext{}, fmt.Errorf("%w: %s.started_at_sim is required", domain.ErrInvalidArgument, field)
	}
	resolvedAt, err := parseOptionalTimestamp(field+".resolved_at_sim", p.GetResolvedAtSim())
	if err != nil {
		return domain.PregnancyContext{}, err
	}
	recoveryEnd, err := parseOptionalTimestamp(field+".recovery_end_sim", p.GetRecoveryEndSim())
	if err != nil {
		return domain.PregnancyContext{}, err
	}
	outcome, err := fromProtoPregnancyOutcome(field, p.GetOutcome())
	if err != nil {
		return domain.PregnancyContext{}, err
	}
	lossStage, err := fromProtoPrenatalLossStage(field, p.GetLossStage())
	if err != nil {
		return domain.PregnancyContext{}, err
	}

	return domain.PregnancyContext{
		StartedAtSim:            *startedAt,
		ResolvedAtSim:           resolvedAt,
		RecoveryEndSim:          recoveryEnd,
		PregnancyID:             pregID,
		Outcome:                 outcome,
		LossStage:               lossStage,
		IsMultipleGestation:     p.GetIsMultipleGestation(),
		IsClinicallyRecognized:  p.GetIsClinicallyRecognized(),
		IsReappearancePregnancy: p.GetIsReappearancePregnancy(),
	}, nil
}

func parseRequiredCharacterID(u *commonv1.Uuid) (uuid.CharacterID, error) {
	if u == nil || strings.TrimSpace(u.GetValue()) == "" {
		return uuid.CharacterID{}, fmt.Errorf("%w: character_id is required", domain.ErrInvalidArgument)
	}
	id, err := uuid.ParseCharacterID(u.GetValue())
	if err != nil {
		return uuid.CharacterID{}, fmt.Errorf("%w: character_id: %w", domain.ErrInvalidArgument, err)
	}
	return id, nil
}

func validateSnapshotIdentityID(reqCharID uuid.CharacterID, snapCharID *commonv1.Uuid) error {
	if snapCharID == nil || strings.TrimSpace(snapCharID.GetValue()) == "" {
		return nil
	}
	parsed, err := uuid.ParseCharacterID(snapCharID.GetValue())
	if err != nil {
		return fmt.Errorf("%w: context_snapshot.identity.character_id: %w", domain.ErrInvalidArgument, err)
	}
	if parsed != reqCharID {
		return fmt.Errorf("%w: context_snapshot.identity.character_id does not match request character_id", domain.ErrInvalidArgument)
	}
	return nil
}

func parseRequiredSimTick(tick *commonv1.SimTick) (time.Time, error) {
	if tick == nil || tick.GetSimTime() == nil {
		return time.Time{}, fmt.Errorf("%w: sim_tick.sim_time is required", domain.ErrInvalidArgument)
	}
	if err := tick.GetSimTime().CheckValid(); err != nil {
		return time.Time{}, fmt.Errorf("%w: sim_tick.sim_time: %w", domain.ErrInvalidArgument, err)
	}
	if _, err := parseOptionalGroupID("sim_tick.group_id", tick.GetGroupId()); err != nil {
		return time.Time{}, err
	}
	return tick.GetSimTime().AsTime().UTC(), nil
}

func parseOptionalUserID(field string, u *commonv1.Uuid) (uuid.UserID, error) {
	if u == nil || strings.TrimSpace(u.GetValue()) == "" {
		return uuid.UserID{}, nil
	}
	id, err := uuid.ParseUserID(u.GetValue())
	if err != nil {
		return uuid.UserID{}, fmt.Errorf("%w: %s: %w", domain.ErrInvalidArgument, field, err)
	}
	return id, nil
}

func parseOptionalGroupID(field string, u *commonv1.Uuid) (uuid.GroupID, error) {
	if u == nil || strings.TrimSpace(u.GetValue()) == "" {
		return uuid.GroupID{}, nil
	}
	id, err := uuid.ParseGroupID(u.GetValue())
	if err != nil {
		return uuid.GroupID{}, fmt.Errorf("%w: %s: %w", domain.ErrInvalidArgument, field, err)
	}
	return id, nil
}

func parseOptionalCorrelationID(u *commonv1.Uuid) (uuid.CorrelationID, error) {
	if u == nil || strings.TrimSpace(u.GetValue()) == "" {
		return uuid.CorrelationID{}, nil
	}
	id, err := uuid.ParseCorrelationID(u.GetValue())
	if err != nil {
		return uuid.CorrelationID{}, fmt.Errorf("%w: correlation_id: %w", domain.ErrInvalidArgument, err)
	}
	return id, nil
}

func parseOptionalUUIDString(field string, u *commonv1.Uuid) (string, error) {
	if u == nil || strings.TrimSpace(u.GetValue()) == "" {
		return "", nil
	}
	parsed, err := uuid.Parse(u.GetValue())
	if err != nil {
		return "", fmt.Errorf("%w: %s: %w", domain.ErrInvalidArgument, field, err)
	}
	return parsed.String(), nil
}

func parseOptionalTimestamp(field string, ts *timestamppb.Timestamp) (*time.Time, error) {
	if ts == nil {
		return nil, nil
	}
	if err := ts.CheckValid(); err != nil {
		return nil, fmt.Errorf("%w: %s: %w", domain.ErrInvalidArgument, field, err)
	}
	t := ts.AsTime().UTC()
	return &t, nil
}

func fromProtoSimDate(d *commonv1.SimDate) *domain.SimDate {
	if d == nil {
		return nil
	}
	sd := domain.SimDate{
		Year:  int(d.GetYear()),
		Month: int(d.GetMonth()),
		Day:   int(d.GetDay()),
	}
	return &sd
}

func fromProtoGender(g characterv1.Gender) (domain.Gender, error) {
	switch g {
	case characterv1.Gender_GENDER_FEMALE:
		return domain.GenderFemale, nil
	case characterv1.Gender_GENDER_MALE:
		return domain.GenderMale, nil
	default:
		return "", fmt.Errorf("%w: unsupported gender %v", domain.ErrInvalidArgument, g)
	}
}

func fromProtoLifecycleState(st characterv1.LifecycleState) (domain.LifecycleState, error) {
	switch st {
	case characterv1.LifecycleState_LIFECYCLE_STATE_CONCEIVED:
		return domain.LifecycleConceived, nil
	case characterv1.LifecycleState_LIFECYCLE_STATE_GESTATING:
		return domain.LifecycleGestating, nil
	case characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE:
		return domain.LifecycleAlive, nil
	case characterv1.LifecycleState_LIFECYCLE_STATE_DECEASED:
		return domain.LifecycleDeceased, nil
	default:
		return "", fmt.Errorf("%w: unsupported lifecycle_state %v", domain.ErrInvalidArgument, st)
	}
}

func resolveDiscoveryMode(reqMode, snapMode characterv1.DiscoveryMode) (domain.DiscoveryMode, error) {
	mode := reqMode
	if mode == characterv1.DiscoveryMode_DISCOVERY_MODE_UNSPECIFIED {
		mode = snapMode
	}
	switch mode {
	case characterv1.DiscoveryMode_DISCOVERY_MODE_UNSPECIFIED,
		characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG:
		return domain.DiscoveryModeRealisticFog, nil
	case characterv1.DiscoveryMode_DISCOVERY_MODE_CLINICAL_TRANSPARENT:
		return domain.DiscoveryModeClinicalTransparent, nil
	default:
		return "", fmt.Errorf("%w: unsupported discovery_mode %v", domain.ErrInvalidArgument, mode)
	}
}

func fromProtoSimulationMode(mode characterv1.SimulationMode) (domain.SimulationMode, error) {
	switch mode {
	case characterv1.SimulationMode_SIMULATION_MODE_UNSPECIFIED:
		return "", nil
	case characterv1.SimulationMode_SIMULATION_MODE_LIVE_PRIMARY:
		return domain.SimulationModeLivePrimary, nil
	case characterv1.SimulationMode_SIMULATION_MODE_REPLAY_IMMUTABLE:
		return domain.SimulationModeReplayImmutable, nil
	default:
		return "", fmt.Errorf("%w: unsupported simulation_mode %v", domain.ErrInvalidArgument, mode)
	}
}

func fromProtoMuscleCondition(hp *characterv1.HealthProfileSnapshot) (domain.MuscleCondition, error) {
	if hp == nil {
		return "", nil
	}
	switch hp.GetMuscleCondition() {
	case characterv1.MuscleCondition_MUSCLE_CONDITION_UNSPECIFIED:
		return "", nil
	case characterv1.MuscleCondition_MUSCLE_CONDITION_WEAK:
		return domain.MuscleConditionWeak, nil
	case characterv1.MuscleCondition_MUSCLE_CONDITION_NORMAL:
		return domain.MuscleConditionNormal, nil
	case characterv1.MuscleCondition_MUSCLE_CONDITION_SPORTY:
		return domain.MuscleConditionSporty, nil
	case characterv1.MuscleCondition_MUSCLE_CONDITION_BODY_BUILDER:
		return domain.MuscleConditionBodyBuilder, nil
	default:
		return "", fmt.Errorf("%w: unsupported muscle_condition %v", domain.ErrInvalidArgument, hp.GetMuscleCondition())
	}
}

func fromProtoPregnancyOutcome(field string, o characterv1.PregnancyOutcome) (domain.PregnancyOutcome, error) {
	switch o {
	case characterv1.PregnancyOutcome_PREGNANCY_OUTCOME_UNSPECIFIED:
		return "", nil
	case characterv1.PregnancyOutcome_PREGNANCY_OUTCOME_ONGOING:
		return domain.PregnancyOutcomeOngoing, nil
	case characterv1.PregnancyOutcome_PREGNANCY_OUTCOME_LIVE_BIRTH:
		return domain.PregnancyOutcomeLiveBirth, nil
	case characterv1.PregnancyOutcome_PREGNANCY_OUTCOME_PRENATAL_LOSS:
		return domain.PregnancyOutcomePrenatalLoss, nil
	default:
		return "", fmt.Errorf("%w: %s unsupported outcome %v", domain.ErrInvalidArgument, field, o)
	}
}

func fromProtoPrenatalLossStage(field string, ls characterv1.PrenatalLossStage) (domain.PrenatalLossStage, error) {
	switch ls {
	case characterv1.PrenatalLossStage_PRENATAL_LOSS_STAGE_UNSPECIFIED:
		return "", nil
	case characterv1.PrenatalLossStage_PRENATAL_LOSS_STAGE_PRE_IMPLANTATION_LOSS:
		return domain.PrenatalLossPreImplantation, nil
	case characterv1.PrenatalLossStage_PRENATAL_LOSS_STAGE_EARLY_MISCARRIAGE:
		return domain.PrenatalLossEarlyMiscarriage, nil
	case characterv1.PrenatalLossStage_PRENATAL_LOSS_STAGE_LATE_MISCARRIAGE:
		return domain.PrenatalLossLateMiscarriage, nil
	case characterv1.PrenatalLossStage_PRENATAL_LOSS_STAGE_STILLBIRTH:
		return domain.PrenatalLossStillbirth, nil
	default:
		return "", fmt.Errorf("%w: %s unsupported loss_stage %v", domain.ErrInvalidArgument, field, ls)
	}
}

func fromProtoDevelopmentalStage(stage attributev1.DevelopmentalStage) (domain.DevelopmentalStage, error) {
	switch stage {
	case attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_UNSPECIFIED:
		return domain.StageUnspecified, nil
	case attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_PRENATAL:
		return domain.StagePrenatal, nil
	case attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_NEWBORN:
		return domain.StageNewborn, nil
	case attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_INFANT:
		return domain.StageInfant, nil
	case attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_CHILD:
		return domain.StageChild, nil
	case attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_ADOLESCENT:
		return domain.StageAdolescent, nil
	case attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_ADULT:
		return domain.StageAdult, nil
	case attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_ELDER:
		return domain.StageElder, nil
	default:
		return "", fmt.Errorf("%w: unsupported developmental_stage %v", domain.ErrInvalidArgument, stage)
	}
}

func toProtoDevelopmentalStage(stage domain.DevelopmentalStage) attributev1.DevelopmentalStage {
	switch stage {
	case domain.StagePrenatal:
		return attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_PRENATAL
	case domain.StageNewborn:
		return attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_NEWBORN
	case domain.StageInfant:
		return attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_INFANT
	case domain.StageChild:
		return attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_CHILD
	case domain.StageAdolescent:
		return attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_ADOLESCENT
	case domain.StageAdult:
		return attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_ADULT
	case domain.StageElder:
		return attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_ELDER
	default:
		return attributev1.DevelopmentalStage_DEVELOPMENTAL_STAGE_UNSPECIFIED
	}
}

func buildStructuredPayload(res domain.WeightResult) (*structpb.Struct, error) {
	fields := map[string]any{
		"effective_lifecycle_state":                string(res.EffectiveLifecycle),
		"developmental_stage":                      string(res.DevelopmentalStage),
		"developmental_stage_enum":                 int32(toProtoDevelopmentalStage(res.DevelopmentalStage)),
		"gender":                                   string(res.Gender),
		"weight_phase":                             string(res.WeightPhase),
		"discovery_mode":                           string(res.DiscoveryMode),
		"simulation_mode":                          string(res.SimulationMode),
		"weight_lock_state":                        string(res.LockState),
		"manual_weight_adjustment_allowed":         res.ManualWeightAdjustmentAllowed,
		"reappearance_pregnancy_write_window_open": res.ReappearancePregnancyWriteWindowOpen,
		"age_source":                               string(res.AgeSource),
		"weight_source":                            string(res.WeightSource),
		"is_born":                                  res.IsBorn,
		"is_deceased":                              res.IsDeceased,
		"is_prenatal_loss":                         res.IsPrenatalLoss,
		"is_immutable_replay":                      res.IsImmutableReplay,
		"reference_curve_version":                  domain.ReferenceCurveVersion,
	}

	if res.Applicable {
		fields["weight_kg"] = res.WeightKG
		fields["age_years_decimal"] = res.AgeYearsDecimal
		fields["z_score"] = res.ZScore
		fields["weight_percentile"] = res.WeightPercentile
		fields["weight_band"] = string(res.WeightBand)
		fields["reference_median_kg"] = res.ReferenceMedianKG
		fields["reference_p5_kg"] = res.ReferenceP5KG
		fields["reference_p95_kg"] = res.ReferenceP95KG
		fields["height_calibrated"] = res.HeightCalibrated
		fields["weight_capped_at_death"] = res.WeightCappedAtDeath
		fields["gestational_attribution_revealed"] = res.GestationalAttributionRevealed
		fields["has_gm_weight_adjustment"] = res.HasGMAdjustment

		if res.ReferenceHeightCM != nil {
			fields["reference_height_cm"] = *res.ReferenceHeightCM
		}
		if res.GestationalAttributionRevealed && res.Gestational != nil {
			fields["gestational_context"] = buildGestationalPayload(res.Gestational)
		}
		if res.GMAdjustment != nil {
			fields["weight_adjustment_provenance"] = buildAdjustmentPayload(res.GMAdjustment)
		}
	}

	st, err := structpb.NewStruct(fields)
	if err != nil {
		return nil, fmt.Errorf("encode structured weight payload: %w", err)
	}
	return st, nil
}

func buildGestationalPayload(g *domain.GestationalWeightContext) map[string]any {
	m := map[string]any{
		"obstetric_phase":                   string(g.ObstetricPhase),
		"outcome":                           string(g.Outcome),
		"gestational_weeks":                 g.GestationalWeeks,
		"trimester":                         g.Trimester,
		"gestational_delta_kg":              g.GestationalDeltaKG,
		"estimated_pre_pregnancy_weight_kg": g.EstimatedPrePregnancyWeightKG,
		"expected_gain_min_kg":              g.ExpectedGainMinKG,
		"expected_gain_max_kg":              g.ExpectedGainMaxKG,
		"is_multiple_gestation":             g.IsMultipleGestation,
		"is_clinically_recognized":          g.IsClinicallyRecognized,
		"is_reappearance_pregnancy":         g.IsReappearancePregnancy,
	}
	if g.PregnancyID != "" {
		m["pregnancy_id"] = g.PregnancyID
	}
	if g.LossStage != "" {
		m["loss_stage"] = string(g.LossStage)
	}
	if g.ObstetricPhase == domain.WeightPhasePostpartumRecovery || g.ObstetricPhase == domain.WeightPhasePostLossRecovery {
		m["recovery_progress_pct"] = g.RecoveryProgressPct
	}
	return m
}

func buildAdjustmentPayload(adj *domain.WeightAdjustmentMarker) map[string]any {
	m := map[string]any{
		"change_source":              adj.ChangeSource,
		"origin_simulation_mode":     string(adj.OriginSimulationMode),
		"previous_weight_kg":         adj.PreviousWeightKG,
		"new_weight_kg":              adj.NewWeightKG,
		"delta_kg":                   adj.DeltaKG,
		"delta_pct":                  adj.DeltaPct,
		"adjusted_at_sim":            adj.AdjustedAtSim.UTC().Format(time.RFC3339),
		"adjustment_count":           adj.AdjustmentCount,
		"active_at_sim_tick":         adj.ActiveAtSimTick,
		"superseded_by_later_tick":   adj.SupersededByLaterTick,
		"locked_by_replay_immutable": adj.LockedByReplayImmutable,
	}
	if adj.AdjustmentID != "" {
		m["adjustment_id"] = adj.AdjustmentID
	}
	if adj.GroupID != "" {
		m["group_id"] = adj.GroupID
	}
	if adj.AdjustedByGMID != "" {
		m["adjusted_by_gm_id"] = adj.AdjustedByGMID
	}
	if adj.Reason != "" {
		m["reason"] = adj.Reason
	}
	return m
}
