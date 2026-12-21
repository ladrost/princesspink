// SPDX-License-Identifier: BSD-3-Clause

package refdata

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
)

// BaseDPCurve holds age- and gender-specific baseline Desire Points ceiling
// parameters loaded from desire_reference_curves.sqlite (ADR-0020).
type BaseDPCurve struct {
	Gender       string
	AgeStart     int
	AgeEnd       int
	BaseDPMax    float64
	CircadianAmp float64
}

// BaseRecoveryCurve holds age- and gender-specific Desire Points recovery
// velocity and baseline male refractory lockout parameters (ADR-0020).
type BaseRecoveryCurve struct {
	Gender            string
	AgeStart          int
	AgeEnd            int
	DPPerSimHour      float64
	BaseRefractoryMin int32
}

// EncounterDPCost holds versioned encounter DP expenditure and post-orgasm
// refractory triggers from desire_reference_curves.sqlite (ADR-0020).
type EncounterDPCost struct {
	Gender                 string
	OutcomeCode            string
	DPCostMin              int32
	DPCostDefault          int32
	DPCostMax              int32
	PostOrgasmPauseMin     int32
	TriggersMaleRefractory bool
}

// BiologicalModifier holds a physiological, psychological, relational, or
// pharmacological multiplier pair from desire_reference_curves.sqlite (ADR-0020).
type BiologicalModifier struct {
	FactorDomain           string
	ConditionCode          string
	Gender                 string
	DPMaxMultiplier        float64
	RecoveryRateMultiplier float64
	FogVisible             bool
	FogLabel               string
}

// DiurnalCircadianBand defines a periodic 24-hour UTC circadian recovery
// rate segment from desire_reference_curves.sqlite (ADR-0020).
type DiurnalCircadianBand struct {
	Gender            string
	HourStart         int
	HourEnd           int
	RateMultiplier    float64
	IsNocturnalWindow bool
}

// MammaryBounds holds versioned clinical breast appearance, male affinity, and
// mastalgia comfort bounds from mammary_reference_curves.sqlite (ADR-0021).
type MammaryBounds struct {
	AdultAgeFloorYears         int
	ComfortFactorMin           float64
	ComfortFactorMax           float64
	AffinityDeadZoneAbs        float64
	AffinitySizeWeight         float64
	AffinityAgeWeight          float64
	AffinityLikedMaxDPBonus    float64
	AffinityDislikedMaxPenalty float64
	VisualSalienceMin          float64
	VisualSalienceMax          float64
	PreferenceToleranceMin     float64
	PreferenceToleranceMax     float64
}

// FirmnessVisualCurve maps female age and parity bands to clinical dermal
// firmness and age-appearance baseline cues (ADR-0021).
type FirmnessVisualCurve struct {
	AgeStart          int
	ParityBand        string
	BaseFirmness      float64
	AgeVisualBaseline float64
}

// MaleAgeReactivityCurve models male chronological age visual reactivity,
// partner bond buffering, and own-age-cohort adaptation (ADR-0021).
type MaleAgeReactivityCurve struct {
	AgeStart             int
	AgeEnd               int
	ReactivityMultiplier float64
	BondBufferWeight     float64
	OwnCohortAdaptation  float64
}

type modifierKey struct {
	domain string
	code   string
	gender string
}

type costKey struct {
	gender string
	code   string
}

func loadExtendedDesireCurves(ctx context.Context, db *sql.DB, ds *LoadedDatasets) error {
	baseDP, err := loadBaseDPCurves(ctx, db)
	if err != nil {
		return err
	}
	baseRec, err := loadBaseRecoveryCurves(ctx, db)
	if err != nil {
		return err
	}
	mods, err := loadBiologicalModifiers(ctx, db)
	if err != nil {
		return err
	}
	circ, err := loadDiurnalCircadianCurves(ctx, db)
	if err != nil {
		return err
	}
	costs, err := loadEncounterDPCosts(ctx, db)
	if err != nil {
		return err
	}
	ds.BaseDPCurves = baseDP
	ds.BaseRecoveryCurves = baseRec
	ds.BiologicalModifiers = mods
	ds.DiurnalCircadianCurves = circ
	ds.EncounterDPCosts = costs
	return nil
}

func loadExtendedMammaryCurves(ctx context.Context, db *sql.DB, ds *LoadedDatasets) error {
	mBounds, err := loadMammaryBounds(ctx, db)
	if err != nil {
		return err
	}
	bandIdx, err := loadSizeBandIndices(ctx, db)
	if err != nil {
		return err
	}
	firmVisual, err := loadFirmnessVisualCurves(ctx, db)
	if err != nil {
		return err
	}
	maleReact, err := loadMaleAgeReactivityCurves(ctx, db)
	if err != nil {
		return err
	}
	ds.MammaryBounds = mBounds
	ds.SizeBandIndices = bandIdx
	ds.FirmnessVisualCurves = firmVisual
	ds.MaleAgeReactivity = maleReact
	return nil
}

func loadBaseDPCurves(ctx context.Context, db *sql.DB) (_ []BaseDPCurve, retErr error) {
	rows, err := db.QueryContext(ctx, `
		SELECT gender, age_band_start_yr, age_band_end_yr, base_dp_max, circadian_amp
		FROM base_dp_curves
		ORDER BY gender ASC, age_band_start_yr ASC;
	`)
	if err != nil {
		return nil, fmt.Errorf("query base_dp_curves: %w", errors.Join(ErrVerificationFailed, err))
	}
	defer closeRows(rows, &retErr)

	var out []BaseDPCurve
	for rows.Next() {
		var r BaseDPCurve
		if scanErr := rows.Scan(&r.Gender, &r.AgeStart, &r.AgeEnd, &r.BaseDPMax, &r.CircadianAmp); scanErr != nil {
			return nil, fmt.Errorf("scan base_dp_curves: %w", scanErr)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate base_dp_curves: %w", err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("base_dp_curves is empty: %w", ErrVerificationFailed)
	}
	return out, nil
}

func loadBaseRecoveryCurves(ctx context.Context, db *sql.DB) (_ []BaseRecoveryCurve, retErr error) {
	rows, err := db.QueryContext(ctx, `
		SELECT gender, age_band_start_yr, age_band_end_yr, dp_per_sim_hour, base_refractory_min
		FROM base_recovery_curves
		ORDER BY gender ASC, age_band_start_yr ASC;
	`)
	if err != nil {
		return nil, fmt.Errorf("query base_recovery_curves: %w", errors.Join(ErrVerificationFailed, err))
	}
	defer closeRows(rows, &retErr)

	var out []BaseRecoveryCurve
	for rows.Next() {
		var r BaseRecoveryCurve
		if scanErr := rows.Scan(&r.Gender, &r.AgeStart, &r.AgeEnd, &r.DPPerSimHour, &r.BaseRefractoryMin); scanErr != nil {
			return nil, fmt.Errorf("scan base_recovery_curves: %w", scanErr)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate base_recovery_curves: %w", err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("base_recovery_curves is empty: %w", ErrVerificationFailed)
	}
	return out, nil
}

func loadBiologicalModifiers(ctx context.Context, db *sql.DB) (_ map[modifierKey]BiologicalModifier, retErr error) {
	rows, err := db.QueryContext(ctx, `
		SELECT factor_domain, condition_code, gender, dp_max_multiplier, recovery_rate_multiplier, fog_visible, fog_label
		FROM biological_recovery_modifiers;
	`)
	if err != nil {
		return nil, fmt.Errorf("query biological_recovery_modifiers: %w", errors.Join(ErrVerificationFailed, err))
	}
	defer closeRows(rows, &retErr)

	out := make(map[modifierKey]BiologicalModifier)
	for rows.Next() {
		var (
			m      BiologicalModifier
			fogInt int
		)
		if scanErr := rows.Scan(&m.FactorDomain, &m.ConditionCode, &m.Gender, &m.DPMaxMultiplier, &m.RecoveryRateMultiplier, &fogInt, &m.FogLabel); scanErr != nil {
			return nil, fmt.Errorf("scan biological_recovery_modifiers: %w", scanErr)
		}
		m.FogVisible = fogInt != 0
		out[modifierKey{domain: m.FactorDomain, code: m.ConditionCode, gender: m.Gender}] = m
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate biological_recovery_modifiers: %w", err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("biological_recovery_modifiers is empty: %w", ErrVerificationFailed)
	}
	return out, nil
}

func loadDiurnalCircadianCurves(ctx context.Context, db *sql.DB) (_ []DiurnalCircadianBand, retErr error) {
	rows, err := db.QueryContext(ctx, `
		SELECT gender, hour_utc_start, hour_utc_end, rate_multiplier, is_nocturnal_sleep_window
		FROM diurnal_circadian_curves
		ORDER BY gender ASC, hour_utc_start ASC;
	`)
	if err != nil {
		return nil, fmt.Errorf("query diurnal_circadian_curves: %w", errors.Join(ErrVerificationFailed, err))
	}
	defer closeRows(rows, &retErr)

	var out []DiurnalCircadianBand
	for rows.Next() {
		var (
			b        DiurnalCircadianBand
			sleepInt int
		)
		if scanErr := rows.Scan(&b.Gender, &b.HourStart, &b.HourEnd, &b.RateMultiplier, &sleepInt); scanErr != nil {
			return nil, fmt.Errorf("scan diurnal_circadian_curves: %w", scanErr)
		}
		b.IsNocturnalWindow = sleepInt != 0
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate diurnal_circadian_curves: %w", err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("diurnal_circadian_curves is empty: %w", ErrVerificationFailed)
	}
	return out, nil
}

func loadEncounterDPCosts(ctx context.Context, db *sql.DB) (_ map[costKey]EncounterDPCost, retErr error) {
	rows, err := db.QueryContext(ctx, `
		SELECT gender, encounter_outcome_code, dp_cost_min, dp_cost_default, dp_cost_max, post_orgasm_pause_min, triggers_male_refractory
		FROM encounter_dp_costs;
	`)
	if err != nil {
		return nil, fmt.Errorf("query encounter_dp_costs: %w", errors.Join(ErrVerificationFailed, err))
	}
	defer closeRows(rows, &retErr)

	out := make(map[costKey]EncounterDPCost)
	for rows.Next() {
		var (
			c    EncounterDPCost
			trig int
		)
		if scanErr := rows.Scan(&c.Gender, &c.OutcomeCode, &c.DPCostMin, &c.DPCostDefault, &c.DPCostMax, &c.PostOrgasmPauseMin, &trig); scanErr != nil {
			return nil, fmt.Errorf("scan encounter_dp_costs: %w", scanErr)
		}
		c.TriggersMaleRefractory = trig != 0
		out[costKey{gender: c.Gender, code: c.OutcomeCode}] = c
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate encounter_dp_costs: %w", err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("encounter_dp_costs is empty: %w", ErrVerificationFailed)
	}
	return out, nil
}

func loadMammaryBounds(ctx context.Context, db *sql.DB) (_ MammaryBounds, retErr error) {
	rows, err := db.QueryContext(ctx, `SELECT config_key, numeric_value FROM mammary_bounds_config;`)
	if err != nil {
		return MammaryBounds{}, fmt.Errorf("query mammary_bounds_config: %w", errors.Join(ErrVerificationFailed, err))
	}
	defer closeRows(rows, &retErr)

	vals := make(map[string]float64)
	for rows.Next() {
		var k string
		var v float64
		if scanErr := rows.Scan(&k, &v); scanErr != nil {
			return MammaryBounds{}, fmt.Errorf("scan mammary_bounds_config: %w", scanErr)
		}
		vals[k] = v
	}
	if err := rows.Err(); err != nil {
		return MammaryBounds{}, fmt.Errorf("iterate mammary_bounds_config: %w", err)
	}

	required := []string{
		"adult_age_floor_years",
		"comfort_factor_min",
		"comfort_factor_max",
		"affinity_dead_zone_abs",
		"affinity_size_weight",
		"affinity_age_weight",
		"affinity_liked_max_dp_bonus",
		"affinity_disliked_max_dp_penalty",
		"visual_salience_min",
		"visual_salience_max",
		"preference_tolerance_min",
		"preference_tolerance_max",
	}
	for _, key := range required {
		if _, ok := vals[key]; !ok {
			return MammaryBounds{}, fmt.Errorf("mammary_bounds_config missing required key %q: %w", key, ErrVerificationFailed)
		}
	}

	return MammaryBounds{
		AdultAgeFloorYears:         int(math.Round(vals["adult_age_floor_years"])),
		ComfortFactorMin:           vals["comfort_factor_min"],
		ComfortFactorMax:           vals["comfort_factor_max"],
		AffinityDeadZoneAbs:        vals["affinity_dead_zone_abs"],
		AffinitySizeWeight:         vals["affinity_size_weight"],
		AffinityAgeWeight:          vals["affinity_age_weight"],
		AffinityLikedMaxDPBonus:    vals["affinity_liked_max_dp_bonus"],
		AffinityDislikedMaxPenalty: vals["affinity_disliked_max_dp_penalty"],
		VisualSalienceMin:          vals["visual_salience_min"],
		VisualSalienceMax:          vals["visual_salience_max"],
		PreferenceToleranceMin:     vals["preference_tolerance_min"],
		PreferenceToleranceMax:     vals["preference_tolerance_max"],
	}, nil
}

func loadSizeBandIndices(ctx context.Context, db *sql.DB) (_ map[string]int, retErr error) {
	rows, err := db.QueryContext(ctx, `
		SELECT DISTINCT size_band, band_index
		FROM mammary_size_band_thresholds
		ORDER BY band_index ASC;
	`)
	if err != nil {
		return nil, fmt.Errorf("query mammary_size_band_thresholds: %w", errors.Join(ErrVerificationFailed, err))
	}
	defer closeRows(rows, &retErr)

	out := make(map[string]int)
	for rows.Next() {
		var band string
		var idx int
		if scanErr := rows.Scan(&band, &idx); scanErr != nil {
			return nil, fmt.Errorf("scan mammary_size_band_thresholds: %w", scanErr)
		}
		out[band] = idx
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate mammary_size_band_thresholds: %w", err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("mammary_size_band_thresholds is empty: %w", ErrVerificationFailed)
	}
	return out, nil
}

func loadFirmnessVisualCurves(ctx context.Context, db *sql.DB) (_ []FirmnessVisualCurve, retErr error) {
	rows, err := db.QueryContext(ctx, `
		SELECT age_band_start_yr, parity_band, base_firmness, age_visual_baseline
		FROM mammary_firmness_curves
		ORDER BY age_band_start_yr ASC, parity_band ASC;
	`)
	if err != nil {
		return nil, fmt.Errorf("query mammary_firmness_curves: %w", errors.Join(ErrVerificationFailed, err))
	}
	defer closeRows(rows, &retErr)

	var out []FirmnessVisualCurve
	for rows.Next() {
		var r FirmnessVisualCurve
		if scanErr := rows.Scan(&r.AgeStart, &r.ParityBand, &r.BaseFirmness, &r.AgeVisualBaseline); scanErr != nil {
			return nil, fmt.Errorf("scan mammary_firmness_curves: %w", scanErr)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate mammary_firmness_curves: %w", err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("mammary_firmness_curves is empty: %w", ErrVerificationFailed)
	}
	return out, nil
}

func loadMaleAgeReactivityCurves(ctx context.Context, db *sql.DB) (_ []MaleAgeReactivityCurve, retErr error) {
	rows, err := db.QueryContext(ctx, `
		SELECT male_age_band_start_yr, male_age_band_end_yr, reactivity_multiplier, bond_buffer_weight, own_cohort_adaptation
		FROM male_age_visual_reactivity_curves
		ORDER BY male_age_band_start_yr ASC;
	`)
	if err != nil {
		return nil, fmt.Errorf("query male_age_visual_reactivity_curves: %w", errors.Join(ErrVerificationFailed, err))
	}
	defer closeRows(rows, &retErr)

	var out []MaleAgeReactivityCurve
	for rows.Next() {
		var r MaleAgeReactivityCurve
		if scanErr := rows.Scan(&r.AgeStart, &r.AgeEnd, &r.ReactivityMultiplier, &r.BondBufferWeight, &r.OwnCohortAdaptation); scanErr != nil {
			return nil, fmt.Errorf("scan male_age_visual_reactivity_curves: %w", scanErr)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate male_age_visual_reactivity_curves: %w", err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("male_age_visual_reactivity_curves is empty: %w", ErrVerificationFailed)
	}
	return out, nil
}

func closeRows(rows *sql.Rows, retErr *error) {
	if closeErr := rows.Close(); closeErr != nil {
		*retErr = errors.Join(*retErr, closeErr)
	}
}

// BaseDPFor resolves the verified baseline Desire Points ceiling curve for
// biological gender and completed chronological ageYears.
func (d *LoadedDatasets) BaseDPFor(gender string, ageYears int) (BaseDPCurve, bool) {
	if d == nil {
		return BaseDPCurve{}, false
	}
	for _, c := range d.BaseDPCurves {
		if c.Gender == gender && ageYears >= c.AgeStart && ageYears <= c.AgeEnd {
			return c, true
		}
	}
	return BaseDPCurve{}, false
}

// BaseRecoveryFor resolves the verified baseline recovery rate and male
// refractory period for biological gender and completed chronological ageYears.
func (d *LoadedDatasets) BaseRecoveryFor(gender string, ageYears int) (BaseRecoveryCurve, bool) {
	if d == nil {
		return BaseRecoveryCurve{}, false
	}
	for _, c := range d.BaseRecoveryCurves {
		if c.Gender == gender && ageYears >= c.AgeStart && ageYears <= c.AgeEnd {
			return c, true
		}
	}
	return BaseRecoveryCurve{}, false
}

// ModifierFor looks up a biological recovery modifier by domain, condition, and
// gender, falling back to gender-universal "ALL" rows when no sex-specific
// entry exists.
func (d *LoadedDatasets) ModifierFor(factorDomain, conditionCode, gender string) (BiologicalModifier, bool) {
	if d == nil || len(d.BiologicalModifiers) == 0 {
		return BiologicalModifier{}, false
	}
	if m, ok := d.BiologicalModifiers[modifierKey{domain: factorDomain, code: conditionCode, gender: gender}]; ok {
		return m, true
	}
	if m, ok := d.BiologicalModifiers[modifierKey{domain: factorDomain, code: conditionCode, gender: "ALL"}]; ok {
		return m, true
	}
	return BiologicalModifier{}, false
}

// CircadianBandsFor returns the ordered 24-hour UTC diurnal circadian segments
// for gender.
func (d *LoadedDatasets) CircadianBandsFor(gender string) []DiurnalCircadianBand {
	if d == nil {
		return nil
	}
	var out []DiurnalCircadianBand
	for _, b := range d.DiurnalCircadianCurves {
		if b.Gender == gender {
			out = append(out, b)
		}
	}
	return out
}

// SizeBandIndex returns the ordinal clinical band index (0..8) loaded from
// mammary_size_band_thresholds.
func (d *LoadedDatasets) SizeBandIndex(sizeBand string) (int, bool) {
	if d == nil || len(d.SizeBandIndices) == 0 {
		return 0, false
	}
	idx, ok := d.SizeBandIndices[sizeBand]
	return idx, ok
}

// FirmnessVisualFor returns the nearest verified age/parity firmness baseline
// curve row at or below ageYears.
func (d *LoadedDatasets) FirmnessVisualFor(ageYears int, parityBand string) (FirmnessVisualCurve, bool) {
	if d == nil || len(d.FirmnessVisualCurves) == 0 {
		return FirmnessVisualCurve{}, false
	}
	var (
		matched FirmnessVisualCurve
		found   bool
	)
	for _, c := range d.FirmnessVisualCurves {
		if c.ParityBand != parityBand {
			continue
		}
		if c.AgeStart <= ageYears && (!found || c.AgeStart > matched.AgeStart) {
			matched = c
			found = true
		}
	}
	return matched, found
}

// MaleAgeReactivityFor returns the verified adult male age-reactivity curve
// row covering maleAgeYears.
func (d *LoadedDatasets) MaleAgeReactivityFor(maleAgeYears int) (MaleAgeReactivityCurve, bool) {
	if d == nil {
		return MaleAgeReactivityCurve{}, false
	}
	for _, c := range d.MaleAgeReactivity {
		if maleAgeYears >= c.AgeStart && maleAgeYears <= c.AgeEnd {
			return c, true
		}
	}
	return MaleAgeReactivityCurve{}, false
}
