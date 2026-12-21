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
