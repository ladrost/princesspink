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

	"github.com/ladrost/princesspink/services/attr-waking-heart-rate/internal/domain"
)

func assertObstetricPhase(t *testing.T, got *domain.GestationalElevationContext, want domain.ObstetricPhase) {
	t.Helper()
	if got == nil || got.ObstetricPhase != want {
		t.Fatalf("expected obstetric phase %s, got %+v", want, got)
	}
}

func assertHeartHealthAndLock(
	t *testing.T,
	gotHHSrc domain.HeartHealthSource,
	wantHHSrc domain.HeartHealthSource,
	gotLock domain.WakingHRLockState,
	wantLock domain.WakingHRLockState,
) {
	t.Helper()
	if gotHHSrc != wantHHSrc || gotLock != wantLock {
		t.Errorf("hhSrc/lock = (%s, %s), want (%s, %s)", gotHHSrc, gotLock, wantHHSrc, wantLock)
	}
}

func TestCalculateWakingHeartRatePreBirthAndPrenatalLoss(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		input           domain.WakingHeartRateInput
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
			input: domain.WakingHeartRateInput{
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
			name: "conceived under REALISTIC_FOG sets fog_filtered and omits gestation prose",
			input: domain.WakingHeartRateInput{
				SimTime:        time.Date(2025, time.March, 10, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: new(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)),
				HealthProfile:  &domain.HealthProfileInput{WakingHeartRateBPM: new(130.0)},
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
			name: "gestating with future DOB masks birth and returns prenatal N/A",
			input: domain.WakingHeartRateInput{
				SimTime:        time.Date(2025, time.June, 15, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: new(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)),
				DateOfBirth:    new(domain.SimDate{Year: 2025, Month: 12, Day: 1}),
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleGestating,
				DiscoveryMode:  domain.DiscoveryModeClinicalTransparent,
			},
			wantStage:     domain.StagePrenatal,
			wantLifecycle: domain.LifecycleGestating,
			wantAgeSource: domain.AgeSourceSnapshotIdentity,
			wantRange:     "Prenatal (Pre-birth)",
		},
		{
			name: "prenatal loss returns N/A deceased loss state",
			input: domain.WakingHeartRateInput{
				SimTime:        time.Date(2025, time.July, 1, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: new(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)),
				DateOfDeath:    new(domain.SimDate{Year: 2025, Month: 5, Day: 10}),
				Gender:         domain.GenderMale,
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

			res, err := domain.CalculateWakingHeartRate(tc.input)
			if err != nil {
				t.Fatalf("CalculateWakingHeartRate(%s) error: %v", tc.name, err)
			}
			if res.Applicable || res.FormattedValue != "N/A" || res.Unit != "" {
				t.Fatalf("got applicable=%v value=%q unit=%q, want false/N/A/empty",
					res.Applicable, res.FormattedValue, res.Unit)
			}
			if res.DevelopmentalStage != tc.wantStage || res.EffectiveLifecycle != tc.wantLifecycle {
				t.Errorf("stage/lifecycle = (%s, %s), want (%s, %s)",
					res.DevelopmentalStage, res.EffectiveLifecycle, tc.wantStage, tc.wantLifecycle)
			}
			if res.AgeSource != tc.wantAgeSource || res.ConfidenceOrRange != tc.wantRange {
				t.Errorf("ageSrc/range = (%s, %q), want (%s, %q)",
					res.AgeSource, res.ConfidenceOrRange, tc.wantAgeSource, tc.wantRange)
			}
			if res.FogFiltered != tc.wantFogFiltered || res.IsDeceased != tc.wantDeceased || res.IsPrenatalLoss != tc.wantLoss {
				t.Errorf("flags fog=%v dec=%v loss=%v, want %v/%v/%v",
					res.FogFiltered, res.IsDeceased, res.IsPrenatalLoss,
					tc.wantFogFiltered, tc.wantDeceased, tc.wantLoss)
			}
			if res.LockState != domain.LockStateNotApplicable ||
				res.WakingHRSource != domain.WakingHRSourceNone ||
				res.HeartHealthSource != domain.HeartHealthSourceNone ||
				res.BandConcordance != domain.BandConcordanceNotApplicable ||
				res.HeartHealthBandMatch != domain.BandMatchNotApplicable {
				t.Errorf("lock=%s hrSrc=%s hhSrc=%s conc=%s match=%s, want NOT_APPLICABLE/NONE",
					res.LockState, res.WakingHRSource, res.HeartHealthSource, res.BandConcordance, res.HeartHealthBandMatch)
			}
		})
	}
}

func TestCalculateWakingHeartRateAgeStageBandThresholds(t *testing.T) {
	t.Parallel()

	simTime := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name           string
		dob            domain.SimDate
		hrBPM          float64
		tier           domain.HeartHealth
		wantStage      domain.DevelopmentalStage
		wantAgeMin     int32
		wantAgeMax     int32
		wantRangePart  string
		wantMatch      domain.HeartHealthBandMatch
		wantConcord    domain.BandConcordance
		wantCondTrend  domain.ConditioningTrend
		wantHRValueStr string
	}{
		{
			name:           "newborn at 27 days within 110-140 bpm",
			dob:            domain.SimDate{Year: 2026, Month: 6, Day: 4},
			hrBPM:          128.0,
			tier:           domain.HeartHealthHealthyNormal,
			wantStage:      domain.StageNewborn,
			wantAgeMin:     110,
			wantAgeMax:     140,
			wantRangePart:  "Newborn Reference: 110–140 bpm",
			wantMatch:      domain.BandMatchWithinAgeStage,
			wantConcord:    domain.BandConcordanceAligned,
			wantCondTrend:  domain.ConditioningTrendDevelopmentalMaturation,
			wantHRValueStr: "128.0",
		},
		{
			name:           "infant at exact 28 days boundary within 110-140 bpm",
			dob:            domain.SimDate{Year: 2026, Month: 6, Day: 3},
			hrBPM:          110.0,
			tier:           domain.HeartHealthHealthyNormal,
			wantStage:      domain.StageInfant,
			wantAgeMin:     110,
			wantAgeMax:     140,
			wantRangePart:  "Infant Reference: 110–140 bpm",
			wantMatch:      domain.BandMatchWithinAgeStage,
			wantConcord:    domain.BandConcordanceAligned,
			wantCondTrend:  domain.ConditioningTrendDevelopmentalMaturation,
			wantHRValueStr: "110.0",
		},
		{
			name:           "infant above 140 bpm with ILL status flags elevated unstable",
			dob:            domain.SimDate{Year: 2025, Month: 7, Day: 1},
			hrBPM:          152.0,
			tier:           domain.HeartHealthIll,
			wantStage:      domain.StageInfant,
			wantAgeMin:     110,
			wantAgeMax:     140,
			wantRangePart:  "Infant Reference: 110–140 bpm (Ill Elevated/Unstable: >140 bpm)",
			wantMatch:      domain.BandMatchAboveAgeStage,
			wantConcord:    domain.BandConcordanceUnstableIllElevated,
			wantCondTrend:  domain.ConditioningTrendDevelopmentalMaturation,
			wantHRValueStr: "152.0",
		},
		{
			name:           "child at exact 2 years boundary within 80-110 bpm",
			dob:            domain.SimDate{Year: 2024, Month: 7, Day: 1},
			hrBPM:          95.0,
			tier:           domain.HeartHealthHealthyNormal,
			wantStage:      domain.StageChild,
			wantAgeMin:     80,
			wantAgeMax:     110,
			wantRangePart:  "Child Reference: 80–110 bpm",
			wantMatch:      domain.BandMatchWithinAgeStage,
			wantConcord:    domain.BandConcordanceAligned,
			wantCondTrend:  domain.ConditioningTrendStable,
			wantHRValueStr: "95.0",
		},
		{
			name:           "child sporty below age band lower edge aligns with sporty calibrated band",
			dob:            domain.SimDate{Year: 2016, Month: 7, Day: 1},
			hrBPM:          78.0,
			tier:           domain.HeartHealthHealthySporty,
			wantStage:      domain.StageChild,
			wantAgeMin:     80,
			wantAgeMax:     110,
			wantRangePart:  "Child Reference: 80–110 bpm",
			wantMatch:      domain.BandMatchBelowAgeStage,
			wantConcord:    domain.BandConcordanceAligned,
			wantCondTrend:  domain.ConditioningTrendStable,
			wantHRValueStr: "78.0",
		},
		{
			name:           "adolescent at exact 12 years boundary within 65-85 bpm",
			dob:            domain.SimDate{Year: 2014, Month: 7, Day: 1},
			hrBPM:          72.5,
			tier:           domain.HeartHealthHealthyNormal,
			wantStage:      domain.StageAdolescent,
			wantAgeMin:     65,
			wantAgeMax:     85,
			wantRangePart:  "Adolescent Reference: 65–85 bpm",
			wantMatch:      domain.BandMatchWithinAgeStage,
			wantConcord:    domain.BandConcordanceAligned,
			wantCondTrend:  domain.ConditioningTrendStable,
			wantHRValueStr: "72.5",
		},
		{
			name:           "adolescent at 17 years above 85 bpm flags ABOVE_AGE_STAGE_BAND",
			dob:            domain.SimDate{Year: 2008, Month: 7, Day: 2},
			hrBPM:          88.0,
			tier:           domain.HeartHealthHealthyNotSporty,
			wantStage:      domain.StageAdolescent,
			wantAgeMin:     65,
			wantAgeMax:     85,
			wantRangePart:  "Adolescent Reference: 65–85 bpm",
			wantMatch:      domain.BandMatchAboveAgeStage,
			wantConcord:    domain.BandConcordanceAboveExpected,
			wantCondTrend:  domain.ConditioningTrendStable,
			wantHRValueStr: "88.0",
		},
		{
			name:           "adult at exact 18 years boundary healthy normal 60-74 bpm",
			dob:            domain.SimDate{Year: 2008, Month: 7, Day: 1},
			hrBPM:          68.0,
			tier:           domain.HeartHealthHealthyNormal,
			wantStage:      domain.StageAdult,
			wantAgeMin:     60,
			wantAgeMax:     74,
			wantRangePart:  "Adult Healthy (Normal): 60–74 bpm",
			wantMatch:      domain.BandMatchHealthyNormal,
			wantConcord:    domain.BandConcordanceAligned,
			wantCondTrend:  domain.ConditioningTrendStable,
			wantHRValueStr: "68.0",
		},
		{
			name:           "elder at exact 65 years boundary healthy normal 64-78 bpm",
			dob:            domain.SimDate{Year: 1961, Month: 7, Day: 1},
			hrBPM:          72.0,
			tier:           domain.HeartHealthHealthyNormal,
			wantStage:      domain.StageElder,
			wantAgeMin:     64,
			wantAgeMax:     78,
			wantRangePart:  "Elder Healthy (Normal): 64–78 bpm",
			wantMatch:      domain.BandMatchHealthyNormal,
			wantConcord:    domain.BandConcordanceAligned,
			wantCondTrend:  domain.ConditioningTrendStable,
			wantHRValueStr: "72.0",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			res, err := domain.CalculateWakingHeartRate(domain.WakingHeartRateInput{
				SimTime:        simTime,
				DateOfBirth:    &tc.dob,
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleAlive,
				HealthProfile: &domain.HealthProfileInput{
					HeartHealth:        tc.tier,
					WakingHeartRateBPM: &tc.hrBPM,
				},
			})
			if err != nil {
				t.Fatalf("CalculateWakingHeartRate(%s) error: %v", tc.name, err)
			}
			if !res.Applicable || res.Unit != domain.UnitBPM || res.FormattedValue != tc.wantHRValueStr {
				t.Fatalf("got applicable=%v unit=%q val=%q, want true/bpm/%q",
					res.Applicable, res.Unit, res.FormattedValue, tc.wantHRValueStr)
			}
			if res.DevelopmentalStage != tc.wantStage {
				t.Errorf("stage = %s, want %s", res.DevelopmentalStage, tc.wantStage)
			}
			if res.AgeStageBand.MinBPM != tc.wantAgeMin || res.AgeStageBand.MaxBPM != tc.wantAgeMax {
				t.Errorf("age-stage band = %d-%d, want %d-%d",
					res.AgeStageBand.MinBPM, res.AgeStageBand.MaxBPM, tc.wantAgeMin, tc.wantAgeMax)
			}
			if !strings.Contains(res.ConfidenceOrRange, tc.wantRangePart) {
				t.Errorf("ConfidenceOrRange = %q, want substring %q", res.ConfidenceOrRange, tc.wantRangePart)
			}
			if res.HeartHealthBandMatch != tc.wantMatch || res.BandConcordance != tc.wantConcord {
				t.Errorf("match/concordance = (%s, %s), want (%s, %s)",
					res.HeartHealthBandMatch, res.BandConcordance, tc.wantMatch, tc.wantConcord)
			}
			if res.ConditioningTrend == nil || res.ConditioningTrend.Trend != tc.wantCondTrend {
				t.Errorf("conditioning trend = %+v, want %s", res.ConditioningTrend, tc.wantCondTrend)
			}
		})
	}
}

func TestCalculateWakingHeartRateAdultHeartHealthBandInterpretation(t *testing.T) {
	t.Parallel()

	simTime := time.Date(2026, time.August, 1, 0, 0, 0, 0, time.UTC)
	dob := domain.SimDate{Year: 1994, Month: 8, Day: 1}

	tests := []struct {
		name               string
		tier               domain.HeartHealth
		hrBPM              float64
		wantCalMin         int32
		wantCalMax         int32
		wantMatch          domain.HeartHealthBandMatch
		wantConcord        domain.BandConcordance
		wantInstability    bool
		wantInterpretParts []string
	}{
		{
			name:               "adult sporty at lower boundary 45 bpm",
			tier:               domain.HeartHealthHealthySporty,
			hrBPM:              45.0,
			wantCalMin:         45,
			wantCalMax:         59,
			wantMatch:          domain.BandMatchHealthySporty,
			wantConcord:        domain.BandConcordanceAligned,
			wantInterpretParts: []string{"Aligned", "Healthy (Sporty)", "45–59 bpm"},
		},
		{
			name:               "adult sporty at upper boundary 59 bpm",
			tier:               domain.HeartHealthHealthySporty,
			hrBPM:              59.0,
			wantCalMin:         45,
			wantCalMax:         59,
			wantMatch:          domain.BandMatchHealthySporty,
			wantConcord:        domain.BandConcordanceAligned,
			wantInterpretParts: []string{"Aligned", "45–59 bpm"},
		},
		{
			name:               "adult sporty below 45 bpm classifies athletic bradycardic",
			tier:               domain.HeartHealthHealthySporty,
			hrBPM:              42.0,
			wantCalMin:         45,
			wantCalMax:         59,
			wantMatch:          domain.BandMatchAthleticBradycardic,
			wantConcord:        domain.BandConcordanceBelowExpected,
			wantInterpretParts: []string{"Below", "athletic bradycardic"},
		},
		{
			name:               "adult normal at boundaries 60-74 bpm",
			tier:               domain.HeartHealthHealthyNormal,
			hrBPM:              60.0,
			wantCalMin:         60,
			wantCalMax:         74,
			wantMatch:          domain.BandMatchHealthyNormal,
			wantConcord:        domain.BandConcordanceAligned,
			wantInterpretParts: []string{"Aligned", "Healthy (Normal)", "60–74 bpm"},
		},
		{
			name:               "adult normal with sporty HR flags below expected in sporty band",
			tier:               domain.HeartHealthHealthyNormal,
			hrBPM:              54.0,
			wantCalMin:         60,
			wantCalMax:         74,
			wantMatch:          domain.BandMatchHealthySporty,
			wantConcord:        domain.BandConcordanceBelowExpected,
			wantInterpretParts: []string{"Below", "Healthy (Sporty)"},
		},
		{
			name:               "adult not sporty at boundaries 75-90 bpm",
			tier:               domain.HeartHealthHealthyNotSporty,
			hrBPM:              90.0,
			wantCalMin:         75,
			wantCalMax:         90,
			wantMatch:          domain.BandMatchHealthyNotSporty,
			wantConcord:        domain.BandConcordanceAligned,
			wantInterpretParts: []string{"Aligned", "Healthy (Not Sporty)", "75–90 bpm"},
		},
		{
			name:               "adult not sporty above 90 bpm flags above expected into Ill range",
			tier:               domain.HeartHealthHealthyNotSporty,
			hrBPM:              96.0,
			wantCalMin:         75,
			wantCalMax:         90,
			wantMatch:          domain.BandMatchIllElevated,
			wantConcord:        domain.BandConcordanceAboveExpected,
			wantInterpretParts: []string{"Above", "elevated Ill"},
		},
		{
			name:               "adult Ill at 91+ bpm flags elevated unstable clinical monitoring",
			tier:               domain.HeartHealthIll,
			hrBPM:              102.0,
			wantCalMin:         91,
			wantCalMax:         115,
			wantMatch:          domain.BandMatchIllElevated,
			wantConcord:        domain.BandConcordanceUnstableIllElevated,
			wantInstability:    true,
			wantInterpretParts: []string{"Elevated or unstable", "Ill", "91–115 bpm"},
		},
		{
			name:               "adult Ill below 91 bpm retains clinical monitoring cue",
			tier:               domain.HeartHealthIll,
			hrBPM:              84.0,
			wantCalMin:         91,
			wantCalMax:         115,
			wantMatch:          domain.BandMatchHealthyNotSporty,
			wantConcord:        domain.BandConcordanceBelowExpected,
			wantInstability:    true,
			wantInterpretParts: []string{"below the typical Ill elevated threshold", "clinical cardiovascular monitoring"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			res, err := domain.CalculateWakingHeartRate(domain.WakingHeartRateInput{
				SimTime:        simTime,
				DateOfBirth:    &dob,
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleAlive,
				HealthProfile: &domain.HealthProfileInput{
					HeartHealth:        tc.tier,
					WakingHeartRateBPM: &tc.hrBPM,
				},
			})
			if err != nil {
				t.Fatalf("CalculateWakingHeartRate(%s) error: %v", tc.name, err)
			}
			wantBand := domain.ReferenceBand{MinBPM: tc.wantCalMin, MaxBPM: tc.wantCalMax, InstabilityFlag: tc.wantInstability}
			if res.CalibratedBand.MinBPM != wantBand.MinBPM || res.CalibratedBand.MaxBPM != wantBand.MaxBPM {
				t.Errorf("calibrated band = %d-%d, want %d-%d",
					res.CalibratedBand.MinBPM, res.CalibratedBand.MaxBPM, wantBand.MinBPM, wantBand.MaxBPM)
			}
			if res.CalibratedBand.InstabilityFlag != wantBand.InstabilityFlag {
				t.Errorf("InstabilityFlag = %v, want %v", res.CalibratedBand.InstabilityFlag, wantBand.InstabilityFlag)
			}
			assertHeartHealthAndLock(
				t,
				res.HeartHealthSource,
				domain.HeartHealthSourceCanonicalProfile,
				res.LockState,
				domain.LockStateLivePrimaryMutable,
			)
			if res.WakingHRSource != domain.WakingHRSourceCanonicalProfile {
				t.Errorf("WakingHRSource = %s, want CANONICAL_PROFILE", res.WakingHRSource)
			}
			if tc.tier == domain.HeartHealthIll && res.ConditioningTrend.Trend != domain.ConditioningTrendClinicallyMonitored {
				t.Errorf("ILL adult trend = %s, want CLINICALLY_MONITORED", res.ConditioningTrend.Trend)
			}
			if res.HeartHealthBandMatch != tc.wantMatch || res.BandConcordance != tc.wantConcord {
				t.Errorf("match/concordance = (%s, %s), want (%s, %s)",
					res.HeartHealthBandMatch, res.BandConcordance, tc.wantMatch, tc.wantConcord)
			}
			for _, part := range tc.wantInterpretParts {
				if !strings.Contains(res.BandInterpretation, part) {
					t.Errorf("BandInterpretation = %q, missing %q", res.BandInterpretation, part)
				}
			}
		})
	}
}

func TestCalculateWakingHeartRateElderBandsBPMInferenceAndReplaySeal(t *testing.T) {
	t.Parallel()

	simTime := time.Date(2026, time.August, 1, 0, 0, 0, 0, time.UTC)
	elderDOB := domain.SimDate{Year: 1954, Month: 8, Day: 1}

	elderCases := []struct {
		name     string
		hrBPM    float64
		wantTier domain.HeartHealth
		wantMin  int32
		wantMax  int32
	}{
		{"elder inferred sporty", 56.0, domain.HeartHealthHealthySporty, 50, 64},
		{"elder inferred normal", 70.0, domain.HeartHealthHealthyNormal, 64, 78},
		{"elder inferred not sporty", 85.0, domain.HeartHealthHealthyNotSporty, 78, 92},
		{"elder inferred ill elevated", 98.0, domain.HeartHealthIll, 93, 115},
	}

	for _, tc := range elderCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			res, err := domain.CalculateWakingHeartRate(domain.WakingHeartRateInput{
				SimTime:           simTime,
				DateOfBirth:       &elderDOB,
				Gender:            domain.GenderFemale,
				LifecycleState:    domain.LifecycleAlive,
				SimulationMode:    domain.SimulationModeReplayImmutable,
				IsImmutableReplay: true,
				HealthProfile: &domain.HealthProfileInput{
					WakingHeartRateBPM: &tc.hrBPM,
				},
			})
			if err != nil {
				t.Fatalf("CalculateWakingHeartRate(%s) error: %v", tc.name, err)
			}
			if res.DevelopmentalStage != domain.StageElder {
				t.Errorf("stage = %s, want ELDER", res.DevelopmentalStage)
			}
			if res.HeartHealth != tc.wantTier || res.HeartHealthSource != domain.HeartHealthSourceInferredFromBPM {
				t.Errorf("tier/src = (%s, %s), want (%s, INFERRED_FROM_BPM)", res.HeartHealth, res.HeartHealthSource, tc.wantTier)
			}
			if res.CalibratedBand.MinBPM != tc.wantMin || res.CalibratedBand.MaxBPM != tc.wantMax {
				t.Errorf("calibrated band = %d-%d, want %d-%d",
					res.CalibratedBand.MinBPM, res.CalibratedBand.MaxBPM, tc.wantMin, tc.wantMax)
			}
			if res.LockState != domain.LockStateReplayImmutableSealed ||
				res.ConditioningTrend.Trend != domain.ConditioningTrendHistoricalSealed {
				t.Errorf("expected REPLAY_IMMUTABLE_SEALED & HISTORICAL_SEALED, got lock=%s trend=%s",
					res.LockState, res.ConditioningTrend.Trend)
			}
		})
	}
}

func TestCalculateWakingHeartRateGestationalElevationAndRealisticFog(t *testing.T) {
	t.Parallel()

	simTime := time.Date(2026, time.October, 15, 0, 0, 0, 0, time.UTC)
	dob := domain.SimDate{Year: 1998, Month: 10, Day: 15}
	unconfirmedPreg := &domain.PregnancyContext{
		StartedAtSim:           simTime.Add(-10 * 7 * 24 * time.Hour),
		PregnancyID:            "01960000-0000-7000-8000-000000000001",
		Outcome:                domain.PregnancyOutcomeOngoing,
		IsClinicallyRecognized: false,
	}

	// 1. Unconfirmed pregnancy under REALISTIC_FOG (non-GM): ZERO pregnancy spoiler cues.
	fogRes, err := domain.CalculateWakingHeartRate(domain.WakingHeartRateInput{
		SimTime:                           simTime,
		DateOfBirth:                       &dob,
		Gender:                            domain.GenderFemale,
		LifecycleState:                    domain.LifecycleAlive,
		DiscoveryMode:                     domain.DiscoveryModeRealisticFog,
		IsGMSupervisoryView:               false,
		ActivePregnancy:                   unconfirmedPreg,
		FemaleCyclePhaseIndicatesPregnant: true,
		HealthProfile: &domain.HealthProfileInput{
			HeartHealth:        domain.HeartHealthHealthyNormal,
			WakingHeartRateBPM: new(79.0),
		},
	})
	if err != nil {
		t.Fatalf("CalculateWakingHeartRate(unconfirmed FOG) error: %v", err)
	}
	if !fogRes.FogFiltered || fogRes.GestationalElevationRevealed || fogRes.GestationalElevation != nil {
		t.Fatalf("unconfirmed FOG must suppress gestation: fog=%v revealed=%v gest=%+v",
			fogRes.FogFiltered, fogRes.GestationalElevationRevealed, fogRes.GestationalElevation)
	}
	if fogRes.EffectiveBand.MinBPM != 60 || fogRes.EffectiveBand.MaxBPM != 74 {
		t.Errorf("unconfirmed FOG effective band = %d-%d, want non-pregnant 60-74",
			fogRes.EffectiveBand.MinBPM, fogRes.EffectiveBand.MaxBPM)
	}
	if fogRes.BandConcordance != domain.BandConcordanceAboveExpected {
		t.Errorf("unconfirmed FOG concordance = %s, want ABOVE_EXPECTED_BAND (non-pregnant frame)", fogRes.BandConcordance)
	}
	for _, forbidden := range []string{"pregnan", "gestat", "trimester", "postpartum", "+10–20"} {
		for _, text := range []string{fogRes.ConfidenceOrRange, fogRes.SummaryLine, fogRes.BandInterpretation} {
			if strings.Contains(strings.ToLower(text), forbidden) {
				t.Errorf("unconfirmed REALISTIC_FOG leaked %q in %q", forbidden, text)
			}
		}
	}

	// 2. Same unconfirmed pregnancy in CLINICAL_TRANSPARENT reveals +10-20 bpm pregnancy band.
	clinRes, err := domain.CalculateWakingHeartRate(domain.WakingHeartRateInput{
		SimTime:         simTime,
		DateOfBirth:     &dob,
		Gender:          domain.GenderFemale,
		LifecycleState:  domain.LifecycleAlive,
		DiscoveryMode:   domain.DiscoveryModeClinicalTransparent,
		ActivePregnancy: unconfirmedPreg,
		HealthProfile: &domain.HealthProfileInput{
			HeartHealth:        domain.HeartHealthHealthyNormal,
			WakingHeartRateBPM: new(79.0),
		},
	})
	if err != nil {
		t.Fatalf("CalculateWakingHeartRate(CLINICAL_TRANSPARENT) error: %v", err)
	}
	if clinRes.FogFiltered || !clinRes.GestationalElevationRevealed || clinRes.GestationalElevation == nil {
		t.Fatalf("CLINICAL_TRANSPARENT must reveal gestation: fog=%v revealed=%v",
			clinRes.FogFiltered, clinRes.GestationalElevationRevealed)
	}
	if clinRes.EffectiveBand.MinBPM != 70 || clinRes.EffectiveBand.MaxBPM != 94 {
		t.Errorf("pregnancy-adjusted band = %d-%d, want 70-94",
			clinRes.EffectiveBand.MinBPM, clinRes.EffectiveBand.MaxBPM)
	}
	if clinRes.BandConcordance != domain.BandConcordanceAlignedGestational {
		t.Errorf("concordance = %s, want ALIGNED_GESTATIONAL", clinRes.BandConcordance)
	}
	if !strings.Contains(clinRes.ConfidenceOrRange, "Pregnancy-Adjusted: 70–94 bpm, +10–20 bpm") {
		t.Errorf("ConfidenceOrRange = %q, want pregnancy-adjusted +10–20 bpm formatting", clinRes.ConfidenceOrRange)
	}
	assertObstetricPhase(t, clinRes.GestationalElevation, domain.ObstetricPhaseGestation)
	if clinRes.GestationalElevation.Trimester != 1 ||
		clinRes.GestationalElevation.ExpectedElevationMinBPM != 10 ||
		clinRes.GestationalElevation.ExpectedElevationMaxBPM != 20 {
		t.Errorf("unexpected gestational context: %+v", clinRes.GestationalElevation)
	}

	// 3. GM supervisory view under REALISTIC_FOG also reveals pregnancy elevation.
	gmRes, err := domain.CalculateWakingHeartRate(domain.WakingHeartRateInput{
		SimTime:             simTime,
		DateOfBirth:         &dob,
		Gender:              domain.GenderFemale,
		LifecycleState:      domain.LifecycleAlive,
		DiscoveryMode:       domain.DiscoveryModeRealisticFog,
		IsGMSupervisoryView: true,
		ActivePregnancy:     unconfirmedPreg,
		HealthProfile: &domain.HealthProfileInput{
			HeartHealth:        domain.HeartHealthHealthyNormal,
			WakingHeartRateBPM: new(79.0),
		},
	})
	if err != nil {
		t.Fatalf("CalculateWakingHeartRate(GM supervisory) error: %v", err)
	}
	if gmRes.FogFiltered || !gmRes.GestationalElevationRevealed {
		t.Errorf("GM supervisory view should reveal gestation cleanly")
	}

	// 4. Confirmed Trimester 3 twin gestation under REALISTIC_FOG reveals higher delta and reappearance lock window.
	t3Preg := &domain.PregnancyContext{
		StartedAtSim:            simTime.Add(-34 * 7 * 24 * time.Hour),
		PregnancyID:             "01960000-0000-7000-8000-000000000002",
		Outcome:                 domain.PregnancyOutcomeOngoing,
		IsMultipleGestation:     true,
		IsClinicallyRecognized:  true,
		IsReappearancePregnancy: true,
	}
	t3Res, err := domain.CalculateWakingHeartRate(domain.WakingHeartRateInput{
		SimTime:           simTime,
		DateOfBirth:       &dob,
		Gender:            domain.GenderFemale,
		LifecycleState:    domain.LifecycleAlive,
		DiscoveryMode:     domain.DiscoveryModeRealisticFog,
		SimulationMode:    domain.SimulationModeReplayImmutable,
		IsImmutableReplay: true,
		ActivePregnancy:   t3Preg,
		HealthProfile: &domain.HealthProfileInput{
			HeartHealth: domain.HeartHealthHealthyNormal,
		},
	})
	if err != nil {
		t.Fatalf("CalculateWakingHeartRate(T3 confirmed) error: %v", err)
	}
	if t3Res.FogFiltered || !t3Res.GestationalElevationRevealed || t3Res.GestationalElevation == nil {
		t.Fatalf("confirmed T3 pregnancy should be revealed cleanly")
	}
	if t3Res.GestationalElevation.Trimester != 3 || t3Res.GestationalElevation.EstimatedDeltaBPM < 18.0 {
		t.Errorf("T3 multiple gestation delta = %.1f (trimester %d), want >= 18.0 & T3",
			t3Res.GestationalElevation.EstimatedDeltaBPM, t3Res.GestationalElevation.Trimester)
	}
	if t3Res.LockState != domain.LockStateReplayImmutablePregnancyMutable || !t3Res.ReappearancePregnancyWriteWindowOpen {
		t.Errorf("expected REPLAY_IMMUTABLE_PREGNANCY_MUTABLE with open window, got lock=%s open=%v",
			t3Res.LockState, t3Res.ReappearancePregnancyWriteWindowOpen)
	}

	// 5. Postpartum recovery decays elevation smoothly toward baseline.
	resolvedAt := simTime.Add(-21 * 24 * time.Hour)
	recoveryEnd := simTime.Add(21 * 24 * time.Hour)
	ppRes, err := domain.CalculateWakingHeartRate(domain.WakingHeartRateInput{
		SimTime:        simTime,
		DateOfBirth:    &dob,
		Gender:         domain.GenderFemale,
		LifecycleState: domain.LifecycleAlive,
		DiscoveryMode:  domain.DiscoveryModeRealisticFog,
		ActivePregnancy: &domain.PregnancyContext{
			StartedAtSim:           resolvedAt.Add(-39 * 7 * 24 * time.Hour),
			ResolvedAtSim:          &resolvedAt,
			RecoveryEndSim:         &recoveryEnd,
			Outcome:                domain.PregnancyOutcomeLiveBirth,
			IsClinicallyRecognized: true,
		},
		HealthProfile: &domain.HealthProfileInput{
			HeartHealth:        domain.HeartHealthHealthyNormal,
			WakingHeartRateBPM: new(73.0),
		},
	})
	if err != nil {
		t.Fatalf("CalculateWakingHeartRate(postpartum) error: %v", err)
	}
	if ppRes.GestationalElevation == nil || ppRes.GestationalElevation.ObstetricPhase != domain.ObstetricPhasePostpartumRecovery {
		t.Fatalf("expected POSTPARTUM_RECOVERY context, got %+v", ppRes.GestationalElevation)
	}
	if !strings.Contains(ppRes.ConfidenceOrRange, "Postpartum Recovery") {
		t.Errorf("ConfidenceOrRange = %q, want Postpartum Recovery formatting", ppRes.ConfidenceOrRange)
	}

	// 6. Post-loss recovery (clinically recognized miscarriage) formats Post-Loss Recovery.
	lossResolvedAt := simTime.Add(-7 * 24 * time.Hour)
	lossRecoveryEnd := simTime.Add(14 * 24 * time.Hour)
	plRes, err := domain.CalculateWakingHeartRate(domain.WakingHeartRateInput{
		SimTime:        simTime,
		DateOfBirth:    &dob,
		Gender:         domain.GenderFemale,
		LifecycleState: domain.LifecycleAlive,
		DiscoveryMode:  domain.DiscoveryModeRealisticFog,
		ActivePregnancy: &domain.PregnancyContext{
			StartedAtSim:           lossResolvedAt.Add(-14 * 7 * 24 * time.Hour),
			ResolvedAtSim:          &lossResolvedAt,
			RecoveryEndSim:         &lossRecoveryEnd,
			Outcome:                domain.PregnancyOutcomePrenatalLoss,
			LossStage:              domain.PrenatalLossLateMiscarriage,
			IsClinicallyRecognized: true,
		},
		HealthProfile: &domain.HealthProfileInput{
			HeartHealth:        domain.HeartHealthHealthyNormal,
			WakingHeartRateBPM: new(72.0),
		},
	})
	if err != nil {
		t.Fatalf("CalculateWakingHeartRate(post-loss recovery) error: %v", err)
	}
	if plRes.GestationalElevation == nil || plRes.GestationalElevation.ObstetricPhase != domain.ObstetricPhasePostLossRecovery {
		t.Fatalf("expected POST_LOSS_RECOVERY context, got %+v", plRes.GestationalElevation)
	}
	if !strings.Contains(plRes.ConfidenceOrRange, "Post-Loss Recovery") {
		t.Errorf("ConfidenceOrRange = %q, want Post-Loss Recovery formatting", plRes.ConfidenceOrRange)
	}

	// 7. Subclinical PRE_IMPLANTATION_LOSS is concealed under REALISTIC_FOG with zero elevation.
	lossAt := simTime.Add(-3 * 24 * time.Hour)
	preImpRes, err := domain.CalculateWakingHeartRate(domain.WakingHeartRateInput{
		SimTime:        simTime,
		DateOfBirth:    &dob,
		Gender:         domain.GenderFemale,
		LifecycleState: domain.LifecycleAlive,
		DiscoveryMode:  domain.DiscoveryModeRealisticFog,
		ActivePregnancy: &domain.PregnancyContext{
			StartedAtSim:           simTime.Add(-10 * 24 * time.Hour),
			ResolvedAtSim:          &lossAt,
			Outcome:                domain.PregnancyOutcomePrenatalLoss,
			LossStage:              domain.PrenatalLossPreImplantation,
			IsClinicallyRecognized: false,
		},
		HealthProfile: &domain.HealthProfileInput{
			HeartHealth:        domain.HeartHealthHealthyNormal,
			WakingHeartRateBPM: new(67.0),
		},
	})
	if err != nil {
		t.Fatalf("CalculateWakingHeartRate(pre-implantation loss) error: %v", err)
	}
	if !preImpRes.FogFiltered || preImpRes.GestationalElevation != nil {
		t.Errorf("pre-implantation loss must set fog_filtered=true and omit gestational context")
	}

	// 8. MALE characters unconditionally suppress obstetric inputs.
	maleRes, err := domain.CalculateWakingHeartRate(domain.WakingHeartRateInput{
		SimTime:         simTime,
		DateOfBirth:     &dob,
		Gender:          domain.GenderMale,
		LifecycleState:  domain.LifecycleAlive,
		DiscoveryMode:   domain.DiscoveryModeClinicalTransparent,
		ActivePregnancy: t3Preg,
		HealthProfile: &domain.HealthProfileInput{
			HeartHealth:        domain.HeartHealthHealthyNormal,
			WakingHeartRateBPM: new(66.0),
		},
	})
	if err != nil {
		t.Fatalf("CalculateWakingHeartRate(male) error: %v", err)
	}
	if maleRes.GestationalElevation != nil || maleRes.GestationalElevationRevealed {
		t.Errorf("MALE character must never expose gestational elevation")
	}
}

func TestCalculateWakingHeartRateConditioningTrendsAndLifestyle(t *testing.T) {
	t.Parallel()

	simTime := time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)
	dob := domain.SimDate{Year: 1995, Month: 11, Day: 1}

	// Endurance training -> DECREASING trend with negative projected delta.
	enduranceRes, err := domain.CalculateWakingHeartRate(domain.WakingHeartRateInput{
		SimTime:         simTime,
		DateOfBirth:     &dob,
		Gender:          domain.GenderMale,
		LifecycleState:  domain.LifecycleAlive,
		HasActiveViagra: true,
		HealthProfile: &domain.HealthProfileInput{
			HeartHealth:          domain.HeartHealthHealthyNormal,
			SleepRecoveryQuality: domain.SleepRecoveryOptimal,
			StressLevel:          domain.StressLevelLow,
		},
		TrainingState: &domain.RolePlayTrainingInput{
			CardioTrainingLevel:    domain.CardioTrainingEndurance,
			ActivityStatus:         domain.TrainingStatusActive,
			WeeklyCardioMinutes:    new(300),
			TrainingConsistencyPct: new(88.0),
			SustainedWeeks:         new(10),
		},
	})
	if err != nil {
		t.Fatalf("CalculateWakingHeartRate(endurance) error: %v", err)
	}
	if enduranceRes.WakingHRSource != domain.WakingHRSourceLifecycleTrajectory {
		t.Errorf("source = %s, want LIFECYCLE_TRAJECTORY", enduranceRes.WakingHRSource)
	}
	if enduranceRes.ConditioningTrend == nil ||
		enduranceRes.ConditioningTrend.Trend != domain.ConditioningTrendDecreasing ||
		enduranceRes.ConditioningTrend.ProjectedDeltaBPM >= 0 {
		t.Fatalf("expected DECREASING conditioning trend with negative delta, got %+v", enduranceRes.ConditioningTrend)
	}

	// Deconditioning / poor sleep + high stress -> INCREASING trend with positive delta.
	decondRes, err := domain.CalculateWakingHeartRate(domain.WakingHeartRateInput{
		SimTime:        simTime,
		DateOfBirth:    &dob,
		Gender:         domain.GenderFemale,
		LifecycleState: domain.LifecycleAlive,
		HealthProfile: &domain.HealthProfileInput{
			HeartHealth:          domain.HeartHealthHealthyNormal,
			WakingHeartRateBPM:   new(72.0),
			SleepRecoveryQuality: domain.SleepRecoveryPoor,
			StressLevel:          domain.StressLevelHigh,
		},
		TrainingState: &domain.RolePlayTrainingInput{
			CardioTrainingLevel: domain.CardioTrainingSedentary,
			ActivityStatus:      domain.TrainingStatusDeconditioning,
		},
	})
	if err != nil {
		t.Fatalf("CalculateWakingHeartRate(deconditioning) error: %v", err)
	}
	if decondRes.ConditioningTrend == nil ||
		decondRes.ConditioningTrend.Trend != domain.ConditioningTrendIncreasing ||
		decondRes.ConditioningTrend.ProjectedDeltaBPM <= 0 {
		t.Fatalf("expected INCREASING trend with positive delta, got %+v", decondRes.ConditioningTrend)
	}

	// Upstream attr-heart-health dependency provides tier and trend when snapshot omits them.
	depRes, err := domain.CalculateWakingHeartRate(domain.WakingHeartRateInput{
		SimTime:        simTime,
		DateOfBirth:    &dob,
		Gender:         domain.GenderMale,
		LifecycleState: domain.LifecycleAlive,
		HeartHealthDep: &domain.HeartHealthDependency{
			HeartHealth:         domain.HeartHealthHealthySporty,
			TrainingHRTrend:     "DECREASING",
			ExpectedMinBPM:      45,
			ExpectedMaxBPM:      59,
			TargetMidpointBPM:   52,
			HasWakingHRGuidance: true,
		},
	})
	if err != nil {
		t.Fatalf("CalculateWakingHeartRate(heart-health dep) error: %v", err)
	}
	if depRes.HeartHealth != domain.HeartHealthHealthySporty ||
		depRes.HeartHealthSource != domain.HeartHealthSourceDependency ||
		depRes.ConditioningTrend.Trend != domain.ConditioningTrendDecreasing {
		t.Errorf("unexpected dep reconciliation: tier=%s src=%s trend=%s",
			depRes.HeartHealth, depRes.HeartHealthSource, depRes.ConditioningTrend.Trend)
	}

	// Role-play training level and status matrix covering moderate/intense/light/tapering/resting/paused regimes.
	trainingCases := []struct {
		name      string
		level     domain.CardioTrainingLevel
		status    domain.TrainingActivityStatus
		wantTrend domain.ConditioningTrend
	}{
		{"moderate active lowers HR", domain.CardioTrainingModerate, domain.TrainingStatusActive, domain.ConditioningTrendDecreasing},
		{"intense active lowers HR", domain.CardioTrainingIntense, domain.TrainingStatusActive, domain.ConditioningTrendDecreasing},
		{"light tapering maintains HR", domain.CardioTrainingLight, domain.TrainingStatusTapering, domain.ConditioningTrendStable},
		{"resting preserves HR", domain.CardioTrainingModerate, domain.TrainingStatusResting, domain.ConditioningTrendStable},
		{"paused drifts upward", domain.CardioTrainingModerate, domain.TrainingStatusPaused, domain.ConditioningTrendIncreasing},
	}
	for _, tc := range trainingCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, callErr := domain.CalculateWakingHeartRate(domain.WakingHeartRateInput{
				SimTime:        simTime,
				DateOfBirth:    &dob,
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleAlive,
				TrainingState: &domain.RolePlayTrainingInput{
					CardioTrainingLevel: tc.level,
					ActivityStatus:      tc.status,
				},
			})
			if callErr != nil {
				t.Fatalf("CalculateWakingHeartRate(%s) error: %v", tc.name, callErr)
			}
			if got.HeartHealthSource != domain.HeartHealthSourceBaselineDefault {
				t.Errorf("heart health source = %s, want BASELINE_DEFAULT", got.HeartHealthSource)
			}
			if got.ConditioningTrend.Trend != tc.wantTrend {
				t.Errorf("trend = %s, want %s", got.ConditioningTrend.Trend, tc.wantTrend)
			}
		})
	}

	// Future health & training snapshots are masked; deceased caps age & seals state.
	dod := domain.SimDate{Year: 2020, Month: 11, Day: 1}
	futureTS := simTime.Add(48 * time.Hour)
	decRes, err := domain.CalculateWakingHeartRate(domain.WakingHeartRateInput{
		SimTime:        simTime,
		DateOfBirth:    &dob,
		DateOfDeath:    &dod,
		Gender:         domain.GenderMale,
		LifecycleState: domain.LifecycleDeceased,
		HealthProfile: &domain.HealthProfileInput{
			UpdatedAtSim:       &futureTS,
			HeartHealth:        domain.HeartHealthIll,
			WakingHeartRateBPM: new(112.0),
		},
		TrainingState: &domain.RolePlayTrainingInput{
			UpdatedAtSim:        &futureTS,
			CardioTrainingLevel: domain.CardioTrainingEndurance,
		},
	})
	if err != nil {
		t.Fatalf("CalculateWakingHeartRate(deceased+future) error: %v", err)
	}
	if !decRes.IsDeceased || !decRes.WakingHRCappedAtDeath || decRes.AgeYearsDecimal != 25.0 {
		t.Errorf("expected age capped at 25.0 at DOD, got dec=%v capped=%v age=%.4f",
			decRes.IsDeceased, decRes.WakingHRCappedAtDeath, decRes.AgeYearsDecimal)
	}
	if !decRes.ProfileMissing || decRes.LockState != domain.LockStateDeceasedSealed ||
		decRes.ConditioningTrend.Trend != domain.ConditioningTrendHistoricalSealed {
		t.Errorf("expected masked future profile + DECEASED_SEALED, got missing=%v lock=%s trend=%s",
			decRes.ProfileMissing, decRes.LockState, decRes.ConditioningTrend.Trend)
	}
}

func TestCalculateWakingHeartRateValidationAndConcurrentDeterminism(t *testing.T) {
	t.Parallel()

	simTime := time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC)
	dob := domain.SimDate{Year: 2000, Month: 5, Day: 1}

	invalidCases := []struct {
		name  string
		input domain.WakingHeartRateInput
	}{
		{
			name:  "zero sim time",
			input: domain.WakingHeartRateInput{Gender: domain.GenderFemale, LifecycleState: domain.LifecycleAlive, DateOfBirth: &dob},
		},
		{
			name:  "unsupported gender",
			input: domain.WakingHeartRateInput{SimTime: simTime, Gender: "OTHER", LifecycleState: domain.LifecycleAlive, DateOfBirth: &dob},
		},
		{
			name:  "alive missing date_of_birth",
			input: domain.WakingHeartRateInput{SimTime: simTime, Gender: domain.GenderMale, LifecycleState: domain.LifecycleAlive},
		},
		{
			name: "waking_heart_rate_bpm below physiological floor",
			input: domain.WakingHeartRateInput{
				SimTime: simTime, DateOfBirth: &dob, Gender: domain.GenderMale, LifecycleState: domain.LifecycleAlive,
				HealthProfile: &domain.HealthProfileInput{WakingHeartRateBPM: new(25.0)},
			},
		},
		{
			name: "waking_heart_rate_bpm above physiological ceiling",
			input: domain.WakingHeartRateInput{
				SimTime: simTime, DateOfBirth: &dob, Gender: domain.GenderFemale, LifecycleState: domain.LifecycleAlive,
				HealthProfile: &domain.HealthProfileInput{WakingHeartRateBPM: new(240.0)},
			},
		},
		{
			name: "waking_heart_rate_bpm NaN",
			input: domain.WakingHeartRateInput{
				SimTime: simTime, DateOfBirth: &dob, Gender: domain.GenderFemale, LifecycleState: domain.LifecycleAlive,
				HealthProfile: &domain.HealthProfileInput{WakingHeartRateBPM: new(math.NaN())},
			},
		},
		{
			name: "heart_health disagrees between snapshot and attr-heart-health dependency",
			input: domain.WakingHeartRateInput{
				SimTime: simTime, DateOfBirth: &dob, Gender: domain.GenderFemale, LifecycleState: domain.LifecycleAlive,
				HealthProfile:  &domain.HealthProfileInput{HeartHealth: domain.HeartHealthHealthySporty},
				HeartHealthDep: &domain.HeartHealthDependency{HeartHealth: domain.HeartHealthIll},
			},
		},
		{
			name: "attr-biological-age stage mismatch",
			input: domain.WakingHeartRateInput{
				SimTime: simTime, DateOfBirth: &dob, Gender: domain.GenderMale, LifecycleState: domain.LifecycleAlive,
				BiologicalAge: &domain.BiologicalAgeDependency{DevelopmentalStage: domain.StageChild},
			},
		},
		{
			name: "invalid training weekly minutes",
			input: domain.WakingHeartRateInput{
				SimTime: simTime, DateOfBirth: &dob, Gender: domain.GenderMale, LifecycleState: domain.LifecycleAlive,
				TrainingState: &domain.RolePlayTrainingInput{WeeklyCardioMinutes: new(9999)},
			},
		},
		{
			name: "pregnancy resolved before start",
			input: domain.WakingHeartRateInput{
				SimTime: simTime, DateOfBirth: &dob, Gender: domain.GenderFemale, LifecycleState: domain.LifecycleAlive,
				ActivePregnancy: &domain.PregnancyContext{
					StartedAtSim:  simTime.Add(-10 * 24 * time.Hour),
					ResolvedAtSim: new(simTime.Add(-20 * 24 * time.Hour)),
				},
			},
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if _, err := domain.CalculateWakingHeartRate(tc.input); !errors.Is(err, domain.ErrInvalidArgument) {
				t.Fatalf("CalculateWakingHeartRate(%s) err = %v, want ErrInvalidArgument", tc.name, err)
			}
		})
	}

	// Verify concurrent deterministic execution under -race.
	in := domain.WakingHeartRateInput{
		SimTime:        simTime,
		DateOfBirth:    &dob,
		Gender:         domain.GenderFemale,
		LifecycleState: domain.LifecycleAlive,
		DiscoveryMode:  domain.DiscoveryModeClinicalTransparent,
		HealthProfile: &domain.HealthProfileInput{
			HeartHealth:        domain.HeartHealthHealthyNormal,
			WakingHeartRateBPM: new(78.5),
		},
		ActivePregnancy: &domain.PregnancyContext{
			StartedAtSim:           simTime.Add(-20 * 7 * 24 * time.Hour),
			Outcome:                domain.PregnancyOutcomeOngoing,
			IsClinicallyRecognized: true,
		},
	}
	baseline, err := domain.CalculateWakingHeartRate(in)
	if err != nil {
		t.Fatalf("baseline error: %v", err)
	}

	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			got, callErr := domain.CalculateWakingHeartRate(in)
			if callErr != nil {
				t.Errorf("concurrent error: %v", callErr)
				return
			}
			if !reflect.DeepEqual(baseline, got) {
				t.Errorf("concurrent result diverged from deterministic baseline")
			}
		})
	}
	wg.Wait()
}
