// SPDX-License-Identifier: BSD-3-Clause

package domain_test

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/ladrost/princesspink/services/attr-weight/internal/domain"
)

func TestCalculateWeightPreBirthAndPrenatalLossHandling(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		input           domain.WeightInput
		wantStage       domain.DevelopmentalStage
		wantLifecycle   domain.LifecycleState
		wantPhase       domain.WeightPhase
		wantAgeSource   domain.AgeSource
		wantRange       string
		wantFogFiltered bool
		wantDeceased    bool
		wantLoss        bool
	}{
		{
			name: "not yet conceived returns N/A",
			input: domain.WeightInput{
				SimTime:        time.Date(2025, time.January, 10, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: new(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)),
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleConceived,
				DiscoveryMode:  domain.DiscoveryModeRealisticFog,
			},
			wantStage:     domain.StageUnspecified,
			wantLifecycle: domain.LifecycleUnconceived,
			wantPhase:     domain.WeightPhaseNotApplicable,
			wantAgeSource: domain.AgeSourceSnapshotIdentity,
			wantRange:     "Not Yet Conceived",
		},
		{
			name: "conceived under REALISTIC_FOG returns N/A with fog filter and ignores recorded weight",
			input: domain.WeightInput{
				SimTime:          time.Date(2025, time.March, 10, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim:   new(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)),
				RecordedWeightKG: new(3.2),
				Gender:           domain.GenderMale,
				LifecycleState:   domain.LifecycleConceived,
				DiscoveryMode:    domain.DiscoveryModeRealisticFog,
			},
			wantStage:       domain.StagePrenatal,
			wantLifecycle:   domain.LifecycleConceived,
			wantPhase:       domain.WeightPhasePrenatalNA,
			wantAgeSource:   domain.AgeSourceSnapshotIdentity,
			wantRange:       "Prenatal (Pre-birth)",
			wantFogFiltered: true,
		},
		{
			name: "conceived under CLINICAL_TRANSPARENT returns N/A without fog filter",
			input: domain.WeightInput{
				SimTime:        time.Date(2025, time.March, 10, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: new(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)),
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleConceived,
				DiscoveryMode:  domain.DiscoveryModeClinicalTransparent,
			},
			wantStage:     domain.StagePrenatal,
			wantLifecycle: domain.LifecycleConceived,
			wantPhase:     domain.WeightPhasePrenatalNA,
			wantAgeSource: domain.AgeSourceSnapshotIdentity,
			wantRange:     "Prenatal (Pre-birth)",
		},
		{
			name: "conceived under GM supervisory view bypasses fog filter",
			input: domain.WeightInput{
				SimTime:             time.Date(2025, time.March, 10, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim:      new(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)),
				Gender:              domain.GenderFemale,
				LifecycleState:      domain.LifecycleConceived,
				DiscoveryMode:       domain.DiscoveryModeRealisticFog,
				IsGMSupervisoryView: true,
			},
			wantStage:     domain.StagePrenatal,
			wantLifecycle: domain.LifecycleConceived,
			wantPhase:     domain.WeightPhasePrenatalNA,
			wantAgeSource: domain.AgeSourceSnapshotIdentity,
			wantRange:     "Prenatal (Pre-birth)",
		},
		{
			name: "gestating with future DOB masks birth and returns prenatal N/A",
			input: domain.WeightInput{
				SimTime:        time.Date(2025, time.June, 15, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: new(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)),
				DateOfBirth:    new(domain.SimDate{Year: 2025, Month: 12, Day: 1}),
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleGestating,
				DiscoveryMode:  domain.DiscoveryModeRealisticFog,
			},
			wantStage:     domain.StagePrenatal,
			wantLifecycle: domain.LifecycleGestating,
			wantPhase:     domain.WeightPhasePrenatalNA,
			wantAgeSource: domain.AgeSourceSnapshotIdentity,
			wantRange:     "Prenatal (Pre-birth)",
		},
		{
			name: "prenatal loss returns N/A deceased loss state",
			input: domain.WeightInput{
				SimTime:        time.Date(2025, time.June, 20, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: new(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC)),
				DateOfDeath:    new(domain.SimDate{Year: 2025, Month: 5, Day: 10}),
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleDeceased,
				DiscoveryMode:  domain.DiscoveryModeRealisticFog,
				BiologicalAge: &domain.BiologicalAgeDependency{
					DevelopmentalStage:      domain.StagePrenatal,
					EffectiveLifecycleState: domain.LifecycleDeceased,
					IsBorn:                  new(false),
					IsPrenatalLoss:          new(true),
				},
			},
			wantStage:     domain.StagePrenatal,
			wantLifecycle: domain.LifecycleDeceased,
			wantPhase:     domain.WeightPhasePrenatalNA,
			wantAgeSource: domain.AgeSourceDependencyBiologicalAge,
			wantRange:     "Prenatal (Loss)",
			wantDeceased:  true,
			wantLoss:      true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			res, err := domain.CalculateWeight(tc.input)
			if err != nil {
				t.Fatalf("CalculateWeight() unexpected error: %v", err)
			}
			if res.Applicable {
				t.Errorf("Applicable = true, want false")
			}
			if res.FormattedValue != "N/A" || res.Unit != "" {
				t.Errorf("FormattedValue/Unit = (%q, %q), want (\"N/A\", \"\")", res.FormattedValue, res.Unit)
			}
			if res.DevelopmentalStage != tc.wantStage {
				t.Errorf("DevelopmentalStage = %q, want %q", res.DevelopmentalStage, tc.wantStage)
			}
			if res.EffectiveLifecycle != tc.wantLifecycle {
				t.Errorf("EffectiveLifecycle = %q, want %q", res.EffectiveLifecycle, tc.wantLifecycle)
			}
			if res.WeightPhase != tc.wantPhase {
				t.Errorf("WeightPhase = %q, want %q", res.WeightPhase, tc.wantPhase)
			}
			if res.WeightSource != domain.WeightSourceNone || res.LockState != domain.LockStateNotApplicable {
				t.Errorf("WeightSource/LockState = (%q, %q), want (NONE, NOT_APPLICABLE)", res.WeightSource, res.LockState)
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
				t.Errorf("IsDeceased/IsPrenatalLoss = (%v, %v), want (%v, %v)",
					res.IsDeceased, res.IsPrenatalLoss, tc.wantDeceased, tc.wantLoss)
			}
			if res.ManualWeightAdjustmentAllowed || res.ReappearancePregnancyWriteWindowOpen {
				t.Errorf("expected write flags false for pre-birth character")
			}
		})
	}
}

func TestCalculateWeightLifecycleTrajectoryAndHeightCalibration(t *testing.T) {
	t.Parallel()

	dob := domain.SimDate{Year: 2000, Month: 1, Day: 1}
	tests := []struct {
		name      string
		simTime   time.Time
		gender    domain.Gender
		muscle    domain.MuscleCondition
		heightCM  *float64
		wantStage domain.DevelopmentalStage
		wantPhase domain.WeightPhase
		minKG     float64
		maxKG     float64
	}{
		{
			name:      "newborn male baseline",
			simTime:   time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC),
			gender:    domain.GenderMale,
			wantStage: domain.StageNewborn,
			wantPhase: domain.WeightPhaseInfantGrowth,
			minKG:     3.2,
			maxKG:     3.6,
		},
		{
			name:      "infant female 1 year",
			simTime:   time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC),
			gender:    domain.GenderFemale,
			wantStage: domain.StageInfant,
			wantPhase: domain.WeightPhaseInfantGrowth,
			minKG:     8.5,
			maxKG:     9.5,
		},
		{
			name:      "child male 6 years",
			simTime:   time.Date(2006, time.January, 1, 0, 0, 0, 0, time.UTC),
			gender:    domain.GenderMale,
			wantStage: domain.StageChild,
			wantPhase: domain.WeightPhaseChildhoodGrowth,
			minKG:     19.5,
			maxKG:     22.0,
		},
		{
			name:      "adolescent female 14 years",
			simTime:   time.Date(2014, time.January, 1, 0, 0, 0, 0, time.UTC),
			gender:    domain.GenderFemale,
			wantStage: domain.StageAdolescent,
			wantPhase: domain.WeightPhaseAdolescentGrowth,
			minKG:     48.0,
			maxKG:     52.0,
		},
		{
			name:      "adult male 30 years tall height-calibrated",
			simTime:   time.Date(2030, time.January, 1, 0, 0, 0, 0, time.UTC),
			gender:    domain.GenderMale,
			heightCM:  new(190.0),
			wantStage: domain.StageAdult,
			wantPhase: domain.WeightPhaseAdultBaseline,
			minKG:     80.0,
			maxKG:     88.0,
		},
		{
			name:      "adult male body builder trajectory lean mass elevation",
			simTime:   time.Date(2030, time.January, 1, 0, 0, 0, 0, time.UTC),
			gender:    domain.GenderMale,
			muscle:    domain.MuscleConditionBodyBuilder,
			wantStage: domain.StageAdult,
			wantPhase: domain.WeightPhaseAdultBaseline,
			minKG:     80.0,
			maxKG:     86.0,
		},
		{
			name:      "elder female 80 years sarcopenic trend",
			simTime:   time.Date(2080, time.January, 1, 0, 0, 0, 0, time.UTC),
			gender:    domain.GenderFemale,
			wantStage: domain.StageElder,
			wantPhase: domain.WeightPhaseElderTrend,
			minKG:     53.0,
			maxKG:     57.0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			res, err := domain.CalculateWeight(domain.WeightInput{
				SimTime:          tc.simTime,
				DateOfBirth:      &dob,
				RecordedHeightCM: tc.heightCM,
				Gender:           tc.gender,
				LifecycleState:   domain.LifecycleAlive,
				MuscleCondition:  tc.muscle,
			})
			if err != nil {
				t.Fatalf("CalculateWeight() error: %v", err)
			}
			if !res.Applicable || res.Unit != domain.UnitKG {
				t.Fatalf("expected applicable kg result, got %+v", res)
			}
			if res.DevelopmentalStage != tc.wantStage || res.WeightPhase != tc.wantPhase {
				t.Errorf("stage/phase = (%q, %q), want (%q, %q)", res.DevelopmentalStage, res.WeightPhase, tc.wantStage, tc.wantPhase)
			}
			if res.WeightSource != domain.WeightSourceLifecycleTrajectory {
				t.Errorf("WeightSource = %q, want LIFECYCLE_TRAJECTORY", res.WeightSource)
			}
			if res.WeightKG < tc.minKG || res.WeightKG > tc.maxKG {
				t.Errorf("WeightKG = %.1f, want in [%.1f, %.1f]", res.WeightKG, tc.minKG, tc.maxKG)
			}
			if res.LockState != domain.LockStateLivePrimaryMutable || !res.ManualWeightAdjustmentAllowed {
				t.Errorf("expected LIVE_PRIMARY_MUTABLE, got lock=%q manual=%v", res.LockState, res.ManualWeightAdjustmentAllowed)
			}
			if tc.heightCM != nil && !res.HeightCalibrated {
				t.Errorf("expected HeightCalibrated=true when adult height is known")
			}
		})
	}
}

func TestCalculateWeightGestationalAndRecoveryPhases(t *testing.T) {
	t.Parallel()

	dob := domain.SimDate{Year: 1995, Month: 4, Day: 10}
	pregStart := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)

	t.Run("singleton Trimester 1, 2, 3 gestational weight gain progresses monotonically", func(t *testing.T) {
		t.Parallel()

		weeks := []struct {
			offsetDays int
			wantTrim   int32
		}{
			{offsetDays: 63, wantTrim: 1},  // 9 weeks
			{offsetDays: 168, wantTrim: 2}, // 24 weeks
			{offsetDays: 266, wantTrim: 3}, // 38 weeks
		}

		prevDelta := -1.0
		for _, w := range weeks {
			simTime := pregStart.AddDate(0, 0, w.offsetDays)
			res, err := domain.CalculateWeight(domain.WeightInput{
				SimTime:          simTime,
				DateOfBirth:      &dob,
				RecordedHeightCM: new(165.0),
				Gender:           domain.GenderFemale,
				LifecycleState:   domain.LifecycleAlive,
				DiscoveryMode:    domain.DiscoveryModeRealisticFog,
				ActivePregnancy: &domain.PregnancyContext{
					PregnancyID:            "01950000-0000-7000-8000-000000000001",
					StartedAtSim:           pregStart,
					Outcome:                domain.PregnancyOutcomeOngoing,
					IsClinicallyRecognized: true,
				},
			})
			if err != nil {
				t.Fatalf("CalculateWeight(day %d): %v", w.offsetDays, err)
			}
			if res.WeightPhase != domain.WeightPhaseGestationalGain || !res.GestationalAttributionRevealed || res.Gestational == nil {
				t.Fatalf("day %d: expected revealed GESTATIONAL_GAIN, got phase=%q gest=%+v", w.offsetDays, res.WeightPhase, res.Gestational)
			}
			if res.FogFiltered {
				t.Errorf("day %d: clinically recognized pregnancy should not be fog-filtered", w.offsetDays)
			}
			if res.Gestational.Trimester != w.wantTrim {
				t.Errorf("day %d: Trimester = %d, want %d", w.offsetDays, res.Gestational.Trimester, w.wantTrim)
			}
			if res.Gestational.GestationalDeltaKG <= prevDelta {
				t.Errorf("day %d: delta %.1f did not increase over %.1f", w.offsetDays, res.Gestational.GestationalDeltaKG, prevDelta)
			}
			prevDelta = res.Gestational.GestationalDeltaKG
		}
	})

	t.Run("multiple gestation produces larger gestational delta than singleton", func(t *testing.T) {
		t.Parallel()

		simTime := pregStart.AddDate(0, 0, 224) // 32 weeks
		singleRes, err := domain.CalculateWeight(domain.WeightInput{
			SimTime:          simTime,
			DateOfBirth:      &dob,
			RecordedWeightKG: new(72.0),
			RecordedHeightCM: new(165.0),
			Gender:           domain.GenderFemale,
			LifecycleState:   domain.LifecycleAlive,
			DiscoveryMode:    domain.DiscoveryModeClinicalTransparent,
			ActivePregnancy: &domain.PregnancyContext{
				StartedAtSim:           pregStart,
				Outcome:                domain.PregnancyOutcomeOngoing,
				IsClinicallyRecognized: true,
			},
		})
		if err != nil {
			t.Fatalf("singleton error: %v", err)
		}
		twinRes, err := domain.CalculateWeight(domain.WeightInput{
			SimTime:          simTime,
			DateOfBirth:      &dob,
			RecordedWeightKG: new(77.0),
			RecordedHeightCM: new(165.0),
			Gender:           domain.GenderFemale,
			LifecycleState:   domain.LifecycleAlive,
			DiscoveryMode:    domain.DiscoveryModeClinicalTransparent,
			ActivePregnancy: &domain.PregnancyContext{
				StartedAtSim:           pregStart,
				Outcome:                domain.PregnancyOutcomeOngoing,
				IsClinicallyRecognized: true,
				IsMultipleGestation:    true,
			},
		})
		if err != nil {
			t.Fatalf("twin error: %v", err)
		}
		if twinRes.Gestational.GestationalDeltaKG <= singleRes.Gestational.GestationalDeltaKG {
			t.Fatalf("expected twin delta %.1f > singleton delta %.1f",
				twinRes.Gestational.GestationalDeltaKG, singleRes.Gestational.GestationalDeltaKG)
		}
		if !strings.Contains(twinRes.SummaryLine, "multiple-gestation delta") {
			t.Errorf("expected multiple-gestation summary cue, got %q", twinRes.SummaryLine)
		}
	})

	t.Run("postpartum recovery decays smoothly and converges to baseline at recovery_end_sim", func(t *testing.T) {
		t.Parallel()

		delivery := pregStart.AddDate(0, 0, 280)
		recoveryEnd := delivery.AddDate(0, 0, 84) // 12 weeks postpartum
		preg := &domain.PregnancyContext{
			StartedAtSim:           pregStart,
			ResolvedAtSim:          &delivery,
			RecoveryEndSim:         &recoveryEnd,
			Outcome:                domain.PregnancyOutcomeLiveBirth,
			IsClinicallyRecognized: true,
		}

		earlyRes, err := domain.CalculateWeight(domain.WeightInput{
			SimTime:          delivery.AddDate(0, 0, 7),
			DateOfBirth:      &dob,
			RecordedHeightCM: new(165.0),
			Gender:           domain.GenderFemale,
			LifecycleState:   domain.LifecycleAlive,
			DiscoveryMode:    domain.DiscoveryModeRealisticFog,
			ActivePregnancy:  preg,
		})
		if err != nil {
			t.Fatalf("early postpartum error: %v", err)
		}
		lateRes, err := domain.CalculateWeight(domain.WeightInput{
			SimTime:          delivery.AddDate(0, 0, 70),
			DateOfBirth:      &dob,
			RecordedHeightCM: new(165.0),
			Gender:           domain.GenderFemale,
			LifecycleState:   domain.LifecycleAlive,
			DiscoveryMode:    domain.DiscoveryModeRealisticFog,
			ActivePregnancy:  preg,
		})
		if err != nil {
			t.Fatalf("late postpartum error: %v", err)
		}
		doneRes, err := domain.CalculateWeight(domain.WeightInput{
			SimTime:          recoveryEnd,
			DateOfBirth:      &dob,
			RecordedHeightCM: new(165.0),
			Gender:           domain.GenderFemale,
			LifecycleState:   domain.LifecycleAlive,
			DiscoveryMode:    domain.DiscoveryModeRealisticFog,
			ActivePregnancy:  preg,
		})
		if err != nil {
			t.Fatalf("post-recovery error: %v", err)
		}

		if earlyRes.WeightPhase != domain.WeightPhasePostpartumRecovery || lateRes.WeightPhase != domain.WeightPhasePostpartumRecovery {
			t.Fatalf("expected POSTPARTUM_RECOVERY phases, got %q and %q", earlyRes.WeightPhase, lateRes.WeightPhase)
		}
		if earlyRes.Gestational.GestationalDeltaKG <= lateRes.Gestational.GestationalDeltaKG {
			t.Errorf("expected postpartum residual delta decay: early=%.1f late=%.1f",
				earlyRes.Gestational.GestationalDeltaKG, lateRes.Gestational.GestationalDeltaKG)
		}
		if doneRes.WeightPhase != domain.WeightPhaseAdultBaseline || doneRes.Gestational != nil {
			t.Errorf("expected return to ADULT_BASELINE after recovery_end_sim, got phase=%q gest=%+v",
				doneRes.WeightPhase, doneRes.Gestational)
		}
	})

	t.Run("post-loss recovery scales by loss stage and masks future resolution", func(t *testing.T) {
		t.Parallel()

		lossAt := pregStart.AddDate(0, 0, 140) // 20 weeks (late miscarriage)
		recoveryEnd := lossAt.AddDate(0, 0, 42)
		preg := &domain.PregnancyContext{
			StartedAtSim:           pregStart,
			ResolvedAtSim:          &lossAt,
			RecoveryEndSim:         &recoveryEnd,
			Outcome:                domain.PregnancyOutcomePrenatalLoss,
			LossStage:              domain.PrenatalLossLateMiscarriage,
			IsClinicallyRecognized: true,
		}

		// Query BEFORE lossAt: future loss must be masked as ONGOING gestation.
		beforeLoss, err := domain.CalculateWeight(domain.WeightInput{
			SimTime:          pregStart.AddDate(0, 0, 120),
			DateOfBirth:      &dob,
			RecordedWeightKG: new(65.0),
			Gender:           domain.GenderFemale,
			LifecycleState:   domain.LifecycleAlive,
			DiscoveryMode:    domain.DiscoveryModeRealisticFog,
			ActivePregnancy:  preg,
		})
		if err != nil {
			t.Fatalf("beforeLoss error: %v", err)
		}
		if beforeLoss.WeightPhase != domain.WeightPhaseGestationalGain || beforeLoss.Gestational.Outcome != domain.PregnancyOutcomeOngoing {
			t.Fatalf("future prenatal loss leaked: phase=%q outcome=%q", beforeLoss.WeightPhase, beforeLoss.Gestational.Outcome)
		}

		// Query DURING post-loss recovery.
		duringLossRec, err := domain.CalculateWeight(domain.WeightInput{
			SimTime:          lossAt.AddDate(0, 0, 7),
			DateOfBirth:      &dob,
			RecordedWeightKG: new(63.0),
			Gender:           domain.GenderFemale,
			LifecycleState:   domain.LifecycleAlive,
			DiscoveryMode:    domain.DiscoveryModeRealisticFog,
			ObstetricHistory: []domain.PregnancyContext{*preg},
		})
		if err != nil {
			t.Fatalf("duringLossRec error: %v", err)
		}
		if duringLossRec.WeightPhase != domain.WeightPhasePostLossRecovery || duringLossRec.Gestational == nil {
			t.Fatalf("expected POST_LOSS_RECOVERY, got phase=%q gest=%+v", duringLossRec.WeightPhase, duringLossRec.Gestational)
		}
		if duringLossRec.Gestational.LossStage != domain.PrenatalLossLateMiscarriage || duringLossRec.Gestational.GestationalDeltaKG <= 0 {
			t.Errorf("unexpected post-loss context: %+v", duringLossRec.Gestational)
		}
	})

	t.Run("male characters strictly suppress all obstetric context", func(t *testing.T) {
		t.Parallel()

		res, err := domain.CalculateWeight(domain.WeightInput{
			SimTime:          pregStart.AddDate(0, 0, 140),
			DateOfBirth:      &dob,
			RecordedWeightKG: new(74.0),
			Gender:           domain.GenderMale,
			LifecycleState:   domain.LifecycleAlive,
			DiscoveryMode:    domain.DiscoveryModeClinicalTransparent,
			ActivePregnancy: &domain.PregnancyContext{
				StartedAtSim:           pregStart,
				Outcome:                domain.PregnancyOutcomeOngoing,
				IsClinicallyRecognized: true,
			},
		})
		if err != nil {
			t.Fatalf("male weight error: %v", err)
		}
		if res.Gestational != nil || res.GestationalAttributionRevealed || res.WeightPhase != domain.WeightPhaseAdultBaseline {
			t.Fatalf("expected obstetric context suppressed for male, got phase=%q gest=%+v", res.WeightPhase, res.Gestational)
		}
	})
}

func TestCalculateWeightRealisticFogAntiSpoilerFiltering(t *testing.T) {
	t.Parallel()

	dob := domain.SimDate{Year: 1998, Month: 6, Day: 1}
	pregStart := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)
	simTime := pregStart.AddDate(0, 0, 42) // 6 weeks, unconfirmed

	// Compare a non-pregnant female and an unconfirmed-pregnant REPLAY_IMMUTABLE
	// female with the exact same scale reading under REALISTIC_FOG.
	baselineNonPreg, err := domain.CalculateWeight(domain.WeightInput{
		SimTime:           simTime,
		DateOfBirth:       &dob,
		RecordedWeightKG:  new(61.4),
		RecordedHeightCM:  new(165.0),
		Gender:            domain.GenderFemale,
		LifecycleState:    domain.LifecycleAlive,
		DiscoveryMode:     domain.DiscoveryModeRealisticFog,
		SimulationMode:    domain.SimulationModeReplayImmutable,
		IsImmutableReplay: true,
	})
	if err != nil {
		t.Fatalf("baselineNonPreg error: %v", err)
	}

	unconfirmedReappInput := domain.WeightInput{
		SimTime:                       simTime,
		DateOfBirth:                   &dob,
		RecordedWeightKG:              new(61.4),
		RecordedHeightCM:              new(165.0),
		Gender:                        domain.GenderFemale,
		LifecycleState:                domain.LifecycleAlive,
		DiscoveryMode:                 domain.DiscoveryModeRealisticFog,
		SimulationMode:                domain.SimulationModeReplayImmutable,
		IsImmutableReplay:             true,
		ActiveReappearancePregnancyID: "01950000-0000-7000-8000-000000000099",
		ActivePregnancy: &domain.PregnancyContext{
			PregnancyID:             "01950000-0000-7000-8000-000000000099",
			StartedAtSim:            pregStart,
			Outcome:                 domain.PregnancyOutcomeOngoing,
			IsClinicallyRecognized:  false,
			IsReappearancePregnancy: true,
		},
	}

	fogRes, err := domain.CalculateWeight(unconfirmedReappInput)
	if err != nil {
		t.Fatalf("fogRes error: %v", err)
	}
	if !fogRes.FogFiltered {
		t.Errorf("expected FogFiltered=true for unconfirmed pregnancy under REALISTIC_FOG")
	}
	if fogRes.Gestational != nil || fogRes.GestationalAttributionRevealed {
		t.Fatalf("unconfirmed pregnancy leaked Gestational context under REALISTIC_FOG: %+v", fogRes.Gestational)
	}
	// Player-visible fields must be 100% indistinguishable from the non-pregnant baseline.
	if fogRes.FormattedValue != baselineNonPreg.FormattedValue ||
		fogRes.ConfidenceOrRange != baselineNonPreg.ConfidenceOrRange ||
		fogRes.SummaryLine != baselineNonPreg.SummaryLine ||
		fogRes.WeightPhase != baselineNonPreg.WeightPhase ||
		fogRes.LockState != baselineNonPreg.LockState ||
		fogRes.ReappearancePregnancyWriteWindowOpen ||
		fogRes.ZScore != baselineNonPreg.ZScore ||
		fogRes.WeightPercentile != baselineNonPreg.WeightPercentile {
		t.Fatalf("REALISTIC_FOG spoiler detected!\n  fog:  %+v\n  base: %+v", fogRes, baselineNonPreg)
	}
	if fogRes.LockState != domain.LockStateReplayImmutableSealed {
		t.Errorf("unconfirmed reappearance pregnancy leaked lock state %q, want REPLAY_IMMUTABLE_SEALED", fogRes.LockState)
	}

	// Same input under CLINICAL_TRANSPARENT reveals gestational delta and §2.8.3 lock state.
	clinInput := unconfirmedReappInput
	clinInput.DiscoveryMode = domain.DiscoveryModeClinicalTransparent
	clinRes, err := domain.CalculateWeight(clinInput)
	if err != nil {
		t.Fatalf("clinRes error: %v", err)
	}
	if clinRes.FogFiltered || !clinRes.GestationalAttributionRevealed || clinRes.Gestational == nil {
		t.Fatalf("expected CLINICAL_TRANSPARENT reveal, got fog=%v revealed=%v gest=%+v",
			clinRes.FogFiltered, clinRes.GestationalAttributionRevealed, clinRes.Gestational)
	}
	if clinRes.LockState != domain.LockStateReplayImmutablePregnancyMutable || !clinRes.ReappearancePregnancyWriteWindowOpen || clinRes.ManualWeightAdjustmentAllowed {
		t.Errorf("unexpected CLINICAL_TRANSPARENT reappearance lock state: lock=%q reappOpen=%v manual=%v",
			clinRes.LockState, clinRes.ReappearancePregnancyWriteWindowOpen, clinRes.ManualWeightAdjustmentAllowed)
	}

	// Same input under REALISTIC_FOG + GM supervisory view also reveals gestational delta.
	gmInput := unconfirmedReappInput
	gmInput.IsGMSupervisoryView = true
	gmRes, err := domain.CalculateWeight(gmInput)
	if err != nil {
		t.Fatalf("gmRes error: %v", err)
	}
	if gmRes.FogFiltered || !gmRes.GestationalAttributionRevealed || gmRes.WeightPhase != domain.WeightPhaseGestationalGain {
		t.Fatalf("expected GM supervisory reveal, got fog=%v revealed=%v phase=%q",
			gmRes.FogFiltered, gmRes.GestationalAttributionRevealed, gmRes.WeightPhase)
	}

	// Subclinical PRE_IMPLANTATION_LOSS is always filtered under REALISTIC_FOG (even if flagged recognized).
	lossAt := pregStart.AddDate(0, 0, 10)
	recEnd := lossAt.AddDate(0, 0, 14)
	preImpRes, err := domain.CalculateWeight(domain.WeightInput{
		SimTime:          lossAt.AddDate(0, 0, 3),
		DateOfBirth:      &dob,
		RecordedWeightKG: new(60.0),
		Gender:           domain.GenderFemale,
		LifecycleState:   domain.LifecycleAlive,
		DiscoveryMode:    domain.DiscoveryModeRealisticFog,
		ActivePregnancy: &domain.PregnancyContext{
			StartedAtSim:           pregStart,
			ResolvedAtSim:          &lossAt,
			RecoveryEndSim:         &recEnd,
			Outcome:                domain.PregnancyOutcomePrenatalLoss,
			LossStage:              domain.PrenatalLossPreImplantation,
			IsClinicallyRecognized: true,
		},
	})
	if err != nil {
		t.Fatalf("preImpRes error: %v", err)
	}
	if !preImpRes.FogFiltered || preImpRes.Gestational != nil || preImpRes.WeightPhase != domain.WeightPhaseAdultBaseline {
		t.Fatalf("PRE_IMPLANTATION_LOSS leaked under REALISTIC_FOG: %+v", preImpRes)
	}

	// Cycle phase pregnancy cue without ActivePregnancy sets FogFiltered without spoiling phase.
	cycleHintRes, err := domain.CalculateWeight(domain.WeightInput{
		SimTime:                           simTime,
		DateOfBirth:                       &dob,
		RecordedWeightKG:                  new(60.0),
		Gender:                            domain.GenderFemale,
		LifecycleState:                    domain.LifecycleAlive,
		DiscoveryMode:                     domain.DiscoveryModeRealisticFog,
		FemaleCyclePhaseIndicatesPregnant: true,
	})
	if err != nil {
		t.Fatalf("cycleHintRes error: %v", err)
	}
	if !cycleHintRes.FogFiltered || cycleHintRes.WeightPhase != domain.WeightPhaseAdultBaseline || cycleHintRes.Gestational != nil {
		t.Fatalf("unexpected cycle hint handling: %+v", cycleHintRes)
	}
}

func TestCalculateWeightGMAdjustmentProvenanceAndReplayLockState(t *testing.T) {
	t.Parallel()

	dob := domain.SimDate{Year: 1990, Month: 5, Day: 15}
	adjTime := time.Date(2025, time.June, 1, 12, 0, 0, 0, time.UTC)

	t.Run("active LIVE_PRIMARY GM weight adjustment sets GM_WEIGHT_ADJUSTMENT source and provenance", func(t *testing.T) {
		t.Parallel()

		res, err := domain.CalculateWeight(domain.WeightInput{
			SimTime:                 adjTime.Add(24 * time.Hour),
			DateOfBirth:             &dob,
			RecordedWeightKG:        new(76.5),
			AnthropometricUpdatedAt: &adjTime,
			Gender:                  domain.GenderMale,
			LifecycleState:          domain.LifecycleAlive,
			SimulationMode:          domain.SimulationModeLivePrimary,
			WeightAdjustment: &domain.WeightAdjustmentInput{
				AdjustedAtSim:        adjTime,
				AdjustmentID:         "01950000-0000-7000-8000-000000000011",
				GroupID:              "01950000-0000-7000-8000-000000000022",
				AdjustedByGMID:       "01950000-0000-7000-8000-000000000033",
				Reason:               "Extended winter expedition nutrition arc",
				OriginSimulationMode: domain.SimulationModeLivePrimary,
				PreviousWeightKG:     73.0,
				NewWeightKG:          76.5,
				AdjustmentCount:      2,
			},
		})
		if err != nil {
			t.Fatalf("CalculateWeight() error: %v", err)
		}
		if res.WeightSource != domain.WeightSourceGMAdjustment || !res.HasGMAdjustment || res.GMAdjustment == nil {
			t.Fatalf("expected active GM_WEIGHT_ADJUSTMENT provenance, got src=%q adj=%+v", res.WeightSource, res.GMAdjustment)
		}
		if res.GMAdjustment.ChangeSource != domain.WeightAdjustmentChangeSource {
			t.Errorf("ChangeSource = %q, want %q", res.GMAdjustment.ChangeSource, domain.WeightAdjustmentChangeSource)
		}
		if res.GMAdjustment.DeltaKG != 3.5 || math.Abs(res.GMAdjustment.DeltaPct-4.8) > 0.1 {
			t.Errorf("unexpected delta: kg=%.1f pct=%.1f", res.GMAdjustment.DeltaKG, res.GMAdjustment.DeltaPct)
		}
		if !res.GMAdjustment.ActiveAtSimTick || res.GMAdjustment.SupersededByLaterTick || res.GMAdjustment.LockedByReplayImmutable {
			t.Errorf("unexpected marker flags: %+v", res.GMAdjustment)
		}
		if res.LockState != domain.LockStateLivePrimaryMutable || !res.ManualWeightAdjustmentAllowed {
			t.Errorf("expected LIVE_PRIMARY_MUTABLE, got lock=%q manual=%v", res.LockState, res.ManualWeightAdjustmentAllowed)
		}
		if !strings.Contains(res.SummaryLine, "audited LIVE_PRIMARY GM weight adjustment (+3.5 kg)") {
			t.Errorf("missing provenance cue in SummaryLine: %q", res.SummaryLine)
		}
	})

	t.Run("historical GM adjustment under REPLAY_IMMUTABLE stays read-only and superseded when later ledger changed", func(t *testing.T) {
		t.Parallel()

		laterTick := adjTime.AddDate(0, 2, 0)
		res, err := domain.CalculateWeight(domain.WeightInput{
			SimTime:                 laterTick,
			DateOfBirth:             &dob,
			RecordedWeightKG:        new(74.0),
			AnthropometricUpdatedAt: &laterTick,
			Gender:                  domain.GenderMale,
			LifecycleState:          domain.LifecycleAlive,
			SimulationMode:          domain.SimulationModeReplayImmutable,
			IsImmutableReplay:       true,
			WeightAdjustment: &domain.WeightAdjustmentInput{
				AdjustedAtSim:    adjTime,
				PreviousWeightKG: 73.0,
				NewWeightKG:      76.5,
				Reason:           "Campaign training arc",
			},
		})
		if err != nil {
			t.Fatalf("CalculateWeight() error: %v", err)
		}
		if res.WeightSource != domain.WeightSourceCanonicalLedger || !res.HasGMAdjustment || res.GMAdjustment == nil {
			t.Fatalf("expected superseded CANONICAL_LEDGER with historical provenance, got src=%q adj=%+v", res.WeightSource, res.GMAdjustment)
		}
		if res.GMAdjustment.ActiveAtSimTick || !res.GMAdjustment.SupersededByLaterTick || !res.GMAdjustment.LockedByReplayImmutable {
			t.Errorf("unexpected superseded/locked flags: %+v", res.GMAdjustment)
		}
		if res.LockState != domain.LockStateReplayImmutableSealed || res.ManualWeightAdjustmentAllowed {
			t.Errorf("expected REPLAY_IMMUTABLE_SEALED with manual=false, got lock=%q manual=%v", res.LockState, res.ManualWeightAdjustmentAllowed)
		}
		if !strings.Contains(res.SummaryLine, "REPLAY_IMMUTABLE (manual adjustments locked)") {
			t.Errorf("missing lock cue in SummaryLine: %q", res.SummaryLine)
		}
	})

	t.Run("future GM adjustment and future ledger timestamp are masked cleanly", func(t *testing.T) {
		t.Parallel()

		simTime := time.Date(2025, time.May, 1, 0, 0, 0, 0, time.UTC)
		futureTime := time.Date(2025, time.August, 1, 0, 0, 0, 0, time.UTC)
		res, err := domain.CalculateWeight(domain.WeightInput{
			SimTime:                 simTime,
			DateOfBirth:             &dob,
			RecordedWeightKG:        new(95.0),
			AnthropometricUpdatedAt: &futureTime,
			Gender:                  domain.GenderMale,
			LifecycleState:          domain.LifecycleAlive,
			WeightAdjustment: &domain.WeightAdjustmentInput{
				AdjustedAtSim:    futureTime,
				PreviousWeightKG: 73.0,
				NewWeightKG:      95.0,
			},
		})
		if err != nil {
			t.Fatalf("CalculateWeight() error: %v", err)
		}
		if res.HasGMAdjustment || res.GMAdjustment != nil {
			t.Errorf("future GM adjustment leaked at earlier sim_tick: %+v", res.GMAdjustment)
		}
		if res.WeightSource != domain.WeightSourceLifecycleTrajectory || res.WeightKG >= 85.0 {
			t.Errorf("future ledger weight leaked: src=%q weight=%.1f", res.WeightSource, res.WeightKG)
		}
	})

	t.Run("post-birth deceased caps age and seals lock state", func(t *testing.T) {
		t.Parallel()

		res, err := domain.CalculateWeight(domain.WeightInput{
			SimTime:          time.Date(2090, time.January, 1, 0, 0, 0, 0, time.UTC),
			DateOfBirth:      &dob,
			DateOfDeath:      new(domain.SimDate{Year: 2060, Month: 5, Day: 15}),
			RecordedWeightKG: new(68.2),
			Gender:           domain.GenderMale,
			LifecycleState:   domain.LifecycleDeceased,
		})
		if err != nil {
			t.Fatalf("CalculateWeight(deceased) error: %v", err)
		}
		if !res.IsDeceased || !res.WeightCappedAtDeath || res.WeightPhase != domain.WeightPhaseDeceasedFinal {
			t.Fatalf("expected DECEASED_FINAL capped state, got %+v", res)
		}
		if res.LockState != domain.LockStateDeceasedSealed || res.ManualWeightAdjustmentAllowed {
			t.Errorf("expected DECEASED_SEALED, got %q", res.LockState)
		}
		if math.Abs(res.AgeYearsDecimal-70.0) > 0.01 {
			t.Errorf("AgeYearsDecimal = %.2f, want 70.00 capped at date_of_death", res.AgeYearsDecimal)
		}
	})
}

func TestCalculateWeightValidationAndDependencyChecks(t *testing.T) {
	t.Parallel()

	dob := domain.SimDate{Year: 2000, Month: 1, Day: 1}
	simTime := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)

	t.Run("valid attr-biological-age and attr-height dependencies integrate cleanly", func(t *testing.T) {
		t.Parallel()

		res, err := domain.CalculateWeight(domain.WeightInput{
			SimTime:          simTime,
			DateOfBirth:      &dob,
			RecordedWeightKG: new(64.0),
			Gender:           domain.GenderFemale,
			LifecycleState:   domain.LifecycleAlive,
			BiologicalAge: &domain.BiologicalAgeDependency{
				DevelopmentalStage:      domain.StageAdult,
				EffectiveLifecycleState: domain.LifecycleAlive,
				AgeYearsDecimal:         new(25.0),
				IsBorn:                  new(true),
				IsDeceased:              new(false),
				IsPrenatalLoss:          new(false),
			},
			HeightDependency: &domain.HeightDependency{
				HeightCM: new(168.0),
			},
		})
		if err != nil {
			t.Fatalf("CalculateWeight() error: %v", err)
		}
		if res.AgeSource != domain.AgeSourceDependencyBiologicalAge || !res.HeightCalibrated || res.ReferenceHeightCM == nil || *res.ReferenceHeightCM != 168.0 {
			t.Fatalf("expected dependency integration, got ageSrc=%q calibrated=%v refH=%v",
				res.AgeSource, res.HeightCalibrated, res.ReferenceHeightCM)
		}
	})

	badInputs := []struct {
		name string
		in   domain.WeightInput
	}{
		{
			name: "zero sim time",
			in:   domain.WeightInput{Gender: domain.GenderMale, LifecycleState: domain.LifecycleAlive, DateOfBirth: &dob},
		},
		{
			name: "invalid gender",
			in:   domain.WeightInput{SimTime: simTime, Gender: "OTHER", LifecycleState: domain.LifecycleAlive, DateOfBirth: &dob},
		},
		{
			name: "invalid lifecycle state",
			in:   domain.WeightInput{SimTime: simTime, Gender: domain.GenderMale, LifecycleState: "UNKNOWN"},
		},
		{
			name: "ALIVE without DOB",
			in:   domain.WeightInput{SimTime: simTime, Gender: domain.GenderMale, LifecycleState: domain.LifecycleAlive},
		},
		{
			name: "DECEASED without DOD",
			in:   domain.WeightInput{SimTime: simTime, Gender: domain.GenderMale, LifecycleState: domain.LifecycleDeceased, DateOfBirth: &dob},
		},
		{
			name: "DOD before DOB",
			in: domain.WeightInput{
				SimTime:        simTime,
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleDeceased,
				DateOfBirth:    &dob,
				DateOfDeath:    new(domain.SimDate{Year: 1999, Month: 12, Day: 31}),
			},
		},
		{
			name: "weight NaN",
			in: domain.WeightInput{
				SimTime:          simTime,
				Gender:           domain.GenderMale,
				LifecycleState:   domain.LifecycleAlive,
				DateOfBirth:      &dob,
				RecordedWeightKG: new(math.NaN()),
			},
		},
		{
			name: "weight exceeds 350 kg",
			in: domain.WeightInput{
				SimTime:          simTime,
				Gender:           domain.GenderMale,
				LifecycleState:   domain.LifecycleAlive,
				DateOfBirth:      &dob,
				RecordedWeightKG: new(350.5),
			},
		},
		{
			name: "GM adjustment claiming REPLAY_IMMUTABLE origin rejected",
			in: domain.WeightInput{
				SimTime:        simTime,
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleAlive,
				DateOfBirth:    &dob,
				WeightAdjustment: &domain.WeightAdjustmentInput{
					AdjustedAtSim:        simTime,
					PreviousWeightKG:     70.0,
					NewWeightKG:          72.0,
					OriginSimulationMode: domain.SimulationModeReplayImmutable,
				},
			},
		},
		{
			name: "GM adjustment with invalid control character in reason rejected",
			in: domain.WeightInput{
				SimTime:        simTime,
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleAlive,
				DateOfBirth:    &dob,
				WeightAdjustment: &domain.WeightAdjustmentInput{
					AdjustedAtSim:    simTime,
					PreviousWeightKG: 70.0,
					NewWeightKG:      72.0,
					Reason:           "bad\x00reason",
				},
			},
		},
		{
			name: "pregnancy resolved before started rejected",
			in: domain.WeightInput{
				SimTime:        simTime,
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleAlive,
				DateOfBirth:    &dob,
				ActivePregnancy: &domain.PregnancyContext{
					StartedAtSim:  time.Date(2024, time.June, 1, 0, 0, 0, 0, time.UTC),
					ResolvedAtSim: new(time.Date(2024, time.May, 1, 0, 0, 0, 0, time.UTC)),
					Outcome:       domain.PregnancyOutcomeLiveBirth,
				},
			},
		},
		{
			name: "contradictory biological-age stage rejected",
			in: domain.WeightInput{
				SimTime:        simTime,
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleAlive,
				DateOfBirth:    &dob,
				BiologicalAge: &domain.BiologicalAgeDependency{
					DevelopmentalStage: domain.StageChild,
				},
			},
		},
		{
			name: "divergent biological-age decimal rejected",
			in: domain.WeightInput{
				SimTime:        simTime,
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleAlive,
				DateOfBirth:    &dob,
				BiologicalAge: &domain.BiologicalAgeDependency{
					AgeYearsDecimal: new(31.0),
				},
			},
		},
		{
			name: "attr-height out of range rejected",
			in: domain.WeightInput{
				SimTime:          simTime,
				Gender:           domain.GenderFemale,
				LifecycleState:   domain.LifecycleAlive,
				DateOfBirth:      &dob,
				HeightDependency: &domain.HeightDependency{HeightCM: new(310.0)},
			},
		},
	}

	for _, tc := range badInputs {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if _, err := domain.CalculateWeight(tc.in); !errors.Is(err, domain.ErrInvalidArgument) {
				t.Fatalf("CalculateWeight(%s) err = %v, want ErrInvalidArgument", tc.name, err)
			}
		})
	}
}

func TestCalculateWeightBandsAndLockStates(t *testing.T) {
	t.Parallel()

	dob := domain.SimDate{Year: 1995, Month: 1, Day: 1}
	simTime := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)

	bandTests := []struct {
		weightKG float64
		wantBand domain.WeightBand
	}{
		{weightKG: 48.0, wantBand: domain.WeightBandVeryLow},
		{weightKG: 60.0, wantBand: domain.WeightBandLow},
		{weightKG: 72.5, wantBand: domain.WeightBandAverage},
		{weightKG: 88.0, wantBand: domain.WeightBandHigh},
		{weightKG: 105.0, wantBand: domain.WeightBandVeryHigh},
	}
	for _, bt := range bandTests {
		res, err := domain.CalculateWeight(domain.WeightInput{
			SimTime:          simTime,
			DateOfBirth:      &dob,
			RecordedWeightKG: new(bt.weightKG),
			Gender:           domain.GenderMale,
			LifecycleState:   domain.LifecycleAlive,
		})
		if err != nil {
			t.Fatalf("CalculateWeight(%.1f kg): %v", bt.weightKG, err)
		}
		if res.WeightBand != bt.wantBand {
			t.Errorf("weight %.1f kg -> band %q (pct=%.1f), want %q", bt.weightKG, res.WeightBand, res.WeightPercentile, bt.wantBand)
		}
	}

	pregStart := time.Date(2024, time.August, 1, 0, 0, 0, 0, time.UTC)
	lockTests := []struct {
		name     string
		in       domain.WeightInput
		wantLock domain.WeightLockState
	}{
		{
			name: "prenatal not applicable",
			in: domain.WeightInput{
				SimTime:        simTime,
				ConceivedAtSim: new(pregStart),
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleGestating,
			},
			wantLock: domain.LockStateNotApplicable,
		},
		{
			name: "LIVE_PRIMARY mutable",
			in: domain.WeightInput{
				SimTime:        simTime,
				DateOfBirth:    &dob,
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleAlive,
				SimulationMode: domain.SimulationModeLivePrimary,
			},
			wantLock: domain.LockStateLivePrimaryMutable,
		},
		{
			name: "REPLAY_IMMUTABLE sealed",
			in: domain.WeightInput{
				SimTime:           simTime,
				DateOfBirth:       &dob,
				Gender:            domain.GenderFemale,
				LifecycleState:    domain.LifecycleAlive,
				SimulationMode:    domain.SimulationModeReplayImmutable,
				IsImmutableReplay: true,
			},
			wantLock: domain.LockStateReplayImmutableSealed,
		},
		{
			name: "REPLAY_IMMUTABLE pregnancy mutable",
			in: domain.WeightInput{
				SimTime:           simTime,
				DateOfBirth:       &dob,
				Gender:            domain.GenderFemale,
				LifecycleState:    domain.LifecycleAlive,
				SimulationMode:    domain.SimulationModeReplayImmutable,
				IsImmutableReplay: true,
				ActivePregnancy: &domain.PregnancyContext{
					StartedAtSim:            pregStart,
					Outcome:                 domain.PregnancyOutcomeOngoing,
					IsClinicallyRecognized:  true,
					IsReappearancePregnancy: true,
				},
			},
			wantLock: domain.LockStateReplayImmutablePregnancyMutable,
		},
		{
			name: "deceased sealed",
			in: domain.WeightInput{
				SimTime:        simTime,
				DateOfBirth:    &dob,
				DateOfDeath:    new(domain.SimDate{Year: 2024, Month: 12, Day: 1}),
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleDeceased,
			},
			wantLock: domain.LockStateDeceasedSealed,
		},
	}
	for _, lt := range lockTests {
		res, err := domain.CalculateWeight(lt.in)
		if err != nil {
			t.Fatalf("CalculateWeight(%s): %v", lt.name, err)
		}
		if res.LockState != lt.wantLock {
			t.Errorf("%s: LockState = %q, want %q", lt.name, res.LockState, lt.wantLock)
		}
	}
}
