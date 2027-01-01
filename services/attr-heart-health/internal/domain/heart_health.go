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
	AttributeKey = "attr-heart-health"

	// DisplayName is the user-visible character sheet label for heart health.
	DisplayName = "Heart Health"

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
	minSystolicMMHG    = 50
	maxSystolicMMHG    = 260
	minDiastolicMMHG   = 30
	maxDiastolicMMHG   = 160
	minVO2MaxMLKGMin   = 10.0
	maxVO2MaxMLKGMin   = 95.0
	maxWeeklyCardioMin = 1800
	maxSustainedWeeks  = 5200
	maxDepAgeYears     = 200.0
	ageConsistencyTol  = 0.02

	inferredBaseScore        = 65.0
	inferredIllThreshold     = 35.0
	inferredNotSportyMax     = 55.0
	inferredSportyThreshold  = 80.0
	sustainedAdaptationWeeks = 4
	strongAdaptationWeeks    = 8
	strongConsistencyPct     = 70.0
	enduranceWeeklyMinFloor  = 240
	moderateWeeklyMinFloor   = 150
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

// HeartHealthSource identifies how the resolved heart_health classification was
// determined at sim_tick.
type HeartHealthSource string

const (
	// HeartHealthSourceNone indicates heart health is not applicable (unconceived or prenatal).
	HeartHealthSourceNone HeartHealthSource = "NONE"

	// HeartHealthSourceCanonicalProfile indicates heart_health came directly from
	// the authoritative CHARACTER_HEALTH_PROFILE snapshot at sim_tick.
	HeartHealthSourceCanonicalProfile HeartHealthSource = "CANONICAL_PROFILE"

	// HeartHealthSourcePhysiologicalInference indicates heart_health was
	// deterministically inferred from companion CHARACTER_HEALTH_PROFILE
	// biomarkers when canonical heart_health was unspecified.
	HeartHealthSourcePhysiologicalInference HeartHealthSource = "PHYSIOLOGICAL_INFERENCE"

	// HeartHealthSourceTrainingInferred indicates heart_health was inferred from
	// active role-play training state when CHARACTER_HEALTH_PROFILE was missing
	// or unspecified.
	HeartHealthSourceTrainingInferred HeartHealthSource = "TRAINING_INFERRED"

	// HeartHealthSourceMissingProfileBaseline indicates a born character lacked
	// a usable CHARACTER_HEALTH_PROFILE at sim_tick and defaulted deterministically
	// to the age-stage HEALTHY_NORMAL baseline.
	HeartHealthSourceMissingProfileBaseline HeartHealthSource = "MISSING_PROFILE_BASELINE"
)

// HeartHealthLockState reflects LIVE_PRIMARY mutability versus
// REPLAY_IMMUTABLE and post-mortality sealing rules (Concept §2.4, §2.8).
type HeartHealthLockState string

const (
	// LockStateNotApplicable indicates an unconceived or prenatal character.
	LockStateNotApplicable HeartHealthLockState = "NOT_APPLICABLE"

	// LockStateLivePrimaryMutable indicates an active LIVE_PRIMARY living
	// character eligible for Player RP lifestyle updates and bounded GM
	// HEALTH_ADJUSTMENT mutations.
	LockStateLivePrimaryMutable HeartHealthLockState = "LIVE_PRIMARY_MUTABLE"

	// LockStateReplayImmutableSealed indicates a living character in
	// REPLAY_IMMUTABLE mode whose cardiovascular history is sealed against
	// manual RP training and GM adjustments.
	LockStateReplayImmutableSealed HeartHealthLockState = "REPLAY_IMMUTABLE_SEALED"

	// LockStateReplayImmutablePregnancyMutable indicates a REPLAY_IMMUTABLE
	// female inside a clinically visible §2.8.3 reappearance pregnancy window
	// where manual RP/GM edits remain forbidden while pregnancy-driven
	// hemodynamic simulation writes are allowed.
	LockStateReplayImmutablePregnancyMutable HeartHealthLockState = "REPLAY_IMMUTABLE_PREGNANCY_MUTABLE"

	// LockStateDeceasedSealed indicates a post-birth deceased character whose
	// cardiovascular state is permanently sealed at date_of_death.
	LockStateDeceasedSealed HeartHealthLockState = "DECEASED_SEALED"
)

// Gender classifies immutable biological sex (Concept §2.4).
type Gender string

const (
	// GenderFemale represents a biological XX female character.
	GenderFemale Gender = "FEMALE"

	// GenderMale represents a biological XY male character.
	GenderMale Gender = "MALE"
)

// LifecycleState enumerates canonical character biological lifecycle stages
// evaluated by [CalculateHeartHealth] (Concept §2.3).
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
	// DiscoveryModeRealisticFog conceals unconfirmed gestational hemodynamic
	// load and subclinical conceptions for non-supervisory views.
	DiscoveryModeRealisticFog DiscoveryMode = "REALISTIC_FOG"

	// DiscoveryModeClinicalTransparent reveals full underlying clinical state.
	DiscoveryModeClinicalTransparent DiscoveryMode = "CLINICAL_TRANSPARENT"
)

// SimulationMode distinguishes active forward primary simulation from
// historical immutable replay (Concept §2.8).
type SimulationMode string

const (
	// SimulationModeLivePrimary indicates the single Group advancing simulated_until_sim.
	SimulationModeLivePrimary SimulationMode = "LIVE_PRIMARY"

	// SimulationModeReplayImmutable indicates sealed point-in-time replay.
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

// BloodPressureBand classifies systolic/diastolic clinical hemodynamic ranges.
type BloodPressureBand string

const (
	// BloodPressureBandLow indicates hypotension range.
	BloodPressureBandLow BloodPressureBand = "LOW"

	// BloodPressureBandNormal indicates normotensive baseline.
	BloodPressureBandNormal BloodPressureBand = "NORMAL"

	// BloodPressureBandElevated indicates moderately elevated blood pressure.
	BloodPressureBandElevated BloodPressureBand = "ELEVATED"

	// BloodPressureBandHigh indicates hypertensive clinical band.
	BloodPressureBandHigh BloodPressureBand = "HIGH"
)

// RespiratoryHealth classifies cardiopulmonary aerobic capacity from CHARACTER_HEALTH_PROFILE.
type RespiratoryHealth string

const (
	// RespiratoryImpaired indicates reduced cardiopulmonary capacity.
	RespiratoryImpaired RespiratoryHealth = "IMPAIRED"

	// RespiratoryBelowAverage indicates below-average aerobic conditioning.
	RespiratoryBelowAverage RespiratoryHealth = "BELOW_AVERAGE"

	// RespiratoryNormal indicates normal cardiopulmonary health.
	RespiratoryNormal RespiratoryHealth = "NORMAL"

	// RespiratoryAthletic indicates high aerobic VO2 max conditioning.
	RespiratoryAthletic RespiratoryHealth = "ATHLETIC"
)

// MuscleCondition classifies musculoskeletal conditioning from CHARACTER_HEALTH_PROFILE.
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

// MetabolicHealth classifies glycemic and endocrine-metabolic efficiency.
type MetabolicHealth string

const (
	// MetabolicImpaired indicates metabolic dysregulation.
	MetabolicImpaired MetabolicHealth = "IMPAIRED"

	// MetabolicBorderline indicates mild insulin/metabolic strain.
	MetabolicBorderline MetabolicHealth = "BORDERLINE"

	// MetabolicNormal indicates healthy baseline metabolic stability.
	MetabolicNormal MetabolicHealth = "NORMAL"

	// MetabolicOptimal indicates optimal metabolic flexibility.
	MetabolicOptimal MetabolicHealth = "OPTIMAL"
)

// ImmuneHealth classifies host defense resilience.
type ImmuneHealth string

const (
	// ImmuneCompromised indicates compromised immunity or acute sickness behavior.
	ImmuneCompromised ImmuneHealth = "COMPROMISED"

	// ImmuneBelowAverage indicates mildly reduced immune defense.
	ImmuneBelowAverage ImmuneHealth = "BELOW_AVERAGE"

	// ImmuneNormal indicates typical immune function.
	ImmuneNormal ImmuneHealth = "NORMAL"

	// ImmuneRobust indicates strong immune resilience.
	ImmuneRobust ImmuneHealth = "ROBUST"
)

// SleepRecoveryQuality classifies restorative sleep quality.
type SleepRecoveryQuality string

const (
	// SleepRecoveryPoor indicates chronic sleep deficit.
	SleepRecoveryPoor SleepRecoveryQuality = "POOR"

	// SleepRecoveryFair indicates mildly fragmented rest.
	SleepRecoveryFair SleepRecoveryQuality = "FAIR"

	// SleepRecoveryGood indicates healthy restorative sleep.
	SleepRecoveryGood SleepRecoveryQuality = "GOOD"

	// SleepRecoveryOptimal indicates deep restorative sleep consolidation.
	SleepRecoveryOptimal SleepRecoveryQuality = "OPTIMAL"
)

// StressLevel classifies HPA-axis allostatic strain.
type StressLevel string

const (
	// StressLevelLow indicates low resting cortisol/allostatic strain.
	StressLevelLow StressLevel = "LOW"

	// StressLevelModerate indicates baseline everyday stress load.
	StressLevelModerate StressLevel = "MODERATE"

	// StressLevelElevated indicates heightened allostatic burden.
	StressLevelElevated StressLevel = "ELEVATED"

	// StressLevelHigh indicates severe acute stress load.
	StressLevelHigh StressLevel = "HIGH"
)

// CardioTrainingLevel classifies active role-play cardiovascular training
// intensity supplied via rp-lifestyle-profile.
type CardioTrainingLevel string

const (
	// CardioTrainingSedentary indicates minimal structured aerobic activity.
	CardioTrainingSedentary CardioTrainingLevel = "SEDENTARY"

	// CardioTrainingLight indicates gentle low-impact walking or light movement.
	CardioTrainingLight CardioTrainingLevel = "LIGHT"

	// CardioTrainingModerate indicates regular everyday aerobic conditioning.
	CardioTrainingModerate CardioTrainingLevel = "MODERATE"

	// CardioTrainingEndurance indicates sustained structured endurance training.
	CardioTrainingEndurance CardioTrainingLevel = "ENDURANCE"

	// CardioTrainingIntense indicates high-volume athletic cardio conditioning.
	CardioTrainingIntense CardioTrainingLevel = "INTENSE"
)

// TrainingActivityStatus tracks whether a role-play training regimen is
// currently active, tapering, resting, deconditioning, or paused.
type TrainingActivityStatus string

const (
	// TrainingStatusActive indicates an ongoing active training regimen.
	TrainingStatusActive TrainingActivityStatus = "ACTIVE"

	// TrainingStatusTapering indicates reduced volume while retaining aerobic base.
	TrainingStatusTapering TrainingActivityStatus = "TAPERING"

	// TrainingStatusResting indicates brief restorative rest without deconditioning.
	TrainingStatusResting TrainingActivityStatus = "RESTING"

	// TrainingStatusDeconditioning indicates prolonged inactivity reducing fitness.
	TrainingStatusDeconditioning TrainingActivityStatus = "DECONDITIONING"

	// TrainingStatusPaused indicates a suspended training schedule.
	TrainingStatusPaused TrainingActivityStatus = "PAUSED"
)

// TrainingTrend summarizes the directional cardiovascular conditioning trajectory.
type TrainingTrend string

const (
	// TrainingTrendInactive indicates no active role-play training state is configured.
	TrainingTrendInactive TrainingTrend = "INACTIVE"

	// TrainingTrendDevelopmentalBaseline indicates newborn/infant developmental maturation.
	TrainingTrendDevelopmentalBaseline TrainingTrend = "DEVELOPMENTAL_BASELINE"

	// TrainingTrendHistoricalSealed indicates sealed REPLAY_IMMUTABLE or DECEASED history.
	TrainingTrendHistoricalSealed TrainingTrend = "HISTORICAL_SEALED"

	// TrainingTrendImproving indicates active conditioning pushing toward a higher tier.
	TrainingTrendImproving TrainingTrend = "IMPROVING"

	// TrainingTrendMaintaining indicates routine sustaining the current cardiovascular tier.
	TrainingTrendMaintaining TrainingTrend = "MAINTAINING"

	// TrainingTrendDeconditioning indicates low activity drifting toward a lower healthy tier.
	TrainingTrendDeconditioning TrainingTrend = "DECONDITIONING"

	// TrainingTrendRecovering indicates supervised light recovery from ILL status.
	TrainingTrendRecovering TrainingTrend = "RECOVERING"

	// TrainingTrendClinicallyConstrained indicates heavy exertion constrained by ILL status.
	TrainingTrendClinicallyConstrained TrainingTrend = "CLINICALLY_CONSTRAINED"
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

// HealthProfileInput carries validated point-in-time biomarkers from
// CharacterStateSnapshot.Health (CHARACTER_HEALTH_PROFILE).
type HealthProfileInput struct {
	UpdatedAtSim               *time.Time
	WakingHeartRateBPM         *float64
	VO2MaxMLKGMin              *float64
	BloodPressureSystolicMMHG  *int32
	BloodPressureDiastolicMMHG *int32
	HeartHealth                HeartHealth
	RespiratoryHealth          RespiratoryHealth
	MuscleCondition            MuscleCondition
	MetabolicHealth            MetabolicHealth
	ImmuneHealth               ImmuneHealth
	SleepRecoveryQuality       SleepRecoveryQuality
	StressLevel                StressLevel
}

// RolePlayTrainingInput carries active role-play cardio training and lifestyle
// routine parameters supplied via DependencyAttributeValue ("rp-lifestyle-profile").
type RolePlayTrainingInput struct {
	UpdatedAtSim           *time.Time
	WeeklyCardioMinutes    *int
	TrainingConsistencyPct *float64
	SustainedWeeks         *int
	CardioTrainingLevel    CardioTrainingLevel
	ActivityStatus         TrainingActivityStatus
}

// PregnancyContext captures an optional active pregnancy record for born FEMALE
// characters so gestational cardiovascular load is surfaced strictly when
// clinically observable under the active DiscoveryMode.
type PregnancyContext struct {
	StartedAtSim            time.Time
	ResolvedAtSim           *time.Time
	RecoveryEndSim          *time.Time
	Outcome                 PregnancyOutcome
	LossStage               PrenatalLossStage
	IsClinicallyRecognized  bool
	IsReappearancePregnancy bool
}

// HeartHealthInput supplies all validated snapshot, temporal, upstream age,
// health profile, and active role-play training inputs to [CalculateHeartHealth].
type HeartHealthInput struct {
	SimTime                           time.Time
	ConceivedAtSim                    *time.Time
	DateOfBirth                       *SimDate
	DateOfDeath                       *SimDate
	BiologicalAge                     *BiologicalAgeDependency
	HealthProfile                     *HealthProfileInput
	TrainingState                     *RolePlayTrainingInput
	ActivePregnancy                   *PregnancyContext
	ActiveReappearancePregnancyID     string
	Gender                            Gender
	LifecycleState                    LifecycleState
	DiscoveryMode                     DiscoveryMode
	SimulationMode                    SimulationMode
	IsNonOBloodGroup                  bool
	IsGMSupervisoryView               bool
	IsImmutableReplay                 bool
	FemaleCyclePhaseIndicatesPregnant bool
}

// HeartHealthResult captures deterministic cardiovascular classification,
// active role-play training adaptation, lock-state metadata, and structured
// clinical narrative guidance for attr-waking-heart-rate, attr-blood-pressure,
// and attr-health-vitality.
type HeartHealthResult struct {
	TrainingAdaptation                   *TrainingAdaptationContext
	WakingHeartRateGuidance              *WakingHeartRateGuidance
	BloodPressureGuidance                *BloodPressureGuidance
	HealthVitalityGuidance               *HealthVitalityGuidance
	FormattedValue                       string
	ConfidenceOrRange                    string
	SummaryLine                          string
	HeartHealth                          HeartHealth
	HeartHealthLabel                     string
	HeartHealthSource                    HeartHealthSource
	DevelopmentalStage                   DevelopmentalStage
	EffectiveLifecycle                   LifecycleState
	Gender                               Gender
	AgeSource                            AgeSource
	DiscoveryMode                        DiscoveryMode
	SimulationMode                       SimulationMode
	LockState                            HeartHealthLockState
	ReferenceDate                        SimDate
	AgeYearsDecimal                      float64
	HeartHealthTierRank                  int32
	Applicable                           bool
	FogFiltered                          bool
	IsBorn                               bool
	IsDeceased                           bool
	IsPrenatalLoss                       bool
	IsImmutableReplay                    bool
	ProfileMissing                       bool
	HeartHealthCappedAtDeath             bool
	RPTrainingMutable                    bool
	ReappearancePregnancyWriteWindowOpen bool
	GestationalCardioLoadActive          bool
	CardiovascularContraindicationCue    bool
}

type evaluatedGestationLoad struct {
	active         bool
	isReappearance bool
	fogSuppressed  bool
}

// CalculateHeartHealth deterministically evaluates a character's cardiovascular
// health classification (ILL | HEALTHY_NOT_SPORTY | HEALTHY_NORMAL |
// HEALTHY_SPORTY) from CHARACTER_HEALTH_PROFILE, developmental age stage, and
// active role-play training state, returning clinical narrative guidance for
// attr-waking-heart-rate, attr-blood-pressure, and attr-health-vitality.
//
// Pre-birth characters (unconceived, CONCEIVED, GESTATING, and prenatal losses)
// return Applicable == false with value "N/A". Born characters with missing or
// future-dated health profiles fall back deterministically without erroring,
// while post-birth deceased characters cap age and seal state at date_of_death.
func CalculateHeartHealth(in HeartHealthInput) (HeartHealthResult, error) {
	if err := validateHeartHealthInput(in); err != nil {
		return HeartHealthResult{}, err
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
		return HeartHealthResult{}, err
	}

	return computeBornHeartHealth(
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
	in HeartHealthInput,
	discovery DiscoveryMode,
	simMode SimulationMode,
	isImmutableReplay bool,
	simDate SimDate,
) (HeartHealthResult, error) {
	if err := validateUnconceivedDependency(in.BiologicalAge); err != nil {
		return HeartHealthResult{}, err
	}
	ageSrc := AgeSourceSnapshotIdentity
	if in.BiologicalAge != nil {
		ageSrc = AgeSourceDependencyBiologicalAge
	}
	return HeartHealthResult{
		FormattedValue:     "N/A",
		ConfidenceOrRange:  "Not Yet Conceived",
		SummaryLine:        "Heart health is not applicable; character is not yet conceived at the requested simulation tick.",
		HeartHealthSource:  HeartHealthSourceNone,
		DevelopmentalStage: StageUnspecified,
		EffectiveLifecycle: LifecycleUnconceived,
		Gender:             in.Gender,
		AgeSource:          ageSrc,
		DiscoveryMode:      discovery,
		SimulationMode:     simMode,
		LockState:          LockStateNotApplicable,
		ReferenceDate:      simDate,
		Applicable:         false,
		IsImmutableReplay:  isImmutableReplay,
		ProfileMissing:     in.HealthProfile == nil,
	}, nil
}

func buildPrenatalResult(
	in HeartHealthInput,
	discovery DiscoveryMode,
	simMode SimulationMode,
	isImmutableReplay bool,
	simDate SimDate,
	effectiveDOD *SimDate,
) (HeartHealthResult, error) {
	isLoss := effectiveDOD != nil
	if err := validatePrenatalDependency(in.BiologicalAge, isLoss); err != nil {
		return HeartHealthResult{}, err
	}

	ageSrc := AgeSourceSnapshotIdentity
	if in.BiologicalAge != nil {
		ageSrc = AgeSourceDependencyBiologicalAge
	}

	if isLoss {
		return HeartHealthResult{
			FormattedValue:     "N/A",
			ConfidenceOrRange:  "Prenatal (Loss)",
			SummaryLine:        "Heart health is not applicable; prenatal loss occurred prior to live birth.",
			HeartHealthSource:  HeartHealthSourceNone,
			DevelopmentalStage: StagePrenatal,
			EffectiveLifecycle: LifecycleDeceased,
			Gender:             in.Gender,
			AgeSource:          ageSrc,
			DiscoveryMode:      discovery,
			SimulationMode:     simMode,
			LockState:          LockStateNotApplicable,
			ReferenceDate:      *effectiveDOD,
			Applicable:         false,
			IsDeceased:         true,
			IsPrenatalLoss:     true,
			IsImmutableReplay:  isImmutableReplay,
			ProfileMissing:     in.HealthProfile == nil,
		}, nil
	}

	effState := LifecycleConceived
	if in.LifecycleState == LifecycleGestating {
		effState = LifecycleGestating
	}
	fogFiltered := effState == LifecycleConceived && discovery == DiscoveryModeRealisticFog && !in.IsGMSupervisoryView
	summary := "Heart health is not applicable during prenatal gestation prior to birth."
	if fogFiltered {
		summary = "Heart health is not applicable prior to birth."
	}

	return HeartHealthResult{
		FormattedValue:     "N/A",
		ConfidenceOrRange:  "Prenatal (Pre-birth)",
		SummaryLine:        summary,
		HeartHealthSource:  HeartHealthSourceNone,
		DevelopmentalStage: StagePrenatal,
		EffectiveLifecycle: effState,
		Gender:             in.Gender,
		AgeSource:          ageSrc,
		DiscoveryMode:      discovery,
		SimulationMode:     simMode,
		LockState:          LockStateNotApplicable,
		ReferenceDate:      simDate,
		Applicable:         false,
		FogFiltered:        fogFiltered,
		IsImmutableReplay:  isImmutableReplay,
		ProfileMissing:     in.HealthProfile == nil,
	}, nil
}

func computeBornHeartHealth(
	in HeartHealthInput,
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
) HeartHealthResult {
	revealClinical := discovery == DiscoveryModeClinicalTransparent || in.IsGMSupervisoryView

	// Defense-in-depth temporal isolation: ignore health or training snapshots
	// timestamped strictly after sim_tick so future updates never leak backward.
	usableProfile := maskFutureHealthProfile(in.HealthProfile, simTime)
	usableTraining := maskFutureTrainingState(in.TrainingState, simTime)
	profileMissing := usableProfile == nil || !hasAnyHealthSignal(usableProfile)

	gestLoad := evaluateGestationalCardioLoad(in, simTime, isDeceased, revealClinical)
	tier, source := resolveHeartHealthTier(stage, in.Gender, usableProfile, usableTraining)
	trainingCtx := evaluateTrainingAdaptation(stage, tier, usableTraining, isDeceased, isImmutableReplay)

	lockState, rpMutable, reappOpen := resolveHeartHealthLockState(
		in.Gender,
		isDeceased,
		isImmutableReplay,
		gestLoad,
	)

	wakingGuidance := buildWakingHeartRateGuidance(
		stage,
		tier,
		usableProfile,
		trainingCtx,
		gestLoad.active,
		isDeceased,
		isImmutableReplay,
	)
	bpGuidance := buildBloodPressureGuidance(
		stage,
		tier,
		usableProfile,
		in.IsNonOBloodGroup,
		gestLoad.active,
	)
	vitalityGuidance := buildHealthVitalityGuidance(
		stage,
		tier,
		usableProfile,
		trainingCtx,
		isDeceased,
		isImmutableReplay,
	)

	fogFiltered := gestLoad.fogSuppressed ||
		(!isDeceased && in.Gender == GenderFemale && !gestLoad.active && in.FemaleCyclePhaseIndicatesPregnant && !revealClinical)

	label := heartHealthLabel(tier)
	confRange := buildConfidenceOrRange(stage, source, isDeceased)
	summary := buildBornSummaryLine(stage, tier, source, trainingCtx, gestLoad.active, isDeceased, isImmutableReplay)

	return HeartHealthResult{
		TrainingAdaptation:                   &trainingCtx,
		WakingHeartRateGuidance:              &wakingGuidance,
		BloodPressureGuidance:                &bpGuidance,
		HealthVitalityGuidance:               &vitalityGuidance,
		FormattedValue:                       label,
		ConfidenceOrRange:                    confRange,
		SummaryLine:                          summary,
		HeartHealth:                          tier,
		HeartHealthLabel:                     label,
		HeartHealthSource:                    source,
		DevelopmentalStage:                   stage,
		EffectiveLifecycle:                   effState,
		Gender:                               in.Gender,
		AgeSource:                            ageSrc,
		DiscoveryMode:                        discovery,
		SimulationMode:                       simMode,
		LockState:                            lockState,
		ReferenceDate:                        refDate,
		AgeYearsDecimal:                      ageDecimal,
		HeartHealthTierRank:                  heartHealthRank(tier),
		Applicable:                           true,
		FogFiltered:                          fogFiltered,
		IsBorn:                               true,
		IsDeceased:                           isDeceased,
		IsPrenatalLoss:                       false,
		IsImmutableReplay:                    isImmutableReplay,
		ProfileMissing:                       profileMissing,
		HeartHealthCappedAtDeath:             isDeceased,
		RPTrainingMutable:                    rpMutable,
		ReappearancePregnancyWriteWindowOpen: reappOpen,
		GestationalCardioLoadActive:          gestLoad.active,
		CardiovascularContraindicationCue:    tier == HeartHealthIll,
	}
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

func hasAnyHealthSignal(hp *HealthProfileInput) bool {
	if hp == nil {
		return false
	}
	return hp.HeartHealth != "" ||
		hp.WakingHeartRateBPM != nil ||
		hp.BloodPressureSystolicMMHG != nil ||
		hp.BloodPressureDiastolicMMHG != nil ||
		hp.RespiratoryHealth != "" ||
		hp.VO2MaxMLKGMin != nil ||
		hp.MuscleCondition != "" ||
		hp.MetabolicHealth != "" ||
		hp.ImmuneHealth != "" ||
		hp.SleepRecoveryQuality != "" ||
		hp.StressLevel != ""
}

func resolveHeartHealthTier(
	stage DevelopmentalStage,
	gender Gender,
	profile *HealthProfileInput,
	training *RolePlayTrainingInput,
) (HeartHealth, HeartHealthSource) {
	if profile != nil && profile.HeartHealth != "" {
		return profile.HeartHealth, HeartHealthSourceCanonicalProfile
	}

	hasBiomarkers := profile != nil && hasAnyHealthSignal(profile)
	hasTraining := training != nil && isStageTrainingEligible(stage)
	if !hasBiomarkers && !hasTraining {
		return HeartHealthHealthyNormal, HeartHealthSourceMissingProfileBaseline
	}

	tier := inferHeartHealthFromSignals(stage, gender, profile, training)
	if hasBiomarkers {
		return tier, HeartHealthSourcePhysiologicalInference
	}
	return tier, HeartHealthSourceTrainingInferred
}

func inferHeartHealthFromSignals(
	stage DevelopmentalStage,
	gender Gender,
	profile *HealthProfileInput,
	training *RolePlayTrainingInput,
) HeartHealth {
	if hasHardClinicalIllMarker(stage, profile) {
		return HeartHealthIll
	}

	score := inferredBaseScore
	if profile != nil {
		score += wakingHRScoreDelta(stage, profile.WakingHeartRateBPM)
		score += bloodPressureScoreDelta(stage, profile.BloodPressureSystolicMMHG, profile.BloodPressureDiastolicMMHG)
		score += respiratoryScoreDelta(profile.RespiratoryHealth)
		score += vo2MaxScoreDelta(stage, gender, profile.VO2MaxMLKGMin)
		score += companionSystemicScoreDelta(profile)
	}
	if training != nil && isStageTrainingEligible(stage) {
		score += trainingInferenceScoreDelta(training)
	}

	switch {
	case score < inferredIllThreshold:
		return HeartHealthIll
	case score < inferredNotSportyMax:
		return HeartHealthHealthyNotSporty
	case score >= inferredSportyThreshold && isStageTrainingEligible(stage):
		return HeartHealthHealthySporty
	default:
		return HeartHealthHealthyNormal
	}
}

func hasHardClinicalIllMarker(stage DevelopmentalStage, profile *HealthProfileInput) bool {
	if profile == nil {
		return false
	}
	if profile.RespiratoryHealth == RespiratoryImpaired {
		return true
	}
	if profile.MetabolicHealth == MetabolicImpaired && profile.ImmuneHealth == ImmuneCompromised {
		return true
	}
	if profile.BloodPressureSystolicMMHG != nil && profile.BloodPressureDiastolicMMHG != nil {
		sys := *profile.BloodPressureSystolicMMHG
		dia := *profile.BloodPressureDiastolicMMHG
		if isHypertensiveForStage(stage, sys, dia) || isSeverelyHypotensiveForStage(stage, sys, dia) {
			return true
		}
	}
	if profile.WakingHeartRateBPM != nil {
		hr := *profile.WakingHeartRateBPM
		if isClinicallyAbnormalHRForStage(stage, hr, profile.RespiratoryHealth) {
			return true
		}
	}
	return false
}

func isHypertensiveForStage(stage DevelopmentalStage, sys, dia int32) bool {
	switch stage {
	case StageNewborn, StageInfant:
		return sys >= 115 || dia >= 75
	case StageChild:
		return sys >= 125 || dia >= 82
	case StageAdolescent:
		return sys >= 135 || dia >= 88
	case StageElder:
		return sys >= 145 || dia >= 92
	default:
		return sys >= 140 || dia >= 90
	}
}

func isSeverelyHypotensiveForStage(stage DevelopmentalStage, sys, dia int32) bool {
	switch stage {
	case StageNewborn:
		return sys < 55 || dia < 32
	case StageInfant:
		return sys < 65 || dia < 38
	case StageChild:
		return sys < 75 || dia < 45
	default:
		return sys < 82 || dia < 50
	}
}

func isClinicallyAbnormalHRForStage(stage DevelopmentalStage, hr float64, resp RespiratoryHealth) bool {
	switch stage {
	case StageNewborn, StageInfant:
		return hr >= 165.0 || hr < 85.0
	case StageChild:
		return hr >= 125.0 || hr < 55.0
	case StageAdolescent:
		return hr >= 100.0 || (hr < 45.0 && resp != RespiratoryAthletic)
	case StageElder:
		return hr >= 98.0 || (hr < 42.0 && resp != RespiratoryAthletic)
	default:
		return hr >= 100.0 || (hr < 38.0 && resp != RespiratoryAthletic)
	}
}

func wakingHRScoreDelta(stage DevelopmentalStage, hrPtr *float64) float64 {
	if hrPtr == nil {
		return 0.0
	}
	hr := *hrPtr
	switch stage {
	case StageNewborn, StageInfant:
		if hr > 145.0 {
			return -12.0
		}
		return 0.0
	case StageChild:
		switch {
		case hr <= 85.0:
			return 8.0
		case hr <= 105.0:
			return 0.0
		default:
			return -12.0
		}
	case StageAdolescent:
		switch {
		case hr <= 66.0:
			return 12.0
		case hr <= 78.0:
			return 2.0
		case hr <= 88.0:
			return -12.0
		default:
			return -22.0
		}
	case StageElder:
		switch {
		case hr <= 62.0:
			return 15.0
		case hr <= 76.0:
			return 2.0
		case hr <= 90.0:
			return -14.0
		default:
			return -24.0
		}
	default:
		switch {
		case hr <= 59.0:
			return 16.0
		case hr <= 74.0:
			return 2.0
		case hr <= 90.0:
			return -14.0
		default:
			return -25.0
		}
	}
}

func bloodPressureScoreDelta(stage DevelopmentalStage, sysPtr, diaPtr *int32) float64 {
	if sysPtr == nil || diaPtr == nil {
		return 0.0
	}
	sys := *sysPtr
	dia := *diaPtr
	if stage == StageNewborn || stage == StageInfant || stage == StageChild {
		return 0.0
	}
	switch {
	case sys <= 118 && dia <= 76:
		return 6.0
	case sys <= 125 && dia <= 81:
		return 0.0
	case sys <= 134 && dia <= 87:
		return -8.0
	default:
		return -18.0
	}
}

func respiratoryScoreDelta(resp RespiratoryHealth) float64 {
	switch resp {
	case RespiratoryAthletic:
		return 14.0
	case RespiratoryNormal:
		return 0.0
	case RespiratoryBelowAverage:
		return -10.0
	case RespiratoryImpaired:
		return -30.0
	default:
		return 0.0
	}
}

func vo2MaxScoreDelta(stage DevelopmentalStage, gender Gender, vo2Ptr *float64) float64 {
	if vo2Ptr == nil || stage == StageNewborn || stage == StageInfant {
		return 0.0
	}
	vo2 := *vo2Ptr
	athleticCut := 48.0
	lowCut := 32.0
	if gender == GenderFemale {
		athleticCut = 42.0
		lowCut = 27.0
	}
	if stage == StageElder {
		athleticCut -= 10.0
		lowCut -= 7.0
	}
	switch {
	case vo2 >= athleticCut:
		return 12.0
	case vo2 <= lowCut:
		return -12.0
	default:
		return 0.0
	}
}

func companionSystemicScoreDelta(profile *HealthProfileInput) float64 {
	delta := 0.0
	switch profile.MuscleCondition {
	case MuscleConditionSporty:
		delta += 6.0
	case MuscleConditionBodyBuilder:
		delta += 3.0
	case MuscleConditionWeak:
		delta -= 7.0
	}
	switch profile.MetabolicHealth {
	case MetabolicOptimal:
		delta += 4.0
	case MetabolicBorderline:
		delta -= 6.0
	case MetabolicImpaired:
		delta -= 14.0
	}
	switch profile.ImmuneHealth {
	case ImmuneRobust:
		delta += 2.0
	case ImmuneBelowAverage:
		delta -= 3.0
	case ImmuneCompromised:
		delta -= 10.0
	}
	switch profile.SleepRecoveryQuality {
	case SleepRecoveryOptimal:
		delta += 3.0
	case SleepRecoveryFair:
		delta -= 2.0
	case SleepRecoveryPoor:
		delta -= 6.0
	}
	switch profile.StressLevel {
	case StressLevelLow:
		delta += 2.0
	case StressLevelElevated:
		delta -= 3.0
	case StressLevelHigh:
		delta -= 7.0
	}
	return delta
}

func trainingInferenceScoreDelta(training *RolePlayTrainingInput) float64 {
	status := normalizeTrainingStatus(training)
	if status == TrainingStatusDeconditioning || status == TrainingStatusPaused {
		return -14.0
	}
	if status == TrainingStatusResting {
		return 0.0
	}

	sustainedBonus := training.SustainedWeeks == nil || *training.SustainedWeeks >= strongAdaptationWeeks
	consistencyOK := training.TrainingConsistencyPct == nil || *training.TrainingConsistencyPct >= strongConsistencyPct
	highVolume := training.WeeklyCardioMinutes != nil && *training.WeeklyCardioMinutes >= enduranceWeeklyMinFloor

	switch training.CardioTrainingLevel {
	case CardioTrainingSedentary:
		return -14.0
	case CardioTrainingLight:
		return -3.0
	case CardioTrainingModerate:
		if highVolume && sustainedBonus && consistencyOK {
			return 12.0
		}
		return 4.0
	case CardioTrainingEndurance, CardioTrainingIntense:
		if sustainedBonus && consistencyOK {
			return 18.0
		}
		return 10.0
	default:
		if highVolume && sustainedBonus && consistencyOK {
			return 16.0
		}
		return 0.0
	}
}

func isStageTrainingEligible(stage DevelopmentalStage) bool {
	return stage == StageChild || stage == StageAdolescent || stage == StageAdult || stage == StageElder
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

func evaluateTrainingAdaptation(
	stage DevelopmentalStage,
	tier HeartHealth,
	training *RolePlayTrainingInput,
	isDeceased bool,
	isImmutableReplay bool,
) TrainingAdaptationContext {
	eligible := isStageTrainingEligible(stage)
	ctx := TrainingAdaptationContext{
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
		ctx.TrainingTrend = TrainingTrendHistoricalSealed
		ctx.HasActiveRPTraining = false
		ctx.Narrative = "Cardiovascular conditioning history is sealed; live role-play training adjustments do not alter historical ticks."
		return ctx
	}

	if !eligible {
		ctx.TrainingTrend = TrainingTrendDevelopmentalBaseline
		ctx.HasActiveRPTraining = false
		ctx.Narrative = fmt.Sprintf("Structured aerobic training does not apply during the %s developmental stage.", stageLowerLabel(stage))
		return ctx
	}

	if training == nil {
		ctx.TrainingTrend = TrainingTrendInactive
		ctx.Narrative = "No active role-play cardio training regimen recorded; cardiovascular tier reflects baseline lifestyle state."
		return ctx
	}

	trend, target, narrative := classifyLiveTrainingTrend(tier, training, ctx.ActivityStatus)
	ctx.TrainingTrend = trend
	ctx.NextTargetTier = target
	ctx.Narrative = narrative
	return ctx
}

func classifyLiveTrainingTrend(
	tier HeartHealth,
	training *RolePlayTrainingInput,
	status TrainingActivityStatus,
) (TrainingTrend, HeartHealth, string) {
	if tier == HeartHealthIll {
		return classifyIllTrainingTrend(training, status)
	}
	if status == TrainingStatusDeconditioning || status == TrainingStatusPaused {
		return classifyDeconditioningTrend(tier)
	}
	if status == TrainingStatusResting {
		return TrainingTrendMaintaining, "", "Short restorative rest preserves the current cardiovascular conditioning baseline."
	}

	sustained := training.SustainedWeeks == nil || *training.SustainedWeeks >= sustainedAdaptationWeeks
	weeklyMin := 0
	if training.WeeklyCardioMinutes != nil {
		weeklyMin = *training.WeeklyCardioMinutes
	}

	switch tier {
	case HeartHealthHealthyNotSporty:
		if training.CardioTrainingLevel == CardioTrainingEndurance || training.CardioTrainingLevel == CardioTrainingIntense {
			if sustained {
				return TrainingTrendImproving, HeartHealthHealthyNormal,
					"Sustained high-volume aerobic role-play training is progressively improving cardiovascular conditioning toward Healthy (Normal)."
			}
			return TrainingTrendImproving, HeartHealthHealthyNormal,
				"Newly initiated endurance role-play training is beginning aerobic adaptation toward Healthy (Normal)."
		}
		if training.CardioTrainingLevel == CardioTrainingModerate || weeklyMin >= moderateWeeklyMinFloor {
			return TrainingTrendImproving, HeartHealthHealthyNormal,
				"Consistent moderate cardio role-play training supports gradual progression toward Healthy (Normal)."
		}
		return TrainingTrendMaintaining, "", "Low-volume or sedentary activity maintains the current Healthy (Not Sporty) baseline."

	case HeartHealthHealthyNormal:
		if training.CardioTrainingLevel == CardioTrainingEndurance || training.CardioTrainingLevel == CardioTrainingIntense || weeklyMin >= enduranceWeeklyMinFloor {
			if sustained {
				return TrainingTrendImproving, HeartHealthHealthySporty,
					"Sustained endurance role-play conditioning is elevating aerobic efficiency toward Healthy (Sporty)."
			}
			return TrainingTrendImproving, HeartHealthHealthySporty,
				"Early endurance role-play conditioning is building aerobic reserve toward Healthy (Sporty)."
		}
		if training.CardioTrainingLevel == CardioTrainingSedentary {
			return TrainingTrendDeconditioning, HeartHealthHealthyNotSporty,
				"Sedentary role-play habits risk gradual deconditioning toward Healthy (Not Sporty)."
		}
		return TrainingTrendMaintaining, "", "Regular moderate cardio activity sustains balanced Healthy (Normal) cardiovascular fitness."

	default: // HeartHealthHealthySporty
		if training.CardioTrainingLevel == CardioTrainingSedentary || training.CardioTrainingLevel == CardioTrainingLight {
			return TrainingTrendDeconditioning, HeartHealthHealthyNormal,
				"Reduced aerobic volume below athletic thresholds allows gradual drift toward Healthy (Normal)."
		}
		if status == TrainingStatusTapering {
			return TrainingTrendMaintaining, "", "Structured tapering preserves athletic Healthy (Sporty) cardiovascular efficiency while promoting recovery."
		}
		return TrainingTrendMaintaining, "", "Sustained athletic aerobic conditioning maintains peak Healthy (Sporty) cardiovascular efficiency."
	}
}

func classifyIllTrainingTrend(
	training *RolePlayTrainingInput,
	status TrainingActivityStatus,
) (TrainingTrend, HeartHealth, string) {
	if status == TrainingStatusDeconditioning || status == TrainingStatusPaused || status == TrainingStatusResting {
		return TrainingTrendClinicallyConstrained, "",
			"Compromised cardiovascular status constrains exertion; medical rest and gradual supervised recovery are advised."
	}
	switch training.CardioTrainingLevel {
	case CardioTrainingEndurance, CardioTrainingIntense:
		return TrainingTrendClinicallyConstrained, "",
			"Intense cardio training is clinically contraindicated during Ill heart health; scale back to supervised low-impact recovery."
	case CardioTrainingLight, CardioTrainingModerate:
		return TrainingTrendRecovering, HeartHealthHealthyNotSporty,
			"Gentle, supervised aerobic recovery supports cautious rehabilitation toward Healthy (Not Sporty)."
	default:
		return TrainingTrendClinicallyConstrained, "",
			"Cardiovascular status remains Ill; clinical stabilization precedes structured aerobic progression."
	}
}

func classifyDeconditioningTrend(tier HeartHealth) (TrainingTrend, HeartHealth, string) {
	switch tier {
	case HeartHealthHealthySporty:
		return TrainingTrendDeconditioning, HeartHealthHealthyNormal,
			"Paused or deconditioning training gradually tapers athletic conditioning toward Healthy (Normal)."
	case HeartHealthHealthyNormal:
		return TrainingTrendDeconditioning, HeartHealthHealthyNotSporty,
			"Prolonged deconditioning gradually reduces aerobic conditioning toward Healthy (Not Sporty)."
	default:
		return TrainingTrendMaintaining, "", "Inactive lifestyle maintains a non-athletic cardiovascular baseline."
	}
}

func evaluateGestationalCardioLoad(
	in HeartHealthInput,
	simTime time.Time,
	isDeceased bool,
	revealClinical bool,
) evaluatedGestationLoad {
	// Strictly suppress obstetric cardiovascular cues for MALE or post-birth deceased characters.
	if in.Gender != GenderFemale || isDeceased {
		return evaluatedGestationLoad{}
	}
	p := in.ActivePregnancy
	if p == nil || p.StartedAtSim.UTC().After(simTime) {
		return evaluatedGestationLoad{}
	}
	if p.Outcome == PregnancyOutcomePrenatalLoss && p.LossStage == PrenatalLossPreImplantation {
		if !revealClinical {
			return evaluatedGestationLoad{fogSuppressed: true}
		}
		return evaluatedGestationLoad{}
	}

	resolvedAtSim := p.ResolvedAtSim != nil && !simTime.Before(p.ResolvedAtSim.UTC())
	if resolvedAtSim {
		// Recovery window after delivery/loss: cardiovascular load subsides
		// toward baseline; only ongoing gestation carries active plasma-volume
		// load, while reappearance window remains open through recovery_end_sim.
		inRecovery := p.RecoveryEndSim != nil && !simTime.After(p.RecoveryEndSim.UTC())
		if !inRecovery {
			return evaluatedGestationLoad{}
		}
		observable := p.IsClinicallyRecognized || revealClinical
		if !observable {
			return evaluatedGestationLoad{fogSuppressed: true}
		}
		isReapp := p.IsReappearancePregnancy || in.ActiveReappearancePregnancyID != ""
		return evaluatedGestationLoad{active: false, isReappearance: isReapp}
	}

	observable := p.IsClinicallyRecognized || revealClinical
	if !observable {
		return evaluatedGestationLoad{fogSuppressed: true}
	}
	isReapp := p.IsReappearancePregnancy || in.ActiveReappearancePregnancyID != ""
	return evaluatedGestationLoad{active: true, isReappearance: isReapp}
}

func resolveHeartHealthLockState(
	gender Gender,
	isDeceased bool,
	isImmutableReplay bool,
	gestLoad evaluatedGestationLoad,
) (HeartHealthLockState, bool, bool) {
	if isDeceased {
		return LockStateDeceasedSealed, false, false
	}
	if !isImmutableReplay {
		return LockStateLivePrimaryMutable, true, false
	}
	if gender == GenderFemale && gestLoad.isReappearance && !gestLoad.fogSuppressed {
		return LockStateReplayImmutablePregnancyMutable, false, true
	}
	return LockStateReplayImmutableSealed, false, false
}

func buildConfidenceOrRange(stage DevelopmentalStage, source HeartHealthSource, isDeceased bool) string {
	stageTitle := stageDisplayLabel(stage)
	if isDeceased {
		return fmt.Sprintf("Final Sealed %s Cardiovascular Tier (4-State Scale)", stageTitle)
	}
	switch source {
	case HeartHealthSourceMissingProfileBaseline:
		return fmt.Sprintf("Baseline Default — Health Profile Pending (%s)", stageTitle)
	case HeartHealthSourcePhysiologicalInference:
		return fmt.Sprintf("Biomarker-Inferred %s Cardiovascular Tier (4-State Scale)", stageTitle)
	case HeartHealthSourceTrainingInferred:
		return fmt.Sprintf("Training-Inferred %s Cardiovascular Tier (4-State Scale)", stageTitle)
	default:
		return fmt.Sprintf("%s Cardiovascular Tier (4-State Scale: Ill to Healthy Sporty)", stageTitle)
	}
}

func buildBornSummaryLine(
	stage DevelopmentalStage,
	tier HeartHealth,
	source HeartHealthSource,
	training TrainingAdaptationContext,
	gestationalLoadActive bool,
	isDeceased bool,
	isImmutableReplay bool,
) string {
	parts := make([]string, 0, 5)
	parts = append(parts, fmt.Sprintf("%s cardiovascular classification (%s) for %s stage.",
		heartHealthLabel(tier),
		tier,
		stageLowerLabel(stage),
	))
	switch source {
	case HeartHealthSourceMissingProfileBaseline:
		parts = append(parts, "Character health profile is absent at this simulation tick; defaulting to age-stage Healthy (Normal) baseline.")
	case HeartHealthSourcePhysiologicalInference:
		parts = append(parts, "Inferred deterministically from companion clinical biomarkers.")
	case HeartHealthSourceTrainingInferred:
		parts = append(parts, "Inferred deterministically from active role-play training state.")
	}
	if gestationalLoadActive {
		parts = append(parts, "Active pregnancy adds physiological hemodynamic load.")
	}
	if isDeceased {
		parts = append(parts, "Final recorded cardiovascular state sealed at date of death.")
	} else if isImmutableReplay {
		parts = append(parts, "Historical replay mode is sealed against manual lifestyle edits.")
	} else if training.HasActiveRPTraining {
		if training.CardioTrainingLevel != "" {
			parts = append(parts, fmt.Sprintf("Active %s cardio training (%s).",
				strings.ToLower(string(training.CardioTrainingLevel)),
				strings.ToLower(string(training.TrainingTrend)),
			))
		} else {
			parts = append(parts, fmt.Sprintf("Active cardio training (%s).",
				strings.ToLower(string(training.TrainingTrend)),
			))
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

func heartHealthRank(tier HeartHealth) int32 {
	switch tier {
	case HeartHealthIll:
		return 1
	case HeartHealthHealthyNotSporty:
		return 2
	case HeartHealthHealthyNormal:
		return 3
	case HeartHealthHealthySporty:
		return 4
	default:
		return 0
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

func validateHeartHealthInput(in HeartHealthInput) error {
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

func validateDates(in HeartHealthInput) error {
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
	if err := validateHealthProfileEnums(hp); err != nil {
		return err
	}
	return validateHealthProfileMeasurements(hp)
}

func validateHealthProfileEnums(hp *HealthProfileInput) error {
	switch hp.HeartHealth {
	case "", HeartHealthIll, HeartHealthHealthyNotSporty, HeartHealthHealthyNormal, HeartHealthHealthySporty:
	default:
		return fmt.Errorf("%w: unsupported heart_health %q", ErrInvalidArgument, hp.HeartHealth)
	}
	switch hp.RespiratoryHealth {
	case "", RespiratoryImpaired, RespiratoryBelowAverage, RespiratoryNormal, RespiratoryAthletic:
	default:
		return fmt.Errorf("%w: unsupported respiratory_health %q", ErrInvalidArgument, hp.RespiratoryHealth)
	}
	switch hp.MuscleCondition {
	case "", MuscleConditionWeak, MuscleConditionNormal, MuscleConditionSporty, MuscleConditionBodyBuilder:
	default:
		return fmt.Errorf("%w: unsupported muscle_condition %q", ErrInvalidArgument, hp.MuscleCondition)
	}
	switch hp.MetabolicHealth {
	case "", MetabolicImpaired, MetabolicBorderline, MetabolicNormal, MetabolicOptimal:
	default:
		return fmt.Errorf("%w: unsupported metabolic_health %q", ErrInvalidArgument, hp.MetabolicHealth)
	}
	switch hp.ImmuneHealth {
	case "", ImmuneCompromised, ImmuneBelowAverage, ImmuneNormal, ImmuneRobust:
	default:
		return fmt.Errorf("%w: unsupported immune_health %q", ErrInvalidArgument, hp.ImmuneHealth)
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
	return nil
}

func validateHealthProfileMeasurements(hp *HealthProfileInput) error {
	if hp.WakingHeartRateBPM != nil {
		hr := *hp.WakingHeartRateBPM
		if math.IsNaN(hr) || math.IsInf(hr, 0) || hr < minWakingHRBPM || hr > maxWakingHRBPM {
			return fmt.Errorf("%w: waking_heart_rate_bpm %v must be in [%.0f, %.0f]",
				ErrInvalidArgument, hr, minWakingHRBPM, maxWakingHRBPM)
		}
	}
	if hp.VO2MaxMLKGMin != nil {
		vo2 := *hp.VO2MaxMLKGMin
		if math.IsNaN(vo2) || math.IsInf(vo2, 0) || vo2 < minVO2MaxMLKGMin || vo2 > maxVO2MaxMLKGMin {
			return fmt.Errorf("%w: vo2_max_ml_kg_min %v must be in [%.0f, %.0f]",
				ErrInvalidArgument, vo2, minVO2MaxMLKGMin, maxVO2MaxMLKGMin)
		}
	}
	if hp.BloodPressureSystolicMMHG != nil {
		sys := *hp.BloodPressureSystolicMMHG
		if sys < minSystolicMMHG || sys > maxSystolicMMHG {
			return fmt.Errorf("%w: blood_pressure_systolic_mmhg %d must be in [%d, %d]",
				ErrInvalidArgument, sys, minSystolicMMHG, maxSystolicMMHG)
		}
	}
	if hp.BloodPressureDiastolicMMHG != nil {
		dia := *hp.BloodPressureDiastolicMMHG
		if dia < minDiastolicMMHG || dia > maxDiastolicMMHG {
			return fmt.Errorf("%w: blood_pressure_diastolic_mmhg %d must be in [%d, %d]",
				ErrInvalidArgument, dia, minDiastolicMMHG, maxDiastolicMMHG)
		}
	}
	if hp.BloodPressureSystolicMMHG != nil && hp.BloodPressureDiastolicMMHG != nil &&
		*hp.BloodPressureSystolicMMHG <= *hp.BloodPressureDiastolicMMHG {
		return fmt.Errorf("%w: blood_pressure_systolic_mmhg (%d) must exceed blood_pressure_diastolic_mmhg (%d)",
			ErrInvalidArgument, *hp.BloodPressureSystolicMMHG, *hp.BloodPressureDiastolicMMHG)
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
		return fmt.Errorf("%w: unsupported active_pregnancy.outcome %q", ErrInvalidArgument, p.Outcome)
	}
	switch p.LossStage {
	case "", PrenatalLossPreImplantation, PrenatalLossEarlyMiscarriage, PrenatalLossLateMiscarriage, PrenatalLossStillbirth:
	default:
		return fmt.Errorf("%w: unsupported active_pregnancy.loss_stage %q", ErrInvalidArgument, p.LossStage)
	}
	if p.ResolvedAtSim != nil && p.ResolvedAtSim.UTC().Before(p.StartedAtSim.UTC()) {
		return fmt.Errorf("%w: active_pregnancy.resolved_at_sim precedes started_at_sim", ErrInvalidArgument)
	}
	if p.RecoveryEndSim != nil && p.RecoveryEndSim.UTC().Before(p.StartedAtSim.UTC()) {
		return fmt.Errorf("%w: active_pregnancy.recovery_end_sim precedes started_at_sim", ErrInvalidArgument)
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
	annivYear := dob.Year + completedYears
	anniv := clampBirthday(annivYear, dob.Month, dob.Day)
	nextAnniv := clampBirthday(annivYear+1, dob.Month, dob.Day)

	spanDays := nextAnniv.daysSinceEpoch() - anniv.daysSinceEpoch()
	if spanDays <= 0 {
		return float64(completedYears)
	}
	elapsedDays := ref.daysSinceEpoch() - anniv.daysSinceEpoch()
	frac := float64(elapsedDays) / float64(spanDays)
	val := float64(completedYears) + frac
	return math.Round(val*decimalScale) / decimalScale
}

func clampBirthday(year, month, day int) SimDate {
	maxDay := daysInMonth(year, month)
	if day > maxDay {
		day = maxDay
	}
	return SimDate{Year: year, Month: month, Day: day}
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
