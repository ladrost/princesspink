// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"fmt"
	"math"
)

const (
	// ReferenceModelVersion identifies the versioned clinical reference bands
	// and downstream cardiovascular guidance specification embedded in this
	// stateless Phase 2 calculator.
	ReferenceModelVersion = "cardio-tier-guidance-v1"

	wakingHRTargetCalculator   = "attr-waking-heart-rate"
	bloodPressTargetCalculator = "attr-blood-pressure"
	vitalityTargetCalculator   = "attr-health-vitality"

	// RecommendedCardiovascularVitalityWeight is the primary axis weight
	// recommended for heart_health inside attr-health-vitality's 9-indicator
	// biological vitality synthesis (Concept §2.4, ROADMAP P2-33).
	RecommendedCardiovascularVitalityWeight = 0.18

	gestationalHRElevationMinBPM = 10
	gestationalHRElevationMaxBPM = 20
)

type wakingHRBandSpec struct {
	stageLabel string
	minBPM     int32
	maxBPM     int32
	midBPM     int32
	unstable   bool
}

type bloodPressureBandSpec struct {
	expectedBand     BloodPressureBand
	resistanceLabel  string
	systolicMinMMHG  int32
	systolicMaxMMHG  int32
	diastolicMinMMHG int32
	diastolicMaxMMHG int32
	systolicOffset   int32
	diastolicOffset  int32
	contraindicated  bool
}

type vitalityTierSpec struct {
	band                string
	baseScore           float64
	minScore            float64
	maxScore            float64
	desireRecoveryMult  float64
	contraindicationCue bool
}

// WakingHeartRateGuidance supplies age-stage and heart_health-calibrated
// resting heart rate reference bands and clinical narrative guidance consumed
// downstream by services/attr-waking-heart-rate (Concept §2.4, ROADMAP P2-15).
type WakingHeartRateGuidance struct {
	TargetCalculator           string
	AgeStageBandLabel          string
	TrainingHRTrend            string
	SnapshotHRConcordance      string
	Narrative                  string
	ExpectedMinBPM             int32
	ExpectedMaxBPM             int32
	TargetMidpointBPM          int32
	GestationalElevationMinBPM int32
	GestationalElevationMaxBPM int32
	BaselineInstabilityFlag    bool
	GestationalElevationActive bool
}

// BloodPressureGuidance supplies hemodynamic reference bands, vascular
// resistance cues, and clinical narrative guidance consumed downstream by
// services/attr-blood-pressure and attr-medical-drugs (Concept §2.4,
// ROADMAP P2-32, P2-40).
type BloodPressureGuidance struct {
	TargetCalculator               string
	ExpectedBand                   BloodPressureBand
	VascularResistanceProfile      string
	SnapshotBPConcordance          string
	Narrative                      string
	ExpectedSystolicMinMMHG        int32
	ExpectedSystolicMaxMMHG        int32
	ExpectedDiastolicMinMMHG       int32
	ExpectedDiastolicMaxMMHG       int32
	SystolicOffsetMMHG             int32
	DiastolicOffsetMMHG            int32
	CardiovascularContraindication bool
	NonOVascularBaselineNote       bool
	GestationalHemodynamicShift    bool
}

// HealthVitalityGuidance supplies the cardiovascular sub-score, recommended
// synthesis weight, Desire Points recovery multiplier cue (ADR-0020), and
// clinical narrative guidance consumed downstream by
// services/attr-health-vitality (Concept §2.4, ROADMAP P2-33).
type HealthVitalityGuidance struct {
	TargetCalculator               string
	VitalityBand                   string
	VitalityTrend                  string
	Narrative                      string
	CardiovascularVitalityScore    float64
	RecommendedAxisWeight          float64
	DesireRecoveryMultiplierCue    float64
	CardiovascularContraindication bool
}

// TrainingAdaptationContext summarizes how active role-play cardio training
// interacts with developmental stage, simulation lock state, and current
// cardiovascular tier (Concept §2.4, §2.8).
type TrainingAdaptationContext struct {
	WeeklyCardioMinutes           *int
	TrainingConsistencyPct        *float64
	SustainedWeeks                *int
	CardioTrainingLevel           CardioTrainingLevel
	ActivityStatus                TrainingActivityStatus
	TrainingTrend                 TrainingTrend
	NextTargetTier                HeartHealth
	Narrative                     string
	DevelopmentalTrainingEligible bool
	HasActiveRPTraining           bool
}

func wakingHRBandForStageAndTier(stage DevelopmentalStage, tier HeartHealth) wakingHRBandSpec {
	switch stage {
	case StageNewborn:
		return newbornWakingHRBand(tier)
	case StageInfant:
		return infantWakingHRBand(tier)
	case StageChild:
		return childWakingHRBand(tier)
	case StageAdolescent:
		return adolescentWakingHRBand(tier)
	case StageElder:
		return elderWakingHRBand(tier)
	default:
		return adultWakingHRBand(tier)
	}
}

func newbornWakingHRBand(tier HeartHealth) wakingHRBandSpec {
	if tier == HeartHealthIll {
		return wakingHRBandSpec{
			stageLabel: "Newborn Elevated/Unstable Baseline",
			minBPM:     141, maxBPM: 175, midBPM: 155,
			unstable: true,
		}
	}
	return wakingHRBandSpec{
		stageLabel: "Newborn Physiological Baseline (110–140 bpm)",
		minBPM:     110, maxBPM: 140, midBPM: 126,
	}
}

func infantWakingHRBand(tier HeartHealth) wakingHRBandSpec {
	if tier == HeartHealthIll {
		return wakingHRBandSpec{
			stageLabel: "Infant Elevated/Unstable Baseline",
			minBPM:     141, maxBPM: 170, midBPM: 152,
			unstable: true,
		}
	}
	return wakingHRBandSpec{
		stageLabel: "Infant Physiological Baseline (110–140 bpm)",
		minBPM:     110, maxBPM: 140, midBPM: 122,
	}
}

func childWakingHRBand(tier HeartHealth) wakingHRBandSpec {
	switch tier {
	case HeartHealthHealthySporty:
		return wakingHRBandSpec{stageLabel: "Child Active Aerobic Band (75–95 bpm)", minBPM: 75, maxBPM: 95, midBPM: 85}
	case HeartHealthHealthyNotSporty:
		return wakingHRBandSpec{stageLabel: "Child Unconditioned Band (90–110 bpm)", minBPM: 90, maxBPM: 110, midBPM: 100}
	case HeartHealthIll:
		return wakingHRBandSpec{stageLabel: "Child Elevated/Unstable Band (>110 bpm)", minBPM: 111, maxBPM: 135, midBPM: 120, unstable: true}
	default:
		return wakingHRBandSpec{stageLabel: "Child Physiological Baseline (80–105 bpm)", minBPM: 80, maxBPM: 105, midBPM: 92}
	}
}

func adolescentWakingHRBand(tier HeartHealth) wakingHRBandSpec {
	switch tier {
	case HeartHealthHealthySporty:
		return wakingHRBandSpec{stageLabel: "Adolescent Athletic Band (55–68 bpm)", minBPM: 55, maxBPM: 68, midBPM: 61}
	case HeartHealthHealthyNotSporty:
		return wakingHRBandSpec{stageLabel: "Adolescent Unconditioned Band (75–88 bpm)", minBPM: 75, maxBPM: 88, midBPM: 81}
	case HeartHealthIll:
		return wakingHRBandSpec{stageLabel: "Adolescent Elevated/Unstable Band (>88 bpm)", minBPM: 89, maxBPM: 115, midBPM: 98, unstable: true}
	default:
		return wakingHRBandSpec{stageLabel: "Adolescent Physiological Baseline (65–80 bpm)", minBPM: 65, maxBPM: 80, midBPM: 72}
	}
}

func adultWakingHRBand(tier HeartHealth) wakingHRBandSpec {
	switch tier {
	case HeartHealthHealthySporty:
		return wakingHRBandSpec{stageLabel: "Adult Athletic Band (45–59 bpm)", minBPM: 45, maxBPM: 59, midBPM: 52}
	case HeartHealthHealthyNotSporty:
		return wakingHRBandSpec{stageLabel: "Adult Non-Sporty Band (75–90 bpm)", minBPM: 75, maxBPM: 90, midBPM: 82}
	case HeartHealthIll:
		return wakingHRBandSpec{stageLabel: "Adult Elevated/Unstable Band (>90 bpm)", minBPM: 91, maxBPM: 115, midBPM: 100, unstable: true}
	default:
		return wakingHRBandSpec{stageLabel: "Adult Normal Band (60–74 bpm)", minBPM: 60, maxBPM: 74, midBPM: 67}
	}
}

func elderWakingHRBand(tier HeartHealth) wakingHRBandSpec {
	switch tier {
	case HeartHealthHealthySporty:
		return wakingHRBandSpec{stageLabel: "Elder Athletic Band (50–64 bpm)", minBPM: 50, maxBPM: 64, midBPM: 57}
	case HeartHealthHealthyNotSporty:
		return wakingHRBandSpec{stageLabel: "Elder Non-Sporty Band (78–92 bpm)", minBPM: 78, maxBPM: 92, midBPM: 85}
	case HeartHealthIll:
		return wakingHRBandSpec{stageLabel: "Elder Elevated/Unstable Band (>92 bpm)", minBPM: 93, maxBPM: 115, midBPM: 102, unstable: true}
	default:
		return wakingHRBandSpec{stageLabel: "Elder Normal Band (64–78 bpm)", minBPM: 64, maxBPM: 78, midBPM: 71}
	}
}

func bloodPressureBandForStageAndTier(stage DevelopmentalStage, tier HeartHealth) bloodPressureBandSpec {
	switch stage {
	case StageNewborn:
		return pediatricBloodPressureBand(tier, 65, 85, 40, 55)
	case StageInfant:
		return pediatricBloodPressureBand(tier, 75, 100, 50, 65)
	case StageChild:
		return pediatricBloodPressureBand(tier, 90, 110, 55, 72)
	case StageAdolescent:
		return adolescentBloodPressureBand(tier)
	case StageElder:
		return elderBloodPressureBand(tier)
	default:
		return adultBloodPressureBand(tier)
	}
}

func pediatricBloodPressureBand(tier HeartHealth, sysMin, sysMax, diaMin, diaMax int32) bloodPressureBandSpec {
	if tier == HeartHealthIll {
		return bloodPressureBandSpec{
			expectedBand:     BloodPressureBandElevated,
			resistanceLabel:  "PEDIATRIC_CLINICAL_MONITORING",
			systolicMinMMHG:  sysMin + 8,
			systolicMaxMMHG:  sysMax + 14,
			diastolicMinMMHG: diaMin + 6,
			diastolicMaxMMHG: diaMax + 10,
			systolicOffset:   10,
			diastolicOffset:  7,
			contraindicated:  true,
		}
	}
	return bloodPressureBandSpec{
		expectedBand:     BloodPressureBandNormal,
		resistanceLabel:  "PEDIATRIC_BALANCED",
		systolicMinMMHG:  sysMin,
		systolicMaxMMHG:  sysMax,
		diastolicMinMMHG: diaMin,
		diastolicMaxMMHG: diaMax,
	}
}

func adolescentBloodPressureBand(tier HeartHealth) bloodPressureBandSpec {
	switch tier {
	case HeartHealthHealthySporty:
		return bloodPressureBandSpec{
			expectedBand: BloodPressureBandNormal, resistanceLabel: "OPTIMAL_COMPLIANCE",
			systolicMinMMHG: 102, systolicMaxMMHG: 116, diastolicMinMMHG: 62, diastolicMaxMMHG: 74,
			systolicOffset: -4, diastolicOffset: -3,
		}
	case HeartHealthHealthyNotSporty:
		return bloodPressureBandSpec{
			expectedBand: BloodPressureBandNormal, resistanceLabel: "MILD_DECONDITIONING_STIFFNESS",
			systolicMinMMHG: 112, systolicMaxMMHG: 124, diastolicMinMMHG: 70, diastolicMaxMMHG: 80,
			systolicOffset: 4, diastolicOffset: 3,
		}
	case HeartHealthIll:
		return bloodPressureBandSpec{
			expectedBand: BloodPressureBandElevated, resistanceLabel: "BURDENED_HEMODYNAMICS",
			systolicMinMMHG: 124, systolicMaxMMHG: 142, diastolicMinMMHG: 80, diastolicMaxMMHG: 92,
			systolicOffset: 14, diastolicOffset: 9, contraindicated: true,
		}
	default:
		return bloodPressureBandSpec{
			expectedBand: BloodPressureBandNormal, resistanceLabel: "BALANCED",
			systolicMinMMHG: 105, systolicMaxMMHG: 120, diastolicMinMMHG: 65, diastolicMaxMMHG: 78,
		}
	}
}

func adultBloodPressureBand(tier HeartHealth) bloodPressureBandSpec {
	switch tier {
	case HeartHealthHealthySporty:
		return bloodPressureBandSpec{
			expectedBand: BloodPressureBandNormal, resistanceLabel: "OPTIMAL_COMPLIANCE",
			systolicMinMMHG: 104, systolicMaxMMHG: 118, diastolicMinMMHG: 64, diastolicMaxMMHG: 76,
			systolicOffset: -6, diastolicOffset: -4,
		}
	case HeartHealthHealthyNotSporty:
		return bloodPressureBandSpec{
			expectedBand: BloodPressureBandElevated, resistanceLabel: "MILD_DECONDITIONING_STIFFNESS",
			systolicMinMMHG: 120, systolicMaxMMHG: 132, diastolicMinMMHG: 78, diastolicMaxMMHG: 86,
			systolicOffset: 6, diastolicOffset: 4,
		}
	case HeartHealthIll:
		return bloodPressureBandSpec{
			expectedBand: BloodPressureBandHigh, resistanceLabel: "BURDENED_HEMODYNAMICS",
			systolicMinMMHG: 135, systolicMaxMMHG: 160, diastolicMinMMHG: 86, diastolicMaxMMHG: 100,
			systolicOffset: 18, diastolicOffset: 11, contraindicated: true,
		}
	default:
		return bloodPressureBandSpec{
			expectedBand: BloodPressureBandNormal, resistanceLabel: "BALANCED",
			systolicMinMMHG: 112, systolicMaxMMHG: 124, diastolicMinMMHG: 70, diastolicMaxMMHG: 80,
		}
	}
}

func elderBloodPressureBand(tier HeartHealth) bloodPressureBandSpec {
	switch tier {
	case HeartHealthHealthySporty:
		return bloodPressureBandSpec{
			expectedBand: BloodPressureBandNormal, resistanceLabel: "PRESERVED_ELDER_COMPLIANCE",
			systolicMinMMHG: 112, systolicMaxMMHG: 126, diastolicMinMMHG: 66, diastolicMaxMMHG: 78,
			systolicOffset: -5, diastolicOffset: -3,
		}
	case HeartHealthHealthyNotSporty:
		return bloodPressureBandSpec{
			expectedBand: BloodPressureBandElevated, resistanceLabel: "AGE_AND_DECONDITIONING_STIFFNESS",
			systolicMinMMHG: 128, systolicMaxMMHG: 142, diastolicMinMMHG: 78, diastolicMaxMMHG: 88,
			systolicOffset: 7, diastolicOffset: 4,
		}
	case HeartHealthIll:
		return bloodPressureBandSpec{
			expectedBand: BloodPressureBandHigh, resistanceLabel: "BURDENED_ELDER_HEMODYNAMICS",
			systolicMinMMHG: 142, systolicMaxMMHG: 168, diastolicMinMMHG: 88, diastolicMaxMMHG: 102,
			systolicOffset: 20, diastolicOffset: 12, contraindicated: true,
		}
	default:
		return bloodPressureBandSpec{
			expectedBand: BloodPressureBandNormal, resistanceLabel: "AGE_ADJUSTED_BALANCED",
			systolicMinMMHG: 120, systolicMaxMMHG: 134, diastolicMinMMHG: 72, diastolicMaxMMHG: 82,
		}
	}
}

func vitalitySpecForTier(tier HeartHealth) vitalityTierSpec {
	switch tier {
	case HeartHealthIll:
		return vitalityTierSpec{
			band:                "IMPAIRED",
			baseScore:           28.0,
			minScore:            15.0,
			maxScore:            40.0,
			desireRecoveryMult:  0.55,
			contraindicationCue: true,
		}
	case HeartHealthHealthyNotSporty:
		return vitalityTierSpec{
			band:               "BELOW_AVERAGE",
			baseScore:          62.0,
			minScore:           52.0,
			maxScore:           68.0,
			desireRecoveryMult: 0.92,
		}
	case HeartHealthHealthySporty:
		return vitalityTierSpec{
			band:               "ATHLETIC_OPTIMAL",
			baseScore:          94.0,
			minScore:           88.0,
			maxScore:           98.0,
			desireRecoveryMult: 1.15,
		}
	default:
		return vitalityTierSpec{
			band:               "NORMAL",
			baseScore:          78.0,
			minScore:           72.0,
			maxScore:           84.0,
			desireRecoveryMult: 1.00,
		}
	}
}

func buildWakingHeartRateGuidance(
	stage DevelopmentalStage,
	tier HeartHealth,
	profile *HealthProfileInput,
	training TrainingAdaptationContext,
	gestationalLoadActive bool,
	isDeceased bool,
	isImmutableReplay bool,
) WakingHeartRateGuidance {
	spec := wakingHRBandForStageAndTier(stage, tier)
	hrTrend := resolveWakingHRTrend(training.TrainingTrend, isDeceased, isImmutableReplay)
	concordance := evaluateHRConcordance(profile, spec, gestationalLoadActive)

	out := WakingHeartRateGuidance{
		TargetCalculator:           wakingHRTargetCalculator,
		AgeStageBandLabel:          spec.stageLabel,
		TrainingHRTrend:            hrTrend,
		SnapshotHRConcordance:      concordance,
		ExpectedMinBPM:             spec.minBPM,
		ExpectedMaxBPM:             spec.maxBPM,
		TargetMidpointBPM:          spec.midBPM,
		BaselineInstabilityFlag:    spec.unstable,
		GestationalElevationActive: gestationalLoadActive,
	}
	if gestationalLoadActive {
		out.GestationalElevationMinBPM = gestationalHRElevationMinBPM
		out.GestationalElevationMaxBPM = gestationalHRElevationMaxBPM
	}
	out.Narrative = formatWakingHRNarrative(stage, tier, out, training)
	return out
}

func resolveWakingHRTrend(trend TrainingTrend, isDeceased, isImmutableReplay bool) string {
	if isDeceased || isImmutableReplay || trend == TrainingTrendHistoricalSealed {
		return "HISTORICAL_SEALED"
	}
	switch trend {
	case TrainingTrendImproving:
		return "DECREASING"
	case TrainingTrendDeconditioning:
		return "INCREASING"
	case TrainingTrendClinicallyConstrained, TrainingTrendRecovering:
		return "CLINICALLY_MONITORED"
	default:
		return "STABLE"
	}
}

func evaluateHRConcordance(profile *HealthProfileInput, spec wakingHRBandSpec, gestationalLoadActive bool) string {
	if profile == nil || profile.WakingHeartRateBPM == nil {
		return "NOT_MEASURED"
	}
	hr := *profile.WakingHeartRateBPM
	minExpected := float64(spec.minBPM)
	maxExpected := float64(spec.maxBPM)
	if gestationalLoadActive {
		minExpected += gestationalHRElevationMinBPM
		maxExpected += gestationalHRElevationMaxBPM
	}
	if hr < minExpected {
		return "BELOW_EXPECTED_BAND"
	}
	if hr > maxExpected {
		return "ABOVE_EXPECTED_BAND"
	}
	return "ALIGNED"
}

func formatWakingHRNarrative(
	stage DevelopmentalStage,
	tier HeartHealth,
	g WakingHeartRateGuidance,
	training TrainingAdaptationContext,
) string {
	base := fmt.Sprintf(
		"%s heart health at the %s stage calibrates waking heart rate to %d–%d bpm (midpoint %d bpm).",
		heartHealthLabel(tier),
		stageLowerLabel(stage),
		g.ExpectedMinBPM,
		g.ExpectedMaxBPM,
		g.TargetMidpointBPM,
	)
	if tier == HeartHealthIll {
		base = fmt.Sprintf(
			"Compromised cardiovascular status (%s) at the %s stage expects an elevated or unstable waking heart rate (%d–%d bpm) requiring clinical monitoring.",
			heartHealthLabel(tier),
			stageLowerLabel(stage),
			g.ExpectedMinBPM,
			g.ExpectedMaxBPM,
		)
	}
	if g.GestationalElevationActive {
		base += fmt.Sprintf(
			" Active pregnancy increases plasma volume and cardiac output, adding +%d–%d bpm above non-pregnant baseline.",
			g.GestationalElevationMinBPM,
			g.GestationalElevationMaxBPM,
		)
	}
	switch g.TrainingHRTrend {
	case "DECREASING":
		base += " Active aerobic role-play conditioning supports progressive downward drift in resting waking heart rate."
	case "INCREASING":
		base += " Sedentary or deconditioning role-play routines allow gradual upward drift in resting waking heart rate."
	case "HISTORICAL_SEALED":
		base += " Historical waking heart rate trajectory is sealed."
	default:
		if !training.DevelopmentalTrainingEligible {
			base += " Resting heart rate tracks developmental maturation rather than structured aerobic training."
		}
	}
	return base
}

func buildBloodPressureGuidance(
	stage DevelopmentalStage,
	tier HeartHealth,
	profile *HealthProfileInput,
	nonOBloodGroup bool,
	gestationalLoadActive bool,
) BloodPressureGuidance {
	spec := bloodPressureBandForStageAndTier(stage, tier)
	concordance := evaluateBPConcordance(profile, spec)

	out := BloodPressureGuidance{
		TargetCalculator:               bloodPressTargetCalculator,
		ExpectedBand:                   spec.expectedBand,
		VascularResistanceProfile:      spec.resistanceLabel,
		SnapshotBPConcordance:          concordance,
		ExpectedSystolicMinMMHG:        spec.systolicMinMMHG,
		ExpectedSystolicMaxMMHG:        spec.systolicMaxMMHG,
		ExpectedDiastolicMinMMHG:       spec.diastolicMinMMHG,
		ExpectedDiastolicMaxMMHG:       spec.diastolicMaxMMHG,
		SystolicOffsetMMHG:             spec.systolicOffset,
		DiastolicOffsetMMHG:            spec.diastolicOffset,
		CardiovascularContraindication: spec.contraindicated,
		NonOVascularBaselineNote:       nonOBloodGroup,
		GestationalHemodynamicShift:    gestationalLoadActive,
	}
	out.Narrative = formatBloodPressureNarrative(stage, tier, out)
	return out
}

func evaluateBPConcordance(profile *HealthProfileInput, spec bloodPressureBandSpec) string {
	if profile == nil || profile.BloodPressureSystolicMMHG == nil || profile.BloodPressureDiastolicMMHG == nil {
		return "NOT_MEASURED"
	}
	sys := *profile.BloodPressureSystolicMMHG
	dia := *profile.BloodPressureDiastolicMMHG
	if sys > spec.systolicMaxMMHG || dia > spec.diastolicMaxMMHG {
		return "HIGHER_THAN_EXPECTED"
	}
	if sys < spec.systolicMinMMHG && dia < spec.diastolicMinMMHG {
		return "LOWER_THAN_EXPECTED"
	}
	return "ALIGNED"
}

func formatBloodPressureNarrative(
	stage DevelopmentalStage,
	tier HeartHealth,
	g BloodPressureGuidance,
) string {
	base := fmt.Sprintf(
		"%s conditioning at the %s stage guides resting blood pressure toward %d–%d / %d–%d mmHg (%s band).",
		heartHealthLabel(tier),
		stageLowerLabel(stage),
		g.ExpectedSystolicMinMMHG,
		g.ExpectedSystolicMaxMMHG,
		g.ExpectedDiastolicMinMMHG,
		g.ExpectedDiastolicMaxMMHG,
		g.ExpectedBand,
	)
	if g.CardiovascularContraindication {
		base += " Elevated vascular burden flags cardiovascular caution for hemodynamic medications."
	}
	if g.GestationalHemodynamicShift {
		base += " Active pregnancy modulates systemic vascular resistance and requires gestational blood pressure tracking."
	}
	if g.NonOVascularBaselineNote {
		base += " Non-O blood group carries a modest baseline endothelial/vascular predisposition."
	}
	return base
}

func buildHealthVitalityGuidance(
	stage DevelopmentalStage,
	tier HeartHealth,
	profile *HealthProfileInput,
	training TrainingAdaptationContext,
	isDeceased bool,
	isImmutableReplay bool,
) HealthVitalityGuidance {
	spec := vitalitySpecForTier(tier)
	score := spec.baseScore

	// Fine-tune within the tier's bounded clinical interval using observable
	// cardiopulmonary companions and active training without crossing tier
	// boundaries so strict monotonicity across the four heart_health tiers holds.
	score += stageVitalityOffset(stage)
	score += companionVitalityOffset(profile)
	score += trainingVitalityOffset(training)
	score = min(max(round1(score), spec.minScore), spec.maxScore)

	trend := resolveVitalityTrend(training.TrainingTrend, isDeceased, isImmutableReplay)
	narrative := formatHealthVitalityNarrative(stage, tier, score, spec.band, trend)

	return HealthVitalityGuidance{
		TargetCalculator:               vitalityTargetCalculator,
		VitalityBand:                   spec.band,
		VitalityTrend:                  trend,
		Narrative:                      narrative,
		CardiovascularVitalityScore:    score,
		RecommendedAxisWeight:          RecommendedCardiovascularVitalityWeight,
		DesireRecoveryMultiplierCue:    spec.desireRecoveryMult,
		CardiovascularContraindication: spec.contraindicationCue,
	}
}

func stageVitalityOffset(stage DevelopmentalStage) float64 {
	switch stage {
	case StageElder:
		return -2.5
	case StageNewborn, StageInfant:
		return -1.0
	default:
		return 0.0
	}
}

func companionVitalityOffset(profile *HealthProfileInput) float64 {
	if profile == nil {
		return 0.0
	}
	delta := 0.0
	switch profile.RespiratoryHealth {
	case RespiratoryAthletic:
		delta += 2.0
	case RespiratoryBelowAverage:
		delta -= 1.5
	case RespiratoryImpaired:
		delta -= 4.0
	}
	switch profile.SleepRecoveryQuality {
	case SleepRecoveryOptimal:
		delta += 1.0
	case SleepRecoveryPoor:
		delta -= 2.0
	}
	switch profile.StressLevel {
	case StressLevelLow:
		delta += 1.0
	case StressLevelHigh:
		delta -= 2.0
	}
	return delta
}

func trainingVitalityOffset(training TrainingAdaptationContext) float64 {
	if !training.HasActiveRPTraining || !training.DevelopmentalTrainingEligible {
		return 0.0
	}
	switch training.TrainingTrend {
	case TrainingTrendImproving:
		return 2.0
	case TrainingTrendRecovering:
		return 1.5
	case TrainingTrendDeconditioning:
		return -2.0
	default:
		return 0.0
	}
}

func resolveVitalityTrend(trend TrainingTrend, isDeceased, isImmutableReplay bool) string {
	if isDeceased || isImmutableReplay || trend == TrainingTrendHistoricalSealed {
		return "HISTORICAL_SEALED"
	}
	switch trend {
	case TrainingTrendImproving:
		return "IMPROVING"
	case TrainingTrendDeconditioning:
		return "DECLINING"
	case TrainingTrendRecovering:
		return "RECOVERING"
	default:
		return "STABLE"
	}
}

func formatHealthVitalityNarrative(
	stage DevelopmentalStage,
	tier HeartHealth,
	score float64,
	band string,
	trend string,
) string {
	return fmt.Sprintf(
		"Cardiovascular vitality scores %.1f/100 (%s, weight %.0f%%) for %s heart health at the %s stage (trend: %s), shaping systemic endurance and reproductive resilience.",
		score,
		band,
		RecommendedCardiovascularVitalityWeight*100.0,
		heartHealthLabel(tier),
		stageLowerLabel(stage),
		trend,
	)
}

func round1(v float64) float64 {
	return math.Round(v*10.0) / 10.0
}
