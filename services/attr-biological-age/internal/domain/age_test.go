// SPDX-License-Identifier: BSD-3-Clause

package domain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ladrost/princesspink/services/attr-biological-age/internal/domain"
)

func datePtr(year, month, day int) *domain.SimDate {
	d := domain.SimDate{Year: year, Month: month, Day: day}
	return &d
}

func timePtr(year int, month time.Month, day, hour, minute, sec int) *time.Time {
	t := time.Date(year, month, day, hour, minute, sec, 0, time.UTC)
	return &t
}

func TestCalculateBiologicalAgeDevelopmentalStagesAndBoundaries(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name              string
		input             domain.AgeInput
		wantStage         domain.DevelopmentalStage
		wantLifecycle     domain.LifecycleState
		wantValue         string
		wantYears         int
		wantMonths        int
		wantDays          int
		wantTotalDays     int64
		wantApplicable    bool
		wantFogFiltered   bool
		wantBorn          bool
		wantDeceased      bool
		wantPrenatalLoss  bool
		wantCapped        bool
		wantAdult         bool
		wantAdultEligible bool
	}{
		{
			name: "conceived under REALISTIC_FOG hides subclinical gestational days",
			input: domain.AgeInput{
				SimTime:        time.Date(2025, time.March, 10, 12, 0, 0, 0, time.UTC),
				ConceivedAtSim: timePtr(2025, time.March, 1, 0, 0, 0),
				LifecycleState: domain.LifecycleConceived,
				DiscoveryMode:  domain.DiscoveryModeRealisticFog,
			},
			wantStage:         domain.StagePrenatal,
			wantLifecycle:     domain.LifecycleConceived,
			wantValue:         "Prenatal",
			wantApplicable:    true,
			wantFogFiltered:   true,
			wantBorn:          false,
			wantDeceased:      false,
			wantPrenatalLoss:  false,
			wantCapped:        false,
			wantAdult:         false,
			wantAdultEligible: false,
		},
		{
			name: "conceived under CLINICAL_TRANSPARENT reveals conception stage",
			input: domain.AgeInput{
				SimTime:        time.Date(2025, time.March, 10, 12, 0, 0, 0, time.UTC),
				ConceivedAtSim: timePtr(2025, time.March, 1, 0, 0, 0),
				LifecycleState: domain.LifecycleConceived,
				DiscoveryMode:  domain.DiscoveryModeClinicalTransparent,
			},
			wantStage:         domain.StagePrenatal,
			wantLifecycle:     domain.LifecycleConceived,
			wantValue:         "Prenatal (Conceived)",
			wantApplicable:    true,
			wantFogFiltered:   false,
			wantBorn:          false,
			wantDeceased:      false,
			wantPrenatalLoss:  false,
			wantCapped:        false,
			wantAdult:         false,
			wantAdultEligible: false,
		},
		{
			name: "conceived in GM supervisory view overrides REALISTIC_FOG",
			input: domain.AgeInput{
				SimTime:             time.Date(2025, time.March, 10, 12, 0, 0, 0, time.UTC),
				ConceivedAtSim:      timePtr(2025, time.March, 1, 0, 0, 0),
				LifecycleState:      domain.LifecycleConceived,
				DiscoveryMode:       domain.DiscoveryModeRealisticFog,
				IsGMSupervisoryView: true,
			},
			wantStage:         domain.StagePrenatal,
			wantLifecycle:     domain.LifecycleConceived,
			wantValue:         "Prenatal (Conceived)",
			wantApplicable:    true,
			wantFogFiltered:   false,
			wantBorn:          false,
			wantDeceased:      false,
			wantPrenatalLoss:  false,
			wantCapped:        false,
			wantAdult:         false,
			wantAdultEligible: false,
		},
		{
			name: "gestating pre-birth character",
			input: domain.AgeInput{
				SimTime:        time.Date(2025, time.June, 15, 8, 0, 0, 0, time.UTC),
				ConceivedAtSim: timePtr(2025, time.March, 1, 0, 0, 0),
				LifecycleState: domain.LifecycleGestating,
				DiscoveryMode:  domain.DiscoveryModeRealisticFog,
			},
			wantStage:         domain.StagePrenatal,
			wantLifecycle:     domain.LifecycleGestating,
			wantValue:         "Prenatal (Gestating)",
			wantApplicable:    true,
			wantFogFiltered:   false,
			wantBorn:          false,
			wantDeceased:      false,
			wantPrenatalLoss:  false,
			wantCapped:        false,
			wantAdult:         false,
			wantAdultEligible: false,
		},
		{
			name: "prenatal loss records DECEASED without birth date",
			input: domain.AgeInput{
				SimTime:        time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC),
				ConceivedAtSim: timePtr(2025, time.March, 1, 0, 0, 0),
				DateOfDeath:    datePtr(2025, 4, 20),
				LifecycleState: domain.LifecycleDeceased,
				DiscoveryMode:  domain.DiscoveryModeClinicalTransparent,
			},
			wantStage:         domain.StagePrenatal,
			wantLifecycle:     domain.LifecycleDeceased,
			wantValue:         "Prenatal Loss",
			wantApplicable:    true,
			wantBorn:          false,
			wantDeceased:      true,
			wantPrenatalLoss:  true,
			wantCapped:        false,
			wantAdult:         false,
			wantAdultEligible: false,
		},
		{
			name: "newborn on exact day of birth (day 0)",
			input: domain.AgeInput{
				SimTime:        time.Date(2020, time.May, 1, 0, 0, 0, 0, time.UTC),
				DateOfBirth:    datePtr(2020, 5, 1),
				LifecycleState: domain.LifecycleAlive,
			},
			wantStage:         domain.StageNewborn,
			wantLifecycle:     domain.LifecycleAlive,
			wantValue:         "0 years, 0 months, 0 days",
			wantYears:         0,
			wantMonths:        0,
			wantDays:          0,
			wantTotalDays:     0,
			wantApplicable:    true,
			wantBorn:          true,
			wantAdultEligible: false,
		},
		{
			name: "newborn upper boundary (day 27)",
			input: domain.AgeInput{
				SimTime:        time.Date(2020, time.May, 28, 23, 59, 59, 0, time.UTC),
				DateOfBirth:    datePtr(2020, 5, 1),
				LifecycleState: domain.LifecycleAlive,
			},
			wantStage:         domain.StageNewborn,
			wantLifecycle:     domain.LifecycleAlive,
			wantValue:         "0 years, 0 months, 27 days",
			wantYears:         0,
			wantMonths:        0,
			wantDays:          27,
			wantTotalDays:     27,
			wantApplicable:    true,
			wantBorn:          true,
			wantAdultEligible: false,
		},
		{
			name: "infant lower boundary (day 28)",
			input: domain.AgeInput{
				SimTime:        time.Date(2020, time.May, 29, 0, 0, 0, 0, time.UTC),
				DateOfBirth:    datePtr(2020, 5, 1),
				LifecycleState: domain.LifecycleAlive,
			},
			wantStage:         domain.StageInfant,
			wantLifecycle:     domain.LifecycleAlive,
			wantValue:         "0 years, 0 months, 28 days",
			wantYears:         0,
			wantMonths:        0,
			wantDays:          28,
			wantTotalDays:     28,
			wantApplicable:    true,
			wantBorn:          true,
			wantAdultEligible: false,
		},
		{
			name: "singular pluralization at 1 year 1 month 1 day",
			input: domain.AgeInput{
				SimTime:        time.Date(2021, time.June, 2, 0, 0, 0, 0, time.UTC),
				DateOfBirth:    datePtr(2020, 5, 1),
				LifecycleState: domain.LifecycleAlive,
			},
			wantStage:         domain.StageInfant,
			wantLifecycle:     domain.LifecycleAlive,
			wantValue:         "1 year, 1 month, 1 day",
			wantYears:         1,
			wantMonths:        1,
			wantDays:          1,
			wantTotalDays:     397,
			wantApplicable:    true,
			wantBorn:          true,
			wantAdultEligible: false,
		},
		{
			name: "child lower boundary (exact 2nd birthday)",
			input: domain.AgeInput{
				SimTime:        time.Date(2022, time.May, 1, 0, 0, 0, 0, time.UTC),
				DateOfBirth:    datePtr(2020, 5, 1),
				LifecycleState: domain.LifecycleAlive,
			},
			wantStage:         domain.StageChild,
			wantLifecycle:     domain.LifecycleAlive,
			wantValue:         "2 years, 0 months, 0 days",
			wantYears:         2,
			wantMonths:        0,
			wantDays:          0,
			wantTotalDays:     730,
			wantApplicable:    true,
			wantBorn:          true,
			wantAdultEligible: false,
		},
		{
			name: "adolescent lower boundary (exact 12th birthday)",
			input: domain.AgeInput{
				SimTime:        time.Date(2032, time.May, 1, 0, 0, 0, 0, time.UTC),
				DateOfBirth:    datePtr(2020, 5, 1),
				LifecycleState: domain.LifecycleAlive,
			},
			wantStage:         domain.StageAdolescent,
			wantLifecycle:     domain.LifecycleAlive,
			wantValue:         "12 years, 0 months, 0 days",
			wantYears:         12,
			wantMonths:        0,
			wantDays:          0,
			wantTotalDays:     4383,
			wantApplicable:    true,
			wantBorn:          true,
			wantAdultEligible: false,
		},
		{
			name: "one second before exact 18th birthday stays ADOLESCENT and ineligible",
			input: domain.AgeInput{
				SimTime:        time.Date(2018, time.June, 14, 23, 59, 59, 0, time.UTC),
				DateOfBirth:    datePtr(2000, 6, 15),
				LifecycleState: domain.LifecycleAlive,
			},
			wantStage:         domain.StageAdolescent,
			wantLifecycle:     domain.LifecycleAlive,
			wantValue:         "17 years, 11 months, 30 days",
			wantYears:         17,
			wantMonths:        11,
			wantDays:          30,
			wantTotalDays:     6573,
			wantApplicable:    true,
			wantBorn:          true,
			wantAdult:         false,
			wantAdultEligible: false,
		},
		{
			name: "exact 18th birthday tick becomes ADULT and eligible",
			input: domain.AgeInput{
				SimTime:        time.Date(2018, time.June, 15, 0, 0, 0, 0, time.UTC),
				DateOfBirth:    datePtr(2000, 6, 15),
				LifecycleState: domain.LifecycleAlive,
			},
			wantStage:         domain.StageAdult,
			wantLifecycle:     domain.LifecycleAlive,
			wantValue:         "18 years, 0 months, 0 days",
			wantYears:         18,
			wantMonths:        0,
			wantDays:          0,
			wantTotalDays:     6574,
			wantApplicable:    true,
			wantBorn:          true,
			wantAdult:         true,
			wantAdultEligible: true,
		},
		{
			name: "leap-day birth (2000-02-29) on 2018-02-28 remains 17 ADOLESCENT and ineligible",
			input: domain.AgeInput{
				SimTime:        time.Date(2018, time.February, 28, 23, 59, 59, 0, time.UTC),
				DateOfBirth:    datePtr(2000, 2, 29),
				LifecycleState: domain.LifecycleAlive,
			},
			wantStage:         domain.StageAdolescent,
			wantLifecycle:     domain.LifecycleAlive,
			wantValue:         "17 years, 11 months, 30 days",
			wantYears:         17,
			wantMonths:        11,
			wantDays:          30,
			wantTotalDays:     6574,
			wantApplicable:    true,
			wantBorn:          true,
			wantAdult:         false,
			wantAdultEligible: false,
		},
		{
			name: "leap-day birth (2000-02-29) on 2018-03-01 turns exact 18 ADULT and eligible",
			input: domain.AgeInput{
				SimTime:        time.Date(2018, time.March, 1, 0, 0, 0, 0, time.UTC),
				DateOfBirth:    datePtr(2000, 2, 29),
				LifecycleState: domain.LifecycleAlive,
			},
			wantStage:         domain.StageAdult,
			wantLifecycle:     domain.LifecycleAlive,
			wantValue:         "18 years, 0 months, 0 days",
			wantYears:         18,
			wantMonths:        0,
			wantDays:          0,
			wantTotalDays:     6575,
			wantApplicable:    true,
			wantBorn:          true,
			wantAdult:         true,
			wantAdultEligible: true,
		},
		{
			name: "leap-day birth (2000-02-29) on leap-year 20th birthday (2020-02-29)",
			input: domain.AgeInput{
				SimTime:        time.Date(2020, time.February, 29, 0, 0, 0, 0, time.UTC),
				DateOfBirth:    datePtr(2000, 2, 29),
				LifecycleState: domain.LifecycleAlive,
			},
			wantStage:         domain.StageAdult,
			wantLifecycle:     domain.LifecycleAlive,
			wantValue:         "20 years, 0 months, 0 days",
			wantYears:         20,
			wantMonths:        0,
			wantDays:          0,
			wantTotalDays:     7305,
			wantApplicable:    true,
			wantBorn:          true,
			wantAdult:         true,
			wantAdultEligible: true,
		},
		{
			name: "elder lower boundary (exact 65th birthday)",
			input: domain.AgeInput{
				SimTime:        time.Date(2020, time.March, 10, 0, 0, 0, 0, time.UTC),
				DateOfBirth:    datePtr(1955, 3, 10),
				LifecycleState: domain.LifecycleAlive,
			},
			wantStage:         domain.StageElder,
			wantLifecycle:     domain.LifecycleAlive,
			wantValue:         "65 years, 0 months, 0 days",
			wantYears:         65,
			wantMonths:        0,
			wantDays:          0,
			wantTotalDays:     23742,
			wantApplicable:    true,
			wantBorn:          true,
			wantAdult:         true,
			wantAdultEligible: true,
		},
		{
			name: "deceased adult caps age cleanly at date_of_death - date_of_birth years later",
			input: domain.AgeInput{
				SimTime:        time.Date(2035, time.November, 15, 0, 0, 0, 0, time.UTC),
				DateOfBirth:    datePtr(1960, 4, 10),
				DateOfDeath:    datePtr(2005, 7, 22),
				LifecycleState: domain.LifecycleDeceased,
			},
			wantStage:         domain.StageAdult,
			wantLifecycle:     domain.LifecycleDeceased,
			wantValue:         "45 years, 3 months, 12 days",
			wantYears:         45,
			wantMonths:        3,
			wantDays:          12,
			wantTotalDays:     16539,
			wantApplicable:    true,
			wantBorn:          true,
			wantDeceased:      true,
			wantPrenatalLoss:  false,
			wantCapped:        true,
			wantAdult:         true,
			wantAdultEligible: false,
		},
		{
			name: "deceased child caps age and preserves CHILD developmental stage",
			input: domain.AgeInput{
				SimTime:        time.Date(2050, time.January, 1, 0, 0, 0, 0, time.UTC),
				DateOfBirth:    datePtr(1990, 2, 14),
				DateOfDeath:    datePtr(1998, 2, 14),
				LifecycleState: domain.LifecycleDeceased,
			},
			wantStage:         domain.StageChild,
			wantLifecycle:     domain.LifecycleDeceased,
			wantValue:         "8 years, 0 months, 0 days",
			wantYears:         8,
			wantMonths:        0,
			wantDays:          0,
			wantTotalDays:     2922,
			wantApplicable:    true,
			wantBorn:          true,
			wantDeceased:      true,
			wantCapped:        true,
			wantAdult:         false,
			wantAdultEligible: false,
		},
		{
			name: "century non-leap year 1900 across 18th birthday",
			input: domain.AgeInput{
				SimTime:        time.Date(1900, time.March, 1, 0, 0, 0, 0, time.UTC),
				DateOfBirth:    datePtr(1882, 3, 1),
				LifecycleState: domain.LifecycleAlive,
			},
			wantStage:         domain.StageAdult,
			wantLifecycle:     domain.LifecycleAlive,
			wantValue:         "18 years, 0 months, 0 days",
			wantYears:         18,
			wantMonths:        0,
			wantDays:          0,
			wantTotalDays:     6574,
			wantApplicable:    true,
			wantBorn:          true,
			wantAdult:         true,
			wantAdultEligible: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.CalculateBiologicalAge(tc.input)
			if err != nil {
				t.Fatalf("CalculateBiologicalAge() unexpected error: %v", err)
			}
			if got.DevelopmentalStage != tc.wantStage {
				t.Errorf("DevelopmentalStage = %q, want %q", got.DevelopmentalStage, tc.wantStage)
			}
			if got.EffectiveLifecycleState != tc.wantLifecycle {
				t.Errorf("EffectiveLifecycleState = %q, want %q", got.EffectiveLifecycleState, tc.wantLifecycle)
			}
			if got.FormattedValue != tc.wantValue {
				t.Errorf("FormattedValue = %q, want %q", got.FormattedValue, tc.wantValue)
			}
			if got.Years != tc.wantYears || got.Months != tc.wantMonths || got.Days != tc.wantDays {
				t.Errorf("Y/M/D = (%d, %d, %d), want (%d, %d, %d)", got.Years, got.Months, got.Days, tc.wantYears, tc.wantMonths, tc.wantDays)
			}
			if got.TotalDays != tc.wantTotalDays {
				t.Errorf("TotalDays = %d, want %d", got.TotalDays, tc.wantTotalDays)
			}
			if got.Applicable != tc.wantApplicable {
				t.Errorf("Applicable = %v, want %v", got.Applicable, tc.wantApplicable)
			}
			if got.FogFiltered != tc.wantFogFiltered {
				t.Errorf("FogFiltered = %v, want %v", got.FogFiltered, tc.wantFogFiltered)
			}
			if got.IsBorn != tc.wantBorn {
				t.Errorf("IsBorn = %v, want %v", got.IsBorn, tc.wantBorn)
			}
			if got.IsDeceased != tc.wantDeceased {
				t.Errorf("IsDeceased = %v, want %v", got.IsDeceased, tc.wantDeceased)
			}
			if got.IsPrenatalLoss != tc.wantPrenatalLoss {
				t.Errorf("IsPrenatalLoss = %v, want %v", got.IsPrenatalLoss, tc.wantPrenatalLoss)
			}
			if got.AgeCappedAtDeath != tc.wantCapped {
				t.Errorf("AgeCappedAtDeath = %v, want %v", got.AgeCappedAtDeath, tc.wantCapped)
			}
			if got.IsAdult != tc.wantAdult {
				t.Errorf("IsAdult = %v, want %v", got.IsAdult, tc.wantAdult)
			}
			if got.AdultSimulationEligible != tc.wantAdultEligible {
				t.Errorf("AdultSimulationEligible = %v, want %v", got.AdultSimulationEligible, tc.wantAdultEligible)
			}
			if got.IsBorn {
				if tc.wantAdult && got.AgeYearsDecimal < 18.0 {
					t.Errorf("AgeYearsDecimal = %.4f, want >= 18.0 for adult", got.AgeYearsDecimal)
				}
				if !tc.wantAdult && got.AgeYearsDecimal >= 18.0 {
					t.Errorf("AgeYearsDecimal = %.4f, want < 18.0 for non-adult", got.AgeYearsDecimal)
				}
			}
		})
	}
}

func TestCalculateBiologicalAgeZeroFutureDateLeakage(t *testing.T) {
	t.Parallel()

	t.Run("living replay character with future date_of_death never leaks mortality", func(t *testing.T) {
		t.Parallel()

		got, err := domain.CalculateBiologicalAge(domain.AgeInput{
			SimTime:        time.Date(2020, time.June, 10, 0, 0, 0, 0, time.UTC),
			DateOfBirth:    datePtr(1990, 6, 10),
			DateOfDeath:    datePtr(2072, 11, 19),
			LifecycleState: domain.LifecycleDeceased,
			DiscoveryMode:  domain.DiscoveryModeRealisticFog,
		})
		if err != nil {
			t.Fatalf("CalculateBiologicalAge() error: %v", err)
		}
		if got.EffectiveLifecycleState != domain.LifecycleAlive || got.IsDeceased || got.AgeCappedAtDeath {
			t.Fatalf("future date_of_death prematurely marked deceased: %+v", got)
		}
		if got.DateOfDeath != nil {
			t.Fatalf("DateOfDeath leaked future date: %v", got.DateOfDeath)
		}
		if got.Years != 30 || !got.AdultSimulationEligible || got.DevelopmentalStage != domain.StageAdult {
			t.Fatalf("unexpected living replay result: %+v", got)
		}
		if strings.Contains(got.FormattedValue+got.ConfidenceOrRange+got.SummaryLine, "2072") {
			t.Fatalf("future death year 2072 leaked into rendered text: %+v", got)
		}
	})

	t.Run("query prior to future date_of_birth never leaks birth or death dates", func(t *testing.T) {
		t.Parallel()

		got, err := domain.CalculateBiologicalAge(domain.AgeInput{
			SimTime:        time.Date(2005, time.March, 1, 0, 0, 0, 0, time.UTC),
			ConceivedAtSim: timePtr(2004, time.December, 15, 0, 0, 0),
			DateOfBirth:    datePtr(2005, 9, 20),
			DateOfDeath:    datePtr(2083, 4, 5),
			LifecycleState: domain.LifecycleDeceased,
			DiscoveryMode:  domain.DiscoveryModeClinicalTransparent,
		})
		if err != nil {
			t.Fatalf("CalculateBiologicalAge() error: %v", err)
		}
		if got.IsBorn || got.IsDeceased || got.IsPrenatalLoss || got.AdultSimulationEligible {
			t.Fatalf("future dates contaminated pre-birth state: %+v", got)
		}
		if got.DateOfBirth != nil || got.DateOfDeath != nil {
			t.Fatalf("future dates leaked into output pointers: dob=%v dod=%v", got.DateOfBirth, got.DateOfDeath)
		}
		if got.DevelopmentalStage != domain.StagePrenatal {
			t.Errorf("DevelopmentalStage = %q, want PRENATAL", got.DevelopmentalStage)
		}
		if got.GestationalDays == nil || *got.GestationalDays != 76 {
			t.Errorf("GestationalDays = %v, want 76", got.GestationalDays)
		}
		combined := got.FormattedValue + got.ConfidenceOrRange + got.SummaryLine
		if strings.Contains(combined, "2005-09-20") || strings.Contains(combined, "2083") {
			t.Fatalf("future date leaked into rendered text: %q", combined)
		}
	})

	t.Run("prenatal loss queried before loss date masks future loss date", func(t *testing.T) {
		t.Parallel()

		got, err := domain.CalculateBiologicalAge(domain.AgeInput{
			SimTime:        time.Date(2025, time.March, 10, 0, 0, 0, 0, time.UTC),
			ConceivedAtSim: timePtr(2025, time.February, 20, 0, 0, 0),
			DateOfDeath:    datePtr(2025, 4, 15),
			LifecycleState: domain.LifecycleDeceased,
			DiscoveryMode:  domain.DiscoveryModeRealisticFog,
		})
		if err != nil {
			t.Fatalf("CalculateBiologicalAge() error: %v", err)
		}
		if got.IsDeceased || got.IsPrenatalLoss || got.DateOfDeath != nil {
			t.Fatalf("future prenatal loss leaked before date_of_death: %+v", got)
		}
		if got.DevelopmentalStage != domain.StagePrenatal || !got.FogFiltered {
			t.Fatalf("expected fog-filtered PRENATAL state, got %+v", got)
		}
	})

	t.Run("query before conceived_at_sim returns not applicable without leaking timestamp", func(t *testing.T) {
		t.Parallel()

		got, err := domain.CalculateBiologicalAge(domain.AgeInput{
			SimTime:        time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC),
			ConceivedAtSim: timePtr(2025, time.March, 1, 0, 0, 0),
			DateOfBirth:    datePtr(2025, 12, 5),
			LifecycleState: domain.LifecycleAlive,
		})
		if err != nil {
			t.Fatalf("CalculateBiologicalAge() error: %v", err)
		}
		if got.Applicable || got.AdultSimulationEligible || got.IsBorn || got.IsDeceased {
			t.Fatalf("expected non-applicable unconceived response, got %+v", got)
		}
		if got.EffectiveLifecycleState != domain.LifecycleUnconceived || got.DevelopmentalStage != domain.StageUnspecified {
			t.Fatalf("unexpected state for pre-conception query: %+v", got)
		}
		if got.DateOfBirth != nil || got.DateOfDeath != nil || got.GestationalDays != nil {
			t.Fatalf("future dates leaked for unconceived query: %+v", got)
		}
	})
}

func TestCalculateBiologicalAgeCalendarMonotonicityAcrossLeapAndMonthEndBirths(t *testing.T) {
	t.Parallel()

	birthDates := []domain.SimDate{
		{Year: 2000, Month: 2, Day: 29},
		{Year: 2000, Month: 1, Day: 31},
		{Year: 2001, Month: 1, Day: 31},
		{Year: 2001, Month: 3, Day: 31},
		{Year: 1896, Month: 2, Day: 29}, // crosses non-leap century year 1900
	}

	for _, dob := range birthDates {
		start := time.Date(dob.Year, time.Month(dob.Month), dob.Day, 0, 0, 0, 0, time.UTC)
		prevY, prevM, prevD := -1, -1, -1
		prevDecimal := -1.0

		// Step day-by-day across 21 years (including leap years and 18th birthday).
		const spanDays = 21 * 366
		for offset := range spanDays {
			cur := start.AddDate(0, 0, offset)
			dobCopy := dob
			res, err := domain.CalculateBiologicalAge(domain.AgeInput{
				SimTime:        cur,
				DateOfBirth:    &dobCopy,
				LifecycleState: domain.LifecycleAlive,
			})
			if err != nil {
				t.Fatalf("dob=%s offset=%d error: %v", dob, offset, err)
			}
			if res.Months < 0 || res.Months > 11 {
				t.Fatalf("dob=%s cur=%s invalid months=%d", dob, cur.Format(time.DateOnly), res.Months)
			}
			if res.Days < 0 || res.Days > 30 {
				t.Fatalf("dob=%s cur=%s invalid days=%d", dob, cur.Format(time.DateOnly), res.Days)
			}
			if res.TotalDays != int64(offset) {
				t.Fatalf("dob=%s cur=%s totalDays=%d want %d", dob, cur.Format(time.DateOnly), res.TotalDays, offset)
			}
			if res.Years < prevY ||
				(res.Years == prevY && res.Months < prevM) ||
				(res.Years == prevY && res.Months == prevM && res.Days <= prevD) {
				t.Fatalf("dob=%s cur=%s non-monotonic age (%d,%d,%d) after (%d,%d,%d)",
					dob, cur.Format(time.DateOnly), res.Years, res.Months, res.Days, prevY, prevM, prevD)
			}
			if res.AgeYearsDecimal < float64(res.Years) || res.AgeYearsDecimal >= float64(res.Years+1) {
				t.Fatalf("dob=%s cur=%s ageYearsDecimal=%.4f outside [%d, %d)",
					dob, cur.Format(time.DateOnly), res.AgeYearsDecimal, res.Years, res.Years+1)
			}
			if res.AgeYearsDecimal < prevDecimal {
				t.Fatalf("dob=%s cur=%s ageYearsDecimal decreased from %.4f to %.4f",
					dob, cur.Format(time.DateOnly), prevDecimal, res.AgeYearsDecimal)
			}
			prevY, prevM, prevD = res.Years, res.Months, res.Days
			prevDecimal = res.AgeYearsDecimal
		}
	}
}

func TestCalculateBiologicalAgeValidationErrors(t *testing.T) {
	t.Parallel()

	zeroTime := time.Time{}
	baseSim := time.Date(2025, time.June, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name  string
		input domain.AgeInput
	}{
		{
			name:  "zero sim_time",
			input: domain.AgeInput{LifecycleState: domain.LifecycleAlive, DateOfBirth: datePtr(2000, 1, 1)},
		},
		{
			name:  "unsupported lifecycle_state",
			input: domain.AgeInput{SimTime: baseSim, LifecycleState: domain.LifecycleState("UNKNOWN")},
		},
		{
			name:  "unsupported discovery_mode",
			input: domain.AgeInput{SimTime: baseSim, LifecycleState: domain.LifecycleAlive, DateOfBirth: datePtr(2000, 1, 1), DiscoveryMode: domain.DiscoveryMode("X")},
		},
		{
			name:  "non-leap Feb 29 date_of_birth",
			input: domain.AgeInput{SimTime: baseSim, LifecycleState: domain.LifecycleAlive, DateOfBirth: datePtr(2023, 2, 29)},
		},
		{
			name:  "century non-leap 1900-02-29 date_of_birth",
			input: domain.AgeInput{SimTime: baseSim, LifecycleState: domain.LifecycleAlive, DateOfBirth: datePtr(1900, 2, 29)},
		},
		{
			name:  "invalid calendar month",
			input: domain.AgeInput{SimTime: baseSim, LifecycleState: domain.LifecycleAlive, DateOfBirth: datePtr(2000, 13, 1)},
		},
		{
			name:  "invalid calendar year zero",
			input: domain.AgeInput{SimTime: baseSim, LifecycleState: domain.LifecycleAlive, DateOfBirth: datePtr(0, 1, 1)},
		},
		{
			name:  "invalid calendar day April 31",
			input: domain.AgeInput{SimTime: baseSim, LifecycleState: domain.LifecycleDeceased, DateOfDeath: datePtr(2024, 4, 31)},
		},
		{
			name:  "date_of_death before date_of_birth",
			input: domain.AgeInput{SimTime: baseSim, LifecycleState: domain.LifecycleDeceased, DateOfBirth: datePtr(2000, 5, 10), DateOfDeath: datePtr(2000, 5, 9)},
		},
		{
			name:  "zero conceived_at_sim pointer",
			input: domain.AgeInput{SimTime: baseSim, LifecycleState: domain.LifecycleConceived, ConceivedAtSim: &zeroTime},
		},
		{
			name:  "date_of_birth before conceived_at_sim",
			input: domain.AgeInput{SimTime: baseSim, LifecycleState: domain.LifecycleAlive, ConceivedAtSim: timePtr(2005, time.March, 1, 0, 0, 0), DateOfBirth: datePtr(2005, 2, 28)},
		},
		{
			name:  "date_of_death before conceived_at_sim",
			input: domain.AgeInput{SimTime: baseSim, LifecycleState: domain.LifecycleDeceased, ConceivedAtSim: timePtr(2005, time.March, 1, 0, 0, 0), DateOfDeath: datePtr(2005, 2, 28)},
		},
		{
			name:  "ALIVE missing date_of_birth",
			input: domain.AgeInput{SimTime: baseSim, LifecycleState: domain.LifecycleAlive},
		},
		{
			name:  "DECEASED missing date_of_death",
			input: domain.AgeInput{SimTime: baseSim, LifecycleState: domain.LifecycleDeceased, DateOfBirth: datePtr(2000, 1, 1)},
		},
		{
			name:  "GESTATING with past date_of_birth",
			input: domain.AgeInput{SimTime: baseSim, LifecycleState: domain.LifecycleGestating, DateOfBirth: datePtr(2025, 5, 31)},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := domain.CalculateBiologicalAge(tc.input)
			if !errors.Is(err, domain.ErrInvalidArgument) {
				t.Fatalf("CalculateBiologicalAge(%s) err = %v, want wrapping ErrInvalidArgument", tc.name, err)
			}
		})
	}
}
