// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	// AttributeKey is the canonical calculator slug registered in
	// sheet-aggregator and DependencyAttributeValue (Concept §4.3).
	AttributeKey = "attr-waking-heart-rate"

	// DisplayName is the user-visible character sheet label for waking heart rate.
	DisplayName = "Waking Heart Rate"

	// UnitBPM is the canonical clinical unit for resting waking heart rate.
	UnitBPM = "bpm"

	// SchemaVersion identifies the attribute calculation contract schema version.
	SchemaVersion = "v1"

	newbornMaxDays     = 28
	childMinYears      = 2
	adolescentMinYears = 12
	adultMinYears      = 18
	elderMinYears      = 65

	minCalendarYear = 1
	maxCalendarYear = 9999
	secondsPerDay   = 86400
	decimalScale    = 10000

	minWakingHRBPM     = 30.0
	maxWakingHRBPM     = 220.0
	maxWeeklyCardioMin = 1800
	maxSustainedWeeks  = 5200
	maxDepAgeYears     = 200.0
	ageConsistencyTol  = 0.02

	sustainedAdaptationWeeks = 4
	strongConsistencyPct     = 70.0
	enduranceWeeklyMinFloor  = 240
	moderateWeeklyMinFloor   = 150

	defaultPostpartumRecoveryDays = 42.0
	defaultPostLossRecoveryDays   = 21.0
)

// Gender represents immutable biological sex determined at conception or founder generation.
type Gender string

const (
	// GenderFemale represents a biological XX female character.
	GenderFemale Gender = "FEMALE"

	// GenderMale represents a biological XY male character.
	GenderMale Gender = "MALE"
)

// LifecycleState mirrors princesspink.character.v1.LifecycleState plus unconceived guard state.
type LifecycleState string

const (
	// LifecycleUnconceived indicates sim_tick precedes conceived_at_sim.
	LifecycleUnconceived LifecycleState = "UNCONCEIVED"

	// LifecycleConceived indicates early pre-implantation or subclinical conception.
	LifecycleConceived LifecycleState = "CONCEIVED"

	// LifecycleGestating indicates ongoing gestation prior to birth.
	LifecycleGestating LifecycleState = "GESTATING"

	// LifecycleAlive indicates a born living character.
	LifecycleAlive LifecycleState = "ALIVE"

	// LifecycleDeceased indicates post-birth natural mortality or prenatal loss.
	LifecycleDeceased LifecycleState = "DECEASED"
)

// DiscoveryMode governs REALISTIC_FOG anti-spoiler filtering vs. CLINICAL_TRANSPARENT visibility.
type DiscoveryMode string

const (
	// DiscoveryModeRealisticFog conceals unconfirmed conceptions, pre-implantation
	// losses, and unconfirmed gestational HR attribution for non-GM views.
	DiscoveryModeRealisticFog DiscoveryMode = "REALISTIC_FOG"

	// DiscoveryModeClinicalTransparent reveals full underlying clinical physiology.
	DiscoveryModeClinicalTransparent DiscoveryMode = "CLINICAL_TRANSPARENT"
)

// SimulationMode reflects LIVE_PRIMARY mutability vs. REPLAY_IMMUTABLE sealing.
type SimulationMode string

const (
	// SimulationModeLivePrimary indicates active forward simulation where RP lifestyle
	// updates and bounded GM adjustments may adapt resting heart rate.
	SimulationModeLivePrimary SimulationMode = "LIVE_PRIMARY"

	// SimulationModeReplayImmutable indicates read-only point-in-time replay where
	// non-pregnancy baseline history is sealed and only §2.8.3 reappearance pregnancies
	// may write allow-listed maternal hemodynamic transitions.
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

// AgeSource records whether biological age and developmental stage came from
// upstream attr-biological-age or snapshot identity dates.
type AgeSource string

const (
	// AgeSourceSnapshotIdentity indicates age was computed from snapshot identity dates.
	AgeSourceSnapshotIdentity AgeSource = "SNAPSHOT_IDENTITY"

	// AgeSourceDependencyBiologicalAge indicates age came from upstream attr-biological-age.
	AgeSourceDependencyBiologicalAge AgeSource = "DEPENDENCY_BIOLOGICAL_AGE"
)

// HeartHealth classifies cardiovascular conditioning across PrincessPink's
// four canonical clinical tiers (Concept §2.4, types.proto).
type HeartHealth string

const (
	// HeartHealthIll indicates compromised or burdened cardiovascular function.
	HeartHealthIll HeartHealth = "ILL"

	// HeartHealthHealthyNotSporty indicates clinically healthy heart function
	// without regular aerobic conditioning.
	HeartHealthHealthyNotSporty HeartHealth = "HEALTHY_NOT_SPORTY"

	// HeartHealthHealthyNormal indicates balanced everyday cardiovascular fitness.
	HeartHealthHealthyNormal HeartHealth = "HEALTHY_NORMAL"

	// HeartHealthHealthySporty indicates well-conditioned athletic aerobic fitness.
	HeartHealthHealthySporty HeartHealth = "HEALTHY_SPORTY"
)

// HeartHealthSource records how the calibrating heart_health tier was resolved.
type HeartHealthSource string

const (
	// HeartHealthSourceNone indicates waking heart rate is not applicable.
	HeartHealthSourceNone HeartHealthSource = "NONE"

	// HeartHealthSourceCanonicalProfile indicates heart_health came directly from
	// CHARACTER_HEALTH_PROFILE at sim_tick.
	HeartHealthSourceCanonicalProfile HeartHealthSource = "CANONICAL_PROFILE"

	// HeartHealthSourceDependency indicates heart_health came from upstream
	// services/attr-heart-health via DependencyAttributeValue.
	HeartHealthSourceDependency HeartHealthSource = "DEPENDENCY_HEART_HEALTH"

	// HeartHealthSourceInferredFromBPM indicates heart_health was inferred from
	// the recorded waking_heart_rate_bpm when neither snapshot nor upstream
	// dependency specified a tier.
	HeartHealthSourceInferredFromBPM HeartHealthSource = "INFERRED_FROM_BPM"

	// HeartHealthSourceBaselineDefault indicates default HEALTHY_NORMAL calibration
	// when no heart_health or waking_heart_rate_bpm signal was recorded.
	HeartHealthSourceBaselineDefault HeartHealthSource = "BASELINE_DEFAULT"
)

// WakingHRSource identifies how waking_heart_rate_bpm was produced at sim_tick.
type WakingHRSource string

const (
	// WakingHRSourceNone indicates waking heart rate is not applicable.
	WakingHRSourceNone WakingHRSource = "NONE"

	// WakingHRSourceCanonicalProfile indicates waking_heart_rate_bpm came directly
	// from CHARACTER_HEALTH_PROFILE at sim_tick.
	WakingHRSourceCanonicalProfile WakingHRSource = "CANONICAL_PROFILE"

	// WakingHRSourceLifecycleTrajectory indicates waking_heart_rate_bpm was
	// derived deterministically from the versioned lifecycle trajectory model
	// because CHARACTER_HEALTH_PROFILE lacked a usable reading at sim_tick.
	WakingHRSourceLifecycleTrajectory WakingHRSource = "LIFECYCLE_TRAJECTORY"
)

// WakingHRLockState reflects LIVE_PRIMARY mutability vs. REPLAY_IMMUTABLE and
// post-mortality sealing rules (Concept §2.4, §2.8).
type WakingHRLockState string

const (
	// LockStateNotApplicable indicates an unconceived or prenatal character.
	LockStateNotApplicable WakingHRLockState = "NOT_APPLICABLE"

	// LockStateLivePrimaryMutable indicates active LIVE_PRIMARY simulation where
	// lifestyle conditioning and bounded GM adjustments may adapt waking HR.
	LockStateLivePrimaryMutable WakingHRLockState = "LIVE_PRIMARY_MUTABLE"

	// LockStateReplayImmutablePregnancyMutable indicates a REPLAY_IMMUTABLE female
	// inside an observable §2.8.3 reappearance pregnancy/recovery window where
	// allow-listed gestational waking_heart_rate_bpm updates remain active.
	LockStateReplayImmutablePregnancyMutable WakingHRLockState = "REPLAY_IMMUTABLE_PREGNANCY_MUTABLE"

	// LockStateReplayImmutableSealed indicates a REPLAY_IMMUTABLE character outside
	// any observable reappearance pregnancy window.
	LockStateReplayImmutableSealed WakingHRLockState = "REPLAY_IMMUTABLE_SEALED"

	// LockStateDeceasedSealed indicates a post-birth deceased character capped at date_of_death.
	LockStateDeceasedSealed WakingHRLockState = "DECEASED_SEALED"
)

// BandConcordance classifies how observed waking_heart_rate_bpm compares with
// the character's effective calibrated reference band.
type BandConcordance string

const (
	// BandConcordanceNotApplicable indicates an unconceived or prenatal character.
	BandConcordanceNotApplicable BandConcordance = "NOT_APPLICABLE"

	// BandConcordanceAligned indicates waking HR falls inside the expected band.
	BandConcordanceAligned BandConcordance = "ALIGNED"

	// BandConcordanceAlignedGestational indicates waking HR falls inside the
	// clinically revealed pregnancy-adjusted reference band (+10-20 bpm).
	BandConcordanceAlignedGestational BandConcordance = "ALIGNED_GESTATIONAL"

	// BandConcordanceBelowExpected indicates waking HR lies below the lower bound
	// of the expected calibrated reference band.
	BandConcordanceBelowExpected BandConcordance = "BELOW_EXPECTED_BAND"

	// BandConcordanceAboveExpected indicates waking HR exceeds the upper bound of
	// the expected calibrated reference band.
	BandConcordanceAboveExpected BandConcordance = "ABOVE_EXPECTED_BAND"

	// BandConcordanceUnstableIllElevated indicates an ILL baseline with elevated
	// or unstable resting heart rate requiring clinical monitoring.
	BandConcordanceUnstableIllElevated BandConcordance = "UNSTABLE_ILL_ELEVATED"
)

// HeartHealthBandMatch classifies which physiological resting HR band the
// non-pregnant waking heart rate corresponds to.
type HeartHealthBandMatch string

const (
	// BandMatchNotApplicable indicates an unconceived or prenatal character.
	BandMatchNotApplicable HeartHealthBandMatch = "NOT_APPLICABLE"

	// BandMatchAthleticBradycardic indicates adult/elder resting HR below the
	// athletic band lower bound (<45 bpm adult, <50 bpm elder).
	BandMatchAthleticBradycardic HeartHealthBandMatch = "ATHLETIC_BRADYCARDIC"

	// BandMatchHealthySporty indicates adult (45-59 bpm) or elder (50-64 bpm) sporty band.
	BandMatchHealthySporty HeartHealthBandMatch = "HEALTHY_SPORTY_BAND"

	// BandMatchHealthyNormal indicates adult (60-74 bpm) or elder (64-78 bpm) normal band.
	BandMatchHealthyNormal HeartHealthBandMatch = "HEALTHY_NORMAL_BAND"

	// BandMatchHealthyNotSporty indicates adult (75-90 bpm) or elder (78-92 bpm) non-sporty band.
	BandMatchHealthyNotSporty HeartHealthBandMatch = "HEALTHY_NOT_SPORTY_BAND"

	// BandMatchIllElevated indicates adult (>90 bpm) or elder (>92 bpm) elevated/unstable band.
	BandMatchIllElevated HeartHealthBandMatch = "ILL_ELEVATED_BAND"

	// BandMatchBelowAgeStage indicates pediatric/adolescent HR below the age-stage band.
	BandMatchBelowAgeStage HeartHealthBandMatch = "BELOW_AGE_STAGE_BAND"

	// BandMatchWithinAgeStage indicates pediatric/adolescent HR within the age-stage band.
	BandMatchWithinAgeStage HeartHealthBandMatch = "WITHIN_AGE_STAGE_BAND"

	// BandMatchAboveAgeStage indicates pediatric/adolescent HR above the age-stage band.
	BandMatchAboveAgeStage HeartHealthBandMatch = "ABOVE_AGE_STAGE_BAND"
)

// ConditioningTrend summarizes the directional waking heart rate trajectory
// driven by role-play conditioning, lifestyle load, development, or lock state.
type ConditioningTrend string

const (
	// ConditioningTrendHistoricalSealed indicates sealed REPLAY_IMMUTABLE or DECEASED history.
	ConditioningTrendHistoricalSealed ConditioningTrend = "HISTORICAL_SEALED"

	// ConditioningTrendDevelopmentalMaturation indicates newborn/infant natural maturation.
	ConditioningTrendDevelopmentalMaturation ConditioningTrend = "DEVELOPMENTAL_MATURATION"

	// ConditioningTrendClinicallyMonitored indicates ILL cardiovascular constraints.
	ConditioningTrendClinicallyMonitored ConditioningTrend = "CLINICALLY_MONITORED"

	// ConditioningTrendDecreasing indicates active aerobic RP conditioning lowering waking HR.
	ConditioningTrendDecreasing ConditioningTrend = "DECREASING"

	// ConditioningTrendStable indicates balanced maintenance or resting lifestyle equilibrium.
	ConditioningTrendStable ConditioningTrend = "STABLE"

	// ConditioningTrendIncreasing indicates deconditioning, sedentary habits, or sleep/stress burden elevating HR.
	ConditioningTrendIncreasing ConditioningTrend = "INCREASING"
)

// ObstetricPhase classifies active gestational or post-pregnancy hemodynamic states.
type ObstetricPhase string

const (
	// ObstetricPhaseGestation indicates active pregnancy with elevated plasma volume and cardiac output.
	ObstetricPhaseGestation ObstetricPhase = "GESTATION"

	// ObstetricPhasePostpartumRecovery indicates postpartum resting HR convergence back to baseline.
	ObstetricPhasePostpartumRecovery ObstetricPhase = "POSTPARTUM_RECOVERY"

	// ObstetricPhasePostLossRecovery indicates post-prenatal-loss resting HR convergence back to baseline.
	ObstetricPhasePostLossRecovery ObstetricPhase = "POST_LOSS_RECOVERY"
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

// PrenatalLossStage classifies gestational stages of natural prenatal loss.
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

// SleepRecoveryQuality classifies restorative sleep quality from CHARACTER_HEALTH_PROFILE.
type SleepRecoveryQuality string

const (
	// SleepRecoveryPoor indicates chronic sleep deficit elevating resting waking HR.
	SleepRecoveryPoor SleepRecoveryQuality = "POOR"

	// SleepRecoveryFair indicates mildly fragmented rest.
	SleepRecoveryFair SleepRecoveryQuality = "FAIR"

	// SleepRecoveryGood indicates healthy restorative sleep.
	SleepRecoveryGood SleepRecoveryQuality = "GOOD"

	// SleepRecoveryOptimal indicates deep restorative sleep consolidation.
	SleepRecoveryOptimal SleepRecoveryQuality = "OPTIMAL"
)

// StressLevel classifies HPA-axis allostatic strain from CHARACTER_HEALTH_PROFILE.
type StressLevel string

const (
	// StressLevelLow indicates low resting cortisol/allostatic strain.
	StressLevelLow StressLevel = "LOW"

	// StressLevelModerate indicates baseline everyday stress load.
	StressLevelModerate StressLevel = "MODERATE"

	// StressLevelElevated indicates heightened sympathetic tone elevating resting HR.
	StressLevelElevated StressLevel = "ELEVATED"

	// StressLevelHigh indicates high acute stress burden elevating resting HR.
	StressLevelHigh StressLevel = "HIGH"
)

// CardioTrainingLevel classifies active role-play aerobic conditioning intensity.
type CardioTrainingLevel string

const (
	// CardioTrainingSedentary indicates minimal or no structured aerobic activity.
	CardioTrainingSedentary CardioTrainingLevel = "SEDENTARY"

	// CardioTrainingLight indicates low-intensity recreational movement.
	CardioTrainingLight CardioTrainingLevel = "LIGHT"

	// CardioTrainingModerate indicates regular moderate aerobic conditioning.
	CardioTrainingModerate CardioTrainingLevel = "MODERATE"

	// CardioTrainingEndurance indicates structured high-volume endurance training.
	CardioTrainingEndurance CardioTrainingLevel = "ENDURANCE"

	// CardioTrainingIntense indicates high-intensity interval or competitive training.
	CardioTrainingIntense CardioTrainingLevel = "INTENSE"
)

// TrainingActivityStatus classifies lifecycle state of a role-play training regimen.
type TrainingActivityStatus string

const (
	// TrainingStatusActive indicates an ongoing training schedule.
	TrainingStatusActive TrainingActivityStatus = "ACTIVE"

	// TrainingStatusTapering indicates intentional pre-event volume reduction.
	TrainingStatusTapering TrainingActivityStatus = "TAPERING"

	// TrainingStatusResting indicates temporary restorative rest.
	TrainingStatusResting TrainingActivityStatus = "RESTING"

	// TrainingStatusDeconditioning indicates prolonged cessation drifting toward lower fitness.
	TrainingStatusDeconditioning TrainingActivityStatus = "DECONDITIONING"

	// TrainingStatusPaused indicates a suspended training schedule.
	TrainingStatusPaused TrainingActivityStatus = "PAUSED"
)

// SimDate represents an unambiguous simulated Gregorian calendar date (YYYY-MM-DD).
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

// HeartHealthDependency carries parsed upstream outputs from
// services/attr-heart-health (P2-14) supplied via DependencyAttributeValue.
type HeartHealthDependency struct {
	HeartHealth          HeartHealth
	TrainingHRTrend      string
	ExpectedMinBPM       int32
	ExpectedMaxBPM       int32
	TargetMidpointBPM    int32
	HasWakingHRGuidance  bool
	BaselineInstability  bool
	GestationalLoadShown bool
}

// HealthProfileInput carries the parsed point-in-time CHARACTER_HEALTH_PROFILE
// fields relevant to waking heart rate evaluation.
type HealthProfileInput struct {
	UpdatedAtSim         *time.Time
	WakingHeartRateBPM   *float64
	HeartHealth          HeartHealth
	SleepRecoveryQuality SleepRecoveryQuality
	StressLevel          StressLevel
}

// RolePlayTrainingInput carries active role-play cardio training state passed
// via optional rp-lifestyle-profile DependencyAttributeValue.
type RolePlayTrainingInput struct {
	UpdatedAtSim           *time.Time
	WeeklyCardioMinutes    *int
	TrainingConsistencyPct *float64
	SustainedWeeks         *int
	CardioTrainingLevel    CardioTrainingLevel
	ActivityStatus         TrainingActivityStatus
}

// PregnancyContext carries active pregnancy timing and visibility metadata
// relevant to female gestational heart rate elevation (+10-20 bpm).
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

// WakingHeartRateInput captures all deterministic domain inputs required by
// [CalculateWakingHeartRate].
type WakingHeartRateInput struct {
	SimTime                           time.Time
	ConceivedAtSim                    *time.Time
	DateOfBirth                       *SimDate
	DateOfDeath                       *SimDate
	BiologicalAge                     *BiologicalAgeDependency
	HeartHealthDep                    *HeartHealthDependency
	HealthProfile                     *HealthProfileInput
	TrainingState                     *RolePlayTrainingInput
	ActivePregnancy                   *PregnancyContext
	ActiveReappearancePregnancyID     string
	Gender                            Gender
	LifecycleState                    LifecycleState
	DiscoveryMode                     DiscoveryMode
	SimulationMode                    SimulationMode
	HasActiveViagra                   bool
	IsGMSupervisoryView               bool
	IsImmutableReplay                 bool
	FemaleCyclePhaseIndicatesPregnant bool
}

// GestationalElevationContext summarizes clinically observable gestational or
// recovery resting heart rate elevation (+10-20 bpm across pregnancy) strictly
// after REALISTIC_FOG verification.
type GestationalElevationContext struct {
	PregnancyID             string
	ObstetricPhase          ObstetricPhase
	Outcome                 PregnancyOutcome
	LossStage               PrenatalLossStage
	Narrative               string
	GestationalWeeks        float64
	EstimatedDeltaBPM       float64
	RecoveryProgressPct     float64
	Trimester               int32
	ExpectedElevationMinBPM int32
	ExpectedElevationMaxBPM int32
	IsMultipleGestation     bool
	IsClinicallyRecognized  bool
	IsReappearancePregnancy bool
}

// ConditioningTrendContext summarizes how role-play aerobic conditioning,
// sleep recovery, stress load, medications, and simulation lock state steer
// waking heart rate over simulated ticks.
type ConditioningTrendContext struct {
	LifestyleCues                 []string
	WeeklyCardioMinutes           *int
	TrainingConsistencyPct        *float64
	SustainedWeeks                *int
	Trend                         ConditioningTrend
	CardioTrainingLevel           CardioTrainingLevel
	ActivityStatus                TrainingActivityStatus
	Narrative                     string
	ProjectedDeltaBPM             float64
	LifestyleModifierBPM          float64
	DevelopmentalTrainingEligible bool
	HasActiveRPTraining           bool
}

// WakingHeartRateResult is the complete deterministic calculation output
// projected onto princesspink.attribute.v1.CalculateResponse.
type WakingHeartRateResult struct {
	GestationalElevation                 *GestationalElevationContext
	ConditioningTrend                    *ConditioningTrendContext
	AgeStageBand                         ReferenceBand
	CalibratedBand                       ReferenceBand
	EffectiveBand                        ReferenceBand
	FormattedValue                       string
	Unit                                 string
	ConfidenceOrRange                    string
	SummaryLine                          string
	BandInterpretation                   string
	DevelopmentalStage                   DevelopmentalStage
	EffectiveLifecycle                   LifecycleState
	Gender                               Gender
	AgeSource                            AgeSource
	HeartHealth                          HeartHealth
	HeartHealthSource                    HeartHealthSource
	WakingHRSource                       WakingHRSource
	BandConcordance                      BandConcordance
	HeartHealthBandMatch                 HeartHealthBandMatch
	DiscoveryMode                        DiscoveryMode
	SimulationMode                       SimulationMode
	LockState                            WakingHRLockState
	ReferenceDate                        SimDate
	WakingHeartRateBPM                   float64
	BaselineNonPregnantBPM               float64
	AgeYearsDecimal                      float64
	VitalityHRSubscore                   float64
	Applicable                           bool
	FogFiltered                          bool
	IsBorn                               bool
	IsDeceased                           bool
	IsPrenatalLoss                       bool
	IsImmutableReplay                    bool
	ProfileMissing                       bool
	WakingHRCappedAtDeath                bool
	RPTrainingMutable                    bool
	ReappearancePregnancyWriteWindowOpen bool
	GestationalElevationRevealed         bool
}

type evaluatedGestation struct {
	ctx              *GestationalElevationContext
	rawDeltaBPM      float64
	expectedMinDelta int32
	expectedMaxDelta int32
	isReappearance   bool
	observable       bool
	fogSuppressed    bool
}

// CalculateWakingHeartRate deterministically evaluates a character's resting
// waking heart rate (waking_heart_rate_bpm) alongside age-stage reference
// bands (newborn/infant 110-140 bpm, child 80-110 bpm, adolescent 65-85 bpm,
// adult heart_health-calibrated bands 45-59/60-74/75-90/elevated ILL, and
// elder late-life bands), REALISTIC_FOG-aware gestational elevation (+10-20
// bpm), and role-play conditioning trends (Concept §2.4, §2.8, §4.3).
func CalculateWakingHeartRate(in WakingHeartRateInput) (WakingHeartRateResult, error) {
	if err := validateWakingHeartRateInput(in); err != nil {
		return WakingHeartRateResult{}, err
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
		return buildPrenatalResult(in, discovery, simMode, isImmutableReplay, simDate, effectiveDOD)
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
		return WakingHeartRateResult{}, err
	}

	return computeBornWakingHeartRate(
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
	)
}

func buildUnconceivedResult(
	in WakingHeartRateInput,
	discovery DiscoveryMode,
	simMode SimulationMode,
	isImmutableReplay bool,
	simDate SimDate,
) (WakingHeartRateResult, error) {
	if err := validateUnconceivedDependency(in.BiologicalAge); err != nil {
		return WakingHeartRateResult{}, err
	}
	ageSrc := AgeSourceSnapshotIdentity
	if in.BiologicalAge != nil {
		ageSrc = AgeSourceDependencyBiologicalAge
	}
	return WakingHeartRateResult{
		FormattedValue:       "N/A",
		Unit:                 "",
		ConfidenceOrRange:    "Not Yet Conceived",
		SummaryLine:          "Waking heart rate is not applicable; character is not yet conceived at the requested simulation tick.",
		DevelopmentalStage:   StageUnspecified,
		EffectiveLifecycle:   LifecycleUnconceived,
		Gender:               in.Gender,
		AgeSource:            ageSrc,
		HeartHealthSource:    HeartHealthSourceNone,
		WakingHRSource:       WakingHRSourceNone,
		BandConcordance:      BandConcordanceNotApplicable,
		HeartHealthBandMatch: BandMatchNotApplicable,
		DiscoveryMode:        discovery,
		SimulationMode:       simMode,
		LockState:            LockStateNotApplicable,
		ReferenceDate:        simDate,
		Applicable:           false,
		IsImmutableReplay:    isImmutableReplay,
		ProfileMissing:       in.HealthProfile == nil,
	}, nil
}

func buildPrenatalResult(
	in WakingHeartRateInput,
	discovery DiscoveryMode,
	simMode SimulationMode,
	isImmutableReplay bool,
	simDate SimDate,
	effectiveDOD *SimDate,
) (WakingHeartRateResult, error) {
	isLoss := effectiveDOD != nil
	if err := validatePrenatalDependency(in.BiologicalAge, isLoss); err != nil {
		return WakingHeartRateResult{}, err
	}

	ageSrc := AgeSourceSnapshotIdentity
	if in.BiologicalAge != nil {
		ageSrc = AgeSourceDependencyBiologicalAge
	}

	if isLoss {
		return WakingHeartRateResult{
			FormattedValue:       "N/A",
			Unit:                 "",
			ConfidenceOrRange:    "Prenatal (Loss)",
			SummaryLine:          "Waking heart rate is not applicable; prenatal loss occurred prior to live birth.",
			DevelopmentalStage:   StagePrenatal,
			EffectiveLifecycle:   LifecycleDeceased,
			Gender:               in.Gender,
			AgeSource:            ageSrc,
			HeartHealthSource:    HeartHealthSourceNone,
			WakingHRSource:       WakingHRSourceNone,
			BandConcordance:      BandConcordanceNotApplicable,
			HeartHealthBandMatch: BandMatchNotApplicable,
			DiscoveryMode:        discovery,
			SimulationMode:       simMode,
			LockState:            LockStateNotApplicable,
			ReferenceDate:        *effectiveDOD,
			Applicable:           false,
			IsDeceased:           true,
			IsPrenatalLoss:       true,
			IsImmutableReplay:    isImmutableReplay,
			ProfileMissing:       in.HealthProfile == nil,
		}, nil
	}

	effState := LifecycleConceived
	if in.LifecycleState == LifecycleGestating {
		effState = LifecycleGestating
	}
	fogFiltered := effState == LifecycleConceived && discovery == DiscoveryModeRealisticFog && !in.IsGMSupervisoryView
	summary := "Waking heart rate is not applicable during prenatal gestation prior to birth."
	if fogFiltered {
		summary = "Waking heart rate is not applicable prior to birth."
	}

	return WakingHeartRateResult{
		FormattedValue:       "N/A",
		Unit:                 "",
		ConfidenceOrRange:    "Prenatal (Pre-birth)",
		SummaryLine:          summary,
		DevelopmentalStage:   StagePrenatal,
		EffectiveLifecycle:   effState,
		Gender:               in.Gender,
		AgeSource:            ageSrc,
		HeartHealthSource:    HeartHealthSourceNone,
		WakingHRSource:       WakingHRSourceNone,
		BandConcordance:      BandConcordanceNotApplicable,
		HeartHealthBandMatch: BandMatchNotApplicable,
		DiscoveryMode:        discovery,
		SimulationMode:       simMode,
		LockState:            LockStateNotApplicable,
		ReferenceDate:        simDate,
		Applicable:           false,
		FogFiltered:          fogFiltered,
		IsImmutableReplay:    isImmutableReplay,
		ProfileMissing:       in.HealthProfile == nil,
	}, nil
}

func computeBornWakingHeartRate(
	in WakingHeartRateInput,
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
) (WakingHeartRateResult, error) {
	revealClinical := discovery == DiscoveryModeClinicalTransparent || in.IsGMSupervisoryView

	// Defense-in-depth temporal isolation: ignore health or training snapshots
	// timestamped strictly after sim_tick so future updates never leak backward.
	usableProfile := maskFutureHealthProfile(in.HealthProfile, simTime)
	usableTraining := maskFutureTrainingState(in.TrainingState, simTime)
	profileMissing := usableProfile == nil || usableProfile.WakingHeartRateBPM == nil

	gest := evaluateGestationalElevation(in, simTime, isDeceased, revealClinical)

	tier, hhSource, err := resolveHeartHealthTier(stage, usableProfile, in.HeartHealthDep, gest)
	if err != nil {
		return WakingHeartRateResult{}, err
	}

	ageBand := ageStageReferenceBand(stage, tier)
	calBand := calibratedBandForStageAndTier(stage, tier)
	effBand := calBand
	var gestOut *GestationalElevationContext
	if gest.observable && gest.ctx != nil {
		gestOut = gest.ctx
		effBand = shiftReferenceBand(calBand, gest.expectedMinDelta, gest.expectedMaxDelta)
	}

	lifestyleModBPM, lifestyleCues := evaluateLifestyleModifiers(stage, in.Gender, usableProfile, in.HasActiveViagra)
	hrBPM, baselineNonPregBPM, hrSource := resolveWakingHRBPM(
		stage,
		ageDecimal,
		tier,
		usableProfile,
		lifestyleModBPM,
		gest,
	)

	// Under REALISTIC_FOG with an unconfirmed pregnancy, evaluate band match and
	// concordance strictly against the non-pregnant reference band and observed
	// HR so hidden pregnancy state cannot be inferred from concordance labels.
	evalNonPregHR := hrBPM
	if gestOut != nil {
		evalNonPregHR = baselineNonPregBPM
	}
	bandMatch := classifyHeartHealthBandMatch(stage, evalNonPregHR)
	concordance := evaluateBandConcordance(hrBPM, effBand, tier, gestOut)
	interpretation := buildBandInterpretation(stage, tier, bandMatch, concordance, ageBand, calBand, effBand, gestOut)

	condTrend := evaluateConditioningTrend(
		stage,
		tier,
		usableTraining,
		in.HeartHealthDep,
		lifestyleModBPM,
		lifestyleCues,
		isDeceased,
		isImmutableReplay,
	)

	lockState, rpMutable, reappOpen := resolveWakingHRLockState(
		in.Gender,
		isDeceased,
		isImmutableReplay,
		gest,
	)

	fogFiltered := gest.fogSuppressed ||
		(!isDeceased && in.Gender == GenderFemale && !gest.observable && in.FemaleCyclePhaseIndicatesPregnant && !revealClinical)

	hrRounded := round1(hrBPM)
	baseRounded := round1(baselineNonPregBPM)
	vitalityScore := computeVitalityHRSubscore(stage, tier, evalNonPregHR)

	confRange := buildConfidenceOrRange(stage, tier, ageBand, calBand, effBand, gestOut, isDeceased)
	summary := buildBornSummaryLine(
		stage,
		tier,
		hrRounded,
		hrSource,
		concordance,
		condTrend,
		gestOut,
		isDeceased,
		isImmutableReplay,
	)

	return WakingHeartRateResult{
		GestationalElevation:                 gestOut,
		ConditioningTrend:                    &condTrend,
		AgeStageBand:                         ageBand,
		CalibratedBand:                       calBand,
		EffectiveBand:                        effBand,
		FormattedValue:                       fmt.Sprintf("%.1f", hrRounded),
		Unit:                                 UnitBPM,
		ConfidenceOrRange:                    confRange,
		SummaryLine:                          summary,
		BandInterpretation:                   interpretation,
		DevelopmentalStage:                   stage,
		EffectiveLifecycle:                   effState,
		Gender:                               in.Gender,
		AgeSource:                            ageSrc,
		HeartHealth:                          tier,
		HeartHealthSource:                    hhSource,
		WakingHRSource:                       hrSource,
		BandConcordance:                      concordance,
		HeartHealthBandMatch:                 bandMatch,
		DiscoveryMode:                        discovery,
		SimulationMode:                       simMode,
		LockState:                            lockState,
		ReferenceDate:                        refDate,
		WakingHeartRateBPM:                   hrRounded,
		BaselineNonPregnantBPM:               baseRounded,
		AgeYearsDecimal:                      ageDecimal,
		VitalityHRSubscore:                   vitalityScore,
		Applicable:                           true,
		FogFiltered:                          fogFiltered,
		IsBorn:                               true,
		IsDeceased:                           isDeceased,
		IsPrenatalLoss:                       false,
		IsImmutableReplay:                    isImmutableReplay,
		ProfileMissing:                       profileMissing,
		WakingHRCappedAtDeath:                isDeceased,
		RPTrainingMutable:                    rpMutable,
		ReappearancePregnancyWriteWindowOpen: reappOpen,
		GestationalElevationRevealed:         gestOut != nil,
	}, nil
}

func maskFutureHealthProfile(hp *HealthProfileInput, simTime time.Time) *HealthProfileInput {
	if hp == nil {
		return nil
	}
	if hp.UpdatedAtSim != nil && hp.UpdatedAtSim.UTC().After(simTime) {
		return nil
	}
	return hp
}

func maskFutureTrainingState(ts *RolePlayTrainingInput, simTime time.Time) *RolePlayTrainingInput {
	if ts == nil {
		return nil
	}
	if ts.UpdatedAtSim != nil && ts.UpdatedAtSim.UTC().After(simTime) {
		return nil
	}
	if ts.CardioTrainingLevel == "" && ts.ActivityStatus == "" &&
		ts.WeeklyCardioMinutes == nil && ts.TrainingConsistencyPct == nil && ts.SustainedWeeks == nil {
		return nil
	}
	return ts
}

func resolveHeartHealthTier(
	stage DevelopmentalStage,
	profile *HealthProfileInput,
	dep *HeartHealthDependency,
	gest evaluatedGestation,
) (HeartHealth, HeartHealthSource, error) {
	var snapTier HeartHealth
	if profile != nil {
		snapTier = profile.HeartHealth
	}
	var depTier HeartHealth
	if dep != nil {
		depTier = dep.HeartHealth
	}
	if snapTier != "" && depTier != "" && snapTier != depTier {
		return "", "", fmt.Errorf("%w: attr-heart-health tier %q disagrees with snapshot heart_health %q",
			ErrInvalidArgument, depTier, snapTier)
	}
	if snapTier != "" {
		return snapTier, HeartHealthSourceCanonicalProfile, nil
	}
	if depTier != "" {
		return depTier, HeartHealthSourceDependency, nil
	}
	if profile != nil && profile.WakingHeartRateBPM != nil {
		evalHR := *profile.WakingHeartRateBPM
		if gest.observable && gest.rawDeltaBPM > 0 {
			evalHR = max(minWakingHRBPM, evalHR-gest.rawDeltaBPM)
		}
		return inferHeartHealthFromBPM(stage, evalHR), HeartHealthSourceInferredFromBPM, nil
	}
	return HeartHealthHealthyNormal, HeartHealthSourceBaselineDefault, nil
}

func inferHeartHealthFromBPM(stage DevelopmentalStage, hr float64) HeartHealth {
	switch stage {
	case StageNewborn, StageInfant:
		if hr > 140.0 {
			return HeartHealthIll
		}
		return HeartHealthHealthyNormal
	case StageChild:
		switch {
		case hr > 110.0:
			return HeartHealthIll
		case hr >= 96.0:
			return HeartHealthHealthyNotSporty
		case hr < 80.0:
			return HeartHealthHealthySporty
		default:
			return HeartHealthHealthyNormal
		}
	case StageAdolescent:
		switch {
		case hr > 85.0:
			return HeartHealthIll
		case hr >= 75.0:
			return HeartHealthHealthyNotSporty
		case hr < 65.0:
			return HeartHealthHealthySporty
		default:
			return HeartHealthHealthyNormal
		}
	case StageElder:
		switch {
		case hr > 92.0:
			return HeartHealthIll
		case hr >= 78.0:
			return HeartHealthHealthyNotSporty
		case hr < 64.0:
			return HeartHealthHealthySporty
		default:
			return HeartHealthHealthyNormal
		}
	default:
		switch {
		case hr > 90.0:
			return HeartHealthIll
		case hr >= 75.0:
			return HeartHealthHealthyNotSporty
		case hr < 60.0:
			return HeartHealthHealthySporty
		default:
			return HeartHealthHealthyNormal
		}
	}
}

func evaluateGestationalElevation(
	in WakingHeartRateInput,
	simTime time.Time,
	isDeceased bool,
	revealClinical bool,
) evaluatedGestation {
	// Strictly suppress obstetric resting heart rate cues for MALE or deceased characters.
	if in.Gender != GenderFemale || isDeceased {
		return evaluatedGestation{}
	}
	p := in.ActivePregnancy
	if p == nil || p.StartedAtSim.UTC().After(simTime) {
		return evaluatedGestation{}
	}

	isReapp := p.IsReappearancePregnancy ||
		(in.ActiveReappearancePregnancyID != "" &&
			(strings.TrimSpace(p.PregnancyID) == "" || in.ActiveReappearancePregnancyID == strings.TrimSpace(p.PregnancyID)))

	resolvedAtOrBefore := p.ResolvedAtSim != nil && !p.ResolvedAtSim.UTC().After(simTime)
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

	if effOutcome == PregnancyOutcomePrenatalLoss && effLossStage == PrenatalLossPreImplantation {
		if !revealClinical {
			return evaluatedGestation{fogSuppressed: true}
		}
		return evaluatedGestation{}
	}

	observable := revealClinical || p.IsClinicallyRecognized
	if !resolvedAtOrBefore {
		return buildOngoingGestationEval(*p, simTime, isReapp, observable)
	}
	return buildRecoveryGestationEval(*p, effOutcome, effLossStage, simTime, isReapp, observable)
}

func buildOngoingGestationEval(
	p PregnancyContext,
	simTime time.Time,
	isReapp bool,
	observable bool,
) evaluatedGestation {
	weeks := min(max(simTime.Sub(p.StartedAtSim.UTC()).Hours()/hoursPerWeek, 0.0), gestationalMaxWeeksClamp)
	trimester := classifyTrimester(weeks)
	rawDelta := evalGestationalElevationBPM(weeks, p.IsMultipleGestation)

	narrative := fmt.Sprintf(
		"Trimester %d gestation (%.1f weeks) elevates resting waking heart rate by an estimated +%.1f bpm (typical pregnancy shift +%d–%d bpm due to expanded plasma volume and cardiac output).",
		trimester,
		weeks,
		round1(rawDelta),
		gestationalElevationMinBPM,
		gestationalElevationMaxBPM,
	)
	if p.IsMultipleGestation {
		narrative += " Multiple gestation adds extra maternal cardiac-output demand."
	}

	ctx := &GestationalElevationContext{
		PregnancyID:             strings.TrimSpace(p.PregnancyID),
		ObstetricPhase:          ObstetricPhaseGestation,
		Outcome:                 PregnancyOutcomeOngoing,
		Narrative:               narrative,
		GestationalWeeks:        round1(weeks),
		EstimatedDeltaBPM:       round1(rawDelta),
		Trimester:               trimester,
		ExpectedElevationMinBPM: gestationalElevationMinBPM,
		ExpectedElevationMaxBPM: gestationalElevationMaxBPM,
		IsMultipleGestation:     p.IsMultipleGestation,
		IsClinicallyRecognized:  p.IsClinicallyRecognized,
		IsReappearancePregnancy: isReapp,
	}

	return evaluatedGestation{
		ctx:              ctx,
		rawDeltaBPM:      rawDelta,
		expectedMinDelta: gestationalElevationMinBPM,
		expectedMaxDelta: gestationalElevationMaxBPM,
		isReappearance:   isReapp,
		observable:       observable,
		fogSuppressed:    !observable,
	}
}

func buildRecoveryGestationEval(
	p PregnancyContext,
	outcome PregnancyOutcome,
	lossStage PrenatalLossStage,
	simTime time.Time,
	isReapp bool,
	observable bool,
) evaluatedGestation {
	resolvedAt := p.ResolvedAtSim.UTC()
	if p.RecoveryEndSim != nil && simTime.After(p.RecoveryEndSim.UTC()) {
		return evaluatedGestation{}
	}

	phase := ObstetricPhasePostpartumRecovery
	phaseTitle := "Postpartum"
	defaultDays := defaultPostpartumRecoveryDays
	if outcome == PregnancyOutcomePrenatalLoss {
		phase = ObstetricPhasePostLossRecovery
		phaseTitle = "Post-loss"
		defaultDays = defaultPostLossRecoveryDays
	}

	recoveryEnd := resolvedAt.Add(time.Duration(defaultDays*24.0) * time.Hour)
	if p.RecoveryEndSim != nil {
		recoveryEnd = p.RecoveryEndSim.UTC()
	}
	if simTime.After(recoveryEnd) {
		return evaluatedGestation{}
	}

	progress := computeRecoveryProgress(resolvedAt, recoveryEnd, simTime)
	residual := evalRecoveryResidualFraction(progress)

	weeksAtResolution := min(max(resolvedAt.Sub(p.StartedAtSim.UTC()).Hours()/hoursPerWeek, 0.0), gestationalMaxWeeksClamp)
	peakDelta := evalGestationalElevationBPM(weeksAtResolution, p.IsMultipleGestation)
	rawDelta := peakDelta * residual
	expMin := int32(math.Round(float64(gestationalElevationMinBPM) * residual))
	expMax := int32(math.Round(float64(gestationalElevationMaxBPM) * residual))

	narrative := fmt.Sprintf(
		"%s cardiovascular recovery is %.0f%% complete; residual pregnancy-related waking heart rate elevation (+%.1f bpm) is subsiding toward non-pregnant baseline.",
		phaseTitle,
		round1(progress*fullRecoveryPctScale),
		round1(rawDelta),
	)

	ctx := &GestationalElevationContext{
		PregnancyID:             strings.TrimSpace(p.PregnancyID),
		ObstetricPhase:          phase,
		Outcome:                 outcome,
		LossStage:               lossStage,
		Narrative:               narrative,
		GestationalWeeks:        round1(weeksAtResolution),
		EstimatedDeltaBPM:       round1(rawDelta),
		RecoveryProgressPct:     round1(progress * fullRecoveryPctScale),
		ExpectedElevationMinBPM: expMin,
		ExpectedElevationMaxBPM: expMax,
		IsMultipleGestation:     p.IsMultipleGestation,
		IsClinicallyRecognized:  p.IsClinicallyRecognized,
		IsReappearancePregnancy: isReapp,
	}

	return evaluatedGestation{
		ctx:              ctx,
		rawDeltaBPM:      rawDelta,
		expectedMinDelta: expMin,
		expectedMaxDelta: expMax,
		isReappearance:   isReapp,
		observable:       observable,
		fogSuppressed:    !observable,
	}
}

func computeRecoveryProgress(resolvedAt, recoveryEnd, simTime time.Time) float64 {
	total := recoveryEnd.Sub(resolvedAt).Seconds()
	if total <= 0 {
		return 1.0
	}
	elapsed := simTime.Sub(resolvedAt).Seconds()
	return min(max(elapsed/total, 0.0), 1.0)
}

func evaluateLifestyleModifiers(
	stage DevelopmentalStage,
	gender Gender,
	profile *HealthProfileInput,
	hasActiveViagra bool,
) (float64, []string) {
	delta := 0.0
	var cues []string

	if profile != nil {
		switch profile.SleepRecoveryQuality {
		case SleepRecoveryPoor:
			delta += 4.0
			cues = append(cues, "POOR_SLEEP_ELEVATION")
		case SleepRecoveryFair:
			delta += 2.0
			cues = append(cues, "FAIR_SLEEP_MILD_ELEVATION")
		case SleepRecoveryOptimal:
			delta -= 2.0
			cues = append(cues, "OPTIMAL_SLEEP_RECOVERY")
		}
		switch profile.StressLevel {
		case StressLevelHigh:
			delta += 6.0
			cues = append(cues, "HIGH_STRESS_ELEVATION")
		case StressLevelElevated:
			delta += 3.0
			cues = append(cues, "ELEVATED_STRESS_LOAD")
		case StressLevelLow:
			delta -= 1.0
			cues = append(cues, "LOW_STRESS_CALM_TONE")
		}
	}

	if hasActiveViagra && gender == GenderMale && (stage == StageAdult || stage == StageElder) {
		delta += 2.0
		cues = append(cues, "VIAGRA_VASODILATORY_REFLEX")
	}

	return delta, cues
}

func resolveWakingHRBPM(
	stage DevelopmentalStage,
	ageYears float64,
	tier HeartHealth,
	profile *HealthProfileInput,
	lifestyleModBPM float64,
	gest evaluatedGestation,
) (float64, float64, WakingHRSource) {
	if profile != nil && profile.WakingHeartRateBPM != nil {
		observed := *profile.WakingHeartRateBPM
		baseline := observed
		if gest.observable && gest.rawDeltaBPM > 0 {
			baseline = max(minWakingHRBPM, observed-gest.rawDeltaBPM)
		}
		return observed, baseline, WakingHRSourceCanonicalProfile
	}

	// Deterministic lifecycle trajectory fallback when canonical
	// waking_heart_rate_bpm is absent or masked as future-dated.
	baseNormal := evalBaselineNormalHR(ageYears)
	tierOffset := tierBaselineOffsetBPM(stage, tier)
	baseline := min(max(baseNormal+tierOffset+lifestyleModBPM, minWakingHRBPM), maxWakingHRBPM)

	// Biological elevation applies to the underlying trajectory even when
	// concealed under REALISTIC_FOG so revealed values never jump artificially.
	observed := min(max(baseline+gest.rawDeltaBPM, minWakingHRBPM), maxWakingHRBPM)
	if !gest.observable {
		baseline = observed
	}
	return observed, baseline, WakingHRSourceLifecycleTrajectory
}

func shiftReferenceBand(band ReferenceBand, minDelta, maxDelta int32) ReferenceBand {
	if minDelta == 0 && maxDelta == 0 {
		return band
	}
	midDelta := (minDelta + maxDelta) / 2
	return ReferenceBand{
		Label:             band.Label,
		MinBPM:            band.MinBPM + minDelta,
		MaxBPM:            band.MaxBPM + maxDelta,
		MidpointBPM:       band.MidpointBPM + midDelta,
		InstabilityFlag:   band.InstabilityFlag,
		ElevatedThreshold: band.ElevatedThreshold,
	}
}

func classifyHeartHealthBandMatch(stage DevelopmentalStage, nonPregnantHR float64) HeartHealthBandMatch {
	switch stage {
	case StageNewborn, StageInfant:
		return classifyPediatricBandMatch(nonPregnantHR, 110.0, 140.0)
	case StageChild:
		return classifyPediatricBandMatch(nonPregnantHR, 80.0, 110.0)
	case StageAdolescent:
		return classifyPediatricBandMatch(nonPregnantHR, 65.0, 85.0)
	case StageElder:
		switch {
		case nonPregnantHR < 50.0:
			return BandMatchAthleticBradycardic
		case nonPregnantHR < 64.0:
			return BandMatchHealthySporty
		case nonPregnantHR <= 78.0:
			return BandMatchHealthyNormal
		case nonPregnantHR <= 92.0:
			return BandMatchHealthyNotSporty
		default:
			return BandMatchIllElevated
		}
	default:
		switch {
		case nonPregnantHR < 45.0:
			return BandMatchAthleticBradycardic
		case nonPregnantHR < 60.0:
			return BandMatchHealthySporty
		case nonPregnantHR < 75.0:
			return BandMatchHealthyNormal
		case nonPregnantHR <= 90.0:
			return BandMatchHealthyNotSporty
		default:
			return BandMatchIllElevated
		}
	}
}

func classifyPediatricBandMatch(hr, low, high float64) HeartHealthBandMatch {
	switch {
	case hr < low:
		return BandMatchBelowAgeStage
	case hr > high:
		return BandMatchAboveAgeStage
	default:
		return BandMatchWithinAgeStage
	}
}

func evaluateBandConcordance(
	observedHR float64,
	effBand ReferenceBand,
	tier HeartHealth,
	gestOut *GestationalElevationContext,
) BandConcordance {
	if tier == HeartHealthIll {
		if observedHR >= float64(effBand.MinBPM) {
			return BandConcordanceUnstableIllElevated
		}
		return BandConcordanceBelowExpected
	}
	if observedHR < float64(effBand.MinBPM) {
		return BandConcordanceBelowExpected
	}
	if observedHR > float64(effBand.MaxBPM) {
		return BandConcordanceAboveExpected
	}
	if gestOut != nil && gestOut.ObstetricPhase == ObstetricPhaseGestation {
		return BandConcordanceAlignedGestational
	}
	return BandConcordanceAligned
}

func buildBandInterpretation(
	stage DevelopmentalStage,
	tier HeartHealth,
	match HeartHealthBandMatch,
	concordance BandConcordance,
	ageBand ReferenceBand,
	calBand ReferenceBand,
	effBand ReferenceBand,
	gestOut *GestationalElevationContext,
) string {
	if tier == HeartHealthIll {
		if concordance == BandConcordanceUnstableIllElevated {
			return fmt.Sprintf(
				"Elevated or unstable resting heart rate consistent with Ill cardiovascular status (%s stage, expected %d–%d bpm).",
				stageLowerLabel(stage), effBand.MinBPM, effBand.MaxBPM,
			)
		}
		return fmt.Sprintf(
			"Resting heart rate lies below the typical Ill elevated threshold (%d–%d bpm) for the %s stage; clinical cardiovascular monitoring remains active.",
			effBand.MinBPM, effBand.MaxBPM, stageLowerLabel(stage),
		)
	}

	if gestOut != nil && gestOut.ObstetricPhase == ObstetricPhaseGestation {
		return buildGestationalBandInterpretation(stage, tier, concordance, calBand, effBand)
	}

	if stage == StageAdult || stage == StageElder {
		return buildAdultOrElderInterpretation(stage, tier, match, concordance, calBand)
	}

	return buildPediatricInterpretation(stage, tier, concordance, ageBand, calBand)
}

func buildGestationalBandInterpretation(
	stage DevelopmentalStage,
	tier HeartHealth,
	concordance BandConcordance,
	calBand ReferenceBand,
	effBand ReferenceBand,
) string {
	switch concordance {
	case BandConcordanceAlignedGestational:
		return fmt.Sprintf(
			"Within the pregnancy-adjusted %s %s range (%d–%d bpm; non-pregnant baseline %d–%d bpm, +%d–%d bpm gestational elevation).",
			stageLowerLabel(stage), heartHealthLabel(tier), effBand.MinBPM, effBand.MaxBPM,
			calBand.MinBPM, calBand.MaxBPM, gestationalElevationMinBPM, gestationalElevationMaxBPM,
		)
	case BandConcordanceAboveExpected:
		return fmt.Sprintf(
			"Above the pregnancy-adjusted %s %s range (%d–%d bpm); elevated beyond typical +%d–%d bpm gestational cardiac output shift.",
			stageLowerLabel(stage), heartHealthLabel(tier), effBand.MinBPM, effBand.MaxBPM,
			gestationalElevationMinBPM, gestationalElevationMaxBPM,
		)
	default:
		return fmt.Sprintf(
			"Below the pregnancy-adjusted %s %s range (%d–%d bpm), reflecting strong baseline vagal/aerobic reserve during gestation.",
			stageLowerLabel(stage), heartHealthLabel(tier), effBand.MinBPM, effBand.MaxBPM,
		)
	}
}

func buildAdultOrElderInterpretation(
	stage DevelopmentalStage,
	tier HeartHealth,
	match HeartHealthBandMatch,
	concordance BandConcordance,
	calBand ReferenceBand,
) string {
	switch concordance {
	case BandConcordanceAligned:
		return fmt.Sprintf(
			"Aligned with the %s %s heart-health band (%d–%d bpm).",
			stageLowerLabel(stage), heartHealthLabel(tier), calBand.MinBPM, calBand.MaxBPM,
		)
	case BandConcordanceBelowExpected:
		return fmt.Sprintf(
			"Below the %s %s band (%d–%d bpm), corresponding to %s.",
			stageLowerLabel(stage), heartHealthLabel(tier), calBand.MinBPM, calBand.MaxBPM, bandMatchLabel(match),
		)
	default:
		return fmt.Sprintf(
			"Above the %s %s band (%d–%d bpm), corresponding to %s.",
			stageLowerLabel(stage), heartHealthLabel(tier), calBand.MinBPM, calBand.MaxBPM, bandMatchLabel(match),
		)
	}
}

func buildPediatricInterpretation(
	stage DevelopmentalStage,
	tier HeartHealth,
	concordance BandConcordance,
	ageBand ReferenceBand,
	calBand ReferenceBand,
) string {
	switch concordance {
	case BandConcordanceAligned:
		return fmt.Sprintf(
			"Aligned with %s developmental reference (%d–%d bpm; %s calibrated band %d–%d bpm).",
			stageLowerLabel(stage), ageBand.MinBPM, ageBand.MaxBPM, heartHealthLabel(tier), calBand.MinBPM, calBand.MaxBPM,
		)
	case BandConcordanceBelowExpected:
		return fmt.Sprintf(
			"Below the %s %s calibrated band (%d–%d bpm; developmental reference %d–%d bpm).",
			stageLowerLabel(stage), heartHealthLabel(tier), calBand.MinBPM, calBand.MaxBPM, ageBand.MinBPM, ageBand.MaxBPM,
		)
	default:
		return fmt.Sprintf(
			"Above the %s %s calibrated band (%d–%d bpm; developmental reference %d–%d bpm).",
			stageLowerLabel(stage), heartHealthLabel(tier), calBand.MinBPM, calBand.MaxBPM, ageBand.MinBPM, ageBand.MaxBPM,
		)
	}
}

func evaluateConditioningTrend(
	stage DevelopmentalStage,
	tier HeartHealth,
	training *RolePlayTrainingInput,
	hhDep *HeartHealthDependency,
	lifestyleModBPM float64,
	lifestyleCues []string,
	isDeceased bool,
	isImmutableReplay bool,
) ConditioningTrendContext {
	eligible := stage == StageChild || stage == StageAdolescent || stage == StageAdult || stage == StageElder
	cues := append([]string(nil), lifestyleCues...)

	ctx := ConditioningTrendContext{
		LifestyleCues:                 cues,
		LifestyleModifierBPM:          round1(lifestyleModBPM),
		DevelopmentalTrainingEligible: eligible,
	}
	if training != nil {
		ctx.CardioTrainingLevel = training.CardioTrainingLevel
		ctx.ActivityStatus = normalizeTrainingStatus(training)
		ctx.WeeklyCardioMinutes = cloneIntPtr(training.WeeklyCardioMinutes)
		ctx.TrainingConsistencyPct = cloneFloat64Ptr(training.TrainingConsistencyPct)
		ctx.SustainedWeeks = cloneIntPtr(training.SustainedWeeks)
		ctx.HasActiveRPTraining = ctx.ActivityStatus == TrainingStatusActive || ctx.ActivityStatus == TrainingStatusTapering
	}

	if isDeceased || isImmutableReplay {
		ctx.Trend = ConditioningTrendHistoricalSealed
		ctx.HasActiveRPTraining = false
		ctx.Narrative = "Historical waking heart rate conditioning trajectory is sealed; live role-play lifestyle edits do not alter recorded ticks."
		return ctx
	}

	if !eligible {
		ctx.Trend = ConditioningTrendDevelopmentalMaturation
		ctx.HasActiveRPTraining = false
		ctx.Narrative = fmt.Sprintf("Resting waking heart rate naturally declines with physiological maturation during the %s stage rather than structured aerobic training.", stageLowerLabel(stage))
		return ctx
	}

	if tier == HeartHealthIll {
		ctx.Trend = ConditioningTrendClinicallyMonitored
		ctx.Narrative = "Compromised cardiovascular status (Ill) places waking heart rate under clinical monitoring; strenuous conditioning is contraindicated."
		return ctx
	}

	return resolveLiveConditioningTrend(ctx, training, hhDep, lifestyleModBPM)
}

func resolveLiveConditioningTrend(
	ctx ConditioningTrendContext,
	training *RolePlayTrainingInput,
	hhDep *HeartHealthDependency,
	lifestyleModBPM float64,
) ConditioningTrendContext {
	if training != nil {
		return resolveTrainingDrivenTrend(ctx, training, lifestyleModBPM)
	}

	if hhDep != nil && hhDep.TrainingHRTrend != "" {
		switch strings.ToUpper(hhDep.TrainingHRTrend) {
		case string(ConditioningTrendDecreasing):
			ctx.Trend = ConditioningTrendDecreasing
			ctx.ProjectedDeltaBPM = -3.0
			ctx.Narrative = "Upstream cardiovascular guidance indicates active aerobic conditioning progressively lowering waking heart rate."
			return ctx
		case string(ConditioningTrendIncreasing):
			ctx.Trend = ConditioningTrendIncreasing
			ctx.ProjectedDeltaBPM = 3.0
			ctx.Narrative = "Upstream cardiovascular guidance indicates deconditioning or sedentary drift elevating waking heart rate."
			return ctx
		}
	}

	if lifestyleModBPM >= 6.0 {
		ctx.Trend = ConditioningTrendIncreasing
		ctx.ProjectedDeltaBPM = round1(min(lifestyleModBPM*0.5, 6.0))
		ctx.Narrative = "Poor sleep recovery and elevated physiological stress push waking heart rate gradually upward."
		return ctx
	}

	ctx.Trend = ConditioningTrendStable
	ctx.Narrative = "No active role-play cardio training changes recorded; waking heart rate remains stable at current baseline."
	return ctx
}

func resolveTrainingDrivenTrend(
	ctx ConditioningTrendContext,
	training *RolePlayTrainingInput,
	lifestyleModBPM float64,
) ConditioningTrendContext {
	status := ctx.ActivityStatus
	if status == TrainingStatusDeconditioning || status == TrainingStatusPaused || training.CardioTrainingLevel == CardioTrainingSedentary {
		ctx.Trend = ConditioningTrendIncreasing
		ctx.ProjectedDeltaBPM = round1(3.0 + max(0.0, lifestyleModBPM*0.3))
		ctx.LifestyleCues = append(ctx.LifestyleCues, "DECONDITIONING_DRIFT")
		ctx.Narrative = "Sedentary, paused, or deconditioning role-play routines allow gradual upward drift in resting waking heart rate."
		return ctx
	}
	if status == TrainingStatusResting {
		ctx.Trend = ConditioningTrendStable
		ctx.Narrative = "Short restorative rest preserves the current waking heart rate baseline."
		return ctx
	}

	weeklyMin := 0
	if training.WeeklyCardioMinutes != nil {
		weeklyMin = *training.WeeklyCardioMinutes
	}
	sustained := training.SustainedWeeks == nil || *training.SustainedWeeks >= sustainedAdaptationWeeks
	consistent := training.TrainingConsistencyPct == nil || *training.TrainingConsistencyPct >= strongConsistencyPct

	isEndurance := training.CardioTrainingLevel == CardioTrainingEndurance ||
		training.CardioTrainingLevel == CardioTrainingIntense ||
		weeklyMin >= enduranceWeeklyMinFloor
	isModerate := training.CardioTrainingLevel == CardioTrainingModerate || weeklyMin >= moderateWeeklyMinFloor

	if isEndurance || isModerate {
		rawDrop := -3.0
		if isEndurance && sustained && consistent {
			rawDrop = -6.0
			ctx.LifestyleCues = append(ctx.LifestyleCues, "ENDURANCE_CONDITIONING")
		} else if isEndurance {
			rawDrop = -4.5
			ctx.LifestyleCues = append(ctx.LifestyleCues, "AEROBIC_PROGRESSION")
		} else {
			ctx.LifestyleCues = append(ctx.LifestyleCues, "MODERATE_CARDIO_ADAPTATION")
		}
		// High stress or poor sleep partially offsets aerobic resting-HR lowering.
		netDelta := min(-1.0, rawDrop+max(0.0, lifestyleModBPM*0.4))
		ctx.Trend = ConditioningTrendDecreasing
		ctx.ProjectedDeltaBPM = round1(netDelta)
		ctx.Narrative = "Sustained aerobic role-play conditioning enhances vagal tone and stroke volume, progressively lowering waking heart rate."
		return ctx
	}

	if lifestyleModBPM >= 6.0 {
		ctx.Trend = ConditioningTrendIncreasing
		ctx.ProjectedDeltaBPM = round1(min(lifestyleModBPM*0.5, 5.0))
		ctx.Narrative = "Light activity is outweighed by poor sleep or high stress burden, nudging waking heart rate upward."
		return ctx
	}

	ctx.Trend = ConditioningTrendStable
	ctx.Narrative = "Light or tapering activity maintains the current resting waking heart rate baseline."
	return ctx
}

func resolveWakingHRLockState(
	gender Gender,
	isDeceased bool,
	isImmutableReplay bool,
	gest evaluatedGestation,
) (WakingHRLockState, bool, bool) {
	if isDeceased {
		return LockStateDeceasedSealed, false, false
	}
	if !isImmutableReplay {
		return LockStateLivePrimaryMutable, true, false
	}
	if gender == GenderFemale && gest.isReappearance && !gest.fogSuppressed {
		return LockStateReplayImmutablePregnancyMutable, false, true
	}
	return LockStateReplayImmutableSealed, false, false
}

func buildConfidenceOrRange(
	stage DevelopmentalStage,
	tier HeartHealth,
	ageBand ReferenceBand,
	calBand ReferenceBand,
	effBand ReferenceBand,
	gestOut *GestationalElevationContext,
	isDeceased bool,
) string {
	var base string
	switch stage {
	case StageNewborn, StageInfant, StageChild, StageAdolescent:
		base = fmt.Sprintf("%s Reference: %d–%d bpm", stageDisplayLabel(stage), ageBand.MinBPM, ageBand.MaxBPM)
		if tier == HeartHealthIll {
			base += fmt.Sprintf(" (Ill Elevated/Unstable: >%d bpm)", ageBand.MaxBPM)
		}
	case StageAdult, StageElder:
		if tier == HeartHealthIll {
			base = fmt.Sprintf("%s Ill (Elevated/Unstable): >%d bpm (%d–%d bpm)",
				stageDisplayLabel(stage), calBand.MinBPM-1, calBand.MinBPM, calBand.MaxBPM)
		} else {
			base = fmt.Sprintf("%s %s: %d–%d bpm",
				stageDisplayLabel(stage), heartHealthLabel(tier), calBand.MinBPM, calBand.MaxBPM)
		}
	}

	if gestOut != nil {
		switch gestOut.ObstetricPhase {
		case ObstetricPhaseGestation:
			base += fmt.Sprintf(" (Pregnancy-Adjusted: %d–%d bpm, +%d–%d bpm)",
				effBand.MinBPM, effBand.MaxBPM, gestationalElevationMinBPM, gestationalElevationMaxBPM)
		case ObstetricPhasePostpartumRecovery:
			base += fmt.Sprintf(" (Postpartum Recovery: %d–%d bpm)", effBand.MinBPM, effBand.MaxBPM)
		case ObstetricPhasePostLossRecovery:
			base += fmt.Sprintf(" (Post-Loss Recovery: %d–%d bpm)", effBand.MinBPM, effBand.MaxBPM)
		}
	}

	if isDeceased {
		return "Final Sealed — " + base
	}
	return base
}

func buildBornSummaryLine(
	stage DevelopmentalStage,
	tier HeartHealth,
	hrBPM float64,
	source WakingHRSource,
	concordance BandConcordance,
	cond ConditioningTrendContext,
	gestOut *GestationalElevationContext,
	isDeceased bool,
	isImmutableReplay bool,
) string {
	parts := make([]string, 0, 5)
	parts = append(parts, fmt.Sprintf(
		"Waking heart rate %.1f bpm for %s stage (%s; concordance: %s).",
		hrBPM,
		stageLowerLabel(stage),
		heartHealthLabel(tier),
		concordanceLabel(concordance),
	))
	if source == WakingHRSourceLifecycleTrajectory {
		parts = append(parts, "Estimated deterministically from lifecycle cardiovascular trajectory.")
	}
	if gestOut != nil {
		switch gestOut.ObstetricPhase {
		case ObstetricPhaseGestation:
			parts = append(parts, fmt.Sprintf(
				"Active Trimester %d pregnancy elevates resting heart rate by +%d–%d bpm above baseline.",
				gestOut.Trimester, gestationalElevationMinBPM, gestationalElevationMaxBPM,
			))
		case ObstetricPhasePostpartumRecovery:
			parts = append(parts, "Postpartum cardiovascular recovery is returning resting heart rate toward non-pregnant baseline.")
		case ObstetricPhasePostLossRecovery:
			parts = append(parts, "Post-loss cardiovascular recovery is returning resting heart rate toward non-pregnant baseline.")
		}
	}
	if isDeceased {
		parts = append(parts, "Final recorded waking heart rate sealed at date of death.")
	} else if isImmutableReplay {
		parts = append(parts, "Historical replay mode seals baseline lifestyle trends.")
	} else {
		switch cond.Trend {
		case ConditioningTrendDecreasing:
			parts = append(parts, "Role-play aerobic conditioning trends waking heart rate downward.")
		case ConditioningTrendIncreasing:
			parts = append(parts, "Role-play deconditioning or lifestyle strain trends waking heart rate upward.")
		}
	}
	return strings.Join(parts, " ")
}

func heartHealthLabel(tier HeartHealth) string {
	switch tier {
	case HeartHealthIll:
		return "Ill"
	case HeartHealthHealthyNotSporty:
		return "Healthy (Not Sporty)"
	case HeartHealthHealthyNormal:
		return "Healthy (Normal)"
	case HeartHealthHealthySporty:
		return "Healthy (Sporty)"
	default:
		return "Unknown"
	}
}

func stageDisplayLabel(stage DevelopmentalStage) string {
	switch stage {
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
	case StagePrenatal:
		return "Prenatal"
	default:
		return "Unspecified"
	}
}

func stageLowerLabel(stage DevelopmentalStage) string {
	return strings.ToLower(stageDisplayLabel(stage))
}

func bandMatchLabel(match HeartHealthBandMatch) string {
	switch match {
	case BandMatchAthleticBradycardic:
		return "an athletic bradycardic resting range"
	case BandMatchHealthySporty:
		return "the Healthy (Sporty) resting HR band"
	case BandMatchHealthyNormal:
		return "the Healthy (Normal) resting HR band"
	case BandMatchHealthyNotSporty:
		return "the Healthy (Not Sporty) resting HR band"
	case BandMatchIllElevated:
		return "the elevated Ill resting HR range"
	case BandMatchBelowAgeStage:
		return "below the developmental age-stage band"
	case BandMatchWithinAgeStage:
		return "within the developmental age-stage band"
	case BandMatchAboveAgeStage:
		return "above the developmental age-stage band"
	default:
		return "unclassified range"
	}
}

func concordanceLabel(c BandConcordance) string {
	switch c {
	case BandConcordanceAligned:
		return "aligned"
	case BandConcordanceAlignedGestational:
		return "aligned with pregnancy-adjusted band"
	case BandConcordanceBelowExpected:
		return "below expected band"
	case BandConcordanceAboveExpected:
		return "above expected band"
	case BandConcordanceUnstableIllElevated:
		return "elevated/unstable Ill baseline"
	default:
		return "not applicable"
	}
}

func normalizeTrainingStatus(training *RolePlayTrainingInput) TrainingActivityStatus {
	if training == nil {
		return ""
	}
	if training.ActivityStatus != "" {
		return training.ActivityStatus
	}
	if training.CardioTrainingLevel != "" || training.WeeklyCardioMinutes != nil {
		return TrainingStatusActive
	}
	return ""
}

func normalizeDiscoveryMode(mode DiscoveryMode) DiscoveryMode {
	if mode == "" {
		return DiscoveryModeRealisticFog
	}
	return mode
}

func resolveSimulationMode(mode SimulationMode, isImmutable bool) SimulationMode {
	if mode != "" {
		return mode
	}
	if isImmutable {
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

func validateWakingHeartRateInput(in WakingHeartRateInput) error {
	if in.SimTime.IsZero() {
		return fmt.Errorf("%w: sim_tick.sim_time must be set", ErrInvalidArgument)
	}
	if err := validateCoreEnums(in.Gender, in.LifecycleState, in.DiscoveryMode, in.SimulationMode); err != nil {
		return err
	}
	if err := validateDates(in); err != nil {
		return err
	}
	if err := validateHealthProfile(in.HealthProfile); err != nil {
		return err
	}
	if err := validateTrainingState(in.TrainingState); err != nil {
		return err
	}
	if err := validatePregnancyContext(in.ActivePregnancy); err != nil {
		return err
	}
	if err := validateHeartHealthDependency(in.HeartHealthDep); err != nil {
		return err
	}
	return validateBiologicalAgeDependencySyntax(in.BiologicalAge)
}

func validateCoreEnums(g Gender, ls LifecycleState, dm DiscoveryMode, sm SimulationMode) error {
	if g != GenderFemale && g != GenderMale {
		return fmt.Errorf("%w: unsupported gender %q", ErrInvalidArgument, g)
	}
	switch ls {
	case LifecycleConceived, LifecycleGestating, LifecycleAlive, LifecycleDeceased:
	default:
		return fmt.Errorf("%w: unsupported lifecycle_state %q", ErrInvalidArgument, ls)
	}
	if dm != "" && dm != DiscoveryModeRealisticFog && dm != DiscoveryModeClinicalTransparent {
		return fmt.Errorf("%w: unsupported discovery_mode %q", ErrInvalidArgument, dm)
	}
	if sm != "" && sm != SimulationModeLivePrimary && sm != SimulationModeReplayImmutable {
		return fmt.Errorf("%w: unsupported simulation_mode %q", ErrInvalidArgument, sm)
	}
	return nil
}

func validateDates(in WakingHeartRateInput) error {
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
		return fmt.Errorf("%w: date_of_death precedes date_of_birth", ErrInvalidArgument)
	}
	if in.ConceivedAtSim != nil {
		conceivedDate := simDateFromTimeUTC(*in.ConceivedAtSim)
		if in.DateOfBirth != nil && in.DateOfBirth.before(conceivedDate) {
			return fmt.Errorf("%w: date_of_birth precedes conceived_at_sim", ErrInvalidArgument)
		}
		if in.DateOfDeath != nil && in.DateOfDeath.before(conceivedDate) {
			return fmt.Errorf("%w: date_of_death precedes conceived_at_sim", ErrInvalidArgument)
		}
	}
	if in.LifecycleState == LifecycleAlive && in.DateOfBirth == nil {
		return fmt.Errorf("%w: date_of_birth is required for ALIVE character", ErrInvalidArgument)
	}
	return nil
}

func validateHealthProfile(hp *HealthProfileInput) error {
	if hp == nil {
		return nil
	}
	switch hp.HeartHealth {
	case "", HeartHealthIll, HeartHealthHealthyNotSporty, HeartHealthHealthyNormal, HeartHealthHealthySporty:
	default:
		return fmt.Errorf("%w: unsupported heart_health %q", ErrInvalidArgument, hp.HeartHealth)
	}
	switch hp.SleepRecoveryQuality {
	case "", SleepRecoveryPoor, SleepRecoveryFair, SleepRecoveryGood, SleepRecoveryOptimal:
	default:
		return fmt.Errorf("%w: unsupported sleep_recovery_quality %q", ErrInvalidArgument, hp.SleepRecoveryQuality)
	}
	switch hp.StressLevel {
	case "", StressLevelLow, StressLevelModerate, StressLevelElevated, StressLevelHigh:
	default:
		return fmt.Errorf("%w: unsupported stress_level %q", ErrInvalidArgument, hp.StressLevel)
	}
	if hp.WakingHeartRateBPM != nil {
		hr := *hp.WakingHeartRateBPM
		if math.IsNaN(hr) || math.IsInf(hr, 0) || hr < minWakingHRBPM || hr > maxWakingHRBPM {
			return fmt.Errorf("%w: waking_heart_rate_bpm %v must be in [%.0f, %.0f]",
				ErrInvalidArgument, hr, minWakingHRBPM, maxWakingHRBPM)
		}
	}
	return nil
}

func validateTrainingState(ts *RolePlayTrainingInput) error {
	if ts == nil {
		return nil
	}
	switch ts.CardioTrainingLevel {
	case "", CardioTrainingSedentary, CardioTrainingLight, CardioTrainingModerate, CardioTrainingEndurance, CardioTrainingIntense:
	default:
		return fmt.Errorf("%w: unsupported cardio_training_level %q", ErrInvalidArgument, ts.CardioTrainingLevel)
	}
	switch ts.ActivityStatus {
	case "", TrainingStatusActive, TrainingStatusTapering, TrainingStatusResting, TrainingStatusDeconditioning, TrainingStatusPaused:
	default:
		return fmt.Errorf("%w: unsupported training activity_status %q", ErrInvalidArgument, ts.ActivityStatus)
	}
	if ts.WeeklyCardioMinutes != nil {
		m := *ts.WeeklyCardioMinutes
		if m < 0 || m > maxWeeklyCardioMin {
			return fmt.Errorf("%w: weekly_cardio_minutes %d must be in [0, %d]", ErrInvalidArgument, m, maxWeeklyCardioMin)
		}
	}
	if ts.TrainingConsistencyPct != nil {
		c := *ts.TrainingConsistencyPct
		if math.IsNaN(c) || math.IsInf(c, 0) || c < 0 || c > 100 {
			return fmt.Errorf("%w: training_consistency_pct %v must be in [0, 100]", ErrInvalidArgument, c)
		}
	}
	if ts.SustainedWeeks != nil {
		w := *ts.SustainedWeeks
		if w < 0 || w > maxSustainedWeeks {
			return fmt.Errorf("%w: sustained_weeks %d must be in [0, %d]", ErrInvalidArgument, w, maxSustainedWeeks)
		}
	}
	return nil
}

func validatePregnancyContext(p *PregnancyContext) error {
	if p == nil {
		return nil
	}
	if p.StartedAtSim.IsZero() {
		return fmt.Errorf("%w: active_pregnancy.started_at_sim must be set", ErrInvalidArgument)
	}
	switch p.Outcome {
	case "", PregnancyOutcomeOngoing, PregnancyOutcomeLiveBirth, PregnancyOutcomePrenatalLoss:
	default:
		return fmt.Errorf("%w: unsupported pregnancy outcome %q", ErrInvalidArgument, p.Outcome)
	}
	switch p.LossStage {
	case "", PrenatalLossPreImplantation, PrenatalLossEarlyMiscarriage, PrenatalLossLateMiscarriage, PrenatalLossStillbirth:
	default:
		return fmt.Errorf("%w: unsupported pregnancy loss_stage %q", ErrInvalidArgument, p.LossStage)
	}
	if p.ResolvedAtSim != nil && p.ResolvedAtSim.UTC().Before(p.StartedAtSim.UTC()) {
		return fmt.Errorf("%w: active_pregnancy.resolved_at_sim precedes started_at_sim", ErrInvalidArgument)
	}
	if p.RecoveryEndSim != nil && p.ResolvedAtSim != nil && p.RecoveryEndSim.UTC().Before(p.ResolvedAtSim.UTC()) {
		return fmt.Errorf("%w: active_pregnancy.recovery_end_sim precedes resolved_at_sim", ErrInvalidArgument)
	}
	return nil
}

func validateHeartHealthDependency(dep *HeartHealthDependency) error {
	if dep == nil {
		return nil
	}
	switch dep.HeartHealth {
	case "", HeartHealthIll, HeartHealthHealthyNotSporty, HeartHealthHealthyNormal, HeartHealthHealthySporty:
	default:
		return fmt.Errorf("%w: unsupported attr-heart-health heart_health %q", ErrInvalidArgument, dep.HeartHealth)
	}
	if dep.HasWakingHRGuidance {
		if dep.ExpectedMinBPM < int32(minWakingHRBPM) || dep.ExpectedMaxBPM > int32(maxWakingHRBPM) || dep.ExpectedMinBPM > dep.ExpectedMaxBPM {
			return fmt.Errorf("%w: attr-heart-health waking_heart_rate_guidance bounds [%d, %d] out of range",
				ErrInvalidArgument, dep.ExpectedMinBPM, dep.ExpectedMaxBPM)
		}
	}
	return nil
}

func validateBiologicalAgeDependencySyntax(dep *BiologicalAgeDependency) error {
	if dep == nil {
		return nil
	}
	switch dep.DevelopmentalStage {
	case "", StageUnspecified, StagePrenatal, StageNewborn, StageInfant, StageChild, StageAdolescent, StageAdult, StageElder:
	default:
		return fmt.Errorf("%w: unsupported attr-biological-age developmental_stage %q", ErrInvalidArgument, dep.DevelopmentalStage)
	}
	switch dep.EffectiveLifecycleState {
	case "", LifecycleUnconceived, LifecycleConceived, LifecycleGestating, LifecycleAlive, LifecycleDeceased:
	default:
		return fmt.Errorf("%w: unsupported attr-biological-age effective_lifecycle_state %q", ErrInvalidArgument, dep.EffectiveLifecycleState)
	}
	if dep.AgeYearsDecimal != nil {
		age := *dep.AgeYearsDecimal
		if math.IsNaN(age) || math.IsInf(age, 0) || age < 0 || age > maxDepAgeYears {
			return fmt.Errorf("%w: attr-biological-age age_years_decimal %v out of bounds", ErrInvalidArgument, age)
		}
	}
	return nil
}

func validateUnconceivedDependency(dep *BiologicalAgeDependency) error {
	if dep == nil {
		return nil
	}
	if dep.IsBorn != nil && *dep.IsBorn {
		return fmt.Errorf("%w: attr-biological-age reports is_born=true for unconceived character", ErrInvalidArgument)
	}
	if dep.DevelopmentalStage != "" && dep.DevelopmentalStage != StageUnspecified {
		return fmt.Errorf("%w: attr-biological-age stage %q disagrees with unconceived character", ErrInvalidArgument, dep.DevelopmentalStage)
	}
	if dep.EffectiveLifecycleState != "" && dep.EffectiveLifecycleState != LifecycleUnconceived {
		return fmt.Errorf("%w: attr-biological-age lifecycle %q disagrees with unconceived character", ErrInvalidArgument, dep.EffectiveLifecycleState)
	}
	return nil
}

func validatePrenatalDependency(dep *BiologicalAgeDependency, isLoss bool) error {
	if dep == nil {
		return nil
	}
	if dep.IsBorn != nil && *dep.IsBorn {
		return fmt.Errorf("%w: attr-biological-age reports is_born=true for prenatal character", ErrInvalidArgument)
	}
	if dep.DevelopmentalStage != "" && dep.DevelopmentalStage != StagePrenatal {
		return fmt.Errorf("%w: attr-biological-age stage %q disagrees with prenatal character", ErrInvalidArgument, dep.DevelopmentalStage)
	}
	if dep.IsPrenatalLoss != nil && *dep.IsPrenatalLoss != isLoss {
		return fmt.Errorf("%w: attr-biological-age is_prenatal_loss=%v disagrees with snapshot loss=%v", ErrInvalidArgument, *dep.IsPrenatalLoss, isLoss)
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
	if dep.IsBorn != nil && !*dep.IsBorn {
		return "", 0, "", fmt.Errorf("%w: attr-biological-age reports is_born=false for born character", ErrInvalidArgument)
	}
	if dep.IsPrenatalLoss != nil && *dep.IsPrenatalLoss {
		return "", 0, "", fmt.Errorf("%w: attr-biological-age reports is_prenatal_loss=true for born character", ErrInvalidArgument)
	}
	if dep.IsDeceased != nil && *dep.IsDeceased != isDeceased {
		return "", 0, "", fmt.Errorf("%w: attr-biological-age is_deceased=%v disagrees with snapshot deceased=%v", ErrInvalidArgument, *dep.IsDeceased, isDeceased)
	}
	if dep.DevelopmentalStage != "" && dep.DevelopmentalStage != snapStage {
		return "", 0, "", fmt.Errorf("%w: attr-biological-age stage %q disagrees with snapshot stage %q", ErrInvalidArgument, dep.DevelopmentalStage, snapStage)
	}
	wantLifecycle := LifecycleAlive
	if isDeceased {
		wantLifecycle = LifecycleDeceased
	}
	if dep.EffectiveLifecycleState != "" && dep.EffectiveLifecycleState != wantLifecycle {
		return "", 0, "", fmt.Errorf("%w: attr-biological-age lifecycle %q disagrees with snapshot lifecycle %q", ErrInvalidArgument, dep.EffectiveLifecycleState, wantLifecycle)
	}
	ageDecimal := snapAgeDecimal
	if dep.AgeYearsDecimal != nil {
		if math.Abs(*dep.AgeYearsDecimal-snapAgeDecimal) > ageConsistencyTol {
			return "", 0, "", fmt.Errorf("%w: attr-biological-age age_years_decimal %.4f disagrees with snapshot %.4f",
				ErrInvalidArgument, *dep.AgeYearsDecimal, snapAgeDecimal)
		}
		ageDecimal = *dep.AgeYearsDecimal
	}
	return snapStage, ageDecimal, AgeSourceDependencyBiologicalAge, nil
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

func calendarDiff(start, end SimDate) (years, months, days int, totalDays int64) {
	totalDays = end.daysSinceEpoch() - start.daysSinceEpoch()
	years = end.Year - start.Year
	months = end.Month - start.Month
	days = end.Day - start.Day

	if days < 0 {
		months--
		prevMonth := end.Month - 1
		prevYear := end.Year
		if prevMonth < 1 {
			prevMonth = 12
			prevYear--
		}
		days += daysInMonth(prevYear, prevMonth)
	}
	if months < 0 {
		years--
		months += 12
	}
	return years, months, days, totalDays
}

func decimalAgeYears(dob, ref SimDate, completedYears int) float64 {
	lastBirthday := birthdayInYear(dob, dob.Year+completedYears)
	nextBirthday := birthdayInYear(dob, dob.Year+completedYears+1)
	spanDays := nextBirthday.daysSinceEpoch() - lastBirthday.daysSinceEpoch()
	if spanDays <= 0 {
		return float64(completedYears)
	}
	sinceLast := ref.daysSinceEpoch() - lastBirthday.daysSinceEpoch()
	raw := float64(completedYears) + float64(sinceLast)/float64(spanDays)
	return math.Round(raw*decimalScale) / decimalScale
}

func birthdayInYear(dob SimDate, year int) SimDate {
	day := min(dob.Day, daysInMonth(year, dob.Month))
	return SimDate{Year: year, Month: dob.Month, Day: day}
}

func daysInMonth(year, month int) int {
	switch month {
	case 2:
		if isLeapYear(year) {
			return 29
		}
		return 28
	case 4, 6, 9, 11:
		return 30
	default:
		return 31
	}
}

func isLeapYear(year int) bool {
	return (year%4 == 0 && year%100 != 0) || year%400 == 0
}

func cloneIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneFloat64Ptr(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
