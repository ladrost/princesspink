// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"fmt"
	"math"
	"time"
)

const (
	// AttributeKey is the canonical calculator slug registered in
	// sheet-aggregator and DependencyAttributeValue (Concept §4.3).
	AttributeKey = "attr-height"

	// DisplayName is the user-visible character sheet label for stature.
	DisplayName = "Height"

	// UnitCM is the clinical measurement unit emitted for applicable stature results.
	UnitCM = "cm"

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

	minPhysiologicalHeightCM = 20.0
	maxPhysiologicalHeightCM = 280.0
	minPolygenicScoreSD      = -5.0
	maxPolygenicScoreSD      = 5.0
	maxDependencyAgeYears    = 200.0
	velocityChannelZClamp    = 4.0
	ageConsistencyTolYears   = 0.02

	statureVeryShortMaxPct = 3.0
	statureShortMaxPct     = 15.0
	statureAverageMaxPct   = 85.0
	statureTallMaxPct      = 97.0
)

// Gender classifies immutable biological sex for sex-specific Cole LMS
// stature curves and pubertal growth-spurt timing (Concept §2.4).
type Gender string

const (
	// GenderFemale represents a biological XX female character.
	GenderFemale Gender = "FEMALE"

	// GenderMale represents a biological XY male character.
	GenderMale Gender = "MALE"
)

// LifecycleState enumerates canonical character biological lifecycle stages
// evaluated by [CalculateHeight] (Concept §2.3).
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

// DiscoveryMode governs whether subclinical conception detail and raw genetic
// height projections are hidden under REALISTIC_FOG or revealed under
// CLINICAL_TRANSPARENT (Concept §2.9.2).
type DiscoveryMode string

const (
	// DiscoveryModeRealisticFog conceals unconfirmed subclinical conception
	// state and raw polygenic height scores for non-supervisory Player views.
	DiscoveryModeRealisticFog DiscoveryMode = "REALISTIC_FOG"

	// DiscoveryModeClinicalTransparent reveals underlying polygenic height
	// trajectory scores and projected adult height.
	DiscoveryModeClinicalTransparent DiscoveryMode = "CLINICAL_TRANSPARENT"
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

// GrowthPhase classifies the auxological stature-velocity regime at sim_tick.
type GrowthPhase string

const (
	// GrowthPhaseNotApplicable indicates a character not yet conceived at sim_tick.
	GrowthPhaseNotApplicable GrowthPhase = "NOT_APPLICABLE"

	// GrowthPhasePrenatalNA indicates prenatal gestation or prenatal loss prior to live birth.
	GrowthPhasePrenatalNA GrowthPhase = "PRENATAL_NA"

	// GrowthPhaseInfantRapidGrowth indicates rapid neonatal/infancy growth (< 2 years).
	GrowthPhaseInfantRapidGrowth GrowthPhase = "INFANT_RAPID_GROWTH"

	// GrowthPhaseChildhoodSteadyGrowth indicates prepubertal steady childhood growth.
	GrowthPhaseChildhoodSteadyGrowth GrowthPhase = "CHILDHOOD_STEADY_GROWTH"

	// GrowthPhaseAdolescentPubertalSpurt indicates the sex-dimorphic pubertal growth spurt.
	GrowthPhaseAdolescentPubertalSpurt GrowthPhase = "ADOLESCENT_PUBERTAL_SPURT"

	// GrowthPhaseLateAdolescentDeceleration indicates post-spurt epiphyseal closure taper (< 20 years).
	GrowthPhaseLateAdolescentDeceleration GrowthPhase = "LATE_ADOLESCENT_DECELERATION"

	// GrowthPhaseAdultPlateau indicates stable peak adult stature (20–40 years).
	GrowthPhaseAdultPlateau GrowthPhase = "ADULT_PLATEAU"

	// GrowthPhaseLateLifeDecline indicates gradual intervertebral/postural late-life decline (> 40 years).
	GrowthPhaseLateLifeDecline GrowthPhase = "LATE_LIFE_DECLINE"

	// GrowthPhaseDeceasedFinal indicates post-birth deceased stature permanently capped at date_of_death.
	GrowthPhaseDeceasedFinal GrowthPhase = "DECEASED_FINAL"
)

// StatureBand classifies age- and sex-adjusted clinical stature relative to
// WHO/CDC/BLSA LMS growth percentiles.
type StatureBand string

const (
	// StatureBandVeryShort indicates stature below the 3rd age- and sex-specific percentile.
	StatureBandVeryShort StatureBand = "VERY_SHORT"

	// StatureBandShort indicates stature from the 3rd to below the 15th percentile.
	StatureBandShort StatureBand = "SHORT"

	// StatureBandAverage indicates stature from the 15th through the 85th percentile.
	StatureBandAverage StatureBand = "AVERAGE"

	// StatureBandTall indicates stature above the 85th through the 97th percentile.
	StatureBandTall StatureBand = "TALL"

	// StatureBandVeryTall indicates stature above the 97th age- and sex-specific percentile.
	StatureBandVeryTall StatureBand = "VERY_TALL"
)

// HeightSource identifies whether current height_cm was taken from the
// canonical character_registry ledger snapshot or derived deterministically
// from the polygenic height trajectory.
type HeightSource string

const (
	// HeightSourceNone indicates height is not applicable (pre-birth or unconceived).
	HeightSourceNone HeightSource = "NONE"

	// HeightSourceCanonicalLedger indicates height_cm came from the canonical snapshot at sim_tick.
	HeightSourceCanonicalLedger HeightSource = "CANONICAL_LEDGER"

	// HeightSourcePolygenicTrajectory indicates height_cm was projected from the Cole LMS polygenic curve.
	HeightSourcePolygenicTrajectory HeightSource = "POLYGENIC_TRAJECTORY"
)

// AgeSource records whether biological age and developmental stage were sourced
// from an upstream attr-biological-age dependency or computed directly from
// snapshot identity dates.
type AgeSource string

const (
	// AgeSourceSnapshotIdentity indicates chronological age was computed from snapshot identity dates.
	AgeSourceSnapshotIdentity AgeSource = "SNAPSHOT_IDENTITY"

	// AgeSourceDependencyBiologicalAge indicates chronological age came from upstream attr-biological-age.
	AgeSourceDependencyBiologicalAge AgeSource = "DEPENDENCY_BIOLOGICAL_AGE"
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

// HeightInput supplies validated identity, temporal, anthropometric ledger,
// polygenic, and upstream attr-biological-age context to [CalculateHeight].
type HeightInput struct {
	SimTime                 time.Time
	ConceivedAtSim          *time.Time
	DateOfBirth             *SimDate
	DateOfDeath             *SimDate
	RecordedHeightCM        *float64
	AnthropometricUpdatedAt *time.Time
	PolygenicHeightScore    *float64
	BiologicalAge           *BiologicalAgeDependency
	Gender                  Gender
	LifecycleState          LifecycleState
	DiscoveryMode           DiscoveryMode
	IsGMSupervisoryView     bool
	IsImmutableReplay       bool
}

// HeightResult captures deterministic stature (cm), Cole LMS Z-score and
// developmental percentile, sex- and stage-aware growth velocity (cm/yr),
// optional clinical polygenic projections, and pre-birth N/A state.
type HeightResult struct {
	HeightPolygenicScore   *float64
	TrajectoryHeightCM     *float64
	PolygenicDeltaCM       *float64
	ProjectedAdultHeightCM *float64
	FormattedValue         string
	Unit                   string
	ConfidenceOrRange      string
	SummaryLine            string
	DevelopmentalStage     DevelopmentalStage
	EffectiveLifecycle     LifecycleState
	Gender                 Gender
	GrowthPhase            GrowthPhase
	StatureBand            StatureBand
	HeightSource           HeightSource
	AgeSource              AgeSource
	DiscoveryMode          DiscoveryMode
	ReferenceDate          SimDate
	HeightCM               float64
	HeightM                float64
	AgeYearsDecimal        float64
	ZScore                 float64
	GrowthPercentile       float64
	GrowthVelocityCMPerYr  float64
	ReferenceMedianCM      float64
	ReferenceP5CM          float64
	ReferenceP95CM         float64
	Applicable             bool
	FogFiltered            bool
	IsBorn                 bool
	IsDeceased             bool
	IsPrenatalLoss         bool
	HeightCappedAtDeath    bool
	IsImmutableReplay      bool
	PolygenicScoreRevealed bool
}

// CalculateHeight computes current stature (height_cm), age- and sex-matched
// Cole Box-Cox LMS percentile, and developmental growth velocity (cm/yr) from
// a character's polygenic height trajectory, gender, biological age stage
// (P2-10), and canonical ledger snapshot at sim_tick.
//
// Pre-birth characters (unconceived, CONCEIVED, GESTATING, and prenatal losses)
// return Applicable == false with value "N/A" and empty unit. Post-birth
// deceased characters cap stature and developmental age cleanly at
// date_of_death with 0.00 cm/yr velocity while masking any future death, birth,
// or anthropometric update timestamps beyond sim_tick.
func CalculateHeight(in HeightInput) (HeightResult, error) {
	if err := validateHeightInput(in); err != nil {
		return HeightResult{}, err
	}

	discovery := in.DiscoveryMode
	if discovery == "" {
		discovery = DiscoveryModeRealisticFog
	}

	simTime := in.SimTime.UTC()
	simDate := simDateFromTimeUTC(simTime)

	// Guard against querying before conception without exposing future timestamps.
	if in.ConceivedAtSim != nil && simTime.Before(in.ConceivedAtSim.UTC()) {
		if err := validateUnconceivedDependency(in.BiologicalAge); err != nil {
			return HeightResult{}, err
		}
		ageSrc := AgeSourceSnapshotIdentity
		if in.BiologicalAge != nil {
			ageSrc = AgeSourceDependencyBiologicalAge
		}
		return HeightResult{
			FormattedValue:     "N/A",
			Unit:               "",
			ConfidenceOrRange:  "Not Yet Conceived",
			SummaryLine:        "Height is not applicable; character is not yet conceived at the requested simulation tick.",
			DevelopmentalStage: StageUnspecified,
			EffectiveLifecycle: LifecycleUnconceived,
			Gender:             in.Gender,
			GrowthPhase:        GrowthPhaseNotApplicable,
			HeightSource:       HeightSourceNone,
			AgeSource:          ageSrc,
			DiscoveryMode:      discovery,
			ReferenceDate:      simDate,
			Applicable:         false,
			IsImmutableReplay:  in.IsImmutableReplay,
		}, nil
	}

	// Mask any birth or death date strictly in the future relative to simDate so
	// scheduled mortality or future birth dates never leak into earlier ticks.
	var effectiveDOB *SimDate
	if in.DateOfBirth != nil && !simDate.before(*in.DateOfBirth) {
		dob := *in.DateOfBirth
		effectiveDOB = &dob
	}

	var effectiveDOD *SimDate
	if in.DateOfDeath != nil && !simDate.before(*in.DateOfDeath) {
		dod := *in.DateOfDeath
		effectiveDOD = &dod
	}

	if effectiveDOB == nil {
		return buildPrenatalHeightResult(in, discovery, simDate, effectiveDOD)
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
		return HeightResult{}, err
	}

	return computeBornHeight(in, discovery, refDate, effState, stage, ageDecimal, ageSrc, isDeceased), nil
}

func computeBornHeight(
	in HeightInput,
	discovery DiscoveryMode,
	refDate SimDate,
	effState LifecycleState,
	stage DevelopmentalStage,
	ageDecimal float64,
	ageSrc AgeSource,
	isDeceased bool,
) HeightResult {
	curve := curveForGender(in.Gender)
	pt := curve.eval(ageDecimal)

	hasGenome := in.PolygenicHeightScore != nil
	zPoly := 0.0
	if hasGenome {
		zPoly = *in.PolygenicHeightScore
	}

	alpha, alphaPrime := canalizationCurve.eval(ageDecimal)
	effZ := alpha * zPoly
	effZPrime := alphaPrime * zPoly
	trajectoryHeightRaw := lmsHeightFromZ(pt, effZ)

	// Defense-in-depth: ignore any ledger height timestamped strictly after
	// sim_tick so future anthropometric entries never leak into earlier ticks.
	useLedger := in.RecordedHeightCM != nil &&
		(in.AnthropometricUpdatedAt == nil || !in.AnthropometricUpdatedAt.UTC().After(in.SimTime.UTC()))

	var heightRaw float64
	var heightSrc HeightSource
	if useLedger {
		heightRaw = *in.RecordedHeightCM
		heightSrc = HeightSourceCanonicalLedger
	} else {
		heightRaw = trajectoryHeightRaw
		heightSrc = HeightSourcePolygenicTrajectory
	}

	zObs := lmsZFromHeight(pt, heightRaw)
	pct := percentileFromZ(zObs)
	band := classifyStatureBand(pct)

	var velocityRaw float64
	var phase GrowthPhase
	if isDeceased {
		velocityRaw = 0
		phase = GrowthPhaseDeceasedFinal
	} else {
		phase = classifyGrowthPhase(in.Gender, ageDecimal)
		if heightSrc == HeightSourcePolygenicTrajectory {
			velocityRaw = lmsVelocity(pt, effZ, effZPrime)
		} else {
			// Evaluate canonical-ledger velocity strictly along the observable
			// stature channel so hidden polygenic scores never leak under
			// REALISTIC_FOG.
			channelZ := min(max(zObs, -velocityChannelZClamp), velocityChannelZClamp)
			velocityRaw = lmsVelocity(pt, channelZ, 0)
		}
	}

	p5Raw := lmsHeightFromZ(pt, zScoreP05)
	p95Raw := lmsHeightFromZ(pt, zScoreP95)

	heightRounded := round1(heightRaw)
	heightMRounded := round4(heightRounded / 100.0)
	zRounded := round2(zObs)
	pctRounded := round1(pct)
	velRounded := round2(velocityRaw)
	medianRounded := round1(pt.m)
	p5Rounded := round1(p5Raw)
	p95Rounded := round1(p95Raw)

	revealGenetic := discovery == DiscoveryModeClinicalTransparent || in.IsGMSupervisoryView
	fogFiltered := !revealGenetic && hasGenome

	var (
		polyOut      *float64
		trajOut      *float64
		deltaOut     *float64
		projAdultOut *float64
		polyRevealed bool
	)
	if revealGenetic && (hasGenome || heightSrc == HeightSourcePolygenicTrajectory) {
		polyRevealed = true
		p := round3(zPoly)
		tr := round1(trajectoryHeightRaw)
		dl := round1(heightRaw - trajectoryHeightRaw)
		peakPt := curve.eval(adultPeakAgeYears)
		adultH := round1(lmsHeightFromZ(peakPt, zPoly))
		polyOut = &p
		trajOut = &tr
		deltaOut = &dl
		projAdultOut = &adultH
	}

	formatted := fmt.Sprintf("%.1f", heightRounded)
	confRange := fmt.Sprintf("%.1f–%.1f cm (P5–P95, %s %s)", p5Rounded, p95Rounded, stageTitle(stage), genderTitle(in.Gender))
	summary := buildBornHeightSummary(in.Gender, stage, phase, band, heightRounded, pctRounded, velRounded, isDeceased)

	return HeightResult{
		HeightPolygenicScore:   polyOut,
		TrajectoryHeightCM:     trajOut,
		PolygenicDeltaCM:       deltaOut,
		ProjectedAdultHeightCM: projAdultOut,
		FormattedValue:         formatted,
		Unit:                   UnitCM,
		ConfidenceOrRange:      confRange,
		SummaryLine:            summary,
		DevelopmentalStage:     stage,
		EffectiveLifecycle:     effState,
		Gender:                 in.Gender,
		GrowthPhase:            phase,
		StatureBand:            band,
		HeightSource:           heightSrc,
		AgeSource:              ageSrc,
		DiscoveryMode:          discovery,
		ReferenceDate:          refDate,
		HeightCM:               heightRounded,
		HeightM:                heightMRounded,
		AgeYearsDecimal:        ageDecimal,
		ZScore:                 zRounded,
		GrowthPercentile:       pctRounded,
		GrowthVelocityCMPerYr:  velRounded,
		ReferenceMedianCM:      medianRounded,
		ReferenceP5CM:          p5Rounded,
		ReferenceP95CM:         p95Rounded,
		Applicable:             true,
		FogFiltered:            fogFiltered,
		IsBorn:                 true,
		IsDeceased:             isDeceased,
		IsPrenatalLoss:         false,
		HeightCappedAtDeath:    isDeceased,
		IsImmutableReplay:      in.IsImmutableReplay,
		PolygenicScoreRevealed: polyRevealed,
	}
}

func buildPrenatalHeightResult(
	in HeightInput,
	discovery DiscoveryMode,
	simDate SimDate,
	effectiveDOD *SimDate,
) (HeightResult, error) {
	isLoss := effectiveDOD != nil
	if err := validatePrenatalDependency(in.BiologicalAge, isLoss); err != nil {
		return HeightResult{}, err
	}

	ageSrc := AgeSourceSnapshotIdentity
	if in.BiologicalAge != nil {
		ageSrc = AgeSourceDependencyBiologicalAge
	}

	if isLoss {
		return HeightResult{
			FormattedValue:     "N/A",
			Unit:               "",
			ConfidenceOrRange:  "Prenatal (Loss)",
			SummaryLine:        "Height is not applicable; prenatal loss occurred prior to live birth.",
			DevelopmentalStage: StagePrenatal,
			EffectiveLifecycle: LifecycleDeceased,
			Gender:             in.Gender,
			GrowthPhase:        GrowthPhasePrenatalNA,
			HeightSource:       HeightSourceNone,
			AgeSource:          ageSrc,
			DiscoveryMode:      discovery,
			ReferenceDate:      *effectiveDOD,
			Applicable:         false,
			IsDeceased:         true,
			IsPrenatalLoss:     true,
			IsImmutableReplay:  in.IsImmutableReplay,
		}, nil
	}

	effState := LifecycleConceived
	if in.LifecycleState == LifecycleGestating {
		effState = LifecycleGestating
	}
	fogFiltered := effState == LifecycleConceived && discovery == DiscoveryModeRealisticFog && !in.IsGMSupervisoryView
	summary := "Height is not applicable during prenatal gestation prior to birth."
	if fogFiltered {
		summary = "Height is not applicable prior to birth."
	}

	return HeightResult{
		FormattedValue:     "N/A",
		Unit:               "",
		ConfidenceOrRange:  "Prenatal (Pre-birth)",
		SummaryLine:        summary,
		DevelopmentalStage: StagePrenatal,
		EffectiveLifecycle: effState,
		Gender:             in.Gender,
		GrowthPhase:        GrowthPhasePrenatalNA,
		HeightSource:       HeightSourceNone,
		AgeSource:          ageSrc,
		DiscoveryMode:      discovery,
		ReferenceDate:      simDate,
		Applicable:         false,
		FogFiltered:        fogFiltered,
		IsImmutableReplay:  in.IsImmutableReplay,
	}, nil
}

func validateHeightInput(in HeightInput) error {
	if in.SimTime.IsZero() {
		return fmt.Errorf("%w: sim_tick.sim_time must be set", ErrInvalidArgument)
	}
	if err := validateEnums(in.Gender, in.LifecycleState, in.DiscoveryMode); err != nil {
		return err
	}
	if err := validateDates(in); err != nil {
		return err
	}
	if err := validateMeasurementsAndGenetics(in); err != nil {
		return err
	}
	return validateDependencyBounds(in.BiologicalAge)
}

func validateEnums(gender Gender, state LifecycleState, discovery DiscoveryMode) error {
	switch gender {
	case GenderFemale, GenderMale:
	default:
		return fmt.Errorf("%w: unsupported gender %q", ErrInvalidArgument, gender)
	}
	switch state {
	case LifecycleConceived, LifecycleGestating, LifecycleAlive, LifecycleDeceased:
	default:
		return fmt.Errorf("%w: unsupported lifecycle_state %q", ErrInvalidArgument, state)
	}
	switch discovery {
	case "", DiscoveryModeRealisticFog, DiscoveryModeClinicalTransparent:
	default:
		return fmt.Errorf("%w: unsupported discovery_mode %q", ErrInvalidArgument, discovery)
	}
	return nil
}

func validateDates(in HeightInput) error {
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

func validateMeasurementsAndGenetics(in HeightInput) error {
	if in.RecordedHeightCM != nil {
		h := *in.RecordedHeightCM
		if math.IsNaN(h) || math.IsInf(h, 0) || h < minPhysiologicalHeightCM || h > maxPhysiologicalHeightCM {
			return fmt.Errorf("%w: anthropometrics.height_cm %.2f must be finite in [%.0f, %.0f] cm",
				ErrInvalidArgument, h, minPhysiologicalHeightCM, maxPhysiologicalHeightCM)
		}
	}
	if in.PolygenicHeightScore != nil {
		z := *in.PolygenicHeightScore
		if math.IsNaN(z) || math.IsInf(z, 0) || z < minPolygenicScoreSD || z > maxPolygenicScoreSD {
			return fmt.Errorf("%w: genome_digest.height_polygenic_score %.3f must be finite in [%.1f, %.1f]",
				ErrInvalidArgument, z, minPolygenicScoreSD, maxPolygenicScoreSD)
		}
	}
	return nil
}

func validateDependencyBounds(dep *BiologicalAgeDependency) error {
	if dep == nil {
		return nil
	}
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
	if dep.IsBorn != nil && !*dep.IsBorn {
		return "", 0, "", fmt.Errorf("%w: attr-biological-age is_born=false contradicts born character", ErrInvalidArgument)
	}
	if dep.IsPrenatalLoss != nil && *dep.IsPrenatalLoss {
		return "", 0, "", fmt.Errorf("%w: attr-biological-age is_prenatal_loss=true contradicts born character", ErrInvalidArgument)
	}
	if dep.IsDeceased != nil && *dep.IsDeceased != isDeceased {
		return "", 0, "", fmt.Errorf("%w: attr-biological-age is_deceased=%v contradicts snapshot deceased=%v", ErrInvalidArgument, *dep.IsDeceased, isDeceased)
	}
	if dep.EffectiveLifecycleState != "" {
		wantState := LifecycleAlive
		if isDeceased {
			wantState = LifecycleDeceased
		}
		if dep.EffectiveLifecycleState != wantState {
			return "", 0, "", fmt.Errorf("%w: attr-biological-age effective_lifecycle_state %q contradicts snapshot lifecycle %q",
				ErrInvalidArgument, dep.EffectiveLifecycleState, wantState)
		}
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

func classifyGrowthPhase(gender Gender, ageYears float64) GrowthPhase {
	spurtStart := malePubertalSpurtStartYears
	spurtEnd := malePubertalSpurtEndYears
	if gender == GenderFemale {
		spurtStart = femalePubertalSpurtStartYears
		spurtEnd = femalePubertalSpurtEndYears
	}

	switch {
	case ageYears < float64(childMinYears):
		return GrowthPhaseInfantRapidGrowth
	case ageYears < spurtStart:
		return GrowthPhaseChildhoodSteadyGrowth
	case ageYears < spurtEnd:
		return GrowthPhaseAdolescentPubertalSpurt
	case ageYears < adultPeakAgeYears:
		return GrowthPhaseLateAdolescentDeceleration
	case ageYears <= adultDeclineStartAgeYears:
		return GrowthPhaseAdultPlateau
	default:
		return GrowthPhaseLateLifeDecline
	}
}

func classifyStatureBand(percentile float64) StatureBand {
	switch {
	case percentile < statureVeryShortMaxPct:
		return StatureBandVeryShort
	case percentile < statureShortMaxPct:
		return StatureBandShort
	case percentile <= statureAverageMaxPct:
		return StatureBandAverage
	case percentile <= statureTallMaxPct:
		return StatureBandTall
	default:
		return StatureBandVeryTall
	}
}

func buildBornHeightSummary(
	gender Gender,
	stage DevelopmentalStage,
	phase GrowthPhase,
	band StatureBand,
	heightCM, percentile, velocity float64,
	isDeceased bool,
) string {
	sexLabel := genderLower(gender)
	bandLabel := statureBandLabel(band)
	if isDeceased {
		return fmt.Sprintf("Final stature at death (%s %s): %.1f cm (%.1fth percentile, %s); growth permanently capped at death.",
			stageTitle(stage), sexLabel, heightCM, percentile, bandLabel)
	}
	return fmt.Sprintf("%s %s stature %.1f cm (%.1fth percentile, %s); %s (%s cm/yr).",
		stageTitle(stage), sexLabel, heightCM, percentile, bandLabel, growthPhaseLabel(phase), formatSignedVelocity(velocity))
}

func formatSignedVelocity(v float64) string {
	if v > 0 {
		return fmt.Sprintf("+%.2f", v)
	}
	return fmt.Sprintf("%.2f", v)
}

func growthPhaseLabel(phase GrowthPhase) string {
	switch phase {
	case GrowthPhaseInfantRapidGrowth:
		return "rapid infancy growth"
	case GrowthPhaseChildhoodSteadyGrowth:
		return "steady childhood growth"
	case GrowthPhaseAdolescentPubertalSpurt:
		return "adolescent pubertal growth spurt"
	case GrowthPhaseLateAdolescentDeceleration:
		return "late-adolescent epiphyseal taper"
	case GrowthPhaseAdultPlateau:
		return "adult stature plateau"
	case GrowthPhaseLateLifeDecline:
		return "gradual late-life stature decline"
	default:
		return "stature assessment"
	}
}

func statureBandLabel(band StatureBand) string {
	switch band {
	case StatureBandVeryShort:
		return "very short for age"
	case StatureBandShort:
		return "short for age"
	case StatureBandAverage:
		return "average"
	case StatureBandTall:
		return "tall for age"
	case StatureBandVeryTall:
		return "very tall for age"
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
func round3(v float64) float64 { return normalizeZero(math.Round(v*1000) / 1000) }
func round4(v float64) float64 { return normalizeZero(math.Round(v*10000) / 10000) }
