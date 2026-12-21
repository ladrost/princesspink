// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"errors"
	"testing"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
)

func mustUUID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	return id
}

type reappearanceFixture struct {
	charID, group1, group2, pregID, childID, simRunID uuid.UUID
	pregStart, pregResolved, pregRecovery             time.Time
}

func newReappearanceFixture(t *testing.T, year int) reappearanceFixture {
	t.Helper()
	return reappearanceFixture{
		charID:       mustUUID(t),
		group1:       mustUUID(t),
		group2:       mustUUID(t),
		pregID:       mustUUID(t),
		childID:      mustUUID(t),
		simRunID:     mustUUID(t),
		pregStart:    time.Date(year, 2, 1, 0, 0, 0, 0, time.UTC),
		pregResolved: time.Date(year, 11, 8, 0, 0, 0, 0, time.UTC),
		pregRecovery: time.Date(year, 12, 20, 0, 0, 0, 0, time.UTC),
	}
}

func TestValidateHistoryAppendReplayImmutableAndReappearanceRules(t *testing.T) {
	t.Parallel()

	fx := newReappearanceFixture(t, 1940)
	charID, group1, group2, pregID, simRunID, childID := fx.charID, fx.group1, fx.group2, fx.pregID, fx.simRunID, fx.childID

	sealedSim := time.Date(1955, 6, 1, 0, 0, 0, 0, time.UTC)
	pregStart, pregResolved, pregRecovery := fx.pregStart, fx.pregResolved, fx.pregRecovery

	reappPreg := PregnancyRecord{
		ID:                      pregID,
		ChildCharacterID:        childID,
		MotherID:                charID,
		GroupID:                 &group2,
		SimulationRunID:         simRunID,
		Outcome:                 PregnancyOutcomeLiveBirth,
		StartedAtSim:            pregStart,
		ResolvedAtSim:           &pregResolved,
		RecoveryEndSim:          pregRecovery,
		IsReappearancePregnancy: true,
	}

	completedFemale := CharacterIdentity{
		ID:                   charID,
		CreationSource:       CreationSourceSystemSeed,
		Gender:               GenderFemale,
		BloodType:            BloodTypeONeg,
		LifecycleState:       LifecycleDeceased,
		LifeSimulationStatus: LifeSimulationStatusCompleted,
		SimulatedUntilSim:    &sealedSim,
		DateOfBirth:          &SimDate{Year: 1920, Month: 1, Day: 1},
		DateOfDeath:          &SimDate{Year: 1955, Month: 6, Day: 1},
	}

	// 1. Non-pregnancy write on COMPLETED character must fail with ErrReplayImmutable.
	err := ValidateHistoryAppend(AppendHistoryInput{
		Identity:        completedFemale,
		SourceGroupID:   &group2,
		EffectiveAtSim:  pregStart,
		AttributeDomain: AttributeDomainAnthropometric,
		AttributeKey:    "weight_kg",
		NewValueJSON:    []byte("64.5"),
		ChangeSource:    HistorySourceGMAdjustment,
		ServiceVersion:  "0.1.0",
	})
	if !errors.Is(err, ErrReplayImmutable) {
		t.Fatalf("expected ErrReplayImmutable on COMPLETED non-pregnancy write, got %v", err)
	}

	// 2. Disallowed immutable attribute during reappearance pregnancy (height_cm) must fail.
	err = ValidateHistoryAppend(AppendHistoryInput{
		Identity:                     completedFemale,
		Pregnancy:                    &reappPreg,
		SourceGroupID:                &group2,
		PregnancyID:                  &pregID,
		EffectiveAtSim:               time.Date(1940, 5, 1, 0, 0, 0, 0, time.UTC),
		AttributeDomain:              AttributeDomainAnthropometric,
		AttributeKey:                 "height_cm",
		NewValueJSON:                 []byte("170"),
		ChangeSource:                 HistorySourceReappearanceGestation,
		IsReappearancePregnancyWrite: true,
		ServiceVersion:               "0.1.0",
	})
	if !errors.Is(err, ErrReplayImmutable) {
		t.Fatalf("expected ErrReplayImmutable for immutable height_cm during reappearance pregnancy, got %v", err)
	}

	// 3. Monotonic rh_sensitized cannot revert from true -> false.
	err = ValidateHistoryAppend(AppendHistoryInput{
		Identity:                     completedFemale,
		PriorRhSensitized:            true,
		Pregnancy:                    &reappPreg,
		SourceGroupID:                &group2,
		PregnancyID:                  &pregID,
		EffectiveAtSim:               pregResolved,
		AttributeDomain:              AttributeDomainReproduction,
		AttributeKey:                 "rh_sensitized",
		NewValueJSON:                 []byte("false"),
		ChangeSource:                 HistorySourceReappearanceGestation,
		IsReappearancePregnancyWrite: true,
		ServiceVersion:               "0.1.0",
	})
	if !errors.Is(err, ErrBiologicalWindowBlocked) {
		t.Fatalf("expected ErrBiologicalWindowBlocked for reverting rh_sensitized, got %v", err)
	}

	// 4. Allowed allow-listed maternal breast expansion inside [started_at_sim, recovery_end_sim] succeeds.
	err = ValidateHistoryAppend(AppendHistoryInput{
		Identity:                     completedFemale,
		Pregnancy:                    &reappPreg,
		SourceGroupID:                &group2,
		PregnancyID:                  &pregID,
		EffectiveAtSim:               time.Date(1940, 7, 1, 0, 0, 0, 0, time.UTC),
		AttributeDomain:              AttributeDomainAppearance,
		AttributeKey:                 "breast_volume_ml",
		NewValueJSON:                 []byte("580.0"),
		ChangeSource:                 HistorySourceReappearanceGestation,
		IsReappearancePregnancyWrite: true,
		ServiceVersion:               "0.1.0",
	})
	if err != nil {
		t.Fatalf("expected allowed reappearance pregnancy write to succeed, got %v", err)
	}

	// 5. LIVE_SIMULATING character blocks manual edit at T_sim <= simulated_until_sim and cross-group writes.
	liveSim := completedFemale
	liveSim.LifecycleState = LifecycleAlive
	liveSim.LifeSimulationStatus = LifeSimulationStatusLiveSimulating
	liveSim.DateOfDeath = nil
	err = ValidateHistoryAppend(AppendHistoryInput{
		Identity:          liveSim,
		ActiveLiveGroupID: &group1,
		SourceGroupID:     &group1,
		EffectiveAtSim:    sealedSim,
		AttributeDomain:   AttributeDomainAnthropometric,
		AttributeKey:      "weight_kg",
		NewValueJSON:      []byte("63.0"),
		ChangeSource:      HistorySourceGMAdjustment,
		ServiceVersion:    "0.1.0",
	})
	if !errors.Is(err, ErrReplayImmutable) {
		t.Fatalf("expected ErrReplayImmutable on manual edit at simulated_until_sim, got %v", err)
	}
}

func TestReconstructStateAtSimTickTemporalPrecedenceAndZeroLeakage(t *testing.T) {
	t.Parallel()

	fx := newReappearanceFixture(t, 1945)
	charID, group1, group2, pregID, childID, simRunID := fx.charID, fx.group1, fx.group2, fx.pregID, fx.childID, fx.simRunID

	conceivedAt := time.Date(1920, 1, 1, 0, 0, 0, 0, time.UTC)
	dob := SimDate{Year: 1920, Month: 10, Day: 1}
	dod := SimDate{Year: 1980, Month: 6, Day: 15}
	sealedUntil := time.Date(1980, 6, 15, 0, 0, 0, 0, time.UTC)
	pregStart, pregResolved, pregRecovery := fx.pregStart, fx.pregResolved, fx.pregRecovery

	baseIdentity := CharacterIdentity{
		ID:                   charID,
		OriginGroupID:        &group1,
		CreationSource:       CreationSourceConception,
		Name:                 "Elena",
		Gender:               GenderFemale,
		BloodType:            BloodTypeONeg,
		LifecycleState:       LifecycleDeceased,
		LifeSimulationStatus: LifeSimulationStatusCompleted,
		SimulatedUntilSim:    &sealedUntil,
		ConceivedAtSim:       &conceivedAt,
		DateOfBirth:          &dob,
		DateOfDeath:          &dod,
		NaturalCauseCategory: NaturalCauseSenescence,
	}

	h := func(ts time.Time, dom AttributeDomain, key, val string, reapp bool) AttributeHistoryEntry {
		entry := AttributeHistoryEntry{
			ID:                           mustUUID(t),
			CharacterID:                  charID,
			EffectiveAtSim:               ts,
			AttributeDomain:              dom,
			AttributeKey:                 key,
			NewValueJSON:                 []byte(val),
			ChangeSource:                 HistorySourceSimTick,
			IsReappearancePregnancyWrite: reapp,
			ServiceVersion:               "0.1.0",
			RecordedAt:                   ts,
		}
		if reapp {
			entry.PregnancyID = &pregID
			entry.SourceGroupID = &group2
			entry.ChangeSource = HistorySourceReappearanceGestation
		}
		return entry
	}

	history := []AttributeHistoryEntry{
		h(time.Date(1920, 4, 1, 0, 0, 0, 0, time.UTC), AttributeDomainLifecycle, "lifecycle_state", `"GESTATING"`, false),
		h(time.Date(1938, 10, 1, 0, 0, 0, 0, time.UTC), AttributeDomainAnthropometric, "weight_kg", `58.0`, false),
		h(time.Date(1938, 10, 1, 0, 0, 0, 0, time.UTC), AttributeDomainIntercourse, "fertility_score", `82.0`, false),
		h(time.Date(1938, 10, 1, 0, 0, 0, 0, time.UTC), AttributeDomainIntercourse, "desire_points_max", `30`, false),
		h(time.Date(1938, 10, 1, 0, 0, 0, 0, time.UTC), AttributeDomainIntercourse, "desire_points_current", `24`, false),
		// Baseline row inside reappearance pregnancy window that MUST NOT override pregnancy write during [pregStart, pregRecovery)
		h(time.Date(1945, 7, 1, 0, 0, 0, 0, time.UTC), AttributeDomainAnthropometric, "weight_kg", `59.0`, false),
		// Reappearance pregnancy writes during [pregStart, pregRecovery)
		h(time.Date(1945, 5, 1, 0, 0, 0, 0, time.UTC), AttributeDomainAnthropometric, "weight_kg", `68.5`, true),
		h(time.Date(1945, 5, 1, 0, 0, 0, 0, time.UTC), AttributeDomainIntercourse, "fertility_score", `0`, true),
		h(time.Date(1945, 5, 1, 0, 0, 0, 0, time.UTC), AttributeDomainAppearance, "breast_volume_ml", `610.0`, true),
		h(time.Date(1945, 5, 1, 0, 0, 0, 0, time.UTC), AttributeDomainHealth, "breast_ache_score", `45`, true),
		h(time.Date(1945, 5, 1, 0, 0, 0, 0, time.UTC), AttributeDomainHealth, "breast_ache_severity", `"MODERATE"`, true),
		h(pregResolved, AttributeDomainReproduction, "rh_sensitized", `true`, true),
		// Future tick entry that must NEVER leak at earlier T_sim
		h(time.Date(1960, 1, 1, 0, 0, 0, 0, time.UTC), AttributeDomainAnthropometric, "weight_kg", `72.0`, false),
	}

	pregs := []PregnancyRecord{
		{
			ID:                      pregID,
			ChildCharacterID:        childID,
			MotherID:                charID,
			GroupID:                 &group2,
			SimulationRunID:         simRunID,
			Outcome:                 PregnancyOutcomeLiveBirth,
			IsClinicallyRecognized:  true,
			StartedAtSim:            pregStart,
			ResolvedAtSim:           &pregResolved,
			RecoveryEndSim:          pregRecovery,
			IsReappearancePregnancy: true,
		},
	}

	cycles := []MenstruationCycle{
		{
			ID:          mustUUID(t),
			CharacterID: charID,
			StartDate:   SimDate{Year: 1945, Month: 4, Day: 1}, // overlaps reapp pregnancy -> must be superseded!
			EndDate:     SimDate{Year: 1945, Month: 4, Day: 28},
		},
		{
			ID:          mustUUID(t),
			CharacterID: charID,
			StartDate:   SimDate{Year: 1946, Month: 2, Day: 1}, // after recovery_end_sim -> active!
			EndDate:     SimDate{Year: 1946, Month: 2, Day: 28},
		},
	}

	baseBreast := &BreastProfile{
		BreastVolumeML:           420,
		BreastSizeBand:           BreastSizeMedium,
		BreastAgeAppearanceStage: BreastStageYouthfulFirm,
		BreastFirmnessIndex:      78,
		DesireComfortFactor:      0.85,
		BreastCancerGeneticRisk:  2.4,
	}
	baseFemale := &FemaleReproductiveProfile{
		DateOfFirstMenstruation: &SimDate{Year: 1933, Month: 5, Day: 1},
		DateOfFirstOvulation:    &SimDate{Year: 1934, Month: 2, Day: 1},
		ClimacteriumState:       ClimacteriumReproductive,
	}

	// 1. Pre-conception returns ErrNotFound.
	_, err := ReconstructStateAtSimTick(StateReconstructionInput{
		Identity: baseIdentity,
		AtSim:    time.Date(1919, 12, 31, 0, 0, 0, 0, time.UTC),
	})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound prior to conception, got %v", err)
	}

	// 2. Pre-birth GESTATING state hides future DOB/DOD and keeps desire nil.
	gestSnap, err := ReconstructStateAtSimTick(StateReconstructionInput{
		Identity: baseIdentity,
		AtSim:    time.Date(1920, 6, 1, 0, 0, 0, 0, time.UTC),
		History:  history,
	})
	if err != nil {
		t.Fatalf("pre-birth snapshot: %v", err)
	}
	if gestSnap.Identity.LifecycleState != LifecycleGestating || gestSnap.Identity.DateOfBirth != nil || gestSnap.Identity.DateOfDeath != nil {
		t.Fatalf("unexpected pre-birth identity leakage: %+v", gestSnap.Identity)
	}

	// 3. Inside §2.8.3 reappearance pregnancy window: pregnancy writes win over baseline (68.5 vs 59.0), cycle superseded, zero future DOD leakage.
	inPregSnap, err := ReconstructStateAtSimTick(StateReconstructionInput{
		Identity:            baseIdentity,
		AtSim:               time.Date(1945, 8, 1, 0, 0, 0, 0, time.UTC),
		GroupID:             &group2,
		DiscoveryMode:       DiscoveryModeRealisticFog,
		BaselineBreast:      baseBreast,
		BaselineFemaleRepro: baseFemale,
		History:             history,
		Pregnancies:         pregs,
		MenstruationCycles:  cycles,
	})
	if err != nil {
		t.Fatalf("in-pregnancy snapshot: %v", err)
	}
	if inPregSnap.Identity.LifecycleState != LifecycleAlive || inPregSnap.Identity.DateOfDeath != nil {
		t.Fatalf("expected ALIVE with nil DateOfDeath at 1945, got %+v", inPregSnap.Identity)
	}
	if inPregSnap.ActiveReappearancePregnancyID == nil || *inPregSnap.ActiveReappearancePregnancyID != pregID {
		t.Fatalf("expected active reappearance pregnancy ID %s, got %v", pregID, inPregSnap.ActiveReappearancePregnancyID)
	}
	if inPregSnap.WeightKG == nil || *inPregSnap.WeightKG != 68.5 {
		t.Fatalf("expected reappearance pregnancy weight 68.5 overriding baseline 59.0, got %v", inPregSnap.WeightKG)
	}
	if inPregSnap.CurrentCycleStart != nil {
		t.Fatalf("expected overlapping baseline cycle in April 1945 to be logically superseded, got %+v", inPregSnap.CurrentCycleStart)
	}
	if inPregSnap.BreastProfile.BreastCancerGeneticRisk != 0 {
		t.Fatal("expected BreastCancerGeneticRisk masked under REALISTIC_FOG")
	}

	// 4. Post-recovery_end_sim: baseline weight (59.0) & non-pregnant breast volume (420) converge back,
	//    while monotonic rh_sensitized stays true permanently and post-recovery cycle activates.
	postSnap, err := ReconstructStateAtSimTick(StateReconstructionInput{
		Identity:            baseIdentity,
		AtSim:               time.Date(1946, 2, 10, 0, 0, 0, 0, time.UTC),
		GroupID:             &group2,
		DiscoveryMode:       DiscoveryModeClinicalTransparent,
		BaselineBreast:      baseBreast,
		BaselineFemaleRepro: baseFemale,
		History:             history,
		Pregnancies:         pregs,
		MenstruationCycles:  cycles,
	})
	if err != nil {
		t.Fatalf("post-recovery snapshot: %v", err)
	}
	if postSnap.ActiveReappearancePregnancyID != nil {
		t.Fatalf("expected nil ActiveReappearancePregnancyID after recovery_end_sim, got %v", postSnap.ActiveReappearancePregnancyID)
	}
	if postSnap.WeightKG == nil || *postSnap.WeightKG != 59.0 {
		t.Fatalf("expected baseline weight 59.0 restored after recovery_end_sim (and no 1960 leak), got %v", postSnap.WeightKG)
	}
	if postSnap.BreastProfile.BreastVolumeML != 420 {
		t.Fatalf("expected baseline breast volume 420 restored after recovery_end_sim, got %v", postSnap.BreastProfile.BreastVolumeML)
	}
	if !postSnap.FemaleReproduction.RhSensitized {
		t.Fatal("expected monotonic rh_sensitized=true to persist after recovery_end_sim")
	}
	if postSnap.CurrentCycleStart == nil || postSnap.CurrentCycleStart.Year != 1946 {
		t.Fatalf("expected Feb 1946 cycle active, got %+v", postSnap.CurrentCycleStart)
	}

	// 5. Deceased snapshot exposes death metadata and locks desire to 0/0 DECEASED.
	deadSnap, err := ReconstructStateAtSimTick(StateReconstructionInput{
		Identity:            baseIdentity,
		AtSim:               time.Date(1985, 1, 1, 0, 0, 0, 0, time.UTC),
		DiscoveryMode:       DiscoveryModeClinicalTransparent,
		BaselineBreast:      baseBreast,
		BaselineFemaleRepro: baseFemale,
		History:             history,
		Pregnancies:         pregs,
	})
	if err != nil {
		t.Fatalf("deceased snapshot: %v", err)
	}
	if deadSnap.Identity.LifecycleState != LifecycleDeceased || deadSnap.Identity.DateOfDeath == nil {
		t.Fatalf("expected DECEASED identity at 1985, got %+v", deadSnap.Identity)
	}
	if deadSnap.Desire.DesireState != DesireStateDeceased || deadSnap.Desire.MaxDP != 0 {
		t.Fatalf("expected DECEASED 0/0 DP, got %+v", deadSnap.Desire)
	}
}

func TestEnumsMaleRefractoryChildLockDrugsAndCheckpointOverlay(t *testing.T) {
	t.Parallel()

	if !GenderFemale.Valid() || Gender("X").Valid() {
		t.Fatal("Gender.Valid mismatch")
	}
	if !BloodTypeONeg.Valid() || BloodType("Z+").Valid() {
		t.Fatal("BloodType.Valid mismatch")
	}
	if !CreationSourceGMNPC.Valid() || CreationSource("BAD").Valid() {
		t.Fatal("CreationSource.Valid mismatch")
	}
	if !LifecycleGestating.Valid() || LifecycleState("BAD").Valid() {
		t.Fatal("LifecycleState.Valid mismatch")
	}
	if !LifeSimulationStatusCompleted.Valid() || LifeSimulationStatus("BAD").Valid() {
		t.Fatal("LifeSimulationStatus.Valid mismatch")
	}
	if !AttributeDomainHealth.Valid() || AttributeDomain("BAD").Valid() {
		t.Fatal("AttributeDomain.Valid mismatch")
	}

	maleID := mustUUID(t)
	groupID := mustUUID(t)
	atSim := time.Date(1950, 5, 1, 0, 0, 0, 0, time.UTC)
	futureStop := time.Date(1951, 1, 1, 0, 0, 0, 0, time.UTC)
	refracUntil := atSim.Add(25 * time.Minute)

	// Adolescent male (< 18) masks visual preferences and locks DP to 0/0 PRE_PUBERTAL.
	minorSnap, err := ReconstructStateAtSimTick(StateReconstructionInput{
		Identity: CharacterIdentity{
			ID:                   maleID,
			CreationSource:       CreationSourceSystemSeed,
			Gender:               GenderMale,
			BloodType:            BloodTypeAPos,
			LifecycleState:       LifecycleAlive,
			LifeSimulationStatus: LifeSimulationStatusLiveSimulating,
			DateOfBirth:          &SimDate{Year: 1935, Month: 1, Day: 1},
		},
		AtSim: atSim,
		BaselineMaleRepro: &MaleReproductiveProfile{
			PreferredBreastSizeBand:   BreastSizeLarge,
			BreastPreferenceTolerance: 1.0,
			BreastVisualSalience:      0.8,
			ErectionQuality:           85,
		},
	})
	if err != nil {
		t.Fatalf("minor male snapshot: %v", err)
	}
	if minorSnap.Desire.DesireState != DesireStatePrePubertal || minorSnap.Desire.MaxDP != 0 {
		t.Fatalf("expected PRE_PUBERTAL 0/0 DP for minor, got %+v", minorSnap.Desire)
	}
	if minorSnap.MaleReproduction.PreferredBreastSizeBand != BreastSizePrePubertal {
		t.Fatalf("expected masked PreferredBreastSizeBand for <18 male, got %s", minorSnap.MaleReproduction.PreferredBreastSizeBand)
	}

	// Adult male with REPLAY_IMMUTABLE Group checkpoint overlay in refractory lockout + future-stopped drug masking.
	adultSnap, err := ReconstructStateAtSimTick(StateReconstructionInput{
		Identity: CharacterIdentity{
			ID:                   maleID,
			CreationSource:       CreationSourceSystemSeed,
			Gender:               GenderMale,
			BloodType:            BloodTypeAPos,
			LifecycleState:       LifecycleAlive,
			LifeSimulationStatus: LifeSimulationStatusCompleted,
			DateOfBirth:          &SimDate{Year: 1925, Month: 1, Day: 1},
		},
		AtSim:         atSim,
		GroupID:       &groupID,
		DiscoveryMode: DiscoveryModeRealisticFog,
		BaselineIntercourse: &IntercourseProfile{
			DesirePointsMax:     36,
			DesirePointsCurrent: 30,
		},
		BaselineMaleRepro: &MaleReproductiveProfile{
			ErectionQuality:    88,
			EjaculationQuality: 90,
		},
		GroupDesireCheckpoint: &GroupDesireCheckpoint{
			GroupID:                  groupID,
			CharacterID:              maleID,
			DesirePointsCurrent:      0,
			DesireRefractoryUntilSim: &refracUntil,
			LastDesireEventAtSim:     atSim.Add(-5 * time.Minute),
		},
		MedicalDrugs: []MedicalDrugInterval{
			{
				DrugCode:     MedicalDrugViagra,
				IsActive:     false,
				StartedAtSim: time.Date(1950, 1, 1, 0, 0, 0, 0, time.UTC),
				StoppedAtSim: &futureStop,
			},
			{
				DrugCode:     MedicalDrugViagra,
				IsActive:     true,
				StartedAtSim: time.Date(1952, 1, 1, 0, 0, 0, 0, time.UTC),
			},
		},
		EjaculationTimestamps: []time.Time{
			atSim.Add(-time.Hour),
			atSim.Add(time.Hour), // future ejaculation must not leak
		},
	})
	if err != nil {
		t.Fatalf("adult male snapshot: %v", err)
	}
	if adultSnap.Desire.DesireState != DesireStateRefractorySatisfied || adultSnap.Desire.ErectionAchievable || adultSnap.Desire.EffectiveErectionQuality != 0 {
		t.Fatalf("expected REFRACTORY_SATISFIED zero erection (never bypassed even by VIAGRA), got %+v", adultSnap.Desire)
	}
	if !adultSnap.Desire.IsGroupCheckpointOverlay {
		t.Fatal("expected IsGroupCheckpointOverlay=true")
	}
	if len(adultSnap.MedicalDrugs) != 1 || !adultSnap.MedicalDrugs[0].IsActive || adultSnap.MedicalDrugs[0].StoppedAtSim != nil {
		t.Fatalf("expected future drug stop & future start masked cleanly, got %+v", adultSnap.MedicalDrugs)
	}
	if len(adultSnap.RecentEjaculationTimestamps) != 1 {
		t.Fatalf("expected future ejaculation filtered out, got %v", adultSnap.RecentEjaculationTimestamps)
	}

	// Verify ValidateHistoryAppend edge guards & SimDate boundary arithmetic.
	dob := SimDate{Year: 2000, Month: 10, Day: 15}
	if got := dob.AgeYearsAt(SimDate{Year: 2018, Month: 10, Day: 14}); got != 17 {
		t.Fatalf("AgeYearsAt one day before 18th birthday = %d, want 17", got)
	}
	if got := dob.AgeYearsAt(SimDate{Year: 2018, Month: 10, Day: 15}); got != 18 {
		t.Fatalf("AgeYearsAt on 18th birthday = %d, want 18", got)
	}

	validMale := CharacterIdentity{
		ID:                   maleID,
		CreationSource:       CreationSourceSystemSeed,
		Gender:               GenderMale,
		BloodType:            BloodTypeOPos,
		LifecycleState:       LifecycleAlive,
		LifeSimulationStatus: LifeSimulationStatusLiveSimulating,
		DateOfBirth:          &SimDate{Year: 1925, Month: 1, Day: 1},
		DateOfDeath:          &SimDate{Year: 1950, Month: 5, Day: 1},
	}
	for _, badIn := range []AppendHistoryInput{
		{AttributeDomain: AttributeDomainHealth, AttributeKey: "k", NewValueJSON: []byte("1"), ChangeSource: HistorySourceSimTick, ServiceVersion: "0.1.0", EffectiveAtSim: atSim},
		{Identity: validMale, AttributeDomain: AttributeDomain("BAD"), AttributeKey: "k", NewValueJSON: []byte("1"), ChangeSource: HistorySourceSimTick, ServiceVersion: "0.1.0", EffectiveAtSim: atSim},
		{Identity: validMale, AttributeDomain: AttributeDomainHealth, AttributeKey: "", NewValueJSON: []byte("1"), ChangeSource: HistorySourceSimTick, ServiceVersion: "0.1.0", EffectiveAtSim: atSim},
		{Identity: validMale, AttributeDomain: AttributeDomainHealth, AttributeKey: "k", NewValueJSON: []byte("1"), ChangeSource: HistoryChangeSource("BAD"), ServiceVersion: "0.1.0", EffectiveAtSim: atSim},
		{Identity: validMale, AttributeDomain: AttributeDomainHealth, AttributeKey: "k", NewValueJSON: []byte("1"), ChangeSource: HistorySourceSimTick, ServiceVersion: "", EffectiveAtSim: atSim},
		{Identity: validMale, AttributeDomain: AttributeDomainHealth, AttributeKey: "k", NewValueJSON: []byte("not-json"), ChangeSource: HistorySourceSimTick, ServiceVersion: "0.1.0", EffectiveAtSim: atSim},
		{Identity: validMale, AttributeDomain: AttributeDomainHealth, AttributeKey: "k", NewValueJSON: []byte("1"), ChangeSource: HistorySourceReappearanceGestation, ServiceVersion: "0.1.0", EffectiveAtSim: atSim},
		{Identity: validMale, AttributeDomain: AttributeDomainHealth, AttributeKey: "k", NewValueJSON: []byte("1"), ChangeSource: HistorySourceSimTick, IsReappearancePregnancyWrite: true, ServiceVersion: "0.1.0", EffectiveAtSim: atSim},
		{Identity: validMale, AttributeDomain: AttributeDomainHealth, AttributeKey: "k", NewValueJSON: []byte("1"), ChangeSource: HistorySourceSimTick, ServiceVersion: "0.1.0", EffectiveAtSim: atSim.Add(48 * time.Hour)},
	} {
		if vErr := ValidateHistoryAppend(badIn); vErr == nil {
			t.Fatalf("expected validation error for input %+v", badIn)
		}
	}
}
