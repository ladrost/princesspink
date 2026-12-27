// SPDX-License-Identifier: BSD-3-Clause

package domain_test

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/ladrost/princesspink/services/attr-height/internal/domain"
)

func datePtr(year, month, day int) *domain.SimDate {
	d := domain.SimDate{Year: year, Month: month, Day: day}
	return &d
}

func timePtr(year int, month time.Month, day, hour, minute, sec int) *time.Time {
	ts := time.Date(year, month, day, hour, minute, sec, 0, time.UTC)
	return &ts
}

func TestCalculateHeightPreBirthAndPrenatalLossHandling(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		input           domain.HeightInput
		wantStage       domain.DevelopmentalStage
		wantLifecycle   domain.LifecycleState
		wantPhase       domain.GrowthPhase
		wantAgeSource   domain.AgeSource
		wantRange       string
		wantFogFiltered bool
		wantDeceased    bool
		wantLoss        bool
	}{
		{
			name: "not yet conceived returns N/A",
			input: domain.HeightInput{
				SimTime:        time.Date(2025, time.January, 10, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: timePtr(2025, time.March, 1, 0, 0, 0),
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleConceived,
				DiscoveryMode:  domain.DiscoveryModeRealisticFog,
			},
			wantStage:     domain.StageUnspecified,
			wantLifecycle: domain.LifecycleUnconceived,
			wantPhase:     domain.GrowthPhaseNotApplicable,
			wantAgeSource: domain.AgeSourceSnapshotIdentity,
			wantRange:     "Not Yet Conceived",
		},
		{
			name: "conceived under REALISTIC_FOG returns N/A with fog filter",
			input: domain.HeightInput{
				SimTime:          time.Date(2025, time.March, 10, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim:   timePtr(2025, time.March, 1, 0, 0, 0),
				RecordedHeightCM: new(50.0), // must be ignored on pre-birth
				Gender:           domain.GenderMale,
				LifecycleState:   domain.LifecycleConceived,
				DiscoveryMode:    domain.DiscoveryModeRealisticFog,
			},
			wantStage:       domain.StagePrenatal,
			wantLifecycle:   domain.LifecycleConceived,
			wantPhase:       domain.GrowthPhasePrenatalNA,
			wantRange:       "Prenatal (Pre-birth)",
			wantFogFiltered: true,
		},
		{
			name: "conceived under CLINICAL_TRANSPARENT returns N/A without fog filter",
			input: domain.HeightInput{
				SimTime:        time.Date(2025, time.March, 10, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: timePtr(2025, time.March, 1, 0, 0, 0),
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleConceived,
				DiscoveryMode:  domain.DiscoveryModeClinicalTransparent,
			},
			wantStage:     domain.StagePrenatal,
			wantLifecycle: domain.LifecycleConceived,
			wantPhase:     domain.GrowthPhasePrenatalNA,
			wantRange:     "Prenatal (Pre-birth)",
		},
		{
			name: "conceived under GM supervisory view bypasses fog filter",
			input: domain.HeightInput{
				SimTime:             time.Date(2025, time.March, 10, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim:      timePtr(2025, time.March, 1, 0, 0, 0),
				Gender:              domain.GenderFemale,
				LifecycleState:      domain.LifecycleConceived,
				DiscoveryMode:       domain.DiscoveryModeRealisticFog,
				IsGMSupervisoryView: true,
			},
			wantStage:     domain.StagePrenatal,
			wantLifecycle: domain.LifecycleConceived,
			wantPhase:     domain.GrowthPhasePrenatalNA,
			wantRange:     "Prenatal (Pre-birth)",
		},
		{
			name: "gestating pre-birth returns N/A",
			input: domain.HeightInput{
				SimTime:        time.Date(2025, time.June, 15, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: timePtr(2025, time.March, 1, 0, 0, 0),
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleGestating,
				DiscoveryMode:  domain.DiscoveryModeRealisticFog,
			},
			wantStage:     domain.StagePrenatal,
			wantLifecycle: domain.LifecycleGestating,
			wantPhase:     domain.GrowthPhasePrenatalNA,
			wantRange:     "Prenatal (Pre-birth)",
		},
		{
			name: "prenatal loss returns N/A and marks prenatal loss",
			input: domain.HeightInput{
				SimTime:        time.Date(2025, time.August, 1, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: timePtr(2025, time.March, 1, 0, 0, 0),
				DateOfDeath:    datePtr(2025, 5, 20),
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleDeceased,
				DiscoveryMode:  domain.DiscoveryModeRealisticFog,
			},
			wantStage:     domain.StagePrenatal,
			wantLifecycle: domain.LifecycleDeceased,
			wantPhase:     domain.GrowthPhasePrenatalNA,
			wantRange:     "Prenatal (Loss)",
			wantDeceased:  true,
			wantLoss:      true,
		},
		{
			name: "replay query before future date_of_birth masks post-birth state",
			input: domain.HeightInput{
				SimTime:          time.Date(2025, time.July, 1, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim:   timePtr(2025, time.March, 1, 0, 0, 0),
				DateOfBirth:      datePtr(2025, 12, 1),
				RecordedHeightCM: new(51.2),
				Gender:           domain.GenderMale,
				LifecycleState:   domain.LifecycleAlive,
				DiscoveryMode:    domain.DiscoveryModeClinicalTransparent,
			},
			wantStage:     domain.StagePrenatal,
			wantLifecycle: domain.LifecycleConceived,
			wantPhase:     domain.GrowthPhasePrenatalNA,
			wantRange:     "Prenatal (Pre-birth)",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			res, err := domain.CalculateHeight(tc.input)
			if err != nil {
				t.Fatalf("CalculateHeight() unexpected error: %v", err)
			}
			if res.Applicable {
				t.Errorf("Applicable = true, want false")
			}
			if res.FormattedValue != "N/A" {
				t.Errorf("FormattedValue = %q, want N/A", res.FormattedValue)
			}
			if res.Unit != "" {
				t.Errorf("Unit = %q, want empty", res.Unit)
			}
			if res.HeightSource != domain.HeightSourceNone {
				t.Errorf("HeightSource = %q, want NONE", res.HeightSource)
			}
			if res.DevelopmentalStage != tc.wantStage {
				t.Errorf("DevelopmentalStage = %q, want %q", res.DevelopmentalStage, tc.wantStage)
			}
			if res.EffectiveLifecycle != tc.wantLifecycle {
				t.Errorf("EffectiveLifecycle = %q, want %q", res.EffectiveLifecycle, tc.wantLifecycle)
			}
			if res.GrowthPhase != tc.wantPhase {
				t.Errorf("GrowthPhase = %q, want %q", res.GrowthPhase, tc.wantPhase)
			}
			wantAgeSrc := tc.wantAgeSource
			if wantAgeSrc == "" {
				wantAgeSrc = domain.AgeSourceSnapshotIdentity
			}
			if res.AgeSource != wantAgeSrc {
				t.Errorf("AgeSource = %q, want %q", res.AgeSource, wantAgeSrc)
			}
			if res.ConfidenceOrRange != tc.wantRange {
				t.Errorf("ConfidenceOrRange = %q, want %q", res.ConfidenceOrRange, tc.wantRange)
			}
			if res.FogFiltered != tc.wantFogFiltered {
				t.Errorf("FogFiltered = %v, want %v", res.FogFiltered, tc.wantFogFiltered)
			}
			if res.IsDeceased != tc.wantDeceased {
				t.Errorf("IsDeceased = %v, want %v", res.IsDeceased, tc.wantDeceased)
			}
			if res.IsPrenatalLoss != tc.wantLoss {
				t.Errorf("IsPrenatalLoss = %v, want %v", res.IsPrenatalLoss, tc.wantLoss)
			}
			if res.IsBorn {
				t.Errorf("IsBorn = true, want false")
			}
			if res.HeightCM != 0 || res.GrowthVelocityCMPerYr != 0 {
				t.Errorf("expected zero height/velocity on N/A result, got height=%.2f vel=%.2f",
					res.HeightCM, res.GrowthVelocityCMPerYr)
			}
		})
	}
}

func TestCalculateHeightLifespanPhasesPubertalSpurtPlateauAndLateLifeDecline(t *testing.T) {
	t.Parallel()

	dob := datePtr(1950, 1, 1)
	evalAt := func(t *testing.T, gender domain.Gender, year int, month time.Month, day int, polyZ float64) domain.HeightResult {
		t.Helper()
		res, err := domain.CalculateHeight(domain.HeightInput{
			SimTime:              time.Date(year, month, day, 0, 0, 0, 0, time.UTC),
			DateOfBirth:          dob,
			PolygenicHeightScore: new(polyZ),
			Gender:               gender,
			LifecycleState:       domain.LifecycleAlive,
			DiscoveryMode:        domain.DiscoveryModeClinicalTransparent,
		})
		if err != nil {
			t.Fatalf("CalculateHeight(%s, %d-%02d-%02d): %v", gender, year, month, day, err)
		}
		if !res.Applicable || res.Unit != domain.UnitCM || res.HeightSource != domain.HeightSourcePolygenicTrajectory {
			t.Fatalf("unexpected metadata for %s %d: applicable=%v unit=%q src=%q",
				gender, year, res.Applicable, res.Unit, res.HeightSource)
		}
		return res
	}

	t.Run("male full lifespan trajectory", func(t *testing.T) {
		t.Parallel()

		newborn := evalAt(t, domain.GenderMale, 1950, time.January, 1, 0)
		infant := evalAt(t, domain.GenderMale, 1950, time.July, 2, 0)
		child2 := evalAt(t, domain.GenderMale, 1952, time.January, 1, 0)
		childTrough := evalAt(t, domain.GenderMale, 1960, time.January, 1, 0) // age 10.0
		pubertalPHV := evalAt(t, domain.GenderMale, 1963, time.July, 2, 0)    // age 13.5
		lateAdol := evalAt(t, domain.GenderMale, 1967, time.January, 1, 0)    // age 17.0
		adult20 := evalAt(t, domain.GenderMale, 1970, time.January, 1, 0)     // age 20.0
		adult30 := evalAt(t, domain.GenderMale, 1980, time.January, 1, 0)     // age 30.0
		adult40 := evalAt(t, domain.GenderMale, 1990, time.January, 1, 0)     // age 40.0
		decline55 := evalAt(t, domain.GenderMale, 2005, time.January, 1, 0)   // age 55.0
		elder75 := evalAt(t, domain.GenderMale, 2025, time.January, 1, 0)     // age 75.0
		elder90 := evalAt(t, domain.GenderMale, 2040, time.January, 1, 0)     // age 90.0
		superCent := evalAt(t, domain.GenderMale, 2070, time.January, 1, 0)   // age 120.0

		if newborn.DevelopmentalStage != domain.StageNewborn || newborn.GrowthPhase != domain.GrowthPhaseInfantRapidGrowth {
			t.Errorf("newborn stage/phase = (%q, %q), want (NEWBORN, INFANT_RAPID_GROWTH)", newborn.DevelopmentalStage, newborn.GrowthPhase)
		}
		if newborn.HeightCM < 49.0 || newborn.HeightCM > 51.0 || newborn.GrowthVelocityCMPerYr < 30.0 {
			t.Errorf("newborn height=%.1f vel=%.2f out of physiological range", newborn.HeightCM, newborn.GrowthVelocityCMPerYr)
		}
		if infant.DevelopmentalStage != domain.StageInfant || infant.GrowthPhase != domain.GrowthPhaseInfantRapidGrowth {
			t.Errorf("infant stage/phase = (%q, %q), want (INFANT, INFANT_RAPID_GROWTH)", infant.DevelopmentalStage, infant.GrowthPhase)
		}
		if infant.GrowthVelocityCMPerYr >= newborn.GrowthVelocityCMPerYr || infant.GrowthVelocityCMPerYr < 15.0 {
			t.Errorf("infant velocity=%.2f should decelerate from newborn=%.2f while remaining rapid", infant.GrowthVelocityCMPerYr, newborn.GrowthVelocityCMPerYr)
		}
		if child2.DevelopmentalStage != domain.StageChild || child2.GrowthPhase != domain.GrowthPhaseChildhoodSteadyGrowth {
			t.Errorf("child2 stage/phase = (%q, %q), want (CHILD, CHILDHOOD_STEADY_GROWTH)", child2.DevelopmentalStage, child2.GrowthPhase)
		}
		if childTrough.GrowthPhase != domain.GrowthPhaseChildhoodSteadyGrowth {
			t.Errorf("age 10 male phase = %q, want CHILDHOOD_STEADY_GROWTH", childTrough.GrowthPhase)
		}
		if pubertalPHV.DevelopmentalStage != domain.StageAdolescent || pubertalPHV.GrowthPhase != domain.GrowthPhaseAdolescentPubertalSpurt {
			t.Errorf("age 13.5 male stage/phase = (%q, %q), want (ADOLESCENT, ADOLESCENT_PUBERTAL_SPURT)", pubertalPHV.DevelopmentalStage, pubertalPHV.GrowthPhase)
		}
		// Pubertal growth spurt must visibly accelerate above mid-childhood trough.
		if pubertalPHV.GrowthVelocityCMPerYr <= childTrough.GrowthVelocityCMPerYr+2.0 {
			t.Errorf("male pubertal PHV %.2f cm/yr did not clearly exceed childhood trough %.2f cm/yr",
				pubertalPHV.GrowthVelocityCMPerYr, childTrough.GrowthVelocityCMPerYr)
		}
		if lateAdol.GrowthPhase != domain.GrowthPhaseLateAdolescentDeceleration || lateAdol.GrowthVelocityCMPerYr >= pubertalPHV.GrowthVelocityCMPerYr {
			t.Errorf("age 17 male should decelerate after PHV, got phase=%q vel=%.2f", lateAdol.GrowthPhase, lateAdol.GrowthVelocityCMPerYr)
		}

		// Adult plateau (20–40 yr): flat height and exact 0.00 cm/yr velocity.
		for _, a := range []domain.HeightResult{adult20, adult30, adult40} {
			if a.DevelopmentalStage != domain.StageAdult || a.GrowthPhase != domain.GrowthPhaseAdultPlateau {
				t.Errorf("adult age %.1f stage/phase = (%q, %q), want (ADULT, ADULT_PLATEAU)", a.AgeYearsDecimal, a.DevelopmentalStage, a.GrowthPhase)
			}
			if a.HeightCM != 176.8 || a.GrowthVelocityCMPerYr != 0.0 {
				t.Errorf("adult plateau age %.1f height=%.1f vel=%.2f, want 176.8 cm and 0.00 cm/yr", a.AgeYearsDecimal, a.HeightCM, a.GrowthVelocityCMPerYr)
			}
		}

		// Late-life decline (> 40 yr through ELDER): negative velocity and strictly decreasing stature.
		if decline55.GrowthPhase != domain.GrowthPhaseLateLifeDecline || decline55.GrowthVelocityCMPerYr >= 0 {
			t.Errorf("age 55 male expected LATE_LIFE_DECLINE with negative velocity, got %q %.2f", decline55.GrowthPhase, decline55.GrowthVelocityCMPerYr)
		}
		if elder75.DevelopmentalStage != domain.StageElder || elder75.GrowthPhase != domain.GrowthPhaseLateLifeDecline {
			t.Errorf("age 75 male stage/phase = (%q, %q), want (ELDER, LATE_LIFE_DECLINE)", elder75.DevelopmentalStage, elder75.GrowthPhase)
		}
		if !(adult40.HeightCM > decline55.HeightCM && decline55.HeightCM > elder75.HeightCM && elder75.HeightCM > elder90.HeightCM) {
			t.Errorf("expected monotonic late-life male stature decline: 40=%.1f 55=%.1f 75=%.1f 90=%.1f",
				adult40.HeightCM, decline55.HeightCM, elder75.HeightCM, elder90.HeightCM)
		}
		if superCent.HeightCM < 165.0 || superCent.GrowthVelocityCMPerYr != 0.0 {
			t.Errorf("supercentenarian clamped height=%.1f vel=%.2f out of bounds", superCent.HeightCM, superCent.GrowthVelocityCMPerYr)
		}
	})

	t.Run("female sex-dimorphic earlier pubertal spurt and post-menopausal decline", func(t *testing.T) {
		t.Parallel()

		childTrough := evalAt(t, domain.GenderFemale, 1958, time.July, 2, 0) // age 8.5
		femalePHV := evalAt(t, domain.GenderFemale, 1961, time.July, 2, 0)   // age 11.5
		femaleAge12 := evalAt(t, domain.GenderFemale, 1962, time.January, 1, 0)
		maleAge12 := evalAt(t, domain.GenderMale, 1962, time.January, 1, 0)
		malePHV := evalAt(t, domain.GenderMale, 1963, time.July, 2, 0) // age 13.5
		femaleLateAdol := evalAt(t, domain.GenderFemale, 1965, time.January, 1, 0)
		femaleAdult30 := evalAt(t, domain.GenderFemale, 1980, time.January, 1, 0)
		femaleElder85 := evalAt(t, domain.GenderFemale, 2035, time.January, 1, 0)
		maleAdult30 := evalAt(t, domain.GenderMale, 1980, time.January, 1, 0)
		maleElder85 := evalAt(t, domain.GenderMale, 2035, time.January, 1, 0)

		if femalePHV.GrowthPhase != domain.GrowthPhaseAdolescentPubertalSpurt {
			t.Errorf("age 11.5 female phase = %q, want ADOLESCENT_PUBERTAL_SPURT", femalePHV.GrowthPhase)
		}
		if femalePHV.GrowthVelocityCMPerYr <= childTrough.GrowthVelocityCMPerYr+1.5 {
			t.Errorf("female PHV %.2f cm/yr did not clearly exceed childhood trough %.2f cm/yr",
				femalePHV.GrowthVelocityCMPerYr, childTrough.GrowthVelocityCMPerYr)
		}
		// Classic pediatric sex dimorphism: median girls temporarily exceed median boys at age 12,
		// while male PHV velocity exceeds female PHV velocity ~2 years later.
		if femaleAge12.HeightCM <= maleAge12.HeightCM {
			t.Errorf("expected median 12yo female (%.1f) > 12yo male (%.1f) during earlier female pubertal spurt",
				femaleAge12.HeightCM, maleAge12.HeightCM)
		}
		if malePHV.GrowthVelocityCMPerYr <= femalePHV.GrowthVelocityCMPerYr {
			t.Errorf("expected male PHV velocity (%.2f) > female PHV velocity (%.2f)",
				malePHV.GrowthVelocityCMPerYr, femalePHV.GrowthVelocityCMPerYr)
		}
		if femaleLateAdol.GrowthPhase != domain.GrowthPhaseLateAdolescentDeceleration {
			t.Errorf("age 15 female phase = %q, want LATE_ADOLESCENT_DECELERATION", femaleLateAdol.GrowthPhase)
		}
		if femaleAdult30.HeightCM != 163.5 || femaleAdult30.GrowthVelocityCMPerYr != 0.0 {
			t.Errorf("female adult plateau = %.1f cm, %.2f cm/yr; want 163.5, 0.00",
				femaleAdult30.HeightCM, femaleAdult30.GrowthVelocityCMPerYr)
		}
		femaleLoss := femaleAdult30.HeightCM - femaleElder85.HeightCM
		maleLoss := maleAdult30.HeightCM - maleElder85.HeightCM
		if femaleLoss <= maleLoss || femaleLoss < 5.0 {
			t.Errorf("expected greater post-menopausal female cumulative stature loss by 85 (female=%.1f cm, male=%.1f cm)",
				femaleLoss, maleLoss)
		}
	})
}

func TestCalculateHeightPolygenicMonotonicityCanalizationAndStatureBands(t *testing.T) {
	t.Parallel()

	dob := datePtr(2000, 1, 1)

	// Verify strict monotonic growth from birth through age 20 across extreme polygenic scores.
	for _, gender := range []domain.Gender{domain.GenderFemale, domain.GenderMale} {
		for _, polyZ := range []float64{-3.5, -1.5, 0.0, 1.5, 3.5} {
			prevH := 0.0
			for ageYr := 0; ageYr <= 20; ageYr++ {
				res, err := domain.CalculateHeight(domain.HeightInput{
					SimTime:              time.Date(2000+ageYr, time.January, 1, 0, 0, 0, 0, time.UTC),
					DateOfBirth:          dob,
					PolygenicHeightScore: new(polyZ),
					Gender:               gender,
					LifecycleState:       domain.LifecycleAlive,
					DiscoveryMode:        domain.DiscoveryModeClinicalTransparent,
				})
				if err != nil {
					t.Fatalf("CalculateHeight(%s, z=%.1f, age=%d): %v", gender, polyZ, ageYr, err)
				}
				if res.HeightCM < prevH {
					t.Fatalf("non-monotonic growth for %s z=%.1f at age %d: %.1f < %.1f",
						gender, polyZ, ageYr, res.HeightCM, prevH)
				}
				prevH = res.HeightCM
			}
		}
	}

	// Verify infant canalization: +2.0 SD newborn expresses partial Z (~0.9 SD)
	// before converging to full +2.0 SD by age 6.
	newbornTall, err := domain.CalculateHeight(domain.HeightInput{
		SimTime:              time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC),
		DateOfBirth:          dob,
		PolygenicHeightScore: new(2.0),
		Gender:               domain.GenderMale,
		LifecycleState:       domain.LifecycleAlive,
		DiscoveryMode:        domain.DiscoveryModeClinicalTransparent,
	})
	if err != nil {
		t.Fatalf("newbornTall: %v", err)
	}
	childTall, err := domain.CalculateHeight(domain.HeightInput{
		SimTime:              time.Date(2006, time.January, 1, 0, 0, 0, 0, time.UTC),
		DateOfBirth:          dob,
		PolygenicHeightScore: new(2.0),
		Gender:               domain.GenderMale,
		LifecycleState:       domain.LifecycleAlive,
		DiscoveryMode:        domain.DiscoveryModeClinicalTransparent,
	})
	if err != nil {
		t.Fatalf("childTall: %v", err)
	}
	if newbornTall.ZScore >= childTall.ZScore || math.Abs(childTall.ZScore-2.0) > 0.05 {
		t.Errorf("expected genetic canalization from newborn Z=%.2f to age-6 Z=%.2f (~2.00)",
			newbornTall.ZScore, childTall.ZScore)
	}

	// Verify all five stature bands via canonical ledger heights on a 25yo adult male (M=176.8, SD≈7.07).
	bandTests := []struct {
		heightCM float64
		wantBand domain.StatureBand
	}{
		{heightCM: 160.0, wantBand: domain.StatureBandVeryShort},
		{heightCM: 167.0, wantBand: domain.StatureBandShort},
		{heightCM: 176.8, wantBand: domain.StatureBandAverage},
		{heightCM: 186.5, wantBand: domain.StatureBandTall},
		{heightCM: 193.0, wantBand: domain.StatureBandVeryTall},
	}
	for _, bt := range bandTests {
		res, calcErr := domain.CalculateHeight(domain.HeightInput{
			SimTime:          time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC),
			DateOfBirth:      dob,
			RecordedHeightCM: new(bt.heightCM),
			Gender:           domain.GenderMale,
			LifecycleState:   domain.LifecycleAlive,
			DiscoveryMode:    domain.DiscoveryModeRealisticFog,
		})
		if calcErr != nil {
			t.Fatalf("CalculateHeight(%.1f): %v", bt.heightCM, calcErr)
		}
		if res.StatureBand != bt.wantBand {
			t.Errorf("height %.1f cm -> band %q (pct=%.1f), want %q", bt.heightCM, res.StatureBand, res.GrowthPercentile, bt.wantBand)
		}
		if res.HeightSource != domain.HeightSourceCanonicalLedger {
			t.Errorf("HeightSource = %q, want CANONICAL_LEDGER", res.HeightSource)
		}
	}
}

func TestCalculateHeightRealisticFogAntiSpoilerAndDeceasedCapping(t *testing.T) {
	t.Parallel()

	dob := datePtr(2012, 5, 1)
	sim := time.Date(2025, time.May, 1, 0, 0, 0, 0, time.UTC)

	// Two 13yo boys with identical canonical ledger height (158.0 cm) but opposite
	// hidden polygenic scores must yield indistinguishable REALISTIC_FOG outputs.
	lowPRS, err := domain.CalculateHeight(domain.HeightInput{
		SimTime:              sim,
		DateOfBirth:          dob,
		RecordedHeightCM:     new(158.0),
		PolygenicHeightScore: new(-2.0),
		Gender:               domain.GenderMale,
		LifecycleState:       domain.LifecycleAlive,
		DiscoveryMode:        domain.DiscoveryModeRealisticFog,
	})
	if err != nil {
		t.Fatalf("lowPRS: %v", err)
	}
	highPRS, err := domain.CalculateHeight(domain.HeightInput{
		SimTime:              sim,
		DateOfBirth:          dob,
		RecordedHeightCM:     new(158.0),
		PolygenicHeightScore: new(2.0),
		Gender:               domain.GenderMale,
		LifecycleState:       domain.LifecycleAlive,
		DiscoveryMode:        domain.DiscoveryModeRealisticFog,
	})
	if err != nil {
		t.Fatalf("highPRS: %v", err)
	}
	if lowPRS != highPRS {
		t.Fatalf("REALISTIC_FOG leaked hidden polygenic score:\nlow = %+v\nhigh = %+v", lowPRS, highPRS)
	}
	if !lowPRS.FogFiltered || lowPRS.PolygenicScoreRevealed || lowPRS.HeightPolygenicScore != nil || lowPRS.ProjectedAdultHeightCM != nil {
		t.Fatalf("expected genetic fields concealed under REALISTIC_FOG, got %+v", lowPRS)
	}

	// CLINICAL_TRANSPARENT reveals polygenic delta and projected adult height.
	clinical, err := domain.CalculateHeight(domain.HeightInput{
		SimTime:              sim,
		DateOfBirth:          dob,
		RecordedHeightCM:     new(158.0),
		PolygenicHeightScore: new(2.0),
		Gender:               domain.GenderMale,
		LifecycleState:       domain.LifecycleAlive,
		DiscoveryMode:        domain.DiscoveryModeClinicalTransparent,
	})
	if err != nil {
		t.Fatalf("clinical: %v", err)
	}
	if clinical.FogFiltered || !clinical.PolygenicScoreRevealed || clinical.HeightPolygenicScore == nil || clinical.ProjectedAdultHeightCM == nil {
		t.Fatalf("expected genetic projection revealed in CLINICAL_TRANSPARENT, got %+v", clinical)
	}
	if *clinical.ProjectedAdultHeightCM < 188.0 {
		t.Errorf("projected adult height for +2.0 SD male = %.1f cm, want >= 188 cm", *clinical.ProjectedAdultHeightCM)
	}

	// Future anthropometrics.updated_at_sim must be masked (fallback to trajectory).
	maskedLedger, err := domain.CalculateHeight(domain.HeightInput{
		SimTime:                 sim,
		DateOfBirth:             dob,
		RecordedHeightCM:        new(180.0),
		AnthropometricUpdatedAt: timePtr(2030, time.January, 1, 0, 0, 0),
		Gender:                  domain.GenderMale,
		LifecycleState:          domain.LifecycleAlive,
		DiscoveryMode:           domain.DiscoveryModeClinicalTransparent,
	})
	if err != nil {
		t.Fatalf("maskedLedger: %v", err)
	}
	if maskedLedger.HeightSource != domain.HeightSourcePolygenicTrajectory || maskedLedger.HeightCM == 180.0 {
		t.Errorf("future anthropometric measurement leaked: src=%q height=%.1f", maskedLedger.HeightSource, maskedLedger.HeightCM)
	}

	// Deceased character caps age and height at date_of_death with 0 velocity;
	// future date_of_death is masked cleanly.
	dod := datePtr(1990, 5, 1)
	deadRes, err := domain.CalculateHeight(domain.HeightInput{
		SimTime:           time.Date(2030, time.May, 1, 0, 0, 0, 0, time.UTC),
		DateOfBirth:       datePtr(1960, 5, 1),
		DateOfDeath:       dod,
		Gender:            domain.GenderFemale,
		LifecycleState:    domain.LifecycleDeceased,
		DiscoveryMode:     domain.DiscoveryModeRealisticFog,
		IsImmutableReplay: true,
	})
	if err != nil {
		t.Fatalf("deadRes: %v", err)
	}
	if !deadRes.IsDeceased || !deadRes.HeightCappedAtDeath || deadRes.GrowthPhase != domain.GrowthPhaseDeceasedFinal || deadRes.GrowthVelocityCMPerYr != 0 {
		t.Fatalf("unexpected deceased result: %+v", deadRes)
	}
	if deadRes.HeightCM != 163.5 || !strings.Contains(deadRes.SummaryLine, "Final stature at death") {
		t.Errorf("deceased adult female height=%.1f summary=%q", deadRes.HeightCM, deadRes.SummaryLine)
	}

	// Querying prior to scheduled death date masks future death cleanly.
	preDeathRes, err := domain.CalculateHeight(domain.HeightInput{
		SimTime:        time.Date(1980, time.May, 1, 0, 0, 0, 0, time.UTC),
		DateOfBirth:    datePtr(1960, 5, 1),
		DateOfDeath:    dod,
		Gender:         domain.GenderFemale,
		LifecycleState: domain.LifecycleDeceased,
		DiscoveryMode:  domain.DiscoveryModeRealisticFog,
	})
	if err != nil {
		t.Fatalf("preDeathRes: %v", err)
	}
	if preDeathRes.IsDeceased || preDeathRes.EffectiveLifecycle != domain.LifecycleAlive || preDeathRes.GrowthPhase != domain.GrowthPhaseAdultPlateau {
		t.Fatalf("future date_of_death leaked into earlier sim_tick: %+v", preDeathRes)
	}
}

func TestCalculateHeightBiologicalAgeDependencyAndValidation(t *testing.T) {
	t.Parallel()

	dob := datePtr(2012, 2, 29) // leap-day birth
	sim := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)

	res, err := domain.CalculateHeight(domain.HeightInput{
		SimTime:        sim,
		DateOfBirth:    dob,
		Gender:         domain.GenderMale,
		LifecycleState: domain.LifecycleAlive,
		BiologicalAge: &domain.BiologicalAgeDependency{
			DevelopmentalStage:      domain.StageAdolescent,
			AgeYearsDecimal:         new(14.0),
			IsBorn:                  new(true),
			IsDeceased:              new(false),
			IsPrenatalLoss:          new(false),
			EffectiveLifecycleState: domain.LifecycleAlive,
		},
	})
	if err != nil {
		t.Fatalf("CalculateHeight with valid attr-biological-age dep: %v", err)
	}
	if res.AgeSource != domain.AgeSourceDependencyBiologicalAge || res.DevelopmentalStage != domain.StageAdolescent {
		t.Errorf("unexpected dep result: ageSrc=%q stage=%q", res.AgeSource, res.DevelopmentalStage)
	}

	// Valid prenatal dependency.
	preRes, err := domain.CalculateHeight(domain.HeightInput{
		SimTime:        time.Date(2025, time.June, 1, 0, 0, 0, 0, time.UTC),
		ConceivedAtSim: timePtr(2025, time.March, 1, 0, 0, 0),
		Gender:         domain.GenderFemale,
		LifecycleState: domain.LifecycleGestating,
		BiologicalAge: &domain.BiologicalAgeDependency{
			DevelopmentalStage:      domain.StagePrenatal,
			IsBorn:                  new(false),
			IsPrenatalLoss:          new(false),
			EffectiveLifecycleState: domain.LifecycleGestating,
		},
	})
	if err != nil || preRes.Applicable || preRes.AgeSource != domain.AgeSourceDependencyBiologicalAge {
		t.Fatalf("prenatal dep result = (%+v, %v)", preRes, err)
	}

	invalidCases := []struct {
		name  string
		input domain.HeightInput
	}{
		{
			name: "zero sim time",
			input: domain.HeightInput{
				DateOfBirth:    dob,
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleAlive,
			},
		},
		{
			name: "unsupported gender",
			input: domain.HeightInput{
				SimTime:        sim,
				DateOfBirth:    dob,
				Gender:         domain.Gender("OTHER"),
				LifecycleState: domain.LifecycleAlive,
			},
		},
		{
			name: "unsupported lifecycle",
			input: domain.HeightInput{
				SimTime:        sim,
				DateOfBirth:    dob,
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleState("UNKNOWN"),
			},
		},
		{
			name: "unsupported discovery mode",
			input: domain.HeightInput{
				SimTime:        sim,
				DateOfBirth:    dob,
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleAlive,
				DiscoveryMode:  domain.DiscoveryMode("X"),
			},
		},
		{
			name: "invalid Feb 29 non-leap DOB",
			input: domain.HeightInput{
				SimTime:        sim,
				DateOfBirth:    datePtr(2013, 2, 29),
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleAlive,
			},
		},
		{
			name: "death precedes birth",
			input: domain.HeightInput{
				SimTime:        sim,
				DateOfBirth:    datePtr(2012, 5, 1),
				DateOfDeath:    datePtr(2012, 4, 30),
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleDeceased,
			},
		},
		{
			name: "ALIVE without DOB",
			input: domain.HeightInput{
				SimTime:        sim,
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleAlive,
			},
		},
		{
			name: "DECEASED without DOD",
			input: domain.HeightInput{
				SimTime:        sim,
				DateOfBirth:    dob,
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleDeceased,
			},
		},
		{
			name: "height out of physiological range",
			input: domain.HeightInput{
				SimTime:          sim,
				DateOfBirth:      dob,
				RecordedHeightCM: new(320.0),
				Gender:           domain.GenderMale,
				LifecycleState:   domain.LifecycleAlive,
			},
		},
		{
			name: "height NaN",
			input: domain.HeightInput{
				SimTime:          sim,
				DateOfBirth:      dob,
				RecordedHeightCM: new(math.NaN()),
				Gender:           domain.GenderMale,
				LifecycleState:   domain.LifecycleAlive,
			},
		},
		{
			name: "polygenic score out of range",
			input: domain.HeightInput{
				SimTime:              sim,
				DateOfBirth:          dob,
				PolygenicHeightScore: new(6.5),
				Gender:               domain.GenderMale,
				LifecycleState:       domain.LifecycleAlive,
			},
		},
		{
			name: "contradictory dependency stage on born character",
			input: domain.HeightInput{
				SimTime:        sim,
				DateOfBirth:    dob,
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleAlive,
				BiologicalAge: &domain.BiologicalAgeDependency{
					DevelopmentalStage: domain.StageAdult,
				},
			},
		},
		{
			name: "divergent dependency decimal age",
			input: domain.HeightInput{
				SimTime:        sim,
				DateOfBirth:    dob,
				Gender:         domain.GenderMale,
				LifecycleState: domain.LifecycleAlive,
				BiologicalAge: &domain.BiologicalAgeDependency{
					AgeYearsDecimal: new(15.5),
				},
			},
		},
		{
			name: "contradictory dependency is_born on prenatal character",
			input: domain.HeightInput{
				SimTime:        time.Date(2025, time.June, 1, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: timePtr(2025, time.March, 1, 0, 0, 0),
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleGestating,
				BiologicalAge: &domain.BiologicalAgeDependency{
					IsBorn: new(true),
				},
			},
		},
		{
			name: "contradictory dependency stage on unconceived character",
			input: domain.HeightInput{
				SimTime:        time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: timePtr(2025, time.March, 1, 0, 0, 0),
				Gender:         domain.GenderFemale,
				LifecycleState: domain.LifecycleConceived,
				BiologicalAge: &domain.BiologicalAgeDependency{
					DevelopmentalStage: domain.StagePrenatal,
				},
			},
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if _, calcErr := domain.CalculateHeight(tc.input); !errors.Is(calcErr, domain.ErrInvalidArgument) {
				t.Fatalf("CalculateHeight(%s) err = %v, want ErrInvalidArgument", tc.name, calcErr)
			}
		})
	}
}
