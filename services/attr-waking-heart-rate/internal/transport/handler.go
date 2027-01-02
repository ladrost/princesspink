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
	"github.com/ladrost/princesspink/services/attr-waking-heart-rate/internal/domain"
	"github.com/ladrost/princesspink/services/attr-waking-heart-rate/internal/service"
)

const (
	biologicalAgeDependencyKey = "attr-biological-age"
	heartHealthDependencyKey   = "attr-heart-health"
	rpLifestyleDependencyKey   = "rp-lifestyle-profile"
)

// calculatorHandler implements [attributev1.AttributeCalculatorServiceServer].
type calculatorHandler struct {
	attributev1.UnimplementedAttributeCalculatorServiceServer
	calc *service.Calculator
}

type parsedDependencies struct {
	bioAge      *domain.BiologicalAgeDependency
	heartHealth *domain.HeartHealthDependency
	training    *domain.RolePlayTrainingInput
}

type parsedFemaleContext struct {
	activePregnancy               *domain.PregnancyContext
	activeReappearancePregnancyID string
	cycleIndicatesPregnant        bool
}

// Calculate validates incoming UUIDv7, identity, CHARACTER_HEALTH_PROFILE
// snapshot, obstetric, medication, active role-play training state, and
// upstream attr-biological-age / attr-heart-health dependency fields, invokes
// [service.Calculator.Calculate], and projects the canonical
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

	gender, lifecycle, discovery, simMode, err := parseSnapshotEnums(req, snap, ident)
	if err != nil {
		return service.CalculateParams{}, err
	}

	conceivedAt, err := parseOptionalTimestamp("conceived_at_sim", ident.GetConceivedAtSim())
	if err != nil {
		return service.CalculateParams{}, err
	}

	healthProf, err := parseHealthProfile(snap.GetHealth())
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

	hasActiveViagra := hasActiveDrugAtTick(snap.GetMedicalDrugs(), characterv1.MedicalDrugCode_MEDICAL_DRUG_CODE_VIAGRA, simTime)

	isImmutableReplay := req.GetIsImmutableReplay() ||
		snap.GetIsImmutableReplay() ||
		snap.GetSimulationMode() == characterv1.SimulationMode_SIMULATION_MODE_REPLAY_IMMUTABLE ||
		ident.GetLifeSimulationStatus() == characterv1.LifeSimulationStatus_LIFE_SIMULATION_STATUS_COMPLETED

	return service.CalculateParams{
		CharacterID:   charID,
		ViewerUserID:  viewerID,
		GroupID:       groupID,
		CorrelationID: corrID,
		Input: domain.WakingHeartRateInput{
			SimTime:                           simTime,
			ConceivedAtSim:                    conceivedAt,
			DateOfBirth:                       fromProtoSimDate(ident.GetDateOfBirth()),
			DateOfDeath:                       fromProtoSimDate(ident.GetDateOfDeath()),
			BiologicalAge:                     deps.bioAge,
			HeartHealthDep:                    deps.heartHealth,
			HealthProfile:                     healthProf,
			TrainingState:                     deps.training,
			ActivePregnancy:                   femaleCtx.activePregnancy,
			ActiveReappearancePregnancyID:     femaleCtx.activeReappearancePregnancyID,
			Gender:                            gender,
			LifecycleState:                    lifecycle,
			DiscoveryMode:                     discovery,
			SimulationMode:                    simMode,
			HasActiveViagra:                   hasActiveViagra,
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
	error,
) {
	gender, err := fromProtoGender(ident.GetGender())
	if err != nil {
		return "", "", "", "", err
	}
	lifecycle, err := fromProtoLifecycleState(ident.GetLifecycleState())
	if err != nil {
		return "", "", "", "", err
	}
	discovery, err := resolveDiscoveryMode(req.GetDiscoveryMode(), snap.GetDiscoveryMode())
	if err != nil {
		return "", "", "", "", err
	}
	simMode, err := fromProtoSimulationMode(snap.GetSimulationMode())
	if err != nil {
		return "", "", "", "", err
	}
	return gender, lifecycle, discovery, simMode, nil
}

func parseHealthProfile(hp *characterv1.HealthProfileSnapshot) (*domain.HealthProfileInput, error) {
	if hp == nil {
		return nil, nil
	}
	updatedAt, err := parseOptionalTimestamp("health.updated_at_sim", hp.GetUpdatedAtSim())
	if err != nil {
		return nil, err
	}
	out := &domain.HealthProfileInput{
		UpdatedAtSim: updatedAt,
	}
	if out.HeartHealth, err = fromProtoHeartHealth(hp.GetHeartHealth()); err != nil {
		return nil, err
	}
	if out.SleepRecoveryQuality, err = fromProtoSleepRecovery(hp.GetSleepRecoveryQuality()); err != nil {
		return nil, err
	}
	if out.StressLevel, err = fromProtoStressLevel(hp.GetStressLevel()); err != nil {
		return nil, err
	}
	hr := float64(hp.GetWakingHeartRateBpm())
	if hr != 0 || math.IsNaN(hr) {
		out.WakingHeartRateBPM = &hr
	}
	return out, nil
}

func hasActiveDrugAtTick(drugs []*characterv1.ActiveMedicalDrug, code characterv1.MedicalDrugCode, simTime time.Time) bool {
	for _, d := range drugs {
		if d == nil || d.GetDrugCode() != code || !d.GetIsActive() {
			continue
		}
		if started := d.GetStartedAtSim(); started != nil && started.IsValid() && started.AsTime().UTC().After(simTime) {
			continue
		}
		if stopped := d.GetStoppedAtSim(); stopped != nil && stopped.IsValid() && !stopped.AsTime().UTC().After(simTime) {
			continue
		}
		return true
	}
	return false
}

func parseFemaleContext(gender domain.Gender, snap *characterv1.CharacterStateSnapshot) (parsedFemaleContext, error) {
	// Strictly drop female-only obstetric inputs for MALE characters as
	// defense-in-depth alongside domain-layer suppression.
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
		case heartHealthDependencyKey:
			if out.heartHealth != nil {
				return parsedDependencies{}, fmt.Errorf("%w: duplicate %s dependency_values entry", domain.ErrInvalidArgument, heartHealthDependencyKey)
			}
			parsed, err := decodeHeartHealthDependency(dep)
			if err != nil {
				return parsedDependencies{}, err
			}
			out.heartHealth = parsed
		case rpLifestyleDependencyKey:
			if out.training != nil {
				return parsedDependencies{}, fmt.Errorf("%w: duplicate %s dependency_values entry", domain.ErrInvalidArgument, rpLifestyleDependencyKey)
			}
			parsed, err := decodeRPLifestyleDependency(dep)
			if err != nil {
				return parsedDependencies{}, err
			}
			out.training = parsed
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

func decodeHeartHealthDependency(dep *attributev1.DependencyAttributeValue) (*domain.HeartHealthDependency, error) {
	fields := dep.GetStructuredData().GetFields()
	tierStr, err := parseOptionalStructString(fields, heartHealthDependencyKey, "heart_health")
	if err != nil {
		return nil, err
	}
	if tierStr == "" && len(fields) == 0 {
		tierStr = normalizeHeartHealthDisplayValue(dep.GetValue())
	}

	tierEnum, err := parseHeartHealthDepEnum(fields)
	if err != nil {
		return nil, err
	}
	tierFromStr := domain.HeartHealth(strings.ToUpper(tierStr))
	if tierFromStr != "" && tierEnum != "" && tierFromStr != tierEnum {
		return nil, fmt.Errorf("%w: %s heart_health %q disagrees with heart_health_enum %q",
			domain.ErrInvalidArgument, heartHealthDependencyKey, tierFromStr, tierEnum)
	}
	resolvedTier := tierFromStr
	if resolvedTier == "" {
		resolvedTier = tierEnum
	}

	out := &domain.HeartHealthDependency{
		HeartHealth: resolvedTier,
	}
	if err = populateHeartHealthGuidanceDep(out, fields); err != nil {
		return nil, err
	}
	return out, nil
}

func normalizeHeartHealthDisplayValue(val string) string {
	switch strings.ToUpper(strings.TrimSpace(val)) {
	case "ILL":
		return string(domain.HeartHealthIll)
	case "HEALTHY (NOT SPORTY)", "HEALTHY_NOT_SPORTY":
		return string(domain.HeartHealthHealthyNotSporty)
	case "HEALTHY (NORMAL)", "HEALTHY_NORMAL":
		return string(domain.HeartHealthHealthyNormal)
	case "HEALTHY (SPORTY)", "HEALTHY_SPORTY":
		return string(domain.HeartHealthHealthySporty)
	default:
		return strings.TrimSpace(val)
	}
}

func parseHeartHealthDepEnum(fields map[string]*structpb.Value) (domain.HeartHealth, error) {
	raw, ok := fields["heart_health_enum"]
	if !ok || raw == nil {
		return "", nil
	}
	if _, isNum := raw.GetKind().(*structpb.Value_NumberValue); !isNum {
		return "", fmt.Errorf("%w: %s heart_health_enum must be a number", domain.ErrInvalidArgument, heartHealthDependencyKey)
	}
	num := raw.GetNumberValue()
	if math.IsNaN(num) || math.IsInf(num, 0) || math.Trunc(num) != num || num < 0 || num > 4 {
		return "", fmt.Errorf("%w: %s heart_health_enum %v is out of range", domain.ErrInvalidArgument, heartHealthDependencyKey, num)
	}
	return fromProtoHeartHealth(characterv1.HeartHealth(int32(num)))
}

func populateHeartHealthGuidanceDep(dst *domain.HeartHealthDependency, fields map[string]*structpb.Value) error {
	raw, ok := fields["waking_heart_rate_guidance"]
	if !ok || raw == nil {
		return nil
	}
	sub := raw.GetStructValue()
	if sub == nil {
		return fmt.Errorf("%w: %s waking_heart_rate_guidance must be a struct", domain.ErrInvalidArgument, heartHealthDependencyKey)
	}
	gf := sub.GetFields()

	trend, err := parseOptionalStructString(gf, heartHealthDependencyKey, "training_hr_trend")
	if err != nil {
		return err
	}
	dst.TrainingHRTrend = trend

	minBPM, err := parseOptionalStructInt32(gf, heartHealthDependencyKey, "expected_min_bpm")
	if err != nil {
		return err
	}
	maxBPM, err := parseOptionalStructInt32(gf, heartHealthDependencyKey, "expected_max_bpm")
	if err != nil {
		return err
	}
	midBPM, err := parseOptionalStructInt32(gf, heartHealthDependencyKey, "target_midpoint_bpm")
	if err != nil {
		return err
	}
	if minBPM != nil && maxBPM != nil {
		dst.HasWakingHRGuidance = true
		dst.ExpectedMinBPM = *minBPM
		dst.ExpectedMaxBPM = *maxBPM
		if midBPM != nil {
			dst.TargetMidpointBPM = *midBPM
		}
	}
	instab, err := parseOptionalStructBool(gf, heartHealthDependencyKey, "baseline_instability_flag")
	if err != nil {
		return err
	}
	if instab != nil {
		dst.BaselineInstability = *instab
	}
	if _, hasGestMin := gf["gestational_elevation_expected_bpm_min"]; hasGestMin {
		dst.GestationalLoadShown = true
	}
	return nil
}

func decodeRPLifestyleDependency(dep *attributev1.DependencyAttributeValue) (*domain.RolePlayTrainingInput, error) {
	fields := dep.GetStructuredData().GetFields()
	if len(fields) == 0 && strings.TrimSpace(dep.GetValue()) == "" {
		return nil, fmt.Errorf("%w: %s structured_data or value is required", domain.ErrInvalidArgument, rpLifestyleDependencyKey)
	}

	rawLevel, err := parseOptionalStructString(fields, rpLifestyleDependencyKey, "cardio_training_level")
	if err != nil {
		return nil, err
	}
	if rawLevel == "" && len(fields) == 0 {
		rawLevel = strings.TrimSpace(dep.GetValue())
	}

	rawStatus, err := parseOptionalStructString(fields, rpLifestyleDependencyKey, "activity_status")
	if err != nil {
		return nil, err
	}

	weeklyMin, err := parseOptionalStructInt(fields, rpLifestyleDependencyKey, "weekly_cardio_minutes")
	if err != nil {
		return nil, err
	}
	consistency, err := parseOptionalStructNumber(fields, rpLifestyleDependencyKey, "training_consistency_pct")
	if err != nil {
		return nil, err
	}
	sustainedWeeks, err := parseOptionalStructInt(fields, rpLifestyleDependencyKey, "sustained_weeks")
	if err != nil {
		return nil, err
	}
	updatedAt, err := parseOptionalStructTimestamp(fields, rpLifestyleDependencyKey, "updated_at_sim")
	if err != nil {
		return nil, err
	}

	return &domain.RolePlayTrainingInput{
		UpdatedAtSim:           updatedAt,
		WeeklyCardioMinutes:    weeklyMin,
		TrainingConsistencyPct: consistency,
		SustainedWeeks:         sustainedWeeks,
		CardioTrainingLevel:    domain.CardioTrainingLevel(strings.ToUpper(rawLevel)),
		ActivityStatus:         domain.TrainingActivityStatus(strings.ToUpper(rawStatus)),
	}, nil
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

func parseOptionalStructNumber(fields map[string]*structpb.Value, depKey, key string) (*float64, error) {
	raw, ok := fields[key]
	if !ok || raw == nil {
		return nil, nil
	}
	if _, isNum := raw.GetKind().(*structpb.Value_NumberValue); !isNum {
		return nil, fmt.Errorf("%w: %s %s must be a number", domain.ErrInvalidArgument, depKey, key)
	}
	v := raw.GetNumberValue()
	return &v, nil
}

func parseOptionalStructInt(fields map[string]*structpb.Value, depKey, key string) (*int, error) {
	numPtr, err := parseOptionalStructNumber(fields, depKey, key)
	if err != nil || numPtr == nil {
		return nil, err
	}
	num := *numPtr
	if math.IsNaN(num) || math.IsInf(num, 0) || math.Trunc(num) != num {
		return nil, fmt.Errorf("%w: %s %s must be an integer", domain.ErrInvalidArgument, depKey, key)
	}
	v := int(num)
	return &v, nil
}

func parseOptionalStructInt32(fields map[string]*structpb.Value, depKey, key string) (*int32, error) {
	numPtr, err := parseOptionalStructNumber(fields, depKey, key)
	if err != nil || numPtr == nil {
		return nil, err
	}
	num := *numPtr
	if math.IsNaN(num) || math.IsInf(num, 0) || math.Trunc(num) != num || num < math.MinInt32 || num > math.MaxInt32 {
		return nil, fmt.Errorf("%w: %s %s must be an int32 integer", domain.ErrInvalidArgument, depKey, key)
	}
	v := int32(num)
	return &v, nil
}

func parseOptionalStructNumberOrFallback(
	fields map[string]*structpb.Value,
	depKey, key string,
	dep *attributev1.DependencyAttributeValue,
) (*float64, error) {
	v, err := parseOptionalStructNumber(fields, depKey, key)
	if err != nil || v != nil {
		return v, err
	}
	if dep.NumericValue != nil {
		num := dep.GetNumericValue()
		return &num, nil
	}
	return nil, nil
}

func parseOptionalStructTimestamp(fields map[string]*structpb.Value, depKey, key string) (*time.Time, error) {
	raw, err := parseOptionalStructString(fields, depKey, key)
	if err != nil || raw == "" {
		return nil, err
	}
	parsed, pErr := time.Parse(time.RFC3339Nano, raw)
	if pErr != nil {
		return nil, fmt.Errorf("%w: %s %s must be RFC3339 timestamp: %w", domain.ErrInvalidArgument, depKey, key, pErr)
	}
	t := parsed.UTC()
	return &t, nil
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
	pregID, err := parseOptionalUUIDString(field+".pregnancy_id", p.GetPregnancyId())
	if err != nil {
		return nil, err
	}
	startedAt, err := parseOptionalTimestamp(field+".started_at_sim", p.GetStartedAtSim())
	if err != nil {
		return nil, err
	}
	if startedAt == nil {
		return nil, fmt.Errorf("%w: %s.started_at_sim is required", domain.ErrInvalidArgument, field)
	}
	resolvedAt, err := parseOptionalTimestamp(field+".resolved_at_sim", p.GetResolvedAtSim())
	if err != nil {
		return nil, err
	}
	recoveryEnd, err := parseOptionalTimestamp(field+".recovery_end_sim", p.GetRecoveryEndSim())
	if err != nil {
		return nil, err
	}
	outcome, err := fromProtoPregnancyOutcome(field, p.GetOutcome())
	if err != nil {
		return nil, err
	}
	lossStage, err := fromProtoPrenatalLossStage(field, p.GetLossStage())
	if err != nil {
		return nil, err
	}
	return &domain.PregnancyContext{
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

func fromProtoHeartHealth(hh characterv1.HeartHealth) (domain.HeartHealth, error) {
	switch hh {
	case characterv1.HeartHealth_HEART_HEALTH_UNSPECIFIED:
		return "", nil
	case characterv1.HeartHealth_HEART_HEALTH_ILL:
		return domain.HeartHealthIll, nil
	case characterv1.HeartHealth_HEART_HEALTH_HEALTHY_NOT_SPORTY:
		return domain.HeartHealthHealthyNotSporty, nil
	case characterv1.HeartHealth_HEART_HEALTH_HEALTHY_NORMAL:
		return domain.HeartHealthHealthyNormal, nil
	case characterv1.HeartHealth_HEART_HEALTH_HEALTHY_SPORTY:
		return domain.HeartHealthHealthySporty, nil
	default:
		return "", fmt.Errorf("%w: unsupported heart_health %v", domain.ErrInvalidArgument, hh)
	}
}

func toProtoHeartHealth(hh domain.HeartHealth) characterv1.HeartHealth {
	switch hh {
	case domain.HeartHealthIll:
		return characterv1.HeartHealth_HEART_HEALTH_ILL
	case domain.HeartHealthHealthyNotSporty:
		return characterv1.HeartHealth_HEART_HEALTH_HEALTHY_NOT_SPORTY
	case domain.HeartHealthHealthyNormal:
		return characterv1.HeartHealth_HEART_HEALTH_HEALTHY_NORMAL
	case domain.HeartHealthHealthySporty:
		return characterv1.HeartHealth_HEART_HEALTH_HEALTHY_SPORTY
	default:
		return characterv1.HeartHealth_HEART_HEALTH_UNSPECIFIED
	}
}

func fromProtoSleepRecovery(s characterv1.SleepRecoveryQuality) (domain.SleepRecoveryQuality, error) {
	switch s {
	case characterv1.SleepRecoveryQuality_SLEEP_RECOVERY_QUALITY_UNSPECIFIED:
		return "", nil
	case characterv1.SleepRecoveryQuality_SLEEP_RECOVERY_QUALITY_POOR:
		return domain.SleepRecoveryPoor, nil
	case characterv1.SleepRecoveryQuality_SLEEP_RECOVERY_QUALITY_FAIR:
		return domain.SleepRecoveryFair, nil
	case characterv1.SleepRecoveryQuality_SLEEP_RECOVERY_QUALITY_GOOD:
		return domain.SleepRecoveryGood, nil
	case characterv1.SleepRecoveryQuality_SLEEP_RECOVERY_QUALITY_OPTIMAL:
		return domain.SleepRecoveryOptimal, nil
	default:
		return "", fmt.Errorf("%w: unsupported sleep_recovery_quality %v", domain.ErrInvalidArgument, s)
	}
}

func fromProtoStressLevel(s characterv1.StressLevel) (domain.StressLevel, error) {
	switch s {
	case characterv1.StressLevel_STRESS_LEVEL_UNSPECIFIED:
		return "", nil
	case characterv1.StressLevel_STRESS_LEVEL_LOW:
		return domain.StressLevelLow, nil
	case characterv1.StressLevel_STRESS_LEVEL_MODERATE:
		return domain.StressLevelModerate, nil
	case characterv1.StressLevel_STRESS_LEVEL_ELEVATED:
		return domain.StressLevelElevated, nil
	case characterv1.StressLevel_STRESS_LEVEL_HIGH:
		return domain.StressLevelHigh, nil
	default:
		return "", fmt.Errorf("%w: unsupported stress_level %v", domain.ErrInvalidArgument, s)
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

func buildStructuredPayload(res domain.WakingHeartRateResult) (*structpb.Struct, error) {
	fields := map[string]any{
		"effective_lifecycle_state": string(res.EffectiveLifecycle),
		"developmental_stage":       string(res.DevelopmentalStage),
		"developmental_stage_enum":  int32(toProtoDevelopmentalStage(res.DevelopmentalStage)),
		"gender":                    string(res.Gender),
		"discovery_mode":            string(res.DiscoveryMode),
		"simulation_mode":           string(res.SimulationMode),
		"waking_hr_lock_state":      string(res.LockState),
		"waking_hr_source":          string(res.WakingHRSource),
		"heart_health_source":       string(res.HeartHealthSource),
		"age_source":                string(res.AgeSource),
		"is_born":                   res.IsBorn,
		"is_deceased":               res.IsDeceased,
		"is_prenatal_loss":          res.IsPrenatalLoss,
		"is_immutable_replay":       res.IsImmutableReplay,
		"profile_missing":           res.ProfileMissing,
		"rp_training_mutable":       res.RPTrainingMutable,
		"reappearance_pregnancy_write_window_open": res.ReappearancePregnancyWriteWindowOpen,
		"gestational_elevation_revealed":           res.GestationalElevationRevealed,
		"reference_model_version":                  domain.ReferenceModelVersion,
	}

	if res.Applicable {
		fields["waking_heart_rate_bpm"] = res.WakingHeartRateBPM
		fields["baseline_non_pregnant_bpm"] = res.BaselineNonPregnantBPM
		fields["age_years_decimal"] = res.AgeYearsDecimal
		fields["heart_health"] = string(res.HeartHealth)
		fields["heart_health_enum"] = int32(toProtoHeartHealth(res.HeartHealth))
		fields["band_concordance"] = string(res.BandConcordance)
		fields["heart_health_band_match"] = string(res.HeartHealthBandMatch)
		fields["band_interpretation"] = res.BandInterpretation
		fields["vitality_hr_subscore"] = res.VitalityHRSubscore
		fields["waking_hr_capped_at_death"] = res.WakingHRCappedAtDeath
		fields["age_stage_ref_min_bpm"] = res.AgeStageBand.MinBPM
		fields["age_stage_ref_max_bpm"] = res.AgeStageBand.MaxBPM
		fields["age_stage_ref_label"] = res.AgeStageBand.Label
		fields["calibrated_min_bpm"] = res.CalibratedBand.MinBPM
		fields["calibrated_max_bpm"] = res.CalibratedBand.MaxBPM
		fields["calibrated_midpoint_bpm"] = res.CalibratedBand.MidpointBPM
		fields["effective_min_bpm"] = res.EffectiveBand.MinBPM
		fields["effective_max_bpm"] = res.EffectiveBand.MaxBPM
		fields["baseline_instability_flag"] = res.CalibratedBand.InstabilityFlag

		if res.ConditioningTrend != nil {
			fields["conditioning_trend"] = buildConditioningTrendPayload(res.ConditioningTrend)
		}
		if res.GestationalElevation != nil {
			fields["gestational_elevation"] = buildGestationalElevationPayload(res.GestationalElevation)
		}
	}

	st, err := structpb.NewStruct(fields)
	if err != nil {
		return nil, fmt.Errorf("encode structured waking heart rate payload: %w", err)
	}
	return st, nil
}

func buildConditioningTrendPayload(c *domain.ConditioningTrendContext) map[string]any {
	m := map[string]any{
		"trend":                           string(c.Trend),
		"projected_delta_bpm":             c.ProjectedDeltaBPM,
		"lifestyle_modifier_bpm":          c.LifestyleModifierBPM,
		"developmental_training_eligible": c.DevelopmentalTrainingEligible,
		"has_active_rp_training":          c.HasActiveRPTraining,
		"narrative":                       c.Narrative,
	}
	if c.CardioTrainingLevel != "" {
		m["cardio_training_level"] = string(c.CardioTrainingLevel)
	}
	if c.ActivityStatus != "" {
		m["activity_status"] = string(c.ActivityStatus)
	}
	if c.WeeklyCardioMinutes != nil {
		m["weekly_cardio_minutes"] = *c.WeeklyCardioMinutes
	}
	if c.TrainingConsistencyPct != nil {
		m["training_consistency_pct"] = *c.TrainingConsistencyPct
	}
	if c.SustainedWeeks != nil {
		m["sustained_weeks"] = *c.SustainedWeeks
	}
	if len(c.LifestyleCues) > 0 {
		cues := make([]any, len(c.LifestyleCues))
		for i, cue := range c.LifestyleCues {
			cues[i] = cue
		}
		m["lifestyle_cues"] = cues
	}
	return m
}

func buildGestationalElevationPayload(g *domain.GestationalElevationContext) map[string]any {
	m := map[string]any{
		"obstetric_phase":            string(g.ObstetricPhase),
		"outcome":                    string(g.Outcome),
		"gestational_weeks":          g.GestationalWeeks,
		"estimated_delta_bpm":        g.EstimatedDeltaBPM,
		"expected_elevation_min_bpm": g.ExpectedElevationMinBPM,
		"expected_elevation_max_bpm": g.ExpectedElevationMaxBPM,
		"is_multiple_gestation":      g.IsMultipleGestation,
		"is_clinically_recognized":   g.IsClinicallyRecognized,
		"is_reappearance_pregnancy":  g.IsReappearancePregnancy,
		"narrative":                  g.Narrative,
	}
	if g.PregnancyID != "" {
		m["pregnancy_id"] = g.PregnancyID
	}
	if g.Trimester > 0 {
		m["trimester"] = g.Trimester
	}
	if g.LossStage != "" {
		m["loss_stage"] = string(g.LossStage)
	}
	if g.ObstetricPhase != domain.ObstetricPhaseGestation {
		m["recovery_progress_pct"] = g.RecoveryProgressPct
	}
	return m
}
