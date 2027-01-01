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
	"github.com/ladrost/princesspink/services/attr-heart-health/internal/domain"
	"github.com/ladrost/princesspink/services/attr-heart-health/internal/service"
)

const (
	biologicalAgeDependencyKey = "attr-biological-age"
	rpLifestyleDependencyKey   = "rp-lifestyle-profile"
)

// calculatorHandler implements [attributev1.AttributeCalculatorServiceServer].
type calculatorHandler struct {
	attributev1.UnimplementedAttributeCalculatorServiceServer
	calc *service.Calculator
}

type parsedDependencies struct {
	bioAge   *domain.BiologicalAgeDependency
	training *domain.RolePlayTrainingInput
}

type parsedFemaleContext struct {
	activePregnancy               *domain.PregnancyContext
	activeReappearancePregnancyID string
	cycleIndicatesPregnant        bool
}

// Calculate validates incoming UUIDv7, identity, CHARACTER_HEALTH_PROFILE
// snapshot, obstetric, active role-play training state, and upstream
// attr-biological-age dependency fields, invokes [service.Calculator.Calculate],
// and projects the canonical AttributeCalculator response.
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
		Unit:              "",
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

	gender, lifecycle, discovery, simMode, nonO, err := parseSnapshotEnums(req, snap, ident)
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

	isImmutableReplay := req.GetIsImmutableReplay() ||
		snap.GetIsImmutableReplay() ||
		snap.GetSimulationMode() == characterv1.SimulationMode_SIMULATION_MODE_REPLAY_IMMUTABLE ||
		ident.GetLifeSimulationStatus() == characterv1.LifeSimulationStatus_LIFE_SIMULATION_STATUS_COMPLETED

	return service.CalculateParams{
		CharacterID:   charID,
		ViewerUserID:  viewerID,
		GroupID:       groupID,
		CorrelationID: corrID,
		Input: domain.HeartHealthInput{
			SimTime:                           simTime,
			ConceivedAtSim:                    conceivedAt,
			DateOfBirth:                       fromProtoSimDate(ident.GetDateOfBirth()),
			DateOfDeath:                       fromProtoSimDate(ident.GetDateOfDeath()),
			BiologicalAge:                     deps.bioAge,
			HealthProfile:                     healthProf,
			TrainingState:                     deps.training,
			ActivePregnancy:                   femaleCtx.activePregnancy,
			ActiveReappearancePregnancyID:     femaleCtx.activeReappearancePregnancyID,
			Gender:                            gender,
			LifecycleState:                    lifecycle,
			DiscoveryMode:                     discovery,
			SimulationMode:                    simMode,
			IsNonOBloodGroup:                  nonO,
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
	bool,
	error,
) {
	gender, err := fromProtoGender(ident.GetGender())
	if err != nil {
		return "", "", "", "", false, err
	}
	lifecycle, err := fromProtoLifecycleState(ident.GetLifecycleState())
	if err != nil {
		return "", "", "", "", false, err
	}
	discovery, err := resolveDiscoveryMode(req.GetDiscoveryMode(), snap.GetDiscoveryMode())
	if err != nil {
		return "", "", "", "", false, err
	}
	simMode, err := fromProtoSimulationMode(snap.GetSimulationMode())
	if err != nil {
		return "", "", "", "", false, err
	}
	nonO, err := isProtoNonOBloodType(ident.GetBloodType())
	if err != nil {
		return "", "", "", "", false, err
	}
	return gender, lifecycle, discovery, simMode, nonO, nil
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
	if err = populateHealthEnums(out, hp); err != nil {
		return nil, err
	}
	if hr := hp.GetWakingHeartRateBpm(); hr != 0 {
		v := float64(hr)
		out.WakingHeartRateBPM = &v
	}
	if vo2 := hp.GetVo2MaxMlKgMin(); vo2 != 0 {
		v := float64(vo2)
		out.VO2MaxMLKGMin = &v
	}
	if sys := hp.GetBloodPressureSystolicMmhg(); sys != 0 {
		v := sys
		out.BloodPressureSystolicMMHG = &v
	}
	if dia := hp.GetBloodPressureDiastolicMmhg(); dia != 0 {
		v := dia
		out.BloodPressureDiastolicMMHG = &v
	}
	return out, nil
}

func populateHealthEnums(dst *domain.HealthProfileInput, hp *characterv1.HealthProfileSnapshot) error {
	var err error
	if dst.HeartHealth, err = fromProtoHeartHealth(hp.GetHeartHealth()); err != nil {
		return err
	}
	if dst.RespiratoryHealth, err = fromProtoRespiratoryHealth(hp.GetRespiratoryHealth()); err != nil {
		return err
	}
	if dst.MuscleCondition, err = fromProtoMuscleCondition(hp.GetMuscleCondition()); err != nil {
		return err
	}
	if dst.MetabolicHealth, err = fromProtoMetabolicHealth(hp.GetMetabolicHealth()); err != nil {
		return err
	}
	if dst.ImmuneHealth, err = fromProtoImmuneHealth(hp.GetImmuneHealth()); err != nil {
		return err
	}
	if dst.SleepRecoveryQuality, err = fromProtoSleepRecovery(hp.GetSleepRecoveryQuality()); err != nil {
		return err
	}
	if dst.StressLevel, err = fromProtoStressLevel(hp.GetStressLevel()); err != nil {
		return err
	}
	return nil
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
		Outcome:                 outcome,
		LossStage:               lossStage,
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

func isProtoNonOBloodType(bt characterv1.BloodType) (bool, error) {
	switch bt {
	case characterv1.BloodType_BLOOD_TYPE_UNSPECIFIED,
		characterv1.BloodType_BLOOD_TYPE_O_POS,
		characterv1.BloodType_BLOOD_TYPE_O_NEG:
		return false, nil
	case characterv1.BloodType_BLOOD_TYPE_A_POS,
		characterv1.BloodType_BLOOD_TYPE_A_NEG,
		characterv1.BloodType_BLOOD_TYPE_B_POS,
		characterv1.BloodType_BLOOD_TYPE_B_NEG,
		characterv1.BloodType_BLOOD_TYPE_AB_POS,
		characterv1.BloodType_BLOOD_TYPE_AB_NEG:
		return true, nil
	default:
		return false, fmt.Errorf("%w: unsupported blood_type %v", domain.ErrInvalidArgument, bt)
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

func fromProtoRespiratoryHealth(r characterv1.RespiratoryHealth) (domain.RespiratoryHealth, error) {
	switch r {
	case characterv1.RespiratoryHealth_RESPIRATORY_HEALTH_UNSPECIFIED:
		return "", nil
	case characterv1.RespiratoryHealth_RESPIRATORY_HEALTH_IMPAIRED:
		return domain.RespiratoryImpaired, nil
	case characterv1.RespiratoryHealth_RESPIRATORY_HEALTH_BELOW_AVERAGE:
		return domain.RespiratoryBelowAverage, nil
	case characterv1.RespiratoryHealth_RESPIRATORY_HEALTH_NORMAL:
		return domain.RespiratoryNormal, nil
	case characterv1.RespiratoryHealth_RESPIRATORY_HEALTH_ATHLETIC:
		return domain.RespiratoryAthletic, nil
	default:
		return "", fmt.Errorf("%w: unsupported respiratory_health %v", domain.ErrInvalidArgument, r)
	}
}

func fromProtoMuscleCondition(m characterv1.MuscleCondition) (domain.MuscleCondition, error) {
	switch m {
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
		return "", fmt.Errorf("%w: unsupported muscle_condition %v", domain.ErrInvalidArgument, m)
	}
}

func fromProtoMetabolicHealth(m characterv1.MetabolicHealth) (domain.MetabolicHealth, error) {
	switch m {
	case characterv1.MetabolicHealth_METABOLIC_HEALTH_UNSPECIFIED:
		return "", nil
	case characterv1.MetabolicHealth_METABOLIC_HEALTH_IMPAIRED:
		return domain.MetabolicImpaired, nil
	case characterv1.MetabolicHealth_METABOLIC_HEALTH_BORDERLINE:
		return domain.MetabolicBorderline, nil
	case characterv1.MetabolicHealth_METABOLIC_HEALTH_NORMAL:
		return domain.MetabolicNormal, nil
	case characterv1.MetabolicHealth_METABOLIC_HEALTH_OPTIMAL:
		return domain.MetabolicOptimal, nil
	default:
		return "", fmt.Errorf("%w: unsupported metabolic_health %v", domain.ErrInvalidArgument, m)
	}
}

func fromProtoImmuneHealth(i characterv1.ImmuneHealth) (domain.ImmuneHealth, error) {
	switch i {
	case characterv1.ImmuneHealth_IMMUNE_HEALTH_UNSPECIFIED:
		return "", nil
	case characterv1.ImmuneHealth_IMMUNE_HEALTH_COMPROMISED:
		return domain.ImmuneCompromised, nil
	case characterv1.ImmuneHealth_IMMUNE_HEALTH_BELOW_AVERAGE:
		return domain.ImmuneBelowAverage, nil
	case characterv1.ImmuneHealth_IMMUNE_HEALTH_NORMAL:
		return domain.ImmuneNormal, nil
	case characterv1.ImmuneHealth_IMMUNE_HEALTH_ROBUST:
		return domain.ImmuneRobust, nil
	default:
		return "", fmt.Errorf("%w: unsupported immune_health %v", domain.ErrInvalidArgument, i)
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

func toProtoBloodPressureBand(band domain.BloodPressureBand) characterv1.BloodPressureBand {
	switch band {
	case domain.BloodPressureBandLow:
		return characterv1.BloodPressureBand_BLOOD_PRESSURE_BAND_LOW
	case domain.BloodPressureBandNormal:
		return characterv1.BloodPressureBand_BLOOD_PRESSURE_BAND_NORMAL
	case domain.BloodPressureBandElevated:
		return characterv1.BloodPressureBand_BLOOD_PRESSURE_BAND_ELEVATED
	case domain.BloodPressureBandHigh:
		return characterv1.BloodPressureBand_BLOOD_PRESSURE_BAND_HIGH
	default:
		return characterv1.BloodPressureBand_BLOOD_PRESSURE_BAND_UNSPECIFIED
	}
}

func buildStructuredPayload(res domain.HeartHealthResult) (*structpb.Struct, error) {
	fields := map[string]any{
		"effective_lifecycle_state": string(res.EffectiveLifecycle),
		"developmental_stage":       string(res.DevelopmentalStage),
		"developmental_stage_enum":  int32(toProtoDevelopmentalStage(res.DevelopmentalStage)),
		"gender":                    string(res.Gender),
		"discovery_mode":            string(res.DiscoveryMode),
		"simulation_mode":           string(res.SimulationMode),
		"heart_health_lock_state":   string(res.LockState),
		"heart_health_source":       string(res.HeartHealthSource),
		"age_source":                string(res.AgeSource),
		"is_born":                   res.IsBorn,
		"is_deceased":               res.IsDeceased,
		"is_prenatal_loss":          res.IsPrenatalLoss,
		"is_immutable_replay":       res.IsImmutableReplay,
		"profile_missing":           res.ProfileMissing,
		"rp_training_mutable":       res.RPTrainingMutable,
		"reappearance_pregnancy_write_window_open": res.ReappearancePregnancyWriteWindowOpen,
		"reference_model_version":                  domain.ReferenceModelVersion,
	}

	if res.Applicable {
		fields["heart_health"] = string(res.HeartHealth)
		fields["heart_health_enum"] = int32(toProtoHeartHealth(res.HeartHealth))
		fields["heart_health_label"] = res.HeartHealthLabel
		fields["heart_health_tier_rank"] = res.HeartHealthTierRank
		fields["age_years_decimal"] = res.AgeYearsDecimal
		fields["heart_health_capped_at_death"] = res.HeartHealthCappedAtDeath
		fields["cardiovascular_contraindication_cue"] = res.CardiovascularContraindicationCue
		fields["gestational_cardio_load_active"] = res.GestationalCardioLoadActive

		if res.TrainingAdaptation != nil {
			fields["training_adaptation"] = buildTrainingAdaptationPayload(res.TrainingAdaptation)
		}
		if res.WakingHeartRateGuidance != nil {
			fields["waking_heart_rate_guidance"] = buildWakingHRGuidancePayload(res.WakingHeartRateGuidance)
		}
		if res.BloodPressureGuidance != nil {
			fields["blood_pressure_guidance"] = buildBloodPressureGuidancePayload(res.BloodPressureGuidance)
		}
		if res.HealthVitalityGuidance != nil {
			fields["health_vitality_guidance"] = buildHealthVitalityGuidancePayload(res.HealthVitalityGuidance)
		}
	}

	st, err := structpb.NewStruct(fields)
	if err != nil {
		return nil, fmt.Errorf("encode structured heart health payload: %w", err)
	}
	return st, nil
}

func buildTrainingAdaptationPayload(t *domain.TrainingAdaptationContext) map[string]any {
	m := map[string]any{
		"developmental_training_eligible": t.DevelopmentalTrainingEligible,
		"has_active_rp_training":          t.HasActiveRPTraining,
		"training_trend":                  string(t.TrainingTrend),
		"narrative":                       t.Narrative,
	}
	if t.CardioTrainingLevel != "" {
		m["cardio_training_level"] = string(t.CardioTrainingLevel)
	}
	if t.ActivityStatus != "" {
		m["activity_status"] = string(t.ActivityStatus)
	}
	if t.NextTargetTier != "" {
		m["next_target_tier"] = string(t.NextTargetTier)
	}
	if t.WeeklyCardioMinutes != nil {
		m["weekly_cardio_minutes"] = *t.WeeklyCardioMinutes
	}
	if t.TrainingConsistencyPct != nil {
		m["training_consistency_pct"] = *t.TrainingConsistencyPct
	}
	if t.SustainedWeeks != nil {
		m["sustained_weeks"] = *t.SustainedWeeks
	}
	return m
}

func buildWakingHRGuidancePayload(g *domain.WakingHeartRateGuidance) map[string]any {
	m := map[string]any{
		"target_calculator":         g.TargetCalculator,
		"age_stage_band_label":      g.AgeStageBandLabel,
		"expected_min_bpm":          g.ExpectedMinBPM,
		"expected_max_bpm":          g.ExpectedMaxBPM,
		"target_midpoint_bpm":       g.TargetMidpointBPM,
		"baseline_instability_flag": g.BaselineInstabilityFlag,
		"training_hr_trend":         g.TrainingHRTrend,
		"snapshot_hr_concordance":   g.SnapshotHRConcordance,
		"narrative":                 g.Narrative,
	}
	if g.GestationalElevationActive {
		m["gestational_elevation_expected_bpm_min"] = g.GestationalElevationMinBPM
		m["gestational_elevation_expected_bpm_max"] = g.GestationalElevationMaxBPM
	}
	return m
}

func buildBloodPressureGuidancePayload(g *domain.BloodPressureGuidance) map[string]any {
	return map[string]any{
		"target_calculator":                    g.TargetCalculator,
		"expected_band":                        string(g.ExpectedBand),
		"expected_band_enum":                   int32(toProtoBloodPressureBand(g.ExpectedBand)),
		"expected_systolic_min_mmhg":           g.ExpectedSystolicMinMMHG,
		"expected_systolic_max_mmhg":           g.ExpectedSystolicMaxMMHG,
		"expected_diastolic_min_mmhg":          g.ExpectedDiastolicMinMMHG,
		"expected_diastolic_max_mmhg":          g.ExpectedDiastolicMaxMMHG,
		"systolic_offset_mmhg":                 g.SystolicOffsetMMHG,
		"diastolic_offset_mmhg":                g.DiastolicOffsetMMHG,
		"vascular_resistance_profile":          g.VascularResistanceProfile,
		"cardiovascular_contraindication_cue":  g.CardiovascularContraindication,
		"non_o_vascular_baseline_note":         g.NonOVascularBaselineNote,
		"snapshot_bp_concordance":              g.SnapshotBPConcordance,
		"gestational_hemodynamic_shift_active": g.GestationalHemodynamicShift,
		"narrative":                            g.Narrative,
	}
}

func buildHealthVitalityGuidancePayload(g *domain.HealthVitalityGuidance) map[string]any {
	return map[string]any{
		"target_calculator":                   g.TargetCalculator,
		"cardiovascular_vitality_score":       g.CardiovascularVitalityScore,
		"recommended_axis_weight":             g.RecommendedAxisWeight,
		"vitality_band":                       g.VitalityBand,
		"vitality_trend":                      g.VitalityTrend,
		"desire_recovery_multiplier_cue":      g.DesireRecoveryMultiplierCue,
		"cardiovascular_contraindication_cue": g.CardiovascularContraindication,
		"narrative":                           g.Narrative,
	}
}
