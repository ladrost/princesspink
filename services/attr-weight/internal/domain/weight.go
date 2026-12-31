// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// AttributeKey is the canonical calculator slug registered in
	// sheet-aggregator and DependencyAttributeValue (Concept §4.3).
	AttributeKey = "attr-weight"

	// DisplayName is the user-visible character sheet label for body mass.
	DisplayName = "Weight"

	// UnitKG is the clinical measurement unit emitted for applicable weight results.
	UnitKG = "kg"

	// SchemaVersion identifies the attribute calculation contract schema version.
	SchemaVersion = "v1"

	// WeightAdjustmentChangeSource is the canonical audit change_source emitted
	// for GM LIVE_PRIMARY WEIGHT_ADJUSTMENT provenance markers.
	WeightAdjustmentChangeSource = "GM_ADJUSTMENT"

	newbornMaxDays     = 28
	childMinYears      = 2
	adolescentMinYears = 12
	adultMinYears      = 18
	elderMinYears      = 65

	minCalendarYear = 1
	maxCalendarYear = 9999
	secondsPerDay   = 86400
	hoursPerWeek    = 168.0
	decimalScale    = 10000

	minPhysiologicalWeightKG = 0.3
	maxPhysiologicalWeightKG = 350.0
	minPhysiologicalHeightCM = 20.0
	maxPhysiologicalHeightCM = 280.0
	maxDependencyAgeYears    = 200.0
	ageConsistencyTolYears   = 0.02
	gmWeightMatchToleranceKG = 0.15
	maxAdjustmentReasonRunes = 500
	defaultPrePregnancyBMI   = 22.0
	minPrePregnancyWeightKG  = 20.0

	weightVeryLowMaxPct  = 3.0
	weightLowMaxPct      = 15.0
	weightAverageMaxPct  = 85.0
	weightHighMaxPct     = 97.0
	fullRecoveryPctScale = 100.0
)

// Gender classifies immutable biological sex for sex-specific Cole LMS
// weight-for-age curves and female-only gestational attribution (Concept §2.4).
type Gender string

const (
	// GenderFemale represents a biological XX female character.
	GenderFemale Gender = "FEMALE"

	// GenderMale represents a biological XY male character.
	GenderMale Gender = "MALE"
)

// LifecycleState enumerates canonical character biological lifecycle stages
// evaluated by [CalculateWeight] (Concept §2.3).
type LifecycleState string

const (
	// LifecycleConceived indicates pre-implantation or subclinical conception.
	LifecycleConceived LifecycleState = "CONCEIVED"

	// LifecycleGestating indicates an ongoing clinically recognized gestation.
	LifecycleGestating LifecycleState = "GESTATING"

	// LifecycleAlive indicates a live-born or generated living character.
	LifecycleAlive LifecycleState = "ALIVE"

	// LifecycleDeceased indicates natural post-birth mortality or prenatal loss.
	LifecycleDeceased LifecycleState = "DECEASED"

	// LifecycleUnconceived indicates an effective point-in-time output state
	// when sim_tick precedes conceived_at_sim.
	LifecycleUnconceived LifecycleState = "UNCONCEIVED"
)

// DiscoveryMode governs whether unconfirmed pregnancies and subclinical losses
// are concealed under REALISTIC_FOG or revealed under CLINICAL_TRANSPARENT
// (Concept §2.9.2).
type DiscoveryMode string

const (
	// DiscoveryModeRealisticFog conceals unconfirmed gestational weight
	// attribution, pre-implantation losses, and unconfirmed reappearance
	// pregnancy write windows for non-supervisory Player views.
	DiscoveryModeRealisticFog DiscoveryMode = "REALISTIC_FOG"

	// DiscoveryModeClinicalTransparent reveals full underlying gestational and
	// recovery mass delta attribution.
	DiscoveryModeClinicalTransparent DiscoveryMode = "CLINICAL_TRANSPARENT"
)

// SimulationMode distinguishes active forward primary simulation from
// historical immutable replay (Concept §2.8).
type SimulationMode string

const (
	// SimulationModeLivePrimary indicates the single Group advancing
	// simulated_until_sim where bounded GM WEIGHT_ADJUSTMENT writes are allowed.
	SimulationModeLivePrimary SimulationMode = "LIVE_PRIMARY"

	// SimulationModeReplayImmutable indicates sealed point-in-time replay where
	// manual GM WEIGHT_ADJUSTMENT writes are strictly forbidden.
	SimulationModeReplayImmutable SimulationMode = "REPLAY_IMMUTABLE"
)

// DevelopmentalStage classifies chronological biological development aligned
// 1:1 with princesspink.attribute.v1.DevelopmentalStage and attr-biological-age.
type DevelopmentalStage string

const (
	// StageUnspecified indicates no applicable stage (character not yet conceived).
	StageUnspecified DevelopmentalStage = "UNSPECIFIED"

	// StagePrenatal indicates CONCEIVED, GESTATING, or natural prenatal loss.
	StagePrenatal DevelopmentalStage = "PRENATAL"

	// StageNewborn indicates 0 to < 28 simulated days post-birth.
	StageNewborn DevelopmentalStage = "NEWBORN"

	// StageInfant indicates 28 simulated days to < 2 simulated years.
	StageInfant DevelopmentalStage = "INFANT"

	// StageChild indicates 2 to < 12 simulated years.
	StageChild DevelopmentalStage = "CHILD"

	// StageAdolescent indicates 12 to < 18 simulated years.
	StageAdolescent DevelopmentalStage = "ADOLESCENT"

	// StageAdult indicates 18 to < 65 simulated years.
	StageAdult DevelopmentalStage = "ADULT"

	// StageElder indicates >= 65 simulated years.
	StageElder DevelopmentalStage = "ELDER"
)

// MuscleCondition classifies musculoskeletal conditioning from
// CHARACTER_HEALTH_PROFILE used only during trajectory fallback when canonical
// weight_kg is absent from the snapshot.
type MuscleCondition string

const (
	// MuscleConditionWeak indicates low skeletal muscle mass/conditioning.
	MuscleConditionWeak MuscleCondition = "WEAK"

	// MuscleConditionNormal indicates typical baseline musculature.
	MuscleConditionNormal MuscleCondition = "NORMAL"

	// MuscleConditionSporty indicates athletic muscular conditioning.
	MuscleConditionSporty MuscleCondition = "SPORTY"

	// MuscleConditionBodyBuilder indicates high hypertrophy skeletal muscle mass.
	MuscleConditionBodyBuilder MuscleCondition = "BODY_BUILDER"
)

// PregnancyOutcome classifies lifecycle outcomes in character_registry.pregnancies.
type PregnancyOutcome string

const (
	// PregnancyOutcomeOngoing indicates an active gestation prior to delivery or loss.
	PregnancyOutcomeOngoing PregnancyOutcome = "ONGOING"

	// PregnancyOutcomeLiveBirth indicates live birth of one or more offspring.
	PregnancyOutcomeLiveBirth PregnancyOutcome = "LIVE_BIRTH"

	// PregnancyOutcomePrenatalLoss indicates natural prenatal loss prior to live birth.
	PregnancyOutcomePrenatalLoss PregnancyOutcome = "PRENATAL_LOSS"
)

// PrenatalLossStage classifies gestational stages of natural prenatal loss
// (Concept §2.6).
type PrenatalLossStage string

const (
	// PrenatalLossPreImplantation indicates subclinical loss prior to implantation.
	PrenatalLossPreImplantation PrenatalLossStage = "PRE_IMPLANTATION_LOSS"

	// PrenatalLossEarlyMiscarriage indicates first-trimester clinical loss.
	PrenatalLossEarlyMiscarriage PrenatalLossStage = "EARLY_MISCARRIAGE"

	// PrenatalLossLateMiscarriage indicates second-trimester loss prior to viability.
	PrenatalLossLateMiscarriage PrenatalLossStage = "LATE_MISCARRIAGE"

	// PrenatalLossStillbirth indicates third-trimester prenatal loss.
	PrenatalLossStillbirth PrenatalLossStage = "STILLBIRTH"
)

// WeightPhase classifies the dominant biological or obstetric body-mass regime
// visible at sim_tick (filtered under REALISTIC_FOG when unconfirmed).
type WeightPhase string

const (
	// WeightPhaseNotApplicable indicates a character not yet conceived at sim_tick.
	WeightPhaseNotApplicable WeightPhase = "NOT_APPLICABLE"

	// WeightPhasePrenatalNA indicates prenatal gestation or prenatal loss prior to live birth.
	WeightPhasePrenatalNA WeightPhase = "PRENATAL_NA"

	// WeightPhaseInfantGrowth indicates rapid neonatal/infancy body-mass gain (< 2 years).
	WeightPhaseInfantGrowth WeightPhase = "INFANT_GROWTH"

	// WeightPhaseChildhoodGrowth indicates steady prepubertal childhood weight gain (2-12 years).
	WeightPhaseChildhoodGrowth WeightPhase = "CHILDHOOD_GROWTH"

	// WeightPhaseAdolescentGrowth indicates pubertal somatic mass accrual (12-18 years).
	WeightPhaseAdolescentGrowth WeightPhase = "ADOLESCENT_GROWTH"

	// WeightPhaseAdultBaseline indicates non-pregnant adult body-mass baseline (18-65 years).
	WeightPhaseAdultBaseline WeightPhase = "ADULT_BASELINE"

	// WeightPhaseGestationalGain indicates visible maternal gestational weight gain.
	WeightPhaseGestationalGain WeightPhase = "GESTATIONAL_GAIN"

	// WeightPhasePostpartumRecovery indicates visible postpartum physiological involution toward baseline.
	WeightPhasePostpartumRecovery WeightPhase = "POSTPARTUM_RECOVERY"

	// WeightPhasePostLossRecovery indicates visible post-prenatal-loss physiological involution toward baseline.
	WeightPhasePostLossRecovery WeightPhase = "POST_LOSS_RECOVERY"

	// WeightPhaseElderTrend indicates gradual late-life sarcopenic body-mass trend (>= 65 years).
	WeightPhaseElderTrend WeightPhase = "ELDER_TREND"

	// WeightPhaseDeceasedFinal indicates post-birth deceased body mass permanently sealed at date_of_death.
	WeightPhaseDeceasedFinal WeightPhase = "DECEASED_FINAL"
)

// WeightBand classifies age-, sex-, and height-calibrated clinical body mass
// relative to Cole LMS percentiles.
type WeightBand string

const (
	// WeightBandVeryLow indicates body mass below the 3rd reference percentile.
	WeightBandVeryLow WeightBand = "VERY_LOW"

	// WeightBandLow indicates body mass from the 3rd to below the 15th percentile.
	WeightBandLow WeightBand = "LOW"

	// WeightBandAverage indicates body mass from the 15th through the 85th percentile.
	WeightBandAverage WeightBand = "AVERAGE"

	// WeightBandHigh indicates body mass above the 85th through the 97th percentile.
	WeightBandHigh WeightBand = "HIGH"

	// WeightBandVeryHigh indicates body mass above the 97th reference percentile.
	WeightBandVeryHigh WeightBand = "VERY_HIGH"
)

// WeightSource identifies the authoritative origin of the resolved weight_kg
// value at sim_tick.
type WeightSource string

const (
	// WeightSourceNone indicates weight is not applicable (pre-birth or unconceived).
	WeightSourceNone WeightSource = "NONE"

	// WeightSourceCanonicalLedger indicates weight_kg came from the canonical snapshot at sim_tick.
	WeightSourceCanonicalLedger WeightSource = "CANONICAL_LEDGER"

	// WeightSourceGMAdjustment indicates weight_kg is actively set by an audited LIVE_PRIMARY WEIGHT_ADJUSTMENT.
	WeightSourceGMAdjustment WeightSource = "GM_WEIGHT_ADJUSTMENT"

	// WeightSourceLifecycleTrajectory indicates weight_kg was projected from the Cole LMS lifecycle curve.
	WeightSourceLifecycleTrajectory WeightSource = "LIFECYCLE_TRAJECTORY"
)

// AgeSource records whether biological age and developmental stage came from
// upstream attr-biological-age or snapshot identity dates.
type AgeSource string

const (
	// AgeSourceSnapshotIdentity indicates chronological age was computed from snapshot identity dates.
	AgeSourceSnapshotIdentity AgeSource = "SNAPSHOT_IDENTITY"

	// AgeSourceDependencyBiologicalAge indicates chronological age came from upstream attr-biological-age.
	AgeSourceDependencyBiologicalAge AgeSource = "DEPENDENCY_BIOLOGICAL_AGE"
)

// WeightLockState reflects LIVE_PRIMARY mutability versus REPLAY_IMMUTABLE and
// post-mortality sealing rules (Concept §2.8.1-§2.8.3).
type WeightLockState string

const (
	// LockStateNotApplicable indicates a pre-birth or unconceived character.
	LockStateNotApplicable WeightLockState = "NOT_APPLICABLE"

	// LockStateLivePrimaryMutable indicates an active LIVE_PRIMARY living character
	// eligible for bounded managing-GM WEIGHT_ADJUSTMENT mutations.
	LockStateLivePrimaryMutable WeightLockState = "LIVE_PRIMARY_MUTABLE"

	// LockStateReplayImmutableSealed indicates a REPLAY_IMMUTABLE living character
	// whose weight history is fully sealed against both manual and simulation writes.
	LockStateReplayImmutableSealed WeightLockState = "REPLAY_IMMUTABLE_SEALED"

	// LockStateReplayImmutablePregnancyMutable indicates a REPLAY_IMMUTABLE female
	// inside a visible §2.8.3 reappearance pregnancy window where manual GM
	// WEIGHT_ADJUSTMENT remains forbidden but scoped gestational weight writes
	// are permitted for the owning pregnancy Group.
	LockStateReplayImmutablePregnancyMutable WeightLockState = "REPLAY_IMMUTABLE_PREGNANCY_MUTABLE"

	// LockStateDeceasedSealed indicates a post-birth deceased character whose
	// final body mass is permanently sealed at date_of_death.
	LockStateDeceasedSealed WeightLockState = "DECEASED_SEALED"
)

// SimDate represents an unambiguous simulated Gregorian calendar date
// (YYYY-MM-DD, aligned with character-registry and attr-biological-age).
type SimDate struct {
	Year  int
	Month int
	Day   int
}

func simDateFromTimeUTC(t time.Time) SimDate {
	u := t.UTC()
	return SimDate{
		Year:  u.Year(),
		Month: int(u.Month()),
		Day:   u.Day(),
	}
}

func (d SimDate) validate() error {
	if d.Year < minCalendarYear || d.Year > maxCalendarYear {
		return fmt.Errorf("%w: year %d must be in [%d, %d]", ErrInvalidArgument, d.Year, minCalendarYear, maxCalendarYear)
	}
	if d.Month < 1 || d.Month > 12 {
		return fmt.Errorf("%w: month %d must be in [1, 12]", ErrInvalidArgument, d.Month)
	}
	maxDay := daysInMonth(d.Year, d.Month)
	if d.Day < 1 || d.Day > maxDay {
		return fmt.Errorf("%w: day %d is out of range [1, %d] for %04d-%02d", ErrInvalidArgument, d.Day, maxDay, d.Year, d.Month)
	}
	return nil
}

func (d SimDate) before(other SimDate) bool {
	if d.Year != other.Year {
		return d.Year < other.Year
	}
	if d.Month != other.Month {
		return d.Month < other.Month
	}
	return d.Day < other.Day
}

func (d SimDate) daysSinceEpoch() int64 {
	return time.Date(d.Year, time.Month(d.Month), d.Day, 0, 0, 0, 0, time.UTC).Unix() / secondsPerDay
}

// BiologicalAgeDependency carries parsed upstream outputs from
// services/attr-biological-age (P2-10) supplied via DependencyAttributeValue.
type BiologicalAgeDependency struct {
	AgeYearsDecimal         *float64
	IsBorn                  *bool
	IsDeceased              *bool
	IsPrenatalLoss          *bool
	DevelopmentalStage      DevelopmentalStage
	EffectiveLifecycleState LifecycleState
}

// HeightDependency carries optional parsed stature output from
// services/attr-height (P2-12) supplied via DependencyAttributeValue.
type HeightDependency struct {
	HeightCM *float64
}

// PregnancyContext captures one canonical pregnancy or recovery interval from
// CharacterStateSnapshot.ActivePregnancy or ObstetricHistory.
type PregnancyContext struct {
	StartedAtSim            time.Time
	ResolvedAtSim           *time.Time
	RecoveryEndSim          *time.Time
	PregnancyID             string
	Outcome                 PregnancyOutcome
	LossStage               PrenatalLossStage
	IsMultipleGestation     bool
	IsClinicallyRecognized  bool
	IsReappearancePregnancy bool
}

// WeightAdjustmentInput carries an audited LIVE_PRIMARY WEIGHT_ADJUSTMENT
// provenance record supplied via DependencyAttributeValue ("weight-adjustment").
type WeightAdjustmentInput struct {
	AdjustedAtSim        time.Time
	AdjustmentID         string
	GroupID              string
	AdjustedByGMID       string
	Reason               string
	ChangeSource         string
	OriginSimulationMode SimulationMode
	PreviousWeightKG     float64
	NewWeightKG          float64
	AdjustmentCount      int
}

// WeightInput supplies validated identity, temporal, anthropometric ledger,
// obstetric, GM provenance, and upstream dependency context to [CalculateWeight].
type WeightInput struct {
	SimTime                           time.Time
	ConceivedAtSim                    *time.Time
	DateOfBirth                       *SimDate
	DateOfDeath                       *SimDate
	RecordedWeightKG                  *float64
	RecordedHeightCM                  *float64
	AnthropometricUpdatedAt           *time.Time
	BiologicalAge                     *BiologicalAgeDependency
	HeightDependency                  *HeightDependency
	ActivePregnancy                   *PregnancyContext
	WeightAdjustment                  *WeightAdjustmentInput
	ObstetricHistory                  []PregnancyContext
	ActiveReappearancePregnancyID     string
	Gender                            Gender
	LifecycleState                    LifecycleState
	DiscoveryMode                     DiscoveryMode
	SimulationMode                    SimulationMode
	MuscleCondition                   MuscleCondition
	IsGMSupervisoryView               bool
	IsImmutableReplay                 bool
	FemaleCyclePhaseIndicatesPregnant bool
}

// GestationalWeightContext captures IOM 2009 gestational mass gain or
// postpartum/post-loss physiological recovery delta context for born FEMALE
// characters when observable under the active DiscoveryMode.
type GestationalWeightContext struct {
	PregnancyID                   string
	ObstetricPhase                WeightPhase
	Outcome                       PregnancyOutcome
	LossStage                     PrenatalLossStage
	GestationalWeeks              float64
	GestationalDeltaKG            float64
	EstimatedPrePregnancyWeightKG float64
	ExpectedGainMinKG             float64
	ExpectedGainMaxKG             float64
	RecoveryProgressPct           float64
	Trimester                     int32
	IsMultipleGestation           bool
	IsClinicallyRecognized        bool
	IsReappearancePregnancy       bool
}

// WeightAdjustmentMarker surfaces immutable audited LIVE_PRIMARY GM
// WEIGHT_ADJUSTMENT provenance metadata (Concept §2.4, §2.8).
type WeightAdjustmentMarker struct {
	AdjustedAtSim           time.Time
	AdjustmentID            string
	GroupID                 string
	AdjustedByGMID          string
	Reason                  string
	ChangeSource            string
	OriginSimulationMode    SimulationMode
	PreviousWeightKG        float64
	NewWeightKG             float64
	DeltaKG                 float64
	DeltaPct                float64
	AdjustmentCount         int
	ActiveAtSimTick         bool
	SupersededByLaterTick   bool
	LockedByReplayImmutable bool
}

// WeightResult captures deterministic body mass (kg), Cole LMS percentile and
// band, optional REALISTIC_FOG-filtered gestational/recovery mass delta context,
// optional audited LIVE_PRIMARY WEIGHT_ADJUSTMENT provenance, and explicit
// REPLAY_IMMUTABLE lock state.
type WeightResult struct {
	Gestational                          *GestationalWeightContext
	GMAdjustment                         *WeightAdjustmentMarker
	ReferenceHeightCM                    *float64
	FormattedValue                       string
	Unit                                 string
	ConfidenceOrRange                    string
	SummaryLine                          string
	DevelopmentalStage                   DevelopmentalStage
	EffectiveLifecycle                   LifecycleState
	Gender                               Gender
	WeightPhase                          WeightPhase
	WeightBand                           WeightBand
	WeightSource                         WeightSource
	AgeSource                            AgeSource
	DiscoveryMode                        DiscoveryMode
	SimulationMode                       SimulationMode
	LockState                            WeightLockState
	ReferenceDate                        SimDate
	WeightKG                             float64
	AgeYearsDecimal                      float64
	ZScore                               float64
	WeightPercentile                     float64
	ReferenceMedianKG                    float64
	ReferenceP5KG                        float64
	ReferenceP95KG                       float64
	Applicable                           bool
	FogFiltered                          bool
	IsBorn                               bool
	IsDeceased                           bool
	IsPrenatalLoss                       bool
	WeightCappedAtDeath                  bool
	IsImmutableReplay                    bool
	ManualWeightAdjustmentAllowed        bool
	ReappearancePregnancyWriteWindowOpen bool
	HeightCalibrated                     bool
	GestationalAttributionRevealed       bool
	HasGMAdjustment                      bool
}

type evaluatedObstetric struct {
	ctx            *GestationalWeightContext
	rawDeltaKG     float64
	isReappearance bool
	observable     bool
	fogSuppressed  bool
}

// CalculateWeight evaluates current body mass (weight_kg), Cole Box-Cox LMS
// clinical percentile and reference band, REALISTIC_FOG-safe gestational and
// recovery mass delta context, audited LIVE_PRIMARY WEIGHT_ADJUSTMENT
// provenance markers, and REPLAY_IMMUTABLE lock state at sim_tick.
//
// Pre-birth characters (unconceived, CONCEIVED, GESTATING, and prenatal losses)
// return Applicable == false with value "N/A" and empty unit. Post-birth
// deceased characters cap body mass and age cleanly at date_of_death with
// LockStateDeceasedSealed while masking any future dates, ledger writes,
// pregnancy transitions, or GM adjustments beyond sim_tick.
func CalculateWeight(in WeightInput) (WeightResult, error) {
	if err := validateWeightInput(in); err != nil {
		return WeightResult{}, err
	}

	discovery := normalizeDiscoveryMode(in.DiscoveryMode)
	simMode := resolveSimulationMode(in.SimulationMode, in.IsImmutableReplay)
	isImmutableReplay := in.IsImmutableReplay || simMode == SimulationModeReplayImmutable

	simTime := in.SimTime.UTC()
	simDate := simDateFromTimeUTC(simTime)

	if in.ConceivedAtSim != nil && simTime.Before(in.ConceivedAtSim.UTC()) {
		return buildUnconceivedResult(in, discovery, simMode, isImmutableReplay, simDate)
	}

	effectiveDOB := maskFutureDate(in.DateOfBirth, simDate)
	effectiveDOD := maskFutureDate(in.DateOfDeath, simDate)

	if effectiveDOB == nil {
		return buildPrenatalWeightResult(in, discovery, simMode, isImmutableReplay, simDate, effectiveDOD)
	}

	isDeceased := false
	refDate := simDate
	effState := LifecycleAlive
	if effectiveDOD != nil {
		isDeceased = true
		refDate = *effectiveDOD
		effState = LifecycleDeceased
	}

	years, _, _, totalDays := calendarDiff(*effectiveDOB, refDate)
	snapAgeDecimal := decimalAgeYears(*effectiveDOB, refDate, years)
	snapStage := classifyDevelopmentalStage(years, totalDays)

	stage, ageDecimal, ageSrc, err := resolveBiologicalAge(snapStage, snapAgeDecimal, isDeceased, in.BiologicalAge)
	if err != nil {
		return WeightResult{}, err
	}

	return computeBornWeight(
		in,
		discovery,
		simMode,
		isImmutableReplay,
		simTime,
		refDate,
		effState,
		stage,
		ageDecimal,
		ageSrc,
		isDeceased,
	), nil
}

func buildUnconceivedResult(
	in WeightInput,
	discovery DiscoveryMode,
	simMode SimulationMode,
	isImmutableReplay bool,
	simDate SimDate,
) (WeightResult, error) {
	if err := validateUnconceivedDependency(in.BiologicalAge); err != nil {
		return WeightResult{}, err
	}
	ageSrc := AgeSourceSnapshotIdentity
	if in.BiologicalAge != nil {
		ageSrc = AgeSourceDependencyBiologicalAge
	}
	return WeightResult{
		FormattedValue:     "N/A",
		Unit:               "",
		ConfidenceOrRange:  "Not Yet Conceived",
		SummaryLine:        "Weight is not applicable; character is not yet conceived at the requested simulation tick.",
		DevelopmentalStage: StageUnspecified,
		EffectiveLifecycle: LifecycleUnconceived,
		Gender:             in.Gender,
		WeightPhase:        WeightPhaseNotApplicable,
		WeightSource:       WeightSourceNone,
		AgeSource:          ageSrc,
		DiscoveryMode:      discovery,
		SimulationMode:     simMode,
		LockState:          LockStateNotApplicable,
		ReferenceDate:      simDate,
		Applicable:         false,
		IsImmutableReplay:  isImmutableReplay,
	}, nil
}

func buildPrenatalWeightResult(
	in WeightInput,
	discovery DiscoveryMode,
	simMode SimulationMode,
	isImmutableReplay bool,
	simDate SimDate,
	effectiveDOD *SimDate,
) (WeightResult, error) {
	isLoss := effectiveDOD != nil
	if err := validatePrenatalDependency(in.BiologicalAge, isLoss); err != nil {
		return WeightResult{}, err
	}

	ageSrc := AgeSourceSnapshotIdentity
	if in.BiologicalAge != nil {
		ageSrc = AgeSourceDependencyBiologicalAge
	}

	if isLoss {
		return WeightResult{
			FormattedValue:     "N/A",
			Unit:               "",
			ConfidenceOrRange:  "Prenatal (Loss)",
			SummaryLine:        "Weight is not applicable; prenatal loss occurred prior to live birth.",
			DevelopmentalStage: StagePrenatal,
			EffectiveLifecycle: LifecycleDeceased,
			Gender:             in.Gender,
			WeightPhase:        WeightPhasePrenatalNA,
			WeightSource:       WeightSourceNone,
			AgeSource:          ageSrc,
			DiscoveryMode:      discovery,
			SimulationMode:     simMode,
			LockState:          LockStateNotApplicable,
			ReferenceDate:      *effectiveDOD,
			Applicable:         false,
			IsDeceased:         true,
			IsPrenatalLoss:     true,
			IsImmutableReplay:  isImmutableReplay,
		}, nil
	}

	effState := LifecycleConceived
	if in.LifecycleState == LifecycleGestating {
		effState = LifecycleGestating
	}
	fogFiltered := effState == LifecycleConceived && discovery == DiscoveryModeRealisticFog && !in.IsGMSupervisoryView
	summary := "Weight is not applicable during prenatal gestation prior to birth."
	if fogFiltered {
		summary = "Weight is not applicable prior to birth."
	}

	return WeightResult{
		FormattedValue:     "N/A",
		Unit:               "",
		ConfidenceOrRange:  "Prenatal (Pre-birth)",
		SummaryLine:        summary,
		DevelopmentalStage: StagePrenatal,
		EffectiveLifecycle: effState,
		Gender:             in.Gender,
		WeightPhase:        WeightPhasePrenatalNA,
		WeightSource:       WeightSourceNone,
		AgeSource:          ageSrc,
		DiscoveryMode:      discovery,
		SimulationMode:     simMode,
		LockState:          LockStateNotApplicable,
		ReferenceDate:      simDate,
		Applicable:         false,
		FogFiltered:        fogFiltered,
		IsImmutableReplay:  isImmutableReplay,
	}, nil
}

func computeBornWeight(
	in WeightInput,
	discovery DiscoveryMode,
	simMode SimulationMode,
	isImmutableReplay bool,
	simTime time.Time,
	refDate SimDate,
	effState LifecycleState,
	stage DevelopmentalStage,
	ageDecimal float64,
	ageSrc AgeSource,
	isDeceased bool,
) WeightResult {
	revealClinical := discovery == DiscoveryModeClinicalTransparent || in.IsGMSupervisoryView

	refHeight := resolveHeightCM(in, simTime)
	basePt, heightCalibrated := calibratedLMSPoint(in.Gender, ageDecimal, refHeight)

	validAdj := resolveEffectiveAdjustment(in.WeightAdjustment, simTime, refDate, isDeceased)
	activePreg := selectActivePregnancy(in, simTime, isDeceased)

	weightRaw, weightSrc, adjMarker, obs := resolveWeightAndContext(
		in,
		basePt,
		ageDecimal,
		refHeight,
		simTime,
		isDeceased,
		isImmutableReplay,
		revealClinical,
		validAdj,
		activePreg,
	)

	// Evaluate observable LMS statistics strictly from the scale weight and
	// non-pregnant reference curve so unconfirmed pregnancies remain
	// mathematically indistinguishable from same-weight baselines under REALISTIC_FOG.
	zObs := lmsZFromWeight(basePt, weightRaw)
	pct := percentileFromZ(zObs)
	band := classifyWeightBand(pct)

	refP5Raw, refP95Raw := computeReferenceBounds(basePt, ageDecimal, refHeight, heightCalibrated)

	phase := resolveWeightPhase(stage, isDeceased, obs)
	lockState, manualAllowed, reappWindowOpen := resolveLockState(
		in.Gender,
		isDeceased,
		isImmutableReplay,
		obs,
	)

	fogFiltered := obs.fogSuppressed ||
		(!isDeceased && in.Gender == GenderFemale && activePreg == nil && in.FemaleCyclePhaseIndicatesPregnant && !revealClinical)

	weightRounded := round1(weightRaw)
	zRounded := round2(zObs)
	pctRounded := round1(pct)
	medianRounded := round1(basePt.m)
	p5Rounded := round1(refP5Raw)
	p95Rounded := round1(refP95Raw)

	var gestOut *GestationalWeightContext
	if obs.observable && obs.ctx != nil {
		gestOut = obs.ctx
	}

	var refHeightOut *float64
	if refHeight != nil {
		h := round1(*refHeight)
		refHeightOut = &h
	}

	formatted := fmt.Sprintf("%.1f", weightRounded)
	confRange := buildConfidenceOrRange(in.Gender, stage, p5Rounded, p95Rounded, heightCalibrated, gestOut)
	summary := buildBornWeightSummary(
		in.Gender,
		stage,
		band,
		weightRounded,
		pctRounded,
		isDeceased,
		lockState,
		gestOut,
		adjMarker,
	)

	return WeightResult{
		Gestational:                          gestOut,
		GMAdjustment:                         adjMarker,
		ReferenceHeightCM:                    refHeightOut,
		FormattedValue:                       formatted,
		Unit:                                 UnitKG,
		ConfidenceOrRange:                    confRange,
		SummaryLine:                          summary,
		DevelopmentalStage:                   stage,
		EffectiveLifecycle:                   effState,
		Gender:                               in.Gender,
		WeightPhase:                          phase,
		WeightBand:                           band,
		WeightSource:                         weightSrc,
		AgeSource:                            ageSrc,
		DiscoveryMode:                        discovery,
		SimulationMode:                       simMode,
		LockState:                            lockState,
		ReferenceDate:                        refDate,
		WeightKG:                             weightRounded,
		AgeYearsDecimal:                      ageDecimal,
		ZScore:                               zRounded,
		WeightPercentile:                     pctRounded,
		ReferenceMedianKG:                    medianRounded,
		ReferenceP5KG:                        p5Rounded,
		ReferenceP95KG:                       p95Rounded,
		Applicable:                           true,
		FogFiltered:                          fogFiltered,
		IsBorn:                               true,
		IsDeceased:                           isDeceased,
		IsPrenatalLoss:                       false,
		WeightCappedAtDeath:                  isDeceased,
		IsImmutableReplay:                    isImmutableReplay,
		ManualWeightAdjustmentAllowed:        manualAllowed,
		ReappearancePregnancyWriteWindowOpen: reappWindowOpen,
		HeightCalibrated:                     heightCalibrated,
		GestationalAttributionRevealed:       gestOut != nil,
		HasGMAdjustment:                      adjMarker != nil,
	}
}

func resolveHeightCM(in WeightInput, simTime time.Time) *float64 {
	if in.RecordedHeightCM != nil &&
		(in.AnthropometricUpdatedAt == nil || !in.AnthropometricUpdatedAt.UTC().After(simTime)) {
		h := *in.RecordedHeightCM
		return &h
	}
	if in.HeightDependency != nil && in.HeightDependency.HeightCM != nil {
		h := *in.HeightDependency.HeightCM
		return &h
	}
	return nil
}

func calibratedLMSPoint(gender Gender, ageDecimal float64, refHeightCM *float64) (lmsPoint, bool) {
	pt := weightCurveForGender(gender).eval(ageDecimal)
	if refHeightCM == nil || ageDecimal < float64(adultMinYears) {
		return pt, false
	}
	refH := adultRefHeightCM(gender, ageDecimal)
	if refH <= 0 {
		return pt, false
	}
	scale := (*refHeightCM / refH) * (*refHeightCM / refH)
	pt.m *= scale
	return pt, true
}

func computeReferenceBounds(pt lmsPoint, ageDecimal float64, refHeightCM *float64, heightCalibrated bool) (float64, float64) {
	if heightCalibrated && refHeightCM != nil && ageDecimal >= float64(adultMinYears) {
		hm := *refHeightCM / 100.0
		return adultHealthyBMIMin * hm * hm, adultHealthyBMIMax * hm * hm
	}
	return lmsWeightFromZ(pt, zScoreP05), lmsWeightFromZ(pt, zScoreP95)
}

func resolveEffectiveAdjustment(
	adj *WeightAdjustmentInput,
	simTime time.Time,
	refDate SimDate,
	isDeceased bool,
) *WeightAdjustmentInput {
	if adj == nil {
		return nil
	}
	adjTime := adj.AdjustedAtSim.UTC()
	if adjTime.After(simTime) {
		return nil
	}
	if isDeceased && refDate.before(simDateFromTimeUTC(adjTime)) {
		return nil
	}
	return adj
}

func selectActivePregnancy(in WeightInput, simTime time.Time, isDeceased bool) *PregnancyContext {
	if in.Gender != GenderFemale || isDeceased {
		return nil
	}

	var best *PregnancyContext
	consider := func(p PregnancyContext, preferOnTie bool) {
		if !isPregnancyActiveAt(p, simTime) {
			return
		}
		cp := p
		if best == nil || cp.StartedAtSim.UTC().After(best.StartedAtSim.UTC()) ||
			(preferOnTie && cp.StartedAtSim.UTC().Equal(best.StartedAtSim.UTC())) {
			best = &cp
		}
	}

	for _, p := range in.ObstetricHistory {
		consider(p, false)
	}
	if in.ActivePregnancy != nil {
		consider(*in.ActivePregnancy, true)
	}
	return best
}

func isPregnancyActiveAt(p PregnancyContext, simTime time.Time) bool {
	start := p.StartedAtSim.UTC()
	if start.After(simTime) {
		return false
	}
	resolvedAtOrBefore := p.ResolvedAtSim != nil && !p.ResolvedAtSim.UTC().After(simTime)
	if !resolvedAtOrBefore {
		if p.RecoveryEndSim != nil && !simTime.Before(p.RecoveryEndSim.UTC()) {
			return false
		}
		return true
	}
	return p.RecoveryEndSim != nil && simTime.Before(p.RecoveryEndSim.UTC())
}

func resolveWeightAndContext(
	in WeightInput,
	basePt lmsPoint,
	ageDecimal float64,
	refHeightCM *float64,
	simTime time.Time,
	isDeceased bool,
	isImmutableReplay bool,
	revealClinical bool,
	adj *WeightAdjustmentInput,
	preg *PregnancyContext,
) (float64, WeightSource, *WeightAdjustmentMarker, evaluatedObstetric) {
	useLedger := in.RecordedWeightKG != nil &&
		(in.AnthropometricUpdatedAt == nil || !in.AnthropometricUpdatedAt.UTC().After(simTime))

	if useLedger {
		weightRaw := *in.RecordedWeightKG
		obs := evaluateObstetricFromObserved(in, preg, weightRaw, refHeightCM, simTime, revealClinical)
		marker, src := buildAdjustmentMarkerFromLedger(in, adj, weightRaw, isImmutableReplay, isDeceased)
		return weightRaw, src, marker, obs
	}

	// Trajectory fallback when canonical ledger weight_kg is absent.
	baselineKG := basePt.m * muscleConditionTrajectoryFactor(in.MuscleCondition, ageDecimal)
	if adj != nil {
		baselineKG = adj.NewWeightKG
	}

	obs := evaluateObstetricFromBaseline(in, preg, baselineKG, refHeightCM, simTime, revealClinical)
	addGestational := obs.rawDeltaKG > 0 && (adj == nil || (preg != nil && !preg.StartedAtSim.UTC().Before(adj.AdjustedAtSim.UTC())))

	weightRaw := baselineKG
	if addGestational {
		weightRaw += obs.rawDeltaKG
	}

	if adj == nil {
		return weightRaw, WeightSourceLifecycleTrajectory, nil, obs
	}

	activeAtTick := !addGestational || obs.rawDeltaKG <= gmWeightMatchToleranceKG
	src := WeightSourceGMAdjustment
	if !activeAtTick {
		src = WeightSourceLifecycleTrajectory
	}
	marker := makeAdjustmentMarker(adj, activeAtTick, isImmutableReplay || isDeceased)
	return weightRaw, src, &marker, obs
}

func buildAdjustmentMarkerFromLedger(
	in WeightInput,
	adj *WeightAdjustmentInput,
	recordedWeightKG float64,
	isImmutableReplay bool,
	isDeceased bool,
) (*WeightAdjustmentMarker, WeightSource) {
	if adj == nil {
		return nil, WeightSourceCanonicalLedger
	}
	adjTime := adj.AdjustedAtSim.UTC()
	notSupersededByTime := in.AnthropometricUpdatedAt == nil || !in.AnthropometricUpdatedAt.UTC().After(adjTime)
	activeAtTick := notSupersededByTime && math.Abs(recordedWeightKG-adj.NewWeightKG) <= gmWeightMatchToleranceKG
	marker := makeAdjustmentMarker(adj, activeAtTick, isImmutableReplay || isDeceased)
	if activeAtTick {
		return &marker, WeightSourceGMAdjustment
	}
	return &marker, WeightSourceCanonicalLedger
}

func makeAdjustmentMarker(adj *WeightAdjustmentInput, activeAtTick, locked bool) WeightAdjustmentMarker {
	deltaKG := adj.NewWeightKG - adj.PreviousWeightKG
	deltaPct := (deltaKG / adj.PreviousWeightKG) * 100.0
	count := adj.AdjustmentCount
	if count <= 0 {
		count = 1
	}
	return WeightAdjustmentMarker{
		AdjustedAtSim:           adj.AdjustedAtSim.UTC(),
		AdjustmentID:            strings.TrimSpace(adj.AdjustmentID),
		GroupID:                 strings.TrimSpace(adj.GroupID),
		AdjustedByGMID:          strings.TrimSpace(adj.AdjustedByGMID),
		Reason:                  strings.TrimSpace(adj.Reason),
		ChangeSource:            WeightAdjustmentChangeSource,
		OriginSimulationMode:    SimulationModeLivePrimary,
		PreviousWeightKG:        round1(adj.PreviousWeightKG),
		NewWeightKG:             round1(adj.NewWeightKG),
		DeltaKG:                 round1(deltaKG),
		DeltaPct:                round1(deltaPct),
		AdjustmentCount:         count,
		ActiveAtSimTick:         activeAtTick,
		SupersededByLaterTick:   !activeAtTick,
		LockedByReplayImmutable: locked,
	}
}

func evaluateObstetricFromObserved(
	in WeightInput,
	preg *PregnancyContext,
	observedWeightKG float64,
	refHeightCM *float64,
	simTime time.Time,
	revealClinical bool,
) evaluatedObstetric {
	if preg == nil {
		return evaluatedObstetric{}
	}
	return buildEvaluatedObstetric(in, *preg, observedWeightKG, true, refHeightCM, simTime, revealClinical)
}

func evaluateObstetricFromBaseline(
	in WeightInput,
	preg *PregnancyContext,
	baselineWeightKG float64,
	refHeightCM *float64,
	simTime time.Time,
	revealClinical bool,
) evaluatedObstetric {
	if preg == nil {
		return evaluatedObstetric{}
	}
	return buildEvaluatedObstetric(in, *preg, baselineWeightKG, false, refHeightCM, simTime, revealClinical)
}

func buildEvaluatedObstetric(
	in WeightInput,
	p PregnancyContext,
	anchorWeightKG float64,
	anchorIsObserved bool,
	refHeightCM *float64,
	simTime time.Time,
	revealClinical bool,
) evaluatedObstetric {
	isReappearance := p.IsReappearancePregnancy ||
		(in.ActiveReappearancePregnancyID != "" && in.ActiveReappearancePregnancyID == strings.TrimSpace(p.PregnancyID))

	var (
		resolvedAt         time.Time
		resolvedAtOrBefore bool
	)
	if p.ResolvedAtSim != nil && !p.ResolvedAtSim.UTC().After(simTime) {
		resolvedAt = p.ResolvedAtSim.UTC()
		resolvedAtOrBefore = true
	}
	effOutcome := PregnancyOutcomeOngoing
	var effLossStage PrenatalLossStage
	if resolvedAtOrBefore {
		effOutcome = p.Outcome
		if effOutcome == "" {
			effOutcome = PregnancyOutcomeLiveBirth
		}
		if effOutcome == PregnancyOutcomePrenatalLoss {
			effLossStage = p.LossStage
		}
	}

	isSubclinicalLoss := effOutcome == PregnancyOutcomePrenatalLoss && effLossStage == PrenatalLossPreImplantation
	observable := revealClinical || (p.IsClinicallyRecognized && !isSubclinicalLoss)

	var (
		phase           WeightPhase
		weeks           float64
		trimester       int32
		recoveryPct     float64
		target          gainTarget
		prePregWeightKG float64
	)

	switch {
	case !resolvedAtOrBefore:
		phase = WeightPhaseGestationalGain
		weeks = clampGestationalWeeks(simTime.Sub(p.StartedAtSim.UTC()).Hours() / hoursPerWeek)
		trimester = classifyTrimester(weeks)
		target, prePregWeightKG = resolveGainTarget(anchorWeightKG, anchorIsObserved, refHeightCM, weeks, p.IsMultipleGestation, 1.0)
	case effOutcome == PregnancyOutcomePrenatalLoss:
		phase = WeightPhasePostLossRecovery
		weeks = clampGestationalWeeks(resolvedAt.Sub(p.StartedAtSim.UTC()).Hours() / hoursPerWeek)
		progress := computeRecoveryProgress(resolvedAt, p.RecoveryEndSim, simTime)
		recoveryPct = round1(progress * fullRecoveryPctScale)
		if effLossStage == PrenatalLossPreImplantation {
			prePregWeightKG = anchorWeightKG
		} else {
			residual := evalRecoveryResidualFraction(progress, false)
			target, prePregWeightKG = resolveGainTarget(anchorWeightKG, anchorIsObserved, refHeightCM, weeks, p.IsMultipleGestation, residual)
		}
	default:
		phase = WeightPhasePostpartumRecovery
		weeks = clampGestationalWeeks(resolvedAt.Sub(p.StartedAtSim.UTC()).Hours() / hoursPerWeek)
		progress := computeRecoveryProgress(resolvedAt, p.RecoveryEndSim, simTime)
		recoveryPct = round1(progress * fullRecoveryPctScale)
		residual := evalRecoveryResidualFraction(progress, true)
		target, prePregWeightKG = resolveGainTarget(anchorWeightKG, anchorIsObserved, refHeightCM, weeks, p.IsMultipleGestation, residual)
	}

	rawDelta := target.midKG
	if anchorIsObserved {
		maxSafeDelta := max(0.0, anchorWeightKG-minPrePregnancyWeightKG)
		rawDelta = min(rawDelta, maxSafeDelta)
		prePregWeightKG = anchorWeightKG - rawDelta
	}

	ctx := &GestationalWeightContext{
		PregnancyID:                   strings.TrimSpace(p.PregnancyID),
		ObstetricPhase:                phase,
		Outcome:                       effOutcome,
		LossStage:                     effLossStage,
		GestationalWeeks:              round1(weeks),
		GestationalDeltaKG:            round1(rawDelta),
		EstimatedPrePregnancyWeightKG: round1(prePregWeightKG),
		ExpectedGainMinKG:             round1(target.minKG),
		ExpectedGainMaxKG:             round1(target.maxKG),
		RecoveryProgressPct:           recoveryPct,
		Trimester:                     trimester,
		IsMultipleGestation:           p.IsMultipleGestation,
		IsClinicallyRecognized:        p.IsClinicallyRecognized,
		IsReappearancePregnancy:       isReappearance,
	}

	return evaluatedObstetric{
		ctx:            ctx,
		rawDeltaKG:     rawDelta,
		isReappearance: isReappearance,
		observable:     observable,
		fogSuppressed:  !observable,
	}
}

func resolveGainTarget(
	anchorWeightKG float64,
	anchorIsObserved bool,
	refHeightCM *float64,
	weeks float64,
	isMultiple bool,
	scale float64,
) (gainTarget, float64) {
	if !anchorIsObserved {
		bmi := computeBMI(anchorWeightKG, refHeightCM)
		raw := evalGestationalGainAtWeek(weeks, bmi, isMultiple)
		return scaleGainTarget(raw, scale), anchorWeightKG
	}

	// Two-step fixed-point iteration aligns pre-pregnancy BMI category with
	// estimated pre-pregnancy mass when only total observed scale mass is given.
	estPre := max(minPrePregnancyWeightKG, anchorWeightKG-evalGestationalGainAtWeek(weeks, defaultPrePregnancyBMI, isMultiple).midKG*scale)
	bmi := computeBMI(estPre, refHeightCM)
	scaled := scaleGainTarget(evalGestationalGainAtWeek(weeks, bmi, isMultiple), scale)
	estPre = max(minPrePregnancyWeightKG, anchorWeightKG-scaled.midKG)
	return scaled, estPre
}

func scaleGainTarget(t gainTarget, scale float64) gainTarget {
	return gainTarget{
		minKG: t.minKG * scale,
		midKG: t.midKG * scale,
		maxKG: t.maxKG * scale,
	}
}

func computeBMI(weightKG float64, heightCM *float64) float64 {
	if heightCM == nil || *heightCM <= 0 {
		return defaultPrePregnancyBMI
	}
	hm := *heightCM / 100.0
	return weightKG / (hm * hm)
}

func clampGestationalWeeks(weeks float64) float64 {
	return min(max(weeks, 0.0), maxGestationWeeksClamp)
}

func classifyTrimester(weeks float64) int32 {
	switch {
	case weeks < trimester1MaxWeeks:
		return 1
	case weeks < trimester2MaxWeeks:
		return 2
	default:
		return 3
	}
}

func computeRecoveryProgress(resolvedAt time.Time, recoveryEnd *time.Time, simTime time.Time) float64 {
	if recoveryEnd == nil {
		return 1.0
	}
	span := recoveryEnd.UTC().Sub(resolvedAt)
	if span <= 0 {
		return 1.0
	}
	elapsed := simTime.Sub(resolvedAt)
	return min(max(float64(elapsed)/float64(span), 0.0), 1.0)
}

func resolveWeightPhase(stage DevelopmentalStage, isDeceased bool, obs evaluatedObstetric) WeightPhase {
	if isDeceased {
		return WeightPhaseDeceasedFinal
	}
	if obs.observable && obs.ctx != nil {
		return obs.ctx.ObstetricPhase
	}
	switch stage {
	case StageNewborn, StageInfant:
		return WeightPhaseInfantGrowth
	case StageChild:
		return WeightPhaseChildhoodGrowth
	case StageAdolescent:
		return WeightPhaseAdolescentGrowth
	case StageElder:
		return WeightPhaseElderTrend
	default:
		return WeightPhaseAdultBaseline
	}
}

func resolveLockState(
	gender Gender,
	isDeceased bool,
	isImmutableReplay bool,
	obs evaluatedObstetric,
) (WeightLockState, bool, bool) {
	if isDeceased {
		return LockStateDeceasedSealed, false, false
	}
	if !isImmutableReplay {
		return LockStateLivePrimaryMutable, true, false
	}
	// Under REALISTIC_FOG, only expose the §2.8.3 pregnancy write window when
	// the reappearance pregnancy itself is observable to the viewer.
	if gender == GenderFemale && obs.isReappearance && obs.observable {
		return LockStateReplayImmutablePregnancyMutable, false, true
	}
	return LockStateReplayImmutableSealed, false, false
}

func validateWeightInput(in WeightInput) error {
	if in.SimTime.IsZero() {
		return fmt.Errorf("%w: sim_tick.sim_time must be set", ErrInvalidArgument)
	}
	if err := validateEnums(in); err != nil {
		return err
	}
	if err := validateDates(in); err != nil {
		return err
	}
	if err := validateMeasurements(in); err != nil {
		return err
	}
	if err := validateObstetricInputs(in); err != nil {
		return err
	}
	if err := validateWeightAdjustmentInput(in.WeightAdjustment, in.DateOfBirth); err != nil {
		return err
	}
	return validateDependencyBounds(in.BiologicalAge, in.HeightDependency)
}

func validateEnums(in WeightInput) error {
	switch in.Gender {
	case GenderFemale, GenderMale:
	default:
		return fmt.Errorf("%w: unsupported gender %q", ErrInvalidArgument, in.Gender)
	}
	switch in.LifecycleState {
	case LifecycleConceived, LifecycleGestating, LifecycleAlive, LifecycleDeceased:
	default:
		return fmt.Errorf("%w: unsupported lifecycle_state %q", ErrInvalidArgument, in.LifecycleState)
	}
	switch in.DiscoveryMode {
	case "", DiscoveryModeRealisticFog, DiscoveryModeClinicalTransparent:
	default:
		return fmt.Errorf("%w: unsupported discovery_mode %q", ErrInvalidArgument, in.DiscoveryMode)
	}
	switch in.SimulationMode {
	case "", SimulationModeLivePrimary, SimulationModeReplayImmutable:
	default:
		return fmt.Errorf("%w: unsupported simulation_mode %q", ErrInvalidArgument, in.SimulationMode)
	}
	switch in.MuscleCondition {
	case "", MuscleConditionWeak, MuscleConditionNormal, MuscleConditionSporty, MuscleConditionBodyBuilder:
	default:
		return fmt.Errorf("%w: unsupported muscle_condition %q", ErrInvalidArgument, in.MuscleCondition)
	}
	return nil
}

func validateDates(in WeightInput) error {
	if in.DateOfBirth != nil {
		if err := in.DateOfBirth.validate(); err != nil {
			return fmt.Errorf("date_of_birth: %w", err)
		}
	}
	if in.DateOfDeath != nil {
		if err := in.DateOfDeath.validate(); err != nil {
			return fmt.Errorf("date_of_death: %w", err)
		}
	}
	if in.DateOfBirth != nil && in.DateOfDeath != nil && in.DateOfDeath.before(*in.DateOfBirth) {
		return fmt.Errorf("%w: date_of_death must not precede date_of_birth", ErrInvalidArgument)
	}
	if in.ConceivedAtSim != nil {
		if in.ConceivedAtSim.IsZero() {
			return fmt.Errorf("%w: conceived_at_sim must not be zero when provided", ErrInvalidArgument)
		}
		conceivedDate := simDateFromTimeUTC(*in.ConceivedAtSim)
		if in.DateOfBirth != nil && in.DateOfBirth.before(conceivedDate) {
			return fmt.Errorf("%w: date_of_birth must not precede conceived_at_sim", ErrInvalidArgument)
		}
		if in.DateOfDeath != nil && in.DateOfDeath.before(conceivedDate) {
			return fmt.Errorf("%w: date_of_death must not precede conceived_at_sim", ErrInvalidArgument)
		}
	}

	simDate := simDateFromTimeUTC(in.SimTime.UTC())
	switch in.LifecycleState {
	case LifecycleAlive:
		if in.DateOfBirth == nil {
			return fmt.Errorf("%w: ALIVE character requires date_of_birth", ErrInvalidArgument)
		}
	case LifecycleDeceased:
		if in.DateOfDeath == nil {
			return fmt.Errorf("%w: DECEASED character requires date_of_death", ErrInvalidArgument)
		}
	case LifecycleConceived, LifecycleGestating:
		if in.DateOfBirth != nil && !simDate.before(*in.DateOfBirth) {
			return fmt.Errorf("%w: %s character cannot have date_of_birth on or before sim_tick", ErrInvalidArgument, in.LifecycleState)
		}
	}
	return nil
}

func validateMeasurements(in WeightInput) error {
	if in.RecordedWeightKG != nil {
		w := *in.RecordedWeightKG
		if math.IsNaN(w) || math.IsInf(w, 0) || w < minPhysiologicalWeightKG || w > maxPhysiologicalWeightKG {
			return fmt.Errorf("%w: anthropometrics.weight_kg %.2f must be finite in [%.1f, %.0f] kg",
				ErrInvalidArgument, w, minPhysiologicalWeightKG, maxPhysiologicalWeightKG)
		}
	}
	if in.RecordedHeightCM != nil {
		h := *in.RecordedHeightCM
		if math.IsNaN(h) || math.IsInf(h, 0) || h < minPhysiologicalHeightCM || h > maxPhysiologicalHeightCM {
			return fmt.Errorf("%w: anthropometrics.height_cm %.2f must be finite in [%.0f, %.0f] cm",
				ErrInvalidArgument, h, minPhysiologicalHeightCM, maxPhysiologicalHeightCM)
		}
	}
	return nil
}

func validateObstetricInputs(in WeightInput) error {
	if in.ActivePregnancy != nil {
		if err := validatePregnancyContext("active_pregnancy", *in.ActivePregnancy); err != nil {
			return err
		}
	}
	for i, p := range in.ObstetricHistory {
		if err := validatePregnancyContext(fmt.Sprintf("obstetric_history[%d]", i), p); err != nil {
			return err
		}
	}
	return nil
}

func validatePregnancyContext(field string, p PregnancyContext) error {
	if p.StartedAtSim.IsZero() {
		return fmt.Errorf("%w: %s.started_at_sim must be set", ErrInvalidArgument, field)
	}
	if err := validatePregnancyEnums(field, p.Outcome, p.LossStage); err != nil {
		return err
	}
	if err := validatePregnancyTimestamps(field, p); err != nil {
		return err
	}
	return nil
}

func validatePregnancyEnums(field string, outcome PregnancyOutcome, stage PrenatalLossStage) error {
	switch outcome {
	case "", PregnancyOutcomeOngoing, PregnancyOutcomeLiveBirth, PregnancyOutcomePrenatalLoss:
	default:
		return fmt.Errorf("%w: %s unsupported outcome %q", ErrInvalidArgument, field, outcome)
	}
	switch stage {
	case "", PrenatalLossPreImplantation, PrenatalLossEarlyMiscarriage, PrenatalLossLateMiscarriage, PrenatalLossStillbirth:
	default:
		return fmt.Errorf("%w: %s unsupported loss_stage %q", ErrInvalidArgument, field, stage)
	}
	return nil
}

func validatePregnancyTimestamps(field string, p PregnancyContext) error {
	start := p.StartedAtSim.UTC()
	if p.ResolvedAtSim != nil {
		if p.ResolvedAtSim.IsZero() {
			return fmt.Errorf("%w: %s.resolved_at_sim must not be zero when provided", ErrInvalidArgument, field)
		}
		if p.ResolvedAtSim.UTC().Before(start) {
			return fmt.Errorf("%w: %s.resolved_at_sim must not precede started_at_sim", ErrInvalidArgument, field)
		}
	}
	if p.RecoveryEndSim != nil {
		if p.RecoveryEndSim.IsZero() {
			return fmt.Errorf("%w: %s.recovery_end_sim must not be zero when provided", ErrInvalidArgument, field)
		}
		if p.RecoveryEndSim.UTC().Before(start) {
			return fmt.Errorf("%w: %s.recovery_end_sim must not precede started_at_sim", ErrInvalidArgument, field)
		}
		if p.ResolvedAtSim != nil && p.RecoveryEndSim.UTC().Before(p.ResolvedAtSim.UTC()) {
			return fmt.Errorf("%w: %s.recovery_end_sim must not precede resolved_at_sim", ErrInvalidArgument, field)
		}
	}
	return nil
}

func validateWeightAdjustmentInput(adj *WeightAdjustmentInput, dob *SimDate) error {
	if adj == nil {
		return nil
	}
	if adj.AdjustedAtSim.IsZero() {
		return fmt.Errorf("%w: weight_adjustment.adjusted_at_sim must be set", ErrInvalidArgument)
	}
	if dob != nil && simDateFromTimeUTC(adj.AdjustedAtSim).before(*dob) {
		return fmt.Errorf("%w: weight_adjustment.adjusted_at_sim must not precede date_of_birth", ErrInvalidArgument)
	}
	if err := validateWeightValue("weight_adjustment.previous_weight_kg", adj.PreviousWeightKG); err != nil {
		return err
	}
	if err := validateWeightValue("weight_adjustment.new_weight_kg", adj.NewWeightKG); err != nil {
		return err
	}
	if adj.OriginSimulationMode != "" && adj.OriginSimulationMode != SimulationModeLivePrimary {
		return fmt.Errorf("%w: weight_adjustment origin_simulation_mode %q is forbidden (must be LIVE_PRIMARY)", ErrInvalidArgument, adj.OriginSimulationMode)
	}
	if cs := strings.TrimSpace(adj.ChangeSource); cs != "" && cs != WeightAdjustmentChangeSource {
		return fmt.Errorf("%w: weight_adjustment change_source %q must be %s", ErrInvalidArgument, cs, WeightAdjustmentChangeSource)
	}
	if adj.AdjustmentCount < 0 {
		return fmt.Errorf("%w: weight_adjustment adjustment_count must be non-negative", ErrInvalidArgument)
	}
	return validateSafeReason(adj.Reason)
}

func validateWeightValue(field string, w float64) error {
	if math.IsNaN(w) || math.IsInf(w, 0) || w < minPhysiologicalWeightKG || w > maxPhysiologicalWeightKG {
		return fmt.Errorf("%w: %s %.2f must be finite in [%.1f, %.0f] kg",
			ErrInvalidArgument, field, w, minPhysiologicalWeightKG, maxPhysiologicalWeightKG)
	}
	return nil
}

func validateSafeReason(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	if utf8.RuneCountInString(trimmed) > maxAdjustmentReasonRunes {
		return fmt.Errorf("%w: weight_adjustment.reason exceeds %d characters", ErrInvalidArgument, maxAdjustmentReasonRunes)
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return fmt.Errorf("%w: weight_adjustment.reason contains invalid control characters", ErrInvalidArgument)
		}
	}
	return nil
}

func validateDependencyBounds(ageDep *BiologicalAgeDependency, heightDep *HeightDependency) error {
	if ageDep != nil {
		if err := validateAgeDependencyBounds(ageDep); err != nil {
			return err
		}
	}
	if heightDep != nil && heightDep.HeightCM != nil {
		h := *heightDep.HeightCM
		if math.IsNaN(h) || math.IsInf(h, 0) || h < minPhysiologicalHeightCM || h > maxPhysiologicalHeightCM {
			return fmt.Errorf("%w: attr-height height_cm %.2f must be finite in [%.0f, %.0f] cm",
				ErrInvalidArgument, h, minPhysiologicalHeightCM, maxPhysiologicalHeightCM)
		}
	}
	return nil
}

func validateAgeDependencyBounds(dep *BiologicalAgeDependency) error {
	if dep.DevelopmentalStage != "" {
		switch dep.DevelopmentalStage {
		case StageUnspecified, StagePrenatal, StageNewborn, StageInfant, StageChild, StageAdolescent, StageAdult, StageElder:
		default:
			return fmt.Errorf("%w: attr-biological-age unsupported developmental_stage %q", ErrInvalidArgument, dep.DevelopmentalStage)
		}
	}
	if dep.AgeYearsDecimal != nil {
		a := *dep.AgeYearsDecimal
		if math.IsNaN(a) || math.IsInf(a, 0) || a < 0 || a > maxDependencyAgeYears {
			return fmt.Errorf("%w: attr-biological-age age_years_decimal %.4f must be finite in [0, %.0f]",
				ErrInvalidArgument, a, maxDependencyAgeYears)
		}
	}
	if dep.EffectiveLifecycleState != "" {
		switch dep.EffectiveLifecycleState {
		case LifecycleUnconceived, LifecycleConceived, LifecycleGestating, LifecycleAlive, LifecycleDeceased:
		default:
			return fmt.Errorf("%w: attr-biological-age unsupported effective_lifecycle_state %q",
				ErrInvalidArgument, dep.EffectiveLifecycleState)
		}
	}
	return nil
}

func validateUnconceivedDependency(dep *BiologicalAgeDependency) error {
	if dep == nil {
		return nil
	}
	if dep.IsBorn != nil && *dep.IsBorn {
		return fmt.Errorf("%w: attr-biological-age is_born=true contradicts unconceived character", ErrInvalidArgument)
	}
	if dep.DevelopmentalStage != "" && dep.DevelopmentalStage != StageUnspecified {
		return fmt.Errorf("%w: attr-biological-age stage %q contradicts unconceived character", ErrInvalidArgument, dep.DevelopmentalStage)
	}
	if dep.EffectiveLifecycleState != "" && dep.EffectiveLifecycleState != LifecycleUnconceived {
		return fmt.Errorf("%w: attr-biological-age effective_lifecycle_state %q contradicts unconceived character", ErrInvalidArgument, dep.EffectiveLifecycleState)
	}
	return nil
}

func validatePrenatalDependency(dep *BiologicalAgeDependency, isLoss bool) error {
	if dep == nil {
		return nil
	}
	if dep.IsBorn != nil && *dep.IsBorn {
		return fmt.Errorf("%w: attr-biological-age is_born=true contradicts prenatal character", ErrInvalidArgument)
	}
	if dep.DevelopmentalStage != "" && dep.DevelopmentalStage != StagePrenatal {
		return fmt.Errorf("%w: attr-biological-age stage %q contradicts prenatal character", ErrInvalidArgument, dep.DevelopmentalStage)
	}
	if dep.IsPrenatalLoss != nil && *dep.IsPrenatalLoss != isLoss {
		return fmt.Errorf("%w: attr-biological-age is_prenatal_loss=%v contradicts snapshot prenatal state", ErrInvalidArgument, *dep.IsPrenatalLoss)
	}
	if dep.EffectiveLifecycleState != "" {
		if isLoss && dep.EffectiveLifecycleState != LifecycleDeceased {
			return fmt.Errorf("%w: attr-biological-age effective_lifecycle_state %q contradicts prenatal loss", ErrInvalidArgument, dep.EffectiveLifecycleState)
		}
		if !isLoss && dep.EffectiveLifecycleState != LifecycleConceived && dep.EffectiveLifecycleState != LifecycleGestating {
			return fmt.Errorf("%w: attr-biological-age effective_lifecycle_state %q contradicts ongoing prenatal state", ErrInvalidArgument, dep.EffectiveLifecycleState)
		}
	}
	return nil
}

func resolveBiologicalAge(
	snapStage DevelopmentalStage,
	snapAgeDecimal float64,
	isDeceased bool,
	dep *BiologicalAgeDependency,
) (DevelopmentalStage, float64, AgeSource, error) {
	if dep == nil {
		return snapStage, snapAgeDecimal, AgeSourceSnapshotIdentity, nil
	}
	if err := checkBornDependencyFlags(dep, isDeceased); err != nil {
		return "", 0, "", err
	}

	stage := snapStage
	if dep.DevelopmentalStage != "" {
		if dep.DevelopmentalStage == StagePrenatal || dep.DevelopmentalStage == StageUnspecified {
			return "", 0, "", fmt.Errorf("%w: attr-biological-age stage %q contradicts born character", ErrInvalidArgument, dep.DevelopmentalStage)
		}
		if dep.DevelopmentalStage != snapStage {
			return "", 0, "", fmt.Errorf("%w: attr-biological-age stage %q contradicts snapshot stage %q", ErrInvalidArgument, dep.DevelopmentalStage, snapStage)
		}
		stage = dep.DevelopmentalStage
	}

	ageDecimal := snapAgeDecimal
	if dep.AgeYearsDecimal != nil {
		if math.Abs(*dep.AgeYearsDecimal-snapAgeDecimal) > ageConsistencyTolYears {
			return "", 0, "", fmt.Errorf("%w: attr-biological-age age_years_decimal %.4f diverges from snapshot age %.4f",
				ErrInvalidArgument, *dep.AgeYearsDecimal, snapAgeDecimal)
		}
		ageDecimal = *dep.AgeYearsDecimal
	}

	return stage, ageDecimal, AgeSourceDependencyBiologicalAge, nil
}

func checkBornDependencyFlags(dep *BiologicalAgeDependency, isDeceased bool) error {
	if dep.IsBorn != nil && !*dep.IsBorn {
		return fmt.Errorf("%w: attr-biological-age is_born=false contradicts born character", ErrInvalidArgument)
	}
	if dep.IsPrenatalLoss != nil && *dep.IsPrenatalLoss {
		return fmt.Errorf("%w: attr-biological-age is_prenatal_loss=true contradicts born character", ErrInvalidArgument)
	}
	if dep.IsDeceased != nil && *dep.IsDeceased != isDeceased {
		return fmt.Errorf("%w: attr-biological-age is_deceased=%v contradicts snapshot deceased=%v", ErrInvalidArgument, *dep.IsDeceased, isDeceased)
	}
	if dep.EffectiveLifecycleState != "" {
		wantState := LifecycleAlive
		if isDeceased {
			wantState = LifecycleDeceased
		}
		if dep.EffectiveLifecycleState != wantState {
			return fmt.Errorf("%w: attr-biological-age effective_lifecycle_state %q contradicts snapshot lifecycle %q",
				ErrInvalidArgument, dep.EffectiveLifecycleState, wantState)
		}
	}
	return nil
}

func normalizeDiscoveryMode(mode DiscoveryMode) DiscoveryMode {
	if mode == "" {
		return DiscoveryModeRealisticFog
	}
	return mode
}

func resolveSimulationMode(mode SimulationMode, isImmutableReplay bool) SimulationMode {
	if isImmutableReplay || mode == SimulationModeReplayImmutable {
		return SimulationModeReplayImmutable
	}
	return SimulationModeLivePrimary
}

func maskFutureDate(d *SimDate, simDate SimDate) *SimDate {
	if d == nil || simDate.before(*d) {
		return nil
	}
	cp := *d
	return &cp
}

func classifyDevelopmentalStage(years int, totalDays int64) DevelopmentalStage {
	switch {
	case totalDays < newbornMaxDays:
		return StageNewborn
	case years < childMinYears:
		return StageInfant
	case years < adolescentMinYears:
		return StageChild
	case years < adultMinYears:
		return StageAdolescent
	case years < elderMinYears:
		return StageAdult
	default:
		return StageElder
	}
}

func classifyWeightBand(percentile float64) WeightBand {
	switch {
	case percentile < weightVeryLowMaxPct:
		return WeightBandVeryLow
	case percentile < weightLowMaxPct:
		return WeightBandLow
	case percentile <= weightAverageMaxPct:
		return WeightBandAverage
	case percentile <= weightHighMaxPct:
		return WeightBandHigh
	default:
		return WeightBandVeryHigh
	}
}

func buildConfidenceOrRange(
	gender Gender,
	stage DevelopmentalStage,
	p5KG, p95KG float64,
	heightCalibrated bool,
	gest *GestationalWeightContext,
) string {
	refLabel := "P5–P95"
	if heightCalibrated {
		refLabel = "BMI 18.5–24.9"
	}
	base := fmt.Sprintf("%.1f–%.1f kg (%s, %s %s)", p5KG, p95KG, refLabel, stageTitle(stage), genderTitle(gender))
	if gest == nil {
		return base
	}
	switch gest.ObstetricPhase {
	case WeightPhaseGestationalGain:
		return fmt.Sprintf("%s; IOM gestational gain +%.1f–%.1f kg (Wk %.1f)",
			base, gest.ExpectedGainMinKG, gest.ExpectedGainMaxKG, gest.GestationalWeeks)
	case WeightPhasePostpartumRecovery:
		return fmt.Sprintf("%s; postpartum recovery +%.1f kg residual (%.0f%% recovered)",
			base, gest.GestationalDeltaKG, gest.RecoveryProgressPct)
	case WeightPhasePostLossRecovery:
		return fmt.Sprintf("%s; post-loss recovery +%.1f kg residual (%.0f%% recovered)",
			base, gest.GestationalDeltaKG, gest.RecoveryProgressPct)
	default:
		return base
	}
}

func buildBornWeightSummary(
	gender Gender,
	stage DevelopmentalStage,
	band WeightBand,
	weightKG, percentile float64,
	isDeceased bool,
	lockState WeightLockState,
	gest *GestationalWeightContext,
	adj *WeightAdjustmentMarker,
) string {
	var parts []string
	if isDeceased {
		parts = append(parts, fmt.Sprintf(
			"Final body mass at death (%s %s): %.1f kg (%.1fth percentile, %s); permanently sealed at death",
			stageTitle(stage), genderLower(gender), weightKG, percentile, weightBandLabel(band),
		))
	} else {
		parts = append(parts, fmt.Sprintf(
			"%s %s body mass %.1f kg (%.1fth percentile, %s)",
			stageTitle(stage), genderLower(gender), weightKG, percentile, weightBandLabel(band),
		))
	}

	if gest != nil {
		parts = append(parts, formatGestationalSummaryFragment(gest))
	}
	if adj != nil {
		parts = append(parts, formatAdjustmentSummaryFragment(adj))
	}
	if lockFrag := formatLockSummaryFragment(lockState); lockFrag != "" {
		parts = append(parts, lockFrag)
	}

	return strings.Join(parts, "; ") + "."
}

func formatGestationalSummaryFragment(gest *GestationalWeightContext) string {
	switch gest.ObstetricPhase {
	case WeightPhaseGestationalGain:
		gestLabel := "gestational delta"
		if gest.IsMultipleGestation {
			gestLabel = "multiple-gestation delta"
		}
		return fmt.Sprintf("+%.1f kg %s (Trimester %d, Wk %.1f)",
			gest.GestationalDeltaKG, gestLabel, gest.Trimester, gest.GestationalWeeks)
	case WeightPhasePostpartumRecovery:
		return fmt.Sprintf("+%.1f kg residual postpartum recovery mass (%.0f%% recovered)",
			gest.GestationalDeltaKG, gest.RecoveryProgressPct)
	case WeightPhasePostLossRecovery:
		return fmt.Sprintf("+%.1f kg residual post-loss recovery mass (%.0f%% recovered)",
			gest.GestationalDeltaKG, gest.RecoveryProgressPct)
	default:
		return ""
	}
}

func formatAdjustmentSummaryFragment(adj *WeightAdjustmentMarker) string {
	status := "audited LIVE_PRIMARY GM weight adjustment"
	if adj.SupersededByLaterTick {
		status = "historical LIVE_PRIMARY GM weight adjustment"
	}
	return fmt.Sprintf("%s (%s kg)", status, formatSignedWeight(adj.DeltaKG))
}

func formatLockSummaryFragment(lockState WeightLockState) string {
	switch lockState {
	case LockStateReplayImmutableSealed:
		return "REPLAY_IMMUTABLE (manual adjustments locked)"
	case LockStateReplayImmutablePregnancyMutable:
		return "REPLAY_IMMUTABLE (manual adjustments locked; §2.8.3 pregnancy write window active)"
	default:
		return ""
	}
}

func formatSignedWeight(v float64) string {
	if v > 0 {
		return fmt.Sprintf("+%.1f", v)
	}
	return fmt.Sprintf("%.1f", v)
}

func weightBandLabel(band WeightBand) string {
	switch band {
	case WeightBandVeryLow:
		return "very low for reference"
	case WeightBandLow:
		return "low for reference"
	case WeightBandAverage:
		return "average"
	case WeightBandHigh:
		return "high for reference"
	case WeightBandVeryHigh:
		return "very high for reference"
	default:
		return "average"
	}
}

func stageTitle(stage DevelopmentalStage) string {
	switch stage {
	case StagePrenatal:
		return "Prenatal"
	case StageNewborn:
		return "Newborn"
	case StageInfant:
		return "Infant"
	case StageChild:
		return "Child"
	case StageAdolescent:
		return "Adolescent"
	case StageAdult:
		return "Adult"
	case StageElder:
		return "Elder"
	default:
		return "Unspecified"
	}
}

func genderTitle(g Gender) string {
	if g == GenderFemale {
		return "Female"
	}
	return "Male"
}

func genderLower(g Gender) string {
	if g == GenderFemale {
		return "female"
	}
	return "male"
}

func calendarDiff(start, end SimDate) (years, months, days int, totalDays int64) {
	totalDays = end.daysSinceEpoch() - start.daysSinceEpoch()

	years = end.Year - start.Year
	if end.Month < start.Month || (end.Month == start.Month && end.Day < start.Day) {
		years--
	}

	months = end.Month - start.Month
	if end.Day < start.Day {
		months--
	}
	if months < 0 {
		months += 12
	}

	anchor := anniversaryMonthDate(start, years, months)
	days = int(end.daysSinceEpoch() - anchor.daysSinceEpoch())
	return years, months, days, totalDays
}

func anniversaryMonthDate(start SimDate, addYears, addMonths int) SimDate {
	totalMonths := (start.Month - 1) + addMonths
	ay := start.Year + addYears + totalMonths/12
	am := totalMonths%12 + 1

	if start.Day <= daysInMonth(ay, am) {
		return SimDate{Year: ay, Month: am, Day: start.Day}
	}

	am++
	if am > 12 {
		am = 1
		ay++
	}
	return SimDate{Year: ay, Month: am, Day: 1}
}

func decimalAgeYears(dob, refDate SimDate, completedYears int) float64 {
	lastBirthday := anniversaryMonthDate(dob, completedYears, 0)
	nextBirthday := anniversaryMonthDate(dob, completedYears+1, 0)

	yearSpan := nextBirthday.daysSinceEpoch() - lastBirthday.daysSinceEpoch()
	if yearSpan <= 0 {
		return float64(completedYears)
	}
	elapsed := refDate.daysSinceEpoch() - lastBirthday.daysSinceEpoch()
	frac := float64(elapsed) / float64(yearSpan)
	return float64(completedYears) + math.Round(frac*decimalScale)/decimalScale
}

func isLeapYear(year int) bool {
	return (year%4 == 0 && year%100 != 0) || year%400 == 0
}

func daysInMonth(year, month int) int {
	switch month {
	case 4, 6, 9, 11:
		return 30
	case 2:
		if isLeapYear(year) {
			return 29
		}
		return 28
	default:
		return 31
	}
}

func normalizeZero(v float64) float64 {
	if v == 0 {
		return 0
	}
	return v
}

func round1(v float64) float64 { return normalizeZero(math.Round(v*10) / 10) }
func round2(v float64) float64 { return normalizeZero(math.Round(v*100) / 100) }
