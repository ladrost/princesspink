// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"time"

	"github.com/ladrost/princesspink/libs/uuid"
)

// Actor identifies a caller authenticated at the edge or internal mTLS boundary.
type Actor struct {
	UserID        uuid.UUID
	Role          Role
	CorrelationID uuid.CorrelationID
	MFAVerified   bool
}

// SimDate represents an unambiguous simulated calendar date (YYYY-MM-DD).
type SimDate struct {
	Year  int
	Month int
	Day   int
}

// SimDateFromTimeUTC converts a UTC timestamp to a [SimDate].
func SimDateFromTimeUTC(t time.Time) SimDate {
	u := t.UTC()
	return SimDate{
		Year:  u.Year(),
		Month: int(u.Month()),
		Day:   u.Day(),
	}
}

// ToTimeUTC converts d to midnight UTC (00:00:00Z).
func (d SimDate) ToTimeUTC() time.Time {
	return time.Date(d.Year, time.Month(d.Month), d.Day, 0, 0, 0, 0, time.UTC)
}

// Before reports whether d falls strictly before other.
func (d SimDate) Before(other SimDate) bool {
	if d.Year != other.Year {
		return d.Year < other.Year
	}
	if d.Month != other.Month {
		return d.Month < other.Month
	}
	return d.Day < other.Day
}

// AgeYearsAt calculates completed chronological years from birth to target.
func (d SimDate) AgeYearsAt(target SimDate) int {
	if target.Before(d) {
		return 0
	}
	years := target.Year - d.Year
	if target.Month < d.Month || (target.Month == d.Month && target.Day < d.Day) {
		years--
	}
	return max(0, years)
}

// CharacterIdentity holds immutable character identity and core lifecycle metadata.
type CharacterIdentity struct {
	ID                   uuid.UUID
	OwnerUserID          *uuid.UUID
	OriginGroupID        *uuid.UUID
	CreationSource       CreationSource
	Name                 string
	Gender               Gender
	BloodType            BloodType
	LifecycleState       LifecycleState
	LifeSimulationStatus LifeSimulationStatus
	SimulatedUntilSim    *time.Time
	ConceivedAtSim       *time.Time
	DateOfBirth          *SimDate
	DateOfDeath          *SimDate
	NaturalCauseCategory NaturalCauseCategory
	MotherID             *uuid.UUID
	FatherID             *uuid.UUID
	HeightCM             *float32
	WeightKG             *float32
}

// HealthProfile holds the 9 core physiological health indicators.
type HealthProfile struct {
	UpdatedAtSim               time.Time
	HeartHealth                string
	MuscleCondition            string
	RespiratoryHealth          string
	MetabolicHealth            string
	ImmuneHealth               string
	SleepRecoveryQuality       string
	StressLevel                string
	WakingHeartRateBPM         float32
	BloodPressureSystolicMMHg  int32
	BloodPressureDiastolicMMHg int32
	VO2MaxMLKgMin              float32
}

// IntercourseProfile holds baseline fertility, libido, stamina, and Desire Points checkpoints.
type IntercourseProfile struct {
	FertilityScore           float32
	LibidoScore              float32
	IntercourseStamina       float32
	DesirePointsMax          int32
	DesirePointsCurrent      int32
	DesireGeneticTemperament float32
	LastDesireUpdatedAtSim   time.Time
	DesireCurveVersion       string
	UpdatedAtSim             time.Time
}

// FemaleReproductiveProfile holds female-specific reproductive state.
type FemaleReproductiveProfile struct {
	UpdatedAtSim            time.Time
	DateOfFirstMenstruation *SimDate
	DateOfFirstOvulation    *SimDate
	ClimacteriumDate        *SimDate
	ClimacteriumState       ClimacteriumState
	LubricationQuality      float32
	LiveBirthParity         int32
	RhSensitized            bool
	Vaginismus              bool
}

// MaleReproductiveProfile holds male-specific reproductive and visual preference state.
type MaleReproductiveProfile struct {
	DateOfFirstFertility      *SimDate
	ErectionQuality           float32
	EjaculationQuality        float32
	RefractoryPeriodMinutes   int32
	DesireRefractoryUntilSim  *time.Time
	PreferredBreastSizeBand   BreastSizeBand
	BreastPreferenceTolerance float32
	BreastVisualSalience      float32
	UpdatedAtSim              time.Time
}

// BreastProfile holds strictly clinical zero-nudity female mammary metrics (ADR-0021).
type BreastProfile struct {
	BreastGeneticBaseline      float32
	BreastTissueElasticityGene float32
	FibroglandularDensityGene  float32
	BreastCancerGeneticRisk    float32
	BreastVolumeML             float32
	BreastSizeBand             BreastSizeBand
	BreastAgeAppearanceStage   BreastAgeAppearanceStage
	BreastFirmnessIndex        int32
	PregnancyVolumeDeltaML     float32
	BreastAcheSeverity         BreastAcheSeverity
	BreastAcheScore            int32
	DesireComfortFactor        float32
	MammaryCurveVersion        string
	UpdatedAtSim               time.Time
}

// MedicalDrugInterval represents an active or historical medical drug record.
type MedicalDrugInterval struct {
	StartedAtSim            time.Time
	StoppedAtSim            *time.Time
	DrugCode                MedicalDrugCode
	IsActive                bool
	ContraceptionPillLapsed bool
}

// MenstruationCycle represents one recorded cycle in character_registry.menstruation_cycles.
type MenstruationCycle struct {
	ID                uuid.UUID
	CharacterID       uuid.UUID
	StartDate         SimDate
	EndDate           SimDate
	OvulationDate     *SimDate
	OvulatedEggCellID *int64
	CycleSource       string
}

// PregnancyRecord represents a canonical maternal pregnancy in character_registry.pregnancies.
type PregnancyRecord struct {
	StartedAtSim            time.Time
	RecoveryEndSim          time.Time
	ResolvedAtSim           *time.Time
	GroupID                 *uuid.UUID
	GestationCohortID       *uuid.UUID
	Outcome                 PregnancyOutcome
	LossStage               PrenatalLossStage
	RiskBand                string
	PrimaryCauseCategory    string
	ServiceVersion          string
	ID                      uuid.UUID
	ChildCharacterID        uuid.UUID
	MotherID                uuid.UUID
	FatherID                uuid.UUID
	SimulationRunID         uuid.UUID
	GestationalAgeDays      int32
	IsClinicallyRecognized  bool
	IsReappearancePregnancy bool
}

// PartnerBond represents an interpersonal relationship in character_registry.partner_bonds.
type PartnerBond struct {
	ID               uuid.UUID
	GroupID          uuid.UUID
	CharacterAID     uuid.UUID
	CharacterBID     uuid.UUID
	BondType         PartnerBondType
	SynchronyScore   float32
	EstablishedAtSim time.Time
	UpdatedAtSim     time.Time
}

// GroupDesireCheckpoint represents a REPLAY_IMMUTABLE Group-local DP overlay.
type GroupDesireCheckpoint struct {
	LastDesireEventAtSim      time.Time
	DesireRefractoryUntilSim  *time.Time
	GroupID                   uuid.UUID
	CharacterID               uuid.UUID
	DesirePointsCurrent       int32
	ConsecutiveEncounterCount int32
}

// GenomeSummary holds safe phenotypic locus summaries without raw 23-pair DNA blobs.
type GenomeSummary struct {
	GenomeSchemaVersion       string
	ABOAlleles                string
	RhDAlleles                string
	PigmentationTraitDigest   string
	HeightPolygenicScore      float32
	HasBreastCancerRiskMarker bool
}

// AttributeHistoryEntry represents one immutable row in character_attribute_history.
type AttributeHistoryEntry struct {
	ID                           uuid.UUID
	CharacterID                  uuid.UUID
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
	RecordedAt                   time.Time
}

// DesireModifierPill summarizes one active biological or psychological DP factor.
type DesireModifierPill struct {
	Code          string
	Label         string
	Multiplier    *float32
	FogObservable bool
}

// DesireSnapshot represents the resolved Desire Points view included inside
// CharacterStateSnapshot.
type DesireSnapshot struct {
	RefractoryUntilSim        *time.Time
	DesireState               DesireState
	CurveVersion              string
	Modifiers                 []DesireModifierPill
	CharacterID               uuid.UUID
	CurrentDP                 int32
	MaxDP                     int32
	EffectiveErectionQuality  float32
	WillingToStartIntercourse bool
	ErectionAchievable        bool
	IsGroupCheckpointOverlay  bool
}

// CharacterStateSnapshot holds the complete reconstructed character state at AtSim.
type CharacterStateSnapshot struct {
	Identity                      CharacterIdentity
	AtSim                         time.Time
	SimulationMode                SimulationMode
	DiscoveryMode                 DiscoveryMode
	IsImmutableReplay             bool
	ActiveReappearancePregnancyID *uuid.UUID
	HeightCM                      *float32
	WeightKG                      *float32
	AnthropometricUpdatedAtSim    *time.Time
	Health                        *HealthProfile
	Intercourse                   *IntercourseProfile
	Desire                        *DesireSnapshot
	FemaleReproduction            *FemaleReproductiveProfile
	CurrentCyclePhase             OvarianCyclePhase
	CurrentCycleStart             *SimDate
	CurrentCycleEnd               *SimDate
	PredictedNextOvulation        *SimDate
	MaleReproduction              *MaleReproductiveProfile
	RecentEjaculationTimestamps   []time.Time
	BreastProfile                 *BreastProfile
	EyeColor                      string
	HairColor                     string
	SkinColor                     string
	FacialGeometrySeed            uint64
	MedicalDrugs                  []MedicalDrugInterval
	ActivePregnancy               *PregnancyRecord
	ObstetricHistory              []PregnancyRecord
	PartnerBonds                  []PartnerBond
	GenomeDigest                  *GenomeSummary
}

// OutboxEvent represents one encrypted transactional outbox message destined for
// NATS JetStream stream SIMULATION_LIFECYCLE.
type OutboxEvent struct {
	ID        uuid.UUID
	Subject   string
	Payload   []byte
	Headers   map[string]string
	CreatedAt time.Time
}
