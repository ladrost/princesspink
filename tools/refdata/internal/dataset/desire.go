// SPDX-License-Identifier: BSD-3-Clause

package dataset

import (
	"context"
	"database/sql"
	"fmt"
	"math"
)

type desireDatasetSpec struct{}

func (desireDatasetSpec) datasetKey() string { return DesireDatasetKey }
func (desireDatasetSpec) fileName() string   { return DesireFileName }
func (desireDatasetSpec) semanticVersion() string {
	return "1.0.0"
}
func (desireDatasetSpec) schemaVersion() string { return "1" }

func (desireDatasetSpec) scientificSources() string {
	return "Bancroft J, Janssen E (2000) Neurosci Biobehav Rev 24(5):571-579 DOI:10.1016/s0149-7634(00)00024-5 PMID:10880822; " +
		"Basson R (2000) Journal of Sex & Marital Therapy 26(1):51-65 DOI:10.1080/009262300278641 PMID:10693116; " +
		"Travison TG et al. (2007) J Clin Endocrinol Metab 92(1):196-202 DOI:10.1210/jc.2006-1375 PMID:17062768; " +
		"Lindau ST et al. (2007) N Engl J Med 357(8):762-774 DOI:10.1056/NEJMoa067423 PMID:17715410; " +
		"Roney JR, Simmons ZL (2013) Horm Behav 63(4):636-645 DOI:10.1016/j.yhbeh.2013.02.013 PMID:23601091; " +
		"Leproult R, Van Cauter E (2011) JAMA 305(21):2173-2174 DOI:10.1001/jama.2011.710 PMID:21632481"
}

func (desireDatasetSpec) createAndPopulate(ctx context.Context, tx *sql.Tx) error {
	ddl := []string{
		`CREATE TABLE desire_bounds_config (
			config_key    TEXT PRIMARY KEY,
			numeric_value REAL NOT NULL,
			unit          TEXT NOT NULL,
			description   TEXT NOT NULL
		) STRICT;`,
		`CREATE TABLE base_dp_curves (
			gender           TEXT NOT NULL CHECK (gender IN ('FEMALE', 'MALE')),
			age_band_start_yr INTEGER NOT NULL CHECK (age_band_start_yr >= 0),
			age_band_end_yr  INTEGER NOT NULL CHECK (age_band_end_yr >= age_band_start_yr),
			base_dp_max      REAL NOT NULL CHECK (base_dp_max >= 0.0 AND base_dp_max <= 60.0),
			circadian_amp    REAL NOT NULL CHECK (circadian_amp >= 0.0 AND circadian_amp <= 0.25),
			PRIMARY KEY (gender, age_band_start_yr)
		) STRICT;`,
		`CREATE TABLE base_recovery_curves (
			gender              TEXT NOT NULL CHECK (gender IN ('FEMALE', 'MALE')),
			age_band_start_yr   INTEGER NOT NULL CHECK (age_band_start_yr >= 0),
			age_band_end_yr     INTEGER NOT NULL CHECK (age_band_end_yr >= age_band_start_yr),
			dp_per_sim_hour     REAL NOT NULL CHECK (dp_per_sim_hour >= 0.0),
			base_refractory_min INTEGER NOT NULL CHECK (base_refractory_min >= 0),
			PRIMARY KEY (gender, age_band_start_yr)
		) STRICT;`,
		`CREATE TABLE encounter_dp_costs (
			gender                   TEXT NOT NULL CHECK (gender IN ('FEMALE', 'MALE')),
			encounter_outcome_code   TEXT NOT NULL,
			dp_cost_min              INTEGER NOT NULL CHECK (dp_cost_min >= 0),
			dp_cost_default          INTEGER NOT NULL CHECK (dp_cost_default >= dp_cost_min),
			dp_cost_max              INTEGER NOT NULL CHECK (dp_cost_max >= dp_cost_default),
			post_orgasm_pause_min    INTEGER NOT NULL CHECK (post_orgasm_pause_min >= 0),
			triggers_male_refractory INTEGER NOT NULL CHECK (triggers_male_refractory IN (0, 1)),
			PRIMARY KEY (gender, encounter_outcome_code)
		) STRICT;`,
		`CREATE TABLE biological_recovery_modifiers (
			factor_domain            TEXT NOT NULL,
			condition_code           TEXT NOT NULL,
			gender                   TEXT NOT NULL CHECK (gender IN ('ALL', 'FEMALE', 'MALE')),
			dp_max_multiplier        REAL NOT NULL CHECK (dp_max_multiplier >= 0.0 AND dp_max_multiplier <= 3.00),
			recovery_rate_multiplier REAL NOT NULL CHECK (recovery_rate_multiplier >= 0.0 AND recovery_rate_multiplier <= 3.00),
			fog_visible              INTEGER NOT NULL CHECK (fog_visible IN (0, 1)),
			fog_label                TEXT NOT NULL,
			PRIMARY KEY (factor_domain, condition_code, gender)
		) STRICT;`,
		`CREATE TABLE diurnal_circadian_curves (
			gender                    TEXT NOT NULL CHECK (gender IN ('FEMALE', 'MALE')),
			hour_utc_start            INTEGER NOT NULL CHECK (hour_utc_start BETWEEN 0 AND 23),
			hour_utc_end              INTEGER NOT NULL CHECK (hour_utc_end BETWEEN 1 AND 24 AND hour_utc_end > hour_utc_start),
			rate_multiplier           REAL NOT NULL CHECK (rate_multiplier > 0.0 AND rate_multiplier <= 3.00),
			is_nocturnal_sleep_window INTEGER NOT NULL CHECK (is_nocturnal_sleep_window IN (0, 1)),
			PRIMARY KEY (gender, hour_utc_start)
		) STRICT;`,
	}
	for _, stmt := range ddl {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("create desire table: %w", err)
		}
	}

	bounds := []struct {
		key  string
		val  float64
		unit string
		desc string
	}{
		{"adult_age_floor_years", 18.0, "years", "Strict child-safety adult threshold (0/0 DP below 18; ADR-0020)"},
		{"dp_min_adult", 6.0, "DP", "Minimum adult Desire Points ceiling after physiological clamping (ADR-0020)"},
		{"dp_max_cap", 60.0, "DP", "Maximum adult Desire Points ceiling after physiological clamping (ADR-0020)"},
		{"min_multiplier", 0.05, "ratio", "Lower physiological saturation bound for combined DP/recovery modifiers (ADR-0020)"},
		{"max_multiplier", 3.00, "ratio", "Upper physiological saturation bound for combined DP/recovery modifiers (ADR-0020)"},
		{"peak_desire_pct_min", 0.85, "fraction", "Minimum DP_current/DP_max fraction for PEAK_DESIRE band"},
		{"high_desire_pct_min", 0.60, "fraction", "Minimum DP_current/DP_max fraction for HIGH_DESIRE band"},
		{"receptive_pct_min", 0.25, "fraction", "Minimum DP_current/DP_max fraction for RECEPTIVE band"},
		{"low_desire_pct_min", 0.01, "fraction", "Minimum positive residual DP_current/DP_max fraction for LOW_DESIRE band"},
		{"viagra_refractory_tail_min_mult", 0.80, "ratio", "Lower refractory duration multiplier under PDE5 inhibitor (never 0; ADR-0020)"},
		{"viagra_refractory_tail_max_mult", 0.90, "ratio", "Upper refractory duration multiplier under PDE5 inhibitor (ADR-0020)"},
		{"standalone_partner_bond_baseline", 1.00, "ratio", "Baseline partner bond multiplier for PLAYER_STANDALONE simulations"},
		{"partner_visual_min_mult", 0.85, "ratio", "Lower bound for adult partner visual affinity modifier on DP willingness"},
		{"partner_visual_max_mult", 1.18, "ratio", "Upper bound for adult partner visual affinity modifier on DP willingness"},
	}
	for _, b := range bounds {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO desire_bounds_config (config_key, numeric_value, unit, description) VALUES (?, ?, ?, ?);`,
			b.key, b.val, b.unit, b.desc,
		); err != nil {
			return fmt.Errorf("insert desire_bounds_config %q: %w", b.key, err)
		}
	}

	baseDP := []struct {
		gender string
		start  int
		end    int
		maxDP  float64
		amp    float64
	}{
		// Child-safety lock under 18 years: strictly 0 DP.
		{"FEMALE", 0, 17, 0.0, 0.0},
		{"FEMALE", 18, 24, 34.0, 0.05},
		{"FEMALE", 25, 29, 36.0, 0.05},
		{"FEMALE", 30, 34, 36.0, 0.05},
		{"FEMALE", 35, 39, 32.0, 0.04},
		{"FEMALE", 40, 44, 28.0, 0.04},
		{"FEMALE", 45, 49, 24.0, 0.03},
		{"FEMALE", 50, 54, 20.0, 0.03},
		{"FEMALE", 55, 59, 18.0, 0.02},
		{"FEMALE", 60, 69, 16.0, 0.02},
		{"FEMALE", 70, 79, 14.0, 0.02},
		{"FEMALE", 80, 120, 12.0, 0.01},

		{"MALE", 0, 17, 0.0, 0.0},
		{"MALE", 18, 24, 42.0, 0.12},
		{"MALE", 25, 29, 38.0, 0.11},
		{"MALE", 30, 34, 34.0, 0.10},
		{"MALE", 35, 39, 31.0, 0.09},
		{"MALE", 40, 44, 27.0, 0.08},
		{"MALE", 45, 49, 24.0, 0.07},
		{"MALE", 50, 54, 21.0, 0.06},
		{"MALE", 55, 59, 19.0, 0.05},
		{"MALE", 60, 69, 16.0, 0.04},
		{"MALE", 70, 79, 14.0, 0.03},
		{"MALE", 80, 120, 12.0, 0.02},
	}
	for _, r := range baseDP {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO base_dp_curves (gender, age_band_start_yr, age_band_end_yr, base_dp_max, circadian_amp) VALUES (?, ?, ?, ?, ?);`,
			r.gender, r.start, r.end, r.maxDP, r.amp,
		); err != nil {
			return fmt.Errorf("insert base_dp_curves (%s,%d): %w", r.gender, r.start, err)
		}
	}

	recovery := []struct {
		gender string
		start  int
		end    int
		rate   float64
		refrac int
	}{
		{"FEMALE", 0, 17, 0.0, 0},
		{"FEMALE", 18, 24, 3.20, 15},
		{"FEMALE", 25, 29, 3.00, 15},
		{"FEMALE", 30, 34, 2.75, 15},
		{"FEMALE", 35, 39, 2.15, 15},
		{"FEMALE", 40, 44, 1.45, 20},
		{"FEMALE", 45, 49, 1.05, 20},
		{"FEMALE", 50, 54, 0.80, 25},
		{"FEMALE", 55, 59, 0.65, 25},
		{"FEMALE", 60, 69, 0.48, 30},
		{"FEMALE", 70, 79, 0.35, 35},
		{"FEMALE", 80, 120, 0.25, 35},

		{"MALE", 0, 17, 0.0, 0},
		{"MALE", 18, 24, 5.40, 18},
		{"MALE", 25, 29, 3.80, 30},
		{"MALE", 30, 34, 2.75, 42},
		{"MALE", 35, 39, 2.25, 55},
		{"MALE", 40, 44, 1.50, 95},
		{"MALE", 45, 49, 1.10, 165},
		{"MALE", 50, 54, 0.88, 240},
		{"MALE", 55, 59, 0.70, 330},
		{"MALE", 60, 69, 0.45, 540},
		{"MALE", 70, 79, 0.28, 840},
		{"MALE", 80, 120, 0.18, 1200},
	}
	for _, r := range recovery {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO base_recovery_curves (gender, age_band_start_yr, age_band_end_yr, dp_per_sim_hour, base_refractory_min) VALUES (?, ?, ?, ?, ?);`,
			r.gender, r.start, r.end, r.rate, r.refrac,
		); err != nil {
			return fmt.Errorf("insert base_recovery_curves (%s,%d): %w", r.gender, r.start, err)
		}
	}

	costs := []struct {
		gender    string
		code      string
		minC      int
		defC      int
		maxC      int
		pauseMin  int
		refractor int
	}{
		{"MALE", "STANDARD_INTERCOURSE", 18, 22, 26, 0, 1},
		{"MALE", "ACCIDENTAL_PREMATURE_EJACULATION", 16, 20, 24, 0, 1},
		{"MALE", "IMPEDED_ATTEMPT", 2, 3, 5, 0, 0},

		{"FEMALE", "STANDARD_INTERCOURSE", 10, 14, 18, 10, 0},
		{"FEMALE", "ACCIDENTAL_PREMATURE_EJACULATION", 0, 2, 4, 0, 0},
		{"FEMALE", "FEMALE_ORGASM_VAGINAL", 14, 18, 22, 30, 0},
		{"FEMALE", "FEMALE_ORGASM_CLITORAL", 8, 11, 14, 10, 0},
		{"FEMALE", "IMPEDED_ATTEMPT", 2, 4, 6, 0, 0},
	}
	for _, c := range costs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO encounter_dp_costs (gender, encounter_outcome_code, dp_cost_min, dp_cost_default, dp_cost_max, post_orgasm_pause_min, triggers_male_refractory) VALUES (?, ?, ?, ?, ?, ?, ?);`,
			c.gender, c.code, c.minC, c.defC, c.maxC, c.pauseMin, c.refractor,
		); err != nil {
			return fmt.Errorf("insert encounter_dp_costs (%s,%s): %w", c.gender, c.code, err)
		}
	}

	modifiers := []struct {
		domain     string
		cond       string
		gender     string
		dpMult     float64
		recMult    float64
		fogVisible int
		fogLabel   string
	}{
		{"OVARIAN_CYCLE", "PRE_MENARCHE", "FEMALE", 0.0, 0.0, 1, "Pre-pubertal baseline"},
		{"OVARIAN_CYCLE", "MENSTRUAL", "FEMALE", 0.95, 0.88, 1, "Menstrual cycle baseline"},
		{"OVARIAN_CYCLE", "FOLLICULAR", "FEMALE", 1.00, 1.08, 1, "Follicular recovery baseline"},
		{"OVARIAN_CYCLE", "OVULATION", "FEMALE", 1.20, 1.38, 0, "Cycle readiness fluctuation"},
		{"OVARIAN_CYCLE", "LUTEAL", "FEMALE", 0.92, 0.78, 1, "Luteal recovery shift"},
		{"OVARIAN_CYCLE", "PERIMENOPAUSAL", "FEMALE", 0.85, 0.75, 1, "Perimenopausal hormonal transition"},
		{"OVARIAN_CYCLE", "CLIMACTERIC", "FEMALE", 0.72, 0.65, 1, "Post-climacteric baseline"},

		{"GESTATION_POSTPARTUM", "TRIMESTER_1", "FEMALE", 0.72, 0.65, 0, "Early endocrine fatigue"},
		{"GESTATION_POSTPARTUM", "TRIMESTER_2", "FEMALE", 0.95, 0.95, 1, "Mid-gestation equilibrium"},
		{"GESTATION_POSTPARTUM", "TRIMESTER_3", "FEMALE", 0.65, 0.55, 1, "Late-gestation physical load"},
		{"GESTATION_POSTPARTUM", "POSTPARTUM_EARLY", "FEMALE", 0.55, 0.15, 1, "Early postpartum recovery"},
		{"GESTATION_POSTPARTUM", "POSTPARTUM_LATE", "FEMALE", 0.82, 0.60, 1, "Postpartum physiological recovery"},
		{"GESTATION_POSTPARTUM", "POST_LOSS_PRE_IMPLANTATION", "FEMALE", 0.95, 0.85, 0, "Transient cycle shift"},
		{"GESTATION_POSTPARTUM", "POST_LOSS_EARLY_MISCARRIAGE", "FEMALE", 0.80, 0.55, 1, "Post-loss endocrine recovery"},
		{"GESTATION_POSTPARTUM", "POST_LOSS_LATE_MISCARRIAGE", "FEMALE", 0.70, 0.38, 1, "Post-loss physiological recovery"},
		{"GESTATION_POSTPARTUM", "POST_LOSS_STILLBIRTH", "FEMALE", 0.58, 0.22, 1, "Extended post-loss recovery"},

		{"SLEEP_QUALITY", "SLEEP_OPTIMAL", "ALL", 1.00, 1.20, 1, "Restorative sleep recovery"},
		{"SLEEP_QUALITY", "SLEEP_GOOD", "ALL", 1.00, 1.00, 1, "Healthy sleep baseline"},
		{"SLEEP_QUALITY", "SLEEP_FAIR", "ALL", 1.00, 0.75, 1, "Fragmented sleep drag"},
		{"SLEEP_QUALITY", "SLEEP_POOR", "ALL", 1.00, 0.45, 1, "Sleep deprivation fatigue"},

		{"STRESS_LEVEL", "STRESS_LOW", "ALL", 1.00, 1.15, 1, "Low allostatic strain"},
		{"STRESS_LEVEL", "STRESS_MODERATE", "ALL", 1.00, 1.00, 1, "Everyday stress baseline"},
		{"STRESS_LEVEL", "STRESS_ELEVATED", "ALL", 1.00, 0.70, 1, "Elevated stress suppression"},
		{"STRESS_LEVEL", "STRESS_HIGH", "ALL", 1.00, 0.40, 1, "Acute HPA-axis stress inhibition"},

		{"HEART_HEALTH", "HEALTHY_SPORTY", "ALL", 1.12, 1.15, 1, "Athletic cardiovascular reserve"},
		{"HEART_HEALTH", "HEALTHY_NORMAL", "ALL", 1.00, 1.00, 1, "Normal cardiovascular health"},
		{"HEART_HEALTH", "HEALTHY_NOT_SPORTY", "ALL", 0.94, 0.92, 1, "Sedentary cardiovascular baseline"},
		{"HEART_HEALTH", "ILL", "ALL", 0.72, 0.55, 1, "Cardiovascular health limitation"},

		{"METABOLIC_HEALTH", "OPTIMAL", "ALL", 1.06, 1.08, 1, "Optimal metabolic energy balance"},
		{"METABOLIC_HEALTH", "NORMAL", "ALL", 1.00, 1.00, 1, "Normal metabolic baseline"},
		{"METABOLIC_HEALTH", "BORDERLINE", "ALL", 0.90, 0.84, 1, "Mild metabolic strain"},
		{"METABOLIC_HEALTH", "IMPAIRED", "ALL", 0.76, 0.62, 1, "Impaired metabolic efficiency"},

		{"IMMUNE_HEALTH", "ROBUST", "ALL", 1.04, 1.05, 1, "Strong host resilience"},
		{"IMMUNE_HEALTH", "NORMAL", "ALL", 1.00, 1.00, 1, "Normal immune baseline"},
		{"IMMUNE_HEALTH", "BELOW_AVERAGE", "ALL", 0.92, 0.85, 1, "Mild immune fatigue"},
		{"IMMUNE_HEALTH", "COMPROMISED", "ALL", 0.68, 0.40, 1, "Acute sickness behavior suppression"},

		{"RESPIRATORY_HEALTH", "ATHLETIC", "ALL", 1.05, 1.08, 1, "High cardiopulmonary conditioning"},
		{"RESPIRATORY_HEALTH", "NORMAL", "ALL", 1.00, 1.00, 1, "Normal respiratory baseline"},
		{"RESPIRATORY_HEALTH", "BELOW_AVERAGE", "ALL", 0.94, 0.90, 1, "Below-average aerobic conditioning"},
		{"RESPIRATORY_HEALTH", "IMPAIRED", "ALL", 0.78, 0.65, 1, "Cardiopulmonary exertion limit"},

		{"PARTNER_BOND", "UNBONDED", "ALL", 1.00, 1.00, 1, "Unbonded encounter baseline"},
		{"PARTNER_BOND", "ACQUAINTANCE", "FEMALE", 0.96, 0.94, 1, "Low interpersonal familiarity"},
		{"PARTNER_BOND", "ACQUAINTANCE", "MALE", 1.00, 0.98, 1, "Initial social acquaintance"},
		{"PARTNER_BOND", "PARTNER", "FEMALE", 1.08, 1.12, 1, "Committed partner synchrony"},
		{"PARTNER_BOND", "PARTNER", "MALE", 1.05, 1.08, 1, "Committed partner synchrony"},
		{"PARTNER_BOND", "SPOUSE", "FEMALE", 1.14, 1.20, 1, "Strong marital responsiveness"},
		{"PARTNER_BOND", "SPOUSE", "MALE", 1.08, 1.12, 1, "Strong marital synchrony"},
		{"PARTNER_BOND", "CO_PARENT", "FEMALE", 1.04, 1.05, 1, "Shared co-parent bond"},
		{"PARTNER_BOND", "CO_PARENT", "MALE", 1.03, 1.04, 1, "Shared co-parent bond"},

		{"PHARMACOLOGY", "CONTRACEPTION_PILL_ACTIVE", "FEMALE", 0.90, 0.88, 1, "Hormonal contraception baseline"},
		{"PHARMACOLOGY", "VIAGRA_ACTIVE", "MALE", 1.00, 1.00, 1, "Peripheral PDE5 vascular aid (no DP inflation)"},

		{"CLINICAL_COMFORT", "VAGINISMUS_ACTIVE", "FEMALE", 0.82, 0.72, 1, "Pelvic-floor anticipatory discomfort"},

		{"CUMULATIVE_FATIGUE", "SAME_DAY_0", "ALL", 1.00, 1.00, 1, "Rested baseline"},
		{"CUMULATIVE_FATIGUE", "SAME_DAY_1", "ALL", 1.00, 0.88, 1, "Post-encounter fatigue taper"},
		{"CUMULATIVE_FATIGUE", "SAME_DAY_2_PLUS", "ALL", 1.00, 0.68, 1, "Multi-encounter cumulative fatigue"},
	}
	for _, m := range modifiers {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO biological_recovery_modifiers (factor_domain, condition_code, gender, dp_max_multiplier, recovery_rate_multiplier, fog_visible, fog_label) VALUES (?, ?, ?, ?, ?, ?, ?);`,
			m.domain, m.cond, m.gender, m.dpMult, m.recMult, m.fogVisible, m.fogLabel,
		); err != nil {
			return fmt.Errorf("insert biological_recovery_modifiers (%s,%s,%s): %w", m.domain, m.cond, m.gender, err)
		}
	}

	circadian := []struct {
		gender string
		start  int
		end    int
		mult   float64
		sleep  int
	}{
		{"MALE", 0, 6, 0.72, 1},
		{"MALE", 6, 10, 1.12, 0},
		{"MALE", 10, 18, 1.00, 0},
		{"MALE", 18, 22, 0.96, 0},
		{"MALE", 22, 24, 0.75, 1},

		{"FEMALE", 0, 6, 0.75, 1},
		{"FEMALE", 6, 10, 1.02, 0},
		{"FEMALE", 10, 18, 1.00, 0},
		{"FEMALE", 18, 22, 1.04, 0},
		{"FEMALE", 22, 24, 0.78, 1},
	}
	for _, c := range circadian {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO diurnal_circadian_curves (gender, hour_utc_start, hour_utc_end, rate_multiplier, is_nocturnal_sleep_window) VALUES (?, ?, ?, ?, ?);`,
			c.gender, c.start, c.end, c.mult, c.sleep,
		); err != nil {
			return fmt.Errorf("insert diurnal_circadian_curves (%s,%d): %w", c.gender, c.start, err)
		}
	}

	return nil
}

func (desireDatasetSpec) verifyDomainInvariants(ctx context.Context, db *sql.DB) error {
	var minMult, maxMult float64
	if err := db.QueryRowContext(ctx, `SELECT numeric_value FROM desire_bounds_config WHERE config_key = 'min_multiplier';`).Scan(&minMult); err != nil {
		return fmt.Errorf("query min_multiplier: %w", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT numeric_value FROM desire_bounds_config WHERE config_key = 'max_multiplier';`).Scan(&maxMult); err != nil {
		return fmt.Errorf("query max_multiplier: %w", err)
	}
	if math.Abs(minMult-0.05) > 1e-9 || math.Abs(maxMult-3.00) > 1e-9 {
		return fmt.Errorf("unexpected desire bounds multipliers (min=%v, max=%v): %w", minMult, maxMult, ErrVerificationFailed)
	}

	var underageDP float64
	if err := db.QueryRowContext(ctx, `SELECT MAX(base_dp_max) FROM base_dp_curves WHERE age_band_end_yr < 18;`).Scan(&underageDP); err != nil {
		return fmt.Errorf("query underage base_dp_max: %w", err)
	}
	if underageDP != 0.0 {
		return fmt.Errorf("child-safety violation: under-18 base_dp_max=%v, want 0: %w", underageDP, ErrVerificationFailed)
	}

	var outOfRangeCount int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM biological_recovery_modifiers
		WHERE condition_code <> 'PRE_MENARCHE'
		  AND (
			dp_max_multiplier < (SELECT numeric_value FROM desire_bounds_config WHERE config_key = 'min_multiplier')
			OR dp_max_multiplier > (SELECT numeric_value FROM desire_bounds_config WHERE config_key = 'max_multiplier')
			OR recovery_rate_multiplier < (SELECT numeric_value FROM desire_bounds_config WHERE config_key = 'min_multiplier')
			OR recovery_rate_multiplier > (SELECT numeric_value FROM desire_bounds_config WHERE config_key = 'max_multiplier')
		  );
	`).Scan(&outOfRangeCount); err != nil {
		return fmt.Errorf("verify biological_recovery_modifiers bounds: %w", err)
	}
	if outOfRangeCount != 0 {
		return fmt.Errorf("found %d desire modifiers outside [0.05, 3.00]: %w", outOfRangeCount, ErrVerificationFailed)
	}
	return nil
}
