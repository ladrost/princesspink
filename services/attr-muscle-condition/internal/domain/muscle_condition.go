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
	AttributeKey = "attr-muscle-condition"

	// DisplayName is the user-visible character sheet label for muscle condition.
	DisplayName = "Muscle Condition"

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

	minHeightCM       = 20.0
	maxHeightCM       = 275.0
	minWeightKG       = 0.3
	maxWeightKG       = 350.0
	minWakingHRBPM    = 30.0
	maxWakingHRBPM    = 220.0
	minSystolicMMHG   = 50
	maxSystolicMMHG   = 260
	minDiastolicMMHG  = 30
	maxDiastolicMMHG  = 160
	minVO2MaxMLKGMin  = 10.0
	maxVO2MaxMLKGMin  = 95.0
	maxWeeklyStrength = 1800
	maxSustainedWeeks = 5200
	maxDepAgeYears    = 200.0
	ageConsistencyTol = 0.02

	inferredBaseScore            = 58.0
	inferredWeakThreshold        = 38.0
	inferredSportyThreshold      = 76.0
	inferredBodyBuilderThreshold = 93.0
	sustainedAdaptationWeeks     = 4
	strongAdaptationWeeks        = 8
	hypertrophyAdaptationWeeks   = 12
	strongConsistencyPct         = 70.0
	hypertrophyConsistencyPct    = 80.0
	moderateStrengthMinFloor     = 120
	hypertrophyStrengthMinFloor  = 240
)

// MuscleCondition classifies musculoskeletal conditioning across PrincessPink's
// four canonical clinical tiers (Concept §2.4, types.proto).
type MuscleCondition string

const (
	// MuscleConditionWeak indicates low skeletal muscle mass, tone, or conditioning.
	MuscleConditionWeak MuscleCondition = "WEAK"

	// MuscleConditionNormal indicates everyday functional muscular development.
	MuscleConditionNormal MuscleCondition = "NORMAL"

	// MuscleConditionSporty indicates athletic, well-toned musculature with strong lean mass.
	MuscleConditionSporty MuscleCondition = "SPORTY"

	// MuscleConditionBodyBuilder indicates heavily developed skeletal muscle hypertrophy.
	MuscleConditionBodyBuilder MuscleCondition = "BODY_BUILDER"
)

// MuscleConditionSource identifies how the resolved muscle_condition tier was
// determined at sim_tick.
type MuscleConditionSource string

const (
	// MuscleConditionSourceNone indicates muscle condition is not applicable (unconceived or prenatal).
	MuscleConditionSourceNone MuscleConditionSource = "NONE"

	// MuscleConditionSourceCanonicalProfile indicates muscle_condition came
	// directly from the authoritative CHARACTER_HEALTH_PROFILE snapshot at sim_tick.
	MuscleConditionSourceCanonicalProfile MuscleConditionSource = "CANONICAL_PROFILE"

	// MuscleConditionSourcePhysiologicalInference indicates muscle_condition was
	// deterministically inferred from companion CHARACTER_HEALTH_PROFILE biomarkers
	// and anthropometric context when canonical muscle_condition was unspecified.
	MuscleConditionSourcePhysiologicalInference MuscleConditionSource = "PHYSIOLOGICAL_INFERENCE"

	// MuscleConditionSourceTrainingInferred indicates muscle_condition was
	// inferred from active role-play strength-training state when
	// CHARACTER_HEALTH_PROFILE was missing or unspecified.
	MuscleConditionSourceTrainingInferred MuscleConditionSource = "TRAINING_INFERRED"

	// MuscleConditionSourceMissingProfileBaseline indicates a born character lacked
	// a usable CHARACTER_HEALTH_PROFILE at sim_tick and defaulted deterministically
	// to the age-stage NORMAL baseline.
	MuscleConditionSourceMissingProfileBaseline MuscleConditionSource = "MISSING_PROFILE_BASELINE"
)

// MuscleConditionLockState reflects LIVE_PRIMARY mutability versus
// REPLAY_IMMUTABLE and post-mortality sealing rules (Concept §2.4, §2.8).
type MuscleConditionLockState string

const (
	// LockStateNotApplicable indicates an unconceived or prenatal character.
	LockStateNotApplicable MuscleConditionLockState = "NOT_APPLICABLE"

	// LockStateLivePrimaryMutable indicates an active LIVE_PRIMARY living
	// character eligible for Player RP strength-training updates and bounded GM
	// HEALTH_ADJUSTMENT mutations.
	LockStateLivePrimaryMutable MuscleConditionLockState = "LIVE_PRIMARY_MUTABLE"

	// LockStateReplayImmutableSealed indicates a living character in
	// REPLAY_IMMUTABLE mode whose musculoskeletal history is sealed against
	// manual RP training and GM adjustments.
	LockStateReplayImmutableSealed MuscleConditionLockState = "REPLAY_IMMUTABLE_SEALED"

	// LockStateReplayImmutablePregnancyMutable indicates a REPLAY_IMMUTABLE
	// female inside a clinically visible §2.8.3 reappearance pregnancy window
	// where manual RP/GM edits remain forbidden while allow-listed maternal
	// gestational simulation writes are open.
	LockStateReplayImmutablePregnancyMutable MuscleConditionLockState = "REPLAY_IMMUTABLE_PREGNANCY_MUTABLE"

	// LockStateDeceasedSealed indicates a post-birth deceased character whose
	// musculoskeletal state is permanently sealed at date_of_death.
	LockStateDeceasedSealed MuscleConditionLockState = "DECEASED_SEALED"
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
// evaluated by [CalculateMuscleCondition] (Concept §2.3).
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
	// DiscoveryModeRealisticFog conceals unconfirmed gestational cues and
	// subclinical conceptions for non-supervisory views.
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

// AgeSource records whether developmental age was supplied via upstream
// attr-biological-age (P2-10) or derived directly from snapshot identity dates.
type AgeSource string

const (
	// AgeSourceSnapshotIdentity indicates age was computed from identity dates at sim_tick.
	AgeSourceSnapshotIdentity AgeSource = "SNAPSHOT_IDENTITY"

	// AgeSourceDependencyBiologicalAge indicates age was validated and sourced from attr-biological-age.
	AgeSourceDependencyBiologicalAge AgeSource = "DEPENDENCY_BIOLOGICAL_AGE"
)

// HeartHealth classifies companion cardiovascular conditioning from CHARACTER_HEALTH_PROFILE.
type HeartHealth string

const (
	// HeartHealthIll indicates impaired cardiovascular function.
	HeartHealthIll HeartHealth = "ILL"

	// HeartHealthHealthyNotSporty indicates healthy non-athletic baseline.
	HeartHealthHealthyNotSporty HeartHealth = "HEALTHY_NOT_SPORTY"

	// HeartHealthHealthyNormal indicates normal healthy cardiovascular fitness.
	HeartHealthHealthyNormal HeartHealth = "HEALTHY_NORMAL"

	// HeartHealthHealthySporty indicates athletic cardiovascular conditioning.
	HeartHealthHealthySporty HeartHealth = "HEALTHY_SPORTY"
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

	// RespiratoryAthletic indicates high aerobic conditioning.
	RespiratoryAthletic RespiratoryHealth = "ATHLETIC"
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
	// SleepRecoveryPoor indicates chronic sleep deficit limiting myofibrillar recovery.
	SleepRecoveryPoor SleepRecoveryQuality = "POOR"

	// SleepRecoveryFair indicates mildly fragmented rest.
	SleepRecoveryFair SleepRecoveryQuality = "FAIR"

	// SleepRecoveryGood indicates healthy restorative sleep.
	SleepRecoveryGood SleepRecoveryQuality = "GOOD"

	// SleepRecoveryOptimal indicates deep restorative sleep consolidation.
	SleepRecoveryOptimal SleepRecoveryQuality = "OPTIMAL"
)

// StressLevel classifies HPA-axis allostatic psychological and physiological strain.
type StressLevel string

const (
	// StressLevelLow indicates low resting cortisol/allostatic strain.
	StressLevelLow StressLevel = "LOW"

	// StressLevelModerate indicates baseline everyday stress load.
	StressLevelModerate StressLevel = "MODERATE"

	// StressLevelElevated indicates sustained elevated stress load.
	StressLevelElevated StressLevel = "ELEVATED"

	// StressLevelHigh indicates acute or chronic high catabolic stress load.
	StressLevelHigh StressLevel = "HIGH"
)

// StrengthTrainingLevel classifies the Player's configured role-play resistance
// and strength training intensity supplied via rp-lifestyle-profile.
type StrengthTrainingLevel string

const (
	// StrengthTrainingSedentary indicates minimal structured resistance loading.
	StrengthTrainingSedentary StrengthTrainingLevel = "SEDENTARY"

	// StrengthTrainingLight indicates occasional bodyweight or functional conditioning.
	StrengthTrainingLight StrengthTrainingLevel = "LIGHT"

	// StrengthTrainingModerate indicates regular structured athletic resistance training.
	StrengthTrainingModerate StrengthTrainingLevel = "MODERATE"

	// StrengthTrainingHeavyHypertrophy indicates high-volume progressive hypertrophy training.
	StrengthTrainingHeavyHypertrophy StrengthTrainingLevel = "HEAVY_HYPERTROPHY"
)

// TrainingActivityStatus classifies the current progression phase of an active
// role-play strength-training routine.
type TrainingActivityStatus string

const (
	// TrainingStatusActive indicates ongoing progressive strength training.
	TrainingStatusActive TrainingActivityStatus = "ACTIVE"

	// TrainingStatusMaintaining indicates steady maintenance resistance loading.
	TrainingStatusMaintaining TrainingActivityStatus = "MAINTAINING"

	// TrainingStatusDeconditioning indicates reduced or lapsed resistance activity.
	TrainingStatusDeconditioning TrainingActivityStatus = "DECONDITIONING"

	// TrainingStatusPaused indicates a suspended training schedule.
	TrainingStatusPaused TrainingActivityStatus = "PAUSED"
)

// TrainingTrend summarizes the directional musculoskeletal conditioning trajectory.
type TrainingTrend string

const (
	// TrainingTrendInactive indicates no active role-play strength routine is configured.
	TrainingTrendInactive TrainingTrend = "INACTIVE"

	// TrainingTrendDevelopmentalBaseline indicates newborn/infant neuromuscular maturation.
	TrainingTrendDevelopmentalBaseline TrainingTrend = "DEVELOPMENTAL_BASELINE"

	// TrainingTrendHistoricalSealed indicates sealed REPLAY_IMMUTABLE or DECEASED history.
	TrainingTrendHistoricalSealed TrainingTrend = "HISTORICAL_SEALED"

	// TrainingTrendImproving indicates active resistance loading pushing toward a higher tier.
	TrainingTrendImproving TrainingTrend = "IMPROVING"

	// TrainingTrendMaintaining indicates routine sustaining the current musculoskeletal tier.
	TrainingTrendMaintaining TrainingTrend = "MAINTAINING"

	// TrainingTrendDeconditioning indicates low loading drifting toward a lower tier.
	TrainingTrendDeconditioning TrainingTrend = "DECONDITIONING"

	// TrainingTrendStageConstrained indicates heavy hypertrophy capped by prepubertal biology.
	TrainingTrendStageConstrained TrainingTrend = "STAGE_CONSTRAINED"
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

// AnthropometricsInput carries optional point-in-time height and weight
// measurements from CharacterStateSnapshot.anthropometrics used strictly as a
// supplementary context signal when canonical muscle_condition is unspecified.
type AnthropometricsInput struct {
	UpdatedAtSim *time.Time
	HeightCM     *float64
	WeightKG     *float64
}

// HealthProfileInput carries the parsed point-in-time CHARACTER_HEALTH_PROFILE
// snapshot from character-registry.
type HealthProfileInput struct {
	UpdatedAtSim               *time.Time
	WakingHeartRateBPM         *float64
	VO2MaxMLKGMin              *float64
	BloodPressureSystolicMMHG  *int32
	BloodPressureDiastolicMMHG *int32
	MuscleCondition            MuscleCondition
	HeartHealth                HeartHealth
	RespiratoryHealth          RespiratoryHealth
	MetabolicHealth            MetabolicHealth
	ImmuneHealth               ImmuneHealth
	SleepRecoveryQuality       SleepRecoveryQuality
	StressLevel                StressLevel
}

// RolePlayTrainingInput carries optional active role-play strength-training
// lifestyle state supplied via DependencyAttributeValue ("rp-lifestyle-profile").
type RolePlayTrainingInput struct {
	UpdatedAtSim           *time.Time
	WeeklyStrengthMinutes  *int
	TrainingConsistencyPct *float64
	SustainedWeeks         *int
	StrengthTrainingLevel  StrengthTrainingLevel
	ActivityStatus         TrainingActivityStatus
}

// PregnancyContext carries active or recovering female pregnancy metadata used
// strictly for REALISTIC_FOG anti-spoiler gating and §2.8.3 reappearance lock
// visibility on female characters.
type PregnancyContext struct {
	StartedAtSim            time.Time
	ResolvedAtSim           *time.Time
	RecoveryEndSim          *time.Time
	Outcome                 PregnancyOutcome
	LossStage               PrenatalLossStage
	IsClinicallyRecognized  bool
	IsReappearancePregnancy bool
}

// MuscleConditionInput supplies validated domain parameters for
// [CalculateMuscleCondition].
type MuscleConditionInput struct {
	SimTime                           time.Time
	ConceivedAtSim                    *time.Time
	DateOfBirth                       *SimDate
	DateOfDeath                       *SimDate
	BiologicalAge                     *BiologicalAgeDependency
	Anthropometrics                   *AnthropometricsInput
	HealthProfile                     *HealthProfileInput
	TrainingState                     *RolePlayTrainingInput
	ActivePregnancy                   *PregnancyContext
	ActiveReappearancePregnancyID     string
	Gender                            Gender
	LifecycleState                    LifecycleState
	DiscoveryMode                     DiscoveryMode
	SimulationMode                    SimulationMode
	IsGMSupervisoryView               bool
	IsImmutableReplay                 bool
	FemaleCyclePhaseIndicatesPregnant bool
}

// MuscleConditionResult is the deterministic output of [CalculateMuscleCondition],
// carrying the resolved four-tier muscle_condition classification, developmental
// growth and sarcopenia context, active strength-training adaptation, and
// downstream lean-mass clinical guidance for attr-bmi, attr-body-fat-index, and
// attr-health-vitality.
type MuscleConditionResult struct {
	DevelopmentalContext                 *DevelopmentalMuscleContext
	TrainingAdaptation                   *TrainingAdaptationContext
	BMIInterpretationGuidance            *BMIInterpretationGuidance
	BodyFatIndexGuidance                 *BodyFatIndexGuidance
	HealthVitalityGuidance               *HealthVitalityGuidance
	FormattedValue                       string
	ConfidenceOrRange                    string
	SummaryLine                          string
	MuscleCondition                      MuscleCondition
	MuscleConditionLabel                 string
	MuscleConditionSource                MuscleConditionSource
	DevelopmentalStage                   DevelopmentalStage
	EffectiveLifecycle                   LifecycleState
	Gender                               Gender
	AgeSource                            AgeSource
	DiscoveryMode                        DiscoveryMode
	SimulationMode                       SimulationMode
	LockState                            MuscleConditionLockState
	ReferenceDate                        SimDate
	AgeYearsDecimal                      float64
	MuscleConditionTierRank              int32
	Applicable                           bool
	FogFiltered                          bool
	IsBorn                               bool
	IsDeceased                           bool
	IsPrenatalLoss                       bool
	IsImmutableReplay                    bool
	ProfileMissing                       bool
	MuscleConditionCappedAtDeath         bool
	RPTrainingMutable                    bool
	ReappearancePregnancyWriteWindowOpen bool
	GestationalMusculoskeletalLoadActive bool
	MuscularWeightDistinctionActive      bool
}

type evaluatedGestationLoad struct {
	active         bool
	isReappearance bool
	fogSuppressed  bool
}

// CalculateMuscleCondition deterministically evaluates a character's
// musculoskeletal conditioning tier (WEAK | NORMAL | SPORTY | BODY_BUILDER),
// age-stage growth and sarcopenia annotations, active role-play resistance
// training adaptation, and downstream lean-mass interpretation guidance for
// attr-bmi, attr-body-fat-index, and attr-health-vitality.
//
// Pre-birth characters (unconceived, CONCEIVED, GESTATING, and prenatal losses)
// return Applicable == false with value "N/A". Born characters with missing or
// future-dated health profiles fall back deterministically without erroring,
// while post-birth deceased characters cap age and seal state at date_of_death.
func CalculateMuscleCondition(in MuscleConditionInput) (MuscleConditionResult, error) {
	if err := validateMuscleConditionInput(in); err != nil {
		return MuscleConditionResult{}, err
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

	years, totalDays := calendarDiffYearsAndDays(*effectiveDOB, refDate)
	snapAgeDecimal := decimalAgeYears(*effectiveDOB, refDate, years)
	snapStage := classifyDevelopmentalStage(years, totalDays)

	stage, ageDecimal, ageSrc, err := resolveBiologicalAge(snapStage, snapAgeDecimal, isDeceased, in.BiologicalAge)
	if err != nil {
		return MuscleConditionResult{}, err
	}

	return computeBornMuscleCondition(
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
	in MuscleConditionInput,
	discovery DiscoveryMode,
	simMode SimulationMode,
	isImmutableReplay bool,
	simDate SimDate,
) (MuscleConditionResult, error) {
	if err := validateUnconceivedDependency(in.BiologicalAge); err != nil {
		return MuscleConditionResult{}, err
	}
	ageSrc := AgeSourceSnapshotIdentity
	if in.BiologicalAge != nil {
		ageSrc = AgeSourceDependencyBiologicalAge
	}
	return MuscleConditionResult{
		FormattedValue:        "N/A",
		ConfidenceOrRange:     "Not Yet Conceived",
		SummaryLine:           "Muscle condition is not applicable; character is not yet conceived at the requested simulation tick.",
		MuscleConditionSource: MuscleConditionSourceNone,
		DevelopmentalStage:    StageUnspecified,
		EffectiveLifecycle:    LifecycleUnconceived,
		Gender:                in.Gender,
		AgeSource:             ageSrc,
		DiscoveryMode:         discovery,
		SimulationMode:        simMode,
		LockState:             LockStateNotApplicable,
		ReferenceDate:         simDate,
		Applicable:            false,
		IsImmutableReplay:     isImmutableReplay,
		ProfileMissing:        in.HealthProfile == nil,
	}, nil
}

func buildPrenatalResult(
	in MuscleConditionInput,
	discovery DiscoveryMode,
	simMode SimulationMode,
	isImmutableReplay bool,
	simDate SimDate,
	effectiveDOD *SimDate,
) (MuscleConditionResult, error) {
	isLoss := effectiveDOD != nil
	if err := validatePrenatalDependency(in.BiologicalAge, isLoss); err != nil {
		return MuscleConditionResult{}, err
	}

	ageSrc := AgeSourceSnapshotIdentity
	if in.BiologicalAge != nil {
		ageSrc = AgeSourceDependencyBiologicalAge
	}

	if isLoss {
		return MuscleConditionResult{
			FormattedValue:        "N/A",
			ConfidenceOrRange:     "Prenatal (Loss)",
			SummaryLine:           "Muscle condition is not applicable; prenatal loss occurred prior to live birth.",
			MuscleConditionSource: MuscleConditionSourceNone,
			DevelopmentalStage:    StagePrenatal,
			EffectiveLifecycle:    LifecycleDeceased,
			Gender:                in.Gender,
			AgeSource:             ageSrc,
			DiscoveryMode:         discovery,
			SimulationMode:        simMode,
			LockState:             LockStateNotApplicable,
			ReferenceDate:         *effectiveDOD,
			Applicable:            false,
			IsDeceased:            true,
			IsPrenatalLoss:        true,
			IsImmutableReplay:     isImmutableReplay,
			ProfileMissing:        in.HealthProfile == nil,
		}, nil
	}

	effState := LifecycleConceived
	if in.LifecycleState == LifecycleGestating {
		effState = LifecycleGestating
	}
	fogFiltered := effState == LifecycleConceived && discovery == DiscoveryModeRealisticFog && !in.IsGMSupervisoryView
	summary := "Muscle condition is not applicable during prenatal gestation prior to birth."
	if fogFiltered {
		summary = "Muscle condition is not applicable prior to birth."
	}

	return MuscleConditionResult{
		FormattedValue:        "N/A",
		ConfidenceOrRange:     "Prenatal (Pre-birth)",
		SummaryLine:           summary,
		MuscleConditionSource: MuscleConditionSourceNone,
		DevelopmentalStage:    StagePrenatal,
		EffectiveLifecycle:    effState,
		Gender:                in.Gender,
		AgeSource:             ageSrc,
		DiscoveryMode:         discovery,
		SimulationMode:        simMode,
		LockState:             LockStateNotApplicable,
		ReferenceDate:         simDate,
		Applicable:            false,
		FogFiltered:           fogFiltered,
		IsImmutableReplay:     isImmutableReplay,
		ProfileMissing:        in.HealthProfile == nil,
	}, nil
}

func computeBornMuscleCondition(
	in MuscleConditionInput,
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
) MuscleConditionResult {
	revealClinical := discovery == DiscoveryModeClinicalTransparent || in.IsGMSupervisoryView

	// Defense-in-depth temporal isolation: mask health, anthropometrics, or
	// training snapshots timestamped strictly after sim_tick.
	usableProfile := maskFutureHealthProfile(in.HealthProfile, simTime)
	usableAnthro := maskFutureAnthropometrics(in.Anthropometrics, simTime)
	usableTraining := maskFutureTrainingState(in.TrainingState, simTime)
	profileMissing := usableProfile == nil || !hasAnyHealthSignal(usableProfile)

	gestLoad := evaluateGestationalMusculoskeletalLoad(in, simTime, isDeceased, revealClinical)
	tier, source := resolveMuscleConditionTier(stage, ageDecimal, in.Gender, usableProfile, usableAnthro, usableTraining)

	devCtx := buildDevelopmentalMuscleContext(stage, ageDecimal, in.Gender, tier, isDeceased)
	trainingCtx := evaluateTrainingAdaptation(stage, tier, usableTraining, isDeceased, isImmutableReplay)
	lockState, rpMutable, reappOpen := resolveMuscleConditionLockState(in.Gender, isDeceased, isImmutableReplay, gestLoad)

	bmiGuidance := buildBMIInterpretationGuidance(stage, ageDecimal, tier, devCtx)
	bodyFatGuidance := buildBodyFatIndexGuidance(stage, ageDecimal, in.Gender, tier, devCtx)
	vitalityGuidance := buildHealthVitalityGuidance(stage, ageDecimal, tier, devCtx, trainingCtx, isDeceased, isImmutableReplay)

	fogFiltered := gestLoad.fogSuppressed ||
		(!isDeceased && in.Gender == GenderFemale && !gestLoad.active && in.FemaleCyclePhaseIndicatesPregnant && !revealClinical)

	label := muscleConditionLabel(tier)
	confRange := buildConfidenceOrRange(stage, source, devCtx.SarcopeniaRiskBand, isDeceased)
	summary := buildBornSummaryLine(stage, tier, source, devCtx, trainingCtx, gestLoad.active, isDeceased, isImmutableReplay)

	return MuscleConditionResult{
		DevelopmentalContext:                 &devCtx,
		TrainingAdaptation:                   &trainingCtx,
		BMIInterpretationGuidance:            &bmiGuidance,
		BodyFatIndexGuidance:                 &bodyFatGuidance,
		HealthVitalityGuidance:               &vitalityGuidance,
		FormattedValue:                       label,
		ConfidenceOrRange:                    confRange,
		SummaryLine:                          summary,
		MuscleCondition:                      tier,
		MuscleConditionLabel:                 label,
		MuscleConditionSource:                source,
		DevelopmentalStage:                   stage,
		EffectiveLifecycle:                   effState,
		Gender:                               in.Gender,
		AgeSource:                            ageSrc,
		DiscoveryMode:                        discovery,
		SimulationMode:                       simMode,
		LockState:                            lockState,
		ReferenceDate:                        refDate,
		AgeYearsDecimal:                      ageDecimal,
		MuscleConditionTierRank:              muscleConditionRank(tier),
		Applicable:                           true,
		FogFiltered:                          fogFiltered,
		IsBorn:                               true,
		IsDeceased:                           isDeceased,
		IsPrenatalLoss:                       false,
		IsImmutableReplay:                    isImmutableReplay,
		ProfileMissing:                       profileMissing,
		MuscleConditionCappedAtDeath:         isDeceased,
		RPTrainingMutable:                    rpMutable,
		ReappearancePregnancyWriteWindowOpen: reappOpen,
		GestationalMusculoskeletalLoadActive: gestLoad.active,
		MuscularWeightDistinctionActive:      bmiGuidance.MuscularWeightDistinctionActive,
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

func maskFutureAnthropometrics(a *AnthropometricsInput, simTime time.Time) *AnthropometricsInput {
	if a == nil {
		return nil
	}
	if a.UpdatedAtSim != nil && a.UpdatedAtSim.UTC().After(simTime) {
		return nil
	}
	if a.HeightCM == nil && a.WeightKG == nil {
		return nil
	}
	return a
}

func maskFutureTrainingState(ts *RolePlayTrainingInput, simTime time.Time) *RolePlayTrainingInput {
	if ts == nil {
		return nil
	}
	if ts.UpdatedAtSim != nil && ts.UpdatedAtSim.UTC().After(simTime) {
		return nil
	}
	if ts.StrengthTrainingLevel == "" && ts.ActivityStatus == "" &&
		ts.WeeklyStrengthMinutes == nil && ts.TrainingConsistencyPct == nil && ts.SustainedWeeks == nil {
		return nil
	}
	return ts
}

func hasAnyHealthSignal(hp *HealthProfileInput) bool {
	if hp == nil {
		return false
	}
	return hp.MuscleCondition != "" ||
		hp.HeartHealth != "" ||
		hp.RespiratoryHealth != "" ||
		hp.MetabolicHealth != "" ||
		hp.ImmuneHealth != "" ||
		hp.SleepRecoveryQuality != "" ||
		hp.StressLevel != "" ||
		hp.WakingHeartRateBPM != nil ||
		hp.VO2MaxMLKGMin != nil ||
		hp.BloodPressureSystolicMMHG != nil ||
		hp.BloodPressureDiastolicMMHG != nil
}

func resolveMuscleConditionTier(
	stage DevelopmentalStage,
	ageYears float64,
	gender Gender,
	profile *HealthProfileInput,
	anthro *AnthropometricsInput,
	training *RolePlayTrainingInput,
) (MuscleCondition, MuscleConditionSource) {
	if profile != nil && profile.MuscleCondition != "" {
		return profile.MuscleCondition, MuscleConditionSourceCanonicalProfile
	}
	if profile != nil && hasAnyHealthSignal(profile) {
		return inferMuscleConditionFromBiomarkers(stage, ageYears, gender, profile, anthro, training),
			MuscleConditionSourcePhysiologicalInference
	}
	if training != nil && stageAllowsTrainingInference(stage) {
		return inferMuscleConditionFromTraining(stage, training), MuscleConditionSourceTrainingInferred
	}
	return MuscleConditionNormal, MuscleConditionSourceMissingProfileBaseline
}

func stageAllowsTrainingInference(stage DevelopmentalStage) bool {
	return stage == StageChild || stage == StageAdolescent || stage == StageAdult || stage == StageElder
}

func inferMuscleConditionFromBiomarkers(
	stage DevelopmentalStage,
	ageYears float64,
	gender Gender,
	profile *HealthProfileInput,
	anthro *AnthropometricsInput,
	training *RolePlayTrainingInput,
) MuscleCondition {
	score := inferredBaseScore
	score += heartHealthMuscleDelta(profile.HeartHealth)
	score += wakingHRMuscleDelta(stage, profile.WakingHeartRateBPM)
	score += respiratoryMuscleDelta(profile.RespiratoryHealth)
	score += vo2MaxMuscleDelta(stage, gender, profile.VO2MaxMLKGMin)
	score += systemicMuscleDelta(profile)
	score += anthropometricMuscleDelta(stage, anthro)
	score += ageBaselineMuscleDelta(stage, ageYears)
	if training != nil && stageAllowsTrainingInference(stage) {
		score += trainingScoreDelta(stage, training)
	}

	return classifyInferredMuscleScore(stage, score, hasHypertrophyEvidence(stage, anthro, training))
}

func hasHypertrophyEvidence(stage DevelopmentalStage, anthro *AnthropometricsInput, training *RolePlayTrainingInput) bool {
	if !stageAllowsHypertrophy(stage) {
		return false
	}
	if training != nil && training.ActivityStatus != TrainingStatusDeconditioning && training.ActivityStatus != TrainingStatusPaused {
		if training.StrengthTrainingLevel == StrengthTrainingHeavyHypertrophy {
			return true
		}
		if training.WeeklyStrengthMinutes != nil && *training.WeeklyStrengthMinutes >= hypertrophyStrengthMinFloor {
			return true
		}
	}
	if stage == StageAdult && anthro != nil && anthro.HeightCM != nil && anthro.WeightKG != nil {
		hM := *anthro.HeightCM / 100.0
		bmi := *anthro.WeightKG / (hM * hM)
		if bmi >= 27.5 && bmi <= 34.0 {
			return true
		}
	}
	return false
}

func wakingHRMuscleDelta(stage DevelopmentalStage, hrPtr *float64) float64 {
	if hrPtr == nil || stage == StageNewborn || stage == StageInfant || stage == StageChild {
		return 0.0
	}
	hr := *hrPtr
	switch {
	case hr <= 56.0:
		return 6.0
	case hr >= 92.0:
		return -6.0
	default:
		return 0.0
	}
}

func heartHealthMuscleDelta(hh HeartHealth) float64 {
	switch hh {
	case HeartHealthHealthySporty:
		return 14.0
	case HeartHealthHealthyNormal:
		return 2.0
	case HeartHealthHealthyNotSporty:
		return -8.0
	case HeartHealthIll:
		return -18.0
	default:
		return 0.0
	}
}

func respiratoryMuscleDelta(resp RespiratoryHealth) float64 {
	switch resp {
	case RespiratoryAthletic:
		return 10.0
	case RespiratoryNormal:
		return 0.0
	case RespiratoryBelowAverage:
		return -7.0
	case RespiratoryImpaired:
		return -16.0
	default:
		return 0.0
	}
}

func vo2MaxMuscleDelta(stage DevelopmentalStage, gender Gender, vo2Ptr *float64) float64 {
	if vo2Ptr == nil || stage == StageNewborn || stage == StageInfant {
		return 0.0
	}
	vo2 := *vo2Ptr
	athleticCut := 48.0
	lowCut := 31.0
	if gender == GenderFemale {
		athleticCut = 42.0
		lowCut = 26.0
	}
	if stage == StageElder {
		athleticCut -= 10.0
		lowCut -= 7.0
	}
	switch {
	case vo2 >= athleticCut:
		return 8.0
	case vo2 <= lowCut:
		return -8.0
	default:
		return 0.0
	}
}

func systemicMuscleDelta(profile *HealthProfileInput) float64 {
	delta := 0.0
	switch profile.MetabolicHealth {
	case MetabolicOptimal:
		delta += 5.0
	case MetabolicBorderline:
		delta -= 5.0
	case MetabolicImpaired:
		delta -= 12.0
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
		delta += 4.0
	case SleepRecoveryGood:
		delta += 1.0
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

func anthropometricMuscleDelta(stage DevelopmentalStage, anthro *AnthropometricsInput) float64 {
	if anthro == nil || anthro.HeightCM == nil || anthro.WeightKG == nil {
		return 0.0
	}
	if stage != StageAdolescent && stage != StageAdult && stage != StageElder {
		return 0.0
	}
	hM := *anthro.HeightCM / 100.0
	bmi := *anthro.WeightKG / (hM * hM)
	switch {
	case bmi < 17.5:
		return -12.0
	case bmi < 19.0:
		return -5.0
	case bmi >= 26.0 && bmi <= 33.0 && stage == StageAdult:
		return 4.0
	default:
		return 0.0
	}
}

func ageBaselineMuscleDelta(stage DevelopmentalStage, ageYears float64) float64 {
	if stage != StageElder {
		return 0.0
	}
	if ageYears >= 80.0 {
		return -8.0
	}
	return -4.0
}

func trainingScoreDelta(stage DevelopmentalStage, ts *RolePlayTrainingInput) float64 {
	if ts == nil {
		return 0.0
	}
	if ts.ActivityStatus == TrainingStatusDeconditioning || ts.ActivityStatus == TrainingStatusPaused {
		return -6.0
	}
	delta := 0.0
	switch ts.StrengthTrainingLevel {
	case StrengthTrainingHeavyHypertrophy:
		if stageAllowsHypertrophy(stage) {
			delta += 24.0
		} else {
			delta += 8.0
		}
	case StrengthTrainingModerate:
		delta += 12.0
	case StrengthTrainingLight:
		delta += 3.0
	case StrengthTrainingSedentary:
		delta -= 10.0
	}
	if ts.SustainedWeeks != nil && *ts.SustainedWeeks >= hypertrophyAdaptationWeeks &&
		ts.TrainingConsistencyPct != nil && *ts.TrainingConsistencyPct >= hypertrophyConsistencyPct &&
		stageAllowsHypertrophy(stage) {
		delta += 6.0
	}
	return delta
}

func classifyInferredMuscleScore(stage DevelopmentalStage, score float64, hypertrophyEvidence bool) MuscleCondition {
	if score < inferredWeakThreshold {
		return MuscleConditionWeak
	}
	if score >= inferredBodyBuilderThreshold && hypertrophyEvidence && stageAllowsHypertrophy(stage) {
		return MuscleConditionBodyBuilder
	}
	if score >= inferredSportyThreshold && stageAllowsSportyInference(stage) {
		return MuscleConditionSporty
	}
	return MuscleConditionNormal
}

func stageAllowsSportyInference(stage DevelopmentalStage) bool {
	return stage == StageChild || stage == StageAdolescent || stage == StageAdult || stage == StageElder
}

func stageAllowsHypertrophy(stage DevelopmentalStage) bool {
	return stage == StageAdolescent || stage == StageAdult || stage == StageElder
}

func inferMuscleConditionFromTraining(stage DevelopmentalStage, ts *RolePlayTrainingInput) MuscleCondition {
	if ts == nil {
		return MuscleConditionNormal
	}
	if ts.ActivityStatus == TrainingStatusDeconditioning {
		return MuscleConditionWeak
	}
	if ts.ActivityStatus == TrainingStatusPaused {
		return MuscleConditionNormal
	}
	switch ts.StrengthTrainingLevel {
	case StrengthTrainingHeavyHypertrophy:
		if !stageAllowsHypertrophy(stage) {
			return MuscleConditionSporty
		}
		if hasSustainedHypertrophyLoad(ts) {
			return MuscleConditionBodyBuilder
		}
		return MuscleConditionSporty
	case StrengthTrainingModerate:
		if hasSustainedAthleticLoad(ts) {
			return MuscleConditionSporty
		}
		return MuscleConditionNormal
	case StrengthTrainingSedentary:
		if ts.SustainedWeeks != nil && *ts.SustainedWeeks >= strongAdaptationWeeks {
			return MuscleConditionWeak
		}
		return MuscleConditionNormal
	default:
		if ts.WeeklyStrengthMinutes != nil && *ts.WeeklyStrengthMinutes >= hypertrophyStrengthMinFloor &&
			stageAllowsHypertrophy(stage) && hasSustainedHypertrophyLoad(ts) {
			return MuscleConditionBodyBuilder
		}
		if ts.WeeklyStrengthMinutes != nil && *ts.WeeklyStrengthMinutes >= moderateStrengthMinFloor {
			return MuscleConditionSporty
		}
		return MuscleConditionNormal
	}
}

func hasSustainedHypertrophyLoad(ts *RolePlayTrainingInput) bool {
	if ts == nil {
		return false
	}
	weeksOK := ts.SustainedWeeks == nil || *ts.SustainedWeeks >= hypertrophyAdaptationWeeks
	consistencyOK := ts.TrainingConsistencyPct == nil || *ts.TrainingConsistencyPct >= hypertrophyConsistencyPct
	minutesOK := ts.WeeklyStrengthMinutes == nil || *ts.WeeklyStrengthMinutes >= hypertrophyStrengthMinFloor
	return weeksOK && consistencyOK && minutesOK
}

func hasSustainedAthleticLoad(ts *RolePlayTrainingInput) bool {
	if ts == nil {
		return false
	}
	weeksOK := ts.SustainedWeeks == nil || *ts.SustainedWeeks >= sustainedAdaptationWeeks
	consistencyOK := ts.TrainingConsistencyPct == nil || *ts.TrainingConsistencyPct >= strongConsistencyPct
	return weeksOK && consistencyOK
}

func evaluateTrainingAdaptation(
	stage DevelopmentalStage,
	tier MuscleCondition,
	ts *RolePlayTrainingInput,
	isDeceased bool,
	isImmutableReplay bool,
) TrainingAdaptationContext {
	eligible := stageAllowsTrainingInference(stage)
	ctx := TrainingAdaptationContext{
		DevelopmentalTrainingEligible: eligible,
	}
	if ts != nil {
		ctx.StrengthTrainingLevel = ts.StrengthTrainingLevel
		ctx.ActivityStatus = ts.ActivityStatus
		ctx.WeeklyStrengthMinutes = ts.WeeklyStrengthMinutes
		ctx.TrainingConsistencyPct = ts.TrainingConsistencyPct
		ctx.SustainedWeeks = ts.SustainedWeeks
	}

	if isDeceased {
		ctx.TrainingTrend = TrainingTrendHistoricalSealed
		ctx.Narrative = "Post-mortality musculoskeletal state is permanently sealed at date of death; resistance training is inactive."
		return ctx
	}
	if isImmutableReplay {
		ctx.TrainingTrend = TrainingTrendHistoricalSealed
		ctx.Narrative = "REPLAY_IMMUTABLE mode preserves historical musculoskeletal conditioning without manual role-play training edits."
		return ctx
	}
	if !eligible {
		ctx.TrainingTrend = TrainingTrendDevelopmentalBaseline
		ctx.Narrative = fmt.Sprintf("Structured resistance training is not applicable during the %s developmental stage.", stageLowerLabel(stage))
		return ctx
	}
	if ts == nil {
		ctx.TrainingTrend = TrainingTrendInactive
		ctx.Narrative = "No active role-play strength-training profile is configured; musculoskeletal tier reflects current simulated baseline."
		return ctx
	}

	ctx.HasActiveRPTraining = true
	return evaluateLiveStrengthTraining(stage, tier, ts, ctx)
}

func evaluateLiveStrengthTraining(
	stage DevelopmentalStage,
	tier MuscleCondition,
	ts *RolePlayTrainingInput,
	ctx TrainingAdaptationContext,
) TrainingAdaptationContext {
	if stage == StageChild && ts.StrengthTrainingLevel == StrengthTrainingHeavyHypertrophy {
		ctx.TrainingTrend = TrainingTrendStageConstrained
		ctx.NextTargetTier = MuscleConditionSporty
		ctx.Narrative = "Prepubertal endocrine physiology caps adult hypertrophy during childhood; age-appropriate athletic movement supports functional strength without BODY_BUILDER progression."
		return ctx
	}

	if ts.ActivityStatus == TrainingStatusDeconditioning || ts.ActivityStatus == TrainingStatusPaused || ts.StrengthTrainingLevel == StrengthTrainingSedentary {
		return evaluateDeconditioningTrend(tier, ts, ctx)
	}

	return evaluateProgressiveTrainingTrend(stage, tier, ts, ctx)
}

func evaluateDeconditioningTrend(
	tier MuscleCondition,
	ts *RolePlayTrainingInput,
	ctx TrainingAdaptationContext,
) TrainingAdaptationContext {
	if tier == MuscleConditionWeak {
		ctx.TrainingTrend = TrainingTrendMaintaining
		ctx.Narrative = "Low resistance loading maintains the current WEAK deconditioned baseline; progressive strength activity is required to rebuild lean mass."
		return ctx
	}
	ctx.TrainingTrend = TrainingTrendDeconditioning
	ctx.NextTargetTier = stepDownMuscleTier(tier)
	if ts.ActivityStatus == TrainingStatusPaused {
		ctx.Narrative = fmt.Sprintf("Paused resistance training gradually deconditions %s musculature toward %s over subsequent simulated ticks.", tier, ctx.NextTargetTier)
		return ctx
	}
	ctx.Narrative = fmt.Sprintf("Sedentary or deconditioning activity gradually lowers %s musculature toward %s unless resistance stimulus resumes.", tier, ctx.NextTargetTier)
	return ctx
}

func evaluateProgressiveTrainingTrend(
	stage DevelopmentalStage,
	tier MuscleCondition,
	ts *RolePlayTrainingInput,
	ctx TrainingAdaptationContext,
) TrainingAdaptationContext {
	target := targetTierForStrengthTraining(stage, ts)
	if muscleConditionRank(target) > muscleConditionRank(tier) {
		ctx.TrainingTrend = TrainingTrendImproving
		ctx.NextTargetTier = stepUpMuscleTier(tier, stage)
		ctx.Narrative = fmt.Sprintf("Consistent %s resistance loading progressively adapts %s musculature toward %s.",
			strings.ToLower(string(nonEmptyStrengthLevel(ts.StrengthTrainingLevel))),
			tier,
			ctx.NextTargetTier,
		)
		return ctx
	}
	if muscleConditionRank(target) < muscleConditionRank(tier) && ts.ActivityStatus != TrainingStatusMaintaining {
		ctx.TrainingTrend = TrainingTrendDeconditioning
		ctx.NextTargetTier = stepDownMuscleTier(tier)
		ctx.Narrative = fmt.Sprintf("Current training volume is below %s maintenance demand and may gradually drift toward %s.", tier, ctx.NextTargetTier)
		return ctx
	}
	ctx.TrainingTrend = TrainingTrendMaintaining
	ctx.Narrative = fmt.Sprintf("Active resistance routine sustains current %s musculoskeletal conditioning.", tier)
	return ctx
}

func nonEmptyStrengthLevel(lvl StrengthTrainingLevel) StrengthTrainingLevel {
	if lvl == "" {
		return StrengthTrainingModerate
	}
	return lvl
}

func targetTierForStrengthTraining(stage DevelopmentalStage, ts *RolePlayTrainingInput) MuscleCondition {
	switch ts.StrengthTrainingLevel {
	case StrengthTrainingHeavyHypertrophy:
		if stageAllowsHypertrophy(stage) {
			return MuscleConditionBodyBuilder
		}
		return MuscleConditionSporty
	case StrengthTrainingModerate:
		return MuscleConditionSporty
	case StrengthTrainingLight:
		return MuscleConditionNormal
	case StrengthTrainingSedentary:
		return MuscleConditionWeak
	default:
		if ts.WeeklyStrengthMinutes != nil && *ts.WeeklyStrengthMinutes >= hypertrophyStrengthMinFloor && stageAllowsHypertrophy(stage) {
			return MuscleConditionBodyBuilder
		}
		if ts.WeeklyStrengthMinutes != nil && *ts.WeeklyStrengthMinutes >= moderateStrengthMinFloor {
			return MuscleConditionSporty
		}
		return MuscleConditionNormal
	}
}

func stepUpMuscleTier(tier MuscleCondition, stage DevelopmentalStage) MuscleCondition {
	switch tier {
	case MuscleConditionWeak:
		return MuscleConditionNormal
	case MuscleConditionNormal:
		return MuscleConditionSporty
	case MuscleConditionSporty:
		if stageAllowsHypertrophy(stage) {
			return MuscleConditionBodyBuilder
		}
		return MuscleConditionSporty
	default:
		return MuscleConditionBodyBuilder
	}
}

func stepDownMuscleTier(tier MuscleCondition) MuscleCondition {
	switch tier {
	case MuscleConditionBodyBuilder:
		return MuscleConditionSporty
	case MuscleConditionSporty:
		return MuscleConditionNormal
	default:
		return MuscleConditionWeak
	}
}

func evaluateGestationalMusculoskeletalLoad(
	in MuscleConditionInput,
	simTime time.Time,
	isDeceased bool,
	revealClinical bool,
) evaluatedGestationLoad {
	if isDeceased || in.Gender != GenderFemale || in.ActivePregnancy == nil {
		return evaluatedGestationLoad{}
	}
	p := in.ActivePregnancy
	if simTime.Before(p.StartedAtSim.UTC()) {
		return evaluatedGestationLoad{}
	}
	inWindow := p.Outcome == PregnancyOutcomeOngoing ||
		(p.RecoveryEndSim != nil && !simTime.After(p.RecoveryEndSim.UTC()))
	if !inWindow {
		return evaluatedGestationLoad{}
	}

	isReapp := p.IsReappearancePregnancy || in.ActiveReappearancePregnancyID != ""
	isSubclinicalLoss := p.Outcome == PregnancyOutcomePrenatalLoss && p.LossStage == PrenatalLossPreImplantation
	if isSubclinicalLoss && !revealClinical {
		return evaluatedGestationLoad{fogSuppressed: true}
	}
	if !p.IsClinicallyRecognized && !revealClinical {
		return evaluatedGestationLoad{fogSuppressed: true}
	}
	if isSubclinicalLoss {
		return evaluatedGestationLoad{}
	}

	return evaluatedGestationLoad{
		active:         true,
		isReappearance: isReapp,
	}
}

func resolveMuscleConditionLockState(
	gender Gender,
	isDeceased bool,
	isImmutableReplay bool,
	gestLoad evaluatedGestationLoad,
) (MuscleConditionLockState, bool, bool) {
	if isDeceased {
		return LockStateDeceasedSealed, false, false
	}
	if isImmutableReplay {
		if gender == GenderFemale && gestLoad.active && gestLoad.isReappearance {
			return LockStateReplayImmutablePregnancyMutable, false, true
		}
		return LockStateReplayImmutableSealed, false, false
	}
	return LockStateLivePrimaryMutable, true, false
}

func buildConfidenceOrRange(
	stage DevelopmentalStage,
	source MuscleConditionSource,
	sarcopeniaRisk SarcopeniaRiskBand,
	isDeceased bool,
) string {
	stageTitle := stageDisplayLabel(stage)
	if isDeceased {
		return fmt.Sprintf("Final Recorded %s Musculoskeletal Tier (Sealed at Death)", stageTitle)
	}
	if stage == StageElder {
		return fmt.Sprintf("%s Musculoskeletal Tier (Sarcopenia Risk: %s)", stageTitle, sarcopeniaRisk)
	}
	switch source {
	case MuscleConditionSourceMissingProfileBaseline:
		return fmt.Sprintf("Baseline %s Musculoskeletal Tier (Profile Absent)", stageTitle)
	case MuscleConditionSourcePhysiologicalInference:
		return fmt.Sprintf("Biomarker-Inferred %s Musculoskeletal Tier (4-State Scale)", stageTitle)
	case MuscleConditionSourceTrainingInferred:
		return fmt.Sprintf("Training-Inferred %s Musculoskeletal Tier (4-State Scale)", stageTitle)
	default:
		return fmt.Sprintf("%s Musculoskeletal Tier (4-State Scale: Weak to Body Builder)", stageTitle)
	}
}

func buildBornSummaryLine(
	stage DevelopmentalStage,
	tier MuscleCondition,
	source MuscleConditionSource,
	devCtx DevelopmentalMuscleContext,
	training TrainingAdaptationContext,
	gestationalLoadActive bool,
	isDeceased bool,
	isImmutableReplay bool,
) string {
	parts := make([]string, 0, 6)
	parts = append(parts, fmt.Sprintf("%s musculoskeletal conditioning (%s) for %s stage.",
		muscleConditionLabel(tier),
		tier,
		stageLowerLabel(stage),
	))
	parts = append(parts, devCtx.DevelopmentalAnnotation)

	switch source {
	case MuscleConditionSourceMissingProfileBaseline:
		parts = append(parts, "Character health profile is absent at this simulation tick; defaulting to age-stage Normal baseline.")
	case MuscleConditionSourcePhysiologicalInference:
		parts = append(parts, "Inferred deterministically from companion clinical biomarkers.")
	case MuscleConditionSourceTrainingInferred:
		parts = append(parts, "Inferred deterministically from active role-play strength-training state.")
	}
	if gestationalLoadActive {
		parts = append(parts, "Active pregnancy adds postural and musculoskeletal load.")
	}
	if isDeceased {
		parts = append(parts, "Final recorded musculoskeletal state sealed at date of death.")
	} else if isImmutableReplay {
		parts = append(parts, "Historical replay mode is sealed against manual training edits.")
	} else if training.HasActiveRPTraining {
		parts = append(parts, fmt.Sprintf("Active %s strength training (%s).",
			strings.ToLower(string(nonEmptyStrengthLevel(training.StrengthTrainingLevel))),
			strings.ToLower(string(training.TrainingTrend)),
		))
	}
	return strings.Join(parts, " ")
}

func muscleConditionLabel(tier MuscleCondition) string {
	switch tier {
	case MuscleConditionWeak:
		return "Weak"
	case MuscleConditionNormal:
		return "Normal"
	case MuscleConditionSporty:
		return "Sporty"
	case MuscleConditionBodyBuilder:
		return "Body Builder"
	default:
		return "Unknown"
	}
}

func muscleConditionRank(tier MuscleCondition) int32 {
	switch tier {
	case MuscleConditionWeak:
		return 1
	case MuscleConditionNormal:
		return 2
	case MuscleConditionSporty:
		return 3
	case MuscleConditionBodyBuilder:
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

func validateMuscleConditionInput(in MuscleConditionInput) error {
	if in.SimTime.IsZero() {
		return fmt.Errorf("%w: sim_tick.sim_time must be set", ErrInvalidArgument)
	}
	if err := validateCoreEnums(in.Gender, in.LifecycleState, in.DiscoveryMode, in.SimulationMode); err != nil {
		return err
	}
	if err := validateDates(in); err != nil {
		return err
	}
	if err := validateAnthropometrics(in.Anthropometrics); err != nil {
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

func validateDates(in MuscleConditionInput) error {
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

func validateAnthropometrics(a *AnthropometricsInput) error {
	if a == nil {
		return nil
	}
	if a.HeightCM != nil {
		h := *a.HeightCM
		if math.IsNaN(h) || math.IsInf(h, 0) || h < minHeightCM || h > maxHeightCM {
			return fmt.Errorf("%w: height_cm %.2f out of physiological range [%.1f, %.1f]", ErrInvalidArgument, h, minHeightCM, maxHeightCM)
		}
	}
	if a.WeightKG != nil {
		w := *a.WeightKG
		if math.IsNaN(w) || math.IsInf(w, 0) || w < minWeightKG || w > maxWeightKG {
			return fmt.Errorf("%w: weight_kg %.2f out of physiological range [%.1f, %.1f]", ErrInvalidArgument, w, minWeightKG, maxWeightKG)
		}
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
	switch hp.MuscleCondition {
	case "", MuscleConditionWeak, MuscleConditionNormal, MuscleConditionSporty, MuscleConditionBodyBuilder:
	default:
		return fmt.Errorf("%w: unsupported muscle_condition %q", ErrInvalidArgument, hp.MuscleCondition)
	}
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
	return validateHealthProfileSystemicEnums(hp)
}

func validateHealthProfileSystemicEnums(hp *HealthProfileInput) error {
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
			return fmt.Errorf("%w: waking_heart_rate_bpm %.2f out of range [%.0f, %.0f]", ErrInvalidArgument, hr, minWakingHRBPM, maxWakingHRBPM)
		}
	}
	if hp.VO2MaxMLKGMin != nil {
		vo2 := *hp.VO2MaxMLKGMin
		if math.IsNaN(vo2) || math.IsInf(vo2, 0) || vo2 < minVO2MaxMLKGMin || vo2 > maxVO2MaxMLKGMin {
			return fmt.Errorf("%w: vo2_max_ml_kg_min %.2f out of range [%.0f, %.0f]", ErrInvalidArgument, vo2, minVO2MaxMLKGMin, maxVO2MaxMLKGMin)
		}
	}
	if hp.BloodPressureSystolicMMHG != nil {
		sys := *hp.BloodPressureSystolicMMHG
		if sys < minSystolicMMHG || sys > maxSystolicMMHG {
			return fmt.Errorf("%w: blood_pressure_systolic_mmhg %d out of range [%d, %d]", ErrInvalidArgument, sys, minSystolicMMHG, maxSystolicMMHG)
		}
	}
	if hp.BloodPressureDiastolicMMHG != nil {
		dia := *hp.BloodPressureDiastolicMMHG
		if dia < minDiastolicMMHG || dia > maxDiastolicMMHG {
			return fmt.Errorf("%w: blood_pressure_diastolic_mmhg %d out of range [%d, %d]", ErrInvalidArgument, dia, minDiastolicMMHG, maxDiastolicMMHG)
		}
	}
	if hp.BloodPressureSystolicMMHG != nil && hp.BloodPressureDiastolicMMHG != nil &&
		*hp.BloodPressureSystolicMMHG <= *hp.BloodPressureDiastolicMMHG {
		return fmt.Errorf("%w: blood_pressure_systolic_mmhg must exceed blood_pressure_diastolic_mmhg", ErrInvalidArgument)
	}
	return nil
}

func validateTrainingState(ts *RolePlayTrainingInput) error {
	if ts == nil {
		return nil
	}
	switch ts.StrengthTrainingLevel {
	case "", StrengthTrainingSedentary, StrengthTrainingLight, StrengthTrainingModerate, StrengthTrainingHeavyHypertrophy:
	default:
		return fmt.Errorf("%w: unsupported strength_training_level %q", ErrInvalidArgument, ts.StrengthTrainingLevel)
	}
	switch ts.ActivityStatus {
	case "", TrainingStatusActive, TrainingStatusMaintaining, TrainingStatusDeconditioning, TrainingStatusPaused:
	default:
		return fmt.Errorf("%w: unsupported activity_status %q", ErrInvalidArgument, ts.ActivityStatus)
	}
	if ts.WeeklyStrengthMinutes != nil && (*ts.WeeklyStrengthMinutes < 0 || *ts.WeeklyStrengthMinutes > maxWeeklyStrength) {
		return fmt.Errorf("%w: weekly_strength_minutes %d out of range [0, %d]", ErrInvalidArgument, *ts.WeeklyStrengthMinutes, maxWeeklyStrength)
	}
	if ts.TrainingConsistencyPct != nil {
		pct := *ts.TrainingConsistencyPct
		if math.IsNaN(pct) || math.IsInf(pct, 0) || pct < 0 || pct > 100 {
			return fmt.Errorf("%w: training_consistency_pct %.2f out of range [0, 100]", ErrInvalidArgument, pct)
		}
	}
	if ts.SustainedWeeks != nil && (*ts.SustainedWeeks < 0 || *ts.SustainedWeeks > maxSustainedWeeks) {
		return fmt.Errorf("%w: sustained_weeks %d out of range [0, %d]", ErrInvalidArgument, *ts.SustainedWeeks, maxSustainedWeeks)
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
		v := *dep.AgeYearsDecimal
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > maxDepAgeYears {
			return fmt.Errorf("%w: attr-biological-age age_years_decimal %v out of range [0, %.0f]", ErrInvalidArgument, v, maxDepAgeYears)
		}
	}
	return nil
}

func validateUnconceivedDependency(dep *BiologicalAgeDependency) error {
	if dep == nil {
		return nil
	}
	if dep.IsBorn != nil && *dep.IsBorn {
		return fmt.Errorf("%w: attr-biological-age reports born for unconceived character", ErrInvalidArgument)
	}
	if dep.DevelopmentalStage != "" && dep.DevelopmentalStage != StageUnspecified {
		return fmt.Errorf("%w: attr-biological-age stage %q conflicts with unconceived state", ErrInvalidArgument, dep.DevelopmentalStage)
	}
	if dep.EffectiveLifecycleState != "" && dep.EffectiveLifecycleState != LifecycleUnconceived {
		return fmt.Errorf("%w: attr-biological-age lifecycle %q conflicts with unconceived state", ErrInvalidArgument, dep.EffectiveLifecycleState)
	}
	return nil
}

func validatePrenatalDependency(dep *BiologicalAgeDependency, isLoss bool) error {
	if dep == nil {
		return nil
	}
	if dep.IsBorn != nil && *dep.IsBorn {
		return fmt.Errorf("%w: attr-biological-age reports born for prenatal character", ErrInvalidArgument)
	}
	if dep.DevelopmentalStage != "" && dep.DevelopmentalStage != StagePrenatal {
		return fmt.Errorf("%w: attr-biological-age stage %q conflicts with prenatal state", ErrInvalidArgument, dep.DevelopmentalStage)
	}
	if isLoss && dep.IsPrenatalLoss != nil && !*dep.IsPrenatalLoss {
		return fmt.Errorf("%w: attr-biological-age is_prenatal_loss=false conflicts with prenatal loss", ErrInvalidArgument)
	}
	if !isLoss && dep.IsPrenatalLoss != nil && *dep.IsPrenatalLoss {
		return fmt.Errorf("%w: attr-biological-age is_prenatal_loss=true conflicts with active gestation", ErrInvalidArgument)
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
		return "", 0, "", fmt.Errorf("%w: attr-biological-age developmental_stage %q disagrees with snapshot stage %q", ErrInvalidArgument, dep.DevelopmentalStage, snapStage)
	}

	ageDecimal := snapAgeDecimal
	if dep.AgeYearsDecimal != nil {
		if math.Abs(*dep.AgeYearsDecimal-snapAgeDecimal) > ageConsistencyTol {
			return "", 0, "", fmt.Errorf("%w: attr-biological-age age_years_decimal %.4f disagrees with snapshot age %.4f", ErrInvalidArgument, *dep.AgeYearsDecimal, snapAgeDecimal)
		}
		ageDecimal = math.Round(*dep.AgeYearsDecimal*decimalScale) / decimalScale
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

func calendarDiffYearsAndDays(dob, ref SimDate) (int, int64) {
	totalDays := ref.daysSinceEpoch() - dob.daysSinceEpoch()
	years := ref.Year - dob.Year
	if ref.Month < dob.Month || (ref.Month == dob.Month && ref.Day < dob.Day) {
		years--
	}
	return years, totalDays
}

func decimalAgeYears(dob, ref SimDate, wholeYears int) float64 {
	anniv := clampBirthday(dob.Year+wholeYears, dob.Month, dob.Day)
	nextAnniv := clampBirthday(dob.Year+wholeYears+1, dob.Month, dob.Day)
	span := nextAnniv.daysSinceEpoch() - anniv.daysSinceEpoch()
	if span <= 0 {
		return float64(wholeYears)
	}
	elapsed := ref.daysSinceEpoch() - anniv.daysSinceEpoch()
	frac := float64(elapsed) / float64(span)
	return math.Round((float64(wholeYears)+frac)*decimalScale) / decimalScale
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
	case 1, 3, 5, 7, 8, 10, 12:
		return 31
	case 4, 6, 9, 11:
		return 30
	case 2:
		if isLeapYear(year) {
			return 29
		}
		return 28
	default:
		return 0
	}
}

func isLeapYear(year int) bool {
	return (year%4 == 0 && year%100 != 0) || year%400 == 0
}
