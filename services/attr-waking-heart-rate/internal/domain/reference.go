// SPDX-License-Identifier: BSD-3-Clause

package domain

import "math"

const (
	// ReferenceModelVersion identifies the versioned physiological waking heart
	// rate age-stage reference bands, heart_health calibration intervals,
	// gestational hemodynamic elevation curve, and conditioning trend rules
	// embedded in this stateless Phase 2 calculator.
	ReferenceModelVersion = "waking-hr-lifecycle-bands-v1"

	gestationalElevationMinBPM int32 = 10
	gestationalElevationMaxBPM int32 = 20

	gestationalMultipleExtraBPM   = 2.0
	gestationalMaxDeltaClampBPM   = 22.0
	gestationalMaxWeeksClamp      = 42.0
	gestationalTrimester1MaxWeeks = 13.0
	gestationalTrimester2MaxWeeks = 27.0
	recoveryDecayExponent         = 1.5
	hoursPerWeek                  = 168.0
	fullRecoveryPctScale          = 100.0
)

// ReferenceBand describes a physiological resting heart rate interval in bpm.
type ReferenceBand struct {
	Label             string
	MinBPM            int32
	MaxBPM            int32
	MidpointBPM       int32
	InstabilityFlag   bool
	ElevatedThreshold bool
}

type hrCurveKnot struct {
	ageYears float64
	bpm      float64
}

// baselineHRCurveKnots models continuous resting waking heart rate maturation
// for a HEALTHY_NORMAL non-pregnant baseline across the human lifespan
// (newborn/infant 110-140 bpm -> child 80-110 bpm -> adolescent 65-85 bpm ->
// adult 60-74 bpm -> gentle late-life sinoatrial shift in elder years).
var baselineHRCurveKnots = []hrCurveKnot{
	{ageYears: 0.0, bpm: 132.0},
	{ageYears: 0.08, bpm: 126.0},
	{ageYears: 0.5, bpm: 122.0},
	{ageYears: 1.0, bpm: 118.0},
	{ageYears: 2.0, bpm: 106.0},
	{ageYears: 5.0, bpm: 96.0},
	{ageYears: 8.0, bpm: 90.0},
	{ageYears: 11.9, bpm: 84.0},
	{ageYears: 12.0, bpm: 78.0},
	{ageYears: 15.0, bpm: 73.0},
	{ageYears: 18.0, bpm: 67.0},
	{ageYears: 40.0, bpm: 67.0},
	{ageYears: 60.0, bpm: 68.5},
	{ageYears: 65.0, bpm: 70.0},
	{ageYears: 80.0, bpm: 72.5},
	{ageYears: 100.0, bpm: 74.0},
}

// ageStageReferenceBand returns the canonical developmental age-stage reference
// band (Concept §2.4, ROADMAP P2-15). For ADULT and ELDER stages, the primary
// reference band is directly calibrated to heart_health.
func ageStageReferenceBand(stage DevelopmentalStage, tier HeartHealth) ReferenceBand {
	switch stage {
	case StageNewborn:
		return ReferenceBand{
			Label:       "Newborn Reference Band (110–140 bpm)",
			MinBPM:      110,
			MaxBPM:      140,
			MidpointBPM: 126,
		}
	case StageInfant:
		return ReferenceBand{
			Label:       "Infant Reference Band (110–140 bpm)",
			MinBPM:      110,
			MaxBPM:      140,
			MidpointBPM: 122,
		}
	case StageChild:
		return ReferenceBand{
			Label:       "Child Reference Band (80–110 bpm)",
			MinBPM:      80,
			MaxBPM:      110,
			MidpointBPM: 94,
		}
	case StageAdolescent:
		return ReferenceBand{
			Label:       "Adolescent Reference Band (65–85 bpm)",
			MinBPM:      65,
			MaxBPM:      85,
			MidpointBPM: 74,
		}
	case StageElder:
		return elderCalibratedBand(tier)
	default:
		return adultCalibratedBand(tier)
	}
}

// calibratedBandForStageAndTier returns the heart_health-calibrated resting
// waking heart rate expectation band aligned with attr-heart-health (P2-14).
func calibratedBandForStageAndTier(stage DevelopmentalStage, tier HeartHealth) ReferenceBand {
	switch stage {
	case StageNewborn:
		return newbornCalibratedBand(tier)
	case StageInfant:
		return infantCalibratedBand(tier)
	case StageChild:
		return childCalibratedBand(tier)
	case StageAdolescent:
		return adolescentCalibratedBand(tier)
	case StageElder:
		return elderCalibratedBand(tier)
	default:
		return adultCalibratedBand(tier)
	}
}

func newbornCalibratedBand(tier HeartHealth) ReferenceBand {
	if tier == HeartHealthIll {
		return ReferenceBand{
			Label:             "Newborn Elevated/Unstable ILL Band (>140 bpm)",
			MinBPM:            141,
			MaxBPM:            175,
			MidpointBPM:       155,
			InstabilityFlag:   true,
			ElevatedThreshold: true,
		}
	}
	return ReferenceBand{
		Label:       "Newborn Physiological Baseline (110–140 bpm)",
		MinBPM:      110,
		MaxBPM:      140,
		MidpointBPM: 126,
	}
}

func infantCalibratedBand(tier HeartHealth) ReferenceBand {
	if tier == HeartHealthIll {
		return ReferenceBand{
			Label:             "Infant Elevated/Unstable ILL Band (>140 bpm)",
			MinBPM:            141,
			MaxBPM:            170,
			MidpointBPM:       152,
			InstabilityFlag:   true,
			ElevatedThreshold: true,
		}
	}
	return ReferenceBand{
		Label:       "Infant Physiological Baseline (110–140 bpm)",
		MinBPM:      110,
		MaxBPM:      140,
		MidpointBPM: 122,
	}
}

func childCalibratedBand(tier HeartHealth) ReferenceBand {
	switch tier {
	case HeartHealthHealthySporty:
		return ReferenceBand{Label: "Child Active Aerobic Band (75–95 bpm)", MinBPM: 75, MaxBPM: 95, MidpointBPM: 85}
	case HeartHealthHealthyNotSporty:
		return ReferenceBand{Label: "Child Unconditioned Band (90–110 bpm)", MinBPM: 90, MaxBPM: 110, MidpointBPM: 100}
	case HeartHealthIll:
		return ReferenceBand{
			Label:             "Child Elevated/Unstable ILL Band (>110 bpm)",
			MinBPM:            111,
			MaxBPM:            135,
			MidpointBPM:       120,
			InstabilityFlag:   true,
			ElevatedThreshold: true,
		}
	default:
		return ReferenceBand{Label: "Child Physiological Baseline (80–105 bpm)", MinBPM: 80, MaxBPM: 105, MidpointBPM: 92}
	}
}

func adolescentCalibratedBand(tier HeartHealth) ReferenceBand {
	switch tier {
	case HeartHealthHealthySporty:
		return ReferenceBand{Label: "Adolescent Athletic Band (55–68 bpm)", MinBPM: 55, MaxBPM: 68, MidpointBPM: 61}
	case HeartHealthHealthyNotSporty:
		return ReferenceBand{Label: "Adolescent Unconditioned Band (75–85 bpm)", MinBPM: 75, MaxBPM: 85, MidpointBPM: 80}
	case HeartHealthIll:
		return ReferenceBand{
			Label:             "Adolescent Elevated/Unstable ILL Band (>85 bpm)",
			MinBPM:            86,
			MaxBPM:            115,
			MidpointBPM:       98,
			InstabilityFlag:   true,
			ElevatedThreshold: true,
		}
	default:
		return ReferenceBand{Label: "Adolescent Physiological Baseline (65–80 bpm)", MinBPM: 65, MaxBPM: 80, MidpointBPM: 72}
	}
}

func adultCalibratedBand(tier HeartHealth) ReferenceBand {
	switch tier {
	case HeartHealthHealthySporty:
		return ReferenceBand{Label: "Adult Healthy (Sporty) Band (45–59 bpm)", MinBPM: 45, MaxBPM: 59, MidpointBPM: 52}
	case HeartHealthHealthyNotSporty:
		return ReferenceBand{Label: "Adult Healthy (Not Sporty) Band (75–90 bpm)", MinBPM: 75, MaxBPM: 90, MidpointBPM: 82}
	case HeartHealthIll:
		return ReferenceBand{
			Label:             "Adult Ill Elevated/Unstable Band (>90 bpm)",
			MinBPM:            91,
			MaxBPM:            115,
			MidpointBPM:       100,
			InstabilityFlag:   true,
			ElevatedThreshold: true,
		}
	default:
		return ReferenceBand{Label: "Adult Healthy (Normal) Band (60–74 bpm)", MinBPM: 60, MaxBPM: 74, MidpointBPM: 67}
	}
}

func elderCalibratedBand(tier HeartHealth) ReferenceBand {
	switch tier {
	case HeartHealthHealthySporty:
		return ReferenceBand{Label: "Elder Healthy (Sporty) Band (50–64 bpm)", MinBPM: 50, MaxBPM: 64, MidpointBPM: 57}
	case HeartHealthHealthyNotSporty:
		return ReferenceBand{Label: "Elder Healthy (Not Sporty) Band (78–92 bpm)", MinBPM: 78, MaxBPM: 92, MidpointBPM: 85}
	case HeartHealthIll:
		return ReferenceBand{
			Label:             "Elder Ill Elevated/Unstable Band (>92 bpm)",
			MinBPM:            93,
			MaxBPM:            115,
			MidpointBPM:       102,
			InstabilityFlag:   true,
			ElevatedThreshold: true,
		}
	default:
		return ReferenceBand{Label: "Elder Healthy (Normal) Band (64–78 bpm)", MinBPM: 64, MaxBPM: 78, MidpointBPM: 71}
	}
}

func evalBaselineNormalHR(ageYears float64) float64 {
	if ageYears <= baselineHRCurveKnots[0].ageYears {
		return baselineHRCurveKnots[0].bpm
	}
	last := baselineHRCurveKnots[len(baselineHRCurveKnots)-1]
	if ageYears >= last.ageYears {
		return last.bpm
	}
	for i := 1; i < len(baselineHRCurveKnots); i++ {
		hi := baselineHRCurveKnots[i]
		if ageYears <= hi.ageYears {
			lo := baselineHRCurveKnots[i-1]
			span := hi.ageYears - lo.ageYears
			if span <= 0 {
				return hi.bpm
			}
			t := (ageYears - lo.ageYears) / span
			return lo.bpm + t*(hi.bpm-lo.bpm)
		}
	}
	return last.bpm
}

func tierBaselineOffsetBPM(stage DevelopmentalStage, tier HeartHealth) float64 {
	switch stage {
	case StageNewborn, StageInfant:
		if tier == HeartHealthIll {
			return 28.0
		}
		return 0.0
	case StageChild:
		return childTierOffsetBPM(tier)
	case StageAdolescent:
		return adolescentTierOffsetBPM(tier)
	default:
		return adultOrElderTierOffsetBPM(tier)
	}
}

func childTierOffsetBPM(tier HeartHealth) float64 {
	switch tier {
	case HeartHealthHealthySporty:
		return -7.0
	case HeartHealthHealthyNotSporty:
		return 8.0
	case HeartHealthIll:
		return 28.0
	default:
		return 0.0
	}
}

func adolescentTierOffsetBPM(tier HeartHealth) float64 {
	switch tier {
	case HeartHealthHealthySporty:
		return -11.0
	case HeartHealthHealthyNotSporty:
		return 8.0
	case HeartHealthIll:
		return 26.0
	default:
		return 0.0
	}
}

func adultOrElderTierOffsetBPM(tier HeartHealth) float64 {
	switch tier {
	case HeartHealthHealthySporty:
		return -15.0
	case HeartHealthHealthyNotSporty:
		return 15.0
	case HeartHealthIll:
		return 33.0
	default:
		return 0.0
	}
}

// evalGestationalElevationBPM returns the expected maternal resting heart rate
// increase (bpm) at gestational age in weeks. Plasma volume and cardiac output
// expansion elevate waking HR progressively across Trimesters 1-3 (+10 to +20
// bpm for singleton gestation, with a modest +2 bpm adjustment for multiples).
func evalGestationalElevationBPM(weeks float64, isMultiple bool) float64 {
	w := min(max(weeks, 0.0), gestationalMaxWeeksClamp)
	var delta float64
	switch {
	case w <= 4.0:
		delta = 2.0 + (w/4.0)*4.0
	case w <= 8.0:
		delta = 6.0 + ((w-4.0)/4.0)*4.0
	case w <= gestationalTrimester1MaxWeeks:
		delta = 10.0 + ((w-8.0)/5.0)*2.5
	case w <= gestationalTrimester2MaxWeeks:
		delta = 12.5 + ((w-gestationalTrimester1MaxWeeks)/(gestationalTrimester2MaxWeeks-gestationalTrimester1MaxWeeks))*4.0
	case w <= 40.0:
		delta = 16.5 + ((w-gestationalTrimester2MaxWeeks)/(40.0-gestationalTrimester2MaxWeeks))*3.5
	default:
		delta = 20.0
	}
	if isMultiple && w >= 8.0 {
		delta += gestationalMultipleExtraBPM
	}
	return min(delta, gestationalMaxDeltaClampBPM)
}

func evalRecoveryResidualFraction(progress float64) float64 {
	clamped := min(max(progress, 0.0), 1.0)
	return math.Pow(1.0-clamped, recoveryDecayExponent)
}

func classifyTrimester(weeks float64) int32 {
	switch {
	case weeks < gestationalTrimester1MaxWeeks:
		return 1
	case weeks < gestationalTrimester2MaxWeeks:
		return 2
	default:
		return 3
	}
}

func computeVitalityHRSubscore(
	stage DevelopmentalStage,
	tier HeartHealth,
	nonPregnantHR float64,
) float64 {
	if stage == StageNewborn || stage == StageInfant {
		return pediatricVitalityHRSubscore(nonPregnantHR, 110.0, 140.0, tier)
	}
	if stage == StageChild {
		return pediatricVitalityHRSubscore(nonPregnantHR, 80.0, 110.0, tier)
	}
	if stage == StageAdolescent {
		return pediatricVitalityHRSubscore(nonPregnantHR, 65.0, 85.0, tier)
	}

	// Adult and elder continuous resting-HR vitality index [10..98]:
	// athletic low resting HR yields peak cardiovascular efficiency while
	// elevated resting HR (>90 bpm) reflects impaired vagal/cardiac reserve.
	shift := 0.0
	if stage == StageElder {
		shift = 4.0
	}
	adj := nonPregnantHR - shift
	var score float64
	switch {
	case adj < 40.0:
		score = 78.0
	case adj <= 59.0:
		score = 96.0 - ((adj-45.0)/14.0)*6.0
		score = min(max(score, 88.0), 98.0)
	case adj <= 74.0:
		score = 88.0 - ((adj-60.0)/14.0)*14.0
	case adj <= 90.0:
		score = 73.0 - ((adj-75.0)/15.0)*18.0
	default:
		score = 48.0 - ((adj - 90.0) * 1.1)
	}
	if tier == HeartHealthIll {
		score = min(score, 42.0)
	}
	return round1(min(max(score, 10.0), 98.0))
}

func pediatricVitalityHRSubscore(hr, low, high float64, tier HeartHealth) float64 {
	if tier == HeartHealthIll || hr > high {
		excess := max(0.0, hr-high)
		return round1(min(max(45.0-excess*0.8, 15.0), 48.0))
	}
	if hr < low {
		deficit := low - hr
		if deficit <= 12.0 {
			return round1(min(92.0, 86.0+deficit*0.4))
		}
		return round1(max(55.0, 82.0-(deficit-12.0)*1.2))
	}
	pos := (hr - low) / (high - low)
	return round1(88.0 - pos*14.0)
}

func round1(v float64) float64 {
	return math.Round(v*10.0) / 10.0
}
