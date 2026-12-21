// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	"fmt"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
	"github.com/ladrost/princesspink/services/character-registry/internal/service"
)

func parseRequiredUUID(field string, raw *commonv1.Uuid) (uuid.UUID, error) {
	if raw == nil || strings.TrimSpace(raw.GetValue()) == "" {
		return uuid.Nil, fmt.Errorf("%w: %s is required", domain.ErrInvalidArgument, field)
	}
	parsed, err := uuid.ParseNonNil(raw.GetValue())
	if err != nil {
		return uuid.Nil, fmt.Errorf("%w: invalid %s: %w", domain.ErrInvalidArgument, field, err)
	}
	return parsed, nil
}

func parseOptionalUUID(field string, raw *commonv1.Uuid) (*uuid.UUID, error) {
	if raw == nil || strings.TrimSpace(raw.GetValue()) == "" {
		return nil, nil
	}
	parsed, err := uuid.ParseNonNil(raw.GetValue())
	if err != nil {
		return nil, fmt.Errorf("%w: invalid %s: %w", domain.ErrInvalidArgument, field, err)
	}
	return &parsed, nil
}

func parseActor(raw *commonv1.ActorContext) (*domain.Actor, error) {
	if raw == nil {
		return nil, nil
	}
	uid, err := parseRequiredUUID("actor.user_id", raw.GetUserId())
	if err != nil {
		return nil, err
	}
	role, err := fromProtoRole(raw.GetRole())
	if err != nil {
		return nil, err
	}
	corrID, err := parseOptionalUUID("actor.correlation_id", raw.GetCorrelationId())
	if err != nil {
		return nil, err
	}
	var cid uuid.CorrelationID
	if corrID != nil {
		parsedCID, cidErr := uuid.CorrelationIDFromUUID(*corrID)
		if cidErr != nil {
			return nil, fmt.Errorf("%w: invalid actor.correlation_id: %w", domain.ErrInvalidArgument, cidErr)
		}
		cid = parsedCID
	}
	return &domain.Actor{
		UserID:        uid,
		Role:          role,
		CorrelationID: cid,
		MFAVerified:   raw.GetMfaVerified(),
	}, nil
}

func parseRequiredActor(raw *commonv1.ActorContext) (domain.Actor, error) {
	if raw == nil {
		return domain.Actor{}, fmt.Errorf("%w: actor context is required", domain.ErrUnauthenticated)
	}
	actor, err := parseActor(raw)
	if err != nil {
		return domain.Actor{}, err
	}
	return *actor, nil
}

func parseSimDate(field string, raw *commonv1.SimDate) (domain.SimDate, error) {
	if raw == nil {
		return domain.SimDate{}, fmt.Errorf("%w: %s is required", domain.ErrInvalidArgument, field)
	}
	d := domain.SimDate{
		Year:  int(raw.GetYear()),
		Month: int(raw.GetMonth()),
		Day:   int(raw.GetDay()),
	}
	if d.Year < 1 || d.Year > 9999 || d.Month < 1 || d.Month > 12 || d.Day < 1 || d.Day > 31 {
		return domain.SimDate{}, fmt.Errorf("%w: invalid %s", domain.ErrInvalidArgument, field)
	}
	t := d.ToTimeUTC()
	if t.Year() != d.Year || int(t.Month()) != d.Month || t.Day() != d.Day {
		return domain.SimDate{}, fmt.Errorf("%w: non-existent calendar date in %s", domain.ErrInvalidArgument, field)
	}
	return d, nil
}

func parseOptionalSimDate(field string, raw *commonv1.SimDate) (*domain.SimDate, error) {
	if raw == nil {
		return nil, nil
	}
	d, err := parseSimDate(field, raw)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func fromProtoRole(r commonv1.Role) (domain.Role, error) {
	switch r {
	case commonv1.Role_ROLE_PLAYER:
		return domain.RolePlayer, nil
	case commonv1.Role_ROLE_GAME_MASTER:
		return domain.RoleGameMaster, nil
	case commonv1.Role_ROLE_SYSTEM_ADMIN:
		return domain.RoleSystemAdmin, nil
	case commonv1.Role_ROLE_SCIENTIST:
		return domain.RoleScientist, nil
	default:
		return "", fmt.Errorf("%w: unsupported actor role %s", domain.ErrInvalidArgument, r)
	}
}

func fromProtoDiscoveryMode(m characterv1.DiscoveryMode) domain.DiscoveryMode {
	switch m {
	case characterv1.DiscoveryMode_DISCOVERY_MODE_CLINICAL_TRANSPARENT:
		return domain.DiscoveryModeClinicalTransparent
	default:
		return domain.DiscoveryModeRealisticFog
	}
}

func fromProtoSimulationScope(s commonv1.SimulationScope) (domain.SimulationScope, error) {
	switch s {
	case commonv1.SimulationScope_SIMULATION_SCOPE_GROUP:
		return domain.SimulationScopeGroup, nil
	case commonv1.SimulationScope_SIMULATION_SCOPE_PLAYER_STANDALONE:
		return domain.SimulationScopePlayerStandalone, nil
	default:
		return "", fmt.Errorf("%w: unsupported simulation scope %s", domain.ErrInvalidArgument, s)
	}
}

func fromProtoEncounterProtection(p characterv1.EncounterProtection) (domain.EncounterProtection, error) {
	switch p {
	case characterv1.EncounterProtection_ENCOUNTER_PROTECTION_UNSPECIFIED,
		characterv1.EncounterProtection_ENCOUNTER_PROTECTION_NONE:
		return domain.EncounterProtectionNone, nil
	case characterv1.EncounterProtection_ENCOUNTER_PROTECTION_CONDOM:
		return domain.EncounterProtectionCondom, nil
	case characterv1.EncounterProtection_ENCOUNTER_PROTECTION_WITHDRAWAL:
		return domain.EncounterProtectionWithdrawal, nil
	case characterv1.EncounterProtection_ENCOUNTER_PROTECTION_DUAL_METHOD:
		return domain.EncounterProtectionDualMethod, nil
	default:
		return "", fmt.Errorf("%w: unsupported encounter protection %s", domain.ErrInvalidArgument, p)
	}
}

func fromProtoHealthIndicatorCode(c characterv1.HealthIndicatorCode) (domain.HealthIndicatorCode, error) {
	switch c {
	case characterv1.HealthIndicatorCode_HEALTH_INDICATOR_CODE_HEART_HEALTH:
		return domain.HealthIndicatorHeart, nil
	case characterv1.HealthIndicatorCode_HEALTH_INDICATOR_CODE_MUSCLE_CONDITION:
		return domain.HealthIndicatorMuscle, nil
	case characterv1.HealthIndicatorCode_HEALTH_INDICATOR_CODE_RESPIRATORY_HEALTH:
		return domain.HealthIndicatorRespiratory, nil
	case characterv1.HealthIndicatorCode_HEALTH_INDICATOR_CODE_METABOLIC_HEALTH:
		return domain.HealthIndicatorMetabolic, nil
	case characterv1.HealthIndicatorCode_HEALTH_INDICATOR_CODE_IMMUNE_HEALTH:
		return domain.HealthIndicatorImmune, nil
	case characterv1.HealthIndicatorCode_HEALTH_INDICATOR_CODE_SLEEP_RECOVERY_QUALITY:
		return domain.HealthIndicatorSleep, nil
	case characterv1.HealthIndicatorCode_HEALTH_INDICATOR_CODE_STRESS_LEVEL:
		return domain.HealthIndicatorStress, nil
	case characterv1.HealthIndicatorCode_HEALTH_INDICATOR_CODE_VAGINISMUS:
		return domain.HealthIndicatorVaginismus, nil
	default:
		return "", fmt.Errorf("%w: unsupported health indicator_code %s", domain.ErrInvalidArgument, c)
	}
}

func fromProtoDrugCode(c characterv1.MedicalDrugCode) (domain.MedicalDrugCode, error) {
	switch c {
	case characterv1.MedicalDrugCode_MEDICAL_DRUG_CODE_VIAGRA:
		return domain.MedicalDrugViagra, nil
	case characterv1.MedicalDrugCode_MEDICAL_DRUG_CODE_CONTRACEPTION_PILL:
		return domain.MedicalDrugContraceptionPill, nil
	default:
		return "", fmt.Errorf("%w: unsupported medical drug_code %s", domain.ErrInvalidArgument, c)
	}
}

func toProtoSnapshot(s domain.CharacterStateSnapshot) *characterv1.CharacterStateSnapshot {
	out := &characterv1.CharacterStateSnapshot{
		Identity:                      toProtoIdentity(s.Identity),
		AtSim:                         timestamppb.New(s.AtSim.UTC()),
		SimulationMode:                toProtoSimulationMode(s.SimulationMode),
		DiscoveryMode:                 toProtoDiscoveryMode(s.DiscoveryMode),
		IsImmutableReplay:             s.IsImmutableReplay,
		ActiveReappearancePregnancyId: toProtoUUIDPtr(s.ActiveReappearancePregnancyID),
		EyeColor:                      s.EyeColor,
		HairColor:                     s.HairColor,
		SkinColor:                     s.SkinColor,
		FacialGeometrySeed:            s.FacialGeometrySeed,
	}

	if s.HeightCM != nil || s.WeightKG != nil {
		ant := &characterv1.AnthropometricState{
			HeightCm: s.HeightCM,
			WeightKg: s.WeightKG,
		}
		if s.AnthropometricUpdatedAtSim != nil {
			ant.UpdatedAtSim = timestamppb.New(s.AnthropometricUpdatedAtSim.UTC())
		}
		out.Anthropometrics = ant
	}

	if s.Health != nil {
		out.Health = toProtoHealth(s.Health)
	}
	if s.Intercourse != nil {
		out.Intercourse = toProtoIntercourse(s.Intercourse)
	}
	if s.Desire != nil {
		out.Desire = toProtoDesire(s.Desire)
	}
	if s.FemaleReproduction != nil {
		out.FemaleReproduction = toProtoFemaleRepro(s.FemaleReproduction, s)
	}
	if s.MaleReproduction != nil {
		out.MaleReproduction = toProtoMaleRepro(s.MaleReproduction, s.RecentEjaculationTimestamps)
	}
	if s.BreastProfile != nil {
		out.BreastProfile = toProtoBreastProfile(s.BreastProfile, s.DiscoveryMode)
	}

	for _, d := range s.MedicalDrugs {
		item := &characterv1.ActiveMedicalDrug{
			DrugCode:                toProtoDrugCode(d.DrugCode),
			IsActive:                d.IsActive,
			StartedAtSim:            timestamppb.New(d.StartedAtSim.UTC()),
			ContraceptionPillLapsed: d.ContraceptionPillLapsed,
		}
		if d.StoppedAtSim != nil {
			item.StoppedAtSim = timestamppb.New(d.StoppedAtSim.UTC())
		}
		out.MedicalDrugs = append(out.MedicalDrugs, item)
	}

	if s.ActivePregnancy != nil {
		out.ActivePregnancy = toProtoPregnancy(*s.ActivePregnancy)
	}
	for _, p := range s.ObstetricHistory {
		out.ObstetricHistory = append(out.ObstetricHistory, toProtoPregnancy(p))
	}
	for _, b := range s.PartnerBonds {
		out.PartnerBonds = append(out.PartnerBonds, &characterv1.PartnerBondRecord{
			BondId:           toProtoUUID(b.ID),
			GroupId:          toProtoUUID(b.GroupID),
			CharacterAId:     toProtoUUID(b.CharacterAID),
			CharacterBId:     toProtoUUID(b.CharacterBID),
			BondType:         toProtoBondType(b.BondType),
			SynchronyScore:   b.SynchronyScore,
			EstablishedAtSim: timestamppb.New(b.EstablishedAtSim.UTC()),
			UpdatedAtSim:     timestamppb.New(b.UpdatedAtSim.UTC()),
		})
	}
	if s.GenomeDigest != nil {
		gd := &characterv1.GenomeSummaryDigest{
			GenomeSchemaVersion:     s.GenomeDigest.GenomeSchemaVersion,
			AboAlleles:              s.GenomeDigest.ABOAlleles,
			RhdAlleles:              s.GenomeDigest.RhDAlleles,
			PigmentationTraitDigest: s.GenomeDigest.PigmentationTraitDigest,
			HeightPolygenicScore:    s.GenomeDigest.HeightPolygenicScore,
		}
		if s.DiscoveryMode == domain.DiscoveryModeClinicalTransparent {
			v := s.GenomeDigest.HasBreastCancerRiskMarker
			gd.HasBreastCancerRiskMarker = &v
		}
		out.GenomeDigest = gd
	}

	return out
}

func toProtoIdentity(id domain.CharacterIdentity) *characterv1.CharacterIdentity {
	out := &characterv1.CharacterIdentity{
		CharacterId:          toProtoUUID(id.ID),
		OwnerUserId:          toProtoUUIDPtr(id.OwnerUserID),
		OriginGroupId:        toProtoUUIDPtr(id.OriginGroupID),
		CreationSource:       toProtoCreationSource(id.CreationSource),
		Name:                 id.Name,
		Gender:               toProtoGender(id.Gender),
		BloodType:            toProtoBloodType(id.BloodType),
		LifecycleState:       toProtoLifecycleState(id.LifecycleState),
		LifeSimulationStatus: toProtoLifeSimulationStatus(id.LifeSimulationStatus),
		NaturalCauseCategory: toProtoNaturalCause(id.NaturalCauseCategory),
		MotherId:             toProtoUUIDPtr(id.MotherID),
		FatherId:             toProtoUUIDPtr(id.FatherID),
	}
	if id.SimulatedUntilSim != nil {
		out.SimulatedUntilSim = timestamppb.New(id.SimulatedUntilSim.UTC())
	}
	if id.ConceivedAtSim != nil {
		out.ConceivedAtSim = timestamppb.New(id.ConceivedAtSim.UTC())
	}
	if id.DateOfBirth != nil {
		out.DateOfBirth = toProtoSimDate(*id.DateOfBirth)
	}
	if id.DateOfDeath != nil {
		out.DateOfDeath = toProtoSimDate(*id.DateOfDeath)
	}
	return out
}

func toProtoHealth(h *domain.HealthProfile) *characterv1.HealthProfileSnapshot {
	return &characterv1.HealthProfileSnapshot{
		HeartHealth:                toProtoHeartHealth(h.HeartHealth),
		WakingHeartRateBpm:         h.WakingHeartRateBPM,
		MuscleCondition:            toProtoMuscleCondition(h.MuscleCondition),
		BloodPressureSystolicMmhg:  h.BloodPressureSystolicMMHg,
		BloodPressureDiastolicMmhg: h.BloodPressureDiastolicMMHg,
		RespiratoryHealth:          toProtoRespiratoryHealth(h.RespiratoryHealth),
		Vo2MaxMlKgMin:              h.VO2MaxMLKgMin,
		MetabolicHealth:            toProtoMetabolicHealth(h.MetabolicHealth),
		ImmuneHealth:               toProtoImmuneHealth(h.ImmuneHealth),
		SleepRecoveryQuality:       toProtoSleepQuality(h.SleepRecoveryQuality),
		StressLevel:                toProtoStressLevel(h.StressLevel),
		UpdatedAtSim:               timestamppb.New(h.UpdatedAtSim.UTC()),
	}
}

func toProtoIntercourse(ip *domain.IntercourseProfile) *characterv1.IntercourseProfileSnapshot {
	return &characterv1.IntercourseProfileSnapshot{
		FertilityScore:           ip.FertilityScore,
		LibidoScore:              ip.LibidoScore,
		IntercourseStamina:       ip.IntercourseStamina,
		DesirePointsMax:          ip.DesirePointsMax,
		DesirePointsCurrent:      ip.DesirePointsCurrent,
		DesireGeneticTemperament: ip.DesireGeneticTemperament,
		LastDesireUpdatedAtSim:   timestamppb.New(ip.LastDesireUpdatedAtSim.UTC()),
		DesireCurveVersion:       ip.DesireCurveVersion,
		UpdatedAtSim:             timestamppb.New(ip.UpdatedAtSim.UTC()),
	}
}

func toProtoDesire(d *domain.DesireSnapshot) *characterv1.DesirePointsSnapshot {
	out := &characterv1.DesirePointsSnapshot{
		CharacterId:               toProtoUUID(d.CharacterID),
		CurrentDp:                 d.CurrentDP,
		MaxDp:                     d.MaxDP,
		DesireState:               toProtoDesireState(d.DesireState),
		WillingToStartIntercourse: d.WillingToStartIntercourse,
		ErectionAchievable:        d.ErectionAchievable,
		EffectiveErectionQuality:  d.EffectiveErectionQuality,
		IsGroupCheckpointOverlay:  d.IsGroupCheckpointOverlay,
		CurveVersion:              d.CurveVersion,
	}
	if d.RefractoryUntilSim != nil {
		out.RefractoryUntilSim = timestamppb.New(d.RefractoryUntilSim.UTC())
	}
	for _, m := range d.Modifiers {
		out.ActiveModifiers = append(out.ActiveModifiers, &characterv1.DesireModifierPill{
			Code:          m.Code,
			Label:         m.Label,
			Multiplier:    m.Multiplier,
			FogObservable: m.FogObservable,
		})
	}
	return out
}

func toProtoFemaleRepro(fr *domain.FemaleReproductiveProfile, s domain.CharacterStateSnapshot) *characterv1.FemaleReproductiveSnapshot {
	out := &characterv1.FemaleReproductiveSnapshot{
		RhSensitized:       fr.RhSensitized,
		ClimacteriumState:  toProtoClimacteriumState(fr.ClimacteriumState),
		Vaginismus:         fr.Vaginismus,
		LubricationQuality: fr.LubricationQuality,
		CurrentCyclePhase:  toProtoCyclePhase(s.CurrentCyclePhase),
		LiveBirthParity:    fr.LiveBirthParity,
		UpdatedAtSim:       timestamppb.New(fr.UpdatedAtSim.UTC()),
	}
	if fr.DateOfFirstMenstruation != nil {
		out.DateOfFirstMenstruation = toProtoSimDate(*fr.DateOfFirstMenstruation)
	}
	if fr.DateOfFirstOvulation != nil {
		out.DateOfFirstOvulation = toProtoSimDate(*fr.DateOfFirstOvulation)
	}
	if fr.ClimacteriumDate != nil {
		out.ClimacteriumDate = toProtoSimDate(*fr.ClimacteriumDate)
	}
	if s.CurrentCycleStart != nil {
		out.CurrentCycleStart = toProtoSimDate(*s.CurrentCycleStart)
	}
	if s.CurrentCycleEnd != nil {
		out.CurrentCycleEnd = toProtoSimDate(*s.CurrentCycleEnd)
	}
	if s.PredictedNextOvulation != nil {
		out.PredictedNextOvulation = toProtoSimDate(*s.PredictedNextOvulation)
	}
	return out
}

func toProtoMaleRepro(mr *domain.MaleReproductiveProfile, ejacs []time.Time) *characterv1.MaleReproductiveSnapshot {
	out := &characterv1.MaleReproductiveSnapshot{
		ErectionQuality:           mr.ErectionQuality,
		EjaculationQuality:        mr.EjaculationQuality,
		RefractoryPeriodMinutes:   mr.RefractoryPeriodMinutes,
		PreferredBreastSizeBand:   toProtoBreastSizeBand(mr.PreferredBreastSizeBand),
		BreastPreferenceTolerance: mr.BreastPreferenceTolerance,
		BreastVisualSalience:      mr.BreastVisualSalience,
		UpdatedAtSim:              timestamppb.New(mr.UpdatedAtSim.UTC()),
	}
	if mr.DateOfFirstFertility != nil {
		out.DateOfFirstFertility = toProtoSimDate(*mr.DateOfFirstFertility)
	}
	if mr.DesireRefractoryUntilSim != nil {
		out.DesireRefractoryUntilSim = timestamppb.New(mr.DesireRefractoryUntilSim.UTC())
	}
	for _, ts := range ejacs {
		out.RecentEjaculationTimestamps = append(out.RecentEjaculationTimestamps, timestamppb.New(ts.UTC()))
	}
	return out
}

func toProtoBreastProfile(bp *domain.BreastProfile, discovery domain.DiscoveryMode) *characterv1.BreastProfileSnapshot {
	out := &characterv1.BreastProfileSnapshot{
		BreastVolumeMl:             bp.BreastVolumeML,
		BreastSizeBand:             toProtoBreastSizeBand(bp.BreastSizeBand),
		BreastAgeAppearanceStage:   toProtoBreastStage(bp.BreastAgeAppearanceStage),
		BreastFirmnessIndex:        bp.BreastFirmnessIndex,
		PregnancyVolumeDeltaMl:     bp.PregnancyVolumeDeltaML,
		BreastAcheSeverity:         toProtoBreastAcheSeverity(bp.BreastAcheSeverity),
		BreastAcheScore:            bp.BreastAcheScore,
		DesireComfortFactor:        bp.DesireComfortFactor,
		MammaryCurveVersion:        bp.MammaryCurveVersion,
		BreastGeneticBaseline:      bp.BreastGeneticBaseline,
		BreastTissueElasticityGene: bp.BreastTissueElasticityGene,
		FibroglandularDensityGene:  bp.FibroglandularDensityGene,
		UpdatedAtSim:               timestamppb.New(bp.UpdatedAtSim.UTC()),
	}
	if discovery == domain.DiscoveryModeClinicalTransparent {
		risk := bp.BreastCancerGeneticRisk
		out.BreastCancerGeneticRisk = &risk
	}
	return out
}

func toProtoPregnancy(p domain.PregnancyRecord) *characterv1.PregnancyRecord {
	out := &characterv1.PregnancyRecord{
		PregnancyId:             toProtoUUID(p.ID),
		MotherId:                toProtoUUID(p.MotherID),
		FatherId:                toProtoUUID(p.FatherID),
		GroupId:                 toProtoUUIDPtr(p.GroupID),
		SimulationRunId:         toProtoUUID(p.SimulationRunID),
		StartedAtSim:            timestamppb.New(p.StartedAtSim.UTC()),
		RecoveryEndSim:          timestamppb.New(p.RecoveryEndSim.UTC()),
		GestationCohortId:       toProtoUUIDPtr(p.GestationCohortID),
		IsMultipleGestation:     p.GestationCohortID != nil,
		IsClinicallyRecognized:  p.IsClinicallyRecognized,
		IsReappearancePregnancy: p.IsReappearancePregnancy,
		Outcome:                 toProtoPregnancyOutcome(p.Outcome),
		LossStage:               toProtoPrenatalLossStage(p.LossStage),
		RiskBand:                toProtoClinicalRiskBand(p.RiskBand),
	}
	if p.ResolvedAtSim != nil {
		out.ResolvedAtSim = timestamppb.New(p.ResolvedAtSim.UTC())
	}
	return out
}

func toProtoDesireEvaluation(res domain.DesireEvaluationResult) (*characterv1.DesirePointsSnapshot, *characterv1.PartnerVisualAffinity) {
	ds := toProtoDesire(&res.Snapshot)
	if res.ETAToWillingSim != nil {
		ds.EtaToWillingSim = timestamppb.New(res.ETAToWillingSim.UTC())
	}
	var affPB *characterv1.PartnerVisualAffinity
	if res.PartnerAffinity != nil {
		eff := res.EffectiveEncounterDP
		ds.EffectiveEncounterDp = &eff
		affVal := res.PartnerAffinity.AffinityScore
		ds.PartnerBreastAffinity = &affVal
		affPB = toProtoPartnerVisualAffinity(res.PartnerAffinity)
	}
	return ds, affPB
}

func toProtoPartnerVisualAffinity(a *domain.PartnerVisualAffinity) *characterv1.PartnerVisualAffinity {
	if a == nil {
		return nil
	}
	return &characterv1.PartnerVisualAffinity{
		MaleCharacterId:            toProtoUUID(a.MaleCharacterID),
		FemaleCharacterId:          toProtoUUID(a.FemaleCharacterID),
		AtSim:                      timestamppb.New(a.AtSim.UTC()),
		AffinityScore:              a.AffinityScore,
		DeltaDpPartner:             a.DeltaDPPartner,
		ErectionArousalDelta:       a.ErectionArousalDelta,
		RecoveryVisualMultiplier:   a.RecoveryVisualMultiplier,
		MaleUnwillingLowAttraction: a.MaleUnwillingLowAttraction,
		MammaryCurveVersion:        a.MammaryCurveVersion,
	}
}

func toProtoHistoryEntry(e domain.AttributeHistoryEntry) *characterv1.AttributeHistoryEntry {
	out := &characterv1.AttributeHistoryEntry{
		HistoryId:                    toProtoUUID(e.ID),
		CharacterId:                  toProtoUUID(e.CharacterID),
		SourceGroupId:                toProtoUUIDPtr(e.SourceGroupID),
		PregnancyId:                  toProtoUUIDPtr(e.PregnancyID),
		EffectiveAtSim:               timestamppb.New(e.EffectiveAtSim.UTC()),
		AttributeDomain:              service.ToProtoAttributeDomain(e.AttributeDomain),
		AttributeKey:                 e.AttributeKey,
		NewValueJson:                 e.NewValueJSON,
		ChangeSource:                 service.ToProtoHistoryChangeSource(e.ChangeSource),
		IsReappearancePregnancyWrite: e.IsReappearancePregnancyWrite,
		ServiceVersion:               e.ServiceVersion,
		RecordedAt:                   timestamppb.New(e.RecordedAt.UTC()),
	}
	if len(e.PreviousValueJSON) > 0 {
		out.PreviousValueJson = e.PreviousValueJSON
	}
	return out
}

func toProtoActiveDrug(d domain.MedicalDrugInterval) *characterv1.ActiveMedicalDrug {
	out := &characterv1.ActiveMedicalDrug{
		DrugCode:                toProtoDrugCode(d.DrugCode),
		IsActive:                d.IsActive,
		StartedAtSim:            timestamppb.New(d.StartedAtSim.UTC()),
		ContraceptionPillLapsed: d.ContraceptionPillLapsed,
	}
	if d.StoppedAtSim != nil {
		out.StoppedAtSim = timestamppb.New(d.StoppedAtSim.UTC())
	}
	return out
}

func toProtoOwnershipAgreement(a domain.OwnershipAgreement) *characterv1.OwnershipAgreement {
	out := &characterv1.OwnershipAgreement{
		AgreementId:         toProtoUUID(a.ID),
		ChildCharacterId:    toProtoUUID(a.ChildCharacterID),
		OriginGroupId:       toProtoUUIDPtr(a.OriginGroupID),
		MotherOwnerUserId:   toProtoUUIDPtr(a.MotherOwnerUserID),
		FatherOwnerUserId:   toProtoUUIDPtr(a.FatherOwnerUserID),
		ProposedOwnerUserId: toProtoUUIDPtr(a.ProposedOwnerUserID),
		Status:              toProtoAgreementStatus(a.Status),
		MotherOwnerAccepted: a.MotherOwnerAccepted,
		FatherOwnerAccepted: a.FatherOwnerAccepted,
		CreatedAt:           timestamppb.New(a.CreatedAt.UTC()),
	}
	if a.ResolvedAt != nil {
		out.ResolvedAt = timestamppb.New(a.ResolvedAt.UTC())
	}
	return out
}

func toProtoPageInfo(nextCursor string, hasMore bool) *commonv1.PageInfo {
	return &commonv1.PageInfo{
		NextCursor: nextCursor,
		HasMore:    hasMore,
	}
}

func fromProtoLineageDirection(d characterv1.LineageBranchDirection) (domain.LineageBranchDirection, error) {
	switch d {
	case characterv1.LineageBranchDirection_LINEAGE_BRANCH_DIRECTION_ANCESTORS:
		return domain.LineageDirectionAncestors, nil
	case characterv1.LineageBranchDirection_LINEAGE_BRANCH_DIRECTION_DESCENDANTS:
		return domain.LineageDirectionDescendants, nil
	default:
		return "", fmt.Errorf("%w: invalid lineage branch direction %s", domain.ErrInvalidArgument, d)
	}
}

func toProtoParentRole(r domain.ParentRole) characterv1.ParentRole {
	switch r {
	case domain.ParentRoleMother:
		return characterv1.ParentRole_PARENT_ROLE_MOTHER
	case domain.ParentRoleFather:
		return characterv1.ParentRole_PARENT_ROLE_FATHER
	default:
		return characterv1.ParentRole_PARENT_ROLE_UNSPECIFIED
	}
}

func toProtoOwnedLineageNode(n domain.OwnedLineageNode) *characterv1.OwnedLineageNode {
	out := &characterv1.OwnedLineageNode{
		Uuid:                 toProtoUUID(n.ID),
		Name:                 n.Name,
		Gender:               toProtoGender(n.Gender),
		BloodType:            toProtoBloodType(n.BloodType),
		LifecycleState:       toProtoLifecycleState(n.LifecycleState),
		LifeSimulationStatus: toProtoLifeSimulationStatus(n.LifeSimulationStatus),
		GenerationDepth:      n.GenerationDepth,
		DirectChildrenCount:  n.DirectChildrenCount,
		TwinCohortId:         toProtoUUIDPtr(n.TwinCohortID),
		OriginGroupId:        toProtoUUIDPtr(n.OriginGroupID),
		IsReplayImmutable:    n.IsReplayImmutable,
		SheetPath:            n.SheetPath,
		LineagePath:          n.LineagePath,
		PortraitPath:         n.PortraitPath,
	}
	if n.DateOfBirth != nil {
		out.DateOfBirth = toProtoSimDate(*n.DateOfBirth)
	}
	if n.DateOfDeath != nil {
		out.DateOfDeath = toProtoSimDate(*n.DateOfDeath)
	}
	return out
}

func toProtoLineageNode(n domain.LineageNode) *characterv1.LineageNode {
	if n.Owned != nil {
		return &characterv1.LineageNode{
			Node: &characterv1.LineageNode_Owned{
				Owned: toProtoOwnedLineageNode(*n.Owned),
			},
		}
	}
	red := &characterv1.RedactedLineageNode{}
	if n.Redacted != nil {
		red.Uuid = toProtoUUID(n.Redacted.ID)
		red.Name = n.Redacted.Name
		if n.Redacted.DateOfBirth != nil {
			red.DateOfBirth = toProtoSimDate(*n.Redacted.DateOfBirth)
		}
	}
	return &characterv1.LineageNode{
		Node: &characterv1.LineageNode_Redacted{
			Redacted: red,
		},
	}
}

func toProtoLineageNodes(nodes []domain.LineageNode) []*characterv1.LineageNode {
	out := make([]*characterv1.LineageNode, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, toProtoLineageNode(n))
	}
	return out
}

func toProtoLineageEdges(edges []domain.LineageEdge) []*characterv1.LineageEdge {
	out := make([]*characterv1.LineageEdge, 0, len(edges))
	for _, e := range edges {
		out = append(out, &characterv1.LineageEdge{
			ParentUuid:       toProtoUUID(e.ParentID),
			ChildUuid:        toProtoUUID(e.ChildID),
			ParentRole:       toProtoParentRole(e.Role),
			IsTwinCohortEdge: e.IsTwinCohortEdge,
		})
	}
	return out
}

func fromProtoTransferType(t characterv1.TransferType) (domain.TransferType, error) {
	switch t {
	case characterv1.TransferType_TRANSFER_TYPE_GIFT:
		return domain.TransferTypeGift, nil
	case characterv1.TransferType_TRANSFER_TYPE_REQUEST:
		return domain.TransferTypeRequest, nil
	default:
		return "", fmt.Errorf("%w: unsupported transfer_type %s", domain.ErrInvalidArgument, t)
	}
}

func fromProtoOptionalTransferScope(s characterv1.TransferScope) (*domain.TransferScope, error) {
	switch s {
	case characterv1.TransferScope_TRANSFER_SCOPE_UNSPECIFIED:
		return nil, nil
	case characterv1.TransferScope_TRANSFER_SCOPE_IN_GROUP:
		v := domain.TransferScopeInGroup
		return &v, nil
	case characterv1.TransferScope_TRANSFER_SCOPE_OUTSIDE_GROUP:
		v := domain.TransferScopeOutsideGroup
		return &v, nil
	default:
		return nil, fmt.Errorf("%w: unsupported expected_transfer_scope %s", domain.ErrInvalidArgument, s)
	}
}

func fromProtoTransferFilterScope(s characterv1.TransferFilterScope) (domain.TransferFilterScope, error) {
	switch s {
	case characterv1.TransferFilterScope_TRANSFER_FILTER_SCOPE_UNSPECIFIED,
		characterv1.TransferFilterScope_TRANSFER_FILTER_SCOPE_ALL_USER:
		return domain.TransferFilterAllUser, nil
	case characterv1.TransferFilterScope_TRANSFER_FILTER_SCOPE_INBOX:
		return domain.TransferFilterInbox, nil
	case characterv1.TransferFilterScope_TRANSFER_FILTER_SCOPE_OUTBOX:
		return domain.TransferFilterOutbox, nil
	case characterv1.TransferFilterScope_TRANSFER_FILTER_SCOPE_GROUP_GM:
		return domain.TransferFilterGroupGM, nil
	default:
		return "", fmt.Errorf("%w: unsupported transfer filter_scope %s", domain.ErrInvalidArgument, s)
	}
}

func fromProtoOptionalTransferStatus(s characterv1.TransferStatus) (*domain.TransferStatus, error) {
	var v domain.TransferStatus
	switch s {
	case characterv1.TransferStatus_TRANSFER_STATUS_UNSPECIFIED:
		return nil, nil
	case characterv1.TransferStatus_TRANSFER_STATUS_PENDING:
		v = domain.TransferStatusPending
	case characterv1.TransferStatus_TRANSFER_STATUS_COMPLETED:
		v = domain.TransferStatusCompleted
	case characterv1.TransferStatus_TRANSFER_STATUS_REVERTED:
		v = domain.TransferStatusReverted
	case characterv1.TransferStatus_TRANSFER_STATUS_DECLINED:
		v = domain.TransferStatusDeclined
	case characterv1.TransferStatus_TRANSFER_STATUS_CANCELLED: //nolint:misspell // Generated Protobuf enum uses double-L spelling.
		v = domain.TransferStatusCancelled
	case characterv1.TransferStatus_TRANSFER_STATUS_EXPIRED:
		v = domain.TransferStatusExpired
	default:
		return nil, fmt.Errorf("%w: unsupported transfer status_filter %s", domain.ErrInvalidArgument, s)
	}
	return &v, nil
}

func toProtoCharacterTransfer(tr domain.CharacterTransfer) *characterv1.CharacterTransfer {
	out := &characterv1.CharacterTransfer{
		TransferId:         toProtoUUID(tr.ID),
		CharacterId:        toProtoUUID(tr.CharacterID),
		CharacterName:      tr.CharacterName,
		TransferType:       toProtoTransferTypeEnum(tr.TransferType),
		TransferScope:      toProtoTransferScopeEnum(tr.TransferScope),
		GroupId:            toProtoUUIDPtr(tr.GroupID),
		FromUserId:         toProtoUUID(tr.FromUserID),
		ToUserId:           toProtoUUID(tr.ToUserID),
		InitiatorUserId:    toProtoUUID(tr.InitiatorUserID),
		Status:             toProtoTransferStatusEnum(tr.Status),
		CancellationReason: toProtoTransferCancellationReasonEnum(tr.CancellationReason),
		ProlongationCount:  tr.ProlongationCount,
		ExpiresAt:          timestamppb.New(tr.ExpiresAt.UTC()),
		IsReversible:       tr.IsReversible,
		RevertedByGmId:     toProtoUUIDPtr(tr.RevertedByGMID),
		ReversionReason:    tr.ReversionReason,
		Note:               tr.Note,
		ServiceVersion:     tr.ServiceVersion,
		CreatedAt:          timestamppb.New(tr.CreatedAt.UTC()),
	}
	if tr.FromUserAcceptedAt != nil {
		out.FromUserAcceptedAt = timestamppb.New(tr.FromUserAcceptedAt.UTC())
	}
	if tr.ToUserAcceptedAt != nil {
		out.ToUserAcceptedAt = timestamppb.New(tr.ToUserAcceptedAt.UTC())
	}
	if tr.LastProlongedAt != nil {
		out.LastProlongedAt = timestamppb.New(tr.LastProlongedAt.UTC())
	}
	if tr.CompletedAt != nil {
		out.CompletedAt = timestamppb.New(tr.CompletedAt.UTC())
	}
	if tr.IrreversibleAt != nil {
		out.IrreversibleAt = timestamppb.New(tr.IrreversibleAt.UTC())
	}
	if tr.RevertedAt != nil {
		out.RevertedAt = timestamppb.New(tr.RevertedAt.UTC())
	}
	return out
}

func toProtoTransferTypeEnum(t domain.TransferType) characterv1.TransferType {
	switch t {
	case domain.TransferTypeGift:
		return characterv1.TransferType_TRANSFER_TYPE_GIFT
	case domain.TransferTypeRequest:
		return characterv1.TransferType_TRANSFER_TYPE_REQUEST
	default:
		return characterv1.TransferType_TRANSFER_TYPE_UNSPECIFIED
	}
}

func toProtoTransferScopeEnum(s domain.TransferScope) characterv1.TransferScope {
	switch s {
	case domain.TransferScopeInGroup:
		return characterv1.TransferScope_TRANSFER_SCOPE_IN_GROUP
	case domain.TransferScopeOutsideGroup:
		return characterv1.TransferScope_TRANSFER_SCOPE_OUTSIDE_GROUP
	default:
		return characterv1.TransferScope_TRANSFER_SCOPE_UNSPECIFIED
	}
}

func toProtoTransferStatusEnum(s domain.TransferStatus) characterv1.TransferStatus {
	switch s {
	case domain.TransferStatusPending:
		return characterv1.TransferStatus_TRANSFER_STATUS_PENDING
	case domain.TransferStatusCompleted:
		return characterv1.TransferStatus_TRANSFER_STATUS_COMPLETED
	case domain.TransferStatusReverted:
		return characterv1.TransferStatus_TRANSFER_STATUS_REVERTED
	case domain.TransferStatusDeclined:
		return characterv1.TransferStatus_TRANSFER_STATUS_DECLINED
	case domain.TransferStatusCancelled:
		return characterv1.TransferStatus_TRANSFER_STATUS_CANCELLED //nolint:misspell // Generated Protobuf enum uses double-L spelling.
	case domain.TransferStatusExpired:
		return characterv1.TransferStatus_TRANSFER_STATUS_EXPIRED
	default:
		return characterv1.TransferStatus_TRANSFER_STATUS_UNSPECIFIED
	}
}

func toProtoTransferCancellationReasonEnum(r domain.TransferCancellationReason) characterv1.TransferCancellationReason {
	switch r {
	case domain.TransferCancelInitiatorWithdrawn:
		return characterv1.TransferCancellationReason_TRANSFER_CANCELLATION_REASON_INITIATOR_WITHDRAWN
	case domain.TransferCancelGroupEnded:
		return characterv1.TransferCancellationReason_TRANSFER_CANCELLATION_REASON_GROUP_ENDED
	case domain.TransferCancelContextChanged:
		return characterv1.TransferCancellationReason_TRANSFER_CANCELLATION_REASON_CONTEXT_CHANGED
	case domain.TransferCancelUserInactive:
		return characterv1.TransferCancellationReason_TRANSFER_CANCELLATION_REASON_USER_INACTIVE
	case domain.TransferCancelGMReversalSuperseded:
		return characterv1.TransferCancellationReason_TRANSFER_CANCELLATION_REASON_GM_REVERSAL_SUPERSEDED
	default:
		return characterv1.TransferCancellationReason_TRANSFER_CANCELLATION_REASON_UNSPECIFIED
	}
}
