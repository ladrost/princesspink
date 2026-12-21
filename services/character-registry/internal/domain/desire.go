// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
	"github.com/ladrost/princesspink/services/character-registry/internal/refdata"
)

const (
	viagraErectionBoost       = 12.0
	hoursPerDay               = 24
	minutesPerHour            = 60
	defaultTemperament        = 1.0
	defaultBondBufferWeight   = 0.65
	defaultPartnerVisualDelta = 0.18
)

// evaluatePartnerVisualAffinity computes deterministic dual-age-modulated adult
// male breast visual affinity and pair DP willingness modifiers using the
// verified mammary_reference_curves.sqlite dataset (ADR-0021). Under-18 or
// pre-pubertal/developing characters unconditionally yield neutral zero affinity.
func evaluatePartnerVisualAffinity(
	maleSnap CharacterStateSnapshot,
	femaleSnap CharacterStateSnapshot,
	bond *PartnerBond,
	atSim time.Time,
	ds *refdata.LoadedDatasets,
) PartnerVisualAffinity {
	res := PartnerVisualAffinity{
		MaleCharacterID:          maleSnap.Identity.ID,
		FemaleCharacterID:        femaleSnap.Identity.ID,
		AtSim:                    atSim.UTC(),
		RecoveryVisualMultiplier: 1.0,
	}
	if ds != nil {
		res.MammaryCurveVersion = ds.MammaryVersion
	}
	if ds == nil || maleSnap.Identity.Gender != GenderMale || femaleSnap.Identity.Gender != GenderFemale {
		return res
	}
	if maleSnap.Identity.DateOfBirth == nil || femaleSnap.Identity.DateOfBirth == nil {
		return res
	}
	atDate := SimDateFromTimeUTC(atSim)
	maleAge := maleSnap.Identity.DateOfBirth.AgeYearsAt(atDate)
	femaleAge := femaleSnap.Identity.DateOfBirth.AgeYearsAt(atDate)
	adultFloor := max(adultSimulationAgeYears, ds.MammaryBounds.AdultAgeFloorYears)
	if maleAge < adultFloor || femaleAge < adultFloor {
		return res
	}
	if maleSnap.MaleReproduction == nil || femaleSnap.BreastProfile == nil {
		return res
	}
	mr := maleSnap.MaleReproduction
	bp := femaleSnap.BreastProfile
	if !isAdultBreastBand(bp.BreastSizeBand) || !isAdultBreastBand(mr.PreferredBreastSizeBand) {
		return res
	}
	if bp.BreastAgeAppearanceStage == "" || bp.BreastAgeAppearanceStage == BreastStagePrePubertal || bp.BreastAgeAppearanceStage == BreastStageAdolescentMaturing {
		return res
	}

	femaleBandIdx, okFemale := ds.SizeBandIndex(string(bp.BreastSizeBand))
	malePrefIdx, okMale := ds.SizeBandIndex(string(mr.PreferredBreastSizeBand))
	if !okFemale || !okMale {
		return res
	}

	tol := clampFloat(float64(mr.BreastPreferenceTolerance), ds.MammaryBounds.PreferenceToleranceMin, ds.MammaryBounds.PreferenceToleranceMax)
	if mr.BreastPreferenceTolerance == 0 {
		tol = clampFloat(1.8, ds.MammaryBounds.PreferenceToleranceMin, ds.MammaryBounds.PreferenceToleranceMax)
	}
	sal := clampFloat(float64(mr.BreastVisualSalience), ds.MammaryBounds.VisualSalienceMin, ds.MammaryBounds.VisualSalienceMax)
	if mr.BreastVisualSalience == 0 {
		sal = clampFloat(0.6, ds.MammaryBounds.VisualSalienceMin, ds.MammaryBounds.VisualSalienceMax)
	}

	sizeDist := math.Abs(float64(femaleBandIdx - malePrefIdx))
	sizeRatio := sizeDist / tol
	sizeMatch := math.Exp(-0.5 * sizeRatio * sizeRatio)

	maleCurve, okReact := ds.MaleAgeReactivityFor(maleAge)
	if !okReact {
		return res
	}

	parityBand := parityBandForCount(0)
	if femaleSnap.FemaleReproduction != nil {
		parityBand = parityBandForCount(femaleSnap.FemaleReproduction.LiveBirthParity)
	}
	femaleCurve, okFemCurve := ds.FirmnessVisualFor(femaleAge, parityBand)
	ownCohortCurve, okCohort := ds.FirmnessVisualFor(maleAge, parityBandForCount(0))

	stageVisual := stageVisualFallback(bp.BreastAgeAppearanceStage)
	if okFemCurve && femaleCurve.AgeVisualBaseline > 0 {
		stageVisual = femaleCurve.AgeVisualBaseline
	}
	firmNorm := clampFloat(float64(bp.BreastFirmnessIndex)/100.0, 0.10, 1.00)
	baseVisual := clampFloat(0.60*stageVisual+0.40*firmNorm, 0.0, 1.0)

	cohortTarget := baseVisual
	if okCohort && ownCohortCurve.AgeVisualBaseline > 0 {
		cohortTarget = clampFloat(ownCohortCurve.AgeVisualBaseline, 0.10, 1.0)
	}
	adaptGain := maleCurve.OwnCohortAdaptation * math.Max(0.0, 1.0-cohortTarget)
	bondNorm := 0.0
	if bond != nil {
		bondNorm = clampFloat(float64(bond.SynchronyScore)/100.0, 0.0, 1.0)
	}
	ageVisual := clampFloat(baseVisual+adaptGain+0.15*bondNorm*(1.0-baseVisual), 0.0, 1.0)

	wSize := ds.MammaryBounds.AffinitySizeWeight
	wAge := ds.MammaryBounds.AffinityAgeWeight
	rawScore := sal * maleCurve.ReactivityMultiplier * (wSize*(2.0*sizeMatch-1.0) + wAge*(2.0*ageVisual-1.0))
	if rawScore < 0 && bond != nil {
		bufferWeight := maleCurve.BondBufferWeight
		if bufferWeight <= 0 {
			bufferWeight = defaultBondBufferWeight
		}
		rawScore *= 1.0 - bufferWeight*bondNorm
	}

	affinity := clampFloat(rawScore, -1.0, 1.0)
	res.AffinityScore = float32(affinity)

	deadZone := ds.MammaryBounds.AffinityDeadZoneAbs
	switch {
	case affinity >= deadZone:
		bonus := int32(math.Round(ds.MammaryBounds.AffinityLikedMaxDPBonus * affinity))
		res.DeltaDPPartner = max(int32(1), min(int32(ds.MammaryBounds.AffinityLikedMaxDPBonus), bonus))
		res.ErectionArousalDelta = float32(clampFloat(3.0+7.0*affinity, 3.0, 10.0))
	case affinity <= -deadZone:
		penalty := int32(math.Round(ds.MammaryBounds.AffinityDislikedMaxPenalty * affinity))
		minNeg := -int32(ds.MammaryBounds.AffinityDislikedMaxPenalty)
		res.DeltaDPPartner = min(int32(-1), max(minNeg, penalty))
	}

	if bond != nil {
		minVis := ds.DesireBounds.PartnerVisualMinMultiplier
		maxVis := ds.DesireBounds.PartnerVisualMaxMultiplier
		if minVis <= 0 {
			minVis = 0.85
		}
		if maxVis <= 0 {
			maxVis = 1.18
		}
		res.RecoveryVisualMultiplier = float32(clampFloat(1.0+defaultPartnerVisualDelta*affinity, minVis, maxVis))
	}
	return res
}

// EvaluateDesireState executes the single authoritative ADR-0020 lazy piecewise
// saturating Desire Points integration over verified desire_reference_curves.sqlite
// and mammary_reference_curves.sqlite, combining REPLAY_IMMUTABLE Group checkpoint
// overlays, zero-DP / refractory male zero-erection invariants, female mastalgia
// comfort applied once, adult male breast visual affinity, and REALISTIC_FOG cues.
func EvaluateDesireState(
	charSnap CharacterStateSnapshot,
	in StateReconstructionInput,
	partnerSnap *CharacterStateSnapshot,
	ds *refdata.LoadedDatasets,
) (DesireEvaluationResult, error) {
	if ds == nil || len(ds.BaseDPCurves) == 0 || len(ds.BaseRecoveryCurves) == 0 {
		return DesireEvaluationResult{}, fmt.Errorf("%w: desire and mammary reference SQLite datasets must be loaded", ErrFailedPrecondition)
	}

	cutoff := charSnap.AtSim.UTC()
	out := DesireEvaluationResult{
		Snapshot: DesireSnapshot{
			CharacterID:              charSnap.Identity.ID,
			CurveVersion:             ds.DesireVersion,
			IsGroupCheckpointOverlay: charSnap.Desire != nil && charSnap.Desire.IsGroupCheckpointOverlay,
		},
	}

	if charSnap.Identity.LifecycleState == LifecycleDeceased {
		out.Snapshot.DesireState = DesireStateDeceased
		return out, nil
	}
	if charSnap.Identity.DateOfBirth == nil {
		out.Snapshot.DesireState = DesireStatePrePubertal
		return out, nil
	}

	atDate := SimDateFromTimeUTC(cutoff)
	ageYears := charSnap.Identity.DateOfBirth.AgeYearsAt(atDate)
	adultFloor := max(adultSimulationAgeYears, ds.DesireBounds.AdultAgeFloorYears)
	if ageYears < adultFloor || !isPubertyReached(charSnap, atDate) {
		out.Snapshot.DesireState = DesireStatePrePubertal
		return out, nil
	}

	genderStr := string(charSnap.Identity.Gender)
	baseDPCurve, okDP := ds.BaseDPFor(genderStr, ageYears)
	baseRecCurve, okRec := ds.BaseRecoveryFor(genderStr, ageYears)
	if !okDP || !okRec {
		return DesireEvaluationResult{}, fmt.Errorf("%w: missing SQLite desire curve for %s age %d", ErrFailedPrecondition, genderStr, ageYears)
	}

	var (
		bond            *PartnerBond
		partnerAffinity *PartnerVisualAffinity
	)
	if partnerSnap != nil {
		bond = findActiveBond(charSnap.PartnerBonds, partnerSnap.Identity.ID, in.GroupID)
		switch {
		case charSnap.Identity.Gender == GenderMale && partnerSnap.Identity.Gender == GenderFemale:
			aff := evaluatePartnerVisualAffinity(charSnap, *partnerSnap, bond, cutoff, ds)
			partnerAffinity = &aff
		case charSnap.Identity.Gender == GenderFemale && partnerSnap.Identity.Gender == GenderMale:
			aff := evaluatePartnerVisualAffinity(*partnerSnap, charSnap, bond, cutoff, ds)
			partnerAffinity = &aff
		}
		out.PartnerAffinity = partnerAffinity
	}

	dpMult, recMult, pills := collectDesireModifiers(charSnap, in, partnerAffinity, bond, atDate, cutoff, ds)
	dpMult = clampFloat(dpMult, ds.DesireBounds.MinMultiplier, ds.DesireBounds.MaxMultiplier)
	recMult = clampFloat(recMult, ds.DesireBounds.MinMultiplier, ds.DesireBounds.MaxMultiplier)

	temperament := defaultTemperament
	if charSnap.Intercourse != nil && charSnap.Intercourse.DesireGeneticTemperament > 0 {
		temperament = clampFloat(float64(charSnap.Intercourse.DesireGeneticTemperament), 0.80, 1.20)
	}

	rawMax := math.Round(baseDPCurve.BaseDPMax * temperament * dpMult)
	maxDP := int32(clampFloat(rawMax, float64(ds.DesireBounds.MinAdultDP), float64(ds.DesireBounds.MaxAdultDPCap)))
	out.Snapshot.MaxDP = maxDP

	cpDP, cpTime, refracUntil, overlay := resolveDesireCheckpoint(charSnap, in, maxDP, cutoff)
	out.Snapshot.IsGroupCheckpointOverlay = overlay

	viagraActive := hasActiveDrug(charSnap.MedicalDrugs, MedicalDrugViagra)
	inRefractory := charSnap.Identity.Gender == GenderMale && refracUntil != nil && cutoff.Before(*refracUntil)
	if inRefractory {
		out.Snapshot.RefractoryUntilSim = refracUntil
	}

	effectiveHourly := baseRecCurve.DPPerSimHour * recMult
	bands := ds.CircadianBandsFor(genderStr)
	recovered := 0.0
	if !cpTime.IsZero() && cutoff.After(cpTime) && effectiveHourly > 0 {
		integrateFrom := cpTime
		if charSnap.Identity.Gender == GenderMale && refracUntil != nil && integrateFrom.Before(*refracUntil) {
			integrateFrom = *refracUntil
		}
		if cutoff.After(integrateFrom) {
			recovered = integrateCircadianDP(integrateFrom, cutoff, effectiveHourly, bands)
		}
	}

	currentDP := min(maxDP, max(int32(0), int32(math.Floor(float64(cpDP)+recovered))))
	out.Snapshot.CurrentDP = currentDP

	out.Snapshot.DesireState = classifyDesireState(currentDP, maxDP, inRefractory, ds.DesireBounds)
	out.Snapshot.Modifiers = pills

	baselineWilling := currentDP > 0 && !inRefractory
	out.Snapshot.WillingToStartIntercourse = baselineWilling

	effectiveEncounterDP := currentDP
	var effErection float32
	erectionAchievable := false

	switch charSnap.Identity.Gender {
	case GenderMale:
		// Hard zero-erection lock at 0 DP or active refractory: never bypassed by
		// VIAGRA or partner visual affinity (ADR-0020, ADR-0021).
		if currentDP > 0 && !inRefractory {
			baseErect := float32(0)
			if charSnap.MaleReproduction != nil {
				baseErect = charSnap.MaleReproduction.ErectionQuality
			}
			if viagraActive && baseErect > 0 {
				baseErect = min(float32(100), baseErect+viagraErectionBoost)
			}
			erectionAchievable = baseErect > 0
			effErection = baseErect

			if partnerAffinity != nil {
				effectiveEncounterDP = min(maxDP, max(int32(0), currentDP+partnerAffinity.DeltaDPPartner))
				if effectiveEncounterDP == 0 {
					partnerAffinity.MaleUnwillingLowAttraction = true
					baselineWilling = false
					erectionAchievable = false
					effErection = 0
				} else if partnerAffinity.ErectionArousalDelta > 0 {
					effErection = min(float32(100), effErection+partnerAffinity.ErectionArousalDelta)
				}
			}
		} else {
			effectiveEncounterDP = 0
		}
	case GenderFemale:
		erectionAchievable = false
		effErection = 0
	}

	out.EffectiveEncounterDP = effectiveEncounterDP
	out.Snapshot.WillingToStartIntercourse = baselineWilling
	out.Snapshot.ErectionAchievable = erectionAchievable
	out.Snapshot.EffectiveErectionQuality = effErection

	if !baselineWilling && effectiveHourly > 0 {
		out.ETAToWillingSim = estimateETAToWilling(currentDP, recovered, cpDP, maxDP, effectiveEncounterDP, cutoff, refracUntil, partnerAffinity, effectiveHourly, bands)
	}
	return out, nil
}

func isPubertyReached(snap CharacterStateSnapshot, atDate SimDate) bool {
	if snap.Identity.Gender == GenderFemale {
		return snap.FemaleReproduction != nil &&
			snap.FemaleReproduction.DateOfFirstMenstruation != nil &&
			!atDate.Before(*snap.FemaleReproduction.DateOfFirstMenstruation)
	}
	return snap.MaleReproduction != nil &&
		snap.MaleReproduction.DateOfFirstFertility != nil &&
		!atDate.Before(*snap.MaleReproduction.DateOfFirstFertility)
}

func collectDesireModifiers(
	snap CharacterStateSnapshot,
	in StateReconstructionInput,
	affinity *PartnerVisualAffinity,
	bond *PartnerBond,
	atDate SimDate,
	cutoff time.Time,
	ds *refdata.LoadedDatasets,
) (float64, float64, []DesireModifierPill) {
	dpMult := 1.0
	recMult := 1.0
	var pills []DesireModifierPill
	genderStr := string(snap.Identity.Gender)
	fog := snap.DiscoveryMode == DiscoveryModeRealisticFog

	addMod := func(factorDomain, condCode string) {
		m, ok := ds.ModifierFor(factorDomain, condCode, genderStr)
		if !ok {
			return
		}
		dpMult *= m.DPMaxMultiplier
		recMult *= m.RecoveryRateMultiplier
		if fog && !m.FogVisible {
			// Conceal raw subclinical clinical cue and exact multiplier under REALISTIC_FOG.
			pills = append(pills, DesireModifierPill{
				Code:          "FOG_CONCEALED",
				Label:         m.FogLabel,
				FogObservable: false,
			})
			return
		}
		mult := float32(m.RecoveryRateMultiplier)
		pills = append(pills, DesireModifierPill{
			Code:          condCode,
			Label:         m.FogLabel,
			Multiplier:    &mult,
			FogObservable: m.FogVisible,
		})
	}

	if snap.Identity.Gender == GenderFemale {
		// Use canonical unmasked biological pregnancies so subclinical TRIMESTER_1
		// still drives true endocrine DP/recovery curves even under REALISTIC_FOG.
		bioPreg := snap.ActivePregnancy
		if bioPreg == nil {
			bioPreg = findActiveBiologicalPregnancy(in.Pregnancies, cutoff)
		}
		if bioPreg != nil {
			addMod("GESTATION_POSTPARTUM", resolveGestationModifierCode(bioPreg, cutoff))
		} else {
			addMod("OVARIAN_CYCLE", resolveOvarianModifierCode(snap, in.MenstruationCycles, atDate))
		}
		if hasActiveUnlapsedPill(snap.MedicalDrugs) {
			addMod("PHARMACOLOGY", "CONTRACEPTION_PILL_ACTIVE")
		}
		if snap.FemaleReproduction != nil && snap.FemaleReproduction.Vaginismus {
			addMod("CLINICAL_COMFORT", "VAGINISMUS_ACTIVE")
		}
		// Apply ADR-0021 gestational/luteal mastalgia comfort_factor exactly ONCE.
		if snap.BreastProfile != nil && snap.BreastProfile.BreastAcheScore >= 10 {
			cf := ds.ComfortFactorForAcheScore(snap.BreastProfile.BreastAcheScore)
			cf = clampFloat(cf, ds.MammaryBounds.ComfortFactorMin, ds.MammaryBounds.ComfortFactorMax)
			dpMult *= cf
			recMult *= cf
			var multPtr *float32
			if !fog || (bioPreg != nil && bioPreg.IsClinicallyRecognized) {
				v := float32(cf)
				multPtr = &v
			}
			pills = append(pills, DesireModifierPill{
				Code:          "MASTALGIA_COMFORT",
				Label:         "Breast tenderness / comfort shift",
				Multiplier:    multPtr,
				FogObservable: true,
			})
		}
	} else if hasActiveDrug(snap.MedicalDrugs, MedicalDrugViagra) {
		addMod("PHARMACOLOGY", "VIAGRA_ACTIVE")
	}

	if snap.Health != nil {
		if snap.Health.SleepRecoveryQuality != "" {
			addMod("SLEEP_QUALITY", "SLEEP_"+snap.Health.SleepRecoveryQuality)
		}
		if snap.Health.StressLevel != "" {
			addMod("STRESS_LEVEL", "STRESS_"+snap.Health.StressLevel)
		}
		if snap.Health.HeartHealth != "" {
			addMod("HEART_HEALTH", snap.Health.HeartHealth)
		}
		if snap.Health.MetabolicHealth != "" {
			addMod("METABOLIC_HEALTH", snap.Health.MetabolicHealth)
		}
		if snap.Health.ImmuneHealth != "" {
			addMod("IMMUNE_HEALTH", snap.Health.ImmuneHealth)
		}
		if snap.Health.RespiratoryHealth != "" {
			addMod("RESPIRATORY_HEALTH", snap.Health.RespiratoryHealth)
		}
	}

	if bond != nil && in.GroupID != nil {
		addMod("PARTNER_BOND", string(bond.BondType))
	} else {
		addMod("PARTNER_BOND", "UNBONDED")
	}

	if snap.Identity.Gender == GenderMale && affinity != nil && bond != nil && in.GroupID != nil {
		visMult := float64(affinity.RecoveryVisualMultiplier)
		if visMult > 0 {
			recMult *= visMult
			v := float32(visMult)
			pills = append(pills, DesireModifierPill{
				Code:          "PARTNER_VISUAL_AFFINITY",
				Label:         "Partner visual preference synergy",
				Multiplier:    &v,
				FogObservable: true,
			})
		}
	}

	fatigueCode := resolveFatigueCode(snap, in, cutoff)
	addMod("CUMULATIVE_FATIGUE", fatigueCode)

	return dpMult, recMult, pills
}

func resolveGestationModifierCode(p *PregnancyRecord, cutoff time.Time) string {
	if p.ResolvedAtSim != nil && !cutoff.Before(p.ResolvedAtSim.UTC()) {
		if p.Outcome == PregnancyOutcomePrenatalLoss {
			switch p.LossStage {
			case PrenatalLossPreImplantation:
				return "POST_LOSS_PRE_IMPLANTATION"
			case PrenatalLossLateMiscarriage:
				return "POST_LOSS_LATE_MISCARRIAGE"
			case PrenatalLossStillbirth:
				return "POST_LOSS_STILLBIRTH"
			default:
				return "POST_LOSS_EARLY_MISCARRIAGE"
			}
		}
		if cutoff.Sub(p.ResolvedAtSim.UTC()) < 14*24*time.Hour {
			return "POSTPARTUM_EARLY"
		}
		return "POSTPARTUM_LATE"
	}
	days := int(cutoff.Sub(p.StartedAtSim.UTC()).Hours() / hoursPerDay)
	switch {
	case days < 91:
		return "TRIMESTER_1"
	case days < 189:
		return "TRIMESTER_2"
	default:
		return "TRIMESTER_3"
	}
}

func resolveOvarianModifierCode(snap CharacterStateSnapshot, cycles []MenstruationCycle, atDate SimDate) string {
	if snap.FemaleReproduction != nil {
		switch snap.FemaleReproduction.ClimacteriumState {
		case ClimacteriumPreMenarche:
			return "PRE_MENARCHE"
		case ClimacteriumClimacteric:
			return "CLIMACTERIC"
		case ClimacteriumPerimenopausal:
			return "PERIMENOPAUSAL"
		}
	}
	cur := atDate.ToTimeUTC()
	for _, c := range slices.Backward(cycles) {
		if !atDate.Before(c.StartDate) && !c.EndDate.Before(atDate) {
			start := c.StartDate.ToTimeUTC()
			if cur.Sub(start) <= 4*24*time.Hour {
				return "MENSTRUAL"
			}
			if c.OvulationDate != nil {
				ov := c.OvulationDate.ToTimeUTC()
				diff := cur.Sub(ov)
				if diff >= -2*24*time.Hour && diff <= 2*24*time.Hour {
					return "OVULATION"
				}
				if diff > 2*24*time.Hour {
					return "LUTEAL"
				}
			}
			return "FOLLICULAR"
		}
	}
	switch snap.CurrentCyclePhase {
	case OvarianPhaseMenstrual, OvarianPhaseOvulation, OvarianPhaseLuteal, OvarianPhasePerimenopausal, OvarianPhaseClimacteric:
		return string(snap.CurrentCyclePhase)
	default:
		return "FOLLICULAR"
	}
}

func resolveFatigueCode(snap CharacterStateSnapshot, in StateReconstructionInput, cutoff time.Time) string {
	if in.GroupID != nil && in.GroupDesireCheckpoint != nil && in.GroupDesireCheckpoint.GroupID == *in.GroupID && !in.GroupDesireCheckpoint.LastDesireEventAtSim.After(cutoff) {
		sameDay := SimDateFromTimeUTC(in.GroupDesireCheckpoint.LastDesireEventAtSim) == SimDateFromTimeUTC(cutoff)
		if sameDay {
			if in.GroupDesireCheckpoint.ConsecutiveEncounterCount >= 2 {
				return "SAME_DAY_2_PLUS"
			}
			if in.GroupDesireCheckpoint.ConsecutiveEncounterCount == 1 {
				return "SAME_DAY_1"
			}
		}
	}
	sameDayCount := 0
	targetDay := SimDateFromTimeUTC(cutoff)
	for _, ts := range snap.RecentEjaculationTimestamps {
		if SimDateFromTimeUTC(ts) == targetDay {
			sameDayCount++
		}
	}
	if sameDayCount >= 2 {
		return "SAME_DAY_2_PLUS"
	}
	if sameDayCount == 1 {
		return "SAME_DAY_1"
	}
	return "SAME_DAY_0"
}

func resolveDesireCheckpoint(
	snap CharacterStateSnapshot,
	in StateReconstructionInput,
	maxDP int32,
	cutoff time.Time,
) (int32, time.Time, *time.Time, bool) {
	if in.GroupID != nil && in.GroupDesireCheckpoint != nil && in.GroupDesireCheckpoint.GroupID == *in.GroupID && !in.GroupDesireCheckpoint.LastDesireEventAtSim.After(cutoff) {
		cp := in.GroupDesireCheckpoint
		var ref *time.Time
		if cp.DesireRefractoryUntilSim != nil {
			t := cp.DesireRefractoryUntilSim.UTC()
			ref = &t
		}
		return min(maxDP, max(int32(0), cp.DesirePointsCurrent)), cp.LastDesireEventAtSim.UTC(), ref, true
	}

	var ref *time.Time
	if snap.MaleReproduction != nil && snap.MaleReproduction.DesireRefractoryUntilSim != nil {
		t := snap.MaleReproduction.DesireRefractoryUntilSim.UTC()
		ref = &t
	}
	if snap.Intercourse != nil {
		return min(maxDP, max(int32(0), snap.Intercourse.DesirePointsCurrent)), snap.Intercourse.LastDesireUpdatedAtSim.UTC(), ref, false
	}
	return maxDP, cutoff, ref, false
}

// integrateCircadianDP integrates piecewise recovery analytically in O(1) over
// full 24h UTC cycles plus at most a handful of intraday circadian segments.
func integrateCircadianDP(from, to time.Time, baseHourly float64, bands []refdata.DiurnalCircadianBand) float64 {
	if !to.After(from) || baseHourly <= 0 {
		return 0
	}
	if len(bands) == 0 {
		return to.Sub(from).Hours() * baseHourly
	}

	fullDayGain := 0.0
	for _, b := range bands {
		fullDayGain += float64(b.HourEnd-b.HourStart) * baseHourly * b.RateMultiplier
	}

	totalDur := to.Sub(from)
	fullDays := int64(totalDur / (hoursPerDay * time.Hour))
	totalGain := float64(fullDays) * fullDayGain

	remStart := from.Add(time.Duration(fullDays) * hoursPerDay * time.Hour)
	for remStart.Before(to) {
		hour := remStart.UTC().Hour()
		bandMult := 1.0
		segEndHour := hoursPerDay
		for _, b := range bands {
			if hour >= b.HourStart && hour < b.HourEnd {
				bandMult = b.RateMultiplier
				segEndHour = b.HourEnd
				break
			}
		}
		dayMidnight := time.Date(remStart.UTC().Year(), remStart.UTC().Month(), remStart.UTC().Day(), 0, 0, 0, 0, time.UTC)
		segEnd := dayMidnight.Add(time.Duration(segEndHour) * time.Hour)
		if segEnd.After(to) {
			segEnd = to
		}
		totalGain += segEnd.Sub(remStart).Hours() * baseHourly * bandMult
		remStart = segEnd
	}
	return totalGain
}

func estimateETAToWilling(
	currentDP int32,
	recoveredSoFar float64,
	cpDP int32,
	maxDP int32,
	effectiveEncounterDP int32,
	cutoff time.Time,
	refracUntil *time.Time,
	affinity *PartnerVisualAffinity,
	hourly float64,
	bands []refdata.DiurnalCircadianBand,
) *time.Time {
	requiredDP := int32(1)
	if affinity != nil && affinity.DeltaDPPartner < 0 {
		requiredDP = min(maxDP, 1+(-affinity.DeltaDPPartner))
	}
	start := cutoff
	curFloor := float64(currentDP)
	if refracUntil != nil && refracUntil.After(cutoff) {
		start = *refracUntil
		if currentDP >= requiredDP && effectiveEncounterDP > 0 {
			t := refracUntil.UTC()
			return &t
		}
	} else {
		curFloor = math.Max(float64(currentDP), float64(cpDP)+recoveredSoFar)
	}
	if int32(math.Floor(curFloor)) >= requiredDP && (refracUntil == nil || !refracUntil.After(cutoff)) {
		return nil
	}
	neededGain := float64(requiredDP) - curFloor
	if neededGain <= 0 {
		t := start.UTC()
		return &t
	}
	avgRate := hourly
	if len(bands) > 0 {
		avgMult := 0.0
		for _, b := range bands {
			avgMult += (float64(b.HourEnd-b.HourStart) / float64(hoursPerDay)) * b.RateMultiplier
		}
		if avgMult > 0 {
			avgRate = hourly * avgMult
		}
	}
	if avgRate <= 0 {
		return nil
	}
	eta := start.Add(time.Duration(math.Ceil((neededGain/avgRate)*float64(minutesPerHour))) * time.Minute).UTC()
	return &eta
}

func classifyDesireState(currentDP, maxDP int32, inRefractory bool, b refdata.DesireBounds) DesireState {
	if inRefractory {
		if currentDP == 0 {
			return DesireStateRefractorySatisfied
		}
		return DesireStateRefractoryLocked
	}
	if currentDP <= 0 {
		return DesireStateSatisfied
	}
	if maxDP <= 0 {
		return DesireStateSatisfied
	}
	pct := float64(currentDP) / float64(maxDP)
	switch {
	case pct >= b.PeakDesirePctMin:
		return DesireStatePeakDesire
	case pct >= b.HighDesirePctMin:
		return DesireStateHighDesire
	case pct >= b.ReceptivePctMin:
		return DesireStateReceptive
	default:
		return DesireStateLowDesire
	}
}

func findActiveBiologicalPregnancy(pregs []PregnancyRecord, cutoff time.Time) *PregnancyRecord {
	var best *PregnancyRecord
	for i := range pregs {
		p := &pregs[i]
		if cutoff.Before(p.StartedAtSim.UTC()) {
			continue
		}
		if !cutoff.Before(p.RecoveryEndSim.UTC()) {
			continue
		}
		if best == nil || p.StartedAtSim.After(best.StartedAtSim) {
			best = p
		}
	}
	return best
}

func findActiveBond(bonds []PartnerBond, partnerID uuid.UUID, groupID *uuid.UUID) *PartnerBond {
	if groupID == nil {
		return nil
	}
	for i := range bonds {
		b := &bonds[i]
		if b.GroupID != *groupID {
			continue
		}
		if b.CharacterAID == partnerID || b.CharacterBID == partnerID {
			return b
		}
	}
	return nil
}

func hasActiveDrug(drugs []MedicalDrugInterval, code MedicalDrugCode) bool {
	for _, d := range drugs {
		if d.DrugCode == code && d.IsActive {
			return true
		}
	}
	return false
}

func hasActiveUnlapsedPill(drugs []MedicalDrugInterval) bool {
	for _, d := range drugs {
		if d.DrugCode == MedicalDrugContraceptionPill && d.IsActive && !d.ContraceptionPillLapsed {
			return true
		}
	}
	return false
}

func isAdultBreastBand(band BreastSizeBand) bool {
	switch band {
	case BreastSizeVerySmall, BreastSizeSmall, BreastSizeSmallMedium,
		BreastSizeMedium, BreastSizeMediumLarge, BreastSizeLarge, BreastSizeVeryLarge:
		return true
	default:
		return false
	}
}

func parityBandForCount(parity int32) string {
	switch {
	case parity <= 0:
		return "NULLIPAROUS"
	case parity == 1:
		return "PARITY_1"
	case parity <= 3:
		return "PARITY_2_3"
	default:
		return "PARITY_4_PLUS"
	}
}

func stageVisualFallback(stage BreastAgeAppearanceStage) float64 {
	switch stage {
	case BreastStageYouthfulFirm:
		return 0.98
	case BreastStageMatureBalanced:
		return 0.84
	case BreastStagePerimenopausalInvoluting:
		return 0.64
	case BreastStagePostmenopausalAtrophic:
		return 0.44
	default:
		return 0.5
	}
}

func clampFloat(v, minVal, maxVal float64) float64 {
	return math.Max(minVal, math.Min(maxVal, v))
}

func normalizeSafeToken(s string) string {
	return strings.TrimSpace(strings.ToUpper(s))
}
