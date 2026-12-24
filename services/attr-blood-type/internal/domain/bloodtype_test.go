// SPDX-License-Identifier: BSD-3-Clause

package domain_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ladrost/princesspink/services/attr-blood-type/internal/domain"
)

func simDatePtr(y, m, d int) *domain.SimDate {
	sd := domain.SimDate{Year: y, Month: m, Day: d}
	return &sd
}

func utcTimePtr(y int, m time.Month, d, hr, minVal, sec int) *time.Time {
	ts := time.Date(y, m, d, hr, minVal, sec, 0, time.UTC)
	return &ts
}

func TestCalculateBloodTypeAllEightPhenotypesAndCompatibilitySymmetry(t *testing.T) {
	t.Parallel()

	simTime := time.Date(2025, time.June, 15, 0, 0, 0, 0, time.UTC)
	dob := simDatePtr(1998, 4, 10)

	tests := []struct {
		bloodType      domain.BloodType
		aboCode        string
		rhdCode        string
		wantABO        domain.ABOGroup
		wantRh         domain.RhFactor
		wantRhPos      bool
		wantNonO       bool
		wantAntigens   []string
		wantAntibodies []string
		wantDonorCount int
		wantRecipCount int
		wantDigest     string
		wantABORisk    domain.ABOIncompatibilityRisk
		wantSensStatus domain.RhSensitizationStatus
		wantRhRisk     domain.RhIncompatibilityRisk
		wantRhIg       bool
	}{
		{
			bloodType:      domain.BloodTypeAPos,
			aboCode:        "AO",
			rhdCode:        "Dd",
			wantABO:        domain.ABOGroupA,
			wantRh:         domain.RhFactorPositive,
			wantRhPos:      true,
			wantNonO:       true,
			wantAntigens:   []string{"A", "RhD"},
			wantAntibodies: []string{"Anti-B"},
			wantDonorCount: 4,
			wantRecipCount: 2,
			wantDigest:     "I^A / i ; D / d",
			wantABORisk:    domain.ABOIncompatibilityMinor,
			wantSensStatus: domain.RhSensitizationNotApplicableRhPositive,
			wantRhRisk:     domain.RhIncompatibilityNone,
			wantRhIg:       false,
		},
		{
			bloodType:      domain.BloodTypeANeg,
			aboCode:        "AA",
			rhdCode:        "dd",
			wantABO:        domain.ABOGroupA,
			wantRh:         domain.RhFactorNegative,
			wantRhPos:      false,
			wantNonO:       true,
			wantAntigens:   []string{"A"},
			wantAntibodies: []string{"Anti-B"},
			wantDonorCount: 2,
			wantRecipCount: 4,
			wantDigest:     "I^A / I^A ; d / d",
			wantABORisk:    domain.ABOIncompatibilityMinor,
			wantSensStatus: domain.RhSensitizationUnsensitized,
			wantRhRisk:     domain.RhIncompatibilitySensitizationEligible,
			wantRhIg:       true,
		},
		{
			bloodType:      domain.BloodTypeBPos,
			aboCode:        "BO",
			rhdCode:        "DD",
			wantABO:        domain.ABOGroupB,
			wantRh:         domain.RhFactorPositive,
			wantRhPos:      true,
			wantNonO:       true,
			wantAntigens:   []string{"B", "RhD"},
			wantAntibodies: []string{"Anti-A"},
			wantDonorCount: 4,
			wantRecipCount: 2,
			wantDigest:     "I^B / i ; D / D",
			wantABORisk:    domain.ABOIncompatibilityMinor,
			wantSensStatus: domain.RhSensitizationNotApplicableRhPositive,
			wantRhRisk:     domain.RhIncompatibilityNone,
			wantRhIg:       false,
		},
		{
			bloodType:      domain.BloodTypeBNeg,
			aboCode:        "BB",
			rhdCode:        "dd",
			wantABO:        domain.ABOGroupB,
			wantRh:         domain.RhFactorNegative,
			wantRhPos:      false,
			wantNonO:       true,
			wantAntigens:   []string{"B"},
			wantAntibodies: []string{"Anti-A"},
			wantDonorCount: 2,
			wantRecipCount: 4,
			wantDigest:     "I^B / I^B ; d / d",
			wantABORisk:    domain.ABOIncompatibilityMinor,
			wantSensStatus: domain.RhSensitizationUnsensitized,
			wantRhRisk:     domain.RhIncompatibilitySensitizationEligible,
			wantRhIg:       true,
		},
		{
			bloodType:      domain.BloodTypeABPos,
			aboCode:        "AB",
			rhdCode:        "DD",
			wantABO:        domain.ABOGroupAB,
			wantRh:         domain.RhFactorPositive,
			wantRhPos:      true,
			wantNonO:       true,
			wantAntigens:   []string{"A", "B", "RhD"},
			wantAntibodies: []string{},
			wantDonorCount: 8,
			wantRecipCount: 1,
			wantDigest:     "I^A / I^B ; D / D",
			wantABORisk:    domain.ABOIncompatibilityNone,
			wantSensStatus: domain.RhSensitizationNotApplicableRhPositive,
			wantRhRisk:     domain.RhIncompatibilityNone,
			wantRhIg:       false,
		},
		{
			bloodType:      domain.BloodTypeABNeg,
			aboCode:        "AB",
			rhdCode:        "dd",
			wantABO:        domain.ABOGroupAB,
			wantRh:         domain.RhFactorNegative,
			wantRhPos:      false,
			wantNonO:       true,
			wantAntigens:   []string{"A", "B"},
			wantAntibodies: []string{},
			wantDonorCount: 4,
			wantRecipCount: 2,
			wantDigest:     "I^A / I^B ; d / d",
			wantABORisk:    domain.ABOIncompatibilityNone,
			wantSensStatus: domain.RhSensitizationUnsensitized,
			wantRhRisk:     domain.RhIncompatibilitySensitizationEligible,
			wantRhIg:       true,
		},
		{
			bloodType:      domain.BloodTypeOPos,
			aboCode:        "OO",
			rhdCode:        "Dd",
			wantABO:        domain.ABOGroupO,
			wantRh:         domain.RhFactorPositive,
			wantRhPos:      true,
			wantNonO:       false,
			wantAntigens:   []string{"RhD"},
			wantAntibodies: []string{"Anti-A", "Anti-B"},
			wantDonorCount: 2,
			wantRecipCount: 4,
			wantDigest:     "i / i ; D / d",
			wantABORisk:    domain.ABOIncompatibilityMildToModerate,
			wantSensStatus: domain.RhSensitizationNotApplicableRhPositive,
			wantRhRisk:     domain.RhIncompatibilityNone,
			wantRhIg:       false,
		},
		{
			bloodType:      domain.BloodTypeONeg,
			aboCode:        "OO",
			rhdCode:        "dd",
			wantABO:        domain.ABOGroupO,
			wantRh:         domain.RhFactorNegative,
			wantRhPos:      false,
			wantNonO:       false,
			wantAntigens:   []string{},
			wantAntibodies: []string{"Anti-A", "Anti-B"},
			wantDonorCount: 1,
			wantRecipCount: 8,
			wantDigest:     "i / i ; d / d",
			wantABORisk:    domain.ABOIncompatibilityMildToModerate,
			wantSensStatus: domain.RhSensitizationUnsensitized,
			wantRhRisk:     domain.RhIncompatibilitySensitizationEligible,
			wantRhIg:       true,
		},
	}

	resultsByType := make(map[domain.BloodType]domain.BloodTypeResult, len(tests))

	for _, tc := range tests {
		got, err := domain.CalculateBloodType(domain.BloodTypeInput{
			SimTime:        simTime,
			DateOfBirth:    dob,
			Gender:         domain.GenderFemale,
			BloodType:      tc.bloodType,
			LifecycleState: domain.LifecycleAlive,
			DiscoveryMode:  domain.DiscoveryModeClinicalTransparent,
			GenomeDigest: &domain.GenomeDigestInput{
				GenomeSchemaVersion: "v1",
				ABOAlleles:          tc.aboCode,
				RhDAlleles:          tc.rhdCode,
			},
			FemaleReproduction: &domain.FemaleReproductionInput{
				ClimacteriumState: domain.ClimacteriumReproductive,
			},
		})
		if err != nil {
			t.Fatalf("CalculateBloodType(%s) error: %v", tc.bloodType, err)
		}
		resultsByType[tc.bloodType] = got

		if got.FormattedValue != string(tc.bloodType) {
			t.Errorf("%s FormattedValue = %q, want %q", tc.bloodType, got.FormattedValue, tc.bloodType)
		}
		if got.ABOGroup != tc.wantABO || got.RhFactor != tc.wantRh || got.IsRhPositive != tc.wantRhPos || got.IsNonOGroup != tc.wantNonO {
			t.Errorf("%s phenotype fields mismatch: %+v", tc.bloodType, got)
		}
		if !slices.Equal(got.SurfaceAntigens, tc.wantAntigens) {
			t.Errorf("%s SurfaceAntigens = %v, want %v", tc.bloodType, got.SurfaceAntigens, tc.wantAntigens)
		}
		if !slices.Equal(got.PlasmaAntibodies, tc.wantAntibodies) {
			t.Errorf("%s PlasmaAntibodies = %v, want %v", tc.bloodType, got.PlasmaAntibodies, tc.wantAntibodies)
		}
		if len(got.RBCCompatibleDonors) != tc.wantDonorCount || len(got.RBCCompatibleRecipients) != tc.wantRecipCount {
			t.Errorf("%s RBC counts = (%d donors, %d recipients), want (%d, %d)",
				tc.bloodType, len(got.RBCCompatibleDonors), len(got.RBCCompatibleRecipients), tc.wantDonorCount, tc.wantRecipCount)
		}
		if !got.GenotypeRevealed || got.Genotype == nil || got.Genotype.Digest != tc.wantDigest {
			t.Errorf("%s Genotype = %+v, want digest %q", tc.bloodType, got.Genotype, tc.wantDigest)
		}
		if got.FogFiltered {
			t.Errorf("%s FogFiltered = true under CLINICAL_TRANSPARENT, want false", tc.bloodType)
		}
		if got.MaternalSensitization == nil || got.MaternalSensitization.Status != tc.wantSensStatus {
			t.Errorf("%s MaternalSensitization = %+v, want status %q", tc.bloodType, got.MaternalSensitization, tc.wantSensStatus)
		}
		if got.MaternalCompatibility == nil || got.MaternalCompatibility.ABOIncompatibilityRisk != tc.wantABORisk {
			t.Errorf("%s MaternalCompatibility = %+v, want ABO risk %q", tc.bloodType, got.MaternalCompatibility, tc.wantABORisk)
		}
		if got.MaternalCompatibility.RhIncompatibilityRisk != tc.wantRhRisk {
			t.Errorf("%s RhIncompatibilityRisk = %q, want %q", tc.bloodType, got.MaternalCompatibility.RhIncompatibilityRisk, tc.wantRhRisk)
		}
		if got.MaternalCompatibility.RhIgProphylaxisRelevant == nil || *got.MaternalCompatibility.RhIgProphylaxisRelevant != tc.wantRhIg {
			t.Errorf("%s RhIgProphylaxisRelevant = %v, want %v", tc.bloodType, got.MaternalCompatibility.RhIgProphylaxisRelevant, tc.wantRhIg)
		}
		if got.MaternalCompatibility.NonOVascularPredisposition != tc.wantNonO {
			t.Errorf("%s NonOVascularPredisposition = %v, want %v", tc.bloodType, got.MaternalCompatibility.NonOVascularPredisposition, tc.wantNonO)
		}
		if got.PaternalCompatibility != nil {
			t.Errorf("%s female unexpectedly populated PaternalCompatibility", tc.bloodType)
		}
	}

	// Verify exact mathematical symmetry across all 64 (donor, recipient) pairs.
	for donorType, donorRes := range resultsByType {
		for recipType, recipRes := range resultsByType {
			donorListsRecip := slices.Contains(donorRes.RBCCompatibleRecipients, string(recipType))
			recipListsDonor := slices.Contains(recipRes.RBCCompatibleDonors, string(donorType))
			if donorListsRecip != recipListsDonor {
				t.Fatalf("RBC compatibility asymmetry between donor %s and recipient %s", donorType, recipType)
			}
		}
	}
}

func TestCalculateBloodTypeRhNegativeFemaleSensitizationAndRealisticFogAntiSpoiler(t *testing.T) {
	t.Parallel()

	simTime := time.Date(2025, time.July, 1, 0, 0, 0, 0, time.UTC)
	dob := simDatePtr(1995, 3, 12)
	pastStart := time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)
	pastResolved := time.Date(2024, time.October, 5, 0, 0, 0, 0, time.UTC)

	t.Run("unconfirmed sensitized vs unsensitized Rh- females are indistinguishable under REALISTIC_FOG", func(t *testing.T) {
		t.Parallel()

		makeInput := func(sensitized bool) domain.BloodTypeInput {
			return domain.BloodTypeInput{
				SimTime:        simTime,
				DateOfBirth:    dob,
				Gender:         domain.GenderFemale,
				BloodType:      domain.BloodTypeONeg,
				LifecycleState: domain.LifecycleAlive,
				DiscoveryMode:  domain.DiscoveryModeRealisticFog,
				GenomeDigest: &domain.GenomeDigestInput{
					ABOAlleles: "OO",
					RhDAlleles: "dd",
				},
				FemaleReproduction: &domain.FemaleReproductionInput{
					ClimacteriumState: domain.ClimacteriumReproductive,
					RhSensitized:      sensitized,
				},
			}
		}

		sensRes, err := domain.CalculateBloodType(makeInput(true))
		if err != nil {
			t.Fatalf("sensitized error: %v", err)
		}
		unsensRes, err := domain.CalculateBloodType(makeInput(false))
		if err != nil {
			t.Fatalf("unsensitized error: %v", err)
		}

		for _, res := range []domain.BloodTypeResult{sensRes, unsensRes} {
			if !res.FogFiltered || res.GenotypeRevealed || res.Genotype != nil {
				t.Fatalf("expected fog filtering and masked genotype, got %+v", res)
			}
			if res.MaternalSensitization == nil || res.MaternalSensitization.Status != domain.RhSensitizationUnconfirmed {
				t.Fatalf("expected UNCONFIRMED status, got %+v", res.MaternalSensitization)
			}
			if res.MaternalSensitization.Confirmed || res.MaternalSensitization.RhSensitized != nil {
				t.Fatalf("unconfirmed sensitization leaked boolean: %+v", res.MaternalSensitization)
			}
			if res.MaternalCompatibility == nil || res.MaternalCompatibility.RhIgProphylaxisRelevant != nil {
				t.Fatalf("unconfirmed compatibility leaked RhIg flag: %+v", res.MaternalCompatibility)
			}
			if res.MaternalCompatibility.RhIncompatibilityRisk != domain.RhIncompatibilityUnconfirmedRhNegative {
				t.Fatalf("unexpected Rh incompatibility risk: %+v", res.MaternalCompatibility)
			}
		}

		// Anti-spoiler invariant: identical player-visible strings & flags.
		if sensRes.FormattedValue != unsensRes.FormattedValue ||
			sensRes.ConfidenceOrRange != unsensRes.ConfidenceOrRange ||
			sensRes.SummaryLine != unsensRes.SummaryLine ||
			sensRes.FogFiltered != unsensRes.FogFiltered {
			t.Fatalf("REALISTIC_FOG leaked rh_sensitized bit:\n  sens:   %+v\n  unsens: %+v", sensRes, unsensRes)
		}
	})

	t.Run("unrecognized conception and historical low-risk birth do not prematurely confirm under REALISTIC_FOG", func(t *testing.T) {
		t.Parallel()

		res, err := domain.CalculateBloodType(domain.BloodTypeInput{
			SimTime:        simTime,
			DateOfBirth:    dob,
			Gender:         domain.GenderFemale,
			BloodType:      domain.BloodTypeANeg,
			LifecycleState: domain.LifecycleAlive,
			DiscoveryMode:  domain.DiscoveryModeRealisticFog,
			FemaleReproduction: &domain.FemaleReproductionInput{
				ClimacteriumState: domain.ClimacteriumReproductive,
				LiveBirthParity:   1,
				RhSensitized:      true,
			},
			ActivePregnancy: &domain.PregnancyEvidence{
				StartedAtSim:           time.Date(2025, time.June, 25, 0, 0, 0, 0, time.UTC),
				PrenatalCareTier:       domain.PrenatalCareStandard,
				RiskBand:               domain.ClinicalRiskHigh,
				IsClinicallyRecognized: false,
			},
			ObstetricHistory: []domain.PregnancyEvidence{
				{
					StartedAtSim:           pastStart,
					ResolvedAtSim:          &pastResolved,
					PrenatalCareTier:       domain.PrenatalCareHistorical,
					RiskBand:               domain.ClinicalRiskLow,
					IsClinicallyRecognized: true,
				},
			},
		})
		if err != nil {
			t.Fatalf("CalculateBloodType error: %v", err)
		}
		if res.MaternalSensitization.Status != domain.RhSensitizationUnconfirmed || res.MaternalSensitization.RhSensitized != nil {
			t.Fatalf("expected UNCONFIRMED prior to screening, got %+v", res.MaternalSensitization)
		}
	})

	t.Run("clinically recognized STANDARD pregnancy confirms sensitized Rh- female under REALISTIC_FOG", func(t *testing.T) {
		t.Parallel()

		res, err := domain.CalculateBloodType(domain.BloodTypeInput{
			SimTime:        simTime,
			DateOfBirth:    dob,
			Gender:         domain.GenderFemale,
			BloodType:      domain.BloodTypeONeg,
			LifecycleState: domain.LifecycleAlive,
			DiscoveryMode:  domain.DiscoveryModeRealisticFog,
			FemaleReproduction: &domain.FemaleReproductionInput{
				ClimacteriumState: domain.ClimacteriumReproductive,
				RhSensitized:      true,
			},
			ActivePregnancy: &domain.PregnancyEvidence{
				StartedAtSim:           time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC),
				PrenatalCareTier:       domain.PrenatalCareStandard,
				RiskBand:               domain.ClinicalRiskModerate,
				IsClinicallyRecognized: true,
			},
		})
		if err != nil {
			t.Fatalf("CalculateBloodType error: %v", err)
		}
		if res.FogFiltered {
			t.Errorf("expected FogFiltered=false when confirmed and no genome digest withheld")
		}
		if res.MaternalSensitization.Status != domain.RhSensitizationSensitized ||
			res.MaternalSensitization.RhSensitized == nil || !*res.MaternalSensitization.RhSensitized {
			t.Fatalf("expected confirmed SENSITIZED, got %+v", res.MaternalSensitization)
		}
		if res.MaternalCompatibility.RhIncompatibilityRisk != domain.RhIncompatibilityHighSensitized {
			t.Errorf("RhIncompatibilityRisk = %q, want HIGH_SENSITIZED", res.MaternalCompatibility.RhIncompatibilityRisk)
		}
		if res.MaternalCompatibility.RhIgProphylaxisRelevant == nil || *res.MaternalCompatibility.RhIgProphylaxisRelevant {
			t.Errorf("already sensitized mother must have RhIgProphylaxisRelevant=false, got %v", res.MaternalCompatibility.RhIgProphylaxisRelevant)
		}
	})

	t.Run("clinically recognized HISTORICAL high-risk obstetric history confirms sensitized Rh- female", func(t *testing.T) {
		t.Parallel()

		res, err := domain.CalculateBloodType(domain.BloodTypeInput{
			SimTime:        simTime,
			DateOfBirth:    dob,
			Gender:         domain.GenderFemale,
			BloodType:      domain.BloodTypeBNeg,
			LifecycleState: domain.LifecycleAlive,
			DiscoveryMode:  domain.DiscoveryModeRealisticFog,
			FemaleReproduction: &domain.FemaleReproductionInput{
				ClimacteriumState: domain.ClimacteriumReproductive,
				RhSensitized:      true,
			},
			ObstetricHistory: []domain.PregnancyEvidence{
				{
					StartedAtSim:           pastStart,
					ResolvedAtSim:          &pastResolved,
					PrenatalCareTier:       domain.PrenatalCareHistorical,
					RiskBand:               domain.ClinicalRiskHigh,
					IsClinicallyRecognized: true,
				},
			},
		})
		if err != nil {
			t.Fatalf("CalculateBloodType error: %v", err)
		}
		if res.MaternalSensitization.Status != domain.RhSensitizationSensitized ||
			res.MaternalSensitization.RhSensitized == nil || !*res.MaternalSensitization.RhSensitized {
			t.Fatalf("expected confirmed SENSITIZED from high-risk history, got %+v", res.MaternalSensitization)
		}
	})

	t.Run("GM supervisory view and CLINICAL_TRANSPARENT reveal sensitized status and genotype", func(t *testing.T) {
		t.Parallel()

		res, err := domain.CalculateBloodType(domain.BloodTypeInput{
			SimTime:             simTime,
			DateOfBirth:         dob,
			Gender:              domain.GenderFemale,
			BloodType:           domain.BloodTypeANeg,
			LifecycleState:      domain.LifecycleAlive,
			DiscoveryMode:       domain.DiscoveryModeRealisticFog,
			IsGMSupervisoryView: true,
			GenomeDigest: &domain.GenomeDigestInput{
				ABOAlleles: "AO",
				RhDAlleles: "dd",
			},
			FemaleReproduction: &domain.FemaleReproductionInput{
				ClimacteriumState: domain.ClimacteriumReproductive,
				RhSensitized:      true,
			},
		})
		if err != nil {
			t.Fatalf("CalculateBloodType error: %v", err)
		}
		if res.FogFiltered || !res.GenotypeRevealed || res.Genotype.Digest != "I^A / i ; d / d" {
			t.Fatalf("GM supervisory view failed to reveal genotype: %+v", res)
		}
		if res.MaternalSensitization.Status != domain.RhSensitizationSensitized || !*res.MaternalSensitization.RhSensitized {
			t.Fatalf("GM supervisory view failed to reveal sensitization: %+v", res.MaternalSensitization)
		}
	})

	t.Run("pre-menarche Rh- girl is deterministically UNSENSITIZED without fog", func(t *testing.T) {
		t.Parallel()

		res, err := domain.CalculateBloodType(domain.BloodTypeInput{
			SimTime:        simTime,
			DateOfBirth:    simDatePtr(2018, 5, 1),
			Gender:         domain.GenderFemale,
			BloodType:      domain.BloodTypeONeg,
			LifecycleState: domain.LifecycleAlive,
			DiscoveryMode:  domain.DiscoveryModeRealisticFog,
			FemaleReproduction: &domain.FemaleReproductionInput{
				ClimacteriumState: domain.ClimacteriumPreMenarche,
				RhSensitized:      false,
			},
		})
		if err != nil {
			t.Fatalf("CalculateBloodType error: %v", err)
		}
		if res.FogFiltered {
			t.Errorf("expected FogFiltered=false for pre-menarche Rh- child without genome digest")
		}
		if res.MaternalSensitization.Status != domain.RhSensitizationUnsensitized ||
			res.MaternalSensitization.RhSensitized == nil || *res.MaternalSensitization.RhSensitized {
			t.Fatalf("expected UNSENSITIZED for pre-menarche child, got %+v", res.MaternalSensitization)
		}
	})

	t.Run("future pregnancy record does not prematurely confirm sensitization at earlier sim_tick", func(t *testing.T) {
		t.Parallel()

		futureStart := time.Date(2026, time.February, 1, 0, 0, 0, 0, time.UTC)
		futureResolved := time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)
		res, err := domain.CalculateBloodType(domain.BloodTypeInput{
			SimTime:        simTime,
			DateOfBirth:    dob,
			Gender:         domain.GenderFemale,
			BloodType:      domain.BloodTypeONeg,
			LifecycleState: domain.LifecycleAlive,
			DiscoveryMode:  domain.DiscoveryModeRealisticFog,
			FemaleReproduction: &domain.FemaleReproductionInput{
				ClimacteriumState: domain.ClimacteriumReproductive,
				RhSensitized:      true,
			},
			ObstetricHistory: []domain.PregnancyEvidence{
				{
					StartedAtSim:           futureStart,
					ResolvedAtSim:          &futureResolved,
					PrenatalCareTier:       domain.PrenatalCareAdvanced,
					RiskBand:               domain.ClinicalRiskHigh,
					IsClinicallyRecognized: true,
				},
			},
		})
		if err != nil {
			t.Fatalf("CalculateBloodType error: %v", err)
		}
		if res.MaternalSensitization.Status != domain.RhSensitizationUnconfirmed {
			t.Fatalf("future pregnancy leaked confirmation at earlier tick: %+v", res.MaternalSensitization)
		}
	})
}

func TestCalculateBloodTypeMaleSuppressionOfMaternalSensitizationFields(t *testing.T) {
	t.Parallel()

	simTime := time.Date(2025, time.June, 1, 0, 0, 0, 0, time.UTC)
	dob := simDatePtr(1992, 8, 20)

	cases := []struct {
		name             string
		bloodType        domain.BloodType
		aboCode          string
		rhdCode          string
		mode             domain.DiscoveryMode
		wantTransmission domain.PaternalRhDTransmission
		wantCanRhPos     bool
		wantTransABO     []string
		wantGenotype     bool
		wantFog          bool
	}{
		{
			name:             "Rh- male under CLINICAL_TRANSPARENT suppresses maternal fields even with spurious female input",
			bloodType:        domain.BloodTypeONeg,
			aboCode:          "OO",
			rhdCode:          "dd",
			mode:             domain.DiscoveryModeClinicalTransparent,
			wantTransmission: domain.PaternalRhDNoneNegative,
			wantCanRhPos:     false,
			wantTransABO:     []string{"i"},
			wantGenotype:     true,
		},
		{
			name:             "homozygous DD male under CLINICAL_TRANSPARENT reports obligate RhD+ transmission",
			bloodType:        domain.BloodTypeAPos,
			aboCode:          "AA",
			rhdCode:          "DD",
			mode:             domain.DiscoveryModeClinicalTransparent,
			wantTransmission: domain.PaternalRhDObligatePositive,
			wantCanRhPos:     true,
			wantTransABO:     []string{"I^A"},
			wantGenotype:     true,
		},
		{
			name:             "heterozygous Dd male under CLINICAL_TRANSPARENT reports 50% RhD+ transmission",
			bloodType:        domain.BloodTypeABPos,
			aboCode:          "AB",
			rhdCode:          "Dd",
			mode:             domain.DiscoveryModeClinicalTransparent,
			wantTransmission: domain.PaternalRhDHeterozygousHalf,
			wantCanRhPos:     true,
			wantTransABO:     []string{"I^A", "I^B"},
			wantGenotype:     true,
		},
		{
			name:             "heterozygous Dd male under REALISTIC_FOG hides zygosity and suppresses maternal fields",
			bloodType:        domain.BloodTypeBPos,
			aboCode:          "BO",
			rhdCode:          "Dd",
			mode:             domain.DiscoveryModeRealisticFog,
			wantTransmission: domain.PaternalRhDPossiblePositive,
			wantCanRhPos:     true,
			wantTransABO:     nil,
			wantGenotype:     false,
			wantFog:          true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := domain.CalculateBloodType(domain.BloodTypeInput{
				SimTime:        simTime,
				DateOfBirth:    dob,
				Gender:         domain.GenderMale,
				BloodType:      tc.bloodType,
				LifecycleState: domain.LifecycleAlive,
				DiscoveryMode:  tc.mode,
				GenomeDigest: &domain.GenomeDigestInput{
					ABOAlleles: tc.aboCode,
					RhDAlleles: tc.rhdCode,
				},
				// Spurious maternal input must be strictly ignored/suppressed for males.
				FemaleReproduction: &domain.FemaleReproductionInput{
					RhSensitized: true,
				},
			})
			if err != nil {
				t.Fatalf("CalculateBloodType error: %v", err)
			}
			if got.MaternalSensitization != nil || got.MaternalCompatibility != nil {
				t.Fatalf("male leaked maternal fields: sens=%+v compat=%+v", got.MaternalSensitization, got.MaternalCompatibility)
			}
			if got.PaternalCompatibility == nil {
				t.Fatalf("male missing PaternalCompatibility")
			}
			if got.PaternalCompatibility.RhDPositiveTransmission != tc.wantTransmission {
				t.Errorf("RhDPositiveTransmission = %q, want %q", got.PaternalCompatibility.RhDPositiveTransmission, tc.wantTransmission)
			}
			if got.PaternalCompatibility.CanConceiveRhPositiveFetus != tc.wantCanRhPos {
				t.Errorf("CanConceiveRhPositiveFetus = %v, want %v", got.PaternalCompatibility.CanConceiveRhPositiveFetus, tc.wantCanRhPos)
			}
			if !slices.Equal(got.PaternalCompatibility.PossibleTransmittedABOAlleles, tc.wantTransABO) {
				t.Errorf("PossibleTransmittedABOAlleles = %v, want %v", got.PaternalCompatibility.PossibleTransmittedABOAlleles, tc.wantTransABO)
			}
			if got.GenotypeRevealed != tc.wantGenotype || got.FogFiltered != tc.wantFog {
				t.Errorf("GenotypeRevealed=%v FogFiltered=%v, want (%v, %v)", got.GenotypeRevealed, got.FogFiltered, tc.wantGenotype, tc.wantFog)
			}
			combinedText := strings.ToLower(got.FormattedValue + " " + got.ConfidenceOrRange + " " + got.SummaryLine)
			if strings.Contains(combinedText, "sensitiz") || strings.Contains(combinedText, "maternal") {
				t.Errorf("male response text leaked maternal/sensitization terminology: %q", combinedText)
			}
		})
	}
}

func TestCalculateBloodTypePhenotypeInferredGenotypeAndLifecycleTransitions(t *testing.T) {
	t.Parallel()

	simTime := time.Date(2025, time.June, 1, 0, 0, 0, 0, time.UTC)

	t.Run("CLINICAL_TRANSPARENT without genome digest infers exact O- and ambiguous A+ possibilities", func(t *testing.T) {
		t.Parallel()

		oNeg, err := domain.CalculateBloodType(domain.BloodTypeInput{
			SimTime:        simTime,
			Gender:         domain.GenderMale,
			BloodType:      domain.BloodTypeONeg,
			LifecycleState: domain.LifecycleAlive,
			DiscoveryMode:  domain.DiscoveryModeClinicalTransparent,
		})
		if err != nil {
			t.Fatalf("O- error: %v", err)
		}
		if oNeg.Genotype.Source != "PHENOTYPE_INFERRED" || oNeg.Genotype.Digest != "i / i ; d / d" {
			t.Fatalf("unexpected O- inferred genotype: %+v", oNeg.Genotype)
		}

		aPos, err := domain.CalculateBloodType(domain.BloodTypeInput{
			SimTime:        simTime,
			Gender:         domain.GenderFemale,
			BloodType:      domain.BloodTypeAPos,
			LifecycleState: domain.LifecycleAlive,
			DiscoveryMode:  domain.DiscoveryModeClinicalTransparent,
		})
		if err != nil {
			t.Fatalf("A+ error: %v", err)
		}
		if aPos.Genotype.Digest != "I^A / ? ; D / ?" {
			t.Errorf("A+ inferred digest = %q, want %q", aPos.Genotype.Digest, "I^A / ? ; D / ?")
		}
		if !slices.Equal(aPos.Genotype.PossibleABOGenotypes, []string{"I^A / I^A", "I^A / i"}) ||
			!slices.Equal(aPos.Genotype.PossibleRhDGenotypes, []string{"D / D", "D / d"}) {
			t.Errorf("unexpected A+ possible genotypes: %+v", aPos.Genotype)
		}
	})

	t.Run("pre-conception query returns not applicable without leaking blood type", func(t *testing.T) {
		t.Parallel()

		res, err := domain.CalculateBloodType(domain.BloodTypeInput{
			SimTime:        time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC),
			ConceivedAtSim: utcTimePtr(2025, time.March, 1, 0, 0, 0),
			Gender:         domain.GenderFemale,
			BloodType:      domain.BloodTypeABNeg,
			LifecycleState: domain.LifecycleConceived,
			DiscoveryMode:  domain.DiscoveryModeClinicalTransparent,
		})
		if err != nil {
			t.Fatalf("pre-conception error: %v", err)
		}
		if res.Applicable || res.FormattedValue != "N/A" || res.EffectiveLifecycleState != domain.LifecycleUnconceived {
			t.Fatalf("unexpected pre-conception response: %+v", res)
		}
		if res.BloodType != "" || res.Genotype != nil {
			t.Fatalf("pre-conception leaked future blood type or genotype: %+v", res)
		}
	})

	t.Run("CONCEIVED embryo masked under REALISTIC_FOG but revealed under CLINICAL_TRANSPARENT", func(t *testing.T) {
		t.Parallel()

		fogRes, err := domain.CalculateBloodType(domain.BloodTypeInput{
			SimTime:        simTime,
			ConceivedAtSim: utcTimePtr(2025, time.May, 25, 0, 0, 0),
			Gender:         domain.GenderFemale,
			BloodType:      domain.BloodTypeBPos,
			LifecycleState: domain.LifecycleConceived,
			DiscoveryMode:  domain.DiscoveryModeRealisticFog,
			GenomeDigest:   &domain.GenomeDigestInput{ABOAlleles: "BO", RhDAlleles: "Dd"},
		})
		if err != nil {
			t.Fatalf("CONCEIVED fog error: %v", err)
		}
		if !fogRes.Applicable || fogRes.BloodTypeConfirmed || !fogRes.FogFiltered || fogRes.FormattedValue != "Unconfirmed (Prenatal)" {
			t.Fatalf("unexpected CONCEIVED fog result: %+v", fogRes)
		}
		if fogRes.BloodType != "" || fogRes.Genotype != nil {
			t.Fatalf("CONCEIVED fog leaked blood type or genotype: %+v", fogRes)
		}

		clinRes, err := domain.CalculateBloodType(domain.BloodTypeInput{
			SimTime:        simTime,
			ConceivedAtSim: utcTimePtr(2025, time.May, 25, 0, 0, 0),
			Gender:         domain.GenderFemale,
			BloodType:      domain.BloodTypeBPos,
			LifecycleState: domain.LifecycleConceived,
			DiscoveryMode:  domain.DiscoveryModeClinicalTransparent,
			GenomeDigest:   &domain.GenomeDigestInput{ABOAlleles: "BO", RhDAlleles: "Dd"},
		})
		if err != nil {
			t.Fatalf("CONCEIVED clinical error: %v", err)
		}
		if !clinRes.BloodTypeConfirmed || clinRes.FormattedValue != "B+" || clinRes.MaternalSensitization.Status != domain.RhSensitizationNotApplicablePrenatal {
			t.Fatalf("unexpected CONCEIVED clinical result: %+v", clinRes)
		}
	})

	t.Run("GESTATING fetus reports prenatal non-applicable sensitization cleanly", func(t *testing.T) {
		t.Parallel()

		res, err := domain.CalculateBloodType(domain.BloodTypeInput{
			SimTime:        simTime,
			ConceivedAtSim: utcTimePtr(2025, time.January, 1, 0, 0, 0),
			Gender:         domain.GenderFemale,
			BloodType:      domain.BloodTypeONeg,
			LifecycleState: domain.LifecycleGestating,
			DiscoveryMode:  domain.DiscoveryModeRealisticFog,
		})
		if err != nil {
			t.Fatalf("GESTATING error: %v", err)
		}
		if res.FormattedValue != "O-" || res.MaternalSensitization.Status != domain.RhSensitizationNotApplicablePrenatal || res.MaternalCompatibility != nil {
			t.Fatalf("unexpected GESTATING result: %+v", res)
		}
	})
}

func TestCalculateBloodTypeValidationErrors(t *testing.T) {
	t.Parallel()

	baseSim := time.Date(2025, time.June, 1, 0, 0, 0, 0, time.UTC)
	zeroTime := time.Time{}

	tests := []struct {
		name  string
		input domain.BloodTypeInput
	}{
		{
			name:  "zero sim_time",
			input: domain.BloodTypeInput{Gender: domain.GenderMale, BloodType: domain.BloodTypeAPos, LifecycleState: domain.LifecycleAlive},
		},
		{
			name:  "unsupported blood_type",
			input: domain.BloodTypeInput{SimTime: baseSim, Gender: domain.GenderMale, BloodType: "Z+", LifecycleState: domain.LifecycleAlive},
		},
		{
			name:  "unsupported gender",
			input: domain.BloodTypeInput{SimTime: baseSim, Gender: "OTHER", BloodType: domain.BloodTypeAPos, LifecycleState: domain.LifecycleAlive},
		},
		{
			name:  "unsupported lifecycle_state",
			input: domain.BloodTypeInput{SimTime: baseSim, Gender: domain.GenderMale, BloodType: domain.BloodTypeAPos, LifecycleState: "BAD"},
		},
		{
			name:  "unsupported discovery_mode",
			input: domain.BloodTypeInput{SimTime: baseSim, Gender: domain.GenderMale, BloodType: domain.BloodTypeAPos, LifecycleState: domain.LifecycleAlive, DiscoveryMode: "X"},
		},
		{
			name: "invalid ABO allele code",
			input: domain.BloodTypeInput{
				SimTime: baseSim, Gender: domain.GenderMale, BloodType: domain.BloodTypeAPos, LifecycleState: domain.LifecycleAlive,
				GenomeDigest: &domain.GenomeDigestInput{ABOAlleles: "ZZ"},
			},
		},
		{
			name: "Mendelian mismatch between ABO alleles and blood_type",
			input: domain.BloodTypeInput{
				SimTime: baseSim, Gender: domain.GenderFemale, BloodType: domain.BloodTypeBPos, LifecycleState: domain.LifecycleAlive,
				GenomeDigest: &domain.GenomeDigestInput{ABOAlleles: "AA", RhDAlleles: "DD"},
			},
		},
		{
			name: "invalid RhD allele code",
			input: domain.BloodTypeInput{
				SimTime: baseSim, Gender: domain.GenderMale, BloodType: domain.BloodTypeAPos, LifecycleState: domain.LifecycleAlive,
				GenomeDigest: &domain.GenomeDigestInput{RhDAlleles: "XX"},
			},
		},
		{
			name: "Mendelian mismatch between RhD alleles and blood_type",
			input: domain.BloodTypeInput{
				SimTime: baseSim, Gender: domain.GenderFemale, BloodType: domain.BloodTypeAPos, LifecycleState: domain.LifecycleAlive,
				GenomeDigest: &domain.GenomeDigestInput{ABOAlleles: "AO", RhDAlleles: "dd"},
			},
		},
		{
			name: "Rh+ female cannot be rh_sensitized",
			input: domain.BloodTypeInput{
				SimTime: baseSim, DateOfBirth: simDatePtr(1995, 1, 1), Gender: domain.GenderFemale, BloodType: domain.BloodTypeAPos, LifecycleState: domain.LifecycleAlive,
				FemaleReproduction: &domain.FemaleReproductionInput{RhSensitized: true},
			},
		},
		{
			name: "pre-menarche Rh- female cannot be rh_sensitized",
			input: domain.BloodTypeInput{
				SimTime: baseSim, DateOfBirth: simDatePtr(2019, 1, 1), Gender: domain.GenderFemale, BloodType: domain.BloodTypeONeg, LifecycleState: domain.LifecycleAlive,
				FemaleReproduction: &domain.FemaleReproductionInput{ClimacteriumState: domain.ClimacteriumPreMenarche, RhSensitized: true},
			},
		},
		{
			name: "prenatal Rh- female cannot be rh_sensitized",
			input: domain.BloodTypeInput{
				SimTime: baseSim, ConceivedAtSim: utcTimePtr(2025, time.February, 1, 0, 0, 0), Gender: domain.GenderFemale, BloodType: domain.BloodTypeONeg, LifecycleState: domain.LifecycleGestating,
				FemaleReproduction: &domain.FemaleReproductionInput{RhSensitized: true},
			},
		},
		{
			name: "invalid non-leap Feb 29 date_of_birth",
			input: domain.BloodTypeInput{
				SimTime: baseSim, DateOfBirth: simDatePtr(2023, 2, 29), Gender: domain.GenderFemale, BloodType: domain.BloodTypeONeg, LifecycleState: domain.LifecycleAlive,
			},
		},
		{
			name: "date_of_death before date_of_birth",
			input: domain.BloodTypeInput{
				SimTime: baseSim, DateOfBirth: simDatePtr(2000, 5, 10), DateOfDeath: simDatePtr(2000, 5, 9), Gender: domain.GenderFemale, BloodType: domain.BloodTypeONeg, LifecycleState: domain.LifecycleDeceased,
			},
		},
		{
			name: "zero conceived_at_sim pointer",
			input: domain.BloodTypeInput{
				SimTime: baseSim, ConceivedAtSim: &zeroTime, Gender: domain.GenderFemale, BloodType: domain.BloodTypeONeg, LifecycleState: domain.LifecycleConceived,
			},
		},
		{
			name: "active pregnancy with resolved_at_sim before started_at_sim",
			input: domain.BloodTypeInput{
				SimTime: baseSim, Gender: domain.GenderFemale, BloodType: domain.BloodTypeONeg, LifecycleState: domain.LifecycleAlive,
				ActivePregnancy: &domain.PregnancyEvidence{
					StartedAtSim:  time.Date(2025, time.May, 10, 0, 0, 0, 0, time.UTC),
					ResolvedAtSim: utcTimePtr(2025, time.May, 1, 0, 0, 0),
				},
			},
		},
		{
			name: "negative live_birth_parity",
			input: domain.BloodTypeInput{
				SimTime: baseSim, Gender: domain.GenderFemale, BloodType: domain.BloodTypeONeg, LifecycleState: domain.LifecycleAlive,
				FemaleReproduction: &domain.FemaleReproductionInput{LiveBirthParity: -1},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := domain.CalculateBloodType(tc.input)
			if !errors.Is(err, domain.ErrInvalidArgument) {
				t.Fatalf("CalculateBloodType(%s) err = %v, want wrapping ErrInvalidArgument", tc.name, err)
			}
		})
	}
}
