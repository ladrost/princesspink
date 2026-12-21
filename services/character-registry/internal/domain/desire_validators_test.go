// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/refdata"
)

func loadRealTestRefData(t *testing.T) *refdata.LoadedDatasets {
	t.Helper()
	refDir := filepath.Join("..", "..", "..", "..", "data", "refdata")
	loaded, err := refdata.LoadAndVerify(
		context.Background(),
		filepath.Join(refDir, "manifest.json"),
		filepath.Join(refDir, "desire_reference_curves.sqlite"),
		filepath.Join(refDir, "mammary_reference_curves.sqlite"),
	)
	if err != nil {
		t.Fatalf("refdata.LoadAndVerify: %v", err)
	}
	return loaded
}

func makeAdultMale(t *testing.T, ownerID uuid.UUID, dob SimDate, pref BreastSizeBand, atSim time.Time) StateReconstructionInput {
	t.Helper()
	id := mustTestUUIDv7(t)
	h := float32(178)
	w := float32(74)
	return StateReconstructionInput{
		Identity: CharacterIdentity{
			ID:                   id,
			OwnerUserID:          &ownerID,
			CreationSource:       CreationSourceSystemSeed,
			Name:                 "Marcus",
			Gender:               GenderMale,
			BloodType:            BloodTypeAPos,
			LifecycleState:       LifecycleAlive,
			LifeSimulationStatus: LifeSimulationStatusLiveSimulating,
			DateOfBirth:          &dob,
			HeightCM:             &h,
			WeightKG:             &w,
		},
		AtSim: atSim,
		BaselineHealth: &HealthProfile{
			HeartHealth:          "HEALTHY_NORMAL",
			MuscleCondition:      "NORMAL",
			RespiratoryHealth:    "NORMAL",
			MetabolicHealth:      "NORMAL",
			ImmuneHealth:         "NORMAL",
			SleepRecoveryQuality: "GOOD",
			StressLevel:          "LOW",
			UpdatedAtSim:         atSim,
		},
		BaselineIntercourse: &IntercourseProfile{
			FertilityScore:           88,
			LibidoScore:              80,
			IntercourseStamina:       76,
			DesirePointsMax:          42,
			DesirePointsCurrent:      24,
			DesireGeneticTemperament: 1.0,
			LastDesireUpdatedAtSim:   atSim.Add(-2 * time.Hour),
			UpdatedAtSim:             atSim,
		},
		BaselineMaleRepro: &MaleReproductiveProfile{
			DateOfFirstFertility:      &SimDate{Year: dob.Year + 14, Month: 1, Day: 1},
			ErectionQuality:           82,
			EjaculationQuality:        85,
			RefractoryPeriodMinutes:   35,
			PreferredBreastSizeBand:   pref,
			BreastPreferenceTolerance: 1.4,
			BreastVisualSalience:      0.85,
			UpdatedAtSim:              atSim,
		},
	}
}

func makeAdultFemale(t *testing.T, ownerID uuid.UUID, dob SimDate, band BreastSizeBand, atSim time.Time) StateReconstructionInput {
	t.Helper()
	id := mustTestUUIDv7(t)
	h := float32(166)
	w := float32(60)
	return StateReconstructionInput{
		Identity: CharacterIdentity{
			ID:                   id,
			OwnerUserID:          &ownerID,
			CreationSource:       CreationSourceSystemSeed,
			Name:                 "Helena",
			Gender:               GenderFemale,
			BloodType:            BloodTypeONeg,
			LifecycleState:       LifecycleAlive,
			LifeSimulationStatus: LifeSimulationStatusLiveSimulating,
			DateOfBirth:          &dob,
			HeightCM:             &h,
			WeightKG:             &w,
		},
		AtSim: atSim,
		BaselineHealth: &HealthProfile{
			HeartHealth:          "HEALTHY_NORMAL",
			MuscleCondition:      "NORMAL",
			RespiratoryHealth:    "NORMAL",
			MetabolicHealth:      "NORMAL",
			ImmuneHealth:         "NORMAL",
			SleepRecoveryQuality: "GOOD",
			StressLevel:          "LOW",
			UpdatedAtSim:         atSim,
		},
		BaselineIntercourse: &IntercourseProfile{
			FertilityScore:           86,
			LibidoScore:              75,
			IntercourseStamina:       80,
			DesirePointsMax:          34,
			DesirePointsCurrent:      22,
			DesireGeneticTemperament: 1.0,
			LastDesireUpdatedAtSim:   atSim.Add(-2 * time.Hour),
			UpdatedAtSim:             atSim,
		},
		BaselineFemaleRepro: &FemaleReproductiveProfile{
			DateOfFirstMenstruation: &SimDate{Year: dob.Year + 13, Month: 1, Day: 1},
			DateOfFirstOvulation:    &SimDate{Year: dob.Year + 13, Month: 6, Day: 1},
			ClimacteriumState:       ClimacteriumReproductive,
			LubricationQuality:      82,
			LiveBirthParity:         0,
			UpdatedAtSim:            atSim,
		},
		BaselineBreast: &BreastProfile{
			BreastVolumeML:           420,
			BreastSizeBand:           band,
			BreastAgeAppearanceStage: BreastStageYouthfulFirm,
			BreastFirmnessIndex:      82,
			BreastAcheSeverity:       BreastAcheNone,
			BreastAcheScore:          0,
			UpdatedAtSim:             atSim,
		},
	}
}

func TestEvaluateDesireStateZeroDPAndRefractoryEvenUnderViagra(t *testing.T) {
	t.Parallel()

	ds := loadRealTestRefData(t)
	ownerID := mustTestUUIDv7(t)
	groupID := mustTestUUIDv7(t)
	atSim := time.Date(1950, 6, 1, 14, 0, 0, 0, time.UTC)

	maleIn := makeAdultMale(t, ownerID, SimDate{Year: 1928, Month: 1, Day: 1}, BreastSizeMedium, atSim)
	maleIn.GroupID = &groupID
	// 0 DP + active VIAGRA + high preferred visual match must STILL force 0 erection & unwilling!
	maleIn.BaselineIntercourse.DesirePointsCurrent = 0
	maleIn.BaselineIntercourse.LastDesireUpdatedAtSim = atSim
	maleIn.MedicalDrugs = []MedicalDrugInterval{{DrugCode: MedicalDrugViagra, IsActive: true, StartedAtSim: atSim.Add(-time.Hour)}}

	femaleIn := makeAdultFemale(t, ownerID, SimDate{Year: 1929, Month: 1, Day: 1}, BreastSizeMedium, atSim)
	femaleIn.GroupID = &groupID

	maleSnap, err := ReconstructStateAtSimTick(maleIn)
	if err != nil {
		t.Fatalf("ReconstructStateAtSimTick(male): %v", err)
	}
	femaleSnap, err := ReconstructStateAtSimTick(femaleIn)
	if err != nil {
		t.Fatalf("ReconstructStateAtSimTick(female): %v", err)
	}

	res0, err := EvaluateDesireState(maleSnap, maleIn, &femaleSnap, ds)
	if err != nil {
		t.Fatalf("EvaluateDesireState(0 DP): %v", err)
	}
	if res0.Snapshot.WillingToStartIntercourse || res0.Snapshot.ErectionAchievable || res0.Snapshot.EffectiveErectionQuality != 0 || res0.Snapshot.DesireState != DesireStateSatisfied {
		t.Fatalf("expected 0 DP hard zero-erection lock even with VIAGRA + liked affinity, got %+v", res0)
	}
	if res0.ETAToWillingSim == nil || !res0.ETAToWillingSim.After(atSim) {
		t.Fatalf("expected finite ETAToWillingSim > atSim, got %v", res0.ETAToWillingSim)
	}

	// Refractory lockout with positive DP + VIAGRA must STILL block erection & willingness!
	refUntil := atSim.Add(25 * time.Minute)
	maleIn.BaselineIntercourse.DesirePointsCurrent = 18
	maleIn.BaselineMaleRepro.DesireRefractoryUntilSim = &refUntil
	maleSnapRef, err := ReconstructStateAtSimTick(maleIn)
	if err != nil {
		t.Fatalf("ReconstructStateAtSimTick(maleSnapRef): %v", err)
	}
	resRef, err := EvaluateDesireState(maleSnapRef, maleIn, &femaleSnap, ds)
	if err != nil {
		t.Fatalf("EvaluateDesireState(refractory): %v", err)
	}
	if resRef.Snapshot.DesireState != DesireStateRefractoryLocked || resRef.Snapshot.WillingToStartIntercourse || resRef.Snapshot.ErectionAchievable || resRef.Snapshot.EffectiveErectionQuality != 0 {
		t.Fatalf("expected hard refractory lockout despite VIAGRA, got %+v", resRef)
	}

	// Group checkpoint overlay preserves REPLAY_IMMUTABLE while lazily recovering after refractory expires.
	cpTime := atSim.Add(-5 * time.Hour)
	pastRef := atSim.Add(-4 * time.Hour)
	maleIn.Identity.LifeSimulationStatus = LifeSimulationStatusCompleted
	maleIn.GroupDesireCheckpoint = &GroupDesireCheckpoint{
		GroupID:                   groupID,
		CharacterID:               maleIn.Identity.ID,
		DesirePointsCurrent:       2,
		DesireRefractoryUntilSim:  &pastRef,
		LastDesireEventAtSim:      cpTime,
		ConsecutiveEncounterCount: 1,
	}
	maleSnapOverlay, err := ReconstructStateAtSimTick(maleIn)
	if err != nil {
		t.Fatalf("ReconstructStateAtSimTick(maleSnapOverlay): %v", err)
	}
	resOverlay, err := EvaluateDesireState(maleSnapOverlay, maleIn, &femaleSnap, ds)
	if err != nil {
		t.Fatalf("EvaluateDesireState(overlay): %v", err)
	}
	if !resOverlay.Snapshot.IsGroupCheckpointOverlay || resOverlay.Snapshot.CurrentDP <= 2 || !resOverlay.Snapshot.ErectionAchievable {
		t.Fatalf("expected REPLAY_IMMUTABLE Group overlay lazy recovery + VIAGRA erection boost, got %+v", resOverlay)
	}
}

func TestEvaluateDesireStateMastalgiaFogAndDualAgePartnerAffinity(t *testing.T) {
	t.Parallel()

	ds := loadRealTestRefData(t)
	ownerID := mustTestUUIDv7(t)
	groupID := mustTestUUIDv7(t)
	atSim := time.Date(1950, 6, 1, 10, 0, 0, 0, time.UTC)

	// Subclinical T1 pregnancy with high mastalgia under REALISTIC_FOG conceals raw TRIMESTER_1 pill while preserving observable mastalgia cue.
	femIn := makeAdultFemale(t, ownerID, SimDate{Year: 1926, Month: 1, Day: 1}, BreastSizeMedium, atSim)
	femIn.GroupID = &groupID
	femIn.DiscoveryMode = DiscoveryModeRealisticFog
	femIn.BaselineBreast.BreastAcheScore = 82
	femIn.BaselineBreast.BreastAcheSeverity = BreastAcheSevere
	femIn.Pregnancies = []PregnancyRecord{{
		MotherID:               femIn.Identity.ID,
		Outcome:                PregnancyOutcomeOngoing,
		IsClinicallyRecognized: false,
		StartedAtSim:           atSim.Add(-35 * 24 * time.Hour),
		RecoveryEndSim:         atSim.Add(260 * 24 * time.Hour),
	}}
	femSnap, err := ReconstructStateAtSimTick(femIn)
	if err != nil {
		t.Fatalf("ReconstructStateAtSimTick(femSnap): %v", err)
	}
	femRes, err := EvaluateDesireState(femSnap, femIn, nil, ds)
	if err != nil {
		t.Fatalf("EvaluateDesireState(female mastalgia fog): %v", err)
	}
	foundFogConcealed := false
	foundMastalgia := false
	for _, pill := range femRes.Snapshot.Modifiers {
		if pill.Code == "FOG_CONCEALED" && !pill.FogObservable {
			foundFogConcealed = true
		}
		if pill.Code == "MASTALGIA_COMFORT" && pill.FogObservable && pill.Multiplier == nil {
			foundMastalgia = true
		}
	}
	if !foundFogConcealed || !foundMastalgia {
		t.Fatalf("expected FOG_CONCEALED pregnancy cue and masked-multiplier MASTALGIA_COMFORT, got %+v", femRes.Snapshot.Modifiers)
	}

	// Adult male with low residual DP (2 DP) and strong preference mismatch drops to 0 effective DP -> MALE_UNWILLING_LOW_PARTNER_ATTRACTION.
	youngMaleIn := makeAdultMale(t, ownerID, SimDate{Year: 1928, Month: 1, Day: 1}, BreastSizeVeryLarge, atSim)
	youngMaleIn.GroupID = &groupID
	youngMaleIn.BaselineIntercourse.DesirePointsCurrent = 2
	youngMaleIn.BaselineIntercourse.LastDesireUpdatedAtSim = atSim
	youngMaleSnap := mustReconstructTest(t, youngMaleIn)

	postMenopauseFemIn := makeAdultFemale(t, ownerID, SimDate{Year: 1888, Month: 1, Day: 1}, BreastSizeVerySmall, atSim)
	postMenopauseFemIn.GroupID = &groupID
	postMenopauseFemIn.BaselineBreast.BreastAgeAppearanceStage = BreastStagePostmenopausalAtrophic
	postMenopauseFemIn.BaselineBreast.BreastFirmnessIndex = 30
	postMenopauseFemSnap := mustReconstructTest(t, postMenopauseFemIn)

	dislikedRes, err := EvaluateDesireState(youngMaleSnap, youngMaleIn, &postMenopauseFemSnap, ds)
	if err != nil {
		t.Fatalf("EvaluateDesireState(disliked): %v", err)
	}
	if dislikedRes.PartnerAffinity == nil || !dislikedRes.PartnerAffinity.MaleUnwillingLowAttraction || dislikedRes.EffectiveEncounterDP != 0 || dislikedRes.Snapshot.ErectionAchievable {
		t.Fatalf("expected MaleUnwillingLowAttraction dropping effective DP to 0, got %+v", dislikedRes)
	}

	// Older bonded male (62y) has gentler age reactivity & higher cohort adaptation than young unbonded male.
	olderMaleIn := makeAdultMale(t, ownerID, SimDate{Year: 1888, Month: 1, Day: 1}, BreastSizeVeryLarge, atSim)
	olderMaleIn.GroupID = &groupID
	olderMaleIn.PartnerBonds = []PartnerBond{{
		GroupID:        groupID,
		CharacterAID:   minUUID(olderMaleIn.Identity.ID, postMenopauseFemIn.Identity.ID),
		CharacterBID:   maxUUID(olderMaleIn.Identity.ID, postMenopauseFemIn.Identity.ID),
		BondType:       PartnerBondSpouse,
		SynchronyScore: 95,
	}}
	olderMaleSnap := mustReconstructTest(t, olderMaleIn)
	olderAff := evaluatePartnerVisualAffinity(olderMaleSnap, postMenopauseFemSnap, &olderMaleIn.PartnerBonds[0], atSim, ds)
	if olderAff.AffinityScore <= dislikedRes.PartnerAffinity.AffinityScore {
		t.Fatalf("expected bonded older cohort male affinity (%v) > unbonded young male affinity (%v)", olderAff.AffinityScore, dislikedRes.PartnerAffinity.AffinityScore)
	}
}

func TestValidateFemaleBiologicalWindowAllSixGates(t *testing.T) {
	t.Parallel()

	ownerID := mustTestUUIDv7(t)
	groupID := mustTestUUIDv7(t)
	candSim := time.Date(1950, 6, 1, 12, 0, 0, 0, time.UTC)
	projBirth := SimDate{Year: 1951, Month: 3, Day: 8}
	projRec := candSim.Add(322 * 24 * time.Hour)

	baseIn := makeAdultFemale(t, ownerID, SimDate{Year: 1924, Month: 1, Day: 1}, BreastSizeMedium, candSim)
	baseIn.Identity.LifeSimulationStatus = LifeSimulationStatusCompleted
	baseIn.MenstruationCycles = []MenstruationCycle{{
		ID:          mustTestUUIDv7(t),
		CharacterID: baseIn.Identity.ID,
		StartDate:   SimDate{Year: 1950, Month: 5, Day: 20},
		EndDate:     SimDate{Year: 1950, Month: 6, Day: 17},
		CycleSource: "NATURAL",
	}}
	eggRef := &EggReserveRef{
		CharacterID:        baseIn.Identity.ID,
		InitialEggCount:    400000,
		RemainingEggCount:  120000,
		SQLiteArtifactURI:  "egg.sqlite.enc",
		ArtifactDEKWrapped: []byte("wrapped-dek"),
	}

	// Happy path: all 6 gates pass as reappearance pregnancy.
	snap := mustReconstructTest(t, baseIn)
	okRes := ValidateFemaleBiologicalWindow(ValidateFemaleWindowInput{
		MotherState:             snap,
		ReconstructionInput:     baseIn,
		EggReserve:              eggRef,
		GroupID:                 &groupID,
		CandidateConceptionSim:  candSim,
		ProjectedBirthDate:      projBirth,
		ProjectedRecoveryEndSim: projRec,
	})
	if !okRes.Eligible || !okRes.IsReappearancePregnancy || okRes.AvailableEggCount != 120000 {
		t.Fatalf("expected all 6 gates to pass, got %+v", okRes)
	}

	// Gate 1: projected delivery on/after date_of_death rejected!
	g1In := baseIn
	dod := SimDate{Year: 1951, Month: 2, Day: 1}
	g1In.Identity.DateOfDeath = &dod
	g1Snap := mustReconstructTest(t, g1In)
	if r := ValidateFemaleBiologicalWindow(ValidateFemaleWindowInput{
		MotherState: g1Snap, ReconstructionInput: g1In, EggReserve: eggRef,
		CandidateConceptionSim: candSim, ProjectedBirthDate: projBirth, ProjectedRecoveryEndSim: projRec,
	}); r.Eligible || r.DenialCode != "FEMALE_NOT_ALIVE_OR_DELIVERY_AFTER_DEATH" {
		t.Fatalf("Gate 1 failed: got %+v", r)
	}

	// Gate 2: climacterium reached -> rejected!
	g2In := baseIn
	climDate := SimDate{Year: 1950, Month: 6, Day: 1}
	g2Fr := *baseIn.BaselineFemaleRepro
	g2Fr.ClimacteriumDate = &climDate
	g2In.BaselineFemaleRepro = &g2Fr
	g2Snap := mustReconstructTest(t, g2In)
	if r := ValidateFemaleBiologicalWindow(ValidateFemaleWindowInput{
		MotherState: g2Snap, ReconstructionInput: g2In, EggReserve: eggRef,
		CandidateConceptionSim: candSim, ProjectedBirthDate: projBirth, ProjectedRecoveryEndSim: projRec,
	}); r.Eligible || r.DenialCode != "FEMALE_OUTSIDE_OVULATORY_SPAN_OR_INFERTILE" {
		t.Fatalf("Gate 2 failed: got %+v", r)
	}

	// Gate 3: immutable CONTRACEPTION_PILL + anovulatory PILL_WITHDRAWAL rejected!
	g3PillIn := baseIn
	g3PillIn.MedicalDrugs = []MedicalDrugInterval{{DrugCode: MedicalDrugContraceptionPill, IsActive: true, StartedAtSim: candSim.Add(-10 * 24 * time.Hour)}}
	g3PillSnap := mustReconstructTest(t, g3PillIn)
	if r := ValidateFemaleBiologicalWindow(ValidateFemaleWindowInput{
		MotherState: g3PillSnap, ReconstructionInput: g3PillIn, EggReserve: eggRef,
		CandidateConceptionSim: candSim, ProjectedBirthDate: projBirth, ProjectedRecoveryEndSim: projRec,
	}); r.Eligible || r.DenialCode != "FEMALE_CONTRACEPTION_PILL_IMMUTABLE_BLOCK" {
		t.Fatalf("Gate 3 (pill) failed: got %+v", r)
	}
	g3CycleIn := baseIn
	g3CycleIn.MenstruationCycles = []MenstruationCycle{{
		ID: mustTestUUIDv7(t), CharacterID: baseIn.Identity.ID,
		StartDate: SimDate{Year: 1950, Month: 5, Day: 20}, EndDate: SimDate{Year: 1950, Month: 6, Day: 17},
		CycleSource: "PILL_WITHDRAWAL",
	}}
	g3CycleSnap := mustReconstructTest(t, g3CycleIn)
	if r := ValidateFemaleBiologicalWindow(ValidateFemaleWindowInput{
		MotherState: g3CycleSnap, ReconstructionInput: g3CycleIn, EggReserve: eggRef,
		CandidateConceptionSim: candSim, ProjectedBirthDate: projBirth, ProjectedRecoveryEndSim: projRec,
	}); r.Eligible || r.DenialCode != "FEMALE_CYCLE_INCONSISTENT" {
		t.Fatalf("Gate 3 (cycle) failed: got %+v", r)
	}

	// Gate 4: ongoing/recovery pregnancy overlap rejected!
	g4In := baseIn
	g4In.Pregnancies = []PregnancyRecord{{
		MotherID: baseIn.Identity.ID, Outcome: PregnancyOutcomeLiveBirth,
		StartedAtSim: candSim.Add(-200 * 24 * time.Hour), RecoveryEndSim: candSim.Add(5 * 24 * time.Hour),
	}}
	g4Snap := mustReconstructTest(t, g4In)
	if r := ValidateFemaleBiologicalWindow(ValidateFemaleWindowInput{
		MotherState: g4Snap, ReconstructionInput: g4In, EggReserve: eggRef,
		CandidateConceptionSim: candSim, ProjectedBirthDate: projBirth, ProjectedRecoveryEndSim: projRec,
	}); r.Eligible || r.DenialCode != "FEMALE_PREGNANCY_OR_RECOVERY_OVERLAP" {
		t.Fatalf("Gate 4 failed: got %+v", r)
	}

	// Gate 5: forward lookahead collision with subsequent pregnancy rejected!
	g5In := baseIn
	nextStart := candSim.Add(180 * 24 * time.Hour)
	g5In.Pregnancies = []PregnancyRecord{{
		MotherID: baseIn.Identity.ID, Outcome: PregnancyOutcomeLiveBirth,
		StartedAtSim: nextStart, RecoveryEndSim: nextStart.Add(300 * 24 * time.Hour),
	}}
	g5Snap := mustReconstructTest(t, g5In)
	if r := ValidateFemaleBiologicalWindow(ValidateFemaleWindowInput{
		MotherState: g5Snap, ReconstructionInput: g5In, EggReserve: eggRef,
		CandidateConceptionSim: candSim, ProjectedBirthDate: projBirth, ProjectedRecoveryEndSim: projRec,
	}); r.Eligible || r.DenialCode != "FEMALE_FORWARD_PREGNANCY_COLLISION" || r.NextConflictingPregnancySim == nil {
		t.Fatalf("Gate 5 failed: got %+v", r)
	}

	// Gate 6: zero remaining oocytes rejected!
	zeroEgg := *eggRef
	zeroEgg.RemainingEggCount = 0
	if r := ValidateFemaleBiologicalWindow(ValidateFemaleWindowInput{
		MotherState: snap, ReconstructionInput: baseIn, EggReserve: &zeroEgg,
		CandidateConceptionSim: candSim, ProjectedBirthDate: projBirth, ProjectedRecoveryEndSim: projRec,
	}); r.Eligible || r.DenialCode != "FEMALE_EGG_RESERVE_DEPLETED" {
		t.Fatalf("Gate 6 failed: got %+v", r)
	}
}

func TestValidateSimulationPairEraLivenessAndBoundedModifiers(t *testing.T) {
	t.Parallel()

	ds := loadRealTestRefData(t)
	ownerID := mustTestUUIDv7(t)
	otherOwnerID := mustTestUUIDv7(t)
	groupID := mustTestUUIDv7(t)
	atSim := time.Date(1955, 6, 1, 14, 0, 0, 0, time.UTC)

	maleIn := makeAdultMale(t, ownerID, SimDate{Year: 1930, Month: 1, Day: 1}, BreastSizeMedium, atSim)
	femaleIn := makeAdultFemale(t, ownerID, SimDate{Year: 1931, Month: 1, Day: 1}, BreastSizeMedium, atSim)
	eggRef := &EggReserveRef{
		CharacterID:        femaleIn.Identity.ID,
		RemainingEggCount:  50000,
		ArtifactDEKWrapped: []byte("wrapped"),
	}

	// Valid PLAYER_STANDALONE pair outside all group timelines passes!
	oldExit := atSim.Add(-400 * 24 * time.Hour)
	oldParts := []GroupParticipation{{
		GroupID: groupID, CharacterID: maleIn.Identity.ID,
		Status: ParticipationStatusEnded, EntrySimDate: atSim.Add(-900 * 24 * time.Hour), ExitSimDate: &oldExit,
	}}
	okPair := ValidateSimulationPairAndTimelines(ValidateSimulationPairInput{
		Actor: Actor{UserID: ownerID, Role: RolePlayer}, Scope: SimulationScopePlayerStandalone,
		SimulatedAtSim: atSim, Protection: EncounterProtectionNone,
		MaleInput: maleIn, FemaleInput: femaleIn,
		MaleParticipations: oldParts, FemaleEggReserve: eggRef,
	}, ds)
	if !okPair.Valid || !okPair.FemaleBiologicalWindowEligible {
		t.Fatalf("expected valid PLAYER_STANDALONE pair, got %+v", okPair)
	}

	// Overlapping exited Group timeline rejected with TIMELINE_OVERLAP_FORBIDDEN!
	ovExit := atSim.Add(5 * 24 * time.Hour)
	ovPair := ValidateSimulationPairAndTimelines(ValidateSimulationPairInput{
		Actor: Actor{UserID: ownerID, Role: RolePlayer}, Scope: SimulationScopePlayerStandalone,
		SimulatedAtSim: atSim, Protection: EncounterProtectionNone,
		MaleInput: maleIn, FemaleInput: femaleIn,
		MaleParticipations: []GroupParticipation{{
			GroupID: groupID, Status: ParticipationStatusEnded,
			EntrySimDate: atSim.Add(-30 * 24 * time.Hour), ExitSimDate: &ovExit,
		}},
		FemaleEggReserve: eggRef,
	}, ds)
	if ovPair.Valid || ovPair.DenialCode != "TIMELINE_OVERLAP_FORBIDDEN" {
		t.Fatalf("expected TIMELINE_OVERLAP_FORBIDDEN, got %+v", ovPair)
	}

	// Non-mutual ownership rejected!
	femaleOther := femaleIn
	femaleOther.Identity.OwnerUserID = &otherOwnerID
	notMutual := ValidateSimulationPairAndTimelines(ValidateSimulationPairInput{
		Actor: Actor{UserID: ownerID, Role: RolePlayer}, Scope: SimulationScopePlayerStandalone,
		SimulatedAtSim: atSim, MaleInput: maleIn, FemaleInput: femaleOther,
	}, ds)
	if notMutual.Valid || notMutual.DenialCode != "PLAYER_STANDALONE_REQUIRES_MUTUAL_OWNERSHIP" {
		t.Fatalf("expected PLAYER_STANDALONE_REQUIRES_MUTUAL_OWNERSHIP, got %+v", notMutual)
	}

	// Era-alive & Unowned NPC eligibility edge cases.
	eraOK := VerifyEraAliveOwnedCharacter(VerifyEraAliveInput{
		Identity: maleIn.Identity, GroupID: groupID, OwnerUserID: ownerID, ReferenceSimDate: SimDate{Year: 1955, Month: 6, Day: 1},
	})
	if !eraOK.Eligible {
		t.Fatalf("expected eraOK, got %+v", eraOK)
	}
	childBornInGroup := femaleIn.Identity
	childBornInGroup.CreationSource = CreationSourceConception
	childBornInGroup.OriginGroupID = &groupID
	if childV := VerifyEraAliveOwnedCharacter(VerifyEraAliveInput{
		Identity: childBornInGroup, GroupID: groupID, OwnerUserID: ownerID, ReferenceSimDate: SimDate{Year: 1955, Month: 6, Day: 1},
	}); childV.Eligible || childV.DenialCode != "ORIGIN_GROUP_CHILD_LOCKED" {
		t.Fatalf("expected ORIGIN_GROUP_CHILD_LOCKED, got %+v", childV)
	}
	unownedNPC := maleIn.Identity
	unownedNPC.OwnerUserID = nil
	if npcV := VerifyUnownedNpcEligible(VerifyUnownedNpcInput{
		Identity: unownedNPC, GroupID: groupID, ReferenceSimDate: SimDate{Year: 1955, Month: 6, Day: 1},
		ClaimantUserID: &ownerID, ClaimantHasEraAlivePC: true,
	}); npcV.Eligible || npcV.DenialCode != "CLAIMANT_ALREADY_HAS_ERA_ALIVE_PC" {
		t.Fatalf("expected CLAIMANT_ALREADY_HAS_ERA_ALIVE_PC, got %+v", npcV)
	}

	// Safe rationale + weight/health bound checks.
	if _, err := ValidateSafeRationale("reason", "contains explicit violence", MaxAdjustmentReasonRunes, true); !errors.Is(err, ErrPolicyViolation) {
		t.Fatalf("expected ErrPolicyViolation, got %v", err)
	}
	if _, err := ValidateSafeRationale("reason", "Seasonal nutrition recovery", MaxAdjustmentReasonRunes, true); err != nil {
		t.Fatalf("unexpected valid rationale error: %v", err)
	}
	h := float32(170)
	if err := ValidateWeightAdjustmentBounds(&h, 65, 80, DefaultWeightAdjustmentConfig()); !errors.Is(err, ErrFailedPrecondition) {
		t.Fatalf("expected weight delta failure, got %v", err)
	}
	if _, _, _, err := ValidateHealthAdjustmentValue(HealthIndicatorHeart, GenderMale, maleIn.BaselineHealth, nil, "HEALTHY_SPORTY", 1); err != nil {
		t.Fatalf("unexpected 1-tier shift failure: %v", err)
	}
	if _, _, _, err := ValidateHealthAdjustmentValue(HealthIndicatorHeart, GenderMale, maleIn.BaselineHealth, nil, "ILL", 1); !errors.Is(err, ErrFailedPrecondition) {
		t.Fatalf("expected >1 tier shift rejection, got %v", err)
	}
	if !ParticipationRolePlayerCharacter.Valid() || !ParticipationRoleNPC.Valid() ||
		!ParticipationStatusActive.Valid() || !ParticipationStatusDeparted.Valid() || !ParticipationStatusEnded.Valid() {
		t.Fatal("expected participation enums to report Valid()")
	}
	if _, _, _, err := ValidateHealthAdjustmentValue(HealthIndicatorVaginismus, GenderMale, maleIn.BaselineHealth, nil, "true", 1); !errors.Is(err, ErrFailedPrecondition) {
		t.Fatalf("expected male VAGINISMUS rejection, got %v", err)
	}

	// Ovarian cycle phase modifiers across MENSTRUAL, OVULATION, and LUTEAL + GROUP active pair validation.
	ovSim := time.Date(1955, 6, 15, 14, 0, 0, 0, time.UTC)
	ovDate := SimDate{Year: 1955, Month: 6, Day: 15}
	femCycle := makeAdultFemale(t, ownerID, SimDate{Year: 1931, Month: 1, Day: 1}, BreastSizeMedium, ovSim)
	femCycle.GroupID = &groupID
	femCycle.MenstruationCycles = []MenstruationCycle{{
		ID: mustTestUUIDv7(t), CharacterID: femCycle.Identity.ID,
		StartDate: SimDate{Year: 1955, Month: 6, Day: 1}, EndDate: SimDate{Year: 1955, Month: 6, Day: 28},
		OvulationDate: &ovDate, CycleSource: "NATURAL",
	}}
	femCycleSnap := mustReconstructTest(t, femCycle)
	ovRes, err := EvaluateDesireState(femCycleSnap, femCycle, nil, ds)
	if err != nil || ovRes.Snapshot.CurrentDP <= 0 {
		t.Fatalf("EvaluateDesireState(ovulation): res=%+v err=%v", ovRes, err)
	}

	// GROUP scope with non-active character rejected cleanly.
	maleGroupIn := makeAdultMale(t, ownerID, SimDate{Year: 1930, Month: 1, Day: 1}, BreastSizeMedium, ovSim)
	grpPair := ValidateSimulationPairAndTimelines(ValidateSimulationPairInput{
		Actor: Actor{UserID: ownerID, Role: RoleGameMaster}, Scope: SimulationScopeGroup, GroupID: &groupID,
		SimulatedAtSim: ovSim, MaleInput: maleGroupIn, FemaleInput: femCycle,
		MaleParticipations: []GroupParticipation{{GroupID: groupID, Status: ParticipationStatusActive, EntrySimDate: ovSim.Add(-time.Hour)}},
	}, ds)
	if grpPair.Valid || grpPair.DenialCode != "PARTICIPANT_NOT_ACTIVE_IN_GROUP" {
		t.Fatalf("expected PARTICIPANT_NOT_ACTIVE_IN_GROUP, got %+v", grpPair)
	}
}

func minUUID(a, b uuid.UUID) uuid.UUID {
	if a.String() < b.String() {
		return a
	}
	return b
}

func maxUUID(a, b uuid.UUID) uuid.UUID {
	if a.String() >= b.String() {
		return a
	}
	return b
}

func mustTestUUIDv7(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	return id
}

func mustReconstructTest(t *testing.T, in StateReconstructionInput) CharacterStateSnapshot {
	t.Helper()
	snap, err := ReconstructStateAtSimTick(in)
	if err != nil {
		t.Fatalf("ReconstructStateAtSimTick: %v", err)
	}
	return snap
}
