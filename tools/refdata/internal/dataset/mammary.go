// SPDX-License-Identifier: BSD-3-Clause

package dataset

import (
	"context"
	"database/sql"
	"fmt"
	"math"
)

type mammaryDatasetSpec struct{}

func (mammaryDatasetSpec) datasetKey() string { return MammaryDatasetKey }
func (mammaryDatasetSpec) fileName() string   { return MammaryFileName }
func (mammaryDatasetSpec) semanticVersion() string {
	return "1.0.0"
}
func (mammaryDatasetSpec) schemaVersion() string { return "1" }

func (mammaryDatasetSpec) scientificSources() string {
	return "Eriksson N et al. (2012) BMC Med Genet 13:53 DOI:10.1186/1471-2350-13-53; " +
		"Rinker B et al. (2008) Aesthet Surg J 28(5):534-537 DOI:10.1016/j.asj.2008.07.004 PMID:19083576; " +
		"Rinker B et al. (2010) Ann Plast Surg 64(5):579-584 DOI:10.1097/SAP.0b013e3181c39377 PMID:20354434; " +
		"Kusano AS et al. (2006) Int J Cancer 118(8):2031-2034 DOI:10.1002/ijc.21588 PMID:16284954; " +
		"Boyd NF et al. (2007) N Engl J Med 356(3):227-236 DOI:10.1056/NEJMoa062790 PMID:17229950; " +
		"Kuchenbaecker KB et al. (2017) JAMA 317(23):2402-2416 DOI:10.1001/jama.2017.7112"
}

func (mammaryDatasetSpec) createAndPopulate(ctx context.Context, tx *sql.Tx) error {
	ddl := []string{
		`CREATE TABLE mammary_bounds_config (
			config_key    TEXT PRIMARY KEY,
			numeric_value REAL NOT NULL,
			unit          TEXT NOT NULL,
			description   TEXT NOT NULL
		) STRICT;`,
		`CREATE TABLE mammary_volume_curves (
			age_stage         TEXT NOT NULL,
			bmi_band          TEXT NOT NULL CHECK (bmi_band IN ('UNDERWEIGHT', 'NORMAL', 'OVERWEIGHT', 'OBESE')),
			base_volume_ml    REAL NOT NULL CHECK (base_volume_ml >= 0.0 AND base_volume_ml <= 2600.0),
			adiposity_slope   REAL NOT NULL CHECK (adiposity_slope >= 0.0),
			involution_factor REAL NOT NULL CHECK (involution_factor >= 0.0 AND involution_factor <= 1.25),
			PRIMARY KEY (age_stage, bmi_band)
		) STRICT;`,
		`CREATE TABLE mammary_size_band_thresholds (
			chest_frame_band TEXT NOT NULL CHECK (chest_frame_band IN ('PETITE', 'STANDARD', 'BROAD')),
			size_band        TEXT NOT NULL,
			band_index       INTEGER NOT NULL CHECK (band_index >= 0),
			min_volume_ml    REAL NOT NULL CHECK (min_volume_ml >= 0.0),
			max_volume_ml    REAL NOT NULL CHECK (max_volume_ml >= min_volume_ml),
			clinical_label   TEXT NOT NULL,
			PRIMARY KEY (chest_frame_band, size_band)
		) STRICT;`,
		`CREATE TABLE mammary_firmness_curves (
			age_band_start_yr   INTEGER NOT NULL CHECK (age_band_start_yr >= 0),
			parity_band         TEXT NOT NULL CHECK (parity_band IN ('NULLIPAROUS', 'PARITY_1', 'PARITY_2_3', 'PARITY_4_PLUS')),
			base_firmness       REAL NOT NULL CHECK (base_firmness >= 0.0 AND base_firmness <= 100.0),
			weight_swing_penalty REAL NOT NULL CHECK (weight_swing_penalty >= 0.0),
			age_visual_baseline REAL NOT NULL CHECK (age_visual_baseline >= 0.0 AND age_visual_baseline <= 1.20),
			PRIMARY KEY (age_band_start_yr, parity_band)
		) STRICT;`,
		`CREATE TABLE gestational_mammogenesis_curves (
			gestation_phase       TEXT PRIMARY KEY,
			volume_delta_pct_min  REAL NOT NULL CHECK (volume_delta_pct_min >= 0.0),
			volume_delta_pct_max  REAL NOT NULL CHECK (volume_delta_pct_max >= volume_delta_pct_min),
			ache_score_min        INTEGER NOT NULL CHECK (ache_score_min BETWEEN 0 AND 100),
			ache_score_base       INTEGER NOT NULL CHECK (ache_score_base BETWEEN ache_score_min AND 100),
			ache_score_max        INTEGER NOT NULL CHECK (ache_score_max BETWEEN ache_score_base AND 100),
			comfort_factor_min    REAL NOT NULL CHECK (comfort_factor_min >= 0.35 AND comfort_factor_min <= 1.00),
			comfort_factor_max    REAL NOT NULL CHECK (comfort_factor_max >= comfort_factor_min AND comfort_factor_max <= 1.00),
			fog_reveal_pregnancy  INTEGER NOT NULL CHECK (fog_reveal_pregnancy IN (0, 1))
		) STRICT;`,
		`CREATE TABLE mastalgia_comfort_curve (
			ache_score_min      INTEGER PRIMARY KEY CHECK (ache_score_min BETWEEN 0 AND 100),
			ache_score_max      INTEGER NOT NULL CHECK (ache_score_max BETWEEN ache_score_min AND 100),
			severity_code       TEXT NOT NULL,
			comfort_factor_low  REAL NOT NULL CHECK (comfort_factor_low >= 0.35 AND comfort_factor_low <= 1.00),
			comfort_factor_high REAL NOT NULL CHECK (comfort_factor_high >= comfort_factor_low AND comfort_factor_high <= 1.00)
		) STRICT;`,
		`CREATE TABLE male_visual_preference_priors (
			preferred_band    TEXT PRIMARY KEY,
			band_index        INTEGER NOT NULL CHECK (band_index BETWEEN 2 AND 8),
			population_weight REAL NOT NULL CHECK (population_weight > 0.0 AND population_weight <= 1.0),
			default_tolerance REAL NOT NULL CHECK (default_tolerance BETWEEN 1.0 AND 3.0),
			default_salience  REAL NOT NULL CHECK (default_salience BETWEEN 0.20 AND 1.00)
		) STRICT;`,
		`CREATE TABLE male_age_visual_reactivity_curves (
			male_age_band_start_yr INTEGER PRIMARY KEY CHECK (male_age_band_start_yr >= 0),
			male_age_band_end_yr   INTEGER NOT NULL CHECK (male_age_band_end_yr >= male_age_band_start_yr),
			reactivity_multiplier  REAL NOT NULL CHECK (reactivity_multiplier >= 0.0 AND reactivity_multiplier <= 1.50),
			bond_buffer_weight     REAL NOT NULL CHECK (bond_buffer_weight >= 0.0 AND bond_buffer_weight <= 1.00),
			own_cohort_adaptation  REAL NOT NULL CHECK (own_cohort_adaptation >= 0.0 AND own_cohort_adaptation <= 1.00)
		) STRICT;`,
		`CREATE TABLE breast_cancer_hazard_curves (
			age_band_start_yr       INTEGER NOT NULL CHECK (age_band_start_yr >= 0),
			age_band_end_yr         INTEGER NOT NULL CHECK (age_band_end_yr >= age_band_start_yr),
			care_tier               TEXT NOT NULL CHECK (care_tier IN ('HISTORICAL', 'STANDARD', 'ADVANCED')),
			annual_hazard_rate      REAL NOT NULL CHECK (annual_hazard_rate >= 0.0),
			annual_hazard_cap       REAL NOT NULL CHECK (annual_hazard_cap >= annual_hazard_rate),
			case_fatality_multiplier REAL NOT NULL CHECK (case_fatality_multiplier > 0.0),
			PRIMARY KEY (age_band_start_yr, care_tier)
		) STRICT;`,
		`CREATE TABLE breast_cancer_hazard_ratios (
			risk_factor_code TEXT NOT NULL,
			stratum_code     TEXT NOT NULL,
			hazard_ratio     REAL NOT NULL CHECK (hazard_ratio > 0.0 AND hazard_ratio <= 15.0),
			PRIMARY KEY (risk_factor_code, stratum_code)
		) STRICT;`,
	}
	for _, stmt := range ddl {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("create mammary table: %w", err)
		}
	}

	bounds := []struct {
		key  string
		val  float64
		unit string
		desc string
	}{
		{"adult_age_floor_years", 18.0, "years", "Minimum adult age for male visual attraction modeling (ADR-0021)"},
		{"min_volume_ml", 20.0, "mL", "Minimum post-thelarche unilateral breast volume (0 mL prior to thelarche)"},
		{"max_volume_ml", 2600.0, "mL", "Maximum physiological unilateral breast volume ceiling"},
		{"min_firmness_index", 10.0, "score", "Lower post-thelarche clinical dermal/ligament firmness index"},
		{"max_firmness_index", 98.0, "score", "Upper post-thelarche clinical dermal/ligament firmness index"},
		{"comfort_factor_min", 0.35, "ratio", "Minimum Desire Points mastalgia comfort factor floor (ADR-0020/ADR-0021)"},
		{"comfort_factor_max", 1.00, "ratio", "Maximum Desire Points mastalgia comfort factor ceiling (ADR-0020/ADR-0021)"},
		{"affinity_dead_zone_abs", 0.08, "score", "Neutral dead-zone around zero where visual preference produces 0 DP delta"},
		{"affinity_size_weight", 0.65, "weight", "Weight assigned to breast-size preference match inside adult male affinity"},
		{"affinity_age_weight", 0.35, "weight", "Weight assigned to female age-appearance & male-reactivity alignment"},
		{"affinity_liked_max_dp_bonus", 6.0, "DP", "Maximum positive effective encounter DP willingness bonus"},
		{"affinity_disliked_max_dp_penalty", 8.0, "DP", "Maximum negative effective encounter DP willingness penalty"},
		{"visual_salience_min", 0.20, "weight", "Minimum individual male breast_visual_salience parameter"},
		{"visual_salience_max", 1.00, "weight", "Maximum individual male breast_visual_salience parameter"},
		{"preference_tolerance_min", 1.00, "bands", "Minimum male breast_preference_tolerance breadth in clinical bands"},
		{"preference_tolerance_max", 3.00, "bands", "Maximum male breast_preference_tolerance breadth in clinical bands"},
		{"bc_hr_cap", 15.0, "hazard_ratio", "Upper multiplicative hazard-ratio clamp for breast-neoplasm competing risk"},
	}
	for _, b := range bounds {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO mammary_bounds_config (config_key, numeric_value, unit, description) VALUES (?, ?, ?, ?);`,
			b.key, b.val, b.unit, b.desc,
		); err != nil {
			return fmt.Errorf("insert mammary_bounds_config %q: %w", b.key, err)
		}
	}

	volCurves := []struct {
		stage string
		bmi   string
		vol   float64
		slope float64
		inv   float64
	}{
		// Pre-pubertal child-safety lock: strictly 0 mL across all BMI bands.
		{"PRE_PUBERTAL", "UNDERWEIGHT", 0.0, 0.0, 0.0},
		{"PRE_PUBERTAL", "NORMAL", 0.0, 0.0, 0.0},
		{"PRE_PUBERTAL", "OVERWEIGHT", 0.0, 0.0, 0.0},
		{"PRE_PUBERTAL", "OBESE", 0.0, 0.0, 0.0},

		{"ADOLESCENT_MATURING", "UNDERWEIGHT", 110.0, 12.0, 0.85},
		{"ADOLESCENT_MATURING", "NORMAL", 165.0, 18.0, 0.90},
		{"ADOLESCENT_MATURING", "OVERWEIGHT", 220.0, 24.0, 0.92},
		{"ADOLESCENT_MATURING", "OBESE", 285.0, 28.0, 0.95},

		{"YOUTHFUL_FIRM", "UNDERWEIGHT", 240.0, 16.0, 1.00},
		{"YOUTHFUL_FIRM", "NORMAL", 385.0, 25.0, 1.00},
		{"YOUTHFUL_FIRM", "OVERWEIGHT", 535.0, 32.0, 1.02},
		{"YOUTHFUL_FIRM", "OBESE", 710.0, 38.0, 1.05},

		{"MATURE_BALANCED", "UNDERWEIGHT", 250.0, 18.0, 1.00},
		{"MATURE_BALANCED", "NORMAL", 415.0, 28.0, 1.02},
		{"MATURE_BALANCED", "OVERWEIGHT", 585.0, 35.0, 1.05},
		{"MATURE_BALANCED", "OBESE", 775.0, 42.0, 1.08},

		{"PERIMENOPAUSAL_INVOLUTING", "UNDERWEIGHT", 230.0, 16.0, 0.93},
		{"PERIMENOPAUSAL_INVOLUTING", "NORMAL", 395.0, 27.0, 0.95},
		{"PERIMENOPAUSAL_INVOLUTING", "OVERWEIGHT", 575.0, 35.0, 0.98},
		{"PERIMENOPAUSAL_INVOLUTING", "OBESE", 790.0, 44.0, 1.02},

		{"POSTMENOPAUSAL_ATROPHIC", "UNDERWEIGHT", 195.0, 15.0, 0.84},
		{"POSTMENOPAUSAL_ATROPHIC", "NORMAL", 355.0, 26.0, 0.88},
		{"POSTMENOPAUSAL_ATROPHIC", "OVERWEIGHT", 545.0, 36.0, 0.94},
		{"POSTMENOPAUSAL_ATROPHIC", "OBESE", 765.0, 46.0, 1.00},
	}
	for _, vc := range volCurves {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO mammary_volume_curves (age_stage, bmi_band, base_volume_ml, adiposity_slope, involution_factor) VALUES (?, ?, ?, ?, ?);`,
			vc.stage, vc.bmi, vc.vol, vc.slope, vc.inv,
		); err != nil {
			return fmt.Errorf("insert mammary_volume_curves (%s,%s): %w", vc.stage, vc.bmi, err)
		}
	}

	frameOffsets := []struct {
		frame string
		scale float64
	}{
		{"PETITE", 0.90},
		{"STANDARD", 1.00},
		{"BROAD", 1.10},
	}
	baseBands := []struct {
		band  string
		idx   int
		minML float64
		maxML float64
		label string
	}{
		{"PRE_PUBERTAL", 0, 0.0, 0.0, "Pre-pubertal (0 mL)"},
		{"DEVELOPING", 1, 20.0, 179.9, "Developing adolescent maturation"},
		{"VERY_SMALL", 2, 20.0, 179.9, "Very Small (Clinical Band AA)"},
		{"SMALL", 3, 180.0, 299.9, "Small (Clinical Band A)"},
		{"SMALL_MEDIUM", 4, 300.0, 449.9, "Small-Medium (Clinical Band B)"},
		{"MEDIUM", 5, 450.0, 649.9, "Medium (Clinical Band C)"},
		{"MEDIUM_LARGE", 6, 650.0, 899.9, "Medium-Large (Clinical Band D)"},
		{"LARGE", 7, 900.0, 1199.9, "Large (Clinical Band DD/E)"},
		{"VERY_LARGE", 8, 1200.0, 2600.0, "Very Large (Clinical Band F/G+)"},
	}
	for _, f := range frameOffsets {
		for _, b := range baseBands {
			minV := b.minML
			maxV := b.maxML
			if b.idx >= 2 {
				if b.idx > 2 {
					minV = math.Round(minV*f.scale*10.0) / 10.0
				}
				if b.idx < 8 {
					maxV = math.Round(maxV*f.scale*10.0) / 10.0
				}
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO mammary_size_band_thresholds (chest_frame_band, size_band, band_index, min_volume_ml, max_volume_ml, clinical_label) VALUES (?, ?, ?, ?, ?, ?);`,
				f.frame, b.band, b.idx, minV, maxV, b.label,
			); err != nil {
				return fmt.Errorf("insert mammary_size_band_thresholds (%s,%s): %w", f.frame, b.band, err)
			}
		}
	}

	firmAgeBands := []struct {
		age         int
		nullipFirm  float64
		visualBase  float64
		swingWeight float64
	}{
		{0, 0.0, 0.00, 0.00},
		{10, 82.0, 0.00, 0.15},
		{18, 92.0, 1.00, 0.25},
		{25, 86.0, 0.96, 0.28},
		{30, 77.0, 0.90, 0.30},
		{35, 69.0, 0.84, 0.32},
		{40, 61.0, 0.77, 0.34},
		{45, 52.0, 0.70, 0.35},
		{50, 44.0, 0.62, 0.36},
		{55, 36.0, 0.55, 0.38},
		{60, 29.0, 0.48, 0.40},
		{70, 22.0, 0.41, 0.42},
		{80, 16.0, 0.35, 0.42},
	}
	parityDeltas := []struct {
		band  string
		delta float64
	}{
		{"NULLIPAROUS", 0.0},
		{"PARITY_1", -4.5},
		{"PARITY_2_3", -8.5},
		{"PARITY_4_PLUS", -12.5},
	}
	for _, a := range firmAgeBands {
		for _, p := range parityDeltas {
			firm := a.nullipFirm
			if a.age > 0 {
				firm = math.Max(12.0, math.Min(98.0, a.nullipFirm+p.delta))
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO mammary_firmness_curves (age_band_start_yr, parity_band, base_firmness, weight_swing_penalty, age_visual_baseline) VALUES (?, ?, ?, ?, ?);`,
				a.age, p.band, firm, a.swingWeight, a.visualBase,
			); err != nil {
				return fmt.Errorf("insert mammary_firmness_curves (%d,%s): %w", a.age, p.band, err)
			}
		}
	}

	gestationPhases := []struct {
		phase  string
		dMin   float64
		dMax   float64
		aMin   int
		aBase  int
		aMax   int
		cMin   float64
		cMax   float64
		reveal int
	}{
		{"NON_PREGNANT_FOLLICULAR", 0.00, 0.00, 0, 4, 9, 0.98, 1.00, 0},
		{"NON_PREGNANT_LATE_LUTEAL", 0.03, 0.07, 5, 18, 45, 0.80, 1.00, 0},
		{"TRIMESTER_1", 0.12, 0.25, 35, 55, 78, 0.62, 0.86, 0},
		{"TRIMESTER_2", 0.25, 0.45, 8, 20, 32, 0.88, 0.99, 1},
		{"TRIMESTER_3", 0.35, 0.65, 25, 42, 62, 0.72, 0.90, 1},
		{"POSTPARTUM_ENGORGEMENT", 0.45, 0.75, 70, 82, 95, 0.35, 0.58, 1},
		{"POST_LOSS_EARLY", 0.00, 0.12, 10, 22, 35, 0.75, 0.95, 1},
		{"POST_LOSS_LATE", 0.10, 0.25, 20, 34, 50, 0.62, 0.85, 1},
		{"POST_LOSS_STILLBIRTH", 0.25, 0.45, 45, 60, 75, 0.50, 0.72, 1},
	}
	for _, g := range gestationPhases {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO gestational_mammogenesis_curves (gestation_phase, volume_delta_pct_min, volume_delta_pct_max, ache_score_min, ache_score_base, ache_score_max, comfort_factor_min, comfort_factor_max, fog_reveal_pregnancy) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);`,
			g.phase, g.dMin, g.dMax, g.aMin, g.aBase, g.aMax, g.cMin, g.cMax, g.reveal,
		); err != nil {
			return fmt.Errorf("insert gestational_mammogenesis_curves %q: %w", g.phase, err)
		}
	}

	mastalgia := []struct {
		minS int
		maxS int
		sev  string
		cLow float64
		cHi  float64
	}{
		{0, 9, "NONE", 0.98, 1.00},
		{10, 34, "MILD", 0.84, 0.97},
		{35, 59, "MODERATE", 0.68, 0.83},
		{60, 79, "SEVERE", 0.50, 0.67},
		{80, 100, "ACUTE_ENGORGEMENT", 0.35, 0.49},
	}
	for _, m := range mastalgia {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO mastalgia_comfort_curve (ache_score_min, ache_score_max, severity_code, comfort_factor_low, comfort_factor_high) VALUES (?, ?, ?, ?, ?);`,
			m.minS, m.maxS, m.sev, m.cLow, m.cHi,
		); err != nil {
			return fmt.Errorf("insert mastalgia_comfort_curve %q: %w", m.sev, err)
		}
	}

	priors := []struct {
		band   string
		idx    int
		weight float64
		tol    float64
		sal    float64
	}{
		{"VERY_SMALL", 2, 0.06, 1.75, 0.55},
		{"SMALL", 3, 0.12, 1.80, 0.58},
		{"SMALL_MEDIUM", 4, 0.21, 1.85, 0.60},
		{"MEDIUM", 5, 0.29, 1.90, 0.62},
		{"MEDIUM_LARGE", 6, 0.19, 1.80, 0.64},
		{"LARGE", 7, 0.08, 1.65, 0.66},
		{"VERY_LARGE", 8, 0.05, 1.50, 0.68},
	}
	for _, p := range priors {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO male_visual_preference_priors (preferred_band, band_index, population_weight, default_tolerance, default_salience) VALUES (?, ?, ?, ?, ?);`,
			p.band, p.idx, p.weight, p.tol, p.sal,
		); err != nil {
			return fmt.Errorf("insert male_visual_preference_priors %q: %w", p.band, err)
		}
	}

	maleReact := []struct {
		start int
		end   int
		react float64
		bond  float64
		adapt float64
	}{
		// Child-safety lock under 18 years: zero attraction modeling.
		{0, 17, 0.00, 0.00, 0.00},
		{18, 24, 1.22, 0.20, 0.15},
		{25, 29, 1.16, 0.25, 0.22},
		{30, 39, 1.04, 0.38, 0.35},
		{40, 44, 0.96, 0.45, 0.45},
		{45, 54, 0.88, 0.55, 0.60},
		{55, 59, 0.82, 0.62, 0.70},
		{60, 69, 0.75, 0.70, 0.82},
		{70, 120, 0.66, 0.78, 0.92},
	}
	for _, mr := range maleReact {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO male_age_visual_reactivity_curves (male_age_band_start_yr, male_age_band_end_yr, reactivity_multiplier, bond_buffer_weight, own_cohort_adaptation) VALUES (?, ?, ?, ?, ?);`,
			mr.start, mr.end, mr.react, mr.bond, mr.adapt,
		); err != nil {
			return fmt.Errorf("insert male_age_visual_reactivity_curves %d: %w", mr.start, err)
		}
	}

	// Calibrated annual breast-neoplasm mortality baselines across age & care tiers.
	bcAgeBaselines := []struct {
		start   int
		end     int
		stdRate float64
	}{
		{0, 19, 0.000000},
		{20, 24, 0.000006},
		{25, 29, 0.000020},
		{30, 34, 0.000055},
		{35, 39, 0.000110},
		{40, 44, 0.000185},
		{45, 49, 0.000280},
		{50, 54, 0.000395},
		{55, 59, 0.000520},
		{60, 64, 0.000660},
		{65, 69, 0.000830},
		{70, 74, 0.001020},
		{75, 79, 0.001260},
		{80, 84, 0.001550},
		{85, 120, 0.001920},
	}
	tiers := []struct {
		name  string
		mult  float64
		fat   float64
		capFx float64
	}{
		{"HISTORICAL", 1.75, 1.45, 4.0},
		{"STANDARD", 1.00, 1.00, 3.0},
		{"ADVANCED", 0.62, 0.72, 2.5},
	}
	for _, a := range bcAgeBaselines {
		for _, t := range tiers {
			rate := a.stdRate * t.mult
			capVal := math.Max(0.0005, rate*t.capFx)
			if a.start == 0 {
				capVal = 0.0
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO breast_cancer_hazard_curves (age_band_start_yr, age_band_end_yr, care_tier, annual_hazard_rate, annual_hazard_cap, case_fatality_multiplier) VALUES (?, ?, ?, ?, ?, ?);`,
				a.start, a.end, t.name, rate, capVal, t.fat,
			); err != nil {
				return fmt.Errorf("insert breast_cancer_hazard_curves (%d,%s): %w", a.start, t.name, err)
			}
		}
	}

	ratios := []struct {
		factor  string
		stratum string
		hr      float64
	}{
		{"SIZE_BAND", "VERY_SMALL", 0.90},
		{"SIZE_BAND", "SMALL", 0.94},
		{"SIZE_BAND", "SMALL_MEDIUM", 0.97},
		{"SIZE_BAND", "MEDIUM", 1.00},
		{"SIZE_BAND", "MEDIUM_LARGE", 1.07},
		{"SIZE_BAND", "LARGE", 1.16},
		{"SIZE_BAND", "VERY_LARGE", 1.28},

		{"FIBROGLANDULAR_DENSITY", "LOW_Q1", 0.85},
		{"FIBROGLANDULAR_DENSITY", "MODERATE_Q2", 1.00},
		{"FIBROGLANDULAR_DENSITY", "DENSE_Q3", 1.32},
		{"FIBROGLANDULAR_DENSITY", "VERY_DENSE_Q4", 1.68},

		{"GENETIC_CARRIER", "NON_CARRIER", 1.00},
		{"GENETIC_CARRIER", "HETEROZYGOUS_MODERATE", 2.15},
		{"GENETIC_CARRIER", "BRCA_ANALOG_HIGH", 4.50},

		{"PARITY_FIRST_BIRTH", "NULLIPAROUS", 1.18},
		{"PARITY_FIRST_BIRTH", "FIRST_LT_25_MULTI", 0.76},
		{"PARITY_FIRST_BIRTH", "FIRST_25_29", 0.88},
		{"PARITY_FIRST_BIRTH", "FIRST_30_34", 1.00},
		{"PARITY_FIRST_BIRTH", "FIRST_GE_35", 1.16},

		{"MENOPAUSAL_BMI", "PREMENOPAUSAL_HIGH_BMI", 0.94},
		{"MENOPAUSAL_BMI", "POSTMENOPAUSAL_NORMAL", 1.00},
		{"MENOPAUSAL_BMI", "POSTMENOPAUSAL_OBESE", 1.35},
		{"MENOPAUSAL_BMI", "SPORTY_CONDITIONING", 0.82},

		{"PILL_EXPOSURE", "NEVER_OR_STOPPED_GE_10Y", 1.00},
		{"PILL_EXPOSURE", "CURRENT_OR_RECENT", 1.14},
		{"PILL_EXPOSURE", "STOPPED_5_9Y", 1.05},
	}
	for _, hr := range ratios {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO breast_cancer_hazard_ratios (risk_factor_code, stratum_code, hazard_ratio) VALUES (?, ?, ?);`,
			hr.factor, hr.stratum, hr.hr,
		); err != nil {
			return fmt.Errorf("insert breast_cancer_hazard_ratios (%s,%s): %w", hr.factor, hr.stratum, err)
		}
	}

	return nil
}

func (mammaryDatasetSpec) verifyDomainInvariants(ctx context.Context, db *sql.DB) error {
	var minCF, maxCF float64
	if err := db.QueryRowContext(ctx, `SELECT MIN(comfort_factor_low), MAX(comfort_factor_high) FROM mastalgia_comfort_curve;`).Scan(&minCF, &maxCF); err != nil {
		return fmt.Errorf("query mastalgia_comfort_curve bounds: %w", err)
	}
	if minCF < 0.35-1e-9 || maxCF > 1.00+1e-9 || math.Abs(minCF-0.35) > 1e-9 || math.Abs(maxCF-1.00) > 1e-9 {
		return fmt.Errorf("unexpected comfort_factor bounds [%v, %v], want [0.35, 1.00]: %w", minCF, maxCF, ErrVerificationFailed)
	}

	var prePubVol float64
	if err := db.QueryRowContext(ctx, `SELECT MAX(base_volume_ml) FROM mammary_volume_curves WHERE age_stage = 'PRE_PUBERTAL';`).Scan(&prePubVol); err != nil {
		return fmt.Errorf("query PRE_PUBERTAL volume: %w", err)
	}
	if prePubVol != 0.0 {
		return fmt.Errorf("child-safety violation: PRE_PUBERTAL volume=%v, want 0: %w", prePubVol, ErrVerificationFailed)
	}

	var underageReact float64
	if err := db.QueryRowContext(ctx, `SELECT MAX(reactivity_multiplier) FROM male_age_visual_reactivity_curves WHERE male_age_band_end_yr < 18;`).Scan(&underageReact); err != nil {
		return fmt.Errorf("query under-18 male visual reactivity: %w", err)
	}
	if underageReact != 0.0 {
		return fmt.Errorf("child-safety violation: under-18 male reactivity=%v, want 0: %w", underageReact, ErrVerificationFailed)
	}

	var priorSum float64
	if err := db.QueryRowContext(ctx, `SELECT SUM(population_weight) FROM male_visual_preference_priors;`).Scan(&priorSum); err != nil {
		return fmt.Errorf("query male_visual_preference_priors sum: %w", err)
	}
	if math.Abs(priorSum-1.0) > 1e-9 {
		return fmt.Errorf("male_visual_preference_priors weights sum to %v, want 1.0: %w", priorSum, ErrVerificationFailed)
	}

	var cancerMinorHazard float64
	if err := db.QueryRowContext(ctx, `SELECT MAX(annual_hazard_rate) FROM breast_cancer_hazard_curves WHERE age_band_end_yr < 20;`).Scan(&cancerMinorHazard); err != nil {
		return fmt.Errorf("query under-20 breast cancer hazard: %w", err)
	}
	if cancerMinorHazard != 0.0 {
		return fmt.Errorf("unexpected under-20 breast cancer baseline hazard=%v: %w", cancerMinorHazard, ErrVerificationFailed)
	}

	return nil
}
