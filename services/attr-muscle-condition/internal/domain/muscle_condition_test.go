// SPDX-License-Identifier: BSD-3-Clause

package domain_test

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ladrost/princesspink/services/attr-muscle-condition/internal/domain"
)

func TestCalculateMuscleConditionPreBirthAndPrenatalLossHandling(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		input           domain.MuscleConditionInput
		wantStage       domain.DevelopmentalStage
		wantLifecycle   domain.LifecycleState
		wantAgeSource   domain.AgeSource
		wantRange       string
		wantFogFiltered bool
		wantDeceased    bool
		wantLoss        bool
	}{
		{
			name: "not yet conceived returns N/A",
			input: domain.MuscleConditionInput{
				SimTime:        time.Date(2025, time.January, 10, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: new(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)),
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleConceived,
				DiscoveryMode:  domain.DiscoveryModeRealisticFog,
			},
			wantStage:     domain.StageUnspecified,
			wantLifecycle: domain.LifecycleUnconceived,
			wantAgeSource: domain.AgeSourceSnapshotIdentity,
			wantRange:     "Not Yet Conceived",
		},
		{
			name: "conceived under REALISTIC_FOG returns N/A with fog filter and ignores health profile",
			input: domain.MuscleConditionInput{
				SimTime:        time.Date(2025, time.March, 10, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: new(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)),
				HealthProfile:  &domain.HealthProfileInput{MuscleCondition: domain.MuscleConditionBodyBuilder},
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleConceived,
				DiscoveryMode:  domain.DiscoveryModeRealisticFog,
			},
			wantStage:       domain.StagePrenatal,
			wantLifecycle:   domain.LifecycleConceived,
			wantAgeSource:   domain.AgeSourceSnapshotIdentity,
			wantRange:       "Prenatal (Pre-birth)",
			wantFogFiltered: true,
		},
		{
			name: "conceived under CLINICAL_TRANSPARENT returns N/A without fog filter",
			input: domain.MuscleConditionInput{
				SimTime:        time.Date(2025, time.March, 10, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: new(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)),
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleConceived,
				DiscoveryMode:  domain.DiscoveryModeClinicalTransparent,
			},
			wantStage:     domain.StagePrenatal,
			wantLifecycle: domain.LifecycleConceived,
			wantAgeSource: domain.AgeSourceSnapshotIdentity,
			wantRange:     "Prenatal (Pre-birth)",
		},
		{
			name: "gestating with future DOB masks birth and returns prenatal N/A",
			input: domain.MuscleConditionInput{
				SimTime:        time.Date(2025, time.June, 15, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: new(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)),
				DateOfBirth:    new(domain.SimDate{Year: 2025, Month: 12, Day: 1}),
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleGestating,
				DiscoveryMode:  domain.DiscoveryModeRealisticFog,
			},
			wantStage:     domain.StagePrenatal,
			wantLifecycle: domain.LifecycleGestating,
			wantAgeSource: domain.AgeSourceSnapshotIdentity,
			wantRange:     "Prenatal (Pre-birth)",
		},
		{
			name: "prenatal loss returns N/A deceased loss state",
			input: domain.MuscleConditionInput{
				SimTime:        time.Date(2025, time.July, 1, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: new(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)),
				DateOfDeath:    new(domain.SimDate{Year: 2025, Month: 5, Day: 10}),
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleDeceased,
				DiscoveryMode:  domain.DiscoveryModeRealisticFog,
				BiologicalAge: &domain.BiologicalAgeDependency{
					DevelopmentalStage: domain.StagePrenatal,
					IsBorn:             new(false),
					IsPrenatalLoss:     new(true),
				},
			},
			wantStage:     domain.StagePrenatal,
			wantLifecycle: domain.LifecycleDeceased,
			wantAgeSource: domain.AgeSourceDependencyBiologicalAge,
			wantRange:     "Prenatal (Loss)",
			wantDeceased:  true,
			wantLoss:      true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			res, err := domain.CalculateMuscleCondition(tc.input)
			if err != nil {
				t.Fatalf("CalculateMuscleCondition() unexpected error: %v", err)
			}
			if res.Applicable {
				t.Errorf("Applicable = true, want false")
			}
			if res.FormattedValue != "N/A" {
				t.Errorf("FormattedValue = %q, want N/A", res.FormattedValue)
			}
			if res.DevelopmentalStage != tc.wantStage {
				t.Errorf("DevelopmentalStage = %q, want %q", res.DevelopmentalStage, tc.wantStage)
			}
			if res.EffectiveLifecycle != tc.wantLifecycle {
				t.Errorf("EffectiveLifecycle = %q, want %q", res.EffectiveLifecycle, tc.wantLifecycle)
			}
			if res.AgeSource != tc.wantAgeSource {
				t.Errorf("AgeSource = %q, want %q", res.AgeSource, tc.wantAgeSource)
			}
			if res.ConfidenceOrRange != tc.wantRange {
				t.Errorf("ConfidenceOrRange = %q, want %q", res.ConfidenceOrRange, tc.wantRange)
			}
			if res.FogFiltered != tc.wantFogFiltered {
				t.Errorf("FogFiltered = %v, want %v", res.FogFiltered, tc.wantFogFiltered)
			}
			if res.IsDeceased != tc.wantDeceased || res.IsPrenatalLoss != tc.wantLoss {
				t.Errorf("deceased/loss = (%v, %v), want (%v, %v)", res.IsDeceased, res.IsPrenatalLoss, tc.wantDeceased, tc.wantLoss)
			}
			if res.LockState != domain.LockStateNotApplicable {
				t.Errorf("LockState = %q, want NOT_APPLICABLE", res.LockState)
			}
			if res.DevelopmentalContext != nil || res.BMIInterpretationGuidance != nil || res.BodyFatIndexGuidance != nil {
				t.Errorf("expected nil born contexts on non-applicable pre-birth result")
			}
		})
	}
}

func TestCalculateMuscleConditionAllFourCanonicalTiersAndDownstreamGuidance(t *testing.T) {
	t.Parallel()

	dob := domain.SimDate{Year: 1998, Month: 6, Day: 15}
	simTime := time.Date(2026, time.June, 15, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		tier             domain.MuscleCondition
		wantLabel        string
		wantRank         int32
		wantBMICaution   domain.BMICautionBand
		wantMuscularDist bool
		wantSignBFOffset int // -1 negative, 0 zero, +1 positive
	}{
		{
			tier:             domain.MuscleConditionWeak,
			wantLabel:        "Weak",
			wantRank:         1,
			wantBMICaution:   domain.BMICautionLowLeanMass,
			wantMuscularDist: false,
			wantSignBFOffset: 1,
		},
		{
			tier:             domain.MuscleConditionNormal,
			wantLabel:        "Normal",
			wantRank:         2,
			wantBMICaution:   domain.BMICautionNone,
			wantMuscularDist: false,
			wantSignBFOffset: 0,
		},
		{
			tier:             domain.MuscleConditionSporty,
			wantLabel:        "Sporty",
			wantRank:         3,
			wantBMICaution:   domain.BMICautionAthleticLeanMass,
			wantMuscularDist: true,
			wantSignBFOffset: -1,
		},
		{
			tier:             domain.MuscleConditionBodyBuilder,
			wantLabel:        "Body Builder",
			wantRank:         4,
			wantBMICaution:   domain.BMICautionHighLeanMassOverride,
			wantMuscularDist: true,
			wantSignBFOffset: -1,
		},
	}

	var prevVitality float64
	var prevMuscleShare float64
	var prevBMIShift float64

	for i, tc := range tests {
		res, err := domain.CalculateMuscleCondition(domain.MuscleConditionInput{
			SimTime:        simTime,
			DateOfBirth:    &dob,
			Gender:         domain.GenderMale,
			LifecycleState: domain.LifecycleAlive,
			HealthProfile: &domain.HealthProfileInput{
				MuscleCondition: tc.tier,
				UpdatedAtSim:    new(simTime.Add(-24 * time.Hour)),
			},
		})
		if err != nil {
			t.Fatalf("CalculateMuscleCondition(%s) error: %v", tc.tier, err)
		}
		if !res.Applicable {
			t.Fatalf("%s: Applicable = false, want true", tc.tier)
		}
		if res.MuscleCondition != tc.tier || res.FormattedValue != tc.wantLabel || res.MuscleConditionTierRank != tc.wantRank {
			t.Errorf("%s: got (%q, %q, rank=%d), want (%q, %q, rank=%d)",
				tc.tier, res.MuscleCondition, res.FormattedValue, res.MuscleConditionTierRank,
				tc.tier, tc.wantLabel, tc.wantRank)
		}
		if res.MuscleConditionSource != domain.MuscleConditionSourceCanonicalProfile {
			t.Errorf("%s: source = %q, want CANONICAL_PROFILE", tc.tier, res.MuscleConditionSource)
		}
		if res.LockState != domain.LockStateLivePrimaryMutable || !res.RPTrainingMutable {
			t.Errorf("%s: lockState/mutable = (%q, %v), want LIVE_PRIMARY_MUTABLE/true", tc.tier, res.LockState, res.RPTrainingMutable)
		}

		// Verify attr-bmi lean-mass interpretation guidance.
		if res.BMIInterpretationGuidance == nil {
			t.Fatalf("%s: BMIInterpretationGuidance is nil", tc.tier)
		}
		bmiG := res.BMIInterpretationGuidance
		if bmiG.TargetCalculator != "attr-bmi" {
			t.Errorf("%s: bmi target = %q, want attr-bmi", tc.tier, bmiG.TargetCalculator)
		}
		if bmiG.BMIClassificationCautionBand != tc.wantBMICaution {
			t.Errorf("%s: bmi caution = %q, want %q", tc.tier, bmiG.BMIClassificationCautionBand, tc.wantBMICaution)
		}
		if bmiG.MuscularWeightDistinctionActive != tc.wantMuscularDist || res.MuscularWeightDistinctionActive != tc.wantMuscularDist {
			t.Errorf("%s: muscular weight distinction = (%v, %v), want %v",
				tc.tier, bmiG.MuscularWeightDistinctionActive, res.MuscularWeightDistinctionActive, tc.wantMuscularDist)
		}
		if i > 0 && bmiG.ExpectedBMILeanShiftKGM2 <= prevBMIShift {
			t.Errorf("%s: expected strictly increasing BMI lean shift (%.2f <= %.2f)", tc.tier, bmiG.ExpectedBMILeanShiftKGM2, prevBMIShift)
		}
		prevBMIShift = bmiG.ExpectedBMILeanShiftKGM2

		// Verify attr-body-fat-index lean-mass & essential-fat guidance.
		if res.BodyFatIndexGuidance == nil {
			t.Fatalf("%s: BodyFatIndexGuidance is nil", tc.tier)
		}
		bfG := res.BodyFatIndexGuidance
		if bfG.TargetCalculator != "attr-body-fat-index" {
			t.Errorf("%s: body-fat target = %q, want attr-body-fat-index", tc.tier, bfG.TargetCalculator)
		}
		if bfG.EssentialFatFloorPct < 2.0 || bfG.EssentialFatFloorPct > 5.0 {
			t.Errorf("%s: adult male essential fat floor = %.2f, want in [2.0, 5.0]", tc.tier, bfG.EssentialFatFloorPct)
		}
		switch tc.wantSignBFOffset {
		case 1:
			if bfG.BodyFatPercentageOffsetPct <= 0 {
				t.Errorf("%s: expected positive BF%% offset, got %.2f", tc.tier, bfG.BodyFatPercentageOffsetPct)
			}
		case 0:
			if bfG.BodyFatPercentageOffsetPct != 0 {
				t.Errorf("%s: expected zero BF%% offset, got %.2f", tc.tier, bfG.BodyFatPercentageOffsetPct)
			}
		case -1:
			if bfG.BodyFatPercentageOffsetPct >= 0 {
				t.Errorf("%s: expected negative BF%% offset, got %.2f", tc.tier, bfG.BodyFatPercentageOffsetPct)
			}
		}
		if bfG.ExpectedSkeletalMuscleShareOfLBM <= 0 || bfG.ExpectedSkeletalMuscleShareOfLBM >= 1.0 {
			t.Errorf("%s: skeletal muscle share of LBM = %.4f, must be strictly in (0, 1)", tc.tier, bfG.ExpectedSkeletalMuscleShareOfLBM)
		}
		if i > 0 && bfG.ExpectedSkeletalMuscleShareOfLBM <= prevMuscleShare {
			t.Errorf("%s: expected increasing skeletal muscle share (%.4f <= %.4f)", tc.tier, bfG.ExpectedSkeletalMuscleShareOfLBM, prevMuscleShare)
		}
		prevMuscleShare = bfG.ExpectedSkeletalMuscleShareOfLBM

		// Verify attr-health-vitality sub-score monotonicity.
		if res.HealthVitalityGuidance == nil {
			t.Fatalf("%s: HealthVitalityGuidance is nil", tc.tier)
		}
		vitG := res.HealthVitalityGuidance
		if vitG.RecommendedAxisWeight != domain.RecommendedMusculoskeletalVitalityWeight {
			t.Errorf("%s: vitality weight = %.2f, want %.2f", tc.tier, vitG.RecommendedAxisWeight, domain.RecommendedMusculoskeletalVitalityWeight)
		}
		if i > 0 && vitG.MusculoskeletalVitalityScore <= prevVitality {
			t.Errorf("%s: expected strictly increasing vitality score (%.2f <= %.2f)", tc.tier, vitG.MusculoskeletalVitalityScore, prevVitality)
		}
		prevVitality = vitG.MusculoskeletalVitalityScore
	}

	// Verify female adult essential-fat floor (10–13% physiological span).
	femRes, err := domain.CalculateMuscleCondition(domain.MuscleConditionInput{
		SimTime:        simTime,
		DateOfBirth:    &dob,
		Gender:         domain.GenderFemale,
		LifecycleState: domain.LifecycleAlive,
		HealthProfile:  &domain.HealthProfileInput{MuscleCondition: domain.MuscleConditionBodyBuilder},
	})
	if err != nil {
		t.Fatalf("CalculateMuscleCondition(female BODY_BUILDER) error: %v", err)
	}
	if femRes.BodyFatIndexGuidance.EssentialFatFloorPct < 10.0 || femRes.BodyFatIndexGuidance.EssentialFatFloorPct > 13.0 {
		t.Errorf("adult female essential fat floor = %.2f, want in [10.0, 13.0]", femRes.BodyFatIndexGuidance.EssentialFatFloorPct)
	}
}

func TestCalculateMuscleConditionDevelopmentalStagesAndSarcopeniaAnnotations(t *testing.T) {
	t.Parallel()

	simTime := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name                    string
		dob                     domain.SimDate
		gender                  domain.Gender
		tier                    domain.MuscleCondition
		wantStage               domain.DevelopmentalStage
		wantGrowthPhase         domain.GrowthPhase
		wantSarcopeniaRisk      domain.SarcopeniaRiskBand
		wantHypertrophyBand     domain.HypertrophyPotentialBand
		wantResistanceEligible  bool
		wantHypertrophyEligible bool
		wantTypical             bool
	}{
		{
			name:                    "newborn neonatal myogenesis",
			dob:                     domain.SimDate{Year: 2026, Month: 6, Day: 20},
			gender:                  domain.GenderFemale,
			tier:                    domain.MuscleConditionNormal,
			wantStage:               domain.StageNewborn,
			wantGrowthPhase:         domain.GrowthPhaseNeonatalMyogenesis,
			wantSarcopeniaRisk:      domain.SarcopeniaRiskNone,
			wantHypertrophyBand:     domain.HypertrophyPrepubertalLimited,
			wantResistanceEligible:  false,
			wantHypertrophyEligible: false,
			wantTypical:             true,
		},
		{
			name:                    "infant neuromuscular motor development",
			dob:                     domain.SimDate{Year: 2025, Month: 10, Day: 1},
			gender:                  domain.GenderMale,
			tier:                    domain.MuscleConditionNormal,
			wantStage:               domain.StageInfant,
			wantGrowthPhase:         domain.GrowthPhaseInfantMotorDevelopment,
			wantSarcopeniaRisk:      domain.SarcopeniaRiskNone,
			wantHypertrophyBand:     domain.HypertrophyPrepubertalLimited,
			wantResistanceEligible:  false,
			wantHypertrophyEligible: false,
			wantTypical:             true,
		},
		{
			name:                    "childhood linear growth with atypical BODY_BUILDER clamp annotation",
			dob:                     domain.SimDate{Year: 2018, Month: 7, Day: 1},
			gender:                  domain.GenderMale,
			tier:                    domain.MuscleConditionBodyBuilder,
			wantStage:               domain.StageChild,
			wantGrowthPhase:         domain.GrowthPhaseChildhoodGrowth,
			wantSarcopeniaRisk:      domain.SarcopeniaRiskNone,
			wantHypertrophyBand:     domain.HypertrophyPrepubertalLimited,
			wantResistanceEligible:  true,
			wantHypertrophyEligible: false,
			wantTypical:             false,
		},
		{
			name:                    "adolescent pubertal accrual",
			dob:                     domain.SimDate{Year: 2010, Month: 7, Day: 1},
			gender:                  domain.GenderMale,
			tier:                    domain.MuscleConditionSporty,
			wantStage:               domain.StageAdolescent,
			wantGrowthPhase:         domain.GrowthPhasePubertalAccrual,
			wantSarcopeniaRisk:      domain.SarcopeniaRiskNone,
			wantHypertrophyBand:     domain.HypertrophyPubertalRising,
			wantResistanceEligible:  true,
			wantHypertrophyEligible: true,
			wantTypical:             true,
		},
		{
			name:                    "young adult peak mass",
			dob:                     domain.SimDate{Year: 2000, Month: 7, Day: 1},
			gender:                  domain.GenderFemale,
			tier:                    domain.MuscleConditionSporty,
			wantStage:               domain.StageAdult,
			wantGrowthPhase:         domain.GrowthPhasePeakAdultMass,
			wantSarcopeniaRisk:      domain.SarcopeniaRiskNone,
			wantHypertrophyBand:     domain.HypertrophyPeakAnabolic,
			wantResistanceEligible:  true,
			wantHypertrophyEligible: true,
			wantTypical:             true,
		},
		{
			name:                    "mid adult weak early sarcopenia watch",
			dob:                     domain.SimDate{Year: 1985, Month: 7, Day: 1},
			gender:                  domain.GenderMale,
			tier:                    domain.MuscleConditionWeak,
			wantStage:               domain.StageAdult,
			wantGrowthPhase:         domain.GrowthPhaseMidAdultMaintenance,
			wantSarcopeniaRisk:      domain.SarcopeniaRiskLow,
			wantHypertrophyBand:     domain.HypertrophyMaintenanceResponsive,
			wantResistanceEligible:  true,
			wantHypertrophyEligible: true,
			wantTypical:             true,
		},
		{
			name:                    "late adult pre-sarcopenic weak elevated risk",
			dob:                     domain.SimDate{Year: 1968, Month: 7, Day: 1},
			gender:                  domain.GenderFemale,
			tier:                    domain.MuscleConditionWeak,
			wantStage:               domain.StageAdult,
			wantGrowthPhase:         domain.GrowthPhaseLateAdultPreSarcopenic,
			wantSarcopeniaRisk:      domain.SarcopeniaRiskElevated,
			wantHypertrophyBand:     domain.HypertrophyMaintenanceResponsive,
			wantResistanceEligible:  true,
			wantHypertrophyEligible: true,
			wantTypical:             true,
		},
		{
			name:                    "elder 72y weak high sarcopenia risk",
			dob:                     domain.SimDate{Year: 1954, Month: 7, Day: 1},
			gender:                  domain.GenderMale,
			tier:                    domain.MuscleConditionWeak,
			wantStage:               domain.StageElder,
			wantGrowthPhase:         domain.GrowthPhaseElderSarcopeniaWindow,
			wantSarcopeniaRisk:      domain.SarcopeniaRiskHigh,
			wantHypertrophyBand:     domain.HypertrophySarcopeniaProtective,
			wantResistanceEligible:  true,
			wantHypertrophyEligible: true,
			wantTypical:             true,
		},
		{
			name:                    "elder 70y normal moderate sarcopenia risk",
			dob:                     domain.SimDate{Year: 1956, Month: 7, Day: 1},
			gender:                  domain.GenderFemale,
			tier:                    domain.MuscleConditionNormal,
			wantStage:               domain.StageElder,
			wantGrowthPhase:         domain.GrowthPhaseElderSarcopeniaWindow,
			wantSarcopeniaRisk:      domain.SarcopeniaRiskModerate,
			wantHypertrophyBand:     domain.HypertrophySarcopeniaProtective,
			wantResistanceEligible:  true,
			wantHypertrophyEligible: true,
			wantTypical:             true,
		},
		{
			name:                    "elder 84y normal elevated sarcopenia risk",
			dob:                     domain.SimDate{Year: 1942, Month: 7, Day: 1},
			gender:                  domain.GenderFemale,
			tier:                    domain.MuscleConditionNormal,
			wantStage:               domain.StageElder,
			wantGrowthPhase:         domain.GrowthPhaseElderSarcopeniaWindow,
			wantSarcopeniaRisk:      domain.SarcopeniaRiskElevated,
			wantHypertrophyBand:     domain.HypertrophySarcopeniaProtective,
			wantResistanceEligible:  true,
			wantHypertrophyEligible: true,
			wantTypical:             true,
		},
		{
			name:                    "elder 74y sporty low sarcopenia risk buffered",
			dob:                     domain.SimDate{Year: 1952, Month: 7, Day: 1},
			gender:                  domain.GenderMale,
			tier:                    domain.MuscleConditionSporty,
			wantStage:               domain.StageElder,
			wantGrowthPhase:         domain.GrowthPhaseElderSarcopeniaWindow,
			wantSarcopeniaRisk:      domain.SarcopeniaRiskLow,
			wantHypertrophyBand:     domain.HypertrophySarcopeniaProtective,
			wantResistanceEligible:  true,
			wantHypertrophyEligible: true,
			wantTypical:             true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			res, err := domain.CalculateMuscleCondition(domain.MuscleConditionInput{
				SimTime:        simTime,
				DateOfBirth:    &tc.dob,
				Gender:         tc.gender,
				LifecycleState: domain.LifecycleAlive,
				HealthProfile:  &domain.HealthProfileInput{MuscleCondition: tc.tier},
			})
			if err != nil {
				t.Fatalf("CalculateMuscleCondition() error: %v", err)
			}
			if res.DevelopmentalStage != tc.wantStage {
				t.Errorf("DevelopmentalStage = %q, want %q", res.DevelopmentalStage, tc.wantStage)
			}
			dc := res.DevelopmentalContext
			if dc == nil {
				t.Fatalf("DevelopmentalContext is nil")
			}
			if dc.GrowthPhase != tc.wantGrowthPhase {
				t.Errorf("GrowthPhase = %q, want %q", dc.GrowthPhase, tc.wantGrowthPhase)
			}
			if dc.SarcopeniaRiskBand != tc.wantSarcopeniaRisk {
				t.Errorf("SarcopeniaRiskBand = %q, want %q", dc.SarcopeniaRiskBand, tc.wantSarcopeniaRisk)
			}
			if dc.HypertrophyPotentialBand != tc.wantHypertrophyBand {
				t.Errorf("HypertrophyPotentialBand = %q, want %q", dc.HypertrophyPotentialBand, tc.wantHypertrophyBand)
			}
			if dc.ResistanceTrainingEligible != tc.wantResistanceEligible {
				t.Errorf("ResistanceTrainingEligible = %v, want %v", dc.ResistanceTrainingEligible, tc.wantResistanceEligible)
			}
			if dc.HypertrophyEligible != tc.wantHypertrophyEligible {
				t.Errorf("HypertrophyEligible = %v, want %v", dc.HypertrophyEligible, tc.wantHypertrophyEligible)
			}
			if dc.TierPhysiologicallyTypical != tc.wantTypical {
				t.Errorf("TierPhysiologicallyTypical = %v, want %v", dc.TierPhysiologicallyTypical, tc.wantTypical)
			}
			if dc.SarcopeniaAttenuationFactor <= 0 || dc.SarcopeniaAttenuationFactor > 1.0 {
				t.Errorf("SarcopeniaAttenuationFactor = %.2f, want in (0, 1.0]", dc.SarcopeniaAttenuationFactor)
			}
			if strings.TrimSpace(dc.DevelopmentalAnnotation) == "" || strings.TrimSpace(dc.SexDifferentiationNote) == "" {
				t.Errorf("expected non-empty developmental and sex differentiation annotations")
			}
		})
	}
}

func TestCalculateMuscleConditionInferenceTrainingAndFallback(t *testing.T) {
	t.Parallel()

	simTime := time.Date(2026, time.September, 1, 0, 0, 0, 0, time.UTC)
	adultDOB := domain.SimDate{Year: 1998, Month: 9, Day: 1}
	childDOB := domain.SimDate{Year: 2018, Month: 9, Day: 1}

	t.Run("missing health profile falls back cleanly to age-stage NORMAL baseline", func(t *testing.T) {
		t.Parallel()

		res, err := domain.CalculateMuscleCondition(domain.MuscleConditionInput{
			SimTime:        simTime,
			DateOfBirth:    &adultDOB,
			Gender:         domain.GenderFemale,
			LifecycleState: domain.LifecycleAlive,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.MuscleCondition != domain.MuscleConditionNormal ||
			res.MuscleConditionSource != domain.MuscleConditionSourceMissingProfileBaseline ||
			!res.ProfileMissing {
			t.Fatalf("got (%q, %q, missing=%v), want (NORMAL, MISSING_PROFILE_BASELINE, true)",
				res.MuscleCondition, res.MuscleConditionSource, res.ProfileMissing)
		}
	})

	t.Run("future-dated health profile is masked for temporal isolation", func(t *testing.T) {
		t.Parallel()

		res, err := domain.CalculateMuscleCondition(domain.MuscleConditionInput{
			SimTime:        simTime,
			DateOfBirth:    &adultDOB,
			Gender:         domain.GenderMale,
			LifecycleState: domain.LifecycleAlive,
			HealthProfile: &domain.HealthProfileInput{
				MuscleCondition: domain.MuscleConditionBodyBuilder,
				UpdatedAtSim:    new(simTime.Add(48 * time.Hour)),
			},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.MuscleCondition != domain.MuscleConditionNormal || !res.ProfileMissing {
			t.Fatalf("expected future-dated health profile masked to NORMAL baseline, got (%q, missing=%v)",
				res.MuscleCondition, res.ProfileMissing)
		}
	})

	t.Run("physiological biomarker inference resolves WEAK, SPORTY, and BODY_BUILDER", func(t *testing.T) {
		t.Parallel()

		weakRes, err := domain.CalculateMuscleCondition(domain.MuscleConditionInput{
			SimTime:        simTime,
			DateOfBirth:    &adultDOB,
			Gender:         domain.GenderFemale,
			LifecycleState: domain.LifecycleAlive,
			Anthropometrics: &domain.AnthropometricsInput{
				HeightCM: new(168.0),
				WeightKG: new(47.0),
			},
			HealthProfile: &domain.HealthProfileInput{
				HeartHealth:          domain.HeartHealthIll,
				WakingHeartRateBPM:   new(96.0),
				RespiratoryHealth:    domain.RespiratoryBelowAverage,
				MetabolicHealth:      domain.MetabolicImpaired,
				SleepRecoveryQuality: domain.SleepRecoveryPoor,
				StressLevel:          domain.StressLevelHigh,
			},
		})
		if err != nil {
			t.Fatalf("weak inference error: %v", err)
		}
		if weakRes.MuscleCondition != domain.MuscleConditionWeak || weakRes.MuscleConditionSource != domain.MuscleConditionSourcePhysiologicalInference {
			t.Fatalf("weak inference = (%q, %q), want (WEAK, PHYSIOLOGICAL_INFERENCE)", weakRes.MuscleCondition, weakRes.MuscleConditionSource)
		}

		sportyRes, err := domain.CalculateMuscleCondition(domain.MuscleConditionInput{
			SimTime:        simTime,
			DateOfBirth:    &adultDOB,
			Gender:         domain.GenderMale,
			LifecycleState: domain.LifecycleAlive,
			HealthProfile: &domain.HealthProfileInput{
				HeartHealth:          domain.HeartHealthHealthySporty,
				WakingHeartRateBPM:   new(52.0),
				RespiratoryHealth:    domain.RespiratoryAthletic,
				VO2MaxMLKGMin:        new(54.0),
				MetabolicHealth:      domain.MetabolicOptimal,
				SleepRecoveryQuality: domain.SleepRecoveryOptimal,
			},
		})
		if err != nil {
			t.Fatalf("sporty inference error: %v", err)
		}
		if sportyRes.MuscleCondition != domain.MuscleConditionSporty || sportyRes.MuscleConditionSource != domain.MuscleConditionSourcePhysiologicalInference {
			t.Fatalf("sporty inference = (%q, %q), want (SPORTY, PHYSIOLOGICAL_INFERENCE)", sportyRes.MuscleCondition, sportyRes.MuscleConditionSource)
		}

		bbRes, err := domain.CalculateMuscleCondition(domain.MuscleConditionInput{
			SimTime:        simTime,
			DateOfBirth:    &adultDOB,
			Gender:         domain.GenderMale,
			LifecycleState: domain.LifecycleAlive,
			Anthropometrics: &domain.AnthropometricsInput{
				HeightCM: new(180.0),
				WeightKG: new(94.0),
			},
			HealthProfile: &domain.HealthProfileInput{
				HeartHealth:          domain.HeartHealthHealthySporty,
				RespiratoryHealth:    domain.RespiratoryNormal,
				MetabolicHealth:      domain.MetabolicOptimal,
				SleepRecoveryQuality: domain.SleepRecoveryOptimal,
			},
			TrainingState: &domain.RolePlayTrainingInput{
				StrengthTrainingLevel:  domain.StrengthTrainingHeavyHypertrophy,
				ActivityStatus:         domain.TrainingStatusActive,
				WeeklyStrengthMinutes:  new(300),
				TrainingConsistencyPct: new(90.0),
				SustainedWeeks:         new(20),
			},
		})
		if err != nil {
			t.Fatalf("body builder inference error: %v", err)
		}
		if bbRes.MuscleCondition != domain.MuscleConditionBodyBuilder || bbRes.MuscleConditionSource != domain.MuscleConditionSourcePhysiologicalInference {
			t.Fatalf("body builder inference = (%q, %q), want (BODY_BUILDER, PHYSIOLOGICAL_INFERENCE)", bbRes.MuscleCondition, bbRes.MuscleConditionSource)
		}
	})

	t.Run("training-inferred adult BODY_BUILDER vs child prepubertal hypertrophy cap", func(t *testing.T) {
		t.Parallel()

		training := &domain.RolePlayTrainingInput{
			StrengthTrainingLevel:  domain.StrengthTrainingHeavyHypertrophy,
			ActivityStatus:         domain.TrainingStatusActive,
			WeeklyStrengthMinutes:  new(300),
			TrainingConsistencyPct: new(88.0),
			SustainedWeeks:         new(16),
		}

		adultRes, err := domain.CalculateMuscleCondition(domain.MuscleConditionInput{
			SimTime:        simTime,
			DateOfBirth:    &adultDOB,
			Gender:         domain.GenderMale,
			LifecycleState: domain.LifecycleAlive,
			TrainingState:  training,
		})
		if err != nil {
			t.Fatalf("adult training inference error: %v", err)
		}
		if adultRes.MuscleCondition != domain.MuscleConditionBodyBuilder || adultRes.MuscleConditionSource != domain.MuscleConditionSourceTrainingInferred {
			t.Fatalf("adult training inference = (%q, %q), want (BODY_BUILDER, TRAINING_INFERRED)",
				adultRes.MuscleCondition, adultRes.MuscleConditionSource)
		}

		childRes, err := domain.CalculateMuscleCondition(domain.MuscleConditionInput{
			SimTime:        simTime,
			DateOfBirth:    &childDOB,
			Gender:         domain.GenderMale,
			LifecycleState: domain.LifecycleAlive,
			TrainingState:  training,
		})
		if err != nil {
			t.Fatalf("child training inference error: %v", err)
		}
		if childRes.MuscleCondition != domain.MuscleConditionSporty {
			t.Errorf("child training tier = %q, want SPORTY (capped below BODY_BUILDER)", childRes.MuscleCondition)
		}
		if childRes.TrainingAdaptation.TrainingTrend != domain.TrainingTrendStageConstrained {
			t.Errorf("child training trend = %q, want STAGE_CONSTRAINED", childRes.TrainingAdaptation.TrainingTrend)
		}
	})

	t.Run("live training trends cover INACTIVE, DEVELOPMENTAL_BASELINE, IMPROVING, MAINTAINING, and DECONDITIONING", func(t *testing.T) {
		t.Parallel()

		newbornDOB := domain.SimDate{Year: 2026, Month: 8, Day: 25}
		trendCases := []struct {
			name          string
			dob           domain.SimDate
			profile       *domain.HealthProfileInput
			training      *domain.RolePlayTrainingInput
			wantTier      domain.MuscleCondition
			wantTrend     domain.TrainingTrend
			wantNextTier  domain.MuscleCondition
			wantLockState domain.MuscleConditionLockState
		}{
			{
				name:          "newborn developmental baseline",
				dob:           newbornDOB,
				profile:       &domain.HealthProfileInput{MuscleCondition: domain.MuscleConditionNormal},
				wantTier:      domain.MuscleConditionNormal,
				wantTrend:     domain.TrainingTrendDevelopmentalBaseline,
				wantLockState: domain.LockStateLivePrimaryMutable,
			},
			{
				name:          "adult inactive without training",
				dob:           adultDOB,
				profile:       &domain.HealthProfileInput{MuscleCondition: domain.MuscleConditionNormal},
				wantTier:      domain.MuscleConditionNormal,
				wantTrend:     domain.TrainingTrendInactive,
				wantLockState: domain.LockStateLivePrimaryMutable,
			},
			{
				name:    "adult improving normal to sporty",
				dob:     adultDOB,
				profile: &domain.HealthProfileInput{MuscleCondition: domain.MuscleConditionNormal},
				training: &domain.RolePlayTrainingInput{
					StrengthTrainingLevel: domain.StrengthTrainingModerate,
					ActivityStatus:        domain.TrainingStatusActive,
				},
				wantTier:      domain.MuscleConditionNormal,
				wantTrend:     domain.TrainingTrendImproving,
				wantNextTier:  domain.MuscleConditionSporty,
				wantLockState: domain.LockStateLivePrimaryMutable,
			},
			{
				name:    "adult light maintenance preserves sporty tier",
				dob:     adultDOB,
				profile: &domain.HealthProfileInput{MuscleCondition: domain.MuscleConditionSporty},
				training: &domain.RolePlayTrainingInput{
					StrengthTrainingLevel: domain.StrengthTrainingLight,
					ActivityStatus:        domain.TrainingStatusMaintaining,
				},
				wantTier:      domain.MuscleConditionSporty,
				wantTrend:     domain.TrainingTrendMaintaining,
				wantLockState: domain.LockStateLivePrimaryMutable,
			},
			{
				name:    "adult paused sedentary deconditions sporty to normal",
				dob:     adultDOB,
				profile: &domain.HealthProfileInput{MuscleCondition: domain.MuscleConditionSporty},
				training: &domain.RolePlayTrainingInput{
					StrengthTrainingLevel: domain.StrengthTrainingSedentary,
					ActivityStatus:        domain.TrainingStatusPaused,
				},
				wantTier:      domain.MuscleConditionSporty,
				wantTrend:     domain.TrainingTrendDeconditioning,
				wantNextTier:  domain.MuscleConditionNormal,
				wantLockState: domain.LockStateLivePrimaryMutable,
			},
			{
				name: "training-inferred deconditioning resolves WEAK",
				dob:  adultDOB,
				training: &domain.RolePlayTrainingInput{
					StrengthTrainingLevel: domain.StrengthTrainingLight,
					ActivityStatus:        domain.TrainingStatusDeconditioning,
				},
				wantTier:      domain.MuscleConditionWeak,
				wantTrend:     domain.TrainingTrendMaintaining,
				wantLockState: domain.LockStateLivePrimaryMutable,
			},
		}

		for _, tc := range trendCases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				res, err := domain.CalculateMuscleCondition(domain.MuscleConditionInput{
					SimTime:        simTime,
					DateOfBirth:    &tc.dob,
					Gender:         domain.GenderFemale,
					LifecycleState: domain.LifecycleAlive,
					HealthProfile:  tc.profile,
					TrainingState:  tc.training,
				})
				if err != nil {
					t.Fatalf("%s unexpected error: %v", tc.name, err)
				}
				if res.MuscleCondition != tc.wantTier {
					t.Errorf("MuscleCondition = %q, want %q", res.MuscleCondition, tc.wantTier)
				}
				if res.LockState != tc.wantLockState {
					t.Errorf("LockState = %q, want %q", res.LockState, tc.wantLockState)
				}
				if res.TrainingAdaptation == nil {
					t.Fatalf("TrainingAdaptation is nil")
				}
				if res.TrainingAdaptation.TrainingTrend != tc.wantTrend {
					t.Errorf("TrainingTrend = %q, want %q", res.TrainingAdaptation.TrainingTrend, tc.wantTrend)
				}
				if res.TrainingAdaptation.NextTargetTier != tc.wantNextTier {
					t.Errorf("NextTargetTier = %q, want %q", res.TrainingAdaptation.NextTargetTier, tc.wantNextTier)
				}
			})
		}
	})
}

func TestCalculateMuscleConditionReplayImmutableRealisticFogAndDeceasedCapping(t *testing.T) {
	t.Parallel()

	dob := domain.SimDate{Year: 1995, Month: 3, Day: 10}
	simTime := time.Date(2026, time.June, 15, 0, 0, 0, 0, time.UTC)

	t.Run("unconfirmed reappearance pregnancy is concealed under REALISTIC_FOG for non-GM view", func(t *testing.T) {
		t.Parallel()

		res, err := domain.CalculateMuscleCondition(domain.MuscleConditionInput{
			SimTime:                       simTime,
			DateOfBirth:                   &dob,
			Gender:                        domain.GenderFemale,
			LifecycleState:                domain.LifecycleAlive,
			DiscoveryMode:                 domain.DiscoveryModeRealisticFog,
			SimulationMode:                domain.SimulationModeReplayImmutable,
			IsImmutableReplay:             true,
			ActiveReappearancePregnancyID: "01950000-0000-7000-8000-000000000001",
			ActivePregnancy: &domain.PregnancyContext{
				StartedAtSim:            simTime.Add(-20 * 24 * time.Hour),
				Outcome:                 domain.PregnancyOutcomeOngoing,
				IsClinicallyRecognized:  false,
				IsReappearancePregnancy: true,
			},
			HealthProfile: &domain.HealthProfileInput{MuscleCondition: domain.MuscleConditionSporty},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !res.FogFiltered {
			t.Errorf("FogFiltered = false, want true")
		}
		if res.GestationalMusculoskeletalLoadActive || res.ReappearancePregnancyWriteWindowOpen {
			t.Errorf("unconfirmed pregnancy leaked: gest=%v reappWindow=%v",
				res.GestationalMusculoskeletalLoadActive, res.ReappearancePregnancyWriteWindowOpen)
		}
		if res.LockState != domain.LockStateReplayImmutableSealed {
			t.Errorf("LockState = %q, want REPLAY_IMMUTABLE_SEALED", res.LockState)
		}
	})

	t.Run("GM supervisory view reveals reappearance pregnancy window while keeping manual training sealed", func(t *testing.T) {
		t.Parallel()

		res, err := domain.CalculateMuscleCondition(domain.MuscleConditionInput{
			SimTime:                       simTime,
			DateOfBirth:                   &dob,
			Gender:                        domain.GenderFemale,
			LifecycleState:                domain.LifecycleAlive,
			DiscoveryMode:                 domain.DiscoveryModeRealisticFog,
			SimulationMode:                domain.SimulationModeReplayImmutable,
			IsImmutableReplay:             true,
			IsGMSupervisoryView:           true,
			ActiveReappearancePregnancyID: "01950000-0000-7000-8000-000000000001",
			ActivePregnancy: &domain.PregnancyContext{
				StartedAtSim:            simTime.Add(-20 * 24 * time.Hour),
				Outcome:                 domain.PregnancyOutcomeOngoing,
				IsClinicallyRecognized:  false,
				IsReappearancePregnancy: true,
			},
			HealthProfile: &domain.HealthProfileInput{MuscleCondition: domain.MuscleConditionSporty},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.FogFiltered {
			t.Errorf("FogFiltered = true, want false for GM supervisory view")
		}
		if !res.GestationalMusculoskeletalLoadActive || !res.ReappearancePregnancyWriteWindowOpen {
			t.Errorf("expected GM supervisory visibility: gest=%v reapp=%v",
				res.GestationalMusculoskeletalLoadActive, res.ReappearancePregnancyWriteWindowOpen)
		}
		if res.LockState != domain.LockStateReplayImmutablePregnancyMutable || res.RPTrainingMutable {
			t.Errorf("LockState/RPTrainingMutable = (%q, %v), want REPLAY_IMMUTABLE_PREGNANCY_MUTABLE/false",
				res.LockState, res.RPTrainingMutable)
		}
	})

	t.Run("post-birth deceased caps age at date_of_death and seals state", func(t *testing.T) {
		t.Parallel()

		elderDOB := domain.SimDate{Year: 1940, Month: 1, Day: 1}
		dod := domain.SimDate{Year: 2015, Month: 1, Day: 1}
		res, err := domain.CalculateMuscleCondition(domain.MuscleConditionInput{
			SimTime:        time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC),
			DateOfBirth:    &elderDOB,
			DateOfDeath:    &dod,
			Gender:         domain.GenderMale,
			LifecycleState: domain.LifecycleDeceased,
			HealthProfile:  &domain.HealthProfileInput{MuscleCondition: domain.MuscleConditionWeak},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !res.IsDeceased || !res.MuscleConditionCappedAtDeath || res.AgeYearsDecimal != 75.0 {
			t.Fatalf("expected deceased capped at 75.0y, got deceased=%v capped=%v age=%.2f",
				res.IsDeceased, res.MuscleConditionCappedAtDeath, res.AgeYearsDecimal)
		}
		if res.LockState != domain.LockStateDeceasedSealed || res.TrainingAdaptation.TrainingTrend != domain.TrainingTrendHistoricalSealed {
			t.Errorf("expected DECEASED_SEALED and HISTORICAL_SEALED, got (%q, %q)", res.LockState, res.TrainingAdaptation.TrainingTrend)
		}
	})
}

func TestCalculateMuscleConditionValidationAndConcurrentDeterminism(t *testing.T) {
	t.Parallel()

	dob := domain.SimDate{Year: 1995, Month: 6, Day: 15}
	simTime := time.Date(2026, time.June, 15, 0, 0, 0, 0, time.UTC)

	invalidCases := []struct {
		name  string
		input domain.MuscleConditionInput
	}{
		{
			name: "zero sim_time",
			input: domain.MuscleConditionInput{
				DateOfBirth: &dob, Gender: domain.GenderFemale, LifecycleState: domain.LifecycleAlive,
			},
		},
		{
			name: "unsupported gender",
			input: domain.MuscleConditionInput{
				SimTime: simTime, DateOfBirth: &dob, Gender: "UNKNOWN", LifecycleState: domain.LifecycleAlive,
			},
		},
		{
			name: "date_of_death before date_of_birth",
			input: domain.MuscleConditionInput{
				SimTime: simTime, DateOfBirth: &dob, DateOfDeath: new(domain.SimDate{Year: 1990, Month: 1, Day: 1}),
				Gender: domain.GenderMale, LifecycleState: domain.LifecycleDeceased,
			},
		},
		{
			name: "invalid anthropometric height",
			input: domain.MuscleConditionInput{
				SimTime: simTime, DateOfBirth: &dob, Gender: domain.GenderMale, LifecycleState: domain.LifecycleAlive,
				Anthropometrics: &domain.AnthropometricsInput{HeightCM: new(5.0)},
			},
		},
		{
			name: "systolic not greater than diastolic",
			input: domain.MuscleConditionInput{
				SimTime: simTime, DateOfBirth: &dob, Gender: domain.GenderMale, LifecycleState: domain.LifecycleAlive,
				HealthProfile: &domain.HealthProfileInput{
					BloodPressureSystolicMMHG:  new(int32(80)),
					BloodPressureDiastolicMMHG: new(int32(85)),
				},
			},
		},
		{
			name: "invalid training consistency NaN",
			input: domain.MuscleConditionInput{
				SimTime: simTime, DateOfBirth: &dob, Gender: domain.GenderFemale, LifecycleState: domain.LifecycleAlive,
				TrainingState: &domain.RolePlayTrainingInput{TrainingConsistencyPct: new(math.NaN())},
			},
		},
		{
			name: "disagreeing attr-biological-age stage",
			input: domain.MuscleConditionInput{
				SimTime: simTime, DateOfBirth: &dob, Gender: domain.GenderFemale, LifecycleState: domain.LifecycleAlive,
				BiologicalAge: &domain.BiologicalAgeDependency{DevelopmentalStage: domain.StageChild},
			},
		},
		{
			name: "disagreeing attr-biological-age decimal age",
			input: domain.MuscleConditionInput{
				SimTime: simTime, DateOfBirth: &dob, Gender: domain.GenderFemale, LifecycleState: domain.LifecycleAlive,
				BiologicalAge: &domain.BiologicalAgeDependency{AgeYearsDecimal: new(45.0)},
			},
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if _, err := domain.CalculateMuscleCondition(tc.input); !errors.Is(err, domain.ErrInvalidArgument) {
				t.Fatalf("CalculateMuscleCondition(%s) err = %v, want ErrInvalidArgument", tc.name, err)
			}
		})
	}

	// Concurrent determinism check under -race.
	in := domain.MuscleConditionInput{
		SimTime:        simTime,
		DateOfBirth:    &dob,
		Gender:         domain.GenderMale,
		LifecycleState: domain.LifecycleAlive,
		BiologicalAge: &domain.BiologicalAgeDependency{
			DevelopmentalStage: domain.StageAdult,
			AgeYearsDecimal:    new(31.0),
			IsBorn:             new(true),
			IsDeceased:         new(false),
			IsPrenatalLoss:     new(false),
		},
		HealthProfile: &domain.HealthProfileInput{MuscleCondition: domain.MuscleConditionBodyBuilder},
	}
	want, err := domain.CalculateMuscleCondition(in)
	if err != nil {
		t.Fatalf("baseline CalculateMuscleCondition error: %v", err)
	}

	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			got, callErr := domain.CalculateMuscleCondition(in)
			if callErr != nil {
				t.Errorf("concurrent CalculateMuscleCondition error: %v", callErr)
				return
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("non-deterministic output detected")
			}
		})
	}
	wg.Wait()
}
