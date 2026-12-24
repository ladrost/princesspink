// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"context"
	"fmt"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	attributev1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/attribute/v1"
	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/attr-blood-type/internal/domain"
	"github.com/ladrost/princesspink/services/attr-blood-type/internal/service"
)

// calculatorHandler implements [attributev1.AttributeCalculatorServiceServer].
type calculatorHandler struct {
	attributev1.UnimplementedAttributeCalculatorServiceServer
	calc *service.Calculator
}

// Calculate validates incoming UUIDv7, identity, genome digest, and obstetric
// snapshot fields, invokes [service.Calculator.Calculate], and projects the
// canonical AttributeCalculator response without leaking masked genotypes or
// maternal-only sensitization fields onto male characters.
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

	bloodType, err := fromProtoBloodType(ident.GetBloodType())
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

	// Strictly drop female-only reproductive/obstetric inputs for MALE characters
	// as defense-in-depth alongside domain-layer suppression.
	var femaleRepro *domain.FemaleReproductionInput
	var activePreg *domain.PregnancyEvidence
	var obstetricHist []domain.PregnancyEvidence
	if gender == domain.GenderFemale {
		femaleRepro, err = fromProtoFemaleReproduction(snap.GetFemaleReproduction())
		if err != nil {
			return service.CalculateParams{}, err
		}
		activePreg, err = fromProtoOptionalPregnancy("active_pregnancy", snap.GetActivePregnancy())
		if err != nil {
			return service.CalculateParams{}, err
		}
		obstetricHist, err = fromProtoPregnancies(snap.GetObstetricHistory())
		if err != nil {
			return service.CalculateParams{}, err
		}
	}

	return service.CalculateParams{
		CharacterID:   charID,
		ViewerUserID:  viewerID,
		GroupID:       groupID,
		CorrelationID: corrID,
		Input: domain.BloodTypeInput{
			SimTime:             simTime,
			ConceivedAtSim:      conceivedAt,
			DateOfBirth:         fromProtoSimDate(ident.GetDateOfBirth()),
			DateOfDeath:         fromProtoSimDate(ident.GetDateOfDeath()),
			GenomeDigest:        fromProtoGenomeDigest(snap.GetGenomeDigest()),
			FemaleReproduction:  femaleRepro,
			ActivePregnancy:     activePreg,
			ObstetricHistory:    obstetricHist,
			Gender:              gender,
			BloodType:           bloodType,
			LifecycleState:      lifecycle,
			DiscoveryMode:       discovery,
			IsGMSupervisoryView: req.GetIsGmSupervisoryView(),
		},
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

func fromProtoBloodType(bt characterv1.BloodType) (domain.BloodType, error) {
	switch bt {
	case characterv1.BloodType_BLOOD_TYPE_A_POS:
		return domain.BloodTypeAPos, nil
	case characterv1.BloodType_BLOOD_TYPE_A_NEG:
		return domain.BloodTypeANeg, nil
	case characterv1.BloodType_BLOOD_TYPE_B_POS:
		return domain.BloodTypeBPos, nil
	case characterv1.BloodType_BLOOD_TYPE_B_NEG:
		return domain.BloodTypeBNeg, nil
	case characterv1.BloodType_BLOOD_TYPE_AB_POS:
		return domain.BloodTypeABPos, nil
	case characterv1.BloodType_BLOOD_TYPE_AB_NEG:
		return domain.BloodTypeABNeg, nil
	case characterv1.BloodType_BLOOD_TYPE_O_POS:
		return domain.BloodTypeOPos, nil
	case characterv1.BloodType_BLOOD_TYPE_O_NEG:
		return domain.BloodTypeONeg, nil
	default:
		return "", fmt.Errorf("%w: unsupported blood_type %v", domain.ErrInvalidArgument, bt)
	}
}

func toProtoBloodType(bt domain.BloodType) characterv1.BloodType {
	switch bt {
	case domain.BloodTypeAPos:
		return characterv1.BloodType_BLOOD_TYPE_A_POS
	case domain.BloodTypeANeg:
		return characterv1.BloodType_BLOOD_TYPE_A_NEG
	case domain.BloodTypeBPos:
		return characterv1.BloodType_BLOOD_TYPE_B_POS
	case domain.BloodTypeBNeg:
		return characterv1.BloodType_BLOOD_TYPE_B_NEG
	case domain.BloodTypeABPos:
		return characterv1.BloodType_BLOOD_TYPE_AB_POS
	case domain.BloodTypeABNeg:
		return characterv1.BloodType_BLOOD_TYPE_AB_NEG
	case domain.BloodTypeOPos:
		return characterv1.BloodType_BLOOD_TYPE_O_POS
	case domain.BloodTypeONeg:
		return characterv1.BloodType_BLOOD_TYPE_O_NEG
	default:
		return characterv1.BloodType_BLOOD_TYPE_UNSPECIFIED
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

func fromProtoGenomeDigest(gd *characterv1.GenomeSummaryDigest) *domain.GenomeDigestInput {
	if gd == nil {
		return nil
	}
	return &domain.GenomeDigestInput{
		GenomeSchemaVersion: gd.GetGenomeSchemaVersion(),
		ABOAlleles:          gd.GetAboAlleles(),
		RhDAlleles:          gd.GetRhdAlleles(),
	}
}

func fromProtoFemaleReproduction(fr *characterv1.FemaleReproductiveSnapshot) (*domain.FemaleReproductionInput, error) {
	if fr == nil {
		return nil, nil
	}
	var clim domain.ClimacteriumState
	switch fr.GetClimacteriumState() {
	case characterv1.ClimacteriumState_CLIMACTERIUM_STATE_UNSPECIFIED:
		clim = ""
	case characterv1.ClimacteriumState_CLIMACTERIUM_STATE_PRE_MENARCHE:
		clim = domain.ClimacteriumPreMenarche
	case characterv1.ClimacteriumState_CLIMACTERIUM_STATE_REPRODUCTIVE:
		clim = domain.ClimacteriumReproductive
	case characterv1.ClimacteriumState_CLIMACTERIUM_STATE_PERIMENOPAUSAL:
		clim = domain.ClimacteriumPerimenopausal
	case characterv1.ClimacteriumState_CLIMACTERIUM_STATE_CLIMACTERIC:
		clim = domain.ClimacteriumClimacteric
	default:
		return nil, fmt.Errorf("%w: unsupported climacterium_state %v", domain.ErrInvalidArgument, fr.GetClimacteriumState())
	}
	return &domain.FemaleReproductionInput{
		ClimacteriumState: clim,
		LiveBirthParity:   fr.GetLiveBirthParity(),
		RhSensitized:      fr.GetRhSensitized(),
	}, nil
}

func fromProtoOptionalPregnancy(field string, p *characterv1.PregnancyRecord) (*domain.PregnancyEvidence, error) {
	if p == nil {
		return nil, nil
	}
	ev, err := fromProtoPregnancy(field, p)
	if err != nil {
		return nil, err
	}
	return &ev, nil
}

func fromProtoPregnancies(items []*characterv1.PregnancyRecord) ([]domain.PregnancyEvidence, error) {
	if len(items) == 0 {
		return nil, nil
	}
	out := make([]domain.PregnancyEvidence, 0, len(items))
	for i, p := range items {
		if p == nil {
			continue
		}
		ev, err := fromProtoPregnancy(fmt.Sprintf("obstetric_history[%d]", i), p)
		if err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, nil
}

func fromProtoPregnancy(field string, p *characterv1.PregnancyRecord) (domain.PregnancyEvidence, error) {
	startedAt, err := parseOptionalTimestamp(field+".started_at_sim", p.GetStartedAtSim())
	if err != nil {
		return domain.PregnancyEvidence{}, err
	}
	if startedAt == nil {
		return domain.PregnancyEvidence{}, fmt.Errorf("%w: %s.started_at_sim is required", domain.ErrInvalidArgument, field)
	}
	resolvedAt, err := parseOptionalTimestamp(field+".resolved_at_sim", p.GetResolvedAtSim())
	if err != nil {
		return domain.PregnancyEvidence{}, err
	}

	var careTier domain.PrenatalCareTier
	switch p.GetPrenatalCareTier() {
	case characterv1.PrenatalCareTier_PRENATAL_CARE_TIER_UNSPECIFIED:
		careTier = ""
	case characterv1.PrenatalCareTier_PRENATAL_CARE_TIER_HISTORICAL:
		careTier = domain.PrenatalCareHistorical
	case characterv1.PrenatalCareTier_PRENATAL_CARE_TIER_STANDARD:
		careTier = domain.PrenatalCareStandard
	case characterv1.PrenatalCareTier_PRENATAL_CARE_TIER_ADVANCED:
		careTier = domain.PrenatalCareAdvanced
	default:
		return domain.PregnancyEvidence{}, fmt.Errorf("%w: %s unsupported prenatal_care_tier %v", domain.ErrInvalidArgument, field, p.GetPrenatalCareTier())
	}

	var riskBand domain.ClinicalRiskBand
	switch p.GetRiskBand() {
	case characterv1.ClinicalRiskBand_CLINICAL_RISK_BAND_UNSPECIFIED:
		riskBand = ""
	case characterv1.ClinicalRiskBand_CLINICAL_RISK_BAND_LOW:
		riskBand = domain.ClinicalRiskLow
	case characterv1.ClinicalRiskBand_CLINICAL_RISK_BAND_MODERATE:
		riskBand = domain.ClinicalRiskModerate
	case characterv1.ClinicalRiskBand_CLINICAL_RISK_BAND_ELEVATED:
		riskBand = domain.ClinicalRiskElevated
	case characterv1.ClinicalRiskBand_CLINICAL_RISK_BAND_HIGH:
		riskBand = domain.ClinicalRiskHigh
	default:
		return domain.PregnancyEvidence{}, fmt.Errorf("%w: %s unsupported risk_band %v", domain.ErrInvalidArgument, field, p.GetRiskBand())
	}

	return domain.PregnancyEvidence{
		StartedAtSim:           *startedAt,
		ResolvedAtSim:          resolvedAt,
		PrenatalCareTier:       careTier,
		RiskBand:               riskBand,
		IsClinicallyRecognized: p.GetIsClinicallyRecognized(),
	}, nil
}

func buildStructuredPayload(res domain.BloodTypeResult) (*structpb.Struct, error) {
	fields := map[string]any{
		"effective_lifecycle_state": string(res.EffectiveLifecycleState),
		"discovery_mode":            string(res.DiscoveryMode),
		"blood_type_confirmed":      res.BloodTypeConfirmed,
		"genotype_revealed":         res.GenotypeRevealed,
	}

	if res.Applicable && res.BloodTypeConfirmed {
		fields["blood_type"] = string(res.BloodType)
		fields["blood_type_enum"] = int32(toProtoBloodType(res.BloodType))
		fields["abo_group"] = string(res.ABOGroup)
		fields["rh_factor"] = string(res.RhFactor)
		fields["rh_positive"] = res.IsRhPositive
		fields["is_non_o_group"] = res.IsNonOGroup
		fields["surface_antigens"] = stringSliceToAny(res.SurfaceAntigens)
		fields["plasma_antibodies"] = stringSliceToAny(res.PlasmaAntibodies)
		fields["rbc_compatible_donors"] = stringSliceToAny(res.RBCCompatibleDonors)
		fields["rbc_compatible_recipients"] = stringSliceToAny(res.RBCCompatibleRecipients)

		if res.GenotypeRevealed && res.Genotype != nil {
			appendGenotypeFields(fields, res.Genotype)
		}
		if res.MaternalSensitization != nil {
			appendMaternalSensitizationFields(fields, res.MaternalSensitization)
		}
		if res.MaternalCompatibility != nil {
			fields["maternal_fetal_compatibility"] = buildMaternalCompatibilityMap(res.MaternalCompatibility)
		}
		if res.PaternalCompatibility != nil {
			fields["maternal_fetal_compatibility"] = buildPaternalCompatibilityMap(res.PaternalCompatibility)
		}
	}

	st, err := structpb.NewStruct(fields)
	if err != nil {
		return nil, fmt.Errorf("encode structured blood type payload: %w", err)
	}
	return st, nil
}

func appendGenotypeFields(fields map[string]any, gd *domain.GenotypeDigest) {
	fields["abo_chromosome"] = gd.ABOChromosome
	fields["rhd_chromosome"] = gd.RhDChromosome
	fields["genotype_source"] = gd.Source
	fields["genotype_digest"] = gd.Digest
	fields["abo_genotype"] = gd.ABOGenotype
	fields["rhd_genotype"] = gd.RhDGenotype
	fields["possible_abo_genotypes"] = stringSliceToAny(gd.PossibleABOGenotypes)
	fields["possible_rhd_genotypes"] = stringSliceToAny(gd.PossibleRhDGenotypes)
	if gd.ABOAllelesCode != "" {
		fields["abo_alleles_code"] = gd.ABOAllelesCode
	}
	if gd.RhDAllelesCode != "" {
		fields["rhd_alleles_code"] = gd.RhDAllelesCode
	}
	if gd.ABOZygosity != "" {
		fields["abo_zygosity"] = gd.ABOZygosity
	}
	if gd.RhDZygosity != "" {
		fields["rhd_zygosity"] = gd.RhDZygosity
	}
	if gd.GenomeSchemaVersion != "" {
		fields["genome_schema_version"] = gd.GenomeSchemaVersion
	}
}

func appendMaternalSensitizationFields(fields map[string]any, ms *domain.MaternalSensitization) {
	fields["maternal_rh_sensitization_applicable"] = ms.Applicable
	fields["rh_sensitization_status"] = string(ms.Status)
	fields["rh_sensitization_confirmed"] = ms.Confirmed
	if ms.RhSensitized != nil {
		fields["rh_sensitized"] = *ms.RhSensitized
	}
}

func buildMaternalCompatibilityMap(mc *domain.MaternalCompatibility) map[string]any {
	m := map[string]any{
		"role":                                      "MATERNAL",
		"overall_band":                              mc.OverallBand,
		"rh_incompatibility_possible":               mc.RhIncompatibilityPossible,
		"rh_incompatibility_risk":                   string(mc.RhIncompatibilityRisk),
		"compatible_fetal_rh_factors":               stringSliceToAny(mc.CompatibleFetalRhFactors),
		"incompatible_fetal_rh_factors":             stringSliceToAny(mc.IncompatibleFetalRhFactors),
		"abo_incompatibility_possible":              mc.ABOIncompatibilityPossible,
		"abo_incompatibility_risk":                  string(mc.ABOIncompatibilityRisk),
		"compatible_fetal_abo_groups":               stringSliceToAny(mc.CompatibleFetalABOGroups),
		"potentially_incompatible_fetal_abo_groups": stringSliceToAny(mc.PotentiallyIncompatibleFetalABOGroups),
		"non_o_vascular_predisposition":             mc.NonOVascularPredisposition,
	}
	if mc.RhIgProphylaxisRelevant != nil {
		m["rhig_prophylaxis_relevant"] = *mc.RhIgProphylaxisRelevant
	}
	return m
}

func buildPaternalCompatibilityMap(pc *domain.PaternalCompatibility) map[string]any {
	m := map[string]any{
		"role":                               "PATERNAL",
		"paternal_rhd_positive_transmission": string(pc.RhDPositiveTransmission),
		"can_conceive_rh_positive_fetus":     pc.CanConceiveRhPositiveFetus,
	}
	if len(pc.PossibleTransmittedABOAlleles) > 0 {
		m["possible_transmitted_abo_alleles"] = stringSliceToAny(pc.PossibleTransmittedABOAlleles)
	}
	return m
}

func stringSliceToAny(items []string) []any {
	out := make([]any, len(items))
	for i, s := range items {
		out[i] = s
	}
	return out
}
