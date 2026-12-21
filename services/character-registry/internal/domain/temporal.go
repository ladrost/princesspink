// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
)

const (
	adultSimulationAgeYears = 18
	defaultRealisticCutoff  = 24 * time.Hour
)

// pregnancyMutableKeys enumerates the maternal attribute keys permitted to be
// appended to character_attribute_history for a validated Concept §2.8.3
// reappearance pregnancy inside [started_at_sim, recovery_end_sim] (and
// ADR-0021 gestational mammary/mastalgia updates).
var pregnancyMutableKeys = map[string]struct{}{
	// Menstrual & ovarian cycle state
	"ovarian_cycle_state":           {},
	"menstruation_cycle_superseded": {},
	"cycle_resumed_at_sim":          {},
	// Anthropometrics & gestational breast expansion
	"weight_kg":                 {},
	"breast_volume_ml":          {},
	"breast_size_band":          {},
	"pregnancy_volume_delta_ml": {},
	// Health, hemodynamics & mastalgia comfort
	"waking_heart_rate_bpm":         {},
	"blood_pressure_systolic_mmhg":  {},
	"blood_pressure_diastolic_mmhg": {},
	"breast_ache_severity":          {},
	"breast_ache_score":             {},
	"respiratory_health":            {},
	"vo2_max_ml_kg_min":             {},
	"metabolic_health":              {},
	"immune_health":                 {},
	"sleep_recovery_quality":        {},
	"stress_level":                  {},
	// Intercourse, fertility, hormones & Desire Points
	"fertility_score":          {},
	"libido_score":             {},
	"desire_points_max":        {},
	"desire_points_current":    {},
	"desire_points_checkpoint": {},
	"lubrication_quality":      {},
	"intercourse_stamina":      {},
	"hormonal_repro_modifiers": {},
	// Monotonic obstetric carry-over & temporary skin shift
	"rh_sensitized": {},
	"skin_color":    {},
}

// IsPregnancyMutableAttributeKey reports whether key belongs to the Concept
// §2.8.3 / ADR-0021 maternal pregnancy-mutable allow-list.
func IsPregnancyMutableAttributeKey(key string) bool {
	_, ok := pregnancyMutableKeys[strings.TrimSpace(key)]
	return ok
}

// AppendHistoryInput describes a single append-only attribute change submitted
// to the temporal ledger along with locked character & pregnancy context.
type AppendHistoryInput struct {
	Identity                     CharacterIdentity
	ActiveLiveGroupID            *uuid.UUID
	PriorRhSensitized            bool
	Pregnancy                    *PregnancyRecord
	SourceGroupID                *uuid.UUID
	PregnancyID                  *uuid.UUID
	EffectiveAtSim               time.Time
	AttributeDomain              AttributeDomain
	AttributeKey                 string
	PreviousValueJSON            []byte
	NewValueJSON                 []byte
	ChangeSource                 HistoryChangeSource
	IsReappearancePregnancyWrite bool
	ServiceVersion               string
}

// ValidateHistoryAppend enforces REPLAY_IMMUTABLE seal guards (Concept §2.8.1),
// active LIVE_PRIMARY ownership, monotonic rh_sensitized carry-over, and
// Concept §2.8.3 scoped reappearance-pregnancy maternal allow-listing.
func ValidateHistoryAppend(in AppendHistoryInput) error {
	if in.Identity.ID.IsNil() {
		return fmt.Errorf("%w: character_id must not be nil", ErrInvalidArgument)
	}
	if !in.AttributeDomain.Valid() {
		return fmt.Errorf("%w: unsupported attribute_domain %q", ErrInvalidArgument, in.AttributeDomain)
	}
	if strings.TrimSpace(in.AttributeKey) == "" {
		return fmt.Errorf("%w: attribute_key must not be empty", ErrInvalidArgument)
	}
	if !in.ChangeSource.Valid() {
		return fmt.Errorf("%w: unsupported change_source %q", ErrInvalidArgument, in.ChangeSource)
	}
	if strings.TrimSpace(in.ServiceVersion) == "" {
		return fmt.Errorf("%w: service_version must not be empty", ErrInvalidArgument)
	}
	if in.EffectiveAtSim.IsZero() {
		return fmt.Errorf("%w: effective_at_sim must be set", ErrInvalidArgument)
	}
	if len(in.NewValueJSON) == 0 || !json.Valid(in.NewValueJSON) {
		return fmt.Errorf("%w: new_value_json must be valid non-empty JSON", ErrInvalidArgument)
	}
	if len(in.PreviousValueJSON) > 0 && !json.Valid(in.PreviousValueJSON) {
		return fmt.Errorf("%w: previous_value_json must be valid JSON when provided", ErrInvalidArgument)
	}

	if in.AttributeKey == "rh_sensitized" {
		var nextVal bool
		if err := json.Unmarshal(in.NewValueJSON, &nextVal); err != nil {
			return fmt.Errorf("%w: rh_sensitized new_value_json must be boolean JSON", ErrInvalidArgument)
		}
		if in.PriorRhSensitized && !nextVal {
			return fmt.Errorf("%w: rh_sensitized is monotonic and cannot revert from true to false", ErrBiologicalWindowBlocked)
		}
	}

	if in.IsReappearancePregnancyWrite {
		return validateReappearancePregnancyWrite(in)
	}

	if in.ChangeSource.IsReappearancePregnancySource() {
		return fmt.Errorf("%w: %s requires is_reappearance_pregnancy_write=true", ErrInvalidArgument, in.ChangeSource)
	}
	if in.Identity.LifeSimulationStatus == LifeSimulationStatusCompleted {
		return fmt.Errorf("%w: life_simulation_status=COMPLETED seals non-pregnancy attributes permanently", ErrReplayImmutable)
	}
	if in.Identity.SimulatedUntilSim != nil {
		if in.ChangeSource.IsManualEdit() && !in.EffectiveAtSim.After(*in.Identity.SimulatedUntilSim) {
			return fmt.Errorf("%w: manual edit at %s is sealed at or before simulated_until_sim %s", ErrReplayImmutable, in.EffectiveAtSim.UTC().Format(time.RFC3339), in.Identity.SimulatedUntilSim.UTC().Format(time.RFC3339))
		}
		if !in.ChangeSource.IsManualEdit() && in.EffectiveAtSim.Before(*in.Identity.SimulatedUntilSim) {
			return fmt.Errorf("%w: simulation write at %s cannot precede simulated_until_sim %s", ErrReplayImmutable, in.EffectiveAtSim.UTC().Format(time.RFC3339), in.Identity.SimulatedUntilSim.UTC().Format(time.RFC3339))
		}
	}
	if in.SourceGroupID != nil && in.ActiveLiveGroupID != nil && *in.SourceGroupID != *in.ActiveLiveGroupID {
		return fmt.Errorf("%w: non-pregnancy write from group %s rejected while LIVE_PRIMARY is %s", ErrReplayImmutable, in.SourceGroupID, in.ActiveLiveGroupID)
	}
	if in.Identity.DateOfDeath != nil {
		deathLimit := in.Identity.DateOfDeath.ToTimeUTC().Add(defaultRealisticCutoff)
		if !in.EffectiveAtSim.Before(deathLimit) {
			return fmt.Errorf("%w: non-pregnancy write at %s cannot occur after date_of_death %04d-%02d-%02d", ErrReplayImmutable, in.EffectiveAtSim.UTC().Format(time.RFC3339), in.Identity.DateOfDeath.Year, in.Identity.DateOfDeath.Month, in.Identity.DateOfDeath.Day)
		}
	}

	return nil
}

func validateReappearancePregnancyWrite(in AppendHistoryInput) error {
	if in.Identity.Gender != GenderFemale {
		return fmt.Errorf("%w: reappearance pregnancy writes apply strictly to FEMALE characters", ErrBiologicalWindowBlocked)
	}
	if !in.ChangeSource.IsReappearancePregnancySource() {
		return fmt.Errorf("%w: reappearance pregnancy write requires REAPPEARANCE_GESTATION or REAPPEARANCE_PRENATAL_LOSS", ErrInvalidArgument)
	}
	if in.PregnancyID == nil || in.Pregnancy == nil || in.Pregnancy.ID != *in.PregnancyID {
		return fmt.Errorf("%w: valid reappearance pregnancy record is required", ErrBiologicalWindowBlocked)
	}
	preg := in.Pregnancy
	if !preg.IsReappearancePregnancy {
		return fmt.Errorf("%w: referenced pregnancy %s is not flagged is_reappearance_pregnancy", ErrBiologicalWindowBlocked, preg.ID)
	}
	if preg.MotherID != in.Identity.ID {
		return fmt.Errorf("%w: pregnancy %s does not belong to mother %s", ErrBiologicalWindowBlocked, preg.ID, in.Identity.ID)
	}
	if !uuidPtrEqual(in.SourceGroupID, preg.GroupID) {
		return fmt.Errorf("%w: reappearance write group_id does not match pregnancy group_id", ErrBiologicalWindowBlocked)
	}
	if !IsPregnancyMutableAttributeKey(in.AttributeKey) {
		return fmt.Errorf("%w: attribute %q is sealed outside §2.8.3 pregnancy-mutable maternal allow-list", ErrReplayImmutable, in.AttributeKey)
	}
	if in.EffectiveAtSim.Before(preg.StartedAtSim) || in.EffectiveAtSim.After(preg.RecoveryEndSim) {
		return fmt.Errorf("%w: effective_at_sim %s falls outside reappearance pregnancy window [%s, %s]", ErrBiologicalWindowBlocked, in.EffectiveAtSim.UTC().Format(time.RFC3339), preg.StartedAtSim.UTC().Format(time.RFC3339), preg.RecoveryEndSim.UTC().Format(time.RFC3339))
	}
	if in.AttributeKey == "rh_sensitized" && preg.ResolvedAtSim != nil && in.EffectiveAtSim.Before(*preg.ResolvedAtSim) {
		return fmt.Errorf("%w: rh_sensitized conversion cannot precede pregnancy resolved_at_sim", ErrBiologicalWindowBlocked)
	}
	return nil
}

// StateReconstructionInput provides all point-in-time inputs required by
// [ReconstructStateAtSimTick] to deterministically resolve character state at
// AtSim with zero future-tick leakage.
type StateReconstructionInput struct {
	Identity              CharacterIdentity
	AtSim                 time.Time
	GroupID               *uuid.UUID
	ActiveLiveGroupID     *uuid.UUID
	DiscoveryMode         DiscoveryMode
	IncludeGenomeDigest   bool
	Genome                *GenomeSummary
	FacialGeometrySeed    uint64
	BaselineHealth        *HealthProfile
	BaselineIntercourse   *IntercourseProfile
	BaselineFemaleRepro   *FemaleReproductiveProfile
	BaselineMaleRepro     *MaleReproductiveProfile
	BaselineBreast        *BreastProfile
	EyeColor              string
	HairColor             string
	SkinColor             string
	History               []AttributeHistoryEntry
	Pregnancies           []PregnancyRecord
	MenstruationCycles    []MenstruationCycle
	MedicalDrugs          []MedicalDrugInterval
	PartnerBonds          []PartnerBond
	GroupDesireCheckpoint *GroupDesireCheckpoint
	EjaculationTimestamps []time.Time
	DesireCurveVersion    string
	MammaryCurveVersion   string
}

// ReconstructStateAtSimTick deterministically resolves canonical character
// state at in.AtSim, guaranteeing zero future-tick leakage across pre-birth,
// living, deceased, REPLAY_IMMUTABLE, and Concept §2.8.3 reappearance-pregnancy
// timelines, including post-recovery_end_sim baseline convergence, monotonic
// rh_sensitized carry-over, logical menstrual-cycle supersession, and
// REALISTIC_FOG concealment.
func ReconstructStateAtSimTick(in StateReconstructionInput) (CharacterStateSnapshot, error) {
	if in.Identity.ID.IsNil() {
		return CharacterStateSnapshot{}, fmt.Errorf("%w: character_id must not be nil", ErrInvalidArgument)
	}
	if in.AtSim.IsZero() {
		return CharacterStateSnapshot{}, fmt.Errorf("%w: at_sim must be set", ErrInvalidArgument)
	}
	discovery := in.DiscoveryMode
	if discovery == "" {
		discovery = DiscoveryModeRealisticFog
	}

	atSim := in.AtSim.UTC()
	atDate := SimDateFromTimeUTC(atSim)

	if err := checkExistenceAtSim(in.Identity, atSim, atDate); err != nil {
		return CharacterStateSnapshot{}, err
	}

	history := filterAndSortHistory(in.History, atSim)
	born, deceased := resolveLifecycleBooleans(in.Identity, atSim, atDate, history)

	effectiveCutoff := atSim
	if deceased && in.Identity.DateOfDeath != nil {
		deathEnd := in.Identity.DateOfDeath.ToTimeUTC().Add(defaultRealisticCutoff - time.Nanosecond)
		if deathEnd.Before(effectiveCutoff) {
			effectiveCutoff = deathEnd
			history = filterAndSortHistory(history, effectiveCutoff)
		}
	}

	identity := buildPointInTimeIdentity(in.Identity, born, deceased, history, discovery)
	simMode, immutableReplay := resolveSimulationMode(in.Identity, in.GroupID, in.ActiveLiveGroupID, atSim)

	pregnancies := filterPregnanciesUpTo(in.Pregnancies, effectiveCutoff)
	activeReappPreg := findActiveReappearancePregnancy(pregnancies, effectiveCutoff)
	activeAnyPreg := findActivePregnancy(pregnancies, effectiveCutoff)

	resolvedVals, rhSensitized := resolveAttributeValues(history, activeReappPreg, effectiveCutoff)
	if in.BaselineFemaleRepro != nil && in.BaselineFemaleRepro.RhSensitized && rhSensitizedKnownBefore(history, effectiveCutoff) {
		rhSensitized = true
	}

	snap := CharacterStateSnapshot{
		Identity:           identity,
		AtSim:              atSim,
		SimulationMode:     simMode,
		DiscoveryMode:      discovery,
		IsImmutableReplay:  immutableReplay,
		FacialGeometrySeed: in.FacialGeometrySeed,
		EyeColor:           in.EyeColor,
		HairColor:          in.HairColor,
		SkinColor:          in.SkinColor,
	}
	if activeReappPreg != nil {
		id := activeReappPreg.ID
		snap.ActiveReappearancePregnancyID = &id
	}

	applyAnthropometrics(&snap, in.Identity, born, effectiveCutoff, resolvedVals)
	applyAppearance(&snap, resolvedVals)
	applyHealth(&snap, in.BaselineHealth, born, effectiveCutoff, resolvedVals)
	applyIntercourse(&snap, in.BaselineIntercourse, activeAnyPreg, deceased, effectiveCutoff, in.DesireCurveVersion, resolvedVals)

	ageYears := 0
	if born && identity.DateOfBirth != nil {
		ageYears = identity.DateOfBirth.AgeYearsAt(atDate)
	}

	applyGenderReproduction(
		&snap,
		in,
		born,
		deceased,
		ageYears,
		effectiveCutoff,
		atDate,
		pregnancies,
		activeAnyPreg,
		rhSensitized,
		resolvedVals,
	)

	applyDesireSnapshot(&snap, in, born, deceased, ageYears, effectiveCutoff, discovery, resolvedVals)
	applyMedicalDrugs(&snap, in.MedicalDrugs, effectiveCutoff, discovery)
	applyPregnanciesAndBonds(&snap, pregnancies, activeAnyPreg, in.PartnerBonds, effectiveCutoff, discovery)

	if in.IncludeGenomeDigest && in.Genome != nil {
		gd := *in.Genome
		if discovery == DiscoveryModeRealisticFog {
			gd.HasBreastCancerRiskMarker = false
		}
		snap.GenomeDigest = &gd
	}

	return snap, nil
}

func checkExistenceAtSim(id CharacterIdentity, atSim time.Time, atDate SimDate) error {
	if id.CreationSource == CreationSourceConception {
		if id.ConceivedAtSim != nil && atSim.Before(id.ConceivedAtSim.UTC()) {
			return fmt.Errorf("%w: character %s not yet conceived at %s", ErrNotFound, id.ID, atSim.Format(time.RFC3339))
		}
		return nil
	}
	if id.DateOfBirth != nil && atDate.Before(*id.DateOfBirth) {
		return fmt.Errorf("%w: character %s not yet born at %04d-%02d-%02d", ErrNotFound, id.ID, atDate.Year, atDate.Month, atDate.Day)
	}
	return nil
}

func filterAndSortHistory(entries []AttributeHistoryEntry, cutoff time.Time) []AttributeHistoryEntry {
	out := make([]AttributeHistoryEntry, 0, len(entries))
	for _, e := range entries {
		if !e.EffectiveAtSim.UTC().After(cutoff) {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b AttributeHistoryEntry) int {
		if cmp := a.EffectiveAtSim.UTC().Compare(b.EffectiveAtSim.UTC()); cmp != 0 {
			return cmp
		}
		if cmp := a.RecordedAt.UTC().Compare(b.RecordedAt.UTC()); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID.String(), b.ID.String())
	})
	return out
}

func resolveLifecycleBooleans(id CharacterIdentity, atSim time.Time, atDate SimDate, history []AttributeHistoryEntry) (born, deceased bool) {
	born = id.DateOfBirth != nil && !atDate.Before(*id.DateOfBirth)

	var sawDeathEvent, sawAliveEvent bool
	for _, e := range history {
		if e.AttributeKey != "lifecycle_state" {
			continue
		}
		var stateStr string
		if json.Unmarshal(e.NewValueJSON, &stateStr) != nil {
			continue
		}
		switch LifecycleState(stateStr) {
		case LifecycleDeceased:
			sawDeathEvent = true
		case LifecycleAlive:
			sawAliveEvent = true
			sawDeathEvent = false
		}
	}
	if sawAliveEvent && !born && id.DateOfBirth != nil {
		born = true
	}

	if id.DateOfDeath != nil {
		if id.DateOfDeath.Before(atDate) {
			deceased = true
		} else if !atDate.Before(*id.DateOfDeath) {
			// Same calendar date as date_of_death: honor sub-day death marker if recorded,
			// otherwise date_of_death at 00:00 marks mortality.
			if sawDeathEvent {
				deceased = true
			} else if !sawAliveEvent && atSim.Equal(id.DateOfDeath.ToTimeUTC()) || atSim.After(id.DateOfDeath.ToTimeUTC()) {
				deceased = true
			}
		}
	} else if sawDeathEvent {
		deceased = true
	}

	return born, deceased
}

func buildPointInTimeIdentity(
	base CharacterIdentity,
	born, deceased bool,
	history []AttributeHistoryEntry,
	discovery DiscoveryMode,
) CharacterIdentity {
	id := base
	if born && !deceased {
		id.LifecycleState = LifecycleAlive
		id.DateOfDeath = nil
		id.NaturalCauseCategory = ""
	} else if !born && !deceased {
		id.DateOfBirth = nil
		id.DateOfDeath = nil
		id.NaturalCauseCategory = ""
		id.LifecycleState = LifecycleConceived
		for _, e := range history {
			if e.AttributeKey == "lifecycle_state" {
				var st string
				if json.Unmarshal(e.NewValueJSON, &st) == nil && LifecycleState(st).Valid() {
					id.LifecycleState = LifecycleState(st)
				}
			}
		}
		if discovery == DiscoveryModeRealisticFog && id.LifecycleState == LifecycleConceived {
			id.Name = ""
		}
	} else {
		id.LifecycleState = LifecycleDeceased
		if !born {
			id.DateOfBirth = nil
		}
	}
	return id
}

func resolveSimulationMode(id CharacterIdentity, groupID, activeLiveGroupID *uuid.UUID, atSim time.Time) (SimulationMode, bool) {
	if id.LifeSimulationStatus == LifeSimulationStatusCompleted {
		return SimulationModeReplayImmutable, true
	}
	if id.SimulatedUntilSim != nil && !atSim.After(id.SimulatedUntilSim.UTC()) {
		return SimulationModeReplayImmutable, true
	}
	if groupID != nil && activeLiveGroupID != nil && *groupID != *activeLiveGroupID {
		return SimulationModeReplayImmutable, true
	}
	return SimulationModeLivePrimary, false
}

func filterPregnanciesUpTo(pregs []PregnancyRecord, cutoff time.Time) []PregnancyRecord {
	out := make([]PregnancyRecord, 0, len(pregs))
	for _, p := range pregs {
		if !p.StartedAtSim.UTC().After(cutoff) {
			cp := p
			if cp.ResolvedAtSim != nil && cp.ResolvedAtSim.UTC().After(cutoff) {
				cp.ResolvedAtSim = nil
				cp.Outcome = PregnancyOutcomeOngoing
				cp.LossStage = ""
			}
			out = append(out, cp)
		}
	}
	slices.SortStableFunc(out, func(a, b PregnancyRecord) int {
		if cmp := a.StartedAtSim.UTC().Compare(b.StartedAtSim.UTC()); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID.String(), b.ID.String())
	})
	return out
}

func findActiveReappearancePregnancy(pregs []PregnancyRecord, atSim time.Time) *PregnancyRecord {
	for i := range pregs {
		p := &pregs[i]
		if p.IsReappearancePregnancy && !atSim.Before(p.StartedAtSim.UTC()) && atSim.Before(p.RecoveryEndSim.UTC()) {
			return p
		}
	}
	return nil
}

func findActivePregnancy(pregs []PregnancyRecord, atSim time.Time) *PregnancyRecord {
	for i := range pregs {
		p := &pregs[i]
		if !atSim.Before(p.StartedAtSim.UTC()) && atSim.Before(p.RecoveryEndSim.UTC()) {
			return p
		}
	}
	return nil
}

func resolveAttributeValues(
	history []AttributeHistoryEntry,
	activeReapp *PregnancyRecord,
	cutoff time.Time,
) (map[string]AttributeHistoryEntry, bool) {
	baseline := make(map[string]AttributeHistoryEntry)
	reappOverrides := make(map[string]AttributeHistoryEntry)
	rhSensitized := false

	for _, e := range history {
		if e.EffectiveAtSim.UTC().After(cutoff) {
			continue
		}
		if e.AttributeKey == "rh_sensitized" {
			var b bool
			if json.Unmarshal(e.NewValueJSON, &b) == nil && b {
				rhSensitized = true
			}
		}
		if e.IsReappearancePregnancyWrite {
			if activeReapp != nil && e.PregnancyID != nil && *e.PregnancyID == activeReapp.ID && IsPregnancyMutableAttributeKey(e.AttributeKey) {
				reappOverrides[e.AttributeKey] = e
			}
			continue
		}
		baseline[e.AttributeKey] = e
	}

	resolved := make(map[string]AttributeHistoryEntry, len(baseline)+len(reappOverrides))
	maps.Copy(resolved, baseline)
	if activeReapp != nil {
		maps.Copy(resolved, reappOverrides)
	}
	return resolved, rhSensitized
}

func rhSensitizedKnownBefore(history []AttributeHistoryEntry, cutoff time.Time) bool {
	for _, e := range history {
		if e.AttributeKey == "rh_sensitized" && !e.EffectiveAtSim.UTC().After(cutoff) {
			return true
		}
	}
	return len(history) == 0
}

func applyAnthropometrics(
	snap *CharacterStateSnapshot,
	base CharacterIdentity,
	born bool,
	cutoff time.Time,
	resolved map[string]AttributeHistoryEntry,
) {
	if !born {
		return
	}
	h := base.HeightCM
	w := base.WeightKG
	latest := base.createdDateFallback(cutoff)
	if entry, ok := resolved["height_cm"]; ok {
		if v, parseErr := parseFloat32JSON(entry.NewValueJSON); parseErr == nil {
			h = &v
			if entry.EffectiveAtSim.After(latest) {
				latest = entry.EffectiveAtSim
			}
		}
	}
	if entry, ok := resolved["weight_kg"]; ok {
		if v, parseErr := parseFloat32JSON(entry.NewValueJSON); parseErr == nil {
			w = &v
			if entry.EffectiveAtSim.After(latest) {
				latest = entry.EffectiveAtSim
			}
		}
	}
	snap.HeightCM = h
	snap.WeightKG = w
	snap.AnthropometricUpdatedAtSim = &latest
}

func (base CharacterIdentity) createdDateFallback(cutoff time.Time) time.Time {
	if base.DateOfBirth != nil {
		return base.DateOfBirth.ToTimeUTC()
	}
	return cutoff
}

func applyAppearance(snap *CharacterStateSnapshot, resolved map[string]AttributeHistoryEntry) {
	if entry, ok := resolved["eye_color"]; ok {
		if s, err := parseStringJSON(entry.NewValueJSON); err == nil {
			snap.EyeColor = s
		}
	}
	if entry, ok := resolved["hair_color"]; ok {
		if s, err := parseStringJSON(entry.NewValueJSON); err == nil {
			snap.HairColor = s
		}
	}
	if entry, ok := resolved["skin_color"]; ok {
		if s, err := parseStringJSON(entry.NewValueJSON); err == nil {
			snap.SkinColor = s
		}
	}
}

func applyHealth(
	snap *CharacterStateSnapshot,
	baseline *HealthProfile,
	born bool,
	cutoff time.Time,
	resolved map[string]AttributeHistoryEntry,
) {
	if !born {
		return
	}
	var hp HealthProfile
	if baseline != nil {
		hp = *baseline
	} else {
		hp.UpdatedAtSim = cutoff
	}
	applyStringField := func(key string, dst *string) {
		if entry, ok := resolved[key]; ok {
			if s, err := parseStringJSON(entry.NewValueJSON); err == nil {
				*dst = s
				if entry.EffectiveAtSim.After(hp.UpdatedAtSim) {
					hp.UpdatedAtSim = entry.EffectiveAtSim
				}
			}
		}
	}
	applyFloatField := func(key string, dst *float32) {
		if entry, ok := resolved[key]; ok {
			if v, err := parseFloat32JSON(entry.NewValueJSON); err == nil {
				*dst = v
				if entry.EffectiveAtSim.After(hp.UpdatedAtSim) {
					hp.UpdatedAtSim = entry.EffectiveAtSim
				}
			}
		}
	}
	applyIntField := func(key string, dst *int32) {
		if entry, ok := resolved[key]; ok {
			if v, err := parseInt32JSON(entry.NewValueJSON); err == nil {
				*dst = v
				if entry.EffectiveAtSim.After(hp.UpdatedAtSim) {
					hp.UpdatedAtSim = entry.EffectiveAtSim
				}
			}
		}
	}

	applyStringField("heart_health", &hp.HeartHealth)
	applyFloatField("waking_heart_rate_bpm", &hp.WakingHeartRateBPM)
	applyStringField("muscle_condition", &hp.MuscleCondition)
	applyIntField("blood_pressure_systolic_mmhg", &hp.BloodPressureSystolicMMHg)
	applyIntField("blood_pressure_diastolic_mmhg", &hp.BloodPressureDiastolicMMHg)
	applyStringField("respiratory_health", &hp.RespiratoryHealth)
	applyFloatField("vo2_max_ml_kg_min", &hp.VO2MaxMLKgMin)
	applyStringField("metabolic_health", &hp.MetabolicHealth)
	applyStringField("immune_health", &hp.ImmuneHealth)
	applyStringField("sleep_recovery_quality", &hp.SleepRecoveryQuality)
	applyStringField("stress_level", &hp.StressLevel)
	snap.Health = &hp
}

func applyIntercourse(
	snap *CharacterStateSnapshot,
	baseline *IntercourseProfile,
	activePreg *PregnancyRecord,
	deceased bool,
	cutoff time.Time,
	curveVersion string,
	resolved map[string]AttributeHistoryEntry,
) {
	if snap.Identity.DateOfBirth == nil {
		return
	}
	var ip IntercourseProfile
	if baseline != nil {
		ip = *baseline
	} else {
		ip.DesireCurveVersion = curveVersion
		ip.LastDesireUpdatedAtSim = cutoff
		ip.UpdatedAtSim = cutoff
	}
	if entry, ok := resolved["fertility_score"]; ok {
		if v, err := parseFloat32JSON(entry.NewValueJSON); err == nil {
			ip.FertilityScore = v
		}
	}
	if entry, ok := resolved["libido_score"]; ok {
		if v, err := parseFloat32JSON(entry.NewValueJSON); err == nil {
			ip.LibidoScore = v
		}
	}
	if entry, ok := resolved["intercourse_stamina"]; ok {
		if v, err := parseFloat32JSON(entry.NewValueJSON); err == nil {
			ip.IntercourseStamina = v
		}
	}
	if entry, ok := resolved["desire_points_max"]; ok {
		if v, err := parseInt32JSON(entry.NewValueJSON); err == nil {
			ip.DesirePointsMax = v
		}
	}
	if entry, ok := resolved["desire_points_current"]; ok {
		if v, err := parseInt32JSON(entry.NewValueJSON); err == nil {
			ip.DesirePointsCurrent = min(ip.DesirePointsMax, max(int32(0), v))
			ip.LastDesireUpdatedAtSim = entry.EffectiveAtSim
		}
	}
	if deceased || activePreg != nil {
		ip.FertilityScore = 0
	}
	snap.Intercourse = &ip
}

func applyGenderReproduction(
	snap *CharacterStateSnapshot,
	in StateReconstructionInput,
	born, deceased bool,
	ageYears int,
	cutoff time.Time,
	atDate SimDate,
	pregnancies []PregnancyRecord,
	activePreg *PregnancyRecord,
	rhSensitized bool,
	resolved map[string]AttributeHistoryEntry,
) {
	if !born {
		return
	}
	switch snap.Identity.Gender {
	case GenderFemale:
		var fr FemaleReproductiveProfile
		if in.BaselineFemaleRepro != nil {
			fr = *in.BaselineFemaleRepro
		} else {
			fr.ClimacteriumState = ClimacteriumPreMenarche
			fr.UpdatedAtSim = cutoff
		}
		fr.RhSensitized = rhSensitized
		if entry, ok := resolved["vaginismus"]; ok {
			if b, err := parseBoolJSON(entry.NewValueJSON); err == nil {
				fr.Vaginismus = b
			}
		}
		if entry, ok := resolved["lubrication_quality"]; ok {
			if v, err := parseFloat32JSON(entry.NewValueJSON); err == nil {
				fr.LubricationQuality = v
			}
		}
		if entry, ok := resolved["climacterium_state"]; ok {
			if s, err := parseStringJSON(entry.NewValueJSON); err == nil {
				fr.ClimacteriumState = ClimacteriumState(s)
			}
		}
		if fr.DateOfFirstMenstruation != nil && atDate.Before(*fr.DateOfFirstMenstruation) {
			fr.DateOfFirstMenstruation = nil
			fr.ClimacteriumState = ClimacteriumPreMenarche
		}
		if fr.DateOfFirstOvulation != nil && atDate.Before(*fr.DateOfFirstOvulation) {
			fr.DateOfFirstOvulation = nil
		}
		if fr.ClimacteriumDate != nil && atDate.Before(*fr.ClimacteriumDate) {
			fr.ClimacteriumDate = nil
		}
		var parity int32
		for _, p := range pregnancies {
			if p.Outcome == PregnancyOutcomeLiveBirth && p.ResolvedAtSim != nil && !p.ResolvedAtSim.UTC().After(cutoff) {
				parity++
			}
		}
		fr.LiveBirthParity = parity
		snap.FemaleReproduction = &fr

		resolveMenstruationPhase(snap, in.MenstruationCycles, pregnancies, activePreg, fr, atSimDate(atDate), cutoff, in.DiscoveryMode)
		applyBreastProfile(snap, in.BaselineBreast, ageYears, activePreg, in.MammaryCurveVersion, in.DiscoveryMode, resolved, cutoff)

	case GenderMale:
		var mr MaleReproductiveProfile
		if in.BaselineMaleRepro != nil {
			mr = *in.BaselineMaleRepro
		} else {
			mr.UpdatedAtSim = cutoff
		}
		if mr.DateOfFirstFertility != nil && atDate.Before(*mr.DateOfFirstFertility) {
			mr.DateOfFirstFertility = nil
		}
		if ageYears < adultSimulationAgeYears {
			mr.PreferredBreastSizeBand = BreastSizePrePubertal
		}
		if mr.DesireRefractoryUntilSim != nil && !mr.DesireRefractoryUntilSim.UTC().After(cutoff) {
			mr.DesireRefractoryUntilSim = nil
		}
		if deceased {
			mr.ErectionQuality = 0
		}
		snap.MaleReproduction = &mr

		var ej []time.Time
		for _, ts := range in.EjaculationTimestamps {
			if !ts.UTC().After(cutoff) {
				ej = append(ej, ts.UTC())
			}
		}
		snap.RecentEjaculationTimestamps = ej
	}
}

func atSimDate(d SimDate) SimDate { return d }

func resolveMenstruationPhase(
	snap *CharacterStateSnapshot,
	cycles []MenstruationCycle,
	pregnancies []PregnancyRecord,
	activePreg *PregnancyRecord,
	fr FemaleReproductiveProfile,
	atDate SimDate,
	cutoff time.Time,
	discovery DiscoveryMode,
) {
	// Logical menstrual-cycle supersession: omit baseline cycles overlapping any
	// Concept §2.8.3 reappearance pregnancy window without deleting historical rows.
	var reappWindows []PregnancyRecord
	for _, p := range pregnancies {
		if p.IsReappearancePregnancy {
			reappWindows = append(reappWindows, p)
		}
	}

	var validCycles []MenstruationCycle
	for _, c := range cycles {
		if atDate.Before(c.StartDate) {
			continue
		}
		cStart := c.StartDate.ToTimeUTC()
		cEnd := c.EndDate.ToTimeUTC().Add(defaultRealisticCutoff)
		superseded := false
		for _, rw := range reappWindows {
			if cStart.Before(rw.RecoveryEndSim.UTC()) && cEnd.After(rw.StartedAtSim.UTC()) {
				superseded = true
				break
			}
		}
		if !superseded {
			validCycles = append(validCycles, c)
		}
	}

	for _, c := range slices.Backward(validCycles) {
		if !atDate.Before(c.StartDate) && !c.EndDate.Before(atDate) {
			s, e := c.StartDate, c.EndDate
			snap.CurrentCycleStart = &s
			snap.CurrentCycleEnd = &e
			if discovery == DiscoveryModeClinicalTransparent && c.OvulationDate != nil {
				ov := *c.OvulationDate
				snap.PredictedNextOvulation = &ov
			}
			break
		}
	}

	if activePreg != nil {
		if activePreg.ResolvedAtSim != nil && !cutoff.Before(activePreg.ResolvedAtSim.UTC()) {
			if activePreg.Outcome == PregnancyOutcomePrenatalLoss {
				snap.CurrentCyclePhase = OvarianPhasePostLossRecovery
			} else {
				snap.CurrentCyclePhase = OvarianPhasePostpartumRecovery
			}
			return
		}
		if discovery == DiscoveryModeClinicalTransparent || activePreg.IsClinicallyRecognized {
			snap.CurrentCyclePhase = OvarianPhasePregnant
			return
		}
	}

	switch fr.ClimacteriumState {
	case ClimacteriumPreMenarche:
		snap.CurrentCyclePhase = OvarianPhasePreMenarche
	case ClimacteriumClimacteric:
		snap.CurrentCyclePhase = OvarianPhaseClimacteric
	case ClimacteriumPerimenopausal:
		snap.CurrentCyclePhase = OvarianPhasePerimenopausal
	default:
		snap.CurrentCyclePhase = OvarianPhaseFollicular
	}
}

func applyBreastProfile(
	snap *CharacterStateSnapshot,
	baseline *BreastProfile,
	ageYears int,
	activePreg *PregnancyRecord,
	mammaryVersion string,
	discovery DiscoveryMode,
	resolved map[string]AttributeHistoryEntry,
	cutoff time.Time,
) {
	if baseline == nil {
		return
	}
	bp := *baseline
	if bp.MammaryCurveVersion == "" {
		bp.MammaryCurveVersion = mammaryVersion
	}
	if entry, ok := resolved["breast_volume_ml"]; ok {
		if v, err := parseFloat32JSON(entry.NewValueJSON); err == nil {
			bp.BreastVolumeML = v
			bp.UpdatedAtSim = entry.EffectiveAtSim
		}
	}
	if entry, ok := resolved["breast_size_band"]; ok {
		if s, err := parseStringJSON(entry.NewValueJSON); err == nil {
			bp.BreastSizeBand = BreastSizeBand(s)
		}
	}
	if entry, ok := resolved["breast_age_appearance_stage"]; ok {
		if s, err := parseStringJSON(entry.NewValueJSON); err == nil {
			bp.BreastAgeAppearanceStage = BreastAgeAppearanceStage(s)
		}
	}
	if entry, ok := resolved["breast_firmness_index"]; ok {
		if v, err := parseInt32JSON(entry.NewValueJSON); err == nil {
			bp.BreastFirmnessIndex = v
		}
	}
	if entry, ok := resolved["pregnancy_volume_delta_ml"]; ok {
		if v, err := parseFloat32JSON(entry.NewValueJSON); err == nil {
			bp.PregnancyVolumeDeltaML = v
		}
	}
	if entry, ok := resolved["breast_ache_severity"]; ok {
		if s, err := parseStringJSON(entry.NewValueJSON); err == nil {
			bp.BreastAcheSeverity = BreastAcheSeverity(s)
		}
	}
	if entry, ok := resolved["breast_ache_score"]; ok {
		if v, err := parseInt32JSON(entry.NewValueJSON); err == nil {
			bp.BreastAcheScore = v
		}
	}

	if activePreg == nil {
		bp.PregnancyVolumeDeltaML = 0
		bp.BreastAcheScore = 0
		bp.BreastAcheSeverity = BreastAcheNone
		bp.DesireComfortFactor = 1.0
	} else if discovery == DiscoveryModeRealisticFog && !activePreg.IsClinicallyRecognized {
		// Under REALISTIC_FOG before clinical confirmation, conceal the raw
		// pregnancy volume delta while preserving breast ache cues.
		bp.PregnancyVolumeDeltaML = 0
	}

	// Hard PRE_PUBERTAL child-safety lock (ADR-0021).
	if bp.BreastSizeBand == BreastSizePrePubertal || ageYears < 8 {
		bp.BreastSizeBand = BreastSizePrePubertal
		bp.BreastAgeAppearanceStage = BreastStagePrePubertal
		bp.BreastVolumeML = 0
		bp.BreastFirmnessIndex = 0
		bp.PregnancyVolumeDeltaML = 0
		bp.BreastAcheScore = 0
		bp.BreastAcheSeverity = BreastAcheNone
		bp.DesireComfortFactor = 1.0
	}
	if discovery == DiscoveryModeRealisticFog {
		bp.BreastCancerGeneticRisk = 0
	}
	if bp.UpdatedAtSim.IsZero() {
		bp.UpdatedAtSim = cutoff
	}
	snap.BreastProfile = &bp
}

func applyDesireSnapshot(
	snap *CharacterStateSnapshot,
	in StateReconstructionInput,
	born, deceased bool,
	ageYears int,
	cutoff time.Time,
	discovery DiscoveryMode,
	_ map[string]AttributeHistoryEntry,
) {
	ds := DesireSnapshot{
		CharacterID:  snap.Identity.ID,
		CurveVersion: in.DesireCurveVersion,
	}
	if !born || ageYears < adultSimulationAgeYears {
		ds.DesireState = DesireStatePrePubertal
		snap.Desire = &ds
		return
	}
	if deceased {
		ds.DesireState = DesireStateDeceased
		snap.Desire = &ds
		return
	}

	var maxDP, curDP int32
	if snap.Intercourse != nil {
		maxDP = snap.Intercourse.DesirePointsMax
		curDP = snap.Intercourse.DesirePointsCurrent
		if ds.CurveVersion == "" {
			ds.CurveVersion = snap.Intercourse.DesireCurveVersion
		}
	}
	if maxDP == 0 {
		maxDP = 24
	}
	ds.MaxDP = maxDP
	ds.CurrentDP = min(maxDP, max(int32(0), curDP))

	var refractoryUntil *time.Time
	if snap.MaleReproduction != nil && snap.MaleReproduction.DesireRefractoryUntilSim != nil && snap.MaleReproduction.DesireRefractoryUntilSim.UTC().After(cutoff) {
		t := snap.MaleReproduction.DesireRefractoryUntilSim.UTC()
		refractoryUntil = &t
	}
	if in.GroupID != nil && in.GroupDesireCheckpoint != nil && in.GroupDesireCheckpoint.GroupID == *in.GroupID && !in.GroupDesireCheckpoint.LastDesireEventAtSim.UTC().After(cutoff) {
		ds.CurrentDP = min(maxDP, max(int32(0), in.GroupDesireCheckpoint.DesirePointsCurrent))
		ds.IsGroupCheckpointOverlay = true
		if in.GroupDesireCheckpoint.DesireRefractoryUntilSim != nil && in.GroupDesireCheckpoint.DesireRefractoryUntilSim.UTC().After(cutoff) {
			t := in.GroupDesireCheckpoint.DesireRefractoryUntilSim.UTC()
			refractoryUntil = &t
		} else {
			refractoryUntil = nil
		}
	}
	ds.RefractoryUntilSim = refractoryUntil

	inRefractory := snap.Identity.Gender == GenderMale && refractoryUntil != nil && cutoff.Before(*refractoryUntil)
	switch {
	case inRefractory && ds.CurrentDP == 0:
		ds.DesireState = DesireStateRefractorySatisfied
	case inRefractory:
		ds.DesireState = DesireStateRefractoryLocked
	case ds.CurrentDP == 0:
		ds.DesireState = DesireStateSatisfied
	default:
		pct := float64(ds.CurrentDP) / float64(maxDP)
		switch {
		case pct >= 0.85:
			ds.DesireState = DesireStatePeakDesire
		case pct >= 0.60:
			ds.DesireState = DesireStateHighDesire
		case pct >= 0.25:
			ds.DesireState = DesireStateReceptive
		default:
			ds.DesireState = DesireStateLowDesire
		}
	}

	ds.WillingToStartIntercourse = ds.CurrentDP > 0 && !inRefractory
	if snap.Identity.Gender == GenderMale && ds.WillingToStartIntercourse && snap.MaleReproduction != nil {
		ds.ErectionAchievable = true
		ds.EffectiveErectionQuality = snap.MaleReproduction.ErectionQuality
	}
	if snap.BreastProfile != nil && snap.BreastProfile.BreastAcheScore >= 10 {
		var multPtr *float32
		if discovery == DiscoveryModeClinicalTransparent {
			cf := snap.BreastProfile.DesireComfortFactor
			multPtr = &cf
		}
		ds.Modifiers = append(ds.Modifiers, DesireModifierPill{
			Code:          "MASTALGIA_COMFORT",
			Label:         "Breast tenderness comfort factor",
			Multiplier:    multPtr,
			FogObservable: true,
		})
	}
	snap.Desire = &ds
}

func applyMedicalDrugs(snap *CharacterStateSnapshot, drugs []MedicalDrugInterval, cutoff time.Time, discovery DiscoveryMode) {
	for _, d := range drugs {
		if d.StartedAtSim.UTC().After(cutoff) {
			continue
		}
		item := d
		if item.StoppedAtSim != nil && item.StoppedAtSim.UTC().After(cutoff) {
			// Future stop timestamp must never leak when viewing T_sim prior to stop.
			item.StoppedAtSim = nil
			item.IsActive = true
		}
		if discovery == DiscoveryModeRealisticFog {
			item.ContraceptionPillLapsed = false
		}
		snap.MedicalDrugs = append(snap.MedicalDrugs, item)
	}
}

func applyPregnanciesAndBonds(
	snap *CharacterStateSnapshot,
	pregnancies []PregnancyRecord,
	activePreg *PregnancyRecord,
	bonds []PartnerBond,
	cutoff time.Time,
	discovery DiscoveryMode,
) {
	if activePreg != nil && (discovery == DiscoveryModeClinicalTransparent || activePreg.IsClinicallyRecognized) {
		ap := *activePreg
		snap.ActivePregnancy = &ap
	}
	for _, p := range pregnancies {
		if p.Outcome == PregnancyOutcomeOngoing {
			continue
		}
		if discovery == DiscoveryModeRealisticFog && !p.IsClinicallyRecognized {
			continue
		}
		snap.ObstetricHistory = append(snap.ObstetricHistory, p)
	}
	for _, b := range bonds {
		if !b.EstablishedAtSim.UTC().After(cutoff) {
			snap.PartnerBonds = append(snap.PartnerBonds, b)
		}
	}
}

func uuidPtrEqual(a, b *uuid.UUID) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func parseFloat32JSON(raw []byte) (float32, error) {
	var f float64
	if err := json.Unmarshal(raw, &f); err == nil {
		return float32(f), nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		v, pErr := strconv.ParseFloat(strings.TrimSpace(s), 32)
		if pErr == nil {
			return float32(v), nil
		}
	}
	return 0, fmt.Errorf("expected float JSON, got %q", string(raw))
}

func parseInt32JSON(raw []byte) (int32, error) {
	var n int64
	if err := json.Unmarshal(raw, &n); err == nil {
		return int32(n), nil //nolint:gosec // Bounded clinical integer metrics fit within int32.
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		v, pErr := strconv.ParseInt(strings.TrimSpace(s), 10, 32)
		if pErr == nil {
			return int32(v), nil
		}
	}
	return 0, fmt.Errorf("expected int32 JSON, got %q", string(raw))
}

func parseBoolJSON(raw []byte) (bool, error) {
	var b bool
	if err := json.Unmarshal(raw, &b); err != nil {
		return false, err
	}
	return b, nil
}

func parseStringJSON(raw []byte) (string, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", err
	}
	return s, nil
}
