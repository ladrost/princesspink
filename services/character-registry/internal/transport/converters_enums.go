// SPDX-License-Identifier: BSD-3-Clause

package transport

import (
	characterv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/character/v1"
	commonv1 "github.com/ladrost/princesspink/libs/proto/gen/go/princesspink/common/v1"
	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/domain"
)

func toProtoUUID(id uuid.UUID) *commonv1.Uuid {
	return &commonv1.Uuid{Value: id.String()}
}

func toProtoUUIDPtr(id *uuid.UUID) *commonv1.Uuid {
	if id == nil || id.IsNil() {
		return nil
	}
	return &commonv1.Uuid{Value: id.String()}
}

func toProtoSimDate(d domain.SimDate) *commonv1.SimDate {
	return &commonv1.SimDate{
		Year:  int32(d.Year),  //nolint:gosec // Calendar year fits within int32.
		Month: int32(d.Month), //nolint:gosec // Calendar month [1..12] fits within int32.
		Day:   int32(d.Day),   //nolint:gosec // Calendar day [1..31] fits within int32.
	}
}

func toProtoCreationSource(s domain.CreationSource) characterv1.CreationSource {
	switch s {
	case domain.CreationSourceConception:
		return characterv1.CreationSource_CREATION_SOURCE_CONCEPTION
	case domain.CreationSourceSystemSeed:
		return characterv1.CreationSource_CREATION_SOURCE_SYSTEM_SEED
	case domain.CreationSourceGMNPC:
		return characterv1.CreationSource_CREATION_SOURCE_GM_NPC
	case domain.CreationSourcePlayerNewFamily:
		return characterv1.CreationSource_CREATION_SOURCE_PLAYER_NEW_FAMILY
	case domain.CreationSourcePlayerGroupJoin:
		return characterv1.CreationSource_CREATION_SOURCE_PLAYER_GROUP_JOIN
	default:
		return characterv1.CreationSource_CREATION_SOURCE_UNSPECIFIED
	}
}

func toProtoGender(g domain.Gender) characterv1.Gender {
	switch g {
	case domain.GenderFemale:
		return characterv1.Gender_GENDER_FEMALE
	case domain.GenderMale:
		return characterv1.Gender_GENDER_MALE
	default:
		return characterv1.Gender_GENDER_UNSPECIFIED
	}
}

func toProtoBloodType(b domain.BloodType) characterv1.BloodType {
	switch b {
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

func toProtoLifecycleState(s domain.LifecycleState) characterv1.LifecycleState {
	switch s {
	case domain.LifecycleConceived:
		return characterv1.LifecycleState_LIFECYCLE_STATE_CONCEIVED
	case domain.LifecycleGestating:
		return characterv1.LifecycleState_LIFECYCLE_STATE_GESTATING
	case domain.LifecycleAlive:
		return characterv1.LifecycleState_LIFECYCLE_STATE_ALIVE
	case domain.LifecycleDeceased:
		return characterv1.LifecycleState_LIFECYCLE_STATE_DECEASED
	default:
		return characterv1.LifecycleState_LIFECYCLE_STATE_UNSPECIFIED
	}
}

func toProtoLifeSimulationStatus(s domain.LifeSimulationStatus) characterv1.LifeSimulationStatus {
	switch s {
	case domain.LifeSimulationStatusLiveSimulating:
		return characterv1.LifeSimulationStatus_LIFE_SIMULATION_STATUS_LIVE_SIMULATING
	case domain.LifeSimulationStatusCompleted:
		return characterv1.LifeSimulationStatus_LIFE_SIMULATION_STATUS_COMPLETED
	default:
		return characterv1.LifeSimulationStatus_LIFE_SIMULATION_STATUS_UNSPECIFIED
	}
}

func toProtoSimulationMode(m domain.SimulationMode) characterv1.SimulationMode {
	switch m {
	case domain.SimulationModeLivePrimary:
		return characterv1.SimulationMode_SIMULATION_MODE_LIVE_PRIMARY
	case domain.SimulationModeReplayImmutable:
		return characterv1.SimulationMode_SIMULATION_MODE_REPLAY_IMMUTABLE
	default:
		return characterv1.SimulationMode_SIMULATION_MODE_UNSPECIFIED
	}
}

func toProtoDiscoveryMode(m domain.DiscoveryMode) characterv1.DiscoveryMode {
	switch m {
	case domain.DiscoveryModeClinicalTransparent:
		return characterv1.DiscoveryMode_DISCOVERY_MODE_CLINICAL_TRANSPARENT
	case domain.DiscoveryModeRealisticFog:
		return characterv1.DiscoveryMode_DISCOVERY_MODE_REALISTIC_FOG
	default:
		return characterv1.DiscoveryMode_DISCOVERY_MODE_UNSPECIFIED
	}
}

func toProtoNaturalCause(c domain.NaturalCauseCategory) characterv1.NaturalCauseCategory {
	switch c {
	case domain.NaturalCauseBreastNeoplasm:
		return characterv1.NaturalCauseCategory_NATURAL_CAUSE_CATEGORY_BREAST_NEOPLASM_NATURAL
	case domain.NaturalCauseCardiovascular:
		return characterv1.NaturalCauseCategory_NATURAL_CAUSE_CATEGORY_CARDIOVASCULAR_NATURAL
	case domain.NaturalCauseRespiratory:
		return characterv1.NaturalCauseCategory_NATURAL_CAUSE_CATEGORY_RESPIRATORY_NATURAL
	case domain.NaturalCauseMetabolic:
		return characterv1.NaturalCauseCategory_NATURAL_CAUSE_CATEGORY_METABOLIC_NATURAL
	case domain.NaturalCauseInfectious:
		return characterv1.NaturalCauseCategory_NATURAL_CAUSE_CATEGORY_INFECTIOUS_NATURAL
	case domain.NaturalCauseSenescence:
		return characterv1.NaturalCauseCategory_NATURAL_CAUSE_CATEGORY_SENESCENCE_NATURAL
	case domain.NaturalCausePrenatalLoss:
		return characterv1.NaturalCauseCategory_NATURAL_CAUSE_CATEGORY_PRENATAL_LOSS
	case domain.NaturalCauseOther:
		return characterv1.NaturalCauseCategory_NATURAL_CAUSE_CATEGORY_OTHER_NATURAL
	default:
		return characterv1.NaturalCauseCategory_NATURAL_CAUSE_CATEGORY_UNSPECIFIED
	}
}

func toProtoHeartHealth(s string) characterv1.HeartHealth {
	switch s {
	case "ILL":
		return characterv1.HeartHealth_HEART_HEALTH_ILL
	case "HEALTHY_NOT_SPORTY":
		return characterv1.HeartHealth_HEART_HEALTH_HEALTHY_NOT_SPORTY
	case "HEALTHY_NORMAL":
		return characterv1.HeartHealth_HEART_HEALTH_HEALTHY_NORMAL
	case "HEALTHY_SPORTY":
		return characterv1.HeartHealth_HEART_HEALTH_HEALTHY_SPORTY
	default:
		return characterv1.HeartHealth_HEART_HEALTH_UNSPECIFIED
	}
}

func toProtoMuscleCondition(s string) characterv1.MuscleCondition {
	switch s {
	case "WEAK":
		return characterv1.MuscleCondition_MUSCLE_CONDITION_WEAK
	case "NORMAL":
		return characterv1.MuscleCondition_MUSCLE_CONDITION_NORMAL
	case "SPORTY":
		return characterv1.MuscleCondition_MUSCLE_CONDITION_SPORTY
	case "BODY_BUILDER":
		return characterv1.MuscleCondition_MUSCLE_CONDITION_BODY_BUILDER
	default:
		return characterv1.MuscleCondition_MUSCLE_CONDITION_UNSPECIFIED
	}
}

func toProtoRespiratoryHealth(s string) characterv1.RespiratoryHealth {
	switch s {
	case "IMPAIRED":
		return characterv1.RespiratoryHealth_RESPIRATORY_HEALTH_IMPAIRED
	case "BELOW_AVERAGE":
		return characterv1.RespiratoryHealth_RESPIRATORY_HEALTH_BELOW_AVERAGE
	case "NORMAL":
		return characterv1.RespiratoryHealth_RESPIRATORY_HEALTH_NORMAL
	case "ATHLETIC":
		return characterv1.RespiratoryHealth_RESPIRATORY_HEALTH_ATHLETIC
	default:
		return characterv1.RespiratoryHealth_RESPIRATORY_HEALTH_UNSPECIFIED
	}
}

func toProtoMetabolicHealth(s string) characterv1.MetabolicHealth {
	switch s {
	case "IMPAIRED":
		return characterv1.MetabolicHealth_METABOLIC_HEALTH_IMPAIRED
	case "BORDERLINE":
		return characterv1.MetabolicHealth_METABOLIC_HEALTH_BORDERLINE
	case "NORMAL":
		return characterv1.MetabolicHealth_METABOLIC_HEALTH_NORMAL
	case "OPTIMAL":
		return characterv1.MetabolicHealth_METABOLIC_HEALTH_OPTIMAL
	default:
		return characterv1.MetabolicHealth_METABOLIC_HEALTH_UNSPECIFIED
	}
}

func toProtoImmuneHealth(s string) characterv1.ImmuneHealth {
	switch s {
	case "COMPROMISED":
		return characterv1.ImmuneHealth_IMMUNE_HEALTH_COMPROMISED
	case "BELOW_AVERAGE":
		return characterv1.ImmuneHealth_IMMUNE_HEALTH_BELOW_AVERAGE
	case "NORMAL":
		return characterv1.ImmuneHealth_IMMUNE_HEALTH_NORMAL
	case "ROBUST":
		return characterv1.ImmuneHealth_IMMUNE_HEALTH_ROBUST
	default:
		return characterv1.ImmuneHealth_IMMUNE_HEALTH_UNSPECIFIED
	}
}

func toProtoSleepQuality(s string) characterv1.SleepRecoveryQuality {
	switch s {
	case "POOR":
		return characterv1.SleepRecoveryQuality_SLEEP_RECOVERY_QUALITY_POOR
	case "FAIR":
		return characterv1.SleepRecoveryQuality_SLEEP_RECOVERY_QUALITY_FAIR
	case "GOOD":
		return characterv1.SleepRecoveryQuality_SLEEP_RECOVERY_QUALITY_GOOD
	case "OPTIMAL":
		return characterv1.SleepRecoveryQuality_SLEEP_RECOVERY_QUALITY_OPTIMAL
	default:
		return characterv1.SleepRecoveryQuality_SLEEP_RECOVERY_QUALITY_UNSPECIFIED
	}
}

func toProtoStressLevel(s string) characterv1.StressLevel {
	switch s {
	case "LOW":
		return characterv1.StressLevel_STRESS_LEVEL_LOW
	case "MODERATE":
		return characterv1.StressLevel_STRESS_LEVEL_MODERATE
	case "ELEVATED":
		return characterv1.StressLevel_STRESS_LEVEL_ELEVATED
	case "HIGH":
		return characterv1.StressLevel_STRESS_LEVEL_HIGH
	default:
		return characterv1.StressLevel_STRESS_LEVEL_UNSPECIFIED
	}
}

func toProtoClimacteriumState(s domain.ClimacteriumState) characterv1.ClimacteriumState {
	switch s {
	case domain.ClimacteriumPreMenarche:
		return characterv1.ClimacteriumState_CLIMACTERIUM_STATE_PRE_MENARCHE
	case domain.ClimacteriumReproductive:
		return characterv1.ClimacteriumState_CLIMACTERIUM_STATE_REPRODUCTIVE
	case domain.ClimacteriumPerimenopausal:
		return characterv1.ClimacteriumState_CLIMACTERIUM_STATE_PERIMENOPAUSAL
	case domain.ClimacteriumClimacteric:
		return characterv1.ClimacteriumState_CLIMACTERIUM_STATE_CLIMACTERIC
	default:
		return characterv1.ClimacteriumState_CLIMACTERIUM_STATE_UNSPECIFIED
	}
}

func toProtoCyclePhase(p domain.OvarianCyclePhase) characterv1.OvarianCyclePhase {
	switch p {
	case domain.OvarianPhasePreMenarche:
		return characterv1.OvarianCyclePhase_OVARIAN_CYCLE_PHASE_PRE_MENARCHE
	case domain.OvarianPhaseMenstrual:
		return characterv1.OvarianCyclePhase_OVARIAN_CYCLE_PHASE_MENSTRUAL
	case domain.OvarianPhaseFollicular:
		return characterv1.OvarianCyclePhase_OVARIAN_CYCLE_PHASE_FOLLICULAR
	case domain.OvarianPhaseOvulation:
		return characterv1.OvarianCyclePhase_OVARIAN_CYCLE_PHASE_OVULATION
	case domain.OvarianPhaseLuteal:
		return characterv1.OvarianCyclePhase_OVARIAN_CYCLE_PHASE_LUTEAL
	case domain.OvarianPhasePregnant:
		return characterv1.OvarianCyclePhase_OVARIAN_CYCLE_PHASE_PREGNANT
	case domain.OvarianPhasePostpartumRecovery:
		return characterv1.OvarianCyclePhase_OVARIAN_CYCLE_PHASE_POSTPARTUM_RECOVERY
	case domain.OvarianPhasePostLossRecovery:
		return characterv1.OvarianCyclePhase_OVARIAN_CYCLE_PHASE_POST_LOSS_RECOVERY
	case domain.OvarianPhasePerimenopausal:
		return characterv1.OvarianCyclePhase_OVARIAN_CYCLE_PHASE_PERIMENOPAUSAL
	case domain.OvarianPhaseClimacteric:
		return characterv1.OvarianCyclePhase_OVARIAN_CYCLE_PHASE_CLIMACTERIC
	default:
		return characterv1.OvarianCyclePhase_OVARIAN_CYCLE_PHASE_UNSPECIFIED
	}
}

func toProtoDesireState(s domain.DesireState) characterv1.DesireState {
	switch s {
	case domain.DesireStatePrePubertal:
		return characterv1.DesireState_DESIRE_STATE_PRE_PUBERTAL
	case domain.DesireStateRefractorySatisfied:
		return characterv1.DesireState_DESIRE_STATE_REFRACTORY_SATISFIED
	case domain.DesireStateRefractoryLocked:
		return characterv1.DesireState_DESIRE_STATE_REFRACTORY_LOCKED
	case domain.DesireStateSatisfied:
		return characterv1.DesireState_DESIRE_STATE_SATISFIED
	case domain.DesireStateLowDesire:
		return characterv1.DesireState_DESIRE_STATE_LOW_DESIRE
	case domain.DesireStateReceptive:
		return characterv1.DesireState_DESIRE_STATE_RECEPTIVE
	case domain.DesireStateHighDesire:
		return characterv1.DesireState_DESIRE_STATE_HIGH_DESIRE
	case domain.DesireStatePeakDesire:
		return characterv1.DesireState_DESIRE_STATE_PEAK_DESIRE
	case domain.DesireStateDeceased:
		return characterv1.DesireState_DESIRE_STATE_DECEASED
	default:
		return characterv1.DesireState_DESIRE_STATE_UNSPECIFIED
	}
}

func toProtoBreastSizeBand(b domain.BreastSizeBand) characterv1.BreastSizeBand {
	switch b {
	case domain.BreastSizePrePubertal:
		return characterv1.BreastSizeBand_BREAST_SIZE_BAND_PRE_PUBERTAL
	case domain.BreastSizeDeveloping:
		return characterv1.BreastSizeBand_BREAST_SIZE_BAND_DEVELOPING
	case domain.BreastSizeVerySmall:
		return characterv1.BreastSizeBand_BREAST_SIZE_BAND_VERY_SMALL
	case domain.BreastSizeSmall:
		return characterv1.BreastSizeBand_BREAST_SIZE_BAND_SMALL
	case domain.BreastSizeSmallMedium:
		return characterv1.BreastSizeBand_BREAST_SIZE_BAND_SMALL_MEDIUM
	case domain.BreastSizeMedium:
		return characterv1.BreastSizeBand_BREAST_SIZE_BAND_MEDIUM
	case domain.BreastSizeMediumLarge:
		return characterv1.BreastSizeBand_BREAST_SIZE_BAND_MEDIUM_LARGE
	case domain.BreastSizeLarge:
		return characterv1.BreastSizeBand_BREAST_SIZE_BAND_LARGE
	case domain.BreastSizeVeryLarge:
		return characterv1.BreastSizeBand_BREAST_SIZE_BAND_VERY_LARGE
	default:
		return characterv1.BreastSizeBand_BREAST_SIZE_BAND_UNSPECIFIED
	}
}

func toProtoBreastStage(st domain.BreastAgeAppearanceStage) characterv1.BreastAgeAppearanceStage {
	switch st {
	case domain.BreastStagePrePubertal:
		return characterv1.BreastAgeAppearanceStage_BREAST_AGE_APPEARANCE_STAGE_PRE_PUBERTAL
	case domain.BreastStageAdolescentMaturing:
		return characterv1.BreastAgeAppearanceStage_BREAST_AGE_APPEARANCE_STAGE_ADOLESCENT_MATURING
	case domain.BreastStageYouthfulFirm:
		return characterv1.BreastAgeAppearanceStage_BREAST_AGE_APPEARANCE_STAGE_YOUTHFUL_FIRM
	case domain.BreastStageMatureBalanced:
		return characterv1.BreastAgeAppearanceStage_BREAST_AGE_APPEARANCE_STAGE_MATURE_BALANCED
	case domain.BreastStagePerimenopausalInvoluting:
		return characterv1.BreastAgeAppearanceStage_BREAST_AGE_APPEARANCE_STAGE_PERIMENOPAUSAL_INVOLUTING
	case domain.BreastStagePostmenopausalAtrophic:
		return characterv1.BreastAgeAppearanceStage_BREAST_AGE_APPEARANCE_STAGE_POSTMENOPAUSAL_ATROPHIC
	default:
		return characterv1.BreastAgeAppearanceStage_BREAST_AGE_APPEARANCE_STAGE_UNSPECIFIED
	}
}

func toProtoBreastAcheSeverity(sev domain.BreastAcheSeverity) characterv1.BreastAcheSeverity {
	switch sev {
	case domain.BreastAcheNone:
		return characterv1.BreastAcheSeverity_BREAST_ACHE_SEVERITY_NONE
	case domain.BreastAcheMild:
		return characterv1.BreastAcheSeverity_BREAST_ACHE_SEVERITY_MILD
	case domain.BreastAcheModerate:
		return characterv1.BreastAcheSeverity_BREAST_ACHE_SEVERITY_MODERATE
	case domain.BreastAcheSevere:
		return characterv1.BreastAcheSeverity_BREAST_ACHE_SEVERITY_SEVERE
	case domain.BreastAcheAcuteEngorgement:
		return characterv1.BreastAcheSeverity_BREAST_ACHE_SEVERITY_ACUTE_ENGORGEMENT
	default:
		return characterv1.BreastAcheSeverity_BREAST_ACHE_SEVERITY_UNSPECIFIED
	}
}

func toProtoDrugCode(c domain.MedicalDrugCode) characterv1.MedicalDrugCode {
	switch c {
	case domain.MedicalDrugViagra:
		return characterv1.MedicalDrugCode_MEDICAL_DRUG_CODE_VIAGRA
	case domain.MedicalDrugContraceptionPill:
		return characterv1.MedicalDrugCode_MEDICAL_DRUG_CODE_CONTRACEPTION_PILL
	default:
		return characterv1.MedicalDrugCode_MEDICAL_DRUG_CODE_UNSPECIFIED
	}
}

func toProtoBondType(b domain.PartnerBondType) characterv1.PartnerBondType {
	switch b {
	case domain.PartnerBondAcquaintance:
		return characterv1.PartnerBondType_PARTNER_BOND_TYPE_ACQUAINTANCE
	case domain.PartnerBondPartner:
		return characterv1.PartnerBondType_PARTNER_BOND_TYPE_PARTNER
	case domain.PartnerBondSpouse:
		return characterv1.PartnerBondType_PARTNER_BOND_TYPE_SPOUSE
	case domain.PartnerBondCoParent:
		return characterv1.PartnerBondType_PARTNER_BOND_TYPE_CO_PARENT
	default:
		return characterv1.PartnerBondType_PARTNER_BOND_TYPE_UNSPECIFIED
	}
}

func toProtoPregnancyOutcome(o domain.PregnancyOutcome) characterv1.PregnancyOutcome {
	switch o {
	case domain.PregnancyOutcomeOngoing:
		return characterv1.PregnancyOutcome_PREGNANCY_OUTCOME_ONGOING
	case domain.PregnancyOutcomeLiveBirth:
		return characterv1.PregnancyOutcome_PREGNANCY_OUTCOME_LIVE_BIRTH
	case domain.PregnancyOutcomePrenatalLoss:
		return characterv1.PregnancyOutcome_PREGNANCY_OUTCOME_PRENATAL_LOSS
	default:
		return characterv1.PregnancyOutcome_PREGNANCY_OUTCOME_UNSPECIFIED
	}
}

func toProtoPrenatalLossStage(s domain.PrenatalLossStage) characterv1.PrenatalLossStage {
	switch s {
	case domain.PrenatalLossPreImplantation:
		return characterv1.PrenatalLossStage_PRENATAL_LOSS_STAGE_PRE_IMPLANTATION_LOSS
	case domain.PrenatalLossEarlyMiscarriage:
		return characterv1.PrenatalLossStage_PRENATAL_LOSS_STAGE_EARLY_MISCARRIAGE
	case domain.PrenatalLossLateMiscarriage:
		return characterv1.PrenatalLossStage_PRENATAL_LOSS_STAGE_LATE_MISCARRIAGE
	case domain.PrenatalLossStillbirth:
		return characterv1.PrenatalLossStage_PRENATAL_LOSS_STAGE_STILLBIRTH
	default:
		return characterv1.PrenatalLossStage_PRENATAL_LOSS_STAGE_UNSPECIFIED
	}
}

func toProtoClinicalRiskBand(s string) characterv1.ClinicalRiskBand {
	switch s {
	case "LOW":
		return characterv1.ClinicalRiskBand_CLINICAL_RISK_BAND_LOW
	case "MODERATE":
		return characterv1.ClinicalRiskBand_CLINICAL_RISK_BAND_MODERATE
	case "ELEVATED":
		return characterv1.ClinicalRiskBand_CLINICAL_RISK_BAND_ELEVATED
	case "HIGH":
		return characterv1.ClinicalRiskBand_CLINICAL_RISK_BAND_HIGH
	default:
		return characterv1.ClinicalRiskBand_CLINICAL_RISK_BAND_UNSPECIFIED
	}
}

func toProtoAgreementStatus(s domain.OwnershipAgreementStatus) characterv1.OwnershipAgreementStatus {
	switch s {
	case domain.AgreementStatusPending:
		return characterv1.OwnershipAgreementStatus_OWNERSHIP_AGREEMENT_STATUS_PENDING
	case domain.AgreementStatusAgreed:
		return characterv1.OwnershipAgreementStatus_OWNERSHIP_AGREEMENT_STATUS_AGREED
	case domain.AgreementStatusContested:
		return characterv1.OwnershipAgreementStatus_OWNERSHIP_AGREEMENT_STATUS_CONTESTED
	case domain.AgreementStatusClosedPrenatalLoss:
		return characterv1.OwnershipAgreementStatus_OWNERSHIP_AGREEMENT_STATUS_CLOSED_PRENATAL_LOSS
	default:
		return characterv1.OwnershipAgreementStatus_OWNERSHIP_AGREEMENT_STATUS_UNSPECIFIED
	}
}

func fromProtoAgreementStatus(s characterv1.OwnershipAgreementStatus) *domain.OwnershipAgreementStatus {
	var out domain.OwnershipAgreementStatus
	switch s {
	case characterv1.OwnershipAgreementStatus_OWNERSHIP_AGREEMENT_STATUS_PENDING:
		out = domain.AgreementStatusPending
	case characterv1.OwnershipAgreementStatus_OWNERSHIP_AGREEMENT_STATUS_AGREED:
		out = domain.AgreementStatusAgreed
	case characterv1.OwnershipAgreementStatus_OWNERSHIP_AGREEMENT_STATUS_CONTESTED:
		out = domain.AgreementStatusContested
	case characterv1.OwnershipAgreementStatus_OWNERSHIP_AGREEMENT_STATUS_CLOSED_PRENATAL_LOSS:
		out = domain.AgreementStatusClosedPrenatalLoss
	default:
		return nil
	}
	return &out
}
