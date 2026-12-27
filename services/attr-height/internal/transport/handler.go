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
	"github.com/ladrost/princesspink/services/attr-height/internal/domain"
	"github.com/ladrost/princesspink/services/attr-height/internal/service"
)

const biologicalAgeDependencyKey = "attr-biological-age"

// calculatorHandler implements [attributev1.AttributeCalculatorServiceServer].
type calculatorHandler struct {
	attributev1.UnimplementedAttributeCalculatorServiceServer
	calc *service.Calculator
}

// Calculate validates incoming UUIDv7, identity, anthropometric snapshot,
// genome digest, and upstream attr-biological-age dependency fields, invokes
// [service.Calculator.Calculate], and projects the canonical AttributeCalculator
// response.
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

	charID, err := parseRequiredCharacterID(req.GetCharacterId())
	if err != nil {
		return service.CalculateParams{}, err
	}

	simTime, err := parseRequiredSimTick(req.GetSimTick())
	if err != nil {
		return service.CalculateParams{}, err
	}

	viewerID, err := parseOptionalUserID(req.GetViewerUserId())
	if err != nil {
		return service.CalculateParams{}, err
	}

	groupID, err := parseOptionalGroupID("group_id", req.GetGroupId())
	if err != nil {
		return service.CalculateParams{}, err
	}

	corrID, err := parseOptionalCorrelationID(req.GetCorrelationId())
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

	gender, err := fromProtoGender(ident.GetGender())
	if err != nil {
		return service.CalculateParams{}, err
	}

	lifecycle, err := fromProtoLifecycleState(ident.GetLifecycleState())
	if err != nil {
		return service.CalculateParams{}, err
	}

	discovery, err := resolveDiscoveryMode(req.GetDiscoveryMode(), snap.GetDiscoveryMode())
	if err != nil {
		return service.CalculateParams{}, err
	}

	conceivedAt, err := parseOptionalTimestamp("conceived_at_sim", ident.GetConceivedAtSim())
	if err != nil {
		return service.CalculateParams{}, err
	}

	recordedHeight, anthroUpdatedAt, err := parseAnthropometrics(snap.GetAnthropometrics())
	if err != nil {
		return service.CalculateParams{}, err
	}

	var polyScore *float64
	if gd := snap.GetGenomeDigest(); gd != nil {
		v := float64(gd.GetHeightPolygenicScore())
		polyScore = &v
	}

	bioAgeDep, err := parseBiologicalAgeDependency(req.GetDependencyValues())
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
		Input: domain.HeightInput{
			SimTime:                 simTime,
			ConceivedAtSim:          conceivedAt,
			DateOfBirth:             fromProtoSimDate(ident.GetDateOfBirth()),
			DateOfDeath:             fromProtoSimDate(ident.GetDateOfDeath()),
			RecordedHeightCM:        recordedHeight,
			AnthropometricUpdatedAt: anthroUpdatedAt,
			PolygenicHeightScore:    polyScore,
			BiologicalAge:           bioAgeDep,
			Gender:                  gender,
			LifecycleState:          lifecycle,
			DiscoveryMode:           discovery,
			IsGMSupervisoryView:     req.GetIsGmSupervisoryView(),
			IsImmutableReplay:       isImmutableReplay,
		},
	}, nil
}

func parseAnthropometrics(ant *characterv1.AnthropometricState) (*float64, *time.Time, error) {
	if ant == nil {
		return nil, nil, nil
	}
	updatedAt, err := parseOptionalTimestamp("anthropometrics.updated_at_sim", ant.GetUpdatedAtSim())
	if err != nil {
		return nil, nil, err
	}
	var heightCM *float64
	if ant.HeightCm != nil {
		v := float64(ant.GetHeightCm())
		heightCM = &v
	}
	return heightCM, updatedAt, nil
}

func parseBiologicalAgeDependency(deps []*attributev1.DependencyAttributeValue) (*domain.BiologicalAgeDependency, error) {
	var found *domain.BiologicalAgeDependency
	for _, dep := range deps {
		if dep == nil {
			continue
		}
		if strings.TrimSpace(dep.GetAttributeKey()) != biologicalAgeDependencyKey {
			continue
		}
		if found != nil {
			return nil, fmt.Errorf("%w: duplicate %s dependency_values entry", domain.ErrInvalidArgument, biologicalAgeDependencyKey)
		}
		parsed, err := decodeBiologicalAgeDependency(dep)
		if err != nil {
			return nil, err
		}
		found = parsed
	}
	return found, nil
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

	ageDec, err := parseDepAgeYearsDecimal(fields, dep)
	if err != nil {
		return nil, err
	}
	out.AgeYearsDecimal = ageDec

	if out.IsBorn, err = parseOptionalStructBool(fields, "is_born"); err != nil {
		return nil, err
	}
	if out.IsDeceased, err = parseOptionalStructBool(fields, "is_deceased"); err != nil {
		return nil, err
	}
	if out.IsPrenatalLoss, err = parseOptionalStructBool(fields, "is_prenatal_loss"); err != nil {
		return nil, err
	}
	if out.EffectiveLifecycleState, err = parseDepLifecycleString(fields); err != nil {
		return nil, err
	}

	return out, nil
}

func parseDepStageString(fields map[string]*structpb.Value) (domain.DevelopmentalStage, error) {
	raw, ok := fields["developmental_stage"]
	if !ok || raw == nil {
		return "", nil
	}
	if _, isStr := raw.GetKind().(*structpb.Value_StringValue); !isStr {
		return "", fmt.Errorf("%w: %s developmental_stage must be a string", domain.ErrInvalidArgument, biologicalAgeDependencyKey)
	}
	s := strings.TrimSpace(raw.GetStringValue())
	if s == "" {
		return "", nil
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

func parseDepAgeYearsDecimal(
	fields map[string]*structpb.Value,
	dep *attributev1.DependencyAttributeValue,
) (*float64, error) {
	if raw, ok := fields["age_years_decimal"]; ok && raw != nil {
		if _, isNum := raw.GetKind().(*structpb.Value_NumberValue); !isNum {
			return nil, fmt.Errorf("%w: %s age_years_decimal must be a number", domain.ErrInvalidArgument, biologicalAgeDependencyKey)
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

func parseOptionalStructBool(fields map[string]*structpb.Value, key string) (*bool, error) {
	raw, ok := fields[key]
	if !ok || raw == nil {
		return nil, nil
	}
	if _, isBool := raw.GetKind().(*structpb.Value_BoolValue); !isBool {
		return nil, fmt.Errorf("%w: %s %s must be a boolean", domain.ErrInvalidArgument, biologicalAgeDependencyKey, key)
	}
	v := raw.GetBoolValue()
	return &v, nil
}

func parseDepLifecycleString(fields map[string]*structpb.Value) (domain.LifecycleState, error) {
	raw, ok := fields["effective_lifecycle_state"]
	if !ok || raw == nil {
		return "", nil
	}
	if _, isStr := raw.GetKind().(*structpb.Value_StringValue); !isStr {
		return "", fmt.Errorf("%w: %s effective_lifecycle_state must be a string", domain.ErrInvalidArgument, biologicalAgeDependencyKey)
	}
	s := strings.TrimSpace(raw.GetStringValue())
	if s == "" {
		return "", nil
	}
	return domain.LifecycleState(s), nil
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

func parseOptionalUserID(u *commonv1.Uuid) (uuid.UserID, error) {
	if u == nil || strings.TrimSpace(u.GetValue()) == "" {
		return uuid.UserID{}, nil
	}
	id, err := uuid.ParseUserID(u.GetValue())
	if err != nil {
		return uuid.UserID{}, fmt.Errorf("%w: viewer_user_id: %w", domain.ErrInvalidArgument, err)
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

func buildStructuredPayload(res domain.HeightResult) (*structpb.Struct, error) {
	fields := map[string]any{
		"effective_lifecycle_state": string(res.EffectiveLifecycle),
		"developmental_stage":       string(res.DevelopmentalStage),
		"developmental_stage_enum":  int32(toProtoDevelopmentalStage(res.DevelopmentalStage)),
		"gender":                    string(res.Gender),
		"growth_phase":              string(res.GrowthPhase),
		"discovery_mode":            string(res.DiscoveryMode),
		"age_source":                string(res.AgeSource),
		"height_source":             string(res.HeightSource),
		"is_born":                   res.IsBorn,
		"is_deceased":               res.IsDeceased,
		"is_prenatal_loss":          res.IsPrenatalLoss,
		"is_immutable_replay":       res.IsImmutableReplay,
		"reference_curve_version":   domain.ReferenceCurveVersion,
	}

	if res.Applicable {
		fields["height_cm"] = res.HeightCM
		fields["height_m"] = res.HeightM
		fields["age_years_decimal"] = res.AgeYearsDecimal
		fields["z_score"] = res.ZScore
		fields["growth_percentile"] = res.GrowthPercentile
		fields["stature_band"] = string(res.StatureBand)
		fields["growth_velocity_cm_per_year"] = res.GrowthVelocityCMPerYr
		fields["reference_median_cm"] = res.ReferenceMedianCM
		fields["reference_p5_cm"] = res.ReferenceP5CM
		fields["reference_p95_cm"] = res.ReferenceP95CM
		fields["height_capped_at_death"] = res.HeightCappedAtDeath
		fields["polygenic_score_revealed"] = res.PolygenicScoreRevealed

		if res.PolygenicScoreRevealed {
			if res.HeightPolygenicScore != nil {
				fields["height_polygenic_score"] = *res.HeightPolygenicScore
			}
			if res.TrajectoryHeightCM != nil {
				fields["trajectory_height_cm"] = *res.TrajectoryHeightCM
			}
			if res.PolygenicDeltaCM != nil {
				fields["polygenic_delta_cm"] = *res.PolygenicDeltaCM
			}
			if res.ProjectedAdultHeightCM != nil {
				fields["projected_adult_height_cm"] = *res.ProjectedAdultHeightCM
			}
		}
	}

	st, err := structpb.NewStruct(fields)
	if err != nil {
		return nil, fmt.Errorf("encode structured height payload: %w", err)
	}
	return st, nil
}
