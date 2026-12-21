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

// GroupParticipation represents a character's point-in-time campaign timeline
// inside character_registry.group_character_participations.
type GroupParticipation struct {
	ID                uuid.UUID
	GroupID           uuid.UUID
	CharacterID       uuid.UUID
	ParticipationRole ParticipationRole
	SimulationMode    SimulationMode
	ActivatedByUserID uuid.UUID
	EntrySimDate      time.Time
	ExitSimDate       *time.Time
	Status            ParticipationStatus
	CreatedAt         time.Time
}

// EggReserveRef carries retained/archived per-female Egg-Reserve metadata from
// character_registry.character_egg_reserves (never deleted on menopause/death).
type EggReserveRef struct {
	CharacterID        uuid.UUID
	InitialEggCount    int32
	RemainingEggCount  int32
	SQLiteArtifactURI  string
	ArtifactDEKWrapped []byte
	ArchiveTier        string
}

// OwnershipAgreement represents a parental custody agreement in
// character_registry.ownership_agreements.
type OwnershipAgreement struct {
	ID                  uuid.UUID
	ChildCharacterID    uuid.UUID
	OriginGroupID       *uuid.UUID
	MotherOwnerUserID   *uuid.UUID
	FatherOwnerUserID   *uuid.UUID
	ProposedOwnerUserID *uuid.UUID
	Status              OwnershipAgreementStatus
	MotherOwnerAccepted bool
	FatherOwnerAccepted bool
	CreatedAt           time.Time
	ResolvedAt          *time.Time
}

// NPCOwnershipClaim records an atomic Player NPC takeover in
// character_registry.npc_ownership_claims.
type NPCOwnershipClaim struct {
	ID                     uuid.UUID
	CharacterID            uuid.UUID
	ClaimingUserID         uuid.UUID
	TargetGroupID          uuid.UUID
	ReferenceSimDate       SimDate
	PreviousCreationSource CreationSource
	ApprovedByGMID         *uuid.UUID
	Status                 string
	ClaimedAt              time.Time
}

// WeightAdjustmentConfig holds bounded GM weight adjustment rules resolved
// from GROUP.simulation_config.
type WeightAdjustmentConfig struct {
	Enabled         bool
	MinBMI          float64
	MaxBMI          float64
	MaxDeltaKg      float64
	MaxDeltaPct     float64
	CooldownSimDays int
}

// DefaultWeightAdjustmentConfig returns conservative platform defaults aligned
// with user-admin's DefaultSimulationConfig().
func DefaultWeightAdjustmentConfig() WeightAdjustmentConfig {
	return WeightAdjustmentConfig{
		Enabled:         true,
		MinBMI:          15.0,
		MaxBMI:          45.0,
		MaxDeltaKg:      8.0,
		MaxDeltaPct:     12.0,
		CooldownSimDays: 30,
	}
}

// HealthAdjustmentConfig holds bounded health adjustment rules resolved from
// GROUP.simulation_config.
type HealthAdjustmentConfig struct {
	MaxTierShiftPerAdjustment int
	CooldownSimDays           int
}

// DefaultHealthAdjustmentConfig returns conservative platform defaults aligned
// with user-admin's DefaultSimulationConfig().
func DefaultHealthAdjustmentConfig() HealthAdjustmentConfig {
	return HealthAdjustmentConfig{
		MaxTierShiftPerAdjustment: 1,
		CooldownSimDays:           14,
	}
}

// NPCOwnershipClaimConfig holds Group policy rules governing Player NPC claims.
type NPCOwnershipClaimConfig struct {
	Enabled                bool
	AllowSameGroupGMNPC    bool
	RequiresGMApproval     bool
	MinPlayableAgeYears    int
	MaxPlayableAgeYears    int
	AllowedCreationSources []CreationSource
}

// DefaultNPCOwnershipClaimConfig returns default NPC takeover eligibility rules.
func DefaultNPCOwnershipClaimConfig() NPCOwnershipClaimConfig {
	return NPCOwnershipClaimConfig{
		Enabled:             true,
		AllowSameGroupGMNPC: false,
		RequiresGMApproval:  false,
		MinPlayableAgeYears: 18,
		MaxPlayableAgeYears: 100,
		AllowedCreationSources: []CreationSource{
			CreationSourceSystemSeed,
			CreationSourceGMNPC,
			CreationSourceConception,
		},
	}
}

// PlayerCharacterListItem pairs CharacterIdentity with computed Group and era
// eligibility indicators.
type PlayerCharacterListItem struct {
	Identity              CharacterIdentity
	EraEligible           bool
	ActiveGroupID         *uuid.UUID
	CurrentSimulationMode SimulationMode
}

// PartnerVisualAffinity captures dual-age-modulated male visual willingness for
// an adult 1 MALE + 1 FEMALE pair (ADR-0021).
type PartnerVisualAffinity struct {
	MaleCharacterID            uuid.UUID
	FemaleCharacterID          uuid.UUID
	AtSim                      time.Time
	AffinityScore              float32
	DeltaDPPartner             int32
	ErectionArousalDelta       float32
	RecoveryVisualMultiplier   float32
	MaleUnwillingLowAttraction bool
	MammaryCurveVersion        string
}

// DesireEvaluationResult packages the lazy Desire Points snapshot, optional
// pair visual affinity, effective encounter DP, and willingness ETA.
type DesireEvaluationResult struct {
	Snapshot             DesireSnapshot
	PartnerAffinity      *PartnerVisualAffinity
	EffectiveEncounterDP int32
	ETAToWillingSim      *time.Time
}

// UserDataExport models the strictly non-third-party GDPR Art. 15/20 JSON export
// section produced by character-registry (ADR-0025).
type UserDataExport struct {
	SchemaVersion       string                     `json:"schema_version"`
	UserID              string                     `json:"user_id"`
	GeneratedAt         string                     `json:"generated_at"`
	OwnedCharacters     []ExportOwnedCharacter     `json:"owned_characters"`
	NPCClaims           []ExportNPCClaim           `json:"npc_ownership_claims"`
	OwnershipAgreements []ExportOwnershipAgreement `json:"ownership_agreements"`
	Transfers           []ExportTransferRecord     `json:"character_transfers"`
	GroupActivations    []ExportGroupParticipation `json:"group_participations_activated"`
}

// ExportOwnedCharacter summarizes one character currently owned by the user.
type ExportOwnedCharacter struct {
	CharacterID          string  `json:"character_id"`
	Name                 string  `json:"name"`
	Gender               string  `json:"gender"`
	BloodType            string  `json:"blood_type"`
	CreationSource       string  `json:"creation_source"`
	LifecycleState       string  `json:"lifecycle_state"`
	LifeSimulationStatus string  `json:"life_simulation_status"`
	DateOfBirth          *string `json:"date_of_birth,omitempty"`
	DateOfDeath          *string `json:"date_of_death,omitempty"`
	OriginGroupID        *string `json:"origin_group_id,omitempty"`
	CreatedAt            string  `json:"created_at"`
}

// ExportNPCClaim summarizes an NPC ownership claim submitted by the user.
type ExportNPCClaim struct {
	ClaimID          string `json:"claim_id"`
	CharacterID      string `json:"character_id"`
	TargetGroupID    string `json:"target_group_id"`
	ReferenceSimDate string `json:"reference_sim_date"`
	Status           string `json:"status"`
	ClaimedAt        string `json:"claimed_at"`
}

// ExportOwnershipAgreement summarizes a parental custody agreement involving the
// user without leaking third-party user identifiers.
type ExportOwnershipAgreement struct {
	AgreementID         string  `json:"agreement_id"`
	CharacterID         string  `json:"character_id"`
	SubjectParentRole   string  `json:"subject_parent_role"`
	ProposedOwnerIsSelf bool    `json:"proposed_owner_is_self"`
	Status              string  `json:"status"`
	CreatedAt           string  `json:"created_at"`
	ResolvedAt          *string `json:"resolved_at,omitempty"`
}

// ExportTransferRecord summarizes a character transfer involving the user
// without leaking counterparty notes or private GM reasons.
type ExportTransferRecord struct {
	ExpiresAt         string  `json:"expires_at"`
	CreatedAt         string  `json:"created_at"`
	TransferID        string  `json:"transfer_id"`
	CharacterID       string  `json:"character_id"`
	TransferType      string  `json:"transfer_type"`
	TransferScope     string  `json:"transfer_scope"`
	SubjectDirection  string  `json:"subject_direction"`
	Status            string  `json:"status"`
	InitiatorNote     string  `json:"initiator_note,omitempty"`
	GroupID           *string `json:"group_id,omitempty"`
	CancellationCode  *string `json:"cancellation_reason,omitempty"`
	CompletedAt       *string `json:"completed_at,omitempty"`
	ProlongationCount int32   `json:"prolongation_count"`
	IsReversible      bool    `json:"is_reversible"`
}

// ExportGroupParticipation summarizes Group character participations activated
// by the user.
type ExportGroupParticipation struct {
	ParticipationID   string  `json:"participation_id"`
	GroupID           string  `json:"group_id"`
	CharacterID       string  `json:"character_id"`
	ParticipationRole string  `json:"participation_role"`
	SimulationMode    string  `json:"simulation_mode"`
	EntrySimDate      string  `json:"entry_sim_date"`
	ExitSimDate       *string `json:"exit_sim_date,omitempty"`
	Status            string  `json:"status"`
}

// HasData reports whether the export contains any records belonging to the user.
func (e UserDataExport) HasData() bool {
	return len(e.OwnedCharacters) > 0 ||
		len(e.NPCClaims) > 0 ||
		len(e.OwnershipAgreements) > 0 ||
		len(e.Transfers) > 0 ||
		len(e.GroupActivations) > 0
}

// ErasureResult summarizes idempotent character-registry changes applied upon
// GDPR Art. 17 erasure completion (ADR-0025).
type ErasureResult struct {
	DetachedCharacterCount    int
	CancelledPendingTransfers int
	ClosedPendingAgreements   int
	RejectedPendingClaims     int
}
