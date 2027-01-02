// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"fmt"
	"math"
)

const (
	// ReferenceModelVersion identifies the versioned musculoskeletal growth,
	// sarcopenia, and downstream lean-mass guidance specification embedded in
	// this stateless Phase 2 calculator.
	ReferenceModelVersion = "musculoskeletal-tier-guidance-v1"

	bmiTargetCalculator      = "attr-bmi"
	bodyFatTargetCalculator  = "attr-body-fat-index"
	vitalityTargetCalculator = "attr-health-vitality"

	// RecommendedMusculoskeletalVitalityWeight is the axis weight recommended
	// for muscle_condition inside attr-health-vitality's 9-indicator biological
	// vitality synthesis (Concept §2.4, ROADMAP P2-33).
	RecommendedMusculoskeletalVitalityWeight = 0.11

	midAdultMinYears      = 35.0
	lateAdultMinYears     = 50.0
	advancedElderMinYears = 80.0
)

// GrowthPhase classifies the lifespan skeletal-muscle growth, maintenance, or
// sarcopenia phase evaluated for a born character.
type GrowthPhase string

const (
	// GrowthPhaseNeonatalMyogenesis indicates newborn baseline myofiber maturation.
	GrowthPhaseNeonatalMyogenesis GrowthPhase = "NEONATAL_MYOGENESIS"

	// GrowthPhaseInfantMotorDevelopment indicates infant neuromuscular coordination growth.
	GrowthPhaseInfantMotorDevelopment GrowthPhase = "INFANT_MOTOR_DEVELOPMENT"

	// GrowthPhaseChildhoodGrowth indicates prepubertal linear and somatic muscle growth.
	GrowthPhaseChildhoodGrowth GrowthPhase = "CHILDHOOD_GROWTH"

	// GrowthPhasePubertalAccrual indicates adolescent endocrine-driven lean-mass accrual.
	GrowthPhasePubertalAccrual GrowthPhase = "PUBERTAL_ACCRUAL"

	// GrowthPhasePeakAdultMass indicates young-adult peak anabolic muscle potential (18–<35 yrs).
	GrowthPhasePeakAdultMass GrowthPhase = "PEAK_ADULT_MASS"

	// GrowthPhaseMidAdultMaintenance indicates mid-adult maintenance phase (35–<50 yrs).
	GrowthPhaseMidAdultMaintenance GrowthPhase = "MID_ADULT_MAINTENANCE"

	// GrowthPhaseLateAdultPreSarcopenic indicates late-adult pre-sarcopenic transition (50–<65 yrs).
	GrowthPhaseLateAdultPreSarcopenic GrowthPhase = "LATE_ADULT_PRE_SARCOPENIC"

	// GrowthPhaseElderSarcopeniaWindow indicates advanced-age sarcopenia window (>= 65 yrs).
	GrowthPhaseElderSarcopeniaWindow GrowthPhase = "ELDER_SARCOPENIA_WINDOW"
)

// SarcopeniaRiskBand classifies age-stage and conditioning-calibrated risk of
// age-related skeletal muscle mass decline.
type SarcopeniaRiskBand string

const (
	// SarcopeniaRiskNone indicates non-sarcopenic growth or young-adult baseline.
	SarcopeniaRiskNone SarcopeniaRiskBand = "NONE"

	// SarcopeniaRiskLow indicates strong lean-mass reserve offsetting age-related loss.
	SarcopeniaRiskLow SarcopeniaRiskBand = "LOW"

	// SarcopeniaRiskModerate indicates typical age-expected muscle attenuation.
	SarcopeniaRiskModerate SarcopeniaRiskBand = "MODERATE"

	// SarcopeniaRiskElevated indicates heightened lean-mass vulnerability requiring loading.
	SarcopeniaRiskElevated SarcopeniaRiskBand = "ELEVATED"

	// SarcopeniaRiskHigh indicates pronounced elder sarcopenic deconditioning.
	SarcopeniaRiskHigh SarcopeniaRiskBand = "HIGH"
)

// HypertrophyPotentialBand classifies physiological responsiveness to
// progressive resistance loading across developmental stages.
type HypertrophyPotentialBand string

const (
	// HypertrophyPrepubertalLimited indicates prepubertal endocrine limits on hypertrophy.
	HypertrophyPrepubertalLimited HypertrophyPotentialBand = "PREPUBERTAL_LIMITED"

	// HypertrophyPubertalRising indicates rising adolescent anabolic responsiveness.
	HypertrophyPubertalRising HypertrophyPotentialBand = "PUBERTAL_RISING"

	// HypertrophyPeakAnabolic indicates peak young-adult hypertrophic capacity.
	HypertrophyPeakAnabolic HypertrophyPotentialBand = "PEAK_ANABOLIC"

	// HypertrophyMaintenanceResponsive indicates preserved mid/late-adult adaptive capacity.
	HypertrophyMaintenanceResponsive HypertrophyPotentialBand = "MAINTENANCE_RESPONSIVE"

	// HypertrophySarcopeniaProtective indicates elder loading focused on preserving functional reserve.
	HypertrophySarcopeniaProtective HypertrophyPotentialBand = "SARCOPENIA_PROTECTIVE"
)

// BMICautionBand guides downstream attr-bmi (P2-22) on interpreting BMI in the
// presence of high lean skeletal mass or low muscular reserve.
type BMICautionBand string

const (
	// BMICautionNone indicates standard BMI adiposity interpretation applies.
	BMICautionNone BMICautionBand = "NONE"

	// BMICautionLowLeanMass indicates normal BMI may understate relative adiposity due to WEAK lean mass.
	BMICautionLowLeanMass BMICautionBand = "LOW_LEAN_MASS_CAUTION"

	// BMICautionAthleticLeanMass indicates SPORTY lean mass raises BMI slightly without excess adiposity.
	BMICautionAthleticLeanMass BMICautionBand = "ATHLETIC_LEAN_MASS_NOTE"

	// BMICautionHighLeanMassOverride indicates BODY_BUILDER skeletal muscle mass strongly elevates BMI independent of excess adiposity.
	BMICautionHighLeanMassOverride BMICautionBand = "HIGH_LEAN_MASS_OVERRIDE_NOTE"
)

// DevelopmentalMuscleContext carries age-stage growth, pubertal accrual, and
// sarcopenia annotations for a born character (Concept §2.4, ROADMAP P2-16).
type DevelopmentalMuscleContext struct {
	GrowthPhase                 GrowthPhase
	SarcopeniaRiskBand          SarcopeniaRiskBand
	HypertrophyPotentialBand    HypertrophyPotentialBand
	DevelopmentalAnnotation     string
	SexDifferentiationNote      string
	PhysiologicalStageNote      string
	SarcopeniaAttenuationFactor float64
	ResistanceTrainingEligible  bool
	HypertrophyEligible         bool
	TierPhysiologicallyTypical  bool
}

// TrainingAdaptationContext summarizes how active role-play strength training
// interacts with developmental stage, simulation lock state, and current
// musculoskeletal tier (Concept §2.4, §2.8).
type TrainingAdaptationContext struct {
	WeeklyStrengthMinutes         *int
	TrainingConsistencyPct        *float64
	SustainedWeeks                *int
	StrengthTrainingLevel         StrengthTrainingLevel
	ActivityStatus                TrainingActivityStatus
	TrainingTrend                 TrainingTrend
	NextTargetTier                MuscleCondition
	Narrative                     string
	DevelopmentalTrainingEligible bool
	HasActiveRPTraining           bool
}

// BMIInterpretationGuidance supplies lean-mass interpretation notes consumed
// downstream by services/attr-bmi (P2-22) to distinguish muscular weight from
// excess adiposity (Concept §2.4).
type BMIInterpretationGuidance struct {
	TargetCalculator                string
	BMIClassificationCautionBand    BMICautionBand
	AdiposityDisambiguationNote     string
	Narrative                       string
	ExpectedBMILeanShiftKGM2        float64
	MuscularWeightDistinctionActive bool
}

// BodyFatIndexGuidance supplies sex-, stage-, and conditioning-calibrated
// lean-mass and adiposity adjustment cues consumed downstream by
// services/attr-body-fat-index (P2-25) and companion body-composition services
// (attr-lean-body-mass, attr-muscle-mass, attr-bone-mass, attr-bmr).
type BodyFatIndexGuidance struct {
	TargetCalculator                 string
	LeanMassInterpretationNote       string
	Narrative                        string
	BodyFatPercentageOffsetPct       float64
	EssentialFatFloorPct             float64
	ExpectedLeanMassFractionShift    float64
	ExpectedSkeletalMuscleShareOfLBM float64
	BoneLoadingStimulusFactor        float64
	BMRLeanMassMultiplierCue         float64
}

// HealthVitalityGuidance supplies the musculoskeletal sub-score, recommended
// synthesis weight, and clinical narrative consumed downstream by
// services/attr-health-vitality (P2-33).
type HealthVitalityGuidance struct {
	TargetCalculator             string
	VitalityBand                 string
	VitalityTrend                string
	Narrative                    string
	MusculoskeletalVitalityScore float64
	RecommendedAxisWeight        float64
}

func buildDevelopmentalMuscleContext(
	stage DevelopmentalStage,
	ageYears float64,
	gender Gender,
	tier MuscleCondition,
	isDeceased bool,
) DevelopmentalMuscleContext {
	growthPhase := classifyGrowthPhase(stage, ageYears)
	sarcopeniaRisk := classifySarcopeniaRisk(growthPhase, ageYears, tier)
	attenuation := sarcopeniaAttenuationFactor(growthPhase, ageYears, tier)
	hypertrophyBand := classifyHypertrophyPotential(growthPhase)
	typical := isTierPhysiologicallyTypical(stage, tier)

	return DevelopmentalMuscleContext{
		GrowthPhase:                 growthPhase,
		SarcopeniaRiskBand:          sarcopeniaRisk,
		HypertrophyPotentialBand:    hypertrophyBand,
		DevelopmentalAnnotation:     buildDevelopmentalAnnotation(growthPhase, tier, sarcopeniaRisk, typical, isDeceased),
		SexDifferentiationNote:      buildSexDifferentiationNote(stage, gender),
		PhysiologicalStageNote:      buildPhysiologicalStageNote(stage, tier, typical),
		SarcopeniaAttenuationFactor: round2(attenuation),
		ResistanceTrainingEligible:  stageAllowsTrainingInference(stage),
		HypertrophyEligible:         stageAllowsHypertrophy(stage),
		TierPhysiologicallyTypical:  typical,
	}
}

func classifyGrowthPhase(stage DevelopmentalStage, ageYears float64) GrowthPhase {
	switch stage {
	case StageNewborn:
		return GrowthPhaseNeonatalMyogenesis
	case StageInfant:
		return GrowthPhaseInfantMotorDevelopment
	case StageChild:
		return GrowthPhaseChildhoodGrowth
	case StageAdolescent:
		return GrowthPhasePubertalAccrual
	case StageElder:
		return GrowthPhaseElderSarcopeniaWindow
	default:
		switch {
		case ageYears < midAdultMinYears:
			return GrowthPhasePeakAdultMass
		case ageYears < lateAdultMinYears:
			return GrowthPhaseMidAdultMaintenance
		default:
			return GrowthPhaseLateAdultPreSarcopenic
		}
	}
}

func classifySarcopeniaRisk(phase GrowthPhase, ageYears float64, tier MuscleCondition) SarcopeniaRiskBand {
	switch phase {
	case GrowthPhaseNeonatalMyogenesis, GrowthPhaseInfantMotorDevelopment, GrowthPhaseChildhoodGrowth, GrowthPhasePubertalAccrual, GrowthPhasePeakAdultMass:
		return SarcopeniaRiskNone
	case GrowthPhaseMidAdultMaintenance:
		if tier == MuscleConditionWeak {
			return SarcopeniaRiskLow
		}
		return SarcopeniaRiskNone
	case GrowthPhaseLateAdultPreSarcopenic:
		switch tier {
		case MuscleConditionWeak:
			return SarcopeniaRiskElevated
		case MuscleConditionNormal:
			return SarcopeniaRiskLow
		default:
			return SarcopeniaRiskNone
		}
	default:
		// GrowthPhaseElderSarcopeniaWindow (>= 65 years).
		switch tier {
		case MuscleConditionWeak:
			return SarcopeniaRiskHigh
		case MuscleConditionNormal:
			if ageYears >= advancedElderMinYears {
				return SarcopeniaRiskElevated
			}
			return SarcopeniaRiskModerate
		default:
			return SarcopeniaRiskLow
		}
	}
}

func sarcopeniaAttenuationFactor(phase GrowthPhase, ageYears float64, tier MuscleCondition) float64 {
	switch phase {
	case GrowthPhaseNeonatalMyogenesis:
		return 0.72
	case GrowthPhaseInfantMotorDevelopment:
		return 0.78
	case GrowthPhaseChildhoodGrowth:
		return 0.86
	case GrowthPhasePubertalAccrual:
		return 0.94
	case GrowthPhasePeakAdultMass:
		return 1.00
	case GrowthPhaseMidAdultMaintenance:
		return midAdultAttenuation(tier)
	case GrowthPhaseLateAdultPreSarcopenic:
		return lateAdultAttenuation(tier)
	default:
		return elderAttenuation(ageYears, tier)
	}
}

func midAdultAttenuation(tier MuscleCondition) float64 {
	switch tier {
	case MuscleConditionWeak:
		return 0.95
	case MuscleConditionNormal:
		return 0.98
	default:
		return 1.00
	}
}

func lateAdultAttenuation(tier MuscleCondition) float64 {
	switch tier {
	case MuscleConditionWeak:
		return 0.88
	case MuscleConditionNormal:
		return 0.93
	case MuscleConditionSporty:
		return 0.97
	default:
		return 0.98
	}
}

func elderAttenuation(ageYears float64, tier MuscleCondition) float64 {
	decadesOver65 := math.Max(0.0, (ageYears-float64(elderMinYears))/10.0)
	var base, slope float64
	switch tier {
	case MuscleConditionWeak:
		base, slope = 0.80, 0.05
	case MuscleConditionNormal:
		base, slope = 0.86, 0.04
	case MuscleConditionSporty:
		base, slope = 0.92, 0.03
	default:
		base, slope = 0.94, 0.025
	}
	return math.Max(0.68, base-decadesOver65*slope)
}

func classifyHypertrophyPotential(phase GrowthPhase) HypertrophyPotentialBand {
	switch phase {
	case GrowthPhaseNeonatalMyogenesis, GrowthPhaseInfantMotorDevelopment, GrowthPhaseChildhoodGrowth:
		return HypertrophyPrepubertalLimited
	case GrowthPhasePubertalAccrual:
		return HypertrophyPubertalRising
	case GrowthPhasePeakAdultMass:
		return HypertrophyPeakAnabolic
	case GrowthPhaseMidAdultMaintenance, GrowthPhaseLateAdultPreSarcopenic:
		return HypertrophyMaintenanceResponsive
	default:
		return HypertrophySarcopeniaProtective
	}
}

func isTierPhysiologicallyTypical(stage DevelopmentalStage, tier MuscleCondition) bool {
	switch stage {
	case StageNewborn, StageInfant:
		return tier == MuscleConditionWeak || tier == MuscleConditionNormal
	case StageChild:
		return tier != MuscleConditionBodyBuilder
	default:
		return true
	}
}

func buildDevelopmentalAnnotation(
	phase GrowthPhase,
	tier MuscleCondition,
	risk SarcopeniaRiskBand,
	typical bool,
	isDeceased bool,
) string {
	if !typical {
		return fmt.Sprintf("Recorded %s tier exceeds typical prepubertal endocrine expectations during %s; downstream lean-mass offsets are stage-attenuated.",
			tier, growthPhaseLabel(phase))
	}
	switch phase {
	case GrowthPhaseNeonatalMyogenesis:
		return "Neonatal myogenesis phase; muscle tone reflects early post-birth maturation with no sarcopenia risk."
	case GrowthPhaseInfantMotorDevelopment:
		return "Infant neuromuscular development phase; lean tissue accrues with early motor milestones rather than structured training."
	case GrowthPhaseChildhoodGrowth:
		return "Childhood linear growth phase; muscular conditioning reflects active play and functional coordination prior to pubertal hypertrophy."
	case GrowthPhasePubertalAccrual:
		return fmt.Sprintf("Pubertal skeletal-muscle accrual phase; endocrine maturation supports rising lean-mass development (%s tier).", tier)
	case GrowthPhasePeakAdultMass:
		return fmt.Sprintf("Peak young-adult musculoskeletal phase; anabolic capacity is optimal for %s conditioning with negligible sarcopenia risk.", tier)
	case GrowthPhaseMidAdultMaintenance:
		return fmt.Sprintf("Mid-adult maintenance phase; regular resistance stimulus preserves %s lean mass against gradual sedentary drift.", tier)
	case GrowthPhaseLateAdultPreSarcopenic:
		return fmt.Sprintf("Late-adult pre-sarcopenic phase (sarcopenia risk: %s); progressive loading helps preserve myofiber mass approaching elderhood.", risk)
	default:
		if isDeceased {
			return fmt.Sprintf("Elder sarcopenia window recorded at death (sarcopenia risk: %s; final %s reserve).", risk, tier)
		}
		return elderDevelopmentalAnnotation(tier, risk)
	}
}

func elderDevelopmentalAnnotation(tier MuscleCondition, risk SarcopeniaRiskBand) string {
	switch tier {
	case MuscleConditionWeak:
		return fmt.Sprintf("Elder sarcopenia window (sarcopenia risk: %s); pronounced age-related skeletal muscle decline lowers functional reserve.", risk)
	case MuscleConditionNormal:
		return fmt.Sprintf("Elder sarcopenia window (sarcopenia risk: %s); baseline musculature experiences gradual age-related attenuation mitigated by resistance activity.", risk)
	case MuscleConditionSporty:
		return fmt.Sprintf("Elder sarcopenia window (sarcopenia risk: %s); athletic conditioning actively buffers age-related sarcopenia and preserves functional lean mass.", risk)
	default:
		return fmt.Sprintf("Elder sarcopenia window (sarcopenia risk: %s); high preserved skeletal muscle hypertrophy strongly buffers late-life sarcopenia.", risk)
	}
}

func growthPhaseLabel(phase GrowthPhase) string {
	switch phase {
	case GrowthPhaseNeonatalMyogenesis:
		return "neonatal myogenesis"
	case GrowthPhaseInfantMotorDevelopment:
		return "infant motor development"
	case GrowthPhaseChildhoodGrowth:
		return "childhood growth"
	case GrowthPhasePubertalAccrual:
		return "pubertal accrual"
	case GrowthPhasePeakAdultMass:
		return "peak adult mass"
	case GrowthPhaseMidAdultMaintenance:
		return "mid-adult maintenance"
	case GrowthPhaseLateAdultPreSarcopenic:
		return "late-adult pre-sarcopenic transition"
	default:
		return "elder sarcopenia window"
	}
}

func buildSexDifferentiationNote(stage DevelopmentalStage, gender Gender) string {
	switch stage {
	case StageNewborn, StageInfant, StageChild:
		return "Prepubertal skeletal muscle fraction exhibits minimal sex dimorphism prior to adolescent endocrine divergence."
	case StageAdolescent:
		if gender == GenderMale {
			return "Pubertal androgenic surge accelerates male skeletal muscle accrual relative to total body mass."
		}
		return "Adolescent female lean mass accrues alongside physiological essential-fat maturation."
	default:
		if gender == GenderMale {
			return "Adult male baseline carries a higher skeletal muscle fraction of lean body mass and lower essential fat floor (2–5%)."
		}
		return "Adult female baseline balances lean skeletal muscle mass with physiological essential fat requirements (10–13%)."
	}
}

func buildPhysiologicalStageNote(stage DevelopmentalStage, tier MuscleCondition, typical bool) string {
	if !typical {
		return fmt.Sprintf("Canonical snapshot recorded %s during %s stage; developmental clamp applied to lean-mass multipliers.",
			tier, stageLowerLabel(stage))
	}
	return fmt.Sprintf("%s tier is physiologically consistent with the %s developmental stage.",
		muscleConditionLabel(tier), stageLowerLabel(stage))
}

func buildBMIInterpretationGuidance(
	stage DevelopmentalStage,
	ageYears float64,
	tier MuscleCondition,
	devCtx DevelopmentalMuscleContext,
) BMIInterpretationGuidance {
	stageScale := bmiStageScale(stage, ageYears)
	switch tier {
	case MuscleConditionWeak:
		shift := round2(-1.0 * stageScale)
		return BMIInterpretationGuidance{
			TargetCalculator:                bmiTargetCalculator,
			BMIClassificationCautionBand:    BMICautionLowLeanMass,
			ExpectedBMILeanShiftKGM2:        shift,
			MuscularWeightDistinctionActive: false,
			AdiposityDisambiguationNote:     "Low skeletal muscle mass lowers lean BMI contribution; a normal-range BMI can coexist with elevated relative adiposity or sarcopenic frailty.",
			Narrative:                       fmt.Sprintf("WEAK musculature shifts expected lean BMI contribution by %.2f kg/m² (%s); evaluate alongside body fat index rather than BMI alone.", shift, devCtx.SarcopeniaRiskBand),
		}
	case MuscleConditionSporty:
		distinctionActive := stage == StageAdolescent || stage == StageAdult || stage == StageElder
		shift := round2(1.4 * stageScale)
		return BMIInterpretationGuidance{
			TargetCalculator:                bmiTargetCalculator,
			BMIClassificationCautionBand:    BMICautionAthleticLeanMass,
			ExpectedBMILeanShiftKGM2:        shift,
			MuscularWeightDistinctionActive: distinctionActive,
			AdiposityDisambiguationNote:     "Athletic skeletal lean mass moderately elevates BMI; borderline-overweight BMI values may reflect dense musculature rather than excess adipose tissue.",
			Narrative:                       fmt.Sprintf("SPORTY conditioning adds approximately +%.2f kg/m² of lean-mass BMI contribution; interpret upper-normal or mildly elevated BMI with muscular context.", shift),
		}
	case MuscleConditionBodyBuilder:
		distinctionActive := stage == StageAdolescent || stage == StageAdult || stage == StageElder
		shift := round2(3.4 * stageScale)
		return BMIInterpretationGuidance{
			TargetCalculator:                bmiTargetCalculator,
			BMIClassificationCautionBand:    BMICautionHighLeanMassOverride,
			ExpectedBMILeanShiftKGM2:        shift,
			MuscularWeightDistinctionActive: distinctionActive,
			AdiposityDisambiguationNote:     "Substantial skeletal muscle hypertrophy markedly elevates BMI independent of adiposity; overweight or obese WHO BMI bands must be distinguished as muscular lean weight.",
			Narrative:                       fmt.Sprintf("BODY_BUILDER hypertrophy adds approximately +%.2f kg/m² of lean-mass BMI contribution; attr-bmi should flag high-BMI readings as muscular build rather than excess adiposity.", shift),
		}
	default:
		return BMIInterpretationGuidance{
			TargetCalculator:                bmiTargetCalculator,
			BMIClassificationCautionBand:    BMICautionNone,
			ExpectedBMILeanShiftKGM2:        0.0,
			MuscularWeightDistinctionActive: false,
			AdiposityDisambiguationNote:     "Baseline functional musculature aligns cleanly with standard WHO adult or pediatric percentile BMI interpretation.",
			Narrative:                       "NORMAL musculature requires zero lean-mass BMI offset; standard WHO or pediatric percentile bands apply directly.",
		}
	}
}

func bmiStageScale(stage DevelopmentalStage, ageYears float64) float64 {
	switch stage {
	case StageNewborn, StageInfant:
		return 0.15
	case StageChild:
		return 0.35
	case StageAdolescent:
		return 0.75
	case StageElder:
		if ageYears >= advancedElderMinYears {
			return 0.80
		}
		return 0.90
	default:
		return 1.00
	}
}

func buildBodyFatIndexGuidance(
	stage DevelopmentalStage,
	ageYears float64,
	gender Gender,
	tier MuscleCondition,
	devCtx DevelopmentalMuscleContext,
) BodyFatIndexGuidance {
	essentialFloor := essentialFatFloorPct(stage, gender)
	bfOffset := bodyFatOffsetPct(stage, ageYears, gender, tier)
	lbmShift := leanMassFractionShift(stage, ageYears, tier)
	muscleShare := skeletalMuscleShareOfLBM(stage, ageYears, gender, tier, devCtx.SarcopeniaAttenuationFactor)
	boneFactor := boneLoadingStimulusFactor(stage, tier)
	bmrCue := bmrLeanMassMultiplierCue(stage, tier)

	note, narrative := bodyFatGuidanceText(tier, gender, bfOffset, essentialFloor, muscleShare)
	return BodyFatIndexGuidance{
		TargetCalculator:                 bodyFatTargetCalculator,
		LeanMassInterpretationNote:       note,
		Narrative:                        narrative,
		BodyFatPercentageOffsetPct:       round2(bfOffset),
		EssentialFatFloorPct:             round2(essentialFloor),
		ExpectedLeanMassFractionShift:    round2(lbmShift),
		ExpectedSkeletalMuscleShareOfLBM: round4(muscleShare),
		BoneLoadingStimulusFactor:        round2(boneFactor),
		BMRLeanMassMultiplierCue:         round2(bmrCue),
	}
}

func essentialFatFloorPct(stage DevelopmentalStage, gender Gender) float64 {
	isPediatric := stage == StageNewborn || stage == StageInfant || stage == StageChild
	if gender == GenderFemale {
		if isPediatric {
			return 12.0
		}
		return 11.0
	}
	if isPediatric {
		return 5.0
	}
	return 3.0
}

func bodyFatOffsetPct(stage DevelopmentalStage, ageYears float64, gender Gender, tier MuscleCondition) float64 {
	scale := bmiStageScale(stage, ageYears)
	var base float64
	switch tier {
	case MuscleConditionWeak:
		base = 3.0
		if gender == GenderFemale {
			base = 3.4
		}
	case MuscleConditionSporty:
		base = -3.5
		if gender == GenderFemale {
			base = -3.0
		}
	case MuscleConditionBodyBuilder:
		base = -7.2
		if gender == GenderFemale {
			base = -6.0
		}
	default:
		base = 0.0
	}
	return base * scale
}

func leanMassFractionShift(stage DevelopmentalStage, ageYears float64, tier MuscleCondition) float64 {
	scale := bmiStageScale(stage, ageYears)
	switch tier {
	case MuscleConditionWeak:
		return 1.0 - 0.07*scale
	case MuscleConditionSporty:
		return 1.0 + 0.06*scale
	case MuscleConditionBodyBuilder:
		return 1.0 + 0.14*scale
	default:
		return 1.00
	}
}

func skeletalMuscleShareOfLBM(
	stage DevelopmentalStage,
	ageYears float64,
	gender Gender,
	tier MuscleCondition,
	attenuation float64,
) float64 {
	base := 0.45
	if gender == GenderMale {
		base = 0.50
	}
	switch stage {
	case StageNewborn, StageInfant:
		base = 0.38
	case StageChild:
		base = 0.42
	case StageAdolescent:
		if gender == GenderMale {
			base = 0.48
		} else {
			base = 0.44
		}
	case StageElder:
		if ageYears >= advancedElderMinYears {
			base -= 0.03
		}
	}

	var tierDelta float64
	switch tier {
	case MuscleConditionWeak:
		tierDelta = -0.06
	case MuscleConditionSporty:
		tierDelta = 0.04
	case MuscleConditionBodyBuilder:
		if stageAllowsHypertrophy(stage) {
			tierDelta = 0.09
		} else {
			tierDelta = 0.03
		}
	}

	// Multiply gently by attenuation so elder sarcopenia lowers skeletal share
	// while keeping share strictly within physiological bounds (< 0.65 < 1.0).
	raw := (base + tierDelta) * (0.65 + 0.35*attenuation)
	return clampFloat(raw, 0.28, 0.64)
}

func boneLoadingStimulusFactor(stage DevelopmentalStage, tier MuscleCondition) float64 {
	if stage == StageNewborn || stage == StageInfant {
		return 1.00
	}
	switch tier {
	case MuscleConditionWeak:
		return 0.93
	case MuscleConditionSporty:
		return 1.05
	case MuscleConditionBodyBuilder:
		if stageAllowsHypertrophy(stage) {
			return 1.09
		}
		return 1.04
	default:
		return 1.00
	}
}

func bmrLeanMassMultiplierCue(stage DevelopmentalStage, tier MuscleCondition) float64 {
	if stage == StageNewborn || stage == StageInfant {
		return 1.00
	}
	switch tier {
	case MuscleConditionWeak:
		return 0.95
	case MuscleConditionSporty:
		return 1.05
	case MuscleConditionBodyBuilder:
		if stageAllowsHypertrophy(stage) {
			return 1.11
		}
		return 1.04
	default:
		return 1.00
	}
}

func bodyFatGuidanceText(
	tier MuscleCondition,
	gender Gender,
	bfOffset float64,
	essentialFloor float64,
	muscleShare float64,
) (string, string) {
	sexWord := "male"
	if gender == GenderFemale {
		sexWord = "female"
	}
	switch tier {
	case MuscleConditionWeak:
		note := "Reduced lean skeletal muscle shifts body composition toward higher relative fat percentage at any given BMI."
		narrative := fmt.Sprintf("WEAK conditioning applies a %+.2f%% body-fat offset for %s composition (essential-fat floor %.1f%%, estimated skeletal muscle share %.2f of lean mass).",
			bfOffset, sexWord, essentialFloor, muscleShare)
		return note, narrative
	case MuscleConditionSporty:
		note := "Athletic lean skeletal mass lowers estimated body-fat percentage and elevates fat-free mass, bone loading, and resting energy expenditure."
		narrative := fmt.Sprintf("SPORTY conditioning applies a %+.2f%% body-fat offset for %s composition clamped above the %.1f%% essential-fat floor (skeletal muscle share %.2f of lean mass).",
			bfOffset, sexWord, essentialFloor, muscleShare)
		return note, narrative
	case MuscleConditionBodyBuilder:
		note := "High skeletal muscle hypertrophy substantially reduces body-fat estimate at elevated BMI while maintaining physiological essential-fat floors."
		narrative := fmt.Sprintf("BODY_BUILDER conditioning applies a %+.2f%% downward body-fat offset for %s composition strictly clamped above the %.1f%% essential-fat floor (skeletal muscle share %.2f of lean mass).",
			bfOffset, sexWord, essentialFloor, muscleShare)
		return note, narrative
	default:
		note := "Baseline musculature yields neutral anthropometric body-fat and lean-mass proportions."
		narrative := fmt.Sprintf("NORMAL conditioning applies a neutral 0.00%% body-fat offset for %s composition (essential-fat floor %.1f%%, skeletal muscle share %.2f of lean mass).",
			sexWord, essentialFloor, muscleShare)
		return note, narrative
	}
}

func buildHealthVitalityGuidance(
	stage DevelopmentalStage,
	ageYears float64,
	tier MuscleCondition,
	devCtx DevelopmentalMuscleContext,
	training TrainingAdaptationContext,
	isDeceased bool,
	isImmutableReplay bool,
) HealthVitalityGuidance {
	var band string
	var score float64
	switch tier {
	case MuscleConditionWeak:
		band = "DECONDITIONED"
		score = 38.0
	case MuscleConditionSporty:
		band = "ATHLETIC_STRONG"
		score = 90.0
	case MuscleConditionBodyBuilder:
		band = "HIGH_HYPERTROPHY"
		score = 93.0
	default:
		band = "BASELINE_FUNCTIONAL"
		score = 72.0
	}

	if stage == StageElder {
		if ageYears >= advancedElderMinYears && tier == MuscleConditionWeak {
			score -= 6.0
		} else if tier == MuscleConditionWeak {
			score -= 4.0
		}
	}
	if !isDeceased && !isImmutableReplay {
		switch training.TrainingTrend {
		case TrainingTrendImproving:
			score += 2.0
		case TrainingTrendDeconditioning:
			score -= 2.0
		}
	}

	score = round2(clampFloat(score, 0.0, 100.0))
	trend := string(training.TrainingTrend)
	narrative := fmt.Sprintf("Musculoskeletal vitality sub-score %.1f/100 (%s, weight %.2f) reflecting %s conditioning and %s sarcopenia risk.",
		score, band, RecommendedMusculoskeletalVitalityWeight, tier, devCtx.SarcopeniaRiskBand)

	return HealthVitalityGuidance{
		TargetCalculator:             vitalityTargetCalculator,
		VitalityBand:                 band,
		VitalityTrend:                trend,
		Narrative:                    narrative,
		MusculoskeletalVitalityScore: score,
		RecommendedAxisWeight:        RecommendedMusculoskeletalVitalityWeight,
	}
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func round2(v float64) float64 {
	return math.Round(v*100.0) / 100.0
}

func round4(v float64) float64 {
	return math.Round(v*decimalScale) / decimalScale
}
