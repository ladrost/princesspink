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

	"github.com/ladrost/princesspink/services/attr-heart-health/internal/domain"
)

func TestCalculateHeartHealthPreBirthAndPrenatalLossHandling(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		input           domain.HeartHealthInput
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
			input: domain.HeartHealthInput{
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
			input: domain.HeartHealthInput{
				SimTime:        time.Date(2025, time.March, 10, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: new(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)),
				HealthProfile:  &domain.HealthProfileInput{HeartHealth: domain.HeartHealthHealthySporty},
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
			input: domain.HeartHealthInput{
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
			input: domain.HeartHealthInput{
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
			input: domain.HeartHealthInput{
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

			res, err := domain.CalculateHeartHealth(tc.input)
			if err != nil {
				t.Fatalf("CalculateHeartHealth error: %v", err)
			}
			if res.Applicable {
				t.Fatalf("Applicable = true, want false")
			}
			if res.FormattedValue != "N/A" {
				t.Errorf("FormattedValue = %q, want N/A", res.FormattedValue)
			}
			if res.HeartHealth != "" || res.HeartHealthSource != domain.HeartHealthSourceNone {
				t.Errorf("HeartHealth=%q source=%q, want empty/NONE", res.HeartHealth, res.HeartHealthSource)
			}
			if res.WakingHeartRateGuidance != nil || res.BloodPressureGuidance != nil || res.HealthVitalityGuidance != nil {
				t.Errorf("expected nil downstream guidance for non-applicable prenatal character")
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
			if res.LockState != domain.LockStateNotApplicable {
				t.Errorf("LockState = %q, want %q", res.LockState, domain.LockStateNotApplicable)
			}
			if res.IsDeceased != tc.wantDeceased || res.IsPrenatalLoss != tc.wantLoss {
				t.Errorf("deceased/loss = (%v,%v), want (%v,%v)", res.IsDeceased, res.IsPrenatalLoss, tc.wantDeceased, tc.wantLoss)
			}
		})
	}
}

func TestCalculateHeartHealthAllFourCanonicalTiersAndGuidance(t *testing.T) {
	t.Parallel()

	dob := domain.SimDate{Year: 1995, Month: 6, Day: 15}
	simTime := time.Date(2025, time.June, 15, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		tier             domain.HeartHealth
		wantLabel        string
		wantRank         int32
		wantHRMin        int32
		wantHRMax        int32
		wantBPBand       domain.BloodPressureBand
		wantContra       bool
		wantDesireMult   float64
		wantVitalityBand string
	}{
		{
			tier:             domain.HeartHealthIll,
			wantLabel:        "Ill",
			wantRank:         1,
			wantHRMin:        91,
			wantHRMax:        115,
			wantBPBand:       domain.BloodPressureBandHigh,
			wantContra:       true,
			wantDesireMult:   0.55,
			wantVitalityBand: "IMPAIRED",
		},
		{
			tier:             domain.HeartHealthHealthyNotSporty,
			wantLabel:        "Healthy (Not Sporty)",
			wantRank:         2,
			wantHRMin:        75,
			wantHRMax:        90,
			wantBPBand:       domain.BloodPressureBandElevated,
			wantContra:       false,
			wantDesireMult:   0.92,
			wantVitalityBand: "BELOW_AVERAGE",
		},
		{
			tier:             domain.HeartHealthHealthyNormal,
			wantLabel:        "Healthy (Normal)",
			wantRank:         3,
			wantHRMin:        60,
			wantHRMax:        74,
			wantBPBand:       domain.BloodPressureBandNormal,
			wantContra:       false,
			wantDesireMult:   1.00,
			wantVitalityBand: "NORMAL",
		},
		{
			tier:             domain.HeartHealthHealthySporty,
			wantLabel:        "Healthy (Sporty)",
			wantRank:         4,
			wantHRMin:        45,
			wantHRMax:        59,
			wantBPBand:       domain.BloodPressureBandNormal,
			wantContra:       false,
			wantDesireMult:   1.15,
			wantVitalityBand: "ATHLETIC_OPTIMAL",
		},
	}

	var prevVitalityScore float64
	for _, tc := range tests {
		res, err := domain.CalculateHeartHealth(domain.HeartHealthInput{
			SimTime:        simTime,
			DateOfBirth:    &dob,
			Gender:         domain.GenderFemale,
			LifecycleState: domain.LifecycleAlive,
			HealthProfile: &domain.HealthProfileInput{
				HeartHealth: tc.tier,
			},
			IsNonOBloodGroup: true,
		})
		if err != nil {
			t.Fatalf("CalculateHeartHealth(%s) error: %v", tc.tier, err)
		}
		if !res.Applicable || res.HeartHealth != tc.tier {
			t.Fatalf("tier=%s: applicable=%v got=%q", tc.tier, res.Applicable, res.HeartHealth)
		}
		if res.FormattedValue != tc.wantLabel || res.HeartHealthLabel != tc.wantLabel {
			t.Errorf("tier=%s: label=%q/%q, want %q", tc.tier, res.FormattedValue, res.HeartHealthLabel, tc.wantLabel)
		}
		if res.HeartHealthTierRank != tc.wantRank {
			t.Errorf("tier=%s: rank=%d, want %d", tc.tier, res.HeartHealthTierRank, tc.wantRank)
		}
		if res.HeartHealthSource != domain.HeartHealthSourceCanonicalProfile {
			t.Errorf("tier=%s: source=%q, want CANONICAL_PROFILE", tc.tier, res.HeartHealthSource)
		}
		if res.CardiovascularContraindicationCue != tc.wantContra {
			t.Errorf("tier=%s: contraindication=%v, want %v", tc.tier, res.CardiovascularContraindicationCue, tc.wantContra)
		}
		if res.TrainingAdaptation.TrainingTrend != domain.TrainingTrendInactive {
			t.Errorf("tier=%s: TrainingTrend = %q, want %q", tc.tier, res.TrainingAdaptation.TrainingTrend, domain.TrainingTrendInactive)
		}
		if res.WakingHeartRateGuidance == nil || res.BloodPressureGuidance == nil || res.HealthVitalityGuidance == nil {
			t.Fatalf("tier=%s: expected all three downstream guidance blocks populated", tc.tier)
		}

		hr := res.WakingHeartRateGuidance
		if hr.TargetCalculator != "attr-waking-heart-rate" || hr.ExpectedMinBPM != tc.wantHRMin || hr.ExpectedMaxBPM != tc.wantHRMax {
			t.Errorf("tier=%s: waking HR guidance = %+v, want [%d..%d]", tc.tier, hr, tc.wantHRMin, tc.wantHRMax)
		}
		if hr.BaselineInstabilityFlag != (tc.tier == domain.HeartHealthIll) {
			t.Errorf("tier=%s: instability=%v", tc.tier, hr.BaselineInstabilityFlag)
		}
		if strings.TrimSpace(hr.Narrative) == "" {
			t.Errorf("tier=%s: empty waking HR narrative", tc.tier)
		}

		bp := res.BloodPressureGuidance
		if bp.TargetCalculator != "attr-blood-pressure" || bp.ExpectedBand != tc.wantBPBand || bp.CardiovascularContraindication != tc.wantContra {
			t.Errorf("tier=%s: BP guidance = %+v, want band=%s contra=%v", tc.tier, bp, tc.wantBPBand, tc.wantContra)
		}
		if !bp.NonOVascularBaselineNote || !strings.Contains(bp.Narrative, "Non-O blood group") {
			t.Errorf("tier=%s: expected non-O blood group note in BP guidance", tc.tier)
		}

		vit := res.HealthVitalityGuidance
		if vit.TargetCalculator != "attr-health-vitality" || vit.VitalityBand != tc.wantVitalityBand {
			t.Errorf("tier=%s: vitality guidance = %+v, want band=%s", tc.tier, vit, tc.wantVitalityBand)
		}
		if vit.DesireRecoveryMultiplierCue != tc.wantDesireMult {
			t.Errorf("tier=%s: desire multiplier = %v, want %v", tc.tier, vit.DesireRecoveryMultiplierCue, tc.wantDesireMult)
		}
		if vit.RecommendedAxisWeight != domain.RecommendedCardiovascularVitalityWeight {
			t.Errorf("tier=%s: axis weight = %v, want %v", tc.tier, vit.RecommendedAxisWeight, domain.RecommendedCardiovascularVitalityWeight)
		}
		if vit.CardiovascularVitalityScore <= prevVitalityScore {
			t.Errorf("tier=%s: vitality score %v did not strictly increase over previous tier %v",
				tc.tier, vit.CardiovascularVitalityScore, prevVitalityScore)
		}
		prevVitalityScore = vit.CardiovascularVitalityScore
	}
}

func TestCalculateHeartHealthAcrossDevelopmentalStages(t *testing.T) {
	t.Parallel()

	simTime := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name              string
		dob               domain.SimDate
		tier              domain.HeartHealth
		wantStage         domain.DevelopmentalStage
		wantHRMin         int32
		wantHRMax         int32
		wantTrainEligible bool
	}{
		{
			name:              "newborn normal",
			dob:               domain.SimDate{Year: 2026, Month: 6, Day: 20},
			tier:              domain.HeartHealthHealthyNormal,
			wantStage:         domain.StageNewborn,
			wantHRMin:         110,
			wantHRMax:         140,
			wantTrainEligible: false,
		},
		{
			name:              "infant ill",
			dob:               domain.SimDate{Year: 2025, Month: 12, Day: 1},
			tier:              domain.HeartHealthIll,
			wantStage:         domain.StageInfant,
			wantHRMin:         141,
			wantHRMax:         170,
			wantTrainEligible: false,
		},
		{
			name:              "child sporty",
			dob:               domain.SimDate{Year: 2018, Month: 1, Day: 1},
			tier:              domain.HeartHealthHealthySporty,
			wantStage:         domain.StageChild,
			wantHRMin:         75,
			wantHRMax:         95,
			wantTrainEligible: true,
		},
		{
			name:              "adolescent normal",
			dob:               domain.SimDate{Year: 2011, Month: 1, Day: 1},
			tier:              domain.HeartHealthHealthyNormal,
			wantStage:         domain.StageAdolescent,
			wantHRMin:         65,
			wantHRMax:         80,
			wantTrainEligible: true,
		},
		{
			name:              "elder not sporty",
			dob:               domain.SimDate{Year: 1954, Month: 1, Day: 1},
			tier:              domain.HeartHealthHealthyNotSporty,
			wantStage:         domain.StageElder,
			wantHRMin:         78,
			wantHRMax:         92,
			wantTrainEligible: true,
		},
		{
			name:              "elder sporty",
			dob:               domain.SimDate{Year: 1956, Month: 1, Day: 1},
			tier:              domain.HeartHealthHealthySporty,
			wantStage:         domain.StageElder,
			wantHRMin:         50,
			wantHRMax:         64,
			wantTrainEligible: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			res, err := domain.CalculateHeartHealth(domain.HeartHealthInput{
				SimTime:        simTime,
				DateOfBirth:    &tc.dob,
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleAlive,
				HealthProfile:  &domain.HealthProfileInput{HeartHealth: tc.tier},
			})
			if err != nil {
				t.Fatalf("CalculateHeartHealth error: %v", err)
			}
			if res.DevelopmentalStage != tc.wantStage {
				t.Errorf("stage = %q, want %q", res.DevelopmentalStage, tc.wantStage)
			}
			if res.WakingHeartRateGuidance.ExpectedMinBPM != tc.wantHRMin || res.WakingHeartRateGuidance.ExpectedMaxBPM != tc.wantHRMax {
				t.Errorf("waking HR band = [%d..%d], want [%d..%d]",
					res.WakingHeartRateGuidance.ExpectedMinBPM, res.WakingHeartRateGuidance.ExpectedMaxBPM,
					tc.wantHRMin, tc.wantHRMax)
			}
			if res.TrainingAdaptation.DevelopmentalTrainingEligible != tc.wantTrainEligible {
				t.Errorf("DevelopmentalTrainingEligible = %v, want %v",
					res.TrainingAdaptation.DevelopmentalTrainingEligible, tc.wantTrainEligible)
			}
			if !tc.wantTrainEligible && res.TrainingAdaptation.TrainingTrend != domain.TrainingTrendDevelopmentalBaseline {
				t.Errorf("infant/newborn TrainingTrend = %q, want %q",
					res.TrainingAdaptation.TrainingTrend, domain.TrainingTrendDevelopmentalBaseline)
			}
		})
	}
}

func TestCalculateHeartHealthMissingProfileAndInference(t *testing.T) {
	t.Parallel()

	dob := domain.SimDate{Year: 1998, Month: 4, Day: 10}
	simTime := time.Date(2026, time.April, 10, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name        string
		dob         domain.SimDate
		gender      domain.Gender
		health      *domain.HealthProfileInput
		training    *domain.RolePlayTrainingInput
		wantTier    domain.HeartHealth
		wantSource  domain.HeartHealthSource
		wantMissing bool
	}{
		{
			name:        "nil health profile defaults to age-stage HEALTHY_NORMAL baseline",
			dob:         dob,
			gender:      domain.GenderFemale,
			wantTier:    domain.HeartHealthHealthyNormal,
			wantSource:  domain.HeartHealthSourceMissingProfileBaseline,
			wantMissing: true,
		},
		{
			name:        "empty health profile with all fields unset defaults cleanly",
			dob:         dob,
			gender:      domain.GenderMale,
			health:      &domain.HealthProfileInput{},
			wantTier:    domain.HeartHealthHealthyNormal,
			wantSource:  domain.HeartHealthSourceMissingProfileBaseline,
			wantMissing: true,
		},
		{
			name:   "future-dated health profile is masked and falls back cleanly",
			dob:    dob,
			gender: domain.GenderFemale,
			health: &domain.HealthProfileInput{
				HeartHealth:  domain.HeartHealthIll,
				UpdatedAtSim: new(simTime.Add(24 * time.Hour)),
			},
			wantTier:    domain.HeartHealthHealthyNormal,
			wantSource:  domain.HeartHealthSourceMissingProfileBaseline,
			wantMissing: true,
		},
		{
			name:   "missing health profile with sustained endurance training infers HEALTHY_SPORTY",
			dob:    dob,
			gender: domain.GenderMale,
			training: &domain.RolePlayTrainingInput{
				CardioTrainingLevel:    domain.CardioTrainingEndurance,
				ActivityStatus:         domain.TrainingStatusActive,
				WeeklyCardioMinutes:    new(300),
				TrainingConsistencyPct: new(90.0),
				SustainedWeeks:         new(16),
			},
			wantTier:    domain.HeartHealthHealthySporty,
			wantSource:  domain.HeartHealthSourceTrainingInferred,
			wantMissing: true,
		},
		{
			name:   "missing health profile with sedentary training infers HEALTHY_NOT_SPORTY",
			dob:    dob,
			gender: domain.GenderFemale,
			training: &domain.RolePlayTrainingInput{
				CardioTrainingLevel: domain.CardioTrainingSedentary,
				ActivityStatus:      domain.TrainingStatusActive,
			},
			wantTier:    domain.HeartHealthHealthyNotSporty,
			wantSource:  domain.HeartHealthSourceTrainingInferred,
			wantMissing: true,
		},
		{
			name:   "biomarker inference classifies ILL on impaired respiratory health",
			dob:    dob,
			gender: domain.GenderMale,
			health: &domain.HealthProfileInput{
				RespiratoryHealth:  domain.RespiratoryImpaired,
				WakingHeartRateBPM: new(88.0),
			},
			wantTier:    domain.HeartHealthIll,
			wantSource:  domain.HeartHealthSourcePhysiologicalInference,
			wantMissing: false,
		},
		{
			name:   "biomarker inference classifies ILL on hypertensive blood pressure",
			dob:    dob,
			gender: domain.GenderFemale,
			health: &domain.HealthProfileInput{
				BloodPressureSystolicMMHG:  new(int32(152)),
				BloodPressureDiastolicMMHG: new(int32(96)),
			},
			wantTier:    domain.HeartHealthIll,
			wantSource:  domain.HeartHealthSourcePhysiologicalInference,
			wantMissing: false,
		},
		{
			name:   "biomarker inference classifies HEALTHY_NOT_SPORTY on sedentary high-normal vitals",
			dob:    dob,
			gender: domain.GenderMale,
			health: &domain.HealthProfileInput{
				WakingHeartRateBPM:   new(84.0),
				MuscleCondition:      domain.MuscleConditionWeak,
				SleepRecoveryQuality: domain.SleepRecoveryFair,
			},
			wantTier:    domain.HeartHealthHealthyNotSporty,
			wantSource:  domain.HeartHealthSourcePhysiologicalInference,
			wantMissing: false,
		},
		{
			name:   "biomarker inference classifies HEALTHY_SPORTY on athletic adult cardiopulmonary profile",
			dob:    dob,
			gender: domain.GenderFemale,
			health: &domain.HealthProfileInput{
				WakingHeartRateBPM:         new(51.0),
				BloodPressureSystolicMMHG:  new(int32(110)),
				BloodPressureDiastolicMMHG: new(int32(68)),
				RespiratoryHealth:          domain.RespiratoryAthletic,
				VO2MaxMLKGMin:              new(50.0),
				MuscleCondition:            domain.MuscleConditionSporty,
				MetabolicHealth:            domain.MetabolicOptimal,
				SleepRecoveryQuality:       domain.SleepRecoveryOptimal,
				StressLevel:                domain.StressLevelLow,
			},
			wantTier:    domain.HeartHealthHealthySporty,
			wantSource:  domain.HeartHealthSourcePhysiologicalInference,
			wantMissing: false,
		},
		{
			name:   "infant never infers HEALTHY_SPORTY when canonical heart_health is unspecified",
			dob:    domain.SimDate{Year: 2025, Month: 10, Day: 1},
			gender: domain.GenderFemale,
			health: &domain.HealthProfileInput{
				WakingHeartRateBPM: new(122.0),
				RespiratoryHealth:  domain.RespiratoryAthletic,
			},
			wantTier:    domain.HeartHealthHealthyNormal,
			wantSource:  domain.HeartHealthSourcePhysiologicalInference,
			wantMissing: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			res, err := domain.CalculateHeartHealth(domain.HeartHealthInput{
				SimTime:        simTime,
				DateOfBirth:    &tc.dob,
				Gender:         tc.gender,
				LifecycleState: domain.LifecycleAlive,
				HealthProfile:  tc.health,
				TrainingState:  tc.training,
			})
			if err != nil {
				t.Fatalf("CalculateHeartHealth error: %v", err)
			}
			if !res.Applicable {
				t.Fatal("Applicable = false, want true")
			}
			if res.HeartHealth != tc.wantTier {
				t.Errorf("HeartHealth = %q, want %q", res.HeartHealth, tc.wantTier)
			}
			if res.HeartHealthSource != tc.wantSource {
				t.Errorf("HeartHealthSource = %q, want %q", res.HeartHealthSource, tc.wantSource)
			}
			if res.ProfileMissing != tc.wantMissing {
				t.Errorf("ProfileMissing = %v, want %v", res.ProfileMissing, tc.wantMissing)
			}
		})
	}
}

func TestCalculateHeartHealthActiveRolePlayTrainingAndLocks(t *testing.T) {
	t.Parallel()

	dob := domain.SimDate{Year: 1996, Month: 3, Day: 20}
	simTime := time.Date(2026, time.March, 20, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name           string
		tier           domain.HeartHealth
		training       *domain.RolePlayTrainingInput
		simMode        domain.SimulationMode
		immutable      bool
		dod            *domain.SimDate
		wantTrend      domain.TrainingTrend
		wantTarget     domain.HeartHealth
		wantHRTrend    string
		wantLockState  domain.HeartHealthLockState
		wantMutable    bool
		wantActiveFlag bool
	}{
		{
			name: "HEALTHY_NORMAL with sustained endurance training improves toward HEALTHY_SPORTY",
			tier: domain.HeartHealthHealthyNormal,
			training: &domain.RolePlayTrainingInput{
				CardioTrainingLevel: domain.CardioTrainingEndurance,
				ActivityStatus:      domain.TrainingStatusActive,
				WeeklyCardioMinutes: new(280),
				SustainedWeeks:      new(10),
			},
			wantTrend:      domain.TrainingTrendImproving,
			wantTarget:     domain.HeartHealthHealthySporty,
			wantHRTrend:    "DECREASING",
			wantLockState:  domain.LockStateLivePrimaryMutable,
			wantMutable:    true,
			wantActiveFlag: true,
		},
		{
			name: "HEALTHY_NOT_SPORTY with moderate cardio improves toward HEALTHY_NORMAL",
			tier: domain.HeartHealthHealthyNotSporty,
			training: &domain.RolePlayTrainingInput{
				CardioTrainingLevel: domain.CardioTrainingModerate,
				WeeklyCardioMinutes: new(160),
			},
			wantTrend:      domain.TrainingTrendImproving,
			wantTarget:     domain.HeartHealthHealthyNormal,
			wantHRTrend:    "DECREASING",
			wantLockState:  domain.LockStateLivePrimaryMutable,
			wantMutable:    true,
			wantActiveFlag: true,
		},
		{
			name: "HEALTHY_SPORTY with sedentary routine deconditions toward HEALTHY_NORMAL",
			tier: domain.HeartHealthHealthySporty,
			training: &domain.RolePlayTrainingInput{
				CardioTrainingLevel: domain.CardioTrainingSedentary,
				ActivityStatus:      domain.TrainingStatusDeconditioning,
			},
			wantTrend:      domain.TrainingTrendDeconditioning,
			wantTarget:     domain.HeartHealthHealthyNormal,
			wantHRTrend:    "INCREASING",
			wantLockState:  domain.LockStateLivePrimaryMutable,
			wantMutable:    true,
			wantActiveFlag: false,
		},
		{
			name: "HEALTHY_SPORTY tapering maintains athletic baseline",
			tier: domain.HeartHealthHealthySporty,
			training: &domain.RolePlayTrainingInput{
				CardioTrainingLevel: domain.CardioTrainingEndurance,
				ActivityStatus:      domain.TrainingStatusTapering,
			},
			wantTrend:      domain.TrainingTrendMaintaining,
			wantTarget:     "",
			wantHRTrend:    "STABLE",
			wantLockState:  domain.LockStateLivePrimaryMutable,
			wantMutable:    true,
			wantActiveFlag: true,
		},
		{
			name: "HEALTHY_NORMAL short restorative rest maintains baseline",
			tier: domain.HeartHealthHealthyNormal,
			training: &domain.RolePlayTrainingInput{
				CardioTrainingLevel: domain.CardioTrainingModerate,
				ActivityStatus:      domain.TrainingStatusResting,
			},
			wantTrend:      domain.TrainingTrendMaintaining,
			wantTarget:     "",
			wantHRTrend:    "STABLE",
			wantLockState:  domain.LockStateLivePrimaryMutable,
			wantMutable:    true,
			wantActiveFlag: false,
		},
		{
			name: "HEALTHY_NORMAL paused training enters deconditioning toward HEALTHY_NOT_SPORTY",
			tier: domain.HeartHealthHealthyNormal,
			training: &domain.RolePlayTrainingInput{
				CardioTrainingLevel: domain.CardioTrainingModerate,
				ActivityStatus:      domain.TrainingStatusPaused,
			},
			wantTrend:      domain.TrainingTrendDeconditioning,
			wantTarget:     domain.HeartHealthHealthyNotSporty,
			wantHRTrend:    "INCREASING",
			wantLockState:  domain.LockStateLivePrimaryMutable,
			wantMutable:    true,
			wantActiveFlag: false,
		},
		{
			name: "ILL with intense cardio is clinically constrained",
			tier: domain.HeartHealthIll,
			training: &domain.RolePlayTrainingInput{
				CardioTrainingLevel: domain.CardioTrainingIntense,
				ActivityStatus:      domain.TrainingStatusActive,
			},
			wantTrend:      domain.TrainingTrendClinicallyConstrained,
			wantTarget:     "",
			wantHRTrend:    "CLINICALLY_MONITORED",
			wantLockState:  domain.LockStateLivePrimaryMutable,
			wantMutable:    true,
			wantActiveFlag: true,
		},
		{
			name: "ILL with light recovery training enters RECOVERING toward HEALTHY_NOT_SPORTY",
			tier: domain.HeartHealthIll,
			training: &domain.RolePlayTrainingInput{
				CardioTrainingLevel: domain.CardioTrainingLight,
				ActivityStatus:      domain.TrainingStatusActive,
			},
			wantTrend:      domain.TrainingTrendRecovering,
			wantTarget:     domain.HeartHealthHealthyNotSporty,
			wantHRTrend:    "CLINICALLY_MONITORED",
			wantLockState:  domain.LockStateLivePrimaryMutable,
			wantMutable:    true,
			wantActiveFlag: true,
		},
		{
			name: "REPLAY_IMMUTABLE seals live training",
			tier: domain.HeartHealthHealthyNormal,
			training: &domain.RolePlayTrainingInput{
				CardioTrainingLevel: domain.CardioTrainingEndurance,
				ActivityStatus:      domain.TrainingStatusActive,
			},
			simMode:        domain.SimulationModeReplayImmutable,
			immutable:      true,
			wantTrend:      domain.TrainingTrendHistoricalSealed,
			wantTarget:     "",
			wantHRTrend:    "HISTORICAL_SEALED",
			wantLockState:  domain.LockStateReplayImmutableSealed,
			wantMutable:    false,
			wantActiveFlag: false,
		},
		{
			name: "post-birth DECEASED caps age and seals state at date_of_death",
			tier: domain.HeartHealthHealthyNotSporty,
			dod:  new(domain.SimDate{Year: 2024, Month: 1, Day: 1}),
			training: &domain.RolePlayTrainingInput{
				CardioTrainingLevel: domain.CardioTrainingModerate,
				ActivityStatus:      domain.TrainingStatusActive,
			},
			wantTrend:      domain.TrainingTrendHistoricalSealed,
			wantTarget:     "",
			wantHRTrend:    "HISTORICAL_SEALED",
			wantLockState:  domain.LockStateDeceasedSealed,
			wantMutable:    false,
			wantActiveFlag: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ls := domain.LifecycleAlive
			if tc.dod != nil {
				ls = domain.LifecycleDeceased
			}
			res, err := domain.CalculateHeartHealth(domain.HeartHealthInput{
				SimTime:           simTime,
				DateOfBirth:       &dob,
				DateOfDeath:       tc.dod,
				Gender:            domain.GenderMale,
				LifecycleState:    ls,
				SimulationMode:    tc.simMode,
				IsImmutableReplay: tc.immutable,
				HealthProfile:     &domain.HealthProfileInput{HeartHealth: tc.tier},
				TrainingState:     tc.training,
			})
			if err != nil {
				t.Fatalf("CalculateHeartHealth error: %v", err)
			}
			if res.TrainingAdaptation.TrainingTrend != tc.wantTrend {
				t.Errorf("TrainingTrend = %q, want %q", res.TrainingAdaptation.TrainingTrend, tc.wantTrend)
			}
			if res.TrainingAdaptation.NextTargetTier != tc.wantTarget {
				t.Errorf("NextTargetTier = %q, want %q", res.TrainingAdaptation.NextTargetTier, tc.wantTarget)
			}
			if res.TrainingAdaptation.HasActiveRPTraining != tc.wantActiveFlag {
				t.Errorf("HasActiveRPTraining = %v, want %v", res.TrainingAdaptation.HasActiveRPTraining, tc.wantActiveFlag)
			}
			if res.WakingHeartRateGuidance.TrainingHRTrend != tc.wantHRTrend {
				t.Errorf("TrainingHRTrend = %q, want %q", res.WakingHeartRateGuidance.TrainingHRTrend, tc.wantHRTrend)
			}
			if res.LockState != tc.wantLockState || res.RPTrainingMutable != tc.wantMutable {
				t.Errorf("lock/mutable = (%q,%v), want (%q,%v)", res.LockState, res.RPTrainingMutable, tc.wantLockState, tc.wantMutable)
			}
			if tc.dod != nil && (!res.IsDeceased || !res.HeartHealthCappedAtDeath || res.ReferenceDate != *tc.dod) {
				t.Errorf("expected deceased capping at %v, got deceased=%v capped=%v ref=%v",
					*tc.dod, res.IsDeceased, res.HeartHealthCappedAtDeath, res.ReferenceDate)
			}
		})
	}
}

func TestCalculateHeartHealthGestationalFogAndReappearanceWindow(t *testing.T) {
	t.Parallel()

	dob := domain.SimDate{Year: 1998, Month: 1, Day: 1}
	simTime := time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC)

	unconfirmedPreg := &domain.PregnancyContext{
		StartedAtSim:            time.Date(2026, time.April, 10, 0, 0, 0, 0, time.UTC),
		Outcome:                 domain.PregnancyOutcomeOngoing,
		IsClinicallyRecognized:  false,
		IsReappearancePregnancy: true,
	}

	// Non-GM REALISTIC_FOG must reveal zero obstetric cues.
	fogRes, err := domain.CalculateHeartHealth(domain.HeartHealthInput{
		SimTime:           simTime,
		DateOfBirth:       &dob,
		Gender:            domain.GenderFemale,
		LifecycleState:    domain.LifecycleAlive,
		DiscoveryMode:     domain.DiscoveryModeRealisticFog,
		SimulationMode:    domain.SimulationModeReplayImmutable,
		IsImmutableReplay: true,
		HealthProfile:     &domain.HealthProfileInput{HeartHealth: domain.HeartHealthHealthyNormal, WakingHeartRateBPM: new(70.0)},
		ActivePregnancy:   unconfirmedPreg,
	})
	if err != nil {
		t.Fatalf("fog unconfirmed pregnancy error: %v", err)
	}
	if !fogRes.FogFiltered || fogRes.GestationalCardioLoadActive || fogRes.ReappearancePregnancyWriteWindowOpen {
		t.Fatalf("expected unconfirmed pregnancy concealed under REALISTIC_FOG, got fog=%v gest=%v reapp=%v",
			fogRes.FogFiltered, fogRes.GestationalCardioLoadActive, fogRes.ReappearancePregnancyWriteWindowOpen)
	}
	if fogRes.LockState != domain.LockStateReplayImmutableSealed {
		t.Errorf("LockState = %q, want REPLAY_IMMUTABLE_SEALED under fog", fogRes.LockState)
	}
	if strings.Contains(strings.ToLower(fogRes.SummaryLine), "pregnan") ||
		strings.Contains(strings.ToLower(fogRes.WakingHeartRateGuidance.Narrative), "pregnan") {
		t.Errorf("obstetric cue leaked into REALISTIC_FOG text: summary=%q hr=%q",
			fogRes.SummaryLine, fogRes.WakingHeartRateGuidance.Narrative)
	}

	// CLINICAL_TRANSPARENT reveals gestational load and §2.8.3 reappearance pregnancy window.
	clinRes, err := domain.CalculateHeartHealth(domain.HeartHealthInput{
		SimTime:           simTime,
		DateOfBirth:       &dob,
		Gender:            domain.GenderFemale,
		LifecycleState:    domain.LifecycleAlive,
		DiscoveryMode:     domain.DiscoveryModeClinicalTransparent,
		SimulationMode:    domain.SimulationModeReplayImmutable,
		IsImmutableReplay: true,
		HealthProfile:     &domain.HealthProfileInput{HeartHealth: domain.HeartHealthHealthyNormal, WakingHeartRateBPM: new(80.0)},
		ActivePregnancy:   unconfirmedPreg,
	})
	if err != nil {
		t.Fatalf("clinical transparent pregnancy error: %v", err)
	}
	if clinRes.FogFiltered || !clinRes.GestationalCardioLoadActive || !clinRes.ReappearancePregnancyWriteWindowOpen {
		t.Fatalf("expected clinical revelation, got fog=%v gest=%v reapp=%v",
			clinRes.FogFiltered, clinRes.GestationalCardioLoadActive, clinRes.ReappearancePregnancyWriteWindowOpen)
	}
	if clinRes.LockState != domain.LockStateReplayImmutablePregnancyMutable {
		t.Errorf("LockState = %q, want REPLAY_IMMUTABLE_PREGNANCY_MUTABLE", clinRes.LockState)
	}
	if clinRes.WakingHeartRateGuidance.GestationalElevationMinBPM != 10 || clinRes.WakingHeartRateGuidance.GestationalElevationMaxBPM != 20 {
		t.Errorf("expected +10–20 bpm gestational elevation guidance, got +%d–%d",
			clinRes.WakingHeartRateGuidance.GestationalElevationMinBPM, clinRes.WakingHeartRateGuidance.GestationalElevationMaxBPM)
	}
	if clinRes.WakingHeartRateGuidance.SnapshotHRConcordance != "ALIGNED" {
		t.Errorf("expected gestational HR 80 bpm aligned inside [70..94], got %q", clinRes.WakingHeartRateGuidance.SnapshotHRConcordance)
	}

	// Male characters strictly suppress pregnancy cues even in CLINICAL_TRANSPARENT.
	maleRes, err := domain.CalculateHeartHealth(domain.HeartHealthInput{
		SimTime:         simTime,
		DateOfBirth:     &dob,
		Gender:          domain.GenderMale,
		LifecycleState:  domain.LifecycleAlive,
		DiscoveryMode:   domain.DiscoveryModeClinicalTransparent,
		HealthProfile:   &domain.HealthProfileInput{HeartHealth: domain.HeartHealthHealthyNormal},
		ActivePregnancy: unconfirmedPreg,
	})
	if err != nil {
		t.Fatalf("male with pregnancy context error: %v", err)
	}
	if maleRes.GestationalCardioLoadActive || maleRes.BloodPressureGuidance.GestationalHemodynamicShift {
		t.Errorf("male character must never receive gestational cardiovascular cues")
	}

	// Verify HR/BP snapshot concordance classifications (below/above/lower/higher).
	concRes, err := domain.CalculateHeartHealth(domain.HeartHealthInput{
		SimTime:        simTime,
		DateOfBirth:    &dob,
		Gender:         domain.GenderFemale,
		LifecycleState: domain.LifecycleAlive,
		HealthProfile: &domain.HealthProfileInput{
			HeartHealth:                domain.HeartHealthHealthyNormal,
			WakingHeartRateBPM:         new(85.0),
			BloodPressureSystolicMMHG:  new(int32(138)),
			BloodPressureDiastolicMMHG: new(int32(88)),
		},
	})
	if err != nil {
		t.Fatalf("concordance check error: %v", err)
	}
	if concRes.WakingHeartRateGuidance.SnapshotHRConcordance != "ABOVE_EXPECTED_BAND" {
		t.Errorf("SnapshotHRConcordance = %q, want ABOVE_EXPECTED_BAND", concRes.WakingHeartRateGuidance.SnapshotHRConcordance)
	}
	if concRes.BloodPressureGuidance.SnapshotBPConcordance != "HIGHER_THAN_EXPECTED" {
		t.Errorf("SnapshotBPConcordance = %q, want HIGHER_THAN_EXPECTED", concRes.BloodPressureGuidance.SnapshotBPConcordance)
	}

	lowConcRes, err := domain.CalculateHeartHealth(domain.HeartHealthInput{
		SimTime:        simTime,
		DateOfBirth:    &dob,
		Gender:         domain.GenderMale,
		LifecycleState: domain.LifecycleAlive,
		HealthProfile: &domain.HealthProfileInput{
			HeartHealth:                domain.HeartHealthHealthyNormal,
			WakingHeartRateBPM:         new(50.0),
			BloodPressureSystolicMMHG:  new(int32(98)),
			BloodPressureDiastolicMMHG: new(int32(62)),
		},
	})
	if err != nil {
		t.Fatalf("low concordance check error: %v", err)
	}
	if lowConcRes.WakingHeartRateGuidance.SnapshotHRConcordance != "BELOW_EXPECTED_BAND" {
		t.Errorf("SnapshotHRConcordance = %q, want BELOW_EXPECTED_BAND", lowConcRes.WakingHeartRateGuidance.SnapshotHRConcordance)
	}
	if lowConcRes.BloodPressureGuidance.SnapshotBPConcordance != "LOWER_THAN_EXPECTED" {
		t.Errorf("SnapshotBPConcordance = %q, want LOWER_THAN_EXPECTED", lowConcRes.BloodPressureGuidance.SnapshotBPConcordance)
	}
}

func TestCalculateHeartHealthDeterminismUnderRace(t *testing.T) {
	t.Parallel()

	dob := domain.SimDate{Year: 1994, Month: 8, Day: 12}
	simTime := time.Date(2026, time.August, 12, 6, 0, 0, 0, time.UTC)

	inputs := []domain.HeartHealthInput{
		{
			SimTime:        simTime,
			DateOfBirth:    &dob,
			Gender:         domain.GenderFemale,
			LifecycleState: domain.LifecycleAlive,
			HealthProfile: &domain.HealthProfileInput{
				HeartHealth:                domain.HeartHealthHealthySporty,
				WakingHeartRateBPM:         new(52.0),
				BloodPressureSystolicMMHG:  new(int32(110)),
				BloodPressureDiastolicMMHG: new(int32(68)),
				RespiratoryHealth:          domain.RespiratoryAthletic,
			},
			TrainingState: &domain.RolePlayTrainingInput{
				CardioTrainingLevel: domain.CardioTrainingEndurance,
				ActivityStatus:      domain.TrainingStatusActive,
				WeeklyCardioMinutes: new(320),
				SustainedWeeks:      new(24),
			},
		},
		{
			SimTime:        simTime,
			DateOfBirth:    &dob,
			Gender:         domain.GenderMale,
			LifecycleState: domain.LifecycleAlive,
			HealthProfile:  nil,
		},
		{
			SimTime:        simTime,
			ConceivedAtSim: new(simTime.Add(-30 * 24 * time.Hour)),
			Gender:         domain.GenderFemale,
			LifecycleState: domain.LifecycleGestating,
		},
	}

	baselines := make([]domain.HeartHealthResult, len(inputs))
	for i, in := range inputs {
		r, err := domain.CalculateHeartHealth(in)
		if err != nil {
			t.Fatalf("baseline[%d] error: %v", i, err)
		}
		baselines[i] = r
	}

	const workers = 16
	const iterations = 25
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			for range iterations {
				idx := w % len(inputs)
				got, err := domain.CalculateHeartHealth(inputs[idx])
				if err != nil {
					t.Errorf("concurrent CalculateHeartHealth[%d] error: %v", idx, err)
					return
				}
				if !reflect.DeepEqual(got, baselines[idx]) {
					t.Errorf("non-deterministic result for input[%d]: got %+v, want %+v", idx, got, baselines[idx])
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestCalculateHeartHealthValidationErrors(t *testing.T) {
	t.Parallel()

	dob := domain.SimDate{Year: 2000, Month: 1, Day: 1}
	simTime := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name  string
		input domain.HeartHealthInput
	}{
		{
			name: "zero sim_time",
			input: domain.HeartHealthInput{
				DateOfBirth:    &dob,
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleAlive,
			},
		},
		{
			name: "invalid gender",
			input: domain.HeartHealthInput{
				SimTime:        simTime,
				DateOfBirth:    &dob,
				Gender:         domain.Gender("OTHER"),
				LifecycleState: domain.LifecycleAlive,
			},
		},
		{
			name: "ALIVE without date_of_birth",
			input: domain.HeartHealthInput{
				SimTime:        simTime,
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleAlive,
			},
		},
		{
			name: "date_of_death before date_of_birth",
			input: domain.HeartHealthInput{
				SimTime:        simTime,
				DateOfBirth:    &dob,
				DateOfDeath:    new(domain.SimDate{Year: 1999, Month: 12, Day: 31}),
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleDeceased,
			},
		},
		{
			name: "invalid leap day",
			input: domain.HeartHealthInput{
				SimTime:        simTime,
				DateOfBirth:    new(domain.SimDate{Year: 2001, Month: 2, Day: 29}),
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleAlive,
			},
		},
		{
			name: "waking heart rate out of range",
			input: domain.HeartHealthInput{
				SimTime:        simTime,
				DateOfBirth:    &dob,
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleAlive,
				HealthProfile:  &domain.HealthProfileInput{WakingHeartRateBPM: new(250.0)},
			},
		},
		{
			name: "waking heart rate NaN",
			input: domain.HeartHealthInput{
				SimTime:        simTime,
				DateOfBirth:    &dob,
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleAlive,
				HealthProfile:  &domain.HealthProfileInput{WakingHeartRateBPM: new(math.NaN())},
			},
		},
		{
			name: "systolic less than or equal to diastolic",
			input: domain.HeartHealthInput{
				SimTime:        simTime,
				DateOfBirth:    &dob,
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleAlive,
				HealthProfile: &domain.HealthProfileInput{
					BloodPressureSystolicMMHG:  new(int32(80)),
					BloodPressureDiastolicMMHG: new(int32(80)),
				},
			},
		},
		{
			name: "invalid training level",
			input: domain.HeartHealthInput{
				SimTime:        simTime,
				DateOfBirth:    &dob,
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleAlive,
				TrainingState:  &domain.RolePlayTrainingInput{CardioTrainingLevel: domain.CardioTrainingLevel("ULTRA")},
			},
		},
		{
			name: "biological age dependency stage mismatch",
			input: domain.HeartHealthInput{
				SimTime:        simTime,
				DateOfBirth:    &dob,
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleAlive,
				BiologicalAge: &domain.BiologicalAgeDependency{
					DevelopmentalStage: domain.StageChild,
				},
			},
		},
		{
			name: "biological age dependency age mismatch",
			input: domain.HeartHealthInput{
				SimTime:        simTime,
				DateOfBirth:    &dob,
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleAlive,
				BiologicalAge: &domain.BiologicalAgeDependency{
					DevelopmentalStage: domain.StageAdult,
					AgeYearsDecimal:    new(35.0),
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if _, err := domain.CalculateHeartHealth(tc.input); !errors.Is(err, domain.ErrInvalidArgument) {
				t.Fatalf("CalculateHeartHealth(%s) err = %v, want wrapping ErrInvalidArgument", tc.name, err)
			}
		})
	}
}
