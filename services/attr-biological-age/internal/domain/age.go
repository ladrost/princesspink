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
	AttributeKey = "attr-biological-age"

	// DisplayName is the user-visible character sheet label for biological age.
	DisplayName = "Biological Age"

	// SchemaVersion identifies the attribute calculation contract schema version.
	SchemaVersion = "v1"

	// AdultAgeFloorYears is the strict minimum completed simulated age required
	// for adult reproduction simulation eligibility (Concept §2.10.3).
	AdultAgeFloorYears = 18

	newbornMaxDays     = 28
	childMinYears      = 2
	adolescentMinYears = 12
	elderMinYears      = 65

	minCalendarYear = 1
	maxCalendarYear = 9999
	secondsPerDay   = 86400
	decimalScale    = 10000
)

// LifecycleState enumerates canonical character biological lifecycle stages
// evaluated by [CalculateBiologicalAge] (Concept §2.3).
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

// DiscoveryMode governs whether subclinical pre-implantation detail is hidden
// under REALISTIC_FOG or revealed under CLINICAL_TRANSPARENT (Concept §2.9.2).
type DiscoveryMode string

const (
	// DiscoveryModeRealisticFog suppresses subclinical CONCEIVED precision for
	// non-supervisory Player views.
	DiscoveryModeRealisticFog DiscoveryMode = "REALISTIC_FOG"

	// DiscoveryModeClinicalTransparent reveals underlying clinical timing.
	DiscoveryModeClinicalTransparent DiscoveryMode = "CLINICAL_TRANSPARENT"
)

// DevelopmentalStage classifies chronological biological development aligned
// 1:1 with princesspink.attribute.v1.DevelopmentalStage.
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

// SimDate represents an unambiguous simulated Gregorian calendar date
// (YYYY-MM-DD, starting at 00:00:00Z in sim-clock).
type SimDate struct {
	Year  int
	Month int
	Day   int
}

// simDateFromTimeUTC converts a UTC timestamp to its calendar [SimDate].
func simDateFromTimeUTC(t time.Time) SimDate {
	u := t.UTC()
	return SimDate{
		Year:  u.Year(),
		Month: int(u.Month()),
		Day:   u.Day(),
	}
}

// validate checks that d represents a valid Gregorian calendar date within
// [0001-01-01, 9999-12-31], enforcing exact leap-year February bounds.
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

// String formats d as canonical ISO 8601 calendar text (YYYY-MM-DD).
func (d SimDate) String() string {
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day)
}

// before reports whether d falls strictly before other.
func (d SimDate) before(other SimDate) bool {
	if d.Year != other.Year {
		return d.Year < other.Year
	}
	if d.Month != other.Month {
		return d.Month < other.Month
	}
	return d.Day < other.Day
}

// daysSinceEpoch returns the exact signed Gregorian day count relative to
// 1970-01-01 UTC without time.Duration int64 nanosecond overflow across
// multi-century RPG spans.
func (d SimDate) daysSinceEpoch() int64 {
	// Midnight UTC timestamps are exact multiples of 86400 seconds even for
	// negative Unix epochs prior to 1970-01-01.
	return time.Date(d.Year, time.Month(d.Month), d.Day, 0, 0, 0, 0, time.UTC).Unix() / secondsPerDay
}

// AgeInput supplies validated temporal and lifecycle parameters for
// [CalculateBiologicalAge].
type AgeInput struct {
	SimTime             time.Time
	ConceivedAtSim      *time.Time
	DateOfBirth         *SimDate
	DateOfDeath         *SimDate
	LifecycleState      LifecycleState
	DiscoveryMode       DiscoveryMode
	IsGMSupervisoryView bool
}

// AgeResult captures deterministic chronological age, developmental stage,
// adult simulation eligibility, and point-in-time non-leaking calendar state.
type AgeResult struct {
	DateOfBirth             *SimDate
	DateOfDeath             *SimDate
	GestationalDays         *int
	DevelopmentalStage      DevelopmentalStage
	EffectiveLifecycleState LifecycleState
	FormattedValue          string
	ConfidenceOrRange       string
	SummaryLine             string
	ReferenceDate           SimDate
	AgeYearsDecimal         float64
	TotalDays               int64
	Years                   int
	Months                  int
	Days                    int
	Applicable              bool
	FogFiltered             bool
	IsBorn                  bool
	IsDeceased              bool
	IsPrenatalLoss          bool
	AgeCappedAtDeath        bool
	IsAdult                 bool
	AdultSimulationEligible bool
}

// CalculateBiologicalAge computes exact chronological age (years/months/days),
// developmental stage, and strict adult simulation eligibility (>= 18 simulated
// years and living at sim_tick) from identity lifecycle dates and sim_tick.
//
// Defense-in-depth temporal isolation guarantees that any future date_of_birth,
// date_of_death, or conceived_at_sim beyond sim_tick is masked out and never
// leaked into returned dates, values, or summaries.
func CalculateBiologicalAge(in AgeInput) (AgeResult, error) {
	if err := validateAgeInput(in); err != nil {
		return AgeResult{}, err
	}

	discovery := in.DiscoveryMode
	if discovery == "" {
		discovery = DiscoveryModeRealisticFog
	}

	simTime := in.SimTime.UTC()
	simDate := simDateFromTimeUTC(simTime)

	// Guard against querying before conception without exposing the future timestamp.
	if in.ConceivedAtSim != nil && simTime.Before(in.ConceivedAtSim.UTC()) {
		return AgeResult{
			ReferenceDate:           simDate,
			DevelopmentalStage:      StageUnspecified,
			EffectiveLifecycleState: LifecycleUnconceived,
			FormattedValue:          "N/A",
			ConfidenceOrRange:       "Not Yet Conceived",
			SummaryLine:             "Character is not yet conceived at the requested simulation tick.",
			Applicable:              false,
		}, nil
	}

	// Mask any birth or death date strictly in the future relative to simDate so
	// downstream logic can never leak scheduled mortality or future birth dates.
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
		return buildPrenatalResult(in, discovery, simDate, effectiveDOD), nil
	}

	isDeceased := false
	refDate := simDate
	effState := LifecycleAlive
	if effectiveDOD != nil {
		isDeceased = true
		refDate = *effectiveDOD
		effState = LifecycleDeceased
	}

	years, months, days, totalDays := calendarDiff(*effectiveDOB, refDate)
	ageDecimal := decimalAgeYears(*effectiveDOB, refDate, years)
	stage := classifyDevelopmentalStage(years, totalDays)
	isAdult := years >= AdultAgeFloorYears
	adultSimEligible := isAdult && !isDeceased
	formatted := formatAge(years, months, days)

	return AgeResult{
		DateOfBirth:             effectiveDOB,
		DateOfDeath:             effectiveDOD,
		ReferenceDate:           refDate,
		DevelopmentalStage:      stage,
		EffectiveLifecycleState: effState,
		FormattedValue:          formatted,
		ConfidenceOrRange:       stageRangeLabel(stage),
		SummaryLine:             buildPostBirthSummary(stage, formatted, isDeceased, adultSimEligible),
		AgeYearsDecimal:         ageDecimal,
		TotalDays:               totalDays,
		Years:                   years,
		Months:                  months,
		Days:                    days,
		Applicable:              true,
		IsBorn:                  true,
		IsDeceased:              isDeceased,
		AgeCappedAtDeath:        isDeceased,
		IsAdult:                 isAdult,
		AdultSimulationEligible: adultSimEligible,
	}, nil
}

func validateAgeInput(in AgeInput) error {
	if in.SimTime.IsZero() {
		return fmt.Errorf("%w: sim_tick.sim_time must be set", ErrInvalidArgument)
	}
	if err := validateLifecycleAndDiscovery(in.LifecycleState, in.DiscoveryMode); err != nil {
		return err
	}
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

func validateLifecycleAndDiscovery(state LifecycleState, discovery DiscoveryMode) error {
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

func buildPrenatalResult(
	in AgeInput,
	discovery DiscoveryMode,
	simDate SimDate,
	effectiveDOD *SimDate,
) AgeResult {
	if effectiveDOD != nil {
		var gestDays *int
		if in.ConceivedAtSim != nil && (discovery == DiscoveryModeClinicalTransparent || in.IsGMSupervisoryView) {
			d := int(max(0, effectiveDOD.daysSinceEpoch()-simDateFromTimeUTC(*in.ConceivedAtSim).daysSinceEpoch()))
			gestDays = &d
		}
		return AgeResult{
			DateOfDeath:             effectiveDOD,
			GestationalDays:         gestDays,
			ReferenceDate:           *effectiveDOD,
			DevelopmentalStage:      StagePrenatal,
			EffectiveLifecycleState: LifecycleDeceased,
			FormattedValue:          "Prenatal Loss",
			ConfidenceOrRange:       "Prenatal (Loss)",
			SummaryLine:             "Deceased prior to live birth (prenatal loss); ineligible for adult simulation.",
			Applicable:              true,
			IsDeceased:              true,
			IsPrenatalLoss:          true,
		}
	}

	effState := LifecycleConceived
	if in.LifecycleState == LifecycleGestating {
		effState = LifecycleGestating
	}

	fogFiltered := effState == LifecycleConceived && discovery == DiscoveryModeRealisticFog && !in.IsGMSupervisoryView
	var gestDays *int
	if !fogFiltered && in.ConceivedAtSim != nil {
		d := int(max(0, simDate.daysSinceEpoch()-simDateFromTimeUTC(*in.ConceivedAtSim).daysSinceEpoch()))
		gestDays = &d
	}

	formatted := "Prenatal (Conceived)"
	summary := "Prenatal conception stage prior to birth; ineligible for adult simulation."
	switch {
	case fogFiltered:
		formatted = "Prenatal"
		summary = "Prenatal stage prior to birth; ineligible for adult simulation."
	case effState == LifecycleGestating:
		formatted = "Prenatal (Gestating)"
		summary = "Prenatal gestation stage prior to birth; ineligible for adult simulation."
	}

	return AgeResult{
		GestationalDays:         gestDays,
		ReferenceDate:           simDate,
		DevelopmentalStage:      StagePrenatal,
		EffectiveLifecycleState: effState,
		FormattedValue:          formatted,
		ConfidenceOrRange:       "Prenatal (Pre-birth)",
		SummaryLine:             summary,
		Applicable:              true,
		FogFiltered:             fogFiltered,
	}
}

// calendarDiff computes exact non-negative Gregorian (years, months, days) and
// totalDays between start and end (start <= end). Completed years match
// character-registry.SimDate.AgeYearsAt so Feb 29 births turn 18 on Mar 1 in
// non-leap years; month anchors whose start.Day exceeds the anchor month's
// length advance to the 1st of the following month so day-by-day progression
// remains strictly monotonic without negative days or skipped 0-day rollovers.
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

// anniversaryMonthDate computes the calendar anchor date corresponding to
// start + years + months. When start.Day exceeds daysInMonth(ay, am) (for
// example, Feb 29 in a non-leap year or Jan 31 + 1 month), it advances to the
// first day of the next calendar month (Mar 1), matching civil majority rules
// and character-registry's AgeYearsAt threshold.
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

// decimalAgeYears computes exact fractional chronological age using the actual
// length (365 or 366 days) of the character's current birthday-to-birthday year,
// guaranteeing age_years_decimal >= 18.0 if and only if completed years >= 18.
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

func classifyDevelopmentalStage(years int, totalDays int64) DevelopmentalStage {
	switch {
	case totalDays < newbornMaxDays:
		return StageNewborn
	case years < childMinYears:
		return StageInfant
	case years < adolescentMinYears:
		return StageChild
	case years < AdultAgeFloorYears:
		return StageAdolescent
	case years < elderMinYears:
		return StageAdult
	default:
		return StageElder
	}
}

func stageRangeLabel(stage DevelopmentalStage) string {
	switch stage {
	case StagePrenatal:
		return "Prenatal (Pre-birth)"
	case StageNewborn:
		return "Newborn (0–27 days)"
	case StageInfant:
		return "Infant (28 days–<2 years)"
	case StageChild:
		return "Child (2–11 years)"
	case StageAdolescent:
		return "Adolescent (12–17 years)"
	case StageAdult:
		return "Adult (18–64 years)"
	case StageElder:
		return "Elder (65+ years)"
	default:
		return "Unspecified"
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

func buildPostBirthSummary(stage DevelopmentalStage, formatted string, isDeceased, adultSimEligible bool) string {
	label := stageTitle(stage)
	if isDeceased {
		return fmt.Sprintf("Deceased at %s stage (age capped at %s); ineligible for simulation at this tick.", label, formatted)
	}
	if adultSimEligible {
		return fmt.Sprintf("%s stage (%s); eligible for adult simulation (>= %d years).", label, formatted, AdultAgeFloorYears)
	}
	return fmt.Sprintf("%s stage (%s); below adult simulation floor (< %d years).", label, formatted, AdultAgeFloorYears)
}

func formatAge(years, months, days int) string {
	return fmt.Sprintf("%s, %s, %s",
		pluralize(years, "year", "years"),
		pluralize(months, "month", "months"),
		pluralize(days, "day", "days"),
	)
}

func pluralize(n int, singular, plural string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", singular)
	}
	return fmt.Sprintf("%d %s", n, plural)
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
